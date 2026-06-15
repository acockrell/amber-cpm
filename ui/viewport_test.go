package ui

import (
	"bytes"
	"strings"
	"testing"
)

func newTestVP(t *testing.T, cols, rows int) (*Viewport, *bytes.Buffer) {
	t.Helper()
	buf := &bytes.Buffer{}
	v := NewViewport(cols, rows, buf)
	// First Flush would repaint everything; clear it so tests can
	// assert only on subsequent writes.
	v.Flush()
	buf.Reset()
	return v, buf
}

func cellAt(v *Viewport, row, col int) rune {
	return v.cells[row*v.Cols+col].r
}

func TestViewport_PrintableClip(t *testing.T) {
	// Viewport clips at the right margin — no auto-wrap. Period software uses
	// explicit cursor moves between rows; auto-wrapping would clobber content.
	v, _ := newTestVP(t, 4, 2)
	v.Write([]byte("ABCDE")) // 'E' is beyond col 3 — clipped, not wrapped
	if cellAt(v, 0, 0) != 'A' || cellAt(v, 0, 3) != 'D' || cellAt(v, 1, 0) != ' ' {
		t.Fatalf("clip wrong: row0=%q row1=%q (E should be dropped)",
			runesOf(v, 0), runesOf(v, 1))
	}
}

func TestViewport_CUP(t *testing.T) {
	v, _ := newTestVP(t, 10, 5)
	v.Write([]byte("\x1b[3;5HX"))
	if r, c := v.cursor.row, v.cursor.col; r != 2 || c != 5 {
		t.Fatalf("cursor after CUP+X = (%d,%d), want (2,5)", r, c)
	}
	if cellAt(v, 2, 4) != 'X' {
		t.Fatalf("expected X at row2 col4, got %q", cellAt(v, 2, 4))
	}
}

func TestViewport_CursorMovement(t *testing.T) {
	v, _ := newTestVP(t, 10, 5)
	v.Write([]byte("\x1b[3;5H"))
	v.Write([]byte("\x1b[2A")) // up 2
	v.Write([]byte("\x1b[1B")) // down 1
	v.Write([]byte("\x1b[2C")) // right 2
	v.Write([]byte("\x1b[1D")) // left 1
	if r, c := v.cursor.row, v.cursor.col; r != 1 || c != 5 {
		t.Fatalf("cursor = (%d,%d), want (1,5)", r, c)
	}
}

func TestViewport_EraseDisplay(t *testing.T) {
	v, _ := newTestVP(t, 4, 2)
	v.Write([]byte("ABCDEFGH"))           // fills both rows
	v.Write([]byte("\x1b[2J\x1b[1;1H"))   // clear all + home
	for i, c := range v.cells {
		if c.r != ' ' {
			t.Fatalf("cell %d not blanked: %q", i, c.r)
		}
	}
	if v.cursor.row != 0 || v.cursor.col != 0 {
		t.Fatalf("cursor not home: (%d,%d)", v.cursor.row, v.cursor.col)
	}
}

func TestViewport_EraseLine(t *testing.T) {
	v, _ := newTestVP(t, 6, 2)
	v.Write([]byte("ABCDEF"))           // row 0 full
	v.Write([]byte("\x1b[1;3H\x1b[0K")) // home col 3, clear-to-EOL
	want := "AB    "
	if got := runesOf(v, 0); got != want {
		t.Fatalf("row 0 = %q, want %q", got, want)
	}
}

func TestViewport_SGRTracking(t *testing.T) {
	v, _ := newTestVP(t, 4, 1)
	v.Write([]byte("\x1b[1;31mAB\x1b[0mCD"))
	if v.cells[0].sgr != "1;31" || v.cells[1].sgr != "1;31" {
		t.Fatalf("expected SGR on A,B; got %q %q", v.cells[0].sgr, v.cells[1].sgr)
	}
	if v.cells[2].sgr != "" || v.cells[3].sgr != "" {
		t.Fatalf("expected SGR cleared on C,D; got %q %q", v.cells[2].sgr, v.cells[3].sgr)
	}
}

