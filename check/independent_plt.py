"""Independent check of post-level term (projection/plt.go, projection/premium.go, assumptions/plt.go).

Runs the Go engine on the post-level term fixture (the model folder's liability_assumptions_term_plt.yaml and
modelpoints_term_plt.csv; the every_jump line on modelpoints_term_plt_every_jump.csv)
three ways, with monthly detail for every record:
  A  the fixture as written: ART fee and modal factors, the SOA study jump ratio
     (per_1000_excluding_fee), the shock lapse table as the policy year's total (total_year),
     cohort deterioration with an excess lapse reference; the every_jump line beside it;
  B  the jump ratio on gross annual premiums, the table's rates in addition to the base lapse
     (excess), static deterioration;
  C  flat_multiple deterioration, the rest as A;
  H  A over 2 years with a cash value of a share of face by policy year in the level term (CV_SHARES,
     0 from its end) and lapse_at_horizon: true (C1): the policies left at the end of the last month
     lapse then (in its lapses), paid their cash value at the month-end, in its surrenders (with the
     month's lapses' cash value at TAU, linear between the start and the end of the month);
  S  A with the mortality scalar by issue age (1.0 to 44, 1.5 above): the policy's rates take its
     issue age's scalar, the deterioration comparator and each cohort group the scalar of the band
     the age at the jump (the group's age at its lapse) falls in, as for a life issued then;
  L  B with the linear shock lapse in place of the table (shock_lapse_per_jump_ratio 0.10,
     shock_lapse_max 0.60), on the every_jump line too: min(0.60, 0.10 x (r - 1)) at r > 1, else 0.
Then, with no code shared with the engine, it recomputes every month of every record from the raw
tables and the YAML, and compares the in force, deaths, lapses, shock lapses, expiries, premiums,
death benefits, the annual q, the deterioration factor, the jump ratio and the ART rate, and each
record's jump ratio, shock lapse, expense/commission/surrender PVs, opening reserve and every monthly
PV reserve. Reserves use direct sums of independently derived future net outgo, preserving negative
values and paying the terminal horizon surrender at month-end.

The method, per record, with L the level term in months, E the end of cover ((plt_to_age - issue
age) x 12), x the attained age, P the level modal premium, F the face, fee the ART policy fee:
  - q = table(issue age, policy year) x scalar(issue age) x (1 - 0.01)^(calendar year - 2015), monthly
    1 - (1 - q)^(1/12); base lapse w by plan and policy year, monthly the same way;
  - premiums at the start of each mode date: P in the level term; from L, (ART(x) x F / 1000 + fee)
    x the mode's factor;
  - the jump at each anniversary m from L: first, A/C ART(x) / ((P / factor - fee) x 1000 / F),
    B the premiums as paid, (ART(x) x F / 1000 + fee) x factor x payments a year / (P x payments
    a year); later, A/C ART(x) / ART(x - 1), B the ART annual premiums with the fee;
  - the shock rate: none at a jump ratio of 1 or below; else the table at the jump, linear between
    points, flat above the last, and from an implicit point at ratio 1 (0 for B's excess, the
    base lapse w for A/C's total) to the first; A/C as the year's total,
    s = max(0, 1 - (1 - total) / (1 - w)), w the base lapse of the year ending at the jump;
    B the rate itself; at the first jump only, or every jump on the every_jump line; applied at
    the month-end before the jump to the lives left after that month's deaths and lapses;
  - deterioration of the persisters' q from L: B static q + s e max(0, q - q_sel) / (1 - s),
    q_sel = q(age at the jump, years since the jump + 1), as issued at that age; C q x the multiple of the post-level
    year (the last repeating, ended by a 1); A cohort: reverter groups r_j (relative to the
    persisters), the first s e / (1 - s) at the jump. Keep those opening ratios fixed through
    each post-level year; recompute q_p = q + sum r_j max(0, q - q_sel,j) at every calendar
    month and multiply monthly persister and selected-life survival separately. At the next
    anniversary r_j becomes r_j x selected survival / persister survival; at each
    year-end the base lapse w above the reference w_ref, and a later jump's shock s', lapse
    selectively: keep = (1 - w) / (1 - w_ref) x (1 - s'), r_j / keep, and a new group
    e (1 - keep) / keep, select from then; all capped at 1;
  - survivors at E expire; from E nothing is in force and no ART rate shows (art_rate_per_1000 0);
    PVs at the discount rate, each flow at mid-month.
Then return of premium term (D), on records written here (the A basis, no post-level term): 20-year
ROP term paid at expiry (rop_paid_on blank, term's default, and expiry with rop_interest and
rop_pct) and on death (the preneed form). Premiums paid accumulate monthly at rop_interest,
acc = acc x (1 + i)^(1/12) + premium, from issue; on death the benefit is the face (expiry) or, in
policy years up to rop_years, acc to mid-month (death); the survivors at the end of cover receive
acc to the end of its last month x rop_pct (expiry), inside the surrenders (run with no
nonforfeiture basis: no cash values).
Usage, from the repo root: python3 check/independent_plt.py ."""
import csv, sys, os, re, subprocess, datetime as dt, math
import yaml
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.tables import decrement_rows
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.paid import effective_issue  # noqa: E402

