#!/usr/bin/env python3
"""Materialize focused model inputs from starter files and cases.json, without running the engine."""
import argparse
import csv
import json
import sys
from pathlib import Path

sys.dont_write_bytecode = True
from rebuild import CONFIG, MORT, STARTER, band, make_cases, rows


def yaml_lines(value, indent=0):
    """Emit the small block YAML subset needed by these fixtures."""
    pad = " " * indent
    if isinstance(value, dict):
        items = ((str(k) + ":", v) for k, v in value.items())
    elif isinstance(value, list):
        items = (("-", v) for v in value)
    else:
        raise TypeError("fixture document must be a mapping or list")
    for label, item in items:
        if isinstance(item, (dict, list)) and item:
            yield pad + label
            yield from yaml_lines(item, indent + 2)
        else:
            yield pad + label + " " + json.dumps(item)


def write_yaml(out, name, root):
    path = out / f"{name}.yaml"
    path.write_text("\n".join(yaml_lines(root)) + "\n")
    return str(path)


def write_csv(out, name, records, columns):
    path = out / f"{name}.csv"
    with path.open("w", newline="") as f:
        w = csv.DictWriter(f, columns, extrasaction="ignore", lineterminator="\n")
        w.writeheader()
        w.writerows(records)
    return str(path)


def generate(out):
    out.mkdir(parents=True, exist_ok=True)
    cases = make_cases()
    layout = str(STARTER / "inforce/life_layout.yaml")
    legacy_basis = str(STARTER / "reserves/legacy_basis.yaml")
    lines = []
    for name, product, keys, starter_file in [
        ("us_wl", "whole_life", CONFIG["starter_whole_life"], "us_wl.csv"),
        ("us_preneed", "preneed", [x for x in CONFIG["starter_preneed"] if x != CONFIG["featured"]], "us_preneed.csv"),
        ("us_preneed_featured", "preneed", [CONFIG["featured"]], "us_preneed.csv"),
    ]:
        assumptions = str(STARTER / f"assumptions/{product}.yaml")
        if name == "us_preneed_featured":
            assumptions = write_yaml(out, "featured_assumptions", dict(format_version=2, extends=assumptions,
                                     limited_death_benefit={"periods": [
                                         {"to_month": 12, "face_share": .30, "premiums_multiple": 1},
                                         {"to_month": 24, "face_share": .70, "premiums_multiple": 1},
                                         {"to_month": 36, "face_share": 1., "premiums_multiple": 1}]}))
        columns = list(rows(STARTER / "inforce" / starter_file)[0])
        line = dict(name=name, product=product, inforce=write_csv(out, name, [cases[k] for k in keys], columns),
                    inforce_layout=layout, assumptions=assumptions,
                    reserve_method="us_stat", statutory_basis=legacy_basis)
        if product == "whole_life":
            line["nonforfeiture"] = str(STARTER / "reserves/nonforfeiture_whole_life.yaml")
        lines.append(line)

    end_fields = {k: {"column": k} for k in
                  ("id", "plan_code", "sex", "issue_age", "issue_date", "face", "face_growth", "policy_count",
                   "premium_mode", "pay_years", "modal_premium", "coverage_years", "uw_class", "smoker",
                   "graded", "graded_pcts")}
    end_layout = write_yaml(out, "endowment_layout",
                            dict(name="Endowment audit", file=dict(type="delimited", delimiter=",", header=True),
                                 fields=end_fields))
    for key, r in cases.items():
        if r["product"] != "endowment":
            continue
        b = band(r)
        issue = r["issue_date"][:4]
        rate = {"fixed": b["rate"]} if b["rate_source"] == "fixed" else {"table": "table_a"}
        options = dict(method=b["method"], table_age_basis="alb", policy_age_basis="alb")
        if b["deficiency"]:
            options["deficiency"] = "svl"
        if b["floor"]:
            options["cash_value_floor"] = True
        if b["timing"] == "mean":
            options["timing"] = "mean"
        if b["immediate"]:
            options["immediate_claims"] = "ag32_third"
        if b["endowment_test"]:
            options["endowment_test_1985"] = {"issued_from": "1985-01-01", "cap_then_reduce": False}
        band_row = dict(name=b["name"], issued_from=f"{issue}-01-01", issued_to=f"{issue}-12-31",
                        mortality=str(MORT / (b["mortality"] + ".csv")), valuation_rate=rate,
                        nonforfeiture_rate={"fixed": 0.05}, options=options)
        basis = write_yaml(out, key + "_basis", dict(
                           label={"valuation_basis": "US statutory, legacy formulaic",
                                  "regulatory_regime": "US statutory (NAIC), unvetted"},
                           rate_tables={"table_a":
                           str(STARTER / "reserves/table_a_valuation_rates.csv")},
                           products={"endowment":{"bands":[band_row]}}))
        setup = dict(format_version=2, mortality={"table": str(MORT / "2001_cso_alb.csv")},
                     endowment={"maturity_pct_of_face": r.get("maturity_share", 1)})
        if r.get("pure_endowment"):
            setup["endowment"]["death_benefit"] = "none"
        if r.get("first_premium_factor"):
            setup["premium"] = {"scale_by_policy_year": [r["first_premium_factor"], 1]}
        if r.get("cash_shares"):
            setup["cash_values"] = {"pct_of_face": {"by_policy_year": r["cash_shares"], "interpolate": True}}
        if r.get("policy_months_limited"):
            r["graded"] = "Y"
            r["graded_pcts"] = "|".join(str(x[1]) for x in r["policy_months_limited"])
        else:
            r["graded"] = "N"
            r["graded_pcts"] = ""
        lines.append(dict(name=key.lower(), product="endowment",
                          inforce=write_csv(out, key, [r], list(end_fields)), inforce_layout=end_layout,
                          assumptions=write_yaml(out, key + "_assumptions", setup),
                          reserve_method="us_stat", statutory_basis=basis))
    projection = write_yaml(out, "projection", dict(format_version=2, valuation_date=CONFIG["valuation_date"],
                           horizon_years=CONFIG["projection_months"] // 12,
                           scenarios={"interest": str(STARTER / "scenarios/interest_scenarios.yaml"), "run": 1},
                           lines_of_business=lines))
    print(projection)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("output", type=Path)
    generate(p.parse_args().output.resolve())
