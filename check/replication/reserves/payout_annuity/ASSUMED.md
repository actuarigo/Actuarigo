# Payout annuity reserve rebuild

The opening reserves are $155,665.29 for the typical policy and $186,492.03 for
the feature-rich policy. These are independent benchmarks on the stated basis,
not reconciled results or amounts for valuation reporting.

## Reproduction

From this directory, with the repository's starter and tables present:

```sh
python fixtures.py /tmp/reserve-audit/payout_annuity/model
python rebuild.py
```

The first command generates the in-force files, layout, projection, and statutory
basis for the engine run. The second runs two independent checks and regenerates
`typical.csv`, `featured.csv`, and `cohort.csv`. The typical and featured files
cover the starter's 60 years monthly, including the 2025-12-31 opening close, and
the cohort has 25 opening balances. The first future policy month is 0-based
from the month of issue. Column `month` is elapsed projection months, so 0 is
the opening reserve. Values in reserve-component columns are totals for the
record, without rounding. State-specific values are conditional on one policy
in that state. Reserve per in-force policy is total reserve divided by remaining
expected contracts of any state, not by original policy count.

For a fresh engine run, export the non-reserve monthly detail with these columns
and use `python rebuild.py --detail DIR --output OUTPUT_DIR`:

- `id,month,both_alive_bom,primary_only_bom,secondary_only_bom,certain_inforce_bom`.
  Name each file `ID_cashflows.csv` and number monthly detail starting at 1.
- No cash flow values or account values are needed to calculate the statutory
  unit reserves because the script reconstructs the guaranteed payment schedule
  and values it under statutory mortality. For separate cash-flow tracing, retain
  `annuity_payments,death_benefits,refund_lump_sums,deferral_death_benefits,deaths`
  and the primary and secondary monthly mortality rates when available.

By default `projected_weights.csv` supplies those same non-reserve counts from
the sanitized engine extracts. The compact file just selects these five columns,
unchanged, from the two files provided by the orchestrator with reserves
disabled. The SHA-256 of each full supplied extract is
`f503020b24c26a2915f8e429fdbecce99509a2fedca1cdf94ef6281e9f9ceb8e` for
S0000001 and
`f44b029948bb98751d95ff6281765c1d10326068c81f261fcb385a8a133dd51d` for
AUGMENTED_S0000001. Subsequent beginning-of-month counts are the preceding
month-end weights. No such input was available beyond month 720, so the final
close rolls the last weights forward independently and all states are expired.
At the valuation date, the cohort uses each record's original policy counts and
initial status. A separate policy projection is used only when no sanitized
weights have been supplied. The benchmark is independent of the engine's reserve
outputs, not of the separately tested non-reserve exposure projection.

## Case choices

- The typical record is the starter's S0000001, life-only monthly. The starter
  projects this record under Bermuda EBS. The audit uses the original insurance
  terms and applies the US statutory basis in a standalone payout line, without
  mutating the starter. The basis uses actual published non-jumbo VM-V
  rates in place of the starter's illustrative fixed rate for this vintage.
- The featured record adapts the typical starter payment and premium to a joint
  two-life deferred income annuity with cash refund, compound COLA, and a
  return of premium with interest before commencement. These can be valued
  together. Its survivor share is 100% because the documentation refuses
  reduced survivor payments when combined with a refund. Certain-period benefits
  and lump sums are also incompatible with this combination.
- The cohort has 16 unmodified starter records and nine supplements. The
  supplements place issues on either side of 2015 mortality adoption, include
  the shipped 2018 Q1 bucket D example's issue age and quarter, and test four
  distinct 2025 Q4 bucket rates. The cases span sex, age, plan, count, and
  classes standard and preferred. Those class labels have no mortality
  adjustment in the chosen bands. An independently configured class-labeled
  table would be needed to test table selection *by* risk class.
- These cases do not rebuild AG IX-A/IX-C impairment, AG IX-B split and graded
  interest candidates, benefit streams with irregular/lump-sum payments,
  installment refunds, or daily jumbo rates. No band was chosen for those
  alternatives and no candidate-value comparison is implied.

## Sources and implementation choices

