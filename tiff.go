// Package tiff 提供纯 Go 的 TIFF 读写能力，支持经典 TIFF（魔数 42）与
// BigTIFF（魔数 43），两种字节序都覆盖。
//
// # 分层
//
//   - File / IFD：无损的元数据模型。Parse 读取 IFD 链并挂上 SubIFD、Exif、
//     GPS 与 Interop IFD；每个标签保留原始值字节，改一个标签不影响其它标签的
//     字节。条带与瓦片载荷通过来源 ReaderAt 惰性读取。
//   - Raster：解码后的样本统一按行主序、chunky、小端存放，子字节位 MSB-first
//     打包，覆盖任意位深与数值类型（含 float32/float64 DEM）。
//   - image.Image：Decode 把 1/2/4/8/16 位整数数据解成标准库图像（灰度、
//     调色板、RGB、RGBA、CMYK、YCbCr）。
//   - Encode / Encoder：把 Raster（或 image.Image）写回 TIFF，支持经典
//     TIFF / BigTIFF、条带 / 瓦片、不压缩 / LZW / Deflate / PackBits 以及
//     水平 / 浮点预测器。
//   - geotiff（子包）：GeoTIFF 键、PixelScale、Tiepoint、仿射变换与坐标换算。
//   - reproject（子包）：基于作者自己的 simple-proj 做 CRS 重投影。
//   - wasm（子包）：GOOS=js GOARCH=wasm 下的浏览器与 Node.js 绑定。
//
// 本包与 geotiff、wasm 只依赖 Go 标准库；reproject 额外引用 simple-proj。
// 全部代码都能在 CGO_ENABLED=0 下构建，并可编译到 js/wasm。
//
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

// 哨兵错误；返回的错误会包装其中之一，用 errors.Is 判断。
//
// Sentinel errors; returned errors wrap one of these, test with errors.Is.
var (
	// ErrNotTIFF 表示缺少 TIFF 头或魔数不对。
	//
	// ErrNotTIFF reports a missing or invalid TIFF header or magic number.
	ErrNotTIFF = errors.New("tiff: not a TIFF file")
	// ErrCorrupt 表示文件数据畸形或被截断。
	//
	// ErrCorrupt reports malformed or truncated data in a parsed file.
	ErrCorrupt = errors.New("tiff: corrupt data")
	// ErrUnsupported 表示遇到了本库不支持的合法 TIFF 特性。
	//
	// ErrUnsupported reports a valid TIFF feature this package does not handle.
	ErrUnsupported = errors.New("tiff: unsupported feature")
	// ErrInvalidEntry 表示调用方构造的 Entry 与自身的类型或 count 不符。
	//
	// ErrInvalidEntry reports a caller-built Entry that violates its own type or count.
	ErrInvalidEntry = errors.New("tiff: invalid entry")
	// ErrTooLarge 表示尺寸溢出，或经典 TIFF 超过 4 GiB。
	//
	// ErrTooLarge reports size overflow or a classic TIFF exceeding 4 GiB.
	ErrTooLarge = errors.New("tiff: too large")
)

// TIFF 字段类型（IFD 项里的第二个 16 位字）。
//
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

// Compression 对应标签 Compression（259）的取值。
//
// Compression is the value of tag Compression (259).
type Compression uint16

// 压缩方式。
//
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

// Photometric 对应标签 PhotometricInterpretation（262）的取值。
//
// Photometric is the value of tag PhotometricInterpretation (262).
type Photometric uint16

// 光度解释。
//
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

// PlanarConfig 对应标签 PlanarConfiguration（284）的取值。
//
// PlanarConfig is the value of tag PlanarConfiguration (284).
type PlanarConfig uint16

// 分平面方式。
//
// Planar configurations.
const (
	PlanarChunky   PlanarConfig = 1
	PlanarSeparate PlanarConfig = 2
)

// Predictor 对应标签 Predictor（317）的取值。
//
// Predictor is the value of tag Predictor (317).
type Predictor uint16

// 预测器类型。
//
// Predictor schemes.
const (
	PredictorNone       Predictor = 1
	PredictorHorizontal Predictor = 2
	PredictorFloat      Predictor = 3
)

// 标签 FillOrder（266）的取值。
//
// Fill order values of tag FillOrder (266).
const (
	FillOrderMSBFirst uint16 = 1
	FillOrderLSBFirst uint16 = 2
)

// ExtraSamples（标签 338）的 alpha 含义。
//
// ExtraSamples alpha values (tag 338).
const (
	ExtraUnspecified  uint16 = 0
	ExtraAssociated   uint16 = 1
	ExtraUnassociated uint16 = 2
)

// 标签 ResolutionUnit（296）的取值。
//
// ResolutionUnit values (tag 296).
const (
	ResolutionNone       uint16 = 1
	ResolutionInch       uint16 = 2
	ResolutionCentimeter uint16 = 3
)

// 标签 Orientation（274）的取值。
//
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
