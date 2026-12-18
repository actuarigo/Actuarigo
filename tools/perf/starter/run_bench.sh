#!/bin/sh
# BM starter sizing benchmark: every measurement of one size of the starter model.
#
#   tools/perf/starter/run_bench.sh SIZE [PARTS]
#
# SIZE is tenth, third or full (tools/starter/gen_starter.py builds it into work/SIZE, the
# model's files under work/SIZE/config/, with the 200 and 1,000 scenario sets too). PARTS
# (default: all) is a comma-separated list of: lines, ebs, us, both, rerun,
# change, stochastic, one, h1000. Results go to tools/perf/starter/results/SIZE/:
# measure.jsonl (one line per command: wall, CPU, peak memory, bytes written,
# from measure.py) and, for each close, <label>.json (its node times grouped by
# step, summarize.py) and <label>.runtime.yaml (the close's _runtime.yaml).
#
# Environment: BM_CPUS the CPUs every run is pinned to (default 0,1: this
# benchmark's machine is treated as 2 cores; the run graph's and the engine's
# worker counts follow the CPU affinity, runtime.NumCPU); BM_RUNS the repeats
# (default 3; the report takes the best); BM_BIN a prebuilt binary (default:
# built here, a plain go build: the release build).
set -eu
SIZE=${1:?usage: run_bench.sh tenth|third|full [PARTS]}
PARTS=${2:-lines,ebs,us,both,rerun,change,stochastic,one}
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
HERE=$ROOT/tools/perf/starter
R=$HERE/results/$SIZE
MODEL=$HERE/work/$SIZE
W=$MODEL/config
# The model's generator, shared with the shipped starter (examples/starter/model/), and its
# valuation date.
GEN=$ROOT/tools/starter/gen_starter.py
DATE=2025-12-31
CPUS=${BM_CPUS:-0,1}
RUNS=${BM_RUNS:-3}
mkdir -p "$R" "$HERE/results/bin"
BIN=${BM_BIN:-$HERE/results/bin/actuarigo}
if [ -z "${BM_BIN:-}" ]; then
	# From a clean worktree of HEAD: a build with local changes runs with the result store
	# off (internal/runner/lcfstore.go, reproducible), so nothing a close stores is reused.
	tree=$(mktemp -d)
	(cd "$ROOT" && git worktree add -q --detach "$tree" HEAD)
	(cd "$tree" && go build -o "$BIN" ./cmd/actuarigo)
	(cd "$ROOT" && git worktree remove --force "$tree")
fi
if go version -m "$BIN" | grep -q 'vcs.modified=true'; then
	echo "run_bench.sh: $BIN was built with local changes: its result store is off; build it from a clean tree" >&2
	exit 1
fi
has() { case ",$PARTS," in *",$1,"*) return 0 ;; esac; return 1; }
M="python3 $HERE/measure.py"
FIN=financials.yaml

# measure LABEL CPUS COMMAND...: one measured command, in the model folder.
# (POSIX sh has no local variables: each function's names are its own.)
measure() {
	m_label=$1 m_cpus=$2
	shift 2
	(cd "$W" && $M "$m_label" "$R/measure.jsonl" -- taskset -c "$m_cpus" "$@")
}

# cold VALUATION: remove the model's closes and its result store.
cold() { rm -rf "$W/us/closes" "$W/bermuda/closes" "$W/store"; }

# close LABEL VALUATION CPUS: a close of the valuation (period new, then run), measured,
# its node times kept.
close() {
	c_label=$1 c_val=$2 c_cpus=$3
	c_dir=us
	[ "$c_val" = bermuda_ebs ] && c_dir=bermuda
	measure "$c_label.new" "$c_cpus" "$BIN" period new -model projection.yaml -valuation "$c_val" -date "$DATE"
	measure "$c_label" "$c_cpus" "$BIN" period run -model projection.yaml -valuation "$c_val" -date "$DATE"
	keep "$c_label" "$c_dir"
}

