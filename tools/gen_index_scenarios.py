"""Generate the made-up index scenarios the FIA test fixtures read
(illustrative only): 3 scenarios, 2 indices (SP500, NDX), monthly levels for
50 years (months 0 to 600). Usage:
    python3 tools/gen_index_scenarios.py testdata/index_scenarios.csv

Each scenario is a deterministic path (no random numbers): a monthly drift
plus a cycle, so that some annual and two-year terms gain and some lose.
  1  base: SP500 drifts at 0.5% a month with a 4-year cycle, NDX at 0.6%
     with a 3-year cycle
  2  up:   the base drifts plus 0.3% a month
  3  down: the base drifts less 0.9% a month for the first five years
Levels start at 1000 (SP500) and 2000 (NDX) and are written to 6 decimals.
"""
import math
import sys

out = sys.argv[1]
months = 600
specs = {  # scenario: extra monthly drift by month
    1: lambda t: 0.0,
    2: lambda t: 0.003,
    3: lambda t: -0.009 if t < 60 else 0.0,
}
with open(out, "w") as f:
    f.write("scenario,month,SP500,NDX\n")
    for sc, extra in specs.items():
        sp, nd = 1000.0, 2000.0
        for t in range(months + 1):
            f.write(f"{sc},{t},{sp:.6f},{nd:.6f}\n")
            sp *= 1 + 0.005 + extra(t) + 0.03 * math.sin(2 * math.pi * t / 48)
            nd *= 1 + 0.006 + extra(t) + 0.045 * math.sin(2 * math.pi * t / 36 + 1)
