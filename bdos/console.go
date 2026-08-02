package bdos

import (
	"fmt"
	"io"
	"os"
	"sync"

	"golang.org/x/term"
)

// consoleFns handles BDOS functions 0–12 (console I/O).

// inputRouter is set by the CCP/main layer when running interactively.
// When nil, the BDOS falls back to direct os.Stdin reads.
var globalInputRouter *InputRouter

// SetInputRouter wires the goroutine-based stdin reader into the BDOS console.
func SetInputRouter(r *InputRouter) { globalInputRouter = r }

// consoleSink receives all CP/M console output (raw bytes after ADM-3A →
// ANSI translation). Defaults to os.Stdout; main.go swaps in a viewport
// when one is active so output lands inside a fixed-origin box.
var consoleSink io.Writer = os.Stdout

// SetConsoleSink redirects console output. Pass nil to restore os.Stdout.
func SetConsoleSink(w io.Writer) {
	if w == nil {
		consoleSink = os.Stdout
		return
	}
	consoleSink = w
}

// Console returns the current console sink. CCP and other in-tree
// writers that need to share the viewport (or stdout) use this instead
// of writing os.Stdout directly.
func Console() io.Writer { return consoleSink }

func outWrite(s string)            { io.WriteString(consoleSink, s) }
func outWritef(f string, a ...any) { fmt.Fprintf(consoleSink, f, a...) }
func outWriteByte(b byte)          { consoleSink.Write([]byte{b}) }

// All non-TTY stdin reads go through os.Stdin one byte at a time so that
// programs invoked from the CCP (e.g. MBASIC) see the bytes that were
// piped after the CCP command. A buffered reader would pre-fetch the
// whole pipe and starve subsequent raw consumers.

// fn0: System Reset — warm boot.
func (b *BDOS) fnSysReset() { b.warmBoot() }

// fn1: Console Input — waits for a keypress, echoes it, returns char in A.
func (b *BDOS) fnConsoleInput() {
	ch := b.readChar()
	if ch == '\r' || ch == '\n' {
		consoleWrite("\r\n")
	} else {
		outWriteByte(ch)
	}
	b.cpu.A = ch
	b.cpu.L = ch
}

// fn2: Console Output — outputs char in E.
// In raw mode (InputRouter active), CR must be passed through so CP/M's
// CR+LF pairs render correctly. When not in raw mode, suppress bare CR
// since the terminal's cooked mode converts LF → CR+LF.
func (b *BDOS) fnConsoleOutput() {
	ch := b.cpu.E
	consoleWrite(string([]byte{ch}))
}

// fn3: Auxiliary Input — returns EOF stub.
func (b *BDOS) fnAuxInput() { b.cpu.A = 0x1A; b.cpu.L = 0x1A }

// fn4: Auxiliary Output — discards.
func (b *BDOS) fnAuxOutput() {}

// fn5: Printer Output — discards.
func (b *BDOS) fnPrinterOutput() {}

// fn6: Direct Console I/O
func (b *BDOS) fnDirectConsoleIO() {
	e := b.cpu.E
	switch e {
	case 0xFF:
		if ch, ok := b.pollChar(); ok {
			hasPending = false
			b.cpu.A = ch
			b.cpu.L = ch
		} else {
			b.cpu.A = 0
			b.cpu.L = 0
		}
	case 0xFE:
		if pipedConsole() {
			// status-only poll: report quiet console — see pipedConsole
			b.cpu.A = 0
			b.cpu.L = 0
			return
		}
		if _, ok := b.pollChar(); ok {
			b.cpu.A = 0xFF
			b.cpu.L = 0xFF
		} else {
			b.cpu.A = 0
			b.cpu.L = 0
		}
	default:
		consoleWrite(string([]byte{e}))
	}
}

