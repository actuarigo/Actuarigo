# Fixed indexed annuity

A fixed indexed annuity holds its account value in strategies. An index strategy is credited at the end of each term by a formula on an index return, and a fixed strategy is credited monthly at a declared rate. Deaths, surrenders, annuitizations and maturities take contracts out of force, and partial withdrawals and fees reduce the account value. A lifetime income rider can be added. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Strategies | Any number per contract, each its own account. A contract naming none holds its account value in the first fixed strategy, or in a fixed account crediting 0 if there is none. |
| Index crediting | Cap, participation, spread, performance trigger, specified credit (a credit by policy year, or the option budget grown over the term) and monthly sum, each over a term of whole years (the monthly sum: one year). A floor, which may be negative, and a credit multiplier. |
| Index returns | A named index of the index scenarios, point to point or as a monthly average, with an optional dividend yield taken off; an index growing at a fixed annual rate; or a return given by policy year |
| Fixed crediting | A declared rate by policy year, a point on the interest rate scenario with a multiplier and a spread, or the earned rate of the asset portfolio less a spread; set at each policy anniversary, with a floor and a ceiling |
| Renewal rates | Optional, per index strategy: the cap, the participation rate or the spread set at each term start so that the cost of the options equals the option budget, within a guarantee and a limit |
| Option budget | A share of the strategy's account value at each term start, reported with its present value. It is a cash flow only with the hedge. |
| Hedge | Optional. Each index strategy pays its option budget in the month a term starts. It receives a payoff based on the term credit above the floor in the month the next term starts. Its cost and payoff are output columns, and two lines of the financial statements. |
| Premiums | Single premium, or flexible premium on a schedule, split over the strategies |
| Surrender charge | A share of the account value by policy year, counted from issue |
| Free amount | A share of the account value that takes no surrender charge and no market value adjustment |
| Market value adjustment | On the part of a surrender or a partial withdrawal above the free amount, against a reference rate, over a period that may renew |
| Minimum cash value | A share of premiums accumulated at a rate, less an annual fee, with the NAIC Model 805 options other than the present value test |
| Partial withdrawals | A share of the account value each policy year |
| Fees | A policy fee per contract and a rider fee on the account value, both annual and taken monthly |
| Premium loads and bonuses | A share of each premium, by policy year |
| Annuitization | A share of contracts each year; their account value is paid out |
| Maturity | At an attained age; the account value is paid |
| Lifetime income rider | A guaranteed lifetime withdrawal benefit: roll-up, ratchet, withdrawal percentage by age, utilization, fee, excess withdrawals, moneyness, and payment for life once the account value runs out. A line can hold several designs. |
| Surrenders | By policy year, with an optional dynamic lapse adjustment for the gap between a market rate and the fixed strategies' declared rate |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per contract, on premium, on premiums paid to date, on account value, or on the indexed or the fixed strategies' account value, for the policy years given. Commission chargebacks on death and surrender. |
| Reinsurance | Coinsurance and modified coinsurance, by share of the contract. Funds withheld is projected as modified coinsurance. |
| New business | From a sales plan, each contract issued on the first day of a projected month, its premium split by an allocation |

## 2. Inputs

### 2.1 The in-force file

One record per contract, or per group of identical contracts. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | Select the rate in the mortality table |
| Plan code | Lets an assumption vary by plan |
| Policies per record | Contracts in the record. Blank: 1. |
| Account value | Per contract, at the valuation date. Blank: the sum of the strategy values. If given, it must equal that sum to within 0.01. |
| Premium and premium mode | Per contract. Single premium: the premium paid. Flexible premium: the scheduled amount per payment. |
| Index strategies | The strategies held, by their names in the assumptions. Blank: all the account value in the first fixed strategy, or in a fixed account crediting 0 if there is none. |
| Strategy values | Account value per contract in each strategy, in the same order |
| Strategy current rates | Optional, per strategy: the cap, participation rate, spread, trigger rate, monthly cap, declared rate or credit of the term in progress. Blank: from the assumptions. |
| Months into the term | Optional. Months of the term in progress already run, taken modulo each strategy's term. Blank: counted from the issue date. |
| Index returns to date | Optional, per index strategy: the index return from the start of the term in progress to the valuation date. Blank: 0. |
| Premium split by strategy | Optional. The share of each new premium for each strategy, summing to 1. |
| Premium by policy year | Optional. Flexible premium: the amount per payment in each policy year, the last repeating. |
| Premiums paid to date | Optional. Per contract, from issue to the valuation date. Single premium: the minimum cash value is rebuilt from it in place of the premium. |
| Commission paid | Optional. Per contract, before the valuation date, on the chargeback base. Only with commission chargebacks: a record giving it on a line without them is refused. Blank: rebuilt from the premiums paid since issue at the rates of the commission items on premium that are charged back; items on other bases are not rebuilt. |
| Average so far, months averaged, average start level | Optional, per monthly average strategy with a term part-way through at the valuation date: the sum of its levels so far and its starting level, each over the level at the valuation date, and the months averaged so far. Blank: none. |
| Minimum cash value | Optional. Per contract at the valuation date. Blank: rebuilt from the premiums since issue, with no withdrawals. |
| Lifetime income rider fields | Optional. The design held, the benefit base (blank: the account value), whether withdrawals have started, and the age they started (blank: the attained age at the valuation date). A record rolled forward by the program also carries the guaranteed amount, the share of contracts already withdrawing, the base a simple roll-up runs on, and the roll-up anniversaries already credited. More anniversaries than the term of a roll-up counted from the valuation date are refused. For a roll-up counted from issue they are not read, and the run log says so once for the line. |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused.

