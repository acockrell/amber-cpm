# Osborne 1A BIOS ROM — os1-144.rom Disassembly

**File:** `reference/Osborne-1/os1-144.rom`  
**Size:** 4096 bytes (0x1000)  
**Version string:** "OSBORNE 1  Rev 1.44" (ROM offset 0x01F4)  
**Disassembly method:** Recursive-descent from all BIOS jump-table entries + RST vectors.  Data regions (strings, scan tables, padding) rendered as hex/ASCII rows; code rendered as Z80 mnemonics.

---

## Memory map

### ROM (runs at 0x0000–0x0FFF during cold boot)

| Address | Content |
|---------|---------|
| 0x0000 | RESET — cold-boot entry; stack set to 0xEFC1 |
| 0x0099 | READER / HOME stubs (return disk-not-ready via DE) |
| 0x00A8 | String data: "BOOT ERROR", boot banner |
| 0x0100 | Secondary jump table — RST 0x00–0x28 (INT_RST00–INT_RST28) |
| 0x011E | **Primary BIOS jump table** — 43 entries × 3 bytes (JP nn) |
| 0x01A0 | Boot / initialisation code (FDC probe, drive seek, banner print) |
| 0x08ED | Keyboard scan-code tables (data — lower, numpad, shift, special) |
| 0x0949 | SETSEC / SETDMA / READ / WRITE / LISTST / SECTRAN |
| 0x0BC5 | SETTRK / LIST |
| 0x0C2F | CONIN / CONOUT / PUNCH / CONST |
| 0x0D0D | Extension entries EXT25–EXT42 (Osborne custom calls) |
| 0x0D49 | BOOT / WBOOT routine |
| 0x0E04 | Bank-select helpers (EXT30, EXT31, EXT32) |
| 0x0EF4 | EXT23 / FDC helpers |
| 0x0F29 | **SELDSK** |
| 0x0F67 | `JP 0x0000` — ESC key warm-reset during boot menu |
| 0x0F6A | Padding (0xFF to 0x0FFB; last byte is 0x00) |

### RAM data structures (referenced by ROM)

| Address | Role |
|---------|------|
| 0xEF00–0xEFEF | Zero-initialised workspace (cleared at RESET) |
| 0xEF0F | DPH-table pointer (set by SELDSK, loaded from BC at call) |
| 0xEF13 | Drive/FDC control flags |
| 0xEF15 | Last-selected drive ID |
| 0xEF59 | Drive index (initialised to 1 at RESET) |
| 0xEF61 | Side select / motor state |
| 0xEF62 | FDC register shadow |
| 0xEF6A | Drive-busy flag |
| 0xEFC1 | Stack pointer (ROM sets SP here at RESET) |
| 0xEFC7 | Boot-menu input counter / keyboard debounce |
| 0xEFD0 | Drive-ready status |
| 0xEFD2 | Disk-not-ready string pointer (HOME/READER use this) |
| 0xEFF8 | Secondary jump-table base (set to 0x070B at RESET) |
| 0x2100–0x2103 | FDC I/O mapped registers |
| 0x2900–0x2903 | FDC command / status / sector / control registers |

---

## BIOS jump table (0x011E — 43 entries)

### Standard CP/M 2.2 entries (0–16)

| Entry | ROM addr | Target | Name |
|-------|----------|--------|------|
| 0 | 0x011E | 0x0D49 | BOOT |
| 1 | 0x0121 | 0x0D50 | WBOOT |
| 2 | 0x0124 | — | CONST |
| 3 | 0x0127 | 0x0C2F | CONIN |
| 4 | 0x012A | 0x0C36 | CONOUT |
| 5 | 0x012D | 0x0BE3 | LIST |
| 6 | 0x0130 | 0x0C7C | PUNCH |
| 7 | 0x0133 | 0x0099 | READER |
| 8 | 0x0136 | 0x009E | HOME |
| 9 | 0x0139 | 0x0F29 | SELDSK |
| 10 | 0x013C | 0x0BC5 | SETTRK |
| 11 | 0x013F | 0x0949 | SETSEC |
| 12 | 0x0142 | 0x098C | SETDMA |
| 13 | 0x0145 | — | READ |
| 14 | 0x0148 | — | WRITE |
| 15 | 0x014B | 0x09EB | LISTST |
| 16 | 0x014E | 0x0A0E | SECTRAN |

Entries 17–42 are Osborne-specific extensions (EXT17–EXT42) — bank switching, display control, keyboard matrix, FDC helpers.

---

## Key findings for Amber development

### SELDSK return convention (0x0F29)

```
SELDSK:
  0F29:  ED 43 0F EF  LD (0xEF0F),BC    ; save caller's DPH-table pointer
  0F2D:  CD 8A 0E    CALL 0x0E8A        ; EXT32 — motor / bank select
  0F30:  38 31       JR C,0x0F63        ; error → A=0xFF, CY set
  0F32:  21 15 EF    LD HL,0xEF15
  0F35:  3A 01 21    LD A,(0x2101)      ; read current disk ID from FDC
  0F38:  BE          CP (HL)            ; same drive already selected?
  0F39:  28 17       JR Z,0x0F52        ; yes → skip seek
  ...
  0F52:  2A 0F EF    LD HL,(0xEF0F)    ; reload DPH-table pointer
  0F55:  4E          LD C,(HL)          ; load DPH address lo
  0F56:  23          INC HL
  0F57:  46          LD B,(HL)          ; load DPH address hi → BC = DPH ptr
  ...
  0F61:  AF          XOR A              ; ← A = 0x00 on SUCCESS
  0F62:  C9          RET
  0F63:  3E FF       LD A,0xFF          ; ← A = 0xFF on ERROR
  0F65:  B7          OR A
  0F66:  C9          RET
```

**A=0x00 on success, A=0xFF on error.** DPH address is in **BC** (not HL). The DPH pointer is passed in by the caller — the ROM does not maintain its own DPH table.

This is the root cause of WordStar E39 bug: Amber's `bdos/disk.go fnSelectDisk()` calls `setReturnWord(dph)` which sets `A = dph_lo` (non-zero for any real drive). Real BIOS always returns `A=0` on success. Fix: after `setReturnWord`, set `b.cpu.A = 0`.

### Stack location

SP initialised to 0xEFC1 — well inside the `0xEF00–0xEFFF` workspace. Amber's high-memory layout (`AddrDPHBase = 0xFF21`) is safe; it does not conflict with ROM's RAM area.

### SETSEC / SETDMA / READ / WRITE

These directly program FDC registers at `0x2900–0x2903` (memory-mapped I/O).  They are not CP/M register-save stubs — they contain real FDC command sequences.  Amber's HLE approach correctly bypasses them via BIOS traps; no need to emulate the FDC register map.

### SECTRAN (0x0A0E)

Programs FDC DMA register at `0x2902`; returns in A (not HL). Amber's `sectran()` in `bios/diskio.go` is a pure software skew table — correct approach.

### CONST / CONIN / CONOUT / PUNCH (0x0C2F–0x0C7C)

Console uses 8251 UART.  CONST polls status register; CONIN spins until data available; CONOUT polls for TX-ready.  Amber's HLE console I/O via `bdos/console.go` correctly avoids this.

### BOOT / WBOOT (0x0D49)

BOOT prints banner, probes FDC, presents drive-select menu (ESC = warm reset to 0x0000, RETURN = boot selected drive).  WBOOT (`0x0D50`) chains into the same init sequence.

---

## Full disassembly

