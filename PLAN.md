# Plan: CP/M 3.0 Emulator in Go (Osborne Executive target) ✓ COMPLETE

## Status

All six original phases complete. Real Osborne Executive disk images mount and
run correctly. UX layer (splash screen, status bar, operator console) shipped.

**Working today:**
- Boot to CCP prompt with mounted disks
- `DIR`, `TYPE`, `ERA`, `REN`, `SAVE`, `USER`, `BYE` built-ins
- Drive switching (`A:`, `B:`, etc.) and drive-prefixed commands (`C:DUMP`)
- Real Osborne Executive CP/M 3 software runs: `DIR.COM`, `HELP.COM`,
  `DATE.COM`, `TYPE.COM` confirmed working from period IMD images
- Operator console (Ctrl+\\) for hot-swapping disks at runtime
- Hard drive geometry auto-detect from file size
- Host filesystem drives for development convenience
- 60+ BDOS functions including CP/M 3 extensions (fn 49 SCB, fn 50 date/time,
  fn 60 multi-sector, fn 100/101/104/105)
- Full Z80 CPU including undocumented instructions

**Known limitations:**
- `--boot` is a stub — does not actually run the real CPMLDR/CPM3.SYS
- DATE.COM shows wrong year on dates past 1999 (Y2K bug in the 1983 program)
- Disk image writes only supported for raw `.img` files (not IMD/TD0)
- No timestamp writes back to disk

This document remains as historical reference. Future work tracked separately.

## Context

Re-implementing CP/M 3.0 (CP/M Plus) as a Go application, targeting late-generation Z80 machines — primarily the Osborne Executive (1983). Goal: run real CP/M 3.0 software from period disk images (TD0/IMD format). cpmulator only supports CP/M 2.2 and host-FS drive mapping; this project targets CP/M 3 with real disk image support.

---

## Target Machine: Osborne Executive

| Spec | Value |
|------|-------|
| CPU | Zilog Z80A @ 4 MHz |
| RAM | 64–128 KB (bank-switched, up to 384 KB) |
| Disk | 5.25" SSDD, 40 tracks, 1 head, 5 sectors/track, 1024 bytes/sector = 160 KB |
| OS | CP/M Plus (CP/M 3.0) |
| Display | 80×24 monochrome |
| Disk image formats | TD0 (TeleDisk), IMD (ImageDisk) |

Secondary targets: Amstrad PCW, TRS-80 Model 4, Commodore 128 — all run CP/M 3.0 on Z80.

---

## CP/M 3.0 vs 2.2 — Key Differences

