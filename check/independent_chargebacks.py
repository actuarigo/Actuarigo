"""Independent check of commission chargebacks (projection/expenses.go).

Runs the Go engine on the chargeback test fixtures and recomputes every
policy's chargeback, month by month, from the engine's method, with no code shared with the engine. From
each policy's detail file it takes only what the chargeback does not set: the
policy year, the policies in force, the deaths and lapses, and the upfront
and trail commissions paid in the month. Everything chargeback-related is
rebuilt: the base commission paid per policy before the projection start
(the record's commission_paid, else the premiums paid since issue, those of
every policy month begun by the valuation date (_lib/paid.py), times the
basis' commission rates: % of premium for the FDA and term lines, split at
the target premium for UL, on the premiums the
premium module pays: those due times their persistency; split at the target, each
payer's premium due is split and the commission scaled by the persistency), the running base per policy in force (each
month's base commission, upfront or all, divided by the policies in force),
the death and lapse rates by policy year (0 after each vector's last entry),
and the chargeback, exits × rate × base (in the months with under 1/10,000
of a policy left, the detail's 10 decimals cannot rebuild a commission per
policy, so the engine's base is taken there and the chargeback on it
checked). It then checks the line totals:
aggregate_cashflows.csv's commission_chargebacks (the sum of the policies')
and commissions_net (commissions less chargebacks), aggregate_summary.csv's
pv_commission_chargebacks (at the mid-month discount factor) and
pv_commissions_net, and the statements' commission chargebacks line and its
place in pre-tax income.

Lines (testdata/, every rate made up): fda_cb (single premium FDAs, upfront
base; one record with commission_paid, one issued at the valuation date),
ul_cb (base all, commissions on premium split at the target), term_cb (base
and lapse vector by plan, no death chargebacks), and term_cb_before, term_cb
with lapse.on_due_date: before_premium: in a month whose premium falls due,
the month's commission was paid by the policies in force less the lapses,
which left before the premium, so the base per policy adds the commission
over those payers, and the lapses are charged back on the base before it.
And, in a run of their own over 2 years (the contracts still in their
chargeback periods), fda_cb_2 and fda_cb_horizon, the same with
lapse_at_horizon: true: in the last month the contracts in force at its
end lapse, paid their account value, and none of them is charged back.

Usage, from the repo root: python3 check/independent_chargebacks.py ."""
import csv, os, sys, subprocess, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.paid import paid_months  # noqa: E402
VAL = dt.date(2026, 1, 31)
from _lib.model import engine as engine_cmd, paths as model_paths, write_with_reserve_method  # noqa: E402
root, MODEL = model_paths()
td = MODEL

def rows(path):
    return list(csv.DictReader(open(path)))

def by_year(v, py):
    """A vector by policy year: the last entry repeats (commission rates)."""
    return v[min(py, len(v)) - 1] if v else 0.0

def until_end(v, py):
    """A chargeback vector: 0 after its last entry (no repeat)."""
    return v[py - 1] if 1 <= py <= len(v) else 0.0

