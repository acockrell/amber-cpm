package ui

import (
	"bytes"
	"strings"
	"testing"
)

func TestOsborneVideo_WriteAndFlush(t *testing.T) {
	var buf bytes.Buffer
	v := NewOsborneVideo(0xF000, 128, 80, 24, &buf, DefaultOsborneGlyphs())

	// Write "HI!" at top-left.
	v.OnWrite(0xF000, 'H')
	v.OnWrite(0xF001, 'I')
	v.OnWrite(0xF002, '!')
	v.Flush()

	out := buf.String()
	if !strings.Contains(out, "\x1b[1;1H") {
		t.Errorf("want ESC[1;1H cursor move, got %q", out)
	}
	if !strings.Contains(out, "HI!") {
		t.Errorf("want HI! in output, got %q", out)
	}
}

func TestOsborneVideo_StrideRows(t *testing.T) {
	var buf bytes.Buffer
	v := NewOsborneVideo(0xF000, 128, 80, 24, &buf, DefaultOsborneGlyphs())

	// Row 1 col 0 = 0xF000 + 128. Row 2 col 5 = 0xF000 + 256 + 5.
	v.OnWrite(0xF080, 'A')
	v.OnWrite(0xF105, 'B')
	v.Flush()

	out := buf.String()
	if !strings.Contains(out, "\x1b[2;1HA") {
		t.Errorf("want ESC[2;1HA, got %q", out)
	}
	if !strings.Contains(out, "\x1b[3;6HB") {
		t.Errorf("want ESC[3;6HB, got %q", out)
	}
}

func TestOsborneVideo_OutsideRangeIgnored(t *testing.T) {
	var buf bytes.Buffer
	v := NewOsborneVideo(0xF000, 128, 80, 24, &buf, DefaultOsborneGlyphs())

	v.OnWrite(0xEFFF, 'X') // just below video base
	v.OnWrite(0xF051, 'Y') // col 81 — past visible 80
	v.Flush()
	if buf.Len() != 0 {
		t.Errorf("expected no output, got %q", buf.String())
	}
}

func TestOsborneVideo_DirtyCoalesce(t *testing.T) {
	var buf bytes.Buffer
	v := NewOsborneVideo(0xF000, 128, 80, 24, &buf, DefaultOsborneGlyphs())

	// Contiguous run AB on row 0.
	v.OnWrite(0xF000, 'A')
	v.OnWrite(0xF001, 'B')
	v.Flush()

	// Exactly one cursor move expected for the run.
	out := buf.String()
	if got := strings.Count(out, "\x1b["); got != 1 {
		t.Errorf("want 1 cursor move for contiguous run, got %d in %q", got, out)
	}

	buf.Reset()
	v.Flush() // nothing dirty
	if buf.Len() != 0 {
		t.Errorf("expected no output on re-Flush, got %q", buf.String())
	}
}

func TestOsborneVideo_LowGlyph(t *testing.T) {
	var glyphs [32]rune
	glyphs[0x05] = 'Z'
	var buf bytes.Buffer
	v := NewOsborneVideo(0xF000, 128, 80, 24, &buf, glyphs)

	v.OnWrite(0xF000, 0x05)
	v.Flush()
	if !strings.Contains(buf.String(), "Z") {
		t.Errorf("want low-glyph Z, got %q", buf.String())
	}
}
