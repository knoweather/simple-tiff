package geotiff_test

import (
	"errors"
	"math"
	"os"
	"testing"

	tiff "github.com/knoweather/simple-tiff"
	"github.com/knoweather/simple-tiff/geotiff"
)

// Expected numbers in these tests come from testdata/gen_fixtures.py, which
// evaluates the GeoTIFF formulas directly in Python from each fixture's tag
// values; they are not produced by Transform.

const wgs84Metadata = "<GDALMetadata>\n  <Item name=\"AREA_OR_POINT\">Area</Item>\n</GDALMetadata>"

func readFixture(t *testing.T, name string) *tiff.File {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	f, err := tiff.ParseBytes(data)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	if len(f.IFDs) == 0 {
		t.Fatalf("%s: no IFDs", name)
	}
	return f
}

func parseFixture(t *testing.T, name string) (*tiff.File, *geotiff.GeoInfo) {
	t.Helper()
	f := readFixture(t, name)
	g, err := geotiff.FromFile(f)
	if err != nil {
		t.Fatalf("FromFile(%s): %v", name, err)
	}
	if g == nil {
		t.Fatalf("FromFile(%s) returned nil GeoInfo", name)
	}
	return f, g
}

func transformOf(t *testing.T, g *geotiff.GeoInfo) geotiff.Affine {
	t.Helper()
	a, err := g.Transform()
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	return a
}

func checkAffine(t *testing.T, got, want geotiff.Affine) {
	t.Helper()
	fields := []struct {
		name string
		g, w float64
	}{
		{"A", got.A, want.A}, {"B", got.B, want.B}, {"C", got.C, want.C},
		{"D", got.D, want.D}, {"E", got.E, want.E}, {"F", got.F, want.F},
	}
	for _, f := range fields {
		if math.Abs(f.g-f.w) > 1e-9 {
			t.Errorf("%s = %v, want %v", f.name, f.g, f.w)
		}
	}
}

func checkFloats(t *testing.T, what string, got, want []float64, tol float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v, want %v (length differs)", what, got, want)
		return
	}
	for i := range want {
		if math.Abs(got[i]-want[i]) > tol {
			t.Errorf("%s[%d] = %v, want %v", what, i, got[i], want[i])
		}
	}
}

func checkModelAtPixel(t *testing.T, g *geotiff.GeoInfo, col, row int, wantX, wantY float64) {
	t.Helper()
	x, y, err := g.ModelAtPixel(col, row)
	if err != nil {
		t.Fatalf("ModelAtPixel(%d,%d): %v", col, row, err)
	}
	if math.Abs(x-wantX) > 1e-9 || math.Abs(y-wantY) > 1e-9 {
		t.Errorf("ModelAtPixel(%d,%d) = (%v, %v), want (%v, %v)", col, row, x, y, wantX, wantY)
	}
}

