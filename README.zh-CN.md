# simple-tiff

[English](./README.md) | **简体中文**

纯 Go 的 **TIFF / BigTIFF / GeoTIFF** 读写与元数据编辑库——`CGO_ENABLED=0`，
不依赖 cgo、libtiff、libgeotiff、libz；标准库之外唯一的依赖是作者自己的纯 Go
[simple-proj](https://github.com/knoweather/simple-proj)（供 `reproject` 子包使用）。
同时提供面向浏览器与 Node.js 的 WebAssembly 构建。

- **经典 TIFF（魔数 42）与 BigTIFF（魔数 43）**，同时支持 `II` / `MM` 字节序、
  多页 IFD 链、**SubIFD**（缩略图/金字塔）以及 **Exif / GPS / 互操作 IFD**。
- **像素**：条带（strip）与瓦片（tile）、chunky 或分平面（planar）、
  1/2/4/8/16/32/64 位无符号与有符号整数、IEEE float32/float64；LZW、Deflate（zlib）、
  PackBits 与不压缩；水平差分（2）与浮点（3）预测器。
- **两种解码出口**：面向科研数据的统一 `*tiff.Raster`（含浮点 DEM），以及注册进
  `image.RegisterFormat` 的标准 `image.Image`（灰度、调色板、RGB/RGBA、CMYK、YCbCr 1×1）。
- **GeoTIFF**（`geotiff/` 子包）：GeoKey 目录、ModelPixelScale / ModelTiepoint /
  ModelTransformation、仿射模型↔栅格正逆变换、`PixelIsArea` / `PixelIsPoint` 语义、
  GDAL `NODATA` / `GDAL_METADATA`、EPSG 辅助函数。
- **CRS 重投影**（`reproject/` 子包）：把 GeoTIFF 元数据接到
  [simple-proj](https://github.com/knoweather/simple-proj)，提供像素 ↔ CRS ↔ WGS 84
  经纬度、任意两 CRS 间坐标变换与 GDAL 风格目标网格推导；详见
  [reproject/README.md](./reproject/README.md)。
- **编码**：`Raster` 或 `image.Image` → 单页/多页 TIFF；经典或 BigTIFF、任意字节序、
  条带或瓦片、chunky 或分平面、可选压缩与预测器、任意附加标签（可注入 GeoTIFF 键）。
- **改元数据不碰像素**：解析后的标签值字节与条带/瓦片载荷在回写时逐字节保留，
  只重新计算文件内偏移（及指针类标签）。
- **WebAssembly**：`wasm/` 提供 JS 绑定、`cmd/tiffwasm` 入口与 Node 冒烟测试——
  无需 cgo 与 libtiff，就能在浏览器或 Node 里查看元数据、解码（`rgba8` 与原始类型化
  raster）、读取 GeoTIFF 信息并编码 RGBA8 图像。

## 安装

```
go get github.com/knoweather/simple-tiff
```

```go
import (
	"github.com/knoweather/simple-tiff"          // 包名 tiff
	"github.com/knoweather/simple-tiff/geotiff"  // GeoTIFF 元数据与坐标变换
)
```

## 解码

### 解成 `image.Image`

```go
img, err := tiff.Decode(file) // io.Reader；标准库 image.Decode 也会自动识别

f, err := tiff.Parse(file) // io.ReaderAt：惰性解析，不读取像素数据
if err != nil {
	return err
}
img, err = f.Decode() // 第一个 IFD
cfg, err := tiff.DecodeConfig(file) // 只取尺寸与颜色模型

// 每一页 / 每级缩略图都是一个 IFD：
for i, ifd := range f.IFDs {
	img, err := ifd.Decode() // *image.Gray、*image.NRGBA64、*image.CMYK ……
	_ = img
	_ = i
}
```

`Decode` 根据光度解释与样本布局返回：`*image.Gray` / `*image.Gray16`（灰度）、
`*image.RGBA64`（调色板）、`*image.RGBA` / `*image.RGBA64`（RGB，预乘 alpha）、
`*image.NRGBA` / `*image.NRGBA64`（非预乘 alpha 的 RGB、灰度+alpha）、
`*image.CMYK`，以及 1×1 采样的 8 位 YCbCr 转出的 `*image.RGBA`。

### 解成 `*tiff.Raster`（任意样本类型，含浮点 DEM）

```go
f, err := tiff.Parse(file)
if err != nil {
	return err
}
r, err := f.DecodeRaster() // 或 tiff.DecodeRaster(reader)
if err != nil {
	return err
}

// Raster 为行主序、chunky、小端；子字节样本按 MSB-first 打包。
// At/Set 按样本类型取值，Raw/SetRaw 直接操作原始位模式。
elev := r.At(x, y, 0) // float32 DEM 也能直接得到 float64 高程值
r.Set(x, y, 0, elev)
```

`Raster` 字段：`Width`、`Height`、`SamplesPerPixel`、`BitsPerSample`、
`SampleFormat`、`Photometric`、`ExtraSamples`、`ColorMap`、`Stride`、`Pix`。
`(*Raster).ToImage()` 支持无符号 1–16 位；有符号、浮点、32/64 位会返回包装
`tiff.ErrUnsupported` 的错误（请直接使用 `Raster`）。

## 查看与编辑元数据

```go
f, err := tiff.Parse(file)
if err != nil {
	return err
}
ifd := f.IFDs[0]

w, _ := ifd.Uint(tiff.TagImageWidth)
desc, _ := ifd.String(tiff.TagImageDescription)
for _, e := range ifd.Entries {
	log.Printf("%d %-24s %-8s x%d", e.Tag, tiff.TagName(e.Tag), e.Type, e.Count)
}

ifd.SetString(tiff.TagImageDescription, "edited with simple-tiff")
ifd.Delete(tiff.TagArtist)
ifd.SetUint(tiff.TagOrientation, uint64(tiff.OrientationTopLeft))

// 回写：未触碰的标签值字节与压缩后的条带/瓦片载荷逐字节复制，
// 只重新生成偏移与指针类标签。
out, err := f.Bytes() // 或 f.WriteTo(w)
```

标签构造器（`NewUintEntry`、`NewIntEntry`、`NewFloatEntry`、`NewRationalEntry`、
`NewStringEntry`、`NewBytesEntry`、`NewUndefinedEntry`）用于构造类型化的值；
`Entry.Value` 在内存中始终是小端规范编码，写出时按文件字节序转换。

无需解码即可替换像素载荷：`ifd.SetStrips(blocks)` / `ifd.SetTiles(blocks)`；
原始载荷可通过 `ifd.StripData()` / `ifd.TileData()` 惰性读取。

## 编码

```go
// 任意标准库图像编码成单页 TIFF：
err := tiff.Encode(w, img, &tiff.EncodeOptions{
	Compression:  tiff.CompressionDeflate,
	Predictor:    tiff.PredictorHorizontal,
	Order:        tiff.LittleEndian,
	RowsPerStrip: 64,
})

// Raster（任意支持的样本类型）编码成瓦片式 BigTIFF：
err = tiff.EncodeRaster(w, r, &tiff.EncodeOptions{
	Compression: tiff.CompressionLZW,
	Predictor:   tiff.PredictorFloat, // 仅 float32/float64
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

`EncodeOptions` 零值表示：Deflate、无预测器、经典 TIFF、小端、chunky、整幅单条带。
支持编码的压缩：不压缩、LZW、Deflate、PackBits；预测器 2（8/16/32/64 位整数）
与 3（float32/64）；条带或瓦片（瓦片边长必须是 16 的倍数）；chunky 或分平面；
经典或 BigTIFF；任意字节序。`Encode(img, …)` 接受 `*image.Gray`、`*image.Gray16`、
`*image.NRGBA`、`*image.NRGBA64`、`*image.RGBA`、`*image.RGBA64`、`*image.Paletted`、
`*image.CMYK`，其它图像类型回退为 8 位 NRGBA。`ExtraTags` 会把任意条目（例如
GeoTIFF 键）注入写出的每个 IFD。

## GeoTIFF

```go
g, err := geotiff.FromFile(f) // 或 geotiff.Parse(ifd) 读取任意页/缩略图
if err != nil {
	return err
}
t, err := g.Transform() // 栅格坐标 (I,J) -> 模型坐标 (X,Y)，与 PixelIsArea/Point 无关
if err != nil {
	return err
}

mx, my := t.Model(i, j)       // 任意连续栅格坐标
bi, bj, ok := t.Raster(mx, my) // 逆变换；矩阵奇异时 ok == false

// 像素索引辅助函数会遵循 RasterType 键：
ci, cj := g.PixelCenter(col, row) // PixelIsArea 加 0.5，PixelIsPoint 不加
mx, my = t.Model(ci, cj)
mx, my, err = g.ModelAtPixel(col, row) // 一步完成 Transform + PixelCenter

epsg, ok := g.EPSGCode()
nodata, hasNodata := g.NodataValue()
```

`Transform` 优先使用 `ModelTransformation`（标签 34264），否则使用
`ModelPixelScale`（33550）加第一个 `ModelTiepoint`（33922）；两者都不完整时返回
`geotiff.ErrNoTransform`，矩阵退化时 `Affine.Invert` 返回 `geotiff.ErrSingular`。
GeoKey 通过 `g.Keys`、`g.Key(id)`、`g.Short/Float/Text(id)` 读取；
`g.PixelIsPoint()` / `g.PixelIsArea()` 报告栅格类型；`g.CRSDescription()` 给出
常见 EPSG 代码的名字。本包只做模型自身坐标系内的坐标换算，不同 CRS 之间的投影
转换请用下面的 `reproject` 子包。

### CRS 重投影（`reproject` 子包）

`reproject`（`github.com/knoweather/simple-tiff/reproject`）属于本模块；`tiff`、
`geotiff`、`wasm` 三个包只用标准库，`reproject` 额外依赖作者自己的纯 Go
[simple-proj](https://github.com/knoweather/simple-proj) v0.3.0 做投影计算，并补上
GeoTIFF 胶水：从 GeoKeys 或显式 PROJ/WKT 定义解析 CRS、角点锚定像素坐标 ↔ CRS ↔
WGS 84 经纬度互转、任意目标 CRS 变换，以及推导 GDAL 风格的目标网格。simple-proj
没有 EPSG 数据库，自动解析只覆盖 **EPSG:4326、4269、3857、900913 与 WGS 84 UTM
32601–32660 / 32701–32760**；其它代码返回 `reproject.ErrUnsupportedCRS`，需通过
`CRSFromDefinition` 传入显式定义。像素重采样不在范围内（交给 `simple-sat/warp` 等）。

```go
import "github.com/knoweather/simple-tiff/reproject"

ref, err := reproject.New(g, nil)          // nil：从 GeoKeys 解析 CRS
lon, lat, err := ref.PixelToLonLat(3.5, 5.5) // 像素 (3,5) 的中心
u, v, err := ref.LonLatToPixel(lon, lat)

toMerc, err := ref.ToEPSG(3857)
mx, my, err := toMerc.Forward(3.5, 5.5)
u, v, err = toMerc.Inverse(mx, my)

// 非快捷 EPSG：显式 PROJ 串或 WKT。
crs, err := reproject.CRSFromDefinition("+proj=utm +zone=50 +ellps=WGS84 +units=m")
ref, err = reproject.New(g, crs)

dst, err := ref.SuggestedGrid(32, 32, crs) // 32x32 源图的目标网格
```

坐标约定、范围与限制见 [reproject/README.md](./reproject/README.md)。

用编码器写 GeoTIFF 标签：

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

## 支持范围

| 方面 | 支持内容 |
| --- | --- |
| 容器 | 经典 TIFF（42）、BigTIFF（43）、`II`/`MM`、多页 IFD 链、SubIFD、Exif/GPS/互操作 IFD 指针 |
| 布局 | 条带、瓦片、chunky、分平面 |
| 压缩（解码） | 不压缩（1）、LZW（5）、Deflate（8）、旧 Deflate（32946）、PackBits（32773） |
| 压缩（编码） | 不压缩、LZW、Deflate、PackBits |
| 预测器 | 水平差分（2）：8/16/32/64 位样本；浮点（3）：float32/float64 |
| 样本类型 | uint/int 1/2/4/8/16/32/64 位（1/2/4 位打包仅无符号）；IEEE float32/float64 |
| 光度解释 | MinIsWhite、MinIsBlack、Palette、Mask、RGB、CMYK（Separated）、YCbCr（1×1、8 位） |
| FillOrder | MSB-first（1）；LSB-first（2）在解码时按位反转 |
| `ToImage` | 无符号 1/2/4/8/16 位：灰度、灰度+alpha、调色板、RGB(A)、CMYK、YCbCr 1×1 |
| GeoTIFF | GeoKey 目录、double/ascii 参数、PixelScale、Tiepoint、Transformation、GDAL NODATA / 元数据 |
| CRS 重投影（`reproject` 子包） | 经 simple-proj 做像素 ↔ CRS ↔ WGS 84；EPSG 快捷码 4326、4269、3857、900913、UTM 32601–32660 / 32701–32760；其它 CRS 用显式 PROJ/WKT；推导目标网格 |
| 构建目标 | `CGO_ENABLED=0`、linux/windows/macos、`GOOS=js GOARCH=wasm` |

### 不支持（返回 `ErrUnsupported`）

- CCITT Group 3/4 与 1D 传真压缩、JPEG / 旧式 JPEG、JPEG 2000、ZSTD、LZMA、WebP、
  LERC 等上表之外的编解码器；旧式 LZW。
- 子采样 YCbCr（`YCbCrSubSampling` 不是 1×1）。
- 24 位打包样本、16 位半精度浮点、复数（SampleFormat 5/6）。
- 重新编码或移动未知的“值为偏移量”的私有标签；Exif MakerNote 作为不透明字节原样保留，
  不做偏移重定位。
- `tiff` 与 `geotiff` 不做不同坐标参考系之间的投影转换（`reproject` 子包经
  simple-proj 覆盖上表 CRS）；无显式定义时不能解析任意 EPSG 代码、不支持 NTv2/HARN
  基准网格转换，`reproject` 也不做像素重采样。

## WebAssembly

绑定位于 `wasm/`（包 `wasm`，构建标签 `js && wasm`），入口 `cmd/tiffwasm`。
加载后会在 `globalThis` 上注册以下函数（可能失败的调用返回 `"error: ..."` 字符串，
不抛异常）：`tiffOpen(bytes)`、`tiffClose()`、`tiffSummary()`、`tiffGeo(ifd?)`、
`tiffPixels(ifd?)`、`tiffRaster(ifd?)`、`tiffEncode(width, height, rgba,
compression?)`。完整字段说明与浏览器/Node 示例见 [wasm/README.md](./wasm/README.md)。

```sh
GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
node wasm/smoke/smoke.mjs
```

## 测试

```sh
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .
```

测试夹具是由独立实现（tifffile、imagecodecs、Pillow）生成的真实 TIFF 文件，与参考原始
数据逐样本比对；编码器输出会用本库解码器回环，并用 tifffile/Pillow 交叉验证。夹具生成
脚本与数据放在一起（`testdata/*/gen*.py`），运行测试本身不需要 Python。

## 许可

MIT —— 见 [LICENSE](./LICENSE)。
