package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/acockrell/amber-cpm/bdos"
	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-cpm/ccp"
	"github.com/acockrell/amber-cpm/config"
	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
	"github.com/acockrell/amber-cpm/ui"
)

func main() {
	configPath := flag.String("config", "cpm.toml", "path to configuration file")
	comFile    := flag.String("run", "", "run a .COM file directly (bypasses CCP)")
	bootDrive  := flag.String("boot", "", "boot from disk image on given drive letter (e.g. a)")
	trace      := flag.Bool("trace", false, "log every BDOS call to stderr")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	// --- Terminal setup ---
	screen := ui.NewScreen()
	var menuBar *ui.MenuBar

	// Goroutine-based stdin reader (enables Ctrl+\ anywhere).
	// Active whenever the screen is a real TTY, including -run mode.
	var router *bdos.InputRouter
	if screen.Active() {
		r, err := bdos.NewInputRouter()
		if err != nil {
			log.Fatalf("input router: %v", err)
		}
		router = r
		if router != nil {
			bdos.SetInputRouter(router)
		}
	}

	// --- Emulator core ---
	mem := memory.New()
	z80  := z80.New(mem)
	z80.Reset()

	diskIO := bios.NewDiskIO(mem)
	b      := bdos.New(cfg.CPMVersion, z80, mem, nil)
	b.Trace = *trace
	bdos.SetScreenColumns(cfg.Display.Columns)

	// Mount drives from config
	for letter, dcfg := range cfg.Drives {
		idx := driveIndex(letter)
		if idx < 0 {
			log.Fatalf("invalid drive letter %q", letter)
		}
		img, err := openImage(dcfg)
		if err != nil {
			log.Fatalf("drive %s: %v", letter, err)
		}
		drv := disk.NewDrive(img, dcfg.SystemTracks)
		drv.Path = dcfg.Path
		b.Mount(idx, drv)
		diskIO.Mount(idx, drv)
	}

	// Build drive slots for UI
	slots := driveSlots(b)

	// CCP and BIOS setup (must come before menu bar — menu bar holds refs to shell)
	shell := ccp.New(b, diskIO, z80, mem, screen, router)
	b.SetWarmBoot(shell.WarmBoot)

	// Build menu bar and wire callbacks
	if screen.Active() && router != nil {
		menuBar = ui.NewMenuBar(
			screen,
			cfg.CPMVersion,
			func() { shell.Quit() },
			shell.ShowOperator,
		)
		menuBar.SetInput(router.Bytes())
		router.SetMenuCallback(menuBar.Activate)
		shell.SetMenuRender(menuBar.Render)
		shell.SetMenuTrigger(menuBar.Activate)
	}

	// Splash screen (only in interactive TTY mode, not -run/-boot)
	if screen.Active() && *comFile == "" && *bootDrive == "" {
		var inputCh <-chan byte
		if router != nil {
			inputCh = router.Bytes()
		}
		ui.ShowSplash(screen, cfg.Machine, cfg.CPMVersion, slots, inputCh)
	}

	// Draw menu bar after splash clears the screen
	if menuBar != nil {
		menuBar.Render()
		screen.OnResize(func() { menuBar.Render() })
	}

	h := diskIO.Handlers()
	h.BDOS     = b.Dispatch
	h.WarmBoot = shell.WarmBoot
	h.CONST    = func() byte { return b.ConsoleStatus() }
	h.CONIN    = func() byte { return b.ConsoleIn() }
	h.CONOUT   = func(ch byte) { b.ConsoleOut(ch) }
	// HLE BIOS install is deferred to per-mode dispatch below — the real-disk
	// boot path installs its own (CP/M 2.2) personality at the machine's
	// BIOS base and overwrites the CALL-5 trap.

	// On exit: restore terminal
	cleanup := func() {
		if screen.Active() {
			screen.Reset()
		}
		if router != nil {
			router.Close()
		}
	}
	defer cleanup()

	// Also restore terminal on SIGTERM / unhandled SIGINT
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sigCh
		cleanup()
		os.Exit(130)
	}()

	switch {
	case *comFile != "":
		if screen.Active() {
			screen.Clear()
		}
		fmt.Fprintf(os.Stderr, "amber CP/M %s — %s\n", cfg.CPMVersion, cfg.Machine)
		bios.Init(mem, z80, h)
		runCOM(z80, mem, *comFile)

	case *bootDrive != "":
		fmt.Fprintf(os.Stderr, "amber CP/M %s — %s (booting from %s:)\n",
			cfg.CPMVersion, cfg.Machine, *bootDrive)
		idx := driveIndex(*bootDrive)
		if idx < 0 {
			log.Fatalf("invalid boot drive %q", *bootDrive)
		}
		bootFromDisk(z80, mem, diskIO, idx, cfg, h)

	default:
		bios.Init(mem, z80, h)
		shell.Run()
	}
}

