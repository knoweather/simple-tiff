// Package geotiff 读取一个图像文件目录里的 GeoTIFF 元数据：GeoKey 目录、
// 地理参考标签（ModelPixelScale、ModelTiepoint、ModelTransformation）、由此
// 得到的栅格到模型仿射变换、GDAL_NODATA，以及常见 CRS 代码的可读名称。
//
// 它工作在父包的无损 IFD 模型上，从不解码像素。本包只用 Go 标准库，遵循
// GeoTIFF 1.1（OGC 19-008r4）以及它沿用下来的 1.0 名称和习惯；真实文件偏离
// 标准字面时，按 libgeotiff 的宽松做法处理，具体写在各个函数注释里。
//
// Package geotiff reads the GeoTIFF metadata of an image file directory:
// GeoKey directories, georeferencing tags (ModelPixelScale, ModelTiepoint,
// ModelTransformation), the resulting raster-to-model affine transform,
// GDAL_NODATA and human-readable descriptions of common CRS codes.
//
// It works on the parent package's lossless IFD model and never decodes
// pixels. The package uses only the Go standard library and follows the
// GeoTIFF 1.1 standard (OGC 19-008r4) as well as the GeoTIFF 1.0 names and
// conventions it carries forward; where real files deviate from the letter
// of the standard, the tolerant behaviour of libgeotiff is used instead, as
// noted on the individual functions.
package geotiff

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	tiff "github.com/knoweather/simple-tiff"
)

// 哨兵错误；返回的错误会包装其中之一，用 errors.Is 判断。
//
// Sentinel errors; returned errors wrap one of these, test with errors.Is.
var (
	// ErrNoTransform 表示 IFD 既没有 ModelTransformation，也没有同时具备 ModelPixelScale 和 ModelTiepoint。
	//
	// ErrNoTransform reports that an IFD has neither a ModelTransformation
	// nor both a ModelPixelScale and a ModelTiepoint.
	ErrNoTransform = errors.New("geotiff: no georeferencing transform")
	// ErrSingular 表示仿射变换的行列式为 0 或太小，无法可靠求逆。
	//
	// ErrSingular reports an affine transform whose determinant is zero or
	// too small to invert reliably.
	ErrSingular = errors.New("geotiff: singular affine transform")
	// ErrNoIFD 表示 Parse 或 FromFile 没有拿到可读的 IFD。
	//
	// ErrNoIFD reports that Parse or FromFile was given no IFD to read.
	ErrNoIFD = errors.New("geotiff: no IFD")
)

// GeoKey 是 GeoKeyDirectory 里的一项，值已解析出来。
//
// GeoKey is one entry of a GeoKeyDirectory with its value resolved.
type GeoKey struct {
	ID       KeyID
	Name     string    // Registry name such as "GTModelTypeGeoKey"; "Key<id>" if unknown.
	Location uint16    // 0 for an inline SHORT, 34736 for GeoDoubleParams, 34737 for GeoAsciiParams; other values are reserved and kept verbatim.
	Count    uint16    // Number of values, as stored in the directory.
	Value    uint16    // Inline value when Location is 0; otherwise the raw value/offset field.
	Doubles  []float64 // Values when Location is 34736 (GeoDoubleParams); aliases GeoInfo.DoubleParams.
	Text     string    // Value when Location is 34737 (GeoAsciiParams), without the trailing '|' and NUL.
}

// Short 返回内联 SHORT 值；Location 不是 0 时 ok 为 false。
//
// Short returns the inline SHORT value; ok is false unless Location is 0.
func (k GeoKey) Short() (uint16, bool) {
	if k.Location != 0 {
		return 0, false
	}
	return k.Value, true
}

// Float 返回第一个数值（float64）：Location 为 0 时是内联 SHORT，Location 为 34736 且至少有一个 double 时是第一个 double。
//
// Float returns the first numeric value as a float64: the inline SHORT when
// Location is 0, or the first double when Location is 34736 and the key has
// at least one value.
func (k GeoKey) Float() (float64, bool) {
	if k.Location == 0 {
		return float64(k.Value), true
	}
	if k.Location == tiff.TagGeoDoubleParams && len(k.Doubles) > 0 {
		return k.Doubles[0], true
	}
	return 0, false
}

