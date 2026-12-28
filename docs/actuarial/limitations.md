# Limitations

This page covers limits shared across products and valuations, inputs the model refuses, what the independent checks do not cover and open findings. Under Limitations by page, follow the links to each product or valuation basis for its own limits. See [Known issues](known_issues.md) for the known issues and their workarounds.

## The whole model

- These calculations have not been vetted. Do not rely on them for valuation reporting. Cash flows are projected and valued on projection bases, the US statutory bases, the Bermuda EBS bases and the IFRS 17 basis. Every US statutory, EBS and IFRS 17 basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation.
- The minimum cash values of the US standard nonforfeiture basis are unvetted in the same sense.
- These are unvetted in the same sense, in a projection as in a valuation: the Model 805 minimum cash value of a fixed deferred or fixed indexed annuity; the VM-20 asset assumptions (the default costs, the spreads and the conversion of ratings to VM-20 credit ratings); VM-20 prudent-estimate mortality; the VM-20 net premium reserve's shock lapse table; the BMA scenario-based approach's scenario definition; and the Smith-Wilson extrapolation of a curve past its last given term.
- A run has one currency. Amounts are never converted, and there are no exchange rate scenarios.
- Separate account products are not covered: no variable annuities, variable universal life or unit-linked contracts.
- There are no tests of tax qualification. Premiums are not tested against guideline premium or seven-pay limits, and no contract is classed as a modified endowment. Premiums above those limits are projected as paid. A blank universal life Corridor is no corridor: on a heavily funded policy the death benefit, the net amount at risk, the cost of insurance and the death claims are then lower than with a corridor.
- Deaths, surrenders and other exits are expected numbers of contracts, fractional, never simulated. Each interest rate scenario is one deterministic path. A stochastic result is a set of scenario runs.
- Issue dates move to the first of their month, so policy years and anniversaries start on the first of a month, up to a month before the real dates. Anniversary events (surrender charge steps, premium changes, dividends, the end of a select period or a level term) happen up to a month early. The effect is small on level business and larger at a step such as the end of a level term.
- A liability rate read from an interest rate scenario (a credited rate, or the market rate of a market value adjustment or of dynamic lapse) is read at a tenor the scenario file holds, as given. A tenor the file does not hold is an error, not interpolated from the tenors around it.
- Cash flows after the projection horizon are not projected. Contracts still in force at the horizon either stay in force, with nothing after it counted, or, with the horizon setting on the product page, are paid their account value or cash value at the end of the last month. A payout annuity is paid nothing at the horizon: its payments after it are left out. Staying in force understates a present value of liability cash flows, or a reserve built on them, for long-tailed business. A longer horizon avoids it. A note is shown if at least 1% of opening contracts plus new issues are still in force at the horizon.
- An AIRG scenario generated from a seed does not reproduce the same-numbered scenario in the regulator's workbook. The workbook's scenario output can be loaded when those exact paths are needed.

## What a run refuses, and what follows

Inputs are checked for form and range, not for plausibility. Rates are decimals (0.05 is 5%) and shares lie between 0 and 1. Lapse rates are not compared with experience.

Choosing a different in-force or holdings file keeps its format. A missing column alone does not stop the run. If a column named in the format is missing, the app looks for a single unused column with the input's own name. If it finds none, it uses the format's value for a blank, or reads a blank if no value is set. An attribute the format declares follows the same rule. Check the run log after switching files to see what each affected input used. A missing column in a sales plan's cells file still stops the run.

These blanks on an in-force record do not refuse it. A blank sex is male, a blank issue age is 0, a blank issue date is 1 January 2000, a blank face is 0 and a blank number of policies is 1. The run log counts the records that took each. An issue age of 0 outside a table's ages is refused like any other.

| When | What is refused | What follows |
|---|---|---|
| Save, on a page | A value outside its allowed range, such as a negative mortality scale or a cost of capital rate above 1. Text that is not a number, including 1,000 and 5%. A fraction where a whole number is needed. | Not saved. The message is at the field, and the file stays as it was. Some ranges are checked only when a run reads the file, which then stops as in the next row. |
| A run reads a file | A file that cannot be found or read, or one that holds something the program does not understand or a value outside its range | The run stops, naming the file |
| A run reads a file | A rate at or below −1, wherever it is used to discount or accumulate | The run stops, naming the rate |
| A run reads a file | A blank inside a list of numbers. A list left blank as a whole and an empty list keep their meanings. | The run stops, naming the input and the place in the list |
| A run reads a file | A fraction where a whole number is needed, or a value outside its range, in an item of a list: a rider, commission, expense, index strategy, secondary guarantee or treaty. A value given by rules or a table is checked on every row, used or not. | The run stops, naming the input, the value and its place |
| A run reads a file | A file not saved as UTF-8 text | The run stops, naming the file. A UTF-8 file with a byte-order mark is read, and so is one with Windows line endings. Adding or removing the mark alone marks the results as out of date. |
| A run reads a sensitivity, or a file that extends another | A list of scale and addition operators on one input | The run stops, naming the input |
| A run reads the model's products | Two product names that differ only in letter case, or a product named as the run names its own results: ALL, none, or scenario_ and a number, in any letter case | The run stops, naming the product. On the command line, `-lines none` runs no product. |
| A run reads a product's treaties | On universal life, indexed universal life and interest-sensitive whole life, a yearly renewable term treaty with no net amount at risk basis. On any product, yearly renewable term treaties with different bases, or one on the whole net amount at risk beside coinsurance or modified coinsurance: it must apply to what those treaties leave. | The run stops, naming the product and the treaties |
| A run reads a product's treaties | Treaties whose shares of one layer of the net amount at risk add up to more than 1 in a month in which they cede the same policy. Where a share is read from the in-force file, shares are added one policy at a time. Shares given by rules count at their largest. A share that cannot be read adds nothing to the check, and the run names its record. A line of new sales alone is checked on its sales plan, with each cell issued in the months the plan sells it. Shares of coinsurance and modified coinsurance count on the whole net amount at risk. The month-by-month comparison lets yearly renewable term treaties follow one another. Coinsurance and modified coinsurance shares on a policy may not add to more than 1 even where the treaties never share a month. | The run stops, naming the product, the layer and the treaties |
| Before a projection run, or as it runs | Monthly detail or groups of policies that need more than about 4 GB of memory at once | The run stops and says what to reduce, such as the number of policies with monthly detail |
| Before any record of a projection run is projected | A rate built from the interest rate scenarios, a scenario rate times a multiplier plus a spread, at or below −1 in any month of any scenario the run projects | The run stops, listing every rate and scenario that fails. Nothing is projected. |
| A record is read | A value of an attribute that is not in the attribute's list of allowed values, where the in-force layout gives one | The record is refused like any record that does not load: skipped and listed in the rejected records file with Skip bad records on, else the run stops at it. A blank is not checked. |
| A result is written | A value that is not a finite number | The run stops, naming the line, the record, the first month and the column. It names the scenario for a scenario run. No file with the value is written. |
| A close runs | A calculation that fails, or that needs one that failed | The close ends failed, with the number of failed calculations and the first failure. A blank input leaves the results that need it not calculated, and the close says which input is blank. |

