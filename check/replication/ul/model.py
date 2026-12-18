"""Independent monthly expected-value roll-forward for starter us_ulsg only."""
import argparse
import csv
import math
from datetime import date
from functools import lru_cache
from pathlib import Path

import yaml
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[2]))  # check/, for _lib
from _lib import costitems as cost  # noqa: E402
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))  # check/replication
from starter_projection import settings as starter_settings  # noqa: E402

DEFAULT_MODEL = Path(__file__).resolve().parents[3] / "examples/starter/model/config"


def read_yaml(path):
    return yaml.safe_load(path.read_text())


def merge(a, b):
    out = dict(a)
    for k, v in b.items():
        out[k] = merge(out[k], v) if isinstance(v, dict) and isinstance(out.get(k), dict) else v
    return out


def inherited(path):
    data = read_yaml(path)
    base = data.pop("extends", None)
    return merge(inherited(path.parent / base), data) if base else data


@lru_cache(maxsize=16)
def csv_rows(path):
    with path.open(newline="", encoding="utf-8-sig") as stream:
        return tuple(csv.DictReader(row for row in stream if not row.startswith("#") and row.strip()))


def year_rate(values, year):
    # "Rates by policy year repeat their last value."
    return values[min(max(year - 1, 0), len(values) - 1)] if values else 0.0


def scalar(rules, p):
    fields = {"plan": p["plan_code"], "uw_class": p["uw_class"], "smoker": p["smoker"],
              "sex": {"F": "female", "M": "male"}[p["sex"]]}
    # "An input is ... a value that varies by a column such as plan code."
    return next(rule["value"] for rule in rules if
                all(fields[k] == v for k, v in rule.items() if k != "value"))


class SelectTable:
    def __init__(self, rows):
        self.rates = {(int(r["issue_age"]), int(r["policy_year"])): float(r["rate"]) for r in rows}
        self.min_age = min(a for a, _ in self.rates)
        self.max_age = max(a for a, _ in self.rates)
        self.last_year = max(y for _, y in self.rates)
        self.last_age = max(a + y - 1 for a, y in self.rates)

    def rate(self, age, year):
        # Input table metadata: "past last column: continue_by_attained_age".
        attained = age + year - 1
        year = min(year, self.last_year)
        row = min(max(attained - year + 1, self.min_age), self.max_age)
        while (row, year) not in self.rates and year > 1:
            year -= 1
            row = min(max(attained - year + 1, self.min_age), self.max_age)
        return self.rates[row, year]


def corridor(age):
    # "The guideline premium test factors are 2.50 to age 40, linear between
    # the published points to 1.00 at age 95, and 1.00 after."
    points = dict(zip(range(40, 76), [2.50, 2.43, 2.36, 2.29, 2.22, 2.15, 2.09, 2.03,
        1.97, 1.91, 1.85, 1.78, 1.71, 1.64, 1.57, 1.50, 1.46, 1.42, 1.38, 1.34,
        1.30, 1.28, 1.26, 1.24, 1.22, 1.20, 1.19, 1.18, 1.17, 1.16, 1.15,
        1.13, 1.11, 1.09, 1.07, 1.05]))
    return 2.5 if age < 40 else points.get(age, 1.05 if age <= 90 else max(1, 1.05 - (age - 90) * .01))


def monthly_decrement(annual):
    # "1 − (1 − annual rate)^(1/12)"
    return 1 - (1 - min(max(annual, 0), 1)) ** (1 / 12)