func runCOM(z80 *z80.CPU, mem *memory.Memory, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("load %s: %v", path, err)
	}
	// Clear TPA, load program, zero command tail and FCBs
	for i := uint16(0); i < 0xFF00; i++ {
		mem.Write(0x0100+i, 0)
	}
	mem.Load(0x0100, data)
	mem.Write(0x0080, 0) // empty command tail
	bdos.ResetConsoleOutput()
	z80.SP = 0xF000
	z80.PC = 0x0100
	z80.Halted = false
	for !z80.Halted {
		z80.Step()
	}
}

// bootFromDisk boots from a period system disk on the given drive. It
// loads the on-disk CCP+BDOS image into RAM at the machine's canonical
// CBASE, installs the CP/M 2.2 BIOS jump table at the machine's BIOS
// base, replaces the integrated-BDOS CALL-5 OUT trap with a JP to the
// disk-resident BDOS entry, and jumps to the CCP cold start. From that
// point on the disk's BDOS services syscalls natively; only BIOS calls
// trap into Go.
//
// Only CP/M 2.2 machines with a populated MachineProfile.SystemImage
// are supported. Phase 3.6 of PLAN.md.
func bootFromDisk(z80 *z80.CPU, mem *memory.Memory, diskIO *bios.DiskIO, driveIdx int, cfg *config.Config, h bios.Handlers) {
	if cfg.CPMVersion != "2.2" {
		log.Fatalf("boot: -boot requires cpm_version=\"2.2\" (got %q)", cfg.CPMVersion)
	}
	profile, ok := config.GetMachine(cfg.Machine)
	if !ok {
		log.Fatalf("boot: unknown machine %q", cfg.Machine)
	}
	si := profile.SystemImage
	if si.Size == 0 {
		log.Fatalf("boot: machine %q has no SystemImage layout (system disk boot not yet wired)", cfg.Machine)
	}
	drv := diskIO.Drive(driveIdx)
	if drv == nil {
		log.Fatalf("boot: drive %c not mounted", 'A'+driveIdx)
	}

	image, err := loadSystemImage(drv, si)
	if err != nil {
		log.Fatalf("boot: %v", err)
	}
	mem.Load(si.LoadAddr, image)

	// Install the CP/M 2.2 BIOS personality at the machine's BIOS base.
	bios.InitWith(bios.NewCPM22At(profile.BIOSBase), mem, z80, h)
	// Lay out per-drive DPH/DPB/ALV/CSV so the disk's BDOS can find the
	// disk geometry it expects.
	dphs := bios.InstallCPM22DPH(mem, profile.BIOSBase, diskIO.Drives())
	diskIO.SetDPHs(dphs)
	// The Osborne cold loader JPs to BIOS BOOT once CCP+BDOS is in RAM.
	// On real hardware BIOS BOOT inits hardware then JPs to CCP cold
	// entry. The HLE BIOS has no hardware to init, so make BIOS BOOT
	// and WBOOT direct JP-to-CBASE — bypassing the OUT trap that would
	// otherwise fire the integrated CCP's WarmBoot (which halts the CPU
	// and exits). Other BIOS entries keep their OUT traps.
	installDirectJP(mem, profile.BIOSBase+0, si.LoadAddr) // BOOT
	installDirectJP(mem, profile.BIOSBase+3, si.LoadAddr) // WBOOT
	// Replace the CALL-5 OUT trap with a JP to the on-disk BDOS entry —
	// from here on CP/M syscalls run on the disk's BDOS, not the Go BDOS.
	bios.InstallBDOSJump(mem, si.BDOSEntry)
	// Initial drive/user byte.
	bios.SetDriveUser(mem, driveIdx, 0)

	z80.SP = 0xF000
	z80.PC = si.ColdEntry
	z80.Halted = false
	for !z80.Halted {
		z80.Step()
	}
}

