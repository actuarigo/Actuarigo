"""Independent check of fixed deferred annuities (FDA).

Runs the Go engine on the FDA test fixtures and recomputes every contract
month by month from the raw tables and the engine's method, with no code shared with the engine:
mortality (2012 IAM Period x Scale G2, generational), surrenders, annuitizations,
the crediting rate, the account value rollforward, partial withdrawals, the
surrender value (surrender charge on the AV above the free withdrawal, MVA,
minimum cash value floor), the opening cash value (that surrender value at the
valuation date), expenses and commissions, the net cash flow (annuitizations'
account value paid out as annuitization benefits), and the PVs.

Seven projection cases, each on pv_cash_flows, account_value and cash_value
reserves (opening and every month-end). PV reserves are direct prospective
sums from this raw-input projection, without a zero floor. The two short
24-month timing endpoint cases also check negative reserves and premium
loads/bonuses.

Original five projection cases:
  spda    testdata/liability_assumptions_fda.yaml, single premium, as shipped
  fpda    testdata/liability_assumptions_fda_flex.yaml, flexible premium, as shipped
  stress  the single premium basis with a 5-year guarantee and a renewing
          MVA over it (the crediting rate declared for the guarantee period
          against the 5-year rate plus a spread, the spread on the market rate
          only), dynamic lapse, annuitization, a policy fee, a 5% free
          withdrawal, the rising rate scenario (2 of interest_scenarios_3),
          in-force credited rates, and a contract issued on the valuation date
  spda_horizon  spda with lapse_at_horizon: true: every contract still in
          force at the end of the last month lapses then, paid its account
          value at the month-end gross (no surrender charge, MVA or minimum
          cash value floor), discounted a full month, with nothing in force
          or held after it

  minimum  spda credited at 1% with a minimum cash value of 87.5% at 3%, which
          overtakes the account value, annuitization at 1%, and a contract
          whose account value is 0 at the valuation date: every exit (death,
          annuitization, surrender, the account value exhausted) pays at least
          the minimum, the top-up in mcv_top_up (SPEC_41)

Partial withdrawals take at most the cash value at the start of the month.

Not covered: crediting method earned (needs a financials run; on an asset pool
check/independent_earned_crediting.py checks it), lapse skew,
and the account value running out
while contracts are still in force (the fixtures never do).

Assumes the fixture bases as written below. Usage, from the repo root:
python3 check/independent_fda.py ."""
import csv, sys, os, subprocess, math, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import one_sex  # noqa: E402
from _lib.paid import effective_issue  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
START = dt.date(2026, 2, 1)
N = 600

from _lib import fda_raw as raw
raw.configure(root)
spda_basis = raw.spda_basis
fpda_basis = raw.fpda_basis
stress_basis = raw.stress_basis
project = raw.project
reserve_values = raw.reserve_values
clear_gone = raw.clear_gone

