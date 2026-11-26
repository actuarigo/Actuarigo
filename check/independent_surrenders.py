"""Independent check of surrenders and SNFL cash values.

Writes a lapse-on copy of the liability assumptions, runs the Go engine with
it, then recomputes every test record independently from the method as
written (direct prospective sums for cash values; a straightforward monthly
projection) and compares PVs, end in-force, cash values, adjusted premiums,
the cash value in force at month-ends, and the PV of future net cash flows
reserve (recomputed as direct sums of each policy's own monthly flows at the
reserve discount rate).

Every cash flow is paid at TAU = 0.5 of its month (cash_flow_timing):
surrenders take the cash value at TAU, linear between the values at the start
and the end of the month, while the cash value in force uses the month-end
values. Reduced paid-up is not supported (SPEC_V2): every lapse takes the cash
value (extended term is independent_eti.py's).

Assumes the shipped bases otherwise (5% discount, $10 expense, 1980 CSO ALB
at 4.5% nonforfeiture, UDD, face growth guaranteed; pv_cash_flows reserves).

Then the modified-premium cells (the model folder's modelpoints_wl_modprem.csv) on the
same lapse-on basis with the FE_MOD5 scale (x1.6 from policy year 6) or each
record's own schedule. The SNFL basis takes no modified premiums, so their cash
value is the fixture's cash value table (share of face, linear between
year-ends from 0 at issue).
Premiums and ROP amounts (no interest: preneed's limited death benefit, SPEC_L2) are rebuilt
from the schedule; the adjusted premium
is not checked for them.

Then a few cells of the model folder's modelpoints.csv (NF_CELLS) again under each of the SNFL
basis' optional conventions: death_benefit_timing end_of_month and
end_of_policy_year (deaths in policy year y discounted from the end of y),
and premium_annuity annual (NLP and the adjusted premium on an annuity-due of
1 a year on each anniversary a premium falls due; between anniversaries an
annual payer owes no adjusted premium until the next one, and a policy paying
more often owes the instalments of the year's adjusted premium still due in
the year, ap x their number / payments a year: the modal fraction).

Then every cell of the model folder's modelpoints.csv with lapse.on_due_date: before_premium: in a month a
premium falls due, its lapses pay none of it and are paid the cash value at the start of the
month. Then the same on a pct_of_face table held for each policy year (interpolate: false), where
the start of an anniversary month already has the new year's share: the cash value paid on a
lapse is also checked month by month (round-1 audit nf-01, fixed by SPEC_F1d).

Last, the lapse at the horizon (lapse_at_horizon: true, C1) on the lapse-on basis over 10 years:
every policy still in force at the end of the last month lapses then (in its lapses), paid the
cash value at the month-end, discounted a full month (v^(t+1), in the PV of surrenders and the
reserves before it); none is in force at the end.
Usage, from the repo root: python3 check/independent_surrenders.py . [model folder]"""
import csv, re, sys, os, subprocess, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import one_sex  # noqa: E402
from _lib.tables import decrement_rows
from _lib.paid import effective_issue, face_at_start  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
LAPSE = [0.08, 0.05, 0.03]
# Largest absolute difference: the policy summary is written to 6 decimals, so
# its values carry a rounding of up to 5e-7.
TOL = 1e-6


def gate(worst, what):
    """Exits non-zero, printing FAIL, when worst is above the tolerance."""
    if not worst <= TOL:
        print(f"FAIL {what}: max abs difference vs Go {worst:.2e} is above the tolerance {TOL:g}")
        sys.exit(1)
TAU = 0.5        # cash_flow_timing

# --- run the Go engine with lapses on --------------------------------------
def preneed_only(tmp, basis, inforce="modelpoints.csv", layout="actuarigo_standard.yaml", name="preneed", years=50):
    """A projection YAML with one line, preneed, on the given liability basis."""
    p = f"{tmp}/projection_{name}.yaml"
    open(p, "w").write(f"valuation_date: 2026-01-31\nhorizon_years: {years}\ntime_step: monthly\nlines_of_business:\n"
                       f"  - {{name: {name}, product: preneed, inforce: {MODEL}/{inforce}, "
                       f"inforce_layout: {MODEL}/inforce/{layout}, assumptions: {basis}}}\n")
    return p

