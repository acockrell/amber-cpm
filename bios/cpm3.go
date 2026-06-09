package bios

import (
	z80pkg "github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// CPM3 is the CP/M 3 BIOS personality: 17-entry jump table at
// AddrBIOSBase (CP/M 3 entries 17+ are not yet exposed; SELMEM/SETBNK
// are still served via direct port handlers below).
type CPM3 struct{ Base uint16 }

// NewCPM3 returns the default CP/M 3 personality with the package's
// canonical BIOS base address (AddrBIOSBase = 0xE000).
func NewCPM3() *CPM3 { return &CPM3{Base: AddrBIOSBase} }

// NewCPM3At returns a CP/M 3 personality whose jump table is installed
// at the given base. Zero falls back to AddrBIOSBase.
func NewCPM3At(base uint16) *CPM3 {
	if base == 0 {
		base = AddrBIOSBase
	}
	return &CPM3{Base: base}
}

func (*CPM3) Name() string      { return "CP/M 3" }
func (p *CPM3) EntryAddr() uint16 { return p.Base }

// InstallJumpTable writes the 17-entry BIOS jump table starting at EntryAddr.
// Each entry is 3 bytes: opcode, port, RET.
//
// Entries that return a value in A use IN A,(port) (0xDB) so the In handler
// result lands in A. Fire-and-forget entries use OUT (port), A (0xD3).
func (p *CPM3) InstallJumpTable(mem *memory.Memory) {
	type entry struct {
		port  byte
		useIN bool
	}
	entries := []entry{
		{PortBOOT, false},    // 0  BOOT
		{PortWBOOT, false},   // 1  WBOOT
		{PortCONST, true},    // 2  CONST  — returns 0/0xFF in A
		{PortCONIN, true},    // 3  CONIN  — blocks, returns char in A
		{PortCONOUT, false},  // 4  CONOUT
		{PortLIST, false},    // 5  LIST
		{PortAUXOUT, false},  // 6  PUNCH/AUXOUT
		{PortAUXIN, true},    // 7  READER/AUXIN — returns 0x1A (EOF) in A
		{PortHOME, false},    // 8  HOME
		{PortSELDSK, false},  // 9  SELDSK  — result in HL via Out handler
		{PortSETTRK, false},  // 10 SETTRK
		{PortSETSEC, false},  // 11 SETSEC
		{PortSETDMA, false},  // 12 SETDMA
		{PortREAD, false},    // 13 READ    — result in A via Out handler
		{PortWRITE, false},   // 14 WRITE   — result in A via Out handler
		{PortLISTST, true},   // 15 LISTST  — returns 0xFF (ready) in A
		{PortSECTRAN, false}, // 16 SECTRAN — result in HL via Out handler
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

// Dispatch wires the CPU's Out/In functions to the handler set.
func (*CPM3) Dispatch(z80 *z80pkg.CPU, h Handlers) {
	z80.Out = func(port uint16, val byte) {
		p := byte(port)
		switch p {
		case PortBDOS:
			if h.BDOS != nil {
				h.BDOS()
			}
		case PortWarmBoot, PortWBOOT:
			if h.WarmBoot != nil {
				h.WarmBoot()
			}
		case PortBOOT:
			// Cold boot — treat as warm boot in emulator context
			if h.WarmBoot != nil {
				h.WarmBoot()
			}
		case PortCONOUT:
			if h.CONOUT != nil {
				// CP/M BIOS CONOUT takes the character in register C
				// (not E like BDOS fn2). MBASIC and other programs that
				// call BIOS CONOUT directly use C.
				h.CONOUT(z80.C)
			}
		case PortLIST, PortAUXOUT:
			// Printer / auxiliary output — discard
		case PortHOME:
			if h.HOME != nil {
				h.HOME()
			}
		case PortSELDSK:
			if h.SELDSK != nil {
				flags := int(z80.E)
				result := h.SELDSK(int(z80.C), flags)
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
				z80.A = 1
				z80.L = 1
			}
		case PortWRITE:
			if h.WRITE != nil {
				z80.A = h.WRITE(int(z80.E))
				z80.L = z80.A
			} else {
				z80.A = 1
				z80.L = 1
			}
		case PortSECTRAN:
			if h.SECTRAN != nil {
				result := h.SECTRAN(int(z80.BC()), int(z80.DE()))
				z80.SetHL(uint16(result))
			} else {
				z80.SetHL(z80.BC()) // no translation
			}
		case PortSELMEM:
			// CP/M 3 BIOS SELMEM: A = bank number, returns previous
			// bank in A. The OUT instruction in the jump-table stub
			// is `OUT (port), A`, so val == A.
			if h.SELMEM != nil {
				h.SELMEM(int(val))
			}
		case PortSETBNK:
			// CP/M 3 BIOS SETBNK: A = bank number.
			if h.SETBNK != nil {
				h.SETBNK(int(val))
			}
		case PortMOVE:
			if h.MOVE != nil {
				h.MOVE(z80.DE(), z80.HL(), int(z80.BC()))
			}
		}
	}

	z80.In = func(port uint16) byte {
		p := byte(port)
		switch p {
		case PortCONST:
			if h.CONST != nil {
				return h.CONST()
			}
		case PortCONIN:
			if h.CONIN != nil {
				return h.CONIN()
			}
		case PortAUXIN:
			return 0x1A // EOF
		case PortLISTST:
			return 0xFF // list device ready
		}
		return 0xFF
	}
}
