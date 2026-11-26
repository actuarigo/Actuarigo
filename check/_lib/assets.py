"""The asset check scripts' shared pieces (independent_assets.py, independent_scheduled_assets.py):
dates and projection months, the scenario curve, the spread table, the bisection, and the ALM
analytics (PV, durations, convexity, key-rate durations and cash flow gaps) as the assets/*.go
comments write them. None of it is the engine's code."""
import bisect
import calendar
import csv
import datetime as dt


def rows(path):
    return list(csv.DictReader(open(path)))


def date(s):
    return dt.date.fromisoformat(s)


def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    y += d.year
    return dt.date(y, m + 1, min(d.day, calendar.monthrange(y, m + 1)[1]))


def month_of(val, d):
    """Projection month holding date d: month t runs from val+1 day + (t-1) months."""
    s = val + dt.timedelta(days=1)
    k = (d.year - s.year) * 12 + d.month - s.month
    if add_months(s, k) > d:
        k -= 1
    return k + 1


def tenor_months(label):
    """A tenor label (3m, 5y) in months."""
    return int(label[:-1]) * (12 if label[-1] == "y" else 1)


class Curve:
    def __init__(self, tenors, times, rates):
        self.months = [n for _, n, _ in tenors]
        self.times, self.rates, self.cache = times, rates, {}

    def row(self, month):
        return self.rates[bisect.bisect_right(self.times, month) - 1]

    def tenor_rate(self, month, k):
        return self.row(month)[k]

    def rate(self, month, term):
        key = (month, term)
        if key in self.cache:
            return self.cache[key]
        row, ts = self.row(month), self.months
        if term <= ts[0]:
            v = row[0]
        elif term >= ts[-1]:
            v = row[-1]
        else:
            k = next(i for i in range(len(ts)) if ts[i] >= term)
            w = (term - ts[k - 1]) / (ts[k] - ts[k - 1])
            v = (1 - w) * row[k - 1] + w * row[k]
        self.cache[key] = v
        return v

    def forward(self, month, start, length):
        return forward(self, month, start, length)


class Bumped:
    """A curve with every rate moved by shift(term), for the analytics' bumps."""

    def __init__(self, base, shift):
        self.base, self.shift = base, shift

    def rate(self, month, term):
        return self.base.rate(month, term) + self.shift(term)

    def forward(self, month, start, length):
        return forward(self, month, start, length)


def forward(cv, month, start, length):
    """The annual effective forward rate on cv for length months, start months after month."""
    if start == 0:
        return cv.rate(month, length)
    end = start + length
    return ((1 + cv.rate(month, end)) ** (end / 12) / (1 + cv.rate(month, start)) ** (start / 12)) ** (12 / length) - 1


def read_curves(layout_path):
    """An interest scenario file through its layout: (tenors as (label, months, column), {scenario:
    (times, rates)})."""
    import os
    import yaml
    lay = yaml.safe_load(open(layout_path))
    tenors = [(tn["tenor"], tenor_months(tn["tenor"]), tn["column"]) for tn in lay["tenors"]]
    by_sc = {}
    for r in rows(os.path.join(os.path.dirname(layout_path), lay["file"]["path"])):
        times, rates = by_sc.setdefault(int(r[lay["scenario"]["column"]]), ([], []))
        times.append(int(r[lay["time"]["column"]]))
        rates.append([float(r[c]) for _, _, c in tenors])
    return tenors, by_sc


def spread_at(spreads, rating, years):
    """The spread table's spread for a rating at years to maturity: spreads[rating] is its rows'
    (years to maturity, increasing; the spread at each); flat outside them, linear between."""
    terms, row = spreads[rating]
    if years <= terms[0]:
        return row[0]
    if years >= terms[-1]:
        return row[-1]
    k = next(i for i in range(len(terms)) if terms[i] >= years)
    w = (years - terms[k - 1]) / (terms[k] - terms[k - 1])
    return (1 - w) * row[k - 1] + w * row[k]


