#!/bin/sh
# Checks that this machine has every program a release needs, and names all that are missing at
# once: tools/release_gate.sh and the public export run it first, so a missing one stops them in
# the first minute and not when the package is built, hours later.
#
#   tools/release_tools.sh               # exit 0, or 1 with a line for each missing program
#   tools/release_tools.sh --copy-only   # only what the public export needs to copy and scan
#
# Run from the repository root. It installs nothing.
set -eu

MISSING=0
missing() { echo "release_tools: missing: $*" >&2; MISSING=1; }
need() { command -v "$1" > /dev/null 2>&1 || missing "$1 ($2)"; }

need git "the commit and its stamp"
if [ "${1:-}" = --copy-only ]; then
	need tar "the copy"
	need python3 "the copy and the scan"
	[ "$MISSING" -eq 0 ] || exit 1
	echo "release_tools: every program the copy needs is here"
	exit 0
fi
[ $# -eq 0 ] || { echo "usage: tools/release_tools.sh [--copy-only]" >&2; exit 2; }
need go "every build and test"
need zip "the package"
need unzip "reading the package back"
need perl "the package"
need curl "checking the packaged app"
if command -v go > /dev/null 2>&1; then
	cc=$(go env CC)
	# CC may carry flags: its first word is the program.
	command -v "${cc%% *}" > /dev/null 2>&1 || missing "a C compiler (${cc:-none set}; the race detector's tests)"
fi
if command -v python3 > /dev/null 2>&1; then
	for module in openpyxl yaml; do
		python3 -c "import $module" > /dev/null 2>&1 ||
			missing "the Python package $([ "$module" = yaml ] && echo pyyaml || echo "$module") (python3 -m pip install; the package's audit workbooks)"
	done
	found=$(python3 -I tools/check_requirements.py --installed .) ||
		missing "the check scripts' Python packages (python3 -m pip install -r check/requirements.txt): $found"
else
	missing "python3 (the check scripts and the package)"
fi

# The browser the page tests look for, in their order (chrome, internal/gui/e2e/e2e_test.go).
chrome=${CHROME_PATH:-}
if [ -z "$chrome" ]; then
	for name in chromium chromium-browser google-chrome google-chrome-stable; do
		if chrome=$(command -v "$name"); then break; fi
	done
fi
if [ -z "$chrome" ]; then
	for path in /opt/pw-browsers/chromium-*/chrome-linux/chrome; do
		if [ -x "$path" ]; then chrome=$path; break; fi
	done
fi
if [ -z "$chrome" ]; then
	missing "Chrome or Chromium (the browser tests; set CHROME_PATH)"
elif ! "$chrome" --version > /dev/null 2>&1; then
	missing "a working Chrome or Chromium: $chrome --version fails (the browser tests; set CHROME_PATH)"
fi

if [ "$(uname -s)" = Darwin ]; then
	xcode-select -p > /dev/null 2>&1 || missing "Apple's command-line tools (xcode-select --install; the Mac package)"
else
	need inkscape "the package's icons, drawn with Inkscape outside macOS"
fi

[ "$MISSING" -eq 0 ] || exit 1
echo "release_tools: every program a release needs is here"
