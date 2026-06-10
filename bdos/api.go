// Package-level API used by the CCP (and potentially other Go callers)
// without going through the Z80 register interface.
package bdos

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-cpm/disk"
)

// DriveUser returns the current drive (0=A) and user area (0–15).
func (b *BDOS) DriveUser() (drive, user int) { return b.drive, b.user }

// SetDriveUser sets the current drive and user area.
func (b *BDOS) SetDriveUser(drive, user int) {
	b.drive = drive
	b.user = user
	bios.SetDriveUser(b.mem, drive, user)
}

// ReadConsoleLine reads a line of up to maxLen characters from the console.
// Returns ("", true) on EOF (stdin closed).
func (b *BDOS) ReadConsoleLine(maxLen int) (string, bool) {
	line := b.readLine(maxLen)
	return string(line), stdinEOF
}

// LoadCOM finds and reads a .COM file from the current drive (then A:).
// Returns the raw binary bytes — does NOT trim at 0x1A.
func (b *BDOS) LoadCOM(name string) ([]byte, error) {
	searchOrder := []int{b.drive}
	if b.drive != 0 {
		searchOrder = append(searchOrder, 0)
	}
	for _, drv := range searchOrder {
		data, err := b.loadFileFromDriveOpts(drv, b.user, name, "COM", false)
		if err == nil {
			return data, nil
		}
	}
	return nil, fmt.Errorf("%s.COM: not found", name)
}

// LoadCOMFromDrive loads a .COM file from a specific drive index.
func (b *BDOS) LoadCOMFromDrive(driveIdx int, name string) ([]byte, error) {
	return b.loadFileFromDriveOpts(driveIdx, b.user, name, "COM", false)
}

// LoadFileByName reads a text file from a specific drive (trims at 0x1A).
func (b *BDOS) LoadFileByName(driveIdx, user int, nameExt string) ([]byte, error) {
	dot := strings.LastIndexByte(nameExt, '.')
	name, ext := nameExt, ""
	if dot >= 0 {
		name, ext = nameExt[:dot], nameExt[dot+1:]
	}
	return b.loadFileFromDriveOpts(driveIdx, user, name, ext, true)
}

// LoadFileRaw is like LoadFileByName but does not trim at the first
// 0x1A — needed for binary CP/M structures like $$$.SUB whose 128-byte
// records may legitimately contain 0x1A as filler.
func (b *BDOS) LoadFileRaw(driveIdx, user int, nameExt string) ([]byte, error) {
	dot := strings.LastIndexByte(nameExt, '.')
	name, ext := nameExt, ""
	if dot >= 0 {
		name, ext = nameExt[:dot], nameExt[dot+1:]
	}
	return b.loadFileFromDriveOpts(driveIdx, user, name, ext, false)
}

// ListFiles returns files on a drive matching a wildcard pattern.
func (b *BDOS) ListFiles(driveIdx, user int, pattern string) ([]disk.FileInfo, error) {
	d := b.drives[driveIdx]
	if d == nil {
		return nil, fmt.Errorf("drive not mounted")
	}

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		return b.hostListFiles(hfs.Path(), user, pattern)
	}
	// Apply the wildcard pattern on image drives too. This used to return
	// every file regardless of pattern, which made DIR patterns cosmetic
	// and — far worse — made DeleteFiles ("ERA *.SUB") erase the whole
	// drive, since it deletes whatever this returns.
	files, err := d.FS.ListFiles(user)
	if err != nil {
		return nil, err
	}
	patBase, patExt := splitNameExt(pattern)
	if pattern == "" {
		patBase, patExt = "*", "*"
	}
	var out []disk.FileInfo
	for _, f := range files {
		if matchWild(patBase, f.Name) && matchWild(patExt, f.Ext) {
			out = append(out, f)
		}
	}
	return out, nil
}

