"""Single-path expected-value projection, with reconciled output definitions."""
import argparse
import csv
from datetime import date
from pathlib import Path

import yaml
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[2]))  # check/, for _lib
from _lib import costitems as cost  # noqa: E402


def read(root, name):
    return yaml.safe_load((root / name).read_text(encoding="utf-8"))


def rows(root, name):
    with (root / name).open(encoding="utf-8", newline="") as stream:
        return list(csv.DictReader(stream))


def run(root, name):
    projection = read(root, "projection.yaml")
    line = next(x for x in projection["lines_of_business"] if x["name"] == name)
    basis = read(root, line["assumptions"])
    ul = basis["indexed_universal_life"]
    fixed, indexed = basis["indexed_universal_life"]["strategies"]
    policy, = rows(root, line["inforce"])
    treaties = read(root, line["reinsurance"])["treaties"] if "reinsurance" in line else []
    treaty = treaties[0] if treaties else {}
    charges = ul["charges"]
    expenses = dict(per_policy=cost.expense(basis, "maintenance", "per_policy"), inflation=cost.expense_inflation(basis),
                    premium=cost.expense(basis, "maintenance", "premium"), av=cost.expense(basis, "maintenance", "account_value"),
                    premium_tax=cost.premium_tax(basis))
    comm_rates = dict(up_to=cost.commission(basis, "premium_up_to_target", "all", []),
                      excess=cost.commission(basis, "premium_excess_of_target", "all", []),
                      renewal_av=cost.commission(basis, "account_value", "renewal", []))
    guarantees = charges.get("guaranteed", {})
    issue = date.fromisoformat(policy["issue_date"])
    val = date.fromisoformat(projection["valuation_date"])
    elapsed = (val.year - issue.year) * 12 + val.month - issue.month + 1
    issue_age, face = int(policy["issue_age"]), float(policy["face"])
    initial_face = face
    n = float(policy["policy_count"])
    f, i = map(float, policy["strategy_values"].split("|"))
    fixed_split = f / (f + i)
    current_fixed, current_credit = (
        map(float, policy["strategy_current_rates"].split("|"))
        if policy.get("strategy_current_rates") else (None, None)
    )
    loan = float(policy.get("loan_balance", 0))
    loan_rate = float(policy.get("loan_rate", 0))
    target = float(policy["target_premium"])
    # §3.15: "split each policy year's premium at the target premium."
    # Count planned premiums per payer, before applying premium persistency.
    mode_months = 3 if policy["premium_mode"] == "quarterly" else 1
    done_in_year = (elapsed % 12 + mode_months - 1) // mode_months
    prior_share = ul.get("premium_persistency_by_policy_year", [1])
    premium_ytd = float(policy["modal_premium"]) * done_in_year
    cft = projection["cash_flow_timing"]
    disc = basis["discount_rate"]

    def series(values, y):
        return values[min(y - 1, len(values) - 1)]

    def rates(source):
        if not source:
            return lambda y: 0.0
        values = {int(x["policy_year"]): float(x["rate"]) for x in rows(root, source)
                  if int(x["issue_age"]) == issue_age}
        return lambda y: values[y]

    mortality = rates(basis["mortality"]["table"])
    coi = rates(ul["coi"]["table"])
    maximum_coi = rates(ul["coi"].get("guaranteed_table"))
    sc = rates(ul.get("surrender_charge_per_1000", {}).get("table"))
    yrt_rates = rates(treaty.get("rates", {}).get("table"))
    sc_face = float(policy.get("surrender_charge_face", initial_face))
    sg = ul.get("secondary_guarantees", [{}])[0]
    # §3.5: Rebuild premiums after persistency, with no pre-valuation withdrawals.
    guarantee_paid = (sum(float(policy["modal_premium"]) * series(prior_share, past // 12 + 1)
                          for past in range(0, elapsed, mode_months)) if sg else 0)
    guarantee_due = min(elapsed, max(0, (sg.get("to_age", 0) - issue_age) * 12)) / 12 * sg.get("specified_premium_annual", 0)
    guarantee_alive = bool(sg)
    result = []
    for month in range(1, 12 * projection["horizon_years"] + 1):
        duration = elapsed + month - 1
        y, m = duration // 12 + 1, duration % 12
        av = f + i
        opening_cash = max(0, av - sc_face * sc(y) / 1000)

        # §3.1–2: rate set at anniversary, and "scheduled premium ... times the share of policies paying."
        declared = current_fixed if duration // 12 == elapsed // 12 and current_fixed is not None else series(fixed["declared_rate_by_policy_year"], y)
        due = m % mode_months == 0 and y <= int(policy["pay_years"])
        premium = float(policy["modal_premium"]) * series(ul.get("premium_persistency_by_policy_year", [1]), y) if due else 0
        load = premium * series(charges["premium_load_by_policy_year"], y)
        net = premium - load
        f_after, i_after = f + net * fixed_split, i + net * (1 - fixed_split)

        # §3.3–7: "death benefit / ... − account value"; withdrawal "at most the cash value
        # at the start of the month less the loan balance"; deductions "in proportion to their values."
        def death_benefit(value):
            return max(value, face + (value if policy["db_option"] == "B" else 0))

        nar = max(0, death_benefit(av) / (1 + ul["nar_discount_rate"]) ** (1 / 12) - av)
        coi_charge = nar / 1000 * min(coi(y), maximum_coi(y) if ul["coi"].get("guaranteed_table") else coi(y)) / 12
        withdrawal = min(av * series(ul.get("partial_withdrawal_by_policy_year", [0]), y) / 12,
                         max(0, opening_cash - loan))
        fee = min(charges["policy_fee_monthly"], guarantees.get("policy_fee_monthly", float("inf")))
        per_face = face * series(charges["per_1000_face_monthly_by_policy_year"], y) / 1000
        av_charge = av * min(charges["pct_of_av_annual"], guarantees.get("pct_of_av_annual", float("inf"))) / 12
        total = f_after + i_after
        deductions = coi_charge + withdrawal + fee + per_face + av_charge
        cut = min(1, total / deductions) if deductions else 1
        coi_charge, withdrawal, fee, per_face, av_charge = (x * cut for x in (coi_charge, withdrawal, fee, per_face, av_charge))
        remaining = max(0, 1 - deductions / total) if total else 0
        f_after, i_after = f_after * remaining, i_after * remaining
        fixed_factor = (1 + declared) ** (1 / 12)
        av_timing = f_after * fixed_factor ** cft + i_after

        # §3.6 and §6: "A participating loan stays in the strategies" and loan balance "grown at the loan rate."
        # Keep the documented timing rather than reproducing the engine's opening-balance netting.
        loan_at_timing = loan * (1 + loan_rate) ** (cft / 12)
        loan_end = loan * (1 + loan_rate) ** (1 / 12)
        # §3.5: "Without catching up, a failed test loses the guarantee for good."
        guarantee_paid += premium - withdrawal
        if issue_age + y - 1 < sg.get("to_age", -1):
            guarantee_due += sg.get("specified_premium_annual", 0) / 12
        guarantee_alive = guarantee_alive and issue_age + y - 1 < sg.get("to_age", -1) and guarantee_paid >= guarantee_due

        # §3.9–13: "Surrenders are the monthly lapse rate times the policies that did not die";
        # exhausted policies left after exits receive nothing; maturities follow deaths and surrenders.
        q = 1 - (1 - mortality(y)) ** (1 / 12)
        w = 1 - (1 - series(basis["lapse"]["rates_by_policy_year"], y)) ** (1 / 12)
        death_count = n * q
        ordinary = (n - death_count) * w
        default = n - death_count - ordinary if not av_timing and not guarantee_alive else 0
        if 0 < av_timing <= loan_at_timing:
            ordinary = n - death_count
        surrender_charge = sc_face * sc(y) / 1000
        surrender_gross = max(0, av_timing - surrender_charge)
        death_gross = death_benefit(av_timing)
        # §3.1 index credits: "Every parameter is read at the policy year the term starts in."
        term_end = (duration + 1) % indexed["term_months"] == 0
        term_credit = max(indexed.get("floor", 0),
                          current_credit if duration // 12 == elapsed // 12 and current_credit is not None
                          else series(indexed["credit_by_policy_year"], y)) if term_end else 0
        maturity_count = n - death_count - ordinary - default if m == 11 and issue_age + y == ul["maturity_age"] else 0
        maturity_gross = av_timing + i_after * term_credit
        next_count = n - death_count - ordinary - default - maturity_count

        # §3.6: "A policy leaving repays its balance from what it is paid, and the rest is written off."
        buys = [(death_count, death_gross), (ordinary, surrender_gross), (maturity_count, maturity_gross), (default, 0)]
        repayments = sum(count * min(loan_at_timing, benefit) for count, benefit in buys)
        writeoffs = sum(count * max(0, loan_at_timing - benefit) for count, benefit in buys)

        # §3.14: "An index strategy whose term ends this month is credited its term rate on its month-end value."
        f_new, i_new = f_after * fixed_factor, i_after * (1 + term_credit)
        av_new = f_new + i_new
        # §3: "cash value ... less the surrender charge of the month that follows, at least zero."
        cv_new = max(0, av_new - sc_face * sc((duration + 1) // 12 + 1) / 1000)

        # §3.15: "Expenses and commissions ... on the policies and account value at the start
        # of the month and on the month's premium"; "split each policy year's premium at the target premium."
        if m == 0:
            premium_ytd = 0
        planned = float(policy["modal_premium"]) if due else 0
        share = series(prior_share, y)
        within = min(planned, max(0, target - premium_ytd)) * share
        premium_ytd += planned
        infl = (1 + expenses["inflation"]) ** ((month - 1) / 12)
        maintenance = n * (expenses["per_policy"] * infl / 12 + av * expenses["av"] / 12)
        premium_expenses = n * premium * expenses["premium"]
        tax = n * premium * expenses["premium_tax"]
        commission = n * (within * series(comm_rates["up_to"], y) +
                          (premium - within) * series(comm_rates["excess"], y) +
                          av * series(comm_rates["renewal_av"], y) / 12)

        # §3.16: "net cash flow is premiums, less death benefits, surrenders, partial withdrawals,
        # maturities, rider claims, expenses, and commissions"; "discounted from the cash flow timing."
        death_benefits = death_count * death_gross
        maturity_benefits = maturity_count * maturity_gross
        surrender_total = ordinary * surrender_gross + n * withdrawal + maturity_benefits
        gross = n * premium - death_benefits - surrender_total - maintenance - premium_expenses - tax - commission + repayments
        df = (1 + disc) ** (-(month - 1 + cft) / 12)
        # The treaty applies the same gross BOM layer to opening exposure and deaths.
        ceded_exposure = max(0, death_benefit(av) - treaty["excess_of_retention"]) if treaty else 0
        ceded_premiums = n * ceded_exposure * yrt_rates(y) / 12000
        ceded_deaths = death_count * ceded_exposure
        retained = gross - ceded_premiums + ceded_deaths
        result.append(dict(
            id=policy["id"], month=month, policy_year=y, attained_age=issue_age + y - 1,
            inforce_bom=n, deaths=death_count, lapses=ordinary + default, default_lapses=default,
            maturities=maturity_count, inforce_eom=next_count, qx_monthly=q if n else 0, wx_monthly=w if n else 0,
            face_amount=face if n else 0, premiums=n * premium, front_end_loads=n * load,
            av_premiums=n*premium, premium_bonuses=0, av_deficit_repaid=0, av_transfers=0,
            av_released_deaths=death_count*av_timing, av_released_surrenders=ordinary*av_timing,
            av_released_maturities=maturity_benefits, av_released_lapses=default*av_timing,
            av_partial_withdrawals=n*withdrawal,
            coi_charges=n * coi_charge, policy_fees=n * fee, per_1000_charges=n * per_face,
            av_charges=n * av_charge, partial_withdrawals=n * withdrawal,
            net_amount_at_risk=nar if n else 0, death_benefit_per_policy=death_gross if n else 0,
            death_benefit_per_policy_bom=death_benefit(av) if n else 0,
            death_benefits=death_benefits, surrenders=surrender_total,
            ordinary_surrender_benefits=ordinary * surrender_gross,
            surrender_charges=ordinary * min(av_timing, surrender_charge),
            maturity_benefits=maturity_benefits, maintenance_expenses=maintenance, premium_expenses=premium_expenses,
            acquisition_expenses=0, premium_tax=tax, expenses=maintenance + premium_expenses + tax, commissions=commission, chargebacks=0,
            option_budget=0, rider_premiums=0, rider_claims=0, credited_rate_FIXED=declared,
            credited_rate_INDEX=term_credit, fixed_interest=next_count * (f_new - f_after)
            + (n - next_count) * f_after * (fixed_factor ** cft - 1),
            index_credits=(next_count + maturity_count) * i_after * term_credit, av_FIXED=next_count * f_new,
            av_INDEX=next_count * i_new, account_value_bom=n * av, account_value_eom=next_count * av_new,
            cash_value_per_policy_at_timing=surrender_gross if n else 0,
            cash_value_per_policy_eom=cv_new if next_count else 0, cash_value_eom=next_count * cv_new,
            loan_balance_bom=n * loan, loan_balance_eom=next_count * loan_end,
            loan_interest=n * (loan_at_timing - loan) + next_count * (loan_end - loan_at_timing), loan_repayments=repayments, loan_writeoffs=writeoffs,
            guarantee_inforce=next_count if guarantee_alive else 0, guarantee_cost=0,
            guarantee_paid=guarantee_paid if sg and n else 0, guarantee_due=guarantee_due if sg and n else 0,
            sg_spec_pass=float(bool(n and guarantee_alive)), guaranteed_zero_av_inforce=0,
            guarantee_cost_coi=0, guarantee_cost_fees=0, guarantee_cost_net_of_repayment=0,
            av_exhausted=0, holding_guarantee=0, coi_charges_guaranteed=n*nar*maximum_coi(y)/12000,
            policy_fees_guaranteed=n*guarantees.get("policy_fee_monthly", 0),
            me_fees_guaranteed=n*av*guarantees.get("pct_of_av_annual", 0)/12,
            charges_capped=int(bool(n and (guarantees.get("policy_fee_monthly", float("inf"))
                                                 < charges["policy_fee_monthly"]))),
            ceded_premiums=0, yrt_premiums=ceded_premiums, ceded_death_benefits=ceded_deaths,
            ceded_nar_bom=n*ceded_exposure,
            net_cash_flow=gross, retained_net_cash_flow=retained,
            discount_factor_mid=df, pv_net_cash_flow=gross * df,
        ))
        n, f, i, loan = next_count, f_new, i_new, loan_end

    # §4: "present value of future ... less premiums, at the discount rate, with no floor."
    future_pv = 0
    for r in reversed(result):
        r["pv_projection_reserve"] = future_pv * (1 + disc) ** (r["month"] / 12)
        r["av_projection_reserve"] = r["account_value_eom"]
        r["cv_projection_reserve"] = r["cash_value_eom"]
        future_pv -= r["pv_net_cash_flow"]
    return result


def main(name):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    result = run(args.directory, name)
    with args.output.open("w", encoding="utf-8", newline="") as stream:
        writer = csv.DictWriter(stream, result[0], lineterminator="\n")
        writer.writeheader()
        writer.writerows(result)
