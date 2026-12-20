# simple-tiff WebAssembly bindings

`GOOS=js GOARCH=wasm` bindings for simple-tiff: parse classic TIFF and BigTIFF
files, read their tags, decode pixels into RGBA8 or native samples, read
GeoTIFF metadata (GeoKeys, pixel scale / tiepoints / transformation, affine
transform, EPSG code, GDAL nodata) and encode new TIFF files from raw RGBA
bytes — all from JavaScript, with a single `.wasm` file.

The build is pure Go standard library: no cgo, no libjpeg / libtiff /
libgeotiff / zlib. The entire API lives in `wasm/wasm.go`; the entry command
is `cmd/tiffwasm`.

## Build

```sh
GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
```

The matching loader script ships with the toolchain: `$(go env GOROOT)/lib/wasm/wasm_exec.js`
(older Go releases: `$(go env GOROOT)/misc/wasm/wasm_exec.js`). The binary is
self-contained; serve `tiff.wasm` with `Content-Type: application/wasm` (or
read it from disk in Node).

## Loading in Node.js

```js
import fs from "node:fs";
import vm from "node:vm";
import { execFileSync } from "node:child_process";
import { TextEncoder, TextDecoder } from "node:util";

// Globals wasm_exec.js expects (Node 18+ has them; the assignments are harmless).
globalThis.TextEncoder = TextEncoder;
globalThis.TextDecoder = TextDecoder;
globalThis.performance ??= performance;
globalThis.crypto ??= crypto;

// wasm_exec.js is a classic script that defines the global `Go`.
const goroot = execFileSync("go", ["env", "GOROOT"]).toString().trim();
const wasmExec = `${goroot}/lib/wasm/wasm_exec.js`;
vm.runInThisContext(fs.readFileSync(wasmExec, "utf8"), { filename: wasmExec });

const go = new Go();
const { instance } = await WebAssembly.instantiate(fs.readFileSync("tiff.wasm"), go.importObject);
go.run(instance); // do NOT await: it settles only when the Go program exits
while (typeof globalThis.tiffOpen !== "function") {
	await new Promise((r) => setTimeout(r, 10)); // wait for Go-side registration
}

// Open a GeoTIFF, read its metadata and pixels, then close it.
const err = globalThis.tiffOpen(new Uint8Array(fs.readFileSync("geotiff/testdata/wgs84_area.tif")));
if (err !== "") throw new Error(err); // "" on success, "error: ..." on failure

const geo = globalThis.tiffGeo(0);
console.log(geo.epsg, geo.crs, geo.affine); // 4326 'EPSG:4326 WGS 84' {a: 0.01, ...}
const px = globalThis.tiffPixels(); // {dtype: "rgba8", width: 8, height: 8, bytes: Uint8Array(256)}
console.log(px.width, px.height, px.bytes.length);
globalThis.tiffClose();

// Encode a new 4x3 RGBA image as a Deflate-compressed TIFF.
const rgba = new Uint8Array(4 * 3 * 4).fill(255);
const tiffBytes = globalThis.tiffEncode(4, 3, rgba, "deflate"); // ArrayBuffer
if (tiffBytes instanceof ArrayBuffer) fs.writeFileSync("out.tif", new Uint8Array(tiffBytes));
```

Keep `globalThis.fs` untouched on Node: `wasm_exec.js` installs its own
browser-like synchronous `fs` shim when none is present.

## Loading in the browser

```html
<script src="wasm_exec.js"></script>
<script type="module">
	const go = new Go();
	const bytes = await (await fetch("tiff.wasm")).arrayBuffer();
	const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
	go.run(instance); // run once; the returned promise never settles in practice
	while (typeof globalThis.tiffOpen !== "function") {
		await new Promise((r) => setTimeout(r, 10));
	}
	const r = globalThis.tiffOpen(new Uint8Array(await (await fetch("scene.tif")).arrayBuffer()));
	if (r !== "") throw new Error(r);
	const geo = globalThis.tiffGeo(0);
	const px = globalThis.tiffPixels(0);
	// px.bytes is a Uint8Array; draw it to a canvas or transfer px.bytes.buffer to a worker.
</script>
```

