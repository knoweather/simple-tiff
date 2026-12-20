package geotiff

import (
	"fmt"
	"math"

	tiff "github.com/knoweather/simple-tiff"
)

// Affine is a two-dimensional affine map from raster coordinates (I, J) to
// model coordinates (X, Y):
//
//	X = A*I + B*J + C
//	Y = D*I + E*J + F
type Affine struct {
	A, B, C float64
	D, E, F float64
}

// Model applies the forward transform to raster coordinates (i, j).
func (a Affine) Model(i, j float64) (x, y float64) {
	return a.A*i + a.B*j + a.C, a.D*i + a.E*j + a.F
}

// Det returns the determinant A*E - B*D of the linear part.
func (a Affine) Det() float64 { return a.A*a.E - a.B*a.D }

// singular reports whether a linear part with determinant det cannot be
// inverted: det is zero, non-finite, or below the rounding noise of the
// products that form it.
func (a Affine) singular(det float64) bool {
	return !(math.Abs(det) > 1e-12*(math.Abs(a.A*a.E)+math.Abs(a.B*a.D)))
}

// Raster applies the inverse transform to model coordinates (x, y). ok is
// false when the transform is singular.
func (a Affine) Raster(x, y float64) (i, j float64, ok bool) {
	det := a.Det()
	if a.singular(det) {
		return 0, 0, false
	}
	dx, dy := x-a.C, y-a.F
	return (a.E*dx - a.B*dy) / det, (a.A*dy - a.D*dx) / det, true
}

// Invert returns the inverse affine map, or an error wrapping ErrSingular
// when a is singular.
func (a Affine) Invert() (Affine, error) {
	det := a.Det()
	if a.singular(det) {
		return Affine{}, ErrSingular
	}
	return Affine{
		A: a.E / det,
		B: -a.B / det,
		C: (a.B*a.F - a.C*a.E) / det,
		D: -a.D / det,
		E: a.A / det,
		F: (a.C*a.D - a.A*a.F) / det,
	}, nil
}

// Transform returns the raster-to-model affine transform of the IFD.
//
// ModelTransformation (34264) takes precedence when present: its 16 values
// are a row-major 4x4 matrix acting on column vectors (I, J, K, 1), and with
// K = 0 the 2D terms are A=M[0], B=M[1], C=M[3], D=M[4], E=M[5], F=M[7].
//
// Otherwise ModelPixelScale (33550) and ModelTiepoint (33922) must both be
// present. With Sx=scale[0], Sy=scale[1] and the first tiepoint
// (It,Jt,Kt,Xt,Yt,Zt), X = Xt + (I-It)*Sx and Y = Yt - (J-Jt)*Sy, so
// A=Sx, B=0, C=Xt-It*Sx, D=0, E=-Sy, F=Yt+Jt*Sy. Further tiepoints and
// scale[2] (Z) are ignored.
//
// Transform returns an error wrapping ErrNoTransform when neither
// description is complete, and one wrapping tiff.ErrCorrupt when a present
// tag has an impossible value count: ModelTransformation with other than 16
// values, ModelPixelScale with fewer than 2, ModelTiepoint with zero or a
// non-multiple of 6 values. Present tags are validated even when a
// higher-priority tag supplies the transform.
func (g *GeoInfo) Transform() (Affine, error) {
	if g.PixelScale != nil && len(g.PixelScale) < 2 {
		return Affine{}, fmt.Errorf("%w: ModelPixelScale has %d values, want at least 2", tiff.ErrCorrupt, len(g.PixelScale))
	}
	if g.Tiepoints != nil && (len(g.Tiepoints) == 0 || len(g.Tiepoints)%6 != 0) {
		return Affine{}, fmt.Errorf("%w: ModelTiepoint has %d values, want a non-zero multiple of 6", tiff.ErrCorrupt, len(g.Tiepoints))
	}
	if g.Transformation != nil {
		m := g.Transformation
		if len(m) != 16 {
			return Affine{}, fmt.Errorf("%w: ModelTransformation has %d values, want 16", tiff.ErrCorrupt, len(m))
		}
		return Affine{A: m[0], B: m[1], C: m[3], D: m[4], E: m[5], F: m[7]}, nil
	}
	if g.PixelScale == nil || g.Tiepoints == nil {
		return Affine{}, ErrNoTransform
	}
	sx, sy := g.PixelScale[0], g.PixelScale[1]
	it, jt, xt, yt := g.Tiepoints[0], g.Tiepoints[1], g.Tiepoints[3], g.Tiepoints[4]
	return Affine{A: sx, C: xt - it*sx, E: -sy, F: yt + jt*sy}, nil
}

// ModelAtPixel returns the model coordinates of the center of pixel
// (col, row): Transform applied to PixelCenter, so PixelIsArea and
// PixelIsPoint IFDs follow the GeoTIFF raster-space convention.
func (g *GeoInfo) ModelAtPixel(col, row int) (x, y float64, err error) {
	t, err := g.Transform()
	if err != nil {
		return 0, 0, err
	}
	x, y = t.Model(g.PixelCenter(col, row))
	return x, y, nil
}