func TestWGS84Area(t *testing.T) {
	f, g := parseFixture(t, "wgs84_area.tif")
	if f.Order != tiff.LittleEndian || f.BigTIFF {
		t.Errorf("file order/BigTIFF = %v/%v, want little-endian classic", f.Order, f.BigTIFF)
	}

	// GeoKeyDirectory header and key order.
	if g.Version != 1 || g.KeyRevision != 1 || g.MinorRevision != 0 {
		t.Errorf("directory version = %d.%d.%d, want 1.1.0", g.Version, g.KeyRevision, g.MinorRevision)
	}
	wantIDs := []geotiff.KeyID{
		geotiff.KeyModelType, geotiff.KeyRasterType, geotiff.KeyCitation,
		geotiff.KeyGeographicType, geotiff.KeyGeogCitation, geotiff.KeyGeogAngularUnits,
		geotiff.KeyGeogSemiMajorAxis, geotiff.KeyGeogInvFlattening,
	}
	wantNames := []string{
		"GTModelTypeGeoKey", "GTRasterTypeGeoKey", "GTCitationGeoKey",
		"GeographicTypeGeoKey", "GeogCitationGeoKey", "GeogAngularUnitsGeoKey",
		"GeogSemiMajorAxisGeoKey", "GeogInvFlatteningGeoKey",
	}
	if len(g.Keys) != len(wantIDs) {
		t.Fatalf("len(Keys) = %d, want %d", len(g.Keys), len(wantIDs))
	}
	for i := range wantIDs {
		if g.Keys[i].ID != wantIDs[i] || g.Keys[i].Name != wantNames[i] {
			t.Errorf("Keys[%d] = %d %q, want %d %q", i, g.Keys[i].ID, g.Keys[i].Name, wantIDs[i], wantNames[i])
		}
	}

	// Inline SHORT keys.
	if v, ok := g.Short(geotiff.KeyModelType); !ok || v != geotiff.ModelTypeGeographic {
		t.Errorf("Short(KeyModelType) = %d, %v; want 2, true", v, ok)
	}
	if v, ok := g.Short(geotiff.KeyRasterType); !ok || v != geotiff.RasterPixelIsArea {
		t.Errorf("Short(KeyRasterType) = %d, %v; want 1, true", v, ok)
	}
	if v, ok := g.Short(geotiff.KeyGeographicType); !ok || v != 4326 {
		t.Errorf("Short(KeyGeographicType) = %d, %v; want 4326, true", v, ok)
	}
	if v, ok := g.Short(geotiff.KeyGeogAngularUnits); !ok || v != 9102 {
		t.Errorf("Short(KeyGeogAngularUnits) = %d, %v; want 9102, true", v, ok)
	}

	// ASCII keys, one of two '|'-terminated strings in GeoAsciiParams.
	if g.AsciiParams != "WGS 84 / Geographic|WGS 84|" {
		t.Errorf("AsciiParams = %q", g.AsciiParams)
	}
	if s, ok := g.Text(geotiff.KeyCitation); !ok || s != "WGS 84 / Geographic" {
		t.Errorf("Text(KeyCitation) = %q, %v; want %q, true", s, ok, "WGS 84 / Geographic")
	}
	if s, ok := g.Text(geotiff.KeyGeogCitation); !ok || s != "WGS 84" {
		t.Errorf("Text(KeyGeogCitation) = %q, %v; want %q, true", s, ok, "WGS 84")
	}
	ck, ok := g.Key(geotiff.KeyCitation)
	if !ok || ck.Location != tiff.TagGeoAsciiParams || ck.Count != 20 || ck.Value != 0 || ck.Text != "WGS 84 / Geographic" {
		t.Errorf("Key(KeyCitation) = %+v, %v", ck, ok)
	}
	if _, ok := ck.Short(); ok {
		t.Error("ASCII GeoKey.Short() reported ok")
	}
	if _, ok := ck.Float(); ok {
		t.Error("ASCII GeoKey.Float() reported ok")
	}
	if s, ok := ck.String(); !ok || s != "WGS 84 / Geographic" {
		t.Errorf("ASCII GeoKey.String() = %q, %v", s, ok)
	}

	// DOUBLE keys.
	if g.DoubleParams == nil {
		t.Fatal("DoubleParams is nil")
	}
	checkFloats(t, "DoubleParams", g.DoubleParams, []float64{6378137.0, 298.257223563}, 0)
	if v, ok := g.Float(geotiff.KeyGeogSemiMajorAxis); !ok || v != 6378137.0 {
		t.Errorf("Float(KeyGeogSemiMajorAxis) = %v, %v; want 6378137, true", v, ok)
	}
	if v, ok := g.Float(geotiff.KeyGeogInvFlattening); !ok || v != 298.257223563 {
		t.Errorf("Float(KeyGeogInvFlattening) = %v, %v; want 298.257223563, true", v, ok)
	}
	dk, ok := g.Key(geotiff.KeyGeogSemiMajorAxis)
	if !ok || dk.Location != tiff.TagGeoDoubleParams || dk.Count != 1 || dk.Value != 0 || len(dk.Doubles) != 1 || dk.Doubles[0] != 6378137.0 {
		t.Errorf("Key(KeyGeogSemiMajorAxis) = %+v, %v", dk, ok)
	}
	if _, ok := dk.Short(); ok {
		t.Error("DOUBLE GeoKey.Short() reported ok")
	}
	if _, ok := dk.String(); ok {
		t.Error("DOUBLE GeoKey.String() reported ok")
	}

	// Georeferencing tags.
	checkFloats(t, "PixelScale", g.PixelScale, []float64{0.01, 0.01, 0.0}, 0)
	checkFloats(t, "Tiepoints", g.Tiepoints, []float64{0, 0, 0, 116, 40, 0}, 0)
	if g.Transformation != nil {
		t.Errorf("Transformation = %v, want nil", g.Transformation)
	}
	checkAffine(t, transformOf(t, g), geotiff.Affine{A: 0.01, C: 116, E: -0.01, F: 40})
	if det := transformOf(t, g).Det(); math.Abs(det-(-0.0001)) > 1e-12 {
		t.Errorf("Det = %v, want -0.0001", det)
	}

	// Pixel semantics: PixelIsArea centers sit at (col+0.5, row+0.5).
	if !g.PixelIsArea() || g.PixelIsPoint() {
		t.Errorf("PixelIsArea/PixelIsPoint = %v/%v, want true/false", g.PixelIsArea(), g.PixelIsPoint())
	}
	if i, j := g.PixelCenter(3, 5); i != 3.5 || j != 5.5 {
		t.Errorf("PixelCenter(3,5) = (%v, %v), want (3.5, 5.5)", i, j)
	}
	checkModelAtPixel(t, g, 0, 0, 116.005, 39.995)
	checkModelAtPixel(t, g, 3, 5, 116.035, 39.945)
	checkModelAtPixel(t, g, 7, 7, 116.075, 39.925)

	// GDAL side tags.
	if g.Nodata != "-9999" {
		t.Errorf("Nodata = %q, want %q", g.Nodata, "-9999")
	}
	if v, ok := g.NodataValue(); !ok || v != -9999 {
		t.Errorf("NodataValue() = %v, %v; want -9999, true", v, ok)
	}
	if g.GDALMetadata != wgs84Metadata {
		t.Errorf("GDALMetadata = %q, want %q", g.GDALMetadata, wgs84Metadata)
	}

	// CRS.
	if code, ok := g.EPSGCode(); !ok || code != 4326 {
		t.Errorf("EPSGCode() = %d, %v; want 4326, true", code, ok)
	}
	if want := "EPSG:4326 WGS 84"; g.CRSDescription() != want {
		t.Errorf("CRSDescription() = %q, want %q", g.CRSDescription(), want)
	}
}

