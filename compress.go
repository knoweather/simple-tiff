package tiff

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"math"
	"slices"
)

// decompressBlock 解码一个条带或瓦片载荷，返回恰好 expected 字节。支持
// CompressionNone、LZW、Deflate、OldDeflate 和 PackBits，其它压缩返回
// ErrUnsupported；数据截断、损坏或长度不符返回 ErrCorrupt。
//
// decompressBlock decodes one strip or tile payload and returns exactly
// expected bytes. CompressionNone, LZW, Deflate, OldDeflate and PackBits are
// supported; anything else reports ErrUnsupported. Truncated, corrupt or
// wrongly sized payloads report ErrCorrupt.
func decompressBlock(comp Compression, src []byte, expected int) ([]byte, error) {
	if expected < 0 {
		return nil, fmt.Errorf("%w: negative block size %d", ErrCorrupt, expected)
	}
	switch comp {
	case CompressionNone:
		if len(src) < expected {
			return nil, fmt.Errorf("%w: uncompressed block has %d bytes, want %d", ErrCorrupt, len(src), expected)
		}
		out := make([]byte, expected)
		copy(out, src)
		return out, nil
	case CompressionLZW:
		return lzwDecode(src, expected)
	case CompressionDeflate, CompressionOldDeflate:
		return zlibDecode(src, expected)
	case CompressionPackBits:
		return packBitsDecode(src, expected)
	}
	return nil, fmt.Errorf("%w: compression %d", ErrUnsupported, uint16(comp))
}

// compressBlock 编码一个条带或瓦片载荷，是 decompressBlock 的逆操作。
// level 是 zlib 压缩等级（-1 表示默认），其它压缩方式忽略它。
//
// compressBlock encodes one strip or tile payload. level is the zlib
// compression level (-1 selects the default) and is ignored by the other
// schemes. It is the inverse of decompressBlock.
func compressBlock(comp Compression, src []byte, level int) ([]byte, error) {
	switch comp {
	case CompressionNone:
		return bytes.Clone(src), nil
	case CompressionLZW:
		return lzwEncode(src), nil
	case CompressionDeflate, CompressionOldDeflate:
		return zlibEncode(src, level)
	case CompressionPackBits:
		return packBitsEncode(src), nil
	}
	return nil, fmt.Errorf("%w: compression %d", ErrUnsupported, uint16(comp))
}

// zlibDecode 解压 zlib 流（Deflate 与 OldDeflate），结果必须恰好 expected
// 字节。读取最多越过 expected 一个字节，避免恶意流占用过多内存；输出过长同样返回错误。
//
// zlibDecode inflates a zlib stream (Deflate and OldDeflate) that must expand
// to exactly expected bytes. Reading stops one byte past expected, so a
// hostile stream cannot balloon in memory and one longer than expected fails.
func zlibDecode(src []byte, expected int) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("%w: deflate: %v", ErrCorrupt, err)
	}
	defer zr.Close()
	limit := int64(expected) + 1
	if limit <= 0 {
		limit = math.MaxInt64
	}
	out, err := io.ReadAll(io.LimitReader(zr, limit))
	if err != nil {
		return nil, fmt.Errorf("%w: deflate: %v", ErrCorrupt, err)
	}
	if len(out) != expected {
		return nil, fmt.Errorf("%w: deflate produced %d bytes, want %d", ErrCorrupt, len(out), expected)
	}
	return out, nil
}

func zlibEncode(src []byte, level int) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, level)
	if err != nil {
		return nil, fmt.Errorf("%w: zlib level %d: %v", ErrUnsupported, level, err)
	}
	if _, err := zw.Write(src); err != nil {
		return nil, fmt.Errorf("%w: deflate: %v", ErrCorrupt, err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("%w: deflate: %v", ErrCorrupt, err)
	}
	return buf.Bytes(), nil
}

// PackBits（TIFF 6.0 第 9 节）是按字节的游程编码。控制字节按有符号数 n 解释：
// 0..127 表示后面跟 n+1 个字面字节；-1..-127 表示下一个字节重复 1-n 次；
// -128 什么也不做。
//
// PackBits (TIFF 6.0 section 9) is a byte-oriented run-length code. Each
// control byte is read as a signed value n: 0..127 introduces n+1 literal
// bytes; -1..-127 repeats the next byte 1-n times; -128 is a no-op.

