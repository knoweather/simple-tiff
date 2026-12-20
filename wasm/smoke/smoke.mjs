// wasm/smoke/smoke.mjs — wasm interface smoke test (Node, no browser).
//
// Run from the repo root:
//
//	node wasm/smoke/smoke.mjs
//
// The script resolves the Go toolchain itself:
//   - GO_BIN_DIR env var wins; the default is
//     %TEMP%\opencode\gotool\go\bin (Windows) or /usr/local/go/bin,
//     falling back to PATH's go.
//
// Flow: GOOS=js GOARCH=wasm go build -o <tmp>/tiff.wasm ./cmd/tiffwasm
//   → load $GOROOT/lib/wasm/wasm_exec.js in Node → boot the wasm binary
//   → assert the JS API end to end: error conventions, encode → open →
//   summary → pixels/raster round trip for every compression, GeoTIFF
//   fixtures (wgs84_area, dem_tiled_float32, plain, overview_subifd,
//   two_pages) and the ToImage-unsupported error path.
//   Any failed assert exits non-zero.

import fs from "node:fs";
import path from "node:path";
import os from "node:os";
import vm from "node:vm";
import crypto from "node:crypto";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { TextEncoder, TextDecoder } from "node:util";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "..", ".."); // repo root

// ---- 1. Go toolchain ----
const DEFAULT_GO_BIN =
	process.platform === "win32"
		? path.join(os.tmpdir(), "opencode", "gotool", "go", "bin")
		: "/usr/local/go/bin";
const GO_BIN = process.env.GO_BIN_DIR || DEFAULT_GO_BIN;

let goExe = "go";
const goCand = path.join(GO_BIN, process.platform === "win32" ? "go.exe" : "go");
if (fs.existsSync(goCand)) goExe = goCand;

const goEnv = {
	...process.env,
	PATH: GO_BIN + path.delimiter + (process.env.PATH || ""),
	CGO_ENABLED: "0",
	GOOS: "js",
	GOARCH: "wasm",
	GOTOOLCHAIN: "local",
};

// ---- 2. Build the wasm binary ----
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "tiffwasm-smoke-"));
const wasmPath = path.join(tmp, "tiff.wasm");
console.log("[smoke] go build ->", wasmPath);
try {
	execFileSync(goExe, ["build", "-o", wasmPath, "./cmd/tiffwasm"], {
		cwd: root,
		env: goEnv,
		stdio: "inherit",
	});
} catch (err) {
	throw new Error(
		`go build failed using ${JSON.stringify(goExe)}; install Go on PATH or point GO_BIN_DIR at its bin directory (${err.message})`
	);
}

// ---- 3. Locate wasm_exec.js ----
const goroot = execFileSync(goExe, ["env", "GOROOT"], { cwd: root, env: goEnv })
	.toString()
	.trim();
let wasmExec = path.join(goroot, "lib", "wasm", "wasm_exec.js");
if (!fs.existsSync(wasmExec)) {
	wasmExec = path.join(goroot, "misc", "wasm", "wasm_exec.js");
}
if (!fs.existsSync(wasmExec)) {
	throw new Error(`cannot find wasm_exec.js (tried $GOROOT/lib/wasm and $GOROOT/misc/wasm), GOROOT=${goroot}`);
}
console.log("[smoke] wasm_exec.js ->", wasmExec);

// ---- 4. Globals wasm_exec.js expects in Node ----
// Deliberately keep globalThis.fs untouched: wasm_exec.js installs a
// synchronous fs shim (browser-like).
globalThis.TextEncoder = TextEncoder;
globalThis.TextDecoder = TextDecoder;
globalThis.performance ??= performance;
globalThis.crypto ??= crypto;

// wasm_exec.js is a plain script (IIFE); evaluate it in the global context.
vm.runInThisContext(fs.readFileSync(wasmExec, "utf8"), { filename: wasmExec });

// ---- 5. Boot the wasm binary ----
const go = new Go();
const { instance } = await WebAssembly.instantiate(fs.readFileSync(wasmPath), go.importObject);
go.run(instance).catch((err) => {
	console.error("[smoke] go.run error:", err);
	process.exit(1);
});

async function waitFor(fn, timeoutMs = 15000) {
	const t0 = Date.now();
	while (Date.now() - t0 < timeoutMs) {
		if (fn()) return;
		await new Promise((r) => setTimeout(r, 10));
	}
	throw new Error("timeout waiting for Go-side global registration");
}

// ---- 6. Assert helpers ----
const must = (cond, msg) => {
	if (!cond) throw new Error(msg);
};

// expectErr asserts the "error: ..." string convention and returns the text.
function expectErr(v, what) {
	if (typeof v !== "string" || !v.startsWith("error: ")) {
		const got = typeof v === "string" ? JSON.stringify(v) : Object.prototype.toString.call(v);
		throw new Error(`${what}: expected "error: ..." string, got ${got}`);
	}
	return v;
}

// eqArr compares a JS number array against expected literals.
function eqArr(actual, want, what) {
	must(Array.isArray(actual), `${what}: expected an array, got ${Object.prototype.toString.call(actual)}`);
	must(actual.length === want.length, `${what}: length ${actual.length}, want ${want.length}`);
	for (let i = 0; i < want.length; i++) {
		must(actual[i] === want[i], `${what}[${i}] = ${actual[i]}, want ${want[i]}`);
	}
}

