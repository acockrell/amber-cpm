package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/acockrell/amber/bdos"
	"github.com/acockrell/amber/bios"
	"github.com/acockrell/amber/ccp"
	"github.com/acockrell/amber/config"
	"github.com/acockrell/amber/cpu"
	"github.com/acockrell/amber/disk"
	"github.com/acockrell/amber/memory"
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

	shell := ccp.New(b, z80, mem)
	b.SetWarmBoot(shell.WarmBoot)

	// Build BIOS handler set
	h := diskIO.Handlers()
	h.BDOS     = b.Dispatch
	h.WarmBoot = shell.WarmBoot
	h.CONST    = func() byte { return b.ConsoleStatus() }
	h.CONIN    = func() byte { return b.ConsoleIn() }
	h.CONOUT   = func(ch byte) { b.ConsoleOut(ch) }

	bios.Init(mem, z80, h)

	fmt.Fprintf(os.Stderr, "amber CP/M 3 — %s  %.1f MHz\n",
		cfg.Machine, cfg.CPU.SpeedMHz)

	switch {
	case *comFile != "":
		runCOM(z80, mem, *comFile)

	case *bootDrive != "":
		idx := driveIndex(*bootDrive)
		if idx < 0 {
			log.Fatalf("invalid boot drive %q", *bootDrive)
		}
		bootFromDisk(z80, mem, diskIO, idx)

	default:
		shell.Run()
	}
}

// runCOM loads a .COM file directly into TPA and executes it.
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

// bootFromDisk loads the bootstrap sector from the given drive and executes it.
// The bootstrap is expected to use BIOS calls to load CPMLDR.COM.
func bootFromDisk(z80 *cpu.CPU, mem *memory.Memory, diskIO *bios.DiskIO, driveIdx int) {
	data, err := diskIO.ReadBootTrack(driveIdx)
	if err != nil {
		log.Fatalf("boot: %v", err)
	}
	mem.Load(0x0100, data)
	z80.SP = 0xF000
	z80.PC = 0x0100
	fmt.Fprintf(os.Stderr, "Booting from drive %c...\n", 'A'+driveIdx)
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
