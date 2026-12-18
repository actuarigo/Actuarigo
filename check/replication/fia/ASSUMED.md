# Starter fixed indexed annuity clean-room reconstruction

Run both entry points from the repository root with Python 3 and PyYAML.

    PYTHONDONTWRITEBYTECODE=1 python check/replication/fia/typical.py
    PYTHONDONTWRITEBYTECODE=1 python check/replication/fia/complex.py

Each writes one 720-row CSV, one row per calendar month in base scenario 1. Amounts are group totals unless labeled per policy, benefits and expenses are positive outgo, and net cash flow is signed from the insurer's perspective. The starter projection horizon is used, not the horizon of the separate EBS valuation.

## Policy selection

All 850 records have the same plan, a count of one, single premium, both specified INDEX and FIXED strategies, a supplied minimum cash value, and no in-force rate or return override. These cases differ in when their contractual features interact.

- **Typical X0000202** has the median issue cohort (2022), issue age 66 near the median 66.5, opening account value 86,840.83 against a median 100,441.16, and about 63% in INDEX against a median 70%. Its partial initial term ends in projection month 10, and several years of charges remain.
- **Interacting X0000150** is age 77 at February 2019 issue. Projection month 1 is both the first INDEX term-end and the final charged month. In month 2 it crosses into the 25% annual surrender band with no charge while the opening hedge settles and a replacement hedge is purchased. Its attained-age-95 maturity occurs at term end in month 133, so maturity pays the INDEX credit as the contract terminates. Earlier maturity improves coverage of interactions with hedge settlements. It does not add an absent contractual feature.

## Formula and scope decisions

- **Scenario sampling.** The interest scenario supplies 1-year observations at months 0, 12, and 60. The permitted sources do not give a projection-time fill rule. Use linear interpolation by elapsed projection month, flat outside supplied observations, and read at the start of the term. Carrying the last observation forward instead would lower the new budget by about 0.00417 percentage points in month 2 and 0.04167 percentage points in month 11, and lower resulting credits and payoffs.
- **Budget-funded specified method.** The product overview describes specified credit and option-cost renewal separately, but the starter assumptions state this strategy credits the option budget grown over its 12-month term at the 1-year rate. Apply max(0, r + spread) times (1 + r) and pay only the unaccumulated budget as hedge cost. Use a single tenor spot for the entire term. A generic specified method with no schedule would produce zero credit and no funded payoff, inconsistent with the starter description.
- **Opening term.** The record gives elapsed months but no credit or original purchase rate. Use the valuation-date rate stated in the assumptions as a proxy for the historical start rate. Grow the budget for the full 12 months, not just the remaining months. This gives 3.4706% versus about 3.36% using one month of accumulation in the one-month stub. There is no new budget or hedge cost in the opening segment. Use the opening INDEX balance for all opening contracts as the hedge notional, not the eventual surviving balance. Historical start rates could change the opening credit and payoff.
- **Hedge timing.** FIA §3.6 explicitly places the payoff in the month the next term starts. The starter and surrounding prose say the term's end more generally. Use the precise FIA table and pay in the next month at cash flow timing, even if the policy matured with a hedge still held. Opening payoffs are in months 11 and 2, respectively. Crediting and terminating policies one month earlier than settlement does not remove the payoff. Settling on the credit month instead moves the entire positive payoff one row earlier and increases its PV at a positive discount rate. Dropping payoffs on policy termination instead omits about 208 and 1,347 respectively. No term ends near the projection horizon for either policy, so final-horizon edge cases do not affect this check.
- **Mortality improvement.** FIA §5 gives a 2026 factor of 0.8092956890 on the age-60 base rate. That identifies (1 − Scale G2 at attained age) raised to calendar year minus 2012, not a product along consecutive attained ages. Use the published sex-specific rate, increment age on the policy anniversary, and use the calendar year of each month. Hold the final improvement age if needed. Neither policy reaches it. Using issue age, policy year rather than calendar year, or a cohort-diagonal product changes deaths and survivor weights.
- **Surrender and minimum cash value.** Repeat the final lapse rate, use the charge only within the stated schedule, and use the next month’s charge for month-end cash value. Inherit line expense and discount inputs from the parent assumption file and let the explicit null disable dynamic lapse and the other product's account value settings. Grow the supplied minimum cash value at effective annual 1%, with partial-month growth to cash flow timing and full growth to month-end. The product overview does not specify how to accrue the guarantee within a month. A beginning- or end-of-month guarantee at cash flow timing would slightly change the displayed amount and alter payouts only if the floor bound. It does not bind here. The reported surrender charge is the contractual charge before any floor, rather than the reduction in payout when the floor binds.
- **Maturity.** Pay the greater of the timing account value and timing minimum cash value, plus the term-ending INDEX credit on the timing INDEX balance. Do not grant trailing half-month FIXED interest. An alternative reading of FIA §3 would floor the combined account and credit rather than floor before adding credit. Both yield the same result for these policies.
- **Reporting.** Month-end strategy and account balances and credited interest are for surviving contracts. The account value at timing is for beginning in-force contracts before exits. End-of-month per-policy values are zero after termination rather than hypothetical values. Calendar and policy-year diagnostics continue over the full monthly grid.
- **Inactive items and excluded valuations.** There is no projected new premium, load or bonus, annuitization, MVA, partial withdrawal, rider benefit, commission, chargeback, tax, acquisition or premium expense, or terminal surrender. The zero policy fee input remains zero in reporting. This is not a general FIA implementation. FIA §2.2 says the annuity purchase basis is read only by US statutory reserves. No projection reserve is assigned to bm_fia. The Bermuda EBS valuation assigns SBA, which is out of scope along with asset projections, combined block cash flow, SA, risk margin, US statutory reserves, and multiscenario calculations. Account and cash values and discounted liability flows are included.

