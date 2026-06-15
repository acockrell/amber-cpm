package bdos

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/acockrell/amber-cpm/disk"
)

// openFile tracks state for an open CP/M file.
type openFile struct {
	driveIdx int
	user     int
	name     [8]byte
	ext      [3]byte
	readOnly bool

	// hostfs backend
	hostPath string
	hostFile *os.File

	// disk image backend
	dirEntries []disk.DirEntry
	dirIndices []int // indices into the on-disk directory
}

// openFiles maps FCB address → open file state.
// CP/M doesn't have file handles; the FCB is the handle.
//
// Because the FCB itself is the handle, real CP/M 2.2 keeps no
// out-of-FCB state at all: a program may legally open a file at one
// address, copy the whole FCB somewhere else, and continue I/O from
// the copy (dBase II moves the default FCB at 0x005C into its own
// file table), or reuse one address for several files. Amber's
// address-keyed map breaks both patterns, so every I/O handler goes
// through resolveOpenFile, which falls back to re-deriving the open
// state from the FCB contents — an implicit open — whenever the map
// misses or the FCB at that address no longer names the file we
// registered there.

// resolveOpenFile returns open-file state for the FCB at fcbAddr,
// implicitly (re)opening from the FCB contents on a miss/mismatch.
// Returns nil when the FCB names no resolvable file.
func (b *BDOS) resolveOpenFile(fcbAddr uint16, fcb FCB) *openFile {
	drv := fcb.DriveIndex(b.drive)
	if drv < 0 || drv >= len(b.drives) {
		return nil // garbage FCB drive byte
	}
	if of := b.openFiles[fcbAddr]; of != nil &&
		of.name == fcb.Name && of.ext == fcb.Ext && of.driveIdx == drv {
		return of
	}
	d := b.drives[drv]
	if d == nil {
		return nil
	}

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		path := disk.FindHostFile(hfs.Path(), b.user, fcb.Filename(), fcb.Extension())
		if path == "" {
			return nil
		}
		flag := os.O_RDWR
		if d.ReadOnly {
			flag = os.O_RDONLY
		}
		f, err := os.OpenFile(path, flag, 0666)
		if err != nil {
			return nil
		}
		if old := b.openFiles[fcbAddr]; old != nil && old.hostFile != nil {
			old.hostFile.Close() // address reused for a different file
		}
		of := &openFile{
			driveIdx: drv,
			user:     b.user,
			hostPath: path,
			hostFile: f,
			readOnly: d.ReadOnly,
		}
		copy(of.name[:], fcb.Name[:])
		copy(of.ext[:], fcb.Ext[:])
		b.openFiles[fcbAddr] = of
		return of
	}

	entries, indices, err := d.FS.FindEntries(b.user, fcb.Name, fcb.Ext)
	if err != nil || len(entries) == 0 {
		return nil
	}
	of := &openFile{
		driveIdx:   drv,
		user:       b.user,
		dirEntries: entries,
		dirIndices: indices,
		readOnly:   d.ReadOnly,
	}
	copy(of.name[:], fcb.Name[:])
	copy(of.ext[:], fcb.Ext[:])
	b.openFiles[fcbAddr] = of
	return of
}

type searchCtx struct {
	driveIdx int
	user     int
	pattern  FCB
	allDir   []disk.DirEntry
	pos      int // next index to check in allDir
}

