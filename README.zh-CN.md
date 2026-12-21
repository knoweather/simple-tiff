<p align="center">
  <a href="https://github.com/knoweather/simple-tiff/actions/workflows/ci.yml"><img src="https://github.com/knoweather/simple-tiff/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://pkg.go.dev/github.com/knoweather/simple-tiff"><img src="https://pkg.go.dev/badge/github.com/knoweather/simple-tiff.svg" alt="Go Reference"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/knoweather/simple-tiff" alt="Go version"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/knoweather/simple-tiff" alt="License"></a>
  <a href="https://github.com/knoweather/simple-tiff/tags"><img src="https://img.shields.io/github/v/tag/knoweather/simple-tiff?sort=semver" alt="Latest tag"></a>
  <img src="https://img.shields.io/badge/CGO-disabled-success" alt="CGO disabled">
  <img src="https://img.shields.io/badge/WASM-browser%20%26%20node-blueviolet" alt="WASM">
</p>

# simple-tiff

[English](./README.md) | **简体中文**

纯 Go 的 **TIFF / BigTIFF / GeoTIFF** 读写与元数据编辑库。`CGO_ENABLED=0`，不碰
libtiff、libgeotiff、libz；`tiff`、`geotiff`、`wasm` 三个包只用标准库，`reproject`
额外引用作者自己的纯 Go 库 [simple-proj](https://github.com/knoweather/simple-proj)。
带 WebAssembly 构建，浏览器与 Node.js 都能跑。

```go
img, err := tiff.Decode(r)              // 普通图像：标准 image.Image
if err != nil {
    return err
}

var out bytes.Buffer
if err := tiff.Encode(&out, img, &tiff.EncodeOptions{}); err != nil { // 默认 Deflate
    return err
}

f, err := tiff.Parse(file)              // 只读 IFD 链，不碰像素
ifd := f.IFDs[0]
ifd.SetString(tiff.TagImageDescription, "edited with simple-tiff")
data, err := f.Bytes()                  // 未改动的标签值和像素载荷逐字节保留
_ = data
```

- **字节级回写**：`Parse` → 改标签 / 删标签 / `SetStrips` / `SetTiles` → `Bytes` / `WriteTo`；
  没动过的标签值字节与条带、瓦片载荷原样复制，只重算文件内偏移和指针。
- **两种解码出口**：面向科研数据的 `*tiff.Raster`（1/2/4/8/16/32/64 位，uint/int/float，
  含 float32/float64 DEM）和注册进 `image.RegisterFormat` 的标准 `image.Image`。
- **编解码完整**：经典 TIFF 与 BigTIFF、`II`/`MM`、条带与瓦片、chunky 与分平面；
  解码支持不压缩、LZW、Deflate、旧 Deflate、PackBits，编码支持不压缩、LZW、Deflate、
  PackBits；预测器 2（8/16/32/64 位整数）与 3（float32/float64）；多页编码。
- **GeoTIFF**：GeoKey 目录、ModelPixelScale / ModelTiepoint / ModelTransformation、
  仿射正逆变换、PixelIsArea / PixelIsPoint、GDAL_NODATA 与 GDAL_METADATA、EPSG 名称。
- **CRS 重投影**：`reproject/` 把 GeoTIFF 元数据接到 simple-proj，做像素 ↔ CRS ↔
  WGS 84 经纬度、CRS 互转和 GDAL 风格目标网格推导；不做像素重采样。
- **WebAssembly**：`wasm/` 提供 JS 绑定，读元数据、解 `rgba8` 或原始样本（含 float DEM）、
  读 GeoTIFF 信息、把 RGBA8 编成 TIFF。

## 支持范围

| 能力 | 状态 | 说明 |
|---|---|---|
| 经典 TIFF / BigTIFF | ✅ | 魔数 42 / 43，`II` 与 `MM`，64 位偏移 |
| IFD 结构 | ✅ | 多页 IFD 链、SubIFD（缩略图/金字塔）、Exif / GPS / Interop IFD |
| 像素布局 | ✅ | 条带、瓦片、chunky、分平面（PlanarSeparate） |
| 解码压缩 | ✅ | 不压缩（1）、LZW（5）、Deflate（8）、旧 Deflate（32946）、PackBits（32773） |
| 编码压缩 | ✅ | 不压缩、LZW、Deflate、PackBits；可选 zlib 等级 1–9 |
| 预测器 | ✅ | 水平差分（2）用于 8/16/32/64 位样本；浮点（3）用于 float32/float64 |
| 样本类型 | ✅ | uint 1/2/4/8/16/32/64 位（1/2/4 位打包）、int 8/16/32/64 位、IEEE float32/float64 |
| 光度解释 | ✅ | MinIsWhite、MinIsBlack、Palette、Mask、RGB、CMYK（Separated）、YCbCr（1×1、8 位） |
| FillOrder | ✅ | MSB-first（1）；LSB-first（2）在解压前按 libtiff 的方式反转原始字节的位 |
| `ToImage` | ✅ | 无符号 1/2/4/8/16 位：灰度、灰度+alpha、调色板、RGB(A)、CMYK、YCbCr 1×1 |
| 元数据编辑 | ✅ | 任意标签增删改；未改动部分逐字节保留；回写自动维护 IFD 指针与条带/瓦片偏移 |
| GeoTIFF | ✅ | GeoKey 目录、double/ascii 参数、PixelScale、Tiepoint、Transformation、EPSG、NODATA |
| CRS 重投影 | ✅ | `reproject/` 经 simple-proj 做像素 ↔ CRS ↔ WGS 84；EPSG 快捷码 4326、4269、3857、900913、UTM 32601–32660 / 32701–32760 |
| 构建目标 | ✅ | `CGO_ENABLED=0`，linux / windows / macos，`GOOS=js GOARCH=wasm` |

### 不支持

以下情况返回 `ErrUnsupported`（或 `ErrTooLarge` / `ErrCorrupt`）：

- CCITT 1D / G3 / G4、JPEG / 旧式 JPEG、JPEG 2000、ZSTD、LZMA、WebP、LERC 等其它压缩；旧式 LZW。
- 子采样 YCbCr（`YCbCrSubSampling` 不是 1×1）及非默认 `YCbCrCoefficients`。
- 24 位打包样本、16 位半精度浮点、复数样本（SampleFormat 5/6）。
- 未知的“值是偏移量”的私有标签不会在回写时重定位；Exif MakerNote 只原样保留字节。
- `tiff` 与 `geotiff` 不做跨 CRS 投影；`reproject` 无完整 EPSG 数据库，只认内置快捷码，
  其它 CRS 需显式 PROJ 串或 WKT；不支持 NTv2/HARN 基准网格，也不做像素重采样。

## 安装

```bash
go get github.com/knoweather/simple-tiff
```

```go
import (
	"github.com/knoweather/simple-tiff"          // 包名 tiff
	"github.com/knoweather/simple-tiff/geotiff"  // GeoTIFF 元数据与坐标变换
)
```

## 用法

### 解成 `image.Image`

```go
img, err := tiff.Decode(file)                // io.Reader，也支持标准库 image.Decode
cfg, err := tiff.DecodeConfig(file)          // 只读尺寸与颜色模型，不解码像素

f, err := tiff.Parse(file)                   // io.ReaderAt，惰性解析，不读像素
if err != nil {
	return err
}
img, err = f.Decode()                       // 第一个 IFD
for _, ifd := range f.IFDs {                 // 每一页、每级缩略图都是一个 IFD
	img, err := ifd.Decode()                 // *image.Gray、*image.NRGBA64、*image.CMYK……
	_ = img
	_ = err
}
```

`Decode` 的输出类型由光度解释和样本布局决定：`*image.Gray` / `*image.Gray16`（灰度）、
`*image.RGBA64`（调色板）、`*image.RGBA` / `*image.RGBA64`（RGB，预乘 alpha）、
`*image.NRGBA` / `*image.NRGBA64`（非预乘 alpha 的 RGB、灰度+alpha）、`*image.CMYK`，
以及 1×1 采样 8 位 YCbCr 转出的 `*image.RGBA`。

### 解成 `*tiff.Raster`

任意位深、任意样本类型都走这条路，包括 float DEM、有符号 32/64 位数据：

```go
r, err := f.DecodeRaster()                   // 或 tiff.DecodeRaster(reader)
if err != nil {
	return err
}
elev := r.At(x, y, 0)                        // 按样本类型转 float64
r.Set(x, y, 0, elev)                         // 四舍五入并钳制到样本范围
raw := r.Raw(x, y, 0)                        // 原始位模式
r.SetRaw(x, y, 0, raw)
```

`Raster` 是行主序、chunky、小端布局，子字节样本按 MSB-first 打包且每行按字节对齐；
字段有 `Width`、`Height`、`SamplesPerPixel`、`BitsPerSample`、`SampleFormat`、
`Photometric`、`ExtraSamples`、`ColorMap`、`Stride`、`Pix`。`(*Raster).ToImage()` 只接受
无符号 1–16 位样本，有符号、浮点和 32/64 位样本返回包装 `tiff.ErrUnsupported` 的错误。

### 查看与编辑元数据

```go
f, err := tiff.Parse(file)
if err != nil {
	return err
}
ifd := f.IFDs[0]

width, _ := ifd.Uint(tiff.TagImageWidth)
desc, _ := ifd.String(tiff.TagImageDescription)
for _, e := range ifd.Entries {
	log.Printf("%d %-24s %-8s x%d", e.Tag, tiff.TagName(e.Tag), e.Type, e.Count)
}

ifd.SetString(tiff.TagImageDescription, "edited with simple-tiff")
ifd.Delete(tiff.TagArtist)
ifd.SetUint(tiff.TagOrientation, uint64(tiff.OrientationTopLeft))

out, err := f.Bytes()                        // 或 f.WriteTo(w)
```

标签构造器有 `NewUintEntry`、`NewIntEntry`、`NewFloatEntry`、`NewRationalEntry`、
`NewStringEntry`、`NewBytesEntry`、`NewUndefinedEntry`。`Entry.Value` 在内存中统一按小端
存放，读写时自动按文件字节序转换。`SubIFDs`、`ExifIFD`、`GPSIFD`、`InteropIFD` 这几个
指针标签由同名结构体字段管理，`WriteTo` 自动写出，不接受 `SetEntry` 手动设置。

不改压缩数据也能替换像素：`ifd.SetStrips(blocks)` / `ifd.SetTiles(blocks)`；
原始载荷用 `ifd.StripData()` / `ifd.TileData()` 惰性读取。

### 编码

```go
// 任意标准库图像编成单页 TIFF：
err := tiff.Encode(w, img, &tiff.EncodeOptions{
	Compression:  tiff.CompressionDeflate,
	Predictor:    tiff.PredictorHorizontal,
	Order:        tiff.LittleEndian,
	RowsPerStrip: 64,
})

// Raster 编成瓦片式 BigTIFF：
err = tiff.EncodeRaster(w, r, &tiff.EncodeOptions{
	Compression: tiff.CompressionLZW,
	Predictor:   tiff.PredictorFloat,         // 仅 float32/float64
	BigTIFF:     true,
	TileWidth:   256,
	TileHeight:  256,
})

// 多页：
enc := tiff.NewEncoder(w, &tiff.EncodeOptions{Planar: tiff.PlanarSeparate})
if err := enc.EncodeRaster(page1); err != nil { return err }
if err := enc.EncodeRaster(page2); err != nil { return err }
if err := enc.Encode(img); err != nil { return err }
if err := enc.Close(); err != nil { return err }
```

`EncodeOptions` 零值是 Deflate、无预测器、经典 TIFF、小端、chunky、整幅单条带。瓦片边长必须
是 16 的倍数；预测器必须配压缩，浮点预测器只能用于 float32/float64。`Encode(img, …)` 直接
接受 `*image.Gray`、`*image.Gray16`、`*image.NRGBA`、`*image.NRGBA64`、`*image.RGBA`、
`*image.RGBA64`、`*image.Paletted`、`*image.CMYK`（支持非零 `Bounds().Min` 的子图），
其它图像类型按 8 位 NRGBA 转换。`ExtraTags` 给每个 IFD 追加任意标签（例如 GeoTIFF 键），
描述像素布局的结构标签保留，不能覆盖。

### GeoTIFF

```go
g, err := geotiff.FromFile(f)                // 或 geotiff.Parse(ifd) 读任意页/缩略图
if err != nil {
	return err
}
t, err := g.Transform()                      // 栅格 (I,J) -> 模型 (X,Y)，不含 PixelIsArea 偏移
if err != nil {
	return err
}

mx, my := t.Model(i, j)                      // 任意连续栅格坐标
bi, bj, ok := t.Raster(mx, my)               // 逆变换；矩阵奇异时 ok == false

ci, cj := g.PixelCenter(col, row)            // PixelIsArea 加 0.5，PixelIsPoint 不加
mx, my = t.Model(ci, cj)
mx, my, err = g.ModelAtPixel(col, row)      // 等价于 Transform 作用于 PixelCenter

epsg, ok := g.EPSGCode()                     // 只看模型 CRS 对应的那一类键
nodata, hasNodata := g.NodataValue()
```

`Transform` 优先用 `ModelTransformation`（34264），否则用 `ModelPixelScale`（33550）加第一个
`ModelTiepoint`（33922）；都不完整返回 `geotiff.ErrNoTransform`，矩阵奇异时
`Affine.Invert` 返回 `geotiff.ErrSingular`。`EPSGCode` 按 `GTModelTypeGeoKey` 选键：投影模型
只认 `ProjectedCSTypeGeoKey`，地理/地心模型只认 `GeographicTypeGeoKey`；用户自定义的投影
CRS 不会退回去拿基准地理坐标系的代码。GeoKey 通过 `g.Keys`、`g.Key(id)`、
`g.Short/Float/Text(id)` 读取；`g.PixelIsPoint()` / `g.PixelIsArea()` 报告栅格类型；
`g.CRSDescription()` 给出常见 EPSG 代码的名字。

### CRS 重投影（`reproject` 子包）

`reproject` 依赖作者自己的纯 Go 库 [simple-proj](https://github.com/knoweather/simple-proj)
v0.3.0，提供从 GeoKeys 或显式 PROJ/WKT 解析 CRS、角点锚定像素坐标 ↔ CRS ↔ WGS 84
经纬度互转、任意目标 CRS 变换，以及推导 GDAL 风格目标网格：

```go
import "github.com/knoweather/simple-tiff/reproject"

ref, err := reproject.New(g, nil)            // nil：从 GeoKeys 解析 CRS
lon, lat, err := ref.PixelToLonLat(3.5, 5.5) // 像素 (3,5) 的中心
u, v, err := ref.LonLatToPixel(lon, lat)

toMerc, err := ref.ToEPSG(3857)
mx, my, err := toMerc.Forward(3.5, 5.5)
u, v, err = toMerc.Inverse(mx, my)

// 非快捷 EPSG：显式 PROJ 串或 WKT。
crs, err := reproject.CRSFromDefinition("+proj=utm +zone=50 +ellps=WGS84 +units=m")
ref, err = reproject.New(g, crs)

dst, err := ref.SuggestedGrid(32, 32, crs)  // 32x32 源图的目标网格
```

simple-proj 没有 EPSG 数据库，自动解析只覆盖 **EPSG:4326、4269、3857、900913 与 WGS 84 UTM
32601–32660 / 32701–32760**；其它代码返回 `reproject.ErrUnsupportedCRS`。像素重采样不在
范围内（交给 `simple-sat/warp` 等）。坐标约定与细节见 [reproject/README.md](./reproject/README.md)。

### 用编码器写 GeoTIFF 标签

```go
scale, _ := tiff.NewFloatEntry(tiff.TagModelPixelScale, tiff.TypeDouble, 30, 30, 0)
tie, _ := tiff.NewFloatEntry(tiff.TagModelTiepoint, tiff.TypeDouble, 0, 0, 0, 500000, 4500000, 0)
keys, _ := tiff.NewUintEntry(tiff.TagGeoKeyDirectory, tiff.TypeShort,
	1, 1, 0, 3, // 版本 1.1，共 3 个键
	1024, 0, 1, 1, // ModelType = Projected
	1025, 0, 1, 1, // RasterType = PixelIsArea
	3072, 0, 1, 32650) // ProjectedCSType = EPSG:32650
err := tiff.EncodeRaster(w, r, &tiff.EncodeOptions{ExtraTags: []tiff.Entry{scale, tie, keys}})
```

## WebAssembly（WASM）

`wasm/` 是包 `wasm`（构建标签 `js && wasm`），入口在 `cmd/tiffwasm`。加载后
`globalThis` 上会多出下面几个函数，可能失败时返回 `"error: ..."` 字符串而不抛异常：

`tiffOpen(bytes)`、`tiffClose()`、`tiffSummary()`、`tiffGeo(ifd?)`、`tiffPixels(ifd?)`、
`tiffRaster(ifd?)`、`tiffEncode(width, height, rgba, compression?)`。

```sh
GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
node wasm/test/run.mjs          # 用 Node 端到端跑一遍 JS 接口
```

字段说明、浏览器/Node 加载示例和返回值定义见 [wasm/README.md](./wasm/README.md)。

## 目录结构

```
tiff.go       包文档、哨兵错误、枚举常量
tags.go       标签编号、TagName、各枚举的 String
entry.go      Entry 类型与构造/读取函数
file.go       File / IFD 模型、Parse、WriteTo（偏移重算、标签值保留）
raster.go     Raster 规范内存布局、At/Set/Raw/SetRaw、NewRaster
decode.go     IFD.Decode：条带/瓦片计划、解压、预测器、解包
toimage.go    Raster.ToImage：灰度、调色板、RGB(A)、CMYK、YCbCr 转换
encode.go     EncodeOptions、Encode / EncodeRaster / Encoder
compress.go   LZW、Deflate、PackBits 的块级编解码
predict.go    预测器 2（水平差分）与 3（浮点字节平面）
geotiff/      GeoKey 解析、仿射变换、EPSG 名称表
reproject/    基于 simple-proj 的像素/CRS/经纬度换算
wasm/         JS 绑定（wasm.go）、说明文档与 Node 测试（test/run.mjs）
cmd/tiffwasm/ wasm 入口命令
testdata/     codec 与 decode 的测试文件及生成脚本
```

## 正确性与测试

```sh
CGO_ENABLED=0 go test ./...      # 根包、geotiff、reproject 全部测试
CGO_ENABLED=0 go vet ./...
gofmt -l .
node wasm/test/run.mjs           # 需要 Go 与 Node
```

- `testdata/decode/` 里的 TIFF 测试文件由 tifffile 生成主流格式，另有内置 Python 写入器
  构造 tifffile 写不出来的布局（FillOrder 2、1/2/4 位调色板、畸形文件等）。期望的
  `Raster.Pix` 与 `ToImage` 像素由生成脚本独立计算，Go 测试逐字节比对。
- `testdata/codec/` 保存 LZW、PackBits、zlib 与预测器 2/3 的参考向量：既有 imagecodecs、
  libtiff、tifffile 编码的块供本库解码，也有本库编码后由这些工具解码验证的结果。
- `geotiff/testdata/` 与 `reproject` 的坐标期望值由生成脚本按公式独立算出（reproject
  另用 pyproj 3.8.0 复核），不依赖本库或 simple-proj 的输出。
- 测试文件和生成脚本都已入库，跑 `go test` 不需要 Python；只有重新生成测试文件时才需要
  `tifffile`、`imagecodecs`、`numpy`、`Pillow`，重算 reproject 期望值需要 `pyproj`。

## 许可

MIT，见 [LICENSE](./LICENSE)。