tmp = mkdtemp()
src = open(f"{MODEL}/liability_assumptions.yaml").read()
# The pv_cash_flows reserve is at the basis' own discount_rate (the reserve file takes none).
RES_RATE = float(re.search(r"^discount_rate:\s*([-+0-9.eE]+)", src, re.M).group(1))
src = src.replace("lapse:\n  rates_by_policy_year: []", f"lapse:\n  rates_by_policy_year: {LAPSE}", 1)
src = src.replace("../tables/", f"{root}/tables/")
assert f"rates_by_policy_year: {LAPSE}" in src
open(f"{tmp}/basis.yaml", "w").write(src)
open(f"{tmp}/reserves.yaml", "w").write("method: pv_cash_flows\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", preneed_only(tmp, f"{tmp}/basis.yaml"), "-reserves", f"{tmp}/reserves.yaml",
                "-out", f"{tmp}/out", "-detail", "all"]),
               cwd=root, check=True, capture_output=True)
out = f"{tmp}/out/preneed"

# The modified-premium run: the same basis with the scale and a cash value table.
SCALE = {"FE_MOD5": [1.0, 1.0, 1.0, 1.0, 1.0, 1.6]}
CV_TABLE = [0, 0.02, 0.05, 0.09, 0.13, 0.17, 0.21, 0.25, 0.29, 0.33, 0.37, 0.41, 0.45, 0.49, 0.53, 0.57, 0.61,
            0.65, 0.69, 0.73, 0.77, 0.81, 0.85, 0.89, 0.93, 0.97, 1.0]
scale = "".join(f"    - {{plan: {k}, value: {v}}}\n" for k, v in SCALE.items())
# Its own death benefit limit (wl_modprem.yaml's, SPEC_L2): the base's reads attributes the modprem layout lacks.
mod_src = src[:src.index("\nlimited_death_benefit:")] + "\n" if "\nlimited_death_benefit:" in src else src
open(f"{tmp}/basis_modprem.yaml", "w").write(mod_src + f"premium:\n  scale_by_policy_year:\n{scale}    - {{value: [1.0]}}\n"
                                             f"cash_values:\n  pct_of_face: {{by_policy_year: {CV_TABLE}, interpolate: true}}\n"
                                             "limited_death_benefit:\n  - {plan: FE_MOD5, rop_flag: Y, value: {periods: [{to_month: 120, face_share: 0, premiums_multiple: 1}]}}\n  - {value: none}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection",
                preneed_only(tmp, f"{tmp}/basis_modprem.yaml", "modelpoints_wl_modprem.csv", "actuarigo_modprem.yaml", "modprem"),
                "-reserves", f"{tmp}/reserves.yaml", "-out", f"{tmp}/out", "-detail", "all"]),
               cwd=root, check=True, capture_output=True)
out_mod = f"{tmp}/out/modprem"

# --- tables ------------------------------------------------------------------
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
# The SNFL basis' optional conventions (death_benefit_timing, premium_annuity): the shipped
# defaults, changed for the runs at the end.
NF = dict(timing="mid_month", annual=False)
# lapse.on_due_date: before_premium (the last run): a premium month's lapses pay none of it and
# take the values at the start of the month.
BEFORE = False
# lapse_at_horizon (the last run): every policy left at the end of the last of MONTHS months lapses
# then, paid its month-end values.
HORIZON, MONTHS = False, 600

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

