package tiff

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"testing"
)

func etDecodeSingle(t *testing.T, data []byte) (*File, *IFD, *Raster) {
	t.Helper()
	f := etParse(t, data)
	if len(f.IFDs) != 1 {
		t.Fatalf("got %d IFDs, want 1", len(f.IFDs))
	}
	return f, f.IFDs[0], etDecodeIFD(t, f, f.IFDs[0])
}

// etCheckImage verifies a decoded raster against the image it was encoded
// from. It doubles as the reference for each concrete conversion.
func etCheckImage(t *testing.T, m image.Image, r *Raster) {
	t.Helper()
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	if r.Width != w || r.Height != h {
		t.Fatalf("%T: decoded size %dx%d, want %dx%d", m, r.Width, r.Height, w, h)
	}
	var (
		spp    int
		bits   int
		photo  Photometric
		extras []uint16
		sample func(x, y, s int) uint64
	)
	be16 := func(pix []byte, off int) uint64 { return uint64(pix[off])<<8 | uint64(pix[off+1]) }
	switch m := m.(type) {
	case *image.Gray:
		spp, bits, photo = 1, 8, PhotoMinIsBlack
		sample = func(x, y, s int) uint64 { return uint64(m.Pix[m.PixOffset(b.Min.X+x, b.Min.Y+y)]) }
	case *image.Gray16:
		spp, bits, photo = 1, 16, PhotoMinIsBlack
		sample = func(x, y, s int) uint64 { return be16(m.Pix, m.PixOffset(b.Min.X+x, b.Min.Y+y)) }
	case *image.NRGBA:
		spp, bits, photo, extras = 4, 8, PhotoRGB, []uint16{ExtraUnassociated}
		sample = func(x, y, s int) uint64 { return uint64(m.Pix[m.PixOffset(b.Min.X+x, b.Min.Y+y)+s]) }
	case *image.RGBA:
		spp, bits, photo, extras = 4, 8, PhotoRGB, []uint16{ExtraAssociated}
		sample = func(x, y, s int) uint64 { return uint64(m.Pix[m.PixOffset(b.Min.X+x, b.Min.Y+y)+s]) }
	case *image.NRGBA64:
		spp, bits, photo, extras = 4, 16, PhotoRGB, []uint16{ExtraUnassociated}
		sample = func(x, y, s int) uint64 { return be16(m.Pix, m.PixOffset(b.Min.X+x, b.Min.Y+y)+2*s) }
	case *image.RGBA64:
		spp, bits, photo, extras = 4, 16, PhotoRGB, []uint16{ExtraAssociated}
		sample = func(x, y, s int) uint64 { return be16(m.Pix, m.PixOffset(b.Min.X+x, b.Min.Y+y)+2*s) }
	case *image.CMYK:
		spp, bits, photo = 4, 8, PhotoCMYK
		sample = func(x, y, s int) uint64 { return uint64(m.Pix[m.PixOffset(b.Min.X+x, b.Min.Y+y)+s]) }
	case *image.Paletted:
		spp, bits, photo = 1, 8, PhotoPalette
		sample = func(x, y, s int) uint64 { return uint64(m.Pix[m.PixOffset(b.Min.X+x, b.Min.Y+y)]) }
		if len(r.ColorMap) != 3*256 {
			t.Fatalf("Paletted: ColorMap has %d entries, want %d", len(r.ColorMap), 3*256)
		}
	default:
		// *image.YCbCr and any other image.Image are stored as 8-bit NRGBA.
		spp, bits, photo, extras = 4, 8, PhotoRGB, []uint16{ExtraUnassociated}
		sample = func(x, y, s int) uint64 {
			c := color.NRGBAModel.Convert(m.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			return uint64([4]uint8{c.R, c.G, c.B, c.A}[s])
		}
	}
	if r.SamplesPerPixel != spp || r.BitsPerSample != bits || r.SampleFormat != SampleUint || r.Photometric != photo || !slices.Equal(r.ExtraSamples, extras) {
		t.Fatalf("%T: decoded spp=%d bits=%d %v %v extras=%v, want spp=%d bits=%d uint %v extras=%v",
			m, r.SamplesPerPixel, r.BitsPerSample, r.SampleFormat, r.Photometric, r.ExtraSamples, spp, bits, photo, extras)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			for s := 0; s < spp; s++ {
				if got, want := r.Raw(x, y, s), sample(x, y, s); got != want {
					t.Fatalf("%T sample (%d,%d,%d) = %#x, want %#x", m, x, y, s, got, want)
				}
			}
		}
	}
}

