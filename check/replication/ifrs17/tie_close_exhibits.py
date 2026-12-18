"""Foot signed IFRS 17 CSV and optional XLSX close exhibits independently.

Pass one or more close roots or directories. Distinguish sum of published
six-decimal inputs (round once, compare to the cent) from the sum of the
displayed cents. "Display gap" counts the latter; see --details for examples.
For workbooks, openpyxl is required. No product code is imported.
"""
import argparse
import csv
from collections import Counter, defaultdict
from decimal import Decimal, ROUND_HALF_UP
from pathlib import Path
import re

D = Decimal
ZERO = D(0)
CENT = D("0.01")
KEY = "entity block product issue_year profitability".split()
COLS = "lrc_excluding_loss_component loss_component liability_for_incurred_claims pv_future_cash_flows risk_adjustment csm".split()
COHORT_AMOUNTS = {"liability_for_remaining_coverage": "lrc",
                  "liability_for_incurred_claims": "outstanding_claims",
                  "insurance_revenue": "insurance_revenue",
                  "insurance_service_expenses": "insurance_service_expenses",
                  "insurance_finance_expenses_profit_or_loss": "insurance_finance_expenses_profit_or_loss",
                  "insurance_finance_expenses_oci": "insurance_finance_expenses_oci"}


def read(path, name):
    with (path / name).open(newline="") as f:
        return list(csv.DictReader(line for line in f if not line.startswith("#")))


def val(row, col):
    return D(row.get(col) or "0")


def cents(n):
    return n.quantize(CENT, rounding=ROUND_HALF_UP)


def group(rows, cols):
    parts = defaultdict(list)
    for r in rows:
        parts[tuple(r.get(c, "") for c in cols)].append(r)
    return parts


class Checks:
    def __init__(self, details):
        self.counts = Counter()
        self.details = details
        self.max_display = ZERO

    def equal(self, typ, want, got, key):
        self.counts[typ] += 1
        if abs(want-got) >= D("0.005"):
            self.counts["MISMATCH"] += 1
            print(f"Mismatch {typ} {key}: wanted {want:.6f}, got {got:.6f}, delta {got-want:.6f}")

    def foot(self, typ, terms, printed, key):
        terms = list(terms)
        self.equal(typ, sum(terms, ZERO), printed, key)
        shown = sum(map(cents, terms), ZERO)
        if shown != cents(printed):
            self.counts["display gaps"] += 1
            self.max_display = max(self.max_display, abs(shown-cents(printed)))
            if self.details:
                print(f"Display gap {typ} {key}: sum {shown:.2f}, display {cents(printed):.2f}")


