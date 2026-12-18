# Universal life independent recalculation

Scope is the starter `us_ulsg` block, scenario 1, gross liability cash flows, for the projection's 720 calendar months. The scripts take the projection directory and use its active line, in-force layout and file, assumption inheritance chain, COI and surrender charge schedules, shared 2015 VBT table linked from the starter, and scenario definition/CSV. They write full-precision Python float representations and no opening row. Monthly balance columns are weighted by expected lives unless named `per_policy`.

## Policy selection

- **U0003147, typical.** Least total relative absolute distance from the block medians for issue age, face, opening account value and modal premium, across all 5,200 records. Its account value is sufficient for the GPT corridor to bind later.
- **U0001829, feature-rich.** All 5,200 records are annual-pay, option A, nonsmoking UL1, and have the same blank optional fields and guarantee design. This female policy exercises the female COI multiplier, both target and excess commission, current and renewal rates, in-force surrender charges, positive charges waived under an otherwise effective guarantee, then a forced lapse without payment when the guarantee expires. To find a distinct stress case, inspected older female records with enough scheduled premium for the specified-premium test and ranked by low initial account value relative to face. No record among the first 90 of this focused search exercised both waiver and a binding corridor. No claim of exhaustive optimality.

## Choices where the product overview is incomplete

| Missing detail | Here | What another choice would change |
|---|---|---|
| GPT factors are referenced, not all printed | Use the conventional 7702(d) attained-age schedule (the specified endpoints and the worked example's age-60 factor are in the overview). | The benefit, NAR and COI change when the corridor binds. |
| Scenario sampling between input nodes | Use the most recent annual effective 10-year spot quote at or before the start of the rate-reset month, with valuation-date time zero. The frozen documentation-only run interpolated linearly before this convention was confirmed. | An end-of-month quote or linear interpolation changes credited interest, account values and cash flows. |
| Whether an explicit opening credited rate overrides an immediately due reset | At a reset on the first projected day there is no stub remaining, so take renewal. In both selected records the initial month is inside the opening guarantee period. | No effect for either selected record. |
| Select table behavior and ultimate construction | Use starter CSV metadata. Map nonsmoker to `NS`. If duration passes the last select column, use that column at the same attained age with the corresponding adjusted issue age, capped to the table's ages. The highest attained age represented in COI is 120, so blank maturity is 121. | Holding the last cell at the original issue age would materially lower later COI and mortality. |
| Surrender charge schedule beyond explicit rows | The final scheduled year is 10, and the amount is zero from year 11. Treat a missing duration as zero instead of holding the last tabular charge. | Holding year 10 would lower cash and surrender value indefinitely instead of ending the charge. |
| Matching rules | Interpret lists as first match, with an unconditional last rule. | Reordering or multiplying matching scalar rules could change COI. No preferred or smoker rows are present in this block. |
| Timing and accounting for guarantee expiry, failure and forced lapse | Count each month's specified premium due and actual gross payment at the start of the month, including issue and valuation month in the opening reconstruction. The guarantee ends at month start on attaining age 90. The paid-premium memo continues after expiry while in force, but the minimum due stops accruing. If the guarantee does not hold and a default occurs, calculate deaths and voluntary lapses first, then count remaining defaults as forced lapses with no payout. Missing zero-account or guaranteed lapse factors use the base lapse rate. | A later expiry, different debt or premium base, lapse before mortality, or a different rate override changes guarantee costs, claims and in-force counts. |
| Expense presentation | Total `expenses` includes premium tax. Maintenance combines the per-policy and asset-based charges. Commissions combine premium and account value amounts, with no configured chargebacks. | Other presentations can separate premium taxes or expense components without changing net cash flow. |
| Ending an expected-value policy path | Continue emitting rows through horizon after all lives leave, with zero balances, per-policy amounts and cash flows, retaining the calendar-age and discount diagnostics. | Omitting trailing rows affects joins, not financial measures. |
| Default flag at exact zero and surrender-charge retention | Treat a deduction exactly equal to funds as default, under the documented `at least` rule. Retained surrender charge is limited to available mid-month AV. | Using the scheduled surrender charge uncapped can change the reported retention column in low-balance months, but not the paid surrender benefit. |
| Optional projection PV reserve sign and horizon | Hold negative PV of future net cash flows at BOM/EOM, with zero after the configured horizon, no floor. These supplemental diagnostics are not statutory and do not imply the run selected a reserve. | A terminal liability or a longer horizon changes the PV materially if the policy remains active. |

## Coverage limits

Tier 1 includes the scheduled premium, premium load, policy and face fees, AV charge, COI, credited interest, withdrawals (zero in both records), death, voluntary and forced surrender, maturity logic, guarantee cost, maintenance and acquisition expenses, premium expense and tax, premium/AV commissions, net cash flow and discounting, counts and account/cash values. Neither selected policy reaches maturity in this horizon. No configured loan, rider, reinsurance or deficit, no dynamic lapse or grace, no alternative COI or AV charge base, no shadow account, and no horizon liquidation in this starter line. These are not extrapolated or reported as active.

Tier 2 is limited to the product overview's explicit projection PV formula and the AV/CV measures already output. Neither the product overview nor the US statutory overview specifies full Model 585 guaranteed funding, CRVM allowance and alternative minimum arithmetic or the VM-20 ULSG guarantee leg's funding formulas. Statutory formula reserves are omitted, as are VM-20 deterministic/stochastic calculations, assets, SBA and other scenarios. Any supplemental projection PV figures are not statutory reserves.

The frozen documentation-only calculation did not consult engine output, implementation or audit tools. Subsequent reconciliation aligned sparse interest-rate sampling, the paid-premium memo after guarantee expiry, and the default/voluntary lapse count split. The shared mortality table is a starter assumption input.

## Reproduce

From repository root, using Python 3 with PyYAML:

```sh
PYTHONDONTWRITEBYTECODE=1 python check/replication/ul/typical.py check/replication/ul/U0003147.csv
PYTHONDONTWRITEBYTECODE=1 python check/replication/ul/feature_rich.py check/replication/ul/U0001829.csv
```

Both commands also accept `--model` followed by the starter configuration directory. They assert sequence, finite values, policy-count continuity and AV/CV continuity before writing the output.

### Compare with the CLI

Build the CLI from the repository root, then run the companion check. It makes
temporary one-record copies of the starter configuration, runs scenario 1 with
no assets or reporting valuations, and compares all 720 months with both CSVs
in this directory. The check exits nonzero for a difference over 0.01 dollars
or 0.01 lives, and requires exact month keys, policy years and attained ages.

```sh
go build -o /tmp/actuarigo-ul ./cmd/actuarigo
PYTHONDONTWRITEBYTECODE=1 python check/replication/ul/reconcile.py /tmp/actuarigo-ul
```

Pass `--reference DIRECTORY` to test another set of the same two named CSVs.
The engine is run first with no projected reserve, then in three separate
nonstatutory projection-reserve runs. The product overview's [UL §4 Projection
row](../../../docs/actuarial/products/universal_life.md#4-reserves-and-valuation)
specifies “the present value of future benefits, expenses and commissions less
premiums, at the discount rate, with no floor; the account value; the cash
value.” The reserve check therefore compares negative PV of future net
cash flow, weighted account value, and weighted cash value at opening and
subsequent month boundaries. The starter's statutory VM-20 ULSG reserve is
not among those methods and was not checked.

The script's named mapping lists the exact scope. Total commission is compared
and its CLI upfront/trail split is checked for addition. A separate comparison
of premium and AV commission is not claimed because the CLI's split is by
policy year. For months with zero lives, unused rate and per-policy diagnostics
are blanked for like-for-like comparison, while every cash flow and count
remains in scope. Once all surrender charges have ended, the script uses
the direct per-policy cash value as the per-policy AV when dividing by rounded
CLI counts would lose precision.

## First breaks in the frozen comparison

The frozen Tier 1 comparison tied 29 of 49 measures for U0003147 and 30 of 49
for U0001829. Both now tie 49 of 49. Each of the three optional projection
reserve methods also ties for both policies. The table shows the first breaks
for the two causes and representative downstream effects. Differences are CLI
minus frozen calculator, and percentages use the frozen calculator value as
denominator.

| Output | U0003147 first break, change (% change) | U0001829 first break, change (% change) | Cause |
|---|---:|---:|---|
| Interest credited | 5, −$0.080589 (−0.155529%) | 3, −$0.024994 (−0.077826%) | [Sparse renewal quotes](#sparse-renewal-quotes) |
| Account value EOM | 5, −$0.080432 (−0.000533%) | 3, −$0.024937 (−0.000995%) | [Sparse renewal quotes](#sparse-renewal-quotes) |
| Cash value EOM | 5, −$0.080432 (−0.000711%) | 3, −$0.024937 (−0.000995%) | [Sparse renewal quotes](#sparse-renewal-quotes) |
| Net cash flow | 40, +$0.010211 (−0.013710%) | 50, +$0.010100 (−0.010222%) | [Sparse renewal quotes](#sparse-renewal-quotes) |
| Waived guarantee cost | No break | 266, +$8.024726 (+124.457%) | [Sparse renewal quotes](#sparse-renewal-quotes) |
| Specified premiums paid memo | 461, +$4,334.31 (+2.43902%) | 279, +$4,334.55 (+4%) | [Paid memo after expiry](#paid-memo-after-expiry) |
| Optional PV reserve EOM | 1, −$10.327726 (−0.7058%) | 1, −$2.119742 (+0.06338%) | [Sparse renewal quotes](#sparse-renewal-quotes) |

### Sparse renewal quotes

The product overview specifies that renewal rates may take a point from the
scenario but does not say which quote to use between nodes. The frozen
calculator interpolated. The reconciled calculator uses the last supplied
quote, matching the engine. For example, U0003147 resets at time 4 using the
time-0 annual rate of 4.20%, not the interpolated 4.206667%. The lower account
value also explains why U0001829 has less available to cover its month-266
charges and posts a larger waived guarantee cost.
Suggested addition to UL §3 step 1: “For a renewal rate drawn from a scenario,
use the most recent quote at or before the start of the reset month.”

### Paid memo after expiry

The overview explains when the guarantee ends, but not whether the paid
memo keeps counting. Both policies reach age 90 as another annual premium
falls due. The reconciled calculator still adds that payment to the memo,
without accruing more minimum due or extending protection. Suggested
addition to UL §3.4: “The paid-premium memo continues to add payments while
the policy is in force after expiry, but minimum due stops accruing.”

The calculator also aligned one count split below tolerance. In U0001829
month 282, the engine deducts voluntary surrenders from the post-death lives
before counting the rest as forced lapses. The forced count is lower by
0.000523377 lives (−0.210759%), while total lapses and payments are unchanged.
The separate `guarantee_lapses` CLI memo does not include defaults after
guarantee expiry, so the check derives forced lapses from total lapses and
the printed voluntary rate.
