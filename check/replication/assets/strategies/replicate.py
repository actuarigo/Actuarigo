"""Independent starter-strategy replication. Run from any directory."""
import argparse
import csv
from dataclasses import asdict, dataclass
from datetime import date
import json
from pathlib import Path

import yaml


HERE = Path(__file__).resolve().parent
CONFIG = HERE.parents[3] / "examples/starter/model/config"
# Section references below point to docs/actuarial/asset_classes.md.


def load(path):
    return yaml.safe_load(path.read_text())


@dataclass
class Bond:
    id: str
    par: float
    accrued: float
    coupon: float
    frequency: int
    maturity: int
    spread: float
    rating: str | None = None


def rate(annual):
    # Asset classes §2.1: monthly cash rate = (1 + annual rate)^(1/12) - 1.
    return (1 + annual) ** (1 / 12) - 1


def pv(months, annual):
    # Asset classes §2.1: discount at annual effective spot plus spread.
    return (1 + annual) ** (-months / 12)


def par_coupon(months, frequency, annual):
    # §6: fixed coupon is set so the bond is worth par; §2.1: coupon dates
    # are counted back from maturity. Solve 1 = c/frequency * sum(PV) + PV(T).
    dates = range(months, 0, -(12 // frequency))
    return frequency * (1 - pv(months, annual)) / sum(pv(t, annual) for t in dates)


def table_spread(table, rating, months):
    # §6: straight-line interpolation by rating and term; endpoints per A4.
    points = table[rating]
    years = months / 12
    if years <= points[0][0]:
        return points[0][1]
    for (a, s), (b, t) in zip(points, points[1:]):
        if years <= b:
            return s + (t - s) * (years - a) / (b - a)
    return points[-1][1]


def mark(bond, month, spot, table):
    # §5: discount remaining contractual flows and subtract accrued;
    # §6: table spread at remaining term. A3: clean mark at par on purchase.
    remaining = bond.maturity - month
    spread = (table_spread(table, bond.rating, remaining)
              if bond.rating else bond.spread)
    y = spot + spread
    # §2.1–2.2: coupons pay accrued, including already-earned accrued in
    # the next coupon. Later coupons all accrue for a full period.
    discount = pv(remaining, y)
    dates = sorted(range(remaining, 0, -(12 // bond.frequency)))
    result = bond.par * discount
    for i, time in enumerate(dates):
        coupon = (bond.accrued + bond.par * bond.coupon / 12 * time
                  if i == 0 else bond.par * bond.coupon / bond.frequency)
        result += coupon * pv(time, y)
    return result - bond.accrued


def opening_bonds(fixture):
    rows = []
    for h in fixture["holdings"]:
        months, frequency = h["maturity_month"], h["frequency"]
        # A2: initial bullets are at par and on coupon dates at valuation.
        coupon = par_coupon(months, frequency, fixture["annual_spot_by_month"][0] + h["spread"])
        rows.append(Bond(h["id"], h["par"], 0., coupon, frequency, months, h["spread"]))
    return rows


def run(name, strategy_path, fixture, liabilities):
    strategy = load(strategy_path)
    assert strategy["kind"] == "invest_new_money" and strategy["shortfall"] == "sell_pro_rata"
    assert set(strategy["cash"]) == {"rate", "minimum_pct"}
    weights = strategy["weights"]
    assert abs(sum(weights.values()) - 1) < 1e-12
    table = {}
    with (strategy_path.parent / strategy["spreads"]["table"]).open() as f:
        for row in csv.DictReader(f):
            table.setdefault(row["rating"], []).append((float(row["years_to_maturity"]), float(row["value"])))
    table = {rating: sorted(points) for rating, points in table.items()}
    cash = fixture["opening_cash"]
    bonds = opening_bonds(fixture)
    spots = fixture["annual_spot_by_month"]
    assert len(spots) == len(liabilities) + 1
    valuation = date.fromisoformat(fixture["valuation_date"])
    cash_annual = strategy["cash"]["rate"]
    # §2.2: a blank borrowing rate defaults to cash rate plus 0.02.
    borrow_annual = cash_annual + .02
    for month, liability in enumerate(liabilities, 1):
        opening_cash = cash
        # §2.1–2.2: interest on opening cash; borrow cost on negative cash.
        cash_interest = max(cash, 0) * rate(cash_annual)
        borrow_cost = max(-cash, 0) * rate(borrow_annual)
        coupon_flow = principal_flow = 0.
        marks = {}
        for b in bonds[:]:
            # §2.1–2.2: monthly accrual on outstanding par, then coupon and
            # principal before the mark and trades. A2: book value equals par.
            b.accrued += b.par * b.coupon / 12
            if (b.maturity - month) % (12 // b.frequency) == 0:
                coupon_flow += b.accrued
                b.accrued = 0.
            if b.maturity == month:
                principal_flow += b.par
                bonds.remove(b)
            else:
                marks[b.id] = mark(b, month, spots[month], table)
        # §2.1: liability cash flow reaches cash before trades. Signs per A1.
        cash += cash_interest - borrow_cost + coupon_flow + principal_flow + liability
        pretrade_cash = cash
        # §6: minimum pct times pretrade book + accrued + cash, floored
        # at minimum cash amount. A3: unset minimum is zero and no cap applies.
        total = cash + sum(b.par + b.accrued for b in bonds)
        floor = max(0., strategy["cash"]["minimum_pct"] * total)
        sales, buys, skipped = {}, {}, {}
        # §6: sell same fraction of each holding; net receipts are market
        # plus accrued less per-par transaction costs. A3: zero transaction cost.
        if cash < floor and bonds:
            proceeds = sum(marks[b.id] + b.accrued for b in bonds)
            frac = min(1., (floor - cash) / proceeds)
            for b in bonds[:]:
                sale_par = frac * b.par
                # §6: trades strictly below minimum par are skipped; A5.
                if sale_par < strategy["min_trade"]:
                    skipped[b.id] = sale_par
                    continue
                received = frac * (marks[b.id] + b.accrued)
                realized = frac * (marks[b.id] - b.par)
                sales[b.id] = {"par": sale_par, "proceeds": received, "realized_gain": realized}
                cash += received
                b.par *= 1 - frac
                b.accrued *= 1 - frac
                marks[b.id] *= 1 - frac
                if frac == 1.:
                    bonds.remove(b)
        # §6: split cash above floor using fixed shares. Bonds bought at
        # par; cost is par × (1 + trading cost rate). A3: rate is zero.
        spare = max(cash - floor, 0.)
        for t in strategy["templates"]:
            key = f"{t['name']}@{month:02}"
            par = spare * weights[t["name"]]
            # A5: ignore negligible roundoff after an exactly funded sale.
            if 1e-12 < par < strategy["min_trade"]:
                skipped[key] = par
            if par < strategy["min_trade"]:
                continue
            term = t["term_years"] * 12
            spread = table_spread(table, t["rating"], term)
            coupon = par_coupon(term, t["frequency"], spots[month] + spread)
            bonds.append(Bond(key, par, 0., coupon, t["frequency"], month + term, spread, t["rating"]))
            marks[key] = par
            buys[key] = {"par": par, "cash_spent": par, "coupon": coupon, "spread": spread}
            cash -= par
        # §6: unmet cash shortage after selling all becomes borrowing.
        borrowing = max(-cash, 0.)
        # §2.1: projection month 1 is the calendar month after valuation.
        month_index = valuation.month - 1 + month
        yield dict(strategy=name, month=month,
                   year_month=f"{valuation.year + month_index // 12:04}-{month_index % 12 + 1:02}",
                   scenario_spot=spots[month], opening_cash=opening_cash, cash_interest=cash_interest,
                   borrowing_cost=borrow_cost, coupon_received=coupon_flow, principal_received=principal_flow,
                   net_liability_cash_flow=liability, pretrade_cash=pretrade_cash,
                   pretrade_total_assets=total, cash_floor=floor,
                   sale_par=sum(v["par"] for v in sales.values()),
                   sale_proceeds=sum(v["proceeds"] for v in sales.values()),
                   realized_gain=sum(v["realized_gain"] for v in sales.values()),
                   purchase_par=sum(v["par"] for v in buys.values()),
                   purchase_cash_spent=sum(v["cash_spent"] for v in buys.values()),
                   ending_cash=cash, ending_borrowing=borrowing,
                   ending_par=sum(b.par for b in bonds),
                   ending_book_value=sum(b.par for b in bonds),
                   ending_accrued=sum(b.accrued for b in bonds),
                   ending_market_value=sum(marks[b.id] for b in bonds),
                   sales_json=json.dumps(sales, sort_keys=True, separators=(",", ":")),
                   purchases_json=json.dumps(buys, sort_keys=True, separators=(",", ":")),
                   skipped_orders_json=json.dumps(skipped, sort_keys=True, separators=(",", ":")),
                   positions_json=json.dumps({b.id: dict(asdict(b), book_value=b.par, market_value=marks[b.id])
                                              for b in bonds}, sort_keys=True, separators=(",", ":")))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=HERE / "monthly.csv")
    args = parser.parse_args()
    fixture = load(HERE / "scenario.yaml")
    with (HERE / "liabilities.csv").open() as f:
        liabilities = []
        for row in csv.DictReader(f):
            assert int(row["month"]) == len(liabilities) + 1
            liabilities.append(float(row["net_liability_cash_flow"]))
    # A2: only the starter zero-default, zero-expense bond basis is modeled.
    bond_assumptions = load(CONFIG / "assets/bond_assumptions.yaml")
    assert bond_assumptions["investment_expense"] == bond_assumptions["defaults"]["rate"] == 0
    blocks = load(CONFIG / "blocks.yaml")["blocks"]
    names = sorted({block["strategy"] for block in blocks})
    rows = [row for name in names
            for row in run(name, CONFIG / "strategies" / f"{name}.yaml", fixture, liabilities)]
    with args.output.open("w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=rows[0])
        writer.writeheader()
        writer.writerows(rows)


if __name__ == "__main__":
    main()
