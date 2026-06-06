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

	// Column visible widths.
	// Row layout: │ [drive:6] [image:imageW] [status:10] │
	// Total: 1+1 + 6 + 1 + imageW + 1 + 10 + 1+1 = imageW + 22
	const driveW = 6
	const statusW = 10
	imageW := inner - 4 - driveW - statusW // inner - 4 separator/border spaces

	line := func(row int, s string) {
		screen.WriteAt(startRow+row, startCol, s)
	}

	// Top border
	line(0, dim+"┌"+bold+" amber operator "+dim+strings.Repeat("─", inner-16)+"┐"+reset)

	// Header (all ASCII — fmt.Sprintf padding is exact)
	hdr := fmt.Sprintf("│ %-*s %-*s %-*s │", driveW, "Drive", imageW, "Image", statusW, "Status")
	line(1, dim+hdr+reset)
	line(2, dim+"│ "+strings.Repeat("─", inner-2)+" │"+reset)

	// Drive rows
	for i, slot := range slots {
		sel := " "
		st := ""
		if i == selected {
			sel = "▶"
			st = bold
		}

		// Drive column: sel(1) + space(1) + "X:" left-padded to driveW-2(4) = driveW(6) visible
		driveStr := fmt.Sprintf("%c:", slot.Letter)
		driveField := sel + " " + runepad(driveStr, driveW-2)

		// Image column: runepad handles multi-byte "—"
		var imageField string
		if slot.Empty {
			imageField = dim + runepad("—", imageW) + reset
		} else {
			imageField = runepad(slot.ImageName(imageW), imageW)
		}

		// Status column: pad with spaces AFTER the colored text
		var statusField string
		if slot.Empty {
			statusField = dim + "empty" + reset + strings.Repeat(" ", statusW-5)
		} else if slot.ReadOnly {
			statusField = green + "mounted" + reset + dim + " RO" + reset + strings.Repeat(" ", statusW-10)
		} else {
			statusField = yellow + "mounted" + reset + strings.Repeat(" ", statusW-7)
		}

		var rb strings.Builder
		rb.WriteString(dim + "│ " + reset)
		rb.WriteString(st + driveField + reset)
		rb.WriteString(" ")
		rb.WriteString(imageField)
		rb.WriteString(" ")
		rb.WriteString(statusField)
		rb.WriteString(dim + " │" + reset)
		line(3+i, rb.String())
	}

	// Footer
	line(3+len(slots), dim+"│ "+strings.Repeat("─", inner-2)+" │"+reset)
	// Help text: use ASCII-only arrows to avoid multi-byte padding issues
	help := " [M] Mount  [U] Unmount  [^][v] Nav  [R] Reset  [Esc] Resume  [Q] Quit "
	line(4+len(slots), dim+"│"+reset+runepad(help, inner)+dim+"│"+reset)
	line(5+len(slots), dim+"└"+strings.Repeat("─", inner)+"┘"+reset)
}

// runepad pads or truncates s to exactly n visible columns (rune-aware, ignores ANSI).
func runepad(s string, n int) string {
	runes := []rune(s)
	if len(runes) >= n {
		return string(runes[:n])
	}
	return s + strings.Repeat(" ", n-len(runes))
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
