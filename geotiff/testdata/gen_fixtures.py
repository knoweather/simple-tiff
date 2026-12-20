#!/usr/bin/env python3
"""Generate the GeoTIFF test fixtures used by the geotiff package tests.

Requires numpy and tifffile; run from this directory, for example:

    PYTHONPATH=/path/to/site-packages python gen_fixtures.py

Each fixture is a real TIFF written by tifffile; the GeoTIFF tags travel
verbatim in extratags, in either byte order, stripped, tiled, multi-page or
as SubIFDs. The script also prints the expected affine transforms and model
coordinates, derived here in Python straight from the GeoTIFF formulas; the
Go tests assert those numbers as literals, independent of Transform().
"""

import os

import numpy as np
import tifffile

GEOKEY_DIRECTORY = 34735
GEO_DOUBLE_PARAMS = 34736
GEO_ASCII_PARAMS = 34737
MODEL_PIXEL_SCALE = 33550
MODEL_TIEPOINT = 33922
MODEL_TRANSFORMATION = 34264
GDAL_METADATA = 42112
GDAL_NODATA = 42113

HERE = os.path.dirname(os.path.abspath(__file__))


class GeoKeys:
    """Builds a GeoKeyDirectory plus the GeoDoubleParams/GeoAsciiParams tags."""

    def __init__(self, version=1, revision=1, minor=0):
        self.version = version
        self.revision = revision
        self.minor = minor
        self.entries = []  # (keyID, location, count, valueOffset)
        self.doubles = []
        self.ascii = ""

    def short(self, key, value):
        self.entries.append((key, 0, 1, value))
        return self

    def double(self, key, *values):
        if len(values) == 1 and isinstance(values[0], (list, tuple)):
            values = tuple(values[0])
        values = tuple(float(v) for v in values)
        off = len(self.doubles)
        self.doubles.extend(values)
        self.entries.append((key, GEO_DOUBLE_PARAMS, len(values), off))
        return self

    def text(self, key, s):
        item = s + "|"
        off = len(self.ascii)
        self.ascii += item
        self.entries.append((key, GEO_ASCII_PARAMS, len(item), off))
        return self

    def directory(self):
        out = [self.version, self.revision, self.minor, len(self.entries)]
        for e in self.entries:
            out.extend(e)
        return tuple(out)

    def tags(self):
        tags = []
        if self.entries:
            d = self.directory()
            tags.append((GEOKEY_DIRECTORY, "H", len(d), d, True))
        if self.doubles:
            tags.append(
                (GEO_DOUBLE_PARAMS, "d", len(self.doubles), tuple(self.doubles), True)
            )
        if self.ascii:
            raw = self.ascii + "\x00"
            tags.append((GEO_ASCII_PARAMS, "s", len(raw), raw, True))
        return tags


def raw_directory(values):
    """A GeoKeyDirectory tag with hand-written (possibly malformed) words."""
    values = tuple(int(v) for v in values)
    return (GEOKEY_DIRECTORY, "H", len(values), values, True)


def scale(sx, sy, sz=0.0):
    return (MODEL_PIXEL_SCALE, "d", 3, (float(sx), float(sy), float(sz)), True)


def tiepoint(*values):
    values = tuple(float(v) for v in values)
    return (MODEL_TIEPOINT, "d", len(values), values, True)


def matrix(values):
    values = tuple(float(v) for v in values)
    return (MODEL_TRANSFORMATION, "d", len(values), values, True)


def nodata(s):
    return (GDAL_NODATA, "s", len(s) + 1, s + "\x00", True)


def gdal_metadata(xml):
    return (GDAL_METADATA, "s", len(xml) + 1, xml + "\x00", True)


def imwrite(name, data, extratags, **kwargs):
    path = os.path.join(HERE, name)
    kwargs.setdefault("photometric", "minisblack")
    kwargs.setdefault("metadata", None)
    tifffile.imwrite(path, data, extratags=extratags, **kwargs)
    return path


