package tiff

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// coreOneEntryClassic builds a minimal classic little-endian TIFF with a
// single IFD holding one entry and the given next-IFD offset.
func coreOneEntryClassic(tag, typ uint16, count uint32, field [4]byte, next uint32) []byte {
	var b bytes.Buffer
	b.WriteString("II")
	_ = binary.Write(&b, binary.LittleEndian, uint16(42))
	_ = binary.Write(&b, binary.LittleEndian, uint32(8))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, tag)
	_ = binary.Write(&b, binary.LittleEndian, typ)
	_ = binary.Write(&b, binary.LittleEndian, count)
	b.Write(field[:])
	_ = binary.Write(&b, binary.LittleEndian, next)
	return b.Bytes()
}

func TestCoreCanonicalMinimalFiles(t *testing.T) {
	// Classic little-endian, one SHORT tag inline.
	le := []byte{
		'I', 'I', 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x01, 0x00,
		0x00, 0x01, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00, 0x64, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	}
	f, err := ParseBytes(le)
	if err != nil {
		t.Fatal(err)
	}
	if f.Order != LittleEndian || f.BigTIFF || len(f.IFDs) != 1 {
		t.Fatalf("parsed header: %+v", f)
	}
	if v, ok := f.IFDs[0].Uint(256); !ok || v != 100 {
		t.Fatalf("width = %d, %v", v, ok)
	}
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, le) {
		t.Fatalf("LE canonical rewrite differs:\n got % x\nwant % x", out, le)
	}

	// Classic big-endian handcrafted file: values must be read big-endian and
	// rewritten byte-for-byte in the same canonical layout.
	be := []byte{
		'M', 'M', 0x00, 0x2a, 0x00, 0x00, 0x00, 0x08,
		0x00, 0x01,
		0x01, 0x00, 0x00, 0x04, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x64,
		0x00, 0x00, 0x00, 0x00,
	}
	f, err = ParseBytes(be)
	if err != nil {
		t.Fatal(err)
	}
	if f.Order != BigEndian {
		t.Fatal("expected big-endian")
	}
	if v, ok := f.IFDs[0].Uint(256); !ok || v != 100 {
		t.Fatalf("width = %d, %v", v, ok)
	}
	out, err = f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, be) {
		t.Fatalf("BE canonical rewrite differs:\n got % x\nwant % x", out, be)
	}

	// BigTIFF little-endian, one LONG tag inline in the 8-byte field.
	big := []byte{
		'I', 'I', 0x2b, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x10, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x01, 0x04, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x64, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	}
	f, err = ParseBytes(big)
	if err != nil {
		t.Fatal(err)
	}
	if !f.BigTIFF || f.Order != LittleEndian {
		t.Fatalf("parsed BigTIFF header: %+v", f)
	}
	if v, ok := f.IFDs[0].Uint(256); !ok || v != 100 {
		t.Fatalf("width = %d, %v", v, ok)
	}
	out, err = f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, big) {
		t.Fatalf("BigTIFF canonical rewrite differs:\n got % x\nwant % x", out, big)
	}
}

