# Participating whole life test tables

MADE UP for the Go tests and `check/independent_par.py`. They are no company's dividend scale or
PUA basis and must not be used for anything else.

| File | What | Layout |
|---|---|---|
| `div_scale_wl.csv` | dividend per 1,000 of face, paid at the end of each policy year | `issue_age,1,2,…,100`; issue ages 18 to 80 |
| `div_scale_pua.csv` | dividend per 1,000 of paid-up additions face | as above |
| `pua_purchase_rate.csv` | single premium per 1 of PUA face: whole life NSP at 4% on 40% of the 2015 Preneed Basic male ultimate rates, all dead at 130 | `attained_age,rate`; ages 0 to 130 |
| `pua_cash_value_rate.csv` | PUA cash value per 1 of face: 95% of the purchase rate to age 89, 100% from 90 | as above |
| `div_scale_pua_attained.csv` | dividend per 1,000 of PUA face by attained age, for `pua_scale_by: attained_age`: 1.00 at 18, up 0.12 a year, at most 12.00 | `attained_age,rate`; ages 18 to 130 |
| `div_reserve_wl.csv` | reserve per 1,000 of face at the end of each policy year, for the interest adjustment's `reserve_table` base: min(1,000, 1,000 × y / (110 − issue age)) | `issue_age,1,2,…,100`; issue ages 18 to 80 |
| `div_np_wl.csv` | net premium per 1,000 of face, for the same base: 8.00 at 18, up 0.50 a year of issue age | `issue_age,rate`; issue ages 18 to 80 |
| `bonus_cv_years.csv` | reversionary bonus cash value per 1 of attached bonus: 1.04^−n, n the policy years to maturity | `years_to_maturity,rate`; 0 to 40 |
| `bonus_cv_attained.csv` | reversionary bonus cash value per 1 of attached bonus: 90% of `pua_purchase_rate.csv` | `attained_age,rate`; ages 0 to 130 |

The with-profits fixtures that use the two bonus tables (`../bonus_endowment_uk.yaml`, `../bonus_money_back.yaml`,
`../bonus_wl.yaml`, `../bonus_wl_cash.yaml`) are made up too: their bonus rates are no company's declarations.
