#!/usr/bin/env python3
"""Recalculate starter Bermuda MYGA cash flows and IFRS 17 present values.

Takes the copied model's config directory and close date. Uses raw contract
records, mortality, assumptions and named curve, never engine code or output.
Requires PyYAML. Broader products, stress risk adjustment and statements are
not calculated. Fresh-start cohorts with no supplied risk adjustment or shocks
have zero margin, loss component and risk adjustment. The script also supplies
the first year's single premium received for a separate recognition check.
At death the investment component is the cash value net of the surrender
charge before any market value adjustment, capped at the death benefit (#526).
"""
import argparse
import csv
import datetime as dt
import math
import sys
from collections import Counter, defaultdict
from pathlib import Path

import yaml


def load(path):
    return yaml.safe_load(path.read_text())


def rows(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(line for line in f if not line.startswith("#")))


def tables(path):
    return {sex: {int(row["attained_age"]): float(row["rate"])
                  for row in rows(path) if row["sex"] == word}
            for sex, word in [("M", "male"), ("F", "female")]}


def tenor(text):
    return int(text[:-1]) * (12 if text.endswith("y") else 1)


def discounts(knots, months, forward_tail=False):
    vals = sorted((tenor(k), v) for k, v in knots.items())
    factors = [1.]
    for m in range(1, months + 1):
        if m > vals[-1][0] and forward_tail:
            factors.append(factors[-1] * (factors[-1] / factors[-2]))
            continue
        if m <= vals[0][0]:
            rate = vals[0][1]
        elif m >= vals[-1][0]:
            rate = vals[-1][1]
        else:
            for (a, s), (b, r) in zip(vals, vals[1:]):
                if a <= m <= b:
                    rate = s + (r - s) * (m - a) / (b - a)
                    break
        factors.append((1 + rate) ** (-m / 12))
    return factors


def select(rules, plan):
    return next(row["value"] for row in rules if row["plan"] == plan)


def qmonth(q):
    return 1 - (1 - q) ** (1 / 12)


def from_year(sequence, year, tail=True):
    if year <= len(sequence):
        return sequence[year - 1]
    return sequence[-1] if tail else 0.


# --before-526: the replaced split (the whole account at death is investment),
# a diagnostic only.
BEFORE_526 = False


