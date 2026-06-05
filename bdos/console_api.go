package bdos

// ConsoleStatus returns 0xFF if a character is available, 0 otherwise.
// Used by BIOS CONST handler.
func (b *BDOS) ConsoleStatus() byte {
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
	if ch != '\r' {
		b.cpu.E = ch
		b.fnConsoleOutput()
	}
}
