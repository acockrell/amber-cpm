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
