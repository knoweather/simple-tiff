package tiff

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"math/bits"
)

func init() {
	for _, magic := range []string{"II*\x00", "MM\x00*", "II+\x00", "MM\x00+"} {
		image.RegisterFormat("tiff", magic, Decode, DecodeConfig)
	}
}

// Decode 从流里读 TIFF 并把首页解成 image.Image，覆盖 ToImage 认识的无符号
// 1/2/4/8/16 位数据；其它样本类型或位深请用 DecodeRaster。
//
// Decode reads a TIFF stream and decodes its first image as an image.Image.
// It covers unsigned 1/2/4/8/16-bit data in the colour spaces ToImage
// understands; use DecodeRaster for any other sample type or bit depth.
func Decode(r io.Reader) (image.Image, error) {
	ras, err := DecodeRaster(r)
	if err != nil {
		return nil, err
	}
	return ras.ToImage()
}

// DecodeRaster 从流里读 TIFF 并把首页解成 Raster。
//
// DecodeRaster reads a TIFF stream and decodes its first image into a Raster.
func DecodeRaster(r io.Reader) (*Raster, error) {
	f, err := parseStream(r)
	if err != nil {
		return nil, err
	}
	return f.DecodeRaster()
}

// DecodeConfig 只返回首页的尺寸与颜色模型，不解码像素。颜色模型与 Decode 的
// 输出一致；ToImage 表示不了的样本格式回退为 color.Gray16Model 或
// color.RGBAModel，因此只有读不了的文件头或非法尺寸才会报错。
//
// DecodeConfig returns the first image's dimensions and colour model without
// decoding pixels. Colour models match what Decode produces; sample formats
// ToImage cannot represent fall back to color.Gray16Model or
// color.RGBAModel, so only unreadable headers and invalid dimensions fail.
func DecodeConfig(r io.Reader) (image.Config, error) {
	f, err := parseStream(r)
	if err != nil {
		return image.Config{}, err
	}
	ifd, err := f.firstIFD()
	if err != nil {
		return image.Config{}, err
	}
	width, height, err := parseGeometry(ifd)
	if err != nil {
		return image.Config{}, err
	}
	info, infoErr := parseImageInfo(ifd, width, height)
	model := info.colorModel()
	if infoErr != nil {
		model = info.fallbackColorModel()
	}
	return image.Config{ColorModel: model, Width: width, Height: height}, nil
}

func parseStream(r io.Reader) (*File, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrNotTIFF)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("%w: reading input: %v", ErrNotTIFF, err)
	}
	return ParseBytes(data)
}

// DecodeRaster 把 f 的第一个 IFD 解成 Raster。
//
// DecodeRaster decodes the first IFD of f into a Raster.
func (f *File) DecodeRaster() (*Raster, error) {
	ifd, err := f.firstIFD()
	if err != nil {
		return nil, err
	}
	return ifd.Decode()
}

// Decode 把 f 的第一个 IFD 解成 image.Image（见 Raster.ToImage）。
//
// Decode decodes the first IFD of f as an image.Image (see Raster.ToImage).
func (f *File) Decode() (image.Image, error) {
	ras, err := f.DecodeRaster()
	if err != nil {
		return nil, err
	}
	return ras.ToImage()
}

func (f *File) firstIFD() (*IFD, error) {
	if f == nil {
		return nil, errors.New("tiff: nil File")
	}
	if len(f.IFDs) == 0 || f.IFDs[0] == nil {
		return nil, fmt.Errorf("%w: file has no IFDs", ErrCorrupt)
	}
	return f.IFDs[0], nil
}

