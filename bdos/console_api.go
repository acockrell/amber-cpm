package bdos

import (
	"os"

	"golang.org/x/term"
)

// ConsoleStatus returns 0xFF if a character is available, 0 otherwise.
// Used by BIOS CONST handler. Reports quiet when stdin is a pipe — see
// pipedConsole.
func (b *BDOS) ConsoleStatus() byte {
	if pipedConsole() {
		return 0
	}
	if _, ok := b.pollChar(); ok {
		return 0xFF
	}
	return 0
}

// ConsoleIn reads and returns one character from the console (blocking).
// Used by BIOS CONIN handler.
func (b *BDOS) ConsoleIn() byte {
	return b.readChar()
}

// ConsoleOut outputs one character to the console.
// Used by BIOS CONOUT handler.
func (b *BDOS) ConsoleOut(ch byte) {
	consoleWrite(string([]byte{ch}))
}

// PollConsoleByte is a non-blocking poll of host console input for
// consumers outside the BDOS — the Osborne keyboard-matrix bus. It
// consumes the byte, so callers must only poll once they own the input
// stream (the bus activates on the first matrix read, which marks the
// running program as hardware-driven rather than BDOS-driven).
func PollConsoleByte() (byte, bool) {
	if hasPending {
		hasPending = false
		return pendingChar, true
	}
	if globalInputRouter != nil {
		return globalInputRouter.PollByte()
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		ch, ok, _ := pollStdinByte()
		return ch, ok
	}
	return 0, false
}

