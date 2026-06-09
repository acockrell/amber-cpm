# Amber documentation

Working specifications for amber's CP/M emulation. Authoritative source
material lives in `reference/`; these docs distill the parts amber
actually implements and track what's done vs. open.

## BDOS

- [BDOS architecture](bdos-architecture.md) — personality model,
  register conventions, dispatch, error returns, version differences.
- [CP/M 2.2 function table](bdos-cpm22.md) — fns 0–37 + 40, register
  conventions, status, our impl pointers.
- [CP/M 3 function table](bdos-cpm3.md) — fns 0–50, 59, 60, 98–112,
  152. Adds banked-call and date/password/RSX surface over 2.2.

## Source material

- `reference/cpm-2.2/cpm_22_operating_system_manual.pdf` — DRI 1983,
  3rd ed. §5.2 is the canonical 2.2 BDOS function table.
- `reference/cpm-2.2/cpm_22_alteration_guide_1979.pdf` — DPB/DPH/BIOS
  layout, sector blocking, skew tables.
- `reference/cpm-3/cpm3_programmers_guide.pdf` — §3 + Appendix E hold
  the canonical CP/M 3 BDOS reference. Appendix A documents the SCB.
- `reference/cpm-3/cpm3_system_guide.pdf` — banked memory architecture,
  BIOS extensions, GENCPM.
- `reference/Osborne-1/` — Osborne 1A BIOS v1.44 ROM (also used by
  late Osborne 1), 80-col video font, technical manual.