def contract(record, basis, val, mortality, improvement, disc, project_disc, horizon, locked):
    plan = record["plan_code"]
    issue = dt.date.fromisoformat(record["issue_date"])
    duration = (val.year - issue.year) * 12 + val.month - issue.month + 1
    age = int(record["issue_age"])
    sex = record["sex"]
    guarantee = select(basis["account_value"]["crediting"], plan)
    term = guarantee["guarantee_months"]
    terms = basis["account_value"]["contract"]
    mva = terms["market_value_adjustment"]
    lapse = select(basis["lapse"]["rates_by_policy_year"], plan)
    charges = select(terms["surrender_charge_by_policy_year"], plan)
    expenses = basis["expenses"]["items"]
    commission = basis["commissions"]["items"]
    fixed_maint = next(e for e in expenses if e["counts_as"] == "maintenance" and e["charged_on"] == "per_policy")
    av_maint = next(e["rate"] for e in expenses if e["counts_as"] == "maintenance" and e["charged_on"] == "account_value")
    av_comm = next(e["rate_by_policy_year"][0] for e in commission if e["charged_on"] == "account_value")
    av, minimum, lives = (float(record[k]) for k in ("account_value", "minimum_cash_value", "policy_count"))
    rate = float(record["credited_rate"])
    assert duration > 0 and record["premium_mode"] == "single"
    assert all(e.get("policy_fee", 0) == 0 for e in [terms])
    assert terms["minimum_cash_value"]["annual_fee"] == 0
    base_min = (1 + terms["minimum_cash_value"]["rate"]) ** (1 / 24)
    result = Counter()
    result["premiums_received_before_close"] = float(record["modal_premium"]) * lives
    for t in range(min(horizon, (basis["maturity_age"] - age) * 12 - duration)):
        d = duration + t
        py = d // 12 + 1
        year = val.year + (val.month + t) // 12
        attained = age + py - 1
        forward = (project_disc[t] / project_disc[t + 60]) ** (1 / 5) - 1
        if t > 0 and d % term == 0:
            rate = max(guarantee["floor"], forward + guarantee["renewal"]["spread"])
        if d < term:
            j = forward + mva["market_rate"]["spread"]
            adj = max(mva["floor"], min(mva["cap"], ((1 + rate) / (1 + j)) ** ((term - d - 0.5) / 12) - 1))
        else:
            adj = 0.
        growth = (1 + rate) ** (1 / 24)
        withdrawal = av * from_year(terms["partial_withdrawal_by_policy_year"], py) / 12
        at_exit = av * growth - withdrawal
        minimum_mid = max(0., minimum * base_min - withdrawal)
        charge = from_year(charges, py, tail=False)
        paid = lambda a: max(minimum_mid, at_exit * (1 + (1 - terms["free_withdrawal"]) * (a - charge)))
        q = mortality[sex][attained] * (1 - improvement[sex][attained]) ** (year - 2012)
        deaths = lives * qmonth(q)
        surrenders = (lives - deaths) * qmonth(from_year(lapse, py))
        remaining = lives - deaths - surrenders
        maturity = remaining if d + 1 == (basis["maturity_age"] - age) * 12 else 0.
        maturity_topup = maturity * max(0., minimum_mid - at_exit)
        # Death (#526, audit finding 2): the death benefit is the account or
        # the minimum. Its investment component is what a surrender would pay
        # that month before any market value adjustment, net of the surrender
        # charge, capped at the death benefit; the rest is a claim.
        death_benefit = max(minimum_mid, at_exit)
        death_investment = paid(0.) if not BEFORE_526 else at_exit
        death_investment = min(death_investment, death_benefit)
        death_claim = deaths * (death_benefit - death_investment)
        investment = deaths * death_investment + maturity * at_exit + surrenders * paid(adj) + lives * withdrawal
        maint = lives * (fixed_maint["rate"] * (1 + fixed_maint["inflation"]) ** (t / 12) + av * (av_maint + (av_comm if py >= 2 else 0))) / 12
        factor = math.sqrt(disc[t] * disc[t + 1])
        result["claims"] += factor * (death_claim + maturity_topup)
        result["investment"] += factor * investment
        result["expenses"] += factor * maint
        locked_factor = math.sqrt(locked[t] * locked[t + 1])
        result["locked_fcf"] += locked_factor * (death_claim + maturity_topup + investment + maint)
        result["coverage_units"] += disc[t] * lives * av
        result["locked_coverage_units"] += locked[t] * lives * av
        result["mva"] += factor * surrenders * (paid(adj) - paid(0.))
        result["mva_as_claims_by_documented_default"] += factor * surrenders * max(0., paid(adj) - paid(0.))
        av = at_exit * growth
        minimum = minimum_mid * base_min
        lives = remaining - maturity
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path)
    parser.add_argument("date")
    parser.add_argument("--inforce", type=Path)
    parser.add_argument("--before-526", action="store_true",
                        help="diagnostic: the replaced death split, the whole account as investment")
    args = parser.parse_args()
    global BEFORE_526
    BEFORE_526 = args.before_526
    root = args.config
    date = dt.date.fromisoformat(args.date)
    basis_path = root / "assumptions/myga.yaml"
    basis = load(basis_path)
    mt = basis["mortality"]
    mortality = tables(basis_path.parent / mt["table"])
    improvement = tables(basis_path.parent / mt["improvement"]["scale"])
    market = "market.yaml" if args.date == "2025-12-31" else f"market_{args.date}.yaml"
    curve = next(c["values"] for c in load(root / "bermuda" / market)["curves"] if c["name"] == "rf")
    horizon = 540
    assert args.date in {"2025-12-31", "2026-03-31"}, "This script covers the two audit closes."
    payment = discounts(curve, horizon)
    forward = discounts(curve, horizon + 60, forward_tail=True)
    if args.date == "2026-03-31":
        prior_curve = next(c["values"] for c in load(root / "bermuda/market.yaml")["curves"] if c["name"] == "rf")
        prior = discounts(prior_curve, horizon + 3)
        locked = [prior[i + 3] / prior[3] for i in range(horizon + 1)]
    else:
        locked = payment
    result = defaultdict(Counter)
    for row in rows(args.inforce or root / "inforce/bermuda_myga.csv"):
        result[row["cohort"]].update(contract(row, basis, date, mortality, improvement, payment, forward, horizon, locked))
    all_keys = set().union(*(value.keys() for value in result.values()))
    result["total"] = Counter({key: sum(value[key] for value in result.values()) for key in all_keys})
    out = csv.writer(sys.stdout)
    keys = ("premiums", "claims", "investment", "expenses", "acquisition", "coverage_units", "locked_coverage_units", "locked_fcf", "mva",
            "mva_as_claims_by_documented_default", "premiums_received_before_close")
    out.writerow(["issue_year", *keys, "fcf"])
    for year, value in sorted(result.items()):
        out.writerow([year, *(f"{value[key]:.2f}" for key in keys),
                      f"{sum(value[k] for k in ('claims', 'investment', 'expenses')):.2f}"])


if __name__ == "__main__":
    main()
