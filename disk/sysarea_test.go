package disk

import (
	"bytes"
	"os"
	"testing"
)

// makeSysAreaIMG creates a small in-memory IMG with each sector filled
// with a recognisable byte pattern so we can verify ReadSysArea reads
// sectors in the right order and crosses track boundaries.
func makeSysAreaIMG(t *testing.T, geom Geometry) DiskImage {
	t.Helper()
	f, err := os.CreateTemp("", "sysarea-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	t.Cleanup(func() { os.Remove(path) })

	if err := f.Truncate(int64(geom.TotalBytes())); err != nil {
		t.Fatal(err)
	}
	f.Close()

	img, err := OpenIMG(path, false, geom)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { img.Close() })

	// Tag every sector with a unique signature:
	// byte 0 = track, byte 1 = sector. Rest is zero.
	for track := 0; track < geom.Tracks; track++ {
		for sec := 1; sec <= geom.Sectors; sec++ {
			buf := make([]byte, geom.SectorSize)
			buf[0] = byte(track)
			buf[1] = byte(sec)
			if err := img.WriteSector(track, 0, sec, buf); err != nil {
				t.Fatal(err)
			}
		}
	}
	return img
}

// Osborne 1 SSSD geometry: 40 tracks, 1 head, 10 sectors, 256 bytes/sector.
// Matches the canonical Osborne 1 disk in disk/known_dpb.go.
func TestReadSysAreaSSSD(t *testing.T) {
	geom := Geometry{Tracks: 40, Heads: 1, Sectors: 10, SectorSize: 256}
	img := makeSysAreaIMG(t, geom)

	// Read all of track 0 (10 sectors × 256 bytes = 2560 bytes).
	got, err := ReadSysArea(img, 0, 1, 10*256)
	if err != nil {
		t.Fatalf("ReadSysArea: %v", err)
	}
	if len(got) != 10*256 {
		t.Fatalf("len = %d, want %d", len(got), 10*256)
	}
	for sec := 1; sec <= 10; sec++ {
		off := (sec - 1) * 256
		if got[off] != 0 || got[off+1] != byte(sec) {
			t.Errorf("sector %d: signature (track=%d sector=%d), want (0,%d)",
				sec, got[off], got[off+1], sec)
		}
	}
}

func TestReadSysAreaCrossesTrack(t *testing.T) {
	geom := Geometry{Tracks: 4, Heads: 1, Sectors: 10, SectorSize: 256}
	img := makeSysAreaIMG(t, geom)

	// Start at track 2, sector 8; read 5 sectors so it crosses into track 3.
	got, err := ReadSysArea(img, 2, 8, 5*256)
	if err != nil {
		t.Fatalf("ReadSysArea: %v", err)
	}
	expect := []struct{ track, sector byte }{
		{2, 8}, {2, 9}, {2, 10}, {3, 1}, {3, 2},
	}
	for i, want := range expect {
		off := i * 256
		if got[off] != want.track || got[off+1] != want.sector {
			t.Errorf("slice %d: (track=%d sector=%d), want (%d,%d)",
				i, got[off], got[off+1], want.track, want.sector)
		}
	}
}

func TestReadSysAreaPartialFinalSector(t *testing.T) {
	geom := Geometry{Tracks: 2, Heads: 1, Sectors: 10, SectorSize: 256}
	img := makeSysAreaIMG(t, geom)

	// Read 256 + 100 bytes — should pull all of sector 1 and the first
	// 100 bytes of sector 2.
	got, err := ReadSysArea(img, 0, 1, 256+100)
	if err != nil {
		t.Fatalf("ReadSysArea: %v", err)
	}
	if len(got) != 256+100 {
		t.Fatalf("len = %d, want %d", len(got), 256+100)
	}
	if got[0] != 0 || got[1] != 1 {
		t.Errorf("first sector signature wrong: (%d,%d)", got[0], got[1])
	}
	if got[256] != 0 || got[257] != 2 {
		t.Errorf("partial sector signature wrong: (%d,%d)", got[256], got[257])
	}
}

func TestReadSysAreaRejectsBadInputs(t *testing.T) {
	geom := Geometry{Tracks: 2, Heads: 1, Sectors: 10, SectorSize: 256}
	img := makeSysAreaIMG(t, geom)

	if _, err := ReadSysArea(nil, 0, 1, 10); err == nil {
		t.Error("nil image: expected error")
	}
	if _, err := ReadSysArea(img, 0, 0, 10); err == nil {
		t.Error("sector 0: expected error")
	}
	if _, err := ReadSysArea(img, 0, geom.Sectors+1, 10); err == nil {
		t.Error("sector past end: expected error")
	}
	if data, err := ReadSysArea(img, 0, 1, 0); err != nil || data != nil {
		t.Errorf("count=0: got (%v, %v), want (nil, nil)", data, err)
	}
	if _, err := ReadSysArea(img, geom.Tracks-1, 1, 10*geom.Sectors*geom.SectorSize); err == nil {
		t.Error("read past end of disk: expected error")
	}
}

// Quick sanity check: a 256-byte block of zeros in the middle of a tagged
// sector still round-trips cleanly so signature tagging in the helper
// doesn't accidentally drop pad bytes.
func TestReadSysAreaPreservesZeros(t *testing.T) {
	geom := Geometry{Tracks: 2, Heads: 1, Sectors: 4, SectorSize: 256}
	img := makeSysAreaIMG(t, geom)

	got, err := ReadSysArea(img, 0, 1, 256)
	if err != nil {
		t.Fatalf("ReadSysArea: %v", err)
	}
	if !bytes.Equal(got[2:], make([]byte, 254)) {
		t.Error("expected zero padding after signature bytes")
	}
}