// fn15: Open File — find file matching FCB at DE, fill FCB with directory data.
func (b *BDOS) fnOpenFile() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	drv := fcb.DriveIndex(b.drive)

	d := b.drives[drv]
	if d == nil {
		b.setReturnByte(0xFF)
		return
	}

	name, ext := fcb.Filename(), fcb.Extension()

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		// Host filesystem
		path := disk.FindHostFile(hfs.Path(), b.user, name, ext)
		if path == "" {
			b.setReturnByte(0xFF)
			return
		}
		flag := os.O_RDWR
		if d.ReadOnly {
			flag = os.O_RDONLY
		}
		f, err := os.OpenFile(path, flag, 0666)
		if err != nil {
			b.setReturnByte(0xFF)
			return
		}
		of := &openFile{
			driveIdx: drv,
			user:     b.user,
			hostPath: path,
			hostFile: f,
			readOnly: d.ReadOnly,
		}
		copy(of.name[:], fcb.Name[:])
		copy(of.ext[:], fcb.Ext[:])
		b.openFiles[fcbAddr] = of

		// Reset FCB position
		fcb.EX = 0
		fcb.S1 = 0
		fcb.S2 = 0
		fcb.CR = 0
		WriteFCB(b.mem, fcbAddr, fcb)
		b.setReturnByte(0)
		return
	}

	// Disk image filesystem
	entries, indices, err := d.FS.FindEntries(b.user, fcb.Name, fcb.Ext)
	if err != nil || len(entries) == 0 {
		b.setReturnByte(0xFF)
		return
	}

	of := &openFile{
		driveIdx:   drv,
		user:       b.user,
		dirEntries: entries,
		dirIndices: indices,
		readOnly:   d.ReadOnly,
	}
	copy(of.name[:], fcb.Name[:])
	copy(of.ext[:], fcb.Ext[:])
	b.openFiles[fcbAddr] = of

	// Fill FCB from first extent.
	// CP/M 2.2 fn15 always resets EX=0/CR=0 — the FCB position starts at the
	// beginning of the file regardless of which directory extent was found.
	// Copying e.EX here would place the position mid-file on EXM>0 disks
	// (e.g. Osborne SSSD EXM=1 where the sole directory entry carries EX=1).
	e := entries[0]
	fcb.EX = 0
	fcb.S1 = e.S1
	fcb.S2 = e.S2
	fcb.RC = e.RC
	copy(fcb.AL[:], e.AL[:])
	fcb.CR = 0
	WriteFCB(b.mem, fcbAddr, fcb)
	b.setReturnByte(0)
}

// fn16: Close File — flush and close. Real CP/M 2.2 returns 0xFF when
// the FCB doesn't correspond to a file (§5.2 "directory code"
// convention); programs use that to detect a bad close. A valid FCB
// copied from an open done at another address still closes cleanly
// (resolveOpenFile re-derives the state from the FCB contents).
func (b *BDOS) fnCloseFile() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	of := b.resolveOpenFile(fcbAddr, fcb)
	if of == nil {
		b.setReturnByte(0xFF)
		return
	}
	if of.hostFile != nil {
		of.hostFile.Close()
	}
	delete(b.openFiles, fcbAddr)
	b.setReturnByte(0)
}

// fn17: Search For First — find first directory entry matching FCB at DE.
func (b *BDOS) fnSearchFirst() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	drv := fcb.DriveIndex(b.drive)

	d := b.drives[drv]
	if d == nil {
		b.setReturnByte(0xFF)
		return
	}

	var allDir []disk.DirEntry

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		allDir = b.hostDirEntries(hfs.Path(), b.user)
	} else {
		var err error
		allDir, err = d.FS.ReadDirectory()
		if err != nil {
			b.setReturnByte(0xFF)
			return
		}
	}

	b.searchState = &searchCtx{
		driveIdx: drv,
		user:     b.user,
		pattern:  fcb,
		allDir:   allDir,
		pos:      0,
	}
	b.fnSearchNext()
}

// fn18: Search For Next — continue from last Search For First.
func (b *BDOS) fnSearchNext() {
	ctx := b.searchState
	if ctx == nil {
		b.setReturnByte(0xFF)
		return
	}

	// Per §5.2: when dr=0x3F ('?'), auto-disk-select is disabled, the
	// default disk is scanned, and the search returns "any matched entry,
	// allocated or free" — so deleted entries are visible too. For any
	// other dr value, only active (allocated) entries match.
	includeDeleted := ctx.pattern.Drive == '?'

	for ctx.pos < len(ctx.allDir) {
		e := ctx.allDir[ctx.pos]
		ctx.pos++

		if !e.IsActive() && !includeDeleted {
			continue
		}
		// user match: dr='?' bypasses both auto-disk-select and the
		// per-user filter (the pattern explicitly asks for any user).
		if !includeDeleted && e.UserNumber() != ctx.user {
			continue
		}
		if !ctx.pattern.MatchesName(e.Name, e.Ext) {
			continue
		}

		// Copy matching entry into DMA buffer (slot 0)
		b.writeDirEntryToDMA(e, 0)
		b.setReturnByte(0)
		return
	}

	b.setReturnByte(0xFF)
}