# ---------------------------------------------------------------------------
# Oracle: plain Python implementations of the GeoTIFF formulas.
# ---------------------------------------------------------------------------

def affine_from_scale_tiepoint(scale_vals, tie_vals):
    """Sx=scale[0], Sy=scale[1]; X=Xt+(I-It)*Sx, Y=Yt-(J-Jt)*Sy."""
    sx, sy = scale_vals[0], scale_vals[1]
    it, jt, _kt, xt, yt, _zt = tie_vals[:6]
    return (sx, 0.0, xt - it * sx, 0.0, -sy, yt + jt * sy)


def affine_from_matrix(m):
    """Row-major 4x4 matrix acting on [I, J, K, 1] with K=0."""
    return (m[0], m[1], m[3], m[4], m[5], m[7])


def model(aff, i, j):
    a, b, c, d, e, f = aff
    return (a * i + b * j + c, d * i + e * j + f)


def raster(aff, x, y):
    a, b, c, d, e, f = aff
    det = a * e - b * d
    return ((e * (x - c) - b * (y - f)) / det, (a * (y - f) - d * (x - c)) / det)


def pixel_center(col, row, point=False):
    return (col, row) if point else (col + 0.5, row + 0.5)


EXPECT = []


def report(name, aff, samples, point=False):
    EXPECT.append((name, aff, samples, point))


def print_expectations():
    print("\nExpected values (computed independently in Python)")
    for name, aff, samples, point in EXPECT:
        print(f"\n{name}: A={aff[0]!r} B={aff[1]!r} C={aff[2]!r} "
              f"D={aff[3]!r} E={aff[4]!r} F={aff[5]!r}")
        print(f"  det={aff[0] * aff[4] - aff[1] * aff[3]!r}")
        for col, row in samples:
            i, j = pixel_center(col, row, point)
            x, y = model(aff, i, j)
            ri, rj = raster(aff, x, y)
            print(f"  pixel({col},{row}) center=({i!r},{j!r}) model=({x!r},{y!r}) "
                  f"raster-back=({ri!r},{rj!r})")


# ---------------------------------------------------------------------------
# Fixtures
# ---------------------------------------------------------------------------

def wgs84_area():
    """Geographic WGS 84, PixelIsArea, citation strings, GDAL_NODATA/METADATA."""
    xml = (
        "<GDALMetadata>\n"
        '  <Item name="AREA_OR_POINT">Area</Item>\n'
        "</GDALMetadata>"
    )
    keys = GeoKeys()
    keys.short(1024, 2)  # GTModelTypeGeoKey = Geographic
    keys.short(1025, 1)  # GTRasterTypeGeoKey = PixelIsArea
    keys.text(1026, "WGS 84 / Geographic")
    keys.short(2048, 4326)
    keys.text(2049, "WGS 84")
    keys.short(2054, 9102)  # GeogAngularUnits = Degree
    keys.double(2057, 6378137.0)  # GeogSemiMajorAxis
    keys.double(2059, 298.257223563)  # GeogInvFlattening
    tags = keys.tags() + [
        scale(0.01, 0.01, 0.0),
        tiepoint(0, 0, 0, 116.0, 40.0, 0),
        nodata("-9999"),
        gdal_metadata(xml),
    ]
    imwrite("wgs84_area.tif", np.arange(64, dtype=np.uint16).reshape(8, 8), tags,
            byteorder="<")
    aff = affine_from_scale_tiepoint((0.01, 0.01), (0, 0, 0, 116.0, 40.0, 0))
    report("wgs84_area.tif", aff, [(0, 0), (3, 5), (7, 7)])


