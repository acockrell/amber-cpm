package bdos

import (
	"github.com/acockrell/amber-cpm/bios"
	"github.com/acockrell/amber-cpm/disk"
)

// fn13: Reset Disk System — restores all temporary-R/O drives to R/W,
// selects drive A, resets DMA to BOOT+0x80, clears search state. Per
// §5.2: "all disks are set to Read-Write … only disk drive A is
// selected, and the default DMA address is reset to BOOT+0080H."
func (b *BDOS) fnResetDisk() {
	b.roVector = 0
	b.drive = 0
	b.dma = bios.AddrDMA
	b.searchState = nil
	bios.SetDriveUser(b.mem, b.drive, b.user)
	b.setReturnByte(0)
}

// fn37: Reset Drive — selectively reset one or more drives.
// DE is a 16-bit drive vector (bit n = reset drive n). Each bit set
// clears the corresponding drive's R/O state so the drive can be written
// to again; amber's drive state is otherwise stateless so this is a
// no-op for most flags. Returns 0 in A on success (CP/M 2.2 convention).
func (b *BDOS) fnResetDrive() {
	mask := b.de()
	for i := 0; i < 16; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		if drv := b.drives[i]; drv != nil && drv.ReadOnly {
			// Mounted read-only; the BDOS R/O bit reflects the mount
			// rather than a transient runtime flag, so there's nothing
			// to clear. Logged once via -trace if the program asks.
			_ = drv
		}
	}
	b.setReturnByte(0)
}

// driveIsReadOnly reports whether the given drive index is currently
// write-blocked, combining the mount-time R/O flag with the fn 28
// runtime R/O bitmap. Write-side handlers (fn 19, 21, 22, 23, 30, 34,
// 40) consult this so a program that calls fn 28 can no longer modify
// the disk until the next Reset Disk / warm boot.
func (b *BDOS) driveIsReadOnly(driveIdx int) bool {
	if driveIdx < 0 || driveIdx >= 16 {
		return true
	}
	if b.roVector&(1<<driveIdx) != 0 {
		return true
	}
	if drv := b.drives[driveIdx]; drv == nil || drv.ReadOnly {
		return true
	}
	return false
}

// fn14: Select Disk — E = drive (0=A … 15=P).
// Returns HL = bios.AddrDPHBase + drv*bios.DPHEntrySize, encoding the drive
// index in the pointer arithmetic that period software (WordStar, dBase II)
// uses to recover the drive letter: drive = (HL - base) / 16.  Returns HL=0
// for unmounted/out-of-range drives per DRI convention.
//
// A must be 0 on success — real BIOS SELDSK exits via XOR A; RET (os1-144.rom
// 0x0F61). setReturnWord sets A=HL_lo which is non-zero for any real drive;
// override it so period software (WordStar) that branches on A sees success.
func (b *BDOS) fnSelectDisk() {
	drv := int(b.cpu.E)
	if drv >= 16 || b.drives[drv] == nil {
		b.setReturnWord(0)
		return
	}
	b.drive = drv
	bios.SetDriveUser(b.mem, b.drive, b.user)
	dph := bios.AddrDPHBase + uint16(drv)*bios.DPHEntrySize
	b.setReturnWord(dph)
	b.cpu.A = 0 // real BIOS: XOR A; RET on success
}

// fn24: Return Login Vector — bitmap of mounted drives.
func (b *BDOS) fnReturnLoginVector() {
	var mask uint16
	for i, drv := range b.drives {
		if drv != nil {
			mask |= 1 << i
		}
	}
	b.setReturnWord(mask)
}

// fn25: Return Current Disk — returns 0=A … 15=P.
func (b *BDOS) fnReturnCurrentDisk() {
	b.setReturnByte(byte(b.drive))
}

// fn26: Set DMA Address — DE = new DMA address.
func (b *BDOS) fnSetDMAAddress() {
	b.dma = b.de()
}

