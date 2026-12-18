#!/usr/bin/env python3
"""Reads a Windows program's icon and version resources back from the file (DW2b).

    python3 -I tools/beta/pe_resources.py actuarigo.exe [VERSION]

Prints the icon groups with their sizes and the version strings. Exits non-zero when the
program has no icon, when its version resource has no ProductName "Actuarigo", or, given
VERSION, when ProductVersion or FileVersion is not VERSION. tools/package_beta.sh runs it on
the exe it builds, which cannot be run on the Mac it is built on. Version checking also needs go tool nm.
"""
import struct
import subprocess
import sys

RT_GROUP_ICON, RT_VERSION = 14, 16


def fail(msg):
    print("pe_resources: " + msg, file=sys.stderr)
    sys.exit(1)


def resources(data, version=None):
    """{type id: {name id: [leaf bytes, ...]}} from the PE file's resource section."""
    if data[:2] != b"MZ":
        fail("not a Windows program (no MZ header)")
    pe = struct.unpack_from("<I", data, 0x3C)[0]
    if data[pe:pe + 4] != b"PE\0\0":
        fail("not a PE file")
    nsect, optsize = struct.unpack_from("<H", data, pe + 6)[0], struct.unpack_from("<H", data, pe + 20)[0]
    opt = pe + 24
    magic = struct.unpack_from("<H", data, opt)[0]
    dirs = opt + (96 if magic == 0x10B else 112)  # PE32 or PE32+
    rsrc_rva, rsrc_size = struct.unpack_from("<II", data, dirs + 2 * 8)
    if rsrc_rva == 0:
        fail("no resource section")
    sections = []
    for i in range(nsect):
        s = opt + optsize + 40 * i
        vsize, va, rawsize, rawptr = struct.unpack_from("<IIII", data, s + 8)
        sections.append((va, max(vsize, rawsize), rawptr))

    def offset(rva):
        for va, size, raw in sections:
            if va <= rva < va + size:
                return rva - va + raw
        fail("resource address %#x outside every section" % rva)

    if version is not None:
        # Trimmed Go builds omit linker flags. Inspect the linked Go string
        # itself, independently of the Windows version resource.
        if magic != 0x20B:
            fail("expected PE32+ for the desktop build")
        image = struct.unpack_from("<Q", data, opt + 24)[0]
        symbols = subprocess.check_output(["go", "tool", "nm", sys.argv[1]], text=True)
        addresses = [int(row[0], 16) for line in symbols.splitlines()
                     if len(row := line.split()) == 3 and row[2] == "main.version"]
        if len(addresses) != 1:
            fail("expected one main.version symbol")
        ptr, length = struct.unpack_from("<QQ", data, offset(addresses[0] - image))
        start = offset(ptr - image)
        if length != len(version.encode()) or data[start:start + length] != version.encode():
            fail("linked main.version does not match " + version)
        print("main.version: " + version)

    base = offset(rsrc_rva)

    def entries(off):
        named, ids = struct.unpack_from("<HH", data, base + off + 12)
        for i in range(named + ids):
            name, target = struct.unpack_from("<II", data, base + off + 16 + 8 * i)
            yield name & 0x7FFFFFFF if not name & 0x80000000 else "name@%#x" % (name & 0x7FFFFFFF), target

    out = {}
    for typ, t in entries(0):
        for name, n in entries(t & 0x7FFFFFFF):
            for _lang, leaf in entries(n & 0x7FFFFFFF):
                rva, size = struct.unpack_from("<II", data, base + (leaf & 0x7FFFFFFF))
                o = offset(rva)
                out.setdefault(typ, {}).setdefault(name, []).append(data[o:o + size])
    return out


def icon_groups(res):
    groups = {}
    for name, blobs in res.get(RT_GROUP_ICON, {}).items():
        b = blobs[0]
        _, _, count = struct.unpack_from("<HHH", b, 0)
        sizes = []
        for i in range(count):
            w, h = b[6 + 14 * i], b[7 + 14 * i]
            sizes.append("%dx%d" % (w or 256, h or 256))
        groups[name] = sizes
    return groups


def version_strings(blob):
    """The StringFileInfo strings and the fixed versions of a VS_VERSIONINFO."""
    strings = {}

    def node(off):
        length, vlen, vtype = struct.unpack_from("<HHH", blob, off)
        end = off + length
        k = off + 6
        key_end = k
        while blob[key_end:key_end + 2] != b"\0\0":
            key_end += 2
        key = blob[k:key_end].decode("utf-16-le")
        v = (key_end + 2 + 3) & ~3
        if key == "VS_VERSION_INFO" and vlen >= 52:
            fv = struct.unpack_from("<IIII", blob, v + 8)
            strings["(fixed file)"] = "%d.%d.%d.%d" % (fv[0] >> 16, fv[0] & 0xFFFF, fv[1] >> 16, fv[1] & 0xFFFF)
            strings["(fixed product)"] = "%d.%d.%d.%d" % (fv[2] >> 16, fv[2] & 0xFFFF, fv[3] >> 16, fv[3] & 0xFFFF)
        if vtype == 1 and vlen and key not in ("VS_VERSION_INFO",):
            val = blob[v:v + 2 * vlen].decode("utf-16-le").rstrip("\0")
            strings[key] = val
            child = end
        else:
            child = (v + (vlen if vtype == 0 else 2 * vlen) + 3) & ~3
        while child < end:
            nxt = node(child)
            child = (nxt + 3) & ~3
        return end

    node(0)
    return strings


def main():
    if len(sys.argv) not in (2, 3):
        fail("usage: pe_resources.py PROGRAM.exe [VERSION]")
    with open(sys.argv[1], "rb") as f:
        res = resources(f.read(), sys.argv[2] if len(sys.argv) == 3 else None)
    groups = icon_groups(res)
    for name, sizes in sorted(groups.items(), key=str):
        print("icon %s: %s" % (name, " ".join(sizes)))
    if not groups:
        fail("no icon")
    vers = res.get(RT_VERSION, {})
    if not vers:
        fail("no version resource")
    strings = version_strings(next(iter(vers.values()))[0])
    for k, v in strings.items():
        print("%s: %s" % (k, v))
    if strings.get("ProductName") != "Actuarigo":
        fail("ProductName is %r, not Actuarigo" % strings.get("ProductName"))
    if len(sys.argv) == 3:
        for k in ("ProductVersion", "FileVersion"):
            if strings.get(k) != sys.argv[2]:
                fail("%s is %r, not %s" % (k, strings.get(k), sys.argv[2]))


main()
