# Bermuda EBS

An EBS valuation values the technical provisions of the business in a legal entity, block by block, at each close. Each block's liability cash flows are projected and valued on the scenario-based approach or the standard approach. A lapse cost and a risk margin are added. This document covers what is calculated, what it needs, each step in order, the results, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%. Paragraph references are to Schedule XXVI of the solvency requirement rules of the Bermuda Monetary Authority (BMA), 2026 consolidation, unless Schedule I is named.

## 1. What is calculated

Technical provisions are the best estimate liability, the lapse cost and the risk margin, by block and by legal entity.

| Item | What it is |
|---|---|
| Best estimate liability | By block, on the method chosen for the block: the scenario-based approach (para 28) or the standard approach (para 27) |
| Lapse cost | By scenario-based block (para 29) |
| Risk margin | By legal entity, at a cost of capital on a modified enhanced capital requirement (ECR) that is entered (para 36), then shared among the blocks |
| Technical provisions | Best estimate liability plus lapse cost plus risk margin, by block and by entity |
| Standalone deficit | By standalone block: the amount by which its best estimate liability and lapse cost exceed the assets it holds |

The Bermuda Solvency Capital Requirement (BSCR) is not calculated, and neither is the ECR: the modified ECR is an input. Mass lapse, regional lapse shocks, the economic balance sheet as a whole and regulatory returns are not produced.

The EBS basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. Its results carry the note "These calculations have not been vetted. Do not rely on them for valuation reporting."

## 2. What it needs

### 2.1 Structure

The structure is set on the Structure pages and is shared with every valuation of the model.

| Level | What it is |
|---|---|
| Group | The one group every legal entity consolidates into |
| Legal entity | A fiscal calendar and a currency label. An entity can be in one valuation on each basis. |
| Block | A set of product lines in one entity, with the asset segment that backs them and its own reinvestment strategy. A line is in exactly one block. |
| Segment | The asset portfolios, or the part of a portfolio, that a block holds |

A block is standalone or pooled. A standalone block's assets are its own, as in a trust or a funds withheld account. Its segment may hold opening cash. A pooled block's assets are managed with the rest of the entity's, and it starts from no opening cash. Only a standalone block is tested for a deficit.

Each holding has an SBA category, its eligibility under the scenario-based approach (SBA): acceptable, approval, limited or not eligible. A blank category counts as eligible. The category is the user's, from the entity's approvals. It is never inferred from the holding.

### 2.2 Inputs by page section

| Section of the valuation's page | Inputs |
|---|---|
| Covered business | The legal entities the valuation covers |
| Methodology | The valuation date, which is the current close's date and a month end; the projection horizon in years |
| Liabilities | Each block's best estimate liability method; for each scenario-based block, sigma and the lapse increase and decrease shocks, each a decimal (0.25 is 25%) |
| Assets | Default and downgrade costs (method, tables or rates by rating); each scenario-based block's downgrade cost phase-in; transaction costs in basis points on every sale and purchase; investment expense as a share of assets a year; the rate cash earns; minimum and maximum cash shares; a minimum cash amount. Borrowing is shown as none and cannot be changed. |
| Reinvestment | The reinvestment strategy (asset type, rating and years to maturity bought); current spreads and long-term spreads on new purchases, by rating and years to maturity; the grade-in period in months |
| Scenarios and rates | The nine scenarios, built from the risk-free curve or read from a scenario file; the risk-free curve; the standard approach discount curve; the risk margin curve |
| Capital | The cost of capital rate, a rate a year; each entity's modified ECR at the current close, an amount |

The inputs on Assets and Reinvestment apply only to blocks on the scenario-based approach. The curves and the modified ECR belong to a close: a new close gets its own. A close that gives no curves reads the previous close's and says so.

A curve is rates by tenor at the valuation date.

| Curve setting | Options |
|---|---|
| Quoted as | Spot or par. Blank: spot. |
| Compounding | Annual, semiannual or continuous. Blank: annual. |
| Extrapolation | Smith-Wilson or flat forward, from a last liquid point |

Every curve is converted to annual effective spot rates by month of term. Spot rates are interpolated linearly in the term between tenors, as quoted, and then converted. A par curve is converted in three steps:

1. Each par yield, interpolated linearly between tenors, is turned from its stated compounding into a semiannual coupon rate: `2 × ((1 + par yield)^(1/2) − 1)` if annual, the par yield itself if semiannual, `2 × ((exponential of (par yield ÷ 2)) − 1)` if continuous.
2. Spot rates are bootstrapped at every 6-month term from those coupon rates, so a par bond with semiannual coupons is priced at par. Between the 6-month terms the spot rates are linear. Beyond the last tenor the last spot rate holds.
3. Terms under 6 months take `(1 + coupon rate ÷ 2)^2 − 1`.

Beyond the last tenor, a curve is extended according to its role.

| Curve | Beyond the last tenor |
|---|---|
| Risk-free curve, as the start of the nine scenarios and of the standard approach's base path | Rolled forward at its last one-month forward rate. The curve's extrapolation setting is not read. |
| Standard approach discount curve and risk margin curve | The curve's extrapolation, Smith-Wilson or flat forward, from its last liquid point. With no extrapolation, the last spot rate holds flat. |

The risk-free curve that the nine scenarios are built from must be quoted as spot rates: a par risk-free curve is refused (para 28(8)).

### 2.3 What a blank does

No input is required. Where a blank changes a result:

| Input | Blank |
|---|---|
| Method for a block | No best estimate liability for the block |
| Sigma | No lapse cost for the block |
| Lapse increase and decrease shocks | 0.40 each |
| Projection horizon | 50 years |
| Default and downgrade cost method | The BMA's Sr. Unsecured Bonds tables, by method 1.B |
| Downgrade cost phase-in | 1, the whole table |
| Transaction costs, investment expense, cash rules, current spreads | Each portfolio's own assumption |
| Reinvestment strategy | Each block's own strategy |
| Long-term spreads | None: the current spreads hold throughout |
| Grade-in period | 1 month: the long-term spreads from the first month on |
| Risk-free curve | No scenario-based or standard approach value |
| Standard approach discount curve | No standard approach value |
| Risk margin curve | No risk margin |
| Cost of capital rate | 0, so the risk margin is zero |
| Modified ECR | No risk margin for the entity |

No default asset assumption is supplied beyond the default and downgrade cost tables.

### 2.4 Conventions

| Convention | What the model does |
|---|---|
| Valuation date | The last day of a month, the close's date |
| Projection | Month by month from the day after the valuation date to the valuation's horizon |
| Issue dates | Policy durations count from the first of the issue month |
| Monthly rates of death and lapse | Death and lapse each have their own monthly conversion on the product page. Blank: `1 − (1 − annual rate)^(1/12)`, a constant force over the policy year. The other choice is the uniform distribution over the policy year: `(annual rate ÷ 12) ÷ (1 − months into the policy year × annual rate ÷ 12)`. |
| Monthly default rates | `1 − (1 − annual rate)^(1/12)` |
| Cash flow timing in the product projection | Each month's cash flows are paid at one fraction of the month, set for the projection. The default is 0.5, the middle of the month. |
| Cash flow timing in the valuation | Each month's liability cash flow is placed at the end of that month, whatever fraction the product projection uses |
| Discount factor for a month's cash flow | `(1 + spot rate for that term)^(−months from the valuation date ÷ 12)` |
| Order of decrements in a month | Deaths first, then lapses or surrenders, then annuitizations, for the products that have them |

## 3. The scenario-based approach, in order

### 3.1 The nine scenarios

The nine scenarios are the shapes of para 28(7)(a) to (i), forward-rolled under para 28(8). The base scenario is the risk-free curve rolled forward on its own forward rates. Each other scenario adds a shift to the base, tenor by tenor, in the quoted spot rates.

| Scenario | Shift a year |
|---|---|
| 1 (a) base | None |
| 2 (b) decrease | −0.0015 for 10 years |
| 3 (c) increase | +0.0015 for 10 years |
| 4 (d) decrease then return | −0.003 for 5 years, then +0.003 for 5 years |
| 5 (e) increase then return | +0.003 for 5 years, then −0.003 for 5 years |
| 6 (f) decrease, positive twist | −0.0015 at 1 year, −0.0010 at 10 years, −0.0005 at 30 years, for 10 years |
| 7 (g) decrease, negative twist | −0.0005 at 1 year, −0.0010 at 10 years, −0.0015 at 30 years, for 10 years |
| 8 (h) increase, positive twist | +0.0005 at 1 year, +0.0010 at 10 years, +0.0015 at 30 years, for 10 years |
| 9 (i) increase, negative twist | +0.0015 at 1 year, +0.0010 at 10 years, +0.0005 at 30 years, for 10 years |

