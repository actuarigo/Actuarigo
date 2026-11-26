# Synthetic two-entity EBS fixture (EB2a)

Unvetted, not a BMA return. Every input is synthetic. This folder is laid over a copy of
`testdata/reporting/ebs` (the files here replace the copy's): the same lines, holdings and
market, with the pooled general block (term, whole life) moved into an entity of its own,
`company_b`; `reinsurer_a` keeps the funds-withheld deal-7 block. The general block's
in-force files (`inforce/term.csv`, `inforce/wl.csv`) are the EBS fixture's with every
modal premium divided by 100 (synthetic), so the block's BEL is positive on its own and its
entity's risk margin computes.

- Two valuations on the built-in EBS basis, one per entity: `reinsurer_a_ebs`
  (`reporting/re.yaml`) and `company_b_ebs` (`reporting/life.yaml`), each with its own
  closes folder and its own ECR by close. The tests write the copy's `valuations:` list (the
  folder holds no projection file of its own: every projection under `testdata/` is read by
  `TestGroupingPairsUnchanged`, and this one's files exist only in the overlaid copy).
- `reporting/both.yaml` is one valuation of both entities, for the control: each entity's
  BEL, lapse cost, risk margin and technical provisions from the two valuations equal the same
  entity's from it. A test names it in a projection file of its own.

The tests are `reporting/period/valuations_test.go`. The EBS fixture's own expected values
(`testdata/reporting/ebs/expected.yaml`) are not read here.
