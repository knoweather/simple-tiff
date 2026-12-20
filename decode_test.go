package tiff

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	fixtureDir = "testdata/decode"
	errorDir   = "testdata/decode/errors"
)

// fixturePage mirrors the JSON metadata gen_fixtures.py writes per image.
type fixturePage struct {
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	SPP          int      `json:"spp"`
	Bits         int      `json:"bits"`
	Format       string   `json:"format"`
	Photometric  int      `json:"photometric"`
	Compression  int      `json:"compression"`
	Predictor    int      `json:"predictor"`
	Planar       int      `json:"planar"`
	Tiled        bool     `json:"tiled"`
	TileWidth    int      `json:"tile_width"`
	TileHeight   int      `json:"tile_height"`
	RowsPerStrip int      `json:"rows_per_strip"`
	FillOrder    int      `json:"fillorder"`
	ExtraSamples []uint16 `json:"extra_samples"`
	ColorMapLen  int      `json:"colormap_len"`
	Raw          string   `json:"raw"`
	RGBA16       string   `json:"rgba16"`
	ToImageError string   `json:"toimage_error"`
}

type fixtureFile struct {
	ByteOrder string        `json:"byteorder"`
	BigTIFF   bool          `json:"bigtiff"`
	Pages     []fixturePage `json:"pages"`
	SubIFDs   []fixturePage `json:"subifds"`
}

type errorFixture struct {
	ExpectedError string `json:"expected_error"`
	ConfigDims    []int  `json:"config_dims"`
}

func globTIFs(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.tif"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures in %s: %v", dir, err)
	}
	return paths
}

func readTestFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	return b
}

func loadFixture(t *testing.T, tifPath string) ([]byte, fixtureFile) {
	t.Helper()
	var meta fixtureFile
	jsonPath := strings.TrimSuffix(tifPath, ".tif") + ".json"
	if err := json.Unmarshal(readTestFile(t, jsonPath), &meta); err != nil {
		t.Fatalf("parsing %s: %v", jsonPath, err)
	}
	return readTestFile(t, tifPath), meta
}

func sentinelFor(t *testing.T, name string) error {
	t.Helper()
	switch name {
	case "corrupt":
		return ErrCorrupt
	case "unsupported":
		return ErrUnsupported
	case "toolarge":
		return ErrTooLarge
	}
	t.Fatalf("unknown sentinel %q", name)
	return nil
}

func formatFor(t *testing.T, name string) SampleFormat {
	t.Helper()
	switch name {
	case "uint":
		return SampleUint
	case "int":
		return SampleInt
	case "float":
		return SampleFloat
	}
	t.Fatalf("unknown sample format %q", name)
	return 0
}

// checkPageImage compares img against the expected RGBA() stream in rgba16
// (four little-endian uint16 per pixel, row-major).
func checkPageImage(t *testing.T, img image.Image, width, height int, rgba16 []byte) {
	t.Helper()
	if got := img.Bounds(); got != image.Rect(0, 0, width, height) {
		t.Fatalf("bounds = %v, want %dx%d", got, width, height)
	}
	if len(rgba16) != width*height*8 {
		t.Fatalf("expected RGBA file holds %d bytes, want %d", len(rgba16), width*height*8)
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			off := (y*width + x) * 8
			want := [4]uint32{
				uint32(binary.LittleEndian.Uint16(rgba16[off:])),
				uint32(binary.LittleEndian.Uint16(rgba16[off+2:])),
				uint32(binary.LittleEndian.Uint16(rgba16[off+4:])),
				uint32(binary.LittleEndian.Uint16(rgba16[off+6:])),
			}
			if r != want[0] || g != want[1] || b != want[2] || a != want[3] {
				t.Fatalf("pixel (%d,%d) RGBA() = (%d,%d,%d,%d), want %v (image type %T)", x, y, r, g, b, a, want, img)
			}
		}
	}
}

