package ccp

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/acockrell/amber-cpm/bdos"
)

// DIR [d:][pattern]
func (c *CCP) cmdDIR(args string) {
	drive, user := c.bdos.DriveUser()
	pattern := "*.*"
	if args != "" {
		pattern = args
	}
	drv, pat := parseDrivePattern(pattern, drive)

	files, err := c.bdos.ListFiles(drv, user, pat)
	if err != nil || len(files) == 0 {
		fmt.Fprint(bdos.Console(), "\r\nNo file\r\n")
		return
	}

	// Real CP/M 2.2 prints 4 entries per line (16 columns each, 62
	// wide) — wider than narrow displays like the Osborne 1's 52
	// columns, where the real machine relied on its 128-column logical
	// screen with hardware horizontal scrolling. amber's viewport has
	// no horizontal scroll, so fit the line to the display instead of
	// wrapping mid-name.
	perLine := 4
	if c.columns > 0 {
		for perLine > 1 && perLine*16-2 > c.columns {
			perLine--
		}
	}

	fmt.Fprintf(bdos.Console(), "\r\n")
	col := 0
	for _, f := range files {
		name := fmt.Sprintf("%-8s %-3s", f.Name, f.Ext)
		fmt.Fprintf(bdos.Console(), "%-14s", name)
		col++
		if col == perLine {
			fmt.Fprint(bdos.Console(), "\r\n")
			col = 0
		} else {
			fmt.Fprint(bdos.Console(), "  ")
		}
	}
	if col != 0 {
		fmt.Fprint(bdos.Console(), "\r\n")
	}
}

// ERA [d:]pattern
func (c *CCP) cmdERA(args string) {
	if args == "" {
		fmt.Fprint(bdos.Console(), "\r\n")
		return
	}
	drive, user := c.bdos.DriveUser()
	drv, pat := parseDrivePattern(args, drive)

	n, err := c.bdos.DeleteFiles(drv, user, pat)
	if err != nil || n == 0 {
		fmt.Fprint(bdos.Console(), "\r\nNo file\r\n")
		return
	}
	fmt.Fprint(bdos.Console(), "\r\n")
}

// TYPE [d:]filename
func (c *CCP) cmdTYPE(args string) {
	if args == "" {
		fmt.Fprint(bdos.Console(), "\r\n")
		return
	}
	drive, user := c.bdos.DriveUser()
	drv, name := parseDrivePattern(args, drive)

	data, err := c.bdos.LoadFileByName(drv, user, name)
	if err != nil {
		fmt.Fprintf(bdos.Console(), "\r\nCan't open %s\r\n", args)
		return
	}

	fmt.Fprint(bdos.Console(), "\r\n")
	for _, b := range data {
		if b == 0x1A { // CP/M EOF
			break
		}
		if b == '\r' {
			continue // suppress bare CR; \n will do CRLF
		}
		if b == '\n' {
			fmt.Fprint(bdos.Console(), "\r\n")
		} else {
			fmt.Fprintf(bdos.Console(), "%c", b)
		}
	}
	fmt.Fprint(bdos.Console(), "\r\n")
}

// REN newname=oldname
func (c *CCP) cmdREN(args string) {
	eq := strings.IndexByte(args, '=')
	if eq < 0 {
		fmt.Fprint(bdos.Console(), "\r\n")
		return
	}
	newName := strings.TrimSpace(args[:eq])
	oldName := strings.TrimSpace(args[eq+1:])
	if newName == "" || oldName == "" {
		fmt.Fprint(bdos.Console(), "\r\n")
		return
	}

	drive, user := c.bdos.DriveUser()
	if err := c.bdos.RenameFile(drive, user, oldName, newName); err != nil {
		fmt.Fprintf(bdos.Console(), "\r\nCan't rename\r\n")
		return
	}
	fmt.Fprint(bdos.Console(), "\r\n")
}

// SAVE n filename  — save n 256-byte pages of TPA to file
func (c *CCP) cmdSAVE(args string) {
	parts := strings.Fields(args)
	if len(parts) < 2 {
		fmt.Fprint(bdos.Console(), "\r\n")
		return
	}
	pages, err := strconv.Atoi(parts[0])
	if err != nil || pages < 0 {
		fmt.Fprint(bdos.Console(), "\r\n")
		return
	}
	name := parts[1]
	size := pages * 256
	data := c.mem.Slice(addrTPA, size)

	drive, user := c.bdos.DriveUser()
	if err := c.bdos.SaveFile(drive, user, name, data); err != nil {
		fmt.Fprintf(bdos.Console(), "\r\nCan't save\r\n")
		return
	}
	fmt.Fprint(bdos.Console(), "\r\n")
}

// USER [n]
func (c *CCP) cmdUSER(args string) {
	drive, user := c.bdos.DriveUser()
	if args == "" {
		fmt.Fprintf(bdos.Console(), "\r\nUser: %d\r\n", user)
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(args))
	if err != nil || n < 0 || n > 15 {
		fmt.Fprint(bdos.Console(), "\r\n")
		return
	}
	c.bdos.SetDriveUser(drive, n)
	fmt.Fprint(bdos.Console(), "\r\n")
}
