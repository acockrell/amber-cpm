package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/acockrell/amber/bdos"
	"github.com/acockrell/amber/bios"
	"github.com/acockrell/amber/ccp"
	"github.com/acockrell/amber/config"
	"github.com/acockrell/amber/cpu"
	"github.com/acockrell/amber/disk"
	"github.com/acockrell/amber/memory"
	"github.com/acockrell/amber/ui"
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
	var bar *ui.StatusBar
	var menuBar *ui.MenuBar
	if screen.Active() {
		bar = ui.NewStatusBar(screen)
	}

	// Goroutine-based stdin reader (enables Ctrl+\ anywhere)
	var router *bdos.InputRouter
	if screen.Active() && *comFile == "" && *bootDrive == "" {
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
	z80  := cpu.New(mem)
	z80.Reset()

	diskIO := bios.NewDiskIO(mem)
	b      := bdos.New(z80, mem, nil)
	b.Trace = *trace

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
		b.Mount(idx, drv)
		diskIO.Mount(idx, drv)
	}

	// Build drive slots for UI
	slots := driveSlots(b)

	// CCP and BIOS setup (must come before menu bar — menu bar holds refs to shell)
	shell := ccp.New(b, diskIO, z80, mem, screen, bar, router)
	b.SetWarmBoot(shell.WarmBoot)

	// Build menu bar and wire callbacks
	if screen.Active() && router != nil {
		menuBar = ui.NewMenuBar(
			screen,
			func() { shell.Quit() },
			shell.ShowOperator,
		)
		menuBar.SetInput(router.Bytes())
		router.SetMenuCallback(menuBar.Activate)
		router.SetOperatorCallback(shell.ShowOperator)
		shell.SetMenuRender(menuBar.Render)
	} else if router != nil {
		router.SetOperatorCallback(shell.ShowOperator)
	}

	// Splash screen (only in interactive TTY mode, not -run/-boot)
	if screen.Active() && *comFile == "" && *bootDrive == "" {
		var inputCh <-chan byte
		if router != nil {
			inputCh = router.Bytes()
		}
		ui.ShowSplash(screen, cfg.Machine, slots, inputCh)
	}

	// Draw menu bar and initial status bar (after splash clears the screen)
	if menuBar != nil {
		menuBar.Render()
	}
	if bar != nil {
		bar.Update(slots)
		screen.OnResize(func() {
			if menuBar != nil {
				menuBar.Render()
			}
			bar.Update(driveSlots(b))
		})
	}

	h := diskIO.Handlers()
	h.BDOS     = b.Dispatch
	h.WarmBoot = shell.WarmBoot
	h.CONST    = func() byte { return b.ConsoleStatus() }
	h.CONIN    = func() byte { return b.ConsoleIn() }
	h.CONOUT   = func(ch byte) { b.ConsoleOut(ch) }
	bios.Init(mem, z80, h)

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
		fmt.Fprintf(os.Stderr, "amber CP/M 3 — %s\n", cfg.Machine)
		runCOM(z80, mem, *comFile)

	case *bootDrive != "":
		fmt.Fprintf(os.Stderr, "amber CP/M 3 — %s\n", cfg.Machine)
		idx := driveIndex(*bootDrive)
		if idx < 0 {
			log.Fatalf("invalid boot drive %q", *bootDrive)
		}
		bootFromDisk(z80, mem, diskIO, idx)

	default:
		shell.Run()
	}
}

func runCOM(z80 *cpu.CPU, mem *memory.Memory, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("load %s: %v", path, err)
	}
	mem.Load(0x0100, data)
	z80.SP = 0xF000
	z80.PC = 0x0100
	for !z80.Halted {
		z80.Step()
	}
}

func bootFromDisk(z80 *cpu.CPU, mem *memory.Memory, diskIO *bios.DiskIO, driveIdx int) {
	data, err := diskIO.ReadBootTrack(driveIdx)
	if err != nil {
		log.Fatalf("boot: %v", err)
	}
	mem.Load(0x0100, data)
	z80.SP = 0xF000
	z80.PC = 0x0100
	fmt.Fprintf(os.Stderr, "Booting from drive %c... (--boot is a stub, not functional)\n", 'A'+driveIdx)
	for !z80.Halted {
		z80.Step()
	}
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
