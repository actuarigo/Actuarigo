"""Compare a one-policy endowment with the CLI at 0.01 currency/count units."""
import argparse
import csv
import math
from pathlib import Path


def read(path):
    with path.open(encoding="utf-8", newline="") as handle:
        return list(csv.DictReader(handle))


def number(row, key):
    val = float(row[key])
    if not math.isfinite(val):
        raise ValueError(f"non-finite value for {key}: {val}")
    return val


def optional(row, key):
    return number(row, key) if key in row else 0.0


def compare(expectation, line_dir, stage, output, cash_value_dir=None):
    calc = read(expectation)
    policy = calc[0]["policy_id"]
    engine = read(line_dir / f"{policy}_cashflows.csv")
    policy_sum, = read(line_dir / "policy_summary.csv")
    reins_file = line_dir / "reinsurance_cashflows.csv"
    treaty = [r for r in read(reins_file) if r["group"] == "ALL"] if reins_file.exists() else []
    has_loan = policy == "END_RICH_01"
    if has_loan and (not treaty or "loan_netting" not in engine[0]):
        raise ValueError("rich fixture requires both loan and YRT output")
    assert policy_sum["id"] == policy
    for record_set in (calc, engine, *((treaty,) if treaty else ())):
        if [int(rec["month"]) for rec in record_set] != list(range(1, 37)):
            raise ValueError("expected exactly months 1 through 36 in order")

    comparisons = []

    def add(line, unit, month, got, want):
        delta = want - got
        comparisons.append(dict(line=line, units=unit, month=month, engine=got,
                                independent=want, delta=delta,
                                pct_of_engine=delta / abs(got) * 100 if got else "",
                                passes=abs(delta) <= (0.0000001 if unit == "rate" else 0.01)))

    base = ("premiums", "expenses", "maintenance_expenses", "premium_expenses", "acquisition_expenses",
            "commissions", "net_cash_flow", "pv_net_cash_flow", "cash_value_per_policy_eom",
            "cash_value_inforce_eom", "death_benefit_per_policy")
    extras = ("commissions_upfront", "commissions_trail", "death_benefit_per_policy_bom")
    direct = {
        "gross_death_benefits": "death_benefits", "gross_surrenders": "surrenders",
        "gross_survival_benefits": "survival_benefits", "face_per_policy": "face",
        "projection_reserve_eom": "reserve_eom",
    }
    loan_lines = {"loan_balance_eom": "loan_balance_eom", "loan_repayment": "loan_netting",
                  "loan_writeoff": "loan_write_off", "loan_balance_bom": "loan_balance_bom",
                  "loan_interest_accrued": "loan_interest_accrued"}
    count_cols = ("inforce_bom", "deaths", "lapses", "maturity_count")
    computed_zero = ("expiries", "ci_claimants", "premium_tax", "new_loans",
                     "account_value_bom", "account_value_eom", "credited_rate", "interest_credited",
                     "partial_withdrawals", "surrender_charges", "annuitizations", "annuitization_av",
                     "front_end_loads", "premium_bonuses", "annuity_payments", "loan_paid_up_conversion",
                     "yearly_risk_ceded_premiums", "yearly_risk_allowances", "yearly_risk_ceded_surrenders",
                     "yearly_risk_ceded_partial_withdrawals", "yearly_risk_ceded_maturities",
                     "yearly_risk_ceded_annuity_payments", "yearly_risk_ceded_annuitizations",
                     "yearly_risk_ceded_reserve_bom", "yearly_risk_ceded_reserve_eom",
                     "yearly_risk_modco_adjustment")
    for i, (c, e) in enumerate(zip(calc, engine), 1):
        n = lambda k: number(c, k)
        d = lambda k: number(e, k)
        opt = lambda k: optional(e, k)
        for key in base + (extras if stage == "final" else ()):
            add(key, "currency", i, d(key), n(key))
        for k, col in direct.items():
            add(k, "currency", i, d(col), n(k))
        for k, col in loan_lines.items():
            if k in c:
                add(k, "currency", i, d(col) if has_loan else 0.0, n(k))
        for k in count_cols:
            add(k, "count", i, d(k), n(k))
        add("matured_policies", "count", i, d("matured_policies"), n("maturity_count"))
        add("inforce_eom", "count", i, d("inforce_bom") - d("deaths") - d("lapses") -
            d("maturity_count") - d("expiries"), n("inforce_eom"))
        add("gross_maturity_benefits", "currency", i, d("maturities") - d("survival_benefits"),
            n("gross_maturity_benefits"))
        add("gross_lapse_payments", "currency", i, d("surrenders") - d("maturities"),
            n("gross_surrenders") - n("gross_maturity_benefits") - n("gross_survival_benefits"))
        add("gross_maturities", "currency", i, d("maturities"),
            n("gross_maturity_benefits") + n("gross_survival_benefits"))
        for k in ("qx_annual", "qx_monthly", "wx_monthly", "discount_factor_mid", "attained_age"):
            add(k, "rate" if k != "attained_age" else "age", i, d(k), n(k))
        if stage == "final":
            for k in ("policy_year", "qx_table", "improvement_factor", "wx_base",
                      "discount_factor_bom", "discount_factor_eom"):
                add(k, "age" if k == "policy_year" else "rate", i, d(k), n(k))
            add("overloan_lapses", "count", i, opt("overloan_lapses"), n("overloan_lapses"))
            add("collateral_value_eom", "currency", i, opt("collateral_value_eom"), n("loan_balance_eom"))
            add("collateral_interest", "currency", i, opt("collateral_interest"), n("loan_interest_accrued"))
        for k in computed_zero:
            if k in e:
                add(k, "count" if k in {"expiries", "ci_claimants", "annuitizations"} else "currency",
                    i, d(k), 0.0)
        add("ceded_death_benefits", "currency", i, opt("yearly_risk_ceded_death_benefits"), n("ceded_death_benefits"))
        add("yrt_premiums", "currency", i, opt("yearly_risk_yrt_premiums"), n("ceded_premiums"))
        add("ceded_nar_bom", "currency", i, opt("yearly_risk_ceded_nar_bom"),
            n("inforce_bom") * n("ceded_nar_per_policy"))
        if stage == "final":
            add("ceded_share", "rate", i, opt("yearly_risk_share"), n("ceded_share"))
        ceded_effect = number(treaty[i-1], "net_effect") if treaty else 0.0
        add("ceded_net_effect", "currency", i, ceded_effect, n("ceded_death_benefits") - n("ceded_premiums"))
        add("net_of_reinsurance_cash_flow", "currency", i, d("net_cash_flow") + ceded_effect,
            n("net_of_reinsurance_cash_flow"))
        prior_reserve = number(engine[i-2], "reserve_eom") if i > 1 else number(policy_sum, "opening_reserve")
        add("projection_reserve_bom", "currency", i, prior_reserve, n("projection_reserve_bom"))
    add("opening_cash_value", "currency", 0, number(policy_sum, "opening_cash_value_total"),
        number(calc[0], "cash_value_per_policy_bom") * number(calc[0], "inforce_bom"))
    add("end_inforce", "count", 36, number(policy_sum, "end_inforce"), number(calc[-1], "inforce_eom"))
    if cash_value_dir:
        cash_monthly = read(cash_value_dir / f"{policy}_cashflows.csv")
        cash_summary, = read(cash_value_dir / "policy_summary.csv")
        if [int(r["month"]) for r in cash_monthly] != list(range(1, 37)):
            raise ValueError("invalid cash-value reserve month sequence")
        add("cash_value_reserve_opening", "currency", 0, number(cash_summary, "opening_reserve"),
            number(calc[0], "cash_value_per_policy_bom") * number(calc[0], "inforce_bom"))
        for i, (c, e) in enumerate(zip(calc, cash_monthly), 1):
            add("cash_value_reserve_eom", "currency", i, number(e, "reserve_eom"),
                number(c, "cash_value_inforce_eom"))
    with output.open("w", newline="", encoding="utf-8") as fp:
        w = csv.DictWriter(fp, fieldnames=comparisons[0])
        w.writeheader()
        w.writerows(comparisons)

    first = {}
    for row in comparisons:
        if not row["passes"]:
            first.setdefault(row["line"], row)
    for k, fail in first.items():
        pct = fail["pct_of_engine"]
        change = f"{pct:+.8g}%" if pct != "" else "N/A"
        print(f"M{fail['month']:02d} {k} {fail['independent']:.10g} versus {fail['engine']:.10g} "
              f"({fail['delta']:+.8g}, {change})")
    print(f"{policy} {stage}: {len(comparisons)} cells, {len(first)} failing lines, "
          f"max currency error {max(abs(r['delta']) for r in comparisons if r['units'] == 'currency'):.10g}")
    return bool(first)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("expectation", type=Path)
    parser.add_argument("line_dir", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--stage", choices=["first", "final"], default="final")
    parser.add_argument("--cash-value-dir", type=Path)
    a = parser.parse_args()
    raise SystemExit(compare(a.expectation, a.line_dir, a.stage, a.output, a.cash_value_dir))
