package disk

import (
	"os"
	"testing"
)

func TestGuessGeometry(t *testing.T) {
	cases := []struct {
		size  int64
		want  bool
		label string
	}{
		{10 * 1024 * 1024, true, "~10MB"},   // Kaypro 10
		{5 * 1024 * 1024, true, "~5MB"},
		{20 * 1024 * 1024, true, "~20MB"},
		{200 * 1024, false, ""},               // small floppy, no match
		{500 * 1024 * 1024, false, ""},        // too large
	}
	for _, c := range cases {
		f, err := os.CreateTemp("", "amber-geom-*.img")
		if err != nil {
			t.Fatal(err)
		}
		path := f.Name()
		f.Truncate(c.size)
		f.Close()
		_, label, ok := GuessGeometry(path)
		os.Remove(path)
		if ok != c.want {
			t.Errorf("size %d: ok = %v, want %v", c.size, ok, c.want)
		}
		if ok && c.label != "" && !contains(label, c.label) {
			t.Errorf("size %d: label = %q, expected to contain %q", c.size, label, c.label)
		}
	}
}

func TestStandardFloppy(t *testing.T) {
	g := StandardFloppy(160 * 1024)
	if g.Tracks != 40 || g.Heads != 1 {
		t.Errorf("160KB floppy: got %+v", g)
	}
	g = StandardFloppy(1440 * 1024)
	if g.Tracks != 80 || g.Heads != 2 {
		t.Errorf("1.44MB floppy: got %+v", g)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