```

; ══════════════════════════════════════════
; ROM ENTRY / COLD BOOT
; ══════════════════════════════════════════
RESET:
  0000:  31 C1 EF    LD SP,0xEFC1
  0003:  D3 03       OUT (0x03),A
  0005:  ED 5E       IM 2
  0007:  3E EF       LD A,0xEF
  0009:  ED 47       LD I,A
  000B:  21 0B 07    LD HL,0x070B
  000E:  22 F8 EF    LD (0xEFF8),HL
  0011:  21 00 EF    LD HL,0xEF00
  0014:  06 F0       LD B,0xF0
  0016:  AF          XOR A
  0017:  77          LD (HL),A
  0018:  23          INC HL
  0019:  10 FC       DJNZ 0x0017
  001B:  3C          INC A
  001C:  32 59 EF    LD (0xEF59),A
  001F:  4F          LD C,A
  0020:  3C          INC A
  0021:  32 13 EF    LD (0xEF13),A
  0024:  CD 6E 00    CALL 0x006E
  0027:  CD 49 09    CALL 0x0949  ; → SETSEC
  002A:  0D          DEC C
  002B:  CD 8C 00    CALL 0x008C
  002E:  0E EA       LD C,0xEA
  0030:  CD 7F 00    CALL 0x007F
  0033:  3E 80       LD A,0x80
  0035:  32 6C EF    LD (0xEF6C),A
  0038:  0E 55       LD C,0x55
  003A:  CD C5 0B    CALL 0x0BC5  ; → SETTRK
  003D:  11 9F 01    LD DE,0x019F
  0040:  CD B6 00    CALL 0x00B6
  0043:  FB          EI
  0044:  CD 82 03    CALL 0x0382  ; → INT_RST18
  0047:  FE 1B       CP 0x1B
  0049:  CA 67 0F    JP Z,0x0F67
  004C:  21 C7 EF    LD HL,0xEFC7
  004F:  FE 0D       CP 0x0D
  0051:  CA 55 02    JP Z,0x0255  ; → INT_RST00
  0054:  34          INC (HL)
  0055:  FE 22       CP 0x22
  0057:  CA 55 02    JP Z,0x0255  ; → INT_RST00
  005A:  18 A4       JR 0x0000  ; → RESET
  005C:  00 00 00 00 00 00 00 00 00 00 31 C1 EF CD 4F 0E   ; "..........1...O."
  006C:  18 92                                             ; ".."
  006E:  21 01 2C    LD HL,0x2C01
  0071:  36 03       LD (HL),0x03
  0073:  2B          DEC HL
  0074:  36 FF       LD (HL),0xFF
  0076:  23          INC HL
  0077:  23          INC HL
  0078:  23          INC HL
  0079:  36 00       LD (HL),0x00
  007B:  2B          DEC HL
  007C:  36 FF       LD (HL),0xFF
  007E:  C9          RET
  007F:  3E 07       LD A,0x07
  0081:  32 01 2C    LD (0x2C01),A
  0084:  79          LD A,C
  0085:  32 61 EF    LD (0xEF61),A
  0088:  32 00 2C    LD (0x2C00),A
  008B:  C9          RET
  008C:  3E 04       LD A,0x04
  008E:  32 03 2C    LD (0x2C03),A
  0091:  79          LD A,C
  0092:  32 62 EF    LD (0xEF62),A
  0095:  32 02 2C    LD (0x2C02),A
  0098:  C9          RET

; ──────────────────────────────────────────
; READER / HOME stubs
READER:
  0099:  11 33 16    LD DE,0x1633
  009C:  18 03       JR 0x00A1
HOME:
  009E:  11 36 16    LD DE,0x1636
  00A1:  2A D2 EF    LD HL,(0xEFD2)
  00A4:  19          ADD HL,DE
  00A5:  E9          JP (HL)
  00A6:  0D 0A                                             ; ".."

; ──────────────────────────────────────────
; Strings and boot messages
str_BOOT_ERROR:
  00A8:  42          LD B,D
  00A9:  4F          LD C,A
  00AA:  4F          LD C,A
  00AB:  54          LD D,H
  00AC:  20 45       JR NZ,0x00F3
  00AE:  52          LD D,D
  00AF:  52          LD D,D
  00B0:  4F          LD C,A
  00B1:  52          LD D,D
  00B2:  A0          AND B
BOOT_MSG:
  00B3:  11 A6 00    LD DE,0x00A6
  00B6:  1A          LD A,(DE)
  00B7:  B7          OR A
  00B8:  F5          PUSH AF
  00B9:  E6 7F       AND 0x7F
  00BB:  FE 7F       CP 0x7F
  00BD:  4F          LD C,A
  00BE:  20 0C       JR NZ,0x00CC
  00C0:  13          INC DE
  00C1:  1A          LD A,(DE)
  00C2:  3D          DEC A
  00C3:  47          LD B,A
  00C4:  13          INC DE
  00C5:  1A          LD A,(DE)
  00C6:  4F          LD C,A
  00C7:  CD EF 03    CALL 0x03EF  ; → INT_RST20
  00CA:  10 FB       DJNZ 0x00C7
  00CC:  CD EF 03    CALL 0x03EF  ; → INT_RST20
  00CF:  13          INC DE
  00D0:  F1          POP AF
  00D1:  F2 B6 00    JP P,0x00B6
  00D4:  C9          RET
  00D5:  4F          LD C,A
  00D6:  3E B5       LD A,0xB5
  00D8:  3D          DEC A
  00D9:  40          LD B,B
  00DA:  49          LD C,C
  00DB:  20 FB       JR NZ,0x00D8
  00DD:  0D          DEC C
  00DE:  20 F6       JR NZ,0x00D6
  00E0:  C9          RET
  00E1:  00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00   ; "................"
  00F1:  00 00                                             ; ".."
  00F3:  00          NOP
  00F4:  00          NOP
  00F5:  00          NOP
  00F6:  00          NOP
  00F7:  00          NOP
  00F8:  00          NOP
  00F9:  00          NOP
  00FA:  00          NOP
  00FB:  00          NOP
  00FC:  00          NOP
  00FD:  00          NOP
  00FE:  00          NOP
  00FF:  00          NOP

; ══════════════════════════════════════════
; SECONDARY JUMP TABLE (RST vectors → 0x0100)
; ══════════════════════════════════════════
JT2_INT_RST00:
  0100:  C3 55 02    JP 0x0255  ; → INT_RST00
JT2_INT_RST08:
  0103:  C3 AB 02    JP 0x02AB  ; → INT_RST08
JT2_INT_RST10:
  0106:  C3 75 03    JP 0x0375  ; → INT_RST10
JT2_INT_RST18:
  0109:  C3 82 03    JP 0x0382  ; → INT_RST18
JT2_INT_RST20:
  010C:  C3 EF 03    JP 0x03EF  ; → INT_RST20
JT2_INT_RST28:
  010F:  C3 EC 0B    JP 0x0BEC  ; → INT_RST28
  0112:  C3 EC 0B C3 D2 0B C3 15 0C C9 00 00               ; "............"

; ══════════════════════════════════════════
; PRIMARY BIOS JUMP TABLE (standard CP/M 2.2)
; Entries 0–16: standard  |  17–42: Osborne
; ══════════════════════════════════════════
JT_BOOT:
  011E:  C3 49 0D    JP 0x0D49  ; → BOOT
JT_WBOOT:
  0121:  C3 50 0D    JP 0x0D50  ; → WBOOT
JT_CONST:
  0124:  C3 BE 0D    JP 0x0DBE  ; → CONST
JT_CONIN:
  0127:  C3 2F 0C    JP 0x0C2F  ; → CONIN
JT_CONOUT:
  012A:  C3 36 0C    JP 0x0C36  ; → CONOUT
JT_LIST:
  012D:  C3 E3 0B    JP 0x0BE3  ; → LIST
JT_PUNCH:
  0130:  C3 7C 0C    JP 0x0C7C  ; → PUNCH
JT_READER_JT:
  0133:  C3 99 00    JP 0x0099  ; → READER
JT_HOME_JT:
  0136:  C3 9E 00    JP 0x009E  ; → HOME
JT_SELDSK:
  0139:  C3 29 0F    JP 0x0F29  ; → SELDSK
JT_SETTRK:
  013C:  C3 C5 0B    JP 0x0BC5  ; → SETTRK
JT_SETSEC:
  013F:  C3 49 09    JP 0x0949  ; → SETSEC
JT_SETDMA:
  0142:  C3 8C 09    JP 0x098C  ; → SETDMA
JT_READ:
  0145:  C3 9F 09    JP 0x099F  ; → READ
JT_WRITE:
  0148:  C3 AB 09    JP 0x09AB  ; → WRITE
JT_LISTST:
  014B:  C3 EB 09    JP 0x09EB  ; → LISTST
JT_SECTRAN:
  014E:  C3 0E 0A    JP 0x0A0E  ; → SECTRAN
JT_EXT17:
  0151:  C3 50 0A    JP 0x0A50  ; → EXT17
JT_EXT18:
  0154:  C3 AC 0A    JP 0x0AAC  ; → EXT18
JT_EXT19:
  0157:  C3 DD 06    JP 0x06DD  ; → EXT19
JT_EXT20:
  015A:  C3 F1 06    JP 0x06F1  ; → EXT20
JT_EXT21:
  015D:  C3 D5 06    JP 0x06D5  ; → EXT21
JT_EXT22:
  0160:  C3 0A 0F    JP 0x0F0A  ; → EXT22
JT_EXT23:
  0163:  C3 F4 0E    JP 0x0EF4  ; → EXT23
JT_EXT24:
  0166:  C3 EB 0C    JP 0x0CEB  ; → EXT24
JT_EXT25:
  0169:  C3 0D 0D    JP 0x0D0D  ; → EXT25
JT_EXT26:
  016C:  C3 1C 0D    JP 0x0D1C  ; → EXT26
JT_EXT27:
  016F:  C3 20 0D    JP 0x0D20  ; → EXT27
JT_EXT28:
  0172:  C3 24 0D    JP 0x0D24  ; → EXT28
JT_EXT29:
  0175:  C3 4F 0E    JP 0x0E4F  ; → EXT29
JT_EXT30:
  0178:  C3 04 0E    JP 0x0E04  ; → EXT30
JT_EXT31:
  017B:  C3 1A 0E    JP 0x0E1A  ; → EXT31
JT_EXT32:
  017E:  C3 8A 0E    JP 0x0E8A  ; → EXT32
JT_EXT33:
  0181:  C3 FB 0B    JP 0x0BFB  ; → EXT33
JT_EXT34:
  0184:  C3 E4 0C    JP 0x0CE4  ; → EXT34
JT_EXT35:
  0187:  C3 C4 0A    JP 0x0AC4  ; → EXT35
JT_EXT36:
  018A:  C3 C1 0A    JP 0x0AC1  ; → EXT36
JT_EXT37:
  018D:  C3 F4 0A    JP 0x0AF4  ; → EXT37
JT_EXT38:
  0190:  C3 00 0B    JP 0x0B00  ; → EXT38
JT_EXT39:
  0193:  C3 8B 0B    JP 0x0B8B  ; → EXT39
JT_EXT40:
  0196:  C3 7F 0B    JP 0x0B7F  ; → EXT40
JT_EXT41:
  0199:  C3 A1 0B    JP 0x0BA1  ; → EXT41
JT_EXT42:
  019C:  C3 B0 0B    JP 0x0BB0  ; → EXT42
  019F:  1A 0A 0A 0A 0A 7F 0B 20 1B 67 11 7F 18 17 05 1B   ; "....... .g......"
  01AF:  47                                                ; "G"
str_OSBORNE1:
  01B0:  0D          DEC C
  01B1:  0A          LD A,(BC)
  01B2:  7F          LD A,A
  01B3:  0B          DEC BC
  01B4:  20 1B       JR NZ,0x01D1
  01B6:  67          LD H,A
  01B7:  01 1B 47    LD BC,0x471B
  01BA:  20 20       JR NZ,0x01DC
  01BC:  20 20       JR NZ,0x01DE
  01BE:  20 20       JR NZ,0x01E0
  01C0:  20 1B       JR NZ,0x01DD
lbl_01C2:
  01C2:  6C          LD L,H
  01C3:  4F          LD C,A
  01C4:  53          LD D,E
  01C5:  42          LD B,D
  01C6:  4F          LD C,A
  01C7:  52          LD D,D
  01C8:  4E          LD C,(HL)
  01C9:  45          LD B,L
  01CA:  20 31       JR NZ,0x01FD
  01CC:  1B          DEC DE
lbl_01CD:
  01CD:  6D          LD L,L
  01CE:  20 20       JR NZ,0x01F0
  01D0:  20 20       JR NZ,0x01F2
  01D2:  20 20       JR NZ,0x01F4  ; → str_REV144
  01D4:  20 20       JR NZ,0x01F6
  01D6:  1B          DEC DE
  01D7:  67          LD H,A
  01D8:  04          INC B
  01D9:  1B          DEC DE
  01DA:  47          LD B,A
  01DB:  0D          DEC C
  01DC:  0A          LD A,(BC)
  01DD:  7F          LD A,A
  01DE:  0B          DEC BC
  01DF:  20 1B       JR NZ,0x01FC
  01E1:  67          LD H,A
  01E2:  01 7F 18    LD BC,0x187F
  01E5:  20 04       JR NZ,0x01EB
  01E7:  1B          DEC DE
  01E8:  47          LD B,A
  01E9:  0D          DEC C
  01EA:  0A          LD A,(BC)
  01EB:  7F          LD A,A
  01EC:  0B          DEC BC
  01ED:  20 1B       JR NZ,0x020A
  01EF:  67          LD H,A
  01F0:  01 1B 47    LD BC,0x471B
  01F3:  1B          DEC DE
str_REV144:
  01F4:  29          ADD HL,HL
  01F5:  20 20       JR NZ,0x0217
  01F7:  52          LD D,D
  01F8:  65          LD H,L
  01F9:  76          HALT
  01FA:  20 31                                             ; " 1"
  01FC:  2E 34       LD L,0x34
  01FE:  34          INC (HL)
  01FF:  20 28       JR NZ,0x0229
  0201:  63          LD H,E
  0202:  29          ADD HL,HL
  0203:  20 31       JR NZ,0x0236
  0205:  39          ADD HL,SP
  0206:  38 33       JR C,0x023B
  0208:  20 4F       JR NZ,0x0259
  020A:  43          LD B,E
  020B:  43          LD B,E
  020C:  20 1B       JR NZ,0x0229
  020E:  28 1B       JR Z,0x022B
  0210:  67          LD H,A
  0211:  04          INC B
  0212:  1B          DEC DE
  0213:  47          LD B,A
  0214:  0D          DEC C
  0215:  0A          LD A,(BC)
  0216:  7F          LD A,A
  0217:  0B          DEC BC
  0218:  20 1B       JR NZ,0x0235
  021A:  67          LD H,A
  021B:  1A          LD A,(DE)
  021C:  7F          LD A,A
  021D:  18 18       JR 0x0237
  021F:  03 1B 47 0D 0A 0A 0A 7F 04                        ; "..G......"
str_INSERT_DISK:
  0228:  20 49       JR NZ,0x0273
  022A:  6E          LD L,(HL)
  022B:  73          LD (HL),E
  022C:  65          LD H,L
  022D:  72          LD (HL),D
  022E:  74          LD (HL),H
  022F:  20 64       JR NZ,0x0295
  0231:  69          LD L,C
  0232:  73          LD (HL),E
  0233:  6B          LD L,E
  0234:  20 69       JR NZ,0x029F
  0236:  6E          LD L,(HL)
  0237:  20 44       JR NZ,0x027D
  0239:  72          LD (HL),D
  023A:  69          LD L,C
  023B:  76          HALT
  023C:  65 20 1B 6C 41 1B                                 ; "e .lA."
str_PRESS_RETURN:
  0242:  6D          LD L,L
  0243:  20 61       JR NZ,0x02A6
  0245:  6E          LD L,(HL)
  0246:  64          LD H,H
  0247:  20 70       JR NZ,0x02B9
  0249:  72          LD (HL),D
  024A:  65          LD H,L
  024B:  73          LD (HL),E
  024C:  73          LD (HL),E
  024D:  20 52       JR NZ,0x02A1
  024F:  45          LD B,L
  0250:  54          LD D,H
  0251:  55          LD D,L
  0252:  52          LD D,D
  0253:  4E          LD C,(HL)
  0254:  AE          XOR (HL)
INT_RST00:
  0255:  CD 15 0C    CALL 0x0C15
  0258:  3E 0A       LD A,0x0A
  025A:  32 15 EF    LD (0xEF15),A
  025D:  CD 0D 0D    CALL 0x0D0D  ; → EXT25
  0260:  CD 15 0C    CALL 0x0C15
  0263:  CD 7C 0C    CALL 0x0C7C  ; → PUNCH
  0266:  28 05       JR Z,0x026D
  0268:  CD B3 00    CALL 0x00B3  ; → BOOT_MSG
  026B:  18 E8       JR 0x0255  ; → INT_RST00
  026D:  AF          XOR A
  026E:  32 15 EF    LD (0xEF15),A
  0271:  21 00 D0    LD HL,0xD000
  0274:  22 0F EF    LD (0xEF0F),HL
  0277:  E5          PUSH HL
  0278:  3E 01       LD A,0x01
  027A:  32 14 EF    LD (0xEF14),A
  027D:  47          LD B,A
  027E:  CD 2F 0C    CALL 0x0C2F  ; → CONIN
  0281:  28 05       JR Z,0x0288
  0283:  CD B3 00    CALL 0x00B3  ; → BOOT_MSG
  0286:  18 F0       JR 0x0278
  0288:  E1          POP HL
  0289:  7E          LD A,(HL)
  028A:  FE C3       CP 0xC3
  028C:  20 DA       JR NZ,0x0268
  028E:  23          INC HL
  028F:  7E          LD A,(HL)
  0290:  FE 5C       CP 0x5C
  0292:  20 D4       JR NZ,0x0268
  0294:  23          INC HL
  0295:  7E          LD A,(HL)
  0296:  D6 03       SUB 0x03
  0298:  2E 00       LD L,0x00
  029A:  67          LD H,A
  029B:  06 3C       LD B,0x3C
  029D:  E5          PUSH HL
  029E:  CD B0 02    CALL 0x02B0
  02A1:  E1          POP HL
  02A2:  AF          XOR A
  02A3:  22 D2 EF    LD (0xEFD2),HL
  02A6:  11 00 16    LD DE,0x1600
  02A9:  19          ADD HL,DE
  02AA:  E9          JP (HL)
INT_RST08:
  02AB:  06 2C       LD B,0x2C
  02AD:  2A D2 EF    LD HL,(0xEFD2)
  02B0:  22 0F EF    LD (0xEF0F),HL
  02B3:  AF          XOR A
  02B4:  32 17 EF    LD (0xEF17),A
  02B7:  32 00 EF    LD (0xEF00),A
  02BA:  3C          INC A
  02BB:  32 14 EF    LD (0xEF14),A
  02BE:  C5          PUSH BC
  02BF:  CD 15 0C    CALL 0x0C15
  02C2:  CD 7C 0C    CALL 0x0C7C  ; → PUNCH
  02C5:  28 05       JR Z,0x02CC
  02C7:  CD B3 00    CALL 0x00B3  ; → BOOT_MSG
  02CA:  18 F3       JR 0x02BF
  02CC:  D1          POP DE
  02CD:  C5          PUSH BC
  02CE:  3A D0 EF    LD A,(0xEFD0)
  02D1:  CB 3F       SRL A
  02D3:  CB 3F       SRL A
  02D5:  E6 03       AND 0x03
  02D7:  28 18       JR Z,0x02F1
  02D9:  47          LD B,A
  02DA:  3E 01       LD A,0x01
  02DC:  CB 27       SLA A
  02DE:  10 FC       DJNZ 0x02DC
  02E0:  47          LD B,A
  02E1:  7A          LD A,D
  02E2:  16 00       LD D,0x00
  02E4:  90          SUB B
  02E5:  08          EX AF,AF'
  02E6:  14          INC D
  02E7:  08          EX AF,AF'
  02E8:  28 07       JR Z,0x02F1
  02EA:  30 F8       JR NC,0x02E4
  02EC:  ED 44       NEG
  02EE:  32 00 EF    LD (0xEF00),A
  02F1:  C1          POP BC
  02F2:  4A          LD C,D
  02F3:  AF          XOR A
  02F4:  32 15 EF    LD (0xEF15),A
  02F7:  79          LD A,C
  02F8:  B7          OR A
  02F9:  20 08       JR NZ,0x0303
  02FB:  3A 00 EF    LD A,(0xEF00)
  02FE:  B7          OR A
  02FF:  28 5B       JR Z,0x035C
  0301:  18 26       JR 0x0329
  0303:  90          SUB B
  0304:  30 02       JR NC,0x0308
  0306:  41          LD B,C
  0307:  AF          XOR A
  0308:  4F          LD C,A
  0309:  3A 00 EF    LD A,(0xEF00)
  030C:  B7          OR A
  030D:  28 07       JR Z,0x0316
  030F:  AF          XOR A
  0310:  B1          OR C
  0311:  20 03       JR NZ,0x0316
  0313:  05          DEC B
  0314:  28 13       JR Z,0x0329
  0316:  CD 2F 0C    CALL 0x0C2F  ; → CONIN
  0319:  28 05       JR Z,0x0320
  031B:  CD B3 00    CALL 0x00B3  ; → BOOT_MSG
  031E:  18 F6       JR 0x0316
  0320:  22 0F EF    LD (0xEF0F),HL
  0323:  3A 15 EF    LD A,(0xEF15)
  0326:  3C          INC A
  0327:  18 CB       JR 0x02F4
  0329:  E5          PUSH HL
  032A:  21 80 EA    LD HL,0xEA80
  032D:  22 0F EF    LD (0xEF0F),HL
  0330:  28 04       JR Z,0x0336
  0332:  21 15 EF    LD HL,0xEF15
  0335:  35          DEC (HL)
  0336:  04          INC B
  0337:  78          LD A,B
  0338:  32 14 EF    LD (0xEF14),A
  033B:  06 01       LD B,0x01
  033D:  CD 2F 0C    CALL 0x0C2F  ; → CONIN
  0340:  28 05       JR Z,0x0347
  0342:  CD B3 00    CALL 0x00B3  ; → BOOT_MSG
  0345:  18 F6       JR 0x033D
  0347:  3A 00 EF    LD A,(0xEF00)
  034A:  47          LD B,A
  034B:  21 00 00    LD HL,0x0000
  034E:  11 80 00    LD DE,0x0080
  0351:  19          ADD HL,DE
  0352:  10 FD       DJNZ 0x0351
  0354:  E5          PUSH HL
  0355:  C1          POP BC
  0356:  21 80 EA    LD HL,0xEA80
  0359:  D1          POP DE
  035A:  ED B0       LDIR
  035C:  21 50 EF    LD HL,0xEF50
  035F:  36 00       LD (HL),0x00
  0361:  01 06 00    LD BC,0x0006
  0364:  11 51 EF    LD DE,0xEF51
  0367:  ED B0       LDIR
  0369:  3E FF       LD A,0xFF
  036B:  32 55 EF    LD (0xEF55),A
  036E:  3E 7F       LD A,0x7F
  0370:  32 6E EF    LD (0xEF6E),A
  0373:  AF          XOR A
  0374:  C9          RET
INT_RST10:
  0375:  3A 59 EF    LD A,(0xEF59)
  0378:  B7          OR A
  0379:  C8          RET Z
  037A:  3A 5E EF    LD A,(0xEF5E)
  037D:  B7          OR A
  037E:  C8          RET Z
  037F:  F6 FF       OR 0xFF
  0381:  C9          RET
INT_RST18:
  0382:  CD 75 03    CALL 0x0375  ; → INT_RST10
  0385:  28 FB       JR Z,0x0382  ; → INT_RST18
  0387:  F3          DI
  0388:  3A 5E EF    LD A,(0xEF5E)
  038B:  4F          LD C,A
  038C:  AF          XOR A
  038D:  32 5E EF    LD (0xEF5E),A
  0390:  79          LD A,C
  0391:  FB          EI
  0392:  C9          RET
  0393:  46 04 63 05 74 04 78 04 66 04 6A 04 6E 04 72 04   ; "F.c.t.x.f.j.n.r."
  03A3:  3D A0 05 53 AA 05 67 F3 05 47 03 06 29 F7 05 28   ; "=..S..g..G..)..("
  03B3:  07 06 6C FB 05 6D 0B 06 1A 2E 05 51 CA 05 57 B1   ; "..l..m.....Q..W."
  03C3:  05 45 10 06 52 10 06 54 99 05 23 8F 05 22 92 05   ; ".E..R..T..#..".."
  03D3:  29 04 0D 4F 05 0A 58 05 08 F1 04 0C 5D 05 0B E8   ; ")..O..X.....]..."
  03E3:  04 07 1E 05 1A 2E 05 1E DA 04 8A 05               ; "............"
INT_RST20:
  03EF:  F5          PUSH AF
  03F0:  C5          PUSH BC
  03F1:  3A 62 EF    LD A,(0xEF62)
  03F4:  E6 E0       AND 0xE0
  03F6:  47          LD B,A
  03F7:  3A EF EF    LD A,(0xEFEF)
  03FA:  E6 1F       AND 0x1F
  03FC:  B0          OR B
  03FD:  4F          LD C,A
  03FE:  CD 8C 00    CALL 0x008C
  0401:  C1          POP BC
  0402:  F1          POP AF
  0403:  E5          PUSH HL
  0404:  D5          PUSH DE
  0405:  C5          PUSH BC
  0406:  2A 5A EF    LD HL,(0xEF5A)
  0409:  3A 60 EF    LD A,(0xEF60)
  040C:  47          LD B,A
  040D:  E6 08       AND 0x08
  040F:  20 23       JR NZ,0x0434
  0411:  79          LD A,C
  0412:  FE 1B       CP 0x1B
  0414:  78          LD A,B
  0415:  28 15       JR Z,0x042C
  0417:  E5          PUSH HL
  0418:  21 93 03    LD HL,0x0393
  041B:  E6 07       AND 0x07
  041D:  87          ADD A,A
  041E:  5F          LD E,A
  041F:  16 00       LD D,0x00
  0421:  19          ADD HL,DE
  0422:  7E          LD A,(HL)
  0423:  23          INC HL
  0424:  66          LD H,(HL)
  0425:  6F          LD L,A
  0426:  E3          EX (SP),HL
  0427:  79          LD A,C
  0428:  C9          RET
  0429:  78 18 EB                                          ; "x.."
  042C:  F6 08       OR 0x08
  042E:  32 60 EF    LD (0xEF60),A
  0431:  C3 8A 05    JP 0x058A
  0434:  CB 60       BIT 4,B
  0436:  20 75       JR NZ,0x04AD
  0438:  A8          XOR B
  0439:  47          LD B,A
  043A:  32 60 EF    LD (0xEF60),A
  043D:  E5          PUSH HL
  043E:  21 A3 03    LD HL,0x03A3
  0441:  1E 10       LD E,0x10
  0443:  79          LD A,C
  0444:  18 15       JR 0x045B
  0446:  FE 20 38 0B F3 D3 02 36 80 D3 03 FB C3 6D 05 E5   ; ". 8....6.....m.."
  0456:  21 D5 03 1E 08                                    ; "!...."
  045B:  BE          CP (HL)
  045C:  23          INC HL
  045D:  28 C3       JR Z,0x0422
  045F:  23          INC HL
  0460:  23          INC HL
  0461:  1D          DEC E
  0462:  20 F7       JR NZ,0x045B
  0464:  18 BC       JR 0x0422
  0466:  FE 20 38 DC F6 80 18 DC FE 20 38 D4 F6 80 FE 20   ; ". 8...... 8.... "
  0476:  38 CE F3 D3 02 36 00 D3 03 FB C3 6D 05            ; "8....6.....m."
  0483:  CB 70       BIT 6,B
  0485:  20 12       JR NZ,0x0499
  0487:  E6 1F       AND 0x1F
  0489:  4F          LD C,A
  048A:  32 EF EF    LD (0xEFEF),A
  048D:  3A 62 EF    LD A,(0xEF62)
  0490:  E6 E0       AND 0xE0
  0492:  B1          OR C
  0493:  4F          LD C,A
  0494:  CD 8C 00    CALL 0x008C
  0497:  18 2E       JR 0x04C7
  0499:  87          ADD A,A
  049A:  C6 EA       ADD A,0xEA
  049C:  E6 FE       AND 0xFE
  049E:  4F          LD C,A
  049F:  3A 61 EF    LD A,(0xEF61)
  04A2:  E6 01       AND 0x01
  04A4:  B1          OR C
  04A5:  4F          LD C,A
  04A6:  CD 7F 00    CALL 0x007F
  04A9:  CB A8       RES 5,B
  04AB:  18 24       JR 0x04D1
  04AD:  CD 05 07    CALL 0x0705
  04B0:  3E E0       LD A,0xE0
  04B2:  81          ADD A,C
  04B3:  CB 68       BIT 5,B
  04B5:  20 CC       JR NZ,0x0483
  04B7:  29          ADD HL,HL
  04B8:  CB 70       BIT 6,B
  04BA:  20 10       JR NZ,0x04CC
  04BC:  67          LD H,A
  04BD:  3A 62 EF    LD A,(0xEF62)
  04C0:  84          ADD A,H
  04C1:  1F          RRA
  04C2:  CB 1D       RR L
  04C4:  F6 F0       OR 0xF0
  04C6:  67          LD H,A
  04C7:  3E 40       LD A,0x40
  04C9:  B0          OR B
  04CA:  18 08       JR 0x04D4
  04CC:  17          RLA
  04CD:  CB 2C       SRA H
  04CF:  1F          RRA
  04D0:  6F          LD L,A
  04D1:  3E 07       LD A,0x07
  04D3:  A0          AND B
  04D4:  32 60 EF    LD (0xEF60),A
  04D7:  C3 82 05    JP 0x0582
  04DA:  CD 05 07 3A 62 EF 1F 2E 00 CB 1D 67 18 30 CD 05   ; "...:b......g.0.."
  04EA:  07 E5 01 80 FF 18 17 CD 05 07 3E 7F A5 28 04 2B   ; "..........>..(.+"
  04FA:  C3 82 05 E5 01 7F FF 09 3A 6C EF 4F 06 00 09 E3   ; "........:l.O...."
  050A:  29 3A 62 EF F6 E0 BC E1 20 04 01 00 0C 09 3E F0   ; "):b..... .....>."
  051A:  B4 67 18 64 3A 62 EF F6 20 4F CD 8C 00 3E 1E 32   ; ".g.d:b.. O...>.2"
  052A:  6B EF 18 5C 21 00 F0 CD 70 06 01 80 0F D5 DD E1   ; "k..\!...p......."
  053A:  CD F1 06 3A 62 EF E6 E0 4F CD 8C 00 AF 32 EF EF   ; "...:b...O....2.."
  054A:  21 00 F0 18 33 CD 05 07 3E 80 A5 6F 18 2A CD 93   ; "!...3...>..o.*.."
  055A:  06 18 25 CD 05 07 7E 18 0A CB 6F 28 06 CB 77 28   ; "..%...~...o(..w("
  056A:  02 E6 9F 77 5D CB BB 3A 6C EF 3D 93 20 09 3E 80   ; "...w]..:l.=. .>."
  057A:  A5 6F CD 96 06 18 01 23                           ; ".o.....#"
  0582:  7E          LD A,(HL)
  0583:  17          RLA
  0584:  3F          CCF
  0585:  1F          RRA
  0586:  77          LD (HL),A
  0587:  22 5A EF    LD (0xEF5A),HL
  058A:  C1          POP BC
  058B:  D1          POP DE
  058C:  E1          POP HL
  058D:  79          LD A,C
  058E:  C9          RET
  058F:  AF 18 02 3E FF 32 59 EF 18 F1 E5 CD 70 06 E1 18   ; "...>.2Y.....p..."
  059F:  E2 3E 07 A0 F6 18 32 60 EF 18 E0 3E 07 A0 F6 38   ; ".>....2`...>...8"
  05AF:  18 F4 E5 CD E3 05 E5 DD E1 23 CD F1 06 36 20 F3   ; ".........#...6 ."
  05BF:  D3 02 2B 36 80 D3 03 FB E1 18 B8 CD 05 07 E5 CD   ; "..+6............"
  05CF:  E3 05 3E 7F B5 6F E5 DD E1 2B CD DD 06 E1 7E 17   ; "..>..o...+....~."
  05DF:  3E 40 18 A1 3E 7F 4D CB B9 91 28 04 4F 06 00 C9   ; ">@..>.M...(.O..."
  05EF:  E1 E1 18 8F 3E 01 18 06 3E 02 18 02 3E 04 B0 32   ; "....>...>...>..2"
  05FF:  60 EF 18 87 3E FE 18 06 3E FD 18 02 3E FB A0 18   ; "`...>...>...>..."
  060F:  EE CD 05 07 3E 80 A5 6F E5 29 3A 62 EF C6 18 94   ; "....>..o.):b...."
  061F:  E6 1F 47 3E 52 B9 78 28 23 84 57 1E 00 CB 1A CB   ; "..G>R.x(#.W....."
  062F:  1B 1B 78 21 80 FF 19 18 06 D5 DD E1 CD DD 06 CD   ; "..x!............"
  063F:  61 06 20 F5 23 CD 70 06 E1 C3 82 05 D1 D5 21 80   ; "a. .#.p.......!."
  064F:  00 19 18 06 D5 DD E1 CD F1 06 CD 61 06 20 F5 EB   ; "...........a. .."
  065F:  18 E3 F5 3E F0 B4 67 3E F0 B2 57 01 80 00 F1 3D   ; "...>..g>..W....="
  066F:  C9 36 20 F3 D3 02 36 80 D3 03 FB 3A 6C EF 3D 5D   ; ".6 ...6....:l.=]"
  067F:  CB BB 93 C8 30 04 3E 80 93 C8 4F 06 00 E5 DD E1   ; "....0.>...O....."
  068F:  DD 23 18 5E CD 05 07 E5 01 80 00 09 30 04 01 00   ; ".#.^........0..."
  069F:  F0 09 E3 29 3A 62 EF C6 17 94 E6 1F 28 02 E1 C9   ; "...):b......(..."
  06AF:  3A 6C EF CB 3D 95 38 F6 E1 E5 3E 80 A5 6F CD 70   ; ":l..=.8...>..o.p"
  06BF:  06 3A 62 EF 47 E6 E0 4F 3E 1F 04 A0 32 EF EF B1   ; ".:b.G..O>...2..."
  06CF:  4F CD 8C 00 E1 C9                                 ; "O....."
