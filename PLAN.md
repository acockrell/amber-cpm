# TUI Redesign Plan

## Context

The amber CP/M emulator currently uses a minimal two-zone layout: CP/M scroll region (rows 1..H-1) and a status bar (row H). The user wants a proper TUI with a persistent menu bar at the top, a separator line above the status bar, and terminal-resize awareness throughout.

**Why no external TUI library:** CP/M programs write raw ANSI/VT100 escape sequences directly to stdout. Cell-buffer-based TUI libraries (Bubble Tea, tview, tcell) own the terminal and would corrupt or block that raw output. The current direct-escape-sequence approach is architecturally necessary and should be extended, not replaced.

## New Screen Layout

```
Row 1:      [amber]  File  Drives                            (menu bar, always visible)
Rows 2..H-2: [CP/M scroll region]
Row H-1:    ─────────────────────────────────────────────    (separator line)
Row H:      [A:] [B:]...              [Alt+M] Menu          (status bar)
```

Three rows of chrome overhead (was one). `CPMRows = H - 3`, scroll region = rows 2..H-2.

## Menu Activation Key: Alt+M

- Sent by terminals as ESC + `M`
- Detected in `InputRouter` via ESC-timeout pattern (same as arrow keys in `ui/operator.go`)
- CP/M era software has no concept of Alt-key meta sequences; safe to intercept
- Does not conflict with common OS shortcuts on macOS/Linux/Windows
- macOS Terminal users need "Use Option as Meta key" enabled

## Implementation

### 1. `ui/screen.go`
- Add `MenuRow int` (= 1) and `SepRow int` (= Height-1) fields
- `CPMRows = h - 3`
- `setScrollRegion()`: `\033[2;%dr` with `Height-2`
- `MoveToTop()`: row 2 col 1
- `WriteSeparator()`: saves cursor, writes `─` × Width at `SepRow`, restores
- `WriteMenuBar(line)`: saves cursor, writes at row 1, restores

### 2. `ui/menubar.go` (new)
- `MenuBar` struct with items, active/focus/open/cursor state
- `NewMenuBar(screen, operatorFn)` — items: **File** (Exit), **Drives** (Drive Manager...)
- `Render()` — draw inactive bar at row 1
- `Activate()` — keyboard nav loop (blocks like operator console):
  - Left/Right: move top-level focus
  - Down/Enter: open dropdown
  - Up/Down in dropdown: move cursor
  - Enter: run action, close, deactivate
  - Esc: cancel, resume CP/M
- `drawDropdown()` — box-drawing borders `┌─┐│└─┘`

### 3. `ui/statusbar.go`
- `Refresh()`: call `screen.WriteSeparator()` before status line
- Update hint text: `[Alt+M] Menu` replaces `[Ctrl+\] Operator`

### 4. `bdos/input.go`
- Add `menuCh chan struct{}` and `menuCallback func()`
- `SetMenuCallback(fn func())`
- In `readLoop()`: ESC → `tryReadMeta()` with 50ms timeout; if next byte is `M` → `menuCh`, else forward ESC + byte
- In `ReadByte()`: `case <-r.menuCh:` calls `menuCallback`

### 5. `main.go`
- Construct `MenuBar` after screen/statusbar
- `router.SetMenuCallback(menuBar.Activate)`
- `OnResize` callback: also calls `menuBar.Render()` and `screen.WriteSeparator()`
- On startup: call `menuBar.Render()` after splash

## Verification

1. `make build` — clean compile
2. `./amber -config osborne.toml` — menu bar at top, separator above status bar
3. Alt+M activates menu; arrows navigate; Enter selects; Esc cancels
4. Terminal resize reflows all three zones correctly
5. CP/M programs display correctly in the middle scroll region
