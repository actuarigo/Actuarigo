"""Independent check of premiums from a rate table (premium.type: rate_per_1000; projection/premium.go,
assumptions/premium.go, pending note 44b).

Runs the Go engine on the rate book fixture (the model folder's liability_assumptions_term_rates.yaml over the term
basis, modelpoints_term_rates.csv, some records with modal_premium blank) with monthly detail
for every record. Then, with no code shared with the engine, it reads the rate tables (keyed by sex and
smoker: term_premium_rates.csv, and the T20 plan's term_premium_rates_t20.csv, whose rate doubles from
policy year 11), the policy fee and the modal factors from the fixture, and recomputes each record's
premium on every due date:

  premium per policy = (rate(issue age, policy year) x face / 1,000 + fee) x modal factor(mode)

with the face at issue (VB01_13c: the record's face, in force in the policy month m that began on or
before the valuation date, moved back along its face_growth, compounding monthly: face / (1 + g)^(m/12)),
its row of its plan's table for its sex and smoker status (each
row's last value repeating), the factor of its mode (1 / payments a year when none is given) and no
scale. Due dates: the start of each policy month k, 2k, ... (k = 12, 6, 3, 1 months) within the
premium-paying and cover periods, the policy months counted from the effective issue date
(_lib/paid.py). It compares, every month, whether a premium is due, and the premiums with the
recomputed premium x the in force at the start of the month; and each record's policy summary
modal_premium with its policy year 1 premium (the record's own is ignored).
Usage, from the repo root: python3 check/independent_premium_rates.py ."""
import csv, sys, os, re, subprocess, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.paid import duration_months  # noqa: E402
from _lib.tables import by_issue_age_and_year  # noqa: E402

from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
cfg = MODEL
TOL = 1e-9  # relative (absolute below 1): the detail is written to 10 decimals
VALUATION = dt.date(2026, 1, 31)
YEARS = 40
PER_YEAR = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}


def gate(worst, what):
    if not worst <= TOL:
        print(f"FAIL {what}: max relative difference vs Go {worst:.2e} is above the tolerance {TOL:g}")
        sys.exit(1)


def rel(a, b):
    return abs(a - b) / max(1.0, abs(b))


# The fixture's premium block, read as text: the table by plan, the fee, the modal factors.
basis = open(f"{cfg}/liability_assumptions_term_rates.yaml").read()
block = basis[basis.index("\npremium:\n"):]
block = block[:re.search(r"\n\S", block[1:]).start() + 1]
tables = {}  # plan ("" for every other) -> file
for plan, f in re.findall(r"- \{(?:plan: (\w+), )?value: ([\w.]+)\}", block):
    tables[plan] = f
fee = float(re.search(r"policy_fee_annual: ([\d.]+)", block).group(1))
factors = {m: float(x) for m, x in re.findall(r"(annual|semiannual|quarterly|monthly): ([\d.]+)", re.search(r"modal_factors: \{(.*)\}", block).group(1))}
assert "T20" in tables and "" in tables and fee > 0 and factors, block


def read_table(name):
    """Rows by (sex, smoker, issue age): the rates by policy year (a
    standard table, sex,smoker,issue_age[,policy_year],rate)."""
    return by_issue_age_and_year(f"{cfg}/{name}", keys=("sex", "smoker"))


rates = {plan: read_table(f) for plan, f in tables.items()}

tmp = mkdtemp()
layout = f"{cfg}/inforce/actuarigo_standard.yaml"
open(f"{tmp}/projection.yaml", "w").write(
    f"valuation_date: {VALUATION}\nhorizon_years: {YEARS}\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"
    f"  - {{name: rates, product: term, inforce: {cfg}/modelpoints_term_rates.csv, inforce_layout: {layout}, "
    f"assumptions: {cfg}/liability_assumptions_term_rates.yaml}}\n")
subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-out", f"{tmp}/out", "-detail", "all"]),
               cwd=root, check=True, capture_output=True)

summary = {r["id"]: r for r in csv.DictReader(open(f"{tmp}/out/rates/policy_summary.csv"))}
worst, due_checked, blanks, steps = 0.0, 0, 0, 0
for mp in csv.DictReader(open(f"{cfg}/modelpoints_term_rates.csv")):
    blanks += mp["modal_premium"] == ""
    row = rates.get(mp["plan_code"], rates[""])[(mp["sex"], mp["smoker"], int(mp["issue_age"]))]
    steps += len(set(row)) > 1
    face, mode, pay = float(mp["face"]), mp["premium_mode"], int(mp["pay_years"])
    ppy = PER_YEAR[mode]
    factor = factors.get(mode, 1 / ppy)
    dur = duration_months(dt.date.fromisoformat(mp["issue_date"]), VALUATION)
    g = float(mp["face_growth"] or 0)
    if dur >= 1 and g != 0:  # the face at issue: the valuation date's moved back to policy month 0
        face = face / (1 + g) ** ((dur - 1) / 12)

    def premium(policy_year):
        return (row[min(policy_year, len(row)) - 1] * face / 1000 + fee) * factor

    cover = int(mp["coverage_years"]) * 12 if mp["coverage_years"] else (int(mp["coverage_to_age"]) - int(mp["issue_age"])) * 12
    if mp["coverage_years"] and mp["coverage_to_age"]:
        cover = min(cover, (int(mp["coverage_to_age"]) - int(mp["issue_age"])) * 12)
    # The policy summary prints 6 decimals: compared to half its last digit (a premium on a face at
    # issue moved back along its growth is not whole cents).
    summ = abs(float(summary[mp["id"]]["modal_premium"]) - premium(1))
    if summ > 5e-7 * (1 + 1e-9):
        print(f"FAIL {mp['id']}: policy summary modal_premium {summary[mp['id']]['modal_premium']}, recomputed {premium(1)}")
        sys.exit(1)
    for r in csv.DictReader(open(f"{tmp}/out/rates/{mp['id']}_cashflows.csv")):
        pm = dur + int(r["month"]) - 1
        due = pm < pay * 12 and pm < cover and pm % (12 // ppy) == 0
        if (r["premium_due"] == "Y") != due:
            print(f"FAIL {mp['id']} month {r['month']}: premium due {r['premium_due']}, recomputed {due}")
            sys.exit(1)
        want = premium(pm // 12 + 1) * float(r["inforce_bom"]) if due else 0.0
        worst = max(worst, rel(float(r["premiums"]), want))
        due_checked += due
assert blanks > 0 and 0 < steps < len(summary), (blanks, steps)
print(f"rate_per_1000: {len(summary)} records ({blanks} with no modal_premium, {steps} on stepping rates), "
      f"{due_checked} due dates; max relative difference {worst:.2e}")
gate(worst, "rate_per_1000 premiums")
print("PASS")