from _lib.model import engine as engine_cmd, paths as model_paths, write_with_reserve_method  # noqa: E402
from _lib import costitems as cost  # noqa: E402
root, MODEL = model_paths()
cfg = MODEL
TOL = 1e-6  # relative (absolute below 1): the detail is written to 10 decimals, the summaries to 6
YEARS = 50
start = dt.date(2026, 2, 1)
TAU = 0.5
FLAT = [2.0, 1.6, 1.3, 1.0]
CV_SHARES = [0.01, 0.02, 0.03, 0.04, 0.05, 0.06, 0.07, 0.08, 0.09, 0.10]  # H: the cash value's share of face by policy year
H_YEARS = 2


def gate(worst, what):
    if not worst <= TOL:
        print(f"FAIL {what}: max relative difference vs Go {worst:.2e} is above the tolerance {TOL:g}")
        sys.exit(1)


def diff(a, b):
    assert math.isfinite(a) and math.isfinite(b), ('nonfinite', a, b)
    return abs(a - b) / max(1.0, abs(b))


# --- the fixture ------------------------------------------------------------------
src = open(f"{cfg}/liability_assumptions_term_plt.yaml").read()
base_src = open(f"{cfg}/liability_assumptions_term.yaml").read()
BASE = yaml.safe_load(base_src)

def fail_hook(kind, value, traceback):
    print(f'FAIL post-level term: {kind.__name__}: {value}', file=sys.stderr)
    sys.__excepthook__(kind, value, traceback)
sys.excepthook = fail_hook
DISCOUNT = float(BASE['discount_rate'])
IMPROVE = float(BASE['mortality']['improvement']['rate'])
BASE_YEAR = int(BASE['mortality']['improvement']['base_year'])

def rule(value, mp):
    if not isinstance(value, list) or not value or not isinstance(value[0], dict):
        return value
    for r in value:
        assert set(r) <= {'plan', 'value'}, ('unsupported rule selector', r)
        if all(mp['plan_code'] == v for k, v in r.items() if k == 'plan'):
            return r['value']
    raise AssertionError(f"unmatched rule {mp['id']}")

LAPSE = {plan: rule(BASE['lapse']['rates_by_policy_year'], {'plan_code': plan}) for plan in ('T10', 'T20')}

def exempt_term(mp):
    nf = yaml.safe_load(open(f'{cfg}/nonforfeiture/preneed_us_snfl.yaml'))['term_without_cash_values']
    years = int(mp['coverage_years'])
    assert years <= nf['max_years'] and int(mp['issue_age']) + years < nf['expiring_before_age']
    assert int(mp['pay_years']) >= years and float(mp['face_growth']) == 0
    assert mp['rop'] == 'N' and mp['graded'] == 'N', 'unsupported nonexempt PLT cash values'


