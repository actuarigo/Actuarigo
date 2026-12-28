# Bermuda EBS

An EBS valuation values the technical provisions of the business in a legal entity, block by block, at each close. Each block's liability cash flows are projected and valued on the scenario-based approach or the standard approach. A lapse cost and a risk margin are added. This document covers what is calculated, what it needs, each step in order, the results, closes and their sign-off, the analysis of change, and what is left out.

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
| Legal entity | A fiscal calendar and a currency label. An entity can be in one valuation on each basis: the first in the model's list that covers it. A later one leaves it out and says so. |
| Block | A set of product lines in one entity, with the asset segment that backs them and its own reinvestment strategy. A line is in exactly one block. |
| Segment | The asset portfolios, or the part of a portfolio, that a block holds |

A block is standalone or pooled. A standalone block's assets are its own, as in a trust or a funds withheld account. Its segment may hold opening cash. A pooled block's assets are managed with the rest of the entity's, and it starts from no opening cash. Only a standalone block is tested for a deficit. A new sales line that no block lists is in its product's block.

Legal entities are flat. A parent and its subsidiary are two entities with no ownership between them. An entity's jurisdiction is a label.

A valuation reads the files of the product lines in the legal entities it covers, with the model's shared files. A product of another entity cannot stop its close. In a model with no legal entities, or in a valuation of every entity, every line is read. In a model with legal entities, a product in none of them is outside every valuation: the close says so once, and sign-off does not wait on it.

Each holding has an SBA category, its eligibility under the scenario-based approach (SBA): acceptable, approval, limited or not eligible. A blank category counts as eligible. The category is the user's, from the entity's approvals. It is never inferred from the holding.

#### Renames and removals

| Change on Structure | What follows it |
|---|---|
| A block renamed | Each valuation's settings for the block. In a US statutory valuation, its exclusion test groups, aggregation sets, certifications and amounts by group too. |
| A block removed | The groups, sets, certifications and amounts of a US statutory valuation leave it out, and the page says so once |
| An entity renamed or removed | Its initial surplus in every statements file the model reads, and its asset adequacy choices. A removed entity's surplus is removed, and the dialog names the amount. |
| Two names swapped in one save | Each keeps its own settings |
| A product or an asset portfolio removed | It leaves the blocks and segments, and the dialog says which. A segment that held only that portfolio goes with it. |

In a model of two or more legal entities, a product in no block and a portfolio in no segment belong to no entity. Both are projected, and every valuation leaves them out. A run of some products and portfolios goes ahead when it leaves out a segment's portfolios and all of that segment's products. If it runs one of the segment's products without its portfolios, it stops and names the segment.

These removals are refused, with the reason: a strategy a block uses, a portfolio alone in a segment whose earned rate a product credits, and a portfolio or product that a treaty of another product names.

A save that renames or removes a block or entity, or puts a product in another block, first names each valuation it covers that has a signed close. Where a name, or the block a product is in, differs from the signed close, the next IFRS 17 close may put contracts issued since in cohorts of their own, and may not be possible to sign off. On another basis, a changed name stops sign-off until it is put back. A product moved to another block does not: its opening balance stays with the block it was in, and the analysis of change shows the difference in its last step. The save is not refused. A product ended or removed is not warned of.

### 2.2 Inputs by page section

| Section of the valuation's page | Inputs |
|---|---|
| Covered business | The legal entities the valuation covers |
| Methodology | The valuation date, which is the current close's date and a month end; the projection horizon in years |
| Liabilities | Each block's best estimate liability method; for each scenario-based block, sigma and the lapse increase and decrease shocks, each a decimal (0.25 is 25%) |
| Assets | Default and downgrade costs (method, tables or rates by rating); each scenario-based block's downgrade cost phase-in; transaction costs in basis points on every sale and purchase; investment expense as a share of assets a year; the rate cash earns; minimum and maximum cash shares; a minimum cash amount; the Solve tolerance, an amount in currency units. Borrowing is shown as none and cannot be changed. |
| Reinvestment | The reinvestment strategy (asset type, rating and years to maturity bought); current spreads and long-term spreads on new purchases, by rating and years to maturity; the grade-in period in months |
| Scenarios and rates | The nine scenarios, built from the risk-free curve or read from a scenario file; the index scenarios; the risk-free curve; the standard approach discount curve; the risk margin curve |
| Capital | The cost of capital rate, a rate a year; each entity's modified ECR at the current close, an amount |

