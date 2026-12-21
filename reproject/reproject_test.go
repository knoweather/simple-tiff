package reproject_test

import (
	"errors"
	"math"
	"os"
	"testing"

	proj "github.com/knoweather/simple-proj"
	"github.com/knoweather/simple-tiff"
	"github.com/knoweather/simple-tiff/geotiff"
	"github.com/knoweather/simple-tiff/reproject"
)

// Expected coordinates in these tests were computed independently with
// pyproj 3.8.0 / PROJ 9.8.1 (always_xy=True) from the fixture tag values;
// they are not produced by this package or by simple-proj.

func loadGeo(t *testing.T, name string) (*tiff.File, *geotiff.GeoInfo) {
	t.Helper()
	data, err := os.ReadFile("../geotiff/testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	f, err := tiff.ParseBytes(data)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	g, err := geotiff.FromFile(f)
	if err != nil {
		t.Fatalf("FromFile %s: %v", name, err)
	}
	return f, g
}

func newRef(t *testing.T, name string) *reproject.GeoRef {
	t.Helper()
	_, g := loadGeo(t, name)
	ref, err := reproject.New(g, nil)
	if err != nil {
		t.Fatalf("New(%s): %v", name, err)
	}
	return ref
}

func mustCRS(t *testing.T, code int) *proj.CRS {
	t.Helper()
	crs, err := reproject.CRSForEPSG(code)
	if err != nil {
		t.Fatalf("CRSForEPSG(%d): %v", code, err)
	}
	return crs
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > tol {
		t.Errorf("%s = %.12f, want %.12f (tol %g)", what, got, want, tol)
	}
}

func TestCRSForEPSG(t *testing.T) {
	for _, code := range []int{4326, 4269, 3857, 900913, 32601, 32650, 32660, 32701, 32750, 32760} {
		crs, err := reproject.CRSForEPSG(code)
		if err != nil || crs == nil {
			t.Errorf("CRSForEPSG(%d) = %v, %v", code, crs, err)
			continue
		}
		want := code
		if code == 900913 {
			want = 3857 // simple-proj normalises the legacy alias to standard code 3857
		}
		if got := crs.EPSG(); got != want {
			t.Errorf("CRSForEPSG(%d).EPSG() = %d, want %d", code, got, want)
		}
	}
	for _, code := range []int{-1, 0, 32600, 32661, 32700, 32761, 4490, 4547, 32767, 65535, 70000} {
		crs, err := reproject.CRSForEPSG(code)
		if err == nil || crs != nil {
			t.Errorf("CRSForEPSG(%d) = %v, %v; want error", code, crs, err)
			continue
		}
		if !errors.Is(err, reproject.ErrUnsupportedCRS) {
			t.Errorf("CRSForEPSG(%d) error %v does not wrap ErrUnsupportedCRS", code, err)
		}
	}
}

func TestCRSFromGeoInfo(t *testing.T) {
	for name, want := range map[string]int{
		"wgs84_area.tif":        4326,
		"utm50n_be.tif":         32650, // ProjectedCSType wins over the base GeographicType
		"pixel_is_point.tif":    4326,
		"transform_matrix.tif":  3857,
		"dem_tiled_float32.tif": 32650,
		"tiepoint_offset.tif":   0, // EPSG:4490 is not a simple-proj shortcut
		"two_pages.tif":         4326,
		"overview_subifd.tif":   32650,
	} {
		_, g := loadGeo(t, name)
		if want == 0 {
			if _, err := reproject.CRSFromGeoInfo(g); !errors.Is(err, reproject.ErrUnsupportedCRS) {
				t.Errorf("%s: CRSFromGeoInfo error = %v, want ErrUnsupportedCRS", name, err)
			}
			continue
		}
		crs, err := reproject.CRSFromGeoInfo(g)
		if err != nil {
			t.Errorf("%s: CRSFromGeoInfo: %v", name, err)
			continue
		}
		if code, ok := g.EPSGCode(); !ok || code != want || code != crs.EPSG() {
			t.Errorf("%s: CRS EPSG = %d, want %d", name, crs.EPSG(), want)
		}
	}
	if _, err := reproject.CRSFromGeoInfo(nil); !errors.Is(err, reproject.ErrUnsupportedCRS) {
		t.Errorf("CRSFromGeoInfo(nil) error = %v", err)
	}
	if _, err := reproject.CRSFromGeoInfo(&geotiff.GeoInfo{}); !errors.Is(err, reproject.ErrUnsupportedCRS) {
		t.Errorf("CRSFromGeoInfo(empty) error = %v", err)
	}
}

func TestCRSFromDefinition(t *testing.T) {
	crs, err := reproject.CRSFromDefinition("+proj=utm +zone=50 +ellps=WGS84 +units=m")
	if err != nil || crs == nil {
		t.Fatalf("CRSFromDefinition(proj string) = %v, %v", crs, err)
	}
	if crs.Proj != "utm" {
		t.Errorf("Proj = %q, want utm", crs.Proj)
	}
	if _, err := reproject.CRSFromDefinition("EPSG:4326"); err != nil {
		t.Errorf("CRSFromDefinition(EPSG:4326): %v", err)
	}
	for _, bad := range []string{"", "   ", "+proj=doesnotexist", "EPSG:4547"} {
		if crs, err := reproject.CRSFromDefinition(bad); err == nil || crs != nil {
			t.Errorf("CRSFromDefinition(%q) = %v, %v; want error", bad, crs, err)
		}
	}
}

func TestWGS84Area(t *testing.T) {
	ref := newRef(t, "wgs84_area.tif")
	if ref.PixelIsPoint() {
		t.Error("PixelIsPoint = true, want false")
	}
	if got := ref.CRS().EPSG(); got != 4326 {
		t.Errorf("EPSG = %d, want 4326", got)
	}
	wantAff := geotiff.Affine{A: 0.01, C: 116, E: -0.01, F: 40}
	if ref.Affine() != wantAff {
		t.Errorf("Affine = %+v, want %+v", ref.Affine(), wantAff)
	}

	// Pixel centres: pixel (0,0) centre is corner coordinate (0.5,0.5).
	if x, y := ref.PixelToCRS(0.5, 0.5); x != 116.005 || y != 39.995 {
		t.Errorf("PixelToCRS(0.5,0.5) = (%v, %v), want (116.005, 39.995)", x, y)
	}
	if x, y := ref.PixelToCRS(3.5, 5.5); x != 116.035 || y != 39.945 {
		t.Errorf("PixelToCRS(3.5,5.5) = (%v, %v), want (116.035, 39.945)", x, y)
	}
	lon, lat, err := ref.PixelToLonLat(3.5, 5.5)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "lon", lon, 116.035, 1e-9)
	near(t, "lat", lat, 39.945, 1e-9)

	u, v, err := ref.CRSToPixel(116.035, 39.945)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "center u", u, 3.5, 1e-9)
	near(t, "center v", v, 5.5, 1e-9)
	u, v, err = ref.LonLatToPixel(116.035, 39.945)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "lonlat u", u, 3.5, 1e-7)
	near(t, "lonlat v", v, 5.5, 1e-7)

	// ToEPSG(3857) forward values from pyproj.
	toMerc, err := ref.ToEPSG(3857)
	if err != nil {
		t.Fatal(err)
	}
	mx, my, err := toMerc.Forward(0.5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "3857 x", mx, 12913617.529474, 1e-3)
	near(t, "3857 y", my, 4865215.719730, 1e-3)
	bu, bv, err := toMerc.Inverse(mx, my)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "inverse u", bu, 0.5, 1e-7)
	near(t, "inverse v", bv, 0.5, 1e-7)

	// Source / suggested grids.
	src, err := ref.SourceGrid(8, 8)
	if err != nil {
		t.Fatal(err)
	}
	wantSrc := proj.Grid{XMin: 116, YMax: 40, DX: 0.01, DY: 0.01, Width: 8, Height: 8}
	if src != wantSrc {
		t.Errorf("SourceGrid = %+v, want %+v", src, wantSrc)
	}
	for _, c := range [][2]float64{{0.5, 0.5}, {3.5, 5.5}, {7.5, 7.5}, {3, 5}} {
		gx, gy := src.PixelToXY(c[0], c[1])
		px, py := ref.PixelToCRS(c[0], c[1])
		if gx != px || gy != py {
			t.Errorf("SourceGrid and PixelToCRS disagree at (%v,%v): (%v,%v) vs (%v,%v)", c[0], c[1], gx, gy, px, py)
		}
	}
	dstMerc := mustCRS(t, 3857)
	sug, err := ref.SuggestedGrid(8, 8, dstMerc)
	if err != nil {
		t.Fatal(err)
	}
	wantSug, err := proj.SuggestedWarpGrid(src, ref.CRS(), dstMerc)
	if err != nil {
		t.Fatal(err)
	}
	if sug != wantSug {
		t.Errorf("SuggestedGrid = %+v, want %+v", sug, wantSug)
	}
	if sug.Width <= 0 || sug.Height <= 0 || sug.DX <= 0 || sug.DY <= 0 {
		t.Errorf("degenerate suggested grid: %+v", sug)
	}
}

