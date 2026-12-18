"""Materialize both reproducible IUL cases without making starter edits."""
import argparse
import csv
from pathlib import Path

import yaml


def dump(path, content):
    path.write_text(yaml.safe_dump(content, sort_keys=False), encoding="utf-8")


def write_csv(path, header, rows):
    with path.open("w", encoding="utf-8", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow(header)
        writer.writerows(rows)


def setup(root):
    root.mkdir(parents=True, exist_ok=True)
    lines = []
    for complex_case in (False, True):
        tag = "feature" if complex_case else "typical"
        name = f"iul_{tag}"
        age = 57 if complex_case else 42
        fixed = 18000 if complex_case else 11000
        indexed = 36000 if complex_case else 21000
        case = dict(
            id=f"IUL-{tag.upper()}", sex="F", issue_age=age,
            issue_date="2023-04-01" if complex_case else "2024-01-01",
            face=285000 if complex_case else 200000,
            policy_count=1, premium_mode="quarterly" if complex_case else "monthly",
            pay_years=5 if complex_case else 20,
            modal_premium=1875 if complex_case else 490, account_value=fixed + indexed,
            db_option="B" if complex_case else "A", target_premium=6200,
            strategies="FIXED|INDEX", strategy_values=f"{fixed}|{indexed}",
        )
        if complex_case:
            case.update(loan_balance=4200, loan_rate=0.064, strategy_current_rates="0.039|0.062",
                        surrender_charge_face=270000)
        write_csv(root / f"{name}.csv", case, [case.values()])
        dump(root / f"{name}_layout.yaml", dict(
            name=f"Synthetic {name}", file=dict(type="delimited", delimiter=",", header=True),
            fields={key: (dict(column=key, date_format="YYYY-MM-DD") if key == "issue_date"
                          else dict(column=key)) for key in case},
        ))

        def table(label, values):
            path = f"{name}_{label}.csv"
            write_csv(root / path, ["issue_age", "policy_year", "rate"],
                      [(age, year, rate) for year, rate in enumerate(values, 1)])
            return path

        coi_rates = [2.4, 2.6, 2.8, 3.1, 3.4, 3.8, 4.1, 4.4, 4.7, 5.0]
        if not complex_case:
            # The loader requires the table to reach age 119. These rates are past the horizon.
            coi_rates.extend([coi_rates[-1]] * 69)
        ul = dict(
            coi=dict(table=table("coi", coi_rates)),
            nar_discount_rate=0.026 if complex_case else 0,
            nar_on="start_of_month",
            charges=dict(premium_load_by_policy_year=[0.067], policy_fee_monthly=8.50,
                         per_1000_face_monthly_by_policy_year=[0.045], pct_of_av_annual=0.0012),
            corridor="none", maturity_age=62 if complex_case else 120,
        )
        indexed_ul = dict(strategies=[
            dict(name="FIXED", method="fixed", declared_rate_by_policy_year=[0.031, 0.033, 0.035, 0.036]),
            dict(name="INDEX", method="specified", term_months=12,
                 credit_by_policy_year=[0.048, 0.055, 0.064, 0.053, 0.043])
        ])
        if complex_case:
            ul.update(
                surrender_charge_per_1000=dict(table=table("sc", [12, 11, 9, 7, 5, 3, 1, 0, 0, 0])),
                partial_withdrawal_by_policy_year=[0, 0, 0.012, 0.018, 0.02],
                premium_persistency_by_policy_year=[1, 1, .85, .9, .75],
                secondary_guarantees=[dict(name="spec", kind="specified_premium", to_age=59,
                                            specified_premium_annual=3500, catch_up="not_allowed")],
            )
            ul["charges"]["guaranteed"] = dict(policy_fee_monthly=7.8, pct_of_av_annual=0.001)
            ul["coi"]["guaranteed_table"] = table("coi_max", [3.0] * 10)

        dump(root / f"{name}.yaml", dict(
            format_version=2, basis_name=name, discount_rate=.046,
            mortality=dict(table=table("mort", [0.0034 if complex_case else 0.0018] * 10)),
            lapse=dict(rates_by_policy_year=[0.048, 0.046, 0.042, 0.034, 0.03]),
            expenses=dict(items=[
                dict(name="Maintenance per policy", counts_as="maintenance", charged_on="per_policy", rate=66, inflation=.023),
                dict(name="Maintenance share of premium", counts_as="maintenance", charged_on="premium", rate=.017),
                dict(name="Maintenance share of account value", counts_as="maintenance", charged_on="account_value", rate=.0009)],
                premium_tax=.018),
            commissions=dict(items=[
                dict(name="Renewal commission on account value", charged_on="account_value", rate_by_policy_year=[.0013], from_policy_year=2),
                dict(name="Commission up to target", charged_on="premium_up_to_target", rate_by_policy_year=[0.055]),
                dict(name="Commission in excess of target", charged_on="premium_excess_of_target", rate_by_policy_year=[0.023])]),
            indexed_universal_life={**ul, **indexed_ul},
            **({"policy_loans": {"type": "participating"}} if complex_case else {}),
        ))
        line = dict(name=name, product="iul", assumptions=f"{name}.yaml",
                    inforce=f"{name}.csv", inforce_layout=f"{name}_layout.yaml")
        if complex_case:
            line["reinsurance"] = f"{name}_yrt.yaml"
            dump(root / line["reinsurance"], dict(format_version=2, treaties=[dict(
                name="yrt_above_200k", form="yrt", excess_of_retention=200000, nar_basis="death_benefit",
                rates=dict(table=table("yrt_rates", [1.75, 1.85, 2.05, 2.15, 2.4, 2.6, 3.1, 3.2, 3.3, 3.4]),
                           scalar=1.0))]))
        lines.append(line)
    # projection.yaml: no reserve; projection_<method>.yaml: each line on that reserve_method.
    for method in ("none", "pv_cash_flows", "account_value", "cash_value"):
        keyed = lines if method == "none" else [dict(line, reserve_method=method) for line in lines]
        dump(root / ("projection.yaml" if method == "none" else f"projection_{method}.yaml"),
             dict(format_version=2, valuation_date="2025-12-31", horizon_years=3, time_step="monthly",
                  cash_flow_timing=0.5, lines_of_business=keyed))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    setup(parser.parse_args().directory)
