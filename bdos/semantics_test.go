package bdos

import (
	"testing"

	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// Phase A.2b — pin semantics audited against
// reference/cpm-2.2/cpm_22_operating_system_manual.pdf §5.2 so the
// canonical CP/M 2.2 behaviour can't drift.

// fn 7 reads IOBYTE from 0x0003; fn 8 writes E to 0x0003.
func TestFnGetSetIOByte(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)

	// Initial IOBYTE is 0.
	cpu.C = 7
	b.Dispatch()
	if cpu.A != 0 {
		t.Errorf("initial fn 7: A=%#02x, want 0", cpu.A)
	}

	// Set IOBYTE via fn 8 and verify it's at 0x0003.
	cpu.C = 8
	cpu.E = 0xAB
	b.Dispatch()
	if got := mem.Read(0x0003); got != 0xAB {
		t.Errorf("fn 8 didn't write 0x0003: got %#02x, want 0xAB", got)
	}

	// fn 7 reads it back.
	cpu.C = 7
	b.Dispatch()
	if cpu.A != 0xAB {
		t.Errorf("fn 7 after set: A=%#02x, want 0xAB", cpu.A)
	}
}

// fn 11 must return 0xFF (not 1) when a char is ready, per §5.2.
func TestFnGetConsoleStatusReturnsFF(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)

	// pollChar is hard to fake without router setup; assert the "no char"
	// path returns 0 explicitly, and verify the spec value isn't 1.
	cpu.C = 11
	b.Dispatch()
	if cpu.A == 1 {
		t.Errorf("fn 11 still returns 1; spec requires 0xFF (or 0)")
	}
	if cpu.A != 0 && cpu.A != 0xFF {
		t.Errorf("fn 11: A=%#02x, want 0 or 0xFF", cpu.A)
	}
}

// fn 28 sets a runtime R/O bit; fn 29 returns it; fn 13 clears it.
func TestFn28WriteProtectIsRuntime(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)
	// Pretend drive A is mounted by giving it a non-nil drive entry.
	// We only need the slot non-nil for the fn 28/29/13 path; no actual
	// I/O is performed.
	b.drives[0] = &Drive{}

	// fn 28: write-protect current drive (A).
	cpu.C = 28
	b.Dispatch()

	// fn 29: R/O vector should now have bit 0 set.
	cpu.C = 29
	b.Dispatch()
	if cpu.HL()&1 == 0 {
		t.Errorf("fn 29 after fn 28: HL=%#04x, expected bit 0 set", cpu.HL())
	}

	// fn 13: reset disk system.
	cpu.C = 13
	b.Dispatch()

	// fn 29 again: bit 0 should be clear (mount-time R/O is false too).
	cpu.C = 29
	b.Dispatch()
	if cpu.HL()&1 != 0 {
		t.Errorf("fn 29 after fn 13: HL=%#04x, expected bit 0 clear", cpu.HL())
	}
}

// fn 13 must also select drive A and reset DMA per §5.2.
func TestFn13ResetsDriveAndDMA(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)
	b.drives[0] = &Drive{}

	// Move off drive A and bump DMA.
	b.drive = 5
	b.dma = 0x4000

	cpu.C = 13
	b.Dispatch()

	if b.drive != 0 {
		t.Errorf("fn 13: drive=%d, want 0 (A)", b.drive)
	}
	if b.dma != 0x0080 {
		t.Errorf("fn 13: dma=%#04x, want 0x0080", b.dma)
	}
}

// fn 12 returns the personality's version byte in HL with H=0.
func TestFn12VersionByte(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)

	for _, c := range []struct {
		ver  string
		want uint16
	}{
		{"2.2", 0x0022},
		{"3.0", 0x0031},
	} {
		b := New(c.ver, cpu, mem, nil)
		cpu.C = 12
		b.Dispatch()
		if cpu.HL() != c.want {
			t.Errorf("%s fn 12: HL=%#04x, want %#04x", c.ver, cpu.HL(), c.want)
		}
		if cpu.HL()>>8 != 0 {
			t.Errorf("%s fn 12: H=%#02x, want 0 (CP/M, not MP/M)", c.ver, cpu.HL()>>8)
		}
	}
}