def utm50n_be():
    """Projected EPSG:32650 (WGS 84 / UTM 50N), big-endian TIFF, 1.1 header."""
    keys = GeoKeys(version=1, revision=1, minor=1)
    keys.short(1024, 1)  # Projected
    keys.short(1025, 1)  # PixelIsArea
    keys.text(1026, "WGS 84 / UTM zone 50N")
    keys.short(2048, 4326)  # geographic base; ProjectedCS must win in EPSGCode
    keys.short(2054, 9102)
    keys.short(3072, 32650)
    keys.text(3073, "WGS 84 / UTM zone 50N")
    keys.short(3074, 16050)  # Projection: UTM zone 50N
    keys.short(3075, 1)  # ProjCoordTrans: TransverseMercator
    keys.short(3076, 9001)  # ProjLinearUnits: Meter
    keys.double(3078, 0.0)  # ProjStdParallel1
    keys.double(3080, 117.0)  # ProjNatOriginLong
    keys.double(3081, 0.0)  # ProjNatOriginLat
    keys.double(3082, 500000.0)  # ProjFalseEasting
    keys.double(3083, 0.0)  # ProjFalseNorthing
    keys.double(3092, 0.9996)  # ProjScaleAtNatOrigin
    tags = keys.tags() + [
        scale(10.0, 10.0, 0.0),
        tiepoint(0, 0, 0, 500000.0, 4000000.0, 0),
    ]
    data = (np.arange(32 * 32, dtype=np.int32) - 512).astype(np.int16).reshape(32, 32)
    imwrite("utm50n_be.tif", data, tags, byteorder=">")
    aff = affine_from_scale_tiepoint((10.0, 10.0), (0, 0, 0, 500000.0, 4000000.0, 0))
    report("utm50n_be.tif", aff, [(0, 0), (10, 20), (31, 31)])


def pixel_is_point():
    """PixelIsPoint (GTRasterTypeGeoKey=2) plus an unknown private key."""
    keys = GeoKeys()
    keys.short(1024, 2)
    keys.short(1025, 2)  # PixelIsPoint
    keys.short(2048, 4326)
    keys.short(2054, 9102)
    keys.short(65000, 7)  # unknown ID: Name "Key65000", inline SHORT 7
    tags = keys.tags() + [
        scale(0.001, 0.001, 0.0),
        tiepoint(0, 0, 0, 120.0, 30.0, 0),
    ]
    imwrite("pixel_is_point.tif", np.arange(64, dtype=np.float32).reshape(8, 8), tags,
            byteorder="<")
    aff = affine_from_scale_tiepoint((0.001, 0.001), (0, 0, 0, 120.0, 30.0, 0))
    report("pixel_is_point.tif", aff, [(0, 0), (3, 5), (7, 7)], point=True)


def transform_matrix():
    """ModelTransformation 4x4 (rotation + non-trivial K column), EPSG:3857.

    ModelPixelScale/ModelTiepoint are also present as decoys; the matrix wins.
    """
    m = [
        2.5, -0.5, 0.25, 500000.0,
        0.5, 2.5, -0.5, 4000000.0,
        0.0, 0.25, 1.0, 0.0,
        0.0, 0.0, 0.0, 1.0,
    ]
    keys = GeoKeys()
    keys.short(1024, 1)
    keys.short(1025, 1)
    keys.short(3072, 3857)
    keys.short(3076, 9001)
    tags = keys.tags() + [
        matrix(m),
        scale(99.0, 99.0, 0.0),  # decoy
        tiepoint(0, 0, 0, 999.0, 999.0, 0),  # decoy
    ]
    imwrite("transform_matrix.tif", np.arange(64, dtype=np.uint8).reshape(8, 8), tags,
            byteorder="<")
    aff = affine_from_matrix(m)
    report("transform_matrix.tif", aff, [(0, 0), (10, 20), (-5, 8)])


def tiepoint_offset():
    """Non-zero tiepoint raster origin (It,Jt)=(10,20); CGCS2000 (EPSG:4490)."""
    keys = GeoKeys()
    keys.short(1024, 2)
    keys.short(1025, 1)
    keys.text(1026, "China Geodetic Coordinate System 2000")
    keys.short(2048, 4490)
    keys.text(2049, "CGCS2000")
    keys.short(2054, 9102)
    tags = keys.tags() + [
        scale(0.5, 0.25, 0.0),
        tiepoint(10, 20, 0, 500.0, 300.0, 0),
    ]
    imwrite("tiepoint_offset.tif", np.arange(64, dtype=np.uint8).reshape(8, 8), tags,
            byteorder="<")
    aff = affine_from_scale_tiepoint((0.5, 0.25), (10, 20, 0, 500.0, 300.0, 0))
    report("tiepoint_offset.tif", aff, [(0, 0), (10, 20), (15, 25)])


