"""Independent projection for two in-force starter bm_fia records."""
import csv
from datetime import date
from pathlib import Path

import yaml
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[2]))  # check/, for _lib
from _lib import costitems as cost  # noqa: E402


HERE = Path(__file__).resolve().parent
CONFIG = HERE.parents[2] / "examples/starter/model/config"


def rows(path):
    with path.open(encoding="utf-8-sig", newline="") as file:
        return list(csv.DictReader(line for line in file if not line.startswith("#")))


def load(path):
    with path.open(encoding="utf-8") as file:
        child = yaml.safe_load(file)
    if "extends" not in child:
        return child
    base = load(path.parent / child.pop("extends"))
    return merge(base, child)


def merge(base, child):
    return {
        **base,
        **{
            key: merge(base[key], val)
            if isinstance(base.get(key), dict) and isinstance(val, dict)
            else val
            for key, val in child.items()
        },
    }


def policy_value(series, year, tail=0.0, repeat=True):
    """FIA §2.2: 'the last value repeating'; surrender charge 'is zero from the eighth'."""
    if not series or (year > len(series) and not repeat):
        return tail
    return series[min(max(year - 1, 0), len(series) - 1)]


def monthly(q):
    """FIA §3: '1 − (1 − annual rate)^(1/12)'."""
    return 1 - (1 - q) ** (1 / 12)


def rate_on_path(points, month):
    # FIA §3.3: 'a rate from the interest rate scenario ... and at least zero.'
    # Sparse scenario curves keep the last supplied row, not a time interpolation.
    return next((rate for time, rate in reversed(points) if time <= month), points[0][1])


