// Package debug provides a live-inspection socket for a running
// emulator: CPU registers, memory dumps, pause/single-step, PC sampling
// (spin-loop detection), and memory-access watch ranges.
//
// Enable with `amber -debug-socket /tmp/amber.sock`, then drive it with
// any line-oriented client:
//
//	nc -U /tmp/amber.sock
//	> regs
//	> pcsample 100000
//	> watch ef00 f000 r
//	> mem 0100 80
//
// Threading model: the emulator goroutine calls Controller.Gate() before
// every instruction (a single atomic load when the debugger is idle).
// All CPU/memory access runs as closures executed by the emulator
// goroutine inside Gate, so there are no data races and no locks on the
// hot path. Socket handlers enqueue requests and wait; if the emulator
// isn't stepping (blocked on console input, or sitting at the CCP
// prompt), the request times out with an explanatory error.
package debug

import (
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	z80pkg "github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// Controller mediates between socket handlers and the emulator goroutine.
type Controller struct {
	cpu *z80pkg.CPU
	mem *memory.Memory

	// attention > 0 switches Gate to the slow path. Standing
	// contributions: +1 while paused, +1 while a PC sample runs.
	// Transient: +1 per queued request.
	attention atomic.Int32

	reqCh chan *request

	// Emulator-goroutine-owned state (only touched inside Gate).
	paused   bool
	stepLeft int  // instructions to run before re-pausing
	sample   *pcSample
	steps    uint64 // total instructions gated since start

	// Watch counters are updated by memory hooks (emulator goroutine)
	// and read via requests, so they need no locking either.
	watches []*watchRange
}

type request struct {
	fn   func() string
	done chan string
}

type pcSample struct {
	left   int
	counts map[uint16]int
	done   chan map[uint16]int
}

type watchRange struct {
	lo, hi     uint16 // inclusive
	reads      bool
	writes     bool
	readCount  uint64
	writeCount uint64
	lastAddr   uint16
	lastPC     uint16 // PC at the time of the last hit (approximate)
	lastVal    byte   // last written value (writes only)
}

// NewController wires a controller to the CPU and memory. Call Install
// afterwards to attach the memory hooks.
func NewController(cpu *z80pkg.CPU, mem *memory.Memory) *Controller {
	return &Controller{
		cpu:   cpu,
		mem:   mem,
		reqCh: make(chan *request, 16),
	}
}

// Install attaches the memory debug hooks. Watch filtering happens in
// the hook; with no watches configured the hooks return immediately.
func (c *Controller) Install() {
	c.mem.SetDebugHooks(
		func(addr uint16) {
			for _, w := range c.watches {
				if w.reads && addr >= w.lo && addr <= w.hi {
					w.readCount++
					w.lastAddr = addr
					w.lastPC = c.cpu.PC
				}
			}
		},
		func(addr uint16, val byte) {
			for _, w := range c.watches {
				if w.writes && addr >= w.lo && addr <= w.hi {
					w.writeCount++
					w.lastAddr = addr
					w.lastPC = c.cpu.PC
					w.lastVal = val
				}
			}
		},
	)
}

// Gate is called by the emulator loop before every instruction.
// Fast path: one atomic load.
func (c *Controller) Gate() {
	if c.attention.Load() == 0 {
		c.steps++
		return
	}
	c.gateSlow()
}

func (c *Controller) gateSlow() {
	c.steps++
	if s := c.sample; s != nil {
		s.counts[c.cpu.PC]++
		s.left--
		if s.left <= 0 {
			s.done <- s.counts
			c.sample = nil
			c.attention.Add(-1)
		}
	}
	for {
		// Drain pending requests without blocking.
		select {
		case r := <-c.reqCh:
			r.done <- r.fn()
			c.attention.Add(-1)
			continue
		default:
		}
		if c.paused && c.stepLeft == 0 {
			// Blocked-paused: wait for the next request (resume/step
			// arrive as requests too).
			r := <-c.reqCh
			r.done <- r.fn()
			c.attention.Add(-1)
			continue
		}
		break
	}
	if c.stepLeft > 0 {
		c.stepLeft--
	}
}

// exec runs fn on the emulator goroutine and returns its result.
// Fails after timeout when the emulator isn't calling Gate (blocked on
// console input, halted, or no program running).
func (c *Controller) exec(fn func() string) (string, error) {
	r := &request{fn: fn, done: make(chan string, 1)}
	c.attention.Add(1)
	select {
	case c.reqCh <- r:
	default:
		c.attention.Add(-1)
		return "", fmt.Errorf("request queue full")
	}
	select {
	case out := <-r.done:
		return out, nil
	case <-time.After(2 * time.Second):
		return "", fmt.Errorf("emulator not stepping (blocked on console input, halted, or at the CCP prompt) — request still queued")
	}
}

// execRead runs fn on the emulator goroutine; if the emulator isn't
// stepping (parked in a blocking console read, or at the CCP prompt),
// it falls back to running fn directly on the handler goroutine. The
// fallback is unsynchronized — but a parked emulator isn't mutating CPU
// or memory, so for read-only inspection a possibly-torn value beats no
// answer. Mutating commands (pause/step/watch) never take this path.
func (c *Controller) execRead(fn func() string) (string, error) {
	out, err := c.exec(fn)
	if err == nil {
		return out, nil
	}
	return "(unsynchronized read — emulator not stepping, likely parked in a console read)\n" + fn(), nil
}

// ----- command implementations (each returns the response text) -----

func (c *Controller) cmdRegs() (string, error) {
	return c.execRead(func() string {
		z := c.cpu
		return fmt.Sprintf(
			"PC=%04X SP=%04X AF=%02X%02X BC=%02X%02X DE=%02X%02X HL=%02X%02X\n"+
				"IX=%04X IY=%04X I=%02X R=%02X IM=%d IFF1=%v IFF2=%v halted=%v\n"+
				"AF'=%02X%02X BC'=%02X%02X DE'=%02X%02X HL'=%02X%02X steps=%d paused=%v",
			z.PC, z.SP, z.A, z.F, z.B, z.C, z.D, z.E, z.H, z.L,
			z.IX, z.IY, z.I, z.R, z.IM, z.IFF1, z.IFF2, z.Halted,
			z.A_, z.F_, z.B_, z.C_, z.D_, z.E_, z.H_, z.L_, c.steps, c.paused)
	})
}

func (c *Controller) cmdMem(addr uint16, length int) (string, error) {
	if length <= 0 {
		length = 128
	}
	if length > 4096 {
		length = 4096
	}
	if int(addr)+length > 0x10000 {
		length = 0x10000 - int(addr)
	}
	return c.execRead(func() string {
		// Slice, not Read: a hooked Read would count the dump itself
		// against any read-watch covering the range.
		view := c.mem.Slice(addr, length)
		var sb strings.Builder
		for off := 0; off < length; off += 16 {
			n := 16
			if off+n > length {
				n = length - off
			}
			sb.WriteString(fmt.Sprintf("%04X ", addr+uint16(off)))
			ascii := make([]byte, 0, 16)
			for i := 0; i < n; i++ {
				v := view[off+i]
				sb.WriteString(fmt.Sprintf("%02X ", v))
				if v >= 0x20 && v < 0x7F {
					ascii = append(ascii, v)
				} else {
					ascii = append(ascii, '.')
				}
			}
			sb.WriteString(strings.Repeat("   ", 16-n))
			sb.WriteString(" |" + string(ascii) + "|")
			if off+16 < length {
				sb.WriteByte('\n')
			}
		}
		return sb.String()
	})
}

func (c *Controller) cmdPause() (string, error) {
	return c.exec(func() string {
		if c.paused {
			return fmt.Sprintf("already paused at PC=%04X", c.cpu.PC)
		}
		c.paused = true
		c.stepLeft = 0
		c.attention.Add(1) // standing attention while paused
		return fmt.Sprintf("paused at PC=%04X", c.cpu.PC)
	})
}

func (c *Controller) cmdResume() (string, error) {
	return c.exec(func() string {
		if !c.paused {
			return "not paused"
		}
		c.paused = false
		c.stepLeft = 0
		c.attention.Add(-1)
		return "resumed"
	})
}

func (c *Controller) cmdStep(n int) (string, error) {
	if n <= 0 {
		n = 1
	}
	return c.exec(func() string {
		if !c.paused {
			return "err: not paused — pause first"
		}
		c.stepLeft = n
		return fmt.Sprintf("stepping %d from PC=%04X", n, c.cpu.PC)
	})
}

// cmdPCSample records the PC of the next n gated instructions and
// returns the hottest addresses — the spin-loop detector.
func (c *Controller) cmdPCSample(n int) (string, error) {
	if n <= 0 {
		n = 100_000
	}
	if n > 50_000_000 {
		n = 50_000_000
	}
	done := make(chan map[uint16]int, 1)
	_, err := c.exec(func() string {
		if c.sample != nil {
			done <- nil
			return "err: sample already running"
		}
		if c.paused && c.stepLeft == 0 {
			done <- nil
			return "err: paused — resume first"
		}
		c.sample = &pcSample{left: n, counts: make(map[uint16]int), done: done}
		c.attention.Add(1)
		return "sampling"
	})
	if err != nil {
		return "", err
	}
	select {
	case counts := <-done:
		if counts == nil {
			return "", fmt.Errorf("sample not started (already running, or paused)")
		}
		return formatSample(counts, n), nil
	case <-time.After(60 * time.Second):
		return "", fmt.Errorf("sample timed out (emulator stopped stepping mid-sample)")
	}
}

func formatSample(counts map[uint16]int, total int) string {
	type hit struct {
		pc uint16
		n  int
	}
	hits := make([]hit, 0, len(counts))
	for pc, n := range counts {
		hits = append(hits, hit{pc, n})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].n > hits[j].n })
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d samples, %d distinct PCs; top:", total, len(hits))
	for i, h := range hits {
		if i >= 20 {
			break
		}
		fmt.Fprintf(&sb, "\n%04X %7d (%.1f%%)", h.pc, h.n, 100*float64(h.n)/float64(total))
	}
	return sb.String()
}

func (c *Controller) cmdWatch(lo, hi uint16, mode string) (string, error) {
	reads := strings.Contains(mode, "r")
	writes := strings.Contains(mode, "w")
	if !reads && !writes {
		reads, writes = true, true
	}
	return c.exec(func() string {
		c.watches = append(c.watches, &watchRange{lo: lo, hi: hi, reads: reads, writes: writes})
		return fmt.Sprintf("watch %d: %04X-%04X %s", len(c.watches)-1, lo, hi, mode)
	})
}

func (c *Controller) cmdWatches() (string, error) {
	return c.execRead(func() string {
		if len(c.watches) == 0 {
			return "no watches"
		}
		var sb strings.Builder
		for i, w := range c.watches {
			if i > 0 {
				sb.WriteByte('\n')
			}
			fmt.Fprintf(&sb, "%d: %04X-%04X reads=%d writes=%d last=%04X lastPC=%04X lastVal=%02X",
				i, w.lo, w.hi, w.readCount, w.writeCount, w.lastAddr, w.lastPC, w.lastVal)
		}
		return sb.String()
	})
}

func (c *Controller) cmdUnwatch() (string, error) {
	return c.exec(func() string {
		c.watches = nil
		return "watches cleared"
	})
}
