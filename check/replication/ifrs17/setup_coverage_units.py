#!/usr/bin/env python3
"""Recalculate two zero-mortality whole life closes from the fixture's inputs.

Usage: setup_coverage_units.py [CLOSES_DIRECTORY]
Optional comparison reads outputs only after calculating the expected answers.
The audit test TestAuditIFRS17ZeroMortalityCoverageUnits defines the fixture.
"""
import argparse
import csv
from decimal import Decimal
from pathlib import Path


def expected():
    face, monthly_premium = Decimal(50000), Decimal(100)
    horizon, service_months = 24, 3
    # At 0% mortality and lapse, the one contract stays in force. Zero
    # discount leaves gross projected premiums and cover undiscounted.
    # The only past cash at the first close is one monthly premium.
    fcf = -horizon * monthly_premium
    initial_csm = monthly_premium - fcf
    release = initial_csm * (face * service_months) / (face * (horizon + service_months))
    return {
        "2026-01-31": dict(fcf_current=fcf, ra=Decimal(0), csm=initial_csm,
                           lrc=monthly_premium, cu_future=horizon * face),
        "2026-04-30": dict(fcf_current=fcf, ra=Decimal(0), csm=initial_csm - release,
                           lrc=fcf + initial_csm - release, cu_future=horizon * face,
                           release=release, insurance_revenue=release),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("closes", type=Path, nargs="?")
    args = parser.parse_args()
    failed = False
    for close, amounts in expected().items():
        if args.closes is not None:
            with (args.closes / close / "ifrs17_cohorts.csv").open() as source:
                row, = csv.DictReader(line for line in source if not line.startswith("#"))
        for name, want in amounts.items():
            if args.closes is None:
                print(f"{close} {name:18} expected {want:12.2f}")
            else:
                found = Decimal(row[name])
                matches = abs(found - want) < Decimal("0.005")
                failed |= not matches
                print(f"{close} {name:18} expected {want:12.2f} got {found:12.2f}"
                      f"  {'PASS' if matches else 'FAIL'}")
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
