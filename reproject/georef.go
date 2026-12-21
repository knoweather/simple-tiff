package reproject

import (
	"fmt"
	"math"

	proj "github.com/knoweather/simple-proj"
	"github.com/knoweather/simple-tiff/geotiff"
)

// GeoRef binds a GeoTIFF affine transform and raster type to a CRS so that
// corner-anchored pixel coordinates, CRS coordinates and WGS 84 longitude and
// latitude can be converted between each other. It is immutable and safe for
// concurrent use.
type GeoRef struct {
	affine       geotiff.Affine
	inv          geotiff.Affine
	invErr       error
	crs          *proj.CRS
	pixelIsPoint bool
	toWGS84      *proj.Transformer // CRS -> EPSG:4326
	fromWGS84    *proj.Transformer // EPSG:4326 -> CRS
}

// New builds a GeoRef from GeoTIFF metadata. When crs is nil the CRS is
// resolved from the GeoKeys with CRSFromGeoInfo; a non-nil crs overrides the
// GeoKeys, which is how non-shortcut EPSG codes and user-defined projections
// are used. g must carry a complete affine transform; missing georeferencing
// reports an error wrapping geotiff.ErrNoTransform.
func New(g *geotiff.GeoInfo, crs *proj.CRS) (*GeoRef, error) {
	if g == nil {
		return nil, fmt.Errorf("reproject: nil GeoInfo")
	}
	affine, err := g.Transform()
	if err != nil {
		return nil, fmt.Errorf("reproject: %w", err)
	}
	if crs == nil {
		if crs, err = CRSFromGeoInfo(g); err != nil {
			return nil, err
		}
	}
	wgs84, err := proj.Parse("EPSG:4326")
	if err != nil {
		return nil, fmt.Errorf("reproject: parse EPSG:4326: %w", err)
	}
	toWGS, err := proj.NewTransformer(crs, wgs84)
	if err != nil {
		return nil, fmt.Errorf("reproject: build CRS -> WGS 84 transformer: %w", err)
	}
	fromWGS, err := proj.NewTransformer(wgs84, crs)
	if err != nil {
		return nil, fmt.Errorf("reproject: build WGS 84 -> CRS transformer: %w", err)
	}
	r := &GeoRef{
		affine:       affine,
		crs:          crs,
		pixelIsPoint: g.PixelIsPoint(),
		toWGS84:      toWGS,
		fromWGS84:    fromWGS,
	}
	r.inv, r.invErr = affine.Invert()
	return r, nil
}

// CRS returns the source CRS.
func (r *GeoRef) CRS() *proj.CRS { return r.crs }

// Affine returns the raster-to-model affine transform taken from the GeoKeys.
func (r *GeoRef) Affine() geotiff.Affine { return r.affine }

// PixelIsPoint reports whether the raster type key is PixelIsPoint.
func (r *GeoRef) PixelIsPoint() bool { return r.pixelIsPoint }

// rasterOffset converts corner-anchored pixel coordinates to GeoTIFF raster
// coordinates: PixelIsArea raster coordinates name pixel corners (offset 0),
// while PixelIsPoint integer coordinates name pixel centers (offset -0.5).
func (r *GeoRef) rasterOffset() float64 {
	if r.pixelIsPoint {
		return -0.5
	}
	return 0
}

// PixelToCRS maps corner-anchored pixel coordinates (u,v) to coordinates in
// r.CRS(): projected metres for a projected CRS, degrees (lon,lat) for a
// geographic one.
func (r *GeoRef) PixelToCRS(u, v float64) (x, y float64) {
	off := r.rasterOffset()
	return r.affine.Model(u+off, v+off)
}

// CRSToPixel maps coordinates in r.CRS() back to corner-anchored pixel
// coordinates. It returns an error wrapping geotiff.ErrSingular when the
// affine transform is singular.
func (r *GeoRef) CRSToPixel(x, y float64) (u, v float64, err error) {
	if r.invErr != nil {
		return 0, 0, fmt.Errorf("reproject: %w", r.invErr)
	}
	i, j := r.inv.Model(x, y)
	off := r.rasterOffset()
	return i - off, j - off, nil
}

// PixelToLonLat maps corner-anchored pixel coordinates to WGS 84 longitude
// and latitude in degrees.
func (r *GeoRef) PixelToLonLat(u, v float64) (lon, lat float64, err error) {
	x, y := r.PixelToCRS(u, v)
	lon, lat, err = r.toWGS84.Transform(x, y)
	if err != nil {
		return math.NaN(), math.NaN(), fmt.Errorf("reproject: pixel to WGS 84: %w", err)
	}
	return lon, lat, nil
}