A rate just above −1 runs. If what it builds overflows, the result is not a finite number and the run stops. In a close, and in each sensitivity, a built rate at or below −1 is refused when its line is set up, naming the first scenario and month that fail. A credited rate taken from the asset portfolio's earned rate exists only once the projection runs, so it is checked where it is used, before the floor.

A sensitivity that fails while it runs fails alone. The base run and the other sensitivities keep their results. The failed sensitivity has no rows in the summary. If a result file cannot be replaced on a rerun, the earlier copy stays in place. The run still ends failed, naming each failed sensitivity with the first line of its error. A sensitivity whose file does not load stops the run before the base run.

### What a page accepts and saves

Text that is not a number stays in its box, marked, and Save is refused from any section of the page until it is corrected. The page counts as changed. If the box is no longer drawn, the page says once that the text was dropped, and the next Save goes on.

| Typed | What happens |
|---|---|
| A number | Digits, a sign, a decimal point and an exponent. 1,000, 5% and 0x10 are refused. A rate is a decimal, 0.05. |
| A list of numbers | Values are separated by a space, a new line, a semicolon, or a comma with a space or the line's end after it. 0.1,0.2 with no space is refused, and the message says how to type one number and how to type two. |
| A pasted column in Sales by year | A blank line keeps its place, and that year sells nothing. In other lists a blank among the values is refused, with its place. Blank lines at the end are ignored. |
| A field of the in-force file that holds a list | Its entries are separated by a vertical bar or a comma. A space alone, or a comma inside a number, is refused. It takes a default, one value or a column, not a table or rules. |
| A condition on a number in a rule | One number, several numbers separated by a comma and a space, or a lowest and a highest, not both. An issue age is a whole number. |
| A month left blank in the shares of a year's sales | 0 |
| The factor of a number in a file format, cleared | 1 |
| A yearly mortality improvement rate | Between −1 and 1 |

Save is refused, and every file stays as it was, in these cases besides a value outside its range:

- A rule with no value where the file needs one, such as the last rule of a scheduled premium, or a rider's mortality. The message names the rule.
- Removing the last rule or the last item, where the file cannot load without it.
- A name already in use, wherever items are kept by name: exclusion test groups and aggregation sets, index strategies, a strategy's bonds and buckets, ratings, and the attributes of a file format.
- One table given for a setting that has several parts, or for a setting that takes none.
- A survival benefit, a shock lapse by jump ratio or surrenders by moneyness with points out of order, or a shock lapse outside 0 to 1.
- A change by policy year or age that the list cannot hold, such as policy year 1.5.
- A limited death benefit's Through month that is 0, not a whole number, or blank above the last row.
- An item added to a list that the file takes from the file it extends: products, asset portfolios, reinvestment strategies, treaties, segments, blocks and entities. The page links to the file that holds the list. A list of the file's own is typed in it with a text editor.

Three cleared inputs are saved instead of refused. A survival benefit whose year or share is cleared is left out of the file, and the page says so. A scheduled premium's share cleared saves as Default, and the product lists what it still needs. A column break of a fixed-width file that is not a whole number is marked and not used.

A save is refused for a wrong value it sets, not for one the file already held, which is listed. A save changes the text of what was changed and nothing else. A saved file that is a link is written through, and the link is kept. A save of an assumptions file that other products read names them. A file edited while a run reads it makes that run out of date. A value picked from a table or a column that is still being read when a choice beside it changes is not used, and the page says so. A column that the in-force format is changed to read, for a loan rate or a current credited rate, replaces the choice made since, and the page says that too.

When New sales, its model points or the starter portfolio is set up again while the earlier files are still in the folder, the page asks whether to use those files or to save under another name. The starter's files are offered only when they are the starter's own and no portfolio reads them.

New sales copied from the in-force mix take each point's payment mode, paying years and other fields from policies that hold them together. The premium is the group's average annual premium. A new sale reads the interest rate scenarios from its issue month on, for its loan rate too.

## Sensitivities

### A sensitivity of one product

