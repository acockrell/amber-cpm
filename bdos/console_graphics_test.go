package bdos

import (
	"bytes"
	"testing"
)

// withConsoleSink sets up consoleWrite's ADM-3A→ANSI translation for a
// test: a buffer sink, and a non-nil InputRouter so consoleWrite takes
// the "raw mode" translation path instead of the cooked-mode passthrough
// (see consoleWrite's `if globalInputRouter != nil` gate). Zero-value
// InputRouter is safe here — consoleWrite only nil-checks the pointer.
func withConsoleSink(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	SetConsoleSink(&buf)
	ResetConsoleOutput()
	SetInputRouter(&InputRouter{})
	t.Cleanup(func() {
		SetConsoleSink(nil)
		SetInputRouter(nil)
	})
	return &buf
}

func TestEscGEntersGraphicsMode(t *testing.T) {
	buf := withConsoleSink(t)
	// Inside graphics mode, byte 0x02 is a glyph, not a control code.
	consoleWrite("\x1bg\x02")
	got := buf.String()
	want := string(osborneGraphics[0x02])
	if got != want {
		t.Errorf("ESC g <0x02> = %q, want %q (osborneGraphics[0x02])", got, want)
	}
}

func TestEscGExitsBackToNormal(t *testing.T) {
	buf := withConsoleSink(t)
	// Outside graphics mode, 0x02 is an unmapped control byte — passed
	// through raw, not turned into a glyph.
	consoleWrite("\x1bg\x02\x1bG\x02")
	got := buf.String()
	want := string(osborneGraphics[0x02]) + "\x02"
	if got != want {
		t.Errorf("ESC g <0x02> ESC G <0x02> = %q, want %q", got, want)
	}
}

func TestGraphicsModeDoesNotLeakBetweenPrograms(t *testing.T) {
	buf := withConsoleSink(t)
	consoleWrite("\x1bg") // enter graphics mode, never exit
	ResetConsoleOutput()  // simulate next program launch
	buf.Reset()
	consoleWrite("\x16") // ^V — must be cursor-home, not a graphics glyph
	got := buf.String()
	want := "\x1b[1;1H"
	if got != want {
		t.Errorf("graphics mode leaked across ResetConsoleOutput: got %q, want %q", got, want)
	}
}

// Pins the corrected glyph values (bdos/console.go osborneGraphics) that
// changed after decoding the real character-generator ROM
// (reference/Osborne-1/occ-7a3007-00-reva.rom) — regressions here mean
// someone reverted to the pre-ROM guesses.
func TestOsborneGraphicsTableValues(t *testing.T) {
	cases := []struct {
		code byte
		want rune
	}{
		{0x00, '□'},
		{0x02, '▞'},
		{0x08, '◣'},
		{0x0C, '┼'},
		{0x0D, '●'},
		{0x0E, '▚'},
		{0x11, '▛'},
		{0x14, '▝'},
		{0x16, '█'},
		{0x17, '▀'},
		{0x18, '▄'},
		{0x1A, '▙'},
		{0x1E, '┴'},
	}
	for _, c := range cases {
		if got := osborneGraphics[c.code]; got != c.want {
			t.Errorf("osborneGraphics[0x%02X] = %q, want %q", c.code, got, c.want)
		}
	}
}
