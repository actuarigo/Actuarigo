"""Raw-input legacy US statutory CARVM check (unvetted).

Compares monetary reserves while raw in-force is positive for all four shipped
FDA contracts; detail row counts and month numbers are checked through the
full horizon, but zero-state reserve amounts are not checked. Per-policy
account values, declared rates, active counts and contract options are projected from
raw CSV/YAML/scenario/table inputs through the shared FDA oracle. The CARVM
maximum of surrender, annuitization and withdrawal streams is a separate
forward valuation. Appendix A D1/D2 amounts remain supplementary targets, with one
change-in-fund record of two deposit years (carvm_cif: each part along each stream, added).
A market value adjustment (UC2e) is recomputed under each band reading (none, held,
bound) and plan type, on the fixture lines testdata/us_stat/fixture_fda_mva.yaml, the reserve at each
valuation point floored at the cash value payable then with that point's own adjustment (VF1i).
Other FDA contract designs and AG 41 are covered separately or remain open.
Gate 3 (UC2d, not vetted) enumerates a GLWB rider's income streams (start at the valuation point or
at each anniversary, then the guaranteed amount for life: withdrawals while the fund lasts at the
surrender rate, a life annuity at the Plan A rate after) with the rider fee in the fund, for
records at the valuation date (one with prior utilization and no withdrawing pool, valued as not
yet withdrawing) and a newly withdrawing
contract at its first month-end and an FDA roll-up on the guaranteed
credited rate (UF2c).
Gate 4 (UC3 §3, not vetted) recomputes the combinations no single spec tested, on
testdata/us_stat/combinations/projection_combinations.yaml, at the valuation date: a GLWB rider with
a market value adjustment (gate 3's streams with the adjustment's reading on every surrender), and
flexible premium contracts on the change-in-fund basis on their fund by deposit year, one with a
market value adjustment (carvm_cif on each deposit year's table rates).
Passing this check is not a vetting of the method.

AUDIT2_S5_PROBE supports amount, nan, missing, duplicate, missing_detail,
duplicate_detail, opening, truncate and blank_id; each must produce FAIL.
Usage: python3 check/independent_carvm.py ROOT [MODEL]
"""
import csv
import datetime as dt
import glob
import math
import os
import subprocess
import sys
from decimal import Decimal, ROUND_HALF_UP

import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths, statutory_basis  # noqa: E402
from _lib.tables import by_age_per_sex  # noqa: E402
from _lib.tables import decrement_rows
from _lib import fda_raw  # noqa: E402
from _lib.paid import duration_months  # noqa: E402

root, MODEL = model_paths()
TOL = 1e-8  # relative, on the reserve per policy
VERBOSE = os.environ.get("CHECK_VERBOSE") == "1"


# ---------------------------------------------------------------- tables
def read_age_table(path):
    """An age,male,female CSV as {sex: {age: q}}; None when laid out otherwise."""
    rows = decrement_rows(path, sex_columns=True)
    if [h.strip() for h in rows[0][:3]] != ["age", "male", "female"]:
        return None
    return {s: {int(r[0]): float(r[i]) for r in rows[1:]} for s, i in (("M", 1), ("F", 2))}


def read_scale(path):
    """An improvement scale by sex (a standard table, sex,attained_age,rate)
    as {sex: {age: rate}}."""
    pairs = by_age_per_sex(path)
    return {s: {a: p[i] for a, p in pairs.items()} for s, i in (("M", 0), ("F", 1))}


def round_half_up_per_1000(q):
    return float(Decimal(repr(q * 1000)).quantize(Decimal("0.001"), rounding=ROUND_HALF_UP) / 1000)


def mortality(table, sex, scale=None, base_year=2012):
    """q(age, calendar year): the static table, or generational on the scale."""
    base = table[sex]
    last = max(base)

    def q(age, year):
        if age > last or base[age] >= 1:
            return 1.0
        if scale is None:
            return base[age]
        imp = scale[sex].get(age, 0.0)  # ages past the scale take no improvement
        return min(round_half_up_per_1000(base[age] * (1 - imp) ** (year - base_year)), 1.0)
    return q, last


def annuity_due(age, year, i, q, last):
    total, p, k = 0.0, 1.0, 0
    while p > 0 and age + k <= last:
        total += p / (1 + i) ** k
        p *= 1 - q(age + k, year + k)
        k += 1
    return total


