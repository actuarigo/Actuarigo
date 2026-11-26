# Every product on one model under US statutory (UC3's sweep fixture)

Unvetted, not a statutory filing. Every input is made up (the fixture lines it reuses say so in
their own headers). Nothing typed that the program supplies: no NPR basis, Table K, grading table,
shock-lapse table, categories file or rule table; the built-in `us_stat` basis has them.

One legal entity (`co`, `entities.yaml`), one US stat valuation (`us_stat_all`, `valuation.yaml`: a
3-year horizon; the NPR's Moody's averages and seed; the two-entity fixture's company asset rules
and market data; every election blank). A block for each product row of the rule table
(`blocks.yaml`); the blocks holding VM-20 records have their own segment and portfolio
(`segments.yaml`, `assets/`).

| Block | Lines | Records |
|---|---|---|
| `term` | `term` | the two-entity fixture's term line: 2015 issues (legacy) and 2021 issues (VM-20), ceded YRT above a retention |
| `wl` | `wl`, `endowment` | the us_stat fixture's whole life (coinsured; 2001 to 2016 legacy, 2021 and 2022 VM-20) and endowment (2014 and 2018 legacy, 2020 VM-20) |
| `preneed` | `preneed` | the us_stat fixture's preneed |
| `ul` | `ulsg`, `ul` | with a secondary guarantee: the us_stat fixture's (2016 and 2018 legacy, 2021 VM-20); with none: two 2015 issues of this fixture's own (`inforce/ul.csv`) and UC1b's four 2020 to 2022 issues |
| `iul` | `iul` | UC2b's: a fixed account and two indexed strategies, 2014 to 2018 legacy, 2021 and 2022 VM-20 |
| `iswl` | `iswl` | UC2a's: 2006 to 2016 legacy (one limited pay), 2021 and 2023 VM-20 |
| `spia` | `spia` | the us_stat fixture's payout annuities |
| `fda` | `fda`, `fda_mva`, `fda_glwb`, `fda_cif`, `fda_mva_glwb`, `fda_cif_mva` | plain (the us_stat fixture's); with a market value adjustment (UC2e's); with a GLWB (UC2d's); flexible premium on the change-in-fund basis with a fund by deposit year; with a GLWB and a market value adjustment; on the change-in-fund basis with a market value adjustment (the last three `testdata/us_stat/combinations/`) |
| `fia` | `fia`, `fia_glwb`, `fia_glwb_income` | the AG 35 fixture's three (one strategy; a fixed account and one index; two indices, UC2c's); several strategies with a GLWB and a rider fee on the benefit base, and with a GLWB withdrawing and no fee (`testdata/us_stat/combinations/`) |

The `ulsg`, `ul` and `iswl` lines read their fixture contracts through `ulsg.yaml`, `ul.yaml` and
`iswl.yaml`, which give them the run's interest rate scenarios instead of their own files (a VM-20
valuation reads one set).

The stock UC3 close runs and signs with every record valued (`TestUSStatAllProducts`,
`reporting/period/usstat_all_products_test.go`).

The UF4 close adds the former refusals and the combinations from `uf4/additions.yaml` to the stock
projection and blocks. It credits the named IUL strategy on the ordinary `uf4/index.yaml` path
and uses `uf4/market.yaml` for the close's Large Cap mapping and option market. It values the
indexed annuity with an adjustment, the IUL with an increasing death benefit and specified
secondary guarantee, the FIA with free withdrawals, a minimum, an account-value GLWB fee and a
held adjustment, and the change-in-fund FDA with a quarter of the rider cell in withdrawal.
`TestUF4ValuesAllProductsTogether` compares each opening formula reserve with that record in
isolation, including gross and net NPR under VM-20. The independent IUL and CARVM checks calculate
the named IUL and combination reserves from the same contract inputs.

`refused/additions.yaml` adds AG 38 Method II and the excluded FIA rider designs.
`refused/ul_option_c.csv` contributes one record to the otherwise valued UL line.
`TestUSStatAllProductsRefused` asserts one count and statement per reason and unchanged surviving
reserves. `TestUSStatAllProductsNotValuedAsBuilt` checks the joint-life rider's product-load refusal
and a first close with an FDA record and three SPIA records subject to VM-22.
