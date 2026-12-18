#!/usr/bin/env python3
"""Independent docs-only replication for the two local fixtures."""
import argparse
import calendar
import csv
from datetime import date
from pathlib import Path

import yaml

HERE = Path(__file__).resolve().parent
STARTER = HERE.parents[3] / "examples/starter/model/config/scenarios"
VALUATION = date(2025, 12, 31)
HORIZON = 12
MONEY_FIELDS = (
    "opening_par opening_book_value opening_accrued_interest scheduled_interest interest_accrued "
    "scheduled_principal balloon_principal prepayment recovery default_par default_cost "
    "principal_cash net_cash book_amortization net_investment_income closing_par "
    "closing_book_value closing_accrued_interest closing_market_value "
    "vendor_interest vendor_scheduled_principal vendor_prepayment vendor_default_loss vendor_recovery "
    "vendor_par vendor_book_value vendor_market_value par_minus_vendor book_minus_vendor market_minus_vendor"
).split()
FIELDS = ["asset_id", "asset_class", "statement_schedule", "sector", "scenario",
          "month", "date", "monthly_book_yield", "annual_book_yield", "market_spread",
          "vendor_row_count"] + MONEY_FIELDS


def csv_rows(path):
    with path.open(newline="") as stream:
        return list(csv.DictReader(stream))


def yaml_file(path):
    return yaml.safe_load(path.read_text())


def amount(row, name):
    return float(row[name] or 0)


def months_since_valuation(value):
    return (value.year - VALUATION.year) * 12 + value.month - VALUATION.month


def month_end(offset):
    year, month0 = divmod(VALUATION.year * 12 + VALUATION.month - 1 + offset, 12)
    month = month0 + 1
    return date(year, month, calendar.monthrange(year, month)[1])


def interpolate(points, x):
    if x <= points[0][0]:
        return points[0][1]
    for (a, v), (b, w) in zip(points, points[1:]):
        if x <= b:
            return v + (w-v) * (x-a) / (b-a)
    return points[-1][1]


def starter_spot(linear_time=False):
    spec = yaml_file(STARTER / "interest_scenarios.yaml")
    rows = csv_rows(STARTER / spec["file"]["path"])
    tenor_map = [(int(item["tenor"][:-1]) * (12 if item["tenor"].endswith("y") else 1),
                  item["column"]) for item in spec["tenors"]]
    scenario = [(int(row[spec["time"]["column"]]),
                 [(tenor, float(row[column])) for tenor, column in tenor_map])
                for row in rows if row[spec["scenario"]["column"]] == "1"]

    def spot(month, term):
        # Asset classes §2.1: rates read "in a straight line between its tenors
        # and flat beyond". For interpolation along scenario time, see ASSUMED.md.
        if linear_time:
            return interpolate([(t, interpolate(curve, term)) for t, curve in scenario], month)
        _, curve = next((t, c) for t, c in reversed(scenario) if t <= month)
        return interpolate(curve, term)

    return spot


def solve(target, pv, bounds):
    low, high = bounds
    if not pv(low) >= target >= pv(high):
        raise ValueError("fixture price outside documented rate bracket")
    for _ in range(80):
        mid = (low + high) / 2
        if pv(mid) > target:
            low = mid
        else:
            high = mid
    return (low + high) / 2


def book_yield(value, flows):
    # Asset classes §§4–5: solve PV of monthly accruals and principal (plus
    # vendor default loss and recovery for the external holding).
    return solve(value, lambda rate: sum(cf / (1 + rate)**t
                                         for t, cf in enumerate(flows, 1)), (-0.04, 0.10))


def market_pv(spot, flows, month, spread):
    # Asset classes §2.1: "(1 + spot rate for that term + spread)^(−months / 12)".
    return sum(cf * (1 + spot(month, t-month) + spread)**(-(t-month)/12)
               for t, cf in enumerate(flows, 1) if t > month)


def market_spread(spot, flows, clean, accrued):
    # Asset classes §5: match valuation-date price plus accrued interest.
    return solve(clean + accrued, lambda s: market_pv(spot, flows, 0, s), (-0.50, 2.00))


def starts(row, cls, month, by, spread, par, bv, ai):
    return dict(asset_id=row["asset_id"], asset_class=cls, scenario=1, month=month,
                date=month_end(month), monthly_book_yield=by, annual_book_yield=(1 + by)**12-1,
                market_spread=spread, opening_par=par, opening_book_value=bv,
                opening_accrued_interest=ai)


