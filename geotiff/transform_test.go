package geotiff_test

import (
	"errors"
	"math"
	"testing"

	tiff "github.com/knoweather/simple-tiff"
	"github.com/knoweather/simple-tiff/geotiff"
)

func TestAffineModelRasterInvert(t *testing.T) {
	// X = 2I + J + 10, Y = -I + 3J + 20; det = 2*3 - 1*(-1) = 7.
	a := geotiff.Affine{A: 2, B: 1, C: 10, D: -1, E: 3, F: 20}
	if a.Det() != 7 {
		t.Errorf("Det = %v, want 7", a.Det())
	}
	if x, y := a.Model(0, 0); x != 10 || y != 20 {
		t.Errorf("Model(0,0) = (%v, %v), want (10, 20)", x, y)
	}
	if x, y := a.Model(4, 5); x != 23 || y != 31 {
		t.Errorf("Model(4,5) = (%v, %v), want (23, 31)", x, y)
	}
	if i, j, ok := a.Raster(23, 31); !ok || i != 4 || j != 5 {
		t.Errorf("Raster(23,31) = (%v, %v, %v), want (4, 5, true)", i, j, ok)
	}

	// Closed-form inverse: (1/7)[3 -1; 1 2], constants -10/7 and -50/7.
	inv, err := a.Invert()
	if err != nil {
		t.Fatalf("Invert: %v", err)
	}
	checkAffine(t, inv, geotiff.Affine{
		A: 3.0 / 7, B: -1.0 / 7, C: -10.0 / 7,
		D: 1.0 / 7, E: 2.0 / 7, F: -50.0 / 7,
	})
	if x, y := inv.Model(23, 31); math.Abs(x-4) > 1e-12 || math.Abs(y-5) > 1e-12 {
		t.Errorf("Invert().Model(23,31) = (%v, %v), want (4, 5)", x, y)
	}
	if got := inv.Det(); math.Abs(got-1.0/7) > 1e-15 {
		t.Errorf("Invert().Det() = %v, want 1/7", got)
	}
}

func TestAffineSingular(t *testing.T) {
	cases := []struct {
		name string
		a    geotiff.Affine
	}{
		{"zero", geotiff.Affine{}},
		{"collinear rows", geotiff.Affine{A: 1, B: 2, C: 5, D: 2, E: 4, F: 6}},
		{"collinear columns", geotiff.Affine{A: 3, B: -6, C: 1, D: -1, E: 2, F: 1}},
		// A*E and B*D cancel: det is ~1.1e-15, pure rounding noise next to ~2.
		{"cancellation", geotiff.Affine{A: 1, B: 1, D: 1 - 1e-15, E: 1}},
		{"NaN", geotiff.Affine{A: math.NaN(), E: 1}},
		{"Inf", geotiff.Affine{A: math.Inf(1), E: 1}},
		{"scale zero", geotiff.Affine{A: 2, B: 3, D: -4, E: -6}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, ok := tc.a.Raster(1, 2); ok {
				t.Error("Raster reported ok for singular transform")
			}
			inv, err := tc.a.Invert()
			if !errors.Is(err, geotiff.ErrSingular) {
				t.Errorf("Invert error = %v, want ErrSingular", err)
			}
			if inv != (geotiff.Affine{}) {
				t.Errorf("Invert returned %+v, want zero Affine", inv)
			}
		})
	}
}

func TestAffineTinyButInvertible(t *testing.T) {
	// A uniform 1e-9 scale has det 1e-18, tiny yet perfectly invertible.
	a := geotiff.Affine{A: 1e-9, E: 1e-9}
	if _, _, ok := a.Raster(0, 0); !ok {
		t.Fatal("Raster reported singular for an invertible transform")
	}
	if i, j, ok := a.Raster(2e-9, -3e-9); !ok || math.Abs(i-2) > 1e-9 || math.Abs(j-(-3)) > 1e-9 {
		t.Errorf("Raster(2e-9,-3e-9) = (%v, %v, %v), want (2, -3, true)", i, j, ok)
	}
	if _, err := a.Invert(); err != nil {
		t.Errorf("Invert: %v", err)
	}
}

