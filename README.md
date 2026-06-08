# amber

Amber is a CP/M 3.0 (CP/M Plus) emulator written in Go, targeting late-generation Z80 machines — primarily the Osborne Executive (1983). Unlike existing emulators that focus on CP/M 2.2, amber aims for full CP/M 3.0 compatibility including banked memory, file timestamps, and the extended BDOS function set. It supports real period disk images in ImageDisk (.imd) and TeleDisk (.td0) formats, as well as raw sector images and host filesystem drive mapping. Machine behavior is configured via a TOML file with built-in profiles for common CP/M 3 hardware.

## Quick start

```sh
make build                          # build ./amber
./amber -config osborne.toml        # boot with Osborne Executive disks
```

At the `A>` prompt you'll see CP/M 3 software from the mounted disks.

- **`Ctrl+\`** (or **Alt+M** in iTerm2 with "Use Option as Meta key") opens the menu bar. Arrow keys navigate; Enter selects; Esc cancels.
- **Drives → Drive Manager** — mount or unmount disk images at runtime.
- **File → Exit** or type **`BYE`** at the prompt to exit.

## Notes

- iTerm2 users: enable *Preferences → Profiles → Keys → Left Option key → Esc+* to use Alt+M as the menu key. Ctrl+\ works without any configuration.
- TeleDisk `.td0` images are supported in both normal (`TD`) and advanced (`td`, Okumura LZSS-Huffman) compression modes.
- Built-in machine profiles: `osborne-1` (CP/M 2.2, 52 col), `osborne-1a` (CP/M 2.2, 80 col ScreenPak), `osborne-executive` (CP/M 3.0, 80 col), `kaypro-10`, `trs80-model4`, `amstrad-pcw`, `generic`.
- Recognised period disk formats (Osborne 1 SSSD, Osborne 1A/Executive DD) use canonical DPBs from `disk/known_dpb.go`; unknown geometries fall back to heuristic detection of the reserved-track count.
- The Z80 core passes all 67 tests of the ZEXALL instruction validation suite. Run `make zexall` to re-verify.

## Known limitations

- **Osborne 1 block-graphics chars (0x00–0x1F)** render as Unicode approximations of the ROM glyphs (`bdos/console.go:osborneGraphics`). The original 8×10 pixel cells tile seamlessly on real hardware to form lines, boxes, and diagonals; Unicode block elements in a modern terminal have a different aspect ratio and don't always line up cleanly between cells. The exact ROM bitmaps are available in `reference/Osborne-1/os1vid80.rom` — a pixel-accurate render would require a graphical window rather than a text terminal.
- **AUTOST chain via 0xCA07**: works for the Osborne 1 60K memory layout. Programs that target a different CCP base will need their own buffer address.
- **Memory-mapped Osborne video at 0xF000–0xFFFF**: writes to that region are normal RAM in amber, not displayed. Programs that bypass BIOS CONOUT and write directly to video memory will be invisible.
