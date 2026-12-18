#!/usr/bin/env python3
"""ACT-32: independent rebuild of the starter's Bermuda MYGA scenario-based best estimate.

These calculations have not been vetted. Do not rely on them for valuation reporting.

Rebuilds, without importing or calling any Actuarigo code, the starting-asset solve of
docs/actuarial/ebs.md §3.2-3.5 for block bm_myga at the 2025-12-31 starter close: the nine BMA
scenarios (§3.1), the eligible opening portfolio (four asset classes plus 2,000,000 opening cash),
the BMA default and downgrade costs (§3.4), the run-off under the overlay's reinvestment strategy
(§3.5, asset classes §§2 and 6), and the scale on the starting position that brings the
last-liability-month dirty asset value to zero, then the maximum over the scenarios.

Inputs (read as data): the starter model's YAML and CSV files, the shipped BMA cost tables in
regimes/ebs/tables/, and liabilities.csv (the liability net cash flows by scenario and month,
positive = outflow; the asset solve takes them as given, ebs.md §3.2 step 2).

Every convention is tagged in a comment: [doc §x] when taken from the documentation,
[code: file] when the documentation is silent or ambiguous and the engine's code was read to find
out what it does.

Run from the repository root:  python check/replication/assets/sba/sba_rebuild.py
Writes check/replication/assets/sba/sba_rebuild.csv (one row per scenario, then the maximum).
"""

import csv
import datetime as dt
import math
import os
import sys

import numpy as np
import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", "..", "..", ".."))
CONFIG = os.path.join(ROOT, "examples", "starter", "model", "config")
TABLES = os.path.join(ROOT, "regimes", "ebs", "tables")
UNVETTED = "These calculations have not been vetted. Do not rely on them for valuation reporting."

VAL = dt.date(2025, 12, 31)
HORIZON = 540            # 45 years: bermuda/valuation.yaml horizon_years [doc §2.2]
NT = 420                 # longest term (months) the curve grid holds; no holding exceeds it
TENORS = [3, 12, 60, 120, 360]   # the rf curve's tenors; the built scenarios keep only these [doc §3.1]
TC = 2 / 10000           # rules.yaml transaction_costs_bps: 2 on every sale and purchase [doc §3.5]
CASH_RATE = 0.02         # rules.yaml cash.rate
BORROW_RATE = 0.04       # cash rate + 0.02 [doc asset classes §2.2]; never reached when funded
MIN_CASH_PCT = 0.01      # rules.yaml cash.minimum_pct [doc asset classes §6]
OPENING_CASH = 2_000_000.00   # segments.yaml s_bm_myga opening_cash [doc §3.2 step 3]
TOLERANCE = 1000.0       # blank Solve tolerance [doc §2.3]
CASH_ALLOWANCE = 0.01    # monthly funding test: cash of at least -0.01 [doc §3.3]
# Sizing only (sba_compare.py): value bought bonds at their purchase spread instead of the table's
# spread at their years left, the other reading of asset classes §6.
HOLD_PURCHASE_SPREAD = False


# ---------------------------------------------------------------- dates

def add_months(d, n):
    """d moved n months, day kept but clamped to the month's last day [doc asset classes §2.1]."""
    y, m = divmod(d.month - 1 + n, 12)
    y += d.year
    m += 1
    last = (dt.date(y + (m == 12), m % 12 + 1, 1) - dt.timedelta(days=1)).day
    return dt.date(y, m, min(d.day, last))


def month_of(d):
    """Projection month holding date d; month 1 is January 2026 [doc asset classes §2.1]."""
    return (d.year - VAL.year) * 12 + d.month - VAL.month


def date(s):
    return dt.date.fromisoformat(s)


# ---------------------------------------------------------------- scenarios

def tenor_months(label):
    n, unit = int(label[:-1]), label[-1]
    return n * 12 if unit == "y" else n


