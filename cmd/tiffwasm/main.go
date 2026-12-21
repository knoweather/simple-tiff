//go:build js && wasm

// Command tiffwasm 是 simple-tiff 的 WebAssembly 入口命令（GOOS=js GOARCH=wasm）。
//
// 构建：GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
//
// 启动后下列函数注册到 globalThis（完整说明见 wasm 包文档与 wasm/README.md）：
//
//	tiffOpen(bytes)                解析 TIFF（Uint8Array/TypedArray/ArrayBuffer）；返回空串或错误串
//	tiffClose()                   关闭并释放当前文件
//	tiffSummary()                 容器与 IFD 摘要，含标签
//	tiffGeo([ifdIndex])           GeoTIFF 键、地理参考、CRS 与 nodata
//	tiffPixels([ifdIndex])        非预乘 RGBA8：{dtype: rgba8, width, height, bytes}
//	tiffRaster([ifdIndex])        原始解码样本：{dtype, width, height, ..., bytes}
//	tiffEncode(w, h, rgba [, compression]) 用 RGBA8 像素构造新 TIFF（ArrayBuffer）
//
// Command tiffwasm is the simple-tiff WebAssembly entry point
// (GOOS=js GOARCH=wasm). Build it with:
//
//	GOOS=js GOARCH=wasm go build -o tiff.wasm ./cmd/tiffwasm
//
// Once started, the following functions register on globalThis; full usage
// is in the wasm package docs (wasm/wasm.go):
//
//	tiffOpen(bytes)               parse a TIFF (Uint8Array/TypedArray/ArrayBuffer); "" or "error: ..."
//	tiffClose()                   discard the current file
//	tiffSummary()                 container and IFD summary, tags included
//	tiffGeo([ifdIndex])           GeoTIFF keys, georeferencing, CRS and nodata
//	tiffPixels([ifdIndex])        straight RGBA8: {dtype:"rgba8", width, height, bytes}
//	tiffRaster([ifdIndex])        native decoded samples: {dtype, width, height, ..., bytes}
//	tiffEncode(w, h, rgba [, compression]) new TIFF from RGBA8 pixels (ArrayBuffer)
package main

import "github.com/knoweather/simple-tiff/wasm"

func main() {
	wasm.Run()
}
