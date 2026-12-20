//go:build js && wasm

// Package wasm exposes the simple-tiff reader, GeoTIFF metadata parser and
// TIFF encoder to JavaScript through a WebAssembly build (GOOS=js
// GOARCH=wasm).
//
// Build:
//
//	GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
//
// JS usage (browser or Node via $GOROOT/lib/wasm/wasm_exec.js):
//
//	const go = new Go()
//	const { instance } = await WebAssembly.instantiate(bytes, go.importObject)
//	go.run(instance)
//	await waitFor(() => globalThis.tiffOpen) // wait for Go-side registration
//
//	globalThis.tiffOpen(new Uint8Array(fileBytes)) // "" or "error: ..."
//	const sum = globalThis.tiffSummary()           // container + IFD summary
//	const geo = globalThis.tiffGeo(0)              // GeoTIFF metadata of IFD 0
//	const px = globalThis.tiffPixels(0)            // {dtype:"rgba8", width, height, bytes}
//	const raw = globalThis.tiffRaster(0)           // native decoded samples
//	const out = globalThis.tiffEncode(w, h, rgba, "deflate") // TIFF bytes (ArrayBuffer)
//	globalThis.tiffClose()
//
// Convention: every fallible function returns the string "error: ..." on
// failure instead of throwing, and no panic crosses back into JS. One parsed
// file is held at a time: tiffOpen replaces it and tiffClose discards it.
package wasm

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"math"
	"strings"
	"syscall/js"

	tiff "github.com/knoweather/simple-tiff"
	"github.com/knoweather/simple-tiff/geotiff"
)

// maxTagValues caps the number of numeric values reported per tag by
// Summary, so a huge ColorMap or ICC profile cannot flood the JS object.
const maxTagValues = 16

// cur is the currently opened file; every exported function reads it, and it
// is nil while no file is open.
var cur *tiff.File

// jsFuncs keeps the registered callbacks reachable so the Go garbage
// collector never finalizes a live JS function.
var jsFuncs []js.Func

// errNoFile is returned by every function that needs an open file.
var errNoFile = errors.New("no file open")

// Run registers the JS global functions and blocks (wasm entry point). A Go
// wasm program must not exit normally, so after registering it parks in
// select {} until the JS side drops the instance.
func Run() {
	g := js.Global()
	reg := func(name string, fn func(args []js.Value) any) {
		wrapped := js.FuncOf(func(_ js.Value, args []js.Value) (ret any) {
			// A panic must never crash the JS host: report it as an error.
			defer func() {
				if r := recover(); r != nil {
					ret = "error: panic: " + fmt.Sprint(r)
				}
			}()
			return fn(args)
		})
		jsFuncs = append(jsFuncs, wrapped)
		g.Set(name, wrapped)
	}

	reg("tiffOpen", func(args []js.Value) any {
		data, err := bytesArg(arg(args, 0), "bytes")
		if err != nil {
			return "error: " + err.Error()
		}
		if err := Open(data); err != nil {
			return "error: " + err.Error()
		}
		return ""
	})
	reg("tiffClose", func([]js.Value) any {
		Close()
		return js.Undefined() // no return value (a Go nil would surface as null)
	})
	reg("tiffSummary", func([]js.Value) any {
		v, err := Summary()
		if err != nil {
			return "error: " + err.Error()
		}
		return v
	})
	reg("tiffGeo", func(args []js.Value) any {
		idx, err := optionalIndex(arg(args, 0))
		if err != nil {
			return "error: " + err.Error()
		}
		v, err := Geo(idx)
		if err != nil {
			return "error: " + err.Error()
		}
		return v
	})
	reg("tiffPixels", func(args []js.Value) any {
		idx, err := optionalIndex(arg(args, 0))
		if err != nil {
			return "error: " + err.Error()
		}
		v, err := Pixels(idx)
		if err != nil {
			return "error: " + err.Error()
		}
		return v
	})
	reg("tiffRaster", func(args []js.Value) any {
		idx, err := optionalIndex(arg(args, 0))
		if err != nil {
			return "error: " + err.Error()
		}
		v, err := Raster(idx)
		if err != nil {
			return "error: " + err.Error()
		}
		return v
	})
	reg("tiffEncode", func(args []js.Value) any {
		width, err := intArg(arg(args, 0), "width")
		if err != nil {
			return "error: " + err.Error()
		}
		height, err := intArg(arg(args, 1), "height")
		if err != nil {
			return "error: " + err.Error()
		}
		rgba, err := bytesArg(arg(args, 2), "rgba")
		if err != nil {
			return "error: " + err.Error()
		}
		v, err := Encode(width, height, rgba, arg(args, 3))
		if err != nil {
			return "error: " + err.Error()
		}
		return v
	})

	select {} // idle until the JS side drops the instance
}