// Decode 把 ifd 的像素解成 Raster：行主序、chunky、小端样本，子字节位按
// MSB-first 打包。
//
// 条带与瓦片通过 StripData / TileData 读取；FillOrder 为 2 时先像 libtiff 那样
// 把每个原始块字节的位反转，再解压；随后在 Predictor 生效且压缩不是 None 时
// 撤销预测，最后转成 Raster 布局。PhotometricInterpretation 只记录，不应用。
//
// 已知限制：不支持 CCITT 与 JPEG 压缩；YCbCr 只支持 YCbCrSubSampling 1×1
// 和默认 YCbCrCoefficients。
//
// Decode decodes the pixels of ifd into a Raster: row-major, chunky,
// little-endian samples with sub-byte depths packed MSB first.
//
// Strips and tiles are read through StripData and TileData. FillOrder 2
// reverses the bits of each raw block byte before decompression, as libtiff
// does; the data is then decompressed, un-predicted when Predictor is active
// with a compression other than none, and converted to the raster layout.
// PhotometricInterpretation is recorded, never applied.
//
// Known limits: CCITT and JPEG compressions are unsupported, YCbCr needs
// YCbCrSubSampling 1x1 and default YCbCrCoefficients.
func (ifd *IFD) Decode() (*Raster, error) {
	if ifd == nil {
		return nil, errors.New("tiff: nil IFD")
	}
	width, height, err := parseGeometry(ifd)
	if err != nil {
		return nil, err
	}
	info, err := parseImageInfo(ifd, width, height)
	if err != nil {
		return nil, err
	}
	plan, err := buildBlockPlan(ifd, info)
	if err != nil {
		return nil, err
	}
	// Reject block payloads that cannot possibly expand to the declared
	// geometry before allocating the raster, so a forged image size cannot
	// demand memory the file cannot back.
	if err := checkBlockExpansion(info.comp, plan); err != nil {
		return nil, err
	}
	r, err := NewRaster(width, height, info.spp, info.bits, info.format)
	if err != nil {
		return nil, err
	}
	r.Photometric = info.photo
	r.ExtraSamples = info.extra
	r.ColorMap = info.colorMap

	order := LittleEndian
	if ifd.File != nil && ifd.File.Order == BigEndian {
		order = BigEndian
	}
	planar := info.planar == PlanarSeparate && info.spp > 1
	for i := range plan.refs {
		ref := &plan.refs[i]
		block := plan.blocks[ref.index]
		if info.fillOrder == FillOrderLSBFirst {
			block = bytes.Clone(block)
			reverseBytes(block)
		}
		raw, err := decompressBlock(info.comp, block, ref.expected)
		if err != nil {
			return nil, fmt.Errorf("block %d: %w", ref.index, err)
		}
		if len(raw) < ref.expected {
			return nil, fmt.Errorf("%w: block %d decompressed to %d bytes, want %d", ErrCorrupt, ref.index, len(raw), ref.expected)
		}
		raw = raw[:ref.expected]
		if info.comp != CompressionNone && info.predictor != PredictorNone {
			rowSamples, stride := ref.blockW, 1
			if !planar {
				rowSamples, stride = ref.blockW*info.spp, info.spp
			}
			if err := undoPredictor(raw, ref.rowsInBlock, rowSamples, stride, info.bits, info.predictor, order); err != nil {
				return nil, fmt.Errorf("block %d: %w", ref.index, err)
			}
		}
		unpackBlock(r, raw, order, ref, planar)
	}
	return r, nil
}

func reverseBytes(buf []byte) {
	for i, b := range buf {
		buf[i] = bits.Reverse8(b)
	}
}

// imageInfo 保存单个 IFD 的解码参数。
//
// imageInfo holds the decoding parameters of one IFD.
type imageInfo struct {
	width, height int
	spp           int
	bits          int
	format        SampleFormat
	comp          Compression
	photo         Photometric
	extra         []uint16
	colorMap      []uint16
	fillOrder     uint16
	planar        PlanarConfig
	predictor     Predictor
	tiled         bool
	tileW, tileH  int
	rowsPerStrip  int
}

func parseGeometry(ifd *IFD) (width, height int, err error) {
	if width, err = requiredDim(ifd, TagImageWidth); err != nil {
		return 0, 0, err
	}
	if height, err = requiredDim(ifd, TagImageLength); err != nil {
		return 0, 0, err
	}
	return width, height, nil
}

