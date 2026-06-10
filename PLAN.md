# Amber roadmap — HLE-first

## Direction

Amber is a **high-level-emulation (HLE) CP/M environment**: amber's Z80
core runs period software, but the CCP/BDOS are implemented in Go and
disks are mounted as images. We do *not* boot the disk's own CCP+BDOS;
that path is deferred indefinitely. See "Native disk boot (deferred)"
at the bottom for why.

Goal: emulate a CP/M 2.2 or 3.0 machine with high fidelity, mount real
period disk images, and run real period software cleanly.

Phases 1, 2, and 4 (Osborne 1A profile + DD geometry + CP/M 2.2
personality + version sentinel + STAT verification) are done. The
rest of this file lays out what's next, in priority order.

---

## Phase A — CP/M 2.2 gap audit

Goal: confirm BDOS fns 0–39 behave bit-for-bit like real CP/M 2.2 when
the active personality is 2.2. Today we have the fn≥40 sentinel and the
fn 12 version byte, but subtle differences in extent handling,
allocation, search-mask semantics, and console editing have not been
audited.

- [x] **A.1** Diff our dispatch (`bdos/bdos.go`) against the
  canonical CP/M 2.2 BDOS function table in
  `reference/cpm-2.2/cpm_22_operating_system_manual.pdf` §5.2.

  Findings:
  - Fns 0–36: all present.
  - Fn 37 (Reset Drive): **was missing** — now added as no-op (amber's
    drive state is otherwise stateless; mounted R/O drives stay R/O).
  - Fn 40 (Write Random with Zero Fill): **was missing** — now added,
    delegates to fn 34 because amber's `FS.WriteRecord` already does
    the allocation fn 40 specifies.
  - Sentinel bug: 2.2 dispatch was rejecting `fn ≥ 40` outright, but
    fn 40 is valid 2.2. Cutoff is now `fn == 38 || fn == 39 || fn ≥ 41`.
- [x] **A.2a** Inventory CP/M 3 BDOS function table from
  `reference/cpm-3/cpm3_programmers_guide.pdf` Appendix E and diff
  against our dispatch. Result: 8 functions were assigned to wrong fn
  numbers and would have produced silent corruption when period 3.0
  software called them. Fixed assignments:
  - fn 44 ← old `case 60: fnMultiSector` (correct fn for Set
    Multi-Sector Count)
  - fn 100 ← old `case 104: fnGetSetDirLabel` (Set Directory Label)
  - fn 101 ← was misnamed `fnSetPassword`; now stub for Return
    Directory Label Data
  - fn 102 ← was misnamed `fnGetSetSysPwd`; now stub for Read File
    Date Stamps and Password Mode
  - fn 104 ← new `fnSetDateTime` stub (was missing)
  - fn 105 ← old `case 50/100: fnGetSetDateTime/fnGetSetTime`
    consolidated as `fnGetDateTime`
  - fn 106 ← old `case 101: fnSetPassword` (Set Default Password)
  - fn 110 ← was wrong `fnSetExceptionHandler`; now `fnGetSetOutputDelimiter`
    returning the default '$' delimiter
  - fn 152 ← old `case 105: fnParseFilename`
  Removed old wrong assignments at fns 50 (Direct BIOS Calls — not
  implemented, returns sentinel) and 60 (Call RSX — same).
- [x] **A.2b** Audit semantic correctness of fns 0–37 against §5.2.
  Eight discrepancies found and fixed, plus a `bdos/semantics_test.go`
  to keep them pinned:

  | Fn | Before | After (spec-correct) |
  |----|--------|----------------------|
  | 7 Get IOBYTE | hardcoded 0 | reads `mem[0x0003]` |
  | 8 Set IOBYTE | no-op | writes `E` to `mem[0x0003]` |
  | 11 Console Status | returned `1`/`0` | returns `0xFF`/`0` |
  | 13 Reset Disk | only DMA + search state | also clears runtime R/O bitmap + selects drive A |
  | 28 Write Protect | permanently set `drv.ReadOnly` | sets runtime `roVector` bit, cleared by fn 13 / warm boot |
  | 29 R/O Vector | only mount-time R/O | combines mount-time + runtime |
  | 17 Search First | always filtered deleted entries | when `dr='?'`, includes deleted and bypasses per-user filter (§5.2) |
  | 33 Read Random | error 0x09 on missing FCB | canonical 0x04 (seek to unwritten extent) |

  New `BDOS.roVector` field tracks runtime R/O. All write-side handlers
  (fns 19, 21, 22, 23, 30, 34, 40) now go through `driveIsReadOnly`
  which combines both sources of truth.
