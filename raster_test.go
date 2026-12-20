package tiff

import (
	"encoding/binary"
	"image"
	"math"
	"testing"
)

func TestNewRasterValidation(t *testing.T) {
	if _, err := NewRaster(0, 1, 1, 8, SampleUint); err == nil {
		t.Error("zero width accepted")
	}
	if _, err := NewRaster(1, -1, 1, 8, SampleUint); err == nil {
		t.Error("negative height accepted")
	}
	if _, err := NewRaster(1, 1, 0, 8, SampleUint); err == nil {
		t.Error("zero samples accepted")
	}
	for _, bits := range []int{0, 3, 5, 12, 24, 128} {
		if _, err := NewRaster(1, 1, 1, bits, SampleUint); err == nil {
			t.Errorf("bits %d accepted", bits)
		}
	}
	if _, err := NewRaster(1, 1, 1, 16, SampleFloat); err == nil {
		t.Error("float16 accepted")
	}
	if _, err := NewRaster(1, 1, 1, 4, SampleInt); err == nil {
		t.Error("packed signed accepted")
	}
	if _, err := NewRaster(1, 1, 1, 8, SampleFormat(9)); err == nil {
		t.Error("invalid sample format accepted")
	}
	if _, err := NewRaster(math.MaxInt, 2, 1, 64, SampleUint); err == nil {
		t.Error("overflowing raster accepted")
	}

	r, err := NewRaster(10, 2, 1, 1, SampleUint)
	if err != nil {
		t.Fatal(err)
	}
	if r.Stride != 2 || len(r.Pix) != 4 || r.Bounds() != image.Rect(0, 0, 10, 2) {
		t.Fatalf("1-bit raster layout: stride=%d len=%d", r.Stride, len(r.Pix))
	}
	r, err = NewRaster(3, 2, 3, 4, SampleUint)
	if err != nil {
		t.Fatal(err)
	}
	if r.Stride != 5 || len(r.Pix) != 10 { // ceil(3*3*4/8)=5
		t.Fatalf("RGB444 raster layout: stride=%d len=%d", r.Stride, len(r.Pix))
	}
	r, err = NewRaster(7, 3, 4, 16, SampleInt)
	if err != nil {
		t.Fatal(err)
	}
	if r.Stride != 7*4*2 || len(r.Pix) != r.Stride*3 {
		t.Fatalf("RGBA16 raster layout: stride=%d len=%d", r.Stride, len(r.Pix))
	}
	if r.Photometric != PhotoMinIsBlack || r.SampleFormat != SampleInt {
		t.Fatalf("unexpected defaults: %+v", r)
	}
}

func TestRasterSubBytePacking(t *testing.T) {
	// 4-bit, 1 sample per pixel: samples packed MSB-first, row padded.
	r, err := NewRaster(5, 2, 1, 4, SampleUint)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{1, 2, 3, 4, 5}
	for i, v := range want {
		r.SetRaw(i, 0, 0, uint64(v))
	}
	if r.Stride != 3 {
		t.Fatalf("stride = %d", r.Stride)
	}
	if got := r.Pix[:3]; got[0] != 0x12 || got[1] != 0x34 || got[2] != 0x50 {
		t.Fatalf("4-bit row bytes = % x", got)
	}
	for i, v := range want {
		if got := r.Raw(i, 0, 0); got != uint64(v) {
			t.Fatalf("Raw(%d) = %d, want %d", i, got, v)
		}
	}
	// Overwrite one nibble must not disturb neighbors.
	r.SetRaw(1, 0, 0, 0xf)
	if r.Pix[0] != 0x1f || r.Pix[1] != 0x34 || r.Pix[2] != 0x50 {
		t.Fatalf("after overwrite = % x", r.Pix[:3])
	}
	// Second row is independent.
	r.SetRaw(4, 1, 0, 0xa)
	if r.Pix[3] != 0x00 || r.Pix[5] != 0xa0 {
		t.Fatalf("row 1 bytes = % x", r.Pix[3:6])
	}

	// 2-bit values.
	r2, _ := NewRaster(3, 1, 1, 2, SampleUint)
	r2.SetRaw(0, 0, 0, 0)
	r2.SetRaw(1, 0, 0, 1)
	r2.SetRaw(2, 0, 0, 2)
	// bits: 00 01 10 00 -> 0x18
	if r2.Pix[0] != 0x18 {
		t.Fatalf("2-bit byte = %02x", r2.Pix[0])
	}
	if r2.Raw(0, 0, 0) != 0 || r2.Raw(1, 0, 0) != 1 || r2.Raw(2, 0, 0) != 2 {
		t.Fatal("2-bit Raw mismatch")
	}

	// 1-bit RGB across a row.
	r3, _ := NewRaster(3, 1, 3, 1, SampleUint)
	// samples: (1,0,0) (0,1,1) (1,0,1) -> bits 100 011 101 -> 0x8e
	r3.SetRaw(0, 0, 0, 1)
	r3.SetRaw(1, 0, 1, 1)
	r3.SetRaw(1, 0, 2, 1)
	r3.SetRaw(2, 0, 0, 1)
	r3.SetRaw(2, 0, 2, 1)
	if r3.Pix[0] != 0x8e {
		t.Fatalf("1-bit RGB byte = %02x", r3.Pix[0])
	}
	if r3.Raw(1, 0, 0) != 0 || r3.Raw(1, 0, 1) != 1 || r3.Raw(1, 0, 2) != 1 {
		t.Fatal("1-bit RGB raw mismatch")
	}
}

