package tiff

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
)

// 解析不可信输入时使用的安全上限。
//
// Safety limits applied while parsing untrusted input.
const (
	maxIFDDepth        = 16
	maxIFDs            = 1 << 16
	maxIFDEntries      = 1 << 16
	maxEntryValueBytes = 1 << 26 // 64 MiB per tag value
)

// 像素块载荷的种类。
//
// Block payload kinds.
const (
	blockNone   uint8 = 0
	blockStrips uint8 = 'S'
	blockTiles  uint8 = 'T'
)

// File 是解析后的 TIFF 容器：字节序、经典/BigTIFF 标志、顶层 IFD 链和来源
// ReaderAt（NewFile 造出来的文件为 nil）。
//
// 整文件回写时，没改过的标签值字节与条带/瓦片载荷逐字节保留，只重新计算数据
// 偏移（条带/瓦片偏移数组和 IFD 指针标签）。
//
// File is a parsed TIFF container: a byte order, the classic/BigTIFF flag,
// the top-level IFD chain and the source (nil for files built with NewFile).
//
// Whole-file rewrites keep every untouched tag's value bytes and every
// untouched strip/tile payload byte-for-byte identical; only data offsets
// (strip/tile offset arrays and IFD pointer tags) are recomputed.
type File struct {
	Order   Order
	BigTIFF bool
	IFDs    []*IFD

	src io.ReaderAt
}

// IFD 是一个图像文件目录。Entries 对应盘上的标签列表；SubIFDs、ExifIFD、
// GPSIFD、InteropIFD 由指针标签（330、34665、34853、40965）解析出来，写文件
// 时重新生成。
//
// IFD is one image file directory. Entries mirror the on-disk tag list;
// SubIFDs, ExifIFD, GPSIFD and InteropIFD are resolved from pointer tags
// (330, 34665, 34853, 40965) and re-emitted when the file is written.
type IFD struct {
	File       *File
	Offset     uint64 // offset in the parsed source, 0 for new IFDs
	Entries    []Entry
	SubIFDs    []*IFD
	ExifIFD    *IFD
	GPSIFD     *IFD
	InteropIFD *IFD

	blockKind uint8
	blocks    [][]byte
	blocksSet bool
}

// NewFile 创建一个空文件，可继续用 NewIFD 加页。
//
// NewFile creates an empty synthetic file ready for NewIFD.
func NewFile(order Order, bigTIFF bool) *File {
	return &File{Order: order, BigTIFF: bigTIFF}
}

// NewIFD 在文件顶层 IFD 链尾部追加并返回一个新的空 IFD。
//
// NewIFD appends and returns a new empty IFD in the file's top-level chain.
func (f *File) NewIFD() *IFD {
	ifd := &IFD{File: f}
	f.IFDs = append(f.IFDs, ifd)
	return ifd
}

// Parse 从 r 读取 TIFF 头和全部 IFD（含 SubIFD 以及 Exif、GPS、Interop IFD）。
// 像素载荷不在这里读取，解码或回写时按需从 r 加载。
//
// Parse reads the TIFF header and every IFD (including SubIFDs and Exif, GPS
// and Interop IFDs) from r. Pixel payloads are not read; they are loaded on
// demand from r when decoding or rewriting.
func Parse(r io.ReaderAt) (*File, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrNotTIFF)
	}
	var hdr [16]byte
	if _, err := readFullAt(r, 0, hdr[:8]); err != nil {
		return nil, fmt.Errorf("%w: reading header: %v", ErrNotTIFF, err)
	}
	var order Order
	switch string(hdr[:2]) {
	case "II":
		order = LittleEndian
	case "MM":
		order = BigEndian
	default:
		return nil, fmt.Errorf("%w: byte-order marker %q is neither II nor MM", ErrNotTIFF, hdr[:2])
	}
	bo := order.byteOrder()
	version := bo.Uint16(hdr[2:4])
	f := &File{Order: order, src: r}
	var first uint64
	switch version {
	case 42:
		first = uint64(bo.Uint32(hdr[4:8]))
	case 43:
		if _, err := readFullAt(r, 8, hdr[8:16]); err != nil {
			return nil, fmt.Errorf("%w: reading BigTIFF header: %v", ErrNotTIFF, err)
		}
		if offSize := bo.Uint16(hdr[4:6]); offSize != 8 {
			return nil, fmt.Errorf("%w: BigTIFF offset size is %d, want 8", ErrCorrupt, offSize)
		}
		if res := bo.Uint16(hdr[6:8]); res != 0 {
			return nil, fmt.Errorf("%w: BigTIFF reserved field is %d, want 0", ErrCorrupt, res)
		}
		f.BigTIFF = true
		first = bo.Uint64(hdr[8:16])
	default:
		return nil, fmt.Errorf("%w: unknown TIFF version %d", ErrNotTIFF, version)
	}
	p := &parser{f: f, r: r, seen: make(map[uint64]bool)}
	off := first
	for off != 0 {
		ifd, next, err := p.parseIFD(off, 0)
		if err != nil {
			return nil, err
		}
		f.IFDs = append(f.IFDs, ifd)
		off = next
	}
	return f, nil
}

// ParseBytes 解析内存里的 TIFF 数据。
//
// ParseBytes parses a TIFF held in memory.
func ParseBytes(data []byte) (*File, error) {
	return Parse(bytes.NewReader(data))
}

type parser struct {
	f    *File
	r    io.ReaderAt
	seen map[uint64]bool
}

func (p *parser) corrupt(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrCorrupt}, args...)...)
}

func (p *parser) headerSize() uint64 {
	if p.f.BigTIFF {
		return 16
	}
	return 8
}