def complete(rows, mp, dur0, horizon_paid=0):
    """Raw expense outgo and direct prospective PVs, never engine cash-flow columns."""
    for t, row in enumerate(rows):
        m = dur0 + t
        py = m // 12 + 1
        n, premium = row['inforce_bom'], row['premiums']
        inflation = (1 + cost.expense_inflation(BASE)) ** (t / 12)
        acq = premium * cost.expense(BASE, 'acquisition', 'premium') if py == 1 else 0
        if m == 0:
            acq += n * (cost.expense(BASE, 'acquisition', 'per_policy') * inflation + cost.expense(BASE, 'acquisition', 'per_1000_face') * float(mp['face']) / 1000)
        row['acquisition_expenses'] = acq
        row['expenses'] = n * cost.expense(BASE, 'maintenance', 'per_policy') / 12 * inflation + premium * cost.expense(BASE, 'maintenance', 'premium') + acq
        rate = rule(cost.commission(BASE, 'premium', 'first'), mp) if py == 1 else at(cost.commission(BASE, 'premium', 'renewal', []), py - 2)
        row['commissions'] = premium * rate
        row.setdefault('surrenders', 0.0)
    v = (1 + DISCOUNT) ** (-1 / 12)
    flows = [r['death_benefits'] + r['surrenders'] + r['expenses'] + r['commissions'] - r['premiums'] for r in rows]
    # Shock exits receive no surrender payment; regular lapses receive cash value.
    # Only the final horizon surrender is paid at month-end; ordinary surrenders are at tau.
    timed = [f * v ** TAU for f in flows]
    timed[-1] += horizon_paid * (v - v ** TAU)
    opening = math.fsum(f * v ** j for j, f in enumerate(timed))
    for t, row in enumerate(rows):
        row['reserve_eom'] = math.fsum(timed[j] * v ** (j - t - 1) for j in range(t + 1, len(rows)))
    return opening

def summary_outgo(rows, horizon_paid=0):
    v = (1 + DISCOUNT) ** (-1 / 12)
    pv = {f'pv_{key}': math.fsum(r[key] * v ** (t + TAU) for t, r in enumerate(rows))
          for key in ('premiums', 'death_benefits', 'surrenders', 'expenses', 'commissions')}
    pv['pv_surrenders'] += horizon_paid * (v ** len(rows) - v ** (len(rows) - 1 + TAU))
    pv['pv_total_outgo'] = sum(pv[f'pv_{key}'] for key in ('death_benefits', 'surrenders', 'expenses', 'commissions'))
    pv['pv_outgo_less_premiums'] = pv['pv_total_outgo'] - pv['pv_premiums']
    return pv


def read_csv(path, required):
    with open(path) as f:
        rd = csv.DictReader(f)
        assert rd.fieldnames and set(required) <= set(rd.fieldnames), (path, 'schema', required)
        assert len(rd.fieldnames) == len(set(rd.fieldnames)), (path, 'duplicate columns')
        rows = list(rd)
    assert rows and all(None not in r and None not in r.values() for r in rows), (path, 'empty/malformed')
    return rows

def compare_detail(det, want):
    assert len(det) == len(want), ('month count', len(det), len(want))
    worst = 0.0
    for t, (g, w) in enumerate(zip(det, want)):
        assert int(g['month']) == t + 1, ('month sequence', t, g['month'])
        for k, wv in w.items():
            gv = float(g[k])
            assert math.isfinite(gv) and math.isfinite(wv), (t, k, 'nonfinite')
            worst = max(worst, diff(gv, wv))
    return worst

ART = {}
for sex, rates in re.findall(r"\{sex: (male|female),\s+value: \{start_age: 45, rates: \[([^\]]*)\]\}\}", src):
    ART[sex[0].upper()] = [float(r) for r in rates.split(",")]
FEE = float(re.search(r"art_policy_fee_annual: ([\d.]+)", src).group(1))
FACTORS = {k: float(v) for k, v in re.findall(r"(annual|semiannual|quarterly|monthly): ([\d.]+)", re.search(r"art_modal_factors: \{([^}]*)\}", src).group(1))}
TABLE = [(float(a), float(b)) for a, b in re.findall(r"\[([\d.]+), ([\d.]+)\]", re.search(r"shock_lapse_by_jump_ratio: (\[.*\])", src).group(1))]
EFF = float(re.search(r"deterioration_effectiveness: ([\d.]+)", src).group(1))
REF = [float(r) for r in re.search(r"excess_lapse_reference: \[([^\]]*)\]", src).group(1).split(",")]
assert "jump_ratio_basis: per_1000_excluding_fee" in src and "shock_lapse_basis: total_year" in src and "deterioration_method: cohort" in src
assert len(ART) == 2 and len(TABLE) >= 2 and "scalar: 1.0" in src  # the S variant replaces it
SCALAR_S = lambda age: 1.0 if age <= 44 else 1.5  # S: the scalar by issue age
LINEAR_L = (0.10, 0.60)  # L: shock_lapse_per_jump_ratio, shock_lapse_max