func TestUTM50NBigEndian(t *testing.T) {
	f, g := parseFixture(t, "utm50n_be.tif")
	if f.Order != tiff.BigEndian || f.BigTIFF {
		t.Errorf("file order/BigTIFF = %v/%v, want big-endian classic", f.Order, f.BigTIFF)
	}
	if g.Version != 1 || g.KeyRevision != 1 || g.MinorRevision != 1 {
		t.Errorf("directory version = %d.%d.%d, want 1.1.1", g.Version, g.KeyRevision, g.MinorRevision)
	}

	wantShorts := map[geotiff.KeyID]uint16{
		geotiff.KeyModelType:        geotiff.ModelTypeProjected,
		geotiff.KeyRasterType:       geotiff.RasterPixelIsArea,
		geotiff.KeyGeographicType:   4326, // base CRS; ProjectedCS takes priority
		geotiff.KeyGeogAngularUnits: 9102,
		geotiff.KeyProjectedCS:      32650,
		geotiff.KeyProjection:       16050,
		geotiff.KeyCoordTrans:       1,
		geotiff.KeyProjLinearUnits:  9001,
	}
	for id, want := range wantShorts {
		if got, ok := g.Short(id); !ok || got != want {
			t.Errorf("Short(%d) = %d, %v; want %d, true", id, got, ok, want)
		}
	}

	wantDoubles := map[geotiff.KeyID]float64{
		geotiff.KeyProjStdParallel1:     0.0,
		geotiff.KeyProjNatOriginLong:    117.0,
		geotiff.KeyProjNatOriginLat:     0.0,
		geotiff.KeyProjFalseEasting:     500000.0,
		geotiff.KeyProjFalseNorthing:    0.0,
		geotiff.KeyProjScaleAtNatOrigin: 0.9996,
	}
	for id, want := range wantDoubles {
		if got, ok := g.Float(id); !ok || got != want {
			t.Errorf("Float(%d) = %v, %v; want %v, true", id, got, ok, want)
		}
	}
	fe, ok := g.Key(geotiff.KeyProjFalseEasting)
	if !ok || fe.Location != tiff.TagGeoDoubleParams || fe.Count != 1 || fe.Value != 3 || len(fe.Doubles) != 1 || fe.Doubles[0] != 500000.0 {
		t.Errorf("Key(KeyProjFalseEasting) = %+v, %v", fe, ok)
	}

	const utmName = "WGS 84 / UTM zone 50N"
	if s, ok := g.Text(geotiff.KeyCitation); !ok || s != utmName {
		t.Errorf("Text(KeyCitation) = %q, %v; want %q, true", s, ok, utmName)
	}
	if s, ok := g.Text(geotiff.KeyProjectedCitation); !ok || s != utmName {
		t.Errorf("Text(KeyProjectedCitation) = %q, %v; want %q, true", s, ok, utmName)
	}

	// ProjectedCSTypeGeoKey (32650) wins over GeographicTypeGeoKey (4326).
	if code, ok := g.EPSGCode(); !ok || code != 32650 {
		t.Errorf("EPSGCode() = %d, %v; want 32650, true", code, ok)
	}
	if want := "EPSG:32650 WGS 84 / UTM zone 50N"; g.CRSDescription() != want {
		t.Errorf("CRSDescription() = %q, want %q", g.CRSDescription(), want)
	}

	checkAffine(t, transformOf(t, g), geotiff.Affine{A: 10, C: 500000, E: -10, F: 4000000})
	checkModelAtPixel(t, g, 0, 0, 500005, 3999995)
	checkModelAtPixel(t, g, 10, 20, 500105, 3999795)
	checkModelAtPixel(t, g, 31, 31, 500315, 3999685)

	if _, ok := g.NodataValue(); ok {
		t.Error("NodataValue() reported ok without GDAL_NODATA")
	}
	if g.GDALMetadata != "" {
		t.Errorf("GDALMetadata = %q, want empty", g.GDALMetadata)
	}
}

