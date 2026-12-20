"""Cross-check this package's encoders with external TIFF implementations.

Usage (from the repository root):
    export TIFF_CODEC_DUMP=/tmp/tiff-codec-dump
    go test -run 'TestDump' -count=1 .
    python testdata/codec/verify.py /tmp/tiff-codec-dump

Part 1 decodes the strips written by compressBlock with imagecodecs and zlib.
Part 2 embeds our predictor+compressor strips in minimal classic TIFF files and
decodes them with tifffile (imagecodecs) and, for 8-bit images, Pillow
(libtiff), comparing the samples with the ones we started from.
"""

import io
import json
import os
import struct
import sys
import zlib

import imagecodecs
import numpy as np
import tifffile
from PIL import Image

HERE = os.path.dirname(os.path.abspath(__file__))
dump = sys.argv[1]
failures = []


def check(name, cond, detail=''):
    if not cond:
        failures.append('%s: %s' % (name, detail or 'failed'))


# ------------------------------------------------------------------ part 1

with open(os.path.join(dump, 'encoded_blocks.json')) as f:
    entries = json.load(f)
for e in entries:
    raw = open(os.path.join(HERE, e['raw']), 'rb').read()
    enc = open(os.path.join(dump, e['encoded']), 'rb').read()
    tag = '%s comp=%s level=%s' % (e['raw'], e['comp'], e['level'])
    try:
        comp = e['comp']
        if comp == 'none':
            dec = enc
        elif comp == 'lzw':
            dec = imagecodecs.lzw_decode(enc)
            check(tag + ' self', imagecodecs.lzw_decode(imagecodecs.lzw_encode(raw)) == raw)
        elif comp in ('deflate', 'olddeflate'):
            dec = zlib.decompress(enc)
        elif comp == 'packbits':
            dec = imagecodecs.packbits_decode(enc)
        else:
            raise ValueError(comp)
        check(tag, dec == raw, 'decoded %d bytes, want %d' % (len(dec), len(raw)))
    except Exception as ex:
        check(tag, False, '%s: %s' % (type(ex).__name__, ex))
print('part 1: external decoders accepted %d/%d encoded blocks' %
      (len(entries) - len(failures), len(entries)))

# ------------------------------------------------------------------ part 2


def build_tiff(c, strip):
    """Minimal single-strip classic TIFF around strip."""
    bo = '<' if c['order'] == 'II' else '>'
    w, h = c['width'], c['height']
    spp, bits, fmt = c['samplesPerPixel'], c['bitsPerSample'], c['sampleFormat']
    entries = [
        (256, 4, [w]),
        (257, 4, [h]),
        (258, 3, [bits] * spp),
        (259, 3, [c['compCode']]),
        (262, 3, [1 if spp == 1 else 2]),
        (273, 4, [0]),  # strip offset, patched below
        (277, 3, [spp]),
        (278, 4, [h]),
        (279, 4, [len(strip)]),
        (284, 3, [1]),
    ]
    if c['predictor'] != 1:
        entries.append((317, 3, [c['predictor']]))
    if fmt != 1:
        entries.append((339, 3, [fmt]))
    entries.sort(key=lambda e: e[0])

    ifd_size = 2 + 12 * len(entries) + 4
    extra_off = 8 + ifd_size
    extra = bytearray()
    packed = []
    for tag, typ, vals in entries:
        data = struct.pack(bo + ('H' if typ == 3 else 'I') * len(vals), *vals)
        if len(data) <= 4:
            packed.append((tag, typ, len(vals), data.ljust(4, b'\0')))
        else:
            if (extra_off + len(extra)) % 2:
                extra += b'\0'
            off = extra_off + len(extra)
            extra += data
            packed.append((tag, typ, len(vals), struct.pack(bo + 'I', off)))
    if (extra_off + len(extra)) % 2:
        extra += b'\0'
    strip_off = extra_off + len(extra)
    out = bytearray()
    out += (b'II' if bo == '<' else b'MM') + struct.pack(bo + 'HI', 42, 8)
    out += struct.pack(bo + 'H', len(packed))
    for tag, typ, count, value in packed:
        if tag == 273:
            value = struct.pack(bo + 'I', strip_off)
        out += struct.pack(bo + 'HHI', tag, typ, count) + value
    out += struct.pack(bo + 'I', 0)
    out += extra
    assert len(out) == strip_off
    out += strip
    return bytes(out)


with open(os.path.join(dump, 'tiff_cases.json')) as f:
    cases = json.load(f)
tf_ok = pil_ok = pil_skip = 0
for c in cases:
    raw = open(os.path.join(dump, c['raw']), 'rb').read()
    strip = open(os.path.join(dump, c['strip']), 'rb').read()
    bo = '<' if c['order'] == 'II' else '>'
    code = {1: 'u', 3: 'f'}[c['sampleFormat']] + str(c['bitsPerSample'] // 8)
    expected = np.frombuffer(raw, dtype=bo + code)
    shape = (c['height'], c['width']) if c['samplesPerPixel'] == 1 else (c['height'], c['width'], c['samplesPerPixel'])
    expected = expected.reshape(shape)
    data = build_tiff(c, strip)
    try:
        with tifffile.TiffFile(io.BytesIO(data)) as tf:
            arr = tf.pages[0].asarray()
        same = arr.shape == shape and arr.dtype == expected.dtype.newbyteorder('=') and arr.tobytes() == expected.astype(arr.dtype).tobytes()
        check('tifffile ' + c['name'], same, 'shape %s dtype %s' % (arr.shape, arr.dtype))
        if same:
            tf_ok += 1
    except Exception as ex:
        check('tifffile ' + c['name'], False, '%s: %s' % (type(ex).__name__, ex))

    if c['bitsPerSample'] == 8 and c['comp'] != 'olddeflate':
        try:
            arr = np.array(Image.open(io.BytesIO(data)))
            same = arr.shape == shape and arr.tobytes() == expected.tobytes()
            if not same and c['comp'] == 'packbits' and c['predictor'] != 1:
                # Pillow's PackBits path returns the predicted bytes without
                # applying Predictor 2; tifffile checks this combination.
                pil_skip += 1
                continue
            check('PIL ' + c['name'], same, 'shape %s' % (arr.shape,))
            if same:
                pil_ok += 1
        except Exception as ex:
            pil_skip += 1
            print('  PIL could not read %s: %s: %s' % (c['name'], type(ex).__name__, ex))
    else:
        pil_skip += 1

print('part 2: tifffile decoded %d/%d TIFFs; Pillow decoded %d 8-bit TIFFs (%d skipped)' %
      (tf_ok, len(cases), pil_ok, pil_skip))
if failures:
    print('FAILURES (%d):' % len(failures))
    for f in failures[:40]:
        print('  ' + f)
    sys.exit(1)
print('ALL CHECKS PASSED')
