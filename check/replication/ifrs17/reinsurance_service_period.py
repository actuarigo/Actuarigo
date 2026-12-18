#!/usr/bin/env python3
"""Recalculate held coverage timing from contractual dates, without engine imports.

For the sample's 50% quota share, the reinsurer provides half of the gross
insured benefit while the treaty applies and nothing outside that period.
The zero service before coverage starts does not depend on estimates of
mortality, lapse, curves, or the recognition date of the accounting group.
See IFRS 17 66(e) and B119.
"""

from datetime import date


def provided_share(month, effective, recapture=None):
    """One share per month for the fixture's month-start boundaries."""
    return 0.5 if effective <= month and (recapture is None or month < recapture) else 0.0


def recognized_margin(before_release, provided, future):
    """Share of the pre-release margin allocated to service received."""
    return before_release * provided / (provided + future)


def main():
    effective = date(2026, 5, 1)
    february_through_april = [date(2026, month, 1) for month in (2, 3, 4)]
    provided = sum(provided_share(month, effective) for month in february_through_april)
    assert provided == 0
    assert provided_share(effective, effective) == 0.5
    print(f"Coverage share by month (Feb–Apr): {[provided_share(month, effective) for month in february_through_april]}")
    print("Coverage units for February to April: 0, regardless of gross benefit.")
    print(f"Contractual service margin recognized for February to April: {recognized_margin(1, provided, 1):.2f}")
    assert provided_share(date(2026, 7, 1), effective, date(2026, 7, 1)) == 0
    print("A treaty recaptured July 1 provides no July or later service.")


if __name__ == "__main__":
    main()