func TestPixelIsPoint(t *testing.T) {
	ref := newRef(t, "pixel_is_point.tif")
	if !ref.PixelIsPoint() {
		t.Fatal("PixelIsPoint = false, want true")
	}
	// Pixel (0,0) centre is raster coordinate (0,0), i.e. lon 120, lat 30.
	if x, y := ref.PixelToCRS(0.5, 0.5); x != 120 || y != 30 {
		t.Errorf("PixelToCRS(0.5,0.5) = (%v, %v), want (120, 30)", x, y)
	}
	if x, y := ref.PixelToCRS(3.5, 5.5); math.Abs(x-120.003) > 1e-12 || math.Abs(y-29.995) > 1e-12 {
		t.Errorf("PixelToCRS(3.5,5.5) = (%v, %v), want (120.003, 29.995)", x, y)
	}
	lon, lat, err := ref.PixelToLonLat(3.5, 5.5)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "lon", lon, 120.003, 1e-9)
	near(t, "lat", lat, 29.995, 1e-9)
	u, v, err := ref.CRSToPixel(120.003, 29.995)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "u", u, 3.5, 1e-9)
	near(t, "v", v, 5.5, 1e-9)

	// The grid's outer corner sits half a cell before the first pixel centre.
	src, err := ref.SourceGrid(8, 8)
	if err != nil {
		t.Fatal(err)
	}
	want := proj.Grid{XMin: 119.9995, YMax: 30.0005, DX: 0.001, DY: 0.001, Width: 8, Height: 8}
	if src != want {
		t.Errorf("SourceGrid = %+v, want %+v", src, want)
	}
	gx, gy := src.PixelToXY(3.5, 5.5)
	px, py := ref.PixelToCRS(3.5, 5.5)
	if math.Abs(gx-px) > 1e-12 || math.Abs(gy-py) > 1e-12 {
		t.Errorf("SourceGrid.PixelToXY(3.5,5.5) = (%v,%v), PixelToCRS = (%v,%v)", gx, gy, px, py)
	}
}