// LonLatToPixel maps WGS 84 longitude and latitude in degrees to
// corner-anchored pixel coordinates.
func (r *GeoRef) LonLatToPixel(lon, lat float64) (u, v float64, err error) {
	x, y, err := r.fromWGS84.Transform(lon, lat)
	if err != nil {
		return math.NaN(), math.NaN(), fmt.Errorf("reproject: WGS 84 to CRS: %w", err)
	}
	return r.CRSToPixel(x, y)
}

// PixelTransformer converts between corner-anchored pixel coordinates and
// coordinates in a target CRS. It is immutable and safe for concurrent use.
type PixelTransformer struct {
	ref *GeoRef
	fwd *proj.Transformer // source CRS -> target CRS
	inv *proj.Transformer // target CRS -> source CRS
}

// To builds a PixelTransformer from r's pixels to dst. Either side may be a
// projected or geographic CRS.
func (r *GeoRef) To(dst *proj.CRS) (*PixelTransformer, error) {
	if dst == nil {
		return nil, fmt.Errorf("reproject: nil target CRS")
	}
	fwd, err := proj.NewTransformer(r.crs, dst)
	if err != nil {
		return nil, fmt.Errorf("reproject: build CRS transformer: %w", err)
	}
	inv, err := proj.NewTransformer(dst, r.crs)
	if err != nil {
		return nil, fmt.Errorf("reproject: build inverse CRS transformer: %w", err)
	}
	return &PixelTransformer{ref: r, fwd: fwd, inv: inv}, nil
}

// ToEPSG is To for an EPSG code in simple-proj's shortcut table.
func (r *GeoRef) ToEPSG(code int) (*PixelTransformer, error) {
	crs, err := CRSForEPSG(code)
	if err != nil {
		return nil, err
	}
	return r.To(crs)
}

// Forward maps corner-anchored pixel coordinates to target CRS coordinates.
func (t *PixelTransformer) Forward(u, v float64) (x, y float64, err error) {
	sx, sy := t.ref.PixelToCRS(u, v)
	x, y, err = t.fwd.Transform(sx, sy)
	if err != nil {
		return math.NaN(), math.NaN(), fmt.Errorf("reproject: pixel to target CRS: %w", err)
	}
	return x, y, nil
}

// Inverse maps target CRS coordinates to corner-anchored pixel coordinates.
func (t *PixelTransformer) Inverse(x, y float64) (u, v float64, err error) {
	sx, sy, err := t.inv.Transform(x, y)
	if err != nil {
		return math.NaN(), math.NaN(), fmt.Errorf("reproject: target CRS to pixel: %w", err)
	}
	return t.ref.CRSToPixel(sx, sy)
}

// SourceGrid returns the proj.Grid geometry of a width-by-height image
// referenced by r. It requires an axis-aligned north-up affine transform
// (B == 0, D == 0, A > 0, E < 0); rotated or flipped transforms report
// ErrNotAxisAligned.
func (r *GeoRef) SourceGrid(width, height int) (proj.Grid, error) {
	a := r.affine
	if a.B != 0 || a.D != 0 || !(a.A > 0) || !(a.E < 0) {
		return proj.Grid{}, fmt.Errorf("%w: A=%g B=%g D=%g E=%g", ErrNotAxisAligned, a.A, a.B, a.D, a.E)
	}
	dx, dy := a.A, -a.E
	off := r.rasterOffset() // -0.5 for PixelIsPoint: pixel index 0 is the centre, not the corner
	xmin := a.C + a.A*off
	ymax := a.F - dy*off
	grid, err := proj.NewGrid(width, height, xmin, ymax, dx, dy)
	if err != nil {
		return proj.Grid{}, fmt.Errorf("reproject: source grid: %w", err)
	}
	return grid, nil
}

// SuggestedGrid derives the destination proj.Grid that gdalwarp would pick by
// default for a width-by-height source image in dst, using simple-proj's
// SuggestedWarpGrid. It requires an axis-aligned north-up source transform
// (ErrNotAxisAligned otherwise). Pixel resampling onto the grid is left to the
// caller.
func (r *GeoRef) SuggestedGrid(width, height int, dst *proj.CRS) (proj.Grid, error) {
	src, err := r.SourceGrid(width, height)
	if err != nil {
		return proj.Grid{}, err
	}
	if dst == nil {
		return proj.Grid{}, fmt.Errorf("reproject: nil destination CRS")
	}
	dstGrid, err := proj.SuggestedWarpGrid(src, r.crs, dst)
	if err != nil {
		return proj.Grid{}, fmt.Errorf("reproject: suggested grid: %w", err)
	}
	return dstGrid, nil
}
