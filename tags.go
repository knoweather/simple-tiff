package tiff

import "fmt"

// TIFF 与 GeoTIFF 标签编号。
//
// TIFF and GeoTIFF tag identifiers.
const (
	TagNewSubfileType          uint16 = 254
	TagSubfileType             uint16 = 255
	TagImageWidth              uint16 = 256
	TagImageLength             uint16 = 257
	TagBitsPerSample           uint16 = 258
	TagCompression             uint16 = 259
	TagPhotometric             uint16 = 262
	TagThreshholding           uint16 = 263
	TagCellWidth               uint16 = 264
	TagCellLength              uint16 = 265
	TagFillOrder               uint16 = 266
	TagDocumentName            uint16 = 269
	TagImageDescription        uint16 = 270
	TagMake                    uint16 = 271
	TagModel                   uint16 = 272
	TagStripOffsets            uint16 = 273
	TagOrientation             uint16 = 274
	TagSamplesPerPixel         uint16 = 277
	TagRowsPerStrip            uint16 = 278
	TagStripByteCounts         uint16 = 279
	TagMinSampleValue          uint16 = 280
	TagMaxSampleValue          uint16 = 281
	TagXResolution             uint16 = 282
	TagYResolution             uint16 = 283
	TagPlanarConfiguration     uint16 = 284
	TagPageName                uint16 = 285
	TagXPosition               uint16 = 286
	TagYPosition               uint16 = 287
	TagFreeOffsets             uint16 = 288
	TagFreeByteCounts          uint16 = 289
	TagGrayResponseUnit        uint16 = 290
	TagGrayResponseCurve       uint16 = 291
	TagT4Options               uint16 = 292
	TagT6Options               uint16 = 293
	TagResolutionUnit          uint16 = 296
	TagPageNumber              uint16 = 297
	TagTransferFunction        uint16 = 301
	TagSoftware                uint16 = 305
	TagDateTime                uint16 = 306
	TagArtist                  uint16 = 315
	TagHostComputer            uint16 = 316
	TagPredictor               uint16 = 317
	TagWhitePoint              uint16 = 318
	TagPrimaryChromaticities   uint16 = 319
	TagColorMap                uint16 = 320
	TagHalftoneHints           uint16 = 321
	TagTileWidth               uint16 = 322
	TagTileLength              uint16 = 323
	TagTileOffsets             uint16 = 324
	TagTileByteCounts          uint16 = 325
	TagSubIFDs                 uint16 = 330
	TagInkSet                  uint16 = 332
	TagInkNames                uint16 = 333
	TagNumberOfInks            uint16 = 334
	TagDotRange                uint16 = 336
	TagTargetPrinter           uint16 = 337
	TagExtraSamples            uint16 = 338
	TagSampleFormat            uint16 = 339
	TagSMinSampleValue         uint16 = 340
	TagSMaxSampleValue         uint16 = 341
	TagTransferRange           uint16 = 342
	TagClipPath                uint16 = 343
	TagXClipPathUnits          uint16 = 344
	TagYClipPathUnits          uint16 = 345
	TagIndexed                 uint16 = 346
	TagJPEGTables              uint16 = 347
	TagOPIProxy                uint16 = 351
	TagGlobalParametersIFD     uint16 = 400
	TagDecode                  uint16 = 433
	TagDefaultImageColor       uint16 = 434
	TagJPEGProc                uint16 = 512
	TagJPEGInterchangeFormat   uint16 = 513
	TagJPEGInterchangeLength   uint16 = 514
	TagJPEGRestartInterval     uint16 = 515
	TagJPEGLosslessPredictors  uint16 = 517
	TagJPEGPointTransforms     uint16 = 518
	TagJPEGQTables             uint16 = 519
	TagJPEGDCTables            uint16 = 520
	TagJPEGACTables            uint16 = 521
	TagYCbCrCoefficients       uint16 = 529
	TagYCbCrSubSampling        uint16 = 530
	TagYCbCrPositioning        uint16 = 531
	TagReferenceBlackWhite     uint16 = 532
	TagXMP                     uint16 = 700
	TagRating                  uint16 = 18246
	TagRatingPercent           uint16 = 18249
	TagImageID                 uint16 = 32781
	TagCopyright               uint16 = 33432
	TagModelPixelScale         uint16 = 33550
	TagIPTC                    uint16 = 33723
	TagModelTiepoint           uint16 = 33922
	TagModelTransformation     uint16 = 34264
	TagPhotoshop               uint16 = 34377
	TagExifIFD                 uint16 = 34665
	TagICCProfile              uint16 = 34675
	TagGeoKeyDirectory         uint16 = 34735
	TagGeoDoubleParams         uint16 = 34736
	TagGeoAsciiParams          uint16 = 34737
	TagGPSIFD                  uint16 = 34853
	TagImageSourceData         uint16 = 37724
	TagInteropIFD              uint16 = 40965
	TagGDALMetadata            uint16 = 42112
	TagGDALNoData              uint16 = 42113
	TagGDALMultiDomainMetadata uint16 = 42114
)