EXT21:
  06D5:  F3          DI
  06D6:  D3 02       OUT (0x02),A
  06D8:  70          LD (HL),B
  06D9:  D3 03       OUT (0x03),A
  06DB:  FB          EI
  06DC:  C9          RET
EXT19:
  06DD:  DD E5       PUSH IX
  06DF:  D1          POP DE
  06E0:  C5          PUSH BC
  06E1:  D5          PUSH DE
  06E2:  E5          PUSH HL
  06E3:  ED B8       LDDR
  06E5:  E1          POP HL
  06E6:  D1          POP DE
  06E7:  C1          POP BC
  06E8:  F3          DI
  06E9:  D3 02       OUT (0x02),A
  06EB:  ED B8       LDDR
  06ED:  D3 03       OUT (0x03),A
  06EF:  FB          EI
  06F0:  C9          RET
EXT20:
  06F1:  DD E5       PUSH IX
  06F3:  D1          POP DE
  06F4:  C5          PUSH BC
  06F5:  D5          PUSH DE
  06F6:  E5          PUSH HL
  06F7:  ED B0       LDIR
  06F9:  E1          POP HL
  06FA:  D1          POP DE
  06FB:  C1          POP BC
  06FC:  F3          DI
  06FD:  D3 02       OUT (0x02),A
  06FF:  ED B0       LDIR
  0701:  D3 03       OUT (0x03),A
  0703:  FB          EI
  0704:  C9          RET
  0705:  7E          LD A,(HL)
  0706:  17          RLA
  0707:  3F          CCF
  0708:  1F          RRA
  0709:  77          LD (HL),A
  070A:  C9          RET
  070B:  F3 ED 73 6F EF 31 99 EF F5 C5 D5 E5 DD E5 FD E5   ; "..so.1.........."
  071B:  21 6B EF AF B6 28 03 35 20 0D 3A 62 EF CB 6F 28   ; "!k...(.5 .:b..o("
  072B:  06 E6 DF 4F CD 8C 00 2B 7E B7 28 04 35 CC 20 0F   ; "...O...+~.(.5. ."
  073B:  2A CC EF 23 22 CC EF 3A 59 EF B7 C4 61 07 3A 00   ; "*..#"..:Y...a.:."
  074B:  2C 3A 08 EF B7 C2 99 00 FD E1 DD E1 E1 D1 C1 F1   ; ",:.............."
  075B:  ED 7B 6F EF FB C9 CD 99 07 21 D4 EF 06 03 3A 5E   ; ".{o......!....:^"
  076B:  EF B7 C0 7E CB 7F 28 21 CD F5 07 20 04 36 00 18   ; "...~..(!... .6.."
  077B:  18 E5 23 35 20 12 E3 7E CB 77 CB F6 E3 36 18 28   ; "..#5 ..~.w...6.("
  078B:  02 36 06 E6 3F CD 1C 08 E1 23 23 10 D1 C9 2E FF   ; ".6..?....##....."
  079B:  CD 13 08 C8 2E 81 CD 13 08 E6 E3 06 07 28 43 C5   ; ".............(C."
  07AB:  5F 3E 07 90 17 17 17 57 0E 00 CB 3B 30 2E 7A 81   ; "_>.....W...;0.z."
  07BB:  C5 4F D5 E5 06 03 21 D4 EF 11 00 00 7E CB 7F 28   ; ".O....!.....~..("
  07CB:  07 E6 3F B9 28 13 18 02 5D 54 23 23 10 EE 7A B7   ; "..?.(...]T##..z."
  07DB:  28 07 EB 71 CB FE 23 36 01 E1 D1 C1 0C AF BB 20   ; "(..q..#6....... "
  07EB:  C9 C1 CB 25 CD 13 08 10 B4 C9 E5 F5 1F 1F 1F CD   ; "...%............"
  07FB:  09 08 F1 D5 CD 09 08 E1 CD 13 08 A3 E1 C9 1E 01   ; "................"
  080B:  E6 07 C8 CB 23 3D 18 FA 26 22 7D ED 4F 7E EE FF   ; "....#=..&"}.O~.."
  081B:  C9 5F 16 00 21 E7 08 19 7E FE 21 38 1F F5 2E 01   ; "._..!...~.!8...."
  082B:  CD 13 08 F5 2E 80 CD 13 08 E6 08 5F F1 B3 5F F1   ; "..........._.._."
  083B:  CB 53 20 2E CB 63 20 14 CB 5B 20 04 32 5E EF C9   ; ".S ..c ..[ .2^.."
  084B:  FE 61 38 F8 FE 80 30 F4 EE 20 18 F0 FE 61 30 F4   ; ".a8...0.. ...a0."
  085B:  FE 5B 38 06 20 F2 3E 5D 18 E2 5F 21 F8 08 19 7E   ; ".[8. .>].._!...~"
  086B:  18 DA FE 8D 28 33 FE 8B 28 33 FE 8A 28 40 FE 8C   ; "....(3..(3..(@.."
  087B:  28 40 FE 5B 28 50 CB 63 28 08 FE 2F 20 04 3E 7F   ; "(@.[(P.c(../ .>."
  088B:  18 BA FE 40 38 08 FE 7B 30 B2 E6 1F 18 AE FE 2C   ; "...@8..{0......,"
  089B:  38 AA 21 0B 09 5F 19 18 C6 0E 02 18 02 0E FE 3A   ; "8.!.._.........:"
  08AB:  61 EF 81 4F CD 7F 00 D1 E1 36 03 E5 D5 C9 0E 01   ; "a..O.....6......"
  08BB:  18 02 0E FF 21 62 EF 7E 81 E6 1F 4F 7E E6 E0 B1   ; "....!b.~...O~..."
  08CB:  4F CD 8C 00 18 E1 3A 61 EF E6 01 F6 EA 4F CD 7F   ; "O.....:a.....O.."
  08DB:  00 3A 62 EF E6 E0 4F 3A EF EF 18 E3 1B 09 7F 7F   ; ".:b...O:........"
  08EB:  7F 0D                                             ; ".."

