#!/usr/bin/env python3
"""Run each starter UL record through the CLI and check monthly liability output."""

import argparse
import csv
import math
from pathlib import Path
import shutil
import subprocess
import tempfile

import yaml

from model import starter_settings


HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
STARTER = REPO / "examples/starter/model"
POLICIES = ("U0003147", "U0001829")
MONTHS = 720
TOLERANCE = 0.01

DIRECT = """
inforce_bom deaths lapses premiums front_end_loads policy_fees per_1000_charges
partial_withdrawals death_benefits surrenders surrender_charges guarantee_cost
maintenance_expenses premium_expenses acquisition_expenses premium_tax expenses
commissions net_cash_flow discount_factor_mid pv_net_cash_flow interest_credited
credited_rate account_value_bom account_value_eom cash_value_per_policy_at_timing
cash_value_per_policy_eom death_benefit_per_policy_bom death_benefit_per_policy
net_amount_at_risk qx_monthly wx_monthly coi_charges policy_year attained_age
""".split()
COLUMNS = {
    **{name: name for name in DIRECT},
    "account_value_charges": "me_fees",
    "maturities": "maturity_count",
    "maturity_benefits": "maturities",
    "cash_value_eom": "cash_value_inforce_eom",
    "specified_premiums_paid": "sg_spec_premiums_paid",
    "specified_premiums_due": "sg_spec_minimum_due",
    "guarantee_active": "sg_spec_pass",
}
RESERVES = {
    "pv_cash_flows": "projection_pv_reserve",
    "account_value": "account_value",
    "cash_value": "cash_value",
}


def read_csv(path):
    with path.open(newline="") as stream:
        return list(csv.DictReader(stream))


def prepare(root, policy):
    """Use the original starter record, layout, assumptions and economic path."""
    shutil.copytree(STARTER, root)
    config = root / "config"
    projection = config / "projection.yaml"
    original = starter_settings(config)
    retain = ("format_version", "valuation_date", "horizon_years", "time_step",
              "cash_flow_timing", "scenarios")
    line, = (x for x in original["lines_of_business"] if x["name"] == "us_ulsg")
    reduced = {k: original[k] for k in retain}
    reduced["lines_of_business"] = [line]
    projection.write_text(yaml.safe_dump(reduced))
    inforce = config / line["inforce"]
    header, *records = inforce.read_text().splitlines()
    record, = (row for row in records if row.startswith(policy + ","))
    inforce.write_text(header + "\n" + record + "\n")
    # The starter's shared mortality path is relative to the repository.
    base = config / "assumptions/universal_life_base.yaml"
    base.write_text(base.read_text().replace("../../../../../tables", str(REPO / "tables")))
    return projection, original["cash_flow_timing"]


def engine_run(engine, projection, policy, method="none"):
    out = projection.parent.parent / method
    if method != "none":
        # A copy of the projection beside it (its paths read the same), the line on method.
        doc = yaml.safe_load(projection.read_text())
        for line in doc["lines_of_business"]:
            line["reserve_method"] = method
        projection = projection.with_name(f"projection_{method}.yaml")
        projection.write_text(yaml.safe_dump(doc))
    command = [str(engine), "-projection", str(projection), "-out", str(out),
               "-detail", policy, "-scenarios", "1",
               "-nonforfeiture", "none", "-financials", "none"]
    proc = subprocess.run(command, capture_output=True, text=True)
    if proc.returncode:
        raise SystemExit(proc.stdout + proc.stderr)
    line = out / "scenario_1/us_ulsg"
    summary, = read_csv(line / "policy_summary.csv")
    return read_csv(line / f"{policy}_cashflows.csv"), summary


