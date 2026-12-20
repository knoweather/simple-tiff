package tiff

import (
	"errors"
	"image"
	"image/color"
	"strings"
	"testing"
)

// newTestRaster builds a Raster from row-major samples written through
// SetRaw, so packing and byte order follow the Raster contract.
func newTestRaster(t *testing.T, w, h, spp, bits int, photo Photometric, samples []uint64) *Raster {
	t.Helper()
	r, err := NewRaster(w, h, spp, bits, SampleUint)
	if err != nil {
		t.Fatalf("NewRaster(%d,%d,%d,%d): %v", w, h, spp, bits, err)
	}
	if len(samples) != w*h*spp {
		t.Fatalf("got %d samples, want %d", len(samples), w*h*spp)
	}
	for i, v := range samples {
		p := i / spp
		r.SetRaw(p%w, p/w, i%spp, v)
	}
	r.Photometric = photo
	return r
}

// storedChannels returns the channel values stored in img.At(x, y), without
// any colour-space conversion.
func storedChannels(t *testing.T, img image.Image, x, y int) []uint32 {
	t.Helper()
	switch c := img.At(x, y).(type) {
	case color.Gray:
		return []uint32{uint32(c.Y)}
	case color.Gray16:
		return []uint32{uint32(c.Y)}
	case color.RGBA:
		return []uint32{uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)}
	case color.RGBA64:
		return []uint32{uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)}
	case color.NRGBA:
		return []uint32{uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)}
	case color.NRGBA64:
		return []uint32{uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)}
	case color.CMYK:
		return []uint32{uint32(c.C), uint32(c.M), uint32(c.Y), uint32(c.K)}
	}
	t.Fatalf("unexpected colour type %T at (%d,%d)", img.At(x, y), x, y)
	return nil
}

type imageExpect struct {
	wantType string
	// want holds the stored channel values of every pixel in row-major order;
	// nil entries mean "do not check this pixel's channels".
	want [][]uint32
}

func checkImage(t *testing.T, img image.Image, w, h int, exp imageExpect) {
	t.Helper()
	if got := img.Bounds(); got != image.Rect(0, 0, w, h) {
		t.Fatalf("bounds = %v, want %dx%d", got, w, h)
	}
	if got := typeName(img); got != exp.wantType {
		t.Fatalf("image type = %s, want %s", got, exp.wantType)
	}
	if len(exp.want) != w*h {
		t.Fatalf("test bug: %d expected pixels, want %d", len(exp.want), w*h)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			want := exp.want[y*w+x]
			if want == nil {
				continue
			}
			got := storedChannels(t, img, x, y)
			if len(got) != len(want) {
				t.Fatalf("pixel (%d,%d): %d channels, want %d", x, y, len(got), len(want))
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("pixel (%d,%d) channels = %v, want %v (%T)", x, y, got, want, img)
				}
			}
		}
	}
	// Reading outside Bounds must not panic and must not touch our pixels.
	for _, p := range []image.Point{{-1, 0}, {0, -1}, {w, 0}, {0, h}, {w, h}} {
		if p.In(img.Bounds()) {
			continue
		}
		_, _, _, _ = img.At(p.X, p.Y).RGBA()
	}
}

func typeName(v any) string {
	switch v.(type) {
	case *image.Gray:
		return "*image.Gray"
	case *image.Gray16:
		return "*image.Gray16"
	case *image.RGBA:
		return "*image.RGBA"
	case *image.RGBA64:
		return "*image.RGBA64"
	case *image.NRGBA:
		return "*image.NRGBA"
	case *image.NRGBA64:
		return "*image.NRGBA64"
	case *image.CMYK:
		return "*image.CMYK"
	}
	return "unknown"
}

