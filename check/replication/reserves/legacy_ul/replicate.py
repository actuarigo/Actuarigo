"""Clean-room formula reserves, per surviving policy. See ASSUMED.md."""
import argparse
import csv
import json
import math
from datetime import date
from functools import lru_cache
from pathlib import Path

from fixtures import HERE, ROOT, START


def read(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(line for line in f if not line.startswith("#")))


@lru_cache
def table(name):
    rows = read(ROOT / f"tables/USA_Mortality/{name}.csv")
    out = {}
    for r in rows:
        key = (r["sex"], r["smoker"], r.get("uw_class", ""))
        out.setdefault(key, {})[int(r.get("issue_age", r.get("attained_age"))),
                                 int(r.get("policy_year", "0"))] = float(r["rate"])
    return out


def qx(p, y, ultimate=False, plus_age=0):
    # A-585 ¶8(j), A-820 ¶5 and A-830 ¶¶5, 16–18; band is a fixture input.
    t = table(p["mortality"])
    smoker = {"smoker": "SM", "nonsmoker": "NS"}.get(p["smoker"], "")
    sex, cls = p["sex"], p["uw_class"] or ""
    d = next(t[k] for k in ((sex, smoker, cls), (sex, smoker, ""), (sex, "", "")) if k in t)
    x = int(p["issue_age"]) + plus_age
    if p["mortality"] == "1980_cso_anb":
        return d.get((min(x+y, 99), 0), 1)
    if x+y >= 120:
        return 1
    if not ultimate and (x, y+1) in d:
        return d[x, y+1]
    # SOA file stores ultimate rates on the issue-age/duration diagonals.
    a = max(25, x+y)
    return next(d[ix, a-ix+1] for ix in range(0, a+1) if (ix, a-ix+1) in d)


@lru_cache
def charge_table(kind):
    suffix = {"coi": "maximum_coi", "sc": "surrender_charges"}[kind]
    return {(int(r["issue_age"]), int(r["policy_year"])-1): float(r["rate"])
            for r in read(START / f"assumptions/universal_life_{suffix}.csv")}


def coi(p, y):
    t = charge_table("coi")
    x = int(p["issue_age"])
    return t.get((x, y), t.get((min(x+y-3, 116), 3), 1000))/1000


def sc(p, y):
    if p["product"] == "iswl":
        return 0  # no surrender charge on the synthetic ISWL design
    return charge_table("sc").get((int(p["issue_age"]), y), 0) * float(
        p.get("surrender_charge_face") or p["face"])/1000


def corridor(age):
    # IRC §7702(d), as described under Universal life §3.2. Integer ages.
    if age <= 40:
        return 2.5
    if age >= 95:
        return 1.0
    return (2.43,2.36,2.29,2.22,2.15,2.09,2.03,1.97,1.91,1.85,
            1.78,1.71,1.64,1.57,1.50,1.46,1.42,1.38,1.34,1.30,
            1.28,1.26,1.24,1.22,1.20,1.19,1.18,1.17,1.16,1.15,
            1.13,1.11,1.09,1.07,1.05,1.05,1.05,1.05,1.05,1.05,
            1.05,1.05,1.05,1.05,1.05,1.05,1.05,1.05,1.05,1.05,
            1.04,1.03,1.02,1.01)[age-41]


def benefit(p, y, fund):
    face = float(p["face"])
    fac = corridor(int(p["issue_age"])+y) if p["product"] != "iswl" else 1
    return max(face + (max(0, fund) if p["db_option"] == "B" else 0), fac*fund, fund)


def call(s, k, t, r, div, vol):
    # AG 36 CRVM with UMV (1)–(3): expectation priced as a call spread.
    if t <= 0:
        return max(0, s-k)
    if vol <= 0:
        return max(0, s*math.exp(-div*t)-k*math.exp(-r*t))
    d1 = (math.log(s/k)+(r-div+vol**2/2)*t)/(vol*math.sqrt(t))
    d2 = d1-vol*math.sqrt(t)
    cdf = lambda d: .5*math.erfc(-d/math.sqrt(2))
    return s*math.exp(-div*t)*cdf(d1)-k*math.exp(-r*t)*cdf(d2)


def option(p, elapsed=0, realized=0):
    years = (int(p["term_months"])-elapsed)/12
    s = 1+realized
    a, k, c = p["participation"], p["index_floor"], p["cap"]
    args = (years, math.log1p(p["risk_free"]), math.log1p(p["dividend"]), p["volatility"])
    price = a*(call(s, 1+k/a, *args)-call(s, 1+c/a, *args))
    return price, price*(1+p["valuation_rate"])**years