# keep LABEL DIR: the close's node times and disk use, under the label with / as _.
keep() {
	k=$(echo "$1" | tr / _)
	c=$W/$2/closes/$DATE.tmp
	cp "$c/_runtime.yaml" "$R/$k.runtime.yaml" || true
	python3 "$HERE/summarize.py" "$c" "$R/$k.json" >"$R/$k.summary.txt" || true
	du -sb "$W/store" "$W/$2/closes" >"$R/$k.disk.txt" 2>/dev/null || true
}

# The size's model, always rebuilt from its seeds.
python3 "$GEN" "$SIZE" --out "$MODEL" --scenario-sets 50,200,1000 >"$R/model.txt"
cat "$R/model.txt"

# 0. The machine.
{
	echo "date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
	echo "cpu: $(grep -m1 'model name' /proc/cpuinfo | cut -d: -f2- | sed 's/^ //')"
	echo "vcpus_visible: $(grep -c ^processor /proc/cpuinfo)"
	echo "cpus_pinned: $CPUS"
	echo "memory: $(grep MemTotal /proc/meminfo | awk '{print $2 " kB"}')"
	echo "os: $(. /etc/os-release && echo "$PRETTY_NAME") $(uname -r)"
	echo "go: $(go version)"
	echo "goarch: $(go env GOARCH)"
	echo "commit: $(cd "$ROOT" && git rev-parse --short HEAD)"
} >"$R/machine.txt"

# 1. Reading and projecting each line, grouped and seriatim, best of RUNS; once on one worker.
if has lines; then
	for line in us_preneed us_wl us_fda us_ulsg us_term bm_myga bm_fia bm_spia; do
		fin=none
		[ "$line" = bm_myga ] && fin=$FIN
		for mode in grouped seriatim; do
			flag=""
			[ "$mode" = seriatim ] && flag=-seriatim
			i=1
			while [ $i -le "$RUNS" ]; do
				rm -rf "$W/out_lines"
				measure "lines/$line/$mode/$i" "$CPUS" "$BIN" -projection projection.yaml -lines "$line" -out out_lines \
					-nonforfeiture none -financials "$fin" $flag
				i=$((i + 1))
			done
			rm -rf "$W/out_lines"
			measure "lines/$line/$mode/one" 0 "$BIN" -projection projection.yaml -lines "$line" -out out_lines \
				-nonforfeiture none -financials "$fin" -workers 1 $flag
			du -sb "$W/out_lines" >"$R/lines_${line}_$mode.disk.txt"
		done
	done
	rm -rf "$W/out_lines"
fi

# 2-5, 7. Each valuation's first close, cold, best of RUNS (the stochastic reserve on the
# 50-scenario set, gen_starter.py's default).
if has ebs; then
	i=1
	while [ $i -le "$RUNS" ]; do
		cold
		close "ebs/cold/$i" bermuda_ebs "$CPUS"
		i=$((i + 1))
	done
fi
if has us; then
	i=1
	while [ $i -le "$RUNS" ]; do
		cold
		close "us/cold/$i" us_stat "$CPUS"
		i=$((i + 1))
	done
fi

# 7. Both, as a user would start them: EBS, then US statutory, on one cold store (once: each
# valuation's own best of RUNS is above).
if has both; then
	i=1
	while [ $i -le 1 ]; do
		cold
		close "both/$i/ebs" bermuda_ebs "$CPUS"
		close "both/$i/us" us_stat "$CPUS"
		i=$((i + 1))
	done
fi

