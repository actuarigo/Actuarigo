"""Materialize the exact single-policy input files used by the projections."""
import csv
from pathlib import Path
import yaml

CASES = ("typical", "feature_rich")
IDS = {"typical": "ISWL-TYP-001", "feature_rich": "ISWL-FTR-001"}


def dump(path, data):
    path.write_text(yaml.safe_dump(data, sort_keys=False))


def table(path, age, rates, units):
    with path.open("w", newline="") as stream:
        stream.write(
            f"# actuarigo table: 1\n# name: synthetic ISWL {path.stem}\n"
            f"# source: fictional audit case\n# units: {units}\n"
            "# between rows: step\n# past last row: hold\n"
            "# past last column: continue_by_attained_age\n"
        )
        writer = csv.writer(stream)
        writer.writerow(["issue_age", "policy_year", "rate"])
        for year, rate in enumerate(rates, 1):
            writer.writerow([age, year, rate])


def age_table(path, rate, units):
    path.write_text(
        f"# actuarigo table: 1\n# name: synthetic ISWL {path.stem}\n"
        f"# source: fictional audit case\n# units: {units}\n"
        "# between rows: step\n# past last row: hold\n# past last column: hold\n"
        f"attained_age,rate\n0,{rate}\n121,{rate}\n"
    )


def make(case, root):
    rich = case == "feature_rich"
    folder = Path(root).resolve() / case
    folder.mkdir(parents=True, exist_ok=True)
    policy = dict(
        id=IDS[case], plan_code="AUDIT", sex="M", issue_age=55 if rich else 48,
        issue_date="2025-03-01" if rich else "2021-10-01",
        face=120000 if rich else 100000, policy_count=1,
        premium_mode="quarterly" if rich else "monthly", pay_years=3 if rich else 20,
        modal_premium=900 if rich else 245, account_value=12500 if rich else 8900,
        credited_rate=0.049 if rich else 0.034, db_option="B" if rich else "A",
    )
    if rich:
        policy.update(guaranteed_fund=12300, increased_face=250,
                      loan_balance=1100, loan_rate=0.061, riders="accident", rider_amounts="20000")
    with (folder / "inforce.csv").open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=list(policy))
        writer.writeheader()
        writer.writerow(policy)
    fields = {key: {"column": key} for key in policy}
    fields["issue_date"]["date_format"] = "YYYY-MM-DD"
    dump(folder / "layout.yaml", {
        "name": "Synthetic ISWL",
        "file": {"type": "delimited", "delimiter": ",", "header": True},
        "fields": fields,
    })
    table(folder / "mortality.csv", policy["issue_age"],
          [0.004 + 0.00035 * k for k in range(12)], "rate")
    table(folder / "coi.csv", policy["issue_age"],
          [5.25 + 0.43 * k for k in range(12)], "per 1,000")
    assumptions = dict(
        format_version=2, basis_name=case, discount_rate=0.044,
        mortality={"table": "mortality.csv", "scalar": 1.0},
        lapse={"rates_by_policy_year": [0.028, 0.035, 0.052, 0.048, 0.044, 0.041]},
        expenses=dict(items=[
            dict(name="Acquisition share of first-year premium", counts_as="acquisition", charged_on="premium", rate=0.07 if rich else 0),
            dict(name="Maintenance per policy", counts_as="maintenance", charged_on="per_policy", rate=90 if rich else 60, inflation=0.025 if rich else 0),
            dict(name="Maintenance share of premium", counts_as="maintenance", charged_on="premium", rate=0.013 if rich else 0),
            dict(name="Maintenance share of account value", counts_as="maintenance", charged_on="account_value", rate=0.0008 if rich else 0)],
            premium_tax=0.018 if rich else 0),
        commissions=dict(items=[
            dict(name="First-year commission", charged_on="premium", rate=0.35 if rich else 0.3, to_policy_year=1),
            dict(name="Renewal commission", charged_on="premium", rate_by_policy_year=[0.04, 0.03, 0.02], from_policy_year=2),
            dict(name="First-year commission on account value", charged_on="account_value", rate=0.002 if rich else 0, to_policy_year=1),
            dict(name="Renewal commission on account value", charged_on="account_value", rate_by_policy_year=[0.001, 0.0007] if rich else [], from_policy_year=2)]),
        interest_sensitive_whole_life=dict(
            accumulation_rate=dict(guarantee_months=36 if rich else 12,
                           stub={"rate": 0.045 if rich else 0.034},
                           issue={"rate": 0.047 if rich else 0.034},
                           renewal={"rate": 0.039 if rich else 0.034},
                           floor=0.02, ceiling=0.047 if rich else 0.08),
            guaranteed_rate=0.02,
            coi={"table": "coi.csv", "scalar": 1.1 if rich else 1},
            premium_load_by_policy_year=[0.07, 0.06, 0.05] if rich else [0.045],
            policy_fee_monthly=6.5 if rich else 4,
            pct_of_fund_annual=0.0012 if rich else 0,
            surrender_charge_by_policy_year=[0.11, 0.09, 0.06, 0.03, 0] if rich else
                                            [0.06, 0.05, 0.04, 0.02, 0.01, 0],
        ),
    )
    if rich:
        age_table(folder / "adb_claim.csv", 0.00043, "rate")
        age_table(folder / "adb_premium.csv", 1.25, "per 1,000")
        assumptions["interest_sensitive_whole_life"].update(
            death_benefit_fund_factor=1.05, surrender_value_factor_while_paying=0.87,
            market_value_adjustment=dict(market_rate={"rate": 0.056}, floor=-0.08, cap=0.08, renews=False),
        )
        assumptions["policy_loans"] = {"credited_rate_on_collateral": 0.028, "loan_basis": "account_value"}
        assumptions["riders"] = [{
            "name": "accident", "kind": "accidental_death",
            "claim_rate": {"table": "adb_claim.csv"}, "premium_per_1000": {"table": "adb_premium.csv"},
        }]
    dump(folder / "assumptions.yaml", assumptions)
    line = dict(name=f"iswl_{case}", product="iswl", inforce="inforce.csv",
                inforce_layout="layout.yaml", assumptions="assumptions.yaml")
    if rich:
        table(folder / "yrt.csv", policy["issue_age"],
              [1.2 + 0.24 * k for k in range(12)], "per 1,000")
        dump(folder / "treaty.yaml", {
            "format_version": 2,
            "treaties": [dict(name="audit_yrt", form="yrt", excess_of_retention=40000,
                             nar_basis="death_benefit", rates={"table": "yrt.csv", "scalar": 1.0})],
        })
        line["reinsurance"] = "treaty.yaml"
    line["reserve_method"] = "pv_cash_flows"
    dump(folder / "projection.yaml", {
        "format_version": 2, "valuation_date": "2025-12-31", "horizon_years": 4,
        "time_step": "monthly", "cash_flow_timing": 0.5, "lines_of_business": [line],
    })
    return folder


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory")
    args = parser.parse_args()
    for name in CASES:
        print(make(name, args.directory) / "projection.yaml")
