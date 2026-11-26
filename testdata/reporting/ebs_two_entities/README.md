# Synthetic two-entity EBS model that holds only inputs (EB3)

Unvetted, not a BMA return. Every input is synthetic. The tests lay this folder over a copy of
`testdata/reporting/ebs`'s products and assets (its lines, assumption files, holdings, market
file and financials; not its valuation file, its filled SBA asset rules, its other fixtures or
its expected values) and write the model's projection file from that fixture's, listing the two
valuations and adding Company B's lines and portfolio. The folder holds no projection file of
its own: every projection under `testdata/` is read by `TestGroupingPairsUnchanged`, and this
one's files exist only in the laid-over copy. Company B's whole life is
`testdata/reporting/ebs_two/inforce/wl.csv` (premiums divided by 100, so the entity's BEL is
positive and its risk margin computes).

- Two legal entities under one group (`entities.yaml`), each with one SBA block on its own
  holdings and one standard-approach block (`blocks.yaml`, `segments.yaml`): Reinsurer A's
  funds-withheld `deal_7` (SPIA and the coupled FDA) and `general_re` (term); Company B's
  `annuity_life` (an FDA credited off the scenario's five-year rate, `fda_life.yaml`, on the
  holdings `assets/holdings_life.csv`; its policy count and holdings, as deal_7's in the EBS
  fixture, 1,000 times their first size, PF3, so the solve tolerance's blank of 1,000 is under
  1 part in 10,000 of each SBA block's BEL) and `general_life` (whole life and the same FDA at
  its first size, `inforce/fda_std.csv`, so the standard approach's cash flows read the forward
  path).
- Two valuations, both `basis: ebs`: `reporting/re.yaml` (Reinsurer A, 30 years) and
  `reporting/life.yaml` (Company B, 40 years). Each gives the BEL method per block, the three
  curve names, `lapse_sigma` per SBA block, the cost of capital
  rate, an SBA asset rules file (`reporting/rules_*.yaml`: a reinvestment strategy, spreads and
  transaction costs, investment expense left blank, no defaults) and an `at_close` entry with
  the curves file and the modified ECR. Neither gives a lapse shock, a downgrade share, a stress
  file, a scenario declaration or a default cost: the program supplies them. With no default
  cost of their own, the SBA solves read the shipped default and downgrade cost tables: a holding
  in the file from year 1 at the valuation date, an asset the strategy buys from its own purchase
  (EF1a). Every holding counts but the one marked not eligible (`fw_7`'s, market value 25,000,000);
  the holdings with a blank category and with an approval category count (EF1d).
- `expected/information_<valuation>.txt` are each valuation's first close's information lines,
  frozen; `TestGUIMessagesHaveNoKeys` reads them too. `expected/values.yaml` are the frozen
  values of the two entities' closes (`TestEBSTwoEntitiesTimetables`).

The tests are `reporting/aoc/ebs_two_entities_test.go` and
`TestEBSTwoEntitiesScenarioFile` (`reporting/aoc/ebs_two_entities_scenario_file_test.go`: Bermuda
Life's close run again from a scenario file that is the nine the program built, written out, gives
the same values exactly; EF1c, EF2). The frozen files under `expected/` are
regenerated, only when a change is meant to move them, by
`EB3_RECORD=1 go test ./reporting/aoc -run TestEBSTwoEntities -timeout 40m`.
