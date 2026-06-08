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

		// Authoritative values from disassembling the Osborne 1.44 BIOS ROM
		// (reference/Osborne-1/os1-144.rom, cold-boot loader at 0x0271–0x02AA):
		//   - Probe reads track 0 sector 1, expects "C3 5C xx" (JP cold_entry).
		//   - CBASE := (xx - 3) << 8. For period system disks xx = 0xCE,
		//     so CBASE = 0xCB00.
		//   - 0x1600 bytes (CCP 0x800 + BDOS 0xE00) loaded at CBASE.
		//   - JP CBASE + 0x1600 = 0xE100 (BIOS BOOT entry — our HLE BIOS
		//     personality installs the jump table here).
		//   - BDOS entry = CBASE + 0x806 = 0xD306 (target of the JP we
		//     write into 0x0005 to replace the integrated-BDOS OUT trap).
		BIOSBase: 0xE100,
		SystemImage: SystemImage{
			Track: 0, Sector: 1, Size: 0x1600,
			LoadAddr: 0xCB00, ColdEntry: 0xE100, BDOSEntry: 0xD306,
		},
	},
	"osborne-1a": {
		Name:        "Osborne 1A",
		CPUSpeedMHz: 4.0,
		Columns:     80, // stock 80-col video (also Osborne 1 + ScreenPak)
		Rows:        24,
		Terminal:    "adm3a",
		CPMVersion:  "2.2",

		// Same 1.44 BIOS, same loader, same canonical CCP+BDOS layout. The
		// 1A's only meaningful difference is double-density disk support;
		// the on-disk system image and target RAM addresses are identical.
		BIOSBase: 0xE100,
		SystemImage: SystemImage{
			Track: 0, Sector: 1, Size: 0x1600,
			LoadAddr: 0xCB00, ColdEntry: 0xE100, BDOSEntry: 0xD306,
		},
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