// pipedConsole reports that stdin is a pipe or file (validation harness,
// scripted runs) rather than a terminal. Status-only polls (fn 11, fn 6
// 0xFE, BIOS CONST) then report "no key pressed": on real hardware a
// scripted run's user isn't typing, but a pipe always has the next line
// queued, so honest polling makes programs eat queued input as break
// checks (MBASIC swallowing the 'S' of SYSTEM mid-RUN) or abort listings
// (DDT cancelling a dump because a "key" was down). Blocking reads
// (fn 1, fn 10, fn 6 0xFF) still consume the pipe normally.
func pipedConsole() bool {
	return globalInputRouter == nil && !term.IsTerminal(int(os.Stdin.Fd()))
}

// fn7 (CP/M 2.2): Get I/O Byte — returns the current IOBYTE at 0x0003.
func (b *BDOS) fnGetIOByte() {
	v := b.mem.Read(0x0003)
	b.cpu.A = v
	b.cpu.L = v
}

// fn8 (CP/M 2.2): Set I/O Byte — writes E to the IOBYTE at 0x0003.
func (b *BDOS) fnSetIOByte() { b.mem.Write(0x0003, b.cpu.E) }

// fn7 (CP/M 3): Auxiliary Input Status — return 0xFF if a character is
// available on the auxiliary input device, 0 otherwise. Amber has no
// auxiliary input source, so always report "no char available".
func (b *BDOS) fnAuxInputStatus() { b.setReturnByte(0) }

// fn8 (CP/M 3): Auxiliary Output Status — return 0xFF if the auxiliary
// output device is ready to accept a character, 0 otherwise. Amber's
// aux output is a discard sink, so always report "ready".
func (b *BDOS) fnAuxOutputStatus() { b.setReturnByte(0xFF) }

// fn9: Print String — outputs $-terminated string at DE.
func (b *BDOS) fnPrintString() {
	addr := b.cpu.DE()
	for {
		ch := b.mem.Read(addr)
		if ch == '$' {
			break
		}
		consoleWrite(string([]byte{ch}))
		addr++
	}
}

// fn10: Read Console Buffer — DE → [max][len][chars...]
func (b *BDOS) fnReadConsoleBuffer() {
	addr := b.cpu.DE()
	maxLen := int(b.mem.Read(addr))
	if maxLen == 0 {
		return
	}
	line := b.readLine(maxLen)
	b.mem.Write(addr+1, byte(len(line)))
	for i, ch := range line {
		b.mem.Write(addr+uint16(2+i), ch)
	}
}

// fn11: Get Console Status — A = 0xFF if a console char is ready, else 0.
// Per §5.2: "the value 0FFH is returned in register A. Otherwise a 00H
// value is returned."
func (b *BDOS) fnGetConsoleStatus() {
	if pipedConsole() {
		b.cpu.A = 0
		b.cpu.L = 0
		return
	}
	if _, ok := b.pollChar(); ok {
		b.cpu.A = 0xFF
		b.cpu.L = 0xFF
	} else {
		b.cpu.A = 0
		b.cpu.L = 0
	}
}

// fn12: Return Version Number. The byte to return lives on the active
// personality so there's one source of truth.
func (b *BDOS) fnReturnVersion() {
	v := uint16(b.personality.Version)
	b.cpu.SetHL(v)
	b.cpu.A = byte(v)
	b.cpu.L = byte(v)
}

// ----- terminal helpers -----

var pendingChar byte
var hasPending bool

// stdinEOF is set when stdin closes.
var stdinEOF bool

// readChar reads one raw character from stdin, blocking until available.
func (b *BDOS) readChar() byte {
	if hasPending {
		hasPending = false
		return pendingChar
	}
	if globalInputRouter != nil {
		return globalInputRouter.NextByte()
	}
	return rawReadByte()
}

// pollChar checks if a character is available without blocking.
// If a byte is available via the InputRouter it is saved in hasPending so
// that the next readChar call can return it — the byte must NOT be discarded
// here, otherwise BIOS CONST consumes the char before BIOS CONIN can read it.
func (b *BDOS) pollChar() (byte, bool) {
	if hasPending {
		return pendingChar, true
	}
	if globalInputRouter != nil {
		ch, ok := globalInputRouter.PollByte()
		if ok {
			pendingChar = ch
			hasPending = true
			return ch, true
		}
		return 0, false
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		ch, ok, _ := pollStdinByte()
		if !ok {
			return 0, false
		}
		pendingChar = ch
		hasPending = true
		return ch, true
	}
	return 0, false
}

