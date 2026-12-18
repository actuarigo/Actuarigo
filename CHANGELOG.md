# Changelog

## 0.3.0

**Upgrading from 0.2.0? Back up your model before opening it.**

Valuations no longer inherit the model’s index scenarios. Before running a close, check **Scenarios and rates → Index scenarios** on each valuation. A blank selection gives index-linked strategies that use those scenarios a flat index with **0% returns**, even if the model specifies another path. VM-20 prescribed paths and projections are unchanged.

Review expenses, commissions, reserve methods and projection dates before rerunning. The upgrade command cannot migrate all of these settings. See **Changes that move results or files** below.

The IFRS 17 release.

These calculations have not been vetted. Do not rely on them for valuation reporting.

### IFRS 17

A valuation can now be on IFRS 17, under the general model only. The premium allocation approach and the variable fee approach are not offered. These are not IFRS 17 financial statements.

- Contracts are put into cohorts by block, then by product type or the whole block, then by issue year (the legal entity's fiscal year) and by profitability at initial recognition. A cohort never spans two blocks or two legal entities.
- Each cohort is measured by its fulfillment cash flows at the current discount curve and at its locked-in curve, a risk adjustment for non-financial risk, and a contractual service margin or loss component, rolled forward from one close to the next.
- The risk adjustment is a stressed present value from five stresses (mortality up, longevity, lapses up and down, expenses up), a cost of capital, or an amount or share supplied for each product.
- Reinsurance contracts held are measured as cohorts of their own, one for each treaty, with a loss-recovery component.
- A close can take an actuals file for its period: premiums, claims, investment components, expenses, acquisition cash flows and outstanding claims. Without one, the close runs on expected amounts.
- Each close gives the insurance service result, insurance finance income or expenses, the reconciliations of paragraphs 100 and 101, and disclosures, on the Results, Cohorts and Disclosures pages.
- The starter model has an IFRS 17 valuation of the Bermuda reinsurer's three blocks, with two closes, 2025-12-31 and 2026-03-31, that are made, run and signed off from Home. Its read-me gives the steps.

The basis is described in [IFRS 17](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/ifrs17.md).

### Valuations

- Each close writes a results workbook in its folder, one tab for each exhibit on the valuation's pages, with live formulas for totals and differences. Results has Open in Excel and Show in folder. Sign-off writes the signer and the time into the workbook, and Check then fails on a workbook edited afterwards.
- Each valuation chooses its own index scenarios on Scenarios and rates, under Index scenarios.
- A product in no legal entity is outside every valuation's covered business. The close says so once, and it no longer stops sign-off.

### Expenses and commissions

- A product's expenses and commissions are lists of named items. Each item is charged per policy, per 1,000 of face, on premium, on premium up to or above target, on premiums paid to date, or on the account value, the indexed account value or the fixed account value, as the product has them.
- An item has one rate or a rate by policy year, inflation, and a first and last policy year. An expense item counts as maintenance or acquisition. A commission item is heaped or renewal, and charged back or not.
- Scale, under All expenses on the Expenses page, multiplies every expense item. It does not apply to premium tax or commissions.
- Each item has its own column in the policy detail and in the aggregate cash flows, after the existing columns. The totals are unchanged.

### Projections and products

- A product's reserve method in a projection is on its Valuation settings page, under Reserve in projections. A valuation uses its own basis's methods, whatever the product's setting is.
- Each projection's valuation date, projection years, time step and cash flow timing are its own. Pages outside a projection show no valuation date.
- The fixed earned rate of the financial statements can be a table of rates by projection year.
- A universal life or indexed universal life secondary guarantee's end, given by an in-force column, a table or Varies by rules, now gives each policy its own end. Before, the guarantee was dropped.
- A number on a named item's page (an expense or commission item, a rider, an income rider, a reinsurance treaty, a strategy) given by a table, an in-force column or Varies by rules is now saved and used in the run. Before, it was saved as blank and the default was used.
- A holdings field on the Bonds, ABS, Commercial mortgage loans or External cash flows page given by a table or Varies by rules now gives each holding its value. Before, the field was blank.
- A sensitivity that switches post-level term off now runs on an in-force file that gives the post-level term's end age.

### Reserves and valuation bases

- US statutory, deferred and indexed annuities with a lifetime income rider: an owner already eligible may start withdrawals at the valuation date, and an income stream's death benefit is the greater of the fund and the minimum cash value while the fund lasts. On the change-in-fund basis, payments past the last grid point are discounted at each deposit year's own rate.
- US statutory, deferred and indexed annuities: a mandatory maturity after the stream horizon is valued, an indexed annuity's maturity pays the maturity benefit with no surrender charge or market value adjustment, and several indexed strategies on one index each keep their own balance.
- US statutory, payout annuities: the months valued reach every guaranteed payment. A deferred income annuity under the VM-V formula with no deferred valuation rate takes the VM-V rate. Before, it was refused.
- US statutory, life products: fixes to the Model 585 and AG 38 reserves of universal life and indexed universal life, the interest-sensitive whole life reserves, the reversionary bonus reserve, and the return of premium and refund reserves where the record gives the premiums paid.
- VM-20: the collar solve takes the allocated PIMR off both sides, an elected subgroup's stochastic reserve is one pool across exclusion test groups, the month-end YRT reserve credit uses the month-end net amount at risk, and an indexed universal life policy with a secondary guarantee holds the All Other net premium reserve once both modeled reserves are excluded. A YRT treaty can be marked as having rates that are not guaranteed.
- Bermuda EBS: the scenario-based approach's solve searches below its answer for a smaller funded amount, purchases not eligible under the scenario-based approach are not made, scenarios on a Smith-Wilson curve start from the extrapolated spot rates, and an asset rules spread override changes only what it names. Two standalone blocks that count the same assets have no standalone deficit until each has its own. A lapse stress of zero switches that direction off.

### Changes that move results or files

- A valuation no longer takes index scenarios from the model. Each valuation names its own set on Scenarios and rates, under Index scenarios. Blank is a flat index with 0% returns. A close that relied on the model's index scenarios runs on a flat index until a set is chosen. VM-20's prescribed scenario sets keep their own index paths. Projections are unchanged.
- Expenses and commissions in the old layout no longer load. Each assumption file is changed once, by hand or with the one-off converter `tools/ecconvert` in the source repository. `actuarigo upgrade` does not convert them. A sensitivity that changes a list restates the whole list. An acquisition expense on the account value is now charged in policy year 1. Before, it loaded but was never charged.
- The reserve method is set on each product. Reserve method files, every `reserves:` setting and the `-reserves` option are gone, with no upgrade rule. A file that still has `reserves:` stops with a message that says where the setting is now. A US statutory valuation values legacy reserves on the product's statutory basis file, and a product with none is not valued there.
- A projection's dates are read only from its own projection file. Dates in a file it extends are not read, so they move into each projection's own file by hand. A valuation runs monthly, with cash flows mid-month, unless its files set the time step and cash flow timing.
- Each close writes its results workbook, and a signed close's record covers it.
- Stricter input checks can refuse files that loaded in 0.2.0: a fractional number where a whole number is needed, a repeated column heading in an in-force or scenario file, an empty plan, cohort or class list in a Varies by rule, one table row under two spellings, a fixed-amount premium that names a percentage basis, product names that differ only in letter case, a product named "none", payout annuity certain or temporary years above 150, and several asset holding checks.
- An unquoted number with leading zeros, such as 010, is read as decimal 10.
- A table by attained age and issue age with interpolation interpolates along attained age only and steps on issue age.
- Projection fixes move results where they apply: the indexed universal life fixed-first rebalance, a participating whole life lapse before the premium, riders given as a constant list (now attached, where before they were dropped), an endowment's critical illness residual loan, and commission first and last years given by policy.
- Financial statements: income tax is figured on reserves before any policy loan offset. A blank initial surplus is 0.
- Assets: an external asset's principal above its opening par is principal rounding, in income, with its own column. A CMBS balloon extension stops at the legal final date. A PBR spread grid rating keeps its own maturities.
- Generating scenarios writes only to unused file names. It no longer replaces an existing set.

The known limitations are listed in [Limitations](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/limitations.md).

## 0.2.0

Signed-off closes, tables to and from Excel, and fixes.

These calculations have not been vetted. Do not rely on them for valuation reporting.

### Valuations

- A close is signed off from Results, with a name that may be left blank, and re-opened to run again. Home shows a signed close as Signed off.
- Results shows a valuation's closes in a strip, oldest on the left, each with its state.
- The analysis of change from the last signed close is under Results, with the inputs each step changes. What changed lists every input that differs from the close before.
- The EBS analysis of change shows the economic change as two steps: the risk-free rate update, then the spread update.
- A close whose calculation fails ends as failed, and its run log lists the failures first.
- `actuarigo period refresh` takes the model's current files into an open close. `actuarigo period run -refresh` refreshes and runs in one step, as Run does in the app.

### Tables

- The shipped tables are inside the program, each with its name, kind and source. A table browser chooses a table from the folder, the model or the library, and the Tables view shows every table the model uses.
- Export to Excel writes every table a model uses to one workbook, one tab each. Import from Excel and Re-import read a workbook back, with a report before anything is written. A table edited in the app since its import is overwritten only when that is chosen.
- CSV files can be added to the model's tables from the Tables view.
- The command line has `table add`, `library list`, `library use` and `workbook export`, `import` and `reimport`.

### The app and runs

- The app starts at Open a model. Open the starter opens the supplied model, and recent models are listed.
- Every run records the build that made it and when. The Outputs page shows it, and a projection made by another build is out of date.
- An in-force layout can list a text field's allowed values. A record with another value is rejected.
- A sensitivity that fails while it runs fails alone. The base run and the other sensitivities keep their results.
- The horizon note also flags a line whose final 12 months hold at least 0.1% of its projected net liability cash outflow.

### Changes that move results or files

- Input keys, output columns and file names spelled the British way are now spelled the American way, for example `realized_gains` and `utilization_by_age`. There is no upgrade rule, so existing files are changed by hand.
- Fixed-width in-force layouts count characters, not bytes. A layout measured in bytes may need its starts and lengths measured again.
- A code table named in an inherited file is read beside the file that names it.
- A rate at or below −100% is refused wherever it discounts or accumulates. Before, it was floored. A run whose results hold a number that is not finite fails, naming the line, record, scenario, month and column. The EBS settings are checked against their ranges.
- US statutory fixes: Model 830 term deficiency reserves, minimums and interest rates, the VM-20 term net premium reserve's insurance floor, the legacy YRT reserve credit, the deferred and indexed annuity reserves with a market value adjustment (now at least the cash value payable), Model 585 Option B, the VM-20 alternative investment strategy, and VM-20 reserves before reinsurance.
- Bermuda EBS: a run-off with no borrowing keeps its cash funded every month and charges no borrowing interest after the liabilities run off.
- Blank inputs take their documented defaults on more products, including deferred annuity and endowment premium modes, term premium-paying periods, an interest-sensitive whole life guaranteed fund rate, and universal life premium loads with a blank target.
- Universal life, indexed universal life and interest-sensitive whole life loans accrue interest to the cash flow timing on a death, surrender or maturity.
- A mortality table whose last policy-year column is held keeps that rate past the last duration.

The known limitations are listed in [Limitations](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/limitations.md).

## 0.1.0

The first public beta.

These calculations have not been vetted. Do not rely on them for valuation reporting.

The release holds:

- Month-by-month projections of in-force contracts: fixed deferred annuities, fixed indexed annuities, payout annuities, term life, whole life, preneed, endowments, universal life with secondary guarantees, indexed universal life and interest-sensitive whole life, with riders on the life products and new business from a sales plan.
- Reinsurance: coinsurance, modified coinsurance, funds withheld and yearly renewable term.
- Reserves, cash values and financial statements.
- Two valuation bases: US statutory (the legacy methods and VM-20) and the Bermuda economic balance sheet (EBS).
- Assets: bonds, commercial mortgage loans, CMBS, CLO and ABS tranches, cash, and cash flows projected elsewhere, with investment strategies and interest rate scenarios.
- The desktop app for Windows and Mac.
- A starter model: two legal entities, one valued on US statutory reserves and one on EBS, eight blocks of business with their own asset holdings, all made up.

The known limitations are listed in [Limitations](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/limitations.md).
