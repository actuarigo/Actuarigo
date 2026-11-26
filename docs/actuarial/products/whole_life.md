# Whole life

Whole life pays its face on death at any age, with premiums for a set number of years or for life. A participating policy also takes dividends from a declared scale, or reversionary bonuses, and the paid-up additions or accumulations they buy. Deaths and lapses take policies out of force, and a lapse is paid the cash value or takes extended term. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Premiums | Single premium, or level premiums annual, semiannual, quarterly or monthly for a number of years. The amount per payment is each record's, a share of the face, or a rate per 1,000 of face at issue by issue age and policy year, plus a policy fee, times a modal factor. |
| Premium changes | A multiple of the premium by policy year, or each record's own premium by policy year |
| Face | Level, or growing (compound or simple, monthly or at anniversaries, stopped after a policy year or capped), or a schedule by policy year as a multiple of the face at issue |
| Limited death benefit | In the first policy months: a share of the face, the premiums paid times a multiple, or the greater or lesser of the two; then the full face. Accidental deaths can take the full face. |
| Maturity | At the policy anniversary at an attained age, paying the face. Without one, the policy runs to the end of the mortality table. |
| Cash values | A share of the face by policy year, held for the year or linear between year-ends from 0 at issue, the minimum of the US Standard Nonforfeiture Law, or the greatest or least of several |
| Nonforfeiture | A lapse is paid the cash value, or takes extended term insurance during the premium-paying period |
| Dividends | A declared scale per 1,000 of face and of paid-up additions, by issue age and policy year, taken in cash, as paid-up additions, left to accumulate at interest, or to reduce premiums |
| Interest-adjusted dividends | The scale moved by the gap between a dividend interest rate and the rate the scale was built on |
| Terminal dividend | Per 1,000 of face by policy year, on death or surrender, and optionally at maturity |
| Reversionary bonuses | Simple, compound or super-compound, attached as paid-up face, with interim and terminal bonuses |
| Policy loans | Each policy's loan balance at the valuation date, grown at the loan rate and settled when the policy leaves |
| Riders | Accidental death, term on the insured or a second life, claim cost riders such as a waiver of premium, and accelerated critical illness |
| Lapses | By policy year, with an optional share of the year's lapses in its first month, before or after a premium due that month |
| Expenses and commissions | Per policy, per 1,000 of face and share of premium; commissions on premium, upfront and by policy year; chargebacks on death and lapse |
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
| Premium mode, premium-paying years, modal premium | The premium per payment, per policy |
| Premium by policy year | Optional. The premium per payment in each policy year, the last repeating |
| Premiums paid to date | Optional. Per policy, for a limited death benefit that refunds premiums |
| Cover to a number of years or to an age | Optional. Cover ends then, and the face is not paid. Blank: whole of life. |
| Dividend option | Optional. Cash, paid-up additions, accumulate or premium reduction. Blank: paid-up additions. Read only while the page's dividend option is left as each record's own; another choice there applies to every policy. |
| Paid-up additions, dividend accumulations, premium credit | Optional. Per policy at the valuation date. Blank: 0. |
| Premium credit held | Optional. Per policy in force, the premium credit of policies already gone that is held to the next anniversary and paid in cash then. Blank: 0. |
| Loan balance and loan rate | Optional. Per policy, interest added to date. Blank: no loan, and the page's rate. |
| Extended term fields | Optional. For a record already on extended term: its amount, the policy month its cover ends, and any pure endowment |
| Riders | Optional. The riders attached, their amounts, and a second life's sex and issue age |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused. A premium whose policy month began on or before the valuation date is already paid and is not projected.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | Face and how it changes; maturity age; cash values; what a policy that stops paying during the premium period takes (the cash value, or extended term), what extended term covers (the face, or the face less the loan) and a scale on its mortality; the limited death benefit |
| Premiums | Where the premium comes from (each record, a share of the face, or a rate table per 1,000 with an annual policy fee); mode and paying years; a change by policy year; premium tax |
| Dividends | Declared as a scale or as reversionary bonuses. For a scale: the scale table, a scale multiple and its changes from a calendar year, the first dividend year, the interest adjustment; the dividend option and the inputs of each option; the terminal dividend; what happens on death, on lapse and at the anniversary. For bonuses: their kind, rates by policy year or from a declaration date, the bonus cash value table, the terminal bonus, a cash bonus. |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly; the share of deaths that are accidental, by age |
| Lapse | Rates by policy year or a table, scale and addition; the share of the year's lapses in its first month; lapses within the year at a constant rate or spread evenly; lapses in a premium month before or after the premium; lapse rates on extended term |
| Loans | Loan rate charged; whether a policy lapses when its loan reaches the cash value |
| Commissions | Upfront and by policy year, as shares of premium; chargebacks on lapse and on death by policy year, on the upfront commission or all |
| Expenses | Acquisition per policy, per 1,000 of face and as a share of first-year premium; per policy per year and as a share of each premium; inflation |
| Riders | Each rider's kind, claim rates or costs, premium, term, what follows a claim, and its commission and expense |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code.

