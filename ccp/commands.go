package ccp

import (
	"fmt"
	"strconv"
	"strings"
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
		fmt.Print("\r\nNo file\r\n")
		return
	}

	fmt.Printf("\r\n")
	col := 0
	for _, f := range files {
		name := fmt.Sprintf("%-8s %-3s", f.Name, f.Ext)
		fmt.Printf("%-14s", name)
		col++
		if col == 4 {
			fmt.Print("\r\n")
			col = 0
		} else {
			fmt.Print("  ")
		}
	}
	if col != 0 {
		fmt.Print("\r\n")
	}
}

// ERA [d:]pattern
func (c *CCP) cmdERA(args string) {
	if args == "" {
		fmt.Print("\r\n")
		return
	}
	drive, user := c.bdos.DriveUser()
	drv, pat := parseDrivePattern(args, drive)

	n, err := c.bdos.DeleteFiles(drv, user, pat)
	if err != nil || n == 0 {
		fmt.Print("\r\nNo file\r\n")
		return
	}
	fmt.Print("\r\n")
}

// TYPE [d:]filename
func (c *CCP) cmdTYPE(args string) {
	if args == "" {
		fmt.Print("\r\n")
		return
	}
	drive, user := c.bdos.DriveUser()
	drv, name := parseDrivePattern(args, drive)

	data, err := c.bdos.LoadFileByName(drv, user, name)
	if err != nil {
		fmt.Printf("\r\nCan't open %s\r\n", args)
		return
	}

	fmt.Print("\r\n")
	for _, b := range data {
		if b == 0x1A { // CP/M EOF
			break
		}
		if b == '\r' {
			continue // suppress bare CR; \n will do CRLF
		}
		if b == '\n' {
			fmt.Print("\r\n")
		} else {
			fmt.Printf("%c", b)
		}
	}
	fmt.Print("\r\n")
}

// REN newname=oldname
func (c *CCP) cmdREN(args string) {
	eq := strings.IndexByte(args, '=')
	if eq < 0 {
		fmt.Print("\r\n")
		return
	}
	newName := strings.TrimSpace(args[:eq])
	oldName := strings.TrimSpace(args[eq+1:])
	if newName == "" || oldName == "" {
		fmt.Print("\r\n")
		return
	}

	drive, user := c.bdos.DriveUser()
	if err := c.bdos.RenameFile(drive, user, oldName, newName); err != nil {
		fmt.Printf("\r\nCan't rename\r\n")
		return
	}
	fmt.Print("\r\n")
}

// SAVE n filename  — save n 256-byte pages of TPA to file
func (c *CCP) cmdSAVE(args string) {
	parts := strings.Fields(args)
	if len(parts) < 2 {
		fmt.Print("\r\n")
		return
	}
	pages, err := strconv.Atoi(parts[0])
	if err != nil || pages < 0 {
		fmt.Print("\r\n")
		return
	}
	name := parts[1]
	size := pages * 256
	data := c.mem.Slice(addrTPA, size)

	drive, user := c.bdos.DriveUser()
	if err := c.bdos.SaveFile(drive, user, name, data); err != nil {
		fmt.Printf("\r\nCan't save\r\n")
		return
	}
	fmt.Print("\r\n")
}

// USER [n]
func (c *CCP) cmdUSER(args string) {
	drive, user := c.bdos.DriveUser()
	if args == "" {
		fmt.Printf("\r\nUser: %d\r\n", user)
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(args))
	if err != nil || n < 0 || n > 15 {
		fmt.Print("\r\n")
		return
	}
	c.bdos.SetDriveUser(drive, n)
	fmt.Print("\r\n")
}
