"""Check the VM-20 indexed universal life net premium reserve on two named markets.

An existing AG 36 checker computes the reserve with its own Black-Scholes
formula and guaranteed fund roll. The cap and participation strategies use
different volatilities and yields, and share the risk-free rate. The second
case removes one market and tests its floor reserve.

Usage: python3 check/independent_vm20_option_market.py ROOT [MODEL]
"""
import os
import sys

import yaml

from _lib.scratch import mkdtemp
from independent_iul_reserve import PROJECTION, TOL, recompute, rel


def run(pricing):
    fixture = yaml.safe_load(open(PROJECTION))
    source_line = fixture["lines_of_business"][0]
    temp = mkdtemp()

    def dump(name, data):
        path = os.path.join(temp, name)
        with open(path, "w") as f:
            yaml.safe_dump(data, f)
        return path

    assumptions_path = rel(PROJECTION, source_line["assumptions"])
    assumptions = yaml.safe_load(open(assumptions_path))
    assumptions["mortality"]["table"] = rel(assumptions_path, assumptions["mortality"]["table"])
    iul = assumptions["indexed_universal_life"]
    for key in ("table", "guaranteed_table"):
        iul["coi"][key] = rel(assumptions_path, iul["coi"][key])
    surrender = iul["surrender_charge_per_1000"]
    surrender["table"] = rel(assumptions_path, surrender["table"])
    for strategy in iul["strategies"]:
        if strategy["name"] == "CAP1Y":
            strategy["index"] = "BROAD"
        if strategy["name"] == "PAR2Y":
            strategy["index"] = "GROWTH"

    reserve_path = rel(PROJECTION, source_line["reserves"])
    basis_path = rel(reserve_path, yaml.safe_load(open(reserve_path))["valuation_basis"])
    basis = yaml.safe_load(open(basis_path))
    basis["rate_tables"] = {name: rel(basis_path, path) for name, path in basis["rate_tables"].items()}
    for band in basis["products"]["iul"]["bands"]:
        band["mortality"] = rel(basis_path, band["mortality"])
        if band["options"]["method"] == "vm20_npr":
            band["ag35_pricing"] = {"risk_free": 0.035, "by_index": pricing}

    with open(os.path.join(temp, "index.csv"), "w") as f:
        f.write("scenario,time,broad,growth\n")
        for month in range(25):
            f.write(f"1,{month},{1.04 ** (month / 12):.15g},{1.07 ** (month / 12):.15g}\n")
    index = dump("index.yaml", {
        "file": {"path": "index.csv"}, "scenario": {"column": "scenario"}, "time": {"column": "time"},
        "indices": [{"index": "BROAD", "column": "broad"}, {"index": "GROWTH", "column": "growth"}],
    })
    line = {**source_line, "inforce": rel(PROJECTION, source_line["inforce"]),
            "inforce_layout": rel(PROJECTION, source_line["inforce_layout"]),
            "assumptions": dump("assumptions.yaml", assumptions),
            "reserves": dump("reserves.yaml", {"method": "us_stat", "valuation_basis": dump("basis.yaml", basis)})}
    fixture.update(lines_of_business=[line], horizon_years=2, scenarios={"index": index, "run": 1})
    return recompute(dump("projection.yaml", fixture), line, vm20_only=True)


def main():
    broad = {"volatility": 0.18, "dividend_yield": 0.01}
    growth = {"volatility": 0.28, "dividend_yield": 0.02}
    cases = {
        "both option markets": {"BROAD": broad, "GROWTH": growth},
        "growth market at the floor": {"BROAD": broad},
    }
    failed = False
    for label, markets in cases.items():
        worst, _, count, checked = run(markets)
        passed = count == 2 and worst <= TOL
        print(f"{label}: {count} records, {checked} comparisons, worst {worst:.2e} per 1,000"
              f"{'' if passed else ' FAIL'}")
        failed |= not passed
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
