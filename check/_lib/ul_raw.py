"""Raw-input universal life projection for independent checks.

Call configure(root, model) before base_basis/project. No engine output is read.
project(basis, raw_record) returns (duration, 600 monthly rows, summary).
This module uses module-level fixture tables; configure once per model per process.
"""
import csv
import datetime as dt
import math
from .tables import by_issue_age_and_year, one_sex
from .tables import decrement_rows
from .paid import effective_issue, paid_months

VAL = dt.date(2026, 1, 31)
START = dt.date(2026, 2, 1)
N = 600
root = td = None
MORT = COI = SC = None

def configure(repo_root, model):
    """Load raw mortality, COI and surrender tables for one fixture model."""
    global root, td, MORT, COI, SC
    root, td = str(repo_root), str(model)
    MORT = {s: select_ultimate(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", n))
            for s, n in (("M", "male"), ("F", "female"))}
    COI = select_ultimate(f"{td}/ul_coi_select_ultimate.csv")
    SC = by_issue_age_and_year(f"{td}/ul_sc_per_1000.csv")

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
    return rows

def base_basis():
    return dict(
        disc=0.05, tau=0.5, infl=0.02,
        lapse=[0.07, 0.06, 0.05, 0.045, 0.04, 0.035, 0.03, 0.03, 0.03, 0.03, 0.025],
        maint=60.0, maint_prem=0.02, maint_av=0.0005, tax=0.0225, acq_pp=250.0, acq_1000=1.5, acq_fy=0.15,
        trail_av=[0, 0.001],
        mort_scalar=lambda mp: 0.80 if mp["uw_class"] == "preferred" else 1.60 if mp["smoker"] == "smoker" else 1.00,
        guarantee=12, stub=("rate", 0.04), issue=("rate", 0.04), renewal=("tenor", 1.0, -0.0125), floor=0.02, ceiling=0.20, hold_stub=False,
        coi_scalar=lambda mp: 0.85 if mp["uw_class"] == "preferred" else 1.75 if mp["smoker"] == "smoker" else 0.90 if mp["sex"] == "F" else 1.00,
        nar_disc=0.0025,
        load=[0.08] * 10 + [0.04], fee=9.0, per1000=[0.07] * 10 + [0.0], me=0.0015,
        pw=lambda plan: [0, 0, 0, 0, 0, 0.03] if plan == "ULPW" else [],
        persist=lambda plan: [1.0, 0.90, 0.85, 0.80] if plan == "ULP" else [1.0],
        stop_age=95, corridor="gpt", maturity=None,
        up_to=[0.85, 0.05, 0.05, 0.05, 0.05, 0.02], excess=[0.03, 0.02],
        scen=[(0, 0.05)], dyn=None,
        # the UL review keys at their defaults
        nar_on="start_of_month", pct_on="start_of_month", load_split=None, per_premium=0.0,
        coi_basis="annual_divided_by_12", trigger="account_value", grace=0, per1000_on="current_face", sc_monthly=False,
        bonus=[],
        # the COI additive (annual, per 1 of NAR) and what the table's rates are divided by (a monthly table)
        coi_add=0.0, coi_div=1,
        # lapse_at_horizon
        horizon=False,
        # the guaranteed maximums (SPEC_36): a COI table (a rate function)
        # and its rate basis, and the charges; None for none
        gcoi=None, gcoi_basis="annual_divided_by_12", gload=None, gfee=None, gper1000=None, gme=None,
        # the COI rating (a multiple, by policy) and flat extra (annual, per 1,000 of NAR) on every COI table (SPEC_40h)
        coi_rating=lambda mp: 1.0, coi_flat=0.0)

def stress_basis():
    b = base_basis()
    b.update(scen=[(0, 0.05), (12, 0.07)], corridor="none", nar_disc=0.0, maturity=95,
             dyn=dict(market=("tenor", 1.0, 0.0), sens=5.0, floor=0.5, cap=2.5))
    return b

def bonus_basis():
    b = base_basis()
    b.update(bonus=[0, 0, 0, 0, 0, 0.0025, 0.0025, 0.0025, 0.0025, 0.0025, 0.005])
    return b

def guaranteed_basis():
    b = base_basis()
    b.update(gcoi=select_ultimate(f"{td}/ul_guaranteed_coi.csv"), gload=[0.10], gfee=12.0,
             gper1000=[0.08, 0.08, 0.08, 0.08, 0.08, 0.05], gme=0.0025)
    return b

def review_basis():
    b = base_basis()
    b.update(nar_on="after_premium_and_charges", pct_on="after_premium_and_coi", load_split=([0.12, 0.10], [0.05]), per_premium=2.5,
             coi_basis="annual_constant_force", trigger="net_cash_value", grace=2, per1000_on="greater_of", sc_monthly=True)
    return b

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

def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)

