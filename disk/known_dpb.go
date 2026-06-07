package disk

// KnownDPB returns the canonical Disk Parameter Block for a recognised
// period disk geometry. Reports false when the geometry doesn't match a
// known format — callers should then fall back to DeriveParams.
//
// Real machines didn't compute DPBs from geometry; each format had a
// hand-tuned table burned into the BIOS. Auto-derivation works for most
// of them but misses on cases like Osborne 1 SSSD, whose directory area
// is 1 × 2 KB block rather than the 2 × 1 KB blocks the heuristic picks.
func KnownDPB(geom Geometry) (DiskParams, bool) {
	p, ok := knownDPBs[geom]
	return p, ok
}

var knownDPBs = map[Geometry]DiskParams{
	// Osborne 1 SSSD — 5.25" FM single-density, 100 KB.
	// Block size 1 KB, directory = 2 blocks (block 0 + 1).
	{Tracks: 40, Heads: 1, Sectors: 10, SectorSize: 256}: {
		SPT: 20, BSH: 3, BLM: 7, EXM: 0, DSM: 91, DRM: 63,
		AL0: 0xC0, AL1: 0, CKS: 16, OFF: 3, PSH: 1, PHM: 1,
	},
	// Osborne Executive DD — 5.25" MFM, 200 KB.
	// Block size 1 KB, directory = 2 blocks.
	{Tracks: 40, Heads: 1, Sectors: 5, SectorSize: 1024}: {
		SPT: 40, BSH: 3, BLM: 7, EXM: 0, DSM: 184, DRM: 63,
		AL0: 0xC0, AL1: 0, CKS: 16, OFF: 3, PSH: 3, PHM: 7,
	},
}
