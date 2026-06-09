package config

// MachineProfile holds hardware defaults for a known CP/M machine.
type MachineProfile struct {
	Name        string
	CPUSpeedMHz float64
	Columns     int
	Rows        int
	Terminal    string
	CPMVersion  string // "2.2" or "3.0"
}

var machines = map[string]MachineProfile{
	"osborne-1": {
		Name:        "Osborne 1",
		CPUSpeedMHz: 4.0,
		Columns:     52,
		Rows:        24,
		Terminal:    "adm3a",
		CPMVersion:  "2.2",
	},
	"osborne-1a": {
		Name:        "Osborne 1A",
		CPUSpeedMHz: 4.0,
		Columns:     80, // stock 80-col video (also Osborne 1 + ScreenPak)
		Rows:        24,
		Terminal:    "adm3a",
		CPMVersion:  "2.2",
	},
	"osborne-executive": {
		Name:        "Osborne Executive",
		CPUSpeedMHz: 4.0,
		Columns:     80,
		Rows:        24,
		Terminal:    "adm3a",
		CPMVersion:  "3.0",
	},
	"kaypro-10": {
		Name:        "Kaypro 10",
		CPUSpeedMHz: 2.5,
		Columns:     80,
		Rows:        24,
		Terminal:    "adm3a",
		CPMVersion:  "2.2",
	},
	"trs80-model4": {
		Name:        "TRS-80 Model 4",
		CPUSpeedMHz: 4.0,
		Columns:     80,
		Rows:        24,
		Terminal:    "vt100",
		CPMVersion:  "3.0",
	},
	"amstrad-pcw": {
		Name:        "Amstrad PCW",
		CPUSpeedMHz: 4.0,
		Columns:     90,
		Rows:        32,
		Terminal:    "ansi",
		CPMVersion:  "3.0",
	},
	"generic": {
		Name:        "Generic CP/M 3",
		CPUSpeedMHz: 4.0,
		Columns:     80,
		Rows:        24,
		Terminal:    "ansi",
		CPMVersion:  "3.0",
	},
}

func GetMachine(name string) (MachineProfile, bool) {
	p, ok := machines[name]
	return p, ok
}
