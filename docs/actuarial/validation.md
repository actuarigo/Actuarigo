# Validation

This page sets out what has been checked in the model and what has not. No other document claims more than this page shows.

Amounts are in one currency. Rates are decimals: 0.045 is 4.5%.

Every US statutory and EBS basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. A check that passes does not change that.

## How the model is checked

Independent recomputations, closed-form tests and consistency tests all run on test cases kept with the model's source: in-force records and assumptions made up for testing, with the published tables the model ships.

An independent recomputation is a separate calculation of the same results. It is written in another language from the engine, shares no code with it, and starts from the raw inputs: the in-force records, the assumption files, the tables and the scenarios. It runs the engine on the same inputs and compares the results month by month. A check fails when any difference is above its tolerance, and the command that runs every recomputation then fails too. Some recomputations take part of their input from the engine's own output.

A closed-form test is a case small enough to compute from a formula. The expected value is typed into the test, and the engine's result must match it. Examples are a whole life annuity due and insurance on the SOA Standard Ultimate Life Table at 5%, the call spreads and solved rates of an indexed renewal under Black-Scholes, analytic indexed annuity reserves, the first month of each layered reinsurance structure, and each asset class worked example.

A consistency test checks an identity that must hold whatever the assumptions are, or an output that must not change. Consistency and closed-form tests run in the model's test suite before every merge.

| Test | What must hold |
|---|---|
| Frozen results | A set of runs covering every product and every feature gives the frozen results unless a change is meant to move them: byte for byte on amd64 machines, within a relative 1e-12 elsewhere |
| Feature off | A feature at its off value projects exactly as the feature left out |
| Scaling | Every amount of money in the inputs doubled doubles every money output of the liabilities and statements; ten times the policies gives ten times every amount and count. The asset portfolio is not scaled. |
| Splitting | A record split in two changes no total; grouped records give the totals of the same records projected one by one |
| Horizon | A shorter horizon gives the longer run's first months |
| Order | The in-force file reversed gives the same totals |
| Roll-forward | Records rolled forward one month from the run's own output project as the first run's later months |
| Issue day | A contract issued on any day of a month projects as one issued on the 1st of that month |
| GLWB utilization | Contracts not yet withdrawing on the fixed and fixed indexed annuity rider test lines, at a utilization of 40%, equal 40% of the contracts withdrawing from the start plus 60% never withdrawing; and one fixed indexed annuity policy, half of it withdrawing from policy year 11, equals the two half policies it stands for |
| Zero reinsurance | A treaty that cedes nothing gives the results of no treaty |
| Closed block | With no expenses, commissions or allowances, the earned rate equal to the discount rate, a present value reserve, and coinsurance and modco of 40% each, pre-tax income is 0 in every month, with policy loans and without; under 100% coinsurance the ceding company's pre-tax income is 0 too. Participating lines are left out. |

A relation that fails is held as a known finding until it is fixed. Held today: an interest-sensitive whole life contract with a policy loan, rolled forward a month, has a cost of insurance at month 12 that differs by 1.8 × 10⁻⁶ on a charge of about 704 for the month, in total for the record.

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
| Term | Yes | Every level term test record, decreasing face, cash values on the nonforfeiture basis; post-level term (the jump, the shock lapse, each deterioration method, annual renewable rates); return of premium term | Premiums from a rate table take the engine's policies in force; extended term; grading of the death benefit; face schedules; a share of the year's lapses in its first month; deaths or lapses spread evenly within the year; premiums that change by policy year; Model 830 with more than one segment |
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
| New business | In part | Issues by month and cell, first premiums, acquisition costs, one preneed cell projected in full | Other new business cells beyond their first month |
| Sensitivities | In part | Stressed values and changes for every term, universal life and fixed deferred annuity test record under four kinds of stress | Statements, capital and other products' stressed values |
| Reserve anchoring | In part | Each group's factor, the scaled reserves, the total | Built on the engine's unanchored run |
| Present value, account value and cash value reserves | Yes | Opening and every month-end, by direct sums of the recomputed future flows, in each product's recomputation | As each product's row |

