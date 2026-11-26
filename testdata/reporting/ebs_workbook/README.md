# The BMA's Simplified Example through a valuation (EB3 §3)

Unvetted, not a BMA return. Synthetic inputs. One valuation (`reporting/valuation.yaml`, basis
`ebs`, no SBA asset rules: the program's shipped Sr. Unsecured tables by method 1.B apply) of
one SBA block (`example`) whose only holding is the workbook's bond (`assets/holdings.csv`: BBB,
ten years from the valuation date, 5% paid once a year, nominal 100,000,000) and whose liability
is a single payment of 100,000,000 at year 10 (`inforce/payment.csv`: a certain SPIA of one annual
payment, first paid in January 2036; the workbook's 1,000 both scaled by 100,000 so the solve
tolerance's blank of 1,000 is small beside the block, PF3: the checks are per 1,000 of nominal), on a flat 4% risk-free curve (`reporting/market.yaml`). The segment's
strategy buys and sells nothing and the cash earns nothing (`assets/strategy.yaml`).

The tests lay this folder over the EBS fixture's SPIA and asset formats and financials
(`testdata/reporting/ebs`) and write the projection file (every projection under `testdata/` is
read by `TestGroupingPairsUnchanged`). `TestEBSWorkbookThroughAValuation`
(`reporting/aoc/ebs_workbook_test.go`) checks the binding scenario's bond against EB1b §5's first
table, per 1,000 of the nominal the solve opens with.
