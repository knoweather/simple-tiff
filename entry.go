package tiff

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

// Type 是 TIFF 字段类型，即 IFD 项里的第二个 16 位字。
//
// Type is a TIFF field type, the second 16-bit word of an IFD entry.
type Type uint16

// Size 返回类型 t 单个元素的字节数；未知类型返回 0。
//
// Size returns the byte size of one element of type t, or 0 if t is unknown.
func (t Type) Size() int {
	switch t {
	case TypeByte, TypeASCII, TypeSByte, TypeUndefined:
		return 1
	case TypeShort, TypeSShort:
		return 2
	case TypeLong, TypeSLong, TypeFloat, TypeIFD:
		return 4
	case TypeRational, TypeSRational, TypeDouble, TypeLong8, TypeSLong8, TypeIFD8:
		return 8
	}
	return 0
}

// unsigned 报告 t 是否无符号整数类型。
//
// unsigned reports whether t is an unsigned integer field type.
func (t Type) unsigned() bool {
	switch t {
	case TypeByte, TypeShort, TypeLong, TypeLong8, TypeIFD, TypeIFD8:
		return true
	}
	return false
}

// signed 报告 t 是否带符号整数类型。
//
// signed reports whether t is a signed integer field type.
func (t Type) signed() bool {
	switch t {
	case TypeSByte, TypeSShort, TypeSLong, TypeSLong8:
		return true
	}
	return false
}

// swap 原地把类型 t 的数值在小端与大端之间转换。按字节处理的类型不做转换；
// RATIONAL 按每个 4 字节分量分别交换。
//
// swap converts numeric values of type t between little and big endian in
// place. Byte-oriented types are left untouched; RATIONAL swaps each 4-byte
// component.
func (t Type) swap(v []byte) {
	switch t {
	case TypeShort, TypeSShort:
		for i := 0; i+2 <= len(v); i += 2 {
			v[i], v[i+1] = v[i+1], v[i]
		}
	case TypeLong, TypeSLong, TypeFloat, TypeIFD:
		for i := 0; i+4 <= len(v); i += 4 {
			v[i], v[i+1], v[i+2], v[i+3] = v[i+3], v[i+2], v[i+1], v[i]
		}
	case TypeRational, TypeSRational:
		// Two 32-bit components per element.
		for i := 0; i+4 <= len(v); i += 4 {
			v[i], v[i+1], v[i+2], v[i+3] = v[i+3], v[i+2], v[i+1], v[i]
		}
	case TypeDouble, TypeLong8, TypeSLong8, TypeIFD8:
		for i := 0; i+8 <= len(v); i += 8 {
			v[i], v[i+1], v[i+2], v[i+3], v[i+4], v[i+5], v[i+6], v[i+7] =
				v[i+7], v[i+6], v[i+5], v[i+4], v[i+3], v[i+2], v[i+1], v[i]
		}
	}
}

// Entry 是一个 IFD 标签。Value 保存原始值字节；数值类型在 Value 中一律按小端
// 存放，与文件字节序无关，Parse/WriteTo 负责自动换算。len(Value) 必须等于
// Count * Type.Size()。
//
// Entry is one IFD tag. Value holds the raw value bytes; numeric field types
// are always stored little-endian inside Value regardless of the file's byte
// order, so Parse/WriteTo swap to and from the on-disk order automatically.
// len(Value) must equal Count * Type.Size().
type Entry struct {
	Tag   uint16
	Type  Type
	Count uint64
	Value []byte
}

// Clone 返回 e 的深拷贝。
//
// Clone returns a deep copy of e.
func (e *Entry) Clone() Entry {
	c := *e
	c.Value = append([]byte(nil), e.Value...)
	return c
}

// elem 返回第 i 个元素的字节切片；下标越界、Count 不匹配或类型未知时返回 nil。
//
// elem returns the byte slice of element i, or nil if i is out of range or
// the entry's type is unknown.
func (e *Entry) elem(i int) []byte {
	size := e.Type.Size()
	if size == 0 || i < 0 || uint64(i) >= e.Count || len(e.Value) < size {
		return nil
	}
	// Bounding i before multiplying keeps off from overflowing.
	if uint64(i) > uint64(len(e.Value)-size)/uint64(size) {
		return nil
	}
	off := i * size
	return e.Value[off : off+size]
}

