package hw

import (
	"github.com/acockrell/amber-cpm/memory"
	z80pkg "github.com/acockrell/amber-z80"
)

// IRQTick delivers the Osborne's periodic maskable interrupt: the real
// machine raises one per video frame, 60 Hz, synchronized to the AC
// line (Tech Manual p.73; the ROM runs IM 2 with I=0xEF and services
// keyboard scan + a tick counter in its ISR — docs/osborne1-hardware.md).
//
// amber is HLE — no ROM ISR is resident — so the tick only matters to
// programs that install their own handler and EI. CPU.INT self-gates on
// IFF1, and Tick adds one more guard: it never fires unless the program
// shows evidence of a real handler (IM 2 selected, or code present at
// the IM 0/1 target 0x0038). Without that, a program doing a gratuitous
// EI would take an interrupt into zeroed memory and NOP-slide through
// the FCB area.
//
// Known deviation: amber-z80's IM 2 reads the vector from (I<<8)|0xFF,
// while the real Osborne supplies 0xF8 (handler pointer at 0xEFF8).
// Programs that fill their vector page uniformly — the common pattern —
// are unaffected.
type IRQTick struct {
	cpu      *z80pkg.CPU
	mem      *memory.Memory
	interval uint64 // CPU cycles between interrupts
	next     uint64
}

// NewIRQTick builds a ticker firing every cpuHz/rateHz cycles.
func NewIRQTick(cpu *z80pkg.CPU, mem *memory.Memory, cpuHz float64, rateHz float64) *IRQTick {
	if cpuHz <= 0 || rateHz <= 0 {
		return nil
	}
	interval := uint64(cpuHz / rateHz)
	return &IRQTick{cpu: cpu, mem: mem, interval: interval, next: interval}
}

// Tick delivers an interrupt when a period has elapsed. cycles is the
// caller's accumulated T-state count (Step() returns per-instruction
// cycles; the CPU does not accumulate them itself). Call from the
// emulation loop; cheap when idle.
func (t *IRQTick) Tick(cycles uint64) {
	if cycles < t.next {
		return
	}
	t.next = cycles + t.interval
	if !t.cpu.IFF1 {
		return
	}
	if t.cpu.IM != 2 && t.mem.Read(0x0038) == 0 {
		return // EI without a visible handler — don't run zeroed memory
	}
	t.cpu.INT()
}
