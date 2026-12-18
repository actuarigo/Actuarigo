# Stream 9 — reinsurance reserve credits

The scope is the treaty credit, not recomputation of the underlying policy
reserve. The gross reserves, interest rates and named mortality tables are a
transfer from the independent legacy-life, Model 830 term and legacy UL
builders. The mortality rates themselves come from the named tables. Monthly
contract state comes from separately supplied, reserve-free projection detail.
No source code, tests, specifications or engine reserve output were consulted.

## Cases

- Typical uses $25,000 excess-of-retention YRT on three product representatives.
  These are starter whole life W0000001, starter term T0000000 retimed to
  2019-02-01 and renamed T830-TYP to exercise Model 830, and starter UL U0000000
  on the legacy basis with a secondary guarantee to age 90. Whole life and UL
  run from month 0 through 720. Term runs from 0 through expiry in month 157.
- Rich applies the 25% coinsurance quota share first, then the $25,000 YRT
  retention to the remainder. The same gross records and monthly states
  isolate the effect of the combined treaties. Whole life and term can
  receive both credits at once. The legacy UL sleeve provides a negative
  control because the product documentation excludes its YRT credit.
- Opening applies the combined treaties at 2025-12-31 to nine starter whole
  life, eleven Model 830 term and five starter UL records. Sex, smoker status,
  underwriting class, issue age, issue year, premium mode, plan and valuation
  rate vary. The UL records are deliberately run on the legacy formula basis
  for this fixture. Under general issue-date routing in US statutory §2,
  issues from 2020 would instead be VM-20.

## Sources and reporting choices

