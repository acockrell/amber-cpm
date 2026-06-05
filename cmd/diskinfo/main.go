// diskinfo prints geometry, directory, and can extract files from disk images.
package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"unicode"

	"github.com/acockrell/amber/disk"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: diskinfo <image.imd> [extract:<NAME.EXT>]")
		os.Exit(1)
	}

	path := os.Args[1]
	extract := ""
	if len(os.Args) >= 3 && strings.HasPrefix(os.Args[2], "extract:") {
		extract = strings.ToUpper(os.Args[2][8:])
	}

	img, err := disk.Open(path, true, nil)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer img.Close()

	g := img.Geometry()
	fmt.Printf("Geometry: %d tracks, %d heads, %d sec/trk, %d bytes/sec  (%d KB)\n",
		g.Tracks, g.Heads, g.Sectors, g.SectorSize, g.TotalBytes()/1024)

	sysT := detectSysTracks(img)
	params := disk.DeriveParams(g, sysT)
	fs := disk.NewFS(img, params)

	fmt.Printf("System tracks: %d  Block: %dKB  DSM: %d\n\n",
		sysT, params.BlockSize()/1024, params.DSM)

	if extract != "" {
		drv := disk.NewDrive(img, sysT)
		data, err := disk.ExtractFile(drv, 0, extract)
		if err != nil {
			log.Fatalf("extract %s: %v", extract, err)
		}
		printHex(extract, data[:min(len(data), 64)])
		return
	}

	files, err := fs.ListFiles(-1)
	if err != nil {
		log.Fatalf("list: %v", err)
	}
	for _, f := range files {
		attrs := ""
		if f.ReadOnly {
			attrs += " RO"
		}
		if f.System {
			attrs += " SYS"
		}
		fmt.Printf("  %-12s  %6d bytes%s\n", f.FullName(), f.Size(), attrs)
	}
}

func detectSysTracks(img disk.DiskImage) int {
	for sysT := 0; sysT <= 4; sysT++ {
		params := disk.DeriveParams(img.Geometry(), sysT)
		fs := disk.NewFS(img, params)
		entries, err := fs.ReadDirectory()
		if err != nil {
			continue
		}
		if countClean(entries) > 0 {
			return sysT
		}
	}
	return 0
}

func countClean(entries []disk.DirEntry) int {
	n := 0
	for _, e := range entries {
		if !e.IsActive() {
			continue
		}
		name := e.Filename()
		clean := true
		for _, ch := range name {
			if ch < 0x20 || ch > 0x7E {
				clean = false
				break
			}
		}
		if clean && len(strings.TrimSpace(name)) > 0 {
			n++
		}
	}
	return n
}

func isPrintableASCII(s string) bool {
	for _, r := range s {
		if r > 127 || (!unicode.IsPrint(r) && r != ' ') {
			return false
		}
	}
	return true
}

func printHex(label string, data []byte) {
	fmt.Printf("%s (first %d bytes):\n", label, len(data))
	for i, b := range data {
		if i%16 == 0 {
			fmt.Printf("  %04X:", i)
		}
		fmt.Printf(" %02X", b)
		if i%16 == 15 {
			fmt.Println()
		}
	}
	fmt.Println()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
