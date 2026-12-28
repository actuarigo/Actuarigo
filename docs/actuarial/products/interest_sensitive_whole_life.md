# Interest-sensitive whole life

Interest-sensitive whole life is whole life with a fixed premium and a policy fund. The fund takes each premium less a load, pays a cost of insurance and fees, and earns a declared accumulation rate. A second, notional fund grows at the guaranteed rate, and the fund's excess over it buys increased sum assured or stays in the fund. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Premiums | A fixed premium by mode (annual, semiannual, quarterly or monthly) for a number of years, or a single premium. The premium is each record's, or a share of the base sum assured by policy year. |
| Accumulation rate | A declared rate held for a guarantee period, then reset. The current rate can be fixed or linked to an interest rate scenario. The new business and renewal rates can also use the rate earned by the asset portfolio. A scenario or earned rate can use a multiplier and a spread. A guaranteed minimum and a ceiling apply. |
| Guaranteed fund | A notional fund at the guaranteed rate, with the same premiums, load and charges as the fund. It is not paid out. |
| Excess interest | The fund less the guaranteed fund. It buys increased sum assured as paid-up additions at each policy anniversary or at each month-end, or it stays in the fund. |
| Death benefit | Level (option A) or the fund plus the base sum assured (option B), at least the fund times a factor, plus the increased sum assured |
| Charges on the fund | A premium load by policy year, a monthly policy fee, an annual share of the fund, and a cost of insurance on the net amount at risk |
| Surrender value | The fund less a surrender charge (a share of the fund, or an amount per 1,000 of base sum assured), scaled during the premium-paying period for a low cash value design, plus the cash value of the increased sum assured |
| Market value adjustment | On the fund's surrender value, over the guarantee period, which may renew |
| Policy loans | Balances at the valuation date, accruing at a loan rate, with the collateral held in the fund |
| Riders | Accidental death, term on the insured or a second life, and claim cost riders |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per policy, per 1,000 of face, on premium, on premiums paid to date or on the fund, for the policy years given. Commission chargebacks on death and lapse. |
| Reinsurance | Yearly renewable term, coinsurance and modified coinsurance, by share. Funds withheld is projected as modified coinsurance. |
| New business | From a sales plan, each policy issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per policy, or per group of identical policies. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | Select the rates in the mortality and cost of insurance tables |
| Plan code | Lets an assumption vary by plan |
| Policies per record | Policies in the record. Blank: 1. |
| Face amount | The base sum assured per policy |
| Premium, premium mode and premium-paying years | Per policy, per payment. Blank mode: annual. Blank paying years: 1 for a single premium, and to attained age 121 for any other mode. |
| Account value | The fund per policy at the valuation date |
| Guaranteed fund | Per policy at the valuation date. Blank: the fund. |
| Increased sum assured | Per policy, bought with excess interest before the valuation date. Blank: 0. |
| Credited rate | Optional. The accumulation rate declared for the rest of the guarantee period in progress. Blank: set from the crediting assumptions. |
| Death benefit option | A, level, or B, the fund plus the base sum assured. Blank: A. |
| Loan balance and loan rate | Optional. Per policy at the valuation date, and the annual rate charged on it. A balance above the fund is refused, unless the record gives the collateral, as a rolled-forward file does. It may then be up to the fund plus the increased sum assured's cash value. A participating loan may be up to the fund plus the increased sum assured's cash value. |
| Riders and rider amounts | Optional. The riders attached, by name, and each one's amount |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | Death benefit: the fund factor, at least 1. Surrender value: the surrender charge as a share of the fund by policy year, or a table per 1,000 of base sum assured by issue age and policy year; the factor on the surrender value while premiums are paid; the market value adjustment (market rate, whether it renews, floor, cap). Excess interest: paid-up additions or credited to the fund; the purchase rate and the cash value rate of the increased sum assured, per 1 by attained age. |
| Premiums | Where the premium comes from (each record's, or a share of face by policy year); mode; paying years; a multiple by policy year; premium tax |
| Crediting rates | Guarantee period in months; the current rate, the renewal rate and the rate for new business; the guaranteed minimum and the ceiling; keeping the current rate for the whole projection; the guaranteed fund rate |
| COI and charges | Cost of insurance table per 1,000 a year by issue age and policy year, with a scale and an addition; premium load by policy year; policy fee a month; annual charge on the fund |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly |
| Lapse | Rates by policy year, or a table, with a scale and an addition; a shock at an anniversary; lapses within the year at a constant rate or spread evenly |
| Loans | The loan rate charged, the rate the collateral earns, and whether a policy lapses when its loan reaches its cash value |
| Commissions | A list of commissions (3.4), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on lapse and on death by policy year |
| Expenses | A list of expenses (3.4), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; a scale on every expense |
| Riders | Each rider's kind, rates, premium and term |
| Valuation settings | The reserve method a projection holds (4); the legacy US statutory settings file |
| Modeling | Discount rate; lapse everything at the horizon; excess interest converted at each anniversary or at each month-end |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code.

No input is required. A blank premium load, policy fee, charge on the fund, surrender charge, expense, commission or premium tax is zero. An expense item with no base is charged per policy, and a commission item with no base on premium. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1. A blank new business rate is the renewal rate. In a crediting rate, a blank current or renewal rate is 0, a blank scale is 1 and a blank spread is 0. A policy that the ceiling's rules or table give nothing takes the blank ceiling. In mortality improvement, a blank yearly rate is 0, a blank base year is 2015, and a blank last year or number of years is no limit. A policy that the yearly rate's table has no row for is improved on the scale beside it. A blank cost of insurance table charges nothing. A blank fund factor is 1, and so is a blank factor while paying. If the guaranteed fund rate is blank, it takes the common accumulation rate floor. If floors differ or are read per policy, it is 0. A blank excess interest choice buys paid-up additions at each anniversary. A blank purchase rate is 1 per 1 of increased sum assured, and a blank cash value rate is the purchase rate. A blank market rate means no market value adjustment. With an adjustment, a blank floor or cap is no limit, a blank period is the guarantee period, and a blank choice of whether it renews is that it renews. A loan with no rate on the record or the page runs at 0%. Standard loans need the rate the collateral earns, and are refused without one. A policy that the collateral rate's table has no row for earns 0. A rider's blank scale on its rates is 1, and its blank commission or expense rate is the base policy's. The same holds for a policy that the rider's rules or table give nothing. A rider's premium mode needs a rate per 1,000, and is refused without one. Where a rider's rates are chosen by an in-force code, a record with a code not listed stops the run unless a rate is given for any other code. While excess interest buys paid-up additions, the guaranteed fund rate must equal the guaranteed minimum accumulation rate, and a different one is refused.

## 3. The month, in order

The projection runs month by month from the day after the valuation date.

| Conversion | Formula |
|---|---|
| Monthly rate of death or lapse, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Monthly interest factor, fund or guaranteed fund | `(1 + annual rate)^(1/12)` |
| Inflation index of an expense or commission item | `(1 + inflation rate)^(months since the projection start / 12)`, 1 in the first projected month |
| Annual cost of insurance rate per 1,000 | `table rate × scale + addition × 1,000`, at least 0. The addition is per 1 of net amount at risk. |
| Monthly cost of insurance | `net amount at risk × annual rate per 1,000 / 1,000 / 12` |

Regular liability cash flows are paid and discounted at the cash flow timing. A forced lapse at the horizon is paid and discounted at the end of the last month. The cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start (the monthiversary) | The accumulation rate for the month is set. A premium due is added less its load. The cost of insurance, the policy fee and the charge on the fund are deducted, from the fund and from the guaranteed fund. |
| Cash flow timing | The fund is credited from the start to this point. Deaths and lapses leave and are paid on that fund. Expenses and commissions are paid. |
| End | The fund of the policies that stay is credited for the whole month from the start, and the guaranteed fund at the guaranteed rate. The excess interest is measured, and at a conversion point it buys increased sum assured. |

For one group of policies, each month:

1. The accumulation rate is set. At the start of the projection it is the in-force credited rate, held between the guaranteed minimum and the ceiling, to the end of the guarantee period in progress. If the in-force rate is blank, the current assumption applies partway through a period or when the current rate is kept. Otherwise an existing policy whose period starts on the first projected day uses the renewal rate. At the start of each later guarantee period the rate is reset: to the new business rate in a policy's first month, and to the renewal rate otherwise. With the current rate kept, it is never reset.
2. A premium due this month is added to the fund, less the premium load for the policy year. A single premium is due only in the issue month, and takes the load too. A fixed premium is due on each scheduled date within its paying years.
3. The cost of insurance is on the net amount at risk, at the rate for the issue age and policy year. The net amount at risk is the death benefit on the fund at the start of the month, before the premium, less that fund, and at least zero. The increased sum assured is not in it.
4. The cost of insurance, the policy fee and one twelfth of the annual charge on the fund are deducted. If those deductions would take the fund to zero or below, they are cut back to what is there and the fund is zero. Every policy in the group then leaves this month. The deaths are paid as usual, the rest lapse with nothing paid from the fund, and the increased sum assured pays its cash value.
5. The guaranteed fund takes the same premium, load and fee. The same fund charge rate is applied to each fund's own opening balance. Its cost of insurance is on its own net amount at risk, by the same formula with the guaranteed fund in place of the fund.
6. Deaths are the policies in force times the monthly rate of death. Lapses are the monthly lapse rate times the policies that did not die.
7. A death is paid the death benefit on the fund at the cash flow timing, plus the increased sum assured.
8. A lapse is paid the fund's surrender value at the cash flow timing, plus the cash value of the increased sum assured.
9. For the policies that stay, the fund is credited from the start of the month to its end. The guaranteed fund is credited for the month at the guaranteed rate.
10. The excess interest per policy is the fund less the guaranteed fund at the month-end, and zero unless that is above zero. At a conversion point, paid-up additions are bought with the lesser of the excess and the fund outside loan collateral. The amount used is divided by the purchase rate for the attained age at conversion. The conversion points are the month-end of each policy anniversary month, or every month-end. With excess interest credited to the fund, it stays there and nothing is bought.
11. Expenses and commissions are calculated item by item on the policies and fund at the start of the month and on the month's premium (3.4).
12. The net cash flow is premiums, less death benefits, lapse payments, expenses and commissions net of chargebacks, plus loan recoveries. It is discounted from the cash flow timing at the discount rate.
13. With lapse everything at the horizon, the policies still in force at the end of the last month lapse then. Each is paid its month-end fund and the cash value of its increased sum assured, with no surrender charge, market value adjustment or factor while paying, discounted from the month-end.

The cash value at a month-end is the fund's surrender value then, with the surrender charge, market value adjustment and factor of the policy month that follows, plus the increased sum assured's cash value. The account value in the outputs is the fund plus the increased sum assured's cash value.

| Reported amount, in total | What it is |
|---|---|
| Excess interest | The month-end excess, less what was left of the month before's excess after any conversion, for the policies that stay |
| Surrender charges | `lapses × (fund at the cash flow timing − fund's surrender value before the market value adjustment)`. The factor while paying is in that surrender value, and the increased sum assured is not. |
| Market value adjustment | `lapses × (fund's surrender value − the same value before the adjustment)` |
| Change in the increased sum assured's cash value | `cash value in force at the month-end − cash value in force at the start of the month`, so what deaths and lapses take out of force is in it |
| Rider death claims | Accidental death and term rider claims, also included in death benefits |
| Rider claims | Claims paid to a living policyholder, apart from death benefits |

A rider's premiums fall due with the base policy's and stop with them. With premium-paying years of its own, a rider premium per 1,000 is due with the base policy's while those are payable, then on the rider's own mode to the end of its years. On a single premium policy it is due on the rider's own mode from issue, annually if that is blank.

For a yearly renewable term treaty based on the death benefit, retention and the ceded share are applied to the death benefit at the start of the month, the increased sum assured included, before the month's premium and before any loan is deducted. Recoveries use the resulting ceded amount per policy and the death count. Risk premium uses one twelfth of the annual rate per 1,000 of opening ceded exposure, and is reported apart from the premiums ceded under coinsurance.

### 3.1 The death benefit

| Option | Death benefit on the fund |
|---|---|
| A, level | The greater of the base sum assured and `fund × fund factor` |
| B, increasing | `base sum assured + fund`, and at least `fund × fund factor` |

The increased sum assured is added to either.

### 3.2 The surrender value

| Surrender charge | Fund's surrender value, at least zero |
|---|---|
| Share of the fund | `fund × (1 + market value adjustment) × (1 − surrender charge for the policy year)` |
| Per 1,000 of base sum assured | `fund − rate per 1,000 for the issue age and policy year × base sum assured / 1,000` |

In policy months within the premium-paying period, the fund's surrender value is multiplied by the factor while paying. A single premium policy has no such months. The cash value of the increased sum assured is `increased sum assured × cash value rate`. At the cash flow timing the cash value rate is interpolated linearly between the rates at the attained ages at the start and the end of the month.

With a market value adjustment, account value is used as the basis for a standard loan. At the monthiversary, the unloaned fund tops up collateral to the current debt as far as the fund allows. Collateral takes the surrender charge and the factor while paying, without the market value adjustment.

The balance for a policy that dies or surrenders accrues interest to the cash flow timing. For a policy that stays, it accrues to month-end. Reported interest includes the interest charged before exit. Cash values and benefits are shown before recovery. Loan recovery is shown separately and discounted from the cash flow timing.

### 3.3 The market value adjustment

The adjustment uses the accumulation rate declared for the guarantee period in progress, the market rate in the month, and the years left in the guarantee period at the cash flow timing.

| Formula | Adjustment, before the floor and the cap |
|---|---|
| Standard, the only one | `((1 + accumulation rate) / (1 + market rate))^(years left) − 1` |

The result is held between the floor and the cap. The market rate is a fixed rate, or a point on the interest rate scenario with a multiplier and a spread. The adjustment's period is the accumulation rate's guarantee period. If the renewal choice is blank, the adjustment renews with that period. If it does not renew, the adjustment is zero after the initial period.

### 3.4 Expenses and commissions

Each item's amount in a month, in total:

| Charged on | Maintenance expense or commission | Acquisition expense |
|---|---|---|
| Per policy | `annual amount × policies / 12` | `amount × policies`, in the issue month |
| Per 1,000 of face | `annual amount × face / 1,000 × policies / 12` | `amount × face / 1,000 × policies`, in the issue month |
| Premium | `share × the month's premiums` | The same, on premiums in policy year 1 |
| Premiums paid to date | `annual share × premiums paid to date per policy × policies / 12` | The same, in policy year 1 |
| Account value | `annual share × fund / 12` | The same, in policy year 1 |

The policies and the fund are those at the start of the month. The rate is the one for the policy year: a single rate, or a rate for each policy year from the item's From policy year, the last repeating. An item is charged from its From to its To policy year and not outside them. An acquisition item is charged in the issue month or in policy year 1, whatever its From and To. A policy issued before the projection start has no issue month in the projection, so it takes no acquisition expense per policy or per 1,000 of face.

Premiums paid to date per policy are the record's, or rebuilt from the premium schedule since issue, plus each premium paid in the projection. Each amount is multiplied by the item's inflation index, `(1 + inflation rate)^(months since the start of the first projected month / 12)`, which is 1 in the first projected month. Each expense item is also multiplied by the expense scale. Premium tax is its share of the month's premiums, with no scale.

A commission is heaped in policy year 1 and renewal after, unless it is set to heaped or to renewal in every year. Heaped amounts are reported as upfront commissions and renewal amounts as trail commissions. A chargeback is the commission paid per policy since issue on the items charged back, the upfront commissions only or all, times the deaths and the lapses, times their shares for the policy year, 0 after the last year given. A commission set not to be charged back is paid but stays out of that base.

Each item has its own column, named from its name, in each policy's monthly detail and in the aggregate cash flows. The item columns add up to the expense and commission totals, except for premium tax and a rider's own commission and expense rates.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of three: the present value of future death benefits, lapse payments, expenses and commissions less premiums, at the discount rate, with no floor; the account value (the fund plus the increased sum assured's cash value); the cash value | Projection items, not statutory reserves |
| US statutory, legacy | Model 585 as fixed premium universal life. The funding ratio is 1 and the guaranteed maturity premium is the scheduled premium. The guaranteed maturity fund is rolled annually from issue on the contract's guarantees. The reserve is the prorated net level reserve less the prorated CRVM allowance, and not less than the Section 5B alternative minimum. The increased sum assured held at each valuation date is valued as paid-up whole life. Month-ends between anniversaries are interpolated. The record's current sum assured and premium are taken as those at issue. | Unvetted |
| US statutory, VM-20 | All Other: the net premium reserve is the legacy method on the VM-20 band's mortality table and rate, with each death benefit valued as paid immediately | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the policy's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the death benefit in force and the investment component is what a surrender pays less a positive market value adjustment, the increased sum assured's cash value included. On a death it is what a surrender would pay before any market value adjustment, capped at the death benefit paid, but without the increased sum assured's cash value, which is counted in claims: see [Known issues](../known_issues.md#results-and-inputs-to-check). | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's policies as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

## 5. A worked example

One record: 100 policies, male, issued at age 60 on 1 March 2023, each with a base sum assured of 100,000 on option A and a monthly premium of 250 for 20 years. At the valuation date of 31 January 2026 each policy has a fund of 9,000, a guaranteed fund of 8,900 and an increased sum assured of 500.

The in-force file is the position at the last moment of the valuation date, so each policy has completed 35 policy months. The first projected month, February 2026, is the last month of policy year 3, at attained age 62. It is part-way through a guarantee period, so the current rate applies. Its month-end is the policy anniversary: the excess interest is converted then, at attained age 63, and the month-end cash value takes the policy year 4 surrender charge. The cash value at the valuation date takes the policy year 3 charge.

| Assumption | Value |
|---|---|
| Accumulation rate | 0.03, guaranteed 12 months at a time, guaranteed minimum 0.015 |
| Guaranteed fund rate | 0.015 |
| Cost of insurance | 12.00 per 1,000 a year at issue age 60 in policy year 3, from a table made up for the example |
| Premium load | 0.05 of each premium |
| Policy fee | 5 per policy a month |
| Surrender charge, policy years 1 to 5 | 0.10, 0.08, 0.06, 0.04, 0.02 of the fund |
| Increased sum assured, per 1 | Purchase rate 0.58 at age 63. Cash value rate 0.54 at age 62 and 0.55 at age 63. Both made up for the example. |
| Lapse rate | 0.05 a year |
| Mortality | 2017 CSO loaded table, male composite, age nearest birthday: an annual rate of 0.00465 <!-- check: qx_annual month=1 --> at issue age 60 in policy year 3 |
| Maintenance expense | 60 per policy per year, no inflation |
| Discount rate | 0.04 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

Amounts are per policy unless the step says in total.

| Step | Calculation | Result |
|---|---|---:|
| Cash value at the valuation date, in total | 100 × (9,000 × 0.94 + 500 × 0.54) | 873,000.00 <!-- check: opening_cash_value_total file=policy_summary --> |
| Account value at the valuation date | 9,000 + 500 × 0.54 | 9,270.00 <!-- check: account_value_per_policy file=policy_summary --> |
| Premiums, in total | 100 × 250 | 25,000.00 <!-- check: premiums month=1 --> |
| Premium loads, in total | 25,000 × 0.05 | 1,250.00 <!-- check: front_end_loads month=1 --> |
| Net amount at risk | 100,000 − 9,000 | 91,000.00 <!-- check: net_amount_at_risk month=1 --> |
| Cost of insurance, in total | 100 × 91,000 × 12.00 / 1,000 / 12 | 9,100.00 <!-- check: coi_charges month=1 --> |
| Policy fees, in total | 100 × 5 | 500.00 <!-- check: policy_fees month=1 --> |
| Fund after the start of the month | 9,000 + 250 − 12.50 − 91.00 − 5.00 | 9,141.50 |
| Guaranteed fund after the start of the month | 8,900 + 250 − 12.50 − (100,000 − 8,900) × 12.00 / 1,000 / 12 − 5.00 | 9,041.40 |
| Fund at mid-month | 9,141.50 × 1.03^(0.5/12) | 9,152.765761 |
| Monthly rate of death | 1 − (1 − 0.00465)^(1/12) | 0.000388328321 |
| Deaths | 100 × 0.000388328321 | 0.0388328321 <!-- check: deaths month=1 --> |
| Monthly lapse rate | 1 − 0.95^(1/12) | 0.0042653187776 |
| Lapses | (100 − 0.0388328321) × 0.0042653187776 | 0.426366243 <!-- check: lapses month=1 --> |
| Death benefit | 100,000 + 500, the fund being below the base sum assured | 100,500.00 <!-- check: death_benefit_per_policy month=1 --> |
| Death benefits | 0.0388328321 × 100,500 | 3,902.6996 <!-- check: death_benefits month=1 --> |
| Surrender value | 9,152.765761 × 0.94 + 500 × (0.5 × 0.54 + 0.5 × 0.55) | 8,876.0998 <!-- check: cash_value_per_policy_at_timing month=1 --> |
| Lapse payments | 0.426366243 × 8,876.0998 | 3,784.4693 <!-- check: surrenders month=1 --> |
| Surrender charges kept | 0.426366243 × 9,152.765761 × 0.06 | 234.1458 <!-- check: surrender_charges month=1 --> |
| Policies staying | 100 − 0.0388328321 − 0.426366243 | 99.53480092 <!-- check: inforce_bom month=2 --> |
| Fund at month-end, before conversion | 9,141.50 × 1.03^(1/12) | 9,164.045405 |
| Guaranteed fund at month-end | 9,041.40 × 1.015^(1/12) | 9,052.624787 |
| Excess interest | 9,164.045405 − 9,052.624787 | 111.420618 |
| Excess interest converted, in total | 99.53480092 × 111.420618 | 11,090.229 <!-- check: dividends_to_pua month=1 --> |
| The month's excess interest, in total: the excess less the 100 at the valuation date | 99.53480092 × (111.420618 − (9,000 − 8,900)) | 1,136.749 <!-- check: excess_interest month=1 --> |
| Increased sum assured bought | 111.420618 / 0.58 | 192.104514 |
| Increased sum assured bought, in total | 99.53480092 × 192.104514 | 19,121.085 <!-- check: pua_purchased month=1 --> |
| Fund in force at month-end | 99.53480092 × 9,052.624787 | 901,051.21 <!-- check: fund_eom month=1 --> |
| Guaranteed fund in force at month-end | 99.53480092 × 9,052.624787 | 901,051.21 <!-- check: guaranteed_fund_eom month=1 --> |
| Increased sum assured at month-end | 500 + 192.104514 | 692.104514 |
| Its cash value | 692.104514 × 0.55 | 380.657483 <!-- check: pua_cash_value_per_policy_eom month=1 --> |
| Account value in force at month-end | 99.53480092 × (9,052.624787 + 380.657483) | 938,939.87 <!-- check: account_value_eom month=1 --> |
| Cash value at month-end | 9,052.624787 × 0.96 + 380.657483 | 9,071.1773 <!-- check: cash_value_per_policy_eom month=1 --> |
| Maintenance expenses | 100 × 60 / 12 | 500.00 <!-- check: maintenance_expenses month=1 --> |
| Net cash flow | 25,000 − 3,902.6996 − 3,784.4693 − 500.00 | 16,812.83 <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.04^(−0.5 / 12) | 0.99836714 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | 16,812.83 × 0.99836714 | 16,785.38 <!-- check: pv_net_cash_flow month=1 --> |

The conversion leaves the fund equal to the guaranteed fund. The second month starts from 99.53480092 policies, each with a death benefit of 100,000 + 692.104514 = 100,692.1045 <!-- check: death_benefit_per_policy month=2 -->. The increased sum assured in force is then 99.53480092 × 692.104514 = 68,888.485 <!-- check: increased_face_bom month=2 --> in total.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- There are no dividends, no reduced paid-up and no death benefit option C.
- Premiums are paid in full while a policy is in force, and there is no dynamic lapse.
- The increased sum assured is not charged a cost of insurance. Its purchase rate pays for its mortality.
- The paying-period factor and the market value adjustment apply to the fund's surrender value only, not to the increased sum assured.
- A market value adjustment cannot be combined with a surrender charge per 1,000 of sum assured.
- The market value adjustment has one formula, and its period is the accumulation rate's guarantee period.
- There are no partial withdrawals and no maturity. A policy stays in force until it dies or lapses.
- The base sum assured is level. Changes to the sum assured or the premium that a policyholder asks for are not projected. The premium per payment can change by the policy-year share of face or by a policy-year multiple of the record's premium.
- A policy has one accumulation rate. Premiums paid at different times do not carry separate rate guarantees.
- Policy loans are the balances at the valuation date. No new loans are taken and none is repaid.
- A rider has no premium schedule of its own while the base policy pays: its premiums fall due with the base policy's. A rider paid monthly on a policy that pays quarterly is not supported.
- Inputs are checked for form and range, not for plausibility.

## 7. How it was checked

An independent calculation recomputes the projection month by month from the in-force file, the assumptions and the tables. It shares no code with the projection. For every test record it compares these monthly outputs over 600 months:

- the policies in force, deaths and lapses, with the annual rates of death and lapse;
- the base sum assured, the accumulation rate, the net amount at risk and whether the fund factor sets the death benefit;
- premiums, premium loads, the cost of insurance and policy fees;
- the death benefit per policy and the death benefits paid;
- the lapse payments, surrender charges and market value adjustments, and the cash value per policy and in force at the month-end;
- the account value at the start and end of the month, and the interest credited;
- the fund and the guaranteed fund at the month-end, the excess interest for the month, the cumulative excess at month-end before conversion and the amount converted, and the increased sum assured bought, in force, paid on death and paid on lapse, with its cash value and the change in that cash value over the month;
- maintenance, premium and acquisition expenses, and upfront and trail commissions;
- the discount factor to the cash flow timing.

It also compares the present values of premiums, death benefits, lapse payments, expenses and commissions, the policies in force at the end and the account value at the valuation date, and the projection reserve at the valuation date and every month-end. The net cash flow and its present value are not compared month by month. Nor are the premium tax, the cash value at the cash flow timing or the discount factor to the month-end.

The test records are level premium, monthly premium, low cash value, single premium and five-year guarantee designs, on option A and option B, with in-force guaranteed funds, increased sums assured and credited rates, and a policy issued on the valuation date. It covers seven cases:

- the base assumptions, with paid-up additions bought at each anniversary;
- excess interest credited to the fund, measured monthly, with a fund factor of 1.05;
- a surrender charge per 1,000 on a falling rate scenario, taking the rate to its guaranteed minimum;
- a market value adjustment over a ten-year guarantee on a rising rate scenario, and the same with excess interest credited to the fund on a falling one;
- lapse everything at the horizon;
- the current accumulation rate kept for the whole projection.

Three further cases on one test record check a policy loan (the balances and the netting only, not every fund flow or its reserve), an accidental death rider (the rider's premiums, claims and policies in force; the line's premiums, death benefits and commissions; the opening and month-end reserves, with no net cash flow compared), and the earned rate of one bond (the first 24 declared rates, including a renewal held at the ceiling).

A further check recomputes the US statutory legacy reserve of every test record on a legacy band, at the valuation date and every month-end, to 1e-6 per 1,000 of face. It takes the projected fund, increased sum assured and policy counts from the projection. The VM-20 check recomputes the net premium reserve of the records on the VM-20 band the same way.

Among the features no independent calculation covers:

- a cash flow timing other than 0.5;
- conversion into increased sum assured at every month-end;
- deaths or lapses spread evenly within the year, a shock at an anniversary, and mortality improvement;
- the addition to the cost of insurance rate, and scales or additions to the mortality and lapse rates;
- the premium as a share of face, and a multiple of the premium by policy year;
- premium tax, upfront commission on the fund, and commission chargebacks;
- term and claim cost riders;
- reinsurance and new business on this product;
- the EBS valuation of this product;
- the IFRS 17 measurement of this product.

Last reviewed: 2026-12-25, 0.3.1.