// String 返回 ASCII 文本；Location 不是 34737 时 ok 为 false。
//
// String returns the ASCII value; ok is false unless Location is 34737.
func (k GeoKey) String() (string, bool) {
	if k.Location != tiff.TagGeoAsciiParams {
		return "", false
	}
	return k.Text, true
}

// GeoInfo 是单个 IFD 的 GeoTIFF 元数据。
//
// GeoInfo is the GeoTIFF metadata of one IFD.
type GeoInfo struct {
	Version        uint16 // GeoKeyDirectory header: KeyDirectoryVersion (1).
	KeyRevision    uint16 // GeoKeyDirectory header: KeyRevision (1 for revisions 1.0 and 1.1).
	MinorRevision  uint16 // GeoKeyDirectory header: MinorRevision (0 for 1.0, 1 for 1.1).
	Keys           []GeoKey
	PixelScale     []float64 // ModelPixelScaleTag (33550), nil when absent.
	Tiepoints      []float64 // ModelTiepointTag (33922), 6 values per tiepoint, nil when absent.
	Transformation []float64 // ModelTransformationTag (34264), 16 row-major values, nil when absent.
	DoubleParams   []float64 // GeoDoubleParamsTag (34736), nil when absent.
	AsciiParams    string    // GeoAsciiParamsTag (34737), up to the first NUL.
	Nodata         string    // GDAL_NODATA (42113) text; may be empty.
	GDALMetadata   string    // GDAL_METADATA (42112) text; may be empty.
}