No input is required. These blanks change what is paid:

- With no cash value table and no nonforfeiture basis, the cash value is zero and a lapse is paid nothing.
- A blank first dividend year is 2: the first dividend is at the end of policy year 2.
- A blank purchase rate table buys paid-up additions at 1 per 1 of face. A blank cash value table for paid-up additions takes the purchase rates. A blank scale for paid-up additions takes the face's scale.
- A blank accumulation rate is 0.
- A blank terminal dividend start is policy year 1, and a blank terminal multiple takes the scale multiple.
- A blank extended term cover is the face less the loan, and a blank extended term mortality scale is 1.
- A blank loan rate on the page takes each record's loan rate. A policy lapses when its loan reaches the cash value unless that is switched off.

## 3. The month, in order

The projection runs month by month from the day after the valuation date.

| Conversion | Formula |
|---|---|
| Monthly rate of death or lapse, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| First month's lapse rate, with a share in the first month | `share × annual rate` |
| Each other month's lapse rate then | `1 − ((1 − annual rate) / (1 − share × annual rate))^(1/11)` |
| Monthly discount factor | `(1 + discount rate)^(−1/12)` |
| Expense inflation index | `(1 + inflation rate)^(months since the start of the first projected month / 12)`: 1 in the first projected month |

The mortality rate changes at each policy anniversary, and at each calendar year end under generational improvement.

Every cash flow in a month is paid at one point, the cash flow timing. It is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Policies in force are those at the end of the month before. A premium due falls due. |
| Cash flow timing | Deaths, lapses and maturities leave and are paid. A dividend is declared at an anniversary. Premiums, expenses and commissions are paid. The loan is settled for the policies leaving. |
| End | Cover ends for a policy whose cover runs to a number of years or an age. The policies that stay have their month-end cash value. |

For one group of policies, each month:

1. A premium falls due at the start of each policy month in the paying period that the mode sets: every 12, 6, 3 or 1 months. A single premium falls due only in the issue month.
2. The cash value at the month-end is read from the cash value basis. The cash value a lapse is paid is linear between the value at the start of the month, after a premium due then, and the value at the end, read at the cash flow timing.
3. With a loan, if the loan balance has reached the cash value, every policy that does not die this month lapses.
4. Deaths are the policies in force times the monthly rate of death. Lapses are the monthly lapse rate times the policies that did not die. In the month before a maturity there are no lapses.
5. With extended term, the lapses in the premium-paying period take extended term if their cash value buys at least one whole month of cover. The rest are paid the cash value at the cash flow timing.
6. A death is paid the face of the month, or the limited death benefit in its period.
7. The premium is the modal premium times the policies in force at the start of the month. If lapses leave before the premium, the month's lapses pay none and take the cash value at the start of the month.
8. Expenses and commissions are calculated:
    - maintenance per policy: the annual amount times the inflation index, divided by 12, times the policies in force, those on extended term included;
    - premium expense and premium tax: their shares of the month's premium;
    - acquisition: for a policy issued in the projection, in its issue month, the per-policy amount times the inflation index and the per-1,000 amount times the face divided by 1,000; and the share of first-year premium on premiums in policy year 1;
    - commissions: the upfront share of premiums in policy year 1, and the share for the policy year on later premiums;
    - chargebacks: the commission paid per policy since issue (the upfront commission only, or all), times the deaths and the lapses, times their rates for the policy year.
