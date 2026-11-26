"""Generate a synthetic single premium deferred annuity (SPDA) in-force block
for benchmarking (illustrative only), in the layout config/inforce/actuarigo_fda.yaml
reads. Usage: python3 tools/gen_fda_block.py 500000 examples/modelpoints_fda_synth_500k.csv [VALUATION_DATE]

VALUATION_DATE (YYYY-MM-DD) defaults to 2026-01-31. One contract per record (policy_count 1),
plan SPDA7, cohort = issue year:
  issue_age  45-80, age nearest birthday, weighted to 55-70
  sex        55% female
  issue_date uniform over the ten years before the valuation month (2016-01-01 ..
             2025-12-31 at 2026-01-31), so every surrender charge year and the
             years after it are in force at the valuation date. (A contract
             issued after the 1st of the valuation month would have duration 0,
             and the engine would take its premium in projection month 1.)
  premium    lognormal, median 60,000, kept within 10,000 .. 1,000,000
  account    the premium accumulated at 3.5% credited less 2% withdrawn a year
  value      from issue to the valuation date
"""
import datetime as dt
import math
import random
import sys

n = int(sys.argv[1]); out = sys.argv[2]
random.seed(20260131)
val = dt.date.fromisoformat(sys.argv[3]) if len(sys.argv) > 3 else dt.date(2026, 1, 31)
month = val.replace(day=1)
first, last = month.replace(year=month.year - 10), month - dt.timedelta(days=1)
span = (last - first).days
H = "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort"
with open(out, "w") as f:
    f.write(H + "\n")
    for i in range(n):
        age = min(80, max(45, round(random.gauss(63, 7))))
        sex = "F" if random.random() < 0.55 else "M"
        issue = first + dt.timedelta(days=random.randint(0, span))
        prem = round(min(1_000_000, max(10_000, random.lognormvariate(math.log(60_000), 0.7))), -2)
        years = (val - issue).days / 365.25
        av = round(prem * (1.035 * 0.98) ** years, 2)
        f.write(f"F{i:07d},SPDA7,{sex},{age},{issue},1,single,1,{prem:.2f},{av:.2f},,{issue.year}\n")