// checkDecodedPage decodes ifd and compares every Raster field, Pix bytes and
// the ToImage result (or its expected error) with the fixture metadata.
func checkDecodedPage(t *testing.T, ifd *IFD, pm fixturePage) {
	t.Helper()
	tagChecks := []struct {
		tag  uint16
		want int
	}{
		{TagCompression, pm.Compression},
		{TagPredictor, pm.Predictor},
		{TagPlanarConfiguration, pm.Planar},
		{TagFillOrder, pm.FillOrder},
		{TagPhotometric, pm.Photometric},
	}
	for _, tc := range tagChecks {
		if v, ok := ifd.Uint(tc.tag); ok && int(v) != tc.want {
			t.Errorf("tag %s = %d, metadata says %d", TagName(tc.tag), v, tc.want)
		}
	}

	r, err := ifd.Decode()
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if r.Width != pm.Width || r.Height != pm.Height || r.SamplesPerPixel != pm.SPP || r.BitsPerSample != pm.Bits {
		t.Errorf("raster geometry %dx%dx%d %d-bit, want %dx%dx%d %d-bit",
			r.Width, r.Height, r.SamplesPerPixel, r.BitsPerSample, pm.Width, pm.Height, pm.SPP, pm.Bits)
	}
	if r.SampleFormat != formatFor(t, pm.Format) {
		t.Errorf("SampleFormat = %v, want %v", r.SampleFormat, pm.Format)
	}
	if int(r.Photometric) != pm.Photometric {
		t.Errorf("Photometric = %d, want %d", r.Photometric, pm.Photometric)
	}
	if len(r.ExtraSamples) != len(pm.ExtraSamples) {
		t.Errorf("ExtraSamples = %v, want %v", r.ExtraSamples, pm.ExtraSamples)
	} else {
		for i := range pm.ExtraSamples {
			if r.ExtraSamples[i] != pm.ExtraSamples[i] {
				t.Errorf("ExtraSamples = %v, want %v", r.ExtraSamples, pm.ExtraSamples)
				break
			}
		}
	}
	if len(r.ColorMap) != pm.ColorMapLen {
		t.Errorf("len(ColorMap) = %d, want %d", len(r.ColorMap), pm.ColorMapLen)
	}
	wantStride := (pm.Width*pm.SPP*pm.Bits + 7) / 8
	if r.Stride != wantStride {
		t.Errorf("Stride = %d, want %d", r.Stride, wantStride)
	}
	raw := readTestFile(t, filepath.Join(fixtureDir, pm.Raw))
	if !bytes.Equal(r.Pix, raw) {
		t.Errorf("Pix differs from %s (%d bytes vs %d)", pm.Raw, len(r.Pix), len(raw))
		for i := 0; i < len(r.Pix) && i < len(raw); i++ {
			if r.Pix[i] != raw[i] {
				t.Errorf("  first difference at byte %d: got 0x%02x, want 0x%02x", i, r.Pix[i], raw[i])
				break
			}
		}
	}

	img, err := r.ToImage()
	if pm.ToImageError != "" {
		want := sentinelFor(t, pm.ToImageError)
		if !errors.Is(err, want) {
			t.Fatalf("ToImage error = %v, want %v", err, want)
		}
		return
	}
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	checkPageImage(t, img, pm.Width, pm.Height, readTestFile(t, filepath.Join(fixtureDir, pm.RGBA16)))
}

