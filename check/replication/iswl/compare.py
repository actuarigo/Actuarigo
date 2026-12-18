"""Compare independent ISWL calculations against one-policy CLI output."""
import argparse
import csv
import math
from pathlib import Path

from inputs import CASES, IDS

DETAIL = {
    **{k: k for k in """
    policy_year inforce_bom deaths lapses qx_annual credited_rate net_amount_at_risk
    premiums front_end_loads coi_charges policy_fees death_benefit_per_policy
    death_benefit_per_policy_bom death_benefits surrenders surrender_charges
    cash_value_per_policy_at_timing cash_value_per_policy_eom
    account_value_bom account_value_eom fund_eom guaranteed_fund_eom excess_interest
    dividends_to_pua pua_purchased pua_face_bom pua_death_benefits pua_surrenders
    pua_cash_value_per_policy_eom maintenance_expenses premium_expenses
    acquisition_expenses premium_tax expenses commissions discount_factor_bom
    discount_factor_mid discount_factor_eom net_cash_flow pv_net_cash_flow
    av_premiums av_released_deaths av_released_surrenders
    """.split()},
    "base_sum_assured": "face",
    "lapse_annual": "wx_annual",
    "fund_factor_controls": "corridor_binding",
    "fund_charges": "me_fees",
    "market_value_adjustments": "mva",
    "cash_value_eom": "cash_value_inforce_eom",
    "av_interest_credited": "interest_credited",
    "excess_interest_eom": "excess_interest_cumulative",
    "pua_cash_value_change": "increased_face_cv_change",
    "upfront_commissions": "commissions_upfront",
    "trail_commissions": "commissions_trail",
}
RICH_DETAIL = {
    "rider_premiums": "accident_premiums",
    "rider_claims": "accident_claims",
    "rider_inforce_bom": "accident_inforce_bom",
    "loan_interest": "loan_interest_accrued",
    "ceded_premiums": "audit_yrt_yrt_premiums",
    "ceded_nar_bom": "audit_yrt_ceded_nar_bom",
    "ceded_death_benefits": "audit_yrt_ceded_death_benefits",
    **{k: k for k in "loan_balance_bom loan_balance_eom loan_netting collateral_interest collateral_value_eom".split()},
}
AGGREGATE = {
    **{k: k for k in "net_premiums net_death_benefits net_surrenders".split()},
    "net_retained_cash_flow": "net_cash_flow_after_reinsurance",
}
SUMMARY = {
    **{k: k for k in "pv_premiums pv_death_benefits pv_surrenders pv_expenses pv_commissions".split()},
}
ZERO = """
expiries shock_lapses annuity_payments partial_withdrawals annuitizations
av_deficit_repaid premium_bonuses maturities av_released_lapses
""".split()
RICH_ZERO = """
new_loans loan_write_off overloan_lapses loan_paid_up_conversion rider_claims ci_claims
audit_yrt_ceded_premiums audit_yrt_ceded_surrenders audit_yrt_ceded_rider_claims
audit_yrt_allowances audit_yrt_modco_adjustment
""".split()


def read(path):
    with path.open() as handle:
        return list(csv.DictReader(handle))


def number(x):
    if x in ("N", "Y"):
        return float(x == "Y")
    n = float(x)
    if not math.isfinite(n):
        raise ValueError(f"Nonfinite output: {x!r}")
    return n


def check(case, root, independent):
    path = root / case / f"iswl_{case}"
    detail = read(path / f"{IDS[case]}_cashflows.csv")
    agg = [r for r in read(path / "aggregate_cashflows.csv") if r["group"] == "ALL"]
    [summary] = read(path / "policy_summary.csv")
    py = read(independent / f"{case}.csv")
    assert len(py) == len(detail) == len(agg) == 48
    assert summary["id"] == IDS[case]
    assert summary["reserve_method"].startswith("PV of future net cash flows")
    rich = case == "feature_rich"
    failures = []
    stats = {}

    def compare(tier, month, k, actual, expected):
        actual, expected = number(actual), number(expected)
        tol = 1e-8 if k in {"policy_year", "fund_factor_controls", "qx_annual", "credited_rate",
                             "lapse_annual", "discount_factor_bom", "discount_factor_mid",
                             "discount_factor_eom"} else 0.01
        delta = actual - expected
        compared, maximum = stats.get(tier, (0, 0))
        stats[tier] = compared + 1, max(abs(delta), maximum)
        if abs(delta) > tol:
            pct = f"{100 * delta / abs(expected):+.4f}%" if expected else "N/A"
            failures.append((tier, k, month, expected, actual, delta, pct))

    for i, (p, d, a) in enumerate(zip(py, detail, agg), 1):
        assert p["month"] == d["month"] == a["month"] == str(i)
        assert p["calendar_month"] == d["period_start"][:7] == a["period_start"][:7]
        assert p["scenario"] == "1" and p["policy_id"] == IDS[case]
        mappings = DETAIL | (RICH_DETAIL if rich else {})
        for k, col in mappings.items():
            compare(1, i, k, d[col], p[k])
        for k, col in AGGREGATE.items():
            compare(1, i, k, a[col], p[k])
        for col in ZERO + (RICH_ZERO if rich else []):
            compare(1, i, col, d[col], 0)
        eom = detail[i]["inforce_bom"] if i < len(detail) else summary["end_inforce"]
        compare(1, i, "inforce_eom", eom, p["inforce_eom"])
        compare(1, i, "pua_cash_value_eom", number(eom)*number(d["pua_cash_value_per_policy_eom"]),
                p["pua_cash_value_eom"])
        if rich:
            compare(1, i, "rider_death_claims", d["rider_death_claims"], p["rider_claims"])
            compare(1, i, "yrt_premiums", a["yrt_premiums"], p["ceded_premiums"])
        compare(2, i, "projection_reserve_eom", d["reserve_eom"], p["projection_reserve_eom"])
    for k, col in SUMMARY.items():
        compare(1, 0, k, summary[col], sum(number(p[k]) for p in py))
    compare(1, 0, "opening_cash_value", summary["opening_cash_value_total"], py[0]["cash_value_bom"])
    compare(1, 0, "opening_account_value", summary["account_value_per_policy"], py[0]["account_value_bom"])
    if rich:
        for col, k in (("pv_reinsurance_premiums", "ceded_premiums"), ("pv_loan_netting", "loan_netting")):
            compare(1, 0, col, summary[col], sum(number(p[k])*number(p["discount_factor_mid"]) for p in py))
    compare(2, 0, "opening_reserve", summary["opening_reserve"], py[0]["projection_reserve_bom"])
    print(f"{IDS[case]}: {len(py)} months, " + ", ".join(
        f"Tier {tier} {n} comparisons (max absolute error {m:.9f})" for tier, (n, m) in stats.items()))
    seen = set()
    for tier, k, month, x, y, delta, pct in failures:
        if (tier, k) not in seen:
            print(f"  Tier {tier} {k}, first break m{month}: independent {x:.9f}, CLI {y:.9f}, delta {delta:+.9f} ({pct})")
            seen.add((tier, k))
    print(f"  {len(failures)} comparison failures")
    return bool(failures)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli_output", type=Path)
    parser.add_argument("--independent", type=Path, default=Path(__file__).parent)
    args = parser.parse_args()
    raise SystemExit(any([check(case, args.cli_output, args.independent) for case in CASES]))
