# Endowment replication assumptions and scope

This is an independent base-scenario calculation, not a statement of how the
projection engine implements any undocumented convention. The calculation uses
`docs/actuarial/products/endowment.md` §§1–4, starter inputs for serialization
and their tables for inputs, and `docs/actuarial/us_statutory.md` for the scope
of YRT reserve credit and statutory exclusions. No source implementation, tests,
specs, existing check scripts, audit scripts, or engine output were read. No
accidental exposure to prohibited material occurred during the independent build.

| Item | Assumption | Impact if another interpretation applies |
|---|---|---|
| Endowment-specific inputs | In the absence of an endowment in the starter, the first-pass fixture uses tentative keys for maturity, survival and cash values. The projection reads the same assumptions, layout, in-force and treaty files as the proposed engine run. Binding their representations to the accepted input schema is still required if rejected. | A strict loader can reject a fixture before amounts are compared. Any schema change must preserve the values and design used by the independent calculator. |
| Face growth | Chose monthly compound growth on the face in force as of valuation. Treat growth for a month as applied before that month's death, survival and maturity calculations. Opening cash value uses the face recorded as of valuation. | Could move face-linked cash flows and cash values by about one month of growth (roughly 0.21% in the selected fixture). |
| Return of premium | Reconstruct the full modal-premium history, including a payment due on the first of the current policy month. Compound annual-effective interest to mid-month, even when the general cash flow timing differs. Subtract the actual gross prior survival benefits, since a repayment of loan does not reduce the benefit generated. | A different historical payment or accrual boundary can move early graded/return-of-premium death benefits. In this fixture, the larger of the graded amount and the return of premium governs during the first two years. |
| Cash value and loan | Gross cash values and net exit payments are shown separately. Compare overloan status with the cash value interpolated to the cash flow timing, with no balance-triggered lapse at maturity. Accrue the balance from opening to cash flow, apply recovery, then accrue to month-end on any remaining balance. Do not add the writeoff as a separate cash payment. | The overview does not specify the precise accrual, lapse trigger, or cash reporting timing. Timing moves loan repayments, cash, loan balances and net projected reserve. This fixture is not overloaned and makes two nonzero survival repayments. |
| YRT | The starter treaty demonstrates retention, a death-benefit NAR basis and a per-1,000 rate table. The endowment overview only states that YRT is supported. Assume the ceded amount is gross contractual death benefit before loan setoff less retention, floored at zero. Multiply by actual monthly deaths for claims. Multiply by opening count and one-twelfth of the annual tabular charge per 1,000 for premium. Keep reinsurance separate from direct flows. | Not a documentation-resolved benchmark. Alternative bases, modal timing, or reflecting loans in ceded NAR change ceded premiums, claims and net flows. The US statutory YRT reserve credit uses a separate formula and is not projected. |
| Projection reserve | Use remaining direct net cash flows at cash flow timing, without a floor, re-expressed at each BOM and EOM. The row for month 1 contains the reserve at valuation and opening cash value per policy. | A reserve based on gross exit flows or including ceded flows will differ on the rich policy. No statutory reserve is inferred from this calculation. |
| Alignment after maturity | Retain zero-coverage rows through the model horizon and keep the arithmetic discount factor. Distinguish aggregate gross exit benefit from net cash received by policyholders. | Engine rows or headlining conventions can differ without a difference in the underlying dollars. An alignment should compare like counts or amounts. |

## Cases

- `END_TYP_01` (`end_typ`) is a two-year level endowment with monthly premium,
  default full-face maturity, level death benefit, no surrender value, and
  maintenance expense, acquisition expense on first-year premium and upfront
  and trail commissions. It reaches its contractual maturity in projected
  month 13.
- `END_RICH_01` (`end_rich`) has quarterly premiums that stop before cover
  ends, a three-year / age-43 limit, compound face growth, graded and
  return-of-premium death benefits, a reduction to face death benefits after
  survival benefits, two money-back payments, reduced maturity share,
  interpolated cash values, a loan with survival repayment and exit recovery,
  and YRT. It reaches maturity in projected month 25.
- No riders, dividends, bonuses, pure endowments, horizon surrender, special
  lapse timing, shock lapse or chargebacks are exercised. Riders and
  with-profits arithmetic is not specified in this overview, and the relevant
  feature formats were not established by the permitted starter inputs.
  Separate tax is not configured. The selected `pct_of_premium` is maintenance
  expense as described by the starter. Cash value is schedule-based, with no
  statutory nonforfeiture. No legacy or VM-20 NPR, deterministic or stochastic
  reserves, EBS, assets, statements, or multi-scenario valuation is calculated.

## Reproduction

From the repository root with Python and PyYAML:

```sh
export PYTHONDONTWRITEBYTECODE=1
python check/replication/endowment/fixtures.py /tmp/actuarigo-endowment-audit
python check/replication/endowment/typical.py /tmp/actuarigo-endowment-audit/end_typ/projection.yaml /tmp/actuarigo-endowment-audit/end_typ.csv
python check/replication/endowment/rich.py /tmp/actuarigo-endowment-audit/end_rich/projection.yaml /tmp/actuarigo-endowment-audit/end_rich.csv
```

Standalone checks confirmed 36 rows per policy and continuity of both
in-force count and reserve across months. Deaths, lapses and maturity count
sum to the one opening policy on each case. Only the rich case has nonzero
survival benefits, loan recoveries and YRT. No engine run or comparison was
done by the independent builder.

## Reconciliation after the clean-room freeze

The section above describes the frozen first pass. The current fixture uses
the same economics and the CLI's strict serialization: an `endowment` block,
`endowment.maturity_pct_of_face`, a list of `{policy_year, pct_of_face}` under
`endowment.survival_benefits`, `endowment.face_after_survival_benefit`,
`cash_values.pct_of_face.by_policy_year` and `interpolate`, and a blank
`policy_loans` block to activate the recorded loan. The line explicitly selects
the PV projection reserve. The independent code was aligned after freeze to
the following conventions. Agreement after alignment does not adjudicate
whether a different convention would be preferable.

- Face-linked cash value uses the face at the duration being valued. The face
  step on the first projection boundary is included in the reported opening
  cash value, and the next step is included in each following EOM cash value.
  Death, survival and contractual maturity use the projected month's start
  face instead.
- When both grading and survival reduction apply, grading multiplies the
  reduced death face rather than the unreduced face. ROP still subtracts actual
  gross paid survival benefits and uses mid-month accrual on the direct claim.
- Death, lapse, survival and maturity detail benefits are gross of loan
  settlement. Recoveries are reported in aggregate in `loan_netting` and
  added once to net cash flow. Write-off is a memo item. Exit debt accrues to
  the cash flow timing, but surviving debt accrues through EOM before a
  survival benefit is applied. The independent CSV also retains the net
  payments and exit-level allocation, which have no matched engine detail
  columns and are not claimed as individually verified.
- For this YRT excess layer, NAR is the gross beginning-of-month pre-premium
  death benefit less retention, floored at zero. Ceded claims equal monthly
  deaths times per-policy ceded NAR. Tabular premiums equal beginning count
  times per-policy ceded NAR times the annual rate per 1,000 divided by
  12, and aggregate NAR equals beginning count times per-policy ceded NAR.
- Diagnostics such as age, mortality inputs and mortality rates continue
  after maturity in this detail report with no actual deaths/cash flows.
- The reserve is direct (before ceded flows), includes direct loan recovery,
  and is not floored. The second rich-case run changes only the method to
  `cash_value`, and checks opening and each EOM against in-force cash value.
  The typed zero typical cash value checks as a liability output, but the
  `cash_value` method is inapplicable on its exact input with no explicit
  cash-value schedule or nonforfeiture basis.

## First comparison and final coverage

Both policies tie in the final run across all 36 projected months. The
typical case ties 56/56 Tier 1, 2/2 Tier 2 and 12/12 diagnostics. The rich
case ties 68/68 Tier 1, 4/4 Tier 2 and 12/12 diagnostics. Those Tier 1
denominators include all-zero and derived lines (24 and 38 nonzero,
respectively). The maximum dollar gap is $0.0000004771 due to printed
precision. No confirmed ENGINE finding. A literal reading of the graded
formula is wrong for a design that also reduces its death face.

The table is computed from the frozen first normalized comparison. Difference = independent minus engine, divided by the absolute engine line for % (not a size relative to policy face). M0 is valuation/opening. Currency values are expected totals for exactly one opening policy; per-policy values are labeled. For a homogeneous block scaled by K opening policies, expected total-dollar and count rows scale by K while per-policy and percentage figures do not. Rates use a separate 1e-7 diagnostic tolerance and not the $0.01 cash tolerance.

### end_typ

| Line | First | Independent | Engine | Delta | % of engine | Cause |
|---|---|---:|---:|---:|---:|---|
| `qx_annual` | 14 | 0 | 0.0004268578 | -0.0004268578 | -100% | post-maturity diagnostics continue |
| `qx_monthly` | 14 | 0 | 3.55784e-05 | -3.55784e-05 | -100% | post-maturity diagnostics continue |
| `attained_age` | 14 | 0 | 42 | -42 | -100% | post-maturity diagnostics continue |

All lines not listed already tied on the respective case’s frozen first comparison.

### end_rich