def annual_credit(p, priced):
    # Docs US statutory: indexed floor plus the accumulated option cost;
    # allocation holds for future terms. Synthetic fixtures have 12-month terms.
    if p["product"] != "iul":
        return .02
    w = p["indexed_fraction"]
    return (.02*(1-w)+w*(p["index_floor"]+(option(p)[1] if priced else 0)))


def step(p, y, fund, premium, cr):
    # A-585 ¶8(c,e,i). Docs US statutory: rolls annually on guaranteed charges
    # and credits with deaths at year-end. See ASSUMED.md for charge order.
    fee = 144 + .96*float(p["face"])/1000
    a = fund + .9*premium - fee
    a -= .0025*max(0, a)
    fac = corridor(int(p["issue_age"])+y) if p["product"] != "iswl" else 1
    db = max(float(p["face"]), fac*fund if fac > 1 else 0.)
    q = min(1, coi(p, y))

    def level():
        # Solve the charge on the discounted year-end benefit less the
        # discounted year-end fund, after the charge itself.
        if q >= 1 or a*(1+cr) >= db:
            return a*(1+cr)
        return (a-q*(db/(1+cr)-a)/(1-q))*(1+cr)

    if p["db_option"] != "B":
        return level()
    end = a*(1+cr)-q*float(p["face"])
    if db > float(p["face"])+max(0,end):
        end = min(end,level())
    return end


def solve(fn, target, scale):
    if fn(0) >= target:
        return 0.0
    lo, hi = 0., max(scale, 1.)
    for _ in range(100):
        if fn(hi) >= target:
            break
        hi *= 2
    else:
        raise ValueError("no root bracket")
    for _ in range(55):
        mid = (lo+hi)/2
        if fn(mid) < target:
            lo = mid
        else:
            hi = mid
    return (lo+hi)/2


def basis(p, priced):
    rate, x = p["valuation_rate"], int(p["issue_age"])
    fixed = p["product"] == "iswl"
    terminal = 100 if p["mortality"] == "1980_cso_anb" else 121
    n = (terminal if fixed else min(terminal,p["maturity_age"]))-x
    pay = min(n,p["premium_end_age"]-x) if fixed else n
    qs = [qx(p, y) for y in range(n)]
    v = 1/(1+rate)
    cr = annual_credit(p, priced)

    def project(y, start, prem, credits=None):
        fund, pv, disc = start, 0., 1.
        for j in range(y, n):
            fund = step(p, j, fund, prem if j < pay else 0,
                        (credits[1] if j == credits[0] else credits[2]) if credits else cr)
            pv += disc*v*qs[j]*(max(float(p["face"]),fund) if fixed and p["db_option"] != "B" else benefit(p, j, fund))
            disc *= v*(1-qs[j])
        return fund, pv + disc*fund

    # A-585 ¶8(c–e); use scheduled fixed premium, solve flexible premium at issue.
    fixed = p["product"] == "iswl"
    if fixed:
        gmp = float(p["modal_premium"])
    else:
        gmp = solve(lambda gross: project(0, 0, gross)[0], float(p["face"]), float(p["face"]))
    pv0 = project(0, 0, gmp)[1]
    ann = [0.]*(n+1)
    for y in reversed(range(n)):
        ann[y] = float(y < pay)+v*(1-qs[y])*ann[y+1]
    net = pv0/ann[0]
    # A-585 ¶8(f), A-820 ¶11(a,b) (A-585 cites older paragraph numbering).
    cap = wl(p, 0, 19, 1)[0]
    first_death = v*qs[0]*benefit(p, 0, step(p, 0, 0, gmp, cr))
    renewal = (pv0-first_death)/max(ann[0]-1, 1e-15)
    allowance = max(0.,min(renewal, cap)-first_death)/ann[0]
    # A-585 ¶8(e). A roll from issue on the GMP generates the fund at each anniversary.
    funds = [0.]
    for j in range(n):
        funds.append(step(p, j, funds[-1], gmp if j < pay else 0, cr))
    return dict(n=n, gmp=gmp, net=net, allowance=allowance, q=qs, funds=funds,
                ann=ann, pv0=pv0, project=project, fixed=fixed, cr=cr)


