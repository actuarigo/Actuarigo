# Validation

This page says how the model is checked, what the checks cover, how closely they agree and what they leave out.

These calculations have not been vetted. Do not rely on them for valuation reporting. No actuary has signed off the US statutory, EBS or IFRS 17 methods as built. The results have not been reconciled to a filed valuation or to audited IFRS 17 results, and the IFRS 17 results are not IFRS 17 financial statements.

## What validation means here

A validated result here is one the project's own checks reproduce: the same amount from a separate calculation, a published example or an identity that must hold. On the cases tested, the checks show that the program calculates what its documents describe. They say nothing about cases not tested, and they do not show that a method is right for a contract, a regulation or a purpose. A passing check is not a review by an outside actuary, and it is not regulatory approval.

The checks run on made-up in-force records and assumptions, with the published tables shipped with the model.

## How the model is checked

| Kind of check | What it does | Passes when |
|---|---|---|
| Recalculation | Scripts in another language, sharing no code with the program, calculate results from the in-force records, assumptions, tables and scenarios. The regular set is the 50 scripts run before every release. | Every difference is within the script's tolerance |
| Published and formula cases | The program is compared with figures printed in papers, textbooks, product illustrations and regulatory guidance, and with cases small enough for a formula | The figures match to the digits printed or a set tolerance |
| Identities | Two runs that must agree whatever the assumptions: a feature at its off value and the feature left out, a record and the same record split in two, a run and its own later months restarted, a treaty that cedes nothing and no treaty | Both sides agree within a relative 1e-9, or 1e-7 in amount. A split record is allowed 2e-6 more in amount, a block built to make no profit 1e-6 per policy, and some amounts of a restarted run a relative 1e-9 of the face. |
| Frozen results | Runs of test models are compared with stored results. They cover every product, with the features those models turn on. | Byte for byte on Intel and AMD processors, within a relative 1e-12 on others |
| Totals | Rows and columns are added, and the same amount is compared across pages and files. This checks addition, not the amounts. | Amounts before rounding agree within half a cent. Displayed cents can add to one or two cents off a displayed total. |
| Reconciliation between releases | The outputs of every shipped test line are compared with those kept from the release before | Each difference is listed with its size. A difference does not stop a release. |
| Input and save checks | Browser tests change inputs on the app's pages, save, and read the file and the page back | The file holds what was entered, or the save is refused with a reason |

A failure of any kind but the reconciliation stops a release.

Two things are not checks, because their figures are the program's own. The worked example on each product page is run again, which shows that the page and the program agree. The download has an Excel workbook for each block of the starter model, the example model shipped with the program. It follows sample records month by month in live formulas, within 0.00001 of the program, and shows how a figure is reached.

## Coverage

- Yes: every member of the group is recalculated from the inputs alone, on the test cases.
- In part: some inputs are the program's own output, or only some cases are recalculated.
- Separately: only named cases, by scripts that are not in the regular set.
- No: there is no recalculation.

The program writes its summary files to six decimals and its detail files to ten. A difference of half the last digit is rounding. A relative difference is measured on the amount, or on 1 where the amount is smaller.

| Group | Recalculated | Agreement |
|---|---|---|
| Fixed deferred, fixed indexed and payout annuities | In part: a guaranteed lifetime income rider takes the program's account values, and crediting on the earned rate its asset results | To the precision of the output files. With the income rider, within 7.1e-7 relative |
| Term, whole life, preneed and endowment | In part: reversionary bonuses, extended term insurance and term premiums from a rate table take the program's decrements or policy counts | To the precision of the output files on preneed, endowment and term after its level period. Within 6.4e-7 relative on participating whole life. The level period of term passes at a tolerance of 1e-6 relative, and other whole life at $0.00002 plus 2e-10 relative |
| Universal life, with and without secondary guarantees, indexed universal life and interest-sensitive whole life | In part: indexed universal life credited on the earned rate takes the program's asset results | To the precision of the output files |
| Riders, policy loans, expenses, commissions, new business, sensitivities and reserve anchoring | In part: most take the program's policy counts | Within 5.9e-7 relative |
| Nonforfeiture and Model 805 minimum cash values (unvetted) | In part: preneed takes the program's death benefit and policy counts | To the precision of the output files |
| US statutory (unvetted): net premium reserves for life, and annuity reserves | In part: some indexed annuity designs only at opening | Within 2.7e-9 per 1,000 of face on life, 2.7e-11 relative on deferred and payout annuities, and 5.2e-6 relative on indexed annuities |
| US statutory (unvetted): legacy reserves of the universal life types | In part: the interest-sensitive and indexed types take the program's fund or account values | Within 1.6e-7 per 1,000 of face |
| US statutory (unvetted): VM-20 | In part: the deterministic and stochastic reserves on one policy over one year | Within 1.8e-7 per 1,000 of face on the net premium reserve, and within $0.000000001 on the one policy |
| Bermuda economic balance sheet (EBS, unvetted): standard approach best estimate | In part: term and whole life | Within 5.6e-12 relative |
| EBS (unvetted): scenario-based approach | Separately for the best estimate: one block at one close, on the program's liability cash flows. No for the lapse cost and the risk margin | $102.27 in a scenario of about $93 million, and $22.31 in the best estimate of about $94 million |
| IFRS 17 (unvetted): payout annuity, term, whole life and coinsured term, terminal dividends and dated coinsurance held | In part: commissions within acquisition costs use the program's policy counts | Within the script's tolerance of 1e-9 relative |
| IFRS 17 (unvetted): universal life, multi-year guaranteed annuity, participating whole life, other reinsurance held, and the cost of capital and supplied risk adjustments | Separately: selected measures | Whole life: 545 of 557 comparisons agree within half a cent. The 12 others compare with a measure, coverage units per death, that the program does not use. The rest agree within tolerances from 1e-10 relative to half a cent |
| IFRS 17 (unvetted): fixed indexed annuity, preneed, endowment, interest-sensitive whole life, indexed universal life | No | None |
| Analysis of change (unvetted) | No | None. One formula case, on a small EBS payout annuity block |
| Assets | In part: on the program's liability cash flows | To the precision of the output files. The credited earned rate within 1 basis point |
| Reinsurance and financial statements | In part: on the program's gross cash flows | Within 2.1e-6 relative on ceded amounts. The largest difference on statements is $0.000038 |
| Scenario generators | Yes | Within 1.7e-10 relative |

