#!/usr/bin/env python3
"""Clean-room Model 830 reserves per policy, with no engine imports or reserve outputs."""
import argparse
import calendar
import json
from datetime import date
from decimal import Decimal, ROUND_HALF_UP
from functools import cache
from math import isclose
from pathlib import Path

from fixtures import (CLOSE, HERE, MODES, MORT, basis, fixtures, materialize,
                      rate_entries, renewal_scale, rows, write_csv, write_manifest)


def months_between(issue, valuation):
    return (valuation.year - issue.year) * 12 + valuation.month - issue.month + 1


def end_month(issue, duration_month):
    offset = issue.month - 1 + duration_month - 1
    year, month = issue.year + offset // 12, offset % 12 + 1
    return date(year, month, calendar.monthrange(year, month)[1])


@cache
def mortality(name):
    table = rows(MORT / (name + ".csv"))
    if "attained_age" in table[0]:
        return {(r["sex"], r["smoker"], "", int(r["attained_age"]), 0): float(r["rate"]) for r in table}
    return {(r["sex"], r["smoker"], r["uw_class"], int(r["issue_age"]), int(r["policy_year"])):
            float(r["rate"]) for r in table}


def q_at(name, sex, smoker, risk, age, year, ultimate=False):
    # Model 830 §§5A, 5C; A-830 ¶¶16 and 18. US statutory §4 gives the
    # band's guarantee basis and explains post-segment ultimate first-age flooring.
    rates = mortality(name)
    attained = age + year - 1
    if name.startswith("1980"):
        return rates[(sex, smoker, "", min(attained, 99), 0)]
    if ultimate or year >= 26 or age > 95:
        age, year = max(0, min(attained - 25, 95)), 26
    return rates[(sex, smoker, risk, age, year)]


def ratio(new, old):
    # Model 830 §4B; A-830 ¶5. US statutory §4 term step 1.
    return new / old if old else 1000 if new else 0


def boundaries(record, name, gross, face, adjustment, replay=False):
    sex, smoker, risk, age = record
    first_end, starts, tests = len(gross), [0], [None] * len(gross)
    # Model 830 §§4B, 5C; A-830 ¶¶5,18: gross premium per 1,000; optional
    # mortality multiplier; select basis in first segment and ultimate afterwards.
    for y in range(1, len(gross)):
        g = ratio(gross[y] / face[y], gross[y - 1] / face[y - 1])
        q0 = q_at(name, sex, smoker, risk, age, y, ultimate=len(starts) > 1)
        q1 = q_at(name, sex, smoker, risk, age, y + 1, ultimate=len(starts) > 1)
        r = max(1, ratio(q1, q0) * (1 + adjustment))
        is_break = g > r
        tests[y] = (g, r, is_break)
        if is_break:
            if len(starts) == 1:
                first_end = y
            starts.append(y)
    if replay:
        # Document the executed two-pass convention separately from the prospective election.
        select = [q_at(name, *record, y + 1) for y in range(len(gross))]
        def segmentation(q):
            starts = [0]
            for y in range(1, len(q)):
                r = q[y] / q[y - 1] if q[y - 1] else float("inf")
                r = max(1, r * (1 + adjustment))
                if ratio(gross[y], gross[y - 1]) > r * (1 + 1e-12):
                    starts.append(y)
            return starts
        provisional = segmentation(select)
        first_end = (provisional + [len(gross)])[1]
        starts = segmentation([q_at(name, *record, y + 1, ultimate=y >= first_end)
                               for y in range(len(gross))])
    return list(zip(starts, starts[1:] + [len(gross)])), first_end, tests


def pv_weights(q, v, first, end):
    # Model 830 §§4H, 4K; A-830 ¶¶11,14. US statutory §4 traditional-life:
    # premiums each anniversary and deaths at the end of the policy year.
    w = [1.0]
    for y in range(first, end):
        w.append(w[-1] * (1 - q[y]) * v)
    return w


def cap_19pay(name, record, v, equivalent_face):
    # Model 830 §§4H(1)(d), 4K(1)(b); A-830 ¶¶11,14 and AG 17.
    # US statutory §4 traditional-life step 3 describes the age and face cap.
    sex, smoker, risk, age = record
    omega = 99 if name.startswith("1980") else 120
    q = [q_at(name, sex, smoker, risk, age + 1, y) for y in range(1, omega - age + 1)]
    w = pv_weights(q, v, 0, len(q))
    return equivalent_face * sum(v * p * a for p, a in zip(q, w)) / sum(w[:min(19, len(q))])


