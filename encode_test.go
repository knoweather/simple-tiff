package tiff

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

// --- test-side decoder --------------------------------------------------------
//
// The helpers below parse encoded output with the core parser and invert the
// encode pipeline (decompressBlock, undoPredictor, big-endian sample swap,
// planar de-interleave, tile cropping) to recover a Raster that is compared
// sample by sample against the source.

func etParse(t *testing.T, data []byte) *File {
	t.Helper()
	f, err := ParseBytes(data)
	if err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}
	return f
}

func etUint(t *testing.T, e *Entry) uint64 {
	t.Helper()
	v, ok := e.UintAt(0)
	if !ok {
		t.Fatalf("tag %s (%d): value of type %v is not an unsigned integer", TagName(e.Tag), e.Tag, e.Type)
	}
	return v
}

func etUints(t *testing.T, e *Entry) []uint64 {
	t.Helper()
	out := make([]uint64, e.Count)
	for i := range out {
		v, ok := e.UintAt(i)
		if !ok {
			t.Fatalf("tag %s (%d): element %d of type %v is not an unsigned integer", TagName(e.Tag), e.Tag, i, e.Type)
		}
		out[i] = v
	}
	return out
}

func etMustGet(t *testing.T, ifd *IFD, tag uint16) *Entry {
	t.Helper()
	e := ifd.Get(tag)
	if e == nil {
		t.Fatalf("missing tag %s (%d)", TagName(tag), tag)
	}
	return e
}

func etCheckUintTag(t *testing.T, ifd *IFD, tag uint16, typ Type, want ...uint64) {
	t.Helper()
	e := etMustGet(t, ifd, tag)
	if e.Type != typ {
		t.Fatalf("tag %s: type %v, want %v", TagName(tag), e.Type, typ)
	}
	if e.Count != uint64(len(want)) {
		t.Fatalf("tag %s: count %d, want %d", TagName(tag), e.Count, len(want))
	}
	for i, w := range want {
		v, ok := e.UintAt(i)
		if !ok || v != w {
			t.Fatalf("tag %s[%d] = %d (ok=%v), want %d", TagName(tag), i, v, ok, w)
		}
	}
}

func etCheckEntryType(t *testing.T, ifd *IFD, tag uint16, typ Type, count int) {
	t.Helper()
	e := etMustGet(t, ifd, tag)
	if e.Type != typ || e.Count != uint64(count) {
		t.Fatalf("tag %s: type %v count %d, want %v count %d", TagName(tag), e.Type, e.Count, typ, count)
	}
}

func etAbsent(t *testing.T, ifd *IFD, tags ...uint16) {
	t.Helper()
	for _, tag := range tags {
		if e := ifd.Get(tag); e != nil {
			t.Fatalf("unexpected tag %s (%d) = %x", TagName(tag), tag, e.Value)
		}
	}
}

