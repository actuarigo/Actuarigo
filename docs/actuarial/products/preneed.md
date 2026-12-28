# Preneed

A preneed policy is whole life insurance whose face usually grows each year. It is bought with a single premium or with periodic premiums over a limited number of years, and its death benefit can be limited in the first policy months. Deaths, lapses and maturity take policies out of force. A preneed line takes every input of a whole life line, dividends, policy loans and riders included. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.02 is 2%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Premiums | Single premium, or periodic premiums (annual, semiannual, quarterly or monthly) for a number of years. The premium is the record's, a share of the face, or a rate per 1,000 of the face at issue plus a policy fee. A multiple by policy year, or the record's own premium by policy year, changes it. |
| Face growth | At each record's annual rate, compound and monthly. The growth can instead be simple, step at policy anniversaries, stop after a policy year or stop at a multiple of the face at issue. A face schedule by policy year can replace it. |
| Limited death benefit | Periods by policy month from issue. In each, a death is paid a share of the face, or the greater or the lesser of that share and the premiums paid times a multiple. Accidental deaths can be paid the full face. |
| Maturity | The face, paid in the month before the policy anniversary at the selected maturity age |
| Cash values | A share of the face by policy year, held for the year or straight-line between year-ends; the minimum cash value of the US standard nonforfeiture law; or the greatest or least of these |
| Extended term | Lapses during the premium-paying period take extended term insurance bought with their cash value |
| Dividends | A participating line: a declared dividend scale with the options cash, paid-up additions, premium reduction and accumulation, and terminal and post-mortem dividends; or reversionary bonuses. They work as on [whole life](whole_life.md). |
| Policy loans | Each policy's loan balance at the valuation date, grown at the loan rate and settled when the policy leaves |
| Riders | Accidental death, term on the insured or on a second life, a claim cost such as a waiver of premium, and accelerated critical illness |
| Lapses | By policy year, with a scale, an addition and a shock at an anniversary; before or after the premium in a premium month |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per policy, per 1,000 of face, on premium or on premiums paid to date, for the policy years given. Premium tax. Commission chargebacks on death and lapse. |
| Reinsurance | Coinsurance, modified coinsurance and yearly renewable term. Funds withheld is projected as modified coinsurance. |
| New business | From a sales plan, each policy issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per policy, or per group of identical policies. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | Select the rate in the mortality table. Blank: male, age 0. |
| Plan code, underwriting class, smoker status, cohort | Let an assumption vary by them |
| Policies per record | Policies in the record. Blank: 1. |
| Face amount | Per policy: the face in force at the valuation date, with the growth already credited |
| Face growth rate | Annual rate the face grows by. Blank: 0. |
| Premium, premium mode and premium-paying years | Per policy, per payment. Single mode pays one premium at issue. A periodic mode with one premium-paying year is refused. Blank mode: annual. Blank years: to the end of cover, maturity or age 121. |
| Premium by policy year | Optional. The premium per payment in each policy year, the last repeating. |
| Premiums paid to date | Optional. The premiums paid before the valuation date, which the limited death benefit refunds. Blank: rebuilt from the premium schedule since issue. |
| Coverage years, coverage to age | Optional. Cover ends then, and the policies still in force leave with no benefit. Blank: no end. |
| Dividend fields | Participating lines only: the dividend option, paid-up additions face, dividend accumulations and premium credit, per policy |
| Loan balance and loan rate | Optional. Per policy. Blank balance: 0. Blank rate: the rate in the assumptions. A loan with no rate on the record or in the assumptions runs at 0%, so its balance does not grow. A balance above the opening cash value is refused: the policy is overloaned at the valuation date. |
| Rider fields | Optional. The riders attached, their amounts, and the sex and issue age of a second life. Riders given the same for every record, with no amounts, are held with no amount. An accidental death or term rider then stops the run, as it needs an amount. |
| Extended term fields | Optional. A record already on extended term: its amount, expiry month and pure endowment |
| Face change fields | Optional. The policy year of a change in face and the face before it, read by the nonforfeiture basis |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record issued on the valuation date is in force with its first premium paid. A record dated after the valuation date is refused. New sales come only from a sales plan.

