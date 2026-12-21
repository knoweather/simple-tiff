// Package reproject 把 GeoTIFF 元数据（simple-tiff/geotiff）和 simple-proj 的
// 纯 Go 投影计算接在一起：从 GeoKeys 或显式定义解析 CRS，经 GeoTIFF 仿射变换
// 在像素坐标、CRS 坐标与 WGS 84 经纬度之间换算，并推导 gdalwarp 风格的目标
// 网格；不做像素重采样。
//
// 本包属于 simple-tiff 模块，除 simple-tiff 外只引用作者自己的纯 Go 库
// simple-proj；两者都不用 cgo，能编译到包括 js/wasm 在内的所有 Go 目标。
//
// 像素坐标采用 GDAL / proj.Grid 的角点约定：(0,0) 是左上像素的外角，像素
// (col,row) 覆盖 [col,col+1)x[row,row+1)，中心在 (col+0.5,row+0.5)。
// PixelIsArea 和 PixelIsPoint 的 GeoTIFF 都用这个约定，栅格类型键只在映射到
// GeoTIFF 仿射变换时生效。
//
// CRS 支持：simple-proj 没有 EPSG 数据库，CRSFromGeoInfo 只解析其内置快捷码
// （4326、4269、3857、900913 以及 WGS 84 UTM 32601-32660 / 32701-32760），
// 其它代码返回包装 ErrUnsupportedCRS 的错误。其它投影请把 PROJ 串或 WKT 交给
// CRSFromDefinition 再传给 New；带用户自定义投影的 GeoKeys 不会自动合成 CRS。
//
// Package reproject bridges GeoTIFF metadata (simple-tiff/geotiff) with the
// pure-Go coordinate projections of simple-proj. It resolves a GeoTIFF's CRS
// from its GeoKeys or an explicit definition, maps pixel coordinates through
// the GeoTIFF affine transform into CRS and WGS 84 coordinates, and derives
// gdalwarp-style destination grids. Pixel resampling is out of scope.
//
// The package is part of the simple-tiff module and imports only the
// author's own pure-Go simple-proj library in addition to simple-tiff; both
// are CGO-free and build for every Go target, including js/wasm.
//
// Pixel coordinates use the GDAL / proj.Grid corner convention: (0,0) is the
// outer corner of the top-left pixel, pixel (col,row) covers
// [col,col+1)x[row,row+1), and its center is (col+0.5,row+0.5). This applies
// to PixelIsArea and PixelIsPoint GeoTIFFs alike; the raster-type key is
// applied when mapping to the GeoTIFF affine transform.
//
// CRS support: simple-proj has no EPSG database. CRSFromGeoInfo resolves only
// the EPSG shortcuts simple-proj provides (4326, 4269, 3857, 900913 and WGS 84
// UTM 32601-32660 / 32701-32760); any other code returns an error wrapping
// ErrUnsupportedCRS. For other projections pass a PROJ string or WKT parsed
// with CRSFromDefinition into New; GeoKeys that carry a user-defined
// projection are not synthesized.
package reproject

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	proj "github.com/knoweather/simple-proj"
	"github.com/knoweather/simple-tiff/geotiff"
)

// 哨兵错误；相关错误会包装其中之一。
//
// Sentinel errors; returned errors wrap one of these where applicable.
var (
	// ErrUnsupportedCRS 表示 EPSG 代码缺失、非法或不在快捷表里，simple-proj 没有显式定义就解析不了。
	//
	// ErrUnsupportedCRS reports a missing, invalid or non-shortcut EPSG code
	// that simple-proj cannot resolve without an explicit CRS definition.
	ErrUnsupportedCRS = errors.New("reproject: CRS not supported without an explicit definition")
	// ErrNotAxisAligned 表示 geotransform 带旋转、切变或不是北向上，proj.Grid 表示不了。
	//
	// ErrNotAxisAligned reports a geotransform with rotation, skew or a
	// non-north-up orientation that proj.Grid cannot represent.
	ErrNotAxisAligned = errors.New("reproject: geotransform is not north-up axis aligned")
)

// CRSForEPSG 返回 EPSG 代码对应的 simple-proj CRS，仅支持快捷表：4326、4269、3857、900913、32601-32660、32701-32760；其它代码返回包装 ErrUnsupportedCRS 的错误。
//
// CRSForEPSG returns the simple-proj CRS for an EPSG code in its shortcut
// table: 4326, 4269, 3857, 900913, 32601-32660 and 32701-32760. Other codes
// return an error wrapping ErrUnsupportedCRS.
func CRSForEPSG(code int) (*proj.CRS, error) {
	if code <= 0 {
		return nil, fmt.Errorf("%w: invalid EPSG code %d", ErrUnsupportedCRS, code)
	}
	crs, err := proj.Parse("EPSG:" + strconv.Itoa(code))
	if err != nil {
		return nil, fmt.Errorf("%w: EPSG:%d: %v", ErrUnsupportedCRS, code, err)
	}
	return crs, nil
}

// CRSFromGeoInfo 用 GeoInfo 的 EPSG 代码（优先 ProjectedCSTypeGeoKey，其次
// GeographicTypeGeoKey，规则见 EPSGCode）调 CRSForEPSG 解析 CRS。代码缺失或
// 不支持时返回包装 ErrUnsupportedCRS 的错误，此时请向 New 传入显式 CRS。
//
// CRSFromGeoInfo resolves the CRS of GeoTIFF metadata from its EPSG code
// (ProjectedCSTypeGeoKey first, then GeographicTypeGeoKey) using
// CRSForEPSG. A missing or unsupported code returns an error wrapping
// ErrUnsupportedCRS; pass an explicit CRS to New in that case.
func CRSFromGeoInfo(g *geotiff.GeoInfo) (*proj.CRS, error) {
	if g == nil {
		return nil, fmt.Errorf("%w: nil GeoInfo", ErrUnsupportedCRS)
	}
	code, ok := g.EPSGCode()
	if !ok {
		return nil, fmt.Errorf("%w: GeoKeys carry no EPSG projected or geographic code", ErrUnsupportedCRS)
	}
	return CRSForEPSG(code)
}

// CRSFromDefinition 用 simple-proj 解析 PROJ 串、WKT（simple-proj 支持的子集）或内置 EPSG 快捷码，用于向 New 或 GeoRef.To 提供快捷表之外的 CRS。
//
// CRSFromDefinition parses a PROJ string, WKT (subset accepted by simple-proj)
// or supported EPSG shortcut with simple-proj. Use it to supply CRSs outside
// the shortcut table to New or GeoRef.To.
func CRSFromDefinition(def string) (*proj.CRS, error) {
	if strings.TrimSpace(def) == "" {
		return nil, errors.New("reproject: empty CRS definition")
	}
	crs, err := proj.Parse(def)
	if err != nil {
		return nil, fmt.Errorf("reproject: parse CRS definition: %w", err)
	}
	return crs, nil
}
