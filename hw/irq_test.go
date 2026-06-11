package hw

import (
	"testing"

	"github.com/acockrell/amber-cpm/memory"
	z80pkg "github.com/acockrell/amber-z80"
)

// run executes the program at 0x0100 for n instructions with the ticker.
func runWithTick(t *testing.T, prog []byte, n int) (*z80pkg.CPU, *memory.Memory) {
	t.Helper()
	mem := memory.New()
	cpu := z80pkg.New(mem)
	mem.Load(0x0100, prog)
	cpu.SP = 0xF000
	cpu.PC = 0x0100
	tick := NewIRQTick(cpu, mem, 4_000_000, 60)
	var cycles uint64
	for i := 0; i < n && !cpu.Halted; i++ {
		tick.Tick(cycles)
		cycles += uint64(cpu.Step())
	}
	return cpu, mem
}

// TestIM1TickRunsInstalledHandler: handler at 0x0038 increments a
// counter; the main program spins with EI. Counter must advance.
func TestIM1TickRunsInstalledHandler(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)
	// 0x0038: LD HL,0x4000 ; INC (HL) ; EI ; RET
	mem.Load(0x0038, []byte{0x21, 0x00, 0x40, 0x34, 0xFB, 0xC9})
	// 0x0100: EI ; loop: JP loop
	mem.Load(0x0100, []byte{0xFB, 0xC3, 0x01, 0x01})
	cpu.SP = 0xF000
	cpu.PC = 0x0100
	tick := NewIRQTick(cpu, mem, 4_000_000, 60)
	var cycles uint64
	for i := 0; i < 600_000; i++ {
		tick.Tick(cycles)
		cycles += uint64(cpu.Step())
	}
	if got := mem.Read(0x4000); got == 0 {
		t.Fatal("IM 1 handler never ran — no interrupts delivered")
	}
	// ~600k instructions of JP ≈ 6M cycles ≈ 1.5 emulated seconds ≈
	// 90 ticks. Anything in the dozens proves a periodic rate.
	if got := mem.Read(0x4000); got < 10 {
		t.Errorf("only %d ticks — period far off 60 Hz", got)
	}
}

// TestNoTickWithoutHandler: EI alone must not interrupt into zeroed
// memory (0x0038 empty, IM 0).
func TestNoTickWithoutHandler(t *testing.T) {
	// 0x0100: EI ; loop: JP loop — PC must stay in the loop forever.
	cpu, _ := runWithTick(t, []byte{0xFB, 0xC3, 0x01, 0x01}, 400_000)
	if cpu.PC < 0x0100 || cpu.PC > 0x0104 {
		t.Errorf("PC escaped the loop to %04X — tick fired without a handler", cpu.PC)
	}
}

// TestNoTickWithoutEI: a DI program never sees an interrupt even with a
// handler installed.
func TestNoTickWithoutEI(t *testing.T) {
	mem := memory.New()
	cpu := z80pkg.New(mem)
	mem.Load(0x0038, []byte{0x76}) // HALT — would be visible if reached
	mem.Load(0x0100, []byte{0xF3, 0xC3, 0x01, 0x01})
	cpu.SP = 0xF000
	cpu.PC = 0x0100
	tick := NewIRQTick(cpu, mem, 4_000_000, 60)
	var cycles uint64
	for i := 0; i < 400_000 && !cpu.Halted; i++ {
		tick.Tick(cycles)
		cycles += uint64(cpu.Step())
	}
	if cpu.Halted {
		t.Error("interrupt delivered despite DI")
	}
}
