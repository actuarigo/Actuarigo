"""Independent monthly endowment calculation, based on docs/actuarial/products/endowment.md."""
import argparse
import csv
from datetime import date
from pathlib import Path

import yaml
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[2]))  # check/, for _lib
from _lib import costitems as cost  # noqa: E402


def read_yaml(path):
    return yaml.safe_load(path.read_text(encoding="utf-8"))


def read_csv(path):
    with path.open(newline="", encoding="utf-8") as handle:
        return list(csv.DictReader(line for line in handle if not line.startswith("#")))


def year_value(schedule, year):
    # §2.2: "A schedule by policy year repeats its last value".
    return schedule[min(year, len(schedule)) - 1] if schedule and year > 0 else 0.0


def monthly(rate):
    # §3: "1 − (1 − annual rate)^(1/12)".
    return 1 - (1 - min(1, max(0, rate))) ** (1 / 12)


def split_loan(count, benefit, loan):
    # §3.4: "payment is made net of the balance, up to what the policy is paid,
    # and the rest is written off."
    recovery = min(benefit, loan)
    return count * (benefit - recovery), count * recovery, count * (loan - recovery)


def project(model_file, expected_id):
    root = model_file.parent
    model = read_yaml(model_file)
    line, = model["lines_of_business"]
    layout = read_yaml(root / line["inforce_layout"])
    raw, = read_csv(root / line["inforce"])
    pol = {key: raw[spec["column"]] for key, spec in layout["fields"].items()}
    assert pol["id"] == expected_id
    a = read_yaml(root / line["assumptions"])
    endowment = a.get("endowment", {})
    survival_shares = {row["policy_year"]: row["pct_of_face"] for row in endowment.get("survival_benefits", [])}
    cv = a.get("cash_values", {}).get("pct_of_face", {})
    lapse = a["lapse"]["rates_by_policy_year"]
    expense = dict(per_policy=cost.expense(a, "maintenance", "per_policy"), inflation=cost.expense_inflation(a),
                   premium=cost.expense(a, "maintenance", "premium"), acq_premium=cost.expense(a, "acquisition", "premium"))
    comm = dict(first=cost.commission(a, "premium", "first"), renewal=cost.commission(a, "premium", "renewal", []))
    mort = a["mortality"]
    q_table = {(int(row["issue_age"]), int(row["policy_year"])): float(row["rate"])
               for row in read_csv(root / mort["table"])
               if row["sex"] == pol["sex"] and row["smoker"] == {"nonsmoker": "NS", "smoker": "SM", "": ""}[pol["smoker"]]}
    treaty, yrt_rates = None, None
    if "reinsurance" in line:
        treaty_file = root / line["reinsurance"]
        treaty, = read_yaml(treaty_file)["treaties"]
        yrt_rates = {(int(row["issue_age"]), int(row["policy_year"])): float(row["rate"])
                     for row in read_csv(treaty_file.parent / treaty["rates"]["table"])}
    issue = date.fromisoformat(pol["issue_date"])
    val = date.fromisoformat(str(model["valuation_date"]))
    age = int(pol["issue_age"])
    timing = model["cash_flow_timing"]
    interest = a["discount_rate"]
    # §2.1: "Issue date | Moved to the first of its month"; valuation date is after that day's transactions.
    elapsed = (val.year - issue.year) * 12 + val.month - issue.month + 1
    end = 12 * min(int(pol.get("coverage_years") or 121 - age),
                   int(pol.get("coverage_to_age") or 121) - age)
    count, face = float(pol["policy_count"]), float(pol["face"])
    growth, loan = float(pol.get("face_growth") or 0), float(pol.get("loan_balance") or 0)
    loan_rate = float(pol.get("loan_rate") or 0)
    premium = float(pol["modal_premium"])
    frequency = {"monthly": 12, "quarterly": 4, "semiannual": 2, "annual": 1, "single": 0}[pol["premium_mode"]]
    grading = [float(value) for value in pol.get("graded_pcts", "").split("|") if value]
    rop_years = int(pol.get("rop_years") or 0) if pol.get("rop") == "Y" else 0
    rop_rate = float(pol.get("rop_interest") or 0)
    growth_month = (1 + growth) ** (1 / 12)
    survival_paid = sum(share * face * growth_month ** (12 * year - elapsed)
                        for year, share in survival_shares.items() if 12 * year <= elapsed)
    shares_paid = sum(share for year, share in survival_shares.items() if 12 * year <= elapsed)
    rows = []

    def due(pm):
        # §3 step 1: "every 12, 6, 3 or 1 policy months from issue ... A single premium falls due only at issue."
        return (pm <= 12 * int(pol["pay_years"]) and (pm - 1) % (12 // frequency) == 0) if frequency else pm == 1

    def cash_value(completed, current_face):
        # §3.1: "share at the last year-end + months into the policy year / 12 ×
        # (share at the next year-end − share at the last year-end)" and "zero from the end of the term."
        if completed <= 0 or completed >= end:
            return 0.0
        y = (completed - 1) // 12 + 1
        schedule = cv.get("by_policy_year", [])
        if not cv.get("interpolate"):
            return year_value(schedule, y) * current_face
        earlier, later = year_value(schedule, y - 1), year_value(schedule, y)
        return (earlier + ((completed - 1) % 12 + 1) / 12 * (later - earlier)) * current_face

    old_face = face
    # Cash values use the face at the point valued (new face at the boundary).
    last_cash = cash_value(elapsed, face * growth_month)
    for m in range(1, 12 * model["horizon_years"] + 1):
        pm = elapsed + m
        year, inside = (pm - 1) // 12 + 1, (pm - 1) % 12
        calendar_year = val.year + (val.month + m - 1) // 12
        # §3: "Each cash flow is discounted from that point at the discount rate."
        df = (1 + interest) ** (-(m - 1 + timing) / 12)
        attained = age + year - 1
        improvement = mort["improvement"]
        qx_table = q_table[(age, year)]
        improve = (1 - improvement["rate"]) ** (calendar_year - improvement["base_year"])
        qx = min(1, max(0, qx_table * mort["scalar"] * improve))
        q = monthly(qx)
        diagnostics = dict(policy_year=year, qx_table=qx_table, improvement_factor=improve,
                           qx_annual=qx, qx_monthly=q, wx_base=year_value(lapse, year))
        if pm > end:
            row = dict.fromkeys(rows[0], 0.0)
            row.update(month=m, policy_id=expected_id, policy_month=pm, attained_age=attained,
                       discount_factor_mid=df, **diagnostics)
            rows.append(row)
            continue
        # §3.2: "Face growth and a face schedule change the face before any of these."
        face = old_face * (1 + growth) ** (1 / 12)
        final = pm == end
        w = monthly(year_value(lapse, year))
        # §3 steps 1–2: "policies in force at the start ... pay"; lapses apply to those that did not die.
        premiums = count * premium if due(pm) else 0.0
        deaths = count * q
        eom_cash = cash_value(pm, face * growth_month)
        lapse_cash = (1 - timing) * last_cash + timing * eom_cash  # §3 step 4.
        # §3.4: "The balance on each policy grows at the loan rate ... if the balance
        # reaches the cash value, the policies that do not die lapse that month".
        loan_at_flow = loan * (1 + loan_rate) ** (timing / 12)
        forced = loan_at_flow > 0 and loan_at_flow >= lapse_cash
        lapses = 0.0 if final else (count - deaths) * (1.0 if forced else w)
        survivors = count - deaths - lapses
        matured = survivors if final else 0.0
        # §3.2: "face × (1 − shares of face paid as survival benefits so far)";
        # graded or accumulated premiums replace base. With both, use greater.
        death_face = face * (1 - shares_paid) if endowment.get("face_after_survival_benefit") == "reduced" else face
        grade = grading[year - 1] if year <= len(grading) else 1.0
        prior_rop = sum(premium * (1 + rop_rate) ** ((pm - previous) / 12)
                        for previous in range(1, pm) if due(previous))
        accrual_rop = (prior_rop + (premium if due(pm) else 0)) * (1 + rop_rate) ** (0.5 / 12)

        def death_benefit(rop):
            if endowment.get("death_benefit") == "none":
                return 0.0
            graded = death_face * grade
            if year > rop_years:
                return graded
            rop_net = max(0.0, rop - survival_paid)
            return max(graded, rop_net) if grading else rop_net

        death_pp, death_bom = death_benefit(accrual_rop), death_benefit(prior_rop)
        # §3 steps 5–6: survival and maturity use face and those still in force after decrements.
        surv_pp = survival_shares.get(year, 0.0) * face if inside == 11 and not final else 0.0
        mat_pp = endowment.get("maturity_pct_of_face", 1.0) * face if final else 0.0
        death_net, death_repaid, death_off = split_loan(deaths, death_pp, loan_at_flow)
        lapse_net, lapse_repaid, lapse_off = split_loan(lapses, lapse_cash, loan_at_flow)
        mat_net, mat_repaid, mat_off = split_loan(matured, mat_pp, loan_at_flow)
        # §3.4 leaves the loan accrual boundary open. Survival repayment
        # reduces the balance after full-month accrual on continuing policies.
        loan_before_survival = loan_at_flow * (1 + loan_rate) ** ((1 - timing) / 12)
        survival_repaid_pp = min(surv_pp, loan_before_survival)
        survival_repaid = survival_repaid_pp * survivors
        survival_net = (surv_pp - survival_repaid_pp) * survivors
        if surv_pp:
            survival_paid += surv_pp
            shares_paid += survival_shares[year]
        stay = survivors - matured
        loan_bom = loan * count
        loan_interest = count * (loan_at_flow - loan) + stay * (loan_before_survival - loan_at_flow)
        loan = (loan_before_survival - survival_repaid_pp) if stay else 0.0
        # §3 step 7: "maintenance: the annual amount per policy times the inflation index, divided by 12".
        maintenance = count * expense["per_policy"] * (1 + expense["inflation"]) ** ((m - 1) / 12) / 12
        premium_expense = premiums * expense["premium"]
        acquisition = premiums * expense["acq_premium"] if year == 1 else 0.0
        commissions = premiums * (comm["first"] if year == 1 else year_value(comm["renewal"], year - 1))
        # §3: "Survival benefits and maturity benefits are reported as maturities, inside surrenders."
        gross_surrenders = lapses * lapse_cash + survivors * surv_pp + matured * mat_pp
        net_surrenders = lapse_net + survival_net + mat_net
        total_expenses = maintenance + acquisition + premium_expense
        # §3 step 8: "net cash flow is premiums, less death benefits, lapse payments,
        # survival benefits, maturity benefits, expenses and commissions".
        net_cf = premiums - death_net - net_surrenders - total_expenses - commissions
        ceded_face = ceded_claims = ceded_premiums = 0.0
        if treaty:
            # §1 names YRT. Use gross pre-premium death benefit at BOM.
            # Arithmetic and input evidence in ASSUMED.md.
            ceded_face = max(0, death_bom - treaty["excess_of_retention"])
            ceded_claims = deaths * ceded_face
            ceded_premiums = count * ceded_face * yrt_rates[(age, year)] * treaty["rates"]["scalar"] / 12000
        rows.append(dict(
            policy_id=expected_id, month=m, policy_month=pm, attained_age=attained, inforce_bom=count,
            inforce_eom=stay, deaths=deaths, lapses=lapses, maturity_count=matured,
            wx_monthly=0.0 if final else (1.0 if forced else w), **diagnostics,
            face_per_policy=face, premiums=premiums, death_benefit_per_policy=death_pp,
            death_benefit_per_policy_bom=death_bom,
            death_benefits=death_net, gross_death_benefits=deaths * death_pp,
            lapse_payment=lapse_net, lapse_cash_value_per_policy=lapse_cash,
            maturities=survival_net + mat_net, maturity_benefits=mat_net, survival_benefits=survival_net,
            gross_survival_benefits=surv_pp * survivors, gross_maturity_benefits=mat_pp * matured,
            surrenders=net_surrenders, gross_surrenders=gross_surrenders,
            cash_value_per_policy_bom=last_cash, cash_value_per_policy_eom=eom_cash,
            cash_value_inforce_eom=stay * eom_cash,
            maintenance_expenses=maintenance, premium_expenses=premium_expense, acquisition_expenses=acquisition,
            expenses=total_expenses, commissions=commissions,
            commissions_upfront=commissions if year == 1 else 0.0,
            commissions_trail=commissions if year > 1 else 0.0,
            overloan_lapses=lapses if forced and not final else 0.0, loan_balance_per_policy_eom=loan,
            loan_balance_bom=loan_bom, loan_interest_accrued=loan_interest,
            loan_balance_eom=stay * loan, loan_repayment_death=death_repaid, loan_repayment_lapse=lapse_repaid,
            loan_repayment_maturity=mat_repaid, loan_repayment_survival=survival_repaid,
            loan_repayment=death_repaid + lapse_repaid + mat_repaid + survival_repaid,
            loan_writeoff=death_off + lapse_off + mat_off,
            ceded_death_benefits=ceded_claims, ceded_premiums=ceded_premiums,
            ceded_nar_per_policy=ceded_face, ceded_nar_bom=count * ceded_face,
            ceded_share=ceded_face / death_bom if death_bom else 0.0,
            ceded_net_effect=ceded_claims - ceded_premiums,
            discount_factor_mid=df, net_cash_flow=net_cf, pv_net_cash_flow=net_cf * df,
            net_of_reinsurance_cash_flow=net_cf + ceded_claims - ceded_premiums,
        ))
        count, old_face, last_cash = stay, face, eom_cash
    # §4 "present value of future benefits, expenses and commissions less premiums,
    # at the discount rate, with no floor"; restate PV at each beginning/end of month.
    future_pv = 0.0
    for row in reversed(rows):
        m = row["month"]
        row["discount_factor_bom"] = (1 + interest) ** (-(m - 1) / 12)
        row["discount_factor_eom"] = (1 + interest) ** (-m / 12)
        row["projection_reserve_eom"] = -future_pv * (1 + interest) ** (m / 12)
        future_pv += row["pv_net_cash_flow"]
        row["projection_reserve_bom"] = -future_pv * (1 + interest) ** ((m - 1) / 12)
    return rows


def cli(expected_id):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("projection", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    rows = project(args.projection, expected_id)
    with args.output.open("w", newline="", encoding="utf-8") as handle:
        writer = csv.DictWriter(handle, fieldnames=rows[0], lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
