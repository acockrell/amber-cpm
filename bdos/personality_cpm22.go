package bdos

// NewCPM22 returns the CP/M 2.2 BDOS dispatch table.
//
// Implements fns 0–37 and fn 40 per
// reference/cpm-2.2/cpm_22_operating_system_manual.pdf §5.2. Fns 38, 39,
// and ≥41 are CP/M 3 extensions — leaving their table slots nil makes
// Dispatch return the "not available" sentinel automatically.
//
// See docs/bdos-cpm22.md for the full function reference.
func NewCPM22() *Personality {
	p := &Personality{
		Version: 0x22,
		Name:    "CP/M 2.2",
	}

	// Console group (fns 0–12).
	p.Table[0] = (*BDOS).fnSysReset
	p.Table[1] = (*BDOS).fnConsoleInput
	p.Table[2] = (*BDOS).fnConsoleOutput
	p.Table[3] = (*BDOS).fnAuxInput
	p.Table[4] = (*BDOS).fnAuxOutput
	p.Table[5] = (*BDOS).fnPrinterOutput
	p.Table[6] = (*BDOS).fnDirectConsoleIO
	p.Table[7] = (*BDOS).fnGetIOByte // 2.2: Get IOBYTE (3.0 retasks to Aux In Status)
	p.Table[8] = (*BDOS).fnSetIOByte // 2.2: Set IOBYTE (3.0 retasks to Aux Out Status)
	p.Table[9] = (*BDOS).fnPrintString
	p.Table[10] = (*BDOS).fnReadConsoleBuffer
	p.Table[11] = (*BDOS).fnGetConsoleStatus
	p.Table[12] = (*BDOS).fnReturnVersion

	// Disk management (fns 13, 14, 24–32, 37).
	p.Table[13] = (*BDOS).fnResetDisk
	p.Table[14] = (*BDOS).fnSelectDisk
	p.Table[24] = (*BDOS).fnReturnLoginVector
	p.Table[25] = (*BDOS).fnReturnCurrentDisk
	p.Table[26] = (*BDOS).fnSetDMAAddress
	p.Table[27] = (*BDOS).fnGetAllocationInfo
	p.Table[28] = (*BDOS).fnWriteProtectDisk
	p.Table[29] = (*BDOS).fnGetROVector
	p.Table[31] = (*BDOS).fnGetDiskParams
	p.Table[32] = (*BDOS).fnSetGetUserCode
	p.Table[37] = (*BDOS).fnResetDrive

	// File ops (fns 15–23, 30, 33–36, 40).
	p.Table[15] = (*BDOS).fnOpenFile
	p.Table[16] = (*BDOS).fnCloseFile
	p.Table[17] = (*BDOS).fnSearchFirst
	p.Table[18] = (*BDOS).fnSearchNext
	p.Table[19] = (*BDOS).fnDeleteFile
	p.Table[20] = (*BDOS).fnReadSequential
	p.Table[21] = (*BDOS).fnWriteSequential
	p.Table[22] = (*BDOS).fnMakeFile
	p.Table[23] = (*BDOS).fnRenameFile
	p.Table[30] = (*BDOS).fnSetFileAttribs
	p.Table[33] = (*BDOS).fnReadRandom
	p.Table[34] = (*BDOS).fnWriteRandom
	p.Table[35] = (*BDOS).fnComputeFileSize
	p.Table[36] = (*BDOS).fnSetRandomRecord
	p.Table[40] = (*BDOS).fnWriteRandomZeroFill

	return p
}
