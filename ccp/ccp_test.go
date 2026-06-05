package ccp

import "testing"

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		input, wantCmd, wantArgs string
	}{
		{"DIR", "DIR", ""},
		{"DIR *.COM", "DIR", "*.COM"},
		{"TYPE HELLO.TXT", "TYPE", "HELLO.TXT"},
		{"  ERA  *.BAK  ", "ERA", "*.BAK"},
		{"", "", ""},
		{"MBASIC HELLO.BAS", "MBASIC", "HELLO.BAS"},
	}
	for _, c := range cases {
		cmd, args := splitCommand(c.input)
		if cmd != c.wantCmd || args != c.wantArgs {
			t.Errorf("splitCommand(%q) = (%q, %q), want (%q, %q)",
				c.input, cmd, args, c.wantCmd, c.wantArgs)
		}
	}
}

func TestParseDrivePattern(t *testing.T) {
	cases := []struct {
		input        string
		currentDrive int
		wantDrive    int
		wantPat      string
	}{
		{"*.COM", 0, 0, "*.COM"},
		{"B:*.COM", 0, 1, "*.COM"},
		{"A:HELLO.TXT", 2, 0, "HELLO.TXT"},
		{"b:TEST", 0, 1, "TEST"},
		{"NOPREFIX", 3, 3, "NOPREFIX"},
	}
	for _, c := range cases {
		drv, pat := parseDrivePattern(c.input, c.currentDrive)
		if drv != c.wantDrive || pat != c.wantPat {
			t.Errorf("parseDrivePattern(%q, %d) = (%d, %q), want (%d, %q)",
				c.input, c.currentDrive, drv, pat, c.wantDrive, c.wantPat)
		}
	}
}
