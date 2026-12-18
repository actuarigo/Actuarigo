"""Raw-input legacy US statutory life reserve check (unvetted).

Recomputes shipped whole-life, preneed, endowment and term records, including
the AF1c participating fixture with existing additions (no future purchases).
A limited-pay control from that fixture stays in force beyond the valuation table.
Record amounts, issue dates, NY Table A issue rates, benefit grading, valuation
mortality and monthly experience counts come from raw CSV/YAML/tables. Annual
net premiums and prospective reserves are summed
forward, then compared with actual engine reserve columns at each eligible
month-end. In the zero-in-force branch, the zero comparison does not reject
NaN; WLSP_M60_C's late zero-state rows have that limitation. The run
explicitly selects no nonforfeiture basis, so the shipped
whole-life floor has zero contractual cash value. The Model 830 term records
are one-segment level-premium cases; segmented/post-level cash-value cases
remain unverified here. Passing this check is not a vetting of the method.

AUDIT2_S5_PROBE supports amount, nan, missing, duplicate, missing_detail,
duplicate_detail, opening, truncate and blank_id; each must produce FAIL.
Usage: python3 check/independent_crvm.py ROOT [MODEL]
"""
import csv
import datetime as dt
import glob
import math
import os
import subprocess
import sys

import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import decrement_dicts, decrement_rows
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths, statutory_basis  # noqa: E402
from _lib.paid import duration_months  # noqa: E402

root, MODEL = model_paths()
TOL = 1e-6  # per 1,000 of face
VERBOSE = os.environ.get("CHECK_VERBOSE") == "1"
AG_XXI = dt.date(1987, 1, 1)
LIFE = ("whole_life", "preneed", "term", "endowment")


def rel(base, p):
    return p if os.path.isabs(p) else os.path.normpath(os.path.join(os.path.dirname(base), p))


def us_stat_lines():
    """(projection file, line, statutory basis file) for every line on reserve_method us_stat."""
    out = []
    files = sorted(glob.glob(f"{MODEL}/projection*.yaml") + glob.glob(f"{MODEL}/us_stat/*.yaml"))
    for p in files:
        try:
            doc = yaml.safe_load(open(p))
        except yaml.YAMLError:
            continue
        if not isinstance(doc, dict) or "lines_of_business" not in doc:
            continue
        for line in doc.get("lines_of_business") or []:
            bp = statutory_basis(p, line)
            if bp is None or not os.path.exists(bp):
                continue
            if line.get("product") in LIFE:
                bands = (((yaml.safe_load(open(bp)) or {}).get("products") or {}).get(line["product"]) or {}).get("bands") or []
                if bands and all((b.get("options") or {}).get("method") == "vm20_npr" for b in bands):
                    continue  # the VM-20 NPR: check/independent_vm20_npr.py
                out.append((p, line, bp))
    return out


def load_table(path):
    """A valuation table: {key: (select {issue age: [q by duration]}, ultimate {age: q}, period)},
    key (sex, smoker, uw_class) with '' for a column the table lacks."""
    rows = decrement_rows(path, sex_columns=True)
    head = [h.strip() for h in rows[0]]
    blocks = {}
    if head[:3] == ["age", "male", "female"]:
        for sex, col in (("M", 1), ("F", 2)):
            blocks[(sex,)] = ({}, {int(r[0]): float(r[col]) for r in rows[1:]}, 0)
        return blocks, ("sex",)
    keys = [h for h in head if h in ("sex", "smoker", "uw_class")]
    nk = len(keys)
    durs = [h for h in head[nk:] if h.startswith("dur")]
    for r in rows[1:]:
        k = tuple(r[i].strip() for i in range(nk))
        sel, ult, _ = blocks.setdefault(k, ({}, {}, len(durs)))
        age = int(r[nk])
        if durs:
            sel[age] = [float(x) for x in r[nk + 1:nk + 1 + len(durs)]]
            ult[age + len(durs)] = float(r[nk + 1 + len(durs)])
        else:
            ult[age] = float(r[nk + 1])
    return blocks, tuple(keys)