// UintAt 返回无符号整数字段（BYTE、SHORT、LONG、LONG8、IFD、IFD8）的第 i 个元素。
//
// UintAt returns element i of an unsigned integer field (BYTE, SHORT, LONG,
// LONG8, IFD, IFD8).
func (e *Entry) UintAt(i int) (uint64, bool) {
	b := e.elem(i)
	if b == nil {
		return 0, false
	}
	switch e.Type {
	case TypeByte:
		return uint64(b[0]), true
	case TypeShort:
		return uint64(binary.LittleEndian.Uint16(b)), true
	case TypeLong, TypeIFD:
		return uint64(binary.LittleEndian.Uint32(b)), true
	case TypeLong8, TypeIFD8:
		return binary.LittleEndian.Uint64(b), true
	}
	return 0, false
}

// IntAt 返回带符号整数字段（SBYTE、SSHORT、SLONG、SLONG8）的第 i 个元素。
//
// IntAt returns element i of a signed integer field (SBYTE, SSHORT, SLONG,
// SLONG8).
func (e *Entry) IntAt(i int) (int64, bool) {
	b := e.elem(i)
	if b == nil {
		return 0, false
	}
	switch e.Type {
	case TypeSByte:
		return int64(int8(b[0])), true
	case TypeSShort:
		return int64(int16(binary.LittleEndian.Uint16(b))), true
	case TypeSLong:
		return int64(int32(binary.LittleEndian.Uint32(b))), true
	case TypeSLong8:
		return int64(binary.LittleEndian.Uint64(b)), true
	}
	return 0, false
}

// FloatAt 把第 i 个元素转成 float64，接受所有数值类型：整数、有理数
// （分子/分母）以及 IEEE float/double。
//
// FloatAt returns element i as a float64. It accepts every numeric field
// type: integer, rational (numerator/denominator) and IEEE float/double.
func (e *Entry) FloatAt(i int) (float64, bool) {
	b := e.elem(i)
	if b == nil {
		return 0, false
	}
	switch e.Type {
	case TypeByte:
		return float64(b[0]), true
	case TypeShort:
		return float64(binary.LittleEndian.Uint16(b)), true
	case TypeLong, TypeIFD:
		return float64(binary.LittleEndian.Uint32(b)), true
	case TypeLong8, TypeIFD8:
		return float64(binary.LittleEndian.Uint64(b)), true
	case TypeSByte:
		return float64(int8(b[0])), true
	case TypeSShort:
		return float64(int16(binary.LittleEndian.Uint16(b))), true
	case TypeSLong:
		return float64(int32(binary.LittleEndian.Uint32(b))), true
	case TypeSLong8:
		return float64(int64(binary.LittleEndian.Uint64(b))), true
	case TypeRational:
		return float64(binary.LittleEndian.Uint32(b[0:4])) / float64(binary.LittleEndian.Uint32(b[4:8])), true
	case TypeSRational:
		return float64(int32(binary.LittleEndian.Uint32(b[0:4]))) / float64(int32(binary.LittleEndian.Uint32(b[4:8]))), true
	case TypeFloat:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b))), true
	case TypeDouble:
		return math.Float64frombits(binary.LittleEndian.Uint64(b)), true
	}
	return 0, false
}