func TestCoreBigTIFFBigEndianInlineValue(t *testing.T) {
	// Big-endian BigTIFF with one inline SHORT array of 3 values (6 bytes).
	var b bytes.Buffer
	b.WriteString("MM")
	be := binary.BigEndian
	_ = binary.Write(&b, be, uint16(43))
	_ = binary.Write(&b, be, uint16(8))
	_ = binary.Write(&b, be, uint16(0))
	_ = binary.Write(&b, be, uint64(16))
	_ = binary.Write(&b, be, uint64(1))
	_ = binary.Write(&b, be, uint16(258)) // BitsPerSample
	_ = binary.Write(&b, be, uint16(3))   // SHORT
	_ = binary.Write(&b, be, uint64(3))
	b.Write([]byte{0x00, 0x08, 0x00, 0x10, 0x00, 0x20, 0x00, 0x00})
	_ = binary.Write(&b, be, uint64(0))

	f, err := ParseBytes(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	vals, ok := f.IFDs[0].Uints(258)
	if !ok || len(vals) != 3 || vals[0] != 8 || vals[1] != 16 || vals[2] != 32 {
		t.Fatalf("inline BE values = %v, %v", vals, ok)
	}
	// External BE values: a DOUBLE array in an out-of-line body.
	var bb bytes.Buffer
	bb.WriteString("MM")
	_ = binary.Write(&bb, be, uint16(42))
	_ = binary.Write(&bb, be, uint32(8))
	// IFD at 8: 1 entry, external DOUBLE[2] at offset 26 (8+2+12+4=26).
	_ = binary.Write(&bb, be, uint16(1))
	_ = binary.Write(&bb, be, uint16(33550))
	_ = binary.Write(&bb, be, uint16(12))
	_ = binary.Write(&bb, be, uint32(2))
	_ = binary.Write(&bb, be, uint32(26))
	_ = binary.Write(&bb, be, uint32(0))
	_ = binary.Write(&bb, be, 1.25)
	_ = binary.Write(&bb, be, -3.5)
	f, err = ParseBytes(bb.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	fs, ok := f.IFDs[0].Floats(33550)
	if !ok || len(fs) != 2 || fs[0] != 1.25 || fs[1] != -3.5 {
		t.Fatalf("external BE doubles = %v, %v", fs, ok)
	}
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, bb.Bytes()) {
		t.Fatalf("BE external canonical rewrite differs:\n got % x\nwant % x", out, bb.Bytes())
	}
}

func TestCoreSyntheticRoundTrip(t *testing.T) {
	desc := strings.Repeat("simple-tiff descriptor ", 20) // long enough to live out of line
	for _, tc := range []struct {
		name string
		ord  Order
		big  bool
	}{
		{"LE-classic", LittleEndian, false},
		{"BE-classic", BigEndian, false},
		{"LE-big", LittleEndian, true},
		{"BE-big", BigEndian, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewFile(tc.ord, tc.big)
			ifd := f.NewIFD()
			if err := ifd.SetUints(TagImageWidth, TypeLong, 640); err != nil {
				t.Fatal(err)
			}
			if err := ifd.SetUints(TagImageLength, TypeLong, 480); err != nil {
				t.Fatal(err)
			}
			if err := ifd.SetUints(TagBitsPerSample, TypeShort, 8, 8, 8); err != nil {
				t.Fatal(err)
			}
			if err := ifd.SetUints(TagCompression, TypeShort, 1); err != nil {
				t.Fatal(err)
			}
			if err := ifd.SetUints(TagPhotometric, TypeShort, uint64(PhotoRGB)); err != nil {
				t.Fatal(err)
			}
			if err := ifd.SetUints(TagSamplesPerPixel, TypeShort, 3); err != nil {
				t.Fatal(err)
			}
			ifd.SetString(TagImageDescription, desc)
			ifd.SetString(TagArtist, "Alice")
			ifd.SetUint(TagOrientation, uint64(OrientationTopLeft))
			rat, err := NewRationalEntry(TagXResolution, TypeRational, [2]int64{72, 1}, [2]int64{300, 2})
			if err != nil {
				t.Fatal(err)
			}
			if err := ifd.SetEntry(rat); err != nil {
				t.Fatal(err)
			}
			// A custom tag with many external LONG8 values.
			vals := make([]uint64, 16)
			for i := range vals {
				vals[i] = uint64(i)<<40 + 7
			}
			custom, err := NewUintEntry(65000, TypeLong8, vals...)
			if err != nil {
				t.Fatal(err)
			}
			if err := ifd.SetEntry(custom); err != nil {
				t.Fatal(err)
			}
			blocks := [][]byte{
				bytes.Repeat([]byte{1, 2, 3}, 100),
				bytes.Repeat([]byte{4, 5, 6}, 100),
				bytes.Repeat([]byte{7, 8, 9}, 56),
			}
			ifd.SetStrips(blocks)

			out, err := f.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			if tc.ord == LittleEndian && !bytes.HasPrefix(out, []byte{'I', 'I'}) {
				t.Fatal("missing II marker")
			}
			if tc.ord == BigEndian && !bytes.HasPrefix(out, []byte{'M', 'M'}) {
				t.Fatal("missing MM marker")
			}

			g, err := ParseBytes(out)
			if err != nil {
				t.Fatalf("reparse: %v", err)
			}
			if g.Order != tc.ord || g.BigTIFF != tc.big || len(g.IFDs) != 1 {
				t.Fatalf("header mismatch: order=%v big=%v ifds=%d", g.Order, g.BigTIFF, len(g.IFDs))
			}
			p := g.IFDs[0]
			if v, _ := p.Uint(TagImageWidth); v != 640 {
				t.Errorf("width = %d", v)
			}
			if v, _ := p.Uint(TagImageLength); v != 480 {
				t.Errorf("height = %d", v)
			}
			if v, _ := p.Uints(TagBitsPerSample); len(v) != 3 || v[0] != 8 || v[1] != 8 || v[2] != 8 {
				t.Errorf("bits = %v", v)
			}
			if s, ok := p.String(TagImageDescription); !ok || s != desc {
				t.Errorf("description = %q, %v", s, ok)
			}
			if s, ok := p.String(TagArtist); !ok || s != "Alice" {
				t.Errorf("artist = %q, %v", s, ok)
			}
			if v, ok := p.Uint(TagOrientation); !ok || v != 1 {
				t.Errorf("orientation = %d, %v", v, ok)
			}
			if xr, _ := p.Float(TagXResolution); xr != 72 {
				t.Errorf("xres = %v", xr)
			}
			if got, ok := p.Uints(65000); !ok || len(got) != len(vals) {
				t.Fatalf("custom tag = %v, %v", got, ok)
			} else {
				for i := range vals {
					if got[i] != vals[i] {
						t.Fatalf("custom[%d] = %d, want %d", i, got[i], vals[i])
					}
				}
			}
			if rps, _ := p.Uint(TagRowsPerStrip); rps != 160 {
				t.Errorf("RowsPerStrip = %d, want 160", rps)
			}
			got, err := p.StripData()
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(blocks) {
				t.Fatalf("strip count = %d", len(got))
			}
			for i := range blocks {
				if !bytes.Equal(got[i], blocks[i]) {
					t.Fatalf("strip %d payload changed", i)
				}
			}
			// Entries are stored in ascending tag order.
			for i := 1; i < len(p.Entries); i++ {
				if p.Entries[i-1].Tag >= p.Entries[i].Tag {
					t.Errorf("entries not sorted at %d: %d >= %d", i, p.Entries[i-1].Tag, p.Entries[i].Tag)
				}
			}
			// Offset/count tag types follow classic vs BigTIFF conventions.
			offTag := p.Get(TagStripOffsets)
			wantOffType := TypeLong
			if tc.big {
				wantOffType = TypeLong8
			}
			if offTag == nil || offTag.Type != wantOffType {
				t.Errorf("StripOffsets type = %v, want %v", offTag, wantOffType)
			}
		})
	}
}