// etDecodeIFD reconstructs the raster stored in ifd.
func etDecodeIFD(t *testing.T, f *File, ifd *IFD) *Raster {
	t.Helper()
	w := int(etUint(t, etMustGet(t, ifd, TagImageWidth)))
	h := int(etUint(t, etMustGet(t, ifd, TagImageLength)))
	spp := int(etUint(t, etMustGet(t, ifd, TagSamplesPerPixel)))
	bps := etUints(t, etMustGet(t, ifd, TagBitsPerSample))
	if len(bps) != spp {
		t.Fatalf("BitsPerSample has %d values, want %d", len(bps), spp)
	}
	for i, v := range bps {
		if v != bps[0] {
			t.Fatalf("BitsPerSample[%d] = %d differs from [0] = %d", i, v, bps[0])
		}
	}
	bits := int(bps[0])
	sf := SampleUint
	if e := ifd.Get(TagSampleFormat); e != nil {
		sf = SampleFormat(etUint(t, e))
	}
	r, err := NewRaster(w, h, spp, bits, sf)
	if err != nil {
		t.Fatalf("NewRaster: %v", err)
	}
	r.Photometric = Photometric(etUint(t, etMustGet(t, ifd, TagPhotometric)))
	comp := Compression(etUint(t, etMustGet(t, ifd, TagCompression)))
	planar := PlanarConfig(etUint(t, etMustGet(t, ifd, TagPlanarConfiguration)))
	pred := PredictorNone
	if e := ifd.Get(TagPredictor); e != nil {
		pred = Predictor(etUint(t, e))
	}
	if e := ifd.Get(TagExtraSamples); e != nil {
		for _, v := range etUints(t, e) {
			r.ExtraSamples = append(r.ExtraSamples, uint16(v))
		}
	}
	if e := ifd.Get(TagColorMap); e != nil {
		for _, v := range etUints(t, e) {
			r.ColorMap = append(r.ColorMap, uint16(v))
		}
	}

	// block decodes one block down to little-endian raster sample order.
	block := func(raw []byte, rows, rowSamples, stride int) []byte {
		t.Helper()
		rowBytes := (rowSamples*bits + 7) / 8
		buf, err := decompressBlock(comp, raw, rows*rowBytes)
		if err != nil {
			t.Fatalf("decompressBlock: %v", err)
		}
		if len(buf) != rows*rowBytes {
			t.Fatalf("decompressBlock returned %d bytes, want %d", len(buf), rows*rowBytes)
		}
		if err := undoPredictor(buf, rows, rowSamples, stride, bits, pred, f.Order); err != nil {
			t.Fatalf("undoPredictor: %v", err)
		}
		if f.Order == BigEndian && bits >= 8 {
			sb := bits / 8
			for i := 0; i+sb <= len(buf); i += sb {
				encReverseBytes(buf[i : i+sb])
			}
		}
		return buf
	}
	readSample := func(row []byte, sample int) uint64 {
		if bits < 8 {
			bit := sample * bits
			return uint64(row[bit/8]>>uint(8-bits-bit%8)) & (1<<uint(bits) - 1)
		}
		sb := bits / 8
		off := sample * sb
		switch sb {
		case 1:
			return uint64(row[off])
		case 2:
			return uint64(binary.LittleEndian.Uint16(row[off:]))
		case 4:
			return uint64(binary.LittleEndian.Uint32(row[off:]))
		default:
			return binary.LittleEndian.Uint64(row[off:])
		}
	}

	if ifd.IsTiled() {
		tw := int(etUint(t, etMustGet(t, ifd, TagTileWidth)))
		th := int(etUint(t, etMustGet(t, ifd, TagTileLength)))
		blocks, err := ifd.TileData()
		if err != nil {
			t.Fatalf("TileData: %v", err)
		}
		across, down := (w+tw-1)/tw, (h+th-1)/th
		planes := 1
		if planar == PlanarSeparate {
			planes = spp
		}
		if len(blocks) != planes*across*down {
			t.Fatalf("got %d tiles, want %d", len(blocks), planes*across*down)
		}
		for p := 0; p < planes; p++ {
			for ty := 0; ty < down; ty++ {
				for tx := 0; tx < across; tx++ {
					raw := blocks[p*across*down+ty*across+tx]
					x0, y0 := tx*tw, ty*th
					visW, visH := min(tw, w-x0), min(th, h-y0)
					if planar == PlanarChunky {
						buf := block(raw, th, tw*spp, spp)
						rowBytes := (tw*spp*bits + 7) / 8
						for j := 0; j < visH; j++ {
							row := buf[j*rowBytes : (j+1)*rowBytes]
							for x := 0; x < visW; x++ {
								for s := 0; s < spp; s++ {
									r.SetRaw(x0+x, y0+j, s, readSample(row, x*spp+s))
								}
							}
						}
					} else {
						buf := block(raw, th, tw, 1)
						rowBytes := (tw*bits + 7) / 8
						for j := 0; j < visH; j++ {
							row := buf[j*rowBytes : (j+1)*rowBytes]
							for x := 0; x < visW; x++ {
								r.SetRaw(x0+x, y0+j, p, readSample(row, x))
							}
						}
					}
				}
			}
		}
		return r
	}

	rps := int(etUint(t, etMustGet(t, ifd, TagRowsPerStrip)))
	blocks, err := ifd.StripData()
	if err != nil {
		t.Fatalf("StripData: %v", err)
	}
	nStrips := (h + rps - 1) / rps
	if planar == PlanarChunky {
		if len(blocks) != nStrips {
			t.Fatalf("got %d strips, want %d", len(blocks), nStrips)
		}
		for i, raw := range blocks {
			y0 := i * rps
			rows := min(rps, h-y0)
			buf := block(raw, rows, w*spp, spp)
			for j := 0; j < rows; j++ {
				copy(r.Pix[(y0+j)*r.Stride:(y0+j+1)*r.Stride], buf[j*r.Stride:(j+1)*r.Stride])
			}
		}
		return r
	}
	if len(blocks) != spp*nStrips {
		t.Fatalf("got %d strips, want %d", len(blocks), spp*nStrips)
	}
	planeStride := (w*bits + 7) / 8
	for p := 0; p < spp; p++ {
		for i := 0; i < nStrips; i++ {
			raw := blocks[p*nStrips+i]
			y0 := i * rps
			rows := min(rps, h-y0)
			buf := block(raw, rows, w, 1)
			for j := 0; j < rows; j++ {
				row := buf[j*planeStride : (j+1)*planeStride]
				for x := 0; x < w; x++ {
					r.SetRaw(x, y0+j, p, readSample(row, x))
				}
			}
		}
	}
	return r
}

