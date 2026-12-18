"""Independent check of extended term insurance (ETI).

Writes a lapse-on copy of the liability assumptions with every premium-paying lapse taking
extended term insurance (eti_election 1, eti_mortality_scalar 1.25; reduced paid-up is not
supported, SPEC_V2),
runs the Go engine with it, then recomputes every test record of the model folder's modelpoints.csv
independently from the method as written and compares the ETI columns (elections, policies and
amounts in force, deaths, expiries), the death benefits, surrenders and maturities, the month-end
cash value in force, and the line's ETI policies in force at the end.

The method, per month, for the lapses electing ETI (premium-paying, not single pay):
  - net cash value = CV at the month-end (the SNFL minimum: 1980 CSO ALB, 4.5%, UDD, face growth
    guaranteed, as independent_surrenders.py); amount = the face (no loans);
  - the death benefit follows the face pattern from the lapse: amount x face(j) / face(lapse) on
    death in month j (the face grows), so a group's amount is kept in units of the face at the
    projection start, U = amount / (face(lapse) / face(0));
  - the period: the longest whole number of months n with the NSP at the month-end of term
    insurance paying face(j) / face(0) in month j for n months (mid-month deaths, the same table
    and rate) at most CV / U;
    beyond the NSP of term to the table's end (a growing face's cash value can be), cover to the
    end, and the excess buys nothing (a pure endowment there is worth nothing, the table ending at
    q = 1);
  - ETI policies die at the experience q x 1.25 (annual, then monthly by a constant force),
    surrender at the paid-up lapse rate (paid_up_lapse, extended term's) for their cash value
    (U x the NSP of the term left, linear between the start and the end of the month at TAU), and
    leave at the end of their period; they pay no premiums and incur the per-policy expense.
A lapse whose cash value buys no whole month of cover takes the cash value.
Preneed's return of premium and grading are its limited death benefit (limited_death_benefit, SPEC_L2),
converted from the records' rop, rop_years and graded_pcts: the premiums are refunded with no interest
(rop_interest is not read), and an ETI policy's death in the limited period pays its amount x the
period's face_share (the graded share, 1 past the grading while the refund runs, 0 in a refund-only
year), the full amount after it.

Two runs: base (50 years) and horizon, the same basis over 10 years with lapse_at_horizon: true
(C1): every original and ETI policy still in force at the end of the last month lapses then,
paid its month-end value (the cash value, the ETI groups' term NSP), in
that month's surrenders; the cash value in force and the ETI policies in force at the end are 0.
Usage, from the repo root: python3 check/independent_eti.py ."""
import csv, sys, os, subprocess, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import one_sex  # noqa: E402
from _lib.tables import decrement_rows
from _lib.paid import effective_issue, face_at_start  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
LAPSE, PU_LAPSE, ETI, ETI_SCALAR = [0.08, 0.05, 0.03], [0.02], 1, 1.25
TAU = 0.5
# Largest absolute difference: the detail is written to 10 decimals, the summaries to 6.
TOL = 1e-6


def gate(worst, what):
    """Exits non-zero, printing FAIL, when worst is above the tolerance."""
    if not worst <= TOL:
        print(f"FAIL {what}: max abs difference vs Go {worst:.2e} is above the tolerance {TOL:g}")
        sys.exit(1)


# --- the lapse-on basis with ETI ------------------------------------------------------
tmp = mkdtemp()
src = open(f"{MODEL}/liability_assumptions.yaml").read()
src = src.replace("lapse:\n  rates_by_policy_year: []", f"lapse:\n  rates_by_policy_year: {LAPSE}", 1)
src = src.replace("paid_up_lapse:\n  rates_by_policy_year: []", f"paid_up_lapse:\n  rates_by_policy_year: {PU_LAPSE}", 1)
src += f"\neti_election: {ETI}\neti_mortality_scalar: {ETI_SCALAR}\n"
src = src.replace("../tables/", f"{root}/tables/")
assert f"eti_election: {ETI}" in src and f"rates_by_policy_year: {LAPSE}" in src and f"rates_by_policy_year: {PU_LAPSE}" in src


