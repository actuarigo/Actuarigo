# VM-20 net premium reserve rebuild

This is an independent formula replication, not a valuation. The regulatory
source is the NAIC Valuation Manual, January 1, 2026 edition (VM-20 §§2.A,
2.C, 3.B–E, 6.B, 8.B). The product sources are the starter input files, the shipped rates,
and `docs/actuarial/us_statutory.md` and the universal life product overview.
The rebuild shares no code with the engine and takes no engine reserve. It takes the engine's projection and opening
files, with cash flows, balances, policy counts and guarantee mechanics.

## Cases and reproduction

Run from this directory with Python 3.10+ and no third-party dependencies.

```sh
python3 rebuild.py --projections /tmp/reserve-audit/vm20_npr
python3 rebuild.py --export-inforce /tmp/reserve-audit/vm20_npr/inputs
```

The typical case is T0000000, level 20-year term. The featured case is T0000002,
10-year level term with guaranteed annually renewable premiums thereafter,
including the shock-lapse/135% test. Because that one contract cannot exercise
the secondary guarantee, U0000000 is included as a full monthly companion with
a specified premium of $2,400 a year to age 90 and no catch-up. Each monthly case
includes elapsed month 0 at the December 31, 2025 close and all 720 projected
month-ends. The 25-record close cohort includes 13 term and 12 universal life
records, five calendar years plus 2025, both sexes, multiple plans and ages.
Three term variants change just the ID and underwriting fields since the
starter records are nonsmokers with no preferred class specified. A_SM_F and
A_SM_M are term smokers generated from T0000004 and T0000006. A_PR_F is
preferred nonsmoker T0000017. Use `--original-cohort` for their exact starter
counterparts. This does not change the monthly cases.

The outputs give dollars per policy unless the column says group, allocated,
or aggregate. `annual_schedule.csv` records annual ingredients including
pre- and post-level guaranteed premiums, annual lapse, mortality, the net
premium and the terminal or required fund. The other CSVs contain as-of-date
intermediates and each reserve candidate. Read an empty cell as unavailable or
inapplicable, not zero. These numbers use a 2025 close with the 2026 manual
and the starter issue-year yield series and seeds, not an
externally asserted market curve.

## Regulatory choices and silences

