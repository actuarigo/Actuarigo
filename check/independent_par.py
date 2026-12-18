"""Independent check of participating whole life (dividends, options, PUAs).

Runs the Go engine on the participating test fixtures twice, on the par basis
(testdata/liability_assumptions_wl_par.yaml) and on the same cells under the
non-par whole life basis it copies (liability_assumptions_wl.yaml), then
recomputes every par cell's dividend layer month by month from the raw
dividend scale, PUA purchase and cash value tables and the in-force file,
with no code shared with the engine: the dividend at each anniversary, the
four options, the PUA roll-forward, accumulations with interest and
withdrawals, premium credits, terminal dividends, and the totals they
change (premiums, death benefits, surrenders, cash values, the net cash flow
and the PVs). Reduced paid-up is not supported (SPEC_V2): every lapse takes
the cash value, so the RPU totals below (pua_r, acc_r, cred_r, units) stay 0;
dividends_on_paid_up is false throughout (true is refused).

The base policy's decrements are recomputed here too (2015 Preneed Basic
select and ultimate, the whole life basis' scalars, 1% generational
improvement from 2015, its lapse rates) and checked against the non-par
run. What is read from the non-par run: its own cash flows (premiums, death
benefits, surrenders, expenses, commissions, cash values) and when premiums
fall due, which check/independent.py and check/independent_surrenders.py
recompute; dividends do not change them.
Where the engine keeps amounts per policy, this script keeps totals and
scales them by the share of policies that stay.

Three runs, which between them set every dividends switch to every value:
  base     the par basis as shipped (a PUA cash value
           table below the purchase table, every switch at its default),
           cash_flow_timing 0.5
  stress   PUA cash values by plan (the purchase rates
           but for plan PARWD), the first dividend in policy year 1,
           accumulation at 5%, a scale scalar of 0.9, a terminal scalar of
           0.6, the terminal dividend at maturity, premium credits paid at
           the next anniversary, premium-reduction dividends without
           premiums in cash, anniversary exits getting the dividend and a
           full post-mortem dividend, cash_flow_timing 0.25
  stress2  the PUA scale by attained age, PUAs bought at
           the age ending, premium credits forfeited, premium-reduction
           dividends without premiums buying PUAs, a pro-rata post-mortem
           dividend and a terminal scalar by plan, cash_flow_timing 0.75
And one run per review fix (SPEC 2c), each on the base run's switches:
  floor    the accumulation rate on the 5y tenor of interest_scenarios_3
           scenario 3 (5%, then 3% from month 12) with a 4% floor: the
           accumulations earn max(4%, the tenor rate) each month
  ia_*     an interest-adjusted scale (dividends.interest_adjustment) on the
           10y tenor of each of interest_scenarios_3's scenarios against a
           scale rate of 5%: on the cash value base (the non-par run's cash
           value at the start of the policy year plus the year's premiums,
           for the year in progress at the valuation date those not yet
           paid), and on the reserve base (testdata/par/div_reserve_wl.csv
           and div_np_wl.csv, the net premium only in a year with a premium
           due) with PUA dividends adjusted on the PUA cash value
           and the dividend rate floored at 4%; and the column
           dividend_interest_adjustment
  calendar scale_scalar_by_calendar_year {2027: 0.9, 2029: 0.8}: every
           dividend declared at an anniversary in 2027 or 2028 × 0.9, from
           2029 × 0.8, and the terminal dividends paid in a month ending in
           those years the same
And the lapse at the horizon (SPEC C1):
  base_horizon  the base run with lapse_at_horizon: true: in the last month
           every policy in force at the month-end lapses
           and is paid the cash value in force then (the non-par run's, the
           PUA cash value, the accumulations, paid out of the balance) and the
           terminal dividend on surrender, discounted a full month; the
           month's dividend and every premium credit are paid in cash first
           (as at an expiry or a maturity)
And for the traditional fixes (SPEC A4):
  maturity the stress run's switches with maturity_age 100 (on both runs):
           in the month before the anniversary at 100 no policy lapses, and
           every survivor is paid with the face
           (the non-par run's) its PUA face, accumulations at τ and terminal
           dividend; the dividend declared
           then is paid in cash whatever the option, the premium credits of
           the maturing policies and those held to the next anniversary are
           paid in cash then whatever premium_credit_on_exit, and nothing
           follows (an expiry, under coverage_to_age, the same)
  before   lapse.on_due_date: before_premium (on both runs): a premium
           month's lapses leave before it, so the premium credit is released
           against the payers' premiums only and the lapses leave with all
           of theirs, and with the PUA cash value and the accumulations at
           the month's start (no interest to τ)

Usage, from the repo root: python3 check/independent_par.py ."""
import csv, sys, os, subprocess, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import by_issue_age_and_year, one_sex  # noqa: E402
from _lib.paid import effective_issue  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
N = 600
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1, "single": 0}
by_year = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0

