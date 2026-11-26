"""Independent check of the indexed universal life statutory reserve (UC2b).

AG 36's CRVM with updated market values on Model 585, floored at the Model 585 reserve of the
same policy with no indexed benefit (issues to 2019), and the VM-20 net premium reserve's All
Other route over it (issues from 2020: the 2017 CSO at the standard valuation rate, deaths x
i/delta, the floors of 3.D.2), recomputed from the raw inputs for the fixture line
testdata/us_stat/fixture_iul_reserve.yaml, with its own option formula (Black-Scholes on a
lognormal index: a capped credit a call spread, a participation credit a scaled call), its own
guaranteed fund roll, guaranteed maturity premium solve, CRVM allowance and Model 585 sections
5A and 5B. The engine's outputs supply only the values compared and, as for the universal life
checks, the account value per strategy at each month-end (the allocation held at that
valuation date).

Option costs: each index strategy's term credit above its floor, priced at the band's flat
risk-free rate and the index's dividend yield and volatility where given. A term in progress
at a valuation date is priced for the
time left, on the index movement so far and its declared parameter;
every later term as if it began on the valuation date; each accumulated to its term's end at
the valuation rate and added to the floor in the year the term ends; the fixed account at its
guaranteed rate; weighted by the valuation date's allocation. Issue quantities on the premium
allocation and issue-date option costs. Month-ends: the anniversaries on each side on the
month-end's account value and credits, interpolated. On the VM-20 route the anniversary
reserves take the opening allocation and use the opening value of the term in progress there.

These calculations have not been vetted. Do not rely on them for valuation reporting.
Usage: python3 check/independent_iul_reserve.py ROOT [MODEL]
"""
import csv
import datetime as dt
import math
import os
import subprocess
import sys

import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.ul_raw import gpt
from _lib import ul_death_benefit
from _lib.tables import by_issue_age_and_year
from _lib.tables import decrement_dicts
from _lib.uf4 import close_market, isolated_line
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402

root, MODEL = model_paths()
PROJECTION = os.path.join(MODEL, "us_stat", "fixture_iul_reserve.yaml")
TOL = 1e-6  # per 1,000 of face
VERBOSE = os.environ.get("CHECK_VERBOSE") == "1"


def rel(base, path):
    return os.path.normpath(os.path.join(os.path.dirname(base), path))


