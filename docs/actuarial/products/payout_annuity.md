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
| Expenses and commissions | Per contract, share of premium, premium tax, acquisition; commission on premium; commission chargebacks on death |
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
| Certain years and temporary years | The certain period, and the years of life-contingent payments that follow it, or that start with the first payment on the temporary form |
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

Some combinations are refused: a refund with certain years, a second life on a certain annuity, a survivor share or reducing death without a second life, and lump sums on a joint annuity or with a refund or a return of premium. A refund under the current payment basis needs the payments to date.

### 2.2 Assumptions

| Group on the product page | Inputs |
|---|---|
| Mortality | Table, scale, addition, improvement; deaths within the year at a constant rate or spread evenly; the age at which a rated age starts to grade off, and the age at which it reaches the true age |
| Commissions | Upfront in policy year 1 and trail by policy year from year 2, as shares of premium; chargebacks on death by policy year, on the upfront commission or on all |
| Expenses | Acquisition per contract, per 1,000 of face and as a share of first-year premium; per contract per year; share of each premium; premium tax; inflation on the per-contract amounts |
| Reinsurance | The treaties |
| Modeling | Discount rate; lapse everything at the horizon |

An input is a single value, a column of the in-force file, a table, or a value that varies by a column such as plan code. Both lives are on the line's one mortality basis. The second life takes its own sex and issue age, with the record's plan, class, smoker status and cohort.

No input is required. A blank expense, commission or premium tax is zero. A payout annuity has no face, so the acquisition expense per 1,000 of face is zero. Lapse rates and chargebacks on lapse are refused. A trail commission on premium pays nothing, since no premium is due after issue.

## 3. The month, in order

Each contract is followed month by month from the day after the valuation date. Policy months are counted from the issue date, with policy month 0 the issue month.

| Conversion | Formula |
|---|---|
| Monthly rate of death, at a constant rate | `1 − (1 − annual rate)^(1/12)` |
| Monthly rate of death, spread evenly | `annual rate / (12 − months into the policy year × annual rate)`, with 0 months into the policy year in its first month |
| Discount factor at the cash flow timing of a projected month | `(1 + discount rate)^(−(projection month − 1 + cash flow timing) / 12)`, with projection month 1 the first |

The in-force record is the position at the valuation date. A payment due in a policy month that began on or before the valuation date has been paid. One due later, from the first projected month on, is projected.

Every cash flow in a month is paid at one point, the cash flow timing. It is a fraction of the month, set once for the projection. The default is 0.5, the middle of the month.

| Point in the month | What happens |
|---|---|
| Start | Contracts in force in each state are those at the end of the month before. A payment or lump sum due this month falls due, to the contracts in force now. |
| Cash flow timing | Payments, lump sums, death benefits, the premium of a new sale, expenses and commissions are paid |
| During the month | Deaths, after the month's payment |
| End | The contracts move to their new states. A group whose last payment was this month expires. |

Contracts are in force in one of five states: both lives alive, the primary only, the secondary only, no life alive in the certain period (the certain-only group), and no life alive in the installment refund period (the refund group). A single life contract's annuitant is the primary.

For one group of contracts, each month:

1. Mortality applies while a life-contingent payment or lump sum is still ahead, and in the deferral when the contract has a return of premium. Elsewhere the rate of death is zero: a certain annuity has no deaths.
2. A payment due this month is paid to the contracts in force at the start of the month. In the certain period and the installment refund period, every contract is paid the full payment, the certain-only and refund groups included. Otherwise a contract is paid the full payment while both lives live, and the survivor share of it with one life left. A contingent annuitant's primary keeps the full payment.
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
7. Expenses and commissions are paid:
   - maintenance per contract: the annual amount, divided by 12, times the inflation index, times the contracts in force, the certain-only and refund groups included. The index is 1 in the first projected month and grows monthly at the inflation rate;
   - premium expense and premium tax: their shares of the month's premium;
   - acquisition, for a new sale in its issue month: the per-contract amount, inflated, and the share of premium;
   - commissions: the upfront share of the month's premium in policy year 1, and the trail share of it after;
   - chargebacks: the commission paid per contract since issue, times the deaths that end the life-contingent payments, times the rate for the policy year. These deaths include those that move a contract to the certain-only or refund group.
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
| Certain | The payments of the certain period, whoever has died. No mortality. |
| Certain and temporary | The certain period, then the payments of the temporary years while a life lives |
| Temporary | The payments of the temporary years from the first payment, while a life lives |

| Cost-of-living increase | A payment, by its payment number from 0 at the first payment |
|---|---|
| Compound | `original payment × (1 + increase rate)^(anniversaries passed)` |
| Simple | `original payment × (1 + increase rate × anniversaries passed)` |

The anniversaries passed are the whole part of `payment number × months between payments / 12`. On the current payment basis, the original payment is `annuity payment / (survivor share × increase factor)`, with the increase factor of the last payment before the projection starts. The survivor share is that of the annuitant status, and 1 in the certain period. Lump sums take no increase.

### 3.2 Refunds

The premium a refund returns is the premiums paid to date when the record gives them, and the single premium otherwise. The payments made to date are the scheduled payments with their increases from the first payment. A record's payments to date replace those made before the valuation date.

An installment refund continues the full payment after the death that ends the life-contingent payments, until the payments made reach the premium. Its period is the smallest number of payments from the first whose total reaches the premium, the last of them only the remainder. It is no longer than the form pays. If the payments to date already reach the premium, the contract has no refund left and is projected as a life annuity.

On a joint annuity with a refund and a reduced survivor payment, the payments made depend on when the first death was. Its contracts are followed by the month of the first death, each group with its own payments made and premium left to repay.

