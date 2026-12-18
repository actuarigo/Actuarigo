"""Independent check of policy loans (projection/loans.go, the loan block of
projection/accountvalue.go).

Runs the Go engine on the loan test fixtures and recomputes every policy's
loan, month by month, from the engine's method, with no code shared with the engine. From each policy's detail file
it takes only what the loan does not set: the policies in force, deaths,
lapses, reduced paid-up elections and expiries, the policy year and the cash
value per policy (at τ for universal life, cash_value_per_policy_at_timing;
and, at the valuation date, policy_summary.csv's opening cash value). Everything loan-related is rebuilt: the charged rate (the
basis', the record's loan_rate, or the 5-year scenario rate plus 2%), the
accrual to the loan step, the overloan test (against the cash value on
whole life or the account value before the surrender charge on universal
life, both at the loan step), the new loan
(none: new loans are not modeled, SPEC_V14; the bases take no utilization),
the netting of the balance accrued to τ by the policies leaving, at most
each one's benefit (the death benefit, the cash value at τ), the rest
written off, the balance converted on a reduced paid-up election, the interest accrued,
the balance at the month-end, and, for universal life, the collateral account
credited 4%, swept up to the balance at the loan step each month (with the
new loan, as far as the account value then less the collateral holds it). It then checks the line totals and PVs of aggregate_summary.csv
and that net_cash_flow is the gross cash flow less new loans plus the
netting. A universal life month with no policy surrendering, whose account
value at τ the outputs do not hold, takes its overloan as given.

Lines (testdata/): wl_loans (whole life, cash values from the run's
nonforfeiture basis), wl_loans_var (the 5-year rate of scenario 3 of
interest_scenarios_3 plus 2%), ul_loans (universal life, the cash value
basis), ul_loans_var (the account value basis: its available value is the
account value at τ, which the outputs do not hold, so its new loans are
checked against the roll-forward only), ul_loans_by_year (both rates given
by policy year, every value equal: 6% charged and 4% credited, as ul_loans),
ul_loans_part (participating loans: no collateral account, so
collateral_value_eom is 0, and the account value per policy is the same
line's without loans, month by month), endowment_loans (endowments on
endowment_loans.yaml, with opening balances, modelpoints_endowment_loans.csv:
at 7%, or the record's loan_rate (ESP10's 15% overloans it); the money-back plans' survival benefits repay the
balance of the policies staying, at the month-end with its interest, up to
the benefit, and the maturing policies settle it against the maturity
benefit), and wl_loans_horizon and ul_loans_horizon (wl_loans and ul_loans with
lapse_at_horizon: true, over 10 years beside the same lines without it: in the last month the policies in force at its end,
read from the line without it, lapse, paid their cash value or account value
at the month-end, against which the balance then is netted, at most that,
the rest written off, at the month-end; nothing is left), and wl_loans_re_pv (wl_loans on the
pv_cash_flows reserve, which values the loans, under reinsurance_loans.yaml: its loans are
wl_loans', and as no loan is shared with the reinsurer its 40% coinsurance cedes 40% of the gross
death benefits and surrenders, and as its reserve 40% of the PV at the discount rate of the gross
flows it cedes, benefits less the premiums net of the allowances). Each has opening balances and a fixed
loan_rate; each has an overloan case. No line takes a new loan: none is modeled (SPEC_V14).

Universal life (USL02_1 Phase 2): the loan step is the contract's, at the
monthiversary (the start of the month): nothing accrues before it, the
overloan test reads the account value then (the account value at τ less
each account's growth from the monthiversary to τ: the declared rate's on
the earning account, the collateral's own), the collateral is swept up to
the balance then, and the balance and the collateral are credited for the
whole month from there for those staying. Policies leaving at τ settle
the balance accrued to τ against what they are paid then. Whole life and endowments keep the loan
step at τ.

Usage, from the repo root: python3 check/independent_loans.py ."""
import csv, os, sys, subprocess
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
td = MODEL
TAU = 0.5

def rows(path):
    return list(csv.DictReader(open(path)))

