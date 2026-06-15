// mkscratch creates or refreshes a blank CP/M raw image and writes files
// from a host directory onto it via the CP/M filesystem layer.
//
// Usage:
//
//	mkscratch -img tmp/ws-scratch.img -files tmp/ws-files \
//	          -tracks 40 -heads 1 -sectors 5 -secsize 1024
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/acockrell/amber-cpm/disk"
)

func main() {
	img := flag.String("img", "", "output raw image path")
	files := flag.String("files", "", "host directory whose files are written onto the image")
	tracks := flag.Int("tracks", 40, "tracks")
	heads := flag.Int("heads", 1, "heads")
	sectors := flag.Int("sectors", 5, "sectors per track")
	secsize := flag.Int("secsize", 1024, "bytes per sector")
	flag.Parse()

	if *img == "" {
		log.Fatal("-img is required")
	}

	geom := disk.Geometry{
		Tracks: *tracks, Heads: *heads, Sectors: *sectors, SectorSize: *secsize,
	}
	n := geom.TotalBytes()
	if err := os.MkdirAll(filepath.Dir(*img), 0o755); err != nil {
		log.Fatal(err)
	}
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = 0xE5
	}
	if err := os.WriteFile(*img, buf, 0o644); err != nil {
		log.Fatal(err)
	}

	if *files == "" {
		fmt.Printf("Created blank image %s (%d bytes)\n", *img, n)
		return
	}

	image, err := disk.OpenIMG(*img, false, geom)
	if err != nil {
		log.Fatal(err)
	}
	defer image.Close()

	params, ok := disk.KnownDPB(geom)
	if !ok {
		params = disk.DeriveParams(geom, 3)
	}
	drv := disk.NewDriveWithParams(image, params)

	entries, err := os.ReadDir(*files)
	if err != nil {
		log.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(*files, e.Name()))
		if err != nil {
			log.Fatal(err)
		}
		name := strings.ToUpper(e.Name())
		base, ext := name, ""
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
			base, ext = name[:dot], name[dot+1:]
		}
		var n8 [8]byte
		var e3 [3]byte
		copy(n8[:], "        ")
		copy(e3[:], "   ")
		copy(n8[:], base)
		copy(e3[:], ext)

		entry, idx, err := drv.FS.CreateFile(0, n8, e3)
		if err != nil {
			log.Fatalf("create %s: %v", name, err)
		}
		ents, idxs := []disk.DirEntry{entry}, []int{idx}
		for rec := 0; rec*128 < len(data); rec++ {
			chunk := make([]byte, 128)
			if c := copy(chunk, data[rec*128:]); c < 128 {
				for i := c; i < 128; i++ {
					chunk[i] = 0x1A
				}
			}
			ents, idxs, err = drv.FS.WriteRecord(ents, idxs, rec, chunk)
			if err != nil {
				log.Fatalf("write %s rec %d: %v", name, rec, err)
			}
		}
		fmt.Printf("wrote %s (%d bytes)\n", name, len(data))
	}
	fmt.Printf("done: %s\n", *img)
}
