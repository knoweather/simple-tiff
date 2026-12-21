package tiff

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func TestEntryLargeIndex(t *testing.T) {
	e := Entry{Tag: 1, Type: TypeDouble, Count: ^uint64(0), Value: make([]byte, 8)}
	for _, i := range []int{math.MaxInt, math.MaxInt / 8, 1 << 61} {
		if _, ok := e.UintAt(i); ok {
			t.Errorf("UintAt(%d) on DOUBLE", i)
		}
		if _, ok := e.FloatAt(i); ok {
			t.Errorf("FloatAt(%d) with wrapped offset", i)
		}
	}
}

func TestTypeBasics(t *testing.T) {
	sizes := map[Type]int{
		TypeByte: 1, TypeASCII: 1, TypeShort: 2, TypeLong: 4, TypeRational: 8,
		TypeSByte: 1, TypeUndefined: 1, TypeSShort: 2, TypeSLong: 4,
		TypeSRational: 8, TypeFloat: 4, TypeDouble: 8, TypeIFD: 4,
		TypeLong8: 8, TypeSLong8: 8, TypeIFD8: 8,
	}
	for typ, want := range sizes {
		if got := typ.Size(); got != want {
			t.Errorf("%v.Size() = %d, want %d", typ, got, want)
		}
		if typ.String() == "" {
			t.Errorf("%v.String() is empty", typ)
		}
	}
	if got := Type(99).Size(); got != 0 {
		t.Errorf("unknown type size = %d", got)
	}
	if got := Type(99).String(); got != "TYPE(99)" {
		t.Errorf("unknown type string = %q", got)
	}

	// swap must be an involution for every numeric type.
	for typ, be := range map[Type][]byte{
		TypeShort:     {0x12, 0x34},
		TypeSShort:    {0x12, 0x34},
		TypeLong:      {0x12, 0x34, 0x56, 0x78},
		TypeSLong:     {0x12, 0x34, 0x56, 0x78},
		TypeFloat:     {0x12, 0x34, 0x56, 0x78},
		TypeIFD:       {0x12, 0x34, 0x56, 0x78},
		TypeRational:  {0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0},
		TypeSRational: {0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0},
		TypeDouble:    {0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0},
		TypeLong8:     {0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0},
		TypeSLong8:    {0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0},
		TypeIFD8:      {0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0},
	} {
		v := append([]byte(nil), be...)
		typ.swap(v)
		if !bytes.Equal(v, be) && typ.Size() <= 2 {
			// 2-byte values must already be swapped.
		}
		typ.swap(v)
		if !bytes.Equal(v, be) {
			t.Errorf("%v.swap is not an involution: got % x", typ, v)
		}
	}
	// Two-byte value really swaps.
	v := []byte{0x12, 0x34}
	TypeShort.swap(v)
	if !bytes.Equal(v, []byte{0x34, 0x12}) {
		t.Errorf("TypeShort.swap = % x", v)
	}
	// Rational swaps each 32-bit half, not the whole 8 bytes.
	v = []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88}
	TypeRational.swap(v)
	if !bytes.Equal(v, []byte{0x44, 0x33, 0x22, 0x11, 0x88, 0x77, 0x66, 0x55}) {
		t.Errorf("TypeRational.swap = % x", v)
	}
	// Byte-oriented types are never swapped.
	for _, typ := range []Type{TypeByte, TypeASCII, TypeSByte, TypeUndefined} {
		v := []byte{1, 2, 3, 4}
		typ.swap(v)
		if !bytes.Equal(v, []byte{1, 2, 3, 4}) {
			t.Errorf("%v.swap modified bytes", typ)
		}
	}
}

