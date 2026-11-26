# Synthetic EBS integration fixture

Unvetted, not a BMA return. All market, overlay, mortality and asset assumptions in
this fixture are synthetic test inputs, not prescribed regulatory defaults.

The 15-year projection combines a funds-withheld deal-7 SPIA/FDA block with the
original golden term/whole-life model-point rows in a pooled general block. FDA
renewal rates use the asset portfolio's earned return; its positive synthetic
policy weight is 10. The deal-7 block (its SPIA and FDA policy counts and its
holdings) is 1,000 times its first size (PF3), so the EBS plan's blank solve
tolerance, 1,000, is under 1 part in 10,000 of its BEL (about 128.6 million). The asset overlay uses a positive cash buffer and small
minimum trade to exercise the existing coupled solver without changing its
tolerances. The EBS plan explicitly declares bounded earned-rate midpoint
recovery after the original 20 passes; each extra guess is reprojected and
resolved, with unchanged raw settlement tolerance and a hard total of 32 passes.
Zero-buffer, equal-weight or discontinuous strategies can still fail the existing
bracket or raw convergence checks; these are not silently accepted.

The FDA contract explicitly allows 10% free withdrawal when applying surrender
charges. This synthetic input preserves the fixture's original contractual basis:
the former implicit 10% default became zero in UI02's blank-value policy. Frozen
SBA and lapse-cost expectations are unchanged; production blank values remain zero.

The standalone SBA solve retains all nine actual required-asset values, binding
scenario 4, and excluded holdings of 25,000,000 (the one holding marked not eligible; the holding with a
blank SBA category counts, EF1d, as do the acceptable and the approval holding; the valuation file
lists no eligible categories). The nine scenarios are built from the risk-free curve: the close's
curves file names no scenario file (`TestEBSScenarioFile` names one on a copy, EF1c). The frozen values in `expected.yaml` are regenerated, only when a
change is meant to move them, by
`EBS_RECORD=1 go test ./reporting/period -run 'TestEBSPeriod$|TestEBSLapseCost$' -timeout 40m`.
The standard block discounts liability outgo minus premiums using the original
monthly curve; its old net-inflow PV is an exact sign-inversion control. Tests independently check each scenario's
documented piecewise run-off funding target, coupling, exclusions, signed output
provenance, Sign/Verify, tampering and the next period's opening balances.

The program's blank SBA asset rules template stays blank. This fixture's setup names the built-in
basis (`basis: ebs`) and its labelled synthetic SBA asset rules,
`reporting/sba_asset_rules.yaml`, through the `sba_asset_rules` setting. Those rules give flat
default rates of their own (one rate per rating), so this fixture does not read the shipped default
and downgrade cost tables: which year of the tables a purchase reads (EF1a) moves nothing here; the
two-entity model (`testdata/reporting/ebs_two_entities`) reads the tables. See the regime README for the explicit EBS liability-outgo convention and
supplied-capital limitations. Pooled BEL uses signed sums, future ModECR is floored
at zero, and RM allocation uses positive BEL weights; negative blocks receive zero
RM shares without changing their signed BEL.

For the analysis-of-change example, the executable recipe is `ebsChange` and the
setup of `TestEBSAnalysisOfChange` in `reporting/aoc/ebs_test.go`: run and sign the
unmodified January portfolio, then apply the April changes the test applies (new
business, a changed in-force record, a bond trade, the active SPDA7 lapse row, explicit
synthetic opening cash and, for the binding variant, longer bond maturities and a flat
15% synthetic curve) and create April with January as its signed prior. The 15% curve
is an extreme synthetic input, not a prescribed or validated regulatory curve. With
those inputs the binding scenario switches on the economic rung; this demonstrates a
genuine switch, not an independent valuation oracle.

Independent product-level acceptance uses finite SPIA policies with nonzero
mortality, maintenance expense and discount rates. Written survival-weighted
monthly outgo and discount formulas derive expected BEL, capital charges, TP,
actual held assets, standalone deficits and each movement without reading engine
outputs as expected values. New business, liability experience, expenses and the
market curve produce nonzero movements. A separate 18-month unit example uses
liability outgo110 at month12 and121 at month18, flat21%, ECR20 and CoC6%:
BEL181.8181818181818 and RM1.5371900826446281 with the final charge discounted at
its actual maturity. It distinguishes the old whole-year result1.487603305785124
from unrequested half-year fee proration1.2644628099173554. These synthetic method
controls are not regulatory validation.
