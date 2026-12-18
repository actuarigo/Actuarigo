# Validation

The checks cover selected projections, reserves, assets, statements and valuations. Their scope varies by case.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

These calculations have not been vetted. Do not rely on them for valuation reporting. No actuary has signed off the US statutory, EBS or IFRS 17 methods as built, and they have not been reconciled to a filed valuation or to audited IFRS 17 results. The IFRS 17 results are not IFRS 17 financial statements.

## How the model is checked

Independent recomputations, closed-form tests and consistency tests all run on test cases kept with the model's source: in-force records and assumptions made up for testing, with the published tables the model ships.

An independent recomputation is a separate calculation of the same results. It is written in another language from the engine, shares no code with it, and starts from the raw inputs: the in-force records, the assumption files, the tables and the scenarios. The same inputs are run through Actuarigo. Projection cash flows are compared by month. Other checks compare opening or annual amounts or rates from published tables. A check fails when any difference is above its tolerance, and the command that runs every recomputation then fails too. Some recomputations take part of their input from the engine's own output.

A closed-form test is a case small enough to compute from a formula. The expected value is typed into the test, and the engine's result must match it. Examples are a whole life annuity due and insurance on the SOA Standard Ultimate Life Table at 5%, the call spreads and solved rates of an indexed renewal under Black-Scholes, analytic indexed annuity reserves, the first month of each layered reinsurance structure, and asset class benchmarks.

A consistency test checks an identity that must hold whatever the assumptions are, or an output that must not change. Consistency and closed-form tests run in the model's test suite before every merge.

| Test | What must hold |
|---|---|
| Frozen results | A set of runs covering every product and every feature gives the frozen results unless a change is meant to move them: byte for byte on amd64 machines, within a relative 1e-12 elsewhere |
| Feature off | A feature at its off value projects exactly as the feature left out |
| Scaling | Doubling the money inputs doubles the tested liability and statement amounts. Ten times the policy count gives ten times the tested totals and policy counts. Per-policy amounts and record counts are unchanged. The asset portfolio is not scaled. |
| Splitting | A record split in two changes no total; grouped records give the totals of the same records projected one by one |
| Horizon | Monthly cash flow totals match for the shared months in columns that do not depend on the horizon |
| Order | The in-force file reversed gives the same totals |
| Roll-forward | Records rolled forward one month from the run's own output project as the first run's later months |
| Issue day | A contract issued on any day of a month projects as one issued on the 1st of that month |
| GLWB utilization | Contracts not yet withdrawing on the fixed and fixed indexed annuity rider test lines, at a utilization of 40%, equal 40% of the contracts withdrawing from the start plus 60% never withdrawing; and one fixed indexed annuity policy, half of it withdrawing from policy year 11, equals the two half policies it stands for |
| Zero reinsurance | A treaty that cedes nothing gives the results of no treaty |
| Closed block | With no expenses, commissions or allowances, the earned rate equal to the discount rate, a present value reserve, and coinsurance and modco of 40% each, pre-tax income is 0 in every month, with policy loans and without; under 100% coinsurance the ceding company's pre-tax income is 0 too. Participating lines are left out. |

A relation that fails is held as a known finding until it is fixed. Held today: an interest-sensitive whole life contract with a policy loan, rolled forward a month, has a cost of insurance at month 12 that differs by 1.8 × 10⁻⁶ on a charge of about 704 for the month, in total for the record.

## Releases and builds

A release is made from a commit that passes the release gate. The gate runs these steps in order and stops at the first failure:

1. The full test suite, with the browser tests.
2. Every shipped test line, with every independent recomputation. A recomputation that fails fails the gate.
3. The performance checks.
4. The check of the starter model.
5. The packages, whose programs must carry the release's build stamp.

Given the outputs kept by the last release's gate, the gate lists the files that differ and reports the largest relative difference across comparable numeric CSV cells. A difference does not fail the gate. The gate writes a report of every step.

The comparison counts the build's own marks apart from the results. A run's record of the build that made it and of its start and finish times, the first line of each run's log and the build named in each statements workbook differ between any two builds. They are counted on lines of their own and not as differences, so no differences means the results are the same.