def assign_premiums(q, v, gross, death, spans, cap, csv_at, later_level=False, replay=False):
    result, details = [0.0] * len(gross), []
    for first, end in spans:
        w = pv_weights(q, v, first, end)
        pv_death = sum(w[y - first] * q[y] * v * death[y] for y in range(first, end))
        # Model 830 §4H; A-830 ¶11. Unusual guaranteed CSV at a segment
        # boundary is a survivor endowment or a net single premium.
        endowment = w[-1] * csv_at.get(end, 0)
        begin_cash = csv_at.get(first, 0)
        benefit_pv = pv_death + endowment
        annuity = sum(w[y - first] for y in range(first, end) if gross[y] > 0)
        allowance = 0
        if first == 0:
            # Model 830 §§4H(1)(d), 4K(1)(b); A-830 ¶¶11,14; A-820 ¶11.
            # US statutory §4 describes nonnegative CRVM expense allowance.
            first_claim = q[0] * death[0] * v + (endowment if end == 1 else 0.0)
            renewal_annuity = annuity - (1.0 if gross[0] > 0 else 0.0)
            if renewal_annuity > 0:
                renew = (benefit_pv - first_claim) / renewal_annuity
                window = death[1:min(end, 10)]
                if replay:
                    renewal_weight = sum(w[j] * gross[j] for j in range(1, end))
                    renew = ((benefit_pv - first_claim) * gross[1] / renewal_weight) if renewal_weight else 0.0
                    renew_cap = cap * sum(window) / len(window)
                else:
                    renew_cap = cap * sum(death[1:10]) / len(death[1:10])
                allowance = max(0.0, min(renew_cap, renew) - first_claim)
        pv_gross = sum(w[y - first] * gross[y] for y in range(first, end))
        target = benefit_pv - begin_cash + allowance
        # Model 830 §§4H, 4K; A-830 ¶¶11,14 require the proportional scale.
        # An explicit parallel candidate honors US statutory §4 term step 2's
        # literal "each later segment net level" (and no allowance there).
        factor = target / (annuity if later_level and first else pv_gross)
        for y in range(first, end):
            result[y] = factor * ((gross[y] > 0) if later_level and first else gross[y])
        if replay and first == 0:
            result[0] -= allowance
        details.append(dict(start_duration_year=first, end_duration_year=end, benefit_pv=benefit_pv,
                            gross_pv=pv_gross, gross_annuity=annuity, net_premium_factor=factor,
                            expense_allowance=allowance, start_unusual_cash=begin_cash,
                            end_unusual_cash_pv=endowment, net_premium_pv=target))
    return result, details


def annuity_values(q, v, death, premium, raw=False):
    n = len(q)
    values = [0.0] * (n + 1)
    # Model 830 §§4H(4), 4K; A-830 ¶¶11(d),14. Include every future
    # segment. CSV at shared segment boundaries is a matched endowment/single
    # premium that cancels in the full prospective reserve, but sets net premiums.
    for y in reversed(range(n)):
        values[y] = v * (q[y] * death[y] + (1 - q[y]) * values[y + 1]) - premium[y]
    # US statutory §4 traditional-life step 4 and §8: negative terminal values held at zero.
    return values if raw else [max(0.0, a) for a in values]


