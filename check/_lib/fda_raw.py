"""Raw fixed deferred annuity projection and prospective reserves.

No engine output is read here. Call configure(repo_root) before project().
"""
import csv
import datetime as dt
import math
from _lib.tables import one_sex
from _lib.paid import effective_issue

VAL = dt.date(2026, 1, 31)
START = dt.date(2026, 2, 1)
N = 600
root = None

def configure(repo_root):
    global root, IAM, G2
    root = repo_root
    IAM = {s: column(one_sex(f"{root}/tables/USA_Mortality/2012_iam_period_anb.csv", n)) for s, n in (("M", "male"), ("F", "female"))}
    G2 = {s: column(one_sex(f"{root}/tables/USA_Improvements/scale_g2_anb.csv", n, ["age", "2012"])) for s, n in (("M", "male"), ("F", "female"))}

# --- the bases ---------------------------------------------------------------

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

def spda_basis():
    return dict(
        disc=0.045, tau=0.5, infl=0.02,
        lapse=lambda plan: [0.02, 0.03, 0.035, 0.04, 0.05, 0.20, 0.08] if plan == "SPDA5" else [0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08],
        maint=75.0, maint_av=0.0010, acq_pp=150.0, acq_fy=0.01,
        upfront=0.05, trail=[], upfront_av=0.0, trail_av=[0.0025],
        guarantee=12, stub=("rate", 0.0425), issue=("rate", 0.045), renewal=("tenor", 1.0, -0.01), floor=0.01, ceiling=0.20,
        policy_fee=0.0, free=0.10, ann=0.0,
        sc=lambda plan: [0.06, 0.05, 0.04, 0.03, 0.02] if plan == "SPDA5" else [0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01],
        pw=[0.00, 0.02], mcv=(0.875, 0.01, 0.0), flexible=False,
        scen=[(0, 0.05)], mva=None, dyn=None, mortality_static=False, mortality_kind="iam")

def fpda_basis():
    b = spda_basis()
    b.update(lapse=lambda plan: [0.03, 0.03, 0.035, 0.04, 0.045, 0.05, 0.055, 0.06, 0.065, 0.07, 0.15, 0.08],
             trail=[0.02], sc=lambda plan: [0.08, 0.08, 0.07, 0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01], pw=[], flexible=True)
    return b

def stress_basis():
    b = spda_basis()
    b.update(policy_fee=30.0, free=0.05, ann=0.01, scen=[(0, 0.05), (12, 0.07)],
             guarantee=60, mva=dict(period=60, renews=True, market=("tenor", 1.0, 0.005), floor=-0.10, cap=0.10),
             dyn=dict(market=("tenor", 1.0, 0.0), sens=10.0, floor=0.5, cap=3.0))
    return b

# --- tables ------------------------------------------------------------------
def column(p):
    rows = list(csv.reader(open(p)))[1:]
    return {int(r[0]): float(r[1]) for r in rows}
IAM = {}
G2 = {}
near = lambda tbl, age: tbl[min(max(age, min(tbl)), max(tbl))]

def qx(sex, age, year):
    """2012 IAM Period with Scale G2 from 2012, generational."""
    if age > max(IAM[sex]) or near(IAM[sex], age) >= 1:
        return 1.0  # no life outlives the table: its end survives the improvement
    f = 1.0
    for _ in range(2013, year + 1):
        f *= 1 - near(G2[sex], age)
    return min(1.0, near(IAM[sex], age) * f)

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
        path = b.get("earned_rates")
        assert path is not None and 0 <= t < len(path), f"FDA earned_rate: portfolio missing raw rate at month index {t}"
        value = path[t]
        assert math.isfinite(value) and value > -1, f"FDA earned_rate: nonfinite/invalid raw rate at month index {t}: {value}"
        return src[1] * value + src[2]
    assert src[0] == "tenor", f"unsupported FDA rate source {src[0]}"
    return src[1] * scen_rate(b, t) + src[2]

