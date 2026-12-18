#!/usr/bin/env python3
"""Independent legacy CRVM/net-level reserves. Python 3 standard library only."""
import argparse
import calendar
import csv
import json
from datetime import date
from functools import lru_cache
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
STARTER = ROOT / "examples/starter/model/config"
MORT = ROOT / "tables/USA_Mortality"
CONFIG = json.loads((HERE / "cases.json").read_text())
MODE = {"single": 1, "annual": 1, "monthly": 12, "quarterly": 4, "semiannual": 2}
CSO80 = "1980_cso_ultimate_alb"
CSO17 = "2017_cso_loaded_anb"
CSO01 = "2001_cso_alb"


def rows(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(line for line in f if not line.startswith("#")))


def make_cases():
    result = {}
    for product, file in (("whole_life", "us_wl.csv"), ("preneed", "us_preneed.csv")):
        source = {r["id"]: r for r in rows(STARTER / "inforce" / file)}
        for key in CONFIG["starter_" + product]:
            result[key] = dict(source[key], product=product, source=file)
    for e in CONFIG["synthetic_endowments"]:
        result[e["id"]] = dict({"premium_mode": "single" if e["pay_years"] == 1 else "annual",
                                 "policy_count": 1, "face_growth": 0}, **e,
                                product="endowment", source="synthetic")
    return result


@lru_cache(maxsize=None)
def mortality_table(name):
    selected, ultimate = {}, {}
    for r in rows(MORT / (name + ".csv")):
        sex = r["sex"][0].upper()
        rate = float(r["rate"])
        smoker, uw = r.get("smoker", ""), r.get("uw_class", "")
        table_class = (sex, smoker, uw)
        if "attained_age" in r or not r["policy_year"] or r["policy_year"].lower() == "ultimate":
            ultimate[table_class, int(r.get("attained_age") or r["issue_age"])] = rate
        else:
            selected[table_class, int(r["issue_age"]), int(r["policy_year"])] = rate
    return selected, ultimate


def mortality(case, basis, age, year):
    # A-820 ¶5, A-817 ¶6,12; US statutory §4: use band's mortality, not experience.
    name = basis["mortality"]
    selected, ultimate = mortality_table(name)
    sex = case["sex"]
    smoker = {"smoker": "SM", "nonsmoker": "NS"}.get(case["smoker"], "")
    classes = [(sex, smoker, case["uw_class"]), (sex, smoker, ""), (sex, "", "")]
    attained = age + year - 1
    for cls in classes:
        key = cls, age, year
        if key in selected:
            return selected[key], "/".join(cls)
        if name == CSO80:
            key = cls, attained
            prior = cls, max(0, attained - 1)
            if key not in ultimate and not (basis["age_conversion"] and prior in ultimate):
                continue
            q = ultimate.get(key, 1.0)
            if basis["age_conversion"]:
                # A-820 ¶5 leaves this approximation to the basis.
                q = (q + ultimate[prior]) / 2
            return q, "/".join(cls)
        # SOA table encodes ultimate rates on the duration-26 diagonal.
        # This includes an issue age beyond the oldest select-table age.
        if (cls, 25, 26) in selected and attained >= 25:
            uage = min(95, attained - 25)
            key = cls, uage, 26
            if attained >= max(age, 95) and key in selected:
                return selected[key], "/".join(cls)
            if year >= 26 and key in selected:
                return selected[key], "/".join(cls)
    raise ValueError(f"Missing mortality for {case['id']}: {name} {age=} {year=}")


def band(case):
    # A-820 ¶¶7–10 and A-817 ¶7. US statutory §4 selects the configured issue-date band.
    # Starter fixed rates are illustrative; Table A lookups use the starter's cited cells.
    year = int(case["issue_date"][:4])
    b = dict(method="crvm", timing="interpolated_plus_unearned", mortality=CSO80,
             age_conversion=False, deficiency=False, floor=False, immediate=False,
             endowment_test=False, rate_source="fixed")
    if case["product"] == "whole_life":
        b.update(name="A" if year <= 2008 else "B", rate=0.045 if year <= 2008 else 0.04,
                 mortality=CSO80 if year <= 2008 else CSO17, age_conversion=year <= 2008,
                 timing="mean", deficiency=True, floor=True)
    elif case["product"] == "preneed":
        b.update(name="P", rate=0.035)
    else:
        b.update(name="E", rate=0.04)
        if case["id"] in {"E01", "E02", "E03", "E06", "E07"}:
            n = case["coverage_years"]
            dur = "le10" if n <= 10 else "10to20" if n <= 20 else "gt20"
            table = STARTER / "reserves/table_a_valuation_rates.csv"
            rate = next(float(r["rate"]) for r in rows(table)
                        if (int(r["issue_year"]), r["duration_band"]) == (year, dur))
            b.update(name=f"E-{year}", rate=rate, rate_source=f"Table A/{year}/{dur}",
                     mortality=CSO01)
        if case["id"] == "E01":
            b.update(deficiency=True, floor=True, immediate=True, endowment_test=True, timing="mean")
        if case["id"] in {"E04", "E05", "E07"}:
            b.update(method="net_level")
    return b


