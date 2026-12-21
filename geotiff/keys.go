package geotiff

import "strconv"

// KeyID 是 GeoKeyDirectory 标签（34735）里的 GeoKey 编号。
//
// KeyID identifies a GeoKey in the GeoKeyDirectory tag (34735).
type KeyID uint16

// GeoTIFF 1.1（OGC 19-008r4）定义的 GeoKey 编号。
//
// 常量名沿用 libgeotiff/GDAL 的经典叫法。1.1 改了几个键的名字（2048
// GeodeticCRSGeoKey、2049 GeodeticCitationGeoKey、2050 GeodeticDatumGeoKey、
// 2051 PrimeMeridianGeoKey、2056 EllipsoidGeoKey、2057-2059 Ellipsoid*AxisGeoKey、
// 2061 PrimeMeridianLongitudeGeoKey、3072 ProjectedCRSGeoKey、3073
// ProjectedCitationGeoKey、3075 ProjMethodGeoKey、4096 VerticalGeoKey），
// 编号不变；KeyName 返回经典注册名。
//
// GeoKey identifiers defined by the GeoTIFF 1.1 standard (OGC 19-008r4).
//
// Constant names follow the established libgeotiff/GDAL vocabulary. The 1.1
// revision renamed several keys (2048 GeodeticCRSGeoKey, 2049
// GeodeticCitationGeoKey, 2050 GeodeticDatumGeoKey, 2051 PrimeMeridianGeoKey,
// 2056 EllipsoidGeoKey, 2057-2059 Ellipsoid*AxisGeoKey, 2061
// PrimeMeridianLongitudeGeoKey, 3072 ProjectedCRSGeoKey, 3073
// ProjectedCitationGeoKey, 3075 ProjMethodGeoKey, 4096 VerticalGeoKey) while
// keeping the numbers; KeyName reports the classic registry names.
const (
	// GeoTIFF 配置键。
	//
	// GeoTIFF configuration keys.
	KeyModelType  KeyID = 1024
	KeyRasterType KeyID = 1025
	KeyCitation   KeyID = 1026

	// 地理 / 大地坐标 CRS 键。
	//
	// Geographic / geodetic CRS keys.
	KeyGeographicType        KeyID = 2048
	KeyGeogCitation          KeyID = 2049
	KeyGeogGeodeticDatum     KeyID = 2050
	KeyGeogPrimeMeridian     KeyID = 2051
	KeyGeogLinearUnits       KeyID = 2052
	KeyGeogLinearUnitSize    KeyID = 2053
	KeyGeogAngularUnits      KeyID = 2054
	KeyGeogAngularUnitSize   KeyID = 2055
	KeyGeogEllipsoid         KeyID = 2056
	KeyGeogSemiMajorAxis     KeyID = 2057
	KeyGeogSemiMinorAxis     KeyID = 2058
	KeyGeogInvFlattening     KeyID = 2059
	KeyGeogAzimuthUnits      KeyID = 2060
	KeyGeogPrimeMeridianLong KeyID = 2061
	KeyGeogTOWGS84           KeyID = 2062 // deprecated in GeoTIFF 1.1

	// 投影 CRS 键。
	//
	// Projected CRS keys.
	KeyProjectedCS              KeyID = 3072
	KeyProjectedCitation        KeyID = 3073
	KeyProjection               KeyID = 3074
	KeyCoordTrans               KeyID = 3075
	KeyProjLinearUnits          KeyID = 3076
	KeyProjLinearUnitSize       KeyID = 3077
	KeyProjStdParallel1         KeyID = 3078
	KeyProjStdParallel2         KeyID = 3079
	KeyProjNatOriginLong        KeyID = 3080
	KeyProjNatOriginLat         KeyID = 3081
	KeyProjFalseEasting         KeyID = 3082
	KeyProjFalseNorthing        KeyID = 3083
	KeyProjFalseOriginLong      KeyID = 3084
	KeyProjFalseOriginLat       KeyID = 3085
	KeyProjFalseOriginEasting   KeyID = 3086
	KeyProjFalseOriginNorthing  KeyID = 3087
	KeyProjCenterLong           KeyID = 3088
	KeyProjCenterLat            KeyID = 3089
	KeyProjCenterEasting        KeyID = 3090
	KeyProjCenterNorthing       KeyID = 3091
	KeyProjScaleAtNatOrigin     KeyID = 3092
	KeyProjScaleAtCenter        KeyID = 3093
	KeyProjAzimuthAngle         KeyID = 3094
	KeyProjStraightVertPoleLong KeyID = 3095
	KeyProjRectifiedGridAngle   KeyID = 3096 // added in GeoTIFF 1.1

	// 垂向 CRS 键。
	//
	// Vertical CRS keys.
	KeyVerticalCS       KeyID = 4096
	KeyVerticalCitation KeyID = 4097
	KeyVerticalDatum    KeyID = 4098
	KeyVerticalUnits    KeyID = 4099

	// KeyCoordinateEpoch 是十进制年份的坐标历元（GeoTIFF 1.1，DOUBLE）。
	//
	// KeyCoordinateEpoch is the coordinate epoch in decimal years (GeoTIFF 1.1, DOUBLE).
	KeyCoordinateEpoch KeyID = 5120
)

