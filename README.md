# amber

Amber is a CP/M 3.0 (CP/M Plus) emulator written in Go, targeting late-generation Z80 machines — primarily the Osborne Executive (1983). Unlike existing emulators that focus on CP/M 2.2, amber aims for full CP/M 3.0 compatibility including banked memory, file timestamps, and the extended BDOS function set. It supports real period disk images in ImageDisk (.imd) and TeleDisk (.td0) formats, as well as raw sector images and host filesystem drive mapping. Machine behavior is configured via a TOML file with built-in profiles for common CP/M 3 hardware.

## Status

Work in progress. See [PLAN.md](PLAN.md) for current progress.