func requiredDim(ifd *IFD, tag uint16) (int, error) {
	v, present, err := uintTag(ifd, tag)
	if err != nil {
		return 0, err
	}
	if !present {
		return 0, fmt.Errorf("%w: missing %s", ErrCorrupt, TagName(tag))
	}
	if v == 0 {
		return 0, fmt.Errorf("%w: %s is 0", ErrCorrupt, TagName(tag))
	}
	if v > math.MaxInt {
		return 0, fmt.Errorf("%w: %s %d exceeds int", ErrTooLarge, TagName(tag), v)
	}
	return int(v), nil
}

// parseImageInfo 读取并校验 Decode 需要的所有标签。返回的 info 永不为 nil，
// 出错时也保留已解析成功的字段，DecodeConfig 用它选择回退颜色模型。
//
// parseImageInfo reads and validates every tag Decode needs. The returned
// info is never nil and holds whatever was parsed successfully, which
// DecodeConfig uses to pick a fallback colour model on error.
func parseImageInfo(ifd *IFD, width, height int) (*imageInfo, error) {
	info := &imageInfo{
		width:     width,
		height:    height,
		spp:       1,
		bits:      1,
		format:    SampleUint,
		comp:      CompressionNone,
		fillOrder: FillOrderMSBFirst,
		planar:    PlanarChunky,
		predictor: PredictorNone,
	}

	if v, present, err := uintTag(ifd, TagSamplesPerPixel); err != nil {
		return info, err
	} else if present {
		if v == 0 || v > math.MaxInt {
			return info, fmt.Errorf("%w: SamplesPerPixel %d", ErrCorrupt, v)
		}
		info.spp = int(v)
	}

	if vals, present, err := uintList(ifd, TagBitsPerSample); err != nil {
		return info, err
	} else if present {
		if err := uniformValues(vals, info.spp, TagBitsPerSample); err != nil {
			return info, err
		}
		switch vals[0] {
		case 1, 2, 4, 8, 16, 32, 64:
			info.bits = int(vals[0])
		default:
			return info, fmt.Errorf("%w: BitsPerSample %d", ErrUnsupported, vals[0])
		}
	}

	if vals, present, err := uintList(ifd, TagSampleFormat); err != nil {
		return info, err
	} else if present {
		if err := uniformValues(vals, info.spp, TagSampleFormat); err != nil {
			return info, err
		}
		switch vals[0] {
		case 1, 4: // 4 (undefined) is treated as unsigned for compatibility
			info.format = SampleUint
		case 2:
			info.format = SampleInt
		case 3:
			info.format = SampleFloat
		default:
			return info, fmt.Errorf("%w: SampleFormat %d", ErrUnsupported, vals[0])
		}
	}
	if info.format == SampleFloat && info.bits != 32 && info.bits != 64 {
		return info, fmt.Errorf("%w: floating-point samples need 32 or 64 bits, got %d", ErrUnsupported, info.bits)
	}
	if info.format != SampleUint && info.bits < 8 {
		return info, fmt.Errorf("%w: %v samples need at least 8 bits, got %d", ErrUnsupported, info.format, info.bits)
	}

	if v, present, err := uintTag(ifd, TagCompression); err != nil {
		return info, err
	} else if present {
		if v > math.MaxUint16 {
			return info, fmt.Errorf("%w: Compression %d", ErrCorrupt, v)
		}
		info.comp = Compression(v)
	}
	switch info.comp {
	case CompressionNone, CompressionLZW, CompressionDeflate, CompressionOldDeflate, CompressionPackBits:
	default:
		return info, fmt.Errorf("%w: compression %v", ErrUnsupported, info.comp)
	}

	if v, present, err := uintTag(ifd, TagPhotometric); err != nil {
		return info, err
	} else if present {
		if v > math.MaxUint16 {
			return info, fmt.Errorf("%w: PhotometricInterpretation %d", ErrCorrupt, v)
		}
		info.photo = Photometric(v)
	} else {
		switch info.spp {
		case 1:
			info.photo = PhotoMinIsBlack
		case 3, 4:
			info.photo = PhotoRGB
		default:
			return info, fmt.Errorf("%w: missing PhotometricInterpretation for %d samples per pixel", ErrCorrupt, info.spp)
		}
	}

	if vals, present, err := uintList(ifd, TagExtraSamples); err != nil {
		return info, err
	} else if present {
		extra, err := narrowUint16(vals)
		if err != nil {
			return info, fmt.Errorf("%w: ExtraSamples: %v", ErrCorrupt, err)
		}
		info.extra = extra
	}

	if info.photo == PhotoPalette {
		vals, present, err := uintList(ifd, TagColorMap)
		if err != nil {
			return info, err
		}
		if present {
			cm, err := narrowUint16(vals)
			if err != nil {
				return info, fmt.Errorf("%w: ColorMap: %v", ErrCorrupt, err)
			}
			info.colorMap = cm
		}
	}

	if v, present, err := uintTag(ifd, TagFillOrder); err != nil {
		return info, err
	} else if present {
		switch v {
		case uint64(FillOrderMSBFirst):
		case uint64(FillOrderLSBFirst):
			info.fillOrder = FillOrderLSBFirst
		default:
			return info, fmt.Errorf("%w: FillOrder %d", ErrUnsupported, v)
		}
	}

	if v, present, err := uintTag(ifd, TagPlanarConfiguration); err != nil {
		return info, err
	} else if present {
		switch v {
		case uint64(PlanarChunky):
		case uint64(PlanarSeparate):
			info.planar = PlanarSeparate
		default:
			return info, fmt.Errorf("%w: PlanarConfiguration %d", ErrUnsupported, v)
		}
	}

	if v, present, err := uintTag(ifd, TagPredictor); err != nil {
		return info, err
	} else if present {
		if v > math.MaxUint16 {
			return info, fmt.Errorf("%w: Predictor %d", ErrUnsupported, v)
		}
		info.predictor = Predictor(v)
	}
	if info.comp != CompressionNone && info.predictor == PredictorFloat &&
		(info.format != SampleFloat || (info.bits != 32 && info.bits != 64)) {
		return info, fmt.Errorf("%w: floating-point predictor with %d-bit %v samples", ErrUnsupported, info.bits, info.format)
	}

	if info.photo == PhotoYCbCr {
		if err := checkYCbCr(ifd); err != nil {
			return info, err
		}
	}

	if ifd.IsTiled() {
		info.tiled = true
		var err error
		if info.tileW, err = requiredDim(ifd, TagTileWidth); err != nil {
			return info, err
		}
		if info.tileH, err = requiredDim(ifd, TagTileLength); err != nil {
			return info, err
		}
	} else {
		info.rowsPerStrip = info.height
		if v, present, err := uintTag(ifd, TagRowsPerStrip); err != nil {
			return info, err
		} else if present {
			if v == 0 {
				return info, fmt.Errorf("%w: RowsPerStrip is 0", ErrCorrupt)
			}
			if v < uint64(info.height) {
				info.rowsPerStrip = int(v)
			}
		}
	}
	return info, nil
}