A twist is linear in term between 1, 10 and 30 years and flat outside them. No floor or cap applies.

| Month | Curve |
|---|---|
| 0 | The risk-free curve as entered, in every scenario |
| 1 to 11 | The base: the forward-rolled curve, with no shift yet |
| 12, 24, … | One year's shift is added at each anniversary of the step and held until the next |
| After the last step | The total shift holds, while the base keeps rolling forward |

A close may give the scenarios as a scenario file instead. The file's scenarios are run as given, in the file's order and under its numbers, with no roll-forward and no shift. A file may hold any number of scenarios. A named file that cannot be found or read stops the close.

### 3.2 The steps

1. The block's holdings are read, except those marked not eligible. The count and market value of the holdings left out are reported.
2. The block's liability cash flows are projected on each scenario. A product whose cash flows read no interest rate gives the same cash flows in each.
3. For each scenario, the block's assets are projected with those cash flows. The starting position is the eligible holdings plus, for a standalone block, its opening cash.
4. For each scenario, a search finds the scale on the starting position at which the assets fund every liability cash flow and run off to zero at the last one. The holdings and the opening cash are scaled together, so the mix is kept.
5. A line credited at the earned rate of the block's own assets is projected again inside the search. The search repeats until two earned rates agree within 0.0001 a year in every scenario and month. The two are the rate the line is credited and the rate the assets produce. After 20 passes without agreement, the next guess is the midpoint of the two, up to 32 passes in all. A block that still does not agree has no best estimate liability, and the close says so.
6. Each scenario's required starting market value is `scale × (market value + accrued interest + opening cash)`, all at the valuation date.
7. The best estimate liability is the greatest of the nine (para 28(10)), and never below zero. The binding scenario is the one that gives it.

### 3.3 The run-off test

| Item | Formula |
|---|---|
| Portfolio value after a month's flows and trades | `market value + accrued interest + cash` when cash is zero or more; `cash` when cash is below zero |
| The test | The least portfolio value, over every month up to the last month with a liability cash flow, is zero |

The answer is found to within 0.005 currency units of zero, half a cent where the currency has cents. Liability cash flows that need no starting assets, net inflows throughout, give a required value of zero.

### 3.4 Default and downgrade costs

By default, every holding in a scenario-based solve takes the BMA's Sr. Unsecured Bonds tables of expected loss and cost of downgrade, by rating and year. They are applied by method 1.B of the BMA's Simplified Example (paras 28(22) to (26)). The tables replace any default rate the holding or its class carries. Each holding's par, book value and accrued interest are written down month by month.

| Step | Formula |
|---|---|
| Annualised cost for a projection year | `expected loss + downgrade cost × phase-in`, the downgrade part rounded to a whole basis point |
| Share outstanding at the end of the year | `(1 − annualised cost for the year)^(projection year)` |
| Default rate for the year | `1 − share outstanding at the end of the year ÷ share outstanding at the end of the year before`, zero if below zero |
| Monthly rate | `1 − (1 − default rate for the year)^(1/12)` |

A holding at the valuation date reads year 1 from the valuation date, whatever its purchase date. An asset bought during the projection reads year 1 from its purchase. The shipped tables run to year 20, and year 20's row holds after it. NAIC designations 1 to 6 and a blank or unrated holding are mapped to rating rows. The phase-in scales the cost of downgrade only, and the tables themselves do not change.

The alternative method is one annual default rate for each rating, with a rate for any other rating. A holding that carries its own default rate keeps it, and there is no cost of downgrade.

### 3.5 Reinvestment, disinvestment and borrowing

