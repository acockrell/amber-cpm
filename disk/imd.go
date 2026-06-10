package disk

import (
	"bytes"
	"fmt"
	"os"
)

// imdImage implements DiskImage for ImageDisk (.IMD) files.
type imdImage struct {
	path     string
	readOnly bool
	geom     Geometry
	tracks   []imdTrack
	header   []byte // original ASCII header including the 0x1A terminator
}

type imdTrack struct {
	mode     byte
	cylinder int
	head     int
	sizeCode byte
	cylMap   []byte // nil when the track has no cylinder map
	headMap  []byte // nil when the track has no head map
	sectors  []imdSector
}

type imdSector struct {
	id       int    // sector ID from numbering map
	cylinder int    // actual cylinder (may differ from track cylinder)
	head     int    // actual head (may differ from track head)
	data     []byte // nil if unavailable; len == sector size
	deleted  bool
	hasError bool
}

// Sector size lookup: code 0→128, 1→256, 2→512, 3→1024, 4→2048, 5→4096, 6→8192
var imdSectorSizes = [7]int{128, 256, 512, 1024, 2048, 4096, 8192}

func imdSectorSize(code byte) (int, error) {
	if int(code) >= len(imdSectorSizes) {
		return 0, fmt.Errorf("IMD: unknown sector size code %d", code)
	}
	return imdSectorSizes[code], nil
}

func OpenIMD(path string, readOnly bool) (*imdImage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("IMD open %q: %w", path, err)
	}

	// Find end of ASCII header (0x1A terminator)
	sep := bytes.IndexByte(data, 0x1A)
	if sep < 0 {
		return nil, fmt.Errorf("IMD %q: missing header terminator", path)
	}
	buf := data[sep+1:]

	img := &imdImage{path: path, readOnly: readOnly}
	img.header = make([]byte, sep+1)
	copy(img.header, data[:sep+1])
	if err := img.parse(buf); err != nil {
		return nil, fmt.Errorf("IMD %q: %w", path, err)
	}
	img.buildGeometry()
	return img, nil
}

func (img *imdImage) parse(buf []byte) error {
	pos := 0
	read := func(n int) ([]byte, error) {
		if pos+n > len(buf) {
			return nil, fmt.Errorf("unexpected EOF at offset %d", pos)
		}
		out := buf[pos : pos+n]
		pos += n
		return out, nil
	}
	readByte := func() (byte, error) {
		b, err := read(1)
		if err != nil {
			return 0, err
		}
		return b[0], nil
	}

	for pos < len(buf) {
		hdr, err := read(5)
		if err != nil {
			return err
		}
		mode := hdr[0]
		cylinder := int(hdr[1])
		headByte := hdr[2]
		numSectors := int(hdr[3])
		sizeCode := hdr[4]

		hasCylMap := headByte&0x80 != 0
		hasHeadMap := headByte&0x40 != 0
		head := int(headByte & 0x3F)

		sectorSize, err := imdSectorSize(sizeCode)
		if err != nil {
			return err
		}

		numMap, err := read(numSectors)
		if err != nil {
			return fmt.Errorf("track %d/%d: sector numbering map: %w", cylinder, head, err)
		}

		var cylMap, headMap []byte
		if hasCylMap {
			if cylMap, err = read(numSectors); err != nil {
				return fmt.Errorf("track %d/%d: cylinder map: %w", cylinder, head, err)
			}
		}
		if hasHeadMap {
			if headMap, err = read(numSectors); err != nil {
				return fmt.Errorf("track %d/%d: head map: %w", cylinder, head, err)
			}
		}

		track := imdTrack{
			mode:     mode,
			cylinder: cylinder,
			head:     head,
			sizeCode: sizeCode,
			cylMap:   cylMap,
			headMap:  headMap,
			sectors:  make([]imdSector, numSectors),
		}

		for i := 0; i < numSectors; i++ {
			sec := imdSector{id: int(numMap[i]), cylinder: cylinder, head: head}
			if hasCylMap {
				sec.cylinder = int(cylMap[i])
			}
			if hasHeadMap {
				sec.head = int(headMap[i])
			}

			typ, err := readByte()
			if err != nil {
				return fmt.Errorf("track %d/%d sector %d: type: %w", cylinder, head, i, err)
			}

			switch typ {
			case 0x00: // unavailable
			case 0x01, 0x03, 0x05, 0x07: // normal data (various DAM/error flags)
				sec.deleted = typ == 0x03 || typ == 0x07
				sec.hasError = typ == 0x05 || typ == 0x07
				raw, err := read(sectorSize)
				if err != nil {
					return fmt.Errorf("track %d/%d sector %d: data: %w", cylinder, head, i, err)
				}
				sec.data = make([]byte, sectorSize)
				copy(sec.data, raw)
			case 0x02, 0x04, 0x06, 0x08: // compressed
				sec.deleted = typ == 0x04 || typ == 0x08
				sec.hasError = typ == 0x06 || typ == 0x08
				fill, err := readByte()
				if err != nil {
					return fmt.Errorf("track %d/%d sector %d: fill: %w", cylinder, head, i, err)
				}
				sec.data = bytes.Repeat([]byte{fill}, sectorSize)
			default:
				return fmt.Errorf("track %d/%d sector %d: unknown type 0x%02X", cylinder, head, i, typ)
			}

			track.sectors[i] = sec
		}

		img.tracks = append(img.tracks, track)
	}
	return nil
}