9. On a participating policy, the paid-up additions and accumulations of the policies leaving are paid with them, and at an anniversary the dividend is declared and applied.
10. With a maturity age, the policies still in force after the deaths of the last month before the anniversary at that age mature. Each is paid the face, with its paid-up additions and accumulations. Where cover ends at a number of years or an age, the policies in force at that month-end leave and the face is not paid.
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

Paid-up additions die at the base policy's rates and pay their face on death. Their cash value is the paid-up face times the cash value rate, linear within the policy year between the rates at the attained ages at its start and its end. A lapse is paid it at the cash flow timing, with the base cash value.

Accumulations earn the accumulation rate, a fixed rate or a point on the interest rate scenario, never below its floor. Interest is credited monthly, to the cash flow timing and then to the month-end. A death or lapse is paid its accumulations at the cash flow timing. A share of the balance, the policy year's withdrawal rate divided by 12, is withdrawn each month.

The premium credit of a policy that dies or lapses is refunded in cash then, paid at the next anniversary, or forfeited. Premium reductions reduce the premium received. Commissions and premium expenses stay on the gross premium.

With the interest adjustment, the dividend on the face is `scale rate per 1,000 × face / 1,000 × scale multiple + (dividend interest rate − scale interest rate) × interest base`, at least 0. The dividend interest rate is read at the start of the policy year. The interest base per policy is one of two:

| Interest base | Per policy |
|---|---|
| Cash value | The cash value at the start of the policy year plus that year's premiums |
| Reserve table | `(reserve per 1,000 at the end of the policy year before + net premium per 1,000) × face / 1,000`. The reserve is read by issue age and policy year, 0 in policy year 1. The net premium counts only in a year with a premium due. |

The dividend on paid-up additions can be adjusted the same way on their cash value.

The terminal dividend per policy is `terminal rate per 1,000 for the policy year × face / 1,000 × terminal multiple`. It is paid on death and on surrender from its first policy year, and at maturity if chosen. A post-mortem dividend can be paid on death in a policy year from the first dividend year: the year's full dividend, or the year's dividend times `(policy months completed in the year + cash flow timing) / 12`. If exits at the anniversary take that year's dividend, the lapses in the anniversary month are paid it in cash.

At a maturity, the end of cover or the lapse at the horizon, the dividend declared that month is paid in cash whatever the option, and every premium credit is paid in cash.

### 3.2 Reversionary bonuses

At the end of each policy year from the first bonus year, each policy in force is declared a bonus:

| Kind | Bonus per policy |
|---|---|
| Simple | `bonus rate × sum assured` |
| Compound | `bonus rate × (sum assured + bonuses attached)` |
| Super-compound | `bonus rate × sum assured + rate on bonuses × bonuses attached` |

The rates are by policy year, or the rates declared from a date apply at every anniversary on or after it. The bonus attaches as paid-up face, or is paid in cash with the cash bonus. Attached bonuses are paid on death, and a lapse is paid them at the bonus cash value table's rate. On death an interim bonus is paid: none, the year's full bonus, or the year's bonus times `(policy months completed in the year + cash flow timing) / 12`. A terminal bonus is a share of the sum assured and the bonuses attached, or of either, or an amount per 1,000 of sum assured, by policy year. It is paid on the exits chosen: death and maturity, and surrender if added.

### 3.3 Extended term

A lapse during the premium-paying period takes extended term when extended term is chosen and the nonforfeiture basis gives extended term values. Single premium and paid-up policies take none.

| Item | Rule |
|---|---|
| Net cash value | The cash value the lapse takes, less the loan balance at the month-end. At 0 or less, the lapse takes the cash value. |
| Amount | The face less the loan, or the face. It then follows the face's pattern from the lapse. |
| Period | The longest whole number of months whose net single premium on the nonforfeiture basis is at most the net cash value. Less than one month: the lapse takes the cash value. |
| Excess | A net cash value above the net single premium of cover to the end buys a pure endowment, paid at the end of cover |
| Decrements | Deaths at the experience rates times the extended term mortality scale; lapses at the extended term lapse rates, paid the net single premium of the cover left; expiry at the end of the period |
| Flows | Per-policy maintenance expenses; no premiums and no commissions |

### 3.4 Policy loans

