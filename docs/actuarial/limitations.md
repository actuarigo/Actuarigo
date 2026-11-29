# Limitations

This page lists what Actuarigo does not do, and the simplifications it makes, for a reader deciding whether it fits a piece of work. Each product's overview describes what the product does: the [fixed deferred annuity](products/fixed_deferred_annuity.md), [fixed indexed annuity](products/fixed_indexed_annuity.md), [payout annuity](products/payout_annuity.md), [term life](products/term.md), [whole life](products/whole_life.md), [preneed](products/preneed.md), [endowment](products/endowment.md), [universal life](products/universal_life.md), [indexed universal life](products/indexed_universal_life.md) and [interest-sensitive whole life](products/interest_sensitive_whole_life.md). The [asset classes](asset_classes.md), [EBS](ebs.md) and [US statutory](us_statutory.md) documents describe the rest.

## The whole model

- These calculations have not been vetted. Do not rely on them for valuation reporting. Cash flows are projected and valued on projection bases, the US statutory bases and the Bermuda EBS bases. Every US statutory and EBS basis is unvetted: no actuary has signed off the method as built, and it has not been reconciled to a filed valuation. Their amounts are for projection and analysis, not for a statutory filing or a regulatory return.
- The minimum cash values of the US standard nonforfeiture basis are unvetted in the same sense.
- A run has one currency. Amounts are never converted, and there are no exchange rate scenarios.
- Separate account products are not covered: no variable annuities, variable universal life or unit-linked contracts.
- There are no tests of tax qualification. Premiums are not tested against guideline premium or seven-pay limits, and no contract is classed as a modified endowment. A universal life death benefit is held at least at the account value times a corridor factor, from the guideline premium test's factors, a table, or a factor of 1.
- Inputs are checked for form and range, not for plausibility. Rates are decimals (0.05 is 5%) and shares lie between 0 and 1. A credited rate far above the discount rate, or a lapse rate far above experience, runs without comment.
- No input is required. A blank is a value: it loads as zero or as none, and each field states what its blank means.
- Deaths, surrenders and other exits are expected numbers of contracts, fractional, never simulated. Each interest rate scenario is one deterministic path. A stochastic result is a set of scenario runs.
- The time step is a month, and the valuation date is a month-end. Issue dates move to the first of their month, so policy years and anniversaries start on the first of a month, up to a month before the real dates.
- Every cash flow in a month is paid at one point, the cash flow timing, a fraction of the month set once for the projection.
- A liability rate read from an interest rate scenario (a credited rate, or the market rate of a market value adjustment or of dynamic lapse) is read at a tenor the scenario file holds, as given. A tenor the file does not hold is an error, not interpolated from the tenors around it.
- Cash flows after the projection horizon are not projected. Contracts still in force at the horizon either stay in force, with nothing after it counted, or are paid their account value or cash value at the end of the last month. The run warns when a material amount is still in force.
- Published mortality tables and improvement scales ship with the model, each labeled with its source, as do the EBS default and downgrade cost tables and lapse shocks. Every other assumption is an input.

## Across products

- An annuitization on a fixed deferred annuity or a fixed indexed annuity pays the account value out in the month it happens. The payout annuity that follows is not projected. A payout annuity is projected only as a payout annuity line of its own.
- Indexed accounts on fixed indexed annuities and indexed universal life are one account per strategy on one term clock, not a segment per premium. A premium paid during a term earns the whole term's credit. This is exact for a single premium and an approximation for flexible premiums, which can overstate or understate the credit.
- The hedge of an index strategy on a fixed indexed annuity or indexed universal life is optional and off when blank. With it off, the option budget is reported and is not a cash flow.
- With the hedge on, each index strategy pays its option budget when a term starts and receives a payoff when the term ends. These two cash flows are the whole hedge. No option is carried as an asset or valued between them.
- The hedge payoff is on the strategy's whole account value at the term's start. Contracts that leave during the term receive no credit, so their share of the payoff stays with the company, and no allowance is made for them when the options are bought. A premium paid during a term is not hedged.
- The hedge is not ceded under any reinsurance. Of the reserves, only the present value of cash flows includes it. The US statutory reserves do not.
- Policy loans project only each contract's loan balance at the valuation date, grown at the loan rate. There are no new loans, no repayments, no automatic premium loans and no direct recognition, and interest is added to the balance. The one exception is an endowment's survival benefits, which repay the balance.
- Reduced paid-up is not available on any product. A lapse takes the cash value, or extended term on whole life, preneed and term during the premium-paying period.
- A waiver of premium, or any other rider paid as a claim cost, has no disabled-lives state. A policy has at most one secondary life for its riders. Accelerated critical illness is available on preneed, whole life, term and endowment lines, and not on a participating line.
- Reinsurance is coinsurance, modified coinsurance or yearly renewable term. Funds withheld is modified coinsurance with the assets kept by the cedant. Yearly renewable term can apply to what coinsurance and modified coinsurance leave, but coinsurance and modified coinsurance cannot be ceded net of a yearly renewable term treaty. Experience refunds, counterparty haircuts and reinsurer expense charges are not modeled.
- Yearly renewable term cedes the base policy's deaths. It does not cede accelerated critical illness claims or the deaths of the policies left after an acceleration.
- In the app, a valuation has no sign-off and no analysis of change in this release.

