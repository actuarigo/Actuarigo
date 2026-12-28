# Fixed deferred annuity

A fixed deferred annuity holds an account value that earns a declared rate. Deaths, surrenders, annuitizations and maturities take contracts out of force. Partial withdrawals and fees reduce the account value. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Premiums | Single premium, or flexible premium on a schedule (annual, semiannual, quarterly or monthly, for a number of years) |
| Crediting | A declared rate held for a guarantee period, then reset. The current rate can be fixed or linked to an interest rate scenario. The new business and renewal rates can also use the rate earned by the asset portfolio. A scenario or earned rate can use a multiplier and a spread. A floor and a ceiling apply. |
| Surrender charge | A share of the account value by policy year, counted from issue |
| Free amount | A share of the account value that takes no surrender charge and no market value adjustment on a surrender |
| Market value adjustment | On the part of a surrender above the free amount, over the guarantee period, which may renew |
| Minimum cash value | A share of premiums accumulated at a rate, less an annual fee, with the NAIC Model 805 options |
| Partial withdrawals | A share of the account value each policy year |
| Policy fee | An annual amount per contract, taken monthly from the account value |
| Premium loads and bonuses | A share of each premium, by policy year |
| Annuitization | A share of contracts each year; their account value is paid out |
| Maturity | At an attained age; the account value is paid |
| Lifetime income rider | A guaranteed lifetime withdrawal benefit, with roll-up, ratchet and utilization |
| Surrenders | By policy year, with an optional dynamic lapse adjustment for the gap between a market rate and the credited rate |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per contract, on premium, on premiums paid to date or on account value, for the policy years given. Commission chargebacks on death and surrender. |
| Reinsurance | Coinsurance and modified coinsurance, by share of the contract. Funds withheld is projected as modified coinsurance. |
| New business | From a sales plan, each contract issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per contract, or per group of identical contracts. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | Select the rate in the mortality table |
| Plan code | Lets an assumption vary by plan |
| Policies per record | Contracts in the record. Blank: 1. |
| Account value | Per contract, at the valuation date |
| Premium | Per contract. Single premium: the premium paid. Flexible premium: the scheduled amount per payment. |
| Premium mode and premium-paying years | Flexible premium only. If blank, the mode is single and the period is one year. A blank mode stays single even if the record gives a longer period. |
| Premium by policy year | Optional. Flexible premium: the amount per payment in each policy year, the last repeating. |
| Premiums paid to date | Optional. Per contract, from issue to the valuation date. Single premium: the minimum cash value is rebuilt from it in place of the premium. |
| Commission paid | Optional. Per contract, before the valuation date, on the chargeback base. Only with commission chargebacks: a record giving it on a line without them is refused. Blank: rebuilt from the premiums paid since issue at the rates of the commission items on premium that are charged back; items on other bases are not rebuilt. |
| Credited rate | Optional. The rate declared for the rest of the guarantee period in progress. Blank: set from the crediting assumptions. |
| Minimum cash value | Per contract at the valuation date. If blank, the minimum is rebuilt from premiums since issue without withdrawals. A record with a minimum cash value and lifetime withdrawals already started is refused if the opening minimum is blank. |
| Lifetime income rider fields | Optional. The benefit base (blank: the account value), whether withdrawals have started, the age they started (blank: the attained age at the valuation date), and the rider's design. A record rolled forward by the program also carries the guaranteed amount, the share of contracts already withdrawing, the base a simple roll-up runs on, and the roll-up anniversaries already credited. More anniversaries than the term of a roll-up counted from the valuation date are refused. For a roll-up counted from issue they are not read, and the run log says so once for the line. |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused.

