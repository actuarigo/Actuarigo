#!/usr/bin/env python3
"""Compare actual-engine and independent CLO CSVs by holding/scenario/month/date."""
import argparse
from collections import Counter
import csv
import math


KEY = ("asset_id", "scenario", "month", "date")


def read(path):
    with open(path, newline="") as f:
        table = csv.DictReader(f)
        fields = tuple(table.fieldnames)
        rows = {}
        for row in table:
            key = tuple(row[k] for k in KEY)
            if key in rows:
                raise ValueError(f"{path}: duplicate key {key}")
            rows[key] = row
    return fields, rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("replication")
    parser.add_argument("engine")
    args = parser.parse_args()
    fields, left = read(args.replication)
    engine_fields, right = read(args.engine)
    if fields != engine_fields or left.keys() != right.keys() or not left:
        raise ValueError("columns or nonempty monthly key sets do not match")
    compared, tied, failed, cells, worst = (Counter() for _ in range(5))
    first = {}
    for key, row in left.items():
        asset = key[0]
        compared[asset] += 1
        breaks = []
        for field in fields:
            if field in KEY:
                continue
            cells[asset] += 1
            a, b = float(row[field]), float(right[key][field])
            if not (math.isfinite(a) and math.isfinite(b)):
                raise ValueError(f"nonfinite value in {key} {field}")
            tolerance = 1e-10 if field == "coupon_rate" else 0.01
            gap = abs(a - b)
            if field != "coupon_rate":
                worst[asset] = max(worst[asset], gap)
            if gap > tolerance:
                breaks.append((field, a, b))
                failed[asset] += 1
        if not breaks:
            tied[asset] += 1
        else:
            first.setdefault(asset, (key[2], breaks))
    for asset, n in compared.items():
        print(f"{asset}: {tied[asset]}/{n} monthly rows tied, "
              f"{cells[asset] - failed[asset]}/{cells[asset]} numeric cells tied, "
              f"largest dollar gap ${worst[asset]:.12g}")
        if asset in first:
            print(f"  first break (month, field, replication/engine): {first[asset]}")
    return int(bool(first))


if __name__ == "__main__":
    raise SystemExit(main())
