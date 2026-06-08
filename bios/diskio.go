package bios

import (
	"fmt"

	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

// DiskIO holds the BIOS disk I/O state machine and provides the disk-related
// Handlers callbacks. It bridges between the Z80 BIOS calls and the Go disk layer.
type DiskIO struct {
	drives [16]*disk.Drive
	mem    *memory.Memory

	// BIOS disk registers (set by SELDSK/SETTRK/SETSEC/SETDMA)
	drive  int
	track  int
	sector int
	dma    uint16

	// Sector translation tables — nil means no translation
	secTrans [16][]int
}

// NewDiskIO creates a DiskIO instance.
func NewDiskIO(mem *memory.Memory) *DiskIO {
	return &DiskIO{mem: mem, dma: uint16(AddrDMA)}
}

// Mount attaches a drive (0=A … 15=P).
func (d *DiskIO) Mount(idx int, drv *disk.Drive) {
	if idx >= 0 && idx < 16 {
		d.drives[idx] = drv
	}
}

// Drive returns the mounted drive at index.
func (d *DiskIO) Drive(idx int) *disk.Drive {
	if idx < 0 || idx >= 16 {
		return nil
	}
	return d.drives[idx]
}

// Handlers returns the bios.Handlers disk callbacks for use with bios.Init.
func (d *DiskIO) Handlers() Handlers {
	return Handlers{
		HOME: d.home,
		SELDSK: d.seldsk,
		SETTRK: func(track int) { d.track = track },
		SETSEC: func(sector int) { d.sector = sector },
		SETDMA: func(addr uint16) { d.dma = addr },
		READ:   d.read,
		WRITE:  d.write,
		SECTRAN: d.sectran,
	}
}

func (d *DiskIO) home() { d.track = 0 }

func (d *DiskIO) seldsk(driveIdx, flags int) uint16 {
	if driveIdx < 0 || driveIdx >= 16 || d.drives[driveIdx] == nil {
		return 0 // 0 = error: drive not available
	}
	d.drive = driveIdx
	// Return non-zero (DPH address placeholder) to indicate success.
	// Real CP/M 3 expects a Disk Parameter Header address here.
	// We return a placeholder; our BDOS doesn't use the real DPH.
	return 0x0100
}

func (d *DiskIO) read() byte {
	drv := d.drives[d.drive]
	if drv == nil {
		return 1
	}

	// BIOS sector is 1-based; physical sector from BIOS sector number
	data, err := drv.Image.ReadSector(d.track, 0, d.sector)
	if err != nil {
		fmt.Printf("\r\nBIOS READ error track=%d sec=%d: %v\r\n", d.track, d.sector, err)
		return 1
	}

	// Copy to DMA — pad or truncate to 128 bytes (logical sector size)
	buf := make([]byte, 128)
	copy(buf, data)
	d.mem.Load(d.dma, buf)
	return 0
}

func (d *DiskIO) write(typ int) byte {
	drv := d.drives[d.drive]
	if drv == nil || drv.ReadOnly {
		return 1
	}

	buf := make([]byte, drv.Image.Geometry().SectorSize)
	copy(buf, d.mem.Slice(d.dma, 128))

	if err := drv.Image.WriteSector(d.track, 0, d.sector, buf); err != nil {
		fmt.Printf("\r\nBIOS WRITE error: %v\r\n", err)
		return 1
	}
	return 0
}

func (d *DiskIO) sectran(logSec, tableAddr int) int {
	// If no translation table, return 1-based physical sector = logical + 1
	if tableAddr == 0 || d.drive >= len(d.secTrans) || d.secTrans[d.drive] == nil {
		return logSec + 1
	}
	t := d.secTrans[d.drive]
	if logSec < len(t) {
		return t[logSec]
	}
	return logSec + 1
}

// Unmount removes a drive from the DiskIO layer.
func (d *DiskIO) Unmount(idx int) {
	if idx >= 0 && idx < 16 {
		d.drives[idx] = nil
	}
}

// RemountDrive replaces a drive in the DiskIO layer.
func (d *DiskIO) RemountDrive(idx int, drv *disk.Drive) {
	if idx >= 0 && idx < 16 {
		d.drives[idx] = drv
	}
}

// ReadBootTrack reads the first sector of track 0 (the cold boot loader).
// Returns up to 128 bytes of bootstrap code.
func (d *DiskIO) ReadBootTrack(driveIdx int) ([]byte, error) {
	drv := d.drives[driveIdx]
	if drv == nil {
		return nil, fmt.Errorf("drive %c not mounted", 'A'+driveIdx)
	}
	data, err := drv.Image.ReadSector(0, 0, 1)
	if err != nil {
		return nil, fmt.Errorf("boot sector read: %w", err)
	}
	if len(data) > 128 {
		data = data[:128]
	}
	return data, nil
}