The face on the record is the face in the policy month in progress at the valuation date. The face pattern moves it from there to every other month, so the first projected month's face has one more month of growth. With monthly compound growth at 0.02, a face of 5,000 at the valuation date is `5,000 × 1.02^(1/12)` in the first projected month.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Current balances | Each record's values at the valuation date: policies per record, face amount and premiums paid to date |
| Product features | How the face changes (3.1); maturity age; cash values (3.3); whether a policy that stops paying during the premium period lapses or takes extended term, what extended term covers (the face, or the face less the loan) and its mortality scale; the limited death benefit (3.2) |
| Premiums | Where the premium comes from (the in-force file, a share of the face, or annual rates per 1,000 with an annual policy fee); mode; premium-paying years; a change to the premium by policy year; premium tax |
| Dividends | A switch. The dividend scale and its multiple, or bonus rates; the dividend option and the purchase and cash value rates of paid-up additions; accumulation rate and withdrawals; terminal dividend; an interest adjustment; dividends on death and at an anniversary |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly; the share of deaths that are accidental, by attained age |
| Lapse | Rates by policy year or a table, scale and addition; a shock at an anniversary; lapses within the year at a constant rate or spread evenly; lapses in a premium month before or after the premium; lapse rates on extended term |
| Loans | A switch. The loan rate charged; whether a policy lapses when its loan reaches the cash value |
| Commissions | A list of commissions (3.5), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on lapse and on death, by policy year, of the upfront commissions or of all |
| Expenses | A list of expenses (3.5), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; a scale on every expense |
| Riders | A switch. Each rider's kind, rates, premium and term |
| Valuation settings | The reserve method a projection holds, and its scaling to a ledger (4); the legacy US statutory settings file |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code.

No input is required. A blank lapse rate, expense, commission or premium tax is zero. An expense item with no base is charged per policy, and a commission item with no base on premium. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1. A blank maturity age means no scheduled maturity. A maturity age read for each policy must be a whole age from 1 to 150, or 0 for none. The mortality table can still end cover. Blank face changes mean each record's own growth, compound and monthly. A face schedule on a record whose own growth rate is not 0 stops the run. A face schedule read from an in-force column is one number for every policy year, so a level face. A policy that a payment mode's rules or table give nothing keeps the record's own mode. A premium that is a share of the face, read from an in-force column, is 0 for a policy whose cell is blank. A blank limited death benefit pays the full face from issue. In mortality improvement, a blank yearly rate is 0, a blank base year is 2015, and a blank last year or number of years is no limit. A policy that the yearly rate's table has no row for is improved on the scale beside it. A rider's blank scale on its rates is 1, and its blank commission or expense rate is the base policy's. The same holds for a policy that the rider's rules or table give nothing. A rider's premium mode needs a rate per 1,000, and is refused without one. Where a rider's rates are chosen by an in-force code, a record with a code not listed stops the run unless a rate is given for any other code. A part of a greatest or least of several cash values takes its shares typed, not from a table or a column. With no cash value input, a lapse is paid the minimum cash value of the run's nonforfeiture basis, or nothing if the run has none. If the choice of what a policy that stops paying takes is blank, it lapses for its cash value. A blank dividend option buys paid-up additions. A bonus's cash value comes from a table file, never a single rate. With a blank bonus cash value table, attached bonuses have no cash value and stay attached to policies that remain in force.

## 3. The month, in order

The projection runs month by month from the day after the valuation date. Policy months are counted from the issue date.

| Conversion | Formula |
|---|---|
| Annual rate of death | `table rate × scale × improvement factor + addition`, held between 0 and 1 |
| Annual lapse rate | `rate for the policy year × scale + addition`, held between 0 and 1 |
| Monthly rate of death or lapse, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Discount factor to a point in the month | `(1 + discount rate)^(−(months from the valuation date) / 12)` |

The mortality table is read at the issue age and policy year, and past its select period at the attained age, `issue age + policy year − 1`. The improvement factor is `(1 − improvement rate)^(calendar year − base year)`, or the product of a scale's rates over those years. The calendar year is the projected month's (generational) or the valuation date's (static). A blank base year is 2015. Improvement can stop at a last calendar year, or a number of whole years after the valuation year, every later year keeping that year's factor. Blank: it never stops. A shock at an anniversary puts its share of the year's lapse rate in the first month of the policy year and spreads the rest over the other eleven.

