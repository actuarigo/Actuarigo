# bm_myga, scenario 1, contractual runoff of opening holdings

Run `python check/replication/assets/rollforward/rebuild.py` from the repository root with Python 3 and PyYAML. The single output is `bm_myga_scenario_1_static_runoff.csv`. It includes the full opening portfolio: 225 bonds (195 fixed bullets, 15 fixed sinking funds, 15 floaters), 45 commercial mortgage loans, 15 CLOs, and 9 ABS tranches. The script reads the selected block, segment, portfolio, class assumptions, holdings, cash rate, and scenario directly from the starter. It uses the projection's 60-year horizon, not the separate 45-year EBS horizon.

**Asset-only fallback, not a reproduction of the unchanged starter block or its EBS solve.** It uses no engine output or engine code, only the actuarial documentation and the starter inputs.

## A1. Contractual holdings only, with positive cash retained

Asset classes §2.1 specifies that “The liability net cash flow for the month goes to cash. The strategy trades at those market values.” The starter's `a_rated_bonds` strategy invests 30%/40%/30% in 3/7/15-year bonds with a 1% cash floor and sells pro rata for shortfalls. This check does not calculate the block's liability cash flows, and does not take them from the engine. Cash available to trade and the holdings sold cannot be identified without that path. Both liabilities and the strategy are omitted, including the cash floor. The starter's explicit opening cash and 2% annual cash rate are retained. The CSV does not report a net block cash flow, trade gains, or the unchanged strategy under a guessed zero liability flow.

Class inputs set defaults and investment expenses to zero and do not set prepayment or extension. EBS §3.4 says the SBA solve replaces class or holding default rates with the BMA expected loss and downgrade costs by default. The starter SBA rules also replace reinvestment weights with 50%/50% in short and middle and impose 2 bp trading costs. This CSV does not apply that overlay, test SBA eligibility, use prescribed stresses, or solve for required starting assets. It repays the full 98 million in par and accumulates all proceeds with interest. Neither the direction of the net monthly flow difference nor the magnitude of divergence from the unchanged block can be inferred from this CSV.

## A2. Curve timing and floating resets

The starter gives scenario observations at months 0, 12, and 60. Asset classes §2.1 says a month without a supplied curve uses the most recent supplied curve. This calculation instead interpolates the 3-month spot rate linearly over time and carries forward the last observation. All floating holdings use the 3-month tenor, so no tenor interpolation is needed. A staircase holding the observed value until the next observation changes monthly cash flow by at most 2,164.98, monthly investment income by at most 750.15, and ending cash by at most 83,320.71 across the 60 years. It does not affect par or the holdings book.

A coupon paid at month end starts a new coupon period at that boundary, so reset rates use that month's curve, not the following month-end curve. The entered coupon covers a stub already in progress. A first projected period opening after a coupon due at valuation resets at the valuation curve. This interprets the documentation's “start of each coupon period.” A one-month rate observation shift changes coupon accruals and receipts, not principal. Opening accrual uses the entered coupon and the documented whole-month rule.

## A3. Sinking funds and mortgage calendars

The starter bond layout gives no unit for the mapped sink amount, but its 15 values are each approximately 10% of the opening par expressed as currency, not fractions. Those values are used as currency repayments. The interpretation affects timing, remaining par, and earned interest. Relevant dates are month-ends. The difference in calendar months from origination to valuation is taken as the elapsed amortization count. Each selected loan pays monthly at a fixed rate with no interest-only period. The initial level payment uses entered outstanding par and remaining amortization months. Substituting total amortization months would decrease regular principal and increase the balloon.

## A4. Holdings book equals outstanding par for these inputs

All 294 entered book values equal opening par. Asset classes §5 solves fixed book yield from monthly accruals and principal. In this special case the monthly coupon rate is the yield. Each month's accrual is opening par times that rate, and principal paid is opening par less closing par. Discounting and summing the accrual-plus-principal payments at that rate telescopes to original par because final par is zero. Thus asset classes §2.2's amortization, “book value × monthly book yield − interest accrued,” is zero. Each scheduled principal payment reduces book and par by the same amount. Floaters have no discount or premium to amortize. Market spreads and values are not needed for these metrics because there are no trades, callable holdings, or option-triggered extensions in this case.