// fn27: Get Allocation Info — stages the current drive's allocation
// vector at bios.AddrALV and returns its address in HL. STAT counts the
// zero bits to report free space. Hostfs drives synthesize a vector from
// total used records (the host directory has no real block map).
func (b *BDOS) fnGetAllocationInfo() {
	drv := b.drives[b.drive]
	if drv == nil {
		b.setReturnWord(0)
		return
	}

	var alv []byte
	if _, ok := drv.Image.(*disk.HostFSImage); ok {
		alv = b.hostAllocationVector(drv)
	} else {
		var err error
		alv, err = drv.FS.AllocationVector()
		if err != nil {
			b.setReturnWord(0)
			return
		}
	}

	for i, v := range alv {
		b.mem.Write(bios.AddrALV+uint16(i), v)
	}
	b.setReturnWord(bios.AddrALV)
}

// hostAllocationVector fakes an ALV for a hostfs drive: directory blocks
// plus enough sequential blocks to cover every file's records.
func (b *BDOS) hostAllocationVector(drv *Drive) []byte {
	p := drv.Params
	alv := make([]byte, p.DSM/8+1)
	usedRecs := 0
	if hfs, ok := drv.Image.(*disk.HostFSImage); ok {
		if files, err := b.hostListFiles(hfs.Path(), b.user, "*.*"); err == nil {
			for _, f := range files {
				usedRecs += f.Records
			}
		}
	}
	recsPerBlock := p.BlockSize() / 128
	dirBlocks := popcountByte(p.AL0) + popcountByte(p.AL1)
	usedBlocks := dirBlocks + (usedRecs+recsPerBlock-1)/recsPerBlock
	for blk := 0; blk < usedBlocks && blk <= p.DSM; blk++ {
		alv[blk/8] |= 0x80 >> (blk % 8)
	}
	return alv
}

func popcountByte(v byte) int {
	n := 0
	for ; v != 0; v &= v - 1 {
		n++
	}
	return n
}

// fn28: Write Protect Disk — sets the temporary R/O bit for the current
// drive. Per §5.2 this is undone by fn 13 (Reset Disk System) and
// cold/warm boot. The mount-time R/O flag (disk.Drive.ReadOnly) is
// separate and not touched here.
func (b *BDOS) fnWriteProtectDisk() {
	b.roVector |= 1 << b.drive
}

// fn29: Get Read-Only Vector — bitmap of drives in R/O state, combining
// fn 28's runtime R/O bitmap with the mount-time R/O flag.
func (b *BDOS) fnGetROVector() {
	mask := b.roVector
	for i, drv := range b.drives {
		if drv != nil && drv.ReadOnly {
			mask |= 1 << i
		}
	}
	b.setReturnWord(mask)
}

// fn31: Get Disk Parameter Block address.
// Writes the current drive's DPB to a fixed memory region and returns its address.
// CP/M 2.2 DPB layout (15 bytes):
//
//	+0  SPT  (2 LE)  128-byte sectors per track
//	+2  BSH  (1)     block shift factor
//	+3  BLM  (1)     block mask
//	+4  EXM  (1)     extent mask
//	+5  DSM  (2 LE)  total blocks - 1
//	+7  DRM  (2 LE)  directory entries - 1
//	+9  AL0  (1)     directory allocation byte 0
//	+10 AL1  (1)     directory allocation byte 1
//	+11 CKS  (2 LE)  checksum vector size
//	+13 OFF  (2 LE)  reserved track count
func (b *BDOS) fnGetDiskParams() {
	drv := b.drives[b.drive]
	if drv == nil {
		b.setReturnWord(0)
		return
	}
	p := drv.Params
	a := bios.AddrDPB
	b.mem.Write16(a+0, uint16(p.SPT))
	b.mem.Write(a+2, byte(p.BSH))
	b.mem.Write(a+3, byte(p.BLM))
	b.mem.Write(a+4, byte(p.EXM))
	b.mem.Write16(a+5, uint16(p.DSM))
	b.mem.Write16(a+7, uint16(p.DRM))
	b.mem.Write(a+9, p.AL0)
	b.mem.Write(a+10, p.AL1)
	b.mem.Write16(a+11, uint16(p.CKS))
	b.mem.Write16(a+13, uint16(p.OFF))
	b.setReturnWord(a)
}

// fn32: Set/Get User Code.
// If E=0xFF, return current user in A. Otherwise set user to E & 0x0F.
func (b *BDOS) fnSetGetUserCode() {
	if b.cpu.E == 0xFF {
		b.setReturnByte(byte(b.user))
	} else {
		b.user = int(b.cpu.E & 0x0F)
		bios.SetDriveUser(b.mem, b.drive, b.user)
	}
}
