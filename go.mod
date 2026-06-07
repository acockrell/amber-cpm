module github.com/acockrell/amber

go 1.26.4

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/acockrell/amber-z80 v0.0.0-00010101000000-000000000000
	golang.org/x/sys v0.44.0 // indirect
	golang.org/x/term v0.43.0 // indirect
)

// Local development. Once amber-z80 has tagged releases, remove this and pin a
// version via `go get github.com/acockrell/amber-z80@vX.Y.Z`.
replace github.com/acockrell/amber-z80 => ../amber-z80
