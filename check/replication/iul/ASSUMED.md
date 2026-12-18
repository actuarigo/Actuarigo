# Indexed universal life replication assumptions

These began as clean-room base-scenario projections of synthetic one-record lines.
They are not statutory valuations. These calculations have not been vetted. Do
not rely on them for valuation reporting.

## Reproduction

From the repository root, with Python and PyYAML:

```sh
export PYTHONDONTWRITEBYTECODE=1
python check/replication/iul/setup_inputs.py /tmp/actuarigo-iul-replication
python check/replication/iul/project_typical.py /tmp/actuarigo-iul-replication /tmp/actuarigo-iul-replication/typical_expected.csv
python check/replication/iul/project_feature.py /tmp/actuarigo-iul-replication /tmp/actuarigo-iul-replication/feature_expected.csv
```

The materializer writes the projection, assumptions, tables, layouts and
one-record inputs for both lines. The projection scripts read these same YAML
and CSV inputs. Each writes 36 months (January 2026 through December 2028) in
the single base scenario. No engine outputs informed the initial clean-room inputs or formulas.

- **IUL-TYPICAL** has option A, monthly premium, fixed and specified indexed
  crediting, cost of insurance, charges, mortality, surrender, expenses and
  commissions.
- **IUL-FEATURE** adds option B, a quarterly premium with varying persistency,
  a partly elapsed index term with an in-force current credit, a fixed rate
  override, discounted net amount at risk, guaranteed maximums, surrender
  charges, partial withdrawals, a participating loan, a specified premium
  secondary guarantee, YRT above a retention, and maturity at age 62.

## Open rules and scope

| Missing rule or boundary | Oracle convention and impact |
|---|---|
| No starter IUL or precise IUL YAML schema in the product overview | Materializer combines starter UL and FIA formats using inferred `product: iul`, `indexed_universal_life`, `credit_by_policy_year`, `loans.type: participating` and in-force `loan_balance` / `loan_rate`. Loader acceptance is unverified. The synthetic mortality CSV uses the starter COI's three-column select schema with decimal annual q instead of per-1,000 units. |
| No practical schema example for riders | No rider is elected. Rider premiums and claims are zero, so this is not a rider audit. The overview identifies rider kinds but does not provide detailed cash flow rules. |
| YRT specifics absent | Apply the starter treaty's death-benefit basis to the underlying gross benefit at cash flow timing, less per-policy retention. Charge the annual table rate divided by 12 and by 1,000 on opening counts. A different exposure time, face definition or premium timing can change premiums, claims and retained cash flow. Compare gross flows independently. |
| Participation loan accrual and output presentation | Use annual-effective interest to flow time and month-end. Subtract the timing balance from death, surrender and maturity settlements, limited to the gross amount. Track repayments and write-offs separately but do not add repayments again to net cash flow. Treat end-of-month cash value as before loan, per the cash-value formula. Exact engine column definitions and survivor loan interest need confirmation. |
| Secondary guarantee position not supplied | Rebuild premiums from scheduled payments and configured persistency through the valuation date. Accrue the annual requirement monthly, compare at flow timing, and drop permanently at failure or the attained age limit. The guarantee does not sustain either case at zero value. |
| Target commission split timing | Accumulate premium by policy year versus annual target, rebuilding the opening partial year at scheduled premium times persistency. Annual target prorating by premium mode instead would move commissions across months with nonlevel modal receipts. |
| Account-value charge and expense basis | Use opening account value per policy, annual amounts divided by 12; report premium tax separately and subtract it once in cash flow. The worked example does not demonstrate these bases. |
| Maturity timing with end-of-term credit | Add the indexed value times the end-of-term credit to the mid-month gross maturity payment before loan deductions. No fixed interest beyond the cash flow timing is included. |
| Flow and output presentation | Fixed credited rate is shown annual-effective and index credited rate is shown only in months granting a credit. End balances and reserve balances are totals on survivors. An end-of-month per-policy cash value is zero if nobody survives. Discount factors use elapsed time from valuation, not within-month time alone. |
| Projection reserve versus statutory formula | Include the documented account-value, cash-value and prospective gross cash flow projection reserves. The latter discounts only future months within the modeled horizon and has no floor. Omit AG 36, Model 585/830, AG 38 and VM-20 NPR because the overview and US statutory summary do not fully specify the formulas and input conventions. VM-20 deterministic/stochastic, SBA, assets and multiple scenarios are outside scope. |
| Other inactive feature paths | No index market file, hedge, cap renewal, option budget, dynamic lapse, surrender charge interpolation, standard loan, guarantee deficit, forced horizon lapse, grace period, new business or acquisition-period commissions. This is not a full product conformance suite. |