// DeleteFiles deletes all files matching a pattern, returns count deleted.
func (b *BDOS) DeleteFiles(driveIdx, user int, pattern string) (int, error) {
	d := b.drives[driveIdx]
	if d == nil || d.ReadOnly {
		return 0, fmt.Errorf("drive error")
	}

	files, err := b.ListFiles(driveIdx, user, pattern)
	if err != nil || len(files) == 0 {
		return 0, err
	}

	count := 0
	for _, f := range files {
		if hfs, ok := d.Image.(*disk.HostFSImage); ok {
			path := disk.FindHostFile(hfs.Path(), user, f.Name, f.Ext)
			if path != "" {
				os.Remove(path)
				count++
			}
		} else {
			var name8 [8]byte
			var ext3 [3]byte
			padName(name8[:], f.Name)
			padName(ext3[:], f.Ext)
			entries, indices, _ := d.FS.FindEntries(user, name8, ext3)
			for i, idx := range indices {
				entries[i].Status = disk.StatusDeleted
				d.FS.WriteDirectoryEntry(idx, entries[i])
				count++
			}
		}
	}
	return count, nil
}

// RenameFile renames a file on the given drive.
func (b *BDOS) RenameFile(driveIdx, user int, oldName, newName string) error {
	d := b.drives[driveIdx]
	if d == nil || d.ReadOnly {
		return fmt.Errorf("drive error")
	}

	oldBase, oldExt := splitNameExt(oldName)
	newBase, newExt := splitNameExt(newName)

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		oldPath := disk.FindHostFile(hfs.Path(), user, oldBase, oldExt)
		if oldPath == "" {
			return fmt.Errorf("not found")
		}
		newPath := disk.HostPath(hfs.Path(), user, newBase, newExt)
		return os.Rename(oldPath, newPath)
	}

	var oldName8 [8]byte
	var oldExt3 [3]byte
	padName(oldName8[:], oldBase)
	padName(oldExt3[:], oldExt)
	entries, indices, err := d.FS.FindEntries(user, oldName8, oldExt3)
	if err != nil || len(entries) == 0 {
		return fmt.Errorf("not found")
	}

	var newName8 [8]byte
	var newExt3 [3]byte
	padName(newName8[:], newBase)
	padName(newExt3[:], newExt)
	for i, idx := range indices {
		copy(entries[i].Name[:], newName8[:])
		copy(entries[i].Ext[:], newExt3[:])
		d.FS.WriteDirectoryEntry(idx, entries[i])
	}
	return nil
}

// SaveFile writes data to a new file on the given drive.
func (b *BDOS) SaveFile(driveIdx, user int, nameExt string, data []byte) error {
	d := b.drives[driveIdx]
	if d == nil || d.ReadOnly {
		return fmt.Errorf("drive error")
	}
	name, ext := splitNameExt(nameExt)
	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		path := disk.HostPath(hfs.Path(), user, name, ext)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0644)
	}

	// Disk image: replace-on-save. Delete existing entries, claim a fresh
	// slot, then write 128-byte records (short tail padded with 0x1A, the
	// CP/M text-EOF convention — record granularity loses exact length
	// on a real CP/M filesystem too).
	var name8 [8]byte
	var ext3 [3]byte
	padName(name8[:], name)
	padName(ext3[:], ext)
	if entries, indices, _ := d.FS.FindEntries(user, name8, ext3); len(entries) > 0 {
		for i, idx := range indices {
			entries[i].Status = disk.StatusDeleted
			if err := d.FS.WriteDirectoryEntry(idx, entries[i]); err != nil {
				return err
			}
		}
	}
	entry, idx, err := d.FS.CreateFile(user, name8, ext3)
	if err != nil {
		return err
	}
	entries, indices := []disk.DirEntry{entry}, []int{idx}
	for rec := 0; rec*128 < len(data); rec++ {
		chunk := make([]byte, 128)
		if n := copy(chunk, data[rec*128:]); n < 128 {
			for i := n; i < 128; i++ {
				chunk[i] = 0x1A
			}
		}
		entries, indices, err = d.FS.WriteRecord(entries, indices, rec, chunk)
		if err != nil {
			return err
		}
	}
	return nil
}

// ----- internal helpers -----