def scen_rate(b, t):
    r = b["scen"][0][1]
    for time, x in b["scen"]:
        if time <= t:
            r = x
    return r

def source(b, src, t):
    if src[0] == "rate":
        return src[1]
    if src[0] == "earned":
        path = b.get("earned_path")
        assert path is not None and t < len(path) and math.isfinite(path[t]), "raw earned portfolio path missing or nonfinite"
        return src[1] * path[t] + src[2]
    return src[1] * scen_rate(b, t) + src[2]

# --- one policy ------------------------------------------------------------------
def project(b, mp):
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, START)
    PAID = paid_months(issue, VAL)  # the policy months whose premiums were paid before the start
    sex, x, plan = mp["sex"], int(mp["issue_age"]), mp["plan_code"]
    L = float(mp["policy_count"]); P = float(mp["modal_premium"]); av = float(mp["account_value"])
    schedule = [float(x) for x in mp.get("modal_premium_by_policy_year", "").split("|") if x.strip()]
    face = float(mp["face"]); opt = mp["db_option"]; target = float(mp["target_premium"] or 0)
    sc_face = float(mp["surrender_charge_face"]) if mp["surrender_charge_face"] else face
    issue_face = float(mp["initial_face"]) if mp.get("initial_face") else face  # face at issue: never cut by withdrawals
    tau = b["tau"]; step = STEP[mp["premium_mode"]]; pay = int(mp["pay_years"])
    mscalar, cscalar = b["mort_scalar"](mp), b["coi_scalar"](mp)
    rating, flat = b["coi_rating"](mp), b["coi_flat"]
    maturity = b["maturity"] or COI.last_age + 1
    mature_at = (maturity - x) * 12
    corridor = (lambda age: gpt(age)) if b["corridor"] == "gpt" else (lambda age: 1.0)
    vnar = (1 + b["nar_disc"]) ** (-1 / 12)
    spec = lambda f, a: f + a if opt == "B" else f

    def planned_at(dur):  # the premium each payer pays
        if dur >= pay * 12 or x + dur // 12 >= b["stop_age"] or dur % step:
            return 0.0
        return by_year(schedule, dur // 12 + 1) if schedule else P

    def share(dur):  # the share of policies paying it: the persistency
        return by_year(b["persist"](plan), dur // 12 + 1)

    def premium_at(dur):  # per policy: an expected value
        return planned_at(dur) * share(dur)
    # commissions, split at target on each payer's premium: the payers' premiums
    # already paid in the policy year in progress
    year, paid = D // 12 + 1, sum(planned_at(m) for m in range(D // 12 * 12, PAID))
    lyear, lpaid = year, paid  # and the same for a premium load split at target

    def sc_per1000(dur):  # per 1,000 of face, the year's rate, or graded monthly to the next year's
        rates = SC.get(x)
        at = lambda y: rates[y - 1] if y <= len(rates) else 0.0
        r, m = at(dur // 12 + 1), dur % 12
        return r + (at(dur // 12 + 2) - r) * m / 12 if b["sc_monthly"] else r

    def coi_month(r):  # the month's COI per 1,000 of NAR from the table's rate after the scalar, rated
        if b["coi_basis"] == "monthly_per_1000":  # the additive and the flat extra are annual: a twelfth of them a month
            return max((r + b["coi_add"] * 1000 / 12) * rating + flat / 12, 0.0)
        r = max((r + b["coi_add"] * 1000) * rating + flat, 0.0)  # the total rate, never below 0
        return 1000 * (1 - (1 - min(r / 1000, 1)) ** (1 / 12)) if b["coi_basis"] == "annual_constant_force" else r / 12
    grace_months, arr_fee, arr_coi = -1, 0.0, 0.0  # months in default so far; arrears per policy
    credited = float(mp["credited_rate"]) if mp["credited_rate"] else None
    v = (1 + b["disc"]) ** (-1 / 12)
    rows, rate = [], 0.0
    cv_bom = max(av - sc_per1000(D) * sc_face / 1000, 0.0)  # the cash value at the start of the month: the valuation date's
    for t in range(N):
        dur = D + t; py = dur // 12 + 1; att = x + py - 1
        if t == 0 or (not b["hold_stub"] and dur % b["guarantee"] == 0):
            if t == 0 and credited is not None:
                rate = credited
            else:
                src = b["issue"] if dur == 0 else b["stub"] if b["hold_stub"] or dur % b["guarantee"] else b["renewal"]
                rate = min(b["ceiling"], max(b["floor"], source(b, src, t)))
        own = (1 + rate) ** (1 / 12) - 1
        bonus = by_year(b["bonus"], py)
        i = (1 + own) * (1 + bonus) ** (1 / 12) - 1 if bonus else own  # the bonus on top of the credited rate
        grow_tau, grow_month = (1 + i) ** tau, 1 + i  # monthiversary to tau (the exits), and a whole month
        q = 1.0 if x + py - 1 > MORT[sex].last_age else min(1.0, max(0.0, MORT[sex](x, py) * mscalar))  # q is 1 past the table
        w_base = min(1.0, max(0.0, by_year(b["lapse"], py)))
        w = w_base
        if b["dyn"]:
            d = b["dyn"]
            factor = min(d["cap"], max(d["floor"], 1 + d["sens"] * (source(b, d["market"], t) - rate)))
            w = min(1.0, max(0.0, w_base * factor))
        qm, wm = monthly(q), monthly(w)
        # the account value, per policy
        corr = corridor(att)
        planned = planned_at(dur) if dur >= PAID else 0.0  # none projected for a month paid before the start
        prem = planned * share(dur)
        assert not (b["load_split"] and b["gload"] is not None) and not (b["per_premium"] and b["gload"] is not None), "a maximum load on a single load without a charge per premium only"
        if b["load_split"]:  # the load on each payer's premiums in the policy year up to the target, and above it, times the share paying
            if py != lyear:
                lyear, lpaid = py, 0.0
            upto = min(planned, max(target - lpaid, 0.0))
            lpaid += planned
            load = share(dur) * (upto * by_year(b["load_split"][0], py) + (planned - upto) * by_year(b["load_split"][1], py))
        else:
            load_r = by_year(b["load"], py)
            if b["gload"] is not None:  # capped at the maximum load
                load_r = min(load_r, by_year(b["gload"], py))
            load = prem * load_r
        if prem > 0:  # a flat charge per premium paid (persistency 1 on these plans)
            load += min(b["per_premium"] * by_year(b["persist"](plan), py), prem)
        withdrawal = min(av * by_year(b["pw"](plan), py) / 12, cv_bom)  # at most the cash value at the start of the month (SPEC_41)
        on = {"current_face": face, "initial_face": issue_face, "greater_of": max(face, issue_face)}[b["per1000_on"]]
        # each charge capped at its maximum; what the maximum charges on the same base, and whether
        # the current charge is cut to it (strictly above it)
        caps, g = [], {}
        fee, p1000_r, me_r = b["fee"], by_year(b["per1000"], py), b["me"]
        if b["gload"] is not None:
            g["front_end_loads_guaranteed"] = prem * by_year(b["gload"], py)
            caps.append(prem > 0 and by_year(b["load"], py) > by_year(b["gload"], py))
        if b["gfee"] is not None:
            g["policy_fees_guaranteed"] = b["gfee"]
            caps.append(fee > b["gfee"])
            fee = min(fee, b["gfee"])
        if b["gper1000"] is not None:
            g["per_1000_charges_guaranteed"] = on * by_year(b["gper1000"], py) / 1000
            caps.append(on * p1000_r / 1000 > g["per_1000_charges_guaranteed"])
            p1000_r = min(p1000_r, by_year(b["gper1000"], py))
        if b["gme"] is not None:
            me_r = min(me_r, b["gme"])
        per1000 = on * p1000_r / 1000
        pre = av + prem - load  # after the month's premium, at the monthiversary
        me_on = pre if b["pct_on"] == "after_premium" else av
        me = me_on * me_r / 12
        nar_av = {"start_of_month": av, "after_premium": pre,
                  "after_premium_and_charges": max(pre - fee - per1000 - withdrawal - (0 if b["pct_on"] == "after_premium_and_coi" else me), 0.0)}[b["nar_on"]]
        nar = max(max(spec(face, nar_av), corr * nar_av) * vnar - nar_av, 0.0)
        coi = nar * coi_month(COI(x, py) / b["coi_div"] * cscalar) / 1000
        if b["gcoi"] is not None:  # the guaranteed table's COI on the same NAR, at its own rate basis
            gr = b["gcoi"](x, py) * rating + (flat / 12 if b["gcoi_basis"] == "monthly_per_1000" else flat)  # rated as the current rate, without its scale
            g["coi_charges_guaranteed"] = nar * (gr if b["gcoi_basis"] == "monthly_per_1000" else gr / 12) / 1000
            caps.append(coi > g["coi_charges_guaranteed"])
            coi = min(coi, g["coi_charges_guaranteed"])
        if b["pct_on"] == "after_premium_and_coi":
            me_on = max(pre - fee - per1000 - coi, 0.0)
            me = me_on * me_r / 12
        if b["gme"] is not None:
            g["me_fees_guaranteed"] = me_on * b["gme"] / 12
            caps.append(me_on * b["me"] / 12 > g["me_fees_guaranteed"])
        # a grace period's arrears are deducted with the month's charges
        fees, coi = me + fee + per1000 + arr_fee, coi + arr_coi
        deduct = withdrawal + fees + coi
        exhausted = deduct >= pre
        cut = 1.0
        if exhausted and deduct > 0:  # cut so the account value is exactly 0
            cut = max(pre, 0) / deduct
        owed_fee, owed_coi = fees * (1 - cut), coi * (1 - cut)  # what the account value could not cover
        withdrawal, fee, per1000, fees, coi = withdrawal * cut, fee * cut, per1000 * cut, fees * cut, coi * cut
        avt = 0.0 if exhausted else pre - deduct  # at the monthiversary, after the deductions
        avx = avt * grow_tau  # at tau: what the exits are paid on
        deaths = L * qm; surr = (L - deaths) * wm
        # in default: the account value exhausted, or (net cash value trigger) the net cash value 0 or below
        in_default = L > 0 and (exhausted or (b["trigger"] == "net_cash_value" and avt - sc_per1000(dur) * sc_face / 1000 <= 0))
        arrears, arr_fee, arr_coi = 0.0, 0.0, 0.0  # arrears per policy at tau, and those carried to next month
        if in_default:
            grace_months += 1
            if b["grace"] > 0:
                arrears = owed_fee + owed_coi
            if grace_months < b["grace"]:
                arr_fee, arr_coi = owed_fee, owed_coi
        else:
            grace_months = -1
        zero = L - deaths - surr if in_default and grace_months >= b["grace"] else 0.0
        mat = L - deaths - surr - zero if dur == mature_at - 1 else 0.0
        stay = L - deaths - surr - zero - mat
        face_start = face
        if opt == "A":
            face = max(face - withdrawal, 0.0)
        db = max(spec(face, avx), corr * avx)
        binds = 1.0 if corr * avx > spec(face, avx) else 0.0
        db = max(db - arrears, 0.0)  # a death in grace pays the death benefit less the arrears
        end = avt * grow_month
        cv = max(avx - sc_per1000(dur) * sc_face / 1000, 0.0)
        # at the month-end: the account value of the policies staying less the next policy month's charge
        cv_e = max((end if stay > 0 else 0.0) - sc_per1000(dur + 1) * sc_face / 1000, 0.0)
        # expenses and commissions
        infl = (1 + b["infl"]) ** (t / 12)
        prems = L * prem
        maint = L * b["maint"] / 12 * infl + L * av * b["maint_av"] / 12
        acq = (prems * b["acq_fy"] if py == 1 else 0.0) + (L * (b["acq_pp"] * infl + b["acq_1000"] * face_start / 1000) if dur == 0 and PAID == 0 else 0.0)
        on_prem = 0.0
        if L > 0:
            if py != year:
                year, paid = py, 0.0
            upto = min(planned, max(target - paid, 0.0))
            paid += planned
            on_prem = L * share(dur) * (upto * by_year(b["up_to"], py) + (planned - upto) * by_year(b["excess"], py))
        up = on_prem if py == 1 else 0.0
        tr = on_prem + L * av * by_year(b["trail_av"], py - 1) / 12 if py > 1 else 0.0
        rows.append(dict(
            qx_annual=q, wx_base=w_base, wx_annual=w, inforce_bom=L, deaths=deaths, lapses=surr + zero, expiries=0.0, maturity_count=mat,
            face=face_start, credited_rate=rate, account_value_bom=L * av, premiums=prems, front_end_loads=L * load,
            partial_withdrawals=L * withdrawal, coi_charges=L * coi, policy_fees=L * fee, per_1000_charges=L * per1000,
            net_amount_at_risk=nar, corridor_binding=binds, death_benefit_per_policy=db, death_benefits=deaths * db,
            cash_value_per_policy_eom=cv_e, cash_value_inforce_eom=stay * cv_e,
            surrenders=surr * cv + L * withdrawal + mat * avx, surrender_charges=surr * (avx - cv),
            maturities=mat * avx, account_value_eom=stay * end,
            # interest from the rollforward identity, not the engine's formula
            interest_credited=stay * end - L * av - prems + L * load + L * (withdrawal + fees + coi) + (deaths + surr + zero + mat) * avx,
            maintenance_expenses=maint, premium_expenses=prems * b["maint_prem"], premium_tax=prems * b["tax"],
            acquisition_expenses=acq, expenses=maint + prems * (b["maint_prem"] + b["tax"]) + acq,
            commissions_upfront=up, commissions_trail=tr, commissions=up + tr,
            discount_factor_mid=v ** (t + tau), _stay=stay))
        if b["bonus"]:  # the bonus's part of the interest: less the interest at the credited rate on the same values
            r = rows[-1]
            leave = deaths + surr + zero + mat
            at_own = (L * av * own + (L * (avt - av) - leave * avt) * own  # a whole month from the monthiversary
                      + leave * avt * ((1 + own) ** tau - 1))  # the leavers' to tau
            r["av_bonus"] = r["interest_credited"] - at_own
        if g:  # the maximums' amounts, all policies, and the month's flag
            rows[-1].update({k: L * x_ for k, x_ in g.items()}, charges_capped=1.0 if any(caps) and L > 0 else 0.0)
        if b["grace"] > 0:  # in grace at the month-end: in default, not yet lapsed
            g = stay if in_default and zero == 0 else 0.0
            rows[-1].update(grace_in_force=g, grace_arrears=g * arrears)
        av, L, cv_bom = (end if stay > 0 else 0.0), stay, cv_e  # a contract that has gone has no account value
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
    # paid at the end of the last month: discounted a full month, not to tau
    summary = dict(pv_premiums=pv("premiums"), pv_death_benefits=pv("death_benefits"), pv_surrenders=pv("surrenders") + paid * (v ** N - d[-1]),
                   pv_expenses=pv("expenses"), pv_commissions=pv("commissions"), end_inforce=rows[-1]["_stay"])
    return D, rows, summary

def prospective_reserves(b, rows):
    """Opening and each monthly reserve from direct future raw cash-flow sums."""
    v = (1 + b["disc"]) ** (-1 / 12)
    tau = b["tau"]
    n = len(rows)
    values = []
    for k in range(n + 1):
        values.append(math.fsum(
            (r["death_benefits"] + r["surrenders"] + r["expenses"] + r["commissions"] - r["premiums"])
            * v ** (j + tau - k)
            + r.get("_horizon_paid", 0.0) * (v ** (j + 1 - k) - v ** (j + tau - k))
            for j, r in enumerate(rows) if j >= k))
    return values


def load_fixture_basis(path):
    """Construct the raw UL basis from a fixture YAML chain and scenario CSV."""
    from pathlib import Path
    import yaml
    global COI, SC, MORT
    p=Path(path).resolve()
    def merge(a,z):
        out=dict(a)
        for k,v in z.items():
            out[k]=merge(out[k],v) if isinstance(out.get(k),dict) and isinstance(v,dict) else v
        return out
    def read(q):
        q=q.resolve(); x=yaml.safe_load(q.read_text()); parent=x.pop('extends',None)
        return merge(read((q.parent/parent).resolve()),x) if parent else x
    y=read(p); u=y['universal_life']; e=y['expenses']; c=u['charges']; cr=u['crediting']; coi=u['coi']
    def matched(spec,mp):
        if not isinstance(spec,list) or not spec or not isinstance(spec[0],dict): return spec
        for item in spec:
            if all((mp.get('plan_code') if k=='plan' else
                    {'M':'male','F':'female'}[mp['sex']] if k=='sex' else mp.get(k))==v
                   for k,v in item.items() if k!='value'):
                return item['value']
        raise AssertionError(f'no YAML rule for {mp["id"]}')
    def source(x):
        if 'rate' in x: return ('rate',float(x['rate']))
        if 'earned_rate' in x:
            assert x['earned_rate']=='portfolio', f'unsupported earned source {x}'
            return ('earned',float(x.get('scalar',1)),float(x.get('spread',0)))
        if 'tenor' in x:
            assert x['tenor']=='5y', f'unsupported UL scenario tenor {x["tenor"]}'
            return ('tenor',float(x.get('scalar',1)),float(x.get('spread',0)))
        raise AssertionError(f'unsupported UL credit source {x}')
    def fixture_file(s):
        f=Path(s)
        return f if f.is_absolute() else Path(td)/f
    scenario_path=fixture_file(u['interest_scenarios'])
    scenario=yaml.safe_load(scenario_path.read_text())
    csv_path=scenario_path.parent/scenario['file']['path']
    scen=[(int(r['time']),float(r['5y'])) for r in csv.DictReader(open(csv_path)) if int(r['scenario'])==u['scenario']]
    assert scen, 'empty raw UL interest scenario'
    COI=select_ultimate(fixture_file(coi['table']))
    SC=by_issue_age_and_year(fixture_file(u['surrender_charge_per_1000']['table']))
    MORT={sex:select_ultimate(one_sex(fixture_file(y['mortality']['table']),name))
          for sex,name in (("M","male"),("F","female"))}
    b=base_basis()
    b.update(disc=y['discount_rate'], lapse=y['lapse']['rates_by_policy_year'],
             maint=e['per_policy_annual'], maint_prem=e['pct_of_premium'], maint_av=e['pct_of_av'],
             tax=e['premium_tax'], infl=e['inflation'], acq_pp=e['acquisition']['per_policy'],
             acq_1000=e['acquisition']['per_1000_face'], acq_fy=e['acquisition']['pct_of_first_year_premium'],
             trail_av=y['commissions']['trail_pct_of_av_by_policy_year'],
             mort_scalar=lambda mp: matched(y['mortality']['scalar'],mp),
             coi_scalar=lambda mp: matched(coi['scalar'],mp),
             guarantee=cr['guarantee_months'],stub=source(cr['stub']),issue=source(cr['issue']),
             renewal=source(cr['renewal']),floor=cr['floor'],ceiling=cr['ceiling'],
             nar_disc=u['nar_discount_rate'], load=c.get('premium_load_by_policy_year',[]),
             fee=c['policy_fee_monthly'],per1000=c['per_1000_face_monthly_by_policy_year'],
             me=c['pct_of_av_annual'],pw=lambda plan: matched(u['partial_withdrawal_by_policy_year'],{'id':plan,'plan_code':plan}),
             persist=lambda plan: matched(u['premium_persistency_by_policy_year'],{'id':plan,'plan_code':plan}),
             stop_age=u['premium_stop_age'],corridor=u['corridor'],maturity=u.get('maturity_age'),
             up_to=u['commissions_on_premium']['up_to_target_by_policy_year'],
             excess=u['commissions_on_premium']['excess_by_policy_year'],scen=scen,
             nar_on=u.get('nar_on','start_of_month'),pct_on=u.get('pct_of_av_on','start_of_month'),
             per1000_on=c.get('per_1000_on','current_face'),sc_monthly=u.get('surrender_charge_grading')=='monthly',
             trigger=u.get('lapse_trigger','account_value'),grace=u.get('grace_period_months',0),
             bonus=u.get('account_value_bonus_pct_by_policy_year',[]),
             coi_basis=coi.get('rate_basis','annual_divided_by_12'),coi_add=coi.get('additive',0),coi_div=1,
             horizon=y.get('lapse_at_horizon',False),
             hold_stub=cr.get('hold_stub',False),
             coi_rating=lambda mp: matched(coi['rating'],mp) if 'rating' in coi else 1.0,
             coi_flat=coi.get('flat_extra',0))
    if 'premium_load_up_to_target_by_policy_year' in c:
        b['load_split']=(c['premium_load_up_to_target_by_policy_year'],c['premium_load_excess_by_policy_year'])
    b['per_premium']=c.get('per_premium_charge',0)
    dyn=y['lapse'].get('dynamic')
    if dyn:
        b['dyn']=dict(market=source(dyn['market_rate']),sens=dyn['sensitivity'],floor=dyn['floor'],cap=dyn['cap'])
    gc=c.get('guaranteed',{})
    b.update(gload=gc.get('premium_load_by_policy_year'),gfee=gc.get('policy_fee_monthly'),
             gper1000=gc.get('per_1000_face_monthly_by_policy_year'),gme=gc.get('pct_of_av_annual'),
             gcoi=select_ultimate(fixture_file(coi['guaranteed_table'])) if 'guaranteed_table' in coi else None,
             gcoi_basis=coi.get('guaranteed_rate_basis',coi.get('rate_basis','annual_divided_by_12')))
    return b