A field, a row of a field that varies by rules, or a field of a named item left on Base takes the product's value when the run loads: its value, rules, table or column, and its blank where the product leaves it blank. The run stops wherever the product's own would. A changed row shows as Value, even while the product happens to match it, and Base links it again. Where a file for every product also changes the input, a row left on Base takes that change. Where a changed row and the product's rule write one number of an attribute two ways, 3 and 3.0, the file does not load, and the message says to write it as the product does. Plan and cohort codes are compared as text, so 01 is not 1.

The items of these lists follow the product by name, never by place: expenses, commissions, riders, index strategies, secondary guarantees and lifetime income riders. An item renamed on the product's page is renamed in the sensitivities of the run. One removed there drops their change to it, and the save says so. An item renamed or removed outside the app stops the run, which names it. The sensitivity's page then offers another item for the change, or to drop it.

A changed number keeps the settings that say what it is, as they were when it was typed. Base on the number releases them, after the page names every input that goes back with it. A change to one of those settings keeps the numbers it gives a meaning to.

| Number | Held with |
|---|---|
| Commission rates | What they are charged on, and the first policy year of rates by year |
| Expense rates | What they are charged on, whether they count as acquisition or maintenance, and the first policy year of rates by year |
| A rider's claim rates and costs | The rider's kind. A claim cost also with what it is per, and a term rider's mortality with the life covered. |
| An index strategy's rates | Its method. Those given per term with the term, a spread with the order of spread and participation, and a renewal's limits with what it solves for. |
| A secondary guarantee's numbers | Its kind. Its cost of insurance table and addition also with the rate basis. |
| A lifetime income rider's numbers | Roll-up rate and multiple with the roll-up type, roll-up years with where they are counted from, and the fee with what it is charged on |

### A sensitivity of every product

- One setting of a group is changed on its own. The groups are crediting, market value adjustment, dynamic lapse, mortality improvement, the renewable premium scale, mode factors, and a rate with a scenario source or a floor. Cash values, the face over time and the limited death benefit replace each product's whole. A setting not typed shows "each product's own". Default is shown where the default runs: in a group saved as rules by an earlier version, and on the scale and spread beside a tenor or an earned rate typed there.
- Where a rate comes from is one setting. A declared rate replaces a product's scenario rate with its scale and spread, and a flat improvement replaces a scale. A floor typed over a product that gives its rate as one number, or reads it from a column, keeps that rate. A number read from another table or column replaces the product's source whole.
- Over a product that gives the group by rules, some settings alone stop the run, which names the product and the settings still to give. With every setting given, the group replaces the rules.
- Some settings of a dynamic lapse, a market value adjustment or a renewable premium scale leave a product that has none as it is, and the run log names it. With every setting given, the product has the group. A market value adjustment needs the market rate, whether it renews, the floor and the cap, and on a fixed indexed annuity also the period and the reference rate.
- A rate of dividends over a product with no dividends is not used, and the run log says so.
- A yes/no choice of a lifetime income rider shows neither answer until one is picked, and each product keeps its own.
- Where a product has a scale or an addition of its own on the same input, both apply, the one for every product first. A product's own value or blank wins.
- Save checks the products the open projection runs. A crediting change that would stop one is refused. Any other change that would stop one is saved, and the page says once which product and why. What depends on the policies, the in-force format, a sales plan or the asset holdings is found only by the run, and so is a stop in another projection that shares the sensitivity.

### Scale and Add

- They reach a policy whose value is blank, by a rule with no value, a blank cell or a table with no row, where the blank stands for a number: 1 for a lapse scale, 0 for a lapse addition, 0 for a crediting floor, 1 for a crediting ceiling. The line under the field says what the blank rows run at.
- They leave alone a blank that means none or another input: a maturity age, the age premiums stop, the extended term election, a cap or limit, the renewable policy fee, the full rating, and a blank list by policy year. One such blank is reached: the interest-sensitive whole life guaranteed rate, whose blank is the accumulation rate's floor.
- On every product, a product that leaves one of these numbers out is not changed: the discount rate, the renewable policy fee and its guaranteed maximum, and the universal life deficit interest rate. On that product alone, Scale and Add are not offered. The same holds for three numbers of features that are not projected: the reduced paid-up election and the premium years before it (blank 0), and the maximum loan (blank 90%).
- They run a product as the base where it gives by rules the group the number is in. On one product, that stops the run.
- On every product, they stop the run where a product's settings do not take the input: the premium policy fee on a premium that is not a rate per 1,000, the dividend scale inputs with reversionary bonuses, the bonus years without them, and the lapse scale while guaranteed on universal life with no secondary guarantee.
- With paid-up additions on interest-sensitive whole life, an addition to an accumulation rate floor left blank for some policies stops the run, because the floor must equal the guaranteed rate.
- A scale or an addition inside an item of a list is refused in the sensitivity's file. So is one over a column whose code list is empty or holds a code with no value.

### Defaults and refusals

- Any other put on Default runs at the input's blank and does not follow the product until Base or a value is picked for it.
- Default on a part of a loan rate, such as its spread, runs at that part's blank and not at the product's.
- A feature switched on with nothing typed takes the product's settings.
- A save is refused where a sensitivity would keep settings of the other dividend method, turn dividends off for records that hold a dividend option, paid-up additions, accumulations or a premium credit, give those to a line on reversionary bonuses, or keep a deficit interest rate where charges are waived. Switching to Waive charges takes the deficit rate out.

## Across products

