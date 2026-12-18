"""Independent AG38 check of every month, not just anniversaries.

Builds synthetic net-level guarantees, reads mortality directly, and derives
segmented/unitary Step 2, deficiency, NSP, both NLPs, actual anniversary funding,
full funding, catch-up, Steps 6–9 and month-end interpolation without Go imports.
Includes pre-2003 partial applicability, nonzero deficiencies, two segments,
select factors, 8C/8E floor splits, and monthly shadow charges/credits. Model
585 and CRVM allowances are outside this check. This is not actuarial vetting.
Usage: python3 check/independent_ag38.py REPO [MODEL] [--final-year-only | --surrender-only]
"""
import csv
import math
import os
from pathlib import Path
import subprocess
import sys

import yaml

from _lib.model import engine, paths
from _lib.scratch import mkdtemp
from _lib.tables import by_issue_age_and_year
from _lib.tables import decrement_dicts

root, model = map(Path, paths())
scratch = Path(mkdtemp(prefix="actuarigo_ag38_"))
SC = by_issue_age_and_year(model / "ul_sc_per_1000.csv")
MORT = {int(r["age"]): float(r["male"]) for r in decrement_dicts(root / "tables/USA_Mortality/1980_cso_ultimate_alb.csv", sex_columns=True)}
FACE, RATE, AGE, YEARS = 250000, .04, 45, 45
v = 1 / (1 + RATE)


def pv_functions(q, end):
    a, A = [0.] * (end + 1), [0.] * (end + 1)
    for y in reversed(range(end)):
        a[y] = 1 + (1 - q[y]) * v * a[y + 1]
        A[y] = v * (FACE * q[y] + (1 - q[y]) * A[y + 1])
    return a, A


def step2(q, gross, end, segmented):
    """Net premiums independently from benefit/premium PVs per segment.

    All multi-segment cases have unequal segment lengths, so the unitary
    exemption cannot apply. A single level segment gives the same unitary
    and segmented reserve, regardless of the exemption.
    """
    bounds = [0]
    if segmented:
        for y in range(1, end):
            if gross[y] / gross[y - 1] > max(1., q[y] / q[y - 1] * 1.01) + 1e-12:
                bounds.append(y)
    bounds.append(end)

    def sub(start, finish):
        W, A = 0., 0.
        for y in reversed(range(start, finish)):
            W = gross[y] + (1 - q[y]) * v * W
            A = FACE * q[y] * v + (1 - q[y]) * v * A
        percentage = A / W
        V, Q = [0.] * (end + 1), [0.] * (end + 1)
        for y in reversed(range(start, finish)):
            V[y] = FACE * q[y] * v - percentage * gross[y] + (1 - q[y]) * v * V[y + 1]
            Q[y] = FACE * q[y] * v - min(percentage, 1.) * gross[y] + (1 - q[y]) * v * Q[y + 1]
        return V, Q

    unit, _ = sub(0, end)
    seg, quantity = [0.] * (end + 1), [0.] * (end + 1)
    for start, finish in zip(bounds, bounds[1:]):
        V, Q = sub(start, finish)
        # At a segment boundary the preceding segment ends at zero.
        for t in range(start + (start != 0), finish + 1):
            seg[t], quantity[t] = V[t], Q[t]
    B, D = [], []
    for t in range(end + 1):
        basic = max(seg[t], unit[t])
        B.append(max(0., basic))
        D.append(max(0., quantity[t] - basic))
    B[0] = max(B[0], FACE * q[0] * v)  # §6C tabular cost at issue
    return B, D, bounds



