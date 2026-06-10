package main

import (
	"github.com/acockrell/amber-cpm/config"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

// --- Styles ---

var (
	// Colors
	bgCol      = lipgloss.Color("#1a1a1a") // Dark Gray
	headerCol  = lipgloss.Color("#000000") // Black
	goldCol    = lipgloss.Color("#FFD700") // Gold
	focusedCol = lipgloss.Color("205")
	blurredCol = lipgloss.Color("240")
	errorCol   = lipgloss.Color("#FF0000")

	// Styles
	appStyle = lipgloss.NewStyle().
			Background(bgCol).
			Foreground(lipgloss.Color("#ffffff"))

	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(goldCol).
			Background(headerCol).
			Padding(0, 1)

	headerBarStyle = lipgloss.NewStyle().
			Background(headerCol)

	headerStyle  = lipgloss.NewStyle().Margin(1, 0, 1, 0).Bold(true).Underline(true)
	focusedStyle = lipgloss.NewStyle().Foreground(focusedCol)
	blurredStyle = lipgloss.NewStyle().Foreground(blurredCol)
	helpStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))

	// Layout Styles
	docStyle = lipgloss.NewStyle().Padding(1, 2)
	
	paneStyle = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(lipgloss.Color("63")).
			Padding(1).
			Background(bgCol)

	focusedPaneStyle = paneStyle.Copy().
				BorderForeground(focusedCol)

	footerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#AFAFAF")).
			Background(headerCol).
			Padding(0, 1)

	errorStyle = lipgloss.NewStyle().Foreground(errorCol).Bold(true)

	modalStyle = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(errorCol).
			Padding(1, 4).
			Background(bgCol).
			Align(lipgloss.Center)
)

// --- Data ---

var machinesList = []string{
	"osborne-1",
	"osborne-1a",
	"osborne-executive",
	"kaypro-10",
	"trs80-model4",
	"amstrad-pcw",
	"generic",
}

var driveTypes = []string{"imd", "td0", "img", "hostfs"}
var terminals = []string{"adm3a", "vt100", "ansi"}

// --- List Item ---

type item struct {
	title, desc string
	isNew       bool
}

func (i item) Title() string       { return i.title }
func (i item) Description() string { return i.desc }
func (i item) FilterValue() string { return i.title }

// --- App State ---

type sessionState int

const (
	stateMainList sessionState = iota
	stateEditor
	stateDriveEditor
	stateFilePicker
)

type model struct {
	state       sessionState
	list        list.Model
	curConfig   *config.Config
	curFileName string
	width       int
	height      int

	// Editor state
	activePane int // 0: Machine Profile, 1: Drive Mounts
	focusIndex int // index within active pane
	inputs     []textinput.Model
	errorMsg   string

	// Drive Editor state
	editingDrive string // "a", "b", "c", ...
	driveInput   config.DriveConfig
	driveFocus   int // 0: letter, 1: type, 2: path, 3: readonly, 4: system tracks, 5: tracks, 6: heads, 7: sectors, 8: size, 9: done
	driveInputs  []textinput.Model
	driveLetterInput textinput.Model

	// File Picker state
	pickerPath      string
	pickerDirs      []string
	pickerFiles     []string
	pickerDirIdx    int
	pickerFileIdx   int
	pickerDirOff    int // Scroll offset for dirs
	pickerFileOff   int // Scroll offset for files
	pickerActive    int // 0: Dirs, 1: Files
	diskInsight     string
}
