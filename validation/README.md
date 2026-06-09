# Period-software validation matrix

Each `cases/*.toml` is a scenario the amber binary should be able to run
to completion against a mounted disk image. The `cmd/validate` harness
spawns `./build/amber`, pipes the scripted stdin, captures stdout, and
either diffs against a golden snapshot or checks for required
substrings.

## Run

```sh
make validate                # run all non-skipped cases
make validate-update         # rewrite golden snapshots from current output
go run ./cmd/validate name1  # run one case by name
go run ./cmd/validate -v     # dump captured output on FAIL
```

## Case spec

```toml
name        = "osborne-dir"           # defaults to filename stem
config      = "osborne.toml"          # path to TOML config to boot
input       = "DIR\nBYE\n"            # piped to stdin
timeout_sec = 10                      # default 15
strip_ansi  = true                    # strip CSI / ESC / bare CR before compare
contains    = ["PIP", "CPM3"]         # required substrings (post-strip)
golden      = "validation/golden/osborne-dir.out"  # default: golden/<name>.out
skip        = "reason"                # presence → SKIP, never runs
```

Compare order: if `skip` is set → SKIP. Otherwise check all `contains`,
then byte-equal against `golden` (if it exists). With no golden and no
contains, the run fails — use `make validate-update` to seed.

## Adding a title (Phase B.2)

1. Drop the disk image under `disks/` (or set up a hostfs drive with the
   .COM files).
2. Write a config TOML at `configs/<title>.toml` mounting it.
3. Add `validation/cases/<title>.toml` with an input script that
   launches, exercises a primitive, and exits back to the CCP (or
   warm-boots). Use `BYE\n` at the end so the CCP closes on EOF.
4. `make validate-update` to seed the golden, eyeball the snapshot,
   commit both.

Failure modes get filed under PLAN.md Phase A (BDOS), C (video), or D
(hardware ports) per **B.3**.