// parseIFD 解析 off 处的单个 IFD 及其子 IFD，并返回项里记录的下一个 IFD 偏移。
//
// parseIFD parses the single IFD at off (and its child IFDs) and also
// returns the next-IFD offset stored in it.
func (p *parser) parseIFD(off uint64, depth int) (*IFD, uint64, error) {
	if depth > maxIFDDepth {
		return nil, 0, p.corrupt("IFD nesting deeper than %d", maxIFDDepth)
	}
	if off < p.headerSize() || off > math.MaxInt64 {
		return nil, 0, p.corrupt("IFD offset %d out of range", off)
	}
	if p.seen[off] {
		return nil, 0, p.corrupt("IFD offset %d referenced twice (cycle)", off)
	}
	if len(p.seen) >= maxIFDs {
		return nil, 0, p.corrupt("more than %d IFDs", maxIFDs)
	}
	p.seen[off] = true

	bo := p.f.Order.byteOrder()
	cntSize, entrySize, nextSize, inlineLimit := 2, 12, 4, 4
	if p.f.BigTIFF {
		cntSize, entrySize, nextSize, inlineLimit = 8, 20, 8, 8
	}
	cntBuf, err := readFullAt(p.r, off, make([]byte, cntSize))
	if err != nil {
		return nil, 0, p.corrupt("reading IFD entry count at %d: %v", off, err)
	}
	var count uint64
	if p.f.BigTIFF {
		count = bo.Uint64(cntBuf)
	} else {
		count = uint64(bo.Uint16(cntBuf))
	}
	if count > maxIFDEntries {
		return nil, 0, p.corrupt("IFD at %d has %d entries", off, count)
	}
	restSize := count*uint64(entrySize) + uint64(nextSize)
	if restSize > uint64(maxIFDEntries)*uint64(entrySize)+uint64(nextSize) {
		return nil, 0, p.corrupt("IFD at %d entry table too large", off)
	}
	table, err := readFullAt(p.r, off+uint64(cntSize), make([]byte, int(restSize)))
	if err != nil {
		return nil, 0, p.corrupt("reading IFD entries at %d: %v", off, err)
	}

	entries := make([]Entry, 0, count)
	pos := 0
	for i := uint64(0); i < count; i++ {
		ent := table[pos : pos+entrySize]
		pos += entrySize
		tag := bo.Uint16(ent[0:2])
		typ := Type(bo.Uint16(ent[2:4]))
		size := typ.Size()
		if size == 0 {
			return nil, 0, p.corrupt("IFD at %d tag %d: unknown field type %d", off, tag, uint16(typ))
		}
		var n uint64
		var field []byte
		if p.f.BigTIFF {
			n = bo.Uint64(ent[4:12])
			field = ent[12:20]
		} else {
			n = uint64(bo.Uint32(ent[4:8]))
			field = ent[8:12]
		}
		if n > math.MaxUint64/uint64(size) {
			return nil, 0, p.corrupt("IFD at %d tag %d: value count overflow", off, tag)
		}
		total := n * uint64(size)
		if total > maxEntryValueBytes {
			return nil, 0, p.corrupt("IFD at %d tag %d: value of %d bytes exceeds limit", off, tag, total)
		}
		var val []byte
		if total <= uint64(inlineLimit) {
			val = append([]byte(nil), field[:total]...)
		} else {
			var voff uint64
			if p.f.BigTIFF {
				voff = bo.Uint64(field)
			} else {
				voff = uint64(bo.Uint32(field))
			}
			if voff == 0 || voff > math.MaxInt64 {
				return nil, 0, p.corrupt("IFD at %d tag %d: invalid value offset %d", off, tag, voff)
			}
			val, err = readFullAt(p.r, voff, make([]byte, int(total)))
			if err != nil {
				return nil, 0, p.corrupt("IFD at %d tag %d: reading %d value bytes at %d: %v", off, tag, total, voff, err)
			}
		}
		// Canonicalize numeric values to little-endian in memory.
		if p.f.Order == BigEndian {
			typ.swap(val)
		}
		entries = append(entries, Entry{Tag: tag, Type: typ, Count: n, Value: val})
	}
	var next uint64
	if p.f.BigTIFF {
		next = bo.Uint64(table[pos : pos+8])
	} else {
		next = uint64(bo.Uint32(table[pos : pos+4]))
	}

	ifd := &IFD{File: p.f, Offset: off, Entries: entries}
	for i := range entries {
		e := &entries[i]
		switch e.Tag {
		case TagSubIFDs:
			const maxSubIFDs = 4096
			if e.Count > maxSubIFDs {
				return nil, 0, p.corrupt("IFD at %d tag SubIFDs: count %d exceeds %d", off, e.Count, maxSubIFDs)
			}
			for j := 0; j < int(e.Count); j++ {
				co, ok := e.UintAt(j)
				if !ok {
					return nil, 0, p.corrupt("IFD at %d tag SubIFDs: non-integer pointer type %v", off, e.Type)
				}
				if co == 0 {
					continue
				}
				child, _, err := p.parseIFD(co, depth+1)
				if err != nil {
					return nil, 0, err
				}
				ifd.SubIFDs = append(ifd.SubIFDs, child)
			}
		case TagExifIFD, TagGPSIFD, TagInteropIFD:
			if e.Count == 0 {
				continue
			}
			co, ok := e.UintAt(0)
			if !ok {
				return nil, 0, p.corrupt("IFD at %d tag %s: non-integer pointer type %v", off, TagName(e.Tag), e.Type)
			}
			if co == 0 {
				continue
			}
			child, _, err := p.parseIFD(co, depth+1)
			if err != nil {
				return nil, 0, err
			}
			switch e.Tag {
			case TagExifIFD:
				ifd.ExifIFD = child
			case TagGPSIFD:
				ifd.GPSIFD = child
			default:
				ifd.InteropIFD = child
			}
		}
	}
	return ifd, next, nil
}

// byteOrder 把 Order 映射到 encoding/binary 的字节序。
//
// byteOrder maps Order to encoding/binary.
func (o Order) byteOrder() binary.ByteOrder {
	if o == BigEndian {
		return binary.BigEndian
	}
	return binary.LittleEndian
}

// readFullAt 从 off 读取 len(buf) 字节；读取不足时返回错误。
//
// readFullAt reads exactly len(buf) bytes at off; a short read is an error.
func readFullAt(r io.ReaderAt, off uint64, buf []byte) ([]byte, error) {
	n := len(buf)
	if n == 0 {
		return buf, nil
	}
	if off > math.MaxInt64 || uint64(n) > math.MaxInt64-off {
		return nil, fmt.Errorf("%w: read range overflow at offset %d", ErrCorrupt, off)
	}
	if got, err := r.ReadAt(buf, int64(off)); err != nil && got < n {
		return nil, err
	}
	return buf, nil
}

