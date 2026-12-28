# Payout annuity

A payout annuity is bought by a single premium and pays a scheduled income, for a fixed period, for life, or both. The payments can start soon after issue or be deferred for years, and can depend on one life or two. A payout annuity has no account value, no cash value and no surrender. This document covers what is projected, the inputs, the month in order, the reserves available, and what is left out.

Amounts are in one currency. Rates are decimals: 0.02 is 2%.

## 1. What it covers

| Feature | Covered |
|---|---|
| Forms | Life; certain; certain and temporary; temporary. A life annuity can have a period certain. |
| Payment frequency | Annual, semiannual, quarterly or monthly |
| Annuity immediate and annuity due | The first payment one interval after issue, or at issue |
| Deferral | A first payment date, or a number of months from issue. A first payment years after issue is a deferred income annuity. |
| Death before the first payment | Nothing, or the premium returned with interest |
| Joint lives | A second life, a survivor share, and a reduction on any death (joint and survivor) or on the primary's death only (contingent annuitant) |
| Refunds | Cash refund or installment refund of the premium less the payments made |
| Cost-of-living increases | A fixed annual rate, compound or simple, at each anniversary of the first payment |
| Lump sums | Scheduled lump sums by policy month, guaranteed or paid only to a living annuitant; or a record that is one lump sum and nothing else |
| Contracts in force at the valuation date | Who is alive then; the payment being paid then in place of the original one; the payments and premiums paid to date |
| Rated ages | Years added to the primary annuitant's age, graded off to the true age between two ages |
| Expenses and commissions | Two lists of named items. An expense counts as acquisition or maintenance. Each item is charged per contract, on premium or on premiums paid to date, for the policy years given. Premium tax. Commission chargebacks on death. |
| Reinsurance | Coinsurance and modified coinsurance, by share of the contract |
| New business | From a sales plan, each contract issued on the first day of a projected month |

## 2. Inputs

### 2.1 The in-force file

One record per contract, or per group of identical contracts. The file is the position at the valuation date, after that day's transactions. The contract's terms are all in the record: the product page holds none.

| Field | Meaning |
|---|---|
| Issue date | Moved to the first of its month |
| Sex and issue age | Select the primary annuitant's rate in the mortality table |
| Plan code | Lets an assumption vary by plan |
| Policies per record | Contracts in the record. Blank: 1. |
| Premium | The single premium per contract. Blank: 0. |
| Annuity form | Life, certain, certain and temporary, or temporary. Blank: life. |
| Annuity payment | Per contract: the first payment, before any increase or survivor reduction. Blank: 0, and the annuity pays nothing. |
| Payment basis | Original, or current: the annuity payment is then the payment being paid at the valuation date, after increases and any survivor reduction. Blank: original. |
| Payment frequency | Blank: annual |
| Certain years and temporary years | The certain period, and the years of life-contingent payments that follow it, or that start with the first payment on the temporary form. Above 150 years, alone or together, is refused. |
| Payment timing | Immediate or due. Blank: immediate. |
| First payment date, or deferral months | Either one, not both. The date is read as the first of its month. Blank: the timing's default. |
| Joint life sex and issue age | A second life. Blank issue age: a single life. |
| Survivor share and reducing death | The share of the payment paid after the reducing death, 0 to 1, and which death reduces it. Blank: 1, and any death. |
| Annuitant status | Who is alive at the valuation date: both, the primary only, the secondary only, the one life, or no one. Blank: everyone. |
| Cost-of-living increase and its type | Blank: no increase; compound |
| Refund type | None, cash refund or installment refund. Blank: none. |
| Death before first payment and its interest | None, or return of premium at an annual rate. Blank: none. |
| Payments to date | Per contract, before the valuation date. Read only with a refund. Blank: rebuilt from the schedule. |
| Premiums paid to date | Per contract. Replaces the premium as the amount a refund or a return of premium is measured against. |
| Lump sums | Policy month and amount per contract, each guaranteed, or paid only to a living annuitant |
| Benefit type | Recurring payments, or one lump sum. Blank: recurring payments. |
| Rated years | Years added to the primary annuitant's age. Blank: 0. |
| Impairment basis and its two fields | Read only by the US statutory reserve |