func TestToImageGray(t *testing.T) {
	cases := []struct {
		name    string
		w, h    int
		bits    int
		photo   Photometric
		samples []uint64
		imageExpect
	}{
		{"8bit min-is-black", 4, 1, 8, PhotoMinIsBlack, []uint64{0, 1, 128, 255},
			imageExpect{"*image.Gray", [][]uint32{{0}, {1}, {128}, {255}}}},
		{"8bit min-is-white", 3, 1, 8, PhotoMinIsWhite, []uint64{0, 1, 255},
			imageExpect{"*image.Gray", [][]uint32{{255}, {254}, {0}}}},
		{"16bit min-is-black", 4, 1, 16, PhotoMinIsBlack, []uint64{0, 1, 0x1234, 0xffff},
			imageExpect{"*image.Gray16", [][]uint32{{0}, {1}, {0x1234}, {0xffff}}}},
		{"16bit min-is-white", 3, 1, 16, PhotoMinIsWhite, []uint64{0, 1, 0xffff},
			imageExpect{"*image.Gray16", [][]uint32{{0xffff}, {0xfffe}, {0}}}},
		{"4bit min-is-black", 4, 1, 4, PhotoMinIsBlack, []uint64{0, 1, 7, 15},
			imageExpect{"*image.Gray", [][]uint32{{0}, {17}, {119}, {255}}}},
		{"4bit min-is-white", 3, 1, 4, PhotoMinIsWhite, []uint64{0, 1, 15},
			imageExpect{"*image.Gray", [][]uint32{{255}, {238}, {0}}}},
		{"2bit min-is-black", 4, 1, 2, PhotoMinIsBlack, []uint64{0, 1, 2, 3},
			imageExpect{"*image.Gray", [][]uint32{{0}, {85}, {170}, {255}}}},
		{"2bit min-is-white", 3, 1, 2, PhotoMinIsWhite, []uint64{0, 1, 3},
			imageExpect{"*image.Gray", [][]uint32{{255}, {170}, {0}}}},
		{"1bit min-is-black", 2, 1, 1, PhotoMinIsBlack, []uint64{0, 1},
			imageExpect{"*image.Gray", [][]uint32{{0}, {255}}}},
		{"1bit min-is-white", 2, 1, 1, PhotoMinIsWhite, []uint64{0, 1},
			imageExpect{"*image.Gray", [][]uint32{{255}, {0}}}},
		{"mask 8bit", 2, 1, 8, PhotoMask, []uint64{7, 200},
			imageExpect{"*image.Gray", [][]uint32{{7}, {200}}}},
		// Multi-row layout: ensure rows are not transposed or shifted.
		{"3x2 8bit rows", 3, 2, 8, PhotoMinIsBlack, []uint64{0, 1, 2, 3, 4, 5},
			imageExpect{"*image.Gray", [][]uint32{{0}, {1}, {2}, {3}, {4}, {5}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRaster(t, tc.w, tc.h, 1, tc.bits, tc.photo, tc.samples)
			img, err := r.ToImage()
			if err != nil {
				t.Fatalf("ToImage: %v", err)
			}
			checkImage(t, img, tc.w, tc.h, tc.imageExpect)
		})
	}
}

func TestToImageGrayAlpha(t *testing.T) {
	cases := []struct {
		name    string
		w, h    int
		bits    int
		photo   Photometric
		extra   []uint16
		samples []uint64 // interleaved gray, alpha
		imageExpect
	}{
		{"8bit unassociated black", 4, 1, 8, PhotoMinIsBlack, []uint16{ExtraUnassociated},
			[]uint64{0, 0, 100, 255, 200, 128, 50, 1},
			imageExpect{"*image.NRGBA", [][]uint32{{0, 0, 0, 0}, {100, 100, 100, 255}, {200, 200, 200, 128}, {50, 50, 50, 1}}}},
		{"8bit unassociated white", 3, 1, 8, PhotoMinIsWhite, []uint16{ExtraUnassociated},
			[]uint64{0, 255, 100, 200, 255, 10},
			imageExpect{"*image.NRGBA", [][]uint32{{255, 255, 255, 255}, {155, 155, 155, 200}, {0, 0, 0, 10}}}},
		{"8bit associated black", 4, 1, 8, PhotoMinIsBlack, []uint16{ExtraAssociated},
			[]uint64{100, 200, 250, 100, 77, 0, 30, 60},
			imageExpect{"*image.NRGBA", [][]uint32{{128, 128, 128, 200}, {255, 255, 255, 100}, {0, 0, 0, 0}, {128, 128, 128, 60}}}},
		{"8bit associated white", 4, 1, 8, PhotoMinIsWhite, []uint16{ExtraAssociated},
			[]uint64{100, 200, 0, 0, 64, 128, 0, 255},
			imageExpect{"*image.NRGBA", [][]uint32{{127, 127, 127, 200}, {0, 0, 0, 0}, {127, 127, 127, 128}, {255, 255, 255, 255}}}},
		{"16bit unassociated black", 4, 1, 16, PhotoMinIsBlack, []uint16{ExtraUnassociated},
			[]uint64{0, 0, 0x1234, 0xffff, 40000, 32768, 0xffff, 1},
			imageExpect{"*image.NRGBA64", [][]uint32{{0, 0, 0, 0}, {0x1234, 0x1234, 0x1234, 0xffff}, {40000, 40000, 40000, 32768}, {0xffff, 0xffff, 0xffff, 1}}}},
		{"16bit unassociated white", 3, 1, 16, PhotoMinIsWhite, []uint16{ExtraUnassociated},
			[]uint64{0, 0xffff, 0x1234, 100, 0xffff, 0},
			imageExpect{"*image.NRGBA64", [][]uint32{{0xffff, 0xffff, 0xffff, 0xffff}, {60875, 60875, 60875, 100}, {0, 0, 0, 0}}}},
		{"16bit associated black", 4, 1, 16, PhotoMinIsBlack, []uint16{ExtraAssociated},
			[]uint64{10000, 20000, 60000, 10000, 300, 0, 0xffff, 0xffff},
			imageExpect{"*image.NRGBA64", [][]uint32{{32768, 32768, 32768, 20000}, {0xffff, 0xffff, 0xffff, 10000}, {0, 0, 0, 0}, {0xffff, 0xffff, 0xffff, 0xffff}}}},
		{"16bit associated white", 4, 1, 16, PhotoMinIsWhite, []uint16{ExtraAssociated},
			[]uint64{10000, 20000, 0, 0, 0, 0xffff, 0xffff, 0xffff},
			imageExpect{"*image.NRGBA64", [][]uint32{{32767, 32767, 32767, 20000}, {0, 0, 0, 0}, {0xffff, 0xffff, 0xffff, 0xffff}, {0, 0, 0, 0xffff}}}},
		{"8bit no extrasamples is straight", 2, 1, 8, PhotoMinIsBlack, nil,
			[]uint64{90, 200, 10, 20},
			imageExpect{"*image.NRGBA", [][]uint32{{90, 90, 90, 200}, {10, 10, 10, 20}}}},
		{"4bit unassociated scales both", 2, 1, 4, PhotoMinIsBlack, []uint16{ExtraUnassociated},
			[]uint64{0, 15, 8, 8},
			imageExpect{"*image.NRGBA", [][]uint32{{0, 0, 0, 255}, {136, 136, 136, 136}}}},
		// 4-bit samples scale to 8 bits first (4->68, 8->136), then the
		// premultiplied gray is divided by alpha: (68*255+68)/136 = 128.
		{"4bit associated scales then divides", 2, 1, 4, PhotoMinIsBlack, []uint16{ExtraAssociated},
			[]uint64{4, 8, 12, 15},
			imageExpect{"*image.NRGBA", [][]uint32{{128, 128, 128, 136}, {204, 204, 204, 255}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRaster(t, tc.w, tc.h, 2, tc.bits, tc.photo, tc.samples)
			r.ExtraSamples = tc.extra
			img, err := r.ToImage()
			if err != nil {
				t.Fatalf("ToImage: %v", err)
			}
			checkImage(t, img, tc.w, tc.h, tc.imageExpect)
		})
	}
}

func TestToImagePalette(t *testing.T) {
	// 1-bit: 2 entries per channel.
	cm2 := []uint16{0x1000, 0x2000, 0x3000, 0x4000, 0x5000, 0x6000}
	r := newTestRaster(t, 3, 1, 1, 1, PhotoPalette, []uint64{0, 1, 0})
	r.ColorMap = cm2
	img, err := r.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkImage(t, img, 3, 1, imageExpect{"*image.RGBA64", [][]uint32{
		{0x1000, 0x3000, 0x5000, 0xffff},
		{0x2000, 0x4000, 0x6000, 0xffff},
		{0x1000, 0x3000, 0x5000, 0xffff},
	}})

	// 2-bit: 4 entries per channel.
	cm4 := make([]uint16, 12)
	for i := 0; i < 4; i++ {
		cm4[i] = uint16(0x1000 + i)
		cm4[4+i] = uint16(0x2000 + i)
		cm4[8+i] = uint16(0x3000 + i)
	}
	r = newTestRaster(t, 4, 1, 1, 2, PhotoPalette, []uint64{0, 3, 1, 2})
	r.ColorMap = cm4
	img, err = r.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkImage(t, img, 4, 1, imageExpect{"*image.RGBA64", [][]uint32{
		{0x1000, 0x2000, 0x3000, 0xffff},
		{0x1003, 0x2003, 0x3003, 0xffff},
		{0x1001, 0x2001, 0x3001, 0xffff},
		{0x1002, 0x2002, 0x3002, 0xffff},
	}})

	// 4-bit: 16 entries per channel, indices taken raw.
	cm16 := make([]uint16, 48)
	for i := 0; i < 16; i++ {
		cm16[i] = uint16(i * 100)
		cm16[16+i] = uint16(60000 - i)
		cm16[32+i] = uint16(i)
	}
	r = newTestRaster(t, 3, 1, 1, 4, PhotoPalette, []uint64{0, 5, 15})
	r.ColorMap = cm16
	img, err = r.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkImage(t, img, 3, 1, imageExpect{"*image.RGBA64", [][]uint32{
		{0, 60000, 0, 0xffff},
		{500, 59995, 5, 0xffff},
		{1500, 59985, 15, 0xffff},
	}})

	// 8-bit: 256 entries per channel.
	cm256 := make([]uint16, 768)
	for i := 0; i < 256; i++ {
		cm256[i] = uint16(i * 257)
		cm256[256+i] = uint16(65535 - i*257)
		cm256[512+i] = uint16(1000 + i)
	}
	r = newTestRaster(t, 3, 1, 1, 8, PhotoPalette, []uint64{0, 3, 255})
	r.ColorMap = cm256
	img, err = r.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkImage(t, img, 3, 1, imageExpect{"*image.RGBA64", [][]uint32{
		{0, 65535, 1000, 0xffff},
		{771, 64764, 1003, 0xffff},
		{65535, 0, 1255, 0xffff},
	}})
}

func TestToImageRGB(t *testing.T) {
	cases := []struct {
		name    string
		w, h    int
		spp     int
		bits    int
		extra   []uint16
		samples []uint64
		imageExpect
	}{
		{"8bit rgb", 2, 1, 3, 8, nil, []uint64{1, 2, 3, 255, 0, 128},
			imageExpect{"*image.RGBA", [][]uint32{{1, 2, 3, 255}, {255, 0, 128, 255}}}},
		{"8bit unassociated", 2, 1, 4, 8, []uint16{ExtraUnassociated}, []uint64{10, 20, 30, 40, 200, 100, 50, 10},
			imageExpect{"*image.NRGBA", [][]uint32{{10, 20, 30, 40}, {200, 100, 50, 10}}}},
		{"8bit unspecified", 1, 1, 4, 8, []uint16{ExtraUnspecified}, []uint64{1, 2, 3, 4},
			imageExpect{"*image.NRGBA", [][]uint32{{1, 2, 3, 4}}}},
		{"8bit no extrasamples", 1, 1, 4, 8, nil, []uint64{1, 2, 3, 4},
			imageExpect{"*image.NRGBA", [][]uint32{{1, 2, 3, 4}}}},
		{"8bit associated", 1, 1, 4, 8, []uint16{ExtraAssociated}, []uint64{10, 20, 30, 40},
			imageExpect{"*image.RGBA", [][]uint32{{10, 20, 30, 40}}}},
		{"8bit 5 channels unassociated", 1, 1, 5, 8, []uint16{ExtraUnassociated, ExtraUnspecified}, []uint64{1, 2, 3, 4, 99},
			imageExpect{"*image.NRGBA", [][]uint32{{1, 2, 3, 4}}}},
		{"8bit 5 channels associated", 1, 1, 5, 8, []uint16{ExtraAssociated, ExtraUnspecified}, []uint64{1, 2, 3, 4, 99},
			imageExpect{"*image.RGBA", [][]uint32{{1, 2, 3, 4}}}},
		{"16bit rgb", 2, 1, 3, 16, nil, []uint64{1000, 2000, 3000, 40000, 50000, 65535},
			imageExpect{"*image.RGBA64", [][]uint32{{1000, 2000, 3000, 65535}, {40000, 50000, 65535, 65535}}}},
		{"16bit unassociated", 1, 1, 4, 16, []uint16{ExtraUnassociated}, []uint64{1000, 2000, 3000, 4000},
			imageExpect{"*image.NRGBA64", [][]uint32{{1000, 2000, 3000, 4000}}}},
		{"16bit associated", 1, 1, 4, 16, []uint16{ExtraAssociated}, []uint64{1000, 2000, 3000, 4000},
			imageExpect{"*image.RGBA64", [][]uint32{{1000, 2000, 3000, 4000}}}},
		{"16bit no extrasamples", 1, 1, 4, 16, nil, []uint64{1000, 2000, 3000, 4000},
			imageExpect{"*image.NRGBA64", [][]uint32{{1000, 2000, 3000, 4000}}}},
		{"4bit rgb", 2, 1, 3, 4, nil, []uint64{0, 1, 15, 8, 7, 6},
			imageExpect{"*image.RGBA", [][]uint32{{0, 17, 255, 255}, {136, 119, 102, 255}}}},
		{"4bit unassociated", 1, 1, 4, 4, []uint16{ExtraUnassociated}, []uint64{0, 1, 15, 8},
			imageExpect{"*image.NRGBA", [][]uint32{{0, 17, 255, 136}}}},
		{"4bit associated", 1, 1, 4, 4, []uint16{ExtraAssociated}, []uint64{0, 1, 15, 8},
			imageExpect{"*image.RGBA", [][]uint32{{0, 17, 255, 136}}}},
		{"1bit rgb", 1, 1, 3, 1, nil, []uint64{1, 0, 1},
			imageExpect{"*image.RGBA", [][]uint32{{255, 0, 255, 255}}}},
		{"2bit rgb", 1, 1, 3, 2, nil, []uint64{0, 1, 2},
			imageExpect{"*image.RGBA", [][]uint32{{0, 85, 170, 255}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRaster(t, tc.w, tc.h, tc.spp, tc.bits, PhotoRGB, tc.samples)
			r.ExtraSamples = tc.extra
			img, err := r.ToImage()
			if err != nil {
				t.Fatalf("ToImage: %v", err)
			}
			checkImage(t, img, tc.w, tc.h, tc.imageExpect)
		})
	}
}

func TestToImageCMYK(t *testing.T) {
	r := newTestRaster(t, 2, 1, 4, 8, PhotoCMYK, []uint64{0, 10, 128, 255, 255, 0, 1, 2})
	img, err := r.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkImage(t, img, 2, 1, imageExpect{"*image.CMYK", [][]uint32{{0, 10, 128, 255}, {255, 0, 1, 2}}})

	// 16-bit samples are narrowed to 8 bits per channel.
	r = newTestRaster(t, 4, 1, 4, 16, PhotoCMYK, []uint64{
		0, 129, 32768, 65535,
		32767, 65535, 65534, 128,
		0, 0, 0, 0,
		255, 256, 65535, 1,
	})
	img, err = r.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkImage(t, img, 4, 1, imageExpect{"*image.CMYK", [][]uint32{
		{0, 1, 128, 255},
		{127, 255, 255, 0},
		{0, 0, 0, 0},
		{1, 1, 255, 0},
	}})
}

func TestToImageYCbCr(t *testing.T) {
	// Expected values computed independently with float64 BT.601 full-range
	// coefficients, rounding halves away from zero and clamping to 0..255.
	pixels := []struct {
		y, cb, cr uint64
		want      [4]uint32
	}{
		{0, 128, 128, [4]uint32{0, 0, 0, 255}},
		{255, 128, 128, [4]uint32{255, 255, 255, 255}},
		{128, 128, 128, [4]uint32{128, 128, 128, 255}},
		{128, 0, 0, [4]uint32{0, 255, 0, 255}},
		{128, 255, 255, [4]uint32{255, 0, 255, 255}},
		{16, 240, 240, [4]uint32{173, 0, 214, 255}},
		{235, 16, 16, [4]uint32{78, 255, 37, 255}},
		{100, 150, 200, [4]uint32{201, 41, 139, 255}},
		{77, 33, 201, [4]uint32{179, 58, 0, 255}},
		{200, 200, 200, [4]uint32{255, 124, 255, 255}},
		{255, 255, 0, [4]uint32{76, 255, 255, 255}},
		{0, 0, 255, [4]uint32{178, 0, 0, 255}},
		// Exact .5 ties: Go's math.Round rounds away from zero.
		{0, 178, 78, [4]uint32{0, 19, 89, 255}},
		{0, 253, 0, [4]uint32{0, 48, 222, 255}},
	}
	var samples []uint64
	var want [][]uint32
	for _, p := range pixels {
		samples = append(samples, p.y, p.cb, p.cr)
		w := p.want
		want = append(want, []uint32{w[0], w[1], w[2], w[3]})
	}
	r := newTestRaster(t, len(pixels), 1, 3, 8, PhotoYCbCr, samples)
	img, err := r.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkImage(t, img, len(pixels), 1, imageExpect{"*image.RGBA", want})
}

func TestToImageUnsupported(t *testing.T) {
	newRaster := func(t *testing.T, w, h, spp, bits int, format SampleFormat) *Raster {
		t.Helper()
		r, err := NewRaster(w, h, spp, bits, format)
		if err != nil {
			t.Fatalf("NewRaster: %v", err)
		}
		return r
	}
	cases := []struct {
		name      string
		raster    func(t *testing.T) *Raster
		sentinel  error
		msgSubstr string
	}{
		{"float32", func(t *testing.T) *Raster { return newRaster(t, 2, 2, 1, 32, SampleFloat) }, ErrUnsupported, "use Raster for float 32-bit"},
		{"float64", func(t *testing.T) *Raster { return newRaster(t, 2, 2, 1, 64, SampleFloat) }, ErrUnsupported, "use Raster for float 64-bit"},
		{"int8", func(t *testing.T) *Raster { return newRaster(t, 2, 2, 1, 8, SampleInt) }, ErrUnsupported, "use Raster for int 8-bit"},
		{"int16", func(t *testing.T) *Raster { return newRaster(t, 2, 2, 1, 16, SampleInt) }, ErrUnsupported, "use Raster for int 16-bit"},
		{"int32", func(t *testing.T) *Raster { return newRaster(t, 2, 2, 1, 32, SampleInt) }, ErrUnsupported, "use Raster for int 32-bit"},
		{"uint32", func(t *testing.T) *Raster { return newRaster(t, 2, 2, 1, 32, SampleUint) }, ErrUnsupported, "use Raster for uint 32-bit"},
		{"uint64", func(t *testing.T) *Raster { return newRaster(t, 2, 2, 1, 64, SampleUint) }, ErrUnsupported, "use Raster for uint 64-bit"},
		{"bits 24", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 8, SampleUint)
			r.BitsPerSample = 24
			return r
		}, ErrUnsupported, "use Raster for uint 24-bit"},
		{"unknown sample format", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 8, SampleUint)
			r.SampleFormat = SampleFormat(9)
			return r
		}, ErrUnsupported, "use Raster"},
		{"cielab", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 3, 8, SampleUint)
			r.Photometric = PhotoCIELab
			return r
		}, ErrUnsupported, "photometric"},
		{"unknown photometric", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 8, SampleUint)
			r.Photometric = Photometric(99)
			return r
		}, ErrUnsupported, "photometric"},
		{"rgb with 2 samples", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 2, 8, SampleUint)
			r.Photometric = PhotoRGB
			return r
		}, ErrUnsupported, "at least 3"},
		{"rgb with 1 sample", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 8, SampleUint)
			r.Photometric = PhotoRGB
			return r
		}, ErrUnsupported, "at least 3"},
		{"gray with 3 samples", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 3, 8, SampleUint)
			r.Photometric = PhotoMinIsBlack
			return r
		}, ErrUnsupported, "photometric"},
		{"mask with alpha", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 2, 8, SampleUint)
			r.Photometric = PhotoMask
			return r
		}, ErrUnsupported, "mask"},
		{"palette with 2 samples", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 2, 8, SampleUint)
			r.Photometric = PhotoPalette
			r.ColorMap = make([]uint16, 768)
			return r
		}, ErrUnsupported, "palette"},
		{"palette 16bit", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 16, SampleUint)
			r.Photometric = PhotoPalette
			return r
		}, ErrUnsupported, "palette"},
		{"palette missing colormap", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 8, SampleUint)
			r.Photometric = PhotoPalette
			return r
		}, ErrCorrupt, "ColorMap"},
		{"palette short colormap", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 8, SampleUint)
			r.Photometric = PhotoPalette
			r.ColorMap = make([]uint16, 3*256-1)
			return r
		}, ErrCorrupt, "ColorMap"},
		{"palette 4bit short colormap", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 1, 4, SampleUint)
			r.Photometric = PhotoPalette
			r.ColorMap = make([]uint16, 3*16-1)
			return r
		}, ErrCorrupt, "ColorMap"},
		{"cmyk with 3 samples", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 3, 8, SampleUint)
			r.Photometric = PhotoCMYK
			return r
		}, ErrUnsupported, "CMYK"},
		{"cmyk 4bit", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 4, 4, SampleUint)
			r.Photometric = PhotoCMYK
			return r
		}, ErrUnsupported, "CMYK"},
		{"ycbcr 16bit", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 3, 16, SampleUint)
			r.Photometric = PhotoYCbCr
			return r
		}, ErrUnsupported, "YCbCr"},
		{"ycbcr 2 samples", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 2, 8, SampleUint)
			r.Photometric = PhotoYCbCr
			return r
		}, ErrUnsupported, "YCbCr"},
		{"ycbcr 4 samples", func(t *testing.T) *Raster {
			r := newRaster(t, 2, 2, 4, 8, SampleUint)
			r.Photometric = PhotoYCbCr
			return r
		}, ErrUnsupported, "YCbCr"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img, err := tc.raster(t).ToImage()
			if err == nil {
				t.Fatalf("ToImage succeeded with %T, want error", img)
			}
			if !errors.Is(err, tc.sentinel) {
				t.Errorf("error = %v, want %v", err, tc.sentinel)
			}
			if !strings.Contains(err.Error(), tc.msgSubstr) {
				t.Errorf("error %q does not mention %q", err, tc.msgSubstr)
			}
		})
	}
}

