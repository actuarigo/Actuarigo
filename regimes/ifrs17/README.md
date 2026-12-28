# IFRS 17

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

This folder is the program's: it is built into Actuarigo (`regimes/regimes.go` embeds it), and a
valuation names it as `basis: ifrs17`. Nothing is copied into the model; the program writes these
files into the model's run store and a close snapshots them like any input. Turning IFRS 17 on
writes nothing into the model's folder but the closes themselves.

## What the basis is

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

IFRS 17 under the general model. Contracts are put into cohorts: by block, then by product type
(unless the block's cohorts are by whole block), then by the year they were issued in, then by
profitability at initial recognition (IFRS 17 14 to 24). Each cohort is measured
by its fulfillment cash flows, the present value of its future cash flows at a current discount
curve plus a risk adjustment for non-financial risk, and its contractual service margin, the
profit not yet earned, set at the cohort's initial recognition and rolled forward at each later
close by subsequent measurement. The premium allocation approach and the variable fee approach
are not offered.

This version puts the contracts into cohorts and values each cohort's fulfillment cash flows, at
the current curve and at the cohort's locked-in curve, the risk adjustment for non-financial risk,
and the contractual service margin and loss component with the liability for remaining coverage.
It runs the analysis of change inside each close and turns the cohorts' measurement into the
statement, the two reconciliations and the disclosures. A valuation can name `basis: ifrs17`,
give the inputs below, run a close and sign it. The payout annuity is the first product the basis
is checked on, by hand and by an independent check script; the other products run through the
same steps and are checked on the acceptance models.

Each close says, once, what IFRS 17 does not cover for every product, and once for each line it
values, what it does not cover for that line's product (the table under Limitations).

## Inputs and blanks

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

Nothing is required, and nothing the program supplies is asked for: the products' defaults, the
stresses' definitions and the cohorts' rules come with the basis. Each input below is blank unless
given, and a blank means what it says here: a blank never stops a save or a run.

### Settings (the valuation file's `settings:`)

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

| Setting | What it is | Blank |
|---|---|---|
| `current_curve` | The current discount curve: a curve of each close's curves file. | None. The close cannot measure anything, and sign-off waits until a curve is chosen. |
| `ra_method` | How the risk adjustment is found: `stressed_pv` (the present value of the stressed less the base net cash flows, outflows less premiums, at the current curve), `cost_of_capital`, or `supplied`. Per entity; a line may have its own. | `stressed_pv`. |
| `ra_supplied` | Under `supplied`, per line: `{share: 0.05}`, a share of the line's present value of outflows at the current curve, or `{amount: 125000}`. | None. Under `supplied` a line given neither has no risk adjustment, said once for the line. Not read under the other methods. |
| `maintenance_expense_share` | The share of the projection's maintenance, per-policy, per-premium and claim expenses that counts as attributable, from 0 to 1. Per entity; a line may have its own. | 1: all of them. |
| `acquisition_expense_share` | The share of the projection's acquisition expenses that counts, from 0 to 1. Per entity; a line may have its own. | 1: all of them. |
| `ra_coc_rate` | Under `cost_of_capital`, the cost-of-capital rate. | None. Under `cost_of_capital` the risk adjustment cannot be calculated, and sign-off waits until it is given. Not read under `stressed_pv`. |
| `ra_mortality_shock`, `ra_longevity_shock`, `ra_lapse_up_shock`, `ra_lapse_down_shock`, `ra_expense_shock` | The sizes of the risk adjustment's five stresses (below), per entity: mortality rates times 1 plus the shock, mortality rates times 1 less the shock, lapse rates times 1 plus or 1 less the shock, maintenance expenses times 1 plus the shock. | None. That stress is not run and adds nothing to the risk adjustment; the close says so once for the stress. |
| `ra_correlation` | The correlations between the stresses' losses: a CSV file per entity (below). | The larger of the two lapse losses, plus the larger of the mortality and longevity losses, plus the expense loss. |
| `ra_confidence_level` | The confidence level the risk adjustment corresponds to, for the disclosure (IFRS 17 119). It is given, never calculated. | None. The disclosure says it is not given. |
| `premium_experience` | Whether premiums received that differ from those expected relate to `future_service` (the difference adjusts the contractual service margin) or `current_service`. | `future_service`. |
| `coverage_units_discount` | Whether coverage units are discounted at the `locked_in` curve or not at all (`none`). | `locked_in`. |

A setting that may vary by line takes the same form as one that varies by block:
`maintenance_expense_share: {default: 0.8, lines: {term: 1.0}}`. A line's value wins over its
entity's (`entities:`), which wins over `default:`.

The expense shares multiply expense amounts the projection already produced: nothing is
projected again. Commissions of every kind and premium tax always count in full; no share
touches them. Amounts given in a close's actuals are taken as they are, never multiplied.

### The valuation file's `ifrs17:` key

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

```yaml
ifrs17:
  lines:
    term: {coverage_units: death_benefit, investment_component: none, illiquidity_premium: 0.0, finance_income: profit_or_loss, onerous_ra_load: 0.05}
    fda:  {in_scope: false}
  blocks:
    general: {cohorts_by: whole_block}
  groups:
    no_significant_risk_margin: 0.10
  treaties:
    coins_term_50: {non_performance: 0.01}
  opening: fresh_start
```

Each line of the model may be given; a name that is not a line of the model is an error.

| Key | What it is | Blank |
|---|---|---|
| `lines.<line>.in_scope` | Whether the line's contracts are insurance contracts under IFRS 17. Whether a contract transfers significant insurance risk (IFRS 17 B17 to B23) is the user's judgment; no test is made. A line whose contracts would qualify for the variable fee approach is marked out of scope. | In scope. |
| `lines.<line>.coverage_units` | The quantity of service by which the contractual service margin is released: `death_benefit`, `annuity_payment`, `account_value`, `policies` or `premium`. | The program's default for the line's product. |
| `lines.<line>.investment_component` | What is repaid to the policyholder in every case: `cash_value`, `account_value` or `none` (below). | The program's default for the line's product. |
| `lines.<line>.illiquidity_premium` | Added to every rate of the current curve for the line. | 0. |
| `lines.<line>.finance_income` | Insurance finance income or expenses all in profit or loss (`profit_or_loss`), or split with other comprehensive income (`oci`). | `profit_or_loss`. |
| `lines.<line>.onerous_ra_load` | The risk adjustment load the onerous test at initial recognition uses, as a share of outflows. | The product's ratio of risk adjustment to the present value of outflows at the prior close. At a first close, or with no ratio there (the product had no contracts, or its risk adjustment was not calculated), no load: contracts are tested for a loss without a risk adjustment, and the close says so once for the product. |
| `blocks.<block>.cohorts_by` | How the block's cohorts are formed: by product type (`product_type`: a cohort holds one product type's contracts) or by whole block (`whole_block`: the block's contracts of every product type share their cohorts). A name that is not a block of the valuation's entities is an error. | `product_type`. |
| `groups.no_significant_risk_margin` | The margin, as a share of the present value of premiums: a profitable contract whose result at initial recognition is profitable by at least this much is put in the cohort with no significant possibility of becoming onerous. | No contract is put in that cohort. |
| `treaties.<treaty>.non_performance` | The share of the reinsurer's expected recoveries of claims lost to its non-performance (IFRS 17 63), taken off the recoveries of the treaty's cohorts of reinsurance held. A name that is not a treaty of one of the model's lines is an error. | 0: no loss from the reinsurer's non-performance. |
| `opening` | At the first close of a block already in force: start fresh (`fresh_start`) or take imported opening balances (`given`). No transition approach is calculated. | `fresh_start`. |

Two lines that share cohorts (two lines of one product type in a block, or any two lines of a
block by whole block) but choose differently for `finance_income`: the cohorts keep the choice of
the first of them in the model's order, the other reads it, and the close says so once (IFRS 17
88). The locked-in curve's illiquidity premium is the first line's in the same way.