// 保留的 GeoKey 取值（GeoTIFF 1.1 里的 universal key values）。
//
// Reserved GeoKey values ("universal key values" in GeoTIFF 1.1).
const (
	// KvUndefined 表示键值未定义或未知。
	//
	// KvUndefined marks an undefined or unknown key value.
	KvUndefined uint16 = 0
	// KvUserDefined 表示用户自定义的 CRS、基准、椭球、单位或投影方法。
	//
	// KvUserDefined marks a user-defined CRS, datum, ellipsoid, unit or method.
	KvUserDefined uint16 = 32767
)

// KeyModelType 的取值。
//
// Values of KeyModelType.
const (
	ModelTypeProjected  uint16 = 1
	ModelTypeGeographic uint16 = 2
	ModelTypeGeocentric uint16 = 3
)

// KeyRasterType 的取值。
//
// Values of KeyRasterType.
const (
	RasterPixelIsArea  uint16 = 1
	RasterPixelIsPoint uint16 = 2
)

// keyNames 把 GeoKey 编号映射到注册名。
//
// keyNames maps GeoKey IDs to their registry names.
var keyNames = map[KeyID]string{
	KeyModelType:                "GTModelTypeGeoKey",
	KeyRasterType:               "GTRasterTypeGeoKey",
	KeyCitation:                 "GTCitationGeoKey",
	KeyGeographicType:           "GeographicTypeGeoKey",
	KeyGeogCitation:             "GeogCitationGeoKey",
	KeyGeogGeodeticDatum:        "GeogGeodeticDatumGeoKey",
	KeyGeogPrimeMeridian:        "GeogPrimeMeridianGeoKey",
	KeyGeogLinearUnits:          "GeogLinearUnitsGeoKey",
	KeyGeogLinearUnitSize:       "GeogLinearUnitSizeGeoKey",
	KeyGeogAngularUnits:         "GeogAngularUnitsGeoKey",
	KeyGeogAngularUnitSize:      "GeogAngularUnitSizeGeoKey",
	KeyGeogEllipsoid:            "GeogEllipsoidGeoKey",
	KeyGeogSemiMajorAxis:        "GeogSemiMajorAxisGeoKey",
	KeyGeogSemiMinorAxis:        "GeogSemiMinorAxisGeoKey",
	KeyGeogInvFlattening:        "GeogInvFlatteningGeoKey",
	KeyGeogAzimuthUnits:         "GeogAzimuthUnitsGeoKey",
	KeyGeogPrimeMeridianLong:    "GeogPrimeMeridianLongGeoKey",
	KeyGeogTOWGS84:              "GeogTOWGS84GeoKey",
	KeyProjectedCS:              "ProjectedCSTypeGeoKey",
	KeyProjectedCitation:        "PCSCitationGeoKey",
	KeyProjection:               "ProjectionGeoKey",
	KeyCoordTrans:               "ProjCoordTransGeoKey",
	KeyProjLinearUnits:          "ProjLinearUnitsGeoKey",
	KeyProjLinearUnitSize:       "ProjLinearUnitSizeGeoKey",
	KeyProjStdParallel1:         "ProjStdParallel1GeoKey",
	KeyProjStdParallel2:         "ProjStdParallel2GeoKey",
	KeyProjNatOriginLong:        "ProjNatOriginLongGeoKey",
	KeyProjNatOriginLat:         "ProjNatOriginLatGeoKey",
	KeyProjFalseEasting:         "ProjFalseEastingGeoKey",
	KeyProjFalseNorthing:        "ProjFalseNorthingGeoKey",
	KeyProjFalseOriginLong:      "ProjFalseOriginLongGeoKey",
	KeyProjFalseOriginLat:       "ProjFalseOriginLatGeoKey",
	KeyProjFalseOriginEasting:   "ProjFalseOriginEastingGeoKey",
	KeyProjFalseOriginNorthing:  "ProjFalseOriginNorthingGeoKey",
	KeyProjCenterLong:           "ProjCenterLongGeoKey",
	KeyProjCenterLat:            "ProjCenterLatGeoKey",
	KeyProjCenterEasting:        "ProjCenterEastingGeoKey",
	KeyProjCenterNorthing:       "ProjCenterNorthingGeoKey",
	KeyProjScaleAtNatOrigin:     "ProjScaleAtNatOriginGeoKey",
	KeyProjScaleAtCenter:        "ProjScaleAtCenterGeoKey",
	KeyProjAzimuthAngle:         "ProjAzimuthAngleGeoKey",
	KeyProjStraightVertPoleLong: "ProjStraightVertPoleLongGeoKey",
	KeyProjRectifiedGridAngle:   "ProjRectifiedGridAngleGeoKey",
	KeyVerticalCS:               "VerticalCSTypeGeoKey",
	KeyVerticalCitation:         "VerticalCitationGeoKey",
	KeyVerticalDatum:            "VerticalDatumGeoKey",
	KeyVerticalUnits:            "VerticalUnitsGeoKey",
	KeyCoordinateEpoch:          "CoordinateEpochGeoKey",
}

