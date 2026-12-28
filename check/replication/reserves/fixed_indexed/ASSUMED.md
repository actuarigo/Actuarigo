# Fixed indexed annuity | Independent CARVM rebuild

These calculations have not been vetted. Do not rely on them for valuation reporting.

## Inputs and invocation

Run from the repository root. The fixture generator uses the tracked starter in-force data and projection assumption examples. It writes new files to a destination without changing the starter.

```sh
python3 check/replication/reserves/fixed_indexed/fixtures.py /tmp/reserve-audit/fixed_indexed/fixture
python3 check/replication/reserves/fixed_indexed/rebuild.py --opening-only --out /tmp/reserve-audit/fixed_indexed/opening
python3 check/replication/reserves/fixed_indexed/rebuild.py --inputs check/replication/reserves/fixed_indexed/nonreserve
```

The last command expects normalized files named `typical.csv`, `featured.csv`, and optionally `cohort.csv` from an engine run. The reserve-free snapshots used for the committed calculations are included in `nonreserve/`. Their columns are `id,month,count,minimum_cash_value,cash_value,av_INDEX,av_FIXED,av_LONG,return_INDEX,return_LONG,rate_INDEX,rate_LONG,rate_FIXED,elapsed_INDEX,elapsed_LONG`. Count is exposure at the state date. Everything monetary is per policy. Month zero is opening, later months are at end of month. Opening fields may be provided and otherwise come from the in-force file with the modeled payable cash value. After maturity, missing rows are filled as zero counts. Positive-count EOM rows require each held strategy's account value. Cash payable and minimum cash value should be supplied where available. Current caps, fixed declared rates, months elapsed and term returns can be supplied or calculated from the fixture and the two deterministic index paths. Never give this script an engine reserve. Each case's main CSV contains one row per candidate per selected valuation point. The extra options CSVs show the separate installment prices and resulting account values by stream and strategy. Reserve columns repeat across candidates and should be deduplicated by record and month for reserve-specific comparisons.

- **Typical.** Starter record `X0000000`, amount and issue data unchanged. The starter account uses an option-budget-as-credit strategy, which the [US statutory document](../../../../docs/actuarial/us_statutory.md) lists as not valued. Replacing that one strategy with annual point-to-point capped crediting permits the test. Other covered terms remain representative of the starter. The index path is illustrative and used only for observed returns and projected cash flow states.
- **Featured.** Starter-derived record `AUD_FIA_FEATURED`, same total opening value but split over two capped strategies with 12- and 24-month reset clocks and a fixed account. It adds nonzero floors, observed returns with opposite signs, current-term caps different from renewal caps, partial withdrawals, a policy fee, and market value adjustment with signed limits. It includes free withdrawals, minimum cash value, the purchase guarantee, and maturity. It does not cover a lifetime income rider or change in fund. Combining the rider with this record's maturity is prohibited in the FIA overview §6. The rider is tested on deferred annuities, separately. Alternative FIA index crediting shapes are not tested.
- **Cohort.** 25 starter records stratified by 2019–2025 issue year and by sex, and selected at different issue-age percentiles, with the same cap substitution. All use FIA7 and there is no separate risk-class field in the starter FIA layout. The supplied starter has only that plan for this product, and the chosen valuation mortality table is not differentiated by risk class. Issue-year rate bands are deliberately distinct and synthetic beyond the first band; they exercise selection but are not a validation of prescribed rate tables, duration rate formulas, or different mortality tables. Both long cases cover the 60-year starter projection with zero reserves after exposures terminate.

## Basis, mapping and judgment

