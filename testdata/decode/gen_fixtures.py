#!/usr/bin/env python3
"""Generate the decode-layer test fixtures in testdata/decode.

Run from anywhere with tifffile and numpy on PYTHONPATH:

    PYTHONPATH=/d/.tmp/pytiff python gen_fixtures.py

For every fixture <name>.tif the script writes

  <name>.json    metadata (geometry, tags, expected Raster fields, file names)
  <name>.raw     expected Raster.Pix bytes: row-major, chunky, little-endian
                 samples, sub-byte samples packed MSB first, rows byte aligned
  <name>.rgba16  expected img.At(x, y).RGBA() values of Raster.ToImage(), four
                 little-endian uint16 per pixel, when ToImage is expected to
                 succeed (otherwise the JSON carries "toimage_error")

Extra pages of multi-page files use <name>.p<i>.raw/.rgba16; SubIFD images use
<name>.sub<i>.raw/.rgba16. Files that must fail to decode live in errors/ and
only carry {"expected_error": ..., "config_dims": [...]}.

Expected data is computed from the logical samples by this script's own code,
independent of Go: tifffile supplies the mainstream files (compression,
predictors, tiles, byte orders, BigTIFF) and a small built-in writer produces
layouts tifffile cannot (FillOrder 2, 1/2/4-bit palettes, malformed files).
"""

import io
import json
import pathlib
import struct
import zlib

import numpy as np
import tifffile

HERE = pathlib.Path(__file__).resolve().parent
ERR = HERE / "errors"

# Tag values used below.
NONE, LZW, DEFLATE, OLDDEFLATE, PACKBITS = 1, 5, 8, 32946, 32773
WHITE, BLACK, RGB_P, PALETTE, MASK, CMYK, YCBCR = 0, 1, 2, 3, 4, 5, 6
PHOTO_NAMES = {WHITE: "miniswhite", BLACK: "minisblack", RGB_P: "rgb", PALETTE: "palette", MASK: "mask", CMYK: "separated", YCBCR: "ycbcr"}

rng = np.random.default_rng(20261220)


# ---------------------------------------------------------------------------
# random sample data


def rint(shape, dtype):
    """Random integers covering the dtype range."""
    dt = np.dtype(dtype)
    if dt == np.bool_:
        return rng.integers(0, 2, shape).astype(bool)
    if dt.kind == "f":
        return (rng.standard_normal(shape) * 100).astype(dt)
    info = np.iinfo(dt)
    if dt.kind == "u":
        return rng.integers(0, int(info.max) + 1, shape, dtype=np.uint64).astype(dt)
    if dt == np.int64:
        return rng.integers(-(1 << 62), 1 << 62, shape, dtype=np.int64)
    return rng.integers(int(info.min), int(info.max) + 1, shape, dtype=dt)


def with_edges(a):
    """Copy of integer array a with min/max values in the first and last cells."""
    out = a.copy()
    info = np.iinfo(out.dtype)
    flat = out.reshape(-1)
    flat[0] = info.min
    flat[1] = info.max
    flat[2] = info.min + 1
    flat[-1] = info.max
    return out


def premultiplied(shape, dtype):
    """Random premultiplied samples: alpha in the last channel, colour <= alpha.
    Alpha includes 0, max and half."""
    dt = np.dtype(dtype)
    info = np.iinfo(dt)
    a = rint(shape[:-1], dt)
    flat = a.reshape(-1)
    flat[0] = 0
    flat[1] = info.max
    flat[2] = info.max // 2
    af = a.astype(np.uint64)
    out = np.empty(shape, dtype=dt)
    out[..., -1] = a
    for c in range(shape[-1] - 1):
        r = rng.integers(0, 1 << 30, shape[:-1], dtype=np.uint64)
        out[..., c] = np.where(af == 0, 0, r % (af + 1)).astype(dt)
    return out


def bits_of(x):
    """Raw bit patterns of x as a (H, W, SPP) uint64 array."""
    x = np.asarray(x)
    if x.ndim == 2:
        x = x[..., None]
    dt = x.dtype
    if dt == np.bool_:
        return x.astype(np.uint64)
    if dt.kind in "fi":
        code = ("f" if dt.kind == "f" else "i") + str(dt.itemsize)
        return x.astype("<" + code).view("<u%d" % dt.itemsize).astype(np.uint64)
    return x.astype(np.uint64)


def pack_samples(a, bits, bo="<"):
    """Pack a (rows, cols, spp) array of unsigned sample values into TIFF rows:
    file byte order (bo) for whole-byte depths, MSB first with zero padding at
    the end of every row for sub-byte depths."""
    rows, cols, spp = a.shape
    if bits >= 8:
        dt = {8: "<u1", 16: bo + "u2", 32: bo + "u4", 64: bo + "u8"}[bits]
        return np.ascontiguousarray(a, dtype=dt).tobytes()
    shifts = np.arange(bits - 1, -1, -1, dtype=np.uint64)
    flat = a.reshape(rows, cols * spp).astype(np.uint64)
    bitmat = ((flat[:, :, None] >> shifts) & 1).astype(np.uint8)
    return np.packbits(bitmat.reshape(rows, cols * spp * bits), axis=1).tobytes()


def strip_blocks(arr, bits, rps, bo="<"):
    return [pack_samples(arr[y:y + rps], bits, bo) for y in range(0, arr.shape[0], rps)]


def tile_blocks(arr, bits, tw, th, bo="<"):
    h, w, spp = arr.shape
    out = []
    for ty in range(0, h, th):
        for tx in range(0, w, tw):
            tile = np.zeros((th, tw, spp), dtype=np.uint64)
            sub = arr[ty:ty + th, tx:tx + tw]
            tile[: sub.shape[0], : sub.shape[1]] = sub
            out.append(pack_samples(tile, bits, bo))
    return out


REVERSE_BITS = bytes(int("{:08b}".format(i)[::-1], 2) for i in range(256))


def reverse_bits(data):
    return data.translate(REVERSE_BITS)


def packbits_encode(data):
    """Minimal PackBits encoder: literal runs only."""
    out = bytearray()
    for i in range(0, len(data), 128):
        chunk = data[i:i + 128]
        out.append(len(chunk) - 1)
        out.extend(chunk)
    return bytes(out)


# ---------------------------------------------------------------------------
# expected Raster.Pix and ToImage results


