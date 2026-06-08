package bios

import (
	"os"
	"testing"

	z80pkg "github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

// TestCPM22DiskRead drives a CP/M 2.2 BIOS READ end-to-end through the
// dispatcher and DiskIO state machine: SELDSK → SETTRK → SETSEC →
// SETDMA → READ, then verifies the DMA area in memory matches the
// sector that was written to the fixture image.
func TestCPM22DiskRead(t *testing.T) {
	// Small fixture image, easy to tag.
	geom := disk.Geometry{Tracks: 4, Heads: 1, Sectors: 10, SectorSize: 128}
	f, err := os.CreateTemp("", "cpm22-read-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	defer os.Remove(path)
	if err := f.Truncate(int64(geom.TotalBytes())); err != nil {
		t.Fatal(err)
	}
	f.Close()

	img, err := disk.OpenIMG(path, false, geom)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()

	// Stamp a recognisable pattern into track 2, sector 5.
	want := make([]byte, 128)
	for i := range want {
		want[i] = byte(i) ^ 0x5A
	}
	if err := img.WriteSector(2, 0, 5, want); err != nil {
		t.Fatal(err)
	}

	// Mount via DiskIO and wire CP/M 2.2 dispatch.
	mem := memory.New()
	cpu := z80pkg.New(mem)
	dio := NewDiskIO(mem)
	dio.Mount(0, disk.NewDrive(img, 0))

	NewCPM22().Dispatch(cpu, dio.Handlers())

	// SELDSK drive 0 (C=0, E=flags=0). Result returned in HL.
	cpu.C, cpu.E = 0, 0
	cpu.Out(uint16(PortSELDSK), cpu.C)
	if cpu.HL() == 0 {
		t.Fatalf("SELDSK returned 0 (drive A: not mounted?)")
	}

	// SETTRK 2, SETSEC 5, SETDMA 0x1000
	cpu.SetBC(2)
	cpu.Out(uint16(PortSETTRK), 0)
	cpu.SetBC(5)
	cpu.Out(uint16(PortSETSEC), 0)
	const dma = uint16(0x1000)
	cpu.SetBC(dma)
	cpu.Out(uint16(PortSETDMA), 0)

	// READ
	cpu.Out(uint16(PortREAD), 0)
	if cpu.A != 0 {
		t.Fatalf("READ status A=%#02x, want 0", cpu.A)
	}

	got := mem.Slice(dma, 128)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("DMA byte %d: got %#02x, want %#02x", i, got[i], want[i])
		}
	}
}

// TestCPM22DiskReadUnmountedDrive — SELDSK on an empty slot should
// return 0 in HL; subsequent READ should report error.
func TestCPM22DiskReadUnmountedDrive(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)
	dio := NewDiskIO(mem)
	NewCPM22().Dispatch(cpu, dio.Handlers())

	cpu.C, cpu.E = 3, 0 // drive D, not mounted
	cpu.Out(uint16(PortSELDSK), cpu.C)
	if hl := cpu.HL(); hl != 0 {
		t.Errorf("SELDSK on empty slot: HL=%#04x, want 0", hl)
	}
}

// TestCPM22HomeResetsTrack confirms HOME zeroes the active track.
func TestCPM22HomeResetsTrack(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)
	dio := NewDiskIO(mem)
	NewCPM22().Dispatch(cpu, dio.Handlers())

	// Fixture: tag track 0 sector 1 with 0xAA, track 3 sector 1 with 0xCC.
	geom := disk.Geometry{Tracks: 4, Heads: 1, Sectors: 10, SectorSize: 128}
	f, err := os.CreateTemp("", "cpm22-home-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	defer os.Remove(path)
	f.Truncate(int64(geom.TotalBytes()))
	f.Close()
	img, err := disk.OpenIMG(path, false, geom)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	t0 := make([]byte, 128)
	for i := range t0 {
		t0[i] = 0xAA
	}
	t3 := make([]byte, 128)
	for i := range t3 {
		t3[i] = 0xCC
	}
	img.WriteSector(0, 0, 1, t0)
	img.WriteSector(3, 0, 1, t3)

	dio.Mount(0, disk.NewDrive(img, 0))
	cpu.C, cpu.E = 0, 0
	cpu.Out(uint16(PortSELDSK), cpu.C)

	// Park on track 3, then HOME — next READ must land on track 0.
	cpu.SetBC(3)
	cpu.Out(uint16(PortSETTRK), 0)
	cpu.Out(uint16(PortHOME), 0)
	cpu.SetBC(1)
	cpu.Out(uint16(PortSETSEC), 0)
	const dma = uint16(0x2000)
	cpu.SetBC(dma)
	cpu.Out(uint16(PortSETDMA), 0)
	cpu.Out(uint16(PortREAD), 0)
	if got := mem.Read(dma); got != 0xAA {
		t.Errorf("HOME didn't reset track: read %#02x at DMA, want 0xAA (track 0)", got)
	}

}
