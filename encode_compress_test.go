package tiff

import (
	"bytes"
	"fmt"
	"image"
	"testing"
)

// The tests in this file exercise the codec teammate's compressBlock,
// applyPredictor, decompressBlock and undoPredictor. Against the temporary
// worktree codec stub (which only implements CompressionNone / PredictorNone)
// they fail with ErrUnsupported; they pass once the real codec is merged.

func TestEncodeCompressedMatrix(t *testing.T) {
	none, horiz, flt := PredictorNone, PredictorHorizontal, PredictorFloat
	type variant struct {
		name  string
		make  func() *Raster
		preds []Predictor
	}
	variants := []variant{
		{"gray8", func() *Raster { return etNewRaster(t, 19, 13, 1, 8, SampleUint, PhotoMinIsBlack) }, []Predictor{none, horiz}},
		{"gray16", func() *Raster { return etNewRaster(t, 19, 13, 1, 16, SampleUint, PhotoMinIsBlack) }, []Predictor{none, horiz}},
		{"rgb8", func() *Raster { return etNewRaster(t, 19, 13, 3, 8, SampleUint, PhotoRGB) }, []Predictor{none, horiz}},
		{"rgb16", func() *Raster { return etNewRaster(t, 19, 13, 3, 16, SampleUint, PhotoRGB) }, []Predictor{none, horiz}},
		{"gray32int", func() *Raster { return etNewRaster(t, 11, 7, 1, 32, SampleInt, PhotoMinIsBlack) }, []Predictor{none, horiz}},
		{"gray32float", func() *Raster { return etNewRaster(t, 11, 7, 1, 32, SampleFloat, PhotoMinIsBlack) }, []Predictor{none, horiz, flt}},
		{"gray64float", func() *Raster { return etNewRaster(t, 11, 7, 1, 64, SampleFloat, PhotoMinIsBlack) }, []Predictor{none, horiz, flt}},
		{"rgb64int", func() *Raster { return etNewRaster(t, 7, 5, 3, 64, SampleInt, PhotoRGB) }, []Predictor{none, horiz}},
	}
	check := func(t *testing.T, r *Raster, opts *EncodeOptions) {
		t.Helper()
		f, _ := etRoundTrip(t, r, opts)
		ifd := f.IFDs[0]
		etCheckUintTag(t, ifd, TagCompression, TypeShort, uint64(opts.Compression))
		if opts.Predictor == 0 || opts.Predictor == PredictorNone {
			etAbsent(t, ifd, TagPredictor)
		} else {
			etCheckUintTag(t, ifd, TagPredictor, TypeShort, uint64(opts.Predictor))
		}
	}
	for _, v := range variants {
		for _, pred := range v.preds {
			for _, order := range []Order{LittleEndian, BigEndian} {
				t.Run(fmt.Sprintf("deflate/%s/%v/%v", v.name, pred, order), func(t *testing.T) {
					check(t, v.make(), &EncodeOptions{Compression: CompressionDeflate, Predictor: pred, Order: order})
				})
			}
		}
	}
	others := []struct {
		name string
		make func() *Raster
		opts EncodeOptions
	}{
		{"lzw/gray8", func() *Raster { return etNewRaster(t, 19, 13, 1, 8, SampleUint, PhotoMinIsBlack) }, EncodeOptions{Compression: CompressionLZW}},
		{"lzw/rgb16-horizontal", func() *Raster { return etNewRaster(t, 19, 13, 3, 16, SampleUint, PhotoRGB) }, EncodeOptions{Compression: CompressionLZW, Predictor: horiz, RowsPerStrip: 4}},
		{"lzw/float32-float", func() *Raster { return etNewRaster(t, 11, 7, 1, 32, SampleFloat, PhotoMinIsBlack) }, EncodeOptions{Compression: CompressionLZW, Predictor: flt}},
		{"packbits/gray8", func() *Raster { return etNewRaster(t, 19, 13, 1, 8, SampleUint, PhotoMinIsBlack) }, EncodeOptions{Compression: CompressionPackBits}},
		{"packbits/gray16-horizontal", func() *Raster { return etNewRaster(t, 19, 13, 1, 16, SampleUint, PhotoMinIsBlack) }, EncodeOptions{Compression: CompressionPackBits, Predictor: horiz, RowsPerStrip: 3}},
		{"packbits/float64-float", func() *Raster { return etNewRaster(t, 11, 7, 1, 64, SampleFloat, PhotoMinIsBlack) }, EncodeOptions{Compression: CompressionPackBits, Predictor: flt}},
	}
	for _, tc := range others {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			check(t, tc.make(), &opts)
		})
	}
}