def audit(path, check, prev):
    cs = read(path, "ifrs17_cohorts.csv")
    ss = read(path, "ifrs17_statement.csv")
    rs = read(path, "ifrs17_reconciliation.csv")
    ds = read(path, "ifrs17_disclosures.csv")
    for c in cs:
        check.foot("cohort LRC", (val(c,k) for k in ("fcf_current","ra","csm")), val(c,"lrc"), c["cohort"])
        check.equal("exclusive CSM and loss", ZERO, min(abs(val(c,"csm")),val(c,"loss_component")), c["cohort"])
    close = {}
    for k, rows in group(rs, ["level","coverage","table"] + KEY).items():
        openings = [r for r in rows if r["row"] == "Opening"]
        closings = [r for r in rows if r["row"] == "Closing"]
        if len(openings) != 1 or len(closings) != 1:
            continue
        close[k] = closings[0]
        for col in COLS:
            if closings[0][col] == "":
                continue
            check.foot("reconciliation roll", (val(r,col) for r in rows if r["row"] != "Closing"), val(closings[0],col), (k,col))
            if k in prev:
                check.equal("close continuity", val(prev[k],col), val(openings[0],col), (k,col))
    for k, risk in close.items():
        level, coverage, table, entity, block, product, year, prof = k
        if table != "measurement components":
            continue
        full = close.get((level, coverage, "remaining coverage and incurred claims", entity, block, product, year, prof))
        if full is None:
            continue
        amount = sum((val(risk,f) for f in COLS[3:]), ZERO)
        remaining = val(full, COLS[0]) + val(full, COLS[1])
        check.equal("reconciliation bases agree", amount, remaining, k)
        if level == "cohort":
            same = [c for c in cs if tuple(c[f] for f in KEY) == k[3:]
                    and (c["held"] == "yes") == (coverage == "held")]
            if len(same) == 1:
                check.equal("cohort to closing reconciliation", val(same[0],"lrc"), amount, k)
        else:
            same = [s for s in ss if s["entity"] == entity and s["block"] == block
                    and s["product"] == product and s["row"] == level and s["coverage"] == coverage]
            if len(same) == 1 and same[0]["liability_for_remaining_coverage"]:
                scale = -1 if coverage == "held" else 1
                check.equal("statement to closing reconciliation", scale * amount,
                            val(same[0],"liability_for_remaining_coverage"),k)
    for r in ss:
        k = (r["entity"],r["block"],r["product"],r["coverage"])
        if r["row"] == "total":
            detail = [s for s in ss if s["entity"] == r["entity"] and s["coverage"] == r["coverage"]
                      and s["row"] in ("block", "treaty")]
            for col in ("insurance_contract_assets", "insurance_contract_liabilities"):
                if r[col] != "" and all(s[col] != "" for s in detail):
                    check.foot("statement block to entity", (val(s,col) for s in detail), val(r,col), (k,col))
            continue
        held = r["coverage"] == "held"
        own = [c for c in cs if c["entity"] == r["entity"] and c["block"] == r["block"]
               and (c["held"] == "yes") == held and (not r["product"] or c["product"] == r["product"])]
        for col, ccol in COHORT_AMOUNTS.items():
            if own and r[col] != "":
                check.foot("cohort to statement", ((-1 if held and col.startswith("liability_") else 1)*val(c,ccol) for c in own), val(r,col),(k,col))
        if not held:
            check.foot("statement service result", (val(r,"insurance_revenue"),-val(r,"insurance_service_expenses")),val(r,"insurance_service_result"),k)
    for k, rows in group(ds,["level","entity","block","coverage","section"]).items():
        d = {r["item"]: val(r,"value") for r in rows}
        revenue = "Insurance revenue"
        if k[-1].startswith(revenue) and revenue in d:
            check.foot("disclosed revenue",(v for n,v in d.items() if n!=revenue),d[revenue],k)
            detail = [s for s in ss if s["row"] == "block" and s["entity"] == k[1] and (not k[2] or s["block"] == k[2])]
            check.equal("disclosure to statement",sum((val(s,"insurance_revenue") for s in detail),ZERO),d[revenue],k)
        if k[-1].startswith("Reinsurance result") and "Reinsurance result" in d:
            check.foot("disclosed held result",
                       (d["Amounts recovered from the reinsurer"],-d["Allocation of the premiums paid"]),
                       d["Reinsurance result"],k)
            detail = [s for s in ss if s["row"] == "treaty" and s["entity"] == k[1] and (not k[2] or s["block"] == k[2])]
            check.equal("held disclosure to statement", sum((val(s,"insurance_service_result") for s in detail),ZERO),
                        d["Reinsurance result"],k)
        if k[-1].startswith("Contracts initially recognized in the period (107)"):
            names = ("Present value of future cash outflows other than insurance acquisition cash flows",
                     "Insurance acquisition cash flows (present value)",
                     "Present value of future cash inflows", "Risk adjustment for non-financial risk",
                     "Contractual service margin", "Cash flows before the close")
            if all(n in d for n in names) and "Loss recognized" in d:
                check.foot("new-issue disclosure",
                           (d[n]*sign for n,sign in zip(names,(1,1,-1,1,1,-1))),
                           d["Loss recognized"],k)
        expected = "Expected recognition of the CSM"
        if k[-1].startswith(expected) and "Total" in d:
            check.foot("CSM disclosure expected release", (v for n,v in d.items() if n != "Total"), d["Total"], k)
            same = [c for c in cs if c["entity"] == k[1] and (not k[2] or c["block"] == k[2])
                    and (c["held"] == "yes") == (k[3] == "held")]
            check.equal("CSM disclosure to cohorts", sum((val(c,"csm") for c in same),ZERO), d["Total"], k)
        if k[0] == "entity":
            for n,v in d.items():
                parts = [r for r in ds if r["section"] == k[-1] and r["item"] == n and r["level"] == "block"
                         and r["entity"] == k[1] and r["coverage"] == k[3] and r["value"]]
                if parts:
                    check.foot("disclosure block to entity",(val(r,"value") for r in parts),v,(k,n))
    books = list(path.glob("*.xlsx"))
    if books:
        workbook(books[0], cs, check)
    for (entity,coverage), group_rows in group([r for r in ss if r["row"] == "total"], ["entity","coverage"]).items():
        r = group_rows[0]
        print(f"{path.name} {entity} {coverage}: assets {val(r,'insurance_contract_assets'):,.2f}, liabilities {val(r,'insurance_contract_liabilities'):,.2f}" + (" (workbook read)" if books else ""))
    return close


def workbook(path, cohorts, check):
    import openpyxl
    forms = openpyxl.load_workbook(path)
    wb = openpyxl.load_workbook(path, data_only=True)
    if "Cohorts" in wb:
        rows = list(wb["Cohorts"].values)
        for i,row in enumerate(rows):
            if row[0] == "cohort":
                for c,x in zip(cohorts,rows[i+1:]):
                    for k,v in zip(row,x):
                        if isinstance(v,(int,float)):
                            check.equal("workbook raw cohort to CSV",val(c,k),D(str(v)),(c["cohort"],k))
                break
    for sheet in forms:
        values = wb[sheet.title]
        for row in sheet:
            for cell in row:
                if cell.data_type != "f":
                    continue
                form = cell.value
                term = r"[A-Z]+[0-9]+"
                def number(ref):
                    v = values[ref].value
                    return D(str(v)) if isinstance(v,(int,float)) else ZERO
                if re.fullmatch(r"=SUM\("+term+":"+term+r"\)", form):
                    terms = [number(c.coordinate) for row in values[form[5:-1]] for c in row]
                elif re.fullmatch(r"=SUM\("+term+r"(,"+term+r")*\)", form):
                    terms = [number(ref) for ref in form[5:-1].split(",")]
                elif re.fullmatch(r"="+term+"[+-]"+term,form):
                    a,b=re.findall(term,form)
                    terms=[number(a),number(b)*(1 if "+" in form else -1)]
                else:
                    continue
                check.foot("workbook formulas",terms,number(cell.coordinate),(sheet.title,cell.coordinate))


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--details", action="store_true")
    ap.add_argument("roots", nargs="+", type=Path)
    args = ap.parse_args()
    c = Checks(args.details)
    found = sorted({f.parent for root in args.roots for f in root.rglob("ifrs17_statement.csv")
                    if ".tmp" not in f.parent.name})
    prior = {}
    for p in found:
        print(p)
        prior[p.parent] = audit(p,c,prior.get(p.parent,{}))
    print(dict(c.counts))
    print(f"Largest displayed difference: {c.max_display:.2f}")
    return int(bool(c.counts["MISMATCH"]))


if __name__ == "__main__":
    raise SystemExit(main())