Regular liability cash flows are paid and discounted at the cash flow timing. A forced lapse at the horizon is paid and discounted at the end of the last month. Cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in an ordinary month | What happens |
|---|---|
| Start | Policies in force are those at the end of the month before. A premium due this month falls due. |
| Cash flow timing | The premium is received. Deaths and lapses leave and are paid. Expenses and commissions are paid. |
| End | The policies that stay have their month-end cash value. |

For one group of policies, each month:

1. The face for the month is set from the face pattern (3.1).
2. A premium is due at the start of the issue month and then every 12 policy months for annual payment, every 6 for semiannual, every 3 for quarterly and every month for monthly, through the last month of the premium-paying period. A single premium is paid only at issue. The premium received is the policies in force at the start times the premium per payment.
3. Deaths are the policies in force times the monthly rate of death. Lapses are the monthly lapse rate times the policies that did not die.
4. A death is paid the face, or the limited death benefit in its periods (3.2).
5. A lapse is paid `(1 − cash flow timing) × cash value at the start + cash flow timing × cash value at the end`, per policy (3.3). In a month whose premium is due, the cash value at the start is the one just after the premium. Eligible lapses can take extended term instead (3.4). In the last monthly premium month, a lapse before that premium can qualify. A lapse after that premium does not.
6. With lapses before the premium, a premium month's lapses leave before it falls due. They pay no premium and are paid the cash value at the start of the month. The policies that die still pay it.
7. With a maturity age, the policies still in force in the last month before the policy anniversary at that age mature, after that month's deaths. None lapses in that month. Each is paid the face.
8. Expenses and commissions are calculated item by item on the policies in force at the start of the month and on the month's premium (3.5).
9. Net cash flow is premiums less death benefits, lapse and maturity payments, expenses, and commissions net of chargebacks. Cash flows from optional features, such as loan recoveries on exit, are included.
10. With lapse everything at the horizon, the policies still in force at the end of the last month lapse then. Each is paid its month-end cash value, discounted from the month-end.

### 3.1 The face

The face pattern gives the face at each policy month as a multiple of the face at issue. The record's face sets the face at the valuation date.

| Pattern | Face multiple at a policy month |
|---|---|
| Compound, monthly (blank) | `(1 + growth rate)^(policy months / 12)` |
| Simple | `1 + growth rate × policy months / 12`, not less than 0 |
| At anniversaries | Whole policy years in place of `policy months / 12`, so the face steps once a year |
| Stopped after a policy year | Policy months counted only to the end of that policy year |
| Capped | At most the given multiple of the face at issue |
| Schedule by policy year | The multiple given for the policy year, the last repeating. The record's growth rate must be 0. |

The face in a projected month is `face on the record × multiple in that month / multiple at the valuation date`. The cash values and the limited death benefit read the same face. A premium from rates per 1,000 is set on the face at issue, so growth does not change it.

### 3.2 The limited death benefit

The periods run in policy months from issue, the first numbered 1. A death is paid by the first period whose last month is at or after the policy month of death. After the last period, a death is paid the full face. A last period with no end limits the benefit for life.

| In a period | Death benefit per policy |
|---|---|
| Share of the face only | `face share × face` |
| With a premium multiple | The greater, or the lesser, of `face share × face` and `premiums paid × premium multiple` |

The face is the current face, with growth, or the face at issue. The premiums paid are those before the projection start plus every premium projected through the month of death, with no interest. With accidental deaths paid the full face, the benefit per death is `accidental share × full face + (1 − accidental share) × limited benefit`.

### 3.3 Cash values

A share of the face by policy year is either held for the whole year or taken straight-line between year-ends. Straight-line, the share given for a policy year is reached at the end of that year, from 0 at issue. The last share repeats. The share at a point is applied to the face of the month that starts there, so the cash value at the valuation date takes the first projected month's face.

