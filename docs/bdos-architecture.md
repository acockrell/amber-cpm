# BDOS architecture

How amber dispatches CP/M BDOS calls, how the 2.2 and 3.0 personalities
share code, and the conventions every handler follows.

Sources: `reference/cpm-2.2/cpm_22_operating_system_manual.pdf` §5.2;
`reference/cpm-3/cpm3_programmers_guide.pdf` §2 and Appendix E.

## Entry point

CP/M software calls BDOS by placing a function number in `C` and
optional parameters in `DE`/`E`/`B`, then executing `CALL 5`.

Amber installs an `OUT (PortBDOS), A ; RET` trap at `0x0005` during
BIOS init. The trap fires `bios.Handlers.BDOS`, which calls
`bdos.BDOS.Dispatch()`. After the handler returns, the Z80 `RET`
returns to the caller in 8080/Z80 user code.

The native-disk-boot path (deferred) replaces this trap with a direct
`JP` to the on-disk BDOS, taking amber's HLE BDOS out of the loop.

## Register conventions

These conventions match the DRI manuals and apply to every handler.

**Entry:**

| Reg | Use |
|-----|-----|
| `C` | Function number (0–255) |
| `E` | Single-byte argument (e.g. drive code, character) |
| `DE` | 16-bit pointer (FCB address, DMA buffer, etc.) |
| `B` | Auxiliary byte argument (e.g. mode flag) |
| `HL` | Secondary 16-bit argument for a few CP/M 3 calls |

**Return:**

| Reg | Use |
|-----|-----|
| `A` | 8-bit result |
| `HL` | 16-bit result; for 8-bit returns `H=0, L=A` |
| `B` | Mirror of `H` (PL/M compatibility — `B=H, A=L` always) |

A function number CP/M doesn't recognise returns zero in `A` and `HL`;
amber's sentinel for "not in this personality" is `A=0xFF`, `HL=0xFFFF`.

## Personality model (post-refactor target)

Amber implements two BDOS personalities:

- **CP/M 2.2** — fns 0–37 + 40. Period 2.2 utilities run against this.
- **CP/M 3** — fns 0–37 + 40, 38–48, 49, 50, 59, 60, 98–112, 152.
  Adds date stamps, password protection, RSX support, banked calls.

The selected personality is determined by `MachineProfile.CPMVersion`
in `config/machines.go`. `BDOS.Version` reflects the selection
(`"2.2"` or `"3.0"`).

After the BDOS personality refactor (Phase F), each personality holds
a `[256]Handler` dispatch table where `nil` means "not implemented in
this version." `BDOS.Dispatch` becomes a single table lookup:

```go
type Handler func(*BDOS)

type Personality struct {
    Version byte // 0x22 or 0x31
    Table   [256]Handler
}

func (b *BDOS) Dispatch() {
    fn := int(b.cpu.C)
    if h := b.personality.Table[fn]; h != nil {
        h(b)
        return
    }
    b.notImplemented(fn)
}
```

Most handlers are shared between personalities (fns 0–6, 9–11, 13,
14, 15–36 — all the file/disk/console primitives). Both `Personality`
constructors register the same handler under the same fn number.

Version-specific handlers exist where the spec differs:

- **fn 7, 8** — 2.2 = Get/Set I/O Byte; 3.0 = Auxiliary Input/Output
  Status. Different handlers per personality.
- **fn 12** — Return Version Number returns `0x22` in 2.2 mode,
  `0x31` in 3.0 mode. Same handler, version-aware return.

Handlers themselves live in topic-grouped files (`bdos/console.go`,
`bdos/disk.go`, `bdos/file.go`, `bdos/cpm3.go`). The personality files
(`bdos/personality_cpm22.go`, `bdos/personality_cpm3.go`) only build
the dispatch tables — they don't define handler bodies.

## Error returns

Three CP/M 2.2 error patterns appear across handlers:

1. **8-bit success/error byte in A** — most file ops. `0x00` = success;
   `0xFF` = error. Wrappers `setReturnByte` and `setReturnWord`
   in `bdos/bdos.go` keep `A=L` and `B=H` in sync per the PL/M
   convention.
2. **Directory code (0–3 or 0xFF)** — search/open/make. `0x00–0x03`
   selects which 32-byte slot of the 128-byte DMA buffer holds the
   matched entry; `0xFF` means no match / error.
3. **16-bit result in HL** — fns 11, 12, 24, 27, 31, 35, 49, 152.
   `A` mirrors `L`.

CP/M 3 adds the BDOS Error Mode (fn 45), which lets a program request
extended error info in the SCB instead of just the byte/word return.
Amber doesn't yet emulate the SCB error fields; programs that set
non-default error mode get the byte/word return regardless.

## File Control Block

CP/M's File Control Block (FCB) is a 36-byte structure passed to file
ops via `DE`. Layout, fields, and CP/M 3 extensions (`SFCB` for date
stamps, password, byte count) are documented inline in `bdos/fcb.go`.

Sources: 2.2 OS Manual Table 5-2; 3.0 Programmer's Guide Table 3-6.

## CP/M 3 extras

- **System Control Block (SCB)** — 100-byte structure at `BDOS+0x6A`
  holding date/time, current drive, output delimiter, error mode, etc.
  Programs read/write fields via fn 49. Amber implements a virtual SCB
  (fields are computed on demand) rather than a memory-mapped block.
  Documented in `reference/cpm-3/cpm3_programmers_guide.pdf` Appendix A.
- **Banked calls** — fn 50 (Direct BIOS Calls) and fn 60 (Call RSX)
  switch banks to invoke code in the OS bank. Amber doesn't yet wire
  banked memory (Phase E), so these return the sentinel.
- **Multi-sector I/O** — fn 44 lets a program request up to 16
  sectors per Read/Write Sequential call. Amber stores the count but
  doesn't yet collapse the I/O.