def run_method(name, basis_src, mps, layout, b, tmp, horizon=False, method="pv_cash_flows", require_negative=False):
    d = f"{tmp}/{name}_{method}"; os.makedirs(d)
    open(f"{d}/basis.yaml", "w").write(basis_src.replace("../tables/", f"{root}/tables/")
                                       .replace("interest_scenarios: interest_scenarios", f"interest_scenarios: {td}/interest_scenarios"))
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\ncash_flow_timing: {b['tau']}\nhorizon_years: {N // 12}\ntime_step: monthly\nlines_of_business:\n"
        f"  - {{name: fda, product: fda, inforce: {mps}, inforce_layout: {layout}, assumptions: {d}/basis.yaml}}\n")
    open(f"{d}/reserves.yaml", "w").write(f"method: {method}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                        "-reserves", f"{d}/reserves.yaml", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{name}: the engine failed:\n{p.stderr}")
    worst, n = {}, 0
    negative = False
    paid_total = [0.0]
    summary = {r["id"]: r for r in csv.DictReader(open(f"{d}/out/fda/policy_summary.csv"))}
    points = list(csv.DictReader(open(mps)))
    if not points or not summary:
        raise AssertionError(f"{name}/{method}: empty fixture or engine summary")
    for mp in points:
        D, rows, s = project(b, mp, horizon)
        opening_reserve, reserves = reserve_values(method, b, mp, rows, s)
        s["opening_reserve"] = opening_reserve
        for r, reserve in zip(rows, reserves):
            r["reserve_eom"] = reserve
        clear_gone(rows)
        if horizon:
            paid_total[0] += rows[-1]["surrenders"]
        negative |= opening_reserve < -1 or any(x < -1 for x in reserves)
        got = list(csv.DictReader(open(f"{d}/out/fda/{mp['id']}_cashflows.csv")))
        assert len(got) == N and int(summary[mp["id"]]["duration_months_at_start"]) == D
        # detail files have 10 decimals, the summary 6
        checks = [(k, r[k], float(g[k]), 1e-9) for r, g in zip(rows, got) for k in r if not k.startswith("_")]
        checks += [(k, s[k], float(summary[mp["id"]][k]), 1e-6) for k in s]
        for k, want, have, tol in checks:
            if not math.isfinite(want) or not math.isfinite(have):
                raise AssertionError(f"{name}/{method}: {mp['id']} {k}: nonfinite want={want}, got={have}")
            diff = abs(want - have) / max(1.0, abs(want))
            if diff > worst.get(k, (0,))[0]:
                worst[k] = (diff, mp["id"], want, have, tol)
            n += 1
    if require_negative and method == "pv_cash_flows" and not negative:
        raise AssertionError("negative-reserve fixture lost its negative values")
    bad = {k: w for k, w in worst.items() if w[0] > w[4]}
    reserve_diff = max(worst.get(k, (0,))[0] for k in ("opening_reserve", "reserve_eom"))
    print(f"{name}/{method}: {n} values compared, worst relative difference {max(w[0] for w in worst.values()):.2e}; reserve {reserve_diff:.2e}"
          + (f"; last month's surrenders {paid_total[0]:.2f}" if horizon else ""))
    for k, (diff, pid, want, have, _) in sorted(bad.items()):
        print(f"  DIFF {k}: {pid} want {want!r} got {have!r} ({diff:.2e})")
    return not bad

# Each existing projection case also checks all three reserve methods.
def run(*args, **kwargs):
    return all([run_method(*args, **kwargs, method=method)
                for method in ("pv_cash_flows", "account_value", "cash_value")])

tmp = mkdtemp()
spda_src = open(f"{td}/liability_assumptions_fda.yaml").read()
layout = f"{td}/inforce/actuarigo_fda.yaml"
ok = run("spda", spda_src, f"{td}/modelpoints_fda.csv", layout, spda_basis(), tmp)
ok &= run("spda_horizon", spda_src + "\nlapse_at_horizon: true\n", f"{td}/modelpoints_fda.csv", layout, spda_basis(), tmp, horizon=True)
ok &= run("fpda", open(f"{td}/liability_assumptions_fda_flex.yaml").read(), f"{td}/modelpoints_fda_flex.csv", layout, fpda_basis(), tmp)

# stress: the single premium basis with every optional feature on
src = spda_src
for old, new in [
        ("interest_scenarios: interest_scenarios.yaml", "interest_scenarios: interest_scenarios_3.yaml"),
        ("  scenario: 1\n", "  scenario: 2\n"),
        ("    guarantee_months: 12 ", "    guarantee_months: 60 "),
        ("    free_withdrawal: 0.10\n", "    free_withdrawal: 0.05\n"),
        ("    policy_fee: 0.00\n", "    policy_fee: 30.00\n    annuitization_rate: 0.01\n"
                                 "    market_value_adjustment:\n      period_months: 60\n      renews: true\n"
                                 "      market_rate: {tenor: 5y, scalar: 1.0, spread: 0.005}\n      floor: -0.10\n      cap: 0.10\n"),
        ("\nlapse:\n", "\nlapse:\n  dynamic:\n    market_rate: {tenor: 5y}\n    sensitivity: 10\n    floor: 0.5\n    cap: 3.0\n")]:
    assert src.count(old) == 1, old
    src = src.replace(old, new)
