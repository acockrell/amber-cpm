package disk

import (
	"math/rand"
	"os"
	"testing"
)

// makeOsborne1Image builds a 40×1×10×256 raw image with a valid CP/M
// directory planted at the given system-track offset. Tracks before the
// directory are filled with boot-loader-looking junk; the directory area
// holds a handful of real entries; everything after is zeroed.
func makeOsborne1Image(t *testing.T, sysTracks int) DiskImage {
	t.Helper()
	geom := Geometry{Tracks: 40, Heads: 1, Sectors: 10, SectorSize: 256}

	f, err := os.CreateTemp("", "cpm-detect-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	t.Cleanup(func() { os.Remove(path) })

	total := int64(geom.TotalBytes())
	if err := f.Truncate(total); err != nil {
		t.Fatal(err)
	}

	// Fill the system area (tracks 0..sysTracks-1) with junk that looks
	// boot-loader-ish: a mix of Z80 opcodes, padding, and stray ASCII.
	r := rand.New(rand.NewSource(42))
	junk := make([]byte, sysTracks*geom.Sectors*geom.SectorSize)
	for i := range junk {
		switch r.Intn(4) {
		case 0:
			junk[i] = 0xFF
		case 1:
			junk[i] = 0x00
		case 2:
			junk[i] = byte(0xC3 + r.Intn(16)) // JP / RET / CALL family
		default:
			junk[i] = byte(0x20 + r.Intn(0x5F)) // printable ASCII
		}
	}
	if _, err := f.WriteAt(junk, 0); err != nil {
		t.Fatal(err)
	}
	f.Close()

	img, err := OpenIMG(path, false, geom)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { img.Close() })

	// Plant directory entries directly at the first physical sector of the
	// directory area (track = sysTracks, sector 1). With 256-byte physical
	// sectors that holds 8 × 32-byte directory entries.
	plant := []DirEntry{
		makeEntry(0, "DBASE   ", "COM", 0x0C),
		makeEntry(0, "REPORT  ", "TXT", 0x08),
		makeEntry(0, "AUTOEXEC", "SUB", 0x04),
		makeEntry(1, "NOTES   ", "DAT", 0x10),
	}
	buf := make([]byte, geom.SectorSize)
	for i := range buf {
		buf[i] = 0xE5 // free
	}
	for i, e := range plant {
		off := i * DirEntrySize
		buf[off] = e.Status
		copy(buf[off+1:off+9], e.Name[:])
		copy(buf[off+9:off+12], e.Ext[:])
		buf[off+12] = e.EX
		buf[off+13] = e.S1
		buf[off+14] = e.S2
		buf[off+15] = e.RC
		copy(buf[off+16:off+32], e.AL[:])
	}
	if err := img.WriteSector(sysTracks, 0, 1, buf); err != nil {
		t.Fatalf("plant directory: %v", err)
	}

	return img
}

func makeEntry(user int, name, ext string, rc byte) DirEntry {
	var e DirEntry
	e.Status = byte(user & 0x0F)
	copy(e.Name[:], []byte(name))
	copy(e.Ext[:], []byte(ext))
	e.RC = rc
	e.AL[0] = 0x02 // arbitrary non-zero block ref
	return e
}

func TestDetectSystemTracks(t *testing.T) {
	cases := []int{0, 1, 2, 3, 4}
	for _, want := range cases {
		want := want
		t.Run("", func(t *testing.T) {
			img := makeOsborne1Image(t, want)
			got := DetectSystemTracks(img)
			if got != want {
				t.Errorf("DetectSystemTracks = %d, want %d", got, want)
			}
		})
	}
}

func TestCountCleanEntriesRejectsBootJunk(t *testing.T) {
	// Boot-loader 0xFF padding extents shouldn't count as clean.
	entries := []DirEntry{
		{Status: 0x00, RC: 0xFF}, // status active, all-0xFF rest
	}
	for i := range entries[0].Name {
		entries[0].Name[i] = 0xFF
	}
	for i := range entries[0].Ext {
		entries[0].Ext[i] = 0xFF
	}
	if n := countCleanEntries(entries); n != 0 {
		t.Errorf("countCleanEntries on FF junk = %d, want 0", n)
	}
}

func TestCountCleanEntriesAcceptsRealFile(t *testing.T) {
	e := makeEntry(0, "DBASE   ", "COM", 0x0C)
	if n := countCleanEntries([]DirEntry{e}); n != 1 {
		t.Errorf("countCleanEntries on real entry = %d, want 1", n)
	}
}

func TestCountCleanEntriesAttrBitsOnExtension(t *testing.T) {
	// Read-only / system bits set on the extension are legitimate.
	e := makeEntry(0, "READONLY", "TXT", 0x01)
	e.Ext[0] |= 0x80 // R/O
	e.Ext[1] |= 0x80 // SYS
	if n := countCleanEntries([]DirEntry{e}); n != 1 {
		t.Errorf("countCleanEntries with attr bits = %d, want 1", n)
	}
}

func TestPhysAddress_AppliesSkew(t *testing.T) {
	// Bare image — content irrelevant; we only check the address translation.
	img := makeOsborne1Image(t, 3)
	skewed := DiskParams{
		OFF:  3,
		Skew: []int{1, 3, 5, 7, 9, 2, 4, 6, 8, 10},
	}
	fs := NewFS(img, skewed)

	// Logical record 0 within data area → first half of physical sector ID 1.
	if _, _, sec, off := fs.physAddress(0); sec != 1 || off != 0 {
		t.Errorf("lsn 0 → sec=%d off=%d, want 1/0", sec, off)
	}
	// Logical record 4 → physLSN 2 → skew[2] = 5.
	if _, _, sec, _ := fs.physAddress(4); sec != 5 {
		t.Errorf("lsn 4 → sec=%d, want 5 (skew[2])", sec)
	}
	// Logical record 16 → physLSN 8 → skew[8] = 8 (the DBASE.COM block-1 case).
	if _, _, sec, _ := fs.physAddress(16); sec != 8 {
		t.Errorf("lsn 16 → sec=%d, want 8 (skew[8])", sec)
	}

	// No skew = 1-based linear.
	linear := DiskParams{OFF: 3}
	fs = NewFS(img, linear)
	if _, _, sec, _ := fs.physAddress(16); sec != 9 {
		t.Errorf("no skew, lsn 16 → sec=%d, want 9", sec)
	}
}

func TestCountCleanEntriesRejectsHighBitInName(t *testing.T) {
	e := makeEntry(0, "BADNAME ", "BIN", 0x01)
	e.Name[2] |= 0x80 // name bytes don't legitimately carry attr bits
	if n := countCleanEntries([]DirEntry{e}); n != 0 {
		t.Errorf("countCleanEntries with high bit in name = %d, want 0", n)
	}
}
