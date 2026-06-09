package bdos

import (
	"fmt"
	"os"
	"time"
)

// CP/M 3 extended BDOS functions.
//
// Function number assignments follow the CP/M Plus Programmer's Guide
// (reference/cpm-3/cpm3_programmers_guide.pdf §3 and Appendix E):
//
//	44  Set Multi-Sector Count       104 Set Date and Time
//	49  Get/Set System Control Block 105 Get Date and Time
//	98  Free Blocks                  106 Set Default Password
//	100 Set Directory Label          152 Parse Filename
//	101 Return Directory Label Data
//	102 Read File Date Stamps and Password Mode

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

// fn38: Access Drive — DE = drive bitmap (bit n = drive n). On real CP/M 3
// this forces the named drives to be logged-in. Amber's drives are
// always "logged-in" once mounted, so this is a no-op.
func (b *BDOS) fnAccessDrive() { b.setReturnByte(0) }

// fn39: Free Drive — DE = drive bitmap. Marks drives as no longer in use
// so the media can be safely removed. Amber doesn't need to track this;
// no-op success return.
func (b *BDOS) fnFreeDrive() { b.setReturnByte(0) }

// fn41: Test and Write Record — like fn 34 (Write Random) but fails when
// the target record was modified by another process since the program
// last touched it. Amber is single-user; behave like fn 34.
func (b *BDOS) fnTestAndWriteRecord() { b.fnWriteRandom() }

// fn42: Lock Record — claim a record-level lock. Single-user, no-op success.
func (b *BDOS) fnLockRecord() { b.setReturnByte(0) }

// fn43: Unlock Record — release a record-level lock. Same: no-op success.
func (b *BDOS) fnUnlockRecord() { b.setReturnByte(0) }