// KeyName 返回 GeoKey 编号的注册名，例如 "GTModelTypeGeoKey"；不在注册表里的编号返回 "Key<id>"。
//
// KeyName returns the registry name of a GeoKey ID, such as
// "GTModelTypeGeoKey", or "Key<id>" for IDs outside the registry.
func KeyName(id KeyID) string {
	if name, ok := keyNames[id]; ok {
		return name
	}
	return "Key" + strconv.Itoa(int(id))
}

// KeyValueName 返回键的枚举值常用名；该键没有值表或值未知时返回 ""。
//
// 覆盖的表：KeyModelType、KeyRasterType、KeyCoordTrans（GeoTIFF 附录 C 的
// 1-27 号，1.1 中 28 起为保留值）、线性与角度单位键，以及
// KeyGeographicType/KeyProjectedCS（CRSDescription 使用的小型 EPSG 表）。
// 值 0（未定义）返回 ""。
//
// KeyValueName returns the common name of a key's enumerated value, or "" if
// the key has no value table here or the value is unknown.
//
// Covered tables: KeyModelType, KeyRasterType, KeyCoordTrans (the 1-27 codes
// of GeoTIFF Annex C; 28 and above are reserved in 1.1), linear and angular
// units keys, and KeyGeographicType/KeyProjectedCS (the small EPSG table used
// by CRSDescription). Value 0 (undefined) yields "".
func KeyValueName(id KeyID, v uint16) string {
	switch id {
	case KeyModelType:
		return modelTypeNames[v]
	case KeyRasterType:
		return rasterTypeNames[v]
	case KeyCoordTrans:
		return coordTransNames[v]
	case KeyGeogLinearUnits, KeyProjLinearUnits, KeyVerticalUnits:
		return linearUnitNames[v]
	case KeyGeogAngularUnits, KeyGeogAzimuthUnits:
		return angularUnitNames[v]
	case KeyGeographicType, KeyProjectedCS:
		if v == 0 || v >= KvUserDefined {
			return ""
		}
		return crsName(int(v))
	}
	return ""
}

