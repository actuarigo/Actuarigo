# US statutory

A US statutory valuation values the in-force business of each legal entity it covers at a valuation date. Each record goes to one of two chapters by its product and issue date: the legacy formula reserves, or VM-20 of the Valuation Manual (January 1, 2026 edition). Each block's statutory reserve is the sum of its two chapters, and each entity's is the sum of its blocks.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What is calculated, and its status

| Result | Amounts |
|---|---|
| Statutory reserve | Per block and per entity: legacy plus VM-20, before and after reinsurance |
| Legacy formula reserve | Per block and per entity: before reinsurance, the credit for reinsurance ceded, and after |
| VM-20 reserve | Per block: before and after reinsurance. Per entity: by reserving category, before and after, and the credit. |
| VM-20 by exclusion test group | The net premium reserve, the deterministic and stochastic reserves where calculated, the exclusion test results, and which investment strategy gave the larger reserve |
| VM-20 by policy | The policy minimum net premium reserve, the excess allocated to it, and its reserve |

These calculations have not been vetted. Do not rely on them for valuation reporting. Every method here is unvetted. Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. The amounts are not for a statutory filing.

| Convention | What the valuation does |
|---|---|
| Valuation date | The last day of a month, the date of the current close |
| Issue date | Moved to the first of its month. Policy years and anniversaries count from there. |
| Band | A product's reserve basis is a list of bands. Each band covers a range of issue dates and gives the valuation mortality table, the valuation interest rate and the method options for the records issued in it. |
| Projection horizon | 50 years unless the valuation sets another |
| Legacy and VM-20 net premium reserves | Calculated at each policy anniversary from issue, and reported at the month-end by the band's timing convention |
| Rates of death within a policy year | Uniform over the year for the life reserves. A constant force for deferred annuities. Either, as the band chooses, for payout annuities. |
| Deaths in the VM-20 net premium reserve | Paid immediately: each death benefit is valued × `valuation rate / ln(1 + valuation rate)` |
| Lapses in the VM-20 term net premium reserve | At the end of each policy year, after its deaths and before the next premium |

## 2. Which product on which basis

Life products issued from 1 January 2020 are valued under VM-20. Those issued from 1 January 2017 to 31 December 2019 are valued under VM-20 only for an entity that elects it, and on the legacy formula reserves otherwise. Earlier issues are on the legacy formula reserves. Preneed is always on the legacy formula reserves.

Annuities issued before 1 January 2026 are on the legacy formula reserves. VM-22 is not available in this version. Annuities issued from 2026 to 2028 stay on the legacy formula reserves, and the election to value them under VM-22 is not offered. Annuities issued from 1 January 2029 are not valued.

| Product | Legacy formula reserve | VM-20 category and net premium reserve |
|---|---|---|
| Term | Commissioners' Reserve Valuation Method (CRVM) for issues before 2000, Model 830 from 2000 | Term: Section 3.B.4 |
| Whole life, endowment | CRVM or net level | All Other: CRVM on VM-20's mortality table (Section 3.B.6) |
| Preneed | CRVM or net level | Not valued: preneed stays on the legacy formula reserves |
| Universal life without a secondary guarantee | Model 585 | All Other: Model 585 on VM-20's mortality table |
| Universal life with a secondary guarantee | The greater of Model 585 and Model 830 Section 7 with Actuarial Guideline 38, Method I | ULSG: Section 3.B.5 |
| Indexed universal life | Actuarial Guideline 36, CRVM with updated market values on Model 585. With a secondary guarantee, the greater of that and Model 830 Section 7 with Actuarial Guideline 38. | Without a guarantee, All Other: the legacy method on VM-20's mortality table. With one, ULSG: Section 3.B.5. |
| Interest-sensitive whole life | Model 585 as fixed premium universal life | All Other: Model 585 as fixed premium universal life on VM-20's mortality table |
| Payout annuity | Present value of the guaranteed payments, with the Actuarial Guideline 9 series | Not valued: annuities are outside VM-20 |
| Fixed deferred annuity | Commissioners' Annuity Reserve Valuation Method (CARVM) with integrated benefit streams, Actuarial Guideline 33 | Not valued: annuities are outside VM-20 |
| Fixed indexed annuity | CARVM with updated market values, Actuarial Guideline 35 Type 2, on the Actuarial Guideline 33 streams | Not valued: annuities are outside VM-20 |

