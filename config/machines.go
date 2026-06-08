package config

// SystemImage describes where on disk the period CCP+BDOS image lives and
// where it has to land in RAM for the machine's loader to find it. Zero
// values mean "machine does not support -boot from a period system disk."
type SystemImage struct {
	// Disk source (raw physical layout, head 0, sectors 1-based).
	Track  int
	Sector int
	Size   int // bytes to load

	// RAM destination.
	LoadAddr  uint16 // where the image is written (CCP base)
	ColdEntry uint16 // initial PC (usually = LoadAddr, the CCP cold start)
	BDOSEntry uint16 // target of the JP installed at 0x0005
}

// MachineProfile holds hardware defaults for a known CP/M machine.
type MachineProfile struct {
	Name        string
	CPUSpeedMHz float64
	Columns     int
	Rows        int
	Terminal    string
	CPMVersion  string // "2.2" or "3.0"

	// BIOSBase is the address at which the BIOS jump table is installed.
	// Zero means use the package default (0xE000).
	BIOSBase uint16

	// SystemImage describes the on-disk CCP+BDOS image and where it lands
	// in RAM during -boot. Zero-valued for machines that don't yet have a
	// real-disk boot path wired.
	SystemImage SystemImage
}

var machines = map[string]MachineProfile{
	"osborne-1": {
		Name:        "Osborne 1",
		CPUSpeedMHz: 4.0,
		Columns:     52,
		Rows:        24,
		Terminal:    "adm3a",
		CPMVersion:  "2.2",

		// Period Osborne 1 CP/M 2.2 system layout:
		//   BIOS lives at 0xEF00 (ROM origin, mirrored into RAM at boot).
		//   CCP+BDOS image = 0x1600 bytes laid out by SYSGEN onto reserved
		//   tracks 0–2 starting at (track 0, sector 2) — sector 1 holds
		//   the cold-boot loader, which our Go BIOS substitutes for.
		//   CBASE = 0xEF00 - 0x1600 = 0xD900 (CCP cold entry).
		//   BDOS entry = CBASE + 0x806 = 0xE106 (target of the JP at 0x0005).
		BIOSBase: 0xEF00,
		SystemImage: SystemImage{
			Track: 0, Sector: 2, Size: 0x1600,
			LoadAddr: 0xD900, ColdEntry: 0xD900, BDOSEntry: 0xE106,
		},
	},
	"osborne-1a": {
		Name:        "Osborne 1A",
		CPUSpeedMHz: 4.0,
		Columns:     80, // ScreenPak 80-column adapter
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
