package ui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

// ShowSplash displays the amber power-on screen.
// Auto-dismisses after 2 seconds or immediately on any keypress.
// input is the raw byte channel from the InputRouter.
func ShowSplash(screen *Screen, machineName string, cpmVersion string, slots []DriveSlot, input <-chan byte) {
	if !screen.Active() {
		return
	}

	screen.Clear()
	screen.HideCursor()
	defer screen.ShowCursor()

	w := screen.Width
	h := screen.CPMRows

	// Build splash content
	lines := buildSplash(machineName, cpmVersion, slots)

	// Center vertically
	topPad := (h - len(lines)) / 2
	if topPad < 0 {
		topPad = 0
	}

	// Print top padding
	for i := 0; i < topPad; i++ {
		fmt.Fprintln(os.Stdout)
	}

	// Print centered lines
	for _, line := range lines {
		vis := visibleLen(line)
		pad := (w - vis) / 2
		if pad < 0 {
			pad = 0
		}
		fmt.Fprintf(os.Stdout, "%s%s\r\n", strings.Repeat(" ", pad), line)
	}

	// Wait up to 2 seconds for a keypress
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-input:
	case <-timer.C:
	}

	// Restore CP/M display
	screen.Clear()
}

// splashInner is the number of visible columns between the box borders.
const splashInner = 46

// boxLine wraps content in dim │ … │, padding to exactly splashInner visible cols.
func boxLine(content string) string {
	return dim + "│" + reset + padVisible(content, splashInner) + dim + "│" + reset
}

// padVisible pads (or right-truncates) s to exactly n visible columns.
// ANSI SGR sequences (CSI … `m`) contribute zero width and are kept
// intact across the truncation boundary — chopping mid-escape would
// leak control bytes into the next cell and shift everything after
// the splash line by a column.
func padVisible(s string, n int) string {
	v := visibleLen(s)
	if v == n {
		return s
	}
	if v < n {
		return s + strings.Repeat(" ", n-v)
	}
	var b strings.Builder
	b.Grow(len(s))
	cols, inEscape := 0, false
	for _, r := range s {
		if inEscape {
			b.WriteRune(r)
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		if r == '\033' {
			b.WriteRune(r)
			inEscape = true
			continue
		}
		if cols == n {
			break
		}
		b.WriteRune(r)
		cols++
	}
	return b.String()
}

func buildSplash(machineName string, cpmVersion string, slots []DriveSlot) []string {
	blank := strings.Repeat(" ", splashInner)

	// Truncate machine name if it would overflow the box
	mRunes := []rune(machineName)
	maxMachine := splashInner - 5 // 5-space left indent
	if len(mRunes) > maxMachine {
		mRunes = mRunes[:maxMachine]
		machineName = string(mRunes)
	}

	border := dim + "┌" + strings.Repeat("─", splashInner) + "┐" + reset
	borderBot := dim + "└" + strings.Repeat("─", splashInner) + "┘" + reset

	var lines []string
	lines = append(lines, border)
	lines = append(lines, boxLine(blank))
	lines = append(lines, boxLine("     "+bold+amber+"A M B E R"+reset))
	lines = append(lines, boxLine("     "+dim+"CP/M "+cpmVersion+" Emulator"+reset))
	lines = append(lines, boxLine("     "+dim+"Z80 core "+z80Version()+reset))
	lines = append(lines, boxLine(blank))
	lines = append(lines, boxLine("     "+bold+machineName+reset))
	lines = append(lines, boxLine(blank))

	// Drive listing.
	// Layout per row (all visible widths): 2 + 2 + 2 + driveNameW + driveRoW = splashInner(46)
	// → driveNameW + driveRoW = 40. Use driveNameW=34, driveRoW=6.
	const driveNameW = 34
	const driveRoW = 6 // " [RO] " (6 vis) or 6 spaces
	for _, slot := range slots {
		if slot.Empty {
			continue
		}
		name := slot.ImageName(driveNameW)
		var roField string
		if slot.ReadOnly {
			roField = dim + " [RO] " + reset // 6 visible: space + [RO] + space
		} else {
			roField = strings.Repeat(" ", driveRoW)
		}
		// "  " (2) + "X:" (2) + "  " (2) + name(34) + roField(6) = 46 visible
		content := "  " + green + fmt.Sprintf("%c:", slot.Letter) + reset +
			"  " + runepad(name, driveNameW) + roField
		lines = append(lines, boxLine(content))
	}

	lines = append(lines, boxLine(blank))
	// Center "Press any key to boot..." within the box
	const bootMsg = "Press any key to boot..."
	bootPad := (splashInner - len(bootMsg)) / 2 // ASCII string, len == visible width
	lines = append(lines, boxLine(strings.Repeat(" ", bootPad)+dim+bootMsg+reset))
	lines = append(lines, boxLine(blank))
	lines = append(lines, borderBot)

	return lines
}

// IsTerminal reports whether stdout is a TTY (used before NewScreen).
func IsTerminal() bool {
	return term.IsTerminal(int(os.Stdout.Fd()))
}