Participating paid-up additions are valued on the base policy's legacy basis. The VM-20 reserve beyond the net premium reserve (the deterministic and stochastic reserves) is calculated for every VM-20 category.

## 3. What it needs

The valuation's page has six sections of inputs. No input is required. A blank input takes the value its row states, or leaves a reserve not calculated.

| Section | Inputs | A blank |
|---|---|---|
| Covered business | The legal entities covered. For each entity, the election to value 2017 to 2019 issues under VM-20. | Every legal entity. The election is off. |
| Methodology | The projection horizon. The valuation date is the close's. | 50 years |
| Liabilities, legacy | Nothing is entered here. Each product's reserve basis is set in its Valuation settings, with bands by issue date: the valuation mortality table, the valuation interest rate and the method options. | A product with no reserve basis has its legacy records not valued |
| Liabilities, VM-20 net premium reserve | The Moody's monthly average yields, and the starting year with its rates by length of guarantee (10 years or less, over 10 up to 20, over 20) | The net premium reserve is not calculated |
| Liabilities, VM-20 prudent estimate | One of the model's sensitivities, holding the mortality grading and the lapse and expense margins | Each product's own assumptions, with no margins |
| Liabilities, exclusion test groups | Which blocks are tested together. Whether each test is run. Each group's certification under each test. Whether a group's secondary guarantee is material. | Each reserving category in each block is its own group. Both tests run. No group is certified. A secondary guarantee is material. |
| Liabilities, stochastic reserve aggregation | Sets of blocks whose stochastic reserve is calculated together | Each block alone |
| Liabilities, amounts by group | The additional amount for the stochastic reserve, and the allocated pre-tax interest maintenance reserve (PIMR) | 0 |
| Assets | NAIC Table A for the close. How a block's starting assets are split between its legacy and VM-20 records: by statutory reserve, by present value of liabilities at a curve, or by typed shares. | Table A's part of the default cost is zero. The split is by statutory reserve. |
| Reinvestment | NAIC Tables F and G and Tables H and I for the close. Whether the alternative investment strategy is run. The company strategy is each block's own. | Each block's own spreads, and the default cost's spread part is zero. Both strategies run and the larger reserve is held. |
| Scenarios and rates | The close's three scenario files: the 16 exclusion test scenarios, scenario 12 for the deterministic reserve, and the stochastic set. For each named index, the scenario file's column it reads. For indexed universal life, a risk-free rate and each index's volatility and dividend yield. | The test or reserve that reads a blank file is not calculated. Business crediting on an index with no column is not valued under VM-20. An index with no market is held at its floor with no option cost. |

Shipped with the model, each labelled with its source:

- valuation mortality tables: the 1980 CSO and CET, the 2001 CSO, the 2017 CSO loaded, the 1983 Table a, the Annuity 2000 table, the 2012 IAM period table with Scale G2, and the 2015 preneed basic table;
- the 2015 VBT, an industry table a prudent estimate may grade toward;
- VM-20's mortality grading (Section 9.C.7) and margin tables, read when a prudent estimate is built;
- the shock lapse table of the VM-20 term net premium reserve (Section 3.C.3.b);
- Table K, the conversion of agency ratings and NAIC designations to principle-based reserving (PBR) credit ratings (Section 9.F.3).

Typed in by the user: the Moody's series and starting rates, NAIC Tables A and F to I each quarter, the Generator of Economic Scenarios (GOES) scenario files, the VM-V rate components, and any valuation rate given as a fixed number or a table. The prescribed rate formulas are built: the life valuation rate, the life nonforfeiture rate, the annuity valuation rate, the payout annuity rate before 2018, VM-V from 2018, and the Model 805 nonforfeiture rate.