- `wasm_exec.js` must be loaded as a classic script before the module that calls
  `new Go()`; it defines the global `Go` constructor.
- Every call is synchronous. For large rasters, boot the wasm inside a Web
  Worker (`importScripts("wasm_exec.js")`) so the page stays responsive; the
  returned `Uint8Array`/`ArrayBuffer` values can be transferred to other threads.
- Input bytes are copied into wasm linear memory on every call, and the open
  file keeps its own copy until it is replaced or closed — avoid keeping
  several large files open, and call `tiffClose()` when done.
- Serve `.wasm` as `application/wasm` so `WebAssembly.instantiate` can stream.

## JS API

All functions are synchronous and registered on `globalThis` when the module
boots. One parsed file is held at a time: `tiffOpen` replaces it and
`tiffClose` discards it. Arguments named `ifdIndex?` are optional: omitted,
`undefined` and `null` mean `0`; any other value must be a non-negative
integer indexing the **top-level** IFD chain (SubIFDs, Exif, GPS and Interop
IFDs are reachable only as summary counts).

| Function | Returns |
| --- | --- |
| `tiffOpen(bytes)` | `""` on success, `"error: ..."` on failure. `bytes` is a `Uint8Array` (any TypedArray/DataView is honoured through its `byteOffset`/`byteLength`, so sub-views and Node `Buffer`s work) or an `ArrayBuffer`. A failed open leaves the previously open file untouched. |
| `tiffClose()` | `undefined`. Discards the current file. |
| `tiffSummary()` | summary object (below), or `"error: ..."` when no file is open. |
| `tiffGeo(ifdIndex?)` | geo object (below), or `"error: ..."`. |
| `tiffPixels(ifdIndex?)` | `{dtype: "rgba8", width, height, bytes: Uint8Array}`, or `"error: ..."`. |
| `tiffRaster(ifdIndex?)` | raster object (below), or `"error: ..."`. |
| `tiffEncode(width, height, rgba, compression?)` | `ArrayBuffer` holding TIFF file bytes, or `"error: ..."`. |

### `tiffSummary()`

```js
{
  byteOrder: "II" | "MM",   // file byte order
  bigTIFF: false,           // true for BigTIFF (magic 43)
  ifdCount: 1,              // number of top-level IFDs
  ifds: [{
    index: 0,               // position in the top-level chain
    width: 32,              // ImageWidth (256), first value; 0 when absent
    height: 32,             // ImageLength (257); 0 when absent
    samplesPerPixel: 1,     // tag 277; 0 when absent
    bitsPerSample: 8,       // first value of tag 258; 0 when absent
    sampleFormat: "uint",   // "uint" | "int" | "float" | "undefined" (tag 339, default "uint")
    compression: "deflate", // "none" | "lzw" | "deflate" | "packbits" | "jpeg" | ... (tag 259, default "none")
    compressionCode: 8,     // raw tag 259 value
    photometric: "rgb",     // "min-is-black" | "rgb" | "palette" | ... (tag 262)
    photometricCode: 2,     // raw tag 262 value
    planar: "chunky",       // "chunky" | "planar" (tag 284, default "chunky")
    planarCode: 1,          // 1 or 2
    predictor: "none",      // "none" | "horizontal" | "float" (tag 317, default "none")
    tiled: false,           // true when the IFD stores tiles (TileOffsets/TileByteCounts present)
    tileWidth: 0,           // TileWidth (322) when tiled, else 0
    tileHeight: 0,          // TileLength (323) when tiled, else 0
    rowsPerStrip: 32,       // tag 278; 0 when absent (always 0 for tiled IFDs)
    stripCount: 1,          // length of the StripOffsets (273) array; 0 when absent
    tileCount: 0,           // length of the TileOffsets (324) array; 0 when absent
    subIFDCount: 0,         // number of attached SubIFDs
    tags: [{ tag: 256, name: "ImageWidth", type: "LONG", count: 1, value: 32 }],
  }],
}
```

`tags` lists every entry of the IFD in file order:

| Field | Type | Meaning |
| --- | --- | --- |
| `tag` | number | tag number |
| `name` | string | conventional name from `tiff.TagName`, e.g. `"ImageWidth"`, `"GeoKeyDirectory"`; `"UnknownTag"` if unknown |
| `type` | string | TIFF field type name: `BYTE`, `ASCII`, `SHORT`, `LONG`, `RATIONAL`, `SBYTE`, `UNDEFINED`, `SSHORT`, `SLONG`, `SRATIONAL`, `FLOAT`, `DOUBLE`, `IFD`, `LONG8`, `SLONG8`, `IFD8` |
| `count` | number | number of values |
| `value` | varies | `ASCII` → string up to the first NUL; numeric (`BYTE`/`SHORT`/`LONG`/`LONG8`/`IFD`/`IFD8`/`SBYTE`/`SSHORT`/`SLONG`/`SLONG8`/`RATIONAL`/`SRATIONAL`/`FLOAT`/`DOUBLE`) with count 1 → a number; numeric with count > 1 → an array of numbers holding **at most the first 16** values; non-numeric (`UNDEFINED`) or empty → `null` |

### `tiffGeo(ifdIndex?)`

Parses the GeoTIFF tags of one IFD (`geotiff.Parse`); no pixels are decoded.

```js
{
  ifdIndex: 0,
  hasGeo: true,             // len(keys) > 0 || pixelScale || tiepoints || transformation
  pixelScale: [0.01, 0.01, 0],                 // ModelPixelScale (33550) or null
  tiepoints: [0, 0, 0, 116, 40, 0],            // ModelTiepoint (33922), 6 per tiepoint, or null
  transformation: null,                        // ModelTransformation (34264), 16 values, or null
  keys: [{
    id: 1024,                                  // GeoKey ID
    name: "GTModelTypeGeoKey",                 // registry name, "Key<id>" if unknown
    location: 0,                               // 0 inline SHORT, 34736 GeoDoubleParams, 34737 GeoAsciiParams
    count: 1,                                  // value count as stored
    value: 2,                                  // raw 4th word: inline SHORT when location is 0, else the offset
    doubles: null,                             // number[] when location is 34736, else null
    text: null,                                // string when location is 34737, else null
  }],
  affine: { a: 0.01, b: 0, c: 116, d: 0, e: -0.01, f: 40 }, // raster→model transform, or null
  pixelIsPoint: false,      // GTRasterTypeGeoKey == PixelIsPoint (2)
  epsg: 4326,               // EPSG code from ProjectedCSType/GeographicType keys, or null
  crs: "EPSG:4326 WGS 84",  // human-readable CRS description, "" when no EPSG code
  nodata: "-9999",          // GDAL_NODATA (42113) text, "" when absent
  nodataValue: -9999,       // GDAL_NODATA parsed as a number, or null (absent, non-numeric or NaN)
  gdalMetadata: "<GDALMetadata>...", // GDAL_METADATA (42112) text, "" when absent
}
```

- `affine` maps raster coordinates `(i, j)` to model coordinates:
  `X = a*i + b*j + c`, `Y = d*i + e*j + f`. It is `null` when the IFD has
  neither a ModelTransformation nor both a ModelPixelScale and a ModelTiepoint.
  `pixelIsPoint` only affects the raster-space convention of pixel centers
  (`(col, row)` vs `(col + 0.5, row + 0.5)`); `affine` is the raw transform.
- `keys`, `pixelScale`, `tiepoints` and `transformation` are always present;
  arrays are `null` when the corresponding tag is absent, and `keys` is `[]` for
  an IFD with no GeoKeyDirectory.
- A malformed GeoKeyDirectory or non-numeric georeferencing tag returns
  `"error: ..."`.

### `tiffPixels(ifdIndex?)`

Decodes the IFD (`IFD.Decode`) and converts it through Go's `image.Image` and
`color.NRGBAModel` to **straight (non-premultiplied) RGBA8**:

```js
{
  dtype: "rgba8",       // always
  width: 8,
  height: 8,
  bytes: Uint8Array,    // width * height * 4 bytes: R, G, B, A per pixel, row-major
}
```

- `bytes` is a fresh `Uint8Array` of `width * height * 4` bytes.
- Supported layouts are those of `Raster.ToImage`: unsigned 1/2/4/8/16-bit
  gray, gray+alpha, palette, RGB, RGBA, CMYK and 8-bit YCbCr. 1/2/4/16-bit
  values are scaled to 8 bits; associated alpha is un-premultiplied.