Each policy's loan balance accrues monthly at its rate: the record's loan rate, or the page's, a fixed rate or a point on the interest rate scenario times a multiplier plus a spread. Interest is added to the balance. At the cash flow timing the accrued balance is tested against the policy's cash value, with its paid-up additions' cash value and accumulations. If the balance has reached it and the overloan lapse is on, every policy that does not die that month lapses.

Every policy leaving settles its balance at the cash flow timing: the death benefit, cash value or maturity value is paid less the balance, at most the benefit. The balance beyond the benefit is written off with no cash. The benefit amounts are reported gross, and the balance recovered is income in the net cash flow. A lapse taking extended term buys its cover with the cash value less the balance, and the balance is closed. The balance accrues to the month-end for the policies that stay. Dividends do not change with loans.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of two: the present value of future benefits, expenses, commissions and cash dividends less premiums, at the discount rate, with no floor and with the future loan flows; or the cash value in force, with the paid-up additions' cash value and accumulations but not the premium credit | Projection items, not statutory reserves |
| US statutory, legacy | The Commissioners' Reserve Valuation Method or net level, chosen on the band, valued annually from issue on the guaranteed death benefits. Month-ends interpolate the terminal reserves and add the unearned net premium, or take the mean reserve. Band options add a deficiency reserve, the 1985 endowment test, immediate claims and a floor at the cash value. Paid-up additions and attached bonuses are valued as paid-up cover on the base policy's basis. Dividends are not reserved. | Unvetted |
| US statutory, VM-20 | Policies issued from 1 January 2020, and from 2017 where the entity elects it. The net premium reserve of the All Other category is the Commissioners' Reserve Valuation Method on the 2017 CSO loaded table, with no deficiency reserve, as a mean reserve with a due and deferred premium asset. The deterministic and stochastic reserves are calculated where the exclusion tests require them. | Unvetted |
| US nonforfeiture | The minimum cash values of the Standard Nonforfeiture Law by the adjusted premium method, and the extended term values on the same basis | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. The amounts are for projection and analysis, not for a statutory filing.

The [US statutory](../us_statutory.md) and [EBS](../ebs.md) documents describe each basis.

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

At the valuation date the policies are 11 months into policy year 10, at attained age 54. The paid-up additions' cash value rate is then `0.49 × 1/12 + 0.50 × 11/12`, which is 0.4991666667 per 1 of face.

| Step | Calculation | Result |
|---|---|---:|
| Base cash value per policy at the valuation date | 100,000 × (0.20 + 0.03 × 11/12) | 22,750.00 |
| Paid-up additions' cash value per policy at the valuation date | 5,000 × 0.4991666667 | 2,495.833333 |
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
| Policies staying | 1,000 − 0.2620440058 − 2.5343843195 | 997.2035716746 <!-- check: inforce_bom month=2 --> |
| Dividend per policy | 3.00 × 100,000 / 1,000 + 3.00 × 5,000 / 1,000 | 315.00 |
| Dividends declared, in total | 997.2035716746 × 315.00 | 314,119.1251 <!-- check: dividends month=1 --> |
| Paid-up face bought, in total | 314,119.1251 / 0.50 | 628,238.2502 <!-- check: pua_purchased month=1 --> |
| Paid-up additions in force at the start of the next month, in total | 997.2035716746 × 5,000 + 628,238.2502 | 5,614,256.1085 <!-- check: pua_face_bom month=2 --> |
| Paid-up additions' cash value per policy at month-end | (5,000 + 315.00 / 0.50) × 0.50 | 2,815.00 <!-- check: pua_cash_value_per_policy_eom month=1 --> |
| Cash value per policy at month-end | 100,000 × 0.23 + 2,815.00 | 25,815.00 <!-- check: cash_value_per_policy_eom month=1 --> |
| Cash value in force at month-end | 997.2035716746 × 25,815.00 | 25,742,810.20 <!-- check: cash_value_inforce_eom month=1 --> |
| Premiums | None due this month | 0.00 <!-- check: premiums month=1 --> |
| Maintenance expenses, in total | 1,000 × 60 / 12 | 5,000.00 <!-- check: maintenance_expenses month=1 --> |
| Net cash flow, in total | −27,514.6206 − 64,304.7221 − 5,000.00 | (96,819.34) <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.04^(−0.5 / 12) | 0.9983671382 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow, in total | (96,819.34) × 0.9983671382 | (96,661.25) <!-- check: pv_net_cash_flow month=1 --> |

