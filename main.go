package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/acockrell/amber-cpm/bdos"
	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-cpm/ccp"
	"github.com/acockrell/amber-cpm/config"
	"github.com/acockrell/amber-cpm/debug"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/hw"
	"github.com/acockrell/amber-cpm/memory"
	"github.com/acockrell/amber-cpm/ui"
	"github.com/acockrell/amber-z80"
)

func main() {
	configPath := flag.String("config", "cpm.toml", "path to configuration file")
	comFile := flag.String("run", "", "run a .COM file directly (bypasses CCP)")
	bootDrive := flag.String("boot", "", "boot from disk image on given drive letter (e.g. a)")
	trace := flag.Bool("trace", false, "log every BDOS call to stderr")
	traceBIOS := flag.Bool("trace-bios", false, "log every BIOS jump-table port hit (CONIN/CONOUT/CONST/...) to stderr")
	portCat := flag.String("port-catalog", "", "log untrapped I/O ports to this file (- = stderr); writes a summary on exit")
	portLive := flag.Bool("port-live", false, "with -port-catalog: log every untrapped port hit as it happens")
	debugSock := flag.String("debug-socket", "", "unix socket for live CPU/memory inspection (regs, mem, pause, pcsample, watch)")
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
	var mem *memory.Memory
	if profile, ok := config.GetMachine(cfg.Machine); ok && profile.Banked {
		mem = memory.NewBanked()
	} else {
		mem = memory.New()
	}
	z80 := z80.New(mem)
	z80.Reset()

	// Osborne 1/1A hardware bus: bank-select references on ports 0-3,
	// memory-mapped keyboard matrix, monitor ROM, dim-attribute plane
	// (docs/osborne1-hardware.md). Native direct-video software scans
	// the keyboard matrix instead of calling the BIOS — without this it
	// never sees a keystroke.
	var irqTick *hw.IRQTick
	if profile, ok := config.GetMachine(cfg.Machine); ok && profile.IRQHz > 0 {
		irqTick = hw.NewIRQTick(z80, mem, profile.CPUSpeedMHz*1_000_000, profile.IRQHz)
	}

	var bus *hw.OsborneBus
	if profile, ok := config.GetMachine(cfg.Machine); ok && profile.OsborneBus {
		rom, err := os.ReadFile("reference/Osborne-1/os1-144.rom")
		if err != nil {
			rom = nil // ROM reads return open-bus 0xFF; matrix still works
		}
		bus = hw.New(rom,
			func() uint64 { return uint64(time.Now().UnixNano()) },
			hw.DefaultHold,
			bdos.PollConsoleByte,
		)
		bus.Install(mem)
	}

	// Live-inspection socket: a Gate() call per instruction (one atomic
	// load when idle) lets a connected client read registers/memory,
	// pause/step, sample PCs, and watch address ranges while software runs.
	var dbg *debug.Controller
	if *debugSock != "" {
		dbg = debug.NewController(z80, mem)
		dbg.Install()
		closeSock, err := dbg.Serve(*debugSock)
		if err != nil {
			log.Fatalf("debug: %v", err)
		}
		defer closeSock()
		fmt.Fprintf(os.Stderr, "debug socket: %s (nc -U %s, then 'help')\n", *debugSock, *debugSock)
	}

	// Memory-mapped video mirror for machines that have direct video
	// RAM (Osborne 1/1A/Executive at 0xF000). Programs that bypass
	// BIOS CONOUT and paint cells get rendered to the host terminal.
	// Hook is installed on the Memory; renderer.Flush() is called from
	// cleanup so synthetic fixtures see their final frame.
	// Viewport: keeps CP/M output inside a fixed cols×rows box at a
	// known origin so absolute cursor moves don't collide with chrome.
	// Installed whenever the screen is active; -run / -boot without a
	// TTY skip it and emit raw to stdout.
	var viewport *ui.Viewport
	var recentreViewport func()
	if screen.Active() {
		viewport = ui.NewViewport(cfg.Display.Columns, cfg.Display.Rows, os.Stdout)
		recentreViewport = func() {
			originCol := 1
			if screen.Width > cfg.Display.Columns {
				originCol = (screen.Width-cfg.Display.Columns)/2 + 1
			}
			viewport.SetOrigin(3, originCol) // row 1 = menu bar, row 2 = spacer
		}
		recentreViewport()
		bdos.SetConsoleSink(viewport)
	}

	var video *ui.OsborneVideo
	if profile, ok := config.GetMachine(cfg.Machine); ok && profile.VideoRAMBase != 0 {
		var videoOut io.Writer = os.Stdout
		if viewport != nil {
			videoOut = viewport
		}
		video = ui.NewOsborneVideo(
			profile.VideoRAMBase, profile.VideoRAMStride,
			cfg.Display.Columns, cfg.Display.Rows,
			videoOut, ui.DefaultOsborneGlyphs(),
		)
		mem.SetWriteHook(video.OnWrite)
	}

	diskIO := bios.NewDiskIO(mem)
	b := bdos.New(cfg.CPMVersion, z80, mem, nil)
	b.Trace = *trace
	// With the viewport installed, viewport handles wrap and the
	// BDOS-level Osborne wrap-drop logic would corrupt CSI sequence
	// bodies (e.g. the "24;1H" inside "\x1b[24;1H"). Disable it.
	if viewport == nil {
		bdos.SetScreenColumns(cfg.Display.Columns)
	}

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
	if profile, ok := config.GetMachine(cfg.Machine); ok {
		shell.SetCPUClock(profile.CPUSpeedMHz)
	}
	shell.SetColumns(cfg.Display.Columns)
	b.SetWarmBoot(shell.WarmBoot)
	if dbg != nil {
		shell.SetDebug(dbg)
	}
	if irqTick != nil {
		shell.SetIRQ(irqTick)
	}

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
		screen.OnResize(func() {
			menuBar.Render()
			if recentreViewport != nil {
				recentreViewport() // re-centre + full repaint on next flush tick
			}
		})
	}

	h := diskIO.Handlers()
	h.BDOS = b.Dispatch
	h.WarmBoot = shell.WarmBoot
	h.CONST = func() byte { return b.ConsoleStatus() }
	h.CONIN = func() byte { return b.ConsoleIn() }
	h.CONOUT = func(ch byte) { b.ConsoleOut(ch) }

	// Bank wiring: SELMEM swaps the CPU-visible bank atomically; SETBNK
	// stages the source bank for the next MOVE; MOVE does the cross-bank
	// memcpy. Only installed when the profile is Banked — non-Executive
	// machines never see these handlers and behave bit-identically to the
	// pre-banks path.
	if banks := mem.Banks(); banks != nil {
		moveSrcBank := 0
		h.SELMEM = func(bank int) { banks.Select(bank) }
		h.SETBNK = func(bank int) { moveSrcBank = bank }
		h.MOVE = func(dst, src uint16, count int) {
			banks.MoveBank(banks.Active(), dst, moveSrcBank, src, count)
		}
	}
	// HLE BIOS install is deferred to per-mode dispatch below — the real-disk
	// boot path installs its own (CP/M 2.2) personality at the machine's
	// BIOS base and overwrites the CALL-5 trap.

	// Set up port-tap before cleanup, so SIGTERM and normal exit both flush.
	var tap *bios.IOTap
	var tapClose func()
	if *portCat != "" {
		dump, closer, err := openPortCatalog(*portCat)
		if err != nil {
			log.Fatalf("port-catalog: %v", err)
		}
		tap = bios.NewIOTap(dump, *portLive)
		tapClose = closer
	}
	installTap := func() {
		// Bank-select port references (0-3) belong to the Osborne bus;
		// wrap the personality dispatch so they never reach it. Installed
		// here because bios.Init must have wired the CPU closures first.
		if bus != nil {
			innerOut := z80.Out
			innerIn := z80.In
			z80.Out = func(port uint16, val byte) {
				if bus.Port(byte(port)) {
					return
				}
				if innerOut != nil {
					innerOut(port, val)
				}
			}
			z80.In = func(port uint16) byte {
				if bus.Port(byte(port)) {
					return 0xFF // open bus; the reference itself did the work
				}
				if innerIn != nil {
					return innerIn(port)
				}
				return 0xFF
			}
		}
		if tap != nil {
			tap.Install(z80)
		}
		if *traceBIOS {
			bios.InstallTrace(z80, os.Stderr)
		}
	}

	// On exit: flush video first (its ANSI moves the cursor — do this
	// before restoring the terminal), then restore terminal, then flush
	// port catalog.
	cleanup := func() {
		if video != nil {
			video.Flush()
		}
		if viewport != nil {
			viewport.Flush()
		}
		if screen.Active() {
			screen.Reset()
		}
		if router != nil {
			router.Close()
		}
		if tap != nil {
			tap.Report()
			if tapClose != nil {
				tapClose()
			}
			tap = nil
		}
	}
	defer cleanup()

	// Periodic flush so direct-video pokes and console output render
	// in real time. ~30 Hz is below human flicker perception and well
	// above any reasonable BDOS write rate.
	if viewport != nil || video != nil {
		go func() {
			t := time.NewTicker(33 * time.Millisecond)
			defer t.Stop()
			for range t.C {
				if video != nil {
					video.Flush()
				}
				if viewport != nil {
					viewport.Flush()
				}
			}
		}()
	}

	// Also restore terminal on SIGTERM / unhandled SIGINT
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sigCh
		cleanup()
		os.Exit(130)
	}()

	// syncCommon mirrors the page-0 traps and the BIOS jump table
	// across every bank, so a program running in bank ≠ 0 still finds
	// its OUT-trap stubs. Called after every bios.Init.
	syncCommon := func() {
		if banks := mem.Banks(); banks != nil {
			banks.SyncCommon()
		}
	}

	switch {
	case *comFile != "":
		if screen.Active() {
			screen.Clear()
		}
		fmt.Fprintf(os.Stderr, "amber CP/M %s — %s\n", cfg.CPMVersion, cfg.Machine)
		bios.Init(mem, z80, h)
		syncCommon()
		installTap()
		runCOM(z80, mem, *comFile, dbg, irqTick, func() {
			bios.ReinstallTables(bios.NewCPM3(), mem)
			syncCommon()
		})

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
		syncCommon()
		installTap()
		shell.Run()
	}

}