The minimum cash value of the US standard nonforfeiture law uses the adjusted premium method. It is the present value of the future guaranteed death benefits less the adjusted premium times the present value of future premium payments, and not less than 0. It is valued on the basis's mortality table and interest rate for the issue date. The face growth is in the benefits when the basis treats it as guaranteed. A face schedule by policy year is always in them. Past the last age of the basis's mortality table, the minimum cash value of a policy still in force is its face.

With the basis's change-in-benefit option, a record with a change in face has its adjusted premium recomputed at the change, from the cash value then. An increase takes an additional expense allowance and a decrease takes none. Nothing limits the cash value carried over a decrease, so the adjusted premium can be negative. The treatment of a decrease is one reading of the law and has not been checked against statute or industry practice. The record needs level premiums still due at the change and a level face, with no growth and no limited death benefit, or it is refused. Without the option, or with no nonforfeiture basis, such a record runs from issue on its current face, and the run log counts these records.

### 3.4 Extended term

A lapse that takes extended term buys term cover with its cash value less any loan. The cover is the face, or the face less the loan, and follows the face pattern from the lapse. Its period is the longest whole number of months whose net single premium on the nonforfeiture basis is at most that value. A value that buys no whole month is paid in cash instead. A value above the cost of cover to the end of the policy's cover buys that cover and a pure endowment at its end. Extended term policies die at the experience rates times the extended term mortality scale and lapse at the extended term lapse rates, for their cash value. In a period of the limited death benefit, a death on extended term is paid the cover times the period's face share, with the accidental share still paid in full if that is chosen. Extended term policies pay no premiums or commissions and take the per-policy maintenance expense. Extended term needs a nonforfeiture basis that gives extended term values.

### 3.5 Expenses and commissions

Each item's amount in a month, in total:

| Charged on | Maintenance expense or commission | Acquisition expense |
|---|---|---|
| Per policy | `annual amount × policies / 12` | `amount × policies`, in the issue month |
| Per 1,000 of face | `annual amount × face / 1,000 × policies / 12` | `amount × face / 1,000 × policies`, in the issue month |
| Premium | `share × the month's premiums` | The same, on premiums in policy year 1 |
| Premiums paid to date | `annual share × premiums paid to date per policy × policies / 12` | The same, in policy year 1 |

The policies are those in force at the start of the month, with those on extended term for a maintenance expense per policy. The rate is the one for the policy year: a single rate, or a rate for each policy year from the item's From policy year, the last repeating. An item is charged from its From to its To policy year and not outside them. An acquisition item is charged in the issue month or in policy year 1, whatever its From and To. A policy issued before the projection start has no issue month in the projection, so it takes no acquisition expense per policy or per 1,000 of face.

Premiums paid to date per policy are the record's, or rebuilt from the premium schedule since issue, plus each premium paid in the projection. Each amount is multiplied by the item's inflation index, `(1 + inflation rate)^(months since the start of the first projected month / 12)`, which is 1 in the first projected month. Each expense item is also multiplied by the expense scale. Premium tax is its share of the month's premiums, with no scale.

A commission is heaped in policy year 1 and renewal after, unless it is set to heaped or to renewal in every year. Heaped amounts are reported as upfront commissions and renewal amounts as trail commissions. A chargeback is the commission paid per policy since issue on the items charged back, the upfront commissions only or all, times the deaths and the lapses, times their shares for the policy year, 0 after the last year given. A commission set not to be charged back is paid but stays out of that base.

Each item has its own column, named from its name, in each policy's monthly detail and in the aggregate cash flows. The item columns add up to the expense and commission totals, except for premium tax and a rider's own commission and expense rates.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of two: the present value of future benefits, lapse payments, expenses and commissions less premiums, at the discount rate, with no floor; or the cash value in force. With Scale the opening reserve to the ledger, the present value is anchored to a ledger: each group's reserve at the valuation date and every month-end is scaled by the ledger's opening reserve over the projected one. Per-policy reserves are not scaled. A group the ledger lacks stops the run, or is left unscaled if so chosen. | Projection items, not statutory reserves |
| US statutory, legacy | The Commissioners' Reserve Valuation Method (CRVM) or net level, chosen on the valuation band, valued annually from issue on the band's mortality table and valuation rate. Month-ends between anniversaries are interpolated. The guaranteed death benefits include the limited death benefit. Growth already in the record's face is valued and future growth is not, unless the face follows a schedule by policy year. Preneed is valued here whatever its issue date. | Unvetted |
| US statutory, VM-20 | Not valued: preneed stays on the legacy formula reserves | Not available |
| US standard nonforfeiture law | The minimum cash values of 3.3, and the extended term values on the same basis | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the policy's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the death benefit in force and the investment component is what a surrender or a maturity pays, without a terminal dividend that is paid on surrender and not at maturity. The cash value of a policy that dies stays in claims. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's policies as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

