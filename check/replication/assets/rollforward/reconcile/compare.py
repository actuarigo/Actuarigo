"""Compare all 721 matched rows. Run from the repository root."""
import argparse
import csv
from math import fsum, isfinite
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from rebuild import project

TOLERANCE = 294 * 0.01
FIELDS = (
    "coupon_cash", "principal_cash", "cash_interest", "total_asset_cash_flow",
    "net_investment_income", "ending_holdings_book", "ending_accrued_interest",
    "ending_cash", "ending_book_including_cash_excluding_accrued",
)


def rows(path):
    with path.open(newline="") as stream:
        return list(csv.DictReader(stream))


def compare(label, expected, native, csv_output=None):
    assert len(expected) == len(native) == 721
    print(f"\n{label} (native minus independent; tolerance ${TOLERANCE:.2f})")
    if csv_output:
        with csv_output.open("w", newline="") as f:
            writer = csv.writer(f)
            writer.writerow(("month", *FIELDS))
            writer.writerows((m, *(f"{v:.8f}" for v in vals)) for m, vals in enumerate(expected))
    any_fail = False
    for j, field in enumerate(FIELDS):
        delta = []
        for m, (e, n) in enumerate(zip(expected, native, strict=True)):
            assert int(n["month"]) == m
            value = float(n[field])
            assert isfinite(value) and isfinite(e[j])
            delta.append((m, value - e[j], e[j]))
        outside = [x for x in delta if abs(x[1]) > TOLERANCE]
        any_fail |= bool(outside)
        worst_m, worst, base = max(delta, key=lambda x: abs(x[1]))
        rel = f"{100 * worst / abs(base):+.6f}%" if base else "n/a"
        first = f"m{outside[0][0]} {outside[0][1]:+.2f}" if outside else "none"
        print(f"{field:45} first {first:16} worst m{worst_m:<3} {worst:+14.8f} ({rel}), "
              f"misses {len(outside):3}")
    return not any_fail


def size_scope(path, matched):
    """Observed native full-block scope only. Do not use it in the builder."""
    native = rows(path)
    assert len(native) == len(matched) == 721
    print("\nNative regular block (scenario 1, not SBA)")
    for k in ("liability_cash_flow", "purchases_par", "sales_proceeds", "realized_gains", "transaction_costs"):
        vals = [float(r[k]) for r in native]
        first = next((m for m, v in enumerate(vals) if v), None)
        print(f"{k:25} first m{first}; total {fsum(vals):,.2f}")
    fields = {
        "gross asset cash receipts": (
            "total_asset_cash_flow",
            lambda r: sum(float(r[k]) for k in ("coupons", "principal", "cash_interest")),
        ),
        "investment income": ("net_investment_income", lambda r: float(r["net_investment_income"])),
        "holdings book": ("ending_holdings_book", lambda r: float(r["book_value_eom"])),
        "cash": ("ending_cash", lambda r: float(r["cash_eom"])),
    }
    for label, (k, to_value) in fields.items():
        observations = [(m, to_value(r), float(s[k])) for m, (r, s) in enumerate(zip(native, matched, strict=True))]
        for m, block, static in (observations[1], max(observations, key=lambda a: abs(a[1] - a[2])), observations[-1]):
            pct = f" ({100 * (block - static) / abs(static):+.4f}%)" if static else ""
            print(f"{label:25} m{m:<3} block {block:14,.2f}, static {static:14,.2f}, delta {block-static:+,.2f}{pct}")


def main():
    args = argparse.ArgumentParser()
    args.add_argument("matched_native", type=Path)
    args.add_argument("--aligned-output", type=Path)
    args.add_argument("--starter-native", type=Path)
    opts = args.parse_args()
    native = rows(opts.matched_native)
    original = rows(Path(__file__).resolve().parents[1] / "bm_myga_scenario_1_static_runoff.csv")
    assert [int(r["month"]) for r in original] == list(range(721))
    original_values = [tuple(float(r[k]) for k in FIELDS) for r in original]
    assert all(all(abs(a - b) < 1e-7 for a, b in zip(row[2:], saved, strict=True))
               for row, saved in zip(project(), original_values, strict=True))
    compare("Original documented-assumptions runoff", original_values, native)
    passed = compare("Aligned runoff (scenario curves carry forward)", [r[2:] for r in project(staircase=True)],
                     native, opts.aligned_output)
    if opts.starter_native:
        size_scope(opts.starter_native, native)
    return 0 if passed else 1


if __name__ == "__main__":
    raise SystemExit(main())
