# IFRS 17

An IFRS 17 valuation measures the insurance contracts of the legal entities it covers at each close, under the general model. Contracts are put into cohorts, and each cohort is measured by its fulfillment cash flows, its risk adjustment for non-financial risk and its contractual service margin or loss component. Each close after the first rolls every cohort forward from the signed close before it and produces the statement, the two reconciliations and the disclosures.

These calculations have not been vetted. Do not rely on them for valuation reporting. These are not IFRS 17 financial statements. The IFRS 17 basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation.

Amounts are in one currency. Rates are decimals: 0.035 is 3.5%. Paragraph references are to IFRS 17 Insurance Contracts.

## 1. What is calculated, and its status

| Result | Amounts |
|---|---|
| Cohorts | Each contract's cohort, formed when the contract is first recognized and kept at every later close |
| Fulfillment cash flows | By cohort: the present value of future cash flows at the current discount curve and at the cohort's locked-in curve |
| Risk adjustment for non-financial risk | By cohort, by one of three methods |
| Contractual service margin and loss component | By cohort: at initial recognition, then rolled forward at each later close |
| Liability for remaining coverage | By cohort, block and legal entity: `present value of future cash flows + risk adjustment + contractual service margin` |
| Statement | By product and block, for each legal entity: insurance revenue, insurance service expenses, insurance finance income or expenses, and the net position as an asset or a liability |
| Reconciliations | By cohort, block and legal entity: paragraph 100 (remaining coverage and incurred claims) and paragraph 101 (measurement components) |
| Disclosures | By block and legal entity: paragraphs 106, 107, 109, 117 and 119 |
| Reinsurance held | The same measurement for each treaty a covered product cedes |

The general model is the only measurement model. The premium allocation approach and the variable fee approach are not offered. No transition approach is calculated: neither the modified retrospective approach nor the fair value approach. A first close starts fresh or takes opening balances the user imports.

The app's words are not the Standard's. A cohort, with its profitability, is what the Standard calls a group of insurance contracts. There is no portfolio level: a block's product type stands in its place, or the whole block where its cohorts are by whole block. A product is a product line of the model, by the name its product page shows.

| Convention | What the valuation does |
|---|---|
| Valuation date | The last day of a month, the date of the current close |
| Issue date | Moved to the first of its month. Policy years count from there. |
| Projection | Month by month from the valuation date to the valuation's horizon, 50 years when blank |
| Monthly rates of death and lapse | Converted from the annual rates as the product page sets |
| Cash flow timing | Each kind of cash flow is discounted at the time in the month at which the projection pays it |
| Discount factor at the end of month m | `(1 + spot rate for m months + illiquidity premium)^(−m ÷ 12)` |
| Discount factor within a month | Interpolated geometrically between the factors at the start and end of the month |
| Issue year | The legal entity's fiscal year. An entity with no fiscal year end uses calendar years. |

## 2. What it needs

No input is required. A blank input takes the value its row states, or leaves a result not calculated. The valuation's page has six sections of inputs.

| Section | Inputs |
|---|---|
| Covered business | The legal entities covered. For each block, Cohorts by: Product type or Whole block. The current close's number of cohorts in each block is shown beside it. |
| Actuals | The close's actuals file, with Save a template… and What the file gives. Before the first close is signed off, Opening at the first close: Contracts already in force (Start fresh or Imported balances) and the Opening balances file. |
| Methodology | The valuation date (the current close's) and the projection horizon. Under Contractual service margin: Premiums received that differ from those expected (Adjust the contractual service margin, or Count in the period's result) and Coverage units (Discounted at the locked-in curve, or Not discounted). |
| Liabilities | Measurement, by product: In scope, Coverage units, Investment component, Illiquidity premium. Expenses, finance income and the onerous test, by product: Maintenance expenses that count, Acquisition expenses that count, Finance income or expenses (Profit or loss, or Split with OCI), Onerous test load. Profitability when first recognized: the margin for no significant possibility of becoming onerous. Reinsurance held: the reinsurer's non-performance for each treaty, shown only when a covered product cedes. |
| Risk adjustment | Each product's method (Stressed present value, Cost of capital or Supplied) with its supplied share of outflows or supplied amount. Each legal entity's five stresses and its correlations file. The cost of capital rate. The confidence level. |
| Scenarios and rates | Current discount curve. Stochastic scenarios. Index scenarios. |

| Input | Blank |
|---|---|
| Cohorts by | Product type |
| Actuals file | Every amount of the period is taken as expected |
| Contracts already in force | Start fresh |
| Projection horizon | 50 years |
| Premiums received that differ from those expected | Adjust the contractual service margin |
| Coverage units | Discounted at the locked-in curve |
| In scope | In scope |
| Coverage units and investment component, by product | The program's choice for the product type (section 4) |
| Illiquidity premium | 0 |
| Maintenance and acquisition expenses that count | 1: all of them |
| Finance income or expenses | Profit or loss |
| Onerous test load | The product's ratio of risk adjustment to the present value of outflows at the prior close. At a first close, or with no ratio there, no load. |
| Margin for no significant possibility of becoming onerous | No contract is put in that cohort |
| Reinsurer's non-performance | 0 |
| Risk adjustment method | Stressed present value |
| A stress's shock | That stress is not run and adds nothing. The close says so once. |
| Correlations between the stresses | The larger of the two lapse losses, plus the larger of mortality and longevity, plus expenses |
| Cost of capital rate | Under the cost of capital method, no risk adjustment, and sign-off waits until it is given |
| Confidence level | The disclosure says "Not given." |
| Current discount curve | Nothing is measured, and sign-off waits until a curve is chosen |
| Stochastic scenarios | One path on the curve's own forward rates |
| Index scenarios | A flat index, 0% returns |