## 5. A worked example

One record: 100 policies, female, issued at age 72 on 20 June 2023, each with a face of 5,000 at the valuation date of 31 January 2026. The face grows at 0.02 a year, compound and monthly. Each policy pays a monthly premium of 95 for five years.

The issue date moves to 1 June 2023. At the valuation date each policy has completed 32 policy months. The first projected month, February 2026, is policy month 33, in policy year 3 <!-- check: policy_year month=1 -->, at attained age 74 <!-- check: attained_age month=1 -->. A premium falls due on its first day.

| Assumption | Value |
|---|---|
| Mortality | 2015 Preneed Basic select and ultimate table, age last birthday, no improvement: 0.04232 <!-- check: qx_annual month=1 --> for a woman issued at 72 in policy year 3 |
| Lapse rate | 0.08, 0.05, 0.04, 0.03 by policy year, the last repeating |
| Cash value | A share of the face at the end of policy years 1 to 6 of 0, 0.10, 0.20, 0.30, 0.38, 0.46, straight-line between year-ends |
| Maintenance expense | 18 per policy per year, no inflation |
| Premium tax | 0.02 of premium |
| Commissions | 0.10 of premium upfront in policy year 1, then a trail of 0.02 |
| Discount rate | 0.045 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

The cash value at a point uses the face of the month that starts there.

| Step | Calculation | Result |
|---|---|---:|
| Face per policy in month 1 | 5,000 × 1.02^(1/12) | 5,008.2579065096 <!-- check: face month=1 --> |
| Face per policy in month 2 | 5,000 × 1.02^(2/12) | 5,016.5294516232 <!-- check: face month=2 --> |
| Cash value share at the valuation date | 0.10 + (32 / 12 − 2) × (0.20 − 0.10) | 0.1666666667 |
| Cash value per policy at the valuation date | 0.1666666667 × 5,008.2579065096 | 834.709651 |
| Cash value at the valuation date, in total | 100 × 834.709651 | 83,470.9651 <!-- check: opening_cash_value_total file=policy_summary --> |
| Cash value per policy at the end of month 1 | (0.10 + (33 / 12 − 2) × 0.10) × 5,016.5294516232 | 877.8926540341 <!-- check: cash_value_per_policy_eom month=1 --> |
| Premiums, in total | 100 × 95 | 9,500.00 <!-- check: premiums month=1 --> |
| Monthly rate of death | 1 − (1 − 0.04232)^(1/12) | 0.0035969808 <!-- check: qx_monthly month=1 --> |
| Deaths | 100 × 0.0035969808 | 0.35969808 <!-- check: deaths month=1 --> |
| Monthly lapse rate, policy year 3 | 1 − (1 − 0.04)^(1/12) | 0.0033960532 <!-- check: wx_monthly month=1 --> |
| Lapses | (100 − 0.35969808) × 0.0033960532 | 0.33838377 <!-- check: lapses month=1 --> |
| Death benefits, in total | 0.35969808 × 5,008.2579065096 | 1,801.4608 <!-- check: death_benefits month=1 --> |
| Lapse payment per policy | 0.5 × 834.709651 + 0.5 × 877.8926540341 | 856.30115 |
| Lapse payments, in total | 0.33838377 × 856.30115 | 289.7584 <!-- check: surrenders month=1 --> |
| Maintenance expenses, in total | 100 × 18 / 12 | 150.00 <!-- check: maintenance_expenses month=1 --> |
| Premium tax, in total | 0.02 × 9,500.00 | 190.00 <!-- check: premium_tax month=1 --> |
| Trail commissions, policy year 3, in total | 0.02 × 9,500.00 | 190.00 <!-- check: commissions month=1 --> |
| Net cash flow, in total | 9,500.00 − 1,801.4608 − 289.7584 − 150.00 − 190.00 − 190.00 | 6,878.7808 <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.045^(−0.5 / 12) | 0.9981676439 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | 6,878.7808 × 0.9981676439 | 6,866.18 <!-- check: pv_net_cash_flow month=1 --> |
| Policies staying | 100 − 0.35969808 − 0.33838377 | 99.30191815 <!-- check: inforce_bom month=2 --> |
| Cash value in force at the end of month 1 | 99.30191815 × 877.8926540341 | 87,176.42 <!-- check: cash_value_inforce_eom month=1 --> |

