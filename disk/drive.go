package disk

import "strings"

// Drive wraps a DiskImage with its CP/M filesystem and parameters.
type Drive struct {
	Image    DiskImage
	Params   DiskParams
	FS       *FS
	ReadOnly bool
	Label    string
	Path     string // source image path, for display
}

// NewDrive creates a Drive from an image, deriving DPB from geometry.
// systemTracks is the number of reserved tracks; 0 = auto-detect.
//
// When systemTracks is 0 and the geometry matches a known period format,
// the canonical DPB from that machine's BIOS is used directly — bypassing
// the heuristic derivation. This avoids issues like Osborne 1 SSSD over-
// allocating the directory area.
func NewDrive(img DiskImage, systemTracks int) *Drive {
	if systemTracks == 0 {
		if p, ok := KnownDPB(img.Geometry()); ok {
			fs := NewFS(img, p)
			if entries, err := fs.ReadDirectory(); err == nil && countCleanEntries(entries) > 0 {
				return &Drive{
					Image:    img,
					Params:   p,
					FS:       fs,
					ReadOnly: img.ReadOnly(),
				}
			}
		}
		systemTracks = DetectSystemTracks(img)
	}
	params := DeriveParams(img.Geometry(), systemTracks)
	return &Drive{
		Image:    img,
		Params:   params,
		FS:       NewFS(img, params),
		ReadOnly: img.ReadOnly(),
	}
}

// DetectSystemTracks tries system track offsets 0–4 and returns the offset
// whose CP/M directory area scores highest on the "looks like real entries"
// heuristic. Ties break toward the larger offset (real directories live after
// the system area). Returns 0 if every candidate scores 0.
func DetectSystemTracks(img DiskImage) int {
	best := 0
	bestScore := 0
	for sysT := 0; sysT <= 4; sysT++ {
		params := DeriveParams(img.Geometry(), sysT)
		fs := NewFS(img, params)
		entries, err := fs.ReadDirectory()
		if err != nil {
			continue
		}
		score := countCleanEntries(entries)
		if score >= bestScore && score > 0 {
			best = sysT
			bestScore = score
		}
	}
	return best
}

func countCleanEntries(entries []DirEntry) int {
	n := 0
	for _, e := range entries {
		if !e.IsActive() {
			continue
		}
		// Boot/BDOS padding: RC=0xFF with empty AL is not a real extent.
		if e.RC == 0xFF {
			allZero := true
			for _, b := range e.AL {
				if b != 0 {
					allZero = false
					break
				}
			}
			if allZero {
				continue
			}
		}
		if !cleanFilename(e.Name[:]) || !cleanExtension(e.Ext[:]) {
			continue
		}
		if len(strings.TrimSpace(string(e.Name[:]))) == 0 {
			continue
		}
		n++
	}
	return n
}

// cleanFilename: every byte must be printable ASCII; bit 7 must be 0
// (name bytes don't carry attribute flags).
func cleanFilename(name []byte) bool {
	for _, b := range name {
		if b&0x80 != 0 {
			return false
		}
		if b < 0x20 || b > 0x7E {
			return false
		}
	}
	return true
}

// cleanExtension: strip the T1'/T2'/T3' attribute bits, then require printable.
func cleanExtension(ext []byte) bool {
	for _, b := range ext {
		c := b &^ 0x80
		if c < 0x20 || c > 0x7E {
			return false
		}
	}
	return true
}

// NewDriveWithParams creates a Drive with explicit DPB parameters.
func NewDriveWithParams(img DiskImage, params DiskParams) *Drive {
	return &Drive{
		Image:    img,
		Params:   params,
		FS:       NewFS(img, params),
		ReadOnly: img.ReadOnly(),
	}
}

// Close releases the underlying image.
func (d *Drive) Close() error { return d.Image.Close() }
