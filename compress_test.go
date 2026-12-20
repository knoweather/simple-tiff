package tiff

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

type blockVector struct {
	Name    string `json:"name"`
	Comp    string `json:"comp"`
	Raw     string `json:"raw"`
	Encoded string `json:"encoded"`
}

type predictorVector struct {
	Name       string `json:"name"`
	Predictor  int    `json:"predictor"`
	Bits       int    `json:"bits"`
	Rows       int    `json:"rows"`
	RowSamples int    `json:"rowSamples"`
	Stride     int    `json:"stride"`
	Order      string `json:"order"`
	Raw        string `json:"raw"`
	Encoded    string `json:"encoded"`
}

type codecManifest struct {
	Blocks     []blockVector     `json:"blocks"`
	Predictors []predictorVector `json:"predictors"`
}

func loadManifest(t *testing.T) codecManifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "codec", "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m codecManifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if len(m.Blocks) == 0 || len(m.Predictors) == 0 {
		t.Fatal("manifest is empty")
	}
	return m
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "codec", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func namedCompression(t *testing.T, name string) Compression {
	t.Helper()
	switch name {
	case "none":
		return CompressionNone
	case "lzw":
		return CompressionLZW
	case "deflate":
		return CompressionDeflate
	case "olddeflate":
		return CompressionOldDeflate
	case "packbits":
		return CompressionPackBits
	}
	t.Fatalf("unknown compression name %q", name)
	return 0
}

// rawDatasets are the raw payloads used for encode round trips and for the
// optional dump checked against external decoders.
var rawDatasets = []string{
	"raw_empty.bin", "raw_1b.bin", "raw_2b.bin", "raw_3b.bin", "raw_4b.bin",
	"raw_text.bin", "raw_ramp.bin", "raw_random.bin", "raw_runs.bin", "raw_strip.bin",
}

var blockCompressions = []Compression{
	CompressionNone, CompressionLZW, CompressionDeflate, CompressionOldDeflate, CompressionPackBits,
}

func TestDecompressReferenceVectors(t *testing.T) {
	m := loadManifest(t)
	for _, v := range m.Blocks {
		v := v
		t.Run(v.Name, func(t *testing.T) {
			comp := namedCompression(t, v.Comp)
			raw := readFixture(t, v.Raw)
			enc := readFixture(t, v.Encoded)

			got, err := decompressBlock(comp, enc, len(raw))
			if err != nil {
				t.Fatalf("decompressBlock: %v", err)
			}
			if !bytes.Equal(got, raw) {
				t.Fatalf("decoded %d bytes, want %d; content differs", len(got), len(raw))
			}
			if comp == CompressionNone {
				return
			}
			// The compressed payload must not decode to any other length.
			if _, err := decompressBlock(comp, enc, len(raw)+1); !errors.Is(err, ErrCorrupt) {
				t.Errorf("expected %d bytes: err = %v, want ErrCorrupt", len(raw)+1, err)
			}
			if len(raw) > 0 {
				if _, err := decompressBlock(comp, enc, len(raw)-1); !errors.Is(err, ErrCorrupt) {
					t.Errorf("expected %d bytes: err = %v, want ErrCorrupt", len(raw)-1, err)
				}
			}
		})
	}
}

func TestDecompressTruncatedAndPerturbedVectors(t *testing.T) {
	m := loadManifest(t)
	for _, v := range m.Blocks {
		comp := namedCompression(t, v.Comp)
		if comp == CompressionNone {
			continue
		}
		raw := readFixture(t, v.Raw)
		enc := readFixture(t, v.Encoded)
		t.Run(v.Name, func(t *testing.T) {
			// Large payloads are probed at every step bytes to keep the test
			// fast; small ones exhaustively.
			step := 1 + len(enc)/2048
			// Truncations may lose only redundant trailing bytes (for example
			// a missing EOI), but must never yield wrong output or panic.
			for n := 0; n < len(enc); n += step {
				out, err := decompressBlock(comp, enc[:n], len(raw))
				if err == nil && !bytes.Equal(out, raw) {
					t.Fatalf("truncated to %d bytes decoded to wrong data", n)
				}
			}
			// Perturbed payloads must either fail with ErrCorrupt or decode to
			// exactly len(raw) bytes; payload bytes of PackBits carry data
			// directly, so a valid but different result is not an error.
			for i := 0; i < len(enc); i += step {
				bad := append([]byte(nil), enc...)
				bad[i] ^= 0x10
				out, err := decompressBlock(comp, bad, len(raw))
				if err != nil && !errors.Is(err, ErrCorrupt) {
					t.Fatalf("corrupt byte %d: err = %v, want ErrCorrupt", i, err)
				}
				if err == nil && len(out) != len(raw) {
					t.Fatalf("corrupt byte %d: decoded %d bytes, want %d", i, len(out), len(raw))
				}
			}
		})
	}
}