func TestUTM50N(t *testing.T) {
	ref := newRef(t, "utm50n_be.tif")
	if got := ref.CRS().EPSG(); got != 32650 {
		t.Fatalf("EPSG = %d, want 32650", got)
	}
	if ref.PixelIsPoint() {
		t.Fatal("PixelIsPoint = true, want false")
	}
	// Projected pixel centres in CRS metres.
	if x, y := ref.PixelToCRS(0.5, 0.5); x != 500005 || y != 3999995 {
		t.Errorf("PixelToCRS(0.5,0.5) = (%v,%v), want (500005,3999995)", x, y)
	}
	cases := []struct {
		u, v     float64
		lon, lat float64
	}{
		{0.5, 0.5, 117.000055578578, 36.144673020174},
		{10.5, 20.5, 117.001167123437, 36.142869869005},
		{31.5, 31.5, 117.003501326241, 36.141878093258},
	}
	for _, tc := range cases {
		lon, lat, err := ref.PixelToLonLat(tc.u, tc.v)
		if err != nil {
			t.Fatalf("PixelToLonLat(%v,%v): %v", tc.u, tc.v, err)
		}
		near(t, "lon", lon, tc.lon, 1e-8)
		near(t, "lat", lat, tc.lat, 1e-8)
		// Round-trip through the inverse pixel transform.
		u, v, err := ref.LonLatToPixel(lon, lat)
		if err != nil {
			t.Fatalf("LonLatToPixel: %v", err)
		}
		near(t, "roundtrip u", u, tc.u, 1e-6)
		near(t, "roundtrip v", v, tc.v, 1e-6)
		// ToEPSG(4326) forward matches PixelToLonLat; inverse restores pixels.
		tr, err := ref.ToEPSG(4326)
		if err != nil {
			t.Fatal(err)
		}
		tx, ty, err := tr.Forward(tc.u, tc.v)
		if err != nil {
			t.Fatal(err)
		}
		near(t, "ToEPSG(4326) lon", tx, lon, 1e-12)
		near(t, "ToEPSG(4326) lat", ty, lat, 1e-12)
		iu, iv, err := tr.Inverse(tx, ty)
		if err != nil {
			t.Fatal(err)
		}
		near(t, "ToEPSG inverse u", iu, tc.u, 1e-6)
		near(t, "ToEPSG inverse v", iv, tc.v, 1e-6)
	}
	// Projected pixel coordinates round-trip exactly through the affine inverse.
	u, v, err := ref.CRSToPixel(500105, 3999795)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "CRSToPixel u", u, 10.5, 1e-9)
	near(t, "CRSToPixel v", v, 20.5, 1e-9)
}