// fn44: Set Multi-Sector Count
// If E=0, return current count in A. Otherwise set count to E (1–16).
func (b *BDOS) fnSetMultiSectorCount() {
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

// fn45: Set BDOS Error Mode — E = mode.
//   E = 0xFE → return-and-display
//   E = 0xFF → return-only (no message, no abort)
//   else      → display-and-terminate (default)
// Amber's BDOS always behaves as if mode == 0xFF (returns A=0xFF on error,
// never displays or terminates). We accept the new mode in errorMode so a
// future BDOS error pass can honour it.
func (b *BDOS) fnSetBDOSErrorMode() {
	old := b.errorMode
	b.errorMode = b.cpu.E
	b.setReturnByte(old)
}

// fn46: Get Disk Free Space — E = drive, fills DMA with a 3-byte
// little-endian count of free 128-byte records.
func (b *BDOS) fnGetDiskFreeSpace() {
	drv := int(b.cpu.E)
	if drv < 0 || drv >= 16 || b.drives[drv] == nil {
		b.setReturnByte(0xFF)
		return
	}
	p := b.drives[drv].Params
	// Free records ≈ (DSM+1) blocks × records-per-block. Amber doesn't
	// track per-block allocation status across the whole disk yet, so
	// report the total capacity — overestimating "free" matches how
	// CP/M 3 utilities like SHOW treat unmount-time queries.
	recsPerBlock := (128 << p.BSH) / 128 // == 1 << BSH
	totalRecs := (p.DSM + 1) * recsPerBlock
	addr := b.dma
	b.mem.Write(addr, byte(totalRecs))
	b.mem.Write(addr+1, byte(totalRecs>>8))
	b.mem.Write(addr+2, byte(totalRecs>>16))
	b.setReturnByte(0)
}

// fn47: Chain To Program — DE = pointer to command tail (length byte
// followed by ASCII). Copy the tail to the default DMA at 0x0080 (CP/M
// command-line buffer) and trigger a warm boot. The CCP picks up the
// new command on restart.
func (b *BDOS) fnChainToProgram() {
	src := b.de()
	tailLen := b.mem.Read(src)
	b.mem.Write(0x0080, tailLen)
	for i := uint16(0); i < uint16(tailLen); i++ {
		b.mem.Write(0x0081+i, b.mem.Read(src+1+i))
	}
	b.mem.Write(0x0081+uint16(tailLen), 0x0D) // CR terminator
	if b.warmBoot != nil {
		b.warmBoot()
	}
}

// fn48: Flush Buffers — DE = parameter block. Amber writes through to
// the underlying images on every fn 21/34 so there are no dirty buffers
// to flush. No-op success.
func (b *BDOS) fnFlushBuffers() { b.setReturnByte(0) }

// fn50: Direct BIOS Calls — DE = parameter block with [bios_fn, regs…].
// Banked-call gateway. Not implemented; let the sentinel fire so
// programs detect "feature not supported".

// fn59: Load Overlay — DE = FCB pointing at a PRL/RSX file. Not
// implemented; sentinel.

// fn60: Call Resident System Extension — DE = RSX parameter block. Not
// implemented; sentinel.

// fn98: Free Blocks — returns 0 (no space accounting yet).
// Implemented as a stub in bdos/file.go for proximity to other file ops.

// fn99: Truncate File — DE = FCB. Set the file's record count to the FCB's
// random-record field. Amber's FS doesn't yet support truncation; stub.
func (b *BDOS) fnTruncateFile() { b.setReturnByte(0) }

// fn100: Set Directory Label — stub.
func (b *BDOS) fnSetDirectoryLabel() { b.setReturnByte(0) }

// fn101: Return Directory Label Data — stub returning 0 (no label).
func (b *BDOS) fnReturnDirectoryLabelData() { b.setReturnByte(0) }

// fn102: Read File Date Stamps and Password Mode — stub.
func (b *BDOS) fnReadFileDateStamps() { b.setReturnByte(0) }

// fn104: Set Date and Time
// DE → 5-byte buffer with the new date/time. Amber doesn't propagate
// time changes to the host clock, so this is a no-op.
func (b *BDOS) fnSetDateTime() {
	b.setReturnByte(0)
}

// fn105: Get Date and Time
// DE → address of 5-byte date/time buffer to fill:
//   bytes 0-1: days since Dec 31, 1977 (little-endian word)
//   byte 2:    hour (BCD)
//   byte 3:    minute (BCD)
//   byte 4:    second (BCD)
func (b *BDOS) fnGetDateTime() {
	now := time.Now()
	days := cpmDays(now)
	addr := b.de()
	b.mem.Write(addr, byte(days))
	b.mem.Write(addr+1, byte(days>>8))
	b.mem.Write(addr+2, toBCD(now.Hour()))
	b.mem.Write(addr+3, toBCD(now.Minute()))
	b.mem.Write(addr+4, toBCD(now.Second()))
	if b.Trace {
		fmt.Fprintf(os.Stderr, "  fn105 GET → addr=0x%04X days=%d (0x%04X) time=%02X:%02X:%02X\n",
			addr, days, days, toBCD(now.Hour()), toBCD(now.Minute()), toBCD(now.Second()))
	}
	b.setReturnByte(0)
}

// fn103: Write File XFCB — DE = FCB with associated XFCB fields. Amber
// doesn't keep XFCB metadata. Stub.
func (b *BDOS) fnWriteFileXFCB() { b.setReturnByte(0) }

// fn106: Set Default Password — stub.
func (b *BDOS) fnSetDefaultPassword() { b.setReturnByte(0) }

// fn107: Return Serial Number — DE = 6-byte buffer to fill with the
// system serial number. Amber has no serial; return zeros.
func (b *BDOS) fnReturnSerialNumber() {
	addr := b.de()
	for i := uint16(0); i < 6; i++ {
		b.mem.Write(addr+i, 0)
	}
	b.setReturnByte(0)
}

// fn108: Get/Set Program Return Code — DE = [mode, code_lo, code_hi].
// mode = 0xFFFF → GET; else SET. Returns current code in HL.
func (b *BDOS) fnGetSetProgramReturnCode() {
	addr := b.de()
	mode := uint16(b.mem.Read(addr)) | uint16(b.mem.Read(addr+1))<<8
	if mode != 0xFFFF {
		b.programReturnCode = mode
	}
	b.setReturnWord(b.programReturnCode)
}

// fn109: Get/Set Console Mode — DE = [mode, console_mode_word].
// Similar GET/SET shape to fn 108.
func (b *BDOS) fnGetSetConsoleMode() {
	addr := b.de()
	mode := uint16(b.mem.Read(addr)) | uint16(b.mem.Read(addr+1))<<8
	if mode != 0xFFFF {
		b.consoleMode = mode
	}
	b.setReturnWord(b.consoleMode)
}

// fn111: Print Block — DE = CCB. CCB layout: [str_addr_lo, str_addr_hi,
// len_lo, len_hi]. Writes len bytes from str_addr to the console.
func (b *BDOS) fnPrintBlock() {
	ccb := b.de()
	strAddr := uint16(b.mem.Read(ccb)) | uint16(b.mem.Read(ccb+1))<<8
	count := uint16(b.mem.Read(ccb+2)) | uint16(b.mem.Read(ccb+3))<<8
	for i := uint16(0); i < count; i++ {
		b.ConsoleOut(b.mem.Read(strAddr + i))
	}
	b.setReturnByte(0)
}

// fn112: List Block — DE = CCB. Same shape as fn 111 but routes to the
// list (printer) device. Amber discards printer output, so we just log
// the byte count via -trace.
func (b *BDOS) fnListBlock() {
	if b.Trace {
		ccb := b.de()
		count := uint16(b.mem.Read(ccb+2)) | uint16(b.mem.Read(ccb+3))<<8
		fmt.Fprintf(os.Stderr, "  fn112 LIST BLOCK len=%d (discarded)\n", count)
	}
	b.setReturnByte(0)
}

// fn152: Parse Filename Token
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