; ══════════════════════════════════════════
; KEYBOARD SCAN TABLES
; ══════════════════════════════════════════
tbl_KEYMAP_LOWER:
  08ED:  27          DAA
  08EE:  5B          LD E,E
  08EF:  31 32 33    LD SP,0x3332
  08F2:  34          INC (HL)
  08F3:  35          DEC (HL)
  08F4:  36 37       LD (HL),0x37
  08F6:  38 71       JR C,0x0969
  08F8:  77          LD (HL),A
  08F9:  65          LD H,L
  08FA:  72          LD (HL),D
  08FB:  74          LD (HL),H
  08FC:  79          LD A,C
  08FD:  75          LD (HL),L
  08FE:  69          LD L,C
  08FF:  61          LD H,C
  0900:  73          LD (HL),E
  0901:  64          LD H,H
  0902:  66          LD H,(HL)
  0903:  67          LD H,A
  0904:  68          LD L,B
  0905:  6A          LD L,D
  0906:  6B          LD L,E
  0907:  7A          LD A,D
  0908:  78          LD A,B
  0909:  63          LD H,E
  090A:  76          HALT
  090B:  62 6E 6D 2C 8A 8D                                 ; "bnm,.."
tbl_KEYMAP_NUMPAD:
  0911:  30 20       JR NC,0x0933
  0913:  2E 70       LD L,0x70
  0915:  6F          LD L,A
  0916:  39          ADD HL,SP
  0917:  8B          ADC A,E
  0918:  8C          ADC A,H
