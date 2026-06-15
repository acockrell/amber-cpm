package ui

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Viewport is an ANSI/VT100 + TeleVideo cell-buffer renderer that keeps CP/M
// output pinned inside a fixed-size box at a known origin within the host
// terminal. Programs targeting a 24×80 display (Ladder, CatChum, etc.)
// can issue absolute cursor moves without colliding with amber's
// chrome (menu bar row 1, separator row H-1, status bar row H).
//
// Write parses incoming bytes (raw printable + a subset of CSI:
// CUP, CUU/CUD/CUF/CUB, ED, EL, SGR, plus CR/LF/BS/BEL/TAB) and a subset
// of TeleVideo 912/920 codes used by period Osborne software (WordStar etc.):
// ESC = r c (direct cursor address), ESC ( / ESC ) (reverse video on/off),
// ESC T (erase to end of line). Cell buffer mutated on write; Flush diffs
// against a shadow and emits the minimal cursor moves + runs to the host
// terminal at the configured origin.
type Viewport struct {
	Cols, Rows int
	Out        io.Writer

	mu        sync.Mutex
	cells     []cell // Cols*Rows
	shadow    []cell
	dirty     []bool // per-cell — true when cells[i] hasn't been flushed since last write
	dirtyRow  []bool // per-row — fast skip in flush
	cursor    pos
	curSGR    string // current active SGR string (raw param body, e.g. "1;31")
	originRow int    // 1-based row in host terminal
	originCol int    // 1-based col

	// Parser state:
	//   0 = normal
	//   1 = saw ESC
	//   2 = CSI body (ESC [)
	//   3 = TeleVideo ESC = row byte pending
	//   4 = TeleVideo ESC = col byte pending (row stored in ptvRow)
	pState  int
	pParams []byte // raw CSI parameter bytes
	ptvRow  int    // row value accumulated during TeleVideo ESC = parsing

	// UTF-8 accumulator for multi-byte runes (Osborne block glyphs etc.)
	utf8Buf  [4]byte
	utf8Have int
	utf8Need int
}

type cell struct {
	r   rune
	sgr string
}

type pos struct{ row, col int }

// NewViewport allocates a cols×rows viewport rendered to out. Origin
// must be set before Flush (defaults to 1,1 — top-left of host).
func NewViewport(cols, rows int, out io.Writer) *Viewport {
	v := &Viewport{
		Cols: cols, Rows: rows, Out: out,
		cells:     make([]cell, cols*rows),
		shadow:    make([]cell, cols*rows),
		dirty:     make([]bool, cols*rows),
		dirtyRow:  make([]bool, rows),
		originRow: 1, originCol: 1,
	}
	v.clearCells()
	for i := range v.shadow {
		v.shadow[i] = cell{r: 0} // force first paint
	}
	for i := range v.dirty {
		v.dirty[i] = true
	}
	for i := range v.dirtyRow {
		v.dirtyRow[i] = true
	}
	return v
}

// SetOrigin sets the 1-based (row, col) of the viewport's top-left
// inside the host terminal. Triggers a full repaint on next Flush.
func (v *Viewport) SetOrigin(row, col int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if row < 1 {
		row = 1
	}
	if col < 1 {
		col = 1
	}
	v.originRow, v.originCol = row, col
	for i := range v.shadow {
		v.shadow[i] = cell{r: 0}
	}
	for i := range v.dirty {
		v.dirty[i] = true
	}
	for i := range v.dirtyRow {
		v.dirtyRow[i] = true
	}
}

// CursorPos returns the current 0-based cursor row/col inside the viewport.
func (v *Viewport) CursorPos() (row, col int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.cursor.row, v.cursor.col
}

// Clear blanks the buffer and homes the cursor.
func (v *Viewport) Clear() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.clearCells()
	v.cursor = pos{0, 0}
	for i := range v.dirty {
		v.dirty[i] = true
	}
	for i := range v.dirtyRow {
		v.dirtyRow[i] = true
	}
}

func (v *Viewport) clearCells() {
	blank := cell{r: ' '}
	for i := range v.cells {
		v.cells[i] = blank
	}
}

// Write implements io.Writer. Feeds bytes through the CSI parser.
func (v *Viewport) Write(p []byte) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, b := range p {
		v.feed(b)
	}
	return len(p), nil
}

