"""Create one starter-shaped projection for each synthetic endowment in an external directory."""
import argparse
import csv
from pathlib import Path

import yaml

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
STARTER = REPO / "examples/starter/model/config"

BASE = {
    "id": "", "plan_code": "", "sex": "M", "issue_age": 40,
    "issue_date": "2025-02-01", "face": 10000, "policy_count": 1,
    "premium_mode": "monthly", "pay_years": 2, "modal_premium": 235,
    "coverage_years": 2, "smoker": "nonsmoker",
}
RICH = {
    "face": 240000, "face_growth": 0.025, "coverage_years": 3,
    "coverage_to_age": 43, "premium_mode": "quarterly", "modal_premium": 6750,
    "rop": "Y", "rop_years": 2, "rop_interest": 0.04,
    "graded": "Y", "graded_pcts": "0.08|0.15",
    "loan_balance": 30000, "loan_rate": 0.055,
}


def dump(path, data):
    path.write_text(yaml.safe_dump(data, sort_keys=False), encoding="utf-8")


def create(root, rich):
    name = "end_rich" if rich else "end_typ"
    root = root.resolve() / name
    root.mkdir(parents=True, exist_ok=True)
    record = {**BASE, "id": "END_RICH_01" if rich else "END_TYP_01", "plan_code": name.upper()}
    if rich:
        record.update(RICH)
    with (root / "inforce.csv").open("w", newline="", encoding="utf-8") as handle:
        writer = csv.DictWriter(handle, fieldnames=record)
        writer.writeheader()
        writer.writerow(record)
    fields = {key: {"column": key} for key in record}
    fields["issue_date"]["date_format"] = "YYYY-MM-DD"
    if rich:
        fields["graded_pcts"]["separator"] = "|"
    dump(root / "layout.yaml", {"name": name, "file": {"type": "delimited", "delimiter": ",", "header": True}, "fields": fields})
    assumptions = {
        "format_version": 2, "basis_name": name, "discount_rate": 0.045,
        "lapse": {"rates_by_policy_year": [0.07, 0.045, 0.025]},
        "mortality": {"table": str(REPO / "tables/USA_Mortality/2015_vbt_anb.csv"), "scalar": 1.08,
                      "improvement": {"type": "generational", "base_year": 2015, "rate": 0.007}},
        "expenses": {"items": [
            {"name": "Acquisition share of first-year premium", "counts_as": "acquisition", "charged_on": "premium", "rate": 0.05},
            {"name": "Maintenance per policy", "counts_as": "maintenance", "charged_on": "per_policy", "rate": 66, "inflation": 0.02},
            {"name": "Maintenance share of premium", "counts_as": "maintenance", "charged_on": "premium", "rate": 0.025}]},
        "commissions": {"items": [
            {"name": "First-year commission", "charged_on": "premium", "rate": 0.55, "to_policy_year": 1},
            {"name": "Renewal commission", "charged_on": "premium", "rate_by_policy_year": [0.049, 0.025], "from_policy_year": 2}]},
    }
    assumptions["endowment"] = {}
    if rich:
        # Overview features bound to the strict YAML schema. See ASSUMED.md.
        assumptions["endowment"] = {
            "maturity_pct_of_face": 0.55,
            "survival_benefits": [{"policy_year": 1, "pct_of_face": 0.10},
                                  {"policy_year": 2, "pct_of_face": 0.18}],
            "face_after_survival_benefit": "reduced",
        }
        assumptions["cash_values"] = {"pct_of_face": {"by_policy_year": [0.20, 0.26, 0.46], "interpolate": True}}
        assumptions["policy_loans"] = {}
    dump(root / "assumptions.yaml", assumptions)
    line = {"name": name, "product": "endowment", "inforce": "inforce.csv",
            "inforce_layout": "layout.yaml", "assumptions": "assumptions.yaml"}
    if rich:
        dump(root / "reinsurance.yaml", {
            "format_version": 2,
            "treaties": [{"name": "yearly_risk", "form": "yrt", "excess_of_retention": 10000,
                          "nar_basis": "death_benefit",
                          "rates": {"table": str(STARTER / "reinsurance/yrt_rates.csv"), "scalar": 1.0}}],
        })
        line["reinsurance"] = "reinsurance.yaml"
    line["reserve_method"] = "pv_cash_flows"
    model = root / "projection.yaml"
    dump(model, {"format_version": 2, "valuation_date": "2025-12-31", "horizon_years": 3,
                 "time_step": "monthly", "cash_flow_timing": 0.25 if rich else 0.5,
                 "scenarios": {"interest": str(STARTER / "scenarios/interest_scenarios.yaml"), "run": 1},
                 "lines_of_business": [line]})
    return model


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    args = parser.parse_args()
    for rich_case in (False, True):
        print(create(args.directory, rich_case))
