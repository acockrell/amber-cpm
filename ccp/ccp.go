// Package ccp implements the CP/M 3 Console Command Processor.
package ccp

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/acockrell/amber-cpm/bdos"
	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-cpm/debug"
	"github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/hw"
	"github.com/acockrell/amber-cpm/memory"
	"github.com/acockrell/amber-cpm/ui"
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
	bdos         *bdos.BDOS
	diskIO       *bios.DiskIO
	cpu          *z80.CPU
	mem          *memory.Memory
	screen       *ui.Screen
	inputRouter  *bdos.InputRouter
	menuRender   func() // called after operator console closes to repaint menu bar
	menuTrigger  func() // called when menu key pressed (polling path)
	cpuHz        float64 // throttle target in Hz (0 = no throttle)
	dbg          *debug.Controller // optional -debug-socket gate
	irq          *hw.IRQTick       // optional periodic interrupt (Osborne 60 Hz)
	columns      int               // display width for built-in command layout
	quit         bool
}

// SetColumns tells the CCP the display width so built-ins (DIR) fit
// narrow screens like the Osborne 1's 52 columns.
func (c *CCP) SetColumns(n int) { c.columns = n }

// SetIRQ attaches the periodic-interrupt ticker (nil disables).
func (c *CCP) SetIRQ(t *hw.IRQTick) { c.irq = t }

// SetDebug attaches the live-inspection controller; runProgram gates
// every instruction through it.
func (c *CCP) SetDebug(d *debug.Controller) { c.dbg = d }

// SetCPUClock configures the Z80 throttle target in MHz. Period games
// (Ladder, CatChum, …) use busy-wait loops calibrated to a 4 MHz Z80;
// without throttling they run hundreds of times faster than playable.
func (c *CCP) SetCPUClock(mhz float64) { c.cpuHz = mhz * 1_000_000 }

// SetMenuRender registers a function that repaints the menu bar.
// Called after the operator console overlay is dismissed.
func (c *CCP) SetMenuRender(fn func()) { c.menuRender = fn }

// SetMenuTrigger registers the function invoked when the menu key is pressed
// during line-read or program execution (polling path).
func (c *CCP) SetMenuTrigger(fn func()) { c.menuTrigger = fn }

// New creates a CCP instance.
func New(b *bdos.BDOS, diskIO *bios.DiskIO, z80 *z80.CPU, mem *memory.Memory,
	screen *ui.Screen, router *bdos.InputRouter) *CCP {

	return &CCP{
		bdos:        b,
		diskIO:      diskIO,
		cpu:         z80,
		mem:         mem,
		screen:      screen,
		inputRouter: router,
	}
}

// addrAutoCmd is the Osborne 1 CP/M 2.2 default-command buffer.
// Period programs like AUTOST write a length-prefixed command string here
// before warm-booting; the CCP picks it up and executes it.
//   [length:1] [chars:length] [terminator:1]
// Real Osborne CP/M 2.2 v1.4 layout: CCP at 0xCB00 (Tech Manual p.7 —
// docs/osborne1-hardware.md), default-command buffer at CCP+7.
const addrAutoCmd = uint16(0xCB07)

// Run is the main CCP loop. Returns when stdin is closed or user quits.
func (c *CCP) Run() {
	for {
		c.prompt()
		line, eof := c.readSubCmd()
		if line == "" {
			line, eof = c.readAutoCmd()
		}
		if line == "" {
			line, eof = c.readLine()
		}
		if eof || c.quit {
			return
		}
		if line == "" {
			continue
		}
		c.execute(line)
		if c.quit {
			return
		}
	}
}

