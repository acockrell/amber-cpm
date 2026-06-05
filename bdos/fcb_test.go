package bdos

import "testing"

func TestFCBFullName(t *testing.T) {
	cases := []struct {
		name [8]byte
		ext  [3]byte
		want string
	}{
		{[8]byte{'H', 'E', 'L', 'L', 'O', ' ', ' ', ' '}, [3]byte{'C', 'O', 'M'}, "HELLO.COM"},
		{[8]byte{'R', 'E', 'A', 'D', 'M', 'E', ' ', ' '}, [3]byte{' ', ' ', ' '}, "README"},
		{[8]byte{'A', ' ', ' ', ' ', ' ', ' ', ' ', ' '}, [3]byte{'B', ' ', ' '}, "A.B"},
	}
	for _, c := range cases {
		f := FCB{Name: c.name, Ext: c.ext}
		if got := f.FullName(); got != c.want {
			t.Errorf("FullName() = %q, want %q", got, c.want)
		}
	}
}

func TestFCBFillFromName(t *testing.T) {
	cases := []struct {
		input    string
		wantName string
		wantExt  string
	}{
		{"HELLO.COM", "HELLO", "COM"},
		{"README", "README", ""},
		{"A.B", "A", "B"},
		{"LONGNAME.EXT", "LONGNAME", "EXT"},
	}
	for _, c := range cases {
		var f FCB
		f.FillFromName(c.input)
		if got := f.Filename(); got != c.wantName {
			t.Errorf("FillFromName(%q) name = %q, want %q", c.input, got, c.wantName)
		}
		if got := f.Extension(); got != c.wantExt {
			t.Errorf("FillFromName(%q) ext = %q, want %q", c.input, got, c.wantExt)
		}
	}
}

func TestFCBWildcard(t *testing.T) {
	var pat FCB
	pat.FillFromName("*.COM")

	match := func(name string) bool {
		var f FCB
		f.FillFromName(name)
		return pat.MatchesName(f.Name, f.Ext)
	}

	if !match("HELLO.COM") {
		t.Error("*.COM should match HELLO.COM")
	}
	if !match("PIP.COM") {
		t.Error("*.COM should match PIP.COM")
	}
	if match("HELLO.TXT") {
		t.Error("*.COM should not match HELLO.TXT")
	}
}

func TestFCBStarStarWildcard(t *testing.T) {
	var pat FCB
	pat.FillFromName("*.*")

	match := func(name string) bool {
		var f FCB
		f.FillFromName(name)
		return pat.MatchesName(f.Name, f.Ext)
	}

	if !match("HELLO.COM") {
		t.Error("*.* should match HELLO.COM")
	}
	if !match("README.TXT") {
		t.Error("*.* should match README.TXT")
	}
}

func TestFCBRandomRecord(t *testing.T) {
	var f FCB
	f.SetRandomRecord(0x123456)
	if got := f.RandomRecord(); got != 0x123456 {
		t.Fatalf("RandomRecord = 0x%06X, want 0x123456", got)
	}
}

func TestFCBExtentNumber(t *testing.T) {
	f := FCB{EX: 3, S2: 1}
	// ExtentNumber = EX | (S2 & 0x3F) << 5 = 3 | (1 << 5) = 35
	if got := f.ExtentNumber(); got != 35 {
		t.Fatalf("ExtentNumber = %d, want 35", got)
	}
}

func TestFCBAbsRecord(t *testing.T) {
	f := FCB{EX: 2, CR: 10}
	// absRecord = EX*128 + CR = 2*128 + 10 = 266
	if got := f.absRecord(); got != 266 {
		t.Fatalf("absRecord = %d, want 266", got)
	}
}
