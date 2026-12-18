# CLO replication assumptions

Run from the repository root with `python3 -B check/replication/assets/clo/replicate.py`. The script requires PyYAML and writes `monthly.csv` beside itself by default. This is scenario 1 of the regular starter asset projection, before trading or any EBS or US statutory adjustments. It is not a replication of a specific valuation basis.

| Topic | Source and choice | Impact |
|---|---|---|
| Cases | The starter projection points to `assets/clo_us_preneed.csv` in `p_us_preneed`. Use the unmodified c1_0000 (AAA) and c1_0002 (AA) rows and the starter CLO layout, structured assumptions, portfolio assumptions, and projection scenario. | Both are quarterly 3-month-index floaters entered at par. The regular projection specifies zero annual default and balance-decrement treatment, so the default cost field is zero. The two rows do not exercise a nonzero default rate. |
| Timeline and coupon dates | Asset classes §2.1 defines valuation at month-end, projection month 1 as the next month, coupon dates counted backward from the window end, and payments at month-end. The projection run is stopped at the later window end, padding the earlier-ending holding with zero rows through that month. | Dates are calendar month-ends. December 31, 2025 is a coupon date for both, so opening accrued interest is zero. No month 0 cash flow is reported. |
| Floating reset time index | Asset classes §2.2 sets the floating rate at the start of the coupon period but does not explicitly map that boundary to the scenario CSV row index. Use the previous month-end node (March 31 for the April–June period). Retain the entered rate in the first period. | Taking the new month's node instead changes future coupon rates while the curve moves. Both entered coupons are already equal to scenario month 0's 3-month rate plus their respective margins, so whether to treat the period starting at valuation as live or in progress does not affect these cases. |
| Sparse scenario months | Asset classes §2.1 specifies interpolation between tenors, not between elapsed projection dates. The starter quotes the exact 3-month tenor at times 0, 12 and 60. In the reconciled run each curve remains in effect until the next supplied row, with the final curve held flat. The original time interpolation is reproducible with `--baseline`. | The choice changes future reset coupons and interest only, not principal, defaults or book value. |
| Day count and compounding | Asset classes §2.1 explicitly gives monthly accrual as annual coupon divided by 12 with no day count. Apply the annual effective 3-month spot quote directly as the index rate and add the contractual spread, as in §2.2. | February and March have the same accrual for an unchanged par and coupon. No money-market yield conversion is assumed. |
| Principal categories | Asset classes §3.3 specifies equal parts over payment dates strictly after reinvestment ends and no CLO prepayment or balloon extension. Neither row supplies an expected call. Classify every installment, including the last one that clears par, as scheduled principal. | Both start paying one quarter after the respective reinvestment-end date. Balloon and prepayment are zero. A reporting convention that calls the last installment a balloon would change the labels, not total cash. |
| Book value | Asset classes §2.2 steps 2, 4 and 7 govern monthly default write-down, floating book amortization and paying scheduled principal at par. Initial book equals par for both holdings, so no choice is needed about the distribution of a nonzero premium or discount. | Closing book equals closing par throughout, and goes to zero at the window end. Accrued interest is separate from book value. |
| Currency rounding | No cent-rounding or output precision rule is specified in the reviewed docs. Carry unrounded floating-point balances and write the round-trip decimal values produced by Python. | Individual payments can include fractions of a cent. A convention that rounds installments to currency precision would change individual rows and typically true up the final installment. |

Sources for calculation conventions are `docs/actuarial/asset_classes.md` §§2.1–2.3 and 3.3, plus the limitations on tranche modeling in `docs/actuarial/limitations.md`. The input paths above are relative to `examples/starter/model/config`.

## Reconciliation

The extract loads the original starter CLO class, assumptions, layout and scenario through the actual Go engine, filters to one holding at a time, and projects at the original par without trades, liabilities or any valuation overlay. It covers months 1–78 for both holdings, including all 33 months of zero rows after c1_0000 matures in month 45. The extract maps the engine's principal to scheduled principal because the two records have no call, extension or prepayment. Opening values come from opening balances or the preceding month's closing balances. The rate is inferred from monthly coupon accrual and nonzero opening par. Dates are constructed from the shared valuation date and projection month. Market value and portfolio-only cash accounts are not replication columns.

Run from the repository root with Go and Python/PyYAML available.

