"""Raw shipped-record Model 585 component check for the legacy UL statutory fixture.

The guaranteed maturity fund, issue expense allowance and each prospective
benefit value are calculated from the raw UL contract, valuation mortality and
raw projected account value. Engine detail is used only as actual comparison.
This is unvetted US statutory work. These calculations have not been vetted. Do not rely on them for valuation reporting.
AG IX, VM-V, IX-C and level-term XXX records are compared by the companion
payout and CRVM checks. AG IX-B special methods and FDA AG 41 use separate
raw-input fixtures and are compared with actual engine output below.
"""
import csv
from collections import defaultdict
import datetime as dt
import math
import os
import subprocess
import sys

import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib import fda_raw, netpremium, ul_death_benefit, ul_raw, ulsg_raw, vm20_raw  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.paid import duration_months  # noqa: E402
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.plumbing import projection_scenarios  # noqa: E402

root, MODEL = model_paths()
TOL = 1e-6  # amount per 1,000 face after printed-output rounding


def rel(base, path):
    return path if os.path.isabs(path) else os.path.normpath(os.path.join(os.path.dirname(base), path))


def checked_ids(actual, expected, label):
    if not expected or any(not x.strip() for x in actual + expected) or len(actual) != len(set(actual)) or len(expected) != len(set(expected)) or set(actual) != set(expected):
        raise ValueError(f"FAIL {label}: blank, missing, duplicate or unexpected record ID")


def compare(actual, expected, face, label):
    if not all(math.isfinite(x) for x in (actual, expected, face)) or face <= 0:
        raise ValueError(f"FAIL {label}: nonfinite amount or invalid face")
    error = abs(actual - expected) * 1000 / face
    if error > TOL:
        raise ValueError(f"FAIL {label}: actual {actual:.10f}, expected {expected:.10f}, difference per 1,000 {error:.3g} > {TOL:g}")
    return error


def annual_value(q, rate, first, end, death, maturity=0.0):
    """Direct prospective death and pure endowment sum at an anniversary."""
    v = 1 / (1 + rate)
    survival, discount, total = 1.0, 1.0, 0.0
    for year in range(first, end):
        discount *= v
        total += survival * q[year] * discount * death[year - first]
        survival *= 1 - q[year]
    return total + survival * discount * maturity


