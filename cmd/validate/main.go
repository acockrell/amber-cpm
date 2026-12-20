// validate runs scripted CP/M scenarios against the amber binary and
// diffs their stdout against golden snapshots. Each scenario is a
// TOML file under validation/cases/.
//
// Usage:
//
//	go run ./cmd/validate              # run all cases
//	go run ./cmd/validate name1 name2  # run named cases only
//	go run ./cmd/validate -update      # rewrite goldens from current output
//	go run ./cmd/validate -binary ./build/amber
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/acockrell/amber-cpm/disk"
)

type Case struct {
	Name         string   `toml:"name"`
	Config       string   `toml:"config"`
	Run          string   `toml:"run"` // path to a .COM to run directly via -run
	Input        string   `toml:"input"`
	Golden       string   `toml:"golden"`
	TimeoutSec   int      `toml:"timeout_sec"`
	StripANSI    bool     `toml:"strip_ansi"`
	Contains     []string `toml:"contains"`
	SkipReason   string   `toml:"skip"`
	RawInput     bool     `toml:"raw_input"`     // skip auto \n → \r\n
	AllowTimeout bool     `toml:"allow_timeout"` // treat timeout as soft (still diff captured output)

	// Scratch disk images materialised before the run and deleted after,
	// so write-path cases never dirty committed fixtures.
	Scratch []ScratchImg `toml:"scratch_img"`

	specPath string
}

// ScratchImg describes a throwaway raw .img the harness creates for a case.
// Either From names a source image (any supported format) whose sectors are
// copied into a raw img — a writable clone of a read-only .td0, say — or
// the geometry fields describe a blank, freshly-formatted (0xE5) disk.
// FilesFrom optionally names a host directory whose files are written onto
// the blank disk through the CP/M filesystem layer — needed by software
// that reads its files via raw BIOS sector I/O (CATCHUM computes sectors
// from the DPB itself), which a hostfs mount can't serve.
type ScratchImg struct {
	Path       string `toml:"path"`
	From       string `toml:"from"`
	Tracks     int    `toml:"tracks"`
	Heads      int    `toml:"heads"`
	Sectors    int    `toml:"sectors"`
	SectorSize int    `toml:"sector_size"`
	FilesFrom  string `toml:"files_from"`
}

func materializeScratch(s ScratchImg) error {
	if s.Path == "" {
		return fmt.Errorf("scratch_img: path required")
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	if s.From != "" {
		var geomPtr *disk.Geometry
		if g, _, ok := disk.GuessGeometry(s.From); ok {
			geomPtr = &g
		}
		src, err := disk.Open(s.From, true, geomPtr)
		if err != nil {
			return fmt.Errorf("scratch_img from %s: %w", s.From, err)
		}
		defer src.Close()
		g := src.Geometry()
		buf := make([]byte, 0, g.TotalBytes())
		for t := 0; t < g.Tracks; t++ {
			for h := 0; h < g.Heads; h++ {
				for sec := 1; sec <= g.Sectors; sec++ {
					data, err := src.ReadSector(t, h, sec)
					if err != nil {
						return fmt.Errorf("scratch_img %s t%d/h%d/s%d: %w", s.From, t, h, sec, err)
					}
					buf = append(buf, data...)
				}
			}
		}
		return os.WriteFile(s.Path, buf, 0o644)
	}
	n := s.Tracks * s.Heads * s.Sectors * s.SectorSize
	if n <= 0 {
		return fmt.Errorf("scratch_img %s: need from= or full geometry", s.Path)
	}
	buf := bytes.Repeat([]byte{0xE5}, n)
	if err := os.WriteFile(s.Path, buf, 0o644); err != nil {
		return err
	}
	if s.FilesFrom == "" {
		return nil
	}

	geom := disk.Geometry{Tracks: s.Tracks, Heads: s.Heads, Sectors: s.Sectors, SectorSize: s.SectorSize}
	img, err := disk.OpenIMG(s.Path, false, geom)
	if err != nil {
		return err
	}
	defer img.Close()
	// Pin the DPB: auto-detection on a blank disk guesses system tracks
	// wrong, and the runtime config must agree on where the directory is.
	params, ok := disk.KnownDPB(geom)
	if !ok {
		params = disk.DeriveParams(geom, 3)
	}
	drv := disk.NewDriveWithParams(img, params)

	entries, err := os.ReadDir(s.FilesFrom)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.FilesFrom, e.Name()))
		if err != nil {
			return err
		}
		name := strings.ToUpper(e.Name())
		base, ext := name, ""
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
			base, ext = name[:dot], name[dot+1:]
		}
		var n8 [8]byte
		var e3 [3]byte
		copy(n8[:], "        ")
		copy(e3[:], "   ")
		copy(n8[:], base)
		copy(e3[:], ext)
		entry, idx, err := drv.FS.CreateFile(0, n8, e3)
		if err != nil {
			return fmt.Errorf("scratch_img %s: create %s: %w", s.Path, name, err)
		}
		ents, idxs := []disk.DirEntry{entry}, []int{idx}
		for rec := 0; rec*128 < len(data); rec++ {
			chunk := make([]byte, 128)
			if c := copy(chunk, data[rec*128:]); c < 128 {
				for i := c; i < 128; i++ {
					chunk[i] = 0x1A
				}
			}
			ents, idxs, err = drv.FS.WriteRecord(ents, idxs, rec, chunk)
			if err != nil {
				return fmt.Errorf("scratch_img %s: write %s: %w", s.Path, name, err)
			}
		}
	}
	return nil
}