An optional second file gives each contract's fund by calendar year of deposit: the share of the account value at the valuation date that came from each year's money. Only the US statutory reserve on the change-in-fund basis reads it. A contract with no rows has its whole fund from its issue year, and shares that do not add to 1 are scaled to 1. A row with a zero share is dropped. A positive share dated before the issue year or after the valuation year is refused.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | Surrender charge by policy year; free amount, and whether it applies on a full surrender; market value adjustment (market rate, reference rate, period, whether it renews, floor, cap, formula, limit to the surrender charge); minimum cash value (share of premium, rate, annual fee, and the Model 805 options) |
| Premiums | Single or flexible; for flexible, the scheduled premium (each record's, or a share of the account value), mode, paying years and a multiple by policy year; premium tax; loads and bonuses by policy year |
| Fixed account | The fixed strategies: declared rate, floor and ceiling |
| Index strategies | Each strategy's method, term, index, rates by policy year, floor, credit multiplier, option budget and renewal; for a specified credit, whether the credit is specified or is the option budget; the premium split of a contract with no strategy values; hedging (hedge cash flows, and the payoff of options held at the valuation date) |
| Fees | Policy fee; rider fee; maturity age |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly |
| Surrenders | Rates by policy year, scale and addition; a shock at an anniversary; surrenders within the year at a constant rate or spread evenly; dynamic lapse (market rate, sensitivity, floor, cap) |
| Partial withdrawals | Share of account value by policy year, or a table |
| Annuitization | Share of contracts annuitizing each year |
| Commissions | A list of commissions (3.8), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on death and on surrender, by policy year |
| Expenses | A list of expenses (3.8), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; a scale on every expense |
| Riders | Lifetime income riders: the rider's terms, and utilization, efficiency and a surrender factor by moneyness |
| Valuation settings | The reserve method a projection holds (4); the legacy US statutory settings file; read only by the US statutory reserve, the annuity purchase basis and the rate guarantee on future premiums |
| Modeling | Discount rate; surrender everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code. A strategy's rates by policy year are read at the policy year its term starts in, the last value repeating.

| Strategy input | Methods | Blank |
|---|---|---|
| Term in months | Every index method. A multiple of 12; 12 for the monthly sum. | 12 |
| Index | Cap, participation, spread, trigger, monthly sum | An index that never moves |
| Cap | Cap; optional on participation and spread | No cap |
| Participation rate | Cap, participation, spread | 1 |
| Spread, and whether it comes off before or after participation | Cap, participation, spread. The order must be given when a contract has both a participation rate other than 1 and a spread other than 0, also when they are read from the in-force file. | 0 |
| Trigger rate and trigger level | Trigger | 0 |
| Credit by policy year | Specified, with the credit specified | 0 |
| Monthly cap | Monthly sum | 0. Each positive monthly return is capped at zero. |
| Floor | Every method | 0 |
| Credit multiplier | Every index method | 1 |
| Option budget | Every index method. Specified, by policy year, a scenario rate, or an earned rate less a target spread. | 0 |
| Declared rate | Fixed | 0 |
| Ceiling | Fixed | 0.20 |

No input is required. A blank strategy method is fixed. A blank limit on what a renewal solves is no limit, also for a contract that the limit's rules or table give nothing. A blank share taking lifetime income is 0: no contract starts its withdrawals. A surrender factor by moneyness left blank is 1, and a point with no moneyness is not used. In mortality improvement, a blank yearly rate is 0, a blank base year is 2015, and a blank last year or number of years is no limit. A policy that the yearly rate's table has no row for is improved on the scale beside it. A blank surrender charge, free amount, policy fee, rider fee, partial withdrawal, annuitization rate, expense, commission or premium tax is zero. An expense item with no base is charged per contract, and a commission item with no base on premium. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1. A blank market rate gives no market value adjustment. If no minimum cash value basis is supplied, no minimum is projected. On the annuity purchase basis, a blank mortality is an annuity certain and a blank rate is 0. A blank floor or cap of the market value adjustment is no limit. On a scenario market rate, a blank scale is 1 and a blank spread is 0. On a partial withdrawal, the adjustment changes the cash paid, and the account falls by the withdrawal before it. A blank market value adjustment period is 12 months, and a blank choice of whether it renews is that it does not. A blank dynamic lapse sensitivity or floor is 0, and a blank cap is no limit. A blank market rate of a dynamic lapse is 0. On the lifetime income rider, the blank choices are that the roll-up stops at the first withdrawal and that step-ups continue after withdrawals start. A blank reference rate is the floor of the first fixed strategy, or no adjustment if there is none. A surrender charge entered for seven policy years is zero from the eighth. If the choice of whether the free amount applies on a full surrender is blank, it applies. A free amount read for each contract must be between 0 and 1, and a maturity age read for each contract a whole age from 1 to 150, or 0 for none. A floor times a credit multiplier at −1 or below, in any policy year, is refused.

## 3. The month, in order

The projection runs month by month from the day after the valuation date. Policy months are counted from the issue date.

| Conversion | Formula |
|---|---|
| Monthly rate of death, surrender or annuitization, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate of death or surrender, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Monthly interest factor of a fixed strategy | `(1 + declared rate)^(1/12)` |
| Inflation index of an expense or commission item, a number of months into the projection | `(1 + inflation rate)^(months since the projection start / 12)` |

Annuitization uses the constant monthly rate. A shock at an anniversary puts the shock's share of the year's surrender rate in the first month of the policy year and spreads the rest over the other eleven.

Regular liability cash flows are paid and discounted at the cash flow timing. A forced lapse at the horizon is paid and discounted at the end of the last month. The cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Contracts in force and each strategy's account value are those at the end of the month before. A fixed strategy's declared rate is set at a policy anniversary. |
| Cash flow timing | Fixed strategies are credited interest to this point. Index strategies earn nothing within a term. Premium, partial withdrawal and fees move the account value. Deaths, surrenders, annuitizations and maturities leave and are paid. Expenses and commissions are paid. |
| End | Fixed strategies are credited interest for the rest of the month. An index strategy whose term ends this month is credited its term's credit. The contracts that stay have their month-end account value and cash value. |

For one group of contracts, each month:

1. In the first projected month and at each policy anniversary, each fixed strategy's declared rate is set for the policy year (3.2). An index strategy whose term starts this month has its rates for the term set, or solved by its renewal (3.3).
2. Each fixed strategy is credited interest from the start of the month to the cash flow timing.
3. A premium due this month is added, less its load, plus its bonus, and split over the strategies. The split is the record's premium split, or else the shares of the strategy values, or else the assumptions' premium split, or else equal shares. A single premium is due only in the issue month. A flexible premium is due on each scheduled date within its paying years.
4. The partial withdrawal is the account value at the start of the month, times the policy year's share, divided by 12. It is at most the cash value at the start of the month. The fees are one twelfth of the policy fee, and one twelfth of the rider fee times the account value at the start of the month. The withdrawal and the fees come out of every strategy in proportion to its value.
5. If those deductions would take the account value to zero or below, they are cut back in proportion to what is there and the account value is zero. Every contract in the group leaves this month. Each is paid the minimum cash value, or nothing if the contract has none. A lifetime income rider keeps its withdrawing contracts in force (3.5).
6. Deaths are the contracts in force times the monthly rate of death. Surrenders are the monthly surrender rate times the contracts that did not die. Annuitizations are the monthly annuitization rate times the contracts that did neither.
7. A death is paid the account value at the cash flow timing, or the minimum cash value if greater.
8. A surrender is paid `free amount × account value + (1 − free amount) × account value × (1 + market value adjustment − surrender charge)`. The payment is at least zero and at least the minimum cash value. If the free amount does not apply on a full surrender, the free amount in the formula is zero.
9. An annuitization is paid the account value, or the minimum cash value if greater. No payout annuity is projected from it.
10. With a maturity age, the contracts still in force mature in the last month before the policy anniversary at that age. They mature after that month's deaths, surrenders and annuitizations. Each is paid the account value at the cash flow timing, or the minimum cash value if greater. An index strategy whose term ends at that anniversary adds its credit to the payment: `account value at the cash flow timing × credit rate`.
11. Each fixed strategy is credited interest from the cash flow timing to the end of the month, for the contracts that stay. An index strategy whose term ends this month is credited `account value at the month-end × credit rate` (3.1), for the contracts that stay. A contract that dies, surrenders or annuitizes in that month is paid its value before the credit. A maturing contract is paid the credit (step 10).
12. Expenses and commissions are calculated item by item on the contracts and account values at the start of the month and on the month's premium (3.8).
13. In the month an index strategy's term starts, its option budget is set. It is the term's budget rate (the share for the policy year, or the rate a renewal or a credit on the option budget reads, 3.3 and 3.7) times the strategy's account value at the start of the month, with the premium paid then. It is reported at the cash flow timing. It is paid only with the hedge (3.6).
14. The net cash flow is premiums less benefits, expenses, and commissions net of chargebacks. With the hedge, it is also less the hedge cost and plus the hedge payoff. The benefits are death benefits, surrenders, partial withdrawals, maturities, annuitization payments and lifetime income payments. It is discounted from the cash flow timing at the discount rate.
15. With surrender everything at the horizon, the contracts still in force at the end of the last month leave then. Each is paid its month-end account value, with no surrender charge, market value adjustment or minimum cash value, discounted from the month-end.

The cash value at a month-end is the account value then, after any index credit, with the surrender charge and market value adjustment of the month that follows, and at least the minimum cash value at that point. If no contracts stay, the per-contract detail can still show the guaranteed minimum, but cash value in force is zero.

A start-of-year minimum cash value fee is taken at the first month's cash flow timing in the monthly detail. When the opening minimum in the policy summary is rebuilt, the fee is taken at the start of the month. For maturity income, the opening minimum is rolled forward without withdrawals, with scheduled rate redeterminations and fees. It is converted to the yearly payment of a whole life annuity due, on a table and rate given. Unless a number of years is given, maturity is the later of the 10th policy anniversary and the anniversary at age 70. The Model 805 rate can take a further reduction for indexed benefits. The condition Model 805 sets for that reduction is not checked.

Reported surrenders include partial withdrawals and maturity benefits, which also appear separately. Reported index credit includes the term-ending credit paid at maturity.

### 3.1 The index credit

Each index strategy credits on a clock of its own. Its terms follow one another from the start of the term in progress at the valuation date, which began the months into the term before it. The first credit falls in the month that term ends.

The index return is measured over the term from the levels of the index scenario. If the scenario ends before the horizon, its last level repeats and no index return is earned after it. The run log warns of it.

| Measure | Index return |
|---|---|
| Point to point | `level at the term end / level at the term start − 1` |
| Monthly average | `average of the term's month-end levels / level at the term start − 1`, the start level not in the average |
| Monthly sum | The sum over the term of each month's `level / level a month before − 1`, each held at most at the monthly cap, a fall not limited |
| Given by policy year | The return for the policy year the term starts in. Refused for a monthly sum. |

An index growing at a fixed annual rate has the level `(1 + growth rate)^(months from the valuation date / 12)`, the same in every scenario. It is measured in the same ways, and takes no dividend yield.

A dividend yield takes `(1 − dividend yield)^(months from the term start / 12)` off each level. For the term in progress at the valuation date, a point-to-point return is measured from the valuation date and joined to the return to date: `(1 + return to date) × (1 + return since the valuation date) − 1`. A monthly sum adds the sum to date. A monthly average takes no return to date. With the average so far, its term in progress resumes: `(sum so far + sum of the remaining levels) / (months averaged + months left) / average start level − 1`, all levels over the level at the valuation date. Without it, the average runs from the valuation date. With no return to date and no average so far, the part of the term before the valuation date earns nothing.

| Method | Credit rate, before the multiplier |
|---|---|
| Cap, participation, spread | `participation × index return − spread`, or `participation × (index return − spread)` with the spread first, held between the floor and the cap |
| Trigger | The trigger rate, at least the floor, if the index return is at least the trigger level; otherwise the floor |
| Specified | The credit for the policy year, or the option budget grown over the term (3.7), at least the floor |
| Monthly sum | The monthly sum of the index, at least the floor |

The credit rate is then multiplied by the credit multiplier for the policy year the term starts in. A current rate in the in-force file replaces the cap, participation rate, spread, trigger rate, monthly cap or credit of the term in progress. It never replaces the multiplier.

### 3.2 The fixed strategy

The declared rate is set in the first projected month and at each policy anniversary, for the policy year. It is the rate for the policy year, a point on the interest rate scenario times a multiplier plus a spread, or the asset portfolio's earned rate less a target spread. It is held between the floor and the ceiling. A current rate in the in-force file replaces it until the next anniversary.

The asset portfolio's earned rate, here and in an option budget, is an annual rate read for one month:

| When the rate is set | Earned rate |
|---|---|
| In the first projected month | The portfolio's book yield at the valuation date |
| In a later month | `(1 + income of the month before / asset base at the start of that month)^12 − 1` |

The income is net investment income plus the recognized realized gains and losses. With the gross choice, it is interest, amortization and interest on cash, less borrowing cost. The asset base is book value plus accrued interest plus any positive cash. The portfolio's income depends on the contracts' cash flows, so the projection is repeated until no month's earned rate moves by more than 0.0001 from one pass to the next, for at most 20 passes. A scenario still moving then keeps the results of its last pass, and the run log says so.

### 3.3 Renewal rates

With a renewal, the cap, the participation rate or the spread of each term that starts in the projection is solved at the term start. The term in progress at the valuation date is not solved. The solved part makes the cost of the options equal the term's option budget. The budget is the option budget share for the policy year, a rate from the interest rate scenario, or an earned rate less a target spread, and at least zero.

The cost is the credit above the floor, priced as a call spread on the index by Black-Scholes, at a flat volatility, a risk-free rate read from the interest rate scenario and a pricing dividend yield. A credit multiplier multiplies the cost. A monthly average is priced as a lognormal average with its exact first two moments. A solved cap or participation rate is held at least at the guarantee and at most at the limit. A solved spread is held at most at the guarantee and at least at the limit. When the guarantee binds, the cost is above the budget.

If the interest scenario omits a month, the last supplied curve applies. The final curve applies through the rest of the projection.

### 3.4 The market value adjustment and dynamic lapse

Both formulas use the reference rate, the market rate at the start of the month, and the years left in the adjustment's period at the cash flow timing. The period runs from issue, and starts again at its end if it renews. After a period that does not renew, the adjustment is zero.

| Formula | Adjustment, before the floor and the cap |
|---|---|
| Standard | `((1 + reference rate) / (1 + market rate))^(years left) − 1` |
| Linear | `(reference rate − market rate) × years left` |

The result is held between the floor and the cap. With the limit to the surrender charge, it is then held between minus and plus the policy year's surrender charge. On a partial withdrawal, the adjustment applies to the part above the free amount for the month: one twelfth of the free amount's share of the account value at the start of the month. It is added to the withdrawal paid, and a negative adjustment takes at most the withdrawal. The guaranteed withdrawals of a lifetime income rider take no adjustment.

With dynamic lapse, the month's annual surrender rate is the rate for the policy year times a factor, held between 0 and 1, before it is made monthly. The factor is `1 + sensitivity × (market rate − declared rate)`, held between its floor and its cap. The declared rate is the average of the contract's fixed strategies, weighted by their values at the start of the month. A contract with no fixed strategy cannot take dynamic lapse.

### 3.5 The lifetime income rider

The rider is a guaranteed lifetime withdrawal benefit. A record's contracts are a mix of those that have started their lifetime withdrawals and those that have not. While the mix is part-way, the record is projected as two pools, each with its own account value. Each month's starters move from one pool to the other with their account value.

| Rider term | Effect |
|---|---|
| Benefit base | At the valuation date, the record's benefit base, or the account value if blank. Each premium is added to it, with a bonus in the first policy months if set. |
| Roll-up | At each anniversary for a number of years from issue or from the valuation date: compound, simple on the premiums, or a fixed rate plus a multiple (0 if blank) of the policy year's credited rate. It stops at the first withdrawal unless set to continue. |
| Ratchet | Annual by default: at each anniversary, after the roll-up, the benefit base steps up to the account value if that is higher. After withdrawals have started, it applies unless switched off. |
| Withdrawal percentage | By attained age at the first withdrawal, or from a table by that age and the years waited. It sets the guaranteed annual amount on the benefit base then. |
| Utilization | The cumulative share of contracts withdrawing, by attained age or by policy year, not before the income start conditions (policy years from issue, a minimum age). A record whose withdrawals have started withdraws in full. |
| Efficiency | The share of the guaranteed amount a withdrawing contract takes |
| Income increase | Optional: the guaranteed amount grows at each anniversary with the policy year's credited rate. The ratchet and the increase never both apply. |
| Fee | A share of the benefit base, or of the account value, a year; monthly, or once in the last month of each policy year; for life or for a number of years |
| Excess withdrawals | The partial withdrawal assumption above the unused guaranteed amount reduces the benefit base and the guaranteed amount, pro rata to the account value or dollar for dollar |
| Moneyness | The benefit base over the account value, both at the start of the month, before its premium and any roll-up or ratchet. It is 1 in the issue month. A table of factors by moneyness multiplies the surrender rate, the result capped at 1. |

Each month the withdrawing contracts take the guaranteed amount times the efficiency, divided by 12, from the account value at the cash flow timing, with the partial withdrawal and the fee. In the month the account value runs out, the withdrawing share of the contracts left after that month's decrements stays in force at a zero account value, and the rest lapse with nothing paid. From then on the company pays each contract the guaranteed amount times the efficiency, divided by 12, at the cash flow timing, for life. A roll-up still in its term raises the benefit base and the guaranteed amount at each anniversary, with no part for credited interest, no ratchet and no income increase. There is no premium, fee, surrender, partial withdrawal, annuitization or cash value, and mortality continues. On death the rider pays nothing beyond the account value. On a line with several designs, the withdrawals, fees, company payments and benefit base are also reported for each design held.

### 3.6 The hedge

The hedge is off unless hedge cash flows are turned on, in the Hedging group of the index strategies. With the hedge on, options are bought in the month a term starts. The payoff is received at the cash flow timing in the month the next term starts.

| Cash flow | Month | Amount, in total |
|---|---|---|
| Hedge cost, paid | The month a term starts | The term's option budget |
| Hedge payoff, received | The month the next term starts | `credited rate − floor`, at least 0, times the strategy's account value at the term's start for the contracts in force then |

Both are at the cash flow timing, and both are in the net cash flow and its present value. The credited rate is the rate the strategy credits at the term's end, after the floor and the credit multiplier. A fixed strategy has no hedge.

The term in progress at the valuation date has no cost, as its options were bought before that date. Its payoff is included only when the payoff of options held at the valuation date is turned on. It is then on the strategy's account value at the valuation date.

For a line with the hedge, the monthly cash flows of the line and of a policy's detail have the hedge cost and the hedge payoff, in total and for each hedged strategy. The summary has the present value of each. The present values of outgo include the hedge cost less the hedge payoff. An asset solve on the liability cash flows reads them with the rest.

In the financial statements, a line with the hedge has two lines of its own among the revenues: Hedge payoffs on index options, and Index options bought for the hedge, shown negative. Both are in pre-tax income and in the assets' cash.

### 3.7 The option budget as the credit

A specified credit whose Credit is The option budget credits its option budget, grown over the term, in place of a credit by policy year. Nothing is solved or priced, and no index is read.

| Term | Credit rate, before the floor and the multiplier |
|---|---|
| A term that starts in the projection | `option budget × (1 + growth rate)^(term months / 12)` |
| The term in progress at the valuation date | The record's current rate. Without one, the same formula, with the budget and the growth rate read at the projection start and the budget for the policy year the term started in. |

| Input | When it is read, and what it is |
|---|---|
| Option budget | At the term's start, for the policy year it starts in: the share by policy year, a scenario rate, or an earned rate less a target spread. At least 0. Blank: 0. |
| Growth rate | At the term's start: the interest rate scenario's rate for a tenor equal to the term's length, as an annual effective rate |

If the interest rate scenarios have no tenor of the term's length, the growth rate is interpolated linearly in the tenor between the two nearest tenors. Below the shortest tenor it is the shortest tenor's rate, and above the longest it is the longest's. With no interest rate scenarios there is no growth. The strategy page shows the rate read in a read-only row, Credit grows over the term at.

The credit rate is then held at least at the floor and multiplied by the credit multiplier, as for any specified credit. The option budget reported is the budget times the strategy's account value at the term's start, not the grown credit. With the hedge, the payoff on such a strategy is its credit rate less the floor.

### 3.8 Expenses and commissions

Each item's amount in a month, in total:

| Charged on | Maintenance expense or commission | Acquisition expense |
|---|---|---|
| Per policy | `annual amount × contracts / 12` | `amount × contracts`, in the issue month |
| Premium | `share × the month's premiums` | The same, on premiums in policy year 1 |
| Premiums paid to date | `annual share × premiums paid to date per contract × contracts / 12` | The same, in policy year 1 |
| Account value | `annual share × account value / 12` | The same, in policy year 1 |
| Indexed account value, fixed account value | `annual share × the indexed, or the fixed, strategies' account value / 12` | The same, in policy year 1 |

The contracts in force and the account value are those at the start of the month. The rate is the one for the policy year: a single rate, or a rate for each policy year from the item's From policy year, the last repeating. An item is charged from its From to its To policy year and not outside them. An acquisition item is charged in the issue month or in policy year 1, whatever its From and To. A contract issued before the projection start has no issue month in the projection, so it takes no acquisition expense per contract.

Premiums paid to date per contract are the record's, or rebuilt from the premium schedule since issue, plus each premium paid in the projection. Each amount is multiplied by the item's inflation index, `(1 + inflation rate)^(months since the start of the first projected month / 12)`, which is 1 in the first projected month. Each expense item is also multiplied by the expense scale. Premium tax is its share of the month's premiums, with no scale.

A commission is heaped in policy year 1 and renewal after, unless it is set to heaped or to renewal in every year. Heaped amounts are reported as upfront commissions and renewal amounts as trail commissions. A chargeback is the commission paid per contract since issue on the items charged back, the upfront commissions only or all, times the deaths and the surrenders, times their shares for the policy year, 0 after the last year given. A commission set not to be charged back is paid but stays out of that base.

Each item has its own column, named from its name, in each contract's monthly detail and in the aggregate cash flows. The item columns add up to the expense and commission totals, except for premium tax.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of three: the present value of future benefits, expenses and commissions less premiums, with the hedge cost less the hedge payoff, at the discount rate, with no floor; the account value; the cash value | Projection items, not statutory reserves |
| US statutory, legacy | The Commissioners' Annuity Reserve Valuation Method with updated market values (Actuarial Guideline 35 Type 2), on the integrated benefit streams of Actuarial Guideline 33. The fund is the floor path of the strategies plus the option value of the indexed credit above it, priced on a flat lognormal index. It is calculated at the valuation date and on anniversaries, and interpolated between. The reserve is the greatest present value, and not less than the cash value. A market value adjustment, a lifetime income rider and flexible premium contracts on the change-in-fund basis are each valued. A strategy on returns given by policy year, a strategy crediting its option budget, and a rider whose income or roll-up grows with credited interest, are left out and counted. | Unvetted |
| US statutory, VM-22 | Not available | Not available |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the contract's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the contract's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the account value in force and the investment component is what a surrender pays less a positive market value adjustment, a maturity up to its account value, and partial withdrawals and annuitized account values whole. On a death it is what a surrender would pay before any market value adjustment, capped at the death benefit paid. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

A valuation reads index levels from the index scenario set named on its own Scenarios and rates page, never from the model's or a projection's. With none named, an index strategy crediting from an index on the scenarios sees a flat index and a return of 0 on every path, with no dividend yield taken off. A strategy crediting from returns given by policy year, a declared rate or its option budget is unchanged. A set that lacks an index a strategy names runs that strategy flat, and the close says so once.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's contracts as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

## 5. A worked example

One record: 1,000 single premium contracts, male, issued at age 60 on 1 March 2025, each with an account value of 100,000 at the valuation date of 31 January 2026. Each contract holds 60,000 in a capped index strategy and 40,000 in a fixed strategy.

The in-force file is the position at the last moment of the valuation date, so each contract has completed 11 policy months. The first projected month, February 2026, is the twelfth month of policy year 1. The index strategy's annual term started at issue and ends at the end of February, so its credit falls in the first month. Its index return to the valuation date is 0.03. The surrender charge in February and in the cash value at the valuation date is policy year 1's. The cash value at the end of February takes policy year 2's.

| Assumption | Value |
|---|---|
| Index strategy | Cap, 12-month term, cap 0.05, floor 0, participation 1, option budget 0.03 of the strategy's account value |
| Index | Grows at 0.06 a year |
| Fixed strategy | Declared rate 0.03 |
| Surrender charge, policy years 1 to 7 | 0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01 |
| Free amount | 0.10 |
| Surrender rate | 0.05 a year |
| Mortality | 2012 IAM period table with Scale G2 improvement |
| Maintenance expense | 75 per contract per year, no inflation |
| Discount rate | 0.045 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

The monthly interest factor of the fixed strategy is `1.03^(1/12)`, which is 1.0024662698.

| Step | Calculation | Result |
|---|---|---:|
| Cash value at the valuation date, in total | 1,000 × 100,000 × (0.10 + 0.90 × 0.93) | 93,700,000.00 <!-- check: opening_cash_value_total file=policy_summary --> |
| Fixed strategy per contract at mid-month | 40,000 × 1.0024662698^0.5 | 40,049.2950 |
| Account value per contract at mid-month | 60,000 + 40,049.2950 | 100,049.2950 <!-- check: death_benefit_per_policy month=1 --> |
| Annual rate of death at attained age 60 in 2026 | 0.005096 <!-- check: qx_table month=1 --> × 0.8092956890 <!-- check: improvement_factor month=1 --> | 0.0041241708 <!-- check: qx_annual month=1 --> |
| Monthly rate of death | 1 − (1 − 0.0041241708)^(1/12) | 0.0003443323 <!-- check: qx_monthly month=1 --> |
| Deaths | 1,000 × 0.0003443323 | 0.3443323 <!-- check: deaths month=1 --> |
| Monthly surrender rate | 1 − 0.95^(1/12) | 0.0042653188 <!-- check: wx_monthly month=1 --> |
| Surrenders | (1,000 − 0.3443323) × 0.0042653188 | 4.2638501 <!-- check: lapses month=1 --> |
| Death benefits, in total | 0.3443323 × 100,049.2950 | 34,450.20 <!-- check: death_benefits month=1 --> |
| Surrender value per contract | 0.10 × 100,049.2950 + 0.90 × 100,049.2950 × 0.93 | 93,746.1894 <!-- check: cash_value_per_policy_at_timing month=1 --> |
| Surrenders paid, in total | 4.2638501 × 93,746.1894 | 399,719.70 <!-- check: surrenders month=1 --> |
| Surrender charges kept, in total | 4.2638501 × 0.90 × 100,049.2950 × 0.07 | 26,875.50 <!-- check: surrender_charges month=1 --> |
| Contracts staying | 1,000 − 0.3443323 − 4.2638501 | 995.3918176 <!-- check: inforce_bom month=2 --> |
| Index return over the term | 1.03 × 1.06^(1/12) − 1 = 1.03 × 1.0048675506 − 1 | 0.0350135771 <!-- check: term_return_CAP month=1 --> |
| Credit rate | 0.0350135771, held between the floor 0 and the cap 0.05 | 0.0350135771 <!-- check: credited_rate_CAP month=1 --> |
| Index credit, in total | 995.3918176 × 60,000 × 0.0350135771 | 2,091,133.69 <!-- check: index_credit_CAP month=1 --> |
| Index strategy at month-end, in total | 995.3918176 × 60,000 × 1.0350135771 | 61,814,642.75 <!-- check: av_CAP month=1 --> |
| Fixed strategy at month-end, in total | 995.3918176 × 40,000 × 1.0024662698 | 39,913,868.90 <!-- check: av_FIXED month=1 --> |
| Account value per contract at month-end | 60,000 × 1.0350135771 + 40,000 × 1.0024662698 | 102,199.4654 <!-- check: death_benefit_per_policy_bom month=2 --> |
| Account value in force at month-end | 995.3918176 × 102,199.4654 | 101,728,511.6 <!-- check: account_value_eom month=1 --> |
| Maintenance expenses, in total | 1,000 × 75 / 12 | 6,250.00 <!-- check: maintenance_expenses month=1 --> |
| Net cash flow, in total | −34,450.20 − 399,719.70 − 6,250.00 | (440,419.90) <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.045^(−0.5 / 12) | 0.99816764 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow, in total | (440,419.90) × 0.99816764 | (439,612.89) <!-- check: pv_net_cash_flow month=1 --> |
| Cash value per contract at month-end | 102,199.4654 × (0.10 + 0.90 × 0.94) | 96,680.69 <!-- check: cash_value_per_policy_eom month=1 --> |
| Option budget of the next term, in March, in total | 0.03 × 61,814,642.75 | 1,854,439.28 <!-- check: option_budget month=2 --> |

The contracts that died or surrendered in February were paid their value before the index credit. The second month starts from 995.3918176 contracts and an account value of 101,728,511.6 <!-- check: account_value_bom month=2 -->.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- An index strategy is one account on one term clock, not a segment per premium. A premium paid during a term earns the whole term's credit. This is exact for a single premium and an approximation for flexible premiums, which can overstate or understate the credit.
- Without the hedge, the option budget is reported but is not a cash flow. With it, the hedge is its cost and its payoff. No option is carried as an asset or valued between the two.
- The hedge payoff is on the strategy's whole account value at the term's start. Contracts that die, surrender or annuitize during the term receive no credit, so their share of the payoff stays with the company. No allowance is made for them when the options are bought.
- A premium paid during a term is not hedged. A premium added during the term can increase the credited interest without increasing the payoff. The payoff can still exceed the credit paid to the contracts that stay.
- A term that ends after the last projected month has no hedge cost and no hedge payoff. The last month can hold a term's credit with no payoff.
- The hedge is not ceded under any reinsurance. Of the projection reserves, only the present value includes it. Every amount solved from assets projected against the liability cash flows includes it, such as the EBS best estimate liability on the scenario-based approach. The US statutory formula reserves (Actuarial Guideline 35) do not, and IFRS 17 leaves it out of the fulfillment cash flows.
- An option budget read from a scenario rate, or an earned rate less a target spread, is one annual rate whatever the term's length. A term longer than 12 months takes it as the whole term's budget, in a renewal and in a credit on the option budget. A budget by policy year is the whole term's budget.
- A credit on the option budget is the budget grown at the scenario rate, whatever the index does. It is not priced, and it is not valued on the US statutory basis.
- Nothing is moved between strategies at the end of a term.
- An annuitization pays the account value out. The payout annuity that follows is not projected.
- Every contract in force pays its scheduled flexible premium, except while the company pays lifetime income after the account value runs out. The premium can change by policy year as a multiple of the schedule, but there is no assumption for a share of contracts that stop paying.
- A partial withdrawal takes no surrender charge. Above the free amount, it takes the market value adjustment.
- The free amount is a share of the account value, from the first policy year. It is not a share of premiums and is not reduced by withdrawals already taken in the year.
- Surrender charges run from issue. They do not start again at a term end.
- The death benefit is the account value, or the minimum cash value if greater. There is no return of premium and no guaranteed minimum death benefit. Yearly renewable term reinsurance is refused, as there is no amount at risk.
- A contract that dies, surrenders or annuitizes in the month its term ends is paid its value before that term's credit.
- Dynamic lapse is linear in the gap between one market rate and the fixed strategies' declared rate. A record with dynamic lapse and no fixed strategy is refused. It loads with a fixed strategy added to its strategies at a value of 0.
- The market rate in the market value adjustment is read at one named point on the curve for the whole period.
- There are no bailout provisions, required minimum distributions, or waivers for nursing home care or terminal illness.
- The lifetime income rider is single life. There is no spousal continuation, step-up election, income doubler or death benefit on the benefit base. A maturity age cannot be set with the rider.
- The withdrawing contracts of a record are one pool, whatever age they started at. They share one account value per contract and run out together. The ratchet after withdrawals treats them as having one benefit base. Records split by the age withdrawals started keep them apart.
- Inputs are checked for form and range, not for plausibility. A cap far above what the option budget buys runs without comment.

## 7. How it was checked

An independent calculation recomputes the projection month by month from the in-force file, the assumptions, the index and interest rate scenarios and the published mortality tables. It shares no code with the projection and compares every month of every contract, with the projection reserve on the present value of cash flows at the valuation date and each month-end. Its cases are:

- a single premium basis with every method: cap, participation with and without a cap, spread, trigger, a two-year term, a total-return index with a dividend yield, returns given by policy year, a specified credit every three years, a monthly average, a monthly sum, the spread before participation, and fixed strategies by policy year and from the interest rate scenario, with the minimum cash value, partial withdrawals and annuitization;
- the same basis on a falling scenario, with every contract surrendered at the horizon, and with a premium load, a credit multiplier and a different scenario tenor;
- index scenarios shorter than the projection, the last level repeating;
- a market value adjustment on surrenders and on partial withdrawals above the free amount;
- two specified strategies crediting their option budget on rising rates, one budget on the five-year rate less a spread and one by policy year, each grown over the term at a rate interpolated between the scenario's tenors;
- the same strategies with the hedge: each strategy's cost and payoff, in the net cash flow, the present values and the reserve, with the payoff of options held at the valuation date included and not included;
- a flexible premium basis with a bonus, a policy fee, a rider fee and dynamic lapse, also at a high discount rate. Dynamic lapse is recomputed on the record's first fixed strategy only;
- a fixed account, a cap and a trigger strategy on their own index path, with a new sale split by its premium allocation;
- the refusal of a floor times a credit multiplier at −1 or below.

Separate independent checks cover:

- the lifetime income rider, on its own test contracts: the two pools, the roll-ups, the ratchet, premiums, the withdrawals and fee, excess withdrawals pro rata and dollar for dollar, moneyness, the account value running out and the payments for life, and the income designs (the benefit base bonus, the roll-up on the credited rate, the income increase, the income start conditions and the annual fee). It takes the account value from the projection's output. The projection reserves and present values of contracts with the rider are not recomputed from the raw inputs by any check;
- the renewal solve, against closed-form benchmarks and on the projection's solved caps, participation rates and spreads, on each kind of budget;
- the fixed strategy credited at the asset portfolio's earned rate;
- the US statutory reserve under Actuarial Guideline 35: analytic values for capped annual point-to-point strategies, a fixed account beside a cap, two indices, and several strategies with a lifetime income rider withdrawing; and one capped strategy with the minimum cash value, free withdrawals, a rider fee and a market value adjustment;
- a cap sensitivity's effect on the present values and the option budget;
- the expense and commission items on every base the product takes, with the premium tax and the commission chargebacks: each item's column and the totals, by policy and in aggregate, for contracts in force and for new sales.

No independent calculation covers these, among the features no check runs:

- the projection reserves and present values of contracts with the lifetime income rider, recomputed from the raw inputs;
- the rider's account value, crediting and charges together with the rider (each is checked on its own);
- dynamic lapse on the value-weighted average of several fixed strategies;
- maturity at an age;
- a shock at an anniversary;
- deaths or surrenders spread evenly within the year;
- the Model 805 options of the minimum cash value;
- coinsurance and modified coinsurance;
- a monthly average term part-way through at the valuation date;
- the EBS valuation of this product;
- the IFRS 17 measurement of this product.

Last reviewed: 2026-12-25, 0.3.1.