tbl_KEYMAP_SHIFT:
  0919:  2D          DEC L
  091A:  2F          CPL
  091B:  3B          DEC SP
  091C:  5C          LD E,H
  091D:  6C          LD L,H
  091E:  3D          DEC A
  091F:  22 00 00    LD (0x0000),HL
  0922:  00          NOP
  0923:  00          NOP
tbl_KEYMAP_SPECIAL:
  0924:  3C          INC A
  0925:  5F          LD E,A
  0926:  3E 3F       LD A,0x3F
  0928:  29          ADD HL,HL
  0929:  21 40 23    LD HL,0x2340
  092C:  24          INC H
  092D:  25          DEC H
  092E:  5E          LD E,(HL)
  092F:  26 2A       LD H,0x2A
  0931:  28 00       JR Z,0x0933
  0933:  3A 00 2B    LD A,(0x2B00)
  0936:  00          NOP
  0937:  7B          LD A,E
  0938:  1F          RRA
  0939:  7D          LD A,L
  093A:  7E          LD A,(HL)
  093B:  80          ADD A,B
  093C:  81          ADD A,C
  093D:  82          ADD A,D
  093E:  83          ADD A,E
  093F:  84          ADD A,H
  0940:  85          ADD A,L
  0941:  86          ADD A,(HL)
  0942:  87          ADD A,A
  0943:  88          ADC A,B
  0944:  89          ADC A,C
  0945:  00          NOP
  0946:  00          NOP
  0947:  00          NOP
  0948:  60          LD H,B

; ══════════════════════════════════════════
; DISK I/O  (SETSEC / SETDMA / READ / WRITE)
; ══════════════════════════════════════════
SETSEC:
  0949:  F5          PUSH AF
  094A:  E5          PUSH HL
  094B:  CB 41       BIT 0,C
  094D:  28 2B       JR Z,0x097A
  094F:  21 01 29    LD HL,0x2901
  0952:  36 3A       LD (HL),0x3A
  0954:  3E FF       LD A,0xFF
  0956:  32 00 29    LD (0x2900),A
  0959:  36 3E       LD (HL),0x3E
  095B:  AF          XOR A
  095C:  32 00 29    LD (0x2900),A
  095F:  21 03 29    LD HL,0x2903
  0962:  36 30       LD (HL),0x30
  0964:  3E 3F       LD A,0x3F
  0966:  32 02 29    LD (0x2902),A
  0969:  36 34       LD (HL),0x34
  096B:  3E 02       LD A,0x02
  096D:  32 02 29    LD (0x2902),A
  0970:  3E 19       LD A,0x19
  0972:  3D          DEC A
  0973:  20 FD       JR NZ,0x0972
  0975:  3E 36       LD A,0x36
  0977:  32 01 29    LD (0x2901),A
  097A:  CB 51       BIT 2,C
  097C:  28 0B       JR Z,0x0989
  097E:  3E 34       LD A,0x34
  0980:  CB 49       BIT 1,C
  0982:  28 02       JR Z,0x0986
  0984:  3E 3C       LD A,0x3C
  0986:  32 03 29    LD (0x2903),A
  0989:  E1          POP HL
  098A:  F1          POP AF
  098B:  C9          RET
SETDMA:
  098C:  E5          PUSH HL
  098D:  3A 00 29    LD A,(0x2900)
  0990:  21 02 29    LD HL,0x2902
  0993:  CB 8E       RES 1,(HL)
  0995:  CB CE       SET 1,(HL)
  0997:  3A 01 29    LD A,(0x2901)
  099A:  E6 80       AND 0x80
  099C:  07          RLCA
  099D:  E1          POP HL
  099E:  C9          RET
READ:
  099F:  F5          PUSH AF
  09A0:  3E 02       LD A,0x02
  09A2:  32 02 29    LD (0x2902),A
  09A5:  AF          XOR A
  09A6:  32 00 29    LD (0x2900),A
  09A9:  F1          POP AF
  09AA:  C9          RET
WRITE:
  09AB:  E5          PUSH HL
  09AC:  21 02 29    LD HL,0x2902
  09AF:  CB 41       BIT 0,C
  09B1:  20 22       JR NZ,0x09D5
  09B3:  36 07       LD (HL),0x07
  09B5:  3A 03 29    LD A,(0x2903)
  09B8:  CB 97       RES 2,A
  09BA:  32 03 29    LD (0x2903),A
  09BD:  36 D7       LD (HL),0xD7
  09BF:  CB D7       SET 2,A
  09C1:  32 03 29    LD (0x2903),A
  09C4:  36 85       LD (HL),0x85
  09C6:  3E 19       LD A,0x19
  09C8:  CB 6E       BIT 5,(HL)
  09CA:  28 07       JR Z,0x09D3
  09CC:  3D          DEC A
  09CD:  20 F9       JR NZ,0x09C8
  09CF:  3E 81       LD A,0x81
  09D1:  18 16       JR 0x09E9
  09D3:  36 C5       LD (HL),0xC5
  09D5:  CB E6       SET 4,(HL)
  09D7:  3A 03 29    LD A,(0x2903)
  09DA:  CB 97       RES 2,A
  09DC:  32 03 29    LD (0x2903),A
  09DF:  36 3F       LD (HL),0x3F
  09E1:  CB D7       SET 2,A
  09E3:  32 03 29    LD (0x2903),A
  09E6:  36 12       LD (HL),0x12
  09E8:  AF          XOR A
  09E9:  E1          POP HL
  09EA:  C9          RET
LISTST:
  09EB:  E5          PUSH HL
  09EC:  21 02 29    LD HL,0x2902
  09EF:  CB E6       SET 4,(HL)
  09F1:  CB 46       BIT 0,(HL)
  09F3:  28 25       JR Z,0x0A1A
  09F5:  36 17       LD (HL),0x17
  09F7:  3A 03 29    LD A,(0x2903)
  09FA:  CB 97       RES 2,A
  09FC:  32 03 29    LD (0x2903),A
  09FF:  36 3F       LD (HL),0x3F
  0A01:  CB D7       SET 2,A
  0A03:  32 03 29    LD (0x2903),A
  0A06:  AF          XOR A
  0A07:  32 00 29    LD (0x2900),A
  0A0A:  36 12       LD (HL),0x12
  0A0C:  18 0C       JR 0x0A1A
SECTRAN:
  0A0E:  E5          PUSH HL
  0A0F:  21 02 29    LD HL,0x2902
  0A12:  CB A6       RES 4,(HL)
  0A14:  CB 40       BIT 0,B
  0A16:  28 02       JR Z,0x0A1A
  0A18:  CB DE       SET 3,(HL)
  0A1A:  CB 6E       BIT 5,(HL)
  0A1C:  20 1B       JR NZ,0x0A39
  0A1E:  79          LD A,C
  0A1F:  32 00 29    LD (0x2900),A
  0A22:  3E 0A       LD A,0x0A
  0A24:  CB 7E       BIT 7,(HL)
  0A26:  28 07       JR Z,0x0A2F
  0A28:  3D          DEC A
  0A29:  20 F9       JR NZ,0x0A24
  0A2B:  3E 82       LD A,0x82
  0A2D:  18 1F       JR 0x0A4E
  0A2F:  CB 76       BIT 6,(HL)
  0A31:  20 04       JR NZ,0x0A37
  0A33:  3E 81       LD A,0x81
  0A35:  18 17       JR 0x0A4E
  0A37:  CB EE       SET 5,(HL)
  0A39:  3E FF       LD A,0xFF
  0A3B:  CB 76       BIT 6,(HL)
  0A3D:  28 07       JR Z,0x0A46
  0A3F:  3D          DEC A
  0A40:  20 F9       JR NZ,0x0A3B
  0A42:  3E 84       LD A,0x84
  0A44:  18 08       JR 0x0A4E
  0A46:  CB AE       RES 5,(HL)
  0A48:  CB 9E       RES 3,(HL)
  0A4A:  AF          XOR A
  0A4B:  32 00 29    LD (0x2900),A
  0A4E:  E1          POP HL
  0A4F:  C9          RET