func TestCompressRoundTrip(t *testing.T) {
	m := loadManifest(t)
	raws := map[string][]byte{
		"empty":  {},
		"1b":     []byte("A"),
		"2b":     {0x00, 0xff},
		"3b":     []byte("aaa"),
		"4b":     []byte("abab"),
		"text":   readFixture(t, "raw_text.bin"),
		"ramp":   readFixture(t, "raw_ramp.bin"),
		"random": readFixture(t, "raw_random.bin"),
		"runs":   readFixture(t, "raw_runs.bin"),
		"strip":  readFixture(t, "raw_strip.bin"),
		"zeros":  make([]byte, 4096),
		"ones":   bytes.Repeat([]byte{0xff}, 3000),
		"incr":   incrBytes(70000),
	}
	// Round-trip every reference vector's raw payload as well.
	for _, v := range m.Blocks {
		if _, ok := raws[v.Name]; !ok {
			raws[v.Name] = readFixture(t, v.Raw)
		}
	}
	for name, raw := range raws {
		for _, comp := range blockCompressions {
			levels := []int{-1}
			if comp == CompressionDeflate || comp == CompressionOldDeflate {
				levels = []int{-1, 0, 1, 5, 9}
			}
			for _, level := range levels {
				enc, err := compressBlock(comp, raw, level)
				if err != nil {
					t.Fatalf("%s comp %d level %d: compressBlock: %v", name, comp, level, err)
				}
				dec, err := decompressBlock(comp, enc, len(raw))
				if err != nil {
					t.Fatalf("%s comp %d level %d: decompressBlock: %v", name, comp, level, err)
				}
				if !bytes.Equal(dec, raw) {
					t.Fatalf("%s comp %d level %d: round trip mismatch", name, comp, level)
				}
			}
		}
	}
}

func incrBytes(n int) []byte {
	b := make([]byte, n)
	v := byte(0)
	for i := range b {
		b[i] = v
		v += byte(i>>6) + 1
	}
	return b
}

func TestCompressLargeBlocks(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 1 MiB codec round trips in short mode")
	}
	const size = 1 << 20
	rng := rand.New(rand.NewSource(0x7157))
	random := make([]byte, size)
	rng.Read(random)
	mixed := make([]byte, size)
	for i := 0; i < size; {
		switch rng.Intn(3) {
		case 0:
			n := rng.Intn(500) + 1
			b := byte(rng.Intn(256))
			for k := 0; k < n && i < size; k, i = k+1, i+1 {
				mixed[i] = b
			}
		default:
			n := rng.Intn(200) + 1
			for k := 0; k < n && i < size; k, i = k+1, i+1 {
				mixed[i] = byte(rng.Intn(256))
			}
		}
	}
	for name, raw := range map[string][]byte{
		"random": random,
		"mixed":  mixed,
		"zeros":  make([]byte, size),
	} {
		for _, comp := range blockCompressions {
			enc, err := compressBlock(comp, raw, -1)
			if err != nil {
				t.Fatalf("%s comp %d: compressBlock: %v", name, comp, err)
			}
			dec, err := decompressBlock(comp, enc, len(raw))
			if err != nil {
				t.Fatalf("%s comp %d: decompressBlock: %v", name, comp, err)
			}
			if !bytes.Equal(dec, raw) {
				t.Fatalf("%s comp %d: round trip mismatch", name, comp)
			}
		}
	}
}

func TestCompressionUnsupported(t *testing.T) {
	for _, comp := range []Compression{0, CompressionCCITT1D, CompressionCCITTG3, CompressionCCITTG4,
		CompressionOldJPEG, CompressionJPEG, 12345, 65535} {
		if _, err := decompressBlock(comp, []byte{1, 2, 3}, 3); !errors.Is(err, ErrUnsupported) {
			t.Errorf("decompressBlock(%d): err = %v, want ErrUnsupported", comp, err)
		}
		if _, err := compressBlock(comp, []byte{1, 2, 3}, -1); !errors.Is(err, ErrUnsupported) {
			t.Errorf("compressBlock(%d): err = %v, want ErrUnsupported", comp, err)
		}
	}
	if _, err := compressBlock(CompressionDeflate, []byte{1}, 99); !errors.Is(err, ErrUnsupported) {
		t.Errorf("compressBlock(deflate, level 99): err = %v, want ErrUnsupported", err)
	}
}

