#!/usr/bin/env python3
"""Independent documented monthly cash-flow roll-forward for two starter mortgages."""

import argparse
import calendar
import csv
import math
from datetime import date
from pathlib import Path

import yaml
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from starter_projection import settings as starter_settings  # noqa: E402


ROOT = Path(__file__).resolve().parents[4]
CONFIG = ROOT / "examples/starter/model/config"
CASES = ("m2_0000", "m2_0005")
FIELDS = (
    "asset_id", "rating", "projection_month", "month_end", "opening_par",
    "opening_book_value", "scheduled_interest", "scheduled_principal", "balloon",
    "prepayment", "default_cost", "book_amortization", "closing_par",
    "closing_book_value",
)


def read_yaml(path):
    return yaml.safe_load(path.read_text(encoding="utf-8"))


def months_between(start, end):
    return (end.year - start.year) * 12 + end.month - start.month


def month_end(start, offset):
    year, month_idx = divmod(start.year * 12 + start.month - 1 + offset, 12)
    month = month_idx + 1
    return date(year, month, calendar.monthrange(year, month)[1])


def book_yield(book, flows):
    # Asset classes §5: "book value equals the present value of its monthly
    # accruals and its expected principal, scheduled and prepaid."
    def present_value(rate):
        return math.fsum(flow / (1 + rate) ** t for t, flow in enumerate(flows, 1))

    lo, hi = -0.05, 0.1  # Numerical bracket, not an assumed economic rate. See ASSUMED.md.
    if not present_value(lo) >= book >= present_value(hi):
        raise ValueError("Starter book yield outside the numerical bracket")
    for _ in range(64):
        mid = (lo + hi) / 2
        if present_value(mid) > book:
            lo = mid
        else:
            hi = mid
    return (lo + hi) / 2


def asset_cashflows(loan, valuation, count, default_rate, annual_cpr):
    principal, initial_book = float(loan["par"]), float(loan["book_value"])
    origination = date.fromisoformat(loan["origination_date"])
    maturity = date.fromisoformat(loan["maturity_date"])
    elapsed = months_between(origination, valuation)
    final = months_between(valuation, maturity)
    remaining = int(loan["amortization_months"]) - elapsed
    if not (
        loan["coupon_type"] == "fixed" and int(loan["payment_frequency"]) == 12
        and int(loan["io_months"]) == 0 and remaining >= final > 0 and count >= final
        and default_rate == 0 and annual_cpr == 0
    ):
        raise ValueError("Expected a fixed, monthly starter loan with no IO, defaults or CPR")

    # Asset classes §3.2: "Period rate | note rate / payments a year"; "A fixed
    # loan's payment is level from the valuation date."
    rate = float(loan["coupon_rate"]) / 12
    payment = principal * rate / -math.expm1(-remaining * math.log1p(rate)) if rate else principal / remaining
    # Asset classes §§2.1, 3.2: annual decrement converted to monthly by complement.
    default_monthly = 1 - (1 - default_rate) ** (1 / 12)
    cpr_monthly = 1 - (1 - annual_cpr) ** (1 / 12)

    events = []
    par = principal
    for t in range(1, final + 1):
        opening_par = par
        par *= 1 - default_monthly
        # Asset classes §§2.1, 3.2: "par × coupon rate / 12"; "level payment −
        # par × period rate"; at maturity "the par left: the balloon".
        interest = par * rate
        scheduled = min(par, max(0.0, payment - interest))
        residual = par - scheduled
        balloon = residual if t == final else 0.0
        # Asset classes §§2.2, 3.2: on "each payment date but the last", CPR
        # applies to "the par left after the scheduled principal".
        prepayment = residual * cpr_monthly if t < final else 0.0
        par = residual - balloon - prepayment
        events.append((opening_par, interest, scheduled, balloon, prepayment, par))

    monthly_yield = book_yield(initial_book, [i + p + b + c for _, i, p, b, c, _ in events])
    book = initial_book
    for t in range(1, count + 1):
        opening_par, interest, scheduled, balloon, prepayment, par = (
            events[t - 1] if t <= final else (0.0,) * 6
        )
        opening_book = book
        # Asset classes §§2.1–2.2: monthly default × "(book value + accrued
        # interest)"; monthly payments leave no opening accrued interest.
        default_cost = default_monthly * opening_book
        written_down_book = opening_book - default_cost
        # Asset classes §2.2: "book value × monthly book yield − interest
        # accrued"; "In the final principal month book value moves to par."
        amort = (written_down_book * monthly_yield - interest) if t != final else opening_par * (1 - default_monthly) - written_down_book
        # Asset classes §2.2: scheduled principal "Book value falls by the same amount".
        # Prepayment at par book convention is out of scope here (zero); see ASSUMED.md.
        book = 0.0 if t >= final else written_down_book + amort - scheduled - balloon - prepayment
        yield (
            loan["asset_id"], loan["rating"], t, month_end(valuation, t).isoformat(),
            opening_par, opening_book, interest, scheduled, balloon, prepayment,
            default_cost, amort, par, book,
        )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=Path(__file__).with_name("monthly.csv"))
    args = parser.parse_args()

    projection = starter_settings(CONFIG)
    if projection["time_step"] != "monthly":
        raise ValueError("Expected the starter monthly time step")
    valuation = projection["valuation_date"]
    if month_end(valuation, 0) != valuation:
        raise ValueError("Expected a month-end valuation")
    portfolio = next(row for row in projection["asset_portfolios"] if row["name"] == "p_us_wl")
    asset_class = next(row for row in portfolio["classes"] if row["type"] == "cml")
    class_assumptions = read_yaml(CONFIG / asset_class["assumptions"])
    portfolio_assumptions = read_yaml(CONFIG / portfolio["assumptions"])
    if portfolio_assumptions["defaults"]["method"] != "par_decrement" or "extension" in class_assumptions:
        raise ValueError("Expected the starter par-decrement method with no extension")
    # Asset classes §3.2: "A blank CPR is 0"; §2.3: own default rate first,
    # "else the class's net default rate". See ASSUMED.md for input scope.
    annual_cpr = class_assumptions.get("prepayment", 0)
    default_rate = class_assumptions["defaults"]["rate"]

    layout = read_yaml(CONFIG / asset_class["layout"])
    with (CONFIG / asset_class["file"]).open(newline="", encoding="utf-8") as source:
        holdings = {}
        for raw in csv.DictReader(source, delimiter=layout["file"]["delimiter"]):
            row = {key: raw[spec["column"]] for key, spec in layout["fields"].items()}
            if row["asset_id"] in CASES:
                holdings[row["asset_id"]] = row

    with args.output.open("w", newline="", encoding="utf-8") as dest:
        writer = csv.writer(dest, lineterminator="\n")
        writer.writerow(FIELDS)
        for asset_id in CASES:
            for row in asset_cashflows(holdings[asset_id], valuation, projection["horizon_years"] * 12, default_rate, annual_cpr):
                # ASSUMED.md: serialize to twelve decimal places, no in-loop rounding.
                writer.writerow([f"{value:.12f}" if isinstance(value, float) else value for value in row])


if __name__ == "__main__":
    main()
