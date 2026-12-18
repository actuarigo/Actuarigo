#!/usr/bin/env python3
"""Compare only observable legacy reserve fields against seriatim CLI output."""
import argparse
import collections
import sys
from pathlib import Path

sys.dont_write_bytecode = True
from rebuild import HERE, rows, write


def exposure(detail, i):
    if i + 1 < len(detail):
        return float(detail[i + 1]["inforce_bom"])
    return float(detail[i]["inforce_bom"]) - sum(
        float(detail[i][k]) for k in ("deaths", "lapses", "expiries", "maturity_count", "ci_claimants")
    )


def engine(by_path):
    observed = {}
    for path in sorted(by_path.glob("*/policy_summary.csv")):
        for opening in rows(path):
            observed[opening["id"]] = (opening, path.parent / f"{opening['id']}_cashflows.csv")
    return observed


def compare(rebuilt, observed):
    details = {}
    for r in rebuilt:
        key, month = r["record_id"], int(r["projection_month"])
        opening, path = observed[key]
        if month == 0:
            yield key, month, "reserve_total", float(r["reserve_total"]), float(opening["opening_reserve"]), float(opening["policy_count"])
            method = "CRVM" if r["method"] == "crvm" else "net level"
            tag = f"US statutory {method} (band {r['band']})"
            yield key, month, "method_and_band", tag, opening["reserve_method"], 1
            continue
        if path not in details:
            details[path] = rows(path)
        detail = details[path]
        e = detail[month - 1]
        assert int(e["month"]) == month
        c = exposure(detail, month - 1)
        for name, col in (
            ("reserve_total", "reserve_eom"),
            ("deficiency_addition", "deficiency_reserve_eom"),
            ("cash_floor_excess", "cash_value_floor_excess_eom"),
            ("deferred_premium_asset", "deferred_premium_asset_eom"),
        ):
            if col in e:
                x = float(r[name])
                if name != "reserve_total":
                    x *= float(r["policy_count"])
                yield key, month, name, x, float(e[col]), c


def tied(x, y, c):
    if isinstance(x, str):
        return x == y
    return abs(x-y) <= max(0.01 * max(c, 0), 1e-6 * abs(y), 5.1e-7 if c == 0 else 0)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("engine", type=Path)
    p.add_argument("--rebuilt", type=Path, default=HERE)
    p.add_argument("--mismatches", type=Path)
    p.add_argument("--refresh-exposure", type=Path,
                   help="Refresh only the non-reserve counts and whole life cash value inputs.")
    a = p.parse_args()
    observed = engine(a.engine)
    if a.refresh_exposure is not None:
        cash = [r for r in rows(HERE / "cash_inputs.csv") if r["projection_month"] == "0"]
        for key in ("W0000001", "P0000019", "E01"):
            _, path = observed[key]
            detail = rows(path)
            cash.extend(dict(record_id=key, projection_month=i+1,
                             cash_value_per_policy=r["cash_value_per_policy_eom"] if key == "W0000001" else "",
                             policy_count=exposure(detail, i)) for i, r in enumerate(detail))
        write(a.refresh_exposure, cash)
        return
    failures = []
    for label in ("typical", "featured", "valuation_date"):
        counts = collections.Counter()
        perfect, opening_x, opening_y = {}, 0.0, 0.0
        for key, month, field, x, y, c in compare(rows(a.rebuilt / f"{label}.csv"), observed):
            good = tied(x, y, c)
            counts[(field, "compared")] += 1
            counts[(field, "tied")] += good
            perfect[key] = perfect.get(key, True) and good
            if not good:
                failures.append(dict(case=label, record_id=key, month=month, field=field, rebuilt=x, engine=y))
            if month == 0 and field == "reserve_total":
                opening_x += x
                opening_y += y
        print(f"{label}: {sum(v for (_, k), v in counts.items() if k == 'tied')}/"
              f"{sum(v for (_, k), v in counts.items() if k == 'compared')}, "
              f"opening {opening_x:,.6f} vs {opening_y:,.6f}, "
              f"records {sum(perfect.values())}/{len(perfect)}")
        for field in sorted({field for field, _ in counts}):
            print(f"  {field}: {counts[field, 'tied']}/{counts[field, 'compared']}")
    if failures and a.mismatches:
        write(a.mismatches, failures)
    return bool(failures)


if __name__ == "__main__":
    sys.exit(main())
