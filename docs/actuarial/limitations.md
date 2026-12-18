# Limitations

This page covers limits shared across products and valuations, inputs the model refuses and open audit findings. Under Limitations by page, follow the links to each product or valuation basis for its own limits. See [Known issues](known_issues.md) for workarounds and open IFRS 17 measurement findings.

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

Choosing a different in-force or holdings file keeps its format. A missing column alone does not stop the run. If a column named in the format is missing, the app looks for a single unused column with the input's own name. If it finds none, it uses the format's value for a blank, or reads a blank if no value is set. Check the run log after switching files to see what each affected input used. A missing column in a sales plan's cells file still stops the run.

| When | What is refused | What follows |
|---|---|---|
| Save, on a page | A value outside its allowed range, such as a negative mortality scale or a cost of capital rate above 1 | Not saved. The message is at the field, and the file stays as it was. Some ranges are checked only when a run reads the file, which then stops as in the next row. |
| A run reads a file | A file that cannot be found or read, or one that holds something the program does not understand or a value outside its range | The run stops, naming the file |
| A run reads a file | A rate at or below −1, wherever it is used to discount or accumulate | The run stops, naming the rate |
| Before any record of a projection run is projected | A rate built from the interest rate scenarios, a scenario rate times a multiplier plus a spread, at or below −1 in any month of any scenario the run projects | The run stops, listing every rate and scenario that fails. Nothing is projected. |
| A record is read | A value of an attribute that is not in the attribute's list of allowed values, where the in-force layout gives one | The record is refused like any record that does not load: skipped and listed in the rejected records file with Skip bad records on, else the run stops at it. A blank is not checked. |
| A result is written | A value that is not a finite number | The run stops, naming the line, the record, the first month and the column. It names the scenario for a scenario run. No file with the value is written. |
| A close runs | A calculation that fails, or that needs one that failed | The close ends failed, with the number of failed calculations and the first failure. A blank input leaves the results that need it not calculated, and the close says which input is blank. |

A rate just above −1 runs. If what it builds overflows, the result is not a finite number and the run stops. In a close, and in each sensitivity, a built rate at or below −1 is refused when its line is set up, naming the first scenario and month that fail. A credited rate taken from the asset portfolio's earned rate exists only once the projection runs, so it is checked where it is used, before the floor.

A sensitivity that fails while it runs fails alone. The base run and the other sensitivities keep their results. The failed sensitivity has no rows in the summary. If a result file cannot be replaced on a rerun, the earlier copy stays in place. The run still ends failed, naming each failed sensitivity with the first line of its error. A sensitivity whose file does not load stops the run before the base run.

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
- Coinsurance and modified coinsurance cannot be ceded net of a yearly renewable term treaty. Experience refunds, counterparty haircuts and reinsurer expense charges are not modeled.
- Yearly renewable term cedes the base policy's deaths. It does not cede accelerated critical illness claims or the deaths of the policies left after an acceleration.
- An acquisition expense item is charged at issue on a per policy or per 1,000 of face base, and in policy year 1 on the other bases. Its From and To policy years are not read, so a cost given for later years is charged at issue. A cost for later years entered as a maintenance item is charged in those years, as a maintenance expense.
- The item columns of the output add up to the totals except for a rider's own commission or expense rate on premium, which replaces the items on premium for that rider, and premium tax. Those amounts are in the totals and in no item column.
- A policy in force at the projection start rebuilds the commission paid before the start, the base its chargebacks are taken from, only from the commission items on premium (and on the target splits) that are charged back. Items per policy, per 1,000 of face, on premiums paid to date or on account value are left out of that base, so chargebacks on in-force policies can be understated, in a projection and in every valuation. A Commission paid value in the in-force file replaces the rebuilt amount.
- The holdings of a projection follow one investment strategy, whatever portfolio they belong to. A projection file for each strategy runs them apart.

## Interest-sensitive whole life, rolled forward