| Topic | Choice | What a different choice changes |
|---|---|---|
| Issue-year interest, §3.C.2 | Use the smaller of the June-ending prior-year 12- and 36-month yield averages, starter 2020 rate seed and the statutory base deadband. For term the weighting uses the full maximum guaranteed duration including ART. Use the enhanced rate for Term and the with-guarantee ULSG candidate and base rate for the no-guarantee ULSG candidate, as specified in §§3.C.2.a–b. | Weighting by the initial level window, applying a single enhanced rate to both universal life candidates (the documentation summarizes ULSG under the enhanced rate), or moving the rounding step changes modeled PVs and net premiums. |
| Mortality, §3.C.1 | Use 2017 CSO loaded ANB select-and-ultimate. Elect uncategorized smoker/nonsmoker tables under the assumption that the plan distinguishes smoking for nonforfeiture too. The select table continues on the last duration by attained age. No preferred class election or certification is assumed. `--composite` repeats the check on composite rates. | Smoking changes the table in the default run. Preferred vs ordinary nonsmoking does not. The composite option erases the smoking split. No extra mortality adjustment under §3.C.1.g or rating under §3.C.1.f without support. |
| Term settlement and timing, §§3.B.3, 3.C.3.b, 3.C.4 and 3.D.1 | Continued guaranteed premium determines each ART year's period. Deaths are uniform with immediate settlement. Lapses occur only after each year's deaths. The last payable premium year, with no later premium, gets zero lapse. The pre/post shock split uses the largest uncapped ratio and restores issue equivalence. At a fractional year use linearly interpolated terminal values plus the unearned whole annual valuation premium, with unpaid installments held separately as a due/deferred asset. At an anniversary, before the premium due the next morning, no unearned or due/deferred premium is held. COI to next paid-to date uses pro-rata annual q unless the caller supplies months remaining. Post-expiry rows and term cash value are zero. | Depending on the band's timing, month-end age, anniversary convention, exact provisions for modal premiums or interpretation of next paid-to date, the term reserve and especially its floor can differ. All shipped term case inputs here are annual. |
| ULSG no-guarantee path, §3.B.5.d | Roll the contract monthly rather than collapsing its monthly COI and charges to annual Model 585 arithmetic. Use starter maximum charges (including maximum COI select 4 and attained-age continuation), 2% guaranteed crediting floor, GPT corridor, start-of-month NAR and maturity at 121. Interpret the starter age-95 premium stop as contractual and solve the level annual premium from issue and the requisite AV from each date. Project from greater of actual and requisite AV. Expense balance uses the next-year value discounted under §3.B.5.d.iii; death benefits interpolate within a month and maturity pays remaining AV. | The Model 585 annual convention described in the product overview, a different reading of premium-permitted years, policy-year ending age, NAR discount or age interpolation can materially change required fund, benefit PV and funding ratio. |
| Specified-premium guarantee, §§3.B.1 and 3.B.5.c | Treat the monthly due specification as a cumulative test with early payments permitted, so the default fully funded amount is $2,400 times contractual years to age 90 and the level measure is $2,400 times anniversaries paid. Use supplied cumulative premiums and active flag when present. At close, reconstruct cumulative premiums on the schedule, following the product description of missing opening state. Use the longest period, not a separate exhaustive test of all shorter periods, since there is no independent alternative funding requirement. While not yet expired but reported lost, use no-guarantee path alone. The NSP uses level face because the SG only guarantees coverage at face, not funds creating a contingent corridor benefit. For issue SG net-premium equivalence, include projected death and surrender benefits during the guarantee period, no endowment at SG expiry, and 1% annual lapse at the end of each year. | The starter product overview does not settle prepayability for the statutory FFSG denominator, guarantee opening flags, the discontinued vs expired distinction, or exactly how to model guarantee-period death and surrender benefits and fractional reserve expense. Override ASG, FFSG and LSG for contract evidence. Read rows marked `assumed_contract_funding` as candidate estimates. |
| UL floor, §3.D.2 | Take account value and surrender value per survivor from the projection where available. Use tabular annual q divided by 12 times the current NAR for COI to the next processing date. | Using constant-force monthly q, contractual NAR discount or a different processing date changes the floor. |
| Ceded NPR, §§3.E and 8.B | Assume no credit for ULSG, term face at or below the starter treaty retention of $200,000, or an ended contract. Other term ceded NPR credits stay blank pending separately supplied values; no independent YRT reserve credit claimed here. | Direct NPR is available. Net NPR depends on the credit, with reserve minima and excess reflecting the side being measured. |
| DET, §6.B | Term is ineligible and starter ULSG is marked material, so neither may pass. No SET is rebuilt. An explicitly supplied non-material ULSG case passing SET may test with zero lapse, undiscounted annual premiums and the no-SG valuation net premium schedule, plus the contract gross premium if specified. Compare PE and CSO death PV on the reconstructed funding trajectory, and use PE to recompute issue valuation net premiums if the group death PV is higher, per §6.B.5.d. The docs instead disclose use of CSO and automatic failure on higher PE, so do not silently copy that departure. | A numerical result needs complete PE mortality and homogeneous membership. Non-materiality is an external input. A qualifying certification may be accepted as given, never generated. There is no complete eligible real counterpart here. |
| Reserve aggregation, §§2.A and 2.C | Read DR and SR as given per group, category and side. Use only NPR where permitted, otherwise the applicable larger supplied reserve less NPR net of the deferred asset, floored at zero excess. Allocate excess in proportion to producing policies' minimum NPRs. Leave allocation unavailable on a zero NPR denominator. | Different group membership or legal eligibility changes the calculation. Missing DR or required SR leaves the minimum blank rather than treating the omitted reserve as zero. |

