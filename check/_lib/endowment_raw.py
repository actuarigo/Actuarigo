"""Endowment assumptions and net outgo from shipped YAML and raw cells."""
from pathlib import Path
import csv
import yaml


def load(path):
    path = Path(path)
    local = yaml.safe_load(path.read_text())
    if not local.get("extends"):
        return local
    parent = load(path.parent / local.pop("extends"))
    for key, value in local.items():
        if isinstance(value, dict) and isinstance(parent.get(key), dict):
            parent[key].update(value)
        else:
            parent[key] = value
    return parent


def rule(value, mp):
    if not isinstance(value, list) or not value or not isinstance(value[0], dict) or "value" not in value[0]:
        return value
    for entry in value:
        matches = True
        for key, target in entry.items():
            if key == "value":
                continue
            actual = mp["plan_code"] if key == "plan" else int(mp["issue_age"]) if key == "issue_age" else mp[key]
            if key == "issue_age" and isinstance(target, list):
                matches &= target[0] <= actual <= target[1]
            elif isinstance(target, list):
                matches &= actual in target
            else:
                matches &= actual == target
        if matches:
            return entry["value"]
    raise AssertionError(f"no raw assumption rule for {mp['id']}")


def outgo(row):
    return (row["death_benefits"] + row["surrenders"] + row.get("expenses", 0.0)
            + row.get("commissions", 0.0) + row.get("dividends_cash", 0.0)
            + row.get("new_loans", 0.0) - row.get("loan_netting", 0.0) - row["premiums"])


def par_rows(mp, basis, base_rows, model, start_duration, timing):
    """Project the participating endowment layer from raw scale and raw base rows.

    All cohort balances here are aggregate amounts. Exits get their share at
    the in-month time; the annual declaration belongs to survivors.
    """
    import math
    block = basis["dividends"]
    def table(name, keys):
        path = Path(model) / block[name]["table"]
        return {tuple(int(r[k]) for k in keys): float(r["rate"]) for r in csv.DictReader(open(path))}
    scale = table("scale", ("issue_age", "policy_year"))
    pua_scale = table("pua_scale", ("issue_age", "policy_year"))
    purchase = table("pua_purchase_rate", ("attained_age",))
    cv_table = table("pua_cash_value_rate", ("attained_age",))
    scalar = rule(block["dividend_scale_scalar"], mp)
    acc_rate = block["accumulation_rate"]
    factor = (1 + acc_rate) ** (1 / 12)
    x, face = int(mp["issue_age"]), float(mp["face"])
    option = mp["dividend_option"] or "pua"
    units = float(mp["policy_count"])
    pua = units * float(mp["pua_face"] or 0)
    acc = units * float(mp["dividend_accumulations"] or 0)
    credit = units * float(mp["premium_credit"] or 0)
    held = 0.0
    terminal = block["terminal_dividend_per_1000_by_policy_year"]
    result = []
    for t, base in enumerate(base_rows):
        row = dict(base)
        m = start_duration + t
        py = m // 12 + 1
        start = row["inforce_bom"]
        deaths, lapses = row["deaths"], row["lapses"]
        survivors = start - deaths - lapses
        maturity = row["matured_policies"]
        terminal_per = (terminal[min(py - 1, len(terminal) - 1)] * face / 1000 * scalar
                        if py >= block["terminal_dividend_from_year"] else 0.0)
        pua_bom = pua
        acc_start = acc
        def cv_at(month):
            age, rem = x + month // 12, month % 12
            return ((12 - rem) * cv_table[(age,)] + rem * cv_table[(age + 1,)]) / 12
        cv0 = cv_at(m)
        cv1 = cv_at(m + 1)
        cv_tau = (1 - timing) * cv0 + timing * cv1
        acc_tau = acc * factor ** timing
        exit_share = (deaths + lapses) / start if start else 0
        pua_death = pua * deaths / start if start else 0
        pua_surrender = pua * lapses / start * cv_tau if start else 0
        acc_death = acc_tau * deaths / start if start else 0
        acc_surrender = acc_tau * lapses / start if start else 0
        reduction = min(credit / start, float(mp["modal_premium"])) * start if start and row["premiums"] else 0.0
        credit -= reduction
        row["premiums"] -= reduction
        credit_exit = credit * exit_share
        pua *= 1 - exit_share
        acc = acc_tau * (1 - exit_share)
        credit *= 1 - exit_share
        if block.get("premium_credit_on_exit", "refund") == "next_anniversary":
            held += credit_exit
            cash = 0.0
        else:
            cash = credit_exit
        dividend = to_pua = to_acc = bought = 0.0
        mat_pua = mat_acc = mat_td = 0.0
        if (m + 1) % 12 == 0:
            cash += credit + held
            credit = 0.0
            held = 0.0
            if py >= block["first_dividend_year"]:
                per = scale[(x, py)] * face / 1000 * scalar
                per += (pua / survivors * pua_scale[(x, py)] / 1000 * scalar) if survivors else 0.0
                dividend = survivors * per
                if maturity:
                    cash += dividend
                elif option == "cash":
                    cash += dividend
                elif option == "pua":
                    to_pua = dividend
                    bought = dividend / purchase[(x + py,)]
                    pua += bought
                elif option == "accumulate":
                    to_acc = dividend
                    acc += dividend
                elif option == "premium_reduction":
                    credit += dividend
                else:
                    raise AssertionError(f"unsupported dividend option {option}")
        if maturity:
            mat_pua, mat_acc = pua, acc
            if block.get("terminal_dividend_on_maturity") and py >= block["terminal_dividend_from_year"]:
                mat_td = maturity * terminal_per
            cash += credit + held
            pua = acc = credit = held = 0.0
        acc *= factor ** (1 - timing)
        row["death_benefits"] += pua_death + acc_death + deaths * terminal_per
        row["surrenders"] += pua_surrender + acc_surrender + lapses * terminal_per + mat_pua + mat_acc + mat_td
        row["maturities"] += mat_pua + mat_acc + mat_td
        row.update(dividends=dividend, dividends_cash=cash, dividends_to_pua=to_pua,
                   dividends_to_accumulation=to_acc, premium_reductions=reduction, pua_purchased=bought,
                   pua_face_bom=pua_bom, pua_death_benefits=pua_death,
                   pua_surrenders=pua_surrender, accumulations_eom=acc,
                   accumulation_payouts=acc_death + acc_surrender + mat_acc,
                   terminal_dividends=(deaths + lapses) * terminal_per + mat_td, cash_value_inforce_eom=row["cash_value_inforce_eom"] + pua * cv1 + acc,
                   _par_pua=pua, _par_acc=acc)
        result.append(row)
    return result