func TestEntryConstructors(t *testing.T) {
	// Unsigned values are stored little-endian regardless of file order.
	e, err := NewUintEntry(256, TypeShort, 0x1234, 0xabcd)
	if err != nil {
		t.Fatal(err)
	}
	if e.Count != 2 || !bytes.Equal(e.Value, []byte{0x34, 0x12, 0xcd, 0xab}) {
		t.Fatalf("NewUintEntry = %+v", e)
	}
	if v, ok := e.UintAt(1); !ok || v != 0xabcd {
		t.Fatalf("UintAt(1) = %d, %v", v, ok)
	}
	if _, ok := e.UintAt(2); ok {
		t.Fatal("UintAt out of range should fail")
	}
	if _, ok := e.UintAt(-1); ok {
		t.Fatal("UintAt negative should fail")
	}
	if v, ok := e.FloatAt(0); !ok || v != 0x1234 {
		t.Fatalf("FloatAt(0) = %v, %v", v, ok)
	}
	if _, ok := e.IntAt(0); ok {
		t.Fatal("IntAt on unsigned SHORT must fail")
	}

	if e, err = NewUintEntry(1, TypeLong8, math.MaxUint64); err != nil {
		t.Fatalf("LONG8 max: %+v %v", e, err)
	}
	if v, ok := e.UintAt(0); !ok || v != math.MaxUint64 {
		t.Fatalf("LONG8 max value = %d, %v", v, ok)
	}
	if _, err = NewUintEntry(1, TypeByte, 256); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("byte overflow error = %v", err)
	}
	if _, err = NewUintEntry(1, TypeShort, 1<<16); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("short overflow error = %v", err)
	}
	if _, err = NewUintEntry(1, TypeLong, 1<<32); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("long overflow error = %v", err)
	}
	if _, err = NewUintEntry(1, TypeSLong, 1); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("signed type in NewUintEntry must fail: %v", err)
	}

	// Signed values.
	if e, err = NewIntEntry(1, TypeSShort, -2, 32767); err != nil {
		t.Fatal(err)
	}
	if v, ok := e.IntAt(0); !ok || v != -2 {
		t.Fatalf("IntAt(0) = %d, %v", v, ok)
	}
	if _, ok := e.UintAt(0); ok {
		t.Fatal("UintAt on signed type must fail")
	}
	if v, ok := e.FloatAt(0); !ok || v != -2 {
		t.Fatalf("FloatAt on signed = %v, %v", v, ok)
	}
	for _, bad := range []struct {
		typ Type
		v   int64
	}{
		{TypeSByte, 128}, {TypeSByte, -129}, {TypeSShort, 1 << 15},
		{TypeSLong, 1 << 31}, {TypeSLong, -1<<31 - 1},
	} {
		if _, err := NewIntEntry(1, bad.typ, bad.v); !errors.Is(err, ErrInvalidEntry) {
			t.Fatalf("%v overflow %d: err = %v", bad.typ, bad.v, err)
		}
	}
	if _, err := NewIntEntry(1, TypeLong, -1); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("unsigned type in NewIntEntry must fail: %v", err)
	}

	// Floats.
	if e, err = NewFloatEntry(1, TypeFloat, 1.5); err != nil {
		t.Fatal(err)
	}
	if v, ok := e.FloatAt(0); !ok || v != 1.5 {
		t.Fatalf("FloatAt float32 = %v, %v", v, ok)
	}
	if e, err = NewFloatEntry(1, TypeDouble, -0.25, math.Inf(1)); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.FloatAt(1); !math.IsInf(v, 1) {
		t.Fatalf("FloatAt double inf = %v", v)
	}
	if f32, ok := e.FloatAt(0); !ok || f32 != -0.25 {
		t.Fatalf("FloatAt double = %v", f32)
	}
	if _, err = NewFloatEntry(1, TypeRational, 1); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("rational in NewFloatEntry must fail: %v", err)
	}

	// Rationals.
	if e, err = NewRationalEntry(282, TypeRational, [2]int64{72, 1}, [2]int64{300, 2}); err != nil {
		t.Fatal(err)
	}
	if e.Count != 2 || !bytes.Equal(e.Value[:8], []byte{72, 0, 0, 0, 1, 0, 0, 0}) {
		t.Fatalf("NewRationalEntry value = % x", e.Value)
	}
	if v, ok := e.FloatAt(1); !ok || v != 150 {
		t.Fatalf("FloatAt rational = %v, %v", v, ok)
	}
	if e, err = NewRationalEntry(1, TypeSRational, [2]int64{-1, 2}); err != nil {
		t.Fatal(err)
	}
	if v, ok := e.FloatAt(0); !ok || v != -0.5 {
		t.Fatalf("FloatAt srational = %v, %v", v, ok)
	}
	if _, err = NewRationalEntry(1, TypeRational, [2]int64{-1, 2}); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("negative RATIONAL must fail: %v", err)
	}
	if _, err = NewRationalEntry(1, TypeDouble, [2]int64{1, 2}); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("double in NewRationalEntry must fail: %v", err)
	}

	// Strings and raw bytes.
	s := NewStringEntry(270, "hello")
	if s.Type != TypeASCII || s.Count != 6 || !bytes.Equal(s.Value, []byte("hello\x00")) || s.String() != "hello" {
		t.Fatalf("NewStringEntry = %+v", s)
	}
	if s.String() != "hello" {
		t.Fatalf("String() = %q", s.String())
	}
	if _, err = NewBytesEntry(1, Type(0), nil); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("unknown type in NewBytesEntry: %v", err)
	}
	if _, err = NewBytesEntry(1, TypeShort, []byte{1, 2, 3}); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("misaligned raw bytes: %v", err)
	}
	u := NewUndefinedEntry(700, []byte{9, 8, 7})
	if u.Type != TypeUndefined || u.Count != 3 || u.String() != string([]byte{9, 8, 7}) {
		t.Fatalf("NewUndefinedEntry = %+v", u)
	}
	b, err := NewBytesEntry(1, TypeShort, []byte{1, 0, 2, 0})
	if err != nil || b.Count != 2 {
		t.Fatalf("NewBytesEntry = %+v, %v", b, err)
	}
}

