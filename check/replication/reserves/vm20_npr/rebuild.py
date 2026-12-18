#!/usr/bin/env python3
"""Independent VM-20 check. See ASSUMED.md for fixture contracts and limitations."""
import argparse
import calendar
import csv
import datetime as dt
import itertools
import math
import re
from decimal import Decimal, ROUND_HALF_DOWN, ROUND_HALF_UP
from pathlib import Path

# Python 3.10+ for itertools.pairwise.

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
START = ROOT / "examples/starter/model/config"
TABLES = ROOT / "tables"
CLOSE = dt.date(2025, 12, 31)
HORIZON = 720
T_IDS = [1, 3, 4, 5, 6, 7, 8, 9, 10, 12, 17, 24, 26]
U_IDS = [1, 2, 3, 4, 5, 6, 7, 8, 9, 12, 13, 14]
VARIANTS = {"T0000004": ("A_SM_F", "smoker", "standard"),
            "T0000006": ("A_SM_M", "smoker", "standard"),
            "T0000017": ("A_PR_F", "nonsmoker", "preferred")}


def rows(path):
    with path.open(newline="") as file:
        yield from csv.DictReader(line for line in file if not line.startswith("#"))


def read_index(path, keys):
    if path is None:
        return {}
    out = {}
    for row in rows(path):
        key = tuple(row[k] for k in keys)
        if key in out:
            raise ValueError(f"{path}: duplicate {key}")
        out[key] = row
    return out


def write_csv(path, data):
    data = list(data)
    if data:
        cols = list(dict.fromkeys(k for row in data for k in row))
        with path.open("w", newline="") as file:
            writer = csv.DictWriter(file, cols, lineterminator="\n")
            writer.writeheader()
            writer.writerows(data)
    elif path.exists():
        path.unlink()


def numeric(row, field):
    value = row.get(field)
    return float(value) if value not in (None, "") else None


def flag(row, field):
    value = row.get(field)
    if value in (None, ""):
        return None
    if value.lower() not in {"1", "0", "true", "false", "y", "n"}:
        raise ValueError(f"Invalid Boolean {field}={value}")
    return value.lower() in {"1", "true", "y"}


def month_end(offset):
    y, m = divmod(CLOSE.year * 12 + CLOSE.month - 1 + offset, 12)
    return dt.date(y, m + 1, calendar.monthrange(y, m + 1)[1])


def elapsed(rec, date):
    d = dt.date.fromisoformat(rec["issue_date"])
    return 12 * (date.year - d.year) + date.month - d.month + 1


def select_records(original=False):
    term = {r["id"]: r for r in rows(START / "inforce/us_term.csv")}
    ul = {r["id"]: r for r in rows(START / "inforce/us_ulsg.csv")}
    cohort = []
    for n in T_IDS:
        r = term[f"T{n:07d}"]
        if not original and r["id"] in VARIANTS:
            i, sm, uw = VARIANTS[r["id"]]
            r = {**r, "id": i, "smoker": sm, "uw_class": uw}
        cohort.append(("term", r))
    cohort += [("ulsg", ul[f"U{n:07d}"]) for n in U_IDS]
    return {"typical": [("term", term["T0000000"])],
            "featured": [("term", term["T0000002"])],
            "ulsg": [("ulsg", ul["U0000000"])],
            "cohort": cohort}