# --- one contract --------------------------------------------------------------
def project(b, mp, horizon=False, *, earned_rates=None):
    if any(src[0] == "earned" for src in (b["stub"], b["issue"], b["renewal"])):
        assert earned_rates is not None, "FDA earned_rate: portfolio requires an independent raw earned-rate path"
        assert len(earned_rates) >= N, f"FDA earned_rate: portfolio needs {N} raw months, got {len(earned_rates)}"
        assert all(math.isfinite(v) and v > -1 for v in earned_rates[:N]), "FDA earned_rate: invalid raw path"
        b = dict(b, earned_rates=earned_rates)
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, START)
    sex, x, plan = mp["sex"], int(mp["issue_age"]), mp["plan_code"]
    L = float(mp["policy_count"]); P = float(mp["modal_premium"]); av = float(mp["account_value"])
    tau = b["tau"]
    flexible = b["flexible"]
    step = STEP.get(mp["premium_mode"], 0); pay = int(mp["pay_years"])
    premium_at = lambda dur: P if (dur == 0 if not flexible else dur % step == 0 and dur < pay * 12) else 0.0
    pct, mrate, mfee = b["mcv"]
    gto, gafter = (1 + mrate) ** (tau / 12), (1 + mrate) ** ((1 - tau) / 12)
    if mp.get("minimum_cash_value"):
        g = float(mp["minimum_cash_value"])
    else:  # rebuilt from the premiums before the projection start, no withdrawals
        g = pct * P if not flexible and D > 0 else 0.0  # a contract at duration 0 pays its premium in month 0
        for m in range(D):
            g = max(g * gto + (pct * premium_at(m) if flexible else 0.0) - mfee / 12, 0) * gafter
    credited = float(mp["credited_rate"]) if mp.get("credited_rate") else None
    clamp = lambda r: min(b["ceiling"], max(b["floor"], r))

    def declared(t, dur, prev):
        """The crediting rate in month t (policy month dur): set at the projection start (the record's
        credited rate, held between the floor and ceiling, or the stub, issue or renewal rate) and at
        each guarantee period's start; prev, the month before's, otherwise."""
        if t == 0 and credited is not None:
            return clamp(credited)
        if t == 0 or dur % b["guarantee"] == 0:
            src = b["issue"] if dur == 0 else b["stub"] if dur % b["guarantee"] else b["renewal"]
            return clamp(source(b, src, t))
        return prev

    def mva_at(t, dur, n_from, I):
        """The MVA at a point of policy month dur, reading the rates at time t: I the crediting rate of
        the guarantee period in progress (the MVA's period), J the market rate (with its spread), N the
        years left in the period from n_from; 0 after a period that does not renew."""
        m = b["mva"]
        if not m:
            return 0.0
        per = m["period"]; k = dur // per
        if not (m["renews"] or k == 0):
            return 0.0
        J = source(b, m["market"], t)
        return min(m["cap"], max(m["floor"], ((1 + I) / (1 + J)) ** (((k + 1) * per - n_from) / 12) - 1))

    # the cash value at the valuation date (the start of month 1, before its premium, withdrawals,
    # fee and interest): the surrender value of the opening account value, with the MVA then (N the
    # years left from the policy month itself), never below 0, floored at the minimum cash value then
    sc0, py0 = b["sc"](plan), D // 12 + 1
    mva0 = mva_at(0, D, D, declared(0, D, 0.0))
    charge0 = sc0[py0 - 1] if py0 <= len(sc0) else 0.0
    opening = L * max(max(0.0, b["free"] * av + (1 - b["free"]) * av * (1 + mva0 - charge0)), g)
    v = (1 + b["disc"]) ** (-1 / 12)
    rows, rate = [], 0.0
    cv_bom = opening / L if L > 0 else 0.0  # the cash value per policy at the start of the month
    for t in range(N):
        dur = D + t; py = dur // 12 + 1; year = (START.month - 1 + t) // 12 + START.year
        att = x + py - 1
        # credited rate: set at the projection start and at each period start
        rate = declared(t, dur, rate)
        i = (1 + rate) ** (1 / 12) - 1
        # decrement rates
        if b["mortality_kind"] == "select_ultimate":
            table = b["mortality_rates"][sex]
            q = 1.0 if att > table.last_age else min(1.0, table(x, py) * b["mortality_scalar"]
                    * (1 - b["mortality_improvement_rate"]) ** (year - b["mortality_base_year"]))
        else:
            q = (near(IAM[sex], att) if b["mortality_static"] else qx(sex, att, year))
        w_base = min(1.0, max(0.0, by_year(b["lapse"](plan), py)))
        w = w_base
        if b["dyn"]:
            d = b["dyn"]
            factor = min(d["cap"], max(d["floor"], 1 + d["sens"] * (source(b, d["market"], t) - rate)))
            w = min(1.0, max(0.0, w_base * factor))
        qm, wm, am = monthly(q), monthly(w), monthly(b["ann"])
        # the account value, per policy
        prem = premium_at(dur)
        load = prem * by_year(b.get("load", []), py)
        bonus = prem * by_year(b.get("bonus", []), py)
        withdrawal = min(av * by_year(b["pw"], py) / 12, cv_bom)  # at most the cash value at the start of the month
        fee = b["policy_fee"] / 12
        pre = av * (1 + i) ** tau + prem - load + bonus
        avt = pre - withdrawal - fee
        exhausted = avt <= 0
        if exhausted:  # deductions cut to what is there; the account value is 0
            cut = max(pre, 0) / (withdrawal + fee) if withdrawal + fee > 0 else 0.0
            withdrawal, fee, avt = withdrawal * cut, fee * cut, 0.0
        end = avt * (1 + i) ** (1 - tau)
        deaths = L * qm; surr = (L - deaths) * wm; anns = (L - deaths - surr) * am
        stay = L - deaths - surr - anns
        zero_lapses = stay if exhausted else 0.0  # the account value exhausted: paid the minimum cash value
        stay -= zero_lapses
        # surrender value at tau: the MVA on the month's crediting rate and the market rate at the start
        # of the month, over the years left at tau
        mva = mva_at(t, dur, dur + tau, rate)
        charge = b["sc"](plan)[py - 1] if py <= len(b["sc"](plan)) else 0.0
        # the free amount as it is; the rest takes the MVA and the charge, additively; never below 0
        sv = max(0.0, b["free"] * avt + (1 - b["free"]) * avt * (1 + mva - charge))
        gt = g * gto + pct * prem - withdrawal
        g_at = max(gt - mfee / 12, 0)
        paid = max(sv, g_at)
        paid0 = max(b["free"] * avt + (1 - b["free"]) * avt * (1 - charge), g_at)  # the same with the MVA at 0
        g = g_at * gafter
        # every exit pays at least the minimum cash value at tau (SPEC_41): death, annuitization and an
        # exhausted account value (0 at tau) max(avt, the minimum); a surrender its cash value, as above.
        # The minimum over the account value is a top-up, so the surrender charge is never negative for it
        floor = max(avt, g_at)
        top = (deaths + anns + zero_lapses) * (floor - avt) + surr * max(paid0 - avt, 0.0)
        db = floor if deaths > 0 else avt
        # the cash value at the month-end, of the contracts staying: their account value then, with the
        # MVA at the month-end's rates (those of the start of month t+1: the crediting rate of the period
        # in progress then, a renewal's when one starts then) and the surrender charge of the policy month
        # starting then, never below 0, floored at the minimum cash value grown to the month-end
        av_e = end if stay > 0 else 0.0
        dur_e = dur + 1; py_e = dur_e // 12 + 1
        mva_e = mva_at(t + 1, dur_e, dur_e, declared(t + 1, dur_e, rate)) if b["mva"] else 0.0
        charge_e = b["sc"](plan)[py_e - 1] if py_e <= len(b["sc"](plan)) else 0.0
        paid_e = max(max(0.0, b["free"] * av_e + (1 - b["free"]) * av_e * (1 + mva_e - charge_e)), g)
        # expenses and commissions
        infl = (1 + b["infl"]) ** (t / 12)
        prems = L * prem
        maint = L * b["maint"] / 12 * infl + L * av * b["maint_av"] / 12
        acq = (prems * b["acq_fy"] if py == 1 else 0.0) + (L * b["acq_pp"] * infl if dur == 0 else 0.0)
        up = prems * b["upfront"] + L * av * b["upfront_av"] / 12 if py == 1 else 0.0
        tr = prems * by_year(b["trail"], py - 1) + L * av * by_year(b["trail_av"], py - 1) / 12 if py > 1 else 0.0
        rows.append(dict(
            qx_annual=q, wx_base=w_base, wx_annual=w, inforce_bom=L, deaths=deaths, lapses=surr + zero_lapses, annuitizations=anns,
            credited_rate=rate, account_value_bom=L * av, premiums=prems, front_end_loads=L * load, premium_bonuses=L * bonus, partial_withdrawals=L * withdrawal,
            death_benefit_per_policy=db, death_benefits=deaths * floor, annuitization_av=anns * floor,
            cash_value_per_policy_eom=paid_e, cash_value_inforce_eom=stay * paid_e,
            surrenders=surr * paid + L * withdrawal + zero_lapses * floor, surrender_charges=surr * max(avt - paid0, 0.0), mva=surr * (paid - paid0),
            mcv_top_up=top,
            account_value_eom=stay * end,
            # interest from the rollforward identity, not the engine's formula
            interest_credited=stay * end - L * av - prems + L * load - L * bonus + L * withdrawal + L * fee + (deaths + surr + anns) * avt,
            maintenance_expenses=maint, acquisition_expenses=acq, expenses=maint + acq,
            commissions_upfront=up, commissions_trail=tr, commissions=up + tr,
            # the annuitizing contracts' account value is paid out: an annuitization benefit
            net_cash_flow=prems - (deaths + anns + zero_lapses) * floor - maint - acq - up - tr - surr * paid - L * withdrawal,
            pv_net_cash_flow=(prems - (deaths + anns + zero_lapses) * floor - maint - acq - up - tr - surr * paid - L * withdrawal) * v ** (t + tau),
            discount_factor_mid=v ** (t + tau), _stay=stay))
        av, L, cv_bom = (end if stay > 0 else 0.0), stay, paid_e  # a contract that has gone has no account value
    end_inforce, paid = rows[-1]["_stay"], 0.0
    if horizon:  # the lapse at the horizon: the contracts left take their account value at the month-end
        r = rows[-1]
        paid = r["account_value_eom"]
        r["lapses"] += r["_stay"]
        r["surrenders"] += paid
        r["net_cash_flow"] -= paid
        r["pv_net_cash_flow"] -= paid * v ** N
        r["account_value_eom"] = r["cash_value_inforce_eom"] = 0.0
        end_inforce = 0.0
    d = [r["discount_factor_mid"] for r in rows]
    pv = lambda k: sum(r[k] * f for r, f in zip(rows, d))
    # the horizon's payment is at the month-end: v^N, not v^(N-1+τ)
    pv_surr = pv("surrenders") + paid * (v ** N - d[-1])
    outgo = pv("death_benefits") + pv("expenses") + pv("commissions") + pv_surr + pv("annuitization_av")
    summary = dict(pv_premiums=pv("premiums"), pv_death_benefits=pv("death_benefits"), pv_surrenders=pv_surr,
                   pv_expenses=pv("expenses"), pv_commissions=pv("commissions"), end_inforce=end_inforce,
                   opening_cash_value_total=opening, pv_annuitizations=pv("annuitization_av"), pv_total_outgo=outgo,
                   pv_outgo_less_premiums=outgo - pv("premiums"))
    return D, rows, summary