// Get 返回 tag 对应的项，不存在返回 nil。返回的 Entry 只读。
//
// Get returns the entry for tag, or nil. The returned Entry is read-only.
func (ifd *IFD) Get(tag uint16) *Entry {
	for i := range ifd.Entries {
		if ifd.Entries[i].Tag == tag {
			return &ifd.Entries[i]
		}
	}
	return nil
}

// Has 报告 IFD 是否含有 tag。
//
// Has reports whether the IFD contains tag.
func (ifd *IFD) Has(tag uint16) bool { return ifd.Get(tag) != nil }

// Uint 返回无符号整数标签的第一个值。
//
// Uint returns the first value of an unsigned integer tag.
func (ifd *IFD) Uint(tag uint16) (uint64, bool) {
	e := ifd.Get(tag)
	if e == nil {
		return 0, false
	}
	return e.UintAt(0)
}

// Int 返回带符号整数标签的第一个值。
//
// Int returns the first value of a signed integer tag.
func (ifd *IFD) Int(tag uint16) (int64, bool) {
	e := ifd.Get(tag)
	if e == nil {
		return 0, false
	}
	return e.IntAt(0)
}

// Float 把任意数值标签的第一个值转成 float64。
//
// Float returns the first value of any numeric tag as float64.
func (ifd *IFD) Float(tag uint16) (float64, bool) {
	e := ifd.Get(tag)
	if e == nil {
		return 0, false
	}
	return e.FloatAt(0)
}

