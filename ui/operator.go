package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// OperatorResult is what the operator console returns to the caller.
type OperatorResult int

const (
	OperatorResume OperatorResult = iota
	OperatorReset
	OperatorQuit
)

// MountFunc is called when the user selects a file to mount on a drive.
type MountFunc func(driveIdx int, imagePath string) error

// UnmountFunc is called when the user unmounts a drive.
type UnmountFunc func(driveIdx int)

// ShowOperator displays the operator console modal.
// slots is the current drive state (will be refreshed on changes).
// input is the raw byte channel from the InputRouter.
func ShowOperator(
	screen *Screen,
	slots []DriveSlot,
	input <-chan byte,
	onMount MountFunc,
	onUnmount UnmountFunc,
	menuRender func(),
) OperatorResult {
	if !screen.Active() {
		return OperatorResume
	}

	screen.HideCursor()
	defer screen.ShowCursor()

	selected := 0
	for {
		drawOperator(screen, slots, selected)
		ch := <-input
		switch ch {
		case 0x1B: // Esc — could be bare Esc or start of arrow-key sequence
			if isArrow(input, &selected, len(slots)) {
				continue
			}
			redrawAfter(screen, menuRender)
			return OperatorResume
		case 0x03: // Ctrl-C: resume CP/M
			redrawAfter(screen, menuRender)
			return OperatorResume
		case 'q', 'Q': // Q: power off (quit amber)
			return OperatorQuit
		case 'r', 'R':
			redrawAfter(screen, menuRender)
			return OperatorReset
		case 'u', 'U':
			if !slots[selected].Empty {
				onUnmount(int(slots[selected].Letter - 'A'))
				slots[selected].ImagePath = ""
				slots[selected].Empty = true
				slots[selected].ReadOnly = false
			}
		case 'm', 'M':
			path := pickFile(screen, input, "disks")
			if path != "" {
				idx := int(slots[selected].Letter - 'A')
				if err := onMount(idx, path); err == nil {
					slots[selected].ImagePath = path
					slots[selected].Empty = false
					slots[selected].ReadOnly = strings.HasSuffix(strings.ToLower(path), ".imd") ||
						strings.HasSuffix(strings.ToLower(path), ".td0")
				}
			}
		case 'k', 'K': // vi-style up
			if selected > 0 {
				selected--
			}
		case 'j', 'J': // vi-style down
			if selected < len(slots)-1 {
				selected++
			}
		}
	}
}

// isArrow consumes the rest of an arrow-key escape sequence ("[A", "[B", etc.)
// and updates selected accordingly. Returns true if it was an arrow key,
// false if the 0x1B was a bare Esc.
func isArrow(input <-chan byte, selected *int, n int) bool {
	b1, ok := readTimeout(input, 100*time.Millisecond)
	if !ok || b1 != '[' {
		return false
	}
	b2, ok := readTimeout(input, 50*time.Millisecond)
	if !ok {
		return false
	}
	switch b2 {
	case 'A': // up
		if *selected > 0 {
			*selected--
		}
		return true
	case 'B': // down
		if *selected < n-1 {
			*selected++
		}
		return true
	}
	return true // unknown sequence, still consumed
}

// readTimeout reads one byte from input with a timeout.
func readTimeout(ch <-chan byte, d time.Duration) (byte, bool) {
	select {
	case b := <-ch:
		return b, true
	case <-time.After(d):
		return 0, false
	}
}

