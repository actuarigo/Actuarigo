# Independent asset adequacy examples

These calculations have not been vetted. Do not rely on them for valuation reporting.

From the repository root run `python3 -B check/replication/asset_adequacy/replicate.py`
(Python 3.10+, standard library). It checks the arithmetic and the retained tables
and exits nonzero on failure. Only use `--write` to deliberately replace those
tables after reviewing assumptions and independent anchors in `verify.py`.
They use no engine code, model folder or engine results, and are not part of the regular checks.
These small synthetic examples isolate numerical decisions. The program does not calculate asset adequacy.

## Reference cases by component

Only **acceptance.csv** supplies the reference values of the two components in the table: opening backing, and interest maintenance reserve (IMR) release. It is a hand ledger in dollars (scale is a ratio). The checker
reconstructs all 52 values with exact rational arithmetic, including row
order and keys. Even `--write` leaves this ledger alone.

| Topic | Convention and reference cases | Exploratory cases in monthly, summary, groups and followup |
| --- | --- | --- |
| Opening sign and cap | Add signed admitted IMR I = T − U to covered liabilities L. Use at most the assets available. Opening surplus = assets − L − I. | Both signs were tested. The subtractive `funding=-1` case reverses the liability sign. Uncapped scaling can create assets. |
| AVR | Disclose separately. Exclude from backing and surplus, even on a default path. | The imr case adds 2 of AVR and spends it on default. Its opening +2 surplus is specific to that case. |
| Release timing | Use the supplied signed opening schedule from month 1. Eligible new rate gains or losses in month b release over b+1 through b+n, using expected life or a flagged maturity proxy. Releases move income without cash. | The imr case spreads annual opening amounts over 12 months. Its next-month start agrees, but the fixed six-month alternative is a sensitivity. |
| Negative IMR | Preserve only the surviving admitted negative opening amount as a floor. Reconcile dated evidence through 2027 and require successor authority from 2028. | The exploratory cases omit incremental nonadmission and separate evidence checks. |

All five component cases are independent. Month 0 is the opening close.
For the opening backing both cases have L = 100.

* **positive** has T = 5, U = 0 and AVR = 9. Book 110, accrued 2 and cash 8
  scale by 105/120 to 96.25, 1.75 and 7. Surplus is zero.
* **short** has T = −8, U = −3 and AVR = 0. I = −5. Only 90 of book backs
  the 95 target, leaving a gap of 5 and surplus of −5.
* **gain** sells half of clean market 104 and book 98 in month 1. The 3
  rate gain releases 1 each in months 2–4. **loss** defers −6 in month 1
  over two months. The balance recovers from −6 to −3 to zero while
  admitted IMR stays zero. Both cases start at zero.
* **opening** starts with admitted −4 and releases −2 in months 1 and 2
  without sales. In all release cases surplus_effect isolates the gain less
  the change in admitted IMR. It excludes all other income and expenses.

## Exploratory synthetic cases

The remaining four CSV files hold exploratory cases.
Even the label `base` denotes one. Their nominal rates, immediate
NY7 shocks before first accrual, optional floor, earned-rate deficiency,
pooling and NY follow-up are diagnostic only. The reference convention separates
interim stress from terminal reruns, discounts diagnostics at the scenario
one-year Treasury rate, scales net NPR within cells and requires explicit
aggregation. NY7 begins with unchanged month zero. No floor is shipped.


