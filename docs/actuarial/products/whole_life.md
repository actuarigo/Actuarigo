# Whole life

Whole life pays its face on death at any age, with premiums for a set number of years or for life. A participating policy also takes dividends from a declared scale, or reversionary bonuses, and the paid-up additions or accumulations they buy. Deaths and lapses take policies out of force, and a lapse is paid the cash value or takes extended term. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Premiums | Single premium, or level premiums annual, semiannual, quarterly or monthly for a number of years. The amount per payment comes from each record, a share of the face or a premium rate table. The rate table uses `(rate per 1,000 × premium face / 1,000 + annual policy fee) × mode factor`. The mode factor is `1 / payments a year` unless the product's file gives one. The rate varies by issue age and policy year. A blank Premium face uses the face at issue. |
| Premium changes | A multiple of the premium by policy year, or each record's own premium by policy year |
| Face | Level, or growing (compound or simple, monthly or at anniversaries, stopped after a policy year or capped), or a schedule by policy year as a multiple of the face at issue |
| Limited death benefit | In the first policy months: a share of the face, the premiums paid times a multiple, or the greater or lesser of the two; then the full face. Accidental deaths can take the full face. |
| Maturity | In the month before the policy anniversary at the selected age. The face is paid at the cash flow timing. Without a maturity age, no scheduled maturity is paid. The mortality table can still end cover. |
| Cash values | A share of the face by policy year, held for the year or linear between year-ends from 0 at issue, the minimum of the US Standard Nonforfeiture Law, or the greatest or least of several |
| Nonforfeiture | A lapse is paid the cash value, or takes extended term insurance during the premium-paying period |
| Dividends | A declared scale per 1,000 of face and of paid-up additions, by issue age and policy year, taken in cash, as paid-up additions, left to accumulate at interest, or to reduce premiums |
| Interest-adjusted dividends | The scale moved by the gap between a dividend interest rate and the rate the scale was built on |
| Terminal dividend | Per 1,000 of face by policy year, on death or surrender, and optionally at maturity |
| Reversionary bonuses | Simple, compound or super-compound, attached as paid-up face, with interim and terminal bonuses |
| Policy loans | Each policy's loan balance at the valuation date, grown at the loan rate and settled when the policy leaves |
| Riders | Accidental death, term on the insured or a second life, claim cost riders such as a waiver of premium, and accelerated critical illness |
| Lapses | By policy year, with an optional share of the year's lapses in its first month, before or after a premium due that month |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per policy, per 1,000 of face, on premium or on premiums paid to date, for the policy years given. Commission chargebacks on death and lapse. |
| Reinsurance | Yearly renewable term, coinsurance and modified coinsurance |
| New business | From a sales plan, each policy issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per policy, or per group of identical policies. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | The keys of the rate read from the mortality table |
| Plan code, underwriting class, smoker status, cohort | Keys an assumption can vary by |
| Policies per record | Policies in the record. Blank: 1. |
| Face | Per policy, at the valuation date |
| Face growth | Optional. The annual rate the face grows at. Blank: 0. |
| Face change policy year and face before the change | Optional. A change in the face at an anniversary in policy year 2 or later, read only by the US nonforfeiture basis's change-in-benefit option. The face field is the new face. Blank: no change. |
| Premium mode, premium-paying years, modal premium | The premium per payment, per policy. A periodic mode with one premium-paying year is refused. |
| Premium by policy year | Optional. The premium per payment in each policy year, the last repeating |
| Premiums paid to date | Optional. Per policy, for a limited death benefit that refunds premiums |
| Return of premium and graded death benefit switches | Optional. A blank switch is off. |
| Dividend option | Optional. Cash, paid-up additions, accumulate or premium reduction. Blank: paid-up additions. Read only while the page's dividend option is left as each record's own; another choice there applies to every policy. |
| Paid-up additions, dividend accumulations, premium credit | Optional. Per policy at the valuation date. Blank: 0. |
| Premium credit held | Optional. Per policy in force, the premium credit of policies already gone that is held to the next anniversary and paid in cash then. Blank: 0. |
| Loan balance and loan rate | Optional. Per policy, interest added to date. Blank: no loan, and the page's rate. A loan with no rate on the record or on the page runs at 0%, so its balance does not grow. A balance above the opening cash value, with the paid-up additions' cash value and accumulations, is refused: the policy is overloaned at the valuation date. |
| Extended term fields | Optional. For a record already on extended term: its amount, the policy month its cover ends, and any pure endowment |
| Riders | Optional. The riders attached, their amounts, and a second life's sex and issue age. Riders given the same for every record, with no amounts, are held with no amount. An accidental death or term rider then stops the run, as it needs an amount. |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused. A premium whose policy month began on or before the valuation date is already paid and is not projected.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Current balances | Each record's values at the valuation date: policies per record, face amount and premiums paid to date |
| Product features | How the face changes; maturity age; cash values; what a policy that stops paying during the premium period takes (the cash value, or extended term), what extended term covers (the face, or the face less the loan) and a scale on its mortality; the limited death benefit |
| Premiums | Where the premium comes from (each record, a share of the face, or a rate table per 1,000 with an annual policy fee); mode and paying years; a change by policy year; premium tax |
| Dividends | Declared as a scale or as reversionary bonuses. For a scale: the scale table, a scale multiple and its changes from a calendar year, the first dividend year, the interest adjustment; the dividend option and the inputs of each option; the terminal dividend; what happens on death, on lapse and at the anniversary. For bonuses: their kind, rates by policy year or from a declaration date, the bonus cash value table, the terminal bonus, a cash bonus. |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly; the share of deaths that are accidental, by age |
| Lapse | Rates by policy year or a table, scale and addition; the share of the year's lapses in its first month; lapses within the year at a constant rate or spread evenly; lapses in a premium month before or after the premium; lapse rates on extended term |
| Loans | Loan rate charged; whether a policy lapses when its loan reaches the cash value |
| Commissions | A list of commissions (3.5), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on lapse and on death by policy year, on the upfront commissions or all |
| Expenses | A list of expenses (3.5), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; a scale on every expense |
| Riders | Each rider's kind, claim rates or costs, premium, term, what follows a claim, and its commission and expense |
| Valuation settings | The reserve method a projection holds (4); the legacy US statutory settings file |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code.