from _lib import par_raw as raw
raw.configure(root, td)
clear_gone = raw.clear_gone
base_basis = raw.base_basis
stress_basis = raw.stress_basis
stress2_basis = raw.stress2_basis
project = raw.project

# --- runs ------------------------------------------------------------------------
def run_engine(d, basis_path, layout, tau, scenarios=""):
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\ncash_flow_timing: {tau}\n{scenarios}lines_of_business:\n"
        f"  - {{name: wl, product: whole_life, inforce: {td}/modelpoints_wl_par.csv, inforce_layout: {td}/inforce/{layout}, assumptions: {basis_path}}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml", "-seriatim", "-detail", "all", "-out", f"{d}/out"]),
                       cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{d}: the engine failed:\n{p.stderr}")

def run(name, par_src, b, tmp, scenarios="", nonpar_edit=lambda s: s):
    d = f"{tmp}/{name}"
    os.makedirs(f"{d}/par"); os.makedirs(f"{d}/nonpar")
    fix = lambda s: s.replace("../tables/", f"{root}/tables/").replace("table: par/", f"table: {td}/par/").replace("value: par/", f"value: {td}/par/")
    open(f"{d}/par/basis.yaml", "w").write(fix(par_src))
    run_engine(f"{d}/par", f"{d}/par/basis.yaml", "actuarigo_par.yaml", b["tau"], scenarios)
    # The same cells, non-par: the standard layout reads no par column.
    open(f"{d}/nonpar/basis.yaml", "w").write(fix(nonpar_edit(open(f"{td}/liability_assumptions_wl.yaml").read())))
    run_engine(f"{d}/nonpar", f"{d}/nonpar/basis.yaml", "actuarigo_standard.yaml", b["tau"])
    worst, n = {}, 0
    summary = {r["id"]: r for r in csv.DictReader(open(f"{d}/par/out/wl/policy_summary.csv"))}
    np_summary = {r["id"]: r for r in csv.DictReader(open(f"{d}/nonpar/out/wl/policy_summary.csv"))}
    for mp in csv.DictReader(open(f"{td}/modelpoints_wl_par.csv")):
        np_rows = list(csv.DictReader(open(f"{d}/nonpar/out/wl/{mp['id']}_cashflows.csv")))
        got = list(csv.DictReader(open(f"{d}/par/out/wl/{mp['id']}_cashflows.csv")))
        D, rows, s = project(b, mp, np_rows, float(np_summary[mp["id"]]["opening_cash_value_total"]) / float(mp["policy_count"]))
        clear_gone(rows)
        assert len(got) == N and int(summary[mp["id"]]["duration_months_at_start"]) == D
        checks = [(k, r[k], float(g[k]), 1e-9) for r, g in zip(rows, got) for k in r if not k.startswith("_")]
        checks += [(k, s[k], float(summary[mp["id"]][k]), 1e-6) for k in s if k != "dividend_option"]
        if summary[mp["id"]]["dividend_option"] != s["dividend_option"]:
            worst["dividend_option"] = (1.0, mp["id"], s["dividend_option"], summary[mp["id"]]["dividend_option"], 0)
        for k, want, have, tol in checks:
            diff = abs(want - have) / max(1.0, abs(want))
            if diff > worst.get(k, (0,))[0]:
                worst[k] = (diff, mp["id"], want, have, tol)
            n += 1
        # scale scalar 0: the non-par cell, cell for cell (not with an interest
        # adjustment, which the scalar does not scale)
        if mp["plan_code"] == "PAR0" and not b.get("ia"):
            # (with the lapse at the horizon on the par run only, but for the last month)
            for g, h in zip(got[:N - 1] if b.get("horizon") else got, np_rows):
                for k in h:
                    if g[k] != h[k]:
                        worst["PAR0 = non-par"] = (1.0, mp["id"], h[k], g[k], 0)
    bad = {k: w for k, w in worst.items() if w[0] > w[4]}
    print(f"{name}: {n} values compared, worst relative difference {max(w[0] for w in worst.values()):.2e}")
    for k, (diff, pid, want, have, _) in sorted(bad.items()):
        print(f"  DIFF {k}: {pid} want {want!r} got {have!r} ({diff:.2e})")
    return not bad

