"""Compare April cash classifications against the submitted actuals."""
import argparse
from decimal import Decimal
from pathlib import Path
from check import rows

def check(root):
    folder = root/"valuations/closes/2026-04-30"
    assert (folder/"SIGNED").exists()
    supplied = {r["item"]:Decimal(r["amount"]) for r in rows(folder/"actuals.csv") if r["line"]=="guaranteed"}
    actual = {r["row"]:-Decimal(r["liability_for_incurred_claims"])
              for r in rows(folder/"ifrs17_reconciliation.csv")
              if r["block"]=="guaranteed" and r["level"]=="cohort"
              and r["row"] in ("Claims paid, other than investment components","Investment components paid")}
    expected = {"Claims paid, other than investment components":supplied["claims"]-supplied["investment_components"],
                "Investment components paid":supplied["investment_components"]}
    checks = []
    for name, want in expected.items():
        got = actual[name]
        ties = abs(want-got) < Decimal(".005")
        checks.append(ties)
        print(f"{name}: expected {want:.2f}, signed close {got:.2f}, {'TIE' if ties else 'DIFF'}")
    return all(checks)

if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("root",type=Path)
    raise SystemExit(not check(p.parse_args().root))