* [NAIC Valuation Manual, Jan 1 2026, VM-30 §3.B.5–6](https://content.naic.org/sites/default/files/pbr_data_valuation_manual_current_edition.pdf)
  and [11 NYCRR §95.10(b)–(c)](https://www.law.cornell.edu/regulations/new-york/11-NYCRR-95.10)
  govern allocation. With positive IMR a liability, scale statement holdings
  by (tested reserve + signed admitted IMR + eligible AVR) / unscaled book.
  Remove nonadmitted IMR first. Negative admitted IMR reduces backing assets.
  P3's subtraction combined with P8 gives opening surplus AVR − 2 × IMR.
  Compare `funding=-1` against the base, including −6 versus +2 with positive
  IMR and +8 versus zero with negative IMR. These are legacy sign checks.
  Only the default test uses AVR, fully consumed by a month-one loss. Opening
  surplus here measures tested support, including restricted AVR, and is not
  total company capital. No allocation is shared across blocks.
* NAIC Accounting Practices and Procedures Manual (2026), SSAP 7 ¶2,
  INT 23-01 ¶¶9,14–15 and Appendix A-822 ¶¶1–4. IMR defers interest-related
  realizations over expected remaining life. Credit loss stays outside IMR.
  The negative balance is supplied already admitted. No admission calculation
  is performed in the legacy examples. Straight-line is an illustrative proxy,
  without annual statement grouping, tax or actual amortization factors.
* [ASOP 22 §§3.1.4 and 3.2](https://www.actuarialstandardsboard.org/asop_no/asop-no-22/)
  addresses availability of support, interim shortfalls, scenario interpretation
  and aggregation. P2 pooling needs availability and jurisdiction checks.
  NY §95.10(a) limits aggregation and requires prior written approval across
  lines. Keep standalone results even when offsets are permitted.
* NY §95.10(d)(1)–(5),(i) supplies the seven shapes and market-value
  follow-up. The NY7 set is a New York example. Determine applicability,
  additional stresses, stochastic criteria and publication approval separately.
  P8/P10's book diagnostics alone cannot establish a regulatory conclusion.
  In these runoff fixtures terminal cash (including unpaid deficit) equals
  net market value. With residual obligations or securities one would also
  need terminal market values at frozen prevailing yields. For each negative
  NY7 outcome `followup.csv` reduces peak displacement by 100 bp at a time
  until strictly positive, preserving shape. Extra initial cash under the
  original shock equals shortfall divided by deposit growth, verified by rerun.
  This linear solution is specific to the deposit case.
* Additional reserves follow actuarial judgment and applicable requirements.
  The maximum deficiency is an indicator. No opinion, automatic
  booking rule, general capital solve or C-3 calculation is implied. All examples are pre-tax.

## Inputs and ledger

The December 31, 2025 close is month zero. All amounts are dollars. Every
liability payment is an **external synthetic input**, positive outward at month
end. Use payment each month except where override replaces it. There are no
other policy flows. Statutory balances are **externally supplied** step paths
effective at the indexed close, including month zero. Two exceptions follow.

* For match, independently value the remaining certain benefits by backward
  recursion V(t−1) = (payment(t) + V(t)) / 1.01 with zero terminal value.
  This is a synthetic prospective reserve.
* For reserve, alternatives use the supplied future NPR directly or multiply
  it by 100/80 at each future date. Preserve opening tested reserves of 100.
  Neither NPR nor VM-20 minima are
  calculated here.

All trades, rates, releases, income, discounts and test statistics are calculated.
The schedules and scenario selections in fixtures.json and runs() together
freeze the inputs. Absent credit loss, IMR, AVR and releases are zero.
No transaction costs, calls, spreads, mortality, tax, expenses or random draws.

1. Each bond starts at par, pays nominal annual coupon / 12 monthly and matures
   at the horizon. Write off defaulted face before coupon. The opening one-month
   deposit earns the month's nominal market rate / 12. Reinvest all remaining
   cash each close. A negative terminal deposit records unfunded cash.
2. Net is coupon + principal + interest − payment. After applying opening cash,
   sell only enough face to meet a shortage, capped at remaining face. Price per
   dollar ex coupon is the PV of future coupons and redemption at the current
   flat yield. Gain is proceeds less face sold. Outside the IMR experiment
   gains are recognized immediately. Zero face means the price is unused.
3. Allocate each signed annual opening release equally over its 12 months.
   In imr, defer the entire rate gain or loss and release from the next month
   over remaining months or six months in the sensitivity. Releases affect
   income only. Ending IMR = beginning + transfer − both releases.
4. Assets = remaining face + deposit. Surplus = assets − reserve − IMR.
   Income = coupon + interest + gain − transfer + releases − credit loss.
   Verify change in surplus = income − payment − change in reserve, together
   with cash, par, asset and IMR roll-forwards. Earned rate = income / opening
   assets net of IMR. This choice makes the net asset recursion exact here.
   Each discount factor accumulates reciprocal monthly gross returns from
   month one, using earned or market rates. PV columns discount signed surplus.
5. GPV = max(0, −minimum discounted surplus at months 12, 24, …), excluding
   opening. Surplus already accumulates past results. Never sum successive
   deficits. Binding is the first worst year-end month or zero. Also show
   market-discounted and every-month sensitivities. Test terminal and all
   year-ends separately. For each group require every included path to pass
   and take the largest earned annual GPV as indicated. Sensitivities stay
   separate. The two optional floor runs are scenario diagnostics only.

## Hand checks and errors exposed

| Fixture | Benchmark and failure detected |
| --- | --- |
| match | 100 pays 1 each month plus 100 at maturity. Reserve stays 100 until maturity, surplus always zero. Detects coupon, redemption and reserve timing. |
| mismatch | Month 1 invests 1. At level rates month 2 pays 27.01 with 1.01 deposit, 1 coupon and 25 sold at par. Remaining 75 pays ten coupons of .75. Terminal = 75 + .75 × (1.01^10 − 1)/.01 − 82.5. Detects double interest and stale face. |
| rise / fall / level | Shift nominal 12% by +6, −6 or zero percentage points from month 2 (month 12 for imr). Higher yields require more par sold. Mismatch ends at −.80500, +1.44427 and +.34666 respectively. Detects using par proceeds or resetting fixed coupons. |
| imr / negative | Scale 200 to 102, lose 2, release 3 then 1. At month 12 IMR = 1 + sale gain, month 18 half that under remaining life. Negative IMR −4 releases −2 by month 6. Detects reversed loss signs, immediate recognition, duplicate AVR or cash releases. |
| reserve | Year-one surplus −8, terminal −5. Compare 8/1.01^12 and 5/1.01^24. Scaled NPR increases the first deficit to 10, raw NPR moves the binding date to maturity. Detects summing deficits or using the wrong discount. |
| recovery | Month 6 surplus −20, month 12 −10, terminal +5. Terminal passes, annual fails, indicated 8.87449, monthly 20/1.01^6. Detects missed interim deficits and conflated pass criteria. |
| ny | Flat 6% synthetic Treasury curve, parallel end-month interpolation, immediate shocks before first accrual. In §95.10(d)(1) order use level, ±50 bp/year ramps over ten years (ii,v), ±100 bp/year reversing at five years (iii,vi), ±300 bp jumps (iv,vii). Hold after ten years. Optional (d)(2) five-year half-initial floor applied to this flat curve only in sensitivities. Independent knot interpolation checks all months including year 11. Drop gives 160/1.0025^132 − 100 = 15.07518 indicated. Detects shock timing, reversal, floor and scenario reduction errors. |
| weak / strong | Same zero market rate, different allocations. Bond-only block loses 5. Half deposited, half high coupon earns 12 × 1.2 and ends +9.4. Combined +4.4 hides the 5 deficit. Detects premature netting. Combined is a diagnostic sum with earned rate recomputed on total capital. |

## What is not compared

Nothing here is compared with the engine. A comparison would start with the five small cases
against the engine's position and event traces, and would separately cover assignment and ownership, scheduled tails, calls, mixed
gains and loss admission, curve timing, reserve runoff, interim and terminal
support reruns, aggregation, signed replay and disabled byte identity.
The hand ledger covers only the named components. It does not establish
end-to-end equivalence.

Join full unrounded traces by snapshot, entity, pool, scenario set and ID,
variant, trial, period, component and detailed source keys. Require exact
order, keys, dates, availability and classifications. Reject duplicate,
missing or nonfinite values. Report first divergence, signed difference
and tolerance. Do not refresh the reference values from the engine.

The exploratory tables use their own internal absolute 1e−9 checks and up to
12 decimal places. Their rounded values and thresholds are unsuitable
for a comparison with the engine.
