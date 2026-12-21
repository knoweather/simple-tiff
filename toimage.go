package tiff

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math"
)

// ToImage 把 r 转成标准库图像。只支持 1、2、4、8、16 位无符号样本；带符号、
// 浮点以及 32/64 位样本返回包装 ErrUnsupported 的错误，请继续使用 Raster。
//
// 输出图像类型由 Photometric 与 SamplesPerPixel 决定：
//
//   - MinIsWhite、MinIsBlack、Mask：*image.Gray（8 位）、*image.Gray16（16 位），
//     1/2/4 位数据缩放到 8 位放进 *image.Gray。每像素两个样本时返回
//     *image.NRGBA 或 *image.NRGBA64，存非预乘的灰度与 alpha；关联 alpha 会
//     先反预乘。
//   - Palette：*image.RGBA64，alpha 不透明，颜色取 ColorMap 的 16 位表项；
//     索引为不超过 8 位的原始样本值。
//   - RGB：没有 alpha 或第一个 extra sample 是关联 alpha 时返回 *image.RGBA /
//     *image.RGBA64（样本原样拷贝为预乘值），否则返回 *image.NRGBA /
//     *image.NRGBA64。第四个通道之后的样本忽略。
//   - CMYK：*image.CMYK；16 位样本缩到 8 位。
//   - YCbCr：*image.RGBA，按默认 BT.601 全范围系数转换
//     （R = Y + 1.402(Cr-128)，G = Y - 0.344136(Cb-128) - 0.714136(Cr-128)，
//     B = Y + 1.772(Cb-128)，四舍五入后钳制）。
//
// 其它光度解释返回 ErrUnsupported。结果只取决于 Raster 字段，这些字段必须与
// Pix 自洽。
//
// ToImage converts r to a standard library image. Only unsigned samples of
// 1, 2, 4, 8 or 16 bits are supported; signed, floating-point and 32/64-bit
// samples yield an error wrapping ErrUnsupported and must stay in a Raster.
//
// The image type follows Photometric and SamplesPerPixel:
//
//   - MinIsWhite, MinIsBlack and Mask: *image.Gray (8-bit), *image.Gray16
//     (16-bit), or *image.Gray scaled to 8 bits for 1/2/4-bit data. With two
//     samples per pixel the result is *image.NRGBA or *image.NRGBA64 holding
//     straight gray and alpha; associated alpha is un-premultiplied.
//   - Palette: *image.RGBA64 with opaque alpha and 16-bit colour table
//     entries from ColorMap; indices are raw samples up to 8 bits.
//   - RGB: *image.RGBA or *image.RGBA64 when there is no alpha or the first
//     extra sample is associated alpha (samples are copied verbatim as
//     premultiplied values), otherwise *image.NRGBA or *image.NRGBA64.
//     Channels beyond the fourth are ignored.
//   - CMYK: *image.CMYK; 16-bit samples are narrowed to 8 bits.
//   - YCbCr: *image.RGBA converted with the default BT.601 full-range
//     coefficients (R = Y + 1.402(Cr-128), G = Y - 0.344136(Cb-128) -
//     0.714136(Cr-128), B = Y + 1.772(Cb-128), rounded and clamped).
//
// Every other photometric interpretation returns ErrUnsupported. Results
// depend only on the Raster fields, which must describe Pix consistently.
func (r *Raster) ToImage() (image.Image, error) {
	if r == nil {
		return nil, errors.New("tiff: ToImage on nil Raster")
	}
	b := r.BitsPerSample
	if r.SampleFormat != SampleUint || (b != 1 && b != 2 && b != 4 && b != 8 && b != 16) {
		return nil, fmt.Errorf("%w: ToImage supports unsigned 1..16-bit samples; use Raster for %v %d-bit", ErrUnsupported, r.SampleFormat, r.BitsPerSample)
	}
	if err := r.checkLayout(); err != nil {
		return nil, err
	}
	switch r.Photometric {
	case PhotoMinIsWhite, PhotoMinIsBlack, PhotoMask:
		return r.grayImage()
	case PhotoPalette:
		return r.paletteImage()
	case PhotoRGB:
		return r.rgbImage()
	case PhotoCMYK:
		return r.cmykImage()
	case PhotoYCbCr:
		return r.ycbcrImage()
	}
	return nil, fmt.Errorf("%w: photometric interpretation %v", ErrUnsupported, r.Photometric)
}