func TestCoreEditPreservesUntouched(t *testing.T) {
	f := NewFile(LittleEndian, false)
	ifd := f.NewIFD()
	_ = ifd.SetUints(TagImageWidth, TypeShort, 4)
	_ = ifd.SetUints(TagImageLength, TypeShort, 2)
	_ = ifd.SetUints(TagBitsPerSample, TypeShort, 8)
	_ = ifd.SetUints(TagCompression, TypeShort, 1)
	_ = ifd.SetUints(TagPhotometric, TypeShort, 1)
	ifd.SetString(TagImageDescription, "original")
	ifd.SetString(TagSoftware, "unit-test")
	ifd.SetString(TagArtist, "drop me")
	ifd.SetUint(TagOrientation, 1)
	blocks := [][]byte{{1, 2, 3, 4, 5, 6, 7, 8}}
	ifd.SetStrips(blocks)
	first, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}

	g, err := ParseBytes(first)
	if err != nil {
		t.Fatal(err)
	}
	p := g.IFDs[0]
	before := map[uint16][]byte{}
	for _, e := range p.Entries {
		before[e.Tag] = append([]byte(nil), e.Value...)
	}
	p.SetString(TagImageDescription, "edited description")
	if !p.Delete(TagArtist) {
		t.Fatal("Delete(Artist) returned false")
	}
	if p.Delete(TagArtist) {
		t.Fatal("second Delete should return false")
	}
	second, err := g.Bytes()
	if err != nil {
		t.Fatal(err)
	}

	h, err := ParseBytes(second)
	if err != nil {
		t.Fatal(err)
	}
	q := h.IFDs[0]
	if s, _ := q.String(TagImageDescription); s != "edited description" {
		t.Fatalf("description not edited: %q", s)
	}
	if q.Has(TagArtist) {
		t.Fatal("Artist not deleted")
	}
	for tag, old := range before {
		switch tag {
		case TagImageDescription, TagArtist, TagStripOffsets, TagStripByteCounts, TagRowsPerStrip:
			continue
		}
		now, ok := q.Raw(tag)
		if !ok || !bytes.Equal(now, old) {
			t.Errorf("tag %d bytes changed on rewrite", tag)
		}
	}
	if !q.Has(TagImageDescription) || h.IFDs[0].Get(TagImageDescription).Value == nil {
		t.Fatal("missing edited description")
	}
	got, err := q.StripData()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !bytes.Equal(got[0], blocks[0]) {
		t.Fatal("strip payload changed after metadata edit")
	}
	// The source file bytes were not mutated by Parse/Edit.
	f2, err := ParseBytes(first)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := f2.IFDs[0].String(TagArtist); s != "drop me" {
		t.Fatalf("original file mutated: artist = %q", s)
	}
}