// buildGeometry infers geometry from the track data.
func (img *imdImage) buildGeometry() {
	maxCyl, maxHead, maxSec := 0, 0, 0
	secSize := 0
	for _, t := range img.tracks {
		if t.cylinder > maxCyl {
			maxCyl = t.cylinder
		}
		if t.head > maxHead {
			maxHead = t.head
		}
		if len(t.sectors) > maxSec {
			maxSec = len(t.sectors)
		}
		for _, s := range t.sectors {
			if s.data != nil && len(s.data) > secSize {
				secSize = len(s.data)
			}
		}
	}
	img.geom = Geometry{
		Tracks:     maxCyl + 1,
		Heads:      maxHead + 1,
		Sectors:    maxSec,
		SectorSize: secSize,
	}
}

func (img *imdImage) findSector(track, head, sector int) (*imdSector, error) {
	for i := range img.tracks {
		t := &img.tracks[i]
		if t.cylinder != track || t.head != head {
			continue
		}
		for j := range t.sectors {
			if t.sectors[j].id == sector {
				return &t.sectors[j], nil
			}
		}
	}
	return nil, fmt.Errorf("IMD: sector not found track=%d head=%d sector=%d", track, head, sector)
}

func (img *imdImage) ReadSector(track, head, sector int) ([]byte, error) {
	s, err := img.findSector(track, head, sector)
	if err != nil {
		return nil, err
	}
	if s.data == nil {
		return nil, fmt.Errorf("IMD: sector data unavailable track=%d head=%d sector=%d", track, head, sector)
	}
	out := make([]byte, len(s.data))
	copy(out, s.data)
	return out, nil
}

func (img *imdImage) WriteSector(track, head, sector int, data []byte) error {
	if img.readOnly {
		return fmt.Errorf("IMD: image is read-only")
	}
	s, err := img.findSector(track, head, sector)
	if err != nil {
		return err
	}
	if len(data) != len(s.data) {
		return fmt.Errorf("IMD: write size mismatch: got %d, want %d", len(data), len(s.data))
	}
	copy(s.data, data)
	// CP/M write rates are tiny (a sector per BDOS call at most) and
	// period images are ≤ a few hundred KB, so rewriting the whole file
	// per sector write is cheap and keeps the image durable without a
	// flush-on-exit hook.
	return img.flush()
}

// flush serialises the image back to its file. The original ASCII header
// is preserved verbatim; sectors whose bytes are uniform are written as
// compressed records (type+fill), everything else as normal data — the
// same choices ImageDisk itself makes.
func (img *imdImage) flush() error {
	var out bytes.Buffer
	out.Write(img.header)
	for ti := range img.tracks {
		t := &img.tracks[ti]
		headByte := byte(t.head & 0x3F)
		if t.cylMap != nil {
			headByte |= 0x80
		}
		if t.headMap != nil {
			headByte |= 0x40
		}
		out.Write([]byte{t.mode, byte(t.cylinder), headByte, byte(len(t.sectors)), t.sizeCode})
		for _, s := range t.sectors {
			out.WriteByte(byte(s.id))
		}
		if t.cylMap != nil {
			out.Write(t.cylMap)
		}
		if t.headMap != nil {
			out.Write(t.headMap)
		}
		for si := range t.sectors {
			s := &t.sectors[si]
			if s.data == nil {
				out.WriteByte(0x00) // unavailable
				continue
			}
			typ := byte(0x01) // normal data
			if uniform, fill := uniformByte(s.data); uniform {
				typ = 0x02 // compressed
				if s.deleted {
					typ += 2
				}
				if s.hasError {
					typ += 4
				}
				out.WriteByte(typ)
				out.WriteByte(fill)
				continue
			}
			if s.deleted {
				typ += 2
			}
			if s.hasError {
				typ += 4
			}
			out.WriteByte(typ)
			out.Write(s.data)
		}
	}
	return os.WriteFile(img.path, out.Bytes(), 0644)
}

// uniformByte reports whether every byte of b equals the first.
func uniformByte(b []byte) (bool, byte) {
	if len(b) == 0 {
		return false, 0
	}
	for _, c := range b[1:] {
		if c != b[0] {
			return false, 0
		}
	}
	return true, b[0]
}

func (img *imdImage) Geometry() Geometry { return img.geom }
func (img *imdImage) ReadOnly() bool     { return img.readOnly }
func (img *imdImage) Close() error       { return nil }