func TestDecodeFixtures(t *testing.T) {
	for _, path := range globTIFs(t, fixtureDir) {
		path := path
		name := strings.TrimSuffix(filepath.Base(path), ".tif")
		t.Run(name, func(t *testing.T) {
			data, meta := loadFixture(t, path)
			f, err := ParseBytes(data)
			if err != nil {
				t.Fatalf("ParseBytes: %v", err)
			}
			wantOrder := LittleEndian
			if meta.ByteOrder == "MM" {
				wantOrder = BigEndian
			}
			if f.Order != wantOrder {
				t.Errorf("Order = %v, want %v", f.Order, wantOrder)
			}
			if f.BigTIFF != meta.BigTIFF {
				t.Errorf("BigTIFF = %v, want %v", f.BigTIFF, meta.BigTIFF)
			}
			if len(f.IFDs) != len(meta.Pages) {
				t.Fatalf("%d IFDs, want %d", len(f.IFDs), len(meta.Pages))
			}
			for i, pm := range meta.Pages {
				t.Run("page"+string(rune('0'+i)), func(t *testing.T) { checkDecodedPage(t, f.IFDs[i], pm) })
			}

			// File- and stream-level entry points decode the first page.
			p0 := meta.Pages[0]
			raw0 := readTestFile(t, filepath.Join(fixtureDir, p0.Raw))
			r, err := f.DecodeRaster()
			if err != nil {
				t.Fatalf("File.DecodeRaster: %v", err)
			}
			if !bytes.Equal(r.Pix, raw0) {
				t.Errorf("File.DecodeRaster Pix differs from %s", p0.Raw)
			}
			r, err = DecodeRaster(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("DecodeRaster: %v", err)
			}
			if !bytes.Equal(r.Pix, raw0) {
				t.Errorf("DecodeRaster Pix differs from %s", p0.Raw)
			}
			img, err := f.Decode()
			if p0.ToImageError != "" {
				if !errors.Is(err, sentinelFor(t, p0.ToImageError)) {
					t.Errorf("File.Decode error = %v, want %s", err, p0.ToImageError)
				}
			} else {
				if err != nil {
					t.Fatalf("File.Decode: %v", err)
				}
				checkPageImage(t, img, p0.Width, p0.Height, readTestFile(t, filepath.Join(fixtureDir, p0.RGBA16)))
				img2, err := Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("Decode: %v", err)
				}
				checkPageImage(t, img2, p0.Width, p0.Height, readTestFile(t, filepath.Join(fixtureDir, p0.RGBA16)))
			}

			if len(meta.SubIFDs) > 0 {
				if len(f.IFDs[0].SubIFDs) != len(meta.SubIFDs) {
					t.Fatalf("%d SubIFDs, want %d", len(f.IFDs[0].SubIFDs), len(meta.SubIFDs))
				}
				for i, sm := range meta.SubIFDs {
					t.Run("subifd"+string(rune('0'+i)), func(t *testing.T) { checkDecodedPage(t, f.IFDs[0].SubIFDs[i], sm) })
				}
			}
		})
	}
}

func sameModel(a, b color.Model) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

func TestDecodeConfig(t *testing.T) {
	for _, path := range globTIFs(t, fixtureDir) {
		path := path
		name := strings.TrimSuffix(filepath.Base(path), ".tif")
		t.Run(name, func(t *testing.T) {
			data, meta := loadFixture(t, path)
			p0 := meta.Pages[0]
			cfg, err := DecodeConfig(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("DecodeConfig: %v", err)
			}
			if cfg.Width != p0.Width || cfg.Height != p0.Height {
				t.Errorf("config size = %dx%d, want %dx%d", cfg.Width, cfg.Height, p0.Width, p0.Height)
			}
			if cfg.ColorModel == nil {
				t.Fatal("ColorModel is nil")
			}
			cfg2, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("image.DecodeConfig: %v", err)
			}
			if format != "tiff" {
				t.Errorf("image.DecodeConfig format = %q, want tiff", format)
			}
			if cfg2.Width != cfg.Width || cfg2.Height != cfg.Height || !sameModel(cfg2.ColorModel, cfg.ColorModel) {
				t.Errorf("image.DecodeConfig disagrees with DecodeConfig")
			}
			if p0.ToImageError == "" {
				img, err := Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("Decode: %v", err)
				}
				if !sameModel(cfg.ColorModel, img.ColorModel()) {
					t.Errorf("DecodeConfig ColorModel differs from the decoded image's model (%T)", img)
				}
			}
		})
	}
}

