"""Independent VM-20 NPR check on every shipped Term, ULSG and All Other record.

Universal life with no secondary guarantee (UC1b, All Other 3.B.6): Model 585 on the
VM-20 table at the standard valuation rate, deaths x i/delta, 3.D.2's floors
(ul_other_reserves; the fixture line testdata/us_stat/fixture_vm20_ul.yaml).
Indexed universal life with no secondary guarantee (UC2b, All Other 3.B.6): AG 36's CRVM
with updated market values on Model 585, on the same basis (iul_line, recomputed by
check/independent_iul_reserve.py's own formulas; the fixture line
testdata/us_stat/fixture_iul_reserve.yaml, its VM-20 records).

Interest-sensitive whole life (UC2a, All Other 3.B.6): Model 585 as fixed premium universal life
(check/_lib/iswl_reserve.py) on the VM-20 band's table and rate, deaths x i/delta, 3.D.2's floors
on the death benefit max(face, fund) plus the increased sum assured; at the valuation date the
policy value split into the fund and the record's increased sum assured's cash value, at each
month-end the projected fund and increased sum assured (raw_iswl_line; the VM-20 band's records of
testdata/us_stat/fixture_iswl.yaml). The engine supplies the projected policy values, fund,
increased sum assured and counts; check/independent_iswl.py checks the projection.

Expected reserves, monthly in-force, UL guarantee state, account and cash values,
reinsurance credit and minimum NPR use the shipped raw CSV, YAML and mortality/rate
tables. Engine files supply only the actual values compared. VM-20 2026 3.B.4,
3.B.5, 3.B.6, 3.C, 3.D, 3.E and 8.B; the All Other CRVM uses VM-A/VM-C.
The 2017 CSO and Moody's rate fixture are supplied inputs, not published targets.

The ten shipped records are checked at opening and all 600 projected month-ends.
Term and All Other compare deferred premium assets; ULSG has no such output.
Detailed individual decrement components are not independently compared here.
The fixture has one YRT treaty and no coinsurance. Other input
forms unsupported by these raw oracles fail rather than silently skip.

These calculations have not been vetted. Do not rely on them for valuation reporting.
Usage: python3 check/independent_vm20_npr.py ROOT [MODEL]
"""
import csv
import datetime as dt
import glob
import json
import math
import os
import subprocess
import sys

import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.plumbing import projection_scenarios  # noqa: E402
from _lib.tables import decrement_rows
from _lib.model import engine as engine_cmd, paths as model_paths, statutory_basis  # noqa: E402
from _lib import vm20_raw
from _lib import ul_death_benefit, ulsg_raw
from _lib import netpremium
from _lib import iswl_reserve
from _lib import iswl_raw

root, MODEL = model_paths()
TOL = 1e-6  # per 1,000 of face
VERBOSE = os.environ.get("CHECK_VERBOSE") == "1"
SHOCK_TABLE = os.path.join(root, "tables", "USA_Lapse", "vm20_npr_shock_lapse.csv")
MODES = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}
SHIPPED = json.load(open(os.path.join(root, "testdata", "audit2_s2", "records.json")))
SHIPPED.update({
    "uf3a_ulsg_yrt": {"projection": "fixture_uf3a_yrt.yaml", "source": "fixture_uf3a_yrt.csv", "ids": ["UF3A_YRT"]},
    "uf1d_vm20_other": {"projection": "fixture_uf1d.yaml", "source": "fixture_uf1d_vm20.csv", "ids": ["UL_DB_B_VM20"]},
    "uf1d_vm20_ulsg": {"projection": "fixture_uf1d.yaml", "source": "fixture_uf1d_vm20_sg.csv", "ids": ["UL_DB_B_ULSG"]},
})


def output_rows(path, expected_months=600):
    """An output is comparison data only; reject incomplete or repeated months."""
    rows = vm20_raw.read_csv(path)
    if len(rows) != expected_months:
        raise ValueError(f"{path}: {len(rows)} rows, expected {expected_months}")
    months = [int(row["month"]) for row in rows]
    if months != list(range(1, expected_months + 1)):
        raise ValueError(f"{path}: missing or duplicate month")
    for row in rows:
        for key in ("reserve_eom", "minimum_npr_eom", "npr_reinsurance_credit_eom",
                    "deferred_premium_asset_eom", "inforce_bom"):
            if key in row and not math.isfinite(float(row[key])):
                raise ValueError(f"{path}: nonfinite {key} in month {row['month']}")
    return rows


def delta(got, wanted, face):
    if not math.isfinite(got) or not math.isfinite(wanted):
        raise ValueError("nonfinite reserve comparison")
    return abs(got - wanted) * 1000 / face


def summary_record(out, record_id):
    records = vm20_raw.read_csv(os.path.join(out, "policy_summary.csv"))
    ids = [record["id"] for record in records]
    if len(ids) != len(set(ids)) or ids.count(record_id) != 1:
        raise ValueError(f"missing or duplicate policy summary row: {record_id}")
    return records[ids.index(record_id)]


def check_output_ids(out, raw_ids):
    summary_ids = [row["id"] for row in vm20_raw.read_csv(os.path.join(out, "policy_summary.csv"))]
    detail_ids = [os.path.basename(path)[:-len("_cashflows.csv")]
                  for path in glob.glob(os.path.join(out, "*_cashflows.csv"))
                  if os.path.basename(path) not in ("aggregate_cashflows.csv", "reinsurance_cashflows.csv")]
    for label, ids in (("policy summary", summary_ids), ("monthly detail", detail_ids)):
        if len(ids) != len(set(ids)) or set(ids) != set(raw_ids):
            missing = sorted(set(raw_ids) - set(ids))
            extra = sorted(set(ids) - set(raw_ids))
            raise ValueError(f"{out}: {label} IDs differ from raw input; missing={missing}, extra={extra}")


def read_model_points(proj, line):
    """Use the shipped CSV only after confirming its declared column layout."""
    layout = vm20_raw.load_yaml(rel(proj, line["inforce_layout"]))
    if layout["file"]["type"] != "delimited" or layout["file"]["delimiter"] != ",":
        raise ValueError(f"unsupported raw layout for {line['name']}")
    fields = layout["fields"]
    for field, mapping in fields.items():
        if mapping.get("column") != field or set(mapping) - {"column", "date_format", "separator"}:
            raise ValueError(f"unsupported raw mapping for {line['name']}.{field}")
    rows = vm20_raw.read_csv(rel(proj, line["inforce"]))
    ids = [record["id"] for record in rows]
    if len(ids) != len(set(ids)):
        raise ValueError(f"duplicate raw record ID for {line['name']}")
    shipped = SHIPPED.get(line["name"])
    if shipped:
        if (os.path.basename(proj) != shipped["projection"] or
                os.path.basename(line["inforce"]) != shipped["source"] or
                set(ids) != set(shipped["ids"])):
            missing = sorted(set(shipped["ids"]) - set(ids))
            extra = sorted(set(ids) - set(shipped["ids"]))
            raise ValueError(f"{line['name']}: shipped raw inventory differs; missing={missing}, extra={extra}")
    return rows


