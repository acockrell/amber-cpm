package disk

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WriteDirectoryEntry writes a single 32-byte directory entry back to disk.
func (fs *FS) WriteDirectoryEntry(idx int, e DirEntry) error {
	lsn := (idx * DirEntrySize) / 128
	off := (idx * DirEntrySize) % 128

	sector, err := fs.ReadRawSector(lsn)
	if err != nil {
		return err
	}

	// Copy the sector into a writable buffer
	buf := make([]byte, 128)
	copy(buf, sector)

	raw := buf[off : off+DirEntrySize]
	raw[0] = e.Status
	copy(raw[1:9], e.Name[:])
	copy(raw[9:12], e.Ext[:])
	raw[12] = e.EX
	raw[13] = e.S1
	raw[14] = e.S2
	raw[15] = e.RC
	copy(raw[16:32], e.AL[:])

	return fs.WriteRawSector(lsn, buf, off, buf[off:off+128])
}

// WriteRawSector writes 128 bytes back to a logical sector.
func (fs *FS) WriteRawSector(lsn int, buf []byte, off int, _ []byte) error {
	g := fs.img.Geometry()
	physPerLog := g.SectorSize / 128
	physLSN := lsn / physPerLog
	physOff := (lsn % physPerLog) * 128

	sectorsPerTrack := g.Sectors
	track := fs.params.OFF + physLSN/sectorsPerTrack
	head := 0
	if g.Heads > 1 {
		head = track / g.Tracks
		track = track % g.Tracks
	}
	sector := physLSN%sectorsPerTrack + 1

	// Read the full physical sector, patch our 128-byte slice, write back
	data, err := fs.img.ReadSector(track, head, sector)
	if err != nil {
		return err
	}
	copy(data[physOff:physOff+128], buf[off:off+128])
	return fs.img.WriteSector(track, head, sector, data)
}

// ReadRecord reads a single 128-byte CP/M logical record from a file.
// absRec is the absolute record number within the file (0-based).
func (fs *FS) ReadRecord(entries []DirEntry, absRec int) ([]byte, error) {
	recsPerBlock := fs.params.BlockSize() / 128
	blockIdx := absRec / recsPerBlock
	recInBlock := absRec % recsPerBlock

	blkNum, err := fs.blockForRecord(entries, blockIdx)
	if err != nil {
		return nil, err
	}
	if blkNum == 0 {
		// Sparse file — return zero block
		return make([]byte, 128), nil
	}

	return fs.readBlockRecord(blkNum, recInBlock)
}

// WriteRecord writes a 128-byte record to a file, allocating blocks as needed.
func (fs *FS) WriteRecord(entries []DirEntry, dirIdxBase int, absRec int, data []byte) ([]DirEntry, error) {
	recsPerBlock := fs.params.BlockSize() / 128
	blockIdx := absRec / recsPerBlock
	recInBlock := absRec % recsPerBlock

	blkNum, err := fs.blockForRecord(entries, blockIdx)
	if err != nil {
		// Need to allocate a new block
		blkNum, err = fs.allocBlock(entries)
		if err != nil {
			return entries, fmt.Errorf("alloc block: %w", err)
		}
		entries = fs.setBlock(entries, blockIdx, blkNum)
	}

	if err := fs.writeBlockRecord(blkNum, recInBlock, data); err != nil {
		return entries, err
	}
	return entries, nil
}

// blockForRecord finds the physical block number for block index n within a file.
func (fs *FS) blockForRecord(entries []DirEntry, blockIdx int) (int, error) {
	bpe := fs.params.BlocksPerExtent()
	extIdx := blockIdx / bpe
	blkInExt := blockIdx % bpe

	if extIdx >= len(entries) {
		return 0, fmt.Errorf("block index %d beyond file extents", blockIdx)
	}
	e := &entries[extIdx]
	if fs.params.BigBlocks {
		i := blkInExt * 2
		blk := int(e.AL[i]) | int(e.AL[i+1])<<8
		return blk, nil
	}
	return int(e.AL[blkInExt]), nil
}

// setBlock sets the block pointer at blockIdx within the entries slice.
func (fs *FS) setBlock(entries []DirEntry, blockIdx, blkNum int) []DirEntry {
	bpe := fs.params.BlocksPerExtent()
	extIdx := blockIdx / bpe
	blkInExt := blockIdx % bpe

	for extIdx >= len(entries) {
		entries = append(entries, DirEntry{})
	}
	if fs.params.BigBlocks {
		i := blkInExt * 2
		entries[extIdx].AL[i] = byte(blkNum)
		entries[extIdx].AL[i+1] = byte(blkNum >> 8)
	} else {
		entries[extIdx].AL[blkInExt] = byte(blkNum)
	}
	return entries
}

// allocBlock finds and returns the first free block number.
func (fs *FS) allocBlock(existing []DirEntry) (int, error) {
	used := fs.usedBlocks(existing)
	for i := 2; i <= fs.params.DSM; i++ { // blocks 0-1 usually reserved for directory
		if !used[i] {
			return i, nil
		}
	}
	return 0, fmt.Errorf("disk full")
}

