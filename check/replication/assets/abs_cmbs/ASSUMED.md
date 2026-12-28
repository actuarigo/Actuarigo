# ABS and CMBS replication assumptions

Run from the repository root with Python 3 and PyYAML:

```sh
python3 -B check/replication/assets/abs_cmbs/replicate.py
```

The script writes `monthly.csv` next to itself, or to a path supplied through `--out`. It implements the fixed/WAC non-callable tranche cases in Asset classes §§2, 3.3, and 5, with no engine dependencies.

## Holdings and basis

- ABS uses the unchanged equipment holding `a3_0000` and student holding `a3_0001` from `examples/starter/model/config/assets/abs_us_fda.csv`. It reads the starter projection's valuation date, the structured class's zero default rate, and the portfolio's balance-decrement method.
- CMBS is documented but no CMBS holdings are supplied in the starter model. The two written one-holding files here are illustrative only. `rep_cmbs_window` has a quarterly WAC, a six-date principal window, and an illustrative 1.2% annual net default rate. `rep_cmbs_balloon` has a semiannual fixed coupon, a single-date bullet, premium book value, and an illustrative 2.4% annual net default rate. The input fields follow the starter ABS layout where shared, with explicit structure and a holding-level default override. The reconciliation layout maps the fixture column `annual_default_rate` to the engine holding field `default_rate`, without changing the rate or editing the fixture.
- This is a holding-level, no-trade projection on the ordinary starter asset basis. It does not apply the Bermuda EBS or US statutory default overrides. All cases omit optional expected calls and optional rate-triggered CMBS extensions. The latter would require selecting a scenario, solving a market spread, supplying extension parameters, and testing the trigger. No market or portfolio balances are projected. Structured tranches have no CPR or collateral waterfall.

## Timing and calculation conventions

- Cash is paid at calendar month-end with no day count, as documented. Coupon dates are anchored to the contractual end day, capped at the target month's last day. This interprets the wording as day-of-month with clipping rather than end-of-month stickiness. For these fixtures that choice changes neither payment month nor inclusion in the principal window.
- All four records omit opening accrued interest. It is derived from whole months since the last coupon date, then decremented for each monthly default along with par and book. Interest accrual uses post-default, pre-principal par. Payment frequency determines payment dates and not how monthly accrual is calculated.
- Book yield uses the contractual monthly accrual and principal schedule before defaults. “Expected principal” in Asset classes §5 is taken as the scheduled principal in these cases, not a loss-adjusted flow. Defaults are explicitly recognized in the monthly roll, avoiding a second default allowance in yield. Using loss-adjusted flows to solve against opening book instead would lower the synthetic CMBS yields. No opening accrued interest is included in book yield because it discounts future accrual rather than coupons. The numerical yield solve uses bisection with monthly bracket [−0.25, 0.25], 100 iterations, and exact coupon divided by 12 at par, where the formula solves algebraically. No fallback is required for the selected cases.
- Documentation specifies no decimal rounding or output precision. Calculations use unrounded binary64 amounts and CSV serialization preserves their round-trip precision. Final par and book are set to exact zero after settlement to avoid numeric residuals. Outputs run through maturity independently for each holding. There is no month-zero or post-maturity padding.
- Structured principal is scheduled in the reconciled output, including a single-date bullet. `balloon` is kept as a comparison column and is zero on the engine reporting basis. `--baseline` instead puts a one-date bullet in `balloon`, with no impact on total principal or balances. Interest paid is coupon cash, and interest accrued is the monthly earned amount. Default cost is positive and deducted from income. `book_beg` and `book_end` are opening and closing balances. Market value does not enter these reported cash flows or book values. The engine still reads it for market spread calibration. The legal final date is informational.

## Reconciliation

Run from the repository root with Go on PATH. The baseline comparison intentionally exits 1.

```sh
go run check/replication/assets/abs_cmbs/engine.go >/tmp/abs_cmbs_engine.csv
python3 -B check/replication/assets/abs_cmbs/replicate.py --baseline --out /tmp/abs_cmbs_baseline.csv
python3 -B check/replication/assets/abs_cmbs/compare.py /tmp/abs_cmbs_baseline.csv /tmp/abs_cmbs_engine.csv

python3 -B check/replication/assets/abs_cmbs/replicate.py
python3 -B check/replication/assets/abs_cmbs/compare.py check/replication/assets/abs_cmbs/monthly.csv /tmp/abs_cmbs_engine.csv
```

The harness uses the starter's December 31, 2025 valuation date, portfolio assumptions and structured class assumptions. It loads the two ABS holdings using the starter ABS layout and the two CMBS holdings using the explicit fixture layout above. It then calls `assets.Project` once per holding, with no trades, scale, cash floor, liability cash, or market revaluation. The harness maps the result's total principal to scheduled principal because no calls or prepayments occur and the engine does not report a separate cash amount for a structured bullet. Opening balances come from the engine at valuation and the prior engine month thereafter. The comparator requires matching keys and dates, checks every dollar column within $0.01 and separately checks rate columns within 0.000000001 in decimal form.

| Holding | `--baseline` tied / compared | Default tied / compared | Largest default dollar difference |
|---|---:|---:|---:|
| `a3_0000` equipment ABS | 46 / 46 | 46 / 46 | $0.0000000021 |
| `a3_0001` student ABS | 62 / 62 | 62 / 62 | $0.0000000052 |
| `rep_cmbs_window` quarterly WAC | 22 / 22 | 22 / 22 | $0.0000000002 |
| `rep_cmbs_balloon` semiannual bullet | 17 / 18 | 18 / 18 | $0.0000000001 |
| Total | 147 / 148 | 148 / 148 | $0.0000000052 |

- **One-date bullet.** This is the one difference in convention. In month 18 (June 2027), the semiannual CMBS pays $96,421.69 of principal after defaults. `--baseline` puts it in a separate balloon column. The engine treats the one payment as scheduled principal, so $96,421.69 (100% of the balloon) is scheduled principal, which is zero in the baseline. Total principal is the same ($0.00 difference, 0%). Asset classes §3.3 says the payment of a one-date window is reported as scheduled principal. The default mode follows the engine, so the check is not independent on this allocation.