### 3.3 Rated ages

The rated years are added to the primary annuitant's age for the mortality table. The true age advances monthly from the issue age. With a grade-off, the rating falls in a straight line from the full rating at the start age to none at the end age, by true attained age. The age looked up is rounded down to a whole year, with no interpolation. The second life is not rated.

## 4. Reserves and valuation

| Basis | Method | Status |
|---|---|---|
| Projection | The present value of future annuity payments, lump sums, death benefits, expenses and commissions less premiums, at the discount rate, with no floor. The account value and cash value methods are refused: a payout annuity has neither. | Projection items, not statutory reserves |
| US statutory, legacy | The present value of the future guaranteed payments: certain payments at interest only, life-contingent payments at interest and valuation mortality, plus the refunds and any return of premium. Each annuitant state is valued by a monthly backward recursion. The rate is the Standard Valuation Law's payout rate for issues before 2018 and VM-V's non-jumbo rate from 2018, locked at the contract's rate year. Actuarial Guideline 9 tests which rate a contract takes. Guidelines 9-A and 9-C give impaired lives a constant extra rate of death. Guideline 9-B values a contract that fails the test. | Unvetted |
| US statutory, VM-20 | Not available: annuities are outside VM-20 | Not available |
| US statutory, VM-22 | Not available | Not available |
| Bermuda EBS | The projected cash flows enter the best estimate liability of the contract's block, on the scenario-based approach or the standard approach. A payout annuity has no lapse rates for the lapse stresses to move. A risk margin is calculated. | Unvetted |

Unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. The amounts are for projection and analysis, not for a statutory filing.

In the US statutory reserve, refunds and the return of premium are paid at the end of the policy year of death. In the projected cash flows they are paid in the month of death. A jumbo contract under VM-V and a joint annuity with a refund and a reduced survivor payment are refused. The [US statutory](../us_statutory.md) and [EBS](../ebs.md) documents describe each basis.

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

Each figure in this section that is one of the engine's outputs is compared with a fresh run of the example by the documentation tests.

## 6. What it does not do

- A contract covers two lives at most, and their deaths are independent. Both lives are on the line's one mortality basis, and the second life takes the record's class, smoker status and plan.
- There is no surrender, lapse or commutation of the payments, and no cash value.
- A payment is paid at the cash flow timing of the month it falls due in, not on its date.
- The cost-of-living increase is a fixed rate. An increase linked to an inflation index or a scenario is not projected.
- Lump sums are for a single life without a refund or a return of premium, and take no cost-of-living increase.
- A refund cannot be combined with a period certain on one record.
- A policy ID repeated in the in-force file is refused. With Allow repeated policy IDs switched on (In-force file, Benefit streams), each record is projected as a separate benefit stream, and records sharing an ID are not combined into one contract. Valuations and scoped runs refuse the switch: each stream needs its own ID there.
- An annuitization on a fixed deferred annuity or a fixed indexed annuity pays the account value out in the month it happens. The payout annuity that follows is not projected. A payout annuity is projected only as a payout annuity line of its own.
- Rated ages apply to the experience mortality of the primary annuitant only. The valuation mortality of the US statutory reserve is not rated.
- Reinsurance is coinsurance or modified coinsurance only. Yearly renewable term reinsurance is refused.

## 7. How it was checked

An independent calculation recomputes every contract month by month from the in-force file, the assumptions and the published mortality tables. It shares no code with the model and compares every month of every contract over 50 years: the contracts in each state, deaths per life, payments, survivor and refund payments, death benefits, expiries, the present values, and a reserve recomputed directly from the payments. It covers 26 contracts on the 2012 IAM period table with Scale G2, at a cash flow timing of 0.5:

- the certain form paid monthly and annually, certain and temporary monthly and quarterly, life monthly, quarterly and annually, and temporary monthly;
- annuities immediate, and two life annuities due: one quarterly, and one joint, monthly, with a cash refund;
- joint lives with full and reduced survivor shares, a contingent annuitant, and contracts with only the secondary or no life alive at the valuation date;
- deferred income annuities with a return of premium, single and joint;
- compound and simple cost-of-living increases, and the current payment basis;
- cash and installment refunds, single and joint, including joint refunds with a reduced survivor payment and given payments to date.

The same calculation runs the 26 contracts again with everything lapsed at the horizon, and runs six more contracts with guaranteed and life-contingent lump sums.

A separate independent check recomputes the US statutory reserve on seven shipped contracts, including joint lives, a VM-V rate, impaired lives and lump sums. Guideline 9-B's methods are checked on fixed worked examples. The financial statements check rebuilds the statements of a payout annuity line, among other lines, including one on the US statutory reserve. A test recomputes the EBS valuation of a standalone block of temporary life annuities on the standard approach by hand from the contract terms: the best estimate liability, risk margin, technical provisions and standalone deficit, at two closes, to a relative 1e-9.

No independent calculation covers these, among the features no check runs:

- a life annuity with a period certain;
- semiannual payments;
- an annuity due on the certain, certain and temporary or temporary form;
- a record that is one lump sum, and a deferral given in months;
- rated ages and their grade-off;
- deaths spread evenly within the year;
- expenses, commissions, chargebacks and premium tax: the checked contracts have none;
- new business from a sales plan, and premiums paid to date;
- reinsurance on a payout annuity line;
- the US statutory reserve of any refund or cost-of-living design beyond the seven checked contracts. The month-by-month check covers these designs in the projection, not in the US statutory reserve;
- the EBS valuation on the scenario-based approach.

Last reviewed: 2026-11-23, 0.1.0.