func TestViewport_FlushAtOrigin(t *testing.T) {
	buf := &bytes.Buffer{}
	v := NewViewport(4, 2, buf)
	v.SetOrigin(5, 10)
	v.Flush()
	buf.Reset()
	v.Write([]byte("Hi"))
	v.Flush()
	out := buf.String()
	// First CUP must reference host row 5 col 10.
	if !strings.Contains(out, "\x1b[5;10H") {
		t.Fatalf("missing origin CUP in %q", out)
	}
	if !strings.Contains(out, "Hi") {
		t.Fatalf("missing chars in %q", out)
	}
}

func TestViewport_FlushOnlyDirtyRows(t *testing.T) {
	v, buf := newTestVP(t, 4, 3)
	v.Write([]byte("\x1b[2;1HX"))
	v.Flush()
	out := buf.String()
	// Should emit a CUP for row 2 (1-based origin row=1 → host row 2)
	// but NOT for row 1 or row 3. Strip the trailing cursor-park
	// (\x1b[0m\x1b[r;cH suffix) so only content CUPs are asserted.
	if !strings.Contains(out, "\x1b[2;1H") {
		t.Fatalf("expected CUP for row 2 in %q", out)
	}
	park := strings.LastIndex(out, "\x1b[0m")
	if park < 0 {
		t.Fatalf("expected trailing SGR reset + cursor park in %q", out)
	}
	content := out[:park]
	if strings.Contains(content, "\x1b[1;") || strings.Contains(content, "\x1b[3;") {
		t.Fatalf("clean rows 1/3 emitted CUP in content %q", content)
	}
}

func TestViewport_SetOriginRepaints(t *testing.T) {
	v, buf := newTestVP(t, 3, 2)
	v.Write([]byte("AB"))
	v.Flush()
	buf.Reset()

	// Moving the origin must dirty everything and repaint at the new
	// host coordinates on the next Flush.
	v.SetOrigin(4, 7)
	v.Flush()
	out := buf.String()
	if !strings.Contains(out, "\x1b[4;7H") {
		t.Fatalf("missing row-0 CUP at new origin in %q", out)
	}
	if !strings.Contains(out, "\x1b[5;7H") {
		t.Fatalf("missing row-1 CUP at new origin in %q", out)
	}
	if !strings.Contains(out, "AB") {
		t.Fatalf("content not repainted at new origin: %q", out)
	}
}

func TestViewport_ScrollOnLF(t *testing.T) {
	v, _ := newTestVP(t, 3, 2)
	v.Write([]byte("ABC"))           // fills row 0
	v.Write([]byte("\r\nDEF"))       // row 1
	v.Write([]byte("\r\nGHI"))       // forces scroll, row 1 = GHI
	if got := runesOf(v, 0); got != "DEF" {
		t.Fatalf("row 0 after scroll = %q, want DEF", got)
	}
	if got := runesOf(v, 1); got != "GHI" {
		t.Fatalf("row 1 after scroll = %q, want GHI", got)
	}
}

func TestViewport_UTF8Glyph(t *testing.T) {
	v, _ := newTestVP(t, 3, 1)
	// "▌" = U+258C → E2 96 8C
	v.Write([]byte{0xE2, 0x96, 0x8C, 'X'})
	if v.cells[0].r != '▌' || v.cells[1].r != 'X' {
		t.Fatalf("UTF-8 decode wrong: %q %q", v.cells[0].r, v.cells[1].r)
	}
}

func runesOf(v *Viewport, row int) string {
	var b strings.Builder
	for c := 0; c < v.Cols; c++ {
		b.WriteRune(v.cells[row*v.Cols+c].r)
	}
	return b.String()
}
