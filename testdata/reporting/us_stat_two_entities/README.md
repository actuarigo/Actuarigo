# Two entities under US statutory (US5's acceptance fixture)

Unvetted, not a statutory filing. Every input is made up. US stat as a beta user meets it: two
legal entities closing on their own timetables, a block holding legacy and VM-20 business
together, and nothing typed that the program supplies (no NPR basis, Table K, grading table,
shock-lapse table, categories file or rule table: the built-in `us_stat` basis has them).

- Entity `a` (valuation `a_stat`, `a/valuation.yaml`, horizon 60 years): block `a_term`, a term
  line of 2015 issues (legacy formula reserves, on the line's own basis `legacy_basis.yaml`) and
  2021 issues (VM-20) on one segment, ceded YRT above a retention; block `a_ulsg`, universal life
  with a secondary guarantee (US1c's records); block `a_wl`, whole life (US1c's). One SR
  aggregation subgroup joins `a_ulsg` and `a_wl`.
- Entity `b` (valuation `b_stat`, `b/valuation.yaml`, horizon 50 years, `jurisdiction: NY`, a
  label only): block `b_term`, a term line of 2022 issues.
- In each valuation's file: the NPR's Moody's averages and seed, a prudent-estimate overlay
  (`pe.yaml`; entity a's gives the ULSG product no margins), the company's asset rules naming
  the close's NAIC tables (`naic/<date>/`, made up of the published shapes), each close's market
  data (`market/<date>.yaml`: a curve and the GOES files, `goes/<date>/`, made up, in the published
  layout, the start date in each file's name, OT1e), every election blank.

As built, each entity's first close finishes and signs (`TestUSStatTwoEntities`). The tests of
several closes (the timetables, the analysis of change) run on each entity's `shortened.yaml`
(extending its `valuation.yaml`): a 3-year horizon and nothing else, every election still blank,
because at 60 and 50 years they would take the test suite past its time limit.

Tests: `TestUSStatTwoEntities`, `TestUSStatTwoEntitiesTimetables` (`reporting/period/usstat_two_test.go`),
`TestUSStatTwoEntitiesMovements` (`reporting/aoc/usstat_two_test.go`),
`TestUSStatTwoEntitiesMessagesHaveNoKeys` (`internal/gui/reporting_words_two_test.go`).