// openPortCatalog opens the destination for port-tap output.
// "-" or empty means stderr.
func openPortCatalog(path string) (io.Writer, func(), error) {
	if path == "" || path == "-" {
		return os.Stderr, func() {}, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	return f, func() { _ = f.Close() }, nil
}

func runCOM(z80 *z80.CPU, mem *memory.Memory, path string, dbg *debug.Controller, irq *hw.IRQTick, reinstall func()) {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("load %s: %v", path, err)
	}
	// Clear TPA up to the start of video RAM. Real Osborne BIOSes
	// don't touch 0xF000–0xFFFF on cold start, and zeroing the video
	// region here would force the ui.OsborneVideo renderer to repaint
	// every cell as the 0x00 glyph before the program runs.
	for i := uint16(0x0100); i < 0xF000; i++ {
		mem.Write(i, 0)
	}
	// The clear also wiped the relocated BDOS trap (bios.AddrBDOSEntry)
	// and the BIOS jump table at 0xE000 — restore them before launch.
	reinstall()
	mem.Load(0x0100, data)
	mem.Write(0x0080, 0) // empty command tail
	bdos.ResetConsoleOutput()
	z80.SP = 0xF000
	z80.PC = 0x0100
	z80.Halted = false
	var cycles uint64
	for !z80.Halted {
		if dbg != nil {
			dbg.Gate()
		}
		if irq != nil {
			irq.Tick(cycles)
		}
		cycles += uint64(z80.Step())
	}
}

// bootFromDisk is reserved for a future native cold-loader path that runs
// the disk's own CCP+BDOS instead of amber's HLE. That work is parked —
// see PLAN.md "Native disk boot (deferred)" — because the per-machine
// cold-loader / DPH / WBOOT plumbing is high-effort and the HLE path
// already runs period software with mounted disk images.
func bootFromDisk(_ *z80.CPU, _ *memory.Memory, _ *bios.DiskIO, driveIdx int, _ *config.Config, _ bios.Handlers) {
	log.Fatalf("boot: native disk boot is deferred — see PLAN.md. " +
		"Run without -boot to use HLE; the same .imd/.td0 images mount " +
		"as drives via the TOML config.")
	_ = driveIdx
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
