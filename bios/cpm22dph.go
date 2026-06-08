package bios

import (
	"github.com/acockrell/amber-cpm/disk"
	"github.com/acockrell/amber-cpm/memory"
)

// CP/M 2.2 BIOS data structure layout, installed into RAM above the BIOS
// jump table during real-disk boot. The disk-resident BDOS calls SELDSK
// and dereferences the DPH it returns to find the DPB (geometry), the
// shared directory buffer, and per-drive ALV/CSV scratch.
//
// Memory map (workArea = biosBase + 0x40, well clear of the 17-entry × 3
// = 51-byte jump table at biosBase..biosBase+0x33):
//
//	workArea + 0x00 : DIRBUF (128 bytes, shared across drives)
//	workArea + 0x80 : DPB    (15 bytes; shared — all amber drives present
//	                          the same geometry to BDOS for now)
//	workArea + 0x90 : per-drive area, 0x40 bytes per drive:
//	                    +0x00 DPH (16 bytes)
//	                    +0x10 ALV (allocation vector; ≤32 bytes for the
//	                                disks we care about)
//	                    +0x30 CSV (checksum vector; sized by CKS)
const (
	dphWorkOffset = uint16(0x40)
	dphDirBufOff  = uint16(0x00)
	dphDPBOff     = uint16(0x80)
	dphDriveBase  = uint16(0x90)
	dphSlotSize   = uint16(0x40)
)

// DPHResult records the DPH address installed for each drive index.
// Indices not in the result were not installed (drive unmounted).
type DPHResult map[int]uint16

// InstallCPM22DPH lays out CP/M 2.2 DPH/DPB/ALV/CSV structures starting at
// biosBase + dphWorkOffset and returns the DPH address for each mounted
// drive. The disk-resident BDOS reads these via SELDSK.
func InstallCPM22DPH(mem *memory.Memory, biosBase uint16, drives [16]*disk.Drive) DPHResult {
	workArea := biosBase + dphWorkOffset

	// We use the first mounted drive's geometry to populate the shared DPB.
	// All drives mounted at boot must share geometry for this to be correct;
	// a future change can give each drive its own DPB at +0x18 of its slot.
	var firstParams *disk.DiskParams
	for _, drv := range drives {
		if drv != nil {
			p := drv.Params
			firstParams = &p
			break
		}
	}
	if firstParams == nil {
		return DPHResult{}
	}

	dpbAddr := workArea + dphDPBOff
	writeDPB(mem, dpbAddr, *firstParams)

	dirbufAddr := workArea + dphDirBufOff
	// Zero the dir buffer — BDOS overwrites on first read.
	for i := uint16(0); i < 128; i++ {
		mem.Write(dirbufAddr+i, 0)
	}

	out := DPHResult{}
	for idx, drv := range drives {
		if drv == nil {
			continue
		}
		slot := workArea + dphDriveBase + uint16(idx)*dphSlotSize
		dphAddr := slot + 0x00
		alvAddr := slot + 0x10
		csvAddr := slot + 0x30
		writeDPH(mem, dphAddr, dirbufAddr, dpbAddr, csvAddr, alvAddr)
		zero(mem, alvAddr, 0x20)
		zero(mem, csvAddr, 0x10)
		out[idx] = dphAddr
	}
	return out
}

// writeDPB writes a 15-byte CP/M 2.2 Disk Parameter Block at addr.
func writeDPB(mem *memory.Memory, addr uint16, p disk.DiskParams) {
	w8 := func(off uint16, v byte) { mem.Write(addr+off, v) }
	w16 := func(off uint16, v uint16) {
		mem.Write(addr+off, byte(v))
		mem.Write(addr+off+1, byte(v>>8))
	}
	w16(0x00, uint16(p.SPT))
	w8(0x02, byte(p.BSH))
	w8(0x03, byte(p.BLM))
	w8(0x04, byte(p.EXM))
	w16(0x05, uint16(p.DSM))
	w16(0x07, uint16(p.DRM))
	w8(0x09, p.AL0)
	w8(0x0A, p.AL1)
	w16(0x0B, uint16(p.CKS))
	w16(0x0D, uint16(p.OFF))
}

// writeDPH writes a 16-byte CP/M 2.2 Disk Parameter Header at addr.
// xlt = sector translate table address (0 = no translation; BDOS calls
// BIOS SECTRAN, which uses our DiskIO.sectran).
func writeDPH(mem *memory.Memory, addr, dirbuf, dpb, csv, alv uint16) {
	w16 := func(off uint16, v uint16) {
		mem.Write(addr+off, byte(v))
		mem.Write(addr+off+1, byte(v>>8))
	}
	w16(0x00, 0) // XLT (translation handled by BIOS SECTRAN)
	w16(0x02, 0) // BDOS scratch 1
	w16(0x04, 0) // BDOS scratch 2
	w16(0x06, 0) // BDOS scratch 3
	w16(0x08, dirbuf)
	w16(0x0A, dpb)
	w16(0x0C, csv)
	w16(0x0E, alv)
}

func zero(mem *memory.Memory, addr, n uint16) {
	for i := uint16(0); i < n; i++ {
		mem.Write(addr+i, 0)
	}
}
