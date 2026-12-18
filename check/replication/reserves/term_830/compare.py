#!/usr/bin/env python3
"""Check published Model 830 outputs against each rebuilt series."""
import argparse
from functools import cache
from pathlib import Path

from fixtures import rows, write_csv


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("engine", type=Path)
    p.add_argument("rebuilt", type=Path)
    p.add_argument("--comparisons", type=Path, help="Write row-by-row published-line comparisons.")
    p.add_argument("--expected-breaks", action="store_true")
    args = p.parse_args()
    data = cache(rows)
    comparisons = []
    for group in ("typical", "featured", "cohort"):
        start = len(comparisons)
        opening = [0.0, 0.0]
        tied_records = 0
        for b in data(args.rebuilt / (group + ".csv")):
            policy, m = b["policy_id"], int(b["projection_month"])
            suffix = "cohort_cash" if policy == "T830-25" else group
            out = args.engine / ("term_830_" + suffix)
            metrics = {}
            if m == 0:
                e = next(x for x in data(out / "policy_summary.csv") if x["id"] == policy)
                metrics["reserve"] = float(e["opening_reserve"]) / float(e["policy_count"])
            else:
                flows = data(out / (policy + "_cashflows.csv"))
                e = flows[m - 1]
                count = float(flows[m]["inforce_bom"]) if m < len(flows) else (
                    float(e["inforce_bom"]) - sum(float(e[k]) for k in
                        ("deaths", "lapses", "expiries", "maturity_count", "ci_claimants")))
                if count <= 1e-7:
                    # No surviving policy on the expiry row to infer a per-policy value from.
                    continue
                metrics["reserve"] = float(e["reserve_eom"]) / count
                for k, column in (("deficiency", "deficiency_reserve_eom"),
                                  ("cash_value_floor_excess", "cash_value_floor_excess_eom"),
                                  ("basic_dpa", "deferred_premium_asset_eom")):
                    if column in e:
                        metrics[k] = float(e[column]) / count
            for k, engine in metrics.items():
                rebuilt = float(b[k])
                tied = abs(engine - rebuilt) <= max(.01, 1e-6 * max(abs(engine), abs(rebuilt)))
                comparisons.append(dict(case=group, policy=policy, month=m, line=k,
                                        rebuilt=rebuilt, engine=engine, difference=engine-rebuilt, tied=tied))
                if m == 0:
                    opening[0] += rebuilt
                    opening[1] += engine
                    tied_records += tied
        case = comparisons[start:]
        print(f"{group}: {sum(r['tied'] for r in case)}/{len(case)} lines tied, "
              f"opening {opening[0]:,.2f} rebuilt / {opening[1]:,.2f} engine, "
              f"{tied_records} opening records tied")
        for k in sorted({r["line"] for r in case}):
            lines = [r for r in case if r["line"] == k]
            print(f"  {k}: {sum(r['tied'] for r in lines)}/{len(lines)}")
    if args.comparisons:
        write_csv(args.comparisons, comparisons)
    return int(not args.expected_breaks and any(not r["tied"] for r in comparisons))


if __name__ == "__main__":
    raise SystemExit(main())