def engine_columns(rows, i, opening, timing):
    source = rows[i]
    d = {name: float(source[col]) for name, col in COLUMNS.items()}
    bom = d["inforce_bom"]
    eom = (float(rows[i + 1]["inforce_bom"]) if i + 1 < len(rows)
           else bom - d["deaths"] - d["lapses"] - d["maturities"])
    d["inforce_eom"] = eom
    if not bom:
        # The policy is gone even if the CLI keeps printing assumed rates.
        for name in ("credited_rate", "qx_monthly", "wx_monthly",
                     "death_benefit_per_policy", "death_benefit_per_policy_bom",
                     "net_amount_at_risk"):
            d[name] = 0.0
    d["forced_lapses"] = d["lapses"] - (bom - d["deaths"]) * d["wx_monthly"]
    d["cash_value_bom"] = (float(rows[i - 1]["cash_value_inforce_eom"])
                           if i else float(opening["opening_cash_value_total"]))
    d["cash_value_per_policy_bom"] = (float(rows[i - 1]["cash_value_per_policy_eom"])
                                      if i else d["cash_value_bom"] / bom)
    # On these two records the surrender charge is already zero in months
    # whose live count is this small. Use CV as AV there to avoid amplifying
    # the ten-decimal CSV rounding of the count.
    d["account_value_per_policy_bom"] = (d["account_value_bom"] / bom if bom > TOLERANCE
                                         else d["cash_value_per_policy_bom"])
    d["account_value_per_policy_eom"] = (d["account_value_eom"] / eom if eom > TOLERANCE
                                         else d["cash_value_per_policy_eom"])
    deductions = sum(d[name] for name in ("front_end_loads", "policy_fees", "per_1000_charges",
                                           "account_value_charges", "coi_charges", "partial_withdrawals"))
    if bom > TOLERANCE:
        after = max(0.0, d["account_value_per_policy_bom"] + (d["premiums"] - deductions) / bom)
        d["account_value_per_policy_at_timing"] = after * (1 + d["credited_rate"]) ** (timing / 12)
    else:
        d["account_value_per_policy_at_timing"] = d["cash_value_per_policy_at_timing"]
    return d


def verify_rows(policy, rows, label):
    if [int(row["month"]) for row in rows] != list(range(1, MONTHS + 1)):
        raise SystemExit(f"{policy} {label}: expected months 1 through {MONTHS} exactly once")


def record(results, field, month, cli, reference, tolerance=TOLERANCE):
    if not (math.isfinite(cli) and math.isfinite(reference)):
        raise SystemExit(f"nonfinite result for {field} month {month}")
    difference = cli - reference
    result = results.setdefault(field, {"first": None, "max": 0.0})
    result["max"] = max(result["max"], abs(difference))
    if abs(difference) > tolerance and result["first"] is None:
        result["first"] = month, cli, reference, difference


def report(policy, label, results):
    failures = [(key, vals["first"]) for key, vals in results.items() if vals["first"]]
    print(f"{policy} {label}: {len(results) - len(failures)}/{len(results)} columns tied")
    for key, (month, cli, reference, difference) in failures:
        pct = f"{100 * difference / reference:+.6g}%" if reference else "N/A"
        print(f"  {key} month {month}: CLI {cli:.10g}, reference {reference:.10g}, "
              f"difference {difference:+.10g} ({pct})")
    return not failures


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("engine", type=Path, help="path to the built actuarigo CLI")
    parser.add_argument("--reference", type=Path, default=HERE,
                        help="directory containing both <policy>.csv projections")
    args = parser.parse_args()
    engine = args.engine.resolve(strict=True)
    ok = True
    with tempfile.TemporaryDirectory(prefix="actuarigo-ul-audit-") as temp:
        for policy in POLICIES:
            reference = read_csv(args.reference / f"{policy}.csv")
            verify_rows(policy, reference, "reference")
            if any(row["policy_id"] != policy for row in reference):
                raise SystemExit(f"{policy}: unexpected policy ID in the reference")
            projection, timing = prepare(Path(temp) / policy, policy)
            rows, opening = engine_run(engine, projection, policy)
            verify_rows(policy, rows, "Tier 1")
            results = {}
            for i, (ref, row) in enumerate(zip(reference, rows)):
                for key, actual in engine_columns(rows, i, opening, timing).items():
                    tolerance = 0 if key in ("policy_year", "attained_age") else TOLERANCE
                    record(results, key, i + 1, actual, float(ref[key]), tolerance)
                split = float(row["commissions_upfront"]) + float(row["commissions_trail"])
                if abs(split - float(row["commissions"])) > 1e-8:
                    raise SystemExit(f"{policy}: CLI commission split does not add up, month {i + 1}")
            ok = report(policy, "Tier 1", results) and ok

            for method, prefix in RESERVES.items():
                rows, opening = engine_run(engine, projection, policy, method)
                verify_rows(policy, rows, method)
                results = {}
                record(results, "opening", 0, float(opening["opening_reserve"]),
                       float(reference[0][prefix + "_bom"]))
                for i, (ref, row) in enumerate(zip(reference, rows)):
                    record(results, "reserve_eom", i + 1, float(row["reserve_eom"]),
                           float(ref[prefix + "_eom"]))
                    if i:
                        record(results, "reserve_bom", i + 1, float(rows[i - 1]["reserve_eom"]),
                               float(ref[prefix + "_bom"]))
                ok = report(policy, f"optional projection {method}", results) and ok
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