func TestDecompressErrors(t *testing.T) {
	// lzwCodes packs 9-bit codes into a TIFF LZW stream.
	lzwCodes := func(codes ...uint) []byte {
		var w bitWriter
		for _, c := range codes {
			w.write(c, 9)
		}
		return w.flush()
	}
	// kwkwk is a hand-assembled stream exercising the KwKwK case twice:
	// Clear, 'A', 'B', 259 ("BB", not yet defined), 260 ("BBB"), EOI.
	kwkwk := lzwCodes(lzwClear, 'A', 'B', lzwFirst+1, lzwFirst+2, lzwEOI)

	cases := []struct {
		name     string
		comp     Compression
		src      []byte
		expected int
		want     error
	}{
		{"none short", CompressionNone, []byte{1, 2}, 3, ErrCorrupt},
		{"none negative expected", CompressionNone, nil, -1, ErrCorrupt},
		{"lzw negative expected", CompressionLZW, nil, -1, ErrCorrupt},
		{"lzw code after clear not literal", CompressionLZW, lzwCodes(lzwClear, 300, lzwEOI), 1, ErrCorrupt},
		{"lzw first code not literal", CompressionLZW, lzwCodes(300), 1, ErrCorrupt},
		{"lzw code out of range", CompressionLZW, lzwCodes(lzwClear, 'A', 300, lzwEOI), 2, ErrCorrupt},
		{"lzw output overflow", CompressionLZW, lzwCodes(lzwClear, 'A', 'A', lzwEOI), 1, ErrCorrupt},
		{"lzw eoi early", CompressionLZW, lzwCodes(lzwClear, 'A', lzwEOI), 2, ErrCorrupt},
		{"lzw eoi missing", CompressionLZW, lzwCodes(lzwClear, 'A'), 2, ErrCorrupt},
		{"lzw empty expected nonempty", CompressionLZW, nil, 1, ErrCorrupt},
		{"lzw nonzero expected zero", CompressionLZW, lzwCodes(lzwClear, 'A', lzwEOI), 0, ErrCorrupt},
		{"deflate garbage", CompressionDeflate, []byte{0x78, 0x9c, 0xff, 0xff, 0xff}, 4, ErrCorrupt},
		{"deflate empty", CompressionDeflate, nil, 0, ErrCorrupt},
		{"deflate truncated", CompressionDeflate, []byte{0x78, 0x9c, 0x03, 0x00}, 1, ErrCorrupt},
		{"olddeflate bad header", CompressionOldDeflate, []byte{0x00, 0x01, 0x02}, 3, ErrCorrupt},
		{"packbits literal overrun", CompressionPackBits, []byte{0x05, 1, 2, 3}, 6, ErrCorrupt},
		{"packbits run missing data", CompressionPackBits, []byte{0xfe}, 3, ErrCorrupt},
		{"packbits run overflow", CompressionPackBits, []byte{0xfe, 0x07}, 2, ErrCorrupt},
		{"packbits literal overflow", CompressionPackBits, []byte{0x02, 1, 2, 3}, 2, ErrCorrupt},
		{"packbits short output", CompressionPackBits, []byte{0x02, 1, 2, 3}, 4, ErrCorrupt},
		{"packbits noop only", CompressionPackBits, []byte{0x80, 0x80}, 1, ErrCorrupt},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decompressBlock(tc.comp, tc.src, tc.expected)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}

	// Valid hand-built streams.
	got, err := decompressBlock(CompressionLZW, kwkwk, 7)
	if err != nil || string(got) != "ABBBBBB" {
		t.Fatalf("kwkwk stream: got %q, %v; want %q", got, err, "ABBBBBB")
	}
	// An empty stream is accepted only when nothing is expected.
	if got, err := decompressBlock(CompressionLZW, nil, 0); err != nil || len(got) != 0 {
		t.Fatalf("empty lzw stream: got %v, %v", got, err)
	}
	// A missing EOI is tolerated once the expected bytes are complete.
	if got, err := decompressBlock(CompressionLZW, lzwCodes(lzwClear, 'A'), 1); err != nil || string(got) != "A" {
		t.Fatalf("lzw without EOI: got %q, %v", got, err)
	}
}

func TestDecompressZipBombBounded(t *testing.T) {
	bomb, err := compressBlock(CompressionDeflate, make([]byte, 1<<20), 9)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decompressBlock(CompressionDeflate, bomb, 16); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("err = %v, want ErrCorrupt", err)
	}
	// The complete stream still decodes when its full size is expected.
	out, err := decompressBlock(CompressionDeflate, bomb, 1<<20)
	if err != nil || len(out) != 1<<20 {
		t.Fatalf("full decode: len %d, err %v", len(out), err)
	}
}

