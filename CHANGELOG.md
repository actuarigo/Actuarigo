# Changelog

## 0.3.1

**Upgrading from 0.3.0? Back up your model before opening it.** Then read **Results to run again**: 0.3.0 could give a wrong number without a message in the cases listed there.

The stabilization release: corrections to calculations, to what a save writes and to what a run refuses.

These calculations have not been vetted. Do not rely on them for valuation reporting.

### Results to run again

Each of these faults was in 0.3.0 and gave a wrong number with no message. 0.3.1 gives the right one, with one exception: the first IFRS 17 close made after updating keeps part of the old split of market value adjustments, as described under IFRS 17 in this section. The amounts are from test models.

Stored results and files read:

- A table a treaty reads, edited after a run. The next run reused the stored results of the run before, and Home said Up to date: 3,424.27 where 2,820.05 is right. Run again any projection made after such an edit. In the same way, Home did not mark a projection out of date after a table read by a holdings or in-force format was edited.
- A close refreshed after an edit to an asset class, a portfolio, a strategy or a segment's opening cash. It kept the old best estimate: 90,931,000 where 90,960,000 is right. Refresh and run such a close again.
- A table named in a file that another file extends, for a treaty, asset class, portfolio or strategy. It was looked for beside the extending file, and a file of the same name there was used: −2,939,063.40 where 6,247,145.90 is right. Run again any model that has two files of one name in those two places.
- An asset stress that reads a table of its own, run from the command line on a model given by a relative path. It stopped, or read a file of the same name in the stress folder's place under the asset class's folder: 8,427.58 where 8,864.52 is right. An absolute path was always right.

Reinsurance:

- A product's allowance override read from a table. It was read as no allowance: a present value of 0.00 where 804.71 is right. Where one rule of the override had a table of its own, only that rule's records lost the allowance: 45.31 or 714.10 where 759.40 is right. A missing table also ran at no allowance with no message. In a close, an IFRS 17 held contractual service margin was −8,392.69 where −12,220.99 is right, and an EBS reinsurer's best estimate was 937,537.60 where 706,142.58 is right. Run again every projection and close with an override that names a table: its ceded cash flows, reserves net of reinsurance, statements and closes. An override typed as numbers, and a treaty's own allowance from a table, were right. A table that is missing or holds a negative rate now stops the run.
- A yearly renewable term treaty whose rates are scaled by a table, for a policy that table has no row for. The policy ran at a scale of 0, so its risk was ceded for the policy fee alone. It now runs at 1. On the starter model's term product, with a scale table that has no row for any policy, the premiums ceded were 0. They now equal the result of a scale of 1.

Products:

- "Terminal bonus paid on" emptied on the page. The bonus was then paid on no exit. It is now paid on death and maturity, the blank: a present value of terminal bonuses of 253,152.12 where it was 0. The run does not say that the results of such a file moved. To pay no terminal bonus, leave its rates out. In an Every product sensitivity, the emptied box means each product's own choice: pick Default for death and maturity.
- Face growth's last year or cap, or a cash value as a share of face, given by rules, an in-force column or a table; a face schedule by policy year from a table. The setting was ignored, or a schedule's numbers were misread: death benefits of 591,014.83 where 584,174.25 is right, on a preneed test line. This applies to preneed, whole life, term and endowment. A typed number was right, and so was a schedule with one number for every year. For a schedule read from a table with 0.3, 0.4 and 0.55 in policy years 1 to 3, on two test lines:

  | Line | Total | 0.3.0 | Right |
  |---|---|---:|---:|
  | Endowment | Death benefits | 899,422.89 | 966,588.91 |
  | Endowment | Surrenders | 28,122,135.37 | 29,819,000.81 |
  | Endowment | Net cash flow | −12,185,399.35 | −13,949,430.81 |
  | Whole life with bonuses | Death benefits | 4,031,065.19 | 4,924,978.66 |
  | Whole life with bonuses | Surrenders | 2,765,547.50 | 3,356,629.83 |
  | Whole life with bonuses | Net cash flow | 1,350,772.83 | −134,222.96 |

- A guaranteed maximum charge left blank for some policies, on universal life and indexed universal life. A blank row by policy year, and a policy a maximum's table had no row for, ran at a maximum of 0, so the charge was not taken. Both now have no maximum. In 0.3.0 this happened as soon as Varies by was picked on a blank maximum, or a row of one was cleared, on a product or a sensitivity. The charges are the premium load, its parts up to and above the target, and the charge per 1,000 of face. An affected file has an empty list (`[]` or `value: []`) under `charges.guaranteed` for `premium_load_by_policy_year`, `premium_load_up_to_target_by_policy_year`, `premium_load_excess_by_policy_year` or `per_1000_face_monthly_by_policy_year`. A maximum meant to be 0 is typed as 0. An empty single maximum load beside maximums split at the target is taken as none, where it was refused.
- A policy that an input's table has no row for. It ran at 0. It now runs at the input's blank. The inputs are:
  - the terminal dividend multiple (the scale multiple). Terminal dividends are now paid to those policies, so their benefits and reserves rise. To keep them at none, add their rows to the table with 0;
  - the scale for paid-up additions by issue age and policy year (the dividend scale);
  - the level premium policy fee of post-level term (the renewable policy fee), also where a rule leaves it blank;
  - a rider's commission and expense rates (the base policy's) and its scales (1);
  - an index strategy's renewal limit (none);
  - a market value adjustment's cap and floor (none), and on a fixed indexed annuity its reference rate (the fixed account's guaranteed rate) and a market rate given as a rate (no adjustment);
  - a dynamic lapse cap (none);
  - a crediting ceiling (100%).