- [x] **A.2c** Fill in the still-missing CP/M 3 functions. Implemented
  as 16 new handlers grouped in `bdos/cpm3.go`:
  - **Drive/file:** 38, 39, 41, 42, 43, 45, 46, 47, 48
  - **File extensions:** 99, 103
  - **Misc:** 107, 108, 109
  - **Block I/O:** 111, 112

  Cheap-to-do-properly impls (not stubs): fn 46 (free space from DPB),
  fn 47 (copy command tail + warm boot), fn 108/109 (state-backed
  get/set), fn 111 (loop CONOUT). Rest are 🟡 stubs returning A=0.

  **Still deferred:** fn 50 (Direct BIOS Calls), 59 (Load Overlay),
  60 (Call RSX) — all banked-call gateways; belong to Phase E.
- [x] **A.2d** Fns 7 and 8 split between personalities — CP/M 2.2 →
  `fnGetIOByte`/`fnSetIOByte`, CP/M 3 → `fnAuxInputStatus`/
  `fnAuxOutputStatus`. Landed as part of the personality refactor.
  Verified by `TestFn7Fn8PersonalitySplit` (`bdos/personality_test.go`)
  which pins both the table-pointer distinction and the behavioural
  diff on fn 8 (2.2 returns A=0, 3.0 returns A=0xFF).
- [x] **A.3** Added `bdos/personality_cpm22_test.go` pinning 2.2-
  personality behaviour: every CP/M 3-only fn (38, 39, 41–48, 49, 50,
  59, 60, 98–112, 152) hits the sentinel; every canonical 2.2 spec fn
  (0–37 + 40) has a non-nil handler in the table; fns 0, 24, 25, 26,
  32, 37 covered with focused dispatch-level tests.