// Parse 读取单个 IFD 的 GeoTIFF 标签。没有 GeoTIFF 标签的 IFD 返回非 nil 的
// 空 GeoInfo 和 nil 错误；只带 ModelPixelScale、ModelTiepoint 或
// ModelTransformation 的旧式 IFD 返回空 Keys。
//
// GeoKeyDirectory 畸形时返回包装 tiff.ErrCorrupt 的错误：不足 4 个字
// （缺头部）、不足 4+4*NumberOfKeys 个字、键引用的 GeoDoubleParams 或
// GeoAsciiParams 区间超出对应标签、ModelPixelScale/ModelTiepoint/
// ModelTransformation/GeoDoubleParams 不是数值类型、GeoAsciiParams 不是 ASCII，
// 或目录/参数标签的字段类型不对。按规范，Location 34736 与 34737 始终指向
// 标签 34736 与 34737。
//
// Parse reads the GeoTIFF tags of one IFD. An IFD without GeoTIFF tags
// yields a non-nil, empty GeoInfo and a nil error; a legacy IFD that carries
// only ModelPixelScale, ModelTiepoint or ModelTransformation is returned
// with an empty Keys slice.
//
// A malformed GeoKeyDirectory reports tiff.ErrCorrupt: fewer than 4 words
// (missing header), fewer than 4+4*NumberOfKeys words, a key whose
// GeoDoubleParams or GeoAsciiParams slice lies outside the referenced tag,
// a non-numeric ModelPixelScale/ModelTiepoint/ModelTransformation/
// GeoDoubleParams, a non-ASCII GeoAsciiParams, or a directory or parameters
// tag of the wrong field type. GeoKey locations 34736 and 34737 always refer
// to tags 34736 and 34737, as the standard requires.
func Parse(ifd *tiff.IFD) (*GeoInfo, error) {
	if ifd == nil {
		return nil, ErrNoIFD
	}
	g := &GeoInfo{}
	var err error

	if g.DoubleParams, err = readFloats(ifd, tiff.TagGeoDoubleParams); err != nil {
		return nil, err
	}
	if e := ifd.Get(tiff.TagGeoAsciiParams); e != nil && e.Count > 0 {
		if e.Type != tiff.TypeASCII {
			return nil, fmt.Errorf("%w: tag %d: field type %v, want ASCII", tiff.ErrCorrupt, tiff.TagGeoAsciiParams, e.Type)
		}
		g.AsciiParams = e.String()
	}
	if g.PixelScale, err = readFloats(ifd, tiff.TagModelPixelScale); err != nil {
		return nil, err
	}
	if g.Tiepoints, err = readFloats(ifd, tiff.TagModelTiepoint); err != nil {
		return nil, err
	}
	if g.Transformation, err = readFloats(ifd, tiff.TagModelTransformation); err != nil {
		return nil, err
	}
	g.Nodata, _ = ifd.String(tiff.TagGDALNoData)
	g.GDALMetadata, _ = ifd.String(tiff.TagGDALMetadata)

	e := ifd.Get(tiff.TagGeoKeyDirectory)
	if e == nil {
		return g, nil
	}
	vals, ok := ifd.Uints(tiff.TagGeoKeyDirectory)
	if !ok {
		return nil, fmt.Errorf("%w: tag %d: field type %v is not an unsigned integer type", tiff.ErrCorrupt, tiff.TagGeoKeyDirectory, e.Type)
	}
	for i, v := range vals {
		if v > math.MaxUint16 {
			return nil, fmt.Errorf("%w: GeoKeyDirectory value %d at index %d does not fit in 16 bits", tiff.ErrCorrupt, v, i)
		}
	}
	if len(vals) < 4 {
		return nil, fmt.Errorf("%w: GeoKeyDirectory has %d values, want at least the 4-value header", tiff.ErrCorrupt, len(vals))
	}
	// Header: KeyDirectoryVersion, KeyRevision, MinorRevision, NumberOfKeys.
	g.Version, g.KeyRevision, g.MinorRevision = uint16(vals[0]), uint16(vals[1]), uint16(vals[2])
	n := int(vals[3])
	// NumberOfKeys is authoritative. Surplus trailing words are ignored
	// (libgeotiff does the same) instead of being rejected.
	if len(vals) < 4+4*n {
		return nil, fmt.Errorf("%w: GeoKeyDirectory has %d values, want %d for %d keys", tiff.ErrCorrupt, len(vals), 4+4*n, n)
	}
	g.Keys = make([]GeoKey, 0, n)
	for i := 0; i < n; i++ {
		f := vals[4+4*i : 4+4*i+4]
		k := GeoKey{
			ID:       KeyID(f[0]),
			Name:     KeyName(KeyID(f[0])),
			Location: uint16(f[1]),
			Count:    uint16(f[2]),
			Value:    uint16(f[3]),
		}
		switch k.Location {
		case tiff.TagGeoDoubleParams:
			if k.Count > 0 {
				off, end := int(k.Value), int(k.Value)+int(k.Count)
				if end > len(g.DoubleParams) {
					return nil, fmt.Errorf("%w: GeoKey %d reads doubles [%d:%d] but GeoDoubleParams has %d values", tiff.ErrCorrupt, k.ID, off, end, len(g.DoubleParams))
				}
				k.Doubles = g.DoubleParams[off:end:end]
			}
		case tiff.TagGeoAsciiParams:
			if k.Count > 0 {
				off, end := int(k.Value), int(k.Value)+int(k.Count)
				if end > len(g.AsciiParams) {
					return nil, fmt.Errorf("%w: GeoKey %d reads ASCII [%d:%d] but GeoAsciiParams has %d bytes", tiff.ErrCorrupt, k.ID, off, end, len(g.AsciiParams))
				}
				k.Text = strings.TrimRight(g.AsciiParams[off:end], "|\x00")
			}
		}
		// Location 0 is inline: Value holds the value itself. Any other
		// location is reserved; its raw fields stay in Location/Count/Value.
		g.Keys = append(g.Keys, k)
	}
	return g, nil
}