func TestImageDecode(t *testing.T) {
	decoded := 0
	for _, path := range globTIFs(t, fixtureDir) {
		name := strings.TrimSuffix(filepath.Base(path), ".tif")
		data, meta := loadFixture(t, path)
		p0 := meta.Pages[0]
		if p0.ToImageError != "" {
			continue
		}
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: image.Decode: %v", name, err)
		}
		if format != "tiff" {
			t.Fatalf("%s: format = %q, want tiff", name, format)
		}
		checkPageImage(t, img, p0.Width, p0.Height, readTestFile(t, filepath.Join(fixtureDir, p0.RGBA16)))
		decoded++
	}
	if decoded < 20 {
		t.Fatalf("only %d fixtures decoded through image.Decode", decoded)
	}
}

func TestDecodeErrorFixtures(t *testing.T) {
	for _, path := range globTIFs(t, errorDir) {
		path := path
		name := strings.TrimSuffix(filepath.Base(path), ".tif")
		t.Run(name, func(t *testing.T) {
			var ef errorFixture
			jsonPath := strings.TrimSuffix(path, ".tif") + ".json"
			if err := json.Unmarshal(readTestFile(t, jsonPath), &ef); err != nil {
				t.Fatalf("parsing %s: %v", jsonPath, err)
			}
			data := readTestFile(t, path)
			want := sentinelFor(t, ef.ExpectedError)
			f, err := ParseBytes(data)
			if err != nil {
				t.Fatalf("ParseBytes: %v (error fixtures must be structurally valid)", err)
			}
			if _, err := f.IFDs[0].Decode(); !errors.Is(err, want) {
				t.Errorf("IFD.Decode error = %v, want %v", err, want)
			}
			if _, err := f.DecodeRaster(); !errors.Is(err, want) {
				t.Errorf("File.DecodeRaster error = %v, want %v", err, want)
			}
			if _, err := f.Decode(); !errors.Is(err, want) {
				t.Errorf("File.Decode error = %v, want %v", err, want)
			}
			if _, err := DecodeRaster(bytes.NewReader(data)); !errors.Is(err, want) {
				t.Errorf("DecodeRaster error = %v, want %v", err, want)
			}
			if _, err := Decode(bytes.NewReader(data)); !errors.Is(err, want) {
				t.Errorf("Decode error = %v, want %v", err, want)
			}
			cfg, err := DecodeConfig(bytes.NewReader(data))
			if ef.ConfigDims == nil {
				if err == nil {
					t.Errorf("DecodeConfig succeeded with %dx%d, want error", cfg.Width, cfg.Height)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodeConfig: %v", err)
			}
			if cfg.Width != ef.ConfigDims[0] || cfg.Height != ef.ConfigDims[1] {
				t.Errorf("DecodeConfig size = %dx%d, want %dx%d", cfg.Width, cfg.Height, ef.ConfigDims[0], ef.ConfigDims[1])
			}
			if cfg.ColorModel == nil {
				t.Error("DecodeConfig ColorModel is nil")
			}
		})
	}
}

func TestDecodeNilAndEmpty(t *testing.T) {
	var nilFile *File
	var nilIFD *IFD
	var nilRaster *Raster
	if _, err := nilFile.Decode(); err == nil {
		t.Error("(*File)(nil).Decode returned nil error")
	}
	if _, err := nilFile.DecodeRaster(); err == nil {
		t.Error("(*File)(nil).DecodeRaster returned nil error")
	}
	if _, err := (&File{}).DecodeRaster(); !errors.Is(err, ErrCorrupt) {
		t.Errorf("(&File{}).DecodeRaster error = %v, want ErrCorrupt", err)
	}
	if _, err := (&File{}).Decode(); !errors.Is(err, ErrCorrupt) {
		t.Errorf("(&File{}).Decode error = %v, want ErrCorrupt", err)
	}
	if _, err := nilIFD.Decode(); err == nil {
		t.Error("(*IFD)(nil).Decode returned nil error")
	}
	if _, err := (&IFD{}).Decode(); !errors.Is(err, ErrCorrupt) {
		t.Errorf("(&IFD{}).Decode error = %v, want ErrCorrupt", err)
	}
	if _, err := nilRaster.ToImage(); err == nil {
		t.Error("(*Raster)(nil).ToImage returned nil error")
	}
	if _, err := Decode(nil); !errors.Is(err, ErrNotTIFF) {
		t.Errorf("Decode(nil) error = %v, want ErrNotTIFF", err)
	}
	if _, err := DecodeRaster(nil); !errors.Is(err, ErrNotTIFF) {
		t.Errorf("DecodeRaster(nil) error = %v, want ErrNotTIFF", err)
	}
	if _, err := DecodeConfig(nil); !errors.Is(err, ErrNotTIFF) {
		t.Errorf("DecodeConfig(nil) error = %v, want ErrNotTIFF", err)
	}
	for _, garbage := range [][]byte{
		nil,
		{},
		{0},
		[]byte("not a tiff at all"),
		[]byte("II*\x00"),
		[]byte("MM\x00*\x00\x00\x00\x08"),
		[]byte("II+\x00\x08\x00\x00\x00\x00\x00\x00\x00\x10\x00\x00\x00\x00\x00\x00"),
		[]byte("II*\x00\xff\xff\xff\xff"),
		[]byte("MM\x00+\x08\x00\x00\x00\x00\x00\x00\x00\xff\xff\xff\xff\xff\xff\xff\xff"),
	} {
		if _, err := Decode(bytes.NewReader(garbage)); err == nil {
			t.Errorf("Decode(%q) succeeded, want error", garbage)
		}
		if _, err := DecodeRaster(bytes.NewReader(garbage)); err == nil {
			t.Errorf("DecodeRaster(%q) succeeded, want error", garbage)
		}
		if _, err := DecodeConfig(bytes.NewReader(garbage)); err == nil {
			t.Errorf("DecodeConfig(%q) succeeded, want error", garbage)
		}
	}
	// A structurally valid header whose IFD chain is empty.
	empty, err := ParseBytes([]byte("II*\x00\x00\x00\x00\x00"))
	if err != nil {
		t.Fatalf("ParseBytes(header only): %v", err)
	}
	if _, err := empty.DecodeRaster(); !errors.Is(err, ErrCorrupt) {
		t.Errorf("header-only DecodeRaster error = %v, want ErrCorrupt", err)
	}
	if _, err := empty.Decode(); !errors.Is(err, ErrCorrupt) {
		t.Errorf("header-only Decode error = %v, want ErrCorrupt", err)
	}
}

// TestDecodeSynthetic decodes hand-assembled File/IFD values that never went
// through Parse (the path the encoder's output takes), then round-trips them
// through WriteTo and ParseBytes.
func TestDecodeSynthetic(t *testing.T) {
	const w, h = 5, 4
	val := func(x, y int) byte { return byte(y*16 + x) }

	t.Run("strips", func(t *testing.T) {
		f := NewFile(LittleEndian, false)
		ifd := f.NewIFD()
		ifd.SetUint(TagImageWidth, w)
		ifd.SetUint(TagImageLength, h)
		ifd.SetUint(TagBitsPerSample, 8)
		ifd.SetUint(TagPhotometric, uint64(PhotoMinIsBlack))
		ifd.SetUint(TagSamplesPerPixel, 1)
		var strips [][]byte
		for y0 := 0; y0 < h; y0 += 2 {
			var s []byte
			for y := y0; y < y0+2; y++ {
				for x := 0; x < w; x++ {
					s = append(s, val(x, y))
				}
			}
			strips = append(strips, s)
		}
		ifd.SetStrips(strips)
		ifd.SetUint(TagRowsPerStrip, 2)

		want := make([]byte, 0, w*h)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				want = append(want, val(x, y))
			}
		}
		r, err := ifd.Decode()
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		if r.Width != w || r.Height != h || r.BitsPerSample != 8 || r.SamplesPerPixel != 1 || r.Photometric != PhotoMinIsBlack {
			t.Errorf("unexpected raster metadata %+v", r)
		}
		if !bytes.Equal(r.Pix, want) {
			t.Errorf("Pix = %v, want %v", r.Pix, want)
		}
		img, err := f.Decode()
		if err != nil {
			t.Fatalf("File.Decode: %v", err)
		}
		g, ok := img.(*image.Gray)
		if !ok {
			t.Fatalf("Decode returned %T, want *image.Gray", img)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if got := g.GrayAt(x, y).Y; got != val(x, y) {
					t.Errorf("pixel (%d,%d) = %d, want %d", x, y, got, val(x, y))
				}
			}
		}

		// Serialize and decode again: the writer regenerates StripOffsets,
		// StripByteCounts and (when missing) RowsPerStrip.
		data, err := f.Bytes()
		if err != nil {
			t.Fatalf("Bytes: %v", err)
		}
		f2, err := ParseBytes(data)
		if err != nil {
			t.Fatalf("ParseBytes(round trip): %v", err)
		}
		r2, err := f2.DecodeRaster()
		if err != nil {
			t.Fatalf("DecodeRaster(round trip): %v", err)
		}
		if !bytes.Equal(r2.Pix, want) {
			t.Errorf("round-trip Pix differs")
		}
	})

	t.Run("tiles", func(t *testing.T) {
		const tw, th = 4, 2
		f := NewFile(BigEndian, true)
		ifd := f.NewIFD()
		ifd.SetUint(TagImageWidth, w)
		ifd.SetUint(TagImageLength, h)
		ifd.SetUint(TagBitsPerSample, 8)
		ifd.SetUint(TagPhotometric, uint64(PhotoMinIsBlack))
		var tiles [][]byte
		for ty := 0; ty < h; ty += th {
			for tx := 0; tx < w; tx += tw {
				blk := make([]byte, tw*th)
				for y := 0; y < th; y++ {
					for x := 0; x < tw; x++ {
						if tx+x < w && ty+y < h {
							blk[y*tw+x] = val(tx+x, ty+y)
						}
					}
				}
				tiles = append(tiles, blk)
			}
		}
		ifd.SetTiles(tiles)
		ifd.SetUint(TagTileWidth, tw)
		ifd.SetUint(TagTileLength, th)

		r, err := ifd.Decode()
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		want := make([]byte, 0, w*h)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				want = append(want, val(x, y))
			}
		}
		if !bytes.Equal(r.Pix, want) {
			t.Errorf("Pix = %v, want %v", r.Pix, want)
		}
		if _, err := f.Decode(); err != nil {
			t.Fatalf("File.Decode: %v", err)
		}

		data, err := f.Bytes()
		if err != nil {
			t.Fatalf("Bytes: %v", err)
		}
		f2, err := ParseBytes(data)
		if err != nil {
			t.Fatalf("ParseBytes(round trip): %v", err)
		}
		if !f2.BigTIFF || f2.Order != BigEndian {
			t.Errorf("round trip lost BigTIFF/BigEndian")
		}
		r2, err := f2.DecodeRaster()
		if err != nil {
			t.Fatalf("DecodeRaster(round trip): %v", err)
		}
		if !bytes.Equal(r2.Pix, want) {
			t.Errorf("round-trip Pix differs")
		}
	})

	t.Run("no pixel data", func(t *testing.T) {
		f := NewFile(LittleEndian, false)
		ifd := f.NewIFD()
		ifd.SetUint(TagImageWidth, 4)
		ifd.SetUint(TagImageLength, 4)
		if _, err := ifd.Decode(); !errors.Is(err, ErrCorrupt) {
			t.Errorf("Decode without strip data: error = %v, want ErrCorrupt", err)
		}
	})
}

