"""Independent check of the FIA and IUL renewal solve (SPEC_C1b).

Recomputes, with no code shared with the engine:

  benchmarks  the closed-form table of SPEC_C1b (sigma 17%, risk-free 3.75%,
              dividend yield 0, budget 3.50%, floor 0, a 1-year point to
              point term unless stated): Black-Scholes calls, the credit as
              a call spread, the solved part by bisection, the guarantee
  engine      the CLI on testdata/fia_renewal.yaml (the FIA fixture with its
              cap, participation and spread strategies' rates solved at each
              renewal) over testdata/modelpoints_fia.csv on interest rate
              scenario 2 (every tenor 5% from month 0, 7% from month 12):
              every solved_rate_<s> written in NINE_M65's detail, recomputed
              from the fixture's parameters (written out below), the scenario
              rates and the policy year; 0 in months no term starts

Tolerance 1e-6 on every rate. Usage, from the repo root:
python3 check/independent_renewal.py ."""
import csv, math, os, subprocess, sys, tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
fails = []


def N(x):
    return 0.5 * math.erfc(-x / math.sqrt(2))


def call(k, years, rf, q, sigma):
    """A European call on the index (1 at the term's start) struck at k,
    paid at the term's end; rf and q annual effective."""
    r, d = math.log(1 + rf), math.log(1 + q)
    if k <= 0:
        return math.exp(-d * years) - k * math.exp(-r * years)
    sd = sigma * math.sqrt(years)
    d1 = (math.log(1 / k) + (r - d) * years + sd * sd / 2) / sd
    return math.exp(-d * years) * N(d1) - k * math.exp(-r * years) * N(d1 - sd)


def cost(par, cap, spread, years=1, rf=0.0375, q=0.0, sigma=0.17, floor=0.0):
    """min(cap, max(floor, par x r - spread)) - floor as a call spread; cap
    None is no cap."""
    if par <= 0:
        return 0.0
    c = call(1 + (spread + floor) / par, years, rf, q, sigma)
    if cap is not None:
        c -= call(1 + (spread + cap) / par, years, rf, q, sigma)
    return par * c


def solve(f, budget, lo, hi, rising=True):
    """Bisection for f(x) = budget on [lo, hi]."""
    for _ in range(200):
        mid = (lo + hi) / 2
        if (f(mid) < budget) == rising:
            lo = mid
        else:
            hi = mid
    return (lo + hi) / 2


def solve_cap(budget, par=1.0, spread=0.0, guaranteed=0.0, limit=None, **kw):
    if cost(par, guaranteed, spread, **kw) >= budget:
        return guaranteed
    if limit is not None and cost(par, limit, spread, **kw) <= budget:
        return limit
    if cost(par, None, spread, **kw) <= budget:
        return None
    return solve(lambda c: cost(par, c, spread, **kw), budget, guaranteed, 50)


def solve_par(budget, cap=None, spread=0.0, guaranteed=0.0, limit=None, **kw):
    if cost(guaranteed, cap, spread, **kw) >= budget:
        return guaranteed
    if limit is not None and cost(limit, cap, spread, **kw) <= budget:
        return limit
    return solve(lambda p: cost(p, cap, spread, **kw), budget, guaranteed, 50)


def solve_spread(budget, par=1.0, cap=None, guaranteed=1.0, limit=0.0, **kw):
    if guaranteed <= limit or cost(par, cap, guaranteed, **kw) >= budget:
        return guaranteed
    if cost(par, cap, limit, **kw) <= budget:
        return limit
    return solve(lambda s: cost(par, cap, s, **kw), budget, limit, guaranteed, rising=False)


def check(name, got, want, tol=1e-6):
    if got is None or abs(got - want) > tol:
        fails.append(f"{name}: {got}, want {want}")
    else:
        print(f"{name}: {got:.8f} (want {want:.8f})")


# The SPEC_C1b benchmark table.
check("cap, participation 100%", solve_cap(0.035), 0.07840269)
check("cap, participation 100%, dividend yield 1.5%", solve_cap(0.035, q=0.015), 0.08639784)
check("cap, participation 80%", solve_cap(0.035, par=0.8), 0.08340133)
check("participation, cap 12%", solve_par(0.035, cap=0.12), 0.47630203)
check("participation, no cap", solve_par(0.035), 0.40633283)
check("spread, participation 100%, no cap", solve_spread(0.035), 0.12962101)
check("cap, 2-year term, budget 5.00%", solve_cap(0.05, years=2), 0.11083325)
check("cap, budget 0.20%, unguaranteed", solve_cap(0.002), 0.00378700)
check("cap, budget 0.20%, guaranteed 1%", solve_cap(0.002, guaranteed=0.01), 0.01)
if cost(1, 0.01, 0) <= 0.002:
    fails.append("guaranteed 1%: the cost should exceed the budget")


# The engine on the fixture, scenario 2.
def rate(t):
    """Scenario 2's rate at projection time t, every tenor: 5% then 7% from
    month 12 (testdata/interest_scenarios_3.csv)."""
    return 0.05 if t < 12 else 0.07


# The fixture's renewals (testdata/fia_renewal.yaml), by strategy: the
# solved rate of a term starting at time t in policy year py.
expected = {
    "SP500_CAP": lambda t, py: solve_cap(max(0, rate(t) - 0.01), guaranteed=0.01, limit=0.25, rf=rate(t)),
    "SP500_PAR": lambda t, py: solve_par(0.030, cap=0.15, guaranteed=0.10, rf=rate(t)),
    "SP500_SPREAD": lambda t, py: solve_spread(max(0, rate(t) - 0.015), guaranteed=0.20, rf=0.04),
}

td = MODEL
with tempfile.TemporaryDirectory() as tmp:
    proj = f"{tmp}/projection.yaml"
    with open(proj, "w") as f:
        f.write(f"valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\n"
                f"scenarios: {{interest: {td}/interest_scenarios_3.yaml, index: {td}/index_scenarios.yaml, run: 1}}\nlines_of_business:\n"
                f"  - name: fia\n    product: fia\n    inforce: {td}/modelpoints_fia.csv\n"
                f"    inforce_layout: {td}/inforce/actuarigo_fia.yaml\n    assumptions: {td}/fia_renewal.yaml\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-nonforfeiture", "none",
                        "-financials", "none", "-scenarios", "2", "-detail", "NINE_M65", "-out", f"{tmp}/out"]),
                       cwd=root, capture_output=True, text=True)
    if p.returncode:
        print(p.stdout, p.stderr)
        sys.exit("FAIL: the CLI run failed")
    rows = list(csv.DictReader(open(f"{tmp}/out/scenario_2/fia/NINE_M65_cashflows.csv")))
# NINE_M65 was issued 2022-02-01: 48 months before the projection start,
# so a term starts in month 1 and every 12 months after.
for s, f in expected.items():
    n, worst = 0, 0.0
    for row in rows:
        m, py = int(row["month"]), int(row["policy_year"])
        got = float(row[f"solved_rate_{s}"])
        want = f(m - 1, py) if (m - 1) % 12 == 0 else 0.0
        want = 0.0 if want is None else want
        worst = max(worst, abs(got - want))
        if abs(got - want) > 1e-6:
            fails.append(f"{s} month {m}: written {got}, recomputed {want}")
            break
        n += want != 0
    print(f"{s}: {n} solved terms, worst difference {worst:.2e}")

if fails:
    for x in fails:
        print("FAIL", x)
    sys.exit(1)
print("OK")
