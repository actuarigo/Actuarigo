# Schedule BA mortgage and external vendor cash flows

Run `python3 -B check/replication/assets/alternatives_external/replicate.py` from the repository root. It writes `monthly.csv` next to the script. Requires PyYAML. The same copy of the starter's interest scenario YAML and CSV supplies the curve, and the local CSVs supply the case terms and vendor cash flow path. Valuation is December 31, 2025. The cases are standalone general projection, hold to maturity, no trades, investment expense, cash interest, balloon extension, or penalty. They do not exercise EBS or VM-20 overrides.

- **BA debt classification.** Asset classes §3.4 sends mortgages with Schedule BA treatment to the commercial mortgage loan class, not the bond class. The fixture is one fixed-rate, monthly, amortizing commercial mortgage with BA and private credit labels. This exercises all requested debt flows with one holding. No independent class-specific BA computation is assumed.
- **Import schema.** The starter mortgage layout demonstrates core columns but not accrued interest, schedule, sector, or nonzero CPR. These field names and the scalar `prepayment` assumption key are inferred from the documented terms and starter naming conventions. The docs and starter do not show an external record mapping or the precise vendor reader keys. `external.csv` and `vendor.csv` represent the documented opening holding and monthly flows in plain CSV. A runner might need an adapter to map fields or express the equivalent case in its actual input schema without changing numeric terms. Compatibility with the engine was not checked in this independent build.
- **Mortgage period and prepayment.** Use the calendar month difference from origination to valuation as elapsed amortization for this monthly, no-interest-only fixture. Cash pays on month-end with no day count as documented. The fixed level payment is computed on no-default par once at valuation and is not recast after prepayment. The scheduled principal in the maturity month is the ordinary month's amount with the residual par shown separately as balloon. CPR is applied in months 1–11 and stops at the balloon.
- **Default scaling of mortgage payments.** The docs say a fixed loan's payment is level and off-balance and cut-payment defaults give the same expected cash, but do not explicitly say how amortizing payment amounts change after default. To satisfy both statements, we treat the level payment as a contractual payment per surviving share, and multiply the complete no-default schedule by cumulative survival. CPR still operates on the surviving par after the surviving scheduled amount. A recast after default or after prepayment could change scheduled principal timing, interest and final balloon. Use simple APR divided by 12 for coupons and monthly survival of `(1 - annual_default)^(1/12)` for default, as documented.
- **Mortgage book and market treatment.** Use no-default expected scheduled and prepaid principal for the book yield and final contractual expected balloon. Deduct prepaid par dollar-for-dollar from book with no separate gain. The docs explicitly say scheduled principal creates no gain but are less explicit on mortgage prepayment basis allocation. The expected cash schedule includes CPR for the market fit and remaining market value. Survival scales the market value to current surviving size without projecting any **future** defaults. Removing prepayments from valuation flows or recognizing gains on prepayment would affect month-to-month yield and values.
- **External default and balance path.** Apply defaults is blank. The supplied loss writes down par and book but is not cash. Recovery is principal cash and also reduces opening par reconciled to the file. The book-yield paragraph lists accruals, principal and default losses but does not separately name recovery. We treat recovery as principal-like for the yield, since the book roll includes it. The market valuation uses interest, principal and recovery cash, not no-cash write-offs. Missing vendor balance marks stay blank, while missing flow components mean zero. The duplicate month 6 row omits balances, so the duplicate adds exactly 1,000 of scheduled principal and leaves the first row's balance marks unchanged. The vendor's intentionally different balance marks never drive projected values. The 100,000 par schedule reconciles exactly, so the documented tolerance and last-flow plug are not tested.
- **External accrual and end.** A month with a positive vendor interest payment ends an accrual interval. This fixture has no negative interest or explicit zero-interest coupon event. The initial 300 of accrued interest is subtracted before the first cash payment is spread. Set book to the final par reduction just before the last cash flow and write-off, yielding zero after the final flow. The vendor's actual pass-through cash does not depend on the derived book yield or spot curve.
- **Curve and numeric conventions.** Starter curve time values are interpreted as months. We linearly interpolate between snapshots in time. The allowed documents specify interpolation across tenor but not the projection-time convention, so the difference concerns monthly market values, not cash flows. Both yield solves use 80 bisections with floating point arithmetic, no cents or yield rounding during the roll, and 12 decimal places on CSV output. The external book-yield bracket is documented as from -4% to 10% per month. The mortgage uses the same bracket for this fixture, which has a well-inside root. No fallback cases are exercised.

