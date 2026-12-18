"""Independent check of riders (projection/riders.go).

Runs the Go engine on the four rider test lines (testdata/riders_*.yaml and
modelpoints_riders_*.csv), and again on the same records with their riders
taken off, on the base bases. Then recomputes every rider flow month by
month from the rider rate tables (testdata/riders/) and the riders as this
script writes them, with no code shared with the engine:

  preneed  ADB (claim rate by attained age, made monthly at a constant
           force; premium per 1,000 by attained age; to age 70) and WP (a
           claim cost per 1,000 of the annual premium a year, paid monthly;
           premium 6% of the base premium, commission 10%; to age 65)
  term     a spouse term rider (the secondary life's own survival from the
           projection start, on the base's mortality for its sex and issue
           age: 2015 Preneed Basic select and ultimate, scalar 0.12 to issue
           age 39, 0.16 to 54, 0.20 after, 1% generational improvement from
           2015; premium per 1,000 level at the issue age; 20 years), an
           insured life term rider (the base's deaths x the amount; premium by
           attained age; 10 years) and an ADB (no premium expense)
  UL       an ADB (commission 5%, the UL's premium expense and premium tax)

and checks (to 1e-8, relative) that the rider run's premiums, death benefits, commissions,
premium expenses, premium tax and net cash flow are the base run's plus the
riders', and its rider columns. The base's in-force, deaths, faces and
premium due dates are read from the base run: an overlay rider never changes
them.

Then the preneed and term lines again (before), both runs with lapse.on_due_date:
before_premium (and lapses of 8%, 5%, 3% on preneed, which has none): in a month whose premium
falls due, the base's lapses leave before it, so the riders' premiums (with their commissions,
expenses and tax) and the WP claim cost are on the payers, the policies in force less those
lapses; the ADB and term riders' claims and in force are unchanged.

Then the accelerated CI line (whole life): from the rider run's own monthly
rates (qx_monthly, wx_monthly), the third decrement (survivors of deaths x
monthly incidence, before lapses), the claims (share x face), the
residual group (claimants joining, dying at the base's rate, paid (1 -
share) x the death benefit; none at a share of 1, whose claimants leave at the
claim, no face being left), the continuing premiums on the residual face
(CI_CONT) and the CI rider premiums (per 1,000 of the amount accelerated, by
attained age or, CI_FULL, level at the issue age), to 1e-6: those are
compounded from the rates as the detail files print them (10 decimals).

The CI line also runs with maturity_age: 65: each eligible original or
residual life counts as one maturity, the residual life receives only its
remaining face share, and both populations clear once after settlement.

Last, the accelerated CI line again over 10 years (horizon) with a cash value of a share of face by
policy year (CV_SHARES) and lapse_at_horizon: true (C1): at the end of the last month every policy
left, the residual group too, lapses (in its lapses), the residual group paid the cash value of
its residual face, (1 - share) x the cash value, the rest the cash value at the month-end, in its
surrenders beside the month's lapses' cash value at TAU (linear between the start and the end).

Usage, from the repo root: python3 check/independent_riders.py ."""
import csv, sys, os, subprocess, math, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import one_sex  # noqa: E402
from _lib.tables import decrement_rows
from _lib.paid import effective_issue  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
N = 600
PPY = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12, "single": 1}

def by_age(name):
    return {int(r[0]): float(r[1]) for r in decrement_rows(f"{td}/riders/{name}")[1:]}
def rate(table, age):
    return table[min(max(age, min(table)), max(table))]
monthly = lambda q: 1 - (1 - min(1.0, max(0.0, q))) ** (1 / 12)
ADB_Q, ADB_P, WP_C = by_age("adb_q.csv"), by_age("adb_prem_per_1000.csv"), by_age("wp_cost_per_1000.csv")
TERM_P, CI_I, CI_P = by_age("term_prem_per_1000.csv"), by_age("ci_incidence.csv"), by_age("ci_prem_per_1000.csv")

def select_ultimate(p):
    rows = list(csv.reader(open(p)))[1:]
    return ({int(r[0]): [float(v) for v in r[1:11]] for r in rows}, {int(r[0]) + 10: float(r[11]) for r in rows})