## Verification and protocol

Both commands ran without engine output. Across all rows I checked finiteness, sequential month numbers, count conservation, BOM/EOM carry-forward of counts and balances, strategy totals, and the monthly net PV identity. I verified the selected maturity and opening hedge event months in the recalculation.

I read the root instructions, the FIA product overview and relevant user EBS excerpts, and the starter projection, assumptions, input layout, in-force, scenario, EBS configuration, and mortality inputs. An initial file locator matched some prohibited spec paths by filename only. No spec content, engine source, tests, audit scripts, previously existing check scripts, or engine outputs were opened. Nothing was compared to the engine and the engine was not run.


## Reconciliation addendum

The initial reconstruction above was frozen and run before the engine comparison. The final CSVs differ as follows.

- Between supplied monthly interest curves, use the most recent observed curve, not linear time interpolation. The scenario-format section of the engineering reference explicitly gives this convention. The FIA product page does not say how omitted projection months are handled. The growth input is still the term-length tenor rate read at the term start.
- Keep `surrenders` as full-surrender cash outgo in the independent CSV and expose `surrenders_including_maturity` as the comparable gross engine column. Its maturity component is visible separately and is not an additional outgo when reconciling engine net cash flow.
- `index_credit_INDEX` includes the term-end credit paid at maturity as well as the term-end credit kept in the account by survivors. `fixed_interest_FIXED` includes pre-exit interest on all BOM contracts and the remaining interest on survivors. `interest_credited` is their sum. These are AV roll-forward amounts rather than additional cash flows. The three AV amounts released on exit are calculated independently.
- Per-policy EOM values in the CSV are zero when there are no survivors. The engine reports a nonzero per-policy EOM cash value equal to the minimum cash value on each terminal month, even though zero contracts, account value, and total cash value remain. The separate `cash_value_per_policy_eom_detail` column reproduces that reporting convention by exposing the end-of-month guarantee in that month. The survivor-only per-policy value stays zero. Inactive post-maturity hypothetical rate diagnostics are not cash flows or balances, and rate comparisons are limited to months with BOM exposure.
- The engine exposes an opening guaranteed minimum in policy summary, but not a monthly guaranteed-minimum series for this run. Both guarantees remain well below the actual `cash_value_per_policy_at_timing` until maturity. The minimum cash value does not top up any payment. The totals and all paid cash amounts can be checked without inferring the unexposed guarantee path.


## Same-input engine verification

From the repository root, build `go build -o /tmp/actuarigo-fia ./cmd/actuarigo` and run the two independent projection commands above. Then run:

    PYTHONDONTWRITEBYTECODE=1 python check/replication/fia/compare_engine.py --engine /tmp/actuarigo-fia --scratch /tmp/fia-audit