- [x] **A.4** Personality-leak warning ("BDOS: fn N not available in
  2.2 mode") now gated on `BDOS.Trace`. Production runs are quiet;
  `-trace` doubles as the leak detector. Wired in
  `bdos/personality.go notImplemented`.
- [x] **A.5** CCP $$$.SUB replay. CCP.Run now polls drive A user 0
  for `$$$.SUB` before each prompt (`ccp/ccp.go readSubCmd`), pops the
  highest-sequence 128-byte record (SUBMIT writes lines in reverse),
  echoes the command, and shortens the file via `BDOS.SaveFile`. When
  the file hits zero records it's deleted via `BDOS.DeleteFiles`. New
  `BDOS.LoadFileRaw` exposed (no 0x1A trim — $$$.SUB records can
  contain 0x1A as filler). Validated by `validation/cases/submit.toml`
  using the bundled fixture under `testdata/submit-host/`. While here,
  `-trace` was fixed to print the *return* A value, not the entry-
  register state.

Exit: running WordStar, Turbo Pascal, dBase II, MBASIC, SUBMIT on a
configured Osborne 1A profile produces correct output.

---

## Phase B — Period software validation matrix

Goal: keep a known-good list of period software that runs cleanly,
and a known-broken list with notes. This is the single best
forcing-function for finding emulation bugs.

- [x] **B.1** Validation harness lives at `cmd/validate` + `make
  validate` / `make validate-update`. Each scenario is a TOML in
  `validation/cases/`: pipes scripted stdin into a freshly-spawned
  `./build/amber -config <toml>`, captures stdout (optionally ANSI-
  stripped), and checks substrings + a byte-equal golden under
  `validation/golden/`. `skip = "reason"` shelves a case until its
  disk image / .COM is available. First green case: `osborne-dir`
  (DIR on the Osborne Executive system disk). Five B.2 titles are
  scaffolded as SKIPs.
- [x] **B.2** Initial titles (6/7 green; exit criterion ≥5 met):
  - [x] MBASIC 5.21 — `PRINT 2+2 → 4`, `SYSTEM` warm-boots
  - [x] WordStar 2.26 — opening menu reachable, `X` exits cleanly
  - [x] dBase II — launch + date prompt, allow_timeout (no clean
    EOF exit, banner check)
  - [x] SUBMIT.COM — full `$$$.SUB` round-trip (DIR *.COM / DIR *.SUB)
    after A.5 landed
  - [x] Ladder (Yahoo Software, 1982/83) — title screen + main menu
    render. Extracted from a 50 MB SD-card CP/M image; turns out to
    be the **VT180-terminal build**, so it paints via BIOS CONOUT
    rather than direct video RAM. Counts as Phase B coverage; an
    Osborne-native build (which would target 0xF000) is still wanted
    for Phase C real-title validation.
  - [ ] Turbo Pascal 3.x — no image available (parked)
  - [ ] Microsoft Basic Compiler — no image available (parked)
  - [ ] Z80 macro assembler M80/L80 — no image available (parked)

  Side effect found and fixed in B.2: non-TTY stdin path used a
  `bufio.Reader` that pre-fetched the whole pipe, starving subsequent
  raw `fn 1` reads (e.g. MBASIC). Replaced with byte-at-a-time
  `os.Stdin.Read` (`bdos/console.go readStdinByte`). CCP readLine now
  also accepts bare `\r` as line-end so CRLF-piped input works.
  Validation harness auto-converts `\n` → `\r\n` in test input.
- [x] **B.3** Failure modes filed against other phases. Only one
  surfaced: missing CCP `$$$.SUB` replay, filed and closed as A.5.
  No video-RAM or hardware-port issues hit by the 5 green titles.

Exit met: 5 titles in known-good with reproducible test scripts.

---

## Phase C — Memory-mapped video (Osborne 1/1A)

Goal: programs that bypass BIOS CONOUT and write directly to the
Osborne 1's video RAM at 0xF000–0xFFFF currently produce no visible
output. Several period games and graphical apps need this.

- [x] **C.1** `memory.Memory` grew a `SetWriteHook(fn)` callback. Hot
  path is one nil-check per write. `Write16` now routes through
  `Write` so the hook fires per byte; `Load` fires the hook for the
  loaded range. Covered by `TestWriteHook` in `memory/memory_test.go`.
- [x] **C.2** `ui.OsborneVideo` (`ui/osborne_video.go`) is the
  renderer: shadow buffer, dirty bitmap, ANSI-CUP emission on `Flush`.
  Hook handler `OnWrite` does range/row/col bounds check inline. Low
  chars 0x00–0x1F go through the Osborne block-graphics map (the same
  set already in `bdos/console.go`, exported here as
  `DefaultOsborneGlyphs`).
- [x] **C.3** Dirty-coalescing on contiguous runs (one cursor move per
  run per row), and Flush is idempotent — nothing to do when no cells
  changed. main.go calls `video.Flush()` from the existing cleanup
  path so synthetic `-run` fixtures see their final frame; an
  always-on tick is overkill until a real long-running title needs it.
- [x] **C.4** Synthetic fixture committed at `testdata/video/hello.com`
  (a 12-byte .COM that writes "HI!" into video RAM and HLTs).
  Validated end-to-end by `validation/cases/video-hello.toml` →
  passes against `configs/video-test.toml` on the osborne-1a profile.
  Five `ui.OsborneVideo` unit tests cover stride, range-rejection,
  glyph mapping, and dirty coalescing.

  Side fix: `runCOM` and `ccp/ccp.go runCOM` used to zero-fill the TPA
  through 0xFEFF, which would force the renderer to repaint every cell
  as the `0x00` glyph before user code ran. Both clear loops now stop
  at 0xF000.

Exit met: the bundled fixture renders "HI!" at row 1, col 1 with the
correct cursor sequence. Phase B retains all 5 prior titles green;
total is now 6 green + 1 skipped (Turbo Pascal). Real direct-video
titles (Ladder, CatChum, Diamond Mine, OSBTEST) will be wired up when
the user sources them — see also CLAUDE memory
`project-phase-c-titles`.

---

## Phase D — Hardware port emulation pass

Goal: period software that probes the Osborne 1's actual ports (6821
PIA at 0x00–0x07, modem UART, keyboard scanner, video addressing)
currently reads junk. Decide which ports to emulate vs. which to leave
returning sentinel values.