def rel(base, p):
    return p if os.path.isabs(p) else os.path.normpath(os.path.join(os.path.dirname(base), p))






def vm20_lines(product="term"):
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
            if line.get("product") != product or bp is None or not os.path.exists(bp):
                continue
            basis = yaml.safe_load(open(bp)) or {}
            bands = ((basis.get("products") or {}).get(product) or {}).get("bands") or []
            if any((b.get("options") or {}).get("method") == "vm20_npr" for b in bands):
                out.append((p, line, bp, basis))
    return out


def load_table(path):
    """{(sex, smoker, uw_class): (select {issue age: [q]}, ultimate {attained age: q}, period)}."""
    rows = decrement_rows(path)
    head = [h.strip() for h in rows[0]]
    keys = [h for h in head if h in ("sex", "smoker", "uw_class")]
    nk = len(keys)
    durs = [h for h in head[nk:] if h.startswith("dur")]
    blocks = {}
    for r in rows[1:]:
        k = dict(zip(keys, (x.strip() for x in r[:nk])))
        sel, ult, _ = blocks.setdefault((k.get("sex", ""), k.get("smoker", ""), k.get("uw_class", "")), ({}, {}, len(durs)))
        age = int(r[nk])
        sel[age] = [float(x) for x in r[nk + 1:nk + 1 + len(durs)]]
        ult[age + len(durs)] = float(r[nk + 1 + len(durs)])
    return blocks






def shock_rows():
    rows = list(csv.reader(l for l in open(SHOCK_TABLE) if not l.startswith("#")))
    num = lambda s: float(s) if s.strip() else None
    return [tuple(num(x) for x in r) for r in rows[1:]]


def shock_lapse(rows, before, after, inc):
    def within(x, lo, hi):
        return x > lo and (hi is None or x <= hi)
    for bl, bh, al, ah, il, ih, rate in rows:
        if within(before, bl, bh) and within(after, al, ah) and (il is None or inc >= il) and (ih is None or inc < ih):
            return rate
    return None


def lapses(g, face, n, endow_short, rows):
    """3.C.3.b's lapse rates by policy year (index 1..n) and the shock years."""
    runs = []
    for y in range(1, n + 1):
        if g[y] <= 0:
            continue
        if runs and runs[-1][1] == y - 1 and abs(g[y] - g[y - 1]) <= 1e-12 * max(1, g[y - 1]):
            runs[-1][1] = y
        else:
            runs.append([y, y])
    lap = [0.0] * (n + 1)
    shocks = []
    if not runs:
        return lap, shocks
    first = runs[0][1] - runs[0][0] + 1
    last_pay = runs[-1][1]
    for r, (a, b) in enumerate(runs):
        length = b - a + 1
        for y in range(a, b + 1):
            rate = 0.10 if first < 5 or length < 5 else 0.06
            if endow_short and r == 0 and y < b:
                rate = 0.06 if y <= first // 2 else 0.0
            if y >= last_pay:
                rate = 0.0
            if y == b and r + 1 < len(runs) and runs[r + 1][0] == y + 1:
                inc = (g[y + 1] / face) / (g[y] / face) - 1
                nxt = runs[r + 1][1] - runs[r + 1][0] + 1
                s = shock_lapse(rows, length, nxt, inc) if inc > 0 else None
                if s is not None:
                    rate = s
            lap[y] = rate
            if rate >= 0.25:
                shocks.append(y)
    return lap, shocks


def valuation(q, g, lap, shocks, face, i, n):
    """Terminal NPRs V (0..n), net premiums P (1..n) and the year's death costs (1..n), per policy."""
    v = 1 / (1 + i)
    f = i / math.log1p(i)
    p = [0.0] + [(1 - q[y]) * (1 - lap[y]) for y in range(1, n + 1)]
    cost = [0.0] + [q[y] * face * v * f for y in range(1, n + 1)]
    agp = [0.0] * (n + 1)
    for y in range(2, n + 1):
        agp[y] = 0.9 * g[y] if y <= 5 else g[y]

    def pv(xs, t):
        total, d = 0.0, 1.0
        for y in range(t + 1, n + 1):
            total += d * xs[y]
            d *= p[y] * v
        return total

    def disc(s):
        d = 1.0
        for y in range(1, s + 1):
            d *= p[y] * v
        return d

    z1 = 2.5 * face / 1000
    W = pv(agp, 0)
    P = [0.0] * (n + 1)
    if W > 0:
        k = (pv(cost, 0) + z1) / W
        P = [k * a for a in agp]
        best = None
        for s in shocks:
            bi, wi = disc(s) * pv(cost, s), disc(s) * pv(agp, s)
            if bi > 0 and (best is None or k * wi / bi > best[0]):
                best = (k * wi / bi, s, bi, wi)
        if best and best[0] > 1.35:
            _, s, bi, wi = best
            post, pre = 1.35 * bi / wi, (pv(cost, 0) + z1 - 1.35 * bi) / (W - wi)
            P = [0.0] + [(pre if y <= s else post) * agp[y] for y in range(1, n + 1)]
    V = [max(0.0, pv(cost, t) - pv(P, t)) for t in range(n)] + [0.0]
    return V, P, cost