## Source boundary

Read the repository working instructions, the user-facing IUL product overview
(`docs/actuarial/products/indexed_universal_life.md`), relevant US statutory
sections, and starter format examples for UL, FIA, term treaty and model
projection / in-force layouts. One broad search surfaced filenames from
internal design notes, but none of those files was opened. No Go,
tests, existing check scripts, audit tools, or engine output were read.

## Reconciliation on c75464b4

The sections above preserve the original clean-room assumptions. The aligned
materializer combines UL and strategy keys under `indexed_universal_life`,
moves maturity into that block, and puts the participating loan in top-level
`policy_loans`. The typical COI table repeats its last rate through policy
year 79 to cover the age-120 maturity check. No modeled rate was changed.
The engine accepts the synthetic tables and one in-force record per line.
The model reads no economic scenario table, so the CLI only permits the
implicit base path and labels it scenario 0 in the manifest. It rejects
`-scenarios 1` as redundant. No sensitivities or asset runs are used.

After the three commands above, run from the repository root:

```bash
set -e
inputs=/tmp/actuarigo-iul-replication
outputs=/tmp/actuarigo-iul-engine
engine=/tmp/actuariago-recalc-engine
for case in typical feature; do
  for method in none pv_cash_flows account_value cash_value; do
    projection="$inputs/projection_$method.yaml"
    if [ "$method" = none ]; then projection="$inputs/projection.yaml"; fi
    "$engine" -projection "$projection" -out "$outputs/$method-$case" \
      -lines "iul_$case" -detail "IUL-${case^^}" -seriatim \
      -financials none -nonforfeiture none
  done
done
python check/replication/iul/compare.py "$inputs" "$outputs"
```

The comparator returns nonzero on the known participating-loan timing
difference. Its dollar tolerance is $0.01, and its count tolerance is 0.01
policies. It checks all 36 months, including months after maturity. Column
aliases and compound mappings are in `compare.py`. The ordinary surrender
payment is the displayed surrenders less partial withdrawals and maturities.
Death, surrender and maturity payment columns are gross of loan offsets.
The cash-flow formula adds loan offsets separately, once only. The YRT
premium is not a coinsurance ceded premium. For this YRT treaty the death
benefit at month start is the basis of ceded exposure in both the premium
and claim calculations.

The expected loan balance recovered at an exit still includes interest
to cash-flow timing, as documented. In these runs the engine uses the
start-of-month balance. The feature case differs in loan interest accrued,
loan netting, gross and retained net cash flow, present value of gross net cash
flow, and its prospective reserve. Other applicable cash flows, counts and
values tie. No statutory valuation or general product conformance is implied.

## Initial material breaks and disposition

Delta = engine minus frozen oracle. Percent denominator is absolute frozen oracle. N/A means zero denominator. Derived net/PV lines contained multiple issues before alignment; their final residual is shown separately.

