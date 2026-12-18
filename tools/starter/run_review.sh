#!/bin/sh
# SM3: the runs behind SM_review, on a scratch copy of the shipped starter.
#
#   tools/starter/run_review.sh CPUS LABEL [figures]
#
# CPUS is the taskset CPU list every run is pinned to (0,1 for two CPUs; 0-3 for four). LABEL
# names the results folder, tools/perf/starter/results/review/LABEL/ (gitignored). The model is
# copied from examples/starter/model/ to examples/starter/.check.review/ (gitignored; the same
# depth, so its paths to tables/ read the same) and run there; the committed folder is never
# written. The binary is built from a clean worktree of HEAD (a build with local changes runs with
# the result store off), or REVIEW_BIN if set (it must be a clean build).
#
# Every projection run names the starter projection's own file
# (config/projections/all_blocks.projection.yaml): a projection's dates are its own, never the model's.
#
# Runs, each measured by tools/perf/starter/measure.py (wall, CPU, peak memory) into
# measure.jsonl, each close's node times grouped by tools/perf/starter/summarize.py:
#   proj         every line of the projection file, as a plain projection run (the CLI, no
#                valuation): reserves only where a line names its own, financials on
#   ebs          the EBS valuation alone (period new, period run), cold (no closes, no store)
#   us           the US statutory valuation alone, cold
#   both         EBS then US statutory on one cold store
#   rerun        both again with nothing changed: the same two closes run again (period run)
#   rerun_new    and a new close of each on the warm store (closes removed, store kept)
# The last state's closes (after rerun_new) are kept under LABEL/closes/ for the review's figures.
# Then, unmeasured, the runs the review's sections 1-4 read (figures/, review_figures.py):
#   figures/proj/<line>/   the plain projection's aggregate_cashflows.csv and policy_summary.csv,
#                          and figures/proj/asset_cashflows.csv, proj.log
#   figures/nine/<k>/      bm_fia projected alone on the nine EBS scenarios (generator bma_sba, as
#                          check_myga_mva.sh builds them): its aggregate_cashflows.csv
# With "figures" as the third argument only these are run, into the LABEL folder as it is (its
# timings and closes kept).
set -eu
CPUS=${1:?usage: run_review.sh CPUS LABEL}
LABEL=${2:?usage: run_review.sh CPUS LABEL [figures]}
ONLY=${3:-}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
PERF=$ROOT/tools/perf/starter
R=$PERF/results/review/$LABEL
MODEL=$ROOT/examples/starter/.check.review
W=$MODEL/config
DATE=2025-12-31
if [ "$ONLY" = figures ]; then rm -rf "$R/figures" "$MODEL"; else rm -rf "$R" "$MODEL"; fi
mkdir -p "$R" "$PERF/results/bin"
BIN=${REVIEW_BIN:-$PERF/results/bin/actuarigo}
if [ -z "${REVIEW_BIN:-}" ]; then
	tree=$(mktemp -d)
	(cd "$ROOT" && git worktree add -q --detach "$tree" HEAD)
	(cd "$tree" && go build -o "$BIN" ./cmd/actuarigo)
	(cd "$ROOT" && git worktree remove --force "$tree")
fi
if go version -m "$BIN" | grep -q 'vcs.modified=true'; then
	echo "run_review.sh: $BIN was built with local changes: its result store is off" >&2
	exit 1
fi
cp -r "$ROOT/examples/starter/model" "$MODEL"
[ "$ONLY" = figures ] || {
	echo "date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
	echo "cpu: $(grep -m1 'model name' /proc/cpuinfo | cut -d: -f2- | sed 's/^ //')"
	echo "vcpus_visible: $(grep -c ^processor /proc/cpuinfo)"
	echo "cpus_pinned: $CPUS"
	echo "memory: $(grep MemTotal /proc/meminfo | awk '{print $2 " kB"}')"
	echo "os: $(. /etc/os-release && echo "$PRETTY_NAME") $(uname -r)"
	echo "go: $(go version)"
	echo "binary: $(go version -m "$BIN" | sed -n 's/.*vcs.revision=\(.......\).*/\1/p')"
} >"$R/machine.txt"

