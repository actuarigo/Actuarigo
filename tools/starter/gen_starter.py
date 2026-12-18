#!/usr/bin/env python3
"""Build the starter model (every record and holding made up; the market data illustrative).

    python3 tools/starter/gen_starter.py [SIZE] [--out DIR] [--holdings-bm N] [--holdings-us N]
                                         [--scenario-sets 50,200,1000] [--scenarios N]

With no arguments it rebuilds the shipped starter, examples/starter/model/, at full size, byte
for byte. SIZE is tenth, third or full (the record counts below times 0.1, 1/3 or 1); the
sizing benchmark (tools/perf/starter/run_bench.sh) builds each size into its own work folder
with --out, and the 200 and 1,000 scenario sets with --scenario-sets. Run from anywhere. Every
seed is fixed: the same arguments always give the same files.

The model is in model-folder form: DIR/config/projection.yaml and the model's files under
DIR/config/, the read-me at DIR/README.txt. Its fixed files are the templates in
tools/starter/model/ (@R@ in them is the path from the file's folder to the repository root:
the model reads only the repository's tables/ from outside its folder). Valuation date
2025-12-31 (VAL).

Two legal entities in one model:

  us, the US life company (US statutory, config/us/valuation.yaml)
    us_preneed  preneed, legacy            25,000  tools/gen_block.py (seed 42)
    us_wl       whole life before 2020      4,000  gen_wl (seed 1001)
    us_fda      deferred annuity, CARVM     1,000  tools/gen_fda_block.py (seed 20260131), scaled
    us_ulsg     UL with a secondary guar.   5,200  gen_ulsg (seed 1002), VM-20, account values rolled from premiums
    us_term     term, VM-20               127,500  gen_term (seed 1003), YRT above 200,000
  bermuda, the Bermuda reinsurer (EBS, config/bermuda/valuation.yaml), three standalone blocks
    bm_myga     multi-year guaranteed ann.  1,000  gen_myga (seed 1006), 3, 5 and 7 year guarantees
    bm_fia      indexed annuity               850  gen_fia (seed 1004), crediting its option budget
    bm_spia     payout annuity                700  gen_spia (seed 1005), life and life with certain
  (each Bermuda block scaled to its size, BM_SIZE)

The Bermuda entity is also valued under IFRS 17 (config/bermuda/ifrs17.yaml), whose second close
(Q1, 2026-03-31) reads the Bermuda blocks' March in-force: each December file rolled forward three
months by the program's own projection (roll_bermuda: it builds the command line with go,
GOARCH=amd64), as config/inforce/<file>_2026-03-31.csv, the payout annuity's with a quarter's new
issues (spia_new_issues, seed 1105). Its risk adjustment is the stressed present value of the
five stresses its template gives on the Bermuda entity: lapses up and down 0.40 (the lapse shock
the Bermuda EBS valuation runs with, that basis's default), mortality up, longevity and expenses
up 0.10 each (made up).

Each block has its own segment and holdings (about 300 by default; seeds 2000 + block number +
100 a class): the same asset mix for every block by book value (MIX below: bullet, sinking fund
and floating bonds, commercial mortgage loans, CLO and ABS tranches, and cash), book value (par)
sized to the block's target (TARGETS below, times the size factor), maturities set by the block's
target maturity (MATURITY below), and each holding's market value its price at the curve plus its
rating's spread (price below).

One risk-free curve at the valuation date (CURVE below) is the market both entities sit on: the
Bermuda and US market files' curves, the projection scenario's month 0, and the VM-20 exclusion
test scenarios (their template moved onto it, goes_exclusion). The stochastic scenario file (the
VM-20 stochastic reserve's) is written for each set of --scenario-sets (default 50 only: the
shipped starter has one set), 361 months each, from the exclusion test file's month-0 curve with
a seeded random walk (seed 3000 + N). The set named by
--scenarios is config/us/goes/goes_stochastic_<date>.csv and the one config/us/market.yaml
names; with more than one set, the others are config/us/goes/n<N>/ and config/us/market_n<N>.yaml
names each set.
"""
import argparse
import datetime as dt
import math
import os
import random
import re
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.abspath(os.path.join(HERE, "..", ".."))
TEMPLATES = os.path.join(HERE, "model")
VAL = dt.date(2025, 12, 31)
# The Bermuda IFRS 17 valuation's second close (config/bermuda/ifrs17.yaml): its in-force files are
# the December files rolled forward Q1_MONTHS months by the program's own projection (roll_bermuda).
Q1 = dt.date(2026, 3, 31)
Q1_MONTHS = 3
SIZES = {"tenth": 0.1, "third": 1 / 3, "full": 1.0}
COUNTS = {"us_preneed": 25000, "us_wl": 4000, "us_fda": 1000, "us_ulsg": 5200, "us_term": 127500,
          "bm_myga": 1000, "bm_fia": 850, "bm_spia": 700}
# Book value of each block's holdings at full size: the block's target reserve or
# account value. Term reaches its target by its count (the benchmark's 20,000 policies held
# about $15.7m after reinsurance; its reserve grows with the count for the same mix).
# The payout annuity's holdings are 103m, so their market value (below par on the curve) and
# its cash cover its best estimate liability of about $100m (the EBS close reports a standalone
# block whose assets fall short of its requirement).
TARGETS = {"us_preneed": 100e6, "us_wl": 100e6, "us_fda": 100e6, "us_ulsg": 100e6, "us_term": 100e6,
           "bm_myga": 100e6, "bm_fia": 100e6, "bm_spia": 103e6}
# Scales applied to the shared generators' output, so each block lands near its target:
# gen_fda_block.py's premiums (and so its account values), gen_block.py's faces and premiums.
FDA_SCALE = 1.16
# The deferred annuity's renewal: each 5-year period declared at the new money rate less 1%,
# never below the contract's 1% minimum (deferred_annuity.yaml renews them so in the projection).
FDA_MINIMUM, FDA_RENEWAL_SPREAD = 0.01, 0.01
PRENEED_SCALE = 0.70
# The whole life premium rates' scale (gen_wl): the best estimate's claims against them.
WL_PREMIUM_SCALE = 0.75
# The whole life faces' scale (gen_wl), so the block's reserve lands on its target.
WL_FACE_SCALE = 0.95
SCENARIO_COUNTS = (50, 200, 1000)
# The one risk-free curve at the valuation date (illustrative, made up: not any published curve),
# annual effective spot rates by tenor, linear between. Both entities sit on it: the Bermuda
# risk-free curve (rf) and its standard approach curve (sa, CURVE plus SA_MARGIN), the US
# risk-free curve, the projection's scenario (its month 0; RISE after), the VM-20 exclusion test
# scenarios' month 0 (so the stochastic sets' too) and universal life's own level path.
CURVE = {"3m": 0.035, "1y": 0.036, "5y": 0.038, "10y": 0.042, "30y": 0.047}
SA_MARGIN = 0.005
# The projection's one scenario: the curve rising a little over the first five years, level after
# (each tenor's rise by month 12 and by month 60).
RISE = {"3m": (0.001, 0.003), "1y": (0.0005, 0.002), "5y": (0.0005, 0.0015), "10y": (0.0002, 0.0005), "30y": (0.0, 0.0)}


