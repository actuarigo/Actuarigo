# Bermuda EBS

These calculations have not been vetted. Do not rely on them for valuation reporting.

The standard approach projects the liability cash flows on the risk-free curve (`sba_curve`)
rolled forward on its own forwards, the path the nine SBA scenarios' base scenario follows, and
discounts them at the market snapshot curve named by `sa_curve`, its discount curve (Schedule
XXVI para 27). The two curves are different on purpose, and the standard approach is expected to
differ from the SBA's base scenario. The SBA solves the block's holdings, all but those marked not
eligible, against the block's liabilities in each scenario: the nine the program builds from the
risk-free curve or, where a close gives a scenario file, that file's (below); BEL is the greatest
required starting market value (para 28(10)). The binding scenario and every scenario's required
value are retained. Technical provisions include BEL
and the supplied-ECR cost-of-capital risk margin; lapse cost is a separate component. Structure determines standalone and pooled blocks;
standalone deficits are reported individually and never offset against other blocks' surpluses.

This folder is the program's: it is built into Actuarigo (`regimes/regimes.go` embeds it), and a
valuation names it as `basis: ebs` in its file. Nothing is copied into the model; the
program writes these files into the model's run store (`<store>/builtin/<hash>/ebs/`) and a close
snapshots them like any input, so a signed close keeps the steps it was signed on. The model
supplies its inputs only: set `bel_method` per block (`sba` or `standard`), `sa_curve`,
`sba_curve` and `sba_asset_rules`, and enter your curves in the market
snapshot, with the SBA risk-free curve quoted as spot rates. The nine SBA scenarios are declared
by the plan's market step on the curve `sba_curve` names; the curves file needs no `shock_sets:`.

A close may instead give the scenarios as a file (EF1c). Its curves file names the scenario file
under the plan's set, `shock_sets: {bma_sba: {file: scenarios/bma_sba_2026-09-30.yaml}}`: the
description file of an interest rate scenario set, the kind a projection's `scenarios:` names (it
points at the CSV), relative to the curves file. The SBA solves and the lapse stresses then run on
the file's scenarios as given, every one of them, in the file's order and under the file's own
scenario numbers, with no roll-forward and no shift; the nine are not built. A file may hold any
number of scenarios: BEL is the greatest required starting market value over those run, and the
close's information says how many were read and from which file. The standard approach is
unchanged: it projects on the risk-free curve's forward rates and discounts at its discount
curve. The file is not checked against the entered risk-free curve. The choice travels with the
curves file: a later close with no curves file of its own reads the earlier close's, scenario file
included, and says so; a close that names a curves file with no scenario file builds the nine. A
named file that cannot be found or read stops the close. A change of source between two closes is
on the analysis of change's economic and market row.

The SBA solves apply the program's own asset rules (`overlays/sba.base.yaml`) and then the model's
SBA asset rules, the file `sba_asset_rules` names (relative to the valuation's file), holding your
default and downgrade costs, reinvestment strategy, spreads and grade-in, transaction costs,
investment expense and cash restrictions (`overlays/sba.asset.yaml` is the blank template to start
it from). A spread table those rules name is a standard asset table (EF1b): one row for each rating
and years to maturity (the columns `rating`, `years_to_maturity` and `value`, the annual spread as a
decimal), read on a straight line between a rating's rows, its first row holding before it and its
last after it. The layout with one line for each rating and the years across the top is no longer
read. Left blank, the solves read that blank template. A rule your file gives replaces the
program's; a rule it leaves blank does not. The program's rules forbid borrowing and give default
and downgrade costs: the BMA's Sr. Unsecured Bonds tables (`tables/`, each file naming its source),
by method 1.B of the BMA's Simplified Example, applied to every holding in an SBA solve whatever
default rate the holding or its class carries; a rules file with its own `defaults` uses those
instead. The tables are by rating and year: a holding in the holdings file reads year 1 from the
valuation date, whatever its purchase date; an asset bought during the projection reads them from
its own purchase, its first twelve months held being year 1 (EF1a). Each block's
`dd_downgrade_share` (blank 1) phases in the downgrade table only, each cost
rounded to a whole basis point; the tables never change. Every other rule left blank keeps the
segment's own assumption, and the period's information says in plain words which rules were left
to the segment's own assumptions, and that the shipped tables are in use with each block's
phase-in. No other default assumptions are supplied. Categorise holdings according to your approvals. A valuation
has no list of eligible categories: an SBA solve holds every holding of the block except those the
holdings file marks not eligible, whose count and market value are disclosed. A blank category
counts as eligible, as do acceptable, approval and limited; none of the three changes the calculation. The scenario shapes alone are shipped, transcribed
2026-11-05 from the 2026 consolidation, para 28(7)(a)–(i), forward-rolled under para 28(8).

Not supported: limited-asset 10%/0.5% caps and their no-sale rule (28(16)); fungibility between
standalone blocks (28(11),28(37)(f)); optionality beyond the asset engine's supported cash flows
(28(21)); long-term investment credit (28(17)–(19)); automatic regulatory validation of reinvestment
allocation/three-tenor buckets, approval conditions or downgrade classifications. The SBA asset
rules use the engine's existing default and strategy methods. Default and downgrade costs ship (the
Sr. Unsecured tables above); reinvestment, spreads, transaction costs, investment expense and the
holdings' SBA categories (your approvals) remain your inputs.
BSCR, mass lapse, regions, the economic balance sheet and regulatory packs are outside EBS here.
SBA BEL is never below zero, where the standard approach can be negative. A pooled block has no
check that its assets are sufficient: only standalone blocks get a deficit. The lapse stresses
move the main lapse scale only, not lapses under a secondary guarantee, extended-term lapses,
partial withdrawals or annuitisation elections. Every liability cash flow lands at month end, so a
premium due at the start of a month is discounted a month too long. The standard approach is one
path, with no time value of options and guarantees. The nine scenarios apply each year's shift at
the end of the year, and longer rates do not anticipate shifts still to come. A scenario file a
close gives is run as given: it is not checked against the entered risk-free curve and need not hold
nine scenarios. An asset bought during one close's projection and in the next close's holdings file
is then a holding at the valuation date: it reads the default cost tables from year 1 again. Only
the Sr. Unsecured tables ship.