func TestPixelIsPoint(t *testing.T) {
	_, g := parseFixture(t, "pixel_is_point.tif")
	if !g.PixelIsPoint() || g.PixelIsArea() {
		t.Errorf("PixelIsPoint/PixelIsArea = %v/%v, want true/false", g.PixelIsPoint(), g.PixelIsArea())
	}
	if i, j := g.PixelCenter(0, 0); i != 0 || j != 0 {
		t.Errorf("PixelCenter(0,0) = (%v, %v), want (0, 0)", i, j)
	}
	if i, j := g.PixelCenter(3, 5); i != 3 || j != 5 {
		t.Errorf("PixelCenter(3,5) = (%v, %v), want (3, 5)", i, j)
	}
	if i, j := g.PixelCenter(-1, -2); i != -1 || j != -2 {
		t.Errorf("PixelCenter(-1,-2) = (%v, %v), want (-1, -2)", i, j)
	}

	a := transformOf(t, g)
	checkAffine(t, a, geotiff.Affine{A: 0.001, C: 120, E: -0.001, F: 30})
	checkModelAtPixel(t, g, 0, 0, 120.0, 30.0)
	checkModelAtPixel(t, g, 3, 5, 120.003, 29.995)
	checkModelAtPixel(t, g, 7, 7, 120.007, 29.993)

	// The same transform under PixelIsArea would place pixel (3,5) half a
	// cell further east and south: (3.5, 5.5) -> (120.0035, 29.9945).
	if x, y := a.Model(3.5, 5.5); math.Abs(x-120.0035) > 1e-12 || math.Abs(y-29.9945) > 1e-12 {
		t.Errorf("area-style Model(3.5,5.5) = (%v, %v), want (120.0035, 29.9945)", x, y)
	}

	// Unknown private key keeps its raw fields.
	k, ok := g.Key(65000)
	if !ok || k.Name != "Key65000" || k.Location != 0 || k.Count != 1 || k.Value != 7 {
		t.Errorf("Key(65000) = %+v, %v", k, ok)
	}
	if v, ok := k.Short(); !ok || v != 7 {
		t.Errorf("Key(65000).Short() = %d, %v; want 7, true", v, ok)
	}
	if s, ok := g.Text(geotiff.KeyGeogCitation); ok {
		t.Errorf("Text(KeyGeogCitation) = %q, %v; want absent", s, ok)
	}
	if code, ok := g.EPSGCode(); !ok || code != 4326 {
		t.Errorf("EPSGCode() = %d, %v; want 4326, true", code, ok)
	}
}

func TestTransformMatrix(t *testing.T) {
	_, g := parseFixture(t, "transform_matrix.tif")
	if len(g.Transformation) != 16 {
		t.Fatalf("len(Transformation) = %d, want 16", len(g.Transformation))
	}
	// The decoy scale and tiepoint are still parsed ...
	checkFloats(t, "PixelScale", g.PixelScale, []float64{99, 99, 0}, 0)
	checkFloats(t, "Tiepoints", g.Tiepoints, []float64{0, 0, 0, 999, 999, 0}, 0)

	// ... but the 4x4 matrix supplies the transform: M[3]=500000, M[7]=4000000.
	a := transformOf(t, g)
	checkAffine(t, a, geotiff.Affine{A: 2.5, B: -0.5, C: 500000, D: 0.5, E: 2.5, F: 4000000})
	if a.Det() != 6.5 {
		t.Errorf("Det = %v, want 6.5", a.Det())
	}

	// Forward at raw raster coordinates (K = 0, so M[2]/M[6] never apply).
	for _, tc := range []struct{ i, j, x, y float64 }{
		{0, 0, 500000, 4000000},
		{10, 20, 500015, 4000055},
		{-4, 8, 499986, 4000018},
		{10.5, 20.5, 500016, 4000056.5},
	} {
		x, y := a.Model(tc.i, tc.j)
		if math.Abs(x-tc.x) > 1e-9 || math.Abs(y-tc.y) > 1e-9 {
			t.Errorf("Model(%v,%v) = (%v, %v), want (%v, %v)", tc.i, tc.j, x, y, tc.x, tc.y)
		}
		i, j, ok := a.Raster(tc.x, tc.y)
		if !ok || math.Abs(i-tc.i) > 1e-9 || math.Abs(j-tc.j) > 1e-9 {
			t.Errorf("Raster(%v,%v) = (%v, %v, %v), want (%v, %v, true)", tc.x, tc.y, i, j, ok, tc.i, tc.j)
		}
	}
	i, j, ok := a.Raster(0, 0)
	if !ok || math.Abs(i-(-500000)) > 1e-9 || math.Abs(j-(-1500000)) > 1e-9 {
		t.Errorf("Raster(0,0) = (%v, %v, %v), want (-500000, -1500000, true)", i, j, ok)
	}

	// Pixel centers apply PixelIsArea before the rotated matrix.
	checkModelAtPixel(t, g, 10, 20, 500016.0, 4000056.5)
	checkModelAtPixel(t, g, 0, 0, 500001.0, 4000001.5)
	checkModelAtPixel(t, g, -5, 8, 499984.5, 4000019.0)

	// Closed-form inverse: (1/6.5) * [E -B; -D A] and constants.
	inv, err := a.Invert()
	if err != nil {
		t.Fatalf("Invert: %v", err)
	}
	checkAffine(t, inv, geotiff.Affine{
		A: 2.5 / 6.5, B: 0.5 / 6.5, C: -500000,
		D: -0.5 / 6.5, E: 2.5 / 6.5, F: -1500000,
	})

	if code, ok := g.EPSGCode(); !ok || code != 3857 {
		t.Errorf("EPSGCode() = %d, %v; want 3857, true", code, ok)
	}
	if want := "EPSG:3857 WGS 84 / Pseudo-Mercator"; g.CRSDescription() != want {
		t.Errorf("CRSDescription() = %q, want %q", g.CRSDescription(), want)
	}
}