MORT = {"M": select_ultimate(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "male")),
        "F": select_ultimate(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "female"))}
def term_q(sex, x, py, year):
    sel, ult = MORT[sex]
    scalar = 0.12 if x <= 39 else 0.16 if x <= 54 else 0.20
    if x + py - 1 > max(ult):
        return 1.0  # no life outlives the table
    q = sel[x][py - 1] if py <= 10 else ult[x + py - 1]
    return q * scalar * 0.99 ** (year - 2015)

# --- the riders, as the fixtures write them -----------------------------------------
# kind, to_age, term_years, premium (table, level) or pct of base premium, commission and
# premium expense overrides (None: the base's)
RIDERS = {
    "preneed": {"ADB": dict(kind="adb", to_age=70, prem=(ADB_P, False)),
                "WP": dict(kind="wp", to_age=65, pct=0.06, comm=0.10)},
    "term": {"TERM_SPOUSE": dict(kind="term2", years=20, prem=(TERM_P, True)),
             "TERM_INS": dict(kind="term", years=10, prem=(TERM_P, False)),
             "ADB": dict(kind="adb", to_age=70, prem=(ADB_P, False), exp=0.0)},
    "ul": {"ADB": dict(kind="adb", to_age=70, prem=(ADB_P, False), comm=0.05)},
}
# the bases' commission rate on premium by policy year, premium expense and premium tax
def commission(line, plan, py):
    if line == "term":
        return (0.60 if plan == "T10" else 0.80) if py <= 1 else (0.03 if py <= 5 else 0.0)
    return 0.0  # preneed: none; UL: none (its commissions are split at the target premium)
EXPENSE = {"preneed": (0.0, 0.0), "term": (0.025, 0.0), "ul": (0.02, 0.0225)}

def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    return dt.date(d.year + y, m + 1, d.day)

def run_engine(d, lines):
    os.makedirs(d)
    # the UL rider line's rates: the projection's (a product file names none)
    body = (f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\ncash_flow_timing: 0.5\n"
            f"scenarios: {{interest: {td}/interest_scenarios.yaml, run: 1}}\nlines_of_business:\n")
    for name, product, inforce, layout, basis in lines:
        if product == "whole_life":  # elects no reduced paid-up: the run has no nonforfeiture basis to buy it
            wrapped = f"{d}/no_rpu_{os.path.basename(basis)}"
            open(wrapped, "w").write(f"format_version: 2\nextends: {os.path.join(td, basis)}\nrpu_election: 0\n")
            basis = wrapped
        body += f"  - {{name: {name}, product: {product}, inforce: {inforce}, inforce_layout: {td}/inforce/{layout}, assumptions: {os.path.join(td, basis)}}}\n"
    open(f"{d}/projection.yaml", "w").write(body)
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{d}: the engine failed:\n{p.stderr}")
    return f"{d}/out"

def strip_riders(src, dst):
    rows = list(csv.DictReader(open(src)))
    w = csv.DictWriter(open(dst, "w", newline=""), fieldnames=rows[0].keys())
    w.writeheader()
    for r in rows:
        r.update(riders="", rider_life_sex="", rider_life_issue_age="")
        w.writerow(r)

LINES = [("preneed", "preneed", "modelpoints_riders_preneed.csv", "actuarigo_riders.yaml", "riders_preneed.yaml", "liability_assumptions.yaml"),
         ("term", "term", "modelpoints_riders_term.csv", "actuarigo_riders.yaml", "riders_term.yaml", "liability_assumptions_term.yaml"),
         ("ul", "ul", "modelpoints_riders_ul.csv", "actuarigo_ul_riders.yaml", "riders_ul.yaml", "liability_assumptions_ul.yaml"),
         ("wl", "whole_life", "modelpoints_riders_wl.csv", "actuarigo_riders.yaml", "riders_wl.yaml", "liability_assumptions_wl.yaml")]