var tagNames = map[uint16]string{
	TagNewSubfileType:          "NewSubfileType",
	TagSubfileType:             "SubfileType",
	TagImageWidth:              "ImageWidth",
	TagImageLength:             "ImageLength",
	TagBitsPerSample:           "BitsPerSample",
	TagCompression:             "Compression",
	TagPhotometric:             "PhotometricInterpretation",
	TagThreshholding:           "Threshholding",
	TagCellWidth:               "CellWidth",
	TagCellLength:              "CellLength",
	TagFillOrder:               "FillOrder",
	TagDocumentName:            "DocumentName",
	TagImageDescription:        "ImageDescription",
	TagMake:                    "Make",
	TagModel:                   "Model",
	TagStripOffsets:            "StripOffsets",
	TagOrientation:             "Orientation",
	TagSamplesPerPixel:         "SamplesPerPixel",
	TagRowsPerStrip:            "RowsPerStrip",
	TagStripByteCounts:         "StripByteCounts",
	TagMinSampleValue:          "MinSampleValue",
	TagMaxSampleValue:          "MaxSampleValue",
	TagXResolution:             "XResolution",
	TagYResolution:             "YResolution",
	TagPlanarConfiguration:     "PlanarConfiguration",
	TagPageName:                "PageName",
	TagXPosition:               "XPosition",
	TagYPosition:               "YPosition",
	TagFreeOffsets:             "FreeOffsets",
	TagFreeByteCounts:          "FreeByteCounts",
	TagGrayResponseUnit:        "GrayResponseUnit",
	TagGrayResponseCurve:       "GrayResponseCurve",
	TagT4Options:               "T4Options",
	TagT6Options:               "T6Options",
	TagResolutionUnit:          "ResolutionUnit",
	TagPageNumber:              "PageNumber",
	TagTransferFunction:        "TransferFunction",
	TagSoftware:                "Software",
	TagDateTime:                "DateTime",
	TagArtist:                  "Artist",
	TagHostComputer:            "HostComputer",
	TagPredictor:               "Predictor",
	TagWhitePoint:              "WhitePoint",
	TagPrimaryChromaticities:   "PrimaryChromaticities",
	TagColorMap:                "ColorMap",
	TagHalftoneHints:           "HalftoneHints",
	TagTileWidth:               "TileWidth",
	TagTileLength:              "TileLength",
	TagTileOffsets:             "TileOffsets",
	TagTileByteCounts:          "TileByteCounts",
	TagSubIFDs:                 "SubIFDs",
	TagInkSet:                  "InkSet",
	TagInkNames:                "InkNames",
	TagNumberOfInks:            "NumberOfInks",
	TagDotRange:                "DotRange",
	TagTargetPrinter:           "TargetPrinter",
	TagExtraSamples:            "ExtraSamples",
	TagSampleFormat:            "SampleFormat",
	TagSMinSampleValue:         "SMinSampleValue",
	TagSMaxSampleValue:         "SMaxSampleValue",
	TagTransferRange:           "TransferRange",
	TagClipPath:                "ClipPath",
	TagXClipPathUnits:          "XClipPathUnits",
	TagYClipPathUnits:          "YClipPathUnits",
	TagIndexed:                 "Indexed",
	TagJPEGTables:              "JPEGTables",
	TagOPIProxy:                "OPIProxy",
	TagGlobalParametersIFD:     "GlobalParametersIFD",
	TagDecode:                  "Decode",
	TagDefaultImageColor:       "DefaultImageColor",
	TagJPEGProc:                "JPEGProc",
	TagJPEGInterchangeFormat:   "JPEGInterchangeFormat",
	TagJPEGInterchangeLength:   "JPEGInterchangeFormatLength",
	TagJPEGRestartInterval:     "JPEGRestartInterval",
	TagJPEGLosslessPredictors:  "JPEGLosslessPredictors",
	TagJPEGPointTransforms:     "JPEGPointTransforms",
	TagJPEGQTables:             "JPEGQTables",
	TagJPEGDCTables:            "JPEGDCTables",
	TagJPEGACTables:            "JPEGACTables",
	TagYCbCrCoefficients:       "YCbCrCoefficients",
	TagYCbCrSubSampling:        "YCbCrSubSampling",
	TagYCbCrPositioning:        "YCbCrPositioning",
	TagReferenceBlackWhite:     "ReferenceBlackWhite",
	TagXMP:                     "XMP",
	TagRating:                  "Rating",
	TagRatingPercent:           "RatingPercent",
	TagImageID:                 "ImageID",
	TagCopyright:               "Copyright",
	TagModelPixelScale:         "ModelPixelScale",
	TagIPTC:                    "IPTC",
	TagModelTiepoint:           "ModelTiepoint",
	TagModelTransformation:     "ModelTransformation",
	TagPhotoshop:               "Photoshop",
	TagExifIFD:                 "ExifIFD",
	TagICCProfile:              "ICCProfile",
	TagGeoKeyDirectory:         "GeoKeyDirectory",
	TagGeoDoubleParams:         "GeoDoubleParams",
	TagGeoAsciiParams:          "GeoAsciiParams",
	TagGPSIFD:                  "GPSIFD",
	TagImageSourceData:         "ImageSourceData",
	TagInteropIFD:              "InteroperabilityIFD",
	TagGDALMetadata:            "GDALMetadata",
	TagGDALNoData:              "GDALNoData",
	TagGDALMultiDomainMetadata: "GDALMultiDomainMetadata",
}