// checkLayout 检查 r 的尺寸、Stride 与 Pix 是否自洽。
//
// checkLayout verifies that r's geometry, Stride and Pix agree.
func (r *Raster) checkLayout() error {
	w, h, spp, b := r.Width, r.Height, r.SamplesPerPixel, r.BitsPerSample
	if w <= 0 || h <= 0 || spp <= 0 {
		return fmt.Errorf("%w: invalid raster dimensions %dx%dx%d", ErrCorrupt, w, h, spp)
	}
	rowBits := uint64(w) * uint64(spp) * uint64(b)
	if uint64(w)*uint64(spp) > math.MaxUint64/uint64(b) || rowBits > uint64(math.MaxInt)-7 {
		return fmt.Errorf("%w: raster row size overflows", ErrTooLarge)
	}
	stride := int((rowBits + 7) / 8)
	if r.Stride != stride {
		return fmt.Errorf("%w: Raster.Stride is %d, want %d for %dx%dx%d %d-bit", ErrCorrupt, r.Stride, stride, w, h, spp, b)
	}
	if uint64(h) > uint64(math.MaxInt)/uint64(stride) {
		return fmt.Errorf("%w: raster size overflows", ErrTooLarge)
	}
	if len(r.Pix) < stride*h {
		return fmt.Errorf("%w: Raster.Pix holds %d bytes, want %d", ErrCorrupt, len(r.Pix), stride*h)
	}
	return nil
}

// sampleUint 返回无符号 1..16 位栅格中像素 (x, y) 的第 s 个样本；调用前必须已校验边界与布局。
//
// sampleUint returns sample s of pixel (x, y) for unsigned 1..16-bit rasters.
// Bounds and layout must already be validated.
func (r *Raster) sampleUint(x, y, s int) uint64 {
	b := r.BitsPerSample
	if b < 8 {
		bit := (x*r.SamplesPerPixel + s) * b
		return uint64(r.Pix[y*r.Stride+bit/8]>>uint(8-b-bit%8)) & (1<<uint(b) - 1)
	}
	off := ((y*r.Width+x)*r.SamplesPerPixel + s) * (b / 8)
	if b == 8 {
		return uint64(r.Pix[off])
	}
	return uint64(binary.LittleEndian.Uint16(r.Pix[off:]))
}

// scaleTo8 把无符号原始样本映射到 0..255；1/2/4 位值会拉伸到最大值 255。
//
// scaleTo8 maps a raw unsigned sample to 0..255; 1/2/4-bit values are
// stretched so that the largest value maps to 255.
func scaleTo8(v uint64, sampleBits int) uint8 {
	switch sampleBits {
	case 8:
		return uint8(v)
	case 16:
		return uint8(v >> 8)
	default: // 1, 2, 4
		return uint8(v * 255 / (1<<uint(sampleBits) - 1))
	}
}

// straight 把存储的灰度样本和 alpha 样本转成 [0,max] 内的非预乘值。
// 关联 alpha 会被除掉，四舍五入并钳制到 max；alpha 为 0 时结果为 0。
// MinIsWhite 随后再对非预乘值取反。
//
// straight turns a stored gray sample and its alpha sample into a straight
// (non-premultiplied) value in [0, max]. Associated alpha is divided out,
// rounding to nearest and clamping to max; zero alpha yields zero. MinIsWhite
// then inverts the straight value.
func straight(v, a, max uint64, associated, invert bool) uint64 {
	if associated {
		if a == 0 {
			return 0
		}
		v = (v*max + a/2) / a
		if v > max {
			v = max
		}
	}
	if invert {
		v = max - v
	}
	return v
}

func (r *Raster) grayImage() (image.Image, error) {
	switch r.SamplesPerPixel {
	case 1:
		return r.grayOnly()
	case 2:
		if r.Photometric == PhotoMask {
			return nil, fmt.Errorf("%w: mask photometric with an extra sample", ErrUnsupported)
		}
		return r.grayAlpha()
	}
	return nil, fmt.Errorf("%w: %v photometric with %d samples per pixel", ErrUnsupported, r.Photometric, r.SamplesPerPixel)
}