Whether a contract transfers significant insurance risk is the user's judgment, given by In scope. No test is made. A product whose contracts would qualify for the variable fee approach is marked out of scope.

Two products that share a cohort but choose differently for finance income or expenses: the cohort keeps the choice of the first in the model's order, and the close says so once. The cohort's locked-in curve takes the first product's illiquidity premium in the same way. A product with an account value always takes Profit or loss.

A valuation file that names a product, treaty or block the model does not have stops the run, naming it.

## 3. Cohorts and initial recognition

A contract's cohort is its block, its product type, the fiscal year it was issued in and its profitability when first recognized, within its legal entity. In a block whose cohorts are by whole block, the product type is left out: the block's contracts of every product type issued in one year with one profitability share a cohort. A cohort never holds contracts of two blocks, and so never of two legal entities. An entity's products in no block form cohorts under "No block".

A cohort is named by its product, issue year and profitability, as "Whole life 2025 · Other", or "2025 · Other" in a block by whole block. The actuals and opening balances files name a cohort the same way, within its block.

A contract is first recognized at the first close whose in-force file holds it. It keeps its cohort at every later close, whatever later assumptions or curves say. A change of Cohorts by after a close applies only to contracts recognized afterwards, and the close says so once for the block.

### Profitability

Each contract new at a close is projected on its own and valued at the current curve plus its product's illiquidity premium. The premiums it paid before the close count as received.

| Item | Formula |
|---|---|
| Recognition ratio | `(present value of outflows − present value of inflows + load × present value of outflows) ÷ present value of premiums` |
| Present value of premiums, for the ratio | The future premiums plus the premiums paid before the close. With none, the present value of outflows. |
| Load | The product's Onerous test load, else its ratio of risk adjustment to the present value of outflows at the prior close, else 0 |

| Recognition ratio | Profitability |
|---|---|
| Above 0 | Onerous |
| From minus the margin, exclusive, to 0 | Other |
| At or below minus the margin | No significant possibility of becoming onerous |

A negative margin is read as 0, with a note. The new contract is then projected again in its cohort's cash flows, so a new contract is projected twice and a carried one once. The close says how many contracts were projected once more.

A cohort sorted as onerous that carries no loss component once measured keeps its contracts, but its profitability is shown as "Not onerous". The close says so once for the product, naming the load.

On a close with stochastic scenarios, each new contract is projected on every path. Its recognition ratio is taken once, on the means over the paths of its present values: the ratio of the means, not the mean of each path's ratio.

### The first close

At the first close, the period is the fiscal year to date.

| Contracts | At a fresh start | With imported balances |
|---|---|---|
| Issued in the fiscal year to date | Tested for a loss and initially recognized in the period | The same |
| Issued before the fiscal year | Not tested: profitability Other. Their cohorts start with no history. | Their cohort and its balances come from the opening balances file. Contracts whose cohort the file leaves out start fresh, and the close says so once. |

## 4. Fulfillment cash flows

Each in-scope contract is projected once in its cohort. The projection's cash flows are then valued at the current curve plus the product's illiquidity premium, and again at the cohort's locked-in curve.

| Component | What it holds |
|---|---|
| Premiums | Premiums received |
| Claims | Death benefits, surrenders with maturities and partial withdrawals, annuity payments, annuitized account values, living rider claims and cash dividends, less the investment component |
| Investment component | As the product's choice below |
| Expenses | The maintenance share of the maintenance, per-policy, per-premium and claim expenses. Premium tax. Renewal commissions, less the chargebacks made after the policy's first policy year. |
| Acquisition | The acquisition share of the acquisition expenses. Heaped commissions, less the chargebacks made in the policy's first policy year. |
| Policy loans | New loans paid out, less the loan balances repaid from benefits |

| Item | Formula |
|---|---|
| Fulfillment cash flows before the risk adjustment | `claims + investment component + expenses + acquisition + policy loans − premiums`, each discounted |

A commission item is heaped or renewal as its Heaped or renewal election says. An item with no election is heaped in policy year 1 and renewal after. Commissions and premium tax count in full: the two expense shares do not touch them. The shares multiply the expenses the projection already produced. The rest of the maintenance and acquisition expenses is not attributable and is left out of the fulfillment cash flows. The close gives its present value for each product where it is not 0.

The hedge of an indexed contract is not a contract cash flow and is left out, said once for the product.

### Investment component and coverage units

| Choice | Investment component |
|---|---|
| Cash value | Full surrenders, whole. Maturities, up to the account value released on a contract with an account value, whole otherwise. Deaths on a contract with an account value, as below. |
| Account value | Full surrenders less a positive market value adjustment. Maturities and deaths as for Cash value. Partial withdrawals and annuitized account values, whole. |
| None | Nothing |

