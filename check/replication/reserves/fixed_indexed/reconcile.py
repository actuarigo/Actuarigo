"""Open-room AG35 comparison. Only the last step reads engine reserves."""
import argparse
import csv
import math
from pathlib import Path
from statistics import NormalDist

from fixtures import COMMON, MORT, BANDS, models
from rebuild import annuity, call, input_values, mortality, state, write

N = NormalDist()


def rows(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(f))


def term_call(spot, lo, hi, years, strike, rate, vol):
    """Expected excess of capped credit over strike (AG35 Att. 1, step 1)."""
    rf = math.log1p(rate)
    lo_ = max(lo, strike)
    if hi <= lo_:
        return max(lo-strike, 0)
    return (max(lo-strike, 0) +
            (call(spot, 1+lo_, years, rf, vol, 0) -
             call(spot, 1+hi, years, rf, vol, 0)) * (1+rate)**years)


def outcomes(spot, lo, hi, years, rf, vol):
    """Bounded lognormal credit distribution using two moments per probability cell."""
    sd = vol*math.sqrt(years)
    f = spot*(1+rf)**years
    p, q = (N.cdf((math.log((1+x)/f)+sd**2/2)/sd) for x in (lo, hi))
    result = [(lo, p), (hi, 1-q)]
    for i in range(16):
        left, right = p+(q-p)*i/16, p+(q-p)*(i+1)/16
        if right-left < 1e-15:
            continue
        a, b = N.inv_cdf(left), N.inv_cdf(right)
        w = right-left
        mean = f*(N.cdf(b-sd)-N.cdf(a-sd))/w
        var = max(f*f*math.exp(sd*sd)*(N.cdf(b-2*sd)-N.cdf(a-2*sd))/w-mean*mean, 0)
        x, y = f*math.exp(sd*a-sd*sd/2), f*math.exp(sd*b-sd*sd/2)
        variance = min(var, max((mean-x)*(y-mean), 0))
        if variance == 0:
            result.append((mean-1, w))
            continue
        sd_points = math.sqrt(variance)
        low, high = mean-sd_points, mean+sd_points
        if low < x:
            low, high = x, mean+variance/(mean-x)
        if high > y:
            low, high = mean-variance/(y-mean), y
        lower_weight = (high-mean)/(high-low)
        result.extend([(low-1, w*lower_weight), (high-1, w*(1-lower_weight))])
    return [(x, w) for x, w in result if w > 0]


# The fixes' rules, on by default. The switches exist only to size each
# rule's effect in the report: --without-maturity-grid (ACT-11, #505) and
# --without-maturity-benefit (ACT-13, #510).
MATURITY_GRID = True
MATURITY_NO_CHARGE = True
# A grid that runs to maturity resets the indexed account up to 37 times,
# and the separate account points multiply by about 34 at each reset. Above
# COMPRESS_ABOVE points the fund distribution is merged into BUCKETS
# log-spaced buckets, each kept as at most two points with the bucket's
# mass, mean and variance, so the expected option payoffs lose only third
# order terms. The three-year grids never reach the limit and stay exact.
COMPRESS_ABOVE = 4000
BUCKETS = 500


def compress(points):
    if len(points) <= COMPRESS_ABOVE:
        return points
    zero = sum(m for x, m in points if x <= 0)
    live = [(x, m) for x, m in points if x > 0 and m > 0]
    result = [(0., zero)] if zero else []
    if not live:
        return result
    lo = math.log(min(x for x, _ in live))
    width = math.log(max(x for x, _ in live))-lo
    buckets = {}
    for x, m in live:
        i = min(BUCKETS-1, int((math.log(x)-lo)/width*BUCKETS)) if width > 0 else 0
        buckets.setdefault(i, []).append((x, m))
    for i in sorted(buckets):
        group = buckets[i]
        mass = sum(m for _, m in group)
        mean = sum(x*m for x, m in group)/mass
        var = sum(m*(x-mean)**2 for x, m in group)/mass
        x_lo, x_hi = min(x for x, _ in group), max(x for x, _ in group)
        if x_hi-x_lo <= 1e-12*mean or not x_lo < mean < x_hi:
            result.append((mean, mass))
            continue
        sd = math.sqrt(var)
        low, high = mean-sd, mean+sd
        if low < x_lo:
            low, high = x_lo, mean+var/(mean-x_lo)
        if high > x_hi:
            low, high = mean-var/(x_hi-mean), x_hi
        lower = (high-mean)/(high-low)
        result.extend([(low, mass*lower), (high, mass*(1-lower))])
    return result


