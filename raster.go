package tiff

import (
	"encoding/binary"
	"fmt"
	"image"
	"math"
)

// SampleFormat 对应标签 SampleFormat（339）的取值。
//
// SampleFormat is the value of tag SampleFormat (339).
type SampleFormat uint16

// 样本格式。
//
// Sample formats.
const (
	SampleUint      SampleFormat = 1
	SampleInt       SampleFormat = 2
	SampleFloat     SampleFormat = 3
	SampleUndefined SampleFormat = 4
)

func (s SampleFormat) String() string {
	switch s {
	case SampleUint:
		return "uint"
	case SampleInt:
		return "int"
	case SampleFloat:
		return "float"
	case SampleUndefined:
		return "undefined"
	}
	return fmt.Sprintf("sampleformat(%d)", uint16(s))
}

// Raster 是统一内存布局的解码结果：
//
//   - Pix 按行主序、chunky 存放（同一像素的各样本相邻）；每行从字节边界开始，
//     行间隔 Stride 字节。
//   - 8/16/32/64 位样本按小端存放；BitsPerSample 取 1、2、4、8、16、32、64。
//   - 子字节样本（1/2/4 位）在字节内按 MSB-first 打包，每行最后一个字节的
//     剩余位为 0。
//   - BitsPerSample == 8*N 时只使用每个样本槽的低 N*8 位。
//
// At 和 Set 按 SampleFormat 解释样本，Raw 和 SetRaw 直接读写原始位模式。
//
// Raster is decoded image data in a uniform memory layout:
//
//   - Pix is row-major and chunky (all samples of a pixel adjacent); rows start
//     on a byte boundary and Stride bytes apart.
//   - 8/16/32/64-bit samples are stored little-endian. BitsPerSample is one of
//     1, 2, 4, 8, 16, 32, 64.
//   - Sub-byte samples (1/2/4 bits) are packed MSB-first within each byte;
//     trailing bits of the last byte in a row are zero.
//   - BitsPerSample == 8*N uses the low N*8 bits of each sample slot.
//
// At and Set interpret samples according to SampleFormat; Raw and SetRaw
// expose the raw bit pattern.
type Raster struct {
	Width           int
	Height          int
	SamplesPerPixel int
	BitsPerSample   int
	SampleFormat    SampleFormat
	Photometric     Photometric
	ExtraSamples    []uint16 // tag 338 values, indexed by extra channel
	ColorMap        []uint16 // tag 320 copy for PhotoPalette: R, G, B tables of 2^BitsPerSample entries
	Stride          int      // bytes per row
	Pix             []byte   // Stride * Height bytes
}

// NewRaster 分配清零的 Raster。bitsPerSample 必须是 1、2、4、8、16、32 或 64；
// 浮点样本只能是 32 或 64 位。
//
// NewRaster allocates a zeroed Raster. bitsPerSample must be 1, 2, 4, 8, 16,
// 32 or 64; floating-point samples must be 32 or 64 bits wide.
func NewRaster(width, height, samplesPerPixel, bitsPerSample int, format SampleFormat) (*Raster, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("tiff: invalid raster size %dx%d", width, height)
	}
	if samplesPerPixel <= 0 {
		return nil, fmt.Errorf("tiff: invalid samples per pixel %d", samplesPerPixel)
	}
	switch bitsPerSample {
	case 1, 2, 4, 8, 16, 32, 64:
	default:
		return nil, fmt.Errorf("tiff: unsupported bits per sample %d", bitsPerSample)
	}
	switch format {
	case SampleUint, SampleInt, SampleFloat:
	default:
		return nil, fmt.Errorf("tiff: unsupported sample format %d", uint16(format))
	}
	if format == SampleFloat && bitsPerSample != 32 && bitsPerSample != 64 {
		return nil, fmt.Errorf("tiff: floating-point samples must be 32 or 64 bits, got %d", bitsPerSample)
	}
	if format != SampleUint && bitsPerSample < 8 {
		return nil, fmt.Errorf("tiff: %v samples need at least 8 bits per sample", format)
	}
	stride, total, err := rasterSizes(width, height, samplesPerPixel, bitsPerSample)
	if err != nil {
		return nil, err
	}
	return &Raster{
		Width:           width,
		Height:          height,
		SamplesPerPixel: samplesPerPixel,
		BitsPerSample:   bitsPerSample,
		SampleFormat:    format,
		Photometric:     PhotoMinIsBlack,
		Stride:          stride,
		Pix:             make([]byte, total),
	}, nil
}