Positive cash is reinvested under the block's reinvestment strategy, or the strategy the Reinvestment section gives. New purchases are priced at the current spreads, which grade to the long-term spreads over the grade-in period. A spread table is read on a straight line between a rating's years to maturity. Its first row holds before it and its last row after it. Transaction costs apply to every sale and purchase.

A shortfall is met by selling, under the strategy's sale rules. Borrowing is not allowed (para 28(34)(d) and (e)). A month whose cash is still below zero after the sales fails the run-off test.

The model does not check a strategy against the BMA's allocation and tenor rules.

## 4. The standard approach

1. The block's liability cash flows are projected once, on the base path: the risk-free curve rolled forward on its own forward rates.
2. Each month's cash flow is benefits and expenses paid less premiums received.
3. The cash flows are discounted at the standard approach discount curve.

| Item | Formula |
|---|---|
| Best estimate liability | `the sum over months of (outgo − premiums in the month) × (1 + spot rate for the month's term)^(−month ÷ 12)` |

The two curves are separate inputs, so the standard approach is expected to differ from the scenario-based approach's base scenario. The standard approach's best estimate liability can be negative. A standard approach block has no lapse cost.

## 5. Lapse cost

Each scenario-based block is valued twice more: once with its lapse rates multiplied by `1 + lapse increase shock`, and once by `1 − lapse decrease shock`. The shock multiplies the product's lapse rates by policy year, as already scaled on the product page. An amount the product adds to the lapse rate is not stressed. The stressed annual rate stays between 0 and 1. Each stressed valuation re-solves every scenario.

The shocks ship at 0.40 each way, from Schedule I Table 13B, all other regions. A block given its own shock keeps it.

| Item | Formula |
|---|---|
| Loss on the increase | `stressed best estimate liability − best estimate liability`, never below zero |
| Loss on the decrease | The same, for the decrease |
| Lapse cost | `larger loss × sigma ÷ the shock in that direction` |

Sigma and the two shocks are decimals, each a share of the lapse rates: 0.40 is 40%. The direction is chosen on the block's larger loss before the scaling by sigma, under Schedule I para 34A(c)(ii). On a tie, the increase is taken. The selection is made for the block as a whole, not for each option.

## 6. Risk margin

The risk margin is calculated for each legal entity (para 36). Its inputs are the cost of capital rate, the risk margin curve (risk-free, with no illiquidity adjustment) and the entity's modified ECR at the close. The modified ECR is the capital requirement without the market risk that could be avoided. Entering the full ECR overstates the risk margin. The cost of capital rate is a rate a year: 0.06 is 6% a year.

The modified ECR runs off with the entity's best estimate liability, on the annual grid of para 36(4).

| Item | Formula |
|---|---|
| Modified ECR at a year end | `modified ECR × the entity's best estimate liability at that year end ÷ the entity's best estimate liability at the valuation date`, never below zero |
| Risk margin | `cost of capital rate × the sum over year ends of (modified ECR at the year end × (1 + risk margin spot for the following year end's term)^(−years to the following year end))` |

The year ends run from the valuation date to the start of the last year of the run-off, a final part year counted as a full year. Each year's charge is discounted from the end of that year. The entity's best estimate liability path is the signed sum of its blocks' paths. Lapse cost is left out of it.

| Block's method | Its best estimate liability path |
|---|---|
| Standard | The present value of its remaining cash flows at each month |
| Scenario-based | The binding scenario's portfolio value at each month from month 1, less the least positive value still to come. It runs off to zero at the last liability month. |

The scenario-based path is an approximation: the later earnings on the surplus are not separated out.

The entity's best estimate liability at the valuation date must be above zero. Otherwise the risk margin is not calculated. The entity's risk margin is shared among its blocks in proportion to each block's best estimate liability where positive. A block with a negative best estimate liability gets no share.

## 7. Results

The Results section shows the current close as its last run left it. A figure not calculated is a dash, never zero, and the page says which input is blank.

| Table | What it shows |
|---|---|
| Technical provisions | One row per block: its method, best estimate liability, lapse cost, risk margin and technical provisions. A total row for each entity. |
| Scenario-based approach | For each scenario-based block, the nine scenarios with their required starting market value, the binding one marked, and the market value of holdings left out as not eligible |
| This run | The close's other information, such as a standalone deficit and the default cost tables in use |

