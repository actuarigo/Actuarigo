# Model 830 clean-room rebuild

These calculations have not been vetted. Do not rely on them for valuation reporting.

Run from the repository root with Python 3.9 or newer. The code uses only the standard library.

```sh
PYTHONDONTWRITEBYTECODE=1 python check/replication/reserves/term_830/rebuild.py \
  --model-inputs /tmp/reserve-audit/term_830/model
```

This writes three per-policy CSVs beside the script and exports a standalone
`projection.yaml` and its fixture inputs to the requested directory. The export
uses the starter's term layout and experience assumptions by absolute path.
It does not attach a reinsurance treaty and does not require a separate
financial-statement or statutory reporting plan to request the product reserve.
The import, command flags, and matching engine outputs are for the reconciler
to verify. No Go source, tests, internal specifications, other check files,
or engine reserve outputs were opened during the rebuild.

## Cases and how to align them

- `typical.csv` uses the starter's T0000000 T20 face and annual premium.
  There are no starter term policies eligible for Model 830, so the issue date
  is moved to February 2019. The valuation date is December 31, 2025.
- `featured.csv` uses the starter's T0000002 T10P face and guaranteed
  renewable scale to age 95. The issue date is moved to November 2016 to put
  the close just before the first premium jump. The annual premium is split
  into quarterly installments, and the reserve uses the mean, the deferred
  premium asset, deficiency, and the 1% segmentation tolerance. The same
  starter current scale still drives projected policy cash flows, but is
  deliberately not used as the statutory guaranteed scale.
- `cohort.csv` has 25 synthetic contracts at the close. The cases vary issue
  years, months, ages, plan, sex, risk class, smoking status, premium mode,
  guarantee duration, and amount. The plans include limited pay, term to
  age, renewable term, and graded death benefits.
- T830-25 has a synthetic guaranteed anniversary cash value of 5,500 at
  durations 9–11, zero at all other anniversaries, without a first-year
  surrender charge. This exercises the Section 6D floor at an in-force
  date before the cash value is available. The reconciled export attaches
  the schedule in its own line, so it does not apply to any other record.

`fixtures.json` reproduces the exact in-force inputs plus the Section 6D
override. `annual_ledgers.json` shows the full underlying policy-year schedule
even for the valuation-date-only cases. It gives annual guaranteed gross,
q, face and benefit amounts, every mortality and premium ratio test, net
premiums before and after the deficiency cap, and segment and unitary
benefit and premium present values. In the ratio tests each tuple is gross
premium ratio, adjusted mortality ratio, and whether a new segment starts in
the next year. Segment boundaries are durations in completed years, with
exclusive ending duration in the zero-based annual premium vectors.

`projection_month=0` is the December 31 close. Other rows are month-ends
through expiry, inclusive. There is no value after expiry. The CSVs contain
dollars per surviving policy and do not multiply by projected policy count.
Experience premium and face cash flows and policy counts are not inputs to
the reserve formula. If an engine line is in expected dollars, divide by the
corresponding surviving policy count when nonzero. A row at an exact policy
anniversary shows the next policy year's annual assumptions, even though the
reserve is sampled just before that year's first payment. There are 158
typical rows, 515 featured rows, and 25 cohort rows. The opening comparisons
are 4,426.22 and 1,829.41 before subtracting any deferred asset.

## Sources and elections