func TestTiepointOffset(t *testing.T) {
	_, g := parseFixture(t, "tiepoint_offset.tif")
	// Tiepoint (It,Jt)=(10,20) at model (500,300), scale (0.5,0.25):
	// C = 500 - 10*0.5 = 495, F = 300 + 20*0.25 = 305.
	a := transformOf(t, g)
	checkAffine(t, a, geotiff.Affine{A: 0.5, C: 495, E: -0.25, F: 305})
	if math.Abs(a.Det()-(-0.125)) > 1e-12 {
		t.Errorf("Det = %v, want -0.125", a.Det())
	}
	for _, tc := range []struct{ i, j, x, y float64 }{
		{0, 0, 495, 305},
		{10, 20, 500, 300},
		{15, 25, 502.5, 298.75},
		{10.5, 20.5, 500.25, 299.875},
	} {
		x, y := a.Model(tc.i, tc.j)
		if math.Abs(x-tc.x) > 1e-9 || math.Abs(y-tc.y) > 1e-9 {
			t.Errorf("Model(%v,%v) = (%v, %v), want (%v, %v)", tc.i, tc.j, x, y, tc.x, tc.y)
		}
		i, j, ok := a.Raster(tc.x, tc.y)
		if !ok || math.Abs(i-tc.i) > 1e-9 || math.Abs(j-tc.j) > 1e-9 {
			t.Errorf("Raster(%v,%v) = (%v, %v, %v), want (%v, %v, true)", tc.x, tc.y, i, j, ok, tc.i, tc.j)
		}
	}
	checkModelAtPixel(t, g, 0, 0, 495.25, 304.875)
	checkModelAtPixel(t, g, 10, 20, 500.25, 299.875)
	checkModelAtPixel(t, g, 15, 25, 502.75, 298.625)

	if s, ok := g.Text(geotiff.KeyCitation); !ok || s != "China Geodetic Coordinate System 2000" {
		t.Errorf("Text(KeyCitation) = %q, %v", s, ok)
	}
	if s, ok := g.Text(geotiff.KeyGeogCitation); !ok || s != "CGCS2000" {
		t.Errorf("Text(KeyGeogCitation) = %q, %v", s, ok)
	}
	if code, ok := g.EPSGCode(); !ok || code != 4490 {
		t.Errorf("EPSGCode() = %d, %v; want 4490, true", code, ok)
	}
	if want := "EPSG:4490 CGCS2000"; g.CRSDescription() != want {
		t.Errorf("CRSDescription() = %q, want %q", g.CRSDescription(), want)
	}
}

