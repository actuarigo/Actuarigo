#!/usr/bin/env python3
"""Compare the aligned independent monthly output with the unrounded engine output."""
import argparse
import csv
from collections import Counter
from math import isfinite
from pathlib import Path

KEY = {"asset_id", "month"}
RATE = {"annual_book_yield", "market_spread"}
RECON = {"vendor_par", "vendor_book_value", "vendor_market_value",
         "par_minus_vendor", "book_minus_vendor", "market_minus_vendor"}
NEVER_EXPORTED = {"asset_class", "statement_schedule", "sector", "scenario", "date",
                  "monthly_book_yield", "vendor_row_count", "vendor_interest",
                  "vendor_scheduled_principal", "vendor_prepayment", "vendor_default_loss", "vendor_recovery"}
HOLDINGS = {"ba_loan", "credit_fund"}


def read(path):
    with path.open(newline="") as stream:
        reader = csv.DictReader(stream)
        field_names = set(reader.fieldnames)
        rows = {}
        for row in reader:
            key = row["asset_id"], int(row["month"])
            if key in rows:
                raise ValueError(f"{path}: duplicate holding and month {key}")
            rows[key] = row
    return field_names, rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("engine", type=Path)
    parser.add_argument("independent", type=Path)
    args = parser.parse_args()
    cols, engine = read(args.engine)
    cols_ind, independent = read(args.independent)
    if cols_ind - NEVER_EXPORTED != cols:
        raise ValueError("Unexpected difference in the exported columns")
    expected = {(holding, month) for holding in HOLDINGS for month in range(1, 13)}
    if engine.keys() != expected or independent.keys() != expected:
        raise ValueError("Expected both holdings in every projection month 1–12")
    seen, misses = Counter(), Counter()
    for (holding, month), row in sorted(engine.items()):
        for col in sorted(cols - KEY):
            a, b = row[col], independent[holding, month][col]
            mark = col in RECON and (holding != "credit_fund" or month not in {3, 6, 9, 12})
            if not a and not b and mark:
                continue
            seen[holding] += 1
            tol = 1e-9 if col in RATE else 0.01
            if a and b:
                x, y = float(a), float(b)
                if isfinite(x) and isfinite(y) and abs(x-y) <= tol:
                    continue
            misses[holding] += 1
            print(f"FAIL {holding} month {month} {col}: engine {a}, independent {b}")
    for holding in sorted(HOLDINGS):
        print(f"{holding}: {seen[holding]-misses[holding]}/{seen[holding]} tied")
    return bool(misses)


if __name__ == "__main__":
    raise SystemExit(main())
