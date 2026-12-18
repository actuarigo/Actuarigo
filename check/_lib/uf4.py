"""Load the exact UF4 contract lines into a one-line CLI projection."""
from pathlib import Path

import yaml


def isolated_line(model, scratch, case):
    fixture = Path(model) / "reporting/us_stat_all_products"
    lines = yaml.safe_load((fixture / "uf4/additions.yaml").read_text())["lines"]
    line = dict(next(entry["line"] for entry in lines if entry["case"] == case))
    for key in ("inforce", "inforce_layout", "assumptions", "statutory_basis", "reinsurance", "fund_by_deposit_year"):
        if key in line:
            line[key] = str((fixture / line[key]).resolve())
    stock = yaml.safe_load((fixture / "projection.yaml").read_text())
    projection = {key: stock[key] for key in ("valuation_date", "horizon_years", "time_step", "cash_flow_timing")}
    projection["scenarios"] = {"index": str(fixture / "uf4/index.yaml"), "run": 1}
    projection["lines_of_business"] = [line]
    path = Path(scratch) / "projection.yaml"
    path.write_text(yaml.safe_dump(projection))
    return path, projection, line


def close_market(model):
    fixture = Path(model) / "reporting/us_stat_all_products"
    markets = yaml.safe_load((fixture / "uf4/market.yaml").read_text())
    assert markets["index_funds"] == {"SP500": "Large Cap"}
    options = markets["option_pricing"]
    return {"risk_free": options["risk_free"], "by_index": options["indices"]}
