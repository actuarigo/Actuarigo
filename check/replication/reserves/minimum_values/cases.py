"""Build non-reserve fixture inputs from the shipped starter."""
import argparse
import csv
import os
from pathlib import Path
import re

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
START = ROOT / "examples/starter/model/config"
VALUATION = "2025-12-31"
HORIZON = 720
TYPICAL = "W0000000"
FEATURED = "B0000000"
FILES = {"whole_life": "us_wl", "myga": "bermuda_myga", "fia": "bermuda_fia"}
# Illustrative contractual Treasury observations at the feature policy's reset
# years. The series exercises both bounds and rounding in the interior.
CMT = {2021: .0119, 2023: .0501, 2025: .0293, 2027: .0131,
       2029: .0449, 2031: .0211, 2033: .0324, 2035: .0399, 2037: .0222}


def starter(product):
    with (START / "inforce" / (FILES[product] + ".csv")).open() as f:
        return list(csv.DictReader(f))


def cohort():
    wl = starter("whole_life")
    myga = starter("myga")
    fia = starter("fia")
    out = []
    # One per target cohort, with both plans, both sexes and a range of ages.
    for year, plan, sex, age in [
        (2000, "WL", "F", 26), (2001, "WL20P", "M", 57),
        (2004, "WL", "M", 65), (2006, "WL20P", "F", 42),
        (2008, "WL", "F", 64), (2009, "WL20P", "M", 48),
        (2010, "WL", "M", 23), (2011, "WL20P", "F", 54),
        (2014, "WL", "F", 32), (2015, "WL", "M", 68),
        (2017, "WL20P", "M", 28), (2019, "WL20P", "F", 60),
    ]:
        a = (r for r in wl if r["cohort"] == str(year) and r["plan_code"] == plan and r["sex"] == sex)
        out.append(("whole_life", min(a, key=lambda r: abs(int(r["issue_age"]) - age))))
    # Controlled pairings are necessary because starter WL is entirely standard
    # nonsmoker. Only risk labels and record IDs change on these clones.
    for ix, r, uw, smoker in [
        (1, out[6][1], "super_preferred", "nonsmoker"),
        (2, out[7][1], "preferred", "nonsmoker"),
        (3, out[8][1], "standard", "smoker"),
    ]:
        out.append(("whole_life", r | {"id": f"NF_RISK_{ix}", "uw_class": uw, "smoker": smoker}))
    for year, plan, sex, age in [
        (2016, "MYGA3", "F", 70), (2017, "MYGA5", "M", 54),
        (2019, "MYGA7", "M", 80), (2021, "MYGA3", "F", 59),
        (2023, "MYGA5", "F", 78), (2024, "MYGA7", "M", 62),
        (2025, "MYGA3", "M", 65),
    ]:
        a = (r for r in myga if r["cohort"] == str(year) and r["plan_code"] == plan and r["sex"] == sex)
        out.append(("myga", min(a, key=lambda r: abs(int(r["issue_age"]) - age))))
    # Keep one supplied opening minimum and clear two to exercise reconstruction.
    for i, ix in enumerate((1, 2, 5)):
        r = fia[ix]
        if i:
            r = r | {"id": f"NF_FIA_{i}", "minimum_cash_value": ""}
        out.append(("fia", r))
    assert len(out) == 25
    return out


def fixture(out):
    out.mkdir(parents=True, exist_ok=True)
    groups = {
        "typical": ("whole_life", [next(r for r in starter("whole_life") if r["id"] == TYPICAL)]),
        "featured": ("myga", [next(r for r in starter("myga") if r["id"] == FEATURED)]),
    }
    for product in FILES:
        groups["cohort_" + product] = (product, [r for p, r in cohort() if p == product])
    with (out / "cmt.csv").open("w", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(["year", "cmt_5y"])
        writer.writerows(CMT.items())
    for case, (product, records) in groups.items():
        with (out / (case + ".csv")).open("w", newline="") as f:
            writer = csv.DictWriter(f, list(records[0]))
            writer.writeheader()
            writer.writerows(records)
    myga = (START / "assumptions/myga.yaml").read_text()
    myga = re.sub(r"\.\./\.\./\.\./\.\./\.\./tables/", str(ROOT / "tables") + "/", myga)
    myga = myga[:myga.index("    minimum_cash_value:")]
    myga += f"""    minimum_cash_value:
      premium_pct: 0.875
      rate: {{model805: {{cmt: 0.0375, floor: 0.0015}}}}
      annual_fee: 50
      premium_tax_pct: 0.02
      fee_timing: start_of_year
      redetermination: {{every_years: 2, cmt_series: {out / 'cmt.csv'}}}
      present_value_test: {{maturity_years: 10, max_rate_over_contract: 0.01}}
      maturity_income:
        mortality: {ROOT / 'tables/USA_Mortality/2012_iam_period_anb.csv'}
        rate: 0.015
        maturity_years: 10
"""
    # Use relative paths throughout, as in the starter.
    myga = myga.replace(str(ROOT / "tables"), os.path.relpath(ROOT / "tables", out))
    myga = myga.replace(str(out / "cmt.csv"), "cmt.csv")
    (out / "featured.yaml").write_text(myga)


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("out", type=Path)
    fixture(p.parse_args().out.resolve())