Every run records the build that made it, as its version and the commit it was built from, marked when the build had local changes, and when the run started and finished. The record keeps the build and both times. The log starts with the build and the start time. The Outputs page and the run panel show it as "Run with Actuarigo (version) (commit) on (date and time).". A valuation's Results shows it in the line under its title, and Help › About Actuarigo shows the build of the program running. A statements workbook's note names the build that made it.

## What "independent" means here, and its limit

The recomputations are written from the same reading of each method as the engine. They catch arithmetic errors, timing errors, a wrong table or rate looked up, and a step taken in the wrong order. They do not catch a reading of a rule that is wrong in both. If the engine and its check both read a regulation or a contract term the same wrong way, both agree and the check passes.

A recomputation that takes a column from the engine cannot disagree with the engine on that column.

Some results are compared with figures printed outside the project. Independent recomputations compare a paper's dividend interest adjustments, from its printed reserve and scale inputs, and a paper's surrender values with the extended term periods they buy on the 1941 CSO at 2.5%.

Closed-form tests compare the engine with examples from published illustrations, product brochures, papers, textbooks and regulatory guidance:

- deferred and indexed annuity crediting, free withdrawals, the nonforfeiture minimum and a market value adjustment
- a GLWB rider's benefit base, payments and fee
- post-level term premiums, jump ratios and shock lapse rates
- a universal life secondary guarantee's premium accumulation
- participating dividends, paid-up additions and reversionary bonuses
- net premium and CRVM reserves, a segmented term reserve and a VM-V payout annuity
- VM-20 mortality grading
- a bond price and a default cost
- rates of the shipped tables

Some of these figures are as quoted in the project's own reviews, not read again from the original source. Some comparisons are skipped because the published figures are not yet in the repository.

A passing check is evidence from within the project. It is not a review by an outside actuary, and it is not regulatory approval.

## Coverage, by area

"Yes" means the results named are recomputed from the raw inputs. "In part" means part of the input is taken from the engine's output, or only some cases are recomputed. "Yes, limited" means the recomputation covers only the cases named. "No" means no independent recomputation of the amounts exists.

