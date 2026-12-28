# Fixed deferred annuity CARVM

These calculations have not been vetted. Do not rely on them for valuation reporting.

## Reproduction

Run `python -B fixtures.py /tmp/reserve-audit/fixed_deferred/fixtures` from this directory.
The input manifest gives the record-level fields and exact 25-record selection. The
valuation date is December 31, 2025. The two full paths have a valuation-date row
and 720 month-end rows. Cohort records have only a valuation-date row.

Run `python -B rebuild.py --help` for the four non-reserve data flags. Each supplied
directory can contain `opening_nonreserve.csv` with ID, policy count, per-policy
account value, aggregate cash value payable and minimum cash value, and for projected
records `<ID>_cashflows.csv` with monthly detail. Read the input provenance on each
output row. `documented_input_projection` is a stand-in, not a tie to engine
cash flows. `engine_nonreserve` means the account value, credited rate, count and
cash value payable are taken from the supplied engine file. Minimum cash value and
rider base are taken from normalized columns if supplied, otherwise rebuilt from the
fixture assumptions. `opening_nonreserve` takes the opening values furnished by the
engine. At a renewal, use the credited rate applicable to the next month. If next
month's rate is unavailable, use contractual renewal inputs.

The optional `--candidate-out` produces a separate long-form candidate ledger,
including discounted death benefits, interim withdrawals or account-funded rider
income, and terminal or insurer-funded benefit values. The three primary CSVs
contain the complete list of candidates as `family@months:dollars` by row, and a
separate maximum for each family. An empty maximum means the feature is unavailable.
When no contracts remain, the reserve and its aggregate are zero, and no hypothetical
candidate ledger is embedded. Compare per-policy values before weighting unless the
engine exposes only aggregate values. Dollar tolerances should be applied before any
further presentation rounding.

## Fixture basis

| Case | Contracts and basis |
|---|---|
| Typical | Starter `F0000000`, single premium, 60-month guarantee, Plan C surrender at 4.25%, Plan A death and annuitization at 5%, generational 2012 IAM with Scale G2. |
| Featured | Synthetic `FDA-MVA-GLWB` combines a renewing 60-month MVA, free partial withdrawals, minimum cash value and a single-life income rider. Same mortality and fixed valuation rates as the typical case. |
| Cohort | Seventeen spread across starter issue years and sexes, plus eight synthetic contracts from 2000–2025 on a three-year guarantee with charges of 6%, 4%, and 2%. Synthetic issues before 2012 use static Annuity 2000, surrender 4% and Plan A 4.75%. Later synthetic issues use generational 2012 IAM with G2, surrender 3.75% and Plan A 4.50%. These are distinct test bands, not representations of a state's rules. FDA has no risk-class input to vary. |

The purchase table is static 2012 IAM with a 1.5% purchase rate. The surrender and
Plan A valuation rates are fixed as in the starter and stipulated for synthetic
bands. Consequently this exercise checks band selection, not the Moody's reference
series, the formula rate, or change-in-fund weighted rate histories. Those are not
used by the selected bands. No formula in this script relies on a citation from memory.

For the featured record, the current 6% declaration resets to 3% in projection with
a 1% contractual floor for future guarantee streams. Cash surrender takes 10% free
of adjustments. The surrender charge runs 7%, 6%, 5%, 4%, 3% by policy year. The
market rate is 3%, the contractual MVA bounds are −10% and +10%, and the future
surrender streams take the favorable bound. The minimum cash value starts at
\$93,000 and grows at 1%. The guaranteed fund takes a \$60 annual policy fee.
The income base starts at \$150,000, rolls up 5% annually with an annual ratchet
before starting income, charges 1% of the benefit base per year, and allows income
at 6% of the base at age 65 and older. The model point stays unexercised in the
supplied projection, but anniversaries from the first eligible age are tested as
100% exercise in the reserve. Mixing actual utilization states in a single monthly
source row would require separate in-force counts and per-policy account and rider
fields for each state.

## Regulatory and documentation basis

- NAIC AP&P (2026), Appendix A-820 paragraphs 6–10 and 14, and Appendix A-821 for
  valuation table recognition. The published standards specify rate mechanics. The
  illustrative starter and test bands deliberately supply fixed assumptions.
- Actuarial Guideline 33 Definitions 2–3 and Text 1, 2A–C, and 3–5 for incidence,
  candidate integration, benefit-specific interest, and the GLIB split. The fixed
  purchase basis implements Text 2B. Text 6 does not apply because the fixtures
  do not promise a preferential future purchase rate.
- Model 805 and Actuarial Guideline 41 II–IV for minimum benefit treatment in the
  future guaranteed fund. The one modeled minimum rate is fixed. Future rate
  redetermination is not tested.
- Repository US statutory, “Fixed deferred and fixed indexed annuities,” steps
  1–5 and known limitations, and the fixed deferred annuity overview, sections 2–4,
  give the projected and guarantee-path conventions referenced in the source.

## Choices and consequences

- Issue dates are moved to the first of their month, with that first month's
  premium already paid on all records. Policy anniversaries are at the month-end
  before the issue-month anniversary. The new policy year's surrender charge
  applies to an election then. Deferred mortality uses a constant force over
  each year of age, with a calendar-year G2 exponent at the month in question.
  A cohort-year exponent locked at each birthday, or beginning-year mortality
  without adjusting after a January crossing, can change the death and survival
  legs. Death payments are timed at mid-month and discounted at Plan A.
