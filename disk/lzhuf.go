package disk

// LZHUF decoder for TeleDisk "advanced compression" (lowercase "td" signature).
// Port of Haruhiko Okumura's 1988 reference implementation, which Sydex used
// for TeleDisk and which Dave Dunfield's td0notes.txt identifies as the
// canonical compressor.
//
// Algorithm: LZSS with adaptive Huffman over a 314-symbol alphabet (256
// literal bytes + 58 match-length symbols), plus a static prefix code for
// the high 6 bits of match positions.

import "errors"

const (
	lzN         = 4096                       // ring buffer size
	lzF         = 60                         // lookahead buffer size
	lzThreshold = 2                          // minimum match length encoded as 0
	lzNChar     = 256 - lzThreshold + lzF    // 314 symbols
	lzT         = lzNChar*2 - 1              // 627 tree nodes
	lzR         = lzT - 1                    // root index
	lzMaxFreq   = 0x8000                     // freq rescale threshold
)

// Static position-code tables, generated from the run-length spec below.
// p_len[i] = number of bits in the prefix code for high-6-bit position i.
// d_code[b] / d_len[b] = (symbol, code length) for the next 8 bits of input.
var (
	lzPLen  [64]byte
	lzPCode [64]byte
	lzDCode [256]byte
	lzDLen  [256]byte
)

func init() {
	// Length distribution: 1×3, 3×4, 8×5, 12×6, 24×7, 16×8.
	runs := []struct{ count, length int }{
		{1, 3}, {3, 4}, {8, 5}, {12, 6}, {24, 7}, {16, 8},
	}
	i := 0
	for _, r := range runs {
		for j := 0; j < r.count; j++ {
			lzPLen[i] = byte(r.length)
			i++
		}
	}
	// Canonical Huffman: codes assigned in order, left-aligned in 8 bits.
	var code byte
	for sym := 0; sym < 64; sym++ {
		lzPCode[sym] = code
		code += 1 << (8 - lzPLen[sym])
	}
	// 8-bit decode lookup: each symbol claims 2^(8-len) consecutive entries.
	for sym := 0; sym < 64; sym++ {
		fill := 1 << (8 - lzPLen[sym])
		for k := 0; k < fill; k++ {
			lzDCode[int(lzPCode[sym])+k] = byte(sym)
			lzDLen[int(lzPCode[sym])+k] = lzPLen[sym]
		}
	}
}

// lzhufDecoder holds adaptive Huffman state plus an MSB-first bit reader.
type lzhufDecoder struct {
	src    []byte
	srcPos int

	bitBuf uint32
	bitLen uint

	freq [lzT + 1]uint16
	prnt [lzT + lzNChar]uint16
	son  [lzT]uint16
}

// getBit returns the next bit (0 or 1), or -1 at end of input.
func (d *lzhufDecoder) getBit() int {
	for d.bitLen < 1 {
		if d.srcPos >= len(d.src) {
			return -1
		}
		d.bitBuf = (d.bitBuf << 8) | uint32(d.src[d.srcPos])
		d.srcPos++
		d.bitLen += 8
	}
	d.bitLen--
	return int((d.bitBuf >> d.bitLen) & 1)
}

// getByte returns the next 8 bits (without consuming them all the way —
// callers DecodePosition style use partial consumption). Returns -1 at EOF.
func (d *lzhufDecoder) getByte() int {
	for d.bitLen < 8 {
		if d.srcPos >= len(d.src) {
			if d.bitLen == 0 {
				return -1
			}
			// pad with zeros
			d.bitBuf <<= 8
			d.bitLen += 8
			break
		}
		d.bitBuf = (d.bitBuf << 8) | uint32(d.src[d.srcPos])
		d.srcPos++
		d.bitLen += 8
	}
	d.bitLen -= 8
	return int((d.bitBuf >> d.bitLen) & 0xFF)
}

// startHuff initializes the adaptive tree with all 314 symbols at frequency 1.
func (d *lzhufDecoder) startHuff() {
	for i := uint16(0); i < lzNChar; i++ {
		d.freq[i] = 1
		d.son[i] = i + lzT
		d.prnt[i+lzT] = i
	}
	i, j := uint16(0), uint16(lzNChar)
	for j <= lzR {
		d.freq[j] = d.freq[i] + d.freq[i+1]
		d.son[j] = i
		d.prnt[i] = j
		d.prnt[i+1] = j
		i += 2
		j++
	}
	d.freq[lzT] = 0xFFFF
	d.prnt[lzR] = 0
}