| Item | Choice and what would change it |
| --- | --- |
| Regulatory basis | [2026 NAIC AP&P Manual, SSAP No. 61 ¶36–37](https://content.naic.org/sites/default/files/publication-app-manual.pdf#page=449) supports the proportional coinsurance calculation and requires the one-year term mean for YRT, allowing a pro rata approximation if not materially different. [2026 Valuation Manual, VM-20 §8.A and §8.B](https://content.naic.org/sites/default/files/pbr_data_valuation_manual_current_edition.pdf#page=89) give the corresponding cross-reference for the NPR. The three policy bases measured here are legacy. |
| Qualification | Treaties are assumed eligible and collectible and transfer the stated risk. Models 785 and 786 authorization and collateral, deficient expense allowances, claim reserves, premium assets and experience refunds are not measured. |
| Ceded amount | The fixture specifies death benefit as its YRT risk basis. Under US statutory §7 and limitations §General, retention is applied to the unceded portion after coinsurance. The statutory wording refers to the amount actually ceded. A treaty with a gross-reserve or account-value offset would reduce the base before retention and can be tested in the normalized inputs. |
| Coinsurance | SSAP No. 61 ¶36 and US statutory §7. Use 25% of the same policy reserve at each time, without an expense or experience adjustment. This credit does not depend on the YRT risk base. |
| YRT reporting | The valuation net premium is the ceded amount times the year's statutory death probability times the one-year discount factor. With year-end death timing, the mean is half that premium because the one-year-term terminal reserve is zero. The mean is shown separately as the SSAP comparison value. US statutory §7 does not specify the exact formula for a nonzero legacy credit. We interpret a mean band as annual mean, and a band with unearned premiums as a linear unearned fraction of the annual valuation premium. Any alternate choice changes the timing and amount of credit. The separate pro rata value is not assumed to qualify as an immaterial approximation. |
| Premium timing | The unearned candidate uses annual policy anniversaries and months remaining in the ensuing policy year. Treaty rate and premium mode do not set the tabular net premium. A calculation with monthly treaty due dates, the preceding policy year at anniversaries or a level half-year reserve would produce different credits. |
| Disclosed limits | US statutory §§7–8 disclose zero YRT credit for bands that report terminal-only reserves and no calculation for legacy UL. Comparison candidates are preserved, but the documented-scope credit is zero with an explicit status. The VM-20 ULSG calculation uses immediate death timing and annual unearned premium. No VM-20 records are in this fixture. |
| Mortality basis | Stand-in tables and fixed rates are taken as case inputs, not tested as rate-setting choices. Whole-life Band A says to convert ALB to ANB but does not specify how. An equally weighted average of the two adjacent ALB rates is used. At a nonterminal select-grid extension without an exact row, we use the longest duration at the same attained age. Exact select rows are used where available. |
| Contract state | At the close, use the raw in-force count, face and UL account value unless reserve-free time-zero state is provided. Future months use end-of-month covered counts, a contemporaneous base death benefit per policy, and end-of-month account values. A beginning-of-month count or a count including expiries would change the totals. The statutory rate changes at the anniversary following the preceding month-end. |
| Net reserve | The ledger deducts both credits from gross, with no supplemental floor after deduction. Applying a floor would change negative net amounts and could mask part of a credit. |

## Reproduction

Run with Python 3.10 or newer. No third-party packages are used. The input
generator accepts the independent gross transfer, the term builder's in-force
fixtures, and sanitized projection detail. Run its help option for the exact
column contracts. It generates both the normalized credit inputs and the treaty
YAMLs. The typical YRT fixture applies to the typical case. The combined fixture
applies to rich and opening. A coinsurance-only fixture is available to isolate
that treaty.

The first 24 columns of the three expected-result CSVs end at the retention
field and are the exact input schema for the calculator. Concatenate those
columns from all three CSVs with a single header, then run
reserve_credit.py with that file and an optional --output directory to
recreate the expected results without accessing any engine output.


## Reconciliation

The combined treaty fixture now explicitly cedes YRT on the retained layer and
provides an empty coinsurance allowance schedule. The first fixture omitted
these declarations and did not implement the intended contracts. It was
rejected by the actual loader, independently of the reserve calculation.

The legacy whole life mean credit at a policy anniversary uses deaths in the
policy year ending at the close. The normalized whole life mortality input now
uses that year's rate at an anniversary. The residual effect of using the
ensuing year's rate at opening was $2.64 on W0000000. This is a documentation
clarification, not a second regulatory result.

Section 7 of the US statutory documentation describes the legacy YRT credit
at the valuation date. The engine carries it in the opening statutory
aggregate for the legacy reporting layer, not in ordinary projection or
statement reserves, and has no projected month-end legacy YRT field. The
monthly YRT candidates in the calculator are therefore diagnostic only. The
opening ledger compares gross, coinsurance credit, YRT credit, total credit,
and net reserve. Each projected month compares gross, coinsurance credit, and
net of coinsurance. Recovery and premium cash flows are excluded.

`compare.py` takes the rebuilt CSV directory and an engine CSV with columns
`case,variant,id,month,gross,coins,yrt,net,end_count,ceded_nar_BOM`.
The variants are `gross` (no treaties), `matched` (the exact intended
treaties), and `coins` (coinsurance-only control, combined cases only). Month
zero is the opening line aggregate. The engine's unceded reserve serves as
the matched test input so the measured difference cannot be inherited from
an underlying gross reserve. The independent gross transfer is preserved for
each comparison in the output ledger. For the opening Model 830 YRT credit,
the comparator uses SSAP No. 61 paragraph 37 rather than the builder's
pro rata approximation. Both values are kept in the ledger. The standalone
term mean comparison uses the new year's mortality at an exact anniversary.
Using the expiring year's mortality on that date would also give a positive
credit rather than the engine's zero.

The 2026 NAIC Accounting Practices and Procedures Manual, SSAP No. 61
paragraphs 36 and 37, was checked directly against the published text
(PDF p. 449, printed p. 61-8). The one-year term mean is the benchmark and a
pro rata approximation is permitted only if it is not materially different.

## Current legacy YRT comparison

The discussion above describes the initial audit. The current engine calculates
a separate one-year term mean at opening and at every projected month-end. The
upcoming coverage year's mortality applies at an exact anniversary. For a new
comparison extract, take the opening credit from the legacy close and the
projected credit from `legacy_yrt_reserve_credit_eom` in the treaty output. Set
`net` to gross less both credits. Ordinary projection and statement reserve
columns are unchanged and do not include the statutory YRT credit.