func TestTiledDEM(t *testing.T) {
	f, g := parseFixture(t, "dem_tiled_float32.tif")
	ifd := f.IFDs[0]
	if !ifd.IsTiled() {
		t.Fatal("DEM fixture IFD is not tiled")
	}
	if w, _ := ifd.Uint(tiff.TagTileWidth); w != 16 {
		t.Errorf("TileWidth = %d, want 16", w)
	}
	if h, _ := ifd.Uint(tiff.TagTileLength); h != 16 {
		t.Errorf("TileLength = %d, want 16", h)
	}
	if v, _ := ifd.Uint(tiff.TagBitsPerSample); v != 32 {
		t.Errorf("BitsPerSample = %d, want 32", v)
	}
	if v, _ := ifd.Uint(tiff.TagSampleFormat); v != 3 {
		t.Errorf("SampleFormat = %d, want 3 (IEEE float)", v)
	}
	if v, _ := ifd.Uint(tiff.TagSamplesPerPixel); v != 1 {
		t.Errorf("SamplesPerPixel = %d, want 1", v)
	}
	if v, _ := ifd.Uint(tiff.TagCompression); v != uint64(tiff.CompressionDeflate) {
		t.Errorf("Compression = %d, want %d (Deflate)", v, tiff.CompressionDeflate)
	}
	if e := ifd.Get(tiff.TagTileOffsets); e == nil || e.Count != 4 {
		t.Errorf("TileOffsets entry = %+v, want count 4 for a 2x2 tile grid", e)
	}

	// 3D tiepoint: Z (100) is parsed but ignored by the 2D transform.
	checkFloats(t, "PixelScale", g.PixelScale, []float64{30, 30, 0}, 0)
	checkFloats(t, "Tiepoints", g.Tiepoints, []float64{0, 0, 0, 500000, 4000000, 100}, 0)
	checkAffine(t, transformOf(t, g), geotiff.Affine{A: 30, C: 500000, E: -30, F: 4000000})
	checkModelAtPixel(t, g, 0, 0, 500015, 3999985)
	checkModelAtPixel(t, g, 15, 16, 500465, 3999505)
	checkModelAtPixel(t, g, 31, 31, 500945, 3999055)

	if v, ok := g.Float(geotiff.KeyProjScaleAtNatOrigin); !ok || v != 0.9996 {
		t.Errorf("Float(KeyProjScaleAtNatOrigin) = %v, %v; want 0.9996, true", v, ok)
	}
	if v, ok := g.Short(geotiff.KeyVerticalCS); !ok || v != 5773 {
		t.Errorf("Short(KeyVerticalCS) = %d, %v; want 5773, true", v, ok)
	}
	if s, ok := g.Text(geotiff.KeyVerticalCitation); !ok || s != "EGM96 height" {
		t.Errorf("Text(KeyVerticalCitation) = %q, %v; want %q, true", s, ok, "EGM96 height")
	}
	if v, ok := g.Short(geotiff.KeyVerticalUnits); !ok || v != 9001 {
		t.Errorf("Short(KeyVerticalUnits) = %d, %v; want 9001, true", v, ok)
	}
	if s, ok := g.Text(geotiff.KeyProjectedCitation); !ok || s != "WGS 84 / UTM zone 50N" {
		t.Errorf("Text(KeyProjectedCitation) = %q, %v", s, ok)
	}
	if v, ok := g.NodataValue(); !ok || v != -9999 {
		t.Errorf("NodataValue() = %v, %v; want -9999, true", v, ok)
	}
	if code, ok := g.EPSGCode(); !ok || code != 32650 {
		t.Errorf("EPSGCode() = %d, %v; want 32650, true", code, ok)
	}
	if want := "EPSG:32650 WGS 84 / UTM zone 50N"; g.CRSDescription() != want {
		t.Errorf("CRSDescription() = %q, want %q", g.CRSDescription(), want)
	}
}

func TestOverviewSubIFD(t *testing.T) {
	f := readFixture(t, "overview_subifd.tif")
	if len(f.IFDs) != 1 {
		t.Fatalf("len(IFDs) = %d, want 1", len(f.IFDs))
	}
	if len(f.IFDs[0].SubIFDs) != 1 {
		t.Fatalf("len(SubIFDs) = %d, want 1", len(f.IFDs[0].SubIFDs))
	}

	main, err := geotiff.FromFile(f)
	if err != nil {
		t.Fatalf("FromFile: %v", err)
	}
	checkFloats(t, "main PixelScale", main.PixelScale, []float64{10, 10, 0}, 0)
	checkAffine(t, transformOf(t, main), geotiff.Affine{A: 10, C: 500000, E: -10, F: 4000000})
	checkModelAtPixel(t, main, 3, 5, 500035, 3999945)

	sub := f.IFDs[0].SubIFDs[0]
	if w, _ := sub.Uint(tiff.TagImageWidth); w != 16 {
		t.Errorf("overview ImageWidth = %d, want 16", w)
	}
	overview, err := geotiff.Parse(sub)
	if err != nil {
		t.Fatalf("Parse(SubIFD): %v", err)
	}
	// The overview has its own 20 m pixel scale.
	checkFloats(t, "overview PixelScale", overview.PixelScale, []float64{20, 20, 0}, 0)
	checkAffine(t, transformOf(t, overview), geotiff.Affine{A: 20, C: 500000, E: -20, F: 4000000})
	checkModelAtPixel(t, overview, 3, 5, 500070, 3999890)
	if code, ok := overview.EPSGCode(); !ok || code != 32650 {
		t.Errorf("overview EPSGCode() = %d, %v; want 32650, true", code, ok)
	}
}

func TestTwoPages(t *testing.T) {
	f := readFixture(t, "two_pages.tif")
	if len(f.IFDs) != 2 {
		t.Fatalf("len(IFDs) = %d, want 2", len(f.IFDs))
	}

	page0, err := geotiff.Parse(f.IFDs[0])
	if err != nil {
		t.Fatalf("Parse(page 0): %v", err)
	}
	checkAffine(t, transformOf(t, page0), geotiff.Affine{A: 0.01, C: 10, E: -0.01, F: 20})
	checkModelAtPixel(t, page0, 3, 5, 10.035, 19.945)
	if code, ok := page0.EPSGCode(); !ok || code != 4326 {
		t.Errorf("page 0 EPSGCode() = %d, %v; want 4326, true", code, ok)
	}
	if want := "EPSG:4326 WGS 84"; page0.CRSDescription() != want {
		t.Errorf("page 0 CRSDescription() = %q, want %q", page0.CRSDescription(), want)
	}

	page1, err := geotiff.Parse(f.IFDs[1])
	if err != nil {
		t.Fatalf("Parse(page 1): %v", err)
	}
	checkAffine(t, transformOf(t, page1), geotiff.Affine{A: 5, C: 1000, E: -5, F: 2000})
	checkModelAtPixel(t, page1, 3, 5, 1017.5, 1972.5)
	if code, ok := page1.EPSGCode(); !ok || code != 3857 {
		t.Errorf("page 1 EPSGCode() = %d, %v; want 3857, true", code, ok)
	}
}