def monthly(values, premium, y, m, timing, mode):
    # US statutory §4 traditional-life step 5 and §8: linear interpolation,
    # with net premium unearned or a separate deferred premium asset on mean.
    terminal = values[y] * (1 - m / 12) + values[y + 1] * m / 12
    if m == 0:
        return terminal, 0.0
    months_to_due = 12 // mode - m % (12 // mode)
    if m % (12 // mode) == 0:
        months_to_due = 0
    if timing == "mean":
        return (terminal + (1 - m / 12) * premium[y],
                (12 - m - months_to_due) / 12 * premium[y])
    return terminal + months_to_due / 12 * premium[y], 0.0


def tabular(q, v, death, m, mode, timing):
    # Model 830 §§4I, 6C; A-830 ¶¶12,23. US statutory §4 term step 5.
    # UDD, annual end-of-year claims; count unpaid coverage to the chosen endpoint.
    if timing == "mean":
        remaining = 12 - m
    elif m == 0 or m % (12 // mode) == 0:
        remaining = 0
    else:
        remaining = 12 // mode - m % (12 // mode)
    return death * q * (remaining / 12) / (1 - q * m / 12) * v ** (1 - m / 12)


def cash_schedule(record):
    if record["id"] == "T830-25":
        return {9: 5500.0, 10: 5500.0, 11: 5500.0}
    return {}


def unusual_cash_candidates(csv, q, v, gross, death, cap, nf_rate, replay=False):
    # Model 830 §6D; A-830 ¶24. US statutory §4 term step 4.
    # No first-year surrender charge. Mark cash increases beyond the threshold.
    unusual = {k: value for k, value in csv.items()
               if value - csv.get(k - 1, 0) >
               1.1 * (gross[k - 1] + nf_rate * (csv.get(k - 1, 0) + gross[k - 1]))}
    if not unusual:
        return {}, [], [0.0] * (len(q) + 1), [0.0] * len(q)
    extents = [0, *sorted(unusual), len(q)]
    spans = list(zip(extents, extents[1:]))
    premium, details = assign_premiums(q, v, gross, death, spans, cap, unusual, replay=replay)
    vals = [0.0] * (len(q) + 1)
    for first, end in reversed(spans):
        # At an unusual anniversary the independent following window begins,
        # but preceding monthly interpolations need the endpoint value as well.
        value = unusual.get(end, 0)
        for y in reversed(range(first, end)):
            value = q[y] * death[y] * v + (1 - q[y]) * v * value - premium[y]
            vals[y] = max(0.0, value)
        vals[first] = max(vals[first], unusual.get(first, 0))
    return unusual, details, vals, premium


def close_row(r, group, rate_table, replay=False):
    year = int(r["cohort"])
    b = basis(year, group)
    name = b["table"]
    age = int(r["issue_age"])
    identity = r["sex"], "NS" if r["smoker"] == "nonsmoker" else "SM", r["uw_class"], age
    start_age, scale, fee = renewal_scale()
    coverage = min(int(r["coverage_years"] or 200), int(r["coverage_to_age"] or 200) - age)
    term = int(r["plt_to_age"]) - age if r["plt_to_age"] else coverage
    guarantee = term
    band = "le10" if guarantee <= 10 else "10to20" if guarantee <= 20 else "gt20"
    # Model 830 §§4H(3), 4K(2); A-830 ¶¶11(c),14(b); A-820 ¶¶7–9.
    rate, rate_source = rate_table[year, band]
    increment = Decimal("0.0025")
    nf_rate = float((Decimal(str(rate)) * Decimal("1.25") / increment).quantize(
        Decimal(1), rounding=ROUND_HALF_UP) * increment)
    v = 1 / (1 + rate)
    mode = MODES[r["premium_mode"]]
    face = [float(r["face"])] * term
    grades = [float(value) for value in r["graded_pcts"].split("|") if value]
    death = [value * (grades[min(y, len(grades) - 1)] if grades else 1) for y, value in enumerate(face)]
    # Model 830 §§4B, 4D; A-830 ¶¶5,7. US statutory §4 term introduction
    # includes guaranteed post-level scale. Term overview §3.4 gives fee and mode mechanics.
    gross = [((scale[age + y - start_age] * face[y] / 1000 + fee) if y >= coverage else
              float(r["modal_premium"]) * mode if (y < int(r["pay_years"]) or (r["plt_to_age"] and y >= coverage)) else 0)
             for y in range(term)]
    spans, first_end, tests = boundaries(identity, name, gross, face, b["segment_adjustment"], replay)
    q = [q_at(name, *identity, y + 1, ultimate=y >= first_end) for y in range(term)]
    q_floor = [q_at(name, *identity, y + 1, ultimate=True) for y in range(term)]
    # No optional X election in fixtures; use the same statutory mortality for
    # deficiency before capping premiums. An elected Schedule X would change q, not spans.
    q_def = q[:]
    cap = cap_19pay(name, identity, v, 1)
    unusual, unusual_detail, un_vals, un_p = unusual_cash_candidates(
        cash_schedule(r), q, v, gross, death, cap, nf_rate, replay)
    ns, seg_detail = assign_premiums(q, v, gross, death, spans, cap, {} if replay else unusual, replay=replay)
    nl, level_detail = assign_premiums(q, v, gross, death, spans, cap, unusual, later_level=True, replay=replay)
    unit_span = [(0, term)]
    nu, unit_detail = assign_premiums(q, v, gross, death, unit_span, cap, {}, replay=replay)
    ds, _ = assign_premiums(q_def, v, gross, death, spans, cap, {} if replay else unusual, replay=replay)
    du, _ = assign_premiums(q_def, v, gross, death, unit_span, cap, {}, replay=replay)
    # Model 830 §§5B,6B; A-830 ¶¶17,22. US statutory §4 term step 6.
    ds_cap = list(map(min, ds, gross))
    du_cap = list(map(min, du, gross))
    segmented_path = bool(len(spans) > 1 or r["plt_to_age"] or unusual)
    s = annuity_values(q, v, death, ns, raw=replay and segmented_path)
    lvl = annuity_values(q, v, death, nl)
    u = annuity_values(q, v, death, nu, raw=replay and segmented_path)
    s_def = annuity_values(q_def, v, death, ds_cap)
    u_def = annuity_values(q_def, v, death, du_cap)
    d_terminal = [0.0] * (term + 1)
    if replay and b["deficiency"]:
        if segmented_path:
            abs_un = un_vals if unusual else [-float("inf")] * (term + 1)
            raw_sd = annuity_values(q_def, v, death, ds_cap, raw=True)
            raw_ud = annuity_values(q_def, v, death, du_cap, raw=True)
            d_terminal = [max(0.0, (a if x >= z - 1e-9 else b) - max(x,z,h))
                          for a,b,x,z,h in zip(raw_sd, raw_ud, s, u, abs_un)]
        else:
            raw = annuity_values(q, v, death, ns, raw=True)
            raw_def = annuity_values(q, v, death, ds_cap, raw=True)
            d_terminal = [max(0.0, d - max(0.0, z)) for d, z in zip(raw_def, raw)]
    # Arithmetic identities, independent of engine results.
    for premium, details in [(ns, seg_detail), (nl, level_detail), (nu, unit_detail)]:
        for seg in details:
            start, stop = seg["start_duration_year"], seg["end_duration_year"]
            w = pv_weights(q, v, start, stop)
            assert isclose(sum(w[j - start] * premium[j] for j in range(start, stop)),
                           seg["net_premium_pv"] - (seg["expense_allowance"] if replay else 0), rel_tol=1e-12, abs_tol=1e-9)
    assert all(d <= g + 1e-9 for d, g in zip(ds_cap, gross))
    assert all(d <= g + 1e-9 for d, g in zip(du_cap, gross))
    issue = date.fromisoformat(r["issue_date"])
    first = months_between(issue, date.fromisoformat(CLOSE))
    end = term * 12
    annual_ledger = {
        "basis": b, "annual_modal_count": mode, "interest_rate": rate, "rate_source": rate_source,
        "unusual_cash_anniversaries": unusual, "cap_19pay": cap, "segments": seg_detail,
        "later_level_alternative_segments": level_detail, "unitary": unit_detail, "unusual_cash_segments": unusual_detail,
        "annual": [dict(policy_year=y+1, face=face[y], death_benefit=death[y], guaranteed_gross_premium=gross[y],
                        basic_qx=q[y], floor_qx=q_floor[y], deficiency_qx=q_def[y],
                        next_segment_test=tests[y+1] if y+1 < term else None,
                        segmented_net_premium=ns[y], unitary_net_premium=nu[y],
                        unusual_cash_net_premium=un_p[y], documented_net_level_later_premium=nl[y],
                        segmented_deficiency_uncapped_net=ds[y], unitary_deficiency_uncapped_net=du[y],
                        segmented_deficiency_net_premium=ds_cap[y], unitary_deficiency_net_premium=du_cap[y],
                        segmented_terminal=s[y], unitary_terminal=u[y], unusual_terminal=un_vals[y])
                   for y in range(term)]
    }
    def replay_monthly(values, premium, t):
        y, m = divmod(max(0, t - 1), 12)
        m = t - 12*y
        if b["timing"] == "mean":
            due = [k for k in range(0, 12, 12//mode) if (y < int(r["pay_years"]) or (r["plt_to_age"] and y >= coverage))]
            asset = sum(k >= m for k in due) / len(due) * premium[y] if due else 0
            return (values[y] + premium[y] + values[y+1]) / 2, asset
        return (values[y] * (1-m/12) + values[y+1] * m/12 + share(y, m) * premium[y], 0)

    def share(y, m):
        if m == 12:
            return 0
        due = [k for k in range(0, 12, 12//mode)
               if k >= max(1, m) and (y < int(r["pay_years"]) or (r["plt_to_age"] and y >= coverage))]
        return ((min(due) if due else 12) - m) / 12

    output = []
    for elapsed in range(first, (first if group == "cohort" else end) + 1):
        y, m = divmod(elapsed, 12)
        active = y < term
        idx = next((i for i, (start, stop) in enumerate(spans) if start <= y < stop), None)
        seg_start, seg_end = spans[idx] if active else (None, None)
        seg, dpa_s = monthly(s, ns, y, m, b["timing"], mode) if active else (0.0, 0.0)
        unit, dpa_u = monthly(u, nu, y, m, b["timing"], mode) if active else (0.0, 0.0)
        alt, _ = monthly(lvl, nl, y, m, b["timing"], mode) if active else (0.0, 0.0)
        # A month prior to an unusual anniversary interpolates toward its own pure endowment,
        # not a larger candidate that begins at the subsequent anniversary.
        local_un_vals = un_vals
        if active and y + 1 in unusual and un_vals[y + 1] != unusual[y + 1]:
            local_un_vals = un_vals[:]
            local_un_vals[y + 1] = unusual[y + 1]
        un, dpa_un = (monthly(local_un_vals, un_p, y, m, b["timing"], mode)
                      if active and unusual else (0.0, 0.0))
        q_floor_money = tabular(q_floor[y], v, death[y], m, mode, b["timing"]) if active else 0.0
        if replay:
            seg, dpa_s = replay_monthly(s, ns, elapsed)
            unit, dpa_u = replay_monthly(u, nu, elapsed)
            un, dpa_un = replay_monthly(un_vals, un_p, elapsed) if unusual else (0.0, 0.0)
            p, frac = divmod(elapsed - 1, 12)
            frac += 1
            q_cost = q_floor[p] if issue.year >= 2004 else q[p]
            if b["timing"] == "mean":
                cost_share = (12 - frac) / 12
            else:
                cost_share = share(p, frac)
            q_floor_money = cost_share * q_cost * v * death[p]
        method = "segmented" if seg >= unit - 1e-10 else "unitary"
        # Model 830 §§6A–D; A-830 ¶¶21–24. US statutory §4 term step 5.
        coins = {"segmented": seg, "unitary": unit, "unusual_cash": un, "tabular": q_floor_money}
        winner = max(coins, key=lambda k: round(coins[k], 10))
        basic = coins[winner]
        dpa = {"segmented": dpa_s, "unitary": dpa_u, "unusual_cash": dpa_un, "tabular": 0}[winner]
        if replay:
            non_tabular = max(("segmented", "unitary", "unusual_cash"), key=coins.__getitem__)
            dpa = {"segmented": dpa_s, "unitary": dpa_u, "unusual_cash": dpa_un}[non_tabular]
        qty_s, da_s = monthly(s_def, ds_cap, y, m, b["timing"], mode) if active else (0.0, 0.0)
        qty_u, da_u = monthly(u_def, du_cap, y, m, b["timing"], mode) if active else (0.0, 0.0)
        quantity_a = qty_s if method == "segmented" else qty_u
        deficiency = max(0.0, quantity_a - basic) if b["deficiency"] else 0.0
        if replay:
            deficiency, _ = replay_monthly(d_terminal, [0.0] * term, elapsed)
        payoff = cash_schedule(r)
        csv = payoff.get(y, 0) * (1 - m / 12) + payoff.get(y + 1, 0) * m / 12
        reserve = max(basic + deficiency, csv)
        seg_components = []
        if active:
            # Model 830 §4H(4) attribution at adjacent anniversaries; retain
            # signed future segments here even when the final reserve is floored.
            def components(t):
                w = pv_weights(q, v, t, term)
                return [sum(w[j - t] * (v * q[j] * death[j] - ns[j])
                            for j in range(max(t, a), z)) for a, z in spans]
            left, right = components(y), components(y + 1)
            seg_components = [a * (1 - m / 12) + z * m / 12 for a, z in zip(left, right)]
            seg_components[idx] += seg - (s[y] * (1 - m / 12) + s[y + 1] * m / 12)
        if active and not replay:
            terminal_raw = sum(left) * (1 - m / 12) + sum(right) * m / 12
            clamped = s[y] * (1 - m / 12) + s[y + 1] * m / 12
            assert isclose(sum(seg_components) + clamped - terminal_raw, seg, abs_tol=1e-8)
        output.append(dict(
            policy_id=r["id"], plan=r["plan_code"], sex=r["sex"], smoker=r["smoker"], risk_class=r["uw_class"],
            issue_age=age, issue_date=r["issue_date"], close_date=end_month(issue, elapsed).isoformat(),
            projection_month=elapsed-first, duration_month=elapsed, policy_year=y+1 if active else "",
            month_into_year=m, guarantee_years=guarantee, rate_band=band, valuation_interest=rate, rate_source=rate_source,
            mortality_table=name, rate_slice="/".join(identity[:2] if name.startswith("1980") else identity[:3]),
            last_select_duration=min(first_end, 25) if not name.startswith("1980") else 0,
            segment_count=len(spans), segment_start=seg_start, segment_end=seg_end,
            segment_ends=json.dumps([stop for start, stop in spans], separators=(",", ":")),
            qx_basic=q[y] if active else "", qx_tabular_basis=q_floor[y] if active else "",
            qx_deficiency=q_def[y] if active else "",
            annual_guaranteed_gross=gross[y] if active else 0, annual_face=face[y] if active else 0,
            annual_death_benefit=death[y] if active else 0,
            segmented_annual_net=ns[y] if active else 0, unitary_annual_net=nu[y] if active else 0,
            unusual_csv_annual_net=un_p[y] if active else 0,
            segmented_annual_deficiency_net=ds_cap[y] if active else 0, unitary_annual_deficiency_net=du_cap[y] if active else 0,
            segmented_candidate=seg, unitary_candidate=unit, unusual_cash_candidate=un, tabular_candidate=q_floor_money,
            documented_later_level_candidate=alt, segmented_candidate_components=json.dumps(seg_components, separators=(",", ":")),
            segmented_dpa=dpa_s, unitary_dpa=dpa_u, unusual_cash_dpa=dpa_un, basic_dpa=dpa,
            segmented_deficiency_dpa=da_s, unitary_deficiency_dpa=da_u, basic_winner=winner, basic=basic,
            deficiency_method=method if b["deficiency"] else "off", segmented_quantity_a=qty_s,
            unitary_quantity_a=qty_u, quantity_a=quantity_a, deficiency=deficiency,
            cash_surrender_floor=csv, cash_value_floor_excess=max(0.0, csv - basic - deficiency), reserve=reserve))
    return output, annual_ledger


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model-inputs", type=Path, help="Export reproducible engine input deck to this directory.")
    parser.add_argument("--replay-output", type=Path, help="Write separate replay-convention CSVs to this directory.")
    args = parser.parse_args()
    groups = fixtures()
    rates = rate_entries()
    write_manifest(groups)
    if args.model_inputs:
        materialize(args.model_inputs.resolve(), groups)
    ledger = {}
    for group, records in groups.items():
        calculated = []
        for r in records:
            output, ledger[r["id"]] = close_row(r, group, rates)
            calculated.extend(output)
        write_csv(HERE / (group + ".csv"), calculated)
    if args.replay_output:
        args.replay_output.mkdir(parents=True, exist_ok=True)
        for group, records in groups.items():
            write_csv(args.replay_output / (group + ".csv"),
                      [row for r in records for row in close_row(r, group, rates, replay=True)[0]])
    (HERE / "annual_ledgers.json").write_text(json.dumps(ledger, indent=2, allow_nan=False) + "\n")


if __name__ == "__main__":
    main()