Entity BEL is the signed sum of its block BEL values, including negative pooled values.
The same signed composition forms its annual path. Standalone deficits alone use
`max(BEL + LapC - actual held assets, 0)` for each standalone account; risk margin
is excluded and other accounts' surpluses do not offset the deficit. For an SBA block the
held amount is the solve's own starting position before scaling: the holdings the
SBA holds (every holding but those marked not eligible) at market value plus accrued interest, plus the
standalone opening cash. Holdings marked not eligible do not count, even when they
would cover the requirement. A standard-approach standalone block counts all its holdings.

The EBS standard helper explicitly discounts liability outgo minus premiums, so its sign is
consistent with positive SBA required assets. It declares `cashflow_sign: -1`; the generic
PV helper retains its old net-inflow default for other plans. The former standard value is
an exact sign-inversion control, not the EBS liability value.

Lapse cost (Schedule XXVI paragraph 29): supply per-block `lapse_sigma`; the
shocks `lapse_shock_up` and `lapse_shock_down` ship at 0.40 (Schedule I Table 13B,
"all other regions"; one region), and a block given its own value keeps it. The
program applies the stresses itself: the main lapse scale times 1 + the block's up
shock and times 1 - its down shock. No sigma assumption is supplied.
Each stress re-solves every SBA scenario (the nine built, or the close's scenario file's). The larger block-level loss,
floored at zero, selects the direction before sigma/shock scaling. This is
block-level loss selection under paragraph 34A(c)(ii), not per-option selection.
Lapse rates are capped at 100% by the existing projection. No mass lapse or
regions are included. Lapse-sensitive assets are not revalued.
Risk margin (Schedule XXVI para 36): supply `coc_rate`, the risk-free `rm_curve` without an illiquidity
adjustment, and `ecr` per entity, the modified ECR: the capital requirement the risk margin's cost of
capital applies to, which is not the full ECR where the full ECR includes market risk that could be
avoided. Entering the full ECR overstates the risk margin. There are no defaults. ECR runs off in proportion to the entity's
signed BEL path (LapC excluded), with negative projected ModECR floored at zero.
The risk margin follows the Rules' annual grid (para 36(4)): ModECR_t = max(ECR · BEL_t / BEL_0, 0)
at each whole year end t = 0, 1, … of a run-off counted in whole years rounded up (a final part
year is a full year), BEL_t the BEL path at month 12t (the binding scenario's held value for an
SBA block, the PV at month 12t for a standard block), and RM = CoC · Σ ModECR_t / (1 + r_{t+1})^{t+1},
r_{t+1} the `rm_curve` spot for t + 1 years. The BEL paths keep their monthly values so blocks of
different terms compose exactly. Starting entity BEL
must be positive: a nonpositive denominator leaves risk margin unavailable.
The entity margin is allocated using positive block BEL weights `max(BEL, 0)`. Negative
blocks keep their signed BEL and receive known zero RM shares; no negative allocation is
created. Other generic allocation methods retain their original policies.
SBA paths read the existing final binding-scenario asset values; standard paths discount
remaining liability outgo at forward rates. Paths and their time coverage are signed,
portable evidence, not additional projections. For an SBA block, whatever the solved
portfolio holds above the least value still to come is never drawn by a later liability,
so from month 1 the run-off driver is the held value less the least positive value still
to come, and it runs off to zero at the last liability month (the BEL at month 0 is
unchanged). This is an approximation: the surplus's own later earnings are not separated
out. A negative terminal residual within the solver's tolerance is kept with its signed
certificate. Missing, ambiguous or otherwise unbounded temporal coverage leaves RM
unavailable; no future asset value is invented.

These are unvetted methods and reproduction checks, not validated regulatory values.

The plan explicitly opts its SBA and stress solves into the generic numerical
recovery method `solve.args.earned_recovery: midpoint_after_limit`. Its first 20
passes are the ordinary method. If those do not settle, fresh midpoint guesses
may be tried through a hard total of 32 passes, each followed by a real liability
reprojection and asset solve. Settlement still tests the raw actual earned path
against the path used for projection, across every scenario, net/gross path and
month, at the engine's unchanged 1-basis-point tolerance; neither a small damped
step nor an averaged output is accepted. Undeclared/none solves retain their
original 20-pass behavior and answers. Declared/used/pass and actual residual
facts are portable provenance; recovery does not guarantee convergence for an
arbitrary contract or discontinuous strategy.