// Open parses a TIFF byte stream, replacing the currently open file. On
// error the previously open file (if any) stays untouched.
func Open(data []byte) error {
	f, err := tiff.ParseBytes(data)
	if err != nil {
		return err
	}
	cur = f
	return nil
}

// Close discards the currently open file.
func Close() { cur = nil }

// Summary returns the container summary as a JS object:
//
//	{byteOrder, bigTIFF, ifdCount, ifds: [{index, width, height,
//	 samplesPerPixel, bitsPerSample, sampleFormat, compression,
//	 compressionCode, photometric, photometricCode, planar, planarCode,
//	 predictor, tiled, tileWidth, tileHeight, rowsPerStrip, stripCount,
//	 tileCount, subIFDCount, tags: [{tag, name, type, count, value}]}]}
//
// Missing compression, planar and predictor tags fall back to None, Chunky
// and None; sampleFormat falls back to SampleUint. tileWidth/tileHeight are
// 0 for stripped IFDs, rowsPerStrip is 0 when absent, stripCount/tileCount
// are the lengths of the StripOffsets/TileOffsets arrays (0 when absent) and
// subIFDCount is the number of attached SubIFDs. Tags appear in file order:
// ASCII values are strings up to the first NUL, numeric tags are a number
// (count 1) or an array of at most the first 16 values (count > 1); values
// that cannot be converted are null.
func Summary() (js.Value, error) {
	if cur == nil {
		return js.Undefined(), errNoFile
	}
	obj := newObject()
	obj.Set("byteOrder", cur.Order.Marker())
	obj.Set("bigTIFF", cur.BigTIFF)
	obj.Set("ifdCount", len(cur.IFDs))
	ifds := newArray()
	for i, ifd := range cur.IFDs {
		o, err := summaryIFD(i, ifd)
		if err != nil {
			return js.Undefined(), err
		}
		ifds.SetIndex(i, o)
	}
	obj.Set("ifds", ifds)
	return obj, nil
}