def model585(rec, band, basis_path, raw_basis):
    x, face = int(rec["issue_age"]), float(rec["face"])
    table = vm20_raw.mortality_table(rel(basis_path, band["mortality"]))
    block = table[(rec["sex"], {"nonsmoker": "NS", "smoker": "SM"}[rec["smoker"]], rec.get("uw_class", ""))]
    n = min(ul_raw.COI.last_age, max(block[1])) + 1 - x
    q = [vm20_raw.q_at(block, x, year) for year in range(1, n + 1)]
    floor = float(raw_basis["floor"])
    increasing = rec.get("db_option", "A") == "B"
    interest = float(band["valuation_rate"]["fixed"])
    load = raw_basis["gload"] or raw_basis["load"]
    fee = float(raw_basis["gfee"] if raw_basis["gfee"] is not None else raw_basis["fee"])
    per1000 = raw_basis["gper1000"] or raw_basis["per1000"]
    pct = float(raw_basis["gme"] if raw_basis["gme"] is not None else raw_basis["me"])
    rate_basis = raw_basis["gcoi_basis"] or "annual_divided_by_12"
    if rate_basis not in ("", "annual_divided_by_12", "annual_constant_force", "monthly_per_1000"):
        raise ValueError(f"unsupported raw guaranteed COI basis: {rate_basis}")
    rating = float(raw_basis["coi_rating"](rec)) or 1.0
    flat = float(raw_basis["coi_flat"])
    scale = 12 if rate_basis == "monthly_per_1000" else 1
    # Constant-force tables state annual q, not a force. The other bases
    # retain their annual-sum convention and existing probability cap.
    qg = [min(1.0, max(0.0, (raw_basis["gcoi"](x, year) * rating + flat / scale) * scale / 1000))
          for year in range(1, n + 1)]
    if raw_basis["corridor"] == "gpt":
        corridor = ul_raw.gpt
    elif raw_basis["corridor"] in ("none", "", None):
        corridor = lambda age: 1.0
    else:
        raise ValueError(f"unsupported raw corridor source: {raw_basis['corridor']}")
    def at(values, year):
        return float(values[min(year, len(values) - 1)]) if values else 0.0
    def death(fund, year):
        factor = corridor(x + year)
        if increasing:
            return ul_death_benefit.increasing_benefit(face, fund, factor)
        return max(face, fund, factor * fund)
    def roll(av, premium, year):
        available = av + premium * (1 - at(load, year)) - 12 * (fee + at(per1000, year) * face / 1000)
        available -= pct * max(available, 0)
        qq = qg[year]
        factor = corridor(x + year)
        if increasing:
            return ul_death_benefit.increasing_fund(available, av, qq, floor, face, factor)
        # A factor of one adds no corridor enhancement: retain the original
        # annual risk convention, including when fees erode a covered fund.
        death = max(face, factor * av) if factor > 1 else face
        if qq >= 1 or available * (1 + floor) >= death:
            return available * (1 + floor)
        coi = qq * (death / (1 + floor) - available) / (1 - qq)
        return (available - coi) * (1 + floor)
    def path(start, av, premium):
        funds = [av]
        for year in range(start, n):
            funds.append(roll(funds[-1], premium, year))
        return funds
    lo, hi = 0.0, face
    for _ in range(70):
        mid = (lo + hi) / 2
        if path(0, 0.0, mid)[-1] < face:
            lo = mid
        else:
            hi = mid
    gmp = (lo + hi) / 2
    guaranteed_fund = path(0, 0.0, gmp)
    def benefits(start, av):
        fund = path(start, av, gmp)
        deaths = [death(fund[j + 1], start + j) for j in range(n - start)]
        return annual_value(q, interest, start, n, deaths, fund[-1])
    # Use the shared raw net-premium arithmetic for the annuity-due.
    surv = [1.0]
    for qq in q:
        surv.append(surv[-1] * (1 - qq))
    ann0 = netpremium.present_value([1.0] * n, surv, interest)
    pv0 = benefits(0, 0.0)
    B = q[0] * death(guaranteed_fund[1], 0) / (1 + interest)
    renewal = (pv0 - B) / (ann0 - 1)
    cap_q = [vm20_raw.q_at(block, x + 1, year) for year in range(1, max(block[1]) - x + 1)]
    cap_surv = [1.0]
    for qq in cap_q:
        cap_surv.append(cap_surv[-1] * (1 - qq))
    cap = netpremium.present_value(cap_q, cap_surv, interest, due=False) / netpremium.present_value([1.0] * min(19, len(cap_q)), cap_surv, interest)
    allowance = max(0.0, min(renewal, face * cap) - B)
    vnp = (pv0 + allowance) / ann0
    if os.environ.get("CHECK_VERBOSE") == "1":
        print(f"  {rec['id']}: n {n}, gmp {gmp:.9f}, fund1 {guaranteed_fund[1]:.9f}, pvfb0 {pv0:.9f}, ann {ann0:.9f}, B {B:.9f}, renewal {renewal:.9f}, cap {face*cap:.9f}, allowance {allowance:.9f}, vnp {vnp:.9f}")
    def terminal(t, av):
        if t >= n:
            return 0.0
        g = guaranteed_fund[t]
        ratio = min(1.0, max(av, 0.0) / g) if g > 0 else 1.0
        axt = netpremium.present_value([1.0] * (n - t),
                                       [s / surv[t] for s in surv[t:]], interest)
        A = benefits(t, max(g, av))
        regular = ratio * (A - pv0 * axt / ann0) - allowance * axt * ratio / ann0
        alternative = ratio * (A - gmp * axt) if gmp < vnp else -math.inf
        return max(regular, alternative, 0.0)
    def month(k, av):
        y, fraction = divmod(k, 12)
        fraction /= 12
        return (1 - fraction) * terminal(y, av) + fraction * terminal(y + 1, av)
    # Expose independently calculated components for closed-form self-checks,
    # never values read from engine output. Reuse this same roll/path below.
    month.components = dict(gmp=gmp, fund=guaranteed_fund, pv0=pv0, B=B,
                            allowance=allowance, annual_q=qg)
    month.roll, month.path = roll, path
    return month


