<p align="center">
  <img src="docs/logo.svg" width="180" alt="The Go gopher in an orange ranger hat holding a map with a location pin">
</p>

<p align="center">
  <a href="https://github.com/knoweather/simple-tiff/actions/workflows/ci.yml"><img src="https://github.com/knoweather/simple-tiff/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://pkg.go.dev/github.com/knoweather/simple-tiff"><img src="https://pkg.go.dev/badge/github.com/knoweather/simple-tiff.svg" alt="Go Reference"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/knoweather/simple-tiff" alt="Go version"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/knoweather/simple-tiff" alt="License"></a>
  <a href="https://github.com/knoweather/simple-tiff/tags"><img src="https://img.shields.io/github/v/tag/knoweather/simple-tiff?sort=semver" alt="Latest tag"></a>
  <img src="https://img.shields.io/badge/CGO-disabled-success" alt="CGO disabled">
  <img src="https://img.shields.io/badge/WASM-browser%20%26%20node-blueviolet" alt="WASM">
</p>

# simple-tiff

**English** | [简体中文](./README.zh-CN.md)

Pure-Go **TIFF / BigTIFF / GeoTIFF** reader, writer and metadata editor.
`CGO_ENABLED=0`; no libtiff, libgeotiff or libz. `tiff`, `geotiff` and `wasm` use
only the standard library, and `reproject` adds the author's own pure-Go
[simple-proj](https://github.com/knoweather/simple-proj). Ships with a
WebAssembly build for browsers and Node.js.

```go
img, err := tiff.Decode(r)              // ordinary images: a standard image.Image
if err != nil {
    return err
}

var out bytes.Buffer
if err := tiff.Encode(&out, img, &tiff.EncodeOptions{}); err != nil { // Deflate by default
    return err
}

f, err := tiff.Parse(file)              // reads the IFD chain only, no pixels
ifd := f.IFDs[0]
ifd.SetString(tiff.TagImageDescription, "edited with simple-tiff")
data, err := f.Bytes()                  // untouched tags and pixel payloads stay byte-identical
_ = data
```

- **Byte-exact rewrite**: `Parse` → edit tags / delete tags / `SetStrips` / `SetTiles` →
  `Bytes` / `WriteTo`. Tag value bytes and strip or tile payloads you never touch
  are copied verbatim; only offsets and pointer tags are recomputed.
- **Two decode targets**: a uniform `*tiff.Raster` for scientific data (1/2/4/8/16/32/64-bit
  uint/int/float, including float32/float64 DEMs) and standard `image.Image` values
  registered with `image.RegisterFormat`.
- **Decode and encode**: classic TIFF and BigTIFF, `II`/`MM`, strips and tiles, chunky
  and planar; decoding covers none, LZW, Deflate, old Deflate and PackBits, encoding
  covers none, LZW, Deflate and PackBits; predictors 2 (integer 8/16/32/64-bit) and 3
  (float32/float64); single- and multi-page output.
- **GeoTIFF**: GeoKey directory, ModelPixelScale / ModelTiepoint / ModelTransformation,
  forward and inverse affine transforms, PixelIsArea / PixelIsPoint, GDAL_NODATA and
  GDAL_METADATA, EPSG names.
- **CRS reprojection**: `reproject/` connects GeoTIFF metadata to simple-proj for
  pixel ↔ CRS ↔ WGS 84 lon/lat, transforms between CRSs and gdalwarp-style destination
  grids. No pixel resampling.
- **WebAssembly**: `wasm/` exposes JS bindings to read metadata, decode `rgba8` or raw
  samples (including float DEMs), read GeoTIFF info and encode straight RGBA8 to TIFF.

## Supported

| Capability | Status | Notes |
|---|---|---|
| Classic TIFF / BigTIFF | ✅ | magic 42 / 43, `II` and `MM`, 64-bit offsets |
| IFD graph | ✅ | multi-page IFD chain, SubIFDs (overviews/pyramids), Exif / GPS / Interop IFDs |
| Pixel layout | ✅ | strips, tiles, chunky, planar separate |
| Decode compression | ✅ | none (1), LZW (5), Deflate (8), old Deflate (32946), PackBits (32773) |
| Encode compression | ✅ | none, LZW, Deflate, PackBits; zlib level 1–9 for Deflate |
| Predictors | ✅ | horizontal differencing (2) for 8/16/32/64-bit samples; floating point (3) for float32/float64 |
| Sample types | ✅ | uint 1/2/4/8/16/32/64-bit (1/2/4 packed), int 8/16/32/64-bit, IEEE float32/float64 |
| Photometric | ✅ | MinIsWhite, MinIsBlack, Palette, Mask, RGB, CMYK (Separated), YCbCr (1×1, 8-bit) |
| FillOrder | ✅ | MSB-first (1); LSB-first (2) reverses the bits of raw block bytes before decompression, as libtiff does |
| `ToImage` | ✅ | unsigned 1/2/4/8/16-bit: gray, gray+alpha, palette, RGB(A), CMYK, YCbCr 1×1 |
| Metadata editing | ✅ | add, replace or delete any tag; untouched data stays byte-identical; IFD pointers and block offsets are regenerated |
| GeoTIFF | ✅ | GeoKey directory, double/ascii params, PixelScale, Tiepoint, Transformation, EPSG, NODATA |
| CRS reprojection | ✅ | `reproject/` converts pixel ↔ CRS ↔ WGS 84 via simple-proj; EPSG shortcuts 4326, 4269, 3857, 900913, UTM 32601–32660 / 32701–32760 |
| Build targets | ✅ | `CGO_ENABLED=0`, linux / windows / macos, `GOOS=js GOARCH=wasm` |

### Not supported

These return `ErrUnsupported` (or `ErrTooLarge` / `ErrCorrupt`):

- CCITT 1D / G3 / G4, JPEG / old JPEG, JPEG 2000, ZSTD, LZMA, WebP, LERC and other
  codecs outside the table; old-style LZW.
- Subsampled YCbCr (`YCbCrSubSampling` other than 1×1) and non-default `YCbCrCoefficients`.
- 24-bit packed samples, 16-bit half floats, complex samples (SampleFormat 5/6).
- Unknown private tags whose value is an offset are not relocated on rewrite; Exif
  MakerNote bytes are kept verbatim.
- `tiff` and `geotiff` do not reproject between CRSs. `reproject` has no EPSG database
  and only resolves the built-in shortcut codes; other CRSs need an explicit PROJ string
  or WKT. No NTv2/HARN datum grids and no pixel resampling.

## Install

```bash
go get github.com/knoweather/simple-tiff
```

```go
import (
	"github.com/knoweather/simple-tiff"          // package tiff
	"github.com/knoweather/simple-tiff/geotiff"  // GeoTIFF metadata and transforms
)
```

## Usage

### Decode to `image.Image`

```go
img, err := tiff.Decode(file)                // io.Reader; image.Decode works too
cfg, err := tiff.DecodeConfig(file)          // dimensions and colour model only

f, err := tiff.Parse(file)                   // io.ReaderAt; lazy, pixels are not read
if err != nil {
	return err
}
img, err = f.Decode()                       // first IFD
for _, ifd := range f.IFDs {                 // each page / overview is an IFD
	img, err := ifd.Decode()                 // *image.Gray, *image.NRGBA64, *image.CMYK, ...
	_ = img
	_ = err
}
```

`Decode` picks the output type from the photometric interpretation and sample layout:
`*image.Gray` / `*image.Gray16` (gray), `*image.RGBA64` (palette), `*image.RGBA` /
`*image.RGBA64` (RGB, premultiplied alpha), `*image.NRGBA` / `*image.NRGBA64` (RGB
with unassociated alpha, gray+alpha), `*image.CMYK`, and `*image.RGBA` for 1×1-subsampled
8-bit YCbCr.

### Decode to `*tiff.Raster`

Use this path for any bit depth or sample type, including float DEMs and signed
32/64-bit data:

```go
r, err := f.DecodeRaster()                   // or tiff.DecodeRaster(reader)
if err != nil {
	return err
}
elev := r.At(x, y, 0)                        // converted to float64 per sample format
r.Set(x, y, 0, elev)                         // rounds and clamps to the sample range
raw := r.Raw(x, y, 0)                        // raw bit pattern
r.SetRaw(x, y, 0, raw)
```

`Raster` is row-major, chunky and little-endian; sub-byte samples are packed MSB-first
with every row byte-aligned. Fields: `Width`, `Height`, `SamplesPerPixel`, `BitsPerSample`,
`SampleFormat`, `Photometric`, `ExtraSamples`, `ColorMap`, `Stride`, `Pix`.
`(*Raster).ToImage()` accepts unsigned 1–16-bit samples only; signed, floating-point and
32/64-bit samples return an error wrapping `tiff.ErrUnsupported`.

### Inspect and edit metadata

```go
f, err := tiff.Parse(file)
if err != nil {
	return err
}
ifd := f.IFDs[0]

width, _ := ifd.Uint(tiff.TagImageWidth)
desc, _ := ifd.String(tiff.TagImageDescription)
for _, e := range ifd.Entries {
	log.Printf("%d %-24s %-8s x%d", e.Tag, tiff.TagName(e.Tag), e.Type, e.Count)
}

ifd.SetString(tiff.TagImageDescription, "edited with simple-tiff")
ifd.Delete(tiff.TagArtist)
ifd.SetUint(tiff.TagOrientation, uint64(tiff.OrientationTopLeft))

out, err := f.Bytes()                        // or f.WriteTo(w)
```

Entry constructors: `NewUintEntry`, `NewIntEntry`, `NewFloatEntry`, `NewRationalEntry`,
`NewStringEntry`, `NewBytesEntry`, `NewUndefinedEntry`. `Entry.Value` is always stored
little-endian in memory and swapped to the file's byte order on read and write. The
pointer tags `SubIFDs`, `ExifIFD`, `GPSIFD` and `InteropIFD` belong to the struct fields
of the same names: `WriteTo` emits them, and `SetEntry` refuses them.

Replace pixel payloads without decoding them with `ifd.SetStrips(blocks)` /
`ifd.SetTiles(blocks)`; original payloads are read lazily through `ifd.StripData()` /
`ifd.TileData()`.

### Encode

```go
// Any standard-library image as a single-page TIFF:
err := tiff.Encode(w, img, &tiff.EncodeOptions{
	Compression:  tiff.CompressionDeflate,
	Predictor:    tiff.PredictorHorizontal,
	Order:        tiff.LittleEndian,
	RowsPerStrip: 64,
})

// A Raster as a tiled BigTIFF:
err = tiff.EncodeRaster(w, r, &tiff.EncodeOptions{
	Compression: tiff.CompressionLZW,
	Predictor:   tiff.PredictorFloat,         // float32/float64 only
	BigTIFF:     true,
	TileWidth:   256,
	TileHeight:  256,
})

// Multi-page:
enc := tiff.NewEncoder(w, &tiff.EncodeOptions{Planar: tiff.PlanarSeparate})
if err := enc.EncodeRaster(page1); err != nil { return err }
if err := enc.EncodeRaster(page2); err != nil { return err }
if err := enc.Encode(img); err != nil { return err }
if err := enc.Close(); err != nil { return err }
```

The zero `EncodeOptions` means Deflate, no predictor, classic TIFF, little-endian, chunky,
one strip. Tile sides must be multiples of 16; predictors require compression, and the
floating-point predictor needs float32/float64 samples. `Encode(img, …)` accepts
`*image.Gray`, `*image.Gray16`, `*image.NRGBA`, `*image.NRGBA64`, `*image.RGBA`,
`*image.RGBA64`, `*image.Paletted` and `*image.CMYK` (sub-images with non-zero
`Bounds().Min` work), and converts other image types to 8-bit NRGBA. `ExtraTags` appends
arbitrary entries (such as GeoTIFF keys) to every IFD; structural tags that describe the
pixel layout are reserved and cannot be overridden.

### GeoTIFF

```go
g, err := geotiff.FromFile(f)                // or geotiff.Parse(ifd) for any page/overview
if err != nil {
	return err
}
t, err := g.Transform()                      // raster (I,J) -> model (X,Y), no PixelIsArea shift
if err != nil {
	return err
}

mx, my := t.Model(i, j)                      // any continuous raster coordinate
bi, bj, ok := t.Raster(mx, my)               // inverse; ok == false for a singular matrix

ci, cj := g.PixelCenter(col, row)            // +0.5 for PixelIsArea, +0.0 for PixelIsPoint
mx, my = t.Model(ci, cj)
mx, my, err = g.ModelAtPixel(col, row)      // Transform applied to PixelCenter

epsg, ok := g.EPSGCode()                     // only keys of the model CRS type are considered
nodata, hasNodata := g.NodataValue()
```

`Transform` uses `ModelTransformation` (34264) when present, otherwise `ModelPixelScale`
(33550) plus the first `ModelTiepoint` (33922); missing pieces return
`geotiff.ErrNoTransform`, and `Affine.Invert` returns `geotiff.ErrSingular` for a singular
matrix. `EPSGCode` follows `GTModelTypeGeoKey`: projected models read only
`ProjectedCSTypeGeoKey`, geographic and geocentric models read only
`GeographicTypeGeoKey`; a user-defined projected CRS never falls back to the base
geographic code. GeoKeys are exposed via `g.Keys`, `g.Key(id)` and `g.Short/Float/Text(id)`;
`g.PixelIsPoint()` / `g.PixelIsArea()` report the raster type; `g.CRSDescription()` names
common EPSG codes.

### CRS reprojection (`reproject` subpackage)

`reproject` depends on the author's pure-Go
[simple-proj](https://github.com/knoweather/simple-proj) v0.3.0 and resolves the CRS from
GeoKeys or an explicit PROJ/WKT definition, converts corner-anchored pixel coordinates
↔ CRS ↔ WGS 84 lon/lat, transforms to another CRS and derives gdalwarp-style destination
grids:

```go
import "github.com/knoweather/simple-tiff/reproject"

ref, err := reproject.New(g, nil)            // nil: resolve the CRS from GeoKeys
lon, lat, err := ref.PixelToLonLat(3.5, 5.5) // centre of pixel (3,5)
u, v, err := ref.LonLatToPixel(lon, lat)

toMerc, err := ref.ToEPSG(3857)
mx, my, err := toMerc.Forward(3.5, 5.5)
u, v, err = toMerc.Inverse(mx, my)

// Non-shortcut EPSG: pass an explicit PROJ string or WKT.
crs, err := reproject.CRSFromDefinition("+proj=utm +zone=50 +ellps=WGS84 +units=m")
ref, err = reproject.New(g, crs)

dst, err := ref.SuggestedGrid(32, 32, crs)  // destination grid for a 32x32 source image
```

simple-proj has no EPSG database, so automatic resolution covers only **EPSG:4326, 4269,
3857, 900913 and WGS 84 UTM 32601–32660 / 32701–32760**; other codes return
`reproject.ErrUnsupportedCRS`. Pixel resampling is out of scope (left to `simple-sat/warp`
and similar). See [reproject/README.md](./reproject/README.md) for coordinate conventions
and details.

### Write GeoTIFF tags with the encoder

```go
scale, _ := tiff.NewFloatEntry(tiff.TagModelPixelScale, tiff.TypeDouble, 30, 30, 0)
tie, _ := tiff.NewFloatEntry(tiff.TagModelTiepoint, tiff.TypeDouble, 0, 0, 0, 500000, 4500000, 0)
keys, _ := tiff.NewUintEntry(tiff.TagGeoKeyDirectory, tiff.TypeShort,
	1, 1, 0, 3, // version 1.1, 3 keys
	1024, 0, 1, 1, // ModelType = Projected
	1025, 0, 1, 1, // RasterType = PixelIsArea
	3072, 0, 1, 32650) // ProjectedCSType = EPSG:32650
err := tiff.EncodeRaster(w, r, &tiff.EncodeOptions{ExtraTags: []tiff.Entry{scale, tie, keys}})
```

## WebAssembly (WASM)

`wasm/` is package `wasm` (build tag `js && wasm`) with the entry point in `cmd/tiffwasm`.
After loading, these functions exist on `globalThis`; fallible calls return an
`"error: ..."` string instead of throwing:

`tiffOpen(bytes)`, `tiffClose()`, `tiffSummary()`, `tiffGeo(ifd?)`, `tiffPixels(ifd?)`,
`tiffRaster(ifd?)`, `tiffEncode(width, height, rgba, compression?)`.

```sh
GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
node wasm/test/run.mjs          # end-to-end Node check of the JS API
```

Field reference, browser/Node loading examples and return values are in
[wasm/README.md](./wasm/README.md).

## Layout

```
tiff.go       package docs, sentinel errors, enum constants
tags.go       tag numbers, TagName, String methods
entry.go      Entry type, constructors and accessors
file.go       File / IFD model, Parse, WriteTo (offset layout, value preservation)
raster.go     Raster memory layout, At/Set/Raw/SetRaw, NewRaster
decode.go     IFD.Decode: strip/tile plan, decompression, predictors, unpacking
toimage.go    Raster.ToImage: gray, palette, RGB(A), CMYK, YCbCr conversion
encode.go     EncodeOptions, Encode / EncodeRaster / Encoder
compress.go   LZW, Deflate and PackBits block codecs
predict.go    predictors 2 (horizontal) and 3 (floating-point byte planes)
geotiff/      GeoKey parsing, affine transforms, EPSG names
reproject/    pixel/CRS/lon-lat conversion on simple-proj
wasm/         JS bindings (wasm.go), docs and the Node test (test/run.mjs)
cmd/tiffwasm/ wasm entry command
testdata/     codec and decode test files plus generator scripts
docs/         logo.svg and its exported PNG / WebP / favicon files
```

## Correctness and testing

```sh
CGO_ENABLED=0 go test ./...      # root, geotiff and reproject tests
CGO_ENABLED=0 go vet ./...
gofmt -l .
node wasm/test/run.mjs           # needs Go and Node
```

- TIFF files in `testdata/decode/` are produced by tifffile for mainstream layouts, plus
  a built-in Python writer for layouts tifffile cannot emit (FillOrder 2, 1/2/4-bit
  palettes, malformed files). The expected `Raster.Pix` and `ToImage` pixels are computed
  independently by the generator script; the Go tests compare them byte for byte.
- `testdata/codec/` holds reference vectors for LZW, PackBits, zlib and predictors 2/3:
  blocks encoded by imagecodecs, libtiff and tifffile for this library to decode, and
  blocks encoded here that those tools decoded and verified.
- Expected coordinates in `geotiff/testdata/` and `reproject` come from the generator
  scripts' formulas (reproject also checks against pyproj 3.8.0), never from this library
  or simple-proj.
- Test files and generators are committed; running `go test` needs no Python. Only
  regenerating them needs `tifffile`, `imagecodecs`, `numpy` and `Pillow`, and recomputing
  the reproject expectations needs `pyproj`.

## Acknowledgements

The Go gopher was designed by [Renee French](https://reneefrench.blogspot.com/) and is
licensed under [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). The logo in
[`docs/logo.svg`](docs/logo.svg) is an original illustration in that style: a gopher in
an orange ranger hat holding a map with a location pin, with a dashed tile grid and pin
marking the TIFF tiling and GeoTIFF georeferencing theme.

## License

MIT, see [LICENSE](./LICENSE).