tmp = mkdtemp()
base_src = open(f"{td}/liability_assumptions_wl_par.yaml").read()
ok = run("base", base_src, base_basis(), tmp)
# base_horizon: the base run with lapse_at_horizon on the par basis (the non-par run, which gives the
# base decrements and cash values, stays as it is).
b = base_basis()
b.update(horizon=True)
ok &= run("base_horizon", base_src + "\nlapse_at_horizon: true\n", b, tmp)

def edit(src, pairs):
    for old, new in pairs:
        assert src.count(old) == 1, old
        src = src.replace(old, new)
    return src

src = edit(base_src, [
    ("  pua_cash_value_rate: {table: par/pua_cash_value_rate.csv}",
     "  pua_cash_value_rate:\n    table:\n      - {plan: PARWD, value: par/pua_cash_value_rate.csv}\n      - {value: \"\"}"),
    ("  first_dividend_year: 2", "  first_dividend_year: 1"),
    ("  accumulation_rate: 0.035", "  accumulation_rate: 0.05"),
    ("    - {value: 1.0}\n  first", "    - {value: 0.9}\n  first"),
    ("  terminal_dividend_from_year: 10", "  terminal_dividend_from_year: 10\n  terminal_dividend_scalar: 0.6\n"
     "  terminal_dividend_on_maturity: true\n  premium_credit_on_exit: next_anniversary\n"
     "  premium_reduction_without_premiums: cash\n  anniversary_exits_get_dividend: true\n  post_mortem_dividend: full")])
ok &= run("stress", src, stress_basis(), tmp)

src = edit(base_src, [
    ("  pua_scale: {table: par/div_scale_pua.csv}", "  pua_scale: {table: par/div_scale_pua_attained.csv}\n  pua_scale_by: attained_age"),
    ("  terminal_dividend_from_year: 10", "  terminal_dividend_from_year: 10\n  terminal_dividend_scalar: [{plan: PARTD, value: 0.5}, {value: 1.0}]\n"
     "  pua_purchase_age: last\n  premium_credit_on_exit: forfeit\n"
     "  premium_reduction_without_premiums: pua\n  post_mortem_dividend: pro_rata")])
ok &= run("stress2", src, stress2_basis(), tmp)
# floor: a floored accumulation rate on a falling scenario.
b = base_basis()
b.update(acc_rate=lambda t: max(0.04, 0.05 if t < 12 else 0.03))
ok &= run("floor", edit(base_src, [("  accumulation_rate: 0.035", "  accumulation_rate: {tenor: 5y, scalar: 1, spread: 0, floor: 0.04}")]), b, tmp,
          f"scenarios: {{interest: {td}/interest_scenarios_3.yaml, run: 3}}\n")