def tenor_years(k):
    """A tenor (3m, 5y) in years."""
    return float(k[:-1]) / 12 if k.endswith("m") else float(k[:-1])


def curve_rate(t):
    """CURVE's spot rate at t years: linear between its tenors, level outside them."""
    pts = sorted((tenor_years(k), v) for k, v in CURVE.items())
    if t <= pts[0][0]:
        return pts[0][1]
    for (a, ra), (b, rb) in zip(pts, pts[1:]):
        if t <= b:
            return ra + (rb - ra) * (t - a) / (b - a)
    return pts[-1][1]


def curve_tokens():
    """The curve's tokens in the templates: @CURVE_<tenor>@ each rate, @RF@ the inline curve, @SA@
    the standard approach curve month by month to 240 months (CURVE plus SA_MARGIN), @SCENARIO_ROWS@
    the projection scenario's rows."""
    t = {f"@CURVE_{k}@": f"{v:.4f}" for k, v in CURVE.items()}
    t["@RF@"] = "{" + ", ".join(f"{k}: {v}" for k, v in CURVE.items()) + "}"
    t["@SA@"] = "\n".join(f"      {m}m: {curve_rate(m / 12) + SA_MARGIN:.6f}" for m in range(1, 241))
    rows = []
    for time, j in ((0, None), (12, 0), (60, 1)):
        rows.append(f"1,{time}," + ",".join(f"{v + (0 if j is None else RISE[k][j]):.4f}" for k, v in CURVE.items()))
    t["@SCENARIO_ROWS@"] = "\n".join(rows)
    return t


def goes_exclusion(src, out):
    """The VM-20 exclusion test scenarios (template src, 16 scenarios in the published layout) moved
    onto CURVE: each tenor's spot and coupon columns shifted by CURVE less scenario 1's month-0 spot
    rate at that tenor, on every row (the scenarios' shapes kept); the fund columns as they are."""
    lines = open(src).read().splitlines()
    head = lines[0].split(",")
    first = lines[1].split(",")
    shift = {}
    for i, h in enumerate(head):
        mm = re.match(r"US Treasury (\d+) (Month|Year) Yield - (Spot|Coupon)", h)
        if mm:
            t = int(mm.group(1)) / (12 if mm.group(2) == "Month" else 1)
            j = head.index(f"US Treasury {mm.group(1)} {mm.group(2)} Yield - Spot")
            shift[i] = curve_rate(t) - float(first[j])
    out_lines = [lines[0]]
    for l in lines[1:]:
        c = l.split(",")
        for i, d in shift.items():
            c[i] = f"{float(c[i]) + d:.6f}"
        out_lines.append(",".join(c))
    os.makedirs(os.path.dirname(out), exist_ok=True)
    open(out, "w").write("\n".join(out_lines) + "\n")


def lognorm(rng, median, sigma, lo, hi):
    return min(hi, max(lo, rng.lognormvariate(math.log(median), sigma)))


def issue_between(rng, a, b):
    """A first-of-month issue date between dates a and b."""
    d = a + dt.timedelta(days=rng.randint(0, (b - a).days))
    return d.replace(day=1)


def years_to(d):
    return (VAL - d).days / 365.25


def run_tool(script, n, out, *extra):
    subprocess.run([sys.executable, os.path.join(REPO, "tools", script), str(n), out, *extra], check=True)


