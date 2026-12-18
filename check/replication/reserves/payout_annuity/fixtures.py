#!/usr/bin/env python3
"""Build model inputs from the payout starter and the audit fixture definitions."""
import argparse
import csv
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[3]
STARTER = REPO / "examples/starter/model/config"
MORTALITY = REPO / "tables/USA_Mortality"
G2 = REPO / "tables/USA_Improvements/scale_g2_anb.csv"
RATE_FILE = HERE / "vmv_rates.csv"
VALUATION_DATE = "2025-12-31"
HORIZON = 720
# NY DFS 2025 historical Category C; SVL payout rates, not rates under the NY post-2019 rule.
LEGACY = {2012: .0425, 2014: .045, 2015: .04, 2016: .04, 2017: .0375}


def load_cases():
    with (STARTER / "inforce/bermuda_spia.csv").open(newline="") as f:
        reader = csv.DictReader(f)
        fields = reader.fieldnames + ["uw_class"]
        all_rows = {r["id"]: r for r in reader}
    typical = all_rows["S0000001"]
    featured = dict(typical, id="AUGMENTED_S0000001", plan_code="DIA_J_CASH",
                    issue_date="2025-09-01", cohort="2025", joint_sex="F",
                    joint_issue_age="61", survivor_pct="1", first_payment_date="2027-12-01",
                    cola_rate=".025", cola_type="compound", refund_type="cash_refund",
                    deferral_death_benefit="return_of_premium", rop_interest=".035")
    cohort = [all_rows[f"S{i:07d}"] for i in range(19) if
              int(all_rows[f"S{i:07d}"]["issue_date"][:4]) in (2017, *range(2018, 2026))]
    cohort = cohort[:16]
    # Cover mortality adoption and VM bucket edges with small, fully specified additions.
    sample = [
        ("2012-08-01", "F", 54, "life", 0),
        ("2014-12-01", "M", 63, "life", 0),
        ("2015-01-01", "M", 63, "life", 0),
        ("2016-04-01", "F", 75, "life", 0),
        ("2018-01-01", "M", 68, "life", 0),
        ("2025-10-01", "M", 90, "certain", 5),
        ("2025-10-01", "F", 80, "life", 10),
        ("2025-10-01", "F", 79, "life", 15),
        ("2025-10-01", "M", 88, "certain", 16),
    ]
    for i, (issue, sex, age, form, certain) in enumerate(sample[:25-len(cohort)]):
        cohort.append(dict(typical, id=f"PA{i+1:02}", issue_date=issue, cohort=issue[:4],
                           sex=sex, issue_age=str(age), annuity_form=form,
                           certain_years=str(certain) if certain else "",
                           plan_code=f"{form.upper()}_{certain}", policy_count=str(1+i%3),
                           uw_class="preferred" if i%2 else "standard"))
    assert len(cohort) == 25
    return fields, {"typical": [typical], "featured": [featured], "cohort": cohort}


def write_fixtures(output, manual_deferred=False):
    output.mkdir(parents=True, exist_ok=True)
    fields, cases = load_cases()
    lines = []
    for case, records in cases.items():
        data = output / f"{case}.csv"
        with data.open("w", newline="") as f:
            w = csv.DictWriter(f, fields, lineterminator="\n")
            w.writeheader()
            w.writerows(records)
        lines.append(dict(name=case, product="spia", inforce=str(data),
                          inforce_layout=str(output / "layout.yaml"),
                          assumptions=str(STARTER / "assumptions/payout_annuity.yaml"),
                          reserve_method="us_stat", statutory_basis=str(output / "basis.yaml")))
    # Use block maps/sequences so the input decoder can inspect the file version.
    def yaml_lines(value, indent=0):
        pad = " " * indent
        if isinstance(value, dict):
            for key, item in value.items():
                if isinstance(item, (dict, list)):
                    yield f"{pad}{key}:"
                    yield from yaml_lines(item, indent + 2)
                else:
                    yield f"{pad}{key}: {json.dumps(item)}"
        else:
            for item in value:
                rendered = list(yaml_lines(item, indent + 2))
                yield f"{pad}- {rendered[0][indent+2:]}"
                yield from rendered[1:]

    def dump(file, value):
        (output / file).write_text("\n".join(yaml_lines(value)) + "\n")
    layout = (STARTER / "inforce/payout_annuity_layout.yaml").read_text()
    (output / "layout.yaml").write_text(layout + "  uw_class: {column: uw_class}\n")
    dump("projection.yaml", dict(format_version=2, valuation_date=VALUATION_DATE,
                                  horizon_years=HORIZON//12, time_step="monthly",
                                  cash_flow_timing=.5, lines_of_business=lines))
    bands = []
    for year, i in LEGACY.items():
        bands.append(dict(name=f"SVL_{year}", issued_from=f"{year}-01-01",
                          issued_to=f"{year}-12-31",
                          mortality=str(MORTALITY / ("annuity_2000.csv" if year < 2015
                                                     else "2012_iam_period_anb.csv")),
                          valuation_rate={"fixed": i}, options={"fractional_ages": "udd"}))
        if year >= 2015:
            bands[-1]["options"]["mortality_improvement"] = dict(scale=str(G2), base_year=2012)
    bands.append(dict(name="VMV", issued_from="2018-01-01", issued_to="2025-12-31",
                      mortality=str(MORTALITY / "2012_iam_period_anb.csv"),
                      valuation_rate=dict(formula="vmv", rates=str(RATE_FILE),
                                          jumbo_threshold=250000000),
                      options=dict(fractional_ages="udd",
                                   mortality_improvement=dict(scale=str(G2), base_year=2012))))
    if manual_deferred:
        # This date-and-bucket-specific workaround is only for this fixture.
        bands[-1]["deferred_valuation_rate"] = {"fixed": .0525}
    label = {"valuation_basis": "US statutory, legacy formulaic",
             "regulatory_regime": "US statutory (NAIC), unvetted"}
    dump("basis.yaml", {"label": label, "products": {"spia": {"bands": bands}}})


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("output", type=Path)
    p.add_argument("--manual-deferred", action="store_true",
                   help="supply the featured record's published 2025 Q3 D rate as a fixed rate")
    args = p.parse_args()
    write_fixtures(args.output.resolve(), args.manual_deferred)