| Line | First | Independent | Engine | Delta | % of engine | Cause |
|---|---|---:|---:|---:|---:|---|
| `opening_cash_value` | 0 | 44000 | 44090.6328 | -90.632796 | -0.20556% | boundary face |
| `net_cash_flow` | 1 | -95.88550228 | -96.44467378 | +0.5591715 | +0.579785% | boundary cash value changes lapse payment |
| `pv_net_cash_flow` | 1 | -95.79761381 | -96.35627277 | +0.55865896 | +0.579785% | discounted lapse-payment difference |
| `cash_value_per_policy_eom` | 1 | 48098.87214 | 48197.94794 | -99.075801 | -0.20556% | boundary face |
| `cash_value_inforce_eom` | 1 | 47808.19209 | 47906.66914 | -98.477048 | -0.20556% | boundary face × survivors |
| `gross_surrenders` | 1 | 24175.56009 | 24176.11927 | -0.5591715 | -0.00231291% | boundary face changes lapse payment |
| `projection_reserve_eom` | 1 | 133040.835 | 132948.0882 | +92.746766 | +0.0697616% | future lapse, grading and loan differences |
| `loan_balance_eom` | 1 | 5967.818404 | 6047.942616 | -80.124212 | -1.32482% | survival recovery after full-month accrual |
| `gross_lapse_payments` | 1 | 271.4640507 | 272.0232222 | -0.5591715 | -0.20556% | boundary face changes lapse payment |
| `ceded_nar_bom` | 1 | 17626.5068 | 17581.39653 | +45.110268 | +0.25658% | pre-premium BOM death-benefit base |
| `net_of_reinsurance_cash_flow` | 1 | -96.23368367 | -96.79196378 | +0.55828011 | +0.576784% | direct lapse payment and YRT base |
| `projection_reserve_bom` | 1 | 132649.5229 | 132557.6744 | +91.848529 | +0.0692895% | future lapse, grading and loan differences |
| `death_benefit_per_policy` | 2 | 36148.46096 | 32533.61486 | +3614.8461 | +11.1111% | grading applies to reduced face |
| `gross_death_benefits` | 2 | 0.8980953371 | 0.8082858034 | +0.089809534 | +11.1111% | grading applies to reduced face |
| `loan_repayment` | 2 | 23.02888542 | 23.33807232 | -0.3091869 | -1.32482% | prior survivals change carried loan balance |
| `ceded_death_benefits` | 2 | 0.6496489819 | 0.5598394482 | +0.089809534 | +16.042% | reduced grading flows to ceded NAR |
| `yrt_premiums` | 2 | 1.275264046 | 1.098967503 | +0.17629654 | +16.042% | reduced grading flows to ceded NAR |
| `ceded_net_effect` | 2 | -0.6256150637 | -0.539128 | -0.086487064 | -16.042% | reduced grading flows to ceded NAR |
| `qx_annual` | 26 | 0 | 0.0005027293 | -0.0005027293 | -100% | post-maturity diagnostics continue |
| `qx_monthly` | 26 | 0 | 4.19038e-05 | -4.19038e-05 | -100% | post-maturity diagnostics continue |
| `attained_age` | 26 | 0 | 43 | -43 | -100% | post-maturity diagnostics continue |

All lines not listed already tied on the respective case’s frozen first comparison.

## CLI reproduction


```sh
env PATH=/workspace/.toolchains/go/bin:$PATH GOPATH=/workspace/.gopath GOCACHE=/workspace/.gocache go build -o /tmp/endowment-repro-engine ./cmd/actuarigo
cd /workspace/actuariago_vc
base=/tmp/endowment-repro
export PYTHONDONTWRITEBYTECODE=1
python3 check/replication/endowment/fixtures.py "$base"
python3 check/replication/endowment/typical.py "$base/end_typ/projection.yaml" "$base/end_typ.csv"
python3 check/replication/endowment/rich.py "$base/end_rich/projection.yaml" "$base/end_rich.csv"
for line in end_typ end_rich; do
  /tmp/endowment-repro-engine -projection "$base/$line/projection.yaml" -nonforfeiture none -financials none -seriatim -detail all -out "$base/out_$line"
  python3 check/replication/endowment/reconcile.py "$base/$line.csv" "$base/out_$line/$line" "$base/$line-normalized.csv"
  python3 check/replication/endowment/reconcile.py "check/replication/endowment/${line}_clean_room.csv" "$base/out_$line/$line" "$base/$line-first.csv" --stage first
done
# The first-pass reconciliation deliberately exits 1. The two final PV runs above exit 0.
sed -i 's/reserve_method: pv_cash_flows/reserve_method: cash_value/' "$base/end_rich/projection.yaml"
/tmp/endowment-repro-engine -projection "$base/end_rich/projection.yaml" -nonforfeiture none -financials none -seriatim -detail all -out "$base/cv_end_rich"
python3 check/replication/endowment/reconcile.py "$base/end_rich.csv" "$base/out_end_rich/end_rich" "$base/end_rich-final.csv" --cash-value-dir "$base/cv_end_rich/end_rich"
```