// fn19: Delete File — mark all matching directory entries deleted.
func (b *BDOS) fnDeleteFile() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	drv := fcb.DriveIndex(b.drive)

	if b.driveIsReadOnly(drv) {
		b.setReturnByte(0xFF)
		return
	}
	d := b.drives[drv]

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		path := disk.FindHostFile(hfs.Path(), b.user, fcb.Filename(), fcb.Extension())
		if path == "" {
			b.setReturnByte(0xFF)
			return
		}
		if err := os.Remove(path); err != nil {
			b.setReturnByte(0xFF)
			return
		}
		b.setReturnByte(0)
		return
	}

	entries, indices, err := d.FS.FindEntries(b.user, fcb.Name, fcb.Ext)
	if err != nil || len(entries) == 0 {
		b.setReturnByte(0xFF)
		return
	}
	for i, idx := range indices {
		entries[i].Status = disk.StatusDeleted
		d.FS.WriteDirectoryEntry(idx, entries[i])
	}
	b.setReturnByte(0)
}

// fn20: Read Sequential — read 128-byte record at CR into DMA buffer.
func (b *BDOS) fnReadSequential() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)

	of := b.resolveOpenFile(fcbAddr, fcb)
	if of == nil {
		b.setReturnByte(0x09) // no open file
		return
	}

	absRec := fcb.absRecord()

	var data []byte
	var err error

	if of.hostFile != nil {
		data, err = readHostRecord(of.hostFile, absRec)
	} else {
		if absRec >= fileSizeRecords(of.dirEntries) {
			b.setReturnByte(0x01) // past end of file
			return
		}
		d := b.drives[of.driveIdx]
		data, err = d.FS.ReadRecord(of.dirEntries, absRec)
	}

	if err != nil {
		b.setReturnByte(0x01) // reading unwritten data / EOF
		return
	}

	b.mem.Load(b.dma, data)

	// Advance position
	fcb.CR++
	if fcb.CR >= 128 {
		fcb.CR = 0
		fcb.EX++
	}
	WriteFCB(b.mem, fcbAddr, fcb)
	b.setReturnByte(0)
}

// fn21: Write Sequential — write DMA buffer as 128-byte record at CR.
func (b *BDOS) fnWriteSequential() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)

	of := b.resolveOpenFile(fcbAddr, fcb)
	if of == nil || of.readOnly || b.driveIsReadOnly(of.driveIdx) {
		b.setReturnByte(0xFF)
		return
	}

	data := make([]byte, 128)
	copy(data, b.mem.Slice(b.dma, 128))
	absRec := fcb.absRecord()

	if of.hostFile != nil {
		if err := writeHostRecord(of.hostFile, absRec, data); err != nil {
			b.setReturnByte(0xFF)
			return
		}
	} else {
		d := b.drives[of.driveIdx]
		newEntries, newIndices, err := d.FS.WriteRecord(of.dirEntries, of.dirIndices, absRec, data)
		if err != nil {
			b.setReturnByte(0xFF)
			return
		}
		of.dirEntries, of.dirIndices = newEntries, newIndices
	}

	fcb.CR++
	if fcb.CR >= 128 {
		fcb.CR = 0
		fcb.EX++
	}
	WriteFCB(b.mem, fcbAddr, fcb)
	b.setReturnByte(0)
}