type etSubImager interface {
	image.Image
	SubImage(r image.Rectangle) image.Image
}

func etImageTestCases() []struct {
	name string
	full image.Image
	sub  image.Rectangle
} {
	gray := image.NewGray(image.Rect(-3, 5, 14, 16))
	etRandPix(gray.Pix, 1)
	gray16 := image.NewGray16(image.Rect(7, -2, 20, 9))
	etRandPix(gray16.Pix, 2)
	nrgba := image.NewNRGBA(image.Rect(2, 3, 15, 12))
	etRandPix(nrgba.Pix, 3)
	nrgba64 := image.NewNRGBA64(image.Rect(-4, -4, 9, 7))
	etRandPix(nrgba64.Pix, 4)
	rgba := image.NewRGBA(image.Rect(1, 1, 12, 10))
	etRandPix(rgba.Pix, 5)
	rgba64 := image.NewRGBA64(image.Rect(0, 0, 11, 9))
	etRandPix(rgba64.Pix, 6)
	cmyk := image.NewCMYK(image.Rect(5, 2, 18, 11))
	etRandPix(cmyk.Pix, 7)
	pal := color.Palette{
		color.NRGBA{R: 0xff, G: 0x00, B: 0x00, A: 0xff},
		color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xffff},
		color.RGBA{R: 0x40, G: 0x80, B: 0xc0, A: 0xff},
		color.Gray{Y: 0x7f},
	}
	paletted := image.NewPaletted(image.Rect(2, 3, 9, 8), pal)
	for i := range paletted.Pix {
		paletted.Pix[i] = byte(i % len(pal))
	}
	ycbcr := image.NewYCbCr(image.Rect(-3, 5, 14, 16), image.YCbCrSubsampleRatio420)
	etRandPix(ycbcr.Y, 8)
	etRandPix(ycbcr.Cb, 9)
	etRandPix(ycbcr.Cr, 10)
	return []struct {
		name string
		full image.Image
		sub  image.Rectangle
	}{
		{"gray", gray, image.Rect(-2, 6, 10, 12)},
		{"gray16", gray16, image.Rect(9, 0, 15, 5)},
		{"nrgba", nrgba, image.Rect(4, 5, 12, 10)},
		{"nrgba64", nrgba64, image.Rect(-2, -1, 5, 4)},
		{"rgba", rgba, image.Rect(2, 2, 9, 7)},
		{"rgba64", rgba64, image.Rect(1, 1, 8, 6)},
		{"cmyk", cmyk, image.Rect(7, 4, 15, 9)},
		{"paletted", paletted, image.Rect(3, 4, 8, 7)},
		{"ycbcr", ycbcr, image.Rect(-1, 6, 9, 12)},
	}
}

func TestEncodeImageTypes(t *testing.T) {
	for _, tc := range etImageTestCases() {
		t.Run(tc.name+"/full", func(t *testing.T) {
			var buf bytes.Buffer
			if err := Encode(&buf, tc.full, &EncodeOptions{Compression: CompressionNone}); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			_, _, got := etDecodeSingle(t, buf.Bytes())
			etCheckImage(t, tc.full, got)
		})
		t.Run(tc.name+"/sub", func(t *testing.T) {
			sub := tc.full.(etSubImager).SubImage(tc.sub)
			if sub.Bounds() != tc.sub {
				t.Fatalf("SubImage bounds = %v, want %v", sub.Bounds(), tc.sub)
			}
			var buf bytes.Buffer
			if err := Encode(&buf, sub, &EncodeOptions{Compression: CompressionNone}); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			_, _, got := etDecodeSingle(t, buf.Bytes())
			etCheckImage(t, sub, got)
		})
	}
}

