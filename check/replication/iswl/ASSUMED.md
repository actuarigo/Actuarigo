# ISWL clean-room inputs and assumptions

## Reproduce

From the repository root:

```sh
python3 -B check/replication/iswl/inputs.py /tmp/iswl-inputs
python3 -B check/replication/iswl/typical.py /tmp/iswl-inputs
python3 -B check/replication/iswl/feature_rich.py /tmp/iswl-inputs
```

Both are one record representing one policy at December 31, 2025. Each emits 48 monthly base-scenario rows. Input materialization creates the in-force CSV, column layout, assumptions, projection, mortality and COI files and, for the feature-rich case, a YRT rate and treaty file. Use the projection YAML in each case directory for the paired run. The independent model reads the same files without modifying them. Neither policy, product rates nor assumptions describe anyone's actual insurance.

- **ISWL-TYP-001** — fixed monthly premiums, option A, annual reset, anniversary conversions into paid-up additions, fund-proportion surrender charge, maintenance and trail compensation.
- **ISWL-FTR-001** — option B, quarterly three-year premium period, in-force balances for the guarantee fund and additions, clamped initial crediting rate and 36-month renewal, market value adjustment, paying-period surrender reduction, fund charge, premium tax and premium and fund commissions, policy loan, accidental death rider, and a YRT treaty above retention. First-year premium-based acquisition is nonzero, but issue-month acquisition does not apply to the in-force record.

## Documented basis

The formulas reference `docs/actuarial/products/interest_sensitive_whole_life.md`, §§2–5. The projection reserve is the explicitly defined discounted future net outgo; it is not a statutory reserve. The Model 585 discussion in that overview and in `docs/actuarial/us_statutory.md` does not give enough of the formulas for the Section 5B alternative minimum, the net level reserve and CRVM components, or the separately valued paid-up reserve to implement them here. No Model 585, VM-20 NPR, deterministic or stochastic reserves, SBA, asset projections, or additional scenarios are calculated.

## Underspecified rules and their effect

| Topic | Independent assumption and potential effect |
|---|---|
| File schema | The overview describes the inputs by business meaning, not exact product key names or paths. The projection, layout, table, acquisition, and treaty conventions mirror the comparable starter inputs. The ISWL-only group and some feature tags are inferred, notably the fund factor, guaranteed fund, increased sum assured, paying-period factor, MVA, loan and rider fields. They are not proven to load. Loader accommodations must preserve the underlying policy and values or be separately identified in the comparison. |
| Scheduled premium | Months are indexed from the issue month, with quarterly premiums due every third month on that schedule. The premium stops before the first month of the policy year following the last paying year. A late- or early-payment convention would shift premiums, loads and account roll-forward. |
| Schedule boundaries | The last element of an annual lapse, load or commission schedule repeats. A surrender schedule ends with explicit zero. Alternative behavior beyond the last year can change all affected flows and values. |
| Charges | The percentage charge uses the beginning actual fund before premium, with identical dollar amounts assessed on the actual and guaranteed funds. The basis for this charge is not as explicit as the §3 step 11 expense basis. This moves the two fund paths and in turn the value-dependent benefits. If deductions exhaust a fund, the observable charges are reduced proportionally, which has no effect on these two cases. |
| MVA and surrender charge display | The MVA is elected only in the initial guarantee period. Market value adjustment is shown as the unadjusted timing fund times the signed adjustment and lapse count; surrender charge is shown on the MVA-adjusted timing fund, before the paying-period factor. The overview defines the payment but not exactly how to decompose these reported fields. |
| Fund and PUA reporting | Excess for the month is the change in pre-conversion excess, weighted by ending survivors as in the example. Reported accumulated excess is the survivor-weighted post-conversion carry. Account value is gross of loans. Interest credited includes timing accrual for exits and full-month accrual for survivors. PUA cash-value change isolates the survivor-weighted per-policy increase. Definitions of summary columns may instead include different survivors or decrement effects. |
| Rider | Accidental death is modeled as an independent claim rate on the rider count at the start of the month, with no separate decrement on rider count. It is a fixed extra claim amount, not included in the base death benefit or YRT. It takes a monthly level per-1,000 premium, not deposited to the policy fund. Rider premium is included in contract premium tax, premium expense, first-year premium acquisition and commissions. The overview identifies the rider and totals but does not specify the exact formulas or premium billing schedule. The rider affects premiums, claims, commissions, expenses and reserve. |
| Loans | Loan collateral is the opening balance, capped at the post-charge fund, earning the stated collateral rate instead of the declared rate. The guarantee fund earns its guarantee on the entire balance. The loan accrues effectively through the exit time or month-end and is deducted from both death and surrender settlements, including loan-adjusted displayed cash values down to zero. Loan balances below cash value remain in force, so forced lapse is not modeled. The overview specifies collateral and loan accrual but not bases, settlement timing or whether displayed cash values are gross. This can move the credited fund, claim, surrender and cash-value columns. |
| Loan interest roll-forward | Expected accrued interest includes survivor month-end accrual and accrued interest to the settlement time on exits. Loan offsets are liability-flow netting, not a second premium. This reporting convention is not prescribed. |
| YRT | For `nar_basis: death_benefit`, the rate is applied to the excess of pre-loan, pre-rider opening death benefit over retention and to beginning in-force count, at one-twelfth of the annual per-1,000 rate. Claims reimburse timing death benefit above retention. No ceded surrender, expenses or allowance. The overview recognizes YRT but does not give the exact NAR or timing conventions. These assumptions affect ceded premium and claims and net retained cash flows. |
| Cash flow | Premium tax is an expense for net cash flow. Both gross-of-reinsurance and retained cash flows are presented, with loan recoveries embedded in decrement payments. The reserve is calculated on the former and truncates at the finite projection horizon. No horizon liquidation elected. |
| Not elected | For mutually exclusive or additional options, the two cases do not test single or face-based premium, premium multiples, monthly PUA conversion, T2 statutory bases, continuous renewal of MVA, per-1,000 surrender charges, commissions chargebacks, horizon lapse, mortality improvement, shocks, spread-evenly decrements, term and claim-cost riders, new business, modco or coinsurance, or scenario-driven crediting. The ISWL overview does not give exact inputs or formulas for several of these options. |