The inputs on Assets and Reinvestment apply only to blocks on the scenario-based approach. Each valuation and its analysis of change exclude the holdings and asset segments of other legal entities. The curves, the index scenarios and the modified ECR belong to a close: a new close starts with the previous close's, to be replaced for the new date. A close that gives no curves reads the previous close's and says so.

Before its first close, a valuation's pages show its first valuation date, if its file gives one, and the first run makes the first close at that date. With no first valuation date, New close… asks for the first close's date. A valuation never reads a projection's valuation date, horizon, time step or cash flow timing.

Index scenarios is the index scenario set, one of those under Economics, that the valuation's indexed products credit from. A valuation never takes index scenarios from the model or from a projection.

- Blank is a flat index. A strategy that credits from an index on the scenarios sees a constant index level and a 0% return on every path, with no dividend yield. A strategy that credits another way, such as from returns by policy year or a declared rate, is unchanged.
- Path 1 of the set goes with scenario 1, path 2 with scenario 2, and so on. Every run of the close reads the set: the scenarios, the lapse stresses and the analysis of change.
- A strategy on an index the set does not have reads a flat index, and the close says so once.
- If the set's number of paths differs from the close's scenarios, the close stops before it runs, with a message that names both counts. It stops only when a product the close values credits from an index on the scenarios.

Some settings have a range, bounds included. A value outside it is refused when the close runs, with a message that names the setting and, for a block or an entity, which one.

| Setting | Range |
|---|---|
| Cost of capital rate | 0 to 1 |
| Lapse sigma, by block | 0 or more |
| Lapse increase shock, by block | 0 or more |
| Lapse decrease shock, by block | 0 to 1 |
| Downgrade cost phase-in, by block | 0 to 1 |
| Modified ECR, by entity and close | 0 or more |

A curve is rates by tenor at the valuation date.

| Curve setting | Options |
|---|---|
| Quoted as | Spot or par. Blank: spot. |
| Compounding | Annual, semiannual or continuous. Blank: annual. |
| Extrapolation | Smith-Wilson or flat forward, from a last liquid point |

Every curve is converted to annual effective spot rates by month of term. Spot rates are interpolated linearly in the term between tenors, as quoted, and then converted. A par curve is converted in three steps:

1. Each par yield, interpolated linearly between tenors, is turned from its stated compounding into a semiannual coupon rate: `2 × ((1 + par yield)^(1/2) − 1)` if annual, the par yield itself if semiannual, `2 × ((exponential of (par yield ÷ 2)) − 1)` if continuous.
2. Spot rates are bootstrapped at every 6-month term from those coupon rates, so a par bond with semiannual coupons is priced at par. Between the 6-month terms the spot rates are linear. If the last quoted tenor falls between them, its par yield holds to the next 6-month term. Beyond that term, the last bootstrapped spot rate holds unless the curve has an extrapolation setting.
3. Terms under 6 months take `(1 + coupon rate ÷ 2)^2 − 1`.

Beyond the last tenor, a curve is extended according to its role.

| Curve | Beyond the last tenor |
|---|---|
| Risk-free curve, as the start of the nine scenarios and of the standard approach's base path | The curve's extrapolation, Smith-Wilson or flat forward, from its last liquid point: the scenarios start from and roll the extrapolated spot rates, and a tenor beyond the last liquid point starts at the extrapolated rate, not the quoted one. With no extrapolation, rolled forward at its last one-month forward rate. |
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
| Index scenarios | A flat index, 0% returns |
| Long-term spreads | Each portfolio's own. With none there either, the current spreads hold throughout. |
| Grade-in period | Each portfolio's own, or one month where long-term spreads are given and the portfolio gives none |
| Solve tolerance | 1,000 currency units |
| Risk-free curve | No standard approach value. No scenario-based value unless a scenario file is supplied. |
| Standard approach discount curve | No standard approach value. A close with no block on the standard approach does not read it. |
| Risk margin curve | No risk margin |
| Cost of capital rate | No risk margin if the rate is omitted. A blank saved in the app becomes 0 and gives a zero risk margin. |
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
| Cash flow timing in the product projection | Monthly steps, each month's cash flows paid at the middle of the month. A time step or timing in the model's own projection file or in a projection's file is not read. |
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