EXT17:
  0A50:  D5          PUSH DE
  0A51:  EB          EX DE,HL
  0A52:  21 02 29    LD HL,0x2902
  0A55:  CB 46       BIT 0,(HL)
  0A57:  20 1A       JR NZ,0x0A73
  0A59:  36 17       LD (HL),0x17
  0A5B:  3A 03 29    LD A,(0x2903)
  0A5E:  CB 97       RES 2,A
  0A60:  32 03 29    LD (0x2903),A
  0A63:  36 D7       LD (HL),0xD7
  0A65:  CB D7       SET 2,A
  0A67:  32 03 29    LD (0x2903),A
  0A6A:  3E FF       LD A,0xFF
  0A6C:  32 00 29    LD (0x2900),A
  0A6F:  36 55       LD (HL),0x55
  0A71:  36 45       LD (HL),0x45
  0A73:  CB 76       BIT 6,(HL)
  0A75:  28 20       JR Z,0x0A97
  0A77:  CB BE       RES 7,(HL)
  0A79:  3E 0A       LD A,0x0A
  0A7B:  CB 6E       BIT 5,(HL)
  0A7D:  20 08       JR NZ,0x0A87
  0A7F:  3D          DEC A
  0A80:  20 F9       JR NZ,0x0A7B
  0A82:  11 82 00    LD DE,0x0082
  0A85:  18 21       JR 0x0AA8
  0A87:  CB FE       SET 7,(HL)
  0A89:  3A 00 29    LD A,(0x2900)
  0A8C:  57          LD D,A
  0A8D:  1E 00       LD E,0x00
  0A8F:  CB 5E       BIT 3,(HL)
  0A91:  28 02       JR Z,0x0A95
  0A93:  1E 01       LD E,0x01
  0A95:  CB B6       RES 6,(HL)
  0A97:  3E FF       LD A,0xFF
  0A99:  CB 6E       BIT 5,(HL)
  0A9B:  28 09       JR Z,0x0AA6
  0A9D:  3D          DEC A
  0A9E:  20 F9       JR NZ,0x0A99
  0AA0:  CB D3       SET 2,E
  0AA2:  CB FB       SET 7,E
  0AA4:  18 02       JR 0x0AA8
  0AA6:  CB F6       SET 6,(HL)
  0AA8:  EB          EX DE,HL
  0AA9:  7C          LD A,H
  0AAA:  D1          POP DE
  0AAB:  C9          RET
EXT18:
  0AAC:  E5          PUSH HL
  0AAD:  21 00 29    LD HL,0x2900
  0AB0:  3E 1B       LD A,0x1B
  0AB2:  32 02 29    LD (0x2902),A
  0AB5:  36 FF       LD (HL),0xFF
  0AB7:  7E          LD A,(HL)
  0AB8:  36 00       LD (HL),0x00
  0ABA:  21 02 29    LD HL,0x2902
  0ABD:  36 12       LD (HL),0x12
  0ABF:  E1          POP HL
  0AC0:  C9          RET
EXT36:
  0AC1:  F6 FF       OR 0xFF
  0AC3:  C9          RET
EXT35:
  0AC4:  3A DC EF    LD A,(0xEFDC)
  0AC7:  B7          OR A
  0AC8:  28 03       JR Z,0x0ACD
  0ACA:  F6 FF       OR 0xFF
  0ACC:  C9          RET
  0ACD:  3A DB EF    LD A,(0xEFDB)
  0AD0:  C6 40       ADD A,0x40
  0AD2:  4F          LD C,A
  0AD3:  CD EB 09    CALL 0x09EB  ; → LISTST
  0AD6:  B7          OR A
  0AD7:  20 F4       JR NZ,0x0ACD
  0AD9:  CD 50 0A    CALL 0x0A50  ; → EXT17
  0ADC:  CB 7D       BIT 7,L
  0ADE:  28 01       JR Z,0x0AE1
  0AE0:  AF          XOR A
  0AE1:  32 DC EF    LD (0xEFDC),A
  0AE4:  0E 5F       LD C,0x5F
  0AE6:  CD EB 09    CALL 0x09EB  ; → LISTST
  0AE9:  B7          OR A
  0AEA:  20 F8       JR NZ,0x0AE4
  0AEC:  3A DC EF    LD A,(0xEFDC)
  0AEF:  B7          OR A
  0AF0:  C8          RET Z
  0AF1:  F6 FF       OR 0xFF
  0AF3:  C9          RET
EXT37:
  0AF4:  CD C4 0A    CALL 0x0AC4  ; → EXT35
  0AF7:  28 FB       JR Z,0x0AF4  ; → EXT37
  0AF9:  21 DC EF    LD HL,0xEFDC
  0AFC:  7E          LD A,(HL)
  0AFD:  36 00       LD (HL),0x00
  0AFF:  C9          RET
EXT38:
  0B00:  C5          PUSH BC
  0B01:  3A DB EF    LD A,(0xEFDB)
  0B04:  C6 20       ADD A,0x20
  0B06:  4F          LD C,A
  0B07:  CD EB 09    CALL 0x09EB  ; → LISTST
  0B0A:  B7          OR A
  0B0B:  20 F4       JR NZ,0x0B01
  0B0D:  C1          POP BC
  0B0E:  06 00       LD B,0x00
  0B10:  C5          PUSH BC
  0B11:  CD 0E 0A    CALL 0x0A0E  ; → SECTRAN
  0B14:  C1          POP BC
  0B15:  B7          OR A
  0B16:  20 F8       JR NZ,0x0B10
  0B18:  0E 3F       LD C,0x3F
  0B1A:  CD EB 09    CALL 0x09EB  ; → LISTST
  0B1D:  B7          OR A
  0B1E:  20 F8       JR NZ,0x0B18
  0B20:  C9          RET
  0B21:  3A DE EF    LD A,(0xEFDE)
  0B24:  FE 01       CP 0x01
  0B26:  C8          RET Z
  0B27:  3E 2A       LD A,0x2A
  0B29:  32 01 29    LD (0x2901),A
  0B2C:  3E FF       LD A,0xFF
  0B2E:  32 00 29    LD (0x2900),A
  0B31:  3E 2E       LD A,0x2E
  0B33:  32 01 29    LD (0x2901),A
  0B36:  3E 00       LD A,0x00
  0B38:  32 03 29    LD (0x2903),A
  0B3B:  3E BF       LD A,0xBF
  0B3D:  32 02 29    LD (0x2902),A
  0B40:  3E 04       LD A,0x04
  0B42:  32 03 29    LD (0x2903),A
  0B45:  3E 02       LD A,0x02
  0B47:  32 02 29    LD (0x2902),A
  0B4A:  3E 01       LD A,0x01
  0B4C:  32 DE EF    LD (0xEFDE),A
  0B4F:  C9          RET
  0B50:  3A DE EF    LD A,(0xEFDE)
  0B53:  FE 02       CP 0x02
  0B55:  C8          RET Z
  0B56:  3E 2A       LD A,0x2A
  0B58:  32 01 29    LD (0x2901),A
  0B5B:  3E 00       LD A,0x00
  0B5D:  32 00 29    LD (0x2900),A
  0B60:  3E 2E       LD A,0x2E
  0B62:  32 01 29    LD (0x2901),A
  0B65:  3E 00       LD A,0x00
  0B67:  32 03 29    LD (0x2903),A
  0B6A:  3E BF       LD A,0xBF
  0B6C:  32 02 29    LD (0x2902),A
  0B6F:  3E 04       LD A,0x04
  0B71:  32 03 29    LD (0x2903),A
  0B74:  3E 0B       LD A,0x0B
  0B76:  32 02 29    LD (0x2902),A
  0B79:  3E 02       LD A,0x02
  0B7B:  32 DE EF    LD (0xEFDE),A
  0B7E:  C9          RET
EXT40:
  0B7F:  CD 21 0B    CALL 0x0B21
  0B82:  3A 02 29    LD A,(0x2902)
  0B85:  E6 40       AND 0x40
  0B87:  C8          RET Z
  0B88:  F6 FF       OR 0xFF
  0B8A:  C9          RET
EXT39:
  0B8B:  CD 50 0B    CALL 0x0B50
  0B8E:  3A DD EF    LD A,(0xEFDD)
  0B91:  E6 80       AND 0x80
  0B93:  20 09       JR NZ,0x0B9E
  0B95:  3A 01 29    LD A,(0x2901)
  0B98:  32 DD EF    LD (0xEFDD),A
  0B9B:  E6 80       AND 0x80
  0B9D:  C8          RET Z
  0B9E:  F6 FF       OR 0xFF
  0BA0:  C9          RET
EXT41:
  0BA1:  CD 8B 0B    CALL 0x0B8B  ; → EXT39
  0BA4:  28 FB       JR Z,0x0BA1  ; → EXT41
  0BA6:  AF          XOR A
  0BA7:  32 DD EF    LD (0xEFDD),A
  0BAA:  3A 00 29    LD A,(0x2900)
  0BAD:  2F          CPL
  0BAE:  4F          LD C,A
  0BAF:  C9          RET
EXT42:
  0BB0:  CD 7F 0B    CALL 0x0B7F  ; → EXT40
  0BB3:  28 FB       JR Z,0x0BB0  ; → EXT42
  0BB5:  79          LD A,C
  0BB6:  2F          CPL
  0BB7:  32 00 29    LD (0x2900),A
  0BBA:  3E 22       LD A,0x22
  0BBC:  32 02 29    LD (0x2902),A
  0BBF:  3E 02       LD A,0x02
  0BC1:  32 02 29    LD (0x2902),A
  0BC4:  C9          RET

; ══════════════════════════════════════════
; SETTRK / LIST / LISTST / EXT routines
; ══════════════════════════════════════════
SETTRK:
  0BC5:  3E 57       LD A,0x57
  0BC7:  32 00 2A    LD (0x2A00),A
  0BCA:  79          LD A,C
  0BCB:  32 C1 EF    LD (0xEFC1),A
  0BCE:  32 00 2A    LD (0x2A00),A
  0BD1:  C9          RET
  0BD2:  CD FB 0B E6 01 28 F9 21 DA EF CB 86 3A 01 2A 4F   ; ".....(.!....:.*O"
  0BE2:  C9                                                ; "."
LIST:
  0BE3:  CD FB 0B    CALL 0x0BFB  ; → EXT33
  0BE6:  E6 02       AND 0x02
  0BE8:  C8          RET Z
  0BE9:  F6 FF       OR 0xFF
  0BEB:  C9          RET
INT_RST28:
  0BEC:  CD E3 0B    CALL 0x0BE3  ; → LIST
  0BEF:  28 FB       JR Z,0x0BEC  ; → INT_RST28
  0BF1:  79          LD A,C
  0BF2:  32 01 2A    LD (0x2A01),A
  0BF5:  21 DA EF    LD HL,0xEFDA
  0BF8:  CB 8E       RES 1,(HL)
  0BFA:  C9          RET
