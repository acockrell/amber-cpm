package bdos

import (
	"strings"

	"github.com/acockrell/amber-cpm/memory"
)

// FCB is the 36-byte File Control Block passed to BDOS file functions.
// Programs place an FCB at a known address (usually 0x005C for the first
// argument, 0x006C for the second) before calling BDOS.
const FCBSize = 36

type FCB struct {
	Drive byte     // 0=default, 1–16=A–P
	Name  [8]byte  // filename, space-padded, 7-bit ASCII; high bits = user attributes
	Ext   [3]byte  // extension; high bits = file attributes (RO, SYS, Archive)
	EX    byte     // extent number (low)
	S1    byte     // last record byte count (CP/M 3) / reserved (CP/M 2.2)
	S2    byte     // extent number (high 3 bits)
	RC    byte     // record count in this extent
	AL    [16]byte // block allocation map
	CR    byte     // current record for sequential access
	R     [3]byte  // random record number (24-bit little-endian)
}

// ReadFCB reads an FCB from memory at addr.
func ReadFCB(mem *memory.Memory, addr uint16) FCB {
	raw := mem.Slice(addr, FCBSize)
	var f FCB
	f.Drive = raw[0]
	copy(f.Name[:], raw[1:9])
	copy(f.Ext[:], raw[9:12])
	f.EX = raw[12]
	f.S1 = raw[13]
	f.S2 = raw[14]
	f.RC = raw[15]
	copy(f.AL[:], raw[16:32])
	f.CR = raw[32]
	copy(f.R[:], raw[33:36])
	return f
}

// WriteFCB writes an FCB back to memory at addr.
func WriteFCB(mem *memory.Memory, addr uint16, f FCB) {
	raw := mem.Slice(addr, FCBSize)
	raw[0] = f.Drive
	copy(raw[1:9], f.Name[:])
	copy(raw[9:12], f.Ext[:])
	raw[12] = f.EX
	raw[13] = f.S1
	raw[14] = f.S2
	raw[15] = f.RC
	copy(raw[16:32], f.AL[:])
	raw[32] = f.CR
	copy(raw[33:36], f.R[:])
}

// Filename returns the trimmed filename string (no high bits, no padding).
func (f *FCB) Filename() string {
	b := make([]byte, 8)
	for i, c := range f.Name {
		b[i] = c &^ 0x80
	}
	return strings.TrimRight(string(b), " ")
}

// Extension returns the trimmed extension string.
func (f *FCB) Extension() string {
	b := make([]byte, 3)
	for i, c := range f.Ext {
		b[i] = c &^ 0x80
	}
	return strings.TrimRight(string(b), " ")
}

// FullName returns "NAME.EXT" or "NAME".
func (f *FCB) FullName() string {
	name := f.Filename()
	ext := f.Extension()
	if ext == "" {
		return name
	}
	return name + "." + ext
}

// DriveIndex returns 0-based drive index (0=A). If Drive==0, uses defaultDrive.
func (f *FCB) DriveIndex(defaultDrive int) int {
	if f.Drive == 0 {
		return defaultDrive
	}
	return int(f.Drive) - 1
}

// ExtentNumber returns the full 14-bit extent number.
func (f *FCB) ExtentNumber() int {
	return int(f.EX) | int(f.S2&0x3F)<<5
}

// RandomRecord returns the 24-bit random record number.
func (f *FCB) RandomRecord() int {
	return int(f.R[0]) | int(f.R[1])<<8 | int(f.R[2])<<16
}

// SetRandomRecord stores a 24-bit random record number.
func (f *FCB) SetRandomRecord(n int) {
	f.R[0] = byte(n)
	f.R[1] = byte(n >> 8)
	f.R[2] = byte(n >> 16)
}

// FillFromName populates Name and Ext from "FILENAME.EXT" or "FILENAME".
// Wildcard characters (?, *) are preserved.
func (f *FCB) FillFromName(name string) {
	for i := range f.Name {
		f.Name[i] = ' '
	}
	for i := range f.Ext {
		f.Ext[i] = ' '
	}

	dot := strings.IndexByte(name, '.')
	var base, ext string
	if dot >= 0 {
		base = name[:dot]
		ext = name[dot+1:]
	} else {
		base = name
	}

	// Expand trailing * wildcard
	if strings.HasSuffix(base, "*") {
		base = base[:len(base)-1]
		for i := len(base); i < 8; i++ {
			base += "?"
		}
	}
	if strings.HasSuffix(ext, "*") {
		ext = ext[:len(ext)-1]
		for i := len(ext); i < 3; i++ {
			ext += "?"
		}
	}

	for i := 0; i < 8 && i < len(base); i++ {
		f.Name[i] = byte(base[i])
	}
	for i := 0; i < 3 && i < len(ext); i++ {
		f.Ext[i] = byte(ext[i])
	}
}

// MatchesName reports whether this FCB's name/ext matches candidate,
// respecting '?' wildcards.
func (f *FCB) MatchesName(name [8]byte, ext [3]byte) bool {
	for i := 0; i < 8; i++ {
		pat := f.Name[i] &^ 0x80
		if pat != '?' && pat != (name[i]&^0x80) {
			return false
		}
	}
	for i := 0; i < 3; i++ {
		pat := f.Ext[i] &^ 0x80
		if pat != '?' && pat != (ext[i]&^0x80) {
			return false
		}
	}
	return true
}