var modelTypeNames = map[uint16]string{
	ModelTypeProjected:  "Projected",
	ModelTypeGeographic: "Geographic",
	ModelTypeGeocentric: "Geocentric",
}

var rasterTypeNames = map[uint16]string{
	RasterPixelIsArea:  "PixelIsArea",
	RasterPixelIsPoint: "PixelIsPoint",
}

// coordTransNames 列出 GeoTIFF 投影方法代码（libgeotiff geo_ctrans.inc 的 CT_*，去掉 CT_ 前缀）。
//
// coordTransNames lists the GeoTIFF map projection method codes (CT_* in
// libgeotiff's geo_ctrans.inc) without the "CT_" prefix.
var coordTransNames = map[uint16]string{
	1:  "TransverseMercator",
	2:  "TransvMercator_Modified_Alaska",
	3:  "ObliqueMercator",
	4:  "ObliqueMercator_Laborde",
	5:  "ObliqueMercator_Rosenmund",
	6:  "ObliqueMercator_Spherical",
	7:  "Mercator",
	8:  "LambertConfConic_2SP",
	9:  "LambertConfConic_Helmert",
	10: "LambertAzimEqualArea",
	11: "AlbersEqualArea",
	12: "AzimuthalEquidistant",
	13: "EquidistantConic",
	14: "Stereographic",
	15: "PolarStereographic",
	16: "ObliqueStereographic",
	17: "Equirectangular",
	18: "CassiniSoldner",
	19: "Gnomonic",
	20: "MillerCylindrical",
	21: "Orthographic",
	22: "Polyconic",
	23: "Robinson",
	24: "Sinusoidal",
	25: "VanDerGrinten",
	26: "NewZealandMapGrid",
	27: "TransvMercator_SouthOriented",
}

var linearUnitNames = map[uint16]string{
	9001: "Meter",
	9002: "Foot",
	9003: "US Survey Foot",
	9030: "Nautical Mile",
	9036: "Kilometer",
}

var angularUnitNames = map[uint16]string{
	9101: "Radian",
	9102: "Degree",
	9103: "ArcMinute",
	9104: "ArcSecond",
	9105: "Grad",
	9106: "Gon",
	9107: "DMS",
	9108: "DMS Hemisphere",
}

// crsNames 保存常见 EPSG CRS 代码的名称（按 EPSG 数据集叫法，惯用处从简）。
//
// crsNames holds names of frequently encountered EPSG CRS codes (EPSG
// dataset terminology, abbreviated where customary).
var crsNames = map[int]string{
	3857:  "WGS 84 / Pseudo-Mercator",
	3395:  "WGS 84 / World Mercator",
	4326:  "WGS 84",
	4258:  "ETRS89",
	4269:  "NAD83",
	4267:  "NAD27",
	4322:  "WGS 72",
	4230:  "ED50",
	4277:  "OSGB36",
	4283:  "GDA94",
	4612:  "JGD2000",
	4490:  "CGCS2000",
	4214:  "Beijing 1954",
	4610:  "Xian 1980",
	27700: "OSGB36 / British National Grid",
	32661: "WGS 84 / UPS North",
	32761: "WGS 84 / UPS South",
}

// crsName 返回 EPSG CRS 代码的名字，包括 WGS 84 UTM 32601-32660（北）和 32701-32760（南）；未知返回 ""。
//
// crsName returns the name of an EPSG CRS code, including the WGS 84 UTM
// zones 32601-32660 (north) and 32701-32760 (south), or "" if unknown.
func crsName(code int) string {
	if name, ok := crsNames[code]; ok {
		return name
	}
	switch {
	case code >= 32601 && code <= 32660:
		return "WGS 84 / UTM zone " + strconv.Itoa(code-32600) + "N"
	case code >= 32701 && code <= 32760:
		return "WGS 84 / UTM zone " + strconv.Itoa(code-32700) + "S"
	}
	return ""
}
