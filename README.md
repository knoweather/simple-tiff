# simple-tiff

**English** | [简体中文](./README.zh-CN.md)

A pure Go **TIFF / BigTIFF / GeoTIFF** reader, writer and metadata editor —
`CGO_ENABLED=0`, no cgo, no libtiff/libgeotiff/libz; its only dependency
outside the standard library is the author's own pure-Go
[simple-proj](https://github.com/knoweather/simple-proj) (used by the
`reproject` subpackage). Includes a WebAssembly build for browsers and Node.js.

- **Classic TIFF (magic 42) and BigTIFF (magic 43)** in both byte orders
  (`II` and `MM`), multi-page IFD chains, **SubIFDs** (overviews/pyramids) and
  **Exif / GPS / Interoperability IFDs**.
- **Pixels**: strips and tiles, chunky or planar, 1/2/4/8/16/32/64-bit
  unsigned and signed integers, IEEE float32/float64; LZW, Deflate (zlib),
  PackBits and uncompressed; horizontal (2) and floating-point (3) predictors.
- **Decode two ways**: a uniform `*tiff.Raster` for scientific data (including
  float DEMs) and standard `image.Image` values registered with
  `image.RegisterFormat` (gray, palette, RGB/RGBA, CMYK, YCbCr 1×1).
- **GeoTIFF** (`geotiff/` subpackage): GeoKey directory, ModelPixelScale /
  ModelTiepoint / ModelTransformation, affine model ↔ raster transforms with
  inverse, `PixelIsArea` / `PixelIsPoint` semantics, GDAL `NODATA` /
  `GDAL_METADATA`, EPSG helpers.