Frozen results, identities, and published or formula cases also cover the products. [What the independent checks do not cover](limitations.md#what-the-independent-checks-do-not-cover) rates each calculation on its own, with the same four words, and says what is left out.

## Headline results

- All 50 scripts of the regular set pass on 0.3.1.
- Most recalculated projections agree to the precision of the program's output files. The largest relative difference between a regular script and the program is 5.2e-6, on the US statutory monthly reserves of indexed annuities.
- The amounts in the income statements and balance sheets agree with those calculated from the program's cash flows. The largest difference in amount is $0.000038, over 880,615 values.
- The regular IFRS 17 check makes 597 comparisons, and the largest relative difference is 1.98e-13. Insurance revenue, read from a file with six decimals, is allowed half of the last decimal more.

## What has not been checked

- No result has been reconciled to another projection system, to a filed valuation, or to IFRS 17 results that an insurer has published or an auditor has reviewed.
- Most scenario-based and stochastic amounts have no recalculation. The EBS scenario-based best estimate is recalculated for one block at one close, on the program's liability cash flows. The EBS lapse cost is not recalculated, and the risk margin is checked only by formula on small cases.
- The VM-20 deterministic and stochastic reserves are recalculated on one policy over one year, not on a full close.
- The product recalculations run one, two or three named scenarios, not a stochastic set.
- The American Academy of Actuaries' interest rate generator (AIRG) is recalculated from its seed. Its distribution has not been compared with the regulator's workbook.
- For IFRS 17, nothing in this release recalculates fixed indexed annuities, preneed, endowments, interest-sensitive whole life or indexed universal life. No check follows a cohort's revenue over its whole coverage period.
- The browser tests check what a page saves and shows, not the amounts a run then gives. They may miss an input, and they exercise some only in part. The tests keep a list of the exceptions they allow.
- The Windows program is built from the same source as the others and has had little use.

## Limits of recalculation

- A separate calculation can show errors in arithmetic, timing, table selection, rate lookup or the order of operations. It shares the program's reading of each method. If both misread a regulation or a contract term in the same way, the comparison passes.
- A script that takes a column from the program cannot disagree with it on that column.
- A passing script has not checked every row. Three reserve scripts do not compare amounts once no contract is in force.
- The credited rate and the asset portfolio depend on each other, and the program repeats the calculation until the rate moves by less than 1 basis point. The check allows the same 1 basis point, so it cannot show a smaller error in the credited rate.
- Some published figures are as quoted in the project's own reviews, not read again from the original source. Some comparisons are skipped, because the published figures are not in the repository.
- A frozen result shows that a number has not moved, not that it was right. A frozen result or a reconciliation covers only what the shipped test models use, so a fault in a setting that none of them uses shows in neither.
- The [separate recalculations](../../check/replication/) follow the program on some conventions, and agree only with those. The notes in each folder list them.

The [notes on the check scripts](../../check/README.md) say what each script takes from the program and how to run the regular set.

## Open findings

The faults known and not fixed are under [Known open findings](limitations.md#known-open-findings). The [known issues](known_issues.md) page has the issues in this release, with a way around where there is one. It also has the wrong results that recalculation found and this release still gives, both under IFRS 17.

Last reviewed: 2026-12-25, 0.3.1.
