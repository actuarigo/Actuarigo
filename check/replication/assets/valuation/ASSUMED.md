# Independent holding valuation

Run from the repository root with Python 3 and PyYAML:

```sh
python check/replication/assets/valuation/valuate.py
```

The script reads the starter configuration and three single-holding fixtures, not the engine or its outputs. It writes one CSV, `valuation.csv`. For a verification without replacing the checked-in CSV, pass `--out /tmp/valuation.csv` and compare the two files. The scripts and exhibits listed in the actuarial docs were not used as expected values. Section references in the Python source refer to `docs/actuarial/asset_classes.md`.

The CSV has two cases per security class across four dates, from December 31, 2025 through March 31, 2026. `*_from_spread` is a fresh price calculation from a supplied spread. `*_from_market_value` is a fresh solve from a supplied clean quote. It also reports the opening solved spread and reprices with that same spread at every date, which is the production roll-forward rule in §5. Rates are annual decimals, market values are clean currency amounts, date rows are after current-month cash flows, and empty output fields are not applicable. Cash is reported separately.

| Class | Debt or balance selected |
|---|---|
| Bond | Starter b5_0000, fixed bullet |
| Commercial mortgage | Starter m5_0000, fixed and amortizing with balloon |
| CLO | Starter c5_0000, floating with a reinvestment end and principal window |
| ABS | Starter a5_0000, fixed with a principal window |
| CMBS | New fixed WAC fixture with a principal window and early expected call |
| Schedule BA debt | New fixed bullet private-credit note |
| External | New path with accrued interest, recovery and a noncash default loss |
| Cash | Starter s_bm_myga opening balance. Cash has no holding spread solve in the documented approach |

## Conventions and impacts

- **A1. Illustrative market inputs.** The selected starter rows give opening clean quotes, but no holding-level input market spread. In the CLO row the `spread` header denotes its index margin, not the spread for discounting. The known-spread cases use a deliberately supplied 0.01 annual spread. The fresh inverse cases reuse the opening quote as a synthetic observation on each later date because no historical market quotes were supplied. Those later solved spreads are diagnostics, not the spread used in the documented roll-forward. Different quotations change the inferred spreads. The forward-price cases are not priced from the inverse cases.
- **A2. Calendar anchor.** If the maturity or window end is a month-end, the periodic payment schedule remains on month-ends. Otherwise it keeps the original day, clipped when necessary. §2.1 does not give an explicit end-of-month preservation algorithm. This matters if a window, reinvestment boundary or call date lies between alternative payment dates. Month-end valuation is after the coupon in a coupon month. Opening accrued interest is inferred for the starter rows and the CMBS and BA fixtures per §2.1. The external fixture explicitly supplies opening accrued interest.
- **A3. Scenario time interpolation.** §2.1 specifies tenor interpolation, but not interpolation between curve observation months. The starter input gives observations at months 0, 12 and 60; linearly interpolating each tenor separately gives the first three later observations. Stepwise holding would shift those prices, solved spreads and any coupons that reset at an affected observation.
- **A4. Floating reset mechanics.** For a coupon period immediately after a coupon month, take the preceding month-end curve as the start-of-period observation, with the opening in-progress coupon held as entered. For future resets, the annual effective forward from month (s) to (s+t) is `(DF(s)/DF(s+t))^(12/t) - 1`, using the unspread spot curve, then adding the index margin. At a reset boundary the forward has a zero start term and equals the scenario spot at the index tenor. The starter CLO has no floor or cap. Different start timing or compounding affects future coupons and hence both outputs.
- **A5. Mortgage amortization.** Count monthly remaining amortization periods as original amortization months minus elapsed whole calendar months. Use the level installment calculated from opening par and retain it until the balloon. The selected mortgage has zero interest-only months, no CPR and no extension, avoiding questions about fractional payment periods, adjustable-rate amortization and prepayment/penalty behavior. Different amortization counts change the principal timing.
- **A6. Solve method.** Use monotone bisection on the documented inclusive spread interval, restricted to the positive-cash-flow fixtures. The docs do not specify a numerical tolerance. Verify the solved spread reproduces the clean quote within 0.0000001 currency units, and reinvert the known-spread cases within 0.000000000001 in rate. The method targets stable numerical checks, not engine rounding or error behavior.
- **A7. Cash.** §§1 and 2.1 explain cash as a balance and define its monthly earned rate when one is set. §5 does not supply a cash clean-price or spread equation. To show a cash balance without modeling portfolio flows, use the starter standalone opening amount as an isolated holding with no interest or new flows. The balance-only rows report it as carrying value, and the inverse rows flag that a cash spread is not defined. No cash spread or curve sensitivity is asserted.

The sample is one holding per security class. It does not attempt to cover all payment structures, callable bond exercise, mortgage extensions, all external scenario options, or portfolio or regulatory overlay runs. It discounts contractual cash flows without adding modeled defaults in keeping with §5. The external fixture is already net of defaults under §4 and treats its supplied recovery as cash and its separate default loss as noncash. The fixture's principal, recovery and default loss total its opening par.

## Actual-engine reconciliation