cases = [
    ("partial", "2001-02-01", 60000, False, False, False),
    ("8A", "2004-02-01", 60000, False, False, False),
    ("8B", "2006-02-01", 200000, False, False, False),
    ("8C", "2008-02-01", 60000, False, False, False),
    ("8E", "2013-02-01", 60000, False, False, False),
    ("8E", "2013-02-01", -10000, True, False, False),
    ("8E", "2013-02-01", 60000, False, True, False),
    ("8E", "2013-02-01", 3000, False, False, True),
    ("8E", "2013-02-01", -30, True, False, True),
]
# Every section also gets an exact-minimum case, with no prefunding.
cases += [(section, issue, 0, False, False, False) for section, issue in [
    ("8A", "2004-02-01"), ("8B", "2006-02-01"),
    ("8C", "2008-02-01"), ("8E", "2013-02-01")]]
cases = [case + (0.,) for case in cases]
cases += [("8E", "2013-02-01", 0, True, False, True, 0.),
          ("8E", "2013-02-01", 0, True, False, False, .03)]
cases = [case + (False,) for case in cases]
cases.append(("8E", "2013-02-01", 20000, False, False, True, 0., True))
# Sweep the final guarantee year and the final year of an earlier segment,
# with exact minimums, tiny annual overpayments, and one extra dollar/year.
cases = [case + (45,45,0.) for case in cases]
for section,issue,age,years in [("8A","2004-06-01",68,22),("8B","2006-06-01",70,20),
                               ("8C","2008-06-01",72,18),("8E","2018-06-01",82,8)]:
    for annual_extra in (0.,1e-6,.001,1.):
        cases.append((section,issue,0,False,False,False,0.,False,age,years,annual_extra))
for segmented in (False,8):
    for annual_extra in (0.,1e-6,1.):
        cases.append(("8E","2018-06-01",0,False,segmented,False,0.,False,55,35,annual_extra))
# A recent issue with positive account value and a declining charge
# schedule exposes the two different anniversary charges in Step 8.
cases.append(("8E","2018-03-01",60000,False,False,False,0.,False,45,45,0.))
if "--surrender-only" in sys.argv[3:]:
    cases=[case for case in cases if case[1]=="2018-03-01"]
if "--final-year-only" in sys.argv[3:]:
    cases=[case for case in cases if case[8]==82]