### Projections

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Fixed deferred annuity | Yes | Every test contract, single and flexible premium; a guarantee period with a market value adjustment, dynamic lapse, annuitization, a policy fee and a free withdrawal on rising rates; a minimum cash value above the account value; cash flows at the start and end of the month; the lapse at the horizon | Crediting on the earned rate, recomputed in part from the engine's asset output; the account value running out on a contract without a lifetime income rider; maturity at an age; a shock lapse at an anniversary; deaths or surrenders spread evenly within the year; premium tax and premium expense |
| Fixed indexed annuity | Yes | Every test contract without a rider, single and flexible premium; cap, participation, spread, trigger, fixed, specified and monthly sum strategies; a falling index; negative floors with credit multipliers; the lapse at the horizon | The present value reserve of the contracts with a GLWB rider; dynamic lapse on several fixed strategies; maturity at an age; a shock lapse at an anniversary; deaths or surrenders spread evenly within the year; premium tax, premium expense and chargebacks; the Model 805 options; reinsurance; a monthly average term part-way through at the valuation date |
| GLWB rider, on fixed and fixed indexed annuities | In part | The benefit base, roll-up, ratchet, utilization, fee, excess withdrawals, moneyness, exhaustion and the company's payments after it; the income features (bonus, roll-up on the credited rate, income increase, start conditions) | The account value of each pool, the premium, the mortality and the surrender rate before the rider are the engine's; the present value reserve of a contract with the rider |
| Payout annuity | Yes | Every test contract: the payment schedule, certain period, cost of living increases, refunds, joint lives in all five states, deferred payout, lump sums; the lapse at the horizon | A life annuity with a period certain; semiannual payments; an annuity due on the certain, certain and temporary or temporary form; rated ages; deaths spread evenly within the year; expenses, commissions and premium tax; new business; reinsurance |
| Term | Yes | Every level term test record, decreasing face, cash values on the nonforfeiture basis; post-level term (the jump, the shock lapse, each deterioration method, annual renewable rates); return of premium term | The rate-table check uses rates that step by policy year and takes the model's policy counts; extended term; grading of the death benefit; face schedules; a share of the year's lapses in its first month; deaths or lapses spread evenly within the year; policy-year premium schedules other than the tested rate table; segmented Model 830 in the monthly projection check |
| Whole life | Yes | Every non-participating test record and its cash values; participating dividends, the four options, paid-up additions, accumulations, premium credits, terminal dividends; modified premiums | Reversionary bonuses take the decrements and base flows of a non-participating run of the engine; extended term; riders other than accelerated critical illness; premiums from a rate table or a share of the face; deaths or lapses spread evenly within the year; policy loans on a participating policy |
| Extended term insurance | In part | The period bought, the death benefit on the face pattern, deaths, surrenders and expiries | The death benefit per policy and the policy count are the engine's |
| Preneed | Yes | Every test record: growing face, grading, return of premium, the limited death benefit, modified premiums, a mortality table chosen by a record's own column, the lapse at the horizon | Face patterns other than compound monthly growth; deaths or lapses spread evenly within the year; a shock lapse at an anniversary; accidental deaths paid the full face; premiums from a share of the face or rates per 1,000; maturity at an age |
| Endowment | Yes | Every test record: level, limited and single pay, money-back, reduced death benefit, pure endowment, participating; policy loans; cash flows at the start and end of the month | Face growth, return of premium and graded death benefits; premiums from a share of the face or a rate table; deaths or lapses spread evenly within the year; lapses before the premium; the nonforfeiture minimum as the cash value; riders; reinsurance |
| Universal life | Yes | Every test policy: both death benefit options, the corridor, cost of insurance bases and ratings, guaranteed maximum charges, an account value bonus, a grace period, policy loans; earned crediting over two years on one bond portfolio | Earned crediting beyond that case; premiums from a share of the face or account value, a premium multiple and a premium bonus; deaths or surrenders spread evenly within the year; a shock lapse at an anniversary; partial withdrawals from a table; acquisition expenses; reinsurance |
| Universal life with secondary guarantees | Yes | Shadow accounts, cumulative and specified premium tests with catch-up, annual and monthly tests, policy loans, the deficit while guaranteed | A policy with a deficit and a loan together |
| Indexed universal life | Yes | Every test record: the cap, participation, spread, trigger and fixed methods, charges from the fixed strategies first or pro rata, the shadow account guarantee, credit multipliers, participating and standard loans, guaranteed maximum charges | A contract reaching maturity (no test case has one); the specified, monthly sum and monthly average methods; renewal; cumulative premium guarantees, annual testing and a guarantee deficit; lapse on the net cash value and a grace period; riders and reinsurance |
| Interest-sensitive whole life | Yes | Every test record: excess interest as increased sum assured or in the fund, the guaranteed fund, a market value adjustment, surrender charges per 1,000 | A loan case checks balances and netting only, not every fund flow or its reserve; the earned rate on one bond only; a cash flow timing other than 0.5; conversion at every month-end; deaths or lapses spread evenly within the year; riders other than accidental death; reinsurance and new business |
| Riders | In part | Accidental death, waiver of premium, spouse term, insured term and accelerated critical illness riders | The base contract's policies in force, decrements, faces and due dates are the engine's; the critical illness rates are read from the engine's detail |
| Policy loans | In part | Balances, accrual, the overloan test, netting at each exit, write-off, collateral, on whole life, universal life and endowments | The decrements and cash values are the engine's |
| Commission chargebacks | In part | The chargeback base, each chargeback, line totals and their statement lines | The policies in force, decrements and commissions paid are the engine's |
| Expense and commission items | In part | A fixed indexed annuity and a universal life test line and their sales plans: every item on every base each product takes, periods by policy year, inflation, heaped and not heaped commissions, an item not charged back, a scale on expenses; the expense and commission totals, premium tax, chargebacks and line totals | The policy year, policies in force, deaths, lapses, premiums, face and account values are the engine's; other products |
| New business | In part | Issues by month and cell, first premiums, acquisition costs, one preneed cell projected in full | Other new business cells beyond their first month |
| Sensitivities | In part | Stressed values and changes for term, universal life and fixed deferred annuity test records; whole life surplus under an earned-rate stress; portfolio cash flows and closing surplus under an asset-expense stress | Other stressed values and statement amounts outside the tested cases |
| Reserve anchoring | In part | Each group's factor, the scaled reserves, the total | Built on the engine's unanchored run |
| Present value, account value and cash value reserves | Yes | Opening and monthly reserves compared with the recomputed account or cash value, or with discounted future cash flows for a present value reserve | As each product's row |