// checkYCbCr 拒绝 8 位全范围转换覆盖不了的 YCbCr 布局。
// 缺少 YCbCrSubSampling 标签时按 1×1（无子采样）处理。
//
// checkYCbCr rejects YCbCr layouts the 8-bit full-range conversion does not
// cover. A missing YCbCrSubSampling tag is treated as 1x1 (no subsampling).
func checkYCbCr(ifd *IFD) error {
	vals, present, err := uintList(ifd, TagYCbCrSubSampling)
	if err != nil {
		return err
	}
	if present {
		if len(vals) < 2 {
			return fmt.Errorf("%w: YCbCrSubSampling has %d values, want 2", ErrCorrupt, len(vals))
		}
		if vals[0] != 1 || vals[1] != 1 {
			return fmt.Errorf("%w: subsampled YCbCr %dx%d", ErrUnsupported, vals[0], vals[1])
		}
	}
	e := ifd.Get(TagYCbCrCoefficients)
	if e == nil {
		return nil
	}
	coeffs, ok := ifd.Floats(TagYCbCrCoefficients)
	if !ok || len(coeffs) < 3 {
		return fmt.Errorf("%w: YCbCrCoefficients needs 3 numeric values", ErrCorrupt)
	}
	defaults := [3]float64{0.299, 0.587, 0.114}
	for i, d := range defaults {
		if math.Abs(coeffs[i]-d) > 1e-9 {
			return fmt.Errorf("%w: YCbCrCoefficients %v (only the default BT.601 luma coefficients are converted)", ErrUnsupported, coeffs[:3])
		}
	}
	return nil
}