// readFloats 把数值标签的值读成 float64。标签缺失或 count 为 0 视为不存在
// （nil, nil）；字段类型不是数值则视为损坏。
//
// readFloats returns the values of a numeric tag as float64. A missing or
// zero-count tag is reported as absent (nil, nil); a non-numeric field type
// is corrupt.
func readFloats(ifd *tiff.IFD, tag uint16) ([]float64, error) {
	e := ifd.Get(tag)
	if e == nil || e.Count == 0 {
		return nil, nil
	}
	v, ok := ifd.Floats(tag)
	if !ok {
		return nil, fmt.Errorf("%w: tag %d: field type %v is not numeric", tiff.ErrCorrupt, tag, e.Type)
	}
	return v, nil
}

// FromFile 解析 f 的第一个 IFD；f 为 nil 或没有 IFD 时返回 ErrNoIFD。
//
// FromFile parses the first IFD of f. It returns ErrNoIFD when f is nil or
// holds no IFDs.
func FromFile(f *tiff.File) (*GeoInfo, error) {
	if f == nil || len(f.IFDs) == 0 {
		return nil, ErrNoIFD
	}
	return Parse(f.IFDs[0])
}

// Key 返回指定 ID 的 GeoKey；同一个 ID 出现多次时取第一个。
//
// Key returns the GeoKey with the given ID. If an ID occurs more than once,
// the first entry wins.
func (g *GeoInfo) Key(id KeyID) (GeoKey, bool) {
	for _, k := range g.Keys {
		if k.ID == id {
			return k, true
		}
	}
	return GeoKey{}, false
}

// Short 返回 key id 的内联 SHORT 值。
//
// Short returns the inline SHORT value of key id.
func (g *GeoInfo) Short(id KeyID) (uint16, bool) {
	k, ok := g.Key(id)
	if !ok {
		return 0, false
	}
	return k.Short()
}

// Float 把 key id 的第一个数值转成 float64 返回。
//
// Float returns the first numeric value of key id as a float64.
func (g *GeoInfo) Float(id KeyID) (float64, bool) {
	k, ok := g.Key(id)
	if !ok {
		return 0, false
	}
	return k.Float()
}

// Text 返回 key id 的 ASCII 文本值。
//
// Text returns the ASCII text value of key id.
func (g *GeoInfo) Text(id KeyID) (string, bool) {
	k, ok := g.Key(id)
	if !ok {
		return "", false
	}
	return k.String()
}

// PixelIsPoint 报告 GTRasterTypeGeoKey 是否为 PixelIsPoint（2）：像素 (col, row) 位于栅格坐标 (col, row)。
//
// PixelIsPoint reports whether GTRasterTypeGeoKey is PixelIsPoint (2): pixel
// (col, row) sits at raster coordinates (col, row).
func (g *GeoInfo) PixelIsPoint() bool {
	v, ok := g.Short(KeyRasterType)
	return ok && v == RasterPixelIsPoint
}

// PixelIsArea 报告像素是否占满栅格单元，这是 GeoTIFF 的默认值（GTRasterTypeGeoKey = 1）；只要不是 PixelIsPoint 就为 true。
//
// PixelIsArea reports whether pixels fill grid cells, the GeoTIFF default
// (GTRasterTypeGeoKey = 1). It is true unless the key is PixelIsPoint.
func (g *GeoInfo) PixelIsArea() bool { return !g.PixelIsPoint() }

// PixelCenter 返回像素 (col, row) 中心的栅格坐标 (I, J)：PixelIsArea 为 (col+0.5, row+0.5)，PixelIsPoint 为 (col, row)。
//
// PixelCenter returns the raster coordinates (I, J) of the center of pixel
// (col, row): (col+0.5, row+0.5) for PixelIsArea and (col, row) for
// PixelIsPoint.
func (g *GeoInfo) PixelCenter(col, row int) (i, j float64) {
	if g.PixelIsPoint() {
		return float64(col), float64(row)
	}
	return float64(col) + 0.5, float64(row) + 0.5
}