// exercise decodes data through every entry point, ignoring errors; a panic
// fails the calling test.
func exercise(data []byte) {
	f, err := ParseBytes(data)
	if err != nil {
		return
	}
	var walk func(ifd *IFD)
	walk = func(ifd *IFD) {
		if ifd == nil {
			return
		}
		if ras, err := ifd.Decode(); err == nil && ras != nil {
			_, _ = ras.ToImage()
		}
		for _, sub := range ifd.SubIFDs {
			walk(sub)
		}
	}
	for _, ifd := range f.IFDs {
		walk(ifd)
	}
	if img, err := f.Decode(); err == nil && img != nil {
		_, _ = Decode(bytes.NewReader(data))
	}
	_, _, _ = image.Decode(bytes.NewReader(data))
	_, _ = DecodeConfig(bytes.NewReader(data))
	_, _ = DecodeRaster(bytes.NewReader(data))
}

// TestDecodeRobustnessRandom truncates and corrupts fixtures at random and
// requires every decode attempt to return an error instead of panicking.
func TestDecodeRobustnessRandom(t *testing.T) {
	var paths []string
	paths = append(paths, globTIFs(t, fixtureDir)...)
	paths = append(paths, globTIFs(t, errorDir)...)
	r := rand.New(rand.NewSource(20261220))
	for _, path := range paths {
		data := readTestFile(t, path)
		for i := 0; i < 30; i++ {
			mut := append([]byte(nil), data...)
			switch i % 3 {
			case 0: // truncate
				if len(mut) > 0 {
					mut = mut[:r.Intn(len(mut))]
				}
			case 1: // corrupt a header or IFD byte
				n := len(mut)
				if n > 512 {
					n = 512
				}
				if n > 0 {
					mut[r.Intn(n)] ^= byte(1 + r.Intn(255))
				}
			default: // corrupt any byte
				if len(mut) > 0 {
					mut[r.Intn(len(mut))] ^= byte(1 + r.Intn(255))
				}
			}
			exercise(mut)
		}
	}
}