def valuation(mp, i_rate):
    """Cash-value style quantities on a 1980 CSO / UDD basis at i_rate."""
    x = int(mp["issue_age"]); sex = mp["sex"]; g = float(mp["face_growth"])
    prem = premium_of(mp); pay = int(mp["pay_years"]); step = STEP[mp["premium_mode"]]
    per_year = 12 // step; single = mp["premium_mode"] == "single" or pay <= 1
    rop = mp["rop"] == "Y"; ry = int(mp["rop_years"] or 0); ri = 0.0  # no interest: preneed's limited death benefit (SPEC_L2)
    graded = mp["graded"] == "Y"; pcts = [float(p) for p in mp["graded_pcts"].split("|")] if graded else []
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    dur0 = (start.year - issue.year) * 12 + start.month - issue.month - (start.day < issue.day)
    K = (100 - x) * 12; v = (1 + i_rate) ** (-1 / 12)
    due = lambda k: k < pay * 12 and k % step == 0
    q, db, face = [], [], []
    for k in range(K):
        qa = CSO[sex][x + k // 12]; j = k % 12
        q.append(min(1.0, (qa / 12) / (1 - j * qa / 12)) if 1 - j * qa / 12 > 0 else 1.0)
        f = face_at_start(mp, VAL) * (1 + g) ** ((k - dur0) / 12); face.append(f)
        py = k // 12 + 1
        b = f * (pcts[py - 1] if graded and py <= len(pcts) else 1.0)
        if rop and py <= ry:
            amt = sum(prem(m) * (1 + ri) ** ((k + 0.5 - m) / 12) for m in range(k + 1) if due(m))
            b = max(b, amt) if graded else amt
        db.append(b)
    surv = [1.0]
    for k in range(K): surv.append(surv[-1] * (1 - q[k]))
    # When a death in month k is paid, in months from the start of month frm.
    paid = {"mid_month": lambda k, frm: k - frm + 0.5, "end_of_month": lambda k, frm: k - frm + 1,
            "end_of_policy_year": lambda k, frm: (k // 12 + 1) * 12 - frm}[NF["timing"]]
    pvb = lambda frm, ben: sum(surv[k] / surv[frm] * q[k] * ben[k] * v ** paid(k, frm) for k in range(frm, K))
    if NF["annual"]:  # 1 a year on each anniversary in the premium period
        pvp = lambda frm, years: sum(surv[k] / surv[frm] * v ** (k - frm) for k in range(frm, min(K, years * 12)) if k % 12 == 0)
    else:
        pvp = lambda frm, years: sum(surv[k] / surv[frm] * v ** (k - frm) / per_year for k in range(frm, min(K, years * 12)) if k % step == 0)
    return dict(K=K, dur0=dur0, single=single, pay=pay, due=due, pvb=pvb, pvp=pvp, db=db, face=face, per_year=per_year)

def snfl(mp):
    V = valuation(mp, 0.045)
    A = V["pvb"](0, V["db"]); an = 1.0 if V["single"] else V["pvp"](0, V["pay"])
    avg = sum(V["face"][12 * y] for y in range(10) if 12 * y < V["K"]) / 10
    E = 0.01 * avg + 1.25 * min(A / an, 0.04 * avg); ap = (A + E) / an
    # Past the table's end (q = 1) a policy still in force on its experience table holds the face:
    # a death is certain on the valuation basis.
    face_at = lambda k: face_at_start(mp, VAL) * (1 + float(mp["face_growth"])) ** ((k - V["dur0"]) / 12)
    def cv(k, after=False):
        """The minimum cash value at the start of policy month k: before its premium, or just after it
        (after): the month's adjusted premium instalment, ap a year (ap on the anniversary for an
        annual payer when annual), is no longer to come. With annual, a policy paying more often
        also owes, within a year, the instalments of the year's ap still due in it."""
        if k >= V["K"]: return face_at(k)
        fut = 0.0 if V["single"] else ap * V["pvp"](k, V["pay"])
        step = 12 // V["per_year"]
        modal_annual = NF["annual"] and not V["single"] and V["per_year"] > 1
        y0 = k - k % 12  # the anniversary starting the policy year of month k
        if modal_annual and k != y0 and y0 < V["pay"] * 12:  # the year's instalments still due
            fut += ap * sum(1 for d in range(k, y0 + 12) if d % step == 0) / V["per_year"]
        if after and not V["single"] and k < V["pay"] * 12:
            if modal_annual or not NF["annual"]:
                fut -= ap / V["per_year"] if k % step == 0 else 0.0
            elif k % 12 == 0:
                fut -= ap
        return max(0.0, V["pvb"](k, V["db"]) - fut)
    nsp = lambda k: V["pvb"](k, V["face"]) if k < V["K"] else face_at(k)
    return ap, cv, nsp, V

def table_cv(mp, V):
    """The cash value table's value per policy at policy month k: face x the share, linear between
    year-ends from 0 at issue."""
    tab = lambda y: CV_TABLE[min(y, len(CV_TABLE)) - 1] if y > 0 else 0.0
    def cv(k):
        y = k // 12
        return face_at_start(mp, VAL) * (1 + float(mp["face_growth"])) ** ((k - V["dur0"]) / 12) * (tab(y) + (k / 12 - y) * (tab(y + 1) - tab(y)))
    return cv

def held_cv(mp, V):
    """A pct_of_face table without interpolate: the policy year's share x the face at the point,
    the share held for the whole policy year, the start of its first month included.
    (start, end): the value at the
    start of policy month k, and at its end."""
    share = lambda k: HELD_TABLE[min(k // 12, len(HELD_TABLE) - 1)]  # the share of policy month k's year
    face = lambda k: face_at_start(mp, VAL) * (1 + float(mp["face_growth"])) ** ((k - V["dur0"]) / 12)
    return (lambda k: share(k) * face(k)), (lambda k: share(k) * face(k + 1))

def check(mp, out, summ, modified, held=False):
    """Recalculates one record and returns (largest difference from Go, values checked). modified:
    on the interpolated cash value table (CV_TABLE); held: on HELD_TABLE, held for each policy year."""
    worst = 0.0; checks = 0
    ap, cv, nsp, V = snfl(mp)
    cv_after = lambda k: cv(k, True)  # a lapse in a premium month blends from the value just after it
    if modified:
        cv = table_cv(mp, V)
        cv_after = cv  # a % of face table: the same either side of the premium
    if held:
        start_of, end_of = held_cv(mp, V)
        cv = start_of  # the opening cash value: at the start of the first projected month
        cv_after = start_of  # a % of face table: the same either side of the premium
    det = list(csv.DictReader(open(f"{out}/{mp['id']}_cashflows.csv")))
    sel, ult = EXP[mp["sex"]]; x = int(mp["issue_age"]); dur0 = V["dur0"]
    prem = premium_of(mp); g = float(mp["face_growth"]); v = 1.05 ** (-1 / 12)
    n = float(summ[mp["id"]]["policy_count"])  # Go's totals are for all the record's policies
    lives = 1.0
    pv = dict(prem=0.0, death=0.0, exp=0.0, surr=0.0)
    paid_end = 0.0  # the lapse at the horizon's payment, per policy of the record
    for t in range(MONTHS):
        m = dur0 + t; py = m // 12 + 1
        gone = n * lives < 1e-9  # no policy in force at the start of the month: no per-policy values
        q = 1.0 if x + py - 1 > max(ult) else sel[x][py - 1] if py <= 10 else ult[x + py - 1]  # q is 1 past the table
        qm, wm = monthly(q), monthly(rate(LAPSE, py))
        d = lives * qm; lp = (lives - d) * wm
        c_eom = end_of(m) if held else cv(m + 1)
        c_start = cv_after(m) if V["due"](m) and not BEFORE else cv(m)
        c_tau = (1 - TAU) * c_start + TAU * c_eom
        before = BEFORE and V["due"](m)
        c_lapse = cv(m) if before else c_tau
        if V["due"](m): pv["prem"] += (lives - lp if before else lives) * prem(m) * v ** (t + TAU)
        db_pp = float(det[t]["death_benefit_per_policy"])  # contractual benefit (checked elsewhere)
        pv["death"] += d * db_pp * v ** (t + TAU)
        pv["exp"] += lives * 10 / 12 * v ** (t + TAU)
        pv["surr"] += lp * c_lapse * v ** (t + TAU)
        lives -= d + lp
        if HORIZON and t == MONTHS - 1:  # every policy left lapses at the month-end, for its month-end values
            paid_end = lives * c_eom
            pv["surr"] += paid_end * v ** (t + 1)
            worst = max(worst, abs(n * (lp + lives) - float(det[t]["lapses"]))); checks += 1
            lives = 0.0
        if t in (0, 11, 30, 59, 61, 200, MONTHS - 1):  # month-end cash value in force
            worst = max(worst, abs(n * lives * c_eom - float(det[t]["cash_value_inforce_eom"]))); checks += 1
            worst = max(worst, abs((0.0 if gone else c_eom) - float(det[t]["cash_value_per_policy_eom"]))); checks += 1
    # PV reserve: each month's net outgo at TAU, summed directly (no
    # recursion) at the reserve rate.
    vr = (1 + RES_RATE) ** (-1 / 12)
    f = lambda r, k: float(r[k])
    def outgo(r):
        return (-(f(r, "premiums") - f(r, "commissions") - f(r, "premium_expenses") - f(r, "premium_tax") - f(r, "acquisition_expenses"))
                + f(r, "death_benefits") + f(r, "maintenance_expenses") + f(r, "surrenders") + f(r, "annuity_payments")) * vr ** TAU
    flows = [outgo(r) for r in det]
    flows[-1] += n * paid_end * (vr - vr ** TAU)  # the lapse at the horizon is paid at the month-end
    reserve = lambda t0: sum(x * vr ** (s - t0) for s, x in enumerate(flows) if s >= t0)  # value at the start of month t0
    for t in (0, 11, 30, 59, 61, 200, MONTHS - 1):
        if t < MONTHS:
            worst = max(worst, abs(reserve(t + 1) - float(det[t]["reserve_eom"]))); checks += 1
    s = summ[mp["id"]]
    pairs = [(n * pv["prem"], "pv_premiums"), (n * pv["death"], "pv_death_benefits"), (n * pv["exp"], "pv_expenses"),
             (n * pv["surr"], "pv_surrenders"), (n * lives, "end_inforce"),
             (n * cv(dur0), "opening_cash_value_total"), (ap, "adjusted_premium"), (reserve(0), "opening_reserve")]
    if modified or held:
        pairs.remove((ap, "adjusted_premium"))  # the SNFL's, on a level premium: not this record's cash value
    errs = [abs(a - float(s[k])) for a, k in pairs]
    worst = max(worst, *errs); checks += len(errs)
    print(f'{mp["id"]:18} PV surrenders {pv["surr"]:9.4f}  opening CV {cv(dur0):9.4f}  AP {ap:8.4f}')
    return worst, checks

worst = 0.0; checks = 0
summ = {r["id"]: r for r in csv.DictReader(open(f"{out}/policy_summary.csv"))}
for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")):
    w, c = check(mp, out, summ, False); worst = max(worst, w); checks += c
print(f"{checks} values checked with lapses on; max abs difference vs Go: {worst:.2e}")
gate(worst, "lapses on")

worst = 0.0; checks = 0
summ = {r["id"]: r for r in csv.DictReader(open(f"{out_mod}/policy_summary.csv"))}
for mp in csv.DictReader(open(f"{MODEL}/modelpoints_wl_modprem.csv")):
    w, c = check(mp, out_mod, summ, True); worst = max(worst, w); checks += c
print(f"modified premiums: {checks} values checked with lapses on; max abs difference vs Go: {worst:.2e}")
gate(worst, "modified premiums")

# --- the SNFL basis' optional conventions ------------------------------------
NF_CELLS = {"A1_M50_G2", "MP3A_M50", "MP5M_M50_GR_ROP5", "MP3Q_M60_MIDYR", "MP3A_F65_PAIDUP"}
nf_src = open(f"{MODEL}/nonforfeiture/preneed_us_snfl.yaml").read().replace("../../tables/", f"{root}/tables/")
for name, opts in [("end_of_month", dict(timing="end_of_month", annual=False)),
                   ("end_of_policy_year", dict(timing="end_of_policy_year", annual=False)),
                   ("annual", dict(timing="mid_month", annual=True))]:
    NF.update(opts)
    nf = f"{tmp}/nf_{name}.yaml"
    open(nf, "w").write(nf_src + f"death_benefit_timing: {opts['timing']}\npremium_annuity: {'annual' if opts['annual'] else 'modal'}\n")
    subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", preneed_only(tmp, f"{tmp}/basis.yaml", name=f"nf_{name}"),
                    "-reserves", f"{tmp}/reserves.yaml", "-nonforfeiture", nf, "-out", f"{tmp}/out", "-detail", "all"]),
                   cwd=root, check=True, capture_output=True)
    o = f"{tmp}/out/nf_{name}"
    summ = {r["id"]: r for r in csv.DictReader(open(f"{o}/policy_summary.csv"))}
    worst = 0.0; checks = 0
    for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")):
        if mp["id"] not in NF_CELLS: continue
        w, c = check(mp, o, summ, False); worst = max(worst, w); checks += c
    print(f"SNFL {name}: {checks} values checked with lapses on; max abs difference vs Go: {worst:.2e}")
    gate(worst, f"SNFL {name}")

# --- lapse.on_due_date: before_premium -----------------------------------------
NF.update(timing="mid_month", annual=False)
BEFORE = True
src_before = src.replace(f"lapse:\n  rates_by_policy_year: {LAPSE}", f"lapse:\n  on_due_date: before_premium\n  rates_by_policy_year: {LAPSE}", 1)
assert "on_due_date: before_premium" in src_before
open(f"{tmp}/basis_before.yaml", "w").write(src_before)
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", preneed_only(tmp, f"{tmp}/basis_before.yaml", name="before"),
                "-reserves", f"{tmp}/reserves.yaml", "-out", f"{tmp}/out", "-detail", "all"]),
               cwd=root, check=True, capture_output=True)