| Case | Column | First month | Expected | Observed | Delta | Percent | Class |
|---|---|---:|---:|---:|---:|---:|---|
| Typical | maintenance expenses | 1 | 16.23 | 7.90 | -8.33 | -51.3247% | REPLICATION mapping: separate premium expense |
| Typical | fixed interest | 1 | 31.853042 | 31.912449 | +0.059406 | +0.1865% | DOCUMENTATION SILENT: leavers' elapsed interest |
| Feature | death benefits | 1 | 95.394101 | 96.589044 | +1.194943 | +1.2526% | DOCUMENTATION SILENT: gross column versus cash settlement |
| Feature | surrenders | 1 | 173.879976 | 242.905318 | +69.025342 | +39.6971% | DOCUMENTATION SILENT: gross compound field |
| Feature | maturity benefits | 27 | 59881.184311 | 64312.244098 | +4431.059786 | +7.3998% | DOCUMENTATION SILENT: gross column, not loan-net policyholder settlement |
| Feature | maintenance expenses | 1 | 36.64375 | 9.55 | -27.09375 | -73.9383% | REPLICATION mapping: separate premium expense |
| Feature | commissions | 1 | 87.90625 | 58.14625 | -29.76 | -33.8542% | DOCUMENTATION SILENT: per payer threshold, not expected premium threshold |
| Feature | fixed credited rate | 28 | 0 | 0.036 | +0.036 | N/A | DOCUMENTATION SILENT: displayed rate after zero exposure |
| Feature | fixed interest | 1 | 58.680693 | 58.794059 | +0.113366 | +0.1932% | DOCUMENTATION SILENT: leavers' elapsed interest |
| Feature | index credits | 27 | 0 | 1806.938633 | +1806.938633 | N/A | REPLICATION: maturity term credit must also be part of credits |
| Feature | loan netting | 1 | 16.220285 | 16.178413 | -0.041872 | -0.2581% | ENGINE |
| Feature | YRT premium | 1 | 23.980036 | 23.745833 | -0.234203 | -0.9767% | DOCUMENTATION SILENT: use BOM death benefit |
| Feature | ceded death benefits | 1 | 39.833880 | 39.444839 | -0.389041 | -0.9767% | DOCUMENTATION SILENT: use BOM death benefit |
| Feature | gross net cash flow | 1 | 1117.238423 | 1146.956551 | +29.718128 | +2.6600% | Downstream DOCUMENTATION SILENT + ENGINE |
| Feature | retained net cash flow | 1 | 1133.092267 | 1162.655557 | +29.563290 | +2.6091% | Downstream DOCUMENTATION SILENT + ENGINE |
| Feature | PV of gross net cash flow | 1 | 1115.146801 | 1144.809293 | +29.662491 | +2.6600% | Downstream DOCUMENTATION SILENT + ENGINE |
| Feature | PV reserve | 1 | 52815.514539 | 52781.993198 | -33.521341 | -0.0635% | Downstream DOCUMENTATION SILENT + ENGINE |

The frozen loan-interest output mistakenly omitted leavers' interest (REPLICATION); that presentation happened to match the engine's zero contract-step accrual. The corrected comparison below detects the engine timing discrepancy. No separate DOCUMENTATION WRONG finding.

## Remaining differences after alignment

| Aligned feature column | First month | Expected | Observed | Delta | Percent |
|---|---:|---:|---:|---:|---:|
| Loan interest accrued | 1 | 21.72662545 | 21.68475327 | -0.04187218 | -0.192723% |
| Loan netting | 1 | 16.22028524 | 16.17841305 | -0.04187218 | -0.258147% |
| Gross net cash flow | 1 | 1146.99842324 | 1146.95655106 | -0.04187218 | -0.003651% |
| Retained net cash flow | 1 | 1162.69742925 | 1162.65555700 | -0.04187225 | -0.003601% |
| PV gross net cash flow | 1 | 1144.85108666 | 1144.80929287 | -0.04179379 | -0.003651% |
| Prospective reserve EOM | 1 | 52770.75198592 | 52781.99319816 | +11.24121224 | +0.021302% |

Each Tier 1 residual breaks 27 active months; EOM PV reserve breaks 26 because it excludes its own month's cash flow. At maturity month 27 netting is 4432.11129259 observed vs 4443.58226786 expected (−11.47097527, −0.258147%); loan interest is zero versus 11.47097527. Net cash flow is −60249.82852349 observed versus −60238.35754822 expected. PV net is −54553.59122890 observed versus −54543.20476123 expected. Projection totals observed vs expected are net −57042.17772904 vs −57029.81173934 (−12.36598970), PV net −51439.73880356 vs −51428.49784828 (−11.24095528).