- A rule that takes its value from a table, inside a rider, a guarantee or a market value adjustment. The table was not read and the rule's policies ran at 0, or the run stopped. The table is now read.
- A secondary guarantee's specified premium given no value for a policy by its rules or table. The guarantee was tested against 0 and never lapsed. It is now tested against the record's own specified premium. A blank opening shadow account value, premiums paid or premiums due given by a rule ran as 0. It is now rebuilt from issue.
- A sensitivity's Scale or Add on an input whose value is blank for some policies, by a blank in-force cell or a table with no row for them, where the blank stands for a number. Those policies ran unscaled: lapses of 579.54 where 657.11 is right, on a test model whose lapse scale comes from such a table. The scale now applies to the blank's number.
- The lapse scale while a guarantee holds, left blank by a rule. Those policies ran at 0, no lapses while guaranteed. They now run at 1. A blank in-force cell also runs at 1, where it stopped the run.

US statutory:

- A model whose projection runs more than one scenario. A US statutory close added its formula reserves (the legacy reserves, the VM-20 net premium reserve and the reinsurance credit) once for each scenario in the model's run list, so each was multiplied by the number of scenarios. With scenarios 1 to 3, a whole life reserve was three times too high: 878,079.60 where 292,693.20 is right, on a test model. A VM-20 reserve set by a larger deterministic or stochastic reserve did not move. Each formula reserve is now counted once, on the first scenario of the run list. Closes on one scenario were right, and Bermuda EBS and IFRS 17 closes were not affected. A signed 0.3.0 close on several scenarios needs to be run again, before any later close that opens from it. A close that opens from an overstated one shows the correction under Model and methodology changes, with no warning, and its own reserves can be slightly off where a product holds both legacy and VM-20 business.
- A VM-20 block ceded in full through more than one treaty. Rounding could pass the stochastic exclusion test and show a reserve of 0 where 9,540.05 was right. Such a test is now not calculated, and the close cannot be signed until one of two elections is made: see [US statutory](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/us_statutory.md).
- A VM-20 reserve allocated between reserving categories, or between the blocks of an aggregation set, whose own reserves have opposite signs. A part could be far too large or too small: a block with a net premium reserve of 21,578 held 25,508,190. The allocation has new rules for reserves that nearly cancel or have the opposite sign to the whole. In a group that cedes only to yearly renewable term treaties with rates that are not guaranteed, it goes by the net premium reserves before reinsurance: in a test close a category's reserve goes from 31,519.41 to 31,537.46.
- Two exclusion test groups, or two aggregation sets, of one name. They were closed as one: 1,910,609.61 where 1,750,599.61 is right. A set given a name already in use also removed the other set from the file: 345,252.54 where 354,100.36 is right. Such names are now refused. Check the groups and sets of any valuation edited in 0.3.0.
- A block renamed on Structure. A valuation's VM-20 groups, sets, certifications and amounts kept the old name, and the next close left them out: a reserve of 16,976.30 became 21,976.57. A rename is now followed. Check the names in any valuation whose blocks were renamed in 0.3.0.
- A yearly renewable term treaty not yet in force. Its reserve credit was taken one month-end early.

IFRS 17:

- A terminal dividend paid on surrender and not at maturity is counted in claims, not in the investment component.
- A positive market value adjustment paid on a full surrender is counted in claims when the investment component is on Account value. Insurance revenue and insurance service expenses are both higher by it. The insurance service result and the liability do not change. In the first close that follows a close signed in 0.3.0, the closing estimate is on the new basis. The period's expected amounts come from the earlier close and are still on the old one, with no message. With no actuals given, the close takes the expected amounts as the actual ones, so revenue and expenses are both too low by the same amount for that one close. See [Known issues](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/known_issues.md#results-and-inputs-to-check).
- An actual investment component that no cohort expected adjusts the contractual service margin instead of counting as a claim. With several cohorts, sign-off waits until it is given by cohort.
- A coinsurance treaty that starts after a close has no coverage units, and releases no margin, before it starts.
- A dated treaty limited to new business has a held cohort at the closes after its start. Before, it had none.

