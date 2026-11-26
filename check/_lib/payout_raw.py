"""Direct prospective reserves from independently projected monthly cash flows.

The input rows must be built from shipped records and assumptions. Engine output
is never accepted here. Values are at the valuation boundary and each month-end.
"""
import math
import csv


def prospective(rows, annual_rate, timing, outgo, horizon_payment=0.0):
    if not math.isfinite(annual_rate) or annual_rate <= -1:
        raise AssertionError("invalid raw discount rate")
    v = (1 + annual_rate) ** (-1 / 12)
    cash = []
    for t, row in enumerate(rows):
        amount = outgo(row)
        if not math.isfinite(amount):
            raise AssertionError(f"nonfinite raw net outgo in month {t + 1}")
        cash.append(amount * v ** timing)
    if cash:
        cash[-1] += horizon_payment * (v - v ** timing)
    # A direct future sum for every boundary; no engine reserve or backward
    # reserve recurrence is an input. The final value is zero.
    values = [math.fsum(cash[t] * v ** (t - k) for t in range(k, len(rows)))
              for k in range(len(rows) + 1)]
    if not all(map(math.isfinite, values)):
        raise AssertionError("nonfinite raw prospective reserve")
    return values[0], values[1:]


def compare(want, actual, label, tolerance, absolute_floor=0.0):
    want, actual = float(want), float(actual)
    if not math.isfinite(want) or not math.isfinite(actual):
        raise AssertionError(f"{label}: nonfinite want={want}, actual={actual}")
    difference = abs(want - actual) / max(1.0, abs(want))
    if abs(want - actual) > max(absolute_floor, tolerance * max(1.0, abs(want))):
        raise AssertionError(f"{label}: want {want}, actual {actual}, relative {difference}")
    return difference


def fail_hook(kind, value, traceback):
    """Make an uncaught comparison/completeness error an explicit gate FAIL."""
    import sys
    print(f"FAIL: {value}", file=sys.stderr)
    sys.__excepthook__(kind, value, traceback)


def checked_ids(rows, label, expected_ids=None):
    ids = [r["id"] for r in rows]
    if (not ids or any(not isinstance(ident, str) or not ident.strip() for ident in ids)
            or len(ids) != len(set(ids)) or (expected_ids is not None and set(ids) != set(expected_ids))):
        raise AssertionError(f"{label}: blank, missing, duplicate, or unexpected IDs")
    return ids


def unique_rows(path, expected_ids):
    with open(path, newline="") as source:
        rows = list(csv.DictReader(source))
    checked_ids(rows, str(path), expected_ids)
    return {r["id"]: r for r in rows}


def id_mutation_probes(raw_rows, summary_path):
    """Mutate raw IDs and a real summary CSV through the live ID guards."""
    import tempfile
    from pathlib import Path
    expected = checked_ids(raw_rows, "raw fixture")
    with open(summary_path, newline="") as source:
        actual = list(csv.DictReader(source))
    checked_ids(actual, str(summary_path), expected)
    for label, bad in (("blank", ""), ("whitespace", "   ")):
        changed = [dict(r) for r in raw_rows]
        changed[0]["id"] = bad
        try:
            checked_ids(changed, "raw fixture", expected)
        except AssertionError:
            pass
        else:
            raise AssertionError(f"{label} raw ID mutation escaped")
        changed = [dict(r) for r in actual]
        changed[0]["id"] = bad
        with tempfile.TemporaryDirectory() as scratch:
            path = Path(scratch) / "policy_summary.csv"
            with path.open("w", newline="") as output:
                writer = csv.DictWriter(output, fieldnames=list(changed[0]))
                writer.writeheader()
                writer.writerows(changed)
            try:
                unique_rows(path, expected)
            except AssertionError:
                pass
            else:
                raise AssertionError(f"{label} actual ID mutation escaped")
    print("PASS blank and whitespace raw/actual ID mutations rejected")


def complete_months(rows, expected):
    if len(rows) != expected or [int(r["month"]) for r in rows] != list(range(1, expected + 1)):
        raise AssertionError("missing, duplicated, or out-of-order actual month")


def mutation_probes(actual_rows, raw_reserve):
    """Exercise actual CSV row values through the production reserve comparator."""
    if not actual_rows:
        raise AssertionError("empty actual rows in mutation probe")
    for label, bad in (("amount", float(actual_rows[0]["reserve_eom"]) + max(1.0, abs(raw_reserve) * 0.01)),
                       ("NaN", "nan")):
        try:
            compare(raw_reserve, bad, f"mutation/{label}", 1e-9)
        except AssertionError:
            pass
        else:
            raise AssertionError(f"actual {label} mutation escaped")
    for label, rows in (("missing", actual_rows[:-1]), ("duplicate", actual_rows + [actual_rows[-1]])):
        try:
            complete_months(rows, len(actual_rows))
        except AssertionError:
            pass
        else:
            raise AssertionError(f"actual {label} mutation escaped")
    print("PASS actual reserve amount, NaN, missing month, duplicate month mutations rejected")

