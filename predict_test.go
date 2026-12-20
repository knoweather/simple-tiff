package tiff

import (
	"bytes"
	"errors"
	"math/rand"
	"testing"
)

func orderFromMarker(t *testing.T, s string) Order {
	t.Helper()
	switch s {
	case "II":
		return LittleEndian
	case "MM":
		return BigEndian
	}
	t.Fatalf("unknown byte order marker %q", s)
	return LittleEndian
}

// TestPredictorReferenceVectors checks undoPredictor and applyPredictor
// byte-for-byte against strips produced by tifffile for Predictor 2 and 3.
func TestPredictorReferenceVectors(t *testing.T) {
	m := loadManifest(t)
	for _, v := range m.Predictors {
		v := v
		t.Run(v.Name, func(t *testing.T) {
			order := orderFromMarker(t, v.Order)
			pred := Predictor(v.Predictor)
			raw := readFixture(t, v.Raw)
			wantPredicted := readFixture(t, v.Encoded)

			// undoPredictor turns tifffile's predicted bytes back into the
			// original samples in file byte order.
			got := cloneBytes(wantPredicted)
			if err := undoPredictor(got, v.Rows, v.RowSamples, v.Stride, v.Bits, pred, order); err != nil {
				t.Fatalf("undoPredictor: %v", err)
			}
			if !bytes.Equal(got, raw) {
				t.Fatalf("undoPredictor output differs from original samples")
			}

			// applyPredictor reproduces tifffile's predicted bytes exactly.
			enc := cloneBytes(raw)
			if err := applyPredictor(enc, v.Rows, v.RowSamples, v.Stride, v.Bits, pred, order); err != nil {
				t.Fatalf("applyPredictor: %v", err)
			}
			if !bytes.Equal(enc, wantPredicted) {
				t.Fatalf("applyPredictor output differs from tifffile predicted bytes")
			}

			// undo(apply(raw)) == raw, without relying on the fixture.
			if err := undoPredictor(enc, v.Rows, v.RowSamples, v.Stride, v.Bits, pred, order); err != nil {
				t.Fatalf("undoPredictor(applyPredictor): %v", err)
			}
			if !bytes.Equal(enc, raw) {
				t.Fatal("undoPredictor(applyPredictor(raw)) != raw")
			}
			// apply(undo(encoded)) == encoded.
			if err := applyPredictor(got, v.Rows, v.RowSamples, v.Stride, v.Bits, pred, order); err != nil {
				t.Fatalf("applyPredictor(undoPredictor): %v", err)
			}
			if !bytes.Equal(got, wantPredicted) {
				t.Fatal("applyPredictor(undoPredictor(encoded)) != encoded")
			}
		})
	}
}

func cloneBytes(b []byte) []byte {
	return append([]byte(nil), b...)
}