The built scenario set carries the source curve’s tenors. Rates for other tenors are interpolated between those points and held flat beyond either endpoint. A curve file revised under the same name is read again, and the scenarios are built anew.

A close may give the scenarios as a scenario file instead. The file's scenarios are run as given, in the file's order and under its numbers, with no roll-forward and no shift. A file may hold any number of scenarios. A named file that cannot be found or read stops the close.

### 3.2 The steps

1. The block's holdings are read, except those marked not eligible. The count and market value of the holdings left out are reported.
2. The block's liability cash flows are projected on each scenario. A product whose cash flows read no interest rate gives the same cash flows in each.
3. For each scenario, the block's assets are projected with those cash flows. The starting position is the eligible holdings plus, for a standalone block, its opening cash.
4. For each scenario, the starting position is scaled to fund every month through the last liability cash flow. Remaining assets are brought close to zero where monthly cash allows. The holdings and the opening cash are scaled together, so the mix is kept.
5. A line credited at the earned rate of the block's own assets is projected again inside the search. The search repeats until two earned rates agree within 0.0001 a year in every scenario and month. The two are the rate the line is credited and the rate the assets produce. After 20 passes without agreement, the next guess is the midpoint of the two, up to 32 passes in all. A block that still does not agree has no best estimate liability, and the close says so.
6. Each scenario's required starting market value is `scale × (market value + accrued interest + opening cash)`, all at the valuation date.
7. The best estimate liability is the greatest result among the scenarios run, and never below zero. With the nine prescribed scenarios, it is the greatest of those nine (para 28(10)). The binding scenario is the one that gives it. Among scenarios tied exactly, the lowest-numbered binds, whatever order the scenario set lists them in.

### 3.3 The run-off test

| Test | Amount after flows and trades |
|---|---|
| Monthly funding | Cash of at least −0.01 in every month through the last liability cash flow |
| Terminal assets | `market value + accrued interest + cash` in the last liability cash-flow month |

Solve tolerance applies to terminal assets only. It is an amount in currency units. A blank uses 1,000 and a value of 0 or less uses 0.01. The same tolerance applies to the lapse stresses. If monthly funding sets the required starting amount, a larger terminal surplus may remain and the binding cash month is reported. Liability cash flows that need no starting assets give a required value of zero.

The search approaches the answer from above. It stops at the first scale whose terminal assets are between 0 and the tolerance with every month funded, not at the exact root. The required value is therefore never below the root, and exceeds it by at most `tolerance ÷ terminal assets per unit of starting assets`.

A minimum trade size can leave a lower scale that is also funded: just under the scale at which one of the answer's purchases falls below the minimum trade, the purchase is not made and its cash pays later flows. Once the search settles, it looks for such a scale below each of the answer's purchases, down to half the answer. From a funded one it searches down again, and repeats. A funded scale below half the answer is not looked for.

### 3.4 Default and downgrade costs

By default, the shipped tables from the BMA's Sr. Unsecured Bonds worksheet give expected loss and downgrade cost by rating and year. They are applied by method 1.B of the BMA's Simplified Example (paras 28(22) to (26)). These rates replace any default rate on the holding or its class. Par, book value and accrued interest are written down monthly on projected holdings. External cash flows are taken as net unless Apply defaults is set.

| Step | Formula |
|---|---|
| Annualized cost for a projection year | `expected loss + downgrade cost × phase-in`, the downgrade part rounded to a whole basis point, with half a basis point rounded up |
| Share outstanding at the end of the year | `(1 − annualized cost for the year)^(projection year)` |
| Default rate for the year | `1 − share outstanding at the end of the year ÷ share outstanding at the end of the year before`, zero if below zero |
| Monthly rate | `1 − (1 − default rate for the year)^(1/12)` |

A holding at the valuation date reads year 1 from the valuation date, whatever its purchase date. An asset bought during the projection reads year 1 from its purchase. The shipped tables run to year 20, and year 20's row holds after it. NAIC designations 1 to 6 and a blank or unrated holding are mapped to rating rows. The model maps CM1 to A and CM2 to BBB. Those mappings are not part of the BMA tables. The phase-in scales the cost of downgrade only, and the tables themselves do not change.

