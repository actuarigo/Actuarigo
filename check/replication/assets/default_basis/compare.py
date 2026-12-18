#!/usr/bin/env python3
"""Count distinct applicable holding/month rows, plus first ruptures."""
import argparse
import csv
from collections import defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
DOLLARS = ("monthly_loss", "end_par", "end_book", "end_accrued", "coupon_paid", "purchase_par")


def key(row):
    phase = row["downgrade_phase"]
    return row["case"], row["instrument"], row["basis"], float(phase) if phase else None


def read(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("engine")
    parser.add_argument("expected", default=HERE / "default_basis.csv", nargs="?")
    args = parser.parse_args()
    actual_rows = read(args.engine)
    actual = {(key(r), int(r["projection_month"])): r for r in actual_rows}
    assert len(actual) == len(actual_rows), "duplicate engine holding/month key"
    tally = defaultdict(lambda: [0, 0])
    breaks = {}
    missing = []
    skipped = 0
    for expected in read(args.expected):
        if expected["evidence"] == "not_applicable_liability_basis":
            skipped += 1
            continue
        group, month = key(expected), int(expected["projection_month"])
        ref = group, month
        if ref not in actual:
            missing.append(ref)
            continue
        row = actual.pop(ref)
        fields = []
        for field in DOLLARS:
            if expected[field]:
                exp, engine = float(expected[field]), float(row[field])
                if abs(engine - exp) > 0.01:
                    fields.append((field, exp, engine))
        tally[group][1] += 1
        if not fields:
            tally[group][0] += 1
        else:
            breaks.setdefault(group, (month, fields))
    for group, (tied, compared) in sorted(tally.items()):
        print(f"{group}: {tied}/{compared}")
        if group in breaks:
            month, fields = breaks[group]
            for field, exp, got in fields:
                pct = f"{(got-exp)/abs(exp):+.3%}" if exp else "n/a (zero reference)"
                print(f"  first break m{month}, {field}: expected ${exp:,.2f}; engine ${got:,.2f}; delta ${got-exp:+,.2f} ({pct})")
    print(f"Total {sum(t for t, _ in tally.values())}/{sum(c for _, c in tally.values())}, {skipped} N/A, {len(missing)} missing, {len(actual)} engine-only")
    assert not missing, missing[:5]
    assert all(k[0][2] == "ebs_sba_prescribed" for k in actual)


if __name__ == "__main__":
    main()
