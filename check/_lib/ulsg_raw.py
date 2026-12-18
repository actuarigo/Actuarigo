"""Raw-input universal life projection for independent checks.

Call configure(root, model) before base_basis/project. No engine output is read.
project(basis, raw_record) returns (duration, 600 monthly rows, summary, opening shadows, status).
This module uses module-level fixture tables; configure once per model per process.
"""
import csv
import datetime as dt
import math
from .tables import by_issue_age_and_year, one_sex
from .tables import decrement_rows
from .paid import effective_issue, paid_months
from . import costitems as cost

VAL = dt.date(2026, 1, 31)
START = dt.date(2026, 2, 1)
N = 600
root = td = None
MORT = COI = SC = None
SGCOI = MINP = None

def configure(repo_root, model):
    """Load raw mortality, COI and surrender tables for one fixture model."""
    global root, td, MORT, COI, SC, SGCOI, MINP
    root, td = str(repo_root), str(model)
    MORT = {s: select_ultimate(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", n))
            for s, n in (("M", "male"), ("F", "female"))}
    COI = select_ultimate(f"{td}/ul_coi_select_ultimate.csv")
    SC = by_issue_age_and_year(f"{td}/ul_sc_per_1000.csv")
    SGCOI = select_ultimate(f"{td}/ulsg_coi.csv")
    MINP = by_issue_age_and_year(f"{td}/ulsg_min_prem.csv")

# --- the basis -----------------------------------------------------------------

# The engine reports no per-policy value once the policy has gone: from the
# first month no policy is in force at its start (below 1e-9, after some
# were), these are 0.
PER_POLICY = ("face", "rop_amount", "death_benefit_per_policy", "cash_value_per_policy_eom", "net_amount_at_risk", "corridor_binding",
              "wx_monthly", "commission_base_per_policy", "pua_cash_value_per_policy_eom")


def clear_gone(rows):
    seen = False
    for r in rows:
        n = r.get("inforce_bom", 0.0) + r.get("rpu_inforce_bom", 0.0) + r.get("certain_inforce_bom", 0.0)
        if n >= 1e-9:
            seen = True
        elif seen:
            for k in r:
                if k in PER_POLICY or (k.startswith("sg_") and k.endswith("_pass")) or k in ("av_exhausted", "holding_guarantee") or \
                        (k.startswith("shadow_") and k.endswith("_value_at_timing")):
                    r[k] = "" if k == "holding_guarantee" else 0.0
            if "_holding" in r:
                r["_holding"] = ""
    return rows

def nlg_tier():
    return dict(name="nlg", kind="shadow", to_age=100, catch_up=True,
                rate=lambda plan, b, t: source(b, ("tenor", 1.0, 0.01), t) if plan == "SGRS" else 0.05,
                bonus_from=11, bonus=0.005, load=[0.10, 0.05], split=None, per1000=[0.05] * 5 + [0.02], fee=7.5, pct=0.001,
                coi_scalar=1.0, coi_add=0.0, neg=None, floored=False)

def base_basis():
    return dict(
        disc=0.05, tau=0.5, infl=0.02,
        lapse=[0.07, 0.06, 0.05, 0.045, 0.04, 0.035, 0.03, 0.03, 0.03, 0.03, 0.025],
        maint=60.0, maint_prem=0.02, maint_av=0.0005, tax=0.0225, acq_pp=250.0, acq_1000=1.5, acq_fy=0.15,
        trail_av=[0, 0.001],
        mort_scalar=lambda mp: 0.80 if mp["uw_class"] == "preferred" else 1.60 if mp["smoker"] == "smoker" else 1.00,
        guarantee=12, stub=("rate", 0.04), issue=("rate", 0.04), renewal=("tenor", 1.0, -0.0125), floor=0.02, ceiling=0.20,
        coi_scalar=lambda mp: 0.85 if mp["uw_class"] == "preferred" else 1.75 if mp["smoker"] == "smoker" else 0.90 if mp["sex"] == "F" else 1.00,
        coi_add=0.0,  # the COI additive, annual per 1 of NAR; the total rate is floored at 0
        # the policy's COI rating (by policy) and flat extra (annual, per 1,000 of NAR), on the account
        # value's and every shadow account's COI (SPEC_40h)
        coi_rating=lambda mp: 1.0, coi_flat=0.0,
        nar_disc=0.0025,
        load=[0.08] * 10 + [0.04], fee=9.0, per1000=[0.07] * 10 + [0.0], me=0.0015,
        pw=lambda plan: [0, 0, 0, 0, 0, 0.03] if plan == "ULPW" else [0] * 11 + [0.04] if plan == "SGWD" else [],
        persist=lambda plan: [1.0, 0.90, 0.85, 0.80] if plan == "ULP" else [1.0],
        stop_age=95, up_to=[0.85, 0.05, 0.05, 0.05, 0.05, 0.02], excess=[0.03, 0.02],
        scen=[(0, 0.05)],
        # the secondary guarantees, in basis order
        annual=False,
        horizon=False,  # lapse_at_horizon
        tiers=[nlg_tier(),
               dict(name="min85", kind="cum", to_age=85, catch_up=True, rate=0.02),
               dict(name="spec", kind="spec", to_age=121, catch_up=False, annual=lambda mp: 1800.0 if mp["sex"] == "F" else 2400.0)],
        zero_lapse=[0.01] * 5 + [0.005], held_scalar=0.8,
        loans=None,    # dict(util, max, charged, credited): policy_loans
        deficit=None, gcoi=None, gload=None, gfee=None, gper1000=None, gme=None)  # guaranteed maximum charges

def loans_basis():
    b = base_basis()
    b["loans"] = dict(util=[0.0], max=0.90, charged=0.06, credited=0.04)  # no new loans (SPEC_V14)
    for t, l in zip(b["tiers"], ["subtract", "void", "ignore"]):
        t["loans"] = l
    return b

def deficit_basis():
    b = base_basis()
    b["deficit"] = 0.03
    return b

def shadow_basis():
    b = base_basis()
    b["tiers"].append(dict(name="fund", kind="shadow", to_age=90, catch_up=True, rate=lambda plan, b, t: 0.04,
                           bonus_from=0, bonus=0.0, load=None, split=([0.35, 0.10], [0.04]), per1000=[0.06], fee=6.0, pct=0.0,
                           coi_scalar=1.2, coi_add=0.0, neg=0.08, floored=True))
    return b

def vm20_ulsg_basis(path, scenarios):
    """US statutory ULSG fixture basis, read from its YAML chain, on the projection's scenarios."""
    return load_fixture_basis(path, scenarios)

# --- tables ----------------------------------------------------------------------
def select_ultimate(p):
    rows = decrement_rows(p)
    sp = len(rows[0]) - 2
    first = int(rows[1][0])
    sel = [[float(x) for x in r[1:1 + sp]] for r in rows[1:]]
    ult = [float(r[1 + sp]) for r in rows[1:]]
    def rate(age, py):
        if py <= sp:
            return sel[min(max(age - first, 0), len(sel) - 1)][py - 1]
        return ult[min(max(age + py - 1 - first - sp, 0), len(ult) - 1)]
    rate.last_age = first + sp + len(ult) - 1
    return rate

def gpt(age):
    """IRC 7702(d) corridor: 2.50 to 40, linear between the published points, 1.00 from 95."""
    pts = [(40, 2.50), (45, 2.15), (50, 1.85), (55, 1.50), (60, 1.30), (65, 1.20), (70, 1.15), (75, 1.05), (90, 1.05), (95, 1.00)]
    age = min(max(age, 0), 95)
    if age <= 40:
        return 2.50
    for (a0, f0), (a1, f1) in zip(pts, pts[1:]):
        if a0 < age <= a1:
            return f0 + (age - a0) / (a1 - a0) * (f1 - f0)

monthly = lambda a: 1 - (1 - a) ** (1 / 12)
by_year = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}
TOL = 1e-9  # a premium test passes when paid >= due - TOL * max(1, due)