func TestCoreSubIFDsAndExifGPSInterop(t *testing.T) {
	for _, tc := range []struct {
		name string
		ord  Order
		big  bool
	}{
		{"LE-classic", LittleEndian, false},
		{"BE-big", BigEndian, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewFile(tc.ord, tc.big)
			root := f.NewIFD()
			_ = root.SetUints(TagImageWidth, TypeLong, 320)
			_ = root.SetUints(TagImageLength, TypeLong, 240)
			_ = root.SetUints(TagBitsPerSample, TypeShort, 8)
			_ = root.SetUints(TagCompression, TypeShort, 1)
			_ = root.SetUints(TagPhotometric, TypeShort, 1)
			root.SetStrips([][]byte{bytes.Repeat([]byte{0x5a}, 320*240)})

			sub := &IFD{File: f}
			_ = sub.SetUints(TagImageWidth, TypeLong, 160)
			_ = sub.SetUints(TagImageLength, TypeLong, 120)
			_ = sub.SetUints(TagBitsPerSample, TypeShort, 8)
			_ = sub.SetUints(TagCompression, TypeShort, 1)
			_ = sub.SetUints(TagPhotometric, TypeShort, 1)
			sub.SetStrips([][]byte{bytes.Repeat([]byte{0xa5}, 160*120)})
			root.SubIFDs = []*IFD{sub}

			exif := &IFD{File: f}
			exif.SetString(TagDateTime, "2026:12:20 13:00:00")
			root.ExifIFD = exif

			gps := &IFD{File: f}
			gps.SetString(1, "N") // GPSLatitudeRef
			root.GPSIFD = gps

			interop := &IFD{File: f}
			interop.SetString(1, "R98")
			exif.InteropIFD = interop

			out, err := f.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			g, err := ParseBytes(out)
			if err != nil {
				t.Fatalf("reparse: %v", err)
			}
			if len(g.IFDs) != 1 {
				t.Fatalf("top-level IFDs = %d", len(g.IFDs))
			}
			r := g.IFDs[0]
			if len(r.SubIFDs) != 1 {
				t.Fatalf("SubIFDs = %d", len(r.SubIFDs))
			}
			sv, _ := r.SubIFDs[0].Uint(TagImageWidth)
			if sv != 160 {
				t.Errorf("subIFD width = %d", sv)
			}
			sd, err := r.SubIFDs[0].StripData()
			if err != nil || len(sd) != 1 || len(sd[0]) != 160*120 || sd[0][0] != 0xa5 {
				t.Errorf("subIFD strip data wrong: %v", err)
			}
			if r.ExifIFD == nil || r.GPSIFD == nil {
				t.Fatal("Exif/GPS IFD not resolved")
			}
			if s, _ := r.ExifIFD.String(TagDateTime); s != "2026:12:20 13:00:00" {
				t.Errorf("DateTime = %q", s)
			}
			if s, _ := r.GPSIFD.String(1); s != "N" {
				t.Errorf("GPSLatitudeRef = %q", s)
			}
			if r.ExifIFD.InteropIFD == nil {
				t.Fatalf("Interop IFD not resolved")
			}
			if s, ok := r.ExifIFD.InteropIFD.String(1); !ok || s != "R98" {
				t.Errorf("Interop string = %q, %v", s, ok)
			}
			wantSubType := TypeIFD
			if tc.big {
				wantSubType = TypeIFD8
			}
			if e := r.Get(TagSubIFDs); e == nil || e.Type != wantSubType {
				t.Errorf("SubIFDs entry = %+v, want type %v", e, wantSubType)
			}
			// Interop pointer lives in the Exif IFD section.
			if e := r.ExifIFD.Get(TagInteropIFD); e == nil {
				t.Error("exif section missing Interop pointer entry")
			}
		})
	}
}