def engine(name, basis_src, years):
    """Runs the Go engine on the basis over years years; returns the line's output folder."""
    open(f"{tmp}/{name}.yaml", "w").write(basis_src)
    open(f"{tmp}/projection_{name}.yaml", "w").write(
        f"valuation_date: 2026-01-31\nhorizon_years: {years}\ntime_step: monthly\nlines_of_business:\n"
        f"  - {{name: {name}, product: preneed, inforce: {MODEL}/modelpoints.csv, "
        f"inforce_layout: {MODEL}/inforce/actuarigo_standard.yaml, assumptions: {tmp}/{name}.yaml}}\n")
    subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection_{name}.yaml", "-out", f"{tmp}/out", "-detail", "all"]),
                   cwd=root, check=True, capture_output=True)
    return f"{tmp}/out/{name}"

# --- tables ------------------------------------------------------------------------
def su(p):
    rows = list(csv.reader(open(p)))[1:]
    return ({int(r[0]): [float(x) for x in r[1:11]] for r in rows}, {int(r[0]) + 10: float(r[11]) for r in rows})
EXP = {"M": su(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "male")), "F": su(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "female"))}
cso = decrement_rows(f"{root}/tables/USA_Mortality/1980_cso_ultimate_alb.csv", sex_columns=True)[1:]
CSO = {"M": [float(r[1]) for r in cso], "F": [float(r[2]) for r in cso]}
STEP = {"single": 12, "annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}
start = dt.date(2026, 2, 1); VAL = start - dt.timedelta(days=1)
rate = lambda tbl, py: tbl[min(py - 1, len(tbl) - 1)] if tbl else 0.0
monthly = lambda a: 1 - (1 - a) ** (1 / 12)


def snfl(mp):
    """The SNFL minimum cash value at policy month k, and the NSP of term insurance of 1 from
    policy month k for n months, on 1980 CSO ALB at 4.5%, UDD, mid-month deaths."""
    x = int(mp["issue_age"]); sex = mp["sex"]; g = float(mp["face_growth"] or 0); P = float(mp["modal_premium"])
    pay = int(mp["pay_years"]); step = STEP[mp["premium_mode"]]; per_year = 12 // step
    single = mp["premium_mode"] == "single" or pay <= 1
    rop = mp["rop"] == "Y"; ry = int(mp["rop_years"] or 0); ri = 0.0  # no interest: the limited death benefit's
    graded = mp["graded"] == "Y"; pcts = [float(p) for p in mp["graded_pcts"].split("|")] if graded else []
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    dur0 = (start.year - issue.year) * 12 + start.month - issue.month - (start.day < issue.day)
    K = (100 - x) * 12; v = (1 + 0.045) ** (-1 / 12)
    due = lambda k: k < pay * 12 and k % step == 0
    q, db, face = [], [], []
    for k in range(K):
        qa = CSO[sex][x + k // 12]; j = k % 12
        q.append(min(1.0, (qa / 12) / (1 - j * qa / 12)) if 1 - j * qa / 12 > 0 else 1.0)
        f = face_at_start(mp, VAL) * (1 + g) ** ((k - dur0) / 12); face.append(f)
        py = k // 12 + 1
        b = f * (pcts[py - 1] if graded and py <= len(pcts) else 1.0)
        if rop and py <= ry:
            amt = sum(P * (1 + ri) ** ((k + 0.5 - m) / 12) for m in range(k + 1) if due(m))
            b = max(b, amt) if graded else amt
        db.append(b)
    surv = [1.0]
    for k in range(K): surv.append(surv[-1] * (1 - q[k]))
    pvb = lambda frm, ben: sum(surv[k] / surv[frm] * q[k] * ben[k] * v ** (k - frm + 0.5) for k in range(frm, K))
    pvp = lambda frm: sum(surv[k] / surv[frm] * v ** (k - frm) / per_year for k in range(frm, min(K, pay * 12)) if k % step == 0)
    A = pvb(0, db); an = 1.0 if single else pvp(0)
    avg = sum(face[12 * y] for y in range(10) if 12 * y < K) / 10
    ap = (A + 0.01 * avg + 1.25 * min(A / an, 0.04 * avg)) / an
    cvs = {}
    # Past the table's end (q = 1) a policy still in force on its experience table holds the face:
    # a death is certain on the valuation basis.
    face_at = lambda k: face_at_start(mp, VAL) * (1 + g) ** ((k - dur0) / 12)
    def cv(k):
        if k >= K: return face_at(k)
        if k not in cvs:
            cvs[k] = max(0.0, pvb(k, db) - (0.0 if single else ap * pvp(k)))
        return cvs[k]
    def cv_after(k):  # just after policy month k's premium: its adjusted premium installment is paid
        if k >= K or single or not due(k): return cv(k)
        return max(0.0, pvb(k, db) - ap * pvp(k) + ap / per_year)
    # Term NSP from month k for n months of a benefit following the face pattern (face(k) / face at
    # the projection start): prefix sums of the PV at issue of a death in each month.
    c = [0.0]
    for k in range(K): c.append(c[-1] + surv[k] * q[k] * v ** (k + 0.5) * (1 + g) ** ((k - dur0) / 12))
    pv0 = lambda k: surv[k] * v ** k
    term = lambda k, n: (c[min(k + n, K)] - c[k]) / pv0(k) if k < K and n > 0 and pv0(k) > 0 else 0.0
    def share(k):  # the limited death benefit's face_share in policy month k (from 0): 1 outside its periods
        py = k // 12 + 1
        if graded:
            return pcts[py - 1] if py <= len(pcts) else 1.0
        return 0.0 if rop and py <= ry else 1.0
    return dict(K=K, dur0=dur0, single=single, pay=pay, due=due, cv=cv, cv_after=cv_after, term=term, share=share)


def period(V, k, value):
    """Months of cover value buys at month k: the longest n with term(k, n) <= value, at most to K."""
    n = V["K"] - k
    if value >= V["term"](k, n) * (1 - 1e-12): return n  # within rounding of the term to the end: all of it
    lo, hi = 0, n  # term(k, lo) <= value < term(k, hi)
    while hi - lo > 1:
        mid = (lo + hi) // 2
        if V["term"](k, mid) <= value: lo = mid
        else: hi = mid
    return lo


def check(mp, det, n, months=600, horizon=False):
    """Recalculates one record (n policies) over months months and returns (largest difference from
    Go, values checked, ETI at the end); with horizon, every policy left at the end lapses then."""
    V = snfl(mp); cv, term = V["cv"], V["term"]
    sel, ult = EXP[mp["sex"]]; x = int(mp["issue_age"]); dur0 = V["dur0"]; g = float(mp["face_growth"] or 0)
    lives = 1.0
    groups = {}  # expiry policy month -> [lives, amount]
    worst = 0.0; checks = 0
    for t in range(months):
        m = dur0 + t; py = m // 12 + 1
        qa = 1.0 if x + py - 1 > max(ult) else sel[x][py - 1] if py <= 10 else ult[x + py - 1]  # q is 1 past the table
        qm, wm, wpu = monthly(qa), monthly(rate(LAPSE, py)), monthly(rate(PU_LAPSE, py))
        qe = monthly(1.0 if qa >= 1 else min(1.0, qa * ETI_SCALAR))  # the table's end survives the scalar
        face = face_at_start(mp, VAL) * (1 + g) ** (t / 12)
        d = lives * qm; lp = (lives - d) * wm
        c_eom = cv(m + 1); c_tau = (1 - TAU) * V["cv_after"](m) + TAU * c_eom  # a premium month's lapses blend from after it
        paying = not V["single"] and m + 1 < V["pay"] * 12
        # ETI policies in force at the start of the month.
        w = (1 + g) ** (t / 12)  # the face pattern now, per unit of the face at the projection start
        e_in = sum(gr[0] for gr in groups.values()); e_amt = sum(gr[1] for gr in groups.values()) * w
        e_deaths = e_in * qe; e_db = e_amt * qe * V["share"](m); e_surr = 0.0; e_exp = 0.0
        for exp in list(groups):
            gl, ga = groups[exp]
            val = lambda k: ga * term(k, exp - k) if exp > k else 0.0
            e_surr += (1 - qe) * wpu * ((1 - TAU) * val(m) + TAU * val(m + 1))
            stay = (1 - qe) * (1 - wpu)
            groups[exp] = [gl * stay, ga * stay]
            if m + 1 >= exp:
                e_exp += groups.pop(exp)[0]
        # This month's lapses electing ETI.
        ee = 0.0
        if paying and c_eom > 0:
            U = face / w  # the amount in units of the face pattern
            k = m + 1; nm = period(V, k, c_eom / U)
            if k + nm > m + 1:
                ee = lp * ETI
                groups.setdefault(k + nm, [0.0, 0.0])
                groups[k + nm][0] += ee; groups[k + nm][1] += ee * U
        r = det[t]
        db = d * float(r["death_benefit_per_policy"]) + e_db
        surr = (lp - ee) * c_tau + e_surr
        lives -= d + lp
        e_cv = sum(ga * term(m + 1, exp - m - 1) for exp, (gl, ga) in groups.items())
        if horizon and t == months - 1:  # the lapse at the horizon: every policy left, for its month-end value
            surr += lives * c_eom + e_cv
            lives, e_cv, groups = 0.0, 0.0, {}
        pairs = [(e_in, "eti_in_force"), (e_amt, "eti_amount_in_force"), (e_deaths, "eti_deaths"), (e_exp, "eti_expiries"),
                 (ee, "eti_elections"), (db, "death_benefits"), (surr, "surrenders"),
                 (lives * c_eom + e_cv, "cash_value_inforce_eom")]
        for a, key in pairs:
            worst = max(worst, abs(n * a - float(r[key]))); checks += 1
    return worst, checks, sum(gr[0] for gr in groups.values())


for name, basis_src, years, horizon in [("preneed", src, 50, False), ("horizon", src + "\nlapse_at_horizon: true\n", 10, True)]:
    out = engine(name, basis_src, years)
    worst = 0.0; checks = 0; end_eti = 0.0; paid = 0.0
    summ = {r["id"]: r for r in csv.DictReader(open(f"{out}/policy_summary.csv"))}
    for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")):
        det = list(csv.DictReader(open(f"{out}/{mp['id']}_cashflows.csv")))
        if "eti_elections" not in det[0]:
            if not (mp["premium_mode"] == "single" or int(mp["pay_years"]) <= 1):
                print(f"FAIL {mp['id']}: no ETI columns in the detail"); sys.exit(1)
            continue
        n = float(summ[mp["id"]]["policy_count"])
        w, c, e = check(mp, det, n, 12 * years, horizon); worst = max(worst, w); checks += c; end_eti += n * e
        paid += float(det[-1]["surrenders"])
        print(f'{mp["id"]:18} ETI elections {sum(float(r["eti_elections"]) for r in det):9.6f}  in force at end {n * e:.6f}')
    agg = {r["group"]: r for r in csv.DictReader(open(f"{out}/aggregate_summary.csv"))}
    worst = max(worst, abs(end_eti - float(agg["ALL"]["end_eti_in_force"]))); checks += 1
    print(f"{name}: {checks} values checked, {paid:.2f} surrendered in the last month; max abs difference vs Go: {worst:.2e}")
    gate(worst, f"extended term insurance ({name})")