def table(p):
    rows = decrement_rows(p)[1:]
    return [[float(v) for v in r[1:26]] for r in rows], [float(r[26]) for r in rows]


TABLES = {(s, sm): table(f"{cfg}/plt_tables/made_up_uw_{sx}_{sm}_anb.csv")
          for s, sx in (("M", "male"), ("F", "female")) for sm in ("nonsmoker", "smoker")}


def tq(tbl, issue_age, py):
    sel, ult = tbl
    if py <= 25:
        return sel[min(max(issue_age, 0), len(sel) - 1)][py - 1]
    return ult[min(max(issue_age + py - 1 - 25, 0), len(ult) - 1)]


def q_of(tbl, issue_age, py, cy, sc=lambda age: 1.0):  # sc: the scalar by issue age
    return min(1.0, max(0.0, tq(tbl, issue_age, py) * sc(issue_age) * (1 - IMPROVE) ** (cy - BASE_YEAR)))


def at(lst, i):  # 0-based, the last repeats
    return lst[min(i, len(lst) - 1)] if lst else 0.0


def interp(r, at_one):
    if r <= 1:
        return 0.0
    if TABLE[0][0] > 1 and r < TABLE[0][0]:  # from the implicit point (1, at_one)
        return at_one + (TABLE[0][1] - at_one) * (r - 1) / (TABLE[0][0] - 1)
    if r <= TABLE[0][0]:
        return TABLE[0][1]
    if r >= TABLE[-1][0]:
        return TABLE[-1][1]
    for (a, x), (b, y) in zip(TABLE, TABLE[1:]):
        if a <= r <= b:
            return x + (y - x) * (r - a) / (b - a)


monthly = lambda a: 1 - (1 - a) ** (1 / 12)
PPY = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}


def cal_year(dur0, m):
    k = start.month - 1 + (m - dur0)
    return start.year + k // 12


