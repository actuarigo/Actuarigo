#!/bin/sh
# The release gate (CL2b, P17 to P20): says whether this commit can be released as VERSION, and
# leaves a record of what it checked in release/VERSION/GATE.txt.
#
#   tools/release_gate.sh 0.2.0                          # no comparison with an earlier release
#   tools/release_gate.sh 0.2.1 -base release/0.2.0/outputs
#
# Before the steps, tools/release_tools.sh: a machine that lacks a program a later step needs (Chrome,
# Inkscape off macOS, zip, the Python packages) is refused at once, and nothing is written.
#
# The steps, in order; it stops at the first failure, and no step can be skipped:
#   1. the tree is clean (git status --porcelain is empty); the commit is recorded
#   2. tools/pre_merge.sh --full (hours on four CPUs: run the gate detached from a session that limits
#      a command's time)
#   3. GOARCH=amd64 tools/run_outputs.sh release/VERSION/outputs: every shipped line runs and every
#      check script passes (P18)
#   4. with -base DIR (the outputs kept by the last release's gate): tools/compare_outputs.sh DIR
#      against this run's outputs; differences in results are listed with their size
#      (tools/max_reldiff.py) and do not fail the gate: each was a PR's to explain
#   5. tools/perf_check.sh
#   6. tools/starter/check_starter.sh
#   7. the packages: tools/package_beta.sh windows VERSION, and mac on a Mac (elsewhere the Mac
#      package is not built and the report says so in its first lines: a release needs a report
#      from a Mac); each zip is moved into release/VERSION/
#   8. the stamp: each packaged program that runs on this machine prints, for -version, the stamp
#      for VERSION and this commit, with no +modified; one that does not run here (actuarigo.exe
#      off Windows) records that stamp's parts in its build information (go version -m: the
#      commit, no local changes) and checks the linked version and PE resources. The package holds no command line, so
#      a command line built here from this commit as the packages are built (-X main.version=
#      VERSION) runs the packaged starter model from inside the unzipped package and must write
#      the stamp into every run_manifest.yaml.
#
# The report, release/VERSION/GATE.txt: the stamp, the date, the platform and Go version, each
# step with pass or fail and its time, the check scripts' count, the differences from the
# baseline, the packages with their SHA-256, and where the outputs were kept for the next
# release's -base. Its last line is "release gate: all clear for VERSION" or "release gate:
# FAILED at <step>", and the exit status agrees (0, or 1). Each step's full output is kept in
# release/VERSION/logs/. release/ is gitignored; a VERSION that has a release/VERSION/ folder
# already is refused (move or remove it first).
#
# Run this gate locally. It does not tag, push, publish, upload or record a performance ceiling.
set -eu