class Tables:
    def __init__(self):
        self.q = {(r["sex"], r["smoker"], r["uw_class"], int(r["issue_age"]), int(r["policy_year"])): float(r["rate"])
                  for r in rows(TABLES / "USA_Mortality/2017_cso_loaded_anb.csv")}
        self.coi = {(int(r["issue_age"]), int(r["policy_year"])): float(r["rate"]) / 1000
                    for r in rows(START / "assumptions/universal_life_maximum_coi.csv")}
        self.ul_per_1000 = [.08]
        self.sc = {(int(r["issue_age"]), int(r["policy_year"])): float(r["rate"])
                   for r in rows(START / "assumptions/universal_life_surrender_charges.csv")}
        self.lapse = list(rows(TABLES / "USA_Lapse/vm20_npr_shock_lapse.csv"))
        yaml = (START / "assumptions/term.yaml").read_text()
        row = re.search(r"^  guaranteed_art_premium_per_1000:.*start_age: (\d+), rates: \[(.*?)\]", yaml, re.M)
        self.art_age = int(row[1])
        self.art = list(map(float, row[2].split(",")))
        self.art_fee = float(re.search(r"^  guaranteed_art_policy_fee_annual: (\d+)", yaml, re.M)[1])
        yields = {int(r["year"]): min(Decimal(r["moodys_12m"]), Decimal(r["moodys_36m"]))
                  for r in rows(START / "us/npr_reference_rates.csv")}
        self.rate = {}
        # VM-20 3.C.2.a/b, docs US statutory §5 NPR paragraph (Moody's, enhancement and cap).
        for j, (weight, seed) in enumerate(zip(("0.50", "0.45", "0.35"), ("0.035", "0.035", "0.0325"))):
            base = Decimal(seed)
            for year in range(2020, max(yields) + 2):
                if year > 2020:
                    R, W = yields[year - 1], Decimal(weight)
                    raw = Decimal(".03") + W * (min(R, Decimal(".09")) - Decimal(".03"))
                    raw += W / 2 * (max(R, Decimal(".09")) - Decimal(".09"))
                    raw = self.round(raw, ROUND_HALF_DOWN)
                    if abs(raw - base) >= Decimal(".005"):
                        base = raw
                enhanced = self.round(min(base + Decimal(".015"), base * Decimal("1.25")), ROUND_HALF_UP)
                self.rate[year, j] = (float(base), float(enhanced))

    @staticmethod
    def round(value, mode):
        step = Decimal(".0025")
        return (value / step).quantize(Decimal(1), rounding=mode) * step

    def rates(self, year, length):
        return self.rate[year, 0 if length <= 10 else 1 if length <= 20 else 2]

    def mortality(self, r, ns, composite):
        # VM-20 3.C.1.b/c: loaded 2017 CSO; elect S&U. Do not elect preferred class structure.
        sex, x = r["sex"], int(r["issue_age"])
        sm = "" if composite else {"nonsmoker": "NS", "smoker": "SM"}[r["smoker"]]
        # Match the explicitly keyed valuation table supplied for the reconciliation run.
        # VM-20 3.C.1: the election and certification condition are outside the model.
        uw = "" if composite else r["uw_class"]
        return [self.q[sex, sm, uw, x + max(i-25, 0), min(i+1, 26)]
                for i in range(ns)], sm or "composite"

    def shock(self, left, right, jump):
        # VM-20 3.C.3.b.vi; row conventions per table header.
        for row in self.lapse:
            a, b, c, d, lo, hi = (numeric(row, k) for k in list(row)[:-1])
            if (a < left and (b is None or left <= b) and c < right and (d is None or right <= d)
                    and (lo is None or lo <= jump) and (hi is None or jump < hi)):
                return float(row["shock_lapse"])
        return None


def death_discount(i):
    # VM-20 3.C.4 continuous death; docs §1 "each death benefit is valued × valuation rate / ln(1 + valuation rate)".
    return i / math.log1p(i) if i else 1.


def annual_pv(q, lapse, ben, endow, premium, i):
    """Conditional anniversary PV arrays with benefit paid before year-end lapse."""
    benefits, premiums = [0.] * (len(q) + 1), [0.] * (len(q) + 1)
    v = 1 / (1 + i)
    for y in reversed(range(len(q))):
        s = (1 - q[y]) * (1 - lapse[y])
        benefits[y] = v * (q[y] * ben[y] * death_discount(i) + (1 - q[y]) * endow[y] + s * benefits[y + 1])
        premiums[y] = premium[y] + v * s * premiums[y + 1]
    return benefits, premiums