def block_for(table, rec):
    blocks, keys = table
    sm = {"nonsmoker": "NS", "smoker": "S"}.get(rec["smoker"].strip().lower(), "")
    want = {"sex": rec["sex"].strip().upper()[:1], "smoker": sm, "uw_class": rec["uw_class"].strip()}
    k = tuple(want[c] for c in keys)
    if not keys:
        k = ()
    return blocks.get(k)


def q_at(block, x, year):
    sel, ult, period = block
    if year <= period and x in sel:
        return sel[x][year - 1]
    a = x + year - 1
    return ult.get(a, 1.0)


def last_age(block):
    return max(block[1])


def crvm(block, x, i, n, m, db, endow, method, single, issue, fd=1.0, gross=None):
    """Terminal reserves V[0..n] per unit of the record's amounts, the net premiums by policy year
    (index 1..n; alpha in year 1), the death share of the future benefits by duration (1 - the
    pure endowment's PV / all benefits' PV), and with gross (the annual gross premium per unit) the
    deficiency reserves D[0..n] (deficiency: svl; else None). fd scales every death benefit
    (immediate_claims half_year, i_over_delta)."""
    v = 1 / (1 + i)
    db0 = db
    db = lambda y: fd * db0(y)
    q = [q_at(block, x, y) for y in range(1, n + 1)]

    def pvb(t):
        pv, s, d = 0.0, 1.0, 1.0
        for y in range(t + 1, n + 1):
            d *= v
            pv += s * q[y - 1] * d * db(y)
            s *= 1 - q[y - 1]
        return pv + s * d * endow

    def ann(t, mm):
        a, s, d = 0.0, 1.0, 1.0
        for y in range(t + 1, mm + 1):
            a += s * d
            s *= 1 - q[y - 1]
            d *= v
        return a

    def share(t):
        pe, s, d = endow, 1.0, 1.0
        for y in range(t + 1, n + 1):
            s *= 1 - q[y - 1]
            d *= v
        pe *= s * d
        b = pvb(t)
        return (b - pe) / b if b > 0 else (0.0 if pe > 0 else 1.0)

    shares = [share(t) for t in range(n + 1)]
    if single:
        return [pvb(t) for t in range(n + 1)], [0.0] * (n + 2), shares, ([0.0] * (n + 1) if gross is not None else None)
    A0, a0 = pvb(0), ann(0, m)
    P = A0 / a0
    beta, allow = P, 0.0
    if method == "crvm":
        B = v * q[0] * db(1)
        Aa = (A0 - B) / (a0 - 1)
        ys = [y for y in range(2, 11) if y <= n]
        amt = sum(db(y) for y in ys) / len(ys)
        x1 = x + 1
        top = last_age(block)
        pv19, an19, s, d = 0.0, 0.0, 1.0, 1.0
        for y in range(1, top + 1 - x1 + 1):
            qq = q_at(block, x1, y)
            if y <= 19:
                an19 += s * d
            pv19 += s * qq * d * v * fd
            s *= 1 - qq
            d *= v
        cap = amt * pv19 / an19
        allow = min(Aa, cap) - B
        if allow < 0 and issue >= AG_XXI:
            allow = 0.0
        beta = P + allow / a0
    out, formula = [], []
    for t in range(n + 1):
        prem = beta * ann(t, max(m, t)) - (allow if t == 0 else 0.0)
        formula.append(pvb(t) - prem)
        out.append(max(0.0, pvb(t) - prem))
    net = [0.0] + [(beta if y <= m else 0.0) - (allow if y == 1 else 0.0) for y in range(1, n + 1)] + [0.0]
    if gross is None:
        return out, net, shares, None
    # The shortfalls of the net premiums (alpha in year 1, beta after) below the gross premium.
    short = [0.0] + [max(0.0, (beta - (allow if y == 1 else 0.0)) - gross) if y <= m else 0.0 for y in range(1, n + 1)]
    D = []
    for t in range(n + 1):
        pv, s, d = 0.0, 1.0, 1.0
        for y in range(t + 1, n + 1):
            pv += s * d * short[y]
            s *= 1 - q[y - 1]
            d *= v
        D.append(max(0.0, formula[t] + pv - out[t]))
    return out, net, shares, D


