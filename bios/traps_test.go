package bios

import (
	"testing"

	"github.com/acockrell/amber-cpm/memory"
	z80pkg "github.com/acockrell/amber-z80"
)

// TestZeroPageLayout pins the CP/M 2.2 zero-page contract: 0x0000 is a
// JP to the WBOOT entry, 0x0005 is a JP whose operand (the word at
// 0x0006) is the BDOS entry — programs read it to size the TPA, so it
// must be a plausible BDOS address, not trap opcode bytes.
func TestZeroPageLayout(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)
	InitWith(NewCPM3(), mem, cpu, Handlers{})

	checks := []struct {
		addr uint16
		want byte
		desc string
	}{
		{0x0000, 0xC3, "JP at 0x0000"},
		{0x0001, byte((AddrBIOSBase + 3) & 0xFF), "WBOOT lo"},
		{0x0002, byte((AddrBIOSBase + 3) >> 8), "WBOOT hi"},
		{0x0005, 0xC3, "JP at 0x0005"},
		{0x0006, byte(AddrBDOSEntry & 0xFF), "BDOS entry lo"},
		{0x0007, byte(AddrBDOSEntry >> 8), "BDOS entry hi"},
		{AddrBDOSEntry, 0xD3, "OUT at BDOS entry"},
		{AddrBDOSEntry + 1, PortBDOS, "BDOS port operand"},
		{AddrBDOSEntry + 2, 0xC9, "RET after OUT"},
	}
	for _, c := range checks {
		if got := mem.Read(c.addr); got != c.want {
			t.Errorf("%s: mem[0x%04X] = 0x%02X, want 0x%02X", c.desc, c.addr, got, c.want)
		}
	}

	// The word at 0x0006 must sit below the BIOS table and above the CCP
	// base assumed elsewhere (0xCA00) — a sane top-of-TPA for a 60K system.
	tpaTop := uint16(mem.Read(0x0006)) | uint16(mem.Read(0x0007))<<8
	if tpaTop <= 0xCA00 || tpaTop >= AddrBIOSBase {
		t.Errorf("TPA top from (0x0006) = 0x%04X, want within (0xCA00, 0x%04X)", tpaTop, AddrBIOSBase)
	}
}

// TestCall5AndDirectBDOSEntry runs real Z80 code through both BDOS entry
// styles: the classic CALL 5, and a direct CALL to the address read from
// (0x0006) — the path DDT-style programs use after sizing the TPA.
func TestCall5AndDirectBDOSEntry(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)

	calls := 0
	InitWith(NewCPM3(), mem, cpu, Handlers{
		BDOS: func() { calls++ },
	})

	// 0x0100: CALL 0x0005
	// 0x0103: LD HL,(0x0006)
	// 0x0106: LD (0x0200),HL   ; stage indirect target
	// 0x0109: CALL (staged)    ; patched below once HL is known statically
	// Simpler: assemble the indirect call by writing CALL AddrBDOSEntry
	// directly — the test above already pins that (0x0006) == AddrBDOSEntry.
	prog := []byte{
		0xCD, 0x05, 0x00, // CALL 0x0005
		0xCD, byte(AddrBDOSEntry & 0xFF), byte(AddrBDOSEntry >> 8), // CALL (0x0006) target
		0x76, // HALT
	}
	mem.Load(0x0100, prog)
	cpu.SP = 0xF000
	cpu.PC = 0x0100
	for !cpu.Halted {
		cpu.Step()
	}

	if calls != 2 {
		t.Errorf("BDOS dispatch fired %d times, want 2 (CALL 5 + direct entry)", calls)
	}
	if cpu.PC != 0x0107 {
		t.Errorf("halted at PC=0x%04X, want 0x0107 (after HALT)", cpu.PC)
	}
}