The alternative method is one annual default rate for each rating, with a rate for any other rating. A holding that carries its own default rate keeps it, and there is no cost of downgrade.

### 3.5 Reinvestment, disinvestment and borrowing

Positive cash is reinvested under the block's reinvestment strategy, or the strategy the Reinvestment section gives. A strategy given there as weights alone names the purchase templates of the block's own strategy, and buys those templates. A purchase template marked not eligible is not bought: its share stays in cash, and the close says so once. New purchases are priced at the current spreads, which grade to the long-term spreads over the grade-in period. A spread table is read on a straight line between a rating's years to maturity. Its first row holds before it and its last row after it. Transaction costs apply to every sale and purchase.

A bond bought during the projection is valued each month at its template's own spread, if it has one. Otherwise it is valued at the spread table's spread for its rating and its years left to maturity, graded to the long-term spreads as at that month.

A shortfall is met by selling, under the strategy's sale rules. Borrowing is not allowed (para 28(34)(d) and (e)). A negative opening cash balance is paid at the valuation date by the same sales, so it accrues no borrowing interest and the required starting value includes it. A month whose cash is below −0.01 after the sales fails the run-off test. No borrowing interest accrues after the last liability cash-flow month, even if the continuing asset projection shows a shortfall.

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

A shock of 0 switches its direction off. That direction's lapse cost is zero and the choice of direction leaves it out. With both shocks at 0, the lapse cost is zero. Neither stops sign-off.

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
| Scenario-based | The binding scenario's portfolio value at each month from month 1, less the least positive value still to come. At the last liability month, the path retains a small negative residual if the solve has one within tolerance. |

The scenario-based path is an approximation: the later earnings on the surplus are not separated out.

The entity's best estimate liability at the valuation date must be above zero. Otherwise the risk margin is not calculated. The entity's risk margin is shared among its blocks in proportion to each block's best estimate liability where positive. A block with a negative best estimate liability gets no share.

## 7. Results

The Results section shows the chosen close as its last run left it: the current close, unless another is chosen in the strip of closes (section 8). The line under the title gives the valuation date, when the close last ran and with which build of Actuarigo, as its version and the commit it was built from, and the close's status. A figure not calculated is a dash, never zero, and the page says which input is blank.

| Table | What it shows |
|---|---|
| Technical provisions | One row per block: its method, best estimate liability, lapse cost, risk margin and technical provisions. A total row for each entity. |
| Scenario-based approach | For each scenario-based block, the scenarios run with their required starting market value, the binding one marked, and the market value of holdings left out as not eligible |
| This run | The close's other information, such as a standalone deficit and the default cost tables in use |

Each run of a close writes a results workbook in the close's folder, named after the valuation and the close's date. It has a cover, then one tab for each table: Technical provisions, SBA scenarios, Analysis of change and Notes, as the close has them. Totals and differences are formulas. A close that did not finish gets a workbook too. A workbook that cannot be written is noted in the run's log and the run goes on. Open in Excel and Show in folder, at the foot of Results and of the Analysis of change, open the chosen close's workbook.

A horizon note is shown when at least 1% of a line's starting and issued policies remain at the horizon. A line with policies left also gets the note if the final 12 months account for at least 0.1% of its projected net liability cash outflow. A line settled at the horizon is tested by count only.

The entity's best estimate liability is the signed sum of its blocks', including negative ones.

A standalone deficit is worked out for each standalone block.

| Item | Formula |
|---|---|
| Standalone deficit | `best estimate liability + lapse cost − assets held`, never below zero |

The risk margin is left out of the deficit. Two standalone blocks of one entity whose assets overlap, in the same segment or a holding both keep, have no deficit calculated. The close names both blocks and what they share, and sign-off waits until each block has its own assets. Each block's own required value is still calculated. A pooled block whose inputs are missing does not stop a standalone block's deficit. For a scenario-based block, the assets held are its eligible holdings at market value plus accrued interest, plus its opening cash. Holdings marked not eligible do not count, even when they would cover the requirement. A standard approach block counts all its holdings at market value plus accrued interest, plus its opening cash. The surplus of other blocks does not offset a deficit, and the entity's technical provisions do not include it. A pooled block is not tested.