def straight(v, a, mx, assoc, invert):
    """Straight gray value from stored sample v and alpha a (see toimage.go)."""
    v = v.astype(np.uint64).copy()
    a = a.astype(np.uint64)
    if assoc:
        zero = a == 0
        asafe = np.where(zero, 1, a)
        s = np.minimum((v * mx + a // 2) // asafe, mx)
        if invert:
            s = np.where(zero, 0, mx - s)
        return np.where(zero, 0, s)
    if invert:
        v = mx - v
    return v


def go_round(f):
    """math.Round: nearest integer, halves away from zero."""
    return np.where(f < 0, np.ceil(f - 0.5), np.floor(f + 0.5))


def expect_image(spec):
    """Return ('ok', kind, pixels) or ('error', 'unsupported'|'corrupt')."""
    arr = spec["arr"]
    photo, spp, bits, fmt = spec["photo"], spec["spp"], spec["bits"], spec["format"]
    mx = (1 << bits) - 1
    if fmt != "uint" or bits not in (1, 2, 4, 8, 16):
        return ("error", "unsupported")
    invert = photo == WHITE
    extra = spec["extra"] or []
    assoc = len(extra) > 0 and extra[0] == 1

    if photo in (WHITE, BLACK, MASK):
        if spp == 1:
            v = arr[..., 0]
            if bits == 16:
                return ("ok", "gray16", (mx - v if invert else v).astype(np.uint16)[..., None])
            if bits == 8:
                return ("ok", "gray8", (mx - v if invert else v).astype(np.uint8)[..., None])
            v = (mx - v) if invert else v
            return ("ok", "gray8", (v * 255 // mx).astype(np.uint8)[..., None])
        if spp == 2 and photo in (WHITE, BLACK):
            a, v = arr[..., 1], arr[..., 0]
            if bits == 16:
                v = straight(v, a, 65535, assoc, invert)
                return ("ok", "nrgba64", np.stack([v, v, v, a], axis=-1).astype(np.uint16))
            v8 = (v * 255 // mx).astype(np.uint64)
            a8 = (a * 255 // mx).astype(np.uint64)
            v8 = straight(v8, a8, 255, assoc, invert)
            return ("ok", "nrgba8", np.stack([v8, v8, v8, a8], axis=-1).astype(np.uint8))
        return ("error", "unsupported")

    if photo == PALETTE:
        if spp != 1 or bits > 8:
            return ("error", "unsupported")
        n = 1 << bits
        cm = spec["cmap"]
        if cm is None or len(cm) < 3 * n:
            return ("error", "corrupt")
        idx = arr[..., 0]
        px = np.stack([cm[idx], cm[n + idx], cm[2 * n + idx], np.full(idx.shape, 65535, dtype=np.uint16)], axis=-1)
        return ("ok", "rgba64", px)

    if photo == RGB_P:
        if spp < 3:
            return ("error", "unsupported")
        has_alpha = spp >= 4
        prem = (not has_alpha) or assoc
        if bits == 16:
            r, g, b = arr[..., 0], arr[..., 1], arr[..., 2]
            a = arr[..., 3] if has_alpha else np.full(arr.shape[:-1], 65535, dtype=np.uint64)
            return ("ok", "rgba64" if prem else "nrgba64", np.stack([r, g, b, a], axis=-1).astype(np.uint16))
        if bits == 8:
            r, g, b = arr[..., 0], arr[..., 1], arr[..., 2]
            a = arr[..., 3] if has_alpha else np.full(arr.shape[:-1], 255, dtype=np.uint64)
        else:
            r, g, b = arr[..., 0] * 255 // mx, arr[..., 1] * 255 // mx, arr[..., 2] * 255 // mx
            a = arr[..., 3] * 255 // mx if has_alpha else np.full(arr.shape[:-1], 255, dtype=np.uint64)
        return ("ok", "rgba8" if prem else "nrgba8", np.stack([r, g, b, a], axis=-1).astype(np.uint8))

    if photo == CMYK:
        if spp != 4:
            return ("error", "unsupported")
        if bits == 8:
            return ("ok", "cmyk", arr.astype(np.uint8))
        if bits == 16:
            return ("ok", "cmyk", ((arr * 255 + 32767) // 65535).astype(np.uint8))
        return ("error", "unsupported")

    if photo == YCBCR:
        if spp != 3 or bits != 8:
            return ("error", "unsupported")
        y = arr[..., 0].astype(np.float64)
        cb = arr[..., 1].astype(np.float64) - 128.0
        cr = arr[..., 2].astype(np.float64) - 128.0
        rf = y + 1.402 * cr
        gf = y - 0.344136 * cb - 0.714136 * cr
        bf = y + 1.772 * cb
        # Round halves away from zero like Go's math.Round (numpy's rint rounds
        # to even), then clamp to 0..255.
        px = np.stack(
            [
                np.clip(go_round(rf), 0, 255),
                np.clip(go_round(gf), 0, 255),
                np.clip(go_round(bf), 0, 255),
                np.full(y.shape, 255.0),
            ],
            axis=-1,
        ).astype(np.uint8)
        return ("ok", "rgba8", px)

    return ("error", "unsupported")


def go_rgba16(kind, px):
    """Replicate Go's color.Color.RGBA() for the concrete image type kind."""
    px = px.astype(np.uint64)
    full = np.full(px.shape[:-1], 65535, dtype=np.uint64)
    if kind in ("gray8", "gray16"):
        y = px[..., 0] * (257 if kind == "gray8" else 1)
        return np.stack([y, y, y, full], axis=-1)
    if kind == "rgba8":
        return px * 257
    if kind == "rgba64":
        return px
    if kind == "nrgba8":
        r, g, b, a = px[..., 0], px[..., 1], px[..., 2], px[..., 3]
        return np.stack([(r * 257 * a) // 255, (g * 257 * a) // 255, (b * 257 * a) // 255, a * 257], axis=-1)
    if kind == "nrgba64":
        r, g, b, a = px[..., 0], px[..., 1], px[..., 2], px[..., 3]
        return np.stack([(r * a) // 65535, (g * a) // 65535, (b * a) // 65535, a], axis=-1)
    if kind == "cmyk":
        c, m, y, k = px[..., 0], px[..., 1], px[..., 2], px[..., 3]
        w = 65535 - k * 257
        return np.stack(
            [((65535 - c * 257) * w) // 65535, ((65535 - m * 257) * w) // 65535, ((65535 - y * 257) * w) // 65535, full],
            axis=-1,
        )
    raise ValueError(kind)


# ---------------------------------------------------------------------------
# page specs and emitters


def P(arr, photo, *, bits=None, fmt=None, extra=None, cmap=None, comp=NONE, pred=1, planar=1, tile=None, rps=None, fillorder=1):
    """Build a page spec from the logical sample array arr."""
    arr = np.asarray(arr)
    logical = bits_of(arr)
    if bits is None:
        if arr.dtype == np.uint64:
            raise ValueError("pass bits= explicitly for uint64 sample arrays")
        bits = 1 if arr.dtype == np.bool_ else arr.dtype.itemsize * 8
    if fmt is None:
        fmt = "float" if arr.dtype.kind == "f" else ("int" if arr.dtype.kind == "i" else "uint")
    h, w, spp = logical.shape
    if cmap is not None:
        cmap = np.asarray(cmap, dtype=np.uint16).reshape(-1)
    if extra is not None:
        extra = [int(x) for x in extra]
    tiled = tile is not None
    return {
        "src": arr,
        "arr": logical,
        "width": w,
        "height": h,
        "spp": spp,
        "bits": bits,
        "format": fmt,
        "photo": photo,
        "comp": comp,
        "pred": pred,
        "planar": planar,
        "tiled": tiled,
        "tile_w": tile[0] if tiled else 0,
        "tile_h": tile[1] if tiled else 0,
        "rps": 0 if tiled else (min(rps, h) if rps is not None else h),
        "fillorder": fillorder,
        "extra": extra,
        "cmap": cmap,
    }


META_KEYS = (
    ("width", "width"),
    ("height", "height"),
    ("spp", "spp"),
    ("bits", "bits"),
    ("format", "format"),
    ("photo", "photometric"),
    ("comp", "compression"),
    ("pred", "predictor"),
    ("planar", "planar"),
    ("tiled", "tiled"),
    ("tile_w", "tile_width"),
    ("tile_h", "tile_height"),
    ("rps", "rows_per_strip"),
    ("fillorder", "fillorder"),
    ("extra", "extra_samples"),
)


def emit_page(base, spec, outdir):
    arr, bits = spec["arr"], spec["bits"]
    (outdir / (base + ".raw")).write_bytes(pack_samples(arr, bits))
    meta = {js: spec[key] for key, js in META_KEYS}
    meta["colormap_len"] = 0 if spec["cmap"] is None else int(len(spec["cmap"]))
    meta["raw"] = base + ".raw"
    meta["rgba16"] = None
    meta["toimage_error"] = None
    res = expect_image(spec)
    if res[0] == "ok":
        _, kind, px = res
        (outdir / (base + ".rgba16")).write_bytes(go_rgba16(kind, px).astype("<u2").tobytes())
        meta["rgba16"] = base + ".rgba16"
    else:
        meta["toimage_error"] = res[1]
    return meta


def emit(name, data, pages, byteorder="II", bigtiff=False, subifds=(), outdir=HERE):
    (outdir / (name + ".tif")).write_bytes(data)
    meta = {"byteorder": byteorder, "bigtiff": bigtiff, "pages": [], "subifds": []}
    for i, spec in enumerate(pages):
        meta["pages"].append(emit_page(name if i == 0 else "%s.p%d" % (name, i), spec, outdir))
    for i, spec in enumerate(subifds):
        meta["subifds"].append(emit_page("%s.sub%d" % (name, i), spec, outdir))
    (outdir / (name + ".json")).write_text(json.dumps(meta, indent=1) + "\n")


def emit_error(name, data, sentinel, config_dims=None):
    ERR.mkdir(exist_ok=True)
    (ERR / (name + ".tif")).write_bytes(data)
    (ERR / (name + ".json")).write_text(
        json.dumps({"expected_error": sentinel, "config_dims": config_dims}, indent=1) + "\n"
    )


# ---------------------------------------------------------------------------
# tifffile-backed fixtures


def tf_order(byteorder):
    return "<" if byteorder == "II" else ">"


def tf_kwargs(spec, byteorder, bigtiff):
    kw = {
        "photometric": PHOTO_NAMES[spec["photo"]],
        "compression": spec["comp"] if spec["comp"] != NONE else None,
        "rowsperstrip": spec["rps"] if (not spec["tiled"] and spec["rps"] != spec["height"]) else None,
        "tile": (spec["tile_w"], spec["tile_h"]) if spec["tiled"] else None,
        "extrasamples": spec["extra"] if spec["extra"] is not None else False,
    }
    if spec["pred"] != 1:
        kw["predictor"] = spec["pred"]
    if spec["planar"] == 2:
        kw["planarconfig"] = "separate"
    if spec["photo"] == PALETTE:
        kw["colormap"] = spec["cmap"].reshape(3, -1)
    if spec["bits"] < 8 and spec["bits"] != 1:
        kw["bitspersample"] = spec["bits"]
    return {k: v for k, v in kw.items() if v is not None}


def tf_input(spec):
    src = spec["src"]
    if src.ndim == 2:
        src = src[..., None]
    if spec["planar"] == 2 and spec["spp"] > 1:
        src = np.moveaxis(src, -1, 0)
    return np.ascontiguousarray(src)


def tf_check_page(name, p, spec):
    """Verify the tags of a written page against its spec."""
    tags = {t.code: t.value for t in p.tags.values()}

    def tv(code, default=None):
        v = tags.get(code, default)
        if isinstance(v, (tuple, list)) and len(v) == 1:
            v = v[0]
        return v

    def fail(what, got, want):
        raise AssertionError("%s: %s is %r, want %r" % (name, what, got, want))

    if (int(tv(256)), int(tv(257))) != (spec["width"], spec["height"]):
        fail("size", (tv(256), tv(257)), (spec["width"], spec["height"]))
    if int(tv(277, 1)) != spec["spp"]:
        fail("SamplesPerPixel", tv(277, 1), spec["spp"])
    bits_v = tags.get(258, 1)
    bits_list = [int(x) for x in bits_v] if isinstance(bits_v, (tuple, list)) else [int(bits_v)]
    if len(set(bits_list)) != 1 or bits_list[0] != spec["bits"]:
        fail("BitsPerSample", bits_list, spec["bits"])
    if int(tv(262)) != spec["photo"]:
        fail("Photometric", tv(262), spec["photo"])
    if int(tv(259, 1)) != spec["comp"]:
        fail("Compression", tv(259, 1), spec["comp"])
    if int(tv(317, 1)) != spec["pred"]:
        fail("Predictor", tv(317, 1), spec["pred"])
    if int(tv(284, 1)) != spec["planar"]:
        fail("PlanarConfiguration", tv(284, 1), spec["planar"])
    if int(tv(266, 1)) != spec["fillorder"]:
        fail("FillOrder", tv(266, 1), spec["fillorder"])
    want_sf = {"uint": 1, "int": 2, "float": 3}[spec["format"]]
    sf_v = tags.get(339, 1)
    sf_list = [int(x) for x in sf_v] if isinstance(sf_v, (tuple, list)) else [int(sf_v)]
    if len(set(sf_list)) != 1 or sf_list[0] != want_sf:
        fail("SampleFormat", sf_list, want_sf)
    extra = tags.get(338)
    if extra is None:
        extra_list = None
    elif isinstance(extra, (tuple, list)):
        extra_list = [int(x) for x in extra]
    else:
        extra_list = [int(extra)]
    if extra_list != spec["extra"]:
        fail("ExtraSamples", extra_list, spec["extra"])
    tiled = (324 in tags) or (325 in tags)
    if tiled != spec["tiled"]:
        fail("tiled", tiled, spec["tiled"])
    if tiled:
        if (int(tv(322)), int(tv(323))) != (spec["tile_w"], spec["tile_h"]):
            fail("tile size", (tv(322), tv(323)), (spec["tile_w"], spec["tile_h"]))
    elif min(int(tv(278, spec["height"])), spec["height"]) != spec["rps"]:
        fail("RowsPerStrip", tv(278, spec["height"]), spec["rps"])
    cmlen = int(np.asarray(tags[320]).size) if (spec["photo"] == PALETTE and 320 in tags) else 0
    want_cm = 0 if spec["cmap"] is None else int(len(spec["cmap"]))
    if cmlen != want_cm:
        fail("ColorMap length", cmlen, want_cm)


def tf_fixture(name, pages, byteorder="II", bigtiff=False):
    buf = io.BytesIO()
    with tifffile.TiffWriter(buf, byteorder=tf_order(byteorder), bigtiff=bigtiff) as tw:
        for spec in pages:
            tw.write(tf_input(spec), **tf_kwargs(spec, byteorder, bigtiff))
    data = buf.getvalue()
    with tifffile.TiffFile(io.BytesIO(data)) as tf:
        top = list(tf.pages)
        assert len(top) == len(pages), "%s: %d pages, want %d" % (name, len(top), len(pages))
        for p, spec in zip(top, pages):
            tf_check_page(name, p, spec)
    emit(name, data, pages, byteorder, bigtiff)


def tf_multi(name, items, subifds=(), byteorder="II", bigtiff=False):
    """Multi-page and/or SubIFD fixture. items/subifds: list of (spec, kwargs)
    pairs; extra kwargs are passed to TiffWriter.write (e.g. subfiletype)."""
    subifds = list(subifds)
    buf = io.BytesIO()
    with tifffile.TiffWriter(buf, byteorder=tf_order(byteorder), bigtiff=bigtiff) as tw:
        for spec, kw in list(items) + subifds:
            args = tf_kwargs(spec, byteorder, bigtiff)
            args.update(kw)
            tw.write(tf_input(spec), **args)
    data = buf.getvalue()
    with tifffile.TiffFile(io.BytesIO(data)) as tf:
        top = list(tf.pages)
        subs = list(getattr(top[0], "pages", None) or [])
        assert len(top) == len(items), "%s: %d top pages, want %d" % (name, len(top), len(items))
        assert len(subs) == len(subifds), "%s: %d SubIFDs, want %d" % (name, len(subs), len(subifds))
        for p, (spec, _) in zip(top, items):
            tf_check_page(name, p, spec)
        for p, (spec, _) in zip(subs, subifds):
            tf_check_page(name, p, spec)
    emit(name, data, [s for s, _ in items], byteorder, bigtiff, [s for s, _ in subifds])


# ---------------------------------------------------------------------------
# handcrafted TIFF writer (little-endian canonical payloads, swapped on output)

TYPE_SIZE = {1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8, 13: 4, 16: 8, 17: 8, 18: 8}


def t_byte(tag, *vals):
    return (tag, 1, bytes(vals))


def t_ascii(tag, s):
    return (tag, 2, s.encode() + b"\x00")


def t_short(tag, *vals):
    return (tag, 3, struct.pack("<%dH" % len(vals), *vals))


def t_long(tag, *vals):
    return (tag, 4, struct.pack("<%dI" % len(vals), *vals))


def t_rational(tag, *pairs):
    return (tag, 5, b"".join(struct.pack("<II", n, d) for n, d in pairs))


def swap_payload(typ, payload):
    if typ in (3, 8):
        sz = 2
    elif typ in (4, 9, 11, 13):
        sz = 4
    elif typ in (5, 10, 12, 16, 17, 18):
        sz = 8
    else:
        return payload
    out = bytearray(len(payload))
    for i in range(0, len(payload), sz):
        out[i:i + sz] = payload[i:i + sz][::-1]
    return bytes(out)


def make_tiff(tags, blocks=(), data_tags="strips", byteorder="<", bigtiff=False, offsets=None, counts=None):
    """Assemble a one-IFD TIFF. tags: [(tag, type, little_endian_payload)].
    blocks: strip or tile payloads. Unless data_tags is None, the matching
    offset and byte-count tags are generated as LONG (classic) or LONG8
    (BigTIFF); offsets/counts override the generated value lists."""
    if byteorder == ">":
        tags = [(tag, typ, swap_payload(typ, payload)) for tag, typ, payload in tags]
    header = 16 if bigtiff else 8
    cnt_size, entry_size, next_size, inline = (8, 20, 8, 8) if bigtiff else (2, 12, 4, 4)
    entries = list(tags)
    if data_tags is not None:
        off_tag, cnt_tag = (324, 325) if data_tags == "tiles" else (273, 279)
        typ = 16 if bigtiff else 4
        entries.append((off_tag, typ, None))
        entries.append((cnt_tag, typ, None))
    entries.sort(key=lambda e: e[0])
    n = len(entries)

    def payload_len(tag, typ, payload):
        if payload is not None:
            return len(payload)
        if tag in (273, 324) and offsets is not None:
            return len(offsets) * TYPE_SIZE[typ]
        if tag in (279, 325) and counts is not None:
            return len(counts) * TYPE_SIZE[typ]
        return len(blocks) * TYPE_SIZE[typ]

    cur = header + cnt_size + n * entry_size + next_size
    if cur % 2:
        cur += 1
    ext = {}
    for tag, typ, payload in entries:
        size = payload_len(tag, typ, payload)
        if size <= inline:
            continue
        ext[tag] = cur
        cur += size
        if cur % 2:
            cur += 1
    block_offsets = []
    for b in blocks:
        if cur % 2:
            cur += 1
        block_offsets.append(cur)
        cur += len(b)
    buf = bytearray(cur)
    size_fmt = "Q" if bigtiff else "I"
    marker = b"II" if byteorder == "<" else b"MM"
    if bigtiff:
        struct.pack_into(byteorder + "2sHHHQ", buf, 0, marker, 43, 8, 0, header)
    else:
        struct.pack_into(byteorder + "2sHI", buf, 0, marker, 42, header)
    p = header
    struct.pack_into(byteorder + ("Q" if bigtiff else "H"), buf, p, n)
    p += 8 if bigtiff else 2
    for tag, typ, payload in entries:
        if payload is None:
            if tag in (273, 324):
                vals = offsets if offsets is not None else block_offsets
            else:
                vals = counts if counts is not None else [len(b) for b in blocks]
            payload = b"".join(struct.pack(byteorder + size_fmt, v) for v in vals)
        cnt = len(payload) // TYPE_SIZE[typ]
        struct.pack_into(byteorder + ("HHQ" if bigtiff else "HHI"), buf, p, tag, typ, cnt)
        p += 12 if bigtiff else 8
        if len(payload) <= inline:
            buf[p:p + len(payload)] = payload
        else:
            struct.pack_into(byteorder + size_fmt, buf, p, ext[tag])
        p += inline
        if len(payload) > inline:
            buf[ext[tag]:ext[tag] + len(payload)] = payload
    for b, o in zip(blocks, block_offsets):
        buf[o:o + len(b)] = b
    return bytes(buf)


def std_tags(spec, omit=(), add=()):
    """Standard tag list for a handcrafted page; `add` entries replace any
    auto-generated tag with the same number."""
    w, h, spp, bits = spec["width"], spec["height"], spec["spp"], spec["bits"]
    tags = []

    def put(t):
        if t[0] in omit:
            return
        tags[:] = [x for x in tags if x[0] != t[0]]
        tags.append(t)

    put(t_short(256, w) if w <= 65535 else t_long(256, w))
    put(t_short(257, h) if h <= 65535 else t_long(257, h))
    put(t_short(277, spp))
    put(t_short(258, *([bits] if spp == 1 else [bits] * spp)))
    put(t_short(259, spec["comp"]))
    put(t_short(262, spec["photo"]))
    put(t_short(266, spec["fillorder"]))
    put(t_short(284, spec["planar"]))
    put(t_short(317, spec["pred"]))
    if spec["extra"] is not None:
        put(t_short(338, *spec["extra"]))
    if spec["format"] != "uint":
        put(t_short(339, {"uint": 1, "int": 2, "float": 3}[spec["format"]]))
    if spec["photo"] == PALETTE and spec["cmap"] is not None:
        put(t_short(320, *[int(x) for x in spec["cmap"]]))
    if spec["tiled"]:
        put(t_long(322, spec["tile_w"]))
        put(t_long(323, spec["tile_h"]))
    else:
        put(t_long(278, spec["rps"]))
    for t in add:
        put(t)
    return tags


def hand_blocks(spec, bo="<"):
    arr = spec["arr"]
    if spec["tiled"]:
        return tile_blocks(arr, spec["bits"], spec["tile_w"], spec["tile_h"], bo)
    return strip_blocks(arr, spec["bits"], spec["rps"], bo)


def hand_fixture(name, spec, byteorder="<", mutate=None):
    """One-IFD handcrafted fixture; mutate(tags, blocks) may rewrite both."""
    tags, blocks = std_tags(spec), hand_blocks(spec, byteorder)
    if mutate is not None:
        tags, blocks = mutate(tags, blocks)
    data = make_tiff(tags, blocks, "tiles" if spec["tiled"] else "strips", byteorder)
    emit(name, data, [spec], "II" if byteorder == "<" else "MM")


def hand_error(name, tags, blocks, sentinel, config_dims=None, data_tags="strips", offsets=None, counts=None):
    data = make_tiff(tags, blocks, data_tags, "<", False, offsets, counts)
    emit_error(name, data, sentinel, config_dims)


# ---------------------------------------------------------------------------
# fixtures


def fixtures_tf():
    # Two work sizes: 35x23 and 23x35 (width x height).
    W1, H1, W2, H2 = 35, 23, 23, 35

    # ---- gray, whole-byte depths, strips, both byte orders ---------------
    g8 = with_edges(rint((H1, W1), np.uint8))
    tf_fixture("gray8_le_strips", [P(g8, BLACK, rps=7)])
    tf_fixture("gray8_be_single", [P(with_edges(rint((9, 17), np.uint8)), BLACK)], byteorder="MM")
    g16 = with_edges(rint((H2, 13), np.uint16))
    tf_fixture("gray16_le_strips", [P(g16, BLACK, rps=5)])
    g16b = with_edges(rint((H1, 19), np.uint16))
    tf_fixture("gray16_be_deflate_pred2", [P(g16b, BLACK, comp=OLDDEFLATE, pred=2, rps=5)], byteorder="MM")
    tf_fixture("gray16_be_deflate8_pred2_tiled", [P(g16b, BLACK, comp=DEFLATE, pred=2, tile=(16, 16))], byteorder="MM")
    tf_fixture("gray8_le_lzw_pred2", [P(g8, BLACK, comp=LZW, pred=2, rps=7)])
    tf_fixture("gray8_le_packbits", [P(g8, BLACK, comp=PACKBITS, rps=6)])

    # ---- BigTIFF ---------------------------------------------------------
    tf_fixture("bigtiff_be_gray16_lzw_pred2", [P(g16b, BLACK, comp=LZW, pred=2, rps=5)], byteorder="MM", bigtiff=True)
    rgb8 = rint((H1, W1, 3), np.uint8)
    rgb8.reshape(-1, 3)[0] = [0, 0, 0]
    rgb8.reshape(-1, 3)[1] = [255, 255, 255]
    tf_fixture("bigtiff_le_rgb8_deflate8", [P(rgb8, RGB_P, comp=DEFLATE, rps=4)], bigtiff=True)

    # ---- sub-byte gray ---------------------------------------------------
    g2 = rint((H2, W1), np.uint8) % 4
    g2[0, :4] = [0, 1, 2, 3]
    tf_fixture("gray2_le_strips", [P(g2, BLACK, bits=2, rps=8)])
    g4 = rint((H2, W1), np.uint8) % 16
    g4[0, :4] = [0, 1, 14, 15]
    tf_fixture("gray4_le_strips", [P(g4, BLACK, bits=4, rps=9)])
    g4t = rint((H1, W2), np.uint8) % 16
    g4t[0, :4] = [0, 1, 14, 15]
    tf_fixture("gray4_le_tiled", [P(g4t, BLACK, bits=4, tile=(16, 16))])

    # ---- bilevel ---------------------------------------------------------
    g1 = rng.integers(0, 2, (H2, W1)).astype(bool)
    g1[0, :8] = [True, False, True, True, False, False, True, False]
    tf_fixture("gray1_le_strips", [P(g1, BLACK, rps=6)])
    g1t = rng.integers(0, 2, (H1, W2)).astype(bool)
    tf_fixture("gray1_be_tiled_packbits", [P(g1t, BLACK, comp=PACKBITS, tile=(16, 16))], byteorder="MM")

    # ---- palette ---------------------------------------------------------
    idx8 = rint((H2, W1), np.uint8)
    cm256 = rng.integers(0, 65536, 3 * 256, dtype=np.uint16)
    cm256[[255, 511, 512, 767]] = [0, 65535, 1, 0xFFFE]
    cm256[0] = 0
    cm256[256] = 0xFFFF
    cm256[1] = 257
    tf_fixture("palette8_le_rps7", [P(idx8, PALETTE, cmap=cm256, rps=7)])
    idx8t = rint((H1, W2), np.uint8) % 200
    idx8t[0, 0] = 199
    tf_fixture("palette8_be_tiled_deflate8", [P(idx8t, PALETTE, cmap=cm256, tile=(16, 16), comp=DEFLATE)], byteorder="MM")

    # ---- RGB -------------------------------------------------------------
    tf_fixture("rgb8_le_strips", [P(rgb8, RGB_P, rps=6)])
    rgb8b = rint((H1, W2, 3), np.uint8)
    rgb8b[0, 0] = [255, 0, 255]
    tf_fixture("rgb8_be_tiled_deflate8", [P(rgb8b, RGB_P, tile=(16, 16), comp=DEFLATE)], byteorder="MM")
    rgb8p = rint((H2, W1, 3), np.uint8)
    rgb8p[0, 0] = [1, 2, 3]
    tf_fixture("rgb8_planar_le_none", [P(rgb8p, RGB_P, planar=2, rps=8)])
    tf_fixture("rgb8_planar_be_deflate_pred2", [P(rgb8p, RGB_P, planar=2, comp=OLDDEFLATE, pred=2, rps=6)], byteorder="MM")
    tf_fixture("rgb8_planar_le_tiled_deflate8", [P(rint((H1, W2, 3), np.uint8), RGB_P, planar=2, tile=(16, 16), comp=DEFLATE)])

    rgb16 = rint((H2, W1, 3), np.uint16)
    rgb16[0, 0] = [0, 65535, 12345]
    tf_fixture("rgb16_le_strips", [P(rgb16, RGB_P, rps=5)])
    tf_fixture("rgb16_be_lzw_pred2", [P(rgb16, RGB_P, comp=LZW, pred=2, rps=4)], byteorder="MM")
    rgb16p = rint((H2, W1, 3), np.uint16)
    rgb16p[0, 0] = [65535, 0, 1]
    tf_fixture("rgb16_planar_le_none", [P(rgb16p, RGB_P, planar=2, rps=5)])
    tf_fixture("rgb16_planar_be_lzw_pred2", [P(rgb16p, RGB_P, planar=2, comp=LZW, pred=2, rps=4)], byteorder="MM")

    rgb4 = rint((H2, W1, 3), np.uint8) % 16
    rgb4[0, 0] = [0, 1, 15]
    tf_fixture("rgb4_le_strips", [P(rgb4, RGB_P, bits=4, rps=10)])

    # ---- RGBA / extrasamples --------------------------------------------
    rgba8 = rint((H2, W1, 4), np.uint8)
    rgba8[..., 3] = rng.choice(np.array([0, 1, 127, 128, 254, 255], dtype=np.uint8), size=(H2, W1))
    rgba8[0, 0] = [200, 100, 50, 0]
    rgba8[0, 1] = [255, 255, 255, 255]
    tf_fixture("rgba8_le_unassoc", [P(rgba8, RGB_P, extra=[2], rps=7)])
    rgba8t = rint((H1, W2, 4), np.uint8)
    rgba8t[..., 3] = rng.choice(np.array([0, 3, 128, 255], dtype=np.uint8), size=(H1, W2))
    tf_fixture("rgba8_be_tiled_unassoc_deflate8", [P(rgba8t, RGB_P, extra=[2], tile=(16, 16), comp=DEFLATE)], byteorder="MM")
    tf_fixture("rgba8_le_assoc", [P(premultiplied((H2, W1, 4), np.uint8), RGB_P, extra=[1], rps=6)])
    tf_fixture("rgba8_le_noextras", [P(rgba8, RGB_P, rps=7)])
    tf_fixture("rgba8_planar_le_deflate8_pred2", [P(rgba8, RGB_P, extra=[2], planar=2, comp=DEFLATE, pred=2, rps=8)])
    rgba5 = rint((H2, W1, 5), np.uint8)
    rgba5[..., 3] = rng.choice(np.array([0, 77, 255], dtype=np.uint8), size=(H2, W1))
    tf_fixture("rgba8_le_5ch_unassoc", [P(rgba5, RGB_P, extra=[2, 0], rps=7)])

    rgba16 = rint((H2, W1, 4), np.uint16)
    rgba16[..., 3] = rng.choice(np.array([0, 1, 32767, 32768, 65534, 65535], dtype=np.uint16), size=(H2, W1))
    tf_fixture("rgba16_le_unassoc", [P(rgba16, RGB_P, extra=[2], rps=6)])
    tf_fixture(
        "rgba16_be_tiled_assoc_lzw_pred2",
        [P(premultiplied((H1, W2, 4), np.uint16), RGB_P, extra=[1], tile=(16, 16), comp=LZW, pred=2)],
        byteorder="MM",
    )

    # ---- gray + alpha ----------------------------------------------------
    ga8 = rint((H2, W1, 2), np.uint8)
    ga8[..., 1] = rng.choice(np.array([0, 1, 64, 192, 254, 255], dtype=np.uint8), size=(H2, W1))
    ga8[0, 0] = [123, 0]
    tf_fixture("grayalpha8_le_unassoc", [P(ga8, BLACK, extra=[2], rps=7)])
    ga8w = rint((9, 17, 2), np.uint8)
    ga8w[..., 1] = rng.choice(np.array([0, 255], dtype=np.uint8), size=(9, 17))
    tf_fixture("grayalpha8_be_miniswhite_unassoc", [P(ga8w, WHITE, extra=[2])], byteorder="MM")
    tf_fixture("grayalpha8_miniswhite_assoc", [P(premultiplied((H2, W1, 2), np.uint8), WHITE, extra=[1], rps=8)])
    ga16 = rint((H1, W2, 2), np.uint16)
    ga16[..., 1] = rng.choice(np.array([0, 1, 12345, 54321, 65534, 65535], dtype=np.uint16), size=(H1, W2))
    tf_fixture("grayalpha16_be_tiled_deflate8_unassoc", [P(ga16, BLACK, extra=[2], tile=(16, 16), comp=DEFLATE)], byteorder="MM")
    ga16a = rint((H2, 13, 2), np.uint16)
    ga16a[..., 1] = rng.choice(np.array([0, 1, 2, 1000, 40000, 65535], dtype=np.uint16), size=(H2, 13))
    ga16a[0, 0] = [65535, 0]
    ga16a[0, 1] = [50000, 1000]
    tf_fixture("grayalpha16_le_assoc", [P(ga16a, BLACK, extra=[1], rps=5)])


def fixtures_tf2():
    W1, H1, W2, H2 = 35, 23, 23, 35

    # ---- CMYK ------------------------------------------------------------
    cmyk8 = rint((H2, W1, 4), np.uint8)
    cmyk8[0, 0] = [0, 0, 0, 0]
    cmyk8[0, 1] = [255, 255, 255, 255]
    tf_fixture("cmyk8_le_strips", [P(cmyk8, CMYK, rps=6)])
    tf_fixture("cmyk8_be_tiled_deflate8", [P(rint((H1, W2, 4), np.uint8), CMYK, tile=(16, 16), comp=DEFLATE)], byteorder="MM")
    cmyk16 = rint((H2, 13, 4), np.uint16)
    cmyk16[0, 0] = [0, 32768, 65535, 32767]
    cmyk16[0, 1] = [127, 128, 3855, 4080]
    tf_fixture("cmyk16_le_strips", [P(cmyk16, CMYK, rps=5)])
    tf_fixture("cmyk16_le_tiled_lzw", [P(rint((H1, W2, 4), np.uint16), CMYK, tile=(16, 16), comp=LZW)])

    # ---- YCbCr (tifffile writes YCbCrSubSampling 1x1) --------------------
    ycc = rng.integers(0, 256, (H2, W1, 3), dtype=np.uint8)
    ycc[0, 0] = [0, 0, 0]
    ycc[0, 1] = [255, 255, 255]
    ycc[0, 2] = [128, 128, 128]
    ycc[0, 3] = [16, 240, 240]
    ycc[0, 4] = [235, 16, 16]
    ycc[0, 5] = [0, 128, 128]
    tf_fixture("ycbcr8_le_strips", [P(ycc, YCBCR, rps=7)])
    tf_fixture("ycbcr8_be_lzw", [P(rng.integers(0, 256, (H2, W1, 3), dtype=np.uint8), YCBCR, comp=LZW, rps=6)], byteorder="MM")
    tf_fixture("ycbcr8_le_tiled_deflate8", [P(rng.integers(0, 256, (H1, W2, 3), dtype=np.uint8), YCBCR, tile=(16, 16), comp=DEFLATE)])
    tf_fixture("ycbcr8_le_planar_packbits", [P(rng.integers(0, 256, (H2, W1, 3), dtype=np.uint8), YCBCR, planar=2, comp=PACKBITS, rps=8)])

    # ---- signed / 32-bit / 64-bit / float --------------------------------
    tf_fixture("int16_le_lzw", [P(with_edges(rint((H2, 13), np.int16)), BLACK, comp=LZW, rps=5)])
    tf_fixture("int16_be_deflate_pred2", [P(with_edges(rint((13, H2), np.int16)), BLACK, comp=OLDDEFLATE, pred=2, rps=5)], byteorder="MM")
    tf_fixture("int8_le_packbits", [P(with_edges(rint((11, 17), np.int8)), BLACK, comp=PACKBITS, rps=4)])
    tf_fixture("int32_le_none", [P(with_edges(rint((9, 11), np.int32)), BLACK)])
    tf_fixture("int32_be_deflate8_pred2", [P(with_edges(rint((11, 9), np.int32)), BLACK, comp=DEFLATE, pred=2, rps=4)], byteorder="MM")
    tf_fixture("uint32_le_lzw_pred2", [P(with_edges(rint((H2, 13), np.uint32)), BLACK, comp=LZW, pred=2, rps=6)])
    tf_fixture("uint32_be_tiled_none", [P(with_edges(rint((H1, W2), np.uint32)), BLACK, tile=(16, 16))], byteorder="MM")
    tf_fixture("int64_be_none", [P(with_edges(rint((9, 11), np.int64)), BLACK, rps=4)], byteorder="MM")
    tf_fixture("float32_le_none", [P(rint((H2, 13), np.float32), BLACK, rps=5)])
    tf_fixture("float32_le_deflate8_pred3", [P(rint((H2, 13), np.float32), BLACK, comp=DEFLATE, pred=3, rps=6)])
    tf_fixture("float32_be_deflate_pred3", [P(rint((13, H2), np.float32), BLACK, comp=OLDDEFLATE, pred=3, rps=5)], byteorder="MM")
    tf_fixture("float32_be_planar_pred3", [P(rint((H2, 13, 3), np.float32), RGB_P, planar=2, comp=DEFLATE, pred=3, rps=6)], byteorder="MM")
    tf_fixture("float64_le_none", [P(rint((11, 17), np.float64), BLACK, rps=6)])
    tf_fixture("float64_be_lzw_pred3", [P(rint((H2, 13), np.float64), BLACK, comp=LZW, pred=3, rps=5)], byteorder="MM")
    tf_fixture("float64_be_tiled_deflate8_pred3", [P(rint((H1, W2), np.float64), BLACK, tile=(16, 16), comp=DEFLATE, pred=3)], byteorder="MM")
    tf_fixture("float64_le_planar_pred3", [P(rint((H2, 13, 3), np.float64), RGB_P, planar=2, comp=LZW, pred=3, rps=6)])

    # ---- multi-page and SubIFD pyramid -----------------------------------
    mp0 = P(with_edges(rint((11, 13), np.uint8)), BLACK, rps=4)
    mp1 = P(rint((7, 9, 3), np.uint16), RGB_P, comp=LZW, pred=2, rps=4)
    mp2 = P(rint((5, 6), np.float32), BLACK)
    tf_multi("multipage", [(mp0, {}), (mp1, {}), (mp2, {})])

    base = P(rint((64, 64), np.uint8), BLACK, tile=(32, 32), comp=DEFLATE)
    sub0 = P(rint((32, 32), np.uint8), BLACK, tile=(32, 32))
    sub1 = P(rint((16, 16), np.uint8), BLACK, tile=(16, 16), comp=LZW)
    tf_multi("subifd_pyramid", [(base, {"subifds": 2})], subifds=[(sub0, {"subfiletype": 1}), (sub1, {"subfiletype": 1})])


def fixtures_hand():
    W1, H1, W2, H2 = 35, 23, 23, 35

    # ---- bilevel MinIsWhite, FillOrder 2 ---------------------------------
    bw = rng.integers(0, 2, (H2, W1), dtype=np.uint64)
    bw[0, :8] = [0, 1, 0, 0, 1, 1, 1, 0]
    hand_fixture("bilevel_miniswhite_le_strips", P(bw, WHITE, bits=1, rps=5))

    h2 = rng.integers(0, 2, (H1, W2), dtype=np.uint64)
    hand_fixture(
        "bilevel_fillorder2_le_tiled",
        P(h2, BLACK, bits=1, tile=(16, 16), fillorder=2),
        mutate=lambda tags, blocks: (tags, [reverse_bits(b) for b in blocks]),
    )
    hand_fixture(
        "gray8_fillorder2_be_tiled",
        P(rint((H1, W2), np.uint8), BLACK, tile=(16, 16), fillorder=2),
        byteorder=">",
        mutate=lambda tags, blocks: (tags, [reverse_bits(b) for b in blocks]),
    )
    h4 = rng.integers(0, 2, (H2, W1), dtype=np.uint64)
    h4[0, :8] = [1, 0, 1, 1, 0, 0, 1, 1]
    # FillOrder 2: libtiff reverses the bits of the stored (compressed) bytes,
    # so the encoder compresses the logical data first and reverses afterwards.
    hand_fixture(
        "bilevel_fillorder2_deflate8",
        P(h4, BLACK, bits=1, comp=DEFLATE, rps=8, fillorder=2),
        mutate=lambda tags, blocks: (tags, [reverse_bits(zlib.compress(b)) for b in blocks]),
    )
    hand_fixture(
        "gray8_fillorder2_packbits",
        P(rint((H2, 13), np.uint8), BLACK, comp=PACKBITS, rps=6, fillorder=2),
        mutate=lambda tags, blocks: (tags, [reverse_bits(packbits_encode(b)) for b in blocks]),
    )

    # ---- sub-byte palettes -----------------------------------------------
    idx4 = rint((H2, W1), np.uint64) % 16
    cm16 = np.array([rng.integers(0, 65536) for _ in range(48)], dtype=np.uint16)
    cm16[[0, 16, 32]] = [0, 65535, 1]
    hand_fixture("palette4_le_strips", P(idx4, PALETTE, bits=4, cmap=cm16, rps=8))

    idx2 = rng.integers(0, 4, (H1, W2), dtype=np.uint64)
    cm4 = np.array([0, 43690, 8738, 65535, 65535, 0, 21845, 43690, 1234, 5678, 9012, 34567], dtype=np.uint16)
    hand_fixture(
        "palette2_be_tiled_deflate8",
        P(idx2, PALETTE, bits=2, cmap=cm4, tile=(16, 16), comp=DEFLATE),
        byteorder=">",
        mutate=lambda tags, blocks: (tags, [zlib.compress(b) for b in blocks]),
    )

    idx1 = rng.integers(0, 2, (H2, W1), dtype=np.uint64)
    cm2 = np.array([0x0010, 0xFFF0, 0xF000, 0x0FFF, 0x00FF, 0xAAAA], dtype=np.uint16)
    hand_fixture("palette1_le_strips", P(idx1, PALETTE, bits=1, cmap=cm2, rps=6))

    # ColorMap too short for 8-bit indices: Raster decodes, ToImage must fail.
    hand_fixture("palette8_short_colormap", P(rint((7, 9), np.uint64), PALETTE, bits=8, cmap=rng.integers(0, 65536, 12, dtype=np.uint16), rps=5))

    # ---- metadata defaults and quirks ------------------------------------
    hand_fixture("gray16_be_planar1_none", P(with_edges(rint((13, 19), np.uint16)), BLACK, planar=2, rps=5), byteorder=">")
    hand_fixture(
        "gray8_no_photometric",
        P(with_edges(rint((H2, 11), np.uint8)), BLACK, rps=6),
        mutate=lambda tags, blocks: ([t for t in tags if t[0] != 262], blocks),
    )
    hand_fixture(
        "rgb8_no_photometric",
        P(rint((H2, 11, 3), np.uint8), RGB_P, rps=6),
        mutate=lambda tags, blocks: ([t for t in tags if t[0] not in (262, 284)], blocks),
    )
    hand_fixture(
        "rgba8_no_photometric_no_extras",
        P(rint((H2, 11, 4), np.uint8), RGB_P, rps=6),
        mutate=lambda tags, blocks: ([t for t in tags if t[0] not in (262, 284, 338)], blocks),
    )
    hand_fixture(
        "gray8_no_rowsperstrip",
        P(with_edges(rint((H2, 11), np.uint8)), BLACK, rps=H2),
        mutate=lambda tags, blocks: ([t for t in tags if t[0] != 278], blocks),
    )
    hand_fixture(
        "gray8_rowsperstrip_gt_height",
        P(with_edges(rint((H2, 11), np.uint8)), BLACK, rps=H2),
        mutate=lambda tags, blocks: ([t for t in tags if t[0] != 278] + [t_long(278, 1000)], blocks),
    )
    hand_fixture(
        "gray8_extra_strips_ignored",
        P(with_edges(rint((H2, 11), np.uint8)), BLACK, rps=8),
        mutate=lambda tags, blocks: (tags, blocks + [b"garbage trailing strip"]),
    )
    hand_fixture(
        "rgb8_bitspersample_count1",
        P(rint((H2, 13, 3), np.uint8), RGB_P, rps=7),
        mutate=lambda tags, blocks: ([t for t in tags if t[0] != 258] + [t_short(258, 8)], blocks),
    )
    hand_fixture(
        "gray16_sampleformat_undefined",
        P(with_edges(rint((H2, 13), np.uint16)), BLACK, rps=5),
        mutate=lambda tags, blocks: (tags + [t_short(339, 4)], blocks),
    )
    hand_fixture(
        "gray8_compression_omitted",
        P(with_edges(rint((7, 9), np.uint8)), BLACK, rps=4),
        mutate=lambda tags, blocks: ([t for t in tags if t[0] not in (259, 266, 284, 317)], blocks),
    )
    ycc_h = rng.integers(0, 256, (H2, 11, 3), dtype=np.uint64)
    ycc_h[0, 0] = [10, 240, 240]
    ycc_h[0, 1] = [250, 16, 16]
    hand_fixture("ycbcr8_no_subsampling_tag", P(ycc_h, YCBCR, bits=8, rps=6))
    hand_fixture(
        "ycbcr8_default_coefficients",
        P(ycc_h, YCBCR, bits=8, rps=6),
        mutate=lambda tags, blocks: (tags + [t_short(530, 1, 1), t_rational(529, (299, 1000), (587, 1000), (114, 1000))], blocks),
    )
    hand_fixture("mask8_le_strips", P(with_edges(rint((H2, 13), np.uint8)), MASK, rps=5))
    hand_fixture("cielab8_le_strips", P(rint((H2, 13, 3), np.uint8), 8, rps=5))
    hand_fixture(
        "rgb16_be_pad_strip",
        P(rint((7, 9, 3), np.uint16), RGB_P, rps=4),
        byteorder=">",
        mutate=lambda tags, blocks: (tags, [b + b"\xaa\xbb\xcc\xdd\xee" for b in blocks]),
    )


def fixtures_errors():
    base8 = P(np.zeros((8, 8), np.uint64), BLACK, bits=8)
    raw64 = bytes(range(64))
    s3 = P(np.zeros((8, 8, 3), np.uint64), RGB_P, bits=8)
    sy = P(np.zeros((8, 8, 3), np.uint64), YCBCR, bits=8)
    s23 = P(np.zeros((23, 16), np.uint64), BLACK, bits=8, rps=8)
    st = P(np.zeros((23, 35), np.uint64), BLACK, bits=8, tile=(16, 16))
    sp5 = P(np.zeros((8, 8), np.uint64), BLACK, bits=8, comp=DEFLATE, pred=5)
    sp32 = P(np.zeros((8, 8), np.uint64), BLACK, bits=32, comp=DEFLATE, pred=3)
    s2 = P(np.zeros((8, 8, 2), np.uint64), BLACK, bits=8)

    def rep(tag, new):
        def f(tags):
            out = [t for t in tags if t[0] != tag]
            if new is not None:
                out.append(new)
            return out
        return f

    def both(*fs):
        def f(tags):
            for g in fs:
                tags = g(tags)
            return tags
        return f

    def err(name, mutate=None, blocks=None, sentinel="corrupt", dims=(8, 8), raw_tags=None, offsets=None, counts=None, data_tags="strips"):
        tags = list(raw_tags) if raw_tags is not None else std_tags(base8)
        if mutate is not None:
            tags = mutate(tags)
        hand_error(name, tags, [raw64] if blocks is None else blocks, sentinel, list(dims) if dims else None, data_tags, offsets, counts)

    # unsupported features
    err("err_compression_jpeg", rep(259, t_short(259, 7)), sentinel="unsupported")
    err("err_compression_unknown", rep(259, t_short(259, 99)), sentinel="unsupported")
    err("err_bits24", rep(258, t_short(258, 24)), blocks=[bytes(8 * 8 * 3)], sentinel="unsupported")
    err("err_float8", rep(339, t_short(339, 3)), sentinel="unsupported")
    err("err_float16", both(rep(258, t_short(258, 16)), rep(339, t_short(339, 3))), blocks=[bytes(8 * 8 * 2)], sentinel="unsupported")
    err("err_int4", both(rep(258, t_short(258, 4)), rep(339, t_short(339, 2))), sentinel="unsupported")
    err("err_sampleformat6", rep(339, t_short(339, 6)), sentinel="unsupported")
    err("err_mixed_bits", raw_tags=[t for t in std_tags(s3) if t[0] != 258] + [t_short(258, 8, 8, 16)], blocks=[bytes(8 * 8 * 3 * 2)], sentinel="unsupported", dims=(8, 8))
    err("err_bits_count2", raw_tags=[t for t in std_tags(s3) if t[0] != 258] + [t_short(258, 8, 8)], blocks=[bytes(8 * 8 * 3)], dims=(8, 8))
    err("err_mixed_sampleformat", raw_tags=std_tags(s3) + [t_short(339, 1, 1, 2)], blocks=[bytes(8 * 8 * 3)], sentinel="unsupported", dims=(8, 8))
    err("err_planar3", rep(284, t_short(284, 3)), sentinel="unsupported")
    err("err_fillorder3", rep(266, t_short(266, 3)), sentinel="unsupported")
    err("err_predictor5", raw_tags=std_tags(sp5), blocks=[zlib.compress(bytes(64))], sentinel="unsupported")
    err("err_predictor_high", raw_tags=[t for t in std_tags(sp5) if t[0] != 317] + [t_long(317, 0x10005)], blocks=[zlib.compress(bytes(64))], sentinel="unsupported")
    err("err_predictor_float_uint32", raw_tags=std_tags(sp32), blocks=[zlib.compress(bytes(8 * 8 * 4))], sentinel="unsupported")
    err("err_ycbcr_subsampled", raw_tags=std_tags(sy) + [t_short(530, 2, 2)], blocks=[bytes(8 * 8 * 3)], sentinel="unsupported", dims=(8, 8))
    err("err_ycbcr_subsampled_odd", raw_tags=std_tags(sy) + [t_short(530, 2, 1)], blocks=[bytes(8 * 8 * 3)], sentinel="unsupported", dims=(8, 8))
    err(
        "err_ycbcr_coefficients",
        raw_tags=std_tags(sy) + [t_short(530, 1, 1), t_rational(529, (2126, 10000), (7152, 10000), (722, 10000))],
        blocks=[bytes(8 * 8 * 3)],
        sentinel="unsupported",
        dims=(8, 8),
    )
    err("err_ycbcr_coeffs_short", raw_tags=std_tags(sy) + [t_rational(529, (299, 1000), (587, 1000))], blocks=[bytes(8 * 8 * 3)], dims=(8, 8))

    # corrupt geometry and metadata
    err("err_missing_width", rep(256, None), dims=None)
    err("err_width_zero", rep(256, t_short(256, 0)), dims=None)
    err("err_missing_height", rep(257, None), dims=None)
    err("err_height_zero", rep(257, t_long(257, 0)), dims=None)
    err("err_rowsperstrip_zero", rep(278, t_long(278, 0)))
    err("err_spp_zero", rep(277, t_short(277, 0)))
    err("err_no_photometric_spp2", raw_tags=[t for t in std_tags(s2) if t[0] != 262], blocks=[bytes(8 * 8 * 2)], dims=(8, 8))

    # corrupt strip / tile payloads
    err("err_short_strip", blocks=[bytes(32)])
    err("err_too_few_strips", raw_tags=std_tags(s23), blocks=[bytes(16 * 8), bytes(16 * 8)], dims=(16, 23))
    err("err_strip_oob", raw_tags=std_tags(s23), blocks=[], offsets=[10, 10, 0x7FFFFFF0], counts=[128, 128, 128], dims=(16, 23))
    err("err_bytecount_past_eof", counts=[100000])
    err("err_missing_strip_offsets", data_tags=None)
    err("err_tile_too_few", raw_tags=std_tags(st), blocks=[bytes(256)] * 5, dims=(35, 23), data_tags="tiles")
    err("err_tile_missing_length", raw_tags=[t for t in std_tags(st) if t[0] != 323], blocks=[bytes(256)] * 6, dims=(35, 23), data_tags="tiles")
    err("err_tile_width_zero", raw_tags=[t for t in std_tags(st) if t[0] != 322] + [t_long(322, 0)], blocks=[bytes(256)] * 6, dims=(35, 23), data_tags="tiles")

    # forged dimensions must be rejected before any large allocation
    sw = P(np.zeros((2, 8), np.uint64), BLACK, bits=8)
    wide = [t for t in std_tags(sw) if t[0] not in (256, 257)] + [t_long(256, 1000000000), t_long(257, 2)]
    err("err_wide_image", raw_tags=wide, blocks=[bytes(16)], dims=(1000000000, 2))
    err("err_wide_image_lzw", raw_tags=wide + [t_short(259, LZW)], blocks=[zlib.compress(bytes(20))], dims=(1000000000, 2))
    big = 1 << 20
    err(
        "err_huge_tile",
        raw_tags=[t for t in std_tags(P(np.zeros((8, 8), np.uint64), BLACK, bits=8, tile=(16, 16))) if t[0] not in (322, 323)] + [t_long(322, big), t_long(323, big)],
        blocks=[bytes(64)],
        dims=(8, 8),
        data_tags="tiles",
    )
    err(
        "err_huge_dims",
        raw_tags=[t for t in std_tags(base8) if t[0] not in (256, 257, 278)] + [t_long(256, 0xFFFFFFFF), t_long(257, 0xFFFFFFFF)],
        blocks=[bytes(64)],
        sentinel="toolarge",
        dims=(0xFFFFFFFF, 0xFFFFFFFF),
    )


def main():
    ERR.mkdir(exist_ok=True)
    fixtures_tf()
    fixtures_tf2()
    fixtures_hand()
    fixtures_errors()
    tifs = sorted(HERE.glob("*.tif"))
    errs = sorted(ERR.glob("*.tif"))
    total = sum(p.stat().st_size for p in HERE.rglob("*") if p.is_file() and p.name != "_probe.py")
    print("wrote %d main fixtures, %d error fixtures, %.1f KiB total" % (len(tifs), len(errs), total / 1024))


if __name__ == "__main__":
    main()
