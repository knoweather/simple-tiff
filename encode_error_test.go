package tiff

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"reflect"
	"strings"
	"testing"
)

func etUintEntry(t *testing.T, tag uint16, typ Type, vals ...uint64) Entry {
	t.Helper()
	e, err := NewUintEntry(tag, typ, vals...)
	if err != nil {
		t.Fatalf("NewUintEntry: %v", err)
	}
	return e
}

func etIntEntry(t *testing.T, tag uint16, typ Type, vals ...int64) Entry {
	t.Helper()
	e, err := NewIntEntry(tag, typ, vals...)
	if err != nil {
		t.Fatalf("NewIntEntry: %v", err)
	}
	return e
}

func etFloatEntry(t *testing.T, tag uint16, typ Type, vals ...float64) Entry {
	t.Helper()
	e, err := NewFloatEntry(tag, typ, vals...)
	if err != nil {
		t.Fatalf("NewFloatEntry: %v", err)
	}
	return e
}

func etRationalEntry(t *testing.T, tag uint16, typ Type, pairs ...[2]int64) Entry {
	t.Helper()
	e, err := NewRationalEntry(tag, typ, pairs...)
	if err != nil {
		t.Fatalf("NewRationalEntry: %v", err)
	}
	return e
}

func etBytesEntry(t *testing.T, tag uint16, typ Type, raw []byte) Entry {
	t.Helper()
	e, err := NewBytesEntry(tag, typ, raw)
	if err != nil {
		t.Fatalf("NewBytesEntry: %v", err)
	}
	return e
}

// --- ExtraTags -------------------------------------------------------------------

func TestEncodeExtraTags(t *testing.T) {
	entries := []Entry{
		etFloatEntry(t, TagModelPixelScale, TypeDouble, 0.5, 0.25, 0.0),
		etFloatEntry(t, TagModelTiepoint, TypeDouble, 0, 0, 0, 440720.0, 3751320.0, 0),
		etUintEntry(t, TagGeoKeyDirectory, TypeShort,
			1, 1, 0, 3,
			1024, 0, 1, 1,
			1025, 0, 1, 1,
			2048, 0, 1, 4326),
		NewStringEntry(TagGeoAsciiParams, "WGS 84|"),
		NewStringEntry(TagImageDescription, "simple-tiff encode test"),
		NewStringEntry(TagSoftware, "simple-tiff"),
		etRationalEntry(t, TagXResolution, TypeRational, [2]int64{300, 1}),
		etRationalEntry(t, TagYResolution, TypeRational, [2]int64{300, 1}),
		etBytesEntry(t, TagICCProfile, TypeByte, []byte{0, 1, 2, 3, 250, 255}),
		NewUndefinedEntry(TagXMP, []byte("<xmp/>")),
		etIntEntry(t, 65000, TypeSLong, -5),
		etFloatEntry(t, 65001, TypeFloat, 1.5, -2.25),
		etUintEntry(t, 65002, TypeByte, 1, 2, 3),
	}
	for _, big := range []bool{false, true} {
		for _, order := range []Order{LittleEndian, BigEndian} {
			name := fmt.Sprintf("big=%v/%v", big, order)
			t.Run(name, func(t *testing.T) {
				src := etNewRaster(t, 6, 4, 3, 8, SampleUint, PhotoRGB)
				opts := &EncodeOptions{Compression: CompressionNone, BigTIFF: big, Order: order, ExtraTags: entries}
				orig := *opts
				orig.ExtraTags = append([]Entry(nil), entries...)
				f, _ := etRoundTrip(t, src, opts)
				if !reflect.DeepEqual(*opts, orig) {
					t.Fatalf("EncodeOptions was mutated")
				}
				ifd := f.IFDs[0]
				for _, want := range entries {
					got := ifd.Get(want.Tag)
					if got == nil {
						t.Fatalf("missing extra tag %d", want.Tag)
					}
					if got.Type != want.Type || got.Count != want.Count || !bytes.Equal(got.Value, want.Value) {
						t.Fatalf("extra tag %d: got type %v count %d value %x, want type %v count %d value %x",
							want.Tag, got.Type, got.Count, got.Value, want.Type, want.Count, want.Value)
					}
				}
				scale, ok := ifd.Floats(TagModelPixelScale)
				if !ok || len(scale) != 3 || scale[0] != 0.5 || scale[1] != 0.25 || scale[2] != 0.0 {
					t.Fatalf("ModelPixelScale = %v (ok=%v), want [0.5 0.25 0]", scale, ok)
				}
				if s, ok := ifd.String(TagImageDescription); !ok || s != "simple-tiff encode test" {
					t.Fatalf("ImageDescription = %q (ok=%v)", s, ok)
				}
				if s, ok := ifd.String(TagGeoAsciiParams); !ok || s != "WGS 84|" {
					t.Fatalf("GeoAsciiParams = %q (ok=%v)", s, ok)
				}
				if v, ok := ifd.Float(TagXResolution); !ok || v != 300 {
					t.Fatalf("XResolution = %v (ok=%v), want 300", v, ok)
				}
				if v, ok := ifd.Int(65000); !ok || v != -5 {
					t.Fatalf("tag 65000 = %d (ok=%v), want -5", v, ok)
				}
			})
		}
	}
}