## A5. CSV interpretation and checks

Month 0 reports opening balances with no period flows. Total asset cash flow is coupon cash plus principal cash plus interest on opening cash. Net investment income uses accrued holding interest rather than coupons collected, plus cash interest. Ending holdings book excludes both cash and accrued interest. The inclusive book column adds cash but not accrued interest, which is reported separately.

The opening holdings book and cash are 98,000,000 and 2,000,000. Holdings repay their last principal in month 180 (December 2040), leaving 145,942,075.27 in cash. Rows after month 180 show cash interest only through month 720. The script checks principal conservation, monthly book and accrued-interest roll-forwards, and monthly change in cash plus book plus accrued interest against investment income. These are arithmetic checks, not comparisons to an engine or reference projection.

## Reconciliation — bm_myga regular scenario 1

The results below compare the calculation with the native engine. The tied result is the aligned one, which holds each supplied curve until the next as the engine does, so it is not independent on that convention.

**Tied — static opening-portfolio runoff only.** The engine and independent projection agree on every one of 721 rows, including the opening row, for each of nine columns. The largest aligned residual is $0.00000107 in cash (also in book including cash), below the $2.94 portfolio threshold ($0.01 × 294 holdings). This is a portfolio threshold, not a test of 294 individual residuals. Holdings start at $98 million clean book and cash at $2 million. Principal repaid is $98 million. Last principal is at month 180 with $145,907,897.38 cash. Cash at month 720 is $355,702,181.21.

**Compared — unchanged native regular starter block, not tied.** Separate execution with shipped financials, 1,000 MYGA in-force rows, the standalone segment's cash and its 30/40/30 A-rated strategy, and no reporting valuation or SBA overlay. Do not treat the CLI's top-level “strategy none” line (the generic pool) as the segment's strategy. The segment's trades actually buy the short, middle and long templates, and projected liabilities settle in its cash. These engine cash flows are not used by the independent calculation.

### Differences with linear interpolation in time

The default calculation uses straight-line interpolation between observation months 0, 12 and 60. The native reader instead holds the earlier curve until the next supplied month. At the month-3 reset, the default uses 3.525% and the engine still uses 3.500% at 3m. The event affects $10 million in quarterly floating assets (15 bonds and 15 CLOs), so the extra accrual in month 4 is $10,000,000 × 0.00025 / 12 = $208.33, and the next coupon in month 6 is $625 higher. The first NII and accrued-interest breaks are month 4 (April 2026). The first total asset cash flow and cash breaks are month 6 (June 2026). Cash interest on the earlier missed receipts later amplifies the cash difference even after all principal is repaid.

Differences are native minus the default calculation. Percentages use the default amount in the worst-dollar month.

| Measure | First above $2.94 | Worst difference | Rows above $2.94 |
|---|---:|---:|---:|
| Coupon receipts | m6 −$625.00 | m60 −$2,122.25 (−0.946434%) | 18 |
| Principal receipts | None | <$0.000001 | 0 |
| Cash interest | m10 −$3.09 | m720 −$137.38 (−0.023419%) | 711 |
| Total asset cash flow | m6 −$625.00 | m60 −$2,164.98 (−0.048130%) | 713 |
| Net investment income | m4 −$208.33 | m60 −$750.15 (−0.330575%) | 717 |
| Ending clean holdings book | None | <$0.000001 | 0 |
| Ending accrued interest | m4 −$208.33 | m59 −$1,414.83 (−0.766907%) | 36 |
| Ending cash | m6 −$625.00 | m720 −$83,320.71 (−0.023419%) | 715 |
| Ending book including cash, excluding accrued | m6 −$625.00 | m720 −$83,320.71 (−0.023419%) | 715 |

