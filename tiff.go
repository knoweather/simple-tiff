// Package tiff is a pure-Go TIFF reader and writer covering classic TIFF
// (magic 42) and BigTIFF (magic 43) in either byte order.
//
// # Layers
//
//   - File / IFD: a lossless metadata model. Parse reads the IFD chain and
//     attaches SubIFDs, Exif, GPS and Interop IFDs; every tag keeps its raw
//     value bytes, so editing one tag leaves all others byte-for-byte intact.
//     Strip and tile payloads are read lazily from the source ReaderAt.
//   - Raster: decoded samples in a uniform memory layout (row-major, chunky,
//     little-endian, sub-byte bits packed MSB first) for any bit depth and
//     numeric sample format, including float32/float64 DEMs.
//   - image.Image: Decode returns standard library images for 1/2/4/8/16-bit
//     integer data (gray, palette, RGB, RGBA, CMYK, YCbCr).
//   - Encode / Encoder: writes Raster (or image.Image) back to TIFF, classic
//     or BigTIFF, stripped or tiled, with LZW, Deflate, PackBits or no
//     compression and optional horizontal / floating-point predictors.
//   - geotiff (subpackage): GeoTIFF keys, pixel scale, tiepoints, affine
//     transformation and coordinate conversions.
//   - reproject (subpackage): CRS reprojection on top of the author's
//     simple-proj library.
//   - wasm (subpackage): browser and Node.js bindings via GOOS=js GOARCH=wasm.
//
// The package and its geotiff and wasm subpackages import only the Go
// standard library; reproject additionally imports simple-proj. Everything
// builds with CGO_ENABLED=0 and compiles for js/wasm unchanged.
package tiff

import "errors"

// Sentinel errors; returned errors wrap one of these, test with errors.Is.
var (
	// ErrNotTIFF reports a missing or invalid TIFF header or magic number.
	ErrNotTIFF = errors.New("tiff: not a TIFF file")
	// ErrCorrupt reports malformed or truncated data in a parsed file.
	ErrCorrupt = errors.New("tiff: corrupt data")
	// ErrUnsupported reports a valid TIFF feature this package does not handle.
	ErrUnsupported = errors.New("tiff: unsupported feature")
	// ErrInvalidEntry reports a caller-built Entry that violates its own type or count.
	ErrInvalidEntry = errors.New("tiff: invalid entry")
	// ErrTooLarge reports size overflow or a classic TIFF exceeding 4 GiB.
	ErrTooLarge = errors.New("tiff: too large")
)

// TIFF field types (the second word of an IFD entry).
const (
	TypeByte      Type = 1
	TypeASCII     Type = 2
	TypeShort     Type = 3
	TypeLong      Type = 4
	TypeRational  Type = 5
	TypeSByte     Type = 6
	TypeUndefined Type = 7
	TypeSShort    Type = 8
	TypeSLong     Type = 9
	TypeSRational Type = 10
	TypeFloat     Type = 11
	TypeDouble    Type = 12
	TypeIFD       Type = 13
	TypeLong8     Type = 16
	TypeSLong8    Type = 17
	TypeIFD8      Type = 18
)

// Compression is the value of tag Compression (259).
type Compression uint16

// Compression schemes.
const (
	CompressionNone       Compression = 1
	CompressionCCITT1D    Compression = 2
	CompressionCCITTG3    Compression = 3
	CompressionCCITTG4    Compression = 4
	CompressionLZW        Compression = 5
	CompressionOldJPEG    Compression = 6
	CompressionJPEG       Compression = 7
	CompressionDeflate    Compression = 8
	CompressionOldDeflate Compression = 32946 // same zlib stream as Deflate
	CompressionPackBits   Compression = 32773
)

// Photometric is the value of tag PhotometricInterpretation (262).
type Photometric uint16

// Photometric interpretations.
const (
	PhotoMinIsWhite Photometric = 0
	PhotoMinIsBlack Photometric = 1
	PhotoRGB        Photometric = 2
	PhotoPalette    Photometric = 3
	PhotoMask       Photometric = 4
	PhotoCMYK       Photometric = 5 // Separated
	PhotoYCbCr      Photometric = 6
	PhotoCIELab     Photometric = 8
	PhotoICCLab     Photometric = 9
	PhotoITULab     Photometric = 10
)

// PlanarConfig is the value of tag PlanarConfiguration (284).
type PlanarConfig uint16

// Planar configurations.
const (
	PlanarChunky   PlanarConfig = 1
	PlanarSeparate PlanarConfig = 2
)

// Predictor is the value of tag Predictor (317).
type Predictor uint16

// Predictor schemes.
const (
	PredictorNone       Predictor = 1
	PredictorHorizontal Predictor = 2
	PredictorFloat      Predictor = 3
)

// Fill order values of tag FillOrder (266).
const (
	FillOrderMSBFirst uint16 = 1
	FillOrderLSBFirst uint16 = 2
)

// ExtraSamples alpha values (tag 338).
const (
	ExtraUnspecified  uint16 = 0
	ExtraAssociated   uint16 = 1
	ExtraUnassociated uint16 = 2
)

// ResolutionUnit values (tag 296).
const (
	ResolutionNone       uint16 = 1
	ResolutionInch       uint16 = 2
	ResolutionCentimeter uint16 = 3
)

// Orientation values (tag 274).
const (
	OrientationTopLeft     uint16 = 1
	OrientationTopRight    uint16 = 2
	OrientationBottomRight uint16 = 3
	OrientationBottomLeft  uint16 = 4
	OrientationLeftTop     uint16 = 5
	OrientationRightTop    uint16 = 6
	OrientationRightBottom uint16 = 7
	OrientationLeftBottom  uint16 = 8
)