No input is required. These blanks change what is paid:

- With no cash value table and no nonforfeiture basis, the cash value is zero and a lapse is paid nothing.
- A blank first dividend year is 2: the first dividend is at the end of policy year 2.
- A blank purchase rate table buys paid-up additions at 1 per 1 of face. A blank cash value table for paid-up additions takes the purchase rates. A blank scale for paid-up additions takes the face's scale.
- A blank accumulation rate is 0.
- A face schedule on a record whose own growth rate is not 0 stops the run. A face schedule read from an in-force column is one number for every policy year, so a level face.
- A policy that a payment mode's rules or table give nothing keeps the record's own mode. A premium that is a share of the face, read from an in-force column, is 0 for a policy whose cell is blank.
- A maturity age read for each policy must be a whole age from 1 to 150, or 0 for none.
- A blank expense, commission or premium tax is zero. An expense item with no base is charged per policy, and a commission item with no base on premium. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1.
- A blank terminal dividend start is policy year 1. A blank terminal multiple takes the scale multiple, and so does a policy that the multiple's rules or table give nothing. A blank Terminal bonus paid on is death and maturity.
- In mortality improvement, a blank yearly rate is 0, a blank base year is 2015, and a blank last year or number of years is no limit. A policy that the yearly rate's table has no row for is improved on the scale beside it.
- A rider's blank scale on its rates is 1, and its blank commission or expense rate is the base policy's. The same holds for a policy that the rider's rules or table give nothing. A rider's premium mode needs a rate per 1,000, and is refused without one. Where a rider's rates are chosen by an in-force code, a record with a code not listed stops the run unless a rate is given for any other code.
- A part of a greatest or least of several cash values takes its shares typed, not from a table or a column.
- With attached bonuses, the cash value of a bonus comes from a table file: one table, a table for each in-force code, or a table for each rule. A single rate is refused.
- A blank extended term cover is the face less the loan, and a blank extended term mortality scale is 1.
- A blank loan rate on the page takes each record's loan rate, else 0%. A policy lapses when its loan reaches the cash value unless that is switched off.