The valuation date is the last day of a month. A valuation date on any other day is refused. The projection starts the day after it, and each projected month is a calendar month. Policy months and policy years count from the issue date as moved. A record dated after the valuation date is refused. New business comes only from a sales plan.

Some combinations are refused: a refund with certain years, a second life on a certain annuity, a nonzero survivor share or a reduction on the primary death only without a second life, lump sums on a joint annuity or with a refund or a return of premium, and a lump sum paid only to a living annuitant on a certain annuity. A refund under the current payment basis needs the payments to date.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly; the age at which a rated age starts to grade off, and the age at which it reaches the true age |
| Commissions | A list of commissions (3.4), each with its name, what it is charged on, a rate or a rate by policy year, From and To policy years, heaped or renewal, and whether it is charged back; chargebacks on death by policy year, on the upfront commissions or on all |
| Expenses | A list of expenses (3.4), each with its name, whether it counts as acquisition or maintenance, what it is charged on, a rate or a rate by policy year, inflation, and From and To policy years; premium tax; a scale on every expense |
| Reinsurance | The treaties |
| Valuation settings | The reserve method a projection holds (4); the legacy US statutory settings file |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code. Both lives are on the line's one mortality basis. The second life takes its own sex and issue age, with the record's plan, class, smoker status and cohort.

No input is required. A blank expense, commission or premium tax is zero. An expense item with no base is charged per contract, and a commission item with no base on premium. A blank inflation is none, a blank From policy year is issue, a blank To policy year is for life, and a blank expense scale is 1. A payout annuity has no face, so an item per 1,000 of face is refused. Lapse rates and chargebacks on lapse are refused. A trail commission on premium pays nothing, since no premium is due after issue. In mortality improvement, a blank yearly rate is 0, a blank base year is 2015, and a blank last year or number of years is no limit. A policy that the yearly rate's table has no row for is improved on the scale beside it. With both ages of the rated ages' grade-off blank, the full rating holds, also for a contract that their rules or tables give nothing. One age without the other stops the run.

## 3. The month, in order

Each contract is followed month by month from the day after the valuation date. Policy months are counted from the issue date, with policy month 0 the issue month.

| Conversion | Formula |
|---|---|
| Monthly rate of death, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate of death, spread evenly | `annual rate / (12 − months into the mortality age year × annual rate)`. The count resets at a new whole mortality age, which can fall within a policy year during grade-off. If one age lasts longer, the 12-month count repeats. |
| Discount factor at the cash flow timing of a projected month | `(1 + discount rate)^(−(projection month − 1 + cash flow timing) / 12)`, with projection month 1 the first |

The in-force record is the position at the valuation date. A payment due in a policy month that began on or before the valuation date has been paid. One due later, from the first projected month on, is projected.

Regular liability cash flows are paid and discounted at the cash flow timing. Cash flow timing is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Contracts in force in each state are those at the end of the month before. A payment or lump sum due this month falls due, to the contracts in force now. |
| Cash flow timing | Payments, lump sums, death benefits, the premium of a new sale, expenses and commissions are paid |
| During the month | Deaths, after the month's payment |
| End | The contracts move to their new states. A group whose last payment was this month expires. |

Contracts are in force in one of five states: both lives alive, the primary only, the secondary only, only guaranteed payments remain (the certain-only group), and no life alive in the installment refund period (the refund group). A single life contract's annuitant is the primary.

For one group of contracts, each month:

1. Mortality applies while a life-contingent payment or lump sum is still ahead, and in the deferral when the contract has a return of premium. Otherwise the rate of death is zero. On a certain annuity, mortality applies only before the first payment if the premium is returned on death.
2. A payment due this month is paid to the contracts in force at the start of the month. During the certain period, every contract receives the full payment. A refund group receives the scheduled payment or the amount still owed, whichever is less. Outside the certain period, a living survivor receives its share, including during an installment refund period. A contingent annuitant's primary keeps the full payment.
3. A guaranteed lump sum due this month is paid to every contract, the certain-only group included. A life-contingent one is paid to the contracts with a life alive.
4. The lives die independently. With monthly rates of death for the primary and the secondary:

   | From | To | Share of the contracts |
   |---|---|---|
   | Both alive | Primary only | `secondary rate × (1 − primary rate)` |
   | Both alive | Secondary only | `primary rate × (1 − secondary rate)` |
   | Both alive | No life | `primary rate × secondary rate` |
   | Primary only | No life | `primary rate` |
   | Secondary only | No life | `secondary rate` |

   A survivor state paid a survivor share of zero is not entered: the death ends the contract's life-contingent payments.
5. A death that ends the life-contingent payments does the first of these that applies:
   - before the first payment, with a return of premium: it is paid `premium × (1 + interest)^((policy month + cash flow timing) / 12)` and the contract ends;
   - with a certain payment or guaranteed lump sum still to come: the contract joins the certain-only group;
   - with an installment refund payment still to come: the contract joins the refund group (3.2);
   - with a cash refund: it is paid the premium less the payments made to date, this month's included, at least zero, and the contract ends;
   - otherwise the contract ends.
6. The single premium is received in the issue month only for a new sale, a contract issued from a sales plan. A contract in force at the valuation date has paid it.
7. Expenses and commissions are paid, item by item, on the contracts in force at the start of the month and on the month's premium (3.4). Chargebacks are taken on the deaths that end the life-contingent payments, those that move a contract to the certain-only or refund group included.
8. The certain-only group expires after the last payment of the certain period, or the last guaranteed lump sum if later. The refund group expires after the last refund payment. Every contract expires after the form's last payment or lump sum.
9. The net cash flow is premiums, less annuity payments and lump sums, death benefits, expenses, and commissions net of chargebacks. It is discounted from the cash flow timing at the discount rate.
10. With lapse everything at the horizon, the contracts still in force at the end of the last month leave then and are paid nothing.

### 3.1 The payment schedule

Payments are counted in whole policy months. The months between payments are 12, 6, 3 or 1 by frequency.

| Item | Rule |
|---|---|
| First payment, annuity immediate | One interval after issue |
| First payment, annuity due | The issue month |
| First payment, with a date or deferral months | The policy month of the date, moved to the first of its month, or the months given. The months before it are the deferral. |
| Later payments | Every interval after the first |
| Number of payments in a period of years | `years × 12 / months between payments` |

| Form | Payments |
|---|---|
| Life | While a life the payment depends on is alive. With certain years, the payments of the certain period are paid whoever has died. |
| Certain | The payments of the certain period, whoever has died. Mortality applies only before the first payment if the premium is returned on death. |
| Certain and temporary | The certain period, then the payments of the temporary years while a life lives |
| Temporary | The payments of the temporary years from the first payment, while a life lives |

| Cost-of-living increase | A payment, by its payment number from 0 at the first payment |
|---|---|
| Compound | `original payment × (1 + increase rate)^(anniversaries passed)` |
| Simple | `original payment × (1 + increase rate × anniversaries passed)` |

The anniversaries passed are the whole part of `payment number × months between payments / 12`. On the current payment basis, the original payment is `annuity payment / (survivor share × increase factor)`, with the increase factor of the last payment before the projection starts. The survivor share is that of the annuitant status, and 1 in the certain period. Lump sums take no increase.

### 3.2 Refunds

The premium a refund returns is the premiums paid to date when the record gives them, and the single premium otherwise. The payments made to date are the scheduled payments with their increases from the first payment. A record's payments to date replace those made before the valuation date.

An installment refund continues the full payment after the death that ends the life-contingent payments, until the payments made reach the premium. Its period is the smallest number of payments from the first whose total reaches the premium, the last of them only the remainder. It is no longer than the form pays. If the payments to date already reach the premium, the contract keeps its original payment form and is projected without a refund.

On a joint annuity with a refund and a reduced survivor payment, the payments made depend on when the first death was. Its contracts are followed by the month of the first death, each group with its own payments made and premium left to repay.