// Pipe-mode stdin runs through a single reader goroutine feeding a
// channel, so pollChar can check for data WITHOUT blocking. fn 6 0xFF
// is a non-blocking poll on real CP/M; reading os.Stdin directly there
// parked the emulator inside the BDOS trap whenever the pipe was empty
// but still open (found live via -debug-socket: Ladder stuck at the
// trap with BC=0006 DE=00FF).
var (
	pipeOnce sync.Once
	pipeCh   chan byte
)

func startPipeReader() {
	pipeCh = make(chan byte)
	go func() {
		buf := [1]byte{}
		prev := byte(0)
		for {
			n, err := os.Stdin.Read(buf[:])
			if n == 0 || err != nil {
				close(pipeCh)
				return
			}
			b := buf[0]
			// Collapse CRLF → CR at the source: a real CP/M keyboard
			// sends only CR for Enter. Without this, raw CONIN/fn 1
			// readers (LADCONF reads the keyboard via BIOS CONIN) see
			// the '\n' of piped CRLF as a stray keystroke — beep,
			// re-prompt, exit. A bare '\n' (no preceding '\r') still
			// passes through for callers piping unix line ends.
			if b == '\n' && prev == '\r' {
				prev = 0
				continue
			}
			prev = b
			pipeCh <- b
		}
	}()
}

// readStdinByte reads exactly one byte of piped stdin (blocking).
// Returns false on EOF. Shared by pollChar and readLineClassic so a
// single source of truth feeds every consumer.
func readStdinByte() (byte, bool) {
	pipeOnce.Do(startPipeReader)
	b, ok := <-pipeCh
	if !ok {
		stdinEOF = true
		return 0, false
	}
	return b, true
}

// pollStdinByte is the non-blocking variant for fn 6 0xFF-style polls.
// Reports (0, false, false) when the pipe is open but has no byte ready.
func pollStdinByte() (b byte, ok bool, eof bool) {
	pipeOnce.Do(startPipeReader)
	select {
	case b, open := <-pipeCh:
		if !open {
			stdinEOF = true
			return 0, false, true
		}
		return b, true, false
	default:
		return 0, false, false
	}
}

// readLine reads a line with basic editing support (backspace, Ctrl-C, Ctrl-X).
func (b *BDOS) readLine(maxLen int) []byte {
	if globalInputRouter == nil {
		return b.readLineClassic(maxLen)
	}

	var buf []byte
	for {
		ch := globalInputRouter.NextByte()
		switch ch {
		case '\r', '\n':
			consoleWrite("\r\n")
			return buf
		case 0x08, 0x7F: // backspace
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				consoleWrite("\b \b")
			}
		case 0x03: // Ctrl-C
			consoleWrite("^C\r\n")
			return nil
		case 0x18: // Ctrl-X: erase line
			for range buf {
				consoleWrite("\b \b")
			}
			buf = buf[:0]
		default:
			if ch >= 0x20 && len(buf) < maxLen {
				buf = append(buf, ch)
				outWriteByte(ch)
			}
		}
	}
}

// swallowLF is set when the previous line ended at '\r' so the partner
// '\n' of CRLF-piped input doesn't read as a phantom empty line. fn 10
// consumers (DDT, MBASIC) read every line and can't skip empties the way
// the CCP does.
var swallowLF bool

