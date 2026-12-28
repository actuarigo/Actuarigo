# BD1 numeric declaration inventory

This inventory follows the existing loader declarations. Shared declarations apply to every product or asset class that reads the named block. An editor starting example is separate from a blank default.

Multiplicative inputs preserve their base at one. Additive inputs add zero. Rate inputs keep their existing declared value, guarantee and scenario order. Feature inputs remain off or retain their documented policy terms. Split inputs retain their current allocation rule.

The section and input columns identify the declaration without renaming any file key. A blank rule or source cell previously could use zero or fail even when an absent multiplicative input used one. The shared load step now uses the declaration. Explicit zero remains zero.

| Product or asset class | Section | Input key | Current blank result | Class | Proposed default | Fixture results move |
| --- | --- | --- | --- | --- | --- | --- |
| Asset classes sharing this block | defaultsFile in assets/assets.go | rate | 0 | Rate that must exist | 0 | N |
| Asset classes sharing this block | defaultsFile in assets/assets.go | by_rating | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | defaultsFile in assets/assets.go | scalar_by_projection_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Asset classes sharing this block | defaultsFile in assets/assets.go | downgrade_share | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Asset classes sharing this block | spreadsFile in assets/assets.go | grade_months | 1 | Feature switch proxies | 1 | N |
| Asset classes sharing this block | rateSpecFile in assets/cash.go | rate | declared rate or scenario, then 0 | Rate that must exist | declared rate or scenario, then 0 | N |
| Asset classes sharing this block | rateSpecFile in assets/cash.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Asset classes sharing this block | rateSpecFile in assets/cash.go | spread | 0 | Additive | 0 | N |
| Asset classes sharing this block | cashFile in assets/cash.go | minimum | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | cashFile in assets/cash.go | minimum_pct | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | cashFile in assets/cash.go | maximum_pct | no maximum | Feature switch proxies | no maximum | N |
| Asset classes sharing this block | cashFile in assets/cash.go | borrowing_limit_pct | no borrowing limit | Feature switch proxies | no borrowing limit | N |
| Asset classes sharing this block | extensionKeys in assets/extension.go | trigger | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | extensionKeys in assets/extension.go | share | 0 | Shares that split a whole | 0 | N |
| Asset classes sharing this block | extensionKeys in assets/extension.go | months | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | extensionKeys in assets/extension.go | refinance_term_years | the loan's original term | Feature switch proxies | the loan's original term | N |
| Asset classes sharing this block | overlayParts in assets/overlay.go | investment_expense | 0 | Additive | 0 | N |
| Asset classes sharing this block | overlayParts in assets/overlay.go | transaction_costs_bps | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | reinvestMixFile in assets/overlay.go | frequency | 2 | Feature switch proxies | 2 | N |
| Asset classes sharing this block | reinvestMixFile in assets/overlay.go | weight | 0 | Shares that split a whole | 0 | N |
| Asset classes sharing this block | portfolioKeys in assets/portfolio.go | sale_priority | 1 | Feature switch proxies | 1 | N |
| Asset classes sharing this block | portfolioFile in assets/portfolio.go | sale_priority | 1 | Feature switch proxies | 1 | N |
| Asset classes sharing this block | classShape in assets/portfolio.go | investment_expense | 0 | Additive | 0 | N |
| Asset classes sharing this block | classShape in assets/portfolio.go | rate | 0 | Rate that must exist | 0 | N |
| Asset classes sharing this block | classShape in assets/portfolio.go | scalar_by_projection_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Asset classes sharing this block | classShape in assets/portfolio.go | threshold | 0.01 | Feature switch proxies | 0.01 | N |
| Asset classes sharing this block | classShape in assets/portfolio.go | cpr | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | layerShape in assets/portfolio.go | investment_expense | 0 | Additive | 0 | N |
| Asset classes sharing this block | layerShape in assets/portfolio.go | rate | 0 | Rate that must exist | 0 | N |
| Asset classes sharing this block | layerShape in assets/portfolio.go | scalar_by_projection_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Asset classes sharing this block | layerShape in assets/portfolio.go | sale_priority | 1 | Feature switch proxies | 1 | N |
| Asset classes sharing this block | layerShape in assets/portfolio.go | threshold | 0.01 | Feature switch proxies | 0.01 | N |
| Asset classes sharing this block | layerShape in assets/portfolio.go | cpr | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | classKeys in assets/portfolio.go | investment_expense | 0 | Additive | 0 | N |
| Asset classes sharing this block | classKeys in assets/portfolio.go | threshold | 0.01 | Feature switch proxies | 0.01 | N |
| Asset classes sharing this block | classKeys in assets/portfolio.go | cpr | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | classDefaults in assets/portfolio.go | rate | 0 | Rate that must exist | 0 | N |
| Asset classes sharing this block | classDefaults in assets/portfolio.go | scalar_by_projection_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Asset classes sharing this block | stepFile in assets/strategy.go | from_year | no start year declared; existing schedule validation rejects blank | Feature switch proxies | no start year declared; existing schedule validation rejects blank | N |
| Asset classes sharing this block | stepFile in assets/strategy.go | weights | no weights declared; existing loader rejects an active strategy without weights | Shares that split a whole | no weights declared; existing loader rejects an active strategy without weights | N |
| Asset classes sharing this block | stepFile in assets/strategy.go | targets | no targets declared; existing loader rejects active target strategies without targets | Shares that split a whole | no targets declared; existing loader rejects active target strategies without targets | N |
| Asset classes sharing this block | bucketFile in assets/strategy.go | term_band | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | strategyMapping in assets/strategy.go | weights | no weights declared; existing loader rejects an active strategy without weights | Shares that split a whole | no weights declared; existing loader rejects an active strategy without weights | N |
| Asset classes sharing this block | strategyMapping in assets/strategy.go | min_trade | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | strategyMapping in assets/strategy.go | targets | no targets declared; existing loader rejects active target strategies without targets | Shares that split a whole | no targets declared; existing loader rejects active target strategies without targets | N |
| Asset classes sharing this block | strategyMapping in assets/strategy.go | tolerance | no tolerance declared; existing loader rejects an active target strategy without tolerance | Feature switch proxies | no tolerance declared; existing loader rejects an active target strategy without tolerance | N |
| Asset classes sharing this block | strategyMapping in assets/strategy.go | rebalance_months | 12 | Feature switch proxies | 12 | N |
| Asset classes sharing this block | strategyMapping in assets/strategy.go | tolerance_years | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | strategyDoc in assets/strategyfile.go | weights | no weights declared; existing loader rejects an active strategy without weights | Shares that split a whole | no weights declared; existing loader rejects an active strategy without weights | N |
| Asset classes sharing this block | strategyDoc in assets/strategyfile.go | min_trade | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | strategyDoc in assets/strategyfile.go | targets | no targets declared; existing loader rejects active target strategies without targets | Shares that split a whole | no targets declared; existing loader rejects active target strategies without targets | N |
| Asset classes sharing this block | strategyDoc in assets/strategyfile.go | tolerance | no tolerance declared; existing loader rejects an active target strategy without tolerance | Feature switch proxies | no tolerance declared; existing loader rejects an active target strategy without tolerance | N |
| Asset classes sharing this block | strategyDoc in assets/strategyfile.go | rebalance_months | 12 | Feature switch proxies | 12 | N |
| Asset classes sharing this block | strategyDoc in assets/strategyfile.go | tolerance_years | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | strategyDoc in assets/strategyfile.go | transaction_costs_bps | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | boughtFile in assets/strategyfile.go | investment_expense | 0 | Additive | 0 | N |
| Asset classes sharing this block | boughtFile in assets/strategyfile.go | rate | 0 | Rate that must exist | 0 | N |
| Asset classes sharing this block | boughtFile in assets/strategyfile.go | scalar_by_projection_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Asset classes sharing this block | boughtFile in assets/strategyfile.go | sale_priority | 1 | Feature switch proxies | 1 | N |
| Asset classes sharing this block | templateFile in assets/templates.go | term_years | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | templateFile in assets/templates.go | frequency | 0 | Feature switch proxies | 0 | N |
| Asset classes sharing this block | templateFile in assets/templates.go | spread | 0 | Additive | 0 | N |
| Liability products sharing this block | contractFile in assumptions/accountvalue.go | surrender_charge_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | contractFile in assumptions/accountvalue.go | free_withdrawal | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | contractFile in assumptions/accountvalue.go | annuitization_rate | 0.0 | Rate that must exist | 0.0 | N |
| Liability products sharing this block | contractFile in assumptions/accountvalue.go | partial_withdrawal_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | contractFile in assumptions/accountvalue.go | policy_fee | 0.0 | Additive | 0.0 | N |
| Liability products sharing this block | annuityPurchaseFile in assumptions/accountvalue.go | rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | minimumCashValueFile in assumptions/accountvalue.go | premium_pct | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | minimumCashValueFile in assumptions/accountvalue.go | rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | minimumCashValueFile in assumptions/accountvalue.go | annual_fee | 0 | Additive | 0 | N |
| Liability products sharing this block | minimumCashValueFile in assumptions/accountvalue.go | premium_tax_pct | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | creditingFile in assumptions/accountvalue.go | guarantee_months | 1 | Feature switch proxies | 1 | N |
| Liability products sharing this block | creditingFile in assumptions/accountvalue.go | floor | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | creditingFile in assumptions/accountvalue.go | ceiling | 1.00 | Rate that must exist | 1.00 | N |
| Liability products sharing this block | mvaFile in assumptions/accountvalue.go | period_months | the guarantee period | Feature switch proxies | the guarantee period | N |
| Liability products sharing this block | mvaFile in assumptions/accountvalue.go | floor | no limit | Rate that must exist | no limit | N |
| Liability products sharing this block | mvaFile in assumptions/accountvalue.go | cap | no limit | Rate that must exist | no limit | N |
| Liability products sharing this block | rateSourceFile in assumptions/accountvalue.go | rate | declared rate or scenario, then 0 | Rate that must exist | declared rate or scenario, then 0 | N |
| Liability products sharing this block | rateSourceFile in assumptions/accountvalue.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | rateSourceFile in assumptions/accountvalue.go | spread | 0 | Additive | 0 | N |
| Liability products sharing this block | liabilityFile in assumptions/assumptions.go | discount_rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | liabilityFile in assumptions/assumptions.go | rpu_election | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | liabilityFile in assumptions/assumptions.go | rpu_min_premium_years | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | liabilityFile in assumptions/assumptions.go | maturity_age | mortality table end | Feature switch proxies | mortality table end | N |
| Liability products sharing this block | liabilityFile in assumptions/assumptions.go | eti_election | the cash value | Feature switch proxies | the cash value | N |
| Liability products sharing this block | liabilityFile in assumptions/assumptions.go | eti_mortality_scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | mortalityFile in assumptions/assumptions.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | mortalityFile in assumptions/assumptions.go | additive | 0 | Additive | 0 | N |
| Liability products sharing this block | lapseFile in assumptions/assumptions.go | rates_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | lapseFile in assumptions/assumptions.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | lapseFile in assumptions/assumptions.go | additive | 0 | Additive | 0 | N |
| Liability products sharing this block | lapseFile in assumptions/assumptions.go | skew_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | lapseFile in assumptions/assumptions.go | when_guaranteed_zero_av_by_policy_year | the base rate | Feature switch proxies | the base rate | N |
| Liability products sharing this block | lapseFile in assumptions/assumptions.go | scalar_while_guaranteed | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | paidUpLapseFile in assumptions/assumptions.go | rates_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | paidUpLapseFile in assumptions/assumptions.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | paidUpLapseFile in assumptions/assumptions.go | additive | 0 | Additive | 0 | N |
| Liability products sharing this block | expensesFile in assumptions/assumptions.go | premium_tax | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | expensesFile in assumptions/assumptions.go | scale | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | cashValueFile in assumptions/cashvalue.go | by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | chargebacksFile in assumptions/chargebacks.go | death_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | chargebacksFile in assumptions/chargebacks.go | lapse_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | expenseItemFile in assumptions/costitems.go | rate | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | expenseItemFile in assumptions/costitems.go | rate_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | expenseItemFile in assumptions/costitems.go | inflation | 0 | Additive | 0 | N |
| Liability products sharing this block | expenseItemFile in assumptions/costitems.go | from_policy_year | 1 | Feature switch proxies | 1 (from issue) | N |
| Liability products sharing this block | expenseItemFile in assumptions/costitems.go | to_policy_year | for life | Feature switch proxies | for life | N |
| Liability products sharing this block | commissionItemFile in assumptions/costitems.go | rate | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | commissionItemFile in assumptions/costitems.go | rate_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | commissionItemFile in assumptions/costitems.go | inflation | 0 | Additive | 0 | N |
| Liability products sharing this block | commissionItemFile in assumptions/costitems.go | from_policy_year | 1 | Feature switch proxies | 1 (from issue) | N |
| Liability products sharing this block | commissionItemFile in assumptions/costitems.go | to_policy_year | for life | Feature switch proxies | for life | N |
| Liability products sharing this block | deathBenefitFile in assumptions/deathbenefit.go | to_policy_year | never stops | Feature switch proxies | never stops | N |
| Liability products sharing this block | deathBenefitFile in assumptions/deathbenefit.go | max_multiple | no maximum | Feature switch proxies | no maximum | N |
| Liability products sharing this block | deathBenefitFile in assumptions/deathbenefit.go | face_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | dividendsFile in assumptions/dividends.go | dividend_scale_scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | dividendsFile in assumptions/dividends.go | first_dividend_year | 2 | Feature switch proxies | 2 | N |
| Liability products sharing this block | dividendsFile in assumptions/dividends.go | terminal_dividend_scalar | dividend scale scalar, then 1 when absent; blank rules could be zero | Multiplicative | dividend scale scalar, then 1 | N |
| Liability products sharing this block | dividendsFile in assumptions/dividends.go | scale_scalar_by_calendar_year | dividend scale scalar, then 1 when absent; blank rules could be zero | Multiplicative | dividend scale scalar, then 1 | N |
| Liability products sharing this block | dividendsFile in assumptions/dividends.go | accumulation_withdrawal_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | dividendsFile in assumptions/dividends.go | terminal_dividend_per_1000_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | dividendsFile in assumptions/dividends.go | terminal_dividend_from_year | 1 | Feature switch proxies | 1 | N |
| Liability products sharing this block | interestAdjustmentFile in assumptions/dividends.go | scale_rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | bonusFile in assumptions/dividends.go | rate_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | bonusFile in assumptions/dividends.go | rate_on_bonuses_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | bonusFile in assumptions/dividends.go | first_bonus_year | 1 | Feature switch proxies | 1 | N |
| Liability products sharing this block | bonusDeclarationFile in assumptions/dividends.go | rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | bonusDeclarationFile in assumptions/dividends.go | rate_on_bonuses | 0 | Additive | 0 | N |
| Liability products sharing this block | terminalDeclarationFile in assumptions/dividends.go | pct | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | terminalDeclarationFile in assumptions/dividends.go | per_1000 | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | terminalBonusFile in assumptions/dividends.go | pct_of_total_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | terminalBonusFile in assumptions/dividends.go | per_1000_of_sa_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | terminalBonusFile in assumptions/dividends.go | from_year | 1 | Feature switch proxies | 1 | N |
| Liability products sharing this block | survivalBenefitFile in assumptions/endowment.go | policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | survivalBenefitFile in assumptions/endowment.go | pct_of_face | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | endowmentFile in assumptions/endowment.go | maturity_pct_of_face | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | fiaFile in assumptions/fia.go | rider_fee_pct_of_av | 0.0 | Additive | 0.0 | N |
| Liability products sharing this block | fiaFile in assumptions/fia.go | default_premium_allocation | strategy values shares, then equal shares | Shares that split a whole | strategy values shares, then equal shares | N |
| Liability products sharing this block | fiaMVAFile in assumptions/fia.go | reference_rate | The fixed account’s guaranteed rate, or no adjustment when there is no fixed account. | Rate that must exist | The fixed account’s guaranteed rate, or no adjustment when there is no fixed account. | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | term_months | 12 | Feature switch proxies | 12 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | cap_by_policy_year | no cap | Rate that must exist | no cap | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | participation | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | participation_by_policy_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | spread | 0 | Additive | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | spread_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | floor | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | ceiling | 0.20 | Rate that must exist | 0.20 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | trigger_rate_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | trigger_level | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | credit_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | option_budget_pct_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | monthly_cap_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | strategyFile in assumptions/fia.go | credit_multiplier_by_policy_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | indexSourceFile in assumptions/fia.go | dividend_yield | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | indexSourceFile in assumptions/fia.go | specified_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | indexSourceFile in assumptions/fia.go | fixed_growth | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | renewalFile in assumptions/fiarenewal.go | guaranteed | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | renewalFile in assumptions/fiarenewal.go | limit | no limit | Feature switch proxies | no limit | N |
| Liability products sharing this block | renewalPricingFile in assumptions/fiarenewal.go | volatility | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | renewalPricingFile in assumptions/fiarenewal.go | dividend_yield | 0.0 | Rate that must exist | 0.0 | N |
| Liability products sharing this block | renewalBudgetFile in assumptions/fiarenewal.go | target_spread | 0 | Additive | 0 | N |
| Liability products sharing this block | flooredRateMap in assumptions/flooredrate.go | floor | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | glwbFile in assumptions/glwb.go | utilization_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | glwbFile in assumptions/glwb.go | efficiency | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | glwbFile in assumptions/glwb.go | fee_pct | 0 | Additive | 0 | N |
| Liability products sharing this block | glwbFile in assumptions/glwb.go | fee_pct_of_benefit_base | 0 | Additive | 0 | N |
| Liability products sharing this block | glwbFile in assumptions/glwb.go | fee_years | for life | Additive | for life | N |
| Liability products sharing this block | glwbFile in assumptions/glwb.go | benefit_base_bonus_pct | 0 | Additive | 0 | N |
| Liability products sharing this block | glwbFile in assumptions/glwb.go | benefit_base_bonus_months | 12 | Feature switch proxies | 12 | N |
| Liability products sharing this block | incomeAvailableFile in assumptions/glwb.go | after_policy_years | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | incomeAvailableFile in assumptions/glwb.go | min_age | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | rollUpFile in assumptions/glwb.go | rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | rollUpFile in assumptions/glwb.go | multiplier | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | rollUpFile in assumptions/glwb.go | years | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | ageStepFile in assumptions/glwb.go | age | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | ageStepFile in assumptions/glwb.go | value | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | moneynessFile in assumptions/glwb.go | moneyness | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | moneynessFile in assumptions/glwb.go | value | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | improvementFile in assumptions/improvement.go | rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | improvementFile in assumptions/improvement.go | base_year | 2015 | Feature switch proxies | 2015 | N |
| Liability products sharing this block | improvementFile in assumptions/improvement.go | last_year | no limit | Feature switch proxies | no limit | N |
| Liability products sharing this block | improvementFile in assumptions/improvement.go | years | no limit | Feature switch proxies | no limit | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | guaranteed_rate | The common accumulation rate floor, or 0 for policy-dependent floors. | Rate that must exist | The common accumulation rate floor, or 0 for policy-dependent floors. | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | additive | 0 | Additive | 0 | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | premium_load_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | policy_fee_monthly | 0 | Additive | 0 | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | pct_of_fund_annual | 0 | Additive | 0 | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | death_benefit_fund_factor | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | surrender_charge_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | iswlFile in assumptions/iswl.go | surrender_value_factor_while_paying | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | iulFile in assumptions/iul.go | default_premium_allocation | strategy values shares, then equal shares | Shares that split a whole | strategy values shares, then equal shares | N |
| Liability products sharing this block | limitedDeathBenefitFile in assumptions/limiteddeathbenefit.go | to_month | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | limitedDeathBenefitFile in assumptions/limiteddeathbenefit.go | face_share | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | limitedDeathBenefitFile in assumptions/limiteddeathbenefit.go | premiums_multiple | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | accidentalShareFile in assumptions/limiteddeathbenefit.go | to_age | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | accidentalShareFile in assumptions/limiteddeathbenefit.go | share | 0 | Shares that split a whole | 0 | N |
| Liability products sharing this block | policyLoansFile in assumptions/loans.go | utilization_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | policyLoansFile in assumptions/loans.go | max_loan_pct_of_available | 0.9 | Rate that must exist | 0.9 | N |
| Liability products sharing this block | policyLoansFile in assumptions/loans.go | charged_rate_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | policyLoansFile in assumptions/loans.go | credited_rate_on_collateral | none | Rate that must exist | none (standard loans need a rate; a policy a table of rates has no row for runs at 0) | N |
| Liability products sharing this block | policyLoansFile in assumptions/loans.go | credited_rate_on_collateral_by_policy_year | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | model805File in assumptions/model805.go | floor | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | model805File in assumptions/model805.go | indexed_extra_reduction | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | cmtFile in assumptions/model805.go | months_before_issue | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | cmtKeys in assumptions/model805.go | months_before_issue | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | redeterminationFile in assumptions/model805.go | every_years | no redetermination | Feature switch proxies | no redetermination | N |
| Liability products sharing this block | pvTestFile in assumptions/model805.go | maturity_years | the deemed maturity | Feature switch proxies | the deemed maturity | N |
| Liability products sharing this block | pvTestFile in assumptions/model805.go | max_rate_over_contract | 0.01 | Rate that must exist | 0.01 | N |
| Liability products sharing this block | maturityIncomeFile in assumptions/model805.go | rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | maturityIncomeFile in assumptions/model805.go | maturity_years | the deemed maturity | Feature switch proxies | the deemed maturity | N |
| Liability products sharing this block | artFile in assumptions/plt.go | start_age | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | artFile in assumptions/plt.go | rates | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | shock_lapse_per_jump_ratio | 0 | Additive | 0 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | shock_lapse_max | 0 | Additive | 0 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | deterioration_effectiveness | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | art_policy_fee_annual | 0 | Additive | 0 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | level_policy_fee_annual | the ART policy fee | Additive | the ART policy fee | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | shock_lapse_by_jump_ratio | 0 | Additive | 0 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | flat_multiple | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | excess_lapse_reference | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | pltFile in assumptions/plt.go | guaranteed_art_policy_fee_annual | 0 | Additive | 0 | N |
| Liability products sharing this block | modalFactorsFile in assumptions/plt.go | annual | 1 | Shares that split a whole | 1 | N |
| Liability products sharing this block | modalFactorsFile in assumptions/plt.go | semiannual | 0.5 | Shares that split a whole | 0.5 | N |
| Liability products sharing this block | modalFactorsFile in assumptions/plt.go | quarterly | 0.25 | Shares that split a whole | 0.25 | N |
| Liability products sharing this block | modalFactorsFile in assumptions/plt.go | monthly | one twelfth | Shares that split a whole | one twelfth | N |
| Liability products sharing this block | premiumFile in assumptions/premium.go | pct_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | premiumFile in assumptions/premium.go | front_end_load_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | premiumFile in assumptions/premium.go | bonus_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | premiumFile in assumptions/premium.go | scale_by_policy_year | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | premiumFile in assumptions/premium.go | policy_fee_annual | 0.0 | Additive | 0.0 | N |
| Liability products sharing this block | towardFile in assumptions/prudentmortality.go | credibility | 0 | Feature switch proxies | 0 (under 20%, the industry table alone) | N |
| Liability products sharing this block | towardFile in assumptions/prudentmortality.go | claims_duration | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | towardFile in assumptions/prudentmortality.go | company_to | the most VM-20 permits (M) | Feature switch proxies | the most VM-20 permits (M) | N |
| Liability products sharing this block | towardFile in assumptions/prudentmortality.go | grade_to | the most VM-20 permits (Z) | Feature switch proxies | the most VM-20 permits (Z) | N |
| Liability products sharing this block | RatedAgeGradeOff in assumptions/ratedage.go | start_age | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | RatedAgeGradeOff in assumptions/ratedage.go | end_age | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | ratedAgeGradeOffFile in assumptions/ratedage.go | start_age | full rating | Feature switch proxies | full rating | N |
| Liability products sharing this block | ratedAgeGradeOffFile in assumptions/ratedage.go | end_age | full rating | Feature switch proxies | full rating | N |
| Liability products sharing this block | earnedRateFile in assumptions/rateinput.go | target_spread | 0 | Additive | 0 | N |
| Liability products sharing this block | rateOrSourceFile in assumptions/rateinput.go | rate | declared rate or scenario, then 0 | Rate that must exist | declared rate or scenario, then 0 | N |
| Liability products sharing this block | rateOrSourceFile in assumptions/rateinput.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | rateOrSourceFile in assumptions/rateinput.go | spread | 0 | Additive | 0 | N |
| Liability products sharing this block | rateOrSourceFile in assumptions/rateinput.go | floor | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | riderRateFile in assumptions/riders.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | riderFile in assumptions/riders.go | premium_pct_of_base_premium | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | riderFile in assumptions/riders.go | commission_pct_of_premium | the base's commission rates | Additive | the base's commission rates | N |
| Liability products sharing this block | riderFile in assumptions/riders.go | expense_pct_of_premium | the base's premium expense rates | Additive | the base's premium expense rates | N |
| Liability products sharing this block | riderFile in assumptions/riders.go | to_age | no limit | Feature switch proxies | no limit | N |
| Liability products sharing this block | riderFile in assumptions/riders.go | term_years | no limit | Feature switch proxies | no limit | N |
| Liability products sharing this block | riderFile in assumptions/riders.go | premium_years | while the base pays premiums | Feature switch proxies | while the base pays premiums | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | to_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | to_age | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | interest_bonus_from_year | 0 | Additive | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | interest_bonus | 0 | Additive | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | premium_load_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | premium_load_up_to_target_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | premium_load_excess_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | negative_balance_rate | its credited rate | Rate that must exist | its credited rate | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | per_1000_face_monthly_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | policy_fee_monthly | 0 | Additive | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | pct_of_av_annual | 0 | Additive | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | interest_rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | specified_premium_annual | the record's own specified premium | Feature switch proxies | the record's own specified premium | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | opening_value | rebuilt from policy history | Feature switch proxies | rebuilt from policy history | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | premiums_paid | rebuilt from policy history | Feature switch proxies | rebuilt from policy history | N |
| Liability products sharing this block | sgFile in assumptions/secondaryguarantee.go | minimum_due | rebuilt from policy history | Feature switch proxies | rebuilt from policy history | N |
| Liability products sharing this block | guaranteesFile in assumptions/secondaryguarantee.go | deficit_interest_rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | guaranteesFile in assumptions/secondaryguarantee.go | when_guaranteed_zero_av_by_policy_year | the base rate | Feature switch proxies | the base rate | N |
| Liability products sharing this block | guaranteesFile in assumptions/secondaryguarantee.go | scalar_while_guaranteed | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | sgCOIFile in assumptions/secondaryguarantee.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | sgCOIFile in assumptions/secondaryguarantee.go | additive | 0 | Additive | 0 | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | nar_discount_rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | partial_withdrawal_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | account_value_bonus_pct_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | premium_persistency_by_policy_year | 1 when absent; blank rules could be zero | Multiplicative | 1 (all scheduled premiums paid) | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | premium_stop_age | premiums do not stop | Feature switch proxies | premiums do not stop | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | maturity_age | COI table end | Feature switch proxies | COI table end | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | grace_period_months | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | net_cash_value_trigger_from_policy_year | 1 | Feature switch proxies | 1 | N |
| Liability products sharing this block | universalLifeFile in assumptions/universallife.go | deficit_interest_rate | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | plain in assumptions/universallife.go | premium_persistency_by_policy_year | 1 when absent; blank rules could be zero | Multiplicative | 1 (all scheduled premiums paid) | N |
| Liability products sharing this block | ulCOIFile in assumptions/universallife.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | ulCOIFile in assumptions/universallife.go | additive | 0 | Additive | 0 | N |
| Liability products sharing this block | ulCOIFile in assumptions/universallife.go | rating | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liability products sharing this block | ulCOIFile in assumptions/universallife.go | flat_extra | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | premium_load_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | premium_load_up_to_target_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | premium_load_excess_by_policy_year | 0 | Additive | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | per_premium_charge | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | policy_fee_monthly | 0 | Additive | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | per_1000_face_monthly_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | pct_of_av_annual | 0 | Additive | 0 | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | premium_load_by_policy_year | no maximum | Additive | no maximum | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | premium_load_up_to_target_by_policy_year | no maximum | Additive | no maximum | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | premium_load_excess_by_policy_year | no maximum | Additive | no maximum | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | per_premium_charge | no maximum | Feature switch proxies | no maximum | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | policy_fee_monthly | no maximum | Additive | no maximum | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | per_1000_face_monthly_by_policy_year | no maximum | Feature switch proxies | no maximum | N |
| Liability products sharing this block | ulChargesFile in assumptions/universallife.go | pct_of_av_annual | no maximum | Additive | no maximum | N |
| Liability products sharing this block | dynamicLapseFile in assumptions/wx.go | sensitivity | 0 | Feature switch proxies | 0 | N |
| Liability products sharing this block | dynamicLapseFile in assumptions/wx.go | floor | 0 | Rate that must exist | 0 | N |
| Liability products sharing this block | dynamicLapseFile in assumptions/wx.go | cap | no cap | Rate that must exist | no cap | N |
| Financial statements | configFile in financials/statements.go | nier | 0 | Rate that must exist | 0 | N |
| Financial statements | configFile in financials/statements.go | nier_by_line | 0 | Rate that must exist | 0 | N |
| Financial statements | configFile in financials/statements.go | rate | 0 | Rate that must exist | 0 | N |
| Financial statements | configFile in financials/statements.go | tax_reserve_factor | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Run settings and mapped records | projectionForm in internal/gui/api.go | horizon_years | 50 | Feature switch proxies | 50 | N |
| Run settings and mapped records | projectionForm in internal/gui/api.go | cash_flow_timing | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | rawSpec in internal/gui/layoutwizard.go | position | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | rawSpec in internal/gui/layoutwizard.go | start | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | rawSpec in internal/gui/layoutwizard.go | length | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | rawSpec in internal/gui/layoutwizard.go | scale | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | rawSpec in internal/gui/layoutwizard.go | positions | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | rawSpec in internal/gui/layoutwizard.go | skip_rows | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | newSalesResp in internal/gui/newsales.go | policies_per_month | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | newSalesResp in internal/gui/newsales.go | policies_per_year | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | describedLayout in internal/gui/scenarioimport.go | skip_rows | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | describedLayout in internal/gui/scenarioimport.go | scale | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | FieldSpec in internal/layout/layout.go | position | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | FieldSpec in internal/layout/layout.go | start | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | FieldSpec in internal/layout/layout.go | length | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | FieldSpec in internal/layout/layout.go | scale | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | FieldSpec in internal/layout/layout.go | positions | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | File in internal/layout/layout.go | skip_rows | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | AttributeSpec in internal/layout/layout.go | position | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | AttributeSpec in internal/layout/layout.go | start | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | AttributeSpec in internal/layout/layout.go | length | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | Scalar in internal/rungraph/output.go | value | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | Scalar in internal/rungraph/output.go | scenario | 1 | Feature switch proxies | 1 | N |
| Run settings and mapped records | scalarsFile in internal/rungraph/output.go | path_months | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | scalarsFile in internal/rungraph/output.go | monthly_path | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | scalarsFile in internal/rungraph/output.go | format_version | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | SolverReadback in internal/rungraph/readback.go | binding | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | SolverReadback in internal/rungraph/readback.go | iterations | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | SolverReadback in internal/rungraph/readback.go | passes | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | SolverReadback in internal/rungraph/readback.go | coupled_projections | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | EarnedRecoveryReadback in internal/rungraph/readback.go | passes | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | EarnedRecoveryReadback in internal/rungraph/readback.go | initial_passes | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | EarnedRecoveryReadback in internal/rungraph/readback.go | recovery_passes | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | EarnedResidualReadback in internal/rungraph/readback.go | maximum_annual_rate_difference | 0 | Rate that must exist | 0 | N |
| Run settings and mapped records | EarnedResidualReadback in internal/rungraph/readback.go | month | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | capital_months | 0 | Rate that must exist | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | payment_months | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | discount_factors | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | charge_weights | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | rate | 0 | Rate that must exist | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | capital | 0 | Rate that must exist | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | runoff_years | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | CostOfCapitalReadback in internal/rungraph/readback.go | modified_capital | 0 | Rate that must exist | 0 | N |
| Run settings and mapped records | RunOffTerminal in internal/rungraph/readback.go | covered_through_month | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | RunOffTerminal in internal/rungraph/readback.go | month | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | RunOffTerminal in internal/rungraph/readback.go | value | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | RunOffTerminal in internal/rungraph/readback.go | tolerance | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | Manifest in internal/runner/manifest.go | format_version | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | planFile in internal/runner/newbusiness.go | policies_per_month | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | planFile in internal/runner/newbusiness.go | policies_per_year | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | planFile in internal/runner/newbusiness.go | growth_per_year | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | planFile in internal/runner/newbusiness.go | seasonality | 0 | Feature switch proxies | 0 | N |
| Run settings and mapped records | RunFile in internal/runner/runfile.go | workers | 0 | Feature switch proxies | 0 | N |
| Projection settings and product records | keepRuleFile in projection/keep.go | above | no bound | Feature switch proxies | no bound | N |
| Projection settings and product records | keepRuleFile in projection/keep.go | at_least | no bound | Feature switch proxies | no bound | N |
| Projection settings and product records | keepRuleFile in projection/keep.go | below | no bound | Feature switch proxies | no bound | N |
| Projection settings and product records | keepRuleFile in projection/keep.go | at_most | no bound | Feature switch proxies | no bound | N |
| Projection settings and product records | keepRuleFile in projection/keep.go | between | no bound | Feature switch proxies | no bound | N |
| Projection settings and product records | settingsFile in projection/settings.go | horizon_years | 0 | Feature switch proxies | 0 (no horizon) | N |
| Projection settings and product records | settingsFile in projection/settings.go | cash_flow_timing | 0.5 | Feature switch proxies | 0.5 | N |
| Projection settings and product records | segmentsDoc in projection/structure.go | opening_cash | 0 | Feature switch proxies | 0 | N |
| Projection settings and product records | treatyLinkFile in projection/treatyfiles.go | allowance_overrides | 0 | Feature switch proxies | 0 | N |
| Projection settings and product records | unitPartDoc in projection/units.go | scenario | 0 | Feature switch proxies | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | quota_share | 1 for a layer; otherwise no cession share declared | Shares that split a whole | 1 for a layer; otherwise no cession share declared | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | excess_of_retention | 0 | Feature switch proxies | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | layer_limit | no upper layer edge | Feature switch proxies | no upper layer edge | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | allowance_pct_of_premium_by_policy_year | 0 | Feature switch proxies | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | recapture_after_policy_year | 0 | Rate that must exist | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | per_policy_annual | 0 | Feature switch proxies | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | recapture_fee | 0 | Additive | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | recapture_fee_pct_of_ceded_reserve | 0 | Additive | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | initial_ceding_commission | 0 | Additive | 0 | N |
| Reinsured products | treatyFile in reinsurance/treaty.go | initial_ceding_commission_pct_of_ceded_reserve | 0 | Additive | 0 | N |
| Reinsured products | yrtRates in reinsurance/treaty.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Reinsured products | yrtRates in reinsurance/treaty.go | rate | declared rate or scenario, then 0 | Rate that must exist | declared rate or scenario, then 0 | N |
| Reinsured products | modcoRateFile in reinsurance/treaty.go | rate | declared rate or scenario, then 0 | Rate that must exist | declared rate or scenario, then 0 | N |
| Reinsured products | modcoRateFile in reinsurance/treaty.go | scalar | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Reinsured products | modcoRateFile in reinsurance/treaty.go | spread | 0 | Additive | 0 | N |
| Reporting bases and aggregation | EntityNotValued in reporting/compile/close_results.go | count | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | RecordCount in reporting/compile/refused.go | valued | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | NotValuedCount in reporting/compile/refused.go | count | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | CloseResults in reporting/period/close_results.go | format_version | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | VM20GroupResult in reporting/period/close_results.go | net_npr | no amount was calculated | Feature switch proxies | no amount was calculated | N |
| Reporting bases and aggregation | VM20GroupResult in reporting/period/close_results.go | net_npr_by_category | no amount was calculated for that category | Feature switch proxies | no amount was calculated for that category | N |
| Reporting bases and aggregation | DisplayGraph in reporting/period/display_graph.go | format_version | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | LadderCost in reporting/period/display_ladder.go | projections | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | LadderCost in reporting/period/display_ladder.go | solves | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | LadderCost in reporting/period/display_ladder.go | reused | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | LadderLevel in reporting/period/display_ladder.go | value | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | LadderLevel in reporting/period/display_ladder.go | residual | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | LadderLevel in reporting/period/display_ladder.go | binding | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | File in reporting/period/period.go | format_version | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | requirementsFile in reporting/period/run.go | format_version | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | setupFile in reporting/setup.go | horizon_years | 50 | Feature switch proxies | 50 | N |
| Reporting bases and aggregation | assetSplitFile in reporting/setup.go | shares | no share for that method; none given at all: the split is by opening statutory reserve | Shares that split a whole | no share for that method; none given at all: the split is by opening statutory reserve | N |
| Reporting bases and aggregation | nprSeedFile in reporting/setup.go | year | 0 | Feature switch proxies | 0 | N |
| Reporting bases and aggregation | nprSeedFile in reporting/setup.go | le10 | 0 | Additive | 0 | N |
| Reporting bases and aggregation | nprSeedFile in reporting/setup.go | 10to20 | 0 | Additive | 0 | N |
| Reporting bases and aggregation | nprSeedFile in reporting/setup.go | gt20 | 0 | Additive | 0 | N |
| Reporting bases and aggregation | amountFile in reporting/setup.go | additional_amount | 0 | Additive | 0 | N |
| Reporting bases and aggregation | amountFile in reporting/setup.go | pimr | 0 | Additive | 0 | N |
| Reporting bases and aggregation | OptionPricing in reporting/setup_close_option_pricing.go | risk_free | The floor reserve with no option cost | Rate that must exist | The floor reserve with no option cost | N |
| Reporting bases and aggregation | IndexOptionRates in reporting/setup_close_option_pricing.go | volatility | The floor reserve with no option cost | Rate that must exist | The floor reserve with no option cost | N |
| Reporting bases and aggregation | IndexOptionRates in reporting/setup_close_option_pricing.go | dividend_yield | The floor reserve with no option cost | Rate that must exist | The floor reserve with no option cost | N |
| Reporting bases and aggregation | ifrs17TreatyFile in reporting/setup_ifrs17.go | non_performance | 0 | Additive | 0 | N |
| Reporting bases and aggregation | ifrs17GroupsFile in reporting/setup_ifrs17.go | no_significant_risk_margin | no contract is put in that profitability | Feature switch proxies | no contract is put in that profitability | N |
| Reporting bases and aggregation | ifrs17LineFile in reporting/setup_ifrs17.go | illiquidity_premium | 0 | Additive | 0 | N |
| Reporting bases and aggregation | ifrs17LineFile in reporting/setup_ifrs17.go | onerous_ra_load | the product's ratio of risk adjustment to the present value of outflows at the prior close; at a first close, or with no ratio there, no load | Feature switch proxies | the product's ratio of risk adjustment to the present value of outflows at the prior close; at a first close, or with no ratio there, no load | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | pct_of_average_amount | 0 | Additive | 0 | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | pct_of_nonforfeiture_premium | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | nonforfeiture_premium_cap_pct_of_amount | 0 | Rate that must exist | 0 | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | cash_values_from_policy_month | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | issue_age_adjustment | 0 | Additive | 0 | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | max_years | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | expiring_before_age | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | snflFile in reserves/us_snfl_nonforfeiture.go | exempt_below_pct_of_amount | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | ag35PricingSpec in reserves/us_stat_ag35.go | risk_free | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | ag35PricingSpec in reserves/us_stat_ag35.go | volatility | 0 | Rate that must exist | 0 | N |
| Liability valuation bases | ag35PricingSpec in reserves/us_stat_ag35.go | dividend_yield | 0 | Rate that must exist | 0 | N |
| Liability valuation bases | ag35PricingSpec in reserves/us_stat_ag35.go | grid_points | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | ag35PricingSpec in reserves/us_stat_ag35.go | integration_points | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | rateSpec in reserves/us_stat_basis.go | fixed | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | rateSpec in reserves/us_stat_basis.go | year | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | rateSpec in reserves/us_stat_basis.go | le10 | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | rateSpec in reserves/us_stat_basis.go | 10to20 | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | rateSpec in reserves/us_stat_basis.go | gt20 | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | rateSpec in reserves/us_stat_basis.go | jumbo_threshold | 0 | Feature switch proxies | 0 | N |
| Liability valuation bases | ag36IndexPricingSpec in reserves/us_stat_iul_option_market.go | volatility | The band volatility, or no option cost | Rate that must exist | The band volatility, or no option cost | N |
| Liability valuation bases | ag36IndexPricingSpec in reserves/us_stat_iul_option_market.go | dividend_yield | The band dividend yield, or 0 | Rate that must exist | The band dividend yield, or 0 | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | beta1 | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | theta | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | tau2 | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | beta2 | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | sigma2 | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | tau3 | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | beta3 | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | sigma3 | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | correl12 | no parameter declared; existing calibration loader rejects blank | Shares that split a whole | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | correl13 | no parameter declared; existing calibration loader rejects blank | Shares that split a whole | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | correl23 | no parameter declared; existing calibration loader rejects blank | Shares that split a whole | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | psi | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | phi | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | short_rate_floor | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | long_rate_floor | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | long_rate_cap | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | initial_volatility | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | curve_floor | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | nelson_siegel_k | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | interestParams in scenarios/generate/airg.go | initial_fit_months | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | bondFundParams in scenarios/generate/airg.go | maturity_years | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | bondFundParams in scenarios/generate/airg.go | monthly_factor | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | bondFundParams in scenarios/generate/airg.go | spread | 0 | Additive | 0 | N |
| Liabilities and assets using these economics | bondFundParams in scenarios/generate/airg.go | duration | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | bondFundParams in scenarios/generate/airg.go | volatility | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | target_volatility | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | mean_reversion | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | log_volatility_sd | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | a | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | b | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | c | no parameter declared; existing calibration loader rejects blank | Feature switch proxies | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | initial_volatility | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | min_volatility | no parameter declared; existing calibration loader rejects blank | Rate that must exist | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | max_volatility_before_shock | no parameter declared; existing calibration loader rejects blank | Additive | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | equityFundParams in scenarios/generate/airg.go | max_volatility_after_shock | no parameter declared; existing calibration loader rejects blank | Additive | no parameter declared; existing calibration loader rejects blank | N |
| Liabilities and assets using these economics | parameterFile in scenarios/generate/airg.go | blends | 0 | Shares that split a whole | 0 | N |
| Liabilities and assets using these economics | parameterFile in scenarios/generate/airg.go | matrix | 0 | Shares that split a whole | 0 | N |
| Liabilities and assets using these economics | configFile in scenarios/generate/config.go | seed | no generator setting declared; existing generator loader rejects blank | Feature switch proxies | no generator setting declared; existing generator loader rejects blank | N |
| Liabilities and assets using these economics | configFile in scenarios/generate/config.go | months | goes_import: every month in the file; the other generators: no generator setting declared, the existing loader rejects blank | Feature switch proxies | goes_import: every month in the file; the other generators: no generator setting declared, the existing loader rejects blank | N |
| Liabilities and assets using these economics | curveFile in scenarios/generate/config.go | values | 0 | Rate that must exist | 0 | N |
| Liabilities and assets using these economics | mrpFile in scenarios/generate/config.go | value | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | equityFile in scenarios/generate/config.go | return_per_year | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | fwdFile in scenarios/generate/config.go | shifts | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | fwdFile in scenarios/generate/config.go | floor | no floor | Rate that must exist | no floor | N |
| Liabilities and assets using these economics | definitionFile in scenarios/generate/deterministic.go | absolute | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | definitionFile in scenarios/generate/deterministic.go | share_of_initial | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | definitionFile in scenarios/generate/deterministic.go | absolute | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | definitionFile in scenarios/generate/deterministic.go | number | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | definitionFile in scenarios/generate/deterministic.go | months | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | indexLayoutFile in scenarios/index.go | position | 1 | Feature switch proxies | 1 | N |
| Liabilities and assets using these economics | indexLayoutFile in scenarios/index.go | scale | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liabilities and assets using these economics | columnSpec in scenarios/interest.go | position | 1 | Feature switch proxies | 1 | N |
| Liabilities and assets using these economics | TableFile in scenarios/interest.go | skip_rows | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | layoutFile in scenarios/interest.go | position | 1 | Feature switch proxies | 1 | N |
| Liabilities and assets using these economics | layoutFile in scenarios/interest.go | scale | 1 when absent; blank rules could be zero | Multiplicative | 1 | N |
| Liabilities and assets using these economics | snapshotCurve in scenarios/market.go | values | 0 | Rate that must exist | 0 | N |
| Liabilities and assets using these economics | snapshotCurve in scenarios/market.go | ultimate_forward_rate | 0 | Rate that must exist | 0 | N |
| Liabilities and assets using these economics | snapshotCurve in scenarios/market.go | convergence_tolerance | 0 | Feature switch proxies | 0 | N |
| Liabilities and assets using these economics | snapshotParam in scenarios/market.go | value | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | par | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | book_value | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | market_value | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | coupon_rate | 0 | Rate that must exist | 0 | N |
| bond_holdings | Record mapping | frequency | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | spread | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | cap | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | floor | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | accrued_interest | accrued from the last coupon date; 0 on external assets | Feature switch proxies | accrued from the last coupon date; 0 on external assets | N |
| bond_holdings | Record mapping | default_rate | class rate by rating, then class default rate, then 0 | Rate that must exist | class rate by rating, then class default rate, then 0 | N |
| bond_holdings | Record mapping | oas | left out of the VM-20 maximum net spread adjustment | Feature switch proxies | left out of the VM-20 maximum net spread adjustment | N |
| bond_holdings | Record mapping | default_survival | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | sink_amount | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | sink_frequency | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | original_par | 0 | Feature switch proxies | 0 | N |
| bond_holdings | Record mapping | call_price | 1 | Multiplicative | 1 | N |
| bond_holdings | Record mapping | make_whole_spread | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | par | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | book_value | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | market_value | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | coupon_rate | 0 | Rate that must exist | 0 | N |
| mortgage_holdings | Record mapping | spread | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | cap | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | floor | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | payment_frequency | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | amortization_months | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | io_months | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | accrued_interest | accrued from the last coupon date; 0 on external assets | Feature switch proxies | accrued from the last coupon date; 0 on external assets | N |
| mortgage_holdings | Record mapping | ltv | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | dscr | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | default_rate | class rate by rating, then class default rate, then 0 | Rate that must exist | class rate by rating, then class default rate, then 0 | N |
| mortgage_holdings | Record mapping | oas | left out of the VM-20 maximum net spread adjustment | Feature switch proxies | left out of the VM-20 maximum net spread adjustment | N |
| mortgage_holdings | Record mapping | default_survival | 0 | Feature switch proxies | 0 | N |
| mortgage_holdings | Record mapping | extended | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | par | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | book_value | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | market_value | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | coupon_rate | 0 | Rate that must exist | 0 | N |
| structured_holdings | Record mapping | frequency | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | spread | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | cap | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | floor | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | accrued_interest | accrued from the last coupon date; 0 on external assets | Feature switch proxies | accrued from the last coupon date; 0 on external assets | N |
| structured_holdings | Record mapping | default_rate | class rate by rating, then class default rate, then 0 | Rate that must exist | class rate by rating, then class default rate, then 0 | N |
| structured_holdings | Record mapping | oas | left out of the VM-20 maximum net spread adjustment | Feature switch proxies | left out of the VM-20 maximum net spread adjustment | N |
| structured_holdings | Record mapping | default_survival | 0 | Feature switch proxies | 0 | N |
| structured_holdings | Record mapping | extended | 0 | Feature switch proxies | 0 | N |
| external_holdings | Record mapping | par | 0 | Feature switch proxies | 0 | N |
| external_holdings | Record mapping | book_value | 0 | Feature switch proxies | 0 | N |
| external_holdings | Record mapping | market_value | 0 | Feature switch proxies | 0 | N |
| external_holdings | Record mapping | accrued_interest | accrued from the last coupon date; 0 on external assets | Feature switch proxies | accrued from the last coupon date; 0 on external assets | N |
| external_holdings | Record mapping | default_rate | class rate by rating, then class default rate, then 0 | Rate that must exist | class rate by rating, then class default rate, then 0 | N |
| external_holdings | Record mapping | oas | left out of the VM-20 maximum net spread adjustment | Feature switch proxies | left out of the VM-20 maximum net spread adjustment | N |
| external_holdings | Record mapping | vendor_duration | 0 | Feature switch proxies | 0 | N |
| external_holdings | Record mapping | default_survival | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | month | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | scenario | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | interest | 0 | Rate that must exist | 0 | N |
| external_cashflows | Record mapping | principal | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | scheduled_principal | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | prepayment | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | default_loss | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | recovery | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | par_balance | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | book_value_balance | 0 | Feature switch proxies | 0 | N |
| external_cashflows | Record mapping | market_value_balance | 0 | Feature switch proxies | 0 | N |
| purchase_universe | Record mapping | term_years | 0 | Feature switch proxies | 0 | N |
| purchase_universe | Record mapping | frequency | 0 | Feature switch proxies | 0 | N |
| purchase_universe | Record mapping | spread | 0 | Feature switch proxies | 0 | N |
| purchase_universe | Record mapping | weight | 0 | Shares that split a whole | 0 | N |
| bond_principal_schedule | Record mapping | amount | 0 | Feature switch proxies | 0 | N |
| bond_call_schedule | Record mapping | call_price | 1 | Multiplicative | 1 | N |
| mortgage_penalties | Record mapping | penalty | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | issue_age | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | face | 0, no death benefit | Feature switch proxies | 0, no death benefit | N |
| in_force | Record mapping | face_growth | 0 | Rate that must exist | 0 | N |
| in_force | Record mapping | policy_count | 1 | Multiplicative | 1 | N |
| in_force | Record mapping | pay_years | the whole cover, to the term's end, maturity or age 121; 1 on a deferred annuity | Feature switch proxies | the whole cover, to the term's end, maturity or age 121; 1 on a deferred annuity | N |
| in_force | Record mapping | modal_premium | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | rop_years | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | rop_interest | 0 | Rate that must exist | 0 | N |
| in_force | Record mapping | graded_pcts | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | coverage_years | no limit | Feature switch proxies | no limit | N |
| in_force | Record mapping | coverage_to_age | no limit | Feature switch proxies | no limit | N |
| in_force | Record mapping | plt_to_age | no post-level term | Feature switch proxies | no post-level term | N |
| in_force | Record mapping | annuity_payment | 0, the annuity pays nothing | Feature switch proxies | 0, the annuity pays nothing | N |
| in_force | Record mapping | certain_years | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | temporary_years | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | account_value | 0, or the sum of the strategy values | Feature switch proxies | 0, or the sum of the strategy values | N |
| in_force | Record mapping | minimum_cash_value | rebuilt from the premiums since issue, with no withdrawals | Feature switch proxies | rebuilt from the premiums since issue, with no withdrawals | N |
| in_force | Record mapping | credited_rate | the product's declared rate or guaranteed rate, then scenario, then 0 | Rate that must exist | the product's declared rate or guaranteed rate, then scenario, then 0 | N |
| in_force | Record mapping | target_premium | 0, all premium is excess | Feature switch proxies | 0, all premium is excess | N |
| in_force | Record mapping | surrender_charge_face | the face amount | Feature switch proxies | the face amount | N |
| in_force | Record mapping | initial_face | the face at the valuation date | Feature switch proxies | the face at the valuation date | N |
| in_force | Record mapping | joint_issue_age | single life | Feature switch proxies | single life | N |
| in_force | Record mapping | survivor_pct | 1 | Multiplicative | 1 | N |
| in_force | Record mapping | cola_rate | 0 | Rate that must exist | 0 | N |
| in_force | Record mapping | payments_to_date | from the schedule | Feature switch proxies | from the schedule | N |
| in_force | Record mapping | strategies | all the account value in a fixed account (the assumptions' fixed strategy, else one crediting 0) | Rate that must exist | all the account value in a fixed account (the assumptions' fixed strategy, else one crediting 0) | N |
| in_force | Record mapping | strategy_values | 0 | Rate that must exist | 0 | N |
| in_force | Record mapping | strategy_current_rates | each strategy's declared value, then scenario, then 0 | Rate that must exist | each strategy's declared value, then scenario, then 0 | N |
| in_force | Record mapping | term_months_elapsed | counted from the issue date | Feature switch proxies | counted from the issue date | N |
| in_force | Record mapping | strategy_term_returns_to_date | 0 | Rate that must exist | 0 | N |
| in_force | Record mapping | pua_face | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | dividend_accumulations | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | premium_credit | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | shadow_account_value | rebuilt | Feature switch proxies | rebuilt | N |
| in_force | Record mapping | sg_premiums_paid | rebuilt | Feature switch proxies | rebuilt | N |
| in_force | Record mapping | sg_minimum_due | rebuilt | Feature switch proxies | rebuilt | N |
| in_force | Record mapping | sg_specified_premium | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | sg_deficit | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | strategy_premium_allocation | the strategy values' shares, else the default split in the assumptions | Rate that must exist | the strategy values' shares, else the default split in the assumptions | N |
| in_force | Record mapping | glwb_benefit_base | the account value | Feature switch proxies | the account value | N |
| in_force | Record mapping | glwb_start_age | the attained age at the valuation date | Feature switch proxies | the attained age at the valuation date | N |
| in_force | Record mapping | guaranteed_fund | the account value | Feature switch proxies | the account value | N |
| in_force | Record mapping | increased_face | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | riders | none | Feature switch proxies | none | N |
| in_force | Record mapping | rider_amounts | no amount | Feature switch proxies | no amount | N |
| in_force | Record mapping | rider_life_issue_age | no secondary life | Feature switch proxies | no secondary life | N |
| in_force | Record mapping | modal_premium_by_policy_year | the premium, scaled by the assumptions | Feature switch proxies | the premium, scaled by the assumptions | N |
| in_force | Record mapping | loan_balance | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | loan_rate | the product's loan rate, then 0 | Rate that must exist | the product's loan rate, then 0 | N |
| in_force | Record mapping | commission_paid | rebuilt from the premiums paid since issue | Feature switch proxies | rebuilt from the premiums paid since issue | N |
| in_force | Record mapping | rop_pct | 1 | Feature switch proxies | 1 | N |
| in_force | Record mapping | premiums_paid | rebuilt from the premium and the payments due since issue | Feature switch proxies | rebuilt from the premium and the payments due since issue | N |
| in_force | Record mapping | face_change_policy_year | no change | Feature switch proxies | no change | N |
| in_force | Record mapping | face_before_change | no change | Feature switch proxies | no change | N |
| in_force | Record mapping | underwritten_life_expectancy | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | medical_le_reduction | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | eti_amount | not on extended term | Feature switch proxies | not on extended term | N |
| in_force | Record mapping | eti_expiry_month | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | eti_endowment | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | premium_credit_held | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | glwb_roll_up_years | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | loan_collateral | the loan balance | Feature switch proxies | the loan balance | N |
| in_force | Record mapping | sg_lost_guarantees | none | Feature switch proxies | none | N |
| in_force | Record mapping | sg_failed_last_test | none | Feature switch proxies | none | N |
| in_force | Record mapping | grace_months_in_default | not in default | Feature switch proxies | not in default | N |
| in_force | Record mapping | grace_arrears_fees | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | grace_arrears_coi | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | glwb_guaranteed_amount | the withdrawal percentage at the start age on the benefit base | Feature switch proxies | the withdrawal percentage at the start age on the benefit base | N |
| in_force | Record mapping | glwb_utilization_reached | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | glwb_roll_up_base | rebuilt from the benefit base | Feature switch proxies | rebuilt from the benefit base | N |
| in_force | Record mapping | premium_face | the face | Feature switch proxies | the face | N |
| in_force | Record mapping | strategy_average_sum | none | Rate that must exist | none | N |
| in_force | Record mapping | strategy_average_months | none | Rate that must exist | none | N |
| in_force | Record mapping | strategy_average_start | none | Rate that must exist | none | N |
| in_force | Record mapping | glwb_withdrawing_policies | none | Feature switch proxies | none | N |
| in_force | Record mapping | glwb_withdrawing_values | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | glwb_withdrawing_base | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | glwb_withdrawing_amount | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | glwb_withdrawing_roll_up_base | the withdrawing base | Feature switch proxies | the withdrawing base | N |
| in_force | Record mapping | glwb_withdrawing_minimum_cash_value | rebuilt | Feature switch proxies | rebuilt | N |
| in_force | Record mapping | deferral_months | 0 | Feature switch proxies | 0 | N |
| in_force | Record mapping | rated_years | 0 | Rate that must exist | 0 | N |

Table cells and decoder forms are discussed in BD1_sources. Fixture movement and verification are recorded in BD1_report.

Inputs that can be confused:

- Premium scale: label Change to the scheduled premium, by policy year. Help Multiply the scheduled premium by this amount. Blank runs as one.
- Premium persistency: label Share of scheduled premium paid, by policy year. Help Share of each scheduled premium actually paid. Blank runs as one, so all scheduled premiums are paid.
- Index participation and credit multiplier: participation scales the index return before the strategy formula; the credit multiplier scales the resulting credit. Each uses one when its own value is blank.
- Premium load and premium paid: a load is the share kept from a payment; the paid share is the share received. A blank load keeps nothing; a blank paid share receives the full scheduled payment.
