package disk

import "strings"

// Drive wraps a DiskImage with its CP/M filesystem and parameters.
type Drive struct {
	Image    DiskImage
	Params   DiskParams
	FS       *FS
	ReadOnly bool
	Label    string
}

// NewDrive creates a Drive from an image, deriving DPB from geometry.
// systemTracks is the number of reserved tracks; 0 = auto-detect.
func NewDrive(img DiskImage, systemTracks int) *Drive {
	if systemTracks == 0 {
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

// DetectSystemTracks tries system track offsets 0–4 and returns the first
// that yields readable CP/M directory entries (printable ASCII filenames).
func DetectSystemTracks(img DiskImage) int {
	for sysT := 0; sysT <= 4; sysT++ {
		params := DeriveParams(img.Geometry(), sysT)
		fs := NewFS(img, params)
		entries, err := fs.ReadDirectory()
		if err != nil {
			continue
		}
		if countCleanEntries(entries) > 0 {
			return sysT
		}
	}
	return 0
}

func countCleanEntries(entries []DirEntry) int {
	n := 0
	for _, e := range entries {
		if !e.IsActive() {
			continue
		}
		name := e.Filename()
		clean := true
		for _, ch := range name {
			if ch < 0x20 || ch > 0x7E {
				clean = false
				break
			}
		}
		if clean && len(strings.TrimSpace(name)) > 0 {
			n++
		}
	}
	return n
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