- **CRS reprojection** (`reproject/` subpackage): bridges GeoTIFF metadata
  with [simple-proj](https://github.com/knoweather/simple-proj) to convert
  pixels ↔ CRS ↔ WGS 84 lon/lat, transform between CRSs and derive
  gdalwarp-style destination grids; see [reproject/README.md](./reproject/README.md).
- **Encode**: `Raster` or `image.Image` → single- or multi-page TIFF; classic
  or BigTIFF, either byte order, strips or tiles, chunky or planar, selectable
  compression/predictor, arbitrary extra tags (for injecting GeoTIFF keys).
- **Metadata editing without touching pixels**: parsed tag values and strip/tile
  payloads keep their exact bytes through a rewrite; only offsets (and pointer
  tags) are recomputed.
- **WebAssembly**: JS bindings in `wasm/` plus `cmd/tiffwasm` and a Node smoke
  test — inspect, decode (`rgba8` and raw typed rasters), read GeoTIFF info and
  encode RGBA8 images in the browser or Node with no cgo and no libtiff.

## Install

```
go get github.com/knoweather/simple-tiff
```

```go
import (
	"github.com/knoweather/simple-tiff"          // package tiff
	"github.com/knoweather/simple-tiff/geotiff"  // GeoTIFF metadata & transforms
)
```

## Decode

### To `image.Image`

```go
img, err := tiff.Decode(file) // io.Reader; also works through image.Decode

f, err := tiff.Parse(file) // io.ReaderAt: lazy, does not read pixels
if err != nil {
	return err
}
img, err = f.Decode() // first IFD
cfg, err := tiff.DecodeConfig(file) // dimensions + color model only

// Every page / overview is an IFD:
for i, ifd := range f.IFDs {
	img, err := ifd.Decode() // *image.Gray, *image.NRGBA64, *image.CMYK, ...
	_ = img
	_ = i
}
```

`Decode` returns, by photometric interpretation and sample layout:
`*image.Gray` / `*image.Gray16` (gray), `*image.RGBA64` (palette),
`*image.RGBA` / `*image.RGBA64` (RGB, premultiplied alpha),
`*image.NRGBA` / `*image.NRGBA64` (RGB with unassociated alpha, gray+alpha),
`*image.CMYK`, and `*image.RGBA` for 1×1-subsampled 8-bit YCbCr.

### To `*tiff.Raster` (any sample type, including float DEMs)

```go
f, err := tiff.Parse(file)
if err != nil {
	return err
}
r, err := f.DecodeRaster() // or tiff.DecodeRaster(reader)
if err != nil {
	return err
}

// Raster is row-major, chunky, little-endian; sub-byte samples are packed
// MSB-first. At/Set use the sample format, Raw/SetRaw the raw bit pattern.
elev := r.At(x, y, 0) // float64 value, e.g. float32 DEM elevation
r.Set(x, y, 0, elev)
```

`Raster` fields: `Width`, `Height`, `SamplesPerPixel`, `BitsPerSample`,
`SampleFormat`, `Photometric`, `ExtraSamples`, `ColorMap`, `Stride`, `Pix`.
`(*Raster).ToImage()` converts unsigned 1–16-bit rasters to `image.Image`;
signed/float/32/64-bit rasters return an error wrapping `tiff.ErrUnsupported`
(use the `Raster` directly).

## Inspect & edit metadata

```go
f, err := tiff.Parse(file)
if err != nil {
	return err
}
ifd := f.IFDs[0]

w, _ := ifd.Uint(tiff.TagImageWidth)
desc, _ := ifd.String(tiff.TagImageDescription)
for _, e := range ifd.Entries {
	log.Printf("%d %-24s %-8s x%d", e.Tag, tiff.TagName(e.Tag), e.Type, e.Count)
}

ifd.SetString(tiff.TagImageDescription, "edited with simple-tiff")
ifd.Delete(tiff.TagArtist)
ifd.SetUint(tiff.TagOrientation, uint64(tiff.OrientationTopLeft))

// Rewrite: untouched tag value bytes and compressed strip/tile payloads are
// copied byte-for-byte; offsets and pointer tags are regenerated.
out, err := f.Bytes() // or f.WriteTo(w)
```

Entry helpers (`NewUintEntry`, `NewIntEntry`, `NewFloatEntry`,
`NewRationalEntry`, `NewStringEntry`, `NewBytesEntry`, `NewUndefinedEntry`)
build typed values; `Entry.Value` is always stored little-endian internally
and converted to the file's byte order on write.

Replace pixel data without decoding it with `ifd.SetStrips(blocks)` /
`ifd.SetTiles(blocks)`; original payloads are read lazily through
`ifd.StripData()` / `ifd.TileData()`.

## Encode

```go
// Any standard-library image as a single-page TIFF:
err := tiff.Encode(w, img, &tiff.EncodeOptions{
	Compression:  tiff.CompressionDeflate,
	Predictor:    tiff.PredictorHorizontal,
	Order:        tiff.LittleEndian,
	RowsPerStrip: 64,
})

// A Raster with any supported sample type as a tiled BigTIFF:
err = tiff.EncodeRaster(w, r, &tiff.EncodeOptions{
	Compression: tiff.CompressionLZW,
	Predictor:   tiff.PredictorFloat, // float32/float64 samples only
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

`EncodeOptions` zero value means Deflate, no predictor, classic TIFF,
little-endian, chunky, one strip. Supported encoders: uncompressed, LZW,
Deflate, PackBits; predictors 2 (integer 8/16/32/64-bit) and 3 (float 32/64);
strips or tiles (tile sizes must be multiples of 16); chunky or planar; classic
or BigTIFF; either byte order. `Encode(img, …)` accepts `*image.Gray`,
`*image.Gray16`, `*image.NRGBA`, `*image.NRGBA64`, `*image.RGBA`,
`*image.RGBA64`, `*image.Paletted`, `*image.CMYK`, and falls back to 8-bit
NRGBA for other image types. `ExtraTags` injects arbitrary entries (e.g.
GeoTIFF keys) into every written IFD.

## GeoTIFF

```go
g, err := geotiff.FromFile(f) // or geotiff.Parse(ifd) for any page/overview
if err != nil {
	return err
}
t, err := g.Transform() // raster (I,J) -> model (X,Y), PixelIsArea/Point agnostic
if err != nil {
	return err
}

mx, my := t.Model(i, j) // any continuous raster coordinate
bi, bj, ok := t.Raster(mx, my) // inverse; ok == false for a singular matrix

// Pixel index helpers honor the RasterType key:
ci, cj := g.PixelCenter(col, row) // +0.5 for PixelIsArea, +0.0 for PixelIsPoint
mx, my = t.Model(ci, cj)
mx, my, err = g.ModelAtPixel(col, row) // Transform applied to PixelCenter in one call

epsg, ok := g.EPSGCode()
nodata, hasNodata := g.NodataValue()
```

`Transform` uses `ModelTransformation` (tag 34264) when present, otherwise
`ModelPixelScale` (33550) plus the first `ModelTiepoint` (33922); it reports
`geotiff.ErrNoTransform` when neither is complete, and `Affine.Invert` reports
`geotiff.ErrSingular` for a degenerate matrix. GeoKeys are exposed via
`g.Keys`, `g.Key(id)`, `g.Short/Float/Text(id)`; `g.PixelIsPoint()` and
`g.PixelIsArea()` report raster type; `g.CRSDescription()` names common EPSG
codes. This package maps coordinates in the model's own CRS — for transforms
between CRSs use the `reproject` subpackage below.

### CRS reprojection (`reproject` subpackage)

`reproject` (`github.com/knoweather/simple-tiff/reproject`) is part of this
module; the `tiff`, `geotiff` and `wasm` packages import only the standard
library, while `reproject` additionally imports the author's own pure-Go
[simple-proj](https://github.com/knoweather/simple-proj) v0.3.0 for projection
math and adds the GeoTIFF glue: resolve the CRS from GeoKeys or an explicit
PROJ/WKT definition, map corner-anchored pixel coordinates to CRS and WGS 84
coordinates, transform to any other CRS, and derive gdalwarp-style destination
grids. simple-proj has no EPSG database, so automatic resolution covers only
**EPSG:4326, 4269, 3857, 900913 and WGS 84 UTM 32601–32660 / 32701–32760**;
other codes return `reproject.ErrUnsupportedCRS` until you pass an explicit
definition via `CRSFromDefinition`. Pixel resampling is left to a warper such
as `simple-sat/warp`.

```go
import "github.com/knoweather/simple-tiff/reproject"

ref, err := reproject.New(g, nil)          // nil: resolve CRS from GeoKeys
lon, lat, err := ref.PixelToLonLat(3.5, 5.5) // centre of pixel (3,5)
u, v, err := ref.LonLatToPixel(lon, lat)

toMerc, err := ref.ToEPSG(3857)
mx, my, err := toMerc.Forward(3.5, 5.5)
u, v, err = toMerc.Inverse(mx, my)

// Non-shortcut CRS: explicit PROJ string or WKT.
crs, err := reproject.CRSFromDefinition("+proj=utm +zone=50 +ellps=WGS84 +units=m")
ref, err = reproject.New(g, crs)

dst, err := ref.SuggestedGrid(32, 32, crs) // destination grid for a 32x32 image
```

See [reproject/README.md](./reproject/README.md) for coordinate conventions,
scope and limitations.

To write GeoTIFF tags with the encoder:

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

## Supported

| Area | Supported |
| --- | --- |
| Container | classic TIFF (42), BigTIFF (43), `II`/`MM`, multi-page IFD chains, SubIFDs, Exif/GPS/Interop IFD pointers |
| Layout | strips, tiles, chunky, planar separate |
| Compression (decode) | none (1), LZW (5), Deflate (8), old Deflate (32946), PackBits (32773) |
| Compression (encode) | none, LZW, Deflate, PackBits |
| Predictors | horizontal differencing (2) for 8/16/32/64-bit samples; floating point (3) for float32/float64 |
| Sample types | uint/int 1/2/4/8/16/32/64-bit (packed 1/2/4-bit unsigned); IEEE float32/float64 |
| Photometric | MinIsWhite, MinIsBlack, Palette, Mask, RGB, CMYK (Separated), YCbCr (1×1, 8-bit) |
| FillOrder | MSB-first (1); LSB-first (2) via bit reversal on decode |
| `ToImage` | unsigned 1/2/4/8/16-bit: gray, gray+alpha, palette, RGB(A), CMYK, YCbCr 1×1 |
| GeoTIFF | GeoKey directory, double/ascii params, PixelScale, Tiepoint, Transformation, GDAL NODATA / metadata |
| CRS reprojection (`reproject` subpackage) | pixel ↔ CRS ↔ WGS 84 via simple-proj; EPSG shortcuts 4326, 4269, 3857, 900913, UTM 32601–32660 / 32701–32760; explicit PROJ/WKT for others; suggested destination grids |
| Build targets | `CGO_ENABLED=0`, linux/windows/macos, `GOOS=js GOARCH=wasm` |

### Not supported (returns `ErrUnsupported`)

- CCITT Group 3/4 and 1D fax compressions, JPEG / old-JPEG, JPEG 2000, ZSTD,
  LZMA, WebP, LERC and other codecs outside the table above; old-style LZW.
- Subsampled YCbCr (any `YCbCrSubSampling` other than 1×1).
- 24-bit packed samples, 16-bit half floats, complex (SampleFormat 5/6).
- Re-encoding or editing of unknown offset-bearing private tags; Exif MakerNote
  payloads are preserved as opaque bytes but not relocated.
- Reprojection between coordinate reference systems in `tiff` or `geotiff`
  (the `reproject` subpackage covers it through simple-proj for the CRSs
  above); arbitrary EPSG codes without an explicit definition, datum grid
  shifts (NTv2/HARN), and pixel resampling in `reproject`.

## WebAssembly

The bindings live in `wasm/` (package `wasm`, build tag `js && wasm`) with the
entry point `cmd/tiffwasm`. Once loaded, these functions are registered on
`globalThis` (fallible calls return an `"error: ..."` string instead of
throwing): `tiffOpen(bytes)`, `tiffClose()`, `tiffSummary()`, `tiffGeo(ifd?)`,
`tiffPixels(ifd?)`, `tiffRaster(ifd?)` and `tiffEncode(width, height, rgba,
compression?)`. See [wasm/README.md](./wasm/README.md) for the full field
reference and browser/Node examples.

```sh
GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
node wasm/smoke/smoke.mjs
```

## Testing

```sh
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
```

Test fixtures are real TIFF files generated by independent implementations
(tifffile, imagecodecs, Pillow) and compared sample-for-sample against
reference raw dumps; encoder output is round-tripped through the decoder and
validated with tifffile/Pillow. The fixture generators live next to the data
(`testdata/*/gen*.py`) and are not needed to run the tests.

## License

MIT — see [LICENSE](./LICENSE).
