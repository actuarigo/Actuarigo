#!/bin/sh
# Builds a package of the desktop app, in the repository root:
#
#   tools/package_beta.sh windows 0.3.1          actuarigo-0.3.1-windows.zip (install Inkscape outside macOS)
#   tools/package_beta.sh mac 0.3.1              actuarigo-0.3.1-mac.zip (on a Mac with Apple's
#                                                command-line tools)
#
# The package (full scope; the closed beta's --beta mode, the old preneed example in the beta
# scope, is retired):
#
#   actuarigo-VERSION/
#     actuarigo.exe   Windows: the GUI in its own window, full scope
#     Actuarigo.app   Mac: the same, a universal program (Apple silicon and Intel)
#     README.txt      the starter model's read-me
#     BETA.txt        the note to testers (tools/beta/BETA.txt, its version and date filled in)
#     config/         the starter model (examples/starter/model/config/), its table paths
#                     rewritten to the tables/ beside it
#     tables/         the repository's tables
#     LICENSE, NOTICE, THIRD_PARTY_NOTICES.md
#                     the license and the notices, as committed (About names them)
#     audit/          the audit workbooks of six starter lines, with their README.txt
#                     (tools/audit/package_README.txt)
#
# The folder is the starter model (a model folder holds config/): a double click on actuarigo.exe,
# or on Actuarigo.app, opens the start screen (CL3: no model opens by itself), which finds
# config/projection.yaml beside the program and offers it as "Open the starter" (its README.txt's
# first line; launchFolderModel and isStarter in internal/gui/startscreen.go, launchDirs in
# cmd/actuarigo-gui). The row opens it on its one projection (config/projections/all_blocks.yaml).
#
# Before building, the script runs tools/starter/check_starter.sh and stops if it fails. Before
# zipping, it checks the packaged model: every path in config/ resolves inside the
# package (tools/starter/check_paths.py); the app's server (built for this machine, run from inside
# the folder with a HOME of the check's own) opens it with no file missing (GET /api/home: the
# model, its projection, its products and valuations; POST /api/check on the projection); and the
# projection runs with the command line from inside the folder, rejecting no record. Then it builds
# the audit workbooks with that command line, the package's own build, checks them and writes them
# recalculated into audit/ (tools/audit/check_workbooks.sh; their reference is this build's own
# output; tools/audit/README.md). The workbooks need Python 3 with openpyxl and pyyaml: the script
# stops at the start, with a plain message, if any is missing. LibreOffice checks and recalculates
# them; without it that is skipped with a message, unless AUDIT_REQUIRED=1 is set, which makes it a
# failure.
#
# Both programs are built as Wails builds a release, -tags desktop,production (production drops
# Wails' development features, such as the page inspector). actuarigo.exe is built with no cgo and
# carries the icon (tools/make_icons.sh VERSION), a version resource
# (product name Actuarigo, VERSION) and Wails' manifest, in a .syso that Wails' own CLI makes
# (wails3 generate syso, run with go run at go.mod's Wails version; nothing enters go.mod); the
# script reads the icon and version back from the exe (tools/beta/pe_resources.py). Actuarigo.app
# holds the program for both processors (lipo), the icon, tools/beta/Info.plist (com.actuarigo.app,
# VERSION) and only the ad-hoc signature (codesign -s -) Apple silicon needs to run it: no
# Developer ID, no notarization. Both target macOS 13 or later (Go's own minimum). On the Mac the
# script ends by unzipping the package and running the app's -smoke, which must open the window.
#
# Each program the script builds (actuarigo.exe, each half of Actuarigo.app, the command line and
# the server it checks the package with) must carry a clean version stamp: go version -m shows the
# commit it was built from (vcs.revision) and no local changes (vcs.modified=false), as Go records
# them from git status. A program without one saves no valuation results (internal/runner/
# lcfstore.go, reproducible), so the script stops, names the program and lists the uncommitted
# files, and makes no zip. Commit or remove them (a new file Go sees counts) and run it again. There
# is no way round the check.
#
# Run from the repository root.
set -eu

USAGE="usage: tools/package_beta.sh windows|mac VERSION"
if [ "${1:-}" = --beta ]; then
	echo "package_beta: --beta, the closed beta's package, is retired; the package holds the note to testers" >&2
	exit 2
