package tiff_test

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	"github.com/knoweather/simple-tiff"
	"github.com/knoweather/simple-tiff/geotiff"
)

// TestIntegrationGeoEncodeDecode writes a float32 DEM with GeoTIFF tags through
// EncodeRaster and checks the whole stack: decode, key lookup, affine model.
func TestIntegrationGeoEncodeDecode(t *testing.T) {
	const w, h = 8, 6
	r, err := tiff.NewRaster(w, h, 1, 32, tiff.SampleFloat)
	if err != nil {
		t.Fatal(err)
	}
	r.Photometric = tiff.PhotoMinIsBlack
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r.Set(x, y, 0, float64(y*w+x)*0.5-7.25)
		}
	}
	scale, err := tiff.NewFloatEntry(tiff.TagModelPixelScale, tiff.TypeDouble, 0.5, 0.5, 0)
	if err != nil {
		t.Fatal(err)
	}
	tie, err := tiff.NewFloatEntry(tiff.TagModelTiepoint, tiff.TypeDouble, 0, 0, 0, 100, 30, 0)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := tiff.NewUintEntry(tiff.TagGeoKeyDirectory, tiff.TypeShort,
		1, 1, 0, 3,
		1024, 0, 1, 2, // ModelType = Geographic
		1025, 0, 1, 1, // RasterType = PixelIsArea
		2048, 0, 1, 4326, // GeographicType = WGS 84
	)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	err = tiff.EncodeRaster(&buf, r, &tiff.EncodeOptions{
		Compression:  tiff.CompressionDeflate,
		Predictor:    tiff.PredictorFloat,
		BigTIFF:      true,
		Order:        tiff.BigEndian,
		TileWidth:    16,
		TileHeight:   16,
		RowsPerStrip: 0,
		ExtraTags:    []tiff.Entry{scale, tie, keys},
	})
	if err != nil {
		t.Fatal(err)
	}

	f, err := tiff.ParseBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !f.BigTIFF || f.Order != tiff.BigEndian || len(f.IFDs) != 1 {
		t.Fatalf("container mismatch: big=%v order=%v ifds=%d", f.BigTIFF, f.Order, len(f.IFDs))
	}
	got, err := f.DecodeRaster()
	if err != nil {
		t.Fatal(err)
	}
	if got.SampleFormat != tiff.SampleFloat || got.BitsPerSample != 32 || got.SamplesPerPixel != 1 {
		t.Fatalf("raster format = %v/%d/%d", got.SampleFormat, got.BitsPerSample, got.SamplesPerPixel)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if got.At(x, y, 0) != r.At(x, y, 0) {
				t.Fatalf("sample (%d,%d) = %v, want %v", x, y, got.At(x, y, 0), r.At(x, y, 0))
			}
		}
	}
	if _, err := got.ToImage(); err == nil {
		t.Fatal("ToImage on float32 raster should fail")
	}

	g, err := geotiff.FromFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if code, ok := g.EPSGCode(); !ok || code != 4326 {
		t.Fatalf("EPSG = %d, %v", code, ok)
	}
	if g.PixelIsPoint() || !g.PixelIsArea() {
		t.Fatal("raster type should be PixelIsArea")
	}
	tr, err := g.Transform()
	if err != nil {
		t.Fatal(err)
	}
	// PixelIsArea: the center of pixel (0,0) is raster (0.5, 0.5).
	x, y := tr.Model(g.PixelCenter(0, 0))
	if math.Abs(x-100.25) > 1e-12 || math.Abs(y-29.75) > 1e-12 {
		t.Fatalf("Model(center(0,0)) = (%v,%v), want (100.25, 29.75)", x, y)
	}
	mx, my, err := g.ModelAtPixel(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(mx-100.75) > 1e-12 || math.Abs(my-29.25) > 1e-12 {
		t.Fatalf("ModelAtPixel(1,1) = (%v,%v), want (100.75, 29.25)", mx, my)
	}
	ri, rj, ok := tr.Raster(mx, my)
	if !ok || math.Abs(ri-1.5) > 1e-9 || math.Abs(rj-1.5) > 1e-9 {
		t.Fatalf("Raster inverse = (%v,%v,%v), want (1.5,1.5,true)", ri, rj, ok)
	}
}