- An annuitization on a fixed deferred annuity or a fixed indexed annuity pays the account value out in the month it happens. The payout annuity that follows is not projected. A payout annuity is projected only as a payout annuity line of its own, which is not linked to the annuitizations.
- Indexed accounts on fixed indexed annuities and indexed universal life are one account per strategy on one term clock, not a segment per premium. A premium paid during a term earns the whole term's credit. This is exact for a single premium and an approximation for flexible premiums: a premium paid after the index has risen in the term earns credit for a rise it did not have, and one paid after a fall loses credit, by up to one term's credit on that premium.
- The options held at the valuation date for the term in progress have no payoff in the projection unless Payoff of options held at the valuation date is on. With it off (the blank), the credit for the term in progress is paid and no payoff comes back.
- The hedge is not ceded under any reinsurance: under coinsurance or modified coinsurance the index credits are ceded and the company keeps all of the hedge's cost and payoff. The hedge is in the present value of cash flows, the VM-20 deterministic and stochastic reserves and the EBS scenario-based approach. It is not in the US statutory formula reserves, and IFRS 17 leaves it out of the fulfillment cash flows.
- In the analysis of change, the step Expected run-off (incl. unwind) leaves out the option cost of the term in progress at the later close's date.
- An option budget read from a scenario rate, or from an earned rate less a target spread, is one annual rate whatever the term's length. A term longer than 12 months takes it as the whole term's budget, so the budget of a multi-year term is understated, by about its length in years.
- A strategy that credits its option budget grown over the term is not valued under Actuarial Guidelines 35 and 36. A contract holding one is counted among the records not valued.
- Policy loans project only each contract's loan balance at the valuation date, grown at the loan rate. There are no new loans, no repayments, no automatic premium loans and no direct recognition. The one repayment is on an endowment: by default a survival benefit repays the balance up to the benefit amount, and this can be turned off.
- Reduced paid-up is not available on any product. A lapse takes the cash value, or can elect extended term on whole life, preneed and term.
- A waiver of premium, or any other rider paid as a claim cost, has no disabled-lives state: a claim is a cost by incidence, with no disabled-life reserve and no recovery or termination of disability. A policy has at most one secondary life for its riders.
- A rider's premium carries the base policy's acquisition expense on first-year premium, and its other expense and commission items on premium, unless the rider gives its own rates.
- A rider's commission is charged back with the base commission, on the base policy's deaths and lapses. A rider that ends while the base policy stays in force charges nothing back. For a policy in force at the projection start, rider commission paid before then counts only if the record's Commission paid includes it.
- Coinsurance and modified coinsurance cannot be ceded net of a yearly renewable term treaty. Experience refunds, counterparty haircuts and reinsurer expense charges are not modeled.
- A treaty's dates count by projection month. A covered policy is ceded from the start of the month that holds the effective date, and the initial premium and ceding commission fall in that month. It is not ceded from the start of the month that holds the recapture date, and the recapture payment and fee fall in the month before. No cash flow is split within a month. A policy issued in the month of the effective date, before that date, pays the ceding commission and no initial premium, because it has no reserve at the start of the month.
- A projection dated after a treaty's effective date runs with the treaty in force from the first month, with no initial premium or ceding commission. One dated on or after its recapture date runs with no cover and no recapture payment. A treaty whose effective date and recapture date fall in one projection month after the valuation date is refused, since it would never cede. A recapture date on or before the effective date is refused when the treaty loads. So is, by a projection, a treaty effective on the valuation date and recaptured on or before it.
- A treaty limited to in-force or to new business with an effective date takes each policy once, by its issue date: before the effective date is in-force business, on it or later is new business. The answer is the same at every valuation date. On a line with such a treaty, records are grouped by issue date. A record with no issue date is taken as issued on the first day of its issue month. With no effective date, in-force business is the in-force file and new business is the sales plan's.
- A recapture fee with no recapture year or date is not used, and neither is a fee as a share of the ceded reserve on a yearly renewable term treaty, which cedes no reserve. The treaty's page and the run log say so. The run log also counts the records whose recapture year is blank while others have one. A recapture year read from an in-force column needs a value on every record: a blank cell stops the run at that record, and a default of 0 is refused.
- A policy that a treaty's table of ceded shares has no row for is not ceded, on a layered treaty too. A rule with no value on a layered treaty cedes all of the layer. A policy that a yearly renewable term treaty's table of rate scales has no row for takes the rates as given.
- The run stops if a policy's treaties cede more net amount at risk in a month than it has, and gives the amounts and the likely cause. A treaty's share of a layer is one number for the whole projection, apart from its dates and recapture.
- Funds withheld is projected as modified coinsurance. The reserve is shown before the credit, and no funds withheld liability is shown.
- These pairs on one treaty are refused when typed: two recapture fees, two ceding commissions, a recapture year and a recapture date, and a ceding commission on a treaty always in force. Where one of the pair comes from a table, a column or rules, the page saves the file and says at the treaty that the pair stops the run.
- Yearly renewable term cedes the base policy's deaths. It does not cede accelerated critical illness claims or the deaths of the policies left after an acceleration.
- An acquisition expense item is charged at issue on a per policy or per 1,000 of face base, and in policy year 1 on the other bases. Its From and To policy years are not read, so a cost given for later years is charged at issue. A cost for later years entered as a maintenance item is charged in those years, as a maintenance expense.
- The rate of an expense or commission item is refused outside its range: 0 to 2 as a share of premium, 0 to 1 as a yearly share of account value or of premiums paid to date, and not negative per policy or per 1,000 of face. A basis the product does not have is refused, naming the item.
- An output column is named from its item, in lowercase with an underscore for each run of other characters. Two items of one list whose columns would have one name are refused.
- The item columns of the output add up to the totals except for a rider's own commission or expense rate on premium, which replaces the items on premium for that rider, and premium tax. Those amounts are in the totals and in no item column.
- A number inside a setting read whole for each policy, such as a crediting rule, a market value adjustment, mortality improvement, dynamic lapse or a yearly renewable term rate, is checked only as the run reads it when rules or a table give it. The run then stops and names the policy.
- A policy in force at the projection start rebuilds the commission paid before the start, the base its chargebacks are taken from, only from the commission items on premium (and on the target splits) that are charged back. Items per policy, per 1,000 of face, on premiums paid to date or on account value are left out of that base, so chargebacks on in-force policies can be understated, in a projection and in every valuation. A Commission paid value in the in-force file replaces the rebuilt amount.
- A product has one discount rate for every contract. It cannot vary by contract, from an in-force column, a table or rules.
- The holdings of a projection follow one investment strategy, whatever portfolio they belong to. A projection file for each strategy runs them apart.

