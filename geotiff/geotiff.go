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

// Sentinel errors; returned errors wrap one of these, test with errors.Is.
var (
	// ErrNoTransform reports that an IFD has neither a ModelTransformation
	// nor both a ModelPixelScale and a ModelTiepoint.
	ErrNoTransform = errors.New("geotiff: no georeferencing transform")
	// ErrSingular reports an affine transform whose determinant is zero or
	// too small to invert reliably.
	ErrSingular = errors.New("geotiff: singular affine transform")
	// ErrNoIFD reports that Parse or FromFile was given no IFD to read.
	ErrNoIFD = errors.New("geotiff: no IFD")
)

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

// Short returns the inline SHORT value; ok is false unless Location is 0.
func (k GeoKey) Short() (uint16, bool) {
	if k.Location != 0 {
		return 0, false
	}
	return k.Value, true
}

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

// String returns the ASCII value; ok is false unless Location is 34737.
func (k GeoKey) String() (string, bool) {
	if k.Location != tiff.TagGeoAsciiParams {
		return "", false
	}
	return k.Text, true
}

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

// FromFile parses the first IFD of f. It returns ErrNoIFD when f is nil or
// holds no IFDs.
func FromFile(f *tiff.File) (*GeoInfo, error) {
	if f == nil || len(f.IFDs) == 0 {
		return nil, ErrNoIFD
	}
	return Parse(f.IFDs[0])
}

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

// Short returns the inline SHORT value of key id.
func (g *GeoInfo) Short(id KeyID) (uint16, bool) {
	k, ok := g.Key(id)
	if !ok {
		return 0, false
	}
	return k.Short()
}

// Float returns the first numeric value of key id as a float64.
func (g *GeoInfo) Float(id KeyID) (float64, bool) {
	k, ok := g.Key(id)
	if !ok {
		return 0, false
	}
	return k.Float()
}

// Text returns the ASCII text value of key id.
func (g *GeoInfo) Text(id KeyID) (string, bool) {
	k, ok := g.Key(id)
	if !ok {
		return "", false
	}
	return k.String()
}

// PixelIsPoint reports whether GTRasterTypeGeoKey is PixelIsPoint (2): pixel
// (col, row) sits at raster coordinates (col, row).
func (g *GeoInfo) PixelIsPoint() bool {
	v, ok := g.Short(KeyRasterType)
	return ok && v == RasterPixelIsPoint
}

// PixelIsArea reports whether pixels fill grid cells, the GeoTIFF default
// (GTRasterTypeGeoKey = 1). It is true unless the key is PixelIsPoint.
func (g *GeoInfo) PixelIsArea() bool { return !g.PixelIsPoint() }

// PixelCenter returns the raster coordinates (I, J) of the center of pixel
// (col, row): (col+0.5, row+0.5) for PixelIsArea and (col, row) for
// PixelIsPoint.
func (g *GeoInfo) PixelCenter(col, row int) (i, j float64) {
	if g.PixelIsPoint() {
		return float64(col), float64(row)
	}
	return float64(col) + 0.5, float64(row) + 0.5
}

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

// EPSGCode returns the EPSG code of the model CRS: ProjectedCSTypeGeoKey
// (3072) when its inline value is in 1-32766, otherwise GeographicTypeGeoKey
// (2048) under the same rule. Undefined (0), user-defined (32767) and
// private (32768-65535) values are not EPSG codes and are skipped.
func (g *GeoInfo) EPSGCode() (int, bool) {
	for _, id := range [...]KeyID{KeyProjectedCS, KeyGeographicType} {
		if v, ok := g.Short(id); ok && v > KvUndefined && v < KvUserDefined {
			return int(v), true
		}
	}
	return 0, false
}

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