func TestEncodeExtraTagsOverrideNonReserved(t *testing.T) {
	src := etNewRaster(t, 4, 2, 4, 8, SampleUint, PhotoRGB) // would default ExtraSamples to [2]
	opts := &EncodeOptions{
		Compression: CompressionNone,
		ExtraTags: []Entry{
			etUintEntry(t, TagExtraSamples, TypeShort, uint64(ExtraAssociated)),
			NewStringEntry(TagImageDescription, "first"),
			NewStringEntry(TagImageDescription, "second"),
		},
	}
	f, _ := etRoundTrip(t, src, opts)
	ifd := f.IFDs[0]
	etCheckUintTag(t, ifd, TagExtraSamples, TypeShort, uint64(ExtraAssociated))
	if got, ok := ifd.String(TagImageDescription); !ok || got != "second" {
		t.Fatalf("ImageDescription = %q (ok=%v), want %q", got, ok, "second")
	}
}

func TestEncodeExtraTagsReserved(t *testing.T) {
	reserved := []uint16{
		TagImageWidth, TagImageLength, TagBitsPerSample, TagCompression, TagPhotometric,
		TagStripOffsets, TagSamplesPerPixel, TagRowsPerStrip, TagStripByteCounts,
		TagPlanarConfiguration, TagPredictor, TagTileWidth, TagTileLength,
		TagTileOffsets, TagTileByteCounts, TagSampleFormat,
		TagSubIFDs, TagExifIFD, TagGPSIFD, TagInteropIFD,
	}
	src := etNewRaster(t, 4, 2, 1, 8, SampleUint, PhotoMinIsBlack)
	for _, tag := range reserved {
		e := etUintEntry(t, tag, TypeLong, 1)
		var buf bytes.Buffer
		err := EncodeRaster(&buf, src, &EncodeOptions{Compression: CompressionNone, ExtraTags: []Entry{e}})
		if !errors.Is(err, ErrInvalidEntry) {
			t.Fatalf("tag %d: error = %v, want ErrInvalidEntry", tag, err)
		}
		if want := fmt.Sprintf("reserved tag %d", tag); !strings.Contains(err.Error(), want) {
			t.Fatalf("tag %d: error %q does not mention %q", tag, err, want)
		}
		if buf.Len() != 0 {
			t.Fatalf("tag %d: %d bytes written on error", tag, buf.Len())
		}
	}
}

// --- option and raster validation --------------------------------------------------

type etErrCase struct {
	name string
	r    *Raster
	opts *EncodeOptions
	want error
}