## 8. Closes and sign-off

A close is one valuation date of the valuation, with the inputs it read and the results it gave. New close… makes the next close at the valuation date given.

Results shows the closes in a strip, oldest on the left, four at a time. Earlier and Later step through the rest. Each close shows its date, its technical provisions, a dash with no complete run, and its state. A click on a close chooses it, and Results shows that close.

| State | When |
|---|---|
| Not run | The close has not run |
| Ran (time), not signed off | The close has run and is open |
| Signed off by (name) on (date) | The close is signed off. With no name given: Signed off on (date). |
| Re-opened on (date): (reason) | The close was signed off and is open again |
| Needs to run again | A close before it was signed off, re-opened or changed after this close ran |

### Signing off

Sign off…, at the foot of Results, asks for a name to record. The name may be left blank, and is then recorded as "No name given". The name last used is filled in. Signing off keeps the close's results and the inputs it read as they are, and the next close measures its change from them. Sign-off writes the name and time into the results workbook, and the workbook becomes part of the signed close. A workbook that cannot be written stops the sign-off.

The EBS calculation is part of the program, not a file of the model. A signed close keeps the calculation it was signed on. An open close that runs again after the program is updated takes the program's calculation, and says "The EBS calculation was updated with the program since this close last ran."

A close can be signed off when both hold:

1. It has run, every result is calculated and no calculation failed.
2. The close before it is signed off, and this close ran on that sign-off.

Otherwise the foot says why in one sentence.

| Sentence | When |
|---|---|
| Some results were not calculated: (causes). | A result is not calculated or a calculation failed. The sentence names each cause in words, or links to Results when none can be named. |
| The (date) close is not signed off yet. Sign it off first. | The close before it is open |
| The (date) close changed after this one ran. Run this close again. | The close before it was signed off, re-opened or changed after this close ran |

On the command line, `actuarigo period new` makes a close, at the valuation's first valuation date unless `-date` gives another. `actuarigo period refresh` takes the model's current files into an open close. `actuarigo period run -refresh` refreshes and runs in one step. Without refresh, a command-line run uses the close's stored inputs. `actuarigo period sign`, `verify`, `reopen` and `list` sign off, check, re-open and list the closes. `-valuation` names the valuation, and may be left out when the model has one.

A signed close is never run in place. While the current close is signed off, Home's row says Signed off and offers New close… in place of Run. Each input section of the valuation's page then says "The (date) close is signed off. Changes here apply from the next close." The values that belong to the close, in the groups headed "… at (date)", such as its curves and its modified ECR, are shown read only. Every other input saves as before. The product, asset class and projection pages do not change.

### Re-opening

Re-open… asks for a reason, which may be left blank and is then recorded as "No reason given". The close can then run again, with Run on its Results, and it needs signing off again. Home's row says "Run the (date) close again.", then "Sign off the (date) close again." Re-opening keeps a copy of the workbook as it was signed. Every later close was measured from it, so each needs to run again, and the dialog names them. A signed close that needs to run again is re-opened first: its foot says "Re-open this close to run it again."

### Checking a signed close

Check reruns a signed close from its stored inputs and compares every result byte for byte, including the analysis of change and the results workbook. An edited workbook fails the check. The model can be moved or copied and still use the previous signed close for the next close and analysis of change. One line under the strip gives the answer. It speaks for the sign-off it checked: re-opening the close or signing it off again clears it.

| Line | When |
|---|---|
| The (date) close is as it was signed. | Every result reproduces |
| The (date) close is not as it was signed: … | A result does not reproduce. The line names it. |
| The (date) close's files have changed since it was signed off. | A file of the signed close was changed after sign-off |
| The (date) close was signed off with (build), so this version cannot check it. | The close was signed off with another build of Actuarigo |

### A close with a failed calculation

A blank input leaves the results that need it not calculated. An input that is present but refused, such as a market data file that does not load, fails the calculations that read it, with the reason it was refused. The calculations that need a failed calculation are skipped. In a market data file, two sets of shocks whose names would write the same result files are refused.

The run then ends failed. The run panel says "didn't finish: The close for (date) did not complete: (n) calculations failed.", and the run's log lists the failures first. Home's row says "Failed · (n) calculations failed", and so does the line under Results' title. A close with a failed calculation cannot be signed off.