// rasterSizes 计算 Stride 与 Pix 长度，并检查整数溢出。
//
// rasterSizes computes Stride and Pix length with overflow checks.
func rasterSizes(width, height, samplesPerPixel, bitsPerSample int) (stride, total int, err error) {
	w := uint64(width)
	spp := uint64(samplesPerPixel)
	b := uint64(bitsPerSample)
	if spp > math.MaxUint64/b {
		return 0, 0, fmt.Errorf("%w: raster size overflow", ErrTooLarge)
	}
	spb := spp * b
	if w > math.MaxUint64/spb {
		return 0, 0, fmt.Errorf("%w: raster size overflow", ErrTooLarge)
	}
	rowBits := w * spb
	if rowBits > math.MaxUint64-7 {
		return 0, 0, fmt.Errorf("%w: raster row overflow", ErrTooLarge)
	}
	stride64 := (rowBits + 7) / 8
	if stride64 > uint64(math.MaxInt) {
		return 0, 0, fmt.Errorf("%w: raster stride overflow", ErrTooLarge)
	}
	h := uint64(height)
	if h > uint64(math.MaxInt)/stride64 {
		return 0, 0, fmt.Errorf("%w: raster size overflow", ErrTooLarge)
	}
	return int(stride64), int(h * stride64), nil
}

// Clone 返回 r 的深拷贝。
//
// Clone returns a deep copy of r.
func (r *Raster) Clone() *Raster {
	c := *r
	c.Pix = append([]byte(nil), r.Pix...)
	if r.ExtraSamples != nil {
		c.ExtraSamples = append([]uint16(nil), r.ExtraSamples...)
	}
	if r.ColorMap != nil {
		c.ColorMap = append([]uint16(nil), r.ColorMap...)
	}
	return &c
}

// Bounds 返回 image.Rect(0, 0, Width, Height)。
//
// Bounds returns the pixel rectangle image.Rect(0, 0, Width, Height).
func (r *Raster) Bounds() image.Rectangle {
	return image.Rect(0, 0, r.Width, r.Height)
}

// sampleIndex 返回像素 (x, y) 通道 s 的扁平样本下标。
//
// sampleIndex returns the flat sample index of channel s at pixel (x, y).
func (r *Raster) sampleIndex(x, y, s int) int {
	return (y*r.Width+x)*r.SamplesPerPixel + s
}

func (r *Raster) colorPanic(x, y, s int) {
	panic(fmt.Sprintf("tiff: sample (%d,%d,%d) out of bounds (%dx%dx%d)", x, y, s, r.Width, r.Height, r.SamplesPerPixel))
}

// Raw 返回样本的 BitsPerSample 位原始位模式；浮点样本返回 IEEE 位模式。
//
// Raw returns the raw BitsPerSample-bit pattern of a sample; float samples
// yield their IEEE bit pattern.
func (r *Raster) Raw(x, y, s int) uint64 {
	if x < 0 || x >= r.Width || y < 0 || y >= r.Height || s < 0 || s >= r.SamplesPerPixel {
		r.colorPanic(x, y, s)
	}
	b := r.BitsPerSample
	if b < 8 {
		kRow := x*r.SamplesPerPixel + s
		bitInRow := kRow * b
		idx := y*r.Stride + bitInRow/8
		shift := uint(8 - b - bitInRow%8)
		mask := uint64(1<<uint(b) - 1)
		return uint64(r.Pix[idx]>>shift) & mask
	}
	bytes := b / 8
	off := r.sampleIndex(x, y, s) * bytes
	switch bytes {
	case 1:
		return uint64(r.Pix[off])
	case 2:
		return uint64(binary.LittleEndian.Uint16(r.Pix[off:]))
	case 4:
		return uint64(binary.LittleEndian.Uint32(r.Pix[off:]))
	case 8:
		return binary.LittleEndian.Uint64(r.Pix[off:])
	}
	return 0
}

