package disk

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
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

	return fs.WriteRawSector(lsn, buf)
}

// WriteRawSector writes a 128-byte logical record back to a logical sector.
// (An earlier version took an extra offset and wrote rec[off:off+128] —
// shifting the data for any directory entry not at a record boundary and
// panicking past slot 0 of each record.)
func (fs *FS) WriteRawSector(lsn int, rec []byte) error {
	track, head, sector, physOff := fs.physAddress(lsn)

	// Read the full physical sector, patch our 128-byte slice, write back
	data, err := fs.img.ReadSector(track, head, sector)
	if err != nil {
		return err
	}
	if physOff+128 > len(data) {
		return fmt.Errorf("FS: offset %d+128 exceeds sector size %d", physOff, len(data))
	}
	copy(data[physOff:physOff+128], rec[:128])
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

// WriteRecord writes a 128-byte record to a file, allocating blocks and
// directory extents as needed, and persists the updated directory entries
// (block maps, EX/S2 extent numbers, RC record counts) to disk. entries
// and indices are the file's directory extents in extent order, as
// returned by FindEntries or CreateFile; the (possibly grown) slices are
// returned and must replace the caller's copies.
func (fs *FS) WriteRecord(entries []DirEntry, indices []int, absRec int, data []byte) ([]DirEntry, []int, error) {
	if len(entries) == 0 || len(entries) != len(indices) {
		return entries, indices, fmt.Errorf("WriteRecord: invalid file handle (%d entries, %d indices)", len(entries), len(indices))
	}
	recsPerBlock := fs.params.BlockSize() / 128
	blockIdx := absRec / recsPerBlock
	recInBlock := absRec % recsPerBlock
	bpe := fs.params.BlocksPerExtent()

	// Current file size in records, before this write.
	fileRecs := 0
	for i := range entries {
		if n := entries[i].ExtentNumber()*128 + int(entries[i].RC); n > fileRecs {
			fileRecs = n
		}
	}

	// Grow the extent chain until it covers blockIdx. Each new extent
	// claims a real directory slot immediately so a subsequent slot scan
	// (or a crash) never sees two files sharing one slot.
	for blockIdx/bpe >= len(entries) {
		idx, err := fs.allocDirSlot()
		if err != nil {
			return entries, indices, err
		}
		e := DirEntry{Status: entries[0].Status, Name: entries[0].Name, Ext: entries[0].Ext}
		if err := fs.WriteDirectoryEntry(idx, e); err != nil {
			return entries, indices, err
		}
		entries = append(entries, e)
		indices = append(indices, idx)
	}

	// A zero slot inside an existing extent means "not allocated" — the
	// directory lives in block 0, so writing there would clobber it.
	blkNum, err := fs.blockForRecord(entries, blockIdx)
	if err == nil && blkNum < fs.dirReservedBlocks() {
		blkNum = 0
	}
	if err != nil || blkNum == 0 {
		blkNum, err = fs.allocBlock(entries)
		if err != nil {
			return entries, indices, fmt.Errorf("alloc block: %w", err)
		}
		entries = fs.setBlock(entries, blockIdx, blkNum)
	}

	if err := fs.writeBlockRecord(blkNum, recInBlock, data); err != nil {
		return entries, indices, err
	}

	if absRec+1 > fileRecs {
		fileRecs = absRec + 1
	}
	fs.updateExtentCounts(entries, fileRecs)
	for i := range entries {
		if err := fs.WriteDirectoryEntry(indices[i], entries[i]); err != nil {
			return entries, indices, err
		}
	}
	return entries, indices, nil
}

// CreateFile allocates a directory slot for a new empty file and writes
// it to disk. Mirrors BDOS fn 22 (Make File) semantics: no check for an
// existing file of the same name — real CP/M expects the caller to have
// deleted it first.
func (fs *FS) CreateFile(user int, name [8]byte, ext [3]byte) (DirEntry, int, error) {
	idx, err := fs.allocDirSlot()
	if err != nil {
		return DirEntry{}, 0, err
	}
	e := DirEntry{Status: byte(user & 0x0F), Name: name, Ext: ext}
	if err := fs.WriteDirectoryEntry(idx, e); err != nil {
		return DirEntry{}, 0, err
	}
	return e, idx, nil
}

// allocDirSlot returns the index of the first free (deleted) directory slot.
func (fs *FS) allocDirSlot() (int, error) {
	all, err := fs.ReadDirectory()
	if err != nil {
		return 0, err
	}
	for i, e := range all {
		if e.Status == StatusDeleted {
			return i, nil
		}
	}
	return 0, fmt.Errorf("directory full")
}

// AllocationVector builds the CP/M allocation vector for the disk: one
// bit per allocation block, bit 7 of byte 0 = block 0, set when the block
// is in use (directory reservation or referenced by an active extent).
// This is the bitmap real CP/M keeps per logged-in drive and exposes via
// BDOS fn 27 — STAT computes free space by counting its zero bits.
func (fs *FS) AllocationVector() ([]byte, error) {
	alv := make([]byte, fs.params.DSM/8+1)
	mark := func(blk int) {
		if blk >= 0 && blk <= fs.params.DSM {
			alv[blk/8] |= 0x80 >> (blk % 8)
		}
	}
	for i := 0; i < fs.dirReservedBlocks(); i++ {
		mark(i)
	}
	entries, err := fs.ReadDirectory()
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if !entries[i].IsActive() {
			continue
		}
		for _, blk := range entries[i].Blocks(fs.params.BigBlocks) {
			mark(blk)
		}
	}
	return alv, nil
}