func TestCoreTilesAndBlockReplacements(t *testing.T) {
	// Converting strips to tiles replaces the layout tags.
	f := NewFile(LittleEndian, false)
	ifd := f.NewIFD()
	_ = ifd.SetUints(TagImageWidth, TypeLong, 32)
	_ = ifd.SetUints(TagImageLength, TypeLong, 32)
	_ = ifd.SetUints(TagBitsPerSample, TypeShort, 8)
	_ = ifd.SetUints(TagCompression, TypeShort, 1)
	_ = ifd.SetUints(TagPhotometric, TypeShort, 1)
	ifd.SetStrips([][]byte{make([]byte, 32*32)})
	if ifd.IsTiled() {
		t.Fatal("strip IFD reported tiled")
	}
	tiles := [][]byte{
		bytes.Repeat([]byte{1}, 16*16), bytes.Repeat([]byte{2}, 16*16),
		bytes.Repeat([]byte{3}, 16*16), bytes.Repeat([]byte{4}, 16*16),
	}
	ifd.SetTiles(tiles)
	_ = ifd.SetUints(TagTileWidth, TypeLong, 16)
	_ = ifd.SetUints(TagTileLength, TypeLong, 16)
	if !ifd.IsTiled() {
		t.Fatal("tile IFD not reported tiled")
	}
	if _, err := ifd.StripData(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("StripData on tile IFD error = %v", err)
	}
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	g, err := ParseBytes(out)
	if err != nil {
		t.Fatal(err)
	}
	p := g.IFDs[0]
	if !p.IsTiled() {
		t.Fatal("written tiles not detected")
	}
	if p.Has(TagStripOffsets) || p.Has(TagRowsPerStrip) {
		t.Fatal("stale strip tags remain after SetTiles")
	}
	if tw, _ := p.Uint(TagTileWidth); tw != 16 {
		t.Errorf("TileWidth = %d", tw)
	}
	got, err := p.TileData()
	if err != nil {
		t.Fatal(err)
	}
	for i := range tiles {
		if len(got) <= i || !bytes.Equal(got[i], tiles[i]) {
			t.Fatalf("tile %d payload mismatch", i)
		}
	}
	if offs, ok := p.Uints(TagTileOffsets); !ok || len(offs) != 4 {
		t.Errorf("TileOffsets = %v", offs)
	}
	if cnts, ok := p.Uints(TagTileByteCounts); !ok || len(cnts) != 4 || cnts[0] != 256 {
		t.Errorf("TileByteCounts = %v", cnts)
	}
	// The original parsed IFD still reads its source strips lazily.
	orig := g.IFDs[0]
	orig.SetTiles(tiles)
	out2, err := g.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	h, err := ParseBytes(out2)
	if err != nil {
		t.Fatal(err)
	}
	if h.IFDs[0].Get(TagTileOffsets) == nil {
		t.Fatal("rewritten tile offsets missing")
	}
	_ = orig

	// Source-backed strip data can be read and then replaced.
	f2 := NewFile(LittleEndian, false)
	ifd2 := f2.NewIFD()
	_ = ifd2.SetUints(TagImageWidth, TypeLong, 4)
	_ = ifd2.SetUints(TagImageLength, TypeLong, 4)
	_ = ifd2.SetUints(TagBitsPerSample, TypeShort, 8)
	ifd2.SetStrips([][]byte{bytes.Repeat([]byte{9}, 16)})
	b1, err := f2.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	pf, err := ParseBytes(b1)
	if err != nil {
		t.Fatal(err)
	}
	pi := pf.IFDs[0]
	if st, err := pi.StripData(); err != nil || len(st) != 1 || st[0][0] != 9 {
		t.Fatalf("lazy source strip read: %v %v", st, err)
	}
	pi.SetStrips([][]byte{bytes.Repeat([]byte{7}, 16), bytes.Repeat([]byte{8}, 0)})
	b2, err := pf.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	pf2, err := ParseBytes(b2)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := pf2.IFDs[0].StripData(); len(st) != 2 || st[0][0] != 7 {
		t.Fatalf("replaced strips not written: %v", st)
	}
	if rps, _ := pf2.IFDs[0].Uint(TagRowsPerStrip); rps != 2 {
		t.Errorf("computed RowsPerStrip = %d, want 2", rps)
	}
}