// TagName 返回 TIFF 标签的常用名字，未知标签返回 "UnknownTag"。
//
// TagName returns the conventional name of a TIFF tag, or "UnknownTag".
func TagName(tag uint16) string {
	if name, ok := tagNames[tag]; ok {
		return name
	}
	return "UnknownTag"
}

func (t Type) String() string {
	switch t {
	case TypeByte:
		return "BYTE"
	case TypeASCII:
		return "ASCII"
	case TypeShort:
		return "SHORT"
	case TypeLong:
		return "LONG"
	case TypeRational:
		return "RATIONAL"
	case TypeSByte:
		return "SBYTE"
	case TypeUndefined:
		return "UNDEFINED"
	case TypeSShort:
		return "SSHORT"
	case TypeSLong:
		return "SLONG"
	case TypeSRational:
		return "SRATIONAL"
	case TypeFloat:
		return "FLOAT"
	case TypeDouble:
		return "DOUBLE"
	case TypeIFD:
		return "IFD"
	case TypeLong8:
		return "LONG8"
	case TypeSLong8:
		return "SLONG8"
	case TypeIFD8:
		return "IFD8"
	}
	return fmt.Sprintf("TYPE(%d)", uint16(t))
}

func (c Compression) String() string {
	switch c {
	case CompressionNone:
		return "none"
	case CompressionCCITT1D:
		return "ccitt-1d"
	case CompressionCCITTG3:
		return "ccitt-g3"
	case CompressionCCITTG4:
		return "ccitt-g4"
	case CompressionLZW:
		return "lzw"
	case CompressionOldJPEG:
		return "old-jpeg"
	case CompressionJPEG:
		return "jpeg"
	case CompressionDeflate:
		return "deflate"
	case CompressionOldDeflate:
		return "old-deflate"
	case CompressionPackBits:
		return "packbits"
	}
	return fmt.Sprintf("compression(%d)", uint16(c))
}

func (p Photometric) String() string {
	switch p {
	case PhotoMinIsWhite:
		return "min-is-white"
	case PhotoMinIsBlack:
		return "min-is-black"
	case PhotoRGB:
		return "rgb"
	case PhotoPalette:
		return "palette"
	case PhotoMask:
		return "mask"
	case PhotoCMYK:
		return "cmyk"
	case PhotoYCbCr:
		return "ycbcr"
	case PhotoCIELab:
		return "cielab"
	case PhotoICCLab:
		return "icclab"
	case PhotoITULab:
		return "itulab"
	}
	return fmt.Sprintf("photometric(%d)", uint16(p))
}

func (p PlanarConfig) String() string {
	switch p {
	case PlanarChunky:
		return "chunky"
	case PlanarSeparate:
		return "planar"
	}
	return fmt.Sprintf("planar(%d)", uint16(p))
}

func (p Predictor) String() string {
	switch p {
	case PredictorNone:
		return "none"
	case PredictorHorizontal:
		return "horizontal"
	case PredictorFloat:
		return "float"
	}
	return fmt.Sprintf("predictor(%d)", uint16(p))
}

// Order 是 TIFF 文件的字节序，由文件头前两个字节标记。
//
// Order is the byte order of a TIFF file, marked by its first two bytes.
type Order uint8

// 字节序。
//
// Byte orders.
const (
	LittleEndian Order = iota // "II"
	BigEndian                 // "MM"
)

func (o Order) String() string {
	if o == BigEndian {
		return "big-endian"
	}
	return "little-endian"
}

// Marker 返回文件头的两字节标记 "II" 或 "MM"。
//
// Marker returns the two-byte header marker, "II" or "MM".
func (o Order) Marker() string {
	if o == BigEndian {
		return "MM"
	}
	return "II"
}