The dividend buys paid-up additions, so it is not a cash flow. The second month starts from 997.2035716746 policies, whose premiums are 997.2035716746 × 2,400 = 2,393,288.57 <!-- check: premiums month=2 --> in total. Their commission is 2,393,288.57 × 0.02 = 47,865.77 <!-- check: commissions month=2 --> in total.

Each figure in this section that is one of the engine's outputs is compared with a fresh run of the example by the documentation tests.

## 6. What it does not do

- Reduced paid-up is not available. A lapse is paid the cash value, or takes extended term.
- Extended term is not available on a participating line, and needs a nonforfeiture basis that gives extended term values.
- Dividends come from a declared scale, and bonuses from declared rates. Neither is calculated from experience, and the contribution method is not available.
- Dividends and bonuses are declared at policy anniversaries, never at a calendar year end.
- The dividend options are cash, paid-up additions, accumulation and premium reduction. There is no one-year term option.
- There is no closed block and no separate liability for dividends declared and not yet paid.
- Policy loans are only the balances at the valuation date, with interest added. There are no new loans, no repayments, no automatic premium loans and no direct recognition of loans in the dividends.
- Coinsurance and modified coinsurance are refused on a line with a dividend scale or bonuses paid in cash. Yearly renewable term is allowed.
- Accelerated critical illness is not available on a participating line.
- The face does not decrease at the policyholder's request.
- The dividend scale, the scale for additions, and the purchase and cash value rates for additions are read at whole issue ages, policy years and attained ages. So are the reserve and net premium tables of the interest adjustment. An issue age, policy year or attained age outside one of these tables, that the projection will read, is an error when the run is set up. The bonus cash value table takes its nearest rate outside its range.

## 7. How it was checked

Independent calculations recompute the projection from the in-force files, the assumptions and the published tables. They share no code with the projection and compare every month of every policy.

- One check projects twelve whole life records on non-participating assumptions: limited pay, life pay, pay to 65, single premium, a growing face and a limited death benefit, on the US Standard Nonforfeiture Law cash values with mortality improvement. It runs at timings of 0, 0.25, 0.5 and 1, with lapses before the premium, the lapse at the horizon, a maturity age of 100 and a cash value table, on both projection reserve methods.
- A second check projects seven synthetic whole life cases, one per premium mode, one paid up and one maturing at 100, with a cash value table, expense inflation, premium tax and premium expense, at timings of 0, 0.25, 0.5, 0.75 and 1.
- The participating check recomputes the dividend layer of eleven participating records over fourteen runs. They cover every dividend option, the scale for additions by issue age or attained age, purchase at either age, accumulations at a fixed and a floored scenario rate with withdrawals, premium credits under each exit rule, terminal and post-mortem dividends, exits at the anniversary, the calendar year multiple, the interest adjustment on both bases, a maturity age, lapses before the premium and the lapse at the horizon. It takes the base policy's flows from a run without dividends, and recomputes its deaths and lapses.
- The bonus check recomputes reversionary bonuses on two whole life lines, one with cash bonuses, beside endowment and money-back lines, with interim and terminal bonuses and declarations from a date.
- The loan check recomputes the balances, overloan lapses, settlement at exit and write-offs of whole life lines with fixed and scenario loan rates, and with the lapse at the horizon. It also runs universal life and endowment lines.

Separate independent checks cover accelerated critical illness on whole life, reinsurance on a whole life line with loans, the legacy US statutory reserve and the VM-20 net premium reserve of the whole life test records, and the EBS best estimate liability of the whole life records in one block.

No independent calculation covers these, among the features no check runs:

- extended term on a whole life line (the extended term check runs on preneed);
- riders other than accelerated critical illness on whole life;
- premiums from a rate table on whole life lines (the rate table check runs on term), and premiums as a share of the face;
- deaths or lapses spread evenly within the year, and a share of the year's lapses in its first month, on whole life lines (the endowment check runs both);
- policy loans on a participating policy, where the balance is settled against paid-up additions, accumulations and the terminal dividend (the loan check's whole life lines are not participating);
- the VM-20 deterministic and stochastic reserves on whole life beyond a one-policy test case.

Last reviewed: 2026-11-23, 0.1.0.