def candidates(p, record, q, k, values, cash, minimum, rc, ra, trace=None):
    """AG33 Text ¶1, 4.A–C and AG35 Att. 1, steps 1–4."""
    av, rates, elapsed, index_returns = values
    av_total = sum(av.values())
    parts = [[n] for n in av] if len(elapsed) > 1 else [list(av)]
    results = []
    for names in parts:
        share = sum(av[n] for n in names)/av_total
        fee = p["policy_fee"]/12 * share
        nm = next((n for n in names if n in elapsed), None)
        fixed = next((n for n in names if n not in elapsed), None)
        s = p["strategies"].get(nm, {})
        av_i, av_f = av.get(nm, 0), av.get(fixed, 0)
        fee_i = fee * av_i/(av_i+av_f)
        fee_f = fee-fee_i
        part = [(cash*share, "cash_value", k), (.93*(av_i+av_f), "expense_floor", k)]
        for withdraw in (False, True):
            points = [(av_i, 1.)]
            floor = av_i
            f, minval = av_f, minimum*share
            death_pv = withdrawal_pv = 0.
            survival = 1.
            prev = k
            # ACT-11 (#505): when mandatory maturity comes after the
            # stream_horizon_years-th anniversary, the grid runs on to the
            # last anniversary before maturity, not only to the horizon.
            maturity_y = p["maturity_age"]-int(record["issue_age"])
            years_out = p["horizon"]
            if MATURITY_GRID and maturity_y > k//12+p["horizon"]:
                years_out = maturity_y-k//12
            for j in range(1, years_out+1):
                y = k//12+j
                end = y*12
                if y > maturity_y:
                    break
                span, years = (end-prev)/12, (end-k)/12
                a = int(record["issue_age"])+y
                sex = record["sex"]
                qa = 1-(1-q.get((sex, min(a-1, 120)), 1))**span
                after = survival*(1-qa)
                if fixed:
                    fs = p["strategies"][fixed]
                    rate = max(rates[fixed], fs["floor"]) if j == 1 else fs["floor"]
                    for _ in range(end-prev):
                        f = max(0., f*(1+rate)**(1/12)-fee_f)
                minval *= (1+p["min_rate"])**span
                reset = nm is not None and (end-k+elapsed[nm]) % s["months"] == 0
                before_fee, after_fee = (end-prev-int(reset))*fee_i, int(reset)*fee_i
                fl, cap = s.get("floor", 0.), s.get("cap", 0.)
                if reset:
                    original = end-s["months"] <= k
                    spot = 1+index_returns[nm] if original else 1.
                    duration = (end-max(k,end-s["months"]))/12
                    cap = rates[nm] if original else cap
                else:
                    spot, duration, fl, cap = 1., 0., 0., 0.
                floor = max(0., max(floor-before_fee, 0.)*(1+fl)-after_fee)
                lower_fund = floor + f
                ch = p["charges"][y] if y < len(p["charges"]) else 0.
                if MATURITY_NO_CHARGE and y == maturity_y:
                    # ACT-13 (#510): at mandatory maturity the surrender stream
                    # pays the contractual maturity benefit, the account or
                    # the minimum, with no surrender charge and no market
                    # value adjustment (AG 33 Text 1).
                    ch = 0.
                factor = 1-ch*(1-p["free"])
                base_s, base_d = max(lower_fund*factor, minval), max(lower_fund, minval)
                def ecall(strike):
                    target = max(strike-f, 0.)
                    total = 0.
                    for fund, mass in points:
                        a0 = max(fund-before_fee, 0.)
                        if a0:
                            total += mass*a0*term_call(spot, fl, cap, duration,
                                                       (target+after_fee)/a0-1, p["risk_free"], p["volatility"])
                    return max(f-strike, 0.)+total
                ex_s = factor*ecall(max(lower_fund, minval/factor))
                ex_d = ecall(max(lower_fund, minval))
                ex_av = ecall(lower_fund)
                # Guaranteed amount uses its valuation rate. Option excess uses
                # the market discount to the payoff date, including prior resets.
                option_df = (1+p["risk_free"])**-years
                df_s, df_a = (1+rc)**-years, (1+ra)**-years
                death_pv += survival*qa*(base_d*df_a+ex_d*option_df)
                sv = death_pv+withdrawal_pv+after*(base_s*df_s+ex_s*option_df)
                ratio = annuity(q, sex, a, ra)/annuity(q, sex, a, p["purchase_rate"])
                an = death_pv+withdrawal_pv+after*ratio*(lower_fund*df_a+ex_av*option_df)
                part.append((sv, "withdrawal" if withdraw else "surrender", end))
                part.append((an, "withdrawal_annuitization" if withdraw else "annuitization", end))
                if trace is not None:
                    trace.append({"strategy": "|".join(names), "free_before": int(withdraw),
                                  "horizon_month": end-k, "surrender_pv": sv, "annuitization_pv": an,
                                  "death_pv": death_pv, "withdrawal_pv": withdrawal_pv,
                                  "guaranteed_fund": lower_fund, "surrender_option": ex_s*option_df,
                                  "annuitization_option_before_purchase_ratio": ex_av*option_df,
                                  "death_option": ex_d*option_df, "survival": after})
                if j < years_out:
                    if reset:
                        nodes = outcomes(spot, fl, cap, duration, p["risk_free"], p["volatility"])
                        points = compress([(max(max(fund-before_fee, 0.)*(1+x)-after_fee, 0.), mass*w)
                                           for fund, mass in points for x,w in nodes])
                    else:
                        points = [(max(fund-before_fee, 0.), mass) for fund,mass in points]
                if withdraw:
                    withdrawal_pv += after*p["free"]*(lower_fund*df_s+ex_av*option_df)
                    scale = 1-p["free"]
                    minval, f, floor = minval*scale, f*scale, floor*scale
                    points = [(fund*scale, mass) for fund,mass in points]
                prev, survival = end, after
        results.append(max(part, key=lambda x:x[0]))
    largest = max(results,key=lambda x:x[0])
    return sum(v[0] for v in results), largest[1], largest[2]