// String 把值当文本返回，在第一个 NUL 字节处截断，用于 ASCII 字段。
//
// String returns the value as text, truncated at the first NUL byte; it is
// meant for ASCII fields.
func (e *Entry) String() string {
	b := e.Value
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// valid 检查 e 的类型、长度与 Count 是否自洽。
//
// valid reports whether e is internally consistent.
func (e *Entry) valid() error {
	size := e.Type.Size()
	if size == 0 {
		return fmt.Errorf("%w: tag %d: unknown field type %d", ErrInvalidEntry, e.Tag, uint16(e.Type))
	}
	if uint64(len(e.Value))%uint64(size) != 0 {
		return fmt.Errorf("%w: tag %d: value length %d is not a multiple of %d", ErrInvalidEntry, e.Tag, len(e.Value), size)
	}
	if e.Count != uint64(len(e.Value))/uint64(size) {
		return fmt.Errorf("%w: tag %d: count %d does not match value length %d", ErrInvalidEntry, e.Tag, e.Count, len(e.Value))
	}
	return nil
}

// checkUint 检查 v 是否在无符号整数类型 t 的取值范围内。
//
// checkUint verifies that v fits the unsigned integer type t.
func checkUint(t Type, v uint64) error {
	max := uint64(math.MaxUint64)
	switch t {
	case TypeByte:
		max = math.MaxUint8
	case TypeShort:
		max = math.MaxUint16
	case TypeLong, TypeIFD:
		max = math.MaxUint32
	}
	if v > max {
		return fmt.Errorf("%w: value %d overflows %v", ErrInvalidEntry, v, t)
	}
	return nil
}

// putUintLE 按类型 t 的小端规范编码把 v 写入 b。
//
// putUintLE stores v in b using the little-endian canonical encoding of type t.
func putUintLE(b []byte, t Type, v uint64) {
	switch t {
	case TypeByte, TypeSByte:
		b[0] = byte(v)
	case TypeShort, TypeSShort:
		binary.LittleEndian.PutUint16(b, uint16(v))
	case TypeLong, TypeSLong, TypeFloat, TypeIFD:
		binary.LittleEndian.PutUint32(b, uint32(v))
	default:
		binary.LittleEndian.PutUint64(b, v)
	}
}

// NewUintEntry 构造无符号整数类型的 Entry。
//
// NewUintEntry builds an Entry of an unsigned integer type.
func NewUintEntry(tag uint16, typ Type, vals ...uint64) (Entry, error) {
	if !typ.unsigned() {
		return Entry{}, fmt.Errorf("%w: tag %d: %v is not an unsigned integer type", ErrInvalidEntry, tag, typ)
	}
	size := typ.Size()
	v := make([]byte, len(vals)*size)
	for i, x := range vals {
		if err := checkUint(typ, x); err != nil {
			return Entry{}, fmt.Errorf("tag %d: %w", tag, err)
		}
		putUintLE(v[i*size:], typ, x)
	}
	return Entry{Tag: tag, Type: typ, Count: uint64(len(vals)), Value: v}, nil
}

// NewIntEntry 构造带符号整数类型的 Entry。
//
// NewIntEntry builds an Entry of a signed integer type.
func NewIntEntry(tag uint16, typ Type, vals ...int64) (Entry, error) {
	if !typ.signed() {
		return Entry{}, fmt.Errorf("%w: tag %d: %v is not a signed integer type", ErrInvalidEntry, tag, typ)
	}
	size := typ.Size()
	v := make([]byte, len(vals)*size)
	for i, x := range vals {
		var lo, hi int64
		switch typ {
		case TypeSByte:
			lo, hi = math.MinInt8, math.MaxInt8
		case TypeSShort:
			lo, hi = math.MinInt16, math.MaxInt16
		case TypeSLong:
			lo, hi = math.MinInt32, math.MaxInt32
		case TypeSLong8:
			lo, hi = math.MinInt64, math.MaxInt64
		}
		if x < lo || x > hi {
			return Entry{}, fmt.Errorf("%w: tag %d: value %d overflows %v", ErrInvalidEntry, tag, x, typ)
		}
		putUintLE(v[i*size:], typ, uint64(x))
	}
	return Entry{Tag: tag, Type: typ, Count: uint64(len(vals)), Value: v}, nil
}

// NewFloatEntry 构造 FLOAT 或 DOUBLE 类型的 Entry。
//
// NewFloatEntry builds an Entry of type FLOAT or DOUBLE.
func NewFloatEntry(tag uint16, typ Type, vals ...float64) (Entry, error) {
	if typ != TypeFloat && typ != TypeDouble {
		return Entry{}, fmt.Errorf("%w: tag %d: %v is not FLOAT or DOUBLE", ErrInvalidEntry, tag, typ)
	}
	size := typ.Size()
	v := make([]byte, len(vals)*size)
	for i, x := range vals {
		if typ == TypeFloat {
			putUintLE(v[i*size:], TypeLong, uint64(math.Float32bits(float32(x))))
		} else {
			putUintLE(v[i*size:], TypeLong8, math.Float64bits(x))
		}
	}
	return Entry{Tag: tag, Type: typ, Count: uint64(len(vals)), Value: v}, nil
}

// NewRationalEntry 用分子/分母对构造 RATIONAL 或 SRATIONAL 类型的 Entry。
//
// NewRationalEntry builds an Entry of type RATIONAL or SRATIONAL from
// numerator/denominator pairs.
func NewRationalEntry(tag uint16, typ Type, pairs ...[2]int64) (Entry, error) {
	if typ != TypeRational && typ != TypeSRational {
		return Entry{}, fmt.Errorf("%w: tag %d: %v is not RATIONAL or SRATIONAL", ErrInvalidEntry, tag, typ)
	}
	v := make([]byte, len(pairs)*8)
	for i, p := range pairs {
		if typ == TypeRational {
			if p[0] < 0 || p[0] > math.MaxUint32 || p[1] < 0 || p[1] > math.MaxUint32 {
				return Entry{}, fmt.Errorf("%w: tag %d: rational %d/%d overflows uint32", ErrInvalidEntry, tag, p[0], p[1])
			}
		} else if p[0] < math.MinInt32 || p[0] > math.MaxInt32 || p[1] < math.MinInt32 || p[1] > math.MaxInt32 {
			return Entry{}, fmt.Errorf("%w: tag %d: rational %d/%d overflows int32", ErrInvalidEntry, tag, p[0], p[1])
		}
		binary.LittleEndian.PutUint32(v[i*8:], uint32(p[0]))
		binary.LittleEndian.PutUint32(v[i*8+4:], uint32(p[1]))
	}
	return Entry{Tag: tag, Type: typ, Count: uint64(len(pairs)), Value: v}, nil
}

// NewStringEntry 构造以 NUL 结尾的 ASCII Entry；s 不能含 NUL。
//
// NewStringEntry builds a NUL-terminated ASCII entry; s must not contain NUL.
func NewStringEntry(tag uint16, s string) Entry {
	v := make([]byte, len(s)+1)
	copy(v, s)
	return Entry{Tag: tag, Type: TypeASCII, Count: uint64(len(v)), Value: v}
}

// NewBytesEntry 用规范小端数值编码的原始字节构造 Entry；len(raw) 必须是 typ.Size() 的整数倍。
//
// NewBytesEntry builds an Entry from raw value bytes in canonical
// little-endian numeric encoding; len(raw) must be a multiple of typ.Size().
func NewBytesEntry(tag uint16, typ Type, raw []byte) (Entry, error) {
	size := typ.Size()
	if size == 0 {
		return Entry{}, fmt.Errorf("%w: tag %d: unknown field type %d", ErrInvalidEntry, tag, uint16(typ))
	}
	if len(raw)%size != 0 {
		return Entry{}, fmt.Errorf("%w: tag %d: value length %d is not a multiple of %d", ErrInvalidEntry, tag, len(raw), size)
	}
	return Entry{Tag: tag, Type: typ, Count: uint64(len(raw) / size), Value: append([]byte(nil), raw...)}, nil
}

// NewUndefinedEntry 用不透明字节构造 UNDEFINED Entry。
//
// NewUndefinedEntry builds an UNDEFINED entry from opaque bytes.
func NewUndefinedEntry(tag uint16, raw []byte) Entry {
	return Entry{Tag: tag, Type: TypeUndefined, Count: uint64(len(raw)), Value: append([]byte(nil), raw...)}
}
