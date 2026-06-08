package bios

import (
	z80pkg "github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// CPM22 is the CP/M 2.2 BIOS personality.
//
// CP/M 2.2 defines a 17-entry jump table at the BIOS base address:
// BOOT, WBOOT, CONST, CONIN, CONOUT, LIST, PUNCH, READER, HOME, SELDSK,
// SETTRK, SETSEC, SETDMA, READ, WRITE, LISTST, SECTRAN. No banking, no
// MOVE, no TIME.
//
// Console and disk groups are routed through the supplied Handlers, so
// the InputRouter, stdout writer, and DiskIO state machine are shared
// with the CP/M 3 personality. The BDOS trap remains wired to the
// integrated Go BDOS until Phase 3.6 disables it for real-disk boot.
type CPM22 struct{ Base uint16 }

// NewCPM22 returns the CP/M 2.2 personality with the package's canonical
// BIOS base address (AddrBIOSBase = 0xE000).
func NewCPM22() *CPM22 { return &CPM22{Base: AddrBIOSBase} }

// NewCPM22At returns a CP/M 2.2 personality whose jump table is
// installed at the given base. Zero falls back to AddrBIOSBase.
func NewCPM22At(base uint16) *CPM22 {
	if base == 0 {
		base = AddrBIOSBase
	}
	return &CPM22{Base: base}
}

func (*CPM22) Name() string       { return "CP/M 2.2" }
func (p *CPM22) EntryAddr() uint16 { return p.Base }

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

// Dispatch installs Out/In handlers. Console and disk groups are
// shared with CP/M 3 by routing through the Handlers callbacks. The
// CP/M 3-only ports (SELMEM, SETBNK, MOVE) are absent from the 2.2
// dispatch — period 2.2 BIOSes never issue them.
func (*CPM22) Dispatch(z80 *z80pkg.CPU, h Handlers) {
	z80.Out = func(port uint16, val byte) {
		switch byte(port) {
		case PortBDOS:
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
			if h.HOME != nil {
				h.HOME()
			}
		case PortSELDSK:
			if h.SELDSK != nil {
				result := h.SELDSK(int(z80.C), int(z80.E))
				z80.SetHL(result)
			} else {
				z80.SetHL(0)
			}
		case PortSETTRK:
			if h.SETTRK != nil {
				h.SETTRK(int(z80.BC()))
			}
		case PortSETSEC:
			if h.SETSEC != nil {
				h.SETSEC(int(z80.BC()))
			}
		case PortSETDMA:
			if h.SETDMA != nil {
				h.SETDMA(z80.BC())
			}
		case PortREAD:
			if h.READ != nil {
				z80.A = h.READ()
				z80.L = z80.A
			} else {
				z80.A, z80.L = 1, 1
			}
		case PortWRITE:
			if h.WRITE != nil {
				z80.A = h.WRITE(int(z80.E))
				z80.L = z80.A
			} else {
				z80.A, z80.L = 1, 1
			}
		case PortSECTRAN:
			if h.SECTRAN != nil {
				result := h.SECTRAN(int(z80.BC()), int(z80.DE()))
				z80.SetHL(uint16(result))
			} else {
				z80.SetHL(z80.BC()) // no translation
			}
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
