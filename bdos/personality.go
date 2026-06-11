package bdos

import (
	"fmt"
	"os"
)

// Handler is a single BDOS function entry. It reads parameters from b.cpu
// (typically C = function number, DE/E/B = arguments) and writes results
// back via setReturnByte / setReturnWord / direct register assignment.
type Handler func(*BDOS)

// Personality is a CP/M BDOS variant — the dispatch table for one
// language version of the BDOS API. A nil entry in Table means "fn is
// not defined in this personality"; Dispatch falls through to the
// sentinel (A=L=0xFF, HL=0xFFFF), matching the "function not available"
// convention that period software polls for.
//
// Personalities are built by NewCPM22 / NewCPM3 (one file each in this
// package). Handler bodies live in topic-grouped files (console.go,
// disk.go, file.go, cpm3.go); the personality builders only wire the
// table.
//
// See docs/bdos-architecture.md for the rationale and docs/bdos-cpm22.md
// / docs/bdos-cpm3.md for the canonical per-version function tables.
type Personality struct {
	Version byte   // fn 12 return: 0x22 or 0x31
	Name    string // "CP/M 2.2" or "CP/M 3"
	Table   [256]Handler
}

// notImplemented is the fallback for fn numbers absent from the active
// personality's dispatch table. Period software detects "not available"
// from the sentinel and either skips the call or shows a clean error.
//
// The sentinel value is personality-specific and load-bearing:
//
//   - Real DRI CP/M 2.2 BDOS bounds-checks the function number and
//     returns A=0, L=0, HL=0 for anything out of range. Software
//     fingerprints this: LADCONF (Yahoo Software) calls fn 247 with
//     DE=0x5A5A — via a LD BC,05F7 prefix it plants directly in front
//     of the BDOS entry it reads from (0x0006) — and executes data as
//     code when the answer comes back 0xFF instead of the genuine-2.2
//     zero. Found live via -debug-socket.
//   - CP/M 3 documents 0xFF/0xFFFF as the invalid-function error
//     return, so the 3.0 personality keeps the FF sentinel.
//
// The warning fires only when Trace is on so production runs are quiet
// — a program that probes for CP/M 3 extensions (e.g. some 2.2-and-3.0
// dual-target utilities) is normal and shouldn't spam stderr. Phase A.4
// of PLAN.md: -trace doubles as the personality-leak detector.
func (b *BDOS) notImplemented(fn int) {
	if b.Trace {
		fmt.Fprintf(os.Stderr, "BDOS: fn %d not available in %s mode (DE=%04X)\n",
			fn, b.personality.Name, b.cpu.DE())
	}
	if b.personality.Version < 0x30 {
		b.cpu.A = 0
		b.cpu.B = 0
		b.cpu.L = 0
		b.cpu.SetHL(0)
		return
	}
	b.cpu.A = 0xFF
	b.cpu.L = 0xFF
	b.cpu.SetHL(0xFFFF)
}
