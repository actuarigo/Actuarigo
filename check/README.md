# check/: the independent check scripts

The `independent*.py` scripts check selected calculations, usually by running the engine on frozen inputs. The analytic AG35 script instead checks reference JSON consumed by Go tests.
Python oracle arithmetic is separate from the Go engine, but some expected values
consume engine-produced columns; the inventory identifies those dependencies.
The external check also calls a public Go API as the system under test, keeping
publication figures separate from the engine probe. Checks print `FAIL` and exit
non-zero above their tolerance. `tools/run_outputs.sh` runs every check script.

## Inventory (AUDIT2 refreshed 2026-11-15)

The inherited path inventory below was taken at `a2e1420`; its legacy path names are explained here, while the audit additions describe current raw-input fixtures.

"Outside" is every path a script read outside `check/` and `testdata/`. Before SPEC_A1 the
`config/`, `examples/` and `output/` paths below existed only in the throwaway root
`tools/run_outputs.sh` built (a copy of `testdata/` as `config/`, its in-force files as
`examples/`, an engine run as `output/`); every one of them has a file of the same name in
`testdata/`. Runs that left out `-projection`, `-nonforfeiture` or `-financials` also
read the engine's defaults, which are under `config/`. `tables/` (and, for the generators,
`scenarios/generate/defs/`) are tracked and are read where they are.

"Engine inputs" are engine output columns a script builds its own numbers on, as opposed to
columns it only compares with. A script that takes, say, the engine's decrements cannot disagree
with the engine on them.

