#!/usr/bin/env python3
"""Independently project the two selected starter CLOs, without a valuation overlay."""
import argparse
import calendar
import csv
from datetime import date
from pathlib import Path

import yaml
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from starter_projection import settings as starter_settings  # noqa: E402


HERE = Path(__file__).resolve().parent
STARTER = HERE.parents[3] / "examples/starter/model/config"
HOLDINGS = ("c1_0000", "c1_0002")
FIELDS = (
    "asset_id", "scenario", "month", "date", "coupon_rate", "opening_par",
    "opening_book_value", "interest_accrual", "interest", "scheduled_principal",
    "balloon", "prepayment", "default_cost", "closing_par", "book_value",
    "accrued_interest",
)


def load_yaml(path):
    with path.open() as f:
        return yaml.safe_load(f)


def read_csv(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(f))


def shift_month(d, offset):
    # Asset classes §2.1: "keeping the day of the month or the month's last day".
    y, mo = divmod(d.year * 12 + d.month - 1 + offset, 12)
    mo += 1
    last = calendar.monthrange(y, mo)[1]
    is_eom = d.day == calendar.monthrange(d.year, d.month)[1]
    return date(y, mo, last if is_eom else min(d.day, last))


def month_index(valuation_date, d):
    return 12 * (d.year - valuation_date.year) + d.month - valuation_date.month


def schedule(h, valuation_date):
    # Asset classes §3.3: "Its payment dates are the coupon dates counted back
    # from the window end date" and the CLO window starts at "the first payment
    # date after" reinvestment ends, subject to a later window start.
    end = date.fromisoformat(h["window_end_date"])
    reinvestment_end = date.fromisoformat(h["reinvestment_end_date"])
    start = date.fromisoformat(h["window_start_date"]) if h["window_start_date"] else None
    freq = int(h["frequency"])
    if freq not in {1, 2, 4, 12}:
        raise ValueError("Unsupported frequency")
    interval = 12 // freq
    coupons, principal = set(), []
    d, n = end, 0
    while d > valuation_date:
        m = month_index(valuation_date, d)
        coupons.add(m)
        if d > reinvestment_end and (start is None or d >= start):
            principal.append(m)
        n += 1
        d = shift_month(end, -n * interval)
    if not principal:
        raise ValueError("No principal payments remain")
    return coupons, {m: i for i, m in enumerate(principal, 1)}, interval, d


def spot(points, t, baseline):
    # The original assumption interpolated through time. The reconciled rule
    # uses the last reported curve, including after the final scenario row.
    if t <= points[0][0]:
        return points[0][1]
    for (t0, r0), (t1, r1) in zip(points, points[1:]):
        if t < t1 or (baseline and t == t1):
            return r0 + (r1 - r0) * (t - t0) / (t1 - t0) if baseline else r0
    return points[-1][1]


def rows(h, valuation_date, scenario, points, annual_default, horizon, baseline):
    coupons, payments_left, interval, last_coupon = schedule(h, valuation_date)
    final = max(payments_left)
    par, book, coupon = (float(h[k]) for k in ("par", "book_value", "coupon_rate"))
    if h["coupon_type"] != "float" or book != par:
        raise ValueError("This replication covers only the chosen at-par floating CLOs")
    # Asset classes §2.1: "whole months since the last coupon date".
    accrued = par * coupon / 12 * month_index(last_coupon, valuation_date)
    # Asset classes §2.1: monthly default "1 − (1 − annual default rate)^(1/12)".
    monthly_default = 1 - (1 - annual_default) ** (1 / 12)
    first_coupon = min(coupons)
    for m in range(1, horizon + 1):
        opening_par, opening_book = par, book
        interest = principal = loss = accrual = 0.0
        if m <= final:
            # Asset classes §2.2 step 2: "monthly rate of default × (book value + accrued interest)".
            loss = monthly_default * (book + accrued)
            par, book, accrued = (x * (1 - monthly_default) for x in (par, book, accrued))
            # Asset classes §2.2 step 3: "resets at the start of each coupon period".
            # The open period keeps the input coupon. See ASSUMED.md for month indexing.
            if m > first_coupon and (m - first_coupon - 1) % interval == 0:
                coupon = spot(points, m - 1, baseline) + float(h["spread"])
            # Asset classes §2.1: "par × coupon rate / 12".
            accrual = par * coupon / 12
            accrued += accrual
            # Asset classes §2.2 step 4: at-par floaters have no premium or discount.
            # Asset classes §2.2 step 5: "In a coupon month the accrued interest is paid".
            if m in coupons:
                interest, accrued = accrued, 0.0
            # Asset classes §3.3: "par outstanding divided by the number of window
            # payment dates left, that one included"; §2.2 step 7 for book value.
            if m in payments_left:
                principal = par / payments_left[m]
                par -= principal
                book -= principal
        else:
            coupon = 0.0
        # Asset classes §3.3: no CLO balloon extension, no prepayment. See ASSUMED.md.
        yield (h["asset_id"], scenario, m, shift_month(valuation_date, m).isoformat(),
               coupon, opening_par, opening_book, accrual, interest, principal, 0.0,
               0.0, loss, par, book, accrued)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", type=Path, default=STARTER, help="starter model config folder")
    parser.add_argument("--output", type=Path, default=HERE / "monthly.csv")
    parser.add_argument("--baseline", action="store_true", help="reproduce the original time interpolation")
    args = parser.parse_args()
    config = args.config
    projection = starter_settings(config)
    valuation_date = projection["valuation_date"]
    portfolio = next(p for p in projection["asset_portfolios"] if p["name"] == "p_us_preneed")
    asset_class = next(c for c in portfolio["classes"] if c["type"] == "clo")
    assumptions = load_yaml(config / portfolio["assumptions"])
    layout = load_yaml(config / asset_class["layout"])
    if assumptions["defaults"]["method"] != "par_decrement":
        raise ValueError("Only balance-decrement defaults are modeled")
    annual_default = float(load_yaml(config / asset_class["assumptions"])["defaults"]["rate"])
    mapping = {key: item["column"] for key, item in layout["fields"].items() if "column" in item}
    holdings = {
        row[mapping["asset_id"]]: {key: row[col] for key, col in mapping.items()}
        for row in read_csv(config / asset_class["file"])
    }
    scenario = 1
    scenario_path = config / projection["scenarios"]["interest"]
    scenario_spec = load_yaml(scenario_path)
    scenario_rows = [
        r for r in read_csv(scenario_path.parent / scenario_spec["file"]["path"])
        if int(r[scenario_spec["scenario"]["column"]]) == scenario
    ]
    time_col = scenario_spec["time"]["column"]
    tenor_columns = {item["tenor"]: item["column"] for item in scenario_spec["tenors"]}
    horizon = max(month_index(valuation_date, date.fromisoformat(holdings[h]["window_end_date"])) for h in HOLDINGS)
    with args.output.open("w", newline="") as f:
        writer = csv.writer(f, lineterminator="\n")
        writer.writerow(FIELDS)
        for asset_id in HOLDINGS:
            holding = holdings[asset_id]
            col = tenor_columns[holding["index"]]
            points = sorted((int(r[time_col]), float(r[col])) for r in scenario_rows)
            if not points:
                raise ValueError("Scenario 1 is missing")
            writer.writerows(rows(holding, valuation_date, scenario, points, annual_default, horizon, args.baseline))


if __name__ == "__main__":
    main()