The second month starts from 99.30191815 <!-- check: inforce_bom month=2 --> policies with a face of 5,016.5294516232 <!-- check: face month=2 --> each, and its premium is due.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- Preneed is projected as whole life, with the same limits, including those on dividends.
- The face grows at the record's fixed annual rate, shaped by its face pattern. Growth linked to a funeral price index, inflation or a scenario is not modeled.
- A lapse is paid the cash value or takes extended term. There is no trust-funded preneed and no refund of premiums on cancellation.
- Reduced paid-up is not available. With lapses before the premium, a policy lapsing in its last premium month can elect extended term before paying that premium.
- Extended term and accelerated critical illness are not available on a participating line.
- Policy loans project only the balance at the valuation date. There are no new loans and no repayments.
- A waiver of premium, or any other rider paid as a claim cost, has no disabled-lives state. A policy has at most one second life for its riders.
- A policy pays a due premium in its premium-paying period unless it lapses before that premium. Policies that stay stop paying at the end of the scheduled period.
- Coinsurance and modified coinsurance are refused on a line that pays dividends from a scale or bonuses in cash. Yearly renewable term is allowed.
- The legacy statutory reserve does not value future face growth, unless the face follows a schedule by policy year.
- Inputs are checked for form and range, not for plausibility.

## 7. How it was checked

Independent calculations recompute preneed from the in-force file, the assumptions and the published mortality tables. They share no code with the calculation they check.

- The main preneed check recomputes every record of the test in-force file month by month on the test basis: the 2015 Preneed Basic table, monthly compound face growth, single and multi-pay premiums, limited death benefits, the nonforfeiture minimum cash values, and the projection reserve as a direct sum of future cash flows. It runs at five cash flow timings, over short horizons, with a lapse at the horizon and with lapses on. It also checks premiums that change by policy year, a mortality table and scale chosen by each record, and a limited death benefit that refunds premiums before paying shares of the face.
- A traditional life check recomputes one multi-pay preneed record with whole life and term records on a synthetic basis: every monthly column and both projection reserve methods, at five cash flow timings, one with a lapse at the horizon.
- A surrender check pays lapses the nonforfeiture cash values on every test record, under the basis's optional conventions, with lapses before the premium, and with a cash value held for each policy year.
- An extended term check covers every test record, the limited death benefit and a lapse at the horizon.
- An anchoring check scales the projection reserve to a ledger by plan code, with a plan the ledger lacks and with a lapse at the horizon.
- Separate checks cover accidental death and waiver of premium riders, coinsurance with allowances and yearly renewable term above a retention with recapture, one new business cell from its issue month, and the financial statements of a preneed line, anchored and not.
- A statutory check recomputes the legacy CRVM reserve of four preneed test records, single and annual premium, two with graded death benefits, at each month-end.

The independent checks do not cover the following on a preneed line.

- face patterns other than compound monthly growth;
- deaths or lapses spread evenly within the year;
- a shock lapse at an anniversary;
- accidental deaths paid the full face;
- premiums from a share of the face or from rates per 1,000;
- maturity at an age;
- dividends, policy loans and commission chargebacks, which are checked on whole life and other products;
- the legacy statutory reserve of a policy with face growth;
- the EBS valuation of this product;
- the IFRS 17 measurement of this product.

Last reviewed: 2026-12-25, 0.3.1.
