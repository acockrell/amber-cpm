# Osborne 1A Support — Implementation Plan

Add support for the Osborne 1A: same Z80 @ 4 MHz, 64 KB RAM as the
Osborne 1, plus double-density 5.25" floppies (185 KB SSDD on top of
the original 90 KB SSSD) and a ScreenPak adapter for an 80×24 external
monitor. Shipped with CP/M 2.2 — no banked memory, so CP/M 3 was never
offered on this machine.

Amber today is strictly CP/M 3: reads Osborne 1 SSSD disks (geometry
in `disk/known_dpb.go`), always runs its own integrated CP/M 3 BDOS at
0x0005, returns 0x31 from BDOS fn 12. `--boot` is a stub.

Scope picked: machine profile + DD disks + CP/M 2.2 personality +
working `--boot` that loads a real Osborne 1 CP/M 2.2 system disk.
ScreenPak defaults to 80 cols. User has period `.imd`/`.td0` images to
validate against.

Each task below is sized to be a single commit. Tasks are independent
unless a prerequisite is called out. The order is suggested, not
mandatory — within a phase you can land tasks in any order that keeps
the build green.

---

## Phase 1 — Profile + DD geometry

Goal: amber recognises `osborne-1a`, mounts SSDD Osborne floppies,
runs well-behaved CP/M 2.2 `.COM` files via amber's existing CP/M 3
BDOS (calls 0–40 are identical in 2.2 and 3.0).

- [ ] **1.1** Add `osborne-1a` machine profile to `config/machines.go`
  (4 MHz, 80 cols, 24 rows, adm3a). Update profile lookup tests if
  any.
- [ ] **1.2** Add Osborne 1A DD entry to `disk/known_dpb.go`.
  Validate geometry, block size, reserved-track count and skew
  against a user-supplied `.imd`/`.td0` before committing. Add a unit
  test that asserts the entry is selected for the matching geometry.
- [ ] **1.3** Update `README.md` machines table + `CLAUDE.md` if it
  mentions the supported set.
- [ ] **1.4** Sample `osborne1a.toml` config in the repo root, mirroring
  the existing `osborne.toml`.

Phase exit: `./amber -config osborne1a.toml` boots; mounting the
user's Osborne 1A DD image on A shows a clean `DIR`; existing Osborne
1 SSSD path unaffected.

---

## Phase 2 — CP/M 2.2 personality

Goal: amber's existing CP/M 3 BDOS impersonates CP/M 2.2 when
configured. Independent of Phase 3 — useful on its own for running 2.2
binaries that probe the version byte.

- [ ] **2.1** Add `CPMVersion` field to `MachineProfile` in
  `config/machines.go` (default `"3.0"`); plumb through TOML parsing.
  No behavior change yet — just the config surface.
- [ ] **2.2** `bdos/console.go fnReturnVersion`: return `0x22` when
  the active config is 2.2. Unit test both branches.
- [ ] **2.3** `bdos/bdos.go` dispatch: when 2.2 mode is active, return
  the CP/M 2.2 "function not implemented" sentinel (A=0xFF,
  BA=0xFFFF) for calls ≥ 40 and the 60 / 98 / 100–110 extensions.
  Unit test that a 2.2-configured BDOS rejects fn 50 while a 3.0
  config still services it.
- [ ] **2.4** `ui/splash.go` + `ui/statusbar.go` display `CP/M 2.2`
  when configured.

Phase exit: a CP/M 2.2 program that calls fn 12 sees `0x22`; one that
calls fn 50+ gets `0xFF`; existing CP/M 3 test suite unchanged.

---

## Phase 3 — Boot real Osborne 1 system disk

Goal: `./amber -boot A:` loads CCP+BDOS from the disk's reserved
tracks and runs disk-resident CP/M 2.2 on the Z80 core. Disk's BDOS
runs natively; only BIOS calls trap to Go.

Phase 3 is bigger than 1 and 2 combined. Break it as follows; each
step keeps existing tests green and leaves the boot path either
stubbed (as it is today) or working incrementally for one well-tested
case.

### 3.A — Infrastructure (no user-visible change)

- [ ] **3.1** Refactor `bios/` dispatch to support multiple
  personalities. Today there's a single CP/M 3 dispatch table; extract
  a `Personality` interface (Dispatch, JumpTable, EntryAddr). Wire
  existing code as the `cpm3` implementation. Pure refactor — no
  behavior change, no new files used at runtime yet.
- [ ] **3.2** New file `bios/cpm22.go` with the empty CP/M 2.2
  personality skeleton: the 17-entry jump table layout
  (COLDBOOT, WBOOT, CONST, CONIN, CONOUT, LIST, PUNCH, READER,
  HOME, SELDSK, SETTRK, SETSEC, SETDMA, READ, WRITE, LISTST,
  SECTRAN), each entry a Go stub that returns "unimplemented". Not
  yet selectable from config.