### US statutory reserves (unvetted)

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Net premium reserves for life (CRVM and net level) | Yes | Every whole life, preneed, endowment and term test record, a participating record with existing additions | One record's late months once no policy is in force; segmented and post-level term cash value cases |
| CARVM, deferred annuities | Yes | Every fixed deferred annuity test contract; a market value adjustment; the change in fund basis; a GLWB rider's income streams with its fee, at the valuation date and for a newly withdrawing contract at its first month-end; the rider with a market value adjustment, at the valuation date | Reserve amounts once no contract is in force; other contract designs |
| CARVM, indexed annuities | In part | Annual capped ratchets by an analytic oracle, compared through closed-form tests; the opening reserve of six further designs (a withdrawal with a minimum, a fee, monthly average, monthly sum, two deposit years, no market value adjustment); a contract with several strategies and a GLWB rider withdrawing, at the valuation date | Other designs; month-ends after the valuation date for the rider case |
| Payout reserves | Yes | Every payout annuity test contract, joint lives, impaired mortality, guaranteed lump sums | Reserve amounts once no contract is left in force; other refund and cost of living designs |
| Universal life with secondary guarantees, legacy | Yes | Synthetic guarantees month by month: deficiency, funding, catch-up, shadow charges | The Model 585 and CRVM allowances |
| Universal life, Model 585 | In part | The guaranteed maturity fund, expense allowance and each benefit value; the special and Guideline 41 methods on their own cases | Opening components; opening total tested for finiteness in four main cases and independently compared in a separate death benefit option case |
| Interest-sensitive whole life formula reserve | In part | Every record on a legacy band | The projected fund, increased sum assured and policy counts are the engine's |
| Indexed universal life | In part | The Guideline 36 reserve and the VM-20 route, with their own option pricing | The account value per strategy is the engine's |
| Model 805 minimum cash value | Yes | Three rate and fee designs, the paid-up income at maturity | — |
| VM-20 net premium reserve | Yes | Every term, secondary guarantee universal life, whole life and endowment test record, at opening and every month-end; universal life, indexed universal life and interest-sensitive whole life on the All Other route | Individual decrement components; coinsurance (the test case has one YRT treaty) |
| VM-20 deterministic and stochastic reserves | In part | One whole life policy and one bond over one year: the cash flows, the discounting, the 70% conditional tail expectation, the exclusion test, the default and spread costs | The full close's reserve amounts; several groups solved as one pool; reinsurance differences, reinvestment, a nonzero exclusion ratio, a binding lower collar |
| VM-20 prescribed assumptions | In part | The shipped mortality grading and margin cells and Table K against transcriptions of their sources; the arithmetic of the shipped asset holdings and quarterly tables; the engine's mortality on four assumption sets | The cell checks alone do not vet the basis |

### EBS (unvetted)

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Best estimate liability, standard approach | Yes, limited | The term and whole life records of the standard block: the opening value and the annual path | Only the standard block's term and whole life records are recomputed; the check does not cover every product EBS values |
| Scenario-based approach, best estimate | In part | The starter's MYGA block at its first close, outside the regular checks: the nine scenarios, the 294 opening holdings, default and downgrade costs, the run-off with its sales and purchases, each scenario's required starting assets and the largest of the nine | The liability cash flows are the engine's; other blocks and closes; calls, prepayment, borrowing and other asset features the block does not use |
| Scenario-based approach, lapse cost, risk margin | No | The payout and deferred annuity test block: its scenario results checked to be finite with one binding scenario; the market value of its assets not eligible, recomputed; the payout annuity's certain payments computed but not compared with the engine | The scenario values on this block, the lapse cost, the risk margin, the asset solve and the earned rate it feeds back; the deferred annuity |

### IFRS 17 (unvetted)