# --- the bases (testdata/wl_loans*.yaml, ul_loans*.yaml) ------------------------
# No new loans (SPEC_V14): only the balances at the valuation date are projected.
def util_wl(plan, py):
    return 0.0

def util_ul(plan, py):
    return 0.0

def scenario_rates(csvpath, scenario, n):
    """The 5y rate by projection month (time 0 = month 1): sparse rows repeat."""
    pts = sorted((int(r["time"]), float(r["5y"])) for r in rows(csvpath) if int(r["scenario"]) == scenario)
    out, j, cur = [], 0, pts[0][1]
    for t in range(n):
        while j < len(pts) and pts[j][0] <= t:
            cur = pts[j][1]; j += 1
        out.append(cur)
    return out

by_year = lambda v, py: v[min(py, len(v)) - 1]
# rate(t, py) is the charged rate in projection month t, policy year py; cred(py) the collateral's
# credited rate (None: participating, no collateral account)
LINES = {
    "wl_loans":     dict(product="whole_life", inforce="modelpoints_wl_loans.csv", layout="actuarigo_loans.yaml", basis="wl_loans.yaml",
                         util=util_wl, rate=lambda t, py: 0.06, av=False, basis_av=False),
    "wl_loans_var": dict(product="whole_life", inforce="modelpoints_wl_loans.csv", layout="actuarigo_loans.yaml", basis="wl_loans_variable.yaml",
                         util=util_wl, rate=None, av=False, basis_av=False),
    "ul_loans":     dict(product="ul", inforce="modelpoints_ul_loans.csv", layout="actuarigo_ul_loans.yaml", basis="ul_loans.yaml",
                         util=util_ul, rate=lambda t, py: 0.06, av=True, basis_av=False, cred=lambda py: 0.04),
    "ul_loans_var": dict(product="ul", inforce="modelpoints_ul_loans.csv", layout="actuarigo_ul_loans.yaml", basis="ul_loans_variable.yaml",
                         util=util_ul, rate=None, av=True, basis_av=True, cred=lambda py: 0.04),
    "ul_loans_by_year": dict(product="ul", inforce="modelpoints_ul_loans.csv", layout="actuarigo_ul_loans.yaml", basis="ul_loans_by_year.yaml",
                         util=util_ul, rate=lambda t, py: 0.06, av=True, basis_av=False,
                         cred=lambda py: 0.04),
    "ul_loans_part": dict(product="ul", inforce="modelpoints_ul_loans.csv", layout="actuarigo_ul_loans.yaml", basis="ul_loans_participating.yaml",
                         util=util_ul, rate=lambda t, py: 0.06, av=True, basis_av=False, cred=None, same_av_as="ul_no_loans"),
    "endowment_loans": dict(product="endowment", inforce="modelpoints_endowment_loans.csv", layout="actuarigo_endowment_loans.yaml",
                         basis="endowment_loans.yaml", util=lambda plan, py: 0.0, rate=lambda t, py: 0.07,
                         av=False, basis_av=False),
    # the participating line's basis without loans, for its account value
    "ul_no_loans":  dict(product="ul", inforce="modelpoints_ul_loans.csv", layout="actuarigo_ul.yaml", basis="liability_assumptions_ul.yaml",
                         av=True, reference=True),
}
N = 600
var3 = [r + 0.02 for r in scenario_rates(f"{td}/interest_scenarios_3.csv", 3, N)]
var1 = [r + 0.02 for r in scenario_rates(f"{td}/interest_scenarios.csv", 1, N)]
LINES["wl_loans_var"]["rate"] = lambda t, py: var3[t]
# A projection names one scenario file and run for all its lines: wl_loans_var runs in one of its own,
# on the falling path (scenario 3 of interest_scenarios_3); the others on the level one-scenario file.
LINES["wl_loans_var"]["scenarios"] = ("interest_scenarios_3.yaml", 3)
LINES["ul_loans_var"]["rate"] = lambda t, py: var1[t]
# wl_loans on the pv_cash_flows reserve, which values the loans, 40% coinsured (and 30% YRT of the
# death benefit less the cash value the coinsurance leaves, applies_to_retained:
# reinsurance_loans.yaml): the treaty leaves every loan column as
# it is, and as no loan is shared with the reinsurer the coinsurance cedes 40% of the gross death
# benefits and surrenders, and 40% of the PV at 5% (the discount rate) of the gross flows it cedes
# as its reserve: benefits less the premiums net of the allowances (50% in policy year 1, 8% after).
LINES["wl_loans_re_pv"] = dict(LINES["wl_loans"], reserve="pv_cash_flows", treaties=f"{td}/reinsurance_loans.yaml",
                               coins=("coins_40", 0.4, lambda py: 0.5 if py == 1 else 0.08))