func TestDecompressRandomInputNeverPanics(t *testing.T) {
	rng := rand.New(rand.NewSource(0xC0DEC))
	comps := []Compression{CompressionNone, CompressionLZW, CompressionDeflate, CompressionPackBits}
	for iter := 0; iter < 3000; iter++ {
		comp := comps[iter%len(comps)]
		src := make([]byte, rng.Intn(48))
		rng.Read(src)
		expected := rng.Intn(64)
		out, err := decompressBlock(comp, src, expected)
		if err == nil {
			if len(out) != expected {
				t.Fatalf("comp %d src %x: nil error with %d bytes, want %d", comp, src, len(out), expected)
			}
			if comp == CompressionNone && !bytes.Equal(out, src[:expected]) {
				t.Fatalf("none comp %x: wrong copy", src)
			}
		} else if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("comp %d src %x: err = %v, want ErrCorrupt", comp, src, err)
		}
	}
}

// TestDumpEncodedBlocks writes this package's encoder output so that
// testdata/codec/verify.py can decode it with imagecodecs, zlib and libtiff.
// It is skipped unless TIFF_CODEC_DUMP names an output directory.
func TestDumpEncodedBlocks(t *testing.T) {
	dir := os.Getenv("TIFF_CODEC_DUMP")
	if dir == "" {
		t.Skip("TIFF_CODEC_DUMP not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	type dumpEntry struct {
		Comp    string `json:"comp"`
		Raw     string `json:"raw"`
		Encoded string `json:"encoded"`
		Level   int    `json:"level"`
	}
	var entries []dumpEntry
	for _, rawName := range rawDatasets {
		raw := readFixture(t, rawName)
		for _, comp := range blockCompressions {
			levels := []int{-1}
			if comp == CompressionDeflate {
				levels = []int{-1, 9}
			}
			for _, level := range levels {
				enc, err := compressBlock(comp, raw, level)
				if err != nil {
					t.Fatalf("%s comp %d: %v", rawName, comp, err)
				}
				encName := "enc_" + string(rune('0'+comp)) + "_" + rawName
				if err := os.WriteFile(filepath.Join(dir, encName), enc, 0o644); err != nil {
					t.Fatal(err)
				}
				entries = append(entries, dumpEntry{Comp: compName(comp), Raw: rawName, Encoded: encName, Level: level})
			}
		}
	}
	data, err := json.MarshalIndent(entries, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "encoded_blocks.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// tiffCase describes a complete strip produced by this package's predictor
// and compressor so testdata/codec/verify.py can embed it in a minimal TIFF
// and check that libtiff/tifffile decode it back to the dumped samples.
type tiffCase struct {
	Name      string `json:"name"`
	Comp      string `json:"comp"`
	CompCode  int    `json:"compCode"`
	Predictor int    `json:"predictor"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Samples   int    `json:"samplesPerPixel"`
	Bits      int    `json:"bitsPerSample"`
	SampleFmt int    `json:"sampleFormat"`
	Order     string `json:"order"`
	Raw       string `json:"raw"`
	Strip     string `json:"strip"`
}

// TestDumpTiffCases is the companion of TestDumpEncodedBlocks: it writes
// predictor+compressor output for whole images. Skipped unless
// TIFF_CODEC_DUMP names an output directory.
func TestDumpTiffCases(t *testing.T) {
	dir := os.Getenv("TIFF_CODEC_DUMP")
	if dir == "" {
		t.Skip("TIFF_CODEC_DUMP not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(0x71FF))
	type shape struct {
		name           string
		width, height  int
		spp, bits, fmt int
		pred           Predictor
		order          Order
		comps          []Compression
	}
	shapes := []shape{
		{"gray8", 23, 17, 1, 8, 1, PredictorNone, LittleEndian,
			[]Compression{CompressionNone, CompressionLZW, CompressionDeflate, CompressionOldDeflate, CompressionPackBits}},
		{"gray8_p2", 23, 17, 1, 8, 1, PredictorHorizontal, LittleEndian,
			[]Compression{CompressionLZW, CompressionDeflate, CompressionPackBits}},
		{"rgb8_p2_be", 11, 7, 3, 8, 1, PredictorHorizontal, BigEndian,
			[]Compression{CompressionLZW, CompressionDeflate, CompressionPackBits}},
		{"gray16_p2_le", 13, 9, 1, 16, 1, PredictorHorizontal, LittleEndian,
			[]Compression{CompressionLZW, CompressionDeflate}},
		{"gray16_p2_be", 13, 9, 1, 16, 1, PredictorHorizontal, BigEndian,
			[]Compression{CompressionLZW, CompressionPackBits}},
		{"rgb16_p2_be", 7, 5, 3, 16, 1, PredictorHorizontal, BigEndian,
			[]Compression{CompressionDeflate}},
		{"rgba16_p2_le", 6, 4, 4, 16, 1, PredictorHorizontal, LittleEndian,
			[]Compression{CompressionLZW}},
		{"gray32_p2_le", 9, 6, 1, 32, 1, PredictorHorizontal, LittleEndian,
			[]Compression{CompressionDeflate}},
		{"gray32_p2_be", 9, 6, 1, 32, 1, PredictorHorizontal, BigEndian,
			[]Compression{CompressionPackBits}},
		{"gray64_p2_be", 7, 5, 1, 64, 1, PredictorHorizontal, BigEndian,
			[]Compression{CompressionDeflate}},
		{"gray64_p2_le", 7, 5, 1, 64, 1, PredictorHorizontal, LittleEndian,
			[]Compression{CompressionLZW}},
		{"f32_p3_le", 14, 5, 1, 32, 3, PredictorFloat, LittleEndian,
			[]Compression{CompressionDeflate, CompressionLZW}},
		{"f32_p3_be", 14, 5, 1, 32, 3, PredictorFloat, BigEndian,
			[]Compression{CompressionDeflate}},
		{"rgb_f32_p3_le", 5, 3, 3, 32, 3, PredictorFloat, LittleEndian,
			[]Compression{CompressionDeflate}},
		{"rgba_f32_p3_be", 4, 3, 4, 32, 3, PredictorFloat, BigEndian,
			[]Compression{CompressionDeflate}},
		{"f64_p3_le", 9, 4, 1, 64, 3, PredictorFloat, LittleEndian,
			[]Compression{CompressionDeflate}},
		{"f64_p3_be", 9, 4, 1, 64, 3, PredictorFloat, BigEndian,
			[]Compression{CompressionLZW, CompressionDeflate}},
	}
	var cases []tiffCase
	for _, sh := range shapes {
		bo := sh.order.byteOrder()
		n := sh.width * sh.height * sh.spp
		raw := make([]byte, n*sh.bits/8)
		for i := 0; i < n; i++ {
			off := i * sh.bits / 8
			switch sh.bits {
			case 8:
				raw[off] = byte(rng.Intn(256))
			case 16:
				bo.PutUint16(raw[off:], uint16(rng.Intn(1<<16)))
			case 32:
				if sh.fmt == 3 {
					bo.PutUint32(raw[off:], math.Float32bits(float32(rng.NormFloat64()*100)))
				} else {
					bo.PutUint32(raw[off:], rng.Uint32())
				}
			case 64:
				if sh.fmt == 3 {
					bo.PutUint64(raw[off:], math.Float64bits(rng.NormFloat64()*1e5))
				} else {
					bo.PutUint64(raw[off:], rng.Uint64())
				}
			}
		}
		for _, comp := range sh.comps {
			name := fmt.Sprintf("%s_%s", sh.name, compName(comp))
			predBuf := cloneBytes(raw)
			if err := applyPredictor(predBuf, sh.height, sh.width*sh.spp, sh.spp, sh.bits, sh.pred, sh.order); err != nil {
				t.Fatalf("%s: applyPredictor: %v", name, err)
			}
			strip, err := compressBlock(comp, predBuf, -1)
			if err != nil {
				t.Fatalf("%s: compressBlock: %v", name, err)
			}
			rawFile := "tiffcase_" + name + "_raw.bin"
			stripFile := "tiffcase_" + name + "_strip.bin"
			if err := os.WriteFile(filepath.Join(dir, rawFile), raw, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, stripFile), strip, 0o644); err != nil {
				t.Fatal(err)
			}
			pred := int(sh.pred)
			if pred == 0 {
				pred = 1
			}
			cases = append(cases, tiffCase{
				Name: name, Comp: compName(comp), CompCode: int(comp), Predictor: pred,
				Width: sh.width, Height: sh.height, Samples: sh.spp, Bits: sh.bits,
				SampleFmt: sh.fmt, Order: sh.order.Marker(), Raw: rawFile, Strip: stripFile,
			})
		}
	}
	data, err := json.MarshalIndent(cases, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tiff_cases.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func compName(c Compression) string {
	switch c {
	case CompressionNone:
		return "none"
	case CompressionLZW:
		return "lzw"
	case CompressionDeflate:
		return "deflate"
	case CompressionOldDeflate:
		return "olddeflate"
	case CompressionPackBits:
		return "packbits"
	}
	return "unknown"
}