// readSubCmd implements the real CP/M $$$.SUB replay path: after every
// warm boot the CCP checks drive A user 0 for $$$.SUB and, if present,
// pops its highest-sequence 128-byte record as the next command to run.
// SUBMIT.COM writes lines in reverse, so the last record is the next
// line of the original .SUB file.
//
// Record format: [length:1][cmd chars...][filler to 128].
//
// After consuming the record, the file is shortened by 128 bytes.
// When it hits zero, the file is deleted entirely.
func (c *CCP) readSubCmd() (string, bool) {
	const subFile = "$$$.SUB"
	data, err := c.bdos.LoadFileRaw(0, 0, subFile)
	if err != nil || len(data) < 128 {
		return "", false
	}
	last := data[len(data)-128:]
	n := int(last[0])
	if n == 0 || n > 127 {
		// Malformed record; drop the file so we don't loop on it.
		_, _ = c.bdos.DeleteFiles(0, 0, subFile)
		return "", false
	}
	cmd := strings.TrimSpace(string(last[1 : 1+n]))

	rest := data[:len(data)-128]
	if len(rest) == 0 {
		_, _ = c.bdos.DeleteFiles(0, 0, subFile)
	} else {
		if err := c.bdos.SaveFile(0, 0, subFile, rest); err != nil {
			// Couldn't shorten — bail to avoid replaying the same line.
			_, _ = c.bdos.DeleteFiles(0, 0, subFile)
		}
	}
	if cmd != "" {
		fmt.Fprintf(bdos.Console(), "%s\r\n", cmd)
	}
	return cmd, false
}

// readAutoCmd checks the default-command buffer for a queued command and
// clears the buffer. Returns the command, or "" if the buffer is empty.
func (c *CCP) readAutoCmd() (string, bool) {
	n := c.mem.Read(addrAutoCmd)
	if n == 0 || n > 126 {
		return "", false
	}
	buf := make([]byte, n)
	for i := byte(0); i < n; i++ {
		buf[i] = c.mem.Read(addrAutoCmd + 1 + uint16(i))
	}
	// Clear the buffer so the command runs only once
	c.mem.Write(addrAutoCmd, 0)
	cmd := strings.TrimSpace(strings.ToUpper(string(buf)))
	if cmd != "" {
		fmt.Fprintf(bdos.Console(), "%s\r\n", cmd)
	}
	return cmd, false
}

// WarmBoot halts the CPU so runProgram() returns, then the CCP restarts.
// Real CP/M always returns to A: user 0 after a warm boot.
func (c *CCP) WarmBoot() {
	fmt.Fprint(bdos.Console(), "\r\n")
	c.bdos.SetDriveUser(0, 0)
	c.cpu.Halted = true
}

// Quit signals the CCP to exit cleanly (used by the menu File > Exit item).
// Injects a CR to unblock the readLine loop that is waiting inside ReadByte.
func (c *CCP) Quit() {
	c.quit = true
	c.cpu.Halted = true
	if c.inputRouter != nil {
		c.inputRouter.InjectByte('\r')
	}
}

func (c *CCP) prompt() {
	drive, user := c.bdos.DriveUser()
	if user == 0 {
		fmt.Fprintf(bdos.Console(), "%c>", 'A'+drive)
	} else {
		fmt.Fprintf(bdos.Console(), "%c%d>", 'A'+drive, user)
	}
}

func (c *CCP) readLine() (string, bool) {
	// Check for menu key pressed while waiting at the prompt
	if c.inputRouter != nil && c.inputRouter.CheckMenu() {
		if c.menuTrigger != nil {
			c.menuTrigger()
		}
	}
	buf, eof := c.bdos.ReadConsoleLine(128)
	return strings.TrimSpace(strings.ToUpper(buf)), eof
}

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
	case "EXIT", "QUIT", "BYE":
		fmt.Fprint(bdos.Console(), "\r\n")
		c.Quit()
	default:
		c.runCOM(cmd, args)
	}
}

func (c *CCP) currentUser() int {
	_, user := c.bdos.DriveUser()
	return user
}

