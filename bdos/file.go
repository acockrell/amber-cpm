package bdos

// File operation stubs — Phase 4 implementation.
// All return 0xFF (error) so programs fail gracefully rather than panicking.

type searchCtx struct {
	driveIdx int
	user     int
	pattern  FCB
	entries  []int // directory entry indices that matched
	pos      int
}

func (b *BDOS) fnOpenFile()         { b.setReturnByte(0xFF) }
func (b *BDOS) fnCloseFile()        { b.setReturnByte(0xFF) }
func (b *BDOS) fnSearchFirst()      { b.setReturnByte(0xFF) }
func (b *BDOS) fnSearchNext()       { b.setReturnByte(0xFF) }
func (b *BDOS) fnDeleteFile()       { b.setReturnByte(0xFF) }
func (b *BDOS) fnReadSequential()   { b.setReturnByte(0xFF) }
func (b *BDOS) fnWriteSequential()  { b.setReturnByte(0xFF) }
func (b *BDOS) fnMakeFile()         { b.setReturnByte(0xFF) }
func (b *BDOS) fnRenameFile()       { b.setReturnByte(0xFF) }
func (b *BDOS) fnSetFileAttribs()   { b.setReturnByte(0xFF) }
func (b *BDOS) fnReadRandom()       { b.setReturnByte(0xFF) }
func (b *BDOS) fnWriteRandom()      { b.setReturnByte(0xFF) }
func (b *BDOS) fnComputeFileSize()  {}
func (b *BDOS) fnSetRandomRecord()  {}
func (b *BDOS) fnFreeBlocks()       { b.setReturnByte(0) }
func (b *BDOS) fnParseFilename()    { b.setReturnWord(0xFFFF) }
func (b *BDOS) fnSetExceptionHandler() {}
