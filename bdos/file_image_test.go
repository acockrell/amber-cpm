package bdos

import (
	"os"
	"testing"

	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

// mountBlankImageDrive mounts a freshly-formatted (0xE5-filled) Osborne
// 1A DD image on drive A and returns the BDOS wired to it.
func mountBlankImageDrive(t *testing.T) (*BDOS, *z80.CPU, *memory.Memory) {
	t.Helper()
	geom := disk.Geometry{Tracks: 40, Heads: 1, Sectors: 5, SectorSize: 1024}

	f, err := os.CreateTemp("", "cpm-bdos-img-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	t.Cleanup(func() { os.Remove(path) })
	blank := make([]byte, geom.TotalBytes())
	for i := range blank {
		blank[i] = 0xE5
	}
	if _, err := f.Write(blank); err != nil {
		t.Fatal(err)
	}
	f.Close()

	img, err := disk.OpenIMG(path, false, geom)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { img.Close() })

	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)
	b.Mount(0, disk.NewDrive(img, 0))
	return b, cpu, mem
}

func writeTestFCB(mem *memory.Memory, addr uint16, name, ext string) {
	mem.Write(addr, 0) // current drive
	for i := 0; i < 8; i++ {
		c := byte(' ')
		if i < len(name) {
			c = name[i]
		}
		mem.Write(addr+1+uint16(i), c)
	}
	for i := 0; i < 3; i++ {
		c := byte(' ')
		if i < len(ext) {
			c = ext[i]
		}
		mem.Write(addr+9+uint16(i), c)
	}
	for i := uint16(12); i < 36; i++ {
		mem.Write(addr+i, 0)
	}
}

// TestMakeWriteCloseReopenOnImage drives the real BDOS function sequence
// a period program uses to create a file on a disk image: fn 22 (Make),
// fn 21 ×130 (Write Sequential, crossing an extent boundary), fn 16
// (Close), then fn 15 (Open) + fn 20 (Read Sequential) to verify the data
// and metadata survived.
func TestMakeWriteCloseReopenOnImage(t *testing.T) {
	b, cpu, mem := mountBlankImageDrive(t)
	const fcbAddr = uint16(0x005C)
	const dma = uint16(0x0080)
	const numRecs = 130 // > 128 → second extent on Osborne 1A DD (EXM=0)

	writeTestFCB(mem, fcbAddr, "NEWFILE", "DAT")
	cpu.C = 22
	cpu.D = byte(fcbAddr >> 8)
	cpu.E = byte(fcbAddr & 0xFF)
	b.Dispatch()
	if cpu.A != 0 {
		t.Fatalf("fn 22 (Make File) on image drive: A=%#02x, want 0", cpu.A)
	}

	for i := 0; i < numRecs; i++ {
		for j := uint16(0); j < 128; j++ {
			mem.Write(dma+j, byte(i)^byte(j))
		}
		cpu.C = 21
		cpu.D = byte(fcbAddr >> 8)
		cpu.E = byte(fcbAddr & 0xFF)
		b.Dispatch()
		if cpu.A != 0 {
			t.Fatalf("fn 21 (Write Sequential) record %d: A=%#02x, want 0", i, cpu.A)
		}
	}

	cpu.C = 16
	cpu.D = byte(fcbAddr >> 8)
	cpu.E = byte(fcbAddr & 0xFF)
	b.Dispatch()

	// Reopen with a fresh FCB and read everything back.
	writeTestFCB(mem, fcbAddr, "NEWFILE", "DAT")
	cpu.C = 15
	cpu.D = byte(fcbAddr >> 8)
	cpu.E = byte(fcbAddr & 0xFF)
	b.Dispatch()
	if cpu.A != 0 {
		t.Fatalf("fn 15 (Open) after close: A=%#02x, want 0", cpu.A)
	}

	for i := 0; i < numRecs; i++ {
		cpu.C = 20
		cpu.D = byte(fcbAddr >> 8)
		cpu.E = byte(fcbAddr & 0xFF)
		b.Dispatch()
		if cpu.A != 0 {
			t.Fatalf("fn 20 (Read Sequential) record %d: A=%#02x, want 0", i, cpu.A)
		}
		for j := uint16(0); j < 128; j++ {
			if got := mem.Read(dma + j); got != byte(i)^byte(j) {
				t.Fatalf("record %d byte %d = %#02x, want %#02x", i, j, got, byte(i)^byte(j))
			}
		}
	}

	// One past the end must report EOF (0x01).
	cpu.C = 20
	cpu.D = byte(fcbAddr >> 8)
	cpu.E = byte(fcbAddr & 0xFF)
	b.Dispatch()
	if cpu.A != 0x01 {
		t.Errorf("fn 20 past EOF: A=%#02x, want 0x01", cpu.A)
	}
}

// TestSaveFileLoadFileImageRoundTrip pins the Go-level API path SUBMIT and
// CCP SAVE use ($$$.SUB create/shorten) against an image drive.
func TestSaveFileLoadFileImageRoundTrip(t *testing.T) {
	b, _, _ := mountBlankImageDrive(t)

	data := make([]byte, 256) // two records
	for i := range data {
		data[i] = byte(i * 7)
	}
	if err := b.SaveFile(0, 0, "$$$.SUB", data); err != nil {
		t.Fatalf("SaveFile to image drive: %v", err)
	}
	got, err := b.LoadFileRaw(0, 0, "$$$.SUB")
	if err != nil {
		t.Fatalf("LoadFileRaw: %v", err)
	}
	if len(got) != len(data) {
		t.Fatalf("LoadFileRaw length = %d, want %d", len(got), len(data))
	}
	for i := range data {
		if got[i] != data[i] {
			t.Fatalf("byte %d = %#02x, want %#02x", i, got[i], data[i])
		}
	}

	// Shorten (replace) — the SUBMIT pop path.
	if err := b.SaveFile(0, 0, "$$$.SUB", data[:128]); err != nil {
		t.Fatalf("SaveFile shorten: %v", err)
	}
	got, err = b.LoadFileRaw(0, 0, "$$$.SUB")
	if err != nil || len(got) != 128 {
		t.Fatalf("after shorten: len=%d err=%v, want 128 records bytes", len(got), err)
	}

	// Delete; file must vanish.
	if n, err := b.DeleteFiles(0, 0, "$$$.SUB"); err != nil || n == 0 {
		t.Fatalf("DeleteFiles: n=%d err=%v", n, err)
	}
	if _, err := b.LoadFileRaw(0, 0, "$$$.SUB"); err == nil {
		t.Fatal("LoadFileRaw found $$$.SUB after delete")
	}
}
