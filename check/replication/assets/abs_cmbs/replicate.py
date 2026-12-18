#!/usr/bin/env python3
"""Standalone documentation-based ABS and CMBS holding projections."""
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
ROOT = HERE.parents[3]
CONFIG = ROOT / "examples/starter/model/config"


def read_csv(path):
    with path.open(newline="") as stream:
        return list(csv.DictReader(stream))


def read_yaml(path):
    with path.open() as stream:
        return yaml.safe_load(stream)


def shift(anchor, offset):
    # Asset classes §2.1: "keeping the day of the month or the month's last day".
    year, month0 = divmod(anchor.year * 12 + anchor.month - 1 + offset, 12)
    month = month0 + 1
    return date(year, month, min(anchor.day, calendar.monthrange(year, month)[1]))


def distance(begin, end):
    return (end.year - begin.year) * 12 + end.month - begin.month


def yield_to_book(flows, book, coupon_monthly, par):
    # Asset classes §5: "book value equals the present value of its monthly
    # accruals and its expected principal, scheduled and prepaid".
    # Contractual schedule and numerical bounds: ASSUMED.md.
    if book == par:
        return coupon_monthly
    low, high = -0.25, 0.25

    def pv(rate):
        return sum(flow / (1 + rate) ** month for month, flow in enumerate(flows, 1))

    if not pv(low) >= book >= pv(high):
        raise ValueError("monthly book yield outside independent solver bracket")
    for _ in range(100):
        middle = (low + high) / 2
        if pv(middle) > book:
            low = middle
        else:
            high = middle
    return (low + high) / 2


def project(holding, valuation, class_default, baseline=False):
    asset_id = holding["asset_id"]
    structure = holding.get("structure", "abs")
    assert holding["coupon_type"] in {"fixed", "wac"}
    par = float(holding["par"])
    book = float(holding["book_value"])
    coupon = float(holding["coupon_rate"]) / 12
    period = 12 // int(holding["frequency"])
    start = date.fromisoformat(holding["window_start_date"])
    end = date.fromisoformat(holding["window_end_date"])
    end_month = distance(valuation, end)
    payments = [shift(end, offset) for offset in range(0, -end_month - period, -period)]
    dated_coupon_months = [(distance(valuation, payment), payment) for payment in payments]
    previous_coupon = max(month for month, _ in dated_coupon_months if month <= 0)
    coupons = {month for month, _ in dated_coupon_months if month > 0}
    # Asset classes §3.3: "on or after the window start date and after the valuation date".
    window = {month for month, payment in dated_coupon_months if payment >= start and payment > valuation}
    remaining = len(window)
    bullet = remaining == 1
    # Asset classes §2.1: blank opening accrued interest uses whole months since last coupon date.
    accrued = par * coupon * -previous_coupon

    contractual = []
    full_par = par
    full_principal = par / remaining
    for month in range(1, end_month + 1):
        principal = full_principal if month in window else 0.0
        contractual.append(full_par * coupon + principal)
        full_par -= principal
    monthly_yield = yield_to_book(contractual, book, coupon, par)
    annual_default = float(holding.get("annual_default_rate", class_default))
    # Asset classes §2.1: "1 − (1 − annual default rate)^(1/12)".
    default = 1 - (1 - annual_default) ** (1 / 12)
    for month in range(1, end_month + 1):
        beginning_par, beginning_book, beginning_accrued = par, book, accrued
        # Asset classes §2.2 steps 2–3: decrement balances before monthly interest.
        default_cost = default * (book + accrued)
        par *= 1 - default
        book *= 1 - default
        accrued *= 1 - default
        interest = par * coupon
        accrued += interest
        # Asset classes §2.2 step 4: book yield, with book to par at the last payment.
        amortization = (par - book) if month == end_month else (book * monthly_yield - interest)
        book += amortization
        interest_paid = accrued if month in coupons else 0.0
        accrued -= interest_paid
        # Asset classes §3.3: "par outstanding divided by the number of window payment dates left".
        principal = 0.0
        if month in window:
            principal = par / remaining
            remaining -= 1
            par -= principal
            book -= principal
            if month == end_month:
                # Exact settlement, avoiding residuals from floating-point subtraction.
                par, book = 0.0, 0.0
        # Asset classes §3.3: "A tranche takes no call prices and no prepayment rate".
        # The original baseline reports single-date bullets separately.
        # On the engine reporting basis, all this principal is scheduled.
        balloon = principal if baseline and bullet else 0.0
        schedule = principal - balloon
        as_of = shift(valuation, month)
        as_of = as_of.replace(day=calendar.monthrange(as_of.year, as_of.month)[1])
        yield dict(
            asset_id=asset_id, structure=structure, month=month, month_end=as_of.isoformat(),
            par_beg=beginning_par, book_beg=beginning_book, accrued_beg=beginning_accrued,
            annual_default_rate=annual_default, monthly_book_yield=monthly_yield,
            interest_accrued=interest, interest_paid=interest_paid,
            scheduled_principal=schedule, balloon=balloon, prepayment=0.0,
            total_principal=principal, default_cost=default_cost, amortization=amortization,
            par_end=par, book_end=book, accrued_end=accrued,
        )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, default=HERE / "monthly.csv")
    parser.add_argument("--baseline", action="store_true",
                        help="reproduce the original separate bullet reporting")
    args = parser.parse_args()
    valuation = starter_settings(CONFIG)["valuation_date"]
    default = read_yaml(CONFIG / "assets/structured_assumptions.yaml")["defaults"]["rate"]
    method = read_yaml(CONFIG / "assets/portfolio_assumptions.yaml")["defaults"]["method"]
    if method != "par_decrement":
        raise ValueError(f"unsupported portfolio default method: {method}")
    starter = read_csv(CONFIG / "assets/abs_us_fda.csv")
    holdings = [row for row in starter if row["asset_id"] in {"a3_0000", "a3_0001"}]
    assert len(holdings) == 2
    for name in ("cmbs_window", "cmbs_balloon"):
        fixture, = read_csv(HERE / f"{name}.csv")
        holdings.append(fixture)
    rows = [row for holding in holdings for row in project(holding, valuation, default, args.baseline)]
    with args.out.open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=list(rows[0]), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)


if __name__ == "__main__":
    main()
