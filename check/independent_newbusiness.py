"""Independent check of new business (internal/runner/newbusiness.go, projection/futureissue.go).

Runs the Go engine on the new business test lines of the model folder's projection_nb.yaml (each line's sales
plan projected as <line>_nb), and again on projection_nb_linked.yaml (the same plans as
linked new-sales lines of those names), with monthly detail for every new issue, then, with no code shared
with the engine, rebuilds from the plan files alone:

  - the issues by month and line: each period's policies_per_month, or policies_per_year x the
    month's seasonality share (1/12 without one), x (1 + growth_per_year)^k in the k-th year from
    the period's from, x each cell's weight over the weights' total, divided by the cell's annual
    premium (modal premium x payments a year; a single premium as it is) or face when the plan's
    size is annual_premium or face; compared with new_issues in aggregate_cashflows.csv, and with
    each new issue's policy_count (id <cell row>_<YYYYMM>);
  - their first premiums: issues x the cell's modal premium (every mode pays in the issue month),
    against new_business_premium;
  - the term line's acquisition costs in each policy's issue month: issues x (the acquisition
    item per policy x (1 + inflation)^(m/12) + the item per 1,000 of face x face / 1,000) + the item
    on premium x the first premium, against each new issue's acquisition_expenses in its issue month (m is the projection
    month of issue: expenses inflate from the valuation date, not from issue); and that the new
    issues' acquisition costs add up to the line's, month by month;
  - one preneed cell's full projection from the raw tables, as check/independent.py projects an
    in-force policy but from its issue month: in force, deaths, premiums, death benefits and
    expenses month by month, and its PVs discounted to the valuation date.

A horizon run projects the FDA line's plan over 2 years, whose last month (2028-01) issues new
contracts, twice: its basis extended with lapse_at_horizon: false and true. With the lapse at the
horizon, no new issue is in force at the end (end_inforce 0 in policy_summary.csv), and each one in
force at the horizon lapses at the end of the last month for its account value: its last month's
lapses rise by its policies in force then (the end_inforce without the lapse) and its surrenders by
its account value then (account_value_eom without the lapse; the policies in force then rebuilt from
the month's in force less its deaths, lapses and annuitizations); a cell issued in that month is among
them, funded (an account value above 0), and every other month and column is unchanged.

The output files round to 6 decimals (counts in policy_summary.csv, columns in the monthly detail,
whose rows the acquisition totals add up), so a relative difference below 1e-8 passes.

Usage, from the repo root: python3 check/independent_newbusiness.py ."""
import csv, datetime as dt, os, subprocess, sys
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import one_sex  # noqa: E402
from collections import defaultdict

try:
    import yaml
except ImportError:
    sys.exit("this check needs PyYAML (pip install pyyaml)")

