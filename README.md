# amber

Amber is a CP/M 3.0 (CP/M Plus) emulator written in Go, targeting late-generation Z80 machines — primarily the Osborne Executive (1983). Unlike existing emulators that focus on CP/M 2.2, amber aims for full CP/M 3.0 compatibility including banked memory, file timestamps, and the extended BDOS function set. It supports real period disk images in ImageDisk (.imd) and TeleDisk (.td0) formats, as well as raw sector images and host filesystem drive mapping. Machine behavior is configured via a TOML file with built-in profiles for common CP/M 3 hardware.

## Status

Initial build complete. Real Osborne Executive CP/M 3 software runs against period disk images. See [PLAN.md](PLAN.md) for details.

## Quick start

```sh
make build                          # build ./amber
./amber -config osborne.toml        # boot with Osborne Executive disks
```

At the `A>` prompt you'll see CP/M 3 software from the mounted disks. Press `Ctrl+\` at any time for the operator console (mount/unmount disks, reset, power off). Type `BYE` at the prompt to exit.