// summaryIFD builds the Summary object of one IFD.
func summaryIFD(index int, ifd *tiff.IFD) (js.Value, error) {
	if ifd == nil {
		return js.Undefined(), fmt.Errorf("IFD %d is nil", index)
	}
	sf := tiff.SampleUint
	if v, ok := ifd.Uint(tiff.TagSampleFormat); ok {
		sf = tiff.SampleFormat(v)
	}
	comp := tiff.CompressionNone
	if v, ok := ifd.Uint(tiff.TagCompression); ok {
		comp = tiff.Compression(v)
	}
	photo := tiff.Photometric(0)
	if v, ok := ifd.Uint(tiff.TagPhotometric); ok {
		photo = tiff.Photometric(v)
	}
	planar := tiff.PlanarChunky
	if v, ok := ifd.Uint(tiff.TagPlanarConfiguration); ok {
		planar = tiff.PlanarConfig(v)
	}
	pred := tiff.PredictorNone
	if v, ok := ifd.Uint(tiff.TagPredictor); ok {
		pred = tiff.Predictor(v)
	}
	tiled := ifd.IsTiled()
	var tileW, tileH uint64
	if tiled {
		tileW = tagUint(ifd, tiff.TagTileWidth)
		tileH = tagUint(ifd, tiff.TagTileLength)
	}

	o := newObject()
	o.Set("index", index)
	o.Set("width", int(tagUint(ifd, tiff.TagImageWidth)))
	o.Set("height", int(tagUint(ifd, tiff.TagImageLength)))
	o.Set("samplesPerPixel", int(tagUint(ifd, tiff.TagSamplesPerPixel)))
	o.Set("bitsPerSample", int(tagUint(ifd, tiff.TagBitsPerSample)))
	o.Set("sampleFormat", sf.String())
	o.Set("compression", comp.String())
	o.Set("compressionCode", int(comp))
	o.Set("photometric", photo.String())
	o.Set("photometricCode", int(photo))
	o.Set("planar", planar.String())
	o.Set("planarCode", int(planar))
	o.Set("predictor", pred.String())
	o.Set("tiled", tiled)
	o.Set("tileWidth", int(tileW))
	o.Set("tileHeight", int(tileH))
	o.Set("rowsPerStrip", int(tagUint(ifd, tiff.TagRowsPerStrip)))
	o.Set("stripCount", entryCount(ifd, tiff.TagStripOffsets))
	o.Set("tileCount", entryCount(ifd, tiff.TagTileOffsets))
	o.Set("subIFDCount", len(ifd.SubIFDs))

	tags := newArray()
	for i := range ifd.Entries {
		e := &ifd.Entries[i]
		t := newObject()
		t.Set("tag", int(e.Tag))
		t.Set("name", tiff.TagName(e.Tag))
		t.Set("type", e.Type.String())
		t.Set("count", int(e.Count))
		t.Set("value", tagValue(e))
		tags.SetIndex(i, t)
	}
	o.Set("tags", tags)
	return o, nil
}

// tagValue converts an entry value for JS: ASCII becomes a string, a single
// numeric value a number, several numeric values an array of at most
// maxTagValues floats; non-numeric values become null.
func tagValue(e *tiff.Entry) js.Value {
	if e.Type == tiff.TypeASCII {
		return js.ValueOf(e.String())
	}
	if e.Count == 0 {
		return js.Null()
	}
	if e.Count == 1 {
		if v, ok := e.FloatAt(0); ok {
			return js.ValueOf(v)
		}
		return js.Null()
	}
	n := e.Count
	if n > maxTagValues {
		n = maxTagValues
	}
	vals := make([]float64, 0, n)
	for i := 0; i < int(n); i++ {
		v, ok := e.FloatAt(i)
		if !ok {
			return js.Null()
		}
		vals = append(vals, v)
	}
	return floatsToJS(vals)
}

