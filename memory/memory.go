package memory

const Size = 65536

type Memory struct {
	data [Size]byte

	// Optional write hook fired AFTER every byte write. Used by the
	// memory-mapped video layer to mirror Osborne video RAM writes
	// (0xF000–0xFFFF) to the host terminal. Nil means no hook installed.
	writeHook func(addr uint16, val byte)

	// Optional debug hooks, independent of writeHook so the debugger's
	// watchpoints never displace the video mirror. readHook fires on
	// every Read — including instruction fetches; debug consumers
	// filter by address range. Installed by the -debug-socket layer.
	readHook       func(addr uint16)
	debugWriteHook func(addr uint16, val byte)

	// Optional hardware bus interceptors (Osborne shadow bank: monitor
	// ROM, memory-mapped I/O, dim-attribute plane). busRead returning
	// ok=true overrides the value; busWrite returning true consumes the
	// write (it must NOT also land in RAM — real hardware has no RAM
	// access in those states). Nil for every non-Osborne profile.
	busRead  func(addr uint16) (byte, bool)
	busWrite func(addr uint16, val byte) bool

	// Optional banked backend. When non-nil, Read/Write route through
	// banks.active so a SELMEM/SETBNK bank switch redirects CPU memory
	// access atomically — no swap of the underlying array, no aliasing
	// hazards in the middle of an instruction. When nil, the flat
	// `data` array is the canonical store. Set via SetBanks; defaults
	// to nil so non-banked machines (osborne-1, osborne-1a, kaypro,
	// generic, …) behave bit-identically to the pre-banks code.
	banks *Banks
}

func New() *Memory { return &Memory{} }

// NewBanked returns a Memory whose Read/Write route through a fresh
// *Banks backend. The flat `data` array is unused in this mode.
// Callers needing direct bank operations (`LoadBank`, `SyncCommon`)
// reach the Banks via `Memory.Banks()`.
func NewBanked() *Memory {
	m := &Memory{}
	m.banks = NewBanks()
	return m
}

// SetBanks attaches a banked backend (or detaches with nil).
// Existing flat data is NOT migrated — callers that flip this mid-run
// are responsible for repopulating bank 0 if needed. Real use is
// once-at-startup based on the machine profile.
func (m *Memory) SetBanks(b *Banks) { m.banks = b }

// Banks returns the attached *Banks (nil for flat memory).
func (m *Memory) Banks() *Banks { return m.banks }

// SetWriteHook registers a callback fired after every Write/Write16/Load.
// Pass nil to clear. The hook runs on the same goroutine as the write —
// keep it fast; defer rendering to a separate tick if needed.
func (m *Memory) SetWriteHook(fn func(addr uint16, val byte)) { m.writeHook = fn }

// SetDebugHooks installs the debugger's read/write taps (nil clears).
// Separate from SetWriteHook so watchpoints and the video mirror coexist.
func (m *Memory) SetDebugHooks(read func(addr uint16), write func(addr uint16, val byte)) {
	m.readHook = read
	m.debugWriteHook = write
}

// SetBus installs the hardware-bus interceptors (nil clears).
func (m *Memory) SetBus(read func(addr uint16) (byte, bool), write func(addr uint16, val byte) bool) {
	m.busRead = read
	m.busWrite = write
}

func (m *Memory) Read(addr uint16) byte {
	if m.readHook != nil {
		m.readHook(addr)
	}
	if m.busRead != nil {
		if v, ok := m.busRead(addr); ok {
			return v
		}
	}
	if m.banks != nil {
		return m.banks.Read(addr)
	}
	return m.data[addr]
}
func (m *Memory) Write(addr uint16, val byte) {
	if m.debugWriteHook != nil {
		m.debugWriteHook(addr, val)
	}
	if m.busWrite != nil && m.busWrite(addr, val) {
		return
	}
	if m.banks != nil {
		m.banks.Write(addr, val)
	} else {
		m.data[addr] = val
	}
	if m.writeHook != nil {
		m.writeHook(addr, val)
	}
}

func (m *Memory) Read16(addr uint16) uint16 {
	return uint16(m.Read(addr)) | uint16(m.Read(addr+1))<<8
}

func (m *Memory) Write16(addr uint16, val uint16) {
	m.Write(addr, byte(val))
	m.Write(addr+1, byte(val>>8))
}

func (m *Memory) Load(addr uint16, data []byte) {
	if m.banks != nil {
		m.banks.LoadActive(addr, data)
	} else {
		copy(m.data[addr:], data)
	}
	if m.writeHook != nil {
		for i, b := range data {
			m.writeHook(addr+uint16(i), b)
		}
	}
}

// Slice returns a writable view into the active bank (or flat data).
// Callers MUST NOT hold the slice across a bank switch — it will alias
// stale data. In practice the only consumers are BDOS DMA buffers held
// for a single syscall.
func (m *Memory) Slice(addr uint16, length int) []byte {
	if m.banks != nil {
		return m.banks.ActiveSlice(addr, length)
	}
	return m.data[addr : int(addr)+length]
}