def contract(case, basis):
    age, face, yearly = int(case["issue_age"]), float(case["face"]), int(case["pay_years"])
    mode = MODE[case["premium_mode"]]
    modal = float(case["modal_premium"])
    table_last = (100 + int(basis["age_conversion"])) if basis["mortality"] == CSO80 else 121
    end = int(case.get("coverage_years") or table_last - age)
    g = [modal * mode * (case.get("first_premium_factor", 1) if y == 0 else 1)
         if y < yearly else 0.0 for y in range(end)]
    if case["premium_mode"] == "single":
        g[1:] = [0.0] * (end - 1)
    qs, classes = zip(*(mortality(case, basis, age, y + 1) for y in range(end)))
    # A-820 ¶¶11–13, A-817 ¶9; US statutory §4 points 1 and 6: guaranteed
    # death and pure endowment benefits only; no experience growth or lapse.
    limit = dict(case.get("policy_months_limited", []))
    rpc = set()
    if case["id"] == CONFIG["featured"]:
        limit = {12: 0.30, 24: 0.70, 36: 1}
        rpc = set(limit)
    benefit = []
    premiums_paid = 0.0
    for k in range(end * 12):
        y, m = divmod(k, 12)
        if m % (12 // mode) == 0:
            premiums_paid += g[y] / mode
        period = next((p for p in sorted(limit) if k < p), None)
        d = face * limit.get(period, 1)
        if period in rpc:
            d = max(d, premiums_paid)
        if case.get("pure_endowment"):
            d = 0.0
        benefit.append(d)
    death = [sum(benefit[y * 12:(y + 1) * 12]) / 12 for y in range(end)]
    maturity = face * case.get("maturity_share", 1) if case["product"] == "endowment" else 0.0
    return end, g, qs, classes, death, maturity, benefit


def on_basis(case, basis, g, qs, death, maturity, benefit, allowance_reduction=0.0, original_cap=None):
    end, rate, age = len(g), basis["rate"], int(case["issue_age"])
    v = 1 / (1 + rate)
    d = [1.0]
    for q in qs:
        d.append(d[-1] * v * (1 - q))
    # A-820 ¶¶11–13; US statutory §4 steps 1–3: death and survival benefit PVs
    # and uniform proportions of scheduled gross premiums at issue.
    death_pv = [d[y] * v * qs[y] * death[y] for y in range(end)]
    maturity_pv = d[end] * maturity
    gp = sum(d[y] * g[y] for y in range(end))
    benefit_pv = sum(death_pv) + maturity_pv
    level_pct = benefit_pv / gp
    first_term = death_pv[0] + (maturity_pv if end == 1 else 0)
    renewal_gp_pv = gp - g[0]
    uncapped = (benefit_pv - first_term) / renewal_gp_pv * g[1] if renewal_gp_pv > 0 else 0.0

    # A-820 ¶11(a); AG 17: same amount is the beginning benefit in years 2–10.
    renewal_years = min(9, end - 1)
    avg_face = sum(benefit[k * 12] for k in range(1, renewal_years + 1)) / max(1, renewal_years)
    cap_steps = (100 + int(basis["age_conversion"]) if basis["mortality"] == CSO80 else 121) - (age + 1)
    dc, cap_num, cap_den = 1.0, 0.0, 0.0
    for y in range(cap_steps):
        q, _ = mortality(case, basis, age + 1, y + 1)
        cap_num += dc * v * q * avg_face
        cap_den += dc if y < 19 else 0.0
        dc *= v * (1 - q)
        if dc == 0.0:
            break
    cap = cap_num / cap_den if cap_den > 0 else float("inf")
    if original_cap is not None:
        cap = original_cap
    # A-820 ¶11; AG 21: cap renewal premium and floor negative allowance
    # for 1987+ issues. US statutory §4 step 3. Single pay has no allowance.
    renewal_used = min(cap, uncapped - allowance_reduction)
    allowance = (max(0.0, renewal_used - first_term)
                 if renewal_gp_pv > 0 and basis["method"] == "crvm" else 0.0)
    beta_pct = (benefit_pv + allowance) / gp
    nlp = [x * level_pct for x in g]
    modified = [x * beta_pct for x in g]
    # Issue-only expense allowance is used up on issue, so first-year net
    # premium in timing/deficiency is alpha, renewals use beta (see ASSUMED).
    modified[0] -= allowance

    benefits_remaining, premiums_remaining, death_exposure, deficiency = ([0.0] * (end + 1) for _ in range(4))
    benefits_remaining[end] = maturity
    for y in reversed(range(end)):
        vp = v * (1 - qs[y])
        benefits_remaining[y] = v * qs[y] * death[y] + vp * benefits_remaining[y + 1]
        death_exposure[y] = v * qs[y] * death[y] + vp * death_exposure[y + 1]
        premiums_remaining[y] = modified[y] + vp * premiums_remaining[y + 1]
        # A-820 ¶19; documentation §4 step 6: on the same chosen basis the
        # second candidate replaces each insufficient net premium by gross.
        deficiency[y] = max(0.0, modified[y] - g[y]) + vp * deficiency[y + 1]
    raw = [x - z for x, z in zip(benefits_remaining, premiums_remaining)]
    terminal = [max(0.0, x) for x in raw]
    def_terminal = [max(0.0, x + z) for x, z in zip(raw, deficiency)]
    # AG 32 II(2) allows approximating the death share. Use the future
    # death share of each anniversary's benefit PV for reserves and premiums.
    death_share = [a / b if b else 1.0 for a, b in zip(death_exposure, benefits_remaining)]
    single = renewal_gp_pv <= 0
    if single:
        terminal = benefits_remaining.copy()
        def_terminal = terminal.copy()
    if case["product"] != "endowment":
        terminal[-1] = float(case["face"])
        def_terminal[-1] = terminal[-1]
    return dict(terminal=terminal, def_terminal=def_terminal, raw=raw, deficiency=deficiency,
                death_share=death_share, single=single, nlp=nlp, modified=modified, beta_pct=beta_pct,
                level_pct=level_pct, issue_pv_benefits=benefit_pv, issue_pv_gross=gp,
                issue_pv_death=sum(death_pv), issue_pv_maturity=maturity_pv,
                first_year_term_net_premium=first_term, renewal_net_premium_uncapped=uncapped,
                cap_reference_face=avg_face, renewal_net_premium_cap=cap, renewal_net_premium_used=renewal_used,
                year_one_modified_premium=modified[0], expense_allowance=allowance,
                benefits_remaining=benefits_remaining, premiums_remaining=premiums_remaining)


def close_month(issue, close):
    # US statutory §1: issue day snapped to month start and current close month completed.
    issue = date.fromisoformat(issue)
    return (close.year - issue.year) * 12 + close.month - issue.month + 1


def date_at(close, t):
    year, month0 = divmod(close.year * 12 + close.month - 1 + t, 12)
    return f"{year:04d}-{month0 + 1:02d}-{calendar.monthrange(year, month0 + 1)[1]:02d}"


def interp(arr, y, f):
    return (1 - f) * arr[y] + f * arr[y + 1]


def contractual_cash(case, month):
    shares = case.get("cash_shares", [])
    if not shares:
        return None
    # Endowment product overview §3.1, interpolated guarantee from zero at issue.
    y, m = divmod(month, 12)
    beginning = shares[min(y - 1, len(shares) - 1)] if y else 0
    ending = shares[min(y, len(shares) - 1)]
    return float(case["face"]) * (beginning + m / 12 * (ending - beginning))


def alternative(case, basis, n, g, qs, death, maturity, benefit, base):
    # A-820 ¶12, Model 820 §5.B: reduce the renewal premium before the cap.
    # US statutory §4 point 6 references the 1985 test.
    if not basis["endowment_test"] or n < 2 or g[0] <= g[1]:
        return None, None
    excess = g[0] - g[1]
    for year in range(1, n + 1):
        cash = contractual_cash(case, year * 12) if year < n else 0.0
        cash = (cash or 0.0) + (maturity if year == n else 0.0)
        if cash > excess:
            return year, on_basis(case, basis, g[:year], qs[:year], death[:year], cash,
                                  benefit[:year * 12], 0.15 * excess, base["renewal_net_premium_cap"])
    return None, None


def evaluate(case, projection_months, cash_rows):
    basis = band(case)
    end, g, qs, classes, death, maturity, benefit = contract(case, basis)
    base = on_basis(case, basis, g, qs, death, maturity, benefit)
    alt_year, alt = alternative(case, basis, end, g, qs, death, maturity, benefit, base)
    basic_terminal = base["terminal"].copy()
    if alt is not None:
        for a in range(1, alt_year + 1):
            basic_terminal[a] = max(basic_terminal[a], alt["terminal"][a])
    deficiency_only = [max(0.0, d - a) for d, a in zip(base["def_terminal"], basic_terminal)]
    close = date.fromisoformat(CONFIG["valuation_date"])
    for t in range(projection_months + 1):
        m = close_month(case["issue_date"], close) + t
        mean = basis["timing"] == "mean"
        y = min(max(0, (m - 1) // 12), end - 1)
        f = (m - y * 12) / 12
        active = m <= 12 * end
        table_ended = not active and case["product"] != "endowment"
        supplied = cash_rows.get((case["id"], t), {})
        cash = supplied.get("cash_value_per_policy")
        count = supplied.get("policy_count")
        if t == 0 and count is None:
            count = float(case["policy_count"])
        if cash is None:
            cash = contractual_cash(case, m)
        if not active and not table_ended:
            cash = 0.0
        cash_incomplete = basis["floor"] and cash is None
        # US statutory §4 point 5 and reconciler timing conventions.
        np = base["modified"][y] if active else 0.0
        timing_premium = 0.0 if base["single"] else np
        mode = MODE[case["premium_mode"]]
        due = list(range(y * 12, (y + 1) * 12, 12 // mode)) if g[y] else []
        remaining = [k for k in due if k >= m]
        later = [k for k in remaining if k > m or m != 0]
        share = (later[0] - m) / 12 if later else 1 - f
        weight = 0.5 if mean else f
        unearned = (0.5 if mean else share) * timing_premium if active else 0.0
        deferred = timing_premium * len(remaining) / len(due) if active and mean and due else 0.0
        interpolated = interp(basic_terminal, y, weight) if active else (
            float(case["face"]) if table_ended else 0.0)
        basic = interpolated + unearned
        deficiency_add = interp(deficiency_only, y, weight) if active and basis["deficiency"] else 0.0
        def_candidate = basic + deficiency_add if active and basis["deficiency"] else None
        adj = 0.0
        if active and basis["immediate"]:
            death_terminal = [a * b for a, b in zip(basic_terminal, base["death_share"])]
            adj = (interp(death_terminal, y, weight) + unearned * base["death_share"][y]) * basis["rate"] / 3
        alt_basic = (interp(alt["terminal"], y, weight) + unearned
                     if active and alt is not None and y < alt_year else None)
        alt_def = None  # A-820 ¶20 runs the shortfall test on the ¶11 method.
        alt_candidate = alt_basic
        before_floor = basic + deficiency_add + adj
        reserve = max(before_floor, (cash or 0.0) if basis["floor"] else 0.0)
        yield dict(
            record_id=case["id"], product=case["product"], source=case["source"], plan=case["plan_code"],
            sex=case["sex"], smoker=case["smoker"], uw_class=case["uw_class"], issue_age=case["issue_age"],
            issue_date=case["issue_date"], band=basis["name"], valuation_rate=basis["rate"],
            rate_source=basis["rate_source"], mortality_table=basis["mortality"], mortality_cell=classes[y],
            age_conversion="ALB-to-ANB" if basis["age_conversion"] else "none",
            method=basis["method"], timing=basis["timing"], projection_month=t, valuation_date=date_at(close, t),
            completed_policy_months=m, policy_year=y + 1 if active else None, end_policy_year=end,
            fraction_of_policy_year=f if active else None, qx=qs[y] if active else None,
            **{key: base[key] for key in ("issue_pv_benefits", "issue_pv_maturity", "issue_pv_death",
                                         "issue_pv_gross", "level_pct", "beta_pct", "first_year_term_net_premium",
                                         "renewal_net_premium_uncapped", "cap_reference_face",
                                         "renewal_net_premium_cap", "renewal_net_premium_used", "year_one_modified_premium",
                                         "expense_allowance")},
            annual_net_level_premium=base["nlp"][y] if active else 0.0, annual_modified_net_premium=np,
            annual_gross_premium=g[y] if active else 0.0, conditional_death_benefit=death[y] if active else None,
            maturity_benefit=maturity, lhs_anniversary_pv_benefits=base["benefits_remaining"][y] if active else 0.0,
            lhs_anniversary_pv_net_premiums=base["premiums_remaining"][y] if active else 0.0,
            lhs_terminal=base["terminal"][y] if active else 0.0, rhs_terminal=base["terminal"][y + 1] if active else 0.0,
            interpolated_terminal=interpolated, unearned_net_premium=unearned, deferred_premium_asset=deferred,
            basic_reserve=basic, deficiency_candidate=def_candidate, deficiency_addition=deficiency_add,
            ag32_addition=adj, endowment_test_year=alt_year,
            endowment_test_maturity_benefit=alt["benefits_remaining"][alt_year] if alt is not None else None,
            endowment_test_basic_candidate=alt_basic, endowment_test_deficiency_candidate=alt_def,
            endowment_test_candidate=alt_candidate,
            cash_value=cash, floor_applies=basis["floor"], cash_value_needed=cash_incomplete, cash_floor_excess=reserve-before_floor, reserve_before_floor=before_floor,
            reserve_per_policy=reserve, policy_count=count,
            reserve_total=reserve * float(count) if count is not None else None)


def write(path, data):
    data = list(data)
    with path.open("w", newline="") as f:
        w = csv.DictWriter(f, list(data[0]), lineterminator="\n")
        w.writeheader()
        for row in data:
            w.writerow({k: f"{v:.12g}" if isinstance(v, float) else v for k, v in row.items()})


def normalize_starter_cash(starter, featured=None):
    """Narrow allowlist: copy only the floor and the exposure needed for totals."""
    result = []
    for r in rows(starter / "opening_nonreserve.csv"):
        if r["id"] not in CONFIG["starter_whole_life"] or not float(r["policy_count"]):
            continue
        count = float(r["policy_count"])
        result.append(dict(record_id=r["id"], projection_month=0,
                           cash_value_per_policy=float(r["opening_cash_value_total"]) / count,
                           policy_count=count))
    sources = [(starter / (CONFIG["typical"] + "_cashflows.csv"), CONFIG["typical"])]
    if featured:
        sources.append((featured, CONFIG["featured"]))
    for path, key in sources:
        for r in rows(path):
            if r["id"] != key:
                continue
            result.append(dict(record_id=key, projection_month=int(r["month"]),
                               cash_value_per_policy=float(r["cash_value_per_policy_eom"]),
                               policy_count=float(r["inforce_eom"])))
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cash-values", type=Path, default=HERE / "cash_inputs.csv", help="Allowlisted file: record_id,projection_month,cash_value_per_policy,policy_count")
    parser.add_argument("--starter-nonreserve", type=Path, help="Refresh narrow cash_inputs.csv from sanitized starter outputs.")
    parser.add_argument("--featured-nonreserve", type=Path, help="Sanitized monthly detail for the featured record.")
    parser.add_argument("--output", type=Path, default=HERE)
    args = parser.parse_args()
    cases = make_cases()
    cash = {}
    if args.starter_nonreserve:
        write(args.cash_values, normalize_starter_cash(args.starter_nonreserve, args.featured_nonreserve))
    if args.cash_values.exists():
        cash = {(r["record_id"], int(r["projection_month"])):
                {k: float(r[k]) for k in ("cash_value_per_policy", "policy_count") if r.get(k)}
                for r in rows(args.cash_values)}
    args.output.mkdir(parents=True, exist_ok=True)
    write(args.output / "typical.csv", evaluate(cases[CONFIG["typical"]], CONFIG["projection_months"], cash))
    write(args.output / "featured.csv", (r for key in (CONFIG["featured"], "E01")
                                         for r in evaluate(cases[key], CONFIG["projection_months"], cash)))
    write(args.output / "valuation_date.csv", (r for case in cases.values() for r in evaluate(case, 0, cash)))


if __name__ == "__main__":
    main()
