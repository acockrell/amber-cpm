# CP/M 3.0 Roadmap & Implementation Completeness

This document tracks the current status of the `amber-cpm` project relative to the full CP/M 3.0 (CP/M Plus) specification.

## Overview
Amber is a **High-Level Implementation (HLE)** of the CP/M 3.0 API. It implements the OS layers in Go rather than loading a native `BDOS.SYS` or `BIOS.SPR`.

## Status Summary

### Core Components
| Feature | Status | Notes |
| :--- | :--- | :--- |
| **Z80 CPU** | **Complete** | Passes all 67 ZEXALL tests, including undocumented flags. |
| **BDOS 2.2 API** | **Complete** | All standard file and console calls (0–40) are implemented in Go. |
| **BDOS 3.0 API** | **Partial** | Fn 49 (SCB), 50/100 (Date/Time), and 60 (Multi-Sector) are active. |
| **Banked Memory** | **Partial** | Z80 core supports banking; BIOS `MOVE`/`XMOVE` logic needs full verification. |
| **Disk Support** | **Complete** | Native support for `.imd`, `.td0`, and HostFS mapping. |

### Missing or Stubbed Features

#### 1. Banked Memory Management (`XMOVE` / `MOVE`)
A "full" CP/M 3.0 implementation requires the BIOS to handle extended moves across banks. While the Z80 core supports banking, the BIOS handlers must be rigorously wired to a multi-bank memory model to support a true "Banked BDOS" environment.

#### 2. Resident System Processes (RSX)
CP/M 3 supports Resident System Extensions that sit between the TPA and BDOS. Because Amber traps BDOS calls at `0x0005` in Go, it may bypass native RSXs that attempt to intercept these calls.

#### 3. Physical Buffering & Hashed Directories
Real CP/M 3.0 uses directory hashing and physical sector buffering for performance. Amber relies on the host OS and Go's filesystem logic, which is faster but deviates from the expected internal state sometimes queried via the SCB.

#### 4. Password Protection & Metadata
*   **Passwords:** BDOS functions 101/102 are currently stubs.
*   **Timestamps:** CP/M 3.0 directory-entry timestamps (Creation/Access) are not yet persisted to disk images.

#### 5. Character I/O Redirection
The CP/M 3 Logical-to-Physical device mapping (IOBYTE, etc.) is largely bypassed in favor of direct terminal I/O in Go.

## Implementation Roadmap & Approach Suggestions

To move from a functional emulator to a system-complete CP/M host, the following architectural approaches are recommended:

### 1. Unified Memory Interface (Banked vs. Flat)
Transition to a tiered memory interface to handle the complexity of CP/M 3 banked memory vs. CP/M 2.2 flat memory.
*   **Implementation:** Define a `Memory` interface. Implement `SimpleMemory` (64KB) and `BankedMemory` (Multi-bank with common area).
*   **Common Area:** CP/M 3 requires a "Common" region (usually top of memory) that is mapped into all banks. The `BankedMemory` struct should handle this mirroring automatically during `Write` calls to those addresses.

### 2. CP/M 3 Metadata Persistence
Extend the `disk` package to support writing CP/M 3 directory metadata.
*   **Implementation:** When closing a file in `BDOS`, if in 3.0 mode, identify the associated `0x21` status directory entry.
*   **Logic:** CP/M 3 packs three sets of timestamps into one `0x21` entry (for three preceding extents). The filesystem logic must handle the "1-to-3" mapping between file extents and timestamp slots.

### 3. Logical-to-Physical I/O Redirection
Implement the CP/M `IOBYTE` (0x0003) logic to support device redirection.
*   **Implementation:** Create a `CharacterRouter` in Go. Instead of BDOS calling `os.Stdout` directly, it should pass characters to the router.
*   **Routing:** 
    *   `CON:` → Terminal UI or Log file.
    *   `LST:` → Virtual printer file (`printer.txt`).
    *   `AUX:` → Network socket or null device.

### 4. High-Level Integration Testing (Z80-in-the-Loop)
Establish a suite of "Binary Integration Tests" to verify the HLE layers.
*   **Implementation:** Create a test runner that loads a minimal Z80 `.COM` stub into the emulator, executes it, and captures the BDOS output.
*   **Verification:** Use this to verify that functions like `ParseFilename` (Fn 105) or `SearchFirst` (Fn 17) behave exactly as expected by real Z80 binaries.

### 5. Surgical BIOS Traps for `MOVE` / `XMOVE`
Optimize cross-bank memory operations by keeping them in Go.
*   **Implementation:** Continue using `OUT` traps for BIOS Function 21 (`MOVE`) and 22 (`XMOVE`). 
*   **Performance:** By performing the memory copy in Go (`copy(dst, src)`), the emulator avoids the massive overhead of the Z80 performing bank-switching per-byte in a manual copy loop.