EXT33:
  0BFB:  C5          PUSH BC
  0BFC:  3A 01 2C    LD A,(0x2C01)
  0BFF:  0F          RRCA
  0C00:  E6 20       AND 0x20
  0C02:  4F          LD C,A
  0C03:  3A 00 2A    LD A,(0x2A00)
  0C06:  E6 DF       AND 0xDF
  0C08:  B1          OR C
  0C09:  4F          LD C,A
  0C0A:  3A DA EF    LD A,(0xEFDA)
  0C0D:  E6 03       AND 0x03
  0C0F:  B1          OR C
  0C10:  32 DA EF    LD (0xEFDA),A
  0C13:  C1          POP BC
  0C14:  C9          RET
  0C15:  3E 0A       LD A,0x0A
  0C17:  32 05 EF    LD (0xEF05),A
  0C1A:  CD 8A 0E    CALL 0x0E8A  ; → EXT32
  0C1D:  38 05       JR C,0x0C24
  0C1F:  CD EB 0C    CALL 0x0CEB  ; → EXT24
  0C22:  30 09       JR NC,0x0C2D
  0C24:  3A 05 EF    LD A,(0xEF05)
  0C27:  3D          DEC A
  0C28:  20 ED       JR NZ,0x0C17
  0C2A:  3C          INC A
  0C2B:  37          SCF
  0C2C:  C9          RET
  0C2D:  AF          XOR A
  0C2E:  C9          RET

; ══════════════════════════════════════════
; CONSOLE  (CONIN / CONOUT / PUNCH / CONST)
; ══════════════════════════════════════════
CONIN:
  0C2F:  3E 80       LD A,0x80
  0C31:  32 D1 EF    LD (0xEFD1),A
  0C34:  18 05       JR 0x0C3B
CONOUT:
  0C36:  3E A0       LD A,0xA0
  0C38:  32 D1 EF    LD (0xEFD1),A
  0C3B:  ED 43 CA EF  LD (0xEFCA),BC
  0C3F:  3E 0A       LD A,0x0A
  0C41:  32 05 EF    LD (0xEF05),A
  0C44:  CD 8A 0E    CALL 0x0E8A  ; → EXT32
  0C47:  28 05       JR Z,0x0C4E
  0C49:  CD BE 0D    CALL 0x0DBE  ; → CONST
  0C4C:  38 20       JR C,0x0C6E
  0C4E:  CD 0D 0D    CALL 0x0D0D  ; → EXT25
  0C51:  38 1B       JR C,0x0C6E
  0C53:  ED 4B CA EF  LD BC,(0xEFCA)
  0C57:  CD 55 0D    CALL 0x0D55
  0C5A:  30 17       JR NC,0x0C73
  0C5C:  21 05 EF    LD HL,0xEF05
  0C5F:  35          DEC (HL)
  0C60:  28 0C       JR Z,0x0C6E
  0C62:  7E          LD A,(HL)
  0C63:  FE 09       CP 0x09
  0C65:  20 DD       JR NZ,0x0C44
  0C67:  CD BE 0D    CALL 0x0DBE  ; → CONST
  0C6A:  38 02       JR C,0x0C6E
  0C6C:  18 D6       JR 0x0C44
  0C6E:  3E 01       LD A,0x01
  0C70:  B7          OR A
  0C71:  18 01       JR 0x0C74
  0C73:  AF          XOR A
  0C74:  32 05 EF    LD (0xEF05),A
  0C77:  ED 4B CA EF  LD BC,(0xEFCA)
  0C7B:  C9          RET
PUNCH:
  0C7C:  3E 0A       LD A,0x0A
  0C7E:  32 05 EF    LD (0xEF05),A
  0C81:  06 02       LD B,0x02
  0C83:  C5          PUSH BC
  0C84:  CD 8A 0E    CALL 0x0E8A  ; → EXT32
  0C87:  CD BE 0D    CALL 0x0DBE  ; → CONST
  0C8A:  C1          POP BC
  0C8B:  30 17       JR NC,0x0CA4
  0C8D:  3A D0 EF    LD A,(0xEFD0)
  0C90:  EE 01       XOR 0x01
  0C92:  32 D0 EF    LD (0xEFD0),A
  0C95:  10 EC       DJNZ 0x0C83
  0C97:  21 05 EF    LD HL,0xEF05
  0C9A:  35          DEC (HL)
  0C9B:  28 43       JR Z,0x0CE0
  0C9D:  CD EB 0C    CALL 0x0CEB  ; → EXT24
  0CA0:  38 3E       JR C,0x0CE0
  0CA2:  18 DD       JR 0x0C81
  0CA4:  3A 0C EF    LD A,(0xEF0C)
  0CA7:  E6 03       AND 0x03
  0CA9:  CB 27       SLA A
  0CAB:  CB 27       SLA A
  0CAD:  47          LD B,A
  0CAE:  3A D0 EF    LD A,(0xEFD0)
  0CB1:  E6 F3       AND 0xF3
  0CB3:  B0          OR B
  0CB4:  32 D0 EF    LD (0xEFD0),A
  0CB7:  3A 0B EF    LD A,(0xEF0B)
  0CBA:  57          LD D,A
  0CBB:  3E 03       LD A,0x03
  0CBD:  32 05 EF    LD (0xEF05),A
  0CC0:  D5          PUSH DE
  0CC1:  CD BE 0D    CALL 0x0DBE  ; → CONST
  0CC4:  D1          POP DE
  0CC5:  38 11       JR C,0x0CD8
  0CC7:  3A 0B EF    LD A,(0xEF0B)
  0CCA:  47          LD B,A
  0CCB:  7A          LD A,D
  0CCC:  90          SUB B
  0CCD:  28 F1       JR Z,0x0CC0
  0CCF:  30 03       JR NC,0x0CD4
  0CD1:  50          LD D,B
  0CD2:  18 EC       JR 0x0CC0
  0CD4:  3C          INC A
  0CD5:  47          LD B,A
  0CD6:  AF          XOR A
  0CD7:  C9          RET
  0CD8:  16 00       LD D,0x00
  0CDA:  3A 05 EF    LD A,(0xEF05)
  0CDD:  3D          DEC A
  0CDE:  20 DD       JR NZ,0x0CBD
  0CE0:  3E 01       LD A,0x01
  0CE2:  B7          OR A
  0CE3:  C9          RET
EXT34:
  0CE4:  3A 15 EF    LD A,(0xEF15)
  0CE7:  32 01 21    LD (0x2101),A
  0CEA:  C9          RET
EXT24:
  0CEB:  3A 13 EF    LD A,(0xEF13)
  0CEE:  E6 07       AND 0x07
  0CF0:  CD 61 0E    CALL 0x0E61
  0CF3:  D8          RET C
  0CF4:  CD D2 0E    CALL 0x0ED2
  0CF7:  D8          RET C
  0CF8:  3A 00 21    LD A,(0x2100)
  0CFB:  CB 57       BIT 2,A
  0CFD:  28 0C       JR Z,0x0D0B
  0CFF:  3A 13 EF    LD A,(0xEF13)
  0D02:  E6 04       AND 0x04
  0D04:  C8          RET Z
  0D05:  3A 00 21    LD A,(0x2100)
  0D08:  E6 18       AND 0x18
  0D0A:  C8          RET Z
  0D0B:  37          SCF
  0D0C:  C9          RET

; ══════════════════════════════════════════
; Osborne EXTENSION ENTRIES (EXT25–EXT42)
; ══════════════════════════════════════════
EXT25:
  0D0D:  21 01 21    LD HL,0x2101
  0D10:  3A 15 EF    LD A,(0xEF15)
  0D13:  BE          CP (HL)
  0D14:  C8          RET Z
  0D15:  32 03 21    LD (0x2103),A
  0D18:  06 10       LD B,0x10
  0D1A:  18 0C       JR 0x0D28
EXT26:
  0D1C:  06 20       LD B,0x20
  0D1E:  18 08       JR 0x0D28
EXT27:
  0D20:  06 40       LD B,0x40
  0D22:  18 04       JR 0x0D28
EXT28:
  0D24:  06 60       LD B,0x60
  0D26:  18 00       JR 0x0D28
  0D28:  3A 13 EF    LD A,(0xEF13)
  0D2B:  E6 17       AND 0x17
  0D2D:  B0          OR B
  0D2E:  CD 61 0E    CALL 0x0E61
  0D31:  D8          RET C
  0D32:  CD D2 0E    CALL 0x0ED2
  0D35:  D8          RET C
  0D36:  3E 14       LD A,0x14
  0D38:  CD D5 00    CALL 0x00D5
  0D3B:  3A 13 EF    LD A,(0xEF13)
  0D3E:  E6 04       AND 0x04
  0D40:  C8          RET Z
  0D41:  3A 00 21    LD A,(0x2100)
  0D44:  E6 18       AND 0x18
  0D46:  C8          RET Z
  0D47:  37          SCF
  0D48:  C9          RET

; ══════════════════════════════════════════
; BOOT routine
; ══════════════════════════════════════════
BOOT:
  0D49:  3E 80       LD A,0x80
  0D4B:  32 D1 EF    LD (0xEFD1),A
  0D4E:  18 05       JR 0x0D55
WBOOT:
  0D50:  3E A0       LD A,0xA0
  0D52:  32 D1 EF    LD (0xEFD1),A
  0D55:  3A 14 EF    LD A,(0xEF14)
  0D58:  32 02 21    LD (0x2102),A
  0D5B:  C5          PUSH BC
  0D5C:  21 80 00    LD HL,0x0080
  0D5F:  3A D0 EF    LD A,(0xEFD0)
  0D62:  CB 3F       SRL A
  0D64:  CB 3F       SRL A
  0D66:  E6 03       AND 0x03
  0D68:  B7          OR A
  0D69:  28 04       JR Z,0x0D6F
  0D6B:  47          LD B,A
  0D6C:  29          ADD HL,HL
  0D6D:  10 FD       DJNZ 0x0D6C
  0D6F:  EB          EX DE,HL
  0D70:  C1          POP BC
  0D71:  C5          PUSH BC
  0D72:  78          LD A,B
  0D73:  0E 00       LD C,0x00
  0D75:  FE 02       CP 0x02
  0D77:  38 02       JR C,0x0D7B
  0D79:  0E 10       LD C,0x10
  0D7B:  3A D1 EF    LD A,(0xEFD1)
  0D7E:  B1          OR C
  0D7F:  21 00 00    LD HL,0x0000
  0D82:  19          ADD HL,DE
  0D83:  10 FD       DJNZ 0x0D82
  0D85:  E5          PUSH HL
  0D86:  F3          DI
  0D87:  CD 61 0E    CALL 0x0E61
  0D8A:  30 04       JR NC,0x0D90
  0D8C:  D1          POP DE
  0D8D:  D1          POP DE
  0D8E:  FB          EI
  0D8F:  C9          RET
  0D90:  C1          POP BC
  0D91:  2A 0F EF    LD HL,(0xEF0F)
  0D94:  11 A3 0D    LD DE,0x0DA3
  0D97:  D5          PUSH DE
  0D98:  3A D1 EF    LD A,(0xEFD1)
  0D9B:  FE 80       CP 0x80
  0D9D:  CA F4 0E    JP Z,0x0EF4  ; → EXT23
  0DA0:  C3 0A 0F    JP 0x0F0A  ; → EXT22
  0DA3:  C1 1A CB 47 28 0E 11 B4 0D D5 05 CA D2 0E C3 4F   ; "...G(..........O"
  0DB3:  0E 3A 00 21 E6 5C 28 01 37 FB C9                  ; ".:.!.\(.7.."
