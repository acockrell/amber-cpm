package memory

import "testing"

func TestBanks_IndependentStorage(t *testing.T) {
	b := NewBanks()
	b.Select(0)
	b.Write(0x8000, 0xAA)
	b.Select(1)
	b.Write(0x8000, 0xBB)

	b.Select(0)
	if got := b.Read(0x8000); got != 0xAA {
		t.Errorf("bank 0 0x8000 = 0x%02X, want 0xAA", got)
	}
	b.Select(1)
	if got := b.Read(0x8000); got != 0xBB {
		t.Errorf("bank 1 0x8000 = 0x%02X, want 0xBB", got)
	}
}

func TestBanks_SyncCommon(t *testing.T) {
	b := NewBanks()
	b.Select(0)
	// Page-0 traps + BIOS jump-table window.
	b.Write(0x0000, 0xC3)
	b.Write(0x0005, 0xD3)
	b.Write(0xE000, 0xD3)
	b.Write(0xE001, 0x06)

	// Non-common area: must NOT be mirrored.
	b.Write(0x8000, 0x42)

	b.SyncCommon()

	b.Select(1)
	for _, c := range []struct {
		addr uint16
		want byte
	}{
		{0x0000, 0xC3}, {0x0005, 0xD3}, {0xE000, 0xD3}, {0xE001, 0x06},
	} {
		if got := b.Read(c.addr); got != c.want {
			t.Errorf("bank 1 [0x%04X] = 0x%02X, want 0x%02X (common region)", c.addr, got, c.want)
		}
	}
	if got := b.Read(0x8000); got != 0 {
		t.Errorf("bank 1 [0x8000] = 0x%02X, want 0 (non-common)", got)
	}
}

func TestBanks_MoveBank_AcrossBanks(t *testing.T) {
	b := NewBanks()
	src := []byte("HELLO")
	for i, c := range src {
		b.banks[1][0x4000+i] = c
	}
	b.MoveBank(0, 0x5000, 1, 0x4000, len(src))
	for i, c := range src {
		if got := b.banks[0][0x5000+i]; got != c {
			t.Errorf("dst[%d] = 0x%02X, want 0x%02X", i, got, c)
		}
	}
}

func TestBanks_MoveBank_OverlapInSameBank(t *testing.T) {
	b := NewBanks()
	for i := 0; i < 5; i++ {
		b.banks[0][0x4000+i] = byte('A' + i)
	}
	// Copy [4000..4005) → [4002..4007); forward overlap. Naive
	// forward copy would corrupt to "ABABABA"; backwards copy
	// preserves "ABABCDE" (the standard memmove guarantee).
	b.MoveBank(0, 0x4002, 0, 0x4000, 5)
	want := []byte("ABABCDE")
	for i, w := range want {
		if got := b.banks[0][0x4000+i]; got != w {
			t.Errorf("byte %d = 0x%02X, want 0x%02X (%q)", i, got, w, string(w))
		}
	}
}

func TestMemory_Banked_RoutesThroughBanks(t *testing.T) {
	m := NewBanked()
	if m.Banks() == nil {
		t.Fatal("NewBanked() should attach a Banks backend")
	}
	m.Write(0x8000, 0x11)
	m.Banks().Select(1)
	if got := m.Read(0x8000); got != 0 {
		t.Errorf("after bank switch, read = 0x%02X, want 0", got)
	}
	m.Write(0x8000, 0x22)
	m.Banks().Select(0)
	if got := m.Read(0x8000); got != 0x11 {
		t.Errorf("bank 0 read after returning = 0x%02X, want 0x11", got)
	}
}

func TestMemory_Flat_NoBanksByDefault(t *testing.T) {
	m := New()
	if m.Banks() != nil {
		t.Fatal("New() should not attach banks")
	}
	m.Write(0x8000, 0x33)
	if got := m.Read(0x8000); got != 0x33 {
		t.Errorf("flat read = 0x%02X, want 0x33", got)
	}
}
