package disk

// Drive wraps a DiskImage with its CP/M filesystem and parameters.
type Drive struct {
	Image    DiskImage
	Params   DiskParams
	FS       *FS
	ReadOnly bool
	Label    string
}

// NewDrive creates a Drive from an image, deriving DPB from geometry.
// systemTracks is the number of reserved tracks at the start of the disk.
func NewDrive(img DiskImage, systemTracks int) *Drive {
	params := DeriveParams(img.Geometry(), systemTracks)
	return &Drive{
		Image:    img,
		Params:   params,
		FS:       NewFS(img, params),
		ReadOnly: img.ReadOnly(),
	}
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
