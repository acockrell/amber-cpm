package bdos

import (
	"time"
)

// CP/M 3 extended BDOS functions (fn 60, 98, 100–110).

// multiSectorCount is the current multi-sector I/O count (1–16 sectors).
// Set via fn 60; used by fn 20/21 to do multi-record transfers.
var multiSectorCount = 1

// fn60: Set/Get Multi-Sector Count
// If E=0, return current count in A. Otherwise set count to E (1–16).
func (b *BDOS) fnMultiSector() {
	if b.cpu.E == 0 {
		b.setReturnByte(byte(multiSectorCount))
	} else {
		n := int(b.cpu.E)
		if n < 1 {
			n = 1
		}
		if n > 16 {
			n = 16
		}
		multiSectorCount = n
		b.setReturnByte(0)
	}
}

// fn98: Free Blocks — returns 0 (no space accounting yet).
// Already handled in dispatcher as a stub; kept here for completeness.

// fn100: Get/Set Date and Time
// DE → address of 6-byte date/time buffer:
//   [day_lo][day_hi][hour_bcd][min_bcd][sec_bcd][reserved]
// If all zero, get time (fill buffer). Otherwise set time (ignored in emulator).
func (b *BDOS) fnGetSetTime() {
	addr := b.de()
	// Check if caller wants to get time (buffer starts with 0x00 0x00)
	d0 := b.mem.Read(addr)
	d1 := b.mem.Read(addr + 1)
	if d0 == 0 && d1 == 0 {
		// Return current time in CP/M 3 format
		now := time.Now()
		days := cpmDays(now)
		b.mem.Write(addr, byte(days))
		b.mem.Write(addr+1, byte(days>>8))
		b.mem.Write(addr+2, toBCD(now.Hour()))
		b.mem.Write(addr+3, toBCD(now.Minute()))
		b.mem.Write(addr+4, toBCD(now.Second()))
		b.mem.Write(addr+5, 0)
	}
	// If non-zero, caller is setting time — silently ignore.
	b.setReturnByte(0)
}

// fn101: Set Default Drive/User Password — stub.
func (b *BDOS) fnSetPassword() { b.setReturnByte(0) }

// fn102: Get/Set System Default Passwords — stub.
func (b *BDOS) fnGetSetSysPwd() { b.setReturnByte(0) }

// fn104: Get/Set Directory Label — stub.
func (b *BDOS) fnGetSetDirLabel() { b.setReturnByte(0) }

// fn105: Parse Filename Token
// DE → command-line pointer; parses next filename token into FCB at HL.
// Returns HL = pointer past parsed token, or 0xFFFF on error.
// Minimal implementation: copies next whitespace-delimited token into the FCB.
func (b *BDOS) fnParseFilename() {
	src := b.de()
	fcbAddr := b.HL()

	// Skip leading spaces
	for b.mem.Read(src) == ' ' {
		src++
	}

	// Read token until space, NUL, or CR
	var token []byte
	for {
		ch := b.mem.Read(src)
		if ch == 0 || ch == ' ' || ch == '\r' || ch == 0x0D {
			break
		}
		token = append(token, ch)
		src++
	}

	if len(token) == 0 {
		b.setReturnWord(0xFFFF)
		return
	}

	// Parse drive prefix
	drv := byte(0)
	name := string(token)
	if len(name) >= 2 && name[1] == ':' {
		d := name[0]
		if d >= 'A' && d <= 'P' {
			drv = d - 'A' + 1
		} else if d >= 'a' && d <= 'p' {
			drv = d - 'a' + 1
		}
		name = name[2:]
	}

	// Build FCB
	var fcb FCB
	fcb.Drive = drv
	fcb.FillFromName(name)
	WriteFCB(b.mem, fcbAddr, fcb)

	b.setReturnWord(src)
}

// HL returns the HL register pair from the CPU.
func (b *BDOS) HL() uint16 { return b.cpu.HL() }

// ----- CP/M 3 date/time encoding -----

// cpmEpoch is Dec 31, 1977 — day 0 in CP/M 3 date encoding.
var cpmEpoch = time.Date(1977, 12, 31, 0, 0, 0, 0, time.UTC)

// cpmDays returns the number of days since Dec 31, 1977.
func cpmDays(t time.Time) uint16 {
	d := t.UTC().Truncate(24 * time.Hour)
	days := d.Sub(cpmEpoch).Hours() / 24
	if days < 0 {
		days = 0
	}
	return uint16(days)
}

// toBCD converts an integer 0–99 to packed BCD.
func toBCD(n int) byte {
	return byte((n/10)<<4 | n%10)
}
