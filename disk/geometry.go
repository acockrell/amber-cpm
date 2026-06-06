package disk

import "os"

// knownGeometry maps a file size range to a standard hard disk geometry.
type knownGeometry struct {
	MinBytes, MaxBytes int64
	Geom               Geometry
	Label              string
}

var knownGeometries = []knownGeometry{
	{4_500_000, 5_500_000, Geometry{153, 4, 17, 512}, "~5MB"},
	{9_000_000, 11_000_000, Geometry{306, 4, 17, 512}, "~10MB (Kaypro 10 style)"},
	{14_000_000, 16_000_000, Geometry{306, 4, 26, 512}, "~15MB"},
	{19_000_000, 21_000_000, Geometry{306, 4, 17, 1024}, "~20MB"},
	{29_000_000, 31_000_000, Geometry{615, 4, 17, 512}, "~30MB"},
}

// GuessGeometry infers a disk geometry from the file size.
// Returns (geom, label, true) if a known size matches, or zero Geometry and false otherwise.
func GuessGeometry(path string) (Geometry, string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return Geometry{}, "", false
	}
	size := info.Size()
	for _, kg := range knownGeometries {
		if size >= kg.MinBytes && size <= kg.MaxBytes {
			return kg.Geom, kg.Label, true
		}
	}
	return Geometry{}, "", false
}

// StandardFloppy returns the geometry for a standard CP/M floppy size.
func StandardFloppy(totalBytes int) Geometry {
	switch {
	case totalBytes <= 163_840: // 160KB
		return Geometry{40, 1, 8, 512}
	case totalBytes <= 368_640: // 360KB
		return Geometry{40, 2, 9, 512}
	case totalBytes <= 737_280: // 720KB
		return Geometry{80, 2, 9, 512}
	default:
		return Geometry{80, 2, 18, 512} // 1.44MB
	}
}