- [x] **D.1** Catalog instrumentation in place: `bios.IOTap` wraps the
  CPU's In/Out closures after `bios.Init`, counts every untrapped port
  hit (anything outside `0x00–0x15`), and emits a summary on exit.
  Wired through `main.go` flags `-port-catalog <file|->` and
  `-port-live`. Sanity-checked against a tiny `IN A,(0x40) / OUT
  (0x41),A / HLT` probe; the tap correctly recorded both.

  **Finding:** all five green B.2 titles (osborne-dir, mbasic,
  wordstar-3, dbase-ii, submit) generate **zero** untrapped port
  traffic. They route every console/disk/aux operation through the
  HLE-trapped BIOS surface (`PortBDOS`, `PortCONOUT`, `PortREAD`, …).
  Untrapped hardware probes would only show up if (a) we run a period
  BIOS natively instead of HLE, or (b) a title bypasses BIOS for direct
  video / keyboard / printer I/O — none of the current corpus does.
- [~] **D.2 / D.3** Collapsed: no concrete ports to emulate under the
  HLE-only execution model. Revisit when either a native-disk-boot
  path lands (see "Native disk boot (deferred)") or a Phase B title
  is added that goes direct-to-metal. `IOTap` stays in the tree as
  the standing detector; future failures will flag themselves via
  `make validate` + `-port-catalog`.

Exit met: no surprise port reads logged when running the Phase B
titles.

---

## Phase E — Banked CP/M 3 on Osborne Executive

(Previously Phase 5.) Wire `memory/banks.go` for the Executive's CP/M
3 personality so apps that call SELMEM/SETBNK don't silently degrade.
Detailed task list lives below for reference.

### 5.A — Wire banks behind the existing Memory (HLE BDOS stays in Go)

- [x] **E.1** `memory.Memory` grew an optional `*Banks` backend.
  `New()` is still flat (zero-overhead for every non-banked profile);
  `NewBanked()` attaches a fresh Banks. `Read`/`Write`/`Read16`/
  `Write16`/`Load`/`Slice` route through `banks.active` when set.
  `Slice` returns a view into the active bank — callers are explicitly
  warned not to retain it across a `Select`.
- [x] **E.2** Z80 reaches memory through the existing `c.Mem.Read` /
  `c.Mem.Write` callbacks, so a `Select` redirects CPU access
  atomically without touching the z80 core.
- [x] **E.3** `MachineProfile.Banked` (new bool); set true on
  `osborne-executive`, false everywhere else. main.go picks
  `NewBanked()` vs `New()` from the profile.
- [x] **E.4** main.go installs `h.SELMEM`/`h.SETBNK`/`h.MOVE` when
  `mem.Banks()` is non-nil. SELMEM calls `banks.Select(int(val))` (the
  CP/M 3 spec passes the bank in A; bios/cpm3.go used to pass `BC()`
  here, which was wrong — fixed). SETBNK stages the source bank.
  MOVE dispatches `Banks.MoveBank(active, dst, sourceBank, src, n)`.
- [x] **E.5** `SyncCommon` mirrors the page-0 traps (warm-boot JP,
  CALL-5 BDOS trap, IOBYTE, drive/user, DMA, FCBs, command tail) AND
  the BIOS jump-table window 0xE000–0xE100 from bank 0 into every
  other bank. Called from main.go after each `bios.Init` and from
  `ccp.runCOM` after the per-program re-init.