func TestEncodeOptionErrors(t *testing.T) {
	gray := etNewRaster(t, 4, 2, 1, 8, SampleUint, PhotoMinIsBlack)
	gray4 := etNewRaster(t, 4, 2, 1, 4, SampleUint, PhotoMinIsBlack)
	u32 := etNewRaster(t, 4, 2, 1, 32, SampleUint, PhotoMinIsBlack)
	f32 := etNewRaster(t, 4, 2, 1, 32, SampleFloat, PhotoMinIsBlack)
	longTag := etUintEntry(t, TagImageWidth, TypeLong, 1)
	badCount := Entry{Tag: TagSoftware, Type: TypeASCII, Count: 3, Value: []byte("ab")}
	badType := Entry{Tag: TagSoftware, Type: Type(99), Count: 0}
	cases := []etErrCase{
		{"predictor-without-compression", gray, &EncodeOptions{Compression: CompressionNone, Predictor: PredictorHorizontal}, ErrInvalidEntry},
		{"float-predictor-without-compression", f32, &EncodeOptions{Compression: CompressionNone, Predictor: PredictorFloat}, ErrInvalidEntry},
		{"horizontal-predictor-4bit", gray4, &EncodeOptions{Compression: CompressionDeflate, Predictor: PredictorHorizontal}, ErrUnsupported},
		{"float-predictor-uint32", u32, &EncodeOptions{Compression: CompressionDeflate, Predictor: PredictorFloat}, ErrUnsupported},
		{"unknown-predictor", gray, &EncodeOptions{Compression: CompressionDeflate, Predictor: Predictor(4)}, ErrUnsupported},
		{"compression-ccitt", gray, &EncodeOptions{Compression: CompressionCCITTG4}, ErrUnsupported},
		{"compression-jpeg", gray, &EncodeOptions{Compression: CompressionJPEG}, ErrUnsupported},
		{"compression-unknown", gray, &EncodeOptions{Compression: Compression(999)}, ErrUnsupported},
		{"tile-width-only", gray, &EncodeOptions{Compression: CompressionNone, TileWidth: 16}, ErrInvalidEntry},
		{"tile-height-only", gray, &EncodeOptions{Compression: CompressionNone, TileHeight: 16}, ErrInvalidEntry},
		{"tile-not-multiple-of-16", gray, &EncodeOptions{Compression: CompressionNone, TileWidth: 24, TileHeight: 16}, ErrInvalidEntry},
		{"tile-too-small", gray, &EncodeOptions{Compression: CompressionNone, TileWidth: 8, TileHeight: 8}, ErrInvalidEntry},
		{"tile-negative", gray, &EncodeOptions{Compression: CompressionNone, TileWidth: -16, TileHeight: -16}, ErrInvalidEntry},
		{"rows-per-strip-negative", gray, &EncodeOptions{Compression: CompressionNone, RowsPerStrip: -1}, ErrInvalidEntry},
		{"invalid-planar", gray, &EncodeOptions{Compression: CompressionNone, Planar: 3}, ErrInvalidEntry},
		{"invalid-order", gray, &EncodeOptions{Compression: CompressionNone, Order: 2}, ErrInvalidEntry},
		{"zlib-level-high", gray, &EncodeOptions{Compression: CompressionDeflate, ZlibLevel: 10}, ErrInvalidEntry},
		{"zlib-level-low", gray, &EncodeOptions{Compression: CompressionDeflate, ZlibLevel: -2}, ErrInvalidEntry},
		{"reserved-extra-tag", gray, &EncodeOptions{Compression: CompressionNone, ExtraTags: []Entry{longTag}}, ErrInvalidEntry},
		{"extra-tag-count-mismatch", gray, &EncodeOptions{Compression: CompressionNone, ExtraTags: []Entry{badCount}}, ErrInvalidEntry},
		{"extra-tag-unknown-type", gray, &EncodeOptions{Compression: CompressionNone, ExtraTags: []Entry{badType}}, ErrInvalidEntry},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := EncodeRaster(&buf, tc.r, tc.opts)
			if !errors.Is(err, tc.want) {
				t.Fatalf("EncodeRaster error = %v, want %v", err, tc.want)
			}
			if buf.Len() != 0 {
				t.Fatalf("EncodeRaster wrote %d bytes on error", buf.Len())
			}
			// The same options fail through an Encoder and stay sticky.
			enc := NewEncoder(&buf, tc.opts)
			err1 := enc.EncodeRaster(tc.r)
			if !errors.Is(err1, tc.want) {
				t.Fatalf("Encoder.EncodeRaster error = %v, want %v", err1, tc.want)
			}
			if err2 := enc.EncodeRaster(gray); err2 != err1 {
				t.Fatalf("second Encoder.EncodeRaster = %v, want first error %v", err2, err1)
			}
			if err3 := enc.Close(); err3 != err1 {
				t.Fatalf("Encoder.Close = %v, want first error %v", err3, err1)
			}
			if buf.Len() != 0 {
				t.Fatalf("Encoder wrote %d bytes on error", buf.Len())
			}
		})
	}
}

