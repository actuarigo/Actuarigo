"""Build the clean-room case manifest from the starter UL record and synthetic designs."""
import csv
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
START = ROOT / "examples/starter/model/config"
VALUATION = "2025-12-31"
FEATURE = dict(id="IUL-FEATURE", plan_code="IUL-MIXED", sex="F", issue_age=44,
               issue_date="2014-07-01", face=250000, policy_count=1,
               premium_mode="annual", pay_years=56, modal_premium=5300, account_value=31000,
               credited_rate=.042, db_option="B", target_premium=3000,
               uw_class="preferred", smoker="nonsmoker", product="iul",
               term_months=12, indexed_fraction=.65, index_to_date=.04, participation=1.10,
               cap=.105, index_floor=.005, risk_free=.04, dividend=.02, volatility=.20,
               guarantees=[dict(name="specified", end_age=84, annual=2800, interest=0),
                           dict(name="cumulative", end_age=93, annual=3400, interest=.02)])


def band(year):
    if year < 2009:
        return ("pre-2009", .045, "1980_cso_anb")
    if year < 2020:
        return ("2009-2019", .04, "2001_cso_anb" if year < 2017 else "2017_cso_loaded_anb")
    return ("2020+", .0375, "2017_cso_loaded_anb")


def ul(starter, case):
    p = dict(starter, case=case, product="ul")
    p["guarantees"] = [dict(name="spec", end_age=90, annual=2400, interest=0)]
    # Unmodified starter UL assumption band for the monthly typical case.
    p.update(band="starter UL A", valuation_rate=.0375, mortality="2017_cso_loaded_anb")
    return p


def build():
    with (START / "inforce/us_ulsg.csv").open() as f:
        starters = list(csv.DictReader(f))
    records = [ul(starters[0], "typical"), dict(FEATURE, case="feature_rich")]
    # Five unchanged starter policies plus 20 new plans not in the starter.
    selected = {}
    for p in starters:
        key = (p["issue_date"][:4], p["sex"], p["smoker"])
        if p["id"] != starters[0]["id"]:
            selected.setdefault(key, p)
    records.extend(ul(p, "valuation_sample") for p in list(selected.values())[:5])
    for j, year in enumerate((1997, 1998, 1999, 2000, 2003, 2005, 2006, 2008, 2009, 2012,
                              2013, 2015, 2016, 2017, 2018, 2019, 2020, 2021, 2023, 2024)):
        product = "iswl" if j % 2 == 0 else "iul"
        age = (25, 34, 47, 58, 63, 38, 51)[j % 7]
        face = 90000 + 10500*j
        p = dict(FEATURE, id=f"{product.upper()}-{year}", case="valuation_sample", product=product,
                 plan_code=("ISWL-10PAY" if j % 4 == 0 else "ISWL-LIFE") if product == "iswl"
                 else ("IUL-LEVEL" if j % 4 == 1 else "IUL-INCREASING"),
                 issue_date=f"{year}-{(j*5)%12+1:02d}-01", issue_age=age,
                 face=face, account_value=round(face*(.035+.012*(j%6)), 2),
                 sex="M" if j % 4 < 2 else "F", smoker="smoker" if j % 5 in (0, 3) else "nonsmoker",
                 # The synthetic third class must exist in the selected table.
                 # CSO super-preferred is available for nonsmokers from 2009
                 # in these bands. Keep the smoker and old-table cells standard.
                 uw_class=("standard", "preferred",
                           "super_preferred" if year >= 2009 and j % 5 not in (0, 3)
                           else "standard")[j % 3],
                 modal_premium=round(face*(.018+.003*(j%4)), 2),
                 db_option="B" if j % 4 == 3 else "A",
                 pay_years=10 if product == "iswl" and j % 4 == 0 else 100-age,
                 paidup_face=(2000+125*j) if product == "iswl" and j % 4 == 2 else 0,
                 indexed_fraction=.75 if j % 4 == 1 else .40,
                 index_to_date=0, guarantees=[])
        if product == "iul" and year >= 2013 and j % 4 == 3:
            p["guarantees"] = [dict(name="specified", end_age=90, annual=1800, interest=0)]
        records.append(p)
    for p in records:
        if "valuation_rate" not in p:
            p["band"], p["valuation_rate"], p["mortality"] = band(int(p["issue_date"][:4]))
        p.update(valuation_date=VALUATION, maturity_age=100 if p["product"] != "ul" else 121)
        p["premium_end_age"] = 95 if p["product"] == "ul" else min(100, int(p["issue_age"])+int(p["pay_years"]))
    return records


if __name__ == "__main__":
    (HERE / "fixtures.json").write_text(json.dumps(build(), indent=2) + "\n")
