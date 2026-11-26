# Universal life

A universal life policy has a face amount and an account value. Each month the premium is added, less its load, and the charges for cover and expenses are taken from the account value, which then earns a declared rate. A policy whose account value runs out lapses, unless a grace period or a secondary guarantee keeps it in force. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Premiums | A scheduled premium on a mode (annual, semiannual, quarterly or monthly) for a number of years, optionally stopping at an attained age. The premium is each record's, or a share of the face or the account value by policy year. A multiple by policy year changes it, and a share of policies paying by policy year scales it. |
| Crediting | A declared rate held for a guarantee period, then reset. The rate is a fixed number, a point on the interest rate scenario, or the earned rate of the asset portfolio; the last two take a multiplier and a spread. A floor and a ceiling apply. An account value bonus by policy year is credited on top. |
| Cost of insurance | A current table per 1,000 of net amount at risk, with a scalar, an addition, a table rating and a flat extra, and an optional guaranteed maximum table |
| Charges | A premium load by policy year (or split at the target premium), a charge per premium paid, a monthly policy fee, a monthly charge per 1,000 of face by policy year, and an annual charge on the account value. Each can have a guaranteed maximum. |
| Death benefit | Option A (level) or option B (face plus account value), at least the account value times a corridor factor: the guideline premium test factors, a table by attained age, or none |
| Surrender charge | Per 1,000 of face by issue age and policy year, stepping down each anniversary or each month |
| Partial withdrawals | A share of the account value by policy year, or from a table. Under option A they reduce the face. |
| Running out | The policy is in default when its account value, or its net cash value, runs out, and lapses after a grace period of whole months |
| Maturity | At an attained age; the account value is paid |
| Secondary guarantees | Any number of no-lapse guarantees, each tested by a shadow account, a cumulative premium test or a specified premium test |
| Policy loans | The loan balance at the valuation date, grown at the loan rate, with a collateral account inside the account value |
| Surrenders | By policy year, with a shock at an anniversary, a scale while a guarantee holds, and an optional dynamic lapse adjustment for the gap between a market rate and the credited rate |
| Expenses and commissions | Per policy, per 1,000 of face, share of premium and share of account value; commissions on premium split at the target premium, commissions on account value, and chargebacks on death and surrender |
| Riders | Accidental death, term on the insured or on a second life, and claim cost riders, each with its own premium |
| Reinsurance | Yearly renewable term, coinsurance and modified coinsurance. Funds withheld is projected as modified coinsurance. |

## 2. Inputs

### 2.1 The in-force file