func TestEncodeRasterValidation(t *testing.T) {
	base := etNewRaster(t, 4, 3, 1, 8, SampleUint, PhotoMinIsBlack)
	mut := func(f func(r *Raster)) *Raster {
		r := base.Clone()
		f(r)
		return r
	}
	mk := func(w, h, spp, bits int, format SampleFormat, photo Photometric) *Raster {
		r, err := NewRaster(w, h, spp, bits, format)
		if err != nil {
			t.Fatalf("NewRaster: %v", err)
		}
		r.Photometric = photo
		return r
	}
	none := &EncodeOptions{Compression: CompressionNone}
	cases := []etErrCase{
		{"nil-raster", nil, none, ErrInvalidEntry},
		{"zero-width", mut(func(r *Raster) { r.Width = 0 }), none, ErrInvalidEntry},
		{"negative-height", mut(func(r *Raster) { r.Height = -1 }), none, ErrInvalidEntry},
		{"zero-spp", mut(func(r *Raster) { r.SamplesPerPixel = 0 }), none, ErrInvalidEntry},
		{"spp-over-65535", mut(func(r *Raster) { r.SamplesPerPixel = 70000 }), none, ErrInvalidEntry},
		{"bits-3", mut(func(r *Raster) { r.BitsPerSample = 3 }), none, ErrInvalidEntry},
		{"bits-0", mut(func(r *Raster) { r.BitsPerSample = 0 }), none, ErrInvalidEntry},
		{"bits-128", mut(func(r *Raster) { r.BitsPerSample = 128 }), none, ErrInvalidEntry},
		{"format-0", mut(func(r *Raster) { r.SampleFormat = 0 }), none, ErrInvalidEntry},
		{"format-undefined", mut(func(r *Raster) { r.SampleFormat = SampleUndefined }), none, ErrInvalidEntry},
		{"format-5", mut(func(r *Raster) { r.SampleFormat = 5 }), none, ErrInvalidEntry},
		{"float-16bit", &Raster{Width: 2, Height: 1, SamplesPerPixel: 1, BitsPerSample: 16, SampleFormat: SampleFloat, Photometric: PhotoMinIsBlack, Stride: 4, Pix: make([]byte, 4)}, none, ErrInvalidEntry},
		{"int-4bit", &Raster{Width: 2, Height: 1, SamplesPerPixel: 1, BitsPerSample: 4, SampleFormat: SampleInt, Photometric: PhotoMinIsBlack, Stride: 1, Pix: []byte{0}}, none, ErrInvalidEntry},
		{"stride-too-large", mut(func(r *Raster) { r.Stride = 5 }), none, ErrInvalidEntry},
		{"stride-too-small", mut(func(r *Raster) { r.Stride = 3 }), none, ErrInvalidEntry},
		{"stride-zero", mut(func(r *Raster) { r.Stride = 0 }), none, ErrInvalidEntry},
		{"pix-too-short", mut(func(r *Raster) { r.Pix = r.Pix[:len(r.Pix)-1] }), none, ErrInvalidEntry},
		{"pix-nil", mut(func(r *Raster) { r.Pix = nil }), none, ErrInvalidEntry},
		{"rgb-spp2", mk(4, 3, 2, 8, SampleUint, PhotoRGB), none, ErrInvalidEntry},
		{"gray-spp3", mk(4, 3, 3, 8, SampleUint, PhotoMinIsBlack), none, ErrInvalidEntry},
		{"miniswhite-spp3", mk(4, 3, 3, 8, SampleUint, PhotoMinIsWhite), none, ErrInvalidEntry},
		{"cmyk-spp3", mk(4, 3, 3, 8, SampleUint, PhotoCMYK), none, ErrInvalidEntry},
		{"palette-spp2", mk(4, 3, 2, 8, SampleUint, PhotoPalette), none, ErrInvalidEntry},
		{"palette-16bit", mk(4, 3, 1, 16, SampleUint, PhotoPalette), none, ErrInvalidEntry},
		{"palette-colormap-wrong-length", func() *Raster {
			r := mk(4, 3, 1, 8, SampleUint, PhotoPalette)
			r.ColorMap = make([]uint16, 48)
			return r
		}(), none, ErrInvalidEntry},
		{"palette-colormap-nil", mk(4, 3, 1, 8, SampleUint, PhotoPalette), none, ErrInvalidEntry},
		{"extra-samples-too-many", func() *Raster { r := mk(4, 3, 4, 8, SampleUint, PhotoRGB); r.ExtraSamples = []uint16{1, 2}; return r }(), none, ErrInvalidEntry},
		{"extra-samples-too-few", func() *Raster {
			r := mk(4, 3, 5, 8, SampleUint, PhotoRGB)
			r.ExtraSamples = []uint16{2}
			return r
		}(), none, ErrInvalidEntry},
		{"extra-samples-on-gray", func() *Raster {
			r := mk(4, 3, 1, 8, SampleUint, PhotoMinIsBlack)
			r.ExtraSamples = []uint16{2}
			return r
		}(), none, ErrInvalidEntry},
		{"extra-samples-on-cmyk", func() *Raster { r := mk(4, 3, 4, 8, SampleUint, PhotoCMYK); r.ExtraSamples = []uint16{2}; return r }(), none, ErrInvalidEntry},
		{"mask-spp2", mk(4, 3, 2, 8, SampleUint, PhotoMask), none, ErrInvalidEntry},
		{"mask-32bit", mk(4, 3, 1, 32, SampleUint, PhotoMask), none, ErrInvalidEntry},
		{"ycbcr", mk(4, 3, 3, 8, SampleUint, PhotoYCbCr), none, ErrUnsupported},
		{"cielab", mk(4, 3, 3, 8, SampleUint, PhotoCIELab), none, ErrUnsupported},
		{"photometric-99", mk(4, 3, 1, 8, SampleUint, Photometric(99)), none, ErrUnsupported},
	}
	if math.MaxInt > math.MaxUint32 {
		huge := &Raster{Width: int(math.MaxUint32) + 1, Height: 1, SamplesPerPixel: 1, BitsPerSample: 8, SampleFormat: SampleUint, Photometric: PhotoMinIsBlack}
		cases = append(cases, etErrCase{"width-over-32-bit", huge, none, ErrTooLarge})
		hugeTall := &Raster{Width: 1, Height: int(math.MaxUint32) + 1, SamplesPerPixel: 1, BitsPerSample: 8, SampleFormat: SampleUint, Photometric: PhotoMinIsBlack}
		cases = append(cases, etErrCase{"height-over-32-bit", hugeTall, none, ErrTooLarge})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := EncodeRaster(&buf, tc.r, tc.opts)
			if !errors.Is(err, tc.want) {
				t.Fatalf("EncodeRaster error = %v, want %v", err, tc.want)
			}
			if buf.Len() != 0 {
				t.Fatalf("EncodeRaster wrote %d bytes on error", buf.Len())
			}
		})
	}
}