func packBitsDecode(src []byte, expected int) ([]byte, error) {
	out := make([]byte, 0, min(expected, 1<<16))
	for i := 0; i < len(src); {
		n := int(int8(src[i]))
		i++
		switch {
		case n >= 0:
			cnt := n + 1
			if len(src)-i < cnt {
				return nil, fmt.Errorf("%w: packbits literal overruns input", ErrCorrupt)
			}
			if len(out)+cnt > expected {
				return nil, fmt.Errorf("%w: packbits output exceeds %d bytes", ErrCorrupt, expected)
			}
			out = append(out, src[i:i+cnt]...)
			i += cnt
		case n != -128:
			cnt := 1 - n
			if i >= len(src) {
				return nil, fmt.Errorf("%w: packbits run has no data byte", ErrCorrupt)
			}
			if len(out)+cnt > expected {
				return nil, fmt.Errorf("%w: packbits output exceeds %d bytes", ErrCorrupt, expected)
			}
			b := src[i]
			i++
			for k := 0; k < cnt; k++ {
				out = append(out, b)
			}
		}
	}
	if len(out) != expected {
		return nil, fmt.Errorf("%w: packbits produced %d bytes, want %d", ErrCorrupt, len(out), expected)
	}
	return out, nil
}

// packBitsEncode 用 PackBits 编码 src：连续 3 个及以上相同字节用重复包，
// 其余用最多 128 字节的字面包。
//
// packBitsEncode encodes src with PackBits, using a repeat packet for runs of
// three or more equal bytes and literal packets of up to 128 bytes otherwise.
func packBitsEncode(src []byte) []byte {
	const maxPacket = 128
	out := make([]byte, 0, len(src)+len(src)/maxPacket+2)
	for i := 0; i < len(src); {
		run := 1
		for i+run < len(src) && run < maxPacket && src[i+run] == src[i] {
			run++
		}
		if run >= 3 {
			out = append(out, byte(int8(1-run)), src[i])
			i += run
			continue
		}
		start := i
		i += run
		for i < len(src) && i-start < maxPacket {
			r := 1
			for i+r < len(src) && r < 3 && src[i+r] == src[i] {
				r++
			}
			if r >= 3 || i-start+r > maxPacket {
				break
			}
			i += r
		}
		out = append(out, byte(i-start-1))
		out = append(out, src[start:i]...)
	}
	return out
}

// LZW（TIFF 6.0 第 13 节）：码按高位在前打包，从 9 位开始；Clear 为 256，
// EOI 为 257，258 起分配给新表项。编码器和解码器都提前一个表项加宽码长
// （libtiff 的 early change）：编码器在下一个空闲码到 1<<n（512、1024、2048）
// 时加宽，解码器在自己的下一个空闲码到 (1<<n)-1（511、1023、2047）时加宽。
// 两者刚好错开一个表项，所以切换时刻一致。码表满时编码器发 Clear。
//
// LZW (TIFF 6.0 section 13): codes are packed most significant bit first,
// starting at 9 bits; Clear is 256, EOI is 257 and codes 258 upward are
// assigned to new table entries. Both sides widen the code one entry early
// ("early change", as in libtiff): the encoder switches from n to n+1 bits as
// soon as the next free code reaches 1<<n (512, 1024, 2048), the decoder as
// soon as its next free code reaches (1<<n)-1 (511, 1023, 2047). These moments
// coincide because the decoder's table trails the encoder's by one entry.
// When the table is full the encoder emits Clear.
const (
	lzwClear   = 256
	lzwEOI     = 257
	lzwFirst   = 258 // first assignable table code
	lzwMaxCode = 1 << 12
)

// bitReader 按高位在前读取变长码。
//
// bitReader reads codes most significant bit first.
type bitReader struct {
	src []byte
	pos int
	buf uint64 // pending bits in the low n positions
	n   uint
}

func (r *bitReader) read(n uint) (int, bool) {
	for r.n < n {
		if r.pos >= len(r.src) {
			return 0, false
		}
		r.buf = r.buf<<8 | uint64(r.src[r.pos])
		r.pos++
		r.n += 8
	}
	r.n -= n
	return int(r.buf>>r.n) & (1<<n - 1), true
}

// bitWriter 按高位在前写入变长码。
//
// bitWriter packs codes most significant bit first.
type bitWriter struct {
	out []byte
	buf uint64 // pending bits in the low n positions
	n   uint
}

func (w *bitWriter) write(code, n uint) {
	w.buf = w.buf<<n | uint64(code)&(1<<n-1)
	w.n += n
	for w.n >= 8 {
		w.n -= 8
		w.out = append(w.out, byte(w.buf>>w.n))
	}
}