## 3. The month, in order

The projection runs month by month from the day after the valuation date.

| Conversion | Formula |
|---|---|
| Monthly rate of death or lapse, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| First month's lapse rate, with a share in the first month | `share × annual rate` |
| Each other month's lapse rate then | `1 − ((1 − annual rate) / (1 − share × annual rate))^(1/11)` |
| Monthly discount factor | `(1 + discount rate)^(−1/12)` |
| Inflation index of an expense or commission | `(1 + inflation rate)^(months since the start of the first projected month / 12)`: 1 in the first projected month |

The mortality rate changes at each policy anniversary, and at each calendar year end under generational improvement.

Regular liability cash flows are paid and discounted at the cash flow timing. A forced lapse at the horizon is paid and discounted at the end of the last month. Cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Policies in force are those at the end of the month before. A premium due falls due. |
| Cash flow timing | Deaths, lapses and maturities leave and are paid. Premiums, expenses and commissions are paid. The loan is settled for the policies leaving. |
| End | The policies that stay have their month-end cash value. |

For one group of policies, each month:

1. A premium falls due at the start of each policy month in the paying period that the mode sets: every 12, 6, 3 or 1 months. A single premium falls due only in the issue month.
2. The cash value at the month-end is read from the cash value basis. The cash value a lapse is paid is linear between the value at the start of the month, after a premium due then, and the value at the end, read at the cash flow timing.
3. With a loan, if the loan balance has reached the cash value, every policy that does not die this month lapses.
4. Deaths are the policies in force times the monthly rate of death. Lapses are the monthly lapse rate times the policies that did not die. In the month before a maturity there are no lapses.
5. With extended term, the lapses in the premium-paying period take extended term if their cash value buys at least one whole month of cover. The rest are paid the cash value at the cash flow timing.
6. A death is paid the face of the month, or the limited death benefit in its period.
7. The premium is the modal premium times the policies in force at the start of the month. If lapses leave before the premium, the month's lapses pay none and take the cash value at the start of the month.
8. Expenses and commissions are calculated item by item on the policies in force at the start of the month and on the month's premium (3.5).
9. On a participating policy, the paid-up additions and accumulations of the policies leaving are paid with them, and the dividend is declared and applied in the last month of a policy year.
10. With a maturity age, the policies still in force after the deaths of the last month before the anniversary at that age mature. Each is paid the face, with its paid-up additions and accumulations.
11. The net cash flow is premiums, less death benefits, surrenders, maturities, cash dividends, expenses, and commissions net of chargebacks, plus the loan balances recovered from the policies leaving. It is discounted from the cash flow timing at the discount rate.
12. With lapse everything at the horizon, the policies still in force at the end of the last month lapse then. Each is paid its month-end cash value, discounted from the month-end.

### 3.1 Dividends from a scale

At the end of each policy year from the first dividend year, in the anniversary month, after that month's deaths and lapses, each policy still in force is declared a dividend per policy:

| Part | Formula, each part at least 0 |
|---|---|
| On the face | `scale rate per 1,000 × face / 1,000 × scale multiple` |
| On the paid-up additions | `scale rate for additions per 1,000 × paid-up additions face / 1,000 × scale multiple` |

