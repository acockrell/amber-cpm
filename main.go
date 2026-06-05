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
	comFile := flag.String("run", "", "run a .COM file directly (bypasses CCP)")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	mem := memory.New()
	z80 := cpu.New(mem)
	z80.Reset()

	b := bdos.New(z80, mem, nil) // warm boot set below after CCP is created

	// Mount drives from config
	for letter, dcfg := range cfg.Drives {
		idx := driveIndex(letter)
		if idx < 0 {
			log.Fatalf("invalid drive letter %q", letter)
		}

		var img disk.DiskImage
		switch dcfg.Type {
		case "hostfs":
			img, err = disk.OpenHostFS(dcfg.Path, dcfg.ReadOnly)
		case "imd", "td0", "img", "dsk", "hd", "ima":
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
			img, err = disk.Open(dcfg.Path, dcfg.ReadOnly, geom)
		default:
			log.Fatalf("drive %s: unknown type %q", letter, dcfg.Type)
		}
		if err != nil {
			log.Fatalf("drive %s: %v", letter, err)
		}
		b.Mount(idx, disk.NewDrive(img, 0))
	}

	shell := ccp.New(b, z80, mem)

	// Wire warm boot to CCP
	b.SetWarmBoot(shell.WarmBoot)

	// Install BIOS traps
	bios.Init(mem, z80, b.Dispatch, shell.WarmBoot)

	fmt.Fprintf(os.Stderr, "amber CP/M 3 — %s  %.1f MHz\n",
		cfg.Machine, cfg.CPU.SpeedMHz)

	if *comFile != "" {
		// Direct .COM execution — load and run, then exit
		data, err := os.ReadFile(*comFile)
		if err != nil {
			log.Fatalf("load %s: %v", *comFile, err)
		}
		mem.Load(0x0100, data)
		z80.SP = 0xF000
		z80.PC = 0x0100
		for !z80.Halted {
			z80.Step()
		}
		return
	}

	shell.Run()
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