### The investment component

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

- `cash_value`: the cash surrender value of every contract that leaves in the month, whatever
  the cause, capped at what is paid on that exit.
- `account_value`: the same, with the account value less surrender charges, and partial
  withdrawals and annuitized account values whole. A positive market value adjustment paid on a
  full surrender is therefore a claim, and is in insurance revenue and insurance service expenses.
  A negative one lowers the investment component to what is paid. Each in-force record has its own:
  one record's negative adjustment does not reduce another's positive one. In the actuals file, give
  a positive adjustment in the claims and leave it out of the investment components. Included there,
  it counts as an investment component above the expected one and adjusts the margin or the loss
  component. One exception: where the prior close was made by version 0.3.0 or earlier, the close's
  expected amounts still hold a positive adjustment as an investment component. In that one close,
  give it in the investment components as well as in the claims, and in the claims only from the
  next close. Given in the claims only in that close, it makes the service result too low and the
  margin and the total liability too high, with no message.
- `none`: nothing.

The program's defaults by product type: term and payout annuities `none`; whole life,
endowment and preneed `cash_value`; universal life, interest-sensitive whole life, indexed
universal life and the deferred annuities `account_value`. The coverage units' blanks are the
death benefit for the life products, the payment in force for payout annuities and the account
value for deferred annuities. These are the program's defaults, not the Standard's: each is a
judgment, and the user may change it per line.

## Cohorts

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

A contract's cohort is its block, its product type, the year it was issued in, its profitability
and its entity (`groups.yaml`), named in that order (`general/term/2025/onerous/ifrs_co`). A line
in no block of the structure is keyed by its entity in the block's place. In a block whose
`cohorts_by` is `whole_block` the product type is left out (named `whole_block` in the label,
blank in the files): the block's contracts of every product type issued in one year with one
profitability share a cohort, so an onerous product's contracts and a profitable one's can be
measured together. A cohort never holds contracts of two blocks, and so never of two entities.
The issue year is the entity's fiscal year, or the calendar year for an
entity with no fiscal year end. Profitability is decided once, when the contract is first
recognized: its cash flows from the close on are valued at the current curve plus the line's
`illiquidity_premium`, and the premiums it paid before the close (the in-force file's premiums
paid, or rebuilt from its premium) count as received. The result, the outflows less the inflows
plus the risk adjustment load times the outflows, as a share of the premiums, puts it in the
onerous cohort above 0, in the cohort with no significant possibility of becoming onerous at or
below minus `no_significant_risk_margin`, and otherwise in the remaining cohort (Other).
The load is the line's `onerous_ra_load`, else the product's ratio of risk adjustment to the
present value of outflows at the prior close; at a first close, or with no ratio there, there is
no load, and the close says so once for the product. Contracts are
first recognized at the close they first appear in; a contract keeps its cohort at every later
close, whatever later assumptions or curves say. A change of a block's `cohorts_by` after a close
applies to the contracts recognized afterwards: the close says so once for the block. Only the
contracts new at a close are measured for it: each is projected on its own to decide its
profitability, and then again in its cohort's cash flows, so a new contract is projected twice
and a carried one once. The close says how many contracts were projected once more this way.

