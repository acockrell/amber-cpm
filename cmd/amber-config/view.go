package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func (m model) View() string {
	if m.width == 0 || m.height == 0 {
		return "Initializing..."
	}

	// 1. Header (exactly 1 line)
	headerStr := titleStyle.Width(m.width).Render(" AMBER Config ")

	// 2. Determine Body Content and Help Text
	var bodyContent string
	var helpStr string

	switch m.state {
	case stateMainList:
		bodyContent = m.list.View()
		helpStr = "↑/↓: select • enter: edit/create • q: quit"
	case stateEditor:
		bodyContent = m.editorView()
		helpStr = "esc: back • tab: switch pane • +/-: add/remove drive • enter: edit drive/save"
	case stateDriveEditor:
		bodyContent = m.driveEditorView()
		helpStr = "esc: cancel • arrows/tab: navigate • enter: select/done"
	case stateFilePicker:
		bodyContent = m.pickerView()
		helpStr = "esc: back • arrows/tab: navigate • enter: open/select"
		if m.driveInput.Type == "hostfs" {
			helpStr += " • s: select current dir"
		}
	}

	// 3. Body (exactly m.height - 2 lines)
	// We use Place to center the content. We explicitly set the height to m.height-2.
	bodyHeight := m.height - 2
	bodyStr := lipgloss.Place(m.width, bodyHeight, lipgloss.Center, lipgloss.Center, bodyContent)

	// 4. Footer (exactly 1 line)
	footerStr := footerStyle.Width(m.width).Render(helpStyle.Render(helpStr))

	// 5. Global Error Modal Overlay
	if m.errorMsg != "" {
		modal := modalStyle.Render(
			lipgloss.JoinVertical(
				lipgloss.Center,
				headerStyle.Render("ERROR"),
				"",
				m.errorMsg,
				"",
				blurredStyle.Render("Press any key to dismiss"),
			),
		)
		overlay := lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal)
		return appStyle.Width(m.width).Height(m.height).Render(overlay)
	}

	// 6. Final Concatenation (Exactly m.height lines)
	// We do NOT use JoinVertical here to avoid any hidden newline logic.
	// We join them with exactly one newline between parts.
	finalView := headerStr + "\n" + bodyStr + "\n" + footerStr

	return appStyle.Width(m.width).Height(m.height).MaxWidth(m.width).MaxHeight(m.height).Render(finalView)
}

func (m model) pickerView() string {
	var left strings.Builder
	var right strings.Builder

	boxWidth := 80
	if m.width < 84 {
		boxWidth = m.width - 4
	}
	
	lWidth := (boxWidth - 8) / 2
	rWidth := (boxWidth - 8) / 2

	// available list height:
	// bodyHeight(m.height-2) - outerBorder(2) - outerPadding(2) - title(1) - headers(1) - spacer(1) = m.height - 9
	maxH := m.height - 12
	if maxH < 3 {
		maxH = 3
	}

	// Update offsets
	currM := &m
	if currM.pickerDirIdx < currM.pickerDirOff {
		currM.pickerDirOff = currM.pickerDirIdx
	} else if currM.pickerDirIdx >= currM.pickerDirOff+maxH {
		currM.pickerDirOff = currM.pickerDirIdx - maxH + 1
	}
	if currM.pickerFileIdx < currM.pickerFileOff {
		currM.pickerFileOff = currM.pickerFileIdx
	} else if currM.pickerFileIdx >= currM.pickerFileOff+maxH {
		currM.pickerFileOff = currM.pickerFileIdx - maxH + 1
	}

	// Directories Pane
	left.WriteString(headerStyle.Render("Directories"))
	left.WriteString("\n")
	for i := currM.pickerDirOff; i < len(m.pickerDirs) && i < currM.pickerDirOff+maxH; i++ {
		name := m.pickerDirs[i]
		if len(name) > lWidth-2 {
			name = name[:lWidth-5] + "..."
		}
		style := blurredStyle
		if m.pickerActive == 0 && m.pickerDirIdx == i {
			style = focusedStyle.Bold(true).Underline(true)
		}
		fmt.Fprintf(&left, "%s\n", style.Render(name))
	}

	// Files Pane
	right.WriteString(headerStyle.Render("Files"))
	right.WriteString("\n")
	if len(m.pickerFiles) == 0 {
		right.WriteString(blurredStyle.Render("(none)"))
	} else {
		for i := currM.pickerFileOff; i < len(m.pickerFiles) && i < currM.pickerFileOff+maxH; i++ {
			name := m.pickerFiles[i]
			if len(name) > rWidth-2 {
				name = name[:rWidth-5] + "..."
			}
			style := blurredStyle
			if m.pickerActive == 1 && m.pickerFileIdx == i {
				style = focusedStyle.Bold(true).Underline(true)
			}
			fmt.Fprintf(&right, "%s\n", style.Render(name))
		}
	}

	lPane := lipgloss.NewStyle().Width(lWidth).Render(left.String())
	rPane := lipgloss.NewStyle().Width(rWidth).Render(right.String())

	panes := lipgloss.JoinHorizontal(lipgloss.Top, lPane, "  ", rPane)

	pathDisp := m.pickerPath
	if len(pathDisp) > boxWidth-15 {
		pathDisp = "..." + pathDisp[len(pathDisp)-(boxWidth-18):]
	}

	content := lipgloss.JoinVertical(lipgloss.Left,
		headerStyle.Render(" Select Path: "+pathDisp+" "),
		"",
		panes,
	)

	return focusedPaneStyle.Width(boxWidth).Render(content)
}