The regular IFRS 17 check makes, runs and signs the closes of two test models from the command line, then recomputes them from the in-force files, assumption files, tables, quoted curves and actuals files. It compares within a relative 1e-9, measured on at least 1. Insurance revenue, read from a file kept to six decimals, is allowed half the last decimal on top. On 0.3.0 it makes 597 comparisons, the worst 1.98 × 10⁻¹³ apart. The check fails when the current curve's quoted rates are moved by one basis point in the recomputation alone.

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Payout annuity | Yes | A test block whose payments are 20% lower for the same single premium, so its group carries a contractual service margin (the margin), at three closes three months apart: each record's group; the present values of premiums, claims, expenses, acquisition cash flows and coverage units at the current and locked-in curves; the risk adjustment from stressed present values with the default combination; the margin or loss at initial recognition; at each later close the accretion, the experience adjustment, the loss component's allocation, the release and insurance revenue | The cost of capital and supplied risk adjustment methods; statements other than insurance revenue; the reconciliations and disclosures |
| Term and whole life | Yes | The first two closes of a mixed test model, the second with lapse rates changed (whole life a fifth higher, term a tenth lower): the same measures as the payout annuity, with the lapse change measured at the locked-in curve and the release by coverage units | Later closes; the mixed model's payout annuity line; the other comprehensive income split; the mean over several scenario paths (the test models run one) |
| Coinsured term, measured gross | Yes | The deal's own groups at the same two closes | Reinsurance held: its groups, its statement rows and the loss-recovery component |
| Acquisition cash flows with commissions | In part | The universal life line of the expense check, closed: each group's acquisition cash flows in its first 12 months, as acquisition expenses plus first-year commissions less the chargebacks made in that year | The policy year, decrements and premiums are the engine's; the fixed indexed annuity line is not closed |
| Universal life, MYGA, participating whole life, reinsurance held, risk adjustment methods | Yes, limited | Outside the regular checks, by the scripts of the December 2026 audit, re-tie and rebuilds (below) | As listed there |
| Fixed indexed annuity, preneed, endowment, interest-sensitive whole life, indexed universal life | No | — | Every IFRS 17 measure |

### Asset classes

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Bond portfolio with trading | In part | Investing new money by weight and rebalancing to a target mix, in one scenario: every holding, trade and cash flow; the asset and liability measures at two year-ends; external assets beside the bonds | The liability cash flows are the engine's |
| Scheduled assets | In part | Sinking funds, principal schedules, calls, mortgage loans with prepayment and penalties, balloon extension, the structured windows, in three scenarios, held and sold pro rata | The liability cash flows are the engine's |
| Crediting on the earned rate | In part | The earned rate path and the rates credited on it, for a fixed deferred annuity, a fixed indexed annuity and an indexed universal life line, in two scenarios, also in two segments | The path is built from the engine's asset output |

### Reinsurance, statements and scenarios

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Reinsurance | In part | Every ceded column of coinsurance, modco and YRT: allowances, recapture, layers, a deal, policy loans | The policy's gross flows are the engine's, by design |
| Financial statements | In part | The income statement and balance sheet from the engine's flows; from raw inputs, the preneed, term, fixed deferred annuity, universal life and participating whole life records and one bond portfolio, with flat current tax | Deferred tax, tax on deferred acquisition costs, loss carryforward; modco, loans and riders in the raw cases; annual statement rows |
| Scenario generators | Yes | A deterministic set, a forward curve set, and the AIRG from its seed | The AIRG's distribution against the regulator's workbook: the comparison skips, as its reference statistics are not yet supplied |
| Analysis of change | No standalone check | Each movement and step in a small standard approach EBS payout annuity block, checked by a separate closed-form test | Other products and the scenario-based approach are outside that test; the IFRS 17 roll-forward is under IFRS 17 above |

## What has not been checked

No result has been reconciled to another projection system, to a filed valuation, or to IFRS 17 results that an insurer has published or an auditor has reviewed.

The Windows program is built from the same source as the other programs and has had little use.

Most scenario-based and stochastic amounts have no independent recomputation. The EBS scenario-based best estimate is rebuilt for one block at one close, on the engine's liability cash flows, outside the regular checks. The EBS lapse cost and risk margin are not recomputed. The VM-20 stochastic reserve is recomputed on one policy over one year only, and the full close's amounts are not. The product recomputations run one, two or three named scenarios, not a stochastic set. The AIRG generator's values are recomputed from its seed, but its distribution has not been compared with the regulator's workbook.