def payments_per_year(mode):
    return {"single": 0, "annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}[mode]

def due(rec, m):
    """Whether a premium is due in policy month m (0 = the issue month)."""
    mode = rec["premium_mode"]
    if mode == "single":
        return m == 0
    if m >= int(rec["pay_years"]) * 12:
        return False
    return m % (12 // payments_per_year(mode)) == 0

# --- the bases (testdata/chargebacks_*.yaml and the files they extend) -----------
def fda_basis(plan):
    return dict(base="upfront", death=[1.0, 0.5], lapse=[1.0, 0.5, 0.25])

def ul_basis(plan):
    return dict(base="all", death=[1.0], lapse=[1.0, 0.8, 0.6, 0.4, 0.2])

def term_basis(plan):
    if plan == "T10":
        return dict(base="upfront", death=[], lapse=[1.0, 0.5])
    return dict(base="all", death=[], lapse=[1.0, 0.75, 0.5, 0.25])

def fda_paid(rec, dur, base):
    """5% of the single premium, upfront."""
    return 0.05 * float(rec["modal_premium"]) if dur > 0 else 0.0

def term_paid(rec, dur, base):
    up = 0.60 if rec["plan_code"] == "T10" else 0.80
    trail = [0.03, 0.03, 0.03, 0.03, 0.0]
    paid = 0.0
    for m in range(dur):
        py = m // 12 + 1
        if not due(rec, m) or (py > 1 and base == "upfront"):
            continue
        paid += float(rec["modal_premium"]) * (up if py == 1 else by_year(trail, py - 1))
    return paid

def ul_paid(rec, dur, base):
    """Premiums paid per policy year split at the target premium: each payer's
    premium (the premium due) split, the commission times the persistency."""
    up, xs = [0.85, 0.05, 0.05, 0.05, 0.05, 0.02], [0.03, 0.02]
    target = float(rec["target_premium"])
    # The premium module's premiums: the share paid by policy year (plan ULP).
    persistency = [1.0, 0.90, 0.85, 0.80] if rec["plan_code"] == "ULP" else [1.0]
    paid, year, in_year = 0.0, 0, 0.0
    for m in range(dur):
        py = m // 12 + 1
        if py != year:
            year, in_year = py, 0.0
        if not due(rec, m) or (py > 1 and base == "upfront"):
            continue
        p = float(rec["modal_premium"])
        within = min(p, max(target - in_year, 0.0))
        in_year += p
        paid += by_year(persistency, py) * (within * by_year(up, py) + (p - within) * by_year(xs, py))
    return paid

LINES = {
    "fda_cb":  dict(product="fda", inforce="modelpoints_fda_chargebacks.csv", layout="actuarigo_fda_chargebacks.yaml", basis="chargebacks_fda.yaml",
                    rates=fda_basis, paid=fda_paid, av=False),
    "ul_cb":   dict(product="ul", inforce="modelpoints_ul.csv", layout="actuarigo_ul.yaml", basis="chargebacks_ul.yaml",
                    rates=ul_basis, paid=ul_paid, av=True),
    "term_cb": dict(product="term", inforce="modelpoints_term.csv", layout="actuarigo_standard.yaml", basis="chargebacks_term.yaml",
                    rates=term_basis, paid=term_paid, av=False),
}

tmp = mkdtemp()
open(f"{tmp}/chargebacks_term_before.yaml", "w").write(
    f"format_version: 2\nextends: {td}/chargebacks_term.yaml\nlapse:\n  on_due_date: before_premium\n")
LINES["term_cb_before"] = dict(LINES["term_cb"], basis=f"{tmp}/chargebacks_term_before.yaml", before=True)
with open(f"{tmp}/projection.yaml", "w") as f:
    f.write("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n"
            f"scenarios: {{interest: {td}/interest_scenarios.yaml, run: 1}}\nlines_of_business:\n")  # the FDA and UL lines' rates
    for name, l in LINES.items():
        f.write(f"  - {{name: {name}, product: {l['product']}, inforce: {td}/{l['inforce']}, inforce_layout: {td}/inforce/{l['layout']}, "
                f"assumptions: {os.path.join(td, l['basis'])}" + (", reserve_method: account_value" if l["av"] else ", reserve_method: pv_cash_flows") + "}\n")
out = f"{tmp}/out"
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml", "-financials", f"{td}/financials.yaml", "-seriatim", "-detail", "all", "-out", out]), cwd=root, check=True, stdout=subprocess.DEVNULL)
# The lapse at the horizon: fda_cb over 2 years (its contracts still in their chargeback periods),
# without lapse_at_horizon (fda_cb_2) and with it (fda_cb_horizon), in a run of their own.
open(f"{tmp}/chargebacks_fda_horizon.yaml", "w").write(f"extends: {td}/chargebacks_fda.yaml\nlapse_at_horizon: true\n")
out2 = f"{tmp}/out2"
with open(f"{tmp}/projection2.yaml", "w") as f:
    f.write("valuation_date: 2026-01-31\nhorizon_years: 2\ntime_step: monthly\ncash_flow_timing: 0.5\n"
            f"scenarios: {{interest: {td}/interest_scenarios.yaml, run: 1}}\nlines_of_business:\n")
    for name, basis in (("fda_cb_2", f"{td}/chargebacks_fda.yaml"), ("fda_cb_horizon", f"{tmp}/chargebacks_fda_horizon.yaml")):
        l = LINES["fda_cb"]
        f.write(f"  - {{name: {name}, product: {l['product']}, inforce: {td}/{l['inforce']}, inforce_layout: {td}/inforce/{l['layout']}, assumptions: {basis}}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", write_with_reserve_method(f"{tmp}/projection2.yaml"), "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml", "-financials", "none", "-seriatim", "-detail", "all", "-out", out2]),
               cwd=root, check=True, stdout=subprocess.DEVNULL)