### 3.3 Rated ages

The rated years are added to the primary annuitant's age for the mortality table. The true age advances monthly from the issue age. With a grade-off, the rating falls in a straight line from the full rating at the start age to none at the end age, by true attained age. The age looked up is rounded down to a whole year, with no interpolation. The second life is not rated.

### 3.4 Expenses and commissions

Each item's amount in a month, in total:

| Charged on | Maintenance expense or commission | Acquisition expense |
|---|---|---|
| Per policy | `annual amount × contracts / 12` | `amount × contracts`, in the issue month |
| Premium | `share × the month's premiums` | The same, on premiums in policy year 1 |
| Premiums paid to date | `annual share × premiums paid to date per contract × contracts / 12` | The same, in policy year 1 |

The contracts are those in force at the start of the month, with the certain-only and refund groups for a maintenance expense per contract. The rate is the one for the policy year: a single rate, or a rate for each policy year from the item's From policy year, the last repeating. An item is charged from its From to its To policy year and not outside them. An acquisition item is charged in the issue month or in policy year 1, whatever its From and To. A contract issued before the projection start has no issue month in the projection, so it takes no acquisition expense per contract.

Premiums paid to date per contract are the record's, or rebuilt from the premium schedule since issue, plus each premium paid in the projection. Each amount is multiplied by the item's inflation index, `(1 + inflation rate)^(months since the start of the first projected month / 12)`, which is 1 in the first projected month. Each expense item is also multiplied by the expense scale. Premium tax is its share of the month's premiums, with no scale.

A commission is heaped in policy year 1 and renewal after, unless it is set to heaped or to renewal in every year. Heaped amounts are reported as upfront commissions and renewal amounts as trail commissions. A chargeback is the commission paid per contract since issue on the items charged back, the upfront commissions only or all, times the deaths, times their share for the policy year, 0 after the last year given. A commission set not to be charged back is paid but stays out of that base.

Each item has its own column, named from its name, in each contract's monthly detail and in the aggregate cash flows. The item columns add up to the expense and commission totals, except for premium tax.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | The present value of future annuity payments, lump sums, death benefits, expenses and commissions less premiums, at the discount rate, with no floor. The account value and cash value methods are refused: a payout annuity has neither. | Projection items, not statutory reserves |
| US statutory, legacy | The present value of the future guaranteed payments: certain payments at interest only, life-contingent payments at interest and valuation mortality, plus the refunds and any return of premium. Each annuitant state is valued by a monthly backward recursion. The rate is the Standard Valuation Law's payout rate for issues before 2018 and VM-V's non-jumbo rate from 2018, locked at the contract's rate year. Actuarial Guideline 9 tests which rate a contract takes. Guidelines 9-A and 9-C give impaired lives a constant extra rate of death. Guideline 9-B values a contract that fails the test. | Unvetted |
| US statutory, VM-20 | Not available: annuities are outside VM-20 | Not available |
| US statutory, VM-22 | Not available | Not available |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the contract's block, on the scenario-based approach or the standard approach. A payout annuity has no lapse rates for the lapse stresses to move. A risk margin is calculated. | Unvetted |
| IFRS 17 | The general model. The projected cash flows of the contract's cohort are measured at a current discount curve, with a risk adjustment and a contractual service margin. Unless the valuation chooses otherwise, coverage units are the annuity payment in force and there is no investment component. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. These calculations have not been vetted. Do not rely on them for valuation reporting.

In the US statutory reserve, a cash refund or a return of premium is paid at the end of the policy year of death. A return of premium earns interest to the middle of the month of death there, whatever the cash flow timing. In the projected cash flows it is paid in the month of death. If valuation mortality is generational, the improved annual rate uses the calendar year of each policy anniversary and is held until the next. A jumbo contract under VM-V and a joint annuity with a refund and a reduced survivor payment are refused. If no legacy reserve basis applies, the records are counted as not valued in Covered business. No amount is shown for a wholly unvalued block or entity.

