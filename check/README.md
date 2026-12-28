# Independent check scripts

The 50 `independent*.py` scripts recalculate results of the engine, mostly by running it on the frozen inputs in `testdata/`. They are written in Python and share no code with the engine. A script prints `FAIL` and exits non-zero when a difference is above its tolerance. `tools/run_outputs.sh` runs them all.

The scripts share the engine's reading of each method, so a passing check does not vet a regulatory method. They establish no new outside benchmark. These calculations have not been vetted. Do not rely on them for valuation reporting.

They need Python 3 and the packages in `check/requirements.txt` (`python3 -m pip install -r check/requirements.txt`). `TestCheckRequirementsDeclared` keeps that list in step with their imports.

## Running them

From a clean checkout, one command runs every shipped test line and every check script, and prints how many passed:

```sh
tools/run_outputs.sh /tmp/outputs
```

Each script's report is in `/tmp/outputs/check/<script>.txt`, and the summary lists every script that exited non-zero. One script on its own:

```sh
python3 check/independent_reinsurance.py .              # the model folder defaults to testdata/
python3 check/independent_reinsurance.py . path/to/model
ACTUARIGO_CHECK_MODEL=path/to/model python3 check/independent_reinsurance.py .
```

The model folder (`check/_lib/model.py`) is the second argument, else `ACTUARIGO_CHECK_MODEL`, else `testdata/`, and is laid out like `testdata/`. Every engine run a script makes goes through `engine()` in `check/_lib/model.py`, which takes `-projection`, `-nonforfeiture` and `-financials` from the model folder when a run does not give them. `ACTUARIGO_BIN` names a built engine to run in place of `go run ./cmd/actuarigo`. No script writes into the model folder: the inputs a run needs are written to its own temporary folder (`check/_lib/scratch.py`).

`check/_lib/` holds what the scripts share. `check/replication/` holds further recalculations that run on their own, outside `tools/run_outputs.sh`, each with notes on its assumptions.

## What each script recalculates

"Also reads" is what a script reads outside `check/` and `testdata/`. "Taken from the engine" is every engine output a script builds its own numbers on, beside the columns it only compares with. A script that takes the engine's decrements cannot disagree with the engine on them.

