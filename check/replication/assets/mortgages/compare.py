#!/usr/bin/env python3
"""Tie one-holding engine output to the independent mortgage schedule."""
import argparse
import csv
from decimal import Decimal
from pathlib import Path

KEY = ("asset_id", "projection_month")
LABELS = ("rating", "month_end")
MONEY = (
    "opening_par", "opening_book_value", "scheduled_interest", "principal",
    "prepayment", "default_cost", "book_amortization", "closing_par", "closing_book_value",
)
CENT = Decimal("0.01")


def load(path):
    with path.open(newline="", encoding="utf-8") as source:
        result = {}
        for row in csv.DictReader(source):
            key = (row[KEY[0]], int(row[KEY[1]]))
            if key in result:
                raise ValueError(f"{path}: duplicate key {key}")
            result[key] = row
    return result


def amount(row, field, replica=False):
    if replica and field == "principal":
        return sum(Decimal(row[key]) for key in ("scheduled_principal", "balloon", "prepayment"))
    return Decimal(row[field])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("engine", type=Path)
    parser.add_argument("replica", type=Path, nargs="?", default=Path(__file__).with_name("monthly.csv"))
    args = parser.parse_args()

    engine, replica = load(args.engine), load(args.replica)
    if not replica or engine.keys() != replica.keys():
        missing, extra = replica.keys() - engine.keys(), engine.keys() - replica.keys()
        raise SystemExit(f"FAIL: key coverage engine missing {sorted(missing)[:5]}, extra {sorted(extra)[:5]}")

    failed = False
    for asset in sorted({key[0] for key in replica}):
        months = sorted(key for key in replica if key[0] == asset)
        label_ok = money_ok = row_ok = 0
        max_diff = Decimal(0)
        first_break = None
        for key in months:
            actual, expected = engine[key], replica[key]
            row_tied = True
            for field in LABELS:
                tied = actual[field] == expected[field]
                label_ok += tied
                if not tied and first_break is None:
                    first_break = f"month {key[1]} {field}: engine {actual[field]}, replica {expected[field]}"
                row_tied &= tied
            for field in MONEY:
                a, e = amount(actual, field), amount(expected, field, replica=True)
                diff = abs(a - e)
                max_diff = max(diff, max_diff)
                tied = diff <= CENT
                money_ok += tied
                if not tied and first_break is None:
                    pct = f"{(a-e)/abs(e):+.4%}" if e else "undefined (zero replica)"
                    first_break = f"month {key[1]} {field}: engine {a}, replica {e}, signed difference {a-e:+f} ({pct})"
                row_tied &= tied
            row_ok += row_tied
        print(f"{asset}: {row_ok}/{len(months)} monthly rows, {money_ok}/{len(months)*len(MONEY)} dollar checks, "
              f"{label_ok}/{len(months)*len(LABELS)} label checks tied. Max dollar difference ${max_diff}.")
        if first_break:
            failed = True
            print(f"FAIL: {asset} {first_break}")
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
