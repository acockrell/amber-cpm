package ui

import (
	"strings"
	"testing"
)

func TestPadVisible_PadShorter(t *testing.T) {
	got := padVisible("abc", 6)
	if got != "abc   " {
		t.Errorf("padVisible(%q, 6) = %q, want %q", "abc", got, "abc   ")
	}
}

func TestPadVisible_ExactWidthPassesThrough(t *testing.T) {
	in := "\x1b[2mhi\x1b[0m" // 2 visible cols, embedded SGR
	got := padVisible(in, 2)
	if got != in {
		t.Errorf("padVisible(%q, 2) = %q, want unchanged", in, got)
	}
}

func TestPadVisible_TruncatePreservesANSI(t *testing.T) {
	// Input: dim "Z80 core 05e216f" reset, then more content. Truncating
	// inside the visible region must keep the leading \x1b[2m and any
	// trailing reset sequences intact — chopping mid-escape would emit
	// stray bytes into the next cell.
	in := "\x1b[2mABCDEFGHIJ\x1b[0m"
	got := padVisible(in, 4)

	// Visible content must be exactly "ABCD".
	if vis := visibleLen(got); vis != 4 {
		t.Errorf("visibleLen = %d, want 4", vis)
	}
	if !strings.HasPrefix(got, "\x1b[2m") {
		t.Errorf("expected leading \\x1b[2m preserved, got %q", got)
	}
	// And the truncation must not have emitted a half-escape (lone ESC
	// or unterminated CSI) anywhere in the result.
	if strings.HasSuffix(got, "\x1b") || strings.HasSuffix(got, "\x1b[") {
		t.Errorf("output ends with partial escape: %q", got)
	}
}

func TestPadVisible_TruncateAtEscapeBoundary(t *testing.T) {
	// Exactly the failure mode that caused the splash box to skew:
	// the truncation point lands AT the trailing reset escape. The
	// reset should still be emitted so the next styled segment (e.g.
	// the right box border) renders in the right color.
	in := "\x1b[2mhello\x1b[0m"
	got := padVisible(in, 5)
	if !strings.HasSuffix(got, "\x1b[0m") {
		t.Errorf("trailing reset dropped: %q", got)
	}
}