def scale_fda(path, prefix, scale):
    """Rework gen_fda_block.py's records as the 5-year guarantee deferred annuity: each record's
    credited_rate is the rate declared for the 5-year period in progress (the first period's at
    the made-up new money rate of its issue year, BM_RATE_BY_YEAR; each later period's at that
    rate of the year it starts less FDA_RENEWAL_SPREAD, never below the 1% minimum, as the basis
    renews them), and its account value the premium accumulated at those rates; then premiums
    and account values (columns 9, 10) are scaled, and ids renamed."""
    rows = open(path).read().splitlines()
    out = [rows[0] + ",credited_rate"]
    for r in rows[1:]:
        c = r.split(",")
        issue = dt.date.fromisoformat(c[4])
        # Months since issue as the engine counts them (the valuation month complete).
        months = (VAL.year - issue.year) * 12 + VAL.month - issue.month + 1
        av, rate = float(c[8]), 0.0
        for m in range(months):
            if m % 60 == 0:
                rate = (BM_RATE_BY_YEAR[issue.year] if m == 0 else
                        max(FDA_MINIMUM, BM_RATE_BY_YEAR[issue.year + m // 12] - FDA_RENEWAL_SPREAD))
            av *= (1 + rate) ** (1 / 12)
        c[0] = prefix + c[0][1:]
        c[8] = f"{float(c[8]) * scale:.2f}"
        c[9] = f"{av * scale:.2f}"
        out.append(",".join(c + [f"{rate:.4f}"]))
    open(path, "w").write("\n".join(out) + "\n")


def scale_preneed(path, scale):
    """Scale gen_block.py's faces and premiums (columns 6, 11) and set the cohort (column 21) to the
    issue year, as the other blocks have it (gen_block.py, shared with the liability benchmark,
    writes a place-holder)."""
    rows = open(path).read().splitlines()
    out = [rows[0]]
    for r in rows[1:]:
        c = r.split(",")
        c[5] = f"{float(c[5]) * scale:.0f}"
        c[10] = f"{float(c[10]) * scale:.2f}"
        c[20] = c[4][:4]
        out.append(",".join(c))
    open(path, "w").write("\n".join(out) + "\n")


def gen_wl(n, out):
    rng = random.Random(1001)
    h = "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort"
    with open(out, "w") as f:
        f.write(h + "\n")
        for i in range(n):
            age = rng.randint(25, 60)
            issue = issue_between(rng, dt.date(2000, 1, 1), dt.date(2019, 12, 1))
            face = round(lognorm(rng, 80000, 0.6, 20000, 1500000) * WL_FACE_SCALE, -3)
            if rng.random() < 0.25:
                plan, pay = "WL20P", 20
                rate = 9 + 0.55 * (age - 20) + 0.012 * (age - 20) ** 2
            else:
                plan, pay = "WL", 121 - age
                rate = 5 + 0.40 * (age - 20) + 0.010 * (age - 20) ** 2
            # Premiums per 1,000 at WL_PREMIUM_SCALE of the rates above (priced for the 2015 VBT).
            prem = round(face / 1000 * rate * WL_PREMIUM_SCALE, 2)
            f.write(f"W{i:07d},{plan},{rng.choice('MF')},{age},{issue},{face:.0f},0.00,1,annual,{pay},{prem},"
                    f"N,,,N,,,,standard,nonsmoker,{issue.year}\n")


# Universal life's funding: each record's level annual premium as a multiple of its target premium,
# drawn from three bands (name, the multiple's range, share of the records): funded at about target,
# heavily funded, and funded near the most the account takes before the corridor (ULSG business
# is often funded well above target), each premium at most UL_MAX_FUNDING of the face a year (an
# illustrative ceiling, so no account value reaches the corridor within six years). Its account
# value is rolled from these premiums (ul_account_value), never set apart from them.
UL_FUNDING = [("target", (1.0, 1.3), 0.40), ("heavy", (1.8, 3.0), 0.35), ("high", (4.0, 6.0), 0.25)]
UL_MAX_FUNDING = 0.06


def ul_terms():
    """Universal life's current scale, read from the model's templates (universal_life_base.yaml and
    the cost of insurance table it names) so the roll-forward cannot drift from the assumptions
    the projection charges: the premium load, policy fee, charge per 1,000 and % of the account
    value by policy year, the cost of insurance table, scalars and net amount at risk discount,
    and the crediting (issue rate for the first guarantee period, renewal at its tenor of CURVE)."""
    import yaml
    d = os.path.join(TEMPLATES, "config", "assumptions")
    text = open(os.path.join(d, "universal_life_base.yaml")).read().replace("@R@", "")
    ul = yaml.safe_load(text)["universal_life"]
    ch, cr = ul["charges"], ul["crediting"]
    assert ul["nar_on"] == "start_of_month" and ul.get("coi", {}).get("rate_basis") in (None, "annual"), "ul_account_value follows nar_on start_of_month and annual COI rates"
    coi = {}
    with open(os.path.join(d, ul["coi"]["table"])) as f:
        rows = [l.strip() for l in f if l.strip() and not l.startswith("#")]
    for l in rows[1:]:
        a, y, r = l.split(",")
        coi[int(a), int(y)] = float(r)
    ren = cr["renewal"]
    renewal = ren.get("scalar", 1.0) * curve_rate(tenor_years(ren["tenor"])) + ren.get("spread", 0.0)
    clamp = lambda r: min(cr.get("ceiling", 1.0), max(cr.get("floor", 0.0), r))
    return {"load": ch["premium_load_by_policy_year"], "fee": ch["policy_fee_monthly"],
            "per1000": ch["per_1000_face_monthly_by_policy_year"], "pct_av": ch.get("pct_of_av_annual", 0.0),
            "coi": coi, "select": max(y for _, y in coi), "scalar": ul["coi"]["scalar"],
            "v_nar": (1 + ul.get("nar_discount_rate", 0.0)) ** (-1 / 12),
            "guarantee": cr["guarantee_months"], "issue": clamp(cr["issue"]["rate"]), "renewal": clamp(renewal)}


def by_year(v, y):
    """A by-policy-year list's value in policy year y (1-based): its last value after its end."""
    return v[min(y, len(v)) - 1] if v else 0.0


def ul_scalar(rules, rec):
    """The first of a scalar list's rules whose keys all match the record."""
    for r in rules:
        if all(rec.get(k, "") == v for k, v in r.items() if k != "value"):
            return r["value"]
    return 1.0


def ul_account_value(u, age, face, premium, months, scalar):
    """A record's account value per policy after months policy months on the current scale (u, from
    ul_terms), as the engine's universal life projection steps a month at the monthiversary
    (projection/ul.go): the annual premium at the start of each policy year less its load; the
    policy fee, the charge per 1,000 of face, the % of account value charge and the cost of
    insurance on the net amount at risk at the start of the month (the face discounted a month at
    the net amount at risk rate, less the account value), the COI table read at the issue age and
    policy year in its select period and the attained age after, times scalar; then a month's
    interest at the rate declared for the guarantee period (the issue rate in the first, the
    renewal rate after). Death benefit option A at the face (no corridor: asserted below it).
    Returns the account value, the rate declared for the period in progress and the premiums paid."""
    av, paid = 0.0, 0.0
    for m in range(months):
        y = m // 12 + 1
        rate = u["issue"] if m < u["guarantee"] else u["renewal"]
        nar = max(face * u["v_nar"] - av, 0.0)
        sel = u["select"]
        q = u["coi"][age, y] if y <= sel else u["coi"][min(age + y - sel, max(a for a, _ in u["coi"])), sel]
        coi = nar * q * scalar / 1000 / 12
        net = premium * (1 - by_year(u["load"], y)) if m % 12 == 0 else 0.0
        paid += premium if m % 12 == 0 else 0.0
        av = av + net - u["fee"] - face * by_year(u["per1000"], y) / 1000 - av * u["pct_av"] / 12 - coi
        av = max(av, 0.0) * (1 + rate) ** (1 / 12)
    return av, rate, paid


def gen_ulsg(n, out):
    """Universal life with a secondary guarantee: issued on the 1st of a month 2020 to mid-2025, issue
    ages 35 to 65, a level annual premium at a multiple of the target premium (UL_FUNDING), and each
    record's account value rolled from its own premiums since issue on the current scale
    (ul_account_value), credited_rate the rate declared for the policy year in progress."""
    rng = random.Random(1002)
    u = ul_terms()
    h = "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,target_premium,surrender_charge_face,uw_class,smoker,cohort"
    with open(out, "w") as f:
        f.write(h + "\n")
        for i in range(n):
            age = rng.randint(35, 65)
            issue = issue_between(rng, dt.date(2020, 1, 1), dt.date(2025, 6, 1))
            sex = rng.choice("MF")
            face = round(lognorm(rng, 155000, 0.6, 30000, 2000000), -3)
            target = round(face / 1000 * (6 + 0.35 * (age - 30)), 2)
            lo, hi = pick(rng, UL_FUNDING)[1]
            prem = round(min(target * rng.uniform(lo, hi), face * UL_MAX_FUNDING), 2)
            months = (VAL.year - issue.year) * 12 + VAL.month - issue.month + 1
            scalar = ul_scalar(u["scalar"], {"sex": "female" if sex == "F" else "male", "smoker": "nonsmoker", "uw_class": ""})
            av, rate, _ = ul_account_value(u, age, face, prem, months, scalar)
            assert av < face / 2.5, f"U{i:07d}: account value {av:.0f} near the corridor on face {face:.0f}"
            f.write(f"U{i:07d},UL1,{sex},{age},{issue},{face:.0f},1,annual,{121 - age},{prem},{av:.2f},{rate:.4f},A,{target},,,nonsmoker,{issue.year}\n")


def gen_term(n, out):
    rng = random.Random(1003)
    h = "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,plt_to_age"
    with open(out, "w") as f:
        f.write(h + "\n")
        for i in range(n):
            age = rng.randint(25, 60)
            issue = issue_between(rng, dt.date(2020, 1, 1), dt.date(2025, 6, 1))
            face = round(lognorm(rng, 350000, 0.6, 100000, 5000000), -3)
            # The 10-year plan with post-level term only from issue age 40: the term basis's
            # post-level (ART) rates start at age 50.
            if rng.random() < 0.7 or age < 40:
                plan, term, plt = "T20", 20, ""
            else:
                plan, term, plt = "T10P", 10, "95"
            # Level premiums per 1,000: the 10-year rate, 1.4 times it for 20 years.
            rate = (0.30 + 0.03 * (age - 25) + 0.0025 * (age - 25) ** 2) * (1.4 if term == 20 else 1.0)
            prem = round(face / 1000 * rate, 2)
            f.write(f"T{i:07d},{plan},{rng.choice('MF')},{age},{issue},{face:.0f},0.00,1,annual,{term},{prem},"
                    f"N,,,N,,{term},,,nonsmoker,{issue.year},{plt}\n")


# The Bermuda blocks (SM2a). Each generator scales its block to its size at full size (BM_SIZE,
# times the size factor), so the block lands on its target whatever the record count.
#
# The made-up new money rate by issue year (an illustrative five-year rate, not any published
# series): the multi-year guaranteed annuity's and the US deferred annuity's declared rates follow
# it (2015 for the deferred annuity's earliest issues).
BM_RATE_BY_YEAR = {2015: 0.025, 2016: 0.026, 2017: 0.027, 2018: 0.030, 2019: 0.028, 2020: 0.022, 2021: 0.020,
                   2022: 0.036, 2023: 0.048, 2024: 0.046, 2025: 0.044}
# Multi-year guaranteed annuity plans: plan, guarantee years, share of the records, the declared
# rate's margin over BM_RATE_BY_YEAR. The surrender charge lasts as long as the guarantee
# (config/assumptions/myga.yaml).
MYGA_PLANS = [("MYGA3", 3, 0.25, -0.0025), ("MYGA5", 5, 0.45, 0.0), ("MYGA7", 7, 0.30, 0.0025)]
# After the guarantee period each new period is declared at the five-year rate less 1%, never
# below the contract's 1% minimum (as the basis renews them in the projection).
MYGA_MINIMUM, MYGA_RENEWAL_SPREAD = 0.01, -0.01
# Payout annuity plans (D7): plan, certain years, share of the records, the oldest issue age.
SPIA_PLANS = [("SPIA_L", 0, 0.40, 80), ("SPIA_LC5", 5, 0.15, 80), ("SPIA_LC10", 10, 0.30, 80),
              ("SPIA_LC20", 20, 0.15, 75)]
# What each block is scaled to at full size: the account value of the multi-year guaranteed and
# the indexed annuities; the payout annuity's monthly payments in total, the figure that gives
# about $100m of best estimate liability on the EBS close (measured, pending note SM).
BM_SIZE = {"bm_myga": 100e6, "bm_fia": 100e6, "bm_spia": 0.753e6}


def pick(rng, plans):
    """A plan from plans, each (name, _, share, ...) drawn with its share."""
    x = rng.random()
    for p in plans:
        if x < p[2]:
            return p
        x -= p[2]
    return plans[-1]


def file_stem(block):
    """A block's in-force and holdings file names: its id with the Bermuda blocks' short
    prefix spelt out (bm_myga: bermuda_myga), so no file a user opens carries it."""
    return "bermuda_" + block[3:] if block.startswith("bm_") else block


def write_rows(out, head, rows):
    """A CSV file: the header, then each row (a line of text, or a list of cells)."""
    with open(out, "w") as f:
        f.write(head + "\n")
        for r in rows:
            f.write((r if isinstance(r, str) else ",".join(str(c) for c in r)) + "\n")


def gen_myga(n, out, size):
    """The multi-year guaranteed annuity (D5): single premium, guarantees of 3, 5 and 7 years,
    issued on the 1st of a month over the ten years before the valuation month, issue ages 55 to
    80; the account value is the premium accumulated at each guarantee period's declared rate,
    less 2% withdrawn a year from year 2 (the basis's partial withdrawals). The minimum starts
    at 87.5% of premium, earns 1% a year and is reduced by those same withdrawals. credited_rate
    is the rate declared for the guarantee period in progress. Premiums, account values and minimum
    cash values are scaled so the account values sum to size."""
    rng = random.Random(1006)
    withdrawal_keep, minimum_growth = 0.98 ** (1 / 12), 1.01 ** (1 / 12)
    h = "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,credited_rate,cohort"
    rows = []
    for i in range(n):
        plan, years, _, margin = pick(rng, MYGA_PLANS)
        age = min(80, max(55, round(rng.gauss(65, 6))))
        sex = "F" if rng.random() < 0.55 else "M"
        issue = issue_between(rng, dt.date(2016, 1, 1), dt.date(2025, 11, 1))
        prem = round(lognorm(rng, 60000, 0.7, 10000, 1000000), -2)
        # Months since issue as the engine counts them (the valuation month complete).
        months = (VAL.year - issue.year) * 12 + VAL.month - issue.month + 1
        av, minimum, rate = prem, 0.875 * prem, 0.0
        for m in range(months):
            if m % (12 * years) == 0:
                rate = (BM_RATE_BY_YEAR[issue.year] + margin if m == 0 else
                        max(MYGA_MINIMUM, BM_RATE_BY_YEAR[issue.year + m // 12] + MYGA_RENEWAL_SPREAD))
            credit = (1 + rate) ** (1 / 12)
            keep = withdrawal_keep if m >= 12 else 1
            withdrawal = av * credit * (1 - keep)
            av *= credit * keep
            minimum = max(0.0, minimum * minimum_growth - withdrawal)
        rows.append([f"B{i:07d}", plan, sex, age, issue, 1, "single", 1, prem, av, minimum, f"{rate:.4f}", issue.year])
    k = size / sum(r[9] for r in rows)
    for r in rows:
        r[8], r[9], r[10] = (f"{r[j] * k:.2f}" for j in (8, 9, 10))
    write_rows(out, h, rows)


def gen_fia(n, out, size):
    """The indexed annuity (D6): single premium, issue ages 55 to 78, issued on the 1st of a month
    from 2019-02 to the valuation month; each record holds the index strategy INDEX (60% to 80%
    of the account value) and the fixed account FIXED (the rest), their current rates blank (the
    basis's). Premiums, account values and minimum cash values are scaled so the account values
    sum to size."""
    rng = random.Random(1004)
    h = "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,strategies,strategy_values,strategy_current_rates,term_months_elapsed,cohort,strategy_term_returns_to_date"
    rows = []
    for i in range(n):
        age = rng.randint(55, 78)
        # Issued on the 1st of a month up to the valuation month.
        issue = issue_between(rng, dt.date(2019, 2, 1), dt.date(2025, 12, 1))
        prem = round(lognorm(rng, 100000, 0.6, 20000, 1500000), -2)
        yrs = years_to(issue)
        share = rng.uniform(0.6, 0.8)
        # Months since issue as the engine counts them (the valuation month complete).
        months = (VAL.year - issue.year) * 12 + VAL.month - issue.month + 1
        rows.append([f"X{i:07d}", "FIA7", rng.choice("MF"), age, issue, 1, "single", 1, prem, prem * 1.03 ** yrs,
                     prem * 0.875 * 1.01 ** yrs, "INDEX|FIXED", share, "", months % 12, issue.year, ""])
    k = size / sum(r[9] for r in rows)
    for r in rows:
        av = round(r[9] * k, 2)
        idx = round(av * r[12], 2)
        r[8], r[9], r[10], r[12] = f"{r[8] * k:.2f}", f"{av:.2f}", f"{r[10] * k:.2f}", f"{idx:.2f}|{av - idx:.2f}"
    write_rows(out, h, rows)


# The payout annuity's issue dates (gen_spia): the 1st of a month from the first to the last.
SPIA_ISSUED = (dt.date(2016, 1, 1), dt.date(2025, 12, 1))


def spia_row(rng, i, first, last):
    """A payout annuity record, unscaled: its plan (SPIA_PLANS), issue age 60 to the plan's oldest,
    issued on the 1st of a month from first to last, its monthly payment and the premium paid at
    issue."""
    plan, certain, _, oldest = pick(rng, SPIA_PLANS)
    age = rng.randint(60, oldest)
    issue = issue_between(rng, first, last)
    pay = lognorm(rng, 1370, 0.5, 250, 13000)
    # The premium paid at issue: a rough annuity factor, more with a longer certain period.
    factor = max(6, 16 - 0.35 * (age - 60)) + {0: 0, 5: 0.3, 10: 1.0, 20: 3.0}[certain]
    return [f"S{i:07d}", plan, rng.choice("MF"), age, issue, 1, pay * 12 * factor, "life", pay, "monthly",
            certain or "", "", issue.year] + [""] * 14


def scale_spia(rows, k):
    """Payout annuity records' premiums and payments times k, in cents."""
    for r in rows:
        r[6], r[8] = f"{r[6] * k:.2f}", f"{r[8] * k:.2f}"
    return rows


def gen_spia(n, out, size):
    """The payout annuity (D7): retail single premium immediate annuities in payment, life only
    and life with 5, 10 or 20 years certain, monthly, issue ages 60 to 80 (75 with 20 years
    certain), issued on the 1st of a month from 2016 (SPIA_ISSUED). Payments and premiums are
    scaled so the monthly payments sum to size. Returns the scale (spia_new_issues takes it)."""
    rng = random.Random(1005)
    h = "id,plan_code,sex,issue_age,issue_date,policy_count,single_premium,annuity_form,annuity_payment,annuity_frequency,certain_years,temporary_years,cohort,joint_sex,joint_issue_age,survivor_pct,reduce_on,annuitant_status,payment_timing,first_payment_date,cola_rate,cola_type,refund_type,deferral_death_benefit,rop_interest,payments_to_date,payment_basis"
    rows = [spia_row(rng, i, *SPIA_ISSUED) for i in range(n)]
    k = size / sum(r[8] for r in rows)
    write_rows(out, h, scale_spia(rows, k))
    return k


def spia_new_issues(n, k):
    """The payout annuity's issues in the quarter to Q1 (seed 1105): a quarter's share of the
    block's issue rate (its n records over the months of SPIA_ISSUED), drawn as gen_spia draws
    them (spia_row), issued on the 1st of January to March 2026, numbered on from the block's
    n, at the block's scale k. The rows, as CSV lines."""
    first, last = SPIA_ISSUED
    months = (last.year - first.year) * 12 + last.month - first.month + 1
    rng = random.Random(1105)
    rows = [spia_row(rng, n + j, dt.date(Q1.year, 1, 1), dt.date(Q1.year, Q1.month, 1))
            for j in range(max(1, round(n * Q1_MONTHS / months)))]
    return [",".join(str(c) for c in r) for r in scale_spia(rows, k)]


# The asset mix (D4), the same for every block, by book value: each class's share of the block's
# target, the rest (2%) cash. Cash is no holding: a standalone (Bermuda) segment opens with
# opening_cash of its share (segments.yaml, cash_tokens); a pooled (US) segment's opening cash is
# the company rule's, its liabilities less its holdings, so its holdings are the same 98%.
MIX = [("bullet", 0.65), ("cml", 0.15), ("sinking", 0.05), ("floating", 0.05), ("clo", 0.05), ("abs", 0.03)]
CASH_SHARE = 0.02
# Each class's ratings, assigned in turn so every block holds the same mix: investment grade
# only; the structured tranches AAA or AA (CLO) and AAA (ABS); the mortgage loans CM1 and CM2.
CLASS_RATINGS = {"bullet": ["AAA", "AA", "AA", "A", "A", "A", "A", "BBB", "BBB", "BBB"],
                 "sinking": ["A", "A", "BBB"], "floating": ["AA", "A", "A", "BBB"],
                 "cml": ["CM1", "CM1", "CM2"], "clo": ["AAA", "AAA", "AA"], "abs": ["AAA"]}
# A made-up credit spread over the coupon base by rating.
CLASS_SPREAD = {"AAA": 0.004, "AA": 0.006, "A": 0.009, "BBB": 0.014, "CM1": 0.016, "CM2": 0.020}
# Each block's target maturity (years): the center of its bullets' maturity ladder, and from it
# the sinking funds' maturities and the mortgage loans' terms (maturity_ranges). Set so each block's assets match its liabilities: the asset duration
# (tools/starter/review_figures.py, section 4) 0.8 to 1.2 times the liability's; the two annuities
# whose credited rate resets (us_fda every 5 years, bm_myga at its guarantee's end) against the
# years left in the guarantee in progress.
MATURITY = {"us_preneed": 22, "us_wl": 40, "us_fda": 3, "us_ulsg": 45, "us_term": 22,
            "bm_myga": 3, "bm_fia": 14, "bm_spia": 17}
# The market price: each fixed-rate holding's scheduled flows at the curve plus its rating's
# spread (assets/spreads.csv, by years to maturity, linear between its points), both at the
# holding's weighted average life; the mortgage loans' CM1 and CM2 at the A and BBB spreads. A
# floating-rate holding is priced at par: its coupon resets to the market each quarter.
PRICE_RATING = {"CM1": "A", "CM2": "BBB"}


def maturity_ranges(m):
    """A block's maturity ranges from its target maturity m (MATURITY, 1 to 50 years): the
    bullets' years (centered on m, from 0.4 m to 1.6 m and within 1 to 50), the sinking funds'
    years (0.8 m to 1.2 m, within 10 to 40) and the mortgage loans' term in years (0.6 m, within
    5 to 30)."""
    w = min(0.6 * m, 50 - m)
    bullet = (max(1, round(m - w)), min(50, round(m + w)))
    sinking = (min(35, max(10, round(0.8 * m))), min(40, max(15, round(1.2 * m))))
    return bullet, sinking, min(30, max(5, round(0.6 * m)))


def read_spreads():
    """assets/spreads.csv (the template): {rating: [(years, spread), ...]}."""
    out = {}
    for r in open(os.path.join(TEMPLATES, "config", "assets", "spreads.csv")).read().splitlines()[1:]:
        k, y, v = r.split(",")
        out.setdefault(k, []).append((float(y), float(v)))
    return out


SPREADS = read_spreads()


def spread_at(rating, t):
    """The rating's spread at t years: linear between the table's points, level outside them."""
    pts = sorted(SPREADS[PRICE_RATING.get(rating, rating)])
    if t <= pts[0][0]:
        return pts[0][1]
    for (a, ra), (b, rb) in zip(pts, pts[1:]):
        if t <= b:
            return ra + (rb - ra) * (t - a) / (b - a)
    return pts[-1][1]


def yf(d):
    """Years from the valuation date to d."""
    return (d - VAL).days / 365.25


def price(flows, rating, accrued=0.0):
    """The clean price per 1 of par of flows [(date, coupon, principal) per 1 of par]: discounted
    at the curve plus the rating's spread, both at the flows' principal-weighted average life, less
    the accrued interest."""
    wal = sum(yf(d) * p for d, _, p in flows) / sum(p for _, _, p in flows)
    y = curve_rate(wal) + spread_at(rating, wal)
    return sum((c + p) / (1 + y) ** yf(d) for d, c, p in flows) - accrued


def coupon_flows(mat, cpn, freq, sinks=()):
    """The flows of a fixed-rate bond paying cpn a year freq times a year on the dates back from
    maturity mat: (date, coupon, principal) per 1 of par, with sinks [(date, principal)] repaid
    on the way; and the accrued interest at the valuation date."""
    step = 12 // freq
    dates = []
    d = mat
    while d > VAL:
        dates.append(d)
        d = add_months(d, -step)
    dates.reverse()
    last = d
    out, bal = [], 1.0
    for d in dates:
        pr = sum(a for s, a in sinks if s == d)
        if d == mat:
            pr = bal
        out.append((d, bal * cpn / freq, pr))
        bal -= pr
    acc = cpn / freq * (VAL - last).days / (dates[0] - last).days
    return out, acc


def market_value(par, flows, rating, accrued=0.0):
    """A holding's market value: par times its price (price), in cents."""
    return f"{par * price(flows, rating, accrued):.2f}"


def month_end(year, month):
    """The last day of a month."""
    return (dt.date(year + month // 12, month % 12 + 1, 1)) - dt.timedelta(days=1)


def add_months(d, m):
    """Month end d moved by m months, still a month end."""
    k = d.year * 12 + d.month - 1 + m
    return month_end(k // 12, k % 12 + 1)


def class_pars(rng, n, book):
    """n pars, each 0.5 to 1.5 times the average, summing to book (cents)."""
    w = [rng.uniform(0.5, 1.5) for _ in range(n)]
    s = sum(w)
    pars = [round(book * x / s, 2) for x in w]
    pars[-1] = round(book - sum(pars[:-1]), 2)
    return pars


def cash_tokens(f):
    """The Bermuda segments' opening_cash, @CASH_<block>@ in segments.yaml: CASH_SHARE of the
    block's target at size factor f."""
    return {f"@CASH_{b}@": f"{CASH_SHARE * TARGETS[b] * f:.2f}" for b in TARGETS if b.startswith("bm_")}


def gen_holdings(block_no, n, book, out, block):
    """A block's holdings (n about 300, book its target, maturities from MATURITY[block]): the
    bonds (bullets, sinking funds and floaters) in out, the commercial mortgage loans, CLO and ABS
    tranches beside it (mortgages_, clo_, abs_<block>.csv). Book value is par; market value is
    the price (price) times par."""
    d, base = os.path.dirname(out), os.path.basename(out)[len("holdings_"):]
    counts = {k: max(1, round(n * s)) for k, s in MIX}
    ranges = maturity_ranges(MATURITY[block])
    rows = {}
    for k, (cls, share) in enumerate(MIX):
        rng = random.Random(2000 + block_no + 100 * (k + 1))
        rs = CLASS_RATINGS[cls]
        pars = class_pars(rng, counts[cls], book * share)
        rows[cls] = [CLASS_ROW[cls](rng, f"{CLASS_ID[cls]}{block_no}_{i:04d}", par, rs[i % len(rs)], ranges)
                     for i, par in enumerate(pars)]
    bonds = rows["bullet"] + rows["sinking"] + rows["floating"]
    write_rows(os.path.join(d, "holdings_" + base), BOND_HEAD, bonds)
    write_rows(os.path.join(d, "mortgages_" + base), CML_HEAD, rows["cml"])
    write_rows(os.path.join(d, "clo_" + base), STRUCT_HEAD, rows["clo"])
    write_rows(os.path.join(d, "abs_" + base), STRUCT_HEAD, rows["abs"])


BOND_HEAD = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,sba_category,sink_start_date,sink_amount,sink_frequency"
CML_HEAD = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,payment_frequency,origination_date,maturity_date,amortization_months,io_months,rating,property_type,ltv,dscr,sba_category"
STRUCT_HEAD = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,index,spread,window_start_date,window_end_date,legal_final_date,rating,reinvestment_end_date,collateral,sba_category"


def bullet_row(rng, aid, par, rating, ranges):
    """A fixed-rate bullet bond, semi-annual, on a ladder of maturities (the block's range)."""
    years = rng.randint(*ranges[0])
    mat = add_months(month_end(VAL.year + years, VAL.month), -3 * rng.randint(0, 3))
    cpn = round(0.035 + 0.0004 * years + CLASS_SPREAD[rating] + rng.uniform(-0.003, 0.003), 4)
    fl, acc = coupon_flows(mat, cpn, 2)
    return f"{aid},fixed,{par},{par},{market_value(par, fl, rating, acc)},{cpn},2,{mat},,,{rating},,acceptable,,,"


def sinking_row(rng, aid, par, rating, ranges):
    """A sinking fund bond (the block's range of years, at least 10): a tenth of its par repaid
    each year for the nine years before maturity, the rest at maturity."""
    years = rng.randint(*ranges[1])
    mat = month_end(VAL.year + years, rng.choice([3, 6, 9, 12]))
    cpn = round(0.037 + 0.0004 * years + CLASS_SPREAD[rating] + rng.uniform(-0.003, 0.003), 4)
    sink = round(par / 10, 2)
    start = add_months(mat, -108)
    fl, acc = coupon_flows(mat, cpn, 2, [(add_months(start, 12 * j), 0.1) for j in range(9)])
    return f"{aid},fixed,{par},{par},{market_value(par, fl, rating, acc)},{cpn},2,{mat},,,{rating},,acceptable,{start},{sink},1"


def floating_row(rng, aid, par, rating, ranges):
    """A floating-rate bond: the scenario's 3 month rate plus a spread, quarterly, 2 to 10 years;
    its current coupon the curve's 3 month rate plus the spread."""
    years = rng.randint(2, 10)
    mat = month_end(VAL.year + years, rng.choice([3, 6, 9, 12]))
    spread = round(CLASS_SPREAD[rating] + rng.uniform(0.0, 0.004), 4)
    return f"{aid},float,{par},{par},{par},{round(CURVE['3m'] + spread, 4)},4,{mat},3m,{spread},{rating},,acceptable,,,"


def cml_row(rng, aid, par, rating, ranges):
    """A commercial mortgage loan: fixed, monthly level payments on a 25 or 30 year amortization,
    a term (the block's) ending in a balloon, originated in the term before the valuation date, no
    prepayment, no extension, no interest-only period. par is the balance at the valuation date."""
    term = ranges[2]
    orig = add_months(VAL, -rng.randint(1, 12 * term - 1))
    mat = add_months(orig, 12 * term)
    amort = max(12 * term, rng.choice([300, 360]))
    cpn = round(0.045 + CLASS_SPREAD[rating] - 0.01 + rng.uniform(-0.004, 0.004), 4)
    prop = rng.choice(["office", "multifamily", "retail", "industrial"])
    ltv = round(rng.uniform(0.45, 0.60) if rating == "CM1" else rng.uniform(0.60, 0.70), 2)
    dscr = round(rng.uniform(1.8, 2.4) if rating == "CM1" else rng.uniform(1.4, 1.8), 2)
    # The level payment on the balance over the amortization left, the balloon at maturity.
    left = amort - ((VAL.year - orig.year) * 12 + VAL.month - orig.month)
    r = cpn / 12
    pay = r / (1 - (1 + r) ** -left)
    fl, bal = [], 1.0
    for j in range(1, (mat.year - VAL.year) * 12 + mat.month - VAL.month + 1):
        d = add_months(VAL, j)
        pr = bal if d == mat else pay - bal * r
        fl.append((d, bal * r, pr))
        bal -= pr
    return f"{aid},fixed,{par},{par},{market_value(par, fl, rating)},{cpn},12,{orig},{mat},{amort},0,{rating},{prop},{ltv},{dscr},approval"


def clo_row(rng, aid, par, rating, ranges):
    """A CLO tranche rated AAA or AA: the 3 month rate plus a spread, quarterly; principal after
    the reinvestment period, straight-line to the expected final; its current coupon the curve's
    3 month rate plus the spread."""
    reinv = month_end(VAL.year + rng.randint(1, 4), rng.choice([3, 6, 9, 12]))
    end = add_months(reinv, 12 * rng.randint(3, 5))
    spread = round((0.013 if rating == "AAA" else 0.019) + rng.uniform(0, 0.003), 4)
    return f"{aid},float,{par},{par},{par},{round(CURVE['3m'] + spread, 4)},4,3m,{spread},,{end},{add_months(end, 96)},{rating},{reinv},,approval"


def abs_row(rng, aid, par, rating, ranges):
    """An ABS tranche rated AAA, auto, student loan or equipment (no card deals): fixed, monthly,
    principal straight-line over its window."""
    start = add_months(VAL, rng.randint(1, 24))
    end = add_months(start, 12 * rng.randint(2, 4))
    cpn = round(0.04 + rng.uniform(0, 0.006), 4)
    coll = rng.choice(["auto", "student", "equipment"])
    # Principal 1/n a month from the window's start (month k0) to its end (month k0 + n - 1).
    k0 = (start.year - VAL.year) * 12 + start.month - VAL.month
    n = (end.year - start.year) * 12 + end.month - start.month + 1
    fl = [(add_months(VAL, j), (1 - max(0, j - k0) / n) * cpn / 12, 1 / n if j >= k0 else 0.0)
          for j in range(1, k0 + n)]
    return f"{aid},fixed,{par},{par},{market_value(par, fl, rating)},{cpn},12,,,{start},{end},{add_months(end, 36)},{rating},,{coll},approval"


# Each class's holding id prefix: the id is the prefix, the block number and the row.
CLASS_ID = {"bullet": "b", "sinking": "s", "floating": "f", "cml": "m", "clo": "c", "abs": "a"}
CLASS_ROW = {"bullet": bullet_row, "sinking": sinking_row, "floating": floating_row,
             "cml": cml_row, "clo": clo_row, "abs": abs_row}


# The Bermuda blocks rolled to Q1 (roll_bermuda): block, in-force format, whether the rolled file
# needs its own format.
BM_ROLLED = [("bm_myga", "myga_layout.yaml", False), ("bm_fia", "indexed_annuity_layout.yaml", True),
             ("bm_spia", "payout_annuity_layout.yaml", False)]
# Columns the March files carry under another header (roll_bermuda): the payout annuity's premium as
# modal_premium, the input's own name, so choosing the file on its In-force file page reads it.
Q1_HEADERS = {"bm_spia": ("single_premium", "modal_premium")}


def actuarigo_cli(work):
    """The actuarigo command line, built from this repository into work with GOARCH=amd64 (on
    Apple silicon the arm64 build fuses multiply-adds, which can move last digits; the amd64
    build runs there too)."""
    exe = os.path.join(work, "actuarigo")
    env = dict(os.environ, GOARCH="amd64")
    subprocess.run(["go", "build", "-o", exe, "./cmd/actuarigo"], cwd=REPO, env=env, check=True)
    return exe


def roll_bermuda(c, spia_n, spia_k):
    """The Bermuda blocks' in-force at Q1, beside their December files in c/inforce/ as
    <file>_<Q1>.csv: the December files rolled forward Q1_MONTHS months by the program's own
    projection (actuarigo -roll-months, on the starter's projection, financials and nonforfeiture
    off; rolled/<line>/inforce_t3.csv): the expected position, deaths and surrenders as policy
    counts below 1, credited account values, a payout annuity's records split by their state.
    The payout annuity's file also holds the quarter's new issues (spia_new_issues). A rolled
    format that reads what the block's December format reads is not written; the indexed
    annuity's reads one more column (each strategy's share of premium), so it is written as
    <format>_<Q1>.yaml. A column renamed in the March file (Q1_HEADERS: the payout annuity's
    premium, so the In-force file page's attach matches it by its header) has its block's format
    written as <format>_<Q1>.yaml, reading the column by its new header. The roll's work folder is
    removed; nothing else is written to c."""
    import tempfile
    import yaml
    before = sorted(os.listdir(c))
    with tempfile.TemporaryDirectory() as work:
        exe = actuarigo_cli(work)
        out = os.path.join(work, "roll")
        subprocess.run([exe, "-projection", os.path.join(c, "projections", "all_blocks.projection.yaml"),
                        "-financials", "none", "-nonforfeiture", "none", "-lines", ",".join(b for b, _, _ in BM_ROLLED),
                        "-roll-months", str(Q1_MONTHS), "-out", out], cwd=work, check=True, stdout=subprocess.DEVNULL)
        for b, layout, own in BM_ROLLED:
            src = os.path.join(out, "rolled", b, f"inforce_t{Q1_MONTHS}")
            text = open(src + ".csv").read()
            stem = os.path.splitext(layout)[0]
            if b in Q1_HEADERS:
                was, now = Q1_HEADERS[b]
                head, rest = text.split("\n", 1)
                cols = head.split(",")
                assert cols.count(was) == 1 and now not in cols, f"{b}: the rolled file's header {head}"
                text = ",".join(now if x == was else x for x in cols) + "\n" + rest
                december = open(os.path.join(c, "inforce", layout)).read()
                line = f"{{column: {was}}}"
                assert december.count(line) == 1, f"{b}: {layout} reads {was} once"
                note = (f"# The March file's format (the December file rolled forward {Q1_MONTHS} months, {Q1}): as\n"
                        f"# {layout}, the column {was} read under its March header {now}.\n")
                open(os.path.join(c, "inforce", f"{stem}_{Q1}.yaml"), "w").write(note + december.replace(line, f"{{column: {now}}}"))
            if b == "bm_spia":
                text += "".join(r + "\n" for r in spia_new_issues(spia_n, spia_k))
            open(os.path.join(c, "inforce", f"{file_stem(b)}_{Q1}.csv"), "w").write(text)
            rolled_layout = open(src + "_layout.yaml").read()
            if own:
                open(os.path.join(c, "inforce", f"{stem}_{Q1}.yaml"), "w").write(rolled_layout)
            else:
                strip = lambda d: {k: v for k, v in d.items() if k != "name"}
                december = yaml.safe_load(open(os.path.join(c, "inforce", layout)))
                assert strip(yaml.safe_load(rolled_layout)) == strip(december), f"{b}: the rolled format reads other columns than {layout}"
    assert sorted(os.listdir(c)) == before, "the roll wrote into the model folder"


def goes_file(n, src, out):
    """A stochastic scenario file of n scenarios over 361 months, in the exclusion test file's
    columns (src), from its first row's curve."""
    lines = open(src).read().splitlines()
    head = lines[0]
    base = [float(v) for v in lines[1].split(",")[2:]]
    rng = random.Random(3000 + n)
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w") as f:
        f.write(head + "\n")
        for k in range(1, n + 1):
            shift = 0.0
            for t in range(361):
                if t:
                    shift = max(-0.035, min(0.06, shift * 0.995 + rng.gauss(0, 0.0025)))
                f.write(f"{k},{t}," + ",".join(f"{max(0.0001, b + shift):.6f}" for b in base) + "\n")


def fill(template, dest, tokens):
    """Write a template with @R@ the path from dest's folder to the repository root, and each
    other token replaced."""
    prefix = os.path.relpath(REPO, os.path.dirname(os.path.abspath(dest))) + "/"
    text = open(template).read().replace("@R@", prefix)
    for k, v in tokens.items():
        text = text.replace(k, v)
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    open(dest, "w").write(text)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("size", nargs="?", default="full", choices=SIZES)
    ap.add_argument("--out", default=os.path.join(REPO, "examples", "starter", "model"),
                    help="model folder (default examples/starter/model)")
    ap.add_argument("--holdings-bm", type=int, default=300, help="holdings per Bermuda block (300 or 1000)")
    ap.add_argument("--holdings-us", type=int, default=300, help="holdings per US block")
    ap.add_argument("--scenario-sets", default="50", help="stochastic scenario sets, comma-separated (of 50, 200, 1000)")
    ap.add_argument("--scenarios", type=int, default=50, help="the set config/us/market.yaml names")
    a = ap.parse_args()
    sets = [int(x) for x in a.scenario_sets.split(",")]
    if any(s not in SCENARIO_COUNTS for s in sets) or a.scenarios not in sets:
        ap.error(f"--scenario-sets must be of {SCENARIO_COUNTS} and hold --scenarios")
    f = SIZES[a.size]
    w = os.path.abspath(a.out)
    if os.path.exists(w):
        shutil.rmtree(w)
    c = os.path.join(w, "config")
    date, date8 = VAL.isoformat(), VAL.strftime("%Y%m%d")
    tokens = {"@DATE@": date, "@DATE8@": date8, "@ECR@": f"{30e6 * f:.0f}"}
    tokens.update(cash_tokens(f))
    tokens.update(curve_tokens())

    # The fixed files, from the templates.
    for d, _, files in os.walk(TEMPLATES):
        for name in sorted(files):
            src = os.path.join(d, name)
            rel = os.path.relpath(src, TEMPLATES)
            if rel == os.path.join("config", "us", "market.yaml"):
                continue
            if rel == os.path.join("config", "us", "goes", "goes_exclusion_test.csv"):
                goes_exclusion(src, os.path.join(w, "config", "us", "goes", f"goes_exclusion_test_{date8}.csv"))
                continue
            fill(src, os.path.join(w, rel), tokens)

    # The in-force files.
    n = {k: max(1, round(v * f)) for k, v in COUNTS.items()}
    inf = lambda b: os.path.join(c, "inforce", file_stem(b) + ".csv")
    run_tool("gen_block.py", n["us_preneed"], inf("us_preneed"))
    scale_preneed(inf("us_preneed"), PRENEED_SCALE)
    gen_wl(n["us_wl"], inf("us_wl"))
    run_tool("gen_fda_block.py", n["us_fda"], inf("us_fda"), date)
    scale_fda(inf("us_fda"), "F", FDA_SCALE)
    gen_ulsg(n["us_ulsg"], inf("us_ulsg"))
    gen_term(n["us_term"], inf("us_term"))
    gen_myga(n["bm_myga"], inf("bm_myga"), BM_SIZE["bm_myga"] * f)
    gen_fia(n["bm_fia"], inf("bm_fia"), BM_SIZE["bm_fia"] * f)
    spia_k = gen_spia(n["bm_spia"], inf("bm_spia"), BM_SIZE["bm_spia"] * f)

    # The holdings.
    for i, b in enumerate(COUNTS):
        k = a.holdings_bm if b.startswith("bm_") else a.holdings_us
        gen_holdings(i + 1, k, TARGETS[b] * f, os.path.join(c, "assets", f"holdings_{file_stem(b)}.csv"), b)

    # The stochastic scenario sets and the US market file(s).
    goes = os.path.join(c, "us", "goes")
    excl = os.path.join(goes, f"goes_exclusion_test_{date8}.csv")
    market = os.path.join(TEMPLATES, "config", "us", "market.yaml")
    for s in sets:
        sub = "" if s == a.scenarios else f"n{s}/"
        goes_file(s, excl, os.path.join(goes, sub + f"goes_stochastic_{date8}.csv"))
        t = dict(tokens, **{"@N@": str(s), "@STOCH@": f"goes/{sub}goes_stochastic_{date8}.csv"})
        if s == a.scenarios:
            fill(market, os.path.join(c, "us", "market.yaml"), t)
        if len(sets) > 1:
            fill(market, os.path.join(c, "us", f"market_n{s}.yaml"), t)
    # The Bermuda blocks' March in-force (the IFRS 17 valuation's second close), rolled from the
    # December files by the program's own projection.
    roll_bermuda(c, n["bm_spia"], spia_k)
    print(f"{a.size}: {w}")
    for b, k in n.items():
        print(f"  {b:11s} {k:6d} records")


main()