// FreeRecords returns the number of free 128-byte records on the disk,
// derived from the allocation vector.
func (fs *FS) FreeRecords() (int, error) {
	alv, err := fs.AllocationVector()
	if err != nil {
		return 0, err
	}
	free := 0
	for blk := 0; blk <= fs.params.DSM; blk++ {
		if alv[blk/8]&(0x80>>(blk%8)) == 0 {
			free++
		}
	}
	return free * (fs.params.BlockSize() / 128), nil
}

// dirReservedBlocks returns the number of allocation blocks holding the
// directory (the AL0/AL1 reservation bits). File data never lives there.
func (fs *FS) dirReservedBlocks() int {
	n := popcount(fs.params.AL0) + popcount(fs.params.AL1)
	if n == 0 {
		n = 1
	}
	return n
}

func popcount(b byte) int {
	n := 0
	for ; b != 0; b &= b - 1 {
		n++
	}
	return n
}

// updateExtentCounts rewrites EX/S2 (extent number) and RC (record count)
// on every entry of a file whose total size is fileRecs 128-byte records.
// Non-last extents read as full (RC = 0x80, EX = their highest logical
// extent); the last carries the partial count, exactly as real CP/M
// leaves the directory after a close.
func (fs *FS) updateExtentCounts(entries []DirEntry, fileRecs int) {
	recsPerEntry := fs.params.BlocksPerExtent() * fs.params.BlockSize() / 128
	for i := range entries {
		start := i * recsPerEntry
		var lastLx, rc int
		switch {
		case fileRecs >= start+recsPerEntry:
			lastLx = (start+recsPerEntry)/128 - 1
			rc = 0x80
		case fileRecs > start:
			lastLx = (fileRecs - 1) / 128
			rc = fileRecs - lastLx*128
		default:
			// Sparse trailing extent with no data yet.
			lastLx = start / 128
			rc = 0
		}
		entries[i].EX = byte(lastLx % 32)
		entries[i].S2 = byte(lastLx / 32)
		entries[i].RC = byte(rc)
	}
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

// allocBlock finds and returns the first free block number after the
// directory reservation.
func (fs *FS) allocBlock(existing []DirEntry) (int, error) {
	used := fs.usedBlocks(existing)
	for i := fs.dirReservedBlocks(); i <= fs.params.DSM; i++ {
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
	blockLSN := blkNum * (fs.params.BlockSize() / 128)
	lsn := blockLSN + recInBlock
	track, head, sector, physOff := fs.physAddress(lsn)

	data, err := fs.img.ReadSector(track, head, sector)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 128)
	copy(out, data[physOff:physOff+128])
	return out, nil
}

// writeBlockRecord writes one 128-byte record into a physical block.
// Addressing goes through physAddress — the same skew-aware translation
// reads use — so a write lands on the physical sector a subsequent read
// will fetch. (An earlier version recomputed the address inline without
// the skew table; on skewed media every write hit the wrong sector.)
func (fs *FS) writeBlockRecord(blkNum, recInBlock int, data []byte) error {
	blockLSN := blkNum * (fs.params.BlockSize() / 128)
	lsn := blockLSN + recInBlock
	track, head, sector, physOff := fs.physAddress(lsn)

	raw, err := fs.img.ReadSector(track, head, sector)
	if err != nil {
		return err
	}
	if physOff+128 > len(raw) {
		return fmt.Errorf("FS: write offset %d+128 exceeds sector size %d", physOff, len(raw))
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
	// Both the read and write paths index entries[k] as the file's k-th
	// extent; directory order isn't guaranteed to be extent order (files
	// grown after deletions fragment), so sort the pairs.
	sort.Sort(&entrySort{entries, indices})
	return entries, indices, nil
}

// entrySort sorts a file's directory entries by extent number, keeping
// the parallel index slice paired.
type entrySort struct {
	entries []DirEntry
	indices []int
}

func (s *entrySort) Len() int { return len(s.entries) }
func (s *entrySort) Less(i, j int) bool {
	return s.entries[i].ExtentNumber() < s.entries[j].ExtentNumber()
}
func (s *entrySort) Swap(i, j int) {
	s.entries[i], s.entries[j] = s.entries[j], s.entries[i]
	s.indices[i], s.indices[j] = s.indices[j], s.indices[i]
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
