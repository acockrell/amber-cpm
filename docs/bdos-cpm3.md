# CP/M 3 BDOS function table

Canonical source: `reference/cpm-3/cpm3_programmers_guide.pdf` §3 and
Appendix E. Register conventions and dispatch flow are in
[bdos-architecture.md](bdos-architecture.md).

CP/M 3 inherits every CP/M 2.2 function (with fn 7 and 8 retasked —
see below) and adds the extended file system, RSX support, date
stamps, password protection, banked-call gateway, and the System
Control Block (SCB) interface.

## Coverage

Status legend: ✅ implemented · 🟡 stub · ❌ missing.

The CP/M 2.2 core (fns 0–37, 40) is shared with 2.2; see
[bdos-cpm22.md](bdos-cpm22.md) for register/return details. This page
documents only the version-specific entries (fn 7, 8) and the CP/M 3
extensions.

## Fns 7 and 8 — retasked in CP/M 3

CP/M 3 reassigns the 2.2 Get/Set I/O Byte functions to status queries
for the auxiliary devices. The IOBYTE itself still exists (still at
`0x0003`); only the BDOS fns change.

| Fn | 2.2 semantics      | 3.0 semantics              | Status |
|----|--------------------|----------------------------|--------|
| 7  | Get I/O Byte       | Auxiliary Input Status     | ❌ |
| 8  | Set I/O Byte       | Auxiliary Output Status    | ❌ |

Today amber's dispatch uses the 2.2 handlers (`fnGetIOByte`,
`fnSetIOByte`) in both modes. Phase A.2d adds 3.0-specific handlers
that return `0xFF` (ready) for both status queries.

## Drive and file extensions (fns 38, 39, 41–48)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 38 | Access Drive             | `DE` = drive bitmap | `A` = 0 / error | 🟡 | `fnAccessDrive` (no-op; mounted drives are always logged-in) |
| 39 | Free Drive               | `DE` = drive bitmap | `A` = 0 / error | 🟡 | `fnFreeDrive` (no-op; no removable-media tracking) |
| 41 | Test and Write Record    | `DE` = FCB | `A` = 0 or error | 🟡 | `fnTestAndWriteRecord` (delegates to fn 34; single-user) |
| 42 | Lock Record              | `DE` = FCB | `A` = 0 or error | 🟡 | `fnLockRecord` (no-op; single-user) |
| 43 | Unlock Record            | `DE` = FCB | `A` = 0 or error | 🟡 | `fnUnlockRecord` (no-op; single-user) |
| 44 | Set Multi-Sector Count   | `E` = 0 to query, else 1–16 | `A` = current count | ✅ | `fnSetMultiSectorCount` |
| 45 | Set BDOS Error Mode      | `E` = mode (`0xFE` = return-and-display, `0xFF` = return-only, else display-and-terminate) | `A` = old mode | 🟡 | `fnSetBDOSErrorMode` (stores mode; error path always behaves as `0xFF`) |
| 46 | Get Disk Free Space      | `E` = drive | `r0–r2` of DMA = free records | 🟡 | `fnGetDiskFreeSpace` (reports total capacity — no per-block accounting) |
| 47 | Chain To Program         | `DE` = command tail | (no return — control transfers) | ✅ | `fnChainToProgram` |
| 48 | Flush Buffers            | `DE` = parameter block | `A` = 0 or error | 🟡 | `fnFlushBuffers` (no-op; writes go through) |

## SCB and banked-call gateway (fns 49, 50, 59, 60)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 49 | Get/Set SCB              | `DE` = `[offset, mode, val_lo, val_hi]` | `A`/`HL` = field value | ✅ | `fnSCB` |
| 50 | Direct BIOS Calls        | `DE` = `[bios_fn, regs…]` | depends on BIOS fn | ❌ | — (banked-call gateway; Phase E) |
| 59 | Load Overlay             | `DE` = FCB pointing at RSX/PRL | `A` = 0 or error | ❌ | — (Phase E) |
| 60 | Call Resident System Extension | `DE` = parameter block | varies | ❌ | — (Phase E) |

