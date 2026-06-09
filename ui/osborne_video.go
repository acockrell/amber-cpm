package ui

import (
	"fmt"
	"io"
	"sync"
)

// OsborneVideo mirrors writes to the Osborne 1 / 1A / Executive video
// RAM region to a host terminal. The video RAM is a 4 KB block at
// 0xF000; each row is 128 bytes (real hardware has 76 invisible bytes
// past the visible width per row). Programs that bypass BIOS CONOUT
// and poke characters straight into video RAM (Ladder, CatChum, DM,
// many period games) need this path or their output is invisible.
//
// Detection model: OnWrite is the memory-write hook. It updates a
// shadow buffer and marks the cell dirty. Flush emits ANSI cursor
// moves + characters for every dirty cell since the last Flush.
//
// Throttling is the caller's job — call Flush from a tick goroutine
// or once before process exit (for `-run` mode).
type OsborneVideo struct {
	Base    uint16 // start address of video RAM (e.g. 0xF000)
	Stride  uint16 // bytes per row in video RAM (e.g. 128)
	Cols    int    // visible columns per row (52 stock, 80 ScreenPak/Executive)
	Rows    int    // visible rows (24)
	Out     io.Writer

	mu     sync.Mutex
	shadow []byte // Cols*Rows cells
	dirty  []bool // parallel to shadow

	// glyphMap optionally rewrites bytes 0x00–0x1F (Osborne block
	// graphics). Nil means pass through as 0..0x1F (terminal control
	// chars) which will likely render as garbage — supply a map for
	// readable output.
	glyphMap [32]rune
}

// NewOsborneVideo constructs a renderer matching the given hardware
// profile. glyphMap may be empty (defaults to '?' for 0..0x1F).
func NewOsborneVideo(base, stride uint16, cols, rows int, out io.Writer, glyphMap [32]rune) *OsborneVideo {
	v := &OsborneVideo{
		Base: base, Stride: stride, Cols: cols, Rows: rows,
		Out:    out,
		shadow: make([]byte, cols*rows),
		dirty:  make([]bool, cols*rows),
	}
	// Default low chars to '?' so missing glyphs are visible.
	for i := range v.glyphMap {
		v.glyphMap[i] = '?'
	}
	for i, r := range glyphMap {
		if r != 0 {
			v.glyphMap[i] = r
		}
	}
	for i := range v.shadow {
		v.shadow[i] = ' '
	}
	return v
}

// OnWrite is the memory write hook. Hot path — a single bounds check
// before doing anything.
func (v *OsborneVideo) OnWrite(addr uint16, val byte) {
	if addr < v.Base {
		return
	}
	off := int(addr - v.Base)
	row := off / int(v.Stride)
	col := off - row*int(v.Stride)
	if row >= v.Rows || col >= v.Cols {
		return
	}

	v.mu.Lock()
	idx := row*v.Cols + col
	if v.shadow[idx] != val {
		v.shadow[idx] = val
		v.dirty[idx] = true
	}
	v.mu.Unlock()
}

// Flush emits ANSI sequences for every cell dirtied since the last
// Flush. Cells are emitted in row-major order with a single cursor
// move per dirty run for efficiency.
func (v *OsborneVideo) Flush() {
	v.mu.Lock()
	defer v.mu.Unlock()

	var anyDirty bool
	for _, d := range v.dirty {
		if d {
			anyDirty = true
			break
		}
	}
	if !anyDirty {
		return
	}

	// Save cursor, switch to alt screen on first paint? For now keep
	// it inline — caller decides whether to clear/scroll first.
	for row := 0; row < v.Rows; row++ {
		col := 0
		for col < v.Cols {
			if !v.dirty[row*v.Cols+col] {
				col++
				continue
			}
			// Find the contiguous dirty run on this row.
			start := col
			var run []byte
			for col < v.Cols && v.dirty[row*v.Cols+col] {
				run = append(run, v.shadow[row*v.Cols+col])
				v.dirty[row*v.Cols+col] = false
				col++
			}
			// ANSI: 1-indexed; CUP = ESC [ row ; col H
			fmt.Fprintf(v.Out, "\x1b[%d;%dH", row+1, start+1)
			for _, b := range run {
				if b < 0x20 {
					fmt.Fprintf(v.Out, "%c", v.glyphMap[b])
				} else if b == 0x7F {
					fmt.Fprint(v.Out, " ")
				} else {
					// High-bit chars (0x80+) pass through as-is —
					// matches Osborne ScreenPak's inverse-video flag
					// trick when terminals don't honour it.
					fmt.Fprintf(v.Out, "%c", b&0x7F)
				}
			}
		}
	}
}

// DefaultOsborneGlyphs returns a best-effort Unicode mapping for the
// Osborne 1's block-graphics codes 0x00–0x1F. The same approximations
// are used in bdos/console.go for BIOS CONOUT; we duplicate them here
// to keep the ui package self-contained.
func DefaultOsborneGlyphs() [32]rune {
	return [32]rune{
		0x00: '□', 0x01: '▌', 0x02: '▚', 0x03: '▟',
		0x04: '▐', 0x05: '▜', 0x06: '▖', 0x07: '▗',
		0x08: '◣', 0x09: '┐', 0x0A: '◢', 0x0B: '│',
		0x0C: '┼', 0x0D: '·', 0x0E: '╲', 0x0F: '┬',
		0x10: '┤', 0x11: '▙', 0x12: '▘', 0x13: '¼',
		0x14: '◤', 0x15: '╱', 0x16: '◥', 0x17: '▝',
		0x18: '─', 0x19: '◤', 0x1A: '▛', 0x1B: '━',
		0x1C: '├', 0x1D: '½', 0x1E: '┘', 0x1F: '└',
	}
}

// Reset clears the shadow + dirty state. Useful between -run invocations
// or after a program HALT.
func (v *OsborneVideo) Reset() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := range v.shadow {
		v.shadow[i] = ' '
	}
	for i := range v.dirty {
		v.dirty[i] = false
	}
}
