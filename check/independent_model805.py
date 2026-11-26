"""Independent check of the Model 805 options of a deferred annuity's minimum cash value (USL01_2d).

Runs the Go engine on the FDA test fixture with minimum_cash_value's Model 805 keys set, and
recomputes, with no code shared with the engine and from the method as the spec writes it
(USL01_2d_model805_completion; Appendix A D7):

  - the rate: the 5-year CMT in whole basis points (read from the text, exactly), rounded to the
    nearest 5 bp (ties up), less 125 bp and the indexed extra reduction, at most 300 bp and at
    least the floor; a CMT series is read at the calendar year months_before_issue months before
    the issue date; redetermined every every_years from its own series at the year of the
    redetermination date less the same months (a year the series lacks holds the rate);
  - the minimum, per policy, month by month from issue: (87.5% - premium tax) of the single
    premium, grown at (1 + r)^(tau/12) to tau, the fee off at tau (monthly: annual_fee / 12;
    start_of_year: annual_fee in a policy year's first month), never below 0, grown at
    (1 + r)^((1 - tau)/12) to the month-end, and with end_of_year annual_fee off at the end of a
    policy year's last month, never below 0;
  - maturity_paid_up_income (policy_summary.csv): the minimum at the start of policy month 12n,
    n = maturity_years or max(70 - issue age, 10), over the whole life annual annuity-due at the
    issue age + n on 2012 IAM Period (the record's sex) at the income rate, until q = 1; blank
    when 12n is not after the projection start;
  - the run log: one note per line that the Model 805 options are unvetted, and the Section 6
    warning naming every record at policy month 0 (a 100% surrender charge schedule is below any
    positive minimum at issue).

The fixture's contracts take a 100% surrender charge for 60 years, no free amount, no partial
withdrawals and no MVA, so the cash value paid (cash_value_per_policy_eom) is the minimum
itself: the check reads the engine's minimum from it. Three runs:

  a   series CMT (3 months before issue), floor 0.15%, fee 50 at the start of the year, 1% premium
      tax, redetermined every 5 years, the Section 6 test, income on the deemed maturity
  b   CMT 4.12% (rounds to 4.10%), floor 1%, indexed extra reduction 1%, fee 40 at the end of the
      year, income at 12 years
  c   series CMT (no lag), floor 1%, fee 30 monthly, 2% premium tax

Tolerance: 1e-9 relative on the monthly minimum, 1e-6 on the income (6 decimals). Usage, from the
repo root: python3 check/independent_model805.py ."""
import csv
import datetime as dt
import os
import subprocess
import sys
from decimal import Decimal

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import decrement_dicts
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.paid import duration_months  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402

root, MODEL = model_paths()
VAL = dt.date(2026, 1, 31)
N = 600
TAU = 0.5
PCT = 0.875

# CMT series, illustrative (not the published H.15 series): issue years 2018-2026 and
# redetermination years, some left out on purpose.
ISSUE_SERIES = {2018: "0.0285", 2019: "0.0256", 2020: "0.0137", 2021: "0.0088", 2022: "0.0412",
                2023: "0.0388", 2024: "0.0402", 2025: "0.0398", 2026: "0.0375"}
REDET_SERIES = {2024: "0.0200", 2025: "0.0333", 2027: "0.0150", 2029: "0.0525", 2030: "0.0410"}

VARIANTS = {
    "a": dict(cmt=("series", ISSUE_SERIES, 3), floor="0.0015", extra="0", fee=50.0, timing="start_of_year", tax=0.01,
              redet=(5, REDET_SERIES), pv_test=True, income=(0.015, None)),
    "b": dict(cmt=("fixed", "0.0412"), floor="0.01", extra="0.01", fee=40.0, timing="end_of_year", tax=0.0,
              redet=None, pv_test=False, income=(0.02, 12)),
    "c": dict(cmt=("series", ISSUE_SERIES, 0), floor="0.01", extra="0", fee=30.0, timing="monthly", tax=0.02,
              redet=None, pv_test=False, income=None),
}


def bp(text):
    """A decimal rate's text as whole basis points, exactly."""
    x = Decimal(text) * 10000
    assert x == x.to_integral_value(), text
    return int(x)


def model805_bp(cmt, floor, extra):
    rounded = (cmt + 2) // 5 * 5  # nearest 5 bp, ties up (2.5 bp cannot occur on whole bp)
    return max(floor, min(300, rounded - 125 - extra))