// TestDecodeTamperedEntries rewrites every structural tag of every fixture to
// extreme values and requires Decode to fail cleanly (or succeed for benign
// changes such as an unknown photometric value) without panicking.
func TestDecodeTamperedEntries(t *testing.T) {
	interesting := map[uint16]bool{
		TagImageWidth: true, TagImageLength: true, TagSamplesPerPixel: true, TagBitsPerSample: true,
		TagCompression: true, TagPhotometric: true, TagFillOrder: true, TagPlanarConfiguration: true,
		TagPredictor: true, TagTileWidth: true, TagTileLength: true, TagRowsPerStrip: true,
		TagExtraSamples: true, TagSampleFormat: true, TagColorMap: true,
		TagStripOffsets: true, TagStripByteCounts: true, TagTileOffsets: true, TagTileByteCounts: true,
	}
	for _, path := range globTIFs(t, fixtureDir) {
		data := readTestFile(t, path)
		f, err := ParseBytes(data)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for pi := range f.IFDs {
			for ei := range f.IFDs[pi].Entries {
				e := &f.IFDs[pi].Entries[ei]
				if !interesting[e.Tag] || !e.Type.unsigned() {
					continue
				}
				patterns := []byte{0x00, 0x01, 0x7f, 0xff}
				switch e.Tag {
				case TagStripOffsets, TagStripByteCounts, TagTileOffsets, TagTileByteCounts:
					// Keep block sizes small: the parser reads blocks by the
					// declared byte count before the decoder sees them.
					patterns = []byte{0x00, 0x01}
				}
				for _, pattern := range patterns {
					g, err := ParseBytes(data)
					if err != nil {
						t.Fatalf("%s: %v", path, err)
					}
					ge := &g.IFDs[pi].Entries[ei]
					for j := range ge.Value {
						ge.Value[j] = pattern
					}
					if ras, err := g.IFDs[pi].Decode(); err == nil && ras != nil {
						_, _ = ras.ToImage()
					}
				}
			}
		}
	}
}
