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
func ShowSplash(screen *Screen, machineName string, slots []DriveSlot, input <-chan byte) {
	if !screen.Active() {
		return
	}

	screen.Clear()
	screen.HideCursor()
	defer screen.ShowCursor()

	w := screen.Width
	h := screen.CPMRows

	// Build splash content
	lines := buildSplash(machineName, slots)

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

func buildSplash(machineName string, slots []DriveSlot) []string {
	var lines []string

	lines = append(lines, dim+"┌──────────────────────────────────────────────┐"+reset)
	lines = append(lines, dim+"│"+reset+"                                              "+dim+"│"+reset)
	lines = append(lines, dim+"│"+reset+"     "+bold+cyan+"a  m  b  e  r"+reset+"                         "+dim+"│"+reset)
	lines = append(lines, dim+"│"+reset+"     "+dim+"CP/M 3.0 Emulator"+reset+"                        "+dim+"│"+reset)
	lines = append(lines, dim+"│"+reset+"                                              "+dim+"│"+reset)
	lines = append(lines, dim+"│"+reset+"     "+bold+machineName+reset+"                             "+dim+"│"+reset)
	lines = append(lines, dim+"│"+reset+"                                              "+dim+"│"+reset)

	// Drive listing
	for _, slot := range slots {
		if slot.Empty {
			continue
		}
		name := slot.ImageName(28)
		ro := ""
		if slot.ReadOnly {
			ro = dim + " [RO]" + reset
		}
		line := fmt.Sprintf(dim+"│"+reset+"   "+green+"%c:"+reset+"  %-28s%s  "+dim+"│"+reset,
			slot.Letter, name, ro)
		lines = append(lines, line)
	}

	lines = append(lines, dim+"│"+reset+"                                              "+dim+"│"+reset)
	lines = append(lines, dim+"│"+reset+"          "+dim+"Press any key to boot..."+reset+"          "+dim+"│"+reset)
	lines = append(lines, dim+"│"+reset+"                                              "+dim+"│"+reset)
	lines = append(lines, dim+"└──────────────────────────────────────────────┘"+reset)

	return lines
}

// IsTerminal reports whether stdout is a TTY (used before NewScreen).
func IsTerminal() bool {
	return term.IsTerminal(int(os.Stdout.Fd()))
}
