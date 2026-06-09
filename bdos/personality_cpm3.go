package bdos

// NewCPM3 returns the CP/M 3 BDOS dispatch table.
//
// Inherits the CP/M 2.2 core (fns 0–37, 40), retasks fns 7 and 8 from
// Get/Set IOBYTE to the auxiliary input/output status queries, and adds
// the CP/M 3 extension surface: drive locking, multi-sector I/O, the
// SCB, date stamps, password protection, RSX support, the parser, etc.
//
// Function numbers follow
// reference/cpm-3/cpm3_programmers_guide.pdf §3 + Appendix E. See
// docs/bdos-cpm3.md for the full reference.
//
// Unimplemented CP/M 3 fns are left as nil so Dispatch returns the
// sentinel — period software treats that as "feature not supported"
// rather than getting unrelated handler output.
func NewCPM3() *Personality {
	p := &Personality{
		Version: 0x31,
		Name:    "CP/M 3",
	}

	// Console group — same as 2.2 except fn 7 and 8 (see retasking below).
	p.Table[0] = (*BDOS).fnSysReset
	p.Table[1] = (*BDOS).fnConsoleInput
	p.Table[2] = (*BDOS).fnConsoleOutput
	p.Table[3] = (*BDOS).fnAuxInput
	p.Table[4] = (*BDOS).fnAuxOutput
	p.Table[5] = (*BDOS).fnPrinterOutput
	p.Table[6] = (*BDOS).fnDirectConsoleIO
	p.Table[7] = (*BDOS).fnAuxInputStatus  // 3.0 retasks fn 7
	p.Table[8] = (*BDOS).fnAuxOutputStatus // 3.0 retasks fn 8
	p.Table[9] = (*BDOS).fnPrintString
	p.Table[10] = (*BDOS).fnReadConsoleBuffer
	p.Table[11] = (*BDOS).fnGetConsoleStatus
	p.Table[12] = (*BDOS).fnReturnVersion

	// Disk management — identical to 2.2.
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

	// File ops — identical to 2.2.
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

	// CP/M 3 extensions.
	p.Table[38] = (*BDOS).fnAccessDrive
	p.Table[39] = (*BDOS).fnFreeDrive
	p.Table[41] = (*BDOS).fnTestAndWriteRecord
	p.Table[42] = (*BDOS).fnLockRecord
	p.Table[43] = (*BDOS).fnUnlockRecord
	p.Table[44] = (*BDOS).fnSetMultiSectorCount
	p.Table[45] = (*BDOS).fnSetBDOSErrorMode
	p.Table[46] = (*BDOS).fnGetDiskFreeSpace
	p.Table[47] = (*BDOS).fnChainToProgram
	p.Table[48] = (*BDOS).fnFlushBuffers
	p.Table[49] = (*BDOS).fnSCB
	// 50 (Direct BIOS Calls), 59 (Load Overlay), 60 (Call RSX) deliberately
	// left nil — these require banked-call plumbing that amber doesn't yet
	// implement. Sentinel makes period software detect "not supported".
	p.Table[98] = (*BDOS).fnFreeBlocks
	p.Table[99] = (*BDOS).fnTruncateFile
	p.Table[100] = (*BDOS).fnSetDirectoryLabel
	p.Table[101] = (*BDOS).fnReturnDirectoryLabelData
	p.Table[102] = (*BDOS).fnReadFileDateStamps
	p.Table[103] = (*BDOS).fnWriteFileXFCB
	p.Table[104] = (*BDOS).fnSetDateTime
	p.Table[105] = (*BDOS).fnGetDateTime
	p.Table[106] = (*BDOS).fnSetDefaultPassword
	p.Table[107] = (*BDOS).fnReturnSerialNumber
	p.Table[108] = (*BDOS).fnGetSetProgramReturnCode
	p.Table[109] = (*BDOS).fnGetSetConsoleMode
	p.Table[110] = (*BDOS).fnGetSetOutputDelimiter
	p.Table[111] = (*BDOS).fnPrintBlock
	p.Table[112] = (*BDOS).fnListBlock
	p.Table[152] = (*BDOS).fnParseFilename

	return p
}
