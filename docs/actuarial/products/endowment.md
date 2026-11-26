# Endowment

An endowment is traditional life cover for a term. It pays the face on death during the term, and a maturity benefit to the policies in force at its end. A money-back endowment also pays survival benefits at set anniversaries during the term, a pure endowment pays nothing on death, and a with-profits endowment adds dividends or reversionary bonuses. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.05 is 5%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Term | A number of years from issue, or to an attained age, whichever ends first. With neither, the term runs to age 121. |
| Premiums | Single premium, or level premiums (annual, semiannual, quarterly or monthly) for a number of years: the whole term or fewer |
| Premium amount | The amount on the in-force record, a share of the face by policy year, or a rate per 1,000 of face from a table with an annual policy fee. A multiple by policy year can change it. |
| Maturity benefit | A share of the face, paid to the policies in force at the end of the term |
| Survival benefits | A schedule of shares of the face, each paid at the end of a policy year before the end of the term (money-back) |
| Death benefit after a survival benefit | Stays the full face, or falls by the shares of face paid so far |
| Pure endowment | No death benefit. Deaths still leave. |
| Face changes | The face grows at the record's rate, compound or simple, monthly or at anniversaries, stopping at a policy year or a multiple of the face at issue. Or a face schedule by policy year. |
| Return of premium | On the record: in its return of premium years, the death benefit is the premiums paid with interest, less the survival benefits paid |
| Graded death benefit | On the record: a share of the face by policy year |
| Cash values | A share of the face by policy year, held for the year or interpolated between year-ends; the US standard nonforfeiture minimum; or the greatest or least of these |
| With profits | A dividend scale with the dividend options (paid-up additions, cash, accumulation, premium reduction), or reversionary bonuses (simple, compound or super compound) with interim and terminal bonuses. A terminal dividend or bonus. |
| Policy loans | The balance at the valuation date, grown at the loan rate and settled against what each policy is paid when it leaves. Survival benefits repay it. |
| Riders | Accidental death, term on the insured or a second life, a claim cost rider such as a waiver of premium, and accelerated critical illness |
| Lapses | By policy year, with a shock at an anniversary, before or after the premium in a premium month |
| Expenses and commissions | Acquisition, per policy, share of premium and premium tax; upfront and trail commissions on premium; chargebacks on death and lapse |
| Reinsurance | Coinsurance, modified coinsurance and yearly renewable term. Funds withheld is projected as modified coinsurance. |
| New business | From a sales plan, each policy issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per policy, or per group of identical policies. The file is the position at the valuation date, after that day's transactions.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | Select the rate in the mortality table |
| Plan code, class, smoker status, cohort | Let an assumption vary by them |
| Policies per record | Policies in the record |
| Face | Per policy, at the valuation date |
| Face growth | An annual rate. Blank: no growth. |
| Term in years, and term to age | The term ends at the earlier. Both blank: age 121. |
| Premium mode and premium-paying years | Single, or the payments a year and the years they are paid for |
| Premium | Per policy per payment. Single premium: the premium paid at issue. |
| Premium by policy year | Optional. The amount per payment in each policy year, the last repeating. |
| Premiums paid to date | Optional. Per policy, from issue to the valuation date. Blank: rebuilt from the premium and the payments due since issue. |
| Return of premium | Optional. Whether it applies, its years and its interest rate |
| Graded death benefit | Optional. Whether it applies, and the shares of the face by policy year |
| Dividend option, paid-up additions, dividend accumulations, premium credit | With profits only. Each policy's at the valuation date. A dividend option named on the Dividends page applies to every record, whatever the record gives. Only when the page names none does the record's option apply, and a blank record option is then paid-up additions. |
| Loan balance and loan rate | Optional. Per policy at the valuation date. Blank rate: the line's. |
| Riders and their amounts, second life | Optional. The riders the record attaches |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Product features | Face changes over time; return of premium and the graded death benefit, each set on the in-force record; the cash values; the survival benefits schedule, and whether the death benefit falls after one; the share of face paid at maturity; on death, the face or nothing |
| Premiums | Where the premium comes from: each record's amount, a share of the face by policy year, or a rate table per 1,000 with an annual policy fee; a multiple by policy year; premium tax |
| Dividends | The method (a dividend scale or reversionary bonuses) and its rates; the dividend option; the terminal dividend or bonus; what deaths, lapses and anniversaries are paid |
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly |
| Lapse | Rates by policy year or from a table, scale and addition; the share of a year's lapses in its first month; lapses within the year at a constant rate or spread evenly; lapses in a premium month before or after the premium |
| Loans | The loan rate; whether a policy whose loan reaches its cash value lapses; whether survival benefits repay the loan |
| Commissions | Upfront and trail, each a share of premium; chargebacks on lapse and on death, by policy year |
| Expenses | Acquisition per policy, per 1,000 of face and as a share of first-year premium; per policy per year and a share of each premium; inflation on the per-policy amounts |
| Riders | Each rider's terms |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code. A schedule by policy year repeats its last value, except the share of lapses in a year's first month, which is zero after its last year.