- Signed, floating-point and 32/64-bit integer samples, or photometric
  interpretations outside that list, return `"error: tiff: unsupported
  feature: ..."` — use `tiffRaster` for those.

### `tiffRaster(ifdIndex?)`

Decodes the IFD (`IFD.Decode`) and returns the **native samples** without any
colour conversion — the lossless path for DEMs, masks, signed and float data:

```js
{
  dtype: "float32",
  width: 32,
  height: 32,
  samplesPerPixel: 1,
  bitsPerSample: 32,          // 1, 2, 4, 8, 16, 32 or 64
  sampleFormat: "float",      // "uint" | "int" | "float"
  photometric: "min-is-black", // recorded from the file, never applied
  stride: 128,                // bytes per row
  bytes: Uint8Array,          // copy of Raster.Pix; stride * height bytes
}
```

`bytes` layout (a copy of `Raster.Pix`):

- row-major and chunky — all samples of a pixel are adjacent, rows are
  `stride` bytes apart and the last row may have no padding beyond `stride`;
- 8/16/32/64-bit samples are **little-endian** regardless of the file's byte
  order — read them with `DataView#getFloat32(off, true)`,
  `getUint16(off, true)`, `getUint32(off, true)`, `getBigUint64(off, true)`, etc.;
- 1/2/4-bit unsigned samples are packed MSB-first within each byte, trailing
  bits of the last byte of a row are zero;
- separate (planar) source files are decoded to this chunky layout;
- `photometric` is informational: palette indices stay indices, YCbCr stays
  YCbCr, MinIsWhite is not inverted.

| `dtype` | `bitsPerSample` | `sampleFormat` |
| --- | --- | --- |
| `packed1`, `packed2`, `packed4` | 1, 2, 4 | `uint` |
| `uint8`, `uint16`, `uint32`, `uint64` | 8, 16, 32, 64 | `uint` |
| `int8`, `int16`, `int32`, `int64` | 8, 16, 32, 64 | `int` |
| `float32`, `float64` | 32, 64 | `float` |

### `tiffEncode(width, height, rgba, compression?)`

Encodes raw pixels into a new single-page TIFF and returns the file bytes as an
`ArrayBuffer` (wrap it with `new Uint8Array(buf)` to read or write it).

| Argument | Type | Meaning |
| --- | --- | --- |
| `width`, `height` | number | positive integers |
| `rgba` | Uint8Array / ArrayBuffer | straight RGBA8 pixels; the length must equal `width * height * 4` **exactly** |
| `compression` | string or number, optional | `"none"`, `"lzw"`, `"deflate"`, `"packbits"` or the TIFF code `1`, `5`, `8`, `32773`; omitted, `null`, `undefined`, `0` or `"deflate"` → Deflate (zlib, default level). Any other value is an error. |

What gets written (via `tiff.EncodeRaster`):

- classic TIFF, little-endian (`II`, magic 42), one IFD, one strip
  (`RowsPerStrip = height`), chunky, no predictor;
- 8-bit unsigned RGB with a single unassociated alpha channel
  (`SamplesPerPixel = 4`, `Photometric = RGB`, `ExtraSamples = [2]`), so the
  alpha bytes round-trip unchanged through `tiffPixels`;
- no georeferencing or other metadata — use the Go `EncodeOptions.ExtraTags`
  API if you need tags.

`tiffEncode` never modifies the file opened with `tiffOpen`.

## Error convention

Every fallible function returns the string `"error: ..."` on failure instead
of throwing: bad arguments, invalid or truncated files, unsupported
compression/feature combinations, no open file, out-of-range `ifdIndex`. A Go
panic inside a callback is recovered and reported as `"error: panic: ..."`,
so a malformed file can never crash the wasm instance.

```js
const r = globalThis.tiffOpen(bytes);
if (r !== "") console.error(r); // e.g. "error: tiff: not a TIFF file: byte-order marker ..."
```

Typical messages: `"error: no file open"`, `"error: IFD index 1 out of range
(file has 1 IFDs)"`, `"error: rgba length 10 does not match 4x3x4 = 48"`,
`"error: tiff: unsupported feature: ToImage supports unsigned 1..16-bit
samples; use Raster for float 32-bit"`.