## 9. The analysis of change

The Analysis of change section, under Results, shows the change in technical provisions from the earlier close, as signed off, to the chosen close, one step at a time. It shows once the earlier close is signed off and the chosen close has run. Otherwise it says why in one sentence.

| Case | The section |
|---|---|
| The chosen close is the valuation's first | Says there is nothing to compare it with |
| The earlier close is not signed off | Says so, with a link to that close's Results |
| The chosen close has not run | Says "Run this close to calculate the change.", with Run for the current close |

A close that ran before the earlier close was signed off needs to run again.

### The steps

Each step is a full valuation on the inputs of the step before it, with one set of inputs taken from the chosen close. The steps run in this order.

| # | Step | Inputs taken from the chosen close | Valued at |
|---|---|---|---|
| 1 | Model and methodology changes | The valuation's settings and the basis's method | The earlier close's date |
| 2 | Expected run-off (incl. unwind) | The projection settings. The earlier close's in-force and holdings are projected forward to the chosen close's date, and each portfolio's default multiplier by projection year moves on by the whole years passed. Holdings, sinking-fund schedules and purchases stay with their own portfolios. Cash is rolled even after all holdings run off. The curves and interest rate scenarios stay the earlier close's, as quoted, read at the chosen close's date. | The chosen close's date, as is every later step |
| 3 | New business | The policies in the chosen close's in-force files issued after the earlier close's date, added to the projected in-force | |
| 4 | Liability experience | The in-force files | |
| 5 | Asset experience and trading | The holdings, and each standalone block's opening cash | |
| 6 | Assumption changes (non-economic) | The product assumptions and tables, the reinsurance treaties, and the asset portfolios' assumptions | |
| 7 | Risk-free rate update | The projection's interest rate scenarios. In the market data: the risk-free curve, the standard approach discount curve and the risk margin curve, and the scenarios built from or read with them, the nine scenarios or a scenario file. Each file is taken in the chosen close's version, even when its name is unchanged. | |
| 8 | Spread update | The rest of the chosen close's market data: its other curves and its parameters | |

The table ends on the chosen close, valued on all its own inputs.

A step moves by zero if its replacement inputs leave the valuation unchanged. An experience step can move even when the files match because the later file replaces the rolled opening position. Model and methodology changes is valued at the earlier close's date, so it carries no passage of time. Expected run-off carries the passage of time. Its curves are not rolled to their forward rates, so a curve that is the same at both closes moves neither economic step. The risk-free rate update moves by the change in the three risk-free curves and their scenarios. The spread update moves by the change in the rest of the market data.

### The table

The table has a line for the earlier close, a line for each step and a line for the chosen close. Each step's line gives the change it made and the technical provisions after it. Change for, above the table, chooses the legal entity's total or any one of its blocks.

Under each step's label, a line says what the step changed, naming only inputs that differ between the two closes. Expected run-off says "The (date) close rolled forward to (date)", and new business says "Policies issued since (date)".

The lapse cost is valued at the two closes only. Through the steps it stays at its amount at the earlier close. Its change shows on two lines after the steps, noted "The lapse cost is valued at the two closes only".

| Line | Amount |
|---|---|
| Lapse cost: unwind | `lapse cost at the earlier close × best estimate liability after expected run-off ÷ best estimate liability at the earlier close − lapse cost at the earlier close`, by block. 0 when the block's best estimate liability at the earlier close is 0. |
| Lapse cost: all other changes | `lapse cost at the chosen close − lapse cost at the earlier close − unwind` |

A block that moves from the scenario-based to the standard approach has no lapse cost at the chosen close. Its lapse cost at the earlier close is carried through the steps and released at the chosen close, so the earlier close's totals still reproduce and the close can be signed off.

The whole change, on the chosen close's line, is the chosen close's technical provisions less the earlier close's. Under the table, a line names each block whose binding scenario changed: "The binding scenario of (block) was scenario (n) at the (date) close and is scenario (n) at the (date) close." The line at the foot says "The steps add up to the change in technical provisions.", or that they do not and by how much where that is known.

The foot also links the close's movements file, which the link shows in its folder. The file has one row for each component, owner and line: the level at the earlier close, each step's movement, the lapse cost's unwind and other changes, and the level at the chosen close, by entity and block, with the binding scenario where there is one.