- **Banked memory**: BDOS/CCP bank-switched out, giving TPA nearly full 64KB
- **Boot chain**: ROM → `CPMLDR.COM` → `CPM3.SYS` → CCP (4-stage vs 1-stage)
- **Larger BDOS**: ~6KB resident (vs 2.2's ~3KB), rest banked
- **Timestamps**: File create/access/modify times in directory entries
- **New BDOS functions**: ~40 additional syscalls (fn 35–161), including BDOS #110
- **OS-level disk buffering & deblocking**: BDOS handles sector buffering internally

---

## Memory Layout (CP/M 3.0 banked)

```
Bank 0 (common) — always visible:
  0x0000–0x00FF  System page (jump vectors, FCB scratch)
  0x0005         CALL → BDOS trap
  0x0100–0xFDFF  TPA (nearly full 64KB due to banking)

Bank 1 (OS bank) — switched in for syscalls:
  BDOS           ~6KB resident portion
  CCP            Console Command Processor
  BIOS           Hardware abstraction stubs
```

In practice for emulation: implement bank switching as swappable memory regions; CP/M 3 programs expect TPA to extend much further than 2.2.

---

## Package Structure

```
cpm/
├── main.go
├── config/
│   ├── config.go        # Load/parse cpm.toml; Config struct
│   └── machines.go      # Built-in machine profiles (Osborne Executive, Kaypro 10, etc.)
├── cpu/
│   ├── z80.go           # CPU struct, all Z80 registers, Run loop
│   ├── opcodes.go       # 0x00–0xFF dispatch
│   ├── opcodes_cb.go    # 0xCB: bit/rotate/shift
│   ├── opcodes_ed.go    # 0xED: block ops, I/O, misc
│   ├── opcodes_dd.go    # 0xDD: IX register
│   ├── opcodes_fd.go    # 0xFD: IY register
│   └── flags.go         # S,Z,H,P/V,N,C flag helpers
├── memory/
│   ├── memory.go        # 64KB logical address space + bank switching
│   └── banks.go         # Bank 0/1 switching logic
├── disk/
│   ├── image.go         # DiskImage interface + geometry struct
│   ├── imd.go           # ImageDisk (.IMD) parser
│   ├── td0.go           # TeleDisk (.TD0) parser
│   ├── img.go           # Raw sector (.IMG/.HD) support — floppy and hard disk
│   └── fs.go            # CP/M 3 filesystem: extents, allocation, block sizing
├── bios/
│   └── bios.go          # BIOS stubs; console, disk primitives
├── bdos/
│   ├── bdos.go          # Dispatcher: C register → handler
│   ├── console.go       # Fn 0–11: console I/O
│   ├── file.go          # Fn 13–35: file ops
│   ├── disk.go          # Fn 13–14,24–31: disk management
│   ├── cpm3.go          # Fn 35–161: CP/M 3 extended functions
│   ├── timestamps.go    # CP/M 3 date/time stamping
│   └── fcb.go           # FCB struct + CP/M 3 extended FCB
├── ccp/
│   ├── ccp.go           # Shell loop, command parsing
│   └── commands.go      # DIR, ERA, REN, TYPE, SAVE, USER + CP/M 3 additions
└── drives/              # Fallback host-FS drives for development
    └── a/
```

---

## Implementation Order

### Phase 1 — Z80 CPU Core ✓ DONE
1. `memory/memory.go` — 64KB byte array, Read8/Write8/Read16/Write16 ✓
2. `memory/banks.go` — bank register, swap OS bank in/out on BDOS trap ✓
3. `cpu/z80.go` — full register set: AF, BC, DE, HL, IX, IY, SP, PC, AF', BC', DE', HL', I, R, WZ ✓
4. `cpu/flags.go` — flag bit helpers ✓
5. `cpu/opcodes.go` — base opcodes + prefixes ✓
6. `cpu/opcodes_cb.go`, `opcodes_ed.go`, `opcodes_dd.go`, `opcodes_fd.go` ✓
7. `config/config.go`, `config/machines.go` — TOML config + machine profiles ✓

All 7 CPU unit tests pass. Next: Zexall validation, then Phase 2 (disk image parsing).

### Phase 2 — Disk Image Parsing ✓ DONE
1. `disk/image.go` — `DiskImage` interface + `Open()` dispatcher ✓
2. `disk/imd.go` — full ImageDisk (.IMD) parser incl. compressed sectors ✓
3. `disk/td0.go` — TeleDisk (.TD0) parser incl. LZSS decompression + RLE sector encoding ✓
4. `disk/img.go` — raw flat sector images with geometry validation ✓
5. `disk/hostfs.go` — host filesystem virtual drive ✓
6. `disk/fs.go` — CP/M 3 filesystem: DPB derivation, directory entries, timestamps, block allocation ✓

7 disk tests pass. Next: Phase 3 (BDOS trap + console I/O).

### Phase 3 — BDOS Trap + Core I/O ✓ DONE
1. `bios/bios.go` — OUT hooks at 0x0000/0x0005; port 0=BDOS, port 1=warm boot ✓
2. `bdos/bdos.go` — dispatcher; fn 0–12,13–14,24–29,31–32 ✓
3. `bdos/console.go` — fn 1–12 console I/O; raw terminal mode via golang.org/x/term ✓
4. `bdos/fcb.go` — FCB read/write, filename parsing, wildcard matching ✓
5. `bdos/disk.go` — drive select/login vector/DMA/user stubs ✓
6. `bdos/file.go` — file op stubs (return 0xFF; Phase 4 implementation) ✓
7. `disk/drive.go` — Drive wrapper with DPB ✓
8. `main.go` — wired up; -run flag loads .COM directly into TPA ✓

Milestone verified: `testdata/hello.com` prints "Hello from amber!" via BDOS fn 9. Next: Phase 4 (file system + BDOS file ops).

### Phase 4 — File System + BDOS File Ops ✓ DONE
1. `bdos/file.go` — fn 15–23, 30, 33–36: open/close/search/delete/read/write/rename/attribs/random ✓
2. `disk/fsrw.go` — WriteDirectoryEntry, ReadRecord/WriteRecord, block allocation, hostfs helpers ✓
3. Dual backend: hostfs (os.File) and disk image (block-mapped) ✓
4. Bug fixed: BDOS dispatcher was zeroing HL on every call, corrupting caller registers ✓

Milestone verified: `testdata/readfile.com` opens TEST.TXT from hostfs drive A via BDOS fn 15+20,
reads 128-byte record to DMA, prints full file content "Hello from a disk file!". Next: Phase 5 (CCP shell).

### Phase 5 — CCP Shell ✓ DONE
1. `ccp/ccp.go` — prompt, line input, command dispatch, .COM load+execute, warm boot ✓
2. `ccp/commands.go` — DIR, ERA, TYPE, REN, SAVE, USER ✓
3. `bdos/api.go` — Go-level API for CCP: LoadCOM, ListFiles, DeleteFiles, RenameFile, SaveFile ✓
4. FCB setup at 0x005C/0x006C, command tail at 0x0080 ✓
5. EOF detection on stdin — CCP exits cleanly when stdin closes ✓
6. Dotfile filtering in hostfs DIR listing ✓

Milestone verified: boots to `A>`, DIR lists files, TYPE displays content, wildcard filtering works. Next: Phase 6 (bank switching + CP/M 3 boot chain).

### Phase 6 — BIOS Entry Table + CP/M 3 Extended BDOS ✓ DONE
1. `bios/bios.go` — full BIOS jump table at 0xE000 (17 entries, OUT-trap per entry) ✓
2. `bios/diskio.go` — DiskIO state machine: SELDSK/SETTRK/SETSEC/SETDMA/READ/WRITE/SECTRAN ✓
3. `bdos/cpm3.go` — fn 60 (multi-sector), fn 100 (get/set time), fn 104/105 (dir label, parse filename) ✓
4. `bdos/console_api.go` — ConsoleStatus/ConsoleIn/ConsoleOut for BIOS CONST/CONIN/CONOUT ✓
5. `main.go` — --boot flag boots from disk image track 0; Handlers struct wires BIOS+BDOS+CCP ✓
6. BIOS now handles: CONST, CONIN, CONOUT, HOME, SELDSK, SETTRK, SETSEC, SETDMA, READ, WRITE,
   SECTRAN, SELMEM, SETBNK, MOVE ✓

All tests passing. CCP smoke test passes.

## Real Disk Image Testing (Osborne Executive)

Three Osborne Executive IMD images (Disk01-03) successfully mounted and read.
Key fixes discovered through real-world testing:
- `disk/drive.go`: auto-detect system tracks (Osborne uses 3); `system_tracks` config key added
- `bdos/api.go`: binary .COM files must NOT be trimmed at 0x1A (CP/M text EOF marker)
- `ccp/ccp.go`: FCB name/ext bytes must be space-filled (0x20), not zero-filled
- `bdos/cpm3.go`: fn49 mode=0x00 is SET (returns old value 0); mode=0xFF is GET
- `bdos/cpm3.go`: fn50 B=0xFF fills 5-byte date/time buffer at DE
- `bios/bios.go`: system clock written to 0x0058 in Z80 system page at program launch

DATE.COM from Disk02 runs and shows correct month/day/time. Year display shows "<6" instead of "26" — confirmed Y2K bug in the 1983 program. Next: test DUMP, SID, ED, PIP.

## UX Improvements (operator console, status bar, splash) ✓ DONE

- `ui/screen.go` — Screen with ANSI scroll region; CP/M output stays in rows 1..H-1;
  status bar at row H stays fixed. Auto-resize via SIGWINCH.
- `ui/statusbar.go` — Drive slot listing with color (mounted=yellow, RO=green, empty=dim);
  right-aligned `[Ctrl+\] Operator` hint.
- `ui/splash.go` — Centered power-on boot screen showing machine name and drive listing;
  auto-dismisses in 2s or on keypress.
- `ui/operator.go` — Full-screen modal: 16 drive slots, arrow-key navigation,
  M=mount (file picker for disks/ directory), U=unmount, R=reset, Q=resume.
- `disk/geometry.go` — `GuessGeometry` infers HD geometry from file size for known sizes
  (5/10/15/20/30 MB), falls back to manual if no match.
- `bdos/input.go` — `InputRouter` goroutine reads stdin in raw mode; intercepts Ctrl+\\
  (0x1C) and signals operator channel; CP/M reads through the byte channel.
- `bdos/bdos.go` — `Unmount`, `RemountDrive`, `DriveInfo` for runtime drive management.
- `bios/diskio.go` — Mirror `Unmount`/`RemountDrive`.
- `ccp/ccp.go` — Refreshes status bar on each prompt; checks for operator console
  trigger every 10,000 Z80 steps during program execution.

Non-TTY mode (piped input) bypasses all UI for backwards compatibility. All tests pass.

## --boot flag status

`--boot` is a stub and does not work. The Osborne Executive boot sector:
- Jumps to 0x4007 (requires full 15KB of system tracks loaded, not just 128 bytes)
- Is designed to run at 0x0000 (ROM loads it there), not 0x0100 (TPA)
- Uses Osborne-specific hardware I/O ports not yet emulated
- Expects CPMLDR.COM to load CPM3.SYS into banked upper memory

Making --boot functional would require machine-specific hardware emulation, full system track loading at the correct address, and getting the real Z80 BDOS/CCP working with our BIOS stubs. Deferred indefinitely.

---

## FCB (CP/M 3 extended — 36 bytes + optional date stamp)

```go
type FCB struct {
    Drive  byte     // 0: 0=default, 1-16=A-P
    Name   [8]byte  // 1-8
    Ext    [3]byte  // 9-11; high bits = attributes (RO, SYS, Archive)
    Ex     byte     // 12: extent low
    S1     byte     // 13: reserved
    S2     byte     // 14: extent high
    RC     byte     // 15: record count
    AL     [16]byte // 16-31: block allocation
    CR     byte     // 32: current record
    R      [3]byte  // 33-35: random record number
    // CP/M 3 date stamps appended in directory (not in FCB itself)
}
```

---

## Hard Disk Support

CP/M 3 supports hard disks natively — geometry is abstracted by the BIOS, so the OS treats hard disks identically to floppies with different parameters. No extra architecture required beyond correct geometry handling.

**Block size scales with disk capacity** (selected automatically in `disk/fs.go`):

| Disk size | Block size | Block pointer |
|-----------|-----------|---------------|
| < 256 KB  | 1 KB      | 8-bit         |
| < 512 KB  | 2 KB      | 8-bit         |
| < 2 MB    | 2 KB      | 16-bit        |
| < 8 MB    | 4 KB      | 16-bit        |
| up to ~512 MB | 16 KB | 16-bit       |

**Convention**: drives A:–B: floppy, C:–P: hard disk partitions (each up to ~8MB with 4KB blocks).

**Machines with CP/M 3 + hard disk**: Kaypro 10 (10 MB, Z80), Osborne Executive (optional external HD), TRS-80 Model 4 with Profile HD.

Hard disk images use the same raw `.IMG` format as floppies — just larger, with geometry specified in config.

---

## Configuration File (`cpm.toml`)

All settings read from `cpm.toml` in the working directory (override with `-config` flag). No hardcoded values in runtime code — machine profiles in `config/machines.go` serve as defaults that `cpm.toml` overrides.

```toml
# cpm.toml — example for Osborne Executive

machine = "osborne-executive"   # loads built-in profile as defaults

[cpu]
speed_mhz = 4.0

[display]
columns = 80
rows    = 24
terminal = "adm3a"   # adm3a | vt100 | ansi

[drives]
  [drives.a]
  type  = "imd"                       # imd | td0 | img | hostfs
  path  = "./disks/osborne-exec-sys.imd"
  readonly = true

  [drives.b]
  type  = "imd"
  path  = "./disks/wordstar.imd"

  [drives.c]
  type  = "img"                       # hard disk image
  path  = "./disks/harddisk.img"
  geometry = { tracks = 306, heads = 4, sectors = 17, sector_size = 512 }

  [drives.d]
  type  = "hostfs"                    # host filesystem fallback
  path  = "./drives/d"
```

**Built-in machine profiles** (`config/machines.go`): Osborne Executive, Kaypro 10, TRS-80 Model 4, Amstrad PCW. Profile sets CPU speed, display geometry, default terminal type, and disk geometry defaults. `cpm.toml` overrides any profile value.

---

## Disk Format Reference (Osborne Executive)

```
Geometry: 40 tracks, 1 head, 5 sectors/track, 1024 bytes/sector
Capacity: 40 × 1 × 5 × 1024 = 204,800 bytes (200 KB raw)
CP/M block size: 2048 bytes (2KB blocks)
Directory: 64 entries × 32 bytes = 2KB
CP/M 3 directory entries include date/time stamps (every 4th entry is a timestamp record)
```

---

## BDOS Functions — Priority

| Priority | Functions |
|----------|-----------|
| Critical | 0,1,2,6,9,10,13,14,15,16,17,18,19,20,21,22,24,25,26 |
| CP/M 3 core | 35,40,60,98,100,101,102,104,105,110 |
| High | 23,27,28,29,30,31,32,33,34 |

---

## Disk Image Sources

- Internet Archive: Osborne Executive CP/M system disks (IMD format)
- RetroArchive.org: TD0/IMD Osborne collections
- Software: WordStar, SuperCalc, MBasic, CBasic, dBase II, Personal Pearl

Tools for working with images locally: `cpmtools`, `libdsk`/`dsktrans` (TD0→IMD→raw)

---

## Verification Plan

1. **Zexall** — Z80 opcode correctness; target passing all tests before touching BDOS
2. **Mount disk image** — parse Osborne Executive `.IMD`, list directory entries with cpmtools for comparison
3. **Hello World** — hand-assembled `.COM`, BDOS fn 9 print
4. **PIP.COM** — file copy; exercises sequential read/write
5. **CCP DIR** — list files with CP/M 3 timestamps
6. **MBASIC.COM** — interactive; good mid-complexity test
7. **WordStar** — complex app; random access, large files, full terminal I/O
8. **Boot from system disk** — end-to-end: load `CPM3.SYS`, reach `A>` prompt

---

## Rough Estimates

| Component | LOC est. |
|-----------|---------|
| Z80 CPU (full) | 3500–5000 |
| Memory + banking | 300 |
| Config (TOML + machine profiles) | 300–500 |
| Disk image parsers (IMD, TD0, IMG/HD) | 1500–2000 |
| CP/M 3 filesystem (floppy + hard disk) | 1000–1500 |
| BDOS (core + CP/M 3 extensions) | 2500–3500 |
| BIOS stubs | 300 |
| CCP shell | 700–1000 |
| **Total** | **~10K–14K** |