func TestToImageInconsistentRaster(t *testing.T) {
	base := func(t *testing.T) *Raster {
		return newTestRaster(t, 4, 3, 1, 8, PhotoMinIsBlack, []uint64{
			0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11,
		})
	}
	broken := []struct {
		name   string
		mutate func(r *Raster)
	}{
		{"stride too large", func(r *Raster) { r.Stride++ }},
		{"stride too small", func(r *Raster) { r.Stride-- }},
		{"stride zero", func(r *Raster) { r.Stride = 0 }},
		{"pix too short", func(r *Raster) { r.Pix = r.Pix[:len(r.Pix)-1] }},
		{"pix empty", func(r *Raster) { r.Pix = nil }},
		{"width zero", func(r *Raster) { r.Width = 0 }},
		{"width negative", func(r *Raster) { r.Width = -4 }},
		{"height zero", func(r *Raster) { r.Height = 0 }},
		{"height negative", func(r *Raster) { r.Height = -3 }},
		{"spp zero", func(r *Raster) { r.SamplesPerPixel = 0 }},
		{"spp mismatch", func(r *Raster) { r.SamplesPerPixel = 3 }},
		{"width larger than pix", func(r *Raster) { r.Width = 100 }},
		{"height larger than pix", func(r *Raster) { r.Height = 100 }},
		{"bits larger than pix", func(r *Raster) { r.BitsPerSample = 16 }},
	}
	for _, tc := range broken {
		t.Run(tc.name, func(t *testing.T) {
			r := base(t)
			tc.mutate(r)
			img, err := r.ToImage()
			if err == nil {
				t.Fatalf("ToImage succeeded with %T, want error", img)
			}
			if errors.Is(err, ErrUnsupported) {
				t.Fatalf("inconsistent layout reported as unsupported: %v", err)
			}
		})
	}

	// A Pix slice longer than Stride*Height is fine: only the prefix is used.
	r := base(t)
	r.Pix = append(r.Pix, 0xaa, 0xbb)
	img, err := r.ToImage()
	if err != nil {
		t.Fatalf("ToImage with oversized Pix: %v", err)
	}
	if g, ok := img.(*image.Gray); !ok || g.Pix[11] != 11 {
		t.Fatalf("unexpected image %T", img)
	}
}