func TestEncodeImageTypeTags(t *testing.T) {
	want := map[string]struct {
		photo  Photometric
		spp    uint64
		bits   uint64
		extras []uint64
	}{
		"gray":     {PhotoMinIsBlack, 1, 8, nil},
		"gray16":   {PhotoMinIsBlack, 1, 16, nil},
		"nrgba":    {PhotoRGB, 4, 8, []uint64{uint64(ExtraUnassociated)}},
		"nrgba64":  {PhotoRGB, 4, 16, []uint64{uint64(ExtraUnassociated)}},
		"rgba":     {PhotoRGB, 4, 8, []uint64{uint64(ExtraAssociated)}},
		"rgba64":   {PhotoRGB, 4, 16, []uint64{uint64(ExtraAssociated)}},
		"cmyk":     {PhotoCMYK, 4, 8, nil},
		"paletted": {PhotoPalette, 1, 8, nil},
		"ycbcr":    {PhotoRGB, 4, 8, []uint64{uint64(ExtraUnassociated)}},
	}
	for _, tc := range etImageTestCases() {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := Encode(&buf, tc.full, &EncodeOptions{Compression: CompressionNone}); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			_, ifd, _ := etDecodeSingle(t, buf.Bytes())
			w := want[tc.name]
			etCheckUintTag(t, ifd, TagPhotometric, TypeShort, uint64(w.photo))
			etCheckUintTag(t, ifd, TagSamplesPerPixel, TypeShort, w.spp)
			bps := make([]uint64, w.spp)
			for i := range bps {
				bps[i] = w.bits
			}
			etCheckUintTag(t, ifd, TagBitsPerSample, TypeShort, bps...)
			sf := make([]uint64, w.spp)
			for i := range sf {
				sf[i] = uint64(SampleUint)
			}
			etCheckUintTag(t, ifd, TagSampleFormat, TypeShort, sf...)
			if w.extras == nil {
				etAbsent(t, ifd, TagExtraSamples)
			} else {
				etCheckUintTag(t, ifd, TagExtraSamples, TypeShort, w.extras...)
			}
		})
	}
}

func TestEncodeImagePalettedColorMap(t *testing.T) {
	pal := color.Palette{
		color.NRGBA{R: 0xff, G: 0x00, B: 0x00, A: 0xff},
		color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0x00}, // transparent: straight RGB kept
		color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xffff},
		color.RGBA{R: 0x40, G: 0x80, B: 0xc0, A: 0xff},
		color.Gray{Y: 0x7f},
	}
	img := image.NewPaletted(image.Rect(2, 3, 9, 8), pal)
	for i := range img.Pix {
		img.Pix[i] = byte(i % len(pal))
	}
	var buf bytes.Buffer
	if err := Encode(&buf, img, &EncodeOptions{Compression: CompressionNone}); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	_, ifd, got := etDecodeSingle(t, buf.Bytes())
	etCheckImage(t, img, got)
	etCheckEntryType(t, ifd, TagColorMap, TypeShort, 768)
	etCheckEntryType(t, ifd, TagPhotometric, TypeShort, 1)
	want := make([]uint64, 768)
	set := func(i int, r, g, b uint16) { want[i], want[256+i], want[512+i] = uint64(r), uint64(g), uint64(b) }
	set(0, 0xffff, 0, 0)
	set(1, 0x1010, 0x2020, 0x3030)
	set(2, 0x1234, 0x5678, 0x9abc)
	set(3, 0x4040, 0x8080, 0xc0c0)
	set(4, 0x7f7f, 0x7f7f, 0x7f7f)
	etCheckUintTag(t, ifd, TagColorMap, TypeShort, want...)
}

// etCustomImage is an image.Image that is not one of the standard library
// image types, forcing the generic NRGBA fallback.
type etCustomImage struct{ r image.Rectangle }