Allowed reading comprised the root repository guide, ISWL product overview, relevant excerpts of the US statutory user document, and relevant starter options, layouts, tables and in-force examples. No prohibited source or engine output was read. No engine command was run.

## Full-access reconciliation at c75464b4

The preceding sections record the **frozen documentation-only assumptions**, not the results of the full-access reconciliation. The frozen scripts and results were archived before binding. These commands regenerate the bound input files, run both implementations from the same files, and compare the CLI results. Use a fresh scratch directory.

```sh
scratch=$(mktemp -d)
go build -o "$scratch/actuarigo" ./cmd/actuarigo
mkdir "$scratch/calculated"
python3 -B check/replication/iswl/inputs.py "$scratch/inputs"
for case in typical feature_rich; do
  python3 -B "check/replication/iswl/$case.py" "$scratch/inputs" --output "$scratch/calculated/$case.csv"
  "$scratch/actuarigo" -projection "$scratch/inputs/$case/projection.yaml" \
    -detail all -out "$scratch/engine/$case" -financials none -nonforfeiture none
done
python3 -B check/replication/iswl/compare.py "$scratch/engine" --independent "$scratch/calculated"
```

Each run projects one synthetic policy for months 1–48 (January 2026 through December 2029), one deterministic base scenario and no sensitivities. Do not pass `-scenarios 1` because the CLI rejects explicit scenario filtering when no line reads any scenario. Fixed rates need no scenario file. Each line carries its own `reserve_method: pv_cash_flows`.

| Case | Tier 1 monthly lines tying all 48 months | Tier 1 additional summary checks | Tier 2 |
|---|---:|---:|---:|
| ISWL-TYP-001 | 69 / 69 | 7 / 7 | 48 / 48 month-end and 1 / 1 opening reserve |
| ISWL-FTR-001 | 94 / 94 | 9 / 9 | 48 / 48 month-end and 1 / 1 opening reserve |

Counts include identified inactive/zero output checks, not coverage of the corresponding options. `compare.py` is the exact mapping, including reported output precision, next-month opening count as the preceding month-end count, PV summaries, and the line aggregate for retained cash flows. The only Tier 2 reserve run is discounting future net outgo with no floor. Account and cash values are tested as Tier 1 values, not by separately rerunning the two identity reserve methods.

### Physical bindings and qualifications