func (v *Viewport) feed(b byte) {
	// Multi-byte UTF-8 continuation
	if v.utf8Need > 0 {
		v.utf8Buf[v.utf8Have] = b
		v.utf8Have++
		v.utf8Need--
		if v.utf8Need == 0 {
			r, _ := utf8.DecodeRune(v.utf8Buf[:v.utf8Have])
			v.utf8Have = 0
			v.putRune(r)
		}
		return
	}
	switch v.pState {
	case 0:
		if b == 0x1b {
			v.pState = 1
			return
		}
		if b >= 0x80 {
			// UTF-8 lead byte
			switch {
			case b&0xE0 == 0xC0:
				v.utf8Need = 1
			case b&0xF0 == 0xE0:
				v.utf8Need = 2
			case b&0xF8 == 0xF0:
				v.utf8Need = 3
			default:
				// stray continuation — drop
				return
			}
			v.utf8Buf[0] = b
			v.utf8Have = 1
			return
		}
		v.handleByte(b)
	case 1:
		switch b {
		case '[':
			v.pState = 2
			v.pParams = v.pParams[:0]
		case '=':
			v.pState = 3 // TeleVideo direct cursor address: row byte next
		case '(':
			v.curSGR = "7" // TeleVideo: enter reverse video
			v.pState = 0
		case ')':
			v.curSGR = "" // TeleVideo: exit reverse video
			v.pState = 0
		case 'T', 'K':
			v.eraseLine(0) // TeleVideo: erase to end of line
			v.pState = 0
		default:
			v.pState = 0 // unknown 2-byte ESC sequence — drop
		}
		return
	case 3: // TeleVideo ESC = : row byte
		v.ptvRow = int(b) - 32
		v.pState = 4
		return
	case 4: // TeleVideo ESC = : col byte
		col := int(b) - 32
		v.cursor.row = clamp(v.ptvRow, 0, v.Rows-1)
		v.cursor.col = clamp(col, 0, v.Cols-1)
		v.pState = 0
		return
	case 2:
		// CSI body: collect params (0x30-0x3F) and intermediates (0x20-0x2F),
		// terminated by a final byte (0x40-0x7E).
		if b >= 0x30 && b <= 0x3F {
			v.pParams = append(v.pParams, b)
			return
		}
		if b >= 0x20 && b <= 0x2F {
			v.pParams = append(v.pParams, b)
			return
		}
		v.handleCSI(b, string(v.pParams))
		v.pState = 0
		v.pParams = v.pParams[:0]
	}
}

func (v *Viewport) handleByte(b byte) {
	switch b {
	case '\r':
		v.cursor.col = 0
	case '\n':
		v.lineFeed()
	case '\b':
		if v.cursor.col > 0 {
			v.cursor.col--
		}
	case '\t':
		next := (v.cursor.col/8 + 1) * 8
		if next >= v.Cols {
			next = v.Cols - 1
		}
		v.cursor.col = next
	case 0x07: // BEL — drop
	case 0x00:
		// drop NUL
	default:
		if b < 0x20 {
			return
		}
		v.putRune(rune(b))
	}
}

func (v *Viewport) putRune(r rune) {
	if v.cursor.col >= v.Cols {
		// Clip at right margin — do not auto-wrap. Period software (WordStar,
		// games) uses explicit cursor moves between rows; wrapping content past
		// the viewport width would clobber the next row's intended content.
		// Caller can use '\r' or ESC=rc to reset the column.
		return
	}
	if v.cursor.row < 0 || v.cursor.row >= v.Rows {
		return
	}
	idx := v.cursor.row*v.Cols + v.cursor.col
	c := cell{r: r, sgr: v.curSGR}
	v.cells[idx] = c
	// Always mark the cell dirty — even if the new value equals the
	// shadow. Otherwise an echoed space typed over a position whose
	// shadow already shows space is silently swallowed, and the
	// terminal's actual content at that position (which may have
	// drifted from our shadow) is never overwritten.
	v.dirty[idx] = true
	v.dirtyRow[v.cursor.row] = true
	v.cursor.col++
}

func (v *Viewport) lineFeed() {
	v.cursor.row++
	if v.cursor.row >= v.Rows {
		v.scrollUp()
		v.cursor.row = v.Rows - 1
	}
}

func (v *Viewport) scrollUp() {
	copy(v.cells, v.cells[v.Cols:])
	tail := (v.Rows - 1) * v.Cols
	blank := cell{r: ' ', sgr: v.curSGR}
	for i := tail; i < len(v.cells); i++ {
		v.cells[i] = blank
	}
	for i := range v.dirty {
		v.dirty[i] = true
	}
	for i := range v.dirtyRow {
		v.dirtyRow[i] = true
	}
}

