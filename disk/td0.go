package disk

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// td0Image implements DiskImage for TeleDisk (.TD0) images.
// Supports both normal and advanced-compressed (LZSS) TD0 files.
type td0Image struct {
	path     string
	readOnly bool
	geom     Geometry
	tracks   []imdTrack // reuse imdTrack/imdSector structs
}

// TD0 header (12 bytes)
type td0Header struct {
	Sig        [2]byte // "TD" = normal, "td" = LZSS compressed
	Sequence   byte
	CheckSig   byte
	Version    byte
	DataRate   byte
	DriveType  byte
	Stepping   byte
	DOSAlloc   byte
	Sides      byte
	CRC        uint16
}

// TD0 track header (4 bytes)
type td0TrackHdr struct {
	NumSectors byte
	Track      byte
	Head       byte
	CRC        byte
}

// TD0 sector header (6 bytes)
type td0SectorHdr struct {
	Cylinder   byte
	Head       byte
	SectorID   byte
	SizeCode   byte
	Flags      byte
	CRC        byte
}

func OpenTD0(path string, readOnly bool) (*td0Image, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("TD0 open %q: %w", path, err)
	}

	if len(raw) < 12 {
		return nil, fmt.Errorf("TD0 %q: too short", path)
	}

	sig := string(raw[:2])
	if sig != "TD" && sig != "td" {
		return nil, fmt.Errorf("TD0 %q: bad signature %q", path, sig)
	}

	body := raw[12:] // skip main header (we don't validate CRC here)

	// Advanced compression: "td" signature means LZSS-compressed body
	if sig == "td" {
		body, err = td0Decompress(body)
		if err != nil {
			return nil, fmt.Errorf("TD0 %q: decompress: %w", path, err)
		}
	}

	// Optional comment block: if byte 7 (stepping) has bit 7 set, a comment follows
	// Actually the comment block is indicated by header byte at offset 7
	// Check header byte 7 (stepping): if bit 7 set, skip the comment block
	if raw[7]&0x80 != 0 {
		if len(body) < 10 {
			return nil, fmt.Errorf("TD0 %q: truncated comment block", path)
		}
		commentLen := int(binary.LittleEndian.Uint16(body[6:8]))
		skip := 10 + commentLen
		if skip > len(body) {
			return nil, fmt.Errorf("TD0 %q: comment block overflows", path)
		}
		body = body[skip:]
	}

	img := &td0Image{path: path, readOnly: readOnly}
	if err := img.parse(body); err != nil {
		return nil, fmt.Errorf("TD0 %q: %w", path, err)
	}
	img.buildGeometry()
	return img, nil
}

func (img *td0Image) parse(buf []byte) error {
	r := bytes.NewReader(buf)

	for {
		var thdr td0TrackHdr
		if err := binary.Read(r, binary.LittleEndian, &thdr); err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("track header: %w", err)
		}
		if thdr.NumSectors == 0xFF { // end of disk marker
			break
		}

		track := imdTrack{
			cylinder: int(thdr.Track),
			head:     int(thdr.Head & 0x01),
			sectors:  make([]imdSector, thdr.NumSectors),
		}

		for i := range track.sectors {
			var shdr td0SectorHdr
			if err := binary.Read(r, binary.LittleEndian, &shdr); err != nil {
				return fmt.Errorf("sector header track %d/%d: %w", thdr.Track, thdr.Head, err)
			}

			sec := imdSector{
				id:       int(shdr.SectorID),
				cylinder: int(shdr.Cylinder),
				head:     int(shdr.Head & 0x01),
				deleted:  shdr.Flags&0x04 != 0,
				hasError: shdr.Flags&0x02 != 0,
			}

			// Bit 0 = duplicate sector (no data follows)
			if shdr.Flags&0x01 == 0 {
				var dataLen uint16
				if err := binary.Read(r, binary.LittleEndian, &dataLen); err != nil {
					return fmt.Errorf("sector data length: %w", err)
				}
				if dataLen > 0 {
					if shdr.SizeCode > 6 {
						return fmt.Errorf("track %d/%d sector %d: invalid size code %d",
							thdr.Track, thdr.Head, shdr.SectorID, shdr.SizeCode)
					}
					chunk := make([]byte, dataLen)
					if _, err := io.ReadFull(r, chunk); err != nil {
						return fmt.Errorf("sector data: %w", err)
					}
					sectorSize := 128 << shdr.SizeCode
					sec.data, _ = td0DecodeSector(chunk, sectorSize)
				}
			}
			track.sectors[i] = sec
		}
		img.tracks = append(img.tracks, track)
	}
	return nil
}

