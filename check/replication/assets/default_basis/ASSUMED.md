# Default and downgrade cost replication

Run `python replicate.py` from this directory. The only output is `default_basis.csv`. The 1,231 rows identify basis, case, instrument, activity date, purchase date, projection month, and exposure month. Rates are decimals except named basis-point fields. Blank fields are not applicable. Purchase rows report the new par, not a write-down. Built-in assertions exercise rate precedence, phase-in and rounding, the purchase anniversary, default payment versus balance recognition, annual-to-monthly conversion, Table K mapping, and VM-20 grading and purchased-asset exclusion.

## Inputs and evidence

- Allowed documentation used is `docs/actuarial/asset_classes.md` §§2, 3, 6–7, `ebs.md` §§2.3, 3.4, 4, `us_statutory.md` §§3–5, 8, and `limitations.md` asset notes.
- The valuation date, 2025-12-31, matches the starter. The bond and commercial mortgage loan are written one-holding fixtures, not copied starter holdings. The starter projection default rates are zero, so the written case uses nonzero class and holding overrides.
- Table K comes from `tables/USA_Assets/vm20_table_k.csv`. Table A and the current and long-term spread columns come from `examples/starter/model/config/us/naic/`. Those three starter tables describe themselves as made up and are not prescribed NAIC data.
- The permitted standalone data files do not include the referenced BMA senior unsecured bond tables. No production BMA rates, mapping, or year-20 carry are verified. The documented method is run independently over written synthetic inputs and the CSV labels them explicitly. No source, engine outputs, check files outside this directory, or tests were read during the original builder phase. The post-source audit below is separate.
- EBS standard approach and US statutory legacy formula reserves have no holding default-cost calculation in the documented reserve methodology. These rows are marked not applicable rather than zero. The ordinary asset projection rows are separate.

## Conventions and impact

**A1. Portfolio and purchase.** Each starting run is a separate one-holding portfolio. The bought asset uses the same bond template in a separate new-money run, with one net cash inflow on 2027-02-28 and 100% bond weight, no transaction cost, no cash floor, and no other spare cash. All other cash flows are absent or swept. This isolates one actual month-end purchase, without inventing other purchases from its coupons. A flat annual effective spot curve of 4.8576% with zero added spread gives a par semiannual coupon of 4.8%. In the purchased cases, the template carries no individual default override, which exercises the SBA alternative's configured BBB rate. The loan is held at the close and cannot be bought by the documented strategy.

**A2. Date indexing.** Default write-down precedes trade in the documented holding month. Exposure starts in the first calendar month after a new purchase. The February 2027 trade is projection month 14, its first month under default is March 2027, and its first year includes February 2028. The table changes to year 2 in March 2028, projection month 27, versus January 2027, month 13, for a starting asset. No historical survival is applied to the amount already held at the close, including the ordinary payment haircut. Counting the trade date as an exposure month would move the purchased breakpoint one month earlier. All dates in this run are month ends.

**A3. Synthetic SBA data and rounding.** Inputs directly index written rows by the two fixture ratings (BBB and CM2), with no assertion about how CM2 maps to an official table. Whole-basis-point downgrade rounding uses half-up to resolve an unspecified tie. For example, 20 basis points times 37.5% rounds to 8 basis points, whereas rounding down would produce 7. Expected loss is unchanged. The reported BMA combined annualized cost feeds successive year-end shares. It is not the same quantity as the conditional annual default cost except in year 1. The dollar loss is the combined rate applied to opening book and accrued interest. No dollar allocation between default and downgrade is implied. The 0% phase run exposes the expected-loss-only counterfactual. Neither fixture reaches the final year-20 row.

**A4. Balance and WAL.** Both instruments open at par with zero accrued interest. The close is a coupon date. The loan remains interest-only and each instrument has a single final principal payment five years after exposure starts, beyond the observation horizon. A principal-weighted life for one final payment is exactly five years. This uses an exact starter table row without assuming interpolation or extrapolation. Book stays at par because the fixed coupon equals the amortized-cost yield under level par, and both balances are reduced in the same proportion by write-down. The coupon convention on the mortgage has no visible conflict since payments are monthly throughout. This is not a terminal or amortizing asset cash-flow exercise.

**A5. VM-20 evidentiary limits.** The documentation gives the annual sum, Table K rating, WAL lookup, grades, and starting-only condition. The current and long-term spread-to-cost equation, threshold rating and cost ingredients, and maximum-net-spread aggregation equation are not fully specified in scope. The `us_vm20_illustrative` rows use the positive difference between the two starter spread inputs as a transparent proxy and use the written maximum adjustments directly. Nonzero fixture OAS values identify the starting assets as eligible for the illustrative threshold cohort, whose simple average life is five years in either one-holding segment. The OAS does not derive the applied adjustment. These rows do not verify a prescribed VM-20 rate. The separate `us_vm20_baseline` rows use Table A only and deliberately omit spreads and OAS, so the omitted inputs contribute no adjustment. The `us_vm20_no_tables` rows omit all rates and OAS. The positive spread proxy and the written maximum adjustment cause every above-baseline difference to grade out by projection year 4. The purchased bond is excluded from the maximum adjustment, even though its spread component still grades on the projection-year clock.