tmp = mkdtemp()
# The lapse at the horizon: wl_loans and ul_loans over 10 years (every loan policy has gone by 50),
# without lapse_at_horizon and with it (horizon_of: the line without it, whose last month's
# decrements and values at the month-end it reads).
for name in ("wl_loans", "ul_loans"):
    open(f"{tmp}/{name}_horizon.yaml", "w").write(f"extends: {td}/{LINES[name]['basis']}\nlapse_at_horizon: true\n")
    LINES[f"{name}_10"] = dict(LINES[name], years=10)
    LINES[f"{name}_horizon"] = dict(LINES[name], basis_path=f"{tmp}/{name}_horizon.yaml", horizon_of=f"{name}_10", years=10)
DEFAULT_SCENARIOS = ("interest_scenarios.yaml", 1)
for years, scen in sorted({(l.get("years", 50), l.get("scenarios", DEFAULT_SCENARIOS)) for l in LINES.values()}):
    run = f"{years}" if scen == DEFAULT_SCENARIOS else f"{years}_s{scen[1]}"
    with open(f"{tmp}/projection_{run}.yaml", "w") as f:
        f.write(f"valuation_date: 2026-01-31\nhorizon_years: {years}\ntime_step: monthly\ncash_flow_timing: 0.5\n"
                f"scenarios: {{interest: {td}/{scen[0]}, run: {scen[1]}}}\nlines_of_business:\n")
        for name, l in LINES.items():
            if l.get("years", 50) == years and l.get("scenarios", DEFAULT_SCENARIOS) == scen:
                l["out"] = f"{tmp}/out_{run}"
                f.write(f"  - {{name: {name}, product: {l['product']}, inforce: {td}/{l['inforce']}, inforce_layout: {td}/inforce/{l['layout']}, "
                        f"assumptions: {l.get('basis_path', td + '/' + l['basis'])}" + ", reserve_method: " + ("account_value" if l["av"] else l.get("reserve", "cash_value")) +
                        (f", reinsurance: {l['treaties']}" if "treaties" in l else "") + "}\n")
    subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection_{run}.yaml",
                    "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml", "-financials", "none", "-detail", "all", "-out", f"{tmp}/out_{run}"]),
                   cwd=root, check=True, capture_output=True)

worst = {}; checks = 0
def comp(what, want, got, scale=1.0):
    global checks
    d = abs(want - got) / max(1.0, abs(scale))
    worst[what] = max(worst.get(what, 0.0), d); checks += 1