// --- raster helpers -----------------------------------------------------------

func etFill(r *Raster, seed int64) {
	rng := rand.New(rand.NewSource(seed))
	if r.BitsPerSample < 8 {
		max := 1 << uint(r.BitsPerSample)
		for y := 0; y < r.Height; y++ {
			for x := 0; x < r.Width; x++ {
				for s := 0; s < r.SamplesPerPixel; s++ {
					r.SetRaw(x, y, s, uint64(rng.Intn(max)))
				}
			}
		}
		return
	}
	rng.Read(r.Pix)
}

func etNewRaster(t *testing.T, w, h, spp, bits int, format SampleFormat, photo Photometric) *Raster {
	t.Helper()
	r, err := NewRaster(w, h, spp, bits, format)
	if err != nil {
		t.Fatalf("NewRaster(%d, %d, %d, %d, %v): %v", w, h, spp, bits, format, err)
	}
	r.Photometric = photo
	etFill(r, 1)
	return r
}

func etRandPix(pix []byte, seed int64) {
	rand.New(rand.NewSource(seed)).Read(pix)
}

// etCheckRaster compares geometry, colour map and every sample.
func etCheckRaster(t *testing.T, got, want *Raster) {
	t.Helper()
	if got.Width != want.Width || got.Height != want.Height || got.SamplesPerPixel != want.SamplesPerPixel ||
		got.BitsPerSample != want.BitsPerSample || got.SampleFormat != want.SampleFormat || got.Photometric != want.Photometric {
		t.Fatalf("raster mismatch: got %dx%d spp=%d bits=%d %v %v, want %dx%d spp=%d bits=%d %v %v",
			got.Width, got.Height, got.SamplesPerPixel, got.BitsPerSample, got.SampleFormat, got.Photometric,
			want.Width, want.Height, want.SamplesPerPixel, want.BitsPerSample, want.SampleFormat, want.Photometric)
	}
	if !slices.Equal(got.ColorMap, want.ColorMap) {
		t.Fatalf("ColorMap mismatch: got %d values, want %d", len(got.ColorMap), len(want.ColorMap))
	}
	for y := 0; y < want.Height; y++ {
		for x := 0; x < want.Width; x++ {
			for s := 0; s < want.SamplesPerPixel; s++ {
				if g, w := got.Raw(x, y, s), want.Raw(x, y, s); g != w {
					t.Fatalf("sample (%d,%d,%d) = %#x, want %#x", x, y, s, g, w)
				}
			}
		}
	}
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatalf("raster pixel buffers differ: got %d bytes, want %d", len(got.Pix), len(want.Pix))
	}
}

// etEncodeBytes encodes r as a single page and returns the file bytes.
func etEncodeBytes(t *testing.T, r *Raster, opts *EncodeOptions) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := EncodeRaster(&buf, r, opts); err != nil {
		t.Fatalf("EncodeRaster: %v", err)
	}
	return buf.Bytes()
}

// etRoundTrip encodes r, parses the output and checks the decoded raster.
func etRoundTrip(t *testing.T, r *Raster, opts *EncodeOptions) (*File, []byte) {
	t.Helper()
	data := etEncodeBytes(t, r, opts)
	f := etParse(t, data)
	if len(f.IFDs) != 1 {
		t.Fatalf("got %d IFDs, want 1", len(f.IFDs))
	}
	etCheckRaster(t, etDecodeIFD(t, f, f.IFDs[0]), r)
	return f, data
}

