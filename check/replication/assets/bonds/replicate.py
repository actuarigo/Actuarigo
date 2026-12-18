"""Independent monthly bond replication. Source conventions are in ASSUMED.md."""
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
FIELDS = (
    "asset_id month month_end opening_par opening_book_value opening_accrued_income "
    "coupon_rate annual_default_rate monthly_default_rate default_cost investment_expense "
    "interest_accrued amortization coupon_cash scheduled_principal_cash call_principal_cash "
    "principal_cash total_cash_flow realized_gain net_investment_income "
    "closing_par book_value accrued_income annual_book_yield"
).split()


def yload(path):
    return yaml.safe_load(path.read_text())


def to_date(value):
    return value if isinstance(value, date) else date.fromisoformat(value)


def number(row, key, fallback=0):
    value = row.get(key)
    return fallback if value in (None, "") else float(value)


def month_of(value, valuation):
    # §2.1: "The projection month that holds the date. Dates are not moved."
    day = to_date(value)
    return (day.year - valuation.year) * 12 + day.month - valuation.month


def month_end(valuation, month):
    # §2.1: "At the end of the month that holds its date."
    year, zero_month = divmod(valuation.year * 12 + valuation.month - 1 + month, 12)
    return date(year, zero_month + 1, calendar.monthrange(year, zero_month + 1)[1])


def interpolate(points, x):
    if x <= points[0][0]:
        return points[0][1]
    for (a, y), (b, z) in zip(points, points[1:]):
        if x <= b:
            return y + (z - y) * (x - a) / (b - a)
    return points[-1][1]


def tenor_months(tenor):
    return int(tenor[:-1]) * {"m": 1, "y": 12}[tenor[-1]]


def make_curve(tenors, rows, legacy_time_interpolation=False):
    tenors = list(map(tenor_months, tenors))
    times = sorted(rows)
    series = [[(m, rows[m][i]) for m in times] for i in range(len(tenors))]

    def spot(month, term):
        # §2.1: "read in a straight line between its tenors and flat beyond the shortest
        # and the longest." Across scenario months see ASSUMED.md, Curve.
        if legacy_time_interpolation:
            values = [interpolate(points, month) for points in series]
        else:
            prior = max((m for m in times if m <= month), default=times[0])
            values = rows[prior]
        return interpolate(list(zip(tenors, values)), term)
    return spot


def root(fn, lo, hi):
    # ASSUMED.md, Numeric precision.
    if not fn(lo) >= 0 >= fn(hi):
        raise ValueError("Discount root is not bracketed")
    for _ in range(80):
        mid = (lo + hi) / 2
        if fn(mid) > 0:
            lo = mid
        else:
            hi = mid
    return (lo + hi) / 2