No input is required. A blank maturity share is 1, the full face. A blank survival benefits schedule is none. If the choice after a survival benefit is blank, the death benefit stays the full face. A blank lapse rate, expense or commission is zero. A blank cash value is zero, so a lapse is paid nothing. With the reduced death benefit, survival benefits adding up to more than the face are refused. A survival benefit in a policy year at or after the end of the term is refused.

## 3. The month, in order

The projection runs month by month from the day after the valuation date. Policy months are counted from the issue date.

| Conversion | Formula |
|---|---|
| Annual rate of death | `table rate × scale × improvement factor + addition`, held between 0 and 1 |
| Annual lapse rate | `rate for the policy year × scale + addition`, held between 0 and 1 |
| Monthly rate, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Monthly lapse rate with a share in the first month | First month of the policy year: `share × annual rate`. Each other month: `1 − ((1 − annual rate) / (1 − share × annual rate))^(1/11)`. |

The attained age is the issue age plus the policy year less 1. Generational improvement runs from the improvement's base year to the calendar year of the month.

Every cash flow in a month is paid at one point, the cash flow timing. It is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month. Each cash flow is discounted from that point at the discount rate.

| Point in the month | What happens |
|---|---|
| Start | Policies in force are those at the end of the month before. A premium due this month falls due. |
| Cash flow timing | Premiums are received. Deaths and lapses leave and are paid. Survival benefits and maturity benefits are paid. Expenses and commissions are paid. |
| End | The policies counted for a survival benefit or a maturity are those in force at the end of the month. The rest stay, with their month-end cash value. |

For one group of policies, each month:

1. A premium falls due at the start of each premium month within the premium-paying years: every 12, 6, 3 or 1 policy months from issue for annual, semiannual, quarterly or monthly. A single premium falls due only at issue. The policies in force at the start of the month pay it.
2. Deaths are the policies in force times the monthly rate of death. Lapses are the monthly lapse rate times the policies that did not die. In the last month of the term no policy lapses.
3. A death is paid the death benefit: the face at the start of the month, or nothing on a pure endowment. A graded death benefit or a return of premium replaces the face in its years.
4. A lapse is paid the cash value at the cash flow timing: `(1 − cash flow timing) × cash value at the start of the month + cash flow timing × cash value at the end of the month`. In a premium month the value at the start is the one just after the premium, which differs from the one before it only for the nonforfeiture minimum. With lapses before the premium, the policies lapsing in a premium month do not pay it and are paid the value before it.
5. If this month ends a policy year with a survival benefit, every policy still in force after the month's deaths and lapses is paid its share times the face at the start of the month. A survival benefit due on or before the valuation date is taken as paid.
6. If this month is the last of the term, every policy still in force after the month's deaths is paid the maturity share times the face at the start of the month, and leaves.
7. Expenses and commissions are calculated on the policies at the start of the month and on the month's premium:
    - maintenance: the annual amount per policy times the inflation index, divided by 12, times the policies in force. The index is 1 in the first projected month and grows monthly at the inflation rate;
    - premium expense and premium tax: their shares of the month's premium;
    - acquisition: per policy and per 1,000 of face in the issue month, and the share of premium on first-year premiums;
    - commissions: the upfront share of premium in policy year 1, and the trail share for the policy year in later years. The trail's first value is for policy year 2.
