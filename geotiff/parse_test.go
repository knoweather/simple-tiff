package geotiff_test

import (
	"errors"
	"testing"

	tiff "github.com/knoweather/simple-tiff"
	"github.com/knoweather/simple-tiff/geotiff"
)

// Synthetic IFD helpers: malformed or unusual tag combinations that are
// tedious to produce with a TIFF writer are assembled directly.

func shorts(t *testing.T, tag uint16, vals ...uint64) tiff.Entry {
	t.Helper()
	e, err := tiff.NewUintEntry(tag, tiff.TypeShort, vals...)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func longs(t *testing.T, tag uint16, vals ...uint64) tiff.Entry {
	t.Helper()
	e, err := tiff.NewUintEntry(tag, tiff.TypeLong, vals...)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func doubles(t *testing.T, tag uint16, vals ...float64) tiff.Entry {
	t.Helper()
	e, err := tiff.NewFloatEntry(tag, tiff.TypeDouble, vals...)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func ifdWith(t *testing.T, entries ...tiff.Entry) *tiff.IFD {
	t.Helper()
	f := tiff.NewFile(tiff.LittleEndian, false)
	ifd := f.NewIFD()
	for _, e := range entries {
		if err := ifd.SetEntry(e); err != nil {
			t.Fatalf("SetEntry(tag %d): %v", e.Tag, err)
		}
	}
	return ifd
}

func TestParseNoIFD(t *testing.T) {
	if g, err := geotiff.Parse(nil); !errors.Is(err, geotiff.ErrNoIFD) || g != nil {
		t.Errorf("Parse(nil) = %v, %v; want nil, ErrNoIFD", g, err)
	}
	if g, err := geotiff.FromFile(nil); !errors.Is(err, geotiff.ErrNoIFD) || g != nil {
		t.Errorf("FromFile(nil) = %v, %v; want nil, ErrNoIFD", g, err)
	}
	if g, err := geotiff.FromFile(&tiff.File{}); !errors.Is(err, geotiff.ErrNoIFD) || g != nil {
		t.Errorf("FromFile(empty File) = %v, %v; want nil, ErrNoIFD", g, err)
	}
	// A file constructed in memory works the same as a parsed one.
	f := tiff.NewFile(tiff.LittleEndian, false)
	ifd := f.NewIFD()
	if err := ifd.SetEntry(doubles(t, tiff.TagModelPixelScale, 2, 4, 0)); err != nil {
		t.Fatal(err)
	}
	g, err := geotiff.FromFile(f)
	if err != nil {
		t.Fatalf("FromFile(in-memory): %v", err)
	}
	checkFloats(t, "PixelScale", g.PixelScale, []float64{2, 4, 0}, 0)
}

func TestParseCorruptSynthetic(t *testing.T) {
	dir := func(vals ...uint64) tiff.Entry { return shorts(t, tiff.TagGeoKeyDirectory, vals...) }
	cases := []struct {
		name    string
		entries []tiff.Entry
	}{
		{"directory of 3 words", []tiff.Entry{dir(1, 1, 0)}},
		{"directory with zero count", []tiff.Entry{{Tag: tiff.TagGeoKeyDirectory, Type: tiff.TypeShort}}},
		{"directory of ASCII", []tiff.Entry{tiff.NewStringEntry(tiff.TagGeoKeyDirectory, "not a directory")}},
		{"directory LONG value over 16 bits", []tiff.Entry{longs(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 1, 1024, 0, 1, 70000)}},
		{"directory key id over 16 bits", []tiff.Entry{longs(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 1, 70000, 0, 1, 2)}},
		{"65535 keys claimed", []tiff.Entry{dir(1, 1, 0, 65535, 1024, 0, 1, 2)}},
		{"one key short", []tiff.Entry{dir(1, 1, 0, 2, 1024, 0, 1, 2)}},
		{"double index out of range", []tiff.Entry{
			dir(1, 1, 0, 1, 2057, 34736, 1, 2),
			doubles(t, tiff.TagGeoDoubleParams, 6378137.0, 298.257223563),
		}},
		{"double slice overflow", []tiff.Entry{
			dir(1, 1, 0, 1, 2062, 34736, 65535, 65535),
			doubles(t, tiff.TagGeoDoubleParams, 1.0),
		}},
		{"double key without GeoDoubleParams", []tiff.Entry{dir(1, 1, 0, 1, 2057, 34736, 1, 0)}},
		{"ascii index out of range", []tiff.Entry{
			dir(1, 1, 0, 1, 1026, 34737, 20, 0),
			tiff.NewStringEntry(tiff.TagGeoAsciiParams, "WGS 84|"),
		}},
		{"ascii slice overflow", []tiff.Entry{
			dir(1, 1, 0, 1, 1026, 34737, 65535, 65535),
			tiff.NewStringEntry(tiff.TagGeoAsciiParams, "WGS 84|"),
		}},
		{"ascii key without GeoAsciiParams", []tiff.Entry{dir(1, 1, 0, 1, 1026, 34737, 1, 0)}},
		{"GeoDoubleParams of ASCII", []tiff.Entry{tiff.NewStringEntry(tiff.TagGeoDoubleParams, "1.0")}},
		{"GeoAsciiParams of SHORT", []tiff.Entry{shorts(t, tiff.TagGeoAsciiParams, 65, 66)}},
		{"ModelPixelScale of ASCII", []tiff.Entry{tiff.NewStringEntry(tiff.TagModelPixelScale, "10 10")}},
		{"ModelTiepoint of ASCII", []tiff.Entry{tiff.NewStringEntry(tiff.TagModelTiepoint, "0 0 0 1 2 3")}},
		{"ModelTransformation of ASCII", []tiff.Entry{tiff.NewStringEntry(tiff.TagModelTransformation, "1")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, err := geotiff.Parse(ifdWith(t, tc.entries...))
			if !errors.Is(err, tiff.ErrCorrupt) {
				t.Errorf("Parse error = %v, want tiff.ErrCorrupt", err)
			}
			if g != nil {
				t.Errorf("Parse returned %+v, want nil GeoInfo", g)
			}
		})
	}
}

// TestParseTolerant covers inputs that deviate from the standard but that
// libgeotiff-style readers accept.
func TestParseTolerant(t *testing.T) {
	t.Run("zero keys", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t, shorts(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 0)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if g.Version != 1 || g.KeyRevision != 1 || g.MinorRevision != 0 || len(g.Keys) != 0 {
			t.Errorf("GeoInfo = %+v, want version 1.1.0 and no keys", g)
		}
	})

	t.Run("surplus trailing words ignored", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t, shorts(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 1, 1024, 0, 1, 2, 9, 9, 9)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(g.Keys) != 1 {
			t.Fatalf("len(Keys) = %d, want 1", len(g.Keys))
		}
		if v, ok := g.Short(geotiff.KeyModelType); !ok || v != 2 {
			t.Errorf("Short(KeyModelType) = %d, %v; want 2, true", v, ok)
		}
	})

	t.Run("inline count zero or two", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t, shorts(t, tiff.TagGeoKeyDirectory,
			1, 1, 0, 3,
			1024, 0, 2, 2, // Count 2 with an inline value
			1025, 0, 0, 0, // Count 0 with an inline value
			1026, 0, 1, 1)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(g.Keys) != 3 {
			t.Fatalf("len(Keys) = %d, want 3", len(g.Keys))
		}
		if k := g.Keys[0]; k.Count != 2 || k.Value != 2 {
			t.Errorf("inline Count=2 key = %+v", k)
		}
		if k := g.Keys[1]; k.Count != 0 || k.Value != 0 {
			t.Errorf("inline Count=0 key = %+v", k)
		}
		if v, ok := g.Short(geotiff.KeyModelType); !ok || v != 2 {
			t.Errorf("Short(KeyModelType) = %d, %v; want 2, true", v, ok)
		}
		// Missing/invalid raster type falls back to PixelIsArea.
		if !g.PixelIsArea() || g.PixelIsPoint() {
			t.Error("RasterType 0 should behave as PixelIsArea")
		}
	})

	t.Run("duplicate keys first wins", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t, shorts(t, tiff.TagGeoKeyDirectory,
			1, 1, 0, 2,
			1024, 0, 1, 2,
			1024, 0, 1, 1)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(g.Keys) != 2 {
			t.Fatalf("len(Keys) = %d, want 2", len(g.Keys))
		}
		if v, ok := g.Short(geotiff.KeyModelType); !ok || v != 2 {
			t.Errorf("Short(KeyModelType) = %d, %v; want first entry (2), true", v, ok)
		}
	})

	t.Run("LONG-typed directory accepted", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t, longs(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 1, 1024, 0, 1, 2)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if v, ok := g.Short(geotiff.KeyModelType); !ok || v != 2 {
			t.Errorf("Short(KeyModelType) = %d, %v; want 2, true", v, ok)
		}
	})

	t.Run("multi-double key", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t,
			shorts(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 1, 2062, 34736, 2, 1),
			doubles(t, tiff.TagGeoDoubleParams, 1.5, 2.5, 3.5)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		k, ok := g.Key(geotiff.KeyGeogTOWGS84)
		if !ok {
			t.Fatal("Key(KeyGeogTOWGS84) not found")
		}
		if k.Name != "GeogTOWGS84GeoKey" || k.Location != 34736 || k.Count != 2 || k.Value != 1 {
			t.Errorf("key = %+v", k)
		}
		checkFloats(t, "Doubles", k.Doubles, []float64{2.5, 3.5}, 0)
		if v, ok := g.Float(geotiff.KeyGeogTOWGS84); !ok || v != 2.5 {
			t.Errorf("Float(KeyGeogTOWGS84) = %v, %v; want 2.5, true", v, ok)
		}
	})

	t.Run("ASCII strings split on pipe", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t,
			shorts(t, tiff.TagGeoKeyDirectory,
				1, 1, 0, 4,
				1026, 34737, 6, 0,
				2049, 34737, 6, 6,
				2054, 34737, 0, 0,
				2048, 34738, 2, 5), // reserved location, kept verbatim
			tiff.NewStringEntry(tiff.TagGeoAsciiParams, "first|second")))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if s, ok := g.Text(geotiff.KeyCitation); !ok || s != "first" {
			t.Errorf("Text(KeyCitation) = %q, %v; want %q, true", s, ok, "first")
		}
		if s, ok := g.Text(geotiff.KeyGeogCitation); !ok || s != "second" {
			t.Errorf("Text(KeyGeogCitation) = %q, %v; want %q, true", s, ok, "second")
		}
		if s, ok := g.Text(geotiff.KeyGeogAngularUnits); !ok || s != "" {
			t.Errorf("Text(KeyGeogAngularUnits) = %q, %v; want %q, true", s, ok, "")
		}
		k, ok := g.Key(geotiff.KeyGeographicType)
		if !ok || k.Location != 34738 || k.Count != 2 || k.Value != 5 || k.Doubles != nil || k.Text != "" {
			t.Errorf("reserved-location key = %+v, %v", k, ok)
		}
		if _, ok := k.Short(); ok {
			t.Error("reserved-location key reported inline SHORT")
		}
		if _, ok := k.Float(); ok {
			t.Error("reserved-location key reported a float")
		}
		if _, ok := k.String(); ok {
			t.Error("reserved-location key reported text")
		}
	})

	t.Run("zero-count ASCII and double keys", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t,
			shorts(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 2, 1026, 34737, 0, 0, 2057, 34736, 0, 0),
			tiff.NewStringEntry(tiff.TagGeoAsciiParams, "abc|"),
			doubles(t, tiff.TagGeoDoubleParams, 6378137.0)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if s, ok := g.Text(geotiff.KeyCitation); !ok || s != "" {
			t.Errorf("Text(KeyCitation) = %q, %v; want %q, true", s, ok, "")
		}
		if _, ok := g.Float(geotiff.KeyGeogSemiMajorAxis); ok {
			t.Error("zero-count double key reported a float")
		}
	})

	t.Run("zero-count scale tag is absent", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t, tiff.Entry{Tag: tiff.TagModelPixelScale, Type: tiff.TypeDouble}))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if g.PixelScale != nil {
			t.Errorf("PixelScale = %v, want nil", g.PixelScale)
		}
		if _, err := g.Transform(); !errors.Is(err, geotiff.ErrNoTransform) {
			t.Errorf("Transform error = %v, want ErrNoTransform", err)
		}
	})

	t.Run("legacy tags without GeoKeyDirectory", func(t *testing.T) {
		g, err := geotiff.Parse(ifdWith(t,
			doubles(t, tiff.TagModelPixelScale, 10, 20, 0),
			doubles(t, tiff.TagModelTiepoint, 0, 0, 0, 100, 200, 0)))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(g.Keys) != 0 || g.Version != 0 {
			t.Errorf("GeoInfo = %+v, want no keys and zero version", g)
		}
		a, err := g.Transform()
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		checkAffine(t, a, geotiff.Affine{A: 10, C: 100, E: -20, F: 200})
	})

	t.Run("NUL inside GeoAsciiParams ends the string", func(t *testing.T) {
		// The entry bytes are "abc|\x00zzz\x00": only "abc|" is string data,
		// so a key reaching into "zzz" is out of range.
		raw := tiff.Entry{
			Tag:   tiff.TagGeoAsciiParams,
			Type:  tiff.TypeASCII,
			Count: 9,
			Value: []byte("abc|\x00zzz\x00"),
		}
		g, err := geotiff.Parse(ifdWith(t, shorts(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 1, 1026, 34737, 4, 0), raw))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if g.AsciiParams != "abc|" {
			t.Errorf("AsciiParams = %q, want %q", g.AsciiParams, "abc|")
		}
		if s, ok := g.Text(geotiff.KeyCitation); !ok || s != "abc" {
			t.Errorf("Text(KeyCitation) = %q, %v; want %q, true", s, ok, "abc")
		}
		_, err = geotiff.Parse(ifdWith(t, shorts(t, tiff.TagGeoKeyDirectory, 1, 1, 0, 1, 1026, 34737, 8, 0), raw))
		if !errors.Is(err, tiff.ErrCorrupt) {
			t.Errorf("Parse error = %v, want tiff.ErrCorrupt for a slice past the NUL", err)
		}
	})
}

