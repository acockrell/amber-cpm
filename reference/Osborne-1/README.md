# Reference ROMs

Period Osborne ROM dumps for reference. Not used at runtime — kept here
so future work can use them when implementing higher-fidelity emulation.

Despite the `Osborne-1` directory name, the v1.44 BIOS here is the
late-model ROM that shipped with the **Osborne 1A** (and late Osborne 1
units retrofitted for double-density). It's the right reference for the
`osborne-1` and `osborne-1a` machine profiles in amber; the earlier
1.3x SSSD-only BIOS is not included.

## os1-144.rom — Osborne 1A BIOS v1.44 (4 KB)

The cold-boot ROM. First instruction is `LD SP, 0xEFC1` so the BIOS lives
near `0xEF00-0xEFFF` in the real machine's high memory. BIOS jump table
is at ROM offset `0x011E` — 17 standard CP/M 2.2 entries plus 26
Osborne-specific extensions:

- Entries 0–16: standard CP/M 2.2 BIOS (BOOT, WBOOT, CONST, CONIN,
  CONOUT, LIST, PUNCH, READER, HOME, SELDSK, SETTRK, SETSEC, SETDMA,
  READ, WRITE, LISTST, SECTRAN)
- Entries 17–42: Osborne-specific extensions (likely the source of
  AUTOST's chain mechanism — exact semantics not yet decoded)

Strings: `"BOOT ERROR"`, `") Rev 1.44 (c) 1983 OCC"`, the keyboard
scancode map (`"'[12345678qwertyuiasdfghjkzxcvbnm,"`), and a `"0 .po9"`
numeric keypad map.

## os1vid80.rom — 80-col Video ROM (2 KB)

The stock Osborne 1A 80-column text font (also the font used by the
ScreenPak aftermarket 80-col upgrade for the original Osborne 1):
256 chars × 5 rows, row-major (1280 bytes used, 768 bytes of `0xFF`
padding to fill the 2 KB ROM). Each row is 8 pixels wide. Rendering:
byte at offset `row*256 + char_code` gives that row of that character.

This ROM contains only the **text-mode** font. The Osborne 1
**graphics-mode** character set (used by AUTOST and other software
after `ESC g`) lives in a *different* ROM — see
`occ-7a3007-00-reva.rom` below.

## occ-7a3007-00-reva.rom — 52-col character generator (4 KB, 2 KB used)

The original 52-col Osborne 1 video ROM, sourced from
[archive.org/details/osborne-1-roms](https://archive.org/details/osborne-1-roms)
(dumped as a 2732, S/N 224 mainboard). The two 2048-byte halves are
identical; CRC32 of either half is `0x6c1eab0d`, matching MAME's
known-good hash for `7a3007-00.ud15`
(`src/mame/osborne/osborne1.cpp`) — confirms this is the genuine
character-generator ROM, not a red herring.

128 characters × 10 rows, 8 pixels wide. Addressing (from MAME's
`draw_rows`): byte at `(row<<7) | (char_code & 0x7f)` gives that row of
that character; bit 7 of the character byte selects underline (row 9
forced solid), it isn't part of character selection — so only 128
codes are addressable despite the ROM's 8-bit character byte. Codes
0x00–0x1F hold the graphics-mode glyph set entered via `ESC g` (see
`bdos/console.go osborneGraphics` for the decoded Unicode
approximations); codes 0x20+ overlap the ASCII range with the normal
text font.