Amber's SCB is virtual — fields like date/time and current drive are
computed on demand inside `fnSCB` rather than backed by a memory
region. Programs that bypass fn 49 and dereference the SCB address
(typically reported via fn 49 with `mode = 0xFF, offset = SCBP`) will
see whatever was last left at that virtual address, which is usually
junk. Fix in a future SCB pass.

## File extensions (fns 98–103)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 98 | Free Blocks              | — | `A` = 0 | 🟡 | `fnFreeBlocks` (stub) |
| 99 | Truncate File            | `DE` = FCB (r0–r2 = new size) | `A` = 0 or error | 🟡 | `fnTruncateFile` (stub; FS doesn't yet truncate) |
| 100 | Set Directory Label     | `DE` = FCB | `A` = 0 or error | 🟡 | `fnSetDirectoryLabel` (stub) |
| 101 | Return Directory Label Data | `E` = drive | `A` = label byte | 🟡 | `fnReturnDirectoryLabelData` (stub) |
| 102 | Read File Date Stamps and Password Mode | `DE` = FCB | `A` = 0 or error | 🟡 | `fnReadFileDateStamps` (stub) |
| 103 | Write File XFCB         | `DE` = FCB | `A` = 0 or error | 🟡 | `fnWriteFileXFCB` (stub) |

## Time, password, and program control (fns 104–110)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 104 | Set Date and Time       | `DE` = 5-byte buffer | — | 🟡 | `fnSetDateTime` (no-op; amber doesn't propagate to host clock) |
| 105 | Get Date and Time       | `DE` = 5-byte buffer to fill | — | ✅ | `fnGetDateTime` |
| 106 | Set Default Password    | `DE` = 8-byte password | — | 🟡 | `fnSetDefaultPassword` (stub) |
| 107 | Return Serial Number    | `DE` = 6-byte buffer to fill | — | 🟡 | `fnReturnSerialNumber` (returns 6 zeros) |
| 108 | Get/Set Program Return Code | `DE` = `[mode, code_lo, code_hi]`; mode = `0xFFFF` to GET | `HL` = current code | ✅ | `fnGetSetProgramReturnCode` |
| 109 | Get/Set Console Mode    | `DE` = `[mode, console_mode_word]`; mode = `0xFFFF` to GET | `HL` = current mode | ✅ | `fnGetSetConsoleMode` |
| 110 | Get/Set Output Delimiter | `DE` = `[mode, char]` | `A` = current delimiter (`'$'`) | 🟡 | `fnGetSetOutputDelimiter` (returns default, ignores set) |

## I/O block forms and parser (fns 111, 112, 152)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 111 | Print Block             | `DE` = CCB (`[str_lo, str_hi, len_lo, len_hi]`) | — | ✅ | `fnPrintBlock` |
| 112 | List Block              | `DE` = CCB | — | 🟡 | `fnListBlock` (printer discarded; logs via `-trace`) |
| 152 | Parse Filename          | `DE` = command tail ptr, `HL` = FCB | `HL` = ptr past parsed token, `0xFFFF` = error | ✅ | `fnParseFilename` |

## Date/time encoding

Per §3 fn 105:

| Offset | Field | Encoding |
|--------|-------|----------|
| 0      | Day (lo) | Days since Dec 31, 1977 (LE word) |
| 1      | Day (hi) | |
| 2      | Hour     | Packed BCD |
| 3      | Minute   | Packed BCD |
| 4      | Second   | Packed BCD |

Amber computes the day count from the host's UTC clock truncated to a
day and `time.Date(1977, 12, 31, …)` as the epoch. See
`bdos/cpm3.go:cpmDays`.

## Extended error codes

Set by fn 45 (Set BDOS Error Mode). Mode `0xFF` returns codes in `A`
without displaying or terminating; mode `0xFE` displays then returns;
default mode displays and terminates. Amber currently always behaves
as if mode is `0xFF` (program continues with `A=0xFF` on error) and
does not yet expose the extended error byte at SCB offset `0x0014`.
