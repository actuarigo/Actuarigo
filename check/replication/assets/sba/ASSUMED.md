# Bermuda MYGA SBA independent partial replication

## B1. Blocker for prescribed required starting assets and BEL

The 2025-12-31 starter Bermuda close gives the `bm_myga` block the scenario-based approach, the built scenarios, and no alternative credit cost basis. EBS §3.4 therefore replaces all original class/holding rates with the BMA Sr. Unsecured Bonds default and downgrade cost tables by rating and duration, using method 1.B. The permitted EBS and asset-class docs describe the formulas, but do not give the table vectors. No such tables occur in the available starter inputs or in the `tables/` data inventory. In addition, 45 eligible mortgage loans carry CM1 or CM2, and the permitted docs do not state which unsecured-bond rows to use for those designations. Section 3.4 documents the mapping for some other designations, not these. The starter's generic zero defaults are not the SBA rates and were not substituted.

These are missing inputs for the actual asset engine calculation, not missing interest scenarios. Credit write-downs alter coupon and principal cash flows, sale values, and future reinvestment. The opening holding values, exact liability outflows, and prescribed risk-free scenarios cannot determine the scale in EBS §§3.2–3.3 without them. A blank result is not zero. No proxy number establishes a lower or upper bound on the prescribed result. To proceed with the prescribed calculation, supply the exact bundled expected-loss and downgrade vectors on the starter's basis plus the CM1/CM2 mapping from an independent permitted source.

## A1. Risk-free cash funding comparator

The script computes an explicitly hypothetical comparator to make all nine market paths usable. It holds only cash, rolls that cash at each scenario's annual-effective one-month risk-free spot known at the previous month end, and pays the supplied net outflow at the current month end. This applies the beginning-of-month return and the month-end outflow timing in asset classes §2.1 and EBS §2.4, but replaces the actual 2% cash rule, backing holdings, credit costs, purchases, sales, and transaction costs. Risk-free roll is a conventional benchmark, not a claim about how the actual block invests. No fitted spread, credit cost, or undocumented allocation is inferred.

Write `A_m` for the product of the first `m` monthly gross returns. From opening cash `C`, the month-end cash is `A_m × (C − Σ[k=1..m] outflow[k]/A_k)`. So the minimum opening cash that never goes negative is the largest discounted cumulative outflow including the initial zero. On this fixture, all supplied net outflows are nonnegative and the last positive outflow is in month 477 for every scenario. All nine cash proxy paths therefore run off to zero in month 477, within numerical precision. The maximum cash proxy is a comparison across scenarios, not a prescribed BEL or evidence of the actual binding scenario.

## Reproduce and read the output

Run `python check/replication/assets/sba/rebuild.py` from the repository root. This uses the standard library and PyYAML. The single generated output is `replication.csv`.

- `(scenario, month)` is unique. For each of scenarios 1–9, month 0 is the summary and months 1–540 are the projection. The final row `(0, 0)` holds the overall result.
- `prescribed_spot_*m` are annual effective spots at the row's month end. Six term nodes are written. The function also evaluates every positive integer term. These are the prescribed **shapes**, using the starter's illustrative market curve, not published BMA market data. The ordinary projection scenario file is not used because this close has no configured scenario file override.
- `cash_proxy_*` are benchmark quantities only. `sba_required_start` and `sba_best_estimate_liability` are intentionally blank. The status states why.
- Opening holdings are read from the four configured asset classes. The `unscaled_opening_position` is the eligible market value plus opening accrued interest and standalone opening cash, before any SBA search. It is not required starting market value.

The input `liabilities.csv` is the supplied engine liability-only handoff, with positive amounts representing insurer outflows. Its liability projections are not replicated here. No engine asset, required-asset or BEL amounts were read. The first file-name inventory printed `tables/tables.go` and `tables/tables_test.go` from the allowed tables tree. Neither file's contents were opened.

## Reconciliation — starter Bermuda MYGA SBA

These calculations have not been vetted. Do not rely on them for valuation reporting.

The original docs-only assumptions are preserved above. Scope is `bm_myga` at the 2025-12-31 starter Bermuda EBS close, unstressed liability basis, nine BMA scenarios, 540 projected months. The original notes above, `rebuild.py`, `replication.csv` and the liability-only handoff are the independent baseline. The new files are engine-assisted. In particular, the cash-only comparison in the baseline is neither prescribed SBA nor a bound on it.