```sh
go run check/replication/assets/clo/engine_extract.go > /tmp/clo-engine.csv
python3 -B check/replication/assets/clo/replicate.py
python3 -B check/replication/assets/clo/compare.py check/replication/assets/clo/monthly.csv /tmp/clo-engine.csv
python3 -B check/replication/assets/clo/replicate.py --baseline --output /tmp/clo-baseline.csv
python3 -B check/replication/assets/clo/compare.py /tmp/clo-baseline.csv /tmp/clo-engine.csv
```

The reconciled run passes. The last command intentionally exits 1, reproducing the original non-tie. The baseline mode was verified byte-for-byte against the original CSV before regenerating the reconciled CSV. The comparator requires an exact match on holding, scenario, month and date, an absolute $0.01 tolerance per holding per monetary cell, and an absolute decimal-rate tolerance of 1e-10.

| Holding | Baseline tied rows / compared | Baseline tied numeric cells / compared | Reconciled tied rows / compared | Reconciled tied numeric cells / compared | Reconciled max dollar gap |
|---|---:|---:|---:|---:|---:|
| c1_0000 | 39 / 78 | 819 / 936 | 78 / 78 | 936 / 936 | $0 |
| c1_0002 | 24 / 78 | 774 / 936 | 78 / 78 | 936 / 936 | $0.0000000000146 |

### CLO-1 — DOCUMENTATION SILENT in the current asset guide

There is one distinct cause across both cases. Section 2.1 describes scenario rates as “read in a straight line between its tenors and flat beyond the shortest and the longest.” The asset guide does not extend this to interpolation across projection months, nor does it state how missing projection months are filled. The engine's scenario loader (`scenarios/interest.go`, `readRates`) carries the preceding row forward. This is a defensible convention and is already stated in the frozen legacy README under “Sparse rows” and in the starter universal-life scenario layout comment. No other convention needed to change.

The first break is the April–June reset, projected starting in month 4 (April 2026). For the March month-end reset (`time=3`), the baseline 3-month rate was 3.525%, calculated as 3.500% + 3/12 × (3.600% − 3.500%). The engine instead uses 3.500%, the last supplied rate. The coupon rates are 5.055% versus 5.030% for c1_0000 and 5.535% versus 5.510% for c1_0002. Each differs by −2.5 basis points, or −0.49456% and −0.45167% of the original coupon rates, respectively. Dividing the rate difference by 12 and multiplying it by $277,587.87 or $213,841.57 gives the first month's accrual effects. The first differences in coupon cash occur in June (month 6).

Dollar and percent effects below are engine minus original replication, with the original replication as the percentage denominator. “Largest” refers to absolute dollar effect.

| Holding | Affected monetary line | Months with break | First break, month and effect | Largest effect, month and effect |
|---|---|---:|---|---|
| c1_0000 | Interest accrual | 39 | 4, −$5.78 (−0.49456%) | 10, −$17.35 (−1.46915%) |
| c1_0000 | Closing accrued interest | 26 | 4, −$5.78 (−0.49456%) | 11, −$34.70 (−1.46915%) |
| c1_0000 | Coupon cash | 13 | 6, −$17.35 (−0.49456%) | 12, −$52.05 (−1.46915%) |
| c1_0002 | Interest accrual | 54 | 4, −$4.46 (−0.45167%) | 46, −$22.46 (−2.39234%) |
| c1_0002 | Closing accrued interest | 36 | 4, −$4.46 (−0.45167%) | 47, −$44.92 (−2.39234%) |
| c1_0002 | Coupon cash | 18 | 6, −$13.37 (−0.45167%) | 48, −$67.38 (−2.39234%) |

Total coupon cash changed from $33,806.15 to $33,543.02 (−$263.13, −0.77835%) for c1_0000 and from $62,223.33 to $61,455.39 (−$767.94, −1.23416%) for c1_0002. All other monetary lines tie in every month even in the original comparison.

Distinct findings are 0 ENGINE, 0 DOCUMENTATION WRONG, 1 DOCUMENTATION SILENT and 0 REPLICATION. No audit-tag regression is warranted.

Pending documentation wording for Asset Classes §2.1 or the interest scenario file reference:

> A projection month without a row uses the preceding month's interest rate curve. Months beyond the final supplied row continue to use that last curve. Interpolation between tenors does not interpolate between projection months.