// readLineClassic is the original non-goroutine readLine for non-TTY/pipe input.
func (b *BDOS) readLineClassic(maxLen int) []byte {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		// A byte stashed by pollChar (fn 6/11 console status) belongs to
		// this line — drain it first or status-polling programs lose the
		// first character of their next input line.
		next := func() (byte, bool) {
			if hasPending {
				hasPending = false
				return pendingChar, true
			}
			return readStdinByte()
		}
		var line []byte
		for {
			ch, ok := next()
			if !ok {
				swallowLF = false
				break
			}
			if ch == '\n' {
				if swallowLF && len(line) == 0 {
					swallowLF = false
					continue
				}
				swallowLF = false
				break
			}
			if ch == '\r' {
				swallowLF = true
				break
			}
			swallowLF = false
			if len(line) < maxLen {
				line = append(line, ch)
				outWriteByte(ch) // fn 10 echoes as it reads, like real CP/M
			}
		}
		consoleWrite("\r\n")
		return line
	}

	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err == nil {
		defer term.Restore(int(os.Stdin.Fd()), oldState)
	}

	var buf []byte
	for {
		ch := rawReadByte()
		switch ch {
		case '\r', '\n':
			consoleWrite("\r\n")
			return buf
		case 0x08, 0x7F:
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				consoleWrite("\b \b")
			}
		case 0x03:
			consoleWrite("^C\r\n")
			return nil
		case 0x18:
			for range buf {
				consoleWrite("\b \b")
			}
			buf = buf[:0]
		default:
			if ch >= 0x20 && len(buf) < maxLen {
				buf = append(buf, ch)
				outWriteByte(ch)
			}
		}
	}
}

func rawReadByte() byte {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		// Pipe mode: all stdin flows through the reader goroutine —
		// a direct os.Stdin.Read here would race it for bytes.
		b, _ := readStdinByte()
		return b // 0 at EOF, matching the old short-read behaviour
	}
	buf := [1]byte{}
	os.Stdin.Read(buf[:])
	return buf[0]
}

// Osborne 1 block-graphics characters (codes 0x00–0x1F in ESC g mode).
//
// Glyphs verified against the real character-generator ROM
// (reference/Osborne-1/occ-7a3007-00-reva.rom, sourced from
// https://archive.org/details/osborne-1-roms). The dump's two 2048-byte
// halves are identical and hash to CRC32 0x6c1eab0d, matching MAME's
// known-good hash for "7a3007-00.ud15" (src/mame/osborne/osborne1.cpp),
// confirming it's the genuine Osborne 1 52-column character ROM — the
// ROM reference/Osborne-1/README.md previously noted as unavailable.
//
// Each glyph is an 8×10 pixel bitmap at ROM address (row<<7)|(code&0x7f)
// (MAME's draw_rows addressing; verified by decoding 'A'/'B'/'0' and
// confirming clean, recognizable letterforms before trusting the
// graphics range). Table entries below are the closest single Unicode
// block/box-drawing glyph to each decoded bitmap — still approximations
// (no Unicode glyph tiles a 8×10 cell exactly the way the ROM bitmap
// does), but now checked against real pixel data rather than guessed.
// 0x13/0x1D keep their previous ¼/½ assignments, which came from an
// explicit citation in the Osborne 1 Technical Manual §5.5 rather than
// pixel-shape matching.
var osborneGraphics = [...]rune{
	0x00: '□', // hollow box outline (border on, interior off)
	0x01: '▌', // left half block (full-height left 4 cols)
	0x02: '▞', // quadrant upper-right + lower-left
	0x03: '▟', // quadrant upper-right + lower-left + lower-right
	0x04: '▐', // right half block (full-height right 4 cols)
	0x05: '▜', // quadrant upper-left + upper-right + lower-right
	0x06: '▖', // quadrant lower-left only
	0x07: '▗', // quadrant lower-right only
	0x08: '◣', // lower-left filled triangle
	0x09: '├', // full-height vertical + right branch (mid rows)
	0x0A: '◢', // lower-right filled triangle
	0x0B: '│', // vertical line (full height, centered)
	0x0C: '┼', // cross (full-width mid bar + full-height stem)
	0x0D: '●', // filled diamond/hexagon blob, not a single dot
	0x0E: '▚', // quadrant upper-left + lower-right (diagonal block)
	0x0F: '┬', // T pointing down (full-width top bar + lower stem)
	0x10: '▄', // lower-biased partial fill; no exact box-drawing match
	0x11: '▛', // quadrant upper-left + upper-right + lower-left
	0x12: '▘', // quadrant upper-left only
	0x13: '¼', // explicitly "1/4" in the Osborne manual
	0x14: '▝', // quadrant upper-right only
	0x15: '◥', // upper-right filled triangle
	0x16: '█', // solid full block (all 8×10 pixels on)
	0x17: '▀', // upper half block (full-width top 5 rows)
	0x18: '▄', // lower half block (full-width bottom 5 rows)
	0x19: '◤', // upper-left filled triangle
	0x1A: '▙', // quadrant upper-left + lower-left + lower-right
	0x1B: '━', // heavy horizontal mid-band (rows 3-6)
	0x1C: '├', // vertical stub (rows 0-6) + right branch (mid rows)
	0x1D: '½', // explicitly "1/2" in the Osborne manual
	0x1E: '┴', // T pointing up (stem above + full-width bar)
	0x1F: '┴', // T pointing up, asymmetric bar; no exact box-drawing match
}

