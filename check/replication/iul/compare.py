"""Compare IUL detail and projection reserves, setting failure status above one cent."""
import argparse
import csv
import math
from pathlib import Path

ALIASES = {
    "face_amount": "face",
    "maturity_benefits": "maturities",
    "maturities": "maturity_count",
    "av_charges": "me_fees",
    "cash_value_eom": "cash_value_inforce_eom",
    "default_lapses": "guarantee_lapses",
    "loan_interest": "loan_interest_accrued",
    "loan_repayments": "loan_netting",
    "loan_writeoffs": "loan_write_off",
    "guarantee_inforce": "sg_spec_passing",
    "guarantee_paid": "sg_spec_premiums_paid",
    "guarantee_due": "sg_spec_minimum_due",
    "retained_net_cash_flow": "net_cash_flow_after_reinsurance",
}
RESERVES = {
    "pv_projection_reserve": "pv_cash_flows",
    "av_projection_reserve": "account_value",
    "cv_projection_reserve": "cash_value",
}
DORMANT = {"chargebacks", "rider_claims", "rider_premiums"}
FEATURE_ONLY = {"default_lapses", "guarantee_inforce", "guarantee_cost", "guarantee_paid",
                "guarantee_due", "ceded_nar_bom", "loan_balance_bom", "loan_balance_eom",
                "loan_interest", "loan_repayments", "loan_writeoffs", "overloan_lapses", "new_loans",
                "collateral_value_eom", "collateral_interest", "guaranteed_zero_av_inforce",
                "guarantee_cost_coi", "guarantee_cost_fees", "guarantee_cost_net_of_repayment",
                "av_exhausted", "holding_guarantee", "sg_spec_pass", "charges_capped",
                "coi_charges_guaranteed", "policy_fees_guaranteed", "me_fees_guaranteed"}
TREATY = {"yrt_premiums", "ceded_nar_bom", "ceded_death_benefits", "ceded_premiums"}


def read(path):
    with path.open(newline="", encoding="utf-8") as f:
        return list(csv.DictReader(f))


def by_month(rows):
    assert [int(row["month"]) for row in rows] == list(range(1, 37))
    return rows


def diff(root, outs, case, initial):
    line, policy = "iul_" + case, "IUL-" + case.upper()
    base = outs / f"none-{case}" / line
    filename = policy + "_cashflows.csv"
    detail = by_month(read(base / filename))
    agg = by_month([r for r in read(base / "aggregate_cashflows.csv") if r["group"] == ""])
    treaty = by_month([r for r in read(base / "reinsurance_cashflows.csv") if r["group"] == ""]) if case == "feature" else None
    expected = by_month(read(root / f"{case}_expected.csv"))
    assert all(r["id"] == policy for r in expected)
    diffs = 0
    for tier in (1, 2):
        fields, failed, failed_cells, skipped, max_pass_delta = 0, 0, 0, [], 0
        for col in expected[0]:
            if col == "id" or (col in RESERVES) != (tier == 2):
                continue
            if col in RESERVES:
                rd = by_month(read(outs / f"{RESERVES[col]}-{case}" / line / filename))
                vals = [float(r["reserve_eom"]) for r in rd]
            elif col == "inforce_eom":
                vals = [float(r["inforce_bom"]) for r in detail[1:]]
                end = detail[-1]
                vals.append(float(end["inforce_bom"]) - sum(float(end[k]) for k in ("deaths", "lapses", "maturity_count")))
            elif col == "fixed_interest":
                vals = [float(r["interest_credited"]) - float(r["index_credits"]) for r in detail]
            elif col == "ordinary_surrender_benefits":
                vals = [float(r["surrenders"]) - float(r["maturities"]) - float(r["partial_withdrawals"]) for r in detail]
            elif col == "credited_rate_FIXED" or col == "credited_rate_INDEX":
                # The displayed strategy rate remains defined after maturity.
                vals = [float(r[col]) for r in detail]
            elif col == "holding_guarantee" and case == "feature":
                vals = [float(bool(r[col])) for r in detail]
            elif col in TREATY and treaty:
                k = "yrt_premiums" if initial and col == "ceded_premiums" else col
                vals = [float(r[k]) for r in treaty]
            else:
                key = ALIASES.get(col, col)
                if key in detail[0]:
                    vals = [float(r[key]) for r in detail]
                elif key in agg[0]:
                    vals = [float(r[key]) for r in agg]
                elif col in DORMANT or (col in FEATURE_ONLY and case == "typical"):
                    assert all(float(e[col]) == 0 for e in expected)
                    skipped.append(col)
                    continue
                else:
                    raise ValueError(f"unmapped {case} {col}: {key}")
            pairs = [(j, float(e[col]), a) for j, (e, a) in enumerate(zip(expected, vals), 1)]
            assert all(math.isfinite(e) and math.isfinite(a) for _, e, a in pairs)
            fields += 1
            eps = 0.01
            bad = [(j, e, a) for j, e, a in pairs if abs(a-e) > eps]
            largest = max(abs(a-e) for _, e, a in pairs)
            if bad:
                failed += 1
                failed_cells += len(bad)
                j, e, a = bad[0]
                pct = f"{100*(a-e)/abs(e):+.6f}%" if e else "N/A"
                print(f"{case} T{tier} {col} m{j:02d} expected={e:.8f} actual={a:.8f} "
                      f"delta={a-e:+.8f} ({pct}) max_abs={largest:.8f} failed_months={len(bad)}")
            else:
                max_pass_delta = max(max_pass_delta, largest)
        print(f"{case} T{tier} {fields-failed}/{fields} columns tie, "
              f"{fields*36-failed_cells}/{fields*36} cells tie, max absolute tie delta {max_pass_delta:.9f}")
        if skipped:
            print("inactive features with no output column:", ", ".join(skipped))
        diffs += failed
    return diffs


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("inputs", type=Path)
    p.add_argument("outputs", type=Path)
    p.add_argument("--initial", action="store_true", help="compare the frozen pre-alignment CSV schema")
    a = p.parse_args()
    failures = sum(diff(a.inputs, a.outputs, c, a.initial) for c in ("typical", "feature"))
    raise SystemExit(bool(failures))
