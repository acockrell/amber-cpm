// Package ccp implements the CP/M 3 Console Command Processor.
// It provides the interactive shell prompt, built-in commands, and
// loading/executing transient .COM programs from disk.
package ccp

import (
	"fmt"
	"os"
	"strings"

	"github.com/acockrell/amber/bdos"
	"github.com/acockrell/amber/bios"
	"github.com/acockrell/amber/cpu"
	"github.com/acockrell/amber/memory"
)

const (
	addrTPA  = uint16(0x0100)
	addrFCB1 = uint16(0x005C)
	addrFCB2 = uint16(0x006C)
	addrTail = uint16(0x0080)
	addrSP   = uint16(0xF000)
)

// CCP is the Console Command Processor.
type CCP struct {
	bdos        *bdos.BDOS
	cpu         *cpu.CPU
	mem         *memory.Memory
	biosHandlers bios.Handlers
}

// New creates a CCP instance.
func New(b *bdos.BDOS, z80 *cpu.CPU, mem *memory.Memory) *CCP {
	c := &CCP{bdos: b, cpu: z80, mem: mem}
	c.biosHandlers = bios.Handlers{
		BDOS:     b.Dispatch,
		WarmBoot: c.WarmBoot,
		CONST:    func() byte { return b.ConsoleStatus() },
		CONIN:    func() byte { return b.ConsoleIn() },
		CONOUT:   func(ch byte) { b.ConsoleOut(ch) },
	}
	return c
}

// Run is the main CCP loop. Returns when stdin is closed.
func (c *CCP) Run() {
	for {
		c.prompt()
		line, eof := c.readLine()
		if eof {
			return
		}
		if line == "" {
			continue
		}
		c.execute(line)
	}
}

// WarmBoot is called by the BIOS warm-boot trap (CALL 0 / port 1).
// It halts the CPU so the current runProgram() call returns,
// then the outer Run() loop restarts and shows the prompt again.
func (c *CCP) WarmBoot() {
	fmt.Print("\r\n")
	c.cpu.Halted = true
}

// prompt prints the CP/M drive prompt.
func (c *CCP) prompt() {
	drive, user := c.bdos.DriveUser()
	if user == 0 {
		fmt.Printf("%c>", 'A'+drive)
	} else {
		fmt.Printf("%c%d>", 'A'+drive, user)
	}
}

// readLine reads a line of input from the console.
// Returns ("", true) on EOF.
func (c *CCP) readLine() (string, bool) {
	buf, eof := c.bdos.ReadConsoleLine(128)
	return strings.TrimSpace(strings.ToUpper(buf)), eof
}

// execute parses and dispatches a command line.
func (c *CCP) execute(line string) {
	cmd, args := splitCommand(line)
	if cmd == "" {
		return
	}

	// Drive switch: "A:", "B:", etc.
	if len(cmd) == 2 && cmd[1] == ':' {
		d := cmd[0]
		if d >= 'A' && d <= 'P' {
			c.bdos.SetDriveUser(int(d-'A'), c.currentUser())
			return
		}
	}

	switch cmd {
	case "DIR":
		c.cmdDIR(args)
	case "ERA", "DEL":
		c.cmdERA(args)
	case "TYPE":
		c.cmdTYPE(args)
	case "REN":
		c.cmdREN(args)
	case "SAVE":
		c.cmdSAVE(args)
	case "USER":
		c.cmdUSER(args)
	default:
		c.runCOM(cmd, args)
	}
}

func (c *CCP) currentUser() int {
	_, user := c.bdos.DriveUser()
	return user
}

// runCOM finds and executes a .COM file.
// name may have a drive prefix ("C:DUMP") or be bare ("DUMP").
func (c *CCP) runCOM(name, args string) {
	// Resolve drive prefix on command name
	comName := name
	explicitDrive := -1
	if len(name) >= 3 && name[1] == ':' {
		d := name[0]
		if d >= 'A' && d <= 'P' {
			explicitDrive = int(d - 'A')
		}
		comName = name[2:]
	}

	var data []byte
	var err error
	if explicitDrive >= 0 {
		data, err = c.bdos.LoadCOMFromDrive(explicitDrive, comName)
	} else {
		data, err = c.bdos.LoadCOM(comName)
	}
	if err != nil {
		fmt.Printf("\r\n%s?\r\n", name)
		return
	}

	// Clear TPA and load program
	for i := uint16(0); i < 0xFF00; i++ {
		c.mem.Write(addrTPA+i, 0)
	}
	c.mem.Load(addrTPA, data)

	// Set up command tail at 0x0080: [len][space+args][0x0D]
	tail := " " + args
	if len(tail) > 126 {
		tail = tail[:126]
	}
	c.mem.Write(addrTail, byte(len(tail)))
	for i, ch := range []byte(tail) {
		c.mem.Write(addrTail+1+uint16(i), ch)
	}
	c.mem.Write(addrTail+1+uint16(len(tail)), 0x0D)

	// Set up FCBs from arguments
	setupFCBs(c.mem, c.bdos, args)

	// Re-install BIOS traps (TPA clear may have wiped 0x0000–0x0007)
	bios.Init(c.mem, c.cpu, c.biosHandlers)

	// Update system clock in Z80 system page before launch
	c.bdos.UpdateSystemClock()

	// Run program
	c.cpu.SP = addrSP
	c.cpu.PC = addrTPA
	c.cpu.Halted = false
	c.runProgram()
	fmt.Print("\r\n")
}

