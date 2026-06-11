# Improve `cmd/amber-config`

## Context

`amber-config` is a Bubble Tea TUI for creating/editing amber's TOML configs (machine profile, CPU/display, drive mounts with geometry, disk-file picker). Quick review found it functional but with silent failure modes, a crash risk, and fragile navigation code. Goal: make failures visible, fix the crash, and clean up the navigation/state smells — no feature expansion beyond small UX wins.

## Priority 1 — Silent failures (data loss / user confusion)

1. **Save errors swallowed** — `main.go:133-142` `save()` ignores `os.Create` and `enc.Encode` errors. Change `save()` to return `error`; add a status/error message field to `model` rendered in the editor footer ("Saved config.toml" / "Save failed: …").
2. **Load errors swallowed** — `update.go:63-66` returns silently when `config.Load` fails. Surface the error in the same status field on the main list.
3. **Numeric input parsing ignored** — `syncConfigFromInputs` (`main.go:163-171`) and drive editor (`update.go` ~273-308) use `strconv.Atoi/ParseFloat` with `_`. Validate on save/done: reject or flag bad values instead of silently writing 0.

## Priority 2 — Crash and correctness

4. **Picker index panic risk** — modulo wrapping on `len(m.pickerDirs)` / `len(m.pickerFiles)` panics when a list is empty (e.g. unreadable dir). Guard with `len > 0` before modulo (update.go picker handlers, ~line 376).
5. **Editor wrap asymmetry** — `update.go:95-112`: up-wrap in right pane lands on the save button (index N), down-wrap skips it; left pane bound `6` is hardcoded. Define `maxIdx` once per pane (derived from `len(inputs)` / drive count + save button) and use it for both directions.
6. **View mutating a copy** — `view.go:94` `currM := &m` adjusts scroll offsets on a value-receiver copy; changes are discarded every render (works by accident). Move offset adjustment into `Update` (on cursor moves / resize), keep `View` pure.

## Priority 3 — Small UX wins

7. **Picker shows all relevant files** — add file size next to names; consider allowing any extension with the known three sorted first (`main.go:80`).
8. **Glob errors** — `main.go:25,148`: handle the `filepath.Glob` error (status message) instead of `_`.
9. **Save confirmation** — covered by item 1's status line; also show it after drive add/remove.

## Files

- `cmd/amber-config/main.go` — save() error return, glob handling, picker extensions
- `cmd/amber-config/update.go` — load error surfacing, validation, wrap logic, picker guards, offset adjustment moved here
- `cmd/amber-config/view.go` — render status/error line, remove offset mutation
- model definition file — add `statusMsg` field

## Verification

- `make build && make lint`
- Manual TUI run: `go run ./cmd/amber-config`
  - Save to an unwritable path (e.g. filename `/etc/x.toml`) → error shown, not silent
  - Enter garbage in speed/cols fields → validation message, config unchanged
  - Open picker in a dir with no subdirs/files → no panic when arrowing
  - Up/down wrap in editor right pane reaches save button symmetrically
- Round-trip: create config, save, reload, confirm fields match