// TestRoundTrip checks every fixture against expected transform terms and
// model coordinates computed independently by testdata/gen_fixtures.py, then
// verifies that Raster inverts Model to better than 1e-9 raster units.
func TestRoundTrip(t *testing.T) {
	type point struct{ i, j, x, y float64 }
	cases := []struct {
		name string
		file string
		pick func(*tiff.File) *tiff.IFD
		want geotiff.Affine
		det  float64
		pts  []point
	}{
		{
			name: "wgs84_area.tif",
			file: "wgs84_area.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 0.01, C: 116, E: -0.01, F: 40},
			det:  -0.0001,
			pts: []point{
				{0, 0, 116.0, 40.0},
				{0.5, 0.5, 116.005, 39.995},
				{3.5, 5.5, 116.035, 39.945},
				{123.75, -45.125, 117.2375, 40.45125},
			},
		},
		{
			name: "utm50n_be.tif",
			file: "utm50n_be.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 10, C: 500000, E: -10, F: 4000000},
			det:  -100,
			pts: []point{
				{0, 0, 500000.0, 4000000.0},
				{10.5, 20.5, 500105.0, 3999795.0},
				{1000, -250.25, 510000.0, 4002502.5},
			},
		},
		{
			name: "pixel_is_point.tif",
			file: "pixel_is_point.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 0.001, C: 120, E: -0.001, F: 30},
			det:  -1e-6,
			pts: []point{
				{0, 0, 120.0, 30.0},
				{3, 5, 120.003, 29.995},
				{400.25, 100.5, 120.40025, 29.8995},
			},
		},
		{
			name: "transform_matrix.tif",
			file: "transform_matrix.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 2.5, B: -0.5, C: 500000, D: 0.5, E: 2.5, F: 4000000},
			det:  6.5,
			pts: []point{
				{0, 0, 500000.0, 4000000.0},
				{10, 20, 500015.0, 4000055.0},
				{-4, 8, 499986.0, 4000018.0},
				{10.5, 20.5, 500016.0, 4000056.5},
				{137.25, 291.5, 500197.375, 4000797.375},
			},
		},
		{
			name: "tiepoint_offset.tif",
			file: "tiepoint_offset.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 0.5, C: 495, E: -0.25, F: 305},
			det:  -0.125,
			pts: []point{
				{0, 0, 495.0, 305.0},
				{10, 20, 500.0, 300.0},
				{15, 25, 502.5, 298.75},
				{0.5, 0.5, 495.25, 304.875},
			},
		},
		{
			name: "dem_tiled_float32.tif",
			file: "dem_tiled_float32.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 30, C: 500000, E: -30, F: 4000000},
			det:  -900,
			pts: []point{
				{0, 0, 500000.0, 4000000.0},
				{31.5, 31.5, 500945.0, 3999055.0},
				{15.5, 16.5, 500465.0, 3999505.0},
			},
		},
		{
			name: "overview main IFD",
			file: "overview_subifd.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 10, C: 500000, E: -10, F: 4000000},
			det:  -100,
			pts: []point{
				{3, 5, 500030.0, 3999950.0},
				{3.5, 5.5, 500035.0, 3999945.0},
			},
		},
		{
			name: "overview SubIFD",
			file: "overview_subifd.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0].SubIFDs[0] },
			want: geotiff.Affine{A: 20, C: 500000, E: -20, F: 4000000},
			det:  -400,
			pts: []point{
				{3, 5, 500060.0, 3999900.0},
				{3.5, 5.5, 500070.0, 3999890.0},
			},
		},
		{
			name: "two pages, page 0",
			file: "two_pages.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[0] },
			want: geotiff.Affine{A: 0.01, C: 10, E: -0.01, F: 20},
			det:  -0.0001,
			pts: []point{
				{3.5, 5.5, 10.035, 19.945},
				{0, 0, 10.0, 20.0},
			},
		},
		{
			name: "two pages, page 1",
			file: "two_pages.tif",
			pick: func(f *tiff.File) *tiff.IFD { return f.IFDs[1] },
			want: geotiff.Affine{A: 5, C: 1000, E: -5, F: 2000},
			det:  -25,
			pts: []point{
				{3.5, 5.5, 1017.5, 1972.5},
				{0, 0, 1000.0, 2000.0},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := readFixture(t, tc.file)
			g, err := geotiff.Parse(tc.pick(f))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			a, err := g.Transform()
			if err != nil {
				t.Fatalf("Transform: %v", err)
			}
			checkAffine(t, a, tc.want)
			if math.Abs(a.Det()-tc.det) > 1e-9*math.Max(1, math.Abs(tc.det)) {
				t.Errorf("Det = %v, want %v", a.Det(), tc.det)
			}
			inv, err := a.Invert()
			if err != nil {
				t.Fatalf("Invert: %v", err)
			}
			for _, p := range tc.pts {
				x, y := a.Model(p.i, p.j)
				if math.Abs(x-p.x) > 1e-9 || math.Abs(y-p.y) > 1e-9 {
					t.Errorf("Model(%v,%v) = (%v, %v), want (%v, %v)", p.i, p.j, x, y, p.x, p.y)
				}
				i, j, ok := a.Raster(p.x, p.y)
				if !ok || math.Abs(i-p.i) > 1e-9 || math.Abs(j-p.j) > 1e-9 {
					t.Errorf("Raster(%v,%v) = (%v, %v, %v), want (%v, %v, true) within 1e-9", p.x, p.y, i, j, ok, p.i, p.j)
				}
				ix, iy := inv.Model(p.x, p.y)
				if math.Abs(ix-p.i) > 1e-9 || math.Abs(iy-p.j) > 1e-9 {
					t.Errorf("Invert().Model(%v,%v) = (%v, %v), want (%v, %v) within 1e-9", p.x, p.y, ix, iy, p.i, p.j)
				}
			}
		})
	}
}

