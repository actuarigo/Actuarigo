"""ISWL basis values from shipped YAML and net outgo from raw projected cells."""
import csv
from pathlib import Path
from .endowment_raw import load, rule


def basis(path, model):
    src = load(path)
    block = src["interest_sensitive_whole_life"]
    exp, comm = src["expenses"], src["commissions"]
    if exp.get("premium_tax", 0) or comm.get("upfront_pct_of_av", 0):
        raise AssertionError("ISWL raw net outgo needs premium tax or AV commission extension")
    scenario = block["scenario"]
    scenario_doc = load(Path(model) / block["interest_scenarios"])
    scenario_file = Path(model) / scenario_doc["file"]["path"]
    scen = [(int(r["time"]), float(r["10y"])) for r in csv.DictReader(open(scenario_file))
            if int(r["scenario"]) == scenario]
    if not scen:
        raise AssertionError(f"empty ISWL scenario {scenario}")
    def acc(plan):
        setting = rule(block["accumulation_rate"], {"id": plan, "plan_code": plan, "issue_age": 0})
        return (setting["guarantee_months"], setting["stub"]["rate"],
                setting["issue"]["spread"], setting["floor"])
    def hold(plan):
        return bool(rule(block["accumulation_rate"], {"id": plan, "plan_code": plan, "issue_age": 0}).get("hold_stub"))
    def low(plan):
        return rule(block["surrender_value_factor_while_paying"], {"id": plan, "plan_code": plan, "issue_age": 0})
    mva = block.get("market_value_adjustment")
    def market(plan):
        setting = rule(mva, {"id": plan, "plan_code": plan, "issue_age": 0})
        return dict(period=acc(plan)[0], renews=True, floor=setting["floor"], cap=setting["cap"])
    return dict(disc=src["discount_rate"], tau=0.5, infl=exp["inflation"],
        lapse=src["lapse"]["rates_by_policy_year"],
        maint=exp["per_policy_annual"], maint_prem=exp["pct_of_premium"], maint_av=exp["pct_of_av"],
        acq_pp=exp["acquisition"]["per_policy"], acq_1000=exp["acquisition"]["per_1000_face"],
        acq_fy=exp["acquisition"]["pct_of_first_year_premium"],
        upfront=comm["upfront_pct_of_premium"], trail=comm["trail_pct_of_premium_by_policy_year"],
        trail_av=comm["trail_pct_of_av_by_policy_year"], acc=acc, hold=hold,
        ceiling=lambda plan: rule(block["accumulation_rate"], {"id": plan, "plan_code": plan, "issue_age": 0}).get("ceiling", float("inf")),
        guaranteed=block["guaranteed_rate"],
        coi_scalar=lambda mp: rule(block["coi"]["scalar"], dict(mp, sex="female" if mp["sex"] == "F" else "male")),
        load=block["premium_load_by_policy_year"], fee=block["policy_fee_monthly"], pct=block["pct_of_fund_annual"],
        increase=block["increase"], conversion=block["conversion"], factor=block["death_benefit_fund_factor"],
        sc_pct=block.get("surrender_charge_by_policy_year") or [], sc_1000=bool(block.get("surrender_charge_per_1000")),
        low=low, scen=scen, mva=market if mva else None, horizon=bool(src.get("lapse_at_horizon")))


def outgo(row):
    return (row["death_benefits"] + row["surrenders"] + row["expenses"]
            + row["commissions"] - row["premiums"])
