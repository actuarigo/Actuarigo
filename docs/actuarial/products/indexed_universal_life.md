# Indexed universal life

An indexed universal life policy holds its account value in strategies: fixed strategies that earn a declared rate every month, and index strategies credited at the end of each term from an index return. Premiums go into the strategies, and the cost of insurance and the charges come out of them. Deaths, surrenders, maturities and lapses on an exhausted account value take policies out of force. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.035 is 3.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Strategies | Any number per policy, each its own account. A fixed strategy earns a declared rate monthly. An index strategy is credited at each term end by its method: cap, participation, spread, performance trigger, monthly sum or a specified credit (a credit by policy year, or the option budget grown over the term). |
| Index return | A column of the index scenarios, point to point or as a monthly average, with an optional dividend yield for a total-return index; an index growing at a fixed rate; or a return specified by policy year |
| Renewal of cap, participation rate or spread | Optional, per strategy: set at the start of each term so that the cost of the hedging options equals an option budget |
| Credit multiplier and account value bonus | A multiple of each term's credit, by policy year; an extra annual rate on every strategy, credited monthly |
| Premiums | A scheduled premium, the record's or a share of the face or of the account value by policy year, on a mode, to the end of the premium-paying years or a stop age, times a share of policies paying by policy year |
| Premium allocation | The record's split, else its strategy values' shares, else a default split for a policy with no strategies yet |
| Cost of insurance | Annual or monthly rates per 1,000 of net amount at risk, with a scale, an addition, a table rating and a flat extra; optional guaranteed maximum rates |
| Charges | Premium load (one rate, or split at the target premium), a charge per premium paid, a monthly policy fee, a monthly charge per 1,000 of face, an annual charge on account value; each with an optional guaranteed maximum |
| Where charges come from | Every strategy in proportion to its value, or the fixed strategies first |
| Death benefit | Option A, level face, or option B, face plus account value, at least the account value times a corridor factor |
| Surrender charge | Per 1,000 of face by issue age and policy year, stepping down each year or monthly |
| Partial withdrawals | A share of the account value each policy year |
| Secondary guarantees | One or more: a shadow account, a cumulative premium test or a specified premium test, each to an age, a policy year or for life |
| Lapse on default | When the account value runs out, or the net cash value, with a grace period in whole months |
| Maturity | At an attained age; the account value is paid |
| Policy loans | Each policy's balance at the valuation date, as a standard loan with a collateral account or as a participating loan |
| Option budget | The cost of the options hedging each index term, reported. It is a cash flow only with the hedge. |
| Hedge | Optional. Each index strategy pays its option budget in the month a term starts. It receives the payoff in the month the next term starts, after the policy accounts receive the credit. Its cost and payoff are output columns, and two lines of the financial statements. |
| Riders | Accidental death, term on the insured or on a second life, and claim cost riders such as waiver of premium |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per policy, per 1,000 of face, on premium, on premium up to or in excess of the target premium, on premiums paid to date, on account value, or on the indexed or the fixed strategies' account value, for the policy years given. Commissions on premium are split at the target premium. Commission chargebacks on death and surrender. |
| Surrenders | By policy year, with a shock at an anniversary and an optional dynamic lapse adjustment for the gap between a market rate and the fixed strategies' declared rate |
| Reinsurance | Coinsurance, modified coinsurance and yearly renewable term. Funds withheld is projected as modified coinsurance. |
| New business | From a sales plan, each policy issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per policy, or per group of identical policies. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | Select the rates in the mortality and cost of insurance tables |
| Plan code, underwriting class and smoker status | Let an assumption vary by them |
| Policies per record | Policies in the record. Blank: 1. |
| Face amount | Per policy, at the valuation date |
| Death benefit option | A or B. Blank: A. |
| Premium, premium mode and premium-paying years | The scheduled premium per payment, per policy |
| Premium by policy year | Optional. The scheduled premium per payment in each policy year, the last repeating. Blank: the premium, scaled by the assumptions. |
| Premium pattern | Optional. Planned: the scheduled premium. Minimum: the minimum or specified premium of the longest-lasting premium guarantee still in force. Blank: planned. |
| Index strategies and strategy values | The strategies held, by name, and the account value per policy in each. Blank strategies: the default premium allocation, every strategy at 0. |
| Account value | Per policy. Blank: the sum of the strategy values. |
| Strategy current rates | Optional. Each strategy's cap, participation rate, spread, trigger rate, monthly cap, credit or declared rate for the term in progress. Blank: from the assumptions. |
| Months into the term | Optional. Months of the term in progress already run. Blank: counted from the issue date. |
| Index returns to date | Optional. Each index strategy's return from the start of the term in progress to the valuation date. Blank: 0. |
| Premium split by strategy | Optional. Each strategy's share of new premiums. |
| Target premium | Annual, per policy, for commissions and a premium load split at target. Blank: 0, all premium is above target. |
| Surrender charge face and face at issue | Optional. The faces the surrender charge per 1,000 and a charge per 1,000 of initial face apply to. Blank: the face. |
| Secondary guarantee fields | Optional. Each guarantee's status, shadow account value, premiums paid and premiums due at the valuation date. Blank: active, and rebuilt from issue. |
| Specified premium | Optional. The annual specified premium per policy, for a specified premium guarantee whose assumptions give none |
| Guarantees lost and guarantees failing | Optional. The guarantees lost before the valuation date while others hold, and the annually tested guarantees that failed their last anniversary test and may pass again. Blank: none. |
| Loan balance and loan rate | Optional. The balance per policy, with interest added. Blank: no loan; the loan rate in the assumptions. |
| Loan collateral | Optional. A standard loan's collateral per policy, in the account value. Blank: the loan balance. |
| Months in default, fees and cost of insurance in arrears | Optional. A policy within its grace period at the valuation date: the months it has been in default, and the charges carried unpaid. Blank: not in default. |
| Guarantee deficit | Optional. Charges carried per policy while a guarantee held the policy at a zero account value. Blank: 0. |
| Average so far, months averaged and average start level | Optional. A monthly average strategy's position in its term at the valuation date. Blank: none. |
| Riders and rider amounts | Optional. The riders attached, by name |