def ulsg_reserves(rec, rows, duration, q, ia, ib, guar, spec, n, *, require_c_bind=False, binding=None):
    """VM-20 3.B.5 per policy at each row's month-end for a UL record with a specified premium
    guarantee of spec a year for n years (US1c): 3.B.5.d on the policy guarantees (the level
    premium G maturing the policy, solved by bisection; the fund f_t; VNPR = APV benefits / G
    a_x; E_t of 3.B.5.d.iii; r = min(e / f_t, 1); r (A_t - VNP a_t - E_t)) at 3.C.2.a's rate ia
    with no lapse; 3.B.5.c at 3.C.2.b's rate ib: FFSG = n spec, LSG the level premium's
    accumulation less the requirements to date plus them, ASG the premiums paid, R and the level
    lapse L of 3.C.3.c for NSP_t, min(ASG / FFSG, 1) NSP_t - E_t, with VNPR and every annuity in
    E_t at the 1% issue lapse (3.C.3.c's guidance note), whatever the funding; the greater while
    the guarantee passes and t < n; anniversary values interpolated on the month-end's account
    value and funding (the 3.B.5.d reserve, and 3.B.5.c's min(ASG / FFSG, 1) NSP), but 3.B.5.c's E
    between anniversaries, which is the next anniversary's E x (v (1 - q) (1 - L)) ^ the part of the
    year left, at 3.C.2.b's rate, the policy year's q and L (the guidance note at 3.B.5.c.ii.4);
    not below q / 12 x (face - AV) nor the cash value (3.D.2)."""
    x, face = int(rec["issue_age"]), float(rec["face"])
    nmat = len(q)
    load, fee, per1000, pct, floor_i, qg, corridor = guar
    increasing = rec["db_option"] == "B"

    def death(fund, t):
        factor = corridor(x+t) if corridor else 1.0
        if increasing:
            return ul_death_benefit.increasing_benefit(face, fund, factor)
        return max(face, fund, factor * fund)

    def roll(a0, prem, t):
        a = a0 + prem * (1 - load(t)) - 12 * (fee + per1000(t) * face / 1000)
        a -= pct * max(a, 0)
        factor = corridor(x+t) if corridor else 1.0
        if increasing:
            return ul_death_benefit.increasing_fund(a, a0, qg[t], floor_i, face, factor)
        db = max(face, factor*a0) if factor > 1.0 else face
        if qg[t] >= 1 or a * (1 + floor_i) >= db:
            return a * (1 + floor_i)
        return (a - qg[t] * (db / (1 + floor_i) - a) / (1 - qg[t])) * (1 + floor_i)

    def fund(G):
        f = [0.0]
        for t in range(nmat):
            f.append(roll(f[-1], G, t))
        return f
    lo, hi = 0.0, face
    while fund(hi)[nmat] < face:
        hi *= 2
    for _ in range(200):
        mid = (lo + hi) / 2
        lo, hi = (mid, hi) if fund(mid)[nmat] < face else (lo, mid)
    G = (lo + hi) / 2
    f = fund(G)
    va, vb = 1 / (1 + ia), 1 / (1 + ib)
    ida, idb = ia / math.log(1 + ia), ib / math.log(1 + ib)

    def ann(t, end, L, v):
        s_, p = 0.0, 1.0
        for k in range(t, end):
            s_ += p
            p *= (1 - q[k]) * (1 - L) * v
        return s_

    def benefits(t, s0):
        pv, p, d, s_ = 0.0, 1.0, 1.0, s0
        for k in range(t, nmat):
            s_ = roll(s_, G, k)
            d *= va
            pv += p * q[k] * d * death(s_, k) * ida
            p *= 1 - q[k]
        return pv + p * d * s_

    def nsp(t, L, av=0., face_only=False):
        s_, p = 0.0, 1.0
        for k in range(t, n):
            benefit = face
            if increasing and not face_only:
                av = max(0., roll(av, spec, k))
                benefit = death(av, k)
            s_ += p * q[k] * vb * benefit
            p *= (1 - q[k]) * (1 - L) * vb
        return s_ * idb

    def E(t, v, vnpr, x1z1, y, a):
        if t >= v:
            return 0.0
        c = sum(1 / a(w) for w in range(1, min(t - 1, 4) + 1)) if t >= 2 else 0.0
        return vnpr * a(t) * (x1z1 / a(0) + y * c)
    vnp_d = benefits(0, 0.0) / ann(0, nmat, 0, va)
    vnc = nsp(0, 0.01) / (spec * ann(0, n, 0.01, vb))

    def d_at(t, av):
        if t >= nmat:
            return 0.0, 1.0
        r = min(1.0, max(av, 0) / f[t]) if f[t] > 0 else 1.0
        e = E(t, nmat, vnp_d / G, G + 2.5 * face / 1000, 0.1 * G, lambda w: ann(w, nmat, 0, va))
        return max(0.0, r * (benefits(t, max(av, f[t])) - vnp_d * ann(t, nmat, 0, va) - e)), r

    def e_c(t):
        return E(t, n, vnc, spec + 2.5 * face / 1000, 0.1 * spec, lambda w: ann(w, n, 0.01, vb))
    dur0 = duration
    out, passing, c_binds = [], True, False
    for j, r in enumerate(rows):
        k = dur0 + j + 1
        passing = passing and float(r.get("sg_spec_pass") or 0) == 1
        n_eom = (float(r["inforce_bom"]) - float(r["deaths"]) - float(r["lapses"])
                 - float(r["maturity_count"]) - float(r["expiries"]))
        if n_eom <= 0:
            if binding is not None:
                binding.append(False)
            out.append(None)
            continue
        inforce = n_eom
        av = float(r["account_value_eom"]) / inforce
        t0, fr = k // 12, (k % 12) / 12
        npr = d_at(t0, av)[0] if fr == 0 else (1 - fr) * d_at(t0, av)[0] + fr * d_at(t0 + 1, av)[0]
        with_guarantee = False
        if passing and k < 12 * n:
            gmf = f[t0] if fr == 0 else (1 - fr) * f[t0] + fr * f[t0 + 1]
            rr = min(1.0, max(av, 0) / gmf) if gmf > 0 else 1.0
            due = spec * k / 12
            asg = due + float(r["sg_spec_premiums_paid"]) - float(r["sg_spec_minimum_due"])
            ffsg, lsg = spec * n, spec * (-(-k // 12))
            R = min(1.0, max(0.0, (ffsg - asg) / (ffsg - lsg))) if ffsg > lsg else (1.0 if asg < ffsg else 0.0)
            L = R * 0.01 + (1 - R) * 0.005 * rr
            rho = min(1.0, max(0.0, asg) / ffsg)
            nsp_k = nsp(t0, L, av) if fr == 0 else (1 - fr) * nsp(t0, L, av) + fr * nsp(t0 + 1, L, av)
            e_k = e_c(t0) if fr == 0 else e_c(t0 + 1) * (vb * (1 - q[t0]) * (1 - L)) ** (1 - fr)
            reserve_c = rho * nsp_k - e_k
            with_guarantee = reserve_c > npr
            if require_c_bind:
                floor = max(q[t0] / 12 * max(death(av, t0) - av, 0), float(r["cash_value_per_policy_eom"]))
                face_nsp = (1 - fr) * nsp(t0, L, face_only=True) + fr * nsp(t0 + 1, L, face_only=True)
                c_binds = c_binds or (reserve_c > max(npr, floor) and nsp_k - face_nsp > 1e-6)
            npr = max(npr, reserve_c)
        if t0 < nmat:
            benefit = death(av, t0) if increasing else face
            npr = max(npr, q[t0] / 12 * max(benefit - av, 0))
        if binding is not None:
            binding.append(with_guarantee)
        out.append(max(npr, float(r["cash_value_per_policy_eom"])))
    if require_c_bind and not c_binds:
        raise ValueError(f"{rec['id']}: 3.B.5.c never binds with an option B increment")
    return out




def ul_other_reserves(rec, rows, duration, q, i, guar, cap_q):
    """VM-20 3.B.6 per policy at each row's month-end for a UL record with no secondary guarantee
    (UC1b, All Other): Model 585 as the legacy method computes it, on the VM-20 table q and the
    standard valuation law's rate i, every death benefit x i/delta (3.C.4): the guaranteed
    maturity premium G solved by bisection on the policy guarantees, its fund f_t, PVFB_0 and the
    annuity a_0; the CRVM allowance: the full preliminary term renewal net premium capped at the
    19-pay whole life premium at age x + 1 (cap_q, to the table's end) x the face, less year 1's
    death cost, not below 0; VNP = (PVFB_0 + allowance) / a_0; at anniversary t on policy value pv,
    r = min(pv / f_t, 1), A_t from max(pv, f_t) with G paid, reserve r (A_t - PVFB_0 a_t / a_0) -
    r allowance a_t / a_0, not below Model 585 5B's r (A_t - G a_t) when G < VNP, nor 0; the
    anniversaries interpolated on the month-end's account value; not below q / 12 x (face - AV)
    nor the cash value (3.D.2). No deficiency reserve."""
    face = float(rec["face"])
    nmat = len(q)
    load, fee, per1000, pct, floor_i, qg, corridor = guar
    increasing = rec["db_option"] == "B"
    x = int(rec["issue_age"])

    def death(fund, t):
        factor = corridor(x+t) if corridor else 1.0
        if increasing:
            return ul_death_benefit.increasing_benefit(face, fund, factor)
        return max(face, fund, factor * fund)

    def roll(a0, prem, t):
        a = a0 + prem * (1 - load(t)) - 12 * (fee + per1000(t) * face / 1000)
        a -= pct * max(a, 0)
        factor = corridor(x+t) if corridor else 1.0
        if increasing:
            return ul_death_benefit.increasing_fund(a, a0, qg[t], floor_i, face, factor)
        db = max(face, factor*a0) if factor > 1 else face
        if qg[t] >= 1 or a * (1 + floor_i) >= db:
            return a * (1 + floor_i)
        return (a - qg[t] * (db / (1 + floor_i) - a) / (1 - qg[t])) * (1 + floor_i)

    def fund(G):
        f = [0.0]
        for t in range(nmat):
            f.append(roll(f[-1], G, t))
        return f
    lo, hi = 0.0, face
    while fund(hi)[nmat] < face:
        hi *= 2
    for _ in range(200):
        mid = (lo + hi) / 2
        lo, hi = (mid, hi) if fund(mid)[nmat] < face else (lo, mid)
    G = (lo + hi) / 2
    f = fund(G)
    v, idf = 1 / (1 + i), i / math.log(1 + i)

    def ann(t):
        s_, p = 0.0, 1.0
        for k in range(t, nmat):
            s_ += p
            p *= (1 - q[k]) * v
        return s_

    def benefits(t, s0):
        pv, p, d, s_ = 0.0, 1.0, 1.0, s0
        for k in range(t, nmat):
            s_ = roll(s_, G, k)
            d *= v
            pv += p * q[k] * d * death(s_, k) * idf
            p *= 1 - q[k]
        return pv + p * d * s_
    pvfb0, a0 = benefits(0, 0.0), ann(0)
    b1 = death(f[1], 0) * v * q[0] * idf
    a19 = sum(math.prod(1 - x for x in cap_q[:k]) * v ** k for k in range(min(19, len(cap_q))))
    A19 = sum(math.prod(1 - x for x in cap_q[:k]) * cap_q[k] * v ** (k + 1) * idf
              for k in range(len(cap_q)))
    allowance = max(min((pvfb0 - b1) / (a0 - 1), face * A19 / a19) - b1, 0.0) if nmat >= 2 else 0.0
    vnp = (pvfb0 + allowance) / a0

    def anniversary(t, pv):
        if t >= nmat:
            return 0.0
        r = min(1.0, max(pv, 0) / f[t]) if f[t] > 0 else 1.0
        A, at = benefits(t, max(pv, f[t])), ann(t)
        res = r * (A - pvfb0 * at / a0) - r * allowance * at / a0
        if G < vnp:
            res = max(res, r * (A - G * at))
        return max(res, 0.0)
    out = []
    for j, r in enumerate(rows):
        k = duration + j + 1
        n_eom = (float(r["inforce_bom"]) - float(r["deaths"]) - float(r["lapses"])
                 - float(r["maturity_count"]) - float(r["expiries"]))
        if n_eom <= 0:
            out.append(None)
            continue
        av = float(r["account_value_eom"]) / n_eom
        t0, fr = k // 12, (k % 12) / 12
        npr = anniversary(t0, av) if fr == 0 else (1 - fr) * anniversary(t0, av) + fr * anniversary(t0 + 1, av)
        if t0 < nmat:
            benefit = death(av, t0) if increasing else face
            npr = max(npr, q[t0] / 12 * max(benefit - av, 0))
        out.append(max(npr, float(r["cash_value_per_policy_eom"])))
    return out


def run_output(proj, line):
    external = os.environ.get("AUDIT2_OUTPUT_ROOT")
    if external:
        return os.path.join(external, line["name"])
    tmp = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj,
                             "-lines", line["name"], "-out", tmp, "-detail", "all",
                             "-seriatim", "-nonforfeiture", "none", "-financials", "none"])
    run = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if run.returncode:
        raise RuntimeError(f"engine run failed for {line['name']}: {run.stderr[-1000:]}")
    return os.path.join(tmp, line["name"])


