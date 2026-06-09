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

## Validation matrix

`make validate` runs a regression suite of period software against amber. Each scenario in `validation/cases/*.toml` boots a config, pipes a scripted stdin, captures stdout, and either diffs against a golden snapshot or checks for required substrings. Current corpus: DIR on the Osborne Executive system disk, MBASIC, WordStar 2.26, dBase II, SUBMIT (full `$$$.SUB` round-trip), and a synthetic memory-mapped-video fixture. Add new titles by dropping a config under `configs/`, a case under `validation/cases/`, then `make validate-update` to seed the golden.

## Diagnostics

- `-trace` — log every BDOS call with its return value.
- `-port-catalog <file|->` — count untrapped I/O port hits (anything outside the BIOS trap range 0x00–0x15) and dump a sorted summary on exit. `-port-live` streams each hit as it happens. Useful for surfacing period software that bypasses BIOS to poke real hardware ports — `bios.IOTap` is also wired in as a standing detector for the validation matrix.

## Notes

- iTerm2 users: enable *Preferences → Profiles → Keys → Left Option key → Esc+* to use Alt+M as the menu key. Ctrl+\ works without any configuration.
- TeleDisk `.td0` images are supported in both normal (`TD`) and advanced (`td`, Okumura LZSS-Huffman) compression modes.
- Built-in machine profiles: `osborne-1` (CP/M 2.2, 52 col), `osborne-1a` (CP/M 2.2, 80 col ScreenPak), `osborne-executive` (CP/M 3.0, 80 col), `kaypro-10`, `trs80-model4`, `amstrad-pcw`, `generic`.
- Recognised period disk formats (Osborne 1 SSSD, Osborne 1A/Executive DD) use canonical DPBs from `disk/known_dpb.go`; unknown geometries fall back to heuristic detection of the reserved-track count.
- The Z80 core passes all 67 tests of the ZEXALL instruction validation suite. Run `make zexall` to re-verify.

## Known limitations

- **Osborne 1 block-graphics chars (0x00–0x1F)** render as Unicode approximations of the ROM glyphs (`ui.DefaultOsborneGlyphs` / `bdos/console.go:osborneGraphics`). The original 8×10 pixel cells tile seamlessly on real hardware to form lines, boxes, and diagonals; Unicode block elements in a modern terminal have a different aspect ratio and don't always line up cleanly between cells. The exact ROM bitmaps are available in `reference/Osborne-1/os1vid80.rom` — a pixel-accurate render would require a graphical window rather than a text terminal.
- **AUTOST chain via 0xCA07**: works for the Osborne 1 60K memory layout. Programs that target a different CCP base will need their own buffer address.
- **Memory-mapped Osborne video at 0xF000–0xFFFF** is rendered: writes mirror to the host terminal via `ui.OsborneVideo` for any profile with a non-zero `VideoRAMBase`. Flush happens on exit; long-running tight write loops aren't yet throttled by a tick — coalescing per Flush handles the common case (one paint, one frame) but a real-time tick will land when a title needs it.