What a save wrote in 0.3.0. These files hold wrong values, 0.3.1 does not repair them, and in most cases nothing points them out:

- Mistyped numbers, on any page of products, sensitivities, treaties, asset classes, strategies, statements and valuations. Text that is not a number was saved as the number it began with: 5% as 5, 1,000 as 1. Look for a rate of 1 or more where a small decimal was meant, and for an amount that is the first digits of the one meant.
- Numbers split at a comma, and blank lines, in pasted lists. A pasted column of 1,000, 2,000 and 3,000 was saved as six values, and a blank line moved every later value up one place. A rule condition typed as 1,000 was saved as the two values 1 and 000, and never applied to 1000. A pasted model point share that was not a number was saved as 0. Check pasted sales plans, model points and lists by year. A sales growth typed as 3% was saved as no growth.
- A setting replaced by an empty table. The arrow beside a table given to one part of a setting, or New table… on that part, could write an empty table over the whole setting. Check expenses and commissions ("Expense 1" at 0, "Commission 1" at 0%), income riders ("Rider 1" at 0%), a sensitivity's market value adjustment, dividend and accumulation rates that had a floor, and a current charge that reads the table made for its guaranteed maximum. In the file, look for `- {}` under `items:` or `glwb:`, `- {value: {}}` under a market value adjustment, and a rate that reads a table and has lost its `floor:`. Mortality improvement, crediting, a product's market value adjustment, dynamic lapse, index strategies, secondary guarantees, riders and a fixed deferred annuity's income rider could be replaced too. There the run stops with a message. Put the values back from an earlier copy of the file, and run again.
- A crediting spread picked from a table or a column was saved as 0. Pick it again. A sensitivity can also hold a spread of 0 nobody typed, written when a scale or spread was put back on Base: put it on Base again and save. A choice made for a rate on one product's page could also be saved on another product: check a product's spread after its renewal rate's choice was changed.
- A number read from a table by columns, beside another number edited in the same group, lost its columns, and every policy then read the table's first row. Compare the table named in the file with its headings.
- A file that extends another, given its first item of a list the base holds (products, portfolios, strategies, treaties, segments). The one item replaced the base's list: an opening ceded reserve fell from 5,094,000 to 1,018,800. Take the list out of the extending file to have the base's again.
- An index strategy renamed could take or lose another strategy's share of the premium. Check the allocation.
- Every product sensitivities. Changing one setting of a group, such as a crediting rate or a market value adjustment, set the group's other settings to their defaults on every product: a present value of death benefits of 8,013,584 where 6,054,402 is right. Such a file keeps its result. To get the right one, choose Base on the group, enter the change again and save.
- A sensitivity's input typed and then cleared, or a premium feature switched off, could switch off the whole group it is in. Change one input of the group, or put one back to Base, and save.
- A number cleared on an asset stress or on a sensitivity's financial statements showed blank and ran at the base's value. Open the page and save the field on Default.
- A cell of a valuation's table typed over and typed back kept the value typed in between. The tables are, on Bermuda EBS, the lapse cost by block, the modified ECR by legal entity and the default rates by rating; on IFRS 17, the numbers by product on Liabilities; on US statutory, the net premium reserve seed rates and the amounts by group. Compare them with their source.
- A table saved from its page after text was typed in a heading or an index lost that column or row. Compare edited tables with their source.
- A sensitivity that scaled or added to a number its product leaves out can hold a blank for it. Set it again.
- Ctrl-S pressed with the caret still in a box saved the page without what had just been typed in it.

Some pages also showed the opposite of what runs, for a yes/no choice the file leaves out. The runs were right and no result changes. Where a page was trusted, check the choice:

| Page | 0.3.0 showed | Runs as |
|---|---|---|
| Fixed deferred annuity › Market value adjustment, when the period ends | A new period starts | It does not renew |
| Interest-sensitive whole life › Market value adjustment, renewal | No | It renews |
| Income rider › Stops at the first withdrawal | No | Yes |
| Income rider › Step-ups after withdrawals start | No | Yes |
| Critical illness rider › Residual death benefit | No | Yes |

### Outputs that moved

These calculations have not been vetted. Do not rely on them for valuation reporting.

The models shipped with 0.3.0, the starter and the test models, were run on both versions. The figures are from runs of both versions made for this release. No test in the repository holds the figures of the shipped models or any figure from before a change. A test holds the figures after the change for the two repayment models at 2026-04-30.

- Projections: every shipped product gives the same result as in 0.3.0. 3,956 output files are identical, the 50 independent check scripts pass on both versions, and no golden file changed.
- First closes: 16 valuations were closed once on both versions. 14 are identical in all 9,229 result files and in every workbook. Two things move, one in each of the other two:

| Close | What moves | Why |
|---|---|---|
| The starter's IFRS 17 close at 2025-12-31 (unvetted), the multi-year guaranteed annuity's block, cohorts 2023, 2024 and 2025 | The best estimate cash flows' split between claims and the investment component. Their total is the same in every month. No balance or statement figure moves by more than one part in a trillion | A positive market value adjustment paid on a full surrender is a claim, not part of the investment component |
| A US statutory VM-20 close (unvetted) still waiting for its scenarios or market data | VM-20 by group, on Results and in the workbook, shows a dash for the entity's total net premium reserve. 0.3.0 showed the sum of the groups, 2,026,842.08 on the test model. No reserve, balance or result file changes | Not intended. It is on the [known issues page](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/known_issues.md#closes) with a way around, and is being addressed in 0.4.0 |

Present values in the starter's current best estimate at 2025-12-31. Claims rise by what the investment component falls, and cohorts 2019 to 2022 do not move:

| Cohort | Claims, 0.3.0 | Claims, 0.3.1 | Investment component, 0.3.0 | Investment component, 0.3.1 |
|---|---:|---:|---:|---:|
| 2023 | 5,823.02 | 13,686.56 | 11,237,490.37 | 11,229,626.83 |
| 2024 | 10,950.86 | 15,849.17 | 10,426,059.66 | 10,421,161.35 |
| 2025, onerous | 11,014.46 | 12,520.58 | 7,551,304.47 | 7,549,798.34 |

The starter's second IFRS 17 close, at 2026-03-31, is not among the 16. It moves for the same reason, in the same block. The insurance service result, 2,874.74 for the block, every liability and the contractual service margin do not change:

| Where | Figure | 0.3.0 | 0.3.1 |
|---|---|---:|---:|
| The block | Insurance revenue | 104,617.59 | 106,593.38 |
| | Insurance service expenses | 101,742.85 | 103,718.64 |
| Cohort 2023 | Insurance revenue | 10,339.95 | 11,507.94 |
| | Insurance service expenses | 12,961.17 | 14,129.17 |
| Cohort 2024 | Insurance revenue | 10,151.18 | 10,963.64 |
| | Insurance service expenses | 12,372.04 | 13,184.49 |
| Cohort 2025, onerous | Loss component | 359,693.50 | 359,365.08 |
| | Loss component allocated | 4,099.12 | 4,427.55 |
| Disclosures, the legal entity | Insurance revenue | 2,398,070.56 | 2,400,046.35 |

The 0.3.1 column follows a December close also made in 0.3.1. After a December close signed in 0.3.0, the first close shows the known issue described under IFRS 17 in the section before this one.

In the reconciliation, 39 cells carry the same movements between claims and the investment component. The starter's March in-force files were generated again for 0.3.1, and that moves no figure in any output table. In the analysis of change's expected step, 108 values differ in their last digits, by at most 1.2 × 10⁻⁷ on 700,298,888. This is rounding, from an earlier change to the close's rolled records.

The starter's Bermuda EBS and US statutory valuations have no close at 2026-03-31 to compare. Neither version can make one, because some of the starter's holdings mature by then.

A second change to IFRS 17 shows on two test models that 0.3.0 did not ship. An investment component that was paid and that no cohort had forecast now adjusts the contractual service margin, or the loss component. It was counted as a claim. The first closes are equal. These are the figures just before and just after the change:

| Test model and close | Figure | Before | After |
|---|---|---:|---:|
| Whole life, 2026-04-30 | Insurance service expenses | 33,453.07 | 31,453.07 |
| | Contractual service margin | 1,672,661.48 | 1,670,958.40 |
| | Insurance revenue | 323,736.95 | 323,440.03 |
| | Liability | 234,828.99 | 233,125.91 |
| Universal life, 2026-04-30 | Loss component. The statement does not change | 92,042.49 | 93,042.49 |
| Universal life, 2026-07-31 | Insurance revenue | 259.96 | −135.11 |
| | Insurance service expenses. The liability does not change | −6,891.82 | −7,286.89 |

July figures are from the shipped files as they stand, without the changes the repository's test makes before its third close.

A recalculation of the whole life model outside the program agrees in 111 of 111 comparisons on 0.3.1, and in 106 of 111 before the change. The universal life model's July quarter opens with a loss component larger than the liability, and its insurance revenue is negative. This is an open point, described under the [limits of IFRS 17](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/ifrs17.md#12-what-it-does-not-do). These calculations have not been vetted. Do not rely on them for valuation reporting.

These results do not mean that nothing changes for other models. Results change where a model has something the shipped examples do not. The table has faults from Results to run again. It also has three cases that stopped or left open lines in 0.3.0, a blank Grade-in period, an exclusion test group of whole blocks and a rate scale left out, and one that now stops: a blank inside a list, which 0.3.0 read as 0 with no message. Each row was run on both versions, on a test model with one edit. These are different test models from the examples in Results to run again, so figures for the same fault differ. The amounts are totals over 30 years, or the close's figure. The US statutory, EBS and IFRS 17 rows are unvetted.