// TestToImageTamperedRasters mutates decoded fixtures in ways a caller could
// and requires ToImage to return without panicking.
func TestToImageTamperedRasters(t *testing.T) {
	mutations := []func(r *Raster){
		func(r *Raster) { r.Stride++ },
		func(r *Raster) { r.Stride = 0 },
		func(r *Raster) { r.Pix = r.Pix[:len(r.Pix)/2] },
		func(r *Raster) { r.Pix = r.Pix[:0] },
		func(r *Raster) { r.Pix = append(r.Pix, 0) },
		func(r *Raster) { r.Width++ },
		func(r *Raster) { r.Width = 0 },
		func(r *Raster) { r.Height = 0 },
		func(r *Raster) { r.Height = 1 },
		func(r *Raster) { r.SamplesPerPixel++ },
		func(r *Raster) { r.SamplesPerPixel = 0 },
		func(r *Raster) { r.SamplesPerPixel = 7 },
		func(r *Raster) { r.BitsPerSample = 1 },
		func(r *Raster) { r.BitsPerSample = 2 },
		func(r *Raster) { r.BitsPerSample = 4 },
		func(r *Raster) { r.BitsPerSample = 8 },
		func(r *Raster) { r.BitsPerSample = 16 },
		func(r *Raster) { r.BitsPerSample = 24 },
		func(r *Raster) { r.BitsPerSample = 32 },
		func(r *Raster) { r.BitsPerSample = 64 },
		func(r *Raster) { r.SampleFormat = SampleInt },
		func(r *Raster) { r.SampleFormat = SampleFloat },
		func(r *Raster) { r.SampleFormat = SampleFormat(9) },
		func(r *Raster) { r.ExtraSamples = nil },
		func(r *Raster) { r.ExtraSamples = []uint16{ExtraAssociated} },
		func(r *Raster) { r.ExtraSamples = []uint16{ExtraUnassociated, ExtraUnspecified, 9} },
		func(r *Raster) { r.ColorMap = nil },
		func(r *Raster) { r.ColorMap = r.ColorMap[:len(r.ColorMap)/2] },
		func(r *Raster) { r.ColorMap = append(r.ColorMap, 1, 2, 3) },
		func(r *Raster) { r.Photometric = Photometric(99) },
		func(r *Raster) { r.Photometric = PhotoCIELab },
		func(r *Raster) { r.Photometric = PhotoPalette },
		func(r *Raster) { r.Photometric = PhotoYCbCr },
		func(r *Raster) { r.Photometric = PhotoCMYK },
		func(r *Raster) { r.Photometric = PhotoRGB },
		func(r *Raster) { r.Photometric = PhotoMinIsWhite },
	}
	for _, path := range globTIFs(t, fixtureDir) {
		data, meta := loadFixture(t, path)
		f, err := ParseBytes(data)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		r, err := f.IFDs[0].Decode()
		if err != nil {
			t.Fatalf("%s: Decode: %v", path, err)
		}
		if len(meta.Pages[0].Raw) == 0 {
			t.Fatalf("%s: missing metadata", path)
		}
		for _, mutate := range mutations {
			c := r.Clone()
			mutate(c)
			_, _ = c.ToImage()
		}
	}
}