8. The net cash flow is premiums, less death benefits, lapse payments, survival benefits, maturity benefits, expenses and commissions. It is discounted from the cash flow timing at the discount rate.
9. With lapse everything at the horizon, the policies still in force at the end of the last month leave then. Each is paid its month-end cash value, discounted from the month-end.

Survival benefits and maturity benefits are reported as maturities, inside surrenders. A separate column holds the survival benefits alone.

### 3.1 The cash value

| Cash value | Per policy at the end of a policy month |
|---|---|
| Share of face, held for the year | `share for the policy year × face` |
| Share of face, interpolated | `(share at the last year-end + months into the policy year / 12 × (share at the next year-end − share at the last year-end)) × face`, with 0 at issue |
| Nonforfeiture minimum | The US standard nonforfeiture basis' minimum cash value, when the line names that basis |
| Greatest of, least of | Of the cash values listed |

The cash value is zero from the end of the term. At the end of a policy year with a survival benefit, the cash value is the schedule's share at that year-end, with the survival benefit just paid still in it. The nonforfeiture minimum values the death benefit and the maturity benefit. A record with survival benefits on a line with that basis is refused.

### 3.2 The death benefit

| Design | Death benefit per policy |
|---|---|
| Level | The face at the start of the month |
| Reduced after survival benefits | `face × (1 − shares of face paid as survival benefits so far)`, from the month after each |
| Graded | `face × the record's share for the policy year`, the full face after the graded years |
| Return of premium | In its years, the premiums paid accumulated at its interest rate to mid-month, less the survival benefits paid per policy, and at least zero. With a graded death benefit, the greater of the two. |
| Pure endowment | Nothing. A return of premium or a graded death benefit is refused. |

Face growth and a face schedule change the face before any of these.

### 3.3 With profits

The dividends of a with-profits endowment work as on whole life. A dividend is declared at each anniversary from the first dividend year, on the full face, and goes to the record's option. Reversionary bonuses attach to the face at each anniversary. On the reduced death benefit, the bonus base is the face less the survival benefits paid.

At maturity the policies maturing are paid, on top of the maturity benefit:

- their paid-up additions' face, or every bonus attached, the one declared at maturity included;
- their dividend accumulations at the cash flow timing;
- the terminal dividend, if it is chosen for maturity, or the terminal bonus, if it is paid on maturity;
- the dividend declared at maturity, in cash whatever the option, and every premium credit held, in cash.

Nothing follows maturity.

### 3.4 Policy loans

The balance on each policy grows at the loan rate. It is settled when the policy leaves: on death, lapse or maturity the payment is made net of the balance, up to what the policy is paid, and the rest is written off. A survival benefit repays the balance of the policies that stay, up to the benefit, and they are paid what is left, unless that is switched off. If the balance reaches the cash value, the policies that do not die lapse that month, unless that is switched off. No policy lapses for its loan in the last month of the term: it matures. No new loans are projected.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | One of two: the present value of future benefits, expenses and commissions less premiums, at the discount rate, with no floor; the cash value | Projection items, not statutory reserves |
| US statutory, legacy | The Commissioners' Reserve Valuation Method or net level, valued at each anniversary from issue, with the maturity benefit as a pure endowment at the end of the term. Month-ends interpolate between anniversaries plus the unearned net premium, or take the mean reserve with a deferred premium asset. Band options add a deficiency reserve, the 1985 endowment test, immediate payment of claims and a floor at the cash value. Paid-up additions and attached bonuses are valued on the base policy's basis. Applies to issues before 2020, and to issues of 2017 to 2019 unless the entity elects VM-20. | Unvetted |
| US statutory, VM-20 | The All Other category: the Commissioners' Reserve Valuation Method on the 2017 CSO loaded table, age nearest birthday, at the Standard Valuation Law rate, with no deficiency reserve. Reported as the mean reserve with a due and deferred premium asset, and held at least at the cost of insurance to the next paid-to date and at the cash surrender value. The deterministic and stochastic reserves are added where the exclusion tests require them. | Unvetted |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the policy's block, on the scenario-based approach or the standard approach. A block on the scenario-based approach also has a lapse cost. A risk margin is calculated. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. The amounts are for projection and analysis, not for a statutory filing. The US standard nonforfeiture basis, which can set the cash value, is unvetted in the same sense.