## 4. The legacy reserves

Each record in the legacy chapter is valued on its product's own reserve basis. Its band is the one whose issue dates cover the record's issue date. The reserve is taken at the valuation date, before reinsurance and after the credit for reinsurance ceded. Every method values guaranteed benefits only, on the band's mortality and interest. The experience assumptions are not used.

The life valuation rate, where a band uses the dynamic formula, is set as the Standard Valuation Law sets it:

| Item | Rule |
|---|---|
| Reference rate | The lesser of the 12- and 36-month Moody's averages ending 30 June of the year before issue |
| Weight by guarantee duration | 0.50 for 10 years or less, 0.45 for over 10 to 20, 0.35 for over 20 |
| Rate | `0.03 + weight × (reference rate, at most 0.09, − 0.03) + weight / 2 × (reference rate above 0.09)` |
| Rounding | To the nearest 0.0025. The prior year's rate is kept when the new one differs by less than 0.005. |
| Nonforfeiture rate | 125% of the valuation rate, to the nearest 0.0025 |

### Whole life, endowment, preneed and term before Model 830

The reserve is CRVM or net level, chosen on the band, valued annually from issue. Premiums are annual and paid on each anniversary. Deaths are paid at the end of the policy year unless the band chooses mid-month or end-of-month.

1. The guaranteed death benefits run to the end of cover, including graded and limited death benefits on preneed. An endowment's maturity benefit is a pure endowment at the end of its term.
2. Net level premiums equate to the present value of the benefits at issue.
3. Under CRVM, the first-year expense allowance is `net level premium for the benefits after year 1 − one-year term net premium for year 1`. The first term is capped at the 19-pay whole life net premium one year older, on Actuarial Guideline 17's nine-year average amount. A negative allowance is taken as zero for issues from 1987. Premiums that are not level take a uniform percentage of each year's gross premium (Actuarial Guideline 21).
4. The terminal reserve is the present value of future benefits less future net premiums, and not less than zero.
5. At each month-end the terminal reserves on each side are interpolated, plus the unearned part of the net premium paid. The band may choose the mean reserve instead, with a deferred premium asset.
6. Band options add a deficiency reserve on the gross premiums where they are below the net premiums, the Section 5B 1985 endowment test, immediate payment of claims (Actuarial Guideline 32) and a floor at the cash value.

### Term under Model 830

Term issued from 2000 is valued under Model 830 unless its band turns it off. The guaranteed gross premiums run to the end of all cover, including a guaranteed post-level scale.

1. Segments end where the ratio of gross premiums from one year to the next exceeds the ratio of valuation mortality.
2. The segmented reserve values the first segment by the band's method and each later segment net level.
3. The unitary reserve values the whole policy by the band's method.
4. A policy with unusual cash values has the Section 6D reserve.
5. The basic reserve is the greatest of the three, and not less than the tabular cost of insurance to the next premium due date.
6. With the deficiency option, each segment's deficiency reserve uses the gross premium where it is the lower, on the X factors given.

### Universal life, interest-sensitive whole life and indexed universal life

Model 585 rolls the guaranteed fund annually on the guaranteed charges and credits, with deaths at the end of the year. The guaranteed maturity premium is solved, and the funding ratio is the account value over the guaranteed maturity fund, at most 1. The reserve is the prorated net level reserve less the prorated CRVM allowance, and not less than the Section 5B alternative minimum. Month-ends between anniversaries are interpolated on the month-end account value.

Interest-sensitive whole life is fixed premium universal life under Model 585. Its funding ratio is 1 and its guaranteed maturity premium is the scheduled premium. The increased sums assured already bought are guaranteed benefits valued as paid-up whole life.

Indexed universal life credits each indexed account at its floor plus the option cost of the credit above it. The option is priced on a flat market and accumulated to the end of the term at the valuation rate. The allocation at the valuation date holds for every later term. The reserve is not less than the Model 585 reserve with no indexed benefit.