// uintTag 读取无符号整数标签的第一个值。
//
// uintTag reads the first value of an unsigned integer tag.
func uintTag(ifd *IFD, tag uint16) (uint64, bool, error) {
	e := ifd.Get(tag)
	if e == nil {
		return 0, false, nil
	}
	v, ok := e.UintAt(0)
	if !ok {
		return 0, true, fmt.Errorf("%w: tag %s: %v is not an unsigned integer type", ErrCorrupt, TagName(tag), e.Type)
	}
	return v, true, nil
}

// uintList 读取无符号整数标签的全部值。
//
// uintList reads every value of an unsigned integer tag.
func uintList(ifd *IFD, tag uint16) ([]uint64, bool, error) {
	e := ifd.Get(tag)
	if e == nil {
		return nil, false, nil
	}
	if e.Count == 0 || e.Count > uint64(math.MaxInt) {
		return nil, true, fmt.Errorf("%w: tag %s has %d values", ErrCorrupt, TagName(tag), e.Count)
	}
	out := make([]uint64, e.Count)
	for i := range out {
		v, ok := e.UintAt(i)
		if !ok {
			return nil, true, fmt.Errorf("%w: tag %s: %v is not an unsigned integer type", ErrCorrupt, TagName(tag), e.Type)
		}
		out[i] = v
	}
	return out, true, nil
}

// uniformValues 校验按样本给的标签：要么只有一个值，要么恰好每个样本一个值
// 且全部相等。
//
// uniformValues accepts a per-sample tag that either holds one value or one
// value per sample, all equal.
func uniformValues(vals []uint64, spp int, tag uint16) error {
	for _, v := range vals[1:] {
		if v != vals[0] {
			return fmt.Errorf("%w: mixed %s values", ErrUnsupported, TagName(tag))
		}
	}
	if len(vals) != 1 && len(vals) != spp {
		return fmt.Errorf("%w: %s has %d values for %d samples per pixel", ErrCorrupt, TagName(tag), len(vals), spp)
	}
	return nil
}

func narrowUint16(vals []uint64) ([]uint16, error) {
	out := make([]uint16, len(vals))
	for i, v := range vals {
		if v > math.MaxUint16 {
			return nil, fmt.Errorf("value %d does not fit 16 bits", v)
		}
		out[i] = uint16(v)
	}
	return out, nil
}

// fallbackColorModel 为 ToImage 无法解码的图像选择回退颜色模型。
//
// fallbackColorModel picks a colour model for images ToImage cannot decode.
func (info *imageInfo) fallbackColorModel() color.Model {
	if info.spp >= 3 {
		return color.RGBAModel
	}
	return color.Gray16Model
}

// colorModel 返回与 ToImage 对 info 的输出一致的颜色模型。
//
// colorModel mirrors the image type ToImage produces for info.
func (info *imageInfo) colorModel() color.Model {
	if info.format != SampleUint {
		return info.fallbackColorModel()
	}
	b := info.bits
	switch info.photo {
	case PhotoMinIsWhite, PhotoMinIsBlack, PhotoMask:
		switch {
		case info.spp == 1 && b == 16:
			return color.Gray16Model
		case info.spp == 1 && b <= 8:
			return color.GrayModel
		case info.spp == 2 && b == 16:
			return color.NRGBA64Model
		case info.spp == 2 && b <= 8:
			return color.NRGBAModel
		}
	case PhotoPalette:
		if info.spp == 1 && b <= 8 && len(info.colorMap) >= 3<<uint(b) {
			return color.RGBA64Model
		}
	case PhotoRGB:
		if info.spp >= 3 {
			premultiplied := info.spp == 3 || (len(info.extra) > 0 && info.extra[0] == ExtraAssociated)
			switch {
			case b <= 8 && premultiplied:
				return color.RGBAModel
			case b <= 8:
				return color.NRGBAModel
			case b == 16 && premultiplied:
				return color.RGBA64Model
			case b == 16:
				return color.NRGBA64Model
			}
		}
	case PhotoCMYK:
		if info.spp == 4 && (b == 8 || b == 16) {
			return color.CMYKModel
		}
	case PhotoYCbCr:
		if info.spp == 3 && b == 8 {
			return color.RGBAModel
		}
	}
	return info.fallbackColorModel()
}