- [ ] **3.3** `disk/fs.go` (or new `disk/sysarea.go`): helper to read
  raw reserved-track bytes by absolute (track, sector), bypassing the
  extent-based file layer. Unit test against a known SSSD image.

### 3.B — BIOS personality implementation

- [ ] **3.4** Implement console group in `bios/cpm22.go`: CONST,
  CONIN, CONOUT, routed through the existing `bdos/input.go
  InputRouter` and stdout writer. Implement LIST/PUNCH/READER as
  no-ops with status flags. Unit-tested where possible; manually
  testable by jumping to a tiny test ROM that just echoes chars.
- [ ] **3.5** Implement disk group in `bios/cpm22.go`: HOME, SELDSK,
  SETTRK, SETSEC, SETDMA, READ, WRITE, SECTRAN. Route through the
  existing `disk.FS` layer; SECTRAN delegates to `FS.physAddress` so
  skew tables stay in one place. Unit test READ against a fixture
  image.

### 3.C — Boot path

- [x] **3.6** `main.go bootFromDisk`: framework wired. Loads system
  image, installs CP/M 2.2 personality, swaps the CALL-5 trap for a
  JP to the on-disk BDOS, jumps to cold entry. Gated on
  `cpm_version = "2.2"` + populated `MachineProfile.SystemImage`.
  **Open**: canonical Osborne 1A addresses still wrong — empirical
  dump of a real disk shows CCP cold entry at 0xCE5C/0xCE58 (so
  CBASE = 0xCE00, BDOS = 0xD606, BIOS likely 0xE400 not 0xEF00) and
  track 0 sector 3 contains port-I/O code suggesting skew is also
  involved. Needs Osborne 1A BIOS ROM disassembly + DD-format skew
  table before -boot can complete a real boot. Tracking as 3.6a.
- [ ] **3.7** Implement WBOOT (warm boot): re-read CCP from disk each
  time, as real CP/M does. Required for `CTRL-C` in a program to
  return cleanly to the period CCP.
- [ ] **3.8** `-boot A` CLI flag wiring + `BootDrive` config field.
  Parse, validate, surface in `--help`.

### 3.D — UX + polish

- [ ] **3.9** Splash and operator console show "Booting from A:" and,
  once running, the BIOS version string read from disk if present.
- [ ] **3.10** Document the boot flow in `CLAUDE.md`; add a "Boot a
  real CP/M 2.2 system disk" section to `README.md`.

### 3.D.1 — 3.6a: Osborne 1A boot-layout investigation

- [ ] **3.6a** Disassemble `reference/Osborne-1/os1-144.rom` (the
  Osborne 1A BIOS v1.44, 4 KB — also used by late-model Osborne 1). Find the cold-boot loader's sector
  read sequence, target RAM addresses for CCP/BDOS, the BIOS jump
  table base, and the sector skew used. Update
  `osborne-1` / `osborne-1a` machine profiles with the authoritative
  values and add the Osborne 1A DD skew table to
  `disk/known_dpb.go`. Verify `-boot a` prints the period 2.2 banner.

### 3.E — Deferred until Phase 3 is working

- [ ] **3.11** Generalise to other machines whose system disks the
  mechanism can boot (Executive CP/M 3 system disks, Kaypro CP/M 2.2,
  TRS-80 Model 4). Re-plan when 3.10 is done.

Phase 3 exit: `./amber -boot A: -config osborne1a.toml` with the
user's real Osborne 1 system disk prints the period CP/M 2.2 banner
and runs DIR/STAT/PIP/etc. CP/M 3 path unchanged.

---

## Out of scope

- Banked-memory CP/M 3 on Osborne 1A. The machine doesn't have banked
  RAM. (Executive banking is now Phase 5.)
- Emulating Osborne 1 hardware port-level I/O (6821 PIA, modem,
  keyboard scanner). The Go-backed BIOS substitution in Phase 3
  sidesteps this.
- IMD/TD0 write-back (separate known limitation in CLAUDE.md).

---

## Phase 4 — CP/M 2.2 Personality Mode

Goal: Allow amber to act as a native CP/M 2.2 environment via High-Level Emulation (HLE) without requiring a real system disk. This is useful for running legacy software on machines that don't support (or don't need) the full CP/M 3.0 banked environment.