# --- one record -----------------------------------------------------------------------
def project(mp, variant, every_jump, months=YEARS * 12, horizon=None, sc=lambda age: 1.0, linear=None):
    exempt_term(mp)
    x, F, n = int(mp["issue_age"]), float(mp["face"]), float(mp["policy_count"])
    P, mode, plan = float(mp["modal_premium"]), mp["premium_mode"], mp["plan_code"]
    tbl = TABLES[(mp["sex"], mp["smoker"])]
    art = ART[mp["sex"]]
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), (start - dt.timedelta(days=1)))
    dur0 = (start.year - issue.year) * 12 + start.month - issue.month - (start.day < issue.day)
    L, E = int(mp["coverage_years"]) * 12, (int(mp["plt_to_age"]) - x) * 12
    ppy, step = PPY[mode], 12 // PPY[mode]
    study = variant in ("A", "C")
    W = lambda py: at(LAPSE[plan], py - 1)
    ART_at = lambda m: art[x + m // 12 - 45] if m >= L else 0.0

    def jump(m):
        if m < L or m >= E or (m - L) % 12:
            return 0.0, False
        now = ART_at(m)
        if m == L:
            if study:
                return now / ((P / FACTORS[mode] - FEE) * 1000 / F), True
            return (now * F / 1000 + FEE) * FACTORS[mode] * ppy / (P * ppy), True
        prev = ART_at(m - 12)
        if study:
            return now / prev, False
        return (now * F / 1000 + FEE) / (prev * F / 1000 + FEE), False

    def shock(m):  # the shock at the jump at policy month m (on the lives at the end of m - 1)
        r, first = jump(m)
        if r <= 1 or not (first or every_jump):
            return 0.0
        if linear:
            return min(linear[1], linear[0] * (r - 1))
        if not study:
            return interp(r, 0.0)
        w = W((m - 1) // 12 + 1)
        return max(0.0, 1 - (1 - interp(r, w)) / (1 - w))

    s1 = shock(L)
    age_jump = x + L // 12
    # cohort groups by post-level year: [ratio, from month, age at from]
    cohort = []
    if variant == "A":
        groups = [[s1 * EFF / (1 - s1), L, age_jump]] if 0 < s1 < 1 else []
        for y in range((E - L) // 12):
            cohort.append([g[:] for g in groups])
            m = L + 12 * y
            persister_survival = 1.0
            selected_survival = [1.0 for g in groups]
            for duration in range(m, m + 12):
                cy = cal_year(dur0, duration)
                q = q_of(tbl, x, duration // 12 + 1, cy, sc)
                qs = [q_of(tbl, g[2], (duration - g[1]) // 12 + 1, cy, sc) for g in groups]
                qp = min(1.0, q + sum(g[0] * max(0.0, q - s) for g, s in zip(groups, qs)))
                persister_survival *= 1 - monthly(qp)
                for j, s in enumerate(qs):
                    selected_survival[j] *= 1 - monthly(s)
            if persister_survival == 0:
                # No future persisters remain. Retain finite diagnostic ratios.
                cohort.extend([[g[:] for g in groups] for _ in range(y + 1, (E - L) // 12)])
                break
            for g, survival in zip(groups, selected_survival):
                g[0] *= survival / persister_survival
            nxt = m + 12
            if nxt >= E:
                continue
            w, wr = W(m // 12 + 1), at(REF, y)
            keep = (1 - w) / (1 - wr) if w > wr else 1.0
            if every_jump:
                keep *= 1 - shock(nxt)
            if keep < 1:
                for g in groups:
                    g[0] /= keep
                groups.append([EFF * (1 - keep) / keep, nxt, x + nxt // 12])

    def q_persist(m, cy):
        q = q_of(tbl, x, m // 12 + 1, cy, sc)
        if m < L:
            return q, 1.0
        y = (m - L) // 12
        if variant == "B":
            qs = q_of(tbl, age_jump, y + 1, cy, sc)
            qp = q if s1 <= 0 else min(1.0, q + s1 * EFF * max(0.0, q - qs) / (1 - s1))
        elif variant == "C":
            mult = 1.0
            for i, v in enumerate(FLAT):
                if v == 1 or i == y:
                    mult = v
                    break
            else:
                mult = FLAT[-1]
            qp = min(1.0, q * mult)
        else:
            qp = q
            for r, frm, age in cohort[y]:
                qp += r * max(0.0, q - q_of(tbl, age, (m - frm) // 12 + 1, cy, sc))
            qp = min(1.0, qp)
        return qp, (qp / q if q > 0 else 1.0)

    lives, paid = n, 0.0
    rows = []
    v = (1 + DISCOUNT) ** (-1 / 12)
    pv_prem = pv_db = 0.0
    # The cash value per policy at policy month k (the horizon run): the share for the policy year of
    # the month just ended, 0 from the end of the level term.
    cvf = lambda k: F * at(horizon, max(k - 1, 0) // 12) if horizon and k < L else 0.0
    for t in range(months):
        m = dur0 + t
        if m >= E:
            rows.append(dict(inforce_bom=0, deaths=0, lapses=0, shock_lapses=0, expiries=0, premiums=0, death_benefits=0,
                             art_rate_per_1000=0))  # no ART premium after the cover ends
            continue
        cy = cal_year(dur0, m)
        py = m // 12 + 1
        q, det = q_persist(m, cy)
        qm, wm = monthly(q), monthly(W(py))
        due = m % step == 0
        prem = 0.0
        if due:
            prem = P if m < L else (ART_at(m) * F / 1000 + FEE) * FACTORS[mode]
        d = lives * qm
        lp = (lives - d) * wm
        sh = (lives - d - lp) * shock(m + 1)
        exp_ = lives - d - lp - sh if m + 1 == E else 0.0
        r = dict(inforce_bom=lives, deaths=d, lapses=lp + sh, shock_lapses=sh, expiries=exp_, premiums=lives * prem,
                 death_benefits=d * F, qx_annual=q, mortality_deterioration=det, jump_ratio=jump(m + 1)[0], art_rate_per_1000=ART_at(m))
        r['surrenders'] = lp * ((1 - TAU) * (F * at(horizon, m // 12) if horizon and m < L else 0.0) + TAU * cvf(m + 1))
        if horizon and t == months - 1:  # the lapse at the horizon: every policy left, for its cash value then
            left = lives - d - lp - sh - exp_
            r["lapses"] += left
            paid = left * cvf(m + 1)
            r["surrenders"] = lp * ((1 - TAU) * (F * at(horizon, m // 12) if horizon and m < L else 0.0) + TAU * cvf(m + 1)) + paid
            lives -= left
        rows.append(r)
        disc = v ** (t + TAU)
        pv_prem += r["premiums"] * disc
        pv_db += r["death_benefits"] * disc
        lives -= d + lp + sh + exp_
    for t, row in enumerate(rows):
        row['cash_value_per_policy_eom'] = cvf(dur0 + t + 1)
    opening = complete(rows, mp, dur0, paid)
    return dict(rows=rows, opening_reserve=opening, dur0=dur0, jump=jump(L)[0], shock=s1, pv_premiums=pv_prem, pv_death_benefits=pv_db, paid=paid)


# --- run the engine -------------------------------------------------------------------
tmp = mkdtemp()
layout = f"{cfg}/inforce/actuarigo_term_plt.yaml"
variants = {
    "A": src,
    "B": src.replace("jump_ratio_basis: per_1000_excluding_fee", "jump_ratio_basis: gross_annual")
            .replace("shock_lapse_basis: total_year", "shock_lapse_basis: excess")
            .replace("deterioration_method: cohort", "deterioration_method: static")
            .replace("  excess_lapse_reference:", "  # excess_lapse_reference:"),
    "C": src.replace("deterioration_method: cohort", "deterioration_method: flat_multiple\n  flat_multiple: " + str(FLAT))
            .replace("  excess_lapse_reference:", "  # excess_lapse_reference:"),
    "H": src + f"\nlapse_at_horizon: true\ncash_values:\n  pct_of_face: {{by_policy_year: {CV_SHARES}}}\n",
    "S": src.replace("  scalar: 1.0\n", "  scalar:\n    - {issue_age: [0, 44], value: 1.0}\n    - {value: 1.5}\n"),
}
variants["L"] = re.sub(r"  shock_lapse_by_jump_ratio: \[.*\]\n",
                       f"  shock_lapse_per_jump_ratio: {LINEAR_L[0]}\n  shock_lapse_max: {LINEAR_L[1]}\n", variants["B"])
assert variants["S"] != src and "shock_lapse_by_jump_ratio" not in variants["L"]
worst_all = 0.0
records_checked = 0
negative_reserves = 0
mutation_probes = 0
checked = 0
horizon_paid = 0.0
for name, text in variants.items():
    assert name == "A" or text != src
    d = f"{tmp}/{name}"
    os.makedirs(d)
    # The variant in its own folder, its relative paths made absolute (the model folder is never
    # written to).
    open(f"{d}/basis.yaml", "w").write(text.replace("extends: liability_assumptions_term.yaml", f"extends: {cfg}/liability_assumptions_term.yaml")
                                       .replace("value: plt_tables/", f"value: {cfg}/plt_tables/"))
    every = open(f"{cfg}/liability_assumptions_term_plt_every_jump.yaml").read().replace(
        "extends: liability_assumptions_term_plt.yaml", f"extends: {d}/basis.yaml")
    open(f"{d}/basis_every.yaml", "w").write(every)
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: 2026-01-31\nhorizon_years: {H_YEARS if name == 'H' else YEARS}\ntime_step: monthly\ncash_flow_timing: {TAU}\nlines_of_business:\n"
        f"  - {{name: plt, product: term, inforce: {cfg}/modelpoints_term_plt.csv, inforce_layout: {layout}, assumptions: {d}/basis.yaml}}\n"
        f"  - {{name: every, product: term, inforce: {cfg}/modelpoints_term_plt_every_jump.csv, inforce_layout: {layout}, assumptions: {d}/basis_every.yaml}}\n")
    subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", write_with_reserve_method(f"{d}/projection.yaml"), "-out", f"{d}/out", "-detail", "all"]),
                   cwd=root, check=True, capture_output=True)
    for line, csvf, every_jump in (("plt", "modelpoints_term_plt.csv", False), ("every", "modelpoints_term_plt_every_jump.csv", True)):
        raw = read_csv(f"{cfg}/{csvf}", ['id', 'face', 'policy_count'])
        sr = read_csv(f"{d}/out/{line}/policy_summary.csv", ['id', 'opening_reserve'])
        summary = {r['id']: r for r in sr}
        assert len(summary) == len(sr) == len(raw) and set(summary) == {r['id'] for r in raw}, 'record completeness'
        for mp in raw:
            if name == "H":
                want = project(mp, "A", every_jump, H_YEARS * 12, CV_SHARES)
            elif name == "S":
                want = project(mp, "A", every_jump, sc=SCALAR_S)
            elif name == "L":
                want = project(mp, "B", every_jump, linear=LINEAR_L)
            else:
                want = project(mp, name, every_jump)
            got = summary[mp["id"]]
            records_checked += 1
            negative_reserves += sum(r['reserve_eom'] < 0 for r in want['rows'])
            worst = 0.0
            assert int(got["duration_months_at_start"]) == want["dur0"], mp["id"]
            for k, w in (("plt_jump_ratio", want["jump"]), ("plt_shock_lapse", want["shock"]),
                         ("opening_reserve", want["opening_reserve"]), ("pv_premiums", want["pv_premiums"]), ("pv_death_benefits", want["pv_death_benefits"])):
                worst = max(worst, diff(float(got[k]), w))
            for key, value in summary_outgo(want['rows'], want['paid']).items():
                worst = max(worst, diff(float(got[key]), value))
            det = read_csv(f"{d}/out/{line}/{mp['id']}_cashflows.csv", ['month', 'reserve_eom', *want['rows'][0]])
            worst = max(worst, compare_detail(det, want['rows']))
            checked += sum(len(w) for w in want['rows'])
            # Both reserve surfaces must reject a material mutation through the same comparator.
            assert diff(float(got['opening_reserve']) + max(1, abs(want['opening_reserve'])) * .1,
                        want['opening_reserve']) > TOL
            mutated = [dict(r) for r in det]
            mutated[0]['reserve_eom'] = str(want['rows'][0]['reserve_eom'] + max(1, abs(want['rows'][0]['reserve_eom'])) * .1)
            assert compare_detail(mutated, want['rows']) > TOL
            mutation_probes += 2
            if name == "H":
                horizon_paid += want["paid"]
            print(f"{name} {mp['id']:16s} jump {want['jump']:8.4f} shock {want['shock']:.4f} "
                  f"pv premiums {want['pv_premiums']:16.2f} pv deaths {want['pv_death_benefits']:16.2f}  max rel diff {worst:.1e}")
            worst_all = max(worst_all, worst)

# --- D: return of premium term ------------------------------------------------------------
ROP_HEAD = "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,plt_to_age,rop_paid_on,rop_pct"
ROP_ROWS = [
    "ROP20_M40_A,T20,M,40,2014-03-01,100000,0.00,100,annual,20,500.00,Y,,,N,,20,,standard,nonsmoker,made_up,,,",
    "ROP20_F35_M,T20,F,35,2020-07-01,250000,0.00,60,monthly,20,45.00,Y,20,0.02,N,,20,,standard,smoker,made_up,,expiry,0.9",
    "ROP20_M45_D,T20,M,45,2016-01-01,100000,0.00,80,annual,20,600.00,Y,20,0.01,N,,20,,standard,nonsmoker,made_up,,death,",
]


def project_rop(mp):
    x, F, n = int(mp["issue_age"]), float(mp["face"]), float(mp["policy_count"])
    P, step = float(mp["modal_premium"]), 12 // PPY[mp["premium_mode"]]
    tbl = TABLES[(mp["sex"], mp["smoker"])]
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), (start - dt.timedelta(days=1)))
    dur0 = (start.year - issue.year) * 12 + start.month - issue.month - (start.day < issue.day)
    cover = int(mp["coverage_years"])
    E, pay = cover * 12, int(mp["pay_years"] or cover) * 12
    expiry = mp["rop_paid_on"] in ("", "expiry")  # blank: term's default
    ry = cover if expiry and not mp["rop_years"] else int(mp["rop_years"])
    interest = mp["rop_interest"] or ("0" if expiry else "")
    g = (1 + float(interest)) ** (1 / 12)
    pct = float(mp["rop_pct"] or 1)
    prem = lambda m: P if m < pay and m % step == 0 else 0.0
    acc = 0.0
    for m in range(dur0):
        acc = acc * g + prem(m)
    lives, rows = n, []
    for t in range(YEARS * 12):
        m = dur0 + t
        if m >= E:
            rows.append(dict(inforce_bom=0, deaths=0, lapses=0, expiries=0, premiums=0, death_benefits=0, surrenders=0))
            continue
        py = m // 12 + 1
        acc = acc * g + prem(m)
        q = q_of(tbl, x, py, cal_year(dur0, m))
        d = lives * monthly(q)
        lp = (lives - d) * monthly(at(LAPSE[mp["plan_code"]], py - 1))
        db = F if expiry or py > ry else acc * g ** 0.5
        exp_ = lives - d - lp if m + 1 == E else 0.0
        rows.append(dict(inforce_bom=lives, deaths=d, lapses=lp, expiries=exp_, premiums=lives * prem(m), death_benefits=d * db,
                         surrenders=exp_ * acc * g * pct if expiry else 0.0, rop_amount=acc * g ** 0.5, death_benefit_per_policy=db))
        lives -= d + lp + exp_
    opening = complete(rows, mp, dur0)
    return rows, opening


d = f"{tmp}/D"
os.makedirs(d)
open(f"{d}/rop.csv", "w").write(ROP_HEAD + "\n" + "\n".join(ROP_ROWS) + "\n")
open(f"{d}/layout.yaml", "w").write(open(layout).read() + "  rop_paid_on:     {column: rop_paid_on}\n  rop_pct:         {column: rop_pct}\n")
open(f"{d}/projection.yaml", "w").write(
    f"valuation_date: 2026-01-31\nhorizon_years: {YEARS}\ntime_step: monthly\ncash_flow_timing: {TAU}\nlines_of_business:\n"
    f"  - {{name: rop, product: term, inforce: {d}/rop.csv, inforce_layout: {d}/layout.yaml, assumptions: {cfg}/liability_assumptions_term_plt.yaml}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", write_with_reserve_method(f"{d}/projection.yaml"), "-out", f"{d}/out", "-detail", "all",
                "-nonforfeiture", "none"]), cwd=root, check=True, capture_output=True)
for mp in csv.DictReader(open(f"{d}/rop.csv")):
    records_checked += 1
    want, opening = project_rop(mp)
    det = read_csv(f"{d}/out/rop/{mp['id']}_cashflows.csv", ['month', 'reserve_eom', *want[0]])
    summary = read_csv(f"{d}/out/rop/policy_summary.csv", ['id', 'opening_reserve'])
    assert len(summary) == len(ROP_ROWS) and len({r['id'] for r in summary}) == len(ROP_ROWS), 'ROP record completeness'
    assert {r['id'] for r in summary} == {r.split(',')[0] for r in ROP_ROWS}, 'ROP record IDs'
    got = next(r for r in summary if r['id'] == mp['id'])
    worst = max(compare_detail(det, want), diff(float(got['opening_reserve']), opening))
    for key, value in summary_outgo(want).items():
        worst = max(worst, diff(float(got[key]), value))
    checked += sum(len(w) for w in want)
    paid = sum(float(r["surrenders"]) for r in det)
    print(f"D {mp['id']:16s} return of premium paid {paid:16.2f}  max rel diff {worst:.1e}")
    worst_all = max(worst_all, worst)
print(f"H: {horizon_paid:.2f} paid at the horizon")
assert records_checked == sum(len(read_csv(f'{cfg}/{f}', ['id'])) for f in ('modelpoints_term_plt.csv', 'modelpoints_term_plt_every_jump.csv')) * len(variants) + len(ROP_ROWS)
assert negative_reserves > 0, 'negative reserve coverage'
print(f'Coverage: {records_checked} case-records; {negative_reserves} negative monthly reserves; {mutation_probes} reserve mutation probes')
gate(worst_all, "post-level term")
print(f"PASS post-level term and return of premium term: {checked} values, max relative difference {worst_all:.1e}")
