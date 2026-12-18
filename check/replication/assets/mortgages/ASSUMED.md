# Starter commercial mortgage loans

This started as a docs-only, loan-level cash flow replication, not a regulatory validation. It uses the base starter asset assumptions on two holdings in `p_us_wl`: CM1 `m2_0000` and CM2 `m2_0005`. Both are fixed-rate, monthly-pay loans with no interest-only period and book value equal to par at the valuation date. Both balloon before the original amortization term ends. No engine code, tests, or results were used to build the independent schedule.

Run from the repository root with `python3 -B check/replication/assets/mortgages/replicate.py` (Python 3 and PyYAML). It reads `examples/starter/model/config/projection.yaml` with its run dates from `projections/all_blocks.projection.yaml`, the selected portfolio and mortgage class assumptions listed there, the listed holding layout, and the listed holdings CSV. It writes `monthly.csv` next to the script by default. Pass `--output PATH` to specify another output file.

## Documented rules and conventions

| Topic | Treatment and effect |
|---|---|
| Timing and day count | Asset classes §§2.1–2.2 documents month 1 as the next calendar month, month-end payment, and monthly accrual of opening par after default times note rate divided by 12, without day count. The selected monthly schedules have no stub or unpaid accrued interest at valuation, and the layout supplies none. Even February has a full month's accrual. The projection's liability cash-flow timing factor is not used on the assets. |
| Remaining amortization | Asset classes §3.2 uses the amortizing payments left, but does not specify boundary counting for an in-force loan. Subtract whole calendar months elapsed through the valuation date from original amortization months, assuming installments through the valuation month have been paid. This yields 15 and 95 installments in the amortization calculation for the two holdings, respectively. A one-month boundary change changes the regular payment and balloon, but not maturity. |
| Maturity presentation | Asset classes §3.2 describes the balloon as par left at maturity and describes the extension test at maturity if a balloon remains after scheduled principal. The CSV separates a normal scheduled principal installment in that month from the residual balloon. A reporting convention that calls all maturity principal the balloon only reclassifies the maturity amount. For comparisons that combine both, sum `scheduled_principal` and `balloon`. |
| Annual defaults and CPR | The mortgage class input sets annual default rate and investment expense to zero, has no prepayment/extension, and supplies no holding-level override via the layout. Asset classes §3.2 says blank CPR is zero. The portfolio uses par-decrement and docs §§2.1–2.3 specify a start-of-month default write-down. The base case does not apply a VM-20 or EBS overlay or model sales or reinvestment. Each loan has zero default cost and prepayment in every month, so this does not exercise nonzero timing, default or CPR behavior, or the book treatment for a nonzero prepayment. The script rejects nonzero default or CPR and does not support interest-only, floating, or extension cases. |
| Book yield and value | Asset classes §5 uses discounted monthly interest accrual and expected principal to solve the monthly book yield, and §2.2 specifies effective-interest amortization and a move to par at maturity. Bisection bracket and iterations are numerical choices, not book-yield assumptions. With initial book equal to par, no defaults, no prepayment, and payment monthly, yield equals the monthly note rate and book remains at par, apart from floating-point noise. |
| Rounding and retired holdings | The docs do not specify cash rounding or a loan-level CSV format. No intermediate cent rounding is applied. Output monetary values are serialized to 12 decimal places, so tiny nonsubstantive residuals can occur. After payoff, all numeric monetary fields are zero through the configured projection horizon. |

The output is sorted by asset ID and projection month. `scheduled_interest` is interest cash paid, `default_cost` is the monthly dollar loss, `book_amortization` is the signed adjustment before principal repayments, and all closing balances are after the month's loan payments and before any portfolio trades.

## Native engine tie-out

From the repository root, regenerate the original replication into a temporary
file, export each native one-holding projection, and compare them:

```sh
audit_dir=$(mktemp -d)
audit_case=check/replication/assets/mortgages
python3 -B "$audit_case/replicate.py" --output "$audit_dir/replica.csv"
go run "$audit_case/engine_export.go" > "$audit_dir/engine.csv"
python3 -B "$audit_case/compare.py" "$audit_dir/engine.csv" "$audit_dir/replica.csv"
```

The exporter loads the starter projection, its interest scenarios, and the
actual CML class and portfolio assumptions and holdings layout for `p_us_wl`.
It projects each selected loan on its own, unscaled and held to maturity,
under starter scenario 1 for all 720 months from the 2025-12-31 valuation.
It reads opening balances, cash flows, and closing balances directly from
the native portfolio result rather than reverse-engineering them.
Opening balances after January 2026 are prior-month closing balances.
An absent prepayment vector represents zero in this zero-CPR case.

The comparator joins on holding and month, compares date and rating exactly,
and compares all nine matched amounts at an absolute tolerance of $0.01.
It compares reported principal to the sum of the independent scheduled
principal, balloon, and prepayment. The engine does not emit a stand-alone
balloon amount. Market value, cash balances, and other native output series
that the independent schedule does not reconstruct are not compared. The
replication script is unchanged, and regenerating its output reproduced
the original `monthly.csv` byte for byte.

| Holding | Months tied / compared | Dollar checks tied / compared | Label checks tied / compared | Maximum absolute dollar difference | Distinct monetary breaks |
|---|---:|---:|---:|---:|---:|
| `m2_0000` (CM1) | 720 / 720 | 6,480 / 6,480 | 1,440 / 1,440 | $0.000000000319 | 0 |
| `m2_0005` (CM2) | 720 / 720 | 6,480 / 6,480 | 1,440 / 1,440 | $0.000000004194 | 0 |

There is one shared **DOCUMENTATION SILENT** presentation convention, and
no valuation or cash-flow break to turn into a failing audit test.
Asset classes §3.2 says “Principal at maturity | The par left: the balloon”
but does not map the regular installment and residual balloon to the
reported principal. The first apparent difference in each case comes
from comparing the independent balloon column alone to the engine's
total, not from the loan paying a different amount:

| Holding | First apparent difference | Independent regular principal | Independent residual balloon | Engine total principal | Regular amount as share of engine total |
|---|---|---:|---:|---:|---:|
| `m2_0000` | Month 3, March 2026 | $11,527.17 | $142,362.20 | $153,889.38 | 7.49% |
| `m2_0005` | Month 23, November 2027 | $4,356.35 | $368,882.34 | $373,238.68 | 1.17% |

Rounded components may not sum to the rounded total. The remaining-term
boundary was also implicit in §3.2, but the original replication's 15
and 95 remaining installments matched, so it caused no apparent break.
There were no ENGINE, DOCUMENTATION WRONG, or REPLICATION breaks.

Proposed clarification for Asset classes §3.2:

> To find the installments already paid, count backward on the loan's
> payment dates from maturity. Count dates on or before the valuation
> date but after the interest-only period ends. Subtract those payments
> from the original amortization payment count.
>
> At a mortgage's maturity, the cash-flow report includes the regular
> principal installment and the balloon paid in total principal. It
> does not show the balloon in a separate column.
