# Actuarigo documentation

Actuarigo projects the cash flows of in-force insurance and annuity contracts month by month, with the assets that back them and the reinsurance that covers them. From those projections it calculates reserves, cash values and financial statements, and it values the liabilities on the US statutory and Bermuda EBS bases.

These calculations have not been vetted. Do not rely on them for valuation reporting. Every US statutory and EBS basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation.

## Documents

| Document | What it holds |
|---|---|
| [Quick start](quick_start.md) | Opening the app on the starter model, running a projection and both valuations, and starting a model of one's own |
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
| [Asset classes](asset_classes.md) | The asset classes held as records, and how the cash flows of each are projected |
| [Limitations](limitations.md) | What the model does not do |
| [Validation](validation.md) | What is checked independently of the engine, and what is not |
| [Tables](tables.md) | The sources and hashes of the mortality tables and improvement scales shipped with the model |

Last reviewed: 2026-11-25, 0.1.0.
