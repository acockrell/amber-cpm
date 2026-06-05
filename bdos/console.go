package bdos

import (
	"bufio"
	"fmt"
	"os"

	"golang.org/x/term"
)

// consoleFns handles BDOS functions 0–12 (console I/O).

var stdinReader = bufio.NewReader(os.Stdin)

// fn0: System Reset — warm boot; handled by caller via warm boot trap.
// Called here only if reached via BDOS fn 0 directly (should not normally happen).
func (b *BDOS) fnSysReset() {
	b.warmBoot()
}

// fn1: Console Input — waits for a keypress, echoes it, returns char in A.
func (b *BDOS) fnConsoleInput() {
	ch := b.readChar()
	if ch == '\r' {
		ch = '\n'
		fmt.Print("\r\n")
	} else {
		fmt.Printf("%c", ch)
	}
	b.cpu.A = ch
	b.cpu.L = ch
}

// fn2: Console Output — outputs char in E.
func (b *BDOS) fnConsoleOutput() {
	ch := b.cpu.E
	if ch == '\r' {
		return // suppress bare CR; CP/M programs send CR+LF
	}
	fmt.Printf("%c", ch)
}

// fn3: Auxiliary Input — returns 0x1A (EOF) as stub.
func (b *BDOS) fnAuxInput() {
	b.cpu.A = 0x1A
	b.cpu.L = 0x1A
}

// fn4: Auxiliary Output — discards.
func (b *BDOS) fnAuxOutput() {}

// fn5: Printer Output — discards.
func (b *BDOS) fnPrinterOutput() {}

// fn6: Direct Console I/O
//   - E=0xFF: if char available, return it in A (high bit clear); else return 0
//   - E=0xFE: return 0xFF if char ready, 0 if not (CP/M 3)
//   - E=other: output char in E
func (b *BDOS) fnDirectConsoleIO() {
	e := b.cpu.E
	switch e {
	case 0xFF:
		if ch, ok := b.pollChar(); ok {
			b.cpu.A = ch
			b.cpu.L = ch
		} else {
			b.cpu.A = 0
			b.cpu.L = 0
		}
	case 0xFE:
		if _, ok := b.pollChar(); ok {
			b.cpu.A = 0xFF
			b.cpu.L = 0xFF
		} else {
			b.cpu.A = 0
			b.cpu.L = 0
		}
	default:
		if e != '\r' {
			fmt.Printf("%c", e)
		}
	}
}

// fn7: Get I/O Byte — returns 0.
func (b *BDOS) fnGetIOByte() {
	b.cpu.A = 0
	b.cpu.L = 0
}

// fn8: Set I/O Byte — ignored.
func (b *BDOS) fnSetIOByte() {}

// fn9: Print String — outputs null/$-terminated string at DE.
func (b *BDOS) fnPrintString() {
	addr := b.cpu.DE()
	for {
		ch := b.mem.Read(addr)
		if ch == '$' {
			break
		}
		if ch != '\r' {
			fmt.Printf("%c", ch)
		}
		addr++
	}
}

// fn10: Read Console Buffer
// DE → [max][len][chars...]
// Reads a line of input (with basic editing) into the buffer.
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

// fn11: Get Console Status — returns 1 if char available, 0 otherwise.
func (b *BDOS) fnGetConsoleStatus() {
	if _, ok := b.pollChar(); ok {
		b.cpu.A = 1
		b.cpu.L = 1
	} else {
		b.cpu.A = 0
		b.cpu.L = 0
	}
}

// fn12: Return Version Number — CP/M 3.0 = 0x0031.
func (b *BDOS) fnReturnVersion() {
	b.cpu.SetHL(0x0031) // 3.1 — standard CP/M Plus version report
	b.cpu.A = 0x31
	b.cpu.L = 0x31
}

// ----- terminal helpers -----

// pendingChar holds a character peeked via pollChar.
var pendingChar byte
var hasPending bool

// readChar reads one raw character from stdin, blocking until available.
func (b *BDOS) readChar() byte {
	if hasPending {
		hasPending = false
		return pendingChar
	}
	return rawReadByte()
}

// pollChar checks if a character is available without blocking.
// On non-TTY stdin (pipes, redirected input) it falls through to buffered read.
func (b *BDOS) pollChar() (byte, bool) {
	if hasPending {
		return pendingChar, true
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		// Stdin is a pipe or file — use buffered reader
		ch, err := stdinReader.ReadByte()
		if err != nil {
			return 0, false
		}
		pendingChar = ch
		hasPending = true
		return ch, true
	}
	// For a real TTY we can't poll without raw mode; return not ready.
	return 0, false
}

// EOFError is returned (via panic recovered in ReadConsoleLine) when stdin closes.
var stdinEOF bool

// readLine reads a line of up to maxLen characters with basic editing support.
// Handles backspace and CR/LF. Echoes input.
func (b *BDOS) readLine(maxLen int) []byte {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		line, err := stdinReader.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			line = line[:len(line)-1]
		}
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if len(line) > maxLen {
			line = line[:maxLen]
		}
		if err != nil { // io.EOF or other error
			stdinEOF = true
		}
		fmt.Printf("\r\n")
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
			fmt.Print("\r\n")
			return buf
		case 0x08, 0x7F: // backspace / DEL
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				fmt.Print("\b \b")
			}
		case 0x03: // Ctrl-C
			fmt.Print("^C\r\n")
			return nil
		case 0x18: // Ctrl-X: erase line
			for range buf {
				fmt.Print("\b \b")
			}
			buf = buf[:0]
		default:
			if ch >= 0x20 && len(buf) < maxLen {
				buf = append(buf, ch)
				fmt.Printf("%c", ch)
			}
		}
	}
}

func rawReadByte() byte {
	buf := [1]byte{}
	os.Stdin.Read(buf[:])
	return buf[0]
}