On a contract with an account value, the investment component at death is the cash value a surrender would pay that month, before any market value adjustment, capped at the death benefit paid. The rest of the death payment is a claim. There is one exception: on interest-sensitive whole life, the increased sum assured's cash value is left out at death and counted in claims. See [Known issues](known_issues.md#results-and-inputs-to-check). On whole life, endowment and preneed, nothing paid at death is an investment component. Survival benefits are claims.

A terminal dividend paid on a surrender and not at maturity is a claim, not part of the cash value investment component. It stays in claims at a projected lapse at the horizon.

With the Account value choice, a positive market value adjustment paid on a full surrender is a claim: `investment component = full surrenders paid − positive market value adjustments`. The adjustment is taken for each in-force record, so one record's negative adjustment does not reduce another's positive one. A negative adjustment stays in the investment component, which is the lower amount paid. This applies to fixed deferred annuities, fixed indexed annuities and interest-sensitive whole life. A surrender at the projection horizon pays no adjustment. The treatment is the program's choice: IFRS 17 does not mention market value adjustments, and the Cash value choice counts the whole surrender payment.

| Choice | Coverage units of a month |
|---|---|
| Death benefit | The death benefit in force on the contracts in force at the start of the month: every death benefit a death in the month pays, with paid-up additions, the extended term amount in force, the residual face after an accelerated critical illness claim, and each term and accidental death rider's amount. Expected deaths are not needed. |
| Annuity payment | The payments of the month |
| Account value | The account value at the start of the month |
| Policies | The policies in force at the start of the month |
| Premium | The premiums of the month |

| Product type | Coverage units | Investment component |
|---|---|---|
| Term | Death benefit | None |
| Whole life, endowment, preneed | Death benefit | Cash value |
| Universal life, interest-sensitive whole life, indexed universal life | Death benefit | Account value |
| Fixed deferred annuity, fixed indexed annuity | Account value | Account value |
| Payout annuity | Annuity payment | None |

These are the program's choices, not the Standard's. Each product may choose another.

### Discounting, scenarios and index paths

The current discount curve is one curve of the close's curves file. Each product's illiquidity premium is added to every spot rate. The building of the curve, top-down or bottom-up, is the user's: the program takes the finished curve.

Each cohort's locked-in curve is the current curve at its initial recognition plus its first product's illiquidity premium. Each close rolls it forward on its own forward rates to the close's date and keeps it. A later market never resets it.

Blank, the cash flows are projected on one path: the current curve rolled forward on its own forward rates. The expected position at a later close is an exception: it is rolled on the interest scenarios of the model's projection file, which matters where a declared rate renews between closes. See [Known issues](known_issues.md#results-and-inputs-to-check). With Stochastic scenarios given, every amount is the mean over the file's scenarios: the first path plus the mean of each path's difference from it, so identical paths give the one-path figures exactly. The scenarios must be consistent with the current curve (paragraph B44), and that is the user's responsibility.

A valuation never takes index scenarios from the model's file or from a projection. Each close names its own on Scenarios and rates, under Index scenarios, and a new close carries the choice as it carries the curves. A later close that names a file the prior close did not name stops: see [Known issues](known_issues.md#ifrs-17).

| Index scenarios | Effect |
|---|---|
| Blank | A flat index: a strategy crediting from an index on the scenarios sees every level constant and a 0% return on every path, with no dividend yield. A strategy crediting another way (returns by policy year, a declared rate, an option budget, fixed growth) is unchanged. |
| A set without an index a strategy names | That strategy uses a flat index, 0% returns, and the close says so once |
| A set whose number of paths is not the close's | The close stops before it runs, naming the set and both counts, when a product it values credits from an index on the scenarios. Otherwise the set is not read and the close runs as with the row blank. |

A close that forms no cohorts says so in one line: the blank input that causes it ("Current discount curve is blank, so the contractual service margin and liability for remaining coverage are not calculated."), or "No curves are given for this close, so …", else "The close formed no cohorts, so no contract is valued under IFRS 17."

## 5. Risk adjustment

The risk adjustment for non-financial risk (paragraphs 37 and B86 to B92) is found for each cohort by its products' method.

| Method | Risk adjustment |
|---|---|
| Stressed present value | The combined loss of the five stresses |
| Cost of capital | `cost of capital rate × the sum over year ends of (combined loss × present value of outflows at the year end ÷ present value of outflows at the valuation date × (1 + spot rate for the following year end)^(−years to the following year end))` |
| Supplied | A share of the present value of outflows at the current curve, or an amount for the product, shared among the product's own cohorts by their present value of outflows |

The cost of capital method runs on the annual grid of the EBS risk margin, discounted at the current curve plus the illiquidity premium. Under Supplied, no stressed projection is run for the product, and a product given neither a share nor an amount has no risk adjustment, said once.

| Stress | Change |
|---|---|
| Mortality increase | Mortality rates × `(1 + shock)` |
| Longevity | Mortality rates × `(1 − shock)` |
| Lapse increase | Lapse rates × `(1 + shock)` |
| Lapse decrease | Lapse rates × `(1 − shock)` |
| Expense increase | Each maintenance expense item × `(1 + shock)`. Acquisition expenses, premium tax and commissions are not stressed. |

| Item | Formula |
|---|---|
| A stress's loss | `fulfillment cash flows under the stress − fulfillment cash flows of the base`, at the current curve, never below 0 |
| Combined loss, blank correlations | `larger of the two lapse losses + larger of the mortality and longevity losses + expense loss` |
| Combined loss, with a correlations file | `square root of (losses × correlation matrix × losses)` |

