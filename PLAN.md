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

Landed June 2026 (commits 7cc86e8 + 2e08ecf; close-out pass added
SIGWINCH re-centre, sink Reset, and test hardening). The status bar /
separator referenced by the original problem statement were dropped in
c41a8e2 — the layout is now two-zone: menu bar row 1, viewport box from
row 3, horizontally centred.

**Problem (as landed).** Period titles assuming a 24-row display
(Ladder, CatChum) write absolute cursor moves that collide with amber's
menu-bar chrome and sprawl across oversized host terminals. Fix:
interpose a `cols×rows` cell buffer between BDOS console output and
stdout; render at a fixed origin. Works for every personality because
all console output funnels through `bdos/console.go consoleWrite`, with
ADM-3A → ANSI translation upstream of the funnel.

- [x] **F.1** `ui/viewport.go` cell buffer — cells + shadow + per-cell
  AND per-row dirty (per-cell added by 2e08ecf so typed spaces always
  emit), cursor, SGR state, mutex. No `Resize` method: CP/M geometry is
  profile-fixed; only the origin moves (`SetOrigin` forces full repaint).
- [x] **F.2** ANSI parser — CUP `H`/`f`, CUU/CUD/CUF/CUB, ED 0/1/2,
  EL 0/1/2, SGR, CR/LF/BS/TAB/BEL, auto-wrap, scroll-on-LF. Plus UTF-8
  decode (Osborne block glyphs arrive as multi-byte runes). DECSTBM `r`
  deliberately ignored — the buffer is the region.
- [x] **F.3** `Viewport.Write` implements io.Writer, feeds parser.
- [x] **F.4** `Viewport.Flush` — SGR-aware run coalescing per dirty row,
  parks host cursor at viewport cursor, idempotent when clean.
- [x] **F.5** `bdos.SetConsoleSink` / `Console()` funnel; all
  `outWrite*` go through the sink. `ResetConsoleOutput` also resets the
  sink's parser via an `interface{ Reset() }` assert — a program dying
  mid-CSI no longer poisons the next program's output.
- [x] **F.6** main.go wiring — viewport built when screen active, origin
  (3, centred) via `recentreViewport`, 30 Hz flush ticker shared with
  OsborneVideo, final flush in cleanup, SIGWINCH → re-centre + repaint.
- [x] **F.7** OsborneVideo sharing — **deviates from the planned
  option (a)**: `video.Out` is routed *into* the viewport, so direct-video
  ANSI is re-parsed into the same cell grid (option (b) via the ANSI
  channel). Validated green (catchum, ladder, video-hello); theoretical
  cursor-interleave hazard for titles mixing CONOUT + direct video —
  revisit only if such a title misbehaves.
- [x] **F.8** Tests — 12 in `ui/viewport_test.go`: parser, wrap, scroll,
  erase, SGR runs, UTF-8, origin flush, dirty-row minimality,
  SetOrigin-repaints.
- [x] **F.9** Validation — full suite green with the viewport in every
  interactive case's console path (15 pass / 0 fail / 1 skip).

Known limitation (accepted): no vertical-fit guard — a host terminal
shorter than `rows+2` (e.g. 24-row terminal, 24-row profile) clamps the
bottom viewport rows at the terminal's last row. Modern terminals
default taller; revisit if it bites.

---

## Accuracy audit (June 2026) — why "anything but basic software" fails

A code-verified audit traced the broad failure classes (garbage screens,
immediate exits, hangs with no input, disk errors) to four root-cause
clusters. The validation matrix is green only because the corpus is
small and write-light. Phases G–L below are the fix plan; the running
deviation inventory lives in `docs/accuracy-audit.md` (Phase G.0).

Verified root causes:

1. **Zero page** (`bios/bios.go installTraps`): 0x0005 holds the trap
   bytes `D3 00 C9` (`OUT (0),A ; RET`). Real CP/M 2.2 puts `JP <bdos>`
   there; programs read the word at 0x0006 to size the TPA or jump
   through it (DDT relocating itself, WordStar overlay loaders, memory
   probes). In amber they read **0xC900** — trap operand bytes, no BDOS
   behind it. CCP's TPA clear (0x0100–0xF000) means a jump there
   NOP-sleds into the BIOS table at 0xE000 → BOOT trap → instant warm
   boot. This is the "exits immediately" class.
