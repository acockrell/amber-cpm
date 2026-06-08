package config

import (
	"fmt"
	"os"

	"github.com/BurntSushi/toml"
)

type DriveConfig struct {
	Type         string   `toml:"type"`          // imd | td0 | img | hostfs
	Path         string   `toml:"path"`
	ReadOnly     bool     `toml:"readonly"`
	Geometry     Geometry `toml:"geometry"`      // optional; required for raw img hard disks
	SystemTracks int      `toml:"system_tracks"` // reserved OS tracks; 0 = auto-detect
}

type Geometry struct {
	Tracks     int `toml:"tracks"`
	Heads      int `toml:"heads"`
	Sectors    int `toml:"sectors"`
	SectorSize int `toml:"sector_size"`
}

type CPUConfig struct {
	SpeedMHz float64 `toml:"speed_mhz"`
}

type DisplayConfig struct {
	Columns  int    `toml:"columns"`
	Rows     int    `toml:"rows"`
	Terminal string `toml:"terminal"` // adm3a | vt100 | ansi
}

type Config struct {
	Machine    string                 `toml:"machine"`
	CPMVersion string                 `toml:"cpm_version"` // "2.2" or "3.0"
	CPU        CPUConfig              `toml:"cpu"`
	Display    DisplayConfig          `toml:"display"`
	Drives     map[string]DriveConfig `toml:"drives"`
}

// Load reads the config file at path, applies machine profile defaults,
// then overlays any explicit values from the file.
//
// Precedence (highest first): TOML explicit values → machine profile → "generic" profile.
func Load(path string) (*Config, error) {
	// Start empty so zero values mean "not set by TOML"
	cfg := &Config{Drives: map[string]DriveConfig{}}

	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("reading config: %w", err)
	}
	if err == nil {
		if _, err := toml.Decode(string(data), cfg); err != nil {
			return nil, fmt.Errorf("parsing config: %w", err)
		}
	}

	// Resolve machine profile (default: "generic")
	machine := cfg.Machine
	if machine == "" {
		machine = "generic"
	}
	profile, ok := GetMachine(machine)
	if !ok {
		return nil, fmt.Errorf("unknown machine profile %q", machine)
	}

	// Fill zero/empty fields from profile
	if cfg.CPMVersion == "" {
		cfg.CPMVersion = profile.CPMVersion
	}
	if cfg.CPU.SpeedMHz == 0 {
		cfg.CPU.SpeedMHz = profile.CPUSpeedMHz
	}
	if cfg.Display.Columns == 0 {
		cfg.Display.Columns = profile.Columns
	}
	if cfg.Display.Rows == 0 {
		cfg.Display.Rows = profile.Rows
	}
	if cfg.Display.Terminal == "" {
		cfg.Display.Terminal = profile.Terminal
	}

	return cfg, nil
}