### What changed

Each step's line opens the list of inputs that differ between the two closes in that step. A step with none says "No input differs in this step." Inputs that no step takes are listed under the table's last line, "Other inputs that differ".

| Input | What the list shows |
|---|---|
| A settings or assumptions file | Each changed value, by the label its page shows, with its value at each close. A value that belongs to one close shows that close's date. A value with no label is listed at the end, by its name in the file. |
| A table, in-force, holdings or scenario file | Each close's row count and size. A scenario file also shows its number of scenarios, and a table its shape. |
| An input whose copy at the earlier close is no longer kept | "The (date) close's copy of this file is no longer kept, so its values are not shown." |

The values are read from the copies each close stored when it ran, never from the model's files as they are now. Results has a What changed link for any close with a close before it. It lists every input that differs, not split by step, whether or not the earlier close is signed off and whether or not the chosen close has run.

## 10. What it does not do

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
- The analysis of change values the lapse cost at the two closes only. Its change is split into an unwind and all other changes, not by step.
- An input that no step of the analysis of change takes, such as a reserve basis or a structure file, is listed under Other inputs that differ and has no step of its own.

## 11. How it was checked

| Check | What it covers | What it does not |
|---|---|---|
| The independent EBS check script | Runs a 22-record close of a term, whole life, payout annuity and deferred annuity fixture. From the raw inputs, recomputes the standard approach best estimate liability of the 20 term and whole life records, to a relative 1e-6. Recomputes its 16 annual path points the same way. Recomputes the market value of the holdings left out as not eligible. Checks that the nine scenario rows are present, finite and in order. Checks that exactly one is binding and that it is the greatest. | The nine scenario amounts, the scenario-based best estimate liability, the lapse cost and the risk margin. They are read from the engine's output, not recomputed. |
| A contractual oracle test | A standalone standard approach block of temporary life annuities: best estimate liability, risk margin, technical provisions and standalone deficit, recomputed by hand from the contract terms, at two closes, to a relative 1e-9 | The scenario-based approach |
| The BMA's Simplified Example, method 1.B | A 10-year BBB bond held to maturity: the outstanding nominal and the cash flow at each year end match the BMA's example to 0.00001 per 1,000, both on its own and through a scenario-based valuation | The required starting value or the best estimate liability of that valuation |
| A rebuild of one scenario-based block | The starter's Bermuda multi-year guaranteed annuity block at its 2025-12-31 close, rebuilt from the model's files and the shipped tables with no code of the engine's: the nine scenarios, the 294 eligible holdings, the default and downgrade costs, the run-off with its sales and purchases, and the solve. Each scenario's required starting market value and the best estimate liability agree with the engine's within the solve tolerance of $1,000. The largest difference is $102.27, and the best estimate liability's is $22.31. The rebuild is not among the regular checks. | The liability cash flows, which it takes from the engine. The lapse cost and the risk margin. Features the block does not use, such as calls, borrowing, a minimum trade size and the grading of spreads. |
| The scenario shapes | The nine scenarios restated independently from para 28(7): the shift from the base before the first anniversary, at 5 years, at 10 years and after, and the base's forward roll at months 1, 11, 12, 60, 120 and 180 | Scenarios from a scenario file |
| Risk margin tests | The annual grid formula applied by hand to the driver path, and to the raw cash flows of a standard block | The scenario-based block's driver path itself |
| Analysis of change tests | Chains of two closes in which one set of inputs changes: the risk-free rate update and the spread update each take the change in their own curves, the two economic steps add up to the economic change valued as one step, and the standard approach discount curve moves on the risk-free rate update. A separate standard approach payout annuity test compares each movement and step independently to a relative tolerance of 0.000000001. | Independently valued steps for other products or the scenario-based approach |
| Regime tests | Internal consistency: lapse cost from its two stressed solves, blank and default inputs, holdings left out as not eligible, a scenario file that reproduces the built nine, the deficit as best estimate liability plus lapse cost less assets held | Independent values for any scenario-based amount |

No check recomputes a lapse cost independently of the engine. A scenario-based best estimate liability and its scenarios' required starting market values are recomputed for that one block and close only.

Last reviewed: 2026-12-25, 0.3.1.
