package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/acockrell/amber/bdos"
	"github.com/acockrell/amber/bios"
	"github.com/acockrell/amber/config"
	"github.com/acockrell/amber/cpu"
	"github.com/acockrell/amber/disk"
	"github.com/acockrell/amber/memory"
)

const (
	addrTPA = 0x0100 // programs load here
	addrFCB = 0x005C // default FCB
	addrDMA = 0x0080 // default DMA buffer
)

func main() {
	configPath := flag.String("config", "cpm.toml", "path to configuration file")
	comFile := flag.String("run", "", "directly run a .COM file (bypasses CCP)")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	mem := memory.New()
	z80 := cpu.New(mem)
	z80.Reset()

	// Warm boot: for now just halts — CCP not yet implemented
	warmBoot := func() {
		fmt.Fprintln(os.Stderr, "\r\nWarm boot.")
		z80.Halted = true
	}

	b := bdos.New(z80, mem, warmBoot)

	// Mount drives from config
	for letter, dcfg := range cfg.Drives {
		if len(letter) != 1 {
			log.Fatalf("invalid drive letter %q", letter)
		}
		idx := int(letter[0]-'a')
		if idx < 0 || idx > 15 {
			idx = int(letter[0]-'A')
		}

		var img disk.DiskImage
		switch dcfg.Type {
		case "hostfs":
			img, err = disk.OpenHostFS(dcfg.Path, dcfg.ReadOnly)
		case "imd", "td0", "img", "dsk", "hd":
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

	// Install BIOS traps
	bios.Init(mem, z80, b.Dispatch, warmBoot)

	// If -run is given, load the .COM directly into TPA and execute
	if *comFile != "" {
		runCOM(z80, mem, b, *comFile)
		return
	}

	// TODO: boot from disk (Phase 5 CCP)
	fmt.Fprintf(os.Stderr, "amber — CP/M 3.0 emulator\n")
	fmt.Fprintf(os.Stderr, "Machine: %s  CPU: %.1f MHz\n", cfg.Machine, cfg.CPU.SpeedMHz)
	fmt.Fprintln(os.Stderr, "No -run file specified and CCP not yet implemented.")
}

func runCOM(z80 *cpu.CPU, mem *memory.Memory, b *bdos.BDOS, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("load %s: %v", path, err)
	}

	// Load at TPA
	mem.Load(addrTPA, data)

	// Set up stack below BDOS trap area
	z80.SP = 0xF000
	z80.PC = addrTPA

	// Run until halted
	halt := make(chan struct{})
	done := make(chan struct{})
	go func() {
		z80.Run(halt)
		close(done)
	}()
	<-done
}
