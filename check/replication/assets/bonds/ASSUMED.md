# Independent bond replication

`python -B check/replication/assets/bonds/replicate.py` from the repository root
writes `monthly.csv` beside the script. `--output PATH` changes the destination.
Use `--with-floater` to append a supplementary float-rate case.

Source of projection rules is `docs/actuarial/asset_classes.md`, §§2, 3.1 and 5.
The EBS and US statutory rules intentionally do not replace the inputs here. The
unit of comparison is each opening holding, held without portfolio trades on the
generic asset basis. No portfolio cash interest, regulator overrides, rating
migration, transaction costs, market-value output, or purchases enter the model.

- `b3_0000` and `s3_0005` are the unmodified fixed bullet and fixed annual
  sink from `examples/starter/model/config/assets/holdings_us_fda.csv`. The
  valuation date, scenario selection, portfolio, and class file pointers come
  from the starter's projection YAML. Their annual default and investment
  expense rates are zero. The fixture supplies a nonzero check.
- `call_case.yaml` is a written holding because the starter bond layout does
  not supply call features. The fixed bond has a 6% coupon, a 100 sinking fund
  payment, a 1.01 first call strike, a 1.2% annual net default rate, and
  discounted opening book value. The month-6 curve drop exercises the call at
  the same coupon date as the first sink, before legal maturity. Its curve is
  a written input, not recovered from an engine calculation.
- Optional `f3_0000` is a quarterly starter floater, in the same holding file
  and base scenario. It does not replace either core starter case.

## Choices where the documentation is not explicit

- **Curve.** The documented tenor interpolation is linear and flat at the
  edges. In the other dimension, a missing scenario month uses the latest
  preceding row, including after the last row. The original replication
  instead interpolated each tenor linearly across the starter's months 0, 12
  and 60 and held the last value thereafter. Use
  `--legacy-time-interpolation` to reproduce that original choice. It has
  no effect on fixed starter balances or receipts or on the written fixture
  calling in month 6, an exact knot. It does affect the optional floater.
- **Floating reset.** Use the opening entered rate through the first scheduled
  coupon even when the valuation date is also a coupon date. Use the previous
  month-end's curve at reset thereafter. No floor or cap is imposed when absent.
  Resetting at valuation instead would make the optional floater's first
  coupon the opening curve index plus margin, which in this case happens to
  equal the entered coupon. Resetting a month later could shift its receipts.
- **Straight line.** For the optional bullet floater, divide the surviving
  discount or premium by the months left inclusive of the current month.
  The optional starter floater is held at par, so this has no impact.
- **Book yield for contractual basis.** The document describes present value
  of monthly accruals and expected principal. We use the no-call, no-default
  contractual schedule to solve at inception, then take default through the
  separate monthly write-down. This treats the default as an expense rather
  than building it into the yield as well. If “expected principal” instead
  means survival-weighted principal for the yield calibration, the written
  fixture's accrual of discount, book values, default costs, and call gain
  would differ. Starter default rates are zero, so no effect there. A sink at
  month-end reduces par from the next month's accrual and pays down book value
  dollar-for-dollar, consistent with §§2.2 and 3.1.
- **Opening accrued income under third-party overrides.** If a nonblank
  opening accrual is entered, convert the rest of the first coupon to a
  level spread over the remaining months on opening par, then apply that
  accrual rate to surviving par. No case enters an override. The blank field
  uses the documented whole-month rule including zero months when valuation
  shares a coupon month. There is no day count. The test inputs' sinking dates
  and call dates are on month-end.
- **Numeric precision.** Binary double precision throughout and no rounding
  to cents. Bisection uses 80 steps and a fixed book-yield search bracket of
  −4% to +10% per month. Those bounds are an implementation choice for these
  bond cases, not a claim that fixed bonds must use them. The spread search
  bounds −0.5 to 2.0 are documented. No residual cent is posted. The final
  contractual principal month moves book value to par before payment.
- **Output convention.** Default cost and investment expense are positive
  losses/expenses, not coupon or principal payments. Total cash flow is the
  sum of coupon and principal receipts at month-end. Net investment income
  excludes the reported realized gain. Book value and accrued income are
  the closing holding balances after payments. There is one observation per
  calendar month starting in month 1 through maturity or call, the month the
  holding ceases. No opening month-0 row or post-call zero rows are emitted.
  Annual book yield is reported for the fixed-rate cases, not the floater.