func TestEncodeRasterOversizedPixBuffer(t *testing.T) {
	src := etNewRaster(t, 5, 3, 1, 8, SampleUint, PhotoMinIsBlack)
	r := src.Clone()
	r.Pix = append(r.Pix, 0xaa, 0xbb, 0xcc)
	data := etEncodeBytes(t, r, &EncodeOptions{Compression: CompressionNone})
	_, _, got := etDecodeSingle(t, data)
	etCheckRaster(t, got, src)
}

func TestEncodeZlibLevelIgnoredWithoutDeflate(t *testing.T) {
	src := etNewRaster(t, 9, 5, 1, 8, SampleUint, PhotoMinIsBlack)
	etRoundTrip(t, src, &EncodeOptions{Compression: CompressionNone, ZlibLevel: 42})
	etRoundTrip(t, src, &EncodeOptions{Compression: CompressionNone, ZlibLevel: -7})
}

// --- image errors -------------------------------------------------------------------

func TestEncodeImageErrors(t *testing.T) {
	opts := &EncodeOptions{Compression: CompressionNone}
	var typedNil *image.Gray
	shortPix := &image.Gray{Pix: make([]byte, 3), Stride: 4, Rect: image.Rect(0, 0, 4, 2)}
	shortPix16 := &image.Gray16{Pix: make([]byte, 5), Stride: 8, Rect: image.Rect(0, 0, 4, 1)}
	badStride := &image.NRGBA{Pix: make([]byte, 5), Stride: 4, Rect: image.Rect(0, 0, 3, 2)} // needs 12-byte rows
	cases := []struct {
		name string
		img  image.Image
	}{
		{"nil", nil},
		{"typed-nil", typedNil},
		{"empty-gray", image.NewGray(image.Rect(0, 0, 0, 0))},
		{"empty-rgba-offset", image.NewRGBA(image.Rect(5, 5, 5, 9))},
		{"empty-subimage", image.NewNRGBA(image.Rect(0, 0, 6, 6)).SubImage(image.Rect(2, 2, 2, 5))},
		{"short-pix-gray", shortPix},
		{"short-pix-gray16", shortPix16},
		{"bad-stride-nrgba", badStride},
		{"short-pix-cmyk", &image.CMYK{Pix: make([]byte, 3), Stride: 4, Rect: image.Rect(0, 0, 4, 1)}},
		{"short-pix-paletted", &image.Paletted{Pix: make([]byte, 2), Stride: 4, Rect: image.Rect(0, 0, 4, 2), Palette: color.Palette{color.Black}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := Encode(&buf, tc.img, opts); !errors.Is(err, ErrInvalidEntry) {
				t.Fatalf("Encode error = %v, want ErrInvalidEntry", err)
			}
			if buf.Len() != 0 {
				t.Fatalf("Encode wrote %d bytes on error", buf.Len())
			}
		})
	}
}