# SPIA payout state reconstructed from the raw record and basis. The public
# project_record API is also used by the legacy payout reserve check.
import datetime as dt
import os
from pathlib import Path
import yaml
from .tables import one_sex
from .paid import effective_issue, paid_months


def configure(basis_path, valuation_date, horizon_months):
    global RAW_BASIS, DISC, TAU, MORT_BASIS, MORT_PATH, IMPROVE, IMPROVE_PATH, IAM, G2, VAL, START, N
    VAL = dt.date.fromisoformat(valuation_date) if isinstance(valuation_date, str) else valuation_date
    START = VAL + dt.timedelta(days=1)
    N = horizon_months
    TAU = 0.5
    basis_path = Path(basis_path).resolve()
    RAW_BASIS = yaml.safe_load(basis_path.read_text())
    DISC = RAW_BASIS["discount_rate"]
    if (any(RAW_BASIS["expenses"].get(k, 0) for k in ("per_policy_annual", "pct_of_premium", "inflation"))
            or any(RAW_BASIS["expenses"]["acquisition"].values())
            or RAW_BASIS["commissions"]["upfront_pct_of_premium"]
            or any(RAW_BASIS["commissions"]["trail_pct_of_premium_by_policy_year"])):
        raise AssertionError("SPIA raw expense or commission basis changed: extend prospective flows")
    MORT_BASIS = RAW_BASIS["mortality"]
    MORT_PATH = str((basis_path.parent / MORT_BASIS["table"]).resolve())
    IMPROVE = MORT_BASIS["improvement"]
    IMPROVE_PATH = str((basis_path.parent / IMPROVE["scale"]).resolve())
    IAM = {s: column(one_sex(MORT_PATH, n)) for s, n in (("M", "male"), ("F", "female"))}
    G2 = {s: column(one_sex(IMPROVE_PATH, n, ["age", str(IMPROVE["base_year"])])) for s, n in (("M", "male"), ("F", "female"))}
    return DISC


def project_record(mp, basis_path, valuation_date, horizon_months):
    """Return (monthly raw rows, raw summary, labels) for one shipped SPIA."""
    configure(basis_path, valuation_date, horizon_months)
    return project(mp)

# --- tables ------------------------------------------------------------------
def column(p):
    rows = list(csv.reader(open(p)))[1:]
    return {int(r[0]): float(r[1]) for r in rows}
near = lambda tbl, age: tbl[min(max(age, min(tbl)), max(tbl))]

def qx(sex, age, year):
    """2012 IAM Period with Scale G2 from 2012, generational, scalar 1, additive 0."""
    if age > max(IAM[sex]) or near(IAM[sex], age) >= 1:
        return 1.0  # no life outlives the table: its end survives the improvement
    f = 1.0
    for _ in range(IMPROVE["base_year"] + 1, year + 1):
        f *= 1 - near(G2[sex], age)
    return min(1.0, near(IAM[sex], age) * f * MORT_BASIS["scalar"] + MORT_BASIS["additive"])

monthly = lambda a: 1 - (1 - a) ** (1 / 12)
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}

def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)

def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    first = dt.date(d.year + y, m + 1, 1)
    nxt = dt.date(first.year + (first.month == 12), first.month % 12 + 1, 1)
    return first.replace(day=min(d.day, (nxt - first).days))

def cal_year(t):
    return add_months(START, t).year