def dem_tiled_float32():
    """Tiled float32 DEM, deflate, 3D tiepoint, vertical keys, GDAL_NODATA."""
    keys = GeoKeys()
    keys.short(1024, 1)
    keys.short(1025, 1)
    keys.text(1026, "WGS 84 / UTM zone 50N")
    keys.short(2048, 4326)
    keys.short(2054, 9102)
    keys.short(3072, 32650)
    keys.text(3073, "WGS 84 / UTM zone 50N")
    keys.short(3074, 16050)
    keys.short(3075, 1)
    keys.short(3076, 9001)
    keys.double(3080, 117.0)
    keys.double(3081, 0.0)
    keys.double(3082, 500000.0)
    keys.double(3083, 0.0)
    keys.double(3092, 0.9996)
    keys.short(4096, 5773)  # VerticalCSType: EGM96 height
    keys.text(4097, "EGM96 height")
    keys.short(4099, 9001)
    tags = keys.tags() + [
        scale(30.0, 30.0, 0.0),
        tiepoint(0, 0, 0, 500000.0, 4000000.0, 100.0),
        nodata("-9999"),
    ]
    rows, cols = np.mgrid[0:32, 0:32]
    elev = (100.0 + rows * 1.5 + cols * 0.25).astype(np.float32)
    elev[0, 0] = -9999.0
    elev[31, 31] = -9999.0
    imwrite("dem_tiled_float32.tif", elev, tags, byteorder="<",
            tile=(16, 16), compression="zlib")
    aff = affine_from_scale_tiepoint((30.0, 30.0), (0, 0, 0, 500000.0, 4000000.0, 100.0))
    report("dem_tiled_float32.tif", aff, [(0, 0), (31, 31), (15, 16)])


def overview_subifd():
    """32x32 main IFD with a 16x16 overview SubIFD carrying its own geo tags."""
    main_keys = GeoKeys()
    main_keys.short(1024, 1).short(1025, 1).short(3072, 32650).short(3076, 9001)
    ov_keys = GeoKeys()
    ov_keys.short(1024, 1).short(1025, 1).short(3072, 32650).short(3076, 9001)
    main_tags = main_keys.tags() + [
        scale(10.0, 10.0, 0.0),
        tiepoint(0, 0, 0, 500000.0, 4000000.0, 0),
    ]
    ov_tags = ov_keys.tags() + [
        scale(20.0, 20.0, 0.0),
        tiepoint(0, 0, 0, 500000.0, 4000000.0, 0),
    ]
    path = os.path.join(HERE, "overview_subifd.tif")
    with tifffile.TiffWriter(path, byteorder="<") as tif:
        tif.write(np.arange(32 * 32, dtype=np.uint8).reshape(32, 32),
                  photometric="minisblack", metadata=None, extratags=main_tags,
                  subifds=1)
        tif.write(np.arange(16 * 16, dtype=np.uint8).reshape(16, 16),
                  photometric="minisblack", metadata=None, extratags=ov_tags,
                  subfiletype=1)
    report("overview_subifd.tif[main]", affine_from_scale_tiepoint(
        (10.0, 10.0), (0, 0, 0, 500000.0, 4000000.0, 0)), [(3, 5)])
    report("overview_subifd.tif[sub]", affine_from_scale_tiepoint(
        (20.0, 20.0), (0, 0, 0, 500000.0, 4000000.0, 0)), [(3, 5)])