// --- header and tag tests -------------------------------------------------------

func TestEncodeRasterHeadersAndTags(t *testing.T) {
	cases := []struct {
		name  string
		order Order
		big   bool
		head  []byte
	}{
		{"classic-le", LittleEndian, false, []byte{'I', 'I', 42, 0}},
		{"classic-be", BigEndian, false, []byte{'M', 'M', 0, 42}},
		{"bigtiff-le", LittleEndian, true, []byte{'I', 'I', 43, 0, 8, 0, 0, 0}},
		{"bigtiff-be", BigEndian, true, []byte{'M', 'M', 0, 43, 0, 8, 0, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := etNewRaster(t, 5, 3, 1, 8, SampleUint, PhotoMinIsBlack)
			opts := &EncodeOptions{Compression: CompressionNone, Order: tc.order, BigTIFF: tc.big}
			f, data := etRoundTrip(t, src, opts)
			if !bytes.HasPrefix(data, tc.head) {
				t.Fatalf("header = % x, want prefix % x", data[:min(8, len(data))], tc.head)
			}
			if f.Order != tc.order || f.BigTIFF != tc.big {
				t.Fatalf("parsed order=%v big=%v, want %v %v", f.Order, f.BigTIFF, tc.order, tc.big)
			}
			ifd := f.IFDs[0]
			etCheckUintTag(t, ifd, TagImageWidth, TypeLong, 5)
			etCheckUintTag(t, ifd, TagImageLength, TypeLong, 3)
			etCheckUintTag(t, ifd, TagBitsPerSample, TypeShort, 8)
			etCheckUintTag(t, ifd, TagCompression, TypeShort, uint64(CompressionNone))
			etCheckUintTag(t, ifd, TagPhotometric, TypeShort, uint64(PhotoMinIsBlack))
			etCheckUintTag(t, ifd, TagSamplesPerPixel, TypeShort, 1)
			etCheckUintTag(t, ifd, TagPlanarConfiguration, TypeShort, uint64(PlanarChunky))
			etCheckUintTag(t, ifd, TagSampleFormat, TypeShort, uint64(SampleUint))
			etCheckUintTag(t, ifd, TagRowsPerStrip, TypeLong, 3)
			offType := TypeLong
			if tc.big {
				offType = TypeLong8
			}
			etCheckEntryType(t, ifd, TagStripOffsets, offType, 1)
			etCheckEntryType(t, ifd, TagStripByteCounts, offType, 1)
			etCheckUintTag(t, ifd, TagStripByteCounts, offType, 15)
			etAbsent(t, ifd, TagPredictor, TagExtraSamples, TagColorMap)
			etAbsent(t, ifd, TagTileWidth, TagTileLength, TagTileOffsets, TagTileByteCounts, TagSubIFDs, TagExifIFD, TagGPSIFD, TagInteropIFD)
		})
	}
}

// --- strips -----------------------------------------------------------------------

func TestEncodeRasterStripsNone(t *testing.T) {
	for _, order := range []Order{LittleEndian, BigEndian} {
		for _, big := range []bool{false, true} {
			for _, rps := range []int{0, 1, 3, 7, 100} {
				for _, planar := range []PlanarConfig{PlanarChunky, PlanarSeparate} {
					name := fmt.Sprintf("%v/big=%v/rps=%d/%v", order, big, rps, planar)
					t.Run(name, func(t *testing.T) {
						src := etNewRaster(t, 5, 7, 3, 16, SampleUint, PhotoRGB)
						opts := &EncodeOptions{Compression: CompressionNone, Order: order, BigTIFF: big, RowsPerStrip: rps, Planar: planar}
						f, _ := etRoundTrip(t, src, opts)
						ifd := f.IFDs[0]
						wantRPS := uint64(rps)
						if rps == 0 {
							wantRPS = 7
						}
						etCheckUintTag(t, ifd, TagRowsPerStrip, TypeLong, wantRPS)
						etCheckUintTag(t, ifd, TagPlanarConfiguration, TypeShort, uint64(planar))
						wantBlocks := (7 + int(wantRPS) - 1) / int(wantRPS)
						if planar == PlanarSeparate {
							wantBlocks *= 3
						}
						blocks, err := ifd.StripData()
						if err != nil {
							t.Fatalf("StripData: %v", err)
						}
						if len(blocks) != wantBlocks {
							t.Fatalf("got %d strips, want %d", len(blocks), wantBlocks)
						}
						etAbsent(t, ifd, TagTileWidth, TagTileLength, TagTileOffsets, TagTileByteCounts, TagPredictor, TagExtraSamples)
					})
				}
			}
		}
	}
}