tmp = mkdtemp()
# The preneed base: the preneed basis with no death benefit limit (riders_preneed.yaml's; its rules
# read attributes the riders layout does not declare, SPEC_L2).
open(f"{tmp}/liability_assumptions_nolimit.yaml", "w").write(f"format_version: 2\nextends: {td}/liability_assumptions.yaml\nlimited_death_benefit: ~\n")
LINES[0] = LINES[0][:5] + (f"{tmp}/liability_assumptions_nolimit.yaml",)
for l in LINES:
    strip_riders(f"{td}/{l[2]}", f"{tmp}/base_{l[2]}")
with_out = run_engine(f"{tmp}/riders", [(l[0], l[1], f"{td}/{l[2]}", l[3], l[4]) for l in LINES])
base_out = run_engine(f"{tmp}/base", [(l[0], l[1], f"{tmp}/base_{l[2]}", l[3], l[5]) for l in LINES])

worst, bad, n = {}, {}, 0
def check_(key, pid, want, have, tol=1e-8):
    global n
    diff = abs(want - have) / max(1.0, abs(want))
    n += 1
    if diff > worst.get(key, (0,))[0]:
        worst[key] = (diff, pid, want, have)
    if diff > tol and key not in bad:
        bad[key] = (diff, pid, want, have)

def attached(mp):
    out = []
    for item in filter(None, mp["riders"].split("|")):
        name, _, amount = item.partition("=")
        out.append((name, float(amount) if amount else 0.0))
    return out

# --- overlay riders -----------------------------------------------------------------
def overlay(lines, with_out, base_out, before):
    """Checks the overlay riders of lines; before: lapses leave before a due premium."""
    tag = "before " if before else ""
    for line, product, inforce, *_ in lines:
        for mp in csv.DictReader(open(f"{td}/{inforce}")):
            overlay_cell(line, mp, with_out, base_out, before, tag)

def overlay_cell(line, mp, with_out, base_out, before, tag):
        check = lambda key, pid, want, have, tol=1e-8: check_(tag + key, pid, want, have, tol)
        pid = mp["id"]
        got = list(csv.DictReader(open(f"{with_out}/{line}/{pid}_cashflows.csv")))
        base = list(csv.DictReader(open(f"{base_out}/{line}/{pid}_cashflows.csv")))
        x, plan, modal, pay, ppy = int(mp["issue_age"]), mp["plan_code"], float(mp["modal_premium"]), int(mp["pay_years"]), PPY[mp["premium_mode"]]
        riders = attached(mp)
        survival = 1.0
        exp_pct, tax = EXPENSE[line]
        for t in range(N):
            b, g = base[t], got[t]
            f = lambda k: float(b[k])
            L, py, due, face = f("inforce_bom"), int(b["policy_year"]), b["premium_due"] == "Y", f("face")
            age, year = x + py - 1, add_months(VAL + dt.timedelta(days=1), t).year
            P = L - f("lapses") if before and due else L  # the payers
            prem_t = death_t = living_t = comm_t = pexp_t = tax_t = 0.0
            for name, amount in riders:
                r = RIDERS[line][name]
                lives, payers, rage, q2 = L, P, age, 0.0
                if r["kind"] == "term2":
                    sx, sa = mp["rider_life_sex"], int(mp["rider_life_issue_age"])
                    rage = sa + py - 1
                    q2 = monthly(term_q(sx, sa, py, year))
                    lives, payers = L * survival, P * survival
                    survival *= 1 - q2
                covered = lives > 0 and ("years" not in r or py <= r["years"]) and ("to_age" not in r or rage < r["to_age"])
                if not covered:
                    for col in ("premiums", "claims", "inforce_bom"):
                        check(f"{name}_{col}", pid, 0.0, float(g[f"{name}_{col}"]))
                    continue
                prem = 0.0
                if "prem" in r and due:
                    table, level = r["prem"]
                    prem = payers * rate(table, (sa if r["kind"] == "term2" else x) if level else rage) / 1000 * amount / ppy
                if "pct" in r:
                    prem = payers * r["pct"] * (modal if due else 0.0)
                claim = 0.0
                if r["kind"] == "adb":
                    claim = lives * monthly(rate(ADB_Q, age)) * amount
                    death_t += claim
                elif r["kind"] == "term":
                    claim = f("deaths") * amount
                    death_t += claim
                elif r["kind"] == "term2":
                    claim = lives * q2 * amount
                    death_t += claim
                elif r["kind"] == "wp":
                    annual = modal * ppy if py <= pay else 0.0
                    claim = payers * annual * rate(WP_C, age) / 1000 / 12
                    living_t += claim
                check(f"{name}_premiums", pid, prem, float(g[f"{name}_premiums"]))
                check(f"{name}_claims", pid, claim, float(g[f"{name}_claims"]))
                check(f"{name}_inforce_bom", pid, lives, float(g[f"{name}_inforce_bom"]))
                c = r.get("comm", commission(line, plan, py))
                e = r.get("exp", exp_pct)
                prem_t += prem
                comm_t += prem * c
                pexp_t += prem * e
                tax_t += prem * tax
            have = lambda k: float(g[k]) if k in g else 0.0
            check("premiums", pid, f("premiums") + prem_t, have("premiums"))
            check("death_benefits", pid, f("death_benefits") + death_t, have("death_benefits"))
            check("commissions", pid, f("commissions") + comm_t, have("commissions"))
            check("premium_expenses", pid, f("premium_expenses") + pexp_t, have("premium_expenses"))
            check("premium_tax", pid, f("premium_tax") + tax_t, have("premium_tax"))
            check("rider_claims", pid, living_t, have("rider_claims"))
            check("net_cash_flow", pid, f("net_cash_flow") + prem_t - death_t - comm_t - pexp_t - tax_t - living_t, have("net_cash_flow"))
            for k in ("inforce_bom", "deaths", "lapses", "face"):
                check(k, pid, f(k), have(k))