func TestEncodeCompressedLayouts(t *testing.T) {
	rgb16 := func() *Raster { return etNewRaster(t, 37, 21, 3, 16, SampleUint, PhotoRGB) }
	rgb4 := func() *Raster { return etNewRaster(t, 13, 9, 3, 4, SampleUint, PhotoRGB) }
	gray2 := func() *Raster { return etNewRaster(t, 19, 9, 1, 2, SampleUint, PhotoMinIsBlack) }
	gray1 := func() *Raster { return etNewRaster(t, 37, 21, 1, 1, SampleUint, PhotoMinIsBlack) }
	flt64 := func() *Raster { return etNewRaster(t, 9, 7, 2, 64, SampleFloat, PhotoMinIsBlack) }
	flt32 := func() *Raster { return etNewRaster(t, 21, 17, 3, 32, SampleFloat, PhotoRGB) }
	cases := []struct {
		name string
		make func() *Raster
		opts EncodeOptions
	}{
		{"strips-multi", rgb16, EncodeOptions{RowsPerStrip: 5}},
		{"strips-multi-horizontal", rgb16, EncodeOptions{RowsPerStrip: 5, Predictor: PredictorHorizontal}},
		{"strips-planar", rgb16, EncodeOptions{Planar: PlanarSeparate, RowsPerStrip: 4}},
		{"strips-planar-horizontal-be", rgb16, EncodeOptions{Planar: PlanarSeparate, RowsPerStrip: 4, Predictor: PredictorHorizontal, Order: BigEndian}},
		{"tiles-chunky", rgb16, EncodeOptions{TileWidth: 16, TileHeight: 16}},
		{"tiles-chunky-horizontal-bigtiff-be", rgb16, EncodeOptions{TileWidth: 16, TileHeight: 16, Predictor: PredictorHorizontal, BigTIFF: true, Order: BigEndian}},
		{"tiles-planar", rgb16, EncodeOptions{Planar: PlanarSeparate, TileWidth: 16, TileHeight: 32}},
		{"tiles-planar-horizontal", rgb16, EncodeOptions{Planar: PlanarSeparate, TileWidth: 16, TileHeight: 32, Predictor: PredictorHorizontal}},
		{"strips-planar-rgb4", rgb4, EncodeOptions{Planar: PlanarSeparate, RowsPerStrip: 3}},
		{"tiles-planar-rgb4", rgb4, EncodeOptions{Planar: PlanarSeparate, TileWidth: 16, TileHeight: 16}},
		{"tiles-chunky-gray2", gray2, EncodeOptions{TileWidth: 16, TileHeight: 16}},
		{"strips-float64-be-floatpred", flt64, EncodeOptions{RowsPerStrip: 3, Order: BigEndian, Predictor: PredictorFloat}},
		{"tiles-float32-floatpred", flt32, EncodeOptions{TileWidth: 16, TileHeight: 16, Predictor: PredictorFloat}},
		{"tiles-chunky-gray1-packbits", gray1, EncodeOptions{Compression: CompressionPackBits, TileWidth: 16, TileHeight: 16}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			if opts.Compression == 0 {
				opts.Compression = CompressionDeflate
			}
			etRoundTrip(t, tc.make(), &opts)
		})
	}
}