An optional second file gives each contract's fund by calendar year of deposit: the share of the account value at the valuation date that came from each year's money. Only the US statutory reserve on the change-in-fund basis reads it. A contract with no rows has its whole fund from its issue year, and shares that do not add to 1 are scaled to 1. A row with a zero share is dropped. A positive share dated before the issue year or after the valuation year is refused.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | Surrender charge by policy year; free amount, and whether it applies on a full surrender; market value adjustment (market rate, whether it renews, floor, cap, formula, limit to the surrender charge); minimum cash value (share of premium, rate, annual fee, and the Model 805 options) |
| Premiums | Single or flexible; for flexible, the scheduled premium (each record's, or a share of the account value), mode, paying years and a multiple by policy year; premium tax; loads and bonuses by policy year |
| Crediting rates | Guarantee period in months; the current rate, the renewal rate and the rate for new business; floor and ceiling; keeping the current rate for the whole projection |
| Fees | Policy fee; maturity age |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly |
| Surrenders | Rates by policy year, scale and addition; a shock at an anniversary; surrenders within the year at a constant rate or spread evenly; dynamic lapse (market rate, sensitivity, floor, cap) |
| Partial withdrawals | Share of account value by policy year, or a table |
| Annuitization | Share of contracts annuitizing each year |
| Commissions | A list of commissions (3.5), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on death and on surrender, by policy year |
| Expenses | A list of expenses (3.5), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; a scale on every expense |
| Riders | Lifetime income riders: the rider's terms, and utilization, efficiency and a surrender factor by moneyness |
| Valuation settings | The reserve method a projection holds (4); the legacy US statutory settings file; read only by the US statutory reserve, the annuity purchase basis and the rate guarantee on future premiums |
| Modeling | Discount rate; surrender everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code.

The Model 805 options of the minimum cash value, each optional:

| Option | Effect |
|---|---|
| Rate from the CMT | The five-year constant maturity Treasury rate, rounded to the nearest 0.0005, less 0.0125, held between a floor and 0.03, in place of the fixed rate |
| Redetermination | The rate set again every given number of policy years, from a CMT series of one rate a calendar year. For a year the series lacks, the rate in force is kept. |
| Fee timing | Annual fee taken once at the start or end of the policy year instead of monthly. A start-of-year fee is taken at the first month's cash flow timing in the monthly detail. When the opening minimum in the policy summary is rebuilt, the fee is taken at the start of the month. |
| Premium tax | A share of each premium taken off the minimum |
| Present value test | Single premium only. Section 6 check at policy anniversaries, against the maturity value discounted at the crediting floor plus a margin of at most 0.01 (the default). The issue premium earns the fixed crediting floor and takes the scheduled surrender charges. Prior withdrawals are excluded. A shortfall is a warning and does not change the values. |
| Maturity income | The yearly payment of a whole life annuity due that the minimum buys at maturity, on a table and rate given, reported in the policy summary. Unless a number of years is given, maturity is the later of the 10th policy anniversary and the anniversary at age 70. The opening minimum is rolled forward with scheduled rate redeterminations and fees, without withdrawals. |

No input is required. A blank surrender charge, free amount, policy fee, partial withdrawal, annuitization rate, expense, commission or premium tax is zero. An expense item with no base is charged per contract, and a commission item with no base on premium. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1. A blank new business rate is the renewal rate. In a crediting rate, a blank current or renewal rate is 0, a blank scale is 1 and a blank spread is 0. A policy that the ceiling's rules or table give nothing takes the blank ceiling. In mortality improvement, a blank yearly rate is 0, a blank base year is 2015, and a blank last year or number of years is no limit. A policy that the yearly rate's table has no row for is improved on the scale beside it. A blank market rate gives no market value adjustment. If no minimum cash value basis is supplied, no minimum is projected. On the annuity purchase basis, a blank mortality is an annuity certain and a blank rate is 0. A blank guarantee period is one month. A blank share withdrawn is 0, and so is a blank shock at an anniversary. A blank share taking lifetime income is 0: no contract starts its withdrawals. A surrender factor by moneyness left blank is 1, and a point with no moneyness is not used. A blank floor is 0 and a blank ceiling is 1. The market value adjustment's period is the guarantee period, and a different one is refused. If the choice of whether the adjustment renews is blank, it does not. A blank floor or cap of the adjustment is no limit. A blank dynamic lapse sensitivity or floor is 0, and a blank cap is no limit. A blank market rate of a dynamic lapse is 0. On the lifetime income rider, the blank choices are that the roll-up stops at the first withdrawal and that step-ups continue after withdrawals start. A surrender charge entered for seven policy years is zero from the eighth. If the choice of whether the free amount applies on a full surrender is blank, it applies. A free amount read for each contract must be between 0 and 1, and a maturity age read for each contract a whole age from 1 to 150, or 0 for none.

## 3. The month, in order

The projection runs month by month from the day after the valuation date. Policy months are counted from the issue date.

| Conversion | Formula |
|---|---|
| Monthly rate of death, surrender or annuitization, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate of death or surrender, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Monthly interest factor | `(1 + annual rate)^(1/12)` |

Annuitization uses the constant monthly rate. A shock at an anniversary puts the shock's share of the year's surrender rate in the first month of the policy year and spreads the rest over the other eleven.

Regular liability cash flows are paid and discounted at the cash flow timing. A forced lapse at the horizon is paid and discounted at the end of the last month. The cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Contracts in force and account value are those at the end of the month before. The credited rate for the month is set. |
| Cash flow timing | Interest is credited to this point. Premium, partial withdrawal and policy fee move the account value. Deaths, surrenders, annuitizations and maturities leave and are paid. Expenses and commissions are paid. |
| End | Interest is credited for the rest of the month. The contracts that stay have their month-end account value and cash value. |

For one group of contracts, each month:

1. The credited rate is set. At the start of the projection it is the in-force credited rate, held between the floor and the ceiling, to the end of the guarantee period in progress. If the in-force rate is blank, the current assumption applies partway through a period or when the current rate is kept. Otherwise an existing contract whose period starts on the first projected day uses the renewal rate. At the start of each later guarantee period the rate is reset: to the new business rate in a contract's first month, and to the renewal rate otherwise. In other months it does not change. With the current rate kept, it is never reset.
2. Interest is credited on the account value from the start of the month to the cash flow timing.
3. A premium due this month is added, less its load, plus its bonus. A single premium is due only in the issue month. A flexible premium is due on each scheduled date within its paying years.
4. The partial withdrawal is the account value at the start of the month, times the policy year's share, divided by 12. It is at most the cash value at the start of the month. The group withdrawal is the per-contract amount times the contracts in force at the start of the month, before deaths and surrenders. The withdrawal and one twelfth of the policy fee are deducted.
5. If those deductions would take the account value to zero or below, they are cut back in proportion to what is there and the account value is zero. Every contract in the group leaves this month. Each is paid the minimum cash value, or nothing if the contract has none. A lifetime income rider keeps its withdrawing contracts in force (3.4).
6. Deaths are the contracts in force times the monthly rate of death. Surrenders are the monthly surrender rate times the contracts that did not die. Annuitizations are the monthly annuitization rate times the contracts that did neither.
7. A death is paid the account value at the cash flow timing, or the minimum cash value if greater.
8. A surrender is paid `free amount × account value + (1 − free amount) × account value × (1 + market value adjustment − surrender charge)`. The payment is at least zero and at least the minimum cash value. If the free amount does not apply on a full surrender, the free amount in the formula is zero.
9. An annuitization is paid the account value, or the minimum cash value if greater. No payout annuity is projected from it.
10. With a maturity age, the contracts still in force in the last month before the policy anniversary at that age mature, after that month's deaths, surrenders and annuitizations. Each is paid the account value at the cash flow timing, or the minimum cash value if greater.
11. Interest is credited on the remaining account value from the cash flow timing to the end of the month, for the contracts that stay.
12. Expenses and commissions are calculated item by item on the contracts and account value at the start of the month and on the month's premium (3.5).
13. The net cash flow is premiums, less death benefits, surrenders, partial withdrawals, maturities, annuitization payments, lifetime income payments, expenses, and commissions net of chargebacks. It is discounted from the cash flow timing at the discount rate.
14. With surrender everything at the horizon, the contracts still in force at the end of the last month leave then. Each is paid its month-end account value, with no surrender charge, market value adjustment or minimum cash value, discounted from the month-end.

The cash value at a month-end is the account value then, with the surrender charge and market value adjustment of the month that follows, and at least the minimum cash value at that point.

### 3.1 The market value adjustment

Both formulas use the credited rate of the guarantee period in progress, the market rate at the start of the month, and the years left in the guarantee period at the cash flow timing.

| Formula | Adjustment, before the floor and the cap |
|---|---|
| Standard | `((1 + credited rate) / (1 + market rate))^(years left) − 1` |
| Linear | `(credited rate − market rate) × years left` |

The result is held between the floor and the cap. With the limit to the surrender charge, it is then held between minus and plus the policy year's surrender charge. The market rate is a fixed rate, or a point on the interest rate scenario with a multiplier and a spread. After a period that does not renew, the adjustment is zero.

### 3.2 Dynamic lapse

With the adjustment switched on, the month's annual surrender rate is the rate for the policy year times a factor, held between 0 and 1, before it is made monthly. The factor is `1 + sensitivity × (market rate − credited rate)`, held between its floor and its cap. The market rate is read at the start of the month.

### 3.3 The minimum cash value

Each month the minimum cash value grows at its own rate to the cash flow timing and takes its share of any premium. The partial withdrawal and one twelfth of its annual fee reduce it, and it is not less than zero. It then grows to the end of the month. With the Model 805 premium tax, that share of each premium comes off with the premium. The run log warns of records whose minimum cash value at the valuation date, given or rebuilt, is above 1.5 times their account value.

### 3.4 The lifetime income rider

The rider keeps a benefit base that rolls up and ratchets at policy anniversaries. If the roll-up term is blank, no roll-up applies. Contracts start their lifetime withdrawals by a utilization assumption. The first withdrawal percentage applies below the first listed age unless an income start condition delays election.

Each month the guaranteed amount times the efficiency, and the rider fee, come out of the account value at the cash flow timing. The surrender rate can be scaled by moneyness, the benefit base over the account value, both at the start of the month before its premium and any roll-up or ratchet. Moneyness is 1 in the issue month. When the account value runs out, the withdrawing contracts stay in force and the company pays the guaranteed amount times the efficiency for life. A roll-up still in its term then raises the benefit base and the guaranteed amount at each anniversary, with no part for credited interest, no ratchet and no income increase.

### 3.5 Expenses and commissions

Each item's amount in a month, in total:

| Charged on | Maintenance expense or commission | Acquisition expense |
|---|---|---|
| Per policy | `annual amount × contracts / 12` | `amount × contracts`, in the issue month |
| Premium | `share × the month's premiums` | The same, on premiums in policy year 1 |
| Premiums paid to date | `annual share × premiums paid to date per contract × contracts / 12` | The same, in policy year 1 |
| Account value | `annual share × account value / 12` | The same, in policy year 1 |

The contracts in force and the account value are those at the start of the month. The rate is the one for the policy year: a single rate, or a rate for each policy year from the item's From policy year, the last repeating. An item is charged from its From to its To policy year and not outside them. An acquisition item is charged in the issue month or in policy year 1, whatever its From and To. A contract issued before the projection start has no issue month in the projection, so it takes no acquisition expense per contract.

Premiums paid to date per contract are the record's, or rebuilt from the premium schedule since issue, plus each premium paid in the projection. Each amount is multiplied by the item's inflation index, `(1 + inflation rate)^(months since the start of the first projected month / 12)`, which is 1 in the first projected month. Each expense item is also multiplied by the expense scale. Premium tax is its share of the month's premiums, with no scale.

A commission is heaped in policy year 1 and renewal after, unless it is set to heaped or to renewal in every year. Heaped amounts are reported as upfront commissions and renewal amounts as trail commissions. A chargeback is the commission paid per contract since issue on the items charged back, the upfront commissions only or all, times the deaths and the surrenders, times their shares for the policy year, 0 after the last year given. A commission set not to be charged back is paid but stays out of that base.

Each item has its own column, named from its name, in each contract's monthly detail and in the aggregate cash flows. The item columns add up to the expense and commission totals, except for premium tax.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of three: the present value of future benefits, expenses and commissions less premiums, at the discount rate, with no floor; the account value; the cash value | Projection items, not statutory reserves |
| US statutory, legacy | The Commissioners' Annuity Reserve Valuation Method with integrated benefit streams (Actuarial Guideline 33). Surrender is tested at the valuation date. Immediate annuitization is tested there only at issue or on an anniversary. At later anniversaries, surrender, annuitization and a free partial withdrawal followed by either are tested. The reserve is the greatest present value, and not less than the cash value payable at each valuation point, with that point's market value adjustment. A market value adjustment, a lifetime income rider and flexible premium contracts on the change-in-fund basis are each valued. Rider payments beyond the explicit projection are valued as an annual annuity immediate at the Plan A rate. | Unvetted |
| US statutory, VM-22 | Not available | Not available |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the contract's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the contract's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the account value in force and the investment component is what a surrender pays less a positive market value adjustment, a maturity up to its account value, and partial withdrawals and annuitized account values whole. On a death it is what a surrender would pay before any market value adjustment, capped at the death benefit paid. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's contracts as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

## 5. A worked example

One record: 1,000 single premium contracts, male, issued at age 60 on 1 February 2023, each with an account value of 100,000 at the valuation date of 31 January 2026.

The in-force file is the position at the last moment of the valuation date, so each contract has completed three policy years. The first projected month, February 2026, is the first month of policy year 4. It starts a guarantee period, so the renewal rate applies. The cash value at the valuation date takes the policy year 4 surrender charge.

| Assumption | Value |
|---|---|
| Renewal rate | 0.045, guaranteed one year at a time |
| Surrender charge, policy years 1 to 7 | 0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01 |
| Free amount | 0.10 |
| Surrender rate | 0.05 a year |
| Mortality | 2012 IAM period table with Scale G2 improvement: 0.005470029562 at attained age 63 in 2026 |
| Maintenance expense | 75 per contract per year, no inflation |
| Renewal commission | 0.0025 of account value per year |
| Discount rate | 0.045 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

The monthly interest factor is `1.045^(1/12)`, which is 1.0036748094.

| Step | Calculation | Result |
|---|---|---:|
| Cash value at the valuation date, in total | 1,000 × 100,000 × (0.10 + 0.90 × 0.96) | 96,400,000.00 <!-- check: opening_cash_value_total file=policy_summary --> |
| Account value per contract at mid-month | 100,000 × 1.0036748094^0.5 | 100,183.5720 <!-- check: death_benefit_per_policy month=1 --> |
| Monthly rate of death | 1 − (1 − 0.005470029562)^(1/12) | 0.0004569826312 |
| Deaths | 1,000 × 0.0004569826312 | 0.4569826312 <!-- check: deaths month=1 --> |
| Monthly surrender rate | 1 − 0.95^(1/12) | 0.0042653187776 |
| Surrenders | (1,000 − 0.4569826312) × 0.0042653187776 | 4.2633696010 <!-- check: lapses month=1 --> |
| Death benefits | 0.4569826312 × 100,183.5720 | 45,782.1523 <!-- check: death_benefits month=1 --> |
| Surrender value per contract | 0.10 × 100,183.5720 + 0.90 × 100,183.5720 × 0.96 | 96,576.9634 <!-- check: cash_value_per_policy_at_timing month=1 --> |
| Surrenders paid | 4.2633696010 × 96,576.9634 | 411,743.2899 <!-- check: surrenders month=1 --> |
| Surrender charges kept | 4.2633696010 × 0.90 × 100,183.5720 × 0.04 | 15,376.31 <!-- check: surrender_charges month=1 --> |
| Contracts staying | 1,000 − 0.4569826312 − 4.2633696010 | 995.2796477678 <!-- check: inforce_bom month=2 --> |
| Account value per contract at month-end | 100,000 × 1.0036748094 | 100,367.48094 |
| Account value in force at month-end | 995.2796477678 × 100,367.48094 | 99,893,711.08 <!-- check: account_value_eom month=1 --> |
| Maintenance expenses | 1,000 × 75 / 12 | 6,250.00 <!-- check: maintenance_expenses month=1 --> |
| Commissions | 100,000,000 × 0.0025 / 12 | 20,833.3333 <!-- check: commissions month=1 --> |
| Net cash flow | −45,782.1523 − 411,743.2899 − 6,250.00 − 20,833.3333 | (484,608.78) <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.045^(−0.5 / 12) | 0.99816764 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | (484,608.78) × 0.99816764 | (483,720.80) <!-- check: pv_net_cash_flow month=1 --> |
| Cash value per contract at month-end | 100,367.48094 × (0.10 + 0.90 × 0.96) | 96,754.25 <!-- check: cash_value_per_policy_eom month=1 --> |

The second month starts from 995.2796477678 contracts and an account value of 99,893,711.08 <!-- check: account_value_bom month=2 -->.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- An annuitization pays the account value out. The payout annuity that follows is not projected.
- A contract has one credited rate. Premiums paid at different times do not carry separate rate guarantees.
- Every contract in force pays its scheduled flexible premium, except while the company pays lifetime income after the account value runs out. The premium can change by policy year as a multiple of the schedule, but there is no assumption for a share of contracts that stop paying.
- A partial withdrawal takes no surrender charge and no market value adjustment, including the part above the free amount.
- The free amount is a share of the account value, from the first policy year. It is not a share of premiums and is not reduced by withdrawals already taken in the year.
- Surrender charges run from issue. They do not start again when a guarantee period renews.
- The death benefit is the account value, or the minimum cash value if greater. There is no return of premium and no guaranteed minimum death benefit.
- Dynamic lapse is linear in the gap between one market rate and the credited rate.
- The market rate in the market value adjustment is read at one named point on the curve for the whole period. It does not move to the point matching the time left.
- There are no bailout provisions, required minimum distributions, or waivers for nursing home care or terminal illness.
- Inputs are checked for form and range, not for plausibility. A high credited rate within the floor and ceiling does not warn because it exceeds the discount rate. An in-force rate outside those bounds is clipped and reported in the run log.
- Yearly renewable term reinsurance is refused: the death benefit is the account value, so there is no amount at risk.
- The lifetime income rider is single life. There is no spousal continuation, step-up election, income doubler or death benefit on the benefit base. A maturity age cannot be set with the rider.
- Where the rider's income rises with credited interest, the year's credited rate is inferred from the account value net of the month's withdrawal, so it moves slightly with the cash flow timing.
- Where the rider's roll-up follows credited interest, the first anniversary after a valuation date part-way through a policy year rolls up on the interest credited after the valuation date only.
- A minimum cash value rebuilt from the premiums paid to date puts the single premium at the start of the issue month, whatever the cash flow timing. With a cash flow timing after the start of the month, it differs slightly from the value a projection from issue gives.

## 7. How it was checked

An independent calculation recomputes the projection month by month from the in-force file, the assumptions and the published mortality tables. It shares no code with the engine and compares every month of every contract. It covers seven cases, each on all three projection reserve methods:

- a single premium basis;
- a flexible premium basis;
- a stressed case with a five-year guarantee, a renewing market value adjustment, dynamic lapse, annuitization, a policy fee, a rising rate scenario and in-force credited rates;
- contracts still in force at the end of the projection being paid out;
- the minimum cash value overtaking the account value, with a contract whose account value is zero at the valuation date;
- two short cases on cash flow timing, with premium loads and bonuses.

Separate independent checks cover crediting on the asset portfolio's earned rate, the Model 805 options of the minimum cash value, the lifetime income rider, commission chargebacks, modified coinsurance, and new business with surrender at the horizon. A further check recomputes the US statutory reserve on the test contracts shipped with the model, including the market value adjustment, the lifetime income rider and the change-in-fund basis.

No independent calculation covers these:

- an account value that runs out part-way through the projection, on a contract without a lifetime income rider;
- maturity at an age;
- a shock at an anniversary;
- deaths or surrenders spread evenly within the year;
- premium tax and premium expense paid as expenses (the Model 805 premium tax on the minimum cash value is checked);
- the EBS valuation of this product;
- the IFRS 17 measurement of this product.

Last reviewed: 2026-12-25, 0.3.1.