func TestEntryCloneAndValid(t *testing.T) {
	e := NewStringEntry(270, "abc")
	c := e.Clone()
	c.Value[0] = 'X'
	if e.Value[0] != 'a' {
		t.Fatal("Clone shares Value")
	}
	if err := e.valid(); err != nil {
		t.Fatalf("valid entry rejected: %v", err)
	}
	bad := []Entry{
		{Tag: 1, Type: 0, Count: 0},
		{Tag: 1, Type: TypeShort, Count: 1, Value: []byte{1}},
		{Tag: 1, Type: TypeShort, Count: 2, Value: []byte{1, 0}},
	}
	for i, b := range bad {
		if err := b.valid(); !errors.Is(err, ErrInvalidEntry) {
			t.Errorf("bad entry %d accepted: %v", i, err)
		}
	}
}

func TestTagAndEnumStrings(t *testing.T) {
	if TagName(TagImageWidth) != "ImageWidth" || TagName(65000) != "UnknownTag" {
		t.Fatal("TagName mismatch")
	}
	cases := map[uint16]string{1: "none", 5: "lzw", 8: "deflate", 32773: "packbits"}
	for code, want := range cases {
		if got := Compression(code).String(); got != want {
			t.Errorf("Compression(%d) = %q, want %q", code, got, want)
		}
	}
	if Compression(999).String() != "compression(999)" {
		t.Errorf("unknown compression string = %q", Compression(999).String())
	}
	if PhotoMinIsWhite.String() != "min-is-white" || PhotoRGB.String() != "rgb" || PhotoCMYK.String() != "cmyk" {
		t.Error("Photometric strings mismatch")
	}
	if PlanarChunky.String() != "chunky" || PlanarSeparate.String() != "planar" {
		t.Error("PlanarConfig strings mismatch")
	}
	if PredictorHorizontal.String() != "horizontal" || PredictorFloat.String() != "float" {
		t.Error("Predictor strings mismatch")
	}
	if LittleEndian.String() != "little-endian" || BigEndian.String() != "big-endian" {
		t.Error("Order strings mismatch")
	}
	if LittleEndian.Marker() != "II" || BigEndian.Marker() != "MM" {
		t.Error("Order markers mismatch")
	}
	if SampleFloat.String() != "float" || SampleFormat(77).String() != "sampleformat(77)" {
		t.Error("SampleFormat strings mismatch")
	}
}