- **Authority.** The code cites the [NAIC Model 830](https://content.naic.org/sites/default/files/model-law-830.pdf)
  sections and the corresponding [2026 NAIC AP&P Manual](https://content.naic.org/sites/default/files/publication-app-manual.pdf)
  Appendix A-830 paragraphs. The latter gives the 2001 CSO changes that
  the model PDF does not spell out. The local editions are in
  `/workspace/actuarial-reference/naic/app/2026/` as `app-a-830.md`,
  `app-a-820.md` and `ag-17.md`. Project descriptions used are
  `docs/actuarial/us_statutory.md` §§1–4 and its life limitations, and
  `docs/actuarial/products/term.md` §§2, 3.4 and 4. No regulatory formula
  relies on memory, but the timing and source choices below are open assumptions.
- **Rate selection.** The full guaranteed duration to mandatory expiration
  drives the band, not the length of a segment or remaining coverage. Before
  2000 and VM-20 issues are out of scope. Exact available issue-year/duration
  cells are copied from the starter Table A, which cites NY DFS. The
  [NY DFS published PDF](https://www.dfs.ny.gov/system/files/documents/2025/07/TableAthroughHRates2025.pdf)
  returned 403 when retrieved. Remaining cells deliberately use a synthetic
  June reference series, derived and locked with A-820 ¶¶7–9. They test
  the issue-year and duration lookup, not the actual historical maximum
  rate. The CSV and ledger identify each cell's source. Thus this fixture
  cannot establish whether missing published rates are selected correctly
  when the statutory dynamic input is used. The fixture nonforfeiture rates
  use the documented 125%-and-round formula, including the unusual cash
  test. The fixture deck specifies the linked nonforfeiture formula directly.
  Dynamic valuation interest formulas and fixed valuation interest rates
  are not independently triggered by these fixtures.
- **Mortality.** Use 1980 CSO ANB ultimate through 2003, 2001 CSO ANB
  select/ultimate through 2016, and elect 2017 CSO loaded ANB for 2017–2019
  following the starter's availability of that table. The starter's use of
  2017 CSO as a stand-in throughout its 2009–2019 legacy band is deliberately
  not copied. The older 1980 table is split by sex and smoker class but not
  by underwriting class. On 2001/2017 CSO, use the exact sex/smoker/class
  slice, policy duration up through 25 and then duration 26 at issue age
  equal to attained age less 25. After the first segment, switch to ultimate
  immediately. The optional 1980 ten-year continuation after the first
  segment is not elected. This chooses ultimate 2001 CSO for the tabular
  floor in 2004–2016 and its 2017 CSO ultimate successor in the later table
  election. Taking select mortality in the floor instead changes both its
  value and potentially the winning candidate.
- **Segmentation.** Apply the next gross-to-current gross ratio to the
  guaranteed annual scale per $1,000 contractual face, not the graded claims
  amount. The fee is included, since the renewal fee is not level over the
  whole coverage. Apply the ratio floor of one after the permitted
  tolerance. Use a prospective next-year select rate to test the first
  break, before dropping to ultimate in the following segment. Later
  transitions use ultimate for both years. The level typical record has
  one segment. The featured contract has 22, ending at durations
  10, 26, 28, 30, 31, 32, 33, 34, 38–50 and 52.
- **Premiums and CRVM.** Include future benefits and net premiums in
  all segments, not only the current one. Use the uniform proportion of
  gross prescribed in Model 830 §4H, with no first-year allowance in
  later segments. The project describes later segments as net level,
  which could mean level dollar rather than just no allowance. The
  literal level-dollar candidate and corresponding annual net premiums
  are separately reported. They do not feed the regulatory reserve.
  Choose no optional reserve carry across boundaries under §6A(1) or
  §6A(2). The initial allowance uses the renewal-anniversary annuity
  after the first year and caps the renewal net level premium using
  a newly select life one year older, on the nine-renewal-year arithmetic
  mean of amounts (AG 17). If the first segment lasts one year, there
  is no renewal annuity and the expense allowance is zero. Negative
  expense allowances are held at zero per project documentation.
- **Monthly timing.** Use year-end claim discounting and uniform
  distribution of deaths for the marginal cost of remaining coverage.
  Linearly interpolate nonnegative adjacent terminal reserves. Add
  the unearned piece of an annual-equivalent net premium on paid
  installments for mid-terminal. At an exact anniversary, take the
  terminal reserve before the new premium and no unearned premium.
  For a partial-year mean reserve use the full annual unearned reserve,
  with an asset equal to the annual-equivalent net premium in wholly
  deferred installments, no interest discount on that asset. The
  documentation says an asset exists but does not prescribe the
  interpolation or deferred premium formula in detail. A mean
  tabular floor covers through the next anniversary, not the next
  modal payment. A mid-terminal tabular floor covers through the current
  modal period only, treating each paid-to date as its end. A month-end
  on a modal boundary has no remaining fraction of the paid coverage.
  A different choice of timing or annual/mode convention can affect
  opening amounts and precedence, even when annual numbers tie.
- **Basic, deficiency, and cash floors.** Ties favor segmented over
  unitary, then unusual cash, then tabular. Select the deficiency method
  on the segmented vs. unitary competition before miscellaneous
  floors per §6B, but calculate the excess over the held basic reserve.
  Recompute the winning method with each minimum-basis net premium
  capped at guaranteed gross. There is no X-factor election in these
  fixtures. Both basis mortalties and valuation rate are unchanged
  by deficiency. An election changes first-segment deficiency mortality,
  premium expense allowance and net premiums, and can change the
  shortfall. Qualification testing of X factors is disclosed as not
  supported. The verified cases use no guaranteed changes imposed after
  issue, attained-age YRT exemption, return of premium, accelerated
  benefit, rider, or optional cash value reserve carryover. Use the
  separate Section 6D floor calculation after the statutory unusual
  increase test. Linear interpolation of annual cash values is assumed
  for T830-25. No cash flows from base policy surrender enter the
  prospective premium equivalence calculation.
- **Component display.** The candidate columns are balances before any
  deferred premium asset. Signed segment components show the future
  death benefits less net premiums at adjacent anniversaries, plus
  unearned premium in the active segment. If a negative full terminal
  reserve is floored at an anniversary, this floor is not distributed
  into components. The per-segment amounts can therefore sum below
  the displayed segmented candidate before that floor. Section 6D
  cash values common to successive windows are matched at the boundary
  in premium determination, not added twice as cash flows.

The script checks that every segmented and unitary net premium schedule
recovers its target present value and that candidate attribution reassembles
after the terminal floor. The clean-room checks are not comparisons to
engine output. No reconciliation is claimed here.

## Reconciliation

The initial statutory calculations above remain available as the default CSVs.
The fixture exporter now attaches the unusual cash schedule to T830-25 in its
own projection line and explicitly requests the featured deferred premium
asset. The documentation names the mean convention without providing the
formula, does not describe its asset when the tabular floor binds, and does
not say whether to prorate tabular cost or recalculate at a fractional duration.
The replay adopts the executed choices. Its first-year allowance uses the
configured CRVM renewal premium, reduces the first-year net premium and
uses the segment's renewal benefit average for the allowance cap. The default
statutory alternative retains the uniform percentage applicable to the initial
segment under A-830 ¶11. The alternatives are not implied to be equivalent.

Repeat the current fixture run and comparison from the repository root.
The engine output folder need not be shared or committed.

```sh
D=check/replication/reserves/term_830
A=/tmp/reserve-audit/term_830
PYTHONDONTWRITEBYTECODE=1 python "$D/rebuild.py" --model-inputs "$A/model" \
  --replay-output "$A/replay"
actuarigo -projection "$A/model/projection.yaml" -nonforfeiture none \
  -financials none -out "$A/engine" -detail all -seriatim
PYTHONDONTWRITEBYTECODE=1 python "$D/compare.py" "$A/engine" "$A/replay"
```

The replay keeps the configured reserve conventions, including the CRVM
allowance. It now uses the full guarantee duration, mortality ratio floor,
prospective premium deficiency method, and remaining-period tabular minimum
directly. No separate finding adjustments are needed. Opening and monthly
total reserves and the published adjustments are compared.
No per-policy valuation mortality, rate, premiums, individual candidate
reserves or segment boundaries are published in these outputs. Month-end
values without surviving policies cannot supply a per-policy comparator.
