# Osborne 1 / 1A hardware map (Phase I.1 research)

Every fact below is cited to an in-repo primary source:

- **TM p.N** — `reference/Osborne-1/Osborne1TechnicalManual_1982.pdf`, book
  page N (PDF page ≈ N+12 in the scan)
- **ROM 0xNNNN** — `reference/Osborne-1/os1-144.rom` (boot ROM v1.44),
  offset = address (ROM maps at 0x0000)
- **BIOS 0xNNNN** — the disk-resident 1.4 BIOS extracted from the system
  tracks of `disks/OS1SYSD.TD0` (track 0 sec 1-2 = CCP, sec 3-5 + track 1 =
  BDOS+BIOS, per TM p.65; BIOS loads at 0xE100, blob offset 0x1600)

No address goes into Go code except from this table.

## Memory banks (TM p.7-8, Figure 3.1)

Three banks selected by **two independent flip-flops**, each toggled by a
Z80 I/O *reference* — the OUT value is irrelevant, touching the port does
it ("a particular I/O reference", TM p.74):

| Port | Effect | Cited |
|------|--------|-------|
| `OUT (0x00)` | ROM MODE **off** → bank 1: all 64K RAM | BIOS 0xE8D7: `DI; XOR A; OUT(0); LD (0xEF08),A; EI; RET` |
| `OUT (0x01)` | ROM MODE **on** → bank 2: ROM 0x0000-0x0FFF (4K 2732, decoded in bottom 8K), memory-mapped I/O 0x2000-0x3FFF, 0x4000+ unchanged RAM | BIOS 0xE8E2 (same shape, A=1); decode: TM p.74 §11.4 (UB1: A13/A14/A15 + ROM MODE\*) |
| `OUT (0x02)` | dim-attribute plane **in** at 0xF000-0xFFFF (bank 3: 4K×1-bit; bit 7 = half-intensity for the corresponding video cell) | ROM 0x044B/0x0479: `DI; OUT(2); LD (HL),0x80/0x00; OUT(3); EI` around ESC )/( handling; bank described TM p.7 |
| `OUT (0x03)` | attribute plane **out**, character RAM back at 0xF000 | same brackets; also the ROM's first instruction after `LD SP` (ROM 0x0003) — sane-init |

The ROM-MODE state is shadowed at 0xEF08 (BIOS writes it; the ROM ISR
reads it at ROM 0x074C to decide whether to route through ROM-side
handlers).

> **amber conflict:** amber's HLE trap ports (PortBDOS=0x00 …
> PortMOVE=0x15) collide with the real machine's ports 0-3. Any native
> program that touches the dim plane or banks (CATCHUM et al.) will fire
> amber's BDOS/warm-boot traps. Phase I.2 must relocate amber's internal
> ports out of 0x00-0x07 (they are amber-generated stubs — free to move).

## Memory-mapped I/O, bank 2 only (TM p.10-11, Figure 3.4.1)

| Address | Device | Detail |
|---------|--------|--------|
| 0x2100-0x2103 | Floppy controller (MB8877A, WD1793-compatible) | status/cmd, track, sector, data; confirmed in ROM 0x0DBE-0x0E60 (READ/WRITE/seek state machines, `0xD0` force-interrupt at ROM 0x0E51) |
| 0x2201-0x2280 | **Keyboard matrix** | one-hot row select on A0-A7: 0x2201=row 0, 0x2202=row 1, 0x2204=row 2, 0x2208=row 3, 0x2210=row 4, 0x2220=row 5, 0x2240=row 6, 0x2280=row 7. Columns return **active-low** (ROM 0x0813: `LD H,0x22; LD A,L; LD R,A; LD A,(HL); XOR 0xFF; RET`). Multiple row bits may be set at once (ROM scans L=0xFF for any-key) |
| 0x2900-0x2903 | 6821 PIA — IEEE-488 | A data/DDR, A ctrl, B data/DDR, B ctrl |
| 0x2A00-0x2A01 | 6850 ACIA — serial/modem | status/ctrl, rx/tx |
| 0x2C00-0x2C03 | 6821 PIA — "video PIA" | A data/DDR, A ctrl, B data/DDR, B ctrl. Port B (0x2C02, BIOS shadow at 0xEF62) carries the screen scroll offset + system control bits; port A (0x2C00, shadow 0xEF61). ISR reads 0x2C00 to acknowledge the interrupt (ROM 0x0749) |

## Keyboard matrix layout (ROM scancode table at 0x08E7, row-major ×8)

| Row | Col 0-7 |
|-----|---------|
| 0 | ESC TAB DEL DEL DEL CR `'` `[` |
| 1 | `1 2 3 4 5 6 7 8` |
| 2 | `q w e r t y u i` |
| 3 | `a s d f g h j k` |
| 4 | `z x c v b n m ,` |
| 5 | 0x8A 0x8D `0` SPC `.` `p` `o` `9` |
| 6 | 0x8B 0x8C `-` `/` `;` `\` `l` `=` |
| 7 | `"` — — — — `<` `_` `>` |

