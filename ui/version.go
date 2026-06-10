package ui

import (
	"regexp"
	"runtime/debug"
)

const z80ModulePath = "github.com/acockrell/amber-z80"

// pseudoVersionRE matches a Go module pseudo-version. The timestamp
// is preceded by `-` when there's no prior tag (form 1, e.g.
// `v0.0.0-yyyymmddhhmmss-abcdef012345`) and by `.` when it follows a
// prerelease or post-release marker (forms 2/3, e.g.
// `v0.1.1-0.yyyymmddhhmmss-abcdef012345`). The trailing 12-char hex
// is captured; we display it short (7 chars) so the splash box stays
// inside its 46-column inner width.
var pseudoVersionRE = regexp.MustCompile(`[.-](\d{14})-([0-9a-f]{12})$`)

func z80Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, d := range info.Deps {
		if d.Path != z80ModulePath {
			continue
		}
		if d.Replace != nil {
			if d.Replace.Version == "(devel)" || d.Replace.Version == "" {
				return "local"
			}
			return shortenVersion(d.Replace.Version)
		}
		return shortenVersion(d.Version)
	}
	return "unknown"
}

// shortenVersion collapses a Go pseudo-version to its short commit
// SHA (e.g. `v0.1.1-0.20260608003454-05e216fef937` → `05e216f`) and
// returns tagged semver strings unchanged.
func shortenVersion(v string) string {
	if m := pseudoVersionRE.FindStringSubmatch(v); m != nil {
		return m[2][:7]
	}
	return v
}