### US statutory reserves (unvetted)

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Net premium reserves for life (CRVM and net level) | Yes | Every whole life, preneed, endowment and term test record, a participating record with existing additions | One record's late months once no policy is in force; segmented and post-level term cash value cases |
| CARVM, deferred annuities | Yes | Every fixed deferred annuity test contract; a market value adjustment; the change in fund basis; a GLWB rider's income streams with its fee, at the valuation date and for a newly withdrawing contract at its first month-end; the rider with a market value adjustment, at the valuation date | Reserve amounts once no contract is in force; other contract designs |
| CARVM, indexed annuities | In part | Annual capped ratchets by an analytic oracle, compared through closed-form tests; the opening reserve of six further designs (a withdrawal with a minimum, a fee, monthly average, monthly sum, two deposit years, no market value adjustment); a contract with several strategies and a GLWB rider withdrawing, at the valuation date | Other designs; month-ends after the valuation date for the rider case |
| Payout reserves | Yes | Every payout annuity test contract, joint lives, impaired mortality, guaranteed lump sums | Reserve amounts once no contract is left in force; other refund and cost of living designs |
| Universal life with secondary guarantees, legacy | Yes | Synthetic guarantees month by month: deficiency, funding, catch-up, shadow charges | The Model 585 and CRVM allowances |
| Universal life, Model 585 | In part | The guaranteed maturity fund, expense allowance and each benefit value; the special and Guideline 41 methods on their own cases | The components' opening values; the total opening is checked only for being a finite number |
| Interest-sensitive whole life formula reserve | In part | Every record on a legacy band | The projected fund, increased sum assured and policy counts are the engine's |
| Indexed universal life | In part | The Guideline 36 reserve and the VM-20 route, with their own option pricing | The account value per strategy is the engine's |
| Model 805 minimum cash value | Yes | Three rate and fee designs, the paid-up income at maturity | — |
| VM-20 net premium reserve | Yes | Every term, secondary guarantee universal life, whole life and endowment test record, at opening and every month-end; universal life, indexed universal life and interest-sensitive whole life on the All Other route | Individual decrement components; coinsurance (the test case has one YRT treaty) |
| VM-20 deterministic and stochastic reserves | In part | One whole life policy and one bond over one year: the cash flows, the discounting, the 70% conditional tail expectation, the exclusion test, the default and spread costs | The full close's reserve amounts; reinsurance differences, reinvestment, a nonzero exclusion ratio, a binding lower collar |
| VM-20 prescribed assumptions | In part | The shipped mortality grading and margin cells and Table K against transcriptions of their sources; the arithmetic of the shipped asset holdings and quarterly tables; the engine's mortality on four assumption sets | The cell checks alone do not vet the basis |

### EBS (unvetted)

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Best estimate liability, standard approach | Yes, limited | The term and whole life records of the standard block: the opening value and the annual path | Only the standard block's term and whole life records are recomputed; the check does not cover every product EBS values |
| Scenario-based approach, lapse cost, risk margin | No | The payout and deferred annuity block: its scenario results checked to be finite with one binding scenario; the market value of its assets not eligible, recomputed; the payout annuity's certain payments computed but not compared with the engine | The scenario values, the lapse cost, the risk margin, the asset solve and the earned rate it feeds back; the deferred annuity |

### Asset classes

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Bond portfolio with trading | In part | Fixed allocation and constant mix in one scenario: every holding, trade and cash flow; the asset and liability measures at two year-ends; external assets beside the bonds | The liability cash flows are the engine's |
| Scheduled assets | In part | Sinking funds, principal schedules, calls, mortgage loans with prepayment and penalties, balloon extension, the structured windows, in three scenarios, held and sold pro rata | The liability cash flows are the engine's |
| Crediting on the earned rate | In part | The earned rate path and the rates credited on it, for a fixed deferred annuity, a fixed indexed annuity and an indexed universal life line, in two scenarios, also in two segments | The path is built from the engine's asset output |

### Reinsurance, statements and scenarios

| Area | Recomputed | Cases | Not covered |
|---|---|---|---|
| Reinsurance | Yes | Every ceded column of coinsurance, modco and YRT: allowances, recapture, layers, a deal, policy loans | The policy's gross flows are the engine's, by design |
| Financial statements | In part | The income statement and balance sheet from the engine's flows; from raw inputs, the preneed, term, fixed deferred annuity, universal life and participating whole life records and one bond portfolio, with flat current tax | Deferred tax, tax on deferred acquisition costs, loss carryforward; modco, loans and riders in the raw cases; annual statement rows |
| Scenario generators | Yes | A deterministic set, a forward curve set, and the AIRG from its seed | The AIRG's distribution against the regulator's workbook: the comparison skips, as its reference statistics are not yet supplied |
| Analysis of change | No | — | All of it |

## What has not been checked

No result has been reconciled to another projection system or to a filed valuation.

The Windows program is built from the same source as the other programs and has had little use.

Most scenario-based and stochastic amounts have no independent recomputation. The EBS scenario-based approach, its lapse cost and its risk margin are not recomputed. The VM-20 stochastic reserve is recomputed on one policy over one year only, and the full close's amounts are not. The product recomputations run one, two or three named scenarios, not a stochastic set. The AIRG generator's values are recomputed from its seed, but its distribution has not been compared with the regulator's workbook.

## How to check it yourself

Every product overview has a worked example of one record and one month, small enough to follow by hand. Its figures are the engine's, and the documentation tests run it again and fail if a figure moves.

The independent recomputations run from the repository with `tools/run_outputs.sh` followed by an output folder. It runs every shipped test line and every recomputation, needs Go and Python 3 with PyYAML, and prints how many recomputations passed and names any that failed. The closed-form and consistency tests run with `go test ./...`.

Last reviewed: 2026-11-23, 0.1.0.
