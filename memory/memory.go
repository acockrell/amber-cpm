package memory

const Size = 65536

type Memory struct {
	data [Size]byte
}

func New() *Memory { return &Memory{} }

func (m *Memory) Read(addr uint16) byte        { return m.data[addr] }
func (m *Memory) Write(addr uint16, val byte)  { m.data[addr] = val }

func (m *Memory) Read16(addr uint16) uint16 {
	return uint16(m.data[addr]) | uint16(m.data[addr+1])<<8
}

func (m *Memory) Write16(addr uint16, val uint16) {
	m.data[addr] = byte(val)
	m.data[addr+1] = byte(val >> 8)
}

func (m *Memory) Load(addr uint16, data []byte) {
	copy(m.data[addr:], data)
}

func (m *Memory) Slice(addr uint16, length int) []byte {
	return m.data[addr : int(addr)+length]
}