LINES["fda_cb_2"] = dict(LINES["fda_cb"], out=out2)
LINES["fda_cb_horizon"] = dict(LINES["fda_cb"], out=out2, horizon_of="fda_cb_2")

E = 5e-11  # the detail files' rounding (10 decimals)
E6 = 5e-7  # the aggregate files' and statements' rounding (6 decimals)
TINY = 1e-4  # policies in force below which the base per policy is not rebuilt
adopted = 0  # months with fewer
adopted_charged = 0  # of them, in a chargeback period
worst, where = {}, ""
def check(what, got, want, tol=1e-9, rounding=0.0):
    """got within tol relative to want (to 1), beyond rounding, a bound on the
    difference the outputs' rounding alone can make."""
    d = max(abs(got - want) - rounding, 0.0) / max(1.0, abs(want))
    worst[what] = max(worst.get(what, 0.0), d)
    if not d <= tol:
        print(f"FAIL {what} ({where}): {got} vs {want} (relative difference {d:.2e}, tolerance {tol:g})")
        sys.exit(1)

total_cb = None
for name, l in LINES.items():
    out = l.get("out", f"{tmp}/out")
    recs = {r["id"]: r for r in rows(f"{td}/{l['inforce']}")}
    summary = {r["id"]: r for r in rows(f"{out}/{name}/policy_summary.csv")}
    line_cb, line_pv, line_pv_comm, months = None, 0.0, 0.0, 0
    for pid, rec in recs.items():
        d = rows(f"{out}/{name}/{pid}_cashflows.csv")
        months = len(d)
        off = rows(f"{out}/{l['horizon_of']}/{pid}_cashflows.csv") if l.get("horizon_of") else None
        if line_cb is None:
            line_cb = [0.0] * months
        rates = l["rates"](rec["plan_code"])
        # the commission paid before the start: on the premiums of the policy months paid by the
        # valuation date, from the issue date (the month in progress too when it began by then)
        paid_m = paid_months(dt.date.fromisoformat(rec["issue_date"]), VAL)
        cp = rec.get("commission_paid", "")
        b = float(cp) if cp else l["paid"](rec, paid_m, rates["base"])
        pv = 0.0
        eb = 0.0  # bound on b's error from the detail's rounding to 10 decimals
        for t, r in enumerate(d):
            where = f"{name} {pid} month {t + 1}"
            py, n = int(r["policy_year"]), float(r["inforce_bom"])
            paid = float(r["commissions_upfront"]) + (float(r["commissions_trail"]) if rates["base"] == "all" else 0.0)
            # lapses before the premium: they did not pay the month's commission
            lapses = float(r["lapses"])
            if off and t + 1 == months:
                # The lapse at the horizon: the policies in force at the end of the last month lapse
                # then, paid their account value, and none is charged back: the month's own lapses
                # are the line's without it.
                lapses = float(off[t]["lapses"])
                end = float(off[t]["inforce_bom"]) - float(off[t]["deaths"]) - lapses - float(off[t]["annuitizations"])
                check("horizon lapses", float(r["lapses"]), lapses + end, 1e-9, 2 * E)
                check("horizon surrenders", float(r["surrenders"]), float(off[t]["surrenders"]) + float(off[t]["account_value_eom"]), 1e-9, 2 * E)
                check("horizon chargebacks as without it", float(r["commission_chargebacks"]), float(off[t]["commission_chargebacks"]), 0)
            left = lapses if l.get("before") and r["premium_due"] == "Y" else 0.0
            b_last, payers = b, n - left
            if n >= TINY:
                b += paid / payers
                eb += E * 2 / payers + paid * E / (payers * (payers - E))
                check("commission_base_per_policy", float(r["commission_base_per_policy"]), b, 1e-9, eb + E)
            else:
                # Under 1/10,000 of a policy the detail's 10 decimals cannot
                # rebuild a commission per policy: take the engine's base (the
                # chargeback on it is still checked, and is all but 0).
                b, eb = float(r["commission_base_per_policy"]), E
                adopted += 1
            rd, rl = until_end(rates["death"], py), until_end(rates["lapse"], py)
            if n < TINY and rd + rl > 0:
                adopted_charged += 1
            x = float(r["deaths"]) * rd + lapses * rl
            cb = x * b
            if left:
                cb = (float(r["deaths"]) * rd + (lapses - left) * rl) * b + left * rl * b_last
            check("chargeback rates", float(r["chargeback_rate_death"]) + 10 * float(r["chargeback_rate_lapse"]), rd + 10 * rl, 0)
            check("commission_chargebacks", float(r["commission_chargebacks"]), cb, 1e-9, x * eb + b * E * (rd + rl) + E)
            line_cb[t] += cb
            pv += cb * float(r["discount_factor_mid"])
            line_pv_comm += float(r["commissions"]) * float(r["discount_factor_mid"])
        check("policy pv_commission_chargebacks", float(summary[pid]["pv_commission_chargebacks"]), pv, 1e-9, E6 + 1e-9)
        line_pv += pv
    agg = [r for r in rows(f"{out}/{name}/aggregate_cashflows.csv") if r["group"] == "ALL"]
    for t, r in enumerate(agg):
        check("aggregate commission_chargebacks", float(r["commission_chargebacks"]), line_cb[t], 1e-9, E6 + 1e-9)
        check("aggregate commissions_net", float(r["commissions_net"]), float(r["commissions"]) - float(r["commission_chargebacks"]), 1e-9, 3 * E6)
    s = [r for r in rows(f"{out}/{name}/aggregate_summary.csv") if r["group"] == "ALL"][0]
    check("aggregate pv_commission_chargebacks", float(s["pv_commission_chargebacks"]), line_pv, 1e-9, E6 + 1e-8)
    check("aggregate pv_commissions_net", float(s["pv_commissions_net"]), line_pv_comm - line_pv, 1e-9, E6 + 1e-6)
    if "out" not in l:  # the statements are the first run's
        if total_cb is None:
            total_cb = [0.0] * months
        total_cb = [a + b for a, b in zip(total_cb, line_cb)]
    print(f"{name:8s} PV commissions {line_pv_comm:14.2f}  PV chargebacks {line_pv:12.2f}  months charged back {sum(1 for x in line_cb if x > 0)}")