// Geo returns the GeoTIFF metadata of IFD ifdIndex (0 when no index is
// given) as a JS object:
//
//	{ifdIndex, hasGeo, pixelScale, tiepoints, transformation,
//	 keys: [{id, name, location, count, value, doubles, text}],
//	 affine: {a, b, c, d, e, f}, pixelIsPoint, epsg, crs, nodata,
//	 nodataValue, gdalMetadata}
//
// hasGeo is true when the IFD carries any GeoKey or a ModelPixelScale,
// ModelTiepoint or ModelTransformation tag. pixelScale, tiepoints,
// transformation, a key's doubles, affine, epsg and nodataValue are null
// when absent (nodataValue is also null for NaN); a key's text is null
// unless its location is GeoAsciiParams. crs is "" when no EPSG code can be
// determined.
func Geo(ifdIndex int) (js.Value, error) {
	ifd, err := ifdAt(ifdIndex)
	if err != nil {
		return js.Undefined(), err
	}
	g, err := geotiff.Parse(ifd)
	if err != nil {
		return js.Undefined(), err
	}
	obj := newObject()
	obj.Set("ifdIndex", ifdIndex)
	obj.Set("hasGeo", len(g.Keys) > 0 || g.PixelScale != nil || g.Tiepoints != nil || g.Transformation != nil)
	obj.Set("pixelScale", floatsToJS(g.PixelScale))
	obj.Set("tiepoints", floatsToJS(g.Tiepoints))
	obj.Set("transformation", floatsToJS(g.Transformation))

	keys := newArray()
	for i, k := range g.Keys {
		ko := newObject()
		ko.Set("id", int(k.ID))
		ko.Set("name", k.Name)
		ko.Set("location", int(k.Location))
		ko.Set("count", int(k.Count))
		ko.Set("value", int(k.Value))
		ko.Set("doubles", floatsToJS(k.Doubles))
		if s, ok := k.String(); ok {
			ko.Set("text", s)
		} else {
			ko.Set("text", js.Null())
		}
		keys.SetIndex(i, ko)
	}
	obj.Set("keys", keys)

	if aff, err := g.Transform(); err == nil {
		ao := newObject()
		ao.Set("a", aff.A)
		ao.Set("b", aff.B)
		ao.Set("c", aff.C)
		ao.Set("d", aff.D)
		ao.Set("e", aff.E)
		ao.Set("f", aff.F)
		obj.Set("affine", ao)
	} else {
		obj.Set("affine", js.Null())
	}
	obj.Set("pixelIsPoint", g.PixelIsPoint())
	if code, ok := g.EPSGCode(); ok {
		obj.Set("epsg", code)
	} else {
		obj.Set("epsg", js.Null())
	}
	obj.Set("crs", g.CRSDescription())
	obj.Set("nodata", g.Nodata)
	if v, ok := g.NodataValue(); ok && !math.IsNaN(v) {
		obj.Set("nodataValue", v)
	} else {
		obj.Set("nodataValue", js.Null())
	}
	obj.Set("gdalMetadata", g.GDALMetadata)
	return obj, nil
}

// Pixels decodes IFD ifdIndex (0 when no index is given) and converts it to
// straight (non-premultiplied) RGBA8 through color.NRGBAModel:
//
//	{dtype: "rgba8", width, height, bytes: Uint8Array}
//
// Layouts that Raster.ToImage does not support (signed, floating-point or
// 32/64-bit integer samples, exotic photometrics) return an error; use
// Raster for those.
func Pixels(ifdIndex int) (js.Value, error) {
	ifd, err := ifdAt(ifdIndex)
	if err != nil {
		return js.Undefined(), err
	}
	r, err := ifd.Decode()
	if err != nil {
		return js.Undefined(), err
	}
	img, err := r.ToImage()
	if err != nil {
		return js.Undefined(), err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			o := (y*w + x) * 4
			pix[o], pix[o+1], pix[o+2], pix[o+3] = c.R, c.G, c.B, c.A
		}
	}
	obj := newObject()
	obj.Set("dtype", "rgba8")
	obj.Set("width", w)
	obj.Set("height", h)
	obj.Set("bytes", bytesToJS(pix))
	return obj, nil
}

// Raster decodes IFD ifdIndex (0 when no index is given) and returns the
// native decoded samples as a copy of Raster.Pix:
//
//	{dtype, width, height, samplesPerPixel, bitsPerSample, sampleFormat,
//	 photometric, stride, bytes: Uint8Array}
//
// Pix is row-major, chunky and little-endian with sub-byte depths packed MSB
// first, rows Stride bytes apart. dtype is "packed1/2/4" for sub-byte
// unsigned samples, "uint8/16/32/64", "int8/16/32/64" or "float32/float64".
func Raster(ifdIndex int) (js.Value, error) {
	ifd, err := ifdAt(ifdIndex)
	if err != nil {
		return js.Undefined(), err
	}
	r, err := ifd.Decode()
	if err != nil {
		return js.Undefined(), err
	}
	pix := r.Pix
	if n := r.Stride * r.Height; n >= 0 && len(pix) > n {
		pix = pix[:n]
	}
	obj := newObject()
	obj.Set("dtype", rasterDtype(r))
	obj.Set("width", r.Width)
	obj.Set("height", r.Height)
	obj.Set("samplesPerPixel", r.SamplesPerPixel)
	obj.Set("bitsPerSample", r.BitsPerSample)
	obj.Set("sampleFormat", r.SampleFormat.String())
	obj.Set("photometric", r.Photometric.String())
	obj.Set("stride", r.Stride)
	obj.Set("bytes", bytesToJS(pix))
	return obj, nil
}

