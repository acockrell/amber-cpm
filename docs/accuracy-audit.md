# Accuracy audit — CP/M 2.2 / Osborne 1a

Status: living document. Seeded June 2026 from the Phase G/H audit
(PLAN.md), updated as phases land. Each row is a deviation from real
CP/M 2.2 or real Osborne hardware, with the consumer software that
notices and the fix status.

Sources: `reference/cpm-2.2/cpm_22_operating_system_manual.pdf` §5/§6,
CP/M 2.2 alteration guide, `reference/Osborne-1/Osborne1TechnicalManual_1982.pdf`,
`reference/Osborne-1/os1-144.rom`. Hardware-layer rows (Phase I) must
cite a Tech Manual page or ROM offset before any address enters Go code.

## 1. Zero page (0x0000–0x00FF)

| Addr | Real CP/M 2.2 | Amber (before) | Amber (now) | Consumers | Status |
|------|---------------|----------------|-------------|-----------|--------|
| 0x0000-02 | `JP BIOS+3` (WBOOT) | same | same | everything; BIOS-base discovery via (0x0001) | PASS |
| 0x0003 | IOBYTE, init by cold boot | zeroed memory, never reset | same; warm boot deliberately preserves it | STAT VAL:, redirection-aware apps | PASS (Osborne 1.4 BIOS cold-boot writes 0x00 to 0x0003 — confirmed from os1-hardware.md + ROM disassembly, Phase I.1) |
| 0x0004 | drive/user byte | same | same | CCP, programs probing default drive | PASS |
| 0x0005-07 | `JP BDOS` — word at 0x0006 = BDOS entry = TPA top | `OUT (0),A; RET` — (0x0006) read as **0xC900** garbage | `JP 0xD306` (real 1.4 BDOS entry); trap relocated behind it (`bios.AddrBDOSEntry`) | DDT (self-relocation), WordStar overlays, anything sizing TPA | **FIXED** (Phase G) — `bios/traps_test.go`, `validation/cases/ddt.toml` |
| 0x0008-0x38 | RST vectors, free | free RAM | same; `hw.IRQTick` delivers the 60 Hz frame interrupt when a handler is visible (IM 2 selected or code at 0x0038) | ISR-installing programs | **DONE** (Phase J) — deviation: amber-z80 IM 2 vector byte is 0xFF, real machine supplies 0xF8 |
| 0x005C / 0x006C | default FCB1/FCB2, **16 bytes each** | CCP zeroed **36 bytes** per FCB → FCB2 init wiped 0x0078-0x008F incl. the tail length byte at 0x0080 | 16-byte init + explicit 0x7C-0x7F (FCB1 CR/R0-R2) clear | PIP and every program parsing the command tail — they saw an empty tail and dropped into interactive mode | **FIXED** (found during G/H) — `validation/cases/pip-image-copy.toml` |
| 0x0080 | command tail; default DMA, reset to 0x0080 on every program load / warm boot | DMA never reset between programs — fn 26 setting leaked from PIP into SUBMIT | `BDOS.ResetDMA()` on every CCP program load | SUBMIT (never calls fn 26), any default-DMA program run after a fn-26 caller | **FIXED** — `validation/cases/submit-image.toml` |

Also fixed in the same area: `ccp.runCOM` used to re-run `bios.Init`
with the CCP's console-only handler set, silently replacing main's
full disk-handler dispatch after the first program launch; and
`main.go -run` cleared the TPA *after* `bios.Init`, wiping the BIOS
jump table. Both now use `bios.ReinstallTables` (memory-only restore).

## 2. BDOS functions (CP/M 2.2 set)

Fns 0–37 + 40 were audited in Phase A (see PLAN.md A.2b table for the
eight discrepancies fixed there). New findings from Phase G/H:

