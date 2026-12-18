"""Write isolated strict CLI inputs for the independent legacy reserve audit."""

import argparse
import csv
import json
from pathlib import Path

import yaml

from fixtures import HERE, ROOT, START


def load(path):
    return yaml.safe_load(path.read_text())


def write(path, obj):
    path.write_text(yaml.safe_dump(obj, sort_keys=False, width=200))


def model(folder, p, years, control=False):
    product = p["product"]
    folder.mkdir(parents=True, exist_ok=True)
    line = dict(name=p["id"], product=product, inforce="point.csv")
    projection = dict(format_version=2, valuation_date=p["valuation_date"],
                      horizon_years=years, time_step="monthly", cash_flow_timing=.5,
                      lines_of_business=[line])
    if product == "ul":
        projection["scenarios"] = dict(
            interest=str(START / "scenarios/interest_scenarios.yaml"), run=1)
        line.update(inforce_layout=str(START / "inforce/universal_life_layout.yaml"),
                    assumptions=str(START / "assumptions/universal_life.yaml"),
                    reserve_method="us_stat", statutory_basis=str(START / "reserves/legacy_basis.yaml"))
        with (START / "inforce/us_ulsg.csv").open() as f:
            row = next(r for r in csv.DictReader(f) if r["id"] == p["id"])
    else:
        base = START / "assumptions"
        assumptions = load(base / "universal_life_base.yaml")
        ul = assumptions.pop("universal_life")
        assumptions["basis_name"] = "reserve_audit_" + product
        assumptions["mortality"]["table"] = str((base / assumptions["mortality"]["table"]).resolve())
        row = {k: p[k] for k in ("id", "plan_code", "sex", "issue_age", "issue_date", "face",
                                 "policy_count", "premium_mode", "pay_years", "modal_premium",
                                 "account_value", "db_option", "uw_class", "smoker")}
        maxs = load(base / "universal_life_maximum_charges.yaml")["universal_life"]
        coitab = str(base / maxs["coi"]["guaranteed_table"])
        band = dict(name=p["band"], issued_from="1900-01-01", issued_to="2099-12-31",
                    mortality=str(ROOT / "tables/USA_Mortality" / (p["mortality"]+".csv")),
                    valuation_rate={"fixed":p["valuation_rate"]}, nonforfeiture_rate={"fixed":.05},
                    options=dict(method="crvm", table_age_basis="anb", policy_age_basis="anb",
                                 deficiency="svl"))
        if product == "iswl":
            row.update(increased_face=p["paidup_face"], guaranteed_fund=p["account_value"])
            # Interest-sensitive whole life has no target premium, so the
            # engine refuses commissions on premium up to or in excess of
            # target (#507). Commissions never enter the reserve.
            assumptions["commissions"]["items"] = [
                c for c in assumptions["commissions"]["items"]
                if c["charged_on"] not in ("premium_up_to_target", "premium_excess_of_target")]
            assumptions["interest_sensitive_whole_life"] = dict(
                accumulation_rate=dict(guarantee_months=12, stub={"rate":.042},
                                       renewal={"rate":.042}, floor=.02),
                guaranteed_rate=.02, coi={"table":coitab}, premium_load_by_policy_year=[.10],
                policy_fee_monthly=12+.08*float(p["face"])/1000, pct_of_fund_annual=.0025)
        else:
            w, av = p["indexed_fraction"], float(p["account_value"])
            row.update(target_premium=p["target_premium"], strategies="FIXED|INDEX",
                       strategy_values=f"{av*(1-w)}|{av*w}",
                       strategy_current_rates=f".042|{p['cap']}",
                       strategy_term_returns_to_date=f"|{p['index_to_date']}",
                       strategy_premium_allocation=f"{1-w}|{w}")
            for k in ("coi", "surrender_charge_per_1000"):
                ul[k]["table"] = str(base / ul[k]["table"])
            ul["coi"]["guaranteed_table"] = coitab
            ul["charges"]["guaranteed"] = maxs["charges"]["guaranteed"]
            ul.pop("crediting")
            ul.update(maturity_age=p["maturity_age"], premium_stop_age=p["premium_end_age"],
                      charge_source="pro_rata")
            ul["strategies"] = [
                dict(name="FIXED", method="fixed", declared_rate_by_policy_year=[.042], floor=.02),
                dict(name="INDEX", method="cap", index={"fixed_growth":.06}, term_months=12,
                     cap_by_policy_year=[p["cap"]], participation=p["participation"],
                     floor=p["index_floor"])]
            ul["secondary_guarantees"] = []
            for g in p["guarantees"] if not control else []:
                attr = dict(name=g["name"], to_age=g["end_age"])
                if g["interest"]:
                    attr.update(kind="cumulative_premium", minimum_premium_annual=g["annual"],
                                accrual="monthly", interest_rate=g["interest"], catch_up="allowed")
                else:
                    attr.update(kind="specified_premium", specified_premium_annual=g["annual"],
                                catch_up="not_allowed")
                ul["secondary_guarantees"].append(attr)
            band["options"]["ag38_method"] = "method_i_design_2"
            band["ag35_pricing"] = dict(risk_free=p["risk_free"], volatility=p["volatility"],
                                        dividend_yield=p["dividend"])
            assumptions["indexed_universal_life"] = ul
        layout = dict(name="Legacy reserve audit point",
                      file=dict(type="delimited", delimiter=",", header=True),
                      fields={k:{"column":k} for k in row})
        layout["fields"]["issue_date"]["date_format"] = "YYYY-MM-DD"
        write(folder/"layout.yaml", layout)
        write(folder/"basis.yaml",
              dict(label=dict(valuation_basis="Legacy reserve audit",
                              regulatory_regime="US statutory unvetted"),
                   products={product:{"bands":[band]}}))
        write(folder/"assumptions.yaml", assumptions)
        line.update(inforce_layout="layout.yaml", assumptions="assumptions.yaml",
                    reserve_method="us_stat", statutory_basis="basis.yaml")
    with (folder/"point.csv").open("w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(row))
        writer.writeheader()
        writer.writerow(row)
    write(folder/"projection.yaml", projection)
    del line["reserve_method"], line["statutory_basis"]
    write(folder/"projection_nonreserve.yaml", projection)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    args = parser.parse_args()
    for p in json.loads((HERE/"fixtures.json").read_text()):
        case = p["case"]
        model(args.out/case/p["id"], p, 1 if case == "valuation_sample" else 60)
        if case == "feature_rich":
            model(args.out/"feature_control"/p["id"], p, 60, control=True)


if __name__ == "__main__":
    main()
