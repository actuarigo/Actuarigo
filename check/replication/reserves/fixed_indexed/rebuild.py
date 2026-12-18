"""Independent AG 33 / AG 35 CARVM for the FIA fixture cases."""
import argparse
import csv
import math
from pathlib import Path

from fixtures import BANDS, COMMON, MORT, VAL_DATE, models


def months_from_issue(record):
    return (int(VAL_DATE[:4])-int(record["issue_date"][:4]))*12 + (
        int(VAL_DATE[5:7])-int(record["issue_date"][5:7])) + 1


def input_values(record, name):
    return dict(zip(record["strategies"].split("|"), record[name].split("|")))


def num(row, col, default):
    return float(row[col]) if row.get(col, "") != "" else default


def mortality():
    with MORT.open() as f:
        return {(r["sex"][0].upper(), int(r["attained_age"])): float(r["rate"])
                for r in csv.DictReader(l for l in f if not l.startswith("#"))}


def call(spot, strike, t, rf, sigma, dividend):
    # AG 35 Attachment 1, CARVM-UMV step 1: an allowed Black-Scholes price
    # for the positive difference to a guaranteed floor; cf. FIA overview §3.3.
    if t == 0:
        return max(0., spot-strike)
    z = sigma*math.sqrt(t)
    if z == 0:
        return max(0., spot*math.exp(-dividend*t)-strike*math.exp(-rf*t))
    d1 = (math.log(spot/strike)+(rf-dividend+sigma*sigma/2)*t)/z
    cdf = lambda x: .5*math.erfc(-x/math.sqrt(2))
    return spot*math.exp(-dividend*t)*cdf(d1)-strike*math.exp(-rf*t)*cdf(d1-z)


def cap_value(s, elapsed, observed, cap, rate, plan):
    # AG 35 Attachment 1, CARVM-UMV steps 1-3: priced cap-minus-floor call
    # spread, future-valued at each benefit's valuation rate and added to floor.
    years = (s["months"]-elapsed)/12
    rf, vol, div = plan["risk_free"], plan["volatility"], s["dividend"]
    floor = s["floor"]
    spread = call(1+observed, 1+floor, years, rf, vol, div)
    spread -= call(1+observed, 1+cap, years, rf, vol, div)
    return spread, 1+floor+spread*(1+rate)**years


def annuity(q, sex, age, rate):
    # AG 33 ¶2.B/¶6 and US statutory §Fixed deferred and fixed indexed annuities,
    # item 2: an annual whole-life annuity due on the guarantee purchase basis.
    result = alive = 1.
    for a in range(age, 121):
        alive *= (1-q.get((sex, a), 1.))/(1+rate)
        result += alive
        if not alive:
            break
    return result


def state(record, plan, month, row, flat_index):
    issue_month = months_from_issue(record)
    av0 = input_values(record, "strategy_values")
    r0 = input_values(record, "strategy_current_rates")
    returns0 = input_values(record, "strategy_term_returns_to_date")
    av, rates, elapsed, returns = {}, {}, {}, {}
    for name, s in plan["strategies"].items():
        if month and row.get(f"av_{name}", "") == "":
            raise ValueError(f"{record['id']} month {month}: missing av_{name}")
        av[name] = num(row, f"av_{name}", float(av0[name]))
        if "months" not in s:
            rates[name] = num(row, f"rate_{name}", float(r0.get(name) or s["declared"]) if month == 0 else s["declared"])
            continue
        term = s["months"]
        e0 = int(record["term_months_elapsed"] or issue_month) % term
        elapsed[name] = int(num(row, f"elapsed_{name}", (e0+month)%term))
        if not 0 <= elapsed[name] < term:
            raise ValueError(f"Invalid elapsed months for {name}")
        same = elapsed[name] == e0+month
        rates[name] = num(row, f"rate_{name}", float(r0.get(name) or s["cap"]) if same else s["cap"])
        growth = 0. if flat_index else s["growth"]
        estimated = ((1+float(returns0.get(name) or 0.))*(1+growth)**(month/12)-1
                     if same else (1+growth)**(elapsed[name]/12)-1)
        returns[name] = num(row, f"return_{name}", estimated)
    return av, rates, elapsed, returns


def surrender(fund, minimum, policy_month, plan, mva=0.):
    # US statutory §Fixed deferred and fixed indexed annuities items 4-5;
    # FIA overview §3 items 7-10: free share is exempt from MVA and charge.
    year_index = policy_month//12
    charge = plan["charges"][year_index] if year_index < len(plan["charges"]) else 0.
    return max(0., minimum, fund*(1+(1-plan["free"])*(mva-charge))), charge


