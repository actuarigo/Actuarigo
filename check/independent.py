"""Independent recalculation of every model point from the written spec.
The raw-input suite in _lib/preneed_raw.py additionally reads the shipped basis,
rules and nonforfeiture files, derives every monthly flow and cash value, and
compares direct prospective opening/monthly reserves for every source record.
It exercises default SNFL, timing endpoints, short horizons, forced horizon
payouts, lapses and negative reserves, with explicit failure probes.
The historical supplementary cells below retain their specified fixed basis.
Works from calendar dates: premium due dates are listed explicitly, and the ROP
amount is a direct sum over premiums paid before each death date.
The basis is hard-coded to match the shipped config (5% discount, $10 expense,
no lapse, scalar 1.00, no improvement, valuation date 2026-01-31, 50 years).
Every cash flow is paid at TAU = 0.5 of its month (cash_flow_timing), so is
discounted at v^(t + TAU) months.
Then the modified-premium cells (the model folder's modelpoints_wl_modprem.csv) on the same basis, with the
FE_MOD5 scale (level for policy years 1-5, x1.6 from year 6) or each record's own schedule
(modal_premium_by_policy_year, the last repeating): their premiums and ROP amounts are rebuilt
from the schedule, due date by due date. The script projects them itself (go run).
Then the in-force attributes (layout attributes:, SPEC_2f): the same records with a MortTable column
choosing the mortality table by code (LT: the 2015 Preneed Basic rates x 0.8, written here; else the
table as published) and a MortAdj column the mortality scalar is read from (from_inforce, 1.0 when
blank), projected here too.
Then the lapse at the horizon (lapse_at_horizon, C1): the preneed records over 10 years with a cash value of
a share of face by policy year (CV_SHARES) and lapse_at_horizon: true: every policy in force at the end of
the last month lapses then, paid its cash value at the month-end (face then x the share for the policy
year of that month), discounted v^H; none is left in force.
Preneed's return of premium and grading are its limited death benefit (limited_death_benefit, SPEC_L2),
converted from the records' rop, rop_years and graded_pcts: the premiums paid are refunded with no
interest (the records' rop_interest is not read). Then one limited death benefit cell projected here: a
premium refund then a share of face, by policy month (LIMIT): in policy month m the first period with m
at or below its to_month pays the face x face_share, or the greater (or lesser) of that and the premiums
paid to date, the month's premium included, x premiums_multiple; after the last, the face.
The preneed line is projected here first, on the model folder's projection.yaml (check/_lib/model.py).
Usage: python3 check/independent.py <repo root> [model folder]"""
import csv, math, os, subprocess, sys, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import decrement_rows, one_sex  # noqa: E402
from _lib.paid import effective_issue, paid_months  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
SCALE = {"FE_MOD5": [1.0, 1.0, 1.0, 1.0, 1.0, 1.6]}  # premium.scale_by_policy_year by plan; others level
TOL = 1e-5  # largest absolute difference in a PV per policy (a record above it is flagged MISMATCH)


def gate(worst, what):
    """Exits non-zero, printing FAIL, when worst is above the tolerance."""
    if not worst <= TOL:
        print(f"FAIL {what}: max abs difference vs Go {worst:.2e} is above the tolerance {TOL:g}")
        sys.exit(1)

def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    return dt.date(d.year + y, m + 1, d.day)

def load(p):
    rows = decrement_rows(p)[1:]
    return ({int(r[0]): [float(x) for x in r[1:11]] for r in rows},
            {int(r[0]) + 10: float(r[11]) for r in rows})
T = {"M": load(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "male")),
     "F": load(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "female"))}