The regulation used is the NAIC AP&P Manual (2026) local copy, AG 35 (Attachment 1, CARVM-UMV, steps 1–4) and AG 33 (Definitions ¶2–3 and Text ¶1–7). The local source paths are `naic/app/2026/ag-35.md`, `naic/app/2026/ag-33.md`, `naic/app/2026/app-a-820.md` (¶15), and `naic/app/2026/ag-41.md` (Background). The treatment of deductions also uses [Model 805 §4(A)(1)(a)](https://content.naic.org/sites/default/files/model-law-805.pdf#page=3). It also uses the repository's US statutory document, FIA product overview §2–4, and limitations page. The publicly shipped IAM file identifies the source as the Society of Actuaries' mortality table collection. The rebuild shares no code with the engine and takes no engine reserve.

| Topic | Treatment and what a different choice changes |
|---|---|
| Interest and mortality | Issue-year fixed rates read by the three fixture bands; annual effective surrender rate and separate annual effective Plan A rate for death and annuitization. Static 2012 IAM period ANB, with its sex and attained policy age dimensions. No G2 factor for the FIA valuation basis; IAM appears separately as the guaranteed contractual purchase table at 1.5%. Projection decrements only affect count, not valuation mortality. |
| Option pricing | [FIA product overview](../../../../docs/actuarial/products/fixed_indexed_annuity.md) notes the call-spread decomposition, while AG 35 Attachment 1 permits a suitable pricer. Use a closed-form Black–Scholes price on index level relative to original term baseline. Continuous 4% risk-free and 20% lognormal volatility, zero dividends. For future terms start at a fresh baseline. Value above floor is carried to the term end using the benefit-specific effective valuation rate. |
| Fund and reset dates | Indexed floors treated as term rates, earned at reset, including the current stub's entire floor at the first reset. Subsequent reset credits compound on balances. Fixed account takes its current declaration through the remaining one-year guarantee, then its floor. Fee reduces all balances proportionally after monthly credits. Build opening/anniversary points; interpolate between them for projected death values. A benefit-specific exact market price reflecting a nonlinear charge, MVA or minimum can differ from the documented fund proxy. |
| Elections and death timing | Immediate and anniversary surrender and annuitization; only the annual free-share sequence followed by either, separately, as described in the docs. At the terminal election date free share is not taken in addition to the full benefit. Maturity, if reached within the configured horizon, has a separate candidate. Deaths are valued each month using constant-force conversion of policy-year rates, at the midpoint, with surviving exposures used for electives. Annual death timing or uniform distribution instead changes the death and survival parts of the PV. |
| Market value adjustment and minimum | Payable cash floor uses supplied cash value if available, or the product formula with the starter five-year curve plus 1.5% and the 2.7% contract reference, subject to bounds. Future surrender candidates ignore the adjustment (the zero choice); projecting the current or favorable adjustment would change those candidates. Future minimum cash value grows at 1%, with free withdrawals credited by dollar-for-dollar reduction and a floor at zero. Where the projected state is missing its minimum, minimum is estimated by rolling forward at 1% and deducting the modeled partial withdrawal inferred from the preceding state at midmonth. There is no modeled partial withdrawal for the typical case. |
| Immediate cash and preferential purchase | The current payable cash floor is not the same as a zero-MVA immediate surrender candidate. AG 33 ¶6 also calls for a floor when unknown preferential current purchase rates are guaranteed. The fixture preserves the starter clause, and takes the maximum permitted 7% expense allowance on that separate floor. The documentation does not specify how the allowance is chosen. |
| Gaps | The enumeration follows the documented cap of three prospective years, no future valuation considerations for the single premium contracts, and the documented limited partial-withdrawal pattern. No partial annuitization, flexible-premium accumulation, rider, option-average pricing, exact adjusted benefit option price, certification, or VM-22. Variances in these uncovered items are not results of this rebuild. |

## Comparison with the engine

The commands and choices above describe `rebuild.py`, the calculation made from the regulations and the documentation alone. The
fixture generator connects the generated index levels to the projection.
`rebuild.py` is useful for sensitivity, not as a second
measurement of the same engine conventions. `reconcile.py` follows the engine on the conventions below, and is not independent on them. For the engine-aligned comparison:

```sh
audit=/tmp/reserve-audit/fixed_indexed
python3 check/replication/reserves/fixed_indexed/fixtures.py "$audit/current"
for case in typical featured cohort; do
    actuarigo -projection "$audit/current/${case}_projection.yaml" \
        -out "$audit/engine/$case" -detail all -nonforfeiture none -financials none
done
python3 check/replication/reserves/fixed_indexed/reconcile.py \
    --engine "$audit/engine" --out "$audit/tie"
```

The per-line reserve setting in each generated projection (`reserve_method:
us_stat` and its `statutory_basis`) enables the statutory basis. To separate
projection states from valuations physically, make a second copy of the
generated projections and remove the line-level `reserve_method:` and
`statutory_basis:` settings. Run those to a separate folder such as
`/tmp/reserve-audit/engine-only/fixed_indexed-$case`, and pass
`--nonreserve-engine /tmp/reserve-audit/engine-only` to the comparison.
The committed comparisons use that separate input.

- The table in US statutory §4 gives the forward on an annual-effective basis.
  `rebuild.py` uses a continuous option rate instead. The aligned option
  uses annual-effective risk-free interest, priced on the specific benefit
  in AG 35 Attachment 1, steps 1–3, including surrender charges and minima
  where applicable. The market value of the difference above the guaranteed
  benefit floor is discounted from the benefit date. An affine payoff
  needs only expectation. When a capped credit can cross a strike, the
  one-term call has a closed form, with later resets integrated over bounded
  probability cells. The comparison keeps separate account points instead of
  compressing the grid. Nonlinear benefit minima near depletion and grid
  convergence are not separately validated.
- The valuation stream uses policy anniversaries, with deaths paid at the
  end of the interval on that endpoint's death benefit, a constant-force
  first stub and an attained-age mortality schedule. This replaces the
  monthly death timing in the alternate rebuild. Immediate annuitization
  is tested at an anniversary, and the AG 33 purchase-rate floor uses a 7%
  expense allowance by default when applicable.
- For the featured record the method values each strategy on its own, using
  the same opening shares of the cash value, minimum and fee, then adds the
  separate maxima. The typical and cohort contracts have a fixed account
  and one indexed account and are tested together. The annual free withdrawal
  reduces the future minimum proportionately to the withdrawal share when a
  fund remains, instead of the dollar-for-dollar rule of `rebuild.py`. The
  reserve, rather than each candidate, is interpolated from opening,
  anniversaries and the last live point. Actual payable cash and the
  applicable purchase-rate floor are then applied at each month-end.
- For the aligned run with a market value adjustment set to zero in the
  streams, the exact anchors include a surrender value without that
  adjustment. The actual payable surrender value, with the adjustment, is
  checked separately. The projection's fixed-strategy credit in effect at
  the valuation point and the original term's current cap and actual
  return determine the relevant guarantees.
- `*_tie.csv` compares final reserves, reported binding durations, and
  opening band labels. `*_anchor_candidates.csv` gives the Python
  intermediates. The engine does not publish the candidate PVs, option
  marks, guarantee or discount-rate selections, mortality used by the
  reserve basis, or opening binding stream as separate comparable fields.
  A mortality table printed for the projection is not an output from the
  reserve calculation.
- Mandatory maturity: at maturity the surrender stream pays
  the contractual maturity benefit, the account or the minimum, with no
  surrender charge and no market value adjustment, discounted as the
  surrender stream is. The separate Plan A maturity
  stream of `rebuild.py` is only a diagnostic (`rebuild.py --separate-maturity-stream`,
  `reconcile.py --without-maturity-benefit`). `maturity_stress.py ACTUARIGO OUT`
  runs the typical record with maturity at age 74, inside its surrender
  charge, and writes `maturity_stress_comparison.csv`: the engine, this
  aligned rebuild and `rebuild.py` as a control. AG 33 does not settle here
  whether a mandatory maturity is valued as an elective benefit (the
  surrender rate) or a non-elective one (Plan A); the engine's rule is the
  former. On the stress record the engine gives $154,258.17 and the `rebuild.py` control
  $154,260.27. With Plan A at maturity (`maturity_stress.py ACTUARIGO OUT --before-act13`)
  the control gives $153,989.30, which is $268.87 below the engine.
- A maturity after the horizon: when mandatory maturity comes
  after the `stream_horizon_years`-th anniversary, the grid runs on to the
  last anniversary before maturity, in both builds (`--without-maturity-grid`
  stops it at the horizon). A grid that long resets the indexed
  account up to 37 times; above 4,000 account points `reconcile.py`
  merges them into 500 log-spaced buckets, each kept as at most two points
  with the bucket's mass, mean and variance. The three-year grids never
  reach that size and stay exact. On these fixtures the merge moves no
  reserve at all, even at 10 buckets: the binding streams' option strike
  is the guaranteed floor fund, which no account point is below, so only
  the mean of the account distribution matters and the merge keeps it.