## Output

One row per holding per projection month. The opening and closing balance columns describe the replicated holding. `scheduled_interest` is interest cash paid, not periodic accrual. `principal_cash` includes recovery and excludes write-offs, while `default_par` is the par reduction and `default_cost` is the recognized expense. `net_cash` includes interest and principal cash and deducts investment expense (zero here). `vendor_*` are supplied flows or marks, aggregated by holding and month. `*_minus_vendor` columns compare derived ending balances to marks only where supplied. Nonapplicable vendor columns are blank for the mortgage.

## Reconciliation against the actual engine

The earlier sections describe the independent first pass. The current default
mode applies the conventions below. `--original` reproduces the original
`monthly_original.csv` byte for byte. The engine-aligned result is `monthly.csv`
and the unrounded engine export is `engine_monthly.csv`.

Each case ran separately as a one-holding portfolio through `assets.LoadPool`
and `assets.Project`, with market values on, no trades, and exactly the original
starting balances, rates, dates, and vendor data. The mortgage is type `cml`,
with Schedule BA and the original sector label loaded as a custom attribute.
The output comparison does not combine the two holdings.

| Case | Distinct lines tied after alignment | Monthly values tied after alignment | Original monthly values tied |
|---|---:|---:|---:|
| Schedule BA mortgage | 21/21 | 252/252 | 67/252 |
| External credit fund | 27/27 | 276/276 | 262/276 |

The cent threshold applies to the 228 mortgage and 252 external dollar
values. Annual book yield and market spread are each checked to an absolute
rate tolerance of 0.000000001 and repeated each month in the CSV. The six
external vendor reconciliation lines are present in months 3, 6, 9, and 12.
Blank marks at other months are checked but not counted. Metadata, duplicate
raw-row counts, and raw vendor input copies are not engine output lines. The
exporter verifies holding kind, Schedule BA, and sector separately. The
monthly book yield is not compared twice because the engine reports its
annual equivalent.

Opening values are the last month-end balances (or the actual opening
balances in month 1). Net cash is the change in the portfolio cash account.
The engine's `Principal` excludes recovery, so the audit's `principal_cash`
adds `Recovery`, while scheduled principal is `Principal - Prepayment`
except for the mortgage's maturity. With no trades, default par is beginning
par less ending par and all cash principal. Vendor comparison columns use
the engine's own external reconciliation rows.

### First breaks and documentation proposals

- **DOCUMENTATION WRONG — fixed mortgage payment after CPR.** Section 3.2
  says the payment on a fixed loan is level from valuation. The fixed
  *contractual* principal fraction is based on the coupon and the remaining
  amortization periods, but the engine applies that fraction to the
  then-outstanding par, after prior CPR and current defaults. Before the
  terminal month the aligned independent calculation uses
  `par × [rate / (1 − (1 + rate)^−remaining) − rate]`. This is defensible
  as expected cash flow from a shrinking cohort, rather than a recast of
  an individual surviving note. The first projected cash difference is
  month 2: scheduled principal is $3,914.49 rather than $3,945.10, down
  $30.61 (0.78%). The first book-flow difference is month 1, reflecting
  the calibrated yield of 8.3721% rather than 8.3881%. At month 12, the
  engine's net cash is $51,035.23 rather than $49,419.47, up $1,615.76
  (3.27%). Holding the curve and terminal display convention fixed, this
  interpretation breaks 184 monthly values above tolerance, including
  repeated rates. Proposed text: “For a fixed mortgage, the contractual
  payment is level at valuation. The engine applies its scheduled
  principal fraction to then-outstanding par, so prior prepayments and
  defaults reduce expected scheduled payments.”