## Optional file contract

Put non-reserve projections in `term_nonreserve` and `ul_nonreserve`
under the passed directory, named `<id>_cashflows.csv`, with
`opening_nonreserve.csv` per product. The month-ends use `inforce_eom`,
`account_value_eom` divided by that count, `cash_value_per_policy_eom`,
`sg_spec_pass` and `sg_spec_premiums_paid`. The opening rows use
`policy_count,account_value_per_policy,opening_cash_value_total,sg_status`.
With no projection, term per-policy values still run and ULSG runs at the
close with contractual fallback state; later balances and reserves stay blank.

`--policy-given` is additive. Its header starts with `id,month`. Optional
values are `policy_count,account_value,cash_surrender_value,asg,ffsg,lsg,
cumulative_premiums,guarantee_active,months_to_paid_to,ceded_npr_credit`.
The optional `--groups` CSV is keyed by `group,month,side` (side is
`direct` or `net`) and accepts `member_ids,material,set_pass,certified,
contract_annual_gross,dr,sr`. Members are delimited by `|` and must be one
reserving category. Do not include a gross contractual premium override if
the default level premium at issue is appropriate. `--pe` columns are
`id,policy_year,q` on the full issue-to-end path. For real data, only mark
`certified` when the group meets §6.B.2.b. Do not pass a modeled reserve already
net of the NPR or a summary with categories combined.

The checked-in group output records legal DET failures and explicitly missing
modeled reserve totals. An out-of-sample arithmetic check used the same term
NPR and a supplied DR of $2,000 and SR of $2,500 (not engine values), for an
aggregate minimum of $2,500. A separate non-material ULSG check with zero
synthetic PE mortality tested the premium comparison and the no-DR/SR branch.
These arithmetic fixtures are not represented as engine results.

## Conventions aligned with the engine

The table above gives the choices made from the regulation and the documentation alone. The checked-in results follow the engine on
the points below, and are not independent on them. The term floor is not aligned. The rebuild holds it to the next
paid-to date, and so does the engine. The regular script `independent_vm20_npr.py` recalculates
that floor at every month-end.

- The term reserve before the floor is half the sum of the prior terminal
  reserve, the annual valuation net premium, and the next terminal reserve. The two terminal reserves are independently held at zero.
  The final month after expiry does not carry a reserve. The paired asset uses
  the count of unpaid installments. The CSV shows the diagnostic half-year
  insurance cost next to the paid-to-date cost. The featured policy has a
  capped shock lapse at year 10.
- The term cohort's smoker variants use the explicit standard-smoker keys
  and the preferred variant uses the preferred nonsmoker key picked by the
  configured mortality table. They are lookup tests, not evidence of a
  qualified preferred election. Mortality, lapse, valuation rates, premiums,
  and terminal values agree with the engine's methods on the same
  guaranteed schedules. The printed projection mortality table is distinct.
- The ULSG no-guarantee candidate uses the documented Model 585 annual roll.
  Age 95 is a planned premium stop, not a separately supplied contractual
  prohibition. Its two adjacent anniversary reserves are evaluated at the
  current account value and interpolated. The guarantee candidate uses the
  issue-lapse allowances and death-only net single premium, discounting the
  next anniversary's allowance between anniversaries. An underfunded opening
  guarantee without catch-up does not continue just because the inherited
  guarantee label is active.
- The starter comparison runs attach no treaties. Pass --no-ceded for
  those, unlike the separate reporting fixture with YRT. Long-tail ULSG
  exposures need high precision via --policy-given to support a cent-per-
  policy tolerance, because the public CSV rounds the count.
- For the eligible reporting fixture's disclosed CSO DET, use zero lapse,
  the larger annual valuation net premium of the two ULSG legs while both
  are in range, and the fixture's specified gross premium and payment term.
  The numeric net, gross and failure tie. The §6.B.5.d PE adjustment is
  not independently checked. The SET outcome and DR/SR are taken as given.