// fn22: Make File — create a new empty file.
func (b *BDOS) fnMakeFile() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	drv := fcb.DriveIndex(b.drive)

	if b.driveIsReadOnly(drv) {
		b.setReturnByte(0xFF)
		return
	}
	d := b.drives[drv]

	name, ext := fcb.Filename(), fcb.Extension()

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		path := disk.HostPath(hfs.Path(), b.user, name, ext)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			b.setReturnByte(0xFF)
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0644)
		if err != nil {
			b.setReturnByte(0xFF)
			return
		}
		of := &openFile{
			driveIdx: drv,
			user:     b.user,
			hostPath: path,
			hostFile: f,
		}
		copy(of.name[:], fcb.Name[:])
		copy(of.ext[:], fcb.Ext[:])
		b.openFiles[fcbAddr] = of

		fcb.EX = 0
		fcb.CR = 0
		fcb.RC = 0
		WriteFCB(b.mem, fcbAddr, fcb)
		b.setReturnByte(0)
		return
	}

	// Disk image filesystem: claim a directory slot for the new file.
	// Like real CP/M 2.2, no existing-file check — MAKE after an
	// undeleted file of the same name duplicates it, caller's problem.
	entry, idx, err := d.FS.CreateFile(b.user, fcb.Name, fcb.Ext)
	if err != nil {
		b.setReturnByte(0xFF) // directory full or I/O error
		return
	}
	of := &openFile{
		driveIdx:   drv,
		user:       b.user,
		dirEntries: []disk.DirEntry{entry},
		dirIndices: []int{idx},
		readOnly:   d.ReadOnly,
	}
	copy(of.name[:], fcb.Name[:])
	copy(of.ext[:], fcb.Ext[:])
	b.openFiles[fcbAddr] = of

	fcb.EX = 0
	fcb.S1 = 0
	fcb.S2 = 0
	fcb.CR = 0
	fcb.RC = 0
	fcb.AL = [16]byte{}
	WriteFCB(b.mem, fcbAddr, fcb)
	b.setReturnByte(0)
}

// fn23: Rename File — DE points to a 32-byte buffer: [FCB old name][new name 11 bytes].
func (b *BDOS) fnRenameFile() {
	addr := b.de()
	oldFCB := ReadFCB(b.mem, addr)
	drv := oldFCB.DriveIndex(b.drive)

	if b.driveIsReadOnly(drv) {
		b.setReturnByte(0xFF)
		return
	}
	d := b.drives[drv]

	// New name is at addr+16 (second half of the 32-byte rename block)
	var newName [8]byte
	var newExt [3]byte
	copy(newName[:], b.mem.Slice(addr+17, 8))
	copy(newExt[:], b.mem.Slice(addr+25, 3))

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		oldPath := disk.FindHostFile(hfs.Path(), b.user, oldFCB.Filename(), oldFCB.Extension())
		if oldPath == "" {
			b.setReturnByte(0xFF)
			return
		}
		newFCB := FCB{Name: newName, Ext: newExt}
		// Real CP/M 2.2 fails the rename when the target already exists.
		if disk.FindHostFile(hfs.Path(), b.user, newFCB.Filename(), newFCB.Extension()) != "" {
			b.setReturnByte(0xFF)
			return
		}
		newPath := disk.HostPath(hfs.Path(), b.user, newFCB.Filename(), newFCB.Extension())
		if err := os.Rename(oldPath, newPath); err != nil {
			b.setReturnByte(0xFF)
			return
		}
		b.setReturnByte(0)
		return
	}

	entries, indices, err := d.FS.FindEntries(b.user, oldFCB.Name, oldFCB.Ext)
	if err != nil || len(entries) == 0 {
		b.setReturnByte(0xFF)
		return
	}
	// Real CP/M 2.2 fails the rename when the target already exists.
	if existing, _, _ := d.FS.FindEntries(b.user, newName, newExt); len(existing) > 0 {
		b.setReturnByte(0xFF)
		return
	}
	for i, idx := range indices {
		copy(entries[i].Name[:], newName[:])
		copy(entries[i].Ext[:], newExt[:])
		d.FS.WriteDirectoryEntry(idx, entries[i])
	}
	b.setReturnByte(0)
}