def cmt_year(d, lag):
    return d.year + (d.month - 1 - lag) // 12


def add_years(d, n):
    try:
        return d.replace(year=d.year + n)
    except ValueError:  # 29 February: the 1st of March, as Go's AddDate
        return dt.date(d.year + n, 3, 1)


def write_series(path, s):
    with open(path, "w") as f:
        f.write("# illustrative CMT values for check/independent_model805.py, not a published series\nyear,cmt_5y\n")
        for y in sorted(s):
            f.write(f"{y},{s[y]}\n")


def minimum_block(v, d):
    if v["cmt"][0] == "fixed":
        cmt = v["cmt"][1]
    else:
        cmt = f"{{series: {d}/issue_cmt.csv, months_before_issue: {v['cmt'][2]}}}"
    out = (f"    minimum_cash_value:\n      premium_pct: {PCT}\n"
           f"      rate: {{model805: {{cmt: {cmt}, floor: {v['floor']}, indexed_extra_reduction: {v['extra']}}}}}\n"
           f"      annual_fee: {v['fee']}\n      fee_timing: {v['timing']}\n      premium_tax_pct: {v['tax']}\n")
    if v["redet"]:
        out += f"      redetermination: {{every_years: {v['redet'][0]}, cmt_series: {d}/redet_cmt.csv}}\n"
    if v["pv_test"]:
        out += "      present_value_test: {maturity_years: 10}\n"
    if v["income"]:
        rate, years = v["income"]
        out += f"      maturity_income: {{mortality: {root}/tables/USA_Mortality/2012_iam_period_anb.csv, rate: {rate}"
        out += f", maturity_years: {years}}}\n" if years else "}\n"
    return out


def basis_text(v, d):
    src = open(f"{MODEL}/liability_assumptions_fda.yaml").read()
    src = src.replace("../tables/", f"{root}/tables/").replace("interest_scenarios: interest_scenarios", f"interest_scenarios: {MODEL}/interest_scenarios")
    src = src.replace("    free_withdrawal: 0.10\n", "")  # the fixture's own; the contract below gives 0
    lines = src.split("\n")
    i = next(k for k, l in enumerate(lines) if l.strip() == "surrender_charge_by_policy_year:")
    j = next(k for k, l in enumerate(lines) if l.strip().startswith("minimum_cash_value:"))
    k = j + 1
    while k < len(lines) and lines[k].startswith("      "):
        k += 1
    contract = ("    surrender_charge_by_policy_year: [" + ", ".join(["1.0"] * 60) + "]\n"
                "    free_withdrawal: 0\n    partial_withdrawal_by_policy_year: [0.00]\n" + minimum_block(v, d))
    return "\n".join(lines[:i]) + "\n" + contract + "\n".join(lines[k:])