### Native regular block scope

The separate native run shows $946,858.36 of net liability outflow and $521,268.07 of purchases in month 1. The static matched case receives the same $466,021.85 of coupons, principal and cash interest in that first month and thus ends with $2,466,021.85 cash. Native regular cash instead ends at $997,895.42, down $1,468,126.43 (59.53%) after liabilities and buys. The month-1 floor checks by hand: $1,519,163.49 pre-trade cash plus $97,613,338.10 holdings book plus $657,040.68 accrued, times 1%, is $997,895.42. The remaining cash is the amount invested. Native holdings book is $98,134,606.17, $521,268.07 above static ($97,613,338.10, +0.53%). The first sales are month 2 ($512,097.07 in proceeds). Total undiscounted liability outflow is $132,701,151.04. Total purchase par is $670,466,418.24, sale proceeds are $77,266,847.42, and net realized gains are $486,874.38.

At month 720 the native block has $184,883,059.73 clean holdings book against zero static book, and $1,876,396.80 cash against $355,702,181.21 static cash (−$353,825,784.41, −99.47%). Native gross asset receipts before sales, purchases and liabilities at that month are $8,998,344.93 against $586,502.42 (about +1,434%). This is a gross-flow comparison, not net change in cash or SBA sufficiency. The worst monthly NII scope difference is +$194,626.04 (+33.29%) in month 718. The valuation's separate 45-year SBA run changes scenarios, credit costs, trade settings, eligibility and the starting-asset determination. Neither run here ties it.

### Limits

- **First projected floating coupon.** The engine uses the entered coupon rate for the first projected coupon period, including when it starts just after a coupon paid on the valuation date, as asset classes §2.2 states. This check resets at the valuation curve on a coupon boundary instead. All 30 floating records have entered coupons equal to the month-0 index plus spread, so there is no effect in this case.
- **Sinking amount.** A blank amount basis is an amount in currency, as asset classes §3.1 states. This check infers the same from the size of the starter's amounts.
- **Partial withdrawals and the mortgage calendar.** Not sized here. The group withdrawal is the per-contract amount times the contracts in force at the start of the month (fixed deferred annuity §3, step 4). The month-end monthly loans with no interest-only period in this case make this check's simpler count of prior payments equivalent.
- **The full block does not tie.** No independent liability cash flow path is available here, and those monthly flows govern the strategy's cash available and shortfalls. All 1,000 starter rows omit the opening minimum cash value. The program's fallback rebuilds it from premiums without withdrawals, which is not the actual historical minimum of a record with past withdrawals. A full reconstruction of the contractual opening state would need those values or the history.
- **Not covered.** Floating coupons with materially different opening rates, floating mortgages, sale pricing, liabilities, EBS and snapshot reloading.

## Reproduce

From repository root, with Go and Python with PyYAML:

```sh
out=$(mktemp -d)
go run ./check/replication/assets/rollforward/reconcile/engine.go > "$out/static-native.csv"
go run ./cmd/actuarigo \
  -projection examples/starter/model/config/projections/all_blocks.projection.yaml \
  -blocks bm_myga -scenarios 1 -out "$out/regular" -policy-summary=false \
  -nonforfeiture none \
  -financials examples/starter/model/config/financials.yaml
PYTHONDONTWRITEBYTECODE=1 python check/replication/assets/rollforward/reconcile/compare.py \
  "$out/static-native.csv" --aligned-output "$out/static-aligned.csv" \
  --starter-native "$out/regular/scenario_1/asset_cashflows.csv"
```

The static Go harness uses the native asset engine and starter portfolio/class/layout/scenario inputs, block opening cash, and the strategy's configured cash rate only. No trading, liabilities, borrowing, floor, market-value output, or SBA is in the matched scope. The native total cash flow comparison sums coupons, principal and cash interest. The Python comparator checks the default CSV against a fresh calculation, then runs the same arithmetic with the staircase enabled.
