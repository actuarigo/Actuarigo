#!/usr/bin/env python3
"""Compare payout unit/seriatim rebuild with the CLI's public reserve outputs."""
import argparse
import re
from collections import Counter
from pathlib import Path

from rebuild import csv_rows, STATES


def logged_basis(log):
    pattern = re.compile(r"(\w+): model point (\S+): AG IX: (immediate annuity|not an immediate annuity)"
                         r"[: (]+first payment in policy month (\d+).*; rate ([-.0-9]+)% .*band (\w+)\)")
    rates = {}
    for line in log.read_text().splitlines():
        if match := pattern.search(line):
            case, record, label, first, rate, band = match.groups()
            rates[case, record] = (label, int(first), float(rate) / 100, band)
    return rates


def report(case, engine, expected, rates):
    summaries = {r["id"]: r for r in csv_rows(engine / "policy_summary.csv")}
    details = {i: {int(d["month"]): d for d in csv_rows(engine / f"{i}_cashflows.csv")}
               for i in summaries} if case != "cohort" else {}
    totals = Counter()
    tied = Counter()
    unopened = set()
    mismatches = set()
    rebuilt, actual = 0.0, 0.0

    def comparison(field, near):
        totals[field] += 1
        if near:
            tied[field] += 1
        else:
            mismatches.add(row["id"])
            print(case, row["id"], row["month"], field, "FAIL")

    def dollars(field, model, reference, scale, output_precision):
        tolerance = max(0.01 * scale, abs(reference) * 1e-6)
        comparison(field, abs(model - reference) <= tolerance + output_precision)

    for row in expected:
        i, month = row["id"], int(row["month"])
        policy = summaries[i]
        count = float(row["inforce"])
        reserve = float(row["reserve"])
        if month == 0:
            rebuilt += reserve
            value = float(policy["opening_reserve"])
            actual += value
            dollars("reserve", reserve, value, count, 0.5e-6)
            if count:
                dollars("reserve per surviving contract (derived)", reserve / count,
                        value / count, 1, 0.5e-6 / count)
            label, first, rate, band = rates[case, i]
            expected_band = "VMV" if int(row["issue_year"]) >= 2018 else "SVL_" + row["issue_year"]
            comparison("valuation band", band == expected_band and f"band {band}" in policy["reserve_method"])
            comparison("valuation rate", abs(rate - float(row["valuation_rate"])) <= 5e-7)
            comparison("AG IX classification", (label == "immediate annuity") ==
                       (row["classification"] == "immediate"))
            comparison("first payment month", first == int(row["first_payment_policy_month"]))
            for field in ("sex", "issue_age", "plan_code", "uw_class"):
                comparison(f"input {field}", str(row[field]).lower() == policy[field].lower())
            comparison("input issue year", row["issue_year"] == policy["issue_date"][:4])
            comparison("input duration", row["next_policy_month"] == policy["duration_months_at_start"])
            comparison("input opening count", count == float(policy["policy_count"]))
        else:
            detail = details[i][month]
            value = float(detail["reserve_eom"])
            # Reported BOM counts, used as weights in the rebuild, are rounded to
            # ten decimal places. Bound the resulting error in reserve dollars.
            precision = .5e-10 * (1 + sum(abs(float(row[f"reserve_per_{s}"])) for s in STATES))
            dollars("reserve", reserve, value, count, precision)
            if count:
                dollars("reserve per surviving contract (derived)", reserve / count,
                        value / count, 1, precision / count)
        if month + 1 in details.get(i, {}):
            detail = details[i][month + 1]
            comparison("calendar close", int(row["valuation_month"][:4]) * 12 +
                       int(row["valuation_month"][5:7]) + 1 == int(detail["period_start"][:4]) * 12 +
                       int(detail["period_start"][5:7]))
            # These are projected, not statutory mortality or statutory payments.
            for state in STATES:
                comparison(f"projection {state}", abs(float(row[state]) - float(detail[state + "_bom"])) <= 5e-10)
            if count:
                dollars("scheduled projection payment (per contract)", float(row["next_payment"]),
                        float(detail["payment_amount"]), 1, .5e-10)
            comparison("projection total count", abs(float(detail["inforce_bom"]) - count) <= 5e-10)
        unopened.add(i)
    assert unopened == set(summaries)
    for field in sorted(totals):
        print(f"  {field}: {tied[field]}/{totals[field]}")
    core = ("reserve", "valuation rate", "valuation band", "AG IX classification",
            "first payment month")
    print(f"{case}: {sum(tied[f] for f in core)}/{sum(totals[f] for f in core)} reserve/basis comparisons, "
          f"{tied.total()}/{totals.total()} including context, "
          f"{len(summaries)-len(mismatches)}/{len(summaries)} records, "
          f"opening {rebuilt:.2f}/{actual:.2f}")
    return not mismatches


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("engine", type=Path, help="engine output root")
    p.add_argument("log", type=Path, help="CLI log from the same run")
    p.add_argument("--rebuilt", type=Path, default=Path(__file__).resolve().parent)
    args = p.parse_args()
    rates = logged_basis(args.log)
    outcomes = [report(c, args.engine / c, csv_rows(args.rebuilt / f"{c}.csv"), rates)
                for c in ("typical", "featured", "cohort")]
    raise SystemExit(not all(outcomes))


if __name__ == "__main__":
    main()
