package debug

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

// Serve listens on a unix socket and handles debugger connections until
// the listener is closed. Responses are plain text: zero or more body
// lines, then a terminating "ok" or "err: <reason>" line — easy to
// drive from nc, a script, or another program.
func (c *Controller) Serve(socketPath string) (func(), error) {
	_ = os.Remove(socketPath) // stale socket from a previous run
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("debug socket: %w", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return // listener closed
			}
			go c.handle(conn)
		}
	}()
	cleanup := func() {
		ln.Close()
		_ = os.Remove(socketPath)
	}
	return cleanup, nil
}

func (c *Controller) handle(conn net.Conn) {
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(strings.ToLower(line))
		out, err := c.dispatch(fields)
		if err != nil {
			fmt.Fprintf(conn, "err: %v\n", err)
			continue
		}
		if out == "quit" {
			fmt.Fprint(conn, "ok\n")
			return
		}
		if out != "" {
			io.WriteString(conn, out+"\n")
		}
		io.WriteString(conn, "ok\n")
	}
}

func (c *Controller) dispatch(fields []string) (string, error) {
	switch fields[0] {
	case "help", "?":
		return helpText, nil
	case "quit", "exit":
		return "quit", nil
	case "regs", "r":
		return c.cmdRegs()
	case "mem", "m":
		if len(fields) < 2 {
			return "", fmt.Errorf("usage: mem <hexaddr> [len]")
		}
		addr, err := parseHex16(fields[1])
		if err != nil {
			return "", err
		}
		length := 128
		if len(fields) > 2 {
			length, err = parseLen(fields[2])
			if err != nil {
				return "", err
			}
		}
		return c.cmdMem(addr, length)
	case "pause", "p":
		return c.cmdPause()
	case "resume", "c", "continue":
		return c.cmdResume()
	case "step", "s":
		n := 1
		if len(fields) > 1 {
			var err error
			n, err = parseLen(fields[1])
			if err != nil {
				return "", err
			}
		}
		return c.cmdStep(n)
	case "pcsample", "sample":
		n := 100_000
		if len(fields) > 1 {
			var err error
			n, err = parseLen(fields[1])
			if err != nil {
				return "", err
			}
		}
		return c.cmdPCSample(n)
	case "watch":
		if len(fields) < 3 {
			return "", fmt.Errorf("usage: watch <hexlo> <hexhi> [r|w|rw]")
		}
		lo, err := parseHex16(fields[1])
		if err != nil {
			return "", err
		}
		hi, err := parseHex16(fields[2])
		if err != nil {
			return "", err
		}
		mode := "rw"
		if len(fields) > 3 {
			mode = fields[3]
		}
		return c.cmdWatch(lo, hi, mode)
	case "watches":
		return c.cmdWatches()
	case "unwatch":
		return c.cmdUnwatch()
	default:
		return "", fmt.Errorf("unknown command %q — try help", fields[0])
	}
}

func parseHex16(s string) (uint16, error) {
	s = strings.TrimPrefix(s, "0x")
	v, err := strconv.ParseUint(s, 16, 16)
	if err != nil {
		return 0, fmt.Errorf("bad hex address %q", s)
	}
	return uint16(v), nil
}

func parseLen(s string) (int, error) {
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("bad count %q", s)
	}
	return v, nil
}

const helpText = `commands:
  regs                     CPU registers + step counter
  mem <hexaddr> [len]      hexdump (len decimal, default 128, max 4096)
  pause / resume           freeze or unfreeze the CPU between instructions
  step [n]                 run n instructions while paused, then re-pause
  pcsample [n]             sample PC over next n instructions (default 100000),
                           report hottest addresses — finds spin loops
  watch <lo> <hi> [r|w|rw] count memory accesses in [lo,hi] (hex, inclusive);
                           reads include instruction fetches
  watches                  show watch counters (last addr / PC / value)
  unwatch                  clear all watches
  quit                     close this connection
notes: commands time out with an error when the emulator isn't executing
instructions (CCP prompt, blocked console read, HALT).`
