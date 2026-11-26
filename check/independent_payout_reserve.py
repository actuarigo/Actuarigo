"""Raw-input legacy US statutory payout reserve check (unvetted).

Compares monetary reserves until the raw payout state reaches zero for all
seven shipped SPIA contracts, including joint states, VM-V quarter rate,
AG IX-C impaired mortality and guaranteed lump
sums. Raw CSV/YAML/table inputs drive schedule, rates and monthly state counts
through the shared SPIA oracle; the payout reserve is a separate prospective
sum. Later zero-state detail rows have count and sequence checks but no
reserve amount or finite-value check. AG IX-B special split and Model 805
AG 41 are checked separately.
Appendix A P1/P3-P18 amounts remain supplementary targets. Other refund and
COLA contract designs remain unverified. Passing this check is not a vetting of the method.

AUDIT2_S5_PROBE supports amount, nan, missing, duplicate, missing_detail,
duplicate_detail, opening, truncate and blank_id; each must produce FAIL.
Usage: python3 check/independent_payout_reserve.py ROOT [MODEL]
"""
import csv
from collections import defaultdict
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
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.tables import by_age_per_sex  # noqa: E402
from _lib.tables import decrement_dicts
from _lib.payout_raw import project_record  # noqa: E402
from _lib.paid import duration_months, effective_issue  # noqa: E402

root, MODEL = model_paths()

VERBOSE = os.environ.get("CHECK_VERBOSE") == "1"


def read_table(path):
    rows = {}
    for r in decrement_dicts(path, sex_columns=True):
        rows[int(r["age"])] = (float(r["male"]), float(r["female"]))
    return rows


IAM = read_table(f"{root}/tables/USA_Mortality/2012_iam_period_anb.csv")
G2 = by_age_per_sex(f"{root}/tables/USA_Improvements/scale_g2_anb.csv")


def iar(age, year, sex):
    """The 2012 IAR rate: base x (1 - G2)^(year - 2012), rounded half up to 6 decimals."""
    i = 0 if sex == "M" else 1
    base = IAM[age][i]
    if base >= 1:
        return 1.0
    imp = G2[age][i] if age in G2 else 0.0
    q = base * (1 - imp) ** (year - 2012)
    return float(Decimal(repr(q * 1000)).quantize(Decimal("0.001"), rounding=ROUND_HALF_UP) / 1000)


def cohort(age, year, sex):
    """Annual rates for policy years 0, 1, ... to age 120."""
    return [iar(a, year + a - age, sex) for a in range(age, max(IAM) + 1)]


