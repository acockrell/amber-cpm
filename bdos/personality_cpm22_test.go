package bdos

import (
	"testing"

	"github.com/acockrell/amber-cpm/memory"
	"github.com/acockrell/amber-z80"
)

// Phase A.3 — pin 2.2-personality-specific behaviour. The bdos package
// has a mix of version-agnostic tests; this file is explicitly about
// "what should the CP/M 2.2 dispatch table do" so that future personality
// changes (CP/M 3 additions, MP/M splits, etc.) can't regress 2.2.

// CP/M 2.2 defines fns 0–37 + 40. Every other fn that CP/M 3 adds
// (38, 39, 41–48, 49, 50, 59, 60, 98–112, 152) must get the genuine
// DRI 2.2 out-of-range return in 2.2 mode: A=0, HL=0. The real BDOS
// bounds-checks the function number and returns zeros — and software
// fingerprints exactly this (LADCONF probes fn 247 and executes data
// as code when the answer isn't the genuine zero).
func TestCPM22RejectsCPM3Fns(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)

	cpm3Only := []int{
		38, 39, 41, 42, 43, 44, 45, 46, 47, 48,
		49, 50, 59, 60,
		98, 99, 100, 101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112,
		152,
	}
	for _, fn := range cpm3Only {
		cpu.C = byte(fn)
		cpu.SetDE(0x0200)
		b.Dispatch()
		if cpu.A != 0x00 || cpu.HL() != 0x0000 {
			t.Errorf("fn %d: A=%#02x HL=%#04x, want DRI 2.2 out-of-range return (A=0, HL=0)",
				fn, cpu.A, cpu.HL())
		}
	}
}

// And the inverse: every fn in the canonical 2.2 spec must have a
// handler registered. This is a pure table-shape check (no dispatch
// side-effects), so file/disk fns that would otherwise need a real
// drive image are safe to include.
func TestCPM22RegistersAllSpecFns(t *testing.T) {
	p := NewCPM22()
	specFns := []int{
		// Console (1–12).
		0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12,
		// Disk management (13, 14, 24–32, 37).
		13, 14, 24, 25, 26, 27, 28, 29, 30, 31, 32, 37,
		// File ops (15–23, 33–36, 40).
		15, 16, 17, 18, 19, 20, 21, 22, 23, 33, 34, 35, 36, 40,
	}
	for _, fn := range specFns {
		if p.Table[fn] == nil {
			t.Errorf("CP/M 2.2 table missing fn %d (canonical 2.2 spec)", fn)
		}
	}
}

// fn 24 Return Login Vector — HL = bitmap of mounted drives, A = L (PL/M
// compat per §5.2 "registers A and L contain the same values upon return").
func TestFn24LoginVector(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)
	b.drives[0] = &Drive{} // A
	b.drives[3] = &Drive{} // D

	cpu.C = 24
	b.Dispatch()
	want := uint16(1<<0 | 1<<3)
	if cpu.HL() != want {
		t.Errorf("fn 24: HL=%#04x, want %#04x", cpu.HL(), want)
	}
	if cpu.A != byte(want) {
		t.Errorf("fn 24: A=%#02x, want %#02x (A must mirror L)", cpu.A, byte(want))
	}
}

// fn 25 Return Current Disk — A = current drive (0–15).
func TestFn25CurrentDisk(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)
	b.drive = 7

	cpu.C = 25
	b.Dispatch()
	if cpu.A != 7 {
		t.Errorf("fn 25: A=%d, want 7", cpu.A)
	}
}

// fn 26 Set DMA Address — updates b.dma from DE.
func TestFn26SetDMA(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)

	cpu.C = 26
	cpu.SetDE(0x4242)
	b.Dispatch()
	if b.dma != 0x4242 {
		t.Errorf("fn 26: dma=%#04x, want 0x4242", b.dma)
	}
}

// fn 32 Set/Get User Code — E=0xFF gets, else sets (mod 16).
func TestFn32UserCode(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)
	b.drives[0] = &Drive{}

	// SET user to 7.
	cpu.C = 32
	cpu.E = 7
	b.Dispatch()
	if b.user != 7 {
		t.Errorf("fn 32 SET: user=%d, want 7", b.user)
	}

	// SET user to 0x1A (26) — must be reduced mod 16 to 10.
	cpu.C = 32
	cpu.E = 0x1A
	b.Dispatch()
	if b.user != 10 {
		t.Errorf("fn 32 SET mod 16: user=%d, want 10", b.user)
	}

	// GET user via E=0xFF.
	cpu.C = 32
	cpu.E = 0xFF
	b.Dispatch()
	if cpu.A != 10 {
		t.Errorf("fn 32 GET: A=%d, want 10", cpu.A)
	}
}

// fn 0 System Reset must fire the warm-boot callback.
func TestFn0SystemReset(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	called := 0
	b := New("2.2", cpu, mem, func() { called++ })

	cpu.C = 0
	b.Dispatch()
	if called != 1 {
		t.Errorf("fn 0: warmBoot called %d times, want 1", called)
	}
}

// fn 37 Reset Drive returns A=0 per §5.2 "to maintain compatibility
// with MP/M, CP/M returns a zero value."
func TestFn37ResetDriveAlwaysZero(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)
	b := New("2.2", cpu, mem, nil)
	b.drives[0] = &Drive{}

	cpu.C = 37
	cpu.SetDE(0xFFFF) // ask to reset all 16 drives
	b.Dispatch()
	if cpu.A != 0 {
		t.Errorf("fn 37: A=%#02x, want 0", cpu.A)
	}
}