The correlations file is a table over the five stresses, in any order. It must be symmetric, with 1 on the diagonal and every entry from −1 to 1. A file that breaks one of these is refused, naming the row and column. A matrix that is not positive semi-definite is used as it is, and the close says so once.

Each cohort's risk adjustment stands alone, never below 0. There is no diversification between cohorts: a product's, block's or legal entity's risk adjustment is the sum of its cohorts'. The program does not find the confidence level the shocks correspond to. The confidence level for the disclosure (paragraph 119) is given, never calculated.

Each close keeps each product's ratio of risk adjustment to the present value of outflows. The next close reads it as the product's onerous test load when that load is blank.

A supplied amount moves with the present value of outflows on each step of the analysis of change before Changes in non-financial assumptions. From that step on it is the amount supplied. The close says once, for each such product, how its change splits by step.

## 6. Contractual service margin and loss component

The analysis of change runs inside each close. Each step changes one set of inputs, so each step's change in a cohort's fulfillment cash flows and risk adjustment has one cause. The changes that adjust the contractual service margin are measured at the cohort's locked-in curve.

### At initial recognition

| Item | Formula |
|---|---|
| Measure | `fulfillment cash flows + risk adjustment − cash flows before the close` |
| Contractual service margin | Minus the measure, where the measure is below 0 |
| Loss component | The measure, where it is above 0. It is a loss of the period. |
| Cash flows before the close | `premiums received − acquisition cash flows, claims and expenses paid`, between the contracts' issue and the close |

The cash flows before the close come from the cohort's rows in the actuals file, else its share of its product's rows by the premiums its contracts paid. With no premiums row, they are the premiums the contracts paid before the close, less their share of the acquisition row. Section 8 gives the sharing rules. A cohort recognized at a close has no accretion and no release at that close.

A cohort that starts fresh has no loss component. Its contractual service margin is minus its fulfillment cash flows plus risk adjustment where that is an asset, and 0 otherwise. Nothing goes to the period's result.

### At a later close

1. The opening contractual service margin is accreted at the opening locked-in curve over the months since the prior close: `opening margin × ((1 + spot rate for those months)^(months ÷ 12) − 1)`.
2. It is adjusted by the changes that relate to future service: contracts joining the cohort, with their cash flows before the close; Changes in methodology; Experience on the contracts in force; Changes in non-financial assumptions; premiums received against those expected, unless they Count in the period's result; investment components paid against those expected.
3. A favorable total first reverses the loss component, and the rest raises the margin. An unfavorable total lowers the margin to 0, and the rest raises the loss component.
4. Part of the loss component is allocated against the period's expected claims, expenses and release of risk adjustment. All of it is allocated once no coverage is left.
5. The margin is released: `margin before release × coverage units of the period ÷ (coverage units of the period + discounted future coverage units)`.

Changes in discount rates never adjust the margin. Acquisition cash flows paid above or below those expected are a service expense of the period and do not adjust it.

A cohort that opens with a margin or a loss component and has no contracts left is valued with no fulfillment cash flows, no risk adjustment and no coverage units to come. Its whole margin is released, its whole loss component allocated, and it closes at 0. Later closes value it again only while it has outstanding claims or remaining coverage.

## 7. Statement and disclosures

| Item | Per cohort |
|---|---|
| Insurance revenue | `expected claims and expenses of the period, without investment components − their loss component share + change in the risk adjustment − its loss component share + contractual service margin released + acquisition cash flows recovered + premium experience counted in the period's result` |
| Insurance service expenses | `actual claims, without investment components + actual expenses + acquisition cash flows recovered + acquisition cash flows paid above or below expected + losses on onerous cohorts − their reversals − loss component allocated` |
| Insurance finance income or expenses | `change in the fulfillment cash flows at the current curve − future-service changes at the locked-in curve + expected net outflows of the period + accretion of the margin` |
| Other comprehensive income, under Split with OCI | `change in (fulfillment cash flows at the current curve − fulfillment cash flows at the locked-in curve)`. Profit or loss takes the rest. |

Expected amounts are the prior close's for the months between the two closes. The acquisition cash flows are recovered by coverage units, as the margin is released. The change in outstanding claims is added to the service expenses of the block and the legal entity. The whole change in the risk adjustment is in the insurance service result.

| Page or workbook tab | What it shows |
|---|---|
| Results | For a legal entity, a block, "No block" or a cohort: the result of the period (insurance revenue, insurance service expenses, insurance service result, insurance finance income or expenses), then the liability for remaining coverage from the prior close to this one (present value of future cash flows, risk adjustment, contractual service margin, total). For a treaty: Reinsurance result and Finance income or expenses from reinsurance held, then Reinsurance held for remaining coverage, from the prior close to this one. |
| Cohorts | Each cohort of the close, and reinsurance held by treaty. A row opens Results on that cohort. |
| Disclosures | Five tables for a legal entity, block or treaty: remaining coverage and incurred claims, insurance revenue, contracts initially recognized in the period, the contractual service margin expected to be recognized, and the risk adjustment |
| Open in Excel | The close's results workbook: Cover, Result of the period, Roll-forward, Cohorts, one tab per disclosure table, and Notes |