The entity's best estimate liability is the signed sum of its blocks', including negative ones.

A standalone deficit is worked out for each standalone block.

| Item | Formula |
|---|---|
| Standalone deficit | `best estimate liability + lapse cost − assets held`, never below zero |

The risk margin is left out of the deficit. For a scenario-based block, the assets held are its eligible holdings at market value plus accrued interest, plus its opening cash. Holdings marked not eligible do not count, even when they would cover the requirement. A standard approach block counts all its holdings at market value plus accrued interest, plus its opening cash. The surplus of other blocks does not offset a deficit, and the entity's technical provisions do not include it. A pooled block is not tested.

## 8. What it does not do

- One region. The lapse shocks are the single all other regions value. There is no regional choice and no mass lapse.
- Block-level lapse selection. The lapse cost direction is chosen for the block as a whole, not for each option or contract.
- The lapse stresses move the lapse rates only. Lapses under a secondary guarantee, extended term lapses, partial withdrawals and annuitization elections are not stressed. Lapse-sensitive assets are not revalued.
- The timing of the scenario shocks. Each year's shift is added at the end of the year, and longer rates do not anticipate shifts still to come.
- Month-end cash flows. Every liability cash flow is placed at the end of its month, so a premium due at the start of a month is discounted for a month too long.
- The capital proxy. The modified ECR is an input at the valuation date and runs off in proportion to the best estimate liability. It is not projected risk by risk.
- One path for the standard approach, with no time value of options and guarantees.
- A scenario file is not checked against the entered risk-free curve and need not hold nine scenarios.
- An asset bought during one close's projection that is in the next close's holdings is a holding at that valuation date, and reads the default cost tables from year 1 again.
- Only the Sr. Unsecured Bonds tables ship.
- One currency. A legal entity's currency is a label. Nothing is converted.
- No caps on limited assets and no no-sale rule for them (para 28(16)).
- No fungibility between standalone blocks (paras 28(11) and 28(37)(f)).
- No asset optionality beyond the cash flows the asset projection supports (para 28(21)).
- No long-term investment credit (paras 28(17) to (19)).
- No checks of the reinvestment allocation, the three tenor buckets, approval conditions or downgrade classifications.
- No sufficiency test for a pooled block.

## 9. How it was checked

| Check | What it covers | What it does not |
|---|---|---|
| The independent EBS check script | Runs a 22-record close of a term, whole life, payout annuity and deferred annuity fixture. From the raw inputs, recomputes the standard approach best estimate liability of the 20 term and whole life records, to a relative 1e-6. Recomputes its 16 annual path points the same way. Recomputes the market value of the holdings left out as not eligible. Checks that the nine scenario rows are present, finite and in order. Checks that exactly one is binding and that it is the greatest. | The nine scenario amounts, the scenario-based best estimate liability, the lapse cost and the risk margin. They are read from the engine's output, not recomputed. |
| A contractual oracle test | A standalone standard approach block of temporary life annuities: best estimate liability, risk margin, technical provisions and standalone deficit, recomputed by hand from the contract terms, at two closes, to a relative 1e-9 | The scenario-based approach |
| The BMA's Simplified Example, method 1.B | A 10-year BBB bond held to maturity: the outstanding nominal and the cash flow at each year end match the BMA's example to 0.00001 per 1,000, both on its own and through a scenario-based valuation | The required starting value or the best estimate liability of that valuation |
| The scenario shapes | The nine scenarios restated independently from para 28(7): the shift from the base before the first anniversary, at 5 years, at 10 years and after, and the base's forward roll at months 1, 11, 12, 60, 120 and 180 | Scenarios from a scenario file |
| Risk margin tests | The annual grid formula applied by hand to the driver path, and to the raw cash flows of a standard block | The scenario-based block's driver path itself |
| Regime tests | Internal consistency: lapse cost from its two stressed solves, blank and default inputs, holdings left out as not eligible, a scenario file that reproduces the built nine, the deficit as best estimate liability plus lapse cost less assets held | Independent values for any scenario-based amount |

No check recomputes a scenario-based best estimate liability, a scenario's required starting market value, or a lapse cost independently of the engine.

Last reviewed: 2026-11-23, 0.1.0.