The scale rate is the one for the issue age and the policy year ending. The scale for additions is read the same way, or by the attained age in that year. The scale multiple is the page's, times the multiple for the calendar year of the anniversary when it changes from a calendar year. The calendar year multiple also scales the dividend with its interest adjustment.

| Option | What the dividend does |
|---|---|
| Cash | Paid in cash at the anniversary |
| Paid-up additions | Buys `dividend / purchase rate` of paid-up face, the purchase rate per 1 of face at the attained age in the policy year starting, or in the one ending |
| Accumulate | Credited to the accumulation balance |
| Premium reduction | Held as a credit against each premium due in the next policy year. What is left at the next anniversary is paid in cash. With no premium due that year, the credit is held and paid in cash a year later, paid in cash now, or buys paid-up additions. |

Paid-up additions die at the base policy's rates and pay their face on death. Their cash value is the paid-up face times the cash value rate, linear within the policy year between the rates at the attained ages at its start and its end. A lapse is paid it at the cash flow timing, with the base cash value. A lapse before a premium due that month is paid the paid-up additions' cash value and the accumulations at the start of the month, with no interest, also in the settlement of its loan.

Accumulations earn the accumulation rate, a fixed rate or a point on the interest rate scenario, never below its floor. Interest is credited monthly, to the cash flow timing and then to the month-end. A death or lapse is paid its accumulations at the cash flow timing. A share of the balance, the policy year's withdrawal rate divided by 12, is withdrawn each month.

The premium credit of a policy that dies or lapses is refunded in cash then, paid at the next anniversary, or forfeited. Premium reductions reduce the premium received. Commissions and premium expenses stay on the gross premium.

With the interest adjustment, the dividend on the face is `scale rate per 1,000 × face / 1,000 × scale multiple + (dividend interest rate − scale interest rate) × interest base`, at least 0. The dividend interest rate is read at the start of the policy year. The interest base per policy is one of two:

| Interest base | Per policy |
|---|---|
| Cash value | The cash value at the start of the policy year plus that year's premiums |
| Reserve table | `(reserve per 1,000 at the end of the policy year before + net premium per 1,000) × face / 1,000`. The reserve is read by issue age and policy year, 0 in policy year 1. The net premium counts only in a year with a premium due. |

The dividend on paid-up additions can be adjusted the same way on their cash value.

The terminal dividend per policy is `terminal rate per 1,000 for the policy year × face / 1,000 × terminal multiple`. It is paid on death and on surrender from its first policy year, and at maturity if chosen. A post-mortem dividend can be paid on death in a policy year from the first dividend year: the year's full dividend, or the year's dividend times `(policy months completed in the year + cash flow timing) / 12`. If exits at the anniversary take that year's dividend, the lapses in the anniversary month are paid it in cash.

At maturity or a lapse at the horizon, the dividend declared that month is paid in cash whatever the option, and every premium credit is paid in cash.

### 3.2 Reversionary bonuses

At the end of each policy year from the first bonus year, each policy in force is declared a bonus:

| Kind | Bonus per policy |
|---|---|
| Simple | `bonus rate × sum assured` |
| Compound | `bonus rate × (sum assured + bonuses attached)` |
| Super-compound | `bonus rate × sum assured + rate on bonuses × bonuses attached` |

The rates are by policy year, or the rates declared from a date apply at every anniversary on or after it. The bonus attaches as paid-up face, or is paid in cash with the cash bonus. Attached bonuses are paid on death. On lapse, their cash value is set by the attained-age table. A table by years to maturity counts the years to the earlier of the end of cover and the maturity age, and is refused for a policy with neither. With a blank table, attached bonuses have no cash value and stay attached to policies that remain in force. On death an interim bonus is paid: none, the year's full bonus, or the year's bonus times `(policy months completed in the year + cash flow timing) / 12`. A terminal bonus is a share of the sum assured and the bonuses attached, or of either, or an amount per 1,000 of sum assured, by policy year. It is paid on the exits chosen: death and maturity, and surrender if added.

