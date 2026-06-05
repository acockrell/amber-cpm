package disk

import (
	"os"
	"testing"
)

// TestIMGRoundtrip creates a small raw image, writes a sector, reads it back.
func TestIMGRoundtrip(t *testing.T) {
	f, err := os.CreateTemp("", "cpm-test-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	defer os.Remove(path)

	geom := Geometry{Tracks: 4, Heads: 1, Sectors: 5, SectorSize: 512}
	size := int64(geom.TotalBytes())
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	f.Close()

	img, err := OpenIMG(path, false, geom)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()

	want := make([]byte, 512)
	for i := range want {
		want[i] = byte(i)
	}
	if err := img.WriteSector(2, 0, 3, want); err != nil {
		t.Fatalf("WriteSector: %v", err)
	}

	got, err := img.ReadSector(2, 0, 3)
	if err != nil {
		t.Fatalf("ReadSector: %v", err)
	}
	for i, b := range got {
		if b != want[i] {
			t.Fatalf("byte %d: got %02X, want %02X", i, b, want[i])
		}
	}
}

func TestIMGReadOnly(t *testing.T) {
	f, err := os.CreateTemp("", "cpm-test-ro-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	defer os.Remove(path)

	geom := Geometry{Tracks: 2, Heads: 1, Sectors: 5, SectorSize: 512}
	f.Truncate(int64(geom.TotalBytes()))
	f.Close()

	img, err := OpenIMG(path, true, geom)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()

	if err := img.WriteSector(0, 0, 1, make([]byte, 512)); err == nil {
		t.Fatal("expected error writing to read-only image")
	}
}

func TestDeriveParams(t *testing.T) {
	// Osborne Executive: 40 tracks, 1 head, 5 sectors, 1024 bytes/sector
	geom := Geometry{Tracks: 40, Heads: 1, Sectors: 5, SectorSize: 1024}
	p := DeriveParams(geom, 2)

	if p.SPT <= 0 {
		t.Errorf("SPT = %d, want > 0", p.SPT)
	}
	if p.BlockSize() < 1024 {
		t.Errorf("block size = %d, want ≥ 1024", p.BlockSize())
	}
	if p.DSM <= 0 {
		t.Errorf("DSM = %d, want > 0", p.DSM)
	}
	// Osborne Executive disk is small enough for 8-bit block pointers
	if p.BigBlocks {
		t.Errorf("expected 8-bit block pointers for small Osborne disk")
	}
	t.Logf("Osborne Executive DPB: SPT=%d BSH=%d DSM=%d DRM=%d BlockSize=%d BigBlocks=%v",
		p.SPT, p.BSH, p.DSM, p.DRM, p.BlockSize(), p.BigBlocks)
}

func TestDeriveParamsHardDisk(t *testing.T) {
	// Kaypro 10: 306 tracks, 4 heads, 17 sectors, 512 bytes/sector = ~10MB
	geom := Geometry{Tracks: 306, Heads: 4, Sectors: 17, SectorSize: 512}
	p := DeriveParams(geom, 2)

	if !p.BigBlocks {
		t.Errorf("expected 16-bit block pointers for large hard disk")
	}
	if p.BlockSize() < 2048 {
		t.Errorf("block size = %d, want ≥ 2048 for hard disk", p.BlockSize())
	}
	t.Logf("Kaypro 10 DPB: SPT=%d BSH=%d DSM=%d DRM=%d BlockSize=%d BigBlocks=%v",
		p.SPT, p.BSH, p.DSM, p.DRM, p.BlockSize(), p.BigBlocks)
}

func TestDirEntryFullName(t *testing.T) {
	e := DirEntry{}
	copy(e.Name[:], "HELLO   ")
	copy(e.Ext[:], "COM")
	if got := e.FullName(); got != "HELLO.COM" {
		t.Errorf("FullName = %q, want %q", got, "HELLO.COM")
	}
}

func TestDirEntryNoExt(t *testing.T) {
	e := DirEntry{}
	copy(e.Name[:], "README  ")
	copy(e.Ext[:], "   ")
	if got := e.FullName(); got != "README" {
		t.Errorf("FullName = %q, want %q", got, "README")
	}
}

func TestTD0Decompress(t *testing.T) {
	// Simple test: compress a literal byte stream (all literal bits set)
	// Build a stream: ctrl=0xFF (8 literals), then 8 bytes
	input := []byte{0xFF, 'H', 'e', 'l', 'l', 'o', '!', ' ', 'Z'}
	out, err := td0Decompress(input)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{'H', 'e', 'l', 'l', 'o', '!', ' ', 'Z'}
	if string(out) != string(want) {
		t.Errorf("decompress = %q, want %q", out, want)
	}
}
