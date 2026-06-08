// extract dumps a file from a CP/M disk image to stdout.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/acockrell/amber-cpm/disk"
)

func main() {
	imgPath := flag.String("img", "", "disk image")
	name    := flag.String("file", "", "filename (e.g. DATE.COM)")
	sysTrk  := flag.Int("sys", 0, "system tracks (0=auto)")
	hexDump := flag.Bool("hex", false, "hex dump instead of raw")
	offset  := flag.Int("off", 0, "start offset for hex dump")
	length  := flag.Int("len", 64, "bytes to hex dump")
	flag.Parse()

	if *imgPath == "" || *name == "" {
		fmt.Fprintln(os.Stderr, "usage: extract -img <disk.imd> -file <NAME.COM> [-hex -off N -len N]")
		os.Exit(1)
	}

	img, err := disk.Open(*imgPath, true, nil)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer img.Close()

	sysT := *sysTrk
	if sysT == 0 {
		sysT = disk.DetectSystemTracks(img)
	}
	drv := disk.NewDrive(img, sysT)

	upper := strings.ToUpper(*name)
	data, err := disk.ExtractFile(drv, 0, upper)
	if err != nil {
		log.Fatalf("extract %s: %v", upper, err)
	}

	if *hexDump {
		end := *offset + *length
		if end > len(data) {
			end = len(data)
		}
		fmt.Fprintf(os.Stderr, "%s: %d bytes, dumping [0x%04X..0x%04X]\n", upper, len(data), *offset, end)
		for i := *offset; i < end; i++ {
			if (i-*offset)%16 == 0 {
				fmt.Printf("\n  [%04X] %04X: ", i, 0x0100+i)
			}
			fmt.Printf("%02X ", data[i])
		}
		fmt.Println()
	} else {
		os.Stdout.Write(data)
	}
}