def check_model585_controls():
    """Closed-form synthetic contracts exercise the same raw oracle, without Go."""
    folder = mkdtemp(prefix="actuarigo_585_control_")
    def contract(age, years, corridor="gpt", **overrides):
        table = os.path.join(folder, f"mort_{age}_{years}.csv")
        with open(table, "w", newline="") as handle:
            handle.write("# actuarigo table: 1\n# past last column: continue_by_attained_age\n")
            writer = csv.writer(handle)
            writer.writerow(["sex", "smoker", "issue_age", "policy_year", "rate"])
            for aa in range(age - 1, age + years - 1):
                writer.writerow(["M", "NS", aa, 1, .05])
                writer.writerow(["M", "NS", aa, 2, .05])
        raw = dict(floor=.04, gload=[0.0], load=[0.0], gfee=0.0, fee=0.0,
                   gper1000=[0.0], per1000=[0.0], gme=0.0, me=0.0,
                   gcoi=lambda x, y: 100.0, gcoi_basis="annual_constant_force",
                   coi_rating=lambda rec: 1.0, coi_flat=0.0, corridor=corridor)
        raw.update(overrides)
        rec = dict(id=f"closed_{age}_{years}", issue_age=str(age), face="1000",
                   sex="M", smoker="nonsmoker", uw_class="")
        return model585(rec, dict(mortality=table, valuation_rate=dict(fixed=.03)), table, raw)
    def exact(label, actual, expected):
        if not math.isclose(actual, expected, rel_tol=0.0, abs_tol=1e-9):
            raise ValueError(f"FAIL closed-form {label}: {actual:.12f}, expected {expected:.12f}")
    face, v, survival = 1000.0, 1 / 1.03, .95
    alpha, beta = 1.04 / .9, .1 * face / .9
    # Years 1/2 are face-driven; the last is corridor-driven for factor2.5.
    for years, age, factors in ((3, 20, (1.0, 1.0, 1.0)),
                                (3, 20, (2.5, 2.5, 2.5)),
                                (2, 20, (2.5, 2.5)),
                                (3, 44, (2.22, 2.15, 2.09))):
        factor = factors[-1]
        value = contract(age, years, "none" if factor == 1 else "gpt")
        eta = alpha - .1 * factor / .9
        if years == 3:
            a2, b2 = alpha * (alpha + 1), -beta * (alpha + 1)
            a3, b3 = ((alpha * (a2 + 1), alpha * b2 - beta) if factor == 1
                      else (eta * a2 + alpha, eta * b2))
            premium = (face - b3) / a3
            f1, f2 = alpha * premium - beta, a2 * premium + b2
            funds = (0.0, f1, f2, face)
            d1, d2, d3 = max(face, factors[0] * f1), max(face, factors[1] * f2), factors[2] * face
            pv0 = .05 * v * d1 + survival * .05 * v**2 * d2 + survival**2 * .05 * v**3 * d3 + survival**3 * v**3 * face
            e1, e2, e3 = ((1.04, 1.04, 1.04) if factor == 1
                          else tuple(alpha - .1 * c / .9 for c in factors))
            addition = 1.04 * premium if factor == 1 else alpha * premium
            g1 = e1 * 800 + addition
            g2 = e2 * e1 * 800 + addition * (1 + e2)
            g3 = e3 * e2 * e1 * 800 + addition * (1 + e3 + e3 * e2)
            benefit = (.05 * v * max(face, factors[0] * g1) + survival * .05 * v**2 * max(face, factors[1] * g2)
                       + survival**2 * .05 * v**3 * max(face, factors[2] * g3) + survival**3 * v**3 * g3)
            annuity = 1 + survival * v + survival**2 * v**2
        else:
            premium = (face + eta * beta) / (alpha * (eta + 1))
            f1 = alpha * premium - beta
            funds = (0.0, f1, face)
            d1, d2 = factor * f1, factor * face
            pv0 = .05 * v * d1 + survival * .05 * v**2 * d2 + survival**2 * v**2 * face
            g1 = eta * 800 + alpha * premium
            g2 = eta**2 * 800 + alpha * premium * (1 + eta)
            benefit = .05 * v * factor * g1 + survival * .05 * v**2 * factor * g2 + survival**2 * v**2 * g2
            annuity = 1 + survival * v
            if d1 <= face:
                raise ValueError("FAIL closed-form first-year corridor control does not bind")
        exact("GMP", value.components["gmp"], premium)
        for actual, expected in zip(value.components["fund"], funds):
            exact("fund", actual, expected)
        exact("benefit PV", value.components["pv0"], pv0)
        exact("first-year B", value.components["B"], .05 * v * d1)
        exact("allowance", value.components["allowance"], 0.0)
        expected = max(0.0, benefit - pv0, benefit - premium * annuity if premium < pv0 / annuity else -math.inf)
        exact("reserve on fund800", value(0, 800), expected)
        print(f"Closed-form Model585: issue {age}, years {years}, factors {factors}, GMP {premium:.12f}, PVFB {pv0:.12f}, B {.05*v*d1:.12f}, reserve {expected:.12f}")
    # The neutral GPT tail must preserve the fee/risk convention exactly.
    neutral = contract(95, 3, floor=0.0, gfee=500 / 12)
    exact("neutral-factor fee fund", neutral.roll(2000, 0, 0), 1500.0)
    # Independent annual rate expectations, including rating/flat and cap1.
    for basis, rate, rating, flat, expected in (
            ("annual_constant_force", 200, 1, 0, .2),
            ("annual_divided_by_12", 200, 1, 0, .2),
            ("annual_constant_force", 200, 0, 0, .2),
            ("monthly_per_1000", 50, 1, 0, .6),
            ("monthly_per_1000", 200, 1, 0, 1.0),
            ("annual_constant_force", 200, 1.1, 2, .222),
            ("monthly_per_1000", 50, 1.1, 2, .662)):
        value = contract(20, 3, "none", gcoi_basis=basis, gcoi=lambda x, y, r=rate: r,
                         coi_rating=lambda rec, r=rating: r, coi_flat=flat)
        exact("annual COI", value.components["annual_q"][0], expected)
    # Long nonbinding GPT contract: affine face-driven fund recurrence.
    plain = contract(20, 78, "none", floor=.02, gload=[.1], gfee=1.0,
                     gcoi=lambda x, y: 40.0)
    corridor = contract(20, 78, floor=.02, gload=[.1], gfee=1.0,
                        gcoi=lambda x, y: 40.0)
    aa, bb = 1.02 / .96, .04 * face / .96
    series = (aa**78 - 1) / (aa - 1)
    exact("long-contract GMP", plain.components["gmp"], (face / series + aa * 12 + bb) / (.9 * aa))
    if any(ul_raw.gpt(20 + y) * fund > max(face, fund) for y, fund in enumerate(corridor.components["fund"][1:])):
        raise ValueError("FAIL nonbinding closed-form control binds")
    if plain.components["fund"][5] < 1:
        raise ValueError("FAIL nonbinding control opening fund exceeds guaranteed fund")
    if (plain.components != corridor.components or plain(60, 1) != corridor(60, 1)
            or plain.path(0, 0, face) == corridor.path(0, 0, face)):
        raise ValueError("FAIL nonbinding GMP/fund/benefit identity or high-trial contrast")
    print(f"Closed-form controls PASS: force q0.2 -> annual0.2 (not {1-math.exp(-.2):.12f}); other-basis cap1; neutral fee; nonbinding exact identity")