func (v *Viewport) handleCSI(final byte, params string) {
	switch final {
	case 'H', 'f':
		r, c := csiTwo(params, 1, 1)
		v.cursor.row = clamp(r-1, 0, v.Rows-1)
		v.cursor.col = clamp(c-1, 0, v.Cols-1)
	case 'A':
		n := csiOne(params, 1)
		v.cursor.row = clamp(v.cursor.row-n, 0, v.Rows-1)
	case 'B':
		n := csiOne(params, 1)
		v.cursor.row = clamp(v.cursor.row+n, 0, v.Rows-1)
	case 'C':
		n := csiOne(params, 1)
		v.cursor.col = clamp(v.cursor.col+n, 0, v.Cols-1)
	case 'D':
		n := csiOne(params, 1)
		v.cursor.col = clamp(v.cursor.col-n, 0, v.Cols-1)
	case 'J':
		n := csiOne(params, 0)
		v.eraseDisplay(n)
	case 'K':
		n := csiOne(params, 0)
		v.eraseLine(n)
	case 'm':
		if params == "" || params == "0" {
			v.curSGR = ""
		} else {
			v.curSGR = params
		}
	case 'r':
		// DECSTBM scroll region — viewport ignores; full buffer is the region.
	}
}

func (v *Viewport) eraseDisplay(mode int) {
	blank := cell{r: ' ', sgr: v.curSGR}
	dirtyRange := func(start, end int) {
		for i := start; i < end && i < len(v.cells); i++ {
			v.cells[i] = blank
			v.dirty[i] = true
		}
	}
	switch mode {
	case 0: // cursor → end
		dirtyRange(v.cursor.row*v.Cols+v.cursor.col, len(v.cells))
		for r := v.cursor.row; r < v.Rows; r++ {
			v.dirtyRow[r] = true
		}
	case 1: // start → cursor
		dirtyRange(0, v.cursor.row*v.Cols+v.cursor.col+1)
		for r := 0; r <= v.cursor.row; r++ {
			v.dirtyRow[r] = true
		}
	default: // 2 or 3: whole screen
		dirtyRange(0, len(v.cells))
		for r := range v.dirtyRow {
			v.dirtyRow[r] = true
		}
	}
}

func (v *Viewport) eraseLine(mode int) {
	if v.cursor.row < 0 || v.cursor.row >= v.Rows {
		return
	}
	blank := cell{r: ' ', sgr: v.curSGR}
	row := v.cursor.row
	setRange := func(lo, hi int) {
		for c := lo; c < hi; c++ {
			v.cells[row*v.Cols+c] = blank
			v.dirty[row*v.Cols+c] = true
		}
	}
	switch mode {
	case 0:
		setRange(v.cursor.col, v.Cols)
	case 1:
		setRange(0, v.cursor.col+1)
	default:
		setRange(0, v.Cols)
	}
	v.dirtyRow[row] = true
}

// Flush emits ANSI to render dirty rows at the configured origin and
// parks the host cursor at the viewport cursor position.
func (v *Viewport) Flush() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Out == nil {
		return
	}
	var buf strings.Builder
	for row := 0; row < v.Rows; row++ {
		if !v.dirtyRow[row] {
			continue
		}
		base := row * v.Cols
		col := 0
		for col < v.Cols {
			// Skip cells that haven't been touched since last flush.
			if !v.dirty[base+col] {
				col++
				continue
			}
			// Coalesce run sharing SGR until next clean cell or SGR change.
			start := col
			sgr := v.cells[base+col].sgr
			var run []rune
			for col < v.Cols && v.dirty[base+col] && v.cells[base+col].sgr == sgr {
				run = append(run, v.cells[base+col].r)
				v.shadow[base+col] = v.cells[base+col]
				v.dirty[base+col] = false
				col++
			}
			fmt.Fprintf(&buf, "\x1b[%d;%dH",
				v.originRow+row, v.originCol+start)
			if sgr == "" {
				buf.WriteString("\x1b[0m")
			} else {
				fmt.Fprintf(&buf, "\x1b[%sm", sgr)
			}
			for _, r := range run {
				buf.WriteRune(r)
			}
		}
		v.dirtyRow[row] = false
	}
	if buf.Len() == 0 {
		return
	}
	parkCol := v.cursor.col
	if parkCol >= v.Cols {
		parkCol = v.Cols - 1
	}
	fmt.Fprintf(&buf, "\x1b[0m\x1b[%d;%dH",
		v.originRow+v.cursor.row, v.originCol+parkCol)
	_, _ = io.WriteString(v.Out, buf.String())
}

// Reset clears parser state. Call between programs.
func (v *Viewport) Reset() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.pState = 0
	v.pParams = v.pParams[:0]
	v.curSGR = ""
}

// helpers

func clamp(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

func csiOne(params string, def int) int {
	if params == "" {
		return def
	}
	n, err := strconv.Atoi(params)
	if err != nil {
		return def
	}
	return n
}

func csiTwo(params string, defA, defB int) (int, int) {
	if params == "" {
		return defA, defB
	}
	parts := strings.SplitN(params, ";", 2)
	a := defA
	b := defB
	if parts[0] != "" {
		if n, err := strconv.Atoi(parts[0]); err == nil {
			a = n
		}
	}
	if len(parts) == 2 && parts[1] != "" {
		if n, err := strconv.Atoi(parts[1]); err == nil {
			b = n
		}
	}
	return a, b
}