// ansiRE matches CSI sequences (ESC [ ... letter), simple ESC sequences,
// and bare CR; the harness preserves \n so line structure stays diff-able.
// TeleVideo direct cursor address (ESC = r c) is a 4-byte sequence: ESC, '=',
// and two data bytes (row+32, col+32) — listed first so the 4-byte form wins
// over the shorter ESC[A-Z=>?78] alternative that would consume only 2 bytes
// and leave the data bytes as printable garbage in the golden.
var ansiRE = regexp.MustCompile("\x1b=[^\x1b\n]{2}|\x1b\\[[0-9;?]*[A-Za-z]|\x1b[()][0-9A-Za-z]|\x1b[A-Z=>?78]|\r")

func stripANSI(b []byte) []byte {
	return ansiRE.ReplaceAll(b, nil)
}

func loadCase(path string) (*Case, error) {
	var c Case
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return nil, err
	}
	if c.Name == "" {
		c.Name = strings.TrimSuffix(filepath.Base(path), ".toml")
	}
	if c.TimeoutSec == 0 {
		c.TimeoutSec = 15
	}
	if c.Golden == "" {
		c.Golden = filepath.Join("validation", "golden", c.Name+".out")
	}
	c.specPath = path
	return &c, nil
}

func discoverCases(dir string) ([]*Case, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []*Case
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		c, err := loadCase(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func runCase(binary string, c *Case) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSec)*time.Second)
	defer cancel()

	for _, s := range c.Scratch {
		if err := materializeScratch(s); err != nil {
			return nil, err
		}
		defer os.Remove(s.Path)
	}

	input := c.Input
	if !c.RawInput {
		// CP/M apps expect CR line ends; normalize bare \n → \r\n. CCP
		// accepts either, MBASIC etc. need \r.
		input = strings.ReplaceAll(strings.ReplaceAll(input, "\r\n", "\n"), "\n", "\r\n")
	}
	args := []string{"-config", c.Config}
	if c.Run != "" {
		args = append(args, "-run", c.Run)
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdin = strings.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		if c.AllowTimeout {
			return out.Bytes(), nil
		}
		return out.Bytes(), fmt.Errorf("timeout after %ds", c.TimeoutSec)
	}
	// CCP exits 0 on EOF; -run path exits 0 on HLT. Non-zero is a real failure.
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return out.Bytes(), fmt.Errorf("exit %d", ee.ExitCode())
		}
		return out.Bytes(), err
	}
	return out.Bytes(), nil
}