from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib import costitems as cost  # noqa: E402
root, MODEL = model_paths()
cfg = MODEL
VAL = dt.date(2026, 1, 31)
START = VAL + dt.timedelta(days=1)
H = 600
PER_YEAR = {"single": 1, "annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}
STEP = {"single": 12, "annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}
LINES = {"preneed_nb": "nb_preneed.yaml", "term_re_nb": "nb_term.yaml", "fda_3_nb": "nb_fda.yaml"}
DETAIL_CELL = "3_202703"  # preneed: MP5, a male aged 60, 5-pay monthly, issued in projection month 13


def rows(path):
    with open(path) as f:
        return list(csv.DictReader(f))


def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    return dt.date(d.year + y, m + 1, d.day)


def month_index(ym):
    """The projection month whose first day falls in calendar month ym (YYYY-MM)."""
    y, m = (int(x) for x in ym.split("-"))
    return (y - START.year) * 12 + m - START.month


worst = {"issues": 0.0, "first premiums": 0.0, "acquisition": 0.0, "cell": 0.0, "cell PVs": 0.0}


def note(kind, got, want):
    worst[kind] = max(worst[kind], abs(got - want) / max(1.0, abs(want)))


# Both forms of the plans: the old (new_business on each in-force line, run as <line>_nb) and
# projection_nb_linked.yaml's linked new-sales lines of the same names.
for proj in ("projection_nb.yaml", "projection_nb_linked.yaml"):
    # --- the engine ------------------------------------------------------------
    out = mkdtemp(prefix="nb_check_")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{cfg}/{proj}", "-nonforfeiture", f"{cfg}/nonforfeiture/preneed_us_snfl.yaml", "-financials", "none",
                        "-lines", ",".join(LINES), "-detail", "all", "-workers", "1", "-out", out]), cwd=root, capture_output=True, text=True)
    if p.returncode != 0:
        sys.exit("engine run failed:\n" + p.stdout + p.stderr)

    # --- the plans --------------------------------------------------------------
    for line, plan_file in LINES.items():
        plan = yaml.safe_load(open(f"{cfg}/{plan_file}"))
        cells = rows(os.path.join(cfg, plan["cells"]))
        size = plan.get("size", "policies")
        season = plan.get("seasonality")
        weights = sum(float(c["weight"]) for c in cells)

        def cell_size(c):
            if size == "annual_premium":
                return float(c["modal_premium"]) * PER_YEAR[c["premium_mode"]]
            if size == "face":
                return float(c["face"])
            return 1.0

        issues = defaultdict(float)      # (row, month) -> policies
        for per in plan["issues"]:
            a, b = month_index(per["from"]), month_index(per["to"])
            for k, m in enumerate(range(a, min(b, H - 1) + 1)):
                cal = add_months(START, m)
                if "policies_per_month" in per:
                    total = per["policies_per_month"]
                else:
                    total = per["policies_per_year"] * (season[cal.month - 1] if season else 1 / 12)
                total *= (1 + per.get("growth_per_year", 0)) ** (k // 12)
                for row, c in enumerate(cells, 1):
                    issues[(row, m)] += total * float(c["weight"]) / weights / cell_size(c)

        agg = [r for r in rows(f"{out}/{line}/aggregate_cashflows.csv") if r["group"] == "ALL"]
        by_month = defaultdict(float)
        first = defaultdict(float)
        for (row, m), n in issues.items():
            by_month[m] += n
            first[m] += n * float(cells[row - 1]["modal_premium"])
        for m, r in enumerate(agg):
            note("issues", float(r["new_issues"]), by_month[m])
            note("first premiums", float(r["new_business_premium"]), first[m])
        for r in rows(f"{out}/{line}/policy_summary.csv"):
            row, ym = r["id"].split("_")
            m = (int(ym[:4]) - START.year) * 12 + int(ym[4:]) - START.month
            # written to 6 decimals: the rounding is within half the last place
            want = issues[(int(row), m)]
            note("issues", want if abs(float(r["policy_count"]) - want) <= 5.0000001e-7 else float(r["policy_count"]), want)
        print(f"{proj} {line}: {len(issues)} new issues rebuilt from {plan_file} ({sum(issues.values()):.4f} policies)")

        if line == "term_re_nb":
            basis = yaml.safe_load(open(f"{cfg}/liability_assumptions_term.yaml"))
            infl = cost.expense_inflation(basis)
            total = defaultdict(float)
            for (row, m), n in issues.items():
                c = cells[row - 1]
                d = rows(f"{out}/{line}/{row}_{add_months(START, m):%Y%m}_cashflows.csv")
                want = n * (cost.expense(basis, "acquisition", "per_policy") * (1 + infl) ** (m / 12) + cost.expense(basis, "acquisition", "per_1000_face") * float(c["face"]) / 1000) + \
                    cost.expense(basis, "acquisition", "premium") * n * float(c["modal_premium"])
                note("acquisition", float(d[m]["acquisition_expenses"]), want)
                for t, x in enumerate(d):
                    total[t] += float(x["acquisition_expenses"])
            for t, r in enumerate(agg):
                note("acquisition", float(r["acquisition_expenses"]), total[t])

    # --- one preneed cell from the raw tables -------------------------------------
    def load(p):
        rs = list(csv.reader(open(p)))[1:]
        return ({int(r[0]): [float(x) for x in r[1:11]] for r in rs}, {int(r[0]) + 10: float(r[11]) for r in rs})


    T = {"M": load(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "male")), "F": load(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "female"))}
    basis = yaml.safe_load(open(f"{cfg}/liability_assumptions.yaml"))
    i, exp_pa, TAU = basis["discount_rate"], cost.expense(basis, "maintenance", "per_policy"), 0.5
    assert cost.expense_inflation(basis) == 0 and basis["mortality"]["improvement"]["rate"] == 0, "the preneed basis changed: update this check"
    cells = rows(f"{cfg}/nb_cells_preneed.csv")
    row, ym = DETAIL_CELL.split("_")
    c = cells[int(row) - 1]
    m0 = (int(ym[:4]) - START.year) * 12 + int(ym[4:]) - START.month
    issue = add_months(START, m0)
    n0 = float(next(r for r in rows(f"{out}/preneed_nb/policy_summary.csv") if r["id"] == DETAIL_CELL)["policy_count"])
    d = rows(f"{out}/preneed_nb/{DETAIL_CELL}_cashflows.csv")
    sel, ult = T[c["sex"]]
    x, face0, g, P = int(c["issue_age"]), float(c["face"]), float(c["face_growth"] or 0), float(c["modal_premium"])
    due = [add_months(issue, k) for k in range(0, int(c["pay_years"]) * 12, STEP[c["premium_mode"]])]
    v = (1 + i) ** (-1 / 12)
    l, pvp, pvd, pve = n0, 0.0, 0.0, 0.0
    for t in range(H):
        if t < m0:
            for col in ("inforce_bom", "premiums", "death_benefits", "expenses"):
                note("cell", float(d[t][col]), 0)
            continue
        s = t - m0  # policy month
        py = s // 12 + 1
        q = 1.0 if x + py - 1 > max(ult) else sel[x][py - 1] if py <= 10 else ult[x + py - 1]  # q is 1 past the table
        qm = 1 - (1 - q) ** (1 / 12)
        lo, hi = add_months(START, t), add_months(START, t + 1)
        prem = l * P * sum(1 for dd in due if lo <= dd < hi)
        deaths = l * qm
        db = deaths * face0 * (1 + g) ** (s / 12)
        expn = l * exp_pa / 12
        for col, want in (("inforce_bom", l), ("deaths", deaths), ("premiums", prem), ("death_benefits", db), ("expenses", expn)):
            note("cell", float(d[t][col]), want)
        pvp += prem * v ** (t + TAU)
        pvd += db * v ** (t + TAU)
        pve += expn * v ** (t + TAU)
        l -= deaths
    r = next(r for r in rows(f"{out}/preneed_nb/policy_summary.csv") if r["id"] == DETAIL_CELL)
    for col, want in (("pv_premiums", pvp), ("pv_death_benefits", pvd), ("pv_expenses", pve)):
        note("cell PVs", float(r[col]), want)
    print(f"{proj} preneed_nb cell {DETAIL_CELL}: {n0:.6f} policies issued {issue}, projected from the raw tables")


