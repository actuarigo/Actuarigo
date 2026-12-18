"""ISWL basis values from shipped YAML and net outgo from raw projected cells."""
import csv
from pathlib import Path
from .endowment_raw import load, rule
from . import costitems as cost


def basis(path, model, scenarios):
    """scenarios: the projection's interest rate scenario layout and the scenario run
    ((path, number), its scenarios: block; a product file names none)."""
    src = load(path)
    block = src["interest_sensitive_whole_life"]
    if cost.premium_tax(src) or cost.commission(src, "account_value", "first"):
        raise AssertionError("ISWL raw net outgo needs premium tax or AV commission extension")
    layout, scenario = Path(scenarios[0]), scenarios[1]
    scenario_doc = load(layout)
    scenario_file = layout.parent / scenario_doc["file"]["path"]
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
    return dict(disc=src["discount_rate"], tau=0.5, infl=cost.expense_inflation(src),
        lapse=src["lapse"]["rates_by_policy_year"],
        maint=cost.expense(src, "maintenance", "per_policy"), maint_prem=cost.expense(src, "maintenance", "premium"),
        maint_av=cost.expense(src, "maintenance", "account_value"),
        acq_pp=cost.expense(src, "acquisition", "per_policy"), acq_1000=cost.expense(src, "acquisition", "per_1000_face"),
        acq_fy=cost.expense(src, "acquisition", "premium"),
        upfront=cost.commission(src, "premium", "first"), trail=cost.commission(src, "premium", "renewal", []),
        trail_av=cost.commission(src, "account_value", "renewal", []), acc=acc, hold=hold,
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