// ADM-3A → ANSI output translation state machine.
// Sequences handled:
//
//	0x0B (^K)          → ESC[A           (cursor up — TeleVideo set, TM p.65)
//	0x0C (^L)          → ESC[C           (cursor right)
//	0x16 (^V)          → ESC[2;1H        (Osborne 1 cursor home → CP/M viewport top)
//	0x1A (^Z)          → ESC[2J ESC[2;1H (clear screen + home)
//	0x1E (^^)          → ESC[1;1H        (home)
//	0x7F               → ▒               (Osborne charset: halftone block, os1vid80.rom char 0x7F)
//	ESC )              → ESC[2m          (half intensity / dim on)
//	ESC (              → ESC[22m         (normal intensity)
//	ESC 1              → ESC[4m          (underline on)
//	ESC L              → ESC[4m          (underline start — TeleVideo name)
//	ESC m / ESC M      → ESC[24m         (underline off)
//	ESC g              → enter graphics mode (chars 0x01–0x1A → block glyphs)
//	ESC G              → exit  graphics mode
//	ESC = row col      → ESC[r+1;c+1H    (cursor position, 0-based raw bytes)
//	ESC S row col      → consumed        (hardware window scroll — no viewport equivalent)
//	ESC Q / W          → ESC[@ / ESC[P   (insert / delete character)
//	ESC E / R          → ESC[L / ESC[M   (insert / delete line)
//	ESC T              → ESC[K           (clear to end of line)
//	ESC # / ESC "      → consumed        (keyboard lock / unlock)
//
// Deliberately NOT translated: ESC [ (TeleVideo "home") — VT/ANSI-build
// period software (the Ladder VT180 build) emits real CSI sequences on
// the osborne profiles and relies on passthrough.
var (
	outCursorRow byte
	outState     int  // 0=normal 1=ESC 2=ESC= row 3=ESC= col 4=ESC S row 5=ESC S col
	outGraphics  bool // true while between ESC g … ESC G
	outCol       int  // virtual cursor column (0-based) for auto-wrap
	outColumns   int  // configured screen width (0 = no wrap)
)

// SetScreenColumns sets the virtual screen width used for auto-wrap.
// Programs writing past the configured edge get an injected CR+LF so the
// Osborne 1's wrap behavior is preserved on wider host terminals.
// Pass 0 to disable wrapping.
func SetScreenColumns(cols int) { outColumns = cols }

// ResetConsoleOutput resets the output translation state machine.
// Must be called at the start of each program run to prevent state
// leaking from one program to the next (e.g. ESC g left on by AUTOST).
// If the console sink has its own parser state (the ui.Viewport's CSI
// machine), reset that too — a program exiting mid-escape-sequence
// would otherwise leave the sink eating the next program's output as
// sequence parameters.
func ResetConsoleOutput() {
	outCursorRow = 0
	outState = 0
	outGraphics = false
	outCol = 0
	if r, ok := consoleSink.(interface{ Reset() }); ok {
		r.Reset()
	}
}

// osborneLogicalCols is the Osborne 1's video memory logical width per row.
// The display window shows the first outColumns chars; the remainder
// (e.g. cols 80-127 on a ScreenPak) is stored in RAM but off-screen.
// At col 128 the hardware wraps to the next logical row.
const osborneLogicalCols = 128

