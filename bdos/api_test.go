package bdos

import (
	"testing"

	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

func TestReturnVersion(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)

	cases := []struct {
		version string
		want    uint16
	}{
		{"2.2", 0x0022},
		{"3.0", 0x0031},
		{"", 0x0031}, // default
	}

	for _, c := range cases {
		b := New(c.version, cpu, mem, nil)
		b.fnReturnVersion()
		got := cpu.HL()
		if got != c.want {
			t.Errorf("fnReturnVersion for %q = %04X, want %04X", c.version, got, c.want)
		}
	}
}

func TestDispatchVersionFilter(t *testing.T) {
	mem := memory.New()
	cpu := z80.New(mem)

	// fn 105 (Get Date and Time) is CP/M 3 only; in 2.2 mode it must get
	// the genuine DRI 2.2 out-of-range return: A=0, HL=0 (the real BDOS
	// bounds-checks C and returns zeros — copy-protection fingerprints
	// this; LADCONF's fn 247 probe executes data as code on 0xFF).
	b22 := New("2.2", cpu, mem, nil)
	cpu.C = 105
	cpu.SetDE(0x0100)
	b22.Dispatch()
	if cpu.A != 0x00 || cpu.HL() != 0x0000 {
		t.Errorf("2.2 mode fn105: A=%02X HL=%04X, want A=00 HL=0000 (DRI 2.2 out-of-range return)", cpu.A, cpu.HL())
	}

	// fn 105 must still be dispatched in 3.0 mode (returns 0, not 0xFF).
	b30 := New("3.0", cpu, mem, nil)
	cpu.C = 105
	cpu.SetDE(0x0100)
	b30.Dispatch()
	if cpu.A == 0xFF {
		t.Errorf("3.0 mode fn105 returned 0xFF — should not be filtered")
	}

	// fn 40 (Write Random with Zero Fill) is valid CP/M 2.2 — must not be
	// rejected. Verifies the off-by-one sentinel fix.
	b22b := New("2.2", cpu, mem, nil)
	cpu.C = 40
	cpu.SetDE(0x0100)
	b22b.Dispatch()
	if cpu.A == 0xFF && cpu.HL() == 0xFFFF {
		// fn 40 with no open file legitimately returns 0xFF (file error),
		// but not the 0xFF/0xFFFF sentinel pair that the 2.2 filter uses.
		// Test for: it must not match the *sentinel*, which writes A=L=0xFF
		// and HL=0xFFFF — fn 40's "file error" path writes A=0xFF but the
		// dispatcher zeroes A before the call, so HL stays at whatever
		// fnWriteRandomZeroFill leaves it. Accept any result that isn't
		// the explicit sentinel pair.
		t.Errorf("2.2 mode fn40 hit the sentinel — should be allowed")
	}
}

func TestMatchWild(t *testing.T) {
	// matchWild is called with the base or ext part separately (never "*.COM" as one string).
	// The caller splits "*.COM" into base="*" and ext="COM" before calling matchWild.
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"*", "HELLO", true},
		{"*", "ANYTHING", true},
		{"*", "", true},
		{"HELLO", "HELLO", true},
		{"HELLO", "WORLD", false},
		{"HE?LO", "HELLO", true},
		{"HE?LO", "HELO", false},
		{"COM", "COM", true},
		{"COM", "TXT", false},
		{"", "", true},
		{"A", "AB", false},
		{"AB", "A", false},
	}
	for _, c := range cases {
		got := matchWild(c.pattern, c.name)
		if got != c.want {
			t.Errorf("matchWild(%q, %q) = %v, want %v", c.pattern, c.name, got, c.want)
		}
	}
}

func TestSplitNameExt(t *testing.T) {
	cases := []struct {
		input, wantName, wantExt string
	}{
		{"HELLO.COM", "HELLO", "COM"},
		{"README", "README", ""},
		{"A.B.C", "A.B", "C"}, // last dot splits
		{"hello.txt", "HELLO", "TXT"},
		{".TXT", "", "TXT"},
	}
	for _, c := range cases {
		name, ext := splitNameExt(c.input)
		if name != c.wantName || ext != c.wantExt {
			t.Errorf("splitNameExt(%q) = (%q, %q), want (%q, %q)",
				c.input, name, ext, c.wantName, c.wantExt)
		}
	}
}

func TestPadName(t *testing.T) {
	dst := make([]byte, 8)
	padName(dst, "HI")
	if dst[0] != 'H' || dst[1] != 'I' || dst[2] != ' ' || dst[7] != ' ' {
		t.Errorf("padName result = %q, want \"HI      \"", dst)
	}
}
