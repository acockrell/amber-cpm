# CP/M 2.2 BDOS function table

Canonical source: `reference/cpm-2.2/cpm_22_operating_system_manual.pdf`
§5.2. Register conventions and dispatch flow are in
[bdos-architecture.md](bdos-architecture.md).

## Coverage

CP/M 2.2 defines fns 0–37 + fn 40. Fns 38, 39, and 41+ are CP/M 3
extensions and are rejected with the sentinel in 2.2 mode.

Status legend: ✅ implemented · 🟡 stub · ❌ missing.

## Console group (fns 0–12)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 0  | System Reset             | — | — (jumps to warm boot) | ✅ | `fnSysReset` |
| 1  | Console Input            | — | `A` = char | ✅ | `fnConsoleInput` |
| 2  | Console Output           | `E` = char | — | ✅ | `fnConsoleOutput` |
| 3  | Reader Input             | — | `A` = char | ✅ | `fnAuxInput` |
| 4  | Punch Output             | `E` = char | — | ✅ | `fnAuxOutput` |
| 5  | List Output              | `E` = char | — | ✅ | `fnPrinterOutput` |
| 6  | Direct Console I/O       | `E` = char or `0xFF` for input | `A` = char or 0 | ✅ | `fnDirectConsoleIO` |
| 7  | Get I/O Byte             | — | `A` = IOBYTE at `0x0003` | ✅ | `fnGetIOByte` |
| 8  | Set I/O Byte             | `E` = new IOBYTE | — | ✅ | `fnSetIOByte` |
| 9  | Print String             | `DE` = string ptr (`$`-terminated) | — | ✅ | `fnPrintString` |
| 10 | Read Console Buffer      | `DE` = buffer (`[max, len, …]`) | — | ✅ | `fnReadConsoleBuffer` |
| 11 | Get Console Status       | — | `A` = `0xFF` if char ready else 0 | ✅ | `fnGetConsoleStatus` |
| 12 | Return Version Number    | — | `HL` = `0x0022` | ✅ | `fnReturnVersion` |

## Disk management (fns 13, 14, 24–32, 37)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 13 | Reset Disk System        | — | `A` = 0 | ✅ | `fnResetDisk` |
| 14 | Select Disk              | `E` = drive (0=A…15=P) | `A` = 0 or `0xFF` | ✅ | `fnSelectDisk` |
| 24 | Return Login Vector      | — | `HL` = bitmap of mounted drives | ✅ | `fnReturnLoginVector` |
| 25 | Return Current Disk      | — | `A` = drive code | ✅ | `fnReturnCurrentDisk` |
| 26 | Set DMA Address          | `DE` = new DMA addr | — | ✅ | `fnSetDMAAddress` |
| 27 | Get Addr(Alloc)          | — | `HL` = allocation vector addr | ✅ | `fnGetAllocationInfo` |
| 28 | Write Protect Disk       | — | — (drive marked R/O until reset) | ✅ | `fnWriteProtectDisk` |
| 29 | Get R/O Vector           | — | `HL` = bitmap of R/O drives | ✅ | `fnGetROVector` |
| 31 | Get Addr(Disk Parms)     | — | `HL` = DPB addr | ✅ | `fnGetDiskParams` |
| 32 | Set/Get User Code        | `E` = user (0–15) or `0xFF` to get | `A` = current user | ✅ | `fnSetGetUserCode` |
| 37 | Reset Drive              | `DE` = drive bitmap (bit n → reset drive n) | `A` = 0 | ✅ | `fnResetDrive` |

## File operations (fns 15–23, 30, 33–36, 40)

| Fn | Name | Entry | Return | Status | Handler |
|----|------|-------|--------|--------|---------|
| 15 | Open File                | `DE` = FCB | `A` = dir code (0–3) or `0xFF` | ✅ | `fnOpenFile` |
| 16 | Close File               | `DE` = FCB | `A` = dir code or `0xFF` | ✅ | `fnCloseFile` |
| 17 | Search for First         | `DE` = FCB | `A` = dir code or `0xFF` | ✅ | `fnSearchFirst` |
| 18 | Search for Next          | — (carry FCB from fn 17) | `A` = dir code or `0xFF` | ✅ | `fnSearchNext` |
| 19 | Delete File              | `DE` = FCB | `A` = dir code or `0xFF` | ✅ | `fnDeleteFile` |
| 20 | Read Sequential          | `DE` = FCB | `A` = 0 success, 1 EOF, `0xFF` error | ✅ | `fnReadSequential` |
| 21 | Write Sequential         | `DE` = FCB | `A` = 0 or `0xFF` | ✅ | `fnWriteSequential` |
| 22 | Make File                | `DE` = FCB | `A` = dir code or `0xFF` | ✅ | `fnMakeFile` |
| 23 | Rename File              | `DE` = FCB (old in 1st half, new in 2nd) | `A` = dir code or `0xFF` | ✅ | `fnRenameFile` |
| 30 | Set File Attributes      | `DE` = FCB | `A` = 0 or `0xFF` | ✅ | `fnSetFileAttribs` |
| 33 | Read Random              | `DE` = FCB (r0–r2 = record) | `A` = 0 or error code | ✅ | `fnReadRandom` |
| 34 | Write Random             | `DE` = FCB | `A` = 0 or error code | ✅ | `fnWriteRandom` |
| 35 | Compute File Size        | `DE` = FCB | r0–r2 in FCB = file size in records | ✅ | `fnComputeFileSize` |
| 36 | Set Random Record        | `DE` = FCB | r0–r2 = current sequential record | ✅ | `fnSetRandomRecord` |
| 40 | Write Random with Zero Fill | `DE` = FCB | `A` = 0 or error code | ✅ | `fnWriteRandomZeroFill` (delegates to fn 34) |

## Reserved / not in CP/M 2.2

Fns 38, 39 — explicit gap in the 2.2 numbering. The 2.2 dispatch
rejects them with the sentinel.

Fns 41+ — CP/M 3 extensions. See [CP/M 3 table](bdos-cpm3.md).

## Error codes (Read/Write Sequential, fn 20/21)

Per §5.2:

| `A` | Meaning |
|-----|---------|
| 0   | Success |
| 1   | End of file (Read) / disk full (Write) |
| 0xFF | Physical error / not open |

CP/M 3 adds richer extended error codes via the BDOS Error Mode (fn
45); 2.2 software ignores those.