// blockRef 描述一个条带或瓦片在图像里的位置和在块列表里的下标。
//
// blockRef locates one strip or tile inside the image and the block list.
type blockRef struct {
	index       int // payload index in the block list returned by StripData/TileData
	plane       int // sample plane for PlanarSeparate, else 0
	x0, y0      int // image position of the block's top-left pixel
	cols, rows  int // pixels of the block inside the image
	blockW      int // block row width in pixels
	rowsInBlock int // rows the decompressor and predictor see
	rowBytes    int // bytes per decompressed block row
	expected    int // decompressed block size
}

// blockPlan 列出图像的全部条带或瓦片，按平面分组。
//
// blockPlan maps every strip or tile of an image, grouped by plane.
type blockPlan struct {
	blocks [][]byte
	refs   []blockRef
}

func buildBlockPlan(ifd *IFD, info *imageInfo) (*blockPlan, error) {
	planar := info.planar == PlanarSeparate && info.spp > 1
	planes, sppPerPlane := 1, info.spp
	if planar {
		planes, sppPerPlane = info.spp, 1
	}
	plan := &blockPlan{}

	if info.tiled {
		blocks, err := ifd.TileData()
		if err != nil {
			return nil, err
		}
		plan.blocks = blocks
		across := ceilDiv(uint64(info.width), uint64(info.tileW))
		down := ceilDiv(uint64(info.height), uint64(info.tileH))
		if across > math.MaxUint64/down {
			return nil, fmt.Errorf("%w: tile grid %dx%d overflows", ErrTooLarge, across, down)
		}
		perPlane, err := checkBlockCount(across*down, planes, len(blocks))
		if err != nil {
			return nil, err
		}
		rowBytes, err := rowBytesFor(info.tileW, sppPerPlane, info.bits)
		if err != nil {
			return nil, err
		}
		expected, err := mulSize(uint64(info.tileH), uint64(rowBytes))
		if err != nil {
			return nil, err
		}
		plan.refs = make([]blockRef, 0, perPlane*planes)
		for p := 0; p < planes; p++ {
			for ty := 0; ty < int(down); ty++ {
				y0 := ty * info.tileH
				for tx := 0; tx < int(across); tx++ {
					x0 := tx * info.tileW
					plan.refs = append(plan.refs, blockRef{
						index:       len(plan.refs),
						plane:       p,
						x0:          x0,
						y0:          y0,
						cols:        min(info.tileW, info.width-x0),
						rows:        min(info.tileH, info.height-y0),
						blockW:      info.tileW,
						rowsInBlock: info.tileH,
						rowBytes:    rowBytes,
						expected:    expected,
					})
				}
			}
		}
		return plan, nil
	}

	blocks, err := ifd.StripData()
	if err != nil {
		return nil, err
	}
	plan.blocks = blocks
	rps := info.rowsPerStrip
	strips := ceilDiv(uint64(info.height), uint64(rps))
	perPlane, err := checkBlockCount(strips, planes, len(blocks))
	if err != nil {
		return nil, err
	}
	rowBytes, err := rowBytesFor(info.width, sppPerPlane, info.bits)
	if err != nil {
		return nil, err
	}
	plan.refs = make([]blockRef, 0, perPlane*planes)
	for p := 0; p < planes; p++ {
		for s := 0; s < int(strips); s++ {
			y0 := s * rps
			rows := min(rps, info.height-y0)
			expected, err := mulSize(uint64(rows), uint64(rowBytes))
			if err != nil {
				return nil, err
			}
			plan.refs = append(plan.refs, blockRef{
				index:       len(plan.refs),
				plane:       p,
				y0:          y0,
				cols:        info.width,
				rows:        rows,
				blockW:      info.width,
				rowsInBlock: rows,
				rowBytes:    rowBytes,
				expected:    expected,
			})
		}
	}
	return plan, nil
}

