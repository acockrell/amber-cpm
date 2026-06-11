// Package hw emulates the Osborne 1 / 1A hardware bus for software that
// bypasses the BIOS: bank-select I/O references, the memory-mapped
// keyboard matrix, monitor-ROM reads, and the 1-bit dim-attribute video
// plane. Every address and mechanism is cited in
// docs/osborne1-hardware.md (Tech Manual + os1-144.rom + the 1.4 disk
// BIOS); nothing here is folklore.
//
// Bank model (two independent flip-flops, toggled by an I/O *reference*
// to ports 0-3 — the OUT/IN value is irrelevant):
//
//	OUT/IN (0) → ROM MODE off: all 64K is RAM (normal CP/M state)
//	OUT/IN (1) → ROM MODE on:  monitor ROM at 0x0000-0x0FFF, memory-
//	             mapped I/O at 0x2000-0x3FFF, 0x4000+ unchanged
//	OUT/IN (2) → dim plane in:  0xF000-0xFFFF reads/writes hit the 4K×1
//	             half-intensity attribute plane instead of char RAM
//	OUT/IN (3) → dim plane out: char RAM back at 0xF000
package hw

import (
	"github.com/acockrell/amber-cpm/memory"
)

// DefaultHold is how long a host keystroke stays "pressed" in the
// matrix, in nanoseconds of the wall clock main supplies: ~60 ms, a few
// video frames — long enough for a 60 Hz scan loop to see it, short
// enough that typed text doesn't smear into key repeat.
const DefaultHold = 60_000_000

// OsborneBus implements the shadow-bank devices. All methods run on the
// emulator goroutine (memory hooks and the CPU Out dispatch), so no
// locking is needed.
type OsborneBus struct {
	romMode  bool
	dimPlane bool

	rom  []byte       // monitor ROM image (4 KB), nil → reads return 0xFF
	attr [0x1000]byte // bank-3 dim-attribute plane (0xF000 window)

	clock  func() uint64       // monotonic ticks for key-release timing
	hold   uint64              // how many clock ticks a key stays pressed
	keysrc func() (byte, bool) // non-blocking host keystroke source

	// Keyboard matrix state. pressed[row] holds the active column bits;
	// releaseAt is the cycle deadline after which the key lets go.
	pressed   [8]byte
	releaseAt [8][8]uint64

	// kbActive flips on the first matrix read. Until then the bus never
	// consumes host input, so BDOS-console programs are unaffected; a
	// program that scans the matrix has declared itself hardware-driven.
	kbActive bool
}

// New builds a bus. rom is the 4 KB monitor image (may be nil), clock a
// monotonic tick source with hold the press duration in the same units
// (main passes wall nanoseconds + DefaultHold), keysrc a non-blocking
// keystroke poll.
func New(rom []byte, clock func() uint64, hold uint64, keysrc func() (byte, bool)) *OsborneBus {
	return &OsborneBus{rom: rom, clock: clock, hold: hold, keysrc: keysrc}
}

// Install attaches the bus to the memory map.
func (b *OsborneBus) Install(mem *memory.Memory) {
	mem.SetBus(b.read, b.write)
}

// Port handles an I/O reference to a bank-select port. Returns true when
// the port belongs to the bus (0-3); the caller must not forward those
// to other handlers.
func (b *OsborneBus) Port(port byte) bool {
	switch port {
	case 0x00:
		b.romMode = false
	case 0x01:
		b.romMode = true
	case 0x02:
		b.dimPlane = true
	case 0x03:
		b.dimPlane = false
	default:
		return false
	}
	return true
}

func (b *OsborneBus) read(addr uint16) (byte, bool) {
	if b.dimPlane && addr >= 0xF000 {
		return b.attr[addr-0xF000], true
	}
	if !b.romMode || addr >= 0x4000 {
		return 0, false
	}
	switch {
	case addr < 0x1000:
		// Monitor ROM.
		if b.rom != nil && int(addr) < len(b.rom) {
			return b.rom[addr], true
		}
		return 0xFF, true
	case addr >= 0x2200 && addr <= 0x22FF:
		return b.matrixRead(byte(addr)), true
	case addr >= 0x2100 && addr <= 0x2103:
		// MB8877A FDC: status reads as idle/ready, data registers 0.
		return 0x00, true
	case addr >= 0x2A00 && addr <= 0x2A01:
		// 6850 ACIA: status bit 1 = transmit data register empty.
		if addr == 0x2A00 {
			return 0x02, true
		}
		return 0x00, true
	case addr >= 0x2900 && addr <= 0x2903, addr >= 0x2C00 && addr <= 0x2C03:
		// PIAs: nothing attached; reading 0x2C00 doubles as IRQ ack.
		return 0x00, true
	default:
		// Unmapped shadow-bank space reads as open bus.
		return 0xFF, true
	}
}

