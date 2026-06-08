// Package bios sets up the CP/M system page, BIOS jump table, and CPU I/O
// port dispatch.
//
// Memory layout installed at boot:
//
//	0x0000: OUT (PortWarmBoot), A ; RET  — warm boot trap
//	0x0005: OUT (PortBDOS), A     ; RET  — BDOS entry trap
//	0xE000: BIOS jump table (entries × 3 bytes each)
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
	z80pkg "github.com/acockrell/amber-z80"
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

	// 0x0005: OUT (PortBDOS), A ; RET
	mem.Write(0x0005, 0xD3)
	mem.Write(0x0006, PortBDOS)
	mem.Write(0x0007, 0xC9)
}

// InstallBDOSJump replaces the CALL-5 OUT trap at 0x0005 with a JP to
// the disk-resident BDOS entry. Used by the real-disk boot path: once
// CCP+BDOS is loaded from disk, CP/M syscalls go to the on-disk BDOS,
// not the integrated Go BDOS. BIOS calls continue to trap via the
// jump table installed by InitWith.
func InstallBDOSJump(mem *memory.Memory, bdosEntry uint16) {
	mem.Write(0x0005, 0xC3) // JP nn
	mem.Write(0x0006, byte(bdosEntry))
	mem.Write(0x0007, byte(bdosEntry>>8))
}

// BIOSEntry returns the address of a BIOS entry point by index (0=BOOT, 1=WBOOT, …).
func BIOSEntry(idx int) uint16 {
	return AddrBIOSBase + uint16(idx)*3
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
