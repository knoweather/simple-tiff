<p align="center">
  <img src="docs/logo.svg" width="180" alt="戴着测绘帽、抱着带定位标记地图的 Go gopher">
</p>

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

用 Go 实现的 TIFF / BigTIFF / GeoTIFF 读写库，支持解析元数据、编辑标签、解码像素以及重新编码为 TIFF。仅使用 Go 标准库，以及作者自己的纯 Go 库 [simple-proj](https://github.com/knoweather/simple-proj)（只有 `reproject` 子包引用）；不依赖 cgo、libtiff、libgeotiff 或 zlib。可编译为 WebAssembly，在浏览器或 Node.js 中运行。

```go
img, err := tiff.Decode(r)              // 解码为 image.Image
if err != nil {
    return err
}

var out bytes.Buffer
if err := tiff.Encode(&out, img, &tiff.EncodeOptions{}); err != nil { // 默认使用 Deflate
    return err
}

f, err := tiff.Parse(file)              // 只读取 IFD 元数据，不解码像素
ifd := f.IFDs[0]
ifd.SetString(tiff.TagImageDescription, "edited with simple-tiff")
data, err := f.Bytes()                  // 未修改的标签值和像素数据保持原样
_ = data
```

主要特性：

- **保留原始数据**：`Parse` 后增删改标签，再调用 `Bytes` 或 `WriteTo` 写出。除偏移量和指针标签需要重新计算外，未修改的标签值字节以及条带、瓦片数据都会原样保留。
- **两种解码结果**：`*tiff.Raster` 提供统一的样本视图，适合 DEM 等科学数据（1/2/4/8/16/32/64 位，支持 uint、int、float）；也可以通过 `image.RegisterFormat` 注册的接口得到标准 `image.Image`。
- **解码与编码**：支持经典 TIFF 和 BigTIFF、`II`/`MM` 字节序、条带和瓦片、chunky 和分平面（planar）布局；解码支持不压缩、LZW、Deflate、旧式 Deflate、PackBits，编码支持不压缩、LZW、Deflate、PackBits；支持预测器 2（整数 8/16/32/64 位）和预测器 3（float32/float64），支持多页输出。
- **GeoTIFF**：解析 GeoKey 目录、ModelPixelScale / ModelTiepoint / ModelTransformation，提供仿射变换及逆变换、PixelIsArea / PixelIsPoint 像素语义、GDAL_NODATA 与 GDAL_METADATA、常见 EPSG 名称。
- **坐标系转换**：`reproject` 子包把 GeoTIFF 元数据接到 simple-proj，实现像素坐标、CRS 坐标与 WGS 84 经纬度之间的换算、CRS 间坐标变换，以及 GDAL 风格目标网格的推导；不包含像素重采样。
- **WebAssembly**：`wasm` 子包提供 JavaScript 接口，可在浏览器或 Node.js 中读取元数据、解码 `rgba8` 或原始样本（包括 float DEM）、读取 GeoTIFF 信息，以及将 RGBA8 像素编码为 TIFF。

## 支持范围

| 能力 | 状态 | 说明 |
|---|---|---|
| 经典 TIFF / BigTIFF | ✅ | 魔数 42 / 43，支持 `II` 和 `MM` 字节序、64 位偏移 |
| IFD 结构 | ✅ | 多页 IFD 链、SubIFD（缩略图/金字塔）、Exif / GPS / Interop IFD |
| 像素布局 | ✅ | 条带、瓦片、chunky、分平面（PlanarSeparate） |
| 解码压缩 | ✅ | 不压缩（1）、LZW（5）、Deflate（8）、旧式 Deflate（32946）、PackBits（32773） |
| 编码压缩 | ✅ | 不压缩、LZW、Deflate、PackBits；Deflate 支持 zlib 等级 1–9 |
| 预测器 | ✅ | 水平差分（2）：8/16/32/64 位样本；浮点（3）：float32/float64 |
| 样本类型 | ✅ | uint 1/2/4/8/16/32/64 位（1/2/4 位为打包存储）、int 8/16/32/64 位、IEEE float32/float64 |
| 光度解释 | ✅ | MinIsWhite、MinIsBlack、Palette、Mask、RGB、CMYK（Separated）、YCbCr（1×1、8 位） |
| FillOrder | ✅ | MSB-first（1）；LSB-first（2）按 libtiff 的做法，在解压前对原始块字节逐位反转 |
| `ToImage` | ✅ | 无符号 1/2/4/8/16 位：灰度、灰度+alpha、调色板、RGB(A)、CMYK、YCbCr 1×1 |
| 元数据编辑 | ✅ | 可增删改任意标签；未修改的数据保持原样；自动重新计算 IFD 指针和块偏移 |
| GeoTIFF | ✅ | GeoKey 目录、double/ascii 参数、PixelScale、Tiepoint、Transformation、EPSG、NODATA |
| 坐标系转换 | ✅ | `reproject` 经 simple-proj 实现像素 ↔ CRS ↔ WGS 84；内置 EPSG 快捷码 4326、4269、3857、900913、UTM 32601–32660 / 32701–32760 |
| 构建目标 | ✅ | `CGO_ENABLED=0`，支持 linux / windows / macos 以及 `GOOS=js GOARCH=wasm` |

### 不支持

以下情况返回 `ErrUnsupported`（部分返回 `ErrTooLarge` 或 `ErrCorrupt`）：

- CCITT 1D / G3 / G4、JPEG / 旧式 JPEG、JPEG 2000、ZSTD、LZMA、WebP、LERC 等上表之外的压缩方式，以及旧式 LZW。
- 子采样 YCbCr（`YCbCrSubSampling` 不为 1×1）和非默认的 `YCbCrCoefficients`。
- 24 位打包样本、16 位半精度浮点、复数样本（SampleFormat 5/6）。
- 未识别的、值为文件偏移量的私有标签在写出时不会重新定位；Exif MakerNote 按原字节保留，不做重定位。
- `tiff` 与 `geotiff` 不提供跨 CRS 投影。`reproject` 没有完整 EPSG 数据库，只能解析内置快捷码，其它 CRS 需要传入显式 PROJ 字符串或 WKT；不支持 NTv2/HARN 基准网格，也不做像素重采样。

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

### 解码为 `image.Image`

```go
img, err := tiff.Decode(file)                // io.Reader，也支持标准库 image.Decode
cfg, err := tiff.DecodeConfig(file)          // 只读取尺寸与颜色模型，不解码像素

f, err := tiff.Parse(file)                   // io.ReaderAt，惰性解析，不读取像素
if err != nil {
	return err
}
img, err = f.Decode()                       // 第一个 IFD
for _, ifd := range f.IFDs {                 // 每一页、每级缩略图都是一个 IFD
	img, err := ifd.Decode()                 // *image.Gray、*image.NRGBA64、*image.CMYK 等
	_ = img
	_ = err
}
```

`Decode` 的输出类型由光度解释和样本布局决定：`*image.Gray` / `*image.Gray16`（灰度）、
`*image.RGBA64`（调色板）、`*image.RGBA` / `*image.RGBA64`（RGB，预乘 alpha）、
`*image.NRGBA` / `*image.NRGBA64`（非预乘 alpha 的 RGB、灰度+alpha）、`*image.CMYK`，
以及 1×1 采样 8 位 YCbCr 转换得到的 `*image.RGBA`。

### 解码为 `*tiff.Raster`

任意位深和样本类型都可以使用这种方式，包括 float DEM、有符号 32/64 位数据：

```go
r, err := f.DecodeRaster()                   // 或 tiff.DecodeRaster(reader)
if err != nil {
	return err
}
elev := r.At(x, y, 0)                        // 按样本类型转换为 float64
r.Set(x, y, 0, elev)                         // 四舍五入并截断到样本取值范围
raw := r.Raw(x, y, 0)                        // 读取原始位模式
r.SetRaw(x, y, 0, raw)
```

`Raster` 使用行主序、chunky、小端布局；子字节样本按 MSB-first 打包，每行按字节对齐。
字段包括 `Width`、`Height`、`SamplesPerPixel`、`BitsPerSample`、`SampleFormat`、
`Photometric`、`ExtraSamples`、`ColorMap`、`Stride`、`Pix`。`(*Raster).ToImage()` 只接受
无符号 1–16 位样本，有符号、浮点和 32/64 位样本会返回包装了 `tiff.ErrUnsupported` 的错误。

### 查看和编辑元数据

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

标签构造器包括 `NewUintEntry`、`NewIntEntry`、`NewFloatEntry`、`NewRationalEntry`、
`NewStringEntry`、`NewBytesEntry`、`NewUndefinedEntry`。`Entry.Value` 在内存中统一按小端
存放，读写时自动按文件字节序转换。`SubIFDs`、`ExifIFD`、`GPSIFD`、`InteropIFD` 这几个
指针标签由结构体的同名字段管理，写出时由 `WriteTo` 生成，`SetEntry` 不接受手动设置。

如果不解码像素、只想替换压缩数据，可以使用 `ifd.SetStrips(blocks)` 或
`ifd.SetTiles(blocks)`；原始数据可通过 `ifd.StripData()` / `ifd.TileData()` 惰性读取。

### 编码

```go
// 标准库图像编码为单页 TIFF：
err := tiff.Encode(w, img, &tiff.EncodeOptions{
	Compression:  tiff.CompressionDeflate,
	Predictor:    tiff.PredictorHorizontal,
	Order:        tiff.LittleEndian,
	RowsPerStrip: 64,
})

// Raster 编码为瓦片式 BigTIFF：
err = tiff.EncodeRaster(w, r, &tiff.EncodeOptions{
	Compression: tiff.CompressionLZW,
	Predictor:   tiff.PredictorFloat,         // 仅支持 float32/float64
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

`EncodeOptions` 的零值表示 Deflate 压缩、不使用预测器、经典 TIFF、小端、chunky 布局、整幅
图像作为一个条带。瓦片边长必须是 16 的倍数；预测器必须配合压缩使用，浮点预测器只能用于
float32/float64 样本。`Encode(img, …)` 直接接受 `*image.Gray`、`*image.Gray16`、
`*image.NRGBA`、`*image.NRGBA64`、`*image.RGBA`、`*image.RGBA64`、`*image.Paletted`、
`*image.CMYK`（支持 `Bounds().Min` 非零的子图），其它图像类型按 8 位 NRGBA 转换。
`ExtraTags` 用于向每个 IFD 追加自定义标签（例如 GeoTIFF 键）；描述像素布局的结构标签为保留
标签，不能覆盖。

### GeoTIFF

```go
g, err := geotiff.FromFile(f)                // 或 geotiff.Parse(ifd)，可读取任意页/缩略图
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
mx, my, err = g.ModelAtPixel(col, row)      // 等价于对 PixelCenter 的结果调用 Transform

epsg, ok := g.EPSGCode()                     // 只检查与模型 CRS 类型对应的键
nodata, hasNodata := g.NodataValue()
```

`Transform` 优先使用 `ModelTransformation`（34264），否则使用 `ModelPixelScale`（33550）
加第一个 `ModelTiepoint`（33922）；两者都不完整时返回 `geotiff.ErrNoTransform`，矩阵奇异时
`Affine.Invert` 返回 `geotiff.ErrSingular`。`EPSGCode` 按 `GTModelTypeGeoKey` 选择键：投影
模型只读取 `ProjectedCSTypeGeoKey`，地理或地心模型只读取 `GeographicTypeGeoKey`；用户自定义
的投影 CRS 不会回退到基准地理坐标系的代码。GeoKey 可通过 `g.Keys`、`g.Key(id)`、
`g.Short/Float/Text(id)` 读取；`g.PixelIsPoint()` 和 `g.PixelIsArea()` 返回栅格类型；
`g.CRSDescription()` 返回常见 EPSG 代码的名称。

### 坐标系转换（`reproject` 子包）

`reproject` 依赖作者自己的纯 Go 库 [simple-proj](https://github.com/knoweather/simple-proj)
v0.3.0，用于从 GeoKeys 或显式 PROJ/WKT 定义解析 CRS、在角点锚定的像素坐标与 CRS 坐标及
WGS 84 经纬度之间互相换算、转换到任意目标 CRS，以及推导 GDAL 风格的目标网格：

```go
import "github.com/knoweather/simple-tiff/reproject"

ref, err := reproject.New(g, nil)            // nil：从 GeoKeys 解析 CRS
lon, lat, err := ref.PixelToLonLat(3.5, 5.5) // 像素 (3,5) 的中心
u, v, err := ref.LonLatToPixel(lon, lat)

toMerc, err := ref.ToEPSG(3857)
mx, my, err := toMerc.Forward(3.5, 5.5)
u, v, err = toMerc.Inverse(mx, my)

// 非快捷 EPSG：传入显式 PROJ 字符串或 WKT。
crs, err := reproject.CRSFromDefinition("+proj=utm +zone=50 +ellps=WGS84 +units=m")
ref, err = reproject.New(g, crs)

dst, err := ref.SuggestedGrid(32, 32, crs)  // 32x32 源图对应的目标网格
```

simple-proj 没有 EPSG 数据库，自动解析只覆盖 **EPSG:4326、4269、3857、900913 以及
WGS 84 UTM 32601–32660 / 32701–32760**；其它代码返回 `reproject.ErrUnsupportedCRS`。
像素重采样不在本包范围内（可交给 `simple-sat/warp` 等）。坐标约定和更多细节见
[reproject/README.md](./reproject/README.md)。

### 使用编码器写入 GeoTIFF 标签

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

`wasm/` 是包 `wasm`（构建标签 `js && wasm`），入口位于 `cmd/tiffwasm`。加载后
`globalThis` 上会注册以下函数，调用失败时返回以 `"error: "` 开头的字符串，不抛出异常：

`tiffOpen(bytes)`、`tiffClose()`、`tiffSummary()`、`tiffGeo(ifd?)`、`tiffPixels(ifd?)`、
`tiffRaster(ifd?)`、`tiffEncode(width, height, rgba, compression?)`。

```sh
GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
node wasm/test/run.mjs          # 在 Node 中完整测试 JavaScript 接口
```

字段说明、浏览器和 Node.js 加载示例及返回值定义见 [wasm/README.md](./wasm/README.md)。

## 目录结构

```
tiff.go       包文档、哨兵错误、枚举常量
tags.go       标签编号、TagName、各枚举类型的 String 方法
entry.go      Entry 类型及其构造函数和读取函数
file.go       File / IFD 模型、Parse、WriteTo（偏移计算与标签值保留）
raster.go     Raster 内存布局、At/Set/Raw/SetRaw、NewRaster
decode.go     IFD.Decode：条带/瓦片规划、解压、预测器、解包
toimage.go    Raster.ToImage：灰度、调色板、RGB(A)、CMYK、YCbCr 转换
encode.go     EncodeOptions、Encode / EncodeRaster / Encoder
compress.go   LZW、Deflate、PackBits 块级编解码
predict.go    预测器 2（水平差分）与预测器 3（浮点字节平面）
geotiff/      GeoKey 解析、仿射变换、EPSG 名称表
reproject/    基于 simple-proj 的像素/CRS/经纬度换算
wasm/         JavaScript 绑定（wasm.go）、说明文档与 Node 测试（test/run.mjs）
cmd/tiffwasm/ WebAssembly 入口命令
testdata/     codec 与 decode 的测试文件及生成脚本
docs/         logo.svg 及其导出的 PNG / WebP / favicon
```

## 测试

```sh
CGO_ENABLED=0 go test ./...      # 根包、geotiff、reproject 的全部测试
CGO_ENABLED=0 go vet ./...
gofmt -l .
node wasm/test/run.mjs           # 需要 Go 和 Node
```

- `testdata/decode/` 中的 TIFF 测试文件大部分由 tifffile 生成，另有内置的 Python 写入器用于
  构造 tifffile 无法写出的布局（FillOrder 2、1/2/4 位调色板、畸形文件等）。期望的
  `Raster.Pix` 与 `ToImage` 像素由生成脚本独立计算，Go 测试逐字节比对。
- `testdata/codec/` 保存 LZW、PackBits、zlib 与预测器 2/3 的参考向量：既有 imagecodecs、
  libtiff、tifffile 编码的数据供本库解码，也有本库编码后由这些工具解码验证的结果。
- `geotiff/testdata/` 与 `reproject` 的坐标期望值由生成脚本按公式独立计算，`reproject` 还
  使用 pyproj 3.8.0 复核，不依赖本库或 simple-proj 的输出。
- 测试文件和生成脚本都已提交，运行 `go test` 不需要 Python；只有重新生成测试文件时才需要
  `tifffile`、`imagecodecs`、`numpy`、`Pillow`，重新计算 reproject 的期望值需要 `pyproj`。

## 致谢

Go gopher 形象由 [Renee French](https://reneefrench.blogspot.com/) 设计，采用
[CC BY 3.0](https://creativecommons.org/licenses/by/3.0/) 许可。`docs/logo.svg` 是沿用它风格的原创插画：
一只戴着橙黄色测绘帽、抱着带定位标记地图的 gopher，地图上的虚线网格和定位图钉对应 TIFF 的瓦片划分与
GeoTIFF 的坐标信息。

## 许可证

MIT，见 [LICENSE](./LICENSE)。