def wl(p, y, pay=999, extra=0):
    # A-820 ¶11(a) and docs US statutory: paid-up face already bought is valued
    # as whole life; the same commutations supply the 19-pay cap and AG 38 Step 8(b).
    v, disc, a, b = 1/(1+p["valuation_rate"]), 1., 0., 0.
    for j in range(y, 121-int(p["issue_age"])-extra):
        q = qx(p, j, plus_age=extra)
        if j-y < pay:
            a += disc
        b += disc*v*q
        disc *= v*(1-q)
    return float(p["face"])*b/a if a else 0, b


def model585(p, b, months, av, pua, credits, prefix):
    y, rem = divmod(months, 12)
    w = rem/12

    def annual(j):
        if j >= b["n"]:
            return dict(gmf=b["funds"][-1], ratio=1, pvfb=0, npr=0,
                        crvm_allowance=0, alternative=0, value=0, paidup=0)
        gmf = b["funds"][j]
        # A-585 ¶8(a,d,i): greater of fund and AV for guaranteed benefits, ratio
        # capped at one for flexible and one for fixed. No structural change ¶8(g,h).
        r = 1 if b["fixed"] or gmf <= 0 else max(0., min(1., av/gmf))
        pv = b["project"](j, max(gmf, av), b["gmp"], credits)[1]
        a = b["ann"][j]
        npr = (pv-b["net"]*a)*r
        c = b["allowance"]*a*r
        # A-585 ¶¶12–13, docs §5B alternative: cap the modified net premium at GMP.
        alt = (pv-b["gmp"]*a)*r if a and b["gmp"] < b["net"]+b["allowance"] else npr-c
        pa = pua*wl(p,j)[1] if b["fixed"] else 0.
        out = dict(gmf=gmf, ratio=r, pvfb=pv, npr=npr, crvm_allowance=c,
                   alternative=alt, value=max(0., npr-c+pa, alt+pa))
        if b["fixed"]:
            out["paidup"] = pa
        return out

    # Product docs US statutory: evaluate both anniversaries with month-end AV.
    left, right = annual(y), annual(y+1) if w else None
    values = {k: (a*(1-w)+right[k]*w if right else a) for k, a in left.items() if k != "paidup" or b["fixed"]}
    values.update(gmp=b["gmp"], net_premium=b["net"],
                  modified_net_premium=b["net"]+b["allowance"], issue_pvfb=b["pv0"])
    return {prefix+k: a for k,a in values.items()}


def term_guarantees(p, g, months, surrender, paid, due, active):
    # Model 830 §7 / A-830 ¶¶29–32. AG 38 §8E Method I design 2, Steps 1–8.
    # Level minimum premiums yield one segment (A-830 ¶5, R at least 1).
    x, f, v = int(p["issue_age"]), float(p["face"]), 1/(1+p["valuation_rate"])
    n, y, rem = g["end_age"]-x, months//12, months%12
    pre = f"sg_{g['name']}_"
    common = dict(end_age=g["end_age"], segment_start=0, segment_end=n,
                  annual_gross=g["annual"], paid=paid, due=due,
                  active=int(active and y < n and int(p["issue_date"][:4]) >= 2000))
    if not common["active"]:
        return {pre+k:z for k,z in dict(common, value=0.).items()}
    q = [qx(p, j) for j in range(n)]
    term, ann = [0.]*(n+1), [0.]*(n+1)
    # AG 38 §8E Step 2 allows limited lapses. Elect no lapses for steps 2 and 5.
    for j in reversed(range(n)):
        term[j] = v*(q[j]*f+(1-q[j])*term[j+1])
        ann[j] = 1+v*(1-q[j])*ann[j+1]
    one_year = v*q[0]*f
    first_allowance = (min(wl(p, 0, 19, 1)[0], (term[0]-one_year)/max(ann[0]-1, 1e-15))
                       -one_year)
    net = (term[0]+first_allowance)/ann[0]

    # A-830 ¶¶11,17 and 31. Hold deficiency on lower guaranteed gross premium.
    def parts(j):
        basic = max(0., term[j]-net*ann[j])
        if j == 0:
            deficiency = (max(0., net-g["annual"])*(ann[0]-1)
                          +max(0., net-first_allowance-g["annual"]))
        else:
            deficiency = max(0., term[j]-min(net,g["annual"])*ann[j]-basic)
        return basic, deficiency

    w = rem/12
    b1,d1 = parts(y)
    b2,d2 = parts(y+1)
    lerp = lambda a,b:(1-w)*a+w*b
    basic, deficiency = lerp(b1,b2), lerp(d1,d2)
    single = lerp(term[y],term[y+1])
    excess = paid-due
    if int(p["issue_date"][:4]) >= 2020:
        # Compatibility control only, excluded from the official AG 38 route.
        # Model 830 §6E, reserve at start rather than maturity of next modal payment.
        unearned = (1-w)*(net-first_allowance if y == 0 else net) if rem else 0.
        start = basic+unearned
        common.update(value=start+deficiency,basic=start,deficiency=deficiency,
                      single_premium=single,net_premium=net)
        return {pre+k:z for k,z in common.items()}
    # AG 38 §8E Step 4. In this cumulative design funding is the PV of the
    # remaining minimum premiums plus the observed positive prefunding, / 0.93.
    remaining = g["annual"]*lerp(ann[y],ann[y+1])
    full_pay = (remaining+max(0,excess))/.93
    ratio = max(-1.,min(1.,excess/full_pay)) if full_pay > 0 else 0.
    start = basic+deficiency
    # Step 6 negative correction uses the available Method I level premium
    # deficiency-at-issue proxy. Method II payment-pattern optimization is excluded.
    issue_deficiency = parts(0)[1]
    net_add = (ratio*(single-start) if excess >= 0 else
               ratio*basic-deficiency+max(0.,issue_deficiency*(1-paid/max(due+remaining,1e-15))))
    wl_net = wl(p, 0)[0]
    sc_scale = (term[0]/ann[0])/wl_net if wl_net else 0.
    cap = min(start+net_add,single)
    floor = start if excess >= 0 else start+net_add
    sg = max(0.,floor,cap-sc_scale*surrender)
    common.update(value=sg, basic=basic, deficiency=deficiency, net_premium=net,
                  level_net_premium=term[0]/ann[0], whole_life_net_premium=wl_net,
                  single_premium=single, excess=excess, funding_denominator=full_pay,
                  funding_ratio=ratio, adjusted_cap=cap, surrender_scale=sc_scale,
                  adjusted_after_surrender=cap-sc_scale*surrender, floor=floor)
    return {pre+k:z for k,z in common.items()}