func TestTransformMatrixRotated(t *testing.T) {
	ref := newRef(t, "transform_matrix.tif")
	if got := ref.CRS().EPSG(); got != 3857 {
		t.Fatalf("EPSG = %d, want 3857", got)
	}
	// Rotation/skew affine: pixel centres are corner coordinates + 0.5.
	lon, lat, err := ref.PixelToLonLat(0.5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "lon(0,0)", lon, 4.491585403750, 1e-8)
	near(t, "lat(0,0)", lat, 33.785241269245, 1e-8)
	lon, lat, err = ref.PixelToLonLat(3.5, 5.5)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "lon(3,5)", lon, 4.491630319515, 1e-8)
	near(t, "lat(3,5)", lat, 33.785345795246, 1e-8)
	u, v, err := ref.LonLatToPixel(lon, lat)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "roundtrip u", u, 3.5, 1e-6)
	near(t, "roundtrip v", v, 5.5, 1e-6)

	if _, err := ref.SourceGrid(8, 8); !errors.Is(err, reproject.ErrNotAxisAligned) {
		t.Errorf("SourceGrid on rotated affine error = %v, want ErrNotAxisAligned", err)
	}
	if _, err := ref.SuggestedGrid(8, 8, mustCRS(t, 4326)); !errors.Is(err, reproject.ErrNotAxisAligned) {
		t.Errorf("SuggestedGrid on rotated affine error = %v, want ErrNotAxisAligned", err)
	}
}

func TestTwoPages(t *testing.T) {
	f, _ := loadGeo(t, "two_pages.tif")
	if len(f.IFDs) != 2 {
		t.Fatalf("IFDs = %d, want 2", len(f.IFDs))
	}
	g1, err := geotiff.Parse(f.IFDs[1])
	if err != nil {
		t.Fatal(err)
	}
	ref, err := reproject.New(g1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := ref.CRS().EPSG(); got != 3857 {
		t.Fatalf("page 1 EPSG = %d, want 3857", got)
	}
	// Pixel (3,5) centre -> raster (3.5,5.5) -> model (1017.5, 1972.5) m.
	if x, y := ref.PixelToCRS(3.5, 5.5); x != 1017.5 || y != 1972.5 {
		t.Errorf("PixelToCRS(3.5,5.5) = (%v,%v), want (1017.5,1972.5)", x, y)
	}
	lon, lat, err := ref.PixelToLonLat(3.5, 5.5)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "lon", lon, 0.009140358016, 1e-8)
	near(t, "lat", lat, 0.017719268697, 1e-8)
	lon, lat, err = ref.PixelToLonLat(0.5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "lon00", lon, 0.009005610723, 1e-8)
	near(t, "lat00", lat, 0.017943847507, 1e-8)
}