// --- encoder lifecycle ----------------------------------------------------------------

var errETWriteFail = errors.New("et: simulated write failure")

type etFailWriter struct{ limit int }

func (w *etFailWriter) Write(p []byte) (int, error) {
	if w.limit <= 0 {
		return 0, errETWriteFail
	}
	if len(p) > w.limit {
		n := w.limit
		w.limit = 0
		return n, errETWriteFail
	}
	w.limit -= len(p)
	return len(p), nil
}

func TestEncodeEncoderStickyError(t *testing.T) {
	gray := etNewRaster(t, 9, 5, 1, 8, SampleUint, PhotoMinIsBlack)
	t.Run("invalid-page", func(t *testing.T) {
		var buf bytes.Buffer
		enc := NewEncoder(&buf, &EncodeOptions{Compression: CompressionNone})
		if err := enc.EncodeRaster(gray); err != nil {
			t.Fatalf("EncodeRaster: %v", err)
		}
		badErr := enc.EncodeRaster(&Raster{})
		if !errors.Is(badErr, ErrInvalidEntry) {
			t.Fatalf("invalid page error = %v, want ErrInvalidEntry", badErr)
		}
		if err := enc.EncodeRaster(gray); err != badErr {
			t.Fatalf("later EncodeRaster = %v, want sticky %v", err, badErr)
		}
		if err := enc.Encode(image.NewGray(image.Rect(0, 0, 3, 3))); err != badErr {
			t.Fatalf("Encode after error = %v, want sticky %v", err, badErr)
		}
		if err := enc.Close(); err != badErr {
			t.Fatalf("Close = %v, want sticky %v", err, badErr)
		}
		if err := enc.Close(); err != badErr {
			t.Fatalf("second Close = %v, want sticky %v", err, badErr)
		}
		if buf.Len() != 0 {
			t.Fatalf("encoder with sticky error wrote %d bytes", buf.Len())
		}
	})
	t.Run("no-pages", func(t *testing.T) {
		var buf bytes.Buffer
		enc := NewEncoder(&buf, &EncodeOptions{Compression: CompressionNone})
		err1 := enc.Close()
		if err1 == nil || !strings.Contains(err1.Error(), "no pages") {
			t.Fatalf("Close without pages = %v, want a no-pages error", err1)
		}
		if err2 := enc.Close(); err2 != err1 {
			t.Fatalf("second Close = %v, want %v", err2, err1)
		}
		if buf.Len() != 0 {
			t.Fatalf("wrote %d bytes", buf.Len())
		}
	})
	t.Run("nil-writer", func(t *testing.T) {
		enc := NewEncoder(nil, &EncodeOptions{Compression: CompressionNone})
		err1 := enc.EncodeRaster(gray)
		if err1 == nil {
			t.Fatal("EncodeRaster with nil writer succeeded")
		}
		if err2 := enc.Close(); err2 != err1 {
			t.Fatalf("Close = %v, want %v", err2, err1)
		}
		if err := Encode(nil, image.NewGray(image.Rect(0, 0, 3, 3)), &EncodeOptions{Compression: CompressionNone}); err == nil {
			t.Fatal("Encode with nil writer succeeded")
		}
	})
	t.Run("write-failure", func(t *testing.T) {
		enc := NewEncoder(&etFailWriter{limit: 20}, &EncodeOptions{Compression: CompressionNone})
		if err := enc.EncodeRaster(gray); err != nil {
			t.Fatalf("EncodeRaster: %v", err)
		}
		err1 := enc.Close()
		if !errors.Is(err1, errETWriteFail) {
			t.Fatalf("Close = %v, want write failure", err1)
		}
		if err2 := enc.Close(); err2 != err1 {
			t.Fatalf("second Close = %v, want %v", err2, err1)
		}
	})
	t.Run("options-error", func(t *testing.T) {
		var buf bytes.Buffer
		enc := NewEncoder(&buf, &EncodeOptions{Compression: CompressionCCITT1D})
		err1 := enc.Encode(image.NewGray(image.Rect(0, 0, 3, 3)))
		if !errors.Is(err1, ErrUnsupported) {
			t.Fatalf("Encode error = %v, want ErrUnsupported", err1)
		}
		if err := enc.EncodeRaster(gray); err != err1 {
			t.Fatalf("EncodeRaster = %v, want %v", err, err1)
		}
		if err := enc.Close(); err != err1 {
			t.Fatalf("Close = %v, want %v", err, err1)
		}
		if buf.Len() != 0 {
			t.Fatalf("wrote %d bytes", buf.Len())
		}
	})
	t.Run("encode-after-close", func(t *testing.T) {
		var buf bytes.Buffer
		enc := NewEncoder(&buf, &EncodeOptions{Compression: CompressionNone})
		if err := enc.EncodeRaster(gray); err != nil {
			t.Fatalf("EncodeRaster: %v", err)
		}
		if err := enc.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		size := buf.Len()
		if err := enc.EncodeRaster(gray); err == nil {
			t.Fatal("EncodeRaster after Close succeeded")
		}
		if err := enc.Encode(image.NewGray(image.Rect(0, 0, 3, 3))); err == nil {
			t.Fatal("Encode after Close succeeded")
		}
		if err := enc.Close(); err != nil {
			t.Fatalf("Close after successful Close = %v, want nil", err)
		}
		if buf.Len() != size {
			t.Fatalf("closed encoder changed output: %d -> %d bytes", size, buf.Len())
		}
	})
}

func TestEncodeOptionsNotMutated(t *testing.T) {
	gray := etNewRaster(t, 8, 6, 1, 8, SampleUint, PhotoMinIsBlack)
	opts := &EncodeOptions{
		Compression:  CompressionNone,
		Order:        BigEndian,
		RowsPerStrip: 2,
		Planar:       PlanarChunky,
		ZlibLevel:    7,
		ExtraTags:    []Entry{NewStringEntry(TagSoftware, "x")},
	}
	orig := *opts
	orig.ExtraTags = append([]Entry(nil), opts.ExtraTags...)
	var buf bytes.Buffer
	if err := EncodeRaster(&buf, gray, opts); err != nil {
		t.Fatalf("EncodeRaster: %v", err)
	}
	if !reflect.DeepEqual(*opts, orig) {
		t.Fatalf("EncodeOptions mutated: got %+v, want %+v", *opts, orig)
	}
}