The valuation date is the last day of a month. A valuation date on any other day is refused. The first projected month starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused. New policies come only from a sales plan. A premium due in a policy month that began on or before the valuation date is in the record and is not projected.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | Face and death benefit option; corridor (the guideline premium test's factors, none, or a table by attained age); discount rate of the net amount at risk; the account value the net amount at risk is taken on; maturity age; surrender charge per 1,000 and how it steps down; secondary guarantees |
| Premiums | The record's premium or a share of the face or of the account value by policy year; mode; stop age; premium tax; a multiple of the premium by policy year; the share of policies paying by policy year; a premium bonus by policy year |
| Fixed account | The fixed strategies: each one's declared rate by policy year, from a tenor of the interest rate scenario with a multiplier and a spread, or from the asset portfolio's earned rate less a spread; a floor and a ceiling |
| Index strategies | Each one's method, term in months, index, cap, participation rate and spread by policy year, the order of spread and participation, floor, trigger rate and level, monthly cap, credit (specified by policy year, or the option budget), credit multiplier, option budget, and renewal; the default premium allocation; the account value bonus; hedging (hedge cash flows, and the payoff of options held at the valuation date) |
| COI and charges | Current and guaranteed cost of insurance tables and their rate basis; scale, addition, rating and flat extra; premium load, charge per premium, policy fee, charge per 1,000 of face and the face it is on, charge on account value and the value it is on, each with its guaranteed maximum; where charges are taken from |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly |
| Lapse | Rates by policy year or from a table, scale and addition; a shock at an anniversary; what running out means (account value or net cash value), from which policy year, and the grace period; lapses within the year at a constant rate or spread evenly; dynamic lapse (market rate, sensitivity, floor, cap) |
| Partial withdrawals | Share of account value by policy year, or a table |
| Loans | Charged rate; standard or participating loan; the collateral rate and where the collateral is taken from; the overloan lapse |
| Commissions | A list of commissions (3.9), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on death and on lapse, by policy year |
| Expenses | A list of expenses (3.9), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; a scale on every expense |
| Riders | Each rider's kind, rates, premium, term and ages |
| Valuation settings | The reserve method a projection holds (4); the legacy US statutory settings file |
| Modeling | Discount rate; lapse everything at the horizon |

The secondary guarantees have their own inputs, by kind:

| Kind | Inputs |
|---|---|
| Shadow account | Credited rate by policy year or from the interest rate scenario, with an interest bonus from a policy year; premium load (one rate or split at target), policy fee, charge per 1,000 of face, charge on account value; its own cost of insurance table; the rate on a negative balance |
| Cumulative premium | Minimum premium a year (an amount, or per 1,000 of face by issue age and policy year), accrued monthly or annually, with interest; whether withdrawals reduce the premiums paid |
| Specified premium | A specified premium a year, the assumptions' or the record's, with no interest |
| Every kind | Its end (an age, a policy year or for life, the age or policy year possibly read for each policy, 3.5); whether a failed test can be made good later; how loans enter the test; monthly or annual testing; the lapse rate while it holds a policy at a zero account value, and a scale on the lapse rate while it passes; whether charges it cannot cover are waived or carried as a deficit |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code.

No input is required. A blank cost of insurance table charges nothing, a blank surrender charge table charges nothing, and a blank corridor is none: the death benefit is at least the account value. If the maturity age is blank, the policy matures at the age after the last age in the current COI table. Without that table, a blank sets no maturity age. A blank cap is no cap, a blank participation rate is 1, and a blank spread or floor is 0. A blank fixed strategy ceiling is 0.20. A blank limit on what a renewal solves is no limit, also for a policy that the limit's rules or table give nothing. A blank share withdrawn is 0, and so is a blank shock at an anniversary. In mortality improvement, a blank yearly rate is 0, a blank base year is 2015, and a blank last year or number of years is no limit. A policy that the yearly rate's table has no row for is improved on the scale beside it. A blank dynamic lapse sensitivity or floor is 0, and a blank cap is no limit. A blank market rate of a dynamic lapse is 0. A policy that the rules or table of a guarantee's specified premium give nothing takes its record's own specified premium. A policy with neither stops the run. A blank opening shadow account value, premiums paid or premiums due, given by a rule with no value, is rebuilt from issue. A blank lapse scale while a guarantee holds is 1, also for a blank in-force cell. A 0 given by a rule or a table for a guarantee's end age, end policy year or first year of its interest bonus is none for those policies. Typed as one value, 0 is refused. A monthly sum strategy with its return given by policy year is refused. A rider's blank scale on its rates is 1, and its blank commission or expense rate is the base policy's. The same holds for a policy that the rider's rules or table give nothing. A rider's premium mode needs a rate per 1,000, and is refused without one. Where a rider's rates are chosen by an in-force code, a record with a code not listed stops the run unless a rate is given for any other code. A blank expense, commission or premium tax is zero. An expense item with no base is charged per policy. A commission with no base is on premium, which indexed universal life refuses: its commissions on premium are charged on premium up to target or in excess of target. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1. If the load is split and the target premium is blank or zero, all premium takes the above-target rate. The same applies to a split load in a shadow account. A blank part of a split load is no load on its share of the premium, and a blank part of a split guaranteed maximum is no maximum. Any other blank guaranteed maximum is no maximum too, also for a policy that its rules or table give nothing. A maximum of 0 is typed. A loan with no rate on the record or the page runs at 0%. Standard loans need the rate the collateral earns, and are refused without one. A policy that the collateral rate's table has no row for earns 0. A split maximum over a single load caps the load separately on the premium up to target and above it. A record with no strategies, on a basis with no default premium allocation, is refused.

## 3. The month, in order

Each projected month is a calendar month, the first starting the day after the valuation date.

| Conversion | Formula |
|---|---|
| Monthly rate of death or lapse, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Monthly interest factor of a fixed strategy | `(1 + declared rate)^(1/12)` |
| Monthly cost of insurance rate per 1,000, from annual rates divided by 12 (the default) | `annual rate / 12` |
| Monthly cost of insurance rate per 1,000, from annual rates at a constant force | `1,000 × (1 − (1 − annual rate / 1,000)^(1/12))` |
| Monthly cost of insurance rate per 1,000, from a monthly table | The table's rate |
| Account value bonus | Each strategy's monthly factor times `(1 + bonus)^(1/12)` |
| Inflation index of an expense or commission item | `(1 + inflation rate)^(months since the projection start / 12)` |

An index strategy earns nothing between term ends, apart from any account value bonus. A shock at an anniversary makes the lapse rate in the first month of the policy year the shock's share times the year's rate. The other eleven months take one constant rate, so the year's rate is unchanged.

The policy's own steps happen at the start of the month, the monthiversary. Regular liability cash flows are paid and discounted at the cash flow timing. A forced lapse at the horizon is paid and discounted at the end of the last month. The cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | The premium is credited less its load. The partial withdrawal, charges and cost of insurance are deducted. Shadow accounts are charged. The loan step uses the value less any guarantee deficit, then the secondary guarantees are tested. |
| Cash flow timing | Deaths, surrenders and maturities leave and are paid on the account value grown from the start of the month to this point. Expenses and commissions are paid. |
| End | Interest is credited on what was left at the start, for the whole month. Index strategies whose term ends are credited. The policies that stay have their month-end account value and cash value. |

For one group of policies, each month:

1. A fixed strategy's declared rate is set at each policy anniversary, held between its floor and its ceiling. The record's current rate holds to the end of the policy year in progress.
2. A scheduled premium due this month is the premium times the share of policies paying in the policy year. It is due on each date of its mode within the premium-paying years and before the stop age. The premium load and any charge per premium are kept, and any premium bonus is added. The rest is split between the strategies by the premium allocation.
3. The net amount at risk per policy is `death benefit / (1 + net amount at risk discount rate)^(1/12) − account value`, at least 0. By default both are taken on the account value at the start of the month, before the premium.
4. The cost of insurance is the net amount at risk times the monthly rate per 1,000, divided by 1,000. The rate is the table rate times the scale, plus the addition, times the rating, plus the flat extra, and is at least 0. With guaranteed maximum rates, the month's cost of insurance is at most the amount those rates give on the same net amount at risk.
5. The partial withdrawal per policy is the account value at the start of the month times the policy year's share, divided by 12. It is at most the cash value at the start of the month less the loan balance. Under option A it reduces the face.
6. The policy fee, the charge per 1,000 of face and one twelfth of the annual charge on account value are deducted. Each is at most its guaranteed maximum. For each charge with a maximum, the cash flow files also give the amount the maximum would have charged that month on the same base. The run log warns when a current charge is above its maximum. The monthly detail marks the months a charge was cut, and the totals count the policies. A guaranteed load is between 0 and 1, a charge per 1,000 between 0 and 1,000, and a yearly share of account value between 0 and 1.
7. The deductions come from the strategies in proportion to their values after the premium, or from the fixed strategies first. If they would take the account value to zero or below, they are cut back in proportion and every strategy is zero. The account value is exhausted.
8. At the monthiversary, each shadow account is charged. The loan step uses the value less any guarantee deficit, then the secondary guarantees are tested.
9. Deaths are the policies in force times the monthly rate of death. Surrenders are the monthly lapse rate times the policies that did not die. The lapse rate takes the guarantee's scale or replacement rate and the dynamic lapse factor.
10. A death is paid the death benefit on the account value at the cash flow timing.
11. A surrender is paid the account value at the cash flow timing less the surrender charge, at least zero. The surrender charge per policy is the policy year's rate per 1,000 times the surrender charge face, divided by 1,000.
12. If the account value is exhausted and no guarantee holds the policy, the policies left after deaths and surrenders lapse, and nothing is paid.
13. With a maturity age, the policies still in force in the last month before the anniversary at that age mature after that month's deaths and surrenders. Each is paid the account value at the cash flow timing, with the term credit of a strategy whose term ends at that anniversary.
14. Interest is credited on each fixed strategy from the start of the month to its end. An index strategy whose term ends this month is credited its term rate on its month-end value, for the policies that stay.
15. Expenses and commissions are calculated item by item on the policies and account values at the start of the month and on the month's premium (3.9).
16. The net cash flow is premiums, less death benefits, surrenders, partial withdrawals, maturities, rider claims, expenses, and commissions net of chargebacks. With the hedge, it is also less the hedge cost and plus the hedge payoff. Loan recovery is added. Regular cash flows are discounted from the cash flow timing at the discount rate.
17. With lapse everything at the horizon, the policies still in force at the end of the last month leave then. Each is paid its month-end account value, with no surrender charge, net of its loan, discounted from the month-end.

The cash value at a month-end is the account value then, less the surrender charge of the month that follows, at least zero.

Reported surrenders include partial withdrawals and maturity benefits, which also appear separately. Reported credited interest includes fixed interest earned by policies until they leave. Reported index credit includes the term-ending credit paid at maturity.

For a yearly renewable term treaty based on the death benefit, retention and the ceded share are applied to the death benefit at the start of the month, before the month's premium and before any loan is deducted. Recoveries use the resulting ceded amount per policy and the death count. Risk premium uses one twelfth of the annual rate per 1,000 of opening ceded exposure, and is reported apart from the premiums ceded under coinsurance.

### 3.1 Index credits

An index strategy's terms run every term length from the start of its clock: the issue date, or the months into the term the record gives. One clock serves the whole strategy, so a premium paid during a term earns that term's credit. A policy that dies or surrenders during a term forfeits the term's credit. Every parameter is read at the policy year the term starts in. The record's current rate replaces its parameter for the first term to end after the valuation date.

| Method | Term rate |
|---|---|
| Cap | `participation × index return − spread`, held between the floor and the cap |
| Participation, spread | The same formula. The cap is optional. |
| Spread before participation | `participation × (index return − spread)`, held between the floor and the cap |
| Performance trigger | The trigger rate if the index return is at least the trigger level, else the floor. The rate is at least the floor. |
| Monthly sum | The sum of the term's monthly index moves, each at most the monthly cap, and at least the floor |
| Specified | The credit by policy year, or the option budget grown over the term (3.8), at least the floor, whatever the index does |

The credit multiplier then multiplies the term rate. The index return is `index at the term end / index at the term start − 1`, or, as a monthly average, the average of the term's monthly levels over the level at the start, less 1. An index growing at a fixed annual rate has the level `(1 + growth rate)^(months from the valuation date / 12)`, the same in every scenario, and is measured in the same ways. A total-return index is deflated by `(1 − dividend yield)^(months into the term / 12)`. If an index scenario ends before the horizon, its last level repeats and no index return is earned after it. The run log warns of it. For the term in progress at the valuation date, the return is measured from the valuation date and combined with the return to date when the record gives one.

The option budget of a term is the strategy's budget rate (the rate by policy year, or the rate a renewal or a credit on the option budget reads, 3.3 and 3.8) times its value at the term's start, after that month's premium, for all policies in force. It is reported for each strategy and in total. It is a cash flow only with the hedge (3.7).

### 3.2 The death benefit and the net amount at risk

| Option | Death benefit per policy |
|---|---|
| A | The face |
| B | The face plus the account value |

Either is at least the account value times the corridor factor at the attained age. The guideline premium test's factors are those of IRC Section 7702(d). The death benefit paid uses the account value at the cash flow timing. The net amount at risk, and the corridor in it, is taken on one of three values of the account value:

| Choice | Account value |
|---|---|
| Start of month (the default) | At the start of the month, before the premium |
| After premium | After the month's net premium |
| After premium and charges | After the net premium, the policy fee, the charge per 1,000 of face, the charge on account value and the withdrawal, before the cost of insurance |

### 3.3 Renewal of the cap, participation rate or spread

With renewal, one part of the formula is solved at the start of each term that starts after the valuation date. The term in progress at the valuation date is not solved. The cost of the term's credit above its floor is priced as a call spread on the index by Black-Scholes, at a flat volatility, the risk-free rate and the pricing dividend yield. The solved part makes that cost equal the option budget. The budget is a rate by policy year, a rate source, or an earned rate less a target spread, at least 0. A solved cap or participation rate is at least its guarantee and at most its limit. A solved spread is at most its guarantee and at least its limit.

The asset portfolio's earned rate, in a budget or in a fixed strategy's declared rate, is an annual rate read for one month:

| When the rate is set | Earned rate |
|---|---|
| In the first projected month | The portfolio's book yield at the valuation date |
| In a later month | `(1 + income of the month before / asset base at the start of that month)^12 − 1` |

The income is net investment income plus the recognized realized gains and losses. With the gross choice, it is interest, amortization and interest on cash, less borrowing cost. The asset base is book value plus accrued interest plus any positive cash. The portfolio's income depends on the policies' cash flows, so the projection is repeated until no month's earned rate moves by more than 0.0001 from one pass to the next, for at most 20 passes. A scenario still moving then keeps the results of its last pass, and the run log says so.

### 3.4 Charges from the fixed strategies first

With charges taken from the fixed strategies first, the deductions are first taken in proportion to value. At the month-end, the fixed strategies pay back to the index strategies what those would not have paid had the fixed strategies been drawn first, as far as the fixed strategies hold it. That month's index credits are on the proportional values. The value moved back to a strategy whose term ends that month is credited the term's rate too, within the strategy's index credit.

### 3.5 Secondary guarantees

A policy whose account value is exhausted stays in force while any guarantee that has not ended passes its test. A shadow account rolls with its own premium load, charges, cost of insurance and credited rate, never an index, and passes while it is at least zero. Its cost of insurance table is read on the policy's rate basis unless the guarantee gives its own. A cost of insurance scale by attained age is always the year's rate per 1,000. A premium test passes while the premiums paid, less withdrawals where chosen, are at least the minimum premiums due.

The minimum stops accruing when the guarantee ends. A guarantee's To age or Policy years can be read for each policy from an in-force column, a table or rules by a column such as plan code. A policy whose read gives a blank, no matching rule or table row, or 0, has no guarantee, in the projection and in the US statutory reserve alike. Such policies are counted once in the read-back and the run log. A value that is not a whole number stops the run. If the opening cumulative amounts are blank, paid premiums are rebuilt from scheduled payments and paying shares, without earlier withdrawals. Without catching up, a failed test loses the guarantee for good. While a guarantee holds a policy at a zero account value, the charges it cannot pay are waived, and reported as the guarantee cost, or carried as a deficit.

### 3.6 Lapse, dynamic lapse and loans

With lapse on the net cash value, a policy is in default when the account value less the surrender charge and the loan balance is zero or below after the month's deductions. Before the policy year chosen, only an exhausted account value is a default. A policy in default stays in force for the grace period, then lapses with nothing paid. With a grace period of 0 it lapses in the month of default.

Dynamic lapse multiplies the annual lapse rate by `1 + sensitivity × (market rate − declared rate)`, held between its floor and its cap. The declared rate is the fixed strategies' rate, weighted by their values at the start of the month. A record with no fixed strategy cannot take it.

A standard loan's collateral sits in a collateral account credited at its own rate, taken from the strategies as chosen. A participating loan stays in the strategies. With overloan lapse on, every policy that does not die surrenders when its loan reaches the account value, unless a grace period applies. A policy can recover during that period.

The balance for a policy that dies, surrenders or matures accrues interest to the cash flow timing. For a policy that stays, it accrues to month-end. Reported interest includes the interest charged before exit. Benefits are shown before the loan is deducted. Recovery is shown separately and added to net cash flow and the present value reserve. Any debt above the benefit is written off.

### 3.7 The hedge

The hedge is off unless hedge cash flows are turned on, in the Hedging group of the index strategies. With the hedge on, options are bought in the month a term starts. The payoff is received in the month the next term starts, one month after the policy accounts receive the credit.

| Cash flow | Month | Amount, in total |
|---|---|---|
| Hedge cost, paid | The month a term starts | The term's option budget |
| Hedge payoff, received | The month the next term starts | `credited rate − floor`, at least 0, times the strategy's account value at the term's start for the policies in force then |

Both are at the cash flow timing, and both are in the net cash flow and its present value. The credited rate is the rate the strategy credits at the term's end, after the floor and the credit multiplier. A fixed strategy has no hedge.

The term in progress at the valuation date has no cost, as its options were bought before that date. Its payoff is included only when the payoff of options held at the valuation date is turned on. It is then on the strategy's account value at the valuation date.

For a line with the hedge, the monthly cash flows of the line and of a policy's detail have the hedge cost and the hedge payoff, in total and for each hedged strategy. The summary has the present value of each. The present values of outgo include the hedge cost less the hedge payoff. An asset solve on the liability cash flows reads them with the rest.

In the financial statements, a line with the hedge has two lines of its own among the revenues: Hedge payoffs on index options, and Index options bought for the hedge, shown negative. Both are in pre-tax income and in the assets' cash.

### 3.8 The option budget as the credit

A specified credit whose Credit is The option budget credits its option budget, grown over the term, in place of a credit by policy year. Nothing is solved or priced, and no index is read.

| Term | Term rate, before the floor and the multiplier |
|---|---|
| A term that starts in the projection | `option budget × (1 + growth rate)^(term months / 12)` |
| The term in progress at the valuation date | The record's current rate. Without one, the same formula, with the budget and the growth rate read at the projection start and the budget for the policy year the term started in. |

| Input | When it is read, and what it is |
|---|---|
| Option budget | At the term's start, for the policy year it starts in: the rate by policy year, a scenario rate, or an earned rate less a target spread. At least 0. Blank: 0. |
| Growth rate | At the term's start: the interest rate scenario's rate for a tenor equal to the term's length, as an annual effective rate |

If the interest rate scenarios have no tenor of the term's length, the growth rate is interpolated linearly in the tenor between the two nearest tenors. Below the shortest tenor it is the shortest tenor's rate, and above the longest it is the longest's. With no interest rate scenarios there is no growth. The strategy page shows the rate read in a read-only row, Credit grows over the term at.

The term rate is then held at least at the floor and multiplied by the credit multiplier, as for any specified credit. The option budget reported is the budget times the strategy's value at the term's start, not the grown credit. With the hedge, the payoff on such a strategy is its term rate less the floor.

### 3.9 Expenses and commissions

Each item's amount in a month, in total:

| Charged on | Maintenance expense or commission | Acquisition expense |
|---|---|---|
| Per policy | `annual amount × policies / 12` | `amount × policies`, in the issue month |
| Per 1,000 of face | `annual amount × face / 1,000 × policies / 12` | `amount × face / 1,000 × policies`, in the issue month |
| Premium, expenses only | `share × the month's premiums` | The same, on premiums in policy year 1 |
| Premium up to target, premium in excess of target | `share × the month's premiums up to, or in excess of, what is left of the policy year's target premium` | The same, in policy year 1 |
| Premiums paid to date | `annual share × premiums paid to date per policy × policies / 12` | The same, in policy year 1 |
| Account value | `annual share × account value / 12` | The same, in policy year 1 |
| Indexed account value, fixed account value | `annual share × the indexed, or the fixed, strategies' account value / 12` | The same, in policy year 1 |

The policies in force and the account value are those at the start of the month. The rate is the one for the policy year: a single rate, or a rate for each policy year from the item's From policy year, the last repeating. An item is charged from its From to its To policy year and not outside them. An acquisition item is charged in the issue month or in policy year 1, whatever its From and To. A policy issued before the projection start has no issue month in the projection, so it takes no acquisition expense per policy or per 1,000 of face.

Premiums paid to date per policy are the record's, or rebuilt from the premium schedule since issue, plus each premium paid in the projection. Each amount is multiplied by the item's inflation index, `(1 + inflation rate)^(months since the start of the first projected month / 12)`, which is 1 in the first projected month. Each expense item is also multiplied by the expense scale. Premium tax is its share of the month's premiums, with no scale.

A commission is heaped in policy year 1 and renewal after, unless it is set to heaped or to renewal in every year. Heaped amounts are reported as upfront commissions and renewal amounts as trail commissions. A chargeback is the commission paid per policy since issue on the items charged back, the upfront commissions only or all, times the deaths and the surrenders, times their shares for the policy year, 0 after the last year given. A commission set not to be charged back is paid but stays out of that base. For a policy in force at the projection start, the target premium already used in the policy year in progress is rebuilt from the scheduled payments of a policy that pays in full. The split at the target is taken on the scheduled payment, then the share of policies paying applies.

Each item has its own column, named from its name, in each policy's monthly detail and in the aggregate cash flows. The item columns add up to the expense and commission totals, except for premium tax and a rider's own commission and expense rates.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of three: the present value of future death benefits, surrenders including partial withdrawals and maturities, rider claims, expenses and commissions, less premiums, with the hedge cost less the hedge payoff, at the discount rate, with no floor; the account value; the cash value | Projection items, not statutory reserves |
| US statutory, legacy | Actuarial Guideline 36, the Commissioners' Reserve Valuation Method with updated market values on Model 585. Each index account is credited at its floor plus the option cost of the credit above it, priced on a flat market. The reserve is not less than the Model 585 reserve with no indexed benefit. With a secondary guarantee, it is the greater of that and Model 830 Section 7 with Actuarial Guideline 38 Method I. A strategy the option pricer does not price (a specified credit, specified returns, monthly averaging, monthly sum) is not valued, nor is a strategy crediting its option budget. | Unvetted |
| US statutory, VM-20 | Without a secondary guarantee, All Other: the legacy method on VM-20's mortality table and rate. With one, ULSG (Section 3.B.5) for the exclusion tests. Once both modeled reserves of its group are excluded, the minimum reserve holds the All Other route's net premium reserve (Section 3.B.6). The deterministic and stochastic reserves are calculated as for every VM-20 category. | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the policy's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the death benefit in force and the investment component is what a surrender pays, a maturity up to its account value, and partial withdrawals whole. On a death it is what a surrender would pay before any market value adjustment, capped at the death benefit paid. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

A valuation reads index levels from the index scenario set named on its own Scenarios and rates page, never from the model's or a projection's. With none named, an index strategy crediting from an index on the scenarios sees a flat index and a return of 0 on every path, with no dividend yield taken off. A strategy crediting from returns given by policy year, a declared rate or its option budget is unchanged. A set that lacks an index a strategy names runs that strategy flat, and the close says so once. A VM-20 run on a prescribed scenario set keeps that set's own index paths.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's policies as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

## 5. A worked example

One record: 1,000 policies, male, issued at age 45 on 1 March 2015, each with a face of 250,000 on option A and a scheduled premium of 500 a month. Each policy holds 10,000 in a fixed strategy and 30,000 in a capped index strategy at the valuation date of 31 January 2026.

The in-force file is the position at the last moment of the valuation date, so each policy has completed 131 policy months. The first projected month, February 2026, is the last month of policy year 11, at attained age 55. The index strategy's annual term started at the anniversary on 1 March 2025 and ends at the end of February 2026. With no split given, premiums go to the strategies in the shares of their values: 0.25 fixed, 0.75 index.

| Assumption | Value |
|---|---|
| Fixed strategy | Declared rate 0.035 |
| Index strategy | Cap method, 12-month term, cap 0.09; the term's index return specified as 0.12 |
| Cost of insurance | 3.6 a year per 1,000 of net amount at risk, divided by 12 |
| Charges | Premium load 0.06; policy fee 10 per policy a month; 0.05 per 1,000 of face a month |
| Surrender charge | 4 per 1,000 of face |
| Corridor | Guideline premium test: 1.50 at attained age 55 |
| Mortality | 0.003 a year at every age |
| Lapse | 0.04 a year |
| Maintenance expense | 60 per policy per year, no inflation |
| Maturity age | 121 |
| Discount rate | 0.045 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

The fixed strategy's monthly interest factor is `1.035^(1/12)`, which is 1.0028708987. Its factor to mid-month is `1.035^(0.5/12)`, which is 1.001434420578.

| Step | Calculation | Result |
|---|---|---:|
| Cash value at the valuation date, in total | 1,000 × (40,000 − 250 × 4) | 39,000,000.00 <!-- check: opening_cash_value_total file=policy_summary --> |
| Premiums, in total | 1,000 × 500 | 500,000.00 <!-- check: premiums month=1 --> |
| Premium load, in total | 500,000 × 0.06 | 30,000.00 <!-- check: front_end_loads month=1 --> |
| Net premium per policy to each strategy | 470 × 0.25, and 470 × 0.75 | 117.50 and 352.50 |
| Net amount at risk per policy | 250,000 − 40,000, the corridor's 1.50 × 40,000 being lower than the face | 210,000.00 <!-- check: net_amount_at_risk month=1 --> |
| Cost of insurance, in total | 1,000 × 210,000 × 3.6 / 12 / 1,000 | 63,000.00 <!-- check: coi_charges month=1 --> |
| Policy fees, in total | 1,000 × 10 | 10,000.00 <!-- check: policy_fees month=1 --> |
| Charges per 1,000 of face, in total | 1,000 × 250 × 0.05 | 12,500.00 <!-- check: per_1000_charges month=1 --> |
| Deductions per policy | 63 + 10 + 12.50 | 85.50 |
| Fixed strategy per policy after deductions | 10,117.50 − 85.50 × 10,117.50 / 40,470 | 10,096.125 |
| Index strategy per policy after deductions | 30,352.50 − 85.50 × 30,352.50 / 40,470 | 30,288.375 |
| Account value per policy at mid-month | 10,096.125 × 1.001434420578 + 30,288.375 | 40,398.982089 |
| Monthly rate of death | 1 − (1 − 0.003)^(1/12) | 0.0002503444 <!-- check: qx_monthly month=1 --> |
| Deaths | 1,000 × (1 − (1 − 0.003)^(1/12)) | 0.2503444103 <!-- check: deaths month=1 --> |
| Monthly lapse rate | 1 − 0.96^(1/12) | 0.0033960532 <!-- check: wx_monthly month=1 --> |
| Surrenders | (1,000 − 0.2503444103) × (1 − 0.96^(1/12)) | 3.3952030160 <!-- check: lapses month=1 --> |
| Death benefit per policy | The face, above 1.50 × 40,398.982089 | 250,000.00 <!-- check: death_benefit_per_policy month=1 --> |
| Death benefits, in total | 0.2503444103 × 250,000 | 62,586.1026 <!-- check: death_benefits month=1 --> |
| Surrender value per policy | 40,398.982089 − 1,000 | 39,398.982089 <!-- check: cash_value_per_policy_at_timing month=1 --> |
| Surrenders paid, in total | 3.3952030160 × 39,398.982089 | 133,767.5428 <!-- check: surrenders month=1 --> |
| Surrender charges kept, in total | 3.3952030160 × 1,000 | 3,395.2030 <!-- check: surrender_charges month=1 --> |
| Policies staying | 1,000 − 0.2503444103 − 3.3952030160 | 996.3544525737 <!-- check: inforce_bom month=2 --> |
| Fixed strategy in force at month-end | 996.3544525737 × 10,096.125 × 1.0028708987 | 10,088,198.38 <!-- check: av_FIXED month=1 --> |
| Index term rate | 0.12, held between the floor of 0 and the cap of 0.09 | 0.09 <!-- check: credited_rate_SP500_CAP month=1 --> |
| Index credit, in total | 996.3544525737 × 30,288.375 × 0.09 | 2,716,016.16 <!-- check: index_credits month=1 --> |
| Index strategy in force at month-end | 996.3544525737 × 30,288.375 × 1.09 | 32,893,973.45 <!-- check: av_SP500_CAP month=1 --> |
| Account value in force at month-end | 10,088,198.38 + 32,893,973.45 | 42,982,171.83 <!-- check: account_value_eom month=1 --> |
| Maintenance expenses, in total | 1,000 × 60 / 12 | 5,000.00 <!-- check: maintenance_expenses month=1 --> |
| Net cash flow, in total | 500,000 − 62,586.1026 − 133,767.5428 − 5,000 | 298,646.3546 <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.045^(−0.5 / 12) | 0.9981676439 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | 298,646.3546 × 0.9981676439 | 298,099.13 <!-- check: pv_net_cash_flow month=1 --> |
| Cash value per policy at month-end | 42,982,171.83 / 996.3544525737 − 1,000 | 42,139.44 <!-- check: cash_value_per_policy_eom month=1 --> |

The second month starts policy year 12 and a new index term, from 996.3544525737 policies and an account value of 42,982,171.83 <!-- check: account_value_bom month=2 -->.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- An index strategy is one account on one term clock, not a segment per premium. A premium paid during a term earns the whole term's credit. This is exact for a single premium and an approximation for flexible premiums, which can overstate or understate the credit.
- A death or surrender during a term forfeits that term's index credit. There are no partial-term credits.
- For the term in progress at the valuation date, the index movement before that date is not modeled unless the record gives the return to date.
- There is no cumulative or alternate minimum credit over several terms.
- An option budget read from a scenario rate, or an earned rate less a target spread, is one annual rate whatever the term's length. A term longer than 12 months takes it as the whole term's budget, in a renewal and in a credit on the option budget. A budget by policy year is the whole term's budget.
- A credit on the option budget is the budget grown at the scenario rate, whatever the index does. It is not priced, and it is not valued on the US statutory bases.
- Without the hedge, the option budget is reported but is not a cash flow. With it, the hedge is its cost and its payoff. No option is carried as an asset or valued between the two.
- The hedge payoff is on the strategy's whole value at the term's start. Policies that die, surrender or lapse during the term receive no credit, so their share of the payoff stays with the company. No allowance is made for them when the options are bought.
- A premium paid during a term is not hedged, and monthly charges taken during a term do not reduce the hedged amount. The payoff can be less than or greater than the credit as premiums, charges and exits change the strategy's value during the term.
- The account value bonus is not in the hedge payoff, and loan collateral outside the strategies is not hedged.
- A term that ends after the last projected month has no hedge cost and no hedge payoff. The last month can hold a term's credit with no payoff.
- The hedge is not ceded under any reinsurance. Of the projection reserves, only the present value includes it. Every amount solved from assets projected against the liability cash flows includes it: the VM-20 deterministic and stochastic reserves and the EBS best estimate liability on the scenario-based approach. The US statutory formula reserves (the net premium reserve and Actuarial Guideline 36) do not, and IFRS 17 leaves it out of the fulfillment cash flows.
- Dynamic lapse compares the market rate with the fixed strategies' declared rate only. A policy with no fixed strategy cannot take it.
- The death benefit is option A or option B. Option C is refused, and there are no illustration calculations under Actuarial Guideline 49-A.
- Premiums are the scheduled premium times a share of policies paying: an expected value, not a group of policies that stop paying.
- Policy loans project only the balance at the valuation date, grown at the loan rate. There are no new loans, no repayments and no overloan protection.
- At the maturity age the policies left are paid their account value. Cover does not continue past maturity.
- Premiums are not tested against guideline premium or seven-pay limits, and no policy is classed as a modified endowment. The guideline premium test's factors are used only as a corridor.
- Reduced paid-up is not available, and neither is an accelerated critical illness rider.
- There are no automatic premium loans and no direct recognition of loans.
- A waiver of premium, or any other rider paid as a claim cost, has no disabled-lives state. A policy has at most one secondary life for its riders.
- Reinsurance is coinsurance, modified coinsurance or yearly renewable term. Yearly renewable term can apply to what coinsurance and modified coinsurance leave, but coinsurance and modified coinsurance cannot be ceded net of a yearly renewable term treaty. Experience refunds, counterparty haircuts and reinsurer expense charges are not modeled.

## 7. How it was checked

An independent calculation recomputes each policy month by month from the in-force file, the assumptions, the scenario files and the published mortality tables. It shares no code with the model. For every month of every policy it compares the cash flows, each strategy's value, credited rate and index credit, the charges, the guarantee's shadow account and the loan columns, and the prospective reserve at every month-end. It runs 12 test records holding up to six strategies, in fourteen cases:

- a base case with charges taken in proportion to value, on one scenario and on falling rates with a falling index;
- charges taken from the fixed strategies first;
- credit multipliers, an account value bonus and participating loans;
- dynamic lapse on the five-year rate, on rising rates;
- a cost of insurance addition below zero, and a high discount rate;
- lapse everything at the horizon, on the base case and on the multiplier case;
- guaranteed maximum charges, taken in proportion and from the fixed strategies first;
- standard loans, with the collateral from the fixed strategies first or in proportion.

The records cover the cap, participation, spread, trigger and fixed methods, a two-year term, a fixed strategy on the five-year rate, current rates for the term in progress, the option budget, options A and B, the corridor binding, the net amount at risk discount, partial withdrawals reducing an option A face, exhaustion with and without a shadow account guarantee, a premium stop age, the share of policies paying, a record with no strategies on the default allocation, and commissions split at target.

Three more cases run a specified strategy crediting its option budget, on rising rates. Its budget is the five-year rate less a spread, grown over the term at a rate interpolated between the scenario's tenors. Two of the cases add the hedge, its cost and payoff in the reserve, with the payoff of options held at the valuation date included and then not included.

Separate independent checks cover a fixed strategy credited on the asset portfolio's earned rate, at its resets, and the US statutory reserve. The reserve checks recompute Actuarial Guideline 36 on the legacy route and the VM-20 net premium reserve, a specified premium guarantee under Actuarial Guideline 38 and VM-20, a valuation part-way through a two-year term, and the VM-20 net premium reserve with option market inputs for two indices, and with one of them left out. The renewal of the cap, participation rate and spread is checked on a fixed indexed annuity, which shares the calculation.

No independent calculation covers these, among the features no check runs:

- the specified method with a credit by policy year, the monthly sum and monthly average methods, a total-return index, and index returns to date;
- the index credit on an index growing at a fixed rate. The US statutory reserve checks value two strategies on such an index, but they take the account values from the model and do not recompute the credit;
- renewal on an indexed universal life policy;
- cumulative premium guarantees, annual testing and a guarantee deficit;
- lapse on the net cash value and a grace period;
- the net amount at risk or the charge on account value taken after the premium, and a monthly or constant-force cost of insurance table;
- a surrender charge stepping down monthly, the charge per 1,000 of initial face, a premium bonus and a charge per premium;
- maturity at an age: a test record nears its maturity age, but none matures in any case;
- a table rating and a flat extra on the cost of insurance, a premium load split at the target premium, deaths or lapses spread evenly within the year, and a shock lapse at an anniversary;
- riders and reinsurance on this product;
- the VM-20 deterministic and stochastic reserves, and the EBS valuation of this product;
- the IFRS 17 measurement of this product;
- the expense and commission items on this product. Those on the strategies' account value are checked on a fixed indexed annuity, and those on the target splits on universal life.

Last reviewed: 2026-12-25, 0.3.1.