# The statements: the chargebacks line, and pre-tax income the gross one plus it.
for r in rows(f"{tmp}/out/income_statement_monthly.csv"):
    if r["group"] != "ALL":
        continue
    t = int(r["month"]) - 1
    check("statement commission_chargebacks", float(r["commission_chargebacks"]), total_cb[t], 1e-9, E6 + 1e-9)
    gross = (float(r["premiums"]) + float(r["investment_income"]) - float(r["death_benefits"]) - float(r["surrenders"]) - float(r["expenses"])
             - float(r["commissions"]) - float(r["increase_in_reserves"]) - float(r["annuity_payments"]) - float(r["ceded_premiums"])
             - float(r["yrt_premiums"]) + float(r["ceded_death_benefits"]) + float(r["ceded_surrenders"]) + float(r["ceded_annuity_payments"])
             + float(r["allowances"]) + float(r["modco_adjustment"]))
    check("statement pretax_income", float(r["pretax_income"]), gross + float(r["commission_chargebacks"]), 1e-9, 20 * E6)

print(f"  (base per policy taken from the engine in {adopted} months with under {TINY:g} policies in force, "
      f"{adopted_charged} of them in a chargeback period)")
for k, v in worst.items():
    print(f"  {k:36s} {v:.2e}  ok")
print("all agree")