final_year_results = {}
worst, checked, positive_deficiencies, split_floors = 0., 0, 0, 0
for number, (section, issue, extra, catchup, segmented, shadow, interest, shadow_coi, age, years, annual_extra) in enumerate(cases):
    AGE,YEARS=age,years
    surrender_case=issue=="2018-03-01"
    segment_years = 20 if segmented is True else int(segmented)
    d = scratch / str(number)
    d.mkdir()
    q = [MORT[AGE + y] * (.8 if segmented and y < 5 else 1.)
         for y in range(max(MORT) + 1 - AGE)]
    grow, load, fee = 1.05 ** (1 / 12), .1, 10.
    premium_grow=(1+interest)**(1/12)
    coi = .0005 if shadow_coi else 0.  # annual 6 per 1000, divided by 12
    shadow_factor = grow*(1+coi)
    annual = ((fee+FACE*coi) * sum(shadow_factor ** -m for m in range(12)) / (1 - load) if shadow
              else 2400./12 * sum(premium_grow**-m for m in range(12)))
    gross = [annual if not segmented or y < segment_years else 12000. for y in range(YEARS)]
    required = [2400. if not segmented or y < segment_years else 12000. for y in range(YEARS)]
    a, A = pv_functions(q, YEARS)
    wa, wA = pv_functions(q, len(q))
    whole_nlp = wA[0] / wa[0]
    _, _, all_bounds = step2(q, gross, YEARS, segmented)
    ends = all_bounds[1:] if section not in ("8A", "partial") else [YEARS]
    candidates = []
    for end in ends:
        B, D, _ = step2(q, gross, end, section not in ("8A", "partial"))
        ca, cA = pv_functions(q, end)
        full = [0.] * (12 * end + 1)
        for m in reversed(range(12 * end)):
            full[m] = (fee+FACE*coi+full[m + 1]/grow)/(1+coi) if shadow else required[m // 12] / 12 + full[m + 1]/premium_grow
        candidates.append((end, B, D, cA, (cA[0] / ca[0]) / whole_nlp, full))

    def advance(balance, premium, month):
        if shadow:
            return (balance+premium*(1-load)-fee-max(FACE-max(balance,0),0)*coi)*grow
        return (balance+premium-required[month//12]/12)*premium_grow

    def reverse(balance, premium, month):
        if shadow:
            target=balance/grow-premium*(1-load)+fee
            if target+FACE*coi<0:
                return target+FACE*coi
            if target>FACE:
                return target
            return (target+FACE*coi)/(1+coi)
        return balance/premium_grow-premium+required[month//12]/12

    planned = annual+annual_extra
    actual_from_issue=[0.]*(12*YEARS+1)
    for month in range(12*YEARS):
        actual_from_issue[month+1]=advance(actual_from_issue[month],planned if month%12==0 else 0.,month)
    options = ", select_factors: [.8, .8, .8, .8, .8], segment_mortality_adjustment: .01" if segmented else ""
    (d / "basis.yaml").write_text(f"""label: {{valuation_basis: AG38 independent fixture, regulatory_regime: US statutory unvetted}}
products:
  ul:
    bands:
      - name: test
        issued_from: 2000-01-01
        issued_to: 2019-12-31
        mortality: {root}/tables/USA_Mortality/1980_cso_ultimate_alb.csv
        valuation_rate: {{fixed: {RATE}}}
        options: {{method: net_level, deficiency: svl, table_age_basis: alb, policy_age_basis: alb, timing: terminal_interpolated, ag38_method: method_i_design_{1 if shadow else 2}{options}}}
""")
    if shadow:
        terms = """      kind: shadow_account
      credited_rate_by_policy_year: [.05]
      premium_load_by_policy_year: [.1]
      policy_fee_monthly: 10
      coi_by_attained_age: {start_age: 0, rates: [""" + ",".join(["6" if shadow_coi else "0"] * 121) + "]}\n"
    elif segmented or interest:
        with open(d / "minimum.csv", "w") as f:
            writer = csv.writer(f)
            writer.writerow(["issue_age", "policy_year", "rate"])  # a standard table (TB5)
            writer.writerows([AGE, y, g / FACE * 1000] for y, g in enumerate(required, 1))
        terms = f"      kind: cumulative_premium\n      minimum_premium_annual: {{table: {d}/minimum.csv}}\n      accrual: monthly\n      interest_rate: {interest}\n"
    else:
        terms = f"      kind: specified_premium\n      specified_premium_annual: {annual}\n"
    (d / "assumptions.yaml").write_text(f"""format_version: 2
extends: {model}/us_stat/fixture_ulsg.yaml
universal_life:
  nar_discount_rate: 0
  secondary_guarantees:
    - name: spec
{terms}      to_age: 90
      catch_up: {'allowed' if catchup else 'not_allowed'}
""")
    start_guess = (2026 - int(issue[:4])) * 12 + 2 - int(issue[5:7])
    opening = actual_from_issue[start_guess] + extra
    # Observe the current state, then derive the anniversary states from
    # the declared cash-flow history. No minimum-path subtraction appears
    # in Steps 3–9 or either side of their ratio.
    annual_funding={}
    lower=start_guess//12*12
    balance=opening
    for month in reversed(range(lower,start_guess)):
        balance=reverse(balance,planned if month%12==0 else 0.,month)
    annual_funding[lower//12]=balance
    balance=opening
    for month in range(start_guess,12*YEARS):
        balance=advance(balance,planned if month%12==0 else 0.,month)
        if (month+1)%12==0:
            annual_funding[(month+1)//12]=balance
    columns = next(csv.reader(open(model / "us_stat/fixture_ul.csv"))) + [
        "sg_premiums_paid", "sg_minimum_due", "sg_status", "shadow_account_value", "sg_specified_premium", "premium_pattern"]
    with open(d / "inforce.csv", "w") as f:
        writer = csv.DictWriter(f, fieldnames=columns)
        writer.writeheader()
        writer.writerow(dict(id="oracle", plan_code="UL1", sex="M", issue_age=AGE,
                             issue_date=issue, face=FACE, policy_count=3,
                             premium_mode="annual", pay_years=55, modal_premium=planned,
                             account_value=5000 if surrender_case else (0 if age!=45 else 50000), db_option="A", target_premium=2400,
                             smoker="nonsmoker", shadow_account_value=opening if shadow else "",
                             sg_premiums_paid="" if shadow else max(opening, 0),
                             sg_minimum_due="" if shadow else max(-opening, 0)))
    (d / "projection.yaml").write_text(f"""valuation_date: 2026-01-31
horizon_years: 3
time_step: monthly
scenarios: {{interest: {model}/interest_scenarios.yaml, run: 1}}
lines_of_business:
  - {{name: oracle, product: ul, inforce: inforce.csv, inforce_layout: {model}/inforce/actuarigo_ulsg.yaml, assumptions: assumptions.yaml, reserve_method: us_stat, statutory_basis: basis.yaml}}
""")
    cmd = engine(str(model), ["go", "run", "./cmd/actuarigo", "-projection", str(d / "projection.yaml"),
                              "-financials", "none", "-nonforfeiture", "none", "-detail", "all", "-out", str(d / "out")])
    run = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if run.returncode:
        sys.exit(f"FAIL case {number}: engine failed\n{run.stderr}\n{run.stdout}")
    summary = next(csv.DictReader(open(d / "out/oracle/policy_summary.csv")))
    start = int(summary["duration_months_at_start"])
    rows = list(csv.DictReader(open(d / "out/oracle/oracle_cashflows.csv")))
    if age!=45:
        final_year_results[(section,age,years,segmented,annual_extra)]=float(summary["opening_reserve"])/3
    observed_values={}
    if start%12==0:
        observed_values[start//12]=5000 if surrender_case else (0 if age!=45 else 50000)
    for index,observed in enumerate(rows,1):
        month=start+index
        lives=float(observed["inforce_bom"])-float(observed["deaths"])-float(observed["lapses"])
        if month%12==0 and lives>0:
            observed_values[month//12]=float(observed["account_value_eom"])/lives
    points=list(enumerate(rows,1))
    if surrender_case:
        points.insert(0,(0,dict(inforce_bom="3",deaths="0",lapses="0",account_value_eom="15000",
                               sg_spec_premiums_paid=str(opening),sg_spec_minimum_due="0",sg_spec_pass="1")))
    for m,row in points:
        k = start + m
        if not 0 < k < 12 * YEARS:
            continue
        count = sum(float(row[key]) * sign for key, sign in [("inforce_bom", 1), ("deaths", -1), ("lapses", -1)])
        if count <= 0:
            continue
        # Independently roll actual shadow funding from the given opening;
        # premium-test state is reported per policy by the contract test.
        if shadow:
            raw = opening
            for j in range(m):
                premium = planned if (start + j) % 12 == 0 else 0.
                raw = (raw + premium * (1 - load) - fee - max(FACE-max(raw,0),0)*coi) * grow
        else:
            raw = (float(row["sg_spec_premiums_paid"]) - float(row["sg_spec_minimum_due"]))*premium_grow
        policy_value=float(row["account_value_eom"])/count
        winner = None
        for end, B, D, nsp, nlp_ratio, full in candidates:
            if k >= 12 * end:
                continue
            y, f = divmod(k, 12)
            f /= 12
            # §6C cost to the next annual premium date, after interpolation.
            base_b = max((1 - f) * B[y] + f * B[y + 1], FACE * q[y] * v * (1 - f) if f else 0.)
            base_d = (1 - f) * D[y] + f * D[y + 1]
            shortfall = max(0., -raw) / (1 - load if shadow else 1)

            def adjusted(t):
                b, d = B[t], D[t]
                funding=max(0.,annual_funding[t])
                denominator=full[12*t]
                if section=="8A" and shadow:
                    denominator/=1-load
                ratio=funding/denominator if denominator>0 else 0.
                if section!="8A":
                    ratio=min(1.,.93*ratio)
                reduced = d * max(0., 1 - ratio)
                # The table is read at the endpoint's policy year, not
                # the current cash-value row's month-end charge.
                scheduled=SC[AGE][t]*FACE/1000 if t<len(SC[AGE]) else 0.
                charge=min(max(0.,observed_values.get(t,policy_value)),scheduled)*(1 if section=="8A" else nlp_ratio)
                if section == "8B" and funding >= denominator:
                    charge = 0.
                reserve = min(nsp[t], b + d + ratio * (nsp[t] - b - d)) - charge
                if reserve < b + d:
                    if section != "8E":
                        return b, d
                    reserve = b + d
                return reserve - reduced, reduced

            if section == "partial" or (catchup and shortfall):
                share = max(0., 1 - shortfall / (base_b + base_d)) if catchup and base_b + base_d else 1.
                pair = (base_b * share, base_d * share)
            else:
                b0, d0 = adjusted(y)
                b1, d1 = adjusted(y + 1)
                pair = (max(0., base_b + (1 - f) * (b0 - B[y]) + f * (b1 - B[y + 1])),
                        max(0., base_d + (1 - f) * (d0 - D[y]) + f * (d1 - D[y + 1])))
            if winner is None or sum(pair) > sum(winner):
                winner = pair
        if not catchup and float(row["sg_spec_pass"])==0:
            winner=(0.,0.)
        if m==0:
            actual=float(summary["opening_reserve"])/3
            expected=sum(winner) # zero/low AV makes the SG reserve bind here
            error=abs(actual-expected)/max(1.,abs(expected))
            if error>2e-8:
                sys.exit(f"FAIL surrender-charge opening: got {actual}, expected {expected}")
            worst=max(worst,error)
            continue
        got = tuple(float(row[key]) / count for key in ("sg_basic_reserve_eom", "sg_deficiency_reserve_eom"))
        positive_deficiencies += got[1] > 0
        split_floors += section == "8E" and got[1] < base_d and abs(sum(got) - base_b - base_d) < 1e-6
        for actual, expected in zip(got, winner):
            error = abs(actual - expected) / max(1., abs(expected))
            worst = max(worst, error)
            if not math.isfinite(actual) or error > 2e-8:
                sys.exit(f"FAIL case {number} {section} month {m} (policy month {k}): got {got}, expected {winner}")
        checked += 1
for (section,age,years,segmented,annual_extra),total in final_year_results.items():
    if annual_extra==0:
        continue
    zero=final_year_results[(section,age,years,segmented,0.)]
    increment=total-zero
    if increment < -.00001 or increment > .001+2*(years+1)*annual_extra:
        sys.exit(f"FAIL final-year continuity {section}, age {age}, segment {segmented}, annual extra {annual_extra}: {increment}")
if not checked or not positive_deficiencies or (not split_floors and "--surrender-only" not in sys.argv[3:]):
    sys.exit(f"FAIL: insufficient coverage: {checked} months, {positive_deficiencies} positive deficiencies, {split_floors} 8E split floors")
if ("8E",82,8,False,1.) in final_year_results:
    change=final_year_results[("8E",82,8,False,1.)]-final_year_results[("8E",82,8,False,0.)]
    print(f"Final-year age 82, +$1 annual premium: opening reserve change ${change:.6f} per policy")
print(f"PASS: {checked} AG38 month-ends; {positive_deficiencies} positive deficiencies; {split_floors} 8E split floors; worst relative difference {worst:.3g}")


def check_multiple_guarantees():
    """Model 830 §7 after AG 38's scope ends, two level-premium guarantees."""
    proj = model / "us_stat/fixture_uf3a_multiple.yaml"
    required = model.resolve() == (root / "testdata").resolve()
    required = required or os.environ.get("ACTUARIGO_SHIPPED_FIXTURES") == "1"
    if not proj.is_file():
        if required:
            sys.exit(f"FAIL missing shipped UF3a input {proj}")
        return
    name = "uf3a_legacy_multiple"
    line = yaml.safe_load(proj.read_text())["lines_of_business"]
    if len(line) != 1 or line[0]["name"] != name:
        sys.exit("FAIL UF3a projection must have one legacy UL line")
    contracts = yaml.safe_load((proj.parent / line[0]["assumptions"]).read_text())
    guards = contracts["universal_life"]["secondary_guarantees"]
    expected = [dict(name=label, kind="specified_premium", to_age=age,
                     specified_premium_annual=2400, catch_up="not_allowed")
                for label, age in (("long", 90), ("short", 70))]
    if guards != expected:
        sys.exit("FAIL UF3a expected contract guarantees changed")
    result = scratch / name
    cmd = engine(str(model), ["go", "run", "./cmd/actuarigo", "-projection", str(proj),
                              "-lines", name, "-out", str(result), "-detail", "all",
                              "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    run = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if run.returncode:
        sys.exit(f"FAIL UF3a engine run: {run.stderr}")
    policies = list(csv.DictReader(open(proj.parent / line[0]["inforce"])))
    if len(policies) != 1 or policies[0]["id"] != "UF3A_MULTIPLE":
        sys.exit("FAIL UF3a input must have exactly one UF3A_MULTIPLE record")
    policy = policies[0]
    age, face = int(policy["issue_age"]), float(policy["face"])
    if (age, face, policy["issue_date"]) != (45, FACE, "2021-02-01"):
        sys.exit("FAIL UF3a issue age, face or date changed")
    q = [MORT[age + y] for y in range(45)]
    short = step2(q, [2400.] * 25, 25, False)
    long = step2(q, [2400.] * 45, 45, False)
    case = result / name
    summaries = list(csv.DictReader(open(case / "policy_summary.csv")))
    if len(summaries) != 1 or summaries[0]["id"] != policy["id"] or int(summaries[0]["duration_months_at_start"]) != 60:
        sys.exit("FAIL UF3a must project one policy at month 60")
    rows = list(csv.DictReader(open(case / (policy["id"] + "_cashflows.csv"))))
    if [int(row["month"]) for row in rows] != list(range(1, 361)):
        sys.exit("FAIL UF3a projection months are incomplete or duplicated")
    checked, worst = 0, 0.
    for j, row in enumerate(rows, 1):
        year, month = divmod(60 + j, 12)
        staying = sum(float(row[field]) * sign for field, sign in
                      [("inforce_bom", 1), ("deaths", -1), ("lapses", -1)])
        if month or staying <= 0:
            continue
        choices = [tuple(parts[i][year] for i in (0, 1)) for parts, end in
                   ((long, 45), (short, 25)) if year < end]
        basic, deficiency = max(choices, key=sum, default=(0., 0.))
        model585 = float(row["ul_585_reserve_eom"])
        for got, want in (("sg_basic_reserve_eom", staying * basic),
                          ("sg_deficiency_reserve_eom", staying * deficiency),
                          ("reserve_eom", max(model585, staying * (basic + deficiency)))):
            error = abs(float(row[got]) - want) / max(1., abs(want))
            if not math.isfinite(error):
                sys.exit(f"FAIL UF3a anniversary {year}, {got}: nonfinite difference")
            worst = max(worst, error)
        checked += 1
    if checked != 30 or worst > 2e-8:
        sys.exit(f"FAIL UF3a Model 830 §7: {checked} anniversaries, worst {worst:.3g}")
    print(f"PASS UF3a Model 830 §7: {checked} anniversaries, worst relative difference {worst:.3g}")


if not any(flag in sys.argv[3:] for flag in ("--surrender-only", "--final-year-only")):
    check_multiple_guarantees()
