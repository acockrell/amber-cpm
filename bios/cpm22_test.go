package bios

import (
	"testing"

	"github.com/acockrell/amber-cpm/memory"
	z80pkg "github.com/acockrell/amber-z80"
)

// TestCPM22ConsoleRouting confirms the CP/M 2.2 BIOS dispatcher routes
// console traffic (CONOUT in C, CONIN, CONST) through the supplied
// Handlers, and that LIST/PUNCH discard cleanly. Disk handlers stay
// stubbed until Phase 3.5.
func TestCPM22ConsoleRouting(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)

	var conoutSeen []byte
	conin := byte('Q')
	constReady := byte(0xFF)

	h := Handlers{
		CONOUT: func(ch byte) { conoutSeen = append(conoutSeen, ch) },
		CONIN:  func() byte { return conin },
		CONST:  func() byte { return constReady },
	}

	NewCPM22().Dispatch(cpu, h)

	// CONOUT takes its character from C.
	cpu.C = 'A'
	cpu.Out(uint16(PortCONOUT), cpu.C)
	cpu.C = 'B'
	cpu.Out(uint16(PortCONOUT), cpu.C)
	if string(conoutSeen) != "AB" {
		t.Errorf("CONOUT routing: got %q, want %q", conoutSeen, "AB")
	}

	// CONIN should return what the handler returns.
	if got := cpu.In(uint16(PortCONIN)); got != conin {
		t.Errorf("CONIN: got %#02x, want %#02x", got, conin)
	}

	// CONST should pass through the handler's status byte.
	if got := cpu.In(uint16(PortCONST)); got != constReady {
		t.Errorf("CONST: got %#02x, want %#02x", got, constReady)
	}

	// LIST and PUNCH must not crash with no handler.
	cpu.Out(uint16(PortLIST), 'x')
	cpu.Out(uint16(PortAUXOUT), 'y')

	// READER returns EOF.
	if got := cpu.In(uint16(PortAUXIN)); got != 0x1A {
		t.Errorf("AUXIN: got %#02x, want 0x1A (EOF)", got)
	}

	// LISTST reports ready.
	if got := cpu.In(uint16(PortLISTST)); got != 0xFF {
		t.Errorf("LISTST: got %#02x, want 0xFF", got)
	}
}

// TestCPM22NilConsoleHandlersSafe confirms the dispatcher doesn't panic
// when the caller supplies no console handlers — useful for the early
// stages of boot before the routers are attached.
func TestCPM22NilConsoleHandlersSafe(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)
	NewCPM22().Dispatch(cpu, Handlers{})

	// None of these should panic.
	cpu.C = 'Z'
	cpu.Out(uint16(PortCONOUT), cpu.C)
	if got := cpu.In(uint16(PortCONIN)); got != 0x1A {
		t.Errorf("CONIN with no handler: got %#02x, want 0x1A", got)
	}
	if got := cpu.In(uint16(PortCONST)); got != 0 {
		t.Errorf("CONST with no handler: got %#02x, want 0", got)
	}
}
