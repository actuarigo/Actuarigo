"""Interest-sensitive whole life's statutory reserve from the formulas (UC2a), for
check/independent_iswl_reserve.py (the legacy band) and check/independent_vm20_npr.py (the VM-20
All Other band). Written from Model 585 §3C, §5A and §5B and VM-20 3.B.6, 3.C.4 and 3.D.2 as the
reserves/us_stat_iswl.go header states the method; no code shared with the engine.

A fixed premium universal life policy: the funding ratio r = 1; the guaranteed maturity premium
the contract's scheduled annual premium over its premium-paying period; the guaranteed maturity
fund f_t that premium builds from 0 at issue on the guarantees, year by year: premium less its
load and the year's fee at the start, less the share of the fund, the cost of insurance on the
face less the fund at the year end discounted a year at the guaranteed rate (none once the fund
covers the face, or q is 1), interest at the guaranteed rate; on the valuation table q and rate i,
every death benefit x c (1; VM-20's i / delta): PVFB_0 the PV of max(face, fund) at each death
and the fund at the table's end, projected from 0 with the premiums paid; a_t the annuity-due over
the premium-paying period; the CRVM allowance E = max(min(beta, cap) - alpha, 0): beta the full
preliminary term renewal net premium (PVFB_0 - alpha) / (a_0 - 1), cap face x the 19-pay whole
life premium at x + 1, alpha year 1's death cost; none with one premium year;
VNP = (PVFB_0 + E) / a_0. At anniversary t on fund s and increased sum assured inc:
A = PV of the benefits projected from max(s, f_t) + inc x the paid-up whole life value;
reserve = A - VNP a_t, not below A - the PV of min(VNP, each remaining premium) where a remaining
premium is below VNP (5B year by year), nor 0; 0 from the table's end.

These calculations have not been vetted. Do not rely on them for valuation reporting.
"""
import csv
from .tables import decrement_dicts
import math


def select_table(path):
    """(select {issue age: [rates by duration]}, ultimate {attained age: rate}, period) of a
    select and ultimate CSV with no key columns (rates as written, any scale)."""
    rows = decrement_dicts(path)
    durations = [f for f in rows[0] if f.startswith("dur")]
    select, ultimate = {}, {}
    for r in rows:
        age = int(r["issue_age"])
        select[age] = [float(r[d]) for d in durations]
        ultimate[age + len(durations)] = float(r["ultimate"])
    return select, ultimate, len(durations)


def rate_at(table, issue_age, policy_year):
    select, ultimate, period = table
    if policy_year <= period and issue_age in select:
        return select[issue_age][policy_year - 1]
    age = issue_age + policy_year - 1
    if age in ultimate:
        return ultimate[age]
    return ultimate[max(ultimate)]


def age_rates(path):
    """{attained age: rate} of an attained_age,rate CSV."""
    return {int(r["attained_age"]): float(r["rate"]) for r in csv.DictReader(open(path))}


