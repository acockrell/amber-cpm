package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/acockrell/amber-cpm/config"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

func initialModel() model {
	// Setup main list
	items := []list.Item{
		item{title: "[ New Configuration ]", desc: "Create a fresh amber configuration", isNew: true},
	}

	files, _ := filepath.Glob("*.toml")
	sort.Strings(files)
	for _, f := range files {
		items = append(items, item{title: f, desc: "Existing configuration file"})
	}

	l := list.New(items, list.NewDefaultDelegate(), 0, 0)
	l.Title = "Amber Configurations"

	// Setup inputs
	inputs := make([]textinput.Model, 4) // filename, speed, cols, rows
	for i := range inputs {
		inputs[i] = textinput.New()
	}
	inputs[0].Placeholder = "config.toml"
	inputs[1].Placeholder = "4.0"
	inputs[2].Placeholder = "80"
	inputs[3].Placeholder = "24"

	driveInputs := make([]textinput.Model, 5) // system tracks, tracks, heads, sectors, size
	for i := range driveInputs {
		driveInputs[i] = textinput.New()
	}
	driveInputs[0].Placeholder = "0"
	driveInputs[1].Placeholder = "0"
	driveInputs[2].Placeholder = "0"
	driveInputs[3].Placeholder = "0"
	driveInputs[4].Placeholder = "0"

	driveLetterInput := textinput.New()
	driveLetterInput.Placeholder = "A"
	driveLetterInput.CharLimit = 1

	return model{
		state:            stateMainList,
		list:             l,
		inputs:           inputs,
		driveInputs:      driveInputs,
		driveLetterInput: driveLetterInput,
	}
}

func (m *model) initPicker() {
	if m.pickerPath == "" {
		m.pickerPath, _ = os.Getwd()
	}
	m.refreshPicker("")
}

func (m *model) refreshPicker(highlightDir string) {
	m.pickerDirs = []string{".."}
	m.pickerFiles = []string{}

	entries, err := os.ReadDir(m.pickerPath)
	if err == nil {
		allowedExts := []string{".imd", ".td0", ".img"}
		for _, e := range entries {
			if e.IsDir() {
				m.pickerDirs = append(m.pickerDirs, e.Name())
			} else {
				name := strings.ToLower(e.Name())
				for _, ext := range allowedExts {
					if strings.HasSuffix(name, ext) {
						m.pickerFiles = append(m.pickerFiles, e.Name())
						break
					}
				}
			}
		}
	}

	// Default to top
	m.pickerDirIdx = 0
	
	// If we are coming back from a sub-dir, find it in the list and highlight it
	if highlightDir != "" {
		for i, dir := range m.pickerDirs {
			if dir == highlightDir {
				m.pickerDirIdx = i
				break
			}
		}
	}

	if m.pickerDirIdx >= len(m.pickerDirs) {
		m.pickerDirIdx = max(0, len(m.pickerDirs)-1)
	}
	if m.pickerFileIdx >= len(m.pickerFiles) {
		m.pickerFileIdx = max(0, len(m.pickerFiles)-1)
	}
	
	m.pickerDirOff = 0
	m.pickerFileOff = 0
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (m model) Init() tea.Cmd {
	return nil
}

// --- Helpers ---

func (m *model) save() {
	f, err := os.Create(m.curFileName)
	if err != nil {
		return
	}
	defer f.Close()

	enc := toml.NewEncoder(f)
	enc.Encode(m.curConfig)
}

func (m *model) refreshList() {
	items := []list.Item{
		item{title: "[ New Configuration ]", desc: "Create a fresh amber configuration", isNew: true},
	}
	files, _ := filepath.Glob("*.toml")
	sort.Strings(files)
	for _, f := range files {
		items = append(items, item{title: f, desc: "Existing configuration file"})
	}
	m.list.SetItems(items)
}

func (m *model) syncInputsFromConfig() {
	m.inputs[0].SetValue(m.curFileName)
	m.inputs[1].SetValue(fmt.Sprintf("%.1f", m.curConfig.CPU.SpeedMHz))
	m.inputs[2].SetValue(strconv.Itoa(m.curConfig.Display.Columns))
	m.inputs[3].SetValue(strconv.Itoa(m.curConfig.Display.Rows))
}

func (m *model) syncConfigFromInputs() {
	m.curFileName = m.inputs[0].Value()
	speed, _ := strconv.ParseFloat(m.inputs[1].Value(), 64)
	m.curConfig.CPU.SpeedMHz = speed
	cols, _ := strconv.Atoi(m.inputs[2].Value())
	m.curConfig.Display.Columns = cols
	rows, _ := strconv.Atoi(m.inputs[3].Value())
	m.curConfig.Display.Rows = rows
}

func (m *model) applyMachineDefaults() {
	profile, ok := config.GetMachine(m.curConfig.Machine)
	if !ok {
		return
	}
	m.curConfig.CPMVersion = profile.CPMVersion
	m.curConfig.CPU.SpeedMHz = profile.CPUSpeedMHz
	m.curConfig.Display.Columns = profile.Columns
	m.curConfig.Display.Rows = profile.Rows
	m.curConfig.Display.Terminal = profile.Terminal
	m.syncInputsFromConfig()
}

func (m *model) updateDiskInsight(path string) {
	if path == "" {
		m.diskInsight = ""
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		m.diskInsight = ""
		return
	}

	img, err := disk.Open(path, true, nil)
	if err != nil {
		m.diskInsight = fmt.Sprintf("Error: %v", err)
		return
	}
	defer img.Close()

	g := img.Geometry()
	m.diskInsight = fmt.Sprintf("Geometry: %d tracks, %d heads, %d sec/trk, %d bytes/sec (%d KB)",
		g.Tracks, g.Heads, g.Sectors, g.SectorSize, g.TotalBytes()/1024)
}

func main() {
	m := initialModel()
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Println("Error running program:", err)
		os.Exit(1)
	}
}
