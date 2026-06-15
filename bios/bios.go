// Package bios sets up the CP/M system page, BIOS jump table, and CPU I/O
// port dispatch.
//
// Memory layout installed at boot:
//
//	0x0000: JP biosBase+3                — warm boot (WBOOT entry)
//	0x0005: JP AddrBDOSEntry             — BDOS entry vector
//	0xD306: OUT (PortBDOS), A ; RET      — relocated BDOS trap (AddrBDOSEntry)
//	0xE100: BIOS jump table (entries × 3 bytes each)
//
// The CALL-5 vector is a real JP, not the trap itself: CP/M programs
// read the word at 0x0006 to find the top of the TPA (= base of the
// BDOS) and some (DDT, WordStar overlays) jump through it directly,
// so it must hold a plausible BDOS address rather than trap operands.
//
// Each BIOS entry is: OUT (port), A ; RET (or IN A,(port) for entries
// that return a value in A). The CPU's Out/In handler dispatches to the
// registered Go handler.
//
// The jump table layout and the per-port dispatch live on a Personality
// (see cpm3.go, cpm22.go). A future CP/M 2.2 personality will share the
// trap installation here but supply its own 17-entry table and dispatcher.
package bios

import (
	"github.com/acockrell/amber-cpm/memory"
	z80pkg "github.com/acockrell/amber-z80"
)

// I/O port assignments for amber's HLE trap stubs.
//
// These live at 0x80+ because the LOW ports belong to the real machine:
// the Osborne 1 selects memory banks with value-agnostic OUT references
// to ports 0x00-0x03 (docs/osborne1-hardware.md). When the traps lived
// at 0x00-0x15, any native program touching the dim plane or banks fired
// amber's BDOS/warm-boot handlers instead. The trap ports are an amber
// implementation detail (only the generated stubs reference them), so
// they are free to live anywhere real hardware doesn't.
const (
	PortBDOS     = 0x80
	PortWarmBoot = 0x81

	// BIOS ports — one per BIOS entry point
	PortBOOT    = 0x82
	PortWBOOT   = 0x83
	PortCONST   = 0x84
	PortCONIN   = 0x85
	PortCONOUT  = 0x86
	PortLIST    = 0x87
	PortAUXOUT  = 0x88
	PortAUXIN   = 0x89
	PortHOME    = 0x8A
	PortSELDSK  = 0x8B
	PortSETTRK  = 0x8C
	PortSETSEC  = 0x8D
	PortSETDMA  = 0x8E
	PortREAD    = 0x8F
	PortWRITE   = 0x90
	PortLISTST  = 0x91
	PortSECTRAN = 0x92
	PortSELMEM  = 0x93
	PortSETBNK  = 0x94
	PortMOVE    = 0x95
)

// Memory addresses
const (
	AddrWarmBoot = uint16(0x0000)
	AddrBDOS     = uint16(0x0005)
	AddrIOByte   = uint16(0x0003)
	AddrDrivUser = uint16(0x0004)
	AddrDMA      = uint16(0x0080)
	// AddrBDOSEntry is where the CALL-5 JP at 0x0005 lands. Programs read
	// the word at 0x0006 to size the TPA, so it must be the genuine
	// Osborne CP/M 2.2 v1.4 BDOS entry: CCP at 0xCB00, BDOS base 0xD300,
	// entry 0xD306; BIOS at 0xE100 (Tech Manual p.7/p.64 — see
	// docs/osborne1-hardware.md). Software that hardcodes 1.4 addresses
	// finds exactly what a real machine provides.
	AddrBDOSEntry = uint16(0xD306)
	// AddrBIOSBase is the jump table: real `JP <stub>` entries. Programs
	// read the operands as pointers into the BIOS (the os1dias KB.COM
	// diagnostic computes internal addresses from them) and hook/restore
	// entries, so the table must look like a real BIOS — trap opcodes
	// here send such programs off the rails, exactly like the old
	// 0x0005 trap did. Entries 0-16 are standard CP/M; 17-42 are the
	// Osborne extension slots, pointed at a shared RET so a caller
	// returns gracefully instead of NOP-sliding through zeros.
	AddrBIOSBase = uint16(0xE100) // 43 entries × 3 bytes = 0xE100-0xE180
	// AddrBIOSStubs holds the OUT/IN trap stubs the JP entries target
	// (17 × 3 bytes), followed by the shared extension RET.
	AddrBIOSStubs = uint16(0xE181)
	AddrDPB       = uint16(0xE1C0) // Disk Parameter Block written by BDOS fn31 (15 bytes)
	// AddrALV is where BDOS fn 27 stages the current drive's allocation
	// vector (one bit per block, DSM/8+1 bytes — ≤ 24 bytes for period
	// floppies). STAT reads it to compute free space.
	AddrALV = uint16(0xE1D0)

	// AddrDPHBase is the base of the fake DPH table Amber places in high
	// memory so that programs like WordStar can recover the drive index
	// from a DPH pointer via (ptr - AddrDPHBase) / DPHEntrySize.
	// See docs/accuracy-audit.md for derivation.
	AddrDPHBase  = uint16(0xFF21)
	DPHEntrySize = uint16(16) // CP/M 2.2 DPH is 16 bytes
)