def project(root, policy_id):
    config = starter_settings(root)
    line = next(l for l in config["lines_of_business"] if l["name"] == "us_ulsg")
    layout = read_yaml(root / line["inforce_layout"])["fields"]
    raw = next(row for row in csv_rows(root / line["inforce"]) if row[layout["id"]["column"]] == policy_id)
    p = {k: raw[v["column"]] for k, v in layout.items()}
    basis = root / line["assumptions"]
    a = inherited(basis)
    u = a["universal_life"]
    coi_cfg, c, credit = u["coi"], u["charges"], u["crediting"]
    cap = c["guaranteed"]
    mort_cfg = a["mortality"]
    mortality = SelectTable(r for r in csv_rows(basis.parent / mort_cfg["table"])
                            if r["sex"] == p["sex"] and r["smoker"] == {"nonsmoker": "NS", "smoker": "SM", "": ""}[p["smoker"]])
    coi = SelectTable(csv_rows(basis.parent / coi_cfg["table"]))
    max_coi = SelectTable(csv_rows(basis.parent / coi_cfg["guaranteed_table"]))
    sc = SelectTable(csv_rows(basis.parent / u["surrender_charge_per_1000"]["table"]))
    scenario_file = root / config["scenarios"]["interest"]
    scenario = read_yaml(scenario_file)
    market = sorted((int(r[scenario["time"]["column"]]), float(r[credit["renewal"]["tenor"]]))
                    for r in csv_rows(scenario_file.parent / scenario["file"]["path"])
                    if r[scenario["scenario"]["column"]] == str(config["scenarios"]["run"]))

    def renewal(month):
        # "A point on the interest rate scenario ... take[s] a multiplier and a spread."
        # A sparse scenario carries the last quote forward until the next node.
        rate = next(rate for t, rate in reversed(market) if t <= month)
        return rate * credit["renewal"]["scalar"] + credit["renewal"]["spread"]

    face, av = float(p["face"]), float(p["account_value"])
    sc_face = float(p["surrender_charge_face"] or face)
    count = float(p["policy_count"] or 1)
    premium, target = float(p["modal_premium"]), float(p["target_premium"] or 0)
    mode = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}[p["premium_mode"] or "annual"]
    issue_age = int(p["issue_age"])
    issue = date.fromisoformat(p["issue_date"])
    val = config["valuation_date"]
    completed = (val.year - issue.year) * 12 + val.month - issue.month + 1
    horizon = int(config["horizon_years"] * 12)
    timing = config["cash_flow_timing"]
    maturity_age = u.get("maturity_age", coi.last_age + 1)
    term = u["secondary_guarantees"][0]
    due = term["specified_premium_annual"] / 12
    guar_paid, guar_due, lost = 0., 0., False
    comm_up, comm_excess = (cost.commission(a, on, "all", []) for on in ("premium_up_to_target", "premium_excess_of_target"))
    rate = float(p["credited_rate"] or credit["stub"]["rate"])
    paying_years = int(p["pay_years"] or 999)
    persist = scalar(u["premium_persistency_by_policy_year"], p)
    withdrawal_rates = scalar(u["partial_withdrawal_by_policy_year"], p)
    mort_scalar = scalar(mort_cfg["scalar"], p)
    coi_scalar = scalar(coi_cfg["scalar"], p)

    def scheduled(month):
        # "A premium is due on each scheduled date within the paying years and before the stop age."
        y = month // 12
        return (premium * (year_rate(persist, y + 1) if persist else 1.) if month % mode == 0
                and y < paying_years and issue_age + y < u["premium_stop_age"] else 0.)

    def guarantee(month, paid):
        nonlocal guar_paid, guar_due, lost
        # "The premiums paid are at least a flat annual specified premium, due monthly, with no interest".
        # "A guarantee that does not allow catch-up is lost for good the first time its test fails."
        # Paid remains a running memo after expiry, even when the test cannot hold.
        guar_paid += paid
        if lost or issue_age + month // 12 >= term["to_age"]:
            return False
        guar_due += due
        lost = guar_paid < guar_due
        return not lost

    # "A blank opening is rebuilt from issue on the scheduled premiums."
    for month in range(completed):
        guarantee(month, scheduled(month))

    def surrender_charge(year):
        # "Surrender charge ... per 1,000 of face by issue age and policy year".
        return sc.rates.get((min(max(issue_age, sc.min_age), sc.max_age), year), 0.) * sc_face / 1000

    def benefit(age, account):
        # "The face, or the corridor factor times the account value if greater."
        return max(face + (account if p["db_option"] == "B" else 0), corridor(age) * account)

    rows, target_used = [], sum(scheduled(m) for m in range(completed - completed % 12, completed))
    for i in range(horizon):
        month = completed + i
        year, mod = month // 12 + 1, month % 12
        age = issue_age + year - 1
        if mod == 0:
            target_used = 0.
        # "At the start of each later guarantee period the rate is reset ... to the renewal rate otherwise."
        if month % credit["guarantee_months"] == 0:
            rate = min(credit["ceiling"], max(credit["floor"], renewal(i)))
        # "A scheduled premium due this month is added, times the share of policies paying for the policy year."
        payment = scheduled(month)
        # "The premium load ... [is] taken from it"; "Each charge taken is the lesser of the current charge and its guaranteed maximum."
        load = payment * min(year_rate(c["premium_load_by_policy_year"], year),
                             year_rate(cap["premium_load_by_policy_year"], year))
        # "The partial withdrawal is the account value at the start of the month ... at most the cash value".
        surrender_fee = surrender_charge(year)
        withdrawal = max(0., min(av - surrender_fee, av * year_rate(withdrawal_rates, year) / 12))
        if p["db_option"] != "B":
            face -= withdrawal
        # "The net amount at risk per policy is death benefit at the start of the month ×
        # (1 + discount rate for the net amount at risk)^(−1/12) − account value, and not less than zero."
        db_bom = benefit(age, av)
        nar = max(0., db_bom * (1 + u["nar_discount_rate"]) ** (-1 / 12) - av)
        # "The month's charge per policy is net amount at risk × monthly rate per 1,000 / 1,000."
        coi_charge = nar * min(coi_scalar * coi.rate(issue_age, year), max_coi.rate(issue_age, year)) / 12000
        fee = min(c["policy_fee_monthly"], cap["policy_fee_monthly"])
        face_charge = face * min(year_rate(c["per_1000_face_monthly_by_policy_year"], year),
                                 year_rate(cap["per_1000_face_monthly_by_policy_year"], year)) / 1000
        av_charge = av * min(c["pct_of_av_annual"], cap["pct_of_av_annual"]) / 12
        active = guarantee(month, payment)
        # "If those deductions are at least the account value after the premium,
        # they are cut back in proportion to what is there, and the account value is zero."
        deductions = fee + face_charge + av_charge + coi_charge + withdrawal
        available = av + payment - load
        default = deductions >= available
        collect = min(1., available / deductions) if deductions else 1.
        after_charges = max(0., available - deductions)
        # "The charges a zero account value cannot cover are waived, and reported as the guarantee cost".
        guarantee_cost = (deductions - available) if (active and default) else 0.
        # "Monthly interest factor ... (1 + annual rate)^(1/12)."
        factor = (1 + rate) ** (1 / 12)
        av_mid, av_end = after_charges * factor ** timing, after_charges * factor
        # "Deaths are the policies in force times the monthly rate of death."
        q = monthly_decrement(mortality.rate(issue_age, year) * mort_scalar)
        w = monthly_decrement(year_rate(a["lapse"]["rates_by_policy_year"], year))
        deaths = count * q
        # "Surrenders are the monthly surrender rate times the policies that did not die."
        # "With no grace period, the policies in default lapse in that month and are counted with the surrenders, paid nothing."
        voluntary = (count - deaths) * w
        forced = count - deaths - voluntary if default and not active else 0.
        lapses = voluntary + forced
        # "A death is paid the death benefit ... on the account value at the cash flow timing."
        db = benefit(age, av_mid)
        # "A surrender is paid the account value at the cash flow timing, less the surrender charge ... and not less than zero."
        cv_mid = max(0., av_mid - surrender_fee)
        # "The policies still in force in the last month ... at the maturity age mature, after that month's deaths and surrenders."
        survivors = max(0., count - deaths - lapses)
        maturities = survivors if mod == 11 and age + 1 >= maturity_age else 0.
        stay = survivors - maturities
        # "The interest credited is a whole month on the policies that stay and half a month on the ... policies that die or surrender."
        interest = stay * (av_end - after_charges) + (count - stay) * (av_mid - after_charges)
        # "Maintenance per policy: the annual amount times the inflation index, divided by 12, times the policies in force."
        premiums = count * payment
        maintenance = count * (cost.expense(a, "maintenance", "per_policy") * (1 + cost.expense_inflation(a)) ** (i / 12)
                               + av * cost.expense(a, "maintenance", "account_value")) / 12
        # "Premium expense and premium tax: their shares of the month's premium".
        premium_expense = premiums * cost.expense(a, "maintenance", "premium")
        tax = premiums * cost.premium_tax(a)
        # "Acquisition: per policy and per 1,000 of face in the issue month ... and the share of premium on first-year premiums."
        acq = ((count * (cost.expense(a, "acquisition", "per_policy") + face * cost.expense(a, "acquisition", "per_1000_face") / 1000)
                if month == 0 else 0.) + (premiums * cost.expense(a, "acquisition", "premium") if year == 1 else 0.))
        # "Commissions on premium: the up-to-target rate on ... up to the target premium, and the above-target rate on the rest".
        target_payment = min(payment, max(0., target - target_used))
        target_used += payment
        premium_com = count * (target_payment * year_rate(comm_up, year) +
                               (payment - target_payment) * year_rate(comm_excess, year))
        # "Commissions on account value: one twelfth of the annual share ... the trail rate, whose first entry is for policy year 2".
        av_com = (count * av * year_rate(cost.commission(a, "account_value", "renewal", []), year - 1) / 12
                  if year >= 2 else 0.)
        # "The net cash flow is premiums, less death benefits, surrenders, partial withdrawals, maturities, expenses, and commissions".
        net = premiums - deaths * db - lapses * cv_mid - count * withdrawal * collect - maturities * av_mid
        net -= maintenance + premium_expense + tax + acq + premium_com + av_com
        # "It is discounted from the cash flow timing at the discount rate."
        discount = (1 + a["discount_rate"]) ** (-(i + timing) / 12)
        # "The cash value at a month-end is the account value then, less the surrender charge of the month that follows".
        cv_end = max(0., av_end - surrender_charge(year + (mod == 11)))
        # No policies remaining means no per-policy state is published in empty months.
        live = count > 0
        r = dict(policy_id=policy_id, month=i + 1, policy_year=year, attained_age=age,
                 inforce_bom=count, inforce_eom=stay, deaths=deaths, lapses=lapses, maturities=maturities,
                 forced_lapses=forced, premiums=premiums, front_end_loads=count * load, policy_fees=count * fee * collect,
                 per_1000_charges=count * face_charge * collect, account_value_charges=count * av_charge * collect,
                 coi_charges=count * coi_charge * collect,
                 partial_withdrawals=count * withdrawal * collect, death_benefits=deaths * db,
                 surrenders=lapses * cv_mid, surrender_charges=lapses * min(surrender_fee, av_mid),
                 maturity_benefits=maturities * av_mid, guarantee_cost=count * guarantee_cost,
                 guarantee_active=int(active and live), specified_premiums_paid=guar_paid if live else 0.,
                 specified_premiums_due=guar_due if live else 0.,
                 maintenance_expenses=maintenance, premium_expenses=premium_expense,
                 acquisition_expenses=acq, premium_tax=tax,
                 expenses=maintenance + premium_expense + acq + tax,
                 commissions=premium_com + av_com, premium_commissions=premium_com,
                 account_value_commissions=av_com, commission_chargebacks=0.,
                 net_cash_flow=net, discount_factor_mid=discount, pv_net_cash_flow=net * discount,
                 interest_credited=interest, credited_rate=rate if live else 0.,
                 account_value_bom=count * av, account_value_eom=stay * av_end,
                 account_value_per_policy_bom=av if live else 0.,
                 account_value_per_policy_at_timing=av_mid if live else 0.,
                 account_value_per_policy_eom=av_end if stay > 0 else 0.,
                 cash_value_bom=count * max(0., av - surrender_fee), cash_value_eom=stay * cv_end,
                 cash_value_per_policy_bom=max(0., av - surrender_fee) if live else 0.,
                 cash_value_per_policy_at_timing=cv_mid if live else 0.,
                 cash_value_per_policy_eom=cv_end if stay > 0 else 0.,
                 death_benefit_per_policy_bom=db_bom if live else 0.,
                 death_benefit_per_policy=db if live else 0., net_amount_at_risk=nar if live else 0.,
                 qx_monthly=q if live else 0., wx_monthly=w if live else 0.)
        rows.append(r)
        count, av = stay, av_end if stay > 0 else 0.

    # "The present value of future benefits, expenses and commissions less premiums, at the discount rate, with no floor."
    next_pv = 0.
    for r in reversed(rows):
        r["projection_pv_reserve_eom"] = next_pv * (1 + a["discount_rate"]) ** (r["month"] / 12)
        next_pv -= r["pv_net_cash_flow"]
        r["projection_pv_reserve_bom"] = next_pv * (1 + a["discount_rate"]) ** ((r["month"] - 1) / 12)
    return rows


def main(policy_id):
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("output", type=Path)
    ap.add_argument("--model", type=Path, default=DEFAULT_MODEL)
    args = ap.parse_args()
    rows = project(args.model, policy_id)
    for i, row in enumerate(rows, 1):
        assert i == row["month"]
        assert all(math.isfinite(v) for k, v in row.items() if k != "policy_id")
        assert math.isclose(row["inforce_bom"], sum(row[k] for k in
                            ("inforce_eom", "deaths", "lapses", "maturities")), rel_tol=1e-12)
        if i < len(rows):
            assert row["inforce_eom"] == rows[i]["inforce_bom"]
            assert row["account_value_eom"] == rows[i]["account_value_bom"]
            assert row["cash_value_eom"] == rows[i]["cash_value_bom"]
    with args.output.open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=list(rows[0]), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