o = f"{tmp}/out/before"
summ = {r["id"]: r for r in csv.DictReader(open(f"{o}/policy_summary.csv"))}
worst = 0.0; checks = 0
for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")):
    w, c = check(mp, o, summ, False); worst = max(worst, w); checks += c
print(f"lapses before the premium: {checks} values checked with lapses on; max abs difference vs Go: {worst:.2e}")
gate(worst, "lapses before the premium")

# --- before_premium on a pct_of_face table held for the policy year (no interpolate) --------------
# The share steps at each anniversary: a lapse in the anniversary month, before its premium, takes
# the new policy year's share at the start of the month (round-1 audit nf-01). The PVs, the month-end
# cash values and the reserve are checked as in the runs above; the cash value paid on each lapse
# month by month too, so a difference names its month.
HELD_TABLE = [0.02, 0.05, 0.09, 0.13, 0.17, 0.21, 0.25, 0.29, 0.33, 0.37, 0.41, 0.45, 0.49, 0.53, 0.57, 0.61,
              0.65, 0.69, 0.73, 0.77, 0.81, 0.85, 0.89, 0.93, 0.97, 1.0]
open(f"{tmp}/basis_before_held.yaml", "w").write(src_before + f"cash_values:\n  pct_of_face: {{by_policy_year: {HELD_TABLE}, interpolate: false}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", preneed_only(tmp, f"{tmp}/basis_before_held.yaml", name="before_held"),
                "-reserves", f"{tmp}/reserves.yaml", "-out", f"{tmp}/out", "-detail", "all"]),
               cwd=root, check=True, capture_output=True)