def mortgage_schedule(row, cpr, fixed_dollars=False, split_maturity=False):
    """Expected no-default cash schedule, used also for book yield and spread."""
    par = amount(row, "par")
    rate = amount(row, "coupon_rate") / 12
    age = -months_since_valuation(date.fromisoformat(row["origination_date"]))
    maturity = months_since_valuation(date.fromisoformat(row["maturity_date"]))
    # Asset classes §3.2: "par × period rate / (1 − (1 + period rate)^(−amortizing payments left))".
    remaining = int(row["amortization_months"]) - age
    payment = par * rate / (1 - (1 + rate)**-remaining)
    for month in range(1, maturity + 1):
        interest = par * rate
        if not fixed_dollars:
            payment = par * rate / (1 - (1 + rate)**-(remaining - month + 1))
        principal = 0.0 if month == maturity and not split_maturity else min(par, payment - interest)
        par -= principal
        # Asset classes §3.2: CPR applies to "par left after the scheduled principal".
        balloon = par if month == maturity else 0.0
        prepayment = 0.0 if month == maturity else par * (1 - (1 - cpr)**(1/12))
        par -= balloon + prepayment
        yield interest, principal, prepayment, balloon, par


def mortgage(spot, original=False, fixed_dollars=False, split_maturity=False):
    row, = csv_rows(HERE / "mortgage.csv")
    assumptions = yaml_file(HERE / "mortgage_assumptions.yaml")
    portfolio = yaml_file(HERE / "portfolio_assumptions.yaml")
    assert portfolio["defaults"]["method"] == "par_decrement"
    assert row["payment_frequency"] == "12" and row["io_months"] == "0"
    cpr = assumptions["prepayment"]["cpr"]
    schedule = list(mortgage_schedule(row, cpr, fixed_dollars or original, split_maturity or original))
    expected_flows = [i + p + pp + bal for i, p, pp, bal, _ in schedule]
    par = amount(row, "par")
    bv = amount(row, "book_value")
    ai = amount(row, "accrued_interest")
    by = book_yield(bv, expected_flows)
    spread = market_spread(spot, expected_flows, amount(row, "market_value"), ai)
    # Asset classes §§2.1–2.3: apply monthly default before accrual, with
    # par, book value and accrued interest all multiplied by survival.
    dm = 1 - (1 - assumptions["defaults"]["rate"])**(1/12)
    for month, (i, p, pp, bal, _) in enumerate(schedule, 1):
        out = starts(row, "mortgage", month, by, spread, par, bv, ai)
        out.update(statement_schedule=row["statement_schedule"], sector=row["sector"])
        expense = bv * assumptions["investment_expense"] / 12
        default_par = par * dm
        default_cost = (bv + ai) * dm
        par -= default_par
        bv *= 1 - dm
        ai *= 1 - dm
        # Scaling of the fixed loan payment after default/prepayment: see ASSUMED.md.
        survival = (1 - dm)**month
        i, p, pp, bal = (v * survival for v in (i, p, pp, bal))
        interest_cash = i + ai
        ai = 0.0
        # Asset classes §2.2: "book value × monthly book yield − interest accrued";
        # in final principal month, book value moves to par before principal.
        amort = par - bv if month == len(schedule) else bv * by - i
        principal_cash = p + pp + bal
        par -= principal_cash
        bv += amort - principal_cash
        mv = survival * market_pv(spot, expected_flows, month, spread)
        out.update(scheduled_interest=interest_cash, interest_accrued=i, scheduled_principal=p,
                   balloon_principal=bal, prepayment=pp, recovery=0, default_par=default_par,
                   default_cost=default_cost, principal_cash=principal_cash,
                   net_cash=interest_cash + principal_cash - expense,
                   book_amortization=amort, net_investment_income=i + amort - expense - default_cost,
                   closing_par=par, closing_book_value=bv, closing_accrued_interest=ai,
                   closing_market_value=mv)
        yield out


