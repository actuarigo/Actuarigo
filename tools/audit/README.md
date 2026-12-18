# The audit workbooks

An audit workbook is an Excel file that follows one record of a starter line (`examples/starter/model/`)
through the projection, month by month, in live formulas, and shows that it agrees with the engine. There is
one for each of the eight starter lines: `us_fda`, `bm_myga` (deferred annuities), `us_preneed`, `us_wl`,
`us_term` (traditional life), `bm_spia` (payout annuity), `us_ulsg` (universal life with a secondary
guarantee), and `bm_fia` (fixed indexed annuity).

| Sheet | Holds |
|---|---|
| Read me | What it is, how to use it, what it covers and does not, the conventions, the sources |
| Policy | A yellow cell that selects a sample record; the record's fields; results at the valuation date |
| Projection | One row a month, every step a column, all formulas |
| Check | Workbook less the engine for each compared column and month; one result cell |
| Inforce | About ten sample records of the line, and what each was chosen to cover |
| Assumptions, Scenario, Mortality | The inputs, in blue, read from the starter's own files (Scenario on the deferred annuities, universal life, and fixed indexed annuity) |
| From the engine | Whole life only: the nonforfeiture cash values and adjusted premium, which the workbook takes as inputs |
| Reference | The engine's own monthly figures for each sample record, as numbers |

The Reference sheet is the engine's per-policy detail (`-detail ID`) from a run of the engine on the starter
line: a scratch copy of the model beside it (`examples/starter/.audit.*`, gitignored), with the in-force file
cut to the sample records and every record projected on its own. Where a workbook compares a reserve,
it compares the projection's present value of future cash flows, not a statutory or scenario-based reserve.
The fixed indexed annuity workbook does not compare reserves. Rebuild a workbook after changing the engine
or starter model.

## Commands

From the repository root:

```sh
tools/audit/check_workbooks.sh                    # build the engine, then build and check every workbook
AUDIT_REQUIRED=1 tools/audit/check_workbooks.sh   # the same, failing if LibreOffice is not installed (release)
python3 tools/audit/build_workbook.py . us_wl out.xlsx [--engine BIN]   # one workbook
python3 tools/audit/check_workbook.py out.xlsx    # check one: every sample record against the engine
python3 tools/audit/check_independent.py . BIN    # the engine against the independent recomputation
```

`check_workbooks.sh` writes the workbooks, recalculated so they open with their values showing, to
`output/audit/` (gitignored; `--out DIR` elsewhere). It fails if any sample record of any workbook differs
from the engine by more than the tolerance on its Check sheet (0.00001), if a workbook has a formula error or
a sheet or compared column missing, if the engine and the independent recomputation disagree on the deferred
annuity lines, or if the planted errors (one assumption changed in a copy of each workbook) are not caught.
`tools/package_beta.sh` runs it with the packaged build's command line and puts the workbooks in the
package's `audit/` folder.

## What is needed, and why

- **Python 3 with `openpyxl` and `pyyaml`** (`python3 -m pip install openpyxl pyyaml`): the workbooks are
  written with `openpyxl` from the starter's YAML files, read with `pyyaml`. The package script stops with a
  plain message if any of the three is missing. No Go dependency is added.
- **Go**: to build the engine whose output is the reference (or pass `--engine`).
- **LibreOffice** (`soffice` on the path, or the macOS application): to recalculate a workbook with each
  sample record selected, which is how the check reads the result. Without it the check of the workbooks is
  skipped with a message (a failure with `AUDIT_REQUIRED=1`), and the workbooks are written as built; Excel or
  LibreOffice calculates them when they are opened.

## The files

| File | What it does |
|---|---|
| `build_workbook.py` | The entry point: one line's workbook, the product's file chosen by the line's product (`PRODUCTS`, `LINES`) |
| `workbook.py` | What every workbook shares: styles, the Read me, Policy, Inforce, Scenario, Mortality (with the 2012 IAM and Scale G2 sheet and death rate), Reference and Check sheets, named cells, the Projection sheet's column table (`Projection`), the sample picker (`Book.pick`) |
| `deferred_annuity.py` | The deferred annuity's inputs (`read_inputs`) and Projection columns |
| `traditional_life.py` | Preneed, whole life and term: one module, each product a set of options |
| `payout_annuity.py` | The payout annuity |
| `universal_life.py` | Universal life with a secondary guarantee |
| `indexed_annuity.py` | The fixed indexed annuity |
| `starter_tables.py` | Reads the shipped tables under `tables/` |
| `engine_ref.py` | Runs the engine on a scratch copy of the starter and reads its detail and policy summary |
| `check_workbook.py` | Checks one workbook with LibreOffice; `--recalculated DIR` writes it recalculated |
| `check_independent.py` | The engine's detail against `check/_lib/fda_raw.py` for the deferred annuity lines |
| `plant_error.py` | Changes one assumption in a copy of a workbook, for the planted-error test |
| `compare_workbooks.py` | Two workbooks byte-identical apart from their timestamps (a refactor's test) |
| `check_workbooks.sh` | All of the above, in order |
| `package_README.txt` | The read-me of the package's `audit/` folder |

A new product's workbook is a file like `payout_annuity.py`: its inputs, its Projection columns and its
compared columns, on the pieces in `workbook.py`. A piece two products need goes into `workbook.py` first, in a
commit that leaves the existing workbooks byte-identical apart from their timestamps
(`python3 tools/audit/compare_workbooks.py BEFORE.xlsx AFTER.xlsx`).