class Policy:
    """One record's Model 585 fixed premium quantities."""

    def __init__(self, face, q, i, c, premiums, gq, gi, load, fee, pct, cap_q, crvm=True):
        self.face, self.q, self.i, self.c = face, q, i, c
        self.n, self.m = len(q), len(premiums)
        self.prem, self.gq, self.gi = premiums, gq, gi
        self.load, self.fee, self.pct = load, fee, pct
        self.f = [0.0]
        for k in range(self.n):
            self.f.append(self.roll(self.f[-1], k))
        self.pvfb0, self.a0 = self.benefits(0, 0.0), self.annuity(0)
        v = 1 / (1 + i)
        self.E = 0.0
        if crvm and self.m >= 2:
            alpha = max(face, self.f[1]) * v * q[0] * c
            beta = (self.pvfb0 - alpha) / (self.a0 - 1)
            a19 = A19 = 0.0
            p = d = 1.0
            for k, qk in enumerate(cap_q):
                if k < 19:
                    a19 += p * d
                A19 += p * qk * d * v * c
                p *= 1 - qk
                d *= v
            self.E = max(min(beta, face * A19 / a19) - alpha, 0.0)
        self.vnp = (self.pvfb0 + self.E) / self.a0

    def premium(self, k):
        return self.prem[k] if k < self.m else 0.0

    def roll(self, a0, k):
        a = a0 + self.premium(k) * (1 - self.load[min(k, len(self.load) - 1)]) - self.fee
        a -= self.pct * max(a, 0.0)
        g, i = self.gq[k], self.gi
        if g >= 1 or a * (1 + i) >= self.face:
            return a * (1 + i)
        return (a - g * (self.face / (1 + i) - a) / (1 - g)) * (1 + i)

    def benefits(self, t, s):
        v = 1 / (1 + self.i)
        pv, p, d = 0.0, 1.0, 1.0
        for k in range(t, self.n):
            s = self.roll(s, k)
            d *= v
            pv += p * self.q[k] * d * max(self.face, s) * self.c
            p *= 1 - self.q[k]
        return pv + p * d * s

    def weighted(self, t, w):
        v = 1 / (1 + self.i)
        s, p = 0.0, 1.0
        for k in range(t, self.m):
            s += p * w(k)
            p *= (1 - self.q[k]) * v
        return s

    def annuity(self, t):
        return self.weighted(t, lambda k: 1.0)

    def paid_up(self, t):
        v = 1 / (1 + self.i)
        pv, p, d = 0.0, 1.0, 1.0
        for k in range(t, self.n):
            d *= v
            pv += p * self.q[k] * d * self.c
            p *= 1 - self.q[k]
        return pv + p * d

    def anniversary(self, t, s, inc):
        if t >= self.n:
            return 0.0
        A = self.benefits(t, max(s, self.f[t])) + (inc * self.paid_up(t) if inc > 0 else 0.0)
        res = A - self.vnp * self.annuity(t)
        if any(self.prem[k] < self.vnp for k in range(t, self.m)):
            res = max(res, A - self.weighted(t, lambda k: min(self.vnp, self.prem[k])))
        return max(res, 0.0)

    def month_end(self, k, s, inc):
        """Model 585's month-end: the anniversaries on each side on the month-end's values,
        interpolated."""
        t0, fr = k // 12, (k % 12) / 12
        r0 = self.anniversary(t0, s, inc)
        return r0 if fr == 0 else (1 - fr) * r0 + fr * self.anniversary(t0 + 1, s, inc)


def scheduled_premiums(rec, n):
    """The scheduled annual premium by policy year over the premium-paying period."""
    per = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12, "single": 1}[rec["premium_mode"]]
    pay = 1 if rec["premium_mode"] == "single" else int(rec["pay_years"])
    if pay < 1 or pay > n:
        pay = n
    return [float(rec["modal_premium"]) * per] * pay


def policy_for(rec, block, rate_q, i, c, contract, coi, crvm=True):
    """The record's Policy on the valuation table block (rate_q(block, x, y)) at rate i, every
    death benefit x c; contract the ISWL terms (guaranteed, load, fee, pct, coi_scalar), coi the
    guaranteed cost of insurance table per 1,000."""
    x, face = int(rec["issue_age"]), float(rec["face"])
    last = max(block[1])
    n = last + 1 - x
    q = [rate_q(block, x, y) for y in range(1, n + 1)]
    scalar = contract["coi_scalar"](rec)
    gq = [min(max(rate_at(coi, x, y) * scalar, 0.0) / 1000, 1.0) for y in range(1, n + 1)]
    load = contract["load"] if isinstance(contract["load"], list) and contract["load"] else [0.0]
    cap_q = [rate_q(block, x + 1, y) for y in range(1, last - x + 1)]
    return Policy(face, q, i, c, scheduled_premiums(rec, n), gq, float(contract["guaranteed"]), load,
                  12 * float(contract["fee"]), float(contract["pct"]), cap_q, crvm)
