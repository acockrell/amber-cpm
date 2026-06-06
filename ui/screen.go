// Package ui manages the amber terminal display: scroll region, status bar,
// splash screen, and operator console.
package ui

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

// Screen manages the terminal layout for amber.
// The terminal is divided into two regions:
//   rows 1..CPMRows  — CP/M display (scrolling)
//   row Height       — status bar (fixed)
type Screen struct {
	Width, Height int
	CPMRows       int // Height - 1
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
	s.CPMRows = h - 1
	s.active = true
	s.setScrollRegion()
	return s
}

// Active reports whether the screen is managing a real TTY.
func (s *Screen) Active() bool { return s.active }

// setScrollRegion restricts terminal scrolling to rows 1..CPMRows.
func (s *Screen) setScrollRegion() {
	if !s.active {
		return
	}
	// CSI Pt ; Pb r — set scroll region
	fmt.Fprintf(os.Stdout, "\033[1;%dr", s.CPMRows)
	// Move cursor to top of scroll region
	fmt.Fprintf(os.Stdout, "\033[1;1H")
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

// MoveToTop positions the cursor at row 1, column 1 (top of CP/M area).
func (s *Screen) MoveToTop() {
	if s.active {
		fmt.Fprint(os.Stdout, "\033[1;1H")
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
	fmt.Fprintf(os.Stdout, "\033[%d;1H", s.Height) // move to bottom
	fmt.Fprint(os.Stdout, "\033[K")                 // clear status bar
	fmt.Fprintf(os.Stdout, "\033[1;1H")             // home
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
				s.CPMRows = h - 1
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