### Native answer and distinct checks

| BMA scenario | Required starting assets | Least month-end value |
|---|---:|---:|
| (a) Base | $93,671,936.80 | −$10.46 |
| (b) Decrease | $93,432,185.60 | −$33.71 |
| (c) Increase | $93,887,990.09 | $308.22 |
| (d) Decrease then return | $93,627,330.47 | −$679.90 |
| (e) Increase then return | $93,697,747.56 | −$7.57 |
| (f) Decrease, positive twist | $93,383,260.27 | −$66.20 |
| (g) Decrease, negative twist | $93,642,675.68 | −$261.53 |
| (h) Increase, positive twist | $93,706,951.49 | $442.49 |
| (i) Increase, negative twist | **$93,926,700.40** | $447.55 |

EBS §§3.2–3.3 apply the absolute $1,000 tolerance to the least value over the months through the last nonzero liability cash flow. The objective is dirty asset value plus cash if cash is nonnegative, otherwise cash alone. This is a flat residual tolerance in currency units, not a percentage or a separate cap on the difference in starting assets. In all 9 native cases the least value is at month 477 and within tolerance. The greatest required starting value is the BEL, from (i). The starter's unscaled position is $100,665,275.55 ($98,317,066.93 clean, $348,208.62 accrued and $2,000,000 cash). All 294 fixture holdings are eligible and the engine's excluded count is zero. The engine's unscaled dirty value agrees to less than $0.000001 and the three opening components agree within $0.00001 in each native scenario after undoing the scale.

- **Liabilities** — 4,860/4,860 exact after sign reversal. The handoff is positive for insurer outgo and the asset projection inputs are negative for outgo. The same checks pass in each what-if. All scenarios end their liability flows in month 477.
- **Scenario paths** — 24,345/24,345 matches at the native file's five tenors, 10-decimal output precision. At 1m, 1,647/4,869 agree at that precision and 3,222 differ. EBS §§2.2 and 3.1 describe monthly term conversion and forward roll. Asset classes §2 states that a scenario's rates are read in a straight line between its tenors and flat outside them. The missing convention in the EBS description is that the built file retains only the source curve's five tenors. The first off-grid break is base month 1 at term 1m, 3.51481508% native versus 3.50000000% by direct roll, +1.481508 bp. Both origin terms 1m and 2m have 3.5% spots, so the exact one-month forward is 3.5%. The worst observed 1m gap is −36.15880429 bp at base month 119. This is a representation/documentation gap, separate from the unvetted BMA definition or extrapolation and not a defect in the five matched nodes.
- **Credit inputs** — This is the first block to replicating the actual asset solve with independent permitted inputs. EBS §3.4 supplies equations but no vectors. The engine embeds `regimes/ebs/tables/dd_sr_unsecured_{expected_loss,downgrade}.csv` and `dd_rating_columns.csv` through the built-in SBA overlay. Those files are not in the docs-only builder's `tables/` inventory or starter inputs. The rate files identify the BMA workbook, Sr. Unsecured Bonds tab, copy dated 2026-02-18. The mapping file calls itself Actuarigo's reading, not a BMA table. It maps 30 CM1 assets to A and 15 CM2 assets to BBB. No independent permitted mapping was available. With these engine-sourced inputs, the month-one unscaled loss is $10,162.62, including $1,919.16 on CM1/CM2. The second-stage calculation of write-down on opening book plus accrued matches each of the nine native cases after scaling, for example $9,456.61 in (a). The zero-cost cases correctly write down zero.
- **Engine-assisted run-off checks** — The 2% cash rate, month-end liability outgo, actual coupons, principal, sale and purchase proceeds, penalties and expenses rebuild all 4,860 native month-end cash observations to less than $0.000001. The latter asset flows and trades are observed engine inputs to this replay, not independently projected. The separate least-value check reproduces all nine run-off residuals and the maximum reproduces the BEL. The reported binding path (478 monthly values, month 0 to 477) is recovered by subtracting the nonnegative running minimum of future dirty asset values through the terminal. A complete independent re-projection would also have to implement spread calibration, floating reset/forward pricing, structured and mortgage payment schedules, account cash minimum, pro rata sale and transaction-cost ordering, and actual asset reinvestment. These are not inferred by fitting to the engine's BEL.

