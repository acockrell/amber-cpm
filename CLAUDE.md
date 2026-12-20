# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What This Is

**Amber** — CP/M 2.2 / 3.0 emulator in Go targeting late-generation Z80 machines (primarily Osborne 1/1A and Osborne Executive). Emulates the full BDOS function set of both versions (personality-switched), banked memory, real period disk images (ImageDisk `.imd` with write-back, TeleDisk `.td0` read-only, raw `.img`), and the Osborne 1 hardware bus (bank-select ports, memory-mapped keyboard matrix, dim plane, 60 Hz IRQ tick). Accuracy ledger: `docs/accuracy-audit.md`; cited hardware map: `docs/osborne1-hardware.md`; roadmap + history: `PLAN.md`.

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
make validate    # period-software validation matrix (cmd/validate, golden snapshots)
make build-tools # build amber-config and the cmd/ helper tools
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
  ├── memory/     64K linear RAM + CP/M 3 banked memory + bus/debug hooks
  ├── bdos/       100+ CP/M system calls, 2.2/3.0 personalities, input router
  ├── bios/       trap stubs + real-JP jump table + disk I/O state machine
  ├── disk/       Disk image formats + CP/M filesystem layer (read+write)
  ├── ccp/        CP/M shell (DIR, TYPE, RUN, BYE, warm boot)
  ├── hw/         Osborne 1 hardware bus (banks, keyboard matrix, dim
  │                    plane) + 60 Hz IRQ tick — docs/osborne1-hardware.md
  ├── debug/      -debug-socket live inspection (regs, mem, pause/step,
  │                    pcsample, watch) — the fidelity-debugging workhorse
  ├── cmd/        helper tools: amber-config (TUI config editor), diskinfo,
  │                    extract, mkscratch, runtrace, validate
  └── ui/         TUI: menu bar, CP/M viewport, separator, status bar,
                       operator console, file picker, splash (menubar.go,
                       screen.go, viewport.go, operator.go, splash.go)
```

### Screen layout

Two-zone layout (status bar/separator dropped in c41a8e2):

```
row 1        — menu bar  (always visible; Ctrl+\ or Alt+M to activate)
row 2        — spacer
rows 3..3+R  — CP/M viewport: a cols×rows cell buffer (ui/viewport.go)
               pinned at a fixed origin, horizontally centred. All BDOS
               console output funnels through it (bdos.SetConsoleSink);
               OsborneVideo direct-video output is routed into the same
               buffer. Flushed at 30 Hz with dirty-row run coalescing.
```

No external TUI library — CP/M programs write raw ANSI/VT100 escape sequences which the viewport's CSI parser interprets into cells; chrome is drawn with direct escape sequences.

### Execution loop

1. `main.go` loads TOML config, mounts disk images onto virtual drives A–P, initializes terminal UI.
2. Branches to `ccp.Run()` (interactive shell), direct `.COM` load (`-run`), or disk boot (`-boot`).
3. CPU steps Z80 instructions one at a time, accessing Memory.
4. CP/M entry point trapped via `OUT (0), A` → BIOS dispatch → BDOS function handler.
5. BDOS file/disk calls go through `disk/` package; console I/O flows through `bdos/console.go`.

### HLE fidelity invariant

Anything period software can READ must look like a real CP/M 2.2
machine — trap opcodes are never visible. The word at 0x0006 is the
genuine 1.4 BDOS entry (0xD306); the BIOS table at 0xE100 holds real
`JP` entries (programs read the operands as pointers); BDOS calls
return deterministic flags (`OR A` semantics — software branches on
them); out-of-range fns return the DRI zeros in 2.2 mode. Violations
of this invariant have been the root cause of nearly every "program
exits/hangs/blank-screens mysteriously" bug — see docs/accuracy-audit.md
before adding any new trap or stub.

The official Osborne diagnostics (`disks/os1dias.imd`,
`configs/os1-diag.toml`) are the standing fidelity exerciser — run
them interactively with `-debug-socket` after hardware-layer changes.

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