func TestRasterNumericAccess(t *testing.T) {
	// Unsigned 16-bit: raw & At.
	r, _ := NewRaster(3, 1, 2, 16, SampleUint)
	r.SetRaw(0, 0, 1, 0xbeef)
	if r.At(0, 0, 1) != 0xbeef {
		t.Fatalf("At = %v", r.At(0, 0, 1))
	}
	if got := binary.LittleEndian.Uint16(r.Pix[2:]); got != 0xbeef {
		t.Fatalf("Pix not little-endian uint16: %04x", got)
	}
	r.Set(1, 0, 0, 12.6) // rounds to nearest
	if r.Raw(1, 0, 0) != 13 {
		t.Fatalf("Set rounding = %d", r.Raw(1, 0, 0))
	}
	r.Set(1, 0, 1, -5) // clamps
	if r.Raw(1, 0, 1) != 0 {
		t.Fatalf("Set clamp low = %d", r.Raw(1, 0, 1))
	}
	r.Set(2, 0, 0, 1e9) // clamps
	if r.Raw(2, 0, 0) != 0xffff {
		t.Fatalf("Set clamp high = %d", r.Raw(2, 0, 0))
	}
	r.Set(2, 0, 1, math.NaN())
	if r.Raw(2, 0, 1) != 0 {
		t.Fatalf("Set NaN = %d", r.Raw(2, 0, 1))
	}

	// Signed 16-bit.
	rs, _ := NewRaster(2, 1, 1, 16, SampleInt)
	rs.SetRaw(0, 0, 0, 0xffff)
	if rs.At(0, 0, 0) != -1 {
		t.Fatalf("signed At = %v", rs.At(0, 0, 0))
	}
	rs.Set(1, 0, 0, -32768)
	if rs.At(1, 0, 0) != -32768 || rs.Raw(1, 0, 0) != 0x8000 {
		t.Fatalf("signed min: At=%v Raw=%x", rs.At(1, 0, 0), rs.Raw(1, 0, 0))
	}
	rs.Set(1, 0, 0, 1e9)
	if rs.At(1, 0, 0) != 32767 {
		t.Fatalf("signed clamp = %v", rs.At(1, 0, 0))
	}

	// Signed 8-bit and 32-bit.
	rs8, _ := NewRaster(1, 1, 1, 8, SampleInt)
	rs8.SetRaw(0, 0, 0, 0xfe)
	if rs8.At(0, 0, 0) != -2 {
		t.Fatalf("int8 At = %v", rs8.At(0, 0, 0))
	}
	rs32, _ := NewRaster(1, 1, 1, 32, SampleInt)
	rs32.Set(0, 0, 0, -123456.4)
	if rs32.At(0, 0, 0) != -123456 {
		t.Fatalf("int32 At = %v", rs32.At(0, 0, 0))
	}

	// Float 32/64 preserve bit patterns through Raw/SetRaw.
	rf, _ := NewRaster(2, 1, 1, 32, SampleFloat)
	rf.SetRaw(0, 0, 0, uint64(math.Float32bits(1.5)))
	if rf.At(0, 0, 0) != 1.5 {
		t.Fatalf("float32 At = %v", rf.At(0, 0, 0))
	}
	rf.Set(1, 0, 0, -2.25)
	if rf.Raw(1, 0, 0) != uint64(math.Float32bits(-2.25)) || rf.At(1, 0, 0) != -2.25 {
		t.Fatalf("float32 Set = %x %v", rf.Raw(1, 0, 0), rf.At(1, 0, 0))
	}
	rd, _ := NewRaster(1, 1, 1, 64, SampleFloat)
	rd.Set(0, 0, 0, math.Pi)
	if rd.At(0, 0, 0) != math.Pi {
		t.Fatalf("float64 At = %v", rd.At(0, 0, 0))
	}
	if got := binary.LittleEndian.Uint64(rd.Pix); got != math.Float64bits(math.Pi) {
		t.Fatalf("float64 Pix bits = %x", got)
	}

	// 64-bit unsigned raw round-trip and At precision.
	ru, _ := NewRaster(1, 1, 1, 64, SampleUint)
	ru.SetRaw(0, 0, 0, 0xffffffffffffffff)
	if ru.Raw(0, 0, 0) != math.MaxUint64 {
		t.Fatalf("uint64 raw = %x", ru.Raw(0, 0, 0))
	}
	ru.Set(0, 0, 0, 12345)
	if ru.Raw(0, 0, 0) != 12345 {
		t.Fatalf("uint64 Set = %d", ru.Raw(0, 0, 0))
	}

	// 8-bit unsigned with multiple samples is laid out chunky.
	r8, _ := NewRaster(2, 2, 3, 8, SampleUint)
	r8.Set(1, 1, 2, 200)
	if r8.Stride != 6 || r8.Pix[11] != 200 {
		t.Fatalf("chunky layout wrong: stride=%d pix=% x", r8.Stride, r8.Pix)
	}
}

func TestRasterCloneAndPanic(t *testing.T) {
	r, _ := NewRaster(2, 1, 1, 8, SampleUint)
	r.SetRaw(0, 0, 0, 7)
	r.ExtraSamples = []uint16{2}
	c := r.Clone()
	c.Pix[0] = 9
	c.ExtraSamples[0] = 1
	if r.Pix[0] != 7 || r.ExtraSamples[0] != 2 {
		t.Fatal("Clone shares backing storage")
	}

	defer func() {
		if recover() == nil {
			t.Error("expected panic for out-of-bounds sample")
		}
	}()
	r.Raw(2, 0, 0)
}
