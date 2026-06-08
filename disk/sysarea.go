package disk

import "fmt"

// ReadSysArea reads count bytes from the reserved (system) area of a disk
// starting at the given physical track and sector, advancing one sector at
// a time and wrapping to (track+1, 1) when sector exceeds the geometry's
// sectors-per-track.
//
// Sectors are 1-based on the wire (matches DiskImage.ReadSector). Head 0
// is assumed — the period 5.25" boot floppies this is written for are
// single-sided, and the disk's BDOS lives on head-0 reserved tracks even
// on double-sided machines.
//
// No skew translation is applied. This deliberately bypasses the
// extent-based FS layer in fs.go / fsrw.go: the boot loader needs the
// raw bytes of a CCP+BDOS image laid down by FORMAT/SYSGEN at boot time,
// not file-allocated data.
func ReadSysArea(img DiskImage, track, sector, count int) ([]byte, error) {
	if img == nil {
		return nil, fmt.Errorf("ReadSysArea: nil image")
	}
	if count <= 0 {
		return nil, nil
	}
	geom := img.Geometry()
	if sector < 1 || sector > geom.Sectors {
		return nil, fmt.Errorf("ReadSysArea: sector %d out of range [1,%d]", sector, geom.Sectors)
	}

	out := make([]byte, 0, count)
	for len(out) < count {
		if track >= geom.Tracks {
			return nil, fmt.Errorf("ReadSysArea: read past end of disk at track %d", track)
		}
		data, err := img.ReadSector(track, 0, sector)
		if err != nil {
			return nil, fmt.Errorf("ReadSysArea: track %d sector %d: %w", track, sector, err)
		}
		need := count - len(out)
		if need >= len(data) {
			out = append(out, data...)
		} else {
			out = append(out, data[:need]...)
		}
		sector++
		if sector > geom.Sectors {
			sector = 1
			track++
		}
	}
	return out, nil
}
