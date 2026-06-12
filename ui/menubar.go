package ui

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// menuAction is a single item in a dropdown menu.
type menuAction struct {
	label  string
	sep    bool     // true = render as a separator line, not selectable
	action func()
}

// menuItem is a top-level menu bar entry with a dropdown list.
type menuItem struct {
	label    string
	children []menuAction
}

// MenuBar renders a persistent top-bar menu and handles keyboard navigation
// when activated via Alt+M.
type MenuBar struct {
	screen     *Screen
	items      []menuItem
	input      <-chan byte // set via SetInput before Activate can be called
	cpmVersion string      // shown right-aligned, e.g. "2.2" or "3.0"
}

// NewMenuBar constructs the default amber menu bar.
// exitFn is called when the user selects File > Exit.
// operatorFn is called when the user selects Drives > Drive Manager.
// cpmVersion is rendered right-justified (e.g. "CP/M 2.2").
func NewMenuBar(screen *Screen, cpmVersion string, exitFn func(), operatorFn func()) *MenuBar {
	mb := &MenuBar{screen: screen, cpmVersion: cpmVersion}
	mb.items = []menuItem{
		{
			label: "File",
			children: []menuAction{
				{label: "Exit", action: exitFn},
			},
		},
		{
			label: "Drives",
			children: []menuAction{
				{label: "Drive Manager...", action: operatorFn},
			},
		},
	}
	return mb
}

// SetInput sets the byte channel used by Activate for keyboard input.
func (mb *MenuBar) SetInput(ch <-chan byte) { mb.input = ch }

// Render draws the inactive menu bar at row 1.
func (mb *MenuBar) Render() {
	if !mb.screen.Active() {
		return
	}
	mb.screen.WriteMenuBar(mb.buildBar(-1))
}

// buildBar builds the menu bar string. focusIdx highlights a top-level item (-1 = none).
func (mb *MenuBar) buildBar(focusIdx int) string {
	var b strings.Builder
	b.WriteString("\033[0m\033[7m") // reverse video for full bar
	b.WriteString("  ")
	b.WriteString("\033[27m\033[48;2;40;40;40m" + amber + bold + "AMBER" + reset + "\033[7m") // brand
	b.WriteString("  ")

	for i, item := range mb.items {
		if i == focusIdx {
			// Highlighted item: normal video
			b.WriteString("\033[27m\033[1m " + item.label + " \033[22m\033[7m")
		} else {
			b.WriteString(" " + item.label + " ")
		}
	}

	// Pad to full width, leaving room for right-justified "CP/M <ver>"
	visible := 2 + 5 + 2 // "  amber  "
	for _, item := range mb.items {
		visible += len(item.label) + 2
	}
	var versionLabel string
	if mb.cpmVersion != "" {
		versionLabel = "CP/M " + mb.cpmVersion + "  "
	}
	pad := mb.screen.Width - visible - len(versionLabel)
	if pad > 0 {
		b.WriteString(strings.Repeat(" ", pad))
	}
	b.WriteString(versionLabel)
	b.WriteString("\033[0m")
	return b.String()
}

// Activate enters keyboard-navigation mode. Blocks until the user exits the menu.
// Runs any selected action after restoring the display.
// Call SetInput before Activate.
func (mb *MenuBar) Activate() {
	if !mb.screen.Active() || mb.input == nil {
		return
	}
	input := mb.input
	mb.screen.HideCursor()
	defer mb.screen.ShowCursor()

	focus := 0    // current top-level item
	openDD := -1  // which dropdown is open (-1 = none)
	ddCursor := 0 // position within open dropdown

	redraw := func() {
		mb.screen.WriteMenuBar(mb.buildBar(focus))
		if openDD >= 0 {
			mb.drawDropdown(openDD, ddCursor)
		}
	}
	redraw()

	var action func()

	for {
		b := <-input
		switch b {
		case 0x1B: // Esc or arrow key
			b2, ok := readTimeout(input, 100*time.Millisecond)
			if !ok {
				// bare Esc — close dropdown or exit menu
				if openDD >= 0 {
					mb.clearDropdown(openDD)
					openDD = -1
					redraw()
				} else {
					goto done
				}
				continue
			}
			if b2 != '[' {
				// e.g. ESC + non-bracket: treat as bare Esc
				if openDD >= 0 {
					mb.clearDropdown(openDD)
					openDD = -1
					redraw()
				} else {
					goto done
				}
				continue
			}
			b3, ok := readTimeout(input, 50*time.Millisecond)
			if !ok {
				goto done
			}
			switch b3 {
			case 'C': // right
				if openDD < 0 {
					focus = (focus + 1) % len(mb.items)
				} else {
					// close this dropdown, open next
					mb.clearDropdown(openDD)
					focus = (focus + 1) % len(mb.items)
					openDD = focus
					ddCursor = mb.firstSelectable(openDD)
				}
				redraw()
			case 'D': // left
				if openDD < 0 {
					focus = (focus - 1 + len(mb.items)) % len(mb.items)
				} else {
					mb.clearDropdown(openDD)
					focus = (focus - 1 + len(mb.items)) % len(mb.items)
					openDD = focus
					ddCursor = mb.firstSelectable(openDD)
				}
				redraw()
			case 'A': // up
				if openDD >= 0 {
					ddCursor = mb.prevSelectable(openDD, ddCursor)
					redraw()
				}
			case 'B': // down
				if openDD >= 0 {
					ddCursor = mb.nextSelectable(openDD, ddCursor)
					redraw()
				} else {
					openDD = focus
					ddCursor = mb.firstSelectable(openDD)
					redraw()
				}
			}

		case '\r', ' ':
			if openDD < 0 {
				openDD = focus
				ddCursor = mb.firstSelectable(openDD)
				redraw()
			} else {
				children := mb.items[openDD].children
				if ddCursor >= 0 && ddCursor < len(children) && !children[ddCursor].sep {
					action = children[ddCursor].action
					goto done
				}
			}

		case 0x0B: // ^K — up (TeleVideo, from dispatcher arrow translation)
			if openDD >= 0 {
				ddCursor = mb.prevSelectable(openDD, ddCursor)
				redraw()
			}
		case 0x0A: // ^J — down (TeleVideo)
			if openDD >= 0 {
				ddCursor = mb.nextSelectable(openDD, ddCursor)
				redraw()
			} else {
				openDD = focus
				ddCursor = mb.firstSelectable(openDD)
				redraw()
			}
		case 0x0C: // ^L — right (TeleVideo)
			if openDD < 0 {
				focus = (focus + 1) % len(mb.items)
			} else {
				mb.clearDropdown(openDD)
				focus = (focus + 1) % len(mb.items)
				openDD = focus
				ddCursor = mb.firstSelectable(openDD)
			}
			redraw()
		case 0x08: // ^H — left (TeleVideo)
			if openDD < 0 {
				focus = (focus - 1 + len(mb.items)) % len(mb.items)
			} else {
				mb.clearDropdown(openDD)
				focus = (focus - 1 + len(mb.items)) % len(mb.items)
				openDD = focus
				ddCursor = mb.firstSelectable(openDD)
			}
			redraw()

		case 0x03: // Ctrl-C
			goto done
		}
	}

done:
	if openDD >= 0 {
		mb.clearDropdown(openDD)
	}
	mb.screen.WriteMenuBar(mb.buildBar(-1))
	mb.screen.ShowCursor()
	if action != nil {
		action()
	}
}