func drawOperator(screen *Screen, slots []DriveSlot, selected int) {
	w := screen.Width
	h := screen.CPMRows

	// Box dimensions
	boxW := 70
	if boxW > w-4 {
		boxW = w - 4
	}
	boxH := len(slots) + 6
	startRow := (h-boxH)/2 + screen.MenuRow
	startCol := (w - boxW) / 2
	if startRow < screen.MenuRow+1 {
		startRow = screen.MenuRow + 1
	}
	if startCol < 1 {
		startCol = 1
	}

	inner := boxW - 2

	line := func(row int, s string) {
		screen.WriteAt(startRow+row, startCol, s)
	}

	// Top border
	line(0, dim+"┌"+bold+" amber operator "+dim+strings.Repeat("─", inner-16)+"┐"+reset)

	// Header
	hdr := fmt.Sprintf("│ %-6s %-*s %-10s │", "Drive", inner-20, "Image", "Status")
	line(1, dim+hdr+reset)
	line(2, dim+"│ "+strings.Repeat("─", inner-2)+" │"+reset)

	// Drive rows
	for i, slot := range slots {
		prefix := "  "
		style := ""
		if i == selected {
			prefix = "▶ "
			style = bold
		}
		name := slot.ImageName(inner - 22)
		status := dim + "empty" + reset
		if !slot.Empty {
			if slot.ReadOnly {
				status = green + "mounted" + reset + dim + " RO" + reset
			} else {
				status = green + "mounted" + reset
			}
		}
		row := fmt.Sprintf("│%s%s%-5c  %-*s %-10s │",
			prefix, style, slot.Letter, inner-22, name, "")
		_ = status
		// Build with color
		var rb strings.Builder
		rb.WriteString(dim + "│" + reset)
		rb.WriteString(prefix)
		rb.WriteString(style)
		if slot.Empty {
			rb.WriteString(fmt.Sprintf("%-6s", fmt.Sprintf("%c:", slot.Letter)))
			rb.WriteString(dim + fmt.Sprintf("%-*s", inner-20, "—") + reset)
			rb.WriteString(fmt.Sprintf("%-10s", dim+"empty"+reset))
		} else {
			rb.WriteString(green + fmt.Sprintf("%-6s", fmt.Sprintf("%c:", slot.Letter)) + reset + style)
			rb.WriteString(fmt.Sprintf("%-*s", inner-20, slot.ImageName(inner-22)))
			if slot.ReadOnly {
				rb.WriteString(green + "mounted" + reset + dim + " RO" + reset)
			} else {
				rb.WriteString(yellow + "mounted" + reset)
			}
		}
		rb.WriteString(reset + dim + " │" + reset)
		_ = row
		line(3+i, rb.String())
	}

	// Footer
	line(3+len(slots), dim+"│ "+strings.Repeat("─", inner-2)+" │"+reset)
	help := " [M] Mount  [U] Unmount  [↑↓] Nav  [R] Reset  [Esc] Resume  [Q] Power off "
	if len(help) > inner {
		help = help[:inner]
	}
	line(4+len(slots), dim+"│"+reset+fmt.Sprintf("%-*s", inner, help)+dim+"│"+reset)
	line(5+len(slots), dim+"└"+strings.Repeat("─", inner)+"┘"+reset)
}

// pickFile shows a simple file picker for the disks/ directory.
func pickFile(screen *Screen, input <-chan byte, dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".imd" || ext == ".td0" || ext == ".img" || ext == ".dsk" || ext == ".hd" {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	if len(files) == 0 {
		return ""
	}

	sel := 0
	for {
		drawFilePicker(screen, files, sel)
		ch := <-input
		switch {
		case ch == 0x1B:
			if isArrow(input, &sel, len(files)) {
				continue
			}
			return ""
		case ch == 'q' || ch == 'Q':
			return ""
		case ch == '\r' || ch == '\n':
			return files[sel]
		case ch == 'k' || ch == 'K':
			if sel > 0 {
				sel--
			}
		case ch == 'j' || ch == 'J':
			if sel < len(files)-1 {
				sel++
			}
		}
	}
}

func drawFilePicker(screen *Screen, files []string, selected int) {
	w := screen.Width
	h := screen.CPMRows
	boxW := 60
	if boxW > w-4 {
		boxW = w - 4
	}
	maxVisible := 10
	if maxVisible > len(files) {
		maxVisible = len(files)
	}
	boxH := maxVisible + 4
	startRow := (h - boxH) / 2
	startCol := (w - boxW) / 2

	inner := boxW - 2
	line := func(row int, s string) {
		screen.WriteAt(startRow+row, startCol, s)
	}

	line(0, dim+"┌─ Select disk image "+strings.Repeat("─", inner-20)+"┐"+reset)
	line(1, dim+"│"+reset+fmt.Sprintf(" %-*s", inner-1, "")+dim+"│"+reset)

	start := 0
	if selected >= maxVisible {
		start = selected - maxVisible + 1
	}
	for i := 0; i < maxVisible; i++ {
		idx := start + i
		if idx >= len(files) {
			line(2+i, dim+"│"+strings.Repeat(" ", inner)+"│"+reset)
			continue
		}
		name := filepath.Base(files[idx])
		if len(name) > inner-4 {
			name = name[:inner-5] + "…"
		}
		prefix := "  "
		style := ""
		if idx == selected {
			prefix = "▶ "
			style = bold
		}
		line(2+i, dim+"│"+reset+prefix+style+fmt.Sprintf("%-*s", inner-3, name)+reset+dim+"│"+reset)
	}

	line(2+maxVisible, dim+"│"+strings.Repeat(" ", inner)+"│"+reset)
	line(3+maxVisible, dim+"└"+strings.Repeat("─", inner)+"┘"+reset)
}

// redrawAfter clears the operator console overlay by restoring the scroll
// region and repositioning the cursor. menuRender is called to repaint the
// menu bar row that may have been overwritten by the overlay.
func redrawAfter(screen *Screen, menuRender func()) {
	screen.setScrollRegion()
	fmt.Fprint(os.Stdout, "\033[2J")
	if menuRender != nil {
		menuRender()
	}
	screen.MoveToTop()
}