fi
PLATFORM=${1:?$USAGE}
VERSION=${2:?$USAGE}
case "$PLATFORM" in
windows | mac) ;;
*) echo "$USAGE" >&2; exit 2 ;;
esac
if [ "$PLATFORM" = mac ] && { [ "$(uname -s)" != Darwin ] || ! xcode-select -p > /dev/null 2>&1; }; then
	echo "package_beta: the Mac package is built on a Mac with Apple's command-line tools (xcode-select --install)" >&2
	exit 1
fi
# NUMBER is VERSION's leading numbers (0.1.0 of 0.1.0-rc1): the form Info.plist's versions, the
# manifest's and Windows' fixed version fields take (@NUMBER@ in tools/beta/'s templates).
NUMBER=$(printf '%s' "$VERSION" | sed 's/[^0-9.].*//')
[ -n "$NUMBER" ] || { echo "package_beta: VERSION must start with a number (0.1.0)" >&2; exit 1; }
ROOT=$(pwd)
NAME="actuarigo-$VERSION"
SCOPE=""
SCOPE_WORDS="full scope"
ZIP="$NAME-$PLATFORM.zip"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/package_beta.XXXXXX")
SYSO="$ROOT/cmd/actuarigo-gui/rsrc_windows_amd64.syso"
GUI_PID=
trap 'if [ -n "$GUI_PID" ]; then kill "$GUI_PID" 2> /dev/null || true; fi; rm -rf "$WORK"; rm -f "$SYSO"' EXIT

# The audit workbooks are written with Python's openpyxl from the starter's YAML (pyyaml).
if ! command -v python3 > /dev/null 2>&1; then
	echo "package_beta: the package's audit workbooks need Python 3 (python3), which is not installed: no package made" >&2
	exit 1
fi
for module in openpyxl yaml; do
	if ! python3 -c "import $module" > /dev/null 2>&1; then
		package=$module
		[ "$module" = yaml ] && package=pyyaml
		echo "package_beta: the package's audit workbooks need the Python package $package (python3 -m pip install $package): no package made" >&2
		exit 1
	fi
done
echo "checking the starter model (tools/starter/check_starter.sh)"
"$ROOT/tools/starter/check_starter.sh" || {
	echo "package_beta: tools/starter/check_starter.sh failed: no package made" >&2
	exit 1
}

