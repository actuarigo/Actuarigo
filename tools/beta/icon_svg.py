"""Set the two subscript fields in the icon's SVG without relying on system fonts."""
import re
import sys
import xml.etree.ElementTree as ET

SVG = "http://www.w3.org/2000/svg"
XLINK = "http://www.w3.org/1999/xlink"
ET.register_namespace("", SVG)
ET.register_namespace("xlink", XLINK)


def set_digits(root, field, number, x):
    group = root.find(f".//*[@id='{field}']")
    group.clear()
    group.set("id", field)
    # Each original digit occupies a 44 x 59 box. Fit longer numbers in the
    # same space so neither the angle nor the lettering needs to move.
    width = 50 * len(number) - 6
    group.set("transform", f"translate({x} 321) scale({44 / width:g} 1)")
    for i, digit in enumerate(number):
        ET.SubElement(group, f"{{{SVG}}}use", {
            f"{{{XLINK}}}href": "#digit" + digit, "x": str(50 * i),
        })


# Three columns by five rows, one bit per pixel. At the smallest sizes
# even a single stroke of the full-size serif artwork is under one pixel.
DIGITS = (
    (7, 5, 5, 5, 7), (2, 6, 2, 2, 7), (7, 1, 7, 4, 7),
    (7, 1, 7, 1, 7), (5, 5, 7, 1, 1), (7, 4, 7, 1, 7),
    (7, 4, 7, 5, 7), (7, 1, 1, 2, 2), (7, 5, 7, 5, 7),
    (7, 5, 7, 1, 7),
)


def small_icon(root, major, minor, body):
    ink = root.find("{*}g")
    ink.remove(ink.find("*[@id='major']"))
    ink.remove(ink.find("*[@id='minor']"))
    root.remove(root.find("{*}path"))  # full-size actuarial angle
    if body <= 16 or len(major + minor) > 2:
        # Center the double-dotted letter when the complete pair cannot fit.
        ink.set("transform", "translate(16 -38) scale(1.25)")
        root.find("{*}desc").text = "A double-dotted italic a on brand purple."
        return

    # Leave a clear gap between the letter's tail and the angle. Align
    # every stroke to the final body grid, including inside the Mac inset.
    ink.set("transform", "translate(-32 -24)")
    unit = body // 24
    x = round(body * 0.56)
    y = round(body * 0.68) - 2 * unit
    path = ["M0 -2h5v8h-1v-7h-4Z"]
    for offset, digit in [(0, major), (6, minor)]:
        for row, bits in enumerate(DIGITS[int(digit)]):
            for col in range(3):
                if bits & (4 >> col):
                    path.append(f"M{offset + col} {row}h1v1h-1Z")
    ET.SubElement(root, f"{{{SVG}}}path", {
        "fill": ink.get("fill"), "d": "".join(path),
        "transform": f"scale({512 / body}) translate({x} {y}) scale({unit})",
    })


def main(version, source, output, body=None):
    match = re.fullmatch(r"([0-9]+)\.([0-9]+)\.[0-9]+(?:[-+][0-9A-Za-z.+-]+)?", version)
    if not match:
        sys.exit("make_icons: expected MAJOR.MINOR.PATCH (for example 0.3.1)")
    major, minor = match.groups()
    tree = ET.parse(source)
    root = tree.getroot()
    root.find(f"{{{SVG}}}title").text = f"Actuarigo {major}.{minor} Annuity Due icon"
    root.find(f"{{{SVG}}}desc").text = (
        f"A double-dotted italic a with subscript {major}|{minor} on brand purple. "
        f"An actuarial angle encloses {major}, followed by {minor}."
    )
    set_digits(root, "major", major, 293)
    set_digits(root, "minor", minor, 367)
    if body:
        small_icon(root, major, minor, int(body))
    ET.indent(tree)
    tree.write(output, encoding="utf-8")


if __name__ == "__main__":
    main(*sys.argv[1:])