USAGE="usage: tools/release_gate.sh VERSION [-base DIR]"
VERSION=${1:-}
case "$VERSION" in
*/* | *..*) echo "$USAGE (VERSION names release/VERSION/: no / and no ..)" >&2; exit 2 ;;
[0-9]*) shift ;;
*) echo "$USAGE (VERSION starts with a digit: 0.2.0)" >&2; exit 2 ;;
esac
BASE=
while [ $# -gt 0 ]; do
	case "$1" in
	-base)
		[ $# -ge 2 ] || { echo "$USAGE" >&2; exit 2; }
		BASE=$2; shift 2 ;;
	*) echo "$USAGE" >&2; exit 2 ;;
	esac
done
if [ -n "$BASE" ]; then
	[ -d "$BASE" ] || { echo "release_gate: -base $BASE is not a folder" >&2; exit 2; }
	BASE=$(cd "$BASE" && pwd)
fi

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
REL="$ROOT/release/$VERSION"
if [ -e "$REL" ]; then
	echo "release_gate: $REL exists from an earlier run of the gate: move or remove it first" >&2
	exit 2
fi
tools/release_tools.sh || {
	echo "release_gate: install what is missing (above), then run the gate again; nothing was checked" >&2
	exit 2
}
mkdir -p "$REL/logs"
OUTS="$REL/outputs"
REPORT="$REL/GATE.txt"
STEPS="$REL/logs/.steps"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/release_gate.XXXXXX")
: >"$STEPS"

COMMIT=$(git rev-parse HEAD)
SHORT=$(printf '%s' "$COMMIT" | cut -c1-12)
# The stamp a build of this tree carries (buildstamp; +modified for a tree with local changes,
# which step 1 refuses).
STAMP="actuarigo $VERSION (rev $SHORT)"
if [ -n "$(git status --porcelain)" ]; then STAMP="actuarigo $VERSION (rev $SHORT+modified)"; fi
OS=$(uname -s)

if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | cut -d' ' -f1; }
else
	sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
fi
elapsed() { s=$(($(date +%s) - $1)); printf '%dm %02ds' $((s / 60)) $((s % 60)); }
note() { printf '%s\n' "$*" >>"$STEPS"; }

CURRENT="the start"
DONE=false
# The report, written however the script ends: the last line and the exit status agree.
finish() {
	code=$?
	trap - EXIT INT TERM HUP
	rm -rf "$WORK"
	{
		echo "release gate for $VERSION"
		echo "stamp:    $STAMP"
		echo "commit:   $COMMIT"
		echo "date:     $(date '+%Y-%m-%d %H:%M:%S %Z')"
		echo "machine:  $(uname -sm), $(go version 2>/dev/null | cut -d' ' -f3-)"
		if [ "$OS" != Darwin ]; then
			echo "Mac package: not built on this machine ($OS): a release needs a report from a Mac."
		fi
		if [ -n "$BASE" ]; then echo "baseline: $BASE"; else echo "baseline: none given (-base): no comparison made"; fi
		echo
		cat "$STEPS"
		echo
		if [ -d "$OUTS" ]; then echo "outputs kept for the next release's -base: $OUTS"; fi
		echo "each step's output: $REL/logs/"
		if "$DONE" && [ "$code" -eq 0 ]; then
			echo "release gate: all clear for $VERSION"
		else
			echo "release gate: FAILED at $CURRENT"
		fi
	} >"$REPORT"
	rm -f "$STEPS"
	echo
	echo "==== $REPORT"
	cat "$REPORT"
	if "$DONE" && [ "$code" -eq 0 ]; then exit 0; fi
	exit 1
}
trap finish EXIT
trap 'exit 1' INT TERM HUP

# checks N LOG: after step 3, passed or failed, the check scripts' count in the report.
checks() {
	if [ "$1" = 3 ]; then note "   check scripts: $(sed -n 's/^check scripts: //p' "$2" | tail -1)"; fi
}

# step N NAME COMMAND...: runs COMMAND with its output on the terminal and in logs/N.log, and
# records its result and time. A failure stops the gate there.
step() {
	n=$1; name=$2; shift 2
	CURRENT="step $n ($name)"
	log="$REL/logs/$n.log"
	echo
	echo "==== step $n: $name"
	start=$(date +%s)
	{ if "$@"; then st=0; else st=$?; fi; echo "$st" >"$WORK/status"; } 2>&1 | tee "$log"
	st=$(cat "$WORK/status")
	if [ "$st" -eq 0 ]; then
		echo "---- step $n: pass ($(elapsed "$start"))"
		note "$n. $name: pass, $(elapsed "$start")"
		checks "$n" "$log"
	else
		echo "---- step $n: FAILED, exit status $st ($(elapsed "$start")); see $log"
		note "$n. $name: FAILED (exit status $st), $(elapsed "$start"); see logs/$n.log"
		if [ -f "$WORK/changed" ]; then cat "$WORK/changed" >>"$STEPS"; fi
		checks "$n" "$log"
		exit 1
	fi
}

# 1. The tree.
clean_tree() {
	changed=$(git status --porcelain)
	if [ -n "$changed" ]; then
		echo "the tree has local changes (git status --porcelain):"
		printf '%s\n' "$changed"
		printf '%s\n' "$changed" | sed 's/^/   changed: /' >>"$WORK/changed"
		return 1
	fi
	echo "clean at $COMMIT"
}

# 3. The outputs and the check scripts.
outputs() {
	GOARCH=amd64 tools/run_outputs.sh "$OUTS"
}

# 4. The comparison with the last release's outputs.
compare() {
	if [ -z "$BASE" ]; then
		echo "no -base given: no comparison made"
		return 0
	fi
	st=0
	tools/compare_outputs.sh "$BASE" "$OUTS" >"$WORK/compare.txt" || st=$?
	cat "$WORK/compare.txt"
	case $st in
	0) ;;
	1)
		echo "sizes (tools/max_reldiff.py):"
		python3 tools/max_reldiff.py "$BASE" "$OUTS" >"$WORK/reldiff.txt" || return 1
		cat "$WORK/reldiff.txt" ;;
	*) return "$st" ;;
	esac
}

# 7. The packages.
packages() {
	tools/package_beta.sh windows "$VERSION" || return 1
	mv "actuarigo-$VERSION-windows.zip" "$REL/" || return 1
	if [ "$OS" = Darwin ]; then
		tools/package_beta.sh mac "$VERSION" || return 1
		mv "actuarigo-$VERSION-mac.zip" "$REL/" || return 1
	else
		echo "the Mac package is built on a Mac: not built on this machine ($OS)"
	fi
}

# 8. The stamp in the packaged programs, and in a run of the packaged starter model.
printed() { # LABEL PROGRAM: PROGRAM -version prints the stamp
	got=$("$2" -version) || { echo "FAIL $1: -version exited non-zero"; return 1; }
	if [ "$got" != "$STAMP" ]; then
		echo "FAIL $1 -version prints \"$got\", not \"$STAMP\""
		return 1
	fi
	echo "ok   $1 -version: $got"
}
recorded() { # LABEL PROGRAM: PROGRAM's build information records the stamp's parts
	info=$(go version -m "$2") || { echo "FAIL $1: go version -m cannot read it"; return 1; }
	rev=$(printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^vcs\.revision=/ { sub(/^vcs\.revision=/, "", $2); print $2 }')
	mod=$(printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^vcs\.modified=/ { sub(/^vcs\.modified=/, "", $2); print $2 }')
	if [ "$rev" != "$COMMIT" ] || [ "$mod" != false ]; then
		echo "FAIL $1: expected clean commit $COMMIT, found $rev (modified=$mod)"
		return 1
	fi
	python3 -I tools/beta/pe_resources.py "$2" "$VERSION" || return 1
	echo "ok   $1: checked commit $SHORT, clean build, linked version and PE resources ($VERSION)"
}
stamps() {
	mkdir "$WORK/win" || return 1
	unzip -q "$REL/actuarigo-$VERSION-windows.zip" -d "$WORK/win" || return 1
	PKG="$WORK/win/actuarigo-$VERSION"
	case "$OS" in
	MINGW* | MSYS* | CYGWIN*) printed actuarigo.exe "$PKG/actuarigo.exe" || return 1 ;;
	*) recorded actuarigo.exe "$PKG/actuarigo.exe" || return 1 ;;
	esac
	if [ "$OS" = Darwin ]; then
		mkdir "$WORK/mac" || return 1
		ditto -x -k "$REL/actuarigo-$VERSION-mac.zip" "$WORK/mac" || return 1
		printed Actuarigo.app "$WORK/mac/actuarigo-$VERSION/Actuarigo.app/Contents/MacOS/Actuarigo" || return 1
	fi
	echo "building the command line for this machine as the packages are built (-X main.version=$VERSION)"
	go build -trimpath -ldflags "-X main.version=$VERSION" -o "$WORK/actuarigo-cli" ./cmd/actuarigo || return 1
	printed "the command line" "$WORK/actuarigo-cli" || return 1
	echo "running the packaged starter model (config/projections/all_blocks.yaml) from inside the package"
	(cd "$PKG" && "$WORK/actuarigo-cli" -run config/projections/all_blocks.yaml -out "$WORK/starter_out" >"$WORK/starter.log" 2>&1) || {
		cat "$WORK/starter.log"
		echo "FAIL the packaged starter model does not run"
		return 1
	}
	manifests=$(find "$WORK/starter_out" -name run_manifest.yaml)
	[ -n "$manifests" ] || { echo "FAIL the starter's run wrote no run_manifest.yaml"; return 1; }
	for m in $manifests; do
		got=$(sed -n 's/^program: //p' "$m" | sed 's/^"\(.*\)"$/\1/')
		if [ "$got" != "$STAMP" ]; then
			echo "FAIL ${m#"$WORK/starter_out/"}: program \"$got\", not \"$STAMP\""
			return 1
		fi
	done
	echo "ok   the starter's run: program: $STAMP in $(printf '%s\n' "$manifests" | wc -l | tr -d ' ') run_manifest.yaml"
}

step 1 "the tree is clean" clean_tree
step 2 "tools/pre_merge.sh --full" tools/pre_merge.sh --full
step 3 "every shipped line and every check script (GOARCH=amd64 tools/run_outputs.sh)" outputs
step 4 "comparison with the last release's outputs" compare
if [ -z "$BASE" ]; then
	note "   no comparison made: no -base given"
else
	{ grep -E '^(differs:|only in|no differences)|differ in ' "$WORK/compare.txt" || true; } | sed 's/^/   /' >>"$STEPS"
	if [ -f "$WORK/reldiff.txt" ]; then sed 's/^/   size: /' "$WORK/reldiff.txt" >>"$STEPS"; fi
fi
step 5 "tools/perf_check.sh" tools/perf_check.sh
step 6 "tools/starter/check_starter.sh" tools/starter/check_starter.sh
step 7 "the packages (tools/package_beta.sh)" packages
for z in "$REL"/actuarigo-"$VERSION"-*.zip; do
	if [ -f "$z" ]; then note "   $(basename "$z"): sha256 $(sha256 "$z")"; fi
done
if [ "$OS" != Darwin ]; then note "   actuarigo-$VERSION-mac.zip: not built ($OS is not a Mac)"; fi
step 8 "the stamp in the packaged programs and the packaged starter's run" stamps
{ grep '^ok ' "$REL/logs/8.log" || true; } | sed 's/^ok   /   /' >>"$STEPS"
CURRENT="the end"
DONE=true