def survival(q, m, frac):
    """Probability of surviving m months from issue on annual rates q."""
    s = 1.0
    for y in range(m // 12):
        if y >= len(q):
            return 0.0
        s *= 1 - q[y]
    y, j = m // 12, m % 12
    if j == 0:
        return s
    if y >= len(q):
        return 0.0
    return s * (1 - j * q[y] / 12 if frac == "udd" else (1 - q[y]) ** (j / 12))


def reserve(c, T, state, i, frac="udd"):
    """The value at month T, before month T's payment, of a contract c in state (both, primary,
    secondary, certain or refund). c: q1, q2 (or None), payments {month: amount}, last_certain,
    last_refund, refund_remainder, fP, fS, cash (premium for a cash refund) and rop (premium
    returned on death before month first)."""
    v = (1 + i) ** (-1 / 12)
    q1, q2 = c["q1"], c.get("q2")
    lc, lr = c.get("last_certain", -1), c.get("last_refund", -1)
    fP, fS = c.get("fP", 1.0), c.get("fS", 1.0)

    def surv(q, m):
        return survival(q, m, frac) / survival(q, T, frac)

    total = 0.0
    paid = {}
    run = 0.0
    for m in sorted(c["payments"]):
        run += c["payments"][m]
        paid[m] = run
    for m, a in c["payments"].items():
        if m < T:
            continue
        if state in ("certain", "refund"):
            if state == "certain" and m <= lc:
                total += v ** (m - T) * a
            if state == "refund" and m <= lr:
                total += v ** (m - T) * (c["refund_remainder"] if m == lr else a)
            continue
        p1 = surv(q1, m) if state in ("both", "primary") else 0.0
        p2 = surv(q2, m) if q2 is not None and state in ("both", "secondary") else 0.0
        if q2 is None:
            alive = {"primary": p1}
        elif state == "both":
            alive = {"both": p1 * p2, "primary": p1 * (1 - p2), "secondary": (1 - p1) * p2}
        else:
            alive = {state: p1 if state == "primary" else p2}
        none = 1 - sum(alive.values())
        if m <= lc or m <= lr:
            pay = sum(alive.values()) * a
            if m <= lc:
                pay += none * a
            elif m <= lr:
                pay += none * (c["refund_remainder"] if m == lr else a)
        else:
            pay = alive.get("both", 0) * a + alive.get("primary", 0) * fP * a + alive.get("secondary", 0) * fS * a
        total += v ** (m - T) * pay
    # Death benefits (single life): paid at the end of the policy year of death.
    for kind in ("cash", "rop"):
        if kind not in c:
            continue
        premium = c[kind]
        for m in range(T, 12 * len(q1)):
            if kind == "rop" and m >= c["first"]:
                break
            dies = surv(q1, m) - surv(q1, m + 1)
            if kind == "cash":
                made = max([paid[k] for k in paid if k <= m], default=0.0)
                db = max(0.0, premium - made)
                if db == 0 and m > max(paid):
                    break
            else:
                db = premium
            total += dies * db * v ** (12 * (m // 12 + 1) - T)
    return total


def annual(first, n=None, payment=10000.0, cola=0.0, life_end=None):
    """Annual payments from month first: n of them, or to life_end."""
    out = {}
    k = 0
    while True:
        m = first + 12 * k
        if (n is not None and k >= n) or (n is None and m >= life_end):
            return out
        out[m] = payment * (1 + cola) ** k
        k += 1


# ---- Gate 2's helpers (USL01_5a) --------------------------------------------------------------------
GATE2_TOL = 1e-9  # relative, on reserve_eom, beyond the rounding of its 10 printed decimals
IAM_FILE = "tables/USA_Mortality/2012_iam_period_anb.csv"
G2_FILE = "tables/USA_Improvements/scale_g2_anb.csv"


def rel_path(base, p):
    return p if os.path.isabs(p) else os.path.normpath(os.path.join(os.path.dirname(base), p))


def us_stat_spia_lines():
    """(projection file, line, valuation-basis file) for every spia line on method us_stat in the
    model folder's projection files (projection*.yaml, and us_stat/*.yaml)."""
    out = []
    for p in sorted(glob.glob(f"{MODEL}/projection*.yaml") + glob.glob(f"{MODEL}/us_stat/*.yaml")):
        try:
            doc = yaml.safe_load(open(p))
        except yaml.YAMLError:
            continue
        if not isinstance(doc, dict) or "lines_of_business" not in doc:
            continue
        for line in doc.get("lines_of_business") or []:
            res = line.get("reserves")
            if line.get("product") != "spia" or not res or res == "none":
                continue
            rp = rel_path(p, res)
            cfg = yaml.safe_load(open(rp)) or {}
            if cfg.get("method") == "us_stat":
                out.append((p, line, rel_path(rp, cfg["valuation_basis"])))
    return out


def same_table(path, table):
    """Whether path is the table (its path under a tables/ folder): the model folder may sit beside a
    copy of tables/, not the repository's (tools/run_outputs.sh)."""
    return path.replace(os.sep, "/").endswith("/" + table)


def months_between(a, b):
    """Whole calendar months from date a to date b (both read as the 1st of their month)."""
    return (b.year - a.year) * 12 + b.month - a.month


def inforce_rows(proj, line):
    """The line's in-force records by id, each field as its layout names it (plain columns only)."""
    layout = yaml.safe_load(open(rel_path(proj, line["inforce_layout"])))
    cols = {f: v["column"] for f, v in (layout.get("fields") or {}).items() if isinstance(v, dict) and "column" in v}
    out = {}
    with open(rel_path(proj, line["inforce"])) as f:
        for r in csv.DictReader(f):
            rec = {k: r.get(c, "") for k, c in cols.items()}
            out[rec["id"]] = rec
    return out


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


def check_line(proj, line, basis_path):
    """Runs the line and recomputes each record's reserve_eom at every month-end: the contracts in
    each state at the start of the next policy month (a single life's inforce_bom; a joint
    contract's both_alive_bom, primary_only_bom and secondary_only_bom; certain_inforce_bom, paying
    on after the lives' deaths) x the state's value then, before that month's payment."""
    basis = yaml.safe_load(open(basis_path))
    bands = ((basis.get("products") or {}).get("spia") or {}).get("bands") or []
    tmp = mkdtemp()
    run = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", line["name"],
                                            "-out", tmp, "-detail", "all", "-seriatim", "-nonforfeiture", "none",
                                            "-financials", "none"]), cwd=root, capture_output=True, text=True)
    if run.returncode != 0:
        err = (run.stderr.strip().splitlines() or ["no message"])[-2:]
        print(f"FAIL {line['name']}: the engine run failed: " + " / ".join(err))
        return float("inf"), 0, [], 0
    out = f"{tmp}/{line['name']}"
    recs = {r["id"]: r for r in csv.DictReader(open(rel_path(proj, line["inforce"]))) }
    if any(not ident.strip() for ident in recs) or len(recs) != sum(1 for _ in csv.DictReader(open(rel_path(proj, line["inforce"])))):
        raise ValueError(f"{line['name']}: blank or duplicate raw policy ID")
    worst, checked, skipped, comparisons = 0.0, 0, [], 0
    ids = list(recs)
    details, summaries = checked_output(out, ids, 12 * int(yaml.safe_load(open(proj))["horizon_years"]))
    valuation = dt.date.fromisoformat(str(yaml.safe_load(open(proj))["valuation_date"]))
    projection_months = 12 * int(yaml.safe_load(open(proj))["horizon_years"])
    for rec in recs.values():
        issue = dt.date.fromisoformat(rec["issue_date"])
        raw_rows, _, labels = project_record(defaultdict(str, rec), rel_path(proj, line["assumptions"]), valuation, projection_months + 1)
        s = {**rec, **labels, "effective_issue_date": effective_issue(issue, valuation).isoformat(),
             "duration_months_at_start": str(duration_months(issue, valuation)),
             "joint": "Y" if rec.get("joint_sex") else "N"}
        band = next((b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"]))), None)
        opts = (band or {}).get("options") or {}
        imp = opts.get("mortality_improvement") or {}
        rate = (band or {}).get("valuation_rate") or {}
        why = None
        if band is None:
            why = "no band"
        elif "fixed" not in rate and rate.get("formula") != "vmv":
            why = "unsupported valuation rate"
        elif not same_table(rel_path(basis_path, band["mortality"]), IAM_FILE) \
                or not same_table(rel_path(basis_path, imp.get("scale", "")), G2_FILE) or imp.get("base_year") != 2012:
            why = "mortality other than the 2012 IAR generational"
        elif s["joint"] == "Y" and not rec.get("joint_sex"):
            why = "joint life with a second life this script cannot read"
        elif s["annuitant_status"] not in ("alive", "both_alive"):
            why = "annuitant status " + s["annuitant_status"]
        elif s["refund_type"] not in ("", "none"):
            why = "refund " + s["refund_type"]
        elif any(rec.get(f, "").strip() not in ("", "0", "none") for f in ("cola_rate", "deferral_death_benefit", "payments_to_date")):
            why = "COLA, a deferral death benefit or payments to date"
        elif rec.get("impairment_basis") not in ("", "ix_c"):
            why = "impairment " + rec["impairment_basis"]
        elif rec.get("payment_basis", "").strip() not in ("", "original"):
            why = "payment_basis " + rec["payment_basis"]
        if why:
            skipped.append(f"{s['id']} ({why})")
            continue
        sex = s["sex"]
        eff = dt.date.fromisoformat(s["effective_issue_date"])
        q = cohort(int(s["issue_age"]), eff.year, sex)
        k = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}[s["annuity_frequency"]]
        first = months_between(eff, dt.date.fromisoformat(s["first_payment_date"]))
        form, pay = s["annuity_form"], float(s["annuity_payment"])
        cy = int(float(s["certain_years"] or 0))
        ty = int(float(s["temporary_years"] or 0))
        count = {"certain": 12 * cy // k, "certain_temporary": 12 * (cy + ty) // k, "temporary": 12 * ty // k}.get(form)
        joint = s["joint"] == "Y"
        q2 = cohort(int(rec["joint_issue_age"]), eff.year, rec["joint_sex"]) if joint else []
        life_end = 12 * max(len(q), len(q2))  # payments while a life can be alive
        payments, n = {}, 0
        while (count is None and first + k * n < life_end) or (count is not None and n < count):
            payments[first + k * n] = pay
            n += 1
        for item in rec.get("lump_sums", "").split(";"):
            if item.strip():
                month, amount = item.split(":")
                payments[int(month)] = payments.get(int(month), 0.0) + float(amount)
        last_certain = first + k * (12 * cy // k - 1) if form in ("certain", "certain_temporary") and cy else -1
        if VERBOSE and s["id"] == "LUMP_C20_M45":
            print(f"    LUMP schedule first {first} interval {k} count {count} last certain {last_certain} lump payments {[(m,a) for m,a in payments.items() if a != pay]}")
        c = {"q1": q, "payments": payments, "last_certain": last_certain}
        if rec.get("impairment_basis") == "ix_c" and float(rec.get("medical_le_reduction") or 0) >= .25:
            reduction = float(rec["medical_le_reduction"])
            true_le = complete_le(q)
            candidates = [age for age in range(int(s["issue_age"]), max(IAM) + 1)
                          if 1 - complete_le(cohort(age, eff.year, sex)) / true_le <= reduction + 1e-15]
            rated = max(candidates)
            target = reserve({"q1": cohort(rated, eff.year, sex), "payments": payments}, 0, "primary", float(band["ix_c_rate"]["fixed"]))
            extra = solve(lambda c_: reserve({"q1": with_extra(q, c_), "payments": payments}, 0, "primary", float(band["ix_c_rate"]["fixed"])) - target)
            c["q1"] = with_extra(q, extra)
        if joint:
            pct = float(rec.get("survivor_pct") or 1)
            c["q2"] = q2
            c["fS"] = pct
            c["fP"] = 1.0 if rec.get("reduce_on") == "primary_death" else pct
        # AG IX's immediate annuity test, for the contracts this gate takes (level payments at
        # regular intervals of at most 12 months): the first payment within 13 months of issue
        # and payments over at least five years.
        # The guaranteed lump sums enter AG IX's annual-payment growth test.
        # For this fixture the regular dates remain annual or more frequent.
        immediate = ag9(sorted(payments.items()), issue_month=eff.month)[0]
        if immediate:
            if "fixed" in rate:
                i = float(rate["fixed"])
            else:
                quarter = f"{issue.year}Q{(issue.month - 1)//3 + 1}"
                rates = list(csv.DictReader(r for r in open(rel_path(basis_path, rate["rates"])) if not r.startswith("#")))
                found = [r for r in rates if r["quarter"] == quarter]
                if len(found) != 1:
                    raise ValueError(f"{s['id']}: missing or duplicate VM-V quarter {quarter}")
                i = float(found[0]["bucket_d"])
        elif "fixed" in (band.get("deferred_valuation_rate") or {}):
            i = float(band["deferred_valuation_rate"]["fixed"])
        else:
            skipped.append(f"{s['id']} (deferred, with no fixed deferred_valuation_rate)")
            continue
        frac = opts.get("fractional_ages", "udd")
        rows = details[s["id"]]
        dur0 = int(s["duration_months_at_start"])
        rec_worst = 0.0
        opening_counts = {"certain": float(raw_rows[0]["certain_inforce_bom"])}
        if joint:
            opening_counts.update(both=float(raw_rows[0]["both_alive_bom"]), primary=float(raw_rows[0]["primary_only_bom"]),
                                  secondary=float(raw_rows[0]["secondary_only_bom"]))
        else:
            opening_counts["primary"] = float(raw_rows[0]["inforce_bom"])
        opening_want = sum(v * reserve(c, dur0, st, i, frac) for st, v in opening_counts.items() if v > 0)
        opening_actual = float(summaries[s["id"]]["opening_reserve"])
        if not (math.isfinite(opening_actual) and math.isfinite(opening_want) and all(math.isfinite(v) for v in opening_counts.values())):
            print(f"FAIL {s['id']}: nonfinite opening reserve or raw state")
            sys.exit(1)
        opening_diff = abs(opening_actual - opening_want) / max(abs(opening_want), 1.0)
        if opening_diff > GATE2_TOL:
            print(f"FAIL {s['id']}: opening actual {opening_actual:.10g} raw {opening_want:.10g}")
            sys.exit(1)
        rec_worst = max(rec_worst, opening_diff)
        comparisons += 1
        for j in range(len(rows)):
            T = dur0 + j + 1  # the policy month after the row's month-end
            counts = {"certain": float(raw_rows[j + 1]["certain_inforce_bom"])}
            if joint:
                counts.update(both=float(raw_rows[j + 1]["both_alive_bom"]), primary=float(raw_rows[j + 1]["primary_only_bom"]),
                              secondary=float(raw_rows[j + 1]["secondary_only_bom"]))
            else:
                counts["primary"] = float(raw_rows[j + 1]["inforce_bom"])
            if not any(v > 0 for v in counts.values()):
                break
            vals = {st: reserve(c, T, st, i, frac) for st, v in counts.items() if v > 0}
            want = sum(counts[st] * v for st, v in vals.items())
            got = float(rows[j]["reserve_eom"])
            if not (math.isfinite(got) and math.isfinite(want) and all(math.isfinite(v) for v in counts.values())):
                print(f"FAIL {s['id']} month {T}: nonfinite reserve, expectation, or raw state")
                sys.exit(1)
            # The outputs print 10 decimals: reserve_eom's own rounding, and the counts' rounding
            # times the value per contract.
            printed = 5e-11 * (1 + sum(vals.values()))
            d = max(0.0, abs(got - want) - printed) / max(abs(want), 1.0)
            if VERBOSE and s["id"] == "LUMP_C20_M45" and (j < 3 or d > rec_worst and d > GATE2_TOL):
                print(f"    {s['id']} month {T}: expected {want:.12g} actual {got:.12g} raw states {counts}")
            rec_worst = max(rec_worst, d)
            comparisons += 1
        if VERBOSE:
            print(f"  {s['id']}: rate {i}, {'immediate' if immediate else 'deferred'}, max relative difference {rec_worst:.2e}")
        worst = max(worst, rec_worst)
        checked += 1
    return worst, checked, skipped, comparisons


failures = []


def gate(what, got, want, tol):
    d = abs(got - want) / abs(want)
    status = "ok  " if d <= tol else "FAIL"
    print(f"{status} {what}: {got:.6f} want {want:.6f} (relative {d:.1e}, tolerance {tol:g})")
    if d > tol:
        failures.append(what)


m65 = cohort(65, 2026, "M")
f62 = cohort(62, 2026, "F")
END = 12 * 60

# P1: certain only.
c = {"q1": m65, "payments": annual(12, 10), "last_certain": 120}
gate("P1 (a) immediate", reserve(c, 0, "certain", 0.0325), 84223.950804, 1e-9)
gate("P1 (a) after 5", reserve(c, 60, "certain", 0.0325) - 10000, 45471.991113, 1e-9)  # just after the 5th payment
cm = {"q1": m65, "payments": {m: 1000.0 for m in range(1, 121)}, "last_certain": 120}
gate("P1 (b) immediate", reserve(cm, 0, "certain", 0.045), 96895.452027, 1e-9)
# P3 life only.
life = {"q1": m65, "payments": annual(12, life_end=END)}
gate("P3 immediate", reserve(life, 0, "primary", 0.045), 138884.365564, 1e-8)
gate("P3 duration 5", reserve(life, 60, "primary", 0.045) - 10000, 123857.730832, 1e-8)
# P4 monthly, UDD and constant force.
monthly = {"q1": m65, "payments": {m: 1000.0 for m in range(1, END)}}
gate("P4 UDD immediate", reserve(monthly, 0, "primary", 0.045), 172101.493394, 1e-8)
gate("P4 constant force immediate", reserve(monthly, 0, "primary", 0.045, "constant_force"), 172069.767893, 1e-8)
# P5 10 certain and life.
cl = {"q1": m65, "payments": annual(12, life_end=END), "last_certain": 120}
gate("P5 at issue", reserve(cl, 0, "primary", 0.045), 141941.287732, 1e-8)
gate("P5 duration 5 dead", reserve(cl, 60, "certain", 0.045) - 10000, 43899.767444, 1e-9)
# P6 joint and survivor.
for pct, fP, want in ((1.0, 1.0, 165198.762893), (0.5, 0.5, 145758.394131), (0.5, 1.0, 152041.564228)):
    j = {"q1": m65, "q2": f62, "payments": annual(12, life_end=END), "fP": fP, "fS": pct}
    gate(f"P6 survivor {pct} primary {fP}", reserve(j, 0, "both", 0.045), want, 1e-8)
# P7 cash refund.
cr = {"q1": m65, "payments": annual(12, life_end=END), "cash": 150000.0}
gate("P7 at issue", reserve(cr, 0, "primary", 0.045), 146738.262195, 1e-8)
# P8 installment refund: 14 payments of 10,000 then 5,000.
ir = {"q1": m65, "payments": annual(12, life_end=END), "last_refund": 180, "refund_remainder": 5000.0}
gate("P8 at issue", reserve(ir, 0, "primary", 0.045), 144998.712917, 1e-8)
# P9 2% COLA.
gate("P9 at issue", reserve({"q1": m65, "payments": annual(12, cola=0.02, life_end=END)}, 0, "primary", 0.045), 171879.197226, 1e-8)
# P10 DIA from age 65, male 55.
m55 = cohort(55, 2026, "M")
dia = {"q1": m55, "payments": annual(120, life_end=12 * 70), "first": 120}
gate("P10 no ROP", reserve(dia, 0, "primary", 0.045), 94165.836838, 1e-8)
gate("P10 ROP", reserve(dict(dia, rop=100000.0), 0, "primary", 0.045), 97052.081728, 1e-8)
gate("P10 duration 10", reserve(dia, 120, "primary", 0.045), 151921.087521, 1e-8)


# ---- USL01_3c: AG IX's immediate annuity test and impaired lives (P13, P17, P18) ----------------


def gate_abs(what, got, want, tol):
    d = abs(got - want)
    status = "ok  " if d <= tol else "FAIL"
    print(f"{status} {what}: {got:.12f} want {want:.12f} (difference {d:.1e}, tolerance {tol:g})")
    if d > tol:
        failures.append(what)


def gate_same(what, got, want):
    status = "ok  " if got == want else "FAIL"
    print(f"{status} {what}: {got} want {want}")
    if got != want:
        failures.append(what)


def ag9(pays, skip_partial=False, calendar=False, issue_month=1):
    """AG IX's test on [(month from issue, amount)]: (immediate, largest year-on-year ratio, months
    covered). Years are contract years (month // 12) or calendar years; a first year whose first
    payment is an interval or more after its start is partial, and skip_partial drops the ratio of
    the year after it; five years or more of payments (first to last plus one interval)."""
    months = [m for m, _ in pays]
    gaps = [b - a for a, b in zip(months, months[1:])]
    interval = gaps[0] if gaps else 12
    year = (lambda m: (issue_month - 1 + m) // 12) if calendar else (lambda m: m // 12)
    totals = {}
    for m, a in pays:
        totals[year(m)] = totals.get(year(m), 0.0) + a
    ys = sorted(totals)
    ratios = [totals[b] / totals[a] for a, b in zip(ys, ys[1:])]
    start = 12 * ys[0] - ((issue_month - 1) if calendar else 0)
    if skip_partial and months[0] - start >= interval:
        ratios = ratios[1:]
    worst = max(ratios, default=0.0)
    period = months[-1] - months[0] + interval
    ok = months[0] <= 13 and all(g == interval and g <= 12 for g in gaps) and worst <= 1.15 + 1e-12 and period >= 60
    return ok, worst, period


P = 10000.0
p13 = {
    "a": [(12 * k, P) for k in range(1, 21)], "b": [(14 + 12 * k, P) for k in range(20)],
    "c": [(13 + k, 1000.0) for k in range(240)], "d": [(12 + 24 * k, P) for k in range(10)],
    "e": [(12 * k, P * 1.02 ** (k - 1)) for k in range(1, 21)], "f": [(12 * k, P * 1.2 ** (k - 1)) for k in range(1, 11)],
    "g": [(12 * k, P * (5 if k % 5 == 0 else 1)) for k in range(1, 21)],
    "h": [(12 * k, P * 1.15 ** min(k - 1, 5)) for k in range(1, 21)], "i": [(12 * k, P) for k in range(1, 21)],
    "j": [(6 + k, 1000.0) for k in range(240)], "k": [(1 + k, 1000.0) for k in range(240)],
    "l": [(12 * k, P) for k in range(1, 5)], "m": [(12 * k, P) for k in range(1, 6)],
}
gate_same("P13 immediate a-m (literal)", "".join("T" if ag9(p13[k])[0] else "F" for k in sorted(p13)), "TFTFTFFTTFTFT")
gate_same("P13 j skipping the partial first year", ag9(p13["j"], skip_partial=True)[0], True)
for k, want in (("f", 1.2), ("g", 5.0), ("h", 1.15)):
    gate_abs(f"P13 {k} max ratio", ag9(p13[k])[1], want, 1e-12)
gate_same("P13 l / m months covered", (ag9(p13["l"])[2], ag9(p13["m"])[2]), (48, 60))
pn = [(k, 1000.0 if k < 18 else 1160.0) for k in range(240)]
gate_abs("P13 n contract years", ag9(pn, issue_month=7)[1], 1.08, 1e-12)
gate_abs("P13 n calendar literal", ag9(pn, calendar=True, issue_month=7)[1], 2.0, 1e-12)
gate_abs("P13 n calendar skip", ag9(pn, skip_partial=True, calendar=True, issue_month=7)[1], 1.16, 1e-12)


def with_extra(q, c):
    return [min(1.0, x + c) for x in q]


def complete_le(q):
    """Complete expectation of life under UDD: the integral of survival, year by year."""
    s, e = 1.0, 0.0
    for x in q:
        e += s * (1 - x / 2)
        s *= 1 - x
    return e


def solve(f):
    """The root of a decreasing f on [0, 1], by bisection."""
    lo, hi = 0.0, 1.0
    for _ in range(100):
        mid = (lo + hi) / 2
        lo, hi = (mid, hi) if f(mid) > 0 else (lo, mid)
    return (lo + hi) / 2


# P17: IX-A, male 40, life expectancy 25.0, 24,000 a year life only, 4.50%.
m40 = cohort(40, 2026, "M")
gate_abs("P17 standard complete life expectancy", complete_le(m40), 49.890388482, 1e-9)
c17 = solve(lambda c: complete_le(with_extra(m40, c)) - 25.0)
gate_abs("P17 c", c17, 0.03006887, 1e-8)
pay40 = annual(12, payment=24000.0, life_end=12 * 82)
for t, want, std in ((0, 296004.634809, 461600.636946), (5, 291247.722944, 446143.404801), (10, 284960.604590, 427676.114021)):
    after = 24000.0 if t else 0.0
    gate(f"P17 reserve with c at {t}", reserve({"q1": with_extra(m40, c17), "payments": pay40}, 12 * t, "primary", 0.045) - after, want, 1e-6)
    gate(f"P17 standard reserve at {t}", reserve({"q1": m40, "payments": pay40}, 12 * t, "primary", 0.045) - after, std, 1e-8)

# P18: IX-C, male 75, 40% reduction, 12,000 a year, Plan Type A 4.50%.
m75 = cohort(75, 2026, "M")
le75 = complete_le(m75)
rated = max(r for r in range(75, 110) if 1 - complete_le(cohort(r, 2026, "M")) / le75 <= 0.40 + 1e-15)
gate_same("P18 rated age", rated, 83)
pay75 = annual(12, payment=12000.0, life_end=12 * 47)
target = reserve({"q1": cohort(rated, 2026, "M"), "payments": pay75}, 0, "primary", 0.045)
gate("P18 PV at the rated age", target, 84071.355858, 1e-8)
c18 = solve(lambda c: reserve({"q1": with_extra(m75, c), "payments": pay75}, 0, "primary", 0.045) - target)
gate_abs("P18 c", c18, 0.04933281, 1e-8)
for t, want in ((5, 72260.984299), (10, 58147.503709)):
    gate(f"P18 minimum reserve at {t}", reserve({"q1": with_extra(m75, c18), "payments": pay75}, 12 * t, "primary", 0.045) - 12000.0, want, 1e-6)


# ---- USL01_4a: AG IX-B (P14 block test, P15 split, P16 graded; reserves/us_stat_ag9b.go) ---------
# The illustrative Plan Type A table of P15 (testdata/us_stat/ag9b_plan_a.csv) by guarantee
# duration in whole years: 5.25% to 5, 5.00% to 10, 4.75% to 20, 4.25% over 20.


def plan_a(years):
    return 0.0525 if years <= 5 else 0.05 if years <= 10 else 0.0475 if years <= 20 else 0.0425


def gd(m):
    """Guarantee duration in whole years, rounded up, from issue to policy month m."""
    return -(-m // 12)


# P15 split: 10,000 a year for 20 years certain at the Plan Type A rate for issue to the first
# payment; 40,000 at years 5, 10, 15, 20, each at the rate for its own guarantee duration.
lumps15 = {12 * k: 40000.0 for k in (5, 10, 15, 20)}


def split(T, q1=None):
    state = "primary" if q1 else "certain"
    base = {"q1": q1 or m65, "payments": annual(12, 20), "last_certain": -1 if q1 else 240}
    v = reserve(base, T, state, plan_a(gd(12)))
    for m, a in lumps15.items():
        v += reserve(dict(base, payments={m: a}), T, state, plan_a(gd(m)))
    if T:  # just after that year's payments
        v -= 10000.0 + lumps15.get(T, 0.0)
    return v


gate("P15 split at issue", split(0), 213302.192694, 1e-9)
for t, want in ((5, 178495.719846), (7, 176566.567272), (10, 133154.178443)):
    gate(f"P15 split at {t}", split(12 * t), want, 1e-9)
gate("P15 life-contingent at issue", split(0, cohort(45, 2026, "M")), 209427.763950, 1e-8)

# Split with step-ups (no Appendix A example; the figures of TestUSStatAG9BSplitStepUps,
# reserves/us_stat_ag9b_test.go): P13 case f, 10,000 a year for 10 years certain growing 20% a
# year. The passing part is each year's payment to 115% of the passing level of the year before,
# at the rate for issue to the first payment; each step-up above it a deferred lump sum at the rate
# for its own guarantee duration.
f_pay = {12 * k: 10000.0 * 1.2 ** (k - 1) for k in range(1, 11)}
f_pass = {12 * k: 10000.0 * 1.15 ** (k - 1) for k in range(1, 11)}


def split_f(T):
    base = {"q1": m65, "payments": f_pass, "last_certain": 120}
    v = reserve(base, T, "certain", plan_a(gd(12)))
    for m in f_pay:
        v += reserve(dict(base, payments={m: f_pay[m] - f_pass[m]}), T, "certain", plan_a(gd(m)))
    return v - (f_pay.get(T, 0.0) if T else 0.0)


gate("split with step-ups (P13 case f) at issue", split_f(0), 184508.194625, 1e-9)
gate("split with step-ups (P13 case f) at 5", split_f(60), 156665.362858, 1e-9)


# P16 graded: level L = 5.25% (issue to the first payment), 4.25% after year 20, X <= 115% L.
def graded_disc(x, after, m):
    if m <= 240:
        return (1 + x) ** (-m / 12)
    return (1 + x) ** (-20) * (1 + after) ** (-(m - 240) / 12)


def graded(pays):
    L, after = plan_a(gd(min(pays))), plan_a(21)
    pv0 = sum(a * (1 + L) ** (-m / 12) for m, a in pays.items())
    lo, hi = 0.0, 0.5
    for _ in range(300):
        if hi - lo <= 1e-15:
            break
        mid = (lo + hi) / 2
        lo, hi = (mid, hi) if sum(a * graded_disc(mid, after, m) for m, a in pays.items()) > pv0 else (lo, mid)
    xs = (lo + hi) / 2
    x = min(xs, int(round(L * 10000)) * 115 / 100 / 10000)  # the cap in basis points

    def res(T):
        g = sum(a * graded_disc(x, after, m) for m, a in pays.items() if m > T) / graded_disc(x, after, T)
        lv = sum(a * (1 + L) ** (-(m - T) / 12) for m, a in pays.items() if m > T)
        return max(g, lv)
    return xs, x, res


case_a = {12 * k: 10000.0 + (40000.0 if k % 5 == 0 else 0.0) for k in range(1, 31)}
xs, x, res = graded(case_a)
gate_abs("P16 case A X", x, 0.053470924895, 1e-10)
for t, want in ((5, 237923.309746), (10, 213068.602593), (20, 138975.122927)):
    gate(f"P16 case A reserve at {t}", res(12 * t), want, 1e-8)
case_b = {12 * k: 2000.0 for k in range(1, 6)}
case_b[540] = 200000.0
xs, x, res = graded(case_b)
gate_abs("P16 case B uncapped X", xs, 0.064408502882, 1e-10)
gate_abs("P16 case B X used", x, 0.060375, 1e-10)
for t, want in ((0, 30290.673727), (10, 39312.766279), (40, 162423.803960)):
    gate(f"P16 case B reserve at {t}", res(12 * t), want, 1e-8)


# P14 block test: each contract's guaranteed payments (before mortality) by calendar year, annual
# on the anniversaries of a 1 January issue; contracts paying at least annually for five years or
# more only; worst ratio of a calendar year to the one before, at most 110% to pass.
def contract(issue_year, amounts):
    return issue_year, amounts


A = [10000.0] * 20
B = [5000.0] * 20
C = [2000.0 * 1.2 ** min(k, 9) for k in range(20)]
D = [10000.0 + (40000.0 if (k + 1) % 5 == 0 else 0.0) for k in range(20)]
E = [3000.0] * 4


def block(contracts):
    tot = {}
    for iy, amounts in contracts:
        if len(amounts) < 5:
            continue  # under five years: a lump sum, not in the block
        for k, a in enumerate(amounts, start=1):
            tot[iy + k] = tot.get(iy + k, 0.0) + a
    ratio, neg_year = max((tot[y] / tot[y - 1], -y) for y in sorted(tot)[1:])  # the first year of a tie
    return ratio, -neg_year, ratio <= 1.10 + 1e-12


def gate_block(what, got, want):
    gate_abs(f"{what} worst ratio", got[0], want[0], 1e-6)
    gate_same(f"{what} worst calendar year / passes", (got[1], got[2]), (want[1], want[2]))


gate_block("P14 block 1 (A+B+C, E left out)", block([(2026, A), (2026, B), (2026, C), (2026, E)]), (1.072879, 2036, True))
gate_block("P14 block 2 (A+B+C+D)", block([(2026, A), (2026, B), (2026, C), (2026, D)]), (2.429969, 2031, False))
gate_block("P14 block 3 (A+C+C')", block([(2026, A), (2026, C), (2026, C)]), (1.126469, 2036, False))
gate_block("P14 two issue years: 2026 block", block([(2026, A), (2026, B), (2026, C)]), (1.072879, 2036, True))
gate_block("P14 two issue years: 2027 block", block([(2027, D)]), (5.0, 2032, False))

if failures:
    print(f"FAIL payout reserve recompute: {len(failures)} Appendix A value(s) not reproduced: {', '.join(failures)}")
    sys.exit(1)

# ---- Gate 2 (USL01_5a): the model's us_stat spia lines, record by record --------------------------
LINES = us_stat_spia_lines()
if not LINES:
    print("no us_stat spia line to check yet")
    sys.exit(0)
fail, total = False, 0
for proj, line, basis in LINES:
    worst, checked, skipped, comparisons = check_line(proj, line, basis)
    print(f"{os.path.basename(proj)} line {line['name']}: {checked} records, {comparisons} comparisons, max relative difference {worst:.2e} (tolerance {GATE2_TOL:g})")
    if skipped:
        print(f"FAIL not recomputed ({len(skipped)}): " + ", ".join(skipped))
        fail = True
    if not worst <= GATE2_TOL:
        print(f"FAIL {line['name']}: max relative difference {worst:.2e} is above the tolerance {GATE2_TOL:g}")
        fail = True
    total += checked
if total == 0:
    print("FAIL gate 2: the model's us_stat spia lines have no record this script recomputes, so it checks nothing")
    fail = True
sys.exit(1 if fail else 0)
