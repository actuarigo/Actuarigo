#!/bin/sh
# The timing guard of SPEC_7, for releases (not in go test: timing varies by machine). Runs
# BenchmarkPreneedBlock (projection/perf_bench_test.go) and fails when any sub-benchmark's ns per
# policy-month is more than 10% above its ceiling in testdata/perf/ceiling.txt. Then runs
# BenchmarkScenarioSolves (assets/solve_parallel_test.go) and fails unless a scenario set solved side by
# side under a bound of 4 takes at most 80% of its time one after another: a ratio of two figures
# from this run, so it has no ceiling to record. On one processor nothing runs side by side and
# the ratio is reported as not checked.
#
#   tools/perf_check.sh            # check against the ceilings, and the side-by-side ratio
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

# The asset solve's scenarios side by side: the best time of each bound over the runs. A
# benchmark's name ends in -N, the processors it ran on, unless it ran on one.
go test ./assets -run '^$' -bench '^BenchmarkScenarioSolves$' -benchtime 1x -count "$COUNT" >"$OUT"
awk '/^BenchmarkScenarioSolves\// {
	name = $1; procs = 1
	if (match(name, /-[0-9]+$/)) { procs = substr(name, RSTART + 1); name = substr(name, 1, RSTART - 1) }
	sub(/^.*workers=/, "", name)
	for (i = 2; i < NF; i++) if ($(i + 1) == "ns/op") v = $i
	if (!(name in b) || v < b[name]) b[name] = v
} END {
	if (!(1 in b) || !(4 in b)) { print "FAIL BenchmarkScenarioSolves: no figure for workers=1 and workers=4"; exit 1 }
	line = sprintf("BenchmarkScenarioSolves: bound 4 %.0f ms, one after another %.0f ms, %.0f%% of it", b[4] / 1e6, b[1] / 1e6, 100 * b[4] / b[1])
	if (procs < 2) { print "skip " line " (one processor: not checked)"; exit 0 }
	if (b[4] > 0.80 * b[1]) { print "FAIL " line ", more than 80%"; exit 1 }
	print "ok   " line " (at most 80%)"
}' "$OUT" || echo fail >>"$OUT.fail"

if [ -f "$OUT.fail" ]; then
	rm -f "$OUT.fail"
	status=1
fi
exit $status