func (c etCustomImage) ColorModel() color.Model { return color.RGBAModel }
func (c etCustomImage) Bounds() image.Rectangle { return c.r }
func (c etCustomImage) At(x, y int) color.Color {
	switch (x + y) % 3 {
	case 0:
		return color.RGBA{R: 0x80, G: 0x40, B: 0x20, A: 0x40}
	case 1:
		return color.NRGBA{R: 0x11, G: 0x22, B: 0x33, A: 0x44}
	default:
		return color.NRGBA64{R: 0xabcd, G: 0x1234, B: 0x5678, A: 0x9abc}
	}
}

func TestEncodeImageCustomFallback(t *testing.T) {
	img := etCustomImage{image.Rect(10, -4, 17, 3)}
	var buf bytes.Buffer
	if err := Encode(&buf, img, &EncodeOptions{Compression: CompressionNone}); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	_, ifd, got := etDecodeSingle(t, buf.Bytes())
	etCheckUintTag(t, ifd, TagPhotometric, TypeShort, uint64(PhotoRGB))
	etCheckUintTag(t, ifd, TagBitsPerSample, TypeShort, 8, 8, 8, 8)
	etCheckUintTag(t, ifd, TagSamplesPerPixel, TypeShort, 4)
	etCheckUintTag(t, ifd, TagExtraSamples, TypeShort, uint64(ExtraUnassociated))
	etCheckImage(t, img, got)
}

// --- multi-page ---------------------------------------------------------------