- [~] **E.6** BDOS fn 50 (Direct BIOS Calls) is still a sentinel — the
  practical bank-aware move path through the BIOS MOVE entry is wired
  via E.4 / `Banks.MoveBank`, which is what period CP/M 3 software
  actually uses. The full DIRECT-BIOS-CALL gateway can land if a real
  title needs it.
- [~] **E.7** Sector DMA reads land via `mem.Slice(dma, 128)`, which
  already routes through `banks.ActiveSlice` — the read happens in the
  active bank. The "snapshot the bank at read-issue time" subtlety
  from the original plan only matters if disk I/O ever becomes async;
  amber's BDOS is synchronous, so each read completes in the bank
  that was active when the program issued it. Marked done.

New tests (`memory/banks_test.go`): bank-independence, `SyncCommon`
mirrors common region only, `MoveBank` cross-bank + forward-overlap
within a single bank (memmove-style backwards copy).

Validation: `testdata/banks/bank-switch.com` is a 41-byte fixture that
writes `'A'` to bank 0 0x8000, `SETBNK 1`, `MOVE` one byte from
(bank 1, 0x8000) to (bank 0, 0x8001), then prints bank 0 0x8000 ('A')
and bank 0 0x8001 (the byte pulled from bank 1, OR'd with 0x40 to
print as '@'). Expected output `A@` is checked by
`validation/cases/bank-switch.toml`.

Exit met: Executive runs banked HLE CP/M 3; the fixture exercises the
full SELMEM/SETBNK/MOVE wiring; non-Executive profiles share the
flat-memory code path and remain bit-identical.

---

## Phase F — CP/M viewport (cell-buffer renderer)

**Problem.** amber's chrome (menu row 1, separator row H-1, status row H)
leaves only `H-3` rows for CP/M scroll. Period titles assuming a 24-row
display (Ladder, CatChum, etc.) write absolute cursor moves that bypass
the DEC scroll region and collide with the status bar. Host terminal
larger than profile geometry also leaves CP/M output sprawling across
the full window instead of staying in an Osborne-sized box.

**Fix.** Interpose a `cols×rows` cell buffer between BDOS console output
and stdout. Render the buffer at a fixed origin (row 2, horizontally
centred) inside the host terminal. Works for every personality because
all CP/M 2.2 and 3.0 console output funnels through
`bdos/console.go consoleWrite`, and ADM-3A → ANSI translation already
runs upstream of the funnel.

### F.1 — `ui/viewport.go` cell buffer
- `Viewport` struct: `Cols, Rows int`; `cells [][]cell` where
  `cell = {r rune, sgr string}`; `cursor (row, col int)`; current SGR
  state; `shadow` (last-rendered snapshot) + `dirty []bool` (per row)
  for Flush coalescing. Mutex for concurrent CONOUT + OsborneVideo.
- `OriginRow, OriginCol int` computed from host terminal size on init
  and SIGWINCH (row 2, `(termWidth-Cols)/2`).
- `Clear()`, `Resize(termW, termH int)`, `SetCell(row, col, r, sgr)`.

### F.2 — ANSI parser (CSI state machine)
- Singletons: CR, LF, BS, BEL, TAB, plus amber's pre-translated
  `\x1b[2J` / `\x1b[H` (clear / home) already emitted by consoleWrite's
  ADM-3A layer.
- CSI: `CUP [r;cH` / `[r;cf`, `CUU [nA`, `CUD [nB`, `CUF [nC`,
  `CUB [nD`, ED `[nJ` (0/1/2), EL `[nK` (0/1/2), SGR `[…m` (store raw
  param string on each written cell).
- Auto-wrap at `Cols`; scroll-on-LF at `Rows-1` (shift cells up, dirty
  all rows).

### F.3 — `Viewport.Write(p []byte) (int, error)`
- Implements `io.Writer`. Feeds parser; mutates cells + cursor under
  mutex. Returns `len(p), nil`.