// SetRaw 把 bits 的低 BitsPerSample 位写入样本。
//
// SetRaw stores the low BitsPerSample bits of bits as a sample.
func (r *Raster) SetRaw(x, y, s int, bits uint64) {
	if x < 0 || x >= r.Width || y < 0 || y >= r.Height || s < 0 || s >= r.SamplesPerPixel {
		r.colorPanic(x, y, s)
	}
	b := r.BitsPerSample
	if b < 8 {
		kRow := x*r.SamplesPerPixel + s
		bitInRow := kRow * b
		idx := y*r.Stride + bitInRow/8
		shift := uint(8 - b - bitInRow%8)
		mask := byte(1<<uint(b)-1) << shift
		val := byte(bits&uint64(1<<uint(b)-1)) << shift
		r.Pix[idx] = r.Pix[idx]&^mask | val
		return
	}
	bytes := b / 8
	off := r.sampleIndex(x, y, s) * bytes
	switch bytes {
	case 1:
		r.Pix[off] = byte(bits)
	case 2:
		binary.LittleEndian.PutUint16(r.Pix[off:], uint16(bits))
	case 4:
		binary.LittleEndian.PutUint32(r.Pix[off:], uint32(bits))
	case 8:
		binary.LittleEndian.PutUint64(r.Pix[off:], bits)
	}
}

// At 按 SampleFormat 把样本转成 float64：无符号与浮点样本原值返回，带符号
// 样本做符号扩展。不做归一化。
//
// At returns a sample converted to float64 according to SampleFormat: raw
// value for unsigned and floating-point samples, signed value for Signed
// samples. No normalization is applied.
func (r *Raster) At(x, y, s int) float64 {
	raw := r.Raw(x, y, s)
	switch r.SampleFormat {
	case SampleFloat:
		if r.BitsPerSample == 64 {
			return math.Float64frombits(raw)
		}
		return float64(math.Float32frombits(uint32(raw)))
	case SampleInt:
		v := int64(raw)
		if b := r.BitsPerSample; b < 64 && v&(int64(1)<<uint(b-1)) != 0 {
			v -= int64(1) << uint(b)
		}
		return float64(v)
	}
	return float64(raw)
}

// Set 把 v 按栅格的 SampleFormat 写入，整数样本四舍五入并钳制到范围，
// NaN 对整数样本写成 0。
//
// Set stores v converted to the raster's SampleFormat, rounding and clamping
// for integer samples; NaN becomes 0 for integer samples.
func (r *Raster) Set(x, y, s int, v float64) {
	b := r.BitsPerSample
	switch r.SampleFormat {
	case SampleFloat:
		if b == 32 {
			r.SetRaw(x, y, s, uint64(math.Float32bits(float32(v))))
		} else {
			r.SetRaw(x, y, s, math.Float64bits(v))
		}
	case SampleInt:
		rv := math.Round(v)
		if math.IsNaN(rv) {
			rv = 0
		}
		var iv int64
		if b == 64 {
			switch {
			case rv >= math.Ldexp(1, 63):
				iv = math.MaxInt64
			case rv <= -math.Ldexp(1, 63):
				iv = math.MinInt64
			default:
				iv = int64(rv)
			}
		} else {
			lo := -math.Ldexp(1, b-1)
			hi := math.Ldexp(1, b-1) - 1
			if rv <= lo {
				rv = lo
			} else if rv >= hi {
				rv = hi
			}
			iv = int64(rv)
		}
		r.SetRaw(x, y, s, uint64(iv)&bitMask(b))
	default:
		rv := math.Round(v)
		if math.IsNaN(rv) {
			rv = 0
		}
		if b < 64 {
			max := math.Ldexp(1, b) - 1
			if rv <= 0 {
				rv = 0
			} else if rv >= max {
				rv = max
			}
			r.SetRaw(x, y, s, uint64(rv))
			return
		}
		switch {
		case rv <= 0:
			r.SetRaw(x, y, s, 0)
		case rv >= math.Ldexp(1, 64):
			r.SetRaw(x, y, s, math.MaxUint64)
		default:
			r.SetRaw(x, y, s, uint64(rv))
		}
	}
}

func bitMask(bits int) uint64 {
	if bits >= 64 {
		return math.MaxUint64
	}
	return uint64(1)<<uint(bits) - 1
}