// installDirectJP writes a 3-byte JP nn at addr in mem. Used by the
// real-disk boot path to replace BIOS BOOT/WBOOT OUT traps with direct
// jumps into CCP, so the disk's BDOS can call back into "BIOS" without
// firing the integrated CCP's halt-on-warmboot handler.
func installDirectJP(mem *memory.Memory, addr, target uint16) {
	mem.Write(addr, 0xC3)
	mem.Write(addr+1, byte(target))
	mem.Write(addr+2, byte(target>>8))
}

// loadSystemImage reads a CCP+BDOS image from the drive's reserved area
// starting at (si.Track, si.Sector) — logical sectors — and applies the
// drive's BIOS sector skew so the bytes come back in the order SYSGEN
// originally wrote them. Returns si.Size bytes (or fewer if the disk
// ends first).
func loadSystemImage(drv *disk.Drive, si config.SystemImage) ([]byte, error) {
	geom := drv.Image.Geometry()
	spt := geom.Sectors
	if spt <= 0 {
		return nil, fmt.Errorf("loadSystemImage: drive reports 0 sectors/track")
	}
	secSize := geom.SectorSize
	nSectors := (si.Size + secSize - 1) / secSize

	out := make([]byte, 0, nSectors*secSize)
	for i := 0; i < nSectors; i++ {
		// Walk the disk in logical-sector order starting at (si.Track, si.Sector).
		absLog := (si.Sector - 1) + i        // 0-based logical index from start of track
		relLog := absLog % spt               // logical position within current track
		track := si.Track + absLog/spt

		// Translate logical → physical via the drive's BIOS skew table.
		var physSec int
		if len(drv.Params.Skew) == spt {
			physSec = drv.Params.Skew[relLog]
		} else {
			physSec = relLog + 1 // 1-based, no skew
		}

		data, err := drv.Image.ReadSector(track, 0, physSec)
		if err != nil {
			return nil, fmt.Errorf("loadSystemImage: track %d phys-sec %d: %w", track, physSec, err)
		}
		out = append(out, data...)
	}
	if len(out) > si.Size {
		out = out[:si.Size]
	}
	return out, nil
}

func openImage(dcfg config.DriveConfig) (disk.DiskImage, error) {
	switch dcfg.Type {
	case "hostfs":
		return disk.OpenHostFS(dcfg.Path, dcfg.ReadOnly)
	default:
		var geom *disk.Geometry
		if dcfg.Geometry.Tracks > 0 {
			g := disk.Geometry{
				Tracks:     dcfg.Geometry.Tracks,
				Heads:      dcfg.Geometry.Heads,
				Sectors:    dcfg.Geometry.Sectors,
				SectorSize: dcfg.Geometry.SectorSize,
			}
			geom = &g
		}
		return disk.Open(dcfg.Path, dcfg.ReadOnly, geom)
	}
}

func driveIndex(letter string) int {
	if len(letter) != 1 {
		return -1
	}
	ch := letter[0]
	if ch >= 'a' && ch <= 'p' {
		return int(ch - 'a')
	}
	if ch >= 'A' && ch <= 'P' {
		return int(ch - 'A')
	}
	return -1
}

func driveSlots(b *bdos.BDOS) []ui.DriveSlot {
	slots := make([]ui.DriveSlot, 16)
	for i := range slots {
		slots[i].Letter = byte('A' + i)
		path, ro, mounted := b.DriveInfo(i)
		if !mounted {
			slots[i].Empty = true
		} else {
			slots[i].ImagePath = path
			slots[i].ReadOnly = ro
		}
	}
	return slots
}