func TestEncodeStripShortLastNone(t *testing.T) {
	src := etNewRaster(t, 5, 7, 3, 16, SampleUint, PhotoRGB)
	data := etEncodeBytes(t, src, &EncodeOptions{Compression: CompressionNone, RowsPerStrip: 3})
	ifd := etParse(t, data).IFDs[0]
	blocks, err := ifd.StripData()
	if err != nil {
		t.Fatalf("StripData: %v", err)
	}
	want := []uint64{3 * 30, 3 * 30, 1 * 30}
	if len(blocks) != len(want) {
		t.Fatalf("got %d strips, want %d", len(blocks), len(want))
	}
	counts := etUints(t, etMustGet(t, ifd, TagStripByteCounts))
	for i, w := range want {
		if uint64(len(blocks[i])) != w || counts[i] != w {
			t.Fatalf("strip %d: block %d bytes, tag %d, want %d", i, len(blocks[i]), counts[i], w)
		}
	}

	// PlanarSeparate: 3 planes, each with strips of 3, 3 and 1 rows of 10 bytes.
	planar := etNewRaster(t, 5, 7, 3, 16, SampleUint, PhotoRGB)
	data = etEncodeBytes(t, planar, &EncodeOptions{Compression: CompressionNone, RowsPerStrip: 3, Planar: PlanarSeparate})
	ifd = etParse(t, data).IFDs[0]
	blocks, err = ifd.StripData()
	if err != nil {
		t.Fatalf("StripData: %v", err)
	}
	if len(blocks) != 9 {
		t.Fatalf("got %d strips, want 9", len(blocks))
	}
	for i, b := range blocks {
		wantLen := 3 * 10
		if i%3 == 2 {
			wantLen = 1 * 10
		}
		if len(b) != wantLen {
			t.Fatalf("strip %d has %d bytes, want %d", i, len(b), wantLen)
		}
	}
}

// --- tiles ------------------------------------------------------------------------

func TestEncodeRasterTilesNone(t *testing.T) {
	geoms := []struct{ w, h, tw, th int }{
		{39, 20, 16, 16},
		{16, 16, 16, 16},
		{17, 35, 16, 32},
		{5, 3, 16, 16},
		{32, 48, 32, 16},
	}
	for _, g := range geoms {
		for _, order := range []Order{LittleEndian, BigEndian} {
			for _, planar := range []PlanarConfig{PlanarChunky, PlanarSeparate} {
				name := fmt.Sprintf("%dx%d/tile%dx%d/%v/%v", g.w, g.h, g.tw, g.th, order, planar)
				t.Run(name, func(t *testing.T) {
					src := etNewRaster(t, g.w, g.h, 3, 16, SampleUint, PhotoRGB)
					// RowsPerStrip must be ignored in tiled mode.
					opts := &EncodeOptions{Compression: CompressionNone, Order: order, TileWidth: g.tw, TileHeight: g.th, Planar: planar, RowsPerStrip: 2}
					f, _ := etRoundTrip(t, src, opts)
					ifd := f.IFDs[0]
					etCheckUintTag(t, ifd, TagTileWidth, TypeLong, uint64(g.tw))
					etCheckUintTag(t, ifd, TagTileLength, TypeLong, uint64(g.th))
					etCheckUintTag(t, ifd, TagPlanarConfiguration, TypeShort, uint64(planar))
					etAbsent(t, ifd, TagRowsPerStrip, TagStripOffsets, TagStripByteCounts, TagPredictor, TagExtraSamples)
					across, down := (g.w+g.tw-1)/g.tw, (g.h+g.th-1)/g.th
					n := across * down
					if planar == PlanarSeparate {
						n *= 3
					}
					blocks, err := ifd.TileData()
					if err != nil {
						t.Fatalf("TileData: %v", err)
					}
					if len(blocks) != n {
						t.Fatalf("got %d tiles, want %d", len(blocks), n)
					}
					rowBytes := (g.tw*3*16 + 7) / 8
					if planar == PlanarSeparate {
						rowBytes = (g.tw*16 + 7) / 8
					}
					for i, b := range blocks {
						if len(b) != g.th*rowBytes {
							t.Fatalf("tile %d has %d bytes, want %d", i, len(b), g.th*rowBytes)
						}
					}
				})
			}
		}
	}
}