class Term:
    def __init__(self, rec, tb, composite):
        self.rec = rec
        self.face = face = float(rec["face"])
        self.level = level = int(rec["coverage_years"])
        self.age = x = int(rec["issue_age"])
        self.n = n = int(rec["plt_to_age"]) - x if rec["plt_to_age"] else level
        if rec["rop"] != "N" or rec["graded"] != "N" or float(rec["face_growth"]):
            raise ValueError("The selected starter term contracts have level face and no ROP.")
        self.mode = mode = {"annual": 12, "monthly": 1, "quarterly": 3, "semiannual": 6}[rec["premium_mode"]]
        self.base, self.i = tb.rates(int(rec["issue_date"][:4]), n)
        self.q, self.sm = tb.mortality(rec, n, composite)
        gross = [float(rec["modal_premium"]) * 12 / mode if y < int(rec["pay_years"]) else 0.
                 for y in range(level)]
        gross += [tb.art[min(max(x + y - tb.art_age, 0), len(tb.art) - 1)] * face / 1000 + tb.art_fee
                  for y in range(level, n)]
        self.gross = gross
        lapse = [0.] * n
        periods = [(p, len(list(g))) for p, g in itertools.groupby(gross)]
        self.seg = seg = [0] * n
        cursor = 0
        for j, (p, duration) in enumerate(periods):
            for y in range(cursor, cursor + duration):
                seg[y] = j + 1
                # VM-20 3.C.3.b.i/v. Final payable premium implies no subsequent lapse for this NPR.
                lapse[y] = (.10 if duration < 5 else .06) if any(gross[y+1:]) else 0.
            if j + 1 < len(periods):
                next_p, next_duration = periods[j+1]
                if p and next_p > p:
                    shock = tb.shock(duration, next_duration, next_p / p - 1)
                    if shock is not None:
                        lapse[cursor + duration - 1] = shock
            cursor += duration
        self.lapse = lapse
        # VM-20 3.B.4.a/b and docs §5 Term: initial net premiums use adjusted gross scale and issue expense.
        adjusted = [p * (0 if y == 0 else .9 if y < 5 else 1) for y, p in enumerate(gross)]
        self.adjusted = adjusted
        self.b, a = annual_pv(self.q, lapse, [face] * n, [0.] * n, adjusted, self.i)
        target = self.b[0] + face * .0025
        self.k0 = k0 = target / a[0]
        self.k_pre = self.k_post = k0
        ratios = [(k0 * a[y+1] / self.b[y+1], y+1) for y, l in enumerate(lapse)
                  if l >= .25 and self.b[y+1] > 0]
        self.raw_shock_ratio, self.shock_year = max(ratios, default=(0., 0), key=lambda p: (p[0], -p[1]))
        if self.raw_shock_ratio > 1.35:
            # VM-20 3.B.4.a.i–iv sets one 135% cap, then restores issue equivalence before the break.
            cut = self.shock_year
            self.k_post = 1.35 * self.b[cut] / a[cut]
            survival = math.prod((1 - q) * (1 - l) / (1 + self.i) for q, l in zip(self.q[:cut], lapse[:cut]))
            post_pv = survival * a[cut]
            self.k_pre = (target - post_pv * self.k_post) / (a[0] - post_pv)
        self.net = [p * (self.k_post if y >= self.shock_year and self.shock_year else self.k_pre)
                    for y, p in enumerate(adjusted)]
        _, self.a = annual_pv(self.q, lapse, [face] * n, [0.] * n, self.net, self.i)

    def at(self, t, given):
        common = dict(interest_base=self.base, interest_rate=self.i, mortality_smoker=self.sm,
                      guarantee_years=self.n, level_years=self.level, shock_year=self.shock_year or "",
                      uncapped_shock_ratio=self.raw_shock_ratio, net_ratio_issue=self.k0,
                      net_ratio_before_shock=self.k_pre, net_ratio_after_shock=self.k_post)
        if t >= self.n * 12:
            return {**common, "coverage_active": False, "npr": 0., "due_deferred": 0.}
        y = max(0, (t + 11) // 12 - 1)
        m = t - 12 * y
        V0, V1 = self.b[y] - self.a[y], self.b[y+1] - self.a[y+1]
        # VM-20 3.B.3 and 2.A.1.c; docs §5 explicitly says the mean reserve.
        # The intermediate terminal reserves are each held at zero, not just the final mean.
        V0, V1 = max(0., V0), max(0., V1)
        deferred = (12 - ((m + self.mode - 1) // self.mode) * self.mode) / 12 * self.net[y]
        reserve = (V0 + self.net[y] + V1) / 2
        # VM-20 3.D.1: continue to test the floor to the applicable paid-to date.
        months_paid_to = numeric(given, "months_to_paid_to")
        if months_paid_to is None:
            months_paid_to = (12-m) if self.mode == 12 else (-m) % self.mode
        tabular_cost = self.face * self.q[y] * death_discount(self.i) / (1 + self.i)
        floor = tabular_cost * months_paid_to / 12
        return {**common, "coverage_active": t < self.n * 12, "q": self.q[y], "lapse": self.lapse[y],
                "period": self.seg[y], "gross_premium": self.gross[y], "adjusted_gross": self.adjusted[y],
                "net_premium": self.net[y], "pv_benefits_anniv": self.b[y], "pv_net_anniv": self.a[y],
                "terminal_before": V0, "terminal_after": V1, "mean_net_premium_addition": self.net[y]/2,
                "due_deferred": deferred, "before_floor": reserve, "coi_floor": floor,
                "coi_floor_half_year": tabular_cost / 2, "csv_floor": 0.,
                "npr": max(reserve, floor, 0.)}


def corridor(age):
    # IRC 7702(d); product overview §3.2 describes linear interpolation of the GPT table.
    factors = (2.50, 2.15, 1.85, 1.50, 1.30, 1.20, 1.15, 1.05, 1.)
    if age <= 40:
        return factors[0]
    if age >= 95:
        return 1.
    points = [(40, 2.50), (45, 2.15), (50, 1.85), (55, 1.50), (60, 1.30),
              (65, 1.20), (70, 1.15), (75, 1.05), (90, 1.05), (95, 1.)]
    for (a, f), (b, g) in itertools.pairwise(points):
        if a <= age <= b:
            return f + (g - f) * (age - a) / (b - a)
    raise ValueError(age)


class ULSG:
    def __init__(self, rec, tb, composite):
        self.rec, self.tb = rec, tb
        self.face = float(rec["face"])
        self.age = int(rec["issue_age"])
        self.n = n = 121 - self.age
        self.sg_n = g = 90 - self.age
        # The projection's planned premium stop is not a contractual prohibition
        # on GMP payments. The modeled guarantee permits premiums throughout.
        self.s = n
        self.v = g
        self.mode = {"annual": 12, "monthly": 1, "quarterly": 3, "semiannual": 6}[rec["premium_mode"]]
        self.planned = float(rec["modal_premium"])
        self.q, self.sm = tb.mortality(rec, n, composite)
        year = int(rec["issue_date"][:4])
        self.base, self.enh_life = tb.rates(year, n)
        self.base_sg, self.i_sg = tb.rates(year, n)
        self.guaranteed_i = .02
        self.sg_premium = 2400.
        self.load = .10
        self.fixed = [12 * (12 + per1000 * self.face / 1000) for per1000 in tb.ul_per_1000]
        self.pct_av = .0025
        self.credit = 1 + self.guaranteed_i
        self.coi = [tb.coi[self.age, y+1] if y < 4 else tb.coi[min(self.age+y-3, 117), 4]
                    for y in range(n)]
        self.corr = [corridor(self.age+y) for y in range(n)]
        # VM-20 3.B.5.d.i/iv and documented Model 585 arithmetic: solve
        # an annual guaranteed fund to the policy's endowment face.
        lo, hi = 0., self.face
        for unused in range(60):
            p = (lo + hi) / 2
            if self.fund(p)[-1] < self.face:
                lo = p
            else:
                hi = p
        self.level = (lo + hi) / 2
        self.required = self.fund(self.level)
        self.ratio = self.benefits(0, 0.) / (self.annuity(0, n, self.base, 0.) * self.level)
        # VM-20 3.B.5.c.i.2 and .ii.3: death-only NSP on the specified-premium guarantee.
        self.sg_ratio = (self.nsp(0, .01, 0.) / (self.annuity(0, g, self.i_sg, .01) * self.sg_premium)
                         if g > 0 else 0.)

    def db(self, y, av):
        return max(max(self.face, av) if self.rec["db_option"] == "A" else self.face + max(0., av),
                   av * self.corr[y])

    def sc(self, y):
        charge_face = float(self.rec["surrender_charge_face"] or self.face)
        return self.tb.sc.get((self.age, y+1), 0.) * charge_face / 1000

    def roll(self, y, av, annual):
        # VM-20 3.B.5.d.i and v, Model 585 Appendix A. Annual maximum costs
        # and minimum credit are applied in lieu of the projection basis.
        cash = av + annual * (1-self.load) - self.fixed[min(y, len(self.fixed)-1)]
        cash -= self.pct_av * max(cash, 0.)
        q = min(self.coi[y], 1.)
        corridor_db = self.corr[y] * av
        def level(db):
            if q >= 1 or cash * self.credit >= db:
                return cash * self.credit
            return (cash - q*(db/self.credit-cash)/(1-q)) * self.credit
        if self.rec["db_option"] == "A":
            return level(max(self.face, corridor_db))
        increased = cash * self.credit - q * self.face
        return min(increased, level(corridor_db)) if corridor_db > self.face + max(0., increased) else increased

    def fund(self, annual):
        av = [0.]
        for y in range(self.n):
            av.append(self.roll(y, av[-1], annual))
        return av

    def benefits(self, y, av):
        wt, pv = 1., 0.
        v = 1 / (1 + self.base)
        for yr in range(y, self.n):
            av = self.roll(yr, av, self.level)
            pv += wt * self.q[yr] * v * death_discount(self.base) * self.db(yr, av)
            wt *= v * (1-self.q[yr])
        return pv + wt*av

    def nsp(self, y, lapse, av):
        wt, pv = 1., 0.
        v = 1 / (1 + self.i_sg)
        for yr in range(y, self.sg_n):
            db = self.face
            if self.rec["db_option"] != "A":
                av = max(0., self.roll(yr, av, self.sg_premium))
                db = self.db(yr, av)
            pv += wt * self.q[yr] * v * death_discount(self.i_sg) * db
            wt *= v * (1-self.q[yr]) * (1-lapse)
        return pv

    def annual_non_sg(self, yr, av):
        if yr >= self.n:
            return 0., 0., 0., 0., 1., 0.
        e, f = max(av, 0.), self.required[yr]
        r = min(1., e / f) if f > 0 else 1.
        B = self.benefits(yr, max(e, f))
        A = self.annuity(12*yr, self.s, self.base, 0.) * self.level * self.ratio
        E = self.exp_balance(12*yr, self.level, self.ratio, self.s, self.base, 0., 0.)
        return f, B, A, E, r, max(0., r*(B-A-E))

    def annuity(self, start, end, rate, lapse):
        # VM-20 3.B.5.c.i.3 / 3.B.5.d.iii; future premium anniversaries only.
        if start >= end * 12:
            return 0.
        wt, pv = 1., 0.
        y, m = divmod(start, 12)
        if m:
            rem = 12 - m
            wt = (1 - self.q[y]) / (1 - m * self.q[y] / 12) * (1 - lapse) / ((1 + rate) ** (rem / 12))
            y += 1
        for yy in range(y, end):
            pv += wt
            wt *= (1 - self.q[yy]) * (1 - lapse) / (1 + rate)
        return pv

    def exp_balance(self, t, level, ratio, pay, rate, lapse, issue_lapse):
        # VM-20 3.B.5.c.i.3 and 3.B.5.d.iii, including fractional-year guidance.
        T = (t + 11) // 12
        if T >= pay:
            return 0.
        C = sum(1 / self.annuity(w * 12, pay, rate, lapse) for w in range(1, min(T, 5)))
        val = ratio * self.annuity(T*12, pay, rate, lapse) * (
            (level + .0025 * self.face) / self.annuity(0, pay, rate, issue_lapse) + .10 * level * C)
        rem = T * 12 - t
        if rem:
            y, m = divmod(t, 12)
            val *= (1 - self.q[y]) / (1 - m * self.q[y] / 12) * (1 - lapse) / ((1 + rate) ** (rem/12))
        return val

    def at(self, t, given):
        common = dict(interest_base=self.base, interest_rate=self.i_sg, interest_base_guarantee=self.base_sg,
                      mortality_smoker=self.sm, guarantee_years=self.sg_n, coverage_years=self.n,
                      level_premium_without_sg=self.level, ratio_without_sg=self.ratio,
                      level_premium_sg=self.sg_premium, ratio_sg=self.sg_ratio, due_deferred=0.)
        if t >= 12*self.n or numeric(given, "policy_count") == 0:
            return {**common, "coverage_active": False, "npr": 0., "ul_status": "ended"}
        av = numeric(given, "account_value")
        if av is None:
            return {**common, "ul_status": "need_account_value"}
        y, m = divmod(t, 12)
        e = max(av, 0.)
        # VM-20 3.B.5.d, using the documented Model 585 month-end convention.
        a = self.annual_non_sg(y, av)
        b = self.annual_non_sg(y+1, av) if m else a
        f, B, A, E, r, nonsg = ((1-m/12)*z + m/12*w for z,w in zip(a,b))
        # VM-20 3.D.2 and docs NPR floors; product overview §3 sets next-month surrender charge.
        csv_floor = numeric(given, "cash_surrender_value")
        if csv_floor is None:
            csv_floor = max(av - self.sc(y), 0.)
        coi_floor = self.q[y] / 12 * max((self.face if self.rec["db_option"] == "A" else self.db(y, e)) - e, 0.)
        detail = {**common, "coverage_active": True, "q": self.q[y], "account_value": av,
                  "required_fund": f, "funding_without_sg": r, "pv_benefits_without_sg": B,
                  "pv_net_without_sg": A, "expense_without_sg": E, "candidate_without_sg": nonsg,
                  "coi_floor": coi_floor, "csv_floor": csv_floor}
        active = flag(given, "guarantee_active")
        if t >= 12*self.sg_n or active is False:
            return {**detail, "ul_status": "no_guarantee", "npr": max(nonsg, coi_floor, csv_floor)}
        asg = numeric(given, "asg")
        ffsg = numeric(given, "ffsg")
        lsg = numeric(given, "lsg")
        if asg is None:
            asg = numeric(given, "cumulative_premiums")
            observed_due = numeric(given, "guarantee_minimum_due")
            if asg is not None and observed_due is not None:
                asg += self.sg_premium*t/12 - observed_due
        if asg is None:
            return {**detail, "ul_status": "need_guarantee_funding"}
        approx = ffsg is None or lsg is None
        ffsg = self.sg_n * self.sg_premium if ffsg is None else ffsg
        lsg = math.ceil(t / 12) * self.sg_premium if lsg is None else lsg
        # VM-20 3.C.3.c and 3.B.5.c.ii.
        R = min(1., max(0., (ffsg - asg) / (ffsg - lsg))) if ffsg > lsg else (1. if asg < ffsg else 0.)
        sg_r = min(1., max(av, 0.) / f) if f > 0. else 1.
        lapse = R * .01 + (1 - R) * .005 * sg_r
        nsp = (1-m/12)*self.nsp(y,lapse,av) + m/12*self.nsp(y+1,lapse,av)
        T = y + (m > 0)
        E_sg = self.exp_balance(12*T, self.sg_premium, self.sg_ratio, self.v, self.i_sg, .01, .01)
        if m:
            E_sg *= ((1 - self.q[y]) * (1-lapse) / (1+self.i_sg)) ** (1-m/12)
        sg = min(asg / ffsg, 1.) * nsp - E_sg if ffsg else -E_sg
        return {**detail, "ul_status": "assumed_contract_funding" if approx else "supplied_contract_funding",
                "asg": asg, "ffsg": ffsg, "lsg": lsg, "funding_sg": min(asg/ffsg, 1.) if ffsg else 0.,
                "lapse_sg": lapse, "nsp_sg": nsp, "expense_sg": E_sg, "candidate_sg": sg,
                "npr": max(sg, nonsg, coi_floor, csv_floor)}


def given_months(path, product, rec, t0):
    result = {}
    if path is not None:
        base = path / ("term_nonreserve" if product == "term" else "ul_nonreserve")
        opening = base / "opening_nonreserve.csv"
        if opening.exists():
            g = read_index(opening, ("id",)).get((rec["id"],), {})
            if g:
                result[0] = {"policy_count": g["policy_count"]}
                if product == "ulsg":
                    result[0].update(account_value=g["account_value_per_policy"],
                                     cash_surrender_value=numeric(g, "opening_cash_value_total") / numeric(g, "policy_count"),
                                     guarantee_active="1" if g.get("sg_status") == "active" else
                                     "0" if g.get("sg_status") == "lost" else "")
        projected = base / f'{rec["id"]}_cashflows.csv'
        if projected.exists():
            for g in rows(projected):
                cnt, mon = numeric(g, "inforce_eom"), int(g["month"])
                raw_count = g["inforce_eom"]
                # Avoid treating rounded sub-1e-10 counts with yet-nonzero AV as exact deaths.
                if product == "ulsg" and mon == HORIZON and cnt and numeric(g, "inforce_bom") is not None:
                    # Policy summary rounds end in-force to six decimals. The detail's
                    # remaining lives retain ten places, consistent with prior month-ends.
                    cnt = numeric(g, "inforce_bom") - sum(numeric(g, key) or 0. for key in
                        ("deaths", "lapses", "maturity_count", "expiries"))
                    raw_count = str(cnt)
                if product == "ulsg" and not cnt and numeric(g, "account_value_eom"):
                    raw_count = ""
                v = {"policy_count": raw_count, "cash_surrender_value": g["cash_value_per_policy_eom"]}
                if product == "ulsg":
                    v.update(account_value=numeric(g, "account_value_eom") / cnt if cnt else "",
                             cumulative_premiums=g["sg_spec_premiums_paid"], guarantee_minimum_due=g["sg_spec_minimum_due"],
                             guarantee_active="1" if numeric(g, "sg_spec_pass") else "0")
                result[mon] = v
    opening = result.setdefault(0, {"policy_count": rec["policy_count"]})
    if product == "ulsg":
        # Product overview §2: where absent, opening guarantee premium state is rebuilt from issue
        # on the scheduled premiums. Use supplied lost flag over a generated status.
        opening.setdefault("account_value", rec["account_value"])
        mode = {"annual": 12, "monthly": 1, "quarterly": 3, "semiannual": 6}[rec["premium_mode"]]
        planned = float(rec["modal_premium"])
        opening["cumulative_premiums"] = ((t0 + mode - 1) // mode) * planned
        if opening["cumulative_premiums"] < 200*t0:
            # A label inherited from the in-force file cannot reinstate an
            # underfunded specified guarantee without contractual catch-up.
            opening["guarantee_active"] = "0"
        elif not opening.get("guarantee_active"):
            holds = all(((m+mode-1)//mode)*planned >= 200*m for m in range(1, t0+1))
            opening["guarantee_active"] = "1" if holds else "0"
    return result


def det_result(models, t_values, quantities, group, pe):
    # VM-20 6.B.1 and 6.B.2; docs §5 bars term, material ULSG, or ULSG that fails SET.
    if any(isinstance(obj, Term) for obj in models):
        return {"det_pass": False, "det_status": "term_ineligible"}
    mat, stoch = flag(group, "material"), flag(group, "set_pass")
    if mat is True:
        return {"det_pass": False, "det_status": "material_guarantee"}
    if stoch is False:
        return {"det_pass": False, "det_status": "set_not_passed"}
    if mat is None or stoch is None:
        return {"det_status": "need_materiality_or_set"}
    # 6.B.2.b only accepts a qualified actuary's certification for the specified converted business.
    if flag(group, "certified"):
        return {"det_pass": True, "det_status": "certified_input"}
    pgross = cso = pe_pv = 0.
    missing_pe = False
    entries = []
    for obj, t, count in zip(models, t_values, quantities):
        if t >= obj.n * 12 or not count:
            continue
        # VM-20 6.B.5.b,d and 6.B.6.a. Future premiums counted from the next due date.
        # In the absence of a specified contractual premium use the level funding requirement.
        year = (t + 11) // 12
        n = max(obj.s - year, 0)
        gross = numeric(group, "contract_annual_gross")
        if gross is None and obj.planned:
            gross_years = max(0, min(obj.s, int(obj.rec["pay_years"])) - year)
            pgross += gross_years * obj.planned * 12 / obj.mode * count
        else:
            pgross += n * (obj.level if gross is None else gross) * count
        original = obj.q
        actual_q = pe.get(obj.rec["id"], {})
        complete = all(y in actual_q for y in range(obj.n))
        missing_pe |= not complete
        q = [actual_q.get(y, d) for y, d in enumerate(original)]
        def claims(qx):
            wt, B = 1., 0.
            yr, fraction = divmod(t, 12)
            av = obj.required[yr]
            vv = 1 / (1 + obj.base)
            for y in range(yr, obj.n):
                share = (12-fraction)/12 if y == yr else 1.
                qpart = qx[y]*share / (1-(1-share)*qx[y])
                av = obj.roll(y, av, obj.level)
                B += wt * vv**share * qpart * death_discount((1+obj.base)**share-1) * obj.db(y,av)
                wt *= vv**share*(1-qpart)
            return B
        cso += claims(original) * count
        if complete:
            pe_pv += claims(q) * count
        entries.append((obj, q, year, n, count))
    # 6.B.5.d decides at group level. Recompute the issue net premium ratios when PE is higher.
    use_pe = not missing_pe and pe_pv > cso
    pnet = 0.
    for obj, q, year, n, count in entries:
        ratio = obj.ratio
        if use_pe:
            original = obj.q
            obj.q = q
            try:
                B = obj.benefits(0, 0.)
                A = obj.level * obj.annuity(0, obj.s, obj.base, 0.)
            finally:
                obj.q = original
            ratio = B / A
        sg_years = max(0, obj.sg_n - year)
        sg_net = 0.
        if sg_years:
            original = obj.q
            try:
                if use_pe:
                    obj.q = q
                sg_net = obj.nsp(0, 0., 0.) / obj.annuity(0, obj.sg_n, obj.i_sg, 0.)
            finally:
                obj.q = original
        no_sg_net = obj.level * ratio
        # Docs §5 DET gives total future VNP without choosing one ULSG leg.
        # The comparison uses the larger per year while both legs are possible.
        pnet += count * ((n - sg_years) * no_sg_net + sg_years * max(no_sg_net, sg_net))
    result = {"det_gross": pgross, "det_net": pnet, "det_pv_death_cso": cso,
              "det_status": "cso_only_need_pe" if missing_pe else "computed"}
    if not missing_pe:
        result.update(det_pass=pnet <= pgross, det_pv_death_pe=pe_pv, det_used_pe=use_pe)
    return result


def minimum_result(category, group, det, npr, dd):
    # VM-20 2.A.1 and 2.A.2; docs §5 Minimum rows larger modeled reserve, excess and sum.
    dr, sr = numeric(group, "dr"), numeric(group, "sr")
    result = {"dr_given": dr, "sr_given": sr}
    if npr is None or dd is None:
        return {**result, "minimum_status": "need_policy_npr_or_deferred"}
    if dr is None and sr is None and category == "ulsg" and det.get("det_pass") is True:
        return {**result, "minimum_status": "npr_only", "minimum": npr, "excess": 0.}
    if dr is None or (flag(group, "set_pass") is not True and sr is None):
        return {**result, "minimum_status": "need_modeled_reserves"}
    modeled = max(x for x in (dr, sr) if x is not None)
    excess = max(0., modeled - (npr - dd))
    return {**result, "minimum_status": "computed", "excess": excess,
            "modeled_candidate": modeled, "minimum": npr + excess}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--projections", type=Path)
    parser.add_argument("--policy-given", type=Path)
    parser.add_argument("--groups", type=Path)
    parser.add_argument("--pe", type=Path)
    parser.add_argument("--output", type=Path, default=HERE)
    parser.add_argument("--original-cohort", action="store_true")
    parser.add_argument("--composite", action="store_true")
    parser.add_argument("--export-inforce", type=Path)
    parser.add_argument("--no-ceded", action="store_true", help="Run a fixture with no ceded treaties.")
    args = parser.parse_args()
    cases = select_records(args.original_cohort)
    if args.export_inforce:
        args.export_inforce.mkdir(parents=True, exist_ok=True)
        for case, recs in cases.items():
            for product in ("term", "ulsg"):
                write_csv(args.export_inforce / f"{case}_{product}.csv", (r for p, r in recs if p == product))
        return
    args.output.mkdir(parents=True, exist_ok=True)
    tb = Tables()
    policy_given = read_index(args.policy_given, ("id", "month"))
    groups = read_index(args.groups, ("group", "month", "side"))
    pe = {}
    if args.pe:
        for row in rows(args.pe):
            pe.setdefault(row["id"], {})[int(row["policy_year"]) - 1] = float(row["q"])
    calc, detail, results = {}, {}, {}
    for case, recs in cases.items():
        results[case] = []
        for p, r in recs:
            obj = (Term if p == "term" else ULSG)(r, tb, args.composite)
            calc[r["id"]] = obj
            t0 = elapsed(r, CLOSE)
            projected = given_months(args.projections, p, r, t0)
            for month in range(1 if case == "cohort" else HORIZON + 1):
                date = month_end(month)
                given = dict(projected.get(month, {}))
                given.update({k: v for k, v in policy_given.get((r["id"], str(month)), {}).items() if v})
                value = obj.at(t0+month, given)
                count = numeric(given, "policy_count")
                npr = value.get("npr")
                reins = numeric(given, "ceded_npr_credit")
                if reins is None and (args.no_ceded or p == "ulsg" or obj.face <= 200000 or npr == 0.):
                    reins = 0.
                out = {"id": r["id"], "month": month, "date": str(date), "category": p, "plan": r["plan_code"],
                       "issue_date": r["issue_date"], "issue_age": r["issue_age"], "sex": r["sex"],
                       "smoker": r["smoker"], "risk_class": r["uw_class"], "elapsed": t0 + month,
                       "mortality_table": "2017 CSO loaded S&U ANB", "policy_count": count, **value,
                       "ceded_npr_credit": reins, "net_npr": npr - reins if npr is not None and reins is not None else None}
                results[case].append(out)
                detail[r["id"], month] = out
    for case, output in results.items():
        write_csv(args.output / f"{case}.csv", output)
    schedules = []
    for id_, obj in calc.items():
        for y, q in enumerate(obj.q):
            row = {"id": id_, "policy_year": y+1, "attained_age": int(obj.rec["issue_age"])+y, "q": q}
            if isinstance(obj, Term):
                row.update(period=obj.seg[y], lapse=obj.lapse[y], gross_premium=obj.gross[y],
                           adjusted_gross=obj.adjusted[y], net_premium=obj.net[y],
                           terminal_open=max(0., obj.b[y]-obj.a[y]), terminal_close=max(0., obj.b[y+1]-obj.a[y+1]))
            else:
                row.update(guaranteed_coi=obj.coi[y], guarantee_period=y < obj.sg_n,
                           gross_premium=obj.level if y < obj.s else 0.,
                           net_premium=obj.ratio*obj.level if y < obj.s else 0.,
                           level_gross_sg=obj.sg_premium if y < obj.v else 0.,
                           level_net_sg=obj.sg_ratio*obj.sg_premium if y < obj.v else 0.,
                           required_fund=obj.required[y])
            schedules.append(row)
    write_csv(args.output / "annual_schedule.csv", schedules)
    group_outputs, allocation = [], []
    if not groups:
        groups = {(r["id"], "0", "direct"): {"member_ids": r["id"], "material": "1"} for r in results["cohort"]}
        groups.update({(r[0]["id"], "0", "direct"): {"member_ids": r[0]["id"], "material": "1"}
                       for case, r in results.items() if case != "cohort"})
    for (name, month, side), group in groups.items():
        ids = group["member_ids"].split("|")
        mon = int(month)
        vals = [detail[i, mon] for i in ids]
        objs = [calc[i] for i in ids]
        categories = {v["category"] for v in vals}
        if len(categories) != 1:
            raise ValueError(f"{name}: supply homogeneous group/category rows")
        category = next(iter(categories))
        quantities = [v["policy_count"] for v in vals]
        out = {"group": name, "month": mon, "side": side, "category": category, "members": "|".join(ids)}
        if any(q is None for q in quantities):
            group_outputs.append({**out, "minimum_status": "need_policy_counts"})
            continue
        det = det_result(objs, [r["elapsed"] for r in vals], quantities, group, pe)
        basis = [v.get("npr" if side == "direct" else "net_npr") for v in vals]
        npr = sum(p*q for p, q in zip(basis, quantities)) if all(p is not None for p in basis) else None
        dd = sum(v["due_deferred"]*q for v, q in zip(vals, quantities))
        minimum = minimum_result(category, group, det, npr, dd)
        group_outputs.append({**out, **det, "npr_group": npr, "due_deferred_group": dd, **minimum})
        if minimum.get("minimum") is not None and npr is not None:
            for i, p, q in zip(ids, basis, quantities):
                # VM-20 2.C; docs §5 uses each contributing group's minimum-NPR allocation.
                amt = p * q
                excess = minimum["excess"] * amt / npr if npr else 0.
                allocation.append({**out, "id": i, "aggregate_policy_npr": amt,
                                   "allocated_excess": excess, "allocated_reserve": amt + excess if npr else None})
    write_csv(args.output / "groups.csv", group_outputs)
    write_csv(args.output / "allocation.csv", allocation)


if __name__ == "__main__":
    main()