func TestEncodeMultiPageStrips(t *testing.T) {
	var buf bytes.Buffer
	opts := &EncodeOptions{
		Compression:  CompressionNone,
		Order:        BigEndian,
		RowsPerStrip: 3,
		ExtraTags:    []Entry{NewStringEntry(TagSoftware, "simple-tiff multipage")},
	}
	enc := NewEncoder(&buf, opts)
	if buf.Len() != 0 {
		t.Fatalf("NewEncoder wrote %d bytes before Close", buf.Len())
	}
	gray := image.NewGray(image.Rect(0, 0, 11, 7))
	etRandPix(gray.Pix, 11)
	gray16 := image.NewGray16(image.Rect(-2, 4, 9, 15))
	etRandPix(gray16.Pix, 12)
	rgb16 := etNewRaster(t, 5, 4, 3, 16, SampleUint, PhotoRGB)
	flt := etNewRaster(t, 6, 2, 1, 32, SampleFloat, PhotoMinIsBlack)
	cmyk := image.NewCMYK(image.Rect(0, 0, 7, 5))
	etRandPix(cmyk.Pix, 13)
	nrgba := image.NewNRGBA(image.Rect(1, 1, 6, 8))
	etRandPix(nrgba.Pix, 14)

	for i, page := range []func() error{
		func() error { return enc.Encode(gray) },
		func() error { return enc.Encode(gray16) },
		func() error { return enc.EncodeRaster(rgb16) },
		func() error { return enc.EncodeRaster(flt) },
		func() error { return enc.Encode(cmyk) },
		func() error { return enc.Encode(nrgba) },
	} {
		if err := page(); err != nil {
			t.Fatalf("page %d: %v", i, err)
		}
		if buf.Len() != 0 {
			t.Fatalf("page %d: %d bytes written before Close", i, buf.Len())
		}
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	data := buf.Bytes()
	f := etParse(t, data)
	if f.Order != BigEndian || f.BigTIFF {
		t.Fatalf("file order=%v big=%v, want big-endian classic", f.Order, f.BigTIFF)
	}
	if len(f.IFDs) != 6 {
		t.Fatalf("got %d IFDs, want 6", len(f.IFDs))
	}
	for i, ifd := range f.IFDs {
		if s, ok := ifd.String(TagSoftware); !ok || s != "simple-tiff multipage" {
			t.Fatalf("page %d: Software = %q (ok=%v)", i, s, ok)
		}
		etCheckUintTag(t, ifd, TagRowsPerStrip, TypeLong, 3)
	}
	etCheckImage(t, gray, etDecodeIFD(t, f, f.IFDs[0]))
	etCheckImage(t, gray16, etDecodeIFD(t, f, f.IFDs[1]))
	etCheckRaster(t, etDecodeIFD(t, f, f.IFDs[2]), rgb16)
	etCheckRaster(t, etDecodeIFD(t, f, f.IFDs[3]), flt)
	etCheckImage(t, cmyk, etDecodeIFD(t, f, f.IFDs[4]))
	etCheckImage(t, nrgba, etDecodeIFD(t, f, f.IFDs[5]))
	if got := f.IFDs[0]; got.Get(TagPredictor) != nil {
		t.Fatalf("unexpected predictor on page 0")
	}
}

func TestEncodeMultiPageTilesBigTIFF(t *testing.T) {
	var buf bytes.Buffer
	opts := &EncodeOptions{Compression: CompressionNone, BigTIFF: true, Order: BigEndian, TileWidth: 16, TileHeight: 16}
	enc := NewEncoder(&buf, opts)
	nrgba := image.NewNRGBA(image.Rect(3, 3, 22, 15))
	etRandPix(nrgba.Pix, 21)
	gray1 := etNewRaster(t, 17, 33, 1, 1, SampleUint, PhotoMinIsBlack) // 2x3 tiles of 16x16
	pal := image.NewPaletted(image.Rect(0, 0, 5, 4), color.Palette{
		color.Black, color.White, color.NRGBA{R: 0x11, G: 0x22, B: 0x33, A: 0x44},
	})
	for i := range pal.Pix {
		pal.Pix[i] = byte(i % 3)
	}
	if err := enc.Encode(nrgba); err != nil {
		t.Fatalf("Encode nrgba: %v", err)
	}
	if err := enc.EncodeRaster(gray1); err != nil {
		t.Fatalf("EncodeRaster gray1: %v", err)
	}
	if err := enc.Encode(pal); err != nil {
		t.Fatalf("Encode paletted: %v", err)
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	f := etParse(t, buf.Bytes())
	if !f.BigTIFF || f.Order != BigEndian {
		t.Fatalf("file order=%v big=%v, want big-endian BigTIFF", f.Order, f.BigTIFF)
	}
	if len(f.IFDs) != 3 {
		t.Fatalf("got %d IFDs, want 3", len(f.IFDs))
	}
	etCheckEntryType(t, f.IFDs[0], TagTileOffsets, TypeLong8, 2*1)
	etCheckEntryType(t, f.IFDs[0], TagTileByteCounts, TypeLong8, 2*1)
	etCheckEntryType(t, f.IFDs[1], TagTileOffsets, TypeLong8, 2*3)
	etCheckEntryType(t, f.IFDs[2], TagTileOffsets, TypeLong8, 1)
	for i, ifd := range f.IFDs {
		etCheckUintTag(t, ifd, TagTileWidth, TypeLong, 16)
		etCheckUintTag(t, ifd, TagTileLength, TypeLong, 16)
		etAbsent(t, ifd, TagRowsPerStrip, TagStripOffsets, TagStripByteCounts)
		_ = i
	}
	etCheckImage(t, nrgba, etDecodeIFD(t, f, f.IFDs[0]))
	etCheckRaster(t, etDecodeIFD(t, f, f.IFDs[1]), gray1)
	etCheckImage(t, pal, etDecodeIFD(t, f, f.IFDs[2]))
}

func TestEncodeEncoderSnapshotsRaster(t *testing.T) {
	gray := etNewRaster(t, 33, 9, 1, 8, SampleUint, PhotoMinIsBlack)
	orig := gray.Clone()
	var buf bytes.Buffer
	enc := NewEncoder(&buf, &EncodeOptions{Compression: CompressionNone, RowsPerStrip: 4})
	if err := enc.EncodeRaster(gray); err != nil {
		t.Fatalf("EncodeRaster: %v", err)
	}
	for i := range gray.Pix {
		gray.Pix[i] ^= 0xff
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, _, got := etDecodeSingle(t, buf.Bytes())
	etCheckRaster(t, got, orig)
}