// checkBlockCount 校验 blocks 至少有 perPlane*planes 个载荷，并返回
// perPlane*planes（确保能放入 int）。
//
// checkBlockCount verifies that blocks holds at least perPlane*planes payloads
// and returns perPlane*planes, which is then guaranteed to fit in int.
func checkBlockCount(perPlane uint64, planes, have int) (int, error) {
	if perPlane == 0 {
		return 0, fmt.Errorf("%w: image has no strips or tiles", ErrCorrupt)
	}
	if perPlane > uint64(have)/uint64(planes) {
		return 0, fmt.Errorf("%w: %d strip/tile payloads, want %d per plane for %d plane(s)", ErrCorrupt, have, perPlane, planes)
	}
	return int(perPlane) * planes, nil
}

// maxExpansion 给出每种压缩下一个压缩字节最多能解出的字节数。真实数据远低于
// 这些上限，仅用于阻止伪造尺寸申请过大的内存。
//
// maxExpansion bounds how many uncompressed bytes one compressed byte can
// yield per scheme. Real streams stay far below these limits; they only stop
// forged dimensions from requesting huge allocations.
func maxExpansion(comp Compression) uint64 {
	switch comp {
	case CompressionNone:
		return 1
	case CompressionPackBits:
		return 128 // a run header byte yields at most 128 bytes
	case CompressionDeflate, CompressionOldDeflate:
		return 2048 // zlib cannot exceed 1032:1
	case CompressionLZW:
		return 4096 // a 12-bit code yields at most one 4096-entry string
	}
	return 0
}

func checkBlockExpansion(comp Compression, plan *blockPlan) error {
	factor := maxExpansion(comp)
	for i := range plan.refs {
		ref := &plan.refs[i]
		n := uint64(len(plan.blocks[ref.index]))
		e := uint64(ref.expected)
		if e <= n {
			continue
		}
		if factor == 0 || n > math.MaxUint64/factor || e > n*factor {
			return fmt.Errorf("%w: block %d has %d bytes, too small for %d uncompressed bytes", ErrCorrupt, ref.index, len(plan.blocks[ref.index]), ref.expected)
		}
	}
	return nil
}

func ceilDiv(a, b uint64) uint64 { return (a + b - 1) / b }

// rowBytesFor 返回一行（width 个像素，每像素 samplesPerPixel 个 sampleBits 位样本）打包后的字节数。
//
// rowBytesFor returns the packed byte length of one row of width pixels with
// samplesPerPixel samples of sampleBits bits each.
func rowBytesFor(width, samplesPerPixel, sampleBits int) (int, error) {
	if width <= 0 || samplesPerPixel <= 0 || sampleBits <= 0 {
		return 0, fmt.Errorf("%w: invalid row geometry %dx%dx%d bits", ErrCorrupt, width, samplesPerPixel, sampleBits)
	}
	w, spp, b := uint64(width), uint64(samplesPerPixel), uint64(sampleBits)
	if w > math.MaxUint64/spp {
		return 0, fmt.Errorf("%w: row size overflow", ErrTooLarge)
	}
	n := w * spp
	if n > math.MaxUint64/b {
		return 0, fmt.Errorf("%w: row size overflow", ErrTooLarge)
	}
	rowBits := n * b
	if rowBits > uint64(math.MaxInt)-7 {
		return 0, fmt.Errorf("%w: row size overflow", ErrTooLarge)
	}
	return int((rowBits + 7) / 8), nil
}