Neither US statutory basis values survival benefits or the death benefit reduced by them. A record with either is refused on both. The [US statutory](../us_statutory.md) and [EBS](../ebs.md) documents describe each basis.

## 5. A worked example

One record: 100 money-back endowment policies, male, issued at age 40 on 1 March 2021, each with a face of 10,000, a monthly premium of 45 payable for 20 years, and a term of 20 years. The valuation date is 31 January 2026.

The in-force file is the position at the last moment of the valuation date, so each policy has completed 59 policy months. The first projected month, February 2026, is policy month 60, the last month of policy year 5. Its end is the anniversary of the first survival benefit. The attained age is 40 + 5 − 1 = 44 <!-- check: attained_age month=1 -->.

| Assumption | Value |
|---|---|
| Survival benefits | 0.20 of the face at the ends of policy years 5, 10 and 15 |
| Maturity benefit | 0.40 of the face |
| Death benefit | The face, unchanged after a survival benefit |
| Cash values | Shares of the face at the ends of policy years 1 to 20, interpolated: 0, 0.04, 0.09, 0.15, 0.22, 0.05, 0.11, 0.18, 0.26, 0.35, 0.18, 0.26, 0.35, 0.45, 0.56, 0.39, 0.48, 0.58, 0.69, 0.80 |
| Lapse rate | 0.05 a year, at a constant rate |
| Mortality | 1980 CSO, age nearest birthday, no improvement. At attained age 44: 0.00419 <!-- check: qx_annual month=1 --> |
| Maintenance expense | 60 per policy per year, no inflation |
| Trail commission | 0.05 of premium |
| Discount rate | 0.04 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

| Step | Calculation | Result |
|---|---|---:|
| Cash value per policy at the valuation date | 10,000 × (0.15 + 11/12 × (0.22 − 0.15)) | 2,141.66667 |
| Cash value at the valuation date, in total | 100 × 2,141.66667 | 214,166.67 <!-- check: opening_cash_value_total file=policy_summary --> |
| Premiums | 100 × 45 | 4,500.00 <!-- check: premiums month=1 --> |
| Monthly rate of death | 1 − (1 − 0.00419)^(1/12) | 0.000349839013 |
| Deaths | 100 × 0.000349839013 | 0.0349839013 <!-- check: deaths month=1 --> |
| Monthly lapse rate | 1 − 0.95^(1/12) | 0.0042653188 <!-- check: wx_monthly month=1 --> |
| Lapses | (100 − 0.0349839013) × 0.0042653188 | 0.4263826603 <!-- check: lapses month=1 --> |
| Death benefit per policy | The face | 10,000.00 <!-- check: death_benefit_per_policy month=1 --> |
| Death benefits | 0.0349839013 × 10,000 | 349.8390 <!-- check: death_benefits month=1 --> |
| Cash value per policy at month-end | 10,000 × 0.22 | 2,200.00 <!-- check: cash_value_per_policy_eom month=1 --> |
| Lapse value per policy | 0.5 × 2,141.66667 + 0.5 × 2,200.00 | 2,170.8333 |
| Lapses paid | 0.4263826603 × 2,170.8333 | 925.6057 |
| Policies staying | 100 − 0.0349839013 − 0.4263826603 | 99.5386334385 <!-- check: inforce_bom month=2 --> |
| Survival benefits | 99.5386334385 × 0.20 × 10,000 | 199,077.2669 <!-- check: survival_benefits month=1 --> |
| Surrenders: lapses paid and survival benefits | 925.6057 + 199,077.2669 | 200,002.8726 <!-- check: surrenders month=1 --> |
| Maintenance expenses | 100 × 60 / 12 | 500.00 <!-- check: maintenance_expenses month=1 --> |
| Commissions | 4,500 × 0.05 | 225.00 <!-- check: commissions month=1 --> |
| Net cash flow | 4,500.00 − 349.8390 − 200,002.8726 − 500.00 − 225.00 | (196,577.7116) <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.04^(−0.5 / 12) | 0.99836714 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | (196,577.7116) × 0.99836714 | (196,256.73) <!-- check: pv_net_cash_flow month=1 --> |
| Cash value in force at month-end | 99.5386334385 × 2,200.00 | 218,984.99 <!-- check: cash_value_inforce_eom month=1 --> |