IFRS 17 is checked on made-up test models and on a copy of the starter. The regular check covers payout annuities, term, whole life and a coinsured term block measured gross, over at most three closes. Universal life, MYGA, participating whole life, reinsurance held and the cost of capital and supplied risk adjustment methods are covered only by the December 2026 audit's scripts, which are not part of the regular checks. No independent recalculation exists for IFRS 17 on fixed indexed annuities, preneed, endowments, interest-sensitive whole life or indexed universal life. No check follows a group's revenue over its whole coverage period. The statements other than insurance revenue, the other comprehensive income split and the mean over several scenario paths are not recomputed. The reconciliations and disclosures are footed and compared across pages, which shows that they add up, not that the amounts are right.

Five findings of the IFRS 17 audit of December 10, 2026 are open on 0.3.0. Their tests fail as the audit described:

- A terminal dividend paid on surrender is counted as an investment component instead of a claim.
- An investment component in the actual claims, where none was expected, is reported as an insurance claim.
- A close cannot be created when a coinsurance treaty starts or is fully recaptured after the previous close.
- On a MYGA, a positive market value adjustment paid on surrender is counted as an investment component, where the documented default counts it as a claim.
- A coinsurance treaty with a later start date provides coverage units, and releases margin, in the months before it starts.

## IFRS 17: audit, re-tie and rebuilds, December 2026

Three reviews in December 2026 examined the IFRS 17 valuation beyond the regular check. Their scripts are kept with the model's source. They are not part of the regular check run.

### The audit of December 10

The audit made, ran and signed closes, and compared their amounts with separate calculations from the inputs or with the same amounts shown elsewhere in the program. It used made-up test models and a copy of the starter with an IFRS 17 valuation added for the Bermuda blocks. A separate reviewer reworked each finding's answer from the inputs, apart from the investigator's explanation.

| Area | What was compared | Result |
|---|---|---|
| Universal life: level death benefit, increasing death benefit with policy loans, a secondary guarantee | Present values at both curves, the risk adjustment, the margin or loss, remaining coverage, at three closes | 225 measures tie; 2,151 footing, total and continuity checks pass |
| Plain and participating whole life | Gross payments, remaining coverage and the movements, at three closes | 513 of 557 comparisons tie; the 44 others are the terminal dividend paid on surrender, still open, and the script's comparisons with a coverage unit measure the program no longer uses |
| Payout annuity | A four-close chain; the risk adjustment by cost of capital, by stresses and supplied | Remaining coverage and continuity tie at each close; the risk adjustment ties under each method, the cost of capital to six decimals on two cohorts |
| Reinsurance held | A coinsurance treaty's first close; a YRT treaty's first close | The coinsurance present value ties when the program's projected ceded cash flows are discounted separately; the YRT remaining coverage ties as the sum of its parts; neither treaty was projected separately |
| Starter MYGA | Present values at both curves, at the first and second closes | Tie |
| Signed close files sampled from the test models | 367 cohort identities, 2,892 reconciliation column sums, 1,284 openings against the prior closing, 88 initial recognition and 115 expected margin disclosures, 1,071 workbook formula values | No difference over half a cent; 714 differences of one or two cents when displayed cents are added |

The universal life script compares within a relative 1e-10, the risk adjustment script within a relative 1e-9, and the whole life script and the footing of the files within half a cent.

The audit reported 21 findings. By 0.3.0, eleven are fixed and their tests pass. Five are answered by wording or notes, among them a note that displayed cents are rounded one by one. Five are open, as listed under What has not been checked.

The audit did not project the starter's fixed indexed annuity or payout annuity blocks independently. It did not establish a group's total revenue over its whole coverage. It checked reinsurance only on its coinsurance and YRT controls, without an independent YRT projection. It did not walk every page, product and date in the app. Discretionary changes in participating business, other dividend options, statutory cash value grids, stochastic scenarios and payout designs beyond the plain test block were not projected independently.

### The re-tie of December 11

The re-tie ran every independent recalculation and the starter's US statutory and EBS closes again, after 54 changes merged since the re-tie of December 3. It found 19 groups of moved figures. Each was traced to the change that moved it: 18 by running the program before and after that change or by the change's own figures, one by its described mechanism only.