// TestIntegrationTiledDEMFixture decodes the committed tiled float32 GeoTIFF
// fixture and reads its metadata through the geotiff subpackage.
func TestIntegrationTiledDEMFixture(t *testing.T) {
	data, err := os.ReadFile("geotiff/testdata/dem_tiled_float32.tif")
	if err != nil {
		t.Fatal(err)
	}
	f, err := tiff.ParseBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	ifd := f.IFDs[0]
	if !ifd.IsTiled() {
		t.Fatal("fixture should be tiled")
	}
	r, err := f.DecodeRaster()
	if err != nil {
		t.Fatal(err)
	}
	if r.Width != 32 || r.Height != 32 || r.SamplesPerPixel != 1 || r.BitsPerSample != 32 || r.SampleFormat != tiff.SampleFloat {
		t.Fatalf("DEM raster header = %dx%d spp=%d %v%d", r.Width, r.Height, r.SamplesPerPixel, r.SampleFormat, r.BitsPerSample)
	}
	finite := 0
	for y := 0; y < r.Height; y++ {
		for x := 0; x < r.Width; x++ {
			v := r.At(x, y, 0)
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("non-finite sample at (%d,%d)", x, y)
			}
			finite++
		}
	}
	if finite != 32*32 {
		t.Fatalf("finite samples = %d", finite)
	}
	g, err := geotiff.FromFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Transform(); err != nil {
		t.Fatalf("DEM transform: %v", err)
	}
	if len(g.Keys) == 0 {
		t.Fatal("DEM fixture has no GeoKeys")
	}
}

// TestIntegrationImageRoundTrip encodes a sub-image through the standard
// library entry points and decodes it back via image.Decode.
func TestIntegrationImageRoundTrip(t *testing.T) {
	full := image.NewNRGBA(image.Rect(0, 0, 10, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 10; x++ {
			full.SetNRGBA(x, y, color.NRGBA{uint8(x * 25), uint8(y * 31), uint8((x + y) * 17), uint8(128 + x*10)})
		}
	}
	sub := full.SubImage(image.Rect(2, 1, 8, 6)).(*image.NRGBA)

	var buf bytes.Buffer
	if err := tiff.Encode(&buf, sub, &tiff.EncodeOptions{
		Compression: tiff.CompressionLZW, Predictor: tiff.PredictorHorizontal, Order: tiff.BigEndian,
	}); err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if format != "tiff" {
		t.Fatalf("format = %q, want tiff", format)
	}
	if img.Bounds() != image.Rect(0, 0, 6, 5) {
		t.Fatalf("bounds = %v", img.Bounds())
	}
	for y := 0; y < 5; y++ {
		for x := 0; x < 6; x++ {
			want := sub.NRGBAAt(x+2, y+1)
			got := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if got != want {
				t.Fatalf("pixel (%d,%d) = %+v, want %+v", x, y, got, want)
			}
		}
	}
	cfg, err := tiff.DecodeConfig(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 6 || cfg.Height != 5 || cfg.ColorModel == nil {
		t.Fatalf("config = %+v", cfg)
	}

	// Multi-page: two rasters with different sample types share one file.
	var multi bytes.Buffer
	menc := tiff.NewEncoder(&multi, &tiff.EncodeOptions{Compression: tiff.CompressionDeflate, BigTIFF: true})
	r8, _ := tiff.NewRaster(4, 2, 1, 8, tiff.SampleUint)
	for i := range r8.Pix {
		r8.Pix[i] = byte(i)
	}
	r16, _ := tiff.NewRaster(3, 3, 1, 16, tiff.SampleInt)
	r16.Set(2, 2, 0, -1234)
	if err := menc.EncodeRaster(r8); err != nil {
		t.Fatal(err)
	}
	if err := menc.Encode(sub); err != nil {
		t.Fatal(err)
	}
	if err := menc.EncodeRaster(r16); err != nil {
		t.Fatal(err)
	}
	if err := menc.Close(); err != nil {
		t.Fatal(err)
	}
	pages, err := tiff.ParseBytes(multi.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(pages.IFDs) != 3 || !pages.BigTIFF {
		t.Fatalf("pages = %d, big = %v", len(pages.IFDs), pages.BigTIFF)
	}
	p0, err := pages.IFDs[0].Decode()
	if err != nil {
		t.Fatal(err)
	}
	if p0.Width != 4 || p0.Height != 2 || !bytes.Equal(p0.Pix, r8.Pix) {
		t.Fatal("page 0 raster mismatch")
	}
	p1, err := pages.IFDs[1].Decode()
	if err != nil {
		t.Fatal(err)
	}
	if p1.Width != 6 || p1.Height != 5 || p1.SamplesPerPixel != 4 {
		t.Fatalf("page 1 raster header = %dx%d spp=%d", p1.Width, p1.Height, p1.SamplesPerPixel)
	}
	if got := p1.At(3, 2, 3); uint64(got) != uint64(sub.NRGBAAt(3+2, 2+1).A) {
		t.Fatalf("page 1 alpha = %v, want %d", got, sub.NRGBAAt(5, 3).A)
	}
	p2, err := pages.IFDs[2].Decode()
	if err != nil {
		t.Fatal(err)
	}
	if v := p2.At(2, 2, 0); v != -1234 {
		t.Fatalf("page 2 sample = %v, want -1234", v)
	}
}