func TestCoreParseErrors(t *testing.T) {
	field := [4]byte{0x01, 0x00, 0x00, 0x00}
	cases := []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, ErrNotTIFF},
		{"short", []byte{'I', 'I', 0x2a}, ErrNotTIFF},
		{"bad marker", []byte{'X', 'X', 0x2a, 0x00, 0, 0, 0, 0}, ErrNotTIFF},
		{"bad version", []byte{'I', 'I', 0x29, 0x00, 0, 0, 0, 0}, ErrNotTIFF},
		{"ifd in header", []byte{'I', 'I', 0x2a, 0x00, 0x04, 0x00, 0x00, 0x00}, ErrCorrupt},
		{"self loop", []byte{
			'I', 'I', 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00,
			0x00, 0x00, 0x08, 0x00, 0x00, 0x00,
		}, ErrCorrupt},
		{"truncated ifd", []byte{'I', 'I', 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00, 0x01, 0x00}, ErrCorrupt},
		{"unknown type", coreOneEntryClassic(256, 99, 1, field, 0), ErrCorrupt},
		{"value offset zero", coreOneEntryClassic(270, 2, 8, [4]byte{0, 0, 0, 0}, 0), ErrCorrupt},
		{"value past eof", coreOneEntryClassic(270, 2, 100, [4]byte{0xe8, 0x03, 0, 0}, 0), ErrCorrupt},
		{"ascii subifd pointer", coreOneEntryClassic(330, 2, 4, [4]byte{'a', 'b', 'c', 'd'}, 0), ErrCorrupt},
		{"ascii exif pointer", coreOneEntryClassic(34665, 2, 4, [4]byte{'a', 'b', 'c', 'd'}, 0), ErrCorrupt},
		{"bigtiff bad offset size", []byte{
			'I', 'I', 0x2b, 0x00, 0x10, 0x00, 0x00, 0x00,
			0, 0, 0, 0, 0, 0, 0, 0,
		}, ErrCorrupt},
		{"bigtiff reserved nonzero", []byte{
			'I', 'I', 0x2b, 0x00, 0x08, 0x00, 0x01, 0x00,
			0, 0, 0, 0, 0, 0, 0, 0,
		}, ErrCorrupt},
	}
	if _, err := Parse(nil); !errors.Is(err, ErrNotTIFF) {
		t.Errorf("Parse(nil) = %v", err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseBytes(tc.data)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	// ParseBytes(nil) must behave like an empty reader, not panic.
	if _, err := ParseBytes(nil); !errors.Is(err, ErrNotTIFF) {
		t.Fatalf("ParseBytes(nil) = %v", err)
	}
}

func TestCoreAccessorMissesAndSetters(t *testing.T) {
	f := NewFile(LittleEndian, false)
	ifd := f.NewIFD()
	if ifd.Get(256) != nil || ifd.Has(256) {
		t.Fatal("empty IFD has tags")
	}
	if _, ok := ifd.Uint(256); ok {
		t.Fatal("Uint on missing tag")
	}
	if _, ok := ifd.Int(256); ok {
		t.Fatal("Int on missing tag")
	}
	if _, ok := ifd.Float(256); ok {
		t.Fatal("Float on missing tag")
	}
	if _, ok := ifd.Uints(256); ok {
		t.Fatal("Uints on missing tag")
	}
	if _, ok := ifd.Floats(256); ok {
		t.Fatal("Floats on missing tag")
	}
	if _, ok := ifd.String(256); ok {
		t.Fatal("String on missing tag")
	}
	if _, ok := ifd.Raw(256); ok {
		t.Fatal("Raw on missing tag")
	}
	// SetUint type selection and widening.
	ifd.SetUint(100, 5)
	if e := ifd.Get(100); e.Type != TypeShort {
		t.Errorf("small new value type = %v", e.Type)
	}
	ifd.SetUint(100, 70000)
	if e := ifd.Get(100); e.Type != TypeLong {
		t.Errorf("widened type = %v", e.Type)
	}
	ifd.SetUint(100, 1<<40)
	if e := ifd.Get(100); e.Type != TypeLong8 {
		t.Errorf("widened to LONG8 type = %v", e.Type)
	}
	if v, _ := ifd.Uint(100); v != 1<<40 {
		t.Errorf("value = %d", v)
	}
	// New large tag picks LONG8.
	ifd.SetUint(101, 1<<33)
	if e := ifd.Get(101); e.Type != TypeLong8 {
		t.Errorf("new large type = %v", e.Type)
	}
	// Signed tags: Int accessor.
	e, _ := NewIntEntry(102, TypeSLong, -77)
	if err := ifd.SetEntry(e); err != nil {
		t.Fatal(err)
	}
	if v, ok := ifd.Int(102); !ok || v != -77 {
		t.Errorf("Int = %d, %v", v, ok)
	}
	if _, ok := ifd.Int(100); ok {
		t.Error("Int on unsigned tag must fail")
	}
	if _, ok := ifd.Uint(102); ok {
		t.Error("Uint on signed tag must fail")
	}
	// String getter only accepts ASCII.
	if err := ifd.SetBytes(103, TypeByte, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, ok := ifd.String(103); ok {
		t.Error("String on BYTE tag must fail")
	}
	// Setter errors.
	if err := ifd.SetUints(104, TypeByte, 300); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("overflow SetUints err = %v", err)
	}
	if err := ifd.SetEntry(Entry{Tag: 105, Type: TypeShort, Count: 3, Value: []byte{1, 0}}); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("invalid SetEntry err = %v", err)
	}
	if err := ifd.SetBytes(106, TypeShort, []byte{1}); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("misaligned SetBytes err = %v", err)
	}
	if _, ok := ifd.String(TagSoftware); ok {
		t.Error("missing ASCII tag reported present")
	}
	// Modifying returned Raw copies must not affect the entry.
	ifd.SetString(TagSoftware, "orig")
	raw, _ := ifd.Raw(TagSoftware)
	raw[0] = 'X'
	if s, _ := ifd.String(TagSoftware); s != "orig" {
		t.Errorf("Raw exposed internal storage: %q", s)
	}
	// Delete detaches children.
	child := &IFD{File: f}
	ifd.ExifIFD = child
	ifd.Delete(TagExifIFD)
	if ifd.ExifIFD != nil {
		t.Error("Delete(ExifIFD) did not detach child")
	}
	ifd.SubIFDs = []*IFD{child}
	ifd.Delete(TagSubIFDs)
	if ifd.SubIFDs != nil {
		t.Error("Delete(SubIFDs) did not detach children")
	}
	ifd.GPSIFD = child
	ifd.Delete(TagGPSIFD)
	if ifd.GPSIFD != nil {
		t.Error("Delete(GPSIFD) did not detach child")
	}
	ifd.InteropIFD = child
	ifd.Delete(TagInteropIFD)
	if ifd.InteropIFD != nil {
		t.Error("Delete(InteropIFD) did not detach child")
	}
	// Pointer tags are owned by the *IFD fields: SetEntry refuses them, and a
	// stale value installed through SetUint is dropped by WriteTo.
	for _, tag := range []uint16{TagSubIFDs, TagExifIFD, TagGPSIFD, TagInteropIFD} {
		if err := ifd.SetEntry(Entry{Tag: tag, Type: TypeLong, Count: 1, Value: []byte{1, 0, 0, 0}}); !errors.Is(err, ErrInvalidEntry) {
			t.Errorf("SetEntry(%s) err = %v, want ErrInvalidEntry", TagName(tag), err)
		}
	}
	out := NewFile(LittleEndian, false)
	st := out.NewIFD()
	st.SetUint(TagExifIFD, 1234)
	st.SetUint(TagImageWidth, 1)
	raw, err := out.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	rt, err := ParseBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if e := rt.IFDs[0].Get(TagExifIFD); e != nil {
		t.Errorf("stale ExifIFD pointer reached the file: %+v", e)
	}
}

