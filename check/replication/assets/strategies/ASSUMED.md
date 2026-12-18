# Scope and conventions

This is an independent projection of the common asset strategy rules in
`docs/actuarial/asset_classes.md` §§2, 5 and 6, not a Bermuda EBS or US
statutory valuation. The two named strategies are discovered from the starter
block configuration. Both are Invest new money by weight with pro rata
sales. The VM-20 alternative, the EBS prohibition on borrowing, and
basis-specific spreads and defaults are outside this standalone case.

| ID | Choice and effect |
|---|---|
| A1 | Run the same five synthetic fixed-rate bullets and same frozen monthly liability series in both strategies. The spot curve is flat by tenor within each month, but varies by month. Positive net liability cash flow is cash received. This isolates strategy differences without implying a starter block's actual market or liability projection. |
| A2 | All five opening bonds begin at a coupon boundary, initially priced at par, with no opening accrued, and pay only scheduled coupons and bullet principal. Their coupons are solved using the fixture's opening spot rate and each fixed spread. Their rating is not needed for a fixed supplied spread. Under §§2.2 and 5, a par bullet's monthly book yield is coupon/12 because the solved book-yield cash flows are monthly accruals, not paid coupons. Thus amortization is exactly zero and book value remains par, including after proportional sales. Use the starter bond defaults and investment expense of zero (`assets/bond_assumptions.yaml`). No amortizing or otherwise optional bond is required to contrast the configured strategies. |
| A3 | The starter strategies specify no transaction cost, absolute cash minimum, cap, borrowing limit, sale priorities, or valuation-date first trade. Use zero cost and absolute minimum, no cap or priority, and begin at month 1. This means sale receipts are clean value plus accrued, and purchase spend equals purchased par. The floor is computed once from the documented pretrade total rather than recalculated after sales or purchases. The month-end purchase mark is clean par, with no accrued until the following month. |
| A4 | Clamp the standard purchase spread table to its first and last row outside its tenor range, borrowing the explicit endpoint wording from `docs/actuarial/ebs.md` §3.5. §6 of the common asset documentation gives the straight-line rule without endpoint detail. Endpoints have no effect in this 12-month case as every bought maturity and remaining maturity stays within the table. No long-term spread table is configured. |
| A5 | Apply the documented minimum per order, interpreting “trades of less par than the smallest trade are skipped” as also applying to sale orders. A skipped sale is not reallocated, an interpretation with no effect here because only purchases hit the minimum. The anchor month 1 liability is fixed to leave 0.000002 above the floor, so all three candidate buys are below minimum. Ignore sub-1e-12 numerical noise in reporting attempted purchases after an exactly funded sale. |

The common rules permit residual negative cash after the sellable portfolio
is exhausted. This case exercises that rule, not a configured Borrow rule.

## Reproduce the comparison

From the repository root with Go, Python 3.10+ and PyYAML (use the
workspace Go toolchain on PATH if needed):

```sh
python check/replication/assets/strategies/replicate.py --output /tmp/strategy_replication.csv
python check/replication/assets/strategies/verify.py /tmp/strategy_replication.csv
python check/replication/assets/strategies/compare.py /tmp/strategy_replication.csv
cmp /tmp/strategy_replication.csv check/replication/assets/strategies/monthly.csv
```

Omitting `--output` writes `monthly.csv`. Each row is one strategy-month.
Rates and spreads are decimals. Borrowing cost and purchase spend are positive
outflow magnitudes. Net liability cash flow and realized gain are signed.
Sale proceeds include accrued interest. Reported market values are clean.
The spread on a bought position is its issuance spread, not the spread used
to mark it each month.

The comparison calls the engine's strategy loader, calibration and
`assets.Project` with the same original bonds, liabilities, asset costs, flat
monthly spot path and opening cash. The engine uses par-decrement defaults
as required for a selling strategy. The default rate is zero, so the choice
does not affect any numbers. A temporary audit harness delegates all trading
to the loaded production strategy, reads the pretrade cash and floor directly
and sums the engine's live book and accrued balances plus pretrade cash for
the pretrade total. It also observes what the engine would order before
the purchase minimum is applied, since the executed trade log does not
contain skipped orders. There are no skipped sales in these 24 rows.
Closing trades and positions come from the engine's trade log and monthly
snapshots. The export pads the engine's purchase-month labels
(`short@2` becomes `short@02`) to compare the same holding identifiers.

Allow $0.01 per holding, individual trade and standalone cash line.
Holding-derived monthly sums allow $0.05 for the five original holdings,
or $0.01 times the number of opening and closing live holdings combined
without duplicates when there are more than five. This also covers holdings
that mature, are sold in full, or are bought that month. The frozen
liability inputs and decimal rates are compared to 1e-10 absolute. Exact
fields include the strategy, month, year-month and position's ID, rating,
frequency and maturity. Object membership is verified even when no
activity is reported.

## Primary cases

All 25 non-key lines tied in every month for both strategies (21 scalar
lines and four detail lines containing trades, skipped orders and holding
positions). There were no primary-case breaks in any category. The original
replication remains numerically unchanged and its regenerated CSV is
byte-identical to the builder's `monthly.csv`.

| Strategy | Months | Non-key line checks | Sale / purchase / skipped / position detail fields | Nested object membership checks | Over tolerance | Largest absolute dollar difference |
|---|---:|---:|---|---:|---:|---:|
| `a_rated_bonds` | 12 | 300 of 300 | 96 / 72 / 3 / 760 | 174 | 0 | $2.01e-11 |
| `bbb_rated_bonds` | 12 | 300 of 300 | 96 / 72 / 3 / 760 | 174 | 0 | $1.74e-11 |

Each strategy also ties all 36 key fields. The largest absolute rate
difference is below 5e-16 for both. Both buy nothing in month 1 after
skipping three below-minimum orders, buy $1,781.84 across three templates
in month 2, and sell pro rata in months 3 and 4. Month 8 sells all holdings
and leaves borrowing of $16,079.25 in the A strategy and $16,065.70 in the
BBB strategy. Borrowing costs first appear in month 9 ($52.64 and $52.59).
Both strategies repay borrowing and buy again in month 10.

## Separate illustrative case

**DOCUMENTATION WRONG (one distinct issue, outside the two starter cases).**
Section 6 says “Trades of less par than the smallest trade are skipped” and
describes pro-rata sales as “Every holding by the same fraction of par.”
In the audit harness's month-1 illustration, two zero-coupon bonds are
each worth $100 at par, opening cash is $0, the floor is $5, and the
minimum trade is $10. The documented pro-rata allocation is $2.50 of each
bond, and enforcing the documented minimum would skip both. The engine
instead sells $5 of the shortest holding and ends with $5 in cash, a $5
increase over the literal rule and 100% of the $5 cash shortfall covered.
The engine's fallback is defensible because it covers a payable shortfall
instead of leaving the strategy under its floor. The audit's
`TestStarterStrategyAuditMinimumSale` confirms the actual settled trade and
the ending cash. No sale in the primary cases reaches this branch, so
the issue moves those cases by $0 (0%) and their replication is unchanged.

Proposed replacement for the minimum-trade sentence in §6:
“Purchases below the smallest trade are skipped. For pro-rata shortfall
sales, leave out slices below the smallest trade and recalculate the
fraction across the remaining holdings. If the sale rule still leaves a
shortfall, sell remaining holdings shortest first (longest first under
Sell the longest first), with the last holding sold in part if enough.
These fallback sales can be smaller than the smallest trade.”