// td0DecodeSector decodes TD0 sector data encoding.
// Encoding byte 0: raw data (dataLen-1 bytes follow)
// Encoding byte 1: repeated 2-byte pattern
// Encoding byte 2: RLE fragments
func td0DecodeSector(chunk []byte, sectorSize int) ([]byte, error) {
	if len(chunk) == 0 {
		return make([]byte, sectorSize), nil
	}
	out := make([]byte, 0, sectorSize)
	enc := chunk[0]
	data := chunk[1:]

	switch enc {
	case 0: // raw
		out = append(out, data...)
	case 1: // repeated 2-byte pattern
		if len(data) < 4 {
			return nil, fmt.Errorf("TD0: RLE type 1 too short")
		}
		count := int(binary.LittleEndian.Uint16(data[0:2]))
		pattern := data[2:4]
		for i := 0; i < count; i++ {
			out = append(out, pattern...)
		}
	case 2: // RLE fragments
		for len(data) > 0 {
			if len(data) < 2 {
				break
			}
			fragType := data[0]
			fragLen := int(data[1])
			data = data[2:]
			if fragType == 0 { // raw fragment
				if len(data) < fragLen {
					return nil, fmt.Errorf("TD0: RLE raw fragment too short")
				}
				out = append(out, data[:fragLen]...)
				data = data[fragLen:]
			} else { // repeated 2-byte pattern
				if len(data) < 2 {
					return nil, fmt.Errorf("TD0: RLE pattern fragment too short")
				}
				pattern := data[:2]
				data = data[2:]
				for i := 0; i < fragLen; i++ {
					out = append(out, pattern...)
				}
			}
		}
	}

	// Pad or truncate to exact sector size
	if len(out) < sectorSize {
		out = append(out, make([]byte, sectorSize-len(out))...)
	}
	return out[:sectorSize], nil
}

func (img *td0Image) buildGeometry() {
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

func (img *td0Image) findSector(track, head, sector int) (*imdSector, error) {
	for i := range img.tracks {
		t := &img.tracks[i]
		if t.cylinder != track || t.head != head {
			continue
		}
		for j := range t.sectors {
			if img.tracks[i].sectors[j].id == sector {
				return &img.tracks[i].sectors[j], nil
			}
		}
	}
	return nil, fmt.Errorf("TD0: sector not found track=%d head=%d sector=%d", track, head, sector)
}

func (img *td0Image) ReadSector(track, head, sector int) ([]byte, error) {
	s, err := img.findSector(track, head, sector)
	if err != nil {
		return nil, err
	}
	if s.data == nil {
		return nil, fmt.Errorf("TD0: sector unavailable track=%d head=%d sector=%d", track, head, sector)
	}
	out := make([]byte, len(s.data))
	copy(out, s.data)
	return out, nil
}

func (img *td0Image) WriteSector(track, head, sector int, data []byte) error {
	if img.readOnly {
		return fmt.Errorf("TD0: image is read-only")
	}
	s, err := img.findSector(track, head, sector)
	if err != nil {
		return err
	}
	if len(data) != len(s.data) {
		return fmt.Errorf("TD0: write size mismatch: got %d, want %d", len(data), len(s.data))
	}
	copy(s.data, data)
	// TD0 write-back requires re-serialisation; mark as modified for future flush
	return nil
}

func (img *td0Image) Geometry() Geometry { return img.geom }
func (img *td0Image) ReadOnly() bool     { return img.readOnly }
func (img *td0Image) Close() error       { return nil }

// td0Decompress decompresses a TD0 LZSS-compressed body.
// Uses the classic LZSS parameters: window=4096, lookahead=60, threshold=2.
func td0Decompress(src []byte) ([]byte, error) {
	const (
		windowSize  = 4096
		lookahead   = 60
		threshold   = 2
		initFill    = 0x20
	)

	ring := make([]byte, windowSize)
	for i := range ring {
		ring[i] = initFill
	}
	rp := windowSize - lookahead

	var out []byte
	r := bytes.NewReader(src)

	for {
		ctrl, err := r.ReadByte()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		for bit := 0; bit < 8; bit++ {
			if ctrl&(1<<uint(bit)) != 0 {
				// Literal byte
				b, err := r.ReadByte()
				if err != nil {
					if err == io.EOF {
						goto done
					}
					return nil, err
				}
				out = append(out, b)
				ring[rp&(windowSize-1)] = b
				rp++
			} else {
				// Back-reference: 2 bytes
				lo, err := r.ReadByte()
				if err != nil {
					if err == io.EOF {
						goto done
					}
					return nil, err
				}
				hi, err := r.ReadByte()
				if err != nil {
					if err == io.EOF {
						goto done
					}
					return nil, err
				}
				matchPos := int(lo) | (int(hi&0xF0) << 4)
				matchLen := int(hi&0x0F) + threshold + 1
				for i := 0; i < matchLen; i++ {
					b := ring[(matchPos+i)&(windowSize-1)]
					out = append(out, b)
					ring[rp&(windowSize-1)] = b
					rp++
				}
			}
		}
	}
done:
	return out, nil
}
