package disk

import (
	"fmt"
	"strings"
	"time"
)

// DiskParams holds the CP/M Disk Parameter Block (DPB) values.
// These describe filesystem layout and are either read from the disk image
// or derived from geometry for standard formats.
type DiskParams struct {
	SPT        int // logical sectors per track (128-byte records)
	BSH        int // block shift factor (block size = 128 << BSH)
	BLM        int // block mask = (1 << BSH) - 1
	EXM        int // extent mask
	DSM        int // total allocation blocks - 1
	DRM        int // total directory entries - 1
	AL0, AL1   byte
	CKS        int // checksum vector size
	OFF        int // reserved (system) tracks
	PSH        int // physical sector shift (physical sector size = 128 << PSH)
	PHM        int // physical sector mask
	BigBlocks  bool // true if DSM > 255 (16-bit block pointers in AL field)
	// Skew is the BIOS sector translation table mapping logical 128-byte
	// record offset within a track to physical sector ID (1-based). Length
	// equals SPT. nil/empty means 1:1 (logical N → physical ID N+1).
	Skew       []int
}

// BlockSize returns the allocation block size in bytes.
func (d DiskParams) BlockSize() int { return 128 << d.BSH }

// RecordsPerExtent returns the number of 128-byte records in one extent.
func (d DiskParams) RecordsPerExtent() int { return 128 << d.EXM }

// BlocksPerExtent returns the number of blocks pointed to by one directory entry.
func (d DiskParams) BlocksPerExtent() int {
	if d.BigBlocks {
		return 8
	}
	return 16
}

// DeriveParams derives DPB values from physical geometry using standard CP/M 3 rules.
// systemTracks is the number of reserved tracks (0 for pure data disks).
func DeriveParams(geom Geometry, systemTracks int) DiskParams {
	// Physical sector size → PSH/PHM
	psh := 0
	for size := 128; size < geom.SectorSize; size <<= 1 {
		psh++
	}
	phm := (1 << psh) - 1

	// Logical SPT: sectors per track in 128-byte units
	spt := geom.Sectors * (geom.SectorSize / 128)

	// Total data bytes
	dataTracks := geom.Tracks*geom.Heads - systemTracks
	if dataTracks < 0 {
		dataTracks = 0
	}
	totalDataBytes := dataTracks * geom.Sectors * geom.SectorSize

	// Choose block size so that DSM stays practical (≤ 2047) and fits pointer size.
	// Increase BSH until DSM ≤ 2047 or we hit the maximum (16KB blocks, BSH=7).
	// This matches real-world CP/M conventions: 1KB for floppies, 4KB+ for hard disks.
	bsh := 3 // minimum: 1KB blocks (128 * 2^3)
	for bsh < 7 {
		blockSize := 128 << bsh
		dsm := totalDataBytes/blockSize - 1
		if dsm <= 2047 {
			break
		}
		bsh++
	}
	blockSize := 128 << bsh
	blm := (1 << bsh) - 1
	dsm := totalDataBytes/blockSize - 1
	if dsm < 0 {
		dsm = 0
	}

	// 16-bit block pointers if DSM > 255
	bigBlocks := dsm > 255

	// Extent mask: how many extents per directory entry before needing a new one
	// Depends on block size and pointer size
	exm := 0
	if bigBlocks {
		for (16384 << exm) <= blockSize*8 {
			exm = (exm << 1) | 1
			if exm > 15 {
				break
			}
		}
		exm >>= 1
	} else {
		for (16384 << exm) <= blockSize*16 {
			exm = (exm << 1) | 1
			if exm > 15 {
				break
			}
		}
		exm >>= 1
	}

	// Directory: 2 blocks by default; encode in AL0/AL1
	dirBlocks := 2
	drm := (dirBlocks * blockSize / 32) - 1
	al0 := byte(0)
	for i := 0; i < dirBlocks && i < 8; i++ {
		al0 |= 0x80 >> i
	}

	return DiskParams{
		SPT:       spt,
		BSH:       bsh,
		BLM:       blm,
		EXM:       exm,
		DSM:       dsm,
		DRM:       drm,
		AL0:       al0,
		AL1:       0,
		CKS:       (drm + 1) / 4,
		OFF:       systemTracks,
		PSH:       psh,
		PHM:       phm,
		BigBlocks: bigBlocks,
	}
}