M="python3 $PERF/measure.py"
measure() {
	m_label=$1
	shift
	(cd "$W" && $M "$m_label" "$R/measure.jsonl" -- taskset -c "$CPUS" "$@")
}
keep() {
	k=$(echo "$1" | tr / _)
	c=$W/$2/closes/$DATE.tmp
	cp "$c/_runtime.yaml" "$R/$k.runtime.yaml" || true
	python3 "$PERF/summarize.py" "$c" "$R/$k.json" >"$R/$k.summary.txt" || true
}
cold() { rm -rf "$W/us/closes" "$W/bermuda/closes" "$W/store" "$W/output"; }
dir_of() { if [ "$1" = bermuda_ebs ]; then echo bermuda; else echo us; fi; }
close() {
	measure "$1.new" "$BIN" period new -model projection.yaml -valuation "$2" -date "$DATE"
	measure "$1" "$BIN" period run -model projection.yaml -valuation "$2" -date "$DATE"
	keep "$1" "$(dir_of "$2")"
}

figures() {
	F=$R/figures
	mkdir -p "$F/proj" "$F/nine"
	rm -rf "$W/output"
	(cd "$W" && "$BIN" -projection projections/all_blocks.projection.yaml -nonforfeiture none -financials financials.yaml -out output >"$F/proj/proj.log" 2>&1)
	cp "$W/output/asset_cashflows.csv" "$F/proj/"
	for d in "$W"/output/*/; do
		l=$(basename "$d")
		[ -f "$d/aggregate_cashflows.csv" ] || continue
		mkdir -p "$F/proj/$l"
		cp "$d/aggregate_cashflows.csv" "$d/policy_summary.csv" "$F/proj/$l/"
	done
	python3 - "$W" <<-'PY'
		import sys, yaml
		c = sys.argv[1]
		m = yaml.safe_load(open(f"{c}/bermuda/market.yaml"))
		rf = next(x for x in m["curves"] if x["name"] == "rf")
		with open(f"{c}/nine.config.yaml", "w") as f:
		    f.write("format_version: 2\ngenerator: bma_sba\nmonths: 540\n")
		    f.write(f"valuation_date: \"{m['valuation_date']}\"\n")
		    f.write("starting_curve:\n  values: {" + ", ".join(f"{k}: {v}" for k, v in rf["values"].items()) + "}\n")
		    f.write("output:\n  interest: scenarios/nine.yaml\n")
		p = open(f"{c}/projection.yaml").read()
		q = p.replace("scenarios: {interest: scenarios/interest_scenarios.yaml, run: 1}", "scenarios: {interest: scenarios/nine.yaml, run: 1-9}")
		assert q != p
		open(f"{c}/projection_nine.yaml", "w").write(q)
		# The projection's own dates, in its own file over the nine scenarios' copy of the model's file.
		o = open(f"{c}/projections/all_blocks.projection.yaml").read()
		r = o.replace("extends: ../projection.yaml\n", "extends: ../projection_nine.yaml\n")
		assert r != o
		open(f"{c}/projections/nine.projection.yaml", "w").write(r)
	PY
	(cd "$W" && "$BIN" generate -config nine.config.yaml >/dev/null &&
		"$BIN" -projection projections/nine.projection.yaml -lines bm_fia -nonforfeiture none -financials none -out out_nine >/dev/null)
	for k in 1 2 3 4 5 6 7 8 9; do
		mkdir -p "$F/nine/$k"
		cp "$W/out_nine/scenario_$k/bm_fia/aggregate_cashflows.csv" "$F/nine/$k/"
	done
}
if [ "$ONLY" = figures ]; then
	figures
	rm -rf "$MODEL"
	echo "done: $R/figures"
	exit 0
fi

cold
measure proj "$BIN" -projection projections/all_blocks.projection.yaml -nonforfeiture none -financials financials.yaml -out output
du -sb "$W/output" >"$R/proj.disk.txt"
cold
close ebs bermuda_ebs
cold
close us us_stat
cold
close both/ebs bermuda_ebs
close both/us us_stat
for v in bermuda_ebs us_stat; do
	measure "rerun/$v" "$BIN" period run -model projection.yaml -valuation "$v" -date "$DATE"
	keep "rerun/$v" "$(dir_of "$v")"
done
for v in bermuda_ebs us_stat; do
	rm -rf "$W/$(dir_of "$v")/closes"
	close "rerun_new/$v" "$v"
done
mkdir -p "$R/closes"
cp -r "$W/us/closes" "$R/closes/us"
cp -r "$W/bermuda/closes" "$R/closes/bermuda"
du -sb "$W/store" "$W/us/closes" "$W/bermuda/closes" >"$R/disk.txt"
figures
rm -rf "$MODEL"
echo "done: $R"
