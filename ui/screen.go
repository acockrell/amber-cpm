// Package ui manages the amber terminal display: scroll region, status bar,
// splash screen, and operator console.
package ui

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/term"
)

// Screen manages the terminal layout for amber.
//
//	row 1            — menu bar (fixed)
//	rows 2..Height-2 — CP/M display (scrolling)
//	row Height-1     — separator line (fixed)
//	row Height       — status bar (fixed)
type Screen struct {
	Width, Height int
	CPMRows       int // Height - 3 (rows available for CP/M)
	MenuRow       int // always 1
	SepRow        int // Height - 1
	active        bool
}

// NewScreen detects terminal size and sets up the scroll region.
// Returns a no-op Screen if stdout is not a TTY.
func NewScreen() *Screen {
	s := &Screen{}
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w == 0 || h == 0 {
		// Not a TTY or size unavailable — return inactive screen
		return s
	}
	s.Width = w
	s.Height = h
	s.CPMRows = h - 3
	s.MenuRow = 1
	s.SepRow = h - 1
	s.active = true
	s.setScrollRegion()
	return s
}

// Active reports whether the screen is managing a real TTY.
func (s *Screen) Active() bool { return s.active }

// setScrollRegion restricts terminal scrolling to rows 2..Height-2 (CP/M area).
func (s *Screen) setScrollRegion() {
	if !s.active {
		return
	}
	// CSI Pt ; Pb r — set scroll region (rows 2 to Height-2)
	fmt.Fprintf(os.Stdout, "\033[2;%dr", s.Height-2)
	// Move cursor to top of CP/M area
	fmt.Fprintf(os.Stdout, "\033[2;1H")
}

// WriteStatusBar writes line to the fixed status bar row.
// Saves and restores the cursor position.
func (s *Screen) WriteStatusBar(line string) {
	if !s.active {
		return
	}
	s.saveCursor()
	// Move to status bar row, column 1
	fmt.Fprintf(os.Stdout, "\033[%d;1H", s.Height)
	// Truncate or pad to terminal width
	if len(line) > s.Width {
		line = line[:s.Width]
	}
	fmt.Fprint(os.Stdout, line)
	// Clear to end of line
	fmt.Fprint(os.Stdout, "\033[K")
	s.restoreCursor()
}

func (s *Screen) saveCursor()    { fmt.Fprint(os.Stdout, "\033[s") }
func (s *Screen) restoreCursor() { fmt.Fprint(os.Stdout, "\033[u") }

// MoveToTop positions the cursor at row 2, column 1 (top of CP/M area).
func (s *Screen) MoveToTop() {
	if s.active {
		fmt.Fprint(os.Stdout, "\033[2;1H")
	}
}

// Clear clears the CP/M scroll region and moves to top.
func (s *Screen) Clear() {
	if !s.active {
		return
	}
	// Clear entire screen then re-establish scroll region
	fmt.Fprint(os.Stdout, "\033[2J")
	s.setScrollRegion()
	s.MoveToTop()
}

// Reset restores full-screen scrolling (no reserved rows).
// Called on program exit so the terminal is left clean.
func (s *Screen) Reset() {
	if !s.active {
		return
	}
	fmt.Fprintf(os.Stdout, "\033[1;%dr", s.Height) // full scroll region
	fmt.Fprintf(os.Stdout, "\033[1;1H")             // move to top
	fmt.Fprint(os.Stdout, "\033[K")                 // clear menu row
	fmt.Fprintf(os.Stdout, "\033[%d;1H", s.SepRow)  // move to separator row
	fmt.Fprint(os.Stdout, "\033[K")                  // clear separator
	fmt.Fprintf(os.Stdout, "\033[%d;1H", s.Height)   // move to status row
	fmt.Fprint(os.Stdout, "\033[K")                   // clear status bar
	fmt.Fprintf(os.Stdout, "\033[%d;1H", s.Height)    // leave cursor at bottom
}

// OnResize installs a SIGWINCH handler that calls fn whenever the terminal
// is resized. fn is called with the new Screen dimensions already applied.
func (s *Screen) OnResize(fn func()) {
	if !s.active {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGWINCH)
	go func() {
		for range ch {
			w, h, err := term.GetSize(int(os.Stdout.Fd()))
			if err == nil && w > 0 && h > 0 {
				s.Width = w
				s.Height = h
				s.CPMRows = h - 3
				s.SepRow = h - 1
				s.setScrollRegion()
				fn()
			}
		}
	}()
}

// HideCursor / ShowCursor control cursor visibility.
func (s *Screen) HideCursor() { fmt.Fprint(os.Stdout, "\033[?25l") }
func (s *Screen) ShowCursor() { fmt.Fprint(os.Stdout, "\033[?25h") }

// WriteAt writes text at an absolute row/col (1-based). Restores cursor after.
func (s *Screen) WriteAt(row, col int, text string) {
	s.saveCursor()
	fmt.Fprintf(os.Stdout, "\033[%d;%dH%s", row, col, text)
	s.restoreCursor()
}

// WriteMenuBar writes line to the fixed menu bar row (row 1).
// Saves and restores the cursor position.
func (s *Screen) WriteMenuBar(line string) {
	if !s.active {
		return
	}
	s.saveCursor()
	fmt.Fprintf(os.Stdout, "\033[1;1H")
	if len(line) > s.Width {
		line = line[:s.Width]
	}
	fmt.Fprint(os.Stdout, line)
	fmt.Fprint(os.Stdout, "\033[K")
	s.restoreCursor()
}

// WriteSeparator draws a horizontal line at SepRow using box-drawing characters.
func (s *Screen) WriteSeparator() {
	if !s.active {
		return
	}
	s.saveCursor()
	fmt.Fprintf(os.Stdout, "\033[%d;1H", s.SepRow)
	fmt.Fprintf(os.Stdout, "\033[2m%s\033[0m", strings.Repeat("─", s.Width))
	s.restoreCursor()
}