- The generator binds inferred ISWL headers and keys to `increased_face`, `accumulation_rate`, `death_benefit_fund_factor`, `surrender_value_factor_while_paying`, flat product charge keys including `pct_of_fund_annual`, `policy_loans.credited_rate_on_collateral`, and rider `kind`, record `rider_amounts`, and table references. The mortality CSV declares `rate` units. The ADB tables are constant for all given ages. Amounts and numerical rates are unchanged.
- Both cases explicitly set `guaranteed_rate: 0.02` to work around the engine's incorrect blank default. For a flat 2% accumulation floor the documentation already specifies the guaranteed rate is 2%. Omitting the key refuses both runs before any projection. The unfixed reproduction is `go test -tags audit ./assumptions -run '^TestAuditISWLBlankGuaranteedRateUsesFlatFloor$'`.
- Feature-rich sets `market_value_adjustment.renews: false` because the frozen intent was MVA only over the initial period, while the engine defaults to renewable. The accumulation rate itself still resets at month 27. Both implementations read that same election.
- Feature-rich uses `policy_loans.loan_basis: account_value`. The loader refuses a cash-value loan basis when that value depends on MVA. Because opening debt is below both measures and there are no new loans, repayments or overloan lapses, this binding does not change a tested cash flow due to loan eligibility. Cash-value-basis MVA loans and forced lapses are not exercised.
- The frozen every-month ADB premium during, and after, the quarterly base premium period is not a supported schedule. The bound pair preserves the ADB claim rate, face amount and annual premium rate, but bills the ADB with the base during its paying period and stops with the base. This is an explicit schedule difference, not a tie of the original monthly stream. With other conventions aligned, the first standalone rider and total premium difference is month 1, $0 vs $2.083333 (−100%). The PV reserve at opening is −$1,428.766027 vs −$1,463.532114 under the otherwise aligned every-month stream (+$34.766086, 2.3755% of the latter absolute reserve). ADB cover and claims continue after premiums stop.

### Aligned conventions

The account value and benefit columns are gross of loans, and loan recovery is added separately to insurer net cash flow. Standard collateral is exempt from MVA and is topped up to debt at the monthiversary contract step. The debt settled for exits is the balance at that step, while the cash settlement is discounted at cash-flow timing. Both the actual and guaranteed fund asset-charge rates apply to their own opening funds. Surrender charge reported is the reduction from the unadjusted timing fund to the no-MVA payout, including the reduction factor while paying. Reported MVA is the difference in payout attributable to turning on the adjustment. Cumulative excess uses the survivor-weighted pre-conversion stock while the month's excess uses the prior remaining carry. Change in PUA cash value is the closing in-force PUA cash value less its opening in-force value, including decrements. With `nar_basis: death_benefit`, both YRT risk premium and recoveries use opening gross death benefit above retention. The YRT risk premium appears in `yrt_premiums`, not `ceded_premiums`. The generic `rider_claims` field shows living claims, not ADB. ADB is in `accident_claims` and `rider_death_claims`, both mapped.

There are no modeled VM-20, statutory Model 585, assets, or SBA calculations here.

## Initial mapped first breaks

The table uses the final explicitly nonrenewing bound MVA basis on the CLI side. It compares the original assumptions/calculations after field binding but before changing any convention other than exact input names and constant table access. Initial feature opening reserve was −$1,464.698034 vs CLI −$1,428.766027 (+$35.932006, +2.4532%). Root causes and classifications are enumerated above. Percentages compare against the absolute independent baseline; N/A means zero denominator.

### typical

| Independent output | First month | Independent | CLI | Delta | Delta % | Failing months | Cause |
|---|---:|---:|---:|---:|---:|---:|---|
| excess_interest_eom | 9 | 0.000000000 | 98.461612706 | +98.461612706 | N/A | 4 | PUA output definition |
| pua_cash_value_change | 10 | 0.000000000 | -0.390042510 | -0.390042510 | N/A | 39 | PUA output definition |

Initial mapped Tier 1 detail lines tied / compared: **44/46**. Initial Tier 2 month-ends tied / compared: **48/48**.

### feature_rich

