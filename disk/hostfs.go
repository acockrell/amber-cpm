package disk

import (
	"fmt"
	"os"
)

// HostFSImage presents a host directory as a virtual CP/M drive.
// It does not implement DiskImage sector I/O directly; instead the BDOS layer
// calls the CP/M filesystem layer which in turn uses the OS file API.
// ReadSector/WriteSector are no-ops here — the FS layer bypasses them for hostFS.
type HostFSImage = hostFS

type hostFS struct {
	path     string
	readOnly bool
}

func newHostFS(path string, readOnly bool) (*hostFS, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("hostfs %q: %w", path, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("hostfs %q: not a directory", path)
	}
	return &hostFS{path: path, readOnly: readOnly}, nil
}

func (h *hostFS) ReadSector(_, _, _ int) ([]byte, error) {
	return nil, fmt.Errorf("hostfs: sector I/O not applicable; use filesystem layer")
}

func (h *hostFS) WriteSector(_, _, _ int, _ []byte) error {
	return fmt.Errorf("hostfs: sector I/O not applicable; use filesystem layer")
}

func (h *hostFS) Geometry() Geometry {
	// Synthetic large geometry so the BDOS drive selection doesn't reject it.
	return Geometry{Tracks: 77, Heads: 1, Sectors: 26, SectorSize: 128}
}

func (h *hostFS) ReadOnly() bool { return h.readOnly }
func (h *hostFS) Close() error   { return nil }
func (h *hostFS) Path() string   { return h.path }
func (h *hostFS) IsHostFS() bool { return true }