func TestTransformSynthetic(t *testing.T) {
	validTie := []float64{0, 0, 0, 100, 200, 0}
	validScale := []float64{10, 20, 0}
	matrix := []float64{
		2, 3, 4, 50,
		5, 6, 7, 60,
		8, 9, 10, 70,
		0, 0, 0, 1,
	}

	t.Run("no tags", func(t *testing.T) {
		if _, err := (&geotiff.GeoInfo{}).Transform(); !errors.Is(err, geotiff.ErrNoTransform) {
			t.Errorf("Transform error = %v, want ErrNoTransform", err)
		}
	})

	t.Run("scale and tiepoint", func(t *testing.T) {
		g := &geotiff.GeoInfo{PixelScale: []float64{10, 20, 0}, Tiepoints: validTie}
		a, err := g.Transform()
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		checkAffine(t, a, geotiff.Affine{A: 10, C: 100, E: -20, F: 200})
	})

	t.Run("two-value scale", func(t *testing.T) {
		g := &geotiff.GeoInfo{PixelScale: []float64{10, 20}, Tiepoints: []float64{2, 3, 0, 100, 200, 5}}
		a, err := g.Transform()
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		// C = 100 - 2*10 = 80, F = 200 + 3*20 = 260; Z values are ignored.
		checkAffine(t, a, geotiff.Affine{A: 10, C: 80, E: -20, F: 260})
	})

	t.Run("only first tiepoint used", func(t *testing.T) {
		g := &geotiff.GeoInfo{
			PixelScale: validScale,
			Tiepoints:  []float64{0, 0, 0, 100, 200, 0, 5, 5, 0, 900, 900, 0},
		}
		a, err := g.Transform()
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		checkAffine(t, a, geotiff.Affine{A: 10, C: 100, E: -20, F: 200})
	})

	t.Run("negative scale flips axes", func(t *testing.T) {
		g := &geotiff.GeoInfo{PixelScale: []float64{-10, -20, 0}, Tiepoints: validTie}
		a, err := g.Transform()
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		checkAffine(t, a, geotiff.Affine{A: -10, C: 100, E: 20, F: 200})
	})

	t.Run("matrix wins over scale and tiepoint", func(t *testing.T) {
		g := &geotiff.GeoInfo{PixelScale: validScale, Tiepoints: validTie, Transformation: matrix}
		a, err := g.Transform()
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		// A=M[0], B=M[1], C=M[3], D=M[4], E=M[5], F=M[7]; K column ignored.
		checkAffine(t, a, geotiff.Affine{A: 2, B: 3, C: 50, D: 5, E: 6, F: 60})
	})

	errCases := []struct {
		name string
		g    geotiff.GeoInfo
		want error
	}{
		{"scale only", geotiff.GeoInfo{PixelScale: validScale}, geotiff.ErrNoTransform},
		{"tiepoint only", geotiff.GeoInfo{Tiepoints: validTie}, geotiff.ErrNoTransform},
		{"scale len 1", geotiff.GeoInfo{PixelScale: []float64{10}, Tiepoints: validTie}, tiff.ErrCorrupt},
		{"scale empty", geotiff.GeoInfo{PixelScale: []float64{}, Tiepoints: validTie}, tiff.ErrCorrupt},
		{"scale len 1 alone", geotiff.GeoInfo{PixelScale: []float64{10}}, tiff.ErrCorrupt},
		{"tiepoints len 5", geotiff.GeoInfo{PixelScale: validScale, Tiepoints: []float64{1, 2, 3, 4, 5}}, tiff.ErrCorrupt},
		{"tiepoints len 7", geotiff.GeoInfo{PixelScale: validScale, Tiepoints: []float64{0, 0, 0, 1, 2, 3, 4}}, tiff.ErrCorrupt},
		{"tiepoints empty", geotiff.GeoInfo{PixelScale: validScale, Tiepoints: []float64{}}, tiff.ErrCorrupt},
		{"tiepoints len 3 alone", geotiff.GeoInfo{Tiepoints: []float64{1, 2, 3}}, tiff.ErrCorrupt},
		{"matrix len 15", geotiff.GeoInfo{Transformation: matrix[:15]}, tiff.ErrCorrupt},
		{"matrix len 17", geotiff.GeoInfo{Transformation: append(append([]float64{}, matrix...), 0)}, tiff.ErrCorrupt},
		{"matrix len 0", geotiff.GeoInfo{Transformation: []float64{}}, tiff.ErrCorrupt},
		{"matrix good but scale bad", geotiff.GeoInfo{Transformation: matrix, PixelScale: []float64{1}}, tiff.ErrCorrupt},
		{"matrix good but tiepoints bad", geotiff.GeoInfo{Transformation: matrix, Tiepoints: []float64{1, 2, 3}}, tiff.ErrCorrupt},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.g.Transform()
			if !errors.Is(err, tc.want) {
				t.Errorf("Transform error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestModelAtPixelSemantics(t *testing.T) {
	base := geotiff.GeoInfo{PixelScale: []float64{10, 10, 0}, Tiepoints: []float64{0, 0, 0, 0, 0, 0}}

	// PixelIsArea (default): pixel centers are at (col+0.5, row+0.5), so model
	// coordinates are half a pixel in from each cell's upper-left corner.
	area := base
	if x, y, err := area.ModelAtPixel(0, 0); err != nil || x != 5 || y != -5 {
		t.Errorf("area ModelAtPixel(0,0) = (%v, %v, %v), want (5, -5, nil)", x, y, err)
	}
	if x, y, err := area.ModelAtPixel(2, 3); err != nil || x != 25 || y != -35 {
		t.Errorf("area ModelAtPixel(2,3) = (%v, %v, %v), want (25, -35, nil)", x, y, err)
	}

	// PixelIsPoint: pixel centers are the grid vertices (col, row).
	point := base
	point.Keys = []geotiff.GeoKey{{ID: geotiff.KeyRasterType, Location: 0, Count: 1, Value: geotiff.RasterPixelIsPoint}}
	if x, y, err := point.ModelAtPixel(0, 0); err != nil || x != 0 || y != 0 {
		t.Errorf("point ModelAtPixel(0,0) = (%v, %v, %v), want (0, 0, nil)", x, y, err)
	}
	if x, y, err := point.ModelAtPixel(2, 3); err != nil || x != 20 || y != -30 {
		t.Errorf("point ModelAtPixel(2,3) = (%v, %v, %v), want (20, -30, nil)", x, y, err)
	}

	// Errors from Transform propagate unchanged.
	empty := &geotiff.GeoInfo{}
	if _, _, err := empty.ModelAtPixel(0, 0); !errors.Is(err, geotiff.ErrNoTransform) {
		t.Errorf("ModelAtPixel error = %v, want ErrNoTransform", err)
	}
}