For issues from the adoption date, 1 January 2000 unless the band gives another, a secondary guarantee adds Model 830 Section 7: a term reserve on the guarantee's minimum premiums, with its basic and deficiency reserves replaced by Actuarial Guideline 38 Method I. Each secondary guarantee is valued on its own and the greatest is held. The reserve is the greater of that and the Model 585 reserve. Earlier issues hold the Model 585 reserve alone.

### Payout annuities

The reserve is the present value of the future guaranteed payments: certain payments at interest only, and life-contingent payments at interest and valuation mortality. It adds the refunds and any deferral death benefit. Each annuitant state (both lives, either life, the certain period, the refund period) is valued by a monthly backward recursion. A payment due on the first of a month is in the reserve at the end of the month before.

The rate is the Standard Valuation Law's payout rate for issues before 2018 and VM-V's non-jumbo rate from 2018, locked at the contract's rate year. Actuarial Guideline 9 tests which rate a contract takes. Guidelines 9-A and 9-C give impaired lives a constant extra rate of death, solved at issue. Guideline 9-B values a contract that fails the test by the block test, then the split method or graded interest, as the band chooses.

### Fixed deferred and fixed indexed annuities

CARVM values each benefit stream the contract guarantees and holds the greatest present value. The streams start from the guaranteed fund at the valuation date and at each later contract anniversary, with no future premiums.

1. The guaranteed fund grows at the declared rate to the end of the current guarantee, then at the contractual floor, less the policy fee.
2. The streams are surrender at each anniversary, annuitization at each anniversary as a whole life annual annuity-due bought on the contract's purchase basis, and the free partial withdrawal followed by either.
3. Surrenders and withdrawals are discounted at the surrender rate for the plan type and guarantee duration. Annuitizations, and deaths by default, are discounted at the Plan A rate.
4. A market value adjustment, a single-life lifetime income rider and the change-in-fund basis are each valued on band choices.
5. The reserve is not less than the cash value. The minimum cash value follows Model 805, with Actuarial Guideline 41 for future redeterminations.

A fixed indexed annuity's fund is the floor path of its strategies plus the option value of the indexed credit above it, priced on a flat lognormal index (Actuarial Guideline 35). It is calculated at the valuation date and on anniversaries, and interpolated between.

## 5. VM-20

The records the issue-date rule sends to VM-20 are put in their reserving categories and their exclusion test groups. Each group has its net premium reserve and its exclusion tests. The deterministic and stochastic reserves are calculated where the tests require them. The tests and these two reserves are run twice: after reinsurance ceded, and before it (Section 8.D).

### The net premium reserve

The net premium reserve is calculated per policy on the 2017 CSO loaded table, age nearest birthday (Section 3.C.1). Term and ULSG take the Section 3.C.2.b rate: the calendar-year valuation rate from the Moody's series plus 0.015, at most 125% of it, to the nearest 0.0025. All Other takes the Standard Valuation Law rate.