func TestEncodeTilePaddingNone(t *testing.T) {
	t.Run("gray8", func(t *testing.T) {
		src := etNewRaster(t, 5, 3, 1, 8, SampleUint, PhotoMinIsBlack)
		data := etEncodeBytes(t, src, &EncodeOptions{Compression: CompressionNone, TileWidth: 16, TileHeight: 16})
		blocks, err := etParse(t, data).IFDs[0].TileData()
		if err != nil {
			t.Fatalf("TileData: %v", err)
		}
		if len(blocks) != 1 || len(blocks[0]) != 16*16 {
			t.Fatalf("got %d tiles, first %d bytes; want 1 tile of 256 bytes", len(blocks), len(blocks[0]))
		}
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				want := byte(0)
				if x < 5 && y < 3 {
					want = src.Pix[y*src.Stride+x]
				}
				if got := blocks[0][y*16+x]; got != want {
					t.Fatalf("tile pixel (%d,%d) = %d, want %d", x, y, got, want)
				}
			}
		}
	})
	t.Run("gray4-chunky", func(t *testing.T) {
		src := etNewRaster(t, 5, 3, 1, 4, SampleUint, PhotoMinIsBlack)
		data := etEncodeBytes(t, src, &EncodeOptions{Compression: CompressionNone, TileWidth: 16, TileHeight: 16})
		blocks, err := etParse(t, data).IFDs[0].TileData()
		if err != nil {
			t.Fatalf("TileData: %v", err)
		}
		if len(blocks) != 1 || len(blocks[0]) != 16*8 {
			t.Fatalf("got %d tiles, first %d bytes; want 1 tile of 128 bytes", len(blocks), len(blocks[0]))
		}
		for y := 0; y < 16; y++ {
			row := blocks[0][y*8 : (y+1)*8]
			for x := 0; x < 16; x++ {
				got := uint64(row[x/2]>>uint(4*(1-x%2))) & 0xf
				want := uint64(0)
				if x < 5 && y < 3 {
					want = src.Raw(x, y, 0)
				}
				if got != want {
					t.Fatalf("tile sample (%d,%d) = %#x, want %#x", x, y, got, want)
				}
			}
		}
	})
	t.Run("gray1-planar", func(t *testing.T) {
		src := etNewRaster(t, 5, 3, 1, 1, SampleUint, PhotoMinIsBlack)
		data := etEncodeBytes(t, src, &EncodeOptions{Compression: CompressionNone, TileWidth: 16, TileHeight: 16, Planar: PlanarSeparate})
		blocks, err := etParse(t, data).IFDs[0].TileData()
		if err != nil {
			t.Fatalf("TileData: %v", err)
		}
		if len(blocks) != 1 || len(blocks[0]) != 16*2 {
			t.Fatalf("got %d tiles, first %d bytes; want 1 tile of 32 bytes", len(blocks), len(blocks[0]))
		}
		for y := 0; y < 16; y++ {
			row := blocks[0][y*2 : (y+1)*2]
			for x := 0; x < 16; x++ {
				got := uint64(row[x/8]>>uint(7-x%8)) & 1
				want := uint64(0)
				if x < 5 && y < 3 {
					want = src.Raw(x, y, 0)
				}
				if got != want {
					t.Fatalf("tile sample (%d,%d) = %d, want %d", x, y, got, want)
				}
			}
		}
	})
}

// --- bit depths and sample formats -------------------------------------------------