## By product

### Fixed deferred annuity

- A contract has one credited rate. Premiums paid at different times do not carry separate rate guarantees.
- Scheduled flexible premiums are paid in full while the contract is in force. There is no assumption for premiums that stop or reduce.
- A partial withdrawal takes no surrender charge and no market value adjustment, including the part above the free amount. The free amount is a share of the account value from the first policy year, and is not reduced by withdrawals already taken in the year.
- Surrender charges run from issue and do not start again when a guarantee period renews. There are no bailout provisions, required minimum distributions, or waivers for nursing home care or terminal illness.
- The death benefit is the account value, or the minimum cash value if greater, with no return of premium and no guaranteed minimum death benefit. Yearly renewable term reinsurance is refused, as there is no amount at risk.
- The market rate of the market value adjustment is read at one named tenor for the whole period. Dynamic lapse is linear in the gap between one market rate and the credited rate.

### Fixed indexed annuity

- A partial withdrawal takes no surrender charge. Above the free amount, it takes the market value adjustment. The free amount, surrender charges and flexible premiums work as on the fixed deferred annuity, with the same limits.
- Nothing is moved between strategies at the end of a term.
- As on the fixed deferred annuity, yearly renewable term reinsurance is refused: there is no amount at risk.
- Dynamic lapse compares the market rate with the declared rate of the fixed strategies only, weighted by value. A contract with no fixed strategy cannot take it.
- The lifetime income rider, also available on the fixed deferred annuity, is single life only. There is no spousal continuation, step-up election, income doubler or death benefit on the benefit base. A maturity age cannot be set with the rider.
- The contracts of a record that have started withdrawals are one pool, whatever age they started at. They share one account value per contract and run out together.

### Payout annuity

- A contract covers two lives at most, and their deaths are independent. Both lives are on the line's one mortality basis, and the second life takes the record's class, smoker status and plan.
- There is no surrender, lapse or commutation of the payments, and no cash value.
- A payment is paid at the cash flow timing of the month it falls due in, not on its date.
- Reinsurance is coinsurance or modified coinsurance only.

### Term life

- There is no conversion to permanent insurance.
- After the level period, the one design is renewal at yearly renewable term premiums. It needs a level face with no return of premium or grading, level premiums for the whole level period and a periodic premium mode.
- A return of premium is paid on death in its years, or at the end of cover to the policies then in force. A lapse is not paid the premiums back. It is paid the cash value, which on the US minimum basis includes the value of a return at expiry.
- Premiums are paid in full while a policy is in force. There is no premium persistency assumption.

### Whole life

- Dividends come from a dividend scale, or bonuses from bonus rates, given as inputs. They are not calculated from experience, and the contribution method is not available.
- Dividends and bonuses are declared at policy anniversaries, never at a calendar year end.
- The dividend options are cash, paid-up additions, premium reduction and accumulation. There is no one-year term option.
- Extended term is not available on a participating line.
- Coinsurance and modified coinsurance are refused on a line that pays dividends from a scale or bonuses in cash. Yearly renewable term is allowed.

### Preneed