val = dt.date(2026, 1, 31); start = val + dt.timedelta(days=1)
i, exp_pa, H, TAU = 0.05, 10.0, 600, 0.5
STEP = {"single": 12, "annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}

def premium_of(mp):
    """The premium per payment at policy month k (from issue): the record's schedule, else
    modal_premium x the plan's scale, by policy year with the last repeating."""
    P = float(mp["modal_premium"])
    sched = [float(x) for x in (mp.get("modal_premium_by_policy_year") or "").split("|") if x]
    scale = SCALE.get(mp["plan_code"])
    if sched:
        return lambda k: sched[min(k // 12, len(sched) - 1)]
    if scale:
        return lambda k: P * scale[min(k // 12, len(scale) - 1)]
    return lambda k: P

KEY = ("plan_code", "sex", "issue_age", "issue_date", "face", "face_growth", "premium_mode", "pay_years", "modal_premium")

def go_row(go, mp):
    """Go's policy summary row for a record: its own, or, when it was grouped into another record's
    model point (records whose projections are the same merge: a return of premium at 5% and at 0%
    are one limited death benefit, SPEC_L2), the grouped row with its characteristics."""
    if mp["id"] in go:
        return go[mp["id"]]
    for r in go.values():
        if int(r.get("grouped_records") or 1) > 1 and all(float(r[k]) == float(mp[k]) if k in ("issue_age", "face", "face_growth", "pay_years", "modal_premium")
                                                       else r[k] == mp[k] for k in KEY):
            return r
    raise KeyError(f'{mp["id"]}: not in the policy summary, nor grouped')

def check(mp, go, tables=None, scalar=1.0, H=H, cv=None, limit=None):
    """Recalculates one record's PVs and returns the largest difference from Go's: on the tables T
    and scalar 1 unless given (q = table rate x scalar, capped at 1), over H months. With cv (the
    cash value as a share of face by policy year, the last repeating) every policy left at the end
    lapses at the horizon (lapse_at_horizon), paid its cash value at the month-end: PV of
    surrenders and end_inforce are compared too. With limit (periods (to_month, face_share,
    premiums_multiple, lesser)), the death benefit is the limited one."""
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), val); x = int(mp["issue_age"])
    sel, ult = (tables or T)[mp["sex"]]; face0 = float(mp["face"]); g = float(mp["face_growth"])
    prem = premium_of(mp); pay = int(mp["pay_years"]); step = STEP[mp["premium_mode"]]
    due_dates = [add_months(issue, k) for k in range(0, pay * 12, step)]
    # rop_interest is not read: preneed's limited death benefit refunds the premiums with no interest
    rop = mp["rop"] == "Y"; ry = int(mp["rop_years"] or 0); ri = 0.0
    graded = mp["graded"] == "Y"; pcts = [float(p) for p in mp["graded_pcts"].split("|")] if graded else []
    dur0 = (start.year - issue.year) * 12 + start.month - issue.month - (start.day < issue.day)
    # The record's face is the one in force on the valuation date: policy month paid - 1's (a new
    # sale's, its issue month's), off months before projection month 1's
    paid0 = paid_months(dt.date.fromisoformat(mp["issue_date"]), val)
    off = dur0 - (paid0 - 1) if paid0 > 0 else 0

    v = (1 + i) ** (-1 / 12); l = 1.0; pvp = pvd = pve = 0.0
    for t in range(H):
        m_start = add_months(start, t); m_end = add_months(start, t + 1)
        py = (dur0 + t) // 12 + 1
        # no life outlives the table: q is 1 past its last age
        q = 1.0 if x + py - 1 > max(ult) else min(1.0, scalar * (sel[x][py - 1] if py <= 10 else ult[x + py - 1]))
        qm = 1 - (1 - q) ** (1 / 12)
        # premiums due in this projection month, from survivors at its start,
        # received at TAU
        pvp += l * sum(prem(k * step) for k, d in enumerate(due_dates) if m_start <= d < m_end) * v ** (t + TAU)
        # benefit for a death at TAU (mid-month): months elapsed since each past payment
        face = face0 * (1 + g) ** ((t + off) / 12)
        grade = pcts[py - 1] if graded and py <= len(pcts) else 1.0
        db = face * grade
        if limit is not None:  # the limited death benefit by policy month (LIMIT)
            m = dur0 + t + 1
            paid = sum(prem(k * step) for k, d in enumerate(due_dates) if d < m_end)
            p = next((p for p in limit if m <= p[0]), None)
            db = face
            if p is not None:
                share, prem_side = face * p[1], paid * p[2]
                db = share if p[2] == 0 else (min(share, prem_side) if p[3] else max(share, prem_side))
        elif rop and py <= ry:
            death_m = dur0 + t + 0.5  # policy months from issue
            paid = [(d.year - issue.year) * 12 + d.month - issue.month for d in due_dates if d < m_end]
            amt = sum(prem(k) * (1 + ri) ** ((death_m - k) / 12) for k in paid)
            db = max(db, amt) if graded else amt
        pvd += l * qm * db * v ** (t + TAU)
        pve += l * exp_pa / 12 * v ** (t + TAU)
        l *= 1 - qm
    r = go_row(go, mp); n = float(mp["policy_count"])  # raw in-force count; all runs are seriatim
    diffs = [abs(float(r["pv_premiums"]) / n - pvp), abs(float(r["pv_death_benefits"]) / n - pvd), abs(float(r["pv_expenses"]) / n - pve)]
    if cv is not None:  # the lapse at the horizon: the cash value at the end of the last month, paid then
        py = (dur0 + H - 1) // 12 + 1
        paid = l * face0 * (1 + g) ** ((H + off) / 12) * cv[min(py, len(cv)) - 1]
        diffs += [abs(float(r["pv_surrenders"]) / n - paid * v ** H), abs(float(r["end_inforce"]))]
        check.paid += n * paid
    flag = "" if max(diffs) < TOL else "   <-- MISMATCH"
    print(f'{mp["id"]:18} prem {pvp:10.4f}  death {pvd:10.4f}  outgo-prem {pvd + pve - pvp:10.4f}{flag}')
    return max(diffs)

# The preneed line as the model folder's projection.yaml sets it, with the run's default reserve,
# nonforfeiture and statement files from the same folder.
tmp = mkdtemp()
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-lines", "preneed", "-workers", "1", "-seriatim", "-out", f"{tmp}/out"]),
               cwd=root, check=True, capture_output=True)
go = {r["id"]: r for r in csv.DictReader(open(f"{tmp}/out/preneed/policy_summary.csv"))}
worst = max(check(mp, go) for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")))
print(f"records: {len(go)}   max abs difference vs Go: {worst:.2e}")
gate(worst, "preneed records")

# --- modified premiums: the same basis with the scale, the cells projected here --
tmp = mkdtemp()
scale = "".join(f"    - {{plan: {k}, value: {v}}}\n" for k, v in SCALE.items())
open(f"{tmp}/basis.yaml", "w").write(f"extends: {MODEL}/liability_assumptions.yaml\npremium:\n  scale_by_policy_year:\n{scale}    - {{value: [1.0]}}\n"
    # the FE_MOD5 records' return of premium, 10 years (wl_modprem.yaml's)
    "limited_death_benefit:\n  - {plan: FE_MOD5, rop_flag: Y, value: {periods: [{to_month: 120, face_share: 0, premiums_multiple: 1}]}}\n  - {value: none}\n")
open(f"{tmp}/projection.yaml", "w").write(
    "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"
    f"  - {{name: modprem, product: preneed, inforce: {MODEL}/modelpoints_wl_modprem.csv, "
    f"inforce_layout: {MODEL}/inforce/actuarigo_modprem.yaml, assumptions: {tmp}/basis.yaml}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-reserves", "none", "-nonforfeiture", "none",
                "-financials", "none", "-seriatim", "-out", f"{tmp}/out"]), cwd=root, check=True, capture_output=True)
go = {r["id"]: r for r in csv.DictReader(open(f"{tmp}/out/modprem/policy_summary.csv"))}
worst = max(check(mp, go) for mp in csv.DictReader(open(f"{MODEL}/modelpoints_wl_modprem.csv")))
print(f"modified premium records: {len(go)}   max abs difference vs Go: {worst:.2e}")
gate(worst, "modified premium records")

# --- in-force attributes: the table chosen by a record's code, the scalar read from its column --
LIGHT = 0.8  # the LT table: the published rates x LIGHT
tmp = mkdtemp()
def light(sex):
    rows = list(csv.reader(open(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", sex))))
    with open(f"{tmp}/light_{sex}.csv", "w", newline="") as f:
        f.write("# actuarigo table: 1\n# past last column: continue_by_attained_age\n")
        w = csv.writer(f, lineterminator="\n")
        w.writerow(["issue_age", "policy_year", "rate"])
        for age, *rates in rows[1:]:
            for year, rate in enumerate(rates, 1):
                w.writerow([age, year, f"{float(rate) * LIGHT:.10g}"])
    return load(f"{tmp}/light_{sex}.csv")
LT = {"M": light("male"), "F": light("female")}
codes, adjs = ["LT", "PB"], ["0.9", "", "1.1", "1.0", "0.75"]
mps = list(csv.DictReader(open(f"{MODEL}/modelpoints.csv")))
for k, mp in enumerate(mps):
    mp["MortTable"], mp["MortAdj"] = codes[k % 2], adjs[k % len(adjs)]
with open(f"{tmp}/inforce.csv", "w", newline="") as f:
    w = csv.DictWriter(f, fieldnames=list(mps[0].keys()), lineterminator="\n")
    w.writeheader()
    w.writerows(mps)
open(f"{tmp}/layout.yaml", "w").write(open(f"{MODEL}/inforce/actuarigo_standard.yaml").read().replace(
    "\nattributes:\n", "\nattributes:\n  mort_table: {column: MortTable}\n  mort_adj: {column: MortAdj}\n", 1))
open(f"{tmp}/basis.yaml", "w").write(
    f"extends: {MODEL}/liability_assumptions.yaml\nmortality:\n  table:\n"
    f"    - {{mort_table: LT, sex: male, value: {tmp}/light_male.csv}}\n"
    f"    - {{mort_table: LT, value: {tmp}/light_female.csv}}\n"
    f"    - {{value: {root}/tables/USA_Mortality/2015_preneed_basic_alb.csv}}\n"
    "  scalar: {from_inforce: mort_adj, default: 1.0}\n")
open(f"{tmp}/projection.yaml", "w").write(
    "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"
    f"  - {{name: attributes, product: preneed, inforce: {tmp}/inforce.csv, inforce_layout: {tmp}/layout.yaml, assumptions: {tmp}/basis.yaml}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-reserves", "none", "-nonforfeiture", "none",
                "-financials", "none", "-seriatim", "-out", f"{tmp}/out"]), cwd=root, check=True, capture_output=True)
go = {r["id"]: r for r in csv.DictReader(open(f"{tmp}/out/attributes/policy_summary.csv"))}
worst = 0.0
for mp in mps:
    scalar = float(mp["MortAdj"]) if mp["MortAdj"] else 1.0
    worst = max(worst, check(mp, go, LT if mp["MortTable"] == "LT" else T, scalar))
    if float(go[mp["id"]]["mortality_scalar"]) != scalar:  # the scalar Go read from the record
        print(f'{mp["id"]}: Go mortality_scalar {go[mp["id"]]["mortality_scalar"]}, the record gives {scalar}   <-- MISMATCH')
        worst = math.inf
print(f"in-force attribute records: {len(go)}   max abs difference vs Go: {worst:.2e}")
gate(worst, "in-force attribute records")

# --- the lapse at the horizon: 10 years, a cash value of a share of face, lapse_at_horizon --
CV_SHARES = [0.05, 0.10, 0.15, 0.20, 0.25, 0.30, 0.35, 0.40, 0.45, 0.50, 0.55, 0.60]
tmp = mkdtemp()
open(f"{tmp}/basis.yaml", "w").write(f"extends: {MODEL}/liability_assumptions.yaml\nlapse_at_horizon: true\n"
                                     f"cash_values:\n  pct_of_face: {{by_policy_year: {CV_SHARES}}}\n")
open(f"{tmp}/projection.yaml", "w").write(
    "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"
    f"  - {{name: horizon, product: preneed, inforce: {MODEL}/modelpoints.csv, "
    f"inforce_layout: {MODEL}/inforce/actuarigo_standard.yaml, assumptions: {tmp}/basis.yaml}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-reserves", "none", "-nonforfeiture", "none",
                "-financials", "none", "-seriatim", "-out", f"{tmp}/out"]), cwd=root, check=True, capture_output=True)