// rasterDtype names the sample layout of r for JS.
func rasterDtype(r *tiff.Raster) string {
	b := r.BitsPerSample
	switch r.SampleFormat {
	case tiff.SampleUint:
		if b < 8 {
			return fmt.Sprintf("packed%d", b)
		}
		return fmt.Sprintf("uint%d", b)
	case tiff.SampleInt:
		return fmt.Sprintf("int%d", b)
	case tiff.SampleFloat:
		return fmt.Sprintf("float%d", b)
	}
	return fmt.Sprintf("%s%d", r.SampleFormat.String(), b)
}

// Encode builds a single-page classic little-endian TIFF from straight RGBA8
// pixels (len(rgba) must equal width*height*4) and returns the file bytes as
// an ArrayBuffer. The image is stored as 8-bit RGB with one unassociated
// alpha channel (ExtraSamples = [ExtraUnassociated]). compression may be a
// string ("none", "lzw", "deflate", "packbits") or a numeric TIFF code (1,
// 5, 8, 32773); missing or 0 selects Deflate.
func Encode(width, height int, rgba []byte, compression js.Value) (js.Value, error) {
	if width <= 0 || height <= 0 {
		return js.Undefined(), fmt.Errorf("invalid size %dx%d", width, height)
	}
	if width > math.MaxInt/4/height {
		return js.Undefined(), fmt.Errorf("size %dx%d overflows", width, height)
	}
	want := width * height * 4
	if len(rgba) != want {
		return js.Undefined(), fmt.Errorf("rgba length %d does not match %dx%dx4 = %d", len(rgba), width, height, want)
	}
	comp, err := parseCompression(compression)
	if err != nil {
		return js.Undefined(), err
	}
	r, err := tiff.NewRaster(width, height, 4, 8, tiff.SampleUint)
	if err != nil {
		return js.Undefined(), err
	}
	r.Photometric = tiff.PhotoRGB
	r.ExtraSamples = []uint16{tiff.ExtraUnassociated}
	copy(r.Pix, rgba)
	var buf bytes.Buffer
	if err := tiff.EncodeRaster(&buf, r, &tiff.EncodeOptions{Compression: comp}); err != nil {
		return js.Undefined(), err
	}
	return bufferToJS(buf.Bytes()), nil
}

// parseCompression maps the optional JS compression argument to a TIFF
// compression code. Missing, null, undefined, 0 and "deflate" mean Deflate.
func parseCompression(v js.Value) (tiff.Compression, error) {
	switch v.Type() {
	case js.TypeUndefined, js.TypeNull:
		return tiff.CompressionDeflate, nil
	case js.TypeString:
		switch strings.ToLower(strings.TrimSpace(v.String())) {
		case "", "deflate":
			return tiff.CompressionDeflate, nil
		case "none":
			return tiff.CompressionNone, nil
		case "lzw":
			return tiff.CompressionLZW, nil
		case "packbits":
			return tiff.CompressionPackBits, nil
		}
		return 0, fmt.Errorf("unknown compression %q (want none, lzw, deflate or packbits)", v.String())
	case js.TypeNumber:
		f := v.Float()
		if f == math.Trunc(f) {
			switch int(f) {
			case 0, 8:
				return tiff.CompressionDeflate, nil
			case 1:
				return tiff.CompressionNone, nil
			case 5:
				return tiff.CompressionLZW, nil
			case 32773:
				return tiff.CompressionPackBits, nil
			}
		}
		return 0, fmt.Errorf("unsupported compression %v (want 0, 1, 5, 8 or 32773)", f)
	}
	return 0, errors.New("compression must be a string or a number")
}

// ---- helpers ---------------------------------------------------------------

