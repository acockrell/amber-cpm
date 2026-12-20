package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ANSI color/style codes used across ui package.
const (
	reset  = "\033[0m"
	bold   = "\033[1m"
	dim    = "\033[2m"
	cyan   = "\033[36m"
	green  = "\033[32m"
	yellow = "\033[33m"
	amber  = "\033[38;2;255;176;0m" // #ffb000
)

// DriveSlot describes one drive's status for the UI.
type DriveSlot struct {
	Letter    byte   // 'A'..'P'
	ImagePath string // full path or empty
	ReadOnly  bool
	Empty     bool
}

// ImageName returns the basename of the image path, truncated to maxLen runes.
func (d DriveSlot) ImageName(maxLen int) string {
	if d.Empty {
		return "—"
	}
	runes := []rune(filepath.Base(d.ImagePath))
	if len(runes) > maxLen {
		return string(runes[:maxLen-1]) + "…"
	}
	return string(runes)
}

// visibleLen returns the number of visible columns in an ANSI-escaped string.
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
				} else {
					showError(screen, input, err.Error())
				}
			}
		case 0x0B, 'k', 'K': // ^K (TeleVideo up) or vi-style
			if selected > 0 {
				selected--
			}
		case 0x0A, 'j', 'J': // ^J (TeleVideo down) or vi-style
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
	help := " [M]ount [U]nmount [R]eset [Q]uit  [^][v]  [Esc] "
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
		showError(screen, input, fmt.Sprintf("Cannot read %q: %v", dir, err))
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
		showError(screen, input, fmt.Sprintf("No disk images found in %q", dir))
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
		case ch == '\r':
			return files[sel]
		case ch == 0x0B || ch == 'k' || ch == 'K':
			if sel > 0 {
				sel--
			}
		case ch == 0x0A || ch == 'j' || ch == 'J':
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
	startRow := (h-boxH)/2 + screen.MenuRow
	if startRow < screen.MenuRow+1 {
		startRow = screen.MenuRow + 1
	}
	startCol := (w - boxW) / 2

	inner := boxW - 2
	// Name column width: │(1) + sel(1) + sp(1) + name(nameW) + │(1) = boxW → nameW = inner-2
	const selW = 2 // "▶ " or "  "
	nameW := inner - selW

	line := func(row int, s string) {
		screen.WriteAt(startRow+row, startCol, s)
	}

	line(0, dim+"┌─ Select disk image "+strings.Repeat("─", inner-20)+"┐"+reset)
	line(1, dim+"│"+reset+strings.Repeat(" ", inner)+dim+"│"+reset)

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
		nameRunes := []rune(filepath.Base(files[idx]))
		if len(nameRunes) > nameW {
			nameRunes = nameRunes[:nameW-1]
			nameRunes = append(nameRunes, '…')
		}
		name := string(nameRunes)

		sel := "  "
		style := ""
		if idx == selected {
			sel = "▶ "
			style = bold
		}
		// sel(2) + style + name padded to nameW = inner-2 → total inner
		line(2+i, dim+"│"+reset+sel+style+runepad(name, nameW)+reset+dim+"│"+reset)
	}

	line(2+maxVisible, dim+"│"+strings.Repeat(" ", inner)+"│"+reset)
	line(3+maxVisible, dim+"└"+strings.Repeat("─", inner)+"┘"+reset)
}

// showError draws a centered error box over the current overlay and waits
// for any keypress to dismiss.
func showError(screen *Screen, input <-chan byte, msg string) {
	if !screen.Active() {
		return
	}

	// Clamp message to fit screen
	msgRunes := []rune(msg)
	maxMsg := screen.Width - 8
	if len(msgRunes) > maxMsg {
		msgRunes = append(msgRunes[:maxMsg-1], '…')
		msg = string(msgRunes)
	}
	msgVis := len([]rune(msg))

	// Box: │ + 2sp + msg + 2sp + │ = msgVis+6
	boxW := msgVis + 6
	if boxW < 32 {
		boxW = 32
	}
	if boxW > screen.Width-2 {
		boxW = screen.Width - 2
	}
	inner := boxW - 2

	startCol := (screen.Width - boxW) / 2
	startRow := screen.CPMRows/2 + screen.MenuRow - 1

	at := func(r int, s string) { screen.WriteAt(startRow+r, startCol, s) }

	// ┌─ Error ──────┐
	hdr := "─ Error "
	at(0, dim+"┌"+hdr+strings.Repeat("─", inner-len([]rune(hdr)))+"┐"+reset)

	// │  message  │  (centered)
	pad := inner - 2 - msgVis
	lp := pad / 2
	rp := pad - lp
	at(1, dim+"│"+reset+strings.Repeat(" ", 1+lp)+yellow+msg+reset+strings.Repeat(" ", 1+rp)+dim+"│"+reset)

	// │  hint  │
	hint := "Press any key to continue"
	at(2, dim+"│"+reset+" "+dim+runepad(hint, inner-2)+reset+" "+dim+"│"+reset)

	// └──────────────┘
	at(3, dim+"└"+strings.Repeat("─", inner)+"┘"+reset)

	<-input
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