check = check_
overlay(LINES[:3], with_out, base_out, False)
# before: lapses before a due premium, on preneed (with lapses) and term, both runs.
def before_basis(basis):
    rates = "\n  rates_by_policy_year: [0.08, 0.05, 0.03]" if os.path.basename(basis) in ("riders_preneed.yaml", "liability_assumptions_nolimit.yaml") else ""
    p = f"{tmp}/before_{os.path.basename(basis)}"
    open(p, "w").write(f"format_version: 2\nextends: {os.path.join(td, basis)}\nlapse:\n  on_due_date: before_premium{rates}\n")
    return p
with_before = run_engine(f"{tmp}/riders_before", [(l[0], l[1], f"{td}/{l[2]}", l[3], before_basis(l[4])) for l in LINES[:2]])
base_before = run_engine(f"{tmp}/base_before", [(l[0], l[1], f"{tmp}/base_{l[2]}", l[3], before_basis(l[5])) for l in LINES[:2]])
overlay(LINES[:2], with_before, base_before, True)

# --- accelerated CI -----------------------------------------------------------------
# The CI check reads the run's monthly rates from its detail files (10 decimals) and compounds
# them over 600 months, so it agrees to about 1e-7; the overlay checks read the rate tables and
# agree to about 1e-11 (1e-8 where they read the base's deaths at 10 decimals).
CI_TOL = 1e-6
CI = {"CI_ACC": dict(residual=True, cont=False, to_age=75, level=False),
      "CI_CONT": dict(residual=True, cont=True, to_age=75, level=False),
      "CI_FULL": dict(residual=False, cont=False, to_age=70, level=True)}
CV_SHARES = [0.02, 0.05, 0.09, 0.13, 0.17, 0.21, 0.25, 0.29, 0.33, 0.37, 0.41, 0.45, 0.49, 0.53, 0.57, 0.61]

def ci_check(with_out, base_out, months=N, shares=None, maturity_age=None):
    """Checks the accelerated CI line over months months; with shares (the cash value's share of face by
    policy year) every policy left at the end lapses then, paid its cash value. Returns what that paid."""
    paid_all = 0.0
    for mp in csv.DictReader(open(f"{td}/modelpoints_riders_wl.csv")):
        paid_all += ci_cell(mp, with_out, base_out, months, shares, maturity_age)
    return paid_all