| Your results change if your model has | On a test model | 0.3.0 | 0.3.1 |
|---|---|---:|---:|
| A US statutory close, on a projection that runs scenarios 1 to 3 | Whole life reserve | 878,079.60 | 292,693.20 |
| | Universal life with secondary guarantees, reserve | 4,296,430.87 | 1,750,599.61 |
| US statutory, a dated yearly renewable term treaty that starts the month after the close | Term reserve | 164,339.41 | 165,743.26 |
| US statutory VM-20, a block ceded in full through several treaties | Whole life VM-20 reserve | 0.00, open for sign-off | Not calculated, two open lines |
| US statutory VM-20, two exclusion test groups of one name | The close | One group, two open lines | Refused, naming the group |
| US statutory VM-20, an exclusion test group of whole blocks | The close, on the same reserves | Two open lines | None open |
| Bermuda EBS, a blank Grade-in period | The close | Stopped | Runs, at one month |
| A treaty's allowance override read from a table | Net cash flow after reinsurance | −3,312,034.45 | −2,296,177.01 |
| A yearly renewable term rate scale from a table with no row for a policy | Premiums ceded | 0.00 | 11,952,552.50 |
| A yearly renewable term rate scale left out | The run | Stopped | Runs, at 1 |
| A terminal dividend multiple from a table with no row for a policy | Terminal dividends | 0.00 | 126,931.32 |
| A terminal bonus with Terminal bonus paid on emptied | Terminal bonuses | 0.00 | 646,712.93 |
| A universal life maximum premium load given as an empty list | Premium loads | 0.00 | 436,314.29 |
| A post-level term policy fee with a rule left blank | Net cash flow | 1,464,793.72 | 1,098,778.13 |
| An endowment's face schedule from a table | Death benefits | 928,925.15 | 1,010,660.36 |
| Preneed face growth whose last year is given by rules | Death benefits | 54,126.53 | 43,952.30 |
| A sensitivity that scales lapse over a table with no row for some policies | Lapses | 579.54 | 657.11 |
| A blank inside a list of numbers | The run | Read as 0 | Stops, naming the place |

Other faults under Results to run again were not part of these runs.

### Changes you will notice

Sensitivities:

- A sensitivity for one product follows the product. A row, or a field of a named item (an expense, commission, rider, index strategy, secondary guarantee or income rider), left on Base takes the product's value when the run loads. Before, changing one row or item copied the rest.
- A number typed in a sensitivity keeps the setting that gives it its meaning, such as what a commission is charged on, whatever the product does later.
- Every product: changing one setting of a group leaves the others as each product has them. The page shows those as "each product's own", on Base. Default stays where the default is what runs: a group saved as rules by an earlier version, and the scale and spread beside a tenor or an earned rate typed there. No file or result changes with the wording. Cash values, the face over time and the limited death benefit are still replaced whole. Over a product that gives the group by rules, one setting alone is refused or stops the run, with the settings still to give.
- Every product: Scale and Add apply to the products that give the input a value, by-year schedules included. The others run as the base and are named. Before, one product without a value stopped the run.
- Scale and Add reach a policy whose value is blank where the blank stands for a number, and leave alone a blank that means none. In 0.3.0 a blank in-force cell ran unscaled: a blank lapse scale under × 1.1 ran at 1, and now runs at 1.1.
- Scale and Add are offered only where the product, or at least one product, gives the input a value or the blank is a number.
- On a product or a sensitivity of a product, an input with Varies by whose Any other is on Default, or with policies no row matches, is saved with a last rule at the default. The run stopped at the first such policy.
- A sensitivity's part of a loan rate put on Default runs at its blank. In 0.3.0 the product's part came back in the run. To find one, open the sensitivity's Loans page, which shows the part the file runs, pick Default again and save.
- Turning dividends on over a product that has them saves only what the sensitivity changes, and keeps the product's method.
- Default on a lifetime income rider's share taking income by policy year is saved as no withdrawals started. It wrote an empty schedule that stopped the run. A file that holds one is mended by its next save.
- Picking Base for the last changed row marks the page as changed, so leaving asks.
- The fields of an index strategy and of a fixed account offer Base on one product's sensitivity, as the items of the other lists do. The new premium allocation does not.
- Before Base takes back an input, the page names every input that goes back with it, whichever of them it is picked on. A choice asks too.
- A list by policy year with Varies by has a row for each value. Each row's link opens the table page on that row's own list, and a row of one year has By policy year in its menu.
- A crediting change, a mortality improvement and any other group changed on every product has a Base that takes the whole change back.
- A saved row that read a scaled table keeps the scale, and how the table is read past its last row, when another row is edited. In 0.3.0 the scale was lost for those rows with no message.
- A Scale or Add on a blank shock lapse per jump ratio or shock lapse maximum beside a table by jump ratio stops the run. It was applied to 0.

Reinsurance:

- A projection dated after a treaty's effective date runs with the treaty in force. One dated on or after its recapture date runs with no cover. Closes do the same. Before, both were refused.
- A dated treaty limited to in-force or to new business takes each policy by its issue date against the effective date.
- The check on treaties' shares made before a run adds them on one policy at a time and compares them month by month. Yearly renewable term treaties that never cede the same policy in the same month are no longer refused together. Coinsurance and modified coinsurance treaties pass this check too, but the projection still adds all their shares on a policy whatever their dates or business: where those add to more than 1, the run stops. A share that cannot be read counts as nothing in this check, where it counted as 100%. No projected number changes. The note over the treaties names the policy each layer is drawn for.
- A recapture fee with no recapture year or date is kept and not used. The treaty's page and the run log say so. Before, the file was refused, and the page left the fee out of the file. Takes effect › Always says that a ceding commission will not be saved.
- A treaty's tables are looked for beside the file that names them. An allowance override's table is beside the projection file.

Assets:

- A stress of one portfolio and a strategy variant keep the rows they change, and the other rows follow the portfolio's asset classes or the strategy.
- A rule with no value is the input's own blank: 0.01 for the call threshold, and the portfolio's figure for the investment expense and default rate of what a strategy buys. Each ran at 0. A blank share, months or refinance term of a balloon extension no longer stops the run: no extension, or the loan's original term.
- A prepayment with a blank rate is held to maturity, and a blank call threshold is 0.01. Both were refused.
- Date fields of holdings take a value, rules or a table. A bond principal schedule can be added from Holdings › Add, and joins the portfolio's first bond or Schedule BA class.
- The rates of what a strategy buys vary by the bond's fields (rating, kind, sector, portfolio, statement schedule), and no longer offer a policy's.
- Switching a strategy sensitivity to Hold to maturity removes the settings that kind does not take: shares, targets, buckets, the shortfall rules, trade sizes, and the file and costs of what it buys. Its spreads, trading costs, cash and borrowing settings stay.
- VM-20 benchmark spreads can be switched back to spreads by rating and years to maturity. After a save, the spread tables and the months to grade are entered again.
- A default or downgrade cost table named on a valuation can be put back on Default.
- A number cleared on a stress or on a sensitivity's financial statements is blank in the file and the run. A cleared earned rate is saved as 0. A multiplier by projection year that is cleared runs at 1.

Products:

- A blank loan rate runs at 0%. Before, a policy with a loan and no rate was refused.
- A policy with no premium mode from a rule or table keeps its record's own mode, and one with no row in the rated ages' tables keeps the full rating. Both stopped the run. With Skip bad records on, records with no premium mode were rejected. They are now projected, so the totals of such a run change.
- An improvement table with no row for a policy's number of years or last year is no limit. A yearly renewable term treaty whose rates give no scale runs at 1. Both were refused or stopped the run.
- The present value test with a blank maturity runs at the deemed maturity. A maturity typed as 0 is still refused.
- Partial withdrawals, a shock lapse at an anniversary and an endowment's survival benefits stay on when switched on with nothing typed. They are saved as a share of 0, and the run gives the numbers it gives with them off. Riders, secondary guarantees and a market value adjustment also save with nothing typed, and run as none.
- A survival benefit of 0% is none, and no longer stops a run at or past the end of the term or on a nonforfeiture basis.
- These were refused with a message that was not true, and now run: a cash value as a share of face, or an interest-sensitive whole life guarantee period, from a table or a column with no default; an index strategy's fixed growth rate from rules, a table or a column; a premium as a share of face from a column with no default.
- Improves by, From base year, a dynamic lapse's sensitivity, minimum and maximum, a crediting rate, and the interest-sensitive whole life market rate can be put on Default and run at the blank. A dynamic lapse's Defaults are 0, 0 and no limit. The page offered 0.5 and 3 for the minimum and the maximum, which a blank never was.
- Default on a rider's rate per 1,000 takes its premium mode with it. Default on a yearly renewable term treaty's rates, and on the rate a standard loan's collateral earns, is no longer offered: both are needed.
- Default on the deterioration multiples of post-level term is saved as 1 in every post-level year.
- A rider rate chosen by an in-force code is saved as one rule for each code. The form 0.3.0 wrote did not load. Choose the column again on the rider's page to rewrite it. The same holds for the minimum premium table of a secondary guarantee on universal life and indexed universal life.
- A bonus's cash value table takes a table file only. The page no longer offers a value. A number is also refused at the field, and the file kept, for a mortality improvement scale and a lifetime income rider's withdrawal table.
- On indexed universal life, a value outside its range is refused at the field. Before, it was written.
- An interest-sensitive whole life policy whose loan is above its fund, and not above its total cash value, is no longer refused when its in-force file is rolled forward.

Closes:

- `period run -refresh` calculates a block again after an edit to its asset class, portfolio, strategy or opening cash.
- When a close runs again, each calculation runs once. A rerun of an unchanged Bermuda EBS close takes about half a second longer.
- The order of rows in a close's `inputs.csv` changes for some closes. To check an old signed close, run Check (`period verify`) in the version that signed it.
- US statutory: a close can be signed when an exclusion test group of whole blocks passes the stochastic exclusion test, is certified under it or is in a valuation that does not run it. A group can hold a category that spans two blocks and only some products of one. In 0.3.0, a valuation with such a group was left with open lines and could not be signed. The reserves it calculated are the same now, and the open lines are gone. A line VM-20 cannot value is left out of its group instead of failing the run.
- US statutory: Results shades none of the three reserves for a group of several categories, which is tested category by category. The shaded one could be wrong. No reserve changes.
- The list of what a close's sign-off waits for no longer changes while the close runs. A reason could be replaced by another and not said.
- US statutory: A line that credits the asset portfolio's earned rate leaves its own block not valued and says so, where it stopped every VM-20 block.
- Bermuda EBS: a blank Grade-in period is one month. A close no longer fails where a solve reads the starting assets on its own and either the strategy also trades at the valuation date, or the opening cash is negative and no borrowing is allowed. Such solves are a run-off solve with a tolerance above one cent, and a modeled reserve from a stated amount of starting assets.
- A US statutory valuation's file can elect an entity for asset adequacy, off by default. `us_stat.asset_adequacy` chooses the scenario sets, the pools of blocks, their aggregates and the detail for each entity. `at_close.<date>.asset_adequacy.<entity>` names the CSV files of a close: ledger, releases, assignments, events, runoff and terminal adjustments, each by a path relative to the file that names it. A close keeps the plan and the files and calculates nothing from them. On another basis the election is an error. These calculations have not been vetted. Do not rely on them for valuation reporting.
- The scenario generator `ny7` makes the seven interest rate paths of New York Regulation 126 from its supplied definition: monthly parallel shifts of the quoted rates with no floor, and jumps from month 1. A model's own definition still takes precedence. The paths are unvetted and do not stress equity volatility.
- A close reads holdings given through the built-in columns.
- A model whose treaty, deal or asset class reads a table can be closed. Before, making the close stopped because the table was not found. A copy of an asset or treaty file made on a page into another folder keeps reading its tables.
- Structure warns before a save that renames or removes a block or entity, or puts a product in another block, where a valuation has a signed close. A product ended or removed is not warned of. Renaming or removing an entity, a product or a portfolio is followed through the files that name it. Before, a removed product or portfolio stayed in the blocks and segments and the model no longer loaded, and a removed or renamed entity stayed in the initial surplus and the next run was refused. Two names swapped in one save could lose one side's valuation settings.

Saves:

- Text that is not a number stays in its box, and Save is refused until it is corrected. A whole-number box refuses 12.5, which was saved as 12.
- A save that would leave a rule with no value where the file needs one, or would stop a file that loads from loading, is refused and the file is kept.
- A choice made beside a table or column that is still being read is kept, and the page says when a pick was not used. A page left while loading no longer draws over the next one, which could lose what had been typed there.
- A switch turned on and off again before saving leaves the file as it was. Turning a feature off, or changing a method, removes the settings the file could not load with.
- The arrow beside a table opens that part's own table. Where an input varies by rules, it opens that rule's.
- A table page takes a block pasted from a spreadsheet, keeps the header lines its file had, and puts a table back when the save is refused. To repair a table 0.3.0 gave wrong units, delete its `# units:` line.
- "Paste a column" uses a column pasted with Ctrl-V. It was shown and not used.
- The last rule of a varied field can be removed, and the field goes back to Default. A cash or borrowing rate can be cleared back to blank.
- An item cannot be added to a list the file takes from the file it extends. The page links to that file.
- A save changes the text of what was changed and nothing else: number formats, comments, order and layout stay. A comment beside or above a rule stays with its rule when the rule is edited.
- On a table's page, the first row added to an empty list takes its first policy year or age. Before, the row had no year, and the save left it out, as the page said.
- On a table's page, an index moved from the rows to the columns, or back, keeps every value with its index. Before, only the first value was kept.
- A save is refused, and the file kept, for text that is not a number, a fraction where a whole number is needed, a name already in use, a value outside its range inside a list item, and a table that would stop its product from loading.
- A number in a list is written without commas. A comma separates two values only with a space after it.
- Ctrl-S saves the box the caret is in, and leaving a page with an edit still in a box asks first.
- A YAML file with Windows line endings or a byte-order mark loads. Both were refused with a message about something else. `actuarigo upgrade` keeps the line endings.
- A table picked outside the model's folder is copied into the model's tables folder.
- Setting up New sales or the starter portfolio again, where the earlier files are still in the folder, asks whether to use them.

### Files from 0.3.0

`actuarigo upgrade` has no rule for this release. There is nothing for it to convert.