TIMINGS = ("terminal_interpolated_plus_unearned", "terminal_interpolated", "mean")  # the default first
CLAIMS = ("none", "ag32_third", "ag32_half", "half_year", "i_over_delta")
MODES = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12, "single": 1}


def reported(timing, x, net, k, n, per_year=1):
    """The timing convention at month-end k on the terminal values x and the net premiums net,
    for per_year installments a year."""
    y = max(1, -(-k // 12))
    if k == 12 * n and timing == "terminal_interpolated":
        return x[n]
    if y > n:
        return 0.0
    s = (k - 12 * (y - 1)) / 12
    if timing == "terminal_interpolated":
        return x[y - 1] + s * (x[y] - x[y - 1])
    if timing == "terminal_interpolated_plus_unearned":
        if s == 1:
            return x[y]
        due = [12 * (y - 1) + j * 12 // per_year for j in range(per_year)]
        later = [d for d in due if d > k or (d == k and k != 12 * (y - 1))]
        u = (later[0] - k) / 12 if later else 1 - s
        return (1 - s) * x[y - 1] + s * x[y] + u * net[y]
    if timing == "mean":
        return (x[y - 1] + net[y] + x[y]) / 2
    return (x[y - 1] + x[y]) / 2


def rate_of(band):
    r = band.get("valuation_rate") or {}
    return r.get("fixed")


def merge(base, child):
    """A child YAML over its base (extends): maps merge key by key, anything else replaces."""
    out = dict(base)
    for k, v in child.items():
        out[k] = merge(out[k], v) if isinstance(v, dict) and isinstance(out.get(k), dict) else v
    return out


def load_basis(path):
    """A liability basis with its extends chain merged."""
    doc = yaml.safe_load(open(path)) or {}
    if "extends" in doc:
        doc = merge(load_basis(rel(path, doc.pop("extends"))), doc)
    return doc


RULE_FIELDS = {"plan": "plan_code", "sex": "sex", "smoker": "smoker", "uw_class": "uw_class", "cohort": "cohort"}


def rule_value(v, rec):
    """A value that may vary by policy: a list of {<field>: ..., value} rules, the first that
    matches the record's plan, sex, smoker, uw_class, cohort or an in-force attribute (its
    policy summary column attr_<name>); (value, ok), value None when no rule matches. A rule on a
    field the policy summary does not show is not read here (ok False)."""
    if not (isinstance(v, list) and v and all(isinstance(r, dict) and "value" in r for r in v)):
        return v, True
    col = lambda k: RULE_FIELDS.get(k) or "attr_" + k  # an in-force attribute's policy summary column
    for r in v:
        keys = [k for k in r if k != "value"]
        if any(col(k) not in rec for k in keys):
            return None, False
        if all(rec[col(k)].strip() in [str(x) for x in (r[k] if isinstance(r[k], list) else [r[k]])] for k in keys):
            return r["value"], True
    return None, True  # no rule matches


def endowment_terms(block, rec):
    """The record's endowment terms from the line's endowment block: (terms, why-not)."""
    pct, ok1 = rule_value(block.get("maturity_pct_of_face", 1.0), rec)
    sb, ok2 = rule_value(block.get("survival_benefits", []), rec)
    if not (ok1 and ok2) or not isinstance(pct, (int, float)):
        return None, "endowment terms varying by a field this script does not read"
    if sb:
        return None, "survival benefits (refused by us_stat)"
    if block.get("face_after_survival_benefit", "unchanged") != "unchanged":
        return None, "face_after_survival_benefit reduced (refused by us_stat)"
    return {"maturity_pct": float(pct), "no_death_benefit": block.get("death_benefit", "face") == "none"}, None


def raw_rule(value, rec):
    """Choose a declared assumption rule from the CSV record alone."""
    if not isinstance(value, list) or not value or not isinstance(value[0], dict):
        return value
    for rule in value:
        matches = True
        for key, target in rule.items():
            if key == "value":
                continue
            actual = rec.get("plan_code" if key == "plan" else key, "")
            if key == "sex":
                actual = {"M": "male", "F": "female"}.get(actual, actual)
            if key == "issue_age" and isinstance(target, list):
                matches &= float(target[0]) <= float(actual) <= float(target[1])
            else:
                matches &= str(actual).lower() in [str(x).lower() for x in (target if isinstance(target, list) else [target])]
        if matches:
            return rule["value"]
    raise ValueError(f"{rec['id']}: no matching raw assumption rule")


def raw_counts(rec, assumptions, assumptions_path, valuation, months, stop_month):
    """Monthly active counts from experience mortality and lapse, starting at the raw in force."""
    mort = assumptions["mortality"]
    table_path = rel(assumptions_path, raw_rule(mort["table"], rec))
    if not os.path.exists(table_path) and "tables/" in table_path:
        table_path = f"{root}/tables/" + table_path.split("tables/", 1)[1]
    rows = [r for r in decrement_dicts(table_path) if r["sex"] == rec["sex"]]
    select = {int(r["issue_age"]): [float(r[f"dur{j}"]) for j in range(1, 11)] for r in rows}
    ultimate = {int(r["issue_age"]) + 10: float(r["ultimate"]) for r in rows}
    issue = dt.date.fromisoformat(rec["issue_date"])
    x = int(rec["issue_age"])
    dur = duration_months(issue, valuation)
    scalar = float(raw_rule(mort["scalar"], rec))
    imp = mort["improvement"]
    lapse = raw_rule(assumptions["lapse"]["rates_by_policy_year"], rec)
    count = float(rec["policy_count"])
    counts = []
    for t in range(months):
        k = dur + t
        if k >= stop_month:
            count = 0.0
        py = k // 12 + 1
        exhausted = py > 10 and x + py - 1 not in ultimate
        annual = select[x][py - 1] if py <= 10 else ultimate.get(x + py - 1, 1.0)
        calendar = valuation.year + (valuation.month + t) // 12
        annual = 1.0 if exhausted else min(1.0, annual * scalar * (1 - float(raw_rule(imp.get("rate", 0), rec))) ** max(0, calendar - int(imp.get("base_year", 2015))))
        qm = 1 - (1 - annual) ** (1 / 12)
        wm = 1 - (1 - float(lapse[min(py - 1, len(lapse) - 1)])) ** (1 / 12) if lapse else 0.0
        counts.append(count)
        count *= (1 - qm) * (1 - wm)
        if k + 1 >= stop_month:
            count = 0.0
    return counts + [count]


def checked_output(out, ids, months):
    """Read the actual comparison rows, with a controlled output mutation for gate probes."""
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


def paid_up_control(proj, line):
    """Re-run the shipped participating control with an older, limited-pay record."""
    tmp = mkdtemp()
    doc = load_basis(proj)
    record_file = rel(proj, line["inforce"])
    with open(record_file, newline="") as f:
        raw = csv.DictReader(f)
        record = next(raw)
        fieldnames = raw.fieldnames
    record.update(id="AF1C_PAR_AFTER_PAY", issue_date="1972-02-01", pay_years="50")
    inforce = f"{tmp}/paid_up.csv"
    with open(inforce, "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames)
        w.writeheader()
        w.writerow(record)
    control = {**line, "name": "us_par_after_pay", "inforce": inforce}
    for key in ("inforce_layout", "assumptions", "statutory_basis"):
        control[key] = rel(proj, control[key])
    doc["lines_of_business"] = [control]
    control_projection = f"{tmp}/paid_up.yaml"
    with open(control_projection, "w") as f:
        yaml.safe_dump(doc, f)
    return control_projection, control


def check_line(proj, line, basis_path, require_pua_tail=False):
    basis = yaml.safe_load(open(basis_path))
    product = line["product"]
    bands = ((basis.get("products") or {}).get(product) or {}).get("bands") or []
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
    line_basis = load_basis(rel(proj, line["assumptions"]))
    endow_basis = (line_basis.get("endowment") or {}) if product == "endowment" else {}
    limits = line_basis.get("limited_death_benefit")
    worst, checked, skipped, comparisons = 0.0, 0, [], 0
    tables = {}
    checked_paid_up_pua, checked_pua_tail = False, False
    # Read in-force inputs independently of the engine summary.
    raw = list(csv.DictReader(open(rel(proj, line["inforce"]))))
    ids = [r["id"] for r in raw]
    if not ids or len(ids) != len(set(ids)):
        raise ValueError(f"{line['name']}: empty or duplicate raw policy IDs")
    details, summaries = checked_output(out, ids, 12 * int(load_basis(proj)["horizon_years"]))
    for rec in raw:
        issue = dt.date.fromisoformat(rec["issue_date"])
        band = next((b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"]))), None)
        opts = (band or {}).get("options") or {}
        why = None
        mode = rec["premium_mode"]
        if band is None:
            why = "no band"
        elif rate_of(band) is None and not (band.get("valuation_rate") or {}).get("table"):
            why = "unsupported valuation rate"
        elif opts.get("death_benefit_timing", "end_of_policy_year") != "end_of_policy_year" or opts.get("negative_allowance") \
                or opts.get("table_age_basis") != opts.get("policy_age_basis") \
                or opts.get("timing", TIMINGS[0]) not in TIMINGS or opts.get("immediate_claims", "none") not in CLAIMS:
            why = "options other than the defaults"
        elif "endowment_test_1985" in opts:
            why = "endowment_test_1985: the 1985 test is the Go tests'"
        elif opts.get("deficiency_net_premium", "method") != "method":
            why = "deficiency_net_premium " + str(opts.get("deficiency_net_premium")) + ": the YRT scale is the Go tests'"
        elif opts.get("deficiency") == "svl" and mode not in ("annual", "single"):
            why = "premium mode " + mode + " with deficiency: svl"
        elif mode not in MODES:
            why = "premium mode " + mode
        elif rec.get("premium_scale_pattern", "level") not in ("", "level"):
            why = "non-level premiums (" + rec["premium_scale_pattern"] + "): the AG XXI uniform percentage is the Go tests'"
        elif product == "term" and float(rec.get("plt_to_age") or 0) > 0:
            why = "post-level term: Model 830 segments it (USL02_1 Phase 3; the Go tests')"
        elif product == "term" and issue >= dt.date(2000, 1, 1) and opts.get("model_830", True) is not False \
                and (opts.get("timing", TIMINGS[0]) != TIMINGS[0] or opts.get("select_factors") or opts.get("x_factors")):
            why = "Model 830's tabular cost minimum or select factors with this timing (the Go tests')"
        elif rec.get("rop", "N") == "Y" or float(rec.get("face_growth") or 0) != 0:
            why = "return of premium or face growth"
        elif limits not in (None, "none"):
            lim = raw_rule(limits, {**rec, "graded_schedule": rec.get("graded_pcts", "")})
            if lim not in (None, "none"):
                periods = lim.get("periods", []) if isinstance(lim, dict) else []
                shares = [float(p) for p in rec.get("graded_pcts", "").split("|") if p]
                if [(int(p["to_month"]), float(p["face_share"])) for p in periods] != [(12 * (i + 1), p) for i, p in enumerate(shares)]:
                    why = "limited death benefit differs from raw grading"
        if why is None and product == "endowment":
            terms, why = endowment_terms(endow_basis, rec)
        if why:
            skipped.append(f"{rec['id']} ({why})")
            continue
        mort = rel(basis_path, band["mortality"])
        tables.setdefault(mort, load_table(mort))
        block = block_for(tables[mort], rec)
        x = int(rec["issue_age"])
        top = last_age(block)
        n = top + 1 - x
        cy, ca = rec.get("coverage_years") or "", rec.get("coverage_to_age") or ""
        if cy and int(float(cy)) > 0:
            n = min(n, int(float(cy)))
        if ca and int(float(ca)) > 0:
            n = min(n, int(float(ca)) - x)
        single = mode == "single"
        m = 1 if single else min(int(rec["pay_years"]), n)
        face = float(rec["face"])
        pcts = [float(p) for p in rec.get("graded_pcts", "").replace("|", ";").split(";") if p.strip()] if rec.get("graded") == "Y" else []
        no_db, endow = False, 0.0
        if product == "endowment":
            no_db, endow = terms["no_death_benefit"], 1000.0 * terms["maturity_pct"]
        db = lambda y, pcts=pcts, no_db=no_db: 0.0 if no_db else 1000.0 * (pcts[y - 1] if y <= len(pcts) else 1.0)
        rows = details[rec["id"]]
        valuation = dt.date.fromisoformat(str(load_basis(proj)["valuation_date"]))
        dur0 = duration_months(issue, valuation)
        if rate_of(band) is not None:
            i_rate = float(rate_of(band))
        else:
            series = (band.get("valuation_rate") or {})["table"]
            rate_table = ((basis.get("rate_tables") or {}).get(series))
            rate_rows = list(csv.DictReader(r for r in open(rel(basis_path, rate_table)) if not r.startswith("#")))
            duration_band = "le10" if n <= 10 else "10to20" if n <= 20 else "gt20"
            matches = [r for r in rate_rows if int(r["issue_year"]) == issue.year and r["duration_band"] == duration_band]
            if len(matches) != 1:
                raise ValueError(f"{rec['id']}: missing or duplicate rate for {issue.year}/{duration_band}")
            i_rate = float(matches[0]["rate"])
        timing, claims = opts.get("timing", TIMINGS[0]), opts.get("immediate_claims", "none")
        fd = {"half_year": (1 + i_rate) ** 0.5, "i_over_delta": i_rate / math.log1p(i_rate) if i_rate else 1.0}.get(claims, 1.0)
        deficiency, floor = opts.get("deficiency") == "svl", opts.get("cash_value_floor") is True
        gross = float(rec["modal_premium"]) / face * 1000 if deficiency else None
        V, net, shares, D = crvm(block, x, i_rate, n, m, db, endow, opts.get("method"), single, issue, fd, gross)
        if n == top + 1 - x and not endow:
            V[n] = 1000.0  # past the table's end a death is certain: the last terminal reserve is the face
        if single:
            net = [0.0] * (n + 2)
        ag32 = {"ag32_third": i_rate / 3, "ag32_half": i_rate / 2}.get(claims, 0.0)
        death = [V[t] * shares[t] for t in range(n + 1)]
        dnet = [0.0] + [net[y] * shares[y - 1] for y in range(1, n + 1)] + [0.0]
        # Existing guaranteed additions are a separate paid-up benefit. The
        # fixture has no future purchases; use raw in-force face, not output face.
        pua_ratio = float(rec.get("pua_face") or 0) / face
        pua_values, _, pua_shares, _ = crvm(block, x, i_rate, n, 1,
                                           lambda y: 1000.0, endow, "net_level", True, issue, fd)
        if n == top + 1 - x and not endow:
            pua_values[n] = 1000.0
        pua_death = [pua_values[j] * pua_shares[j] for j in range(n + 1)]
        zero_net = [0.0] * (n + 2)

        # A whole-life death is certain at the valuation table's limit. If
        # experience still has survivors past it, hold the full face for them.
        terminal = 1000.0 if product in ("whole_life", "preneed") and not cy and not ca and block[1][top] == 1 else 0.0

        def pua_expected(k):
            if k > 12 * n:
                return pua_ratio * terminal
            value = reported(timing, pua_values, zero_net, k, n)
            if ag32:
                value += ag32 * reported(timing, pua_death, zero_net, k, n)
            return pua_ratio * value

        per_year = MODES[mode]
        asset_on = opts.get("deferred_premium_asset") is True

        model830 = product == "term" and issue.year >= 2000 and opts.get("model_830", True) is not False
        ultimate = block[1]
        first_ultimate = min(ultimate)

        def expected(k):
            r = reported(timing, V, net, k, n, per_year)
            if ag32:
                r += ag32 * reported(timing, death, dnet, k, n, per_year)
            if not model830 or single or k > 12 * n:
                return r
            # A-830 ¶23: one year of tabular cost, prorated to the
            # next paid-to date, using ultimate mortality from 2004.
            y = max(1, (k + 11) // 12)
            months = k - 12 * (y - 1)
            step = 12 // per_year
            remaining = 12 - months if y > m else (step if months == 0 else (-months) % step)
            q = (ultimate[max(first_ultimate, x+y-1)] if issue.year >= 2004
                 else q_at(block, x, y))
            tabular = db(y) * q * fd / (1 + i_rate)
            return max(r, tabular * remaining / 12)

        def asset(k):
            y = max(1, -(-k // 12))
            if single or y > m or y > n:
                return 0.0
            due = [12 * (y - 1) + j * 12 // per_year for j in range(per_year)]
            return (len(due) - sum(1 for d in due if d < k)) / len(due) * net[y]

        experience_stop = 12 * n if product in ("term", "endowment") else 10**9
        counts = raw_counts(rec, line_basis, rel(proj, line["assumptions"]), valuation, len(rows), experience_stop)

        def count(i, k):
            """The policies at the month-end from the raw record and experience basis."""
            return counts[i + 1] if i + 1 < len(counts) else None

        rec_worst = 0.0
        opening = expected(dur0) + pua_expected(dur0)
        if deficiency:
            opening += reported(timing, D, [0.0] * (n + 2), dur0, n)
        if floor:
            opening = max(opening, 0.0)
        opening_actual = float(summaries[rec["id"]]["opening_reserve"])
        opening_want = opening * counts[0] * face / 1000
        if not (math.isfinite(opening_actual) and math.isfinite(opening_want)):
            print(f"FAIL {rec['id']}: nonfinite opening reserve")
            sys.exit(1)
        opening_diff = abs(opening_actual - opening_want) * 1000 / max(counts[0] * face, 1)
        if opening_diff > TOL:
            print(f"FAIL {rec['id']}: opening actual {opening_actual:.10g} raw {opening_want:.10g}")
            sys.exit(1)
        rec_worst = max(rec_worst, opening_diff)
        comparisons += 1
        for i, r in enumerate(rows):
            k = dur0 + i + 1  # the policy month the row's month-end ends
            if k > 12 * n:
                inforce = count(i, k)
                pua = pua_expected(k)
                checked_pua_tail |= bool(inforce and terminal and pua_ratio)
                vals = [("reserve_eom", terminal + pua)]
                if pua_ratio:
                    vals.append(("pua_reserve_eom", pua))
                for column, per_thousand in vals:
                    got = float(r[column])
                    want_tail = per_thousand * face / 1000 * (inforce or 0)
                    if not (math.isfinite(got) and math.isfinite(want_tail)) or abs(got - want_tail) > 1e-6:
                        print(f"FAIL {rec['id']} month {k}: {column} {got} vs raw terminal {want_tail}")
                        sys.exit(1)
                    comparisons += 1
                continue
            inforce = count(i, k)
            if not inforce:
                if abs(float(r["reserve_eom"])) > 5e-10:
                    print(f"FAIL {rec['id']} month {k}: reserve after raw in-force ended is nonzero")
                    sys.exit(1)
                comparisons += 1
                continue
            pua = pua_expected(k)
            want = expected(k) + pua
            vals = []
            if pua_ratio:
                checked_paid_up_pua |= k > 12 * m and pua > 0
                vals.append((float(r["pua_reserve_eom"]), pua))
            if deficiency:
                d = reported(timing, D, [0.0] * (n + 2), k, n)
                vals.append((float(r["deficiency_reserve_eom"]), d))
                want += d
            if floor:
                # This independent run passes -nonforfeiture none and the shipped
                # whole-life assumption has no contractual cash-value schedule.
                if line_basis.get("cash_values") not in (None, "none"):
                    raise ValueError(f"{rec['id']}: raw cash-value schedule needs a separate oracle")
                excess = max(0.0, -want)
                vals.append((float(r["cash_value_floor_excess_eom"]), excess))
                want += excess
            vals.append((float(r["reserve_eom"]), want))
            if asset_on:
                vals.append((float(r["deferred_premium_asset_eom"]), asset(k)))
            for res, want in vals:
                comparisons += 1
                if not (math.isfinite(res) and math.isfinite(want) and math.isfinite(inforce)):
                    print(f"FAIL {rec['id']} month {k}: nonfinite reserve, expectation, or raw count")
                    sys.exit(1)
                got = res / inforce / face * 1000
                # The outputs print 10 decimals: the ratio's own rounding, per 1,000, is at most
                # 5e-11 x (1 + reserve per policy) / in force, which is large when few are in force.
                printed = 5e-11 * (1 + abs(res / inforce)) / inforce / face * 1000
                diff = max(0.0, abs(got - want) - printed)
                if VERBOSE and diff > rec_worst and diff > TOL:
                    print(f"    {rec['id']} month {k}: count {inforce:.12g}, output {res:.12g}, expected per 1000 {want:.12g}, actual per 1000 {got:.12g}")
                rec_worst = max(rec_worst, diff)
        if VERBOSE:
            print(f"  {rec['id']}: max abs difference per 1,000 {rec_worst:.2e}")
        worst = max(worst, rec_worst)
        checked += 1
    if require_pua_tail and not (checked_paid_up_pua and checked_pua_tail):
        print("FAIL: the paid-up control must check surviving additions both before and beyond the valuation table's end")
        worst = float("inf")
    return worst, checked, skipped, comparisons


lines = [(proj, line, basis, False) for proj, line, basis in us_stat_lines()]
for proj, line, basis, _ in list(lines):
    if os.path.basename(proj) == "af1c_par.yaml" and line["name"] == "us_par":
        control_proj, control = paid_up_control(proj, line)
        lines.append((control_proj, control, basis, True))
if not lines:
    print("no us_stat lines")
    sys.exit(0)
fail, total = False, 0
for proj, line, basis, require_pua_tail in lines:
    worst, checked, skipped, comparisons = check_line(proj, line, basis, require_pua_tail)
    print(f"{os.path.basename(proj)} line {line['name']}: {checked} records, {comparisons} comparisons, max abs difference per 1,000 {worst:.2e} (tolerance {TOL:g})")
    if skipped:
        print(f"FAIL not recomputed ({len(skipped)}): " + ", ".join(skipped))
        fail = True
    if not worst <= TOL:
        print(f"FAIL {line['name']}: max abs difference per 1,000 {worst:.2e} is above the tolerance {TOL:g}")
        fail = True
    total += checked
if total == 0:
    print("FAIL: the model's us_stat life lines have no record this script recomputes, so it checks nothing")
    fail = True
sys.exit(1 if fail else 0)
