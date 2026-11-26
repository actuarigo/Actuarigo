#!/bin/sh
# Check the shipped starter model (examples/starter/model/):
#
#   tools/starter/check_starter.sh
#
# 1. Every path in every YAML file of the model stays inside the model folder, or points into
#    the repository's tables/ folder, and names a file or folder that exists.
# 2. The committed files are what tools/starter/gen_starter.py writes: it regenerates the model
#    into a scratch folder beside it (same depth, so the paths to tables/ read the same) and
#    compares; and nothing in the model folder is left uncommitted. What a run writes into the
#    folder (closes, the result store, output; gitignored) is left out of the comparison.
# 3. No universal life record's account value is above its premiums paid since issue accumulated
#    at its credited rate (check_ul_funding.py, on config/inforce/us_ulsg.csv).
#
# Prints FAIL lines and exits 1 on any failure; prints "check_starter: ok" otherwise.
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
MODEL=$ROOT/examples/starter/model
fail=0

# 1. Paths.
python3 "$ROOT/tools/starter/check_paths.py" "$MODEL" "$ROOT/tables" || fail=1

# 2. The generated files.
tmp=$(mktemp -d "$ROOT/examples/starter/.check.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
python3 "$ROOT/tools/starter/gen_starter.py" --out "$tmp" >/dev/null
differ=$(diff -r -q -x closes -x store -x output "$MODEL" "$tmp" || true)
if [ -n "$differ" ]; then
	echo "$differ" | sed "s|$tmp|<generated>|; s|^|FAIL |"
	echo "FAIL examples/starter/model differs from what tools/starter/gen_starter.py writes"
	fail=1
fi
uncommitted=$(cd "$ROOT" && git status --porcelain -- examples/starter/model)
if [ -n "$uncommitted" ]; then
	echo "$uncommitted" | sed 's/^/FAIL not committed: /'
	fail=1
fi

# 3. Universal life's account values against their premiums.
python3 "$ROOT/tools/starter/check_ul_funding.py" "$MODEL/config/inforce/us_ulsg.csv" "$MODEL" || fail=1

if [ "$fail" -ne 0 ]; then
	exit 1
fi
echo "check_starter: ok"
