"""Foot signed universal life statement and reconciliation CSVs."""
from collections import defaultdict
from decimal import Decimal
from pathlib import Path
import argparse
from check import rows

COLUMNS = ("lrc_excluding_loss_component", "loss_component",
           "liability_for_incurred_claims", "pv_future_cash_flows",
           "risk_adjustment", "csm")

def amount(r, c):
    return Decimal(r[c] or 0)

def audit(root):
    previous = {}
    count = 0
    def eq(got, want, detail):
        nonlocal count
        count += 1
        assert abs(got-want) < Decimal(".005"), (detail, got, want)
    for folder in sorted((root/"valuations/closes").iterdir()):
        if not (folder/"SIGNED").exists():
            continue
        reco = rows(folder/"ifrs17_reconciliation.csv")
        statements = rows(folder/"ifrs17_statement.csv")
        cohorts = rows(folder/"ifrs17_cohorts.csv")
        reconciliations = defaultdict(list)
        for r in reco:
            key=tuple(r[c] for c in ("level","entity","block","product","issue_year","profitability","coverage","table"))
            reconciliations[key].append(r)
        for key, rs in reconciliations.items():
            cls = next(r for r in rs if r["row"] == "Closing")
            op = next(r for r in rs if r["row"] == "Opening")
            for c in COLUMNS:
                eq(amount(cls,c),sum(amount(r,c) for r in rs if r is not cls),(folder.name,key,c,"foot"))
                if (key,c) in previous:
                    eq(amount(op,c),previous[key,c],(folder.name,key,c,"continuity"))
                previous[key,c] = amount(cls,c)
        for r in reco:
            if r["level"] not in ("block","entity"):
                continue
            members = [m for m in reco if m["level"] == "cohort" and
                (m["block"] == r["block"] or r["level"] == "entity") and
                all(r[k]==m[k] for k in ("entity","coverage","table","row"))]
            for c in COLUMNS:
                eq(amount(r,c),sum(amount(m,c) for m in members),(folder.name,r["level"],r["block"],r["row"],c))
        blocks = [x for x in statements if x["row"]=="block"]
        for b in blocks:
            members=[x for x in cohorts if x["block"]==b["block"] and x["entity"]==b["entity"]]
            for i,j in (("lrc","liability_for_remaining_coverage"),("insurance_revenue","insurance_revenue"),
                        ("insurance_service_expenses","insurance_service_expenses")):
                eq(sum(amount(x,i) for x in members),amount(b,j),(folder.name,b["block"],j))
            eq(amount(b,"insurance_service_result"),amount(b,"insurance_revenue")-amount(b,"insurance_service_expenses"),b["block"])
        for e in (r for r in statements if r["row"]=="total"):
            for c in ("insurance_contract_assets","insurance_contract_liabilities"):
                eq(amount(e,c),sum(amount(b,c) for b in blocks if b["entity"]==e["entity"]),(folder.name,e["entity"],c))
        for r in cohorts:
            eq(amount(r,"lrc"),sum(amount(r,k) for k in ("fcf_current","ra","csm")),r["cohort"])
            assert amount(r,"csm")*amount(r,"loss_component") == 0, r
    assert count > 0, "no signed closes"
    print(f"{count} statement, roll-forward and continuity checks tie to the cent")

if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("root",type=Path)
    audit(p.parse_args().root)