func (r *Raster) grayOnly() (image.Image, error) {
	w, h := r.Width, r.Height
	invert := r.Photometric == PhotoMinIsWhite
	switch r.BitsPerSample {
	case 8:
		img := image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			src := r.Pix[y*r.Stride:]
			dst := img.Pix[y*img.Stride:]
			if invert {
				for x := 0; x < w; x++ {
					dst[x] = 255 - src[x]
				}
			} else {
				copy(dst[:w], src[:w])
			}
		}
		return img, nil
	case 16:
		img := image.NewGray16(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			src := r.Pix[y*r.Stride:]
			dst := img.Pix[y*img.Stride:]
			for x := 0; x < w; x++ {
				v := binary.LittleEndian.Uint16(src[x*2:])
				if invert {
					v = 0xffff - v
				}
				binary.BigEndian.PutUint16(dst[x*2:], v)
			}
		}
		return img, nil
	default: // 1, 2, 4
		max := uint64(1)<<uint(r.BitsPerSample) - 1
		img := image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			dst := img.Pix[y*img.Stride:]
			for x := 0; x < w; x++ {
				v := r.sampleUint(x, y, 0)
				if invert {
					v = max - v
				}
				dst[x] = uint8(v * 255 / max)
			}
		}
		return img, nil
	}
}

func (r *Raster) grayAlpha() (image.Image, error) {
	w, h := r.Width, r.Height
	invert := r.Photometric == PhotoMinIsWhite
	associated := len(r.ExtraSamples) > 0 && r.ExtraSamples[0] == ExtraAssociated
	if r.BitsPerSample == 16 {
		img := image.NewNRGBA64(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			src := r.Pix[y*r.Stride:]
			dst := img.Pix[y*img.Stride:]
			for x := 0; x < w; x++ {
				a := uint64(binary.LittleEndian.Uint16(src[x*4+2:]))
				v := straight(uint64(binary.LittleEndian.Uint16(src[x*4:])), a, 0xffff, associated, invert)
				d := dst[x*8:]
				binary.BigEndian.PutUint16(d[0:], uint16(v))
				binary.BigEndian.PutUint16(d[2:], uint16(v))
				binary.BigEndian.PutUint16(d[4:], uint16(v))
				binary.BigEndian.PutUint16(d[6:], uint16(a))
			}
		}
		return img, nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			a := uint64(scaleTo8(r.sampleUint(x, y, 1), r.BitsPerSample))
			v := straight(uint64(scaleTo8(r.sampleUint(x, y, 0), r.BitsPerSample)), a, 0xff, associated, invert)
			d := dst[x*4:]
			d[0], d[1], d[2], d[3] = uint8(v), uint8(v), uint8(v), uint8(a)
		}
	}
	return img, nil
}

func (r *Raster) paletteImage() (image.Image, error) {
	if r.SamplesPerPixel != 1 {
		return nil, fmt.Errorf("%w: palette image with %d samples per pixel", ErrUnsupported, r.SamplesPerPixel)
	}
	if r.BitsPerSample > 8 {
		return nil, fmt.Errorf("%w: %d-bit palette indices", ErrUnsupported, r.BitsPerSample)
	}
	n := 1 << uint(r.BitsPerSample)
	cm := r.ColorMap
	if len(cm) < 3*n {
		return nil, fmt.Errorf("%w: ColorMap has %d entries, want %d for %d-bit indices", ErrCorrupt, len(cm), 3*n, r.BitsPerSample)
	}
	w, h := r.Width, r.Height
	img := image.NewRGBA64(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			idx := int(r.sampleUint(x, y, 0))
			d := dst[x*8:]
			binary.BigEndian.PutUint16(d[0:], cm[idx])
			binary.BigEndian.PutUint16(d[2:], cm[n+idx])
			binary.BigEndian.PutUint16(d[4:], cm[2*n+idx])
			binary.BigEndian.PutUint16(d[6:], 0xffff)
		}
	}
	return img, nil
}

func rgba8Image(pix []byte, width, height int, premultiplied bool) image.Image {
	rect := image.Rect(0, 0, width, height)
	if premultiplied {
		return &image.RGBA{Pix: pix, Stride: 4 * width, Rect: rect}
	}
	return &image.NRGBA{Pix: pix, Stride: 4 * width, Rect: rect}
}

func rgba16Image(pix []byte, width, height int, premultiplied bool) image.Image {
	rect := image.Rect(0, 0, width, height)
	if premultiplied {
		return &image.RGBA64{Pix: pix, Stride: 8 * width, Rect: rect}
	}
	return &image.NRGBA64{Pix: pix, Stride: 8 * width, Rect: rect}
}