## Post-source audit

From the repository root, with Go and Python (PyYAML) on the path:

```sh
audit=check/replication/assets/default_basis
audit_test=assets/zz_default_basis_export_test.go
audit_tmp=$(mktemp -d)
cp "$audit/engine_test.go.txt" "$audit_test"
trap 'rm -f "$audit_test"' EXIT
DEFAULT_BASIS_EXPORT="$audit_tmp/engine.csv" go test ./assets -run '^TestAuditDefaultBasisExport$' -count=1 -v
python "$audit/replicate.py"
python "$audit/compare.py" "$audit_tmp/engine.csv"
python "$audit/replicate.py" --alignment silent --output "$audit_tmp/silent.csv"
python "$audit/compare.py" "$audit_tmp/engine.csv" "$audit_tmp/silent.csv"
python "$audit/replicate.py" --alignment engine --include-prescribed --output "$audit_tmp/engine-aligned.csv"
python "$audit/compare.py" "$audit_tmp/engine.csv" "$audit_tmp/engine-aligned.csv"
```

The original command regenerates the same 1,231 rows byte for byte. The engine harness loads one class and one holding, or empties the seed holding before applying the appropriate asset overlay and projects the configured buy strategy from zero holdings. For new money, a one-buy pilot determines coupon sweeps so the standard-strategy replay gets exactly one trade, $1 million at month 14 (February 28, 2027). The replay uses the real `assets.Project` and `invest_new_money` and asserts trade par and month. No sweep cash is included in the basis comparison. OAS was supplied only in the corresponding illustrative starting cases, as specified by the original. Both starting holdings' dates were entered as historical purchase dates. The loan was interest only to its stated maturity (zero amortization term), with no prepayment. Both holdings end the observation period before principal comes due. This checks holding-level asset projection, not liability reserve amounts or an optimized asset solve.

Distinct rows tie only when all applicable dollar fields satisfy **absolute engine minus reference ≤ $0.01** (monthly loss, closing par/book/accrued, coupon received, and purchase par). Blank fields are not tested as zero. The four standard/legacy case groups are 48 rows each, 192 N/A, not ties. There are 23 original applicable case groups. Results per phase are separate.

| Holding | Basis or grouping | Original tied / compared | Silent-only aligned | Engine-convention diagnostic |
|---|---|---:|---:|---:|
| Starting BBB | Projection par, projection haircut, SBA rating alternative, SBA synthetic phases 0 / 37.5 / 100% | 48/48 each | 48/48 each | 48/48 each |
| Starting BBB | VM-20 no tables, baseline, illustrative | 0/48 each | 0/48 each | 48/48 each |
| Starting CM2 | Projection par, projection haircut, SBA rating alternative, SBA synthetic phases 0 / 37.5 / 100%, VM-20 no tables and baseline | 48/48 each | 48/48 each | 48/48 each |
| Starting CM2 | VM-20 illustrative | 0/48 | 48/48 | 48/48 |
| Purchased BBB | SBA rating alternative and synthetic phases 0 / 37.5 / 100% | 35/35 each | 35/35 each | 35/35 each |
| Purchased BBB | VM-20 illustrative | 1/35 | 35/35 | 35/35 |
| All original applicable cases | Distinct months, including five purchase rows | **813/1,039** | **895/1,039** | **1,039/1,039** |

At each original first break below, the dollar and percentage deltas are engine less original, as a percentage of original loss. Other fields are reported by `compare.py`; the closing par and book deltas at each first break are the negative of the loss delta.

| Holding | VM-20 case | First break | Original loss | Engine loss | Delta |
|---|---|---:|---:|---:|---:|
| Starting BBB | No tables | m1 | $0.00 | $1,005.54 | +$1,005.54 (zero reference) |
| Starting BBB | Baseline | m1 | $125.09 | $1,005.54 | +$880.46 (+703.881%) |
| Starting BBB | Illustrative | m1 | $375.78 | $1,005.54 | +$629.77 (+167.591%) |
| Starting CM2 | Illustrative | m1 | $363.47 | $991.55 | +$628.09 (+172.804%) |
| Purchased BBB | Illustrative | m15 | $180.74 | $139.00 | −$41.74 (−23.095%) |

