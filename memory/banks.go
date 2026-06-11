package memory

// Banks implements CP/M 3 bank switching.
// Bank 0: TPA (user programs, always visible 0x0000–0xFFFF)
// Bank 1: OS bank (BDOS+CCP+BIOS, swapped in during syscalls)
//
// In practice the emulator keeps both banks as full 64KB arrays
// and swaps the active pointer. The common memory region
// (0x0000–0x00FF system page) is mirrored into both banks.

const NumBanks = 2

type Banks struct {
	banks  [NumBanks][Size]byte
	active int
}

func NewBanks() *Banks { return &Banks{} }

func (b *Banks) Select(bank int) { b.active = bank & (NumBanks - 1) }
func (b *Banks) Active() int     { return b.active }

func (b *Banks) Read(addr uint16) byte       { return b.banks[b.active][addr] }
func (b *Banks) Write(addr uint16, val byte) { b.banks[b.active][addr] = val }

func (b *Banks) Read16(addr uint16) uint16 {
	return uint16(b.banks[b.active][addr]) | uint16(b.banks[b.active][addr+1])<<8
}

func (b *Banks) Write16(addr uint16, val uint16) {
	b.banks[b.active][addr] = byte(val)
	b.banks[b.active][addr+1] = byte(val >> 8)
}

// ReadBank reads from a specific bank regardless of active bank.
func (b *Banks) ReadBank(bank int, addr uint16) byte {
	return b.banks[bank&(NumBanks-1)][addr]
}

// LoadBank loads data into a specific bank.
func (b *Banks) LoadBank(bank int, addr uint16, data []byte) {
	copy(b.banks[bank&(NumBanks-1)][addr:], data)
}

// LoadActive loads data into the currently-active bank.
func (b *Banks) LoadActive(addr uint16, data []byte) {
	copy(b.banks[b.active][addr:], data)
}

// ActiveSlice returns a writable view into the active bank. The slice
// aliases the underlying array; callers must NOT retain it across a
// Select() call.
func (b *Banks) ActiveSlice(addr uint16, length int) []byte {
	return b.banks[b.active][addr : int(addr)+length]
}

// MoveBank copies count bytes from (srcBank, src) to (dstBank, dst).
// Backs the CP/M 3 BIOS MOVE entry and BDOS fn 50's bank-aware move.
// Overlapping regions within the same bank are handled correctly.
func (b *Banks) MoveBank(dstBank int, dst uint16, srcBank int, src uint16, count int) {
	if count <= 0 {
		return
	}
	dstB := dstBank & (NumBanks - 1)
	srcB := srcBank & (NumBanks - 1)
	if dstB == srcB && dst > src && int(dst) < int(src)+count {
		// Overlap forward — copy backwards.
		for i := count - 1; i >= 0; i-- {
			b.banks[dstB][int(dst)+i] = b.banks[srcB][int(src)+i]
		}
		return
	}
	for i := 0; i < count; i++ {
		b.banks[dstB][int(dst)+i] = b.banks[srcB][int(src)+i]
	}
}

// SyncCommon mirrors regions that every bank must agree on from bank 0
// into all other banks:
//
//   - 0x0000–0x00FF: system page (warm-boot JP at 0x0000, CALL-5 BDOS
//     vector at 0x0005, IOBYTE at 0x0003, drive/user at 0x0004, DMA at
//     0x0080, default FCBs at 0x005C / 0x006C, command tail).
//   - 0xD300–0xD310: relocated BDOS entry trap (bios.AddrBDOSEntry =
//     0xD306) that the CALL-5 JP lands on.
//   - 0xE100–0xE200: BIOS jump table + DPB/ALV staging installed by
//     `bios.Init` and BDOS fns 27/31. Without
//     this, a program that runs in bank ≠ 0 lands on zeros when it
//     JPs to the BIOS entry vector.
//
// Call once after bios.Init has populated bank 0.
func (b *Banks) SyncCommon() {
	for i := 1; i < NumBanks; i++ {
		copy(b.banks[i][:0x100], b.banks[0][:0x100])
		copy(b.banks[i][0xD300:0xD310], b.banks[0][0xD300:0xD310])
		copy(b.banks[i][0xE100:0xE200], b.banks[0][0xE100:0xE200])
	}
}