def project(h, valuation, class_config, portfolio, spot):
    coupon_rate = number(h, "coupon_rate")
    opening_par = number(h, "par")
    par, book = opening_par, number(h, "book_value")
    maturity = month_of(h["maturity_date"], valuation)
    period = 12 // int(h["frequency"])
    floating = h["coupon_type"] == "float"
    zero = not floating and coupon_rate == 0

    # §2.1: "Counted back from the maturity date ... every 12 / payments a year months";
    # §3.1: "A fixed bond with a coupon rate of 0 is a zero coupon, paid once at maturity."
    coupon_dates = {maturity} if zero else set(range(maturity, 0, -period))
    first_coupon = min(coupon_dates)
    # §2.1: "par × coupon rate / 12 × whole months since the last coupon date".
    accrued = number(h, "accrued_interest",
                     0 if zero else par * coupon_rate / 12 * (period - first_coupon))
    entered_accrued = h.get("accrued_interest") not in (None, "")

    # §3.1: "every 12 / sinks a year months, up to the last date before maturity";
    # "Each sink is capped at the par left"; "Sinks on or before the valuation date are past".
    # §3.1: "A sink or schedule amount becomes a share of the par outstanding before it."
    sink = {}
    if h.get("sink_start_date"):
        date_month = month_of(h["sink_start_date"], valuation)
        remaining = par
        for m in range(date_month, maturity, 12 // int(h["sink_frequency"])):
            if m <= 0:
                continue
            amount = min(remaining, number(h, "sink_amount"))
            sink[m] = amount / remaining
            remaining -= amount
            if remaining <= 0:
                maturity = m
                break

    def monthly_accrual(m, p, rate, first_opening):
        # §2.1: "The rest of the first coupon accrues evenly over the months up to it";
        # "par × coupon rate / 12 each month, on the par outstanding that month."
        # ASSUMED.md, Opening accrued income under third-party overrides.
        if entered_accrued and m <= first_coupon:
            return p * (rate / int(h["frequency"]) - first_opening / opening_par) / first_coupon
        return p * rate / 12

    def schedule(start, start_par, start_accrued):
        """Fixed contractual flows by month, without exercise or default."""
        p, a = start_par, start_accrued
        for m in range(start + 1, maturity + 1):
            interest = monthly_accrual(m, p, coupon_rate, accrued)
            a += interest
            # §2.2: "In a coupon month the accrued interest is paid as the coupon";
            # "When all of par is repaid, whatever interest has accrued is paid with the last principal".
            principal = p if m == maturity else p * sink.get(m, 0)
            coupon = a if m in coupon_dates or m == maturity else 0
            p -= principal
            a -= coupon
            yield m, interest, coupon, principal

    if not floating:
        contract = list(schedule(0, par, accrued))
        # §5: "book value equals the present value of its monthly accruals and its expected
        # principal, scheduled and prepaid." ASSUMED.md, Book yield for contractual basis.
        book_yield = root(lambda y: sum((i + p) / (1 + y) ** m
                                        for m, i, _, p in contract) - book, -.04, .10)
    else:
        book_yield = None

    call_prices = sorted((month_of(d, valuation), price)
                         for d, price in h.get("call_prices", {}).items())
    if call_prices and floating:
        raise ValueError("The written call case is a fixed bond")

    def market_dirty(flow, m, spread):
        # §2.1: "(1 + spot rate for that term + spread)^(−months / 12)".
        return sum((coupon + principal) * (1 + spot(m, k - m) + spread) ** (-(k - m) / 12)
                   for k, _, coupon, principal in flow)

    if call_prices:
        # §5: "constant annual spread ... expected flows are worth its market value plus accrued
        # interest at the valuation date"; "Market value takes no account of defaults".
        margin = root(lambda s: market_dirty(contract, 0, s)
                      - number(h, "market_value") - accrued, -.5, 2)

    if portfolio["defaults"]["method"] != "par_decrement":
        raise ValueError("This replication covers balance write-down only")
    # §2.3: "the holding's own default rate if given, else the class's net default rate".
    annual_default = number(h, "default_rate", class_config["defaults"]["rate"])
    # §2.1: "1 − (1 − annual default rate)^(1/12)".
    d = 1 - (1 - annual_default) ** (1 / 12)
    first_opening = accrued
    for m in range(1, maturity + 1):
        opening_book, opening_ai, prior_par = book, accrued, par
        # §2.2 steps 1–2: "annual investment expense rate / 12 × book value";
        # "monthly rate of default × (book value + accrued interest)";
        # "par, book value and accrued interest are each multiplied by 1 − monthly rate".
        expense = class_config["investment_expense"] / 12 * book
        default_cost = d * (book + accrued)
        book, accrued, par = (v * (1 - d) for v in (book, accrued, par))
        # §2.2: "A floating coupon resets at the start of each coupon period ... rate at
        # the index tenor plus the spread"; "The coupon period in progress ... keeps
        # the coupon rate entered." ASSUMED.md, Floating reset.
        if floating and m > 1 and m - 1 in coupon_dates:
            coupon_rate = spot(m - 1, tenor_months(h["index"])) + number(h, "spread")
            coupon_rate = min(number(h, "coupon_cap", float("inf")),
                              max(number(h, "coupon_floor", -float("inf")), coupon_rate))
        interest = monthly_accrual(m, par, coupon_rate, first_opening)
        accrued += interest
        # §2.2: "book value × monthly book yield − interest accrued"; floating discount or
        # premium "in a straight line to maturity"; "In the final principal month book value
        # moves to par." ASSUMED.md, Straight line.
        if m == maturity:
            amortization = par - book
        elif floating:
            amortization = (par - book) / (maturity - m + 1)
        else:
            amortization = book * book_yield - interest
        book += amortization
        # §2.2: coupon and scheduled principal rules as in schedule().
        principal = par if m == maturity else par * sink.get(m, 0)
        coupon = accrued if m in coupon_dates or m == maturity else 0
        accrued -= coupon
        par -= principal
        book -= principal

        call_principal = gain = 0
        active_prices = [price for start, price in call_prices if start <= m]
        if active_prices and m in coupon_dates and m < maturity:
            # §3.1: "clean value > call price × par × (1 + call threshold)";
            # "the call comes after the month's sink"; pays "par × call price" and
            # "realizes par × call price − book value as a gain".
            strike = active_prices[-1] * par
            clean = market_dirty(schedule(m, par, accrued), m, margin) - accrued
            if clean > strike * (1 + number(h, "call_threshold", .01)):
                call_principal, gain = strike, strike - book
                coupon += accrued
                accrued = par = book = 0

        # §2.2: "interest accrued + amortization ... − investment expenses − default losses".
        nii = interest + amortization - expense - default_cost
        # §5 annualizes: "(1 + monthly book yield)^12 − 1".
        annual_yield = "" if floating else (1 + book_yield) ** 12 - 1
        # ASSUMED.md, Output convention. Asset cash receipts, not noncash write-downs.
        values = (h["asset_id"], m, month_end(valuation, m), prior_par, opening_book,
                  opening_ai, coupon_rate, annual_default, d, default_cost, expense,
                  interest, amortization, coupon, principal, call_principal,
                  principal + call_principal, coupon + principal + call_principal, gain,
                  nii, par, book, accrued, annual_yield)
        yield dict(zip(FIELDS, values))
        if par == 0:
            break


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=HERE / "monthly.csv")
    parser.add_argument("--with-floater", action="store_true",
                        help="append the optional starter floater f3_0000 to the CSV")
    parser.add_argument("--legacy-time-interpolation", action="store_true",
                        help="reproduce the original intermonth linear curve assumption")
    args = parser.parse_args()

    projection = starter_settings(STARTER)
    portfolio = next(p for p in projection["asset_portfolios"] if p["name"] == "p_us_fda")
    class_config = next(c for c in portfolio["classes"] if c["type"] == "bonds")
    with (STARTER / class_config["file"]).open(newline="") as f:
        holdings = {h["asset_id"]: h for h in csv.DictReader(f)}
    assumptions = yload(STARTER / class_config["assumptions"])
    portfolio_assumptions = yload(STARTER / portfolio["assumptions"])

    scenario_path = STARTER / projection["scenarios"]["interest"]
    scenario = yload(scenario_path)
    tenors = [x["tenor"] for x in scenario["tenors"]]
    with (scenario_path.parent / scenario["file"]["path"]).open(newline="") as f:
        rows = {int(r["time"]): [float(r[c["column"]]) for c in scenario["tenors"]]
                for r in csv.DictReader(f) if r["scenario"] == str(projection["scenarios"]["run"])}
    spot = make_curve(tenors, rows, args.legacy_time_interpolation)

    fixture = yload(HERE / "call_case.yaml")
    written_spot = make_curve(fixture["curve"]["tenors"], fixture["curve"]["rows"],
                              args.legacy_time_interpolation)

    with args.output.open("w", newline="") as f:
        writer = csv.DictWriter(f, FIELDS, lineterminator="\n")
        writer.writeheader()
        for holding_id in ("b3_0000", "s3_0005"):
            writer.writerows(project(holdings[holding_id], projection["valuation_date"],
                                     assumptions, portfolio_assumptions, spot))
        writer.writerows(project(fixture["holding"], fixture["valuation_date"], fixture["class"],
                                 fixture["portfolio"], written_spot))
        if args.with_floater:
            writer.writerows(project(holdings["f3_0000"], projection["valuation_date"],
                                     assumptions, portfolio_assumptions, spot))


if __name__ == "__main__":
    main()
