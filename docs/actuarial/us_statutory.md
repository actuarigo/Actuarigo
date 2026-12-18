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
| Projection steps | Monthly, each month's cash flows at the middle of the month. A valuation date, horizon, time step or cash flow timing in the model's own projection file or in a projection's file is not read. |
| Legacy and VM-20 net premium reserves | Calculated at each policy anniversary from issue, and reported at the month-end by the band's timing convention |
| Rates of death within a policy year | Uniform over the year for the life reserves. A constant force for deferred annuities. Either, as the band chooses, for payout annuities. |
| Deaths in the VM-20 net premium reserve | Paid immediately: each death benefit is valued × `valuation rate / ln(1 + valuation rate)` |
| Lapses in the VM-20 term net premium reserve | At the end of each policy year, after its deaths and before the next premium |

A close is made, signed off, re-opened and checked as on the [EBS](ebs.md#8-closes-and-sign-off) valuation, and its [analysis of change](ebs.md#9-the-analysis-of-change) has the same steps, with one difference. The economic change is one step, Economic and market changes, which takes the chosen close's interest rate scenarios and market data together.

Each run of a close writes a results workbook in the close's folder, as on the EBS valuation. It has a cover, then a tab for each table: Statutory reserve, VM-20 by group, Exclusion tests, Alternative strategy, VM-20 by block, Analysis of change and Notes, as the close has them. Totals and differences are formulas. Open in Excel and Show in folder, at the foot of Results and of the Analysis of change, open it.

## 2. Which product on which basis

Life products issued from 1 January 2020 are valued under VM-20. Those issued from 1 January 2017 to 31 December 2019 are valued under VM-20 only for an entity that elects it, and on the legacy formula reserves otherwise. Earlier issues are on the legacy formula reserves. Preneed is always on the legacy formula reserves.

Annuities issued before 1 January 2026 are on the legacy formula reserves. VM-22 is not available in this version. Annuities issued from 2026 to 2028 stay on legacy formula reserves by default. Covered business does not offer an early VM-22 election. If an early election is already set in the valuation file, the affected records are counted but not valued. Annuities issued from 1 January 2029 are not valued.

| Product | Legacy formula reserve | VM-20 category and net premium reserve |
|---|---|---|
| Term | Commissioners' Reserve Valuation Method (CRVM) for issues before 2000, Model 830 from 2000 | Term: Section 3.B.4 |
| Whole life, endowment | CRVM or net level | All Other: CRVM on VM-20's mortality table (Section 3.B.6) |
| Preneed | CRVM or net level | Not valued: preneed stays on the legacy formula reserves |
| Universal life without a secondary guarantee | Model 585 | All Other: Model 585 on VM-20's mortality table |
| Universal life with a secondary guarantee | The greater of Model 585 and Model 830 Section 7 with Actuarial Guideline 38, Method I | ULSG: Section 3.B.5 |
| Indexed universal life | Actuarial Guideline 36, CRVM with updated market values on Model 585. With a secondary guarantee, the greater of that and Model 830 Section 7 with Actuarial Guideline 38. | Without a guarantee, All Other: the legacy method on VM-20's mortality table. With one, ULSG: Section 3.B.5, except that once both of its group's modeled reserves are excluded, the minimum reserve holds the All Other net premium reserve (Section 3.B.6). The exclusion tests use Section 3.B.5. |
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
| Liabilities, legacy | Nothing is entered here. Each product's reserve basis is the settings file named on its Valuation settings, under Legacy US statutory reserve › Settings file, with bands by issue date: the valuation mortality table, the valuation interest rate and the method options. | The product's legacy records are not valued, with the reason that no legacy reserve basis is given |
| Liabilities, VM-20 net premium reserve | The Moody's monthly average yields, and the starting year with its rates by length of guarantee (10 years or less, over 10 up to 20, over 20), each a decimal from 0 to 0.20 | No net premium reserve if the Moody's series or starting year is blank. Each blank starting rate is zero. |
| Liabilities, VM-20 prudent estimate | One of the model's sensitivities, holding the mortality grading and the lapse and expense margins | Each product's own assumptions, with no margins |
| Liabilities, exclusion test groups | Which blocks are tested together. Whether each test is run. Each group's certification under each test. Whether a group's secondary guarantee is material. | Each reserving category in each block is its own group. Both tests run. No group is certified. A secondary guarantee is material. |
| Liabilities, stochastic reserve aggregation | Sets of blocks whose stochastic reserve is calculated together | Each exclusion test group alone |
| Liabilities, amounts by group | The additional amount for the stochastic reserve, and the allocated pre-tax interest maintenance reserve (PIMR) | 0 |
| Assets | NAIC Table A for the close. How a block's starting assets are split between its legacy and VM-20 records: by statutory reserve, by present value of liabilities at a curve, or by typed shares. | Table A's part of the default cost is zero. The split is by statutory reserve. The split by present value of liabilities falls back to statutory reserve while its curve is blank. |
| Reinvestment | NAIC Tables F and G and Tables H and I for the close. Whether the alternative investment strategy is run. The company strategy is each block's own. | Each block's own spreads, and the default cost's spread part is zero. Both strategies run and the larger reserve is held. |
| Scenarios and rates | The close's three scenario files: the 16 exclusion test scenarios, scenario 12 for the deterministic reserve, and the stochastic set. The index scenarios. For each named index, the scenario file's column it reads. For indexed universal life, a risk-free rate and each index's volatility and dividend yield. | The test or reserve that reads a blank file is not calculated. A line whose VM-20 records hold funds in, or put premium into, a strategy on an index with no column is not valued under VM-20. A strategy no such record uses needs no column. An index with no market is held at its floor with no option cost. Index scenarios: a flat index, 0% returns. |

If the Moody's series does not contain the starting year, the net premium reserve is not calculated, and the close names the starting year and the series. With a series named, an out-of-range starting rate is reported when the valuation file is read, with the affected duration band.

The product's Reserve method, on the same Valuation settings, is what a projection holds. The valuation does not read it, except for the ceded reserve in a reinsured product's cash flows (a modified coinsurance adjustment, a funds withheld balance or a coinsurance reserve credit) when the product has no settings file.

Index scenarios is the index scenario set the valuation's indexed products credit from, as on the [EBS](ebs.md#22-inputs-by-page-section) valuation. A valuation never takes index scenarios from the model or from a projection, and a blank is a flat index with 0% returns. The VM-20 runs on the three prescribed scenario files keep those files' own index paths, read from the column each named index is given.

A new close starts with the previous close's NAIC tables, index scenarios, option pricing inputs and curve for the starting asset split, to be replaced for the new date. The three scenario files start blank.

Shipped with the model, each labeled with its source:

- valuation mortality tables: the 1980 CSO and CET, the 2001 CSO, the 2017 CSO loaded, the 1983 Table a, the Annuity 2000 table, the 2012 IAM period table with Scale G2, and the 2015 preneed basic table;
- the 2015 VBT, an industry table a prudent estimate may grade toward;
- VM-20's mortality grading (Section 9.C.7) and margin tables, read when a prudent estimate is built;
- the shock lapse table of the VM-20 term net premium reserve (Section 3.C.3.b);
- Table K, the conversion of agency ratings and NAIC designations to principle-based reserving (PBR) credit ratings (Section 9.F.3).

Typed in by the user: the Moody's series and starting rates, NAIC Tables A and F to I each quarter, the Generator of Economic Scenarios (GOES) scenario files, the VM-V rate components, and any valuation rate given as a fixed number or a table. The prescribed rate formulas are built: the life valuation rate, the life nonforfeiture rate, the annuity valuation rate, the payout annuity rate before 2018, VM-V from 2018, and the Model 805 nonforfeiture rate.

## 4. The legacy reserves

Each record in the legacy chapter is valued on its product's own reserve basis, whatever the product's Reserve method. Its band is the one whose issue dates cover the record's issue date. The reserve is taken at the valuation date, before reinsurance and after the credit for reinsurance ceded. Every method values guaranteed benefits only, on the band's mortality and interest. The experience assumptions are not used.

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
5. At each month-end the adjacent terminal reserves are interpolated and the unearned part of the paid installment is added. A return of premium, and a limited death benefit's refund of premiums, take the record's premiums paid from the valuation month on, as the projection pays them. The net premiums and the CRVM allowance stay on the premium schedule. Under the mean option, the reserve is half the sum of the opening terminal reserve, the year's annual net premium and the closing terminal reserve. That mean holds through the month-end that ends the policy year. A separate option adds the deferred premium asset and is off by default.
6. Where gross premiums are below net premiums, the deficiency reserve uses the basic reserve's month-end weights, without adding unearned premium on the shortfall. The Section 5B 1985 endowment test compares the original and shortened reserves at each relevant anniversary before month-end timing. Where the assumed ending date is maturity, the test takes the endowment benefit plus the cash value then available, not the greater of the two. The band sets whether the 0.15 reduction is before or after the 19-pay cap. For the immediate payment of claims adjustment on an endowment, only the portion attributable to deaths is adjusted. The cash value floor is applied after the other adjustments.

On a participating line with reversionary bonuses, the bonus reserve values the bonus paid on death times the graded share of the face, as the projection pays it. Paid-up additions bought by a dividend scale are not graded.

If the projection still has whole life or preneed policies after the statutory mortality table ends, their legacy reserve holds the full face amount. When a band converts an ultimate table from age last birthday to age nearest birthday, adjacent rates are averaged. The rate just beyond the original table is one, and the converted table ends with a rate of one.

### Term under Model 830

Term issued from 2000 is valued under Model 830 unless its band turns it off. The guaranteed gross premiums run to the end of all cover, including a guaranteed post-level scale. The issue valuation interest rate uses that full guaranteed period, even beyond the mortality table. A separately configured nonforfeiture table still uses the level term. A return of premium is valued on the scheduled premiums, not the record's premiums paid.

1. A segment ends when the ratio of successive guaranteed gross premiums exceeds the adjusted valuation mortality ratio. The mortality ratio is floored at 1, including when the optional adjustment is blank or 0. The adjustment can be up to 0.01.
2. The segmented reserve values the first segment by the band's method. In each later segment, net premiums are a uniform share of guaranteed gross premiums, with no first-year expense allowance.
3. The unitary reserve values the whole policy by the band's method.
4. A policy with unusual cash values has the Section 6D reserve.
5. The basic reserve is the greatest of the three and not less than the tabular cost of insurance over the remaining period. Under mean timing, the annual cost is prorated over the remaining policy year. With interpolated timing, it is prorated to the next premium due date. For issues from 2004, that floor uses ultimate mortality. Under mean timing, the reserve is half the sum of the adjacent terminal reserves and the year's annual net premium.
6. If a deferred premium asset is calculated, it comes from the reserve that wins before the tabular minimum, the first on a tie. Its net premium is weighted by the fraction of installments not yet due and shown separately.
7. With the deficiency option, gross premiums below net premiums in future segments also contribute, on the band's X factors. If the unitary method sets the basic reserve, its net premium schedule is used for the deficiency.

### Universal life, interest-sensitive whole life and indexed universal life

Model 585 rolls the guaranteed fund annually on guaranteed charges and credits, with deaths at year-end. On flexible-premium policies, the guaranteed maturity premium is paid at the start of every year to maturity, even if experience premiums end sooner. The guaranteed maturity premium is solved, and the funding ratio is the account value over the guaranteed maturity fund, at most 1. Where a binding corridor makes the guaranteed fund rise through the face and fall back before maturity, the guaranteed maturity premium is the lowest level premium that matures the policy. The reserve is the prorated net level reserve less the prorated CRVM allowance, and not less than the Section 5B alternative minimum. Month-ends between anniversaries are interpolated on the month-end account value.

| Step in the guaranteed policy year | Amount |
|---|---|
| Premium load and fixed charges | Deducted before the percentage charge is assessed on the resulting positive fund |
| Cost of insurance | Charged on the guaranteed death benefit less the discounted year-end fund. Any corridor enhancement to the charge uses the start-of-year fund. With the specified amount plus fund death benefit, a negative guaranteed year-end fund pays the face alone. |
| Interest | Applied after charges |

Interest-sensitive whole life is fixed premium universal life under Model 585. Its funding ratio is 1 and its guaranteed maturity premium is the scheduled premium. A level death benefit is at least the fund times the contract's death benefit factor, as in the projection. The present value of any paid-up death benefits already bought is added to each Model 585 candidate before the zero floor.

Indexed universal life credits each indexed account at its floor plus the option cost of the credit above it. The option is priced on a flat market and accumulated to the end of the term at the valuation rate. Issue-date net premiums and guaranteed maturity funds use the issue allocation. At each month-end, guaranteed benefits use the allocation and term progress then observed. The current term's option credit is included in the policy year in which that term ends. The reserve is not less than the Model 585 reserve with no indexed benefit. The hedge cash flows do not enter it.

For issues from the adoption date, 1 January 2000 unless the band gives another, a secondary guarantee adds Model 830 Section 7: a term reserve on the guarantee's minimum premiums, with its basic and deficiency reserves replaced by Actuarial Guideline 38 Method I. Each secondary guarantee is valued on its own and the greatest is held. A policy with both a shadow account and a premium test is valued on a Method I design 1 or design 2 filing, the shadow account on design 1 and the premium test on design 2. The reserve is the greater of that and the Model 585 reserve. Earlier issues hold the Model 585 reserve alone. The guarantee's end, to an age or for a number of policy years, may differ by policy. A policy whose end is blank or 0 has no guarantee, in the reserve as in the projection.

### Payout annuities

The reserve is the present value of the future guaranteed payments: certain payments at interest only, and life-contingent payments at interest and valuation mortality. It adds the refunds and any deferral death benefit. Each annuitant state (both lives, either life, the certain period, the refund period) is valued by a monthly backward recursion. The months valued reach every guaranteed payment on the contract's own schedule, including a deferral given in months and an installment refund whose declining payments take longer to return the premium. A payment due on the first of a month is in the reserve at the end of the month before. Generational mortality uses the calendar year at each policy anniversary and holds the annual rate until the next anniversary.

The rate is the Standard Valuation Law's payout rate for issues before 2018 and VM-V's non-jumbo rate from 2018, locked at the contract's rate year. Actuarial Guideline 9 tests which rate a contract takes. On VM-V, a contract that fails the immediate annuity test, a deferred income annuity, takes the VM-V quarterly rate of its bucket when the band gives no deferred valuation rate. Guidelines 9-A and 9-C give impaired lives a constant extra rate of death, solved at issue. Guideline 9-B values a contract that fails the test by the block test, then the split method or graded interest, as the band chooses.

### Fixed deferred and fixed indexed annuities

CARVM values each benefit stream the contract guarantees and holds the greatest present value. The streams start from the guaranteed fund, with no future premiums. Surrender is tested at the valuation date and at later anniversaries. Immediate annuitization is tested only at issue or on a contract anniversary.

The streams run for the band's number of years from the valuation point. On a contract with a maturity date, they run to exact maturity instead, sooner or later than that, and a fixed indexed annuity's to the last anniversary before maturity. The maturity benefit is the account value, or the minimum cash value if greater, with no surrender charge and no market value adjustment.

1. The guaranteed fund is credited at the declared rate through the current guarantee, then at the contractual floor. The full month's credit comes before one twelfth of the annual policy fee and any rider fee.
2. The streams include surrender, a whole life annual annuity due on the contract's purchase basis, and a free partial withdrawal followed by either. Future elections are tested at contract anniversaries. A modeled partial withdrawal also reduces the rider base where it exceeds the rider's permitted withdrawal.
3. Surrenders and withdrawals are discounted at the surrender rate for the plan type and guarantee duration. Annuitizations, and deaths by default, are discounted at the Plan A rate.
4. A market value adjustment, a single-life lifetime income rider and the change-in-fund basis are each valued on band choices. For current and future surrender candidates, the market value adjustment is taken as zero, held at its share of the fund at the valuation date, or set at the bound most favorable to the contract holder, as the band chooses.
5. At each valuation point, the valuation date and each month-end, the reserve is not less than the cash value the contract pays on a surrender then. With a market value adjustment, that cash value takes the adjustment at that point and is at least the minimum cash value. The floor only raises a reserve. At a renewing guarantee boundary, the new adjustment period is used. The minimum cash value follows Model 805, with Actuarial Guideline 41 for future redeterminations.

When generational mortality is used, the improved annual death rate is based on the calendar year in which the policy year starts. It is rounded to one part per million and held until the next anniversary. Deaths in the initial partial year are valued with constant-force mortality at the end of the benefit interval.

For the lifetime income rider, annual withdrawals are valued in arrears on the projected benefit base and withdrawal status. A partial interval is prorated. Annual payments after the stream horizon are valued as a life annuity in arrears at the Plan A rate.

| Lifetime income rider | How it is valued |
|---|---|
| Start of withdrawals | At a later contract anniversary, or at the valuation point for an owner already eligible |
| Death benefit once withdrawals start | The greater of the fund and the minimum cash value while the fund lasts. Each guaranteed payment reduces the minimum by its amount, and both end when the fund is exhausted. On a fixed indexed annuity, the stream's minimum grows in proportion to the floor path's minimum. |
| Record that has reached its utilization, with no withdrawing share carried | Valued as not yet withdrawing. Only a carried withdrawing share splits the record. |
| Roll-up on credited interest, fixed deferred annuity, valued midyear | The first anniversary's roll-up includes the policy year's months before the valuation date: at the declared rate for months in the guarantee period in progress, at the floor for earlier months |
| Market value adjustment with a withdrawing share, fixed indexed annuity | Each share keeps its own projected cash value, with its adjustment, at the valuation point and later points |

On the change-in-fund basis, each deposit year's part of the fund takes that year's valuation rates. The parts are valued along each stream and added before the greatest is taken. A lifetime income stream's payments after the last point of the grid are discounted at each deposit year's own Plan A rate.

A contract with a market value adjustment of plan type A has cash settlement. Its surrenders are discounted at the Plan A rate with cash settlement: for a guarantee over 10 years on the issue-year basis, the life formula on the lesser of the 12- and 36-month Moody's averages. Its deaths and annuitizations have no cash settlement. On the annuity formula, the extra weight of 0.05 for no rate guarantee on future premiums applies only to a stream with cash settlement.

A fixed indexed annuity's fund is the floor path of its strategies plus the option value of the indexed credit above it, priced on a flat lognormal index (Actuarial Guideline 35). It is calculated at the valuation date and on anniversaries, and interpolated between. Strategies with different indexes or term dates are valued separately with their shares of cash value, minimum value and fees. Their highest stream values are added. Fixed accounts and strategies on one index and term can be valued together, and each such strategy keeps its own balance through later terms, moved by its own credit.

The cash value floor of step 5, with a market value adjustment, holds for it too. The hedge cash flows do not enter the reserve. Deaths use the benefit at the ending anniversary and are valued there. Constant-force mortality applies in the first partial year. In a future withdrawal stream with a fund left, the minimum value is reduced by the share of account value withdrawn. The accumulation-fund floor for a contract that promises better current purchase rates uses a default expense allowance of 0.07.

Under Actuarial Guidelines 35 and 36, the dividend yield an option is priced on is an annual effective rate:

| Item | Formula |
|---|---|
| Continuous dividend yield | `ln(1 + dividend yield)` |
| Forward index level | `index level × ((1 + risk-free rate) / (1 + dividend yield))^years` |

## 5. VM-20

The records the issue-date rule sends to VM-20 are put in their reserving categories and their exclusion test groups. Each group has its net premium reserve and its exclusion tests. The deterministic and stochastic reserves are calculated where the tests require them. The stochastic exclusion test and these two reserves are run twice: after reinsurance ceded, and before it (Section 8.D). The deterministic exclusion test is run once, on the business before reinsurance ceded (Section 6.B.2.a), and its result serves both.

Before reinsurance, a group calculates every reserve it calculates after reinsurance, as well as those its own tests require:

| Reserve before reinsurance | Calculated where the group |
|---|---|
| Stochastic reserve | Fails the stochastic exclusion test before reinsurance, or after it |
| Deterministic reserve | Fails either stochastic exclusion test, or the deterministic exclusion test |

The exclusion tests before reinsurance are still run and reported as they fall. Where a group passes them and its reserves before reinsurance are calculated because they are required after reinsurance, the minimum reserve before reinsurance has a note that says so.

### The net premium reserve

The net premium reserve is calculated per policy on the band's table, with the matching sex, smoker and underwriting class where present. A preferred class does not establish eligibility or certification. Term and the reserve with a secondary guarantee use the Section 3.C.2.b rate. It is the calendar-year base rate from the Moody's series plus 0.015, at most 1.25 times the base, rounded to the nearest 0.0025. The reserve without a secondary guarantee under Section 3.B.5 uses the base rate under Section 3.C.2.a. All Other takes the Standard Valuation Law rate.

| Category | Net premium reserve |
|---|---|
| Term | Adjusted gross premiums are 0 in policy year 1, 90% of the guaranteed gross premium in years 2 to 5 and 100% after. Net premiums are a uniform percentage of them, equal at issue to the benefits plus 2.50 per 1,000 of face. Section 3.C.3.b lapse rates apply, with the shock lapse at the end of a level period. Reported as the mean reserve with a due and deferred premium asset. |
| ULSG | The greater, while the guarantee is in effect, of the reserve with no guarantee (Section 3.B.5.d, on Model 585's arithmetic) and the reserve for the guarantee (Section 3.B.5.c, on the funding measures of Section 3.B.1). After the guarantee, the first alone. No due and deferred premium asset. |
| All Other, whole life and endowment | CRVM, with no deficiency reserve. Reported as the mean reserve with a due and deferred premium asset. |
| All Other, universal life types | The product's legacy method on VM-20's table and rate. Each month-end is valued on the projection's state then: for indexed universal life, its strategy allocation and term states; for interest-sensitive whole life, its fund and increased sum assured, so paid-up additions bought after the valuation date are valued as paid-up cover. |

For term, if net premiums after a prescribed shock lapse exceed 1.35 times the benefits on a present value basis, the highest ratio is capped. The earlier net premiums are adjusted to restore issue equivalence. The floor to the next paid-to date does not change the mean reserve or the YRT credit timing.

For a secondary guarantee, adjacent anniversary reserves on the current account value determine the reserve without the guarantee. The guarantee leg interpolates the death-only present value and discounts the next anniversary's expense balance. An underfunded guarantee with no catch-up is not valued.

Every category is held at least at the Section 3.D floors: the cost of insurance to the next paid-to date for Term and All Other, a month's cost of insurance on the net amount at risk for the universal life types, and the cash surrender value. For interest-sensitive whole life, the floor's death benefit is the base fund's plus the increased sum assured, under every death benefit option. The policy minimum net premium reserve is the net premium reserve less the credit for reinsurance ceded.

### The deterministic reserve

The deterministic reserve is calculated on scenario 12 for a group that does not pass both exclusion tests (Section 4).

1. The starting assets are the block's holdings, at book value, in the share the starting asset split gives VM-20.
2. The group's liabilities and assets are projected on the prudent-estimate assumptions and VM-20's asset rules (Sections 7 and 9.F). Reinvestment follows the company strategy.
3. The reserve is `starting assets − present value of the assets at the last projected month`. The discount is the borrowing rate in a month whose earned-rate base is too small, and otherwise the portfolio's net asset earned rate (Section 7.H.2):

   | Item | Formula |
   |---|---|
   | Monthly discount rate | `(net investment income + realized gains and losses that month) / total assets at the start of the month` |
   | Total assets | `book value of the bonds + accrued interest + cash`, whether or not the cash earns interest |

   Realized gains and losses are recognized in income in the month they occur.
4. The starting assets are scaled until they lie within the collar of Section 7.D.3: at least 98% of the reserve, and at most the largest of 102% of it, the group's net premium reserve less its due and deferred premium asset, and zero. Both the starting assets and the reserve are taken less the allocated PIMR for this comparison.
5. Steps 1 to 4 are repeated with the alternative investment strategy (Section 7.E.1.g). Every reinvestment buys public non-callable corporate bonds, half at PBR credit rating 6 (A) and half at PBR credit rating 3 (AA), with semiannual coupons. Their term is the weighted average life of the company strategy's reinvestment assets, purchase universe included, in whole coupon periods. Where the company strategy's weights change by projection year, the first year's weights are used. The bonds take the spreads, default costs and investment expense of the company's asset rules. The larger reserve is held, unless the valuation records that the alternative was demonstrated.
6. The allocated PIMR is deducted.

A segment that reinvests nothing has the company strategy as its alternative. A segment whose strategy reinvests but puts no weight on any reinvestment asset does not run the alternative: the company strategy's reserve is used, and the group's notes say why.

### The stochastic reserve

The stochastic reserve is calculated on the stochastic scenario set for a group that does not pass the stochastic exclusion test (Section 5).

1. The starting assets and the projection are as for the deterministic reserve, with the same collar.
2. Each scenario's reserve is `starting assets + greatest present value of the asset shortfall at any month-end`. Each month is discounted at that month's 1-year Treasury rate × 1.05, compounded as an annual effective rate. A scenario with no shortfall has a reserve below the starting assets.
3. The stochastic reserve is the average of the worst 30% of the scenario reserves (CTE 70).
4. The alternative investment strategy is run as for the deterministic reserve, and the larger held.
5. The additional amount is added and the allocated PIMR deducted.

The blocks of one stochastic reserve aggregation set are solved as one pool for each reserving category, across the exclusion test groups they are in. Groups that pass the stochastic exclusion test add nothing to the pool. Each group's stochastic reserve is its blocks' part of the pool's, in proportion to the blocks' own reserves at the pool's answer, or in equal parts when those sum to zero or less. The parts add up to the pool's reserve. The collar's upper end reads the pool's own net premium reserve. The blocks of an exclusion test group that no set lists are solved together, as that group.

### The exclusion tests

| Test | How it is run | What a pass lets the group skip |
|---|---|---|
| Stochastic exclusion ratio test (Section 6.A.2) | Each of the 16 scenarios is solved as the deterministic reserve. The ratio is `(largest reserve of the other 15 − reserve on baseline scenario 9) / present value of benefits on scenario 9`. It passes below 0.06. | The stochastic reserve |
| Deterministic exclusion test (Section 6.B) | The sum of the valuation net premiums against the sum of the guaranteed gross premiums, over every future policy year, including those after the projection horizon. It passes when the net premiums are no greater. | The deterministic reserve, if the stochastic test is also passed |

For universal life with two reserve legs, the deterministic exclusion test uses the larger annual valuation net premium while both schedules are in range. The comparison sets lapse to zero.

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

In a group of two or more categories, each category's own deterministic reserve is calculated, the larger of the company strategy's and the alternative's, and the group's is allocated to the categories in proportion to them (Section 4.C). If any category's own deterministic reserve is not calculated, the group's minimum reserve is not calculated. If the categories' own reserves sum to zero, the group's is allocated by net premium reserve. Each category's stochastic reserve is calculated on its own (Section 5.G). The additional amount and the PIMR are split between categories by net premium reserve.

Each category's reserve is allocated to its policies in proportion to their minimum net premium reserves (Section 2.C). The excess goes only to the policies of the group that produced it. The policies' reserves sum to each block's VM-20 reserve, and the categories sum to the entity's.

## 6. Records not valued

A record that no method in this version can value is left out of its chapter, and the rest of the valuation runs without it. It is never valued at zero. Covered business shows, for each entity, the records valued on each chapter and those not valued, counted by reason with their issue dates. Results shows one note per exclusion, even when it applies to several records, with a link to Covered business.

The reasons include:

- a product on the legacy formula reserves with no settings file: "no legacy reserve basis is given";
- extended term insurance: a policy on it, or a premium-paying policy that can still elect it. A single premium or fully paid-up policy on such a line is valued;
- a term rider still in force attached to a base policy;
- term under VM-20 with any nonzero scheduled cash surrender value from issue through the period that can be checked;
- a universal life death benefit option the projection does not carry, or no guaranteed cost of insurance table;
- a secondary guarantee test that includes policy loans, a shadow account design Actuarial Guideline 38 does not support, or Method II;
- a fixed indexed annuity strategy on specified term returns, and an indexed universal life strategy the option pricer does not price;
- a fixed indexed annuity or indexed universal life strategy that credits its option budget, under Actuarial Guidelines 35 and 36;
- a lifetime income rider whose income grows with credited interest, and a fixed indexed annuity's rider whose roll-up follows its indexed credits;
- a jumbo payout annuity under VM-V, and a joint payout annuity with a refund and a reduced survivor payment;
- an annuity that VM-22 must value;
- under VM-20, a line whose VM-20 records hold funds in, or put premium into, a strategy on an index with no scenario column.

Legacy payout annuities with no effective reserve basis are counted as not valued. If a whole block or entity is not valued, its reserve amount is left blank.

New sales are not valued. Other attached riders are left out of the reserve, and the base policy is valued.

A reserve that cannot be calculated for want of an input, such as a blank scenario file or Moody's series, is shown as not calculated with its reason. The group's minimum reserve and its policies' allocations are then not calculated either.

## 7. Reinsurance

| Treaty | Legacy formula reserves | VM-20 net premium reserve |
|---|---|---|
| Coinsurance | The ceded reserve at the valuation date | The ceded share of the net premium reserve |
| Yearly renewable term | A one-year term mean reserve on the ceded net amount at risk at the valuation date and each month-end, on the band's table and rate. The direct reserve timing does not change it (SSAP No. 61 paragraph 37). At an anniversary the new policy year's mortality applies. Life products on the net premium methods only. | A one-year term reserve on the ceded net amount at risk, on the net premium reserve's mortality and rate (Section 8.B). For ULSG, on the guarantee leg's basis at every duration, with the year's deaths paid immediately as in the net premium reserve. |
| Modified coinsurance and funds withheld | No credit | No credit |

The legacy credit for yearly renewable term at a month-end is on the ceded net amount at risk at the end of that month. Its one-year term benefit takes the same return of premium and refund benefits as the direct reserve.

A yearly renewable term treaty may be marked as having rates that are not guaranteed (Rates are not guaranteed, on the treaty's page). A VM-20 group that cedes only to such treaties holds its deterministic and stochastic reserves before reinsurance, less the treaties' credit: its net premium reserve before reinsurance less after it (Section 8.C.18). For a group that cedes to such a treaty and to any other treaty, the modeled reserves after reinsurance are not calculated.

Funds withheld is modeled as modified coinsurance. The deterministic and stochastic reserves after reinsurance project every treaty's ceded flows, and those before reinsurance leave them out. The VM-20 credit for reinsurance is the reserve before reinsurance less the reserve after it, and it may be negative.

## 8. What it does not do

- VM-22 is not available. Payout, fixed deferred and fixed indexed annuities issued from 2029 are not valued.
- The issue-date rules that send a record to VM-20 or the legacy formula reserves have not been confirmed against Section II of the Valuation Manual.
- No state's departures from VM-20 are modeled. An entity's jurisdiction is a label.
- Scenario reduction (Section 2.G), hedging programs (Section 7.K) and revenue sharing (Section 9.G) are not built.
- Asset adequacy analysis (VM-30), the asset valuation reserve (AVR) and interest maintenance reserve (IMR), risk-based capital, tax reserves and the PBR actuarial report (VM-31) are not calculated. No annual statement exhibits or schedules are produced, such as Exhibits 5, 7 and 8 and Schedules S and D.
- The credit for reinsurance does not apply the rules for unauthorized or certified reinsurers (Models 785 and 786).
- GOES scenarios are imported from the published files, never generated. The layout of the stochastic file is taken to be that of the exclusion test file, which has not been checked against a published stochastic file.
- Credibility in the prudent-estimate mortality is typed, not calculated (Section 9.C.5). The margin increases of Section 9.C.6.d and e are not built.
- One mortality improvement scale serves both historical improvement to the valuation date and future improvement in the prudent estimate. Setting future improvement to zero also removes historical improvement (Sections 9.C.2.h, 9.C.3.g and 9.C.7.f).
- In the stochastic reserve, shortfalls are observed at every month-end, and each month is discounted at that month's 1-year Treasury rate × 1.05, not at the rate at the start of each projection year (Sections 5.B.1 and 7.H.4). The GOES rates are bond-equivalent yields and are compounded as annual effective rates: about 0.0004 of difference at a rate of 0.04.
- The maximum net spread adjustment (Section 9.F.1.c) uses the eligible opening holdings with an option-adjusted spread. Each spread is reduced by the baseline cost, spread-related cost and annual investment expense. The weight is the opening book value times the lesser of the weighted average life and three years. The threshold is the PBR 9 current spread less its baseline cost, spread-related cost and 0.001 expense. The PBR 9 rates are read at the simple average of the eligible holdings' weighted average lives. The adjustment is the weighted mean net spread less that threshold, floored at zero.
- A portfolio rated in NAIC designations whose spreads are its own table by designation, not VM-20's, cannot run the alternative investment strategy: its PBR credit rating 3 bonds have no spread, and the valuation stops.
- Section 6.B.5.d's anticipated mortality with margins is not applied in the deterministic exclusion test. Its net premiums are on the CSO. A group fails the test where its prudent-estimate mortality gives a greater present value of future death claims than the CSO, both at the net premium reserve's valuation rate with no lapse.
- The VM-20 net premium reserve takes the band's table as the mortality. Substandard ratings and the Section 3.C.1.g adjustment are not modeled. No separate eligibility or certification test is applied to the band's mortality table.
- For ULSG, the guarantee period is the longest. A shorter period that gives a greater reserve is not searched for.
- The credit for yearly renewable term ceded is not built for the universal life types in the All Other category, nor for any legacy universal life, annuity or payout reserve. For ULSG it is an unearned premium reserve on an annual premium, whatever the treaty's premium mode.
- Life reserves are annual and curtate by default, with premiums on the anniversary whatever the mode. Month-ends are interpolated linearly.
- Under Model 830 and in the VM-20 term net premium reserve, a return of premium is valued on the scheduled premiums, not the record's premiums paid.
- Future non-guaranteed face growth is not valued. Dividends are not reserved. A negative reserve is held at zero.
- Under Model 830, later segments are net level with no expense allowance. X factors are a flat multiplier, and their qualifying conditions are not tested.
- Under Model 830, after the first segment, an attained age below the valuation table's first ultimate age takes the ultimate rate at that first ultimate age: 25 on the shipped 2001 and 2017 CSO tables. This reaches juvenile issues with an early segment break. The run log notes it once per band.
- Actuarial Guideline 4's additional reserve for future guaranteed premium periods on attained-age term is not built.
- Model 585 does not reflect structural changes. The record's current face and premium are taken as those at issue.
- Actuarial Guideline 36 is the CRVM with updated market values only. The implied guaranteed rate and updated average market value methods are not offered.
- Actuarial Guideline 35 is CARVM with updated market values only. The market value reserve method, the Black-Scholes projection method and the enhanced discrete method are not offered.
- VM-20 indexed options use one flat risk-free rate for the close. Each index has its own flat implied volatility and dividend yield.
- CARVM tests one partial withdrawal pattern: the free amount each anniversary, followed by surrender or annuitization. Partial annuitization, other payout forms and health waivers are not valued.
- On a contract with no maturity date, the CARVM streams run for the band's number of years from the valuation point. A benefit after that is not tested, and the valuation does not say so. A band's number of years that reaches past the last benefit has every benefit tested.
- What a market value adjustment is worth in a future guaranteed stream is an open question, settled only by the band's choice. The floor at the cash value payable settles the valuation point alone.
- With a lifetime income rider, an income start at the valuation point is tested only for an owner already eligible.
- A payout annuity's refunds are paid at the end of the policy year of death. A deferred income annuity has no cash surrender value valued. An installment refund whose payments would not return the premium within 150 years is refused, with a message naming the limit.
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
| CARVM | Four fixed deferred annuities, the market value adjustment under each reading with the floor at the cash value payable, the lifetime income rider, the change-in-fund basis and their combinations |
| Actuarial Guideline 35 | Analytic values for capped annual point-to-point strategies, several strategies with a lifetime income rider, and a market value adjustment, including a case where the floor at the cash value payable binds |
| Model 805 and Actuarial Guideline 41 | The minimum cash value, its rate and redetermination |
| Legacy credit for yearly renewable term | Opening and two month-end credits on a Model 830 term contract, compared with the one-year term mean computed from its ceded amount at risk and valuation mortality |
| Legacy credit for coinsurance | The ceded share of the reserve on a coinsured whole life line on the legacy basis, at the valuation date and each month-end. It is recomputed from the engine's own reserve before reinsurance, which the CRVM and net level check covers separately. |
| VM-20 net premium reserve | Ten records across Term, ULSG and All Other whole life and endowment, at the valuation date and 600 month-ends, with one yearly renewable term treaty. The universal life types in All Other on their own test lines. |
| VM-20 modeled reserves | One small policy: the deterministic reserve's present value at the earned rate, the stochastic reserve's discount and CTE 70, the stochastic exclusion ratio, the deterministic exclusion test's sums of net and gross premiums, the minimum reserve with Table A and Tables F to I, an additional amount and a PIMR, and the allocation to the policy |
| VM-20 prudent estimate | Every shipped grading and margin cell and every Table K cell against transcriptions of their sources |

Not covered by an independent check:

- the full range of unusual cash values and 1985 endowment test cases;
- coinsurance in the VM-20 net premium reserve;
- in the modeled reserves: reinsurance, reinvestment, a stochastic exclusion ratio above zero, a binding lower end of the collar, the alternative investment strategy and the split by category.

The reserves of the full-size test valuation are not independently recomputed.

Last reviewed: 2026-12-15, 0.3.0.