On Results, the contracts initially recognized are shown at their present value, and their cash flows before the close follow on their own row, Paid before the close. The loss on the onerous contracts recognized is a line beneath them: "Of which: loss component of the onerous contracts recognized". It is in no column's sum. A step with no amount at the level shown is not drawn. Home and the strip of closes show the insurance contract liabilities.

The contractual service margin expected to be recognized is shown within 1, 2, 3, 4 and 5 years, from 5 to 10 years and over 10 years. Each band is the closing margin times the cohort's share of discounted future coverage units in it, with no future accretion and no contracts recognized later.

The close also writes its statement, reconciliation, disclosure and cohorts files, each headed by the unvetted note and "These are not IFRS 17 financial statements.", and its movements file, whose rows carry the analysis of change in the Standard's words. Each cohort's, block's and legal entity's reconciliations must close exactly. One that does not is a requirement that holds sign-off: it means the program is wrong, not an input.

A cohort's statement items follow its own measurement. A cohort that holds contracts of two products is counted in its block's and legal entity's totals, never in a product total, and a product total that leaves one out says so.

## 8. Actuals, opening balances and closes without them

### The actuals file

A close's actuals file is chosen on its Actuals page. It is read by that close only and never carried to a later close. Save a template… writes a file with one row for each product in scope and item, amounts blank. What the file gives shows its amounts by product and item, a dash for an amount it does not give.

| Column | What it holds |
|---|---|
| Product | A product of the model, by the name its product page shows |
| Cohort | Optional: a cohort's name within the product's block. Blank: the product as a whole. |
| Item | Premiums; claims, including any investment component; investment components, the part of claims that is one; expenses; acquisition; outstanding claims. With the Account value choice, a positive market value adjustment paid on a full surrender is in claims only. |
| Amount | The period's total. Amounts paid and received are both positive. |

Commission on policies in their first policy year goes under acquisition, later commission under expenses. Amounts in the file are taken as given, never multiplied by the expense shares. An item given for a product and one of its cohorts, a repeated row, the same cohort under two names, an unknown product or an amount that is not a finite number is refused, naming the file's line. A row with an amount but no product or no item is left out, and the close says so once. A premiums row of zero is zero, not blank. A row with no amount gives nothing, and a wholly blank row is skipped. On the command line, `actuarigo period new -input actuals=FILE` names the file for the close it makes.

| Sharing | Rule |
|---|---|
| A product's row among its cohorts | By the cohorts' expected amounts of the item in the period. Investment components go by the cohorts' expected claims, investment components included, as claims do. |
| Outstanding claims | By the cohorts' expected claims of the period, equal shares where they expect none |
| Contracts recognized in the period | First, by the premiums they paid before the close. They take at most the product's whole rows, and the same share of investment components as of claims. |
| An actual amount none of a product's earlier cohorts expected | Among those cohorts by their coverage units of the period, equal shares where they have none, in the statements only. The margin does not take it. |
| An actual investment component none of a product's earlier cohorts expected | A product's only earlier cohort takes it: insurance claims are lower by it, and it adjusts the margin before its release, or the loss component where no margin is left. With several earlier cohorts, it stays in insurance claims and sign-off waits until the file gives it by cohort. |

A file that gives investment components and leaves claims blank, for a product or a cohort, takes the claims as the investment components given, and the close says so. Where the row names a cohort the close does not have, the claims stay as expected. Sign-off waits where a product or cohort is given more investment components than claims, and where a cohort's own investment components are more than its share of the product's claims. Giving both amounts by cohort avoids the sharing. An investment components amount of 0 counts as given and never holds sign-off. Where a product of several cohorts gives claims and no investment components, a cohort's insurance claims can be below zero, because what it expected is taken out of its share. The close names those cohorts and can still be signed off.

An investment component payable and not yet paid at the close has no row of its own. It is given in claims and in investment components in the period it becomes payable, and is then shown as paid. Given as an outstanding claim until it is paid, it counts in insurance service expenses, and the margin takes it a period late.

### A close with no actuals

A close with no actuals file takes every amount of the period as expected, and Results says so with a link to Actuals. With some items missing, one sentence names them by product. New contracts are recognized with the premiums they paid before the close and no other cash flow before it, said once for each product. On several scenario paths, only the contracts of products that read the scenarios are projected once more on each path, and the close gives the two counts.

Outstanding claims are only those the actuals file gives, with no risk adjustment on them. A close that gives none after a close that had some carries none, and says so.

### Opening balances

At the first close, Contracts already in force chooses Start fresh or Imported balances. The Opening balances file names each cohort by its name, on a row of its block and legal entity, with its opening margin or loss component and its locked-in curve. It is stored in the first close. A cohort in imported balances takes only its accretion and its release at its first close, is not reconciled there, and is said once. Its measured liability for remaining coverage is still in its block's and legal entity's financial position.

## 9. Reinsurance held

A product with a reinsurance treaty has its contracts issued measured gross, and each treaty is measured as reinsurance contracts held (paragraphs 60 to 70A). The held side reads the ceded cash flows of the same projections. Nothing is projected again.