d = f"{tmp}/stress_inputs"; os.makedirs(d)
rows = list(csv.DictReader(open(f"{td}/modelpoints_fda.csv")))
for r, cr in zip(rows, ["0.0475", "0.03", "", ""]):
    r["credited_rate"] = cr
# issued on the valuation date: duration 0, so its premium is paid in month 0
rows.append(dict(rows[0], id="SP7_M65_NEW", issue_age="65", issue_date=str(VAL), account_value="0", minimum_cash_value="",
                 credited_rate=""))
with open(f"{d}/modelpoints.csv", "w", newline="") as f:
    wr = csv.DictWriter(f, fieldnames=list(rows[0]))
    wr.writeheader(); wr.writerows(rows)
lay = open(layout).read()
assert lay.count("  cohort:") == 1
open(f"{d}/layout.yaml", "w").write(lay.replace("  cohort:", "  credited_rate:      {column: credited_rate}\n  cohort:"))
ok &= run("stress", src, f"{d}/modelpoints.csv", f"{d}/layout.yaml", stress_basis(), tmp)

# minimum: credited at 1% against a minimum cash value of 87.5% at 3%, which overtakes the account value
# within the projection, with annuitization and a contract whose account value is 0 at the valuation date
src = spda_src
for old, new in [
        ("    stub:    {rate: 0.0425}", "    stub:    {rate: 0.0100}"),
        ("    issue:   {rate: 0.0450}", "    issue:   {rate: 0.0100}"),
        ("    renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}", "    renewal: {rate: 0.0100}"),
        ("    policy_fee: 0.00\n", "    policy_fee: 0.00\n    annuitization_rate: 0.01\n"),
        ("      rate: 0.01\n      annual_fee: 0.00", "      rate: 0.03\n      annual_fee: 0.00")]:
    assert src.count(old) == 1, old
    src = src.replace(old, new)
d = f"{tmp}/minimum_inputs"; os.makedirs(d)
rows = list(csv.DictReader(open(f"{td}/modelpoints_fda.csv")))
rows.append(dict(rows[0], id="SP7_ZERO_AV", account_value="0", minimum_cash_value=""))
with open(f"{d}/modelpoints.csv", "w", newline="") as f:
    wr = csv.DictWriter(f, fieldnames=list(rows[0]))
    wr.writeheader(); wr.writerows(rows)
mb = spda_basis()
mb.update(stub=("rate", 0.01), issue=("rate", 0.01), renewal=("rate", 0.01), ann=0.01, mcv=(0.875, 0.03, 0.0))
ok &= run("minimum", src, f"{d}/modelpoints.csv", layout, mb, tmp)

# Short-horizon flexible premiums expose negative prospective reserves: future
# premiums are included while benefits after the horizon are deliberately absent.
# Both timing endpoints also change the raw AV rollforward, not just discounting.
raw.N = 24
N = 24
flex_src = open(f"{td}/liability_assumptions_fda_flex.yaml").read()
for tau in (0.0, 1.0):
    b = fpda_basis()
    b.update(tau=tau, load=[0.03, 0.01], bonus=[0.06, 0.02])
    src = flex_src + ("\npremium:\n"
                      "  front_end_load_by_policy_year: [0.03, 0.01]\n"
                      "  bonus_by_policy_year: [0.06, 0.02]\n")
    ok &= run(f"timing_{tau}", src, f"{td}/modelpoints_fda_flex.csv", layout, b, tmp,
              require_negative=True)
print("all agree" if ok else "DIFFERENCES FOUND")
sys.exit(0 if ok else 1)