### 3.3 Extended term

A lapse during the premium-paying period takes extended term when extended term is chosen and the nonforfeiture basis gives extended term values. Single premium and paid-up policies take none.

| Item | Rule |
|---|---|
| Net cash value | Month-end base cash value, or opening base cash value for a lapse before a premium due that month, less the month-end loan balance. At 0 or less, the lapse takes cash value instead of extended term. |
| Amount | The face less the loan, or the face. It then follows the face's pattern from the lapse. In a period of the limited death benefit, a death is paid the amount times the period's face share, with the accidental share still paid in full if that is chosen. |
| Period | The longest whole number of months whose net single premium on the nonforfeiture basis is at most the net cash value. Less than one month: the lapse takes the cash value. |
| Excess | A net cash value above the net single premium of cover to the end buys a pure endowment, paid at the end of cover |
| Decrements | Deaths at the experience rates times the extended term mortality scale; lapses at the extended term lapse rates, paid the net single premium of the cover left; expiry at the end of the period |
| Flows | Per-policy maintenance expenses; no premiums and no commissions |

### 3.4 Policy loans

Each policy's loan balance accrues monthly at its rate: the record's loan rate, or the page's, a fixed rate or a point on the interest rate scenario times a multiplier plus a spread. Interest is added to the balance. At the cash flow timing the accrued balance is tested against the policy's cash value, with its paid-up additions' cash value and accumulations. If the balance has reached it and the overloan lapse is on, every policy that does not die that month lapses.

A policy leaving during the month settles its balance at the cash flow timing. A policy that lapses at the horizon settles at the final month-end. The death benefit, cash value or maturity value is reduced by the balance, up to the amount of the benefit. The balance beyond the benefit is written off with no cash. The benefit amounts are reported gross, and the balance recovered is income in the net cash flow. A lapse taking extended term buys its cover with the cash value less the balance, and the balance is closed. The balance accrues to the month-end for the policies that stay. Dividends do not change with loans.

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

### 3.6 The US minimum cash value

The minimum cash value of the US Standard Nonforfeiture Law is `present value of future death benefits − adjusted premium × present value of future premiums of 1 a year`, and not less than 0. It is on the nonforfeiture basis's mortality table and interest rate for the issue date. The basis is unvetted.

| Item | Formula, at issue |
|---|---|
| Net level premium | `present value of the death benefits / present value of premiums of 1 a year` |
| Capped net level premium | The net level premium, at most `premium cap × average face`. The average is over the first ten policy years. |
| Expense allowance | `share of face × average face + share of premium × capped net level premium` |
| Adjusted premium | `(present value of the death benefits + expense allowance) / present value of premiums of 1 a year` |

The starter model's basis has a share of face of 0.01, a share of premium of 1.25 and a premium cap of 0.04. A basis may also set:

| Option | Effect |
|---|---|
| Rate from the valuation rate | 125% of the valuation rate, to the nearest 0.0025 and not below the floor given, in place of a fixed rate |
| Uniform percentage premiums | The adjusted premiums are one percentage of the contract premiums. Without it, a line whose only cash value is the minimum is refused if its premiums change by policy year. |
| Change in benefit | The adjusted premium recomputed at a change in the face (4) |
| Average amount of a graded death benefit | The face before grading (the default), the graded amounts, or a uniform amount |
| Small-value exemption | A policy whose cash value and paid-up benefit never exceed a given share of the face at any anniversary has no minimum |
| Cap on the pure endowment | The pure endowment that extended term buys is at most the face. The value left unused is given in the run log and not paid. |

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of two: the present value of future benefits, expenses, commissions and cash dividends less premiums, at the discount rate, with no floor and with the future loan flows; or the cash value in force, with the paid-up additions' cash value and accumulations but not the premium credit | Projection items, not statutory reserves |
| US statutory, legacy | The Commissioners' Reserve Valuation Method or net level, chosen on the band, valued annually from issue on the guaranteed death benefits. Month-ends interpolate the terminal reserves and add the unearned net premium, or take the mean reserve. Band options add a deficiency reserve, the 1985 endowment test, immediate claims and a floor at the cash value. Paid-up additions and attached bonuses are valued as paid-up cover on the base policy's basis. Dividends are not reserved. | Unvetted |
| US statutory, VM-20 | Policies issued from 1 January 2020, and from 2017 where the entity elects it. The net premium reserve of the All Other category is the Commissioners' Reserve Valuation Method on the 2017 CSO loaded table, with no deficiency reserve, as a mean reserve with a due and deferred premium asset. The deterministic and stochastic reserves are calculated where the exclusion tests require them. | Unvetted |
| US nonforfeiture | The Standard Nonforfeiture Law minimum cash values by the adjusted premium method, and extended term on the same basis. Unless the basis specifies otherwise, death benefits are discounted to the middle of the month of death. | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the policy's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the death benefit in force and the investment component is what a surrender or a maturity pays, without a terminal dividend that is paid on surrender and not at maturity. The cash value of a policy that dies stays in claims. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's policies as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

A record with a change in the face is valued under the nonforfeiture basis's change-in-benefit option, which is unvetted. The adjusted premium is recomputed at the change:

| Change | Adjusted premium after it |
|---|---|
| Increase | `(present value of benefits on the new face + additional expense allowance − cash value at the change) / premium annuity from the change` |
| Decrease | The same, with no additional allowance. Nothing limits the cash value carried over the change, so the adjusted premium can be negative. The treatment of a decrease is one reading of the law and has not been checked against statute or industry practice. |

The option takes a level face and level premiums still due at the change, and refuses other records with a change. Without that option, or with no nonforfeiture basis, such a record runs from issue on its current face, and the run log counts these records.

## 5. A worked example

One record: 1,000 participating policies, male, issued at age 45 on 1 March 2016, each with a face of 100,000 and paid-up additions of 5,000, and an annual premium of 2,400 per policy for 55 years. Dividends buy paid-up additions. The valuation date is 31 January 2026.

The in-force file is the position at the last moment of the valuation date, so each policy has completed 9 years and 11 months. The first projected month, February 2026, is the last month of policy year 10. It ends at the anniversary of 1 March 2026, so a dividend is declared in it. The premium for policy year 11 falls due on 1 March, in the second month.

| Assumption | Value |
|---|---|
| Mortality | 2017 CSO loaded table, age last birthday, male: 0.00314 at issue age 45 in policy year 10 |
| Lapse rate | 0.03 a year |
| Cash value per 1 of face, at the end of policy years 9 and 10 | 0.20 and 0.23, linear between year-ends |
| Dividend scale per 1,000, issue age 45, policy year 10 | 3.00, for the face and for the paid-up additions |
| Purchase rate per 1 of paid-up face | 0.49 at attained age 54 and 0.50 at 55, also the cash value rates |
| Maintenance expense | 60 per policy per year, no inflation |
| Renewal commission | 0.02 of premium, from policy year 2. No premium is due in the first month, so it pays nothing then. |
| Discount rate | 0.04 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

At the valuation date the policies are 11 months into policy year 10, at attained age 54. The paid-up additions' cash value rate is then `0.49 × 1/12 + 0.50 × 11/12`, which is 0.49916666667 per 1 of face.