// fn30: Set File Attributes — set high bits in FCB name/ext bytes.
func (b *BDOS) fnSetFileAttribs() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	drv := fcb.DriveIndex(b.drive)

	d := b.drives[drv]
	if d == nil {
		b.setReturnByte(0xFF)
		return
	}

	entries, indices, err := d.FS.FindEntries(b.user, fcb.Name, fcb.Ext)
	if err != nil || len(entries) == 0 {
		b.setReturnByte(0xFF)
		return
	}
	for i, idx := range indices {
		copy(entries[i].Name[:], fcb.Name[:])
		copy(entries[i].Ext[:], fcb.Ext[:])
		d.FS.WriteDirectoryEntry(idx, entries[i])
	}
	b.setReturnByte(0)
}

// fn33: Read Random — read record at FCB random record position.
func (b *BDOS) fnReadRandom() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)

	of := b.resolveOpenFile(fcbAddr, fcb)
	if of == nil {
		// "Seek to unwritten extent" — canonical CP/M 2.2 code per §5.2
		// for trying to read from a not-yet-activated FCB.
		b.setReturnByte(0x04)
		return
	}

	absRec := fcb.RandomRecord()
	// Sync CR/EX to match random position
	fcb.CR = byte(absRec % 128)
	fcb.EX = byte(absRec / 128)
	WriteFCB(b.mem, fcbAddr, fcb)

	var data []byte
	var err error
	if of.hostFile != nil {
		data, err = readHostRecord(of.hostFile, absRec)
	} else {
		if absRec >= fileSizeRecords(of.dirEntries) {
			b.setReturnByte(0x01) // reading unwritten data
			return
		}
		d := b.drives[of.driveIdx]
		data, err = d.FS.ReadRecord(of.dirEntries, absRec)
	}
	if err != nil {
		b.setReturnByte(0x01)
		return
	}
	b.mem.Load(b.dma, data)
	b.setReturnByte(0)
}

// fn34: Write Random — write DMA buffer at FCB random record position.
func (b *BDOS) fnWriteRandom() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)

	of := b.resolveOpenFile(fcbAddr, fcb)
	if of == nil || of.readOnly || b.driveIsReadOnly(of.driveIdx) {
		b.setReturnByte(0xFF)
		return
	}

	absRec := fcb.RandomRecord()
	data := make([]byte, 128)
	copy(data, b.mem.Slice(b.dma, 128))

	if of.hostFile != nil {
		if err := writeHostRecord(of.hostFile, absRec, data); err != nil {
			b.setReturnByte(0xFF)
			return
		}
	} else {
		d := b.drives[of.driveIdx]
		newEntries, newIndices, err := d.FS.WriteRecord(of.dirEntries, of.dirIndices, absRec, data)
		if err != nil {
			b.setReturnByte(0xFF)
			return
		}
		of.dirEntries, of.dirIndices = newEntries, newIndices
	}
	b.setReturnByte(0)
}

// fn40: Write Random with Zero Fill — like fn34 but BDOS zero-initialises
// any newly-allocated block before writing the requested 128-byte record.
// Amber's FS.WriteRecord already returns zeroed bytes for unallocated
// blocks; the only behavioural difference vs. fn34 in 2.2 is that fn34
// returns error 2/4 when extending a file across a fresh block, while
// fn40 silently does the allocation. Our WriteRecord does the
// allocation either way, so fn40 delegates to fn34.
func (b *BDOS) fnWriteRandomZeroFill() {
	b.fnWriteRandom()
}

// fn35: Compute File Size — sets FCB random record to file size in records.
func (b *BDOS) fnComputeFileSize() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	drv := fcb.DriveIndex(b.drive)

	d := b.drives[drv]
	if d == nil {
		return
	}

	var size int
	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		path := disk.FindHostFile(hfs.Path(), b.user, fcb.Filename(), fcb.Extension())
		if path != "" {
			if info, err := os.Stat(path); err == nil {
				size = int((info.Size() + 127) / 128)
			}
		}
	} else {
		entries, _, _ := d.FS.FindEntries(b.user, fcb.Name, fcb.Ext)
		for _, e := range entries {
			n := e.ExtentNumber()*128 + int(e.RC)
			if n > size {
				size = n
			}
		}
	}

	fcb.SetRandomRecord(size)
	WriteFCB(b.mem, fcbAddr, fcb)
}