func TestDEMTiledFloat32(t *testing.T) {
	ref := newRef(t, "dem_tiled_float32.tif")
	if got := ref.CRS().EPSG(); got != 32650 {
		t.Fatalf("EPSG = %d, want 32650", got)
	}
	cases := []struct {
		u, v     float64
		lon, lat float64
	}{
		{0.5, 0.5, 117.000166735545, 36.144582862809},
		{31.5, 31.5, 117.010503221596, 36.136197771115},
	}
	for _, tc := range cases {
		lon, lat, err := ref.PixelToLonLat(tc.u, tc.v)
		if err != nil {
			t.Fatalf("PixelToLonLat(%v,%v): %v", tc.u, tc.v, err)
		}
		near(t, "lon", lon, tc.lon, 1e-8)
		near(t, "lat", lat, tc.lat, 1e-8)
		tr, err := ref.ToEPSG(4326)
		if err != nil {
			t.Fatal(err)
		}
		fx, fy, err := tr.Forward(tc.u, tc.v)
		if err != nil {
			t.Fatal(err)
		}
		near(t, "forward lon", fx, lon, 1e-12)
		near(t, "forward lat", fy, lat, 1e-12)
		iu, iv, err := tr.Inverse(fx, fy)
		if err != nil {
			t.Fatal(err)
		}
		near(t, "inverse u", iu, tc.u, 1e-6)
		near(t, "inverse v", iv, tc.v, 1e-6)
	}
	// 32x32 tiles of 30 m starting at (500000, 4000000).
	src, err := ref.SourceGrid(32, 32)
	if err != nil {
		t.Fatal(err)
	}
	want := proj.Grid{XMin: 500000, YMax: 4000000, DX: 30, DY: 30, Width: 32, Height: 32}
	if src != want {
		t.Errorf("SourceGrid = %+v, want %+v", src, want)
	}
	dst := mustCRS(t, 3857)
	sug, err := ref.SuggestedGrid(32, 32, dst)
	if err != nil {
		t.Fatal(err)
	}
	wantSug, err := proj.SuggestedWarpGrid(src, ref.CRS(), dst)
	if err != nil {
		t.Fatal(err)
	}
	if sug != wantSug {
		t.Errorf("SuggestedGrid = %+v, want %+v", sug, wantSug)
	}
	if sug.Width <= 0 || sug.Height <= 0 {
		t.Errorf("invalid suggested grid: %+v", sug)
	}
}