func TestEncodeRasterBitDepthMatrixNone(t *testing.T) {
	cases := []struct {
		bits   int
		format SampleFormat
	}{
		{1, SampleUint}, {2, SampleUint}, {4, SampleUint},
		{8, SampleUint}, {8, SampleInt},
		{16, SampleUint}, {16, SampleInt},
		{32, SampleUint}, {32, SampleInt}, {32, SampleFloat},
		{64, SampleUint}, {64, SampleInt}, {64, SampleFloat},
	}
	for _, c := range cases {
		for _, order := range []Order{LittleEndian, BigEndian} {
			for _, planar := range []PlanarConfig{PlanarChunky, PlanarSeparate} {
				name := fmt.Sprintf("%dbit/%v/%v/%v", c.bits, c.format, order, planar)
				t.Run(name, func(t *testing.T) {
					src := etNewRaster(t, 5, 3, 1, c.bits, c.format, PhotoMinIsBlack)
					f, _ := etRoundTrip(t, src, &EncodeOptions{Compression: CompressionNone, Order: order, Planar: planar})
					ifd := f.IFDs[0]
					etCheckUintTag(t, ifd, TagBitsPerSample, TypeShort, uint64(c.bits))
					etCheckUintTag(t, ifd, TagSampleFormat, TypeShort, uint64(c.format))
					etCheckUintTag(t, ifd, TagPhotometric, TypeShort, uint64(PhotoMinIsBlack))
					etAbsent(t, ifd, TagExtraSamples)
				})
			}
		}
	}
}

func TestEncodeRasterTileBitDepthsNone(t *testing.T) {
	cases := []struct {
		bits   int
		spp    int
		format SampleFormat
		photo  Photometric
	}{
		{1, 1, SampleUint, PhotoMinIsBlack},
		{2, 3, SampleUint, PhotoRGB},
		{4, 3, SampleUint, PhotoRGB},
		{8, 1, SampleUint, PhotoMinIsBlack},
		{8, 1, SampleInt, PhotoMinIsBlack},
		{16, 3, SampleUint, PhotoRGB},
		{16, 1, SampleInt, PhotoMinIsBlack},
		{32, 1, SampleFloat, PhotoMinIsBlack},
		{32, 3, SampleInt, PhotoRGB},
		{64, 1, SampleFloat, PhotoMinIsBlack},
		{64, 1, SampleUint, PhotoMinIsBlack},
	}
	for _, c := range cases {
		for _, order := range []Order{LittleEndian, BigEndian} {
			for _, planar := range []PlanarConfig{PlanarChunky, PlanarSeparate} {
				name := fmt.Sprintf("%dbit-spp%d/%v/%v/%v", c.bits, c.spp, c.format, order, planar)
				t.Run(name, func(t *testing.T) {
					src := etNewRaster(t, 19, 5, c.spp, c.bits, c.format, c.photo)
					opts := &EncodeOptions{Compression: CompressionNone, Order: order, TileWidth: 16, TileHeight: 16, Planar: planar}
					etRoundTrip(t, src, opts)
				})
			}
		}
	}
}

// --- photometric interpretations ------------------------------------------------------