- The current declared rate is used to the end of its remaining contractual
  guarantee. Future guaranteed periods take the floor rather than a renewal
  projection. Applying projected renewal rates would overstate guarantees when
  those rates exceed the floor. No guaranteed future premium consideration is
  payable. No maturity age is supplied by any fixture.
- Immediate surrender uses the actual cash value payable, while future surrender
  estimates use the band's chosen MVA value. The favorable cap is not assumed
  on the precise guarantee boundary, when the elapsed guarantee's adjustment
  is zero. Applying the cap at those dates raises those candidates. Inforce cash
  values stay separate so that the floor cannot lower a reserve. The current
  MVA estimate treats remaining years exactly as whole months divided by twelve.
- Free partial withdrawals are 10% of the fund at each prior anniversary, excluding
  the current valuation instant, and reduce both the fund and the minimum cash
  value. Electing a different timing or combination of partial or full exercises
  can change the reserve. This one-pattern search and the 30-year look-ahead
  are the documented limitations, not tests of every possible contractholder path.
- Annuitization buys one dollar of whole-life annual due income per dollar of
  guaranteed fund divided by the guaranteed purchase factor. Multiply by the
  valuation annuity-due factor and survival to the election date. This values
  the purchased annuity for life, not only to the search horizon. Alternate
  life-contingent forms, underwritten ages, preferential future purchase rates,
  and joint lives are not present.
- The rider candidate combines ordinary death benefits before election, the
  residual fund on death after election, account-funded income discounted at
  the surrender rate, and insurer-funded income discounted at Plan A. Deferred
  mortality is applied before monthly rider payments. Monthly rider fees are
  deducted before income and the elected base is frozen. The income candidate
  is projected within the 30-year stream horizon. Including income continuing
  past that horizon would add a tail and can change the winner. There is no
  re-election, cessation, health waiver, rate-dependent roll-up, joint rider,
  or immediate exercise for the inactive rider. These candidate conventions
  and noncomparable alternatives should be assessed before classifying a break.

## Conventions aligned with the engine

The choices above were made from the regulations and the documentation alone. Where a point
below differs, the calculation follows the engine, and is not independent on it. The
CSV files hold the aligned calculation. To regenerate from the same
fixtures, run `python3 -B reconcile.py PATH_TO_ACTUARIGO NEW_OUTPUT_DIRECTORY`.
The driver runs the engine, isolates an explicit list of non-reserve values
for the rebuild, and then compares the rebuilt CSVs to the published reserve
fields. Synthetic valuation-basis files are also fixture templates. The rebuild
never reads an engine reserve or derives an input from one.

- Generational rates follow the issue cohort's calendar year at the beginning
  of the policy year. The rate is held for that year and rounded per million.
  In the valuation streams, mortality over the initial stub uses constant force.
  Deaths in each interval take the benefit and discount at its endpoint, unlike
  the monthly projected cash flows.
- For reserve roll-forwards, guaranteed interest is credited for the full month
  before the policy and rider fees. The free annual withdrawal reduces the rider
  base proportionally in this fixture before fees continue. The engine tests the
  next 30 anniversaries and the initial observation, not 360 equal monthly
  benefit points. Annual annuitization purchases use the account fund, not the
  separate cash-surrender minimum.
- A renewing MVA is evaluated on the new period at a renewal anniversary. The
  selected MVA reading also applies to the grid's valuation-date candidate, and
  the actual current cash value is applied as a separate floor. The present
  value of the lifetime rider binds at opening, so neither of these MVA
  choices changes the featured opening reserve.
- A 5% roll-up with no number of years entered produces no roll-up, not an
  unlimited roll-up. The fixture's first withdrawal-percentage row, 6% at
  age 65, also supplies the rate below age 65. The fixture has no separate
  minimum income-start age. The first available anniversary is therefore
  eight months from valuation, not twenty. No projected lives exercise because
  projected utilization is set to zero.
- An owner already eligible for lifetime income may also start it at the
  valuation point: that stream is valued like a
  record already withdrawing there, on the in-force benefit base (the
  contract ratchets only on anniversaries), with the first payment, for the
  stub, at the next anniversary. After income starts, death pays the
  greater of the fund and the minimum cash value while the fund lasts; each
  guaranteed payment cuts the minimum dollar for dollar and exhaustion ends
  both. `rebuild.py --without-valuation-start` and
  `--without-income-minimum` size each rule; on the featured record the
  start at the valuation point binds and the minimum never does.
- Lifetime income is taken annually in arrears in CARVM, unlike monthly
  experience cash flows. After the last modeled anniversary, a life annuity
  in arrears at the Plan A rate values the remaining rider payments. The
  discontinued stream horizon does not truncate the already purchased payout
  annuity or the rider's remaining income.
- The valuation convention tests immediate annuitization only at
  issue or a contract anniversary.
  The product overview's unqualified reference to annuitization at the
  valuation date would read more broadly. The alternate can be calculated
  with `rebuild.py --off-anniversary-election`; it does not bind in any of
  the tested records.
- Month-end account values use the projected per-policy values or an aggregate
  divided by survivors. For very sparse tails, survivors are reconstructed
  from the aggregate and per-policy cash value when both are published so the
  detailed output's rounded counts do not dominate a one-cent-per-policy
  comparison.
