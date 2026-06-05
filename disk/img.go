package disk

import (
	"fmt"
	"os"
)

// imgImage implements DiskImage for raw sector images (.img, .dsk, .hd).
// Sectors are stored sequentially: track 0 head 0, track 0 head 1, ..., track N head M.
// Sector IDs are 1-based (CP/M convention).
type imgImage struct {
	f        *os.File
	geom     Geometry
	readOnly bool
}

func OpenIMG(path string, readOnly bool, geom Geometry) (*imgImage, error) {
	if geom.SectorSize == 0 || geom.Sectors == 0 || geom.Tracks == 0 || geom.Heads == 0 {
		return nil, fmt.Errorf("IMG %q: geometry must be fully specified", path)
	}

	flag := os.O_RDWR
	if readOnly {
		flag = os.O_RDONLY
	}
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return nil, fmt.Errorf("IMG open %q: %w", path, err)
	}

	expected := int64(geom.TotalBytes())
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if info.Size() != expected {
		f.Close()
		return nil, fmt.Errorf("IMG %q: size %d doesn't match geometry (%d expected)",
			path, info.Size(), expected)
	}

	return &imgImage{f: f, geom: geom, readOnly: readOnly}, nil
}

func (img *imgImage) offset(track, head, sector int) (int64, error) {
	if track < 0 || track >= img.geom.Tracks {
		return 0, fmt.Errorf("IMG: track %d out of range [0,%d)", track, img.geom.Tracks)
	}
	if head < 0 || head >= img.geom.Heads {
		return 0, fmt.Errorf("IMG: head %d out of range [0,%d)", head, img.geom.Heads)
	}
	// sector is 1-based
	if sector < 1 || sector > img.geom.Sectors {
		return 0, fmt.Errorf("IMG: sector %d out of range [1,%d]", sector, img.geom.Sectors)
	}
	lsn := (track*img.geom.Heads+head)*img.geom.Sectors + (sector - 1)
	return int64(lsn) * int64(img.geom.SectorSize), nil
}

func (img *imgImage) ReadSector(track, head, sector int) ([]byte, error) {
	off, err := img.offset(track, head, sector)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, img.geom.SectorSize)
	if _, err := img.f.ReadAt(buf, off); err != nil {
		return nil, fmt.Errorf("IMG read: %w", err)
	}
	return buf, nil
}

func (img *imgImage) WriteSector(track, head, sector int, data []byte) error {
	if img.readOnly {
		return fmt.Errorf("IMG: image is read-only")
	}
	if len(data) != img.geom.SectorSize {
		return fmt.Errorf("IMG: write size %d, want %d", len(data), img.geom.SectorSize)
	}
	off, err := img.offset(track, head, sector)
	if err != nil {
		return err
	}
	if _, err := img.f.WriteAt(data, off); err != nil {
		return fmt.Errorf("IMG write: %w", err)
	}
	return nil
}

func (img *imgImage) Geometry() Geometry { return img.geom }
func (img *imgImage) ReadOnly() bool     { return img.readOnly }
func (img *imgImage) Close() error       { return img.f.Close() }