The temporary tagged probe in `valuation_probe.go.txt` loads each starter row or synthetic record in its own portfolio using `assets.LoadPool`, with no trades, added defaults, investment expense, or liability cash flows. It uses the starter scenario loader and the production `Project` holding snapshots at months 0–3. The CMBS is loaded as WAC (the same fixed rate used in the independent fixture) and keeps its stated expected call. Schedule BA is loaded as its own debt class and the external fixture loads its separate cash interest, principal, recovery, and noncash default loss columns. Cash runs in a separate empty portfolio, at zero interest, with only the starter opening balance.

For the +100 bp cases, the probe exercises the production price kernel at opening (an opening snapshot would merely echo the quote) and overrides only the calibrated stored spread for the monthly pricing run. For the actual clean quote, the probe leaves the engine's load-time solve and monthly roll-forward unmodified. It also cross-reprices each independently solved later spread on the live rolled state. As no fixture has a price-dependent call, extension, or trade, injecting that spread cannot change the economics of the flowed state. This check verifies its price, not that the live run solves a new spread. For a true inverse at each later date, the probe separately exports the actual holding snapshot with its rolled par, book value, accrued interest, current coupon, and remaining terms or path. It replaces only the clean quote, shifts the engine's scenario so the target month is month 0, and loads the resulting files as a new close. That exercises normal production calibration and does not change or stand in for the uninterrupted roll-forward. The +100 bp price on the reloaded holdings matches the live-state +100 bp price exactly at all 21 asset-months, and the cross-price check independently verifies the root on the live state. Cash has no inverse solve.

A price, accrued interest, or cash balance ties if the unrounded absolute difference is below $0.01 per holding. For an inverse spread, also compare to 1e-10 in annual decimal rate (0.000001 bp), and reprice independently at the engine's solved spread to express the difference in dollars. Rate precision is not a substitute for the price check because the same spread difference has different value effects at different durations.

The original `valuation.csv` is preserved. The baseline ties **18/60 comparable rows**. The first break is January 31, 2026. The +100 bp bond price is $212,168.26 in the engine vs $212,143.31 independently, a difference of +$24.94 (+0.01176%). The baseline inserted a small upward move in the scenario's January spots. The engine holds the December rates until the next supplied observation, so for this fixed bond the engine discounts at lower rates and gets a higher price. The largest production roll-forward break is the March ABS at +$169.75 (+0.03540%). Replacing time interpolation with carry-forward removes all 42 row breaks. No accrual breaks or opening spread breaks existed in the baseline. The 21 later diagnostic cross-prices all miss their input quote on the baseline and all tie on the aligned inputs.

| Holding | Baseline known-spread tied / compared | Baseline quote-case tied / compared | Aligned known-spread tied / compared | Aligned quote-case tied / compared |
|---|---:|---:|---:|---:|
| Bond | 1/4 | 1/4 | 4/4 | 4/4 |
| Commercial mortgage | 1/4 | 1/4 | 4/4 | 4/4 |
| CLO | 1/4 | 1/4 | 4/4 | 4/4 |
| ABS | 1/4 | 1/4 | 4/4 | 4/4 |
| CMBS | 1/4 | 1/4 | 4/4 | 4/4 |
| Schedule BA debt | 1/4 | 1/4 | 4/4 | 4/4 |
| External | 1/4 | 1/4 | 4/4 | 4/4 |
| Cash | 4/4 (balance only) | 0/0 | 4/4 (balance only) | 0/0 |
| **Total** | **11/32** | **7/28** | **32/32** | **28/28** |

The denominator counts each comparable date row once, not each observation within it. There are eight comparable rows per security class, four cash balance rows, and four unmatched cash inverse rows. The aligned quote cases contain seven original opening solves and 21 rebased later solves, all tied. The aligned maximum errors are $5.24e-10 on the opening-spread price roll, $2.33e-10 on known-spread prices, and 3.89e-16 in solved spread (annual decimal) with an independently measured price impact at most $4.95e-10. The maximum live cross-price error is $2.62e-10. Accrued interest and cash are exact.

**Classifications.** No distinct ENGINE, DOC WRONG, DOC SILENT, or REPLICATION findings within this stream after the shared scenario item is counted once across the audit. The one shared DOC SILENT item is the treatment of sparse observation months in the current actuarial chapter (it describes linear interpolation by tenor, not observation time). Suggested sentence for §2.1: “A projection month without a supplied interest-rate curve uses the preceding month's curve, and months after the last supplied curve keep using it.” Calendar anchor and amortization interpretations introduced no numerical difference on this sample. The explicit A4 reset and A6 precision assumptions likewise did not expose engine or documentation conflicts here.

Reproduce from the repository root (Go on `PATH`):

```sh
d=$(mktemp -d)
export PYTHONDONTWRITEBYTECODE=1
a=check/replication/assets/valuation
python "$a/valuate.py" --out "$d/baseline.csv"
cmp "$d/baseline.csv" "$a/valuation.csv"
python "$a/valuate.py" --carry-forward --out "$d/aligned.csv"
python "$a/bind.py" "$d"
(
  audit_test=$(mktemp assets/zz_valuation_probe_XXXXXXXX_test.go) || exit
  trap 'rm -f "$audit_test"' EXIT
  cp "$a/valuation_probe.go.txt" "$audit_test" || exit
  AUDIT_VALUATION_DIR="$d" go test -tags audit ./assets -run '^TestAuditHoldingValuationProbe$' -count=1
)
python "$a/compare.py" "$d/actual.json"  # expected exit 1 for the unaligned curve
python "$a/compare.py" --carry-forward "$d/actual.json"
```
