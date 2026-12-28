"""Run from the repository root with python3 -I tools/beta/test_icons.py."""
from pathlib import Path
import struct
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET
import zlib


def ink(png, left, top, right, bottom):
    """The share of light pixels in a box of an 8-bit RGB or RGBA PNG."""
    at, data = 8, b""
    while at < len(png):
        size, kind = struct.unpack_from(">I4s", png, at)
        body = png[at + 8:at + 8 + size]
        if kind == b"IHDR":
            width, height, depth, color, _, _, interlace = struct.unpack(">IIBBBBB", body)
        elif kind == b"IDAT":
            data += body
        at += size + 12
    if depth != 8 or color not in (2, 6) or interlace:
        raise ValueError(f"PNG depth {depth}, color {color}, interlace {interlace}")
    n = 3 if color == 2 else 4
    stride, raw = width * n, zlib.decompress(data)
    above, light = bytearray(stride), 0
    for y in range(bottom):
        kind = raw[y * (stride + 1)]
        row = bytearray(raw[y * (stride + 1) + 1:(y + 1) * (stride + 1)])
        for i in range(stride):
            a, b = row[i - n] if i >= n else 0, above[i]
            c = above[i - n] if i >= n else 0
            if kind == 1:
                row[i] = (row[i] + a) & 255
            elif kind == 2:
                row[i] = (row[i] + b) & 255
            elif kind == 3:
                row[i] = (row[i] + (a + b) // 2) & 255
            elif kind == 4:
                pa, pb, pc = abs(b - c), abs(a - c), abs(a + b - 2 * c)
                nearest = a if pa <= pb and pa <= pc else b if pb <= pc else c
                row[i] = (row[i] + nearest) & 255
        if y >= top:
            light += sum(min(row[x * n:x * n + 3]) > 180 for x in range(left, right))
        above = row
    return light / ((right - left) * (bottom - top))


class ReleaseIcons(unittest.TestCase):
    def test_release_icons(self):
        with tempfile.TemporaryDirectory() as work:
            outputs = {}
            frames = {}
            for version, major, minor in [
                ("0.3.1", "0", "3"), ("0.3.2", "0", "3"),
                ("0.4.0", "0", "4"), ("1.0.0", "1", "0"),
            ]:
                out = Path(work) / version
                subprocess.run(["tools/make_icons.sh", version, out], check=True)
                svg = ET.parse(out / "actuarigo.svg")
                self.assertIn(f"{major}.{minor} ", svg.find("{*}title").text)
                self.assertIn(f"{major}|{minor}", svg.find("{*}desc").text)
                for name, digits in [("major", major), ("minor", minor)]:
                    group = svg.find(f".//*[@id='{name}']")
                    refs = [p.get("{http://www.w3.org/1999/xlink}href") for p in group]
                    self.assertEqual(refs, ["#digit" + d for d in digits])
                    for ref in refs:
                        self.assertIsNotNone(svg.find(f".//*[@id='{ref[1:]}']"))
                png = (out / "actuarigo-1024.png").read_bytes()
                self.assertEqual(struct.unpack(">II", png[16:24]), (1024, 1024))
                ico = (out / "actuarigo.ico").read_bytes()
                self.assertEqual([ico[6 + 16*i] or 256 for i in range(4)], [16, 32, 48, 256])
                frames[version] = {}
                for i, size in enumerate((16, 32, 48, 256)):
                    length, offset = struct.unpack_from("<II", ico, 6 + 16*i + 8)
                    frame = ico[offset:offset + length]
                    self.assertEqual(len(frame), length)
                    self.assertEqual(struct.unpack(">II", frame[16:24]), (size, size))
                    frames[version][size] = frame
                icns = (out / "actuarigo.icns").read_bytes()
                self.assertEqual(icns[:4], b"icns")
                self.assertEqual(struct.unpack(">I", icns[4:8])[0], len(icns))
                outputs[version] = (out / "actuarigo.svg").read_bytes(), png, ico, icns
            self.assertEqual(outputs["0.3.1"], outputs["0.3.2"])
            # The centered letter is shared only at 16. Check each larger
            # frame independently so a stale small subscript cannot hide.
            for size in (16, 32, 48, 256):
                self.assertEqual(len({f[size] for f in frames.values()}), 1 if size == 16 else 3)
            for resources in zip(*outputs.values()):
                self.assertEqual(len(set(resources)), 3)

    def test_digits_drawn(self):
        # Apple's sips leaves out a shape whose own transform is on the element
        # that <use> names, so look at the drawing and not only at the SVG.
        with tempfile.TemporaryDirectory() as work:
            for major, minor in ["01", "23", "45", "67", "89"]:
                out = Path(work) / (major + minor)
                subprocess.run(["tools/make_icons.sh", f"{major}.{minor}.0", out], check=True)
                png = (out / "actuarigo-1024.png").read_bytes()
                for digit, left in [(major, 586), (minor, 734)]:
                    with self.subTest(digit=digit):
                        self.assertGreater(ink(png, left, 642, left + 88, 760), 0.15)


if __name__ == "__main__":
    unittest.main()