| Files from 0.3.0 | In 0.3.1 |
|---|---|
| Model files not listed below | Load unchanged |
| A sensitivity with whole copies of a product's lists or rules | Loads and runs to the same results. The first save that edits such a list writes that list as changes only. Comments inside it are lost. |
| An Every product file saved from the page | Loads and runs to the same results, except a loan or dividend rate saved as separate parts (a tenor, a floor), which can stop or give other figures over a product that gives that rate by rules, in one rule or from an in-force column. The run names the product. Choose Base on the rate and enter it again. |
| An Every product file written by hand that gives part of a group as a map | Can stop, run as the base with the product named, or give other figures. Choose Base on the group in the page and enter the change again, or give the group as a one-rule list, which replaces each product's whole group. |
| A table path saved with a backslash on Windows (`sub\t.csv`) | Read on a Mac too. A full path (`C:\models\a\t.csv`) runs while the model stays where it is. Before moving the model, search its files for `from_table:` with a drive letter, and pick the table again with Choose a file…. |
| A table path cut short, where the table was in a folder whose name begins with the model folder's name | Not repaired. The run cannot find the file, or reads another of that name. Pick the table again, or write the path by hand. A cut path begins with the end of the folder's name: `2/t.csv` for a table in `config2`, `_old/t.csv` for `config_old`. |

These files are refused in 0.3.1:

| What the file holds | How to put it right |
|---|---|
| A blank inside a list of numbers (it was read as 0) | Type the number at the place the message names, or 0 to keep the results. New sales opens on such a plan and shows the blank month to fill. |
| A fraction in a whole-number input of a list item (2.5 ran as 2), or a value outside its range in a rule or table row | Correct the value the message names |
| A face schedule by policy year from a column or table, on a record whose own face growth is not 0 | Set the record's growth to 0, or take the schedule out |
| New loans by policy year read from an in-force column (they had no effect) | Take the setting out |
| Survival benefits given as a table (they were not paid) | Type the payments |
| Two exclusion test groups or aggregation sets of one name, amounts given twice for a group, or two shock sets whose names share result files | Open the valuation's page and save it, or give one another name |
| A list of operators on one input in a sensitivity | Give one operator, and extend one file from another to combine two |
| A treaty whose recapture date is on or before its effective date | Correct the dates |

An Every product file that gives a loan rate, a dividend accumulation rate or a dividend interest rate as a map runs differently in these cases:

| The file gives | Over a product that gives | 0.3.0 | 0.3.1 |
|---|---|---|---|
| A tenor, scale and spread with no floor | The rate by rules | Replaced the rules | Stops |
| A rate, with or without other parts | The rate whole from an in-force column | Stopped | Runs at the file's rate |
| A floor alone | One rate | A rate of 0 with that floor | The product's rate with that floor |
| A fixed rate, 0 included | One rule from the scenarios | The file's rate | Stops |
| A tenor with no scale or spread | One rule from the scenarios | No spread | Keeps the product's spread, so it can change nothing, and no message says so |
| A spread alone | One rule from the scenarios | Stopped | Added to the product's rate |
| An improvement rate, or a scale | The other of the two, as one rule | Replaced the rule | Stops |

An improvement, a dynamic lapse or a market value adjustment without all its settings, over a product that has none, is left out and named. A fixed indexed annuity's adjustment typed without a reference rate ran in 0.3.0 and is now left out.

In a sensitivity file written by hand:

- `{sex: male, from_base: true}` gives those records the product's own rules. `{from_base: true}`, last in the list, gives them to every record no earlier rule takes. It is read only in a file that extends another, not in a file for every product, and no in-force attribute can have that name.
- `change_by_name` under a list (`expenses.items`, `commissions.items`, `riders`, `strategies`, `secondary_guarantees`, `glwb`) gives an item's name and only the fields changed. `~` puts a field on its blank. `replace_by_name` replaces a whole item. Both are errors when the name is missing or matches twice, and `change_by_name` is an error in a file for every product.
- An asset class, portfolio or strategy file over a base takes `from_base: true` too, and one of its rules may read a table: `{rating: BBB, from_table: rates.csv}`.
- `{value: {...}}` as a one-rule list replaces each product's whole group.

0.3.0 cannot open a sensitivity, stress or strategy variant saved in 0.3.1 with items or rows left on Base, or a table that 0.3.1 saved with its index across the columns.

### Known issues

The issues open in this release, with a way around each where there is one, are in [Known issues](https://github.com/actuarigo/actuarigo/blob/main/docs/actuarial/known_issues.md). Those marked 0.4.0 are being addressed in that release. Before the first IFRS 17 close made after updating, read its rows marked IFRS 17 and its IFRS 17 section: in that close the period's expected amounts still count a positive market value adjustment on surrender in the investment component. The page also has three issues an independent recalculation found on interest-sensitive whole life and indexed products: the investment component at death, the expected position where a declared rate renews between closes, and an index scenario file named for the first time at a later close.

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