def estimate_mva(policy_month, market):
    # FIA overview §3.4, standard formula; Model 805 floor enforced in surrender().
    return min(.1, max(-.1, (1.027/(1+market))**(max(0, 120-policy_month)/12)-1))


def curve_5y(month):
    # Nonreserve projection input, the starter interest scenario plus the fixture spread.
    dates = sorted(INTEREST)
    if month >= dates[-1]:
        return INTEREST[dates[-1]]+.015
    hi = next(t for t in dates if t > month)
    lo = max(t for t in dates if t <= month)
    return INTEREST[lo] + (INTEREST[hi]-INTEREST[lo])*(month-lo)/(hi-lo) + .015


def make_curve():
    from fixtures import STARTER
    path = STARTER / "scenarios/interest_scenarios.csv"
    with path.open() as f:
        return {int(r["time"]): float(r["5y"]) for r in csv.DictReader(f)
                if r["scenario"] == "1"}


def fund_path(plan, start, rate, policy_month, withdraw, last):
    # AG 35 Attachment 1 steps 1–3, US statutory §Fixed deferred and fixed
    # indexed annuities items 1/2: no future premiums; fixed rate to end
    # of guarantee then floor; project fee and annual free-withdrawal overlay.
    av, rates, elapsed, returns = start
    values = av.copy()
    path = {0: (sum(values.values()), 0., values.copy())}
    dates = {}
    for k in range(1, last+1):
        for name, s in plan["strategies"].items():
            if "months" not in s:
                declared_months = max(0, 12*plan["valuation_guarantee_years"]-policy_month%12)
                fixed = rates[name] if k <= declared_months else s["floor"]
                values[name] *= (1+max(s["floor"], fixed))**(1/12)
            else:
                e = elapsed[name]
                term = s["months"]
                if (e+k)%term == 0:
                    first = k == term-e
                    option, factor = cap_value(s, e if first else 0, returns[name] if first else 0.,
                                               rates[name] if first else s["cap"], rate, plan)
                    values[name] *= factor
                    dates[f"{name}@{k}"] = option
        fund = sum(values.values())
        fee_factor = max(0., 1-plan["policy_fee"]/12/fund) if fund else 0.
        for name in values:
            values[name] *= fee_factor
        fund = sum(values.values())
        free = fund*plan["free"] if (policy_month+k)%12 == 0 and withdraw else 0.
        path[k] = fund, free, values.copy()
        if free:
            for name in values:
                values[name] *= 1-plan["free"]
    return path, dates