# --- the lapse at the horizon on the FDA plan ------------------------------------
worst["horizon"] = 0.0
HY = 2  # years: the last month, 2028-01, issues contracts
hz = {}
for on in (False, True):
    d = mkdtemp(prefix="nb_horizon_")
    open(f"{d}/basis.yaml", "w").write(f"format_version: 2\nextends: {cfg}/fda_three_scenarios.yaml\nlapse_at_horizon: {str(on).lower()}\n")
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {HY}\ntime_step: monthly\ncash_flow_timing: 0.5\n"
        f"scenarios: {{interest: {cfg}/interest_scenarios_3.yaml, run: 1}}\nlines_of_business:\n"
        f"  - {{name: fda_3, product: fda, inforce: {cfg}/modelpoints_fda.csv, inforce_layout: {cfg}/inforce/actuarigo_fda.yaml, "
        f"assumptions: {d}/basis.yaml, reserve_method: pv_cash_flows, new_business: {cfg}/nb_fda.yaml}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-nonforfeiture", "none", "-financials", "none",
                        "-lines", "fda_3_nb", "-detail", "all", "-workers", "1", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode != 0:
        sys.exit("horizon run failed:\n" + p.stdout + p.stderr)
    hz[on] = f"{d}/out/fda_3_nb"
last = HY * 12 - 1
last_ym = f"{add_months(START, last):%Y%m}"
summ = {on: {r["id"]: r for r in rows(f"{hz[on]}/policy_summary.csv")} for on in hz}
in_force, issued_last = 0, 0
for pid, r in summ[False].items():
    off, onr = rows(f"{hz[False]}/{pid}_cashflows.csv"), rows(f"{hz[True]}/{pid}_cashflows.csv")
    note("horizon", float(summ[True][pid]["end_inforce"]), 0.0)
    o = off[last]  # the policies in force at its end, from the detail (10 decimals; the summary has 6)
    end = float(o["inforce_bom"]) - float(o["deaths"]) - float(o["lapses"]) - float(o["annuitizations"])
    if abs(end - float(r["end_inforce"])) > 5.0000001e-7:  # the summary's 6 decimals
        note("horizon", end, float(r["end_inforce"]))
    for t in range(last):
        for col in ("inforce_bom", "lapses", "surrenders", "premiums", "expenses"):
            note("horizon", float(onr[t][col]), float(off[t][col]))
    o, n = off[last], onr[last]
    note("horizon", float(n["lapses"]) - float(o["lapses"]), end)
    note("horizon", float(n["surrenders"]) - float(o["surrenders"]), float(o["account_value_eom"]))
    for col in ("premiums", "expenses", "commissions", "deaths"):
        note("horizon", float(n[col]), float(o[col]))
    in_force += end > 0
    if pid.endswith("_" + last_ym):
        issued_last += 1
        if not (end > 0 and float(o["account_value_eom"]) > 0):
            sys.exit(f"horizon: {pid}, issued in the horizon month, is not in force and funded at its end")
if issued_last == 0:
    sys.exit("horizon: no cell issued in the horizon month, so the run tests nothing")
print(f"fda_3_nb over {HY} years: {in_force} new issues lapsed at the horizon ({issued_last} issued in its month), each for its account value")

ok = True
for kind, w in worst.items():
    flag = "OK" if w < 1e-8 else "MISMATCH"
    ok = ok and w < 1e-8
    print(f"{kind:16s} worst relative difference {w:.2e}  {flag}")
print("ALL MATCH" if ok else "MISMATCH")
sys.exit(0 if ok else 1)