The reserve a projection holds is the Reserve method on the product's Valuation settings: a method of the Projection row, or Legacy US statutory, the legacy reserve on the settings file named there. With no method, no reserve is calculated. With Legacy US statutory and no settings file, none is calculated either, and the run's information says so. A valuation reports on its own basis whatever the method. Only the ceded reserve of a coinsurance, modified coinsurance or funds withheld treaty reads the product's method in a valuation. A US statutory valuation takes the legacy reserve's settings file from the same row, and without one counts the product's contracts as not valued.

The [US statutory](../us_statutory.md), [EBS](../ebs.md) and [IFRS 17](../ifrs17.md) documents describe each basis.

## 5. A worked example

One record: 1,000 single life annuities, male, issued at age 70 on 15 March 2023, each paying 500 a month for life with 10 years certain and a compound cost-of-living increase of 0.02. The payments are an annuity immediate. The valuation date is 31 January 2026.

The issue date moves to 1 March 2023, policy month 0. The first payment fell due in April 2023, policy month 1. The policy months from March 2023 to January 2026 began on or before the valuation date, so their payments have been made. February 2026 is policy month 35 <!-- check: duration_months_at_start file=policy_summary -->, in policy year 3 <!-- check: policy_year month=1 -->, at attained age 72 <!-- check: attained_age month=1 -->. Its payment is number 34 from the first, and two anniversaries of the first payment have passed. All 1,000 annuitants are alive, and every contract is still in its certain period.

| Assumption | Value |
|---|---|
| Mortality | 2012 IAM period table with Scale G2 improvement from 2012, generational |
| Maintenance expense | 60 per contract per year, no inflation |
| Discount rate | 0.045 |
| Cash flow timing | 0.5 |
| Everything else | Blank |

| Step | Calculation | Result |
|---|---|---:|
| Table rate of death at age 72 | 2012 IAM period, male | 0.013675 <!-- check: qx_table month=1 --> |
| Improvement factor | (1 − 0.015)^(2026 − 2012), Scale G2 at age 72 | 0.8092956890 <!-- check: improvement_factor month=1 --> |
| Annual rate of death | 0.013675 × 0.8092956890 | 0.0110671185 <!-- check: qx_annual month=1 --> |
| Monthly rate of death | 1 − (1 − 0.0110671185)^(1/12) | 0.000926971 <!-- check: qx_monthly month=1 --> |
| Payment per contract | 500 × 1.02^2 | 520.20 <!-- check: payment_amount month=1 --> |
| Annuity payments, in total | 1,000 × 520.20 | 520,200.00 <!-- check: annuity_payments month=1 --> |
| Deaths | 1,000 × 0.000926971 | 0.926971 <!-- check: deaths month=1 --> |
| Maintenance expenses | 1,000 × 60 / 12 | 5,000.00 <!-- check: maintenance_expenses month=1 --> |
| Net cash flow | −520,200.00 − 5,000.00 | (525,200.00) <!-- check: net_cash_flow month=1 --> |
| Discount factor to mid-month | 1.045^(−0.5 / 12) | 0.9981676439 <!-- check: discount_factor_mid month=1 --> |
| Present value of the net cash flow | (525,200.00) × 0.9981676439 | (524,237.6466) <!-- check: pv_net_cash_flow month=1 --> |
| Annuitants alive at the start of month 2 | 1,000 − 0.926971 | 999.073029 <!-- check: inforce_bom month=2 --> |
| Certain-only group at the start of month 2 | The deaths of month 1 | 0.926971 <!-- check: certain_inforce_bom month=2 --> |
| Annuity payments in month 2, in total | (999.073029 + 0.926971) × 520.20 | 520,200.00 <!-- check: annuity_payments month=2 --> |

The deaths of month 1 are in the certain period, so those contracts keep their payment in month 2. In April 2026, the third anniversary of the first payment, each payment rises to 500 × 1.02^3.

The documentation tests compare the tagged figures in this section with a fresh run of the example.

## 6. What it does not do