- **REPLICATION — mortgage maturity display.** The original check
  reported an ordinary amortization amount and a residual balloon at
  maturity. Under the asset guide's table and the engine schedule, all
  remaining par is the balloon. With the aligned schedule, splitting it
  moves $3,790.43 from month 12 balloon to scheduled principal, leaving
  total principal and all balances unchanged. The original $5,727.43
  balloon difference also reflects the separate CPR interpretation.
- **DOCUMENTATION SILENT — sparse scenario times (both cases).** Asset
  classes §2.1 describes interpolation across tenors but not across
  projection months. The older engineering README records the carry-forward
  rule. The loader carries each curve row forward until the next, so
  months 1–11 use the curve at month 0. This changes market values only.
  Against linear time interpolation, the largest isolated mortgage
  difference is $12.41 in month 6 (0.017%), and the largest fund
  difference is $9.40 in month 5 (0.012%), both higher with carry-forward.
  Proposed text: “For a projection month not in the scenario file, use
  the most recent curve row, including after the last row. Interpolate
  across tenors only.”
- **DOCUMENTATION WRONG — external book yield and recovery.** The
  external book-yield row in §4 omits recovery from its PV list, although
  separate recovery is included in the engine, correctly matching the
  book roll. The original independent check already included it, so
  this wording defect did not break its comparison. Reading the list
  literally and omitting $1,000 of month-6 recovery reduces annual
  yield from 9.8891% to 8.2323% (1.6568 percentage points) and lowers
  month-1 amortization by $125.61. Proposed text: “The monthly book yield
  equates opening book value to the present value of accruals, scheduled
  and prepaid principal, recovery, and default losses.” The asset cash
  flow output could also clarify: “Principal includes scheduled and
  prepaid principal, but excludes recovery, which is shown separately.”
- **REPLICATION — mortgage input encoding.** The inferred scalar field
  `prepayment: 0.08` and first-class field `sector` did not load as
  written. The valid encoding is `prepayment: {cpr: 0.08}` and a layout
  attribute named `audit_sector` mapping the unmodified `sector` CSV
  column. The external opening layout binds all fields by name. The
  external cash flow layout binds principal and prepayment separately
  and maps the three vendor mark columns `par`, `book_value`, and
  `market_value` to `par_balance`, `book_value_balance`, and
  `market_value_balance`, respectively. No numeric terms changed.

Finding counts are mortgage 0 engine, 1 documentation wrong, 1 documentation
silent, 2 replication (counting the paired input fixes together). External
is 0 engine, 1 documentation wrong, 1 documentation silent, 0 replication
calculation errors. The sparse-time rule is one shared finding. The original
difference counts overlap across findings. No failing engine audit test was
warranted for these fixtures.

### Reproduce

From the repository root, with Go and Python/PyYAML available:

```sh
D=check/replication/assets/alternatives_external
TMP_AUDIT_EXTERNAL=$(mktemp -d)
cp "$D/export_engine.go.txt" "$TMP_AUDIT_EXTERNAL/export_engine.go"
go run "$TMP_AUDIT_EXTERNAL/export_engine.go" "$TMP_AUDIT_EXTERNAL/engine.csv"
python3 -B "$D/replicate.py" --output "$TMP_AUDIT_EXTERNAL/aligned.csv"
python3 -B "$D/compare.py" "$TMP_AUDIT_EXTERNAL/engine.csv" "$TMP_AUDIT_EXTERNAL/aligned.csv"
python3 -B "$D/replicate.py" --original --output "$TMP_AUDIT_EXTERNAL/original.csv"
# Expected to fail the comparison, preserving the original differences.
python3 -B "$D/compare.py" "$TMP_AUDIT_EXTERNAL/engine.csv" "$TMP_AUDIT_EXTERNAL/original.csv"
```

Replace `--original` with `--fixed-dollars`, `--split-maturity`, or
`--linear-time` to reproduce each calculation difference in isolation.