The verifier copies exactly one original in-force header and record to each scratch model, then uses the original layout, assumptions and scenario descriptor, with scenario 1. It removes other lines, assets, structure, and reporting valuations. It runs the CLI with no projection reserves, nonforfeiture basis, or financial statements and requests record detail. The 50-column mapping in the verifier includes explicit gross/full surrender and conditional CV aliases, and derived EOM count and BOM cash value. It checks 720 months per policy at 0.01 dollars or count units. All 50 columns tie for both records. The largest absolute final differences are 0.00022432 (typical) and 0.00011942 (feature), both compounded print rounding in derived per-policy amounts. No Tier 2 reserve is selected in the projection and the starter valuation's SBA is excluded.

## First comparison diagnostics

Optional `--original /tmp/fia-audit/original` uses the first independent CSVs if available in the audit workspace. Initial status was 21/45 field series tied for each record, with 4,811 failing cells for X0000202 and 2,016 for X0000150. Below are all first breaking months and deltas (CLI minus original, with percent relative to the original magnitude and N/A if zero). The comparison already applies the full-surrender and BOM aliases. A first breaking amount can be downstream of an earlier difference in the sparse curve applied to option budgets. See the reconciliation addendum for non-economic credit and surrender display aliases. The without-survivors raw cash value difference is isolated in the final validation by the conditional alias.

| Mapped field | X0000202 (month / delta / percent) | X0000150 (month / delta / percent) |
|---|---:|---:|
| `death_benefits` | 23 / -0.0193 / -0.02735% | 14 / -0.0240 / -0.00319% |
| `maturities` | 310 / -18.7144 / -0.26614% | 133 / -74.0979 / -0.18662% |
| `option_budget` | 11 / -22.8482 / -1.22850% | 2 / -7.2257 / -0.12422% |
| `hedge_cost` | 11 / -22.8482 / -1.22850% | 2 / -7.2257 / -0.12422% |
| `hedge_payoff` | 23 / -24.4457 / -1.26821% | 14 / -7.7281 / -0.12824% |
| `net_cash_flow` | 11 / +22.8482 / +7.45851% | 2 / +7.2257 / +0.11304% |
| `pv_net_cash_flow` | 11 / +21.9849 / +7.45851% | 2 / +7.1860 / +0.11304% |
| `account_value_bom` | 23 / -23.2548 / -0.02737% | 14 / -5.5358 / -0.00319% |
| `account_value_eom` | 22 / -23.2548 / -0.02737% | 13 / -5.5358 / -0.00319% |
| `cash_value_per_policy_at_timing` | 23 / -24.4484 / -0.02735% | 14 / -7.7942 / -0.00319% |
| `cash_value_per_policy_eom` | 22 / -24.4484 / -0.02737% | 13 / -7.7942 / -0.00319% |
| `index_credit_INDEX` | 22 / -23.2548 / -1.26821% | 13 / -5.5358 / -0.12824% |
| `av_INDEX` | 22 / -23.2548 / -0.04307% | 13 / -5.5358 / -0.00431% |
| `cash_value_eom` | 22 / -22.4177 / -0.02737% | 13 / -5.5358 / -0.00319% |
| `pv_option_budget` | 11 / -21.9849 / -1.22850% | 2 / -7.1860 / -0.12422% |
| `pv_hedge_cost` | 11 / -21.9849 / -1.22850% | 2 / -7.1860 / -0.12422% |
| `pv_hedge_payoff` | 23 / -22.5091 / -1.26821% | 14 / -7.3548 / -0.12824% |
| `fixed_interest_FIXED` | 1 / +0.1560 / +0.18409% | 1 / +0.6949 / +0.42727% |
| `surrenders` | 23 / -0.0955 / -0.02735% | 14 / -0.0382 / -0.00319% |
| `cash_value_bom` | 23 / -22.4177 / -0.02737% | 14 / -5.5358 / -0.00319% |
| `cash_value_per_policy_bom` | 23 / -24.4484 / -0.02737% | 14 / -7.7942 / -0.00319% |
| `account_value_per_policy_eom` | 22 / -25.3614 / -0.02737% | 13 / -7.7942 / -0.00319% |
| `account_value_at_timing` | 23 / -23.2548 / -0.02735% | 14 / -5.5358 / -0.00319% |
| `death_benefit_per_policy` | 23 / -25.3614 / -0.02735% | 14 / -7.7942 / -0.00319% |
