# BM: starter sizing benchmark

How long Actuarigo takes to run a realistically sized starter model, and where the time goes.
The report is `BM_report`. Everything here is synthetic: no real company,
product or person.

## Files

- `tools/starter/gen_starter.py SIZE --out tools/perf/starter/work/SIZE --scenario-sets
  50,200,1000` (the generator of the shipped starter, `examples/starter/model/`, which is its
  full size) builds one size of the model (`tenth`, `third`, `full`) into `work/SIZE/`
  (gitignored), the model's files under `work/SIZE/config/`: the in-force files
  (`tools/gen_block.py` for preneed, `tools/gen_fda_block.py` for both deferred annuities, the
  rest generated there), 300 holdings a block (`--holdings-bm 1000` for the Bermuda blocks), and
  the stochastic GOES files at 50, 200 and 1,000 scenarios (the starter ships the 50 only). Every
  seed is fixed; its docstring lists them and the record counts. Its fixed files are the
  templates in `tools/starter/model/`. Valuation date 2025-12-31.
- `measure.py LABEL OUT.jsonl -- CMD...`: runs one command and appends its wall time, CPU time,
  cores used (CPU / wall), peak resident memory and bytes written (`wchar`) to `OUT.jsonl`.
- `summarise.py CLOSE_DIR [OUT.json]`: a close's node times (`_runtime.yaml`) grouped into the
  brief's steps, per block, and each solve's iterations, passes and coupled re-projections.
- `run_bench.sh SIZE [PARTS]`: every measurement of one size, into `results/SIZE/`.
- `report.py`: the report's tables from `results/`.
- `profile_test.go` (`-tags bench`): one close driven in-process, so `go test` writes the
  profiles.
- `profiles/`: the profiles the report cites (CPU, heap allocated and at the peak, block, mutex)
  of the full-size EBS and US statutory closes and of a 1,000-scenario US close at a tenth; the
  execution traces are left out (86 MB each: make them again with the command below).

`run_bench.sh` builds its binary from a clean worktree of `HEAD`: a build with local changes runs
with the result store off (the report's defect D2), so its reruns would reuse nothing. The 1,000-
holding Bermuda variant is the part `h1000` (`tools/starter/gen_starter.py --holdings-bm 1000`). The
stochastic reserve is measured at 50, 200 and 1,000 scenarios on the store a 50-scenario close leaves.

## Commands

From the repository root, on a quiet machine. Each run is pinned to two CPUs (`BM_CPUS`, default
`0,1`): the close's run graph and the engine take their worker count from the CPU affinity
(`runtime.NumCPU`), and the `period` command has no `-workers` flag.

```bash
tools/perf/starter/run_bench.sh tenth
```

```bash
tools/perf/starter/run_bench.sh third
```

```bash
tools/perf/starter/run_bench.sh full
```

```bash
tools/perf/starter/run_bench.sh full h1000
```

A full size in one command can pass two hours (its stochastic reserve at 1,000 scenarios takes 30
minutes); its parts can be run apart, as here:

```bash
tools/perf/starter/run_bench.sh full lines,ebs,us,both,rerun,change,one
```

```bash
tools/perf/starter/run_bench.sh full stochastic
```

```bash
python3 tools/perf/starter/report.py
```

A profile of one close (here the full-size EBS close):

```bash
python3 tools/starter/gen_starter.py full --out tools/perf/starter/work/full --scenario-sets 50,200,1000
```

```bash
mkdir -p tools/perf/starter/profiles/ebs_full && P=$PWD/tools/perf/starter/profiles/ebs_full && BM_MODEL=$PWD/tools/perf/starter/work/full/config/projection.yaml BM_VALUATION=bermuda_ebs BM_HEAP_PEAK=$P/heap_peak.out taskset -c 0,1 go test -tags bench ./tools/perf/starter -run TestProfileClose -count 1 -timeout 0 -v -cpuprofile $P/cpu.out -memprofile $P/mem.out -blockprofile $P/block.out -mutexprofile $P/mutex.out -trace $P/trace.out
```

```bash
go tool pprof -top -nodecount 40 tools/perf/starter/profiles/ebs_full/cpu.out
```

Manual steps, as `run_bench.sh` does them, for one close:

```bash
cd tools/perf/starter/work/full/config && taskset -c 0,1 ../../../results/bin/actuarigo period new -model projection.yaml -valuation bermuda_ebs -date 2025-12-31 && taskset -c 0,1 ../../../results/bin/actuarigo period run -model projection.yaml -valuation bermuda_ebs -date 2025-12-31
```