def month_count(valuation, issue):
    v, i = date.fromisoformat(valuation), date.fromisoformat(issue)
    return (v.year-i.year)*12+v.month-i.month+1


def monthly_history(p, months):
    # Product overview §3.2 premium timing. Only synthetic/pre-observation
    # history uses this contractual reconstruction; subsequent UL uses supplied data.
    paid = float(p["modal_premium"])
    return [(paid if m % 12 == 0 and m < 12*(p["premium_end_age"]-int(p["issue_age"])) else 0.)
            for m in range(months)]


def guarantee_inputs(p, months, row):
    values = {}
    for g in p["guarantees"]:
        name = g["name"]
        m = min(months, (g["end_age"]-int(p["issue_age"]))*12)
        factor = (1+g["interest"])**(1/12)
        hist = monthly_history(p, m)
        paid = sum(x*factor**(m-j-1) for j,x in enumerate(hist))
        due = sum(g["annual"]/12*factor**j for j in range(m))
        k = lambda suffix: str(row.get(f"sg_{name}_{suffix}", "")).strip()
        if k("premiums_paid"):
            paid = float(k("premiums_paid"))
        if k("minimum_due"):
            due = float(k("minimum_due"))
        active = bool(float(k("pass"))) if k("pass") and not g["interest"] else True
        # The only synthetic negative case with a permanent loss is a specified
        # guarantee; a cumulative test can be made good later.
        values[name] = paid,due,active
    return values


def optional(row, keys, fallback):
    return next((float(row[k]) for k in keys if k in row and row[k] != ""), fallback)


