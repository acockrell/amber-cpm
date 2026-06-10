package disk

import (
	"bytes"
	"os"
	"testing"
)

// buildTestIMD assembles a minimal 2-track IMD: header, mode 0, 256-byte
// sectors, two sectors per track, all compressed 0xE5 fill.
func buildTestIMD(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("IMD 1.18: amber test image\r\n")
	b.WriteByte(0x1A)
	for cyl := 0; cyl < 2; cyl++ {
		b.Write([]byte{0x00, byte(cyl), 0x00, 2, 1}) // mode, cyl, head, nsec, size code 1 (256)
		b.Write([]byte{1, 2})                        // sector numbering map
		for s := 0; s < 2; s++ {
			b.Write([]byte{0x02, 0xE5}) // compressed, fill 0xE5
		}
	}

	f, err := os.CreateTemp("", "cpm-imd-*.imd")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	t.Cleanup(func() { os.Remove(path) })
	if _, err := f.Write(b.Bytes()); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return path
}

// TestIMDWriteBackPersists writes a sector, reopens the file from disk,
// and expects the data to still be there — the write-back path.
func TestIMDWriteBackPersists(t *testing.T) {
	path := buildTestIMD(t)

	img, err := OpenIMD(path, false)
	if err != nil {
		t.Fatalf("OpenIMD: %v", err)
	}

	payload := make([]byte, 256)
	for i := range payload {
		payload[i] = byte(i)
	}
	if err := img.WriteSector(1, 0, 2, payload); err != nil {
		t.Fatalf("WriteSector: %v", err)
	}

	// Fresh open — only what hit the file counts.
	img2, err := OpenIMD(path, true)
	if err != nil {
		t.Fatalf("reopen after write-back: %v", err)
	}
	got, err := img2.ReadSector(1, 0, 2)
	if err != nil {
		t.Fatalf("ReadSector after reopen: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("written sector did not survive the file round-trip")
	}

	// Untouched sectors keep their fill — and the header survives.
	other, err := img2.ReadSector(0, 0, 1)
	if err != nil {
		t.Fatalf("ReadSector untouched: %v", err)
	}
	for _, c := range other {
		if c != 0xE5 {
			t.Fatal("untouched sector corrupted by write-back")
		}
	}
	raw, _ := os.ReadFile(path)
	if !bytes.HasPrefix(raw, []byte("IMD 1.18: amber test image")) {
		t.Error("IMD ASCII header not preserved by write-back")
	}
}

// TestIMDReadOnlyRefusesWrite pins that a read-only mount can't dirty the file.
func TestIMDReadOnlyRefusesWrite(t *testing.T) {
	path := buildTestIMD(t)
	img, err := OpenIMD(path, true)
	if err != nil {
		t.Fatalf("OpenIMD: %v", err)
	}
	if err := img.WriteSector(0, 0, 1, make([]byte, 256)); err == nil {
		t.Fatal("WriteSector succeeded on read-only IMD")
	}
}