| Category | Net premium reserve |
|---|---|
| Term | Adjusted gross premiums are 0 in policy year 1, 90% of the guaranteed gross premium in years 2 to 5 and 100% after. Net premiums are a uniform percentage of them, equal at issue to the benefits plus 2.50 per 1,000 of face. Section 3.C.3.b lapse rates apply, with the shock lapse at the end of a level period. Reported as the mean reserve with a due and deferred premium asset. |
| ULSG | The greater, while the guarantee is in effect, of the reserve with no guarantee (Section 3.B.5.d, on Model 585's arithmetic) and the reserve for the guarantee (Section 3.B.5.c, on the funding measures of Section 3.B.1). After the guarantee, the first alone. No due and deferred premium asset. |
| All Other, whole life and endowment | CRVM, with no deficiency reserve. Reported as the mean reserve with a due and deferred premium asset. |
| All Other, universal life types | The product's legacy method on VM-20's table and rate |

Every category is held at least at the Section 3.D floors: the cost of insurance to the next paid-to date for Term and All Other, a month's cost of insurance on the net amount at risk for the universal life types, and the cash surrender value. The policy minimum net premium reserve is the net premium reserve less the credit for reinsurance ceded.

### The deterministic reserve

The deterministic reserve is calculated on scenario 12 for a group that does not pass both exclusion tests (Section 4).

1. The starting assets are the block's holdings, at book value, in the share the starting asset split gives VM-20.
2. The group's liabilities and assets are projected on the prudent-estimate assumptions and VM-20's asset rules (Sections 7 and 9.F). Reinvestment follows the company strategy.
3. The reserve is `starting assets − present value of the assets at the last projected month`. The discount is the portfolio's earned rate, or the borrowing rate in a month whose earned-rate base is too small.
4. The starting assets are scaled until they lie within the collar of Section 7.D.3: at least 98% of the reserve, and at most the largest of 102% of it, the group's net premium reserve less its due and deferred premium asset, and zero.
5. Steps 1 to 4 are repeated with the alternative investment strategy, public non-callable corporate bonds half A and half AA at the company strategy's weighted average life (Section 7.E.1.g). The larger reserve is held, unless the valuation records that the alternative was demonstrated.
6. The allocated PIMR is deducted.

### The stochastic reserve

The stochastic reserve is calculated on the stochastic scenario set for a group that does not pass the stochastic exclusion test (Section 5).

1. The starting assets and the projection are as for the deterministic reserve, with the same collar.
2. Each scenario's reserve is `starting assets + greatest present value of the asset shortfall at any month-end`. The discount is the scenario's 1-year Treasury rate × 1.05. A scenario with no shortfall has a reserve below the starting assets.
3. The stochastic reserve is the average of the worst 30% of the scenario reserves (CTE 70).
4. The alternative investment strategy is run as for the deterministic reserve, and the larger held.
5. The additional amount is added and the allocated PIMR deducted.

Blocks in one stochastic aggregation set are solved together only where one exclusion test group spans them.

### The exclusion tests

| Test | How it is run | What a pass lets the group skip |
|---|---|---|
| Stochastic exclusion ratio test (Section 6.A.2) | Each of the 16 scenarios is solved as the deterministic reserve. The ratio is `(largest reserve of the other 15 − reserve on baseline scenario 9) / present value of benefits on scenario 9`. It passes below 0.06. | The stochastic reserve |
| Deterministic exclusion test (Section 6.B) | The sum of the future valuation net premiums against the sum of the guaranteed gross premiums. It passes when the net premiums are no greater. | The deterministic reserve, if the stochastic test is also passed |

A group may be certified as passing either test instead of being tested. A test the valuation does not run is passed by no group that is not certified. Some business cannot pass the deterministic exclusion test:

- a group holding term never takes it (Section 6.B.1.b);
- a group holding universal life or indexed universal life with a secondary guarantee fails it, unless the guarantee is marked not material;
- indexed universal life may pass the net premium comparison but may not be certified;
- a group fails it where its prudent-estimate mortality gives a greater present value of future death claims than the CSO, both at the net premium reserve's valuation rate with no lapse. The test's net premiums are on the CSO.

A group that does not pass the stochastic exclusion test is treated as failing the deterministic one (Section 6.B.1.a).

### The minimum reserve

The minimum reserve is calculated for each exclusion test group and reserving category (Section 2.A).

| Item | Amount |
|---|---|
| Deterministic and stochastic reserves taken | The larger of those calculated, or the one calculated |
| Excess | The reserve taken, less `net premium reserve − due and deferred premium asset`, and not below zero |
| Minimum reserve | `sum of policy minimum net premium reserves + excess` |

In a group of two or more categories, each category's own deterministic reserve is calculated, and the group's is allocated to the categories in proportion to them (Section 4.C). Each category's stochastic reserve is calculated on its own (Section 5.G). The additional amount and the PIMR are split between categories by net premium reserve.

Each category's reserve is allocated to its policies in proportion to their minimum net premium reserves (Section 2.C). The excess goes only to the policies of the group that produced it. The policies' reserves sum to each block's VM-20 reserve, and the categories sum to the entity's.

## 6. Records not valued

A record that no method in this version can value is left out of its chapter, and the rest of the valuation runs without it. It is never valued at zero. Covered business shows, for each entity, the records valued on each chapter and those not valued, counted by reason with their issue dates. The page's Results section has one note that leads there.

The reasons include:

- extended term insurance, and a term rider attached to a base policy;
- term under VM-20 with a cash surrender value from issue;
- a universal life death benefit option the projection does not carry, or no guaranteed cost of insurance table;
- a secondary guarantee test that includes policy loans, a shadow account design Actuarial Guideline 38 does not support, or Method II;
- a fixed indexed annuity strategy on specified term returns, and an indexed universal life strategy the option pricer does not price;
- a lifetime income rider whose income or roll-up grows with credited interest;
- a jumbo payout annuity under VM-V, and a joint payout annuity with a refund and a reduced survivor payment;
- an annuity that VM-22 must value, and business crediting on an index with no scenario column under VM-20.

New sales are not valued. Other attached riders are left out of the reserve, and the base policy is valued.

A reserve that cannot be calculated for want of an input, such as a blank scenario file or Moody's series, is shown as not calculated with its reason. The group's minimum reserve and its policies' allocations are then not calculated either.

## 7. Reinsurance

| Treaty | Legacy formula reserves | VM-20 net premium reserve |
|---|---|---|
| Coinsurance | The ceded reserve at the valuation date | The ceded share of the net premium reserve |
| Yearly renewable term | A one-year term reserve on the ceded net amount at risk at the valuation date, on the band's table and rate. Life products on the net premium methods only. Zero where the band reports terminal reserves interpolated with no unearned premium. | A one-year term reserve on the ceded net amount at risk, on the net premium reserve's mortality and rate (Section 8.B). For ULSG, on the guarantee leg's basis at every duration. |
| Modified coinsurance and funds withheld | No credit | No credit |

Funds withheld is modelled as modified coinsurance. The deterministic and stochastic reserves after reinsurance project every treaty's ceded flows, and those before reinsurance leave them out. The VM-20 credit for reinsurance is the reserve before reinsurance less the reserve after it, and it may be negative.

## 8. What it does not do

- VM-22 is not available. Payout, fixed deferred and fixed indexed annuities issued from 2029 are not valued.
- The issue-date rules that send a record to VM-20 or the legacy formula reserves have not been confirmed against Section II of the Valuation Manual.
- No state's departures from VM-20 are modelled. An entity's jurisdiction is a label.
- Asset adequacy analysis (VM-30), the asset valuation reserve (AVR) and interest maintenance reserve (IMR), risk-based capital, tax reserves and the PBR actuarial report (VM-31) are not calculated.
- GOES scenarios are imported from the published files, never generated. The layout of the stochastic file is taken to be that of the exclusion test file, which has not been checked against a published stochastic file.
- Credibility in the prudent-estimate mortality is typed, not calculated (Section 9.C.5). The margin increases of Section 9.C.6.d and e are not built.
- Section 6.B.5.d's anticipated mortality with margins is not applied in the deterministic exclusion test. Its net premiums are on the CSO. A group fails the test where its prudent-estimate mortality gives a greater present value of future death claims than the CSO, both at the net premium reserve's valuation rate with no lapse.
- The VM-20 net premium reserve takes the band's table as the mortality. Substandard ratings, the Section 3.C.1.g adjustment, preferred structure tables and non-US tables are not modelled.
- For ULSG, the guarantee period is the longest. A shorter period that gives a greater reserve is not searched for.
- The credit for yearly renewable term ceded is not built for the universal life types in the All Other category, nor for any legacy universal life, annuity or payout reserve.
- Life reserves are annual and curtate by default, with premiums on the anniversary whatever the mode. Month-ends are interpolated linearly.
- Future non-guaranteed face growth is not valued. Dividends are not reserved. A negative reserve is held at zero.
- Under Model 830, later segments are net level with no expense allowance. X factors are a flat multiplier, and their qualifying conditions are not tested.
- Actuarial Guideline 4's additional reserve for future guaranteed premium periods on attained-age term is not built.
- Model 585 does not reflect structural changes. The record's current face and premium are taken as those at issue.
- Actuarial Guideline 36 is the CRVM with updated market values only. The implied guaranteed rate and updated average market value methods are not offered.
- Options are priced on one flat rate, volatility and dividend yield per index.
- CARVM tests one partial withdrawal pattern: the free amount each anniversary, followed by surrender or annuitization. Partial annuitization, other payout forms and health waivers are not valued.
- A payout annuity's refunds are paid at the end of the policy year of death. A deferred income annuity has no cash surrender value valued.
- Conversion options do not lengthen the guarantee duration.
- The certifications of option assumptions under Actuarial Guidelines 35 and 36 are the company's. Nothing here provides them.

## 9. How it was checked

Independent calculations recompute the reserves from the in-force file, the bases and the published tables, and compare them with the engine's. They share no code with the engine.

| Reserve | Independent check |
|---|---|
| CRVM and net level life | Whole life, preneed, endowment, participating additions, and level term of one segment under Model 830, at the valuation date and each month-end, with the deferred premium asset and the deficiency reserve |
| Model 585 | Universal life, by component: the guaranteed maturity fund, the expense allowance and each benefit value |
| Actuarial Guideline 38 | Synthetic guarantees each month: segments, deficiency, funding, shadow charges and interpolation |
| Interest-sensitive whole life | Model 585 as fixed premium universal life, at the valuation date and each month-end |
| Indexed universal life | Actuarial Guideline 36 with its own option formula, with and without a market for an index |
| Payout annuity | Seven contracts, including joint lives, a VM-V rate, impaired lives and lump sums. Guideline 9-B's split method and graded interest recomputed on fixed worked examples, including the graded rate held at most 115% of the level rate and the reserves by year, and compared with those examples' amounts. The split method with step-ups has no such example and is compared with the figures of an engine test. |
| CARVM | Four fixed deferred annuities, the market value adjustment under each reading, the lifetime income rider, the change-in-fund basis and their combinations |
| Actuarial Guideline 35 | Analytic values for capped annual point-to-point strategies, and several strategies with a lifetime income rider |
| Model 805 and Actuarial Guideline 41 | The minimum cash value, its rate and redetermination |
| Legacy credit for coinsurance | The ceded share of the reserve on a coinsured whole life line on the legacy basis, at the valuation date and each month-end. It is recomputed from the engine's own reserve before reinsurance, which the CRVM and net level check covers separately. |
| VM-20 net premium reserve | Ten records across Term, ULSG and All Other whole life and endowment, at the valuation date and 600 month-ends, with one yearly renewable term treaty. The universal life types in All Other on their own test lines. |
| VM-20 modelled reserves | One small policy: the deterministic reserve's present value at the earned rate, the stochastic reserve's discount and CTE 70, the stochastic exclusion ratio, the deterministic exclusion test's sums of net and gross premiums, the minimum reserve with Table A and Tables F to I, an additional amount and a PIMR, and the allocation to the policy |
| VM-20 prudent estimate | Every shipped grading and margin cell and every Table K cell against transcriptions of their sources |

Not covered by an independent check:

- Model 830 with more than one segment, a post-level scale or unusual cash values;
- the 1985 endowment test and the tabular cost deficiency reserve;
- the legacy credit for yearly renewable term ceded, and coinsurance in the VM-20 net premium reserve;
- in the modelled reserves: reinsurance, reinvestment, a stochastic exclusion ratio above zero, a binding lower end of the collar, the alternative investment strategy and the split by category.

The reserves of the full-size test valuation are not independently recomputed.

Last reviewed: 2026-11-25, 0.1.0.