type result struct {
	name   string
	status string // PASS / FAIL / SKIP
	detail string
}

func compare(c *Case, got []byte, update bool) result {
	if c.SkipReason != "" {
		return result{c.Name, "SKIP", c.SkipReason}
	}

	view := got
	if c.StripANSI {
		view = stripANSI(got)
	}

	if update {
		if err := os.MkdirAll(filepath.Dir(c.Golden), 0o755); err != nil {
			return result{c.Name, "FAIL", "mkdir golden: " + err.Error()}
		}
		if err := os.WriteFile(c.Golden, view, 0o644); err != nil {
			return result{c.Name, "FAIL", "write golden: " + err.Error()}
		}
		return result{c.Name, "PASS", "golden updated (" + fmtBytes(len(view)) + ")"}
	}

	for _, sub := range c.Contains {
		if !bytes.Contains(view, []byte(sub)) {
			return result{c.Name, "FAIL", fmt.Sprintf("missing substring %q", sub)}
		}
	}

	if _, err := os.Stat(c.Golden); err == nil {
		want, err := os.ReadFile(c.Golden)
		if err != nil {
			return result{c.Name, "FAIL", "read golden: " + err.Error()}
		}
		if !bytes.Equal(view, want) {
			return result{c.Name, "FAIL", fmt.Sprintf("output != %s (got %s, want %s)", c.Golden, fmtBytes(len(view)), fmtBytes(len(want)))}
		}
	} else if len(c.Contains) == 0 {
		return result{c.Name, "FAIL", "no golden file and no contains[] — run -update to seed"}
	}

	return result{c.Name, "PASS", ""}
}

func fmtBytes(n int) string { return fmt.Sprintf("%dB", n) }

func main() {
	binary := flag.String("binary", "./build/amber", "path to amber binary")
	casesDir := flag.String("cases", "validation/cases", "directory of .toml case specs")
	update := flag.Bool("update", false, "rewrite golden snapshots from current output")
	verbose := flag.Bool("v", false, "print captured output on FAIL")
	flag.Parse()

	if _, err := os.Stat(*binary); err != nil {
		fmt.Fprintf(os.Stderr, "binary %s not found — run `make build` first\n", *binary)
		os.Exit(2)
	}

	all, err := discoverCases(*casesDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "discover: %v\n", err)
		os.Exit(2)
	}

	selected := all
	if flag.NArg() > 0 {
		want := map[string]bool{}
		for _, a := range flag.Args() {
			want[a] = true
		}
		selected = selected[:0]
		for _, c := range all {
			if want[c.Name] {
				selected = append(selected, c)
			}
		}
	}

	if len(selected) == 0 {
		fmt.Fprintln(os.Stderr, "no cases to run")
		os.Exit(2)
	}

	var pass, fail, skip int
	for _, c := range selected {
		if c.SkipReason != "" {
			r := result{c.Name, "SKIP", c.SkipReason}
			printResult(r, nil, false)
			skip++
			continue
		}
		got, err := runCase(*binary, c)
		var r result
		if err != nil {
			r = result{c.Name, "FAIL", err.Error()}
		} else {
			r = compare(c, got, *update)
		}
		printResult(r, got, *verbose && r.status == "FAIL")
		switch r.status {
		case "PASS":
			pass++
		case "FAIL":
			fail++
		case "SKIP":
			skip++
		}
	}

	fmt.Printf("\n%d passed, %d failed, %d skipped (of %d)\n", pass, fail, skip, len(selected))
	if fail > 0 {
		os.Exit(1)
	}
}

func printResult(r result, captured []byte, dump bool) {
	tag := r.status
	if r.detail != "" {
		fmt.Printf("[%s] %s — %s\n", tag, r.name, r.detail)
	} else {
		fmt.Printf("[%s] %s\n", tag, r.name)
	}
	if dump && len(captured) > 0 {
		fmt.Println("--- captured output ---")
		_, _ = io.Copy(os.Stdout, bytes.NewReader(captured))
		fmt.Println("\n--- end ---")
	}
}