o = f"{tmp}/out/before_held"
summ = {r["id"]: r for r in csv.DictReader(open(f"{o}/policy_summary.csv"))}
worst = 0.0; checks = 0
months_off = {}  # record -> (months that differ, of which anniversary months)
for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")):
    w, c = check(mp, o, summ, False, held=True); worst = max(worst, w); checks += c
    if w > TOL:
        print(f"{mp['id']}: PVs, cash values or reserve differ by up to {w:.2e}")
    # The surrender paid each month, per lapse, against the engine's surrenders / lapses.
    V = snfl(mp)[3]
    start_of, end_of = held_cv(mp, V)
    for t, r in enumerate(csv.DictReader(open(f"{o}/{mp['id']}_cashflows.csv"))):
        lapses = float(r["lapses"])
        if lapses <= 1e-9:
            continue
        m = V["dur0"] + t
        want = start_of(m) if V["due"](m) else (1 - TAU) * start_of(m) + TAU * end_of(m)
        got = float(r["surrenders"])
        want *= lapses  # the detail file's values are to 10 decimals: compare the surrenders, not per lapse
        checks += 1
        if abs(got - want) > TOL * max(1.0, abs(want)):
            bad, anniv = months_off.get(mp["id"], (0, 0))
            months_off[mp["id"]] = (bad + 1, anniv + (m % 12 == 0))
            worst = max(worst, abs(got - want))
            if sum(b for b, _ in months_off.values()) <= 5:
                print(f"{mp['id']} month {t + 1} (policy month {m + 1}{', an anniversary month' if m % 12 == 0 else ''}): "
                      f"surrenders {got:.6f}, recomputed {want:.6f} ({lapses:.6f} lapses)")
