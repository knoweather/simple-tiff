package geotiff_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/knoweather/simple-tiff/geotiff"
)

func TestKeyConstants(t *testing.T) {
	// Guard the numeric IDs independently of the name table.
	ids := []struct {
		got  geotiff.KeyID
		want uint16
		name string
	}{
		{geotiff.KeyModelType, 1024, "KeyModelType"},
		{geotiff.KeyRasterType, 1025, "KeyRasterType"},
		{geotiff.KeyCitation, 1026, "KeyCitation"},
		{geotiff.KeyGeographicType, 2048, "KeyGeographicType"},
		{geotiff.KeyGeogCitation, 2049, "KeyGeogCitation"},
		{geotiff.KeyGeogSemiMajorAxis, 2057, "KeyGeogSemiMajorAxis"},
		{geotiff.KeyGeogInvFlattening, 2059, "KeyGeogInvFlattening"},
		{geotiff.KeyGeogAngularUnits, 2054, "KeyGeogAngularUnits"},
		{geotiff.KeyProjectedCS, 3072, "KeyProjectedCS"},
		{geotiff.KeyProjectedCitation, 3073, "KeyProjectedCitation"},
		{geotiff.KeyProjection, 3074, "KeyProjection"},
		{geotiff.KeyCoordTrans, 3075, "KeyCoordTrans"},
		{geotiff.KeyProjLinearUnits, 3076, "KeyProjLinearUnits"},
		{geotiff.KeyProjStdParallel1, 3078, "KeyProjStdParallel1"},
		{geotiff.KeyProjFalseEasting, 3082, "KeyProjFalseEasting"},
		{geotiff.KeyProjFalseNorthing, 3083, "KeyProjFalseNorthing"},
		{geotiff.KeyProjScaleAtNatOrigin, 3092, "KeyProjScaleAtNatOrigin"},
		{geotiff.KeyProjStraightVertPoleLong, 3095, "KeyProjStraightVertPoleLong"},
		{geotiff.KeyProjRectifiedGridAngle, 3096, "KeyProjRectifiedGridAngle"},
		{geotiff.KeyVerticalCS, 4096, "KeyVerticalCS"},
		{geotiff.KeyVerticalCitation, 4097, "KeyVerticalCitation"},
		{geotiff.KeyVerticalDatum, 4098, "KeyVerticalDatum"},
		{geotiff.KeyVerticalUnits, 4099, "KeyVerticalUnits"},
		{geotiff.KeyCoordinateEpoch, 5120, "KeyCoordinateEpoch"},
	}
	for _, tc := range ids {
		if uint16(tc.got) != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
	if geotiff.KvUndefined != 0 || geotiff.KvUserDefined != 32767 {
		t.Errorf("KvUndefined/KvUserDefined = %d/%d, want 0/32767", geotiff.KvUndefined, geotiff.KvUserDefined)
	}
	if geotiff.ModelTypeProjected != 1 || geotiff.ModelTypeGeographic != 2 || geotiff.ModelTypeGeocentric != 3 {
		t.Error("ModelType values are not 1, 2, 3")
	}
	if geotiff.RasterPixelIsArea != 1 || geotiff.RasterPixelIsPoint != 2 {
		t.Error("RasterType values are not 1, 2")
	}
}

func TestKeyName(t *testing.T) {
	want := map[geotiff.KeyID]string{
		1024: "GTModelTypeGeoKey",
		1025: "GTRasterTypeGeoKey",
		1026: "GTCitationGeoKey",
		2048: "GeographicTypeGeoKey",
		2049: "GeogCitationGeoKey",
		2050: "GeogGeodeticDatumGeoKey",
		2051: "GeogPrimeMeridianGeoKey",
		2052: "GeogLinearUnitsGeoKey",
		2053: "GeogLinearUnitSizeGeoKey",
		2054: "GeogAngularUnitsGeoKey",
		2055: "GeogAngularUnitSizeGeoKey",
		2056: "GeogEllipsoidGeoKey",
		2057: "GeogSemiMajorAxisGeoKey",
		2058: "GeogSemiMinorAxisGeoKey",
		2059: "GeogInvFlatteningGeoKey",
		2060: "GeogAzimuthUnitsGeoKey",
		2061: "GeogPrimeMeridianLongGeoKey",
		2062: "GeogTOWGS84GeoKey",
		3072: "ProjectedCSTypeGeoKey",
		3073: "PCSCitationGeoKey",
		3074: "ProjectionGeoKey",
		3075: "ProjCoordTransGeoKey",
		3076: "ProjLinearUnitsGeoKey",
		3077: "ProjLinearUnitSizeGeoKey",
		3078: "ProjStdParallel1GeoKey",
		3079: "ProjStdParallel2GeoKey",
		3080: "ProjNatOriginLongGeoKey",
		3081: "ProjNatOriginLatGeoKey",
		3082: "ProjFalseEastingGeoKey",
		3083: "ProjFalseNorthingGeoKey",
		3084: "ProjFalseOriginLongGeoKey",
		3085: "ProjFalseOriginLatGeoKey",
		3086: "ProjFalseOriginEastingGeoKey",
		3087: "ProjFalseOriginNorthingGeoKey",
		3088: "ProjCenterLongGeoKey",
		3089: "ProjCenterLatGeoKey",
		3090: "ProjCenterEastingGeoKey",
		3091: "ProjCenterNorthingGeoKey",
		3092: "ProjScaleAtNatOriginGeoKey",
		3093: "ProjScaleAtCenterGeoKey",
		3094: "ProjAzimuthAngleGeoKey",
		3095: "ProjStraightVertPoleLongGeoKey",
		3096: "ProjRectifiedGridAngleGeoKey",
		4096: "VerticalCSTypeGeoKey",
		4097: "VerticalCitationGeoKey",
		4098: "VerticalDatumGeoKey",
		4099: "VerticalUnitsGeoKey",
		5120: "CoordinateEpochGeoKey",
	}
	for id, name := range want {
		if got := geotiff.KeyName(id); got != name {
			t.Errorf("KeyName(%d) = %q, want %q", id, got, name)
		}
	}
	for _, id := range []geotiff.KeyID{0, 1, 1023, 1027, 2047, 2063, 3071, 3097, 4095, 4100, 5119, 5121, 32767, 32768, 65000, 65535} {
		if got, want := geotiff.KeyName(id), "Key"+strconv.Itoa(int(id)); got != want {
			t.Errorf("KeyName(%d) = %q, want %q", id, got, want)
		}
	}
}

func TestKeyValueName(t *testing.T) {
	cases := []struct {
		id   geotiff.KeyID
		v    uint16
		want string
	}{
		{geotiff.KeyModelType, 1, "Projected"},
		{geotiff.KeyModelType, 2, "Geographic"},
		{geotiff.KeyModelType, 3, "Geocentric"},
		{geotiff.KeyModelType, 0, ""},
		{geotiff.KeyModelType, 4, ""},
		{geotiff.KeyModelType, 32767, ""},

		{geotiff.KeyRasterType, 1, "PixelIsArea"},
		{geotiff.KeyRasterType, 2, "PixelIsPoint"},
		{geotiff.KeyRasterType, 0, ""},
		{geotiff.KeyRasterType, 3, ""},

		{geotiff.KeyCoordTrans, 1, "TransverseMercator"},
		{geotiff.KeyCoordTrans, 2, "TransvMercator_Modified_Alaska"},
		{geotiff.KeyCoordTrans, 7, "Mercator"},
		{geotiff.KeyCoordTrans, 8, "LambertConfConic_2SP"},
		{geotiff.KeyCoordTrans, 11, "AlbersEqualArea"},
		{geotiff.KeyCoordTrans, 15, "PolarStereographic"},
		{geotiff.KeyCoordTrans, 17, "Equirectangular"},
		{geotiff.KeyCoordTrans, 26, "NewZealandMapGrid"},
		{geotiff.KeyCoordTrans, 27, "TransvMercator_SouthOriented"},
		{geotiff.KeyCoordTrans, 28, ""}, // reserved in GeoTIFF 1.1
		{geotiff.KeyCoordTrans, 9815, ""},
		{geotiff.KeyCoordTrans, 0, ""},

		{geotiff.KeyGeogLinearUnits, 9001, "Meter"},
		{geotiff.KeyProjLinearUnits, 9002, "Foot"},
		{geotiff.KeyVerticalUnits, 9003, "US Survey Foot"},
		{geotiff.KeyProjLinearUnits, 9030, "Nautical Mile"},
		{geotiff.KeyProjLinearUnits, 9036, "Kilometer"},
		{geotiff.KeyProjLinearUnits, 9004, ""},
		{geotiff.KeyGeogAngularUnits, 9101, "Radian"},
		{geotiff.KeyGeogAngularUnits, 9102, "Degree"},
		{geotiff.KeyGeogAzimuthUnits, 9103, "ArcMinute"},
		{geotiff.KeyGeogAngularUnits, 9104, "ArcSecond"},
		{geotiff.KeyGeogAngularUnits, 9105, "Grad"},
		{geotiff.KeyGeogAngularUnits, 9106, "Gon"},
		{geotiff.KeyGeogAngularUnits, 9107, "DMS"},
		{geotiff.KeyGeogAngularUnits, 9108, "DMS Hemisphere"},
		{geotiff.KeyGeogAngularUnits, 9109, ""},

		{geotiff.KeyProjectedCS, 32650, "WGS 84 / UTM zone 50N"},
		{geotiff.KeyProjectedCS, 3857, "WGS 84 / Pseudo-Mercator"},
		{geotiff.KeyProjectedCS, 32767, ""},
		{geotiff.KeyProjectedCS, 0, ""},
		{geotiff.KeyProjectedCS, 1000, ""},
		{geotiff.KeyGeographicType, 4326, "WGS 84"},
		{geotiff.KeyGeographicType, 4490, "CGCS2000"},

		{geotiff.KeyCitation, 1, ""},
		{geotiff.KeyGeogSemiMajorAxis, 1, ""},
		{65000, 1, ""},
	}
	for _, tc := range cases {
		if got := geotiff.KeyValueName(tc.id, tc.v); got != tc.want {
			t.Errorf("KeyValueName(%d, %d) = %q, want %q", tc.id, tc.v, got, tc.want)
		}
	}
}

func inlineKey(id geotiff.KeyID, v uint16) geotiff.GeoKey {
	return geotiff.GeoKey{ID: id, Name: geotiff.KeyName(id), Location: 0, Count: 1, Value: v}
}

func TestCRSDescription(t *testing.T) {
	cases := []struct {
		name string
		keys []geotiff.GeoKey
		code int
		ok   bool
		desc string
	}{
		{"no keys", nil, 0, false, ""},
		{"geographic WGS 84", []geotiff.GeoKey{inlineKey(geotiff.KeyGeographicType, 4326)}, 4326, true, "EPSG:4326 WGS 84"},
		{"geographic CGCS2000", []geotiff.GeoKey{inlineKey(geotiff.KeyGeographicType, 4490)}, 4490, true, "EPSG:4490 CGCS2000"},
		{"projected UTM 50N", []geotiff.GeoKey{inlineKey(geotiff.KeyProjectedCS, 32650)}, 32650, true, "EPSG:32650 WGS 84 / UTM zone 50N"},
		{"projected UTM 55S", []geotiff.GeoKey{inlineKey(geotiff.KeyProjectedCS, 32755)}, 32755, true, "EPSG:32755 WGS 84 / UTM zone 55S"},
		{"projected Pseudo-Mercator", []geotiff.GeoKey{inlineKey(geotiff.KeyProjectedCS, 3857)}, 3857, true, "EPSG:3857 WGS 84 / Pseudo-Mercator"},
		{"projected wins over geographic", []geotiff.GeoKey{
			inlineKey(geotiff.KeyGeographicType, 4326),
			inlineKey(geotiff.KeyProjectedCS, 32650),
		}, 32650, true, "EPSG:32650 WGS 84 / UTM zone 50N"},
		{"user-defined projected is not the base geographic CRS", []geotiff.GeoKey{
			inlineKey(geotiff.KeyProjectedCS, 32767),
			inlineKey(geotiff.KeyGeographicType, 4326),
		}, 0, false, ""},
		{"projected model ignores base geographic CRS", []geotiff.GeoKey{
			inlineKey(geotiff.KeyModelType, 1),
			inlineKey(geotiff.KeyProjectedCS, 32767),
			inlineKey(geotiff.KeyGeographicType, 4326),
		}, 0, false, ""},
		{"projected model without projected code", []geotiff.GeoKey{
			inlineKey(geotiff.KeyModelType, 1),
			inlineKey(geotiff.KeyGeographicType, 4326),
		}, 0, false, ""},
		{"geographic model ignores stray projected code", []geotiff.GeoKey{
			inlineKey(geotiff.KeyModelType, 2),
			inlineKey(geotiff.KeyProjectedCS, 32650),
			inlineKey(geotiff.KeyGeographicType, 4326),
		}, 4326, true, "EPSG:4326 WGS 84"},
		{"geocentric model uses geodetic CRS code", []geotiff.GeoKey{
			inlineKey(geotiff.KeyModelType, 3),
			inlineKey(geotiff.KeyGeographicType, 4978),
		}, 4978, true, "EPSG:4978"},
		{"user-defined geographic only", []geotiff.GeoKey{inlineKey(geotiff.KeyGeographicType, 32767)}, 0, false, ""},
		{"user-defined projected only", []geotiff.GeoKey{inlineKey(geotiff.KeyProjectedCS, 32767)}, 0, false, ""},
		{"undefined codes", []geotiff.GeoKey{
			inlineKey(geotiff.KeyProjectedCS, 0),
			inlineKey(geotiff.KeyGeographicType, 0),
		}, 0, false, ""},
		{"private projected code", []geotiff.GeoKey{inlineKey(geotiff.KeyProjectedCS, 40000)}, 0, false, ""},
		{"unknown EPSG code has no name", []geotiff.GeoKey{inlineKey(geotiff.KeyProjectedCS, 12345)}, 12345, true, "EPSG:12345"},
		{"non-inline CRS key ignored", []geotiff.GeoKey{
			{ID: geotiff.KeyProjectedCS, Location: 34736, Count: 1, Doubles: []float64{32650}},
		}, 0, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := &geotiff.GeoInfo{Keys: tc.keys}
			code, ok := g.EPSGCode()
			if code != tc.code || ok != tc.ok {
				t.Errorf("EPSGCode() = %d, %v; want %d, %v", code, ok, tc.code, tc.ok)
			}
			if got := g.CRSDescription(); got != tc.desc {
				t.Errorf("CRSDescription() = %q, want %q", got, tc.desc)
			}
		})
	}
}