func (r *Raster) rgbImage() (image.Image, error) {
	spp := r.SamplesPerPixel
	if spp < 3 {
		return nil, fmt.Errorf("%w: RGB photometric needs at least 3 samples per pixel, got %d", ErrUnsupported, spp)
	}
	w, h := r.Width, r.Height
	hasAlpha := spp >= 4
	// Samples are copied verbatim. No alpha channel or associated alpha maps
	// to a premultiplied image type; any other layout maps to NRGBA.
	premultiplied := !hasAlpha || (len(r.ExtraSamples) > 0 && r.ExtraSamples[0] == ExtraAssociated)
	switch r.BitsPerSample {
	case 16:
		pix := make([]byte, w*h*8)
		for y := 0; y < h; y++ {
			src := r.Pix[y*r.Stride:]
			dst := pix[y*w*8:]
			for x := 0; x < w; x++ {
				s := src[x*spp*2:]
				d := dst[x*8:]
				binary.BigEndian.PutUint16(d[0:], binary.LittleEndian.Uint16(s[0:]))
				binary.BigEndian.PutUint16(d[2:], binary.LittleEndian.Uint16(s[2:]))
				binary.BigEndian.PutUint16(d[4:], binary.LittleEndian.Uint16(s[4:]))
				if hasAlpha {
					binary.BigEndian.PutUint16(d[6:], binary.LittleEndian.Uint16(s[6:]))
				} else {
					binary.BigEndian.PutUint16(d[6:], 0xffff)
				}
			}
		}
		return rgba16Image(pix, w, h, premultiplied), nil
	case 8:
		pix := make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			src := r.Pix[y*r.Stride:]
			dst := pix[y*w*4:]
			for x := 0; x < w; x++ {
				s := src[x*spp:]
				d := dst[x*4:]
				d[0], d[1], d[2] = s[0], s[1], s[2]
				if hasAlpha {
					d[3] = s[3]
				} else {
					d[3] = 0xff
				}
			}
		}
		return rgba8Image(pix, w, h, premultiplied), nil
	default: // 1, 2, 4 bits, scaled to 8 bits
		pix := make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			dst := pix[y*w*4:]
			for x := 0; x < w; x++ {
				d := dst[x*4:]
				d[0] = scaleTo8(r.sampleUint(x, y, 0), r.BitsPerSample)
				d[1] = scaleTo8(r.sampleUint(x, y, 1), r.BitsPerSample)
				d[2] = scaleTo8(r.sampleUint(x, y, 2), r.BitsPerSample)
				if hasAlpha {
					d[3] = scaleTo8(r.sampleUint(x, y, 3), r.BitsPerSample)
				} else {
					d[3] = 0xff
				}
			}
		}
		return rgba8Image(pix, w, h, premultiplied), nil
	}
}

func (r *Raster) cmykImage() (image.Image, error) {
	if r.SamplesPerPixel != 4 {
		return nil, fmt.Errorf("%w: CMYK photometric needs 4 samples per pixel, got %d", ErrUnsupported, r.SamplesPerPixel)
	}
	w, h := r.Width, r.Height
	img := image.NewCMYK(image.Rect(0, 0, w, h))
	switch r.BitsPerSample {
	case 8:
		for y := 0; y < h; y++ {
			copy(img.Pix[y*img.Stride:(y+1)*img.Stride], r.Pix[y*r.Stride:(y+1)*r.Stride])
		}
	case 16:
		for y := 0; y < h; y++ {
			src := r.Pix[y*r.Stride:]
			dst := img.Pix[y*img.Stride:]
			for i := 0; i < w*4; i++ {
				v := uint32(binary.LittleEndian.Uint16(src[i*2:]))
				dst[i] = uint8((v*255 + 32767) / 65535)
			}
		}
	default:
		return nil, fmt.Errorf("%w: %d-bit CMYK samples", ErrUnsupported, r.BitsPerSample)
	}
	return img, nil
}

func (r *Raster) ycbcrImage() (image.Image, error) {
	if r.SamplesPerPixel != 3 || r.BitsPerSample != 8 {
		return nil, fmt.Errorf("%w: YCbCr conversion needs 3 samples of 8 bits, got %d samples of %d bits", ErrUnsupported, r.SamplesPerPixel, r.BitsPerSample)
	}
	w, h := r.Width, r.Height
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		src := r.Pix[y*r.Stride:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			yy := float64(src[x*3])
			cb := float64(src[x*3+1]) - 128
			cr := float64(src[x*3+2]) - 128
			d := dst[x*4:]
			d[0] = clamp8(yy + 1.402*cr)
			d[1] = clamp8(yy - 0.344136*cb - 0.714136*cr)
			d[2] = clamp8(yy + 1.772*cb)
			d[3] = 0xff
		}
	}
	return img, nil
}

// clamp8 把 v 四舍五入并钳制到 0..255。
//
// clamp8 rounds v to the nearest integer and clamps it to 0..255.
func clamp8(v float64) uint8 {
	r := math.Round(v)
	if r <= 0 {
		return 0
	}
	if r >= 255 {
		return 255
	}
	return uint8(r)
}