- A policy whose fund equals its monthly deduction to the last digit can run out of fund a month earlier or later in a rolled-forward run than in a continuous run from the earlier date. The round-off of the fund carried in the rolled in-force file decides it. Only such policies differ, by one month of one policy's lapse timing.
- With a standard loan, a policy whose loan balance exceeds its fund but not its total cash value (the fund plus the increased sum assured's cash value) is refused when the rolled in-force file is read, like any record that does not load: the run stops naming it, or skips and lists it with Skip bad records on. A participating loan is not refused. A continuous run from the earlier date projects the policy.

## Valuations

- A close runs on the valuation date and horizon its valuation gives. It always runs on monthly steps with cash flows at midmonth. A time step or cash flow timing in the model's own projection file or in a projection's file is not read, so a close's cash flows can differ from a projection's for the same business.
- A results workbook holds at most 2,000,000 cells. Over that, its Cohorts tab holds one line saying the cohorts are left out, and the cover names it. The cohort figures are in the close's cohort results file in its folder.
- A close that read the model's index scenarios before 0.3.0 runs on a flat index until an index scenario set is chosen on its valuation.
- The check that an index scenario set has as many paths as the close's scenarios looks at the products' strategies, not at the contracts: a product with an index strategy is checked even if no contract holds one.

## Limitations by page

Each page lists what it does not do:

- Products: [fixed deferred annuity](products/fixed_deferred_annuity.md#6-what-it-does-not-do), [fixed indexed annuity](products/fixed_indexed_annuity.md#6-what-it-does-not-do), [payout annuity](products/payout_annuity.md#6-what-it-does-not-do), [term life](products/term.md#6-what-it-does-not-do), [whole life](products/whole_life.md#6-what-it-does-not-do), [preneed](products/preneed.md#6-what-it-does-not-do), [endowment](products/endowment.md#6-what-it-does-not-do), [universal life](products/universal_life.md#6-what-it-does-not-do), [indexed universal life](products/indexed_universal_life.md#6-what-it-does-not-do) and [interest-sensitive whole life](products/interest_sensitive_whole_life.md#6-what-it-does-not-do).
- Valuation bases: [EBS](ebs.md#10-what-it-does-not-do), [US statutory](us_statutory.md#8-what-it-does-not-do) and [IFRS 17](ifrs17.md#12-what-it-does-not-do).
- [Asset classes](asset_classes.md#8-what-it-does-not-do) and [tables](table_library.md#8-what-it-does-not-do).

## Known open findings

Each of these is a fault found and not fixed in 0.3.0. A line that names a product page is also on that page's list of what it does not do.

### Products

- Increases to the original sum assured are included in yearly renewable term coverage on interest-sensitive whole life. Original-cover-only cession is not supported, so the amount ceded, the yearly renewable term premiums and the recoveries include the increases. <!-- open: LIM-ISWL-002 -->
- The portion of a fixed deferred annuity withdrawal above the free amount is paid without a partial-withdrawal surrender charge (also on the [fixed deferred annuity](products/fixed_deferred_annuity.md#6-what-it-does-not-do) page), so withdrawal outflows are overstated. <!-- open: LIM-FDA-002 -->
- If a dividend intended to reduce premium buys paid-up additions instead, the retention chosen automatically under an excess-of-retention yearly renewable term treaty can cede too little of the net amount at risk as the additions grow. A constant retention given on the treaty avoids it. <!-- open: LIM-WL-005 -->
- If recapture is due at the end of the last projected month, the settlement can be omitted and a reserve credit can remain, so the credit is overstated at the horizon. <!-- open: LIM-REINS-003 -->
- Past premiums set as a share of account value are not reconstructed when an opening secondary guarantee balance is missing. The guarantee can start out failed, and then lapses and reserves are lower. Guarantee premiums paid, and Guarantee premiums due, given on the in-force record avoid it. <!-- open: LIM-SHARED-001 -->
- Declared dividends left unpaid and dividends payable in the following year are not accrued separately for participating whole life. <!-- open: December-audit 2 -->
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
- A replacement treaty or a treaty only for new business can be refused when its share is added to a treaty that does not overlap it. <!-- open: LIM-REINS-001 -->
- Collateralized loan obligation calls and reinvestment ends are set by the supplied dates. Economic calls, refinancing, resets and extensions are not projected. <!-- open: December-audit 3 -->
- Mortgage defeasance is treated as a ban on prepayment. Cash flows of the replacement collateral are not projected. <!-- open: LIM-MTG-001 -->
- A mortgage default rate does not calculate nonaccrual, collateral impairment, foreclosure or real estate owned. <!-- open: LIM-MTG-003 -->
- Duration and key-rate gaps are reported. Trades cannot be selected by a strategy that targets those gaps. <!-- open: LIM-ALM-001 -->
- The reported liquidity gap uses contractual cash flows. Future default losses are not reflected. <!-- open: LIM-ALM-002 -->

## Known bugs in 0.3.0

The known bugs of release 0.3.0, each with a way to avoid it, are on the [known issues](known_issues.md) page.

Last reviewed: 2026-12-15, 0.3.0.