| Item | Rule |
|---|---|
| Cohorts | One per treaty, issue year and legal entity, over the contracts the projection cedes to the treaty. A treaty limited to in-force or to new business with an effective date takes a contract by its issue date against that date, at every close alike. A signed close is not restated: a held cohort that a close made in 0.3.0 left out is initially recognized at the next close, at that close's date, unless the earlier close is re-opened. A contract ceded to two treaties is in a cohort of each. The issue year is the fiscal year of the treaty's effective date, else of the close at which the cohort is first measured. A held cohort is not split by profitability. |
| Fulfillment cash flows, an asset | `recoveries of death benefits, rider claims, surrenders and annuity payments × (1 − non-performance) + allowances + modco adjustment + ceding commission + recapture payment − ceded premiums − yearly renewable term premiums − initial premium` |
| Risk adjustment | The risk transferred: for each underlying cohort, its risk adjustment gross of the treaty less the same net of it, shared by the recoveries |
| Contractual service margin at initial recognition | `−(fulfillment cash flows + risk adjustment)`, with no floor, plus the loss recovered |
| Loss-recovery component | The treaty's share of each underlying cohort's loss on onerous contracts: `present value of the treaty's recoveries before non-performance ÷ present value of the cohort's claims`, or the quota share on coinsurance |
| Coverage units | Yearly renewable term: the underlying units × `ceded amount at risk ÷ amount at risk`. Other treaties: the underlying units × the same share as the loss recovered. A treaty with an effective date or a recapture date has no coverage units, and releases no margin, in the months it cedes nothing. |

The held margin is accreted at the held cohort's own locked-in curve, adjusted by its future-service changes and released by its coverage units. The loss-recovery component follows the underlying loss components' reversals and allocations and never exceeds their recoverable part. Each treaty has one statement row with the reinsurance result as one net amount, its finance income or expenses, and its remaining coverage in the liabilities' sign.

Assumed reinsurance is measured as the projection's product is, like any contract issued.

## 10. Closes, sign-off and the roll-forward