// ----- Directory entries -----

const DirEntrySize = 32

// Status values for directory entries
const (
	StatusDeleted   = 0xE5
	StatusLabel     = 0x20 // CP/M 3 volume label
	StatusTimestamp = 0x21 // CP/M 3 date/time stamp entry
)

// Attribute high-bit flags in filename/ext bytes
const (
	AttrReadOnly = 0x80 // T1' in extension byte 0
	AttrSystem   = 0x80 // T2' in extension byte 1
	AttrArchive  = 0x80 // T3' in extension byte 2
)

// DirEntry represents a 32-byte CP/M directory entry (extent).
type DirEntry struct {
	Status byte
	Name   [8]byte
	Ext    [3]byte
	EX     byte   // extent number low
	S1     byte   // last record byte count (CP/M 3)
	S2     byte   // extent number high
	RC     byte   // record count in this extent
	AL     [16]byte
}

// Filename returns the trimmed filename without high bits.
func (e *DirEntry) Filename() string {
	name := make([]byte, 8)
	for i, b := range e.Name {
		name[i] = b &^ 0x80
	}
	return strings.TrimRight(string(name), " ")
}

// Extension returns the trimmed extension without high bits.
func (e *DirEntry) Extension() string {
	ext := make([]byte, 3)
	for i, b := range e.Ext {
		ext[i] = b &^ 0x80
	}
	return strings.TrimRight(string(ext), " ")
}

// FullName returns "FILENAME.EXT" or "FILENAME" if no extension.
func (e *DirEntry) FullName() string {
	name := e.Filename()
	ext := e.Extension()
	if ext == "" {
		return name
	}
	return name + "." + ext
}

// ExtentNumber returns the full 14-bit extent number.
func (e *DirEntry) ExtentNumber() int {
	return int(e.EX) | int(e.S2&0x3F)<<5
}

// IsDeleted reports whether the entry is deleted.
func (e *DirEntry) IsDeleted() bool { return e.Status == StatusDeleted }

// IsActive reports whether the entry belongs to a live user file.
func (e *DirEntry) IsActive() bool { return e.Status <= 0x1F }

// UserNumber returns the user area (0–15).
func (e *DirEntry) UserNumber() int { return int(e.Status & 0x0F) }

// ReadOnly reports whether the read-only attribute is set.
func (e *DirEntry) ReadOnly() bool { return e.Ext[0]&AttrReadOnly != 0 }

// System reports whether the system (hidden) attribute is set.
func (e *DirEntry) System() bool { return e.Ext[1]&AttrSystem != 0 }

// Blocks returns the list of allocated block numbers for this extent.
// For small disks (DSM ≤ 255) each byte is a block number;
// for large disks pairs of bytes form a 16-bit little-endian block number.
func (e *DirEntry) Blocks(bigBlocks bool) []int {
	var blocks []int
	if bigBlocks {
		for i := 0; i < 16; i += 2 {
			blk := int(e.AL[i]) | int(e.AL[i+1])<<8
			if blk == 0 {
				break
			}
			blocks = append(blocks, blk)
		}
	} else {
		for _, b := range e.AL {
			if b == 0 {
				break
			}
			blocks = append(blocks, int(b))
		}
	}
	return blocks
}

// ----- CP/M 3 timestamp entry -----

// Timestamp holds a CP/M 3 date/time stamp (from a 0x21 status entry).
type Timestamp struct {
	Date   time.Time
	HasTime bool
}