func (b *OsborneBus) write(addr uint16, val byte) bool {
	if b.dimPlane && addr >= 0xF000 {
		b.attr[addr-0xF000] = val
		return true // must NOT fall through into char RAM / the video mirror
	}
	if b.romMode && addr < 0x4000 {
		// ROM is not writable and device writes (FDC commands, PIA
		// scroll/control) have no observable effect yet — swallow so
		// the RAM underneath is never corrupted (the real machine has
		// no RAM access in ROM MODE below 0x4000).
		return true
	}
	return false
}

// matrixRead serves a keyboard-matrix read: the low address byte is a
// one-hot (or multi-hot) row-select mask, the value is the active-low
// column bits of every selected row (ROM 0x0813 reads (0x22|mask) and
// XORs 0xFF).
func (b *OsborneBus) matrixRead(rowMask byte) byte {
	b.kbActive = true
	b.expire()
	b.pump()
	var cols byte
	for row := 0; row < 8; row++ {
		if rowMask&(1<<row) != 0 {
			cols |= b.pressed[row]
		}
	}
	return ^cols // active low
}

// expire releases keys whose hold deadline has passed.
func (b *OsborneBus) expire() {
	now := b.clock()
	for row := 0; row < 8; row++ {
		if b.pressed[row] == 0 {
			continue
		}
		for col := 0; col < 8; col++ {
			if b.pressed[row]&(1<<col) != 0 && now >= b.releaseAt[row][col] {
				b.pressed[row] &^= 1 << col
			}
		}
	}
}

// pump converts at most one pending host keystroke into a matrix press,
// and only when no key is currently held — keystrokes serialize instead
// of overlapping, which is what a scan loop expects from a human.
func (b *OsborneBus) pump() {
	if b.keysrc == nil {
		return
	}
	for row := 0; row < 8; row++ {
		if b.pressed[row] != 0 {
			return
		}
	}
	ch, ok := b.keysrc()
	if !ok {
		return
	}
	pos, ok := matrixPos[normalizeKey(ch)]
	if !ok {
		return // untyped key: drop rather than alias to a wrong position
	}
	b.pressed[pos.row] |= 1 << pos.col
	b.releaseAt[pos.row][pos.col] = b.clock() + b.hold
}

// KeyboardActive reports whether a program has read the matrix (and the
// bus is therefore consuming host input).
func (b *OsborneBus) KeyboardActive() bool { return b.kbActive }

type rowCol struct{ row, col uint8 }

// matrixPos maps host bytes to matrix positions, from the v1.44 ROM
// scancode table at 0x08E7 (row-major, 8 columns — see
// docs/osborne1-hardware.md). Shifted symbols and modifiers are not
// mapped yet; letters arrive lowercase from the table and uppercase
// input is normalized down.
var matrixPos = map[byte]rowCol{
	0x1B: {0, 0}, // ESC
	0x09: {0, 1}, // TAB
	0x7F: {0, 2}, // DEL
	0x08: {0, 2}, // backspace → DEL key
	0x0D: {0, 5}, // RETURN
	'\'': {0, 6},
	'[':  {0, 7},

	'1': {1, 0}, '2': {1, 1}, '3': {1, 2}, '4': {1, 3},
	'5': {1, 4}, '6': {1, 5}, '7': {1, 6}, '8': {1, 7},

	'q': {2, 0}, 'w': {2, 1}, 'e': {2, 2}, 'r': {2, 3},
	't': {2, 4}, 'y': {2, 5}, 'u': {2, 6}, 'i': {2, 7},

	'a': {3, 0}, 's': {3, 1}, 'd': {3, 2}, 'f': {3, 3},
	'g': {3, 4}, 'h': {3, 5}, 'j': {3, 6}, 'k': {3, 7},

	'z': {4, 0}, 'x': {4, 1}, 'c': {4, 2}, 'v': {4, 3},
	'b': {4, 4}, 'n': {4, 5}, 'm': {4, 6}, ',': {4, 7},

	// row 5: 0x8A(↓) 0x8D(→?) 0 SPC . p o 9
	'0': {5, 2}, ' ': {5, 3}, '.': {5, 4},
	'p': {5, 5}, 'o': {5, 6}, '9': {5, 7},

	// row 6: 0x8B 0x8C - / ; \ l =
	'-': {6, 2}, '/': {6, 3}, ';': {6, 4},
	'\\': {6, 5}, 'l': {6, 6}, '=': {6, 7},

	'"': {7, 0}, '<': {7, 5}, '_': {7, 6}, '>': {7, 7},
}

// normalizeKey folds host input onto the unshifted matrix table.
func normalizeKey(ch byte) byte {
	if ch >= 'A' && ch <= 'Z' {
		return ch + 0x20
	}
	return ch
}