def interp(xs, ys, x):
    """Linear between points, flat beyond either end [doc §3.1, asset classes §2.1]."""
    if x <= xs[0]:
        return ys[0]
    if x >= xs[-1]:
        return ys[-1]
    for k in range(1, len(xs)):
        if x <= xs[k]:
            w = (x - xs[k - 1]) / (xs[k] - xs[k - 1])
            return ys[k - 1] + w * (ys[k] - ys[k - 1])
    raise AssertionError


def build_scenarios():
    """The nine scenarios' node rates S[k][t][j] at the five tenors, months 0..HORIZON.

    [doc §2.2] the spot curve is interpolated linearly in term by month and turned into discount
    factors; beyond the last tenor it rolls at its last one-month forward rate.
    [doc §3.1] base = the curve rolled forward on its own forwards; the shifts by tenor are added
    at each anniversary of the step; month 0 is the curve as entered; the built set keeps the
    source curve's tenors only, and other terms interpolate between them.
    [doc §3.1] a twist is linear in term between 1, 10 and 30 years and flat outside them, so the
    3m node takes the 1-year shift.
    """
    market = yaml.safe_load(open(os.path.join(CONFIG, "bermuda", "market.yaml")))
    rf = next(c for c in market["curves"] if c["name"] == "rf")
    nodes = sorted((tenor_months(k), v) for k, v in rf["values"].items())
    assert [n for n, _ in nodes] == TENORS
    xs, ys = [n for n, _ in nodes], [v for _, v in nodes]
    last = xs[-1]
    nmax = HORIZON + last + 1
    logdf = np.zeros(nmax + 1)
    for n in range(1, last + 1):
        logdf[n] = -n / 12 * math.log1p(interp(xs, ys, n))
    fwd = logdf[last] - logdf[last - 1]
    for n in range(last + 1, nmax + 1):
        logdf[n] = logdf[last] + (n - last) * fwd

    def base(t, n):
        return math.exp((logdf[t] - logdf[t + n]) * 12 / n) - 1

    shapes = [
        [],
        [(120, -0.0015)], [(120, 0.0015)],
        [(60, -0.003), (60, 0.003)], [(60, 0.003), (60, -0.003)],
        [(120, {12: -0.0015, 120: -0.0010, 360: -0.0005})],
        [(120, {12: -0.0005, 120: -0.0010, 360: -0.0015})],
        [(120, {12: 0.0005, 120: 0.0010, 360: 0.0015})],
        [(120, {12: 0.0015, 120: 0.0010, 360: 0.0005})],
    ]
    out = []
    for steps in shapes:
        cum = np.zeros((HORIZON + 1, len(TENORS)))
        acc = np.zeros(len(TENORS))
        month = 0
        for months, shift in steps:
            if isinstance(shift, dict):
                pts = sorted(shift.items())
                vec = np.array([interp([p for p, _ in pts], [v for _, v in pts], n) for n in TENORS])
            else:
                vec = np.full(len(TENORS), shift)
            for i in range(1, months + 1):
                month += 1
                if i % 12 == 0:
                    acc = acc + vec
                cum[month] = acc
        cum[month + 1:] = acc
        s = np.zeros((HORIZON + 1, len(TENORS)))
        s[0] = ys
        for t in range(1, HORIZON + 1):
            s[t] = [base(t, n) for n in TENORS] + cum[t]
        out.append(s)
    return out


def curve_grid(nodes):
    """R[t, n]: the annual effective spot at month t for term n months, linear between the five
    nodes and flat outside them [doc §3.1; asset classes §2.1]."""
    n = np.arange(NT + 1, dtype=float)
    return np.array([np.interp(n, TENORS, nodes[t]) for t in range(HORIZON + 1)])