- Preneed is projected as whole life, with the same limits, including those on dividends.
- The face grows at the record's fixed annual rate, shaped by its face pattern. Growth linked to a funeral price index, inflation or a scenario is not modeled.
- A lapse is paid the cash value or takes extended term. There is no trust-funded preneed and no refund of premiums on cancellation.

### Endowment

- There is no reduced paid-up and no extended term. A lapse is paid the cash value.
- Survival benefits are a schedule of shares of the face, paid at policy anniversaries before the end of the term.
- The share of the face paid at maturity is an input. It is not worked out from the survival benefits already paid.
- A record with survival benefits cannot be on a line with a nonforfeiture basis.
- There is no cover after the term. With-profits endowments have the whole life limits on dividends.

### Universal life

- The death benefit is option A (level) or option B (increasing). Option C is not available.
- Premiums are the scheduled premium times a share of policies paying by policy year: an expected value, not a group of policies that stop paying.
- At the maturity age the contracts left are paid their account value. Cover does not continue past maturity.

### Indexed universal life

- A death or surrender during a term forfeits that term's index credit. There are no partial-term credits.
- There is no cumulative or alternate minimum credit over several terms.
- There is no overloan protection.
- Dynamic lapse compares the market rate with the fixed strategies' declared rate only. A policy with no fixed strategy cannot take it.
- Option C is not available, and there are no illustration calculations under Actuarial Guideline 49-A.

### Interest-sensitive whole life

- There are no dividends, no reduced paid-up and no death benefit option C.
- Premiums are paid in full while a policy is in force, and there is no dynamic lapse.
- The increased sum assured is not charged a cost of insurance. Its purchase rate pays for its mortality.
- The paying-period factor and the market value adjustment apply to the fund's surrender value only, not to the increased sum assured.
- A market value adjustment cannot be combined with a surrender charge per 1,000 of sum assured.

## Asset classes

- A callable bond is tested for a call on its coupon dates only, against a value trigger, and notice periods are ignored. Market values and analytics ignore the call and are not option-adjusted. Make-whole calls are not modeled.
- Default rates are annual rates net of recoveries, for each asset or by rating. There is no rating migration and no separate loss severity.
- Mortgage loan prepayment is an annual rate set by loan year or by a table. It does not respond to interest rates.
- A CMBS, CLO or ABS tranche repays its principal straight-line over its own payment window. The deal's collateral and other tranches are not modeled, and a CLO has no extension, refinancing or reset beyond an expected call date.
- Equity and equity-like assets, agency and non-agency RMBS and CMOs, residual tranches and esoteric ABS are not held as records. They enter as external asset cash flows.
- Realized gains are recognized at once. There is no interest maintenance reserve and no asset valuation reserve. The holdings of a projection follow one investment strategy, whatever portfolio they belong to.

## EBS

- The Bermuda Solvency Capital Requirement, mass lapse, regions, the economic balance sheet and the regulatory packs are not calculated. The limited-asset caps, fungibility between standalone blocks and the long-term investment credit are not supported.
- The lapse stresses move the main lapse rates only, not lapses under a secondary guarantee, extended term lapses, partial withdrawals or annuitization.
- In the standard approach every liability cash flow is discounted from the end of its month, so a premium due at the start of a month is discounted a month too long.
- The standard approach is one path, with no time value of options and guarantees.
- The risk margin needs the modified capital requirement as an input, and none is calculated. A pooled block has no check that its assets are sufficient: only standalone blocks have a deficit.

## US statutory

- VM-22 is not available. Fixed deferred annuities, fixed indexed annuities and payout annuities issued before 2029 are valued on the legacy methods, as the VM-22 transition allows. A contract issued from 2029, or from 2026 where the entity elects VM-22 early, is counted and reported, not valued.
- Some designs are left out of the valuation and counted by reason: Actuarial Guideline 38 Method II, universal life death benefit option C, a joint-life lifetime income rider and several indexed strategy designs.
- Asset adequacy analysis (VM-30), the asset valuation and interest maintenance reserves, risk-based capital, tax reserves, the annual statement, the principle-based reserving report and VM-31 are not available.
- Scenarios from the Generator of Economic Scenarios are imported, never generated. Scenario reduction, hedging programs and revenue sharing are not built, and no state's departures from VM-20 are modeled.

Last reviewed: 2026-11-25, 0.1.0.