func (m model) editorView() string {
	var leftPane strings.Builder
	var rightPane strings.Builder

	leftPane.WriteString(headerStyle.Render("Machine Profile"))
	leftPane.WriteString("\n\n")
	leftPane.WriteString(m.renderField("Filename", m.inputs[0].View(), 0, m.activePane == 0))
	leftPane.WriteString("\n")
	leftPane.WriteString(m.renderField("Machine", m.curConfig.Machine, 1, m.activePane == 0))
	leftPane.WriteString(m.renderField("CP/M Version", m.curConfig.CPMVersion, 2, m.activePane == 0))
	leftPane.WriteString(m.renderField("CPU Speed", m.inputs[1].View(), 3, m.activePane == 0))
	leftPane.WriteString(m.renderField("Display Cols", m.inputs[2].View(), 4, m.activePane == 0))
	leftPane.WriteString(m.renderField("Display Rows", m.inputs[3].View(), 5, m.activePane == 0))
	leftPane.WriteString(m.renderField("Terminal", m.curConfig.Display.Terminal, 6, m.activePane == 0))

	rightPane.WriteString(headerStyle.Render("Drive Mounts"))
	rightPane.WriteString("\n\n")
	
	drives := m.getSortedDrives()
	for i, letter := range drives {
		d := m.curConfig.Drives[letter]
		val := fmt.Sprintf("[%s] %s", d.Type, filepath.Base(d.Path))
		if len(val) > 25 {
			val = val[:22] + "..."
		}
		label := "Drive " + strings.ToUpper(letter)
		rightPane.WriteString(m.renderField(label, val, i, m.activePane == 1))
	}
	
	if len(drives) == 0 {
		rightPane.WriteString(blurredStyle.Render("No drives mounted.\nPress [+] to add."))
	}

	rightPane.WriteString("\n\n")
	saveIdx := len(drives)
	saveBtn := " [ Save Configuration ] "
	if m.activePane == 1 && m.focusIndex == saveIdx {
		rightPane.WriteString(focusedStyle.Bold(true).Render(saveBtn))
	} else {
		rightPane.WriteString(blurredStyle.Render(saveBtn))
	}

	leftStyle := paneStyle
	if m.activePane == 0 {
		leftStyle = focusedPaneStyle
	}
	rightStyle := paneStyle
	if m.activePane == 1 {
		rightStyle = focusedPaneStyle
	}

	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		leftStyle.Width(40).Height(15).Render(leftPane.String()),
		rightStyle.Width(40).Height(15).Render(rightPane.String()),
	)
}

func (m model) driveEditorView() string {
	var s strings.Builder
	s.WriteString(headerStyle.Render("Drive Configuration"))
	s.WriteString("\n")

	s.WriteString(m.renderDriveField("Drive Letter", m.driveLetterInput.View(), 0))
	s.WriteString(m.renderDriveField("Type", m.driveInput.Type, 1))
	
	path := m.driveInput.Path
	if path == "" {
		path = "(click to select)"
	} else {
		path = filepath.Base(path)
	}
	s.WriteString(m.renderDriveField("Path", path, 2))
	s.WriteString(m.renderDriveField("Read Only", strconv.FormatBool(m.driveInput.ReadOnly), 3))
	s.WriteString(m.renderDriveField("System Tracks", m.driveInputs[0].View(), 4))

	if m.driveInput.Type == "img" {
		s.WriteString(headerStyle.Render("Geometry") + " ")
		geom := fmt.Sprintf("T:%s H:%s S:%s SZ:%s", m.driveInputs[1].View(), m.driveInputs[2].View(), m.driveInputs[3].View(), m.driveInputs[4].View())
		s.WriteString(geom + "\n")
	}

	s.WriteString("\n")
	doneBtn := " [ Done ] "
	doneFocus := 5
	if m.driveInput.Type == "img" {
		doneFocus = 9
	}
	if m.driveFocus == doneFocus {
		s.WriteString(focusedStyle.Bold(true).Render(doneBtn))
	} else {
		s.WriteString(blurredStyle.Render(doneBtn))
	}

	if m.diskInsight != "" {
		insight := m.diskInsight
		if len(insight) > 70 {
			insight = insight[:67] + "..."
		}
		s.WriteString("\n\n" + headerStyle.Render("Disk Insight") + "\n" + blurredStyle.Render(insight))
	}

	return focusedPaneStyle.Width(82).Render(s.String())
}

func (m model) renderField(label, value string, index int, active bool) string {
	if active && m.focusIndex == index {
		return fmt.Sprintf("%-15s: %s\n", label, focusedStyle.Render(value))
	}
	return fmt.Sprintf("%-15s: %s\n", label, blurredStyle.Render(value))
}

func (m model) renderDriveField(label, value string, index int) string {
	if m.driveFocus == index {
		return fmt.Sprintf("%-15s: %s\n", label, focusedStyle.Render(value))
	}
	return fmt.Sprintf("%-15s: %s\n", label, blurredStyle.Render(value))
}