def term_paid_to_share(elapsed, mode_count, paying):
    """VM-20 3.D.1(a): balance to the next installment within the policy year."""
    year = max(1, (elapsed + 11) // 12)
    m = elapsed - 12 * (year - 1)
    step = 12 // mode_count
    if not paying:
        return (12 - m) / 12
    if not m:
        return step / 12
    return ((-m) % step) / 12


def check_line(proj, line, basis_path, basis):
    """Term NPR: every raw record, every 2026-2076 monthly result."""
    out = run_output(proj, line)
    raw = read_model_points(proj, line)
    check_output_ids(out, [record["id"] for record in raw])
    assumption_path = rel(proj, line["assumptions"])
    assumptions = vm20_raw.load_yaml(assumption_path)
    table_path = os.path.normpath(os.path.join(MODEL, assumptions["mortality"]["table"]))
    bands = basis["products"]["term"]["bands"]
    shock = shock_rows()
    treaty = vm20_raw.load_yaml(rel(proj, line["reinsurance"]))["treaties"]
    if len(treaty) != 1 or treaty[0]["form"] != "yrt" or treaty[0]["nar_basis"] != "death_benefit":
        raise ValueError("unsupported raw reinsurance treaty")
    retention = float(treaty[0]["excess_of_retention"])
    worst, comparisons = 0., 0
    for rec in raw:
        issue = dt.date.fromisoformat(rec["issue_date"])
        band = next(b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"])))
        opts = band["options"]
        if opts["method"] != "vm20_npr" or opts.get("timing", "mean") != "mean":
            raise ValueError(f"unsupported term band for {rec['id']}")
        face, x = float(rec["face"]), int(rec["issue_age"])
        table = vm20_raw.mortality_table(rel(basis_path, band["mortality"]))
        block = table[(rec["sex"], {"nonsmoker": "NS", "smoker": "SM"}[rec["smoker"]], rec["uw_class"])]
        level = int(rec["coverage_years"] or 0) or int(rec["coverage_to_age"]) - x
        plt_to = int(rec.get("plt_to_age") or 0)
        n = min(max(block[1]) + 1 - x, plt_to - x if plt_to else level)
        i = vm20_raw.valuation_rate(band["valuation_rate"], basis["rate_tables"], basis_path,
                                     issue.year, n)
        per_year = MODES[rec["premium_mode"]]
        gross = [0.] * (n + 1)
        guaranteed = assumptions["post_level_term"]["guaranteed_art_premium_per_1000"]
        for y in range(1, n + 1):
            if y <= min(int(rec["pay_years"]), level):
                gross[y] = float(rec["modal_premium"]) * per_year
            elif plt_to:
                gross[y] = (guaranteed["rates"][x+y-1-int(guaranteed["start_age"])] * face / 1000
                            + float(assumptions["post_level_term"]["guaranteed_art_policy_fee_annual"]))
        q = [0.] + [vm20_raw.q_at(block, x, y) for y in range(1, n + 1)]
        lapse, shocks = lapses(gross, face, n, False, shock)
        V, P, cost = valuation(q, gross, lapse, shocks, face, i, n)
        final_month = (plt_to - x if plt_to else level) * 12
        duration, lives = vm20_raw.traditional_counts(rec, assumptions, table_path, 600,
                                                       dt.date.fromisoformat(str(vm20_raw.load_yaml(proj)["valuation_date"])),
                                                       final_month)
        opening_year = max(1, (duration + 11) // 12)
        opening_pp = max((V[opening_year-1] + P[opening_year] + V[opening_year])/2,
                         term_paid_to_share(duration, per_year, gross[opening_year] > 0) * cost[opening_year], 0.)
        opening = float(summary_record(out, rec["id"])["opening_reserve"])
        worst = max(worst, delta(opening, opening_pp * float(rec["policy_count"]), face))
        comparisons += 1
        actual = output_rows(os.path.join(out, rec["id"] + "_cashflows.csv"))
        for t, row in enumerate(actual):
            k = duration + t + 1
            before, after = lives[t]
            err = delta(float(row["inforce_bom"]), before, face)
            if VERBOSE and err > worst:
                print(f"  {rec['id']} month {t+1} count got {row['inforce_bom']} want {before}: {err:.3e}")
            worst = max(worst, err)
            comparisons += 1
            want = asset = credit = 0.
            if k < 12 * n and after > 0:
                y = max(1, (k + 11) // 12)
                due = [12 * (y-1) + m * 12 // per_year for m in range(per_year)] if gross[y] > 0 else []
                rep = (V[y-1] + P[y] + V[y]) / 2
                want = max(rep, term_paid_to_share(k, per_year, gross[y] > 0) * cost[y], 0.) * after
                asset = ((len(due) - sum(d < k for d in due)) / len(due) * P[y] * after
                         if due else 0.)
                credit = max(face - retention, 0.) * (.5 * cost[y] / face) * after
            for field, expected in (("reserve_eom", want), ("deferred_premium_asset_eom", asset),
                                    ("npr_reinsurance_credit_eom", credit),
                                    ("minimum_npr_eom", want-credit)):
                err = delta(float(row[field]), expected, face)
                if VERBOSE and err > worst:
                    print(f"  {rec['id']} month {t+1} {field} got {row[field]} want {expected:.10f}: {err:.3e}")
                worst = max(worst, err)
                comparisons += 1
        if VERBOSE:
            print(f"  {rec['id']}: rate {i:.4f}, shock years {shocks}, comparisons {comparisons}, worst {worst:.3e}")
    return worst, len(raw), [], comparisons


def raw_ul_line(proj, line, basis_path, basis):
    """A universal life line: ULSG (3.B.5) with a secondary guarantee, All Other (3.B.6) without."""
    ulsg_raw.configure(root, MODEL)
    if ulsg_raw.vm20_ulsg_basis(rel(proj, line["assumptions"]), projection_scenarios(proj))["tiers"]:
        return raw_ulsg_line(proj, line, basis_path, basis)
    return raw_ulsg_line(proj, line, basis_path, basis, all_other=True)


def raw_ulsg_line(proj, line, basis_path, basis, all_other=False):
    out = run_output(proj, line)
    raw_records = read_model_points(proj, line)
    check_output_ids(out, [record["id"] for record in raw_records])
    ulsg_raw.configure(root, MODEL)
    projection_basis = ulsg_raw.vm20_ulsg_basis(rel(proj, line["assumptions"]), projection_scenarios(proj))
    assumptions = vm20_raw.load_yaml(rel(proj, line["assumptions"]))
    ul = assumptions["universal_life"]
    charges = ul["charges"]["guaranteed"]
    sgs = [] if all_other else ul["secondary_guarantees"]
    if not all_other and (len(sgs) != 1 or sgs[0]["kind"] != "specified_premium"):
        raise ValueError("unsupported ULSG guarantee")
    def source_path(key):
        path = rel(proj, line["assumptions"])
        while path:
            doc = yaml.safe_load(open(path)) or {}
            value = ((doc.get("universal_life") or {}).get("coi") or {}).get(key)
            if value:
                return rel(path, value)
            path = rel(path, doc["extends"]) if "extends" in doc else None
        raise ValueError(f"missing raw COI source {key}")
    retention = None
    if line["name"] == "uf3a_ulsg_yrt":
        treaties = vm20_raw.load_yaml(rel(proj, line["reinsurance"]))["treaties"]
        if len(treaties) != 1 or treaties[0]["form"] != "yrt" or treaties[0]["nar_basis"] != "death_benefit":
            raise ValueError("unsupported UF3a treaty")
        retention = float(treaties[0]["excess_of_retention"])
    bands = basis["products"]["ul"]["bands"]
    worst, comparisons = 0., 0
    for rec in raw_records:
        issue = dt.date.fromisoformat(rec["issue_date"])
        band = next(b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"])))
        if band["options"]["method"] != "vm20_npr":
            raise ValueError(f"unsupported ULSG band for {rec['id']}")
        x, face = int(rec["issue_age"]), float(rec["face"])
        mort = vm20_raw.mortality_table(rel(basis_path, band["mortality"]))
        block = mort[(rec["sex"], {"nonsmoker": "NS", "smoker": "SM"}[rec["smoker"]], "")]
        gtable = load_table(source_path("guaranteed_table"))
        gblock = next(iter(gtable.values()))
        ctable = load_table(source_path("table"))
        nmat = min(max(next(iter(ctable.values()))[1]), max(block[1])) + 1 - x
        q = [vm20_raw.q_at(block, x, y) for y in range(1, nmat + 1)]
        qg = [min(max(vm20_raw.q_at(gblock, x, y) / 1000, 0), 1)
              for y in range(1, nmat + 1)]
        years = int(sgs[0]["to_age"]) - x if sgs else 0
        duration_band = max(block[1]) + 1 - x
        ia = vm20_raw.valuation_rate(band["valuation_rate"], basis["rate_tables"], basis_path,
                                     issue.year, duration_band, calendar=True)
        ib = vm20_raw.valuation_rate(band["valuation_rate"], basis["rate_tables"], basis_path,
                                     issue.year, duration_band)
        def vector(value):
            seq = value if isinstance(value, list) else [value]
            return lambda t: seq[min(t, len(seq) - 1)]
        corridor_kind = ul.get("corridor", "none")
        if corridor_kind not in ("gpt", "none"):
            raise ValueError("unsupported raw ULSG corridor source")
        guarantee = (vector(charges["premium_load_by_policy_year"]),
                     float(charges["policy_fee_monthly"]),
                     vector(charges["per_1000_face_monthly_by_policy_year"]),
                     float(charges["pct_of_av_annual"]),
                     float(ul["crediting"]["floor"]), qg,
                     ulsg_raw.gpt if corridor_kind == "gpt" else None)
        duration, raw_rows, _, _, _ = ulsg_raw.project(projection_basis, rec)
        opening_state = raw_rows[0]["_opening_state"]
        sc_rates = ulsg_raw.SC[x]
        sc = sc_rates[min(duration//12, len(sc_rates)-1)] * face/1000
        opening_cv = max(opening_state["account_value"] - sc, 0.)
        opening_row = {"inforce_bom": opening_state["inforce"], "deaths": 0.,
                       "lapses": 0., "maturity_count": 0., "expiries": 0.,
                       "account_value_eom": opening_state["account_value"] * opening_state["inforce"],
                       "cash_value_per_policy_eom": opening_cv}
        binding = [] if retention is not None else None
        if all_other:
            # 3.B.6: the standard valuation law's rate, the life_svl reading of the band's series
            # (3.C.2.a's), and the 19-pay cap's table reissued at age x + 1 to its end.
            cap_q = [vm20_raw.q_at(block, x + 1, y) for y in range(1, max(block[1]) - x + 1)]
            reserves = lambda rows, dur: ul_other_reserves(rec, rows, dur, q, ia, guarantee, cap_q)
        else:
            opening_row.update({"sg_spec_pass": float(opening_state["passes"]["spec"]),
                                "sg_spec_premiums_paid": opening_state["premiums_paid"]["spec"],
                                "sg_spec_minimum_due": opening_state["minimum_due"]["spec"]})
            reserves = lambda rows, dur: ulsg_reserves(rec, rows, dur, q, ia, ib, guarantee,
                                                       float(sgs[0]["specified_premium_annual"]),
                                                       min(years, nmat),
                                                       require_c_bind=len(rows) > 1 and rec["id"] == "UL_DB_B_ULSG",
                                                       binding=binding)
        opening_pp = reserves([opening_row], duration-1)[0]
        opening = float(summary_record(out, rec["id"])["opening_reserve"])
        worst = max(worst, delta(opening, (opening_pp or 0.) * opening_state["inforce"], face))
        comparisons += 1
        if binding is not None:
            binding.clear()  # only the monthly points below
        want = reserves(raw_rows, duration)
        actual = output_rows(os.path.join(out, rec["id"] + "_cashflows.csv"))
        if all_other and "All Other (Model 585" not in summary_record(out, rec["id"])["reserve_method"]:
            raise ValueError(f"{rec['id']}: reserve_method is not the All Other route")
        if VERBOSE and rec["id"] == "USG_MIN_F50":
            old_style = ulsg_reserves(rec, actual, duration, q, ia, ib, guarantee,
                                      float(sgs[0]["specified_premium_annual"]), min(years, nmat))
            print("  raw/output per-policy reserve 418:", want[417], old_style[417])
        credit_legs = set()
        for t, row in enumerate(actual):
            raw_row = raw_rows[t]
            n_eom = (raw_row["inforce_bom"] - raw_row["deaths"] - raw_row["lapses"]
                     - raw_row["maturity_count"] - raw_row["expiries"])
            reserve = (want[t] or 0.) * n_eom
            credit = 0.
            year, elapsed = divmod(duration + t + 1, 12)
            if binding is not None and n_eom > 0 and year < nmat:
                # The ceded amount at risk at the month's end (VM-20 8.B):
                # the next month's opening death benefit, on the month-end
                # account value per survivor and the next month's attained
                # age; the projection's last month keeps its own month's.
                if t + 1 < len(actual):
                    end_av = raw_row["account_value_eom"] / n_eom
                    benefit = max(face, end_av * ulsg_raw.gpt(x + (duration + t + 1) // 12))
                else:
                    start_av = opening_state["account_value"] if t == 0 else (
                        raw_rows[t-1]["account_value_eom"] / raw_row["inforce_bom"])
                    benefit = max(face, start_av * ulsg_raw.gpt(x + (duration + t) // 12))
                ceded_nar = max(benefit - retention, 0.)
                # Deaths paid immediately on the NPR's basis (3.C.4): × i/δ.
                immediate = ib / math.log(1 + ib) if ib else 1.
                credit = ceded_nar * n_eom * q[year] / (1 + ib) * immediate * (1 - elapsed / 12)
                if credit > 0 and elapsed == 0:
                    credit_legs.add(binding[t])
            fields = [("inforce_bom", raw_row["inforce_bom"]),
                      ("account_value_eom", raw_row["account_value_eom"]),
                      ("cash_value_per_policy_eom", raw_row["cash_value_per_policy_eom"]),
                      ("reserve_eom", reserve),
                      ("npr_reinsurance_credit_eom", credit),
                      ("minimum_npr_eom", reserve-credit)]
            if not all_other:
                fields += [("sg_spec_pass", raw_row["sg_spec_pass"]),
                           ("sg_spec_premiums_paid", raw_row["sg_spec_premiums_paid"]),
                           ("sg_spec_minimum_due", raw_row["sg_spec_minimum_due"])]
            for field, expected in fields:
                err = delta(float(row[field]), float(expected), face)
                if VERBOSE and err > worst:
                    print(f"  {rec['id']} month {t+1} {field} got {row[field]} want {expected}: {err:.3e}")
                worst = max(worst, err)
                comparisons += 1
        if binding is not None and credit_legs != {False, True}:
            raise ValueError(f"{rec['id']}: expected positive anniversary credit while each 3.B.5 leg binds")
        if VERBOSE:
            print(f"  {rec['id']}: rates {ia:.4f}/{ib:.4f}, worst {worst:.3e}")
    return worst, len(raw_records), [], comparisons


def raw_other_line(proj, line, basis_path, basis):
    """All Other NPR: independent annual CRVM and raw monthly policy counts."""
    product = line["product"]
    out = run_output(proj, line)
    raw_records = read_model_points(proj, line)
    check_output_ids(out, [record["id"] for record in raw_records])
    assumption_path = rel(proj, line["assumptions"])
    assumptions = vm20_raw.load_yaml(assumption_path)
    mortality_path = os.path.normpath(os.path.join(MODEL, assumptions["mortality"]["table"]))
    bands = basis["products"][product]["bands"]
    worst, comparisons = 0., 0
    for rec in raw_records:
        issue = dt.date.fromisoformat(rec["issue_date"])
        band = next(b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"])))
        if band["options"]["method"] != "vm20_npr":
            raise ValueError(f"unsupported All Other band for {rec['id']}")
        x, face = int(rec["issue_age"]), float(rec["face"])
        block = vm20_raw.mortality_table(rel(basis_path, band["mortality"]))[
            (rec["sex"], {"nonsmoker": "NS", "smoker": "SM"}[rec["smoker"]], rec["uw_class"])]
        maturity_years = int(rec["coverage_years"] or 0) or (
            int(rec["coverage_to_age"]) - x if rec["coverage_to_age"] else 0)
        n = min(max(block[1]) + 1 - x, maturity_years) if maturity_years else max(block[1]) + 1 - x
        interest = vm20_raw.valuation_rate(band["valuation_rate"], basis["rate_tables"],
                                            basis_path, issue.year, n)
        death_factor = interest / math.log1p(interest)
        q = [vm20_raw.q_at(block, x, y) for y in range(1, n+1)]
        cap_q = [vm20_raw.q_at(block, x+1, y) for y in range(1, max(block[1]) - x + 1)]
        death = [face] * n
        gross = [float(rec["modal_premium"]) * MODES[rec["premium_mode"]]
                 if y < int(rec["pay_years"]) else 0. for y in range(n)]
        maturity = face if product == "endowment" else 0.
        terminal, net = netpremium.crvm_annual(q, death, gross, interest, cap_q,
                                                 maturity_benefit=maturity,
                                                 death_factor=death_factor)
        cash_table = assumptions.get("cash_values")
        if cash_table:
            cash_rule = next(r["value"] for r in cash_table
                             if "plan" not in r or rec["plan_code"] in (
                                 r["plan"] if isinstance(r["plan"], list) else [r["plan"]]))
            cash_pct = cash_rule["pct_of_face"]["by_policy_year"]
            def cash_value(k):
                if k >= 12*n:
                    return 0.
                y, part = divmod(k, 12)
                prior = cash_pct[min(y-1, len(cash_pct)-1)] if y else 0.
                later = cash_pct[min(y, len(cash_pct)-1)]
                return face * (prior + (later-prior) * part/12)
        else:
            cash_value = lambda k: 0.
        duration, lives = vm20_raw.traditional_counts(rec, assumptions, mortality_path, 600,
                                                       dt.date.fromisoformat(str(vm20_raw.load_yaml(proj)["valuation_date"])),
                                                       12 * n)
        opening_year = max(1, (duration + 11)//12)
        opening_cost = q[opening_year-1] * face / (1+interest) * death_factor
        opening_pp = max((terminal[opening_year-1] + net[opening_year-1] + terminal[opening_year])/2,
                         .5*opening_cost, cash_value(duration), 0.)
        opening = float(summary_record(out, rec["id"])["opening_reserve"])
        worst = max(worst, delta(opening, opening_pp * float(rec["policy_count"]), face))
        comparisons += 1
        actual = output_rows(os.path.join(out, rec["id"] + "_cashflows.csv"))
        for t, row in enumerate(actual):
            k = duration + t + 1
            before, after = lives[t]
            expected = {"inforce_bom": before, "reserve_eom": 0.,
                        "deferred_premium_asset_eom": 0.,
                        "npr_reinsurance_credit_eom": 0., "minimum_npr_eom": 0.,
                        "cash_value_per_policy_eom": cash_value(k) if before > 0 else 0.}
            if k < 12*n and after > 0:
                y = max(1, (k + 11)//12)
                cost = q[y-1] * face * (1/(1+interest)) * death_factor
                reserve_pp = max((terminal[y-1] + net[y-1] + terminal[y])/2,
                                 .5*cost, cash_value(k), 0.)
                expected["reserve_eom"] = reserve_pp * after
                expected["minimum_npr_eom"] = expected["reserve_eom"]
            for field, value in expected.items():
                err = delta(float(row[field]), value, face)
                if VERBOSE and err > worst:
                    print(f"  {rec['id']} month {t+1} {field} got {row[field]} want {value}: {err:.3e}")
                worst = max(worst, err)
                comparisons += 1
        if VERBOSE:
            print(f"  {rec['id']}: rate {interest:.4f}, comparisons {comparisons}, worst {worst:.3e}")
    return worst, len(raw_records), [], comparisons


def raw_iswl_line(proj, line, basis_path, basis):
    """Interest-sensitive whole life on a vm20_npr band (All Other, 3.B.6): every record on it,
    at the valuation date and every month-end; records on a legacy band are
    check/independent_iswl_reserve.py's."""
    out = run_output(proj, line)
    assumptions_path = rel(proj, line["assumptions"])
    contract = iswl_raw.basis(assumptions_path, os.path.dirname(assumptions_path), projection_scenarios(proj))
    block = iswl_raw.load(assumptions_path)["interest_sensitive_whole_life"]
    coi = iswl_reserve.select_table(rel(assumptions_path, block["coi"]["table"]))
    cv_rates = iswl_reserve.age_rates(rel(assumptions_path, (block.get("pua_cash_value_rate") or block["pua_purchase_rate"])["table"]))
    bands = basis["products"]["iswl"]["bands"]
    worst, comparisons, records = 0., 0, 0
    for rec in vm20_raw.read_csv(rel(proj, line["inforce"])):
        issue = dt.date.fromisoformat(rec["issue_date"])
        band = next(b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue <= dt.date.fromisoformat(str(b["issued_to"])))
        if band["options"]["method"] != "vm20_npr":
            continue
        x, face = int(rec["issue_age"]), float(rec["face"])
        mort = vm20_raw.mortality_table(rel(basis_path, band["mortality"]))[(rec["sex"], "", "")]
        n = max(mort[1]) + 1 - x
        i = vm20_raw.valuation_rate(band["valuation_rate"], basis.get("rate_tables") or {}, basis_path, issue.year, n)
        c = i / math.log1p(i)
        pol = iswl_reserve.policy_for(rec, mort, vm20_raw.q_at, i, c, contract, coi)
        inc0 = float(rec["increased_face"] or 0)
        last = max(cv_rates)
        cv = lambda t: cv_rates.get(min(x + t, last), cv_rates[last])

        def floored(r, k, fund, inc, pv, csv_pp):
            """3.D.2: the mortality floor on the death benefit max(face, fund) + inc less the
            policy value pv, and the cash surrender value."""
            t0 = k // 12
            if t0 < pol.n:
                r = max(r, pol.q[t0] / 12 * max(max(face, fund) + inc - pv, 0))
            return max(r, csv_pp)

        def npr(k, pv, csv_pp):
            """At the valuation date: the policy value pv split at the record's increased sum
            assured, the fund the rest."""
            t0, fr = k // 12, (k % 12) / 12
            at = lambda t: pol.anniversary(t, pv - inc0 * cv(t), inc0)
            r = at(t0) if fr == 0 else (1 - fr) * at(t0) + fr * at(t0 + 1)
            return floored(r, k, pv - inc0 * cv(t0), inc0, pv, csv_pp)

        def npr_split(k, fund, inc, pv, csv_pp):
            """At a projected month-end: the projected fund and increased sum assured."""
            return floored(pol.month_end(k, fund, inc), k, fund, inc, pv, csv_pp)
        s = summary_record(out, rec["id"])
        if "All Other (Model 585 fixed premium" not in s["reserve_method"] or "unvetted" not in s["reserve_method"]:
            raise ValueError(f"{rec['id']}: reserve_method is not the All Other route: {s['reserve_method']}")
        dur, count = int(s["duration_months_at_start"]), float(rec["policy_count"])
        pv0 = float(s["account_value_per_policy"])
        want = count * npr(dur, pv0, float(s["opening_cash_value_total"]) / count)
        worst = max(worst, delta(float(s["opening_reserve"]), want, face))
        comparisons += 1
        for t, row in enumerate(output_rows(os.path.join(out, rec["id"] + "_cashflows.csv"))):
            lives = float(row["inforce_bom"])
            stay = lives - float(row["deaths"]) - float(row["lapses"])
            want = 0.
            if stay > 0:
                fund = float(row["fund_eom"]) / stay
                inc = float(row["increased_face_bom"]) / lives + float(row["pua_purchased"]) / stay
                want = stay * npr_split(dur + t + 1, fund, inc, float(row["account_value_eom"]) / stay,
                                        float(row["cash_value_per_policy_eom"]))
            for field in ("reserve_eom", "minimum_npr_eom"):
                err = delta(float(row[field]), want, face)
                if VERBOSE and err > worst:
                    print(f"  {rec['id']} month {t+1} {field} got {row[field]} want {want}: {err:.3e}")
                worst = max(worst, err)
                comparisons += 1
        records += 1
        if VERBOSE:
            print(f"  {rec['id']}: rate {i:.4f}, pay {pol.m}, worst {worst:.3e}")
    return worst, records, [], comparisons


def iul_line(proj, line, basis_path, basis):
    """An indexed universal life line's VM-20 records (UC2b), recomputed by
    independent_iul_reserve.py."""
    import independent_iul_reserve
    worst, _, checked, comparisons = independent_iul_reserve.recompute(proj, line, vm20_only=True)
    return worst, checked, [], comparisons


def main():
    lines = ([(check_line, *line) for line in vm20_lines()]
             + [(raw_iswl_line, *line) for line in vm20_lines("iswl")]
             + [(iul_line, *line) for line in vm20_lines("iul")]
             + [(raw_ul_line, *line) for line in vm20_lines("ul")]
             + [(raw_other_line, *line) for product in ("whole_life", "endowment")
                for line in vm20_lines(product)])
    import independent_iul_reserve
    if os.path.exists(independent_iul_reserve.PROJECTION):
        sg_projection, sg_line = independent_iul_reserve.guarantee_fixture()
        lines.append((iul_line, sg_projection, sg_line, None, None))
    if any(os.path.exists(os.path.join(MODEL, "us_stat", item["projection"]))
           for item in SHIPPED.values()):
        observed = [line["name"] for _, _, line, _, _ in lines]
        if len(observed) != len(set(observed)) or not set(SHIPPED).issubset(observed):
            missing = sorted(set(SHIPPED) - set(observed))
            raise ValueError(f"shipped VM-20 line inventory differs; missing={missing}")
    if not lines:
        print("no vm20_npr lines")
        return 0
    fail, total = False, 0
    for check, proj, line, bp, basis in lines:
        worst, checked, skipped, comparisons = check(proj, line, bp, basis)
        print(f"{os.path.basename(proj)} line {line['name']}: {checked} records, "
              f"{comparisons} comparisons, worst {worst:.2e} per 1,000")
        if skipped:
            print("FAIL uncomputed records: " + ", ".join(skipped))
            fail = True
        if not worst <= TOL:
            print(f"FAIL {line['name']}: difference {worst:.2e} above {TOL:g} per 1,000")
            fail = True
        total += checked
    if total == 0:
        print("FAIL: no VM-20 NPR records recomputed")
        fail = True
    return 1 if fail else 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (AssertionError, FileNotFoundError, KeyError, ValueError, RuntimeError,
            OverflowError, ZeroDivisionError) as exc:
        print(f"FAIL VM-20 NPR: {exc}")
        sys.exit(1)
