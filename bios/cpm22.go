package bios

import (
	"fmt"
	"os"

	z80pkg "github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// CPM22 is the CP/M 2.2 BIOS personality skeleton.
//
// CP/M 2.2 defines a 17-entry jump table at the BIOS base address.
// The entries match the first 17 of CP/M 3 (BOOT, WBOOT, CONST, CONIN,
// CONOUT, LIST, PUNCH, READER, HOME, SELDSK, SETTRK, SETSEC, SETDMA,
// READ, WRITE, LISTST, SECTRAN). No banking, no MOVE, no TIME.
//
// All handlers in this skeleton are stubs that print "unimplemented"
// to stderr and return safe defaults. Phase 3.4–3.5 replace them with
// real implementations routed through the InputRouter and disk.FS.
type CPM22 struct{}

// NewCPM22 returns the CP/M 2.2 personality skeleton. Not yet selectable
// from config — added so Phase 3.4/3.5 have a place to fill in.
func NewCPM22() *CPM22 { return &CPM22{} }

func (*CPM22) Name() string      { return "CP/M 2.2" }
func (*CPM22) EntryAddr() uint16 { return AddrBIOSBase }

// InstallJumpTable writes the 17-entry CP/M 2.2 jump table.
// Layout is identical to the first 17 entries of CP/M 3 (see cpm3.go).
func (p *CPM22) InstallJumpTable(mem *memory.Memory) {
	type entry struct {
		port  byte
		useIN bool
	}
	entries := []entry{
		{PortBOOT, false},    // 0  BOOT     (cold start)
		{PortWBOOT, false},   // 1  WBOOT    (warm boot)
		{PortCONST, true},    // 2  CONST    — returns 0/0xFF in A
		{PortCONIN, true},    // 3  CONIN    — blocks, returns char in A
		{PortCONOUT, false},  // 4  CONOUT
		{PortLIST, false},    // 5  LIST
		{PortAUXOUT, false},  // 6  PUNCH
		{PortAUXIN, true},    // 7  READER   — returns 0x1A (EOF) in A
		{PortHOME, false},    // 8  HOME
		{PortSELDSK, false},  // 9  SELDSK   — result in HL via Out handler
		{PortSETTRK, false},  // 10 SETTRK
		{PortSETSEC, false},  // 11 SETSEC
		{PortSETDMA, false},  // 12 SETDMA
		{PortREAD, false},    // 13 READ     — result in A via Out handler
		{PortWRITE, false},   // 14 WRITE    — result in A via Out handler
		{PortLISTST, true},   // 15 LISTST   — returns 0xFF (ready) in A
		{PortSECTRAN, false}, // 16 SECTRAN  — result in HL via Out handler
	}
	addr := p.EntryAddr()
	for _, e := range entries {
		if e.useIN {
			mem.Write(addr, 0xDB) // IN A,(n)
		} else {
			mem.Write(addr, 0xD3) // OUT (n), A
		}
		mem.Write(addr+1, e.port)
		mem.Write(addr+2, 0xC9) // RET
		addr += 3
	}
}

// Dispatch installs Out/In handlers. Console group (CONST, CONIN,
// CONOUT) is routed through the supplied Handlers — same wiring as the
// CP/M 3 personality so the InputRouter and stdout writer don't care
// which BIOS personality is active. LIST/PUNCH are no-ops; READER
// returns EOF; LISTST returns ready. Disk group is still stubbed —
// Phase 3.5 wires those.
func (*CPM22) Dispatch(z80 *z80pkg.CPU, h Handlers) {
	unimpl := func(name string) {
		fmt.Fprintf(os.Stderr, "bios/cpm22: %s unimplemented\n", name)
	}

	z80.Out = func(port uint16, val byte) {
		switch byte(port) {
		case PortBDOS:
			// BDOS trap stays wired even in 2.2 mode — the integrated
			// Go BDOS still services syscalls until Phase 3.6 disables
			// it in favour of the disk's resident BDOS.
			if h.BDOS != nil {
				h.BDOS()
			}
		case PortWarmBoot, PortWBOOT, PortBOOT:
			if h.WarmBoot != nil {
				h.WarmBoot()
			}
		case PortCONOUT:
			if h.CONOUT != nil {
				// CP/M BIOS CONOUT takes the character in C, not E.
				h.CONOUT(z80.C)
			}
		case PortLIST, PortAUXOUT:
			// Printer / punch — discard.
		case PortHOME:
			unimpl("HOME")
		case PortSELDSK:
			unimpl("SELDSK")
			z80.SetHL(0)
		case PortSETTRK:
			unimpl("SETTRK")
		case PortSETSEC:
			unimpl("SETSEC")
		case PortSETDMA:
			unimpl("SETDMA")
		case PortREAD:
			unimpl("READ")
			z80.A, z80.L = 1, 1
		case PortWRITE:
			unimpl("WRITE")
			z80.A, z80.L = 1, 1
		case PortSECTRAN:
			unimpl("SECTRAN")
			z80.SetHL(z80.BC()) // pass through
		}
	}

	z80.In = func(port uint16) byte {
		switch byte(port) {
		case PortCONST:
			if h.CONST != nil {
				return h.CONST()
			}
			return 0
		case PortCONIN:
			if h.CONIN != nil {
				return h.CONIN()
			}
			return 0x1A
		case PortAUXIN:
			return 0x1A // reader: EOF
		case PortLISTST:
			return 0xFF // list device ready
		}
		return 0xFF
	}
}