// reconst rescales frequencies (halving, round up) when freq[R] hits MAX_FREQ,
// then rebuilds the tree to preserve Huffman ordering.
func (d *lzhufDecoder) reconst() {
	// Collect leaves (son >= T), halve frequencies.
	j := 0
	for i := 0; i < lzT; i++ {
		if d.son[i] >= lzT {
			d.freq[j] = (d.freq[i] + 1) / 2
			d.son[j] = d.son[i]
			j++
		}
	}
	// Rebuild internal nodes.
	for i, j := 0, lzNChar; j < lzT; i, j = i+2, j+1 {
		k := i + 1
		f := d.freq[i] + d.freq[k]
		d.freq[j] = f
		k = j - 1
		// Insertion-sort the new internal-node frequency back into place.
		for f < d.freq[k] {
			k--
		}
		k++
		for l := j; l > k; l-- {
			d.freq[l] = d.freq[l-1]
			d.son[l] = d.son[l-1]
		}
		d.freq[k] = f
		d.son[k] = uint16(i)
	}
	// Repair parent pointers.
	for i := 0; i < lzT; i++ {
		k := d.son[i]
		if k >= lzT {
			d.prnt[k] = uint16(i)
		} else {
			d.prnt[k] = uint16(i)
			d.prnt[k+1] = uint16(i)
		}
	}
}

// update increments the frequency of leaf c and rebalances upwards.
func (d *lzhufDecoder) update(c uint16) {
	if d.freq[lzR] == lzMaxFreq {
		d.reconst()
	}
	c = d.prnt[c+lzT]
	for {
		d.freq[c]++
		f := d.freq[c]
		// Swap with adjacent node if needed to keep freq ordering.
		l := c + 1
		if l < lzT && f > d.freq[l] {
			for l+1 < lzT && f > d.freq[l+1] {
				l++
			}
			d.freq[c] = d.freq[l]
			d.freq[l] = f
			b := d.son[c]
			d.son[c] = d.son[l]
			d.son[l] = b
			if d.son[c] < lzT {
				d.prnt[d.son[c]] = c
				d.prnt[d.son[c]+1] = c
			} else {
				d.prnt[d.son[c]] = c
			}
			if d.son[l] < lzT {
				d.prnt[d.son[l]] = l
				d.prnt[d.son[l]+1] = l
			} else {
				d.prnt[d.son[l]] = l
			}
			c = l
		}
		if c == lzR {
			return
		}
		c = d.prnt[c]
	}
}

// decodeChar returns the next symbol in 0..N_CHAR-1, or -1 at EOF.
func (d *lzhufDecoder) decodeChar() int {
	c := d.son[lzR]
	for c < lzT {
		b := d.getBit()
		if b < 0 {
			return -1
		}
		c = d.son[c+uint16(b)]
	}
	c -= lzT
	d.update(c)
	return int(c)
}

// decodePosition returns the 12-bit match position, or -1 at EOF.
func (d *lzhufDecoder) decodePosition() int {
	// Peek 8 bits to index lzDCode; consume lzDLen[i] of them; read 6 more raw.
	i := d.getByte()
	if i < 0 {
		return -1
	}
	highCode := int(lzDCode[i])
	codeLen := int(lzDLen[i])
	// getByte consumed 8 bits but the prefix code only occupies codeLen of
	// them. The lower 8-codeLen bits of `i` are still sitting in bitBuf
	// below the valid window — un-consume them by raising bitLen.
	d.bitLen += uint(8 - codeLen)

	// Read 6 more raw bits for low-6 of position.
	low := 0
	for k := 0; k < 6; k++ {
		b := d.getBit()
		if b < 0 {
			return -1
		}
		low = (low << 1) | b
	}
	return (highCode << 6) | low
}

// decompressLZHUF decompresses an LZSS-Huffman stream.
// Returns decompressed bytes. expected is a soft cap to bound output if the
// bitstream never cleanly terminates; pass 0 for "until EOF".
func decompressLZHUF(src []byte, expected int) ([]byte, error) {
	d := &lzhufDecoder{src: src}
	d.startHuff()

	ring := make([]byte, lzN)
	for i := range ring {
		ring[i] = 0x20 // Okumura's preset: lookahead buffer filled with spaces
	}
	rp := lzN - lzF

	var out []byte
	cap := expected
	if cap == 0 {
		cap = 1 << 24 // 16MB safety cap
	}

	for len(out) < cap {
		c := d.decodeChar()
		if c < 0 {
			break
		}
		if c < 256 {
			out = append(out, byte(c))
			ring[rp&(lzN-1)] = byte(c)
			rp++
			continue
		}
		// Match: length = c - 255 + THRESHOLD - 1 = c - 256 + THRESHOLD + 1
		matchLen := c - 255 + lzThreshold
		pos := d.decodePosition()
		if pos < 0 {
			break
		}
		matchStart := (rp - pos - 1) & (lzN - 1)
		for k := 0; k < matchLen; k++ {
			b := ring[(matchStart+k)&(lzN-1)]
			out = append(out, b)
			ring[rp&(lzN-1)] = b
			rp++
		}
	}
	if len(out) == 0 {
		return nil, errors.New("LZHUF: decompressed to empty output")
	}
	return out, nil
}