The month-end cash value is the year 5 share of 0.22, with the survival benefit just paid still in it. Through policy year 6 it moves toward the year 6 share of 0.05: at the end of March 2026 it is 10,000 × (0.22 + 1/12 × (0.05 − 0.22)), which is 2,058.3333 <!-- check: cash_value_per_policy_eom month=2 --> per policy. The next survival benefit is at the end of policy year 10, and the maturity benefit of 4,000 per policy at the end of policy year 20.

Each figure in this section that is one of the engine's outputs is compared with a fresh run of the example by the documentation tests.

## 6. What it does not do

- There is no reduced paid-up and no extended term. A lapse is paid the cash value.
- Survival benefits are a schedule of shares of the face, paid at policy anniversaries before the end of the term. They are not paid monthly or as an income.
- The share of the face paid at maturity is an input. It is not worked out from the survival benefits already paid.
- At the end of a policy year with a survival benefit, the cash value is the schedule's share for that year-end, before the survival benefit is taken off.
- A record with survival benefits cannot be on a line with a nonforfeiture basis.
- Neither US statutory basis values survival benefits or the death benefit reduced by them.
- There is no cover after the term.
- Dividends come from a dividend scale, and bonuses from bonus rates, given as inputs. They are not calculated from experience, and the contribution method is not available.
- Dividends and bonuses are declared at policy anniversaries, never at a calendar year end. There is no one-year term dividend option.
- Coinsurance and modified coinsurance are refused on a line that pays dividends from a scale or bonuses in cash. Yearly renewable term is allowed.
- Policy loans are the balances at the valuation date. There are no new loans, no repayments other than from survival benefits, no automatic premium loans and no direct recognition.
- Accelerated critical illness is not available on a with-profits line.
- Premiums are not tested against tax limits, and no policy is classed as a modified endowment.
- Inputs are checked for form and range, not for plausibility.

## 7. How it was checked

An independent calculation recomputes the projection month by month from the in-force file, the assumptions and the published mortality tables. It shares no code with the projection and compares every month of every record: decrements, premiums, death benefits, cash values, lapse payments, survival benefits, maturities, expenses, commissions, and the projection reserve at the valuation date and at every month-end. Its eight records are 20-year level pay, 15-pay 20-year, single premium 10-year, an endowment to age 65, and money-back plans with a lapse shock in the year after each survival benefit. It runs them:

- on the shipped basis at cash flow timings of 0.5, 0 and 1;
- with the death benefit reduced by the survival benefits paid, at a timing of 0.25;
- as pure endowments with no cash values, at a timing of 0.75;
- with lapse everything at the horizon, over 10 years;
- with policy loans: opening balances, an overloaned record, survival benefits repaying the balance, and netting and write-off at each exit;
- as with-profits endowments on a dividend scale, with paid-up additions, accumulations, premium credits and terminal dividends paid at maturity, and again with premium credits held to the next anniversary.

A separate independent check covers reversionary bonuses on a with-profits endowment and a money-back plan: the bonus declared at each anniversary, its cash value, the interim and terminal bonuses, and maturity. A further check recomputes the policy loans of an endowment line. Independent checks of the US statutory reserves recompute the legacy reserve and the VM-20 net premium reserve on the test endowment records without survival benefits. A check of the financial statements includes a with-profits endowment line.

No independent calculation covers these, among the features no check runs:

- face growth, a face schedule, return of premium and graded death benefits on an endowment;
- the premium as a share of face or from a rate table;
- deaths or lapses spread evenly within the year, and lapses before the premium;
- the nonforfeiture minimum as an endowment's cash value;
- riders on an endowment;
- reinsurance of an endowment line;
- the VM-20 deterministic and stochastic reserves, and the EBS valuation, of this product.

Last reviewed: 2026-11-23, 0.1.0.
