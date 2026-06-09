package bdos

import (
	"reflect"
	"testing"

	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// TestFn7Fn8PersonalitySplit pins down that the personality refactor
// actually retasks fns 7 and 8 between CP/M 2.2 and CP/M 3.
//
// CP/M 2.2: fn 7 = Get IOBYTE, fn 8 = Set IOBYTE.
// CP/M 3:   fn 7 = Auxiliary Input Status, fn 8 = Auxiliary Output Status.
//
// We verify two things per fn:
//   1. The dispatch table points at different handler functions between
//      the two personalities (the wiring is actually distinct).
//   2. The observed return value differs in at least one of the two fns,
//      proving the dispatch actually fires the right handler at runtime
//      rather than the wiring being technically distinct but behaviourally
//      identical.
func TestFn7Fn8PersonalitySplit(t *testing.T) {
	cpm22 := NewCPM22()
	cpm3 := NewCPM3()

	for _, fn := range []int{7, 8} {
		h22 := cpm22.Table[fn]
		h30 := cpm3.Table[fn]
		if h22 == nil || h30 == nil {
			t.Fatalf("fn %d: missing handler (22=%v, 30=%v)", fn, h22, h30)
		}
		p22 := reflect.ValueOf(h22).Pointer()
		p30 := reflect.ValueOf(h30).Pointer()
		if p22 == p30 {
			t.Errorf("fn %d: 2.2 and 3.0 personalities share the same handler %#x — retasking missing",
				fn, p22)
		}
	}

	// Behavioural check via Dispatch — fn 8 is the cleanest distinguisher:
	//   2.2 fnSetIOByte: writes nothing; Dispatch's pre-zero leaves A=0.
	//   3.0 fnAuxOutputStatus: returns A=0xFF (device always ready).
	mem := memory.New()
	cpu := z80.New(mem)

	b22 := New("2.2", cpu, mem, nil)
	cpu.C = 8
	cpu.E = 0x42 // would-be IOBYTE value if 2.2 honored input
	b22.Dispatch()
	if cpu.A != 0 {
		t.Errorf("2.2 fn 8: A=%#02x, want 0 (Set IOBYTE no-op)", cpu.A)
	}

	b30 := New("3.0", cpu, mem, nil)
	cpu.C = 8
	cpu.E = 0x42
	b30.Dispatch()
	if cpu.A != 0xFF {
		t.Errorf("3.0 fn 8: A=%#02x, want 0xFF (Aux Output Status = ready)", cpu.A)
	}

	// fn 7 — 2.2 reads IOBYTE from memory[0x0003] (just set to 0x42 by the
	// preceding 2.2 fn 8 call). 3.0 retasks to Aux Input Status which
	// returns 0 (no char). Different handlers, different observable
	// values — the cleanest possible split.
	cpu.C = 7
	b22.Dispatch()
	if cpu.A != 0x42 {
		t.Errorf("2.2 fn 7: A=%#02x, want 0x42 (IOBYTE just written via fn 8)", cpu.A)
	}
	cpu.C = 7
	b30.Dispatch()
	if cpu.A != 0 {
		t.Errorf("3.0 fn 7: A=%#02x, want 0 (no aux char available)", cpu.A)
	}
}

// TestPersonalityVersionByte pins fn 12's return to each personality's
// canonical version byte.
func TestPersonalityVersionByte(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)

	cases := []struct {
		ver  string
		want uint16
	}{
		{"2.2", 0x0022},
		{"3.0", 0x0031},
	}
	for _, c := range cases {
		b := New(c.ver, cpu, mem, nil)
		cpu.C = 12
		b.Dispatch()
		if cpu.HL() != c.want {
			t.Errorf("%s fn 12: HL=%#04x, want %#04x", c.ver, cpu.HL(), c.want)
		}
	}
}