# stamped BINARY: BINARY records the commit it was built from and no local changes; else the script
# stops here, before any zip is made, and leaves none behind.
stamped() {
	if LC_ALL=C grep -aFq -e "$ROOT/" -e "$HOME/" "$1"; then
		echo "package_beta: local build path in $(basename "$1")" >&2
		exit 1
	fi
	info=$(go version -m "$1") || {
		echo "package_beta: go version -m cannot read $(basename "$1")" >&2
		rm -f "$ROOT/$ZIP"
		exit 1
	}
	revision=$(printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^vcs\.revision=/ { sub(/^vcs\.revision=/, "", $2); print $2 }')
	modified=$(printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^vcs\.modified=/ { sub(/^vcs\.modified=/, "", $2); print $2 }')
	if [ -z "$revision" ] || [ "$modified" != false ]; then
		if [ -z "$revision" ]; then
			echo "package_beta: $(basename "$1") records no commit, so it would save no results" >&2
		else
			echo "package_beta: $(basename "$1") was built with local changes, so it would save no results" >&2
		fi
		echo "package_beta: uncommitted files (git status --porcelain):" >&2
		git -C "$ROOT" status --porcelain >&2
		rm -f "$ROOT/$ZIP"
		exit 1
	fi
	echo "$(basename "$1"): commit $revision, no local changes"
}
"$ROOT/tools/make_icons.sh" "$VERSION" "$WORK/icons"
PKG="$WORK/$NAME"
mkdir -p "$PKG"
TAGS=desktop,production

if [ "$PLATFORM" = windows ]; then
	echo "building actuarigo.exe $VERSION ($SCOPE_WORDS, -tags $TAGS)"
	WAILS=$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)
	perl -pe "s/\@VERSION\@/$VERSION/g; s/\@NUMBER\@/$NUMBER/g" "$ROOT/tools/beta/version_info.json" > "$WORK/version_info.json"
	perl -pe "s/\@NUMBER\@/$NUMBER/g" "$ROOT/tools/beta/actuarigo.exe.manifest" > "$WORK/actuarigo.exe.manifest"
	# On Linux Wails' CLI is built without cgo: its cgo parts want GTK, which syso does not use.
	SYSO_CGO=$(go env CGO_ENABLED)
	[ "$(uname -s)" = Linux ] && SYSO_CGO=0
	CGO_ENABLED=$SYSO_CGO go run "github.com/wailsapp/wails/v3/cmd/wails3@$WAILS" generate syso -arch amd64 \
		-icon "$WORK/icons/actuarigo.ico" -manifest "$WORK/actuarigo.exe.manifest" \
		-info "$WORK/version_info.json" -out "$SYSO" > "$WORK/syso.log" 2>&1 || {
		cat "$WORK/syso.log" >&2
		echo "package_beta: wails3 generate syso failed" >&2
		exit 1
	}
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -tags "$TAGS" \
		-ldflags "-H=windowsgui -X main.version=$VERSION $SCOPE" \
		-o "$PKG/actuarigo.exe" ./cmd/actuarigo-gui
	rm -f "$SYSO"
	stamped "$PKG/actuarigo.exe"
	echo "reading the icon and version back from actuarigo.exe"
	python3 -I "$ROOT/tools/beta/pe_resources.py" "$PKG/actuarigo.exe" "$VERSION"
else
	echo "building Actuarigo.app $VERSION ($SCOPE_WORDS, -tags $TAGS, arm64 and amd64)"
	APP="$PKG/Actuarigo.app"
	mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
	for arch in arm64 amd64; do
		CGO_ENABLED=1 GOOS=darwin GOARCH=$arch MACOSX_DEPLOYMENT_TARGET=13.0 \
			CGO_CFLAGS=-mmacosx-version-min=13.0 CGO_LDFLAGS=-mmacosx-version-min=13.0 \
			go build -trimpath -tags "$TAGS" -ldflags "-X main.version=$VERSION $SCOPE" \
			-o "$WORK/Actuarigo-$arch" ./cmd/actuarigo-gui
		stamped "$WORK/Actuarigo-$arch"
	done
	lipo -create -output "$APP/Contents/MacOS/Actuarigo" "$WORK/Actuarigo-arm64" "$WORK/Actuarigo-amd64"
	cp "$WORK/icons/actuarigo.icns" "$APP/Contents/Resources/actuarigo.icns"
	perl -pe "s/\@NUMBER\@/$NUMBER/g" "$ROOT/tools/beta/Info.plist" > "$APP/Contents/Info.plist"
	plutil -lint -s "$APP/Contents/Info.plist"
	xattr -cr "$APP"
	codesign --force --sign - "$APP"
	codesign --verify --strict "$APP"
fi

git -C "$ROOT" archive --format=tar HEAD tables LICENSE NOTICE THIRD_PARTY_NOTICES.md | tar -x -C "$PKG"
for f in LICENSE NOTICE THIRD_PARTY_NOTICES.md; do
	[ -s "$PKG/$f" ] || { echo "package_beta: $f is not in the package" >&2; exit 1; }
done
go build -trimpath -o "$WORK/actuarigo-cli" ./cmd/actuarigo
stamped "$WORK/actuarigo-cli"
OUT="$WORK/check_output"

perl -pe "s/\@VERSION\@/$VERSION/g; s/\@DATE\@/$(date +%Y-%m-%d)/g" "$ROOT/tools/beta/BETA.txt" > "$PKG/BETA.txt"
[ -s "$PKG/BETA.txt" ] || { echo "package_beta: BETA.txt is not in the package" >&2; exit 1; }
# The model as committed (git archive: nothing a run left in the folder, such as closes, the
# result store or output, comes along).
git -C "$ROOT" archive --format=tar HEAD examples/starter/model | tar -x -C "$WORK"
mv "$WORK/examples/starter/model/config" "$PKG/config"
mv "$WORK/examples/starter/model/README.txt" "$PKG/README.txt"
# The model's paths into tables/ run from examples/starter/model/ in the repository, three
# folders deeper than the package's folder: each loses three ../ before tables/.
find "$PKG/config" -name '*.yaml' -exec perl -pi -e 's#((?:\.\./){4,})tables/#substr($1, 9) . "tables/"#ge' {} +
echo "checking every path in the packaged model resolves inside the package"
python3 -I "$ROOT/tools/starter/check_paths.py" "$PKG" "$PKG/tables" || {
	echo "package_beta: a path in the packaged model does not resolve inside the package" >&2
	exit 1
}

# The app started from inside the folder, as a first launch is, offers the packaged model on its
# start screen as "Open the starter", and that row opens it: its server built for this machine,
# with a HOME (and so preferences) of the check's own.
echo "checking the app opens the packaged model"
go build -trimpath -o "$WORK/actuarigo-server" ./cmd/actuarigo-gui
stamped "$WORK/actuarigo-server"
mkdir "$WORK/home"
touch "$WORK/opened"
(cd "$PKG" && HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/home/.config" APPDATA="$WORK/home" exec "$WORK/actuarigo-server" -no-browser > "$WORK/server.log" 2>&1) &
GUI_PID=$!
URL=
for _ in $(seq 1 100); do
	URL=$(sed -n 's/.*Actuarigo GUI at \(http[^ ]*\).*/\1/p' "$WORK/server.log" | head -1)
	[ -n "$URL" ] && break
	sleep 0.2
done
if [ -z "$URL" ]; then
	cat "$WORK/server.log" >&2
	echo "package_beta: the app's server did not start" >&2
	exit 1
fi
BASE=${URL%%/\?t=*}
TOKEN=${URL##*t=}
curl -sf -H "X-Token: $TOKEN" "$BASE/api/models/start" > "$WORK/start.json" || {
	echo "package_beta: GET /api/models/start failed" >&2
	exit 1
}
# The start screen: nothing open, the starter offered; the row's click is POST /api/models/open
# with its projection (shell.menuAction "open-recent").
OPEN=$(python3 -I - "$WORK/start.json" <<'PY'
import json, sys
st = json.load(open(sys.argv[1]))
rows = [r for r in st.get("start") or [] if r.get("starter")]
if len(rows) != 1 or rows[0].get("label") != "Open the starter" or rows[0].get("action") != "open-recent":
    print(f"FAIL the start screen's Start list offers no starter: {st.get('start')}", file=sys.stderr)
    sys.exit(1)
print(json.dumps({"path": rows[0]["projection"]}))
PY
) || {
	echo "package_beta: the start screen does not offer the packaged model as the starter" >&2
	exit 1
}
curl -sf -H "X-Token: $TOKEN" -H 'Content-Type: application/json' -d "$OPEN" "$BASE/api/models/open" > "$WORK/open.json" || {
	echo "package_beta: POST /api/models/open (Open the starter) failed" >&2
	exit 1
}
curl -sf -H "X-Token: $TOKEN" "$BASE/api/home" > "$WORK/home.json" || {
	echo "package_beta: GET /api/home failed" >&2
	exit 1
}
RUN=$(python3 -I - "$WORK/home.json" "$NAME" <<'PY'
import json, sys
home = json.load(open(sys.argv[1]))
fail = []
if home.get("no_model") or home.get("model") != sys.argv[2]:
    fail.append(f"the model open is {home.get('model')!r}, not the package's {sys.argv[2]!r}")
if home.get("error"):
    fail.append("Home says: " + home["error"])
projs = home.get("projections") or []
if [p["name"] for p in projs] != ["all_blocks"]:
    fail.append(f"projections {[p['name'] for p in projs]}, not ['all_blocks']")
for p in projs:
    if len(p.get("products") or []) != 8:
        fail.append(f"{p['name']}: {len(p.get('products') or [])} products, not 8")
    if p.get("warning") or p.get("sensitivities_error"):
        fail.append(f"{p['name']}: {p.get('warning') or p.get('sensitivities_error')}")
vals = home.get("valuations") or []
if sorted(v.get("name") for v in vals) != ["bermuda_ebs", "ifrs17", "us_stat"]:
    fail.append(f"valuations {[v.get('name') for v in vals]}, not bermuda_ebs, ifrs17 and us_stat")
for v in vals:
    if v.get("error") or v.get("file_error"):
        fail.append(f"valuation {v.get('name')}: {v.get('error') or 'a file it names cannot be read'}")
for f in fail:
    print("FAIL " + f, file=sys.stderr)
if fail:
    sys.exit(1)
print(projs[0]["run_file"])
PY
) || {
	echo "package_beta: the app does not open the packaged model as it should" >&2
	exit 1
}
CHECK=$(python3 -I -c 'import json, sys; print(json.dumps({"path": sys.argv[1]}))' "$RUN")
curl -sf -H "X-Token: $TOKEN" -H 'Content-Type: application/json' -d "$CHECK" "$BASE/api/check" > "$WORK/check.json" || {
	echo "package_beta: POST /api/check failed" >&2
	exit 1
}
python3 -I -c 'import json, sys; r = json.load(open(sys.argv[1])); sys.exit(0 if r.get("ok") else ("package_beta: the app'"'"'s Check of the projection: " + "; ".join(r.get("errors") or [])))' "$WORK/check.json"
kill "$GUI_PID" 2> /dev/null || true
wait "$GUI_PID" 2> /dev/null || true
GUI_PID=
# (The result store beside the model, config/store/, is the app's to write.)
if [ -n "$(find "$PKG/config" -mindepth 1 -path "$PKG/config/store" -prune -o -newer "$WORK/opened" -print)" ]; then
	find "$PKG/config" -mindepth 1 -path "$PKG/config/store" -prune -o -newer "$WORK/opened" -print >&2
	echo "package_beta: opening the model wrote into config/" >&2
	exit 1
fi

# The projection runs: the command line from inside the folder, on the projection's run file.
echo "checking the projection runs from inside the package"
(cd "$PKG" && "$WORK/actuarigo-cli" -run config/projections/all_blocks.yaml -out "$OUT" > "$WORK/check.log" 2>&1) || {
	cat "$WORK/check.log" >&2
	echo "package_beta: the packaged projection does not run" >&2
	exit 1
}
for report in "$OUT"/*/load_report.csv; do
	line=$(basename "$(dirname "$report")")
	if ! grep -q '^records,rejected,0$' "$report" || [ -s "$OUT/$line/rejected_records.csv" ]; then
		cat "$report" >&2
		echo "package_beta: the packaged run rejected records of $line" >&2
		exit 1
	fi
done
rm -rf "$PKG/output" "$PKG/config/store"

# The audit workbooks: built with this build's command line (their reference is its output),
# checked, and recalculated so they open with their values showing (tools/audit/).
echo "building and checking the audit workbooks (tools/audit/check_workbooks.sh)"
"$ROOT/tools/audit/check_workbooks.sh" --engine "$WORK/actuarigo-cli" --out "$PKG/audit" || {
	echo "package_beta: the audit workbooks did not build or check (tools/audit/check_workbooks.sh): no package made" >&2
	exit 1
}
perl -pe "s/\@VERSION\@/$VERSION/g" "$ROOT/tools/audit/package_README.txt" > "$PKG/audit/README.txt"

rm -f "$ROOT/$ZIP"
(cd "$WORK" && zip -qry "$ROOT/$ZIP" "$NAME")
echo "wrote $ZIP ($(du -k "$ROOT/$ZIP" | cut -f1) KB)"

if [ "$PLATFORM" = mac ]; then
	# The app as a tester unzips it: -smoke opens the window on the model beside the app, waits for
	# the page and quits. HOME is a folder of the check's own, so the app's preferences (the last
	# model opened) are not this machine's user's.
	echo "checking the unzipped Actuarigo.app opens its window (-smoke)"
	mkdir "$WORK/unzipped" "$WORK/smokehome"
	ditto -x -k "$ROOT/$ZIP" "$WORK/unzipped"
	codesign --verify --strict "$WORK/unzipped/$NAME/Actuarigo.app"
	if ! (cd / && HOME="$WORK/smokehome" "$WORK/unzipped/$NAME/Actuarigo.app/Contents/MacOS/Actuarigo" -smoke > "$WORK/smoke.log" 2>&1) ||
		! grep -qx window "$WORK/smoke.log"; then
		cat "$WORK/smoke.log" >&2
		echo "package_beta: the packaged Actuarigo.app did not open its window" >&2
		exit 1
	fi
	cat "$WORK/smoke.log"
fi