def rates(v, issue):
    """The rate by redetermination period k (a function of k)."""
    floor, extra = bp(v["floor"]), bp(v["extra"])
    if v["cmt"][0] == "fixed":
        r0 = model805_bp(bp(v["cmt"][1]), floor, extra)
    else:
        _, s, lag = v["cmt"]
        r0 = model805_bp(bp(s[cmt_year(issue, lag)]), floor, extra)
    if not v["redet"]:
        return lambda k: r0 / 10000
    every, s = v["redet"]
    lag = v["cmt"][2] if v["cmt"][0] == "series" else 0
    by = [r0]

    def at(k):
        while len(by) <= k:
            j = len(by)
            y = cmt_year(add_years(issue, j * every), lag)
            by.append(model805_bp(bp(s[y]), floor, extra) if y in s else by[-1])
        return by[k] / 10000
    return lambda k: at(k // every)


def fees(v, pm):
    i = pm % 12
    if v["timing"] == "monthly":
        return v["fee"] / 12, 0.0
    if v["timing"] == "start_of_year":
        return (v["fee"] if i == 0 else 0.0), 0.0
    return 0.0, (v["fee"] if i == 11 else 0.0)


def step(v, rate_of, val, pm):
    r = rate_of(pm // 12)
    f_tau, f_end = fees(v, pm)
    at_tau = max(val * (1 + r) ** (TAU / 12) - f_tau, 0.0)
    return max(at_tau * (1 + r) ** ((1 - TAU) / 12) - f_end, 0.0)


def iam():
    t = {"M": {}, "F": {}}
    for row in decrement_dicts(f"{root}/tables/USA_Mortality/2012_iam_period_anb.csv", sex_columns=True):
        t["M"][int(row["age"])] = float(row["male"])
        t["F"][int(row["age"])] = float(row["female"])
    return t


def annuity_due(q, age, i):
    s, p, x = 0.0, 1.0, age
    while x in q and p > 0:
        s += p * (1 + i) ** -(x - age)
        p *= 1 - q[x]
        x += 1
    return s


def run(name, v, tmp, q):
    d = f"{tmp}/{name}"
    os.makedirs(d)
    write_series(f"{d}/issue_cmt.csv", ISSUE_SERIES)
    write_series(f"{d}/redet_cmt.csv", REDET_SERIES)
    open(f"{d}/basis.yaml", "w").write(basis_text(v, d))
    mps, layout = f"{MODEL}/modelpoints_fda.csv", f"{MODEL}/inforce/actuarigo_fda.yaml"
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\ncash_flow_timing: {TAU}\nlines_of_business:\n"
        f"  - {{name: fda805, product: fda, inforce: {mps}, inforce_layout: {layout}, assumptions: {d}/basis.yaml}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none",
                                          "-nonforfeiture", "none", "-reserves", "none", "-seriatim", "-detail", "all", "-out", f"{d}/out"]),
                       cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{name}: the engine failed:\n{p.stderr}")
    log = p.stdout + p.stderr
    summary = {r["id"]: r for r in csv.DictReader(open(f"{d}/out/fda805/policy_summary.csv"))}
    worst, n, bad = 0.0, 0, []
    for mp in csv.DictReader(open(mps)):
        pid, issue = mp["id"], dt.date.fromisoformat(mp["issue_date"])
        D = duration_months(issue, VAL)
        if int(summary[pid]["duration_months_at_start"]) != D:
            bad.append(f"{pid}: duration {summary[pid]['duration_months_at_start']}, recomputed {D}")
        rate_of = rates(v, issue)
        prem = float(mp["modal_premium"])
        val = (PCT - v["tax"]) * prem
        for pm in range(D):
            val = step(v, rate_of, val, pm)
        opening = val
        got = list(csv.DictReader(open(f"{d}/out/fda805/{pid}_cashflows.csv")))
        for t, g in enumerate(got):
            val = step(v, rate_of, val, D + t)
            if float(g["inforce_bom"]) < 1e-9:
                continue
            have = float(g["cash_value_per_policy_eom"])
            diff = abs(have - val) / max(1.0, abs(val))
            worst, n = max(worst, diff), n + 1
            if diff > 1e-9:
                bad.append(f"{pid} month {t + 1}: minimum {val!r}, engine {have!r} ({diff:.2e})")
                break
        if v["income"]:
            irate, years = v["income"]
            years = years or max(70 - int(mp["issue_age"]), 10)
            have = summary[pid]["maturity_paid_up_income"]
            if 12 * years <= D:
                want = None
            else:
                m = opening
                for pm in range(D, 12 * years):
                    m = step(v, rate_of, m, pm)
                want = m / annuity_due(q[mp["sex"]], int(mp["issue_age"]) + years, irate)
            if want is None:
                if have != "":
                    bad.append(f"{pid}: maturity_paid_up_income {have!r}, want blank (matured)")
            elif have == "" or abs(float(have) - want) > 1e-6 * max(1.0, abs(want)):
                bad.append(f"{pid}: maturity_paid_up_income {have!r}, want {want:.6f}")
            n += 1
        if v["pv_test"] and f"{pid} at policy month 0" not in log:
            bad.append(f"{pid}: the Section 6 warning does not name it at policy month 0")
    if "maturity_paid_up_income" in next(iter(summary.values())) and not v["income"]:
        bad.append("maturity_paid_up_income is in the policy summary of a line without maturity_income")
    notes = log.count("fda805: the minimum cash value's Model 805 options: These calculations have not been vetted. Do not rely on them for valuation reporting.")
    if notes != 1:
        bad.append(f"the run log has {notes} Model 805 notes, want 1")
    print(f"{name}: {n} values compared, worst relative difference {worst:.2e}")
    for b in bad:
        print(f"  FAIL {b}")
    return not bad


tmp = mkdtemp(prefix="model805_")
q = iam()
ok = True
for name, v in VARIANTS.items():
    ok &= run(name, v, tmp, q)
print("Model 805 minimum cash value: " + ("all match" if ok else "FAIL"))
sys.exit(0 if ok else 1)