# --- one contract --------------------------------------------------------------
def project(mp):
    g = lambda k, d="": mp[k].strip() or d
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, START)
    # the policy months that began on or before the valuation date: their payments were made; the
    # single premium is projected only for a new sale (PAID 0)
    PAID = paid_months(issue, VAL)
    form, k = g("annuity_form"), STEP[g("annuity_frequency")]
    pay, prem, L = float(mp["annuity_payment"]), float(mp["single_premium"]), float(mp["policy_count"])
    C, T = int(g("certain_years", "0")), int(g("temporary_years", "0"))
    joint = g("joint_issue_age") != ""
    pct = float(g("survivor_pct", "1" if joint else "0"))
    contingent = g("reduce_on") == "primary_death"
    adv = g("payment_timing") in ("due", "advance")  # an annuity due (advance: its old name)
    cola, simple = float(g("cola_rate", "0")), g("cola_type") == "simple"
    refund, rop = g("refund_type", "none"), g("deferral_death_benefit") == "return_of_premium"
    rop_i = float(g("rop_interest", "0"))
    status = g("annuitant_status", "both_alive" if joint else "alive")

    # The schedule.
    if g("first_payment_date"):
        d = dt.date.fromisoformat(g("first_payment_date")).replace(day=1)  # read as the 1st of its month
        first = max(0, months_between(issue, d))
        fpd = d
    else:
        first = 0 if adv else k
        fpd = issue if adv else add_months(issue, k)
    count = {"certain": 12 * C // k, "certain_temporary": 12 * (C + T) // k, "temporary": 12 * T // k}.get(form)  # None: life
    n_certain = 12 * C // k
    cola_factor = lambda n: (1 + cola * (n * k // 12)) if simple else (1 + cola) ** (n * k // 12)
    month = lambda n: first + n * k
    def last_of(cnt):
        return 10 ** 9 if cnt is None else month(cnt - 1) if cnt > 0 else -1
    # payment_basis current: annuity_payment is the last payment made, n0, after its COLA and the
    # survivor share of the status then (none in the certain period).
    if g("payment_basis") == "current" and first < PAID:
        n0 = (PAID - 1 - first) // k
        if count is not None:
            n0 = min(n0, count - 1)
        f = 1.0
        if month(n0) > last_of(12 * C // k):
            share = {"primary_only": 1.0 if not joint or contingent else pct, "secondary_only": pct}.get(status, 1.0)
            f = share if share > 0 else 1.0
        pay = pay / (f * cola_factor(n0))
    amount = lambda n: pay * cola_factor(n)
    ptd = g("payments_to_date")
    n_refund, remainder = 0, 0.0
    if refund == "installment_refund" and prem > 0:
        tot, n = 0.0, 0
        if ptd:  # the refund counts on from the payments given, from the first payment projected
            tot, n = float(ptd), max(0, -(-(PAID - first) // k))
        while count is None or n < count:
            if ptd and tot >= prem:  # repaid before the projection
                n_refund = n
                break
            if month(n) >= D + N:
                n_refund = n + 1
                break
            a = amount(n)
            if tot + a >= prem:
                n_refund, remainder = n + 1, prem - tot
                break
            tot += a
            if count is not None and n == count - 1:
                n_refund, remainder = count, a
                break
            n += 1
    last, last_c, last_r = last_of(count), last_of(n_certain), last_of(n_refund)
    last_life = -1 if form == "certain" else last
    # Lump sums (lump_sums, USL01_4a): policy month:amount[:life|:certain]; a guaranteed one is
    # paid to every contract (an annuitant who dies before it is in the certain-only group to the
    # last of them), a life-contingent one to the living; one in a month already paid is not
    # projected. The contract ends with the later of its last payment and its last lump sum.
    lump_c, lump_l = {}, {}
    for e in (mp.get("lump_sums") or "").split(";"):
        if e.strip():
            f = e.strip().split(":")
            (lump_l if len(f) == 3 and f[2].strip().lower() == "life" else lump_c)[int(f[0])] = float(f[1])
    last_cp = last_c  # the certain period's last payment
    last_c = max([last_c] + list(lump_c))  # the certain-only group's end
    last_life = max([last_life] + list(lump_l))
    last = max([last] + list(lump_c) + list(lump_l))
    ahead = lambda lst, m: lst > m  # a payment of month m is made at its start, before its deaths
    # the payment projected in policy month m, if any (none in a month already paid)
    due_n = lambda m: (m - first) // k if m >= PAID and m >= first and (m - first) % k == 0 and (count is None or (m - first) // k < count) else None
    paid = sum(amount(n) for n in range(0, 10 ** 6) if month(n) < PAID and (count is None or n < count)) if first < PAID else 0.0
    if ptd:
        paid = float(ptd)

    # Survivor shares.
    fP = 1.0 if not joint or contingent else pct
    fS = pct
    B = P = S = Cg = R = 0.0
    if (status == "secondary_only" and fS == 0) or (status == "primary_only" and fP == 0):
        status = "deceased"
    if status == "deceased":
        if last_c >= D:
            Cg = L
        else:
            R = L
    elif status == "primary_only" or status == "alive":
        P = L
    elif status == "secondary_only":
        S = L
    else:
        B = L
    x, y = int(mp["issue_age"]), int(g("joint_issue_age", "0"))
    s1, s2 = mp["sex"], g("joint_sex")
    rows = []
    reduced = refund != "none" and joint and (0 < fP < 1 or 0 < fS < 1)
    if reduced:
        rows, end = cohorts(locals())
        B, P, S, Cg, R = 0.0, 0.0, 0.0, 0.0, end
    for t in range(N if not reduced else 0):
        m = D + t
        py = m // 12 + 1
        mort = ahead(last_life, m) or (rop and ahead(first, m))
        qa1 = qx(s1, x + py - 1, cal_year(t)) if mort else 0.0
        qa2 = qx(s2, y + py - 1, cal_year(t)) if mort and joint else 0.0
        q1, q2 = monthly(qa1), monthly(qa2)
        b0, p0, s0, c0, r0 = B, P, S, Cg, R
        d1 = (B + P) * q1
        d2 = (B + S) * q2
        to_s, to_p, both_die = B * q1 * (1 - q2), B * q2 * (1 - q1), B * q1 * q2
        ended = both_die + P * q1 + S * q2
        B, P, S = B * (1 - q1) * (1 - q2), P * (1 - q1), S * (1 - q2)
        if joint and fP > 0:
            P += to_p
        else:
            ended += to_p
        if fS > 0:
            S += to_s
        else:
            ended += to_s
        rop_db = cash_db = 0.0
        if ahead(first, m) and rop:
            rop_db = ended * prem * (1 + rop_i) ** ((m + 0.5) / 12)
        elif ahead(last_c, m):
            Cg += ended
        elif ahead(last_r, m):
            R += ended
        elif refund == "cash_refund" and ahead(last_life, m):
            n_now = due_n(m)
            to_date = paid + (amount(n_now) if n_now is not None else 0.0)
            cash_db = ended * max(0.0, prem - to_date)
        n_now = due_n(m)
        pays = surv = ref = amt = 0.0
        if n_now is not None:
            amt = amount(n_now)
            b, p, s, c, r = b0, p0, s0, c0, r0
            if m <= last_cp or m <= last_r:
                ref = r * (remainder if m == last_r else amt)
                pays = (b + p + s + c) * amt + ref
                surv = (p + s) * amt if joint else 0.0
            else:
                pays = (b + p * fP + s * fS) * amt
                surv = (p * fP + s * fS) * amt if joint else 0.0
            paid += amt
        if m >= PAID:
            pays += (b0 + p0 + s0 + c0) * lump_c.get(m, 0.0) + (b0 + p0 + s0) * lump_l.get(m, 0.0)
        exp = 0.0
        if m == last_c:
            exp += Cg; Cg = 0.0
        if m == last_r:
            exp += R; R = 0.0
        if m == last:
            exp += B + P + S; B = P = S = 0.0
        rows.append({
            "inforce_bom": b0 + p0 + s0, "deaths": d1 + d2, "qx_annual": qa1, "qx_monthly": q1,
            "certain_inforce_bom": c0, "annuity_payments": pays, "death_benefits": rop_db + cash_db, "expiries": exp,
            "premiums": (b0 + p0 + s0) * prem if m == 0 and PAID == 0 else 0.0,
            "both_alive_bom": b0, "primary_only_bom": p0, "secondary_only_bom": s0, "refund_inforce_bom": r0,
            "primary_deaths": d1, "secondary_deaths": d2, "secondary_qx_annual": qa2, "secondary_qx_monthly": q2,
            "survivor_payments": surv, "refund_payments": ref, "refund_lump_sums": cash_db, "deferral_death_benefits": rop_db,
            "payment_amount": amt, "_joint": joint,
        })
    v = lambda t: (1 + DISC) ** (-(t + TAU) / 12)
    pv_ann = sum(r["annuity_payments"] * v(t) for t, r in enumerate(rows))
    pv_db = sum(r["death_benefits"] * v(t) for t, r in enumerate(rows))
    summary = {"pv_annuity_payments": pv_ann, "pv_death_benefits": pv_db, "pv_annuity_death_benefits": pv_db,
               "pv_premiums": sum(r["premiums"] * v(t) for t, r in enumerate(rows)), "end_inforce": B + P + S + Cg + R,
               "duration_months_at_start": D}
    labels = {"joint": "Y" if joint else "N", "annuitant_status": g("annuitant_status", "both_alive" if joint else "alive"),
              "first_payment_date": fpd.isoformat(), "payment_timing": "due" if adv else "immediate", "refund_type": refund}
    return rows, summary, labels

def cohorts(c):
    """A refund on a joint annuity with a reduced survivor payment: each
    survivor cohort (by the month of the first death) carries its own payments
    made to date, each refund cohort the premium it still has to get back,
    paid the full scheduled payment (the last the remainder)."""
    g = c["g"]; L, prem, D, rop, rop_i = c["L"], c["prem"], c["D"], c["rop"], c["rop_i"]
    fP, fS, first, last, last_life = c["fP"], c["fS"], c["first"], c["last"], c["last_life"]
    due_n, amount, ahead, cash = c["due_n"], c["amount"], c["ahead"], c["refund"] == "cash_refund"
    x, y, s1, s2, status = c["x"], c["y"], c["s1"], c["s2"], c["status"]
    ptd = float(g("payments_to_date", "0"))
    both, prim, sec, ref = 0.0, [], [], []  # cohorts: [count, paid] and [count, left]
    if status == "primary_only":
        prim = [[L, ptd]]
    elif status == "secondary_only":
        sec = [[L, ptd]]
    elif status == "deceased":
        ref = [[L, prem - ptd]]
    else:
        both = L
    full_paid = c["paid"]  # scheduled payments before the projection
    rows = []
    for t in range(N):
        m = D + t
        py = m // 12 + 1
        mort = ahead(last_life, m) or (rop and ahead(first, m))
        qa1 = qx(s1, x + py - 1, cal_year(t)) if mort else 0.0
        qa2 = qx(s2, y + py - 1, cal_year(t)) if mort else 0.0
        q1, q2 = monthly(qa1), monthly(qa2)
        bom = (both, sum(k for k, _ in prim), sum(k for k, _ in sec), sum(k for k, _ in ref))
        n = due_n(m)
        amt = amount(n) if n is not None else 0.0
        pays = surv = refp = 0.0
        def pay():
            nonlocal pays, surv, refp
            pays += both * amt
            for co in prim:
                co[1] += fP * amt; surv += co[0] * fP * amt
            for co in sec:
                co[1] += fS * amt; surv += co[0] * fS * amt
            for co in ref:
                p_ = min(amt, co[1]); co[1] -= p_; refp += co[0] * p_
        bpaid = full_paid
        if n is not None:  # at the start of the month, before its deaths
            pay(); bpaid += amt
        d1 = both * q1 + sum(k * q1 for k, _ in prim)
        d2 = both * q2 + sum(k * q2 for k, _ in sec)
        ends = [(both * q1 * q2, bpaid)] + [(k * q1, pd) for k, pd in prim] + [(k * q2, pd) for k, pd in sec]
        to_p, to_s = both * q2 * (1 - q1), both * q1 * (1 - q2)
        both *= (1 - q1) * (1 - q2)
        prim = [[k * (1 - q1), pd] for k, pd in prim]
        sec = [[k * (1 - q2), pd] for k, pd in sec]
        if fP > 0: prim.append([to_p, bpaid])
        else: ends.append((to_p, bpaid))
        if fS > 0: sec.append([to_s, bpaid])
        else: ends.append((to_s, bpaid))
        rop_db = cash_db = 0.0
        for k, pd in ends:
            if ahead(first, m) and rop:
                rop_db += k * prem * (1 + rop_i) ** ((m + 0.5) / 12)
            elif cash:
                cash_db += k * max(0.0, prem - pd)
            elif prem > pd and k > 0:
                ref.append([k, prem - pd])
        if n is not None:
            full_paid += amt
        pays += surv + refp
        exp = 0.0
        keep = []
        for co in ref:
            if co[1] > 0 and m < last:
                keep.append(co)
            else:
                exp += co[0]
        ref = keep
        if m == last:
            exp += both + sum(k for k, _ in prim) + sum(k for k, _ in sec)
            both, prim, sec = 0.0, [], []
        rows.append({
            "inforce_bom": bom[0] + bom[1] + bom[2], "deaths": d1 + d2, "qx_annual": qa1, "qx_monthly": q1,
            "certain_inforce_bom": 0.0, "annuity_payments": pays, "death_benefits": rop_db + cash_db, "expiries": exp,
            "premiums": (bom[0] + bom[1] + bom[2]) * prem if m == 0 and c["PAID"] == 0 else 0.0,
            "both_alive_bom": bom[0], "primary_only_bom": bom[1], "secondary_only_bom": bom[2], "refund_inforce_bom": bom[3],
            "primary_deaths": d1, "secondary_deaths": d2, "secondary_qx_annual": qa2, "secondary_qx_monthly": q2,
            "survivor_payments": surv, "refund_payments": refp, "refund_lump_sums": cash_db, "deferral_death_benefits": rop_db,
            "payment_amount": amt, "_joint": True,
        })
    end = both + sum(k for k, _ in prim) + sum(k for k, _ in sec) + sum(k for k, _ in ref)
    return rows, end