## Valuations

- A close runs on the valuation date and horizon its valuation gives. It always runs on monthly steps with cash flows at midmonth. A time step or cash flow timing in the model's own projection file or in a projection's file is not read, so a close's cash flows can differ from a projection's for the same business.
- A new valuation takes the nonforfeiture basis and the financial statement settings of the projection open when it is made. It keeps them if that projection later names others.
- Holdings read through the built-in columns, with no file format of the class's own, are not rolled forward between closes. Their whole movement is in the last step of the analysis of change. The opening and closing balances are right.
- Result files are named from the names of blocks, groups and treaties, which are case sensitive. On Windows and on a Mac, two names that differ only in letter case may write to the same files. The policy detail reports are the exception: their file names are always distinct, and a repeated column heading for an index strategy or a rider is made distinct.
- A results workbook holds at most 2,000,000 cells. Over that, its Cohorts tab holds one line saying the cohorts are left out, and the cover names it. The cohort figures are in the close's cohort results file in its folder.
- A close that read the model's index scenarios before 0.3.0 runs on a flat index until an index scenario set is chosen on its valuation.
- The check that an index scenario set has as many paths as the close's scenarios looks at the products' strategies, not at the contracts: a product with an index strategy is checked even if no contract holds one.

## Limitations by page

Each page lists what it does not do:

- Products: [fixed deferred annuity](products/fixed_deferred_annuity.md#6-what-it-does-not-do), [fixed indexed annuity](products/fixed_indexed_annuity.md#6-what-it-does-not-do), [payout annuity](products/payout_annuity.md#6-what-it-does-not-do), [term life](products/term.md#6-what-it-does-not-do), [whole life](products/whole_life.md#6-what-it-does-not-do), [preneed](products/preneed.md#6-what-it-does-not-do), [endowment](products/endowment.md#6-what-it-does-not-do), [universal life](products/universal_life.md#6-what-it-does-not-do), [indexed universal life](products/indexed_universal_life.md#6-what-it-does-not-do) and [interest-sensitive whole life](products/interest_sensitive_whole_life.md#6-what-it-does-not-do).
- Valuation bases: [EBS](ebs.md#10-what-it-does-not-do), [US statutory](us_statutory.md#8-what-it-does-not-do) and [IFRS 17](ifrs17.md#12-what-it-does-not-do).
- [Asset classes](asset_classes.md#8-what-it-does-not-do) and [tables](table_library.md#8-what-it-does-not-do).

## What the independent checks do not cover

The public repository also has [the validation page](validation.md), on how the model is checked and how closely the results agree. It groups the calculations rated one by one here.

- Yes: recalculated from the inputs alone, on the test cases.
- In part: some inputs are the engine's own output, or only some cases are recalculated.
- Separately: only named cases, by scripts that are not in the set run before every release.
- No: there is no recalculation.

An amount that is the engine's is taken from its output, so the check cannot disagree with the engine on it.

| Calculation | Recalculated | Not recalculated, or taken from the engine |
|---|---|---|
| Fixed deferred annuity | In part | Crediting on the earned rate, recalculated in part from the engine's asset output; the account value running out on a contract without a lifetime income rider; maturity at an age; a shock lapse at an anniversary; deaths or surrenders spread evenly within the year; premium tax and premium expense |
| Fixed indexed annuity | In part | Crediting on the earned rate takes the engine's asset output; the present value reserve of the contracts with a GLWB rider; dynamic lapse on several fixed strategies; maturity at an age; a shock lapse at an anniversary; deaths or surrenders spread evenly within the year; premium tax, premium expense and chargebacks; the Model 805 options; reinsurance; a monthly average term part-way through at the valuation date |
| GLWB rider, on fixed and fixed indexed annuities | In part | The account value of each pool, the premium, the mortality and the surrender rate before the rider are the engine's; the present value reserve of a contract with the rider |
| Payout annuity | Yes | A life annuity with a period certain; semiannual payments; an annuity due on the certain, certain and temporary or temporary form; rated ages; deaths spread evenly within the year; expenses, commissions and premium tax; new business; reinsurance |
| Term | In part | The rate-table check uses rates that step by policy year and takes the model's policy counts; extended term; grading of the death benefit; face schedules; a share of the year's lapses in its first month; deaths or lapses spread evenly within the year; policy-year premium schedules other than the tested rate table; segmented Model 830 in the monthly projection check |
| Whole life | In part | Reversionary bonuses take the decrements and base flows of a non-participating run of the engine; extended term; riders other than accelerated critical illness; premiums from a rate table or a share of the face; deaths or lapses spread evenly within the year; policy loans on a participating policy |
| Extended term insurance | In part | The death benefit per policy and the policy count are the engine's |
| Preneed | Yes | Face patterns other than compound monthly growth; deaths or lapses spread evenly within the year; a shock lapse at an anniversary; accidental deaths paid the full face; premiums from a share of the face or rates per 1,000; maturity at an age |
| Endowment | Yes | Face growth, return of premium and graded death benefits; premiums from a share of the face or a rate table; deaths or lapses spread evenly within the year; lapses before the premium; the nonforfeiture minimum as the cash value; riders; reinsurance |
| Universal life | Yes | Earned crediting beyond two years on one bond portfolio, with 10 million of surplus capital; premiums from a share of the face or account value, a premium multiple and a premium bonus; deaths or surrenders spread evenly within the year; a shock lapse at an anniversary; partial withdrawals from a table; acquisition expenses; reinsurance |
| Universal life with secondary guarantees | Yes | A policy with a deficit and a loan together |
| Indexed universal life | In part | Crediting on the earned rate takes the engine's asset output; a contract reaching maturity (no test case has one); the specified, monthly sum and monthly average methods; renewal; cumulative premium guarantees, annual testing and a guarantee deficit; lapse on the net cash value and a grace period; riders and reinsurance |
| Interest-sensitive whole life | Yes | A loan case checks balances and netting only, not every fund flow or its reserve; the earned rate on one bond only; a cash flow timing other than 0.5; conversion at every month-end; deaths or lapses spread evenly within the year; riders other than accidental death; reinsurance and new business |
| Riders | In part | The base contract's policies in force, decrements, faces and due dates are the engine's; the critical illness rates are read from the engine's detail |
| Policy loans | In part | The decrements and cash values are the engine's |
| Commission chargebacks | In part | The policies in force, decrements and commissions paid are the engine's |
| Expense and commission items | In part | The policy year, policies in force, deaths, lapses, premiums, face and account values are the engine's; products other than fixed indexed annuities and universal life |
| New business | In part | Every cell but one preneed cell, beyond its first month |
| Sensitivities | In part | Stressed values and statement amounts other than those of the term, universal life and fixed deferred annuity test records, whole life surplus under an earned-rate stress, and portfolio cash flows and closing surplus under an asset-expense stress |
| Reserve anchoring | In part | Built on the engine's unanchored run |
| Nonforfeiture cash values (unvetted) | In part | On preneed, the death benefit per policy and the policy count are the engine's. The cases of term, whole life and the other products are the ones in their own rows |
| Model 805 minimum cash value (unvetted) | Yes | Rate and fee designs other than the three tested |
| US statutory (unvetted): Net premium reserves for life (CRVM and net level) | Yes | One record's late months once no policy is in force; segmented and post-level term cash value cases |
| US statutory (unvetted): CARVM, deferred annuities | Yes | Reserve amounts once no contract is in force; other contract designs |
| US statutory (unvetted): CARVM, indexed annuities | In part | Month-ends of six designs checked only at opening (a withdrawal with a minimum, a fee, monthly average, monthly sum, two deposit years, no market value adjustment). Month-ends between anniversaries are interpolated in the method, and differ from a monthly revaluation by up to 1.6% on the test contracts; other designs; month-ends after the valuation date for the rider case |
| US statutory (unvetted): Payout reserves | Yes | Reserve amounts once no contract is left in force; other refund and cost of living designs |
| US statutory (unvetted): Universal life with secondary guarantees, legacy | Yes | The Model 585 and CRVM allowances |
| US statutory (unvetted): Universal life, Model 585 | In part | Opening components; opening total tested for finiteness in four main cases and independently compared in a separate death benefit option case |
| US statutory (unvetted): Interest-sensitive whole life formula reserve | In part | The projected fund, increased sum assured and policy counts are the engine's |
| US statutory (unvetted): Indexed universal life | In part | The account value per strategy is the engine's |
| US statutory (unvetted): VM-20 net premium reserve | In part | Individual decrement components; coinsurance (the test case has one YRT treaty); more than one timing convention. On interest-sensitive whole life the projected fund, increased sum assured and policy counts are the engine's, and on indexed universal life the account value per strategy |
| US statutory (unvetted): VM-20 deterministic and stochastic reserves | In part | Everything beyond one whole life policy and one bond over one year; the full close's reserve amounts; several groups solved as one pool; reinsurance differences, reinvestment, a nonzero exclusion ratio, a binding lower collar |
| US statutory (unvetted): VM-20 prescribed assumptions | In part | The checks compare the shipped cells and Table K with transcriptions of their sources, and mortality on four assumption sets. They do not vet the basis |
| EBS (unvetted): Best estimate liability, standard approach | In part | Only the standard block's term and whole life records are recalculated; the check does not cover every product EBS values |
| EBS (unvetted): Scenario-based approach, best estimate | Separately | The liability cash flows are the engine's; other blocks and closes; calls, prepayment, borrowing and other asset features the block does not use |
| EBS (unvetted): Scenario-based approach, lapse cost, risk margin | No | On the payout and deferred annuity test block: the scenario values, the lapse cost, the risk margin, the asset solve and the earned rate it feeds back; the deferred annuity; the comparison of the payout annuity's certain payments with the engine's |
| IFRS 17 (unvetted): Payout annuity | Yes | The cost of capital and supplied risk adjustment methods; statements other than insurance revenue; the reconciliations and disclosures |
| IFRS 17 (unvetted): Term and whole life | Yes | Later closes; the mixed model's payout annuity line; the other comprehensive income split; the mean over several scenario paths (the test models run one) |
| IFRS 17 (unvetted): Coinsured term, measured gross | Yes | Reinsurance held: its groups, its statement rows and the loss-recovery component |
| IFRS 17 (unvetted): Terminal dividends and dated coinsurance held | Yes | Made-up fixtures only: one whole life model and one coinsured block, with no risk adjustment and no allowance for the reinsurer's non-performance; yearly renewable term treaties |
| IFRS 17 (unvetted): Acquisition cash flows with commissions | In part | The policy year, decrements and premiums are the engine's; the fixed indexed annuity line is not closed |
| IFRS 17 (unvetted): Universal life, multi-year guaranteed annuity, participating whole life, reinsurance held, cost of capital and supplied risk adjustments | Separately | Checked by scripts outside the regular checks, on selected measures only. The coinsurance and yearly renewable term treaties' ceded cash flows are the engine's; no yearly renewable term projection is recalculated |
| IFRS 17 (unvetted): Fixed indexed annuity, preneed, endowment, interest-sensitive whole life, indexed universal life | No | Every IFRS 17 measure |
| Bond portfolio with trading | In part | The liability cash flows are the engine's; one scenario |
| Scheduled assets | In part | The liability cash flows are the engine's; three scenarios |
| Crediting on the earned rate | In part | The path is built from the engine's asset output; two scenarios, and two segments |
| Reinsurance | In part | The policy's gross flows are the engine's, by design |
| Financial statements | In part | From raw inputs, products other than preneed, term, fixed deferred annuity, universal life and participating whole life, and more than one bond portfolio; deferred tax, tax on deferred acquisition costs, loss carryforward; modco, loans and riders in the raw cases; annual statement rows |
| Scenario generators | Yes | The AIRG's distribution against the regulator's workbook: the comparison skips, as its reference statistics are not yet supplied |
| Analysis of change | No | Everything but one small EBS payout annuity block on the standard approach, checked by a closed-form test; the IFRS 17 roll-forward is in the IFRS 17 rows |

These limits hold across the checks:

- The IFRS 17 checks run on made-up test models and on a copy of the starter. The regular check covers payout annuities, term, whole life and a coinsured term block measured gross, over at most three closes, and a whole life model with a terminal dividend and dated treaties.
- The regular IFRS 17 check compares within a relative 1e-9, measured on the amount or on 1 where the amount is smaller. Insurance revenue is read from a file with six decimals, so it is allowed half of the last decimal more.
- The IFRS 17 recalculations outside the regular set have different tolerances: a relative 1e-10 on universal life, a relative 1e-9 on the risk adjustment methods, and half a cent on whole life and on the totals. On whole life, 545 of 557 comparisons agree. The other 12 use a coverage unit measure, per death, that the program does not use.
- Each displayed amount is rounded to cents on its own, so displayed cents can add to one or two cents more or less than the displayed total.
- No IFRS 17 check follows a cohort's revenue over its whole coverage period. The statements other than insurance revenue, the other comprehensive income split and the mean over several scenario paths are not recalculated. The reconciliations and disclosures are added up and compared across pages, which checks addition only.
- The starter's fixed indexed annuity and payout annuity blocks are not projected independently under IFRS 17. Neither are discretionary changes in participating business, other dividend options, statutory cash value grids, stochastic scenarios and payout designs beyond the plain test block.
- Where the release of the contractual service margin is checked at a later close of the term, whole life and coinsured term models, the margin before the release is the close's own, so only the share released is independent.
- The IFRS 17 checks do not cover every page, product and date in the app.
- The bond comparisons outside the regular checks do not test Bermuda's required starting assets.
- The scaling test does not scale the asset portfolio. The horizon test compares only the columns that do not depend on the horizon. The test that a closed block makes no profit leaves out participating business.
- The audit workbooks do not check US statutory, EBS or IFRS 17 valuations, assets or reinsurance. The indexed annuity workbook does not compare reserves, and the whole life workbook takes the nonforfeiture cash values from the program. The workbooks are checked against the program when the package is built, and the check is skipped without LibreOffice.

## Known open findings

Each of these is open in 0.3.1. A line that names a product page is also on that page's list of what it does not do.

### Products

- Increases to the original sum assured are included in yearly renewable term coverage on interest-sensitive whole life. Original-cover-only cession is not supported, so the amount ceded, the yearly renewable term premiums and the recoveries include the increases. <!-- open: LIM-ISWL-002 -->
- The portion of a fixed deferred annuity withdrawal above the free amount is paid without a partial-withdrawal surrender charge (also on the [fixed deferred annuity](products/fixed_deferred_annuity.md#6-what-it-does-not-do) page), so withdrawal outflows are overstated. <!-- open: LIM-FDA-002 -->
- If a dividend intended to reduce premium buys paid-up additions instead, the retention chosen automatically under an excess-of-retention yearly renewable term treaty can cede too little of the net amount at risk as the additions grow. A constant retention given on the treaty avoids it. <!-- open: LIM-WL-005 -->
- If recapture is due at the end of the last projected month, the settlement can be omitted and a reserve credit can remain, so the credit is overstated at the horizon. <!-- open: LIM-REINS-003 -->
- Past premiums set as a share of account value are not reconstructed when an opening secondary guarantee balance is missing. The guarantee can start out failed, and then lapses and reserves are lower. Guarantee premiums paid, and Guarantee premiums due, given on the in-force record avoid it. <!-- open: LIM-SHARED-001 -->
- Declared dividends left unpaid and dividends payable in the following year are not accrued separately for participating whole life. <!-- open: Open-findings 2 -->
- The minimum cash value of a single premium fixed deferred annuity, rebuilt at the valuation date when the in-force record gives none, can include more interest than the minimum projected continuously from issue, so it can be higher. Minimum cash value given on the in-force record avoids it. <!-- open: LIM-FDA-001 -->
- A cumulative minimum credit over several indexed universal life terms is not supported (also on the [indexed universal life](products/indexed_universal_life.md#6-what-it-does-not-do) page). <!-- open: LIM-IUL-002 -->
- An endowment with scheduled survival payments is refused on a line with the standard nonforfeiture basis (also on the [endowment](products/endowment.md#6-what-it-does-not-do) page). <!-- open: LIM-ENDOW-002 -->
- A reserve-based yearly renewable term treaty can deduct reserves on lives it does not cover. The resulting amount at risk can be understated. <!-- open: LIM-REINS-004 -->
- A yearly renewable term recapture fee is not paid if no positive cession is projected, even if the policy was ceded before the valuation date. <!-- open: LIM-REINS-005 -->

### Valuation bases

#### Bermuda EBS

- Under the Bermuda scenario-based approach, external asset cash flows whose class leaves Apply defaults blank are treated as net of default costs. If they are gross, no expected loss is deducted, the assets are overvalued and the best estimate liability is understated. Apply defaults set to Yes for gross cash flows avoids it. <!-- open: LIM-EBS-014 -->
- A Bermuda solve that has an answer can be refused if the opening assets it needs are beyond the search range. <!-- open: LIM-EBS-012 -->

#### US statutory and nonforfeiture

- Reserve credits are calculated from the modeled treaty terms. The legal admissibility of the treaty or reinsurer is not determined. <!-- open: LIM-REINS-006 -->
- Increasing-death-benefit universal life with a legacy secondary guarantee is not valued under the legacy statutory method. <!-- open: LIM-UL-002 -->
- If the indexed universal life option values at issue are not given, they are rebuilt from current market assumptions, so values that should stay fixed from issue, and the reserve, move when those assumptions change. <!-- open: LIM-IUL-004 -->
- The fixed deferred annuity reserve tests a set withdrawal pattern, rather than every possible sequence of withdrawals and annuitization. <!-- open: LIM-FDA-004 -->
- The indexed annuity statutory reserve is interpolated between annual values. Options are not repriced at each month-end. <!-- open: LIM-FIA-001 -->
- A refund on a joint payout annuity is not valued on the US statutory basis when the survivor payment is reduced. <!-- open: LIM-SPIA-003 -->
- A payout annuity in VM-V's jumbo category, which takes a daily rate, is not valued under the legacy statutory method: it is counted among the records not valued. <!-- open: LIM-SPIA-004 -->
- Accidental death rider benefits paid in the projection can be left out of the whole life base reserve. An attached term rider is refused explicitly. <!-- open: LIM-WL-002 -->
- Under Model 830 and the VM-20 term net premium reserve, a return of premium is valued on scheduled premiums even when actual premiums paid differ. <!-- open: LIM-TERM-003 -->
- The supplied valuation mortality is used for the term net premium reserve. A separate allowance or comparison is needed if substandard or higher anticipated mortality applies. <!-- open: LIM-TERM-002 -->
- A structured holding's rate tied to collateral yield can be held at its opening level as the collateral mix changes. <!-- open: LIM-CMBS-001 -->
- For VM-20, vendor cash flow default costs are applied as a haircut on payments. Costs are not charged against the outstanding exposure between payments. <!-- open: LIM-EXT-004 -->
- Only the full secondary-guarantee period is tested for the VM-20 net premium reserve, even when a shorter period would give a higher reserve. <!-- open: LIM-UL-003 -->
- Money-back endowments and endowments whose death benefit falls as survival benefits are paid are refused on the legacy statutory basis. <!-- open: LIM-ENDOW-003 -->
- Structured asset book values are projected. Statutory carrying values are not calculated. <!-- open: LIM-CMBS-003 -->
- Where an issue age is below the first age in a nonforfeiture table, the rate for the youngest listed age can be used without a note. <!-- open: LIM-SHARED-002 -->

#### Financial statements

- Tax losses are credited in cash immediately, and tax reserves are approximated as a share of book reserves. A loss-making block can show tax receipts early. <!-- open: LIM-FIN-002 -->
- With Investment income on Net investment earned rate, surplus assets earn nothing, so investment income and earnings are understated. Projecting the asset portfolio avoids it. <!-- open: LIM-FIN-003 -->

### Assets, files and inputs

- Bond yield and accrued interest are calculated on a monthly convention. Security-specific day count and compounding are not used. <!-- open: LIM-BOND-002 -->
- A mortgage's price before maturity assumes the contractual balloon. A projected extension does not change that price. <!-- open: LIM-MTG-002 -->
- External asset cash flows cannot be sold to fund a shortfall, even when a market value is supplied. <!-- open: LIM-EXT-001 -->
- When an external cash flow path is used across rate scenarios, its calls, prepayments and other options do not change by scenario. <!-- open: LIM-EXT-002 -->
- Two coinsurance or modified coinsurance treaties that never cede the same policy in the same month stop the run where their shares add to more than 1: a treaty and its replacement after recapture, or a treaty for in-force business beside one for new business. Yearly renewable term treaties are compared month by month and run. <!-- open: LIM-REINS-001 -->
- Collateralized loan obligation calls and reinvestment ends are set by the supplied dates. Economic calls, refinancing, resets and extensions are not projected. <!-- open: Open-findings 3 -->
- Mortgage defeasance is treated as a ban on prepayment. Cash flows of the replacement collateral are not projected. <!-- open: LIM-MTG-001 -->
- A mortgage default rate does not calculate nonaccrual, collateral impairment, foreclosure or real estate owned. <!-- open: LIM-MTG-003 -->
- Duration and key-rate gaps are reported. Trades cannot be selected by a strategy that targets those gaps. <!-- open: LIM-ALM-001 -->
- The reported liquidity gap uses contractual cash flows. Future default losses are not reflected. <!-- open: LIM-ALM-002 -->

## Known issues in 0.3.1

The known issues of release 0.3.1, each with a way to avoid it where there is one, are on the [known issues](known_issues.md) page.

Last reviewed: 2026-12-25, 0.3.1.