func TestCRSTable(t *testing.T) {
	// Spot-check the built-in CRS names through CRSDescription.
	want := map[uint16]string{
		4326:  "EPSG:4326 WGS 84",
		4490:  "EPSG:4490 CGCS2000",
		4269:  "EPSG:4269 NAD83",
		4267:  "EPSG:4267 NAD27",
		3857:  "EPSG:3857 WGS 84 / Pseudo-Mercator",
		4283:  "EPSG:4283 GDA94",
		4612:  "EPSG:4612 JGD2000",
		32601: "EPSG:32601 WGS 84 / UTM zone 1N",
		32660: "EPSG:32660 WGS 84 / UTM zone 60N",
		32701: "EPSG:32701 WGS 84 / UTM zone 1S",
		32760: "EPSG:32760 WGS 84 / UTM zone 60S",
	}
	for code, desc := range want {
		g := &geotiff.GeoInfo{Keys: []geotiff.GeoKey{inlineKey(geotiff.KeyGeographicType, code)}}
		if got := g.CRSDescription(); got != desc {
			t.Errorf("CRSDescription(%d) = %q, want %q", code, got, desc)
		}
	}
}

func TestGeoInfoLookup(t *testing.T) {
	empty := &geotiff.GeoInfo{}
	if k, ok := empty.Key(geotiff.KeyModelType); ok || k.ID != 0 || k.Name != "" || k.Value != 0 {
		t.Errorf("Key on empty GeoInfo = %+v, %v; want zero, false", k, ok)
	}
	if v, ok := empty.Short(geotiff.KeyModelType); ok || v != 0 {
		t.Errorf("Short on empty GeoInfo = %d, %v; want 0, false", v, ok)
	}
	if v, ok := empty.Float(geotiff.KeyGeogSemiMajorAxis); ok || v != 0 {
		t.Errorf("Float on empty GeoInfo = %v, %v; want 0, false", v, ok)
	}
	if s, ok := empty.Text(geotiff.KeyCitation); ok || s != "" {
		t.Errorf("Text on empty GeoInfo = %q, %v; want empty, false", s, ok)
	}

	// A present key accessed through the wrong accessor reports false.
	g := &geotiff.GeoInfo{Keys: []geotiff.GeoKey{
		{ID: geotiff.KeyCitation, Name: "GTCitationGeoKey", Location: 34737, Count: 6, Text: "WGS 84"},
		inlineKey(geotiff.KeyModelType, 2),
	}}
	if v, ok := g.Float(geotiff.KeyCitation); ok || v != 0 {
		t.Errorf("Float(ASCII key) = %v, %v; want 0, false", v, ok)
	}
	if s, ok := g.Text(geotiff.KeyModelType); ok || s != "" {
		t.Errorf("Text(inline SHORT key) = %q, %v; want empty, false", s, ok)
	}
	if v, ok := g.Float(geotiff.KeyModelType); !ok || v != 2 {
		t.Errorf("Float(inline SHORT key) = %v, %v; want 2, true", v, ok)
	}
	if s, ok := g.Text(geotiff.KeyCitation); !ok || s != "WGS 84" {
		t.Errorf("Text(ASCII key) = %q, %v; want %q, true", s, ok, "WGS 84")
	}
	if _, ok := g.Float(geotiff.KeyGeogSemiMajorAxis); ok {
		t.Error("Float on missing key reported ok")
	}
}