func (c *CCP) runCOM(name, args string) {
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
		fmt.Fprintf(bdos.Console(), "\r\n%s?\r\n", name)
		return
	}

	// Clear TPA up to 0xF000. Above that lives the Osborne video RAM
	// mirror — see main.go runCOM for the same boundary. Anything that
	// needs the BIOS region cleared does it explicitly.
	for i := addrTPA; i < 0xF000; i++ {
		c.mem.Write(i, 0)
	}
	c.mem.Load(addrTPA, data)

	tail := " " + args
	if len(tail) > 126 {
		tail = tail[:126]
	}
	c.mem.Write(addrTail, byte(len(tail)))
	for i, ch := range []byte(tail) {
		c.mem.Write(addrTail+1+uint16(i), ch)
	}
	c.mem.Write(addrTail+1+uint16(len(tail)), 0x0D)

	setupFCBs(c.mem, c.bdos, args)
	// Restore the system-page traps and BIOS jump table the TPA clear
	// wiped. Memory-only: the CPU dispatch closures wired by main's
	// bios.Init (full disk handler set, plus any IOTap/trace wrappers)
	// stay intact — re-running bios.Init here used to replace them with
	// the CCP's reduced console-only handler set.
	bios.ReinstallTables(bios.NewCPM3(), c.mem)
	// Re-mirror page-0 traps + BIOS jump table across banks so programs
	// that run in bank ≠ 0 (and the warm-boot back) still find the
	// dispatch stubs. No-op on flat-memory profiles.
	if banks := c.mem.Banks(); banks != nil {
		banks.SyncCommon()
	}
	c.bdos.UpdateSystemClock()
	c.bdos.ResetDMA() // real CP/M resets DMA to 0x0080 on program load
	bdos.ResetConsoleOutput()

	// Save drive/user so we return to the same place after the program exits.
	savedDrive, savedUser := c.bdos.DriveUser()

	// Real CP/M's CCP pushes the warm-boot vector (0x0000) onto the stack
	// before jumping to the TPA, so programs that exit via plain RET land
	// at 0x0000 = JP biosBase+3 = WBOOT. Without this, RET pops random
	// memory and the CPU runs garbage NOPs into the BIOS jump table.
	// (LADCONF.COM is one such program — see runtrace investigation.)
	c.cpu.SP = addrSP
	c.cpu.SP -= 2
	c.mem.Write(c.cpu.SP, 0x00)   // lo of return address (0x0000)
	c.mem.Write(c.cpu.SP+1, 0x00) // hi
	c.cpu.PC = addrTPA
	c.cpu.Halted = false
	c.runProgram()
	fmt.Fprint(bdos.Console(), "\r\n")

	c.bdos.SetDriveUser(savedDrive, savedUser)
}

// runProgram executes Z80 code until the CPU halts.
// Checks for operator console trigger every ~10,000 steps.
// Throttles to c.cpuHz (typically 4 MHz) so period games run at the
// speed their delay loops were calibrated for. Without throttling
// Ladder etc. spin their input-poll loops at host speed and reprint
// their UI hundreds of times per real second.
func (c *CCP) runProgram() {
	steps := 0
	var emCycles uint64
	start := time.Now()
	const batchTStates = 20_000 // ~5 ms at 4 MHz
	nextThrottle := uint64(batchTStates)
	for !c.cpu.Halted {
		if c.dbg != nil {
			c.dbg.Gate()
		}
		if c.irq != nil {
			c.irq.Tick(emCycles)
		}
		emCycles += uint64(c.cpu.Step())
		steps++
		if steps%10000 == 0 && c.inputRouter != nil {
			if c.inputRouter.CheckMenu() && c.menuTrigger != nil {
				c.menuTrigger()
			}
		}
		if c.cpuHz > 0 && emCycles >= nextThrottle {
			emWall := time.Duration(float64(emCycles) / c.cpuHz * float64(time.Second))
			realWall := time.Since(start)
			if emWall > realWall {
				time.Sleep(emWall - realWall)
			}
			nextThrottle = emCycles + batchTStates
		}
	}
}

// ShowOperator displays the operator console and handles drive changes.
func (c *CCP) ShowOperator() {
	if c.screen == nil || !c.screen.Active() || c.inputRouter == nil {
		return
	}

	slots := c.driveSlots()
	result := ui.ShowOperator(
		c.screen,
		slots,
		c.inputRouter.Bytes(),
		c.mountImage,
		c.unmountDrive,
		c.menuRender,
	)

	switch result {
	case ui.OperatorReset:
		c.cpu.Halted = true
	case ui.OperatorQuit:
		c.Quit()
	}
}

