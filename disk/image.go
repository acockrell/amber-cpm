package disk

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Geometry describes the physical layout of a disk.
type Geometry struct {
	Tracks     int
	Heads      int
	Sectors    int // sectors per track
	SectorSize int // bytes per sector
}

func (g Geometry) TotalBytes() int {
	return g.Tracks * g.Heads * g.Sectors * g.SectorSize
}

// DiskImage is the interface all disk backends implement.
type DiskImage interface {
	ReadSector(track, head, sector int) ([]byte, error)
	WriteSector(track, head, sector int, data []byte) error
	Geometry() Geometry
	ReadOnly() bool
	Close() error
}

// Open opens a disk image by inspecting the file extension and content.
// geom is used for raw .img files where geometry cannot be inferred.
func Open(path string, readOnly bool, geom *Geometry) (DiskImage, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".imd":
		return OpenIMD(path, readOnly)
	case ".td0":
		return OpenTD0(path, readOnly)
	case ".img", ".dsk", ".hd", ".ima":
		if geom == nil {
			return nil, fmt.Errorf("raw image %q requires geometry in config", path)
		}
		return OpenIMG(path, readOnly, *geom)
	default:
		return nil, fmt.Errorf("unrecognised disk image extension %q", ext)
	}
}

// OpenHostFS opens a host filesystem directory as a virtual drive.
func OpenHostFS(path string, readOnly bool) (DiskImage, error) {
	return newHostFS(path, readOnly)
}