// TestPredictorRoundTripRandom exercises all widths, strides, byte orders
// and predictors on pseudo-random data.
func TestPredictorRoundTripRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(0x9EED))
	orders := []Order{LittleEndian, BigEndian}
	preds := []Predictor{PredictorHorizontal, PredictorFloat}

	for _, pred := range preds {
		var bitsList []int
		if pred == PredictorHorizontal {
			bitsList = []int{8, 16, 32, 64}
		} else {
			bitsList = []int{32, 64}
		}
		for _, bits := range bitsList {
			bps := bits / 8
			for _, order := range orders {
				for _, stride := range []int{1, 2, 3, 4, 5} {
					for _, geom := range [][2]int{{1, stride}, {3, 7 * stride}, {16, 64 * stride}, {5, 3*stride + 1}} {
						rows, rowSamples := geom[0], geom[1]
						orig := make([]byte, rows*rowSamples*bps)
						rng.Read(orig)
						for _, tail := range []int{0, 5} {
							buf := append(cloneBytes(orig), make([]byte, tail)...)
							for i := len(orig); i < len(buf); i++ {
								buf[i] = 0xA5
							}
							if err := applyPredictor(buf, rows, rowSamples, stride, bits, pred, order); err != nil {
								t.Fatalf("apply bits=%d order=%v stride=%d %dx%d: %v", bits, order, stride, rows, rowSamples, err)
							}
							if err := undoPredictor(buf, rows, rowSamples, stride, bits, pred, order); err != nil {
								t.Fatalf("undo bits=%d order=%v stride=%d %dx%d: %v", bits, order, stride, rows, rowSamples, err)
							}
							if !bytes.Equal(buf[:len(orig)], orig) {
								t.Fatalf("round trip mismatch bits=%d order=%v stride=%d %dx%d", bits, order, stride, rows, rowSamples)
							}
							for i := len(orig); i < len(buf); i++ {
								if buf[i] != 0xA5 {
									t.Fatalf("tail byte %d overwritten", i)
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestPredictorRowIndependence(t *testing.T) {
	// Predictor transforms never mix rows: encode and verify each row in
	// isolation matches the multi-row result.
	rng := rand.New(rand.NewSource(42))
	for _, tc := range []struct {
		pred       Predictor
		bits       int
		order      Order
		stride     int
		rowSamples int
	}{
		{PredictorHorizontal, 8, LittleEndian, 3, 12},
		{PredictorHorizontal, 16, BigEndian, 3, 12},
		{PredictorHorizontal, 32, LittleEndian, 4, 12},
		{PredictorHorizontal, 64, BigEndian, 1, 7},
		{PredictorFloat, 32, LittleEndian, 3, 12},
		{PredictorFloat, 32, BigEndian, 4, 12},
		{PredictorFloat, 64, LittleEndian, 1, 7},
		{PredictorFloat, 64, BigEndian, 3, 12},
	} {
		const rows = 4
		rowBytes := tc.rowSamples * tc.bits / 8
		all := make([]byte, rows*rowBytes)
		rng.Read(all)
		want := cloneBytes(all)
		for r := 0; r < rows; r++ {
			row := want[r*rowBytes : (r+1)*rowBytes]
			if err := applyPredictor(row, 1, tc.rowSamples, tc.stride, tc.bits, tc.pred, tc.order); err != nil {
				t.Fatalf("%+v: row apply: %v", tc, err)
			}
		}
		if err := applyPredictor(all, rows, tc.rowSamples, tc.stride, tc.bits, tc.pred, tc.order); err != nil {
			t.Fatalf("%+v: apply: %v", tc, err)
		}
		if !bytes.Equal(all, want) {
			t.Fatalf("%+v: multi-row apply differs from per-row apply", tc)
		}
	}
}

func TestPredictorPredictor3Layout(t *testing.T) {
	// A hand-computed Predictor 3 case: two float32 samples in one row.
	// Logical big-endian bytes are 1.0 = 3F 80 00 00 and 2.0 = 40 00 00 00,
	// giving four byte planes of two bytes: 3F 40 | 80 00 | 00 00 | 00 00.
	// The flat horizontal difference (stride 1) runs across the whole planar
	// row without carry, so the stored bytes are
	//   3F | 40-3F=01 | 80-40=40 | 00-80=80 | 00 | 00 | 00 | 00
	// for both byte orders.
	rawLE := []byte{0x00, 0x00, 0x80, 0x3F, 0x00, 0x00, 0x00, 0x40}
	rawBE := []byte{0x3F, 0x80, 0x00, 0x00, 0x40, 0x00, 0x00, 0x00}
	want := []byte{0x3F, 0x01, 0x40, 0x80, 0x00, 0x00, 0x00, 0x00}
	for _, tc := range []struct {
		raw   []byte
		order Order
	}{{rawLE, LittleEndian}, {rawBE, BigEndian}} {
		buf := cloneBytes(tc.raw)
		if err := applyPredictor(buf, 1, 2, 1, 32, PredictorFloat, tc.order); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf, want) {
			t.Fatalf("apply %v: got %x, want %x", tc.order, buf, want)
		}
		if err := undoPredictor(buf, 1, 2, 1, 32, PredictorFloat, tc.order); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf, tc.raw) {
			t.Fatalf("undo %v: got %x, want %x", tc.order, buf, tc.raw)
		}
	}
}

func TestPredictorNoop(t *testing.T) {
	orig := []byte{1, 2, 3, 4, 5}
	for _, pred := range []Predictor{0, PredictorNone} {
		for _, order := range []Order{LittleEndian, BigEndian} {
			buf := cloneBytes(orig)
			if err := undoPredictor(buf, 1, 5, 1, 8, pred, order); err != nil {
				t.Fatalf("undo pred %d: %v", pred, err)
			}
			if err := applyPredictor(buf, 1, 5, 1, 8, pred, order); err != nil {
				t.Fatalf("apply pred %d: %v", pred, err)
			}
			if !bytes.Equal(buf, orig) {
				t.Fatalf("no-op predictor modified the buffer")
			}
		}
	}
	// A no-op also accepts a zero-length buffer and zero geometry.
	if err := undoPredictor(nil, 0, 0, 0, 0, PredictorNone, LittleEndian); err != nil {
		t.Fatalf("no-op on empty buffer: %v", err)
	}
}

func TestPredictorErrors(t *testing.T) {
	cases := []struct {
		name       string
		bufLen     int
		rows       int
		rowSamples int
		stride     int
		bits       int
		pred       Predictor
		want       error
	}{
		{"horizontal 4 bits", 16, 2, 8, 1, 4, PredictorHorizontal, ErrUnsupported},
		{"horizontal 1 bit", 16, 2, 8, 1, 1, PredictorHorizontal, ErrUnsupported},
		{"horizontal 12 bits", 16, 2, 8, 1, 12, PredictorHorizontal, ErrUnsupported},
		{"horizontal 24 bits", 24, 2, 4, 1, 24, PredictorHorizontal, ErrUnsupported},
		{"float 16 bits", 16, 2, 4, 1, 16, PredictorFloat, ErrUnsupported},
		{"float 8 bits", 16, 2, 8, 1, 8, PredictorFloat, ErrUnsupported},
		{"float 128 bits", 32, 2, 1, 1, 128, PredictorFloat, ErrUnsupported},
		{"unknown predictor", 16, 2, 8, 1, 8, Predictor(4), ErrUnsupported},
		{"unknown predictor 99", 16, 2, 8, 1, 8, Predictor(99), ErrUnsupported},
		{"short buffer horizontal", 15, 2, 8, 1, 8, PredictorHorizontal, ErrCorrupt},
		{"short buffer float32", 15, 1, 4, 1, 32, PredictorFloat, ErrCorrupt},
		{"short buffer float64", 31, 1, 4, 1, 64, PredictorFloat, ErrCorrupt},
		{"empty buffer rows", 0, 2, 8, 1, 8, PredictorHorizontal, ErrCorrupt},
		{"negative rows", 16, -1, 8, 1, 8, PredictorHorizontal, ErrCorrupt},
		{"negative rowSamples", 16, 2, -8, 1, 8, PredictorHorizontal, ErrCorrupt},
		{"negative rowSamples float", 16, 2, -4, 1, 32, PredictorFloat, ErrCorrupt},
		{"zero stride", 16, 2, 8, 0, 8, PredictorHorizontal, ErrCorrupt},
		{"negative stride", 16, 2, 8, -1, 8, PredictorHorizontal, ErrCorrupt},
		{"zero stride float", 16, 2, 4, 0, 32, PredictorFloat, ErrCorrupt},
		{"rowSamples overflow", 16, 1, int(^uint(0) >> 1), 1, 64, PredictorHorizontal, ErrCorrupt},
		{"rows overflow", 16, int(^uint(0) >> 1), 4, 1, 64, PredictorHorizontal, ErrCorrupt},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, fn := range []func([]byte, int, int, int, int, Predictor, Order) error{undoPredictor, applyPredictor} {
				buf := make([]byte, tc.bufLen)
				err := fn(buf, tc.rows, tc.rowSamples, tc.stride, tc.bits, tc.pred, LittleEndian)
				if !errors.Is(err, tc.want) {
					t.Fatalf("err = %v, want %v", err, tc.want)
				}
			}
		})
	}
	// Zero rows or zero samples is a valid no-op when the buffer check passes.
	buf := make([]byte, 8)
	if err := undoPredictor(buf, 0, 8, 3, 8, PredictorHorizontal, LittleEndian); err != nil {
		t.Errorf("rows=0: %v", err)
	}
	if err := undoPredictor(buf, 2, 0, 3, 8, PredictorHorizontal, LittleEndian); err != nil {
		t.Errorf("rowSamples=0: %v", err)
	}
	// Extra trailing bytes are allowed and left untouched.
	buf = make([]byte, 12)
	for i := range buf {
		buf[i] = byte(i)
	}
	orig := cloneBytes(buf)
	if err := applyPredictor(buf, 1, 8, 3, 8, PredictorHorizontal, LittleEndian); err != nil {
		t.Fatalf("apply with tail: %v", err)
	}
	if err := undoPredictor(buf, 1, 8, 3, 8, PredictorHorizontal, LittleEndian); err != nil {
		t.Fatalf("undo with tail: %v", err)
	}
	if !bytes.Equal(buf, orig) {
		t.Fatal("buffer with tail not restored")
	}
}