// mountImage mounts a disk image on the given drive index. Drives mount
// read-write like config-file drives do: IMD and IMG persist sector
// writes, TD0 refuses them at the image layer. (Used to hardcode
// read-only, which made every program that creates work files fail with
// disk errors on runtime-mounted drives.)
func (c *CCP) mountImage(driveIdx int, imagePath string) error {
	var geom *disk.Geometry
	g, _, ok := disk.GuessGeometry(imagePath)
	if ok {
		geom = &g
	}
	img, err := disk.Open(imagePath, false, geom)
	if err != nil {
		return err
	}
	drv := disk.NewDrive(img, 0)
	drv.Path = imagePath
	c.bdos.RemountDrive(driveIdx, drv)
	c.diskIO.RemountDrive(driveIdx, drv)
	return nil
}

// unmountDrive unmounts a drive.
func (c *CCP) unmountDrive(driveIdx int) {
	c.bdos.Unmount(driveIdx)
	c.diskIO.Unmount(driveIdx)
}

// driveSlots builds the current drive slot list for the UI.
func (c *CCP) driveSlots() []ui.DriveSlot {
	slots := make([]ui.DriveSlot, 16)
	for i := range slots {
		slots[i].Letter = byte('A' + i)
		path, ro, mounted := c.bdos.DriveInfo(i)
		if !mounted {
			slots[i].Empty = true
		} else {
			slots[i].ImagePath = path
			slots[i].ReadOnly = ro
		}
	}
	return slots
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

func setupFCBs(mem *memory.Memory, b *bdos.BDOS, args string) {
	initFCB(mem, addrFCB1)
	initFCB(mem, addrFCB2)
	// FCB1's 36-byte view extends past FCB2: zero its CR/R0-R2 bytes at
	// 0x7C-0x7F so sequential I/O on the default FCB starts at record 0.
	for i := uint16(0x7C); i <= 0x7F; i++ {
		mem.Write(i, 0)
	}
	parts := strings.Fields(args)
	drive, user := b.DriveUser()
	if len(parts) > 0 {
		fillFCB(mem, addrFCB1, parts[0], drive, user)
	}
	if len(parts) > 1 {
		fillFCB(mem, addrFCB2, parts[1], drive, user)
	}
}

// initFCB clears one 16-byte default FCB slot (drive, name, ext,
// EX/S1/S2/RC). The slots are only 16 bytes apart (0x005C / 0x006C) and
// the command tail starts at 0x0080 — writing the full 36-byte FCB view
// here used to zero FCB2's neighbour bytes up to 0x008F, wiping the tail
// length byte the CCP had just written. PIP-class programs that parse the
// tail then dropped into interactive mode instead of one-shot execution.
func initFCB(mem *memory.Memory, addr uint16) {
	mem.Write(addr, 0)
	for i := uint16(1); i <= 11; i++ {
		mem.Write(addr+i, 0x20)
	}
	for i := uint16(12); i < 16; i++ {
		mem.Write(addr+i, 0)
	}
}

func fillFCB(mem *memory.Memory, addr uint16, token string, defaultDrive, _ int) {
	drv := byte(0)
	name := token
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
	dot := strings.IndexByte(name, '.')
	base, ext := name, ""
	if dot >= 0 {
		base, ext = name[:dot], name[dot+1:]
	}
	for i := uint16(0); i < 8; i++ {
		if int(i) < len(base) {
			mem.Write(addr+1+i, base[i])
		} else {
			mem.Write(addr+1+i, ' ')
		}
	}
	for i := uint16(0); i < 3; i++ {
		if int(i) < len(ext) {
			mem.Write(addr+9+i, ext[i])
		} else {
			mem.Write(addr+9+i, ' ')
		}
	}
}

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

func exitErr(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "\r\n"+format+"\r\n", args...)
}
