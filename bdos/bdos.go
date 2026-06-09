// Package bdos implements the CP/M 3 Basic Disk Operating System.
// Programs invoke BDOS via CALL 5; the BIOS layer traps the resulting
// OUT (0), A instruction and calls Dispatch.
package bdos

import (
	"fmt"
	"os"

	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

// BDOS holds all state for the CP/M 3 operating system layer.
type BDOS struct {
	Version string // "2.2" or "3.0"
	cpu     *z80.CPU
	mem     *memory.Memory
	drives  [16]*disk.Drive // A–P; nil = not mounted

	drive int    // current drive (0=A)
	user  int    // current user area (0–15)
	dma   uint16 // DMA buffer address (default 0x0080)

	// openFiles maps FCB address → open file state
	openFiles map[uint16]*openFile

	// searchState tracks the last Search For First/Next call
	searchState *searchCtx

	// warmBoot is called when the system should restart the CCP
	warmBoot func()

	// Trace logs every BDOS call to stderr when true
	Trace bool
}

// Drive wraps a DiskImage with its filesystem and parameters.
type Drive = disk.Drive

// New creates a BDOS instance. warmBoot is invoked on system reset / CALL 0.
func New(version string, z80 *z80.CPU, mem *memory.Memory, warmBoot func()) *BDOS {
	if version == "" {
		version = "3.0"
	}
	b := &BDOS{
		Version:   version,
		cpu:       z80,
		mem:       mem,
		dma:       bios.AddrDMA,
		warmBoot:  warmBoot,
		openFiles: make(map[uint16]*openFile),
	}
	return b
}

// SetWarmBoot sets or replaces the warm-boot callback.
func (b *BDOS) SetWarmBoot(fn func()) { b.warmBoot = fn }

// Unmount removes the disk image from a drive slot.
func (b *BDOS) Unmount(driveIdx int) {
	if driveIdx < 0 || driveIdx >= 16 {
		return
	}
	if b.drives[driveIdx] != nil {
		b.drives[driveIdx].Close()
		b.drives[driveIdx] = nil
	}
}

// RemountDrive replaces the disk image in a drive slot.
func (b *BDOS) RemountDrive(driveIdx int, drv *disk.Drive) {
	b.Unmount(driveIdx)
	b.drives[driveIdx] = drv
}

// DriveInfo returns path and readOnly for a drive slot. Empty string if not mounted.
func (b *BDOS) DriveInfo(driveIdx int) (path string, readOnly bool, mounted bool) {
	if driveIdx < 0 || driveIdx >= 16 || b.drives[driveIdx] == nil {
		return "", false, false
	}
	d := b.drives[driveIdx]
	if hfs, ok := d.Image.(*disk.HostFSImage); ok {
		return hfs.Path(), d.ReadOnly, true
	}
	return d.Path, d.ReadOnly, true
}

// Mount attaches a drive (0=A … 15=P).
func (b *BDOS) Mount(driveIdx int, drv *disk.Drive) {
	if driveIdx >= 0 && driveIdx < 16 {
		b.drives[driveIdx] = drv
	}
}

// Dispatch is called by the BIOS OUT handler when a BDOS call is made.
// Register C contains the function number; DE is the primary parameter.
func (b *BDOS) Dispatch() {
	fn := int(b.cpu.C)

	if b.Trace {
		fmt.Fprintf(os.Stderr, "BDOS fn%-3d  DE=%04X BC=%04X A=%02X\n",
			fn, b.cpu.DE(), b.cpu.BC(), b.cpu.A)
	}

	b.cpu.A = 0

	// CP/M 2.2 defines functions 0–37 and 40 (Write Random with Zero Fill).
	// Functions 38, 39, and anything ≥ 41 are CP/M 3+ extensions; reject
	// them in 2.2 mode with the standard "not implemented" sentinel so
	// period 2.2 software doesn't hang on them.
	if b.Version == "2.2" && (fn == 38 || fn == 39 || fn >= 41) {
		fmt.Fprintf(os.Stderr, "BDOS: fn %d not available in CP/M 2.2 mode\n", fn)
		b.cpu.A = 0xFF
		b.cpu.L = 0xFF
		b.cpu.SetHL(0xFFFF)
		return
	}

	switch fn {
	// Console I/O
	case 0:
		b.fnSysReset()
	case 1:
		b.fnConsoleInput()
	case 2:
		b.fnConsoleOutput()
	case 3:
		b.fnAuxInput()
	case 4:
		b.fnAuxOutput()
	case 5:
		b.fnPrinterOutput()
	case 6:
		b.fnDirectConsoleIO()
	case 7:
		b.fnGetIOByte()
	case 8:
		b.fnSetIOByte()
	case 9:
		b.fnPrintString()
	case 10:
		b.fnReadConsoleBuffer()
	case 11:
		b.fnGetConsoleStatus()
	case 12:
		b.fnReturnVersion()

	// Disk management
	case 13:
		b.fnResetDisk()
	case 14:
		b.fnSelectDisk()
	case 24:
		b.fnReturnLoginVector()
	case 25:
		b.fnReturnCurrentDisk()
	case 26:
		b.fnSetDMAAddress()
	case 27:
		b.fnGetAllocationInfo()
	case 28:
		b.fnWriteProtectDisk()
	case 29:
		b.fnGetROVector()
	case 31:
		b.fnGetDiskParams()
	case 32:
		b.fnSetGetUserCode()

	// File operations
	case 15:
		b.fnOpenFile()
	case 16:
		b.fnCloseFile()
	case 17:
		b.fnSearchFirst()
	case 18:
		b.fnSearchNext()
	case 19:
		b.fnDeleteFile()
	case 20:
		b.fnReadSequential()
	case 21:
		b.fnWriteSequential()
	case 22:
		b.fnMakeFile()
	case 23:
		b.fnRenameFile()
	case 30:
		b.fnSetFileAttribs()
	case 33:
		b.fnReadRandom()
	case 34:
		b.fnWriteRandom()
	case 35:
		b.fnComputeFileSize()
	case 36:
		b.fnSetRandomRecord()
	case 37:
		b.fnResetDrive()
	case 40:
		b.fnWriteRandomZeroFill()

	// CP/M 3 extended (numbers per cpm3_programmers_guide.pdf Appendix E)
	case 44:
		b.fnSetMultiSectorCount()
	case 49:
		b.fnSCB()
	case 98:
		b.fnFreeBlocks()
	case 100:
		b.fnSetDirectoryLabel()
	case 101:
		b.fnReturnDirectoryLabelData()
	case 102:
		b.fnReadFileDateStamps()
	case 104:
		b.fnSetDateTime()
	case 105:
		b.fnGetDateTime()
	case 106:
		b.fnSetDefaultPassword()
	case 110:
		b.fnGetSetOutputDelimiter()
	case 152:
		b.fnParseFilename()

	default:
		// Unknown function — return 0xFF (error) and log
		fmt.Fprintf(os.Stderr, "BDOS: unimplemented function %d (C=%02X DE=%04X)\n",
			fn, b.cpu.C, b.cpu.DE())
		b.cpu.A = 0xFF
		b.cpu.L = 0xFF
	}

}

// setReturnByte sets A and L to val (common 8-bit return convention).
func (b *BDOS) setReturnByte(val byte) {
	b.cpu.A = val
	b.cpu.L = val
	b.cpu.H = 0
}

// setReturnWord sets HL to val.
func (b *BDOS) setReturnWord(val uint16) {
	b.cpu.SetHL(val)
	b.cpu.A = byte(val)
}

// de returns the DE register pair (primary BDOS parameter).
func (b *BDOS) de() uint16 { return b.cpu.DE() }

// currentDriveLetter returns 'A'+drive.
func (b *BDOS) currentDriveLetter() byte { return 'A' + byte(b.drive) }
