// runtrace runs a .COM and traces Z80 execution.
//
// Three input modes:
//   -img + -com   : load NAME.COM from a CP/M disk image
//   -path FILE    : load FILE directly from the host filesystem
//   -drive DIR    : mount DIR as hostfs drive A, then -com NAME loads NAME.COM
//
// Three trace modes (combine as needed):
//   -n N          : trace the first N instructions from PC=0x0100
//   -tail N       : keep a ring buffer of the last N instructions and dump it
//                   on halt — perfect for "what was running just before it died?"
//   -after-bdos N : skip the first N BDOS calls, then start per-instruction trace
//                   (useful when a program prints a lot before the interesting bit)
//
// Default behavior with no instruction-tracing flag: just run to halt, log
// every BDOS call (same as amber -trace), no instruction-level trace.
package main

import (
	"container/ring"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/acockrell/amber-cpm/bdos"
	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

func main() {
	imgPath   := flag.String("img", "", "disk image path (use with -com)")
	drivePath := flag.String("drive", "", "host directory to mount as drive A (use with -com)")
	comName   := flag.String("com", "", "COM file name on the mounted drive (e.g. LADCONF)")
	rawPath   := flag.String("path", "", "load this file from host filesystem at 0x0100 (no drive)")
	tail      := flag.String("tail", "", "command tail to place at 0x0080 (e.g. \"2\" for \"LADCONF 2\")")
	maxSteps  := flag.Int("n", 0, "trace the first N instructions (0 = run to halt without per-step trace)")
	tailRing  := flag.Int("tail-ring", 0, "keep ring buffer of last N instructions; dump on halt")
	afterBDOS := flag.Int("after-bdos", 0, "start per-instruction trace only after N BDOS calls")
	traceBIOS := flag.Bool("trace-bios", false, "log BIOS jump-table port hits to stderr")
	sysTracks := flag.Int("sys", 3, "system tracks (when using -img)")
	flag.Parse()

	if *rawPath == "" && *comName == "" {
		fmt.Fprintln(os.Stderr,
			"usage: runtrace (-path FILE | -img DISK -com NAME | -drive DIR -com NAME) [options]")
		flag.PrintDefaults()
		os.Exit(1)
	}

	mem := memory.New()
	z80  := z80.New(mem)
	z80.Reset()

	b := bdos.New("2.2", z80, mem, func() { z80.Halted = true })
	b.Trace = true

	if *imgPath != "" {
		img, err := disk.Open(*imgPath, true, nil)
		if err != nil {
			log.Fatalf("open disk: %v", err)
		}
		defer img.Close()
		b.Mount(0, disk.NewDrive(img, *sysTracks))
	} else if *drivePath != "" {
		img, err := disk.OpenHostFS(*drivePath, false)
		if err != nil {
			log.Fatalf("open hostfs: %v", err)
		}
		b.Mount(0, disk.NewDrive(img, 0))
	}

	h := bios.Handlers{
		BDOS:     b.Dispatch,
		WarmBoot: func() { z80.Halted = true },
		CONOUT:   func(ch byte) { fmt.Printf("%c", ch) },
		CONST:    func() byte { return 0 },
		CONIN:    func() byte { z80.Halted = true; return 0 }, // stop on input request
	}
	bios.Init(mem, z80, h)
	if *traceBIOS {
		bios.InstallTrace(z80, os.Stderr)
	}

	// Load program
	var data []byte
	var err error
	if *rawPath != "" {
		data, err = os.ReadFile(*rawPath)
	} else {
		data, err = b.LoadCOM(*comName)
	}
	if err != nil {
		log.Fatalf("load: %v", err)
	}
	mem.Load(0x0100, data)

	// Command tail at 0x0080
	if *tail != "" {
		t := " " + *tail
		mem.Write(0x0080, byte(len(t)-1)) // length byte excludes leading space per CP/M
		for i, c := range []byte(t) {
			mem.Write(0x0081+uint16(i), c)
		}
	} else {
		mem.Write(0x0080, 0)
	}

	// Match CCP: push warm-boot vector so RET-to-exit lands at 0x0000.
	z80.SP = 0xF000 - 2
	mem.Write(z80.SP, 0x00)
	mem.Write(z80.SP+1, 0x00)
	z80.PC = 0x0100

	fmt.Fprintf(os.Stderr,
		"runtrace: loaded %d bytes; n=%d tail-ring=%d after-bdos=%d\n\n",
		len(data), *maxSteps, *tailRing, *afterBDOS)

	// Wrap BDOS dispatch to count calls for -after-bdos.
	bdosCount := 0
	origDispatch := h.BDOS
	h.BDOS = func() {
		bdosCount++
		origDispatch()
	}
	// Re-install with the wrapped dispatch.
	bios.Init(mem, z80, h)
	if *traceBIOS {
		bios.InstallTrace(z80, os.Stderr)
	}

	var rb *ring.Ring
	if *tailRing > 0 {
		rb = ring.New(*tailRing)
	}

	step := 0
	for !z80.Halted {
		pc := z80.PC
		op := mem.Read(pc)

		// Per-step trace gated on -n and -after-bdos
		shouldTrace := (*maxSteps > 0 && step < *maxSteps) ||
			(*afterBDOS > 0 && bdosCount >= *afterBDOS)
		if shouldTrace {
			fmt.Fprintln(os.Stderr, formatStep(pc, op, mem, z80))
		}
		if rb != nil {
			rb.Value = formatStep(pc, op, mem, z80)
			rb = rb.Next()
		}

		z80.Step()
		step++

		// Safety cap so a runaway run doesn't burn forever.
		if step > 100_000_000 {
			fmt.Fprintln(os.Stderr, "runtrace: 100M step safety cap reached, stopping")
			break
		}
	}

	fmt.Fprintf(os.Stderr, "\n--- halted at PC=%04X after %d steps, %d BDOS calls ---\n",
		z80.PC, step, bdosCount)

	if rb != nil {
		fmt.Fprintf(os.Stderr, "\n--- last %d instructions before halt ---\n", *tailRing)
		rb.Do(func(v any) {
			if v != nil {
				fmt.Fprintln(os.Stderr, v.(string))
			}
		})
	}
}

func formatStep(pc uint16, op byte, mem *memory.Memory, z80 *z80.CPU) string {
	// Peek at the next 2 bytes so JP/CALL/LD-nn targets are visible.
	b1 := mem.Read(pc + 1)
	b2 := mem.Read(pc + 2)
	mnem := opName(op, b1, b2)
	return fmt.Sprintf("  %04X: %02X %02X %02X  %-18s  AF=%04X BC=%04X DE=%04X HL=%04X SP=%04X",
		pc, op, b1, b2, mnem, z80.AF(), z80.BC(), z80.DE(), z80.HL(), z80.SP)
}

// opName gives a coarse mnemonic for the common opcodes that matter when
// reading a halt-trail (jumps, calls, returns, HLT, OUT/IN, EI/DI).
// It's deliberately partial — full disassembly is out of scope.
func opName(op, b1, b2 byte) string {
	switch op {
	case 0x00:
		return "NOP"
	case 0x76:
		return "HLT"
	case 0xC3:
		return fmt.Sprintf("JP %04X", uint16(b1)|uint16(b2)<<8)
	case 0xCD:
		return fmt.Sprintf("CALL %04X", uint16(b1)|uint16(b2)<<8)
	case 0xC9:
		return "RET"
	case 0xC8, 0xC0, 0xD8, 0xD0, 0xE8, 0xE0, 0xF8, 0xF0:
		return "RET cc"
	case 0xD3:
		return fmt.Sprintf("OUT (%02X),A", b1)
	case 0xDB:
		return fmt.Sprintf("IN A,(%02X)", b1)
	case 0xF3:
		return "DI"
	case 0xFB:
		return "EI"
	case 0xC7, 0xCF, 0xD7, 0xDF, 0xE7, 0xEF, 0xF7, 0xFF:
		return fmt.Sprintf("RST %02X", op&0x38)
	}
	// Conditional jumps 0xC2/CA/D2/DA/E2/EA/F2/FA: JP cc,nn
	if op&0xC7 == 0xC2 {
		return fmt.Sprintf("JP cc,%04X", uint16(b1)|uint16(b2)<<8)
	}
	// Conditional calls 0xC4/CC/D4/DC/E4/EC/F4/FC: CALL cc,nn
	if op&0xC7 == 0xC4 {
		return fmt.Sprintf("CALL cc,%04X", uint16(b1)|uint16(b2)<<8)
	}
	if op == 0x18 {
		return fmt.Sprintf("JR %+d", int8(b1))
	}
	if op&0xE7 == 0x20 {
		return fmt.Sprintf("JR cc,%+d", int8(b1))
	}
	if strings.HasPrefix(opcodeGroup(op), "LD ") {
		return opcodeGroup(op)
	}
	return ""
}

func opcodeGroup(op byte) string {
	// LD r,n (immediate) — 0x06,0x0E,0x16,0x1E,0x26,0x2E,0x3E
	switch op {
	case 0x06:
		return "LD B,n"
	case 0x0E:
		return "LD C,n"
	case 0x16:
		return "LD D,n"
	case 0x1E:
		return "LD E,n"
	case 0x26:
		return "LD H,n"
	case 0x2E:
		return "LD L,n"
	case 0x3E:
		return "LD A,n"
	case 0x01:
		return "LD BC,nn"
	case 0x11:
		return "LD DE,nn"
	case 0x21:
		return "LD HL,nn"
	case 0x31:
		return "LD SP,nn"
	}
	return ""
}
