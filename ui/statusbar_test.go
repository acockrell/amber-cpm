package ui

import "testing"

func TestVisibleLen(t *testing.T) {
	cases := []struct {
		input string
		want  int
	}{
		{"hello", 5},
		{"\033[1mhello\033[0m", 5},
		{"\033[36m" + "ab" + "\033[0m" + "cd", 4},
		{"", 0},
	}
	for _, c := range cases {
		got := visibleLen(c.input)
		if got != c.want {
			t.Errorf("visibleLen(%q) = %d, want %d", c.input, got, c.want)
		}
	}
}

func TestDriveSlotImageName(t *testing.T) {
	cases := []struct {
		slot   DriveSlot
		maxLen int
		want   string
	}{
		{DriveSlot{Empty: true}, 10, "—"},
		{DriveSlot{ImagePath: "disks/Disk01.IMD"}, 20, "Disk01.IMD"},
		{DriveSlot{ImagePath: "/tmp/very-long-image-name.imd"}, 10, "very-long…"},
	}
	for _, c := range cases {
		got := c.slot.ImageName(c.maxLen)
		if got != c.want {
			t.Errorf("ImageName(%d) = %q, want %q", c.maxLen, got, c.want)
		}
	}
}

func TestStatusBarRender(t *testing.T) {
	bar := &StatusBar{
		slots: []DriveSlot{
			{Letter: 'A', ImagePath: "disks/Disk01.IMD", ReadOnly: true},
			{Letter: 'B', Empty: true},
		},
	}
	out := bar.render(80)
	// Should contain "amber" brand, "A:" and "B:" labels, and the Operator hint
	if !contains(out, "amber") {
		t.Error("status bar missing 'amber' brand")
	}
	if !contains(out, "A:") {
		t.Error("status bar missing A: drive")
	}
	if !contains(out, "Operator") {
		t.Error("status bar missing Operator hint")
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