def run(engine, out, nonreserve=None):
    q = mortality()
    out.mkdir(parents=True, exist_ok=True)
    for case, (records, plan) in models().items():
        cfg = COMMON | plan
        folder = engine/case/case
        ss = {r["id"]: r for r in rows(folder/"policy_summary.csv")}
        # The optional second run has the reserve method removed. It provides
        # only projection state and is never consulted for a reserve.
        state_folder = nonreserve/f"fixed_indexed-{case}"/case if nonreserve else folder
        state_ss = {r["id"]: r for r in rows(state_folder/"policy_summary.csv")}
        output, trace = [], []
        for r in records:
            id_ = r["id"]
            summary = ss[id_]
            state_summary = state_ss[id_]
            k = int(state_summary["duration_months_at_start"])
            _, _, band, rc, ra = next(b for b in BANDS if b[0] <= int(r["issue_date"][:4]) <= b[1])
            details = rows(state_folder/f"{id_}_cashflows.csv")
            engine_details = rows(folder/f"{id_}_cashflows.csv")
            counts = [float(d["inforce_bom"]) for d in details]+[0.]
            if case != "cohort":
                assert counts[-2] == 0., "last projection row must be extinct for long cases"
            if case == "cohort":
                counts = counts[:1]
            last = max(t for t,c in enumerate(counts) if c)
            anchors, assembly = {}, {}
            mcv = float(r["minimum_cash_value"])
            cash = float(state_summary["opening_cash_value_total"])/counts[0]
            av0 = {n:float(x) for n,x in input_values(r,"strategy_values").items()}
            for t in range(last+1):
                if t:
                    d = details[t-1]
                    cash = float(d["cash_value_per_policy_eom"])
                    w = float(d["partial_withdrawals"])/counts[t-1]
                    mcv = max(0, mcv*(1+cfg["min_rate"])**(1/12)-w*(1+cfg["min_rate"])**(1/24))
                else:
                    d = details[0]
                av = av0 if not t else {n:float(d[f"av_{n}"])/counts[t] for n in av0}
                fixed = float(details[min(t,len(details)-1)]["credited_rate_FIXED"])
                inputs = {f"av_{n}":x for n,x in av.items()} | {"rate_FIXED":fixed}
                vals = state(r,cfg,t,inputs,False)
                assembly[t] = cash, sum(av.values()), mcv
                if not t or (k+t)%12 == 0 or t == last:
                    # A zero-adjustment future surrender can bind at an exact
                    # anchor, with the actual cash payable checked separately.
                    charge = cfg["charges"][(k+t)//12] if (k+t)//12 < len(cfg["charges"]) else 0
                    seed_cash = max(mcv, sum(av.values())*(1-charge*(1-cfg["free"]))) if cfg["mva"] else cash
                    itrace = []
                    anchors[t] = candidates(cfg,r,q,k+t,vals,seed_cash,mcv,rc,ra,itrace)
                    trace.extend({"id":id_,"month":t} | x for x in itrace)
            left, right = 0,0
            for t, count in enumerate(counts):
                kind, at = "", None
                if count > 0:
                    if t in anchors:
                        left = right = t
                        v, kind, at = anchors[t]
                    else:
                        right = min(left+12-(k+left)%12,last)
                        weight = (t-left)/(right-left)
                        v = (1-weight)*anchors[left][0]+weight*anchors[right][0]
                    cash,av,_ = assembly[t]
                    if (k+t)%12 == 0 and int(r["issue_age"])+(k+t)//12 < cfg["maturity_age"]:
                        age = int(r["issue_age"])+(k+t)//12
                        a = av*annuity(q,r["sex"],age,ra)/annuity(q,r["sex"],age,cfg["purchase_rate"])
                        if a > v or (a == v and kind != "cash_value"):
                            v,kind,at = a,"annuitization",k+t
                    if cash > v:
                        v,kind,at = cash,"cash_value",k+t
                    if .93*av > v:
                        v,kind,at = .93*av,"expense_floor",k+t
                else:
                    v=0.
                eng = float(summary["opening_reserve"]) if t==0 else float(engine_details[t-1]["reserve_eom"])
                bind = "" if t==0 else engine_details[t-1]["carvm_binding_duration"]
                estimate = v*count
                difference = (estimate-eng)/(count or 1)
                tie = abs(difference) <= max(.01,1e-6*abs(eng)/(count or 1))
                rebuilt_binding = f"{kind}@{at/12:.4f}" if kind else ""
                output.append({"id":id_,"month":t,"count":count,"band":band,
                               "engine_band_tie": int(f"band {band};" in summary["reserve_method"]) if t==0 else "",
                               "surrender_rate":rc,"plan_a_rate":ra,"valuation_mortality":MORT.name,
                               "rebuild":estimate,"engine":eng,"per_policy_difference":difference,"reserve_tie":int(tie),
                               "rebuild_binding":rebuilt_binding, "engine_binding":bind,
                               "engine_binding_tie":int(rebuilt_binding==bind) if bind else ""})
        write(out/f"{case}_tie.csv", output)
        write(out/f"{case}_anchor_candidates.csv",trace)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--engine", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--nonreserve-engine", type=Path)
    parser.add_argument("--without-maturity-grid", action="store_true",
                        help="Diagnostic only: stop the grid at the stream horizon (before ACT-11)")
    parser.add_argument("--without-maturity-benefit", action="store_true",
                        help="Diagnostic only: charge surrender at mandatory maturity (before ACT-13)")
    a = parser.parse_args()
    MATURITY_GRID = not a.without_maturity_grid
    MATURITY_NO_CHARGE = not a.without_maturity_benefit
    run(a.engine, a.out, a.nonreserve_engine)
