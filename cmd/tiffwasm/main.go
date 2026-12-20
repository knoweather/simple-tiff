//go:build js && wasm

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