func TestEncodeDefaults(t *testing.T) {
	gray := etNewRaster(t, 9, 5, 1, 8, SampleUint, PhotoMinIsBlack)
	for _, tc := range []struct {
		name string
		opts *EncodeOptions
	}{
		{"nil", nil},
		{"zero", &EncodeOptions{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := etRoundTrip(t, gray, tc.opts)
			if f.Order != LittleEndian || f.BigTIFF {
				t.Fatalf("defaults: order=%v big=%v, want little-endian classic", f.Order, f.BigTIFF)
			}
			ifd := f.IFDs[0]
			etCheckUintTag(t, ifd, TagCompression, TypeShort, uint64(CompressionDeflate))
			etCheckUintTag(t, ifd, TagPlanarConfiguration, TypeShort, uint64(PlanarChunky))
			etCheckUintTag(t, ifd, TagRowsPerStrip, TypeLong, 5)
			etAbsent(t, ifd, TagPredictor, TagExtraSamples, TagTileWidth)
		})
	}
	var buf bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 7, 4))
	etRandPix(img.Pix, 5)
	if err := Encode(&buf, img, nil); err != nil {
		t.Fatalf("Encode(img, nil): %v", err)
	}
	_, ifd, got := etDecodeSingle(t, buf.Bytes())
	etCheckUintTag(t, ifd, TagCompression, TypeShort, uint64(CompressionDeflate))
	etCheckImage(t, img, got)
}

func TestEncodeOldDeflateNormalized(t *testing.T) {
	gray := etNewRaster(t, 9, 5, 1, 8, SampleUint, PhotoMinIsBlack)
	f, _ := etRoundTrip(t, gray, &EncodeOptions{Compression: CompressionOldDeflate})
	etCheckUintTag(t, f.IFDs[0], TagCompression, TypeShort, uint64(CompressionDeflate))
}

func TestEncodeZlibLevels(t *testing.T) {
	gray := etNewRaster(t, 33, 17, 1, 8, SampleUint, PhotoMinIsBlack)
	for _, lvl := range []int{-1, 1, 5, 9} {
		t.Run(fmt.Sprintf("level=%d", lvl), func(t *testing.T) {
			f, _ := etRoundTrip(t, gray, &EncodeOptions{Compression: CompressionDeflate, ZlibLevel: lvl})
			etCheckUintTag(t, f.IFDs[0], TagCompression, TypeShort, uint64(CompressionDeflate))
		})
	}
	t.Run("level9-tiles-horizontal", func(t *testing.T) {
		rgb16 := etNewRaster(t, 37, 21, 3, 16, SampleUint, PhotoRGB)
		etRoundTrip(t, rgb16, &EncodeOptions{Compression: CompressionDeflate, Predictor: PredictorHorizontal, ZlibLevel: 9, TileWidth: 16, TileHeight: 16})
	})
}

func TestEncodeCompressedMultiPage(t *testing.T) {
	var buf bytes.Buffer
	opts := &EncodeOptions{Compression: CompressionDeflate, Predictor: PredictorHorizontal, TileWidth: 16, TileHeight: 16, BigTIFF: true, Order: BigEndian}
	enc := NewEncoder(&buf, opts)
	p1 := image.NewNRGBA(image.Rect(0, 0, 21, 19))
	etRandPix(p1.Pix, 31)
	p2 := etNewRaster(t, 9, 5, 3, 16, SampleUint, PhotoRGB)
	if err := enc.Encode(p1); err != nil {
		t.Fatalf("Encode page 0: %v", err)
	}
	if err := enc.EncodeRaster(p2); err != nil {
		t.Fatalf("EncodeRaster page 1: %v", err)
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	f := etParse(t, buf.Bytes())
	if len(f.IFDs) != 2 {
		t.Fatalf("got %d IFDs, want 2", len(f.IFDs))
	}
	for i, ifd := range f.IFDs {
		etCheckUintTag(t, ifd, TagPredictor, TypeShort, uint64(PredictorHorizontal))
		etCheckUintTag(t, ifd, TagCompression, TypeShort, uint64(CompressionDeflate))
		_ = i
	}
	etCheckImage(t, p1, etDecodeIFD(t, f, f.IFDs[0]))
	etCheckRaster(t, etDecodeIFD(t, f, f.IFDs[1]), p2)
}