0x8A-0x8D are the arrow keys (translated downstream). Shift/Ctrl/Lock
modifiers are read via row-mask 0x01 and 0x80 probes and bit tests
(ROM 0x0829-0x0845); shifted letters are computed, shifted
digits/punctuation via a second table following 0x927. For amber's
host-key → matrix mapping, the normal table above plus a synthetic
shift-row press suffices; exact modifier bit positions can be confirmed
empirically with `-debug-socket watch` once wired.

## Video (TM p.7-8, p.73; ROM)

- Character RAM 0xF000-0xFFFF in banks 1 **and** 2: 32 rows × 128-byte
  stride (ROM: row mask 0x7F at 0x04F4, wrap `OR 0xF0` at 0x0518,
  clear length 0x0F80 at 0x0534) — amber's existing mirror placement is
  correct.
- Visible window: 52 cols × 24 rows of the 128×32 buffer (TM p.73: "64
  pulses … 52 characters visible"); hardware scroll offset via the video
  PIA (ESC S "screen XY positioning", TM p.65). The 1A/SCREEN-PAC 80-col
  upgrade widens the visible window.
- Dim/half-intensity: 1-bit plane in bank 3 (see ports above), bit 7 per
  cell, driven by ESC ) / ESC (.
- Console escape set is a **TeleVideo 912/920 subset** (TM p.65): ^K up,
  ^J down, ^L right, ^H left, ^Z clear+home, 0x1E home, ESC # / ESC "
  keyboard lock/unlock, ESC = cursor XY, ESC S screen XY, ESC Q/W
  ins/del char, ESC E/R ins/del line, ESC T clear-EOL, ESC )/( half
  intensity, ESC L/M underline start/end, ESC g/G graphics, ESC [ home.
  All of the above are implemented in `bdos/console.go consoleWrite`
  (this line was stale — the gap it described was closed by commit
  d7842a1 without an audit-doc update). `ESC g/G`'s glyph table is now
  verified against the real character-generator ROM (see
  `reference/Osborne-1/README.md` and `bdos/console.go osborneGraphics`)
  rather than guessed.

## Interrupts (ROM 0x0005-0x0043, 0x070B)

- Z80 **IM 2**, I=0xEF, vector table in the 0xEF00 page; the ROM points
  vector 0xF8 (0xEFF8) at the ISR 0x070B and enables interrupts at boot.
- IRQ source ticks at the **60 Hz vertical frame rate** (TM p.73: frame
  sync'd to the AC line). The ISR saves all registers on a private stack
  at 0xEF99, increments a 16-bit tick counter at 0xEFCC, runs keyboard
  scan + key repeat, services serial, and acknowledges by reading 0x2C00.
- NMI restarts the ROM program (TM p.72 §11.3).
- Phase J: a 60 Hz `INT()` with IM 2 via vector 0xF8 reproduces this.

## CP/M 1.4 software layout (TM p.7 §3.2, p.63-64)

| Range | Contents |
|-------|----------|
| 0x0000-0x0002 | JP BIOS warm start |
| 0x0003 | IOBYTE (default 0x00 = all devices "Keyboard + Screen", TM p.68) |
| 0x0004 | drive/user |
| 0x0005-0x0007 | JP BDOS entry |
| 0x0040-0x004F | BIOS scratch |
| 0x005C-0x007C | default FCB; 0x007D-0x007F random record position |
| 0x0080-0x00FF | default DMA |
| 0x0100-0xCAFF | TPA |
| 0xCB00-0xE0FF | CCP (0xCB00) / BDOS (entry **0xD306**) |
| 0xE100-0xEFFF | BIOS (1.4; jump table verified in the extracted disk BIOS) + Osborne buffer area (BMRAM 0xEA80-0xEFFF per Fig 3.1) |
| 0xF000-0xFFFF | memory-mapped video |

Earlier revisions differ (TM p.64): BIOS at 0xEA00 (rev A), 0xE600 (1.2),
0xE500 (1.2.1/1.3) — software probing (0x0006) adapts automatically.

> **amber deltas to align in Phase I.2:** AddrBDOSEntry 0xD206 → 0xD306,
> BIOS base 0xE000 → 0xE100, ccp addrAutoCmd 0xCA07 → 0xCB07 (CCP+7 with
> the real 1.4 CCP base; current value matches no real revision).

## Disk boot layout, 1.4 double-density (TM p.65)

Track 0 sectors 1-2 CCP, 3-5 BDOS; track 1 sectors 1-1.5 BDOS,
1.5-2.5 BIOS. (Pre-1.4 single-density: track 0 sec 1-8 CCP, 9-10 BDOS;
track 1 all BDOS; track 2 sec 1-2 BDOS, 3-10 BIOS.)