All 50 regular checks passed. The regular IFRS 17 check made 597 comparisons, the worst 1.98 × 10⁻¹³ apart. The eight audit workbooks were rebuilt and their 80 sample records matched the program, the largest difference 6.4 × 10⁻⁷. Each of the eight planted assumption changes was caught.

Some recalculations no longer agreed, each because a fix had moved the program and the recalculation had not followed. Three reserve figures moved: a deferred annuity with a lifetime withdrawal benefit, a cohort of 25 indexed annuities and an indexed annuity maturity stress. Three IFRS 17 audit scripts no longer matched: two after the split of a death payment into investment component and claim changed, one on a new note row in a reconciliation file. Ten folders of rebuilds no longer ran as shipped, after the starter's run settings moved and two other changes.

### The rebuilds of December 12

The three reserve rebuilds were updated to the rule each fix states, from the change's own description and the regulation the rebuild cites, without reading the engine's code. Each ties:

| Figure | Engine | Rebuild |
|---|---:|---:|
| Deferred annuity with a lifetime withdrawal benefit, opening reserve | $133,444.80 | $133,444.80 |
| Indexed annuity cohort of 25 records, total reserve | $2,832,119.76 | $2,832,119.76 |
| Indexed annuity maturity stress, opening reserve | $154,258.17 | $154,258.17 |

A reviewer reworked the maturity stress by hand from the rule and the raw inputs and got $154,258.16. The control of December 1 discounted the maturity benefit at the Plan A rate instead of the surrender rate, which gives $153,987.20.

The IFRS 17 universal life script took the new split of a death payment and ties 225 of 225 measures. The MYGA script splits the death benefit the same way and ties the program's investment component and claims to the cent. A new script rebuilds the margin released at each later close of the term, whole life and coinsured term chain, from coverage units projected from the raw inputs. It ties all 45 releases at three closes, 24 of them nonzero, within a relative 1e-9. The margin before release is taken from the close itself.

The ten broken folders were repaired, and each rebuild gives exactly what it gave before: 26 of 26 output files and 38 of 38 logs are identical. All 50 regular checks pass.

### The starter's IFRS 17 valuation

When the starter gained its IFRS 17 valuation, on December 12, 2026, two reviewers made, ran and signed both of its closes in the app, following only its read-me. At each close, remaining coverage equaled the present value of future cash flows plus the risk adjustment plus the margin, to the cent, for every cohort. The second close's openings equaled the first close's closings in all 66 rows. The MYGA present values tied to the audit's independent recalculation at both closes.

When the starter's valuation gained its risk adjustment, the payout annuity block's longevity loss at the first close, $2,718,697.75, was recomputed twice from the program's base and stressed projections (mortality 10% lower), discounted separately: once in total, once cohort by cohort. At the second close, each series of the analysis of change added from opening to closing within half a cent.

## Page walks

The page walk of December 10, 2026 drove the app in a headless browser, on copies of the starter and of a second demonstration model. Its inventory of the program's page and document declarations holds 12,990 placements of inputs and actions, which are 2,137 distinct inputs by area, page and label. The inventory is not proof that no control was missed.

| Inputs | Distinct inputs | Exercised in full | With a confirmed finding | In part | Allowed exceptions |
|---|---:|---:|---:|---:|---:|
| Inputs that offer Varies by | 599 | 255 | 342 | 0 | 2 |
| Other choices, switches, lists and actions | 766 | 649 | 68 | 0 | 49 |
| Numbers, text, files, mappings and grids | 772 | 731 | 0 | 11 | 30 |

It recorded 152 findings: 95 where something is broken, 29 where a layout cannot be used, 1 that nags and 27 on wording. Fixes followed in later changes, each of the first four with a browser test. The walk checks what the pages do. It does not check the amounts a run produces.

An earlier walk, on December 8, 2026, took the starter's whole life and universal life blocks through two IFRS 17 closes in the app, with sign-off, a check, a re-open and a second sign-off. It recorded 25 findings.

## Independent recalculations from December 1, 2026