func TestCoreWriteErrors(t *testing.T) {
	if _, err := (&File{}).WriteTo(nil); err == nil {
		t.Error("nil writer accepted")
	}
	if _, err := (&File{Order: Order(9)}).WriteTo(&bytes.Buffer{}); err == nil {
		t.Error("invalid byte order accepted")
	}

	// Parser source-less IFD carrying strip offsets but no payload.
	f := NewFile(LittleEndian, false)
	ifd := f.NewIFD()
	_ = ifd.SetUints(TagStripOffsets, TypeLong, 100)
	if _, err := f.Bytes(); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("dangling strip offsets error = %v", err)
	}

	// Malformed caller entry.
	f2 := NewFile(LittleEndian, false)
	i2 := f2.NewIFD()
	_ = i2.SetUints(TagImageWidth, TypeLong, 1)
	i2.Entries = append(i2.Entries, Entry{Tag: 270, Type: TypeShort, Count: 5, Value: []byte{1}})
	if _, err := f2.Bytes(); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("malformed entry write error = %v", err)
	}

	// Same IFD attached twice.
	f3 := NewFile(LittleEndian, false)
	i3 := f3.NewIFD()
	_ = i3.SetUints(TagImageWidth, TypeLong, 1)
	f3.IFDs = []*IFD{i3, i3}
	if _, err := f3.Bytes(); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("duplicate IFD error = %v", err)
	}

	// nil IFD in chain.
	f4 := NewFile(LittleEndian, false)
	f4.IFDs = []*IFD{nil}
	if _, err := f4.Bytes(); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("nil IFD error = %v", err)
	}

	// Empty block list after SetStrips is rejected.
	f5 := NewFile(LittleEndian, false)
	i5 := f5.NewIFD()
	_ = i5.SetUints(TagImageWidth, TypeLong, 1)
	i5.SetStrips(nil)
	if _, err := f5.Bytes(); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("empty strips error = %v", err)
	}

	// Child IFD depth bomb.
	depth := NewFile(LittleEndian, false)
	parent := &IFD{File: depth}
	root := parent
	for i := 0; i < maxIFDDepth+2; i++ {
		child := &IFD{File: depth}
		parent.SubIFDs = []*IFD{child}
		parent = child
	}
	depth.IFDs = []*IFD{root}
	if _, err := depth.Bytes(); !errors.Is(err, ErrInvalidEntry) {
		t.Errorf("deep nesting error = %v", err)
	}
}