// eqBytes compares a Uint8Array against expected bytes value by value.
function eqBytes(actual, want, what) {
	must(actual instanceof Uint8Array, `${what}: expected a Uint8Array, got ${Object.prototype.toString.call(actual)}`);
	must(actual.byteLength === want.byteLength, `${what}: length ${actual.byteLength}, want ${want.byteLength}`);
	for (let i = 0; i < want.byteLength; i++) {
		if (actual[i] !== want[i]) throw new Error(`${what}[${i}] = ${actual[i]}, want ${want[i]}`);
	}
}

// tagOf looks up one summary tag entry by tag number.
const tagOf = (ifd, tag) => ifd.tags.find((t) => t.tag === tag);

// openFixture opens geotiff/testdata (or any repo-relative path) for reading.
function openFixture(rel) {
	const bytes = new Uint8Array(fs.readFileSync(path.join(root, rel)));
	const r = globalThis.tiffOpen(bytes);
	must(r === "", `tiffOpen(${rel}) failed: ${r}`);
}

async function main() {
	await waitFor(() => typeof globalThis.tiffOpen === "function");
	for (const fn of ["tiffOpen", "tiffClose", "tiffSummary", "tiffGeo", "tiffPixels", "tiffRaster", "tiffEncode"]) {
		must(typeof globalThis[fn] === "function", `globalThis.${fn} not registered`);
	}

	// ---- 1. error conventions: nothing open, bad input, bad arguments ----
	expectErr(globalThis.tiffSummary(), "tiffSummary with no file open");
	expectErr(globalThis.tiffGeo(), "tiffGeo with no file open");
	expectErr(globalThis.tiffGeo(0), "tiffGeo(0) with no file open");
	expectErr(globalThis.tiffPixels(), "tiffPixels with no file open");
	expectErr(globalThis.tiffRaster(0), "tiffRaster(0) with no file open");
	expectErr(globalThis.tiffOpen(new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0, 0, 0, 0])), "tiffOpen on non-TIFF bytes");
	expectErr(globalThis.tiffOpen(new Uint8Array(0)), "tiffOpen on empty bytes");
	expectErr(globalThis.tiffOpen(null), "tiffOpen(null)");
	expectErr(globalThis.tiffOpen("II*\u0000"), "tiffOpen(string)");
	// the failed opens must not leave a file behind
	expectErr(globalThis.tiffSummary(), "tiffSummary after failed opens");
	console.log("[smoke] error conventions ok");

	// ---- 2. encode 4x3 RGBA → open → summary → pixels/raster → close ----
	const w = 4, h = 3;
	const rgba = new Uint8Array(w * h * 4);
	for (let i = 0; i < w * h; i++) {
		rgba[4 * i] = (i * 37) & 0xff;
		rgba[4 * i + 1] = (i * 59) & 0xff;
		rgba[4 * i + 2] = 200;
		rgba[4 * i + 3] = (i * 23 + 128) & 0xff; // varying straight alpha: 128, 151, ...
	}
	const enc = globalThis.tiffEncode(w, h, rgba, "deflate");
	must(enc instanceof ArrayBuffer && enc.byteLength > 0, "tiffEncode should return TIFF bytes as an ArrayBuffer");
	must(globalThis.tiffOpen(new Uint8Array(enc)) === "", "tiffOpen on encoded bytes failed");

	const sum = globalThis.tiffSummary();
	must(sum.byteOrder === "II", `byteOrder ${sum.byteOrder}, want "II"`);
	must(sum.bigTIFF === false, `bigTIFF ${sum.bigTIFF}, want false`);
	must(sum.ifdCount === 1 && Array.isArray(sum.ifds) && sum.ifds.length === 1, `ifdCount ${sum.ifdCount}, want 1`);
	const ifd = sum.ifds[0];
	must(ifd.index === 0, `ifd.index ${ifd.index}, want 0`);
	must(ifd.width === 4 && ifd.height === 3, `summary size ${ifd.width}x${ifd.height}, want 4x3`);
	must(ifd.samplesPerPixel === 4, `samplesPerPixel ${ifd.samplesPerPixel}, want 4`);
	must(ifd.bitsPerSample === 8, `bitsPerSample ${ifd.bitsPerSample}, want 8`);
	must(ifd.sampleFormat === "uint", `sampleFormat ${ifd.sampleFormat}, want "uint"`);
	must(ifd.compression === "deflate" && ifd.compressionCode === 8, `compression ${ifd.compression}(${ifd.compressionCode}), want "deflate"(8)`);
	must(ifd.photometric === "rgb" && ifd.photometricCode === 2, `photometric ${ifd.photometric}(${ifd.photometricCode}), want "rgb"(2)`);
	must(ifd.planar === "chunky" && ifd.planarCode === 1, `planar ${ifd.planar}(${ifd.planarCode}), want "chunky"(1)`);
	must(ifd.predictor === "none", `predictor ${ifd.predictor}, want "none"`);
	must(ifd.tiled === false, `tiled ${ifd.tiled}, want false`);
	must(ifd.tileWidth === 0 && ifd.tileHeight === 0, `tile size ${ifd.tileWidth}x${ifd.tileHeight}, want 0x0 for stripped`);
	must(ifd.rowsPerStrip === 3, `rowsPerStrip ${ifd.rowsPerStrip}, want 3`);
	must(ifd.stripCount === 1, `stripCount ${ifd.stripCount}, want 1`);
	must(ifd.tileCount === 0, `tileCount ${ifd.tileCount}, want 0`);
	must(ifd.subIFDCount === 0, `subIFDCount ${ifd.subIFDCount}, want 0`);
	must(Array.isArray(ifd.tags) && ifd.tags.length > 0, "summary tags should be a non-empty array");
	for (const t of ifd.tags) {
		must(
			typeof t.tag === "number" && typeof t.name === "string" && typeof t.type === "string" && typeof t.count === "number",
			`tag entry malformed: ${JSON.stringify(t)}`
		);
		must("value" in t, `tag ${t.tag} (${t.name}) has no value property`);
	}
	const iw = tagOf(ifd, 256);
	must(iw && iw.name === "ImageWidth" && iw.type === "LONG" && iw.count === 1 && iw.value === 4, `ImageWidth tag ${JSON.stringify(iw)}`);
	const bps = tagOf(ifd, 258);
	must(
		bps && bps.name === "BitsPerSample" && bps.count === 4 && Array.isArray(bps.value) && bps.value.length === 4 && bps.value.every((v) => v === 8),
		`BitsPerSample tag ${JSON.stringify(bps)}`
	);
	must(tagOf(ifd, 277) && tagOf(ifd, 277).value === 4, "SamplesPerPixel tag should report 4");
	console.log("[smoke] encode summary ok:", `width=${ifd.width} height=${ifd.height} spp=${ifd.samplesPerPixel} compression=${ifd.compression} tags=${ifd.tags.length}`);

	const px = globalThis.tiffPixels();
	must(px && typeof px === "object", "tiffPixels should return an object");
	must(px.dtype === "rgba8", `pixels dtype ${px.dtype}, want "rgba8"`);
	must(px.width === w && px.height === h, `pixels size ${px.width}x${px.height}, want ${w}x${h}`);
	eqBytes(px.bytes, rgba, "pixels.bytes");

	const raw = globalThis.tiffRaster();
	must(raw && typeof raw === "object", "tiffRaster should return an object");
	must(raw.dtype === "uint8", `raster dtype ${raw.dtype}, want "uint8"`);
	must(raw.width === w && raw.height === h, `raster size ${raw.width}x${raw.height}, want ${w}x${h}`);
	must(raw.samplesPerPixel === 4, `raster samplesPerPixel ${raw.samplesPerPixel}, want 4`);
	must(raw.bitsPerSample === 8, `raster bitsPerSample ${raw.bitsPerSample}, want 8`);
	must(raw.sampleFormat === "uint", `raster sampleFormat ${raw.sampleFormat}, want "uint"`);
	must(raw.photometric === "rgb", `raster photometric ${raw.photometric}, want "rgb"`);
	must(raw.stride === w * 4, `raster stride ${raw.stride}, want ${w * 4}`);
	eqBytes(raw.bytes, rgba, "raster.bytes");
	console.log("[smoke] pixels/raster round trip ok: alpha and colour preserved byte-exact");

	// close: no return value, and every subsequent call reports "error: ..."
	must(globalThis.tiffClose() === undefined, "tiffClose should return undefined");
	expectErr(globalThis.tiffSummary(), "tiffSummary after tiffClose");
	expectErr(globalThis.tiffPixels(), "tiffPixels after tiffClose");
	expectErr(globalThis.tiffGeo(0), "tiffGeo after tiffClose");
	expectErr(globalThis.tiffRaster(), "tiffRaster after tiffClose");

	// ---- 2b. compression variants: strings, numeric codes, default ----
	const variants = [
		[undefined, "deflate", 8], // omitted → Deflate
		[null, "deflate", 8],
		[0, "deflate", 8],
		[8, "deflate", 8],
		["deflate", "deflate", 8],
		["lzw", "lzw", 5],
		[5, "lzw", 5],
		["none", "none", 1],
		[1, "none", 1],
		["packbits", "packbits", 32773],
		[32773, "packbits", 32773],
	];
	for (const [arg, name, code] of variants) {
		const label = `compression ${arg === undefined ? "(omitted)" : String(arg)}`;
		const out = arg === undefined ? globalThis.tiffEncode(w, h, rgba) : globalThis.tiffEncode(w, h, rgba, arg);
		must(out instanceof ArrayBuffer && out.byteLength > 0, `${label}: tiffEncode should return TIFF bytes`);
		const err = globalThis.tiffOpen(new Uint8Array(out));
		must(err === "", `${label}: tiffOpen failed: ${err}`);
		const s = globalThis.tiffSummary();
		const d = s.ifds[0];
		must(d.compression === name && d.compressionCode === code, `${label}: got ${d.compression}(${d.compressionCode}), want ${name}(${code})`);
		must(d.width === w && d.height === h && d.samplesPerPixel === 4 && d.bitsPerSample === 8, `${label}: geometry changed`);
		must(d.photometric === "rgb" && d.tiled === false, `${label}: photometric/tiled changed`);
		eqBytes(globalThis.tiffPixels().bytes, rgba, `${label}: pixels.bytes`);
		const r = globalThis.tiffRaster();
		must(r.dtype === "uint8" && r.photometric === "rgb", `${label}: raster ${r.dtype}/${r.photometric}`);
		eqBytes(r.bytes, rgba, `${label}: raster.bytes`);
		globalThis.tiffClose();
	}
	console.log("[smoke] compression variants ok:", variants.map((v) => (v[0] === undefined ? "default" : String(v[0]))).join(", "));

	// ---- 2c. argument validation: bad sizes, bad rgba, bad compression ----
	expectErr(globalThis.tiffEncode(w, h, new Uint8Array(10), "deflate"), "tiffEncode with short rgba");
	expectErr(globalThis.tiffEncode(w, h, new Uint8Array(w * h * 4 + 1)), "tiffEncode with oversized rgba");
	expectErr(globalThis.tiffEncode(0, h, rgba), "tiffEncode with width 0");
	expectErr(globalThis.tiffEncode(w, -1, rgba), "tiffEncode with negative height");
	expectErr(globalThis.tiffEncode(w, h, rgba, "bogus"), "tiffEncode with unknown compression string");
	expectErr(globalThis.tiffEncode(w, h, rgba, 7), "tiffEncode with unsupported compression code");
	expectErr(globalThis.tiffEncode(w, h, rgba, true), "tiffEncode with boolean compression");
	expectErr(globalThis.tiffEncode("4", h, rgba), "tiffEncode with non-numeric width");
	expectErr(globalThis.tiffEncode(w, 3.5, rgba), "tiffEncode with fractional height");
	expectErr(globalThis.tiffEncode(w, h, null), "tiffEncode with null rgba");
	expectErr(globalThis.tiffSummary(), "tiffSummary after failed encodes"); // encodes never open a file

	// ---- 2d. input flexibility: ArrayBuffer rgba, TypedArray sub-view with byteOffset ----
	const encFromBuf = globalThis.tiffEncode(w, h, rgba.buffer, "none");
	must(encFromBuf instanceof ArrayBuffer, "tiffEncode(ArrayBuffer) should return TIFF bytes");
	must(globalThis.tiffOpen(new Uint8Array(encFromBuf)) === "", "tiffOpen on ArrayBuffer-encoded bytes failed");
	must(globalThis.tiffSummary().ifds[0].width === w, "width mismatch after opening ArrayBuffer-encoded bytes");
	must(globalThis.tiffPixels().bytes.every((v, i) => v === rgba[i]), "pixels mismatch after ArrayBuffer rgba encode");
	globalThis.tiffClose();

	const padded = new Uint8Array(encFromBuf.byteLength + 5);
	padded.set(new Uint8Array(encFromBuf), 3);
	const view = padded.subarray(3, 3 + encFromBuf.byteLength);
	must(view.byteOffset === 3 && view.byteLength === encFromBuf.byteLength, "subarray view should start at byteOffset 3");
	// the whole buffer starts with zero padding, not a TIFF header
	expectErr(globalThis.tiffOpen(padded.buffer), "tiffOpen(padded ArrayBuffer) should reject non-TIFF leading bytes");
	must(globalThis.tiffOpen(view) === "", "tiffOpen(subarray view with byteOffset 3) failed");
	must(globalThis.tiffSummary().ifds[0].width === w, "width mismatch after opening an offset sub-view");
	globalThis.tiffClose();

	// ---- 2e. optional ifdIndex handling on a single-IFD file ----
	must(globalThis.tiffOpen(new Uint8Array(enc)) === "", "reopen encoded bytes failed");
	for (const [v, label] of [
		[globalThis.tiffPixels(), "no arg"],
		[globalThis.tiffPixels(null), "null"],
		[globalThis.tiffPixels(undefined), "undefined"],
		[globalThis.tiffRaster(), "no arg"],
		[globalThis.tiffRaster(null), "null"],
	]) {
		must(v && typeof v === "object" && v.width === w && v.height === h, `tiffPixels/tiffRaster(${label}) should address IFD 0`);
	}
	must(globalThis.tiffGeo().ifdIndex === 0, "tiffGeo() should default to IFD 0");
	must(globalThis.tiffGeo(null).ifdIndex === 0, "tiffGeo(null) should default to IFD 0");
	must(globalThis.tiffGeo(undefined).ifdIndex === 0, "tiffGeo(undefined) should default to IFD 0");
	expectErr(globalThis.tiffPixels(1), "tiffPixels(1) on a single-IFD file");
	expectErr(globalThis.tiffPixels(-1), "tiffPixels(-1)");
	expectErr(globalThis.tiffPixels("0"), "tiffPixels('0')");
	expectErr(globalThis.tiffPixels(0.5), "tiffPixels(0.5)");
	expectErr(globalThis.tiffGeo("0"), "tiffGeo('0')");
	expectErr(globalThis.tiffGeo(1), "tiffGeo(1) on a single-IFD file");
	expectErr(globalThis.tiffRaster(NaN), "tiffRaster(NaN)");
	globalThis.tiffClose();
	console.log("[smoke] argument validation and input flexibility ok");

	// ---- 3. GeoTIFF fixture: geographic WGS 84, PixelIsArea, stripped uint16 ----
	openFixture("geotiff/testdata/wgs84_area.tif");
	const s3 = globalThis.tiffSummary();
	must(s3.ifdCount >= 1, `wgs84_area: ifdCount ${s3.ifdCount}, want >= 1`);
	const d3 = s3.ifds[0];
	must(d3.width === 8 && d3.height === 8, `wgs84_area: size ${d3.width}x${d3.height}, want 8x8`);
	must(d3.samplesPerPixel === 1 && d3.bitsPerSample === 16, `wgs84_area: spp/bits ${d3.samplesPerPixel}/${d3.bitsPerSample}, want 1/16`);
	must(d3.sampleFormat === "uint", `wgs84_area: sampleFormat ${d3.sampleFormat}, want "uint"`);
	must(d3.photometric === "min-is-black" && d3.photometricCode === 1, `wgs84_area: photometric ${d3.photometric}(${d3.photometricCode}), want "min-is-black"(1)`);
	must(d3.tiled === false && d3.stripCount >= 1, `wgs84_area: tiled/stripCount ${d3.tiled}/${d3.stripCount}, want false/>=1`);
	const nodataTag = tagOf(d3, 42113);
	must(nodataTag && nodataTag.name === "GDALNoData" && nodataTag.type === "ASCII" && nodataTag.value === "-9999", `wgs84_area: GDALNoData tag ${JSON.stringify(nodataTag)}`);
	const metaTag = tagOf(d3, 42112);
	must(
		metaTag && metaTag.name === "GDALMetadata" && metaTag.type === "ASCII" && typeof metaTag.value === "string" && metaTag.value.includes("AREA_OR_POINT"),
		`wgs84_area: GDALMetadata tag ${JSON.stringify(metaTag)}`
	);
	const keyDir = tagOf(d3, 34735);
	must(
		keyDir && keyDir.name === "GeoKeyDirectory" && keyDir.type === "SHORT" && keyDir.count === 36 && Array.isArray(keyDir.value) && keyDir.value.length === 16 &&
			keyDir.value[0] === 1 && keyDir.value[3] === 8,
		`wgs84_area: GeoKeyDirectory tag ${JSON.stringify(keyDir)}`
	);
	const tieTag = tagOf(d3, 33922);
	must(
		tieTag && tieTag.name === "ModelTiepoint" && tieTag.type === "DOUBLE" && tieTag.count === 6 && Array.isArray(tieTag.value) && tieTag.value.length === 6,
		`wgs84_area: ModelTiepoint tag ${JSON.stringify(tieTag)}`
	);

	const g3 = globalThis.tiffGeo(0);
	must(g3 && typeof g3 === "object", "wgs84_area: tiffGeo(0) should return an object");
	must(g3.ifdIndex === 0, `wgs84_area: geo.ifdIndex ${g3.ifdIndex}, want 0`);
	must(g3.hasGeo === true, `wgs84_area: hasGeo ${g3.hasGeo}, want true`);
	must(Array.isArray(g3.keys) && g3.keys.length === 8, `wgs84_area: keys length ${g3.keys && g3.keys.length}, want 8`);
	const k1024 = g3.keys.find((k) => k.id === 1024);
	must(k1024 && k1024.name === "GTModelTypeGeoKey", `wgs84_area: key 1024 ${JSON.stringify(k1024)}`);
	must(
		k1024.location === 0 && k1024.count === 1 && k1024.value === 2 && k1024.doubles === null && k1024.text === null,
		`wgs84_area: key 1024 fields ${JSON.stringify(k1024)}`
	);
	const k1026 = g3.keys.find((k) => k.id === 1026);
	must(
		k1026 && k1026.name === "GTCitationGeoKey" && k1026.location === 34737 && k1026.text === "WGS 84 / Geographic" && k1026.doubles === null,
		`wgs84_area: key 1026 ${JSON.stringify(k1026)}`
	);
	const k2057 = g3.keys.find((k) => k.id === 2057);
	must(
		k2057 && k2057.name === "GeogSemiMajorAxisGeoKey" && k2057.location === 34736 && Array.isArray(k2057.doubles) && k2057.doubles.length === 1 &&
			k2057.doubles[0] === 6378137 && k2057.text === null,
		`wgs84_area: key 2057 ${JSON.stringify(k2057)}`
	);
	for (const k of g3.keys) {
		must(
			typeof k.id === "number" && typeof k.name === "string" && typeof k.location === "number" && typeof k.count === "number" && typeof k.value === "number",
			`wgs84_area: key entry malformed ${JSON.stringify(k)}`
		);
		must(k.doubles === null || Array.isArray(k.doubles), `wgs84_area: key ${k.id} doubles should be an array or null`);
		must(k.text === null || typeof k.text === "string", `wgs84_area: key ${k.id} text should be a string or null`);
	}
	eqArr(g3.pixelScale, [0.01, 0.01, 0], "wgs84_area: pixelScale");
	eqArr(g3.tiepoints, [0, 0, 0, 116, 40, 0], "wgs84_area: tiepoints");
	must(g3.transformation === null, `wgs84_area: transformation ${JSON.stringify(g3.transformation)}, want null`);
	must(g3.affine !== null && typeof g3.affine === "object", "wgs84_area: affine should not be null");
	for (const k of ["a", "b", "c", "d", "e", "f"]) {
		must(typeof g3.affine[k] === "number" && Number.isFinite(g3.affine[k]), `wgs84_area: affine.${k} = ${g3.affine[k]} is not a finite number`);
	}
	must(
		g3.affine.a === 0.01 && g3.affine.b === 0 && g3.affine.c === 116 && g3.affine.d === 0 && g3.affine.e === -0.01 && g3.affine.f === 40,
		`wgs84_area: affine ${JSON.stringify(g3.affine)}, want {a:0.01,b:0,c:116,d:0,e:-0.01,f:40}`
	);
	must(g3.pixelIsPoint === false, `wgs84_area: pixelIsPoint ${g3.pixelIsPoint}, want false`);
	must(g3.epsg === 4326, `wgs84_area: epsg ${g3.epsg}, want 4326`);
	must(g3.crs === "EPSG:4326 WGS 84", `wgs84_area: crs ${JSON.stringify(g3.crs)}, want "EPSG:4326 WGS 84"`);
	must(g3.nodata === "-9999", `wgs84_area: nodata ${JSON.stringify(g3.nodata)}, want "-9999"`);
	must(g3.nodataValue === -9999, `wgs84_area: nodataValue ${g3.nodataValue}, want -9999`);
	must(typeof g3.gdalMetadata === "string" && g3.gdalMetadata.includes("AREA_OR_POINT"), `wgs84_area: gdalMetadata ${JSON.stringify(g3.gdalMetadata)}`);
	console.log("[smoke] wgs84_area geo ok:", `epsg=${g3.epsg} affine=[${g3.affine.a},${g3.affine.b},${g3.affine.c},${g3.affine.d},${g3.affine.e},${g3.affine.f}] keys=${g3.keys.length}`);

	// the same uint16 fixture through pixels (16→8 narrowing) and raster (native 16-bit LE)
	const p3 = globalThis.tiffPixels();
	must(p3.dtype === "rgba8" && p3.width === 8 && p3.height === 8 && p3.bytes.byteLength === 8 * 8 * 4, `wgs84_area: pixels ${p3.dtype} ${p3.width}x${p3.height} ${p3.bytes.byteLength}B`);
	for (let i = 3; i < p3.bytes.byteLength; i += 4) must(p3.bytes[i] === 255, `wgs84_area: pixels alpha at ${i} = ${p3.bytes[i]}, want 255`);
	const r3 = globalThis.tiffRaster();
	must(r3.dtype === "uint16" && r3.width === 8 && r3.height === 8 && r3.stride === 16, `wgs84_area: raster ${r3.dtype} ${r3.width}x${r3.height} stride ${r3.stride}`);
	must(r3.bytes.byteLength === 8 * 16, `wgs84_area: raster bytes length ${r3.bytes.byteLength}, want 128`);
	const dv3 = new DataView(r3.bytes.buffer, r3.bytes.byteOffset, r3.bytes.byteLength);
	must(dv3.getUint16(0, true) === 0 && dv3.getUint16(9 * 2, true) === 9 && dv3.getUint16(63 * 2, true) === 63, "wgs84_area: uint16 raster samples should be little-endian 0..63");

	// ---- 4. tiled float32 DEM: deflate tiles, ToImage unsupported, raster works ----
	openFixture("geotiff/testdata/dem_tiled_float32.tif"); // replaces the open wgs84_area file
	const s4 = globalThis.tiffSummary();
	must(s4.ifdCount === 1, `dem: ifdCount ${s4.ifdCount}, want 1`);
	const d4 = s4.ifds[0];
	must(d4.width === 32 && d4.height === 32, `dem: size ${d4.width}x${d4.height}, want 32x32`);
	must(d4.samplesPerPixel === 1 && d4.bitsPerSample === 32, `dem: spp/bits ${d4.samplesPerPixel}/${d4.bitsPerSample}, want 1/32`);
	must(d4.sampleFormat === "float", `dem: sampleFormat ${d4.sampleFormat}, want "float"`);
	must(d4.compression === "deflate" && d4.compressionCode === 8, `dem: compression ${d4.compression}(${d4.compressionCode}), want "deflate"(8)`);
	must(d4.tiled === true, `dem: tiled ${d4.tiled}, want true`);
	must(d4.tileWidth === 16 && d4.tileHeight === 16, `dem: tile size ${d4.tileWidth}x${d4.tileHeight}, want 16x16`);
	must(d4.tileCount === 4, `dem: tileCount ${d4.tileCount}, want 4`);
	must(d4.stripCount === 0, `dem: stripCount ${d4.stripCount}, want 0`);
	must(d4.rowsPerStrip === 0, `dem: rowsPerStrip ${d4.rowsPerStrip}, want 0 for a tiled IFD`);
	must(d4.subIFDCount === 0, `dem: subIFDCount ${d4.subIFDCount}, want 0`);

	const r4 = globalThis.tiffRaster(0);
	must(r4.dtype === "float32", `dem: raster dtype ${r4.dtype}, want "float32"`);
	must(r4.width === 32 && r4.height === 32, `dem: raster size ${r4.width}x${r4.height}, want 32x32`);
	must(r4.samplesPerPixel === 1, `dem: raster samplesPerPixel ${r4.samplesPerPixel}, want 1`);
	must(r4.bitsPerSample === 32, `dem: raster bitsPerSample ${r4.bitsPerSample}, want 32`);
	must(r4.sampleFormat === "float", `dem: raster sampleFormat ${r4.sampleFormat}, want "float"`);
	must(r4.photometric === "min-is-black", `dem: raster photometric ${r4.photometric}, want "min-is-black"`);
	must(r4.stride === 32 * 4, `dem: raster stride ${r4.stride}, want ${32 * 4}`);
	must(r4.bytes instanceof Uint8Array, "dem: raster.bytes should be a Uint8Array");
	must(r4.bytes.byteLength === 32 * 32 * 4, `dem: raster bytes length ${r4.bytes.byteLength}, want ${32 * 32 * 4}`);
	const dv4 = new DataView(r4.bytes.buffer, r4.bytes.byteOffset, r4.bytes.byteLength);
	const f32 = (x, y) => dv4.getFloat32((y * 32 + x) * 4, true); // samples are little-endian
	must(f32(0, 0) === -9999, `dem: sample(0,0) = ${f32(0, 0)}, want -9999 (nodata)`);
	must(f32(1, 0) === 100.25, `dem: sample(1,0) = ${f32(1, 0)}, want 100.25`);
	must(f32(0, 1) === 101.5, `dem: sample(0, 1) = ${f32(0, 1)}, want 101.5`);
	must(f32(30, 31) === 154, `dem: sample(30,31) = ${f32(30, 31)}, want 154`);
	must(f32(31, 31) === -9999, `dem: sample(31,31) = ${f32(31, 31)}, want -9999 (nodata)`);

	// ToImage does not support float32 → tiffPixels reports the "error: ..." convention.
	const pxErr = expectErr(globalThis.tiffPixels(0), "dem: tiffPixels(0) on a float32 raster");
	must(pxErr.includes("unsupported"), `dem: tiffPixels error should mention unsupported, got ${JSON.stringify(pxErr)}`);

	const g4 = globalThis.tiffGeo(0);
	must(g4.hasGeo === true && g4.epsg === 32650, `dem: hasGeo/epsg ${g4.hasGeo}/${g4.epsg}, want true/32650`);
	must(g4.crs === "EPSG:32650 WGS 84 / UTM zone 50N", `dem: crs ${JSON.stringify(g4.crs)}`);
	must(g4.pixelIsPoint === false, `dem: pixelIsPoint ${g4.pixelIsPoint}, want false`);
	must(
		g4.affine && g4.affine.a === 30 && g4.affine.b === 0 && g4.affine.c === 500000 && g4.affine.d === 0 && g4.affine.e === -30 && g4.affine.f === 4000000,
		`dem: affine ${JSON.stringify(g4.affine)}, want {a:30,b:0,c:500000,d:0,e:-30,f:4000000}`
	);
	must(g4.nodata === "-9999" && g4.nodataValue === -9999, `dem: nodata ${JSON.stringify(g4.nodata)}/${g4.nodataValue}, want "-9999"/-9999`);
	console.log("[smoke] dem_tiled_float32 ok:", `raster=${r4.dtype} ${r4.width}x${r4.height} stride=${r4.stride} tiffPixels="${pxErr.slice(0, 48)}..."`);

	// ---- 5. plain TIFF: no GeoTIFF tags → empty geo object with nulls ----
	openFixture("geotiff/testdata/plain.tif");
	const s5 = globalThis.tiffSummary();
	const d5 = s5.ifds[0];
	must(d5.width === 4 && d5.height === 4 && d5.samplesPerPixel === 1 && d5.bitsPerSample === 8, `plain: geometry ${d5.width}x${d5.height} spp=${d5.samplesPerPixel} bits=${d5.bitsPerSample}`);
	must(d5.photometric === "min-is-black", `plain: photometric ${d5.photometric}, want "min-is-black"`);
	must(d5.compression === "none" && d5.compressionCode === 1, `plain: compression ${d5.compression}(${d5.compressionCode}), want "none"(1)`);
	must(d5.tiled === false && d5.tileCount === 0, `plain: tiled/tileCount ${d5.tiled}/${d5.tileCount}, want false/0`);
	const g5 = globalThis.tiffGeo(0);
	must(g5.ifdIndex === 0 && g5.hasGeo === false, `plain: ifdIndex/hasGeo ${g5.ifdIndex}/${g5.hasGeo}, want 0/false`);
	must(Array.isArray(g5.keys) && g5.keys.length === 0, `plain: keys should be [], got ${JSON.stringify(g5.keys)}`);
	must(g5.pixelScale === null && g5.tiepoints === null && g5.transformation === null, "plain: geo arrays should be null when absent");
	must(g5.affine === null, `plain: affine ${JSON.stringify(g5.affine)}, want null`);
	must(g5.pixelIsPoint === false, `plain: pixelIsPoint ${g5.pixelIsPoint}, want false`);
	must(g5.epsg === null, `plain: epsg ${g5.epsg}, want null`);
	must(g5.crs === "", `plain: crs ${JSON.stringify(g5.crs)}, want ""`);
	must(g5.nodata === "", `plain: nodata ${JSON.stringify(g5.nodata)}, want ""`);
	must(g5.nodataValue === null, `plain: nodataValue ${g5.nodataValue}, want null`);
	must(g5.gdalMetadata === "", `plain: gdalMetadata ${JSON.stringify(g5.gdalMetadata)}, want ""`);
	const p5 = globalThis.tiffPixels();
	must(p5.dtype === "rgba8" && p5.width === 4 && p5.height === 4 && p5.bytes.byteLength === 64, `plain: pixels ${p5.dtype} ${p5.width}x${p5.height} ${p5.bytes.byteLength}B`);

	// Node Buffer (a Uint8Array subclass, usually a pooled sub-view) opens too.
	const nodeBuf = fs.readFileSync(path.join(root, "geotiff/testdata/plain.tif"));
	must(nodeBuf instanceof Uint8Array, "fs.readFileSync should return a Uint8Array (Buffer)");
	must(globalThis.tiffOpen(nodeBuf) === "", "tiffOpen(Node Buffer) failed");
	const g5buf = globalThis.tiffGeo(0);
	must(g5buf.ifdIndex === 0 && g5buf.hasGeo === false && g5buf.keys.length === 0, "plain: geo via Node Buffer should match the Uint8Array open");
	globalThis.tiffClose();

	// ---- 6. SubIFD fixture: the overview lives in SubIFDs, not the top-level chain ----
	openFixture("geotiff/testdata/overview_subifd.tif");
	const s6 = globalThis.tiffSummary();
	must(s6.ifdCount === 1, `overview: ifdCount ${s6.ifdCount}, want 1`);
	must(s6.ifds[0].subIFDCount === 1, `overview: subIFDCount ${s6.ifds[0].subIFDCount}, want 1`);
	must(s6.ifds[0].width === 32 && s6.ifds[0].height === 32, `overview: main size ${s6.ifds[0].width}x${s6.ifds[0].height}, want 32x32`);
	const g6 = globalThis.tiffGeo(0);
	must(g6.epsg === 32650 && g6.affine && g6.affine.a === 10 && g6.affine.e === -10 && g6.affine.c === 500000 && g6.affine.f === 4000000, `overview: geo(0) epsg/affine ${g6.epsg}/${JSON.stringify(g6.affine)}`);
	expectErr(globalThis.tiffGeo(1), "overview: tiffGeo(1) — SubIFDs are not top-level IFDs");
	const r6 = globalThis.tiffRaster(0);
	must(r6.dtype === "uint8" && r6.bytes.byteLength === 32 * 32, `overview: raster ${r6.dtype}/${r6.bytes.byteLength}, want uint8/1024`);
	must(r6.bytes[0] === 0 && r6.bytes[1] === 1 && r6.bytes[32] === 32 && r6.bytes[1023] === 255, `overview: raster samples ${r6.bytes[0]},${r6.bytes[1]},${r6.bytes[32]},${r6.bytes[1023]} should be 0,1,32,255`);
	globalThis.tiffClose();

	// ---- 7. multi-page fixture: ifdIndex selects the top-level IFD ----
	openFixture("geotiff/testdata/two_pages.tif");
	const s7 = globalThis.tiffSummary();
	must(s7.ifdCount === 2, `two_pages: ifdCount ${s7.ifdCount}, want 2`);
	must(s7.ifds[0].index === 0 && s7.ifds[1].index === 1, "two_pages: ifd indices should be 0 and 1");
	const g70 = globalThis.tiffGeo(0);
	const g71 = globalThis.tiffGeo(1);
	must(g70.ifdIndex === 0 && g70.epsg === 4326, `two_pages: geo(0) ifdIndex/epsg ${g70.ifdIndex}/${g70.epsg}, want 0/4326`);
	must(g71.ifdIndex === 1 && g71.epsg === 3857, `two_pages: geo(1) ifdIndex/epsg ${g71.ifdIndex}/${g71.epsg}, want 1/3857`);
	must(
		g71.affine && g71.affine.a === 5 && g71.affine.b === 0 && g71.affine.c === 1000 && g71.affine.e === -5 && g71.affine.f === 2000,
		`two_pages: geo(1) affine ${JSON.stringify(g71.affine)}, want {a:5,b:0,c:1000,d:0,e:-5,f:2000}`
	);
	const r70 = globalThis.tiffRaster(0);
	const r71 = globalThis.tiffRaster(1);
	must(r70.dtype === "uint8" && r70.bytes.byteLength === 64, `two_pages: raster(0) ${r70.dtype}/${r70.bytes.byteLength}, want uint8/64`);
	must(r70.bytes[0] === 0 && r70.bytes[1] === 1 && r70.bytes[2] === 2, `two_pages: raster(0) samples ${r70.bytes[0]},${r70.bytes[1]},${r70.bytes[2]} should be 0,1,2`);
	must(r71.dtype === "uint8" && r71.photometric === "min-is-black", `two_pages: raster(1) ${r71.dtype}/${r71.photometric}, want uint8/min-is-black`);
	must(r71.bytes.byteLength === 64 && r71.bytes.every((v) => v === 200), "two_pages: raster(1) should be 64 samples of 200");
	const p71 = globalThis.tiffPixels(1);
	must(p71.dtype === "rgba8" && p71.width === 8 && p71.height === 8, `two_pages: pixels(1) ${p71.dtype} ${p71.width}x${p71.height}, want rgba8 8x8`);
	must(p71.bytes[0] === 200 && p71.bytes[1] === 200 && p71.bytes[2] === 200 && p71.bytes[3] === 255, `two_pages: pixels(1) first pixel = ${p71.bytes[0]},${p71.bytes[1]},${p71.bytes[2]},${p71.bytes[3]}, want 200,200,200,255`);
	expectErr(globalThis.tiffGeo(2), "two_pages: tiffGeo(2) out of range");
	expectErr(globalThis.tiffRaster(2), "two_pages: tiffRaster(2) out of range");
	globalThis.tiffClose();
	expectErr(globalThis.tiffSummary(), "tiffSummary after the final tiffClose");

	console.log("[smoke] all asserts passed OK");
}

main()
	.then(() => process.exit(0))
	.catch((err) => {
		console.error("[smoke] failed:", err && err.stack ? err.stack : err);
		process.exit(1);
	});