### Controlled changes to size the gaps

| Engine run | BEL | Difference from native | Binding |
|---|---:|---:|---|
| Native | $93,926,700.40 | — | (i) |
| Explicit zero credit cost with `par_decrement` | $92,959,470.84 | −$967,229.56 (−1.02977%) | (i) |
| Dense scenario override, term 1–360 | $93,877,378.48 | −$49,321.92 (−0.05251%) | (i) |

Only the default-cost convention changes in the first comparison. The same sales, holdings, sparse curves, cash rules and tolerances apply. Each native class and holding rate is blank or zero for this fixture, so this run removes both table parts. The per-scenario differences range from −$970,929.74 to −$962,215.45. This sizes the native cost input gap versus zero costs, not uncertainty in any BMA table or in the mortgage designation mapping by itself. Only the scenario representation changes in the dense run. The original five quotes stay, with their rounding, and the 30y cutoff and credit basis stay. The added terms use the independent forward-roll/shift path. The result therefore sizes the combined loss of off-grid nodes below the cutoff, not the effect of the 1m quote alone. The per-scenario differences range from −$50,514.17 to −$48,210.51. All 4,860 outflow amounts are bit-identical in both reruns. Results still use the native $1,000 objective tolerance.

### Post-run-off borrowing charges

EBS §3.5 says “Borrowing is not allowed (para 28(34)(d) and (e)).” Its §3.3 separately allows a negative residual within solve tolerance. The native `forbid: [borrowing]` override rejects a borrowing strategy but does not prevent charging the 4% default borrowing rate (2% cash plus 2 points, asset classes §2) when a negative tolerance residual is carried beyond the testing window. The shortage itself is not the finding. Six of nine starter scenarios charge interest beginning at month 478, with no remaining liability flows or in-test borrowing costs. This is an internal projection artifact and has zero effect on the native BEL. The public binding-only path ends at month 477 with value zero and no charge column. The unadjusted binding case has a $447.55 dirty asset value in month 477, a positive $4.50 cash balance and no tail borrowing.

| Affected scenario | First (month 478) | Worst (month 540) | Total through month 540 |
|---|---:|---:|---:|
| (a) | $0.034237 | $0.041928 | $2.391148 |
| (b) | $0.110360 | $0.135151 | $7.707673 |
| (d) | $2.225818 | $2.725808 | $155.453219 |
| (e) | $0.024787 | $0.030355 | $1.731132 |
| (f) | $0.216737 | $0.265423 | $15.137138 |
| (g) | $0.856182 | $1.048508 | $59.796547 |

The 378 cells are 100% of the affected internal borrowing-cost lines. The sum of $242.216858 is across alternative scenarios, not a portfolio cost. See `assets/audit_sba_post_runoff_borrowing_test.go` for a failing audit-tag hand calculation. The sparse curve demonstration is preserved as `forward_roll_audit_test.go.txt` because the result documents scenario representation rather than a test of the supported five output nodes.

### Reproduction

From the repository root, with the Go toolchain in `go.mod` available in `PATH`, a writable Go cache and PyYAML:

```sh
work=$(mktemp -d)
bash check/replication/assets/sba/capture.sh "$work"
PYTHONDONTWRITEBYTECODE=1 python check/replication/assets/sba/reconcile.py \
  "$work/native" "$work/zero" "$work/dense"
go test -tags audit ./assets -run '^TestAuditSBAForbidBorrowingDoesNotChargePostRunoffResidual$' -count=1
```

`capture.sh` copies the starter into private temporary directories and does not write to the original model. It runs the native period API via `capture.go.txt`, checks every extracted liability against the base LCF node, and saves only the relevant block's full solve as an audit JSON in each temporary copy. The rest of the native close output never leaves those copies. The reconciliation reads the frozen independent CSV and produces `engine_scenarios.csv` (native and both controlled solves, signs, residuals and tail interest) and `curve_checks.csv` (matched and unmatched counts by scenario).