// TestGeoKeyMethods exercises the GeoKey value accessors directly.
func TestGeoKeyMethods(t *testing.T) {
	inline := geotiff.GeoKey{ID: geotiff.KeyGeogAngularUnits, Location: 0, Count: 1, Value: 9102}
	if v, ok := inline.Short(); !ok || v != 9102 {
		t.Errorf("inline Short() = %d, %v", v, ok)
	}
	if v, ok := inline.Float(); !ok || v != 9102 {
		t.Errorf("inline Float() = %v, %v; want 9102, true", v, ok)
	}
	if s, ok := inline.String(); ok {
		t.Errorf("inline String() = %q, %v; want absent", s, ok)
	}

	double := geotiff.GeoKey{ID: geotiff.KeyGeogInvFlattening, Location: 34736, Count: 1, Value: 1, Doubles: []float64{298.257223563}}
	if _, ok := double.Short(); ok {
		t.Error("double Short() reported ok")
	}
	if v, ok := double.Float(); !ok || v != 298.257223563 {
		t.Errorf("double Float() = %v, %v", v, ok)
	}
	if s, ok := double.String(); ok {
		t.Errorf("double String() = %q, %v; want absent", s, ok)
	}

	empty := geotiff.GeoKey{ID: geotiff.KeyGeogInvFlattening, Location: 34736}
	if v, ok := empty.Float(); ok || v != 0 {
		t.Errorf("empty double Float() = %v, %v; want 0, false", v, ok)
	}

	text := geotiff.GeoKey{ID: geotiff.KeyCitation, Location: 34737, Count: 4, Value: 0, Text: "WGS 84"}
	if _, ok := text.Short(); ok {
		t.Error("text Short() reported ok")
	}
	if _, ok := text.Float(); ok {
		t.Error("text Float() reported ok")
	}
	if s, ok := text.String(); !ok || s != "WGS 84" {
		t.Errorf("text String() = %q, %v", s, ok)
	}

	reserved := geotiff.GeoKey{ID: geotiff.KeyModelType, Location: 34738, Count: 1, Value: 2}
	if _, ok := reserved.Short(); ok {
		t.Error("reserved-location Short() reported ok")
	}
	if _, ok := reserved.Float(); ok {
		t.Error("reserved-location Float() reported ok")
	}
	if _, ok := reserved.String(); ok {
		t.Error("reserved-location String() reported ok")
	}
}