go = {r["id"]: r for r in csv.DictReader(open(f"{tmp}/out/horizon/policy_summary.csv"))}
check.paid = 0.0
worst = max(check(mp, go, H=120, cv=CV_SHARES) for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")))
print(f"lapse at the horizon records: {len(go)}   paid at the horizon {check.paid:.2f}   max abs difference vs Go: {worst:.2e}")
gate(worst, "lapse at the horizon records")

# --- a limited death benefit: a premium refund then a share of face, by policy month --
LIMIT = [(6, 1.00, 1.10, True), (12, 0.35, 1.00, False), (24, 0.75, 1.00, False)]  # (to_month, face_share, premiums_multiple, lesser)
tmp = mkdtemp()
cell = {"id": "GI10_M60", "plan_code": "GI10", "sex": "M", "issue_age": "60", "issue_date": "2025-11-01", "face": "5000", "face_growth": "0.00",
        "policy_count": "1", "premium_mode": "monthly", "pay_years": "10", "modal_premium": "60.00", "rop": "N", "rop_years": "", "rop_interest": "",
        "graded": "N", "graded_pcts": "", "coverage_years": "", "coverage_to_age": "", "uw_class": "standard", "smoker": "nonsmoker", "cohort": "test"}
with open(f"{tmp}/inforce.csv", "w", newline="") as f:
    w = csv.DictWriter(f, fieldnames=list(cell), lineterminator="\n")
    w.writeheader()
    w.writerow(cell)
periods = ", ".join(f"{{to_month: {m}, face_share: {s}, premiums_multiple: {k}" + (", pays: lesser}" if lesser else "}") for m, s, k, lesser in LIMIT)
open(f"{tmp}/basis.yaml", "w").write(f"extends: {MODEL}/liability_assumptions.yaml\n"
                                     f"limited_death_benefit:\n  - {{plan: GI10, value: {{periods: [{periods}]}}}}\n  - {{value: none}}\n")
open(f"{tmp}/projection.yaml", "w").write(
    "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"
    f"  - {{name: limit, product: preneed, inforce: {tmp}/inforce.csv, "
    f"inforce_layout: {MODEL}/inforce/actuarigo_standard.yaml, assumptions: {tmp}/basis.yaml}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-reserves", "none", "-nonforfeiture", "none",
                "-financials", "none", "-seriatim", "-out", f"{tmp}/out"]), cwd=root, check=True, capture_output=True)
go = {r["id"]: r for r in csv.DictReader(open(f"{tmp}/out/limit/policy_summary.csv"))}
worst = check(cell, go, limit=LIMIT)
print(f"limited death benefit records: {len(go)}   max abs difference vs Go: {worst:.2e}")
gate(worst, "limited death benefit records")

# Shipped inputs and reserve paths (supplements all historical cells above).
from _lib.preneed_raw import run as raw_preneed
raw_preneed(root, MODEL)