func (b *BDOS) loadFileFromDrive(driveIdx, user int, name, ext string) ([]byte, error) {
	return b.loadFileFromDriveOpts(driveIdx, user, name, ext, false)
}

// loadFileFromDriveOpts loads a file. trimEOF=true stops at 0x1A (text files);
// false loads all allocated records (binary files like .COM).
func (b *BDOS) loadFileFromDriveOpts(driveIdx, user int, name, ext string, trimEOF bool) ([]byte, error) {
	d := b.drives[driveIdx]
	if d == nil {
		return nil, fmt.Errorf("drive not mounted")
	}

	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		path := disk.FindHostFile(hfs.Path(), user, name, ext)
		if path == "" {
			return nil, fmt.Errorf("not found")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if trimEOF {
			for i, b := range data {
				if b == 0x1A {
					return data[:i], nil
				}
			}
		}
		return data, nil
	}

	// Disk image: read all allocated records
	var name8 [8]byte
	var ext3 [3]byte
	padName(name8[:], name)
	padName(ext3[:], ext)
	entries, _, err := d.FS.FindEntries(user, name8, ext3)
	if err != nil || len(entries) == 0 {
		return nil, fmt.Errorf("not found")
	}

	// Total records = highest (ExtentNumber × 128 + RC) across entries.
	// Summing RC undercounts multi-extent files by 128 records per
	// non-last extent.
	totalRecs := 0
	for _, e := range entries {
		n := e.ExtentNumber()*128 + int(e.RC)
		if n > totalRecs {
			totalRecs = n
		}
	}

	var data []byte
	for rec := 0; rec < totalRecs; rec++ {
		chunk, err := d.FS.ReadRecord(entries, rec)
		if err != nil {
			break
		}
		if trimEOF {
			for i, b := range chunk {
				if b == 0x1A {
					return append(data, chunk[:i]...), nil
				}
			}
		}
		data = append(data, chunk...)
	}
	return data, nil
}

func (b *BDOS) hostListFiles(root string, user int, pattern string) ([]disk.FileInfo, error) {
	dir := root
	if user > 0 {
		dir = filepath.Join(root, fmt.Sprintf("user%d", user))
	}

	// Separate pattern into name and ext wildcards
	patBase, patExt := splitNameExt(pattern)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var result []disk.FileInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		fname := e.Name()
		if strings.HasPrefix(fname, ".") {
			continue // skip dotfiles (.gitkeep, .DS_Store, etc.)
		}
		fname = strings.ToUpper(fname)
		base, ext := splitNameExt(fname)

		// CP/M filenames: max 8+3, no spaces
		if len(base) > 8 || len(ext) > 3 || strings.ContainsAny(base+ext, " \t") {
			continue
		}
		if !matchWild(patBase, base) || !matchWild(patExt, ext) {
			continue
		}
		fi := disk.FileInfo{User: user, Name: base, Ext: ext}
		if info, err := e.Info(); err == nil {
			fi.Records = int((info.Size() + 127) / 128)
		}
		result = append(result, fi)
	}
	return result, nil
}

// matchWild matches a CP/M wildcard pattern (? and *) against a name.
func matchWild(pattern, name string) bool {
	if pattern == "*" || pattern == "" && name == "" {
		return true
	}
	pi, ni := 0, 0
	for pi < len(pattern) && ni < len(name) {
		if pattern[pi] == '*' {
			return true // * matches rest
		}
		if pattern[pi] != '?' && pattern[pi] != name[ni] {
			return false
		}
		pi++
		ni++
	}
	return pi == len(pattern) && ni == len(name)
}

func splitNameExt(s string) (name, ext string) {
	dot := strings.LastIndexByte(s, '.')
	if dot < 0 {
		return strings.ToUpper(s), ""
	}
	return strings.ToUpper(s[:dot]), strings.ToUpper(s[dot+1:])
}

func padName(dst []byte, s string) {
	for i := range dst {
		if i < len(s) {
			dst[i] = s[i]
		} else {
			dst[i] = ' '
		}
	}
}
