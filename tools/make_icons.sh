#!/bin/sh
# tools/make_icons.sh VERSION [OUTPUT_DIR] from the repository root.
# With no output directory, refresh the checked-in SVG and its renderings.
# Packaging always supplies a private directory. Each size is drawn directly
# from the versioned SVG. Use Apple's tools on macOS or Inkscape elsewhere.
set -eu
VERSION=${1:?usage: tools/make_icons.sh VERSION [OUTPUT_DIR]}
DIR=${2:-cmd/actuarigo-gui/icon}
WORK=$(mktemp -d "${TMPDIR:-/tmp}/make_icons.XXXXXX")
trap 'rm -rf "$WORK"' EXIT
SVG="$WORK/actuarigo.svg"
python3 -I tools/beta/icon_svg.py "$VERSION" cmd/actuarigo-gui/icon/actuarigo.svg "$SVG"

native=false
if [ "$(uname -s)" = Darwin ]; then
	native=true
elif ! command -v inkscape >/dev/null; then
	echo "make_icons: install Inkscape to render icons outside macOS" >&2
	exit 1
fi

# Choose the artwork by the number of pixels available inside the padding.
artwork() {
    SVG="$WORK/actuarigo.svg"
    if [ "$1" -le 52 ]; then
        SVG="$WORK/body-$1.svg"
        python3 -I tools/beta/icon_svg.py "$VERSION" "$WORK/actuarigo.svg" "$SVG" "$1"
    fi
}

# Inkscape can emit desktop initialization warnings on headless builders.
draw() {
	inkscape "$SVG" "$@" > "$WORK/inkscape.log" 2>&1 || {
		cat "$WORK/inkscape.log" >&2
		exit 1
	}
}

# render SIZE: the SVG drawn at SIZE by SIZE pixels, $WORK/SIZE.png.
render() {
	artwork "$1"
	if ! "$native"; then
		draw -w "$1" -o "$WORK/$1.png"
		return
	fi
	sips -s format png -z "$1" "$1" "$SVG" --out "$WORK/$1.png" > "$WORK/sips.log" 2>&1 || {
		cat "$WORK/sips.log" >&2
		echo "make_icons: sips could not draw $SVG at $1 pixels" >&2
		exit 1
	}
}
for size in 16 32 48 256 1024; do
	render "$size"
done

# mac SIZE: the SVG drawn at Apple's body size for a SIZE-pixel icon (824/1024 of it, rounded to
# an even number so the margin is equal on each side) and centered on a transparent SIZE by SIZE
# canvas, $WORK/mac-SIZE.png.
mac() {
	body=$((($1 * 824 + 1024) / 2048 * 2))
	artwork "$body"
	if ! "$native"; then
		# Give the padded canvas in the SVG's 512-unit coordinates.
		area=$(LC_ALL=C awk -v n="$1" -v b="$body" 'BEGIN {
			m = 256 * (n / b - 1)
			printf "%.8f:%.8f:%.8f:%.8f", -m, -m, 512+m, 512+m
		}')
		draw --export-area="$area" -w "$1" -o "$WORK/mac-$1.png"
		return
	fi
	sips -s format png -z "$body" "$body" "$SVG" --out "$WORK/body-$1.png" > "$WORK/sips.log" 2>&1 &&
		sips -p "$1" "$1" "$WORK/body-$1.png" --out "$WORK/mac-$1.png" > "$WORK/sips.log" 2>&1 || {
		cat "$WORK/sips.log" >&2
		echo "make_icons: sips could not draw the Mac icon at $1 pixels" >&2
		exit 1
	}
}

for size in 16 32 64 128 256 512 1024; do
	mac "$size"
done
if "$native"; then
	SET="$WORK/actuarigo.iconset"
	mkdir "$SET"
	for pt in 16 32 128 256 512; do
		cp "$WORK/mac-$pt.png" "$SET/icon_${pt}x${pt}.png"
		cp "$WORK/mac-$((pt * 2)).png" "$SET/icon_${pt}x${pt}@2x.png"
	done
	iconutil -c icns -o "$WORK/actuarigo.icns" "$SET"
else
	# Modern ICNS stores the 1x and 2x PNGs in length-prefixed chunks.
	python3 -I - "$WORK" <<'PYICNS'
from pathlib import Path
import struct, sys

work = Path(sys.argv[1])
def chunk(tag, data):
    return struct.pack(">4sI", tag, len(data) + 8) + data

sizes = [(b"icp4", 16), (b"ic11", 32), (b"icp5", 32), (b"ic12", 64),
         (b"ic07", 128), (b"ic13", 256), (b"ic08", 256), (b"ic14", 512),
         (b"ic09", 512), (b"ic10", 1024)]
data = b"".join(chunk(tag, (work / f"mac-{size}.png").read_bytes()) for tag, size in sizes)
(work / "actuarigo.icns").write_bytes(chunk(b"icns", data))
PYICNS
fi

# The Windows icon: an ICO header, one directory entry per size, then each PNG as it is.
python3 -I - "$WORK/actuarigo.ico" "$WORK/16.png" "$WORK/32.png" "$WORK/48.png" "$WORK/256.png" <<'PY'
import struct, sys
out, pngs = sys.argv[1], sys.argv[2:]
images = [open(p, "rb").read() for p in pngs]
head = struct.pack("<HHH", 0, 1, len(images))
offset = len(head) + 16 * len(images)
entries, data = b"", b""
for img in images:
    w, h = struct.unpack(">II", img[16:24])  # the PNG's IHDR
    entries += struct.pack("<BBBBHHII", w % 256, h % 256, 0, 0, 1, 32, len(img), offset + len(data))
    data += img
open(out, "wb").write(head + entries + data)
PY

mkdir -p "$DIR"
cp "$WORK/actuarigo.svg" "$WORK/actuarigo.icns" "$WORK/actuarigo.ico" "$DIR/"
cp "$WORK/1024.png" "$DIR/actuarigo-1024.png"
echo "wrote $DIR/actuarigo.icns, actuarigo.ico, actuarigo-1024.png"