def check_ag41():
    """Model 805/AG 41 cash-value floor on a raw FDA contract with redetermination.

    Source: NAIC Model 805 §4 and AG 41 (AP&P Manual Appendix C, March 2026).
    Only the fixture's 5-year CMT cells enter; no external value is claimed.
    """
    proj = f"{root}/testdata/audit2_s5/ag41_projection.yaml"
    doc = yaml.safe_load(open(proj))
    line = doc["lines_of_business"][0]
    raw = list(csv.DictReader(open(rel(proj, line["inforce"]))))
    if len(raw) != 1 or raw[0]["id"] != "AG41_D1_M65":
        raise ValueError("FAIL AG 41 raw fixture record missing or duplicated")
    rec = raw[0]
    valuation = dt.date.fromisoformat(str(doc["valuation_date"]))
    duration = duration_months(dt.date.fromisoformat(rec["issue_date"]), valuation)
    basis_path = rel(proj, line["assumptions"])
    def load(path):
        d = yaml.safe_load(open(path))
        parent = d.pop("extends", None)
        if not parent:
            return d
        base = load(rel(path, parent))
        def merge(a, b):
            out = dict(a)
            for k, v in b.items():
                out[k] = merge(out[k], v) if isinstance(v, dict) and isinstance(out.get(k), dict) else v
            return out
        return merge(base, d)
    terms = load(basis_path)["account_value"]
    credit = terms["crediting"]
    contract = terms["contract"]
    minimum = contract["minimum_cash_value"]
    model = minimum["rate"]["model805"]
    every = int(minimum["redetermination"]["every_years"])
    cmt_rows = list(csv.DictReader(r for r in open(rel(basis_path, minimum["redetermination"]["cmt_series"])) if not r.startswith("#")))
    cmts = {int(r["year"]): float(r["cmt_5y"]) for r in cmt_rows}
    rate_of = lambda cmt: max(float(model["floor"]), min(.03, cmt - .0125))
    issue_rate = rate_of(float(model["cmt"]))
    if not math.isclose(issue_rate, .025, abs_tol=1e-12):
        raise ValueError("FAIL AG 41 fixture issue minimum rate changed")
    issue = dt.date.fromisoformat(rec["issue_date"])
    rates = []
    current = issue_rate
    for k in range(1, duration + 12 * int(doc["horizon_years"]) + 2):
        if (k - 1) % (12 * every) == 0 and k > 1:
            current = rate_of(cmts.get(issue.year + (k - 1) // 12, float(model["cmt"])))
        rates.append(current)
    out = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", line["name"], "-out", out,
                             "-detail", "all", "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    p = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise ValueError(f"FAIL AG 41 engine run: {p.stderr[-300:]}")
    folder = f"{out}/{line['name']}"
    ids = [r["id"] for r in csv.DictReader(open(f"{folder}/policy_summary.csv"))]
    checked_ids(ids, [rec["id"]], "AG 41")
    actual = list(csv.DictReader(open(f"{folder}/{rec['id']}_cashflows.csv")))
    if len(actual) != 48 or any(int(r["month"]) != t + 1 for t, r in enumerate(actual)):
        raise ValueError("FAIL AG 41 missing or duplicate output month")
    g = float(rec["modal_premium"]) * float(minimum["premium_pct"]) * (1 + issue_rate) ** (duration / 12)
    av = float(rec["account_value"])
    charges = [float(x) for x in contract["surrender_charge_by_policy_year"]]
    valuation_basis = yaml.safe_load(open(rel(proj, "ag41_basis.yaml")))
    discount = float(valuation_basis["products"]["fda"]["bands"][0]["surrender_rate"]["fixed"])
    fda_raw.configure(root)
    experience_basis = fda_raw.load_fixture_basis(f"{MODEL}/us_stat/d1_fda.yaml")
    _, projected, _ = fda_raw.project(experience_basis, rec)
    comparison_count, binding, worst, reserve_worst = 0, 0, 0.0, 0.0
    for t, row in enumerate(actual):
        k = duration + t + 1
        av *= (1 + float(credit["issue"]["rate"])) ** (1 / 12)
        g *= (1 + rates[k - 1]) ** (1 / 12)
        charge = charges[min(k // 12, len(charges) - 1)]
        surrender = av * (1 - charge)
        want = max(surrender, g)
        if g > surrender:
            binding += 1
        worst = max(worst, compare(float(row["cash_value_per_policy_eom"]), want,
                                   float(rec["modal_premium"]), f"AG41 month {t+1} cash value"))
        # Under AG XLI the rate known at the valuation point stays in the
        # forward minimum, even though the contractual path later takes the
        # redetermination CMT. Zero valuation mortality and the matching
        # purchase table leave only the minimum's direct election values.
        known = rates[k]
        first = (k // 12 + 1) * 12
        election = [g * ((1 + known) / (1 + discount)) ** ((m - k) / 12)
                    for m in (first + 12 * j for j in range(4))]
        reserve_pp = max([g] + election)
        expected_reserve = projected[t]["_stay"] * reserve_pp
        reserve_worst = max(reserve_worst, compare(float(row["reserve_eom"]), expected_reserve,
                                                   float(rec["modal_premium"]), f"AG41 month {t+1} reserve"))
        comparison_count += 1
    if binding < 12:
        raise ValueError(f"FAIL AG 41 minimum binds only {binding} months")
    print(f"AG 41: {comparison_count} cash-value and {comparison_count} reserve comparisons, {binding} minimum-bound months, worst {max(worst,reserve_worst):.3e} per 1,000")


def check_ag9b():
    """AG IX-B ¶6(a) split: direct prospective PV of periodic and lump portions."""
    proj = f"{root}/testdata/audit2_s5/ag9b_projection.yaml"
    doc = yaml.safe_load(open(proj))
    line = doc["lines_of_business"][0]
    raw = list(csv.DictReader(open(rel(proj, line["inforce"]))))
    if len(raw) != 1 or raw[0]["id"] != "AG9B_LUMP":
        raise ValueError("FAIL AG IX-B raw record missing or duplicated")
    rec = raw[0]
    duration = duration_months(dt.date.fromisoformat(rec["issue_date"]), dt.date.fromisoformat(str(doc["valuation_date"])))
    basis_file = rel(proj, "ag9b_basis.yaml")
    basis = yaml.safe_load(open(basis_file))
    band = basis["products"]["spia"]["bands"][0]
    if band["options"]["ag9b_method"] != "split":
        raise ValueError("FAIL AG IX-B split option changed")
    rate_file = rel(basis_file, basis["rate_tables"][band["deferred_valuation_rate"]["table"]])
    rate_rows = list(csv.DictReader(r for r in open(rate_file) if not r.startswith("#")))
    def rate(month):
        years = (month + 11) // 12
        bucket = "le5" if years <= 5 else "5to10" if years <= 10 else "10to20" if years <= 20 else "gt20"
        found = [r for r in rate_rows if int(r["issue_year"]) == dt.date.fromisoformat(rec["issue_date"]).year and r["duration_band"] == bucket]
        if len(found) != 1:
            raise ValueError(f"FAIL AG IX-B rate for {bucket} missing or duplicated")
        return float(found[0]["rate"])
    interval = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}[rec["annuity_frequency"]]
    count = 12 * int(rec["certain_years"]) // interval
    first = 12 if not rec["first_payment_date"] else ((dt.date.fromisoformat(rec["first_payment_date"]).year - dt.date.fromisoformat(rec["issue_date"]).year) * 12
                                                     + dt.date.fromisoformat(rec["first_payment_date"]).month - dt.date.fromisoformat(rec["issue_date"]).month)
    regular = [(first + interval * j, float(rec["annuity_payment"])) for j in range(count)]
    lumps = []
    for field in rec["lump_sums"].split(";"):
        if field:
            m, value = field.split(":")[:2]
            lumps.append((int(m), float(value)))
    # The two 40,000 amounts cause growth above the AG IX 115% condition;
    # the regular 5,000 amounts remain the passing annuity portion.
    totals = {m: amount + next((v for lm, v in lumps if lm == m), 0.0) for m, amount in regular}
    if max(totals[m] / totals[m - interval] for m in totals if m - interval in totals) <= 1.15:
        raise ValueError("FAIL AG IX-B fixture no longer fails the 115% test")
    out = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", line["name"], "-out", out,
                             "-detail", "all", "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    p = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise ValueError(f"FAIL AG IX-B engine run: {p.stderr[-300:]}")
    folder = f"{out}/{line['name']}"
    ids = [r["id"] for r in csv.DictReader(open(f"{folder}/policy_summary.csv"))]
    checked_ids(ids, [rec["id"]], "AG IX-B")
    actual = list(csv.DictReader(open(f"{folder}/{rec['id']}_cashflows.csv")))
    if len(actual) != 300 or any(int(r["month"]) != t + 1 for t, r in enumerate(actual)):
        raise ValueError("FAIL AG IX-B missing or duplicate output month")
    worst = 0.0
    for t, row in enumerate(actual):
        T = duration + t + 1  # reserve at the next policy month, before that month's payment
        expected = sum(amount / (1 + rate(first)) ** ((m - T) / 12) for m, amount in regular if m >= T)
        expected += sum(amount / (1 + rate(m)) ** ((m - T) / 12) for m, amount in lumps if m >= T)
        worst = max(worst, compare(float(row["reserve_eom"]), expected, float(rec["single_premium"]), f"AG IX-B month {t+1}"))
    print(f"AG IX-B: 1 raw split contract, {len(actual)} actual reserve comparisons, worst {worst:.3e} per 1,000")


def check_xxx():
    """Model 830 one-segment level-term reserve at each shipped anniversary.

    The fixture's two post-2000 term records have one level premium segment;
    their statutory basic reserve is the direct CRVM prospective value. This
    does not claim segmented, post-level, or unusual cash-value coverage.
    """
    proj = f"{MODEL}/us_stat/projection_us_stat.yaml"
    doc = yaml.safe_load(open(proj))
    line = next(x for x in doc["lines_of_business"] if x["name"] == "us_term")
    basis_path = rel(proj, "fixture_basis.yaml")
    basis = yaml.safe_load(open(basis_path))
    records = [r for r in csv.DictReader(open(rel(proj, line["inforce"])))
               if dt.date.fromisoformat(r["issue_date"]) >= dt.date(2000, 1, 1)]
    if sorted(r["id"] for r in records) != ["T20_M40_C", "T20_M45_B"]:
        raise ValueError("FAIL Model 830 shipped term records missing or duplicated")
    assumption_path = rel(proj, line["assumptions"])
    assumptions = yaml.safe_load(open(assumption_path))
    experience_path = rel(assumption_path, assumptions["mortality"]["table"])
    if not os.path.exists(experience_path):
        experience_path = f"{root}/tables/" + experience_path.split("tables/", 1)[1]
    out = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", line["name"], "-out", out,
                             "-detail", "all", "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    p = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise ValueError(f"FAIL Model 830 engine run: {p.stderr[-300:]}")
    folder = f"{out}/{line['name']}"
    output_ids = [r["id"] for r in csv.DictReader(open(f"{folder}/policy_summary.csv"))]
    raw_ids = [r["id"] for r in csv.DictReader(open(rel(proj, line["inforce"]))) ]
    checked_ids(output_ids, raw_ids, "Model 830")
    counts = 0
    worst = 0.0
    for rec in records:
        issue = dt.date.fromisoformat(rec["issue_date"])
        x, face, n = int(rec["issue_age"]), float(rec["face"]), int(rec["coverage_years"])
        band = next(b for b in basis["products"]["term"]["bands"]
                    if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"])))
        if band["options"].get("model_830", True) is False:
            raise ValueError(f"FAIL {rec['id']}: XXX disabled")
        rate_spec = band["valuation_rate"]
        if "fixed" in rate_spec:
            interest = float(rate_spec["fixed"])
        else:
            series = basis["rate_tables"][rate_spec["table"]]
            rates = list(csv.DictReader(r for r in open(rel(basis_path, series)) if not r.startswith("#")))
            found = [r for r in rates if int(r["issue_year"]) == issue.year and r["duration_band"] == "10to20"]
            if len(found) != 1:
                raise ValueError(f"FAIL {rec['id']}: issue valuation rate missing or duplicated")
            interest = float(found[0]["rate"])
        table = vm20_raw.mortality_table(rel(basis_path, band["mortality"]))
        block = table[(rec["sex"], "NS", "")]
        q = [vm20_raw.q_at(block, x, year) for year in range(1, n + 1)]
        cap_q = [vm20_raw.q_at(block, x + 1, year) for year in range(1, max(block[1]) - x + 1)]
        terminal, _ = netpremium.crvm_annual(q, [face] * n, [float(rec["modal_premium"])] * n,
                                             interest, cap_q)
        duration, lives = vm20_raw.traditional_counts(rec, assumptions, experience_path, 600,
                                                       dt.date.fromisoformat(str(doc["valuation_date"])), 12 * n)
        actual = list(csv.DictReader(open(f"{folder}/{rec['id']}_cashflows.csv")))
        if len(actual) != len(lives) or any(int(r["month"]) != t + 1 for t, r in enumerate(actual)):
            raise ValueError(f"FAIL {rec['id']}: missing or duplicate output month")
        for t, row in enumerate(actual):
            k = duration + t + 1
            if k >= 12 * n or k % 12:
                continue
            expected = terminal[k // 12] * lives[t][1]
            worst = max(worst, compare(float(row["reserve_eom"]), expected, face, f"Model 830 {rec['id']} month {t+1}"))
            counts += 1
    if counts < 20:
        raise ValueError(f"FAIL Model 830 only {counts} anniversary comparisons")
    print(f"Model 830 XXX: 2 shipped one-segment term records, {counts} actual anniversary comparisons, worst {worst:.3e} per 1,000")


def check_ag9():
    """AG IX rate classification on the shipped lump-sum certain annuity."""
    proj = f"{MODEL}/us_stat/projection_us_stat.yaml"
    doc = yaml.safe_load(open(proj))
    line = next(x for x in doc["lines_of_business"] if x["name"] == "us_spia")
    raw = [r for r in csv.DictReader(open(rel(proj, line["inforce"]))) if r["id"] == "LUMP_C20_M45"]
    if len(raw) != 1:
        raise ValueError("FAIL AG IX shipped lump-sum record missing or duplicated")
    rec = raw[0]
    basis = yaml.safe_load(open(rel(proj, "fixture_basis.yaml")))
    band = next(b for b in basis["products"]["spia"]["bands"]
                if str(b["issued_from"]) <= rec["issue_date"] <= str(b["issued_to"]))
    regular = [(12 * (j + 1), float(rec["annuity_payment"])) for j in range(int(rec["certain_years"]))]
    lumps = [(int(a), float(b)) for a, b in (item.split(":")[:2] for item in rec["lump_sums"].split(";"))]
    amounts = {m: a + next((v for lm, v in lumps if lm == m), 0.0) for m, a in regular}
    worst_ratio = max(amounts[m] / amounts[m - 12] for m in amounts if m - 12 in amounts)
    if worst_ratio <= 1.15:
        raise ValueError("FAIL AG IX fixture no longer fails the 115% test")
    out = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", line["name"], "-out", out,
                             "-detail", "all", "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    p = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise ValueError(f"FAIL AG IX engine run: {p.stderr[-300:]}")
    folder = f"{out}/{line['name']}"
    ids = [r["id"] for r in csv.DictReader(open(f"{folder}/policy_summary.csv"))]
    expected_ids = [r["id"] for r in csv.DictReader(open(rel(proj, line["inforce"]))) ]
    checked_ids(ids, expected_ids, "AG IX")
    actual = list(csv.DictReader(open(f"{folder}/{rec['id']}_cashflows.csv")))
    if not actual or any(int(r["month"]) != j + 1 for j, r in enumerate(actual)):
        raise ValueError("FAIL AG IX missing or duplicate monthly output")
    # Every remaining payment is guaranteed; derive its valuation policy
    # month from the raw issue and projection valuation dates.
    T = duration_months(dt.date.fromisoformat(rec["issue_date"]),
                        dt.date.fromisoformat(str(doc["valuation_date"]))) + 1
    count = float(rec["policy_count"])
    def value(interest):
        return count * sum(a / (1 + interest) ** ((m - T) / 12) for m, a in amounts.items() if m >= T)
    deferred = value(float(band["deferred_valuation_rate"]["fixed"]))
    immediate = value(float(band["valuation_rate"]["fixed"]))
    got = float(actual[0]["reserve_eom"])
    error = compare(got, deferred, float(rec["single_premium"]), "AG IX deferred-rate lump contract")
    if abs(got - immediate) < 1000:
        raise ValueError("FAIL AG IX deferred/immediate contrast is not material")
    print(f"AG IX: {rec['id']} actual {got:.6f}, raw deferred {deferred:.6f}, immediate alternative {immediate:.6f}, worst {error:.3e} per 1,000")


def check_model585_line(filename, name, expected_ids, *, check_opening=False, probe=""):
    proj = f"{MODEL}/us_stat/{filename}"
    doc = yaml.safe_load(open(proj))
    line = next(x for x in doc["lines_of_business"] if x["name"] == name)
    basis_path = rel(proj, "fixture_basis.yaml")
    basis = yaml.safe_load(open(basis_path))
    band = basis["products"]["ul"]["bands"][0]
    raw = list(csv.DictReader(open(rel(proj, line["inforce"]))))
    ids = [r["id"] for r in raw]
    checked_ids(ids, expected_ids, name)
    out = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", name, "-out", out,
                             "-detail", "all", "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    p = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise ValueError(f"FAIL US statutory UL engine run: {p.stderr[-300:]}")
    output = f"{out}/{name}"
    if probe not in ("", "amount", "nan", "missing", "duplicate", "missing_detail", "duplicate_detail", "opening", "truncate", "blank_id"):
        raise ValueError(f"unknown mutation probe {probe}")
    summaries = list(csv.DictReader(open(f"{output}/policy_summary.csv")))
    if probe == "missing":
        summaries.pop()
    elif probe == "duplicate":
        summaries.append(dict(summaries[0]))
    elif probe == "opening":
        summaries[0]["opening_reserve"] = "nan"
    elif probe == "blank_id":
        summaries[0]["id"] = " "
    actual_ids = [r["id"] for r in summaries]
    checked_ids(actual_ids, ids, "US statutory UL")
    raw_basis = ul_raw.load_fixture_basis(rel(proj, line["assumptions"]), projection_scenarios(proj))
    ulsg_raw.configure(root, MODEL)
    raw_guarantee_basis = ulsg_raw.load_fixture_basis(rel(proj, line["assumptions"]), projection_scenarios(proj))
    worst, checks = 0.0, 0
    for rec in raw:
        if float(rec["account_value"]) == 0:
            duration, projected, _, _, _ = ulsg_raw.project(raw_guarantee_basis, defaultdict(str, rec))
        else:
            duration, projected, _ = ul_raw.project(raw_basis, rec)
        reserve = model585(rec, band, basis_path, raw_basis)
        summary = next(s for s in summaries if s["id"] == rec["id"])
        opening = float(summary["opening_reserve"])
        if not math.isfinite(opening):
            raise ValueError(f"FAIL {rec['id']}: nonfinite total opening reserve")
        if check_opening:
            want = float(rec["policy_count"]) * reserve(duration, float(rec["account_value"]))
            worst = max(worst, compare(opening, want, float(rec["face"]), f"{rec['id']} opening 585"))
            checks += 1
        actual = list(csv.DictReader(open(f"{output}/{rec['id']}_cashflows.csv")))
        if rec["id"] == ids[0] and probe == "missing_detail":
            actual.pop(0)
        elif rec["id"] == ids[0] and probe == "duplicate_detail":
            actual.insert(0, dict(actual[0]))
        elif rec["id"] == ids[0] and probe == "truncate":
            actual.pop()
        if rec["id"] == ids[0] and probe in ("amount", "nan"):
            actual[0]["ul_585_reserve_eom"] = "nan" if probe == "nan" else str(float(actual[0]["ul_585_reserve_eom"]) + 1000)
        if len(actual) != len(projected) or any(int(r["month"]) != t + 1 for t, r in enumerate(actual)):
            raise ValueError(f"FAIL {rec['id']}: missing or duplicate month")
        for t, (r, expected_row) in enumerate(zip(actual, projected)):
            count = expected_row["_stay"]
            av = expected_row["account_value_eom"] / count if count > 0 else 0.0
            want = count * reserve(duration + t + 1, av)
            worst = max(worst, compare(float(r["ul_585_reserve_eom"]), want, float(rec["face"]), f"{rec['id']} month {t+1} 585"))
            checks += 1
    print(f"Model 585 {name}: {len(raw)} raw UL records, {checks} comparisons, worst {worst:.3e} per 1,000 (tolerance {TOL:g})")


def run():
    ul_raw.configure(root, MODEL)
    check_model585_controls()
    check_model585_line("projection_us_stat.yaml", "us_ul",
                        ["UL_SG_M45", "UL_SG_M55_ZEROAV", "UL_SG_F40", "UL_CORRIDOR_M45"],
                        probe=os.environ.get("AUDIT2_S5_PROBE", ""))
    check_model585_line("fixture_uf1d.yaml", "uf1d_legacy", ["UL_DB_B_LEGACY"], check_opening=True)
    check_ag41()
    check_ag9b()
    check_xxx()
    check_ag9()


if __name__ == "__main__":
    try:
        run()
    except (ValueError, KeyError, OSError, AssertionError) as exc:
        print(str(exc) if str(exc).startswith("FAIL") else f"FAIL {exc}")
        sys.exit(1)
