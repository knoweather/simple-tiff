// Package reproject bridges GeoTIFF metadata (simple-tiff/geotiff) with the
// pure-Go coordinate projections of simple-proj. It resolves a GeoTIFF's CRS
// from its GeoKeys or an explicit definition, maps pixel coordinates through
// the GeoTIFF affine transform into CRS and WGS 84 coordinates, and derives
// gdalwarp-style destination grids. Pixel resampling is out of scope.
//
// This package is an optional, separate Go module inside the simple-tiff
// repository: the root module keeps zero dependencies. This module depends
// only on simple-tiff and simple-proj, both pure Go and standard-library only.
//
// Pixel coordinates use the GDAL / proj.Grid corner convention: (0,0) is the
// outer corner of the top-left pixel, pixel (col,row) covers
// [col,col+1)x[row,row+1), and its center is (col+0.5,row+0.5). This applies
// to PixelIsArea and PixelIsPoint GeoTIFFs alike; the raster-type key is
// applied when mapping to the GeoTIFF affine transform.
//
// CRS support: simple-proj has no EPSG database. CRSFromGeoInfo resolves only
// the EPSG shortcuts simple-proj provides (4326, 4269, 3857, 900913 and WGS 84
// UTM 32601-32660 / 32701-32760); any other code returns an error wrapping
// ErrUnsupportedCRS. For other projections pass a PROJ string or WKT parsed
// with CRSFromDefinition into New; GeoKeys that carry a user-defined
// projection are not synthesized.
package reproject

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	proj "github.com/knoweather/simple-proj"
	"github.com/knoweather/simple-tiff/geotiff"
)

// Sentinel errors; returned errors wrap one of these where applicable.
var (
	// ErrUnsupportedCRS reports a missing, invalid or non-shortcut EPSG code
	// that simple-proj cannot resolve without an explicit CRS definition.
	ErrUnsupportedCRS = errors.New("reproject: CRS not supported without an explicit definition")
	// ErrNotAxisAligned reports a geotransform with rotation, skew or a
	// non-north-up orientation that proj.Grid cannot represent.
	ErrNotAxisAligned = errors.New("reproject: geotransform is not north-up axis aligned")
)

// CRSForEPSG returns the simple-proj CRS for an EPSG code in its shortcut
// table: 4326, 4269, 3857, 900913, 32601-32660 and 32701-32760. Other codes
// return an error wrapping ErrUnsupportedCRS.
func CRSForEPSG(code int) (*proj.CRS, error) {
	if code <= 0 {
		return nil, fmt.Errorf("%w: invalid EPSG code %d", ErrUnsupportedCRS, code)
	}
	crs, err := proj.Parse("EPSG:" + strconv.Itoa(code))
	if err != nil {
		return nil, fmt.Errorf("%w: EPSG:%d: %v", ErrUnsupportedCRS, code, err)
	}
	return crs, nil
}

// CRSFromGeoInfo resolves the CRS of GeoTIFF metadata from its EPSG code
// (ProjectedCSTypeGeoKey first, then GeographicTypeGeoKey) using
// CRSForEPSG. A missing or unsupported code returns an error wrapping
// ErrUnsupportedCRS; pass an explicit CRS to New in that case.
func CRSFromGeoInfo(g *geotiff.GeoInfo) (*proj.CRS, error) {
	if g == nil {
		return nil, fmt.Errorf("%w: nil GeoInfo", ErrUnsupportedCRS)
	}
	code, ok := g.EPSGCode()
	if !ok {
		return nil, fmt.Errorf("%w: GeoKeys carry no EPSG projected or geographic code", ErrUnsupportedCRS)
	}
	return CRSForEPSG(code)
}

// CRSFromDefinition parses a PROJ string, WKT (subset accepted by simple-proj)
// or supported EPSG shortcut with simple-proj. Use it to supply CRSs outside
// the shortcut table to New or GeoRef.To.
func CRSFromDefinition(def string) (*proj.CRS, error) {
	if strings.TrimSpace(def) == "" {
		return nil, errors.New("reproject: empty CRS definition")
	}
	crs, err := proj.Parse(def)
	if err != nil {
		return nil, fmt.Errorf("reproject: parse CRS definition: %w", err)
	}
	return crs, nil
}