// drawDropdown draws a dropdown box below the given top-level item.
func (mb *MenuBar) drawDropdown(itemIdx, cursor int) {
	col := mb.dropdownCol(itemIdx)
	children := mb.items[itemIdx].children

	maxLabel := 0
	for _, c := range children {
		if len(c.label) > maxLabel {
			maxLabel = len(c.label)
		}
	}
	boxW := maxLabel + 4 // 2 padding + 2 border
	if boxW < 12 {
		boxW = 12
	}
	inner := boxW - 2

	row := 2 // dropdown starts at row 2 (just below menu bar)

	write := func(r int, s string) {
		fmt.Fprintf(os.Stdout, "\033[%d;%dH%s", row+r, col, s)
	}

	write(0, dim+"┌"+strings.Repeat("─", inner)+"┐"+reset)
	for i, child := range children {
		if child.sep {
			write(1+i, dim+"├"+strings.Repeat("─", inner)+"┤"+reset)
			continue
		}
		lbl := fmt.Sprintf("%-*s", inner-2, child.label)
		if i == cursor {
			write(1+i, "\033[7m│ "+lbl+" │\033[0m")
		} else {
			write(1+i, dim+"│"+reset+" "+lbl+" "+dim+"│"+reset)
		}
	}
	write(1+len(children), dim+"└"+strings.Repeat("─", inner)+"┘"+reset)
}

// clearDropdown redraws the CP/M area rows occupied by the dropdown with blank lines,
// then redraws the menu bar.
func (mb *MenuBar) clearDropdown(itemIdx int) {
	col := mb.dropdownCol(itemIdx)
	children := mb.items[itemIdx].children

	maxLabel := 0
	for _, c := range children {
		if len(c.label) > maxLabel {
			maxLabel = len(c.label)
		}
	}
	boxW := maxLabel + 4
	if boxW < 12 {
		boxW = 12
	}
	blank := strings.Repeat(" ", boxW)

	// rows 2 .. 2+len(children)+1
	for r := 0; r <= len(children)+1; r++ {
		fmt.Fprintf(os.Stdout, "\033[%d;%dH%s", 2+r, col, blank)
	}
}

// dropdownCol returns the terminal column where the dropdown for itemIdx should start.
func (mb *MenuBar) dropdownCol(itemIdx int) int {
	col := 9 // after "  amber  "
	for i, item := range mb.items {
		if i == itemIdx {
			break
		}
		col += len(item.label) + 2
	}
	return col
}

// firstSelectable returns the index of the first non-separator child.
func (mb *MenuBar) firstSelectable(itemIdx int) int {
	for i, c := range mb.items[itemIdx].children {
		if !c.sep {
			return i
		}
	}
	return 0
}

// nextSelectable returns the next non-separator index after cur.
func (mb *MenuBar) nextSelectable(itemIdx, cur int) int {
	children := mb.items[itemIdx].children
	for i := cur + 1; i < len(children); i++ {
		if !children[i].sep {
			return i
		}
	}
	return cur
}

// prevSelectable returns the previous non-separator index before cur.
func (mb *MenuBar) prevSelectable(itemIdx, cur int) int {
	children := mb.items[itemIdx].children
	for i := cur - 1; i >= 0; i-- {
		if !children[i].sep {
			return i
		}
	}
	return cur
}
