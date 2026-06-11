package bios

import (
	"fmt"
	"io"

	z80pkg "github.com/acockrell/amber-z80"
)

// portName maps a BIOS trap-range port number to its CP/M BIOS entry
// name. Used by InstallTrace to label each call in the trace output.
var portName = map[byte]string{
	PortBDOS:     "BDOS",
	PortWarmBoot: "WarmBoot",
	PortBOOT:     "BOOT",
	PortWBOOT:    "WBOOT",
	PortCONST:    "CONST",
	PortCONIN:    "CONIN",
	PortCONOUT:   "CONOUT",
	PortLIST:     "LIST",
	PortAUXOUT:   "AUXOUT",
	PortAUXIN:    "AUXIN",
	PortHOME:     "HOME",
	PortSELDSK:   "SELDSK",
	PortSETTRK:   "SETTRK",
	PortSETSEC:   "SETSEC",
	PortSETDMA:   "SETDMA",
	PortREAD:     "READ",
	PortWRITE:    "WRITE",
	PortLISTST:   "LISTST",
	PortSECTRAN:  "SECTRAN",
	PortSELMEM:   "SELMEM",
	PortSETBNK:   "SETBNK",
	PortMOVE:     "MOVE",
}

// InstallTrace wraps the CPU's In/Out handlers to log every BIOS trap-
// range port hit (PortBDOS–PortMOVE) to w. Install AFTER bios.Init and after
// any IOTap install, so the trace wrapper sees the personality's
// handlers untouched. Calls outside the trap range pass through
// unlogged — those belong to the port catalog.
func InstallTrace(z80 *z80pkg.CPU, w io.Writer) {
	innerIn := z80.In
	innerOut := z80.Out
	z80.In = func(port uint16) byte {
		p := byte(port)
		val := byte(0xFF)
		if innerIn != nil {
			val = innerIn(port)
		}
		if name, ok := portName[p]; ok {
			fmt.Fprintf(w, "BIOS  IN  %-7s port=0x%02X → A=0x%02X  (PC=0x%04X)\n",
				name, p, val, z80.PC)
		}
		return val
	}
	z80.Out = func(port uint16, val byte) {
		p := byte(port)
		if innerOut != nil {
			innerOut(port, val)
		}
		if name, ok := portName[p]; ok {
			fmt.Fprintf(w, "BIOS  OUT %-7s port=0x%02X val=0x%02X  (PC=0x%04X)\n",
				name, p, val, z80.PC)
		}
	}
}
