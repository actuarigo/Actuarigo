# IFRS 17 two-entity acceptance model (synthetic)

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

Every record, rate, curve and amount in this folder is synthetic: made up for the tests, with no
real company, policyholder or market behind it.

The model behind `TestIFRS17TwoEntities`, `TestIFRS17TwoEntitiesTimetables`,
`TestIFRS17TwoEntitiesMovements` and `TestIFRS17TwoEntitiesOffEqualsAbsent`
(`reporting/aoc/ifrs17_two_entities_test.go`) and `TestIFRS17TwoEntitiesMessagesHaveNoKeys`
(`internal/gui`). The test lays this folder over the IF fixture's assumptions, in-force layouts and
treaty (`testdata/reporting/ifrs17/`) and writes the projection file itself, since every projection
file under `testdata/` is read by the grouping-pairs test.

- Two legal entities (`entities.yaml`): `dec_co`, with a December year end, closing each quarter
  (2026-03-31, 06-30, 09-30, 12-31: `valuations/dec.yaml`), and `mar_co`, with a March year end,
  closing at its half-years (2026-09-30 and 2027-03-31: `valuations/mar.yaml`).
- `dec_co`'s blocks: `dec_life` (term and whole life; the whole life line under the other
  comprehensive income option) and `dec_deal` (a term block coinsured 50% with an outside
  reinsurer, measured gross). Their cohorts are by product type.
- `mar_co`'s block `mar_life`: term, a payout annuity and a whole life line marked out of scope.
  Its cohorts are by whole block: the term and payout annuity contracts of one issue year and
  profitability share a cohort.
- The in-force files hold records issued up to 2026-03-31; `inforce/2026-06-30/` adds the December
  entity's contracts issued in April and May, copied in before its second close. The March
  entity's files already hold its April and May issues (records issued in May 2026 are in the
  December entity's 2026 cohort and the March entity's fiscal 2027 cohort).
- `market/` holds each close's curves (`ifrs_rf`, the current curve); `actuals/` the two closes
  that give actual cash flows.
- The valuations give the current curve and the line choices that differ from their blanks;
  everything else is the program's.

`expected/` holds the frozen cohort balances (`values.yaml`) and each close's information lines;
`IF5_RECORD=1 go test ./reporting/aoc -run TestIFRS17TwoEntities` rewrites them.
