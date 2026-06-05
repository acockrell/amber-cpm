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

// SyncCommon mirrors the system page (0x0000–0x00FF) from bank 0 into all banks.
func (b *Banks) SyncCommon() {
	for i := 1; i < NumBanks; i++ {
		copy(b.banks[i][:0x100], b.banks[0][:0x100])
	}
}