2. **Disk-image write path broken four ways**:
   - fn 22 Make File returns 0xFF on image drives (`bdos/file.go`
     fnMakeFile) — anything creating a file (WordStar .$$$ work files,
     MBASIC SAVE, PIP-to-image, compilers) fails ⇒ "disk errors".
   - `writeBlockRecord` (`disk/fsrw.go`) recomputes physical addressing
     inline **without the skew table**; reads go through `physAddress`
     which applies it. On skewed Osborne 1 SSSD media writes land on
     the wrong physical sector.
   - `blockForRecord` returns `(0, nil)` for an unallocated slot inside
     an existing extent; `WriteRecord` only allocates on `err != nil`,
     so the record is written into **block 0 — the directory**.
   - `WriteRecord` never updates RC/EX or calls `WriteDirectoryEntry`;
     `fnCloseFile` doesn't flush image-backed metadata — file sizes
     silently lost. Also: `ccp.mountImage` hardcodes readOnly=true,
     `BDOS.SaveFile` rejects images (breaks CCP SAVE and the SUBMIT
     `$$$.SUB` shorten path on image-only setups), IMD WriteSector is
     in-memory only.
3. **No Osborne hardware layer**: direct-video games see flat RAM at
   0xF000 (the ui mirror is output-only); there is **no memory-mapped
   keyboard matrix** and no bank switching, so titles that scan the
   keyboard hardware never see a keypress ⇒ "hangs with no input"
   (matches the LADCONF zero-input-calls finding).
4. **No interrupt tick**: amber-z80 already exposes `CPU.INT()`,
   `NMI()`, `IFF1/IFF2`, `IM` (verified against the module source) —
   wiring a periodic tick is host-side work only, no upstream changes.

Sequencing: G and H are independent and together cover the two largest
symptom classes for BDOS-respecting software. I is the only path to
direct-video games and is gated on in-repo research (Tech Manual PDF +
ROM disassembly — no guessed addresses). J is cheap once I.1's ROM
disassembly exists. K and L polish utilities and lock everything in.

---

## Phase G — Zero-page fidelity (P0)

Landed June 2026. Implementation surfaced four additional latent bugs,
all fixed and rowed in `docs/accuracy-audit.md`: (1) CCP initialised
36-byte FCBs, so FCB2's init wiped the command-tail length byte at
0x0080 — PIP-class programs saw an empty tail and went interactive;
(2) the DMA address was never reset between program launches — SUBMIT
(which never calls fn 26) read records into the previous program's DMA;
(3) `ccp.runCOM`'s full `bios.Init` re-run replaced main's disk-handler
dispatch with the CCP's console-only set; (4) `main.go -run` cleared the
TPA after `bios.Init`, wiping the jump table. Also: fn 10 line reads
mishandled CRLF-piped input (phantom empty lines) and didn't drain bytes
stashed by fn 6/11 polls; status-only polls now report a quiet console
when stdin is a pipe (`pipedConsole()`), since "always ready" made
MBASIC eat the 'S' of SYSTEM as a break check and DDT abort its dumps.

- [x] **G.0** Create `docs/accuracy-audit.md`: deviation tables for
  zero page (addr | real 2.2 contents | amber contents | consumers |
  severity | status), BDOS fns 0–40, the 17 BIOS entries (+ Osborne
  extension entries 17–42 as a documented gap), memory map vs Osborne
  1a, hardware I/O & interrupts, and a software failure matrix
  (title | symptom | root cause | fix phase | validation case).
  Sources: `reference/cpm-2.2/cpm_22_operating_system_manual.pdf`
  §5/§6, the alteration guide, the Osborne Tech Manual, `os1-144.rom`.
- [x] **G.1** Red-first validation cases in `validation/cases/`:
  `ddt.toml` (prompt + `D100` dump — exercises `(0x0006)`),
  `stat.toml` (free-space report — fns 27/31), `pip-image-copy.toml`,
  `mbasic-save.toml`, `submit-image.toml` (write path),
  `ladder-native.toml` / `catchum.toml` (direct video; `skip` with
  reason until Phase I).