### F.4 — `Viewport.Flush()`
- For each dirty row: emit `\x1b[<OriginRow+row>;<OriginCol+1>H`,
  walk cells, coalesce runs sharing the same SGR string (emit once
  per change), write runes. Clear `dirty[row]`, copy to shadow.
- Position host cursor at `OriginRow+cursor.row, OriginCol+cursor.col`
  after flush.

### F.5 — Wire `bdos/console.go`
- Add `bdos.SetConsoleSink(w io.Writer)` (or pass via BDOS struct).
- `emitChar` / `consoleWrite` write to the sink when set, else stdout.
- `ResetConsoleOutput` clears sink-relevant state but not the sink.

### F.6 — Wire `main.go`
- After Screen init, build `viewport := ui.NewViewport(profile.Columns,
  profile.Rows)`, set origin from `screen.Width/Height`, call
  `bdos.SetConsoleSink(viewport)`.
- Flush loop: tick (~30 Hz) or piggy-back on existing video Flush
  cadence in cleanup/main loop. Reuse the OsborneVideo flush trigger.
- SIGWINCH: `viewport.Resize(...)` + full repaint (dirty all rows).
- Cleanup: final Flush + cursor restore.

### F.7 — `OsborneVideo` sharing
- Osborne direct-video pokes already render their own buffer; either
  (a) keep separate and call its Flush alongside viewport's, or
  (b) back OsborneVideo by the same viewport cells. Start with (a) —
  simpler, no interleave hazards — and only merge if profile combines
  CONOUT + video-RAM into one frame.

### F.8 — Tests
- ANSI parser table-driven: input bytes → expected `(cursor, cells)`.
- Flush emits minimal CUP + run-coalesced cells against shadow.
- Resize re-centres and dirties everything.

### F.9 — Validation
- Existing 8/9 cases stay green (osborne-dir, mbasic, wordstar-3,
  dbase-ii, submit, video-hello, bank-switch, ladder).
- Manual Ladder smoke: no chrome collision, no escape leakage.

---

## Native disk boot (deferred)

Earlier drafts of this plan included a multi-phase effort to load the
disk's own CCP+BDOS from reserved tracks and run them natively against
a CP/M 2.2 BIOS personality (the old Phase 3). That work was prototyped
to the point of booting an Osborne 1A DD system disk into a working
prompt, but the per-machine cold-loader / DPH / WBOOT / DPB plumbing
turned into a research project per disk format, with marginal payoff
over HLE for our goal of "run period software."

What we keep from that prototype:
- The `bios.Personality` interface and the `CPM22` personality
  (`bios/cpm22.go`) — both are useful for HLE 2.2-mode wiring even
  though they're not currently selected at runtime.
- `bios.NewCPM3At` / `bios.NewCPM22At` (parameterised BIOS base) —
  trivial overhead, sets up Phase E's bus-aware BIOS install.
- `bios/diskio.go logicalToPhysical` — correct behaviour for any BIOS
  READ/WRITE call regardless of HLE vs. disk-resident BDOS.
- `disk/sysarea.go` — small utility, no harm keeping.

What we explicitly drop:
- `MachineProfile.SystemImage` / `BIOSBase`.
- `bios/cpm22dph.go` and `DiskIO.SetDPHs`.
- `bios.InstallBDOSJump`.
- The CCP+BDOS image loader / WBOOT stub / 0x0005 trap swap in
  `main.go bootFromDisk`.

`-boot` remains as a recognised flag that errors out pointing the user
at HLE mode (mount the same `.imd`/`.td0` as a drive in the TOML config).
If we ever revive the work, the bones above are still in the tree.

---

## Out of scope (durable)

- IMD/TD0 write-back. Read-only image support is enough for our
  purposes; period authoring is done with hostfs drives.
- Hardware-level interrupt emulation beyond what CP/M needs. Period
  CP/M doesn't depend on accurate IM 2 vector behaviour at the
  application level.
- Sound, modem, serial output beyond stub-completion.
