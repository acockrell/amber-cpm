// Package bios sets up the CP/M 3 system page and wires the CPU I/O ports
// to the BDOS and warm-boot handlers.
//
// System page layout installed at boot:
//
//	0x0000: OUT (1), A ; RET  — warm boot trap (port 1)
//	0x0005: OUT (0), A ; RET  — BDOS entry trap (port 0)
//	0x0050: IOBYTE, current drive/user (populated by BDOS)
//	0x0080: default DMA buffer
package bios

import (
	"github.com/acockrell/amber/cpu"
	"github.com/acockrell/amber/memory"
)

const (
	PortBDOS     = 0x00 // OUT to this port = BDOS call (C=fn, DE=param)
	PortWarmBoot = 0x01 // OUT to this port = warm boot / restart CCP

	AddrWarmBoot = 0x0000
	AddrBDOS     = 0x0005
	AddrIOByte   = 0x0003
	AddrDrivUser = 0x0004
	AddrDMA      = 0x0080
)

// Init writes the system page traps into memory and installs I/O handlers on the CPU.
// onBDOS is called synchronously when a program executes CALL 5.
// onWarmBoot is called when a program executes CALL 0 or JP 0.
func Init(mem *memory.Memory, z80 *cpu.CPU, onBDOS func(), onWarmBoot func()) {
	// 0x0000: OUT (1), A ; RET
	mem.Write(0x0000, 0xD3) // OUT (n), A
	mem.Write(0x0001, PortWarmBoot)
	mem.Write(0x0002, 0xC9) // RET

	// 0x0005: OUT (0), A ; RET
	mem.Write(0x0005, 0xD3) // OUT (n), A
	mem.Write(0x0006, PortBDOS)
	mem.Write(0x0007, 0xC9) // RET

	z80.Out = func(port uint16, val byte) {
		switch byte(port) {
		case PortBDOS:
			onBDOS()
		case PortWarmBoot:
			onWarmBoot()
		}
	}

	z80.In = func(port uint16) byte {
		return 0xFF
	}
}

// SetDriveUser writes the current drive/user byte at 0x0004.
func SetDriveUser(mem *memory.Memory, drive, user int) {
	mem.Write(AddrDrivUser, byte(drive|(user<<4)))
}