- A contract covers two lives at most, and their deaths are independent. Both lives are on the line's one mortality basis, and the second life takes the record's class, smoker status and plan.
- There is no surrender, experience lapse or commutation of the payments, and no cash value. The optional horizon setting ends remaining contracts without payment, so payments due after the horizon are left out and the present value and reserve are understated. A horizon past the last payment avoids it.
- A payment is paid at the cash flow timing of the month it falls due in, not on its date.
- The cost-of-living increase is a fixed rate. An increase linked to an inflation index or a scenario is not projected.
- Lump sums are for a single life without a refund or a return of premium, and take no cost-of-living increase.
- A refund cannot be combined with a period certain on one record.
- A policy ID repeated in the in-force file is refused. With Allow repeated policy IDs switched on (In-force file, Benefit streams), each record is projected as a separate benefit stream, and records sharing an ID are not combined into one contract. Valuations and scoped runs refuse the switch: each stream needs its own ID there.
- An annuitization on a fixed deferred annuity or a fixed indexed annuity pays the account value out in the month it happens. The payout annuity that follows is not projected. A payout annuity is projected only as a payout annuity line of its own.
- Rated ages apply to the experience mortality of the primary annuitant only. The valuation mortality of the US statutory reserve is not rated.
- Reinsurance is coinsurance or modified coinsurance only, by share of the contract. Yearly renewable term reinsurance, and a retention or layer measured on a face, are refused.

## 7. How it was checked

An independent calculation recomputes every contract month by month from the in-force file, the assumptions and the published mortality tables. It shares no code with the model and compares every month of every contract over 50 years: the contracts in each state, deaths per life, payments, survivor and refund payments, death benefits, expiries, the present values, and a reserve recomputed directly from the payments. It covers 26 contracts on the 2012 IAM period table with Scale G2, at a cash flow timing of 0.5:

- the certain form paid monthly and annually, certain and temporary monthly and quarterly, life monthly, quarterly and annually, and temporary monthly;
- annuities immediate, and two life annuities due: one quarterly, and one joint, monthly, with a cash refund;
- joint lives with full and reduced survivor shares, a contingent annuitant, and contracts with only the secondary or no life alive at the valuation date;
- deferred income annuities with a return of premium, single and joint;
- compound and simple cost-of-living increases, and the current payment basis;
- cash and installment refunds, single and joint, including joint refunds with a reduced survivor payment and given payments to date.

The same calculation runs the 26 contracts again with everything lapsed at the horizon, and runs six more contracts with guaranteed and life-contingent lump sums.

A separate independent check recomputes the US statutory reserve on seven shipped contracts, including joint lives, a VM-V rate, impaired lives and lump sums. Guideline 9-B's methods are checked on fixed worked examples. The financial statements check rebuilds the statements of a payout annuity line, among other lines, including one on the US statutory reserve. The IFRS 17 check recomputes a payout annuity case from the raw inputs at three closes: the cohorts, the present values by component at the current and locked-in curves, the risk adjustment, the contractual service margin or loss, and its roll-forward and insurance revenue. The same case is tied by hand in a test. A test recomputes the EBS valuation of a standalone block of temporary life annuities on the standard approach by hand from the contract terms: the best estimate liability, risk margin, technical provisions and standalone deficit, at two closes, to a relative 1e-9.

The 50-year check does not cover the following cases. Other tests cover some of them.

| Outside the 50-year check | Separate coverage |
|---|---|
| Life with a period certain, and maintenance expense | The worked example |
| Annuity due on the certain, certain and temporary or temporary form | A schedule test for a quarterly certain annuity due |
| Standalone lump sums and deferrals in months | Monthly schedules in a settlement test |
| Rated ages, grade-off and deaths spread evenly within the year | Table ages after rating and grade-off, and the reset of evenly spread mortality at a new whole mortality age |
| Sales plans and premiums paid to date | A refund test checks the effect of changing premiums paid to date |
| Reinsurance | Modified coinsurance adjustments in three interest rate scenarios |
| Refund and cost-of-living reserves beyond the seven model comparisons | Cash refund, installment refund and cost-of-living arithmetic against published targets |
| Semiannual payments, commissions, chargebacks, premium tax and the EBS scenario-based approach | |

Last reviewed: 2026-12-25, 0.3.1.
