# Golden subset

`internal/drift/golden_test.go` runs the inputs here in-process and compares every CSV the runs write
with `expected/`: byte for byte under amd64, numbers at a relative 1e-12 elsewhere (arm64 fuses
multiply-adds). `expected/` leaves out the monthly statements (`income_statement_monthly.csv`,
`balance_sheet_monthly.csv`): the annual statements it keeps are their sums by calendar year and their
year-end balance sheets (`financials.Statement.Annual`), so they are exact re-statements (`notKept`
in `golden_test.go`). The metamorphic relations still compare them, from the runs. The statements
workbooks (`financial_statements.xlsx`) of the `main` and `alm` runs are kept as their cell dumps,
`financial_statements.dump.txt` beside the CSVs (`sheet!cell = value | formula | style`, read back by
`internal/xlsx`), readable where the zip's bytes are not; the `par` run writes no statements. `projection/golden_coverage_test.go` asserts that every block and key of the feature
table (`projection/products.go`) is on in at least one golden basis. The metamorphic identities
(`internal/drift/metamorphic_test.go`) run on the same inputs.

Regenerate `expected/` only when numbers are meant to move, and say so in the PR:

```sh
go test ./internal/drift -run Golden -update
```

When the golden inputs change, check what the change loses or moves with
`tools/golden_coverage.py` on a copy of `expected/` from before (regenerate with `notKept` returning
false first, so the monthly statements are there too): `coverage OLD NEW` lists the columns that were
non-zero and are now zero everywhere, `prefix OLD NEW main=180 par=180 alm=120 av=132` compares the monthly
files' common months byte for byte.

The horizons are short to keep `expected/` small (about 3 MB gzipped, each `-update` adds about that
to the history): 15 years for `main` and `par`, 10 for `alm`, 11 for `av`.

## Runs

| Run | Projection | Statements | What it adds |
|---|---|---|---|
| `main` | `projection.yaml` | `financials.yaml` (flat earned rate) | every product, at most 10 records per line; 15 years |
| `par` | `projection_par.yaml` | none (a par line takes no statements yet) | dividends with PUAs, reversionary bonuses, two sensitivities (`sensitivities.yaml`); 15 years |
| `alm` | `projection_alm.yaml` | `financials_alm.yaml` (asset portfolio) | fixed bonds, floaters, two external assets, an invest-new-money trading strategy, two scenarios; 10 years |
| `wl` | `projection_wl.yaml` | `financials.yaml` (flat earned rate) | the whole life review's keys (SPEC_2b), on a basis of their own so that no other run moved; 15 years |
| `plt` | `projection_plt.yaml` | `financials.yaml` (flat earned rate) | the term review's post-level term keys (SPEC_3b), on a basis of their own so that no other run moved; 15 years |
| `av` | `projection_av.yaml` | `financials.yaml` (flat earned rate) | the account value features no other run reaches, for the account value tier 1 refactor (SPEC_6): IUL `fixed_first` and loans, ISWL loans and monthly conversion, plain UL, FDA flexible premium with an MVA; at most 5 records per line; 11 years |
| `iul_loans` | `projection_iul_loans.yaml` | `financials.yaml` (flat earned rate) | IUL standard loans whose collateral comes from every strategy pro rata under `charge_source: fixed_first` (`policy_loans.collateral_from`, SPEC_40g), on a run of its own so that no other run moved; the `av` run's IUL records; 11 years |
| `us_stat` | `projection_us_stat.yaml` | `financials.yaml` (flat earned rate) | the US statutory reserve method (`us_stat`, USL01_5a) on whole life (coinsured), preneed, endowment, term, SPIA and FDA lines, copies of `testdata/us_stat/`'s fixture lines (table paths `../../../../tables/`); on a run of its own so that no other run moved; 15 years |
| `items` | `projection_items.yaml` | `financials.yaml` (flat earned rate) | the expense and commission items' bases and options (EC2a): heaped, charged back, a commission per policy, premiums paid to date, inflation on any item, `expenses.scale`, the target splits, per 1,000 of face and the indexed and fixed account values; the `main` run's term records and the `av` run's IUL records; on a run of its own so that no other run moved; 11 years |

Every run uses the run-level reserve basis `reserves/reserves.yaml` and nonforfeiture basis
`nonforfeiture/preneed_us_snfl.yaml`, `Workers: 1` and a fixed batch size. Three runs, not one:
statements reject a par line, and an asset portfolio rejects policy loans. A fourth, `wl`, holds the
whole life review's keys apart, so adding them moved no other run.