def reserve_values(method, b, mp, rows, summary):
    """Direct prospective sums of RAW projected flows, never engine CSV columns.

    At boundary k, months k..N-1 remain. A horizon exit is at N rather
    than the ordinary within-month timing. No reserve floor is applied.
    """
    if method == "account_value":
        return float(mp["policy_count"]) * float(mp["account_value"]), [r["account_value_eom"] for r in rows]
    if method == "cash_value":
        return summary["opening_cash_value_total"], [r["cash_value_inforce_eom"] for r in rows]
    v = (1 + b["disc"]) ** (-1 / 12)
    # pv_net_cash_flow already separates a month-end horizon payment.
    # Sum each future amount directly at the boundary, not a backward recursion.
    values = [-sum(r["pv_net_cash_flow"] / v ** k for r in rows[k:]) for k in range(len(rows) + 1)]
    return values[0], values[1:]



def load_fixture_basis(path):
    """Read the shipped FDA assumption YAML into the raw projection's basis.

    Supports fixed stated rates and the fixture's 5y scenario source. It
    rejects unsupported premium, lapse and mortality configuration explicitly.
    """
    from pathlib import Path
    import yaml
    p = Path(path).resolve()
    y = yaml.safe_load(p.read_text())
    assert 'extends' not in y, 'FDA basis extends needs an explicit raw merge'
    av = y['account_value']; cr = av['crediting']; ct = av['contract']
    exp = y['expenses']; acq = exp['acquisition']; comm = y['commissions']
    assert y['mortality']['scalar'] == 1, 'unsupported FDA mortality scalar'
    mortality_file = (p.parent / y['mortality']['table']).resolve()
    assert mortality_file.is_file(), f'missing FDA mortality table {mortality_file}'
    mort_name = mortality_file.name
    assert mort_name in ('2012_iam_period_anb.csv', '2015_preneed_basic_alb.csv'), f'unsupported FDA mortality table {mort_name}'
    assert not y.get('rpu_election') and not y['paid_up_lapse']['rates_by_policy_year']
    def choose(spec, plan):
        if not isinstance(spec, list) or not spec or not isinstance(spec[0],dict): return spec
        for item in spec:
            if item.get('plan', plan) == plan:
                return item['value']
        raise AssertionError(f'no FDA assumption rule for {plan}')
    def rate_src(x):
        if 'rate' in x: return ('rate', float(x['rate']))
        if 'earned_rate' in x:
            assert x['earned_rate'] == 'portfolio', f'unsupported FDA earned source {x["earned_rate"]}'
            return ('earned',float(x.get('scalar',1)),float(x.get('spread',0)))
        assert x.get('tenor')=='5y', f'unsupported FDA tenor {x.get("tenor")}'
        return ('tenor', float(x.get('scalar',1)),float(x.get('spread',0)))
    b = spda_basis()
    b.update(mortality_static='improvement' not in y['mortality'],
             disc=y['discount_rate'], lapse=lambda plan: choose(y['lapse']['rates_by_policy_year'],plan),
             maint=exp['per_policy_annual'],maint_av=exp['pct_of_av'],
             acq_pp=acq['per_policy'],acq_fy=acq['pct_of_first_year_premium'],
             infl=exp['inflation'],upfront=comm['upfront_pct_of_premium'],
             trail=comm['trail_pct_of_premium_by_policy_year'],upfront_av=comm['upfront_pct_of_av'],
             trail_av=comm['trail_pct_of_av_by_policy_year'],
             guarantee=cr['guarantee_months'],stub=rate_src(cr['stub']),
             issue=rate_src(cr.get('issue',cr['renewal'])),renewal=rate_src(cr['renewal']),
             floor=cr.get('floor',0),ceiling=cr.get('ceiling',1),
             policy_fee=ct['policy_fee'],free=ct['free_withdrawal'],
             sc=lambda plan: choose(ct['surrender_charge_by_policy_year'],plan),
             pw=ct['partial_withdrawal_by_policy_year'],
             flexible=av['premium_type']=='flexible',ann=ct.get('annuitization_rate',0))
    assert exp.get('pct_of_premium',0)==0 and exp.get('premium_tax',0)==0 and acq.get('per_1000_face',0)==0
    if mort_name == '2015_preneed_basic_alb.csv':
        from .ul_raw import select_ultimate
        imp = y['mortality'].get('improvement', {})
        assert imp.get('type','static') in ('static','generational'), 'unsupported FDA improvement type'
        b.update(mortality_kind='select_ultimate',
                 mortality_rates={sex: select_ultimate(one_sex(str(mortality_file),name))
                                  for sex,name in (('M','male'),('F','female'))},
                 mortality_scalar=y['mortality']['scalar'],
                 mortality_improvement_rate=imp.get('rate',0),
                 mortality_base_year=imp.get('base_year',2015))
    mcv=ct.get('minimum_cash_value')
    b['mcv']=(mcv['premium_pct'],mcv['rate'],mcv['annual_fee']) if mcv else (0.,0.,0.)
    scen_file=av.get('interest_scenarios')
    if scen_file:
        scen_path=(p.parent/scen_file).resolve()
        spec=yaml.safe_load(scen_path.read_text())
        with open(scen_path.parent/spec['file']['path']) as f:
            scen=[(int(r['time']),float(r['5y'])) for r in csv.DictReader(f) if int(r['scenario'])==av.get('scenario',1)]
        assert scen, 'empty FDA interest scenario'
        b['scen']=scen
    else:
        assert all(z[0] in ('rate','earned') for z in (b['stub'],b['issue'],b['renewal'])), 'FDA scenario source missing'
    return b