// usedBlocks returns a set of all block numbers currently allocated.
func (fs *FS) usedBlocks(skip []DirEntry) map[int]bool {
	used := make(map[int]bool)
	entries, _ := fs.ReadDirectory()
	for _, e := range entries {
		if !e.IsActive() {
			continue
		}
		for _, b := range e.Blocks(fs.params.BigBlocks) {
			used[b] = true
		}
	}
	for _, e := range skip {
		for _, b := range e.Blocks(fs.params.BigBlocks) {
			used[b] = true
		}
	}
	return used
}

// readBlockRecord reads one 128-byte record from within a physical block.
func (fs *FS) readBlockRecord(blkNum, recInBlock int) ([]byte, error) {
	g := fs.img.Geometry()
	blockSize := fs.params.BlockSize()
	physPerLog := g.SectorSize / 128

	// Absolute logical sector number for start of this block
	blockLSN := blkNum * (blockSize / 128)
	lsn := blockLSN + recInBlock

	physLSN := lsn / physPerLog
	physOff := (lsn % physPerLog) * 128

	sectorsPerTrack := g.Sectors
	track := fs.params.OFF + physLSN/sectorsPerTrack
	head := 0
	if g.Heads > 1 {
		head = track / g.Tracks
		track = track % g.Tracks
	}
	sector := physLSN%sectorsPerTrack + 1

	data, err := fs.img.ReadSector(track, head, sector)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 128)
	copy(out, data[physOff:physOff+128])
	return out, nil
}

// writeBlockRecord writes one 128-byte record into a physical block.
func (fs *FS) writeBlockRecord(blkNum, recInBlock int, data []byte) error {
	g := fs.img.Geometry()
	blockSize := fs.params.BlockSize()
	physPerLog := g.SectorSize / 128

	blockLSN := blkNum * (blockSize / 128)
	lsn := blockLSN + recInBlock

	physLSN := lsn / physPerLog
	physOff := (lsn % physPerLog) * 128

	sectorsPerTrack := g.Sectors
	track := fs.params.OFF + physLSN/sectorsPerTrack
	head := 0
	if g.Heads > 1 {
		head = track / g.Tracks
		track = track % g.Tracks
	}
	sector := physLSN%sectorsPerTrack + 1

	raw, err := fs.img.ReadSector(track, head, sector)
	if err != nil {
		return err
	}
	copy(raw[physOff:physOff+128], data)
	return fs.img.WriteSector(track, head, sector, raw)
}

// FindEntries returns all active directory entries (all extents) for a named file.
// name and ext are raw 8+3 bytes (space-padded, no wildcards).
func (fs *FS) FindEntries(user int, name [8]byte, ext [3]byte) ([]DirEntry, []int, error) {
	all, err := fs.ReadDirectory()
	if err != nil {
		return nil, nil, err
	}
	var entries []DirEntry
	var indices []int
	for i, e := range all {
		if !e.IsActive() || e.UserNumber() != user {
			continue
		}
		match := true
		for j := 0; j < 8; j++ {
			if e.Name[j]&^0x80 != name[j]&^0x80 {
				match = false
				break
			}
		}
		if match {
			for j := 0; j < 3; j++ {
				if e.Ext[j]&^0x80 != ext[j]&^0x80 {
					match = false
					break
				}
			}
		}
		if match {
			entries = append(entries, e)
			indices = append(indices, i)
		}
	}
	return entries, indices, nil
}

// ExtractFile reads all data for a named file from a drive.
// nameExt is "NAME.EXT" or "NAME".
func ExtractFile(drv *Drive, user int, nameExt string) ([]byte, error) {
	dot := strings.LastIndexByte(nameExt, '.')
	name, ext := nameExt, ""
	if dot >= 0 {
		name, ext = nameExt[:dot], nameExt[dot+1:]
	}
	var n8 [8]byte
	var e3 [3]byte
	for i := 0; i < 8 && i < len(name); i++ {
		n8[i] = name[i]
	}
	for i := 0; i < 3 && i < len(ext); i++ {
		e3[i] = ext[i]
	}
	// space-pad
	for i := len(name); i < 8; i++ {
		n8[i] = ' '
	}
	for i := len(ext); i < 3; i++ {
		e3[i] = ' '
	}

	entries, _, err := drv.FS.FindEntries(user, n8, e3)
	if err != nil || len(entries) == 0 {
		return nil, fmt.Errorf("%s: not found", nameExt)
	}

	var data []byte
	for rec := 0; ; rec++ {
		chunk, err := drv.FS.ReadRecord(entries, rec)
		if err != nil {
			break
		}
		data = append(data, chunk...)
	}
	return data, nil
}

// HostPath translates a CP/M filename to a host filesystem path.
// Files are stored as "NAME.EXT" (uppercase) in the drive directory.
// User areas > 0 are stored in subdirectory "user{N}/".
func HostPath(root string, user int, name, ext string) string {
	filename := name
	if ext != "" {
		filename += "." + ext
	}
	filename = strings.ToUpper(filename)
	if user == 0 {
		return filepath.Join(root, filename)
	}
	return filepath.Join(root, fmt.Sprintf("user%d", user), filename)
}

// FindHostFile does a case-insensitive search for a file in the host directory.
// Returns the actual path if found, empty string if not.
func FindHostFile(root string, user int, name, ext string) string {
	dir := root
	if user > 0 {
		dir = filepath.Join(root, fmt.Sprintf("user%d", user))
	}

	want := strings.ToUpper(name)
	if ext != "" {
		want += "." + strings.ToUpper(ext)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), want) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}