| Step | Calculation | Result |
|---|---|---:|
| Base cash value per policy at the valuation date | 100,000 × (0.20 + 0.03 × 11/12) | 22,750.00 |
| Paid-up additions' cash value per policy at the valuation date | 5,000 × 0.49916666667 | 2,495.833333 |
| Cash value at the valuation date, in total | 1,000 × (22,750.00 + 2,495.833333) | 25,245,833.33 <!-- check: opening_cash_value_total file=policy_summary --> |
| Annual rate of death | From the table | 0.00314 <!-- check: qx_annual month=1 --> |
| Monthly rate of death | 1 − (1 − 0.00314)^(1/12) | 0.0002620440058 |
| Deaths, policies | 1,000 × 0.0002620440058 | 0.2620440058 <!-- check: deaths month=1 --> |
| Monthly lapse rate | 1 − 0.97^(1/12) | 0.002535048613837 |
| Lapses, policies | (1,000 − 0.2620440058) × 0.002535048613837 | 2.5343843195 <!-- check: lapses month=1 --> |
| Death benefits on paid-up additions, in total | 0.2620440058 × 5,000 | 1,310.2200 <!-- check: pua_death_benefits month=1 --> |
| Death benefits, in total | 0.2620440058 × (100,000 + 5,000) | 27,514.6206 <!-- check: death_benefits month=1 --> |
| Base cash value per policy at mid-month | 0.5 × 22,750.00 + 0.5 × 23,000.00 | 22,875.00 |
| Paid-up additions' cash value per policy at mid-month | 0.5 × 2,495.833333 + 0.5 × 5,000 × 0.50 | 2,497.916667 |
| Surrenders of paid-up additions, in total | 2.5343843195 × 2,497.916667 | 6,330.6808 <!-- check: pua_surrenders month=1 --> |
| Surrenders, in total | 2.5343843195 × (22,875.00 + 2,497.916667) | 64,304.7221 <!-- check: surrenders month=1 --> |
| Policies staying | 1,000 × (1 − 0.00314)^(1/12) × 0.97^(1/12) | 997.2035716746 <!-- check: inforce_bom month=2 --> |
| Dividend per policy | 3.00 × 100,000 / 1,000 + 3.00 × 5,000 / 1,000 | 315.00 |
| Dividends declared, in total | 997.2035716746 × 315.00 | 314,119.1251 <!-- check: dividends month=1 --> |
| Paid-up face bought, in total | 314,119.1251 / 0.50 | 628,238.2502 <!-- check: pua_purchased month=1 --> |
| Paid-up additions in force at the start of the next month, in total | 997.2035716746 × (5,000 + 315.00 / 0.50) | 5,614,256.1085 <!-- check: pua_face_bom month=2 --> |
| Paid-up additions' cash value per policy at month-end | (5,000 + 315.00 / 0.50) × 0.50 | 2,815.00 <!-- check: pua_cash_value_per_policy_eom month=1 --> |
| Cash value per policy at month-end | 100,000 × 0.23 + 2,815.00 | 25,815.00 <!-- check: cash_value_per_policy_eom month=1 --> |
| Cash value in force at month-end | 997.2035716746 × 25,815.00 | 25,742,810.20 <!-- check: cash_value_inforce_eom month=1 --> |
| Premiums | None due this month | 0.00 <!-- check: premiums month=1 --> |
| Maintenance expenses, in total | 1,000 × 60 / 12 | 5,000.00 <!-- check: maintenance_expenses month=1 --> |
| Net cash flow, in total | −27,514.6206 − 64,304.7221 − 5,000.00 | (96,819.34) <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.04^(−0.5 / 12) | 0.9983671382 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow, in total | (96,819.34) × 0.9983671382 | (96,661.25) <!-- check: pv_net_cash_flow month=1 --> |