- Legacy interest is the published SVL immediate payout equivalent. The audited
  fixtures give the applicable annual rates as distinct fixed-band inputs
  from NY DFS's historical Category C, p. 7. This isolates reserve mechanics
  and selection across legacy bands, not recomputation from Moody's inputs.
  The source rate formula is AP&P A-820 ¶¶7(a)(i)(b), 8(b), 9(b). This is a
  model-law benchmark and not a determination of a particular state's adoption
  date. [NY DFS 2025 tables](https://www.dfs.ny.gov/system/files/documents/2025/07/TableAthroughHRates2025.pdf#page=7)
- For 2018–2025, the VM-V non-jumbo rates are the 32 rows of `vmv_rates.csv`,
  transcribed from tab 2 (Non-Jumbo Rates), rows 6–9, in the annual NAIC
  workbooks. The 2018 Q1 D cell equals the starter's example. VM-V §1.B.1
  and §1.C specify the bucket and quarterly rate. The rules appeared in legacy
  VM-22 before their move to VM-V. The arithmetic producing the published
  rates from spreads and expected defaults is not tested. [NAIC rate workbooks](https://content.naic.org/pbr_data.htm)
- We use the issue month as the premium determination month under VM-V
  §1.C.2. There is no earlier commitment in the fixtures. A commitment in a
  different quarter could change the locked-in rate. Sample ages are
  assumed not to straddle an age-last vs. age-nearest bucket boundary. We use
  the tabulated rate bucket for the regular schedule and treat the featured
  refund and return-of-premium obligations as ancillary for bucket selection.
  A decision that the dissimilar payments are material would require a separate
  fit-to-duration test under §1.B.1.c. [NAIC 2026 Valuation Manual](https://content.naic.org/sites/default/files/pbr_data_valuation_manual_current_edition.pdf)
- Legacy rate classification is implemented for these regular-payment
  fixtures only. AG IX ¶¶1–3 set the statutory classification tests, not a
  universal 13-month rule. All pre-2018 fixtures are monthly level contracts
  already in payment. The featured contract is deferred more than 13 months,
  and its quarterly VM-V basis supersedes the pre-2018 rate rules.
- Mortality tables are Annuity 2000 on 2012 and 2014 issues and 2012 IAR
  from January 2015 per AP&P A-821 ¶¶10–11. The latter grades the
  2012 IAM period table with Scale G2 by attained age and cash-flow calendar
  year and rounds the annual probability once to the nearest millionth under
  ¶¶13–14. The voluntary diagnostic `--unrounded-q` skips only that step.
  We use issue age in attained-age increments on policy anniversaries, and
  uniform distribution of deaths using the current calendar year's annual
  probability within the year. Moving the cohort year at an anniversary rather
  than at January 1, using constant force, or not rounding changes survival
  and claim weights.
- Reserve cash flows are valued under A-820 ¶15. In-force premium was already
  paid before the close, so no future net premium is deducted. A first-of-month
  annuity payment is taken with zero elapsed time from the prior month-end.
  Projected benefits have mid-month cash timing but that does not determine
  the statutory payment timing. Discounting regular payments from mid-month
  instead lowers their opening present values. The independent certain-only
  hand check tests the first payment's inclusion and this timing explicitly.
- The US statutory overview §4 explicitly includes future refunds and deferral
  death benefits. Its payout overview §4 puts their statutory payment at
  policy-year-end. The rebuild assumes ROP interest accrues to death at the
  month's midpoint, then discounts the resulting amount from the year end.
  Accrual to month-end or to policy-year-end instead raises the provision.
  Premium repayment is on the death that ends payments, which is last death
  for the featured joint-life form. Treating it as a first-death guarantee
  would increase the provision. All deferred benefits have zero surrender
  value.

## Reconciliation additions

The opening figures above are the original independent, cash-flow-calendar-year
benchmarks. The default rebuild now holds the mortality rate corresponding to
the calendar year of each policy anniversary until the next anniversary. The
2012 IAR annual rate is still rounded once to the nearest millionth. VM-M
§1.J.2 and A-821 ¶¶13–14 set the annual formula but do not specify how to
rebase fractional mortality when January falls within a policy year. The
statutory overview describes a within-year convention but does not identify
which calendar year's mortality serves the whole policy year. Use
`--cashflow-calendar-q` to restore the original January reset.

The engine's projection details publish the cash-flow mortality basis,
not the valuation mortality rates. Its policy summary and log identify the
statutory valuation band, not independent per-life mortality table identifiers.
No statutory net premium, unit reserve by annuitant state, component PV, VM-V
bucket, bucket reference period, or rate key is emitted. There is no competing
reserve candidate on the configured rates. Reserve per surviving contract
can be derived from the published total and projected counts where nonzero.

To tie the values, run the generator with `--manual-deferred`, which supplies
the independently sourced 2025 Q3 bucket D rate of 5.25% only as a fixed
deferred input. The VM-V formula alone leaves the featured deferred income
annuity unvalued, and the deferred-rate slot will not accept the VM-V formula.
The manual run is a dollar check, not a test of the engine's VM-V bucket
selection on the featured record.

```sh
work=/tmp/reserve-audit/payout_annuity
python fixtures.py "$work/workaround" --manual-deferred
actuarigo -projection "$work/workaround/projection.yaml" -detail all -seriatim \
  -nonforfeiture none -financials none -out "$work/reconciled-engine" \
  > "$work/workaround.log" 2>&1
python rebuild.py
python compare.py "$work/reconciled-engine" "$work/workaround.log"
```

The core tally includes one line per opening/month-end reserve and four opening
fields per record: reported band, rate, guideline classification and first
payment month. The separate contextual tally checks inputs, the alignment of
calendar closes, projected state counts, scheduled payment while in force,
and derived reserve per surviving contract. Projected counts used as reserve
weights are supplied rounded to ten decimals. The comparison bounds their
contribution to the least significant digits of the weighted reserve instead
of treating that rounding as a model difference.
