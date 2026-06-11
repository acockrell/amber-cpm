# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What This Is

**Amber** — CP/M 3.0 emulator in Go targeting late-generation Z80 machines (primarily Osborne Executive, 1983). Emulates the full CP/M 3 BDOS function set including banked memory, file timestamps, and real period disk images (ImageDisk `.imd`, TeleDisk `.td0`).

The Z80 core lives in a sibling repository: [acockrell/amber-z80](https://github.com/acockrell/amber-z80) (package `z80`). It passes all 67 ZEXALL tests, including undocumented F3/F5 flag behavior, NMOS SCF/CCF quirks, and MEMPTR (WZ) tracking for `BIT n,(HL)`. `go.mod` pins a pseudo-version against the public repo; `go get github.com/acockrell/amber-z80@<sha>` bumps it. If you need to develop both repos together, re-add a `replace` directive pointing at `../amber-z80` (do not commit it).

## Commands

```sh
make build       # build ./amber binary
make test        # run all unit tests
make test-v      # verbose tests
make lint        # go vet + staticcheck
make fmt         # gofmt all source
make tidy        # tidy go.mod/go.sum
make run         # build and run with default config
make zexall      # run Zexall Z80 validation suite
```

Run a single test package:
```sh
go test ./cpu/...
go test ./disk/... -run TestGeometry
```

Launch the emulator:
```sh
./amber -config osborne.toml        # boot with Osborne Executive disks
./amber -run file.com               # run a .COM file directly (CI/testing)
./amber -trace                      # enable Z80 instruction trace output
./amber -debug-socket /tmp/a.sock   # live CPU/memory inspection socket
                                    #   (nc -U /tmp/a.sock, then 'help':
                                    #    regs/mem/pause/step/pcsample/watch)
```

## Architecture

```
main.go
  ├── config/     TOML config + built-in machine profiles
  ├── memory/     64K linear RAM + CP/M 3 banked memory
  ├── bdos/       100+ CP/M 3 system calls (api.go, file.go, console.go)
  ├── bios/       BIOS dispatch table + disk I/O state machine
  ├── disk/       Disk image formats + CP/M filesystem layer
  ├── ccp/        CP/M shell (DIR, TYPE, RUN, BYE, warm boot)
  └── ui/         TUI: menu bar, CP/M viewport, separator, status bar,
                       operator console, file picker, splash (menubar.go,
                       screen.go, statusbar.go, operator.go, splash.go)
```

### Screen layout

```
row 1        — menu bar  (always visible; Ctrl+\ or Alt+M to activate)
rows 2..H-2  — CP/M scroll region
row H-1      — separator line
row H        — status bar (drive slots + hints)
```

No external TUI library — CP/M programs write raw ANSI/VT100 escape sequences directly to stdout, which is incompatible with cell-buffer TUI libraries. All chrome is drawn with direct escape sequences.

### Execution loop

1. `main.go` loads TOML config, mounts disk images onto virtual drives A–P, initializes terminal UI.
2. Branches to `ccp.Run()` (interactive shell), direct `.COM` load (`-run`), or disk boot (`-boot`).
3. CPU steps Z80 instructions one at a time, accessing Memory.
4. CP/M entry point trapped via `OUT (0), A` → BIOS dispatch → BDOS function handler.
5. BDOS file/disk calls go through `disk/` package; console I/O flows through `bdos/console.go`.

### Key interfaces

- **`disk.DiskImage`** (`disk/image.go`) — implemented by IMD, TD0, raw img, and hostfs backends.
- **`bdos/input.go` InputRouter** — two-goroutine design: `stdinReader` (sole stdin reader → `rawCh`) + `dispatcher` (routes bytes, handles ESC+M and Ctrl+\ → `menuCh`). `ReadByte()` fires the registered `menuCallback` synchronously when the menu key is pressed.
- **`ui/menubar.go` MenuBar** — activated by Ctrl+\ (primary) or Alt+M (iTerm2 users need "Esc+" option key). Arrow keys navigate; Enter selects; Esc cancels. Drive Manager (Drives menu) is the runtime path for mounting/unmounting disks.

### Disk stack

Config specifies image paths → `disk/` auto-detects format by extension → `DiskImage` interface → `disk/fs.go` CP/M extent-based filesystem → BIOS sector read/write → BDOS file operations.

Host filesystem directories can be mounted as CP/M drives via `type = "hostfs"` in config — no format conversion needed.

**DPB selection** (`disk/drive.go` `NewDrive`): when `system_tracks = 0` (auto), the geometry is first looked up in `disk/known_dpb.go` — a small table of canonical period DPBs (Osborne 1 SSSD, Osborne Executive DD, …). On hit, the table's DPB is used verbatim; on miss (or if the table's offset yields no readable directory), `DetectSystemTracks` scores offsets 0–4 by `countCleanEntries` and `DeriveParams` derives a DPB from geometry. Add new formats by extending `knownDPBs` rather than tweaking the heuristic.

**Sector skew** lives on `DiskParams.Skew` — the BIOS sector translation table. `FS.physAddress` applies it whenever non-nil; empty means 1:1 linear. Osborne 1 SSSD uses 2:1 skew `{1,3,5,7,9,2,4,6,8,10}`; without it, file reads land on the wrong physical sectors (executable `.COM` content shows as 0xE5 padding).

### Configuration

TOML files (e.g., `osborne.toml`). The `machine` field selects a built-in hardware profile from `config/machines.go` (memory layout, I/O ports, defaults). Drive entries specify `type`, `path`, `readonly`, `system_tracks`.