// emitChar writes a single visible character while tracking the virtual
// cursor column. Characters past the configured screen width but before
// the logical-row edge (128) are silently dropped — matching real
// Osborne 1 behavior. At the logical edge, auto-wrap so programs that
// write 128 chars per row without explicit CR+LF advance correctly.
func emitChar(s string) {
	if outColumns > 0 && outCol >= outColumns {
		outCol++
		if outCol >= osborneLogicalCols {
			outWrite("\r\n")
			outCol = 0
		}
		return
	}
	outWrite(s)
	outCol++
}

// consoleWrite outputs a character or string to the terminal, handling raw/cooked mode.
// In raw mode (InputRouter active): CR is passed through, LF → CR+LF, and
// Osborne 1 ADM-3A escape sequences are translated to ANSI equivalents.
// In cooked mode: suppress bare CR (terminal converts LF to CR+LF automatically).
func consoleWrite(s string) {
	if globalInputRouter != nil {
		for i := 0; i < len(s); i++ {
			ch := s[i]
			switch outState {
			case 1: // saw ESC — dispatch on next byte
				outState = 0
				switch ch {
				case ')':
					outWrite("\x1b[2m") // half intensity on
				case '(':
					outWrite("\x1b[22m") // normal intensity
				case '1', 'L':
					outWrite("\x1b[4m") // underline on
				case 'm', 'M':
					outWrite("\x1b[24m") // underline off
				case 'g':
					outGraphics = true
				case 'G':
					outGraphics = false
				case '=':
					outState = 2 // cursor address: next byte is row
				case 'S':
					outState = 4 // screen (window) position: consume row+col
				case 'Q':
					outWrite("\x1b[@") // insert character
				case 'W':
					outWrite("\x1b[P") // delete character
				case 'E':
					outWrite("\x1b[L") // insert line
				case 'R':
					outWrite("\x1b[M") // delete line
				case 'T':
					outWrite("\x1b[K") // clear to end of line
				case '#', '"':
					// keyboard lock / unlock — no host equivalent
				default:
					outWritef("\x1b%c", ch)
				}
			case 2: // ESC '=' seen — waiting for row byte
				outCursorRow = ch
				outState = 3
			case 3: // waiting for col byte
				outState = 0
				// ADM-3A ESC=: both bytes are offset by +32. Subtract the
				// bias before emitting 1-based ANSI CUP so the viewport (or
				// raw terminal) sees program-intended display coordinates.
				row := int(outCursorRow) - 32
				col := int(ch) - 32
				outWritef("\x1b[%d;%dH", row+1, col+1)
				outCol = col
			case 4: // ESC S row — consumed (hardware window scroll)
				outState = 5
			case 5: // ESC S col — consumed
				outState = 0
			default: // normal output
				if ch == 0x1b {
					outState = 1
				} else if outGraphics && ch <= 0x1F {
					emitChar(string(osborneGraphics[ch]))
				} else if ch == 0x1a { // ^Z = ADM-3A clear screen + home
					outWrite("\x1b[2J\x1b[1;1H")
					outCol = 0
				} else if ch == 0x16 || ch == 0x1e { // ^V / ^^ = cursor home
					outWrite("\x1b[1;1H")
					outCol = 0
				} else if ch == 0x0b { // ^K = cursor up (TeleVideo)
					outWrite("\x1b[A")
				} else if ch == 0x0c { // ^L = cursor right (TeleVideo)
					outWrite("\x1b[C")
					outCol++
				} else if ch == 0x7f {
					// Osborne charset 0x7F is a halftone block
					// (os1vid80.rom char 127), not DEL — the DIAG screen
					// pattern is painted entirely with it.
					emitChar("▒")
				} else if ch == '\r' {
					outWrite("\r")
					outCol = 0
				} else if ch == '\n' {
					outWrite("\r\n")
					outCol = 0
				} else if ch < 0x20 {
					// other control chars pass through without column tracking
					outWriteByte(ch)
				} else {
					emitChar(string([]byte{ch}))
				}
			}
		}
		return
	}
	// Cooked mode: suppress bare CR
	for i := 0; i < len(s); i++ {
		if s[i] != '\r' {
			outWriteByte(s[i])
		}
	}
}