def calc(p, b, ib, elapsed, m, row, origin):
    months = elapsed+m
    y = months//12
    av = optional(row, ("account_value_eom", "account_value_per_policy"), float(p["account_value"]))
    count = optional(row, ("inforce_eom", "policy_count"), float(p["policy_count"]))
    if m and count > 0 and "account_value_eom" in row:
        av /= count
    pua = optional(row, ("paidup_face", "pua_face_eom"), float(p.get("paidup_face", 0)))
    surrender = min(av, sc(p, y))
    s = dict(id=p["id"], product=p["product"], month=m,
             policy_month=months, policy_year=y+1, attained_age=int(p["issue_age"])+y,
             input_source=origin,
             guarantee_scope=("provisional fixed-face surrogate"
                              if p["product"] == "iul" and p["db_option"] == "B" and p["guarantees"]
                              else "legacy compatibility, AG 38 excluded"
                              if p["guarantees"] and int(p["issue_date"][:4]) >= 2020
                              else "as modeled"),
             band=p["band"], mortality=p["mortality"],
             smoker=p["smoker"], uw_class=p["uw_class"], valuation_rate=p["valuation_rate"],
             current_qx=(b["q"][y] if y < b["n"] else 0), account_value=av,
             surrender_charge=surrender, inforce=count)
    if y >= b["n"] or count <= 0:
        return dict(s, reserve_per_policy=0, reserve_total=0, winner="no in-force exposure")
    w = p.get("indexed_fraction")
    if ib:
        strat_total = float(row.get("av_FIXED",0))+float(row.get("av_INDEX",0))
        if strat_total > 0:
            w = float(row["av_INDEX"])/strat_total
    floor_credit = .02*(1-w)+w*p["index_floor"] if ib else None
    s.update(model585(p,b,months,av,pua,(y,floor_credit,floor_credit) if ib else None,"a585_"))
    candidates = {"A-585":s["a585_value"]}
    if ib:
        # AG 36 CRVM with UMV (2). At most the current term uses its in-progress return.
        tm = p["term_months"]
        em = months%tm
        realized = optional(row, ("index_return_to_date",), p["index_to_date"] if not m else 0.)
        price, accrued = option(p, em, realized)
        credit = floor_credit+w*accrued
        renewal = floor_credit+w*option(p)[1]
        s.update(ag36_option_cost=price, ag36_accumulated_option_cost=accrued,
                 ag36_current_credit=credit, ag36_renewal_credit=renewal,
                 ag36_index_weight=w, ag36_remaining_term_months=tm-em)
        s.update(model585(p,ib,months,av,pua,(y,credit,renewal),"ag36_"))
        candidates["AG 36"] = s["ag36_value"]
    for g in p["guarantees"]:
        args = guarantee_inputs(p, months,row)[g["name"]]
        s.update(term_guarantees(p,g,months,surrender,*args))
        candidates["AG 38 "+g["name"]] = s[f"sg_{g['name']}_value"]
    if p["product"] == "ul" and int(p["issue_date"][:4]) >= 2020:
        candidates.update({"Model 830 §7 "+g["name"]:candidates.pop("AG 38 "+g["name"]) for g in p["guarantees"]})
    winner = max(candidates,key=candidates.get)
    return dict(s, winner=winner, reserve_per_policy=candidates[winner],
                reserve_total=candidates[winner]*count)


def write_csv(path, rows):
    fields = list(dict.fromkeys(k for r in rows for k in r))
    with path.open("w",newline="") as f:
        w=csv.DictWriter(f,fieldnames=fields)
        w.writeheader()
        w.writerows(rows)


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--nonreserve-dir", type=Path, default=HERE/"sanitized")
    parser.add_argument("--out", type=Path, default=HERE)
    args=parser.parse_args()
    bycase={}
    fixtures = json.loads((HERE/"fixtures.json").read_text())
    for f in fixtures.copy():
        if f["case"] == "feature_rich":
            fixtures.append(dict(f, case="feature_control", guarantees=[],
                                 cashflows_id=f["id"]+"-control"))
    for p in fixtures:
        elapsed = month_count(p["valuation_date"],p["issue_date"])
        b, ib = basis(p,False),basis(p,True) if p["product"]=="iul" else None
        rows=bycase.setdefault(p["case"],[])
        path = args.nonreserve_dir/f"{p.get('cashflows_id', p['id'])}_cashflows.csv" if args.nonreserve_dir else None
        openrow = {}
        if args.nonreserve_dir:
            filename = args.nonreserve_dir/"opening_nonreserve.csv"
            if filename.is_file():
                openrow = next((r for r in read(filename) if r["id"] == p["id"]),{})
        rows.append(calc(p,b,ib,elapsed,0,openrow,"opening in-force manifest"))
        if p["case"]=="valuation_sample":
            continue
        if path and path.is_file():
            entries, source = read(path), "sanitized projection"
        else:
            raise FileNotFoundError(f"missing sanitized cash flows for {p['id']} ({p['case']})")
        for r in entries:
            rows.append(calc(p,b,ib,elapsed,int(r["month"]),r,source))
    args.out.mkdir(parents=True,exist_ok=True)
    for name,rows in bycase.items():
        write_csv(args.out/f"{name}.csv",rows)


if __name__ == "__main__":
    main()