At the first close, with `opening: fresh_start`, every in-force contract is recognized there
and its cohort takes that close's curve; a cohort whose contracts were all issued in the fiscal
year to date is initially recognized in the period, and for contracts issued before it the close
says once that their cohorts start with no history. Those contracts are not tested for a loss:
their profitability is Other and they are not projected a second time. With `opening: given`, the cohorts come from
the imported file of each contract's cohort and each cohort's `locked_in_curve` from the opening
balances, which name each cohort by its label on a row of its block and entity; a contract not in
the import is new at the close.

Each cohort's locked-in curve is the current curve at its initial recognition plus its first
line's illiquidity premium, kept as a curve file and never re-set from a later market.

## Fulfillment cash flows

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

Each in-scope record is projected once in its cohort, on the current curve's own forward rates (one scenario),
or on the scenarios of a file the close's curves file gives under the set name
`ifrs17_stochastic` (then every amount below is the mean over the file's scenarios). The
scenarios must be consistent with the current curve (IFRS 17 B44): that is the user's
responsibility. The projection's cash flows are then valued, without projecting again, at the
current curve plus the line's `illiquidity_premium`, each kind of cash flow at its own time in the
month:

- premiums received;
- claims: death benefits, surrenders (with maturities and partial withdrawals), annuity payments,
  annuitized account values, living rider claims and cash dividends, less the investment
  component;
- the investment component (above);
- expenses: the attributable share (`maintenance_expense_share`) of the maintenance, per-policy,
  per-premium and claim expenses, premium tax, and the renewal commissions (less the chargebacks
  made after the policy's first policy year);
- acquisition: the attributable share (`acquisition_expense_share`) of the acquisition expenses,
  and the heaped commissions (less the chargebacks made in the policy's first policy year), in
  full. A commission item is heaped or renewal as it says (`heaped` on the item); an item that
  does not say is heaped in policy year 1 and renewal after;
- policy loans paid out, less the loans repaid from benefits.

The fulfillment cash flows before the risk adjustment are the claims, the investment component,
expenses and acquisition, less premiums, plus policy loans. The rest of the maintenance and
acquisition expenses are not attributable to the contracts: they are left out, and the close says
how much (present value) for each line where it is not 0. An indexed contract's hedge is not a
contract cash flow and is left out, said once for the line. The first 12 months of each amount
are kept, undiscounted, with the coverage units of each month (the death benefit or the account
value in force at the start of the month, the payment in force in the month, the policies in
force, or the premium) and their discounted sum.

The limitations of the fulfillment cash flows are listed under Limitations below.

## Risk adjustment

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

The risk adjustment for non-financial risk (IFRS 17 37, B86 to B92) is what the company would
want to be paid for carrying the uncertainty in its insurance outcomes other than market risk:
how long people live, how many stop paying, what the business costs to run. No method is set
for it. Each cohort's risk
adjustment is found by one of three methods, chosen by `ra_method` per entity, with a line's own
choice winning:

- `stressed_pv` (the blank): five stresses are run on the cohort's cash flows, each a change to
  one assumption: mortality up, longevity (mortality down), lapses up, lapses down and
  maintenance expenses up. A stress's loss is the cohort's fulfillment cash flows at the current
  curve under the stress less those of the base, never below 0. The losses are combined into one
  amount, and that amount is the risk adjustment. The sizes of the shocks are the user's
  (`ra_mortality_shock` and the others, per entity). The program does not find the confidence
  level they correspond to: the user calibrates the shocks to the level they disclose
  (`ra_confidence_level`, IFRS 17 119), and that statement is theirs.
- `cost_of_capital`: the same combined amount is taken as the capital the cohort needs today.
  It runs off over the future years in proportion to the cohort's present value of future
  outflows at each year end, and the risk adjustment is the cost of holding it at
  `ra_coc_rate`, discounted at the current curve, on the same annual grid as the EBS risk margin.
- `supplied`: the user gives the risk adjustment per line, as a share of the line's present
  value of outflows at the current curve (`{share: 0.04}`) or as an amount (`{amount: 1200}`).
  No stressed projection is run for a supplied line.

A stress whose shock is blank is not run and adds nothing to the risk adjustment; the close says
so once for the stress. A stress that changes nothing a line's product has (lapses on a payout
annuity) projects nothing again: the line's stressed cash flows are its base ones, read by key.

**The combination.** With `ra_correlation` given (a CSV matrix per entity, whose first row and
column name the five stresses `mortality_up`, `longevity`, `lapse_up`, `lapse_down` and
`expense_up` in any order), the combined amount is the square root of the losses times the
matrix times the losses. The matrix must be symmetric, with 1 on the diagonal and every entry
from −1 to 1; a matrix that breaks one of these is refused with the row and column named. A
matrix that is not positive semi-definite is used as it is, and the close says so once. Blank,
the combined amount is the larger of the two lapse losses, plus the larger of the mortality and
longevity losses, plus the expense loss.

There is no diversification between cohorts: each cohort's risk adjustment stands alone, and a
line's, a block's or an entity's is the sum of its cohorts'.

Whatever the method, a cohort's risk adjustment is never below 0. Each line's ratio of its
cohorts' risk adjustment to their present value of outflows at the close is shown in the close's
results. The onerous test at initial recognition at the next close reads it as the product's
load when its `onerous_ra_load` is blank (a typed load wins), and says so once for the product; at
a first close, or with no ratio at the prior close, there is no load, said once for the product.

### The supplied amount across the analysis of change

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

This is a convention of the program, not something the Standard sets. A supplied **share** needs
no convention: on every step of the analysis of change the risk adjustment is the share times
that step's present value of outflows.

A supplied **amount** is the line's risk adjustment at the close, shared between its cohorts in
proportion to their present value of outflows. On each step of the analysis of change before
the step for changes in non-financial assumptions, a cohort's risk adjustment is its opening risk
adjustment moved in proportion to its present value of outflows on that step. From that step on
it is the cohort's share of the amount supplied. A cohort first recognized at this close has no
opening: it takes its share of the amount on every step.

So every change in the supplied amount beyond what the movement in the present value of
outflows explains counts as a change in non-financial assumptions and adjusts the contractual
service margin, whatever the reason the user changed it.

One line over one close, opening risk adjustment 1,000 on a present value of outflows of 50,000:

| Step | Present value of outflows | Risk adjustment | Change | Where it goes |
|---|---:|---:|---:|---|
| Opening | 50,000 | 1,000 | | |
| Expected runoff | 47,500 | 950 | −50 | Released to insurance revenue |
| Contracts initially recognized in the period | 52,500 | 1,050 | +100 | Their measurement at initial recognition |
| Changes in non-financial assumptions (1,200 supplied) | 52,500 | 1,200 | +150 | Adjusts the contractual service margin |
| Closing | 52,500 | 1,200 | | |

With the analysis of change in the close, each close where a line's risk adjustment is supplied
as an amount says so once for the line, with that close's figures: "spia: the risk adjustment was
supplied as an amount. Its change of 200 is split as runoff −50 (insurance revenue), contracts
recognized in the period +100, and an assumption change +150 (adjusts the CSM)." A step that
moves nothing is left out of the split, and a change from experience in the period is named as
experience. A first close says the amount alone ("spia: the risk adjustment was supplied as an
amount, 1,200 at this close.").

The limitations of the risk adjustment are listed under Limitations below.

## CSM and loss component

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

Each cohort's contractual service margin (CSM) is the profit it has not yet earned; a cohort whose
fulfillment cash flows exceed what it brings in has no CSM and a loss component instead (IFRS 17
38, 43 to 52). A close works both out per cohort from the analysis of change, which the basis runs
inside the close: each step of it changes one input, so each step's change in a cohort's
fulfillment cash flows (at its locked-in curve) and risk adjustment has one cause.

- **Initial recognition.** A cohort new at the close has a CSM of the cash it is expected to bring
  in, less what it is expected to pay out: minus its fulfillment cash flows and risk adjustment,
  net of the cash flows that already happened between its contracts' issue and the close
  (premiums received less acquisition costs, claims and expenses paid). Those come from the
  cohort's rows in the actuals file, else its share of its line's rows by the premiums its
  contracts paid, else, where the line has no premiums row, the premiums its contracts paid before
  the close (said once per line) less their share of the line's acquisition row: their premiums
  paid over those of all the contracts
  recognized in the period plus the expected premiums of the period of the cohorts recognized
  before (at a first close, the contracts recognized then take the whole row). The
  contracts recognized in the period take at most their line's whole rows: where they paid more
  than the line's premiums row, they take the whole of each row and the contracts recognized
  before take none of it (said once per line). A premiums row of zero is zero, not blank: no
  premium was received, so neither the contracts recognized in the period nor those recognized
  before show a premium, and the new contracts take no share of the line's claims and expenses
  rows. The acquisition row is still read: it is shared as with no premiums row, the premiums paid
  and expected serving only as weights. If
  that amount is negative the cohort is onerous: the CSM is 0 and the loss is its loss component.
  At a first close, a cohort whose contracts were all issued before the period starts fresh, with
  nothing before the close: it has no loss component, and its CSM is 0 when its fulfillment cash
  flows plus its risk adjustment are 0 or more, and minus that amount when it is less. Nothing goes
  to the period's result; a later unfavorable change beyond its CSM gives it a loss component then. A cohort recognized at the close has no accretion and no release.
- **Subsequent measurement.** At a later close the cohort's opening CSM is accreted at its
  locked-in curve over the months since the prior close, then adjusted by the changes that relate
  to future service: contracts joining the cohort (with their cash before the close), the model and
  method change, the experience of the in-force, the change in non-financial assumptions, the
  premiums received against those expected (unless `premium_experience` is `current_service`),
  and the investment components paid against those expected. Changes in interest rates never
  adjust it. A favorable total first reverses the loss component and the rest raises the CSM; an
  unfavorable total lowers the CSM to 0 and the rest raises the loss component. Part of the loss
  component is then allocated against the period's expected claims, expenses and release of risk
  adjustment, all of it once no coverage is left. Last, the CSM is released in proportion to the
  coverage units provided in the period against those provided and still to come.
- **Cohorts whose contracts have all left.** A cohort that opens with a CSM or loss component and
  has no contracts left at the close is valued with no fulfillment cash flows, no risk adjustment
  and no coverage units to come: its whole CSM is released and its whole loss component
  allocated (IFRS 17 44(e), B119, 50(a) and 52), and it closes at 0, with its balance rows and its row
  in `ifrs17_cohorts.csv`. Later closes do not value it, unless it still has outstanding claims.
- **Locked-in curve.** Each close writes the cohort's locked-in curve rolled forward on its own
  forward rates to the close's date, never from a later market, and the next close reads it.
- **Outputs.** The liability for remaining coverage is each cohort's fulfillment cash flows at the
  current curve, risk adjustment and CSM, summed to the line, the block and the entity. Every
  cohort is in exactly one block (or, for a line in no block, one entity), so the block and entity
  totals leave nothing out. A cohort can hold contracts of more than one line (two lines of one
  product type in a block, or any lines of a block by whole block): such a cohort is counted in
  its block's and its entity's totals only, never in a line total, so nothing is counted twice,
  and a line total that leaves such a cohort out says so in one note. `ifrs17_cohorts.csv` in the
  close has one row per cohort: its label ("Whole life 2025 · Other", "2025 · Other" in a block by
  whole block; the one the actuals and opening balances files take, within the block), its entity,
  block, product (by its product page's name; blank in a block by whole block),
  issue year and profitability, the measurement at the close and every item of the roll-forward,
  and its locked-in curve's file. A cohort of reinsurance held has its treaty in the block column
  and no product or profitability.
- A close whose prior is not signed, or a first close, measures every cohort at initial
  recognition; a cohort in imported opening balances with no prior close takes only accretion and
  release, said once.

## Statements and disclosures

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

Each close turns the cohorts' measurement and how it moved into three files, each with the unvetted
note and "These are not IFRS 17 financial statements." in its header, each in the signed hash and
compared when the close is verified. A `coverage` column says `issued` for contracts issued and
`held` for reinsurance contracts held (below); each entity has a total row of each.

- **`ifrs17_statement.csv`**, one row per block (and, in a block whose cohorts are by product
  type, first one row per product in it), then a total per entity: insurance revenue, insurance
  service expenses, the insurance service result, insurance finance income or expenses in profit
  or loss and in other comprehensive income, the liability for remaining coverage and for
  incurred claims, and the block's net position shown as an asset or a liability by its sign
  (IFRS 17 78 to 80). The entity's total adds up its blocks' assets and liabilities apart.
- **`ifrs17_reconciliation.csv`**, per cohort, per block and per entity, a `level` column saying
  which, with the cohort's place (entity, block, product, issue year, profitability) in its
  columns: the two reconciliations from opening to closing
  (IFRS 17 100 and 101). The first has the liability for remaining coverage without the loss
  component, the loss component and the liability for incurred claims as columns; the second the
  present value of future cash flows, the risk adjustment and the CSM. Each row is named in words:
  revenue, incurred claims and expenses, the acquisition cash flows' amortization, losses on onerous
  cohorts and their reversals, the changes in estimates that adjust the CSM and those that do not,
  contracts initially recognized, the CSM release, the risk expired, experience adjustments, the
  finance income or expenses and the cash flows paid and received (IFRS 17 103 and 104).
- **`ifrs17_disclosures.csv`**, per block and per entity (a `level` column): the analysis of insurance revenue (106); the
  contracts initially recognized in the period, onerous and not apart (107); the CSM's expected
  release by band, within 1, 2, 3, 4 and 5 years, 5 to 10 and over 10, each band the closing CSM
  by the cohort's share of discounted future coverage units in it, with no future accretion and no
  contracts recognized later (109); the risk adjustment's method per line, how the stresses are
  combined and the confidence level given, "Not given." when blank (117 and 119).

How each amount is worked out, per cohort:

- **Insurance revenue** is the expected claims and expenses of the period without investment
  components, less the part allocated to the loss component, plus the change in the risk
  adjustment less its loss component part, plus the CSM release, plus the acquisition cash flows
  recovered in the period (by coverage units, as the CSM), plus the premiums received against
  those expected when `premium_experience` is `current_service`. Expected amounts are the prior
  close's for the months between the closes.
- **Insurance service expenses** are the actual claims without investment components and
  expenses, the acquisition cash flows' amortization and those paid above or below expected,
  losses on onerous cohorts less their reversals, less the loss component allocated. The change in
  outstanding claims is added for the block and the entity.
- **Insurance finance income or expenses** are the change in the fulfillment cash flows at the
  current curve not explained by the future-service changes at the locked-in curve or by the
  period's cash flows, plus the CSM's accretion.
- **Outstanding claims** are the actuals file's `outstanding_claims` rows: a cohort's own row, else
  its share of each of its lines' rows by the cohorts' expected claims of the period (as the actual
  claims are shared; an equal share where the line's cohorts expect none). Each close keeps a
  cohort's amount for the next close, also for a cohort whose contracts have all left, which is
  valued again until its outstanding claims are 0.
- **Actual amounts no cohort expects.** Where none of a line's cohorts recognized before expected
  an item in the period (premiums, claims, expenses or acquisition cash flows) but the actuals file
  gives the line a row, the statements share the row, after the share of the contracts recognized
  in the period, among those cohorts by their coverage units of the period, or in equal shares where
  they have none (said once per line). The CSM does not take these amounts: premiums count as
  current service in revenue, the others as service expenses. The statements' cash rows add up to
  the actuals file.
- **Investment components in the actuals.** The claims rows include them, so contracts recognized
  in the period take the same share of a line's investment components as of its claims (IFRS 17 24,
  44, 84 and 85). The difference between the investment components expected and the actual ones
  adjusts the CSM before its release, or the loss component, also where none was expected (44(c),
  B96(c), 48 to 52). A line's cohorts recognized before share its row by the weight they share its
  claims by: the claims each expected in the period, investment components included. Where none
  expected any investment components, a sole cohort takes the row. With several, nothing says
  whose it is: the amount shows in insurance claims, no CSM takes it, and sign-off waits for the
  amounts by cohort. Until then the figures of the cohort it belongs to are wrong. With R the amount
  and f the share of the CSM released in the period: insurance service expenses are too high by R
  (85), insurance revenue is too high by R × f, the insurance service result is too low by
  R × (1 − f), and the closing CSM is too high by R × (1 − f). In an onerous cohort with no CSM the
  loss component is too low by R instead: the claims are too high by R and the losses on onerous
  contracts too low by R, so the period's service expenses are right and the later ones are not.
  Sign-off waits too where the actuals give a line or a cohort more investment components than the
  claims that include them, and where a cohort's own investment components are more than its share of
  its line's claims. Investment components of 0 never hold it.
- **One weight for claims and investment components: a limitation.** The weight does not look at how
  much of each cohort's expected claims were investment components. So where the actuals give both for
  a line with several cohorts, a cohort can show insurance claims, and a difference between expected
  and actual investment components, that it did not have, also when the line's actuals equal the
  forecast. The line's insurance claims and its total difference are right. Its closing CSM, loss
  component, insurance revenue and insurance service result can differ from those with the amounts
  given by cohort, above all where the difference takes a cohort from a CSM to a loss component or
  back. The close says in its note that the amounts are shared. Giving both by cohort avoids it.
- **Claims or investment components left blank.** Where the actuals give investment components and
  no claims, for a line or for a cohort, the claims are taken as the investment components given: no
  insurance claims. This is the exception to a blank being taken as expected, and it holds for
  investment components of 0 too. It does not hold for a line one of whose investment component rows
  names a cohort the close does not have: the claims are then taken as expected. Where the actuals give a line's claims and no investment components,
  the ones each cohort expected are taken out of its share of the claims, which can leave its
  insurance claims below zero. The close names the lines and cohorts of both in its note on expected
  amounts and can be signed.
- **Payable and paid.** B96(c) is about the investment component that became payable in the period.
  A close takes the actuals' investment components as that. It has no row for one payable and not yet
  paid. Give one, in the claims and in the investment components, in the period it becomes payable,
  also when it is paid in a later period, and do not give it again or as an outstanding claim. The
  close then leaves the amount still owed out of the liability for incurred claims and shows it as
  paid. An investment component given as an outstanding claim counts in insurance service expenses
  until it is paid, and the CSM takes it only then. The CSM released in between is not put right.
- **Commission in the actuals file**: commission paid on policies in their first policy year is
  given under `acquisition`, later commission under `expenses` (the template says so).
- **Three balances** are kept per cohort for the next close: the acquisition cash flows not yet
  recovered (at initial recognition those paid before the close plus the present value of those to
  come at the locked-in curve), the accumulated other comprehensive income, and the liability for
  remaining coverage (a cohort whose contracts have all left is valued again while it is not 0).

The whole change in the risk adjustment is in the insurance service result: the choice to split
out its finance part (IFRS 17 81) is not offered in this version. A line's `finance_income: oci`
splits the finance income or expenses (IFRS 17 88(b)): profit or loss takes the unwind at the
locked-in curve and the CSM's accretion, other comprehensive income takes the rest, so the
period's other comprehensive income is the change in the accumulated amount, the fulfillment cash
flows at the current curve less those at the locked-in curve. A line of a product with an account
value always reads profit or loss in this version, said once in the close.

The analysis of change's rows are named in IFRS 17's words in `movements.csv` (methodology,
expected movement, contracts initially recognized, experience, non-financial and financial
assumptions); the asset experience row keeps its own name.

Each cohort's, each block's and each entity's reconciliations are checked to close exactly (a
block's rows are its cohorts' sums): each row is the
exact sum of the amounts it is built from, rounded once per step as computed, and once those
roundings are taken out the opening plus the rows must equal the closing to the last digit. One
that does not is a requirement that holds sign-off: it means the program is wrong, not an input.

## Reinsurance held

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

A line with a reinsurance treaty has its contracts issued measured gross, as before, and its
treaties measured as reinsurance contracts held (IFRS 17 60 to 70A, B119C to B119F). The held side
reads the ceded cash flows of the same projections the underlying cohorts read: nothing is
projected again.

- **Cohorts.** One cohort per treaty, issue year and entity (`held_groups.yaml`), over the records
  the treaty cedes: a treaty ceding several lines makes one cohort of them, and a record ceded to two
  treaties is a member of a cohort of each. The issue year is the fiscal year of the treaty's
  `effective` date; a treaty with none takes the fiscal year of the close the cohort is first
  measured at. A treaty added at a later close forms its own cohort; the others keep theirs. A held
  cohort is not split by profitability.
- **Fulfillment cash flows.** Amounts are an asset's: what the reinsurer is expected to pay less
  what is paid to it. Paid to the reinsurer: ceded premiums, YRT premiums and the initial premium.
  From the reinsurer: the recoveries of death benefits, rider claims, surrenders and annuity
  payments (less the treaty's `non_performance` share), the allowances, the modco adjustment, the
  ceding commission and the recapture payment. They are discounted at the current curve plus the
  line's illiquidity premium, and at the held cohort's own locked-in curve.
- **Risk adjustment.** The risk transferred (IFRS 17 64): for each underlying cohort, its risk
  adjustment from the treaty's lines gross of the treaty less the same risk adjustment net of it,
  on the same stressed runs and combined the same way, shared by the recoveries.
- **CSM.** At initial recognition the CSM is −(F + R): a net cost is positive and a net gain
  negative, with no floor and no loss component of its own. No cash paid to the reinsurer before
  the close is taken out: the close says so once for each new held cohort.
- **Loss-recovery component.** When an underlying cohort recognizes a loss on onerous contracts,
  the held cohort recognizes the share of that loss the treaty recovers (the PV of the treaty's
  expected recoveries before non-performance over the PV of the underlying cohort's claims, both at
  the current curve; for coinsurance, the quota share) as income, and its CSM moves by the
  same amount (IFRS 17 66A, 66B). The loss-recovery component follows the underlying loss
  components' reversals and allocations in the same shares and never exceeds their recoverable
  part. Changes that adjust the underlying cohort's CSM adjust the held cohort's CSM; those that do
  not (the losses and their reversals) go to profit or loss (IFRS 17 66(c)(ii)).
- **Statements.** Each treaty has one statement row (level `treaty`, the treaty in the block
  column) with the
  reinsurance result as one net amount (the amounts recovered less the allocation of the premiums
  paid; no revenue and no service expenses of its own) and its finance income or expenses, its
  remaining coverage shown in the liabilities' sign; its reconciliations in reinsurance held's
  words, with a line saying the amounts are an asset's; and its disclosures: the reinsurance
  result, the cohorts initially recognized in the period, the expected recognition of the CSM and
  the risk adjustment's method.
- **Roll-forward.** Accretion at the held cohort's locked-in curve; the changes in its fulfillment
  cash flows for future service at that curve adjust its CSM; its CSM is released by coverage units,
  the underlying cohorts' coverage units ceded: for a YRT treaty, each month's underlying units times
  the ceded amount at risk over the amount at risk (on the treaty's basis, at the start of the
  month); for any other treaty, the underlying units times the same share of the claims as the loss
  recovered (before non-performance). The held cohort follows
  its lines' choice of finance income (profit or loss, or split with other comprehensive income).

Assumed reinsurance is measured as the projection's line is, like any contract issued.

## Not supported

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

- The variable fee approach and the premium allocation approach (IFRS 17 45, B101 to B118, 53 to
  59 and 69 to 70A).
- Transition approaches as calculations (IFRS 17 C5 to C24B): opening balances at a first close
  are imported or start fresh.
- An asset for acquisition cash flows paid before a cohort is recognized (IFRS 17 28B to 28F):
  acquisition cash flows are part of a cohort from its initial recognition only.
- Building the discount curve, top-down or bottom-up: the user gives the finished curve.
- The effective yield and projected crediting rate methods for other comprehensive income
  (IFRS 17 B132).
- A projection of future IFRS 17 earnings.
- Contract modification and derecognition (IFRS 17 72 to 77), and recycling other comprehensive
  income on a transfer or derecognition.
- Mapping a general ledger extract into the close's actuals.
- Splitting the change in the risk adjustment into an insurance service part and a finance part
  (IFRS 17 81): all of it is in the insurance service result.
- Other comprehensive income for a product with an account value: its finance income or expenses
  are all in profit or loss.
- Expensing a net cost of reinsurance for past events at once (IFRS 17 65A).
- Explaining the finance result against the returns of the assets backing the contracts
  (IFRS 17 110), and disclosing the discount rates used.

## Limitations

These calculations have not been vetted. Do not rely on them for valuation reporting. These are
not IFRS 17 financial statements.

These are the limitations of this version, in plain words. Each is a choice made so the basis
gives a result now; none is the Standard's.

**Recognition, cohorts and opening balances**

- A first close of a block already in force starts fresh, or takes the opening balances the user
  imports. No transition approach is calculated.
- At a fresh start, contracts issued before the fiscal year are not tested for a loss: their
  cohorts open with no loss component and, where they are a liability, no CSM; the close says once
  that they start with no history.
- Contracts are recognized at the first close whose in-force file holds them. The other triggers
  for recognizing a cohort earlier (IFRS 17 25) are not built.
- A cohort recognized in a period releases no contractual service margin and accretes nothing
  until its next close.
- The cash flows before the close of contracts initially recognized in the period are the actuals
  file's, else the premiums the contracts paid.
- Finer cohorts are only possible by splitting lines; the exception for contracts whose pricing a
  law or regulation constrains (IFRS 17 20) is not built.
- A cohort in imported opening balances is not reconciled at its first close: it takes only its
  accretion and its release, said once. Its measured liability for remaining coverage is still
  its block's and its legal entity's financial position.
- A line with no contracts at the prior close cannot be valued at a later close of the same
  chain: the close cannot open, and the message names the program's internal steps. Add a line at
  the start of a chain, or start a new chain.

**Fulfillment cash flows**

- The contract boundary is the projection's own premium and coverage terms. No test is made of a
  practical ability to reprice, and a treaty's own boundary is the projection's.
- On one forward path there is no time value of options and guarantees. A close that gives a
  scenario file values the mean over its scenarios.
- Timing is to the month, per kind of cash flow.
- Distinct components (an investment component or a service that another standard would account
  for) are not separated.
- Heaped commission is an acquisition cash flow, and renewal commission a maintenance expense. A
  commission item is heaped or renewal as its own election says (`heaped`); an item with no
  election is heaped in policy year 1 and renewal after, so policy year 1 stands for the upfront
  commission (riders follow their base policy's year). A chargeback reduces the acquisition cash
  flows while the policy is in its first policy year, and the expenses afterwards, whichever
  commission it claws back. Acquisition
  cash flows paid above or below those expected are a service expense of the period.
- For whole life, endowment and preneed, the cash value of contracts that die stays in claims, not
  in the investment component; the close says so for the line.
- A deferred annuity's life payments after a guaranteed conversion are not projected: the account
  value is paid at conversion. A deferred annuity's coverage units are its account value in force.
- The coverage units of the life products are the death benefit in force in each month, on the
  contracts in force at its start, whether or not any death is expected: every death benefit the
  contract pays on death in the month, that is the base policies in force times the death benefit
  a death in the month pays (with a participating policy's paid-up additions), the extended term
  amount in force, the accelerated critical illness claimants' residual face, and each term and
  accidental death rider's lives in force times its amount.
- Preneed linked funeral or service promises are not modeled (cash death benefit only); graded,
  refund and escalating benefits are as the projection gives them.
- Reduced paid-up and other continuation elections are not projected (extended term is, as the
  projection elects it); nor are new policy loans or loan repayments.
- Discretionary benefits (dividends, declared crediting) are not separated from financial changes.
- A universal life contract's premiums follow the projection's schedule, not modeled behavior.
- Payout promises beyond a plain fixed payment (indexed increases, commutation) are not projected.
- The valuation's horizon is the IFRS 17 projection's: business still in force at the horizon is
  said once, as for any valuation.
- Assumed reinsurance is measured as the projection's line is, not separately.

**Risk adjustment**

- The onerous test at initial recognition reads the line's `onerous_ra_load`; a blank load reads
  the product's ratio of risk adjustment to outflows at the prior close, and at a first close, or
  with no ratio there, there is no load.
- The risk adjustment's change is not split between insurance service and finance.
- A supplied risk adjustment amount moves with the present value of outflows up to the step for
  non-financial assumptions, and the rest of its change counts as an assumption change that
  adjusts the contractual service margin, whatever the reason it was changed.
- The expense stress scales the maintenance expenses (per policy, per premium and per account
  value); acquisition expenses, premium tax and commissions are not stressed.
- Several rates (the shocks, the shares, the margin) are taken as given, with no range checked
  beyond the shares' 0 to 1.

**Measurement after initial recognition, statements and disclosures**

- Incurred claims are only the outstanding claims the user gives, with no risk adjustment on
  them. A close that gives no outstanding claims after a close that gave some releases them.
- The other comprehensive income option is not available for products with an account value. A
  cohort that mixes such a line with others under the option reads profit or loss whole for the
  account-value line.
- A net cost of reinsurance for past events is not expensed at once (IFRS 17 65A): it is in the
  held cohort's CSM like any other net cost.
- Modco and funds withheld treaties are measured on the contract's settlement cash flows only (the
  modco adjustment, the ceded premiums, the recoveries and the allowances): the withheld assets are
  the cedant's and are not measured as part of the held cohort.
- A held cohort has no liability (asset) for incurred claims and reads no actuals: the reinsurer's
  amounts expected for the period are taken as received.
- A held cohort's locked-in curve takes the illiquidity premium of its first line.
- A held cohort cannot take imported opening balances: it is measured from its initial recognition
  at the first close its lines cede.
- The discount rates used are not disclosed; the curves are the user's inputs.
- The preview of a close does not run the analysis of change: it shows the measurement without
  the roll-forward.

**What each product does not cover**

Each close says the first row once and, for each line it values, its product's row.

| Product | Not covered in this version |
|---|---|
| Every product | Whether a contract transfers significant insurance risk is the user's call. The contract boundary is the projection's own terms. The cash flows are one forward path unless the close gives scenarios, so there is no time value of options and guarantees. Distinct components are not separated under other standards. Incurred claims are only the outstanding claims the user gives, with no risk adjustment on them. Contracts are recognized at the first close whose in-force holds them. No transition approach is calculated: opening balances are imported or start fresh. There is no asset for acquisition cash flows paid before recognition. The risk adjustment's change is not split between service and finance. The discount rates used and the link between finance results and asset returns are not disclosed. There is no premium allocation approach or variable fee approach. |
| Preneed | Linked funeral or service promises are not modeled (cash death benefit only). Graded, refund and escalating benefits are as the projection gives them. Reduced paid-up and other continuation elections are not projected. New loans and loan repayments are not projected. Discretionary benefits are not separated from financial changes. |
| Whole life | The investment component is the cash value as projected, not a minimum repayable in every outcome. Continuation elections, new loans and loan repayments are not projected. Dividends are not separated from financial changes. |
| Term | Nothing more. |
| Endowment | The investment component is the cash value as projected. Extended term and other continuation elections, new loans and repayments are not projected. Coverage units are the death benefit only; an investment-return service is not added. |
| Payout annuity | Indexed increases and commutation are not projected. Certain periods and refunds are not separated as an investment component: by default a payout annuity has none. This is the first product the basis is checked on. |
| Fixed deferred annuity | Life payments after a guaranteed conversion are not projected: the account value is paid at conversion. Coverage units are the account value in force. The other comprehensive income option is not available. Declared crediting is not separated from financial changes. |
| Universal life | Flexible premium behavior is the projection's schedule. New loans and repayments are not projected. Coverage units are the death benefit only; an investment-return service is not added. The other comprehensive income option is not available. |
| Fixed indexed annuity | Life payments after a guaranteed conversion are not projected. Coverage units are the account value in force. The option budget's hedge is the company's asset, not a contract cash flow. The other comprehensive income option is not available. |
| Interest-sensitive whole life | Continuation elections, new loans and repayments are not projected. Declared crediting is not separated from financial changes. The other comprehensive income option is not available. |
| Indexed universal life | Flexible premium behavior is the projection's schedule. New loans and repayments are not projected. The option budget's hedge is not a contract cash flow. The other comprehensive income option is not available. |
