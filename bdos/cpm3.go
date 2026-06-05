package bdos

import (
	"fmt"
	"os"
	"time"
)

// CP/M 3 extended BDOS functions (fn 60, 98, 100–110).

// multiSectorCount is the current multi-sector I/O count (1–16 sectors).
var multiSectorCount = 1

// SCB (System Control Block) offsets used by CP/M 3 programs.
// We implement a virtual SCB; programs read these fields via fn 49.
const (
	scbRevision = 0x00 // CP/M version: 0x31 = CP/M 3.1
	scbDateLo   = 0x3A // Date word low byte (days since Dec 31 1977)
	scbDateHi   = 0x3B // Date word high byte
	scbHour     = 0x3C // Hour in BCD
	scbMinute   = 0x3D // Minute in BCD
	scbSecond   = 0x3E // Second in BCD
)

// fn49: Get/Set System Control Block
// Entry: DE = address of 2-byte parameter block [offset, mode]
//   mode=0xFF: read SCB byte at offset → A and L
//   mode=0x00: set SCB byte (ignored in emulator)
//   other: set byte to mode, return old value
func (b *BDOS) fnSCB() {
	addr := b.de()
	offset := b.mem.Read(addr)
	mode := b.mem.Read(addr + 1)

	if b.Trace {
		fmt.Fprintf(os.Stderr, "  SCB addr=0x%04X raw=[%02X %02X %02X %02X] offset=0x%02X mode=0x%02X\n",
			addr,
			b.mem.Read(addr), b.mem.Read(addr+1), b.mem.Read(addr+2), b.mem.Read(addr+3),
			offset, mode)
	}

	// mode=0xFF: GET — return the SCB byte/word value in A and HL
	// mode=0x00: SET to 0 — return the old value (0 for uninitialized SCB)
	// mode=other: SET to mode — return old value (0)
	//
	// The SET old-value of 0 is intentional: programs like DATE.COM use
	// fn49_result + base_offset as a pointer into the system page, where the
	// BIOS has written the real-time clock data (see bios.SetDateTime at 0x0058).
	if mode == 0xFF {
		now := time.Now()
		switch offset {
		case scbRevision:
			b.cpu.A = 0x31
			b.cpu.L = 0x31
			b.cpu.H = 0
		case scbDateLo:
			days := cpmDays(now)
			b.cpu.SetHL(days)
			b.cpu.A = byte(days)
		case scbDateHi:
			days := cpmDays(now)
			b.cpu.SetHL(days >> 8)
			b.cpu.A = byte(days >> 8)
		case scbHour:
			h := toBCD(now.Hour())
			m := toBCD(now.Minute())
			b.cpu.SetHL(uint16(m)<<8 | uint16(h))
			b.cpu.A = h
		case scbMinute:
			b.cpu.A = toBCD(now.Minute())
			b.cpu.L = b.cpu.A
			b.cpu.H = toBCD(now.Second())
		case scbSecond:
			b.cpu.A = toBCD(now.Second())
			b.cpu.L = b.cpu.A
			b.cpu.H = 0
		default:
			val := b.scbRead(offset)
			b.cpu.A = val
			b.cpu.L = val
			b.cpu.H = 0
		}
	} else {
		// SET operation: return old value = 0 (SCB not memory-mapped in emulator)
		b.cpu.A = 0
		b.cpu.L = 0
		b.cpu.H = 0
	}
}

func (b *BDOS) scbRead(offset byte) byte {
	now := time.Now()
	switch offset {
	case scbRevision:
		return 0x31
	case scbDateLo:
		return byte(cpmDays(now))
	case scbDateHi:
		return byte(cpmDays(now) >> 8)
	case scbHour:
		return toBCD(now.Hour())
	case scbMinute:
		return toBCD(now.Minute())
	case scbSecond:
		return toBCD(now.Second())
	}
	return 0
}

// fn50: Get/Set Date and Time (CP/M Plus standard)
// DE = address of 5-byte date/time structure:
//   bytes 0-1: days since Dec 31, 1977 (little-endian word)
//   byte 2:    hour (BCD)
//   byte 3:    minute (BCD)
//   byte 4:    second (BCD)
// HL=0 → GET (fill structure); HL≠0 → SET (read structure, ignored in emulator)
func (b *BDOS) fnGetSetDateTime() {
	now := time.Now()
	days := cpmDays(now)
	addr := b.de()

	// B=0xFF → GET (fill DE buffer with current time)
	// B=other → SET (read DE buffer as new time, ignored in emulator)
	if b.cpu.B == 0xFF {
		b.mem.Write(addr, byte(days))
		b.mem.Write(addr+1, byte(days>>8))
		b.mem.Write(addr+2, toBCD(now.Hour()))
		b.mem.Write(addr+3, toBCD(now.Minute()))
		b.mem.Write(addr+4, toBCD(now.Second()))
		if b.Trace {
			fmt.Fprintf(os.Stderr, "  fn50 GET → addr=0x%04X days=%d (0x%04X) time=%02X:%02X:%02X\n",
				addr, days, days, toBCD(now.Hour()), toBCD(now.Minute()), toBCD(now.Second()))
		}
	}
	b.setReturnByte(0)
}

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
// Clamps to 1985 if the real date is past what period CP/M software can handle.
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
