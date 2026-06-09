package memory

import "testing"

func TestReadWrite(t *testing.T) {
	m := New()
	m.Write(0x1234, 0xAB)
	if got := m.Read(0x1234); got != 0xAB {
		t.Fatalf("Read(0x1234) = 0x%02X, want 0xAB", got)
	}
}

func TestReadWrite16(t *testing.T) {
	m := New()
	m.Write16(0x0200, 0xBEEF)
	if got := m.Read16(0x0200); got != 0xBEEF {
		t.Fatalf("Read16 = 0x%04X, want 0xBEEF", got)
	}
	// Little-endian: low byte at addr, high at addr+1
	if lo := m.Read(0x0200); lo != 0xEF {
		t.Fatalf("lo byte = 0x%02X, want 0xEF", lo)
	}
	if hi := m.Read(0x0201); hi != 0xBE {
		t.Fatalf("hi byte = 0x%02X, want 0xBE", hi)
	}
}

func TestLoad(t *testing.T) {
	m := New()
	data := []byte{1, 2, 3, 4, 5}
	m.Load(0x0100, data)
	for i, want := range data {
		if got := m.Read(uint16(0x0100 + i)); got != want {
			t.Fatalf("Load[%d] = %02X, want %02X", i, got, want)
		}
	}
}

func TestWrap(t *testing.T) {
	m := New()
	m.Write(0xFFFF, 0x42)
	if got := m.Read(0xFFFF); got != 0x42 {
		t.Fatalf("Read(0xFFFF) = 0x%02X, want 0x42", got)
	}
}

func TestWriteHook(t *testing.T) {
	m := New()
	type ev struct {
		addr uint16
		val  byte
	}
	var got []ev
	m.SetWriteHook(func(addr uint16, val byte) { got = append(got, ev{addr, val}) })

	m.Write(0xF000, 'H')
	m.Write16(0xF002, 0xBEEF)
	m.Load(0xF010, []byte{1, 2, 3})

	want := []ev{
		{0xF000, 'H'},
		{0xF002, 0xEF}, // little-endian low
		{0xF003, 0xBE}, // high
		{0xF010, 1}, {0xF011, 2}, {0xF012, 3},
	}
	if len(got) != len(want) {
		t.Fatalf("hook events = %d, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSlice(t *testing.T) {
	m := New()
	m.Load(0x0300, []byte{0xAA, 0xBB, 0xCC})
	s := m.Slice(0x0300, 3)
	if s[1] != 0xBB {
		t.Fatalf("Slice[1] = 0x%02X, want 0xBB", s[1])
	}
	// Slice is a view — writes through
	s[2] = 0xFF
	if got := m.Read(0x0302); got != 0xFF {
		t.Fatalf("Read after slice write = 0x%02X, want 0xFF", got)
	}
}
