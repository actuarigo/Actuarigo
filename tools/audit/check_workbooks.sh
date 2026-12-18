#!/bin/sh
# Builds and checks the starter model's audit workbooks, before a release and from the package script:
#
#   tools/audit/check_workbooks.sh                       build the engine, build and check every workbook
#   tools/audit/check_workbooks.sh --engine BIN --out DIR
#
# 1. Builds every workbook (tools/audit/build_workbook.py, the lines in its LINES) from the starter
#    model, with a fresh build of the engine (cmd/actuarigo; --engine: that build instead), into DIR
#    (default output/audit/, gitignored), recalculated so each opens with its values showing.
# 2. For each workbook and each sample record: selects the record, recalculates with LibreOffice and
#    requires the Check sheet's result to say it matches the engine and every compared column's
#    largest difference to be within the tolerance (tools/audit/check_workbook.py). It fails on a
#    formula error, a sheet missing or a compared column missing. This needs LibreOffice: with
#    AUDIT_REQUIRED=1 its absence is a failure; otherwise this step, the planted errors (4) and the
#    recalculation are skipped with a plain message, and the workbooks are written as built (a
#    spreadsheet program calculates them when it opens them).
# 3. For the lines that have one reading the starter's inputs (the deferred annuities), compares the
#    engine's detail for the sample records with the independent recomputation
#    (tools/audit/check_independent.py), so the three agree.
# 4. The planted errors: one assumption changed in a copy of each workbook; the check must fail.
#
# Needs Python 3 with openpyxl and pyyaml (tools/audit/README.md). Prints FAIL lines and exits 1 on
# any failure; prints "check_workbooks: ok" otherwise. Run from anywhere.
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
AUDIT=$ROOT/tools/audit
ENGINE=
OUT=$ROOT/output/audit
while [ $# -gt 0 ]; do
	case "$1" in
	--engine) ENGINE=$2; shift 2 ;;
	--out) OUT=$2; shift 2 ;;
	*) echo "usage: tools/audit/check_workbooks.sh [--engine BIN] [--out DIR]" >&2; exit 2 ;;
	esac
done

if ! command -v python3 > /dev/null 2>&1; then
	echo "FAIL the audit workbooks need Python 3 (python3), which is not installed" >&2
	exit 1
fi
for module in openpyxl yaml; do
	if ! python3 -c "import $module" > /dev/null 2>&1; then
		package=$module
		[ "$module" = yaml ] && package=pyyaml
		echo "FAIL the audit workbooks need the Python package $package (python3 -m pip install $package)" >&2
		exit 1
	fi
done

WORK=$(mktemp -d "${TMPDIR:-/tmp}/check_workbooks.XXXXXX")
trap 'rm -rf "$WORK"' EXIT
if [ -z "$ENGINE" ]; then
	echo "building the engine (cmd/actuarigo)"
	(cd "$ROOT" && go build -o "$WORK/actuarigo" ./cmd/actuarigo)
	ENGINE=$WORK/actuarigo
fi
case "$ENGINE" in /*) ;; *) ENGINE=$(pwd)/$ENGINE ;; esac
LINES=$(cd "$AUDIT" && python3 -c 'import build_workbook; print(" ".join(build_workbook.LINES))')
fail=0

# 1. Build.
mkdir -p "$WORK/built"
for line in $LINES; do
	python3 "$AUDIT/build_workbook.py" "$ROOT" "$line" "$WORK/built/$line.xlsx" --engine "$ENGINE" || {
		echo "FAIL $line: the workbook did not build"
		fail=1
	}
done

# 2. Check each sample record with LibreOffice.
SOFFICE=$(cd "$AUDIT" && python3 -c 'import check_workbook; print(check_workbook.find_soffice() or "")')
mkdir -p "$OUT"
if [ -z "$SOFFICE" ]; then
	if [ "${AUDIT_REQUIRED:-}" = 1 ]; then
		echo "FAIL LibreOffice (soffice) is not installed, and AUDIT_REQUIRED=1 needs it to check the workbooks"
		fail=1
	else
		echo "skipped: LibreOffice (soffice) is not installed, so the workbooks are not recalculated or checked"
		echo "skipped: install LibreOffice, or set AUDIT_REQUIRED=1 to make its absence a failure"
	fi
	for f in "$WORK"/built/*.xlsx; do cp "$f" "$OUT/"; done
else
	for line in $LINES; do
		[ -f "$WORK/built/$line.xlsx" ] || continue
		python3 "$AUDIT/check_workbook.py" "$WORK/built/$line.xlsx" --soffice "$SOFFICE" || fail=1
		python3 "$AUDIT/check_workbook.py" "$WORK/built/$line.xlsx" --soffice "$SOFFICE" --recalculated "$OUT" || {
			echo "FAIL $line: LibreOffice could not recalculate the workbook"
			fail=1
		}
	done
fi

# 3. The engine against the independent recomputation.
python3 "$AUDIT/check_independent.py" "$ROOT" "$ENGINE" || fail=1

# 4. The planted errors: the check must catch one changed assumption.
if [ -n "$SOFFICE" ]; then
	for plant in "us_fda Disc 1.2" "bm_myga PolicyFee 1.5" "us_preneed ImpRate 1.05" "us_wl Infl 1.5" \
		"us_term MortScalar 1.05" "bm_spia Maint 1.1" "us_ulsg CoiFemale 1.10" "bm_fia OptionSpread 2.0"; do
		set -- $plant
		[ -f "$WORK/built/$1.xlsx" ] || continue
		mkdir -p "$WORK/planted"
		python3 "$AUDIT/plant_error.py" "$WORK/built/$1.xlsx" "$WORK/planted/$1.xlsx" "$2" "$3"
		# caught only by a difference from the engine (not by anything else the check fails on)
		python3 "$AUDIT/check_workbook.py" "$WORK/planted/$1.xlsx" --soffice "$SOFFICE" --samples 1 > "$WORK/planted/$1.log" 2>&1 || true
		if grep -q 'above the tolerance' "$WORK/planted/$1.log" && ! grep '^FAIL' "$WORK/planted/$1.log" | grep -qv 'above the tolerance\|the Check sheet says'; then
			echo "planted error caught: $1 with its $2 x $3 differs from the engine ($(grep -c 'above the tolerance' "$WORK/planted/$1.log") columns)"
		else
			cat "$WORK/planted/$1.log"
			echo "FAIL $1: the check did not find the planted change to its $2 as a difference from the engine"
			fail=1
		fi
	done
fi

if [ "$fail" -ne 0 ]; then
	exit 1
fi
echo "check_workbooks: ok (workbooks in $OUT)"