# calendar: the scale cut from a calendar year.
b = base_basis()
b.update(calendar=lambda year: 0.8 if year >= 2029 else 0.9 if year >= 2027 else 1.0)
ok &= run("calendar", edit(base_src, [("  terminal_dividend_from_year: 10", "  terminal_dividend_from_year: 10\n  scale_scalar_by_calendar_year: {2027: 0.9, 2029: 0.8}")]), b, tmp)

# ia_*: an interest-adjusted scale on each scenario, on each base.
TENOR_10Y = {1: lambda t: 0.05, 2: lambda t: 0.05 if t < 12 else 0.07, 3: lambda t: 0.05 if t < 12 else 0.03}
for scen in (1, 2, 3):
    for kind, block, ia in (
            ("cash", "    dividend_rate: {tenor: 10y}\n    scale_rate: 0.05\n",
             dict(kind="cash_value", rate=TENOR_10Y[scen], scale_rate=0.05, pua_base=False)),
            ("reserve", "    dividend_rate: {tenor: 10y, scalar: 1, spread: 0, floor: 0.04}\n    scale_rate: 0.05\n"
                        "    base: {kind: reserve_table, table: par/div_reserve_wl.csv, net_premium: {table: par/div_np_wl.csv}}\n"
                        "    pua_base: pua_cash_value\n",
             dict(kind="reserve_table", rate=lambda t, r=TENOR_10Y[scen]: max(0.04, r(t)), scale_rate=0.05, pua_base=True))):
        b = base_basis()
        b.update(ia=ia)
        src = edit(base_src, [("  terminal_dividend_from_year: 10", "  terminal_dividend_from_year: 10\n  interest_adjustment:\n" + block)])
        ok &= run(f"ia_{kind}_{scen}", src, b, tmp, f"scenarios: {{interest: {td}/interest_scenarios_3.yaml, run: {scen}}}\n")
# maturity: the stress switches (terminal dividend at maturity, credits held to the
# next anniversary) with a maturity age, on both runs.
stress_src = edit(base_src, [
    ("  pua_cash_value_rate: {table: par/pua_cash_value_rate.csv}",
     "  pua_cash_value_rate:\n    table:\n      - {plan: PARWD, value: par/pua_cash_value_rate.csv}\n      - {value: \"\"}"),
    ("  first_dividend_year: 2", "  first_dividend_year: 1"),
    ("  accumulation_rate: 0.035", "  accumulation_rate: 0.05"),
    ("    - {value: 1.0}\n  first", "    - {value: 0.9}\n  first"),
    ("  terminal_dividend_from_year: 10", "  terminal_dividend_from_year: 10\n  terminal_dividend_scalar: 0.6\n"
     "  terminal_dividend_on_maturity: true\n  premium_credit_on_exit: next_anniversary\n"
     "  premium_reduction_without_premiums: cash\n  anniversary_exits_get_dividend: true\n  post_mortem_dividend: full")])
# (the non-par basis sets maturity_age: 0; the par basis, without the key, gets it after discount_rate)
with_maturity = lambda s: edit(s, [("\nmaturity_age: 0\n", "\nmaturity_age: 100\n")] if "\nmaturity_age: 0\n" in s
                               else [("\ndiscount_rate: 0.05\n", "\ndiscount_rate: 0.05\nmaturity_age: 100\n")])
b = stress_basis()
b.update(maturity_age=100)
ok &= run("maturity", with_maturity(stress_src), b, tmp, nonpar_edit=with_maturity)
# before: lapses before a due premium, on both runs.
with_before = lambda s: edit(s, [("\nlapse:\n  rates_by_policy_year:", "\nlapse:\n  on_due_date: before_premium\n  rates_by_policy_year:")])
b = base_basis()
b.update(before=True)
ok &= run("before", with_before(base_src), b, tmp, nonpar_edit=with_before)
print("all agree" if ok else "DIFFERENCES FOUND")
sys.exit(0 if ok else 1)