| Fn | Spec (§5.2) | Deviation found | Status |
|----|-------------|-----------------|--------|
| 10 Read Console Buffer | reads a line, echoes | CRLF-piped input produced a phantom empty line after every real line (the '\n' partner of '\r'); no echo in pipe mode; bytes stashed by fn 6/11 polls were lost | **FIXED** — swallowLF + pending-byte drain + echo in `readLineClassic` |
| 11 Console Status / 6 (0xFE) / BIOS CONST | 0xFF if key pressed | a pipe always has bytes queued, so scripted runs made programs eat input as break-checks (MBASIC ate the 'S' of SYSTEM) or abort listings (DDT) | **POLICY** — status-only polls report quiet console when stdin is a pipe (`pipedConsole()`); blocking reads unaffected. Interactive TTY behavior unchanged |
| 16 Close File | 0xFF for unknown FCB | returned 0 | **FIXED** (Phase K) |
| 20/33 Read Sequential/Random | EOF = error 1 at RC bound | image backend read stale bytes from partially-filled blocks past EOF | **FIXED** — reads bounded by `fileSizeRecords` (extent RC), like real BDOS |
| 22 Make File | creates dir entry | returned 0xFF on every image drive ("not yet supported") | **FIXED** — `FS.CreateFile`; `bdos/file_image_test.go` |
| 23 Rename | fail if target exists | didn't check (both backends) | **FIXED** (Phase K) |
| 27 Get Allocation Vector | HL → ALV bitmap | returned HL=0 — STAT free-space read garbage | **FIXED** (Phase K) — `FS.AllocationVector` staged at `bios.AddrALV` (0xE1D0); hostfs synthesizes from used records. fn 46 (CP/M 3) now derives free space from the same vector. `stat` case green, pins 93k on OS1SYSD |
| 6 (E=0xFF) Direct Console I/O | non-blocking poll-read: returns 0 immediately when no key | pipe mode blocked in `os.Stdin.Read` while the pipe was empty-but-open — programs polling for input (Ladder's input loop) parked inside the BDOS trap | **FIXED** — pipe stdin flows through a reader goroutine; polls select non-blockingly. Found live with `-debug-socket` (PC stuck at 0xD208, BC=0006 DE=00FF) |
| any fn — return flags | DRI BDOS exits through arithmetic leaving deterministic flags; software tests them: DIAG.COM's string printer continues its loop on `JP Z` after fn 2 | amber's OUT-trap return passed the CALLER's stale flags through — DIAG printed one char of its screen pattern and stopped (blank screen) | **FIXED** — Dispatch returns flags as if `OR A` (Z from A=0, S from bit 7, parity, carry clear). Found live-disassembling DIAG's printer at 0x3AB6 via the debug socket |
| out-of-range fn number | DRI 2.2 BDOS bounds-checks C and returns **A=0, L=0, HL=0** | amber returned the CP/M 3-style 0xFF/0xFFFF sentinel in 2.2 mode | **FIXED** — personality-specific sentinel (2.2 → zeros, 3.0 keeps 0xFF per spec). Found live: LADCONF probes fn 247 (DE=0x5A5A) by planting `LD BC,05F7` directly in front of the BDOS entry it reads from (0x0006); on 0xFF it executed its terminal-name table as code (RET landed at 0x5A5A — data). With the genuine zero it paints its real config UI |
| keyboard input (pipe) | Enter = single CR | raw fn 1 / CONIN readers saw the '\n' of piped CRLF as a stray keystroke after the CCP consumed the '\r' | **FIXED** — CRLF collapses to CR in the pipe-reader goroutine, the single source all consumers share |
| arrow keys (interactive) | Osborne arrows deliver TeleVideo cursor codes via CONIN: up=^K down=^J right=^L left=^H (verified with the os1dias KB.COM test) | host terminals send ESC [ A/B/C/D — programs saw three wrong keystrokes | **FIXED** — the input router collapses arrow CSI sequences to the Osborne codes; other CSI passes through. Pipe mode untranslated (scripted input can send the control codes directly) |
| 1/2/10 console controls | ^S/^Q pause output, ^P printer echo, ^C at column 0 of a fn 10 line warm-boots, rubout echoes the deleted char | none of these implemented; rubout behaves as backspace (`\b \b`) | WONTFIX — interactive-only; no corpus title exercises these; rubout-as-backspace is an intentional modern-terminal deviation |
| 33 Read Random sparse | unallocated block inside file = error 1 | returns zeroed record | WONTFIX — documented; benign; no floppy-resident file exceeds 4 MB |
| 16/20/21/33/34 — FCB as handle | real 2.2 keeps **no out-of-FCB state**: a program may open at one address, copy the FCB elsewhere, and continue I/O from the copy (the FCB *is* the handle) | amber keyed open state by FCB **address** — dBase II copies the default FCB at 0x005C into its file table; fn 34 from the copy returned 0xFF and dBase aborted to CCP right after CREATE | **FIXED** (Phase L) — `resolveOpenFile` re-derives open state from FCB contents on map miss/mismatch (implicit open, matching the stateless real BDOS); `TestCopiedFCBIsValidHandle`; found via BDOS trace of the red `dbase-create` case |
| — | — | `absRecord` ignores S2: files > 4 MB of seq. I/O misaddress — unreachable on floppies | WONTFIX (documented) |
| 15 Open File | fn 15 resets EX=0 / CR=0 (start of file) regardless of which directory entry was found | `fnOpenFile` copied `fcb.EX = e.EX` — on EXM=1 disks (Osborne SSSD) the sole directory entry carries EX=1; WS then sought CR=90 relative to EX=1 (absRec=218) past the RC=80 bound (fileSizeRec=208) → Error E39 | **FIXED** (Phase L) — `fcb.EX = 0` on open; all 18 validation cases green including new `wordstar-ws` |

## 3. Disk / filesystem layer

| Area | Deviation | Status |
|------|-----------|--------|
| Write skew | `writeBlockRecord` recomputed addressing without the skew table; on Osborne 1 SSSD every write landed on the wrong physical sector | **FIXED** — writes use `physAddress` like reads; `disk/fsrw_test.go` round-trips with skew |
| Sparse slot | unallocated slot inside an extent read as "block 0" → record written over the directory | **FIXED** + guard: no file write below the AL0/AL1 directory reservation |
| Directory metadata | `WriteRecord` never updated RC/EX or persisted entries; file sizes silently lost | **FIXED** — `updateExtentCounts` + flush per write; extent grow claims real slots via `allocDirSlot` |
| `WriteDirectoryEntry` | wrote `rec[off:off+128]` — data shifted and slice panic for 3 of every 4 directory slots (any entry not at a record boundary) | **FIXED** — `WriteRawSector(lsn, rec)` |
| Extent order | `FindEntries` returned directory order, but read/write index entries by extent | **FIXED** — sorted by `ExtentNumber` |
| `ListFiles` pattern | image drives ignored the wildcard → DIR patterns cosmetic and **`ERA *.SUB` deleted the whole drive** (DeleteFiles deletes whatever ListFiles returns) | **FIXED** — `matchWild` filter on image branch |
| IMD write-back | sector writes mutated memory only; lost on exit | **FIXED** — full-file serialiser (header preserved, uniform sectors re-compressed); `disk/imd_write_test.go` |
| TD0 writes | accepted in memory, silently dropped on exit | **FIXED** — now fail loudly ("convert to .img"); TD0 stays read-only by design |
| Runtime mounts | Drive Manager hardcoded read-only | **FIXED** — mounts read-write like config drives |
| fn 35 size vs spec | non-last extent RC semantics | PASS after `updateExtentCounts` (writes maintain the real invariant) |

## 4. BIOS entries

Jump table at 0xE100 (real 1.4 base) holds genuine `JP <stub>` entries
targeting the OUT/IN trap stubs at 0xE181+. This matters: the official
Osborne diagnostics (os1dias.imd KB.COM) read the BIOS base from
(0x0001) and the entry operands as POINTERS — with the old `OUT;RET`
opcodes in the table they read garbage addresses, beeped, and exited
(found live via -debug-socket watch on the table region). Same bug
class as the Phase G 0x0005 fix, one level up. The 26 Osborne extension
entries (17-42) point at a shared RET so callers return gracefully
instead of NOP-sliding through zeros; their real semantics remain a
documented gap. `kb-diag` pins the diagnostic's launch + banner; full
keyboard round-trip works interactively (it polls BIOS CONST, which the
piped-console policy intentionally reports quiet in scripted runs).
Note both CP/M personalities install the same trap table; the CPM22
BIOS personality exists but isn't selected at runtime.

## 5. Osborne 1a hardware (Phase I.1 research DONE — see docs/osborne1-hardware.md)

The full cited hardware map lives in `docs/osborne1-hardware.md` (Tech
Manual pages + os1-144.rom offsets + the disk-resident 1.4 BIOS
extracted from OS1SYSD.TD0). Headlines: bank select = value-agnostic
OUT to ports 0-3 (0=all-RAM, 1=ROM+IO, 2/3=dim plane in/out at 0xF000);
keyboard matrix memory-mapped at 0x2201-0x2280 (one-hot row in the
address, active-low columns); FDC at 0x2100, PIAs at 0x2900/0x2C00,
ACIA at 0x2A00; IM 2 interrupts at 60 Hz; console is a TeleVideo
912/920 subset (amber's translator is missing ESC S/Q/W/E/R/T/L/M).

Implemented (Phase I.2, `hw/osborne.go`): bank flip-flops on ports 0-3
(trap ports relocated to 0x80-0x95), monitor-ROM reads, keyboard matrix
at 0x2201-0x2280 fed from host input (cycle-based key release;
activates on first matrix read so BDOS programs are unaffected), and
the 1-bit dim plane isolated from char RAM. HLE addresses now match
real 1.4 (BDOS entry 0xD306, BIOS 0xE100, autocmd 0xCB07). Open: 60 Hz
IRQ tick (Phase J), TeleVideo ESC S/Q/W/E/R/T/L/M translation, dim
rendering. CATCHUM turned out to fail on raw BIOS sector I/O, not
keyboard — green from a disk image (`validation/cases/catchum.toml`,
live gameplay). The matrix awaits a true Osborne-native binary.

## 6. Software failure matrix

| Title | Symptom (before) | Root cause | Status |
|-------|------------------|------------|--------|
| DDT | exited / no dump | (0x0006) garbage; piped-status abort; fn 10 CRLF | GREEN (`ddt`) |
| PIP → image | "disk errors", interactive mode | fn 22 refusal; FCB2 init wiping tail | GREEN (`pip-image-copy`) |
| MBASIC SAVE/LOAD | disk error / hang | fn 22; piped-status eating SYSTEM | GREEN (`mbasic-save`) |
| SUBMIT on image A: | silent no-op | SaveFile refusal; DMA leak from previous program | GREEN (`submit-image`) |
| STAT free space | wrong/garbage numbers | fn 27 stub | GREEN (`stat`) |
| CatChum/Ladder native | hang, no input | no keyboard matrix | RED (`catchum-native`, Phase I) |
| LADCONF / CATCONF | executed data as code, then (after sentinel fix) menu paints but input beeps | fn 247 is the service interface of Yahoo Software's resident loader (master-disk TSR) — DE values are pointers into the program; the extracted .COMs are orphans without it. amber now reproduces exactly what a real naked CP/M 2.2 box does with these files | UNDERSTOOD — software limitation, not amber's. Full fix would require the master disk's loader or reverse-engineering the fn 247 protocol |
| WordStar work files | Error E39 "Cannot Create Work File" | fn 15 Open copied directory EX (=1 on EXM=1 disk) into FCB; WS page-seeks relative to EX=1 overshot fileSizeRec | GREEN (`wordstar-ws` — fn 22 MakeFile creates work file; ^KX saves to writable image; DIR confirms TEST.TXT) |
| dBase II CREATE | aborted to CCP after structure entry; .DBF left with a zero-record dir entry | fn 34 via a copied FCB → 0xFF (address-keyed openFiles map; see §2 "FCB as handle") | GREEN (`dbase-create` — CREATE → APPEND → LIST round-trip on a writable image) |
| DDT breakpoints | unverified | G with breakpoint patches RST 7 over the target; needs correct flags/registers at the break | GREEN (`ddt-breakpoint` — A100 assemble, G100,103, X shows A=06) |