// Uints 返回无符号整数标签的全部值。
//
// Uints returns all values of an unsigned integer tag.
func (ifd *IFD) Uints(tag uint16) ([]uint64, bool) {
	e := ifd.Get(tag)
	if e == nil {
		return nil, false
	}
	if e.Count > uint64(math.MaxInt) {
		return nil, false
	}
	out := make([]uint64, e.Count)
	for i := range out {
		v, ok := e.UintAt(i)
		if !ok {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

// Floats 把任意数值标签的全部值转成 float64。
//
// Floats returns all values of any numeric tag as float64.
func (ifd *IFD) Floats(tag uint16) ([]float64, bool) {
	e := ifd.Get(tag)
	if e == nil {
		return nil, false
	}
	if e.Count > uint64(math.MaxInt) {
		return nil, false
	}
	out := make([]float64, e.Count)
	for i := range out {
		v, ok := e.FloatAt(i)
		if !ok {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

// String 返回 ASCII 标签的文本（到第一个 NUL 为止）。
//
// String returns the text of an ASCII tag (up to the first NUL).
func (ifd *IFD) String(tag uint16) (string, bool) {
	e := ifd.Get(tag)
	if e == nil || e.Type != TypeASCII {
		return "", false
	}
	return e.String(), true
}

// Raw 返回标签规范值字节的拷贝。
//
// Raw returns a copy of the canonical value bytes of tag.
func (ifd *IFD) Raw(tag uint16) ([]byte, bool) {
	e := ifd.Get(tag)
	if e == nil {
		return nil, false
	}
	return append([]byte(nil), e.Value...), true
}

// putEntry 原位替换已有标签，没有就追加新项。
//
// putEntry replaces an existing tag in place or appends a new entry.
func (ifd *IFD) putEntry(e Entry) {
	e.Value = append([]byte(nil), e.Value...)
	for i := range ifd.Entries {
		if ifd.Entries[i].Tag == e.Tag {
			ifd.Entries[i] = e
			return
		}
	}
	ifd.Entries = append(ifd.Entries, e)
}

// SetEntry 校验并保存 e，替换同 tag 的已有项。指针标签 SubIFDs、ExifIFD、
// GPSIFD、InteropIFD 会返回 ErrInvalidEntry：它们由对应的 *IFD 字段
// （SubIFDs、ExifIFD、GPSIFD、InteropIFD）决定，写文件时自动生成。
//
// SetEntry validates and stores e, replacing any existing entry with the
// same tag. The pointer tags SubIFDs, ExifIFD, GPSIFD and InteropIFD are
// rejected with ErrInvalidEntry: set the matching *IFD field (SubIFDs,
// ExifIFD, GPSIFD, InteropIFD) and the writer emits the tag itself.
func (ifd *IFD) SetEntry(e Entry) error {
	if isPointerTag(e.Tag) {
		return fmt.Errorf("%w: tag %s is written from its IFD field; assign the field instead", ErrInvalidEntry, TagName(e.Tag))
	}
	if err := e.valid(); err != nil {
		return err
	}
	ifd.putEntry(e)
	return nil
}

// isPointerTag 报告 tag 是否是由子 IFD 字段生成的指针标签，而不是普通项。
//
// isPointerTag reports whether tag is an IFD pointer emitted from a child
// field rather than stored as a plain entry.
func isPointerTag(tag uint16) bool {
	switch tag {
	case TagSubIFDs, TagExifIFD, TagGPSIFD, TagInteropIFD:
		return true
	}
	return false
}

// Delete 从内存标签列表中删除 tag，并返回它原先是否存在；删除指针标签时会同时断开对应的子 IFD。
//
// Delete removes tag from the in-memory tag list and reports whether it was
// present. Deleting a pointer tag also detaches its child IFD.
func (ifd *IFD) Delete(tag uint16) bool {
	found := false
	out := ifd.Entries[:0]
	for _, e := range ifd.Entries {
		if e.Tag == tag {
			if !found {
				found = true
				continue
			}
		}
		out = append(out, e)
	}
	if found {
		ifd.Entries = out
	}
	switch tag {
	case TagSubIFDs:
		ifd.SubIFDs = nil
	case TagExifIFD:
		ifd.ExifIFD = nil
	case TagGPSIFD:
		ifd.GPSIFD = nil
	case TagInteropIFD:
		ifd.InteropIFD = nil
	}
	return found
}

// SetUint 保存单个无符号整数值：已有无符号类型能容纳该值就沿用，否则加宽类型；新标签根据数值选择 SHORT、LONG 或 LONG8。
//
// SetUint stores a single unsigned integer value, preserving the existing
// unsigned integer type (and widening it when the value no longer fits) or
// choosing SHORT, LONG or LONG8 for a new tag.
func (ifd *IFD) SetUint(tag uint16, v uint64) {
	typ := TypeShort
	if v > math.MaxUint32 {
		typ = TypeLong8
	} else if v > math.MaxUint16 {
		typ = TypeLong
	}
	if e := ifd.Get(tag); e != nil && e.Type.unsigned() {
		typ = widenUint(e.Type, v)
	}
	e, err := NewUintEntry(tag, typ, v)
	if err != nil {
		panic(err) // unreachable: widenUint always picks a fitting type
	}
	ifd.putEntry(e)
}

func widenUint(t Type, v uint64) Type {
	switch t {
	case TypeByte:
		if v > math.MaxUint8 {
			t = TypeShort
		}
		if v <= math.MaxUint8 {
			return TypeByte
		}
		fallthrough
	case TypeShort:
		if v > math.MaxUint16 {
			t = TypeLong
		}
		if v <= math.MaxUint16 {
			return TypeShort
		}
		fallthrough
	case TypeLong, TypeIFD:
		if v > math.MaxUint32 {
			return TypeLong8
		}
		if t == TypeIFD {
			return TypeIFD
		}
		return TypeLong
	case TypeLong8, TypeIFD8:
		return t
	}
	return TypeLong8
}

// SetUints 按指定字段类型保存多个无符号整数值。
//
// SetUints stores unsigned integer values with an explicit field type.
func (ifd *IFD) SetUints(tag uint16, typ Type, vals ...uint64) error {
	e, err := NewUintEntry(tag, typ, vals...)
	if err != nil {
		return err
	}
	ifd.putEntry(e)
	return nil
}

// SetString 保存以 NUL 结尾的 ASCII 字符串。
//
// SetString stores a NUL-terminated ASCII string.
func (ifd *IFD) SetString(tag uint16, s string) {
	ifd.putEntry(NewStringEntry(tag, s))
}

// SetBytes 保存规范小端数值字节。
//
// SetBytes stores raw value bytes in canonical little-endian numeric order.
func (ifd *IFD) SetBytes(tag uint16, typ Type, raw []byte) error {
	e, err := NewBytesEntry(tag, typ, raw)
	if err != nil {
		return err
	}
	ifd.putEntry(e)
	return nil
}

// IsTiled 报告 IFD 的像素是否以瓦片存放。
//
// IsTiled reports whether the IFD's pixel payload is stored as tiles.
func (ifd *IFD) IsTiled() bool {
	if ifd.blocksSet {
		return ifd.blockKind == blockTiles
	}
	return ifd.Has(TagTileOffsets) || ifd.Has(TagTileByteCounts)
}

// SetStrips 用条带块替换像素载荷（压缩或原始数据，按本 IFD 的压缩/预测器标签
// 解释），并清掉条带与瓦片布局标签；WriteTo 会重新生成 StripOffsets、
// StripByteCounts 和默认 RowsPerStrip。块只引用不拷贝。
//
// SetStrips replaces the pixel payload with strip blocks (compressed or raw,
// as laid out by the IFD's compression/predictor tags) and clears the strip
// and tile layout tags; WriteTo regenerates StripOffsets, StripByteCounts and
// a default RowsPerStrip. The blocks are referenced, not copied.
func (ifd *IFD) SetStrips(blocks [][]byte) {
	ifd.blocks = blocks
	ifd.blockKind = blockStrips
	ifd.blocksSet = true
	for _, t := range []uint16{TagStripOffsets, TagStripByteCounts, TagRowsPerStrip, TagTileWidth, TagTileLength, TagTileOffsets, TagTileByteCounts} {
		ifd.deleteEntry(t)
	}
}

// SetTiles 用瓦片块替换像素载荷；WriteTo 重新生成 TileOffsets 与 TileByteCounts。
// TileWidth 和 TileLength 由调用方设置，这里不修改。块数据只被引用，不复制。
//
// SetTiles replaces the pixel payload with tile blocks; WriteTo regenerates
// TileOffsets and TileByteCounts. TileWidth and TileLength must be set by the
// caller and are left untouched. The blocks are referenced, not copied.
func (ifd *IFD) SetTiles(blocks [][]byte) {
	ifd.blocks = blocks
	ifd.blockKind = blockTiles
	ifd.blocksSet = true
	for _, t := range []uint16{TagStripOffsets, TagStripByteCounts, TagRowsPerStrip, TagTileOffsets, TagTileByteCounts} {
		ifd.deleteEntry(t)
	}
}

// deleteEntry 只删除 tag 对应的项，不修改子 IFD 字段。
//
// deleteEntry removes entries with tag without touching child IFD fields.
func (ifd *IFD) deleteEntry(tag uint16) {
	out := ifd.Entries[:0]
	for _, e := range ifd.Entries {
		if e.Tag != tag {
			out = append(out, e)
		}
	}
	ifd.Entries = out
}

// StripData 返回条带载荷：有 SetStrips 替换块就用替换块，否则从解析来源惰性
// 读取。返回的切片归 IFD 所有，不要修改。
//
// StripData returns the strip payloads: the replacement blocks from SetStrips
// if any, otherwise the blocks read lazily from the parsed source. The
// returned slices are owned by the IFD and must not be modified.
func (ifd *IFD) StripData() ([][]byte, error) {
	if ifd.blocksSet {
		if ifd.blockKind != blockStrips {
			return nil, fmt.Errorf("%w: IFD holds tile blocks, not strips", ErrInvalidEntry)
		}
		return ifd.blocks, nil
	}
	return ifd.readBlocks(TagStripOffsets, TagStripByteCounts)
}

// TileData 返回瓦片载荷：有 SetTiles 替换块就用替换块，否则从解析来源惰性
// 读取。返回的切片归 IFD 所有，不要修改。
//
// TileData returns the tile payloads: the replacement blocks from SetTiles
// if any, otherwise the blocks read lazily from the parsed source. The
// returned slices are owned by the IFD and must not be modified.
func (ifd *IFD) TileData() ([][]byte, error) {
	if ifd.blocksSet {
		if ifd.blockKind != blockTiles {
			return nil, fmt.Errorf("%w: IFD holds strip blocks, not tiles", ErrInvalidEntry)
		}
		return ifd.blocks, nil
	}
	return ifd.readBlocks(TagTileOffsets, TagTileByteCounts)
}

// readBlocks 从解析来源读取原始块载荷。
//
// readBlocks reads the original block payloads from the parsed source.
func (ifd *IFD) readBlocks(offTag, cntTag uint16) ([][]byte, error) {
	if !ifd.Has(offTag) || !ifd.Has(cntTag) {
		return nil, fmt.Errorf("%w: IFD is missing %s or %s", ErrCorrupt, TagName(offTag), TagName(cntTag))
	}
	offs, ok1 := ifd.Uints(offTag)
	cnts, ok2 := ifd.Uints(cntTag)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("%w: %s/%s have non-integer values", ErrCorrupt, TagName(offTag), TagName(cntTag))
	}
	if len(offs) != len(cnts) {
		return nil, fmt.Errorf("%w: %s has %d entries but %s has %d", ErrCorrupt, TagName(offTag), len(offs), TagName(cntTag), len(cnts))
	}
	if ifd.File == nil || ifd.File.src == nil {
		return nil, fmt.Errorf("%w: no source data for %s", ErrInvalidEntry, TagName(offTag))
	}
	blocks := make([][]byte, len(offs))
	for i := range offs {
		b, err := readBlockAt(ifd.File.src, offs[i], cnts[i])
		if err != nil {
			return nil, fmt.Errorf("%w: block %d: %v", ErrCorrupt, i, err)
		}
		blocks[i] = b
	}
	return blocks, nil
}

// readBlockAt 从 r 的 off 处读满 size 字节。
//
// readBlockAt reads exactly size bytes at off from r.
func readBlockAt(r io.ReaderAt, off, size uint64) ([]byte, error) {
	if size > math.MaxInt || off > math.MaxInt64 || size > math.MaxInt64-off {
		return nil, fmt.Errorf("block range [%d, +%d) is out of range", off, size)
	}
	buf := make([]byte, int(size))
	if size == 0 {
		return buf, nil
	}
	return readFullAt(r, off, buf)
}

// --- writer ---------------------------------------------------------------

type writeEntry struct {
	Tag   uint16
	Type  Type
	Count uint64
	Data  []byte
}

type writeSection struct {
	ifd        *IFD
	entries    []writeEntry
	tableOff   uint64
	tableSize  uint64
	extOffsets []uint64
	end        uint64
	nextTop    uint64

	blockKind    uint8
	blocks       [][]byte // replacement payloads (nil when source-backed)
	srcOffsets   []uint64
	blockSizes   []uint64
	blockOffsets []uint64
}

// Bytes 把文件序列化到新的字节切片。
//
// Bytes serializes the file to a new byte slice.
func (f *File) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteTo 按规范布局序列化文件并返回写出的字节数。没改过的标签值和条带/瓦片
// 载荷保留原字节，只重新生成偏移与指针标签。
//
// WriteTo serializes the file in canonical layout and returns the number of
// bytes written. Untouched tag values and strip/tile payloads keep their
// exact bytes; only offsets and pointer tags are regenerated.
func (f *File) WriteTo(w io.Writer) (int64, error) {
	if w == nil {
		return 0, errors.New("tiff: nil writer")
	}
	if f.Order != LittleEndian && f.Order != BigEndian {
		return 0, fmt.Errorf("%w: invalid byte order %d", ErrInvalidEntry, f.Order)
	}
	sections, byIFD, err := f.planSections()
	if err != nil {
		return 0, err
	}
	total, err := f.layoutSections(sections, byIFD)
	if err != nil {
		return 0, err
	}
	var firstIFD uint64
	if len(f.IFDs) > 0 {
		firstIFD = byIFD[f.IFDs[0]].tableOff
	}
	return f.emit(w, sections, firstIFD, total)
}

// planSections 遍历 IFD 图（先顶层链，再每个 IFD 的 SubIFD 与 Exif/GPS/Interop 子 IFD），准备项与块计划。
//
// planSections walks the IFD graph (top-level chain, then each IFD's SubIFDs
// and Exif/GPS/Interop children) and prepares entries and block plans.
func (f *File) planSections() ([]*writeSection, map[*IFD]*writeSection, error) {
	byIFD := make(map[*IFD]*writeSection)
	sections := make([]*writeSection, 0, len(f.IFDs))
	var walk func(ifd *IFD, depth int) error
	walk = func(ifd *IFD, depth int) error {
		if ifd == nil {
			return nil
		}
		if depth > maxIFDDepth {
			return fmt.Errorf("%w: IFD nesting deeper than %d", ErrInvalidEntry, maxIFDDepth)
		}
		if _, dup := byIFD[ifd]; dup {
			return fmt.Errorf("%w: the same *IFD is attached more than once", ErrInvalidEntry)
		}
		sec := &writeSection{ifd: ifd}
		byIFD[ifd] = sec
		sections = append(sections, sec)
		for _, sub := range ifd.SubIFDs {
			if err := walk(sub, depth+1); err != nil {
				return err
			}
		}
		if err := walk(ifd.ExifIFD, depth+1); err != nil {
			return err
		}
		if err := walk(ifd.GPSIFD, depth+1); err != nil {
			return err
		}
		return walk(ifd.InteropIFD, depth+1)
	}
	for _, ifd := range f.IFDs {
		if ifd == nil {
			return nil, nil, fmt.Errorf("%w: nil *IFD in File.IFDs", ErrInvalidEntry)
		}
		if err := walk(ifd, 0); err != nil {
			return nil, nil, err
		}
	}
	for _, sec := range sections {
		if err := f.prepareSection(sec); err != nil {
			return nil, nil, err
		}
	}
	return sections, byIFD, nil
}

// replaceEntry 替换第一个同 tag 项并去掉重复项。
//
// replaceEntry replaces the first entry with the same tag and drops any
// duplicates.
func (s *writeSection) replaceEntry(e writeEntry) {
	for i := range s.entries {
		if s.entries[i].Tag == e.Tag {
			s.entries[i] = e
			out := s.entries[:i+1]
			for _, x := range s.entries[i+1:] {
				if x.Tag != e.Tag {
					out = append(out, x)
				}
			}
			s.entries = out
			return
		}
	}
	s.entries = append(s.entries, e)
}

func (s *writeSection) hasTag(tag uint16) bool {
	for i := range s.entries {
		if s.entries[i].Tag == tag {
			return true
		}
	}
	return false
}

func (s *writeSection) indexTag(tag uint16) int {
	for i := range s.entries {
		if s.entries[i].Tag == tag {
			return i
		}
	}
	return -1
}

// prepareSection 校验 IFD 项、决定块来源，并补上重新生成的偏移、指针和布局项。
//
// prepareSection validates the IFD entries, decides the block plan and adds
// regenerated block-offset, pointer and layout entries.
func (f *File) prepareSection(sec *writeSection) error {
	ifd := sec.ifd
	entries := make([]writeEntry, 0, len(ifd.Entries)+6)
	for i := range ifd.Entries {
		e := &ifd.Entries[i]
		if isPointerTag(e.Tag) {
			// Pointer entries are regenerated from the child fields below, so
			// stale values from parsing or SetUint never reach the file.
			continue
		}
		if err := e.valid(); err != nil {
			return err
		}
		entries = append(entries, writeEntry{Tag: e.Tag, Type: e.Type, Count: e.Count, Data: append([]byte(nil), e.Value...)})
	}
	sec.entries = entries

	// Decide where the pixel payload comes from.
	switch {
	case ifd.blocksSet:
		if ifd.blockKind != blockStrips && ifd.blockKind != blockTiles {
			return fmt.Errorf("%w: IFD has no block kind", ErrInvalidEntry)
		}
		if len(ifd.blocks) == 0 {
			return fmt.Errorf("%w: IFD has no strip/tile blocks", ErrInvalidEntry)
		}
		sec.blockKind = ifd.blockKind
		sec.blocks = ifd.blocks
		for _, b := range sec.blocks {
			sec.blockSizes = append(sec.blockSizes, uint64(len(b)))
		}
	case f.src != nil:
		hasTO, hasTC := ifd.Has(TagTileOffsets), ifd.Has(TagTileByteCounts)
		hasSO, hasSC := ifd.Has(TagStripOffsets), ifd.Has(TagStripByteCounts)
		if hasTO || hasTC {
			if !hasTO || !hasTC {
				return fmt.Errorf("%w: IFD has %s without %s", ErrCorrupt, TagName(TagTileOffsets), TagName(TagTileByteCounts))
			}
			offs, cnts, err := f.sourceBlocks(ifd, TagTileOffsets, TagTileByteCounts)
			if err != nil {
				return err
			}
			sec.blockKind, sec.srcOffsets, sec.blockSizes = blockTiles, offs, cnts
		} else if hasSO || hasSC {
			if !hasSO || !hasSC {
				return fmt.Errorf("%w: IFD has %s without %s", ErrCorrupt, TagName(TagStripOffsets), TagName(TagStripByteCounts))
			}
			offs, cnts, err := f.sourceBlocks(ifd, TagStripOffsets, TagStripByteCounts)
			if err != nil {
				return err
			}
			sec.blockKind, sec.srcOffsets, sec.blockSizes = blockStrips, offs, cnts
		}
	default:
		if ifd.Has(TagStripOffsets) || ifd.Has(TagTileOffsets) {
			return fmt.Errorf("%w: IFD has pixel offsets but no strip/tile data; use SetStrips or SetTiles", ErrInvalidEntry)
		}
	}

	// Regenerate block offset / byte count entries.
	if sec.blockKind != blockNone {
		n := uint64(len(sec.blockSizes))
		offBytes, cntBytes := 4, 4
		offType, cntType := TypeLong, TypeLong
		if f.BigTIFF {
			offBytes, cntBytes = 8, 8
			offType, cntType = TypeLong8, TypeLong8
		}
		offData := make([]byte, n*uint64(offBytes))
		cntData := make([]byte, n*uint64(cntBytes))
		if sec.blockKind == blockStrips {
			sec.replaceEntry(writeEntry{Tag: TagStripOffsets, Type: offType, Count: n, Data: offData})
			sec.replaceEntry(writeEntry{Tag: TagStripByteCounts, Type: cntType, Count: n, Data: cntData})
			if ifd.blocksSet && !sec.hasTag(TagRowsPerStrip) {
				// Default to evenly sized strips covering the image height.
				// Planar separate blocks are grouped per plane, so strip
				// count per plane is n/SamplesPerPixel.
				if h, ok := ifd.Uint(TagImageLength); ok && h > 0 && n > 0 {
					perPlane := n
					if pc, _ := ifd.Uint(TagPlanarConfiguration); PlanarConfig(pc) == PlanarSeparate {
						if spp, ok := ifd.Uint(TagSamplesPerPixel); ok && spp > 1 && n%spp == 0 {
							perPlane = n / spp
						}
					}
					rps := (h + perPlane - 1) / perPlane
					e, err := NewUintEntry(TagRowsPerStrip, chooseUintType(rps), rps)
					if err != nil {
						return err
					}
					sec.replaceEntry(writeEntry{Tag: TagRowsPerStrip, Type: e.Type, Count: e.Count, Data: e.Value})
				}
			}
		} else {
			sec.replaceEntry(writeEntry{Tag: TagTileOffsets, Type: offType, Count: n, Data: offData})
			sec.replaceEntry(writeEntry{Tag: TagTileByteCounts, Type: cntType, Count: n, Data: cntData})
		}
	}

	// Regenerate pointer entries for attached child IFDs.
	ptrBytes := 4
	if f.BigTIFF {
		ptrBytes = 8
	}
	subType, singleType := TypeIFD, TypeLong
	if f.BigTIFF {
		subType, singleType = TypeIFD8, TypeIFD8
	}
	if len(ifd.SubIFDs) > 0 {
		n := uint64(len(ifd.SubIFDs))
		sec.replaceEntry(writeEntry{Tag: TagSubIFDs, Type: subType, Count: n, Data: make([]byte, n*uint64(ptrBytes))})
	}
	if ifd.ExifIFD != nil {
		sec.replaceEntry(writeEntry{Tag: TagExifIFD, Type: singleType, Count: 1, Data: make([]byte, ptrBytes)})
	}
	if ifd.GPSIFD != nil {
		sec.replaceEntry(writeEntry{Tag: TagGPSIFD, Type: singleType, Count: 1, Data: make([]byte, ptrBytes)})
	}
	if ifd.InteropIFD != nil {
		sec.replaceEntry(writeEntry{Tag: TagInteropIFD, Type: singleType, Count: 1, Data: make([]byte, ptrBytes)})
	}

	// TIFF requires entries sorted by ascending tag.
	sort.SliceStable(sec.entries, func(i, j int) bool { return sec.entries[i].Tag < sec.entries[j].Tag })
	if !f.BigTIFF && len(sec.entries) > math.MaxUint16 {
		return fmt.Errorf("%w: IFD has %d entries; classic TIFF allows 65535, use BigTIFF", ErrTooLarge, len(sec.entries))
	}
	for i := range sec.entries {
		e := &sec.entries[i]
		size := e.Type.Size()
		if size == 0 {
			return fmt.Errorf("%w: tag %d: unknown field type %d", ErrInvalidEntry, e.Tag, uint16(e.Type))
		}
		if uint64(len(e.Data)) != e.Count*uint64(size) {
			return fmt.Errorf("%w: tag %d: value size mismatch", ErrInvalidEntry, e.Tag)
		}
		if !f.BigTIFF && e.Count > math.MaxUint32 {
			return fmt.Errorf("%w: tag %d: count %d does not fit classic TIFF", ErrTooLarge, e.Tag, e.Count)
		}
	}
	return nil
}

func chooseUintType(v uint64) Type {
	switch {
	case v <= math.MaxUint16:
		return TypeShort
	case v <= math.MaxUint32:
		return TypeLong
	}
	return TypeLong8
}

// sourceBlocks 读取来源文件 IFD 的偏移数组与字节数数组。
//
// sourceBlocks reads the offset and byte-count arrays of a source-backed IFD.
func (f *File) sourceBlocks(ifd *IFD, offTag, cntTag uint16) ([]uint64, []uint64, error) {
	offs, ok1 := ifd.Uints(offTag)
	cnts, ok2 := ifd.Uints(cntTag)
	if !ok1 || !ok2 {
		return nil, nil, fmt.Errorf("%w: %s/%s have non-integer values", ErrCorrupt, TagName(offTag), TagName(cntTag))
	}
	if len(offs) != len(cnts) {
		return nil, nil, fmt.Errorf("%w: %s has %d entries but %s has %d", ErrCorrupt, TagName(offTag), len(offs), TagName(cntTag), len(cnts))
	}
	return offs, cnts, nil
}

// layoutSections 为每个 IFD 段、外部值区和块载荷分配偏移，再回填所有带偏移的项值。
//
// layoutSections assigns offsets to every IFD section, external value area
// and block payload, then fills in all offset-bearing entry values.
func (f *File) layoutSections(sections []*writeSection, byIFD map[*IFD]*writeSection) (uint64, error) {
	cntSize, entrySize, inlineSize, nextSize := uint64(2), uint64(12), uint64(4), uint64(4)
	if f.BigTIFF {
		cntSize, entrySize, inlineSize, nextSize = 8, 20, 8, 8
	}
	cur := uint64(8)
	if f.BigTIFF {
		cur = 16
	}
	for _, sec := range sections {
		align2(&cur)
		sec.tableOff = cur
		sec.tableSize = cntSize + uint64(len(sec.entries))*entrySize + nextSize
		sec.extOffsets = make([]uint64, len(sec.entries))
		p := cur + sec.tableSize
		for j := range sec.entries {
			e := &sec.entries[j]
			if uint64(len(e.Data)) > inlineSize {
				align2(&p)
				sec.extOffsets[j] = p
				p += uint64(len(e.Data))
			}
		}
		sec.end = p
		cur = p
	}
	for _, sec := range sections {
		if sec.blockKind == blockNone {
			continue
		}
		sec.blockOffsets = make([]uint64, len(sec.blockSizes))
		for i, sz := range sec.blockSizes {
			align2(&cur)
			sec.blockOffsets[i] = cur
			cur += sz
		}
	}
	if cur > math.MaxInt64 {
		return 0, fmt.Errorf("%w: file size %d exceeds int64", ErrTooLarge, cur)
	}
	if !f.BigTIFF && cur > math.MaxUint32 {
		return 0, fmt.Errorf("%w: file size %d exceeds the 4 GiB classic TIFF limit; use BigTIFF", ErrTooLarge, cur)
	}
	// Link top-level IFDs through their next-IFD fields.
	for i, ifd := range f.IFDs {
		if i+1 < len(f.IFDs) {
			byIFD[ifd].nextTop = byIFD[f.IFDs[i+1]].tableOff
		}
	}
	for _, sec := range sections {
		if err := f.fillSection(sec, byIFD); err != nil {
			return 0, err
		}
	}
	return cur, nil
}

func align2(off *uint64) {
	if *off%2 != 0 {
		*off++
	}
}

// fillSection 把最终偏移（IFD 指针、块偏移和块字节数）写入占位项的值。
//
// fillSection writes the final offsets (IFD pointers, block offsets and block
// byte counts) into the placeholder entry values of sec.
func (f *File) fillSection(sec *writeSection, byIFD map[*IFD]*writeSection) error {
	ifd := sec.ifd
	ptrBytes := 4
	if f.BigTIFF {
		ptrBytes = 8
	}
	putPtr := func(dst []byte, v uint64) error {
		if f.BigTIFF {
			binary.LittleEndian.PutUint64(dst, v)
			return nil
		}
		if v > math.MaxUint32 {
			return fmt.Errorf("%w: offset %d does not fit classic TIFF", ErrTooLarge, v)
		}
		binary.LittleEndian.PutUint32(dst, uint32(v))
		return nil
	}
	fillChild := func(tag uint16, child *IFD) error {
		target, ok := byIFD[child]
		if !ok {
			return fmt.Errorf("%w: child IFD of tag %s is not planned", ErrInvalidEntry, TagName(tag))
		}
		idx := sec.indexTag(tag)
		if idx < 0 {
			return fmt.Errorf("tiff: internal error: missing entry for tag %d", tag)
		}
		return putPtr(sec.entries[idx].Data, target.tableOff)
	}
	if len(ifd.SubIFDs) > 0 {
		idx := sec.indexTag(TagSubIFDs)
		if idx < 0 {
			return errors.New("tiff: internal error: missing SubIFDs entry")
		}
		d := sec.entries[idx].Data
		for i, sub := range ifd.SubIFDs {
			target, ok := byIFD[sub]
			if !ok {
				return fmt.Errorf("%w: SubIFD %d is not planned", ErrInvalidEntry, i)
			}
			if err := putPtr(d[i*ptrBytes:], target.tableOff); err != nil {
				return err
			}
		}
	}
	var err error
	if ifd.ExifIFD != nil {
		if err = fillChild(TagExifIFD, ifd.ExifIFD); err != nil {
			return err
		}
	}
	if ifd.GPSIFD != nil {
		if err = fillChild(TagGPSIFD, ifd.GPSIFD); err != nil {
			return err
		}
	}
	if ifd.InteropIFD != nil {
		if err = fillChild(TagInteropIFD, ifd.InteropIFD); err != nil {
			return err
		}
	}
	if sec.blockKind == blockNone {
		return nil
	}
	offTag, cntTag := TagStripOffsets, TagStripByteCounts
	if sec.blockKind == blockTiles {
		offTag, cntTag = TagTileOffsets, TagTileByteCounts
	}
	oi, ci := sec.indexTag(offTag), sec.indexTag(cntTag)
	if oi < 0 || ci < 0 {
		return errors.New("tiff: internal error: missing block offset/count entry")
	}
	od, cd := sec.entries[oi].Data, sec.entries[ci].Data
	cntBytes := 4
	if f.BigTIFF {
		cntBytes = 8
	}
	for i, off := range sec.blockOffsets {
		if err := putPtr(od[i*ptrBytes:], off); err != nil {
			return err
		}
		sz := sec.blockSizes[i]
		if f.BigTIFF {
			binary.LittleEndian.PutUint64(cd[i*cntBytes:], sz)
		} else {
			if sz > math.MaxUint32 {
				return fmt.Errorf("%w: block %d of %d bytes exceeds classic TIFF LONG byte count", ErrTooLarge, i, sz)
			}
			binary.LittleEndian.PutUint32(cd[i*cntBytes:], uint32(sz))
		}
	}
	return nil
}

// countWriter 记录已写字节数，并可补零到指定偏移。
//
// countWriter tracks the number of bytes written and pads to absolute offsets.
type countWriter struct {
	w io.Writer
	n int64
}

func (cw *countWriter) write(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	n, err := cw.w.Write(p)
	cw.n += int64(n)
	if err != nil {
		return err
	}
	if n != len(p) {
		return io.ErrShortWrite
	}
	return nil
}

func (cw *countWriter) padTo(off uint64) error {
	var zeros [64]byte
	for cw.n < int64(off) {
		chunk := int64(off) - cw.n
		if chunk > int64(len(zeros)) {
			chunk = int64(len(zeros))
		}
		if err := cw.write(zeros[:chunk]); err != nil {
			return err
		}
	}
	return nil
}

// emit 按 layoutSections 规划好的布局写出文件。
//
// emit writes the canonical file layout planned by layoutSections.
func (f *File) emit(w io.Writer, sections []*writeSection, firstIFD, total uint64) (int64, error) {
	cw := &countWriter{w: w}
	bigEndian := f.Order == BigEndian
	var order binary.ByteOrder = binary.LittleEndian
	if bigEndian {
		order = binary.BigEndian
	}
	inlineSize := 4
	if f.BigTIFF {
		inlineSize = 8
	}

	// Header.
	var hdr [16]byte
	copy(hdr[:2], f.Order.Marker())
	hdrLen := 8
	if f.BigTIFF {
		order.PutUint16(hdr[2:4], 43)
		order.PutUint16(hdr[4:6], 8)
		order.PutUint16(hdr[6:8], 0)
		order.PutUint64(hdr[8:16], firstIFD)
		hdrLen = 16
	} else {
		order.PutUint16(hdr[2:4], 42)
		order.PutUint32(hdr[4:8], uint32(firstIFD))
	}
	if err := cw.write(hdr[:hdrLen]); err != nil {
		return cw.n, err
	}

	// IFD sections with their external values.
	for _, sec := range sections {
		if err := cw.padTo(sec.tableOff); err != nil {
			return cw.n, err
		}
		buf := make([]byte, sec.end-sec.tableOff)
		p := 0
		if f.BigTIFF {
			order.PutUint64(buf[p:], uint64(len(sec.entries)))
			p += 8
		} else {
			order.PutUint16(buf[p:], uint16(len(sec.entries)))
			p += 2
		}
		for j := range sec.entries {
			e := &sec.entries[j]
			order.PutUint16(buf[p:], e.Tag)
			order.PutUint16(buf[p+2:], uint16(e.Type))
			if f.BigTIFF {
				order.PutUint64(buf[p+4:], e.Count)
				p += 12
			} else {
				order.PutUint32(buf[p+4:], uint32(e.Count))
				p += 8
			}
			field := buf[p : p+inlineSize]
			p += inlineSize
			n := len(e.Data)
			if n <= inlineSize {
				copy(field, e.Data)
				if bigEndian {
					e.Type.swap(field[:n])
				}
			} else if f.BigTIFF {
				order.PutUint64(field, sec.extOffsets[j])
			} else {
				order.PutUint32(field, uint32(sec.extOffsets[j]))
			}
			if n > inlineSize {
				val := make([]byte, n)
				copy(val, e.Data)
				if bigEndian {
					e.Type.swap(val)
				}
				copy(buf[sec.extOffsets[j]-sec.tableOff:], val)
			}
		}
		if f.BigTIFF {
			order.PutUint64(buf[p:], sec.nextTop)
		} else {
			order.PutUint32(buf[p:], uint32(sec.nextTop))
		}
		if err := cw.write(buf); err != nil {
			return cw.n, err
		}
	}

	// Strip / tile payloads.
	for _, sec := range sections {
		if sec.blockKind == blockNone {
			continue
		}
		for i, sz := range sec.blockSizes {
			if err := cw.padTo(sec.blockOffsets[i]); err != nil {
				return cw.n, err
			}
			var data []byte
			if sec.blocks != nil {
				if uint64(len(sec.blocks[i])) != sz {
					return cw.n, fmt.Errorf("%w: block %d changed size", ErrInvalidEntry, i)
				}
				data = sec.blocks[i]
			} else {
				if i >= len(sec.srcOffsets) {
					return cw.n, errors.New("tiff: internal error: missing source block offset")
				}
				var err error
				data, err = readBlockAt(f.src, sec.srcOffsets[i], sz)
				if err != nil {
					return cw.n, fmt.Errorf("%w: reading source block %d: %v", ErrCorrupt, i, err)
				}
			}
			if err := cw.write(data); err != nil {
				return cw.n, err
			}
		}
	}
	if uint64(cw.n) != total {
		return cw.n, fmt.Errorf("tiff: internal error: wrote %d bytes, planned %d", cw.n, total)
	}
	return cw.n, nil
}
