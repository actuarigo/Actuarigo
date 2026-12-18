# Actuarigo documentation

Actuarigo projects the cash flows of in-force insurance and annuity contracts month by month, with the assets that back them and the reinsurance that covers them. From those projections it calculates reserves, cash values and financial statements, and it values the liabilities on the US statutory, Bermuda EBS and IFRS 17 bases.

These calculations have not been vetted. Do not rely on them for valuation reporting. Every US statutory, EBS and IFRS 17 basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation.

## Documents

| Document | What it holds |
|---|---|
| [Quick start](quick_start.md) | Opening the app on the starter model, running a projection and the three valuations, and starting a model of one's own |
| [Fixed deferred annuity](products/fixed_deferred_annuity.md) | Single and flexible premium deferred annuities credited at a declared rate |
| [Fixed indexed annuity](products/fixed_indexed_annuity.md) | Deferred annuities with indexed strategies and a fixed account, and the GLWB rider |
| [Payout annuity](products/payout_annuity.md) | Immediate and deferred payout annuities, single and joint life, with certain periods and refunds |
| [Term life](products/term.md) | Level term, and the period after the level premium ends |
| [Whole life](products/whole_life.md) | Participating and non-participating whole life |
| [Preneed](products/preneed.md) | Preneed whole life, with growing and graded death benefits |
| [Endowment](products/endowment.md) | Endowments, pure endowments and money-back plans, with or without profits |
| [Universal life](products/universal_life.md) | Universal life, with secondary guarantees |
| [Indexed universal life](products/indexed_universal_life.md) | Universal life with indexed strategies and a fixed account |
| [Interest-sensitive whole life](products/interest_sensitive_whole_life.md) | Whole life with a fund credited at a declared accumulation rate |
| [EBS](ebs.md) | The Bermuda economic balance sheet basis: best estimate liability, lapse cost and risk margin |
| [US statutory](us_statutory.md) | The US statutory reserve bases: the legacy methods and VM-20 |
| [IFRS 17](ifrs17.md) | The IFRS 17 general model: cohorts, fulfillment cash flows, the risk adjustment, the contractual service margin and the disclosures |
| [Asset classes](asset_classes.md) | The asset classes held as records, and how the cash flows of each are projected |
| [Limitations](limitations.md) | What the model does not do |
| [Known issues](known_issues.md) | Issues in 0.3.0, workarounds and open IFRS 17 measurement findings |
| [Validation](validation.md) | What is checked independently of the engine, and what is not |
| [Tables](table_library.md) | A model's tables, the tables shipped with the program, and tables to and from Excel |

The repository also holds the [sources and hashes of the shipped tables](tables.md).

Last reviewed: 2026-12-15, 0.3.0.