// mulSize 返回 a*b 转成 int 的结果；超过 MaxInt 时返回 ErrTooLarge。
//
// mulSize returns a*b as an int, or ErrTooLarge when it exceeds MaxInt.
func mulSize(a, b uint64) (int, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	if b > uint64(math.MaxInt)/a {
		return 0, fmt.Errorf("%w: block size overflow", ErrTooLarge)
	}
	return int(a * b), nil
}

// unpackBlock 把按文件字节序存放的解码块写入 r。
//
// unpackBlock writes one decoded block, given in file byte order, into r.
func unpackBlock(r *Raster, src []byte, order Order, ref *blockRef, planar bool) {
	bps := r.BitsPerSample
	spp := r.SamplesPerPixel
	stride := r.Stride
	pix := r.Pix
	rowBytes := ref.rowBytes

	if planar {
		plane := ref.plane
		if bps < 8 {
			mask, shift0 := byte(1<<uint(bps)-1), uint(8-bps)
			for row := 0; row < ref.rows; row++ {
				dst := pix[(ref.y0+row)*stride:]
				srcRow := src[row*rowBytes:]
				for c := 0; c < ref.cols; c++ {
					sb := c * bps
					v := (srcRow[sb>>3] >> (shift0 - uint(sb&7))) & mask
					db := ((ref.x0+c)*spp + plane) * bps
					dst[db>>3] |= v << (shift0 - uint(db&7))
				}
			}
			return
		}
		nb := bps / 8
		be := order == BigEndian && nb > 1
		for row := 0; row < ref.rows; row++ {
			dst := pix[(ref.y0+row)*stride:]
			srcRow := src[row*rowBytes:]
			d, s := (ref.x0*spp+plane)*nb, 0
			for c := 0; c < ref.cols; c++ {
				if !be {
					copy(dst[d:d+nb], srcRow[s:s+nb])
				} else {
					for j := 0; j < nb; j++ {
						dst[d+j] = srcRow[s+nb-1-j]
					}
				}
				d += spp * nb
				s += nb
			}
		}
		return
	}

	fullRow := ref.x0 == 0 && ref.blockW == r.Width
	if bps < 8 {
		mask, shift0 := byte(1<<uint(bps)-1), uint(8-bps)
		if fullRow {
			tailBits := (ref.blockW * spp * bps) % 8
			keep := byte(0xff)
			if tailBits != 0 {
				keep = byte(0xff << uint(8-tailBits))
			}
			for row := 0; row < ref.rows; row++ {
				dst := pix[(ref.y0+row)*stride : (ref.y0+row+1)*stride]
				copy(dst, src[row*rowBytes:(row+1)*rowBytes])
				dst[stride-1] &= keep
			}
			return
		}
		base := ref.x0 * spp * bps
		n := ref.cols * spp
		for row := 0; row < ref.rows; row++ {
			dst := pix[(ref.y0+row)*stride:]
			srcRow := src[row*rowBytes:]
			for k := 0; k < n; k++ {
				sb := k * bps
				v := (srcRow[sb>>3] >> (shift0 - uint(sb&7))) & mask
				db := base + k*bps
				dst[db>>3] |= v << (shift0 - uint(db&7))
			}
		}
		return
	}

	nb := bps / 8
	if order == LittleEndian || nb == 1 {
		if fullRow {
			copy(pix[ref.y0*stride:], src[:ref.rows*stride])
			return
		}
		run := ref.cols * spp * nb
		for row := 0; row < ref.rows; row++ {
			dst := pix[(ref.y0+row)*stride+ref.x0*spp*nb:]
			copy(dst[:run], src[row*rowBytes:row*rowBytes+run])
		}
		return
	}
	run := ref.cols * spp * nb
	for row := 0; row < ref.rows; row++ {
		dst := pix[(ref.y0+row)*stride+ref.x0*spp*nb:]
		srcRow := src[row*rowBytes:]
		for i := 0; i < run; i += nb {
			for j := 0; j < nb; j++ {
				dst[i+j] = srcRow[i+nb-1-j]
			}
		}
	}
}
