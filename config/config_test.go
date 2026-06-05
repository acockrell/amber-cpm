package config

import (
	"os"
	"testing"
)

func TestDefaults(t *testing.T) {
	cfg, err := Load("nonexistent.toml") // missing file → all defaults
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.CPU.SpeedMHz != 4.0 {
		t.Errorf("default SpeedMHz = %.1f, want 4.0", cfg.CPU.SpeedMHz)
	}
	if cfg.Display.Columns != 80 {
		t.Errorf("default Columns = %d, want 80", cfg.Display.Columns)
	}
	if cfg.Display.Rows != 24 {
		t.Errorf("default Rows = %d, want 24", cfg.Display.Rows)
	}
}

func TestMachineProfile(t *testing.T) {
	f, err := os.CreateTemp("", "amber-cfg-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString(`machine = "osborne-executive"`)
	f.Close()

	cfg, err := Load(f.Name())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.CPU.SpeedMHz != 4.0 {
		t.Errorf("osborne SpeedMHz = %.1f, want 4.0", cfg.CPU.SpeedMHz)
	}
	if cfg.Display.Terminal != "adm3a" {
		t.Errorf("osborne terminal = %q, want adm3a", cfg.Display.Terminal)
	}
}

func TestProfileOverride(t *testing.T) {
	f, err := os.CreateTemp("", "amber-cfg-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString("machine = \"osborne-executive\"\n[cpu]\nspeed_mhz = 6.0\n")
	f.Close()

	cfg, err := Load(f.Name())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Explicit value overrides profile
	if cfg.CPU.SpeedMHz != 6.0 {
		t.Errorf("overridden SpeedMHz = %.1f, want 6.0", cfg.CPU.SpeedMHz)
	}
	// Other profile values still apply
	if cfg.Display.Terminal != "adm3a" {
		t.Errorf("terminal = %q, want adm3a", cfg.Display.Terminal)
	}
}

func TestUnknownMachine(t *testing.T) {
	f, err := os.CreateTemp("", "amber-cfg-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString(`machine = "nonexistent-machine"`)
	f.Close()

	_, err = Load(f.Name())
	if err == nil {
		t.Fatal("expected error for unknown machine profile")
	}
}

func TestDriveConfig(t *testing.T) {
	f, err := os.CreateTemp("", "amber-cfg-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString("[drives.a]\ntype = \"hostfs\"\npath = \"./drives/a\"\nreadonly = true\n")
	f.Close()

	cfg, err := Load(f.Name())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	drv, ok := cfg.Drives["a"]
	if !ok {
		t.Fatal("drive 'a' not found in config")
	}
	if drv.Type != "hostfs" {
		t.Errorf("drive type = %q, want hostfs", drv.Type)
	}
	if !drv.ReadOnly {
		t.Error("drive should be readonly")
	}
}