// NodataValue 把 GDAL_NODATA（42113）解析成 float64。首尾空白忽略，nan 不区分
// 大小写且允许带正负号（返回 math.NaN()）。标签缺失、为空或不是数字时返回
// false。
//
// NodataValue parses GDAL_NODATA (42113) as a float64. Surrounding blanks
// are ignored and "nan" is accepted in any letter case, with an optional
// sign (yielding math.NaN()). It returns false when the tag is absent, empty
// or not a number.
func (g *GeoInfo) NodataValue() (float64, bool) {
	s := strings.Trim(g.Nodata, " \t\r\n\x00")
	if s == "" {
		return 0, false
	}
	// strconv.ParseFloat rejects signed NaN spellings such as "-nan".
	if t := strings.TrimPrefix(strings.TrimPrefix(s, "+"), "-"); strings.EqualFold(t, "nan") {
		return math.NaN(), true
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// EPSGCode 返回模型 CRS 的 EPSG 代码。ModelType 为投影（1）时只看
// ProjectedCSTypeGeoKey（3072）；为地理（2）或地心（3）时只看
// GeographicTypeGeoKey（2048）。两种情况都要求内联值落在 1-32766，
// 未定义（0）、用户自定义（32767）和私有（32768-65535）代码不算 EPSG 代码。
// 缺少 ModelType 时，非零的 ProjectedCSTypeGeoKey 一律视为投影模型：
// 它无效就直接返回 false，不会退而拿 GeographicTypeGeoKey 顶替——
// 后者只是投影 CRS 的基准地理坐标系，不是模型本身的代码。
//
// EPSGCode returns the EPSG code of the model CRS. With ModelType projected
// (1) only ProjectedCSTypeGeoKey (3072) is consulted; with geographic (2) or
// geocentric (3) only GeographicTypeGeoKey (2048). The inline value must lie
// in 1-32766; undefined (0), user-defined (32767) and private (32768-65535)
// codes are not EPSG codes. Without a ModelType key, a non-zero
// ProjectedCSTypeGeoKey still marks a projected model: if it is not a valid
// code the result is false rather than falling back to GeographicTypeGeoKey,
// which only names the base geographic CRS of a projected CRS.
func (g *GeoInfo) EPSGCode() (int, bool) {
	valid := func(v uint16) (int, bool) {
		if v > KvUndefined && v < KvUserDefined {
			return int(v), true
		}
		return 0, false
	}
	model, hasModel := g.Short(KeyModelType)
	switch {
	case hasModel && model == ModelTypeProjected:
		v, _ := g.Short(KeyProjectedCS)
		return valid(v)
	case hasModel && (model == ModelTypeGeographic || model == ModelTypeGeocentric):
		v, _ := g.Short(KeyGeographicType)
		return valid(v)
	}
	if v, ok := g.Short(KeyProjectedCS); ok && v != KvUndefined {
		return valid(v)
	}
	if v, ok := g.Short(KeyGeographicType); ok {
		return valid(v)
	}
	return 0, false
}

// CRSDescription 返回模型 CRS 的可读描述，例如 "EPSG:4326 WGS 84" 或
// "EPSG:32650 WGS 84 / UTM zone 50N"。内置表里没有的代码只写成
// "EPSG:<code>"。确定不了 EPSG 代码（没有 CRS 键，或只有用户自定义/私有
// 代码）时返回 ""。
//
// CRSDescription returns a human-readable description of the model CRS, such
// as "EPSG:4326 WGS 84" or "EPSG:32650 WGS 84 / UTM zone 50N". A code outside
// the built-in table is formatted as "EPSG:<code>". It returns "" when no
// EPSG code can be determined (no CRS keys, or only user-defined or private
// codes).
func (g *GeoInfo) CRSDescription() string {
	code, ok := g.EPSGCode()
	if !ok {
		return ""
	}
	s := "EPSG:" + strconv.Itoa(code)
	if name := crsName(code); name != "" {
		s += " " + name
	}
	return s
}