CONST:
  0DBE:  3E C0       LD A,0xC0
  0DC0:  F3          DI
  0DC1:  CD 61 0E    CALL 0x0E61
  0DC4:  38 3C       JR C,0x0E02
  0DC6:  01 05 00    LD BC,0x0005
  0DC9:  21 09 EF    LD HL,0xEF09
  0DCC:  11 0B 11    LD DE,0x110B
  0DCF:  3A 00 21    LD A,(0x2100)
  0DD2:  1F          RRA
  0DD3:  1F          RRA
  0DD4:  DA E4 0D    JP C,0x0DE4
  0DD7:  1B          DEC DE
  0DD8:  7A          LD A,D
  0DD9:  B3          OR E
  0DDA:  C2 CF 0D    JP NZ,0x0DCF
  0DDD:  CD 4F 0E    CALL 0x0E4F  ; → EXT29
  0DE0:  3E FF       LD A,0xFF
  0DE2:  18 1D       JR 0x0E01
  0DE4:  3A 03 21    LD A,(0x2103)
  0DE7:  77          LD (HL),A
  0DE8:  23          INC HL
  0DE9:  CD F4 0E    CALL 0x0EF4  ; → EXT23
  0DEC:  CD D2 0E    CALL 0x0ED2
  0DEF:  38 11       JR C,0x0E02
  0DF1:  3A 00 21    LD A,(0x2100)
  0DF4:  E6 1C       AND 0x1C
  0DF6:  20 09       JR NZ,0x0E01
  0DF8:  3A 02 21    LD A,(0x2102)
  0DFB:  32 01 21    LD (0x2101),A
  0DFE:  AF          XOR A
  0DFF:  18 01       JR 0x0E02
  0E01:  37          SCF
  0E02:  FB          EI
  0E03:  C9          RET

; ══════════════════════════════════════════
; BANK SELECT / MEMORY MAP helpers
; ══════════════════════════════════════════
EXT30:
  0E04:  3E E0       LD A,0xE0
  0E06:  F3          DI
  0E07:  CD 61 0E    CALL 0x0E61
  0E0A:  38 0C       JR C,0x0E18
  0E0C:  01 FF FF    LD BC,0xFFFF
  0E0F:  2A 0F EF    LD HL,(0xEF0F)
  0E12:  CD F4 0E    CALL 0x0EF4  ; → EXT23
  0E15:  FB          EI
  0E16:  AF          XOR A
  0E17:  C9          RET
  0E18:  FB          EI
  0E19:  C9          RET
EXT31:
  0E1A:  3A D0 EF    LD A,(0xEFD0)
  0E1D:  16 4E       LD D,0x4E
  0E1F:  0F          RRCA
  0E20:  30 02       JR NC,0x0E24
  0E22:  16 FF       LD D,0xFF
  0E24:  3E F0       LD A,0xF0
  0E26:  F3          DI
  0E27:  D5          PUSH DE
  0E28:  C5          PUSH BC
  0E29:  CD 61 0E    CALL 0x0E61
  0E2C:  C1          POP BC
  0E2D:  D1          POP DE
  0E2E:  38 1C       JR C,0x0E4C
  0E30:  D5          PUSH DE
  0E31:  2A 0F EF    LD HL,(0xEF0F)
  0E34:  CD 0A 0F    CALL 0x0F0A  ; → EXT22
  0E37:  C1          POP BC
  0E38:  21 03 21    LD HL,0x2103
  0E3B:  1A          LD A,(DE)
  0E3C:  1F          RRA
  0E3D:  30 06       JR NC,0x0E45
  0E3F:  1F          RRA
  0E40:  30 F9       JR NC,0x0E3B
  0E42:  70          LD (HL),B
  0E43:  18 F6       JR 0x0E3B
  0E45:  3A 00 21    LD A,(0x2100)
  0E48:  E6 44       AND 0x44
  0E4A:  28 01       JR Z,0x0E4D
  0E4C:  37          SCF
  0E4D:  FB          EI
  0E4E:  C9          RET
EXT29:
  0E4F:  F5          PUSH AF
  0E50:  C5          PUSH BC
  0E51:  3E D0       LD A,0xD0
  0E53:  32 00 21    LD (0x2100),A
  0E56:  B7          OR A
  0E57:  06 07       LD B,0x07
  0E59:  10 FE       DJNZ 0x0E59
  0E5B:  CD D2 0E    CALL 0x0ED2
  0E5E:  C1          POP BC
  0E5F:  F1          POP AF
  0E60:  C9          RET
  0E61:  21 00 21    LD HL,0x2100
  0E64:  CB 46       BIT 0,(HL)
  0E66:  28 03       JR Z,0x0E6B
  0E68:  CD 4F 0E    CALL 0x0E4F  ; → EXT29
  0E6B:  77          LD (HL),A
  0E6C:  3A D0 EF    LD A,(0xEFD0)
  0E6F:  06 05       LD B,0x05
  0E71:  0F          RRCA
  0E72:  D2 78 0E    JP NC,0x0E78
  0E75:  AF          XOR A
  0E76:  06 0D       LD B,0x0D
  0E78:  10 FE       DJNZ 0x0E78
  0E7A:  3E FF       LD A,0xFF
  0E7C:  47          LD B,A
  0E7D:  CB 46       BIT 0,(HL)
  0E7F:  20 04       JR NZ,0x0E85
  0E81:  10 FA       DJNZ 0x0E7D
  0E83:  37          SCF
  0E84:  C9          RET
  0E85:  32 6A EF    LD (0xEF6A),A
  0E88:  AF          XOR A
  0E89:  C9          RET
EXT32:
  0E8A:  CD C0 0E    CALL 0x0EC0
  0E8D:  F3          DI
  0E8E:  3A 17 EF    LD A,(0xEF17)
  0E91:  21 C7 EF    LD HL,0xEFC7
  0E94:  AE          XOR (HL)
  0E95:  E6 01       AND 0x01
  0E97:  FE 01       CP 0x01
  0E99:  20 02       JR NZ,0x0E9D
  0E9B:  3E 40       LD A,0x40
  0E9D:  C6 40       ADD A,0x40
  0E9F:  4F          LD C,A
  0EA0:  3A 62 EF    LD A,(0xEF62)
  0EA3:  47          LD B,A
  0EA4:  E6 C0       AND 0xC0
  0EA6:  B9          CP C
  0EA7:  28 10       JR Z,0x0EB9
  0EA9:  CD E9 0E    CALL 0x0EE9
  0EAC:  3E FA       LD A,0xFA
  0EAE:  CD D5 00    CALL 0x00D5
  0EB1:  3E FA       LD A,0xFA
  0EB3:  CD D5 00    CALL 0x00D5
  0EB6:  3E 01       LD A,0x01
  0EB8:  B7          OR A
  0EB9:  21 6A EF    LD HL,0xEF6A
  0EBC:  36 FF       LD (HL),0xFF
  0EBE:  FB          EI
  0EBF:  C9          RET
  0EC0:  3A 61 EF    LD A,(0xEF61)
  0EC3:  E6 FE       AND 0xFE
  0EC5:  4F          LD C,A
  0EC6:  3A D0 EF    LD A,(0xEFD0)
  0EC9:  0F          RRCA
  0ECA:  30 02       JR NC,0x0ECE
  0ECC:  CB C1       SET 0,C
  0ECE:  CD 7F 00    CALL 0x007F
  0ED1:  C9          RET
  0ED2:  01 00 00    LD BC,0x0000
  0ED5:  3A 00 21    LD A,(0x2100)
  0ED8:  CB 47       BIT 0,A
  0EDA:  28 0C       JR Z,0x0EE8
  0EDC:  E3          EX (SP),HL
  0EDD:  E3          EX (SP),HL
  0EDE:  E3          EX (SP),HL
  0EDF:  E3          EX (SP),HL
  0EE0:  0B          DEC BC
  0EE1:  78          LD A,B
  0EE2:  B1          OR C
  0EE3:  20 F0       JR NZ,0x0ED5
  0EE5:  3E FF       LD A,0xFF
  0EE7:  37          SCF
  0EE8:  C9          RET
  0EE9:  3A 62 EF    LD A,(0xEF62)
  0EEC:  E6 3F       AND 0x3F
  0EEE:  B1          OR C
  0EEF:  4F          LD C,A
  0EF0:  CD 8C 00    CALL 0x008C
  0EF3:  C9          RET
EXT23:
  0EF4:  11 00 21    LD DE,0x2100
  0EF7:  1A          LD A,(DE)
  0EF8:  1F          RRA
  0EF9:  D0          RET NC
  0EFA:  1F          RRA
  0EFB:  D2 F7 0E    JP NC,0x0EF7
  0EFE:  3A 03 21    LD A,(0x2103)
  0F01:  77          LD (HL),A
  0F02:  23          INC HL
  0F03:  0B          DEC BC
  0F04:  78          LD A,B
  0F05:  B1          OR C
  0F06:  C2 F7 0E    JP NZ,0x0EF7
  0F09:  C9          RET
EXT22:
  0F0A:  11 00 21    LD DE,0x2100
  0F0D:  1A          LD A,(DE)
  0F0E:  1F          RRA
  0F0F:  D0          RET NC
  0F10:  1F          RRA
  0F11:  D2 0D 0F    JP NC,0x0F0D
  0F14:  7E          LD A,(HL)
  0F15:  32 03 21    LD (0x2103),A
  0F18:  23          INC HL
  0F19:  0B          DEC BC
  0F1A:  78          LD A,B
  0F1B:  B1          OR C
  0F1C:  C2 0D 0F    JP NZ,0x0F0D
  0F1F:  C9          RET
  0F20:  3A 62 EF E6 1F 4F C3 8C 00                        ; ":b...O..."

; ══════════════════════════════════════════
; SELDSK — Select Disk
; ══════════════════════════════════════════
SELDSK:
  0F29:  ED 43 0F EF  LD (0xEF0F),BC
  0F2D:  CD 8A 0E    CALL 0x0E8A  ; → EXT32
  0F30:  38 31       JR C,0x0F63
  0F32:  21 15 EF    LD HL,0xEF15
  0F35:  3A 01 21    LD A,(0x2101)
  0F38:  BE          CP (HL)
  0F39:  28 17       JR Z,0x0F52
  0F3B:  3A 13 EF    LD A,(0xEF13)
  0F3E:  F6 10       OR 0x10
  0F40:  32 13 EF    LD (0xEF13),A
  0F43:  CD 20 0D    CALL 0x0D20  ; → EXT27
  0F46:  F5          PUSH AF
  0F47:  3A 13 EF    LD A,(0xEF13)
  0F4A:  E6 03       AND 0x03
  0F4C:  32 13 EF    LD (0xEF13),A
  0F4F:  F1          POP AF
  0F50:  38 11       JR C,0x0F63
  0F52:  2A 0F EF    LD HL,(0xEF0F)
  0F55:  4E          LD C,(HL)
  0F56:  23          INC HL
  0F57:  46          LD B,(HL)
  0F58:  23          INC HL
  0F59:  22 0F EF    LD (0xEF0F),HL
  0F5C:  CD 1A 0E    CALL 0x0E1A  ; → EXT31
  0F5F:  38 02       JR C,0x0F63
  0F61:  AF          XOR A
  0F62:  C9          RET
  0F63:  3E FF       LD A,0xFF
  0F65:  B7          OR A
  0F66:  C9          RET
  0F67:  C3 00 00    JP 0x0000  ; → RESET
  0F6A:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0F7A:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0F8A:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0F9A:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0FAA:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0FBA:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0FCA:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0FDA:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0FEA:  FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF FF   ; "................"
  0FFA:  FF FF FF FF FF 00                                 ; "......"
```