func TestCoreEmptyFile(t *testing.T) {
	f := NewFile(LittleEndian, false)
	data, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte{'I', 'I', 42, 0, 0, 0, 0, 0}) {
		t.Fatalf("empty file bytes = % x", data)
	}
	g, err := ParseBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.IFDs) != 0 {
		t.Fatalf("IFDs = %d", len(g.IFDs))
	}
	// Big-endian BigTIFF with no IFDs.
	big := NewFile(BigEndian, true)
	data, err = big.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 16 || !bytes.HasPrefix(data, []byte{'M', 'M', 0, 43}) {
		t.Fatalf("empty BigTIFF bytes = % x", data)
	}
	if g, err = ParseBytes(data); err != nil || len(g.IFDs) != 0 || !g.BigTIFF {
		t.Fatalf("empty BigTIFF reparse: %+v, %v", g, err)
	}
}

func TestCoreTruncatedInputsDoNotPanic(t *testing.T) {
	f := NewFile(BigEndian, false)
	root := f.NewIFD()
	_ = root.SetUints(TagImageWidth, TypeLong, 8)
	_ = root.SetUints(TagImageLength, TypeLong, 8)
	_ = root.SetUints(TagBitsPerSample, TypeShort, 8)
	_ = root.SetUints(TagCompression, TypeShort, 1)
	_ = root.SetUints(TagPhotometric, TypeShort, 1)
	root.SetStrips([][]byte{bytes.Repeat([]byte{1}, 64)})
	root.SetString(TagImageDescription, strings.Repeat("x", 100))
	sub := &IFD{File: f}
	_ = sub.SetUints(TagImageWidth, TypeLong, 4)
	root.SubIFDs = []*IFD{sub}
	data, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < len(data); n++ {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic on prefix %d: %v", n, r)
				}
			}()
			_, _ = ParseBytes(data[:n])
		}()
	}
}