# 6. The same run again with nothing changed: the same close run again; then a new close of the
# same inputs on the warm store. Then one assumption changed on one line, a new close on the
# warm store: EBS the payout annuity's maintenance expense, US statutory the whole life lapses.
if has rerun; then
	for pair in bermuda_ebs:bermuda us_stat:us; do
		val=${pair%%:*} dir=${pair#*:}
		cold
		close "rerun/$val/first" "$val" "$CPUS"
		measure "rerun/$val/same_close" "$CPUS" "$BIN" period run -model projection.yaml -valuation "$val" -date "$DATE"
		keep "rerun/$val/same_close" "$dir"
		rm -rf "$W/$dir/closes"
		close "rerun/$val/new_close" "$val" "$CPUS"
	done
fi
if has change; then
	mkdir -p "$W/changed"
	# A basis with its maintenance per policy raised (a change to one line): the
	# base's expense items, that item's rate replaced (a list over a base is
	# replaced whole).
	raise_maintenance() {
		python3 - "$W/assumptions/$1.yaml" "$2" "$3" <<-'PY'
			import sys, yaml
			base, rate, words = sys.argv[1], float(sys.argv[2]), sys.argv[3]
			items = (yaml.safe_load(open(base)).get("expenses") or {}).get("items") or []
			for it in items:
				if (it.get("counts_as") or "maintenance") == "maintenance" and (it.get("charged_on") or "per_policy") == "per_policy":
					it["rate"] = rate
					break
			else:
				items.append({"name": "Maintenance per policy", "counts_as": "maintenance", "charged_on": "per_policy", "rate": rate})
			print(f"# BM: the {words} basis with its maintenance expense raised (a change to one line).")
			print("format_version: 2")
			print(f"extends: ../assumptions/{base.rsplit('/', 1)[1]}")
			print(yaml.safe_dump({"expenses": {"items": items}}, sort_keys=False), end="")
		PY
	}
	raise_maintenance payout_annuity 60.00 "payout annuity" >"$W/changed/spia.yaml"
	raise_maintenance whole_life 90.00 "whole life" >"$W/changed/wl.yaml"
	for pair in bermuda_ebs:bermuda:bm_spia:spia us_stat:us:us_wl:wl; do
		val=$(echo "$pair" | cut -d: -f1) dir=$(echo "$pair" | cut -d: -f2)
		line=$(echo "$pair" | cut -d: -f3) file=$(echo "$pair" | cut -d: -f4)
		cold
		close "change/$val/first" "$val" "$CPUS"
		cp "$W/projection.yaml" "$W/projection.base.yaml"
		python3 - "$W/projection.yaml" "$line" "changed/$file.yaml" <<-'PY'
			import re, sys
			p, line, new = sys.argv[1:]
			s = open(p).read()
			s2 = re.sub(r"(- name: %s\n(?:    .*\n)*?    assumptions: )\S+" % line, r"\g<1>" + new, s, count=1)
			assert s2 != s, line
			open(p, "w").write(s2)
		PY
		rm -rf "$W/$dir/closes"
		close "change/$val/changed" "$val" "$CPUS"
		mv "$W/projection.base.yaml" "$W/projection.yaml"
	done
fi

# 5. The stochastic reserve at 50, 200 and 1,000 scenarios: each a new close on the store a
# first close (at 50) left. (At the tenth, cold closes at 200 took the same time as these: a
# solve's result is never stored, so the store saves only the liability projections, and the
# stochastic reserve's own runs are computed again either way.)
if has stochastic; then
	cold
	close "stoch/warm/50" us_stat "$CPUS"
	for n in 200 1000; do
		cp "$W/us/market_n$n.yaml" "$W/us/market.yaml"
		rm -rf "$W/us/closes"
		close "stoch/warm/$n" us_stat "$CPUS"
	done
	cp "$W/us/market_n50.yaml" "$W/us/market.yaml"
fi

# One worker: each close once on one CPU (the run graph and the engine take one worker each).
if has one; then
	cold
	close "one/ebs" bermuda_ebs 0
	cold
	close "one/us" us_stat 0
fi

# Bermuda with 1,000 holdings a block.
if has h1000; then
	python3 "$GEN" "$SIZE" --out "$MODEL" --scenario-sets 50,200,1000 --holdings-bm 1000 >/dev/null
	i=1
	while [ $i -le "$RUNS" ]; do
		cold
		close "h1000/ebs/$i" bermuda_ebs "$CPUS"
		i=$((i + 1))
	done
	cold
	close "h1000/one" bermuda_ebs 0
	python3 "$GEN" "$SIZE" --out "$MODEL" --scenario-sets 50,200,1000 >/dev/null
fi
echo "done: $R"