func TestMalformedFixtures(t *testing.T) {
	for _, name := range []string{
		"bad_directory_short.tif",
		"bad_numkeys.tif",
		"bad_double_index.tif",
		"bad_ascii_index.tif",
	} {
		t.Run(name, func(t *testing.T) {
			f := readFixture(t, name)
			g, err := geotiff.FromFile(f)
			if !errors.Is(err, tiff.ErrCorrupt) {
				t.Errorf("FromFile error = %v, want tiff.ErrCorrupt", err)
			}
			if g != nil {
				t.Errorf("FromFile returned %+v, want nil GeoInfo", g)
			}
		})
	}
}

func TestIncompleteFixtures(t *testing.T) {
	t.Run("scale_only.tif", func(t *testing.T) {
		_, g := parseFixture(t, "scale_only.tif")
		checkFloats(t, "PixelScale", g.PixelScale, []float64{10, 10, 0}, 0)
		if g.Tiepoints != nil {
			t.Errorf("Tiepoints = %v, want nil", g.Tiepoints)
		}
		if _, err := g.Transform(); !errors.Is(err, geotiff.ErrNoTransform) {
			t.Errorf("Transform error = %v, want ErrNoTransform", err)
		}
		if _, _, err := g.ModelAtPixel(0, 0); !errors.Is(err, geotiff.ErrNoTransform) {
			t.Errorf("ModelAtPixel error = %v, want ErrNoTransform", err)
		}
		if code, ok := g.EPSGCode(); ok || g.CRSDescription() != "" {
			t.Errorf("EPSGCode/CRSDescription = %d,%v/%q, want absent", code, ok, g.CRSDescription())
		}
	})

	t.Run("tiepoint_only.tif", func(t *testing.T) {
		_, g := parseFixture(t, "tiepoint_only.tif")
		checkFloats(t, "Tiepoints", g.Tiepoints, []float64{0, 0, 0, 116, 40, 0}, 0)
		if g.PixelScale != nil {
			t.Errorf("PixelScale = %v, want nil", g.PixelScale)
		}
		if _, err := g.Transform(); !errors.Is(err, geotiff.ErrNoTransform) {
			t.Errorf("Transform error = %v, want ErrNoTransform", err)
		}
	})

	t.Run("plain.tif", func(t *testing.T) {
		_, g := parseFixture(t, "plain.tif")
		if len(g.Keys) != 0 || g.PixelScale != nil || g.Tiepoints != nil || g.Transformation != nil ||
			g.DoubleParams != nil || g.AsciiParams != "" || g.Nodata != "" || g.GDALMetadata != "" {
			t.Errorf("plain GeoInfo not empty: %+v", g)
		}
		if g.Version != 0 || g.KeyRevision != 0 || g.MinorRevision != 0 {
			t.Errorf("version = %d.%d.%d, want 0.0.0", g.Version, g.KeyRevision, g.MinorRevision)
		}
		if _, err := g.Transform(); !errors.Is(err, geotiff.ErrNoTransform) {
			t.Errorf("Transform error = %v, want ErrNoTransform", err)
		}
		if g.CRSDescription() != "" {
			t.Errorf("CRSDescription = %q, want empty", g.CRSDescription())
		}
		if _, ok := g.NodataValue(); ok {
			t.Error("NodataValue reported ok on plain file")
		}
		if !g.PixelIsArea() || g.PixelIsPoint() {
			t.Error("plain file should default to PixelIsArea")
		}
	})
}