// runProgram executes Z80 code until the CPU halts.
func (c *CCP) runProgram() {
	for !c.cpu.Halted {
		c.cpu.Step()
	}
}

// splitCommand splits "CMD ARGS" into ("CMD", "ARGS").
func splitCommand(line string) (string, string) {
	line = strings.TrimSpace(line)
	sp := strings.IndexByte(line, ' ')
	if sp < 0 {
		return line, ""
	}
	return strings.TrimSpace(line[:sp]), strings.TrimSpace(line[sp+1:])
}

// setupFCBs builds FCB1 (0x005C) and FCB2 (0x006C) from the argument string.
// Name/ext bytes are space-filled (0x20) per CP/M convention; control bytes are zero.
func setupFCBs(mem *memory.Memory, b *bdos.BDOS, args string) {
	initFCB(mem, addrFCB1)
	initFCB(mem, addrFCB2)

	parts := strings.Fields(args)
	drive, user := b.DriveUser()

	if len(parts) > 0 {
		fillFCB(mem, addrFCB1, parts[0], drive, user)
	}
	if len(parts) > 1 {
		fillFCB(mem, addrFCB2, parts[1], drive, user)
	}
}

// initFCB writes an empty FCB: drive=0, name/ext=spaces, all other bytes=0.
func initFCB(mem *memory.Memory, addr uint16) {
	mem.Write(addr, 0) // drive
	for i := uint16(1); i <= 11; i++ {
		mem.Write(addr+i, 0x20) // name + ext: space-padded
	}
	for i := uint16(12); i < 36; i++ {
		mem.Write(addr+i, 0) // EX, S1, S2, RC, AL, CR, R: zero
	}
}

// fillFCB fills a 36-byte FCB at addr from a CP/M filename token like "B:HELLO.COM".
func fillFCB(mem *memory.Memory, addr uint16, token string, defaultDrive, _ int) {
	drv := byte(0) // 0 = default
	name := token

	// Drive prefix: "A:HELLO.COM"
	if len(token) >= 2 && token[1] == ':' {
		d := token[0]
		if d >= 'A' && d <= 'P' {
			drv = d - 'A' + 1
		} else if d >= 'a' && d <= 'p' {
			drv = d - 'a' + 1
		}
		_ = defaultDrive
		name = token[2:]
	}

	mem.Write(addr, drv)

	// Parse name.ext
	dot := strings.IndexByte(name, '.')
	base, ext := name, ""
	if dot >= 0 {
		base, ext = name[:dot], name[dot+1:]
	}

	// Fill name (8 bytes, space-padded)
	for i := uint16(0); i < 8; i++ {
		if int(i) < len(base) {
			mem.Write(addr+1+i, base[i])
		} else {
			mem.Write(addr+1+i, ' ')
		}
	}
	// Fill ext (3 bytes, space-padded)
	for i := uint16(0); i < 3; i++ {
		if int(i) < len(ext) {
			mem.Write(addr+9+i, ext[i])
		} else {
			mem.Write(addr+9+i, ' ')
		}
	}
}

// parseDrivePattern splits "B:*.COM" into drive index (-1=current), pattern.
func parseDrivePattern(arg string, currentDrive int) (int, string) {
	if len(arg) >= 2 && arg[1] == ':' {
		d := arg[0]
		drv := -1
		if d >= 'A' && d <= 'P' {
			drv = int(d - 'A')
		} else if d >= 'a' && d <= 'p' {
			drv = int(d - 'a')
		}
		return drv, arg[2:]
	}
	return currentDrive, arg
}

// exitErr prints an error to stderr.
func exitErr(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "\r\n"+format+"\r\n", args...)
}
