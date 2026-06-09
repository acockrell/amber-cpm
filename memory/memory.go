package memory

const Size = 65536

type Memory struct {
	data [Size]byte

	// Optional write hook fired AFTER every byte write. Used by the
	// memory-mapped video layer to mirror Osborne video RAM writes
	// (0xF000–0xFFFF) to the host terminal. Nil means no hook installed.
	writeHook func(addr uint16, val byte)
}

func New() *Memory { return &Memory{} }

// SetWriteHook registers a callback fired after every Write/Write16/Load.
// Pass nil to clear. The hook runs on the same goroutine as the write —
// keep it fast; defer rendering to a separate tick if needed.
func (m *Memory) SetWriteHook(fn func(addr uint16, val byte)) { m.writeHook = fn }

func (m *Memory) Read(addr uint16) byte { return m.data[addr] }
func (m *Memory) Write(addr uint16, val byte) {
	m.data[addr] = val
	if m.writeHook != nil {
		m.writeHook(addr, val)
	}
}

func (m *Memory) Read16(addr uint16) uint16 {
	return uint16(m.data[addr]) | uint16(m.data[addr+1])<<8
}

func (m *Memory) Write16(addr uint16, val uint16) {
	m.Write(addr, byte(val))
	m.Write(addr+1, byte(val>>8))
}

func (m *Memory) Load(addr uint16, data []byte) {
	copy(m.data[addr:], data)
	if m.writeHook != nil {
		for i, b := range data {
			m.writeHook(addr+uint16(i), b)
		}
	}
}

func (m *Memory) Slice(addr uint16, length int) []byte {
	return m.data[addr : int(addr)+length]
}