def annuity(policy_id):
    projection = load(CONFIG / "projections/all_blocks.projection.yaml")  # the dates are the projection's own (#517)
    line = next(x for x in projection["lines_of_business"] if x["name"] == "bm_fia")
    assumption_path = CONFIG / line["assumptions"]
    basis = load(assumption_path)
    p = next(r for r in rows(CONFIG / line["inforce"]) if r["id"] == policy_id)
    horizon = int(projection["horizon_years"] * 12)
    timing = float(projection.get("cash_flow_timing", 0.5))
    close = projection["valuation_date"]
    # FIA §2.1: 'The projection starts the day after it ... each projected month
    # is a calendar month. Policy months and policy years count from the issue date as moved.'
    start_index = close.year * 12 + close.month
    issue = date.fromisoformat(p["issue_date"])
    issue_index = issue.year * 12 + issue.month - 1
    initial_duration = start_index - issue_index
    age_at_issue = int(p["issue_age"])
    start_count = float(p["policy_count"] or 1)
    strategy_names = p["strategies"].split("|")
    assert strategy_names == ["INDEX", "FIXED"] and p["premium_mode"] == "single"
    index_av, fixed_av = map(float, p["strategy_values"].split("|"))
    assert abs(index_av + fixed_av - float(p["account_value"])) <= 0.010001
    minimum = float(p["minimum_cash_value"])
    fia = basis["fixed_indexed_annuity"]
    contract = fia["contract"]
    strategy = {item["name"]: item for item in fia["strategies"]}
    indexed, fixed = strategy["INDEX"], strategy["FIXED"]
    term = indexed["term_months"]
    elapsed = int(p["term_months_elapsed"] or initial_duration) % term
    minimum_rate = contract["minimum_cash_value"]["rate"]
    free = contract["free_withdrawal"]
    discount = basis["discount_rate"]
    mortality = basis["mortality"]
    improvement = mortality["improvement"]
    sex = {"M": "male", "F": "female"}[p["sex"]]

    def sex_rates(path):
        return {
            int(r["attained_age"]): float(r["rate"])
            for r in rows(assumption_path.parent / path)
            if r["sex"] == sex
        }

    qx_rates = sex_rates(mortality["table"])
    mi_rates = sex_rates(improvement["scale"])
    mi_last = max(mi_rates)
    scenario_path = CONFIG / projection["scenarios"]["interest"]
    scenario = load(scenario_path)
    budget_input = indexed["renewal"]["budget"]["rate"]
    tenor = next(v["column"] for v in scenario["tenors"] if v["tenor"] == budget_input["tenor"])
    points = sorted(
        (int(r[scenario["time"]["column"]]), float(r[tenor]))
        for r in rows(scenario_path.parent / scenario["file"]["path"])
        if int(r[scenario["scenario"]["column"]]) == int(projection["scenarios"]["run"])
    )

    def index_terms(month):
        # FIA starter assumptions: 'INDEX credits, for each 12-month term, its
        # option budget: the scenario’s 1-year rate at the term’s start less a spread ...
        # grown over the term at the 1-year rate, never below 0.'
        r = rate_on_path(points, month)
        rate = max(0, r + budget_input["spread"])
        return rate, max(0, rate * (1 + r) ** (term / 12))

    def charge(year):
        return policy_value(contract["surrender_charge_by_policy_year"], year, repeat=False)

    def surrender_value(av, guarantee, year):
        # FIA §3 step 8: 'free amount × account value + (1 − free amount) ×
        # account value × (1 + market value adjustment − surrender charge)'.
        # 'The payment is at least zero and at least the minimum cash value.'
        contractual_charge = av * (1 - free) * charge(year)
        payout = max(0, guarantee, av - contractual_charge)
        return payout, contractual_charge

    # FIA §3: 'each strategy’s account value [is] ... at the end of the month before.'
    # §3.6: the held option has 'no cost' and its payoff 'is then on the
    # strategy’s account value at the valuation date.'
    hedge_start = 0.0
    renewal_credit = 0.0
    if elapsed:
        _, renewal_credit = index_terms(0)
        if fia["hedge"]["term_in_progress_payoff"]:
            hedge_start = index_av * start_count
    due_hedge = 0.0
    output = []
    n = start_count
    for t in range(horizon):
        month = t + 1
        year, month_zero = divmod(start_index + t, 12)
        duration = initial_duration + t
        py = duration // 12 + 1
        age = age_at_issue + duration // 12
        term_position = (elapsed + t) % term
        # FIA §3 steps 1–3: fixed rate set each policy anniversary and first
        # projection month, partial-month accrual before premium. 'A single premium
        # is due only in the issue month.' Both records were issued before projection.
        assert duration > 0
        declared = min(fixed.get("ceiling", 0.20), max(
            fixed.get("floor", 0), policy_value(fixed["declared_rate_by_policy_year"], py)
        ))
        # FIA §3: 'Monthly interest factor ... (1 + declared rate)^(1/12)'.
        account_open = index_av + fixed_av if n else 0.0
        minimum_open = minimum if n else 0.0
        cv_open, _ = surrender_value(account_open, minimum_open, py)
        fixed_mid = fixed_av * (1 + declared) ** (timing / 12) if n else 0
        index_mid = index_av if n else 0
        account_mid = fixed_mid + index_mid
        # FIA §2.2: 'minimum cash value (share of premium, rate, annual fee...)'.
        # No new premium or annual fee here. Accrual timing is a convention.
        min_mid = minimum_open * (1 + minimum_rate) ** (timing / 12)
        min_end = minimum_open * (1 + minimum_rate) ** (1 / 12)

        # FIA §3 step 13: option budget 'times the strategy’s account value at
        # the start of the month, with the premium paid then'. §3.6: hedge
        # cost is paid 'The month a term starts' and payoff received 'The month
        # the next term starts'. §6: an unfinished term has 'no hedge cost and no hedge payoff'.
        hedge_payoff, due_hedge = due_hedge, 0.0
        option_budget = 0.0
        hedge_cost = 0.0
        if n and term_position == 0:
            budget_rate, renewal_credit = index_terms(t)
            option_budget = budget_rate * index_av * n
            hedge_start = 0.0
            if fia["hedge"]["cash_flows"] and t + term < horizon:
                hedge_cost = option_budget
                hedge_start = index_av * n
        credits_now = term_position == term - 1
        index_rate = renewal_credit if credits_now and n else 0.0
        if credits_now:
            # FIA §3.6: 'credited rate − floor, at least 0, times the
            # strategy’s account value at the term’s start for the contracts in force then'.
            due_hedge = max(0.0, renewal_credit - indexed.get("floor", 0)) * hedge_start
            hedge_start = 0.0

        # FIA §5: 'Annual rate of death at attained age 60 in 2026' is table rate
        # '× ... improvement factor'; the worked factor is 0.8092956890.
        mortality_table_rate = qx_rates[min(age, max(qx_rates))] if n else 0.0
        improvement_factor = (1 - mi_rates[min(age, mi_last)]) ** (year - improvement["base_year"]) if n else 0.0
        qx_a = min(1.0, mortality_table_rate * improvement_factor * mortality["scalar"])
        wx_a = policy_value(basis["lapse"]["rates_by_policy_year"], py) if n else 0.0
        qx, wx = monthly(qx_a), monthly(wx_a)
        # FIA §3 steps 6–10: 'Surrenders are the monthly surrender rate times
        # the contracts that did not die'; maturity pays the remaining contracts 'in
        # the last month before the policy anniversary at that age'.
        deaths = n * qx
        lapses = (n - deaths) * wx
        remaining = n - deaths - lapses
        maturity = remaining if duration + 1 == (basis["maturity_age"] - age_at_issue) * 12 else 0.0
        staying = remaining - maturity
        death_payment = max(account_mid, min_mid)
        cv_mid, surrender_charge = surrender_value(account_mid, min_mid, py)
        maturity_payment = max(account_mid, min_mid) + index_mid * index_rate
        death_benefits = deaths * death_payment
        surrender_benefits = lapses * cv_mid
        maturities = maturity * maturity_payment

        # FIA §3 step 11: the fixed strategy earns the rest-of-month interest
        # and indexed credit is 'account value at the month-end × credit rate ... for the
        # contracts that stay'. Cash value is 'with the surrender charge ... of the month that follows'.
        fixed_end = fixed_mid * (1 + declared) ** ((1 - timing) / 12)
        index_end = index_mid * (1 + index_rate)
        av_end = (fixed_end + index_end) if staying else 0.0
        cv_end, _ = surrender_value(av_end, min_end if staying else 0, (duration + 1) // 12 + 1)

        # FIA §3 step 12: 'annual amount times the inflation index, divided by
        # 12, times the contracts in force'. Inflation index is 1 in first month.
        infl = (1 + cost.expense_inflation(basis)) ** (t / 12)
        maintenance = (cost.expense(basis, "maintenance", "per_policy") * infl * n
                       + cost.expense(basis, "maintenance", "account_value") * account_open * n) / 12
        # FIA §3 step 14: 'premiums less benefits, expenses, and commissions
        # net of chargebacks ... less the hedge cost and plus the hedge payoff'.
        # FIA §5: discount factor to mid-month '1.045^(−0.5 / 12)'.
        fixed_interest = n * (fixed_mid - (fixed_av if n else 0.0)) + staying * (fixed_end - fixed_mid)
        index_credit = (staying + maturity) * index_mid * index_rate
        net = -death_benefits - surrender_benefits - maturities - maintenance - hedge_cost + hedge_payoff
        df = (1 + discount) ** (-(t + timing) / 12)
        output.append(dict(
            policy_id=policy_id, scenario=projection["scenarios"]["run"], month=month,
            calendar_month=f"{year:04d}-{month_zero+1:02d}", policy_year=py,
            attained_age=age, inforce_bom=n, deaths=deaths, lapses=lapses,
            annuitizations=0.0, maturity_count=maturity, inforce_eom=staying,
            premiums=0.0, death_benefits=death_benefits, surrenders=surrender_benefits,
            surrenders_including_maturity=surrender_benefits + maturities,
            surrender_charges=lapses * surrender_charge, maturities=maturities,
            annuitization_av=0.0, partial_withdrawals=0.0, policy_fees=0.0,
            rider_fees=0.0, premium_loads=0.0, premium_bonuses=0.0, premium_tax=0.0,
            acquisition_expenses=0.0, maintenance_expenses=maintenance, premium_expenses=0.0,
            expenses=maintenance, commissions=0.0, commission_chargebacks=0.0,
            option_budget=option_budget, pv_option_budget=option_budget * df, hedge_cost=hedge_cost,
            hedge_payoff=hedge_payoff, net_cash_flow=net, discount_factor_mid=df,
            pv_net_cash_flow=net * df, pv_hedge_cost=hedge_cost * df,
            pv_hedge_payoff=hedge_payoff * df,
            qx_table=mortality_table_rate, improvement_factor=improvement_factor,
            qx_annual=qx_a, qx_monthly=qx, wx_annual=wx_a, wx_monthly=wx,
            account_value_bom=account_open * n, cash_value_bom=cv_open * n,
            account_value_at_timing=account_mid * n, account_value_eom=av_end * staying,
            cash_value_eom=cv_end * staying, account_value_per_policy_eom=av_end,
            cash_value_per_policy_bom=cv_open, cash_value_per_policy_at_timing=cv_mid,
            cash_value_per_policy_eom=cv_end,
            # Raw detail retains the floor if BOM contracts exist but none stay.
            # The per-survivor amount and all in-force balances remain zero.
            cash_value_per_policy_eom_detail=cv_end if staying else min_end,
            minimum_cash_value_bom=minimum_open * n,
            minimum_cash_value_eom=min_end * staying, death_benefit_per_policy=death_payment,
            maturity_benefit_per_policy=maturity_payment,
            declared_rate_FIXED=declared if n else 0.0, credited_rate_INDEX=index_rate,
            index_credit_INDEX=index_credit, fixed_interest_FIXED=fixed_interest,
            interest_credited=index_credit + fixed_interest,
            av_released_deaths=deaths * account_mid, av_released_surrenders=lapses * account_mid,
            av_released_maturities=maturity * (account_mid + index_mid * index_rate),
            av_INDEX=index_end * staying, av_FIXED=fixed_end * staying,
        ))
        index_av, fixed_av, minimum, n = index_end, fixed_end, min_end, staying
    return output


def write(policy_id):
    results = annuity(policy_id)
    target = HERE / f"{policy_id}.csv"
    provisional = target.with_suffix(".csv.tmp")
    with provisional.open("w", newline="", encoding="utf-8") as file:
        writer = csv.DictWriter(file, fieldnames=results[0], lineterminator="\n")
        writer.writeheader()
        writer.writerows(results)
    provisional.replace(target)
    print(f"{target} ({len(results)} months)")