from .plumbing import months_between

def scen_rate(b, t):
    r = b["scen"][0][1]
    for time, x in b["scen"]:
        if time <= t:
            r = x
    return r

def source(b, src, t):
    if src[0] == "rate":
        return src[1]
    return src[1] * scen_rate(b, t) + src[2]

def opt_list(s):
    """A | list with blank entries: None for blank."""
    if not s or not s.strip():
        return None
    return [float(x) if x.strip() else None for x in s.split("|")]

class Split:
    """A premium load split at a target premium, as commissions are: the
    up-to-target rate on the premiums paid in the policy year up to it."""
    def __init__(self, upto, excess, target, year, paid):
        self.upto, self.excess, self.target, self.year, self.paid = upto, excess, target, year, paid
    def load(self, py, prem):
        if py != self.year:
            self.year, self.paid = py, 0.0
        up = min(prem, max(self.target - self.paid, 0.0))
        self.paid += prem
        return up * by_year(self.upto, py) + (prem - up) * by_year(self.excess, py)

# --- one policy ------------------------------------------------------------------
def project(b, mp):
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, START)
    PAID = paid_months(issue, VAL)  # the policy months whose premiums were paid before the start
    sex, x, plan = mp["sex"], int(mp["issue_age"]), mp["plan_code"]
    L = float(mp["policy_count"]); P = float(mp["modal_premium"]); av = float(mp["account_value"])
    face = float(mp["face"]); opt = mp["db_option"]; target = float(mp["target_premium"] or 0)
    face0 = face
    sc_face = float(mp["surrender_charge_face"]) if mp["surrender_charge_face"] else face
    tau = b["tau"]; step = STEP[mp["premium_mode"]]; pay = int(mp["pay_years"])
    tc = 0.0  # the contract's steps: at the monthiversary (USL02_1 Phase 2); the exits at tau
    mscalar, cscalar = b["mort_scalar"](mp), b["coi_scalar"](mp)
    rating, flat = b["coi_rating"](mp), b["coi_flat"]
    mature_at = (COI.last_age + 1 - x) * 12
    vnar = (1 + b["nar_disc"]) ** (-1 / 12)
    spec = lambda f, a: f + a if opt == "B" else f
    lost = mp.get("sg_status", "").strip().lower() == "lost"
    tiers = b["tiers"]
    names = [g["name"] for g in tiers]
    shadows = [g for g in tiers if g["kind"] == "shadow"]
    prems = [g for g in tiers if g["kind"] != "shadow"]

    # the guarantees' terms
    minimum = lambda py: by_year(MINP[x], py) * face0 / 1000
    def due_of(g, py):
        if g["kind"] == "cum":
            return minimum(py)
        specified = mp.get("sg_specified_premium", "")
        return float(specified) if specified.strip() else g["annual"](mp)
    pays = lambda dur: dur < pay * 12 and x + dur // 12 < b["stop_age"]  # the planned premium falls due only then
    end = {g["name"]: 12 * (g["to_age"] - x) for g in tiers}
    accrues = lambda g, dur: dur < end[g["name"]]  # the minimum falls due to the guarantee's end, premiums or not
    dead = {n: False for n in names}
    def premium_at(dur):
        if not pays(dur) or dur % step:
            return 0.0
        if mp.get("premium_pattern", "").strip().lower() == "minimum":
            # the premium-based guarantee alive (not ended; from the projection
            # start not lost) that lasts longest, ties to the higher minimum,
            # then the basis order; none alive pays nothing
            alive = [g for g in prems if dur < end[g["name"]] and not (dur >= D and (lost or dead[g["name"]]))]
            if not alive:
                return 0.0
            g = max(alive, key=lambda g: (end[g["name"]], due_of(g, dur // 12 + 1), -prems.index(g)))
            return due_of(g, dur // 12 + 1) / (12 // step)
        return P * by_year(b["persist"](plan), dur // 12 + 1)
    def sh_rate(g, t, dur):  # t < 0: before the projection, at the first month's rate
        r = g["rate"](plan, b, max(t, 0))
        if g["bonus_from"] and dur // 12 + 1 >= g["bonus_from"]:
            r += g["bonus"]
        return r
    def sh_step(g, S, prem, wd, f, dur, r, split):
        py = dur // 12 + 1
        i = (1 + r) ** (1 / 12) - 1
        to, after = (1 + i) ** tc, (1 + i) ** (1 - tc)
        if g["neg"] is not None:
            n = (1 + g["neg"]) ** (1 / 12) - 1
            if S < 0:
                to = (1 + n) ** tc
        on = max(S, 0)  # a negative shadow pays COI on the death benefit only
        nar = max(spec(f, on) * vnar - on, 0.0)
        coi = nar * max((SGCOI(x, py) * g["coi_scalar"] + g["coi_add"] * 1000) * rating + flat, 0.0) / 1000 / 12
        load = split.load(py, prem) if split else prem * by_year(g["load"], py)
        fees = load + max(S, 0) * g["pct"] / 12 + g["fee"] + f * by_year(g["per1000"], py) / 1000
        at = S * to + prem - fees - coi - wd
        if g["neg"] is not None and at < 0:
            after = (1 + n) ** (1 - tc)
        return at, at * after, coi, fees
    # openings: given, or rebuilt from issue with planned premiums
    given_s = opt_list(mp.get("shadow_account_value", ""))
    S, splits = {}, {}
    for k, g in enumerate(shadows):
        if given_s and len(given_s) == len(shadows) and given_s[k] is not None:
            S[g["name"]] = given_s[k]
        elif end[g["name"]] <= D:  # its guarantee ended at or before the start: nothing to rebuild
            S[g["name"]] = 0.0
        else:
            s, sp = 0.0, (Split(*g["split"], target, 1, 0.0) if g["split"] else None)
            for m in range(D):
                _, s, _, _ = sh_step(g, s, premium_at(m), 0.0, face0, m, sh_rate(g, -1, m), sp)
            for m in range(D, PAID):  # the month in progress, paid before the start: its net premium
                p = premium_at(m)
                s += p - (sp.load(m // 12 + 1, p) if sp else p * by_year(g["load"], m // 12 + 1))
            S[g["name"]] = s
        if g["split"]:  # the split in the projection: the premiums paid in the policy year so far
            splits[g["name"]] = Split(*g["split"], target, D // 12 + 1, sum(premium_at(m) for m in range(D // 12 * 12, PAID)))
    opening_shadow = [S[g["name"]] for g in shadows]
    paid, due, grow = {}, {}, {}
    for g in prems:
        r = g.get("rate", 0.0)
        grow[g["name"]] = (1 + r) ** (1 / 12)
        paid[g["name"]] = due[g["name"]] = 0.0
        for m in range(PAID):  # the month in progress's premium if paid before the start; its minimum falls due in month 1
            f = (1 + r) ** ((D - m - tc) / 12)
            paid[g["name"]] += premium_at(m) * f
            if m < D and accrues(g, m):
                due[g["name"]] += due_of(g, m // 12 + 1) / 12 * f
    gp, gd = opt_list(mp.get("sg_premiums_paid", "")), opt_list(mp.get("sg_minimum_due", ""))
    for vals, dst in ((gp, paid), (gd, due)):
        if vals:
            for k, g in enumerate(prems):
                v = vals[0] if len(vals) == 1 else vals[k]
                if v is not None:
                    dst[g["name"]] = v
    opening_state = dict(account_value=float(mp["account_value"]), inforce=float(mp["policy_count"]),
                         premiums_paid=dict(paid), minimum_due=dict(due),
                         passes={n: not lost and D < end[n] and
                                 (S[n] >= 0 if n in S else paid[n] >= due[n] - TOL * max(1, abs(due[n])))
                                 for n in names})
    last = {n: True for n in names}
    gone = lambda dur: all(dead[n] or dur >= end[n] for n in names)

    # policy loans: the balance and the collateral per policy; the deficit
    lb = b["loans"]
    loan = float(mp.get("loan_balance") or 0) if lb else 0.0
    coll = loan
    av -= coll  # the opening account value includes the collateral
    charged = float(mp["loan_rate"]) if lb and mp.get("loan_rate", "").strip() else (lb["charged"] if lb else 0.0)
    ci = (1 + lb["credited"]) ** (1 / 12) - 1 if lb else 0.0
    dfr = b["deficit"]
    defn = float(mp.get("sg_deficit") or 0) if dfr is not None else 0.0

    year, paid_ytd = D // 12 + 1, sum(premium_at(m) for m in range(D // 12 * 12, PAID))
    credited = float(mp["credited_rate"]) if mp["credited_rate"] else None
    v = (1 + b["disc"]) ** (-1 / 12)
    rows, rate = [], 0.0
    for t in range(N):
        dur = D + t; py = dur // 12 + 1; att = x + py - 1
        if t == 0 or dur % b["guarantee"] == 0:
            if t == 0 and credited is not None:
                rate = credited
            else:
                src = b["issue"] if dur == 0 else b["stub"] if dur % b["guarantee"] else b["renewal"]
                rate = min(b["ceiling"], max(b["floor"], source(b, src, t)))
        i = (1 + rate) ** (1 / 12) - 1
        grow_to, grow_after = (1 + i) ** tc, (1 + i) ** (1 - tc)
        grow_x = (1 + i) ** tau  # the monthiversary to tau: the exits
        q = 1.0 if x + py - 1 > MORT[sex].last_age else min(1.0, max(0.0, MORT[sex](x, py) * mscalar))  # q is 1 past the table
        w_base = min(1.0, max(0.0, by_year(b["lapse"], py)))
        qm = monthly(q)
        # the account value, per policy: the fixed account (av) and the collateral
        total = av + coll
        corr = gpt(att)
        prem = premium_at(dur) if dur >= PAID else 0.0  # none projected for a month paid before the start
        load = prem * min(by_year(b["load"], py), by_year(b["gload"], py)) if b["gload"] else prem * by_year(b["load"], py)
        nar = max(max(spec(face, total), corr * total) * vnar - total, 0.0)
        coi = nar * max((COI(x, py) * cscalar + b["coi_add"] * 1000) * rating + flat, 0.0) / 1000 / 12
        if b["gcoi"] is not None:
            coi = min(coi, nar * (b["gcoi"](x, py) * rating + flat) / 12000)
        withdrawal = total * by_year(b["pw"](plan), py) / 12
        fee = min(b["fee"], b["gfee"]) if b["gfee"] is not None else b["fee"]
        per1000_rate = min(by_year(b["per1000"], py), by_year(b["gper1000"], py)) if b["gper1000"] else by_year(b["per1000"], py)
        per1000 = face * per1000_rate / 1000
        me = total * min(b["me"], b["gme"]) / 12 if b["gme"] is not None else total * b["me"] / 12
        # the deficit at the monthiversary is repaid first from the premium net of its load
        d_tau, repaid = defn * (1 + (dfr or 0)) ** (tc / 12), 0.0
        if d_tau > 0 and prem - load > 0:
            repaid = min(d_tau, prem - load)
            d_tau -= repaid
        pre = av * grow_to + prem - load - repaid
        deduct = withdrawal + me + fee + per1000 + coi
        uncut_fees, uncut_coi = me + fee + per1000, coi
        exhausted = deduct >= pre
        if exhausted and deduct > 0:  # cut so the account value is exactly 0
            cut = max(pre, 0) / deduct
            withdrawal, me, fee, per1000, coi = withdrawal * cut, me * cut, fee * cut, per1000 * cut, coi * cut
        fix_t = 0.0 if exhausted else pre - deduct
        coll_t = coll * (1 + ci) ** tc
        # identity 5, from first principles: the fees and COI on an unlimited
        # account value, and the share of them the account value available at
        # the monthiversary covers (deductions are cut in proportion)
        unlimited = uncut_fees + uncut_coi
        covered = unlimited * min(1.0, max(pre, 0) / (uncut_fees + uncut_coi + total * by_year(b["pw"](plan), py) / 12)) if unlimited > 0 else 0.0
        # the shadow accounts, on the face at the start of the month
        sh = {}
        for g in shadows:  # stopped once the contract has gone, and from the guarantee's end
            if L <= 0 or dur >= end[g["name"]]:
                sh[g["name"]] = (0.0, 0.0, 0.0, 0.0)
                continue
            sh[g["name"]] = sh_step(g, S[g["name"]], prem, withdrawal, face, dur, sh_rate(g, t, dur), splits.get(g["name"]))
        # the premium tests
        for g in prems:
            n = g["name"]
            if t == 0:
                f = grow[n] ** tc
            else:
                f = grow[n]
            paid[n] *= f; due[n] *= f
            paid[n] += prem - withdrawal
            if accrues(g, dur):
                due[n] += due_of(g, py) / 12
        rates = SC.get(x)
        sc_rate = rates[py - 1] if py <= len(rates) else 0.0
        # policy loans: at the monthiversary, then overloaned (the balance at the
        # account value then, before the deficit and the surrender charge)
        # or a new loan on the cash value net of any deficit
        overloan, debt, new_loan = False, 0.0, 0.0
        if lb:
            accrued = loan * (1 + charged) ** (tc / 12)
            avail = max(fix_t + coll_t - d_tau - sc_rate * sc_face / 1000, 0.0)
            overloan = accrued > 0 and accrued >= fix_t + coll_t
            if not overloan:
                new_loan = max(min(by_year(lb["util"], py) / 12 * avail, lb["max"] * avail - accrued), 0.0)
                new_loan = min(new_loan, max(fix_t, 0.0))
                # the sweep: the collateral at the monthiversary brought up to the balance
                # then, as far as the fixed account holds it after the new loan
                sweep = min(max(accrued - coll_t, 0.0), max(fix_t, 0.0) - new_loan)
                fix_t -= new_loan + sweep; coll_t += new_loan + sweep
            debt = accrued + new_loan
        avt = fix_t + coll_t  # at the monthiversary
        check = {}
        for g in tiers:
            n, sub = g["name"], g.get("loans") == "subtract"
            if g["kind"] == "shadow":
                check[n] = sh[n][0] - (debt if sub else 0.0) >= 0
            else:
                p = paid[n] - (debt if sub else 0.0)
                check[n] = p >= due[n] - TOL * max(1, abs(due[n]))
        was_gone = t > 0 and (lost or gone(dur - 1))  # nothing is lost before the first month tested
        alive = not lost and not gone(dur)  # a guarantee that could hold the policy, before the month's test
        tested = L > 0  # no test once the contract has gone
        passes = {}
        for g in tiers:
            if not tested:
                passes[g["name"]] = False
                continue
            n = g["name"]
            ok = check[n]
            if b["annual"]:
                if dur % 12 == 0:
                    last[n] = ok
                ok = last[n]
            if g.get("loans") == "void" and debt > 0:
                dead[n] = True
            active = not lost and not dead[n] and dur < end[n]
            if active and not ok and not g["catch_up"]:
                dead[n] = True
            passes[n] = active and ok
        anyp = any(passes.values())
        # an overloaned policy leaves (SPEC_41, UL E7): no guarantee holds it,
        # whatever its loans setting
        lost_now = tested and not was_gone and (lost or gone(dur))  # a record lost or ended at the start: month 0
        # lapses: overridden while a guarantee passes
        w, wb = w_base, w_base
        if anyp and exhausted:
            wb = w = by_year(b["zero_lapse"], py)
        elif anyp:
            w = min(1.0, max(0.0, w_base * b["held_scalar"]))
        wm = 1.0 if overloan else monthly(w)
        # the deficit when the last guarantee is lost: paid off, or a lapse
        deficit_lapse = False
        if dfr is not None and lost_now and d_tau > 0:
            if max(fix_t, 0) >= d_tau:
                fix_t -= d_tau; avt -= d_tau; repaid += d_tau; d_tau = 0.0
            else:
                deficit_lapse = True
        deaths = L * qm; surr = (L - deaths) * wm
        held = exhausted and anyp and not overloan
        zero = L - deaths - surr if exhausted and not held else 0.0
        if deficit_lapse:
            zero, held = L - deaths - surr, False
        if lb and debt > 0 and zero > 0:  # they surrender, settling the loan
            surr, zero = surr + zero, 0.0
        mat = L - deaths - surr - zero if dur == mature_at - 1 else 0.0
        # maturity pays the account value net of the deficit, never below 0,
        # which the maturing policies repay (SPEC_41, UL E2)
        avx = fix_t * grow_x + coll_t * (1 + ci) ** tau  # at tau: what the exits are paid on
        mat_repaid = min(d_tau, max(avx, 0.0)) if dfr is not None and mat > 0 else 0.0
        mat_paid = avx - mat_repaid
        stay = L - deaths - surr - zero - mat
        cost_coi = L * (uncut_coi - coi) if held else 0.0
        cost = L * (uncut_fees - (me + fee + per1000)) + cost_coi if held else 0.0
        if dfr is not None and held:  # the charges the account value could not cover
            d_tau += (uncut_fees - (me + fee + per1000)) + (uncut_coi - coi)
        face_start = face
        if opt == "A":
            face = max(face - withdrawal, 0.0)
        db = max(spec(face, avx), corr * avx)
        binds = 1.0 if corr * avx > spec(face, avx) else 0.0
        av_end = fix_t * grow_after
        coll_end = coll_t * (1 + ci) ** (1 - tc)
        cv = max(avx - sc_rate * sc_face / 1000, 0.0)
        cv = max(cv - d_tau, 0.0)
        # at the month-end: the account value (with its collateral) of the policies staying, less the
        # next policy month's charge and the deficit then
        py_e = (dur + 1) // 12 + 1
        sc_e = rates[py_e - 1] if py_e <= len(rates) else 0.0
        defn = d_tau * (1 + (dfr or 0)) ** ((1 - tc) / 12) if stay > 0 else 0.0
        cv_e = max(max((av_end + coll_end if stay > 0 else 0.0) - sc_e * sc_face / 1000, 0.0) - defn, 0.0)
        # expenses and commissions
        infl = (1 + b["infl"]) ** (t / 12)
        prems_all = L * prem
        maint = L * b["maint"] / 12 * infl + L * total * b["maint_av"] / 12
        acq = (prems_all * b["acq_fy"] if py == 1 else 0.0) + (L * (b["acq_pp"] * infl + b["acq_1000"] * face_start / 1000) if dur == 0 and PAID == 0 else 0.0)
        on_prem = 0.0
        if L > 0:
            if py != year:
                year, paid_ytd = py, 0.0
            upto = min(prem, max(target - paid_ytd, 0.0))
            paid_ytd += prem
            on_prem = L * (upto * by_year(b["up_to"], py) + (prem - upto) * by_year(b["excess"], py))
        up = on_prem if py == 1 else 0.0
        tr = on_prem + L * total * by_year(b["trail_av"], py - 1) / 12 if py > 1 else 0.0
        holding = next((n for n in names if passes[n]), "")
        row = dict(
            qx_annual=q, wx_base=wb, wx_annual=w, inforce_bom=L, deaths=deaths, lapses=surr + zero, expiries=0.0, maturity_count=mat,
            face=face_start, credited_rate=rate, account_value_bom=L * total, premiums=prems_all, front_end_loads=L * load,
            partial_withdrawals=L * withdrawal, coi_charges=L * coi, policy_fees=L * fee, per_1000_charges=L * per1000,
            net_amount_at_risk=nar, corridor_binding=binds, death_benefit_per_policy=db, death_benefits=deaths * db,
            cash_value_per_policy_eom=cv_e, cash_value_inforce_eom=stay * cv_e,
            surrenders=surr * cv + L * withdrawal + mat * mat_paid, surrender_charges=surr * (avx - cv),
            maturities=mat * mat_paid, account_value_eom=stay * (av_end + coll_end),
            maintenance_expenses=maint, premium_expenses=prems_all * b["maint_prem"], premium_tax=prems_all * b["tax"],
            acquisition_expenses=acq, expenses=maint + prems_all * (b["maint_prem"] + b["tax"]) + acq,
            commissions_upfront=up, commissions_trail=tr, commissions=up + tr,
            discount_factor_mid=v ** (t + tau),
            guaranteed_zero_av_inforce=stay if held else 0.0, guarantee_cost=cost, guarantee_cost_coi=cost_coi,
            guarantee_cost_fees=cost - cost_coi, guarantee_lapses=zero if tested and alive and not anyp else 0.0,
            av_exhausted=1.0 if exhausted and tested else 0.0,
            _holding=holding, _stay=stay, _held=held, _unlimited=L * unlimited, _covered=L * covered, _first=held and av > 0)
        exit_debt = debt * (1 + charged) ** ((tau - tc) / 12)
        row["_loan_net"] = (deaths * min(exit_debt, db) + surr * min(exit_debt, cv)
                            + mat * min(exit_debt, mat_paid) - L * new_loan) if lb else 0.0
        for g in tiers:
            n = g["name"]
            row[f"sg_{n}_pass"] = 1.0 if passes[n] else 0.0
            row[f"sg_{n}_passing"] = L if passes[n] else 0.0
            if g["kind"] == "shadow":
                s_tau, s_end, s_coi, s_fees = sh[n]
                row[f"shadow_{n}_value_at_timing"] = s_tau
                row[f"shadow_{n}_value_eom"] = stay * s_end
                row[f"shadow_{n}_coi"] = L * s_coi
                row[f"shadow_{n}_fees"] = L * s_fees
            else:
                row[f"sg_{n}_premiums_paid"], row[f"sg_{n}_minimum_due"] = (paid[n], due[n]) if tested else (0.0, 0.0)
            if g.get("loans") == "subtract":
                row[f"sg_{n}_debt"] = debt if tested else 0.0
        if dfr is not None:
            row.update(guarantee_deficit=stay * defn, deficit_repaid=L * repaid + mat * mat_repaid, sg_deficit=d_tau)
        rows.append(row)
        # a contract that has gone has no account value, and no shadow account
        av, coll, L = (av_end if stay > 0 else 0.0), (coll_end if stay > 0 else 0.0), stay
        for g in shadows:
            S[g["name"]] = sh[g["name"]][1] if stay > 0 else 0.0
        if lb:
            loan = debt * (1 + charged) ** ((1 - tc) / 12) if stay > 0 else 0.0
    d = [r["discount_factor_mid"] for r in rows]
    paid = 0.0
    if b["horizon"]:  # the lapse at the horizon: the policies left take their account value at the month-end
        last = rows[-1]
        paid = last["account_value_eom"]
        last["lapses"] += last["_stay"]
        last["surrenders"] += paid
        last["account_value_eom"] = last["cash_value_inforce_eom"] = last["_stay"] = 0.0
        last["_horizon_paid"] = paid
    pv = lambda k: sum(r[k] * f for r, f in zip(rows, d))
    first = next((t + 1 for t, r in enumerate(rows) if r["av_exhausted"] and r["inforce_bom"] >= 1e-9), 0)  # months with a policy in force
    # the payment at the horizon is at the end of the last month: discounted a full month, not to tau
    summary = dict(pv_premiums=pv("premiums"), pv_death_benefits=pv("death_benefits"), pv_surrenders=pv("surrenders") + paid * (v ** N - d[-1]),
                   pv_expenses=pv("expenses"), pv_commissions=pv("commissions"), end_inforce=rows[-1]["_stay"],
                   pv_guarantee_cost=pv("guarantee_cost"), first_zero_av_month=float(first))
    rows[0]["_opening_state"] = opening_state
    return D, rows, summary, opening_shadow, "lost" if lost else "active"

def vm20_ulsg_opening_state(b, mp):
    """Raw per-policy valuation state for the statutory specified-premium test."""
    return project(b, mp)[1][0]["_opening_state"]

def prospective_reserves(b, rows):
    """Opening and each monthly reserve from direct future raw cash-flow sums."""
    v = (1 + b["disc"]) ** (-1 / 12)
    tau = b["tau"]
    n = len(rows)
    values = []
    for k in range(n + 1):
        values.append(math.fsum(
            (r["death_benefits"] + r["surrenders"] + r["expenses"] + r["commissions"]
             - r["premiums"] - r["_loan_net"]) * v ** (j + tau - k)
            + r.get("_horizon_paid", 0.0) * (v ** (j + 1 - k) - v ** (j + tau - k))
            for j, r in enumerate(rows) if j >= k))
    return values


def load_fixture_basis(path, scenarios):
    """Read the ULSG fixture's numeric rules from YAML and the scenario CSV of scenarios, the
    projection's interest rate scenario layout and run ((path, number); a product file names
    none).

    Supports the current base and statutory specified-premium fixture. More
    elaborate S6a variant overrides still use the explicitly built bases.
    """
    from pathlib import Path
    import yaml
    global MORT, COI, SC, SGCOI, MINP
    p = Path(path).resolve()
    def merge(a, z):
        out = dict(a)
        for k, v in z.items():
            out[k] = merge(out[k], v) if isinstance(out.get(k), dict) and isinstance(v, dict) else v
        return out
    def read(q):
        q = q.resolve()
        x = yaml.safe_load(q.read_text())
        parent = x.pop('extends', None)
        return merge(read((q.parent / parent).resolve()), x) if parent else x
    y = read(p)
    u = y['universal_life']; c = u['charges']; cr = u['crediting']
    def fixture_file(s):
        f=Path(s)
        return f if f.is_absolute() else Path(td)/f
    MORT={sex:select_ultimate(one_sex(fixture_file(y['mortality']['table']),name))
          for sex,name in (("M","male"),("F","female"))}
    COI=select_ultimate(fixture_file(u['coi']['table']))
    SC=by_issue_age_and_year(fixture_file(u['surrender_charge_per_1000']['table']))
    def matched(spec, mp):
        if not isinstance(spec, list) or not spec or not isinstance(spec[0], dict):
            return spec
        for item in spec:
            if all((mp.get('plan_code') if k == 'plan' else
                    {'M':'male','F':'female'}[mp['sex']] if k == 'sex' else mp.get(k)) == v
                   for k, v in item.items() if k != 'value'):
                return item['value']
        raise AssertionError(f'no YAML rule for {mp["id"]}')
    def src(x):
        if 'rate' in x: return ('rate', float(x['rate']))
        if 'tenor' in x:
            assert x['tenor']=='5y', f'unsupported ULSG scenario tenor {x["tenor"]}'
            return ('tenor', float(x.get('scalar', 1)), float(x.get('spread', 0)))
        raise AssertionError(f'unsupported credit source {x}')
    b = base_basis()
    b.update(disc=y['discount_rate'], lapse=y['lapse']['rates_by_policy_year'],
             zero_lapse=y['lapse'].get('when_guaranteed_zero_av_by_policy_year', y['lapse']['rates_by_policy_year']),
             held_scalar=y['lapse'].get('scalar_while_guaranteed', 1),
             maint=cost.expense(y, 'maintenance', 'per_policy'), maint_prem=cost.expense(y, 'maintenance', 'premium'),
             maint_av=cost.expense(y, 'maintenance', 'account_value'), tax=cost.premium_tax(y), infl=cost.expense_inflation(y),
             acq_pp=cost.expense(y, 'acquisition', 'per_policy'), acq_1000=cost.expense(y, 'acquisition', 'per_1000_face'),
             acq_fy=cost.expense(y, 'acquisition', 'premium'),
             trail_av=cost.commission(y, 'account_value', 'renewal', []),
             mort_scalar=lambda mp: matched(y['mortality']['scalar'], mp),
             coi_scalar=lambda mp: matched(u['coi']['scalar'], mp),
             guarantee=cr['guarantee_months'], stub=src(cr['stub']), issue=src(cr['issue']),
             renewal=src(cr['renewal']), floor=cr['floor'], ceiling=cr['ceiling'],
             nar_disc=u['nar_discount_rate'], load=c['premium_load_by_policy_year'],
             fee=c['policy_fee_monthly'], per1000=c['per_1000_face_monthly_by_policy_year'],
             me=c['pct_of_av_annual'],
             pw=lambda plan: matched(u['partial_withdrawal_by_policy_year'], {'id':plan,'plan_code':plan}),
             persist=lambda plan: matched(u['premium_persistency_by_policy_year'], {'id':plan,'plan_code':plan}),
             stop_age=u['premium_stop_age'],
             up_to=cost.commission(y, 'premium_up_to_target', 'all', []),
             excess=cost.commission(y, 'premium_excess_of_target', 'all', []),
             horizon=y.get('lapse_at_horizon', False),
             annual=u.get('test_frequency','monthly') == 'annual')
    b['coi_add'] = u['coi'].get('additive', 0)
    b['coi_rating'] = lambda mp: matched(u['coi']['rating'], mp) if 'rating' in u['coi'] else 1.0
    b['coi_flat'] = u['coi'].get('flat_extra', 0)
    b['deficit'] = u['deficit_interest_rate'] if u.get('zero_av_charges') == 'deficit' else None
    if 'policy_loans' in y:
        pl=y['policy_loans']
        b['loans']=dict(util=[0.0], max=0.90, charged=pl['charged_rate'],
                        credited=pl['credited_rate_on_collateral'])
    scenario_path, number = Path(scenarios[0]), scenarios[1]
    scenario = yaml.safe_load(scenario_path.read_text())
    csv_path = scenario_path.parent / scenario['file']['path']
    b['scen'] = [(int(r['time']), float(r['5y'])) for r in csv.DictReader(open(csv_path))
                 if int(r['scenario']) == number]
    tiers=[]
    shadow_table=None
    for g in u.get('secondary_guarantees', []):
        common=dict(name=g['name'], to_age=g['to_age'], catch_up=g['catch_up']=='allowed')
        if g['kind']=='specified_premium':
            common.update(kind='spec', annual=lambda mp, val=g['specified_premium_annual']: matched(val,mp))
        elif g['kind']=='cumulative_premium':
            common.update(kind='cum', rate=g['interest_rate'])
            MINP=by_issue_age_and_year(fixture_file(g['minimum_premium_annual']['table']))
        elif g['kind']=='shadow_account':
            if shadow_table is not None and shadow_table != g['coi']['table']:
                raise AssertionError('distinct shadow COI tables require separate raw table state')
            shadow_table=g['coi']['table']
            SGCOI=select_ultimate(fixture_file(g['coi']['table']))
            def sh_rate(plan,basis,t,rule=g['credited_rate_by_policy_year']):
                value=matched(rule,{'id':plan,'plan_code':plan})
                if isinstance(value,dict): return source(basis,src(value),t)
                assert len(value)==1, 'variable shadow rate years unsupported'
                return value[0]
            common.update(kind='shadow',rate=sh_rate,bonus_from=g.get('interest_bonus_from_year',0),
                          bonus=g.get('interest_bonus',0),load=g.get('premium_load_by_policy_year'),
                          split=(g['premium_load_up_to_target_by_policy_year'],g['premium_load_excess_by_policy_year'])
                          if 'premium_load_up_to_target_by_policy_year' in g else None,
                          per1000=g['per_1000_face_monthly_by_policy_year'],fee=g['policy_fee_monthly'],
                          pct=g.get('pct_of_av_annual',0),coi_scalar=g['coi']['scalar'],
                          coi_add=g['coi'].get('additive',0),neg=g.get('negative_balance_rate'),
                          floored=g.get('coi_on')=='shadow_value_floored')
        else:
            raise AssertionError(f'unsupported YAML secondary guarantee kind {g["kind"]}')
        if 'loans' in g: common['loans']=g['loans']
        tiers.append(common)
    b['tiers']=tiers
    if 'guaranteed' in c or 'guaranteed_table' in u['coi']:
        gc=c.get('guaranteed',{})
        b['gload']=gc.get('premium_load_by_policy_year')
        b['gfee']=gc.get('policy_fee_monthly')
        b['gper1000']=gc.get('per_1000_face_monthly_by_policy_year')
        b['gme']=gc.get('pct_of_av_annual')
        if 'guaranteed_table' in u['coi']:
            b['gcoi']=select_ultimate(f"{td}/{u['coi']['guaranteed_table']}")
    return b