- [ ] **4.1** Add `CPMVersion` (string or enum) to `MachineProfile` in `config/machines.go`. Default to `"3.0"`.
- [ ] **4.2** Initialize `BDOS.Version` from the machine profile during startup.
- [ ] **4.3** Update `BDOS.fnReturnVersion` (Function 12) to return `0x0022` when in 2.2 mode (instead of `0x0031`).
- [ ] **4.4** Enforce memory constraints: in 2.2 mode, disable bank-switching BIOS calls (`SELMEM`, `SETBNK`) and ensure the BDOS pointer at `0x0006` reflects a non-banked 64KB map.
- [ ] **4.5** Call Filtering: Ensure extended CP/M 3.0 functions (Fn 44+) return a standard error (`0xFF` in `A`) or a safe no-op when the personality is set to 2.2.
- [ ] **4.6** Verification: Boot with an Osborne 1A profile and confirm that `STAT.COM` (2.2 version) and other legacy utilities correctly identify the OS.

---

## Phase 5 — Banked memory on Osborne Executive

Goal: actually wire `memory/banks.go` and the BIOS `SELMEM`/`SETBNK`
port handlers so the Executive's CP/M 3 personality is no longer
silently unbanked. Today `Banks` exists, the BIOS exposes ports 0x13
and 0x14, but `main.go` never instantiates banks — every profile runs
against a single 64 KB linear `memory.Memory`. Most CP/M 3 apps don't
care (BDOS is High-Level Emulated in Go) but anything that actually
calls SELMEM/SETBNK, uses BDOS fn 50 with cross-bank args, or assumes
a banked OS image silently degrades.

Split into a contained "cheap" layer (5.A) and a "full" layer (5.B)
that's only worth doing once Phase 3 boots a real period system disk.

### 5.A — Wire banks behind the existing Memory (HLE BDOS stays in Go)

- [ ] **5.1** Decide the type shape: either grow `memory.Memory` to
  embed `Banks` (active=0 by default) or introduce a `MemoryBus`
  interface implemented by both. Goal: every existing call site
  (`bdos.New`, `bios.Init`, `runCOM`, `bootFromDisk`, `ccp`) keeps
  compiling. Document the choice in a one-line comment in
  `memory/memory.go`.
- [ ] **5.2** Plumb the bus through to the amber-z80 Read/Write
  callbacks so a bank switch redirects CPU memory access atomically.
  Add a unit test that flips active bank mid-instruction and confirms
  the next fetch reads the new bank.
- [ ] **5.3** Gate bank wiring on `MachineProfile.Banked` (new bool,
  default false; true for `osborne-executive`). Non-banked profiles
  keep today's flat layout — no behavior change for Osborne 1, 1A,
  Kaypro, TRS-80, generic.
- [ ] **5.4** Hook BIOS `SELMEM`/`SETBNK` handlers in `main.go` to
  `Banks.Select`. Today both fields are `nil` in `bios.Handlers`.
- [ ] **5.5** Call `Banks.SyncCommon` after `installTraps` and
  `installBIOSTable` so the page-0 JP/OUT-trap exists in every bank.
  Unit test: trap at 0x0005 reachable from bank 1.
- [ ] **5.6** BDOS fn 50 (move with bank args): honour the
  source/destination bank fields instead of treating both as the
  active bank. Unit test cross-bank copy.
- [ ] **5.7** Sector DMA: snapshot the bank that was active when the
  read was issued; write the sector into that bank even if the app
  banks while waiting. Unit test by switching banks between
  `setDMA` and the BIOS READ completion.

Phase 5.A exit: Executive boots its HLE CP/M 3 with banks live but
unused by most apps; a synthetic test program that calls SELMEM and
peeks the other bank sees the expected contents; existing test suite
green; non-Executive profiles bit-identical.

### 5.B — Boot the disk's real banked BDOS (couples to Phase 3)

Only worth landing once Phase 3 can load CCP+BDOS from a real
Executive CP/M 3.1 system disk.

- [ ] **5.8** Disk loader places the on-disk BDOS image in bank 1 at
  its canonical OS RSX address (derived from the disk's reserved
  tracks + the Executive BIOS layout).
- [ ] **5.9** Disable the integrated-BDOS OUT-trap at 0x0005 when
  booting a real system disk (or only trap when active bank == 0 and
  a runtime flag says HLE is on). The disk's BDOS runs natively; only
  BIOS calls trap to Go.
- [ ] **5.10** SELMEM/SETBNK become true bank switches that also
  coherently move interrupt frames and DMA targets — verify against a
  period Executive `.imd` that exercises banking.
- [ ] **5.11** Splash + operator console show "Banked" once active.

Phase 5.B exit: `./amber -boot A: -config osborne-executive.toml`
with a real CP/M 3.1 system disk runs the period banked BDOS and
period utilities (`SHOW`, `RMAC`, etc.) report the banked memory
correctly.

### Out of scope for Phase 5

- Banked CP/M 3 on Osborne 1 / Osborne 1A / Kaypro / TRS-80. None of
  these machines had banked RAM in their stock configuration.
- Multi-bank common areas larger than page 0. Executive's layout is
  single-page-common; revisit only if a target machine needs more.