func TestEncodeRasterPhotometricNone(t *testing.T) {
	run := func(t *testing.T, r *Raster, wantExtras []uint16) {
		t.Helper()
		f, _ := etRoundTrip(t, r, &EncodeOptions{Compression: CompressionNone})
		ifd := f.IFDs[0]
		etCheckUintTag(t, ifd, TagPhotometric, TypeShort, uint64(r.Photometric))
		if len(wantExtras) == 0 {
			etAbsent(t, ifd, TagExtraSamples)
			return
		}
		vals := make([]uint64, len(wantExtras))
		for i, v := range wantExtras {
			vals[i] = uint64(v)
		}
		etCheckUintTag(t, ifd, TagExtraSamples, TypeShort, vals...)
	}
	newPalette := func(t *testing.T, w, h, bits int) *Raster {
		t.Helper()
		r := etNewRaster(t, w, h, 1, bits, SampleUint, PhotoPalette)
		cm := make([]uint16, 3*(1<<uint(bits)))
		for i := range cm {
			cm[i] = uint16(i*911 + 17)
		}
		r.ColorMap = cm
		return r
	}
	cases := []struct {
		name       string
		r          *Raster
		wantExtras []uint16
	}{
		{"gray8-minisblack", etNewRaster(t, 6, 4, 1, 8, SampleUint, PhotoMinIsBlack), nil},
		{"gray8-miniswhite", etNewRaster(t, 6, 4, 1, 8, SampleUint, PhotoMinIsWhite), nil},
		{"gray16-minisblack", etNewRaster(t, 6, 4, 1, 16, SampleUint, PhotoMinIsBlack), nil},
		{"gray8-minisblack-2samples-auto", etNewRaster(t, 6, 4, 2, 8, SampleUint, PhotoMinIsBlack), []uint16{ExtraUnassociated}},
		{"gray8-miniswhite-2samples-explicit", func() *Raster {
			r := etNewRaster(t, 6, 4, 2, 8, SampleUint, PhotoMinIsWhite)
			r.ExtraSamples = []uint16{ExtraAssociated}
			return r
		}(), []uint16{ExtraAssociated}},
		{"rgb8-3", etNewRaster(t, 6, 4, 3, 8, SampleUint, PhotoRGB), nil},
		{"rgb8-4-auto", etNewRaster(t, 6, 4, 4, 8, SampleUint, PhotoRGB), []uint16{ExtraUnassociated}},
		{"rgb8-4-associated", func() *Raster {
			r := etNewRaster(t, 6, 4, 4, 8, SampleUint, PhotoRGB)
			r.ExtraSamples = []uint16{ExtraAssociated}
			return r
		}(), []uint16{ExtraAssociated}},
		{"rgb8-4-unspecified", func() *Raster {
			r := etNewRaster(t, 6, 4, 4, 8, SampleUint, PhotoRGB)
			r.ExtraSamples = []uint16{ExtraUnspecified}
			return r
		}(), []uint16{ExtraUnspecified}},
		{"rgb16-4-auto", etNewRaster(t, 6, 4, 4, 16, SampleUint, PhotoRGB), []uint16{ExtraUnassociated}},
		{"rgb8-5-two-extras", func() *Raster {
			r := etNewRaster(t, 6, 4, 5, 8, SampleUint, PhotoRGB)
			r.ExtraSamples = []uint16{ExtraAssociated, ExtraUnassociated}
			return r
		}(), []uint16{ExtraAssociated, ExtraUnassociated}},
		{"rgb8-5-auto", etNewRaster(t, 6, 4, 5, 8, SampleUint, PhotoRGB), []uint16{ExtraUnassociated, ExtraUnassociated}},
		{"rgb16-3", etNewRaster(t, 6, 4, 3, 16, SampleUint, PhotoRGB), nil},
		{"rgb32float-3", etNewRaster(t, 6, 4, 3, 32, SampleFloat, PhotoRGB), nil},
		{"cmyk8", etNewRaster(t, 6, 4, 4, 8, SampleUint, PhotoCMYK), nil},
		{"mask1", etNewRaster(t, 6, 4, 1, 1, SampleUint, PhotoMask), nil},
		{"mask8", etNewRaster(t, 6, 4, 1, 8, SampleUint, PhotoMask), nil},
		{"mask16", etNewRaster(t, 6, 4, 1, 16, SampleUint, PhotoMask), nil},
		{"palette2", newPalette(t, 6, 4, 2), nil},
		{"palette4", newPalette(t, 6, 4, 4), nil},
		{"palette8", newPalette(t, 6, 4, 8), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { run(t, tc.r, tc.wantExtras) })
	}
}

func TestEncodePaletteChunkAndPlanar(t *testing.T) {
	for _, bits := range []int{4, 8} {
		for _, order := range []Order{LittleEndian, BigEndian} {
			for _, tiled := range []bool{false, true} {
				name := fmt.Sprintf("%dbit/%v/tiled=%v", bits, order, tiled)
				t.Run(name, func(t *testing.T) {
					r, err := NewRaster(21, 19, 1, bits, SampleUint)
					if err != nil {
						t.Fatal(err)
					}
					r.Photometric = PhotoPalette
					r.ColorMap = make([]uint16, 3*(1<<uint(bits)))
					for i := range r.ColorMap {
						r.ColorMap[i] = uint16((i*3571 + 12345) & 0xffff)
					}
					etFill(r, 9)
					opts := &EncodeOptions{Compression: CompressionNone, Order: order, Planar: PlanarSeparate}
					if tiled {
						opts.TileWidth, opts.TileHeight = 16, 16
					}
					f, _ := etRoundTrip(t, r, opts)
					etCheckUintTag(t, f.IFDs[0], TagColorMap, TypeShort, func() []uint64 {
						out := make([]uint64, len(r.ColorMap))
						for i, v := range r.ColorMap {
							out[i] = uint64(v)
						}
						return out
					}()...)
				})
			}
		}
	}
}