One record per policy, or per group of identical policies. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex, issue age, underwriting class, smoker status | Select the rates in the mortality and COI tables |
| Plan code | Lets an assumption vary by plan |
| Policies per record | Policies in the record. Blank: 1. |
| Face amount | Per policy, at the valuation date |
| Face at issue | Optional. For a charge per 1,000 on the face at issue. Blank: the face. |
| Surrender charge face | Optional. The face the surrender charge per 1,000 applies to. Blank: the face. |
| Death benefit option | A or B. Blank: A. |
| Account value | Per policy, at the valuation date, including any loan collateral |
| Credited rate | Optional. The rate declared for the rest of the guarantee period in progress. Blank: set from the crediting assumptions. |
| Premium, premium mode and premium-paying years | The scheduled premium per payment, per policy. Blank mode: annual. Blank years: to maturity. |
| Premium by policy year | Optional. The premium per payment in each policy year, the last repeating |
| Target premium | Annual, per policy, for the commission and load split. Blank: 0, all premium above target. |
| Loan balance, loan rate, loan collateral | Optional. The balance per policy with interest added, its annual rate, and the collateral. Blank collateral: the balance. |
| Secondary guarantee fields | Optional. The status (active or lost), each shadow account value, each premium test's premiums paid and premiums due, the specified premium, the deficit, the premium pattern (the scheduled premium, or the guarantee's minimum), and the guarantees lost or failing. A blank opening is rebuilt from issue on the scheduled premiums. |
| Grace fields | Optional. Months in default at the valuation date, and the fees and COI in arrears |
| Rider fields | The riders attached, their amounts, and a second life's sex and issue age |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record issued on the valuation date is in force, with its first premium paid. A record dated after the valuation date is refused. A record with a single premium, or with one premium-paying year, is refused: the product takes a scheduled premium on a mode.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | Death benefit: the corridor, the discount rate for the net amount at risk, the account value the net amount at risk is taken on, the maturity age. Surrender charges: the table per 1,000 of face, and whether it steps down each anniversary or each month. Secondary guarantees: the guarantees, the test frequency, what happens to the charges while the account value is zero, the deficit rate, and the lapses while a guarantee holds. |
| Premiums | The premium type (each record's, or a share of the face or account value); mode; paying period; premium tax; a multiple by policy year; the share of policies paying, by policy year; a premium bonus by policy year |
| Crediting rates | Guarantee period in months; the current rate, the renewal rate and the rate for new business; floor and ceiling; keeping the current rate for the whole projection; the account value bonus by policy year |
| COI and charges | Current COI table, its rate basis, scalar, addition, table rating and flat extra; guaranteed maximum COI table and its rate basis; premium load or the load split at target; charge per premium; policy fee; charge per 1,000 of face and the face it is on; charge on the account value and the value it is on; a guaranteed maximum for each charge |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly |
| Lapse | Rates by policy year or a table, scale and addition; a shock at an anniversary; what puts a policy in default (the account value, or the net cash value from a policy year); the grace period in months; lapses within the year at a constant rate or spread evenly; dynamic lapse (market rate, sensitivity, floor, cap) |
| Partial withdrawals | Share of account value by policy year, or a table |
| Loans | The loan rate charged; the rate the collateral earns; whether a policy lapses when its loan reaches its value |
| Commissions | On premium up to and above target, by policy year; on account value, upfront and by policy year; chargebacks on death and on lapse, by policy year |
| Expenses | Acquisition per policy, per 1,000 of face and as a share of first-year premium; per policy per year, share of each premium, share of account value; inflation on the per-policy amounts |
| Riders | Each rider's kind, rates, premium, term and ages |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code. Rates by policy year repeat their last value.

No input is required. A blank COI table charges no cost of insurance. A blank corridor is no corridor: the death benefit is at least the account value. A blank surrender charge, policy fee, load, withdrawal or commission is zero. A blank maturity age is the age after the COI table's last age. A blank share of policies paying is every premium paid. A blank guarantee period is one month.

## 3. The month, in order

The projection runs month by month from the day after the valuation date. Policy months are counted from the issue date.

| Conversion | Formula |
|---|---|
| Monthly rate of death or surrender, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Monthly interest factor | `(1 + annual rate)^(1/12)` |
| Monthly interest factor with an account value bonus | `(1 + annual rate)^(1/12) × (1 + bonus rate)^(1/12)` |

A shock at an anniversary puts the shock's share of the year's surrender rate in the first month of the policy year and spreads the rest over the other eleven.

The policy's own transactions happen at the start of the month, the monthiversary. Every cash flow in the month is paid at one point, the cash flow timing. It is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Policies in force and account value are those at the end of the month before. The credited rate is set. The premium is added and the withdrawal and charges are taken. The loan step and the secondary guarantee tests are taken. |
| Cash flow timing | The account value after the charges has earned interest to this point. Deaths, surrenders and maturities leave and are paid on it. Premiums, expenses and commissions are paid. |
| End | The account value after the charges has earned interest for the whole month, for the policies that stay. |

For one group of policies, each month:

1. The credited rate is set. At the start of the projection it is the in-force credited rate, to the end of the guarantee period in progress. If that field is blank, it is the current rate for a policy part-way through a guarantee period, and the renewal rate for one whose period starts on the first projected day. At the start of each later guarantee period the rate is reset: to the new business rate in a policy's first month, and to the renewal rate otherwise, held between the floor and the ceiling. With the current rate kept, it is never reset.
2. A scheduled premium due this month is added, times the share of policies paying for the policy year. A premium is due on each scheduled date within the paying years and before the stop age. The premium load and the charge per premium are taken from it, and the premium bonus is added.
3. The partial withdrawal is the account value at the start of the month, times the policy year's share, divided by 12. It is at most the cash value at the start of the month. Under option A the face falls by the withdrawal.
4. The policy fee, the charge per 1,000 of face, the charge on the account value and the cost of insurance (3.1) are calculated and deducted with the withdrawal.
5. If those deductions are at least the account value after the premium, they are cut back in proportion to what is there, and the account value is zero. The policies are in default. They lapse this month, unless a grace period (3.3) or a secondary guarantee (3.4) keeps them in force.
6. Interest is credited on the account value from the start of the month to the cash flow timing.
7. Deaths are the policies in force times the monthly rate of death. Surrenders are the monthly surrender rate times the policies that did not die.
8. A death is paid the death benefit (3.2) on the account value at the cash flow timing.
9. A surrender is paid the account value at the cash flow timing, less the surrender charge per 1,000 times the surrender charge face divided by 1,000, and not less than zero.
10. The policies still in force in the last month before the policy anniversary at the maturity age mature, after that month's deaths and surrenders. Each is paid the account value at the cash flow timing.
11. Interest is credited on the account value after the charges for the whole month, for the policies that stay.
12. Expenses and commissions are calculated on the policies and account value at the start of the month and on the month's premium:
    - maintenance per policy: the annual amount times the inflation index, divided by 12, times the policies in force. The index is 1 in the first projected month and grows monthly at the inflation rate;
    - maintenance on account value: the annual share, divided by 12, times the account value;
    - premium expense and premium tax: their shares of the month's premium;
    - acquisition: per policy and per 1,000 of face in the issue month of a new policy, and the share of premium on first-year premiums;
    - commissions on premium: the up-to-target rate on the premium paid in the policy year up to the target premium, and the above-target rate on the rest, at the policy year's rates;
    - commissions on account value: one twelfth of the annual share, upfront in policy year 1, and after it the trail rate, whose first entry is for policy year 2;
    - chargebacks: the commission paid per policy since issue (the upfront commission only, or all), times the deaths and the surrenders, times their rates for the policy year.
13. The net cash flow is premiums, less death benefits, surrenders, partial withdrawals, maturities, expenses, and commissions net of chargebacks, plus the loans settled by the policies leaving (3.5). It is discounted from the cash flow timing at the discount rate.
14. With lapse everything at the horizon, the policies still in force at the end of the last month leave then. Each is paid its month-end account value, with no surrender charge, discounted from the month-end.

The cash value at a month-end is the account value then, less the surrender charge of the month that follows, and not less than zero. A partial withdrawal takes no surrender charge.

### 3.1 The cost of insurance

The net amount at risk per policy is `death benefit at the start of the month × (1 + discount rate for the net amount at risk)^(−1/12) − account value`, and not less than zero. Both are on the account value at the start of the month, before the premium, unless another base is chosen:

| Net amount at risk taken | Account value used |
|---|---|
| At the start of the month (blank) | Before the premium |
| After the premium | After the premium and its load |
| After the premium and charges | After the premium, policy fee, charge per 1,000, charge on account value and withdrawal |

The charge on the account value is on the value at the start of the month (blank), after the premium, or after the premium, policy fee, charge per 1,000 and cost of insurance.

The table rate and the flat extra are per 1,000 of net amount at risk a year. The addition is a rate a year per 1 of net amount at risk, so it is added times 1,000. The annual COI rate per 1,000 is `(table rate × COI scalar + addition × 1,000) × table rating + flat extra`, and not less than zero. The month's charge per policy is `net amount at risk × monthly rate per 1,000 / 1,000`.

| Rates are | Monthly rate |
|---|---|
| Annual, divided by 12 (blank) | `annual COI rate per 1,000 / 12` |
| Monthly | `(table rate × COI scalar + addition × 1,000 / 12) × table rating + flat extra / 12`, the table rate being per 1,000 a month |
| Annual, at a constant force | `1,000 × (1 − (1 − annual COI rate per 1,000 / 1,000)^(1/12))` |

A guaranteed maximum COI table is read with the table rating and the flat extra, but no scalar or addition. Each charge taken is the lesser of the current charge and its guaranteed maximum. A charge with no maximum is not capped.

### 3.2 The death benefit and the corridor

| Option | Death benefit per policy |
|---|---|
| A, level | The face, or the corridor factor times the account value if greater |
| B, increasing | The face plus the account value, or the corridor factor times the account value if greater |

The corridor factor is read at the attained age. The guideline premium test factors are 2.50 to age 40, linear between the published points to 1.00 at age 95, and 1.00 after. A corridor table gives a factor by attained age. Outside the table's ages, the nearest row applies.

### 3.3 Running out and the grace period

A policy is in default when its account value runs out. With the net cash value trigger, from the chosen policy year, it is also in default when the account value after the month's charges, less the surrender charge, the loan and any guarantee deficit, is zero or below. With no grace period, the policies in default lapse in that month and are counted with the surrenders, paid nothing. With a grace period, they stay in force for its whole months. The charges the account value cannot cover are carried as arrears and taken the next month. A death in grace is paid the death benefit less the arrears. A policy still in default at the end of the grace period lapses.

### 3.4 Secondary guarantees

A guarantee keeps a policy in force while its account value is zero, as long as its test passes and its period (to a policy year, to an attained age, or for life) has not ended. With several guarantees, any one that passes holds the policy.

| Test | Passes while |
|---|---|
| Shadow account | The shadow account, after the month's charges at the start of the month, is at least zero. It runs as the account value does, on its own credited rate (by policy year, or from the scenario), an interest bonus from a policy year, its own premium load (or one split at target), policy fee, charge per 1,000, charge on its value, and COI from its own table on its own net amount at risk. A negative value is taken as zero for the COI, and may grow at its own rate. |
| Cumulative premium | The premiums paid less withdrawals, accumulated at an interest rate, are at least the minimum premiums due, accumulated the same way. The minimum premium is an annual amount, or a rate per 1,000 of face by issue age and policy year. It falls due monthly (one twelfth) or at each anniversary, to the end of the guarantee, whether or not premiums are still payable. |
| Specified premium | The premiums paid are at least a flat annual specified premium, due monthly, with no interest |

Each guarantee is tested monthly, or at each anniversary with the result held for the policy year. A guarantee that does not allow catch-up is lost for good the first time its test fails. A policy whose status is lost has no test. While a guarantee passes and the account value is above zero, the surrender rate is scaled by the lapse scale while guaranteed. While a guarantee holds a policy at a zero account value, the lapse rate at zero account value applies, or the base rate if that is blank.

The charges a zero account value cannot cover are waived, and reported as the guarantee cost, or carried in a deficit. A deficit grows at its own rate, is repaid first from each premium net of its load, and comes off the cash value. When the last guarantee is lost, the deficit is paid from the account value, or the policies lapse. At maturity it is repaid from the maturity value.

With the premium pattern set to minimum, a record pays the minimum or specified premium of the longest-lasting premium-based guarantee still in force, and none once all have ended.

### 3.5 Policy loans

Only the loan balance at the valuation date is projected. It grows at the loan rate: the record's own, or the rate in the assumptions, a fixed rate or a point on the interest rate scenario. A standard loan's collateral is held inside the account value in its own account, credited at the collateral rate. At each monthiversary the collateral is moved up to the balance, as far as the rest of the account value holds it.

With lapse when the loan reaches its value switched on, a policy whose balance reaches its account value, before the surrender charge, leaves that month as a surrender. No secondary guarantee holds it. Each policy that leaves settles its balance against what it is paid, up to that amount. The rest is written off.

Each guarantee treats a loan in one of three ways: its test subtracts the balance from the shadow account or the premiums paid, the guarantee is lost for good once a loan is outstanding, or the test ignores the loan.

### 3.6 Dynamic lapse

With the adjustment switched on, the month's annual surrender rate is the rate for the policy year times a factor, held between 0 and 1, before it is made monthly. The factor is `1 + sensitivity × (market rate − credited rate)`, held between its floor and its cap.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of three: the present value of future benefits, expenses and commissions less premiums, at the discount rate, with no floor; the account value; the cash value. The account value and cash value reserves are labelled as not statutory reserves. | Projection items, not statutory reserves |
| US statutory, legacy | Model 585: the guaranteed fund rolled annually on the guaranteed charges and credits, with deaths at the end of the year, a solved guaranteed maturity premium, and a funding ratio of the account value over the guaranteed maturity fund, at most 1. The reserve is the prorated net level reserve less the prorated CRVM allowance, and not less than the Section 5B alternative minimum. Month-ends between anniversaries are interpolated on the month-end account value. For issues from 1 January 2000, unless the band gives another adoption date, a secondary guarantee adds Model 830 Section 7 with Actuarial Guideline 38 Method I. Each guarantee is valued on its own and the greatest is held, and the reserve is the greater of that and Model 585. A record with no guaranteed COI table, a guarantee test that includes loans, a shadow account design the guideline does not support, or Method II is left out and counted. | Unvetted |
| US statutory, VM-20 | With a secondary guarantee, the ULSG category: the net premium reserve is the greater, while the guarantee is in effect, of the reserve with no guarantee (Section 3.B.5.d) and the reserve for the guarantee (Section 3.B.5.c). Without one, All Other: Model 585 on VM-20's mortality table and rate. The floors are a month's COI on the net amount at risk and the cash surrender value. A group with a material secondary guarantee fails the deterministic exclusion test. The deterministic and stochastic reserves are calculated where the tests require them. | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. The amounts are for projection and analysis, not for a statutory filing.

The [US statutory](../us_statutory.md) and [EBS](../ebs.md) documents describe each basis.

## 5. A worked example

One record: 100 policies, male, issued at age 55 on 1 February 2021, each with a face of 100,000 on option A, an account value of 80,000 at the valuation date of 31 January 2026, and a monthly premium of 1,000 against an annual target premium of 6,000.

The in-force file is the position at the last moment of the valuation date, so each policy has completed five policy years. The first projected month, February 2026, is the first month of policy year 6, at attained age 60. It starts a guarantee period, so the renewal rate applies. The cash value at the valuation date takes the policy year 6 surrender charge.

| Assumption | Value |
|---|---|
| Renewal rate | 0.04, guaranteed one year at a time |
| COI rate | 6.00 per 1,000 a year at every age, annual divided by 12 |
| Discount rate for the net amount at risk | 0.0025 |
| Corridor | Guideline premium test: 1.30 at attained age 60 |
| Premium load | 0.05 of each premium |
| Policy fee | 10 per policy a month |
| Charge per 1,000 of face | 0.05 a month |
| Surrender charge, issue age 55 | 20 per 1,000 of face in policy year 6 |
| Surrender rate | 0.05 a year |
| Mortality | 2015 VBT, age nearest birthday, male: 0.00438 at issue age 55 in policy year 6 |
| Maintenance expense | 60 per policy per year, no inflation |
| Commission on premium | 0.50 up to target in policy year 1 and 0.05 after; 0.02 above target |
| Discount rate | 0.045 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

The monthly interest factor is `1.04^(1/12)`, which is 1.0032737398. To mid-month it is `1.04^(0.5/12)`, which is 1.0016355324.

| Step | Calculation | Result |
|---|---|---:|
| Cash value at the valuation date, in total | 100 × (80,000 − 20 × 100,000 / 1,000) | 7,800,000.00 <!-- check: opening_cash_value_total file=policy_summary --> |
| Premiums | 100 × 1,000 | 100,000.00 <!-- check: premiums month=1 --> |
| Premium load | 100 × 1,000 × 0.05 | 5,000.00 <!-- check: front_end_loads month=1 --> |
| Account value per policy after the premium | 80,000 + 1,000 − 50 | 80,950.00 |
| Policy fees | 100 × 10 | 1,000.00 <!-- check: policy_fees month=1 --> |
| Charges per 1,000 of face | 100 × 100,000 × 0.05 / 1,000 | 500.00 <!-- check: per_1000_charges month=1 --> |
| Death benefit per policy at the start of the month | 100,000, or 1.30 × 80,000 if greater | 104,000.00 <!-- check: death_benefit_per_policy_bom month=1 --> |
| Discount for the net amount at risk | 1.0025^(−1/12) | 0.9997919483 |
| Net amount at risk per policy | 104,000 × 0.9997919483 − 80,000 | 23,978.3626 <!-- check: net_amount_at_risk month=1 --> |
| COI per policy | 23,978.3626 × 6.00 / 12 / 1,000 | 11.9891813 |
| COI charges | 100 × 11.9891813 | 1,198.91813 <!-- check: coi_charges month=1 --> |
| Account value per policy after the charges | 80,950 − 10 − 5 − 11.9891813 | 80,923.0108187 |
| Account value per policy at mid-month | 80,923.0108187 × 1.0016355324 | 81,055.3630 |
| Death benefit per policy | 100,000, or 1.30 × 81,055.3630 if greater | 105,371.9719 <!-- check: death_benefit_per_policy month=1 --> |
| Monthly rate of death | 1 − (1 − 0.00438)^(1/12) | 0.0003657348 <!-- check: qx_monthly month=1 --> |
| Deaths | 100 × 0.0003657348 | 0.03657348 <!-- check: deaths month=1 --> |
| Monthly surrender rate | 1 − 0.95^(1/12) | 0.0042653188 <!-- check: wx_monthly month=1 --> |
| Surrenders | (100 − 0.03657348) × 0.0042653188 | 0.42637588 <!-- check: lapses month=1 --> |
| Death benefits | 0.03657348 × 105,371.9719 | 3,853.82 <!-- check: death_benefits month=1 --> |
| Surrender value per policy | 81,055.3630 − 20 × 100,000 / 1,000 | 79,055.3630 <!-- check: cash_value_per_policy_at_timing month=1 --> |
| Surrenders paid | 0.42637588 × 79,055.3630 | 33,707.30 <!-- check: surrenders month=1 --> |
| Surrender charges kept | 0.42637588 × 2,000 | 852.75 <!-- check: surrender_charges month=1 --> |
| Policies staying | 100 − 0.03657348 − 0.42637588 | 99.53705064 <!-- check: inforce_bom month=2 --> |
| Account value per policy at month-end | 80,923.0108187 × 1.0032737398 | 81,187.9317 |
| Account value in force at month-end | 99.53705064 × 81,187.9317 | 8,081,207.27 <!-- check: account_value_eom month=1 --> |
| Interest credited | 99.53705064 × 80,923.0108187 × 0.0032737398 + 0.46294936 × 80,923.0108187 × 0.0016355324 | 26,430.72 <!-- check: interest_credited month=1 --> |
| Maintenance expenses | 100 × 60 / 12 | 500.00 <!-- check: maintenance_expenses month=1 --> |
| Commissions | 100,000 × 0.05 | 5,000.00 <!-- check: commissions month=1 --> |
| Net cash flow | 100,000 − 3,853.82 − 33,707.30 − 500.00 − 5,000.00 | 56,938.88 <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.045^(−0.5 / 12) | 0.99816764 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | 56,938.88 × 0.99816764 | 56,834.55 <!-- check: pv_net_cash_flow month=1 --> |
| Cash value per policy at month-end | 81,187.9317 − 2,000 | 79,187.93 <!-- check: cash_value_per_policy_eom month=1 --> |

The corridor binds in both death benefit rows: 1.30 times the account value is above the face. The interest credited is a whole month on the policies that stay and half a month on the 0.46294936 policies that die or surrender. The premium of 1,000 is below the target premium still unpaid in the policy year, so all of it takes the up-to-target commission rate. The second month starts from 99.53705064 policies and an account value of 8,081,207.27 <!-- check: account_value_bom month=2 -->.

Each figure in this section that is one of the engine's outputs is compared with a fresh run of the example by the documentation tests.

## 6. What it does not do

- The death benefit is option A or option B. Option C is not available, and a record with it is refused.
- Premiums are the scheduled premium times a share of policies paying by policy year: an expected value, not a group of policies that stop paying. There is no single premium design.
- At the maturity age the policies left are paid their account value. Cover does not continue past maturity.
- The face changes only by partial withdrawals under option A. There are no face increases or decreases, and no changes of death benefit option.
- The account value has one credited rate. Premiums paid at different times do not carry separate rate guarantees.
- A partial withdrawal takes no surrender charge.
- Premiums are not tested against guideline premium or seven-pay limits, and no policy is classed as a modified endowment.
- Policy loans project only each policy's balance at the valuation date. There are no new loans, no repayments and no automatic premium loans, and interest is added to the balance.
- Rider premiums are paid on top of the scheduled premium. Accelerated critical illness is not available on universal life, and a waiver of premium has no disabled-lives state.
- Reduced paid-up is not available.
- Inputs are checked for form and range, not for plausibility.

## 7. How it was checked

An independent calculation recomputes the projection month by month from the in-force file, the assumptions and the published mortality tables. It shares no code with the model. For every policy it compares each monthly amount it recomputes, and the present value reserve at the valuation date and at each month-end. It covers:

- a base basis with select and ultimate COI rates, scalars by class, smoker status and sex, partial withdrawals, a share of policies paying, a premium stop age, options A and B, the guideline premium test corridor, account values that run out, maturity, commissions split at the target and a trail on account value;
- cash flow timing at the start and the end of the month, scheduled premiums by policy year, the current rate kept, a negative reserve, and lapse everything at the horizon;
- a stressed case with dynamic lapse, a rising rate scenario, no corridor, no discount for the net amount at risk and maturity at 95;
- the net amount at risk after the premium and charges, the charge on account value after the COI, the load split at target with a charge per premium, COI at a constant force, the net cash value trigger with a two-month grace period, the charge per 1,000 on the greater face, and a surrender charge graded monthly;
- an account value bonus, a monthly COI table with an addition, an addition that takes the rate below zero, guaranteed maximum charges (binding and not binding), and a table rating with a flat extra;
- seven records with standard loans, and crediting on the asset portfolio's earned rate over two years.

A second independent calculation covers secondary guarantees: a shadow account, a cumulative premium test to age 85 and a specified premium test. It runs them tested monthly and annually, on a rising rate scenario, with loans treated each of the three ways, with a deficit, with a shadow account that has a split load and a negative balance rate, and with COI floors, ratings and lapse everything at the horizon. It checks that the guarantee costs add up to the charges the account value did not cover.

Separate independent checks cover policy loans on universal life (on the cash value and the account value, participating loans, and the horizon), commission chargebacks split at the target, an accidental death rider, and the statements of a loan line on the account value reserve. Further checks recompute the Model 585 components of the legacy reserve on the shipped test records, Actuarial Guideline 38 Method I on synthetic guarantees at every month, and the VM-20 net premium reserve for universal life with and without a secondary guarantee. A VM-20 check on a shipped close checks the secondary guarantee group's excluded assets and exclusion test threshold, but not its reserve amounts.

No independent calculation covers these, among the features no check runs:

- a premium as a share of the face or account value, a premium multiple by policy year, and a premium bonus;
- deaths or surrenders spread evenly within the year, and a shock at an anniversary;
- partial withdrawals from a table, and the upfront commission on account value;
- a deficit and policy loans on the same policy;
- acquisition expenses per policy and per 1,000 of face, which apply only to new policies;
- reinsurance of this product;
- the VM-20 deterministic and stochastic reserves, and the EBS valuation of this product.

Last reviewed: 2026-11-23, 0.1.0.