| Script | Recomputes | Outside `check/` and `testdata/` | Engine inputs |
|---|---|---|---|
| `independent.py` | All 29 shipped preneed records: raw rules/mortality/default SNFL, monthly flows and cash values, PVs, direct prospective opening/monthly reserves; historical modified-premium/attribute/limited/horizon cases retained | `tables/` | None for the shipped-input suite; raw record counts, seriatim; default SNFL remains enabled |
| `independent_ag35.py` | Analytic AG35/AG33 capped-ratchet targets, option pricing and forward benefit sums; reference JSON consumed by Go tests | none | None; existing analytic gate, unchanged in AUDIT2 |
| `independent_ag38.py` | Synthetic monthly AG38 guarantees/deficiency/funding/shadow charges and interpolation | `tables/` | None; Model 585 and CRVM allowances outside this existing check |
| `independent_anchor.py` | Reserve anchoring: each group's factor, the scaled reserves, ALL as the sum | none | Built on the unanchored run: `opening_reserve`, `reserve_eom` by group |
| `independent_assets.py` | Asset portfolio with trading, month by month; ALM metrics; external assets | `config/` liability bases, in-force files, layouts and reserves | The liability side: ALL's `net_cash_flow`, `opening_reserve`; the horizon pair's `surrenders`, `net_cash_flow` |
| `independent_scheduled_assets.py` | The scheduled asset shapes (AM2d, AM4d): sinking funds (the cap), a principal schedule, par calls (a step-down call schedule, a callable sinker), level-payment mortgage loans (IO, seasoned, balloon, fully amortizing, a floating loan re-solved at each reset); mortgage prepayment (CPR by loan year, lockout, defeasance) and its penalties (step-down, yield maintenance) in net investment income and the statements; balloon and CMBS window extension; the structured windows (in progress, a CLO's reinvestment end and expected call, ABS amortizing and card, WAC); month by month in three scenarios, held (haircut, par decrement) and sold pro rata; their book yields, spreads, market values, calls, defaults, holdings rows, value by class, ALM metrics and the yellow-line row, on `testdata/assets_scheduled/`; AM4a's output columns rebuilt and compared once written | none | The liability side: ALL's `net_cash_flow`, `opening_reserve` |
| `independent_bonuses.py` | Reversionary bonus layer and the totals it changes | `tables/` | The non-par twin's `inforce_bom`, `deaths`, `lapses`, `qx_monthly`, `face`, totals; `duration_months_at_start` |
| `independent_chargebacks.py` | Commission chargebacks: base, rates, chargebacks, PVs, pre-tax income | none | `policy_year`, `inforce_bom`, `deaths`, `lapses`, commissions paid, `premium_due`, `discount_factor_mid`; statement lines for pre-tax income |
| `independent_expenses.py` | Expense and commission items (EC3): on two fixture lines and their sales plans (an FIA and a UL with a target premium, every base each takes, a period, inflation off per policy, heaped yes and no, an item not charged back, `expenses.scale` 1.1 and 0.9) every `expense_<name>` and `commission_<name>` column, the expense and commission totals, premium tax, the chargeback base and chargebacks, each line's aggregate, and the UL line's IFRS 17 policy year 1 commissions (acquisition path of each cohort's first 12 months, through `period new` and `run`). `--perturb NAME=FACTOR` must make it FAIL | `tables/` | `policy_year`, `inforce_bom`, `deaths`, `lapses`, `premium_due`, `premiums`, `face`, `account_value_bom`, `av_<strategy>` |
| `independent_carvm.py` | Raw CARVM opening/active-state monthly reserves, all four shipped FDA records; all rows inventoried, zero-state money unchecked | `tables/` | None; Appendix A targets remain supplementary, not newly source-verified |
| `independent_crvm.py` | Raw CRVM/net-level opening/monthly reserves and deferred premium assets, all 16 shipped life records; WLSP_M60_C months 570–600 nonfinite comparison hole remains | `tables/` | None; named zero-state monetary limit remains |
| `independent_vm20_npr.py` | Raw opening + 600 monthly NPRs, three term/four ULSG/two WL/one endowment; 41,410 comparisons | `tables/` | None; mean term only, missing supplementary boundaries and credit variants |
| `independent_earned_crediting.py` | The earned rate path and the rates credited on it | `tables/` | The path is built from `asset_cashflows.csv` (`book_value_eom`, `accrued_eom`, `cash_eom`, income, gains) |
| `independent_endowment.py` | Raw endowment base/par/held flows, cash values, PVs and prospective reserves; 66 record-runs | `tables/` | None; F-48 convention retained pending a decision |
| `independent_eti.py` | Extended term insurance: cash values, ETI groups, deaths, expiries | `config/liability_assumptions.yaml`, `config/inforce/actuarigo_standard.yaml`, `examples/modelpoints.csv`, `tables/` | `death_benefit_per_policy`, `policy_count` |
| `independent_external.py` | Original Hagstrom printed reserve/dividend inputs: interest adjustment; Fassel printed surrender values buying five extended-term periods | `tables/` and a public Go API probe in `testdata/audit_external/` (compiled from this checkout even with ACTUARIGO_BIN) | No engine columns as oracle inputs; Hagstrom adjusted dividends are derived from printed inputs, not themselves published targets |
| `independent_whole_life.py` | All 12 shipped non-par records using actual rules/tables: decrements, modes, benefits, expenses/commissions, PVs, default SNFL and direct prospective PV/cash-value reserves; seven variants × two methods | `tables/` | None; engine files are comparison data only |
| `independent_term.py` | All 12 shipped base-term records, decreasing face, expenses/commissions, default SNFL including long-term values, direct prospective opening/monthly and cash-value reserves; timing/horizon variants | `tables/` | None; PLT is separately checked by independent_plt.py |
| `independent_traditional.py` | Raw synthetic non-par whole-life, preneed and term flows/PVs; direct prospective opening/monthly PV reserves; cash-value reserves; timing, horizon, negative reserves and maturity | none | None; dedicated fixtures generated from `testdata/audit_traditional/cases.json`; constant illustrative mortality, not all optional features |
| `independent_statements_raw.py` | Raw monthly statements/current tax, 68 shipped preneed/term/FDA/UL/par records; one 8-bond trading portfolio; nine synthetic WL cases retained | `tables/` | None; one trading scenario, no deferred/statutory tax |
| `independent_fda.py` | FDA rollforward, surrender values, opening cash value, expenses, PVs; raw opening/monthly PV/AV/CV reserves; timing-endpoint loads and bonuses | `tables/` | None |
| `independent_fia.py` | Raw FIA strategies/flows/PVs and prospective reserves, 65 record-cases | `tables/` | None for rider-free cases; all eleven GLWB rider raw reserves remain unverified |
| `independent_financials.py` | Income statement and balance sheet arithmetic (and, USL01_5a, on the us_stat fixture lines, `us_stat/projection_us_stat.yaml`, counted on their own line) | `config/projection.yaml` and the files it names, `config/financials.yaml`, `examples/modelpoints.csv`, `tables/` | By design all of it: the aggregate cash flows, reserves, ceded reserves, par and loan columns, asset income |
| `independent_generators.py` | Scenario generators (deterministic, forward, AIRG from the seed) | `scenarios/generate/defs/airg_parameters.yaml` | None |
| `independent_glwb.py` | GLWB rider as two pools: base, roll-up, ratchet, utilization, fee, moneyness, exhaustion, PVs | none | `glwb_av_not_withdrawing`, `glwb_av_withdrawing` (the pools' account values, also in the moneyness), `inforce_bom`, `premiums`, `wx_annual`, `qx_monthly`, `annuitizations`, loads and bonuses, `death_benefit_per_policy` |
| `independent_iswl.py` | Raw ISWL funds/ISA/PVs/prospective reserves; bounded loan/ADB/earned supplements | `tables/` | None in stated cases; general loan fund/reserve and earned trading coupling not covered |
| `independent_iul.py` | Raw IUL strategies/COI/shadow/loans/PVs/prospective reserves, 168 record-cases | `tables/` | None; F-39 reporting choice retained, no maturing IUL fixture |
| `independent_loans.py` | Policy loan balances, accrual, overloan, netting, write-off, collateral | none | By design the decrements and values the loan does not set: `inforce_bom`, `deaths`, `lapses`, `expiries`, `policy_year`, cash values, `surrender_charges`, maturities, `death_benefit_per_policy`, totals |
| `independent_model805.py` | Model 805 minimum cash value: the CMT rate in whole bp with the floor, indexed reduction and redetermination; fee timing; premium tax; `maturity_paid_up_income`; the run log's Model 805 note and Section 6 warning | `tables/` | None: a 100% surrender charge makes `cash_value_per_policy_eom` the minimum itself |
| `independent_newbusiness.py` | New issues, first premiums, acquisition costs; one cell projected | `config/projection_nb*.yaml` and the plans, bases and in-force files they name, `tables/` | The cell's opening count (`policy_count`); the horizon part's run without the lapse |
| `independent_par.py` | Raw dividends/options/PUAs/accumulations and totals, shared raw traditional/par helper | `tables/` | None for stated shipped par cases; broader bonus script remains engine-column based |
| `independent_plt.py` | Post-level term and ROP: existing jump/shock/deterioration/ART cases plus raw expenses/commissions/surrender and ROP expiry flows, PVs and opening/monthly direct prospective reserves; 45 case-records | `config/` bases, PLT tables, layout and in-force files; wrote temporary files into `config/` | None |
| `independent_premium_rates.py` | Premiums from a rate table on every due date | `config/` basis, rate tables, layout and in-force file | `inforce_bom` |
| `independent_reinsurance.py` | Every ceded column of every treaty; settlements; layers; deals; the coinsured us_stat whole life line (`us_stat/projection_us_stat.yaml`, USL01_5a, counted on its own line) | `config/projection.yaml`, `config/projection_layers.yaml` and the files they name | `death_benefit_per_policy_bom` (the YRT net amount at risk), and by design each policy's gross flows (`premiums`, `deaths`, benefits, `reserve_eom`, `inforce_bom`, cash values) |
| `independent_renewal.py` | The renewal solve: closed-form benchmarks and every solved rate | none | `month` (term starts) |
| `independent_riders.py` | Rider flows over the base run | `tables/` | The base run's `inforce_bom`, `policy_year`, `premium_due`, `face`, `lapses`, `deaths`, totals; the CI run's `qx_monthly`, `wx_monthly`, `death_benefit_per_policy` |
| `independent_sensitivities.py` | Raw term/UL/FDA stressed values and deltas (28 records/85 values), asset stress (2,403), inherited table paths (six); retains 4,400 arithmetic checks | `tables/` | None for new raw cases; preserved generic summary arithmetic still uses engine summaries |
| `independent_spia.py` | Raw payout schedule/COLA/refunds/joint states/PVs/prospective reserves, 58 record-runs | `tables/` | None; F-14 treaty interpretation retained |
| `independent_payout_reserve.py` | Raw payout opening/active-state monthly reserves, seven SPIA records including refund/COLA/lumps/impairment/VM-V; named five zero-state periods unchecked | `tables/` | None; inherited Appendix A targets remain supplementary |
| `independent_surrenders.py` | SNFL cash values, adjusted premium, surrenders, PVs, the PV reserve | `examples/modelpoints*.csv`, `config/liability_assumptions.yaml`, `config/inforce/*.yaml`, `config/nonforfeiture/preneed_us_snfl.yaml`, `tables/` | `death_benefit_per_policy`, `policy_count`; the reserve is rebuilt from the engine's own flows |
| `independent_ul.py` | Raw UL COI/corridor/flows/PVs/prospective reserves; 4,016,011 comparisons including bounded 24-month earned coupling | `tables/` | None; earned raw seed and 175 trades, 10m-capital variant |
| `independent_ulsg.py` | Raw guarantee/shadow/loan/deficit flows and prospective reserves, 13 cases/6,187,195 values | `tables/` | None in covered cases; SGDL_NEW/OPEN/THIN/MIN/RATE/RS/OVERLOAN combined fixture unverified |
| `independent_ebs.py` | Raw standard BEL on 20 general-account policies; 18 comparisons; SBA scenario inventory/max structural probes | `tables/` | None for standard BEL; nine SBA values/lapse/RM not independently recomputed |
| `independent_ifrs17.py` | IFRS 17 on the IF fixture, run through `period new`, `run` and `sign`: the payout case (payments 20% lower) at its three closes, each record's group, the PVs by component at the current and locked-in curves, the risk adjustment by stressed PV (blank combination), the CSM at initial recognition, then at each later close the accretion, experience, loss component allocation, release and insurance revenue; the mixed fixture's term, whole life and coinsured term (gross) groups at its first close (groups, PVs, risk adjustment, CSM) and its second (the same, then the roll-forward with a lapse change the check makes and applies itself, measured at the locked-in curve, and insurance revenue). `--perturb-curve-bp N` must make it FAIL | `tables/` | None; the mixed SPIA, reinsurance held, OCI, the loss-recovery component and the stochastic mean are not recomputed (nor the statements other than revenue, the reconciliations and the disclosures, which §3 does not ask for) |
| `independent_vm20_modeled.py` | Supplementary one-WL/one-bond/one-year DR/SR/SET/DET, costs/PIMR/additional amounts: 29 financial/test comparisons; original 11 records inventoried | `tables/` | None for raw supplementary values; original eleven modeled amounts remain unverified |
| `independent_vm20_assumptions.py` | 1,408 sourced table cells, 576 mortality comparisons, 34 asset par and four spread API observations | `tables/` | None; three mortality records, no traded reinvestment proof |
| `independent_legacy_additional.py` | Bounded raw AG IX/AG9B/XXX/Model 585/AG41 cases | `tables/` | None; Model 585 component opening unavailable, total opening only finite-checked |

`check/_lib/` holds the helpers: `assets.py` (the asset scripts' dates, curve, bisection and ALM
analytics), `paid.py` (the in-force date rule), `scratch.py` (temporary
folders removed at exit), `tables.py` (one-sex tables), `model.py` (the model folder and the
engine command line, below).

AUDIT2 adds shared raw helpers for term/WL/preneed/FDA/par, UL/ULSG/indexed/SPIA/ISWL/endowment, assets/statements, net premiums/VM-20 assumptions and EBS. Expected values use raw inputs; the older specialized engine-column checks remain separately identified.

## Current audit snapshot

AUDIT2 increases the 41-check baseline to **45 checks**. Fresh main and integrated runs pass all 41 and 45 respectively. The run evidence, final report and coverage matrix are the AUDIT2 working notes, not in this repository. Seven tickets retain open acceptance defects; successful exit is not proof of every row or feature. In particular, legacy zero-state money, original modeled amounts, GLWB and combined ULSG records have named gaps. No new outside benchmark was established. Worked examples and their gate remain excluded.

## Running them

From a clean checkout (no `config/`, `examples/` or `output/` needed), one command runs every
shipped line and every check script, and prints a PASS/FAIL summary:

```sh
tools/run_outputs.sh /tmp/outputs
```

Each script's own output is in `/tmp/outputs/check/<script>.txt`, and the summary lists every
script that exited non-zero. One script on its own:

```sh
python3 check/independent_reinsurance.py .              # the model folder defaults to testdata/
python3 check/independent_reinsurance.py . path/to/model
ACTUARIGO_CHECK_MODEL=path/to/model python3 check/independent_reinsurance.py .
```

The model folder (`check/_lib/model.py`) is the second argument, else `ACTUARIGO_CHECK_MODEL`,
else `testdata/`, and must be laid out like `testdata/`. Every engine run a script makes goes
through `check/_lib/model.py`'s `engine()`, which fills in the engine's `-projection`,
`-nonforfeiture` and `-financials` from the model folder when a run does not give
them (the engine's own defaults name `config/`). `ACTUARIGO_BIN` names a built engine to run in
place of `go run ./cmd/actuarigo`; `tools/run_outputs.sh` sets it. No script writes into the model
folder: inputs a run needs are written to its own temporary folder (`_lib/scratch.py`).

The default is `testdata/`, not `testdata/golden/inputs/`: the golden inputs hold a subset (94
files) of what the scripts read, and `testdata/` is the frozen fixture set the golden inputs and
`tools/run_outputs.sh`'s engine runs are taken from, so pointing at it copies nothing.

## Known failures: `FAIL (known: <finding>)`

A check that reproduces an engine defect found by an audit, and not yet fixed, prints its
differences as `FAIL (known: <finding>)`, with the audit's finding id, and counts them apart from
the others. The script still exits non-zero, so `tools/run_outputs.sh` lists it as failed until
the fix lands. The tag is removed in the same PR as the fix, and the check must then pass. The next
audit does not re-file a known failure.

There are no currently failing baseline scripts. AUDIT2 has known coverage/comparator defects even where a script exits successfully; see the named limits above and the final report. These are not tagged engine discrepancies.

Historical fixes: SPEC_A1's three (trad-01 in `independent_reinsurance.py`'s `rop`
run, nf-01 in `independent_surrenders.py`'s before_premium run on a held `pct_of_face` table, and
assump-01 in `projection`'s `shiftKnownGaps`) were fixed by SPEC_F1d (trad-01, nf-01) and
SPEC_F2g (assump-01); their checks now pass untagged.

## Audit rounds

Each audit round's agents write their working files and report to `.audit/` at the repository
root. Before round N+1 starts, round N's folder is renamed `.audit-N/` (round 1's is `.audit-1/`),
so the next round's agents can read the previous report from a worktree. Both are in
`.gitignore`: no audit content is committed. A new round adds its `.audit-N/` line there.
