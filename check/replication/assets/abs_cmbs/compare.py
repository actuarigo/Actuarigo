#!/usr/bin/env python3
"""Compare every ABS/CMBS engine and independent holding-month."""
import argparse
from collections import Counter
import csv
import math
from pathlib import Path

TEXT = {"asset_id", "structure", "month", "month_end"}
RATE = {"annual_default_rate", "monthly_book_yield"}


def read(path):
    with path.open(newline="") as stream:
        reader = csv.DictReader(stream)
        rows = {}
        for row in reader:
            key = (row["asset_id"], int(row["month"]))
            if key in rows:
                raise ValueError(f"{path}: duplicate holding-month {key}")
            rows[key] = row
        return reader.fieldnames, rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("independent", type=Path)
    parser.add_argument("engine", type=Path)
    args = parser.parse_args()
    fields, independent = read(args.independent)
    engine_fields, engine = read(args.engine)
    if fields != engine_fields:
        raise SystemExit("FAIL: CSV column names or order differ")
    if independent.keys() != engine.keys():
        raise SystemExit(f"FAIL: holding-month mismatch "
                         f"{independent.keys() ^ engine.keys()}")
    if not independent:
        raise SystemExit("FAIL: no holding-months to compare")
    counts, tied = Counter(), Counter()
    worst = Counter()
    for key, expected in independent.items():
        counts[key[0]] += 1
        observed = engine[key]
        errors = []
        for field in fields:
            left, right = expected[field], observed[field]
            if field in TEXT:
                if left != right:
                    errors.append(f"{field}: independent {left}, engine {right}")
                continue
            left, right = float(left), float(right)
            diff = right - left
            tolerance = 1e-9 if field in RATE else 0.01
            if field not in RATE:
                worst[key[0]] = max(worst[key[0]], abs(diff))
            if not math.isfinite(diff) or abs(diff) > tolerance:
                percent = f"{diff / abs(left):+.6%}" if left else "n/a (zero baseline)"
                errors.append(f"{field}: independent {left:.10f}, engine "
                              f"{right:.10f}, difference {diff:+.10f} ({percent})")
        if errors:
            print(f"FAIL {key[0]} month {key[1]} ({expected['month_end']})")
            print("\n".join(f"  {error}" for error in errors))
        else:
            tied[key[0]] += 1
    for holding, count in counts.items():
        print(f"{holding}: {tied[holding]}/{count} months tied; "
              f"max dollar gap ${worst[holding]:.10f}")
    print(f"Total: {sum(tied.values())}/{sum(counts.values())} months tied")
    return 0 if counts == tied else 1


if __name__ == "__main__":
    raise SystemExit(main())