def read_csv(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


def select_ultimate(path, keyed):
    """A select and ultimate table: rate(issue_age, policy_year), for the row key."""
    rows = decrement_dicts(path)
    durations = [k for k in rows[0] if k.startswith("dur")]
    period = len(durations)
    tables = {}
    for row in rows:
        key = tuple(row.get(k, "") for k in ("sex", "smoker", "uw_class")) if keyed else ()
        select, ultimate = tables.setdefault(key, ({}, {}))
        age = int(row["issue_age"])
        select[age] = [float(row[d]) for d in durations]
        ultimate[age + period] = float(row["ultimate"])
    def table(key):
        select, ultimate = tables[key]
        last = max(ultimate)
        def rate(x, y):
            if y <= period and x in select:
                return select[x][y - 1]
            return ultimate[min(x + y - 1, last)] if x + y - 1 >= min(ultimate) else ultimate[min(ultimate)]
        rate.last = last
        return rate
    return table


def ncdf(x):
    return 0.5 * math.erfc(-x / math.sqrt(2))


def call(spot, strike, years, rf, dy, vol):
    """A European call on the index (Black-Scholes), per unit of the term's starting level."""
    r, q = math.log1p(rf), -math.log1p(-dy)
    if strike <= 0:
        return spot * math.exp(-q * years) - strike * math.exp(-r * years)
    sd = vol * math.sqrt(years)
    fwd = spot * math.exp((r - q) * years)
    if sd == 0:
        return max(fwd - strike, 0) * math.exp(-r * years)
    d1 = (math.log(spot / strike) + (r - q) * years + sd * sd / 2) / sd
    return spot * math.exp(-q * years) * ncdf(d1) - strike * math.exp(-r * years) * ncdf(d1 - sd)


def by_year(value, py, default):
    if value is None:
        return default
    seq = value if isinstance(value, list) else [value]
    return float(seq[min(py - 1, len(seq) - 1)]) if seq else default


def credit_above_floor(s, py, spot, years, current, market):
    """The market value of the term's credit above its floor (floor 0, multiplier 1)."""
    rf, dy, vol = market
    method = s["method"]
    par = by_year(s.get("participation_by_policy_year"), py, 1.0)
    cap = s.get("cap_by_policy_year")
    cap = by_year(cap, py, None) if cap is not None else None
    if method == "cap" and current is not None:
        cap = current
    if method == "participation" and current is not None:
        par = current
    if par <= 0:
        return 0.0
    value = par * call(spot, 1.0, years, rf, dy, vol)
    if cap is not None:
        value -= par * call(spot, 1.0 + cap / par, years, rf, dy, vol)
    return max(value, 0.0)


def guarantee_fixture():
    """Build paired prefunded/low-account and high-account controls on both bases."""
    fixture = yaml.safe_load(open(PROJECTION))
    source = fixture["lines_of_business"][0]
    temp = mkdtemp()
    assumptions_path = rel(PROJECTION, source["assumptions"])
    a = yaml.safe_load(open(assumptions_path))
    if "extends" in a:
        parent = rel(assumptions_path, a["extends"])
        base = yaml.safe_load(open(parent))
        a["indexed_universal_life"] = base["indexed_universal_life"] | a["indexed_universal_life"]
        assumptions_path = parent
    iul = a["indexed_universal_life"]
    for term in ("table", "guaranteed_table"):
        iul["coi"][term] = rel(assumptions_path, iul["coi"][term])
    a["mortality"]["table"] = rel(assumptions_path, a["mortality"]["table"])
    del iul["surrender_charge_per_1000"]
    iul["secondary_guarantees"] = [dict(name="spec", kind="specified_premium",
                                      to_policy_year=20, specified_premium_annual=3000,
                                      catch_up="not_allowed")]
    config_path = rel(PROJECTION, source["reserves"])
    basis_path = rel(config_path, yaml.safe_load(open(config_path))["valuation_basis"])
    b = yaml.safe_load(open(basis_path))
    b["rate_tables"] = {k: rel(basis_path, v) for k, v in b["rate_tables"].items()}
    for band in b["products"]["iul"]["bands"]:
        band["mortality"] = rel(basis_path, band["mortality"])
    b["products"]["iul"]["bands"][0]["options"].update(
        method="net_level", timing="terminal_interpolated", ag38_method="method_i_design_2")
    source_records = read_csv(rel(PROJECTION, source["inforce"]))
    rows = []
    for issue in ("2016-02-01", "2021-02-01"):
        for binding, av, paid in (("sg", "100|100", "150000"), ("fund", "60000|20000", "30000")):
            row = {**source_records[0], "id": f"{binding}_{issue[:4]}", "issue_date": issue,
                   "strategy_values": av, "sg_premiums_paid": paid, "sg_minimum_due": "30000"}
            rows.append(row)
    def dump(name, data):
        with open(os.path.join(temp, name), "w") as f:
            yaml.safe_dump(data, f)
    dump("assumptions.yaml", a)
    dump("basis.yaml", b)
    dump("reserves.yaml", {"method": "us_stat", "valuation_basis": "basis.yaml"})
    with open(os.path.join(temp, "inforce.csv"), "w") as f:
        writer = csv.DictWriter(f, fieldnames=rows[0])
        writer.writeheader()
        writer.writerows(rows)
    line = {**source, "name": "us_iul_sg", "inforce": "inforce.csv",
            "inforce_layout": rel(PROJECTION, source["inforce_layout"]),
            "assumptions": "assumptions.yaml", "reserves": "reserves.yaml"}
    fixture.update(lines_of_business=[line], horizon_years=2)
    path = os.path.join(temp, "projection.yaml")
    dump("projection.yaml", fixture)
    return path, line


def specified_premium_leg(face, q, rate, term, premium, vm20, death_path=None):
    """AG 38 8E or VM-20 3.B.5.c for a level specified premium.

    A supplied death path values the VM-20 guarantee on the fund-dependent
    death benefit. The AG 38 control uses the fixed specified amount.
    """
    v = 1 / (1 + rate)
    immediate = rate / math.log1p(rate) if vm20 else 1.0

    def apvs(t, end, lapse=0.0, av=0.0):
        benefits = death_path(t, end, av) if death_path else {y: face for y in range(t, end)}
        a = A = 0.0
        for y in reversed(range(t, end)):
            discount = (1 - q[y]) * (1 - lapse) * v
            a, A = 1 + discount * a, benefits[y] * q[y] * v * immediate + discount * A
        return a, A

    def allowance(t, end, G, vnp, annuity):
        if t >= end:
            return 0.0
        c = sum(1 / annuity(w) for w in range(1, min(t, 5)))
        return vnp / G * annuity(t) * ((G + 2.5 * face / 1000) / annuity(0) + 0.1 * G * c)

    a0, A0 = apvs(0, term, 0.01 if vm20 else 0.0)
    nlp = A0 / a0

    def guarantee(k, funding, anniversary_funding, gmf_fraction, av):
        t, m = divmod(k, 12)
        f = m / 12
        if t >= term:
            return 0.0
        if vm20:
            due = premium * k / 12
            asg, ffsg, lsg = funding + due, premium * term, premium * ((k + 11) // 12)
            ratio = min(1.0, max(0.0, (ffsg - asg) / (ffsg - lsg))) if ffsg > lsg else float(asg < ffsg)
            lapse = ratio * 0.01 + (1 - ratio) * 0.005 * gmf_fraction
            nsp = (1 - f) * apvs(t, term, lapse, av)[1] + f * apvs(t + 1, term, lapse, av)[1]
            e = allowance(t + bool(m), term, premium, nlp, lambda y: apvs(y, term, 0.01)[0])
            if m:
                e *= ((1 - q[t]) * (1 - lapse) * v) ** (1 - f)
            return min(1.0, max(0.0, asg) / ffsg) * nsp - e

        def anniversary(y):
            a, A = apvs(y, term)
            base = max(0.0, A - nlp * a)
            full = premium * (term - y)
            share = min(1.0, 0.93 * max(0.0, anniversary_funding(y)) / full) if full > 0 else 0.0
            return base, max(0.0, min(A, base + share * (A - base)) - base)

        base0, adjustment0 = anniversary(t)
        base1, adjustment1 = anniversary(t + 1)
        base = (1 - f) * base0 + f * base1
        if m:
            base = max(base, face * q[t] * v * (1 - f))
        return base + (1 - f) * adjustment0 + f * adjustment1

    return guarantee


def index_name(strategy):
    spec = strategy.get("index", {})
    return spec if isinstance(spec, str) else spec.get("name")


def strategy_market(band, strategy):
    pricing = band.get("ag35_pricing", {})
    override = pricing.get("by_index", {}).get(index_name(strategy), {})
    volatility = override.get("volatility", pricing.get("volatility"))
    if "risk_free" not in pricing or volatility is None:
        return None
    dividend_yield = override.get("dividend_yield", pricing.get("dividend_yield", 0))
    return float(pricing["risk_free"]), float(dividend_yield), float(volatility)


def named_index_levels(projection_path, proj):
    layout_path = proj.get("scenarios", {}).get("index")
    if not layout_path:
        return {}
    layout_path = rel(projection_path, layout_path)
    layout = yaml.safe_load(open(layout_path))
    path = rel(layout_path, layout["file"]["path"])
    rows = read_csv(path)
    return {index["index"]: {int(row[layout["time"]["column"]]): float(row[index["column"]])
                             for row in rows if row[layout["scenario"]["column"]] == "1"}
            for index in layout["indices"]}


def recompute(projection_path, line, vm20_only=False, opening_only=False, guarantee_binds=None):
    """Recompute every record of an indexed universal life line on method us_stat (vm20_only:
    its VM-20 records only): the worst difference per 1,000 of face, the AG 36 and VM-20 records
    recomputed and the comparisons made. The UF4 opening-only controls use
    raw policy counts and fund values and require the cash floor not to bind."""
    proj = yaml.safe_load(open(projection_path))
    tmp = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", projection_path, "-lines", line["name"],
                             "-out", tmp, "-detail", "all", "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    run = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if run.returncode:
        raise RuntimeError(f"engine run failed: {run.stderr[-1000:]}")
    out = os.path.join(tmp, line["name"])
    val_date = dt.date.fromisoformat(str(proj["valuation_date"]))
    levels = named_index_levels(projection_path, proj)
    records = read_csv(rel(projection_path, line["inforce"]))
    assumptions_path = rel(projection_path, line["assumptions"])
    a = yaml.safe_load(open(assumptions_path))
    if "extends" in a:
        parent = rel(assumptions_path, a["extends"])
        base = yaml.safe_load(open(parent))
        a["indexed_universal_life"] = base["indexed_universal_life"] | a["indexed_universal_life"]
        assumptions_path = parent
    iul = a["indexed_universal_life"]
    sg = next(iter(iul.get("secondary_guarantees", [])), None)
    if sg and (sg["kind"] != "specified_premium" or iul.get("surrender_charge_per_1000")):
        raise ValueError("the independent IUL guarantee fixture needs a specified premium and zero surrender charge")
    g = iul["charges"]["guaranteed"]
    gcoi = select_ultimate(rel(assumptions_path, iul["coi"]["guaranteed_table"]), False)(())
    corridor = iul.get("corridor", "none")
    if corridor not in ("none", "gpt"):
        raise ValueError(f"unsupported raw IUL corridor: {corridor}")
    factor = gpt if corridor == "gpt" else lambda age: 1.0
    strategies = {s["name"]: s for s in iul["strategies"]}
    reserves_path = rel(projection_path, line["reserves"])
    basis_path = rel(reserves_path, yaml.safe_load(open(reserves_path))["valuation_basis"])
    basis = yaml.safe_load(open(basis_path))
    bands = basis["products"]["iul"]["bands"]
    summary = {r["id"]: r for r in read_csv(os.path.join(out, "policy_summary.csv"))}
    if sorted(summary) != sorted(r["id"] for r in records):
        raise ValueError("policy summary ids differ from the in-force file")
    worst, comparisons, vm20_records, legacy_records = 0.0, 0, 0, 0
    for rec in records:
        issue = dt.date.fromisoformat(rec["issue_date"])
        band = next(b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"])))
        vm20 = band["options"]["method"] == "vm20_npr"
        if vm20_only and not vm20:
            continue
        x, face = int(rec["issue_age"]), float(rec["face"])
        increasing = rec["db_option"] == "B"

        def death(av, t):
            if increasing:
                return ul_death_benefit.increasing_benefit(face, av, factor(x + t))
            return max(face, av, factor(x + t) * av)

        start = (val_date.year - issue.year) * 12 + val_date.month - issue.month + (1 if val_date.day >= issue.day - 1 else 0)
        if int(summary[rec["id"]]["duration_months_at_start"]) != start:
            raise ValueError(f"{rec['id']}: duration at start {summary[rec['id']]['duration_months_at_start']}, computed {start}")
        vq_table = select_ultimate(rel(basis_path, band["mortality"]), True)(
            (rec["sex"], {"nonsmoker": "NS", "smoker": "SM"}[rec["smoker"]], ""))
        n = min(int(iul["maturity_age"]), vq_table.last + 1) - x
        vq = [vq_table(x, y) for y in range(1, n + 1)]
        gq = [min(max(gcoi(x, y) / 1000, 0.0), 1.0) for y in range(1, n + 1)]
        i = vm20_rate(basis, basis_path, band, issue, vq_table.last + 1 - x) if vm20 else float(band["valuation_rate"]["fixed"])
        claims = i / math.log1p(i) if vm20 else 1.0
        term = sg["to_policy_year"] if sg else 0
        required = float(sg["specified_premium_annual"]) if sg else 0.
        if sg:
            from _lib.vm20_raw import valuation_rate
            ib = valuation_rate({**band["valuation_rate"], "formula": "vm20_npr"}, basis["rate_tables"],
                                basis_path, issue.year, vq_table.last + 1 - x) if vm20 else i
            opening_funding = float(rec["sg_premiums_paid"]) - float(rec["sg_minimum_due"])

            def anniversary_funding(y):
                # Annual premiums at the beginning of the policy year. The
                # test fixture starts on a policy anniversary and has no withdrawals.
                return opening_funding + (y - start // 12) * (float(rec["modal_premium"]) - required)

        binding_gap = None
        names = rec["strategies"].split("|")
        held = [strategies[nm] for nm in names]
        values = [float(v) for v in rec["strategy_values"].split("|")]
        alloc = [float(v) for v in rec["strategy_premium_allocation"].split("|")] if rec["strategy_premium_allocation"] else values
        current = [None] * len(names)
        if rec["strategy_current_rates"]:
            current = [float(v) if v else None for v in rec["strategy_current_rates"].split("|")]
        elapsed = int(rec["term_months_elapsed"]) if rec["term_months_elapsed"] else start
        term_start = [((start - elapsed) % s["term_months"]) if s["method"] != "fixed" else 0 for s in held]
        markets = [strategy_market(band, s) for s in held]

        def shares(w):
            tot = sum(max(v, 0) for v in w)
            return [max(v, 0) / tot for v in w] if tot > 0 else [1 / len(w)] * len(w)

        def state_at(k):
            """Each strategy's term in progress: start month, pricing month, spot, declared."""
            out = []
            for j, s in enumerate(held):
                if s["method"] == "fixed":
                    out.append(None)
                    continue
                tm = s["term_months"]
                ts = k - (k - term_start[j]) % tm
                if index := index_name(s):
                    if ts < start:
                        raise ValueError(f"{rec['id']}: a named index term in progress before the projection start")
                    spot = levels[index][k - start] / levels[index][ts - start]
                else:
                    # The fixed-growth fixture layout supplies no return history.
                    spot = (1 + float(s["index"]["fixed_growth"])) ** ((k - max(ts, start)) / 12)
                out.append((ts, k, spot, current[j] if ts <= start else None))
            return out

        def credits(k, w, state, options):
            c = [0.0] * n
            for j, s in enumerate(held):
                floor = float(s.get("floor", 0))
                if s["method"] == "fixed":
                    for t in range(n):
                        c[t] += w[j] * floor
                    continue
                tm = s["term_months"]
                for t in range(n):
                    end = 12 * (t + 1)
                    if (end - term_start[j]) % tm:
                        continue
                    ts = end - tm
                    rate = floor
                    if options and (market := markets[j]):
                        py = max(ts, 0) // 12 + 1
                        st = state[j] if state is not None else None
                        if st is not None and ts <= k < end and st[0] == ts:
                            years = (end - st[1]) / 12
                            cost = credit_above_floor(s, py, st[2], years, st[3], market)
                        else:
                            years = tm / 12
                            cost = credit_above_floor(s, py, 1.0, years, None, market)
                        rate += cost * (1 + i) ** years
                    c[t] += w[j] * rate
            return c

        load = lambda t: by_year(g["premium_load_by_policy_year"], t + 1, 0)
        fee = lambda t: 12 * (float(g["policy_fee_monthly"]) + by_year(g["per_1000_face_monthly_by_policy_year"], t + 1, 0) * face / 1000)
        pct = float(g["pct_of_av_annual"])

        def roll(credit):
            def f(av, prem, t):
                aa = av + prem * (1 - load(t)) - fee(t)
                aa -= pct * max(aa, 0)
                ic = credit[t]
                if increasing:
                    return ul_death_benefit.increasing_fund(aa, av, gq[t], ic, face, factor(x + t))
                db = max(face, factor(x + t) * av) if factor(x + t) > 1 else face
                if gq[t] >= 1 or aa * (1 + ic) >= db:
                    return aa * (1 + ic)
                return (aa - gq[t] * (db / (1 + ic) - aa) / (1 - gq[t])) * (1 + ic)
            return f

        v = 1 / (1 + i)

        def ann(t):
            s_, pp = 0.0, 1.0
            for kk in range(t, n):
                s_ += pp
                pp *= (1 - vq[kk]) * v
            return s_

        def benefits(rl, G, t, s0):
            pv, pp, d, s_ = 0.0, 1.0, 1.0, s0
            for kk in range(t, n):
                s_ = rl(s_, G, kk)
                d *= v
                pv += pp * vq[kk] * d * death(s_, kk) * claims
                pp *= 1 - vq[kk]
            return pv + pp * d * s_

        cap_q = [vq_table(x + 1, y) for y in range(1, vq_table.last - x + 1)]
        a19 = sum(math.prod(1 - z for z in cap_q[:kk]) * v ** kk for kk in range(min(19, len(cap_q))))
        A19 = sum(math.prod(1 - z for z in cap_q[:kk]) * cap_q[kk] * v ** (kk + 1) * claims for kk in range(len(cap_q)))

        def issue_quantities(rl):
            def fund(G):
                f = [0.0]
                for t in range(n):
                    f.append(rl(f[-1], G, t))
                return f
            lo, hi = 0.0, face
            while fund(hi)[n] < face:
                hi *= 2
            for _ in range(200):
                mid = (lo + hi) / 2
                lo, hi = (mid, hi) if fund(mid)[n] < face else (lo, mid)
            G = (lo + hi) / 2
            f = fund(G)
            pvfb0, a0 = benefits(rl, G, 0, 0.0), ann(0)
            b1 = death(f[1], 0) * v * vq[0] * claims
            allowance = 0.0 if sg else max(min((pvfb0 - b1) / (a0 - 1), face * A19 / a19) - b1, 0.0)
            return G, f, pvfb0, a0, allowance, (pvfb0 + allowance) / a0

        issue_w = shares(alloc)
        ag36 = issue_quantities(roll(credits(0, issue_w, None, True)))
        flo = issue_quantities(roll(credits(0, issue_w, None, False)))

        def guaranteed_deaths(t, end, av):
            values = {}
            guaranteed_roll = roll(credits(0, issue_w, None, True))
            for y in range(t, end):
                av = max(0., guaranteed_roll(av, required, y))
                values[y] = death(av, y)
            return values

        if sg:
            guarantee = specified_premium_leg(face, vq, ib, term, required, vm20, guaranteed_deaths if increasing else None)

        if VERBOSE:
            print(f"  {rec['id']}: n {n}, G {ag36[0]:.6f} / {flo[0]:.6f}, gq {gq[:4]}, vq {vq[:4]}, "
                  f"credits {credits(0, issue_w, None, True)[:3]}, allowance {ag36[4]:.6f}, vnp {ag36[5]:.6f}, pvfb0 {ag36[2]:.6f}")

        def m585(q_, rl, t, pv):
            G, f, pvfb0, a0, allowance, vnp = q_
            if t >= n:
                return 0.0
            r = min(1.0, max(pv, 0) / f[t]) if f[t] > 0 else 1.0
            A, at = benefits(rl, G, t, max(pv, f[t])), ann(t)
            res = r * (A - pvfb0 * at / a0) - r * allowance * at / a0
            if sg and vm20:
                c = sum(1 / ann(w) for w in range(1, min(t, 5)))
                balance = vnp / G * at * ((G + 2.5 * face / 1000) / a0 + 0.1 * G * c)
                res -= r * balance
            elif G < vnp:
                res = max(res, r * (A - G * at))
            return max(res, 0.0)

        def interp(k, f):
            t0, s_ = k // 12, (k % 12) / 12
            return f(t0) if s_ == 0 else (1 - s_) * f(t0) + s_ * f(t0 + 1)

        rows = read_csv(os.path.join(out, rec["id"] + "_cashflows.csv"))
        open_w, open_state = shares(values), state_at(start)

        def reserve_at(k, av, w, state, funding=0., passing=True):
            if sg:
                ra, rf_ = roll(credits(k, w, state, True)), roll(credits(k, w, state, False))
                fund = max(interp(k, lambda t: m585(ag36, ra, t, av)),
                           interp(k, lambda t: m585(flo, rf_, t, av)))
                gmf = interp(k, lambda t: ag36[1][min(t, n)])
                fraction = min(1.0, max(0.0, av) / gmf) if gmf > 0 else 1.0
                guaranteed = guarantee(k, funding, anniversary_funding, fraction, av) if passing else 0.0
                nonlocal binding_gap
                if binding_gap is None:
                    binding_gap = guaranteed - fund
                reserve = max(fund, guaranteed)
                if vm20 and k // 12 < n:
                    reserve = max(reserve, vq[k // 12] / 12 * max((death(av, k // 12) if increasing else face) - av, 0))
                return reserve
            if vm20:
                def anniversary(t):
                    kk = 12 * t
                    st = []
                    for j, s in enumerate(held):
                        if s["method"] == "fixed":
                            st.append(None)
                            continue
                        tm = s["term_months"]
                        ts = kk - (kk - term_start[j]) % tm
                        o = open_state[j]
                        if o[0] == ts:
                            st.append(o if start % 12 else (ts, kk, o[2], o[3]))
                        else:
                            st.append((ts, kk, 1.0, None))
                    return max(m585(ag36, roll(credits(kk, open_w, st, True)), t, av),
                               m585(flo, roll(credits(kk, open_w, st, False)), t, av))
                r = interp(k, anniversary)
                t0 = k // 12
                if t0 < n:
                    r = max(r, vq[t0] / 12 * max((death(av, k // 12) if increasing else face) - av, 0))
                return r
            ra, rf_ = roll(credits(k, w, state, True)), roll(credits(k, w, state, False))
            return interp(k, lambda t: max(m585(ag36, ra, t, av), m585(flo, rf_, t, av)))

        # The valuation date.
        inforce0 = float(rec["policy_count"]) if opening_only else float(rows[0]["inforce_bom"])
        av0 = sum(values) if opening_only else float(rows[0]["account_value_bom"]) / inforce0
        want = reserve_at(start, av0, open_w, open_state, opening_funding if sg else 0.)
        if sg:
            guarantee_wins = rec["id"].startswith("sg_") if guarantee_binds is None else guarantee_binds
            if (guarantee_wins and binding_gap <= 0) or (not guarantee_wins and binding_gap >= 0):
                raise ValueError(f"{rec['id']}: unexpected guarantee minus indexed reserve {binding_gap}")
            if VERBOSE:
                print(f"  {rec['id']}: guarantee less indexed reserve {binding_gap:+.6f} per policy at opening")
        if vm20:
            if opening_only:
                charge = 0.
                if terms := iul.get("surrender_charge_per_1000"):
                    rates = by_issue_age_and_year(rel(assumptions_path, terms["table"]))[x]
                    year = start // 12
                    charge_face = float(rec["surrender_charge_face"] or face)
                    charge = (rates[year] if year < len(rates) else 0.) * charge_face / 1000
                cash = max(0., av0 - charge)
                if not want > cash:
                    raise ValueError(f"{rec['id']}: opening-only control requires a binding reserve above its cash floor")
            else:
                want = max(want, float(summary[rec["id"]]["opening_cash_value_total"]) / float(rec["policy_count"]))
        err = abs(float(summary[rec["id"]]["opening_reserve"]) - want * inforce0) * 1000 / face
        if VERBOSE:
            print(f"  {rec['id']} opening: reserve {summary[rec['id']]['opening_reserve']}, recomputed {want * inforce0:.6f}")
        worst = max(worst, err)
        comparisons += 1
        passing = True
        for t, row in enumerate([] if opening_only else rows):
            if sg:
                passing = passing and float(row["sg_spec_pass"]) == 1
            k = start + t + 1
            n_eom = (float(row["inforce_bom"]) - float(row["deaths"]) - float(row["lapses"])
                     - float(row["maturity_count"]) - float(row["expiries"]))
            got = float(row["reserve_eom"])
            if n_eom <= 0:
                want_total = 0.0
            else:
                av = float(row["account_value_eom"]) / n_eom
                w = shares([float(row["av_" + nm]) for nm in names])
                funding = float(row["sg_spec_premiums_paid"]) - float(row["sg_spec_minimum_due"]) if sg else 0.
                want = reserve_at(k, av, w, state_at(k), funding, passing)
                if vm20:
                    want = max(want, float(row["cash_value_per_policy_eom"]))
                want_total = want * n_eom
            err = abs(got - want_total) * 1000 / face
            if VERBOSE and err > TOL and err > worst:
                print(f"  {rec['id']} month {t + 1}: reserve {got:.6f}, recomputed {want_total:.6f}")
            worst = max(worst, err)
            comparisons += 1
        if vm20:
            vm20_records += 1
            route = "VM-20 NPR, indexed ULSG" if sg else "VM-20 NPR, All Other"
            if route not in summary[rec["id"]]["reserve_method"]:
                raise ValueError(f"{rec['id']}: reserve_method is not the {route} route")
        else:
            legacy_records += 1
            if "AG 36" not in summary[rec["id"]]["reserve_method"]:
                raise ValueError(f"{rec['id']}: reserve_method is not AG 36's")
    return worst, legacy_records, vm20_records, comparisons


def uf4_gate():
    for case, with_guarantee in (("iul_named", False), ("iul_increasing_sg", True)):
        scratch = mkdtemp()
        projection, doc, line = isolated_line(MODEL, scratch, case)
        reserve = line["reserves"]
        basis_path = rel(reserve, yaml.safe_load(open(reserve))["valuation_basis"])
        basis = yaml.safe_load(open(basis_path))
        basis["rate_tables"] = {name: rel(basis_path, path) for name, path in basis["rate_tables"].items()}
        for band in basis["products"]["iul"]["bands"]:
            band["mortality"] = rel(basis_path, band["mortality"])
            if band["options"]["method"] == "vm20_npr":
                band["ag35_pricing"] = close_market(MODEL)
        local_basis = os.path.join(scratch, "basis.yaml")
        local_reserves = os.path.join(scratch, "reserves.yaml")
        with open(local_basis, "w") as f:
            yaml.safe_dump(basis, f)
        with open(local_reserves, "w") as f:
            yaml.safe_dump({"method": "us_stat", "valuation_basis": local_basis}, f)
        line["reserves"] = local_reserves
        projection.write_text(yaml.safe_dump(doc))
        worst, legacy, vm20, comparisons = recompute(str(projection), line, vm20_only=True,
                                                     opening_only=True, guarantee_binds=with_guarantee)
        if legacy != 0 or vm20 != 1 or comparisons != 1 or worst > TOL:
            raise ValueError(f"UF4 {case}: {vm20} VM-20 records, {comparisons} comparisons, error {worst:.3g}")
        print(f"UF4 {case}: VM-20 opening NPR independently recomputed, difference {worst:.3g} per 1,000")


def midterm_fixture():
    """Put the VM-20 two-year strategy six months from the end of its current term."""
    scratch = mkdtemp()
    doc = yaml.safe_load(open(PROJECTION))
    doc["valuation_date"] = "2031-07-31"
    line = doc["lines_of_business"][0]
    for key in ("inforce", "inforce_layout", "assumptions", "reserves"):
        line[key] = rel(PROJECTION, line[key])
    record = next(rec for rec in read_csv(line["inforce"]) if rec["id"] == "IUL_V_F45")
    # Make the indexed fund reserve bind above the cash and mortality floors.
    record.update(term_months_elapsed="18", strategies="PAR2Y", strategy_values="500000",
                  strategy_premium_allocation="1", surrender_charge_face="200000000")
    line["inforce"] = os.path.join(scratch, "inforce.csv")
    with open(line["inforce"], "w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=record.keys())
        writer.writeheader()
        writer.writerow(record)
    path = os.path.join(scratch, "projection.yaml")
    with open(path, "w") as f:
        yaml.safe_dump(doc, f)
    return path, line


def main():
    uf4_gate()
    line = yaml.safe_load(open(PROJECTION))["lines_of_business"][0]
    worst, legacy_records, vm20_records, comparisons = recompute(PROJECTION, line)
    print(f"{os.path.basename(PROJECTION)} line {line['name']}: {legacy_records} AG 36 records, {vm20_records} VM-20 records, "
          f"{comparisons} comparisons, worst {worst:.2e} per 1,000")
    sg_projection, sg_line = guarantee_fixture()
    sg_worst, sg_legacy, sg_vm20, sg_comparisons = recompute(sg_projection, sg_line)
    print(f"{sg_line['name']}: {sg_legacy} AG 38 and {sg_vm20} VM-20 guarantee records, "
          f"{sg_comparisons} comparisons, worst {sg_worst:.2e} per 1,000")
    midterm_path, midterm_line = midterm_fixture()
    midterm_worst, _, midterm_records, midterm_comparisons = recompute(midterm_path, midterm_line, vm20_only=True)
    print(f"IUL_V_F45 valued six months before term end: {midterm_comparisons} comparisons, "
          f"worst {midterm_worst:.2e} per 1,000")
    worst = max(worst, sg_worst, midterm_worst)
    if midterm_records != 1 or midterm_comparisons == 0:
        print("FAIL: no midterm indexed universal life record recomputed")
        return 1
    if legacy_records == 0 or vm20_records == 0 or sg_legacy != 2 or sg_vm20 != 2:
        print("FAIL: no indexed universal life record recomputed on one of the bases")
        return 1
    if not worst <= TOL:
        print(f"FAIL indexed universal life reserve: difference {worst:.2e} above {TOL:g} per 1,000")
        return 1
    return 0


def vm20_rate(basis, basis_path, band, issue, guarantee_years):
    """The band's life_svl rate, the standard valuation law's (3.B.6), from the raw Moody's
    series and the formula's seed."""
    spec = band["valuation_rate"]
    if spec.get("formula") != "life_svl":
        raise ValueError("unsupported VM-20 band rate")
    from _lib import vm20_raw  # the raw reader of the series and the formula
    return vm20_raw.valuation_rate(spec, basis["rate_tables"], basis_path, issue.year, guarantee_years, calendar=True)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (AssertionError, FileNotFoundError, KeyError, ValueError, RuntimeError,
            OverflowError, ZeroDivisionError) as exc:
        print(f"FAIL indexed universal life reserve: {exc}")
        sys.exit(1)