// fn36: Set Random Record — compute random record from sequential position.
func (b *BDOS) fnSetRandomRecord() {
	fcbAddr := b.de()
	fcb := ReadFCB(b.mem, fcbAddr)
	rec := int(fcb.EX)*128 + int(fcb.CR)
	fcb.SetRandomRecord(rec)
	WriteFCB(b.mem, fcbAddr, fcb)
}

// fn98: Free Blocks — no-op (returns 0 = OK).
func (b *BDOS) fnFreeBlocks() { b.setReturnByte(0) }

// fn110: Get/Set Output Delimiter — return the current delimiter ('$').
// CP/M 3 lets programs change the BDOS fn 9 Print String terminator;
// amber only honours the default, so this returns '$' regardless of
// what the caller asks to set.
func (b *BDOS) fnGetSetOutputDelimiter() { b.setReturnByte('$') }

// ----- helpers -----

// absRecord computes the absolute 128-byte record number from EX and CR.
func (f *FCB) absRecord() int {
	return int(f.EX)*128 + int(f.CR)
}

// fileSizeRecords derives a file's size in 128-byte records from its
// directory extents — the same bound real CP/M enforces via each extent's
// RC. Reads at or past this are "reading unwritten data" (error 0x01)
// even when they land inside a partially-filled allocation block.
func fileSizeRecords(entries []disk.DirEntry) int {
	size := 0
	for i := range entries {
		if n := entries[i].ExtentNumber()*128 + int(entries[i].RC); n > size {
			size = n
		}
	}
	return size
}

// hostDirEntries builds synthetic DirEntry values from a host directory.
func (b *BDOS) hostDirEntries(root string, user int) []disk.DirEntry {
	dir := root
	if user > 0 {
		dir = filepath.Join(root, fmt.Sprintf("user%d", user))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var result []disk.DirEntry
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToUpper(e.Name())
		var de disk.DirEntry
		de.Status = byte(user)
		dot := strings.LastIndexByte(name, '.')
		base, ext := name, ""
		if dot >= 0 {
			base, ext = name[:dot], name[dot+1:]
		}
		for i := range de.Name {
			de.Name[i] = ' '
		}
		for i := range de.Ext {
			de.Ext[i] = ' '
		}
		for i := 0; i < 8 && i < len(base); i++ {
			de.Name[i] = base[i]
		}
		for i := 0; i < 3 && i < len(ext); i++ {
			de.Ext[i] = ext[i]
		}
		if info, err := e.Info(); err == nil {
			de.RC = byte((info.Size() + 127) / 128 % 128)
		}
		result = append(result, de)
	}
	return result
}

// writeDirEntryToDMA copies a directory entry into the DMA buffer at the given slot (0–3).
func (b *BDOS) writeDirEntryToDMA(e disk.DirEntry, slot byte) {
	addr := b.dma + uint16(slot)*32
	b.mem.Write(addr, e.Status)
	for i, c := range e.Name {
		b.mem.Write(addr+1+uint16(i), c)
	}
	for i, c := range e.Ext {
		b.mem.Write(addr+9+uint16(i), c)
	}
	b.mem.Write(addr+12, e.EX)
	b.mem.Write(addr+13, e.S1)
	b.mem.Write(addr+14, e.S2)
	b.mem.Write(addr+15, e.RC)
	for i, c := range e.AL {
		b.mem.Write(addr+16+uint16(i), c)
	}
}

func readHostRecord(f *os.File, absRec int) ([]byte, error) {
	buf := make([]byte, 128)
	n, err := f.ReadAt(buf, int64(absRec)*128)
	if n == 0 && err != nil {
		return nil, err
	}
	return buf, nil
}

func writeHostRecord(f *os.File, absRec int, data []byte) error {
	_, err := f.WriteAt(data, int64(absRec)*128)
	return err
}