## Verification

The date-based cases produce 6 bullet rows, 114 sink rows, and 6 fixture rows.
The supplementary floater adds 48 rows. For the bullet, the six months
produce one coupon of 8,584.677438 and return all 427,098.38 at maturity.
The starter fixed sink produces nine annual principal payments of 45,062.45
and the remainder at maturity. For the fixture, at month 6 the principal
is 100 times six months of survival plus the 900 survivor par redeemed at
1.01. All closing balances finish at zero.


## Engine tie-out

From the repository root, using Go on PATH:

```sh
python3 -B check/replication/assets/bonds/compare.py
python3 -B check/replication/assets/bonds/compare.py --with-floater
python3 -B check/replication/assets/bonds/compare.py --with-floater --legacy-time-interpolation
```

The last command intentionally reports differences and exits 1. Use
`--engine-output PATH` to retain the engine export. The script places a copy
of `engine_export.go.txt` and temporary fixture files outside the repository.
The exporter loads one holding at a time through the public engine
`assets.LoadPool` and calls `assets.Project` with `NoTrades` and `Unscaled`.
It reads the starter's unchanged valuation date, scenario, layout and
assumptions, taking only the relevant row from the original holdings file.
The written YAML supplies the exact holding, call prices, sparse curve rows,
and assumptions to both calculations. The engine reads the written prices
through a standard companion call schedule. No engine code or internal
instrumentation is needed.

Compare each monthly `assets.Result` line in scope, without cross-holding
or cross-month netting. Opening balances are the preceding closing balances
or the engine's opening balances in month 1. The one-holding engine's
contractual cash is coupon plus principal, and its scheduled principal is
total principal less called principal. The export infers the effective coupon
and default rates from the monthly accrual and default loss, and reads the
annual book yield directly from the calibrated bond. No cash account,
market-value or investment-trading outputs were in the independent build.
Dollar tolerance is $0.01 per cell, rate tolerance is 1e-10 as a decimal, and
identifiers, month numbers and dates must match exactly. Each fixed-rate case
compares 21 distinct numeric lines (17 monetary and 4 rate lines) plus 3 key
fields. The optional floater has 20 numeric lines (17 monetary and 3 rates)
plus 3 key fields and a check that the annual book yield is blank.

| Holding | Active months | Compared cells | Monetary cells | Over tolerance after alignment | Max absolute dollar difference |
|---|---:|---:|---:|---:|---:|
| b3_0000 | 6 | 144 | 102 | 0 | < $0.000000001 |
| s3_0005 | 114 | 2,736 | 1,938 | 0 | $0.000000016 |
| written_sink_call | 6 | 144 | 102 | 0 | < $0.000000001 |
| f3_0000 (optional) | 48 | 1,152 | 816 | 0 | < $0.000000001 |

All 630 field checks across the written case's 30 post-call months are
zero or blank. The written bond's six-month totals are $29.82 coupon cash,
$1,002.93 principal cash, $6.04 in default losses, and $17.05 realized gain.
The three core holdings have no distinct breaks and no engine findings.

**DOCUMENTATION SILENT.** The one distinct break in the optional floater
was the original sparse-curve time convention. The current bond method
(§2.1) describes interpolation across tenors only. The engine holds the
most recently supplied curve for missing months, a reasonable convention. At month 4, the first reset to use a missing curve row,
the engine held the month-0 3-month rate at 3.50% and added the 0.69% margin
for a 4.19% coupon. The original replication interpolated the month-3
3-month rate to 3.525% and added the same margin for 4.215%. This cut the
engine's monthly accrual to $746.65 from $751.10, a difference of $4.45 or
0.5931% of the original amount. The engine's month-6 coupon was $13.36
lower. Total coupons were $36,480.61 instead of $37,001.83, $521.23 or
1.4087% lower. Before alignment, this one cause produced 210 differing cells,
168 monetary and 42 rate cells across 7 distinct lines (6 monetary and
1 rate). The largest dollar difference was $73.51
in the final coupon at month 48 (3.1056% of the original coupon).
No other assumptions were changed.

Proposed addition to §2.1: “Interpolate between tenors on the same curve,
not between projection months. A missing scenario month uses the most
recent supplied row, and months after the last row use that last row.”
