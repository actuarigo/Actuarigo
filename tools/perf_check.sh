#!/bin/sh
# The timing guard of SPEC_7, for releases (not in go test: timing varies by machine). Runs
# BenchmarkPreneedBlock (projection/perf_bench_test.go) and fails when any sub-benchmark's ns per
# policy-month is more than 10% above its ceiling in testdata/perf/ceiling.txt.
#
#   tools/perf_check.sh            # check against the ceilings
#   tools/perf_check.sh -record    # write this machine's figures as the ceilings
#
# The ceilings are the reference machine's: record them there, on an idle machine, and commit the
# file. Run from the repository root. Each figure is the best of COUNT runs (default 3).
set -eu

CEIL=testdata/perf/ceiling.txt
COUNT=${COUNT:-3}
OUT=$(mktemp)
trap 'rm -f "$OUT"' EXIT
go test ./projection -run '^$' -bench '^BenchmarkPreneedBlock$' -benchtime 1x -count "$COUNT" >"$OUT"

# name → best ns/policy-month over the runs
best=$(awk '/^BenchmarkPreneedBlock\// {
	name = $1; sub(/-[0-9]+$/, "", name)
	for (i = 2; i < NF; i++) if ($(i + 1) == "ns/policy-month") v = $i
	if (!(name in b) || v < b[name]) b[name] = v
} END { for (n in b) print n, b[n] }' "$OUT" | sort)

if [ "${1:-}" = "-record" ]; then
	{
		echo "# ns per policy-month ceilings for tools/perf_check.sh: BenchmarkPreneedBlock, best of $COUNT."
		echo "# Recorded $(date +%Y-%m-%d) on $(uname -sm), $(go version | cut -d' ' -f3)."
		echo "$best"
	} >"$CEIL"
	echo "recorded:"
	echo "$best"
	exit 0
fi

[ -f "$CEIL" ] || { echo "no $CEIL: record it with tools/perf_check.sh -record" >&2; exit 1; }
status=0
echo "$best" | while read -r name v; do
	c=$(awk -v n="$name" '$1 == n { print $2 }' "$CEIL")
	if [ -z "$c" ]; then
		echo "$name: $v ns/policy-month, no ceiling recorded"
		continue
	fi
	if awk -v v="$v" -v c="$c" 'BEGIN { exit !(v > 1.10 * c) }'; then
		echo "FAIL $name: $v ns/policy-month, more than 10% above the ceiling $c"
		echo fail >>"$OUT.fail"
	else
		echo "ok   $name: $v ns/policy-month (ceiling $c)"
	fi
done
if [ -f "$OUT.fail" ]; then
	rm -f "$OUT.fail"
	status=1
fi
exit $status
