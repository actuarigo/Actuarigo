"""Check cash and position conservation and scenario coverage in the CSV."""
import csv
import json
from math import isclose
from pathlib import Path
import sys


def near(left, right):
    assert isclose(left, right, rel_tol=1e-11, abs_tol=1e-10), (left, right)


with Path(sys.argv[1]).open() as f:
    rows = list(csv.DictReader(f))
assert len(rows) == 24
previous_cash, previous_par, month2 = {}, {}, {}
for row in rows:
    strategy, month = row["strategy"], int(row["month"])
    n = lambda field: float(row[field])
    pos, sales, buys, skipped = (
        json.loads(row[k]) for k in ("positions_json", "sales_json", "purchases_json", "skipped_orders_json")
    )
    near(n("opening_cash"), previous_cash.get(strategy, 100))
    near(n("pretrade_cash"), n("opening_cash") + n("cash_interest") - n("borrowing_cost")
         + n("coupon_received") + n("principal_received") + n("net_liability_cash_flow"))
    near(n("ending_cash"), n("pretrade_cash") + n("sale_proceeds") - n("purchase_cash_spent"))
    near(n("ending_borrowing"), max(-n("ending_cash"), 0))
    near(n("sale_proceeds"), sum(s["proceeds"] for s in sales.values()))
    near(n("realized_gain"), sum(s["realized_gain"] for s in sales.values()))
    near(n("purchase_cash_spent"), sum(b["cash_spent"] for b in buys.values()))
    for total, key in (("ending_par", "par"), ("ending_book_value", "book_value"),
                       ("ending_accrued", "accrued"), ("ending_market_value", "market_value")):
        near(n(total), sum(p[key] for p in pos.values()))
    near(n("ending_par"), previous_par.get(strategy, 9900) - n("principal_received")
         - n("sale_par") + n("purchase_par"))
    if month == 1:
        assert len(pos) == 5 and len(skipped) == 3 and not buys
        assert all(0 < v < 1e-6 for v in skipped.values())
    if month == 2:
        assert sorted(buys) == ["long@02", "middle@02", "short@02"]
        for template, weight in (("short", .3), ("middle", .4), ("long", .3)):
            near(buys[f"{template}@02"]["par"], weight * n("purchase_par"))
        month2[strategy] = buys["short@02"]["coupon"]
    if month in (3, 4):
        assert sales and not buys
        near(n("ending_cash"), n("cash_floor"))
        ratios = [s["par"] / (s["par"] + pos[key]["par"]) for key, s in sales.items()]
        assert all(isclose(r, ratios[0]) for r in ratios)
    if month == 8:
        assert sales and not pos and n("ending_borrowing") > 0
    if month == 9:
        assert n("ending_borrowing") > 0 and n("borrowing_cost") > 0
    if month == 10:
        assert n("borrowing_cost") > 0 and buys and n("ending_borrowing") == 0
    previous_cash[strategy] = n("ending_cash")
    previous_par[strategy] = n("ending_par")
assert month2["bbb_rated_bonds"] > month2["a_rated_bonds"]
print("Verified 24 strategy-months and documented branches.")