// ifdAt returns IFD index of the open file with bounds checking.
func ifdAt(index int) (*tiff.IFD, error) {
	if cur == nil {
		return nil, errNoFile
	}
	if index < 0 || index >= len(cur.IFDs) {
		return nil, fmt.Errorf("IFD index %d out of range (file has %d IFDs)", index, len(cur.IFDs))
	}
	ifd := cur.IFDs[index]
	if ifd == nil {
		return nil, fmt.Errorf("IFD %d is nil", index)
	}
	return ifd, nil
}

// tagUint returns the first value of an unsigned integer tag, 0 when the tag
// is absent or not an unsigned integer type.
func tagUint(ifd *tiff.IFD, tag uint16) uint64 {
	v, _ := ifd.Uint(tag)
	return v
}

// entryCount returns the number of values in an entry, 0 when the tag is
// absent.
func entryCount(ifd *tiff.IFD, tag uint16) int {
	e := ifd.Get(tag)
	if e == nil {
		return 0
	}
	return int(e.Count)
}

// ---- JS value helpers ------------------------------------------------------

func newObject() js.Value { return js.Global().Get("Object").New() }
func newArray() js.Value  { return js.Global().Get("Array").New() }

// floatsToJS builds a JS array of numbers; a nil slice becomes null.
func floatsToJS(vals []float64) js.Value {
	if vals == nil {
		return js.Null()
	}
	arr := newArray()
	for i, v := range vals {
		arr.SetIndex(i, v)
	}
	return arr
}

// bytesToJS copies b into a fresh Uint8Array and returns the view (Go 1.27
// CopyBytesToJS accepts only Uint8Array).
func bytesToJS(b []byte) js.Value {
	ua := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(ua, b)
	return ua
}

// bufferToJS copies b into a fresh Uint8Array and returns its ArrayBuffer.
func bufferToJS(b []byte) js.Value {
	return bytesToJS(b).Get("buffer")
}

// arg returns args[i], or undefined when the caller passed fewer arguments.
func arg(args []js.Value, i int) js.Value {
	if i < len(args) {
		return args[i]
	}
	return js.Undefined()
}

// bytesArg copies a JS TypedArray, DataView or ArrayBuffer argument into a
// new Go byte slice.
func bytesArg(v js.Value, name string) ([]byte, error) {
	if v.Type() != js.TypeObject || v.IsNull() {
		return nil, fmt.Errorf("%s must be a Uint8Array or ArrayBuffer", name)
	}
	return jsToBytes(v), nil
}

// jsToBytes copies bytes out of a JS ArrayBuffer or TypedArray. The copy is
// defensive: the Go side never borrows JS memory.
func jsToBytes(v js.Value) []byte {
	UA := js.Global().Get("Uint8Array")
	var src js.Value
	if buf := v.Get("buffer"); buf.Type() == js.TypeObject && !buf.IsNull() {
		// TypedArray/DataView: keep sub-view semantics via byteOffset/byteLength.
		src = UA.New(buf, v.Get("byteOffset").Int(), v.Get("byteLength").Int())
	} else {
		src = UA.New(v) // ArrayBuffer: the whole view
	}
	b := make([]byte, src.Get("length").Int())
	js.CopyBytesToGo(b, src)
	return b
}

// optionalIndex parses an optional IFD index argument: missing, undefined
// and null mean 0; anything else must be a non-negative integer.
func optionalIndex(v js.Value) (int, error) {
	switch v.Type() {
	case js.TypeUndefined, js.TypeNull:
		return 0, nil
	case js.TypeNumber:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || f < 0 || f >= 1<<31 {
			return 0, fmt.Errorf("ifd index %v is not a non-negative integer", f)
		}
		return int(f), nil
	}
	return 0, errors.New("ifd index must be a number")
}

// intArg parses an integer argument such as width or height.
func intArg(v js.Value, name string) (int, error) {
	if v.Type() != js.TypeNumber {
		return 0, fmt.Errorf("%s must be a number", name)
	}
	f := v.Float()
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || f < math.MinInt32 || f > math.MaxInt32 {
		return 0, fmt.Errorf("%s %v is not a 32-bit integer", name, f)
	}
	return int(f), nil
}
