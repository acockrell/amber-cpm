package main

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/acockrell/amber-cpm/config"
	tea "github.com/charmbracelet/bubbletea"
)

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// If modal is active, any key dismisses it
	if m.errorMsg != "" {
		if _, ok := msg.(tea.KeyMsg); ok {
			m.errorMsg = ""
			return m, nil
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetSize(msg.Width-4, msg.Height-10)
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	}

	switch m.state {
	case stateMainList:
		return m.updateMainList(msg)
	case stateEditor:
		return m.updateEditor(msg)
	case stateDriveEditor:
		return m.updateDriveEditor(msg)
	case stateFilePicker:
		return m.updateFilePicker(msg)
	}

	return m, nil
}

// --- Main List ---

func (m model) updateMainList(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if msg.String() == "enter" {
			i := m.list.SelectedItem().(item)
			if i.isNew {
				m.curConfig = &config.Config{
					Machine: "osborne-1",
					Drives:  make(map[string]config.DriveConfig),
				}
				m.curFileName = "new-config.toml"
				m.applyMachineDefaults()
			} else {
				cfg, err := config.Load(i.title)
				if err != nil {
					return m, nil
				}
				m.curConfig = cfg
				m.curFileName = i.title
			}
			m.syncInputsFromConfig()
			m.state = stateEditor
			m.activePane = 0
			m.focusIndex = 0
			m.inputs[0].Focus()
			return m, nil
		}
	}
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

// --- Editor ---

func (m model) updateEditor(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.state = stateMainList
			return m, nil
		case "tab":
			m.activePane = (m.activePane + 1) % 2
			m.focusIndex = 0
			return m, nil
		case "up", "shift+tab":
			m.focusIndex--
			if m.focusIndex < 0 {
				if m.activePane == 0 {
					m.focusIndex = 6
				} else {
					m.focusIndex = m.getSortedDrivesCount()
				}
			}
		case "down":
			m.focusIndex++
			maxIdx := 6
			if m.activePane == 1 {
				maxIdx = m.getSortedDrivesCount()
			}
			if m.focusIndex > maxIdx {
				m.focusIndex = 0
			}
		case "left", "right":
			if m.activePane == 0 {
				m.handleEditorCycle(msg.String() == "left")
			}
		case "+":
			if m.activePane == 1 {
				m.editingDrive = ""
				m.driveInput = config.DriveConfig{Type: "imd"}
				m.driveLetterInput.SetValue("")
				m.driveInputs[0].SetValue("0")
				m.state = stateDriveEditor
				m.driveFocus = 0
				m.driveLetterInput.Focus()
				return m, nil
			}
		case "-":
			if m.activePane == 1 && m.focusIndex < m.getSortedDrivesCount() {
				drives := m.getSortedDrives()
				delete(m.curConfig.Drives, drives[m.focusIndex])
				return m, nil
			}
		case "enter":
			if m.activePane == 1 {
				drives := m.getSortedDrives()
				if m.focusIndex < len(drives) {
					letter := drives[m.focusIndex]
					m.editingDrive = letter
					m.driveInput = m.curConfig.Drives[letter]
					m.driveLetterInput.SetValue(strings.ToUpper(letter))
					m.driveInputs[0].SetValue(strconv.Itoa(m.driveInput.SystemTracks))
					m.driveInputs[1].SetValue(strconv.Itoa(m.driveInput.Geometry.Tracks))
					m.driveInputs[2].SetValue(strconv.Itoa(m.driveInput.Geometry.Heads))
					m.driveInputs[3].SetValue(strconv.Itoa(m.driveInput.Geometry.Sectors))
					m.driveInputs[4].SetValue(strconv.Itoa(m.driveInput.Geometry.SectorSize))
					m.updateDiskInsight(m.driveInput.Path)
					m.state = stateDriveEditor
					m.driveFocus = 1 // Start at Type
					return m, nil
				} else if m.focusIndex == len(drives) {
					// Save button
					m.syncConfigFromInputs()
					m.save()
					m.state = stateMainList
					m.refreshList()
					return m, nil
				}
			}
		}
	}

	var cmd tea.Cmd
	if m.activePane == 0 {
		switch m.focusIndex {
		case 0:
			m.inputs[0].Focus()
			m.inputs[0], cmd = m.inputs[0].Update(msg)
		case 3:
			m.inputs[1].Focus()
			m.inputs[1], cmd = m.inputs[1].Update(msg)
		case 4:
			m.inputs[2].Focus()
			m.inputs[2], cmd = m.inputs[2].Update(msg)
		case 5:
			m.inputs[3].Focus()
			m.inputs[3], cmd = m.inputs[3].Update(msg)
		default:
			m.blurInputs()
		}
	} else {
		m.blurInputs()
	}

	return m, cmd
}

