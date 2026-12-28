# Term life

Term life pays its face on a death before its cover ends. Premiums are level or set by a rate table, and the face can be level, growing or decreasing. At the end of cover the policies still in force expire, or renew on yearly renewable term premiums to a later age. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Cover | For a number of years, to the anniversary at an age, or the earlier of the two |
| Premiums | Single, or annual, semiannual, quarterly or monthly for a number of years. The premium is each record's, a share of the face, or a rate per 1,000 of face from a table plus a policy fee. |
| Premium changes | A multiple of each record's premium by policy year, or each record's own premium by policy year |
| Face | Level; growing or decreasing at each record's rate, monthly or at anniversaries, compound or simple, stopped or capped; or a schedule by policy year as a multiple of the face at issue |
| Graded death benefit | A share of the face paid on death in the first policy years |
| Return of premium | The premiums paid, with interest, returned to the policies in force at the end of cover, or paid as the death benefit in the return of premium years |
| Post-level term | Renewal at the end of the level term on yearly renewable term premiums by attained age, with a shock lapse at a premium jump and mortality deterioration of the policies that stay |
| Cash values | The US minimum nonforfeiture value, a share of the face by policy year, or the greatest or least of several |
| Extended term | A lapse during the premium-paying period buys extended term insurance with its cash value |
| Lapses | By policy year, with a share of the year's lapses put in its first month, and lapses before or after a premium due that month |
| Riders | Accidental death, term on the insured or on a second life, claim cost riders, and accelerated critical illness |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per policy, per 1,000 of face, on premium or on premiums paid to date, for the policy years given. Commission chargebacks on death and lapse. |
| Reinsurance | Coinsurance, modified coinsurance and yearly renewable term. Funds withheld is projected as modified coinsurance. |
| New business | From a sales plan, each policy issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per policy, or per group of identical policies. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex, issue age, underwriting class, smoker status, cohort, plan code | Select the mortality rate, and let an assumption vary by them |
| Policies per record | Policies in the record. Blank: 1. |
| Face amount | Per policy, at the valuation date |
| Face growth rate | Annual rate, negative for decreasing term. Blank: 0. |
| Face change policy year and face before the change | Optional. A change in the face at an anniversary in policy year 2 or later, read only by the US nonforfeiture basis's change-in-benefit option. Without that option, or with no nonforfeiture basis, the record runs from issue on its current face, and the run log counts these records. |
| Coverage years, coverage to age | When cover ends. With both, the earlier. Blank: cover runs to the policy anniversary at age 121. |
| Premium mode, premium-paying years, premium | The premium per payment, per policy. Blank paying years: the whole cover. A periodic mode with one premium-paying year is refused. |
| Premium by policy year | Optional. The premium per payment in each policy year, the last repeating |
| Return of premium fields | Whether the policy returns premiums, its years, interest, timing and expiry share. Blank switch: off. For an expiry refund, blank interest is 0 and a blank refund period uses the term of cover. |
| Graded death benefit fields | Whether the death benefit is graded, and the share of the face paid by policy year. A blank switch is off. |
| Post-level term to age | Optional. The age at whose anniversary renewable cover ends |
| Premiums paid to date | Optional. Per policy. Blank: rebuilt from the premium and the due dates since issue. |
| Riders, rider amounts, rider life | The riders a policy holds, each rider's amount, and a second life's sex and issue age. Riders given the same for every record, with no amounts, are held with no amount. An accidental death or term rider then stops the run, as it needs an amount. |
| Treaties | The reinsurance treaties the policy is ceded under |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A premium due in a policy month that began on or before the valuation date has been paid. A record dated after the valuation date is refused.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | How the face changes over time; the cash value paid on a lapse; extended term (the election, what it covers, a scale on its mortality); post-level term (the renewable premium per 1,000 by attained age, its policy fee and mode factors, the jump ratio's definition, the shock lapse, mortality deterioration) |
| Premiums | Where the premium comes from (each record's, a share of the face, or a rate table and annual policy fee); the mode; a change by policy year; premium tax |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly |
| Lapse | Rates by policy year or from a table, scale and addition; the share of a year's lapses in its first month; lapses within the year at a constant rate or spread evenly; lapses before or after a premium due that month; lapse rates on extended term |
| Commissions | A list of commissions (3.6), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on death and on lapse, by policy year, on the upfront commissions or on all |
| Expenses | A list of expenses (3.6), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; a scale on every expense |
| Riders | Each rider's kind, claim rate or cost, premium, commission and expense, and how long it covers and is paid for |
| Reinsurance | The treaties |
| Valuation settings | The reserve method a projection holds (4); the legacy US statutory settings file |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code.

No input is required. If the mortality table or lapse rates are blank, the corresponding base rate is zero. An explicit addition still increases that rate. A blank expense, commission or premium tax is zero. An expense item with no base is charged per policy, and a commission item with no base on premium. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1. A blank cash value is the nonforfeiture minimum when the run has a nonforfeiture basis, and nothing otherwise: a lapse is then paid nothing. A blank choice of when a return of premium is paid is at expiry on term. A blank share returned at expiry is 1. A blank extended term election is 0: a lapse takes the cash value. A blank renewable premium scale uses a rate of 0 per 1,000 of face from age 0 through age 120. The renewable policy fee still applies. The renewable premium scale and its guaranteed scale take one rate or a list by age, typed, not a table file or a column. A blank shock lapse and a blank deterioration effectiveness are none. With a table of shock lapses by jump ratio, the shock lapse per jump ratio and its cap are not read. A rider's blank scale on its rates is 1, and its blank commission or expense rate is the base policy's. The same holds for a policy that the rider's rules or table give nothing. A rider's premium mode needs a rate per 1,000, and is refused without one. Where a rider's rates are chosen by an in-force code, a record with a code not listed stops the run unless a rate is given for any other code. A part of a greatest or least of several cash values takes its shares typed, not from a table or a column. A blank flat multiple is 1 in every post-level year. A blank level premium policy fee is the renewable policy fee. A face schedule on a record whose own growth rate is not 0 stops the run. A face schedule read from an in-force column is one number for every policy year, so a level face. A policy that a payment mode's rules or table give nothing keeps the record's own mode. A premium that is a share of the face, read from an in-force column, is 0 for a policy whose cell is blank.

## 3. The month, in order

The projection runs month by month from the day after the valuation date.

| Conversion | Formula |
|---|---|
| Annual rate of death | `table rate × scale × improvement factor + addition`, held between 0 and 1 |
| Annual lapse rate | `rate for the policy year × scale + addition`, held between 0 and 1 |
| Monthly rate of death or lapse, at a constant rate (the default) | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Discount factor | `(1 + discount rate)^(−(months from the projection start + cash flow timing) / 12)` |

With a flat improvement rate, the improvement factor is `(1 − improvement rate)^(calendar year − base year)`. The calendar year is the month's under generational improvement and the valuation date's under static improvement. A blank base year is 2015, and a blank yearly rate is 0. Improvement can stop at a last calendar year, or a number of whole years after the valuation year, every later year keeping that year's factor. Blank: it never stops. Rates of death change at each policy anniversary, and at each calendar year end under generational improvement. With a share of a year's lapses put in its first month, that month's rate is `share × annual rate`. The other eleven months take the one monthly rate that keeps the year's total at the annual rate.

Regular liability cash flows are paid and discounted at the cash flow timing. A forced lapse at the horizon is paid and discounted at the end of the last month. Cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Policies in force and the face are those at the start of the month. A premium falls due on the first day of a policy month that is a due date. |
| Cash flow timing | Premiums are received. Deaths and lapses leave. Death benefits, surrenders, expenses and commissions are paid. |
| End | Cover ends for the policies still in force in its last month. The policies that stay have their month-end cash value. |

For one group of policies, each month:

1. The annual rate of death and the lapse rate for the policy year are made monthly. After the level term of a post-level term policy, the rate of death is deteriorated.
2. A premium is due on a due date within the premium-paying years and the cover. The policies in force at the start of the month pay it. With lapses before the premium, that month's lapses do not pay it.
3. Deaths are the policies in force times the monthly rate of death.
4. With an accelerated critical illness rider, claims are the policies that did not die times the monthly incidence rate.
5. Lapses are the monthly lapse rate times the policies that neither died nor claimed.
6. A death is paid the death benefit per policy.
7. A lapse is paid the cash value at the cash flow timing: `(1 − cash flow timing) × cash value at the start + cash flow timing × cash value at the end`. In a month with a premium due, the value at the start is the value just after it. With lapses before the premium, a lapse is paid the value at the start, before the premium. With extended term elected, a lapse in the premium-paying period buys extended term insurance instead.
8. In the last month of a post-level term policy's level term, a share of the policies left after the month's deaths and lapses shock-lapse. With every jump chosen, the same happens before each later anniversary. They take no cash value.
9. Expenses and commissions are calculated item by item on the policies in force at the start of the month and on the month's premium (3.6). Chargebacks are taken on the deaths and the lapses, shock lapses included.
10. In the last month of cover, the policies still in force after the month's decrements expire at the month-end. With a return of premium at expiry, each is paid the premiums accumulated to the month-end times the share returned.
11. The net cash flow is premiums, riders' premiums included, less death benefits, surrenders (returns of premium at expiry included), living rider claims, expenses, and commissions net of chargebacks. It is discounted from the cash flow timing at the discount rate.
12. With lapse everything at the horizon, the policies still in force at the end of the last month lapse then. Each is paid its month-end cash value, discounted from the month-end.

### 3.1 Premiums

| Premium from | Premium per policy per payment |
|---|---|
| Each record's (the default) | The record's premium, times the multiple for the policy year; or the record's own premium for the policy year |
| A share of the face | `share for the policy year × face at the start of the month / payments a year` |
| A rate table | `(rate per 1,000 for the issue age and policy year × premium face / 1,000 + annual policy fee) × mode factor` |

The mode factor is `1 / payments a year` unless the product's file gives one. If Premium face is blank, the face at issue is used. Growth after issue does not change a rate table premium. A single premium is paid once, at issue.

### 3.2 The death benefit

The face in a policy month is the face at the valuation date times the face multiple then, divided by the multiple at the valuation date. With no face pattern, the multiple is `(1 + face growth rate)^(policy months / 12)`.

| Design | Death benefit per policy |
|---|---|
| Level or changing face | The face for the month |
| Graded | `face × graded share for the policy year`. The share is 1 after the last year listed. |
| Return of premium at expiry | The face, graded if grading is set. The return is paid only at the end of cover. |
| Return of premium on death | In the return of premium years, the premiums accumulated to mid-month, or the graded face if greater when grading is set. The face after them. |

The premiums accumulate monthly: `accumulation at the start of the month = accumulation a month earlier × (1 + return of premium interest)^(1/12) + premium due`. The accumulation starts at issue and is rebuilt for the months before the valuation date. With premiums paid to date given, the rebuilt accumulation is scaled to it.

### 3.3 Cash values and extended term

A cash value is the US minimum nonforfeiture value or a share of the face by policy year. The share is held through the year, or interpolated monthly between the year ends. A cash value basis can be the greatest or the least of several. There is no cash value once the level cover ends.

The US minimum value uses the adjusted premium method of the Standard Nonforfeiture Law. Level or decreasing term of at most the basis' maximum years, ending before its age limit, with level premiums over the whole cover, has no cash value. The shipped basis sets 20 years and age 71. A return of premium at expiry is valued as a pure endowment at the end of cover. With the basis's change-in-benefit option, a record with a change in face has its adjusted premium recomputed at the change, from the cash value then. An increase takes an additional expense allowance and a decrease takes none. Nothing limits the cash value carried over a decrease, so the adjusted premium can be negative. The treatment of a decrease is one reading of the law and has not been checked against statute or industry practice.

Extended term can apply to a periodic-premium policy if the election is before the end of the premium-paying period. The election is tested at the unpaid premium date for lapses before a premium, and at month-end for other lapses. The cash value buys cover for the face, for the longest whole number of months whose net single premium on the nonforfeiture basis it pays for. A value above the cost of cover to the end buys a pure endowment, paid then. Policies on extended term die at the experience rates times the extended term scale and lapse at the extended term rates, paid their value. They pay maintenance expenses and no premiums or commissions.

### 3.4 Post-level term

A post-level term policy needs a level face with no growth, return of premium or grading, a periodic premium mode, and premiums for the whole level term. Its renewable premium scale covers every age from the end of the level term to the end of cover.

| Item | Formula |
|---|---|
| Renewable premium per payment | `(renewable rate per 1,000 at the attained age × face / 1,000 + renewable policy fee) × renewable mode factor` |
| First jump ratio, gross annual (the default) | `first renewable premium per payment × payments a year / (last level payment × payments a year)` |
| First jump ratio, study definition | `renewable rate per 1,000 / ((level payment / renewable mode factor − level policy fee) × 1,000 / face)` |
| Later jump ratio | The renewable annual premium over the one a year earlier (study definition: the rates per 1,000) |
| Shock lapse, by factor | `shock lapse per jump ratio × (jump ratio − 1)`, at most the cap |
| Shock lapse, by table | Linear between the table's points, flat above the last, from no shock at a ratio of 1 |
| Shock lapse from a table of the year's total | `1 − (1 − total) / (1 − base lapse rate)`, at least 0 |

A sensitivity that switches post-level term off runs each policy as one without it: cover ends with the level term, with no renewable premiums after, and a policy already past its level term at the valuation date is not in force. On the product itself, post-level term to age in the in-force file with post-level term off stops the run.

The renewable mode factor defaults to one divided by the number of payments a year. A jump ratio of 1 or less gives no shock lapse. The shock lapse is in addition to the base lapse unless the table's rates are the year's total. Base lapses continue by policy year after the jump.

| Deterioration method | Rate of death of the policies that stay |
|---|---|
| Static (the default) | `base rate + shock × effectiveness × (base rate − select rate) / (1 − shock)`, the difference at least 0 |
| Cohort | `base rate + the sum over lapse groups of (group's ratio to the policies that stay × (base rate − the group's select rate))`, each difference at least 0, with a group added at each later selective lapse |
| Flat multiple | `base rate × multiple for the post-level year`, the last repeating and a 1 ending it |

Each result is at most 1. The select rate is the mortality table's rate for a life newly select at the age at the jump. Static deterioration uses the first jump's shock lapse only. An effectiveness of 0 turns static and cohort deterioration off.

The flat multiples and the excess lapse reference may be read from a table, whose heading says how its years count. With Post-level year, 1 is the first year after the level term, as in a typed list. With Policy year, 1 is the policy's own first year. A table by policy year that ends before the level term does gives every post-level year its last row.

### 3.5 Riders

| Rider kind | Claims | In force |
|---|---|---|
| Accidental death | Policies in force × the monthly claim rate × the rider amount | The base policy's |
| Term on the insured | The base deaths × the rider amount | The base policy's |
| Term on a second life | The second life's deaths, at its own mortality, × the rider amount | The base policies times the second life's survival |
| Claim cost | `policies in force × annual cost per 1,000 × benefit / 1,000 / 12`. The benefit is the base's annual premium, the face, or the rider amount. | The base policy's |
| Accelerated critical illness | Claims × the share accelerated × the death benefit | Claimants leave, or stay on the face not accelerated |

A rider premium is a rate per 1,000 of the rider amount, by attained age or level at the issue age, or a share of the base premium. It takes the base's commission and expense items on premium unless the rider gives its own rates. A rider ends at an age or after a number of years, and its premiums after a number of years.

### 3.6 Expenses and commissions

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
| Projection | One of two: the present value of future benefits, expenses and commissions less premiums, at the discount rate, with no floor; the cash value | Projection items, not statutory reserves |
| US minimum cash values | The Standard Nonforfeiture Law's adjusted premium method, on the nonforfeiture basis' mortality and rate, with the short-term exemption and extended term values | Unvetted |
| US statutory, legacy | For issues from 2000, Model 830 holds the greatest of the segmented, unitary and Section 6D reserves, subject to a cost of insurance minimum. Post-level term is valued on the guaranteed renewable premium scale. Earlier issues, or a band that turns Model 830 off: CRVM. | Unvetted |
| US statutory, VM-20 | For issues from 2020, and 2017 to 2019 by election: the Term category's net premium reserve on the 2017 CSO loaded table, with the prescribed lapse rates and the shock lapse at the end of a level period. It is reported as the mean reserve with a due and deferred premium asset. The minimum uses the cost of insurance to the next paid-to date. The deterministic and stochastic reserves are calculated where the exclusion tests require them. A group holding term never takes the deterministic exclusion test. | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the policy's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the death benefit in force and there is no investment component. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

| Model 830 item | Treatment |
|---|---|
| Mean reserve minimum | Cost of insurance prorated over the rest of the policy year. Issues from 2004 use ultimate mortality for this floor. |
| Optional deficiency reserve | Includes future-segment premium shortfalls. The unitary premium schedule applies when the unitary basic reserve prevails. |
| Mortality ratio for segmentation | At least 1, even when the optional adjustment is 0 |
| Interest rate at issue | Based on the full guaranteed cover, including post-level renewals, without a mortality-table cap. A separate nonforfeiture table still uses the level term band. |

The legacy yearly renewable term reserve credit uses a one-year mean at the valuation date and each month-end, independent of the gross reserve timing.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's policies as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

## 5. A worked example

One record: 1,000 policies of 20-year level term, male, issued at age 40 on 1 February 2016, each with a face of 100,000 and an annual premium of 260.

The in-force file is the position at the last moment of the valuation date of 31 January 2026, so each policy has completed ten policy years. The first projected month, February 2026, is the first month of policy year 11. Its annual premium falls due on 1 February. The run has no nonforfeiture basis, so there is no cash value and a lapse is paid nothing.

| Assumption | Value |
|---|---|
| Mortality | 2015 VBT select and ultimate, age nearest birthday, male composite, no improvement: 0.0018 at issue age 40 in policy year 11 |
| Lapse rate | 0.05 a year |
| Maintenance expense | 60 per policy per year, no inflation |
| Premium expense | 0.025 of each premium |
| Renewal commission | 0.02 of each premium from policy year 2 |
| Discount rate | 0.05 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

| Step | Calculation | Result |
|---|---|---:|
| Annual rate of death | From the table | 0.0018 <!-- check: qx_annual month=1 --> |
| Monthly rate of death | 1 − (1 − 0.0018)^(1/12) | 0.0001501239 <!-- check: qx_monthly month=1 --> |
| Deaths | 1,000 × 0.0001501239 | 0.1501239 <!-- check: deaths month=1 --> |
| Monthly lapse rate | 1 − 0.95^(1/12) | 0.0042653188 <!-- check: wx_monthly month=1 --> |
| Lapses | (1,000 − 0.1501239) × 0.0042653188 | 4.2646785 <!-- check: lapses month=1 --> |
| Premiums | 1,000 × 260 | 260,000.00 <!-- check: premiums month=1 --> |
| Death benefits | 0.1501239 × 100,000 | 15,012.39 <!-- check: death_benefits month=1 --> |
| Maintenance expenses | 1,000 × 60 / 12 | 5,000.00 <!-- check: maintenance_expenses month=1 --> |
| Premium expenses | 260,000 × 0.025 | 6,500.00 <!-- check: premium_expenses month=1 --> |
| Commissions | 260,000 × 0.02 | 5,200.00 <!-- check: commissions month=1 --> |
| Net cash flow | 260,000 − 15,012.39 − 5,000 − 6,500 − 5,200 | 228,287.61 <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.05^(−0.5 / 12) | 0.9979691415 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | 228,287.61 × 0.9979691415 | 227,823.99 <!-- check: pv_net_cash_flow month=1 --> |
| Policies staying | 1,000 − 0.1501239 − 4.2646785 | 995.585198 <!-- check: inforce_bom month=2 --> |

The second month starts from 995.585198 policies. No premium is due in it. Its maintenance expenses are 995.585198 × 60 / 12, which is 4,977.93 <!-- check: maintenance_expenses month=2 -->.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- There is no conversion to permanent insurance.
- After the level period, the one design is renewal at yearly renewable term premiums. It needs a level face with no return of premium or grading, level premiums for the whole level period and a periodic premium mode.
- A policy is not re-underwritten at the end of its level term. Every policy that does not lapse renews.
- A return of premium is paid on death in its years, or at the end of cover to the policies then in force. A lapse is not paid the premiums back. It is paid the cash value, which on the US minimum basis includes the value of a return at expiry.
- Premiums are paid in full while a policy is in force. There is no premium persistency assumption and no grace period.
- Reduced paid-up is not available. A lapse takes the cash value, or extended term during the premium-paying period. With lapses before the premium, a policy lapsing in its last premium month can elect extended term before paying that premium.
- There are no policy loans on term.
- A shock lapse at a premium jump takes no cash value. There is no cash value after the level term.
- A waiver of premium, or any other rider paid as a claim cost, has no disabled-lives state. A policy has at most one second life for its riders.
- Yearly renewable term reinsurance cedes the base policy's deaths. It does not cede accelerated critical illness claims or the deaths of the policies left after an acceleration.

## 7. How it was checked

Two independent calculations recompute term month by month from the in-force file, assumptions and mortality inputs. The first uses a published table and the second a synthetic table. They share no code with the model and compare every month of every record.

- The first covers the twelve term records shipped with the model's tests: 10, 20 and 30-year level term, term to age 65, and decreasing term with its face falling 5% a year. It uses select and ultimate mortality with a scale by issue age and generational improvement, lapses by plan and policy year, expenses and commissions, and the US minimum cash values of the shipped nonforfeiture basis, with the short-term exemption. It runs five cases: cash flow timing 0.5 over 50 years, 0 and 1 over two years, 0.25 with every policy lapsing at the horizon, and 0.75 with the cash value as the reserve. It compares the policies in force, deaths, lapses, expiries, premiums, death benefits, surrenders, expenses, commissions and cash values, the reserve at every month-end, and the policy summary's present values, opening reserve, opening cash value and adjusted premium.
- The second covers one four-year quarterly-premium term record, with cash value as a share of face interpolated monthly, premium tax, acquisition expenses and expiry. It uses the same timing and reserve method choices. The horizon is ten years except for the two-year horizon-lapse case.

Separate independent checks cover post-level term, return of premium, rate table premiums, the riders on a term line, commission chargebacks on term, sensitivities on the shipped term records, and reinsurance of term by yearly renewable term, in layers and with a return of premium paid on death. The post-level term check covers renewable premiums with a fee and mode factors, both jump ratio definitions, the shock lapse by factor and by table, in addition and as the year's total, at the first jump and at every jump, all three deterioration methods, and a lapse at the horizon. Its return of premium cases pay at expiry, with interest and a share returned, and on death. Further checks recompute the US statutory reserves of the shipped term records: the legacy reserve on level-premium records of one Model 830 segment, and the VM-20 net premium reserve. The EBS check recomputes the standard approach best estimate liability of the shipped term records. The IFRS 17 check recomputes, from the raw inputs at two closes, the cohorts of term policies and of a coinsured term block measured gross: the present values by component at the current and locked-in curves, the risk adjustment, the contractual service margin or loss, and its roll-forward and insurance revenue.

The regular independent checks do not cover the following.

- extended term on a term policy;
- graded death benefits that determine the amount paid. In the graded policy checked under yearly renewable term reinsurance, the premium refund always exceeds the graded amount.
- a face pattern other than compound monthly growth, such as a schedule by policy year;
- a share of a year's lapses put in its first month;
- deaths or lapses spread evenly within the year;
- premium changes by a policy-year multiple or by a schedule on the record. A rate table that changes by policy year is checked separately.
- Model 830 calculations on multiple segments or post-level term. A separate reserve rebuild compared these cases and found differences under its independently chosen conventions.
- the EBS scenario-based valuation of this product.

Last reviewed: 2026-12-25, 0.3.1.
