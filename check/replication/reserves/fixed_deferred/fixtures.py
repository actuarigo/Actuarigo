"""Select reproducible FDA cases and write plain engine input CSVs."""
import argparse
import csv
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[3]
CONFIG = REPO / "examples/starter/model/config"
FEATURE_ID = "FDA-MVA-GLWB"
VAL_YEAR = 2025
MONTHS = 720

def read_rows(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(row for row in f if not row.startswith("#")))

def write_rows(path, rows):
    with path.open("w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)

def records():
    rows = read_rows(CONFIG / "inforce/us_fda.csv")
    typical = rows[0]
    # One model point per issue-year / sex combination, then fill deterministically.
    chosen = {}
    for r in rows:
        chosen.setdefault((r["cohort"], r["sex"]), r)
    cohort = sorted(chosen.values(), key=lambda r: (r["issue_date"], r["sex"]))[:17]
    chosen_ids = {r["id"] for r in cohort}
    cohort += [r for r in rows if r["id"] not in chosen_ids][:17-len(cohort)]
    for j, (year, age) in enumerate([(2000, 43), (2003, 48), (2008, 54), (2011, 73),
                                     (2012, 39), (2015, 60), (2020, 67), (2025, 81)]):
        cohort.append(dict(typical, id=f"FDA-C{j+1:02}", plan_code="AUDIT3", sex="MF"[j%2],
                           issue_age=age, issue_date=f"{year}-{(j*3)%12+1:02}-01",
                           modal_premium=f"{51000+1500*j}.00", account_value=f"{68000+2000*j}.00",
                           cohort=year, credited_rate=f"{.025+.004*j:.4f}"))
    featured = dict(typical, id=FEATURE_ID, plan_code="AUDIT-MVA-GLWB", sex="F",
                    issue_age=61, issue_date="2023-09-01", cohort=2023, modal_premium=100000,
                    account_value=107000, minimum_cash_value=93000, credited_rate=.06)
    return typical, featured, cohort

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    out = p.parse_args().out
    out.mkdir(parents=True, exist_ok=True)
    for template in sorted((HERE/"fixture_templates").glob("*.yaml.in")):
        (out/template.stem).write_text(template.read_text().replace("@REPO@",str(REPO)))
    typical, featured, cohort = records()
    write_rows(out/"typical_input.csv", [typical])
    write_rows(out/"featured_input.csv", [dict(featured, income_base=150000)])
    write_rows(out/"cohort_starter_input.csv", [r for r in cohort if r["plan_code"] == "SPDA7"])
    write_rows(out/"cohort_synthetic_input.csv", [r for r in cohort if r["plan_code"] == "AUDIT3"])
    write_rows(out/"cases.csv", [dict(case=case, **r) for case, rows in
                               [("typical", [typical]), ("featured", [featured]), ("cohort", cohort)]
                               for r in rows])
if __name__ == "__main__":
    main()