func (w *bitWriter) flush() []byte {
	if w.n > 0 {
		w.out = append(w.out, byte(w.buf<<(8-w.n)))
		w.n = 0
	}
	return w.out
}

// lzwDecode 解码 TIFF LZW 流，产出恰好 expected 字节。
//
// lzwDecode decodes a TIFF LZW stream producing exactly expected bytes.
func lzwDecode(src []byte, expected int) ([]byte, error) {
	var (
		prefix [lzwMaxCode]uint16
		suffix [lzwMaxCode]byte
		length [lzwMaxCode]uint16
		first  [lzwMaxCode]byte
	)
	for i := 0; i < 256; i++ {
		suffix[i] = byte(i)
		length[i] = 1
		first[i] = byte(i)
	}

	out := make([]byte, 0, min(expected, 1<<16))
	emit := func(code int) error {
		n := int(length[code])
		if len(out)+n > expected {
			return fmt.Errorf("%w: lzw output exceeds %d bytes", ErrCorrupt, expected)
		}
		start := len(out)
		out = slices.Grow(out, n)[:start+n]
		for i := start + n - 1; i >= start; i-- {
			out[i] = suffix[code]
			code = int(prefix[code])
		}
		return nil
	}

	br := bitReader{src: src}
	codeSize := 9
	next := lzwFirst
	prev := -1
	for {
		code, ok := br.read(uint(codeSize))
		if !ok {
			break // input exhausted; accepted below only if the output is complete
		}
		switch {
		case code == lzwEOI:
			if len(out) != expected {
				return nil, fmt.Errorf("%w: lzw produced %d bytes, want %d", ErrCorrupt, len(out), expected)
			}
			return out, nil
		case code == lzwClear:
			codeSize = 9
			next = lzwFirst
			prev = -1
			continue
		case prev < 0:
			if code >= 256 {
				return nil, fmt.Errorf("%w: lzw stream starts with code %d", ErrCorrupt, code)
			}
			if len(out) >= expected {
				return nil, fmt.Errorf("%w: lzw output exceeds %d bytes", ErrCorrupt, expected)
			}
			out = append(out, byte(code))
			prev = code
			continue
		}

		var firstByte byte
		if code < next {
			firstByte = first[code]
			if err := emit(code); err != nil {
				return nil, err
			}
		} else if code == next {
			// KwKwK: the code being defined is the previous string plus its
			// own first byte.
			firstByte = first[prev]
			if err := emit(prev); err != nil {
				return nil, err
			}
			if len(out) >= expected {
				return nil, fmt.Errorf("%w: lzw output exceeds %d bytes", ErrCorrupt, expected)
			}
			out = append(out, firstByte)
		} else {
			return nil, fmt.Errorf("%w: lzw code %d out of range (next %d)", ErrCorrupt, code, next)
		}

		if next < lzwMaxCode {
			prefix[next] = uint16(prev)
			suffix[next] = firstByte
			length[next] = length[prev] + 1
			first[next] = first[prev]
			next++
			if codeSize < 12 && next == 1<<codeSize-1 {
				codeSize++
			}
		}
		prev = code
	}
	if len(out) != expected {
		return nil, fmt.Errorf("%w: lzw produced %d bytes, want %d", ErrCorrupt, len(out), expected)
	}
	return out, nil
}

// lzwEncode 把 src 编码成 TIFF LZW 流。
//
// lzwEncode encodes src as a TIFF LZW stream.
func lzwEncode(src []byte) []byte {
	w := bitWriter{out: make([]byte, 0, len(src)/2+16)}
	w.write(lzwClear, 9)
	table := make(map[uint32]uint16, 4096)
	codeSize := 9
	next := lzwFirst
	if len(src) > 0 {
		prefix := int(src[0])
		for _, c := range src[1:] {
			key := uint32(prefix)<<8 | uint32(c)
			if nc, ok := table[key]; ok {
				prefix = int(nc)
				continue
			}
			w.write(uint(prefix), uint(codeSize))
			if next < lzwMaxCode {
				table[key] = uint16(next)
				next++
				if codeSize < 12 && next == 1<<codeSize {
					codeSize++
				}
			} else {
				// Table full: restart with a Clear code.
				w.write(lzwClear, uint(codeSize))
				clear(table)
				next = lzwFirst
				codeSize = 9
			}
			prefix = int(c)
		}
		w.write(uint(prefix), uint(codeSize))
	}
	w.write(lzwEOI, uint(codeSize))
	return w.flush()
}