def two_pages():
    """Two top-level IFDs with independent georeferencing (4326 then 3857)."""
    keys0 = GeoKeys()
    keys0.short(1024, 2).short(1025, 1).short(2048, 4326)
    tags0 = keys0.tags() + [
        scale(0.01, 0.01, 0.0),
        tiepoint(0, 0, 0, 10.0, 20.0, 0),
    ]
    keys1 = GeoKeys()
    keys1.short(1024, 1).short(1025, 1).short(3072, 3857)
    tags1 = keys1.tags() + [
        scale(5.0, 5.0, 0.0),
        tiepoint(0, 0, 0, 1000.0, 2000.0, 0),
    ]
    path = os.path.join(HERE, "two_pages.tif")
    with tifffile.TiffWriter(path, byteorder="<") as tif:
        tif.write(np.arange(64, dtype=np.uint8).reshape(8, 8),
                  photometric="minisblack", metadata=None, extratags=tags0)
        tif.write(np.full((8, 8), 200, dtype=np.uint8),
                  photometric="minisblack", metadata=None, extratags=tags1)
    report("two_pages.tif#0", affine_from_scale_tiepoint(
        (0.01, 0.01), (0, 0, 0, 10.0, 20.0, 0)), [(3, 5)])
    report("two_pages.tif#1", affine_from_scale_tiepoint(
        (5.0, 5.0), (0, 0, 0, 1000.0, 2000.0, 0)), [(3, 5)])


def malformed():
    """Hand-built GeoKeyDirectories and incomplete georeferencing."""
    img = np.arange(16, dtype=np.uint8).reshape(4, 4)

    # Header claims 2 keys but only one key entry follows.
    imwrite("bad_directory_short.tif", img,
            [raw_directory([1, 1, 0, 2, 1024, 0, 1, 2])], byteorder="<")

    # Header claims 600 keys, directory holds one.
    imwrite("bad_numkeys.tif", img,
            [raw_directory([1, 1, 0, 600, 1024, 0, 1, 2])], byteorder="<")

    # GeogSemiMajorAxis references double index 2 of a 2-element array.
    tags = [
        raw_directory([1, 1, 0, 2,
                       1024, 0, 1, 2,
                       2057, GEO_DOUBLE_PARAMS, 1, 2]),
        (GEO_DOUBLE_PARAMS, "d", 2, (6378137.0, 298.257223563), True),
    ]
    imwrite("bad_double_index.tif", img, tags, byteorder="<")

    # GTCitation references 20 bytes of a 7-byte GeoAsciiParams.
    tags = [
        raw_directory([1, 1, 0, 2,
                       1024, 0, 1, 2,
                       1026, GEO_ASCII_PARAMS, 20, 0]),
        (GEO_ASCII_PARAMS, "s", 8, "WGS 84|\x00", True),
    ]
    imwrite("bad_ascii_index.tif", img, tags, byteorder="<")

    # PixelScale without a Tiepoint: parseable, but no transform.
    keys = GeoKeys()
    keys.short(1024, 2).short(1025, 1)
    imwrite("scale_only.tif", img, keys.tags() + [scale(10.0, 10.0, 0.0)],
            byteorder="<")

    # Tiepoint without a PixelScale: parseable, but no transform.
    imwrite("tiepoint_only.tif", img,
            keys.tags() + [tiepoint(0, 0, 0, 116.0, 40.0, 0)], byteorder="<")

    # No GeoTIFF tags at all.
    imwrite("plain.tif", img, [], byteorder="<")


def main():
    wgs84_area()
    utm50n_be()
    pixel_is_point()
    transform_matrix()
    tiepoint_offset()
    dem_tiled_float32()
    overview_subifd()
    two_pages()
    malformed()
    print_expectations()
    print("\nFixtures:")
    total = 0
    for name in sorted(os.listdir(HERE)):
        if name.endswith(".tif"):
            size = os.path.getsize(os.path.join(HERE, name))
            total += size
            print(f"  {name:28s} {size:7d} bytes")
    print(f"  {'total':28s} {total:7d} bytes")


if __name__ == "__main__":
    main()
