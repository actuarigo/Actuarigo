# The starter model: build, check, run, review

The shipped starter is `examples/starter/model/` (model folder form: `config/projection.yaml` and
the model's files under `config/`). Every file in it is written by `gen_starter.py`; nothing is
edited by hand. Its review is `SM_review` (SM3); every figure
there is read from the runs below. Commands are from the repository root. Needs go, python3 and
PyYAML; Linux for the timings (`measure.py` reads `/proc`; `taskset`).

## Generate and check

```sh
python3 tools/starter/gen_starter.py          # rewrites examples/starter/model/ byte for byte
tools/starter/check_starter.sh                # paths stay in the model or tables/; committed = generated;
                                              # no UL account value above its premiums accumulated (check_ul_funding.py)
tools/starter/check_myga_mva.sh               # bm_myga's MVA differs in each of the nine EBS scenarios
```

The generator builds the command line (`go build`, `GOARCH=amd64`, so the figures are the same on
any machine) to write the Bermuda blocks' March files for the IFRS 17 valuation's second close
(`config/bermuda/ifrs17.yaml`, the model's valuation `ifrs17`): `config/inforce/bermuda_myga_2026-03-31.csv`,
`bermuda_fia_2026-03-31.csv` and `bermuda_spia_2026-03-31.csv`, each the December file rolled three
months by the starter's projection (`actuarigo -roll-months 3`; `roll_bermuda`), the payout
annuity's with a quarter's new issues (`spia_new_issues`) and its premium column headed
`modal_premium` (`Q1_HEADERS`, so the In-force file page matches it by header), the indexed
annuity's rolled format `config/inforce/indexed_annuity_layout_2026-03-31.yaml` and the payout
annuity's `config/inforce/payout_annuity_layout_2026-03-31.yaml`. So `check_starter.sh` needs go too.

## The runs (review section 5)

```sh
tools/starter/run_review.sh 0,1 cpu2          # two CPUs
tools/starter/run_review.sh 0-3 cpu4          # four CPUs (the review machine's all)
```

`run_review.sh` builds the CLI from a clean worktree of `HEAD` (a build with local changes runs with
the result store off, so a rerun would reuse nothing), copies the model to
`examples/starter/.check.review/` (gitignored, the same depth, so its paths to `tables/` read the
same) and, pinned to the CPUs given, runs and measures (`tools/perf/starter/measure.py`):

| Label | What | Command (in the copy's `config/`) |
|---|---|---|
| `proj` | every projection: all eight lines of the projection file, one plain run, financials on | `actuarigo -projection projection.yaml -nonforfeiture none -financials financials.yaml -out output` |
| `ebs` | the EBS valuation alone, cold | `actuarigo period new -model projection.yaml -valuation bermuda_ebs -date 2025-12-31`, then `period run` with the same flags |
| `us` | the US statutory valuation alone, cold | the same with `-valuation us_stat` |
| `both/ebs`, `both/us` | both, first run: EBS then US statutory on one cold store | as above, one after the other |
| `rerun/bermuda_ebs`, `rerun/us_stat` | both again, nothing changed: the same closes run again | `period run` again |
| `rerun_new/...` | a new close of each on the warm store (closes deleted, store kept) | `period new`, `period run` |

"Every projection" is the plain projection run (the CLI, no valuation) of the projection file's
eight lines: from the model folder, `actuarigo -nonforfeiture none -out output`
(`config/projection.yaml` and `config/financials.yaml` are the defaults). The two VM-20 lines
(us_ulsg, us_term) name no reserve method (their reserves are the valuation's); the three legacy
lines keep their own (`reserve_method: us_stat` with `statutory_basis`). The starter's one
projection, `config/projections/all_blocks.yaml` (SM4), is that run as a run file: every line,
`nonforfeiture: none`, the model's financials,
results to the model's `output/`; the GUI opens the starter on it, and
`actuarigo -run config/projections/all_blocks.yaml` from the model folder runs it.

Results go to `tools/perf/starter/results/review/<LABEL>/` (gitignored): `measure.jsonl` (one line a
command: `wall_s`, `cpu_s`, `peak_rss_bytes`), `<label>.log` (the command's output),
`<label>.summary.txt` and `.json` (`tools/perf/starter/summarize.py`: each close's node times per
step and block), `<label>.runtime.yaml` (the close's `_runtime.yaml`), `machine.txt`, and
`closes/us/`, `closes/bermuda/` (the last closes, `rerun_new`) for the figures below.

After the measured runs, `run_review.sh` makes (unmeasured) the two runs sections 1-4 read and
keeps what they read under `<LABEL>/figures/`: the plain projection's `aggregate_cashflows.csv` and
`policy_summary.csv` of each line, `asset_cashflows.csv` and its log (`figures/proj/`), and bm_fia
projected alone on the nine EBS scenarios, generated as `check_myga_mva.sh` generates them
(`figures/nine/<k>/`). Only these, into an existing results folder (its timings kept):

```sh
tools/starter/run_review.sh 0,1 cpu2 figures
```

## Every table of the review

```sh
python3 tools/starter/review_figures.py              # sections 1-4 from cpu2, then section 5
python3 tools/starter/review_figures.py cpu4         # sections 1-4 from the four-CPU run's results
python3 tools/starter/review_figures.py --timings-only
```

It reads the inputs from `examples/starter/model/config/`, the closes from `<LABEL>/closes/` and the
projections from `<LABEL>/figures/`; its docstring and functions say how each figure is made (the
asset durations, the hedge's present values, section 4's ranges in its `row` calls). The by-step
breakdown of a close is `<LABEL>/<label>.summary.txt` (`tools/perf/starter/summarize.py`). Section
6's lines are the closes' `requirements.yaml` (open, failed, not_needed, information),
`grep -l path_not_computed <LABEL>/closes/bermuda/2025-12-31.tmp/results/*.yaml` and the plain run's
`<LABEL>/proj.log`; the GUI's, `go run ./cmd/actuarigo-gui -no-browser` (with a scratch `HOME`),
then, with the printed token as the `X-Token` header, `POST /api/models/open {"path": "<a scratch
copy of the model>"}` and `GET /api/home`.
