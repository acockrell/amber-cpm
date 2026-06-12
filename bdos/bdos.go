// Package bdos implements the CP/M 3 Basic Disk Operating System.
// Programs invoke BDOS via CALL 5; the BIOS layer traps the resulting
// OUT (0), A instruction and calls Dispatch.
package bdos

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"

	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

// BDOS holds all state for the CP/M operating system layer.
type BDOS struct {
	Version     string // "2.2" or "3.0"; informational — dispatch reads personality.Version
	personality *Personality
	cpu         *z80.CPU
	mem         *memory.Memory
	drives      [16]*disk.Drive // A–P; nil = not mounted

	drive int    // current drive (0=A)
	user  int    // current user area (0–15)
	dma   uint16 // DMA buffer address (default 0x0080)

	// openFiles maps FCB address → open file state
	openFiles map[uint16]*openFile

	// searchState tracks the last Search For First/Next call
	searchState *searchCtx

	// warmBoot is called when the system should restart the CCP
	warmBoot func()

	// roVector is the per-drive "temporary read-only" bitmap (bit n = drive n).
	// fn 28 (Write Protect Disk) sets a bit; fn 13 (Reset Disk System) and
	// cold/warm boot clear them all. Independent of disk.Drive.ReadOnly,
	// which reflects the mount-time R/O flag and is NOT cleared by Reset.
	roVector uint16

	// CP/M 3 program-visible state stored across BDOS calls.
	errorMode         byte   // fn 45 — 0xFE return-and-display, 0xFF return-only, else display+abort
	programReturnCode uint16 // fn 108
	consoleMode       uint16 // fn 109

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
	var p *Personality
	if version == "2.2" {
		p = NewCPM22()
	} else {
		p = NewCPM3()
	}
	b := &BDOS{
		Version:     version,
		personality: p,
		cpu:         z80,
		mem:         mem,
		dma:         bios.AddrDMA,
		warmBoot:    warmBoot,
		openFiles:   make(map[uint16]*openFile),
	}
	return b
}

// SetWarmBoot sets or replaces the warm-boot callback.
func (b *BDOS) SetWarmBoot(fn func()) { b.warmBoot = fn }

// ResetDMA restores the DMA address to the 0x0080 default. Real CP/M does
// this on every warm boot / program load; programs that never call fn 26
// (SUBMIT among them) depend on it. Without the reset, a previous
// program's fn 26 setting leaks into the next program's record I/O.
func (b *BDOS) ResetDMA() { b.dma = bios.AddrDMA }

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

	enteringDE := b.cpu.DE()
	enteringBC := b.cpu.BC()

	// Standard CP/M convention: A is cleared before the handler so simple
	// success-returning fns (e.g. SetDMA) don't need to write it.
	b.cpu.A = 0

	if h := b.personality.Table[fn]; h != nil {
		h(b)
	} else {
		b.notImplemented(fn)
	}

	// Return with flags set from A as if the BDOS had executed OR A —
	// Z when A=0, S from bit 7, carry clear. Real DRI BDOS exits through
	// arithmetic that leaves the flags in a deterministic state, and
	// period software depends on it: the official Osborne DIAG.COM
	// confidence test prints its screen-pattern strings with a loop
	// whose continue condition is `JP Z` on the flags fn 2 returns
	// (live-disassembled at 0x3AB6). amber's OUT-trap return used to
	// pass the CALLER's stale flags through, killing the loop after one
	// character.
	a := b.cpu.A
	f := byte(0)
	if a == 0 {
		f |= 0x40 // Z
	}
	f |= a & 0x80 // S
	if parityEven(a) {
		f |= 0x04 // P/V
	}
	b.cpu.F = f

	if b.Trace {
		fmt.Fprintf(os.Stderr, "BDOS fn%-3d %-22s  DE=%04X BC=%04X → A=%02X\n",
			fn, b.fnName(fn), enteringDE, enteringBC, b.cpu.A)
	}
}

// fnName returns the canonical handler name for fn, e.g. "fnConsoleOutput".
// Reads the personality's dispatch table via runtime reflection so the trace
// stays in sync with whatever each personality wires up — no parallel name
// table to keep aligned.
func (b *BDOS) fnName(fn int) string {
	h := b.personality.Table[fn]
	if h == nil {
		return "(sentinel)"
	}
	pc := reflect.ValueOf(h).Pointer()
	fi := runtime.FuncForPC(pc)
	if fi == nil {
		return ""
	}
	name := fi.Name()
	// Trim "github.com/.../bdos.(*BDOS).fnFoo-fm" → "fnFoo".
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSuffix(name, "-fm")
	return name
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

// parityEven reports even parity of b (Z80 P/V flag semantics for OR A).
func parityEven(v byte) bool {
	v ^= v >> 4
	v ^= v >> 2
	v ^= v >> 1
	return v&1 == 0
}
