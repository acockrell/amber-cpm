package hw

import (
	"testing"

	"github.com/acockrell/amber-cpm/memory"
)

func testBus(keys ...byte) (*OsborneBus, *memory.Memory, *uint64) {
	mem := memory.New()
	cycles := uint64(0)
	queue := append([]byte(nil), keys...)
	rom := make([]byte, 4096)
	rom[0] = 0xC3 // recognizable monitor byte
	b := New(rom,
		func() uint64 { return cycles },
		func() (byte, bool) {
			if len(queue) == 0 {
				return 0, false
			}
			ch := queue[0]
			queue = queue[1:]
			return ch, true
		},
	)
	b.Install(mem)
	return b, mem, &cycles
}

func TestBankFlipFlops(t *testing.T) {
	b, mem, _ := testBus()

	mem.Write(0x0100, 0x42) // RAM under the shadow region
	if got := mem.Read(0x0100); got != 0x42 {
		t.Fatalf("normal mode read = %02X, want 42", got)
	}

	// ROM MODE on: low 16K becomes ROM/IO; RAM at 0x0100 hidden.
	if !b.Port(0x01) {
		t.Fatal("port 1 not claimed by bus")
	}
	if got := mem.Read(0x0000); got != 0xC3 {
		t.Errorf("ROM read = %02X, want C3", got)
	}
	mem.Write(0x0100, 0x99) // must be swallowed, not corrupt RAM
	if got := mem.Read(0x4000); got != 0 {
		t.Errorf("high RAM disturbed: %02X", got)
	}

	// ROM MODE off: RAM intact, including the address written during ROM MODE.
	b.Port(0x00)
	if got := mem.Read(0x0100); got != 0x42 {
		t.Errorf("RAM after ROM MODE = %02X, want 42 (write must not leak through)", got)
	}

	// Ports 4+ are not the bus's.
	if b.Port(0x04) || b.Port(0x80) {
		t.Error("bus claimed a non-bank port")
	}
}

func TestDimPlaneIsolation(t *testing.T) {
	b, mem, _ := testBus()

	mem.Write(0xF000, 'A') // char RAM
	b.Port(0x02)           // dim plane in
	mem.Write(0xF000, 0x80)
	if got := mem.Read(0xF000); got != 0x80 {
		t.Errorf("attr plane read = %02X, want 80", got)
	}
	b.Port(0x03) // plane out
	if got := mem.Read(0xF000); got != 'A' {
		t.Errorf("char RAM after plane access = %02X, want 'A' — attr write leaked", got)
	}
}

func TestMatrixKeyPressAndRelease(t *testing.T) {
	b, mem, cycles := testBus('j') // row 3 col 6
	b.Port(0x01)                   // matrix lives in the shadow bank

	// Any-rows scan (mask 0xFF) sees the key: active low → bit 6 clear
	// in the row-3 contribution.
	if got := mem.Read(0x22FF); got == 0xFF {
		t.Fatalf("all-rows scan saw no key: %02X", got)
	}
	// Row 3 (mask 0x08) shows column 6 low.
	if got := mem.Read(0x2208); got != byte(^uint8(1<<6)) {
		t.Errorf("row 3 read = %02X, want %02X", got, byte(^uint8(1<<6)))
	}
	// Other rows read idle.
	if got := mem.Read(0x2201); got != 0xFF {
		t.Errorf("row 0 read = %02X, want FF", got)
	}

	// After the hold window the key releases.
	*cycles += holdCycles + 1
	if got := mem.Read(0x2208); got != 0xFF {
		t.Errorf("row 3 after hold window = %02X, want FF (released)", got)
	}
	if !b.KeyboardActive() {
		t.Error("matrix reads should mark the keyboard active")
	}
}

func TestMatrixSerializesKeystrokes(t *testing.T) {
	b, mem, cycles := testBus('a', 'b')
	b.Port(0x01)

	// First scan: 'a' pressed (row 3 col 0); 'b' must wait.
	if got := mem.Read(0x2208); got != byte(^uint8(1<<0)) {
		t.Fatalf("first key: row 3 = %02X", got)
	}
	if got := mem.Read(0x2210); got != 0xFF {
		t.Fatalf("'b' (row 4) appeared while 'a' still held: %02X", got)
	}
	*cycles += holdCycles + 1
	// 'a' released; next scan pumps 'b' (row 4 col 4).
	if got := mem.Read(0x2210); got != byte(^uint8(1<<4)) {
		t.Errorf("second key: row 4 = %02X, want %02X", got, byte(^uint8(1<<4)))
	}
}

func TestUppercaseFoldsToMatrix(t *testing.T) {
	b, mem, _ := testBus('J')
	b.Port(0x01)
	if got := mem.Read(0x2208); got != byte(^uint8(1<<6)) {
		t.Errorf("'J' row 3 = %02X, want j position", got)
	}
}

func TestNoInterferenceWhenInactive(t *testing.T) {
	_, mem, _ := testBus('x')
	// Without ROM MODE the bus must be transparent everywhere.
	mem.Write(0x2208, 0x55)
	if got := mem.Read(0x2208); got != 0x55 {
		t.Errorf("normal-mode RAM at matrix address = %02X, want 55", got)
	}
	mem.Write(0xF000, 0x41)
	if got := mem.Read(0xF000); got != 0x41 {
		t.Errorf("video RAM = %02X, want 41", got)
	}
}
