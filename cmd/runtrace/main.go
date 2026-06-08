// runtrace runs a .COM from a disk image and traces the first N Z80 instructions.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/acockrell/amber-cpm/bdos"
	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

func main() {
	imgPath   := flag.String("img", "", "disk image path")
	comName   := flag.String("com", "", "COM file to run (e.g. DATE)")
	maxSteps  := flag.Int("n", 50, "number of instructions to trace")
	sysTracks := flag.Int("sys", 3, "number of system tracks")
	flag.Parse()

	if *imgPath == "" || *comName == "" {
		fmt.Fprintln(os.Stderr, "usage: runtrace -img <disk.imd> -com <NAME> [-n 50] [-sys 3]")
		os.Exit(1)
	}

	img, err := disk.Open(*imgPath, true, nil)
	if err != nil {
		log.Fatalf("open disk: %v", err)
	}
	defer img.Close()

	drv := disk.NewDrive(img, *sysTracks)

	mem := memory.New()
	z80  := z80.New(mem)
	z80.Reset()

	b := bdos.New("", z80, mem, func() { z80.Halted = true })
	b.Mount(0, drv)
	b.Trace = true

	h := bios.Handlers{
		BDOS:     b.Dispatch,
		WarmBoot: func() { z80.Halted = true },
		CONOUT:   func(ch byte) { fmt.Printf("%c", ch) },
	}
	bios.Init(mem, z80, h)

	// Load the .COM
	data, err := b.LoadCOM(*comName)
	if err != nil {
		log.Fatalf("load %s: %v", *comName, err)
	}
	mem.Load(0x0100, data)
	z80.SP = 0xF000
	z80.PC = 0x0100

	fmt.Fprintf(os.Stderr, "Tracing %s.COM (%d bytes), first %d instructions:\n\n",
		*comName, len(data), *maxSteps)

	for i := 0; i < *maxSteps && !z80.Halted; i++ {
		pc := z80.PC
		op := mem.Read(pc)
		fmt.Fprintf(os.Stderr, "  %04X: %02X  AF=%04X BC=%04X DE=%04X HL=%04X SP=%04X\n",
			pc, op, z80.AF(), z80.BC(), z80.DE(), z80.HL(), z80.SP)
		z80.Step()
	}

	if z80.Halted {
		fmt.Fprintf(os.Stderr, "\nHalted at PC=%04X after %d steps\n", z80.PC, *maxSteps)
	} else {
		fmt.Fprintf(os.Stderr, "\nStopped after %d steps (not halted)\n", *maxSteps)
	}
}