bad = sum(b for b, _ in months_off.values()); anniv = sum(a for _, a in months_off.values())
print(f"lapses before the premium, held table: {checks} values checked; {bad} months differ ({anniv} of them anniversary months); "
      f"max abs difference vs Go: {worst:.2e}")
gate(worst, "lapses before the premium, held table")

# --- lapse_at_horizon: every policy left at the end of 10 years lapses then ----------------------
BEFORE, HORIZON, MONTHS = False, True, 120
open(f"{tmp}/basis_horizon.yaml", "w").write(src + "\nlapse_at_horizon: true\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", preneed_only(tmp, f"{tmp}/basis_horizon.yaml", name="horizon", years=10),
                "-reserves", f"{tmp}/reserves.yaml", "-out", f"{tmp}/out", "-detail", "all"]),
               cwd=root, check=True, capture_output=True)
o = f"{tmp}/out/horizon"
summ = {r["id"]: r for r in csv.DictReader(open(f"{o}/policy_summary.csv"))}
worst = 0.0; checks = 0
for mp in csv.DictReader(open(f"{MODEL}/modelpoints.csv")):
    w, c = check(mp, o, summ, False); worst = max(worst, w); checks += c
paid = sum(float(r["surrenders"]) for r in csv.DictReader(open(f"{o}/aggregate_cashflows.csv")) if r["group"] == "ALL" and r["month"] == str(MONTHS))
print(f"lapse at the horizon: {checks} values checked, {paid:.2f} surrendered in the last month; max abs difference vs Go: {worst:.2e}")
gate(worst, "lapse at the horizon")