for name, l in LINES.items():
    if l.get("reference"):
        continue
    out = f"{l['out']}/{name}"
    recs = {r["id"]: r for r in rows(f"{td}/{l['inforce']}")}
    summ = {r["id"]: r for r in rows(f"{out}/policy_summary.csv")}
    tot = dict(new=[0.0] * N, netting=[0.0] * N, write_off=[0.0] * N, bal=[0.0] * N, scale=[0.0] * N, pv_new=0.0, pv_net=0.0, pv_write_off=0.0, open=0.0)
    overloaned = []
    disc = 0.05  # the bases' discount rate (liability_assumptions_ul.yaml and _wl.yaml)
    for pid, rec in recs.items():
        d = rows(f"{out}/{pid}_cashflows.csv")
        n = len(d)
        off = rows(f"{tmp}/out_10/{l['horizon_of']}/{pid}_cashflows.csv") if l.get("horizon_of") else None
        off_rpu = 0.0  # no reduced paid-up policies (SPEC_V2)
        if l.get("same_av_as"):  # participating: the account value per policy is the line's without loans
            ref = rows(f"{tmp}/out_50/{l['same_av_as']}/{pid}_cashflows.csv")
            for r, g in zip(d, ref):
                if float(r["inforce_bom"]) > 0:
                    comp("participating: account value as without loans", float(g["account_value_bom"]) / float(g["inforce_bom"]),
                         float(r["account_value_bom"]) / float(r["inforce_bom"]), float(g["account_value_bom"]) / float(g["inforce_bom"]))
        fixed = float(rec["loan_rate"]) if rec.get("loan_rate") else None
        bal = float(rec.get("loan_balance") or 0); coll = bal
        tot["open"] += bal * float(rec["policy_count"])
        cv0 = float(summ[pid]["opening_cash_value_total"]) / float(rec["policy_count"])
        # A lapse in a premium month is paid from the cash value just after the premium: on the SNFL
        # minimum (whole life), the value before it plus the adjusted premium's installment.
        per_year = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}.get(rec["premium_mode"], 1)
        inst = float(summ[pid]["adjusted_premium"] or 0) / per_year if l["product"] == "whole_life" else 0.0
        for t in range(n):
            r = d[t]
            lives = float(r["inforce_bom"])
            if lives <= 0:
                break
            py = int(r["policy_year"])
            ch = fixed if fixed is not None else l["rate"](t, py)
            cv1 = float(r["cash_value_per_policy_eom"])
            avail = float(r["cash_value_per_policy_at_timing"]) if l["av"] else (1 - TAU) * cv0 + TAU * cv1  # account value products: the cash value at τ
            c_lapse = avail  # what a cash lapse is paid: from after the premium in a premium month
            if not l["av"] and r["premium_due"] == "Y" and inst and cv0 > 0:
                c_lapse = (1 - TAU) * (cv0 + inst) + TAU * cv1
            step = 0.0 if l["av"] else TAU  # when in the month the loan step is: universal life's at the monthiversary
            accrued = bal * (1 + ch) ** (step / 12)
            # (to 1e-9: the cash value is read at 10 decimals, and a zero-net-cost loan whose account value is all
            # collateral ties: its balance and cash value grow at the same rate)
            deaths, lapses = float(r["deaths"]), float(r["lapses"])
            horizon = off is not None and t + 1 == n
            if horizon:  # the month's own lapses: the line's without the lapse at the horizon
                lapses = float(off[t]["lapses"])
            # the value the overloan test reads: the cash value, or on universal life the account value at τ (the cash
            # value plus the surrender charge per policy surrendering; as given in a month with none)
            gross = c_lapse
            if l["av"]:
                gross = avail + float(r["surrender_charges"]) / lapses if lapses > 0 else None
                if gross is not None:  # back from τ to the monthiversary: the collateral at its rate, the rest at the declared rate
                    c_in = coll if l["cred"] is not None else 0.0
                    gross = (gross - c_in * (1 + l["cred"](py)) ** (TAU / 12) if c_in else gross) / (1 + float(r["credited_rate"])) ** (TAU / 12) + c_in
            over = gross is not None and accrued > 0 and accrued >= gross * (1 - 1e-9)
            if gross is None:
                over = float(r["overloan_lapses"]) > 0
            matured = float(r.get("matured_policies") or 0)
            new = 0.0 if over or matured > 0 else max(min(l["util"](rec["plan_code"], py) / 12 * avail, 0.9 * avail - accrued), 0.0)  # none in a maturity month
            if l["basis_av"]:
                new = float(r["new_loans"]) / lives  # available value not in the outputs: taken as given
            at = accrued + new
            exit_bal = at * (1 + ch) ** ((TAU - step) / 12)
            end = at * (1 + ch) ** ((1 - step) / 12)
            elect = 0.0  # no reduced paid-up elections (SPEC_V2)
            stay = float(d[t + 1]["inforce_bom"]) if t + 1 < n else lives - deaths - lapses - float(r["expiries"])
            if horizon:
                stay = lives - deaths - lapses - float(off[t]["expiries"])
            # each policy leaving settles the balance at τ at most against what it is paid: a death the death
            # benefit, a cash lapse its cash value at τ, a maturing endowment its maturity benefit; the rest
            # (expiries) in full. (No line has an accelerated CI rider, whose claimants settle at most their
            # claim, the rest carried on the residual group's balance: not checked here.)
            cash_lapses = lapses - elect
            leaving = lives - stay - elect
            sb = float(r.get("survival_benefits") or 0)
            maturity = (float(r["maturities"]) - sb) / matured if matured > 0 else 0.0
            netting = (deaths * min(exit_bal, float(r["death_benefit_per_policy"])) + cash_lapses * min(exit_bal, c_lapse) + matured * min(exit_bal, maturity)
                       + (leaving - deaths - cash_lapses - matured) * exit_bal)
            write_off = leaving * exit_bal - netting
            interest = lives * (accrued - bal) + (stay + elect) * (end - at) + leaving * (exit_bal - at)
            conv = elect * end
            # a survival benefit repays the balance of the policies staying, at the month-end, up to the benefit
            if sb > 0 and stay > 0:
                repaid = min(end, sb / stay)
                netting += stay * repaid
                end -= repaid
            want = dict(new_loans=lives * new, loan_netting=netting, loan_write_off=write_off, loan_paid_up_conversion=conv,
                        loan_interest_accrued=interest,
                        loan_balance_eom=stay * end if stay > 0 else 0.0, loan_balance_bom=lives * bal,
                        overloan_lapses=lapses if over else 0.0)
            if l["av"] and l["cred"] is None:  # participating: no collateral account
                want["collateral_value_eom"] = 0.0
            elif l["av"]:
                cr = l["cred"](py)
                # the sweep at the loan step brings the collateral up to the balance then, with the new loan, as
                # far as the earning accounts (the account value then less the collateral) hold it; none when
                # overloaned
                ctau = coll * (1 + cr) ** (step / 12)
                sweep = 0.0 if over else max(accrued - ctau, 0.0)
                if gross is not None:
                    sweep = min(sweep, max(gross - ctau - new, 0.0))
                coll = (ctau + new + sweep) * (1 + cr) ** ((1 - step) / 12)
                want["collateral_value_eom"] = stay * coll if stay > 0 else 0.0
            else:
                want["collateral_value_eom"] = want["loan_balance_eom"]
            h_net = h_off = 0.0
            if horizon:
                # The lapse at the horizon: the policies in force at the end of the last month lapse
                # then, paid their account value (universal life, gross) or cash value at the
                # month-end; the balance then is netted against it, at most that, the rest written
                # off, and nothing is left.
                pay = float(off[t]["account_value_eom"]) if l["av"] else float(off[t]["cash_value_inforce_eom"])
                cover = pay if l["av"] else stay * cv1  # the original policies holding the balance
                balance = want["loan_balance_eom"]
                h_net = min(balance, max(cover, 0.0))
                h_off = balance - h_net
                want["loan_netting"] += h_net
                want["loan_write_off"] += h_off
                want["loan_balance_eom"] = want["collateral_value_eom"] = 0.0
                comp("horizon: lapses", lapses + stay + off_rpu, float(r["lapses"]), lapses + stay + off_rpu)
                comp("horizon: surrenders", float(off[t]["surrenders"]) + pay, float(r["surrenders"]), pay + 1)
            # (the in-force is read at 10 decimals, so a line down to a thousandth of a policy is known to
            # 1e-7 of it: the scale has one policy's value too)
            for k, v in want.items():
                comp(k, v, float(r[k]), max(abs(v), max(lives, 1) * avail * 1e-3))
            if over:
                overloaned.append((pid, t + 1))
                comp("overloan: nobody left", 0.0, stay)
            # net_cash_flow = the gross cash flow, less new loans, plus the netting
            gross = float(r["premiums"]) - float(r["death_benefits"]) - float(r["expenses"]) - float(r["surrenders"]) - float(r["annuity_payments"])
            comp("net cash flow", gross - float(r["commissions"]) - want["new_loans"] + want["loan_netting"], float(r["net_cash_flow"]), abs(gross) + 1 + avail * 1e-3)
            v = (1 + disc) ** (-(t + TAU) / 12)
            tot["new"][t] += want["new_loans"]; tot["netting"][t] += want["loan_netting"]; tot["bal"][t] += want["loan_balance_eom"]
            tot["write_off"][t] += want["loan_write_off"]
            tot["scale"][t] += max(lives, 1) * avail * 1e-3  # the policy checks' scale, summed: the line's totals
            tot["pv_new"] += want["new_loans"] * v; tot["pv_net"] += want["loan_netting"] * v; tot["pv_write_off"] += want["loan_write_off"] * v
            # the lapse at the horizon's netting and write-off are at the month-end
            tot["pv_net"] += h_net * ((1 + disc) ** (-(t + 1) / 12) - v); tot["pv_write_off"] += h_off * ((1 + disc) ** (-(t + 1) / 12) - v)
            bal = end if stay > 0 else 0.0
            cv0 = cv1
        if l.get("coins"):  # the coinsurance, gross of the loan
            name_c, share, allow = l["coins"]
            pv = 0.0  # at the end of month t: the gross flows ceded from month t+1 on
            vm = (1 + disc) ** (-1 / 12)
            for t in range(n - 1, -1, -1):
                r = d[t]
                g = lambda k: float(r[k])
                comp("coinsurance: ceded reserve", share * pv, g(f"{name_c}_ceded_reserve_eom"), share * pv + 1)
                for k in ("death_benefits", "surrenders"):
                    comp(f"coinsurance: ceded {k}", share * g(k), g(f"{name_c}_ceded_{k}"), share * g(k) + 1)
                outgo = g("death_benefits") + g("surrenders") - (1 - allow(int(r["policy_year"]))) * g("premiums")
                pv = outgo * vm ** TAU + vm * pv
    agg = [r for r in rows(f"{out}/aggregate_cashflows.csv") if r["group"] == "ALL"]
    for t, r in enumerate(agg):
        # each total to the policy checks' scale summed over the policies (a month whose totals are
        # small, late in the projection, is known to that)
        for k, col in (("new", "new_loans"), ("netting", "loan_netting"), ("write_off", "loan_write_off"), ("bal", "loan_balance_eom")):
            comp("aggregate", tot[k][t], float(r[col]), max(tot[k][t] + 1, tot["scale"][t]))
    s = [r for r in rows(f"{out}/aggregate_summary.csv") if r["group"] == "ALL"][0]
    comp("summary", tot["pv_new"], float(s["pv_new_loans"]), tot["pv_new"])
    comp("summary", tot["pv_net"], float(s["pv_loan_netting"]), tot["pv_net"])
    comp("summary", tot["pv_write_off"], float(s["pv_loan_write_off"]), max(tot["pv_write_off"], tot["pv_net"]))
    comp("summary", tot["open"], float(s["opening_loan_balance"]), tot["open"])
    print(f"{name:13} opening balance {tot['open']:12.2f}  PV new loans {tot['pv_new']:12.2f}  PV netting {tot['pv_net']:12.2f}  "
          f"PV write-off {tot['pv_write_off']:12.2f}  "
          f"overloan lapses in {', '.join(f'{p} month {m}' for p, m in overloaned) or 'none'}")
    if not overloaned and l.get("years", 50) == 50:
        print(f"  FAIL: {name} has no overloan case to check")

print(f"{checks} values checked; worst relative differences:")
bad = False
for k, v in sorted(worst.items()):
    ok = v < 1e-6
    bad = bad or not ok
    print(f"  {k:26} {v:.2e}  {'ok' if ok else 'FAIL'}")
print("FAIL" if bad else "PASS")
sys.exit(1 if bad else 0)