| Script | Recalculates | Also reads | Taken from the engine, and what is left out |
|---|---|---|---|
| `independent.py` | Preneed records: rules, mortality, default nonforfeiture basis, monthly flows and cash values, present values, prospective opening and monthly reserves; modified premiums, an attribute column, the limited death benefit and the horizon | `tables/` | None; the default nonforfeiture basis stays on |
| `independent_ag35.py` | AG 35 and AG 33 reserves of annual capped ratchets: option prices and forward benefit sums, written as reference values the Go tests read; the reserves of six further indexed annuity designs; monthly interpolation | none | None |
| `independent_ag38.py` | Synthetic AG 38 guarantees month by month: deficiency, funding, shadow charges and interpolation | `tables/` | None; the Model 585 and CRVM allowances are outside this check |
| `independent_anchor.py` | Reserve anchoring: each group's factor, the scaled reserves, ALL as the sum | none | Built on the unanchored run: `opening_reserve`, `reserve_eom` by group |
| `independent_assets.py` | Asset portfolio with trading, month by month; ALM metrics; external assets | none | The liability side: ALL's `net_cash_flow`, `opening_reserve`; the horizon pair's `surrenders`, `net_cash_flow` |
| `independent_bonuses.py` | Reversionary bonus layer and the totals it changes | `tables/` | The non-par twin's `inforce_bom`, `deaths`, `lapses`, `qx_monthly`, `face`, totals; `duration_months_at_start` |
| `independent_carvm.py` | CARVM reserves at opening and at each month-end for the fixed deferred annuity records; a market value adjustment; the change in fund basis; income rider streams | `tables/` | None. Row counts and month numbers are checked to the horizon. The worked amounts kept from the reserve method's Appendix A are supplementary, and are not verified again against their source. Reserve amounts are not compared once no contract is in force |
| `independent_chargebacks.py` | Commission chargebacks: base, rates, chargebacks, PVs, pre-tax income | none | `policy_year`, `inforce_bom`, `deaths`, `lapses`, commissions paid, `premium_due`, `discount_factor_mid`; statement lines for pre-tax income |
| `independent_crvm.py` | CRVM and net level reserves at opening and each month-end, and deferred premium assets, for the whole life, preneed, endowment, term and participating records | `tables/` | None. Once no policy is in force, a value that is not a number passes (WLSP_M60_C, months 570 to 600) |
| `independent_earned_crediting.py` | The earned rate path and the rates credited on it | `tables/` | The path is built from `asset_cashflows.csv` (`book_value_eom`, `accrued_eom`, `cash_eom`, income, gains) |
| `independent_ebs.py` | The EBS standard approach best estimate of 20 term and whole life policies; an inventory of the nine scenario amounts and their largest | `tables/` | None for the best estimate. The scenario amounts, the lapse cost and the risk margin are read, not recalculated |
| `independent_endowment.py` | Endowment flows, cash values, present values and prospective reserves, participating records included | `tables/` | None. The cash value on a survival benefit anniversary follows the engine's convention: the scheduled value before the benefit |
| `independent_eti.py` | Extended term insurance: cash values, ETI groups, deaths, expiries | `tables/` | `death_benefit_per_policy`, `policy_count` |
| `independent_expenses.py` | Expense and commission items on two fixture lines and their sales plans (an FIA and a UL with a target premium, every base each takes, a period, inflation off per policy, heaped yes and no, an item not charged back, `expenses.scale` 1.1 and 0.9) every `expense_<name>` and `commission_<name>` column, the expense and commission totals, premium tax, the chargeback base and chargebacks, each line's aggregate, and the UL line's IFRS 17 policy year 1 commissions (acquisition path of each cohort's first 12 months, through `period new` and `run`). `--perturb NAME=FACTOR` must make it FAIL | `tables/` | `policy_year`, `inforce_bom`, `deaths`, `lapses`, `premium_due`, `premiums`, `face`, `account_value_bom`, `av_<strategy>` |
| `independent_external.py` | A printed paper's reserve and dividend inputs: the interest adjustment; a paper's printed surrender values buying five extended term periods | `tables/` | None as expected values. The adjusted dividends are derived from printed inputs, and are not themselves printed |
| `independent_fda.py` | FDA rollforward, surrender values, opening cash value, expenses, PVs; raw opening/monthly PV/AV/CV reserves; timing-endpoint loads and bonuses | `tables/` | None |
| `independent_fia.py` | Indexed annuity strategies, flows, present values and prospective reserves | `tables/` | None for contracts without a rider. The reserves of the eleven contracts with an income rider are not checked |
| `independent_financials.py` | The arithmetic of the income statement and balance sheet, on the main lines and on the US statutory lines | `tables/` | By design all of it: the aggregate cash flows, reserves, ceded reserves, par and loan columns, asset income |
| `independent_generators.py` | Scenario generators (deterministic, forward, AIRG from the seed) | `scenarios/generate/defs/airg_parameters.yaml` | None |
| `independent_glwb.py` | GLWB rider as two pools: base, roll-up, ratchet, utilization, fee, moneyness, exhaustion, PVs | none | `glwb_av_not_withdrawing`, `glwb_av_withdrawing` (the pools' account values, also in the moneyness), `inforce_bom`, `premiums`, `wx_annual`, `qx_monthly`, `annuitizations`, loads and bonuses, `death_benefit_per_policy` |
| `independent_ifrs17.py` | IFRS 17 closes run and signed from the command line. A payout annuity at three closes, and term, whole life and coinsured term (gross) at two: groups, present values, risk adjustment, contractual service margin and insurance revenue. Whole life with a contingent terminal dividend, and dated coinsurance held (`--dated`; `--dated . --scope` runs the treaties limited to in-force or new business alone). `--perturb-curve-bp N` must make it FAIL | `tables/` | None, except that the treaty model covers one synthetic coinsurance block. The mixed model's payout annuity, reinsurance held (outside the treaty model), other comprehensive income, the loss-recovery component, the mean over scenarios, the other statements, the reconciliations and the disclosures are not recalculated |
| `independent_iswl.py` | Interest-sensitive whole life funds, increased sum assured, present values and prospective reserves; bounded cases for loans, accidental death and the earned rate | `tables/` | None in the stated cases. The loan fund and reserve, and crediting on a trading portfolio, are not covered |
| `independent_iswl_reserve.py` | The Model 585 formula reserve of interest-sensitive whole life, on the records issued before VM-20 | `tables/` | The projected fund, increased sum assured and policy counts |
| `independent_iul.py` | Indexed universal life strategies, cost of insurance, shadow account, loans, present values and prospective reserves | `tables/` | None. Charges by strategy are compared as the engine reports them, and no record reaches maturity |
| `independent_iul_reserve.py` | The AG 36 reserve and the VM-20 net premium reserve of indexed universal life, with its own option pricing | `tables/` | The account value per strategy at each month-end |
| `independent_legacy_additional.py` | Bounded cases of AG IX, AG IX-B, Model 830, Model 585 and AG 41 | `tables/` | None. The engine does not report the components of the Model 585 opening reserve, so they are not compared, and the opening total is only checked to be a number |
| `independent_loans.py` | Policy loan balances, accrual, overloan, netting, write-off, collateral | none | By design the decrements and values the loan does not set: `inforce_bom`, `deaths`, `lapses`, `expiries`, `policy_year`, cash values, `surrender_charges`, maturities, `death_benefit_per_policy`, totals |
| `independent_model805.py` | Model 805 minimum cash value: the CMT rate in whole bp with the floor, indexed reduction and redetermination; fee timing; premium tax; `maturity_paid_up_income`; the run log's Model 805 note and Section 6 warning | `tables/` | None: a 100% surrender charge makes `cash_value_per_policy_eom` the minimum itself |
| `independent_newbusiness.py` | New issues, first premiums, acquisition costs; one cell projected | `tables/` | The cell's opening count (`policy_count`); the horizon part's run without the lapse |
| `independent_par.py` | Dividends, options, paid-up additions, accumulations and the totals | `tables/` | None |
| `independent_payout_reserve.py` | Payout reserves at opening and each month-end: refunds, cost of living increases, lump sums, impaired lives and VM-V rates | `tables/` | None. The Appendix A amounts are supplementary, and are not verified again against their source. Reserve amounts are not compared once no contract is in force: five named periods |
| `independent_plt.py` | Term after the level period and return of premium: the jump, the shock lapse, deterioration, annual renewable rates, expenses, commissions, surrender and expiry flows, present values and prospective reserves | `tables/` | None |
| `independent_premium_rates.py` | Premiums from a rate table on every due date | none | `inforce_bom` |
| `independent_reinsurance.py` | Every ceded column of every treaty: settlements, layers and deals, and the coinsured US statutory whole life line | none | `death_benefit_per_policy_bom` (the YRT net amount at risk), and by design each policy's gross flows (`premiums`, `deaths`, benefits, `reserve_eom`, `inforce_bom`, cash values) |
| `independent_renewal.py` | The renewal solve: closed-form benchmarks and every solved rate | none | `month` (term starts) |
| `independent_riders.py` | Rider flows over the base run | `tables/` | The base run's `inforce_bom`, `policy_year`, `premium_due`, `face`, `lapses`, `deaths`, totals; the CI run's `qx_monthly`, `wx_monthly`, `death_benefit_per_policy` |
| `independent_scheduled_assets.py` | The scheduled asset shapes: sinking funds (the cap), a principal schedule, par calls (a step-down call schedule, a callable sinker), level-payment mortgage loans (IO, seasoned, balloon, fully amortizing, a floating loan re-solved at each reset); mortgage prepayment (CPR by loan year, lockout, defeasance) and its penalties (step-down, yield maintenance) in net investment income and the statements; balloon and CMBS window extension; the structured windows (in progress, a CLO's reinvestment end and expected call, ABS amortizing and card, WAC); month by month in three scenarios, held (haircut, par decrement) and sold pro rata; their book yields, spreads, market values, calls, defaults, holdings rows, value by class, ALM metrics and the yellow-line row, on `testdata/assets_scheduled/`; the output columns of each class | none | The liability side: ALL's `net_cash_flow`, `opening_reserve` |
| `independent_sensitivities.py` | Stressed values and differences for term, universal life and fixed deferred annuity records, an asset stress, table paths a sensitivity inherits, and the arithmetic of the sensitivity summary | `tables/` | None for the stressed values. The summary arithmetic uses the engine's summaries |
| `independent_spia.py` | Payout annuities: schedule, cost of living increases, refunds, joint lives, present values and prospective reserves | `tables/` | None. Commission recovery follows the engine's reading, and the test rates are zero, so the check does not test it |
| `independent_statements_raw.py` | Monthly statements and flat current tax for preneed, term, fixed deferred annuity, universal life and participating whole life records; one trading bond portfolio; nine synthetic whole life cases | `tables/` | None; one trading scenario, with no deferred or statutory tax |
| `independent_surrenders.py` | SNFL cash values, adjusted premium, surrenders, PVs, the PV reserve | `tables/` | `death_benefit_per_policy`, `policy_count`; the reserve is rebuilt from the engine's own flows |
| `independent_term.py` | Level term records: decreasing face, expenses and commissions, the default nonforfeiture basis, present value and cash value reserves, with timing and horizon variants | `tables/` | None. The period after the level premium is checked by `independent_plt.py` |
| `independent_traditional.py` | Synthetic whole life, preneed and term: flows, present values, prospective present value reserves and cash value reserves, with timing, horizon, negative reserves and maturity | none | None; constant illustrative mortality, and not every optional feature |
| `independent_ul.py` | Universal life cost of insurance, corridor, flows, present values and prospective reserves; crediting on the earned rate over 24 months with its asset trades | `tables/` | None. The earned rate case runs with 10 million of surplus capital |
| `independent_ulsg.py` | Secondary guarantees, shadow accounts, loans and deficits: flows and prospective reserves | `tables/` | None in the covered cases. The records with a deficit and a loan together (SGDL_NEW, SGDL_OPEN, SGDL_THIN, SGDL_MIN, SGDL_RATE, SGDL_RS and SGDL_OVERLOAN) are not checked |
| `independent_vm20_assumptions.py` | Shipped VM-20 mortality grading, margin and Table K cells against transcriptions of their sources; the engine's mortality; asset par and spread values | `tables/` | None; three mortality records, and no traded reinvestment |
| `independent_vm20_modeled.py` | VM-20 deterministic and stochastic reserves and exclusion tests for one whole life policy and one bond over one year, with costs, the pre-tax interest maintenance reserve and additional amounts | `tables/` | None for those values. The eleven modeled reserves of the full test close are not checked |
| `independent_vm20_npr.py` | VM-20 net premium reserves at opening and each month-end: term, universal life with and without secondary guarantees, indexed universal life, interest-sensitive whole life, whole life and endowment records | `tables/` | The projected policy values, fund, increased sum assured and counts on interest-sensitive whole life; account values per strategy on indexed universal life; none elsewhere. Term on the mean convention only. No supplementary boundary cases, and yearly renewable term credits only |
| `independent_vm20_option_market.py` | The VM-20 net premium reserve of indexed universal life on two option markets, and with one market removed | `tables/` | As `independent_iul_reserve.py` |
| `independent_whole_life.py` | Non-participating whole life records: decrements, modes, benefits, expenses and commissions, present values, the default nonforfeiture basis, and present value and cash value reserves, in seven variants | `tables/` | None; engine files are comparison data only |

## Limits of the scripts

- A script that passes has not checked every row or feature. The last column of the table names what each one leaves out.
- Three scripts do not compare amounts once no contract is in force. In those months the deferred annuity and payout reserve scripts check only that the rows are there, and a value that is not a number passes in the CRVM script for one record.
- The present value reserves of annuity contracts with an income rider, of universal life records with a deficit and a loan together, and the modeled VM-20 reserves of the full test close have no recalculation.
- The EBS scenario amounts, the lapse cost and the risk margin are read by `independent_ebs.py` and not recalculated.

## An engine fault found by a script

A script that finds a fault in the engine that is not yet fixed prints its differences as `FAIL (known: <finding>)` and counts them apart from the others. It still exits non-zero, so `tools/run_outputs.sh` lists it as failed. No script prints this tag today.
