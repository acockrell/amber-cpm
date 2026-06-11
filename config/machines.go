package config

// MachineProfile holds hardware defaults for a known CP/M machine.
type MachineProfile struct {
	Name        string
	CPUSpeedMHz float64
	Columns     int
	Rows        int
	Terminal    string
	CPMVersion  string // "2.2" or "3.0"

	// VideoRAMBase / VideoRAMStride: if non-zero, the machine has a
	// memory-mapped video region starting at Base where each row is
	// Stride bytes wide. Programs that bypass BIOS CONOUT and write
	// here get mirrored to the host terminal by the ui.OsborneVideo
	// renderer. Zero means no direct-video support for this profile.
	VideoRAMBase   uint16
	VideoRAMStride uint16

	// Banked: this profile boots CP/M 3 with a banked memory layout
	// (TPA bank + OS bank). main.go uses NewBanked() and wires the
	// BIOS SELMEM/SETBNK/MOVE entries to memory.Banks. Default false
	// preserves the flat-memory behaviour for every non-Executive
	// profile.
	Banked bool

	// OsborneBus: emulate the Osborne 1/1A hardware bus — bank-select
	// I/O references on ports 0-3, memory-mapped keyboard matrix at
	// 0x2201-0x2280, monitor ROM reads, and the 1-bit dim-attribute
	// video plane (docs/osborne1-hardware.md). Required by native
	// direct-video software (CATCHUM, native LADDER) that scans the
	// keyboard hardware instead of calling the BIOS.
	OsborneBus bool

	// IRQHz: periodic maskable-interrupt rate. The Osborne raises one
	// per 60 Hz video frame (Tech Manual p.73). Delivery is guarded —
	// see hw.IRQTick — so programs that never install a handler are
	// unaffected. Zero disables.
	IRQHz float64
}

var machines = map[string]MachineProfile{
	"osborne-1": {
		Name:           "Osborne 1",
		OsborneBus:     true,
		IRQHz:          60,
		CPUSpeedMHz:    4.0,
		Columns:        52,
		Rows:           24,
		Terminal:       "adm3a",
		CPMVersion:     "2.2",
		VideoRAMBase:   0xF000,
		VideoRAMStride: 128,
	},
	"osborne-1a": {
		Name:           "Osborne 1A",
		OsborneBus:     true,
		IRQHz:          60,
		CPUSpeedMHz:    4.0,
		Columns:        80, // stock 80-col video (also Osborne 1 + ScreenPak)
		Rows:           24,
		Terminal:       "adm3a",
		CPMVersion:     "2.2",
		VideoRAMBase:   0xF000,
		VideoRAMStride: 128,
	},
	"osborne-executive": {
		Name:           "Osborne Executive",
		CPUSpeedMHz:    4.0,
		Columns:        80,
		Rows:           24,
		Terminal:       "adm3a",
		CPMVersion:     "3.0",
		VideoRAMBase:   0xF000,
		VideoRAMStride: 128,
		Banked:         true,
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