## Smoke test

```sh
node wasm/smoke/smoke.mjs
```

`wasm/smoke/smoke.mjs` is a self-contained Node script (no npm packages). It
locates the Go toolchain (`GO_BIN_DIR` if set, else `%TEMP%\opencode\gotool\go\bin`
on Windows or `/usr/local/go/bin`, falling back to `go` on `PATH`), builds
`./cmd/tiffwasm` with `GOOS=js GOARCH=wasm` into a temporary directory, loads
`wasm_exec.js` found through `go env GOROOT`, boots the binary, and asserts:

1. error conventions — no file open, non-TIFF/empty input, bad arguments, bad
   `ifdIndex`;
2. `tiffEncode(4, 3, rgba, "deflate")` → `tiffOpen` → `tiffSummary` fields →
   `tiffPixels` / `tiffRaster` byte-exact round trip → `tiffClose`, plus every
   compression variant (`deflate`, `lzw`, `none`, `packbits`, by name and by
   numeric code), `ArrayBuffer`/offset sub-view inputs and Node `Buffer`;
3. `geotiff/testdata/wgs84_area.tif` — summary, `tiffGeo(0)` (keys, affine,
   EPSG 4326, PixelIsArea, nodata, GDAL metadata) and uint16 pixels/raster;
4. `geotiff/testdata/dem_tiled_float32.tif` — tiled Deflate summary, float32
   raster with nodata samples, and `tiffPixels(0)` returning `"error: ..."`;
5. `plain.tif`, `overview_subifd.tif` and `two_pages.tif` — null geo fields,
   SubIFD counting and multi-IFD indexing.

It prints `[smoke] all asserts passed OK` and exits 0 on success, and exits
non-zero with the failing assertion otherwise.

## Scope and limitations

- **Read + decode + encode-from-RGBA only.** The bindings expose no tag
  editing, metadata write-back or re-serialization API: `tiffSummary` and
  `tiffGeo` are read-only views. For lossless editing use the Go `tiff.File`
  API (`SetEntry`, `SetString`, `SetStrips`, `WriteTo`, ...).
- **One file at a time.** `tiffOpen` replaces the open file; the parsed model
  keeps the input bytes in Go memory until it is replaced or `tiffClose()` is
  called. Opening a different file while holding large pixel buffers from the
  previous one peaks memory.
- **No JPEG or CCITT decompression.** Like the root package, the wasm build
  decodes none, LZW, Deflate (zlib, plain or old code 32946) and PackBits
  only; CCITT and JPEG-compressed TIFFs parse (tags are summarised) but
  `tiffPixels`/`tiffRaster` return `"error: ..."`. LZW and Deflate decoding
  are implemented in pure Go — there is no libjpeg, libtiff, libz or
  libgeotiff anywhere in the binary.
- **`tiffPixels` is limited by `ToImage`**: unsigned 1/2/4/8/16-bit samples in
  gray, gray+alpha, palette, RGB, RGBA, CMYK and 8-bit YCbCr. Signed,
  floating-point and 32/64-bit samples, or other photometrics, must go through
  `tiffRaster` and be interpreted by the caller.
- **`tiffRaster` returns raw samples**, not colours: apply the colour map,
  YCbCr conversion, MinIsWhite inversion or your own scaling in JS. Values
  are always little-endian in `bytes`.
- **`tiffEncode` is deliberately small**: 8-bit straight RGBA → classic
  little-endian stripped TIFF with four compression choices. No BigTIFF,
  tiling, planar layout, predictor, 16-bit/float/palette output or extra tags;
  use `tiff.EncodeOptions` in Go for those.
- **Synchronous execution.** Every call blocks the JS thread while Go decodes
  or encodes; for interactive use with large images boot the instance in a Web
  Worker. The wasm module is a single file of a few megabytes (it compresses
  well with gzip/brotli; serve it as `application/wasm`).
- **Memory.** Buffers are copied across the JS/Go boundary on every call, and
  all Go allocations live inside wasm linear memory (32-bit address space).
  Very large rasters may exhaust it; there is no streaming or partial decoding
  API on the JS side.