| Independent output | First month | Independent | CLI | Delta | Delta % | Failing months | Cause |
|---|---:|---:|---:|---:|---:|---:|---|
| premiums | 1 | 2.083333333 | 0.000000000 | -2.083333333 | -100.00000% | 48 | Rider schedule |
| death_benefit_per_policy | 1 | 131604.760859345 | 132707.478086785 | +1102.717227440 | +0.83790% | 48 | Loan reporting / MVA |
| death_benefits | 1 | 44.665692832 | 45.033940851 | +0.368248019 | +0.82445% | 48 | Loan reporting / MVA |
| surrenders | 1 | 20.367595477 | 23.009673247 | +2.642077770 | +12.97197% | 48 | Loan reporting / MVA |
| surrender_charges | 1 | 3.179756680 | 6.644034667 | +3.464277987 | +108.94790% | 26 | Surrender output definition / collateral |
| market_value_adjustments | 1 | -0.530580850 | -0.374510654 | +0.156070196 | +29.41497% | 25 | Surrender output definition / collateral |
| cash_value_per_policy_at_timing | 1 | 8619.251675439 | 9737.338160780 | +1118.086485341 | +12.97197% | 48 | Loan reporting / MVA |
| cash_value_per_policy_eom | 1 | 8637.416604590 | 9757.945701204 | +1120.529096614 | +12.97297% | 48 | Loan reporting / MVA |
| cash_value_eom | 1 | 8614.121653927 | 9731.628704573 | +1117.507050647 | +12.97297% | 48 | Loan reporting / MVA |
| account_value_bom | 26 | 17363.372816954 | 17363.383322791 | +0.010505837 | +0.00006% | 23 | Guaranteed charge / collateral |
| account_value_eom | 25 | 17363.372816954 | 17363.383322791 | +0.010505837 | +0.00006% | 24 | Guaranteed charge / collateral |
| fund_eom | 2 | 12143.571776542 | 12143.614227333 | +0.042450790 | +0.00035% | 47 | Guaranteed charge / collateral |
| guaranteed_fund_eom | 1 | 12221.655558354 | 12221.675537357 | +0.019979003 | +0.00016% | 48 | Guaranteed charge / collateral |
| excess_interest | 1 | 25.723386568 | 25.703407565 | -0.019979003 | -0.07767% | 29 | Guaranteed charge / collateral |
| excess_interest_eom | 1 | 225.183990317 | 225.164011314 | -0.019979003 | -0.00887% | 35 | PUA output definition |
| dividends_to_pua | 2 | 250.222429613 | 250.179978823 | -0.042450790 | -0.01697% | 4 | Guaranteed charge / collateral |
| pua_purchased | 2 | 250.222429613 | 250.179978823 | -0.042450790 | -0.01697% | 4 | Guaranteed charge / collateral |
| pua_cash_value_per_policy_eom | 2 | 501.577599852 | 501.534919155 | -0.042680698 | -0.00851% | 47 | Guaranteed charge / collateral |
| pua_cash_value_change | 1 | 0.000000000 | -0.674245313 | -0.674245313 | N/A | 48 | PUA output definition |
| premium_expenses | 1 | 0.027083333 | 0.000000000 | -0.027083333 | -100.00000% | 48 | Rider schedule |
| acquisition_expenses | 1 | 0.145833333 | 0.000000000 | -0.145833333 | -100.00000% | 2 | Rider schedule |
| premium_tax | 1 | 0.037500000 | 0.000000000 | -0.037500000 | -100.00000% | 48 | Rider schedule |
| expenses | 1 | 8.543750000 | 8.333333333 | -0.210416667 | -2.46281% | 48 | Rider schedule |
| commissions | 1 | 2.812500000 | 2.083333333 | -0.729166667 | -25.92593% | 48 | Rider schedule |
| upfront_commissions | 1 | 2.812500000 | 2.083333333 | -0.729166667 | -25.92593% | 2 | Rider schedule |
| trail_commissions | 3 | 36.900927961 | 37.066700383 | +0.165772423 | +0.44924% | 46 | Rider schedule |
| rider_premiums | 1 | 2.083333333 | 0.000000000 | -2.083333333 | -100.00000% | 48 | Rider schedule |
| loan_interest | 15 | 5.558146910 | 5.544705404 | -0.013441505 | -0.24183% | 34 | Loan reporting / MVA |
| ceded_death_benefits | 1 | 30.959292473 | 30.973492496 | +0.014200023 | +0.04587% | 48 | YRT opening basis |
| net_cash_flow | 1 | -74.306204976 | -75.493601386 | -1.187396410 | -1.59798% | 48 | Downstream combination |
| pv_net_cash_flow | 1 | -74.173008363 | -75.358276321 | -1.185267958 | -1.59798% | 48 | Downstream combination |
| projection_reserve_eom | 1 | -1544.402877877 | -1509.531234103 | +34.871643774 | +2.25794% | 47 | Downstream combination |

Initial mapped Tier 1 detail lines tied / compared: **22/53**. Initial Tier 2 month-ends tied / compared: **1/48**.