def interpolated_fund(path, policy_month, t):
    # US statutory §Fixed deferred and fixed indexed annuities final paragraph:
    # straight-line values between opening and succeeding anniversaries.
    before = max(0, ((policy_month+int(t))//12)*12-policy_month)
    after = min(max(path), before+12-(policy_month+before)%12)
    lo = path[before][0]-path[before][1]
    hi = path[after][0]
    return lo+(hi-lo)*(t-before)/(after-before) if after > before else lo


def stream(plan, record, path, death_path, month, minimum, death_rate, surrender_rate,
           q, end, election, maturity=None):
    age = int(record["issue_age"])
    sex = record["sex"]
    policy_month = months_from_issue(record)+month
    alive = 1.
    dep = death_pv = withdrawal_pv = 0.
    guaranteed_min = minimum
    for k in range(1, end+1):
        withdrawal = path[k][1]
        attained = age+(policy_month+k-1)//12
        annual_q = q.get((sex, attained), 1.)
        prob = 1-(1-annual_q)**(1/12)
        # AG 33 Definitions ¶2-3 / Text ¶4.C: death outgo, decremented by
        # prior deaths, discounted at Plan A. Monthly midpoint (timing choice).
        guaranteed_min *= (1+plan["min_rate"])**(1/12)
        death = max(guaranteed_min, interpolated_fund(death_path, policy_month, k-.5))
        death_pv += alive*prob*death/(1+death_rate)**((k-.5)/12)
        alive *= 1-prob
        if k < end and withdrawal:
            # Model 805 §4(A)(1)(a): accumulated minimum is reduced by withdrawals.
            guaranteed_min = max(0., guaranteed_min-withdrawal)
            withdrawal_pv += alive*withdrawal/(1+surrender_rate)**(k/12)
    fund = path[end][0]
    if election == "surrender" and MATURITY_NO_CHARGE and end == maturity:
        # ACT-13 (#510): at mandatory maturity the surrender stream pays the
        # contractual maturity benefit, the account or the minimum, with no
        # surrender charge and no market value adjustment.
        benefit, charge = max(fund, guaranteed_min), 0.
        dep = alive*benefit/(1+surrender_rate)**(end/12)
    elif election == "surrender":
        # AG 33 ¶2.A, ¶4.A; future adjustment option is zero in this fixture.
        benefit, charge = surrender(fund, guaranteed_min, policy_month+end, plan)
        dep = alive*benefit/(1+surrender_rate)**(end/12)
    elif election == "annuitization":
        # AG 33 ¶2.B, ¶4.B, ¶6: guaranteed purchase income rescaled to valuation basis.
        a = age+(policy_month+end)//12
        benefit = max(fund, guaranteed_min)*annuity(q, sex, a, death_rate)/annuity(q, sex, a, plan["purchase_rate"])
        charge = 0.
        dep = alive*benefit/(1+death_rate)**(end/12)
    elif election == "maturity":
        benefit, charge = max(fund, guaranteed_min), 0.
        dep = alive*benefit/(1+death_rate)**(end/12)
    else:
        benefit = charge = 0.
    return {"pv": death_pv+withdrawal_pv+dep, "death_pv": death_pv,
            "withdrawal_pv": withdrawal_pv, "election_pv": dep, "survival": alive,
            "fund": fund, "benefit": benefit, "charge": charge}


# The fixes' rules, on by default; the switches size each one for the report.
MATURITY_GRID = True
MATURITY_NO_CHARGE = True


def evaluate(record, plan, month, row, q, flat_index):
    policy_month = months_from_issue(record)+month
    issue_year = int(record["issue_date"][:4])
    _, _, band, rate_s, rate_a = next(b for b in BANDS if b[0] <= issue_year <= b[1])
    count = num(row, "count", float(record["policy_count"]))
    base = {"id": record["id"], "month": month, "count": count, "issue_date": record["issue_date"],
            "issue_age": record["issue_age"], "sex": record["sex"], "plan_code": record["plan_code"],
            "band": band, "mortality": MORT.name, "basis": "issue_year", "surrender_rate": rate_s,
            "plan_a_rate": rate_a, "death_rate": rate_a, "purchase_rate": plan["purchase_rate"],
            "guarantee_years": plan["valuation_guarantee_years"], "policy_month": policy_month,
            "stream_horizon_years": plan["horizon"], "risk_free": plan["risk_free"], "volatility": plan["volatility"]}
    matur = 12*(plan["maturity_age"]-int(record["issue_age"]))-policy_month
    if count == 0:
        return [base | {"candidate": "terminated", "horizon_month": 0, "pv": 0.,
                        "winning_candidate": "terminated", "reserve_per_policy": 0., "reserve_total": 0.}], []
    start = state(record, plan, month, row, flat_index)
    fund = sum(start[0].values())
    minimum = num(row, "minimum_cash_value", float(record["minimum_cash_value"])*(1+plan["min_rate"])**(month/12))
    mva = estimate_mva(policy_month, curve_5y(month)) if plan["mva"] else 0.
    cash, charge = surrender(fund, minimum, policy_month, plan, mva)
    cash = num(row, "cash_value", cash)
    # AG 33 ¶1, AP&P Appendix A-820 ¶15 and US statutory item 5: contractual payable
    # cash floor even when no integrated future stream requires as much.
    candidates = [base | {"candidate": "cash_value_floor", "horizon_month": 0, "pv": cash,
                          "charge": charge, "fund": fund, "benefit": cash}]
    if plan["current_rates_if_better"]:
        # AG 33 ¶6: future unknown higher current rates trigger accumulation
        # fund floor net of a maximum 7% expense allowance.
        candidates.append(base | {"candidate": "current_purchase_floor", "horizon_month": 0,
                                  "pv": .93*fund, "fund": fund, "benefit": .93*fund})
    last = min(plan["horizon"]*12, matur)
    if MATURITY_GRID and matur > plan["horizon"]*12:
        # ACT-11 (#505): a mandatory maturity after the horizon extends the
        # grid to the last anniversary before maturity.
        last = matur
    dates = range(12-policy_month%12, last+1, 12)
    details = []
    # Under ACT-13 the maturity benefit is the surrender stream's last payment,
    # so the clean room's separate Plan A maturity stream is kept only as a
    # diagnostic (--separate-maturity-stream).
    elections = (("surrender", rate_s), ("annuitization", rate_a))
    if not MATURITY_NO_CHARGE:
        elections += (("maturity", rate_a),)
    for election, rate in elections:
        for free in (False, True):
            if last <= 0:
                continue
            path, opts = fund_path(plan, start, rate, policy_month, free, last)
            death_path = (path if rate == rate_a else
                          fund_path(plan, start, rate_a, policy_month, free, last)[0])
            for label, option in opts.items():
                name, k = label.split("@", 1)
                details.append(base | {"stream": election, "free_before": int(free),
                                       "strategy": name, "term_credit_month": k,
                                       "option_price_per_dollar": option,
                                       "fund_after_credit_fee": path[int(k)][2][name]})
            ends = [matur] if election == "maturity" and 0 < matur <= last else (
                [] if election == "maturity" else [0, *dates])
            for end in ends:
                if free and (not end or not any(path[k][1] for k in range(1,end))):
                    continue
                label = ("free_then_" if free else "") + election
                candidates.append(base | {"candidate": label, "horizon_month": end} |
                                  stream(plan, record, path, death_path, month, minimum, rate_a, rate_s, q, end, election, matur))
    # AG 33 ¶1: choose maximum of all computed integrated stream and floor PVs.
    top = max(candidates, key=lambda r: r["pv"])
    for r in candidates:
        r.update(opening_av=fund, minimum_cash_value=minimum,
                 minimum_source=row.get("minimum_source", "observed" if row.get("minimum_cash_value") else "opening_roll"),
                 immediate_mva=mva,
                 winning_candidate=top["candidate"], winning_month=top["horizon_month"],
                 reserve_per_policy=top["pv"], reserve_total=top["pv"]*count)
    return candidates, details


def write(path, rows):
    fields = list(dict.fromkeys(k for row in rows for k in row))
    with path.open("w", newline="") as f:
        writer = csv.DictWriter(f, fields)
        writer.writeheader()
        writer.writerows({k: format(v, ".13g") if isinstance(v, float) else v
                          for k, v in r.items()} for r in rows)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--inputs", type=Path, help="Normalized nonreserve projection CSV directory")
    p.add_argument("--out", type=Path, default=Path(__file__).parent)
    p.add_argument("--flat-index", action="store_true", help="Assume no observed index movement after opening")
    p.add_argument("--opening-only", action="store_true", help="Only calculate month zero; no projection CSVs needed")
    p.add_argument("--case", choices=["typical", "featured", "cohort"])
    p.add_argument("--without-maturity-grid", action="store_true",
                   help="Diagnostic only: stop the streams at the horizon (before ACT-11)")
    p.add_argument("--separate-maturity-stream", action="store_true",
                   help="Diagnostic only: charged surrender at maturity plus the clean room's "
                        "separate Plan A maturity stream (before ACT-13)")
    a = p.parse_args()
    global MATURITY_GRID, MATURITY_NO_CHARGE
    MATURITY_GRID = not a.without_maturity_grid
    MATURITY_NO_CHARGE = not a.separate_maturity_stream
    if not a.opening_only and not a.inputs:
        p.error("--inputs is required unless --opening-only is used")
    a.out.mkdir(parents=True, exist_ok=True)
    q = mortality()
    for case, (records, case_plan) in models().items():
        if a.case and a.case != case:
            continue
        plan = COMMON | case_plan
        all_rows, details = [], []
        data = {}
        if a.inputs:
            path = a.inputs / f"{case}.csv"
            if path.exists():
                with path.open(newline="") as f:
                    data = {(r["id"], int(r["month"])):r for r in csv.DictReader(f)}
        for r in records:
            id_ = r["id"]
            final = 0 if a.opening_only or case == "cohort" else 720
            minimum = float(r["minimum_cash_value"])
            preceding = None
            for month in range(final+1):
                mat = 12*(plan["maturity_age"]-int(r["issue_age"]))-months_from_issue(r)
                row = data.get((id_, month), {"count": 0.} if month >= mat else {})
                if month and not row:
                    raise ValueError(f"Missing projection state {id_}, month {month}")
                if month and num(row, "count", 0.) > 0.:
                    # Model 805 §4(A)(1)(a) and FIA overview §3: estimated monthly
                    # minimum state if not supplied. The product withdraws at the
                    # cash flow timing, limited to prior BOM cash value.
                    monthly_factor = (1+plan["min_rate"])**(1/12)
                    withdrawal = 0.
                    if plan["mva"] and preceding:
                        prior_av = sum(num(preceding, f"av_{name}", 0.) for name in plan["strategies"])
                        withdrawal = min(prior_av*.03/12, num(preceding, "cash_value", prior_av))
                    projected_minimum = max(0., minimum*monthly_factor-withdrawal*math.sqrt(monthly_factor))
                    if not row.get("minimum_cash_value"):
                        row["minimum_cash_value"] = projected_minimum
                        row["minimum_source"] = "estimated"
                minimum = num(row, "minimum_cash_value", minimum)
                preceding = row
                picked, opts = evaluate(r, plan, month, row, q, a.flat_index)
                all_rows.extend(picked)
                details.extend(opts)
        write(a.out / f"{case}.csv", all_rows)
        write(a.out / f"{case}_options.csv", details)


INTEREST = make_curve()

if __name__ == "__main__":
    main()