func (m *model) blurInputs() {
	for i := range m.inputs {
		m.inputs[i].Blur()
	}
}

func (m *model) getSortedDrives() []string {
	var keys []string
	for k := range m.curConfig.Drives {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (m *model) getSortedDrivesCount() int {
	return len(m.curConfig.Drives)
}

// --- Drive Editor ---

func (m model) updateDriveEditor(msg tea.Msg) (tea.Model, tea.Cmd) {
	numFields := 6 // letter, type, path, readonly, system tracks, done
	if m.driveInput.Type == "img" {
		numFields = 10
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.state = stateEditor
			return m, nil
		case "up", "shift+tab":
			m.driveFocus = (m.driveFocus - 1 + numFields) % numFields
		case "down", "tab":
			m.driveFocus = (m.driveFocus + 1) % numFields
		case "left", "right":
			if m.driveFocus == 1 {
				step := 1
				if msg.String() == "left" {
					step = -1
				}
				idx := -1
				for i, t := range driveTypes {
					if t == m.driveInput.Type {
						idx = i
						break
					}
				}
				idx = (idx + step + len(driveTypes)) % len(driveTypes)
				m.driveInput.Type = driveTypes[idx]
			}
			if m.driveFocus == 3 {
				m.driveInput.ReadOnly = !m.driveInput.ReadOnly
			}
		case "enter":
			if m.driveFocus == 2 {
				m.state = stateFilePicker
				m.initPicker()
				return m, nil
			}
			if m.driveFocus == 3 {
				m.driveInput.ReadOnly = !m.driveInput.ReadOnly
			}
			doneIdx := 5
			if m.driveInput.Type == "img" {
				doneIdx = 9
			}
			if m.driveFocus == doneIdx {
				letter := strings.ToLower(m.driveLetterInput.Value())
				if letter == "" {
					m.errorMsg = "Drive letter required"
					return m, nil
				}
				if len(letter) != 1 || letter[0] < 'a' || letter[0] > 'z' {
					m.errorMsg = "Invalid drive letter (A-Z)"
					return m, nil
				}
				if m.editingDrive == "" || letter != m.editingDrive {
					if _, ok := m.curConfig.Drives[letter]; ok {
						m.errorMsg = "Drive letter already in use"
						return m, nil
					}
				}

				m.driveInput.SystemTracks, _ = strconv.Atoi(m.driveInputs[0].Value())
				if m.driveInput.Type == "img" {
					m.driveInput.Geometry.Tracks, _ = strconv.Atoi(m.driveInputs[1].Value())
					m.driveInput.Geometry.Heads, _ = strconv.Atoi(m.driveInputs[2].Value())
					m.driveInput.Geometry.Sectors, _ = strconv.Atoi(m.driveInputs[3].Value())
					m.driveInput.Geometry.SectorSize, _ = strconv.Atoi(m.driveInputs[4].Value())
				}

				// If we renamed the drive, delete the old key
				if m.editingDrive != "" && letter != m.editingDrive {
					delete(m.curConfig.Drives, m.editingDrive)
				}
				m.curConfig.Drives[letter] = m.driveInput
				m.state = stateEditor
				return m, nil
			}
		}
	}

	var cmd tea.Cmd
	focusIdx := -1
	switch m.driveFocus {
	case 0:
		m.driveLetterInput.Focus()
		m.driveLetterInput, cmd = m.driveLetterInput.Update(msg)
	case 4:
		focusIdx = 0
	case 5:
		focusIdx = 1
	case 6:
		focusIdx = 2
	case 7:
		focusIdx = 3
	case 8:
		focusIdx = 4
	}

	if m.driveFocus != 0 {
		m.driveLetterInput.Blur()
	}

	for i := range m.driveInputs {
		if i == focusIdx {
			m.driveInputs[i].Focus()
			m.driveInputs[i], cmd = m.driveInputs[i].Update(msg)
		} else {
			m.driveInputs[i].Blur()
		}
	}

	return m, cmd
}

func (m *model) handleEditorCycle(left bool) {
	step := 1
	if left {
		step = -1
	}

	switch m.focusIndex {
	case 1: // Machine
		idx := -1
		for i, name := range machinesList {
			if name == m.curConfig.Machine {
				idx = i
				break
			}
		}
		idx = (idx + step + len(machinesList)) % len(machinesList)
		m.curConfig.Machine = machinesList[idx]
		m.applyMachineDefaults()
	case 2: // CPM
		if m.curConfig.CPMVersion == "2.2" {
			m.curConfig.CPMVersion = "3.0"
		} else {
			m.curConfig.CPMVersion = "2.2"
		}
	case 6: // Terminal
		idx := -1
		for i, name := range terminals {
			if name == m.curConfig.Display.Terminal {
				idx = i
				break
			}
		}
		idx = (idx + step + len(terminals)) % len(terminals)
		m.curConfig.Display.Terminal = terminals[idx]
	}
}

// --- File Picker ---

func (m model) updateFilePicker(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.state = stateDriveEditor
			return m, nil
		case "tab", "shift+tab":
			m.pickerActive = (m.pickerActive + 1) % 2
		case "up":
			if m.pickerActive == 0 {
				m.pickerDirIdx = (m.pickerDirIdx - 1 + len(m.pickerDirs)) % len(m.pickerDirs)
			} else if len(m.pickerFiles) > 0 {
				m.pickerFileIdx = (m.pickerFileIdx - 1 + len(m.pickerFiles)) % len(m.pickerFiles)
			}
		case "down":
			if m.pickerActive == 0 {
				m.pickerDirIdx = (m.pickerDirIdx + 1) % len(m.pickerDirs)
			} else if len(m.pickerFiles) > 0 {
				m.pickerFileIdx = (m.pickerFileIdx + 1) % len(m.pickerFiles)
			}
		case "left":
			if m.pickerActive == 0 {
				oldDir := filepath.Base(m.pickerPath)
				m.pickerPath = filepath.Dir(m.pickerPath)
				m.refreshPicker(oldDir)
			} else {
				m.pickerActive = 0
			}
		case "right":
			if m.pickerActive == 0 {
				dir := m.pickerDirs[m.pickerDirIdx]
				m.pickerPath = filepath.Clean(filepath.Join(m.pickerPath, dir))
				m.refreshPicker("")
			}
		case "enter":
			if m.pickerActive == 0 {
				dir := m.pickerDirs[m.pickerDirIdx]
				if dir == ".." {
					oldDir := filepath.Base(m.pickerPath)
					m.pickerPath = filepath.Dir(m.pickerPath)
					m.refreshPicker(oldDir)
				} else {
					m.pickerPath = filepath.Clean(filepath.Join(m.pickerPath, dir))
					m.refreshPicker("")
				}
			} else if len(m.pickerFiles) > 0 {
				m.driveInput.Path = filepath.Join(m.pickerPath, m.pickerFiles[m.pickerFileIdx])
				m.updateDiskInsight(m.driveInput.Path)
				m.state = stateDriveEditor
			}
		case "s":
			if m.driveInput.Type == "hostfs" {
				m.driveInput.Path = m.pickerPath
				m.state = stateDriveEditor
				return m, nil
			}
		}
	}

	return m, nil
}
