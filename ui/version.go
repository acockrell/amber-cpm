package ui

import "runtime/debug"

const z80ModulePath = "github.com/acockrell/amber-z80"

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
			return d.Replace.Version
		}
		return d.Version
	}
	return "unknown"
}