- [x] **G.2** Define `AddrBDOSEntry = 0xD206` — consistent with the
  CCP-base-0xCA00 layout already assumed by `addrAutoCmd = 0xCA07`
  (standard 60K 2.2 image: BDOS entry = CCP base + 0x806). **Verify
  against the os1-144.rom WBOOT disassembly before freezing.**
- [x] **G.3** `installTraps`: 0x0005 becomes `JP AddrBDOSEntry`
  (`C3 06 D2`) so `(0x0006)` reads a sane TPA top; the
  `OUT (PortBDOS),A ; RET` trap moves to AddrBDOSEntry. installTraps
  owns the stub so it survives every program launch (ccp.runCOM clears
  the TPA then re-runs bios.Init).
- [x] **G.4** Initialize IOBYTE at 0x0003 at boot (value from the ROM
  disassembly — don't guess).
- [x] **G.5** Extend `memory/banks.go SyncCommon` to mirror the new
  stub region; update the bios.go package doc comment (documents the
  old layout).
- [x] **G.6** Verify: unit test pins bytes at 0x0005–0x0007 and that
  `CALL (0x0006)` reaches BDOS dispatch; `ddt.toml` goes green; all 8
  existing green cases stay green.

---

## Phase H — Disk-image write path (P0)

Ordered; each step independently testable.

- [x] **H.1** Skew bug: rewrite `writeBlockRecord` (`disk/fsrw.go`) to
  use `fs.physAddress` exactly like `readBlockRecord`; delete the
  duplicated inline addressing. Unit test: write/read round-trip on a
  `DiskParams` with a non-trivial Skew.
- [x] **H.2** Sparse clobber: `blockForRecord` distinguishes "beyond
  extents" from "slot is 0"; `WriteRecord` allocates for both and must
  never write below the first data block.
- [x] **H.3** Directory persistence: `WriteRecord` reports changed
  extents; add `FS.FlushEntries` (updates RC and EX/S2, calls
  `WriteDirectoryEntry`) and `FS.AllocDirEntry` (scan for an 0xE5
  slot). Wire `fnWriteSequential`, `fnWriteRandom`, `fnCloseFile` to
  flush; track dir indices for appended extents.
- [x] **H.4** fn 22 image branch in `fnMakeFile`: AllocDirEntry, zero
  AL/RC, register openFile, return 0 (0xFF only when directory full).
- [x] **H.5** `BDOS.SaveFile` image branch via the same FS primitives —
  un-breaks CCP `SAVE` and SUBMIT `$$$.SUB` shortening on image drives.
- [x] **H.6** IMD write-back (`disk/imd.go`): serializer (header +
  per-track records, uncompressed sector type 0x01); dirty-flag flush
  on WriteSector + Close. `.img` already persists. **TD0 stays
  read-only** (LZH re-compression not worth it) — document; convert to
  .img for write use. This reverses the "Out of scope" entry below for
  IMD/IMG only.
- [x] **H.7** `ccp.mountImage` honors a read-only toggle instead of
  hardcoded `true`; surface in operator UI later.
- [x] **H.8** Verify: `mbasic-save.toml`, `pip-image-copy.toml`,
  `submit-image.toml` green; fsrw round-trip unit tests including
  multi-extent (>16K) files and a non-zero user area.

---

## Phase I — Osborne 1a hardware layer (P1)

Landed June 2026. I.2: trap ports relocated to 0x80-0x95 (the real
machine owns 0x00-0x03 for bank select); HLE addresses aligned to the
genuine 1.4 layout (BDOS entry 0xD306, BIOS 0xE100, autocmd 0xCB07);
`hw.OsborneBus` implements the bank flip-flops, monitor-ROM reads,
memory-mapped keyboard matrix (fed from host input with cycle-based
release, activating on first matrix read so BDOS-console programs are
untouched), and the 1-bit dim-attribute plane. I.5 outcome differs from
the prediction: every Yahoo binary in disks/catchum-ladder turned out
to be a *terminal* build — CATCHUM was failing not on keyboard input
but because it reads its config via raw BIOS sector I/O (fn 31 DPB +
self-computed sectors), which hostfs can't serve. From a real disk
image (harness scratch_img gained `files_from`) it boots and PLAYS —
the `catchum` case validates live gameplay ("Score" painting). The
matrix/dim-plane code is unit-tested (hw/osborne_test.go) and awaits a
genuinely Osborne-native direct-video binary to exercise it end-to-end.


- [x] **I.0** Live-inspection socket (`-debug-socket <path>`, `debug/`
  package): regs, mem dumps, pause/step, PC sampling (spin-loop
  detector), and memory-access watch ranges over a unix socket while
  software runs. One atomic load per instruction when idle; all
  CPU/memory access executes on the emulator goroutine via a request
  queue (read-only commands fall back to unsynchronized reads when the
  emulator is parked). Built as tooling for I.1/I.2: `watch` over a
  candidate address range is the empirical keyboard-matrix detector,
  cross-checking the ROM disassembly. First use immediately found and
  fixed a real bug: fn 6 (E=0xFF) blocked on an empty-but-open pipe
  instead of polling (Ladder parked inside the BDOS trap).
- [x] **I.1** Research (blocking, in-repo sources): read the memory-map
  and keyboard chapters of
  `reference/Osborne-1/Osborne1TechnicalManual_1982.pdf` (scanned —
  visual page reads); disassemble `reference/Osborne-1/os1-144.rom`
  CONST/CONIN for the keyboard matrix address + row-select encoding,
  and BOOT/WBOOT for the bank-select mechanism and true video base/
  stride. Deliverable: "Hardware map" section of the audit doc with
  page/ROM-offset citations. **No address enters Go code without a
  citation.**

  DONE — deliverable is `docs/osborne1-hardware.md` (cited to Tech
  Manual pages, os1-144.rom offsets, and the disk-resident 1.4 BIOS
  extracted from OS1SYSD.TD0's system tracks). Bank select decoded
  (OUT 0/1 = RAM/ROM+IO, OUT 2/3 = dim plane in/out), keyboard matrix
  at 0x2201-0x2280 one-hot rows with the full scancode table, FDC/PIA/
  ACIA map, 60 Hz IM 2 interrupt scheme, TeleVideo 912/920 escape set,
  and the real 1.4 memory layout (CCP 0xCB00, BDOS entry 0xD306, BIOS
  0xE100). Two conflicts found for I.2: amber's trap ports 0x00-0x15
  collide with the real bank ports 0-3 and must move; amber's HLE
  addresses should align to the real 1.4 layout.
- [x] **I.2** New `memory/osborne_bus.go`: shadow-bank read/write
  hooks — keyboard matrix reads (fed from `bdos.InputRouter` via a
  host-key → matrix-position table), video RAM at its real address,
  bank-select handling. Gate via a new `MachineProfile.Hardware` field
  in `config/machines.go`; reuse the `memory.Banks` machinery.
- [x] **I.3** Rewire `ui/osborne_video.go` base/stride from the
  verified map (config already parameterizes these).
- [x] **I.4** Key-release: terminal stdin has no key-up — timed
  auto-release (key held N ms per byte); document the limitation.
- [x] **I.5** Verify: `ladder-native.toml`, `catchum.toml` red→green
  (un-skip).

---

## Phase J — Interrupt tick (P1)

Landed June 2026 as `hw.IRQTick`: 60 Hz per the Tech Manual frame rate,
wired into both step loops, gated three ways — CPU IFF1 (INT()
self-gates), and no delivery unless the program selected IM 2 or
installed code at the IM 0/1 target 0x0038, so a gratuitous EI never
interrupts into zeroed memory. J.3's red-case search found no
ISR-installing title in the corpus; covered by hw/irq_test.go (IM 1
handler runs at a periodic rate; bare-EI and DI programs untouched).
Known deviation: amber-z80's IM 2 reads the vector from (I<<8)|0xFF
while the real machine supplies 0xF8 — vector-page-filling programs
(the common pattern) are unaffected; documented in the audit.

- [x] **J.1** In `ccp.runProgram`: when `profile.IRQHz > 0`, call
  `cpu.INT()` every `cpuHz/IRQHz` emulated cycles (the throttle loop
  already counts cycles). `INT()` self-gates on IFF1 — safe no-op
  before EI.
- [x] **J.2** ISR source/rate from the I.1 ROM disassembly (what the
  real Osborne ISR services, at what rate); ship default-off behind
  the profile field until verified.
- [x] **J.3** Verify: red case for an ISR-installing title;
  regression-run all green cases with the tick enabled.

---

## Phase K — Utility-grade BDOS gaps (P2)

Landed June 2026. K.5 audit outcome: ^S/^Q output pause, ^P printer
echo, and ^C-at-column-0 warm boot are unimplemented (interactive-only
fidelity, OPEN in docs/accuracy-audit.md); rubout-as-backspace is a
deliberate modern-terminal deviation (WONTFIX). stat case green —
pins 93k free on OS1SYSD via the real allocation vector.

- [x] **K.1** fn 27: build a real ALV bitmap (`DSM/8+1` bytes) from
  the directory + reserved dir blocks (AL0/AL1), store at
  `bios.AddrALV` (after the DPB at 0xE040+15), return its address —
  makes STAT's free-space math work.
- [x] **K.2** fn 46 (CP/M 3): compute from the same ALV builder
  instead of capacity.
- [x] **K.3** fn 16: return 0xFF for an unknown FCB (real 2.2).
- [x] **K.4** fn 23: fail if the target name already exists.
- [x] **K.5** Console audit: ^S/^Q, ^P, rubout echo semantics vs §5.2
  (`bdos/console.go`, `bdos/input.go`) — audit first, fix deviations.
- [x] **K.6** Flag in audit doc: `absRecord` ignores S2 (fine for
  floppy-sized files).

---

## Diagnostics-driven hardening (June 2026, post-Phase J)

The official Osborne diagnostics disk (`disks/os1dias.imd`, mount via
`configs/os1-diag.toml`) became the standing fidelity exerciser. Four
real bugs found and fixed by running it (KB, VIDEO, DIAG):

- BIOS jump table entries are read as *pointers* by period software —
  the table now holds real `JP <stub>` entries (commit cb1d67b).
- Arrow keys: a real Osborne delivers TeleVideo cursor codes via CONIN
  (up=^K down=^J right=^L left=^H — verified against KB.COM). The
  input router translates host ESC [ A/B/C/D (c2c4e89).
- TeleVideo console set completed: 0x7F renders as the Osborne's
  halftone block, ^K/^L/0x1E moves, ESC S consumed, ESC Q/W/E/R/T/L/M
  translated (15b1faf).
- **BDOS return flags**: real DRI BDOS exits with deterministic flags;
  amber passed the caller's stale flags through. DIAG's RLE string
  printer branches `JP Z` on fn 2's flags — blank screen-pattern was
  the symptom. Dispatch now returns flags as if `OR A` (4293e3a).

Unexplored on that disk (next session candidates): DIAG memory tests
(refresh/galpat/v-bar/diagonal), ROM test (L), DRIVE EXER (P — would
stress the FDC stubs + skew), display sector (M), SPEED.COM,
FILETEST.COM. Run interactively with -debug-socket and watch counters;
KB's full keyboard round-trip also still wants an interactive pass.

---

## Phase L — Validation expansion + audit close-out (P2)

- [x] **L.1** Red-first cases for remaining titles. Done June 2026:
  - `ddt-breakpoint` — A100 assemble / G100,103 / X register check
    (green first try; pins RST 7 patch/restore + flags at break).
  - `dbase-create` — CREATE → APPEND → LIST on a writable scratch
    image. **Red case found a P0-class BDOS fidelity bug**: amber
    keyed open-file state by FCB *address*, but real 2.2 keeps no
    out-of-FCB state — dBase II copies the default FCB into its file
    table and writes through the copy; fn 34 returned 0xFF and dBase
    aborted after CREATE. Fixed with `bdos/file.go resolveOpenFile`
    (implicit re-open from FCB contents on miss/mismatch), pinned by
    `TestCopiedFCBIsValidHandle`. Audit doc §2/§6 updated.
  - `wordstar-ws` — WS 2.26 opens C:TEST.TXT on a writable scratch
    image, types text, saves with ^KX, DIR confirms TEST.TXT exists.
    **Red case found a P0-class BDOS fidelity bug**: `fnOpenFile`
    copied directory entry EX into FCB; on EXM=1 disks (Osborne SSSD)
    the sole entry has EX=1, so WS page-sought from mid-file and hit
    EOF (Error E39) before any text was entered. Fixed `fcb.EX = 0` —
    CP/M 2.2 fn 15 always positions at the start of the file.
    Audit doc §2/§6 updated.
  - Parked (no image): Turbo Pascal compile-to-disk, and **WordStar
    INSTALL** — disks/td0/os1wrdst.td0 carries no INSTALL.COM (it's a
    pre-installed build: WS.COM + overlays + AUTOST only).
- [x] **L.2** Promote `contains` cases to golden snapshots once stable.
  Done June 2026: 17 deterministic golden files seeded; `dbase-ii`
  excluded (allow_timeout, timing-dependent output size). `make
  validate` runs 18/19 PASS (1 SKIP: turbo-pascal-3).
- [x] **L.3** Close out every audit-doc row with PASS / DEVIATION /
  WONTFIX. Done June 2026: IOBYTE hedge removed (BIOS confirmed from
  Phase I.1 docs); ^S/^Q/^P/^C and sparse-block rows marked WONTFIX;
  WordStar row updated to GREEN.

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

## Phase M — ADM-3A graphics character set (ESC g/G)

Landed August 2026. **Scope changed from the original writeup**: M.1's
research found `ESC g`/`ESC G` was already fully implemented in
`bdos/console.go consoleWrite` (commit d7842a1, June 2026) — the audit
note this phase was based on (`docs/osborne1-hardware.md:86`) was
stale, describing a gap that had already been closed without the doc
being updated. `ui/viewport.go` never needed its own copy of the
toggle: `consoleWrite` fully resolves `ESC g` graphics bytes to Unicode
glyphs before the viewport ever sees them.

The real gap was glyph-mapping accuracy: `osborneGraphics`
(`bdos/console.go`) was a best-effort guess because the source
character-generator ROM wasn't in the repo
(`reference/Osborne-1/README.md` said as much). Found and verified it:
`occ-7a3007-00-reva.rom` from
[archive.org/details/osborne-1-roms](https://archive.org/details/osborne-1-roms),
confirmed via CRC32 match against MAME's known-good hash for
`7a3007-00.ud15` (`src/mame/osborne/osborne1.cpp`). Decoded all 32
graphics-range glyphs (0x00–0x1F) as real 8×10 pixel bitmaps using
MAME's addressing formula, verified against clean 'A'/'B'/'0'
letterforms before trusting the graphics range, and manually re-picked
the closest Unicode glyph for each — 13 of 32 entries changed (e.g.
0x16 was `◥`, the real bitmap is a solid block → `█`; 0x02/0x0E were
swapped diagonal quadrants; see `bdos/console.go osborneGraphics` for
the full per-glyph reasoning). `0x13`/`0x1D` (¼/½) were left as-is —
those came from an explicit Tech Manual citation, not pixel-shape
guessing.

- [x] **M.1** Research — see above; ROM added at
  `reference/Osborne-1/occ-7a3007-00-reva.rom`, documented in that
  directory's README.
- [x] **M.2** N/A — no viewport change needed (see scope note above).
- [x] **M.3** N/A — one glyph table (`osborneGraphics`), one consumer
  (`consoleWrite`); no direct-video-path duplicate to reconcile against.
- [x] **M.4** `bdos/console_graphics_test.go`: `ESC g`/`ESC G` toggle
  round-trip, and pinned assertions for the corrected glyph values.
- [ ] **M.5** Validation case — not done; the existing unit tests cover
  the toggle and glyph table directly, and no corpus title exercising
  `ESC g` in practice has surfaced yet to build a fixture around.

Exit: `ESC g`/`ESC G` verified already-correct behaviorally; glyph
table corrected against real ROM pixel data instead of guesses;
`docs/osborne1-hardware.md` and `reference/Osborne-1/README.md` updated
to match reality; no regression in the existing green validation
matrix.

---

## Phase N — Amstrad PCW bitmapped-screen rendering (half-block)

Goal: render a PCW-style 720×256 1bpp memory-mapped framebuffer into
the terminal using Unicode half-block glyphs (`▀`/`▄`), the same
sub-cell technique terminal image viewers `chafa`/`timg` use for their
universal fallback path. None of amber's terminal targets (Cool Retro
Term included) support sixel or the Kitty graphics protocol, so a
character-cell approximation is the only rendering path that works
everywhere. **Scope note:** this phase covers only the framebuffer→text
renderer. It assumes a PCW machine profile already exists (Z80/CP/M 3
core reuse, banked memory along the lines of Phase E, 3" disk image
support) — that machine bring-up is separate future work and not
covered here.

- [ ] **N.1** Research (blocking, in-repo/period sources only — same
  citation discipline as I.1): confirm the PCW framebuffer base
  address, stride, and bit-packing (bits-per-pixel, row order) before
  any address lands in Go code.
- [ ] **N.2** Reuse the existing `memory.Memory.SetWriteHook` mechanism
  (landed Phase C.1) to watch the framebuffer range and mark
  dirty rows/bytes, rather than rescanning the full ~23 KB buffer every
  flush.
- [ ] **N.3** New renderer (e.g. `ui/pcw_video.go`): shadow bitmap fed
  by the write hook; on `Flush`, samples pairs of vertical pixel rows
  and emits `▀`/`▄`/`█`/space runs into the shared `ui.Viewport` cell
  buffer via its existing arbitrary-UTF-8-rune cell path (the same one
  Osborne block glyphs already use, `ui/viewport.go putRune`) — do not
  stand up a second independent rendering surface.
- [ ] **N.4** Dirty-row coalescing at half-block-cell granularity,
  mirroring `OsborneVideo`'s contiguous-run coalescing (Phase C.3) so
  the 30 Hz flush stays cheap.
- [ ] **N.5** Fixture + validation case following the
  `testdata/video/hello.com` + `video-hello.toml` pattern (Phase C.4):
  a minimal program (or direct memory poke via the `-run` harness) that
  draws a known test pattern (checkerboard, a few lines) into the
  framebuffer; golden-diff the rendered half-block output.
- [ ] **N.6** Unit tests mirroring `ui/osborne_video_test.go`'s shape:
  pixel-pair→glyph mapping correctness for all four on/off
  combinations, stride/bounds rejection, dirty coalescing.

Exit: the fixture pattern renders correctly as half-block glyphs in the
viewport, confirmed visually in Cool Retro Term, with no dependency on
sixel/Kitty support.

---

## Known gaps (unscheduled)

Small, real issues not yet worth a full phase. Pick up opportunistically.

- **Drive Manager `[M]ount` silently no-ops outside the repo root.**
  `pickFile` (`ui/operator.go:282`) does `os.ReadDir("disks")` against
  the process's CWD rather than a config-derived path. Running
  `./amber` from `build/` (no local `disks/` subfolder there) makes
  `M` look like a dead key — `pickFile` returns `""` on a missing/empty
  directory with no `showError`, unlike the mount-failure path
  (`ui/operator.go:130-131`). Fix direction: resolve the disks path
  against something stable instead of CWD, and surface an error when
  the picker comes up empty. Bundle with the broader ask below rather
  than a narrow CWD fix, since the right "stable path" is exactly what
  that work defines.
  - **Broader want**: centralize amber's config files and disk images
    under `~/.amber` (or similar) instead of relying on relative paths
    from wherever the binary happens to be invoked. Would also fix the
    above at the root rather than patching `pickFile` in isolation.
    No design work done yet — layout (`~/.amber/config/`,
    `~/.amber/disks/`?), migration of existing `configs/`/`disks/`
    users, and interaction with `hostfs`-mounted drives are all open.

---

## Out of scope (durable)

- TD0 write-back (LZH re-compression). IMD/IMG write-back was
  originally here too but is **reversed by Phase H** — the accuracy
  audit showed write-capable image drives are required for the target
  software class (WordStar work files, MBASIC SAVE, SUBMIT).
- Hardware-level interrupt emulation beyond what CP/M needs (full IM 2
  vector fidelity). A simple periodic `INT()` tick is in scope —
  Phase J.
- Sound, modem, serial output beyond stub-completion.
