// Package ccp implements the CP/M 3 Console Command Processor.
package ccp

import (
	"fmt"
	"os"
	"strings"

	"github.com/acockrell/amber/bdos"
	"github.com/acockrell/amber/bios"
	"github.com/acockrell/amber/cpu"
	"github.com/acockrell/amber/disk"
	"github.com/acockrell/amber/memory"
	"github.com/acockrell/amber/ui"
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
	cpu          *cpu.CPU
	mem          *memory.Memory
	biosHandlers bios.Handlers
	screen       *ui.Screen
	statusBar    *ui.StatusBar
	inputRouter  *bdos.InputRouter
	menuRender   func() // called after operator console closes to repaint menu bar
	menuTrigger  func() // called when menu key pressed (polling path)
	quit         bool
}

// SetMenuRender registers a function that repaints the menu bar.
// Called after the operator console overlay is dismissed.
func (c *CCP) SetMenuRender(fn func()) { c.menuRender = fn }

// SetMenuTrigger registers the function invoked when the menu key is pressed
// during line-read or program execution (polling path).
func (c *CCP) SetMenuTrigger(fn func()) { c.menuTrigger = fn }

// New creates a CCP instance.
func New(b *bdos.BDOS, diskIO *bios.DiskIO, z80 *cpu.CPU, mem *memory.Memory,
	screen *ui.Screen, bar *ui.StatusBar, router *bdos.InputRouter) *CCP {

	c := &CCP{
		bdos:        b,
		diskIO:      diskIO,
		cpu:         z80,
		mem:         mem,
		screen:      screen,
		statusBar:   bar,
		inputRouter: router,
	}
	c.biosHandlers = bios.Handlers{
		BDOS:     b.Dispatch,
		WarmBoot: c.WarmBoot,
		CONST:    func() byte { return b.ConsoleStatus() },
		CONIN:    func() byte { return b.ConsoleIn() },
		CONOUT:   func(ch byte) { b.ConsoleOut(ch) },
	}
	return c
}

// Run is the main CCP loop. Returns when stdin is closed or user quits.
func (c *CCP) Run() {
	c.refreshStatusBar()
	for {
		c.prompt()
		line, eof := c.readLine()
		if eof || c.quit {
			return
		}
		if line == "" {
			c.refreshStatusBar()
			continue
		}
		c.execute(line)
		if c.quit {
			return
		}
		c.refreshStatusBar()
	}
}

// WarmBoot halts the CPU so runProgram() returns, then the CCP restarts.
func (c *CCP) WarmBoot() {
	fmt.Print("\r\n")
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
		fmt.Printf("%c>", 'A'+drive)
	} else {
		fmt.Printf("%c%d>", 'A'+drive, user)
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
		fmt.Print("\r\n")
		c.quit = true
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
		fmt.Printf("\r\n%s?\r\n", name)
		return
	}

	// Clear TPA and load program
	for i := uint16(0); i < 0xFF00; i++ {
		c.mem.Write(addrTPA+i, 0)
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
	bios.Init(c.mem, c.cpu, c.biosHandlers)
	c.bdos.UpdateSystemClock()

	c.cpu.SP = addrSP
	c.cpu.PC = addrTPA
	c.cpu.Halted = false
	c.runProgram()
	fmt.Print("\r\n")
}

// runProgram executes Z80 code until the CPU halts.
// Checks for operator console trigger every ~10,000 steps.
func (c *CCP) runProgram() {
	steps := 0
	for !c.cpu.Halted {
		c.cpu.Step()
		steps++
		if steps%10000 == 0 && c.inputRouter != nil {
			if c.inputRouter.CheckMenu() && c.menuTrigger != nil {
				c.menuTrigger()
			}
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
	c.refreshStatusBar()

	switch result {
	case ui.OperatorReset:
		c.cpu.Halted = true
	case ui.OperatorQuit:
		c.cpu.Halted = true
		c.quit = true
	}
}

// mountImage mounts a disk image on the given drive index.
func (c *CCP) mountImage(driveIdx int, imagePath string) error {
	var geom *disk.Geometry
	g, _, ok := disk.GuessGeometry(imagePath)
	if ok {
		geom = &g
	}
	img, err := disk.Open(imagePath, true, geom)
	if err != nil {
		return err
	}
	drv := disk.NewDrive(img, 0)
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

// refreshStatusBar updates the status bar with current drive state.
func (c *CCP) refreshStatusBar() {
	if c.statusBar == nil {
		return
	}
	c.statusBar.Update(c.driveSlots())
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
	parts := strings.Fields(args)
	drive, user := b.DriveUser()
	if len(parts) > 0 {
		fillFCB(mem, addrFCB1, parts[0], drive, user)
	}
	if len(parts) > 1 {
		fillFCB(mem, addrFCB2, parts[1], drive, user)
	}
}

func initFCB(mem *memory.Memory, addr uint16) {
	mem.Write(addr, 0)
	for i := uint16(1); i <= 11; i++ {
		mem.Write(addr+i, 0x20)
	}
	for i := uint16(12); i < 36; i++ {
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