def forward(R, t, start, length):
    """Annual effective forward for `length` months starting `start` months after month t.
    [doc asset classes §5] a floater's later resets are valued at the curve's forward rate; the
    exact formula is [code: assets/curve.go forward]."""
    end = start + length
    if start == 0:
        return R[t, end]
    g = (1 + R[t, end]) ** (end / 12) / (1 + R[t, start]) ** (start / 12)
    return g ** (12 / length) - 1


def discount(R, t, us, s):
    us = np.asarray(us)
    return (1 + R[t, us - t] + s) ** (-(us - t) / 12)


# ---------------------------------------------------------------- default costs

def read_table(name):
    out = {}
    with open(os.path.join(TABLES, name)) as f:
        rows = [r for r in f if not r.startswith("#")]
    for r in csv.DictReader(rows):
        out.setdefault(r["rating"], {})[int(r["projection_year"])] = float(r["rate"])
    return out


def round_half_up_bp(x):
    return math.floor(x * 10000 + 0.5 + 1e-9) / 10000


def monthly_default_rates():
    """q[row][y]: monthly default rate in projection year y by method 1.B [doc §3.4]:
    annualized cost = EL + round_bp(downgrade x phase-in), phase-in blank = 1 [doc §2.3];
    share outstanding S_y = (1 - cost_y)^y; default rate 1 - S_y / S_{y-1} (not below 0);
    monthly 1 - (1 - rate)^(1/12). The tables run to year 20, whose row holds after [doc §3.4]."""
    el, dg = read_table("dd_sr_unsecured_expected_loss.csv"), read_table("dd_sr_unsecured_downgrade.csv")
    q = {}
    for row in ("AAA", "AA", "A", "BBB"):
        cost = lambda y: el[row][min(y, 20)] + round_half_up_bp(dg[row][min(y, 20)] * 1.0)
        qs = {}
        for y in range(1, HORIZON // 12 + 2):
            s_y, s_prev = (1 - cost(y)) ** y, (1 - cost(y - 1)) ** (y - 1) if y > 1 else 1.0
            d = max(0.0, 1 - s_y / s_prev)
            qs[y] = 1 - (1 - d) ** (1 / 12)
        q[row] = qs
    return q


# Rating rows [doc §3.4]: letters as they are, CM1 -> A, CM2 -> BBB.
RATING_ROW = {"AAA": "AAA", "AA": "AA", "A": "A", "BBB": "BBB", "CM1": "A", "CM2": "BBB"}


def survival(q_row, first_month, months):
    """D[t] for t = 0..months: survival from the cost since the holding's year 1 began; month
    first_month + k (k >= 1) is in year ceil(k / 12) [doc §3.4]."""
    D = np.ones(months + 1)
    for t in range(1, months + 1):
        k = t - first_month
        if k >= 1:
            D[t] = D[t - 1] * (1 - q_row[(k - 1) // 12 + 1])
        else:
            D[t] = D[t - 1]
    return D


# ---------------------------------------------------------------- holdings

class Holding:
    """One opening holding's contractual unit path (per 1 of opening par, before defaults).

    cm: coupon months; sched[u]: share of par at the start of month u repaid at its end;
    rate0: the entered coupon rate (the first period's, even for a floater [doc asset classes
    §2.2 step 3]); floating: margin over the 3m index, reset at each period's start [doc §2.2].
    """

    def __init__(self, hid, rating, par, mv, coupon, freq, cm, sched, floating=False, margin=0.0, index=3):
        self.id, self.rating, self.par0, self.mv0 = hid, rating, par, mv
        self.c, self.freq, self.cm, self.floating, self.margin, self.index = coupon, freq, cm, floating, margin, index
        self.step = 12 // freq
        self.M = cm[-1]
        self.sched = sched
        # Opening accrued, blank in every file: par x coupon / 12 x whole months since the last
        # coupon date [doc asset classes §2.1].
        elapsed = min(max(self.step - cm[0], 0), self.step - 1)
        self.acc0 = coupon / 12 * elapsed
        # Contractual par path (per unit): par_start[u] at the start of month u, par_end[u].
        self.par_end = np.zeros(self.M + 1)
        self.par_end[0] = 1.0
        self.princ = np.zeros(self.M + 1)
        bal = 1.0
        for u in range(1, self.M + 1):
            rep = bal * sched[u]
            self.princ[u] = rep
            bal -= rep
            self.par_end[u] = bal
        self.par_start = np.concatenate([[1.0], self.par_end[:-1]])
        # A_i: sum over the months of coupon period i of par / 12, so its coupon is rate_i x A_i,
        # plus the opening accrued for the first [doc asset classes §2.1-§2.2 steps 3, 5].
        self.period_of = np.zeros(self.M + 1, dtype=int)
        self.A = np.zeros(len(cm))
        i = 0
        for u in range(1, self.M + 1):
            while cm[i] < u:
                i += 1
            self.period_of[u] = i
            self.A[i] += self.par_start[u] / 12
        self.starts = [cm[0] - self.step] + cm[:-1]

    def period_rates(self, R):
        """The rates the projection pays: fixed, or reset at each later period's start to the
        scenario's 3m rate + margin [doc asset classes §2.2 step 3]."""
        if not self.floating:
            return np.full(len(self.cm), self.c)
        r = np.array([R[st, self.index] + self.margin for st in self.starts])
        r[0] = self.c
        return r

    def paths(self, R, rates):
        """Per unit, no defaults: received[u], par_end, accrued at the end of each month."""
        M = self.M
        rec = self.princ.copy()
        acc_end = np.zeros(M + 1)
        acc_end[0] = self.acc0
        acc = self.acc0
        for u in range(1, M + 1):
            i = self.period_of[u]
            acc += self.par_start[u] * rates[i] / 12
            if u == self.cm[i] or self.par_end[u] == 0:
                rec[u] += acc
                acc = 0.0
            acc_end[u] = acc
        return rec, acc_end

    def dirty(self, R, t, s, rates):
        """Dirty value at the end of month t of the remaining contractual flows at the curve at
        month t plus spread s [doc asset classes §5]. Periods that reset after t are valued at the
        forward 3m rate + margin; periods already reset at their own rate [doc §5; the forward
        formula and 'reset by t' rule are code: assets/bond.go valuedRate]."""
        us = np.arange(t + 1, self.M + 1)
        if len(us) == 0:
            return 0.0
        flows = self.princ[t + 1:].copy()
        for i, m in enumerate(self.cm):
            if m <= t:
                continue
            r = rates[i]
            if self.floating and self.starts[i] > t and i > 0:
                r = forward(R, t, self.starts[i] - t, self.index) + self.margin
            cpn = r * self.A[i] + (self.acc0 if i == 0 else 0.0)
            flows[m - t - 1] += cpn
        return float(np.dot(flows, discount(R, t, us, s)))

    def solve_spread(self, R0, rates):
        """The spread over the month-0 curve at which the flows are worth MV + accrued
        [doc asset classes §5]; bisection on [-0.5, 2]."""
        target = self.mv0 / self.par0 + self.acc0
        lo, hi = -0.5, 2.0
        for _ in range(200):
            mid = (lo + hi) / 2
            if self.dirty(R0, 0, mid, rates) > target:
                lo = mid
            else:
                hi = mid
            if hi - lo < 1e-15:
                break
        return (lo + hi) / 2


def coupon_months(maturity, freq):
    """Counted back from the maturity date every 12/freq months, after the valuation date
    [doc asset classes §2.1]."""
    step, out, k = 12 // freq, [], 0
    while True:
        d = add_months(maturity, -k * step)
        if d <= VAL:
            break
        out.append(month_of(d))
        k += 1
    return sorted(out)


def read_csv(name):
    return list(csv.DictReader(open(os.path.join(CONFIG, "assets", name))))


def load_holdings():
    hs = []
    for r in read_csv("holdings_bermuda_myga.csv"):
        assert r["sba_category"] != "not_eligible"  # every holding eligible [doc §2.1]
        mat, freq = date(r["maturity_date"]), int(r["frequency"])
        cm = coupon_months(mat, freq)
        M = cm[-1]
        sched = np.zeros(M + 1)
        sched[M] = 1.0
        if r["sink_start_date"]:
            # Sinking fund: the amount on dates from the start every 12/sinks months, up to the last
            # date before maturity; each becomes a share of the par outstanding before it
            # [doc asset classes §3.1].
            par, amt, step = float(r["par"]), float(r["sink_amount"]), 12 // int(r["sink_frequency"])
            bal, k = par, 0
            while True:
                d = add_months(date(r["sink_start_date"]), k * step)
                if d >= mat:
                    break
                if d > VAL:
                    a = min(amt, bal)
                    sched[month_of(d)] = a / bal
                    bal -= a
                k += 1
        fl = r["coupon_type"] == "float"
        hs.append(Holding(r["asset_id"], r["rating"], float(r["par"]), float(r["market_value"]), float(r["coupon_rate"]),
                          freq, cm, sched, fl, float(r["spread"] or 0), tenor_months(r["index"]) if fl else 3))
    for r in read_csv("mortgages_bermuda_myga.csv"):
        mat, freq = date(r["maturity_date"]), int(r["payment_frequency"])
        cm = coupon_months(mat, freq)
        M, step = cm[-1], 12 // freq
        orig, io = date(r["origination_date"]), int(r["io_months"])
        total = int(r["amortization_months"]) // step
        io_end = add_months(orig, io)
        # Payments left in the amortization term: the original count less the payment dates (counted
        # back from maturity) on or before valuation and after the interest-only period [doc §3.2].
        past, k = 0, 0
        while past < total:
            d = add_months(mat, -k * step)
            if d <= io_end:
                break
            if d <= VAL:
                past += 1
            k += 1
        left = total - past
        i = float(r["coupon_rate"]) / freq
        sched = np.zeros(M + 1)
        for j, m in enumerate(cm):
            if j == len(cm) - 1:
                sched[m] = 1.0   # the balloon [doc §3.2]
                continue
            n = max(left, 1)
            left -= 1
            # Scheduled principal = level payment - interest, as a share of the par then [doc §3.2].
            sched[m] = 1.0 if n == 1 else i / (1 - (1 + i) ** (-n)) - i
        hs.append(Holding(r["asset_id"], r["rating"], float(r["par"]), float(r["market_value"]), float(r["coupon_rate"]),
                          freq, cm, sched))
    for name in ("clo_bermuda_myga.csv", "abs_bermuda_myga.csv"):
        for r in read_csv(name):
            end, freq = date(r["window_end_date"]), int(r["frequency"])
            cm = coupon_months(end, freq)
            start = date(r["window_start_date"]) if r["window_start_date"] else None
            if r["reinvestment_end_date"]:
                # CLO: the window starts at the first payment date after the reinvestment end, or the
                # window start if later [doc asset classes §3.3].
                after = [m for m in cm if m > month_of(date(r["reinvestment_end_date"]))]
                first = after[0]
                if start is not None:
                    first = max(first, month_of(start))
                window = [m for m in cm if m >= first]
            else:
                window = [m for m in cm if start is None or m >= month_of(start)]
            M = cm[-1]
            sched = np.zeros(M + 1)
            for j, m in enumerate(window):
                sched[m] = 1.0 / (len(window) - j)   # par / dates left [doc §3.3]
            fl = r["coupon_type"] == "float"
            hs.append(Holding(r["asset_id"], r["rating"], float(r["par"]), float(r["market_value"]), float(r["coupon_rate"]),
                              freq, cm, sched, fl, float(r["spread"] or 0), tenor_months(r["index"]) if fl else 3))
    return hs


# ---------------------------------------------------------------- reinvestment

def spread_table():
    """New-money spreads by rating and years to maturity, linear between rows, the first row
    before and the last after [doc §3.5]. The long-term table is the same file, so grading moves
    nothing (rules.yaml)."""
    t = {}
    for r in read_csv("spreads.csv"):
        t.setdefault(r["rating"], []).append((float(r["years_to_maturity"]), float(r["value"])))
    return {k: sorted(v) for k, v in t.items()}


def spread_at(table, rating, years):
    rows = table[rating]
    return interp([y for y, _ in rows], [v for _, v in rows], years)


def templates():
    """The bonds bought. rules.yaml replaces the strategy with weights {short: 0.5, middle: 0.5} but
    names no templates, so the block's own strategy's templates are bought: short = 3-year and
    middle = 7-year A-rated semiannual bullets [code: assets/overlay.go Apply keeps the strategy
    file's templates when the overlay replaces only the strategy]."""
    st = yaml.safe_load(open(os.path.join(CONFIG, "strategies", "a_rated_bonds.yaml")))
    rules = yaml.safe_load(open(os.path.join(CONFIG, "bermuda", "rules.yaml")))
    weights = rules["replace"]["strategy"]["weights"]
    out = []
    for tp in st["templates"]:
        w = weights.get(tp["name"], 0.0)
        if w:
            out.append((tp["name"], w, int(round(tp["term_years"] * 12)), int(tp["frequency"]), tp["rating"]))
    assert abs(sum(w for _, w, *_ in out) - 1) < 1e-12
    return out


def cohort_arrays(R, tmpls, table, q):
    """For each template and purchase month p, the bond's unit path (per 1 of par bought at the end
    of month p): receipts, par + accrued, dirty value and par at each later month, with its default
    survival from year 1 at purchase [doc §3.4].

    The coupon is the par yield at the curve at p plus the table spread at the full term, so the
    bond is worth par [doc asset classes §6]; after purchase it is valued at the table spread for
    its rating at its years left [doc asset classes §6: 'its own spread, or the table's spread for
    its rating and years left'; that a template bond takes the table's, not its purchase spread,
    is code: assets/bond.go marketSpread]."""
    K = len(tmpls)
    n = HORIZON + 1
    REC, BOOK, DIRTY, PAR = (np.zeros((K * n, n)) for _ in range(4))
    weights = []
    for k, (name, w, T, freq, rating) in enumerate(tmpls):
        weights.append(w)
        step = 12 // freq
        qrow = q[RATING_ROW[rating]]
        D = survival(qrow, 0, T)   # D[j]: survival j months after purchase
        s_buy = spread_at(table, rating, T / 12)
        for p in range(0, HORIZON + 1):
            cms = np.arange(p + step, p + T + 1, step)
            df = discount(R, p, cms, s_buy)
            c = freq * (1 - df[-1]) / df.sum()
            row = k * n + p
            end = min(p + T, HORIZON)
            # Bought at par at the end of month p, its market value that month [doc asset classes §6].
            PAR[row, p], BOOK[row, p], DIRTY[row, p] = 1.0, 1.0, 1.0
            for t in range(p + 1, end + 1):
                j = t - p
                rec = (c / freq if j % step == 0 else 0.0) + (1.0 if t == p + T else 0.0)
                REC[row, t] = rec * D[j]
                if t == p + T:
                    continue
                acc = c / 12 * (j % step)
                PAR[row, t] = D[j]
                BOOK[row, t] = D[j] * (1 + acc)
                rem = cms[cms > t]
                flows = np.full(len(rem), c / freq)
                flows[-1] += 1.0
                s = s_buy if HOLD_PURCHASE_SPREAD else spread_at(table, rating, (p + T - t) / 12)
                DIRTY[row, t] = D[j] * float(np.dot(flows, discount(R, t, rem, s)))
    return REC, BOOK, DIRTY, PAR, np.array(weights)


# ---------------------------------------------------------------- projection and solve

class Scenario:
    def __init__(self, k, nodes, holdings, q, table, tmpls, outflow):
        self.k = k
        R = curve_grid(nodes)
        self.R = R
        n = HORIZON + 1
        # Opening holdings aggregated per 1 of scale: the pro rata sale rule sells every holding by
        # the same fraction [doc asset classes §6], so they share one multiplier.
        self.rec, self.book, self.dirty, self.par = (np.zeros(n) for _ in range(4))
        self.spreads, self.acc0, self.mv0 = {}, 0.0, 0.0
        for h in holdings:
            rates = h.period_rates(R)
            s = h.solve_spread(R, rates)   # on this scenario's month-0 curve, the curve as entered
            self.spreads[h.id] = s
            rec, acc_end = h.paths(R, rates)
            D = survival(q[RATING_ROW[h.rating]], 0, h.M)
            w = h.par0
            self.acc0 += w * h.acc0
            self.mv0 += h.mv0
            for t in range(1, h.M + 1):
                self.rec[t] += w * rec[t] * D[t]
                if h.par_end[t] > 0:
                    self.book[t] += w * D[t] * (h.par_end[t] + acc_end[t])   # book value = par: bought at par
                    self.par[t] += w * D[t] * h.par_end[t]
                    self.dirty[t] += w * D[t] * h.dirty(R, t, s, rates)
        self.par0 = sum(h.par0 for h in holdings)
        self.REC, self.BOOK, self.DIRTY, self.PAR, self.w = cohort_arrays(R, tmpls, table, q)
        self.K = len(tmpls)
        self.outflow = outflow
        self.last = max(t for t in range(1, n) if outflow[t] != 0)

    def unscaled_position(self):
        return self.mv0 + self.acc0 + OPENING_CASH

    def project(self, scale, keep=False):
        """One run-off at a scale on the starting position [doc §3.2 steps 3-4]. Month order
        [doc asset classes §2.1, §6]: cash interest on the opening balance; holdings' payments; the
        liability flow; then the strategy trades on month-end values: below the floor (1% of
        book + accrued + cash before trades) sell every holding pro rata; above it invest the excess
        by the weights, each purchase spending par x (1 + cost)."""
        n = HORIZON + 1
        g = (1 + CASH_RATE) ** (1 / 12) - 1
        bg = (1 + BORROW_RATE) ** (1 / 12) - 1
        P = scale
        W = np.zeros(self.K * n)
        cash = scale * OPENING_CASH
        cash_path, value_path, sold, bought = np.zeros(n), np.zeros(n), np.zeros(n), np.zeros(n)
        for t in range(1, n):
            if cash >= 0:
                cash += cash * g
            elif t <= self.last:
                # No borrowing interest after the last liability month [doc §3.5].
                cash -= -cash * bg
            cash += P * self.rec[t] + W @ self.REC[:, t]
            cash -= self.outflow[t]
            total = cash + P * self.book[t] + W @ self.BOOK[:, t]
            floor = MIN_CASH_PCT * total
            if cash < floor:
                full = P * (self.dirty[t] - TC * self.par[t]) + W @ (self.DIRTY[:, t] - TC * self.PAR[:, t])
                if full > 0:
                    f = min(1.0, (floor - cash) / full)
                    P *= 1 - f
                    W *= 1 - f
                    cash += f * full
                    sold[t] = f * full
            elif cash > floor:
                inv = cash - floor
                for k in range(self.K):
                    par = self.w[k] * inv / (1 + TC)
                    W[k * n + t] = par
                    cash -= par * (1 + TC)
                    bought[t] += par
            cash_path[t] = cash
            value_path[t] = cash + P * self.dirty[t] + W @ self.DIRTY[:, t]
        if keep:
            return cash_path, value_path, sold, bought
        return cash_path, value_path

    def objective(self, scale):
        """[doc §3.3] the most negative cash below -0.01 through the last liability month, else the
        last liability month's market value + accrued interest + cash."""
        cash, value = self.project(scale)
        worst = min(range(1, self.last + 1), key=lambda t: cash[t])
        if cash[worst] < -CASH_ALLOWANCE:
            return cash[worst]
        return value[self.last]

    def solve(self, lo=0.5, hi=1.5, precision=1e-11):
        """The scale at which the objective is 0, to a precision far inside the tolerance (the exact
        root, not the first point within 1,000) [doc §3.2 steps 4, 6]."""
        flo, fhi = self.objective(lo), self.objective(hi)
        assert flo < 0 < fhi, (flo, fhi)
        while hi - lo > precision:
            mid = (lo + hi) / 2
            if self.objective(mid) < 0:
                lo = mid
            else:
                hi = mid
        return hi


NAMES = ["(a) base", "(b) decrease", "(c) increase", "(d) decrease then return", "(e) increase then return",
         "(f) decrease, positive twist", "(g) decrease, negative twist", "(h) increase, positive twist",
         "(i) increase, negative twist"]


def read_liabilities():
    out = [np.zeros(HORIZON + 1) for _ in range(9)]
    for r in csv.DictReader(open(os.path.join(HERE, "liabilities.csv"))):
        out[int(r["scenario"]) - 1][int(r["month"])] = float(r["liability_net_outflow"])
    return out


def read_engine():
    path = os.path.join(HERE, "sba_rebuild_engine.csv")
    if not os.path.exists(path):
        return None
    return {int(r["scenario"]): float(r["engine_required_start"]) for r in csv.DictReader(open(path))}


def build(only=None):
    scen = build_scenarios()
    holdings = load_holdings()
    q = monthly_default_rates()
    table = spread_table()
    tmpls = templates()
    liab = read_liabilities()
    ks = only or range(1, 10)
    return {k: Scenario(k, scen[k - 1], holdings, q, table, tmpls, liab[k - 1]) for k in ks}, holdings


def main():
    scenarios, holdings = build()
    engine = read_engine()
    rows = []
    for k, sc in scenarios.items():
        s = sc.solve()
        req = s * sc.unscaled_position()
        rows.append((k, s, req, sc.objective(s)))
        print(f"scenario {k} {NAMES[k - 1]}: scale {s:.12f} required {req:,.2f}", flush=True)
    bel = max(0.0, max(r[2] for r in rows))
    bind = max(rows, key=lambda r: r[2])[0]
    eng_bel = max(engine.values()) if engine else None
    eng_bind = max(engine, key=engine.get) if engine else None
    with open(os.path.join(HERE, "sba_rebuild.csv"), "w", newline="") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(["scenario", "name", "scale", "rebuilt_required_start", "engine_required_start", "difference",
                    "relative_difference", "rebuilt_terminal_value", "binding_rebuilt", "binding_engine", "vetting_note"])
        for k, s, req, term in rows:
            e = engine[k] if engine else float("nan")
            w.writerow([k, NAMES[k - 1], f"{s:.12f}", f"{req:.2f}", f"{e:.2f}", f"{req - e:.2f}", f"{(req - e) / e:.3e}",
                        f"{term:.2f}", int(k == bind), int(k == eng_bind), UNVETTED])
        w.writerow([0, "best estimate liability (maximum)", "", f"{bel:.2f}", f"{eng_bel:.2f}" if engine else "",
                    f"{bel - eng_bel:.2f}" if engine else "", f"{(bel - eng_bel) / eng_bel:.3e}" if engine else "",
                    "", bind, eng_bind or "", UNVETTED])
    print(f"best estimate liability {bel:,.2f} (scenario {bind}); engine {eng_bel:,.2f} (scenario {eng_bind})")


if __name__ == "__main__":
    sys.exit(main())
