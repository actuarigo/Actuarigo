#!/usr/bin/env python3
"""Discount the mixed term fixture's ceded projection (not its IFRS 17 outputs).

The input CSV is an extract of monthly treaty cash flows from the ordinary
underlying projection. This checks the held IFRS 17 present value calculation
from those undiscounted cash flows, not the mortality or treaty projection.
The current spot curve quotes below are transcribed from the two market files.
The locked-in curve is the January curve, rolled three months at April.
"""

import argparse
import csv
from math import fsum, isclose, sqrt


TERMS = (1, 12, 60, 120, 240, 360)
JANUARY = (0.03, 0.032, 0.036, 0.04, 0.043, 0.044)
APRIL = (0.0315, 0.0335, 0.0375, 0.0415, 0.0445, 0.0455)


def annual_spot(month, rates):
    if month <= TERMS[0]:
        return rates[0]
    for lo, hi, left, right in zip(TERMS, TERMS[1:], rates, rates[1:]):
        if month <= hi:
            return left + (right - left) * (month - lo) / (hi - lo)
    return rates[-1]


def discount(month, rates):
    return (1 + annual_spot(month, rates)) ** (-month / 12)


def pv_factor(month, tau, rates, roll):
    base = discount(roll, rates)
    start = discount(roll + month - 1, rates) / base
    end = discount(roll + month, rates) / base
    if tau == 0.5:
        return sqrt(start * end)
    return start ** (1 - tau) * end ** tau


def present_values(flows, rates, roll=0):
    premiums, recoveries, allowances = [], [], []
    for row in flows:
        month = int(row["month"])
        premium_factor = pv_factor(month, float(row["premium_tau"]), rates, roll)
        recovery_factor = pv_factor(month, float(row["death_tau"]), rates, roll)
        premiums.append(float(row["premium"]) * premium_factor)
        recoveries.append(float(row["death"]) * recovery_factor)
        allowances.append(float(row["allowance"]) * premium_factor)
    p, r, a = map(fsum, (premiums, recoveries, allowances))
    return p, r, a, fsum((r, a, -p))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("flows")
    parser.add_argument("--close", choices=("2026-01-31", "2026-04-30"), required=True)
    parser.add_argument("--expected", type=float, nargs=2, metavar=("CURRENT", "LOCKED"))
    args = parser.parse_args()
    with open(args.flows, newline="", encoding="utf-8") as source:
        flows = list(csv.DictReader(source))
    current = APRIL if args.close == "2026-04-30" else JANUARY
    roll = 3 if args.close == "2026-04-30" else 0
    totals = [present_values(flows, current), present_values(flows, JANUARY, roll)]
    print("curve,premiums,recoveries,allowances,fulfillment_cash_flows")
    for name, values in zip(("Current", "Locked"), totals):
        print(name + "," + ",".join(f"{value:.2f}" for value in values))
    if args.expected:
        for (_, _, _, calculated), observed in zip(totals, args.expected):
            if not isclose(calculated, observed, rel_tol=0, abs_tol=0.005):
                raise SystemExit(f"FAIL this did not tie to the cent: {calculated=} {observed=}")


if __name__ == "__main__":
    main()
