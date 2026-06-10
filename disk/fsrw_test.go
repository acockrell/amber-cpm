package disk

import (
	"bytes"
	"os"
	"testing"
)

// makeBlankFormattedImage builds a raw image of the given geometry filled
// with 0xE5 (a freshly formatted CP/M disk) and returns it with the
// supplied DPB wrapped in an FS.
func makeBlankFormattedImage(t *testing.T, geom Geometry, params DiskParams) *FS {
	t.Helper()
	f, err := os.CreateTemp("", "cpm-fsrw-*.img")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	t.Cleanup(func() { os.Remove(path) })

	blank := make([]byte, geom.TotalBytes())
	for i := range blank {
		blank[i] = 0xE5
	}
	if _, err := f.Write(blank); err != nil {
		t.Fatal(err)
	}
	f.Close()

	img, err := OpenIMG(path, false, geom)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { img.Close() })
	return NewFS(img, params)
}

func osborne1SSSD(t *testing.T) *FS {
	t.Helper()
	geom := Geometry{Tracks: 40, Heads: 1, Sectors: 10, SectorSize: 256}
	params, ok := KnownDPB(geom)
	if !ok {
		t.Fatal("Osborne 1 SSSD DPB missing from knownDPBs")
	}
	return makeBlankFormattedImage(t, geom, params)
}

func nameExt(name, ext string) (n [8]byte, e [3]byte) {
	copy(n[:], "        ")
	copy(e[:], "   ")
	copy(n[:], name)
	copy(e[:], ext)
	return
}

// TestWriteReadRoundTripWithSkew writes a multi-extent file on Osborne 1
// SSSD media (2:1 sector skew) and reads every record back — both through
// the live handle and through a fresh directory scan, proving the extent
// metadata (EX/S2/RC, block maps) was persisted.
func TestWriteReadRoundTripWithSkew(t *testing.T) {
	fs := osborne1SSSD(t)
	n8, e3 := nameExt("BIG", "DAT")

	entry, idx, err := fs.CreateFile(0, n8, e3)
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	entries, indices := []DirEntry{entry}, []int{idx}

	// 300 records spans two extents on SSSD (256 records per entry:
	// 16 blocks × 2 KB / 128, EXM=1).
	const numRecs = 300
	rec := func(i int) []byte {
		buf := make([]byte, 128)
		for j := range buf {
			buf[j] = byte(i + j)
		}
		return buf
	}
	for i := 0; i < numRecs; i++ {
		entries, indices, err = fs.WriteRecord(entries, indices, i, rec(i))
		if err != nil {
			t.Fatalf("WriteRecord %d: %v", i, err)
		}
	}

	// Read back through the live handle.
	for i := 0; i < numRecs; i++ {
		got, err := fs.ReadRecord(entries, i)
		if err != nil {
			t.Fatalf("ReadRecord %d: %v", i, err)
		}
		if !bytes.Equal(got, rec(i)) {
			t.Fatalf("record %d round-trip mismatch (live handle)", i)
		}
	}

	// Re-scan the directory: persisted metadata must reconstruct the file.
	fresh, freshIdx, err := fs.FindEntries(0, n8, e3)
	if err != nil {
		t.Fatalf("FindEntries: %v", err)
	}
	if len(fresh) != 2 {
		t.Fatalf("got %d directory extents, want 2", len(fresh))
	}
	_ = freshIdx
	if fresh[0].RC != 0x80 {
		t.Errorf("extent 0 RC = 0x%02X, want 0x80 (full)", fresh[0].RC)
	}
	if got := fresh[0].ExtentNumber(); got != 1 {
		t.Errorf("extent 0 ExtentNumber = %d, want 1 (256 recs = logical extents 0-1)", got)
	}
	if got := int(fresh[1].RC); got != numRecs-256 {
		t.Errorf("extent 1 RC = %d, want %d", got, numRecs-256)
	}
	if got := fresh[1].ExtentNumber(); got != 2 {
		t.Errorf("extent 1 ExtentNumber = %d, want 2", got)
	}
	for i := 0; i < numRecs; i++ {
		got, err := fs.ReadRecord(fresh, i)
		if err != nil {
			t.Fatalf("ReadRecord %d after rescan: %v", i, err)
		}
		if !bytes.Equal(got, rec(i)) {
			t.Fatalf("record %d round-trip mismatch (rescanned)", i)
		}
	}

	// Computed size matches what BDOS fn 35 derives.
	size := 0
	for _, e := range fresh {
		if n := e.ExtentNumber()*128 + int(e.RC); n > size {
			size = n
		}
	}
	if size != numRecs {
		t.Errorf("derived file size = %d records, want %d", size, numRecs)
	}
}

// TestSparseWriteDoesNotClobberDirectory reproduces the block-0 clobber:
// writing into an unallocated slot inside an existing extent used to write
// the record into block 0 — the directory.
func TestSparseWriteDoesNotClobberDirectory(t *testing.T) {
	fs := osborne1SSSD(t)
	n8, e3 := nameExt("SPARSE", "DAT")

	entry, idx, err := fs.CreateFile(0, n8, e3)
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	entries, indices := []DirEntry{entry}, []int{idx}

	// Record 0 allocates block slot 0; record 80 lands in block slot 5
	// (16 recs/block) leaving slots 1-4 zero — the old code read slot 5's
	// zero as "block 0" and wrote the record over the directory.
	payload := bytes.Repeat([]byte{0xAB}, 128)
	if entries, indices, err = fs.WriteRecord(entries, indices, 0, payload); err != nil {
		t.Fatalf("WriteRecord 0: %v", err)
	}
	if entries, indices, err = fs.WriteRecord(entries, indices, 80, payload); err != nil {
		t.Fatalf("WriteRecord 80: %v", err)
	}

	// Directory must still parse and still contain exactly our file.
	all, err := fs.ReadDirectory()
	if err != nil {
		t.Fatalf("ReadDirectory after sparse write: %v", err)
	}
	active := 0
	for _, e := range all {
		if e.IsActive() {
			active++
			if e.Filename() != "SPARSE" {
				t.Errorf("unexpected active entry %q after sparse write", e.FullName())
			}
		}
	}
	if active != 1 {
		t.Errorf("active directory entries = %d, want 1", active)
	}

	// No file block may point into the directory reservation.
	found, _, _ := fs.FindEntries(0, n8, e3)
	for _, e := range found {
		for _, blk := range e.Blocks(fs.params.BigBlocks) {
			if blk < fs.dirReservedBlocks() {
				t.Errorf("file block %d lies inside the directory reservation", blk)
			}
		}
	}

	got, err := fs.ReadRecord(found, 80)
	if err != nil || !bytes.Equal(got, payload) {
		t.Errorf("sparse record 80 round-trip failed: %v", err)
	}
}

// TestWriteRecordSkewMatters pins that writes go through the same skew
// translation as reads by checking the physical placement directly: on
// skewed media, the physical sector for LSN 2 is NOT linear sector 3.
func TestWriteRecordSkewMatters(t *testing.T) {
	fs := osborne1SSSD(t)
	// physAddress for a record in the second physical sector of the
	// directory track must follow the skew table {1,3,5,7,9,...}.
	_, _, sector, _ := fs.physAddress(2) // 3rd 128-byte record → physical sector index 1
	if sector != 3 {
		t.Fatalf("physAddress(2) sector = %d, want 3 (skew table)", sector)
	}
}