def ci_cell(mp, with_out, base_out, months, shares, maturity_age):
    tag = "horizon " if shares else "maturity " if maturity_age else ""
    check = lambda key, pid, want, have, tol=1e-8: check_(tag + key, pid, want, have, tol)
    pid = mp["id"]
    got = list(csv.DictReader(open(f"{with_out}/wl/{pid}_cashflows.csv")))
    base = list(csv.DictReader(open(f"{base_out}/wl/{pid}_cashflows.csv")))
    riders = attached(mp)
    x, modal, ppy = int(mp["issue_age"]), float(mp["modal_premium"]), PPY[mp["premium_mode"]]
    L, R = float(mp["policy_count"]), 0.0
    if not riders:
        if not shares:  # with no rider the two runs are the same
            for t in range(months):
                for k in ("inforce_bom", "deaths", "lapses", "premiums", "death_benefits", "maturities", "maturity_count", "expiries", "net_cash_flow"):
                    check("no rider " + k, pid, float(base[t][k]), float(got[t][k]))
        return 0.0
    name, share = riders[0]
    r = CI[name]
    joins = r["residual"] and share < 1  # a residual group with no face left (share 1) leaves at the claim
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL); start = VAL + dt.timedelta(days=1)
    dur0 = (start.year - issue.year) * 12 + start.month - issue.month - (start.day < issue.day)
    cv = lambda face, k: face * shares[min(max(k - 1, 0) // 12, len(shares) - 1)]  # at policy month k: the share of the year just ended
    paid = 0.0
    matured = False
    for t in range(months):
        g = got[t]
        f = lambda k: float(g[k])
        py, face, qm, wm = int(g["policy_year"]), f("face"), f("qx_monthly"), f("wx_monthly")
        age = x + py - 1
        im = monthly(rate(CI_I, age)) if age < r["to_age"] else 0.0
        check("ci inforce_bom", pid, L, f("inforce_bom"), CI_TOL)
        check("ci residual_inforce_bom", pid, R, f("residual_inforce_bom"), CI_TOL)
        # Independent competing-decrement order: deaths leave first,
        # CI diagnoses only their survivors, then healthy survivors lapse.
        deaths = L * qm
        ci = (L - deaths) * im
        lapses = (L - deaths - ci) * wm
        rdeaths = R * qm
        next_l = L - deaths - ci - lapses
        next_r = R - rdeaths + (ci if joins else 0.0)
        check("ci claimants", pid, ci, f("ci_claimants"), CI_TOL)
        check("ci deaths", pid, deaths, f("deaths"), CI_TOL)
        if shares and t == months - 1:  # the lapse at the horizon: every policy left, the residual group on its residual face
            m = dur0 + t
            left, rleft = L - deaths - lapses - ci, R - rdeaths + (ci if joins else 0.0)
            paid = (left + rleft * (1 - share)) * cv(face, m + 1)
            check("ci horizon lapses", pid, lapses + left + rleft, f("lapses"), CI_TOL)
            check("ci horizon surrenders", pid, lapses * (0.5 * cv(face, m) + 0.5 * cv(face, m + 1)) + paid, f("surrenders"), CI_TOL)
        else:
            check("ci lapses", pid, lapses, f("lapses"), CI_TOL)
        db = f("death_benefit_per_policy")  # the claim is share x the policy's death benefit that month (graded, ROP, ...)
        check("ci_claims", pid, ci * share * db, f("ci_claims"), CI_TOL)
        check("ci rider_claims", pid, ci * share * db, f("rider_claims"), CI_TOL)
        check("ci death_benefits", pid, deaths * db + rdeaths * (1 - share) * db, f("death_benefits"), CI_TOL)
        due = g["premium_due"] == "Y"
        cprem = 0.0
        if due and age < r["to_age"] and L > 0:
            cprem = L * rate(CI_P, x if r["level"] else age) / 1000 * share * face / ppy
        check(f"{name}_premiums", pid, cprem, f(f"{name}_premiums"), CI_TOL)
        base_prem = (L + (R * (1 - share) if r["cont"] else 0.0)) * modal if due else 0.0
        check("ci premiums", pid, base_prem + cprem, f("premiums"), CI_TOL)
        maturity_count = maturity_paid = 0.0
        if maturity_age and dur0 + t + 1 == 12 * (maturity_age - x):
            # Count lives before clearing either population, while benefit
            # amounts reflect the residual face. New claimants join before
            # this month's maturity settlement.
            matured = True
            maturity_count = next_l + next_r
            maturity_paid = (next_l + next_r * (1 - share)) * face
            if joins:
                assert next_r > 0, f"{pid}: maturity fixture has no residual lives"
            next_l = next_r = 0.0
        check("ci maturity count", pid, maturity_count, f("maturity_count"), CI_TOL)
        check("ci maturity payment", pid, maturity_paid, f("maturities"), CI_TOL)
        check("ci expiries", pid, 0.0, f("expiries"), CI_TOL)
        if maturity_age:
            check("ci maturity surrenders", pid, maturity_paid, f("surrenders"), CI_TOL)  # this run has zero cash values
        if shares and t == months - 1:
            next_l = next_r = 0.0  # the terminal lapses settled above
        # Reconcile the actual reported exits with the next populations;
        # a diagnosis retained in the residual pool is a transfer, not an exit.
        actual_left = L + R - f("deaths") - rdeaths - f("lapses") - (f("ci_claimants") if not joins else 0.0) - f("maturity_count")
        check("ci population conservation", pid, next_l + next_r, actual_left, CI_TOL)
        L, R = next_l, next_r
    if maturity_age:
        assert matured, f"{pid}: maturity fixture never reached settlement"
    return paid

ci_check(with_out, base_out)
# Maturity: actual CI residual groups, face-weighted benefits but unweighted
# policy counts, followed by zero populations through the remaining horizon.
def maturity_basis(basis):
    p = f"{tmp}/maturity_{basis}"
    open(p, "w").write(f"format_version: 2\nextends: {td}/{basis}\nmaturity_age: 65\n")
    return p
def maturity_inforce(src):
    # The fixture's life-pay record originally pays to age 100; maturity
    # at age 65 needs its premium term shortened to the same coverage end.
    rows = list(csv.DictReader(open(src)))
    p = f"{tmp}/maturity_{os.path.basename(src)}"
    with open(p, "w", newline="") as out:
        w = csv.DictWriter(out, fieldnames=rows[0].keys())
        w.writeheader()
        for mp in rows:
            mp["pay_years"] = str(min(int(mp["pay_years"]), 65 - int(mp["issue_age"])))
            w.writerow(mp)
    return p
with_m = run_engine(f"{tmp}/riders_maturity", [(l[0], l[1], maturity_inforce(f"{td}/{l[2]}"), l[3], maturity_basis(l[4])) for l in LINES[3:]])
base_m = run_engine(f"{tmp}/base_maturity", [(l[0], l[1], maturity_inforce(f"{tmp}/base_{l[2]}"), l[3], maturity_basis(l[5])) for l in LINES[3:]])
ci_check(with_m, base_m, maturity_age=65)
# horizon: the CI line over 10 years with cash values and lapse_at_horizon.
def horizon_basis(basis):
    p = f"{tmp}/horizon_{basis}"
    open(p, "w").write(f"format_version: 2\nextends: {td}/{basis}\nlapse_at_horizon: true\ncash_values:\n  pct_of_face: {{by_policy_year: {CV_SHARES}}}\n")
    return p
N_FULL, N = N, 120
with_h = run_engine(f"{tmp}/riders_horizon", [(l[0], l[1], f"{td}/{l[2]}", l[3], horizon_basis(l[4])) for l in LINES[3:]])
base_h = run_engine(f"{tmp}/base_horizon", [(l[0], l[1], f"{tmp}/base_{l[2]}", l[3], horizon_basis(l[5])) for l in LINES[3:]])
print(f"horizon: {ci_check(with_h, base_h, N, CV_SHARES):.2f} paid at the horizon")
N = N_FULL

for k, (diff, pid, want, have) in sorted(bad.items()):
    print(f"  DIFF {k}: {pid} want {want!r} got {have!r} ({diff:.2e})")
print(f"riders: {n} values compared, worst relative difference {max(w[0] for w in worst.values()):.2e}")
print("all agree" if not bad else "DIFFERENCES FOUND")
sys.exit(0 if not bad else 1)