def external(spot):
    row, = csv_rows(HERE / "external.csv")
    assert row["apply_defaults"] == ""
    par, bv, ai = (amount(row, key) for key in ("par", "book_value", "accrued_interest"))
    flow_fields = ("interest", "scheduled_principal", "prepayment", "default_loss", "recovery")
    balance_fields = ("par", "book_value", "market_value")
    rows = csv_rows(HERE / "vendor.csv")
    path = [{} for _ in range(HORIZON + 1)]
    counts = [0] * len(path)
    # Asset classes §4: duplicates add and months with no row contribute zero.
    for vendor in rows:
        assert vendor["asset_id"] == row["asset_id"] and vendor["scenario"] == "1"
        month = int(vendor["month"])
        counts[month] += 1
        for key in flow_fields + balance_fields:
            if vendor[key] != "":
                path[month][key] = path[month].get(key, 0.0) + amount(vendor, key)
    interest = [x.get("interest", 0) for x in path]
    reductions = [sum(x.get(key, 0) for key in flow_fields if key != "interest") for x in path]
    assert sum(reductions) == par  # exactly; §4 permits up to 0.01% mismatch
    accrual = [0.0] * len(path)
    previous, opening_ai = 0, ai
    for month, cash in enumerate(interest[1:], 1):
        if cash:
            # Asset classes §4: "spread evenly over the months since the payment
            # before; the first since the valuation date, less the opening accrued interest".
            accrual[previous+1:month+1] = [(cash - opening_ai)/(month - previous)] * (month - previous)
            previous, opening_ai = month, 0
    by = book_yield(bv, [a + p for a, p in zip(accrual[1:], reductions[1:])])
    # Market values take vendor actual cash, not the no-cash write-off (see ASSUMED.md).
    expected_flows = [i + p - x.get("default_loss", 0)
                      for i, p, x in zip(interest[1:], reductions[1:], path[1:])]
    spread = market_spread(spot, expected_flows, amount(row, "market_value"), ai)
    for month in range(1, HORIZON + 1):
        out = starts(row, "external", month, by, spread, par, bv, ai)
        values = path[month]
        sched, prepay, loss, recovery = (values.get(key, 0) for key in flow_fields[1:])
        icf, ia = interest[month], accrual[month]
        # Asset classes §4: BV "falls by principal, recovery and default loss,
        # and reaches the remaining principal at the last flow".
        amort = reductions[month] - bv if month == HORIZON else bv * by - ia
        par -= reductions[month]
        bv += amort - reductions[month]
        ai += ia - icf
        mv = market_pv(spot, expected_flows, month, spread) - ai
        cash_principal = sched + prepay + recovery
        out.update(vendor_row_count=counts[month], scheduled_interest=icf, interest_accrued=ia,
                   scheduled_principal=sched, balloon_principal=0, prepayment=prepay, recovery=recovery,
                   default_par=loss, default_cost=loss, principal_cash=cash_principal,
                   net_cash=icf + cash_principal, book_amortization=amort,
                   net_investment_income=ia + amort - loss, closing_par=par,
                   closing_book_value=bv, closing_accrued_interest=ai, closing_market_value=mv)
        for key in flow_fields + balance_fields:
            if key in values or key in flow_fields:
                out[f"vendor_{key}"] = values.get(key, 0.0)
        for key, derived, diff in (("par", par, "par"), ("book_value", bv, "book"), ("market_value", mv, "market")):
            if key in values:
                out[f"{diff}_minus_vendor"] = derived - values[key]
        yield out


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=HERE / "monthly.csv")
    parser.add_argument("--original", action="store_true", help="Reproduce the docs-only assumptions.")
    parser.add_argument("--linear-time", action="store_true", help="Isolate interpolation across scenario months.")
    parser.add_argument("--fixed-dollars", action="store_true", help="Isolate a fixed mortgage payment before defaults.")
    parser.add_argument("--split-maturity", action="store_true", help="Isolate the original scheduled/balloon split.")
    args = parser.parse_args()
    spot = starter_spot(args.original or args.linear_time)
    rows = list(mortgage(spot, args.original, args.fixed_dollars, args.split_maturity)) + list(external(spot))
    with args.output.open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=FIELDS, lineterminator="\n")
        writer.writeheader()
        for row in rows:
            formatted = {k: (f"{(0.0 if abs(v) < 5e-13 else v):.12f}"
                             if isinstance(v, float) else v) for k, v in row.items()}
            writer.writerow(formatted)


if __name__ == "__main__":
    main()