// Handlers holds all BIOS callback functions provided by the caller.
// Nil handlers fall back to safe no-ops.
type Handlers struct {
	BDOS     func()
	WarmBoot func()

	// Console
	CONST  func() byte   // return 0xFF if char ready, 0 otherwise
	CONIN  func() byte   // return next console character
	CONOUT func(ch byte) // output character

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

// Personality is a CP/M BIOS variant. Concrete implementations
// (CP/M 3, CP/M 2.2) provide their own jump table layout and per-port
// dispatch on top of the shared system-page traps installed by Init.
type Personality interface {
	Name() string
	EntryAddr() uint16
	InstallJumpTable(mem *memory.Memory)
	Dispatch(z80 *z80pkg.CPU, h Handlers)
}

// Init installs system page traps, the personality's BIOS jump table,
// and CPU I/O handlers. Equivalent to InitWith(NewCPM3(), …) — preserved
// for callers that don't yet select a personality.
func Init(mem *memory.Memory, z80 *z80pkg.CPU, h Handlers) {
	InitWith(NewCPM3(), mem, z80, h)
}

// InitWith is Init parameterised by personality.
func InitWith(p Personality, mem *memory.Memory, z80 *z80pkg.CPU, h Handlers) {
	installTraps(mem, p.EntryAddr())
	p.InstallJumpTable(mem)
	p.Dispatch(z80, h)
}

// installTraps writes the CALL-5 BDOS trap and CALL-0 warm-boot trap.
// biosBase is the address of the BIOS jump table; the warm-boot JP at
// 0x0000 lands at biosBase+3 (the WBOOT entry).
func installTraps(mem *memory.Memory, biosBase uint16) {
	// 0x0000: JP biosBase+3 (WBOOT entry)
	// CP/M 2.2 programs find the BIOS by reading the JP target at 0x0001-0x0002,
	// then subtracting 3. An OUT trap here gives a junk BIOS address.
	// The WBOOT entry in the BIOS table issues OUT (PortWBOOT) which triggers
	// the warm-boot handler, so the warm-boot behaviour is preserved.
	wboot := biosBase + 3
	mem.Write(0x0000, 0xC3)           // JP nn
	mem.Write(0x0001, byte(wboot))    // lo
	mem.Write(0x0002, byte(wboot>>8)) // hi

	// 0x0005: JP AddrBDOSEntry. Real CP/M puts a JP to the BDOS entry
	// here; programs read the word at 0x0006 to find the top of the TPA
	// or call through it directly, so the operand must be a plausible
	// BDOS address. The OUT trap lives at AddrBDOSEntry — same dispatch,
	// one hop later. The trap's RET pops the CALL-5 caller's return
	// address, so the extra hop is invisible to programs.
	mem.Write(AddrBDOS, 0xC3)
	mem.Write(AddrBDOS+1, byte(AddrBDOSEntry&0xFF))
	mem.Write(AddrBDOS+2, byte(AddrBDOSEntry>>8))

	mem.Write(AddrBDOSEntry, 0xD3) // OUT (PortBDOS), A
	mem.Write(AddrBDOSEntry+1, PortBDOS)
	mem.Write(AddrBDOSEntry+2, 0xC9) // RET

	// IOBYTE (0x0003) is deliberately untouched: cold start leaves it
	// 0x00 (memory starts zeroed) and a real warm boot preserves whatever
	// fn 8 or direct pokes set it to.
}

// ReinstallTables rewrites the system-page traps and the personality's
// BIOS jump table without re-wiring CPU I/O dispatch. Use after clearing
// the TPA before a program launch: the dispatch closures installed by a
// prior Init (and any IOTap/trace wrappers around them) stay intact —
// only the in-memory stubs the clear wiped are restored.
func ReinstallTables(p Personality, mem *memory.Memory) {
	installTraps(mem, p.EntryAddr())
	p.InstallJumpTable(mem)
}

// BIOSEntry returns the address of a BIOS entry point by index (0=BOOT, 1=WBOOT, …).
func BIOSEntry(idx int) uint16 {
	return AddrBIOSBase + uint16(idx)*3
}

// trapEntry describes one BIOS function's trap stub.
type trapEntry struct {
	port  byte
	useIN bool
}

// installTrapTable writes a real-looking BIOS: a jump table of
// `JP <stub>` entries at base, the OUT/IN trap stubs at AddrBIOSStubs,
// and 26 Osborne extension entries (17-42) targeting a shared RET.
func installTrapTable(mem *memory.Memory, base uint16, entries []trapEntry) {
	stub := AddrBIOSStubs
	addr := base
	for _, e := range entries {
		mem.Write(addr, 0xC3) // JP stub
		mem.Write(addr+1, byte(stub&0xFF))
		mem.Write(addr+2, byte(stub>>8))
		addr += 3

		if e.useIN {
			mem.Write(stub, 0xDB) // IN A,(n)
		} else {
			mem.Write(stub, 0xD3) // OUT (n), A
		}
		mem.Write(stub+1, e.port)
		mem.Write(stub+2, 0xC9) // RET
		stub += 3
	}
	// Shared no-op for the Osborne extension entries.
	ret := stub
	mem.Write(ret, 0xC9)
	for i := len(entries); i < 43; i++ {
		a := base + uint16(i)*3
		mem.Write(a, 0xC3)
		mem.Write(a+1, byte(ret&0xFF))
		mem.Write(a+2, byte(ret>>8))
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