def solve_decreasing(f, target, lo, hi):
    assert f(lo) >= target >= f(hi), "no root"
    for _ in range(200):
        mid = (lo + hi) / 2
        if f(mid) > target:
            lo = mid
        else:
            hi = mid
        if hi - lo < 1e-15:
            break
    return (lo + hi) / 2


# ---------------------------------------------------------------- analytics

def analyse(t, cv, tenors, streams, bump=0.001):
    """streams: functions of the curve giving (flows, spread), rebuilt on each bumped curve."""
    ts = [n for _, n, _ in tenors]

    def weight(i, term):
        if len(ts) == 1:
            return 1
        if term <= ts[i]:
            return 1 if i == 0 else max(0, (term - ts[i - 1]) / (ts[i] - ts[i - 1]))
        return 1 if i == len(ts) - 1 else max(0, (ts[i + 1] - term) / (ts[i + 1] - ts[i]))

    def pv(shift):
        bc = Bumped(cv, shift)
        return sum(c * (1 + cv.rate(t, k + 1) + s + shift(k + 1)) ** (-(k + 1) / 12)
                   for cf, s in (st(bc) for st in streams) for k, c in enumerate(cf) if c)
    p = pv(lambda m: 0)
    up, dn = pv(lambda m: bump), pv(lambda m: -bump)
    dd = (dn - up) / (2 * bump)  # dollar duration
    dkrd = [(pv(lambda m, i=i: -bump * weight(i, m)) - pv(lambda m, i=i: bump * weight(i, m))) / (2 * bump) for i in range(len(ts))]
    if p <= 0:
        return p, None, None, None, dd, dkrd
    return p, dd / p, (up + dn - 2 * p) / (bump * bump * p), [x / p for x in dkrd], dd, dkrd


def alm_metrics(t, cv, tenors, streams, cash, liab, ext=()):
    """alm_metrics.csv's row at the end of month t: streams are the live holdings' (functions of
    the curve giving (flows after t, spread)), cash the cash balance, liab the liability net cash
    flows by month (liab[t:] after t), ext the external assets' streams (their PV and duration)."""
    pa, da, ca, ka, dda, dka = analyse(t, cv, tenors, streams)
    flows = [st(cv) for st in streams]
    w = pa / (pa + cash)
    rest = liab[t:]
    pl, dl, cl, kl, ddl, dkl = analyse(t, cv, tenors, [lambda c: ([-x for x in rest], 0.0)])
    gaps = [0.0] * 7
    edges = [12, 36, 60, 120, 240, 360]
    for cf, _ in flows + [(rest, 0)]:
        for k, c in enumerate(cf):
            gaps[next((i for i, e in enumerate(edges) if k + 1 <= e), 6)] += c
    out = dict(asset_pv=pa + cash, liability_pv=pl, asset_duration=da * w, liability_duration=dl, duration_gap=da * w - dl,
               asset_convexity=ca * w, liability_convexity=cl, asset_dollar_duration=dda, liability_dollar_duration=ddl,
               dollar_duration_gap=dda - ddl)
    for i, (lab, _, _) in enumerate(tenors):
        out[f"asset_krd_{lab}"], out[f"liability_krd_{lab}"], out[f"krd_gap_{lab}"] = ka[i] * w, kl[i], ka[i] * w - kl[i]
        out[f"dollar_krd_gap_{lab}"] = dka[i] - dkl[i]
    for name, g in zip(["0_1y", "1_3y", "3_5y", "5_10y", "10_20y", "20_30y"], gaps):
        out[f"cf_gap_{name}"] = g
    out["cf_gap_over_30y"] = gaps[6]
    if ext:
        pe, de = analyse(t, cv, tenors, list(ext))[:2]
        out["external_pv"], out["external_duration"] = pe, de
    return out