A close is made, run, signed off, re-opened and checked as on the [EBS](ebs.md#8-closes-and-sign-off) valuation. New close… carries the prior close's curves and index scenarios. A close that carries its curves says so.

Each close measures its change from the signed close before it: its cohorts, balances and locked-in curves are those that close kept. A close whose prior is not signed, or a first close, measures every cohort at initial recognition. While a prior close is re-opened, the next close reads the onerous test's ratio from the prior's last signed copy.

| Step of the analysis of change | Where its change goes |
|---|---|
| Changes in methodology | Adjusts the margin |
| Expected movement (release and unwind) | Revenue, release and finance |
| Contracts initially recognized in the period | Their initial recognition |
| Experience | Adjusts the margin |
| Changes in non-financial assumptions | Adjusts the margin |
| Changes in discount rates and financial assumptions | Insurance finance income or expenses |

The asset experience step keeps its own name and moves nothing an IFRS 17 close measures. An IFRS 17 close reads no asset holdings, so a holding that matured before the close date does not stop it.

A close may be more than 12 months after the prior close. A prior close signed by an earlier version kept 12 months of expected amounts and is named as needing to be re-opened and signed again. A close may read a product's in-force file under a new name, such as a dated name each close, and its rolled in-force is placed at the new name. Where a product's in-force file is the one an earlier close valued, Results says so first in This run. Products that share one in-force layout file run as if each had its own. An in-force record the reader rejects is left out of every close, counted and named with its reason. A payout annuity's states after the roll-forward, a guarantee still paying after the death or a joint survivor, keep the cohort of the contract they came from.

## 11. The starter's two closes

The starter's IFRS 17 valuation measures the Bermuda reinsurer's three blocks: the multi-year guaranteed annuity (bm_myga), the fixed indexed annuity (bm_fia) and the payout annuity (bm_spia). Every policy record is made up and the market data is illustrative. The current discount curve is the Bermuda market file's risk-free curve, with a 3-month rate of 0.035. The risk adjustment is the stressed present value, with lapses up and down 0.40 and mortality up, longevity and expenses up 0.10 each, combined by the blank rule. No actuals file ships, and the entity states no fiscal year end, so cohorts are by calendar year.

The first close is at 2025-12-31 on the December in-force files. The second is at 2026-03-31 on the March files: each December file rolled forward three months by the program's own projection, the payout annuity's with a quarter's new issues. The steps are in the starter's read-me.

### 2025-12-31

The contracts issued before 2025 start fresh: 24 cohorts, profitability Other, no margin and no loss component. The 278 contracts issued in 2025 are tested for a loss with no load, as at any first close. Every amount is rounded to the cent separately, as the app shows it, so a total may differ by a cent from the sum of the parts shown.

| Block | Cohort | Present value of future cash flows | Risk adjustment | Contractual service margin | Loss component |
|---|---|---:|---:|---:|---:|
| bm_myga | Fixed deferred annuity (FDA / MYGA) 2025 · Onerous | 7,844,655.46 | 44,979.05 | — | 363,792.62 |
| bm_fia | Fixed indexed annuity (FIA) 2025 · Onerous | 787,299.92 | 1,392.94 | — | 6,715.13 |
| bm_fia | Fixed indexed annuity (FIA) 2025 · Other | 12,570,812.47 | 43,149.94 | 293,106.67 | — |
| bm_spia | Payout annuity (SPIA / DIA) 2025 · Onerous | 6,990,479.06 | 166,476.84 | — | 442,662.19 |
| bm_spia | Payout annuity (SPIA / DIA) 2025 · Other | 5,217,863.69 | 85,584.07 | 106,143.35 | — |

| Results, Bermuda reinsurer | Present value of future cash flows | Risk adjustment | Contractual service margin | Total |
|---|---:|---:|---:|---:|
| Opening | — | — | — | — |
| Cohorts started fresh at the first close | 269,621,359.99 | 3,658,387.44 | — | 273,279,747.43 |
| Contracts initially recognized in the period | 33,411,110.60 | 341,582.85 | 399,250.02 | 34,151,943.47 |
| Of which: loss component of the onerous contracts recognized | | | | 813,169.95 |
| Paid before the close | −33,338,773.52 | — | — | −33,338,773.52 |
| Cash flows | 33,338,773.52 | — | — | 33,338,773.52 |
| Closing | 303,032,470.59 | 3,999,970.29 | 399,250.02 | 307,431,690.89 |

The contracts recognized paid 33,338,773.52 of premiums before the close. Their loss is `34,151,943.47 − 33,338,773.52 = 813,169.95`, the sum of the three onerous cohorts' loss components to within a cent from rounding. The result of the period is insurance revenue 0.00 and insurance service expenses 813,169.95. The insurance contract liabilities are 307,431,690.89.

### 2026-03-31

The second close tests its new contracts with each product's ratio at the first close: 0.0076945 for bm_myga, 0.00475913 for bm_fia and 0.0259329 for bm_spia. The ratio for bm_spia is `2,777,767.28 ÷ 107,113,638.84`, its risk adjustment over its present value of outflows at 2025-12-31. The 18 payout annuities issued in the first quarter of 2026 form two cohorts.

| Block | Cohort | Present value of future cash flows | Risk adjustment | Paid before the close | Contractual service margin | Loss component |
|---|---|---:|---:|---:|---:|---:|
| bm_spia | Payout annuity (SPIA / DIA) 2026 · Onerous | 2,481,938.28 | 54,156.55 | 2,411,005.05 | — | 125,089.77 |
| bm_spia | Payout annuity (SPIA / DIA) 2026 · Other | 706,259.03 | 8,426.81 | 766,056.55 | 51,370.71 | — |

| Results, Bermuda reinsurer | Present value of future cash flows | Risk adjustment | Contractual service margin | Total |
|---|---:|---:|---:|---:|
| Opening | 303,032,470.59 | 3,999,970.29 | 399,250.02 | 307,431,690.89 |
| Contracts initially recognized in the period | 3,188,197.31 | 62,583.36 | 51,370.71 | 3,302,151.37 |
| Of which: loss component of the onerous contracts recognized | | | | 125,089.77 |
| Paid before the close | −3,177,061.60 | — | — | −3,177,061.60 |
| Contractual service margin recognized for the services provided | — | — | −8,842.20 | −8,842.20 |
| Risk adjustment: release for the risk expired, net of interest accreted | — | 5,399.41 | — | 5,399.41 |
| Insurance finance income or expenses | 2,932,143.54 | — | 3,448.50 | 2,935,592.04 |
| Cash flows | −3,258,533.69 | — | — | −3,258,533.69 |
| Closing | 302,717,216.15 | 4,067,953.05 | 445,227.03 | 307,230,396.23 |

| Contractual service margin | Amount |
|---|---:|
| Opening | 399,250.02 |
| New contracts | 51,370.71 |
| Accretion, `399,250.02 × (1.035^(3 ÷ 12) − 1)` | 3,448.50 |
| Released | −8,842.20 |
| Closing | 445,227.03 |

| Result of the period | Amount |
|---|---:|
| Insurance revenue | 2,400,046.35 |
| Insurance service expenses | 2,521,693.33 |
| Insurance service result | −121,646.98 |
| Insurance finance income or expenses | 2,935,592.04 |

Insurance revenue is the expected claims and expenses 2,395,074.77, less 3,870.62 for the change in the risk adjustment, plus the margin released 8,842.20. The cash flows are the premiums received 3,177,061.60 less claims 2,276,349.01, investment components 4,025,824.23 and expenses 133,422.04. With no actuals and in-force files rolled by the program's own projection, Experience moves nothing. The insurance contract liabilities are 307,230,396.23.

Two points of the starter are its own. It ships no asset holdings at 2026-03-31, which the IFRS 17 close does not read. Some of the payout annuities issued in the first quarter of 2026 are in the onerous cohort because the second close tests new contracts with the prior close's ratio of risk adjustment, where the first close tested its new contracts with none.

## 12. What it does not do

Out of scope:

- The premium allocation approach and the variable fee approach (paragraphs 45, 53 to 59, B101 to B118).
- Transition approaches as calculations (paragraphs C5 to C24B): neither the modified retrospective approach nor the fair value approach.
- An asset for acquisition cash flows paid before a cohort is recognized (paragraphs 28B to 28F).
- The effective yield and projected crediting rate methods for other comprehensive income (paragraph B132).
- Contract modification and derecognition (paragraphs 72 to 77), and recycling other comprehensive income.
- Expensing a net cost of reinsurance for past events at once (paragraph 65A): it is in the held margin like any other net cost.
- A projection of future IFRS 17 earnings, and mapping a general ledger extract into actuals.
- Explaining the finance result against the returns of the backing assets (paragraph 110), and disclosing the discount rates used.

Limitations of this version:

- Actual cash that none of a product's cohorts expects is shared among the product's earlier cohorts by their coverage units of the period, in the statements only. An investment component is treated as section 8 says.
- Claims and investment components given for a product of several cohorts are shared by one weight. A cohort can then show an experience difference when the product's actuals equal the forecast, and the margin, loss component, revenue and service result can differ from those with both amounts given by cohort.
- Actual claims are not split by the program. A positive market value adjustment given under investment components is read as an investment component above the expected one and moves the margin or the loss component.
- An investment component payable at a close and paid later is not in the liability for incurred claims.
- A positive market value adjustment on a partial withdrawal stays in the investment component, unlike one on a full surrender.
- The cash value paid at death on whole life, endowment and preneed is counted in claims, not as an investment component.
- The loss component is not capped at the liability, and an onerous cohort's insurance revenue can be negative. On a universal life repayment test model, whose policies have no account value and which tests mechanics only, the July quarter opens with a loss component larger than the liability (93,042.49 against 92,413.64), and its insurance revenue is negative (−135.11). This is an open point of the unvetted basis. The cause is not proved.
- Acquisition cash flows paid above or below those expected are a service expense of the period and do not adjust the margin.
- Reinsurance held: nothing is counted as paid to the reinsurer before the close, the recovery share of a loss is measured before non-performance, and a held cohort takes no actuals and has no incurred claims. Its locked-in curve takes its first product's illiquidity premium, and it cannot take imported opening balances. Modco and funds withheld treaties are measured on their settlement cash flows only. A treaty that starts and is recaptured between two closes has a held cohort at the later close with no cash flows and no margin: the cover given between the two dates is not measured.
- When an in-force file gives no commission paid, a policy's chargeback base at the projection start counts only the charged-back commission items on premium and on the target premium split.
- A fresh start with no opening balances: a cohort that would be a liability opens with no margin and no loss component, and a cohort that would be an asset opens at zero, with a margin equal to that asset. A user with the history supplies opening balances.
- The change in the risk adjustment is shown whole in the insurance service result. Its split between release and interest (paragraph 81) is not offered.
- A product with an account value has no other comprehensive income option.
- On one path there is no time value of options and guarantees.
- The contract boundary is the projection's own premium and coverage terms. Distinct components are not separated.
- Contracts are recognized at the first close whose in-force file holds them. The other triggers of paragraph 25 are not built.
- Policy year 1 stands for the upfront commission on every product. Riders follow their base policy's year.
- When products share a cohort, the opening supplied risk adjustment amount is kept by cohort, so a product's step-by-step split is not right when its amount changes. Its closing amount and total change are.

The first close made after updating from 0.3.0 or earlier still splits the period's expected surrenders the earlier way. The effect, and how to give the actuals of that close, are in [Known issues](known_issues.md#ifrs-17).

By product, each close says these once:

| Product | Not covered |
|---|---|
| Preneed | Linked funeral or service promises (cash death benefit only). Reduced paid-up and other continuation elections, new loans and loan repayments. Discretionary benefits are not separated from financial changes. |
| Whole life | The investment component is the cash value as projected, not a minimum repayable in every outcome. Continuation elections, new loans and loan repayments. Dividends are not separated from financial changes. |
| Term | Nothing more |
| Endowment | Extended term and other continuation elections, new loans and repayments. Coverage units are the death benefit only. |
| Payout annuity | Indexed increases and commutation. Certain periods and refunds are not an investment component. |
| Fixed deferred annuity | Life payments after a guaranteed conversion: the account value is paid at conversion. Declared crediting is not separated from financial changes. |
| Universal life | Premiums follow the projection's schedule. New loans and repayments. Coverage units are the death benefit only. |
| Fixed indexed annuity | Life payments after a guaranteed conversion. The option budget's hedge is not a contract cash flow. |
| Interest-sensitive whole life | Continuation elections, new loans and repayments. Declared crediting is not separated from financial changes. |
| Indexed universal life | Premiums follow the projection's schedule. New loans and repayments. The option budget's hedge is not a contract cash flow. |

## 13. How it was checked

| Check | What it covers |
|---|---|
| Independent IFRS 17 check | The payout annuity case over three closes, from the raw inputs: each record's cohort, the present values by component at the current and locked-in curves, the risk adjustment by stressed present value, the margin at initial recognition, then accretion, experience, the loss component's allocation, release and insurance revenue. Term, whole life and coinsured term cohorts, measured gross, at two closes, the second with a lapse change. Relative tolerance 0.000000001. A shift in the curve must make it fail. |
| Payout acceptance case | The same case tied by hand over three closes |
| Two-entity acceptance model | A December and a March year end, term, whole life and payout products, one under other comprehensive income, a coinsured term block and a product out of scope. Re-opening one entity's close re-runs its later closes and never touches the other's. |
| Dated treaties and terminal dividends | A whole life model with a terminal dividend paid on surrender only, and coinsurance with an effective and a recapture date: the split between claims and the investment component, and the held cohort's coverage units, margin and release, from the raw inputs at five closes. Treaties limited to in-force or to new business, at three closes. |
| Reconciliation tests | Every reconciliation of the test chains and of the starter's two closes adds from the opening to the closing at every level |

Not recomputed independently: reinsurance held other than the dated coinsurance case, other comprehensive income, the loss-recovery component, the stochastic mean, the payout annuity in the mixed case, the statements other than revenue, the reconciliations and the disclosures.

Last reviewed: 2026-12-25, 0.3.1.