func TestNodataValue(t *testing.T) {
	cases := []struct {
		raw  string
		want float64
		ok   bool
		nan  bool
	}{
		{"-9999", -9999, true, false},
		{"  -9999 \r\n", -9999, true, false},
		{"\t-9999\x00", -9999, true, false},
		{"1.5e3", 1500, true, false},
		{"-1.5", -1.5, true, false},
		{"+2.5", 2.5, true, false},
		{"-3.4028234663852886e+38", -3.4028234663852886e38, true, false},
		{"+nan", 0, true, true},
		{"nan\x00", 0, true, true},
		{"nan", 0, true, true},
		{"NaN", 0, true, true},
		{"-NAN", 0, true, true},
		{"", 0, false, false},
		{"   ", 0, false, false},
		{"nodata", 0, false, false},
		{"-9999 meters", 0, false, false},
	}
	for _, tc := range cases {
		g := &geotiff.GeoInfo{Nodata: tc.raw}
		v, ok := g.NodataValue()
		if ok != tc.ok {
			t.Errorf("NodataValue(%q) ok = %v, want %v", tc.raw, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if tc.nan {
			if !math.IsNaN(v) {
				t.Errorf("NodataValue(%q) = %v, want NaN", tc.raw, v)
			}
		} else if v != tc.want {
			t.Errorf("NodataValue(%q) = %v, want %v", tc.raw, v, tc.want)
		}
	}
}

func TestPixelSemantics(t *testing.T) {
	cases := []struct {
		name  string
		keys  []geotiff.GeoKey
		point bool
		area  bool
	}{
		{"no key defaults to area", nil, false, true},
		{"PixelIsArea", []geotiff.GeoKey{inlineKey(geotiff.KeyRasterType, 1)}, false, true},
		{"PixelIsPoint", []geotiff.GeoKey{inlineKey(geotiff.KeyRasterType, 2)}, true, false},
		{"undefined falls back to area", []geotiff.GeoKey{inlineKey(geotiff.KeyRasterType, 0)}, false, true},
		{"reserved value falls back to area", []geotiff.GeoKey{inlineKey(geotiff.KeyRasterType, 3)}, false, true},
		{"user-defined falls back to area", []geotiff.GeoKey{inlineKey(geotiff.KeyRasterType, 32767)}, false, true},
		{"non-inline key ignored", []geotiff.GeoKey{
			{ID: geotiff.KeyRasterType, Location: 34736, Count: 1, Doubles: []float64{2}},
		}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := &geotiff.GeoInfo{Keys: tc.keys}
			if g.PixelIsPoint() != tc.point {
				t.Errorf("PixelIsPoint() = %v, want %v", g.PixelIsPoint(), tc.point)
			}
			if g.PixelIsArea() != tc.area {
				t.Errorf("PixelIsArea() = %v, want %v", g.PixelIsArea(), tc.area)
			}
			i, j := g.PixelCenter(3, 5)
			wantI, wantJ := 3.5, 5.5
			if tc.point {
				wantI, wantJ = 3, 5
			}
			if i != wantI || j != wantJ {
				t.Errorf("PixelCenter(3,5) = (%v, %v), want (%v, %v)", i, j, wantI, wantJ)
			}
			// Negative coordinates keep the same half-cell offset.
			i, j = g.PixelCenter(-1, -2)
			wantI, wantJ = -0.5, -1.5
			if tc.point {
				wantI, wantJ = -1, -2
			}
			if i != wantI || j != wantJ {
				t.Errorf("PixelCenter(-1,-2) = (%v, %v), want (%v, %v)", i, j, wantI, wantJ)
			}
		})
	}
}
