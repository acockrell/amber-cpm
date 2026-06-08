package config

// MachineProfile holds hardware defaults for a known CP/M machine.
type MachineProfile struct {
	Name       string
	CPUSpeedMHz float64
	Columns    int
	Rows       int
	Terminal   string
}

var machines = map[string]MachineProfile{
	"osborne-1": {
		Name:        "Osborne 1",
		CPUSpeedMHz: 4.0,
		Columns:     52,
		Rows:        24,
		Terminal:    "adm3a",
	},
	"osborne-executive": {
		Name:        "Osborne Executive",
		CPUSpeedMHz: 4.0,
		Columns:     80,
		Rows:        24,
		Terminal:    "adm3a",
	},
	"kaypro-10": {
		Name:        "Kaypro 10",
		CPUSpeedMHz: 2.5,
		Columns:     80,
		Rows:        24,
		Terminal:    "adm3a",
	},
	"trs80-model4": {
		Name:        "TRS-80 Model 4",
		CPUSpeedMHz: 4.0,
		Columns:     80,
		Rows:        24,
		Terminal:    "vt100",
	},
	"amstrad-pcw": {
		Name:        "Amstrad PCW",
		CPUSpeedMHz: 4.0,
		Columns:     90,
		Rows:        32,
		Terminal:    "ansi",
	},
	"generic": {
		Name:        "Generic CP/M 3",
		CPUSpeedMHz: 4.0,
		Columns:     80,
		Rows:        24,
		Terminal:    "ansi",
	},
}

func GetMachine(name string) (MachineProfile, bool) {
	p, ok := machines[name]
	return p, ok
}
