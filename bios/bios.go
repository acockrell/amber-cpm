// Package bios sets up the CP/M 3 system page, BIOS jump table, and CPU I/O
// port dispatch.
//
// Memory layout installed at boot:
//
//	0x0000: OUT (PortWarmBoot), A ; RET  — warm boot trap
//	0x0005: OUT (PortBDOS), A     ; RET  — BDOS entry trap
//	0xE000: BIOS jump table (17 entries × 3 bytes each)
//
// Each BIOS entry is: OUT (port), A ; RET
// The CPU's Out handler dispatches to the registered Go handler.
package bios

import (
	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// I/O port assignments
const (
	PortBDOS    = 0x00
	PortWarmBoot = 0x01

	// BIOS ports — one per BIOS entry point
	PortBOOT    = 0x02
	PortWBOOT   = 0x03
	PortCONST   = 0x04
	PortCONIN   = 0x05
	PortCONOUT  = 0x06
	PortLIST    = 0x07
	PortAUXOUT  = 0x08
	PortAUXIN   = 0x09
	PortHOME    = 0x0A
	PortSELDSK  = 0x0B
	PortSETTRK  = 0x0C
	PortSETSEC  = 0x0D
	PortSETDMA  = 0x0E
	PortREAD    = 0x0F
	PortWRITE   = 0x10
	PortLISTST  = 0x11
	PortSECTRAN = 0x12
	PortSELMEM  = 0x13
	PortSETBNK  = 0x14
	PortMOVE    = 0x15
)

// Memory addresses
const (
	AddrWarmBoot = uint16(0x0000)
	AddrBDOS     = uint16(0x0005)
	AddrIOByte   = uint16(0x0003)
	AddrDrivUser = uint16(0x0004)
	AddrDMA      = uint16(0x0080)
	AddrBIOSBase = uint16(0xE000) // BIOS jump table (17 entries × 3 bytes = 51 bytes)
	AddrDPB      = uint16(0xE040) // Disk Parameter Block written by BDOS fn31
)

// Handlers holds all BIOS callback functions provided by the caller.
// Nil handlers fall back to safe no-ops.
type Handlers struct {
	BDOS     func()
	WarmBoot func()

	// Console
	CONST  func() byte    // return 0xFF if char ready, 0 otherwise
	CONIN  func() byte    // return next console character
	CONOUT func(ch byte)  // output character

	// Disk
	HOME    func()
	SELDSK  func(drive, flags int) uint16 // return DPH address or 0 on error
	SETTRK  func(track int)
	SETSEC  func(sector int)
	SETDMA  func(addr uint16)
	READ    func() byte        // 0=ok, 1=error, 0xFF=media change
	WRITE   func(typ int) byte // typ: 0=normal, 1=directory, 2=unalloc
	SECTRAN func(logSec, tableAddr int) int

	// CP/M 3 bank switching
	SELMEM func(bank int)
	SETBNK func(bank int)
	MOVE   func(dst, src uint16, count int)
}

// Init installs system page traps, BIOS jump table, and CPU I/O handlers.
func Init(mem *memory.Memory, z80 *z80.CPU, h Handlers) {
	installTraps(mem)
	installBIOSTable(mem)
	installIOHandlers(z80, h)
}

// installTraps writes the CALL-5 BDOS trap and CALL-0 warm-boot trap.
func installTraps(mem *memory.Memory) {
	// 0x0000: JP BIOSBase+3 (WBOOT entry)
	// CP/M 2.2 programs find the BIOS by reading the JP target at 0x0001-0x0002,
	// then subtracting 3. An OUT trap here gives a junk BIOS address.
	// The WBOOT entry in the BIOS table issues OUT (PortWBOOT) which triggers
	// the warm-boot handler, so the warm-boot behaviour is preserved.
	wboot := AddrBIOSBase + 3
	mem.Write(0x0000, 0xC3)           // JP nn
	mem.Write(0x0001, byte(wboot))    // lo
	mem.Write(0x0002, byte(wboot>>8)) // hi

	// 0x0005: OUT (PortBDOS), A ; RET
	mem.Write(0x0005, 0xD3)
	mem.Write(0x0006, PortBDOS)
	mem.Write(0x0007, 0xC9)
}

// installBIOSTable writes the 17-entry BIOS jump table starting at AddrBIOSBase.
// Each entry is 3 bytes: opcode, port, RET.
//
// Entries that return a value in A use IN A,(port) (0xDB) so the In handler
// result lands in A. Fire-and-forget entries use OUT (port), A (0xD3).
func installBIOSTable(mem *memory.Memory) {
	type entry struct {
		port  byte
		useIN bool // true = IN A,(port); false = OUT (port), A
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
	addr := AddrBIOSBase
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

// BIOSEntry returns the address of a BIOS entry point by index (0=BOOT, 1=WBOOT, …).
func BIOSEntry(idx int) uint16 {
	return AddrBIOSBase + uint16(idx)*3
}

// installIOHandlers wires the CPU's Out/In functions to the handler set.
func installIOHandlers(z80 *z80.CPU, h Handlers) {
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
			if h.SELMEM != nil {
				h.SELMEM(int(z80.BC()))
			}
		case PortSETBNK:
			if h.SETBNK != nil {
				h.SETBNK(int(z80.A))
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

// SetDriveUser writes the current drive/user byte at 0x0004.
func SetDriveUser(mem *memory.Memory, drive, user int) {
	mem.Write(AddrDrivUser, byte(drive|(user<<4)))
}

// SetDateTime writes the current date/time into the system page at 0x0058.
// CP/M 3 programs on the Osborne Executive read the clock from this location
// (set by the BIOS from the hardware real-time clock during boot).
// Format: [days_lo, days_hi, hour_bcd, min_bcd, sec_bcd]
func SetDateTime(mem *memory.Memory, days uint16, hour, min, sec byte) {
	mem.Write(0x0058, byte(days))
	mem.Write(0x0059, byte(days>>8))
	mem.Write(0x005A, hour)
	mem.Write(0x005B, min)
	// Note: 0x005C is FCB1 drive byte — stop at 0x005B (4 bytes)
}