| Line | Run | Basis | What is on |
|---|---|---|---|
| `preneed` | main | `preneed.yaml` | riders (ADB, waiver), policy loans, chargebacks, a face pattern (`death_benefit`), coinsurance and YRT |
| `term`, `term_nb` | main | `term.yaml` | post-level term (one record renews on ART to 43), chargebacks, coinsurance, YRT on new business only, a sales plan |
| `endowment` | main | `liability_assumptions_endowment.yaml` | level, limited and single pay, to an age, money-back |
| `spia` | main, alm | `liability_assumptions_spia.yaml` | life, certain, joint life, refunds, COLA, a deferred income annuity |
| `fda` | main | `fda_glwb.yaml` | GLWB, dynamic lapse, coinsured |
| `ulsg` | main | `ulsg.yaml` | four secondary guarantees (two shadow accounts, the second with the shadow load split at target), loans, `zero_av_charges: deficit`, the guaranteed lapse keys |
| `fia` | main | `fia_glwb.yaml` | every strategy method, MVA, GLWB |
| `fia_flex` | main | `fia_flex_golden.yaml` | flexible premiums, front-end load, bonus, dynamic lapse, upfront commission on the account value |
| `iul` | main | `liability_assumptions_iul.yaml` | six strategies, a shadow account guarantee |
| `iswl` | main | `iswl_mva.yaml` | MVA |
| `wl_par` | par | `liability_assumptions_wl_par.yaml` | dividend scale, PUAs, accumulations, terminal dividends |
| `wl_bonus` | par | `bonus_wl.yaml` | super-compound reversionary bonuses, reinsured |
| `fda` | alm | `liability_assumptions_fda.yaml` | the plain FDA under the asset portfolio |
| `fda_flex` | av | `fda_flex_mva.yaml` (extends `liability_assumptions_fda_flex.yaml`) | flexible premium, an MVA (the block of `liability_assumptions_fia.yaml`'s contract), records with an MVA reference rate |
| `ul` | av | `ul_av.yaml` (extends `liability_assumptions_ul.yaml`) | no secondary guarantee and no loans; `maturity_age: 100`, so that one record matures within the horizon |
| `iul` | av | `iul_av.yaml` (extends `liability_assumptions_iul.yaml`) | `charge_source: fixed_first` (the `Rebalancer`), participating loans charged by policy year (`iul_review.yaml`'s), the shadow account tested net of them |
| `iswl` | av | `iswl_av.yaml` (extends `liability_assumptions_iswl.yaml`) | `conversion: monthly`, policy loans (`ul_loans.yaml`'s), YRT above 4,000,000 on the death benefit with no `retention_basis` (`reinsurance_iswl.yaml`, SPEC_30e): held constant on the growing death benefit |
| `iul_loans` | iul_loans | `iul_loans.yaml` (extends `liability_assumptions_iul.yaml`) | `charge_source: fixed_first`, standard loans (`iswl_av.yaml`'s rates, utilization 5% a year from year 2) with `collateral_from: pro_rata` |
| `term_items`, `iul_items` | items | `term_items.yaml` (extends `term.yaml`), `iul_items.yaml` (extends `liability_assumptions_iul.yaml`) | the item options and bases above |
| `term_plt` | plt | `liability_assumptions_term_plt.yaml` (extends `liability_assumptions_term.yaml`) | a made-up underwritten select and ultimate table, the ART policy fee and modal factors, the SOA study jump ratio, the shock lapse table as the year's total, cohort deterioration with an excess lapse reference, YRT above 150,000; records annual and monthly, one past its jump, one to 95 |
| `term_plt_every_jump` | plt | `liability_assumptions_term_plt_every_jump.yaml` | `jump_ratio_lapse: every_jump` on the same basis |
| `wl` | wl | `wl.yaml` (extends `liability_assumptions_wl.yaml`) | `maturity_age: 100` (two records mature within the horizon), `lapse.on_due_date: before_premium`, extended term insurance (`eti_election: 1`, `eti_amount: face`, `eti_mortality_scalar`) |
| `us_wl`, `us_preneed`, `us_endowment`, `us_term`, `us_spia`, `us_fda` | us_stat | `us_stat/` and `us_stat_*.yaml` (the golden inputs' bases for whole life, endowment, term and SPIA; `us_stat_preneed.yaml`, extending `liability_assumptions.yaml`, for preneed; `us_stat_d1_fda.yaml` for FDA) | each line's own reserves, `us_stat/fixture_reserves.yaml` (method `us_stat`, valuation basis `us_stat/fixture_basis.yaml`: CRVM with deficiency, cash value floor and mean reserves on whole life, Model 817 graded preneed, endowment, pre-2000 and later term, the payout reserve with AG IX, VM-V and IX-C, CARVM); a 40% coinsurance on `us_wl` |

## Where the inputs come from

Copies of the fixtures in `testdata/` (all at `format_version: 2`), so that editing a fixture does
not move the goldens. The copies differ from their originals only as follows:

- Table paths point at the repository's `tables/` from here (`../../../tables/`).
- The deprecated scenario keys (`interest_scenarios`, `index_scenarios`, `scenario` inside a block, and
  `index: {scenario: NAME}`) are removed or rewritten, as `actuarigo upgrade-scenarios` does: every run
  names its scenario files once, in the projection.
- Records trimmed to at most 10 per line (5 in the `av` run: five of `modelpoints_ul.csv` and of
  `modelpoints_iul.csv` (`modelpoints_iul_av.csv`), three `ISWL1` records of `modelpoints_iswl.csv`,
  and `modelpoints_fda_flex.csv` with an `mva_reference_rate` column, `modelpoints_fda_flex_mva.csv`,
  read by `inforce/actuarigo_fda_mva.yaml`): the first 10 of `modelpoints_term.csv`,
  `modelpoints_iul.csv` and `modelpoints_wl_par.csv`, the first 4 of `modelpoints_fda.csv`, 10 cells
  of `modelpoints_spia.csv` (life, certain, joint, refund, COLA and DIA cells), and four assets of
  `assets/asset_inforce_external.csv` (a fixed bond, a floater and the two external assets).
- Records moved older so that an event shows within the horizon: `TRIGGER_M58` of
  `modelpoints_iul.csv` is the fixture's `TRIGGER_M38` issued at 58, so that policies with no account
  value kept in force by the shadow account guarantee remain at the end of the run
  (`guaranteed_zero_av_inforce`, `end_guaranteed_zero_av_inforce`).
- Not shown within the horizon, and covered elsewhere: the preneed line's overloan lapses (and the
  surrenders they pay) start in year 23, and moving its records older or raising their issue ages
  does not bring them earlier (the loans start at nothing at valuation, whatever the duration):
  `projection.TestTraditionalOverloan` covers them. The alm liabilities' 30-year key rate duration
  is zero with no liability flow beyond 10 years; the other tenors and the assets' 30-year duration
  run the same code.
- The `plt` run's inputs are copies of the post-level term fixture (`testdata/liability_assumptions_term_plt*.yaml`,
  `modelpoints_term_plt*.csv`, `reinsurance_term_plt.yaml`, `plt_tables/`), unchanged. The `main` run's
  term line keeps its own post-level term block: `term.yaml` takes the block of the GUI test's "term with PLT" case
  (`internal/gui/assumptions_test.go`), the term layout maps `plt_to_age`
  (`inforce/actuarigo_term_plt.yaml`), record `T10_M30_A` renews to 43 (the ages the ART rates cover)
  and the sales plan's cells have a blank `plt_to_age` column.
- The face pattern (`death_benefit`), the front-end load and the upfront commission on the account
  value have no fixture either: their values are the README's and the loader tests' examples.
- `reinsurance_iswl.yaml` (SPEC_30e) has no fixture: a YRT treaty above 4,000,000 on the `av` run's ISWL
  line, on the post-level term treaty's made-up rate table (`yrt_rates_made_up.csv`).
- New files combining fixtures by `extends`: `preneed.yaml`, `term.yaml`, `ulsg.yaml`,
  `fia_flex_golden.yaml`, `sens/wl_par_dividend_down_20.yaml`, `fda_flex_mva.yaml`, `ul_av.yaml`,
  `iul_av.yaml`, `iswl_av.yaml`, `iul_loans.yaml`, the projections,
  `financials_alm.yaml`, `sensitivities.yaml`, `reserves/account_value.yaml`. Their headers say
  which fixture each value is copied from.