# ---------------------------------------------------------------- the recompute
def carvm(av0, k, declared, guarantee_months, floor, charges, issue_age, issue_year, q, i_c, i_a,
          horizon=30, fee=0.0, free_full=0.0, pw_share=0.0, charge_ending=False, purchase=None,
          expense_floor=0.0, i_d=None, adj=None, streams=None):
    """The reserve per policy k months after issue on account value av0: (value, kind, years).
    q(age, year) is the valuation rate of death; purchase is (q, last, rate, val_last) for the
    annuitization streams, or None for none; i_d the death benefits' rate (i_a when None); adj(m,
    charge) the market value adjustment's share of the fund added to a surrender at policy month m
    (UC2e; None: no adjustment). streams, when a list, receives every stream's value in order (the
    cash value first), so that a change-in-fund contract's parts can be added stream by stream
    (carvm_cif)."""
    if i_d is None:
        i_d = i_a
    first = (k // 12 + 1) * 12  # the next contract anniversary

    def pt(j):  # the policy month of grid point j
        return k if j == 0 else first + 12 * (j - 1)

    def tt(j):  # the years from the valuation point to grid point j
        return (pt(j) - k) / 12
    def charge(m):
        i = m // 12
        if charge_ending and m > 0:
            i = (m + 11) // 12 - 1
        return charges[i] if i < len(charges) else 0.0

    period_end = (k // guarantee_months + 1) * guarantee_months if guarantee_months else k

    def grow(a, j):  # a at grid point j - 1 to grid point j
        for mm in range(pt(j - 1), pt(j)):
            a = a * (1 + (declared if mm < period_end else floor)) ** (1 / 12) - fee / 12
        return max(a, 0.0)
    # The account without withdrawals, and with the free share withdrawn at each grid point
    # (avw[j] before the withdrawal at j; the policy fee is per policy, so not scaled).
    av, avw = [av0], [av0]
    for j in range(1, horizon + 1):
        av.append(grow(av[-1], j))
        avw.append(grow(avw[-1] * (1 - pw_share) if j > 1 else avw[-1], j))
    alive, qs = [1.0], [None]
    for j in range(1, horizon + 1):
        y = pt(j - 1) // 12  # the policy year the interval starts in
        qq = q(issue_age + y, issue_year + y)
        if j == 1 and first - k < 12:
            qq = 1 - (1 - qq) ** tt(1)
        qs.append(qq)
        alive.append(alive[-1] * (1 - qq))

    def cv(a, m):
        extra = adj(m, charge(m)) if adj else 0.0
        return max(a * (1 - charge(m) * (1 - free_full)) + a * extra, 0.0)

    best = (cv(av0, k), "cash_value", k / 12)
    if streams is not None:
        streams.append(best)

    def consider(x, kind, years):
        if streams is not None:
            streams.append((x, kind, years))
        return (x, kind, years) if x > best[0] else best
    for t in range(0 if k % 12 == 0 else 1, horizon + 1):
        m = pt(t)
        deaths = sum(alive[j - 1] * qs[j] * av[j] / (1 + i_d) ** tt(j) for j in range(1, t + 1))
        surr = deaths + alive[t] * cv(av[t], m) / (1 + i_c) ** tt(t)
        best = consider(surr, "surrender", m / 12)
        if purchase is not None and alive[t] > 0 and issue_age + m // 12 <= purchase[3]:
            # No annuitization stream where no one survives to elect it, or past the valuation
            # table's last age (USL01_5a's fix of 3d's finding): it is worth 0 there.
            qp, lastp, rate, val_last = purchase
            y = m // 12
            a_val = annuity_due(issue_age + y, issue_year + y, i_a, q, val_last)
            a_guar = annuity_due(issue_age + y, issue_year + y, rate, qp, lastp)
            ann = deaths + alive[t] * av[t] * a_val / a_guar / (1 + i_a) ** tt(t)
            best = consider(ann, "annuitization", m / 12)
        if pw_share > 0:
            blend = 0.0
            for j in range(1, t + 1):
                blend += alive[j - 1] * qs[j] * avw[j] / (1 + i_d) ** tt(j)
                if j < t:
                    blend += alive[j] * pw_share * avw[j] / (1 + i_c) ** tt(j)
            blend += alive[t] * cv(avw[t], m) / (1 + i_c) ** tt(t)
            best = consider(blend, "withdrawal", m / 12)
            if purchase is not None and alive[t] > 0 and issue_age + m // 12 <= purchase[3]:
                blended_ann = blend - alive[t] * cv(avw[t], m) / (1+i_c)**tt(t)
                blended_ann += alive[t] * avw[t] * a_val/a_guar / (1+i_a)**tt(t)
                best = consider(blended_ann, "withdrawal_annuitization", m/12)
    if expense_floor and av0 * (1 - expense_floor) > best[0]:
        best = (av0 * (1 - expense_floor), "expense_floor", k / 12)
    return best


# ---------------------------------------------------------------- gate 1
TABLES = f"{root}/tables"
IAM = read_age_table(f"{TABLES}/USA_Mortality/2012_iam_period_anb.csv")
G2 = read_scale(f"{TABLES}/USA_Improvements/scale_g2_anb.csv")
Q_IAR, LAST = mortality(IAM, "M", G2, 2012)
Q_STATIC, _ = mortality(IAM, "M")
PURCHASE = (Q_STATIC, LAST, 0.015, LAST)

failures = []


def expect(name, got, want, tol, kind=None, years=None):
    d = abs(got[0] - want) / abs(want)
    ok = d <= tol and (kind is None or (got[1] == kind and got[2] == years))
    print(f"{'ok  ' if ok else 'FAIL'} {name}: {got[0]:.6f} ({got[1]} at {got[2]:g}), want {want:.4f}"
          f"{'' if kind is None else f' ({kind} at {years:g})'} (relative {d:.1e}, tolerance {tol:.0e})")
    if not ok:
        failures.append(name)


def no_deaths(age, year):
    return 0.0


D1 = dict(guarantee_months=60, floor=0.01, charges=[0.05, 0.04, 0.03, 0.02, 0.01], issue_age=65, issue_year=2026)
expect("D1 A", carvm(100000.0, 0, 0.05, q=no_deaths, i_c=0.0425, i_a=0.0425, **D1), 103649.2532, 1e-8, "surrender", 5)
expect("D1 A ending_policy_year", carvm(100000.0, 0, 0.05, q=no_deaths, i_c=0.0425, i_a=0.0425, charge_ending=True, **D1),
       102612.7606, 1e-8, "surrender", 5)
expect("D1 A 1% throughout", carvm(100000.0, 0, 0.01, q=no_deaths, i_c=0.0425, i_a=0.0425, **D1), 95000.0, 1e-12, "cash_value", 0)
for d, av0, want in ((0, 100000.0, 103519.8305), (1, 105000.0, 107965.4759), (3, 115762.5, 117408.3638)):
    expect(f"D1 B duration {d}", carvm(av0, 12 * d, 0.05, q=Q_IAR, i_c=0.0425, i_a=0.05, purchase=PURCHASE, **D1),
           want, 1e-6, "surrender", 5)
expect("D1 C", carvm(100000.0, 0, 0.05, q=Q_STATIC, i_c=0.0425, i_a=0.05, **D1), 103484.7899, 1e-6, "surrender", 5)

D2 = dict(guarantee_months=36, floor=0.015, charges=[0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01], issue_age=65, issue_year=2026)
av_d2 = {0: 100000.0, 1: 104500.0, 3: 100000.0 * 1.045 ** 3}
for share, label, wants, kinds in ((0.0, "", (96740.0988, 100842.6846, 109551.9480), ("surrender", "surrender", "cash_value")),
                                   (0.10, " 10% free", (97424.7723, 101232.9662, 109551.9480), ("withdrawal", "withdrawal", "cash_value"))):
    for d, want, kind in zip((0, 1, 3), wants, kinds):
        declared = 0.045 if d < 3 else 0.015
        expect(f"D2{label} duration {d}", carvm(av_d2[d], 12 * d, declared, q=Q_IAR, i_c=0.0425, i_a=0.05, purchase=PURCHASE,
                                                pw_share=share, **D2), want, 1e-6, kind, 3)



def carvm_cif(parts, av0, k, declared, **kw):
    """A change-in-fund contract: parts are (share, i_c, i_a), each deposit year's share of the
    fund and its year's rates. Each part is valued along each stream, every benefit paid out of
    the parts in proportion, the parts added stream by stream, then the greatest."""
    total = None
    for share, i_c, i_a in parts:
        s = []
        carvm(av0, k, declared, i_c=i_c, i_a=i_a, streams=s, **kw)
        total = [(share * x, kind, y) for x, kind, y in s] if total is None else \
            [(a + share * x, kind, y) for (a, kind, y), (x, _, _) in zip(total, s)]
    best = total[0]
    for x in total[1:]:
        if x[0] > best[0]:
            best = x
    return best


# The two-cohort record (UC2f): D1's contract at duration 1 on 125,000, 84% from 2026's deposit
# (surrender 4.25%, Plan A 5%) and 16% from 2027's (3.75%, 4.5%) on the change-in-fund basis.
expect("change in fund, two cohorts", carvm_cif(((0.84, 0.0425, 0.05), (0.16, 0.0375, 0.045)), 125000.0, 12, 0.05, q=Q_IAR,
                                                  purchase=PURCHASE, **D1), 128925.4882161146, 1e-9, "surrender", 5)
# Valuation-date guaranteed annuitization, independently summed from mortality.
for year, target in ((0, 248970.191203491384), (1, 242941.169750875968)):
    expect(f"immediate annuity year {year}",
           carvm(100000., year*12, 0., q=Q_STATIC, i_c=0., i_a=0.,
                 purchase=(Q_STATIC,LAST,.10,LAST), **dict(D1,floor=0.)),
           target, 1e-12, "annuitization", year)
expect("midyear annuity grid unchanged",
       carvm(100000.,6,0.,q=Q_STATIC,i_c=0.,i_a=0.,
             purchase=(Q_STATIC,LAST,.10,LAST),**dict(D1,floor=0.)),
       242360.6503736258,1e-12)

expect("two deposits, duration 1 on 125,000", carvm(125000.0, 12, 0.05, q=Q_IAR, i_c=0.0425, i_a=0.05, purchase=PURCHASE, **D1),
       128530.328474, 1e-9, "surrender", 5)

# UC2e: D1 A with a market value adjustment of +2% of the fund on every surrender in its five-year
# period: the greatest of 100,000 x 1.05^t x (1 - charge_t + 2%) / 1.0425^t over t < 5, and the
# surrender at five years with no adjustment, typed here.
d1_adj = max(100000.0 * 1.05 ** t * (1 - [0.05, 0.04, 0.03, 0.02, 0.01][t] + 0.02) / 1.0425 ** t for t in range(5))
expect("D1 A, +2% adjustment in the period", carvm(100000.0, 0, 0.05, q=no_deaths, i_c=0.0425, i_a=0.0425,
                                                  adj=lambda m, c: 0.02 if m < 60 else 0.0, **D1), max(d1_adj, 103649.2532), 1e-8)

if failures:
    print(f"FAIL: {len(failures)} of the self-test values do not reproduce: {', '.join(failures)}")
    sys.exit(1)
print("gate 1: Appendix A D1, D2, the two-deposit case and the change-in-fund two-cohort record reproduce")


# ---------------------------------------------------------------- gate 2
def rel(base, p):
    return p if os.path.isabs(p) else os.path.normpath(os.path.join(os.path.dirname(base), p))


def us_stat_fda_lines():
    """(projection file, line, valuation-basis file) for every fda line on method us_stat."""
    out = []
    for p in sorted(glob.glob(f"{MODEL}/projection*.yaml") + glob.glob(f"{MODEL}/us_stat/*.yaml")):
        try:
            doc = yaml.safe_load(open(p))
        except yaml.YAMLError:
            continue
        if not isinstance(doc, dict) or "lines_of_business" not in doc:
            continue
        for line in doc.get("lines_of_business") or []:
            bp = statutory_basis(p, line)
            if line.get("product") == "fda" and bp is not None and os.path.exists(bp):
                out.append((p, line, bp))
    return out


def merge(base, child):
    out = dict(base)
    for key, v in child.items():
        out[key] = merge(out[key], v) if isinstance(v, dict) and isinstance(out.get(key), dict) else v
    return out


def load_basis(path):
    """A YAML file with its extends chain merged."""
    doc = yaml.safe_load(open(path)) or {}
    if "extends" in doc:
        doc = merge(load_basis(rel(path, doc.pop("extends"))), doc)
    return doc


def checked_output(out, ids, months):
    kind = os.environ.get("AUDIT2_S5_PROBE", "")
    if kind not in ("", "amount", "nan", "missing", "duplicate", "missing_detail", "duplicate_detail", "opening", "truncate", "blank_id"):
        raise ValueError(f"unknown probe {kind}")
    summary = list(csv.DictReader(open(f"{out}/policy_summary.csv")))
    if kind == "missing":
        summary.pop()
    elif kind == "duplicate":
        summary.append(dict(summary[0]))
    elif kind == "opening":
        summary[0]["opening_reserve"] = "nan"
    elif kind == "blank_id":
        summary[0]["id"] = " "
    names = [r["id"] for r in summary]
    if not ids or any(not x.strip() for x in ids + names) or len(ids) != len(set(ids)) or len(names) != len(set(names)) or set(names) != set(ids):
        print("FAIL missing, duplicate, or unexpected policy summary row")
        sys.exit(1)
    detail = {}
    for ident in ids:
        rows = list(csv.DictReader(open(f"{out}/{ident}_cashflows.csv")))
        if ident == ids[0] and kind == "missing_detail":
            rows.pop(0)
        elif ident == ids[0] and kind == "duplicate_detail":
            rows.insert(0, dict(rows[0]))
        elif ident == ids[0] and kind == "truncate":
            rows.pop()
        if len(rows) != months or any(int(r["month"]) != j + 1 for j, r in enumerate(rows)):
            print(f"FAIL {ident}: missing or duplicate monthly detail row")
            sys.exit(1)
        detail[ident] = rows
    if kind in ("amount", "nan"):
        detail[ids[0]][0]["reserve_eom"] = "nan" if kind == "nan" else str(float(detail[ids[0]][0]["reserve_eom"]) + 1000)
    return detail, {r["id"]: r for r in summary}


RULE_FIELDS = {"plan": "plan_code", "sex": "sex", "smoker": "smoker", "uw_class": "uw_class", "cohort": "cohort"}


def rule_value(v, rec):
    """A value that may vary by policy: (value, ok); ok False when a rule reads a field the policy
    summary does not show."""
    if not (isinstance(v, list) and v and all(isinstance(r, dict) and "value" in r for r in v)):
        return v, True
    col = lambda key: RULE_FIELDS.get(key) or "attr_" + key
    for r in v:
        keys = [key for key in r if key != "value"]
        if any(col(key) not in rec for key in keys):
            return None, False
        if all(rec[col(key)].strip() in [str(x) for x in (r[key] if isinstance(r[key], list) else [r[key]])] for key in keys):
            return r["value"], True
    return None, True


def mva_reading(m, choice, d, guarantee, credited, charges, free_full, raw_basis):
    """UC2e: the market value adjustment's share of the fund in a future surrender at policy month m,
    by the band's reading: none (0); held (the adjustment at the valuation date, policy month d,
    in the period in progress then); bound (the cap, or within the year's charge when the contract
    limits it to the charge, whichever is less; 0 with neither)."""
    period = int(m.get("period_months") or guarantee)
    renews = bool(m.get("renews", False))
    floor, cap, limit = m.get("floor"), m.get("cap"), bool(m.get("limit_to_surrender_charge", False))
    if choice == "held":
        end = (d // period + 1) * period if renews else period
        if d >= end:
            return lambda mm, c: 0.0
        src = m.get("market_rate") or {}
        j = float(src["rate"]) if "rate" in src else fda_raw.source(raw_basis, ("tenor", float(src.get("scalar", 1)), float(src.get("spread", 0))), 0)
        n = (end - d) / 12
        x = (credited - j) * n if m.get("formula") == "linear" else ((1 + credited) / (1 + j)) ** n - 1
        if floor is not None:
            x = max(x, float(floor))
        if cap is not None:
            x = min(x, float(cap))
        if limit:
            c0 = charges[d // 12] if d // 12 < len(charges) else 0.0
            x = max(-c0, min(x, c0))
        share = (1 - free_full) * x
        return lambda mm, c: share if mm < end else 0.0
    if choice == "bound" and (cap is not None or limit):
        def bound(mm, c):
            if not (renews or mm < period):
                return 0.0
            b = float(cap) if cap is not None else math.inf
            return (1 - free_full) * (min(b, c) if limit else b)
        return bound
    return lambda mm, c: 0.0


def mva_payable(m, k, t, av, credited, charges, free_full, raw_basis):
    """VF1i: the cash value per policy a full surrender actually pays at policy month k (time index t
    of the market rate: 0 the valuation date, i + 1 the end of output month i), with that point's own
    market value adjustment: av × (1 + (1 − free) × (MVA − charge)), never below 0; the MVA on the
    crediting rate of the period in progress, the market rate then and the years left in the period,
    between its floor and cap (and within ±charge when limited to it); the charge of the policy year
    starting at k. The reserve is floored at it."""
    period = int(m.get("period_months"))
    end = (k // period + 1) * period if m.get("renews", False) else period
    c = charges[k // 12] if k // 12 < len(charges) else 0.0
    x = 0.0
    if end > k:
        src = m.get("market_rate") or {}
        j = float(src["rate"]) if "rate" in src else fda_raw.source(raw_basis, ("tenor", float(src.get("scalar", 1)), float(src.get("spread", 0))), t)
        n = (end - k) / 12
        x = (credited - j) * n if m.get("formula") == "linear" else ((1 + credited) / (1 + j)) ** n - 1
        if m.get("floor") is not None:
            x = max(x, float(m["floor"]))
        if m.get("cap") is not None:
            x = min(x, float(m["cap"]))
        if m.get("limit_to_surrender_charge", False):
            x = max(-c, min(x, c))
    return max(av * (1 + (1 - free_full) * (x - c)), 0.0)


def check_line(proj, line, basis_path):
    basis = load_basis(basis_path)
    bands = ((basis.get("products") or {}).get("fda") or {}).get("bands") or []
    terms = load_basis(rel(proj, line["assumptions"]))
    av_block = terms.get("account_value") or {}
    contract = av_block.get("contract") or {}
    tmp = mkdtemp()
    run = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", line["name"],
                                            "-out", tmp, "-detail", "all", "-seriatim",
                                            "-nonforfeiture", "none", "-financials", "none"]),
                         cwd=root, capture_output=True, text=True)
    if run.returncode != 0:
        err = (run.stderr.strip().splitlines() or ["no message"])[-2:]
        print(f"FAIL {line['name']}: the engine run failed: " + " / ".join(err))
        return float("inf"), 0, [], 0
    out = f"{tmp}/{line['name']}"
    worst, checked, skipped, tables, comparisons = 0.0, 0, [], {}, 0
    raw = list(csv.DictReader(open(rel(proj, line["inforce"]))))
    ids = [r["id"] for r in raw]
    details, summaries = checked_output(out, ids, 12 * int(yaml.safe_load(open(proj))["horizon_years"]))
    fda_raw.configure(root)
    valuation = dt.date.fromisoformat(str(yaml.safe_load(open(proj))["valuation_date"]))
    for rec in raw:
        issue = dt.date.fromisoformat(rec["issue_date"])
        band = next((b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"]))), None)
        opts = (band or {}).get("options") or {}
        crediting, ok_c = rule_value(av_block.get("crediting"), rec)
        charges, ok_s = rule_value(contract.get("surrender_charge_by_policy_year", []), rec)
        free, ok_f = rule_value(contract.get("free_withdrawal", 0.0), rec)
        purchase = contract.get("annuitization_purchase")
        mcv = contract.get("minimum_cash_value") or {}
        why = None
        if band is None:
            why = "no band"
        elif not all("fixed" in (band.get(r) or {}) for r in ("surrender_rate", "plan_a_rate")):
            why = "a band rate that is not fixed"
        elif not (ok_c and ok_s and ok_f) or not isinstance(crediting, dict):
            why = "terms varying by a field this script does not read"
        elif float(mcv.get("premium_pct", 0) or 0) > 0:
            why = "a minimum cash value (the Model 805 minimum's stepping is the Go tests')"
        elif terms.get("maturity_age") or av_block.get("maturity_age"):
            why = "a maturity age"
        elif not purchase:
            why = "no annuitization_purchase (us_stat refuses it)"
        if why is None:
            for path in (rel(basis_path, band["mortality"]), rel(proj, purchase["mortality"])):
                if path not in tables:
                    tables[path] = read_age_table(path)
                if tables[path] is None:
                    why = f"a mortality table not laid out age,male,female ({os.path.basename(path)})"
        if why:
            skipped.append(f"{rec['id']} ({why})")
            continue
        sex = rec["sex"].strip().upper()[:1]
        imp = opts.get("mortality_improvement")
        scale = read_scale(rel(basis_path, imp["scale"])) if imp else None
        qv, lastv = mortality(tables[rel(basis_path, band["mortality"])], sex, scale, int(imp["base_year"]) if imp else 2012)
        qp, lastp = mortality(tables[rel(proj, purchase["mortality"])], sex)
        on_full = contract.get("free_withdrawal_on_full_surrender", True) not in (False, "false", "no")
        mva, ok_m = rule_value(contract.get("market_value_adjustment"), rec)
        if not ok_m:
            skipped.append(f"{rec['id']} (an adjustment varying by a field this script does not read)")
            continue
        plan_a = bool(mva) and str(opts.get("market_value_adjustment_plan_type", "B")).upper() == "A"
        args = dict(guarantee_months=int(crediting["guarantee_months"]), floor=float(crediting["floor"]), charges=[float(c) for c in charges or []],
                    issue_age=int(rec["issue_age"]), issue_year=issue.year, q=qv,
                    i_c=float(band["plan_a_rate" if plan_a else "surrender_rate"]["fixed"]),
                    i_a=float(band["plan_a_rate"]["fixed"]), horizon=int(opts["stream_horizon_years"]), fee=float(contract.get("policy_fee", 0) or 0),
                    free_full=float(free) if on_full else 0.0,
                    pw_share=float(free) if opts.get("withdrawal_streams", "free_pct" if float(free) > 0 else "none") == "free_pct" else 0.0,
                    i_d=float(band["plan_a_rate" if plan_a else "surrender_rate"]["fixed"]) if opts.get("death_benefit_rate") == "surrender_rate" else None,
                    charge_ending=opts.get("charge_at_surrender") == "ending_policy_year",
                    purchase=(qp, lastp, float(purchase["rate"]), lastv), expense_floor=float(opts.get("expense_allowance_floor_pct", 0) or 0))
        rows = details[rec["id"]]
        # Project the account itself from the raw contract and declared crediting terms.
        raw_basis = fda_raw.load_fixture_basis(rel(proj, line["assumptions"]))
        original_months = fda_raw.N
        fda_raw.N = len(rows) + 1  # state and declared rate after the final output month
        try:
            _, projected, _ = fda_raw.project(raw_basis, rec)
        finally:
            fda_raw.N = original_months
        dur0 = duration_months(issue, valuation)
        if mva:
            args["adj"] = mva_reading(mva, opts.get("market_value_adjustment_in_streams", "none"), dur0, int(crediting["guarantee_months"]),
                                      projected[0]["credited_rate"], args["charges"], args["free_full"], raw_basis)
        rec_worst = 0.0
        opening_actual = float(summaries[rec["id"]]["opening_reserve"])
        opening_want = carvm(float(rec["account_value"]), dur0, projected[0]["credited_rate"], **args)[0]
        if mva:
            opening_want = max(opening_want, mva_payable(mva, dur0, 0, float(rec["account_value"]), projected[0]["credited_rate"],
                                                         args["charges"], args["free_full"], raw_basis))
        opening_want *= projected[0]["inforce_bom"]
        if not (math.isfinite(opening_actual) and math.isfinite(opening_want)):
            print(f"FAIL {rec['id']}: nonfinite opening reserve")
            sys.exit(1)
        opening_diff = abs(opening_actual - opening_want) / max(abs(opening_want), 1)
        if opening_diff > TOL:
            print(f"FAIL {rec['id']}: opening actual {opening_actual:.10g} raw {opening_want:.10g}")
            sys.exit(1)
        rec_worst = max(rec_worst, opening_diff)
        comparisons += 1
        for i, r in enumerate(rows):
            k = dur0 + i + 1  # the policy month the row's month-end ends
            inforce = projected[i + 1]["inforce_bom"]
            if not inforce > 0:
                continue
            res = float(r["reserve_eom"])
            want = carvm(projected[i]["account_value_eom"] / projected[i]["_stay"], k,
                         projected[i + 1]["credited_rate"], **args)[0]
            if mva:
                want = max(want, mva_payable(mva, k, i + 1, projected[i]["account_value_eom"] / projected[i]["_stay"],
                                             projected[i + 1]["credited_rate"], args["charges"], args["free_full"], raw_basis))
            got = res / inforce
            if not (math.isfinite(got) and math.isfinite(want) and math.isfinite(inforce)):
                print(f"FAIL {rec['id']} month {k}: nonfinite reserve, expectation, or raw count")
                sys.exit(1)
            printed = 5e-11 * (1 + abs(got) + abs(want)) / inforce  # the 10 printed decimals' rounding
            diff = max(0.0, abs(got - want) - printed) / max(abs(want), 1.0)
            if VERBOSE and diff > rec_worst and diff > TOL:
                print(f"    {rec['id']} month {k}: count {inforce:.12g}, raw AV {projected[i]['account_value_eom']/projected[i]['_stay']:.12g}, expected {want:.12g}, actual {got:.12g}")
            rec_worst = max(rec_worst, diff)
            comparisons += 1
        if VERBOSE:
            print(f"  {rec['id']}: max relative difference {rec_worst:.2e}")
        worst = max(worst, rec_worst)
        checked += 1
    return worst, checked, skipped, comparisons


lines = us_stat_fda_lines()
if not lines:
    print("no us_stat fda line to check yet (USL01_5a adds the fixture lines)")
    sys.exit(0)
fail, total = False, 0
for proj, line, basis in lines:
    worst, checked, skipped, comparisons = check_line(proj, line, basis)
    print(f"{os.path.basename(proj)} line {line['name']}: {checked} records, {comparisons} comparisons, max relative difference {worst:.2e} (tolerance {TOL:g})")
    if skipped:
        print(f"FAIL not recomputed ({len(skipped)}): " + ", ".join(skipped))
        fail = True
    if not worst <= TOL:
        print(f"FAIL {line['name']}: max relative difference {worst:.2e} is above the tolerance {TOL:g}")
        fail = True
    total += checked
if total == 0:
    print("FAIL gate 2: the model's us_stat fda lines have no record this script recomputes, so it checks nothing")
    fail = True


# ---------------------------------------------------------------- gate 3: GLWB income streams (UC2d)
def carvm_glwb(av0, k, declared, guarantee_months, floor, charges, issue_age, issue_year, q, last_age, i_c, i_a,
               horizon, rider, started, base0, amount0, purchase=None, fee=0.0, adj=None, streams=None, tail_rate=None):
    """The CARVM reserve per policy k months after issue of a contract with a GLWB rider and no free
    withdrawal: the cash value, surrender and annuitization at each anniversary, and the income
    streams, with the rider's fee (on the benefit base, a twelfth a month while the fund at the
    start of the month is positive) taken in the fund. adj(m, charge) is a market value
    adjustment's share of the fund added to a surrender at policy month m (UC3 §3.2; None: no
    adjustment), as in carvm. Returns (value, kind, years)."""
    first = (k // 12 + 1) * 12
    pts = [k] + [first + 12 * j for j in range(horizon)]
    n = len(pts)
    yrs = [(m - k) / 12 for m in pts]
    period_end = (k // guarantee_months + 1) * guarantee_months if guarantee_months else k

    def growth(mm):
        return (1 + (declared if mm < period_end else floor)) ** (1 / 12)

    def pct(age):
        v = rider["pct"][0][1]
        for a, x in rider["pct"]:
            if a <= age:
                v = x
        return v

    def anniversary(st, m, av):  # the rider at the start of policy month m, an anniversary
        if m % 12 or m == 0:
            return
        if m // 12 <= rider["years"]:
            credit = 0.0
            if rider["credit_multiplier"] and av > 0:
                # The policy year's months before the valuation date are not in the record: the
                # declared rate in the guarantee period in progress at k, the floor before it.
                period_start = k // guarantee_months * guarantee_months if guarantee_months else k
                earlier = math.prod((1 + (declared if mm >= period_start else floor)) ** (1 / 12) for mm in range(max(m - 12, 0), k))
                credit = max(0.0, earlier * math.prod(growth(mm) for mm in range(max(k, m-12), m)) - 1)
            roll = 1 + rider["rate"] + rider["credit_multiplier"] * credit
            st["b"] *= roll
            if st["started"] and not rider["until_first"]:
                st["s"] *= roll
                st["a"] *= roll
        if rider["ratchet"]:
            st["b"] = max(st["b"], av)
            if st["started"] and st["s"] > 0 and av > st["s"]:
                st["a"] *= av / st["s"]
                st["s"] = av

    def rider_fee(st, av):
        if not av > 0:
            return 0.0
        return rider["fee"] * (st["s"] if st["started"] else st["b"]) / 12

    start = {"b": base0, "s": base0 if started else 0.0, "a": amount0 if started else 0.0, "started": started}
    # The fund without withdrawals, the fee on the record's own rider.
    fee_path = dict(start)
    a, av = av0, [av0]
    for j in range(1, n):
        for mm in range(pts[j - 1], pts[j]):
            a = a * growth(mm)  # the fee and a ratchet read the fund after the month's credit
            if mm % 12 == 0:
                anniversary(fee_path, mm, max(a, 0.0))
            a -= fee / 12 + rider_fee(fee_path, a)
        a = max(a, 0.0)
        av.append(a)
    alive, qs = [1.0], [None]
    for j in range(1, n):
        y = pts[j - 1] // 12
        qq = q(issue_age + y, issue_year + y)
        if j == 1 and first - k < 12:
            qq = 1 - (1 - qq) ** yrs[1]
        qs.append(qq)
        alive.append(alive[-1] * (1 - qq))

    def charge(m):
        i = m // 12
        return charges[i] if i < len(charges) else 0.0

    def cv(a, m):
        return max(a * (1 - charge(m)) + a * (adj(m, charge(m)) if adj else 0.0), 0.0)

    best = (cv(av0, k), "cash_value", k / 12)
    if streams is not None:
        streams.append(best)

    def consider(value, kind, years):
        candidate = value, kind, years
        if streams is not None:
            streams.append(candidate)
        return candidate if candidate[0] > best[0] else best

    deaths = 0.0
    for t in range(1, n):
        m = pts[t]
        deaths += alive[t - 1] * qs[t] * av[t] / (1 + i_a) ** yrs[t]
        x = deaths + alive[t] * cv(av[t], m) / (1 + i_c) ** yrs[t]
        best = consider(x, "surrender", m / 12)
        if purchase is not None and alive[t] > 0 and issue_age + m // 12 <= last_age:
            qp, lastp, rate = purchase
            yy = m // 12
            ratio = annuity_due(issue_age + yy, issue_year + yy, i_a, q, last_age) / annuity_due(issue_age + yy, issue_year + yy, rate, qp, lastp)
            x = deaths + alive[t] * av[t] * ratio / (1 + i_a) ** yrs[t]
            best = consider(x, "annuitization", m / 12)

    def income(j0, st):
        pv, f, life_year = 0.0, 0.0, None
        for j in range(1, j0 + 1):
            pv += alive[j - 1] * qs[j] * av[j] / (1 + i_a) ** yrs[j]
        for j in range(j0 + 1, n):
            if j == j0 + 1:
                f = av[j]
            else:
                last_f = f
                for mm in range(pts[j - 1], pts[j]):
                    c = rider_fee(st, last_f)
                    f = f * growth(mm) - fee / 12 - c
                    last_f = f
            f = max(f, 0.0)
            pv += alive[j - 1] * qs[j] * f / (1 + i_a) ** yrs[j]
            pay = st["a"] * (yrs[j] - yrs[j - 1])
            w = min(pay, f)
            f -= w
            if pay - w > 0 and life_year is None:
                life_year = pts[j] // 12
            pv += alive[j] * (w / (1 + i_c) ** yrs[j] + (pay - w) / (1 + i_a) ** yrs[j])
            anniversary(st, pts[j], f)
        y = pts[-1] // 12
        if issue_age + y <= last_age and alive[-1] > 0:
            pv += alive[-1] * st["a"] * (annuity_due(issue_age + y, issue_year + y, i_a if tail_rate is None else tail_rate, q, last_age) - 1) / (1 + i_a) ** yrs[-1]
        return pv

    st = dict(start)
    if k % 12 == 0:
        anniversary(st, k, av0)
    if started:
        x = income(0, dict(st))
        best = consider(x, "income", k / 12)
    else:
        for j0 in range(0, n - 1):  # an eligible owner may start at the valuation point
            if j0:
                anniversary(st, pts[j0], av[j0])
            s2 = dict(st)
            s2["s"], s2["a"], s2["started"] = s2["b"], pct(issue_age + pts[j0] // 12) * s2["b"], True
            x = income(j0, s2)
            best = consider(x, "income", pts[j0] / 12)
    return best


def rider_of(g):
    """A GLWB block's rider terms for carvm_glwb (the fee on the benefit base under either of its
    names)."""
    ru = g["roll_up"]
    return {"rate": float(ru["rate"]), "credit_multiplier": float(ru.get("multiplier", 1)) if ru.get("type") == "credited_interest_multiple" else 0,
            "years": int(ru["years"]), "until_first": bool(ru.get("until_first_withdrawal")),
            "ratchet": g.get("ratchet") == "annual", "fee": float(g.get("fee_pct", g.get("fee_pct_of_benefit_base", 0))),
            "pct": [(int(x["age"]), float(x["value"])) for x in g["withdrawal_pct_by_age"]]}


def glwb_gate():
    proj = f"{MODEL}/us_stat/glwb/projection_glwb.yaml"
    if not os.path.exists(proj):
        print("FAIL gate 3: no GLWB fixture (testdata/us_stat/glwb/projection_glwb.yaml)")
        return False
    doc = yaml.safe_load(open(proj))
    line = doc["lines_of_business"][0]
    basis = load_basis(statutory_basis(proj, line))
    band = basis["products"]["fda"]["bands"][0]
    terms = load_basis(rel(proj, line["assumptions"]))
    avb = terms["account_value"]
    contract, crediting, g = avb["contract"], avb["crediting"], avb["contract"]["glwb"]
    rider = rider_of(g)
    tmp = mkdtemp()
    # Run the original UC2d records with the three UF2c controls. Build the
    # check projection in scratch so the shipped fixture keeps its inputs.
    original = {key: rel(proj, v) if key in ("inforce", "inforce_layout", "assumptions", "statutory_basis") else v
                for key, v in line.items()}
    mixed, starters, credited_line = (
        dict(original, name=f"us_glwb_{case}", inforce=rel(proj, f"glwb_{case}.csv"))
        for case in ("mixed", "starters", "credited")
    )
    mixed["inforce_layout"] = rel(proj, "glwb_mixed_layout.yaml")
    starters["assumptions"] = rel(proj, "glwb_starters.yaml")
    credited_line["assumptions"] = rel(proj, "glwb_credited.yaml")
    check_proj = os.path.join(tmp, "projection.yaml")
    with open(check_proj, "w") as f:
        yaml.safe_dump(dict(doc, lines_of_business=[original, mixed, starters, credited_line]), f)
    run = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", check_proj, "-out", tmp, "-seriatim",
                                            "-detail", "all", "-nonforfeiture", "none", "-financials", "none"]), cwd=root, capture_output=True, text=True)
    if run.returncode != 0:
        print("FAIL gate 3: the engine run failed: " + " / ".join((run.stderr.strip().splitlines() or ["no message"])[-2:]))
        return False
    summary = {r["id"]: r for source in (original, mixed) for r in csv.DictReader(open(f"{tmp}/{source['name']}/policy_summary.csv"))}
    valuation = dt.date.fromisoformat(str(doc["valuation_date"]))
    opts = band.get("options") or {}
    imp = opts.get("mortality_improvement")
    table = read_age_table(rel(statutory_basis(proj, line), band["mortality"]))
    ptable = read_age_table(rel(rel(proj, "../d1_fda.yaml"), contract["annuitization_purchase"]["mortality"]))  # set in the file it extends
    ok, n = True, 0
    records = [r for source in (original, mixed) for r in csv.DictReader(open(source["inforce"]))]
    for rec in records:
        issue = dt.date.fromisoformat(rec["issue_date"])
        k = duration_months(issue, valuation)
        sex = rec["sex"].strip().upper()[:1]
        scale = read_scale(rel(statutory_basis(proj, line), imp["scale"])) if imp else None
        qv, lastv = mortality(table, sex, scale, int(imp["base_year"]) if imp else 2012)
        qp, lastp = mortality(ptable, sex)
        gm = int(crediting["guarantee_months"])
        fda_raw.configure(root)
        plain = {key: v for key, v in rec.items() if not key.startswith("glwb_")}  # the declared rate is the contract's, not the rider's
        _, projected, _ = fda_raw.project(fda_raw.load_fixture_basis(rel(proj, "../d1_fda.yaml")), plain)
        declared = projected[0]["credited_rate"]  # the declared rate of the guarantee period in progress
        started = rec["glwb_withdrawals_started"].strip().upper() == "Y"
        av0 = float(rec["account_value"])
        base0 = float(rec["glwb_benefit_base"]) if rec["glwb_benefit_base"].strip() else av0
        amount0 = float(rec["glwb_guaranteed_amount"]) if rec["glwb_guaranteed_amount"].strip() else 0.0
        # glwb_utilization_reached alone (no glwb_withdrawing_* pool) is the cell's history: every
        # policy on the record is valued not yet withdrawing (UF-2).
        u = float(rec.get("glwb_utilization_reached") or 0)
        assert not any(rec.get(c) for c in rec if c.startswith("glwb_withdrawing_")), "gate 3: no withdrawing pool"

        def value(withdraws):
            return carvm_glwb(av0, k, declared, gm, float(crediting["floor"]), [float(c) for c in contract["surrender_charge_by_policy_year"]],
                              int(rec["issue_age"]), issue.year, qv, lastv, float(band["surrender_rate"]["fixed"]), float(band["plan_a_rate"]["fixed"]),
                              int(opts["stream_horizon_years"]), rider, withdraws, base0, amount0,
                              purchase=(qp, lastp, float(contract["annuitization_purchase"]["rate"])), fee=float(contract.get("policy_fee", 0) or 0))
        want = value(started)
        got = float(summary[rec["id"]]["opening_reserve"]) / float(rec["policy_count"])
        d = abs(got - want[0]) / max(abs(want[0]), 1)
        print(f"{'ok  ' if d <= TOL else 'FAIL'} gate 3 {rec['id']}: {got:.6f}, want {want[0]:.6f} ({want[1]} at {want[2]:.4f}) (relative {d:.1e}, tolerance {TOL:g})")
        ok = ok and d <= TOL and "income" in want[1]
        if "income" not in want[1]:
            print(f"FAIL gate 3 {rec['id']}: no income stream binds, so the gate tests none")
        n += 1
    # The contracts start immediately at 4% of the carried 160,000 base.
    # Their first payment exhausts the one-dollar account. The month-end
    # reserve prices the newly guaranteed amount
    # from the next annual point after a short first interval.
    d = next(csv.DictReader(open(f"{tmp}/us_glwb_starters/GLWB_START_NOW_cashflows.csv")))
    sex, age, issue_year = "F", 53, 2021
    scale = read_scale(rel(statutory_basis(proj, line), imp["scale"])) if imp else None
    qv, lastv = mortality(table, sex, scale, int(imp["base_year"]) if imp else 2012)
    i_a = float(band["plan_a_rate"]["fixed"])
    starter_end = duration_months(dt.date(issue_year, 1, 31), valuation) + 1
    first = (12 - starter_end % 12) / 12
    amount = 160000 * .04
    q_first = qv(age + 5, issue_year + 5)
    want = (1-q_first)**first / (1+i_a)**first * amount * (
        first + annuity_due(age + 6, issue_year + 6, i_a, qv, lastv) - 1)
    lives = float(d["inforce_bom"]) - sum(float(d[col]) for col in ["deaths", "lapses", "annuitizations", "maturity_count"])
    got = float(d["reserve_eom"]) / lives
    relerr = abs(got - want) / want
    print(f"{'ok  ' if relerr <= TOL else 'FAIL'} gate 3 GLWB_START_NOW month 1: {got:.6f}, want {want:.6f} (relative {relerr:.1e})")
    # The credited roll-up gets 5% through the first guarantee, then the
    # 1% floor. Use the same month-end valuation convention as above.
    credited_issue = dt.date(2025, 1, 31)
    credited_duration = duration_months(credited_issue, valuation)
    credited = load_basis(credited_line["assumptions"])["account_value"]["contract"]
    want_credit = carvm_glwb(100000, credited_duration, 0.05, gm, float(crediting["floor"]), [float(c) for c in credited["surrender_charge_by_policy_year"]],
                            53, 2025, qv, lastv, float(band["surrender_rate"]["fixed"]), i_a,
                            int(opts["stream_horizon_years"]), rider_of(credited["glwb"]), False, 160000, 0,
                            purchase=(qp, lastp, float(credited["annuitization_purchase"]["rate"])))
    credit_summary = next(csv.DictReader(open(f"{tmp}/us_glwb_credited/policy_summary.csv")))
    got_credit = float(credit_summary["opening_reserve"])
    credit_err = abs(got_credit - want_credit[0]) / want_credit[0]
    print(f"{'ok  ' if credit_err <= TOL else 'FAIL'} gate 3 GLWB_CREDITED: {got_credit:.6f}, want {want_credit[0]:.6f} ({want_credit[1]}, relative {credit_err:.1e})")
    return ok and n == 3 and relerr <= TOL and credit_err <= TOL and want_credit[1] == "income"

if not glwb_gate():
    fail = True


# ---------------------------------------------------------------- gate 4: the combinations (UC3 §3)
def defining(path, keys):
    """The file of path's extends chain that gives the value at keys (the file a relative path in
    it is relative to), with the value."""
    doc = yaml.safe_load(open(path)) or {}
    v = doc
    for key in keys:
        v = v.get(key) if isinstance(v, dict) else None
    if v is not None:
        return path, v
    if "extends" not in doc:
        raise KeyError(f"{path}: no {'.'.join(keys)}")
    return defining(rel(path, doc["extends"]), keys)


def band_rate(basis_path, basis, r, year):
    """A band rate in force for issue (or deposit) year: fixed, or a rate table by issue year whose
    duration bands give one rate for the year (so the guarantee duration's band does not matter)."""
    if "fixed" in r:
        return float(r["fixed"])
    table = rel(basis_path, basis["rate_tables"][r["table"]])
    rows = [x for x in csv.DictReader(line for line in open(table) if not line.startswith("#")) if int(x["issue_year"]) == year]
    rates = {float(x["rate"]) for x in rows}
    if len(rates) != 1:
        raise ValueError(f"{os.path.basename(table)}: year {year} has {len(rates)} rates over its duration bands")
    return rates.pop()


def combinations_gate():
    """UC3 §3.2 and §3.3: the fixed deferred annuity lines of the combinations fixture
    (testdata/us_stat/combinations/projection_combinations.yaml), each record's reserve per policy at
    the valuation date: a GLWB rider with a market value adjustment (carvm_glwb with the adjustment's
    reading); the change-in-fund basis on the fund by deposit year, with or without an adjustment
    (carvm_cif, each deposit year's part on its year's table rates)."""
    proj = f"{MODEL}/us_stat/combinations/projection_combinations.yaml"
    if not os.path.exists(proj):
        print("FAIL gate 4: no combinations fixture (testdata/us_stat/combinations/projection_combinations.yaml)")
        return False
    doc = yaml.safe_load(open(proj))
    tmp = mkdtemp()
    run = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-out", tmp, "-seriatim",
                                            "-nonforfeiture", "none", "-financials", "none"]), cwd=root, capture_output=True, text=True)
    if run.returncode != 0:
        print("FAIL gate 4: the engine run failed: " + " / ".join((run.stderr.strip().splitlines() or ["no message"])[-2:]))
        return False
    valuation = dt.date.fromisoformat(str(doc["valuation_date"]))
    fda_raw.configure(root)
    ok, kinds = True, set()
    for line in doc["lines_of_business"]:
        if line["product"] != "fda":
            continue
        basis_path = statutory_basis(proj, line)
        basis = yaml.safe_load(open(basis_path))
        band = basis["products"]["fda"]["bands"][0]
        opts = band.get("options") or {}
        terms_path = rel(proj, line["assumptions"])
        terms = load_basis(terms_path)
        avb = terms["account_value"]
        contract, crediting = avb["contract"], avb["crediting"]
        ppath, purchase = defining(terms_path, ("account_value", "contract", "annuitization_purchase"))
        imp = opts.get("mortality_improvement")
        table = read_age_table(rel(basis_path, band["mortality"]))
        ptable = read_age_table(rel(ppath, purchase["mortality"]))
        shares = {}
        if line.get("fund_by_deposit_year"):
            for x in csv.DictReader(open(rel(proj, line["fund_by_deposit_year"]))):
                shares.setdefault(x["id"], []).append((int(x["deposit_year"]), float(x["fund_share"])))
        summary = {r["id"]: r for r in csv.DictReader(open(f"{tmp}/{line['name']}/policy_summary.csv"))}
        for rec in csv.DictReader(open(rel(proj, line["inforce"]))):
            issue = dt.date.fromisoformat(rec["issue_date"])
            k = duration_months(issue, valuation)
            sex = rec["sex"].strip().upper()[:1]
            scale = read_scale(rel(basis_path, imp["scale"])) if imp else None
            qv, lastv = mortality(table, sex, scale, int(imp["base_year"]) if imp else 2012)
            qp, lastp = mortality(ptable, sex)
            plain = {key: v for key, v in rec.items() if not key.startswith("glwb_")}
            # The declared rate of the guarantee period in progress, from the raw oracle on the file
            # at the root of the contract's extends chain, whose crediting no file over it changes.
            croot, cred = defining(terms_path, ("account_value", "crediting"))
            while "extends" in (yaml.safe_load(open(croot)) or {}):
                croot = rel(croot, yaml.safe_load(open(croot))["extends"])
            if cred != (yaml.safe_load(open(croot)).get("account_value") or {}).get("crediting"):
                print(f"FAIL gate 4 {line['name']}: crediting changed over the root of its extends chain")
                ok = False
                continue
            _, projected, _ = fda_raw.project(fda_raw.load_fixture_basis(croot), plain)
            declared = projected[0]["credited_rate"]
            gm, charges = int(crediting["guarantee_months"]), [float(c) for c in contract["surrender_charge_by_policy_year"]]
            av0 = float(rec["account_value"])
            mva = contract.get("market_value_adjustment")
            adj = mva_reading(mva, opts.get("market_value_adjustment_in_streams", "none"), k, gm, declared, charges, 0.0, None) if mva else None
            if mva and str(opts.get("market_value_adjustment_plan_type", "B")).upper() == "A":
                print(f"FAIL gate 4 {rec['id']}: Plan Type A is not recomputed here")
                ok = False
                continue
            if contract.get("glwb"):
                started = rec["glwb_withdrawals_started"].strip().upper() == "Y"
                base0 = float(rec["glwb_benefit_base"]) if rec["glwb_benefit_base"].strip() else av0
                amount0 = float(rec["glwb_guaranteed_amount"]) if rec["glwb_guaranteed_amount"].strip() else 0.0
                want = carvm_glwb(av0, k, declared, gm, float(crediting["floor"]), charges, int(rec["issue_age"]), issue.year, qv, lastv,
                                  band_rate(basis_path, basis, band["surrender_rate"], issue.year), band_rate(basis_path, basis, band["plan_a_rate"], issue.year),
                                  int(opts["stream_horizon_years"]), rider_of(contract["glwb"]), started, base0, amount0,
                                  purchase=(qp, lastp, float(purchase["rate"])), fee=float(contract.get("policy_fee", 0) or 0), adj=adj)
                kind = "GLWB with a market value adjustment" if mva else "GLWB"
            else:
                if band.get("annuity_rate_basis") != "change_in_fund":
                    print(f"FAIL gate 4 {line['name']}: a design gate 4 does not recompute")
                    ok = False
                    continue
                parts = shares.get(rec["id"]) or [(issue.year, 1.0)]
                total = sum(w for _, w in parts)
                parts = [(w / total, band_rate(basis_path, basis, band["surrender_rate"], y), band_rate(basis_path, basis, band["plan_a_rate"], y))
                         for y, w in parts]
                want = carvm_cif(parts, av0, k, declared, guarantee_months=gm, floor=float(crediting["floor"]), charges=charges,
                                 issue_age=int(rec["issue_age"]), issue_year=issue.year, q=qv, horizon=int(opts["stream_horizon_years"]),
                                 fee=float(contract.get("policy_fee", 0) or 0), purchase=(qp, lastp, float(purchase["rate"]), lastv), adj=adj)
                kind = "change in fund" + (" with a market value adjustment" if mva else "") + f" ({len(parts)} deposit years)"
            got = float(summary[rec["id"]]["opening_reserve"]) / float(rec["policy_count"])
            d = abs(got - want[0]) / max(abs(want[0]), 1)
            print(f"{'ok  ' if d <= TOL else 'FAIL'} gate 4 {rec['id']} ({kind}): {got:.6f}, want {want[0]:.6f} ({want[1]} at {want[2]:.4f}) (relative {d:.1e}, tolerance {TOL:g})")
            ok = ok and d <= TOL and math.isfinite(got)
            kinds.add(kind.split(" (")[0])
    need = {"GLWB with a market value adjustment", "change in fund", "change in fund with a market value adjustment"}
    if not need <= kinds:
        print(f"FAIL gate 4: the combinations recomputed {sorted(kinds)}, want {sorted(need)}")
        return False
    return ok


def uf4_fia_combination():
    """AG 35 on one capped strategy with zero volatility (one index path)."""
    from _lib.uf4 import isolated_line

    tmp = mkdtemp()
    projection, doc, line = isolated_line(MODEL, tmp, "fia_combination")
    output = os.path.join(tmp, "output")
    run = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", str(projection),
                                           "-out", output, "-seriatim", "-nonforfeiture", "none",
                                           "-financials", "none"]), cwd=root, capture_output=True, text=True)
    assert run.returncode == 0, run.stderr[-4000:]
    with open(os.path.join(output, line["name"], "policy_summary.csv")) as f:
        result, = csv.DictReader(f)
    with open(line["inforce"]) as f:
        record, = csv.DictReader(f)
    basis_path = line["statutory_basis"]
    band, = load_basis(basis_path)["products"]["fia"]["bands"]
    terms = load_basis(line["assumptions"])["fixed_indexed_annuity"]
    c = terms["contract"]
    ppath, purchase = defining(line["assumptions"], ("fixed_indexed_annuity", "contract", "annuitization_purchase"))
    qv, lastv = mortality(read_age_table(rel(basis_path, band["mortality"])), record["sex"])
    qp, lastp = mortality(read_age_table(rel(ppath, purchase["mortality"])), record["sex"])
    issue = dt.date.fromisoformat(record["issue_date"])
    k = duration_months(issue, dt.date.fromisoformat(str(doc["valuation_date"])))
    assert k % 12 == 0 and int(record["term_months_elapsed"]) == 0
    age = int(record["issue_age"]) + k // 12
    horizon = band["options"]["stream_horizon_years"]
    pricing = band["ag35_pricing"]
    strategy = next(s for s in terms["strategies"] if s["name"] == record["strategies"])
    assert strategy["method"] == "cap" and strategy["term_months"] == 12 and pricing["volatility"] == 0
    assert c["minimum_cash_value"]["rate"] > 0 and c["free_withdrawal"] > 0
    rf = pricing["risk_free"]
    index_credit = min(rf, strategy["cap_by_policy_year"][0])
    i_c, i_a = [band[key]["fixed"] for key in ("surrender_rate", "plan_a_rate")]
    mva = c["market_value_adjustment"]
    charges = c["surrender_charge_by_policy_year"]
    av, minimum = float(record["account_value"]), float(record["minimum_cash_value"])
    free = c["free_withdrawal"]
    assert c["glwb"]["fee_base"] == "account_value" and c["glwb"]["fee_pct"] > 0
    assert c["glwb"]["roll_up"]["until_first_withdrawal"] and c["policy_fee"] == 0
    fee_scale = (1 - c["glwb"]["fee_pct"] / 12) ** 12
    mva_read = mva_reading(mva, "held", k, mva["period_months"], mva["reference_rate"], charges, free, None)
    assert mva_read(k, charges[k // 12]) > 0

    def factor(t):
        month = k + 12 * t
        charge = charges[month // 12]
        return 1 - charge * (1 - free) + mva_read(month, charge)

    def annuity_ratio(t):
        return (annuity_due(age + t, issue.year + k // 12 + t, i_a, qv, lastv)
                / annuity_due(age + t, issue.year + k // 12 + t, purchase["rate"], qp, lastp))

    def split_pv(floor, indexed, rate, t):
        return floor / (1 + rate) ** t + (indexed - floor) / (1 + rf) ** t

    floor_fund = [av]
    survival, death = [1.], [0.]
    for t in range(1, horizon + 1):
        floor_fund.append(floor_fund[-1] * fee_scale)
        death.append(survival[-1] * qv(age + t - 1, issue.year + k // 12 + t - 1))
        survival.append(survival[-1] - death[-1])

    streams = {"cash value": max(av * factor(0), minimum), "annuitize now": av * annuity_ratio(0)}
    crossings = set()
    for w in (0., free):
        floor_account, indexed_account, mcv = av, av, minimum
        withdrawals, deaths = 0., 0.
        for t in range(1, horizon + 1):
            floor_account *= fee_scale
            indexed_account *= fee_scale * (1 + index_credit)
            mcv *= 1 + c["minimum_cash_value"]["rate"]
            deaths += death[t] * split_pv(max(floor_account, mcv), max(indexed_account, mcv), i_a, t)
            cash = split_pv(max(factor(t) * floor_account, mcv), max(factor(t) * indexed_account, mcv), i_c, t)
            annuity = annuity_ratio(t) * split_pv(floor_account, indexed_account, i_a, t)
            surrender = f"surrender year {t}, free share {w}"
            streams[surrender] = deaths + withdrawals + survival[t] * cash
            if factor(t) * floor_account < mcv < factor(t) * indexed_account:
                crossings.add(surrender)
            streams[f"annuitize year {t}, free share {w}"] = deaths + withdrawals + survival[t] * annuity
            withdrawals += survival[t] * w * split_pv(floor_account, indexed_account, i_c, t)
            floor_account *= 1 - w
            indexed_account *= 1 - w
            mcv *= 1 - w

    rider = rider_of(c["glwb"])
    pct = rider["pct"][0][1]
    base = float(record["glwb_benefit_base"])
    assert len(rider["pct"]) == 1 and base > av
    for start in range(1, horizon):
        rolls = max(0, min(start + 1, rider["years"] - k // 12 + 1))
        income = base * (1 + rider["rate"]) ** rolls * pct
        # Before income starts, the guaranteed death benefit includes the
        # minimum. Thereafter it is the floor account net of earlier income.
        pv = sum(death[t] * max(floor_fund[t], minimum * (1 + c["minimum_cash_value"]["rate"]) ** t)
                 / (1 + i_a) ** t for t in range(1, start + 1))
        fund = floor_fund[start]
        for t in range(start + 1, horizon + 1):
            fund *= fee_scale
            from_account = min(income, fund)
            pv += death[t] * fund / (1 + i_a) ** t
            pv += survival[t] * (from_account / (1 + i_c) ** t + (income - from_account) / (1 + i_a) ** t)
            fund -= from_account
        tail = annuity_due(age + horizon, issue.year + k // 12 + horizon, i_a, qv, lastv) - 1
        streams[f"income starting year {start}"] = pv + survival[horizon] * income * tail / (1 + i_a) ** horizon

    binding = max(streams, key=streams.get)
    if binding not in crossings or not binding.endswith(f"free share {free}"):
        raise ValueError(f"{record['id']}: expected a binding withdrawal stream whose surrender crosses the minimum: {binding}")
    want = streams[binding]
    actual = float(result["opening_reserve"]) / float(record["policy_count"])
    difference = abs(actual - want) / want
    print(f"UF4 {record['id']}: FIA with the minimum, free withdrawals, rider fee and held MVA, "
          f"{actual:.8f}, want {want:.8f} ({binding}), relative difference {difference:.3g}")
    return difference <= TOL


def uf4_mixed_change_in_fund():
    """AG 33 streams on each deposit year's rates (the lifetime tail too), added by share before
    the record elects."""
    from _lib.uf4 import isolated_line

    tmp = mkdtemp()
    projection, doc, line = isolated_line(MODEL, tmp, "fda_combination")
    output = os.path.join(tmp, "output")
    run = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", str(projection),
                                           "-out", output, "-seriatim", "-nonforfeiture", "none",
                                           "-financials", "none"]), cwd=root, capture_output=True, text=True)
    assert run.returncode == 0, run.stderr[-4000:]
    with open(os.path.join(output, line["name"], "policy_summary.csv")) as f:
        result, = csv.DictReader(f)
    with open(line["inforce"]) as f:
        record, = csv.DictReader(f)
    basis_path = line["statutory_basis"]
    basis = load_basis(basis_path)
    band, = basis["products"]["fda"]["bands"]
    contract = load_basis(line["assumptions"])["account_value"]
    ppath, purchase = defining(line["assumptions"], ("account_value", "contract", "annuitization_purchase"))
    sex = record["sex"]
    qv, lastv = mortality(read_age_table(rel(basis_path, band["mortality"])), sex)
    qp, lastp = mortality(read_age_table(rel(ppath, purchase["mortality"])), sex)
    with open(line["fund_by_deposit_year"]) as f:
        shares = [(float(r["fund_share"]), int(r["deposit_year"])) for r in csv.DictReader(f) if r["id"] == record["id"]]
    assert len(shares) == 2 and sum(w for w, _ in shares) == 1
    issue = dt.date.fromisoformat(record["issue_date"])
    k = duration_months(issue, dt.date.fromisoformat(str(doc["valuation_date"])))
    credit = contract["crediting"]
    assert k < credit["guarantee_months"]
    c = contract["contract"]
    rider = rider_of(c["glwb"])
    age = int(record["issue_age"])
    benefit_base = float(record["glwb_benefit_base"])
    pct = [rate for min_age, rate in rider["pct"] if min_age <= age + k // 12][-1]

    def elect(started, tail_by_deposit=False):
        parts = []
        for weight, year in shares:
            i_c, i_a = [band_rate(basis_path, basis, band[key], year) for key in ("surrender_rate", "plan_a_rate")]
            streams = []
            tail_rate = i_a if tail_by_deposit else band_rate(basis_path, basis, band["plan_a_rate"], issue.year)
            carvm_glwb(float(record["account_value"]), k, credit["issue"]["rate"], credit["guarantee_months"],
                       credit["floor"], c["surrender_charge_by_policy_year"], age, issue.year, qv, lastv,
                       i_c, i_a, band["options"]["stream_horizon_years"], rider, started, benefit_base,
                       pct * benefit_base, purchase=(qp, lastp, purchase["rate"]), streams=streams,
                       tail_rate=tail_rate)
            parts.append((weight, streams))
        assert [row[1:] for row in parts[0][1]] == [row[1:] for row in parts[1][1]]
        return max((sum(w * rows[i][0] for w, rows in parts), kind, years)
                   for i, (_, kind, years) in enumerate(parts[0][1]))

    # The record carries prior utilization and no withdrawing pool: every policy is valued not yet
    # withdrawing (UF-2). Each deposit year converts its lifetime tail at its own rate (group 143).
    u = float(record["glwb_utilization_reached"])
    assert 0 < u < 1 and not record.get("glwb_withdrawing_policies")
    pending = elect(False, tail_by_deposit=True)
    assert pending[1] == "income"
    want = pending[0]
    actual = float(result["opening_reserve"]) / float(record["policy_count"])
    difference = abs(actual - want) / want
    issue_year_tail = elect(False)[0]
    print(f"{'ok  ' if difference <= TOL else 'FAIL'} UF4 {record['id']}: GLWB change-in-fund opening reserve {actual:.8f}, "
          f"want {want:.8f} (no withdrawing pool, each deposit's own tail rate), relative difference {difference:.3g}; "
          f"issue-year tail conversion {issue_year_tail:.8f} (difference {issue_year_tail - want:+.8f})")
    return difference <= TOL and not math.isclose(issue_year_tail, want, rel_tol=TOL)


if not uf4_fia_combination():
    fail = True

if not uf4_mixed_change_in_fund():
    fail = True

if not combinations_gate():
    fail = True
sys.exit(1 if fail else 0)