func TestExplicitCRSOverride(t *testing.T) {
	// A projected CRS whose EPSG code simple-proj does not know: automatic
	// resolution must fail loudly, while an explicit CRS makes it work.
	g := &geotiff.GeoInfo{
		PixelScale: []float64{10, 10, 0},
		Tiepoints:  []float64{0, 0, 0, 500000, 4000000, 0},
		Keys: []geotiff.GeoKey{
			{ID: geotiff.KeyProjectedCS, Location: 0, Count: 1, Value: 4547},
		},
	}
	if _, err := reproject.New(g, nil); !errors.Is(err, reproject.ErrUnsupportedCRS) {
		t.Fatalf("New(auto) error = %v, want ErrUnsupportedCRS", err)
	}
	if _, err := reproject.CRSFromGeoInfo(g); !errors.Is(err, reproject.ErrUnsupportedCRS) {
		t.Fatalf("CRSFromGeoInfo error = %v, want ErrUnsupportedCRS", err)
	}
	crs, err := reproject.CRSFromDefinition("+proj=utm +zone=50 +ellps=WGS84 +units=m")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := reproject.New(g, crs)
	if err != nil {
		t.Fatalf("New(explicit): %v", err)
	}
	lon, lat, err := ref.PixelToLonLat(0.5, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	// Same projection as EPSG:32650, so the pyproj UTM 50N reference applies.
	near(t, "override lon", lon, 117.000055578578, 1e-8)
	near(t, "override lat", lat, 36.144673020174, 1e-8)

	// A GeoInfo without any CRS keys also works with an explicit CRS.
	g2 := &geotiff.GeoInfo{
		PixelScale: []float64{0.01, 0.01, 0},
		Tiepoints:  []float64{0, 0, 0, 116, 40, 0},
	}
	ref2, err := reproject.New(g2, mustCRS(t, 4326))
	if err != nil {
		t.Fatalf("New(no keys, explicit): %v", err)
	}
	if x, y, err := ref2.PixelToLonLat(0.5, 0.5); err != nil || x != 116.005 || y != 39.995 {
		t.Errorf("explicit 4326 PixelToLonLat = (%v,%v,%v), want (116.005,39.995,nil)", x, y, err)
	}
}

func TestErrors(t *testing.T) {
	if _, err := reproject.New(nil, mustCRS(t, 4326)); err == nil {
		t.Error("New(nil) succeeded")
	}
	ref := newRef(t, "wgs84_area.tif")
	if _, err := ref.To(nil); err == nil {
		t.Error("To(nil) succeeded")
	}
	if _, err := ref.SuggestedGrid(8, 8, nil); err == nil {
		t.Error("SuggestedGrid(nil) succeeded")
	}
	if _, err := ref.ToEPSG(4547); !errors.Is(err, reproject.ErrUnsupportedCRS) {
		t.Error("ToEPSG(4547) should wrap ErrUnsupportedCRS")
	}
	if _, err := ref.SourceGrid(0, 8); err == nil {
		t.Error("SourceGrid(0,8) succeeded")
	}

	// No transform: geotiff.ErrNoTransform passes through; no CRS keys with a
	// transform also fails loudly.
	if _, err := reproject.New(&geotiff.GeoInfo{}, mustCRS(t, 4326)); !errors.Is(err, geotiff.ErrNoTransform) {
		t.Errorf("New(no transform) error = %v, want ErrNoTransform", err)
	}
	_, plain := loadGeo(t, "plain.tif")
	if _, err := reproject.New(plain, nil); !errors.Is(err, geotiff.ErrNoTransform) {
		t.Errorf("New(plain.tif) error = %v, want ErrNoTransform", err)
	}
	_, tie := loadGeo(t, "tiepoint_offset.tif")
	if _, err := reproject.New(tie, nil); !errors.Is(err, reproject.ErrUnsupportedCRS) {
		t.Errorf("New(tiepoint_offset.tif) error = %v, want ErrUnsupportedCRS", err)
	}

	// Singular affine: pixel->CRS still maps to (0,0), but the inverse path
	// reports geotiff.ErrSingular instead of dividing by zero.
	sing := &geotiff.GeoInfo{
		Transformation: make([]float64, 16),
		Keys: []geotiff.GeoKey{
			{ID: geotiff.KeyProjectedCS, Location: 0, Count: 1, Value: 3857},
		},
	}
	sref, err := reproject.New(sing, nil)
	if err != nil {
		t.Fatalf("New(singular): %v", err)
	}
	if _, _, err := sref.CRSToPixel(0, 0); !errors.Is(err, geotiff.ErrSingular) {
		t.Errorf("singular CRSToPixel error = %v, want ErrSingular", err)
	}
	if _, _, err := sref.LonLatToPixel(0, 0); !errors.Is(err, geotiff.ErrSingular) {
		t.Errorf("singular LonLatToPixel error = %v, want ErrSingular", err)
	}
}

func TestGeoRefConcurrent(t *testing.T) {
	ref := newRef(t, "utm50n_be.tif")
	tr, err := ref.ToEPSG(4326)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 8)
	for g := 0; g < 8; g++ {
		go func() {
			for i := 0; i < 100; i++ {
				u, v := 0.5+float64(i%30), 0.5+float64(i%30)
				lon, lat, err := ref.PixelToLonLat(u, v)
				if err != nil {
					done <- err
					return
				}
				bu, bv, err := ref.LonLatToPixel(lon, lat)
				if err != nil {
					done <- err
					return
				}
				if math.Abs(bu-u) > 1e-6 || math.Abs(bv-v) > 1e-6 {
					done <- errors.New("round-trip drifted")
					return
				}
				if _, _, err := tr.Forward(u, v); err != nil {
					done <- err
					return
				}
			}
			done <- nil
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Fatalf("concurrent use: %v", err)
		}
	}
}