The dividend buys paid-up additions, so it is not a cash flow. The second month starts from 997.2035716746 policies, whose premiums are 997.2035716746 × 2,400 = 2,393,288.57 <!-- check: premiums month=2 --> in total. Their commission is 2,393,288.57 × 0.02 = 47,865.77 <!-- check: commissions month=2 --> in total.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- Reduced paid-up is not available. A lapse is paid the cash value, or takes extended term. With lapses before the premium, a policy lapsing in its last premium month can elect extended term before paying that premium.
- Extended term is not available on a participating line, and needs a nonforfeiture basis that gives extended term values.
- Dividends come from a declared scale, and bonuses from declared rates. Neither is calculated from experience, and the contribution method is not available.
- Dividends and bonuses are declared in the last month of a policy year. No separate calendar year-end declaration is made.
- The dividend options are cash, paid-up additions, accumulation and premium reduction. There is no one-year term option.
- There is no closed block and no separate liability for dividends declared and not yet paid.
- Policy loans are only the balances at the valuation date, with interest added. There are no new loans, no repayments, no automatic premium loans and no direct recognition of loans in the dividends.
- Coinsurance and modified coinsurance are refused on a line with a dividend scale or bonuses paid in cash. Yearly renewable term is allowed.
- Accelerated critical illness is not available on a participating line.
- The face does not decrease at the policyholder's request.
- The dividend scale, the scale for additions, and the purchase and cash value rates for additions are read at whole issue ages, policy years and attained ages. So are the reserve and net premium tables of the interest adjustment. An issue age, policy year or attained age outside one of these tables, that the projection will read, is an error when the run is set up. The bonus cash value table takes its nearest rate outside its range.

## 7. How it was checked

Some independent checks rebuild the full projection from in-force files, assumptions and tables. Others start with projected base cash flows and recompute only the feature being checked. The comparisons run month by month for the test records.

- One check projects twelve whole life records on non-participating assumptions: limited pay, life pay, pay to 65, single premium, a growing face and a limited death benefit, on the US Standard Nonforfeiture Law cash values with mortality improvement. It runs at timings of 0, 0.25, 0.5 and 1, with lapses before the premium, the lapse at the horizon, a maturity age of 100 and a cash value table, on both projection reserve methods.
- A second check projects seven synthetic whole life cases, one per premium mode, one paid up and one maturing at 100, with a cash value table, expense inflation, premium tax and premium expense, at timings of 0, 0.25, 0.5, 0.75 and 1.
- The participating check recomputes the dividend layer of eleven participating records over fourteen runs. They cover every dividend option, the scale for additions by issue age or attained age, purchase at either age, accumulations at a fixed and a floored scenario rate with withdrawals, premium credits under each exit rule, terminal and post-mortem dividends, exits at the anniversary, the calendar year multiple, the interest adjustment on both bases, a maturity age, lapses before the premium and the lapse at the horizon. It takes the base policy's flows from a run without dividends, and recomputes its deaths and lapses.
- The bonus check recomputes reversionary bonuses on two whole life lines, one with cash bonuses, beside endowment and money-back lines, with interim and terminal bonuses and declarations from a date.
- The loan check recomputes the balances, overloan lapses, settlement at exit and write-offs of whole life lines with fixed and scenario loan rates, and with the lapse at the horizon. It also runs universal life and endowment lines.

Separate independent checks cover accelerated critical illness on whole life, reinsurance on a whole life line with loans, the legacy US statutory reserve and the VM-20 net premium reserve of the whole life test records, and the EBS best estimate liability of the whole life records in one block. The IFRS 17 check recomputes the cohorts of whole life policies with no cash values at two closes, from the raw inputs: the present values by component at the current and locked-in curves, the risk adjustment, the contractual service margin or loss, and its roll-forward and insurance revenue.

The independent checks do not cover the following.

- extended term on a whole life line (the extended term check runs on preneed);
- riders other than accelerated critical illness on whole life;
- premiums from a rate table on whole life lines (the rate table check runs on term), and premiums as a share of the face;
- deaths or lapses spread evenly within the year, and a share of the year's lapses in its first month, on whole life lines (the endowment check runs both);
- policy loans on a participating policy, where the balance is settled against paid-up additions, accumulations and the terminal dividend (the loan check's whole life lines are not participating);
- the VM-20 deterministic and stochastic reserves on whole life beyond a one-policy test case.

Last reviewed: 2026-12-25, 0.3.1.