The supplied dates matter. In the synthetic 37.5% case, at m13 (January 2027) starting BBB changes to year 2 and loses $258.14. The purchased bond instead opens at par and incurs no loss at m14, loses $175.17 in m15 with year-1 inputs, stays on year 1 through m26 (loss $178.33 with opening accrual), and switches to year 2 in March 2028 (m27, $258.14). Across phases 0 / 37.5 / 100%, first BBB losses are $108.40 / $175.17 / $275.42 both at m1 in force and at m15 bought. The 37.5% × 20 bp tie contributes 8 bp, not 7. For starting CM2 the corresponding losses are $131.38 / $162.69 / $206.56. Under VM-20 the bought BBB's first spread adjustment is already two-thirds at m15, one-third from m25, and zero from m37, with no segment adjustment. The starting CM2's aligned annual factors are 1.575%, 1.110%, 0.645%, and 0.180% as the adjustment grades out.

### Findings and pending sentences

**ENGINE 0, DOC WRONG 2, DOC SILENT 3, REPLICATION 0.** No failing audit-tagged engine test was warranted by these case results. Silent alignment is not proof that the prescribed US basis was independently replicated. Diagnostic alignment additionally accepts the documented-in-pending-notes override behavior but does not clear the contradiction in the current user documentation.

- **DOC WRONG, VM-20 precedence.** `asset_classes.md` §7 gives the three-part VM-20 cost categorically. The valuation overlay actually preserves the holding's own rate by default and omits that holding from the maximum-net-spread cohort, even if the holding is rated and has OAS. This is an intentional, controllable overlay default, not an arithmetic error. After aligning the silent VM-20 formulas but leaving the precedence as described by current docs, the illustrative starting BBB's first loss is $1,153.12 versus $1,005.54 in the engine (−$147.58, −12.798%). The other two BBB first breaks are unchanged. Pending sentence for §7: “Under the supplied VM-20 overlay a holding’s own default rate takes precedence over the tables, and that holding does not enter the maximum-net-spread calculation. An overlay can set `replaces_holding_rates` to use the tables instead.”
- **DOC WRONG, haircut opening exposure.** `asset_classes.md` §§2.2–2.3 say “since purchase.” Literal historical purchase dates with no entered opening survival would charge $853.67 at the bond's first coupon (m6) and $163.40 at the loan's first coupon (m1). The engine and original replication charge $144.43 and $4.54 (engine less literal −$709.24 / −83.1% and −$158.86 / −97.2%). This is a docs gap in the scope of the purchase clock, not a cash-flow tie break against the original, which already took survival 1 at close. Pending sentence for these two sections: “A starting holding's haircut uses survival from the valuation date, multiplied by any opening default survival carried in. An asset bought during projection uses survival from that purchase.”
- **DOC SILENT, SBA tie rounding.** Pending sentence for `ebs.md` §3.4: “Round an exact half basis point up when scaling the downgrade rate.” Confirmed against the 7.5 bp written tie with no change to original.
- **DOC SILENT, VM-20 spread factor.** The illustrative proxy used 10 bp; actual on these starter tables is 2.5 bp. Pending sentence for `asset_classes.md` §7: “The first-year spread-related factor is 25% of the current benchmark spread less the long-term benchmark spread at the holding's PBR rating and valuation or purchase WAL, bounded by minus the baseline cost and twice the baseline cost.”
- **DOC SILENT, VM-20 segment adjustment.** In the loan-only segment, the PBR9 threshold is 1.125% and the CM2's net is 2.495%, giving 1.370% instead of the written proxy 0.300%. Pending sentence for `us_statutory.md` §8: “For eligible starting holdings, deduct baseline, spread-related factor and annual investment expense from each opening OAS, and weight those net spreads by opening book value times the lesser of WAL and three years. The adjustment is the excess of the weighted mean over the PBR9 current spread less its baseline, spread factor and 0.10% expense, floored at zero. Use the eligible holdings' arithmetic mean WAL for that threshold.”

### Prescribed files outside original scope

The shipped SBA overlay reads `regimes/ebs/tables/dd_sr_unsecured_expected_loss.csv`, `dd_sr_unsecured_downgrade.csv`, and the Actuarigo-specific `dd_rating_columns.csv`. Those were not builder-eligible. The separate supplemental mode reads those files and runs the same nominal arithmetic, with both CM2 and BBB mapped to BBB. It ties **393/393** supplemental rows (48/48 per starting instrument and phase, 35/35 per bought-bond phase), making **1,432/1,432** for the combined engine diagnostic. Year-1 BBB has 11 bp expected loss and 17 bp downgrade, giving 11 / 17 / 28 bp at the three phases. The engine's first BBB losses are $91.71 / $141.78 / $233.63, and first CM2 losses $68.78 / $106.33 / $175.22. No fixture holds to year 20, and this does not verify the transcription against the source workbook. For VM-20, the only prescribed input used was shipped Table K. The current/long-term spread and baseline tables used here remain the made-up starter inputs, and no prescribed NAIC rates were validated.
