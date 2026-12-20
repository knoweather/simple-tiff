"""Generate reference vectors for the codec tests.

Every vector pairs raw (decoded) bytes with bytes produced by an independent
implementation: imagecodecs (LZW, PackBits, zlib), Python zlib, libtiff via
Pillow/tifffile TIFF strips, and tifffile's predictor=2/3 strip encoder.

Run from the repository root:
    python testdata/codec/gen.py
"""

import io
import json
import os
import zlib

import imagecodecs
import numpy as np
import tifffile
from PIL import Image

OUT = os.path.dirname(os.path.abspath(__file__))

blocks = []
predictors = []


def write(name, data):
    with open(os.path.join(OUT, name), "wb") as f:
        f.write(data)
    return name


def add_block(name, comp, raw_name, encoded_name):
    blocks.append({"name": name, "comp": comp, "raw": raw_name, "encoded": encoded_name})


# ---------------------------------------------------------------- raw data

rng = np.random.RandomState(20261220)

raw_text = (b"The quick brown fox jumps over the lazy dog. " * 12
            + b"TIFF 6.0 LZW, PackBits and Deflate round-trip. " * 4
            + bytes(range(32, 127)) + b"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
raw_ramp = bytes(((i * i >> 3) ^ (i * 7) ^ (i >> 4)) & 0xFF for i in range(4096))
raw_random = rng.randint(0, 256, size=16000, dtype=np.uint8).tobytes()
runs = bytearray()
for n, v in [(1, 0x11), (2, 0x22), (3, 0x33), (4, 0x44), (127, 0x55), (128, 0x66),
             (129, 0x77), (130, 0x88), (255, 0x99), (256, 0xAA), (300, 0xBB),
             (1000, 0xCC), (4096, 0xDD), (5000, 0xEE)]:
    runs += bytes([v]) * n
    runs += rng.randint(0, 256, size=7, dtype=np.uint8).tobytes()
raw_runs = bytes(runs)
raw_1b = b"A"
raw_2b = b"\x00\xff"
raw_3b = b"aaa"
raw_4b = b"abab"

write("raw_empty.bin", b"")
write("raw_text.bin", raw_text)
write("raw_ramp.bin", raw_ramp)
write("raw_random.bin", raw_random)
write("raw_runs.bin", raw_runs)
write("raw_1b.bin", raw_1b)
write("raw_2b.bin", raw_2b)
write("raw_3b.bin", raw_3b)
write("raw_4b.bin", raw_4b)

# ---------------------------------------------------------------- blocks

# None
add_block("none_text", "none", "raw_text.bin", "raw_text.bin")
add_block("none_empty", "none", "raw_empty.bin", "raw_empty.bin")
write("none_padded.bin", raw_text + bytes(range(16)))
add_block("none_padded", "none", "raw_text.bin", "none_padded.bin")

# LZW from imagecodecs (independent C implementation)
lzw_cases = [("text", raw_text), ("ramp", raw_ramp), ("random", raw_random),
             ("runs", raw_runs), ("empty", b""), ("1b", raw_1b), ("2b", raw_2b),
             ("3b", raw_3b), ("4b", raw_4b)]
for tag, raw in lzw_cases:
    enc = imagecodecs.lzw_encode(raw)
    assert imagecodecs.lzw_decode(enc) == raw
    add_block("lzw_" + tag, "lzw", "raw_%s.bin" % tag, write("lzw_%s.bin" % tag, enc))

# zlib streams at several levels; the same bytes also serve OldDeflate (32946).
for tag, raw in [("text", raw_text), ("ramp", raw_ramp), ("random", raw_random),
                 ("runs", raw_runs), ("empty", b"")]:
    enc = zlib.compress(raw, 9)
    assert zlib.decompress(enc) == raw
    add_block("deflate_" + tag, "deflate", "raw_%s.bin" % tag,
              write("deflate_%s.bin" % tag, enc))
    add_block("olddeflate_" + tag, "olddeflate", "raw_%s.bin" % tag, "deflate_%s.bin" % tag)
write("deflate_stored_random.bin", zlib.compress(raw_runs, 0))
add_block("deflate_stored", "deflate", "raw_runs.bin", "deflate_stored_random.bin")

# PackBits from imagecodecs
for tag, raw in [("text", raw_text), ("ramp", raw_ramp), ("random", raw_random),
                 ("runs", raw_runs), ("empty", b""), ("1b", raw_1b), ("2b", raw_2b),
                 ("3b", raw_3b), ("4b", raw_4b)]:
    enc = imagecodecs.packbits_encode(raw)
    assert imagecodecs.packbits_decode(enc) == raw
    add_block("packbits_" + tag, "packbits", "raw_%s.bin" % tag,
              write("packbits_%s.bin" % tag, enc))

# Hand-written PackBits streams exercising every control-byte class.
pb_hand = [
    ("noop_only", b"\x80\x80", b""),
    ("noop_around", b"\x80\x02abc\x80", b"abc"),
    ("run2", b"\xffZ", b"ZZ"),
    ("run128", b"\x81" + b"Q", b"Q" * 128),
    ("run3", b"\xfe\x01", b"\x01\x01\x01"),
    ("literal128", b"\x7f" + bytes(range(128)), bytes(range(128))),
    ("literal129_split", b"\x7f" + bytes(range(128)) + b"\x00\xff", bytes(range(128)) + b"\xff"),
    ("mixed", b"\x02abc" + b"\xfc" + b"x" + b"\x00Z" + b"\x80" + b"\xff" + b"y",
     b"abc" + b"xxxxx" + b"Z" + b"yy"),
]
for tag, enc, raw in pb_hand:
    assert imagecodecs.packbits_decode(enc) == raw, tag
    add_block("packbits_hand_" + tag, "packbits", write("raw_pbh_%s.bin" % tag, raw),
              write("packbits_hand_%s.bin" % tag, enc))


def single_strip_strips(tiff_bytes):
    with tifffile.TiffFile(io.BytesIO(tiff_bytes)) as tf:
        p = tf.pages[0]
        assert len(p.dataoffsets) == 1, (len(p.dataoffsets),)
        return tiff_bytes[p.dataoffsets[0]:p.dataoffsets[0] + p.databytecounts[0]]


# Real TIFF strips written by Pillow (libtiff) and tifffile.
strip_img = ((np.arange(23 * 37, dtype=np.uint8).reshape(23, 37) * 7) ^
             (np.arange(23, dtype=np.uint8).reshape(23, 1) * 29))
strip_raw = strip_img.tobytes()
write("raw_strip.bin", strip_raw)
for tag, comp, pil_name in [("lzw_pil", "lzw", "tiff_lzw"),
                            ("packbits_pil", "packbits", "packbits"),
                            ("deflate_pil", "deflate", "tiff_adobe_deflate")]:
    buf = io.BytesIO()
    Image.fromarray(strip_img + 0).save(buf, format="TIFF", compression=pil_name)
    enc = single_strip_strips(buf.getvalue())
    add_block("strip_" + tag, comp, "raw_strip.bin", write("strip_%s.bin" % tag, enc))
for tag, comp in [("lzw_tifffile", "lzw"), ("packbits_tifffile", "packbits"),
                  ("deflate_tifffile", "deflate")]:
    buf = io.BytesIO()
    tifffile.imwrite(buf, strip_img, compression=comp)
    enc = single_strip_strips(buf.getvalue())
    add_block("strip_" + tag, comp, "raw_strip.bin", write("strip_%s.bin" % tag, enc))

# ---------------------------------------------------------------- predictors


def add_predictor(name, predictor, bits, rows, row_samples, stride, order,
                  raw_bytes, predicted_bytes):
    assert len(raw_bytes) == rows * row_samples * (bits // 8), name
    assert len(predicted_bytes) == len(raw_bytes), name
    raw_name = write("pred_%s_raw.bin" % name, raw_bytes)
    enc_name = write("pred_%s_enc.bin" % name, predicted_bytes)
    predictors.append({
        "name": name, "predictor": predictor, "bits": bits, "rows": rows,
        "rowSamples": row_samples, "stride": stride, "order": order,
        "raw": raw_name, "encoded": enc_name,
    })


def predicted_strips(arr, predictor, byteorder):
    """Return (raw file-order bytes, [predicted strip bytes]) from tifffile."""
    buf = io.BytesIO()
    tifffile.imwrite(buf, arr, byteorder=byteorder, compression="deflate",
                     predictor=predictor)
    data = buf.getvalue()
    with tifffile.TiffFile(io.BytesIO(data)) as tf:
        p = tf.pages[0]
        assert len(p.dataoffsets) == 1
        pred = zlib.decompress(data[p.dataoffsets[0]:p.dataoffsets[0] + p.databytecounts[0]])
    file_arr = arr.astype(np.dtype(byteorder + arr.dtype.str[1:]))
    return file_arr.tobytes(), pred


def add_contig(name, predictor, arr, stride, byteorder):
    rows, *rest = arr.shape
    if stride == 1:
        assert len(rest) == 1, name
        row_samples = rest[0]
    else:
        assert rest[1] == stride, name
        row_samples = rest[0] * stride
    raw, pred = predicted_strips(arr, predictor, byteorder)
    add_predictor(name, predictor, arr.dtype.itemsize * 8, rows, row_samples,
                  stride, "II" if byteorder == "<" else "MM", raw, pred)


rngp = np.random.default_rng(77)

# Predictor 2: horizontal differencing, 8/16/32/64-bit, LE/BE, strides 1..4.
p2_cases = [
    ("p2_8_s1_le", (4, 33), np.uint8, 1, "<"),
    ("p2_8_s3_le", (3, 10, 3), np.uint8, 3, "<"),
    ("p2_8_s4_be", (3, 7, 4), np.uint8, 4, ">"),
    ("p2_16_s1_le", (5, 17), np.uint16, 1, "<"),
    ("p2_16_s3_be", (3, 7, 3), np.uint16, 3, ">"),
    ("p2_16_s3_le", (3, 7, 3), np.uint16, 3, "<"),
    ("p2_32_s1_le", (3, 9), np.uint32, 1, "<"),
    ("p2_32_s4_be", (2, 6, 4), np.uint32, 4, ">"),
    ("p2_64_s1_be", (3, 7), np.uint64, 1, ">"),
    ("p2_64_s3_le", (2, 5, 3), np.uint64, 3, "<"),
]
for name, shape, dt, stride, bo in p2_cases:
    info = np.iinfo(dt)
    arr = rngp.integers(info.min, info.max, size=shape, dtype=dt, endpoint=True)
    add_contig(name, 2, arr, stride, bo)

# Predictor 3: floating-point, float32/float64, LE/BE, strides 1..4.
p3_cases = [
    ("p3_f32_s1_le", (4, 13), np.float32, 1, "<"),
    ("p3_f32_s1_be", (4, 13), np.float32, 1, ">"),
    ("p3_f32_s3_le", (3, 5, 3), np.float32, 3, "<"),
    ("p3_f32_s4_be", (3, 5, 4), np.float32, 4, ">"),
    ("p3_f64_s1_le", (4, 9), np.float64, 1, "<"),
    ("p3_f64_s1_be", (4, 9), np.float64, 1, ">"),
    ("p3_f64_s3_be", (3, 4, 3), np.float64, 3, ">"),
    ("p3_f64_s4_le", (2, 4, 4), np.float64, 4, "<"),
]
for name, shape, dt, stride, bo in p3_cases:
    arr = (rngp.standard_normal(shape) * 1000).astype(dt)
    add_contig(name, 3, arr, stride, bo)

# Predictor 3 with special IEEE values (NaN payloads, infinities, -0, denormals).
special32 = np.array([np.nan, np.inf, -np.inf, -0.0, 0.0, 1e-40, 3.4028235e38,
                      -3.4028235e38, 1.0, -1.0], dtype=np.float32)
spec = np.stack([np.roll(special32, k) for k in range(5)]).astype(np.float32)
add_contig("p3_f32_special_le", 3, spec, 1, "<")

# Planar separate images: every strip is one plane with stride 1.
def add_planar(prefix, predictor, arr, byteorder):
    """arr has shape (spp, rows, cols); one strip per plane."""
    buf = io.BytesIO()
    tifffile.imwrite(buf, arr, byteorder=byteorder, compression="deflate",
                     predictor=predictor, planarconfig="separate")
    data = buf.getvalue()
    with tifffile.TiffFile(io.BytesIO(data)) as tf:
        p = tf.pages[0]
        assert len(p.dataoffsets) == arr.shape[0]
        for k, (off, bc) in enumerate(zip(p.dataoffsets, p.databytecounts)):
            pred = zlib.decompress(data[off:off + bc])
            raw = arr[k].astype(np.dtype(byteorder + arr.dtype.str[1:])).tobytes()
            rows, cols = arr.shape[1], arr.shape[2]
            add_predictor("%s_p%d" % (prefix, k), predictor, arr.dtype.itemsize * 8,
                          rows, cols, 1, "II" if byteorder == "<" else "MM", raw, pred)


add_planar("p3_f32_planar_le", 3, rngp.standard_normal((3, 8, 5)).astype(np.float32), "<")
add_planar("p3_f64_planar_be", 3, rngp.standard_normal((2, 4, 3)).astype(np.float64), ">")
add_planar("p2_16_planar_be", 2, rngp.integers(0, 65536, size=(3, 6, 4)).astype(np.uint16), ">")

# ---------------------------------------------------------------- manifest

with open(os.path.join(OUT, "manifest.json"), "w", encoding="utf-8", newline="\n") as f:
    json.dump({"blocks": blocks, "predictors": predictors}, f, indent=1)
    f.write("\n")

total = sum(os.path.getsize(os.path.join(OUT, n)) for n in os.listdir(OUT))
files = sorted(n for n in os.listdir(OUT) if n != "gen.py")
print("blocks:", len(blocks), "predictors:", len(predictors), "files:", len(files),
      "total bytes:", total)
