#!/bin/sh
# Renders the icon, cmd/actuarigo-gui/icon/actuarigo.svg (DW D3: the artwork is never
# redrawn or edited; these files are renderings of it), into the files the packages use, in the
# same folder:
#
#   actuarigo.icns       the Mac icon set, 16 to 1024 pixels (Actuarigo.app's icon), the artwork
#                        inset on Apple's icon grid (its square drawn at 824 of 1024 pixels,
#                        centered on a transparent canvas), so it sits at the size of other apps in
#                        the Dock; the artwork itself is drawn as it is
#   actuarigo.ico        the Windows icon, 16, 32, 48 and 256 pixels (actuarigo.exe's icon)
#   actuarigo-1024.png   1024 pixels
#
# Each size is drawn from the SVG at that size (not scaled down from a large one). Tools, all
# shipped with macOS or Apple's command-line tools:
#
#   sips       draws the SVG as a PNG at each size, and pads the Mac sizes with transparency
#   iconutil   packs the Mac sizes into the .icns
#   python3    packs the Windows sizes into the .ico (PNG entries, as Windows Vista and later read)
#
# The output is the same bytes on every run on the same macOS version (no dates or names in
# it); the committed files are this script's. Rerun it when the SVG changes and commit the result.
#
#   tools/make_icons.sh
#
# Run from the repository root.
set -eu

missing=""
for tool in sips iconutil python3; do
	command -v "$tool" > /dev/null 2>&1 || missing="$missing $tool"
done
if [ -n "$missing" ]; then
	echo "make_icons: missing tool(s):$missing (sips and iconutil ship with macOS; python3 with Apple's command-line tools: xcode-select --install)" >&2
	exit 1
fi

DIR=cmd/actuarigo-gui/icon
SVG="$DIR/actuarigo.svg"
[ -f "$SVG" ] || { echo "make_icons: $SVG not found (run from the repository root)" >&2; exit 1; }
WORK=$(mktemp -d "${TMPDIR:-/tmp}/make_icons.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

# render SIZE: the SVG drawn at SIZE by SIZE pixels, $WORK/SIZE.png.
render() {
	sips -s format png -z "$1" "$1" "$SVG" --out "$WORK/$1.png" > "$WORK/sips.log" 2>&1 || {
		cat "$WORK/sips.log" >&2
		echo "make_icons: sips could not draw $SVG at $1 pixels" >&2
		exit 1
	}
}
for size in 16 32 48 64 128 256 512 1024; do
	render "$size"
done

# mac SIZE: the SVG drawn at Apple's body size for a SIZE-pixel icon (824/1024 of it, rounded to
# an even number so the margin is equal on each side) and centered on a transparent SIZE by SIZE
# canvas, $WORK/mac-SIZE.png.
mac() {
	body=$((($1 * 824 + 1024) / 2048 * 2))
	sips -s format png -z "$body" "$body" "$SVG" --out "$WORK/body-$1.png" > "$WORK/sips.log" 2>&1 &&
		sips -p "$1" "$1" "$WORK/body-$1.png" --out "$WORK/mac-$1.png" > "$WORK/sips.log" 2>&1 || {
		cat "$WORK/sips.log" >&2
		echo "make_icons: sips could not draw the Mac icon at $1 pixels" >&2
		exit 1
	}
}

# The Mac icon set: each point size at 1x and 2x.
SET="$WORK/actuarigo.iconset"
mkdir "$SET"
for pt in 16 32 128 256 512; do
	mac "$pt"
	mac "$((pt * 2))"
	cp "$WORK/mac-$pt.png" "$SET/icon_${pt}x${pt}.png"
	cp "$WORK/mac-$((pt * 2)).png" "$SET/icon_${pt}x${pt}@2x.png"
done
iconutil -c icns -o "$WORK/actuarigo.icns" "$SET"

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

cp "$WORK/actuarigo.icns" "$WORK/actuarigo.ico" "$DIR/"
cp "$WORK/1024.png" "$DIR/actuarigo-1024.png"
echo "wrote $DIR/actuarigo.icns, actuarigo.ico, actuarigo-1024.png"
