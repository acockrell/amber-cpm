package ui

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ANSI color codes
const (
	reset   = "\033[0m"
	bold    = "\033[1m"
	dim     = "\033[2m"
	cyan    = "\033[36m"
	green   = "\033[32m"
	yellow  = "\033[33m"
)

// DriveSlot describes one drive's status for the status bar.
type DriveSlot struct {
	Letter    byte   // 'A'..'P'
	ImagePath string // full path or empty
	ReadOnly  bool
	Empty     bool
}

// ImageName returns the basename of the image path, truncated to maxLen.
func (d DriveSlot) ImageName(maxLen int) string {
	if d.Empty {
		return "—"
	}
	name := filepath.Base(d.ImagePath)
	if len(name) > maxLen {
		name = name[:maxLen-1] + "…"
	}
	return name
}

// StatusBar renders and refreshes the status bar.
type StatusBar struct {
	screen *Screen
	slots  []DriveSlot
}

// NewStatusBar creates a StatusBar backed by the given Screen.
func NewStatusBar(screen *Screen) *StatusBar {
	return &StatusBar{screen: screen}
}

// Update sets the current drive slots and redraws.
func (sb *StatusBar) Update(slots []DriveSlot) {
	sb.slots = slots
	sb.Refresh()
}

// Refresh redraws the separator line and status bar with the current slot state.
func (sb *StatusBar) Refresh() {
	if !sb.screen.Active() {
		return
	}
	sb.screen.WriteSeparator()
	sb.screen.WriteStatusBar(sb.render(sb.screen.Width))
}

// render builds the status bar string for the given column width.
func (sb *StatusBar) render(cols int) string {
	var b strings.Builder

	// "amber" brand
	b.WriteString(bold + cyan + " amber " + reset)
	b.WriteString(dim + "│" + reset)

	// Drive slots — show mounted drives + first empty slot
	shown := 0
	for _, slot := range sb.slots {
		if slot.Empty {
			// Show only the first empty slot
			if shown > 0 {
				continue
			}
		}
		b.WriteString(" ")
		if slot.Empty {
			b.WriteString(dim + fmt.Sprintf("%c:—", slot.Letter) + reset)
		} else if slot.ReadOnly {
			b.WriteString(green + fmt.Sprintf("%c:", slot.Letter) + reset)
			b.WriteString(slot.ImageName(14))
			b.WriteString(dim + " RO" + reset)
		} else {
			b.WriteString(yellow + fmt.Sprintf("%c:", slot.Letter) + reset)
			b.WriteString(slot.ImageName(14))
		}
		shown++
	}

	hintPlain := " [Ctrl+\\] Menu  [BYE] Exit "
	hintLen := len(hintPlain)
	raw := b.String()
	visLen := visibleLen(raw)
	sep := dim + " │" + reset
	sepLen := 2
	padding := cols - visLen - sepLen - hintLen
	if padding > 0 {
		raw += strings.Repeat(" ", padding)
	}
	raw += sep + dim + hintPlain + reset
	return raw
}

// visibleLen returns the number of visible characters in an ANSI-escaped string.
func visibleLen(s string) int {
	n := 0
	inEscape := false
	for _, r := range s {
		if inEscape {
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		if r == '\033' {
			inEscape = true
			continue
		}
		n++
	}
	return n
}