// cpmEpoch is the CP/M date epoch: days are counted from Dec 31, 1977.
var cpmEpoch = time.Date(1977, 12, 31, 0, 0, 0, 0, time.UTC)

func cpmDateToTime(days uint16, hour, min byte) time.Time {
	t := cpmEpoch.AddDate(0, 0, int(days))
	t = t.Add(time.Duration(fromBCD(hour)) * time.Hour)
	t = t.Add(time.Duration(fromBCD(min)) * time.Minute)
	return t
}

func fromBCD(b byte) int { return int(b>>4)*10 + int(b&0x0F) }

// TimestampEntry holds the three timestamps packed in a 0x21 directory slot.
type TimestampEntry struct {
	Create [3]Timestamp // create timestamps for entries at positions 4k, 4k+1, 4k+2
	Access [3]Timestamp // last access/modify timestamps
}

// ParseTimestamp parses a 32-byte 0x21 timestamp directory entry.
// Layout (after status byte): 3 × (create_date[2] + create_hour + create_min + access_date[2] + access_hour + access_min)
func ParseTimestamp(raw [32]byte) TimestampEntry {
	var ts TimestampEntry
	off := 1
	for i := 0; i < 3; i++ {
		createDays := uint16(raw[off]) | uint16(raw[off+1])<<8
		createHour := raw[off+2]
		createMin := raw[off+3]
		accessDays := uint16(raw[off+4]) | uint16(raw[off+5])<<8
		accessHour := raw[off+6]
		accessMin := raw[off+7]
		off += 8

		if createDays > 0 {
			ts.Create[i] = Timestamp{Date: cpmDateToTime(createDays, createHour, createMin), HasTime: true}
		}
		if accessDays > 0 {
			ts.Access[i] = Timestamp{Date: cpmDateToTime(accessDays, accessHour, accessMin), HasTime: true}
		}
	}
	return ts
}

// ----- Filesystem reader -----

// FS provides CP/M 3 filesystem access on top of a DiskImage.
type FS struct {
	img    DiskImage
	params DiskParams
}

// NewFS wraps a DiskImage with CP/M 3 filesystem access.
func NewFS(img DiskImage, params DiskParams) *FS {
	return &FS{img: img, params: params}
}

// physAddress translates a logical 128-byte record number to (track, head,
// physical sector ID, byte offset within sector), applying the BIOS skew
// table when one is set on the DPB.
func (fs *FS) physAddress(lsn int) (track, head, sector, offset int) {
	g := fs.img.Geometry()
	physPerLog := g.SectorSize / 128
	physLSN := lsn / physPerLog
	offset = (lsn % physPerLog) * 128

	sectorsPerTrack := g.Sectors
	track = fs.params.OFF + physLSN/sectorsPerTrack
	if g.Heads > 1 {
		head = track / g.Tracks
		track = track % g.Tracks
	}
	secInTrack := physLSN % sectorsPerTrack
	if skew := fs.params.Skew; len(skew) > 0 {
		// Skew table is indexed by logical sector within track (in physical
		// sector-size units), and yields the 1-based physical sector ID.
		sector = skew[secInTrack%len(skew)]
	} else {
		sector = secInTrack + 1
	}
	return
}

// ReadRawSector reads a logical 128-byte CP/M record by LSN (logical sector number).
func (fs *FS) ReadRawSector(lsn int) ([]byte, error) {
	track, head, sector, offset := fs.physAddress(lsn)
	data, err := fs.img.ReadSector(track, head, sector)
	if err != nil {
		return nil, err
	}
	if offset+128 > len(data) {
		return nil, fmt.Errorf("FS: offset %d+128 exceeds sector size %d", offset, len(data))
	}
	return data[offset : offset+128], nil
}