Three recalculations compared selected results with separate calculations from the contract, asset and valuation inputs. They covered single-policy cash flows, individual holdings and portfolio runs, and formula reserves and minimum values. The [rerun notes](../../check/replication/) record each case, including where a separate calculation did not tie or used values from the projection. The commands below run one comparison from each recalculation on the current build, from the repository root.

### Single-policy cash flows

The two endowment records check monthly cash flows and present value reserves. The variants include a level-pay endowment and an endowment with survival benefits and a policy loan.

```sh
work=$(mktemp -d)
go build -o "$work/actuarigo" ./cmd/actuarigo
python3 -B check/replication/endowment/fixtures.py "$work"
python3 -B check/replication/endowment/typical.py "$work/end_typ/projection.yaml" "$work/end_typ.csv"
python3 -B check/replication/endowment/rich.py "$work/end_rich/projection.yaml" "$work/end_rich.csv"
for line in end_typ end_rich; do
  "$work/actuarigo" -projection "$work/$line/projection.yaml" -nonforfeiture none -financials none -seriatim -detail all -out "$work/out_$line"
  python3 -B check/replication/endowment/reconcile.py "$work/$line.csv" "$work/out_$line/$line" "$work/$line-normalized.csv"
done
```

### Asset cash flows

The bond comparison checks interest, principal and balances for fixed-rate and floating-rate holdings, including a scheduled call. It does not test Bermuda's required starting assets.

```sh
python3 -B check/replication/assets/bonds/compare.py --with-floater
```

### Formula reserves

The fixed deferred annuity comparison checks the legacy reserve and minimum cash value at opening and by month. Non-reserve inputs such as exposure are taken from the projection. No reserve result is used as a rebuild input.

```sh
work=$(mktemp -d)
go build -o "$work/actuarigo" ./cmd/actuarigo
python3 -B check/replication/reserves/fixed_deferred/reconcile.py "$work/actuarigo" "$work/compare"
```

## Independent rebuild of the Bermuda best estimate, December 8, 2026

A separate rebuild recomputes the EBS scenario-based best estimate of the starter's MYGA block at its first close. It reads the starter's holdings, spreads, market and asset rules files and the shipped BMA tables as data, and runs no program code. It rebuilds the nine scenarios, the 294 opening holdings, default and downgrade costs, the monthly run-off with its sales and purchases, and each scenario's required starting assets. The liability cash flows by scenario are the engine's.

The rebuild finds each scenario's exact root. The engine's solve stops at the first amount, approaching from above, whose remaining assets at the end fall between 0 and the $1,000 tolerance, so its answer is never below the root. On December 8 the largest difference in a scenario was $102.27, and the best estimate, from the same binding scenario on both sides, was $22.31 apart: $93,926,665.19 rebuilt against $93,926,687.50. At the engine's own amount, the rebuild's month-end cash differed by at most $0.00035 in any scenario, through the last month with liability cash flows. The re-tie of December 11 and the rebuilds of December 12 gave the same $22.31.

```sh
python3 check/replication/assets/sba/sba_rebuild.py
```

## Rerunning the checks

Every product overview has a worked example of one record and one month, small enough to follow by hand. Its figures are the engine's, and the documentation tests run it again and fail if a figure moves.

The package holds one audit workbook for each of the eight starter lines. A workbook follows a sample record month by month in formulas and compares the cash flows, decrements and other available results with the packaged program. The indexed annuity workbook does not compare reserves. The whole life workbook takes nonforfeiture cash values from the program. The workbooks do not check US statutory, EBS or IFRS 17 valuations, assets or reinsurance.

The workbooks' reference figures are the program's own, so a workbook shows how each figure is reached. It is not a separate check of the program. When the package is built, each workbook is checked against the program within 0.00001, and so is a copy with one assumption changed, which the check must catch. That check needs LibreOffice on the machine that builds the package, and is skipped without it. For the deferred annuity lines, the program's figures for the sample records are also compared with the independent recomputation.

The independent recomputations run from the repository with `tools/run_outputs.sh` followed by an output folder. It runs the shipped test lines and the regular independent checks. It needs Go and Python 3 with PyYAML. Its report counts the checks that passed and names any that failed. The closed-form and consistency tests run with `go test ./...`.

Last reviewed: 2026-12-15, 0.3.0.
