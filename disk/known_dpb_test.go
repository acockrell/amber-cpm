package disk

import "testing"

func TestKnownDPB_Osborne1SSSD(t *testing.T) {
	g := Geometry{Tracks: 40, Heads: 1, Sectors: 10, SectorSize: 256}
	p, ok := KnownDPB(g)
	if !ok {
		t.Fatal("expected Osborne 1 SSSD to be a known format")
	}
	if p.BSH != 4 || p.BLM != 15 {
		t.Errorf("BSH/BLM = %d/%d, want 4/15 (2 KB blocks)", p.BSH, p.BLM)
	}
	if p.DSM != 45 {
		t.Errorf("DSM = %d, want 45", p.DSM)
	}
	if p.AL0 != 0x80 {
		t.Errorf("AL0 = %#x, want 0x80 (1 dir block)", p.AL0)
	}
	want := []int{1, 3, 5, 7, 9, 2, 4, 6, 8, 10}
	if len(p.Skew) != len(want) {
		t.Fatalf("Skew = %v, want %v", p.Skew, want)
	}
	for i, v := range want {
		if p.Skew[i] != v {
			t.Errorf("Skew[%d] = %d, want %d", i, p.Skew[i], v)
		}
	}
	if p.OFF != 3 {
		t.Errorf("OFF = %d, want 3", p.OFF)
	}
}

func TestKnownDPB_OsborneExecDD(t *testing.T) {
	g := Geometry{Tracks: 40, Heads: 1, Sectors: 5, SectorSize: 1024}
	p, ok := KnownDPB(g)
	if !ok {
		t.Fatal("expected Osborne Executive DD to be a known format")
	}
	if p.DSM != 184 {
		t.Errorf("DSM = %d, want 184", p.DSM)
	}
}

func TestKnownDPB_UnknownGeometry(t *testing.T) {
	g := Geometry{Tracks: 77, Heads: 1, Sectors: 26, SectorSize: 128} // 8" SD
	if _, ok := KnownDPB(g); ok {
		t.Error("expected 8\" SSSD to be unknown (not in table)")
	}
}

func TestNewDrive_UsesKnownDPBWhenGeometryMatches(t *testing.T) {
	// Build an Osborne 1 SSSD image with a real directory at track 3.
	img := makeOsborne1Image(t, 3)
	drv := NewDrive(img, 0)

	want, _ := KnownDPB(img.Geometry())
	if drv.Params.BSH != want.BSH || drv.Params.DRM != want.DRM {
		t.Errorf("NewDrive used derived DPB (BSH=%d DRM=%d), want known (BSH=%d DRM=%d)",
			drv.Params.BSH, drv.Params.DRM, want.BSH, want.DRM)
	}
}

func TestNewDrive_FallsBackWhenKnownDPBHasNoDirectory(t *testing.T) {
	// Same Osborne 1 SSSD geometry, but planted directory at offset 2 instead
	// of the canonical 3. KnownDPB's OFF=3 should yield no clean entries →
	// fall back to detection, which lands on 2.
	img := makeOsborne1Image(t, 2)
	drv := NewDrive(img, 0)

	if drv.Params.OFF != 2 {
		t.Errorf("OFF = %d, want 2 (fallback to detection)", drv.Params.OFF)
	}
}