// ReadDirectory reads all raw directory entries from the disk.
func (fs *FS) ReadDirectory() ([]DirEntry, error) {
	numEntries := fs.params.DRM + 1
	entries := make([]DirEntry, numEntries)

	for i := 0; i < numEntries; i++ {
		lsn := i * DirEntrySize / 128
		off := (i * DirEntrySize) % 128
		sector, err := fs.ReadRawSector(lsn)
		if err != nil {
			return nil, fmt.Errorf("directory entry %d: %w", i, err)
		}
		raw := sector[off : off+DirEntrySize]
		entries[i].Status = raw[0]
		copy(entries[i].Name[:], raw[1:9])
		copy(entries[i].Ext[:], raw[9:12])
		entries[i].EX = raw[12]
		entries[i].S1 = raw[13]
		entries[i].S2 = raw[14]
		entries[i].RC = raw[15]
		copy(entries[i].AL[:], raw[16:32])
	}
	return entries, nil
}

// ListFiles returns one entry per unique active file on the given user (0–15, or -1 for all).
// It collapses all extents of the same file into a single FileInfo.
func (fs *FS) ListFiles(user int) ([]FileInfo, error) {
	entries, err := fs.ReadDirectory()
	if err != nil {
		return nil, err
	}

	type key struct {
		user int
		name string
	}
	seen := map[key]*FileInfo{}
	var order []key

	for i, e := range entries {
		if !e.IsActive() {
			continue
		}
		if user >= 0 && e.UserNumber() != user {
			continue
		}
		k := key{e.UserNumber(), e.FullName()}
		fi, exists := seen[k]
		if !exists {
			fi = &FileInfo{
				User:     e.UserNumber(),
				Name:     e.Filename(),
				Ext:      e.Extension(),
				ReadOnly: e.ReadOnly(),
				System:   e.System(),
			}
			seen[k] = fi
			order = append(order, k)
		}

		// File size = highest logical extent × 128 records + RC of that
		// extent. Earlier extents are implied full. Summing RC across
		// all entries undercounts by one full extent per non-last entry.
		extRecs := e.ExtentNumber()*128 + int(e.RC)
		if extRecs > fi.Records {
			fi.Records = extRecs
		}

		// CP/M 3 timestamps: the 4th entry in each group of 4 holds timestamps
		// for the 3 preceding entries.
		tsSlot := i & 3
		tsIdx := i - tsSlot
		if tsSlot < 3 && tsIdx+3 < len(entries) {
			tsEntry := entries[tsIdx+3]
			if tsEntry.Status == StatusTimestamp {
				var raw [32]byte
				raw[0] = tsEntry.Status
				copy(raw[1:], tsEntry.Name[:])
				copy(raw[9:], tsEntry.Ext[:])
				raw[12] = tsEntry.EX
				raw[13] = tsEntry.S1
				raw[14] = tsEntry.S2
				raw[15] = tsEntry.RC
				copy(raw[16:], tsEntry.AL[:])
				ts := ParseTimestamp(raw)
				if ts.Create[tsSlot].HasTime {
					fi.Created = ts.Create[tsSlot].Date
					fi.HasTimestamp = true
				}
				if ts.Access[tsSlot].HasTime {
					fi.Modified = ts.Access[tsSlot].Date
				}
			}
		}
	}

	result := make([]FileInfo, 0, len(order))
	for _, k := range order {
		result = append(result, *seen[k])
	}
	return result, nil
}

// FileInfo summarises a CP/M file (all extents collapsed).
type FileInfo struct {
	User         int
	Name         string
	Ext          string
	Records      int // total 128-byte records
	ReadOnly     bool
	System       bool
	HasTimestamp bool
	Created      time.Time
	Modified     time.Time
}

// Size returns the approximate file size in bytes.
func (f *FileInfo) Size() int { return f.Records * 128 }

// FullName returns "NAME.EXT" or "NAME".
func (f *FileInfo) FullName() string {
	if f.Ext == "" {
		return f.Name
	}
	return f.Name + "." + f.Ext
}
