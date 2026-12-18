#!/usr/bin/env python3
"""Recalculate the two commission classifications in the setup audit."""

lives = 1.0
recoverable_paid = 50.0  # one past premium of 100 × heaped 50%
premiums = acquisition = maintenance = documented_acquisition = documented_maintenance = 0.0
for duration in range(1, 25):
    year = duration // 12 + 1
    lapse = lives * (1 - (1 - (0.12 if year == 1 else 0.24)) ** (1 / 12))
    heaped = {1: 50, 2: 30}.get(year, 0)
    renewal = {1: 10, 2: 20}.get(year, 0)
    recoverable_paid += heaped
    cb = lapse * recoverable_paid * {1: 0.50, 2: 0.25}.get(year, 0)
    acquisition += lives * heaped - (cb if year == 1 else 0)
    maintenance += lives * renewal - (cb if year != 1 else 0)
    if year == 1:
        documented_acquisition += lives * (heaped + renewal) - cb
    else:
        documented_maintenance += lives * (heaped + renewal) - cb
    premiums += lives * 100
    lives -= lapse

print(f"Explicit heaped election: acquisition {acquisition:.2f}, maintenance {maintenance:.2f}")
print(f"Policy-year split in the README: acquisition {documented_acquisition:.2f}, "
      f"maintenance {documented_maintenance:.2f}")
print(f"Fulfillment cash flows either way: {acquisition + maintenance - premiums:.2f}")
