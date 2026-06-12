package bios

import (
	"fmt"
	"io"
	"sort"
	"sync"

	z80pkg "github.com/acockrell/amber-z80"
)

// IOTap counts port reads and writes and reports a catalog of any
// port outside the BIOS trap range (PortBDOS–PortMOVE, 0x80–0x95).
// Period software that pokes real-hardware ports (e.g. the Osborne 1
// bank-select references on ports 0x00–0x03) shows up here; the
// catalog drives port-emulation decisions.
type IOTap struct {
	mu        sync.Mutex
	reads     map[byte]int
	writes    map[byte]int
	writeSeen map[byte]map[byte]bool // port → set of values written
	dump      io.Writer
	dumpLive  bool
}

// NewIOTap wraps an existing pair of z80.In / z80.Out handlers. The
// returned tap exposes Install (call after bios.Init) and Report
// (call at shutdown to dump the catalog).
//
// When liveLog is true, every untrapped port hit is logged immediately
// to dump; otherwise the catalog is written only by Report.
func NewIOTap(dump io.Writer, liveLog bool) *IOTap {
	return &IOTap{
		reads:     map[byte]int{},
		writes:    map[byte]int{},
		writeSeen: map[byte]map[byte]bool{},
		dump:      dump,
		dumpLive:  liveLog,
	}
}

// Install wraps the CPU's In/Out closures, passing trap-range ports
// (0x00–0x15) straight through and recording anything else.
func (t *IOTap) Install(z80 *z80pkg.CPU) {
	inner := z80.In
	outer := z80.Out

	z80.In = func(port uint16) byte {
		p := byte(port)
		val := byte(0xFF)
		if inner != nil {
			val = inner(port)
		}
		if p < PortBDOS || p > PortMOVE {
			t.mu.Lock()
			t.reads[p]++
			t.mu.Unlock()
			if t.dumpLive {
				fmt.Fprintf(t.dump, "IN  port=0x%02X -> 0x%02X  (PC=0x%04X)\n", p, val, z80.PC)
			}
		}
		return val
	}

	z80.Out = func(port uint16, val byte) {
		p := byte(port)
		if outer != nil {
			outer(port, val)
		}
		if p < PortBDOS || p > PortMOVE {
			t.mu.Lock()
			t.writes[p]++
			set := t.writeSeen[p]
			if set == nil {
				set = map[byte]bool{}
				t.writeSeen[p] = set
			}
			set[val] = true
			t.mu.Unlock()
			if t.dumpLive {
				fmt.Fprintf(t.dump, "OUT port=0x%02X val=0x%02X (PC=0x%04X)\n", p, val, z80.PC)
			}
		}
	}
}

// Report writes a sorted summary of port traffic to the dump writer.
func (t *IOTap) Report() {
	t.mu.Lock()
	defer t.mu.Unlock()

	ports := map[byte]bool{}
	for p := range t.reads {
		ports[p] = true
	}
	for p := range t.writes {
		ports[p] = true
	}
	if len(ports) == 0 {
		return
	}

	sorted := make([]byte, 0, len(ports))
	for p := range ports {
		sorted = append(sorted, p)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	fmt.Fprintln(t.dump, "--- port catalog (ports outside BIOS trap range 0x00–0x15) ---")
	fmt.Fprintln(t.dump, "port  in   out  distinct-out-values")
	for _, p := range sorted {
		vals := ""
		if set := t.writeSeen[p]; len(set) > 0 {
			vs := make([]byte, 0, len(set))
			for v := range set {
				vs = append(vs, v)
			}
			sort.Slice(vs, func(i, j int) bool { return vs[i] < vs[j] })
			for i, v := range vs {
				if i > 0 {
					vals += " "
				}
				vals += fmt.Sprintf("0x%02X", v)
			}
		}
		fmt.Fprintf(t.dump, "0x%02X  %4d %4d  %s\n", p, t.reads[p], t.writes[p], vals)
	}
}
