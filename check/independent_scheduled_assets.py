"""Independent check of the scheduled asset shapes: sinking funds, principal schedules, par calls
and level-payment mortgage loans (AM2d; assets/sinks.go, calls.go, mortgage.go, events.go), and
mortgage prepayment and its penalties, balloon extension and the structured windows (AM4d;
assets/prepayment.go, extension.go, structured.go).

Runs the engine on the frozen model testdata/assets_scheduled/projection.yaml (a short whole life
line and the scheduled pool, testdata/financials_assets_scheduled.yaml's statements on it) in its
three scenarios (1 base, 2 rates down, 3 rates up), four ways:

  hold    portfolio scheduled (defaults by haircut), strategy none: held to maturity
  supplied_accrual   hold, with 5 and 12.5 of accrued interest supplied on two scheduled bonds
  par     portfolio scheduled_par (defaults by par decrement), strategy none
  fixed   portfolio scheduled_par, strategy fixed: invest_new_money keeping new money in cash and
          selling pro rata below a cash floor (the engine sells only under par decrement)

and rebuilds, from the holdings files through their layouts, the portfolio and strategy files,
the scenario curves and the liability cash flows (ALL's net_cash_flow, as independent_assets.py),
month by month and with the method as the AM1a, AM1b, AM1c, AM2a, AM2b, AM2c, AM3a, AM3b and AM3c
specs and the assets/*.go comments write it:

  - each holding's schedule: sink dates (sink_start_date plus whole multiples of 12 /
    sink_frequency months before maturity, those on or before the valuation date past), amounts
    (original_par_share × original_par), the cap at the par left and the schedule's early end;
    principal schedule rows; the level payment on the current par over the amortising payments
    left (the interest-only period, the balloon, a fully amortising loan); a floating loan's
    payment re-solved at each reset, valued on the payment as last re-solved at forward coupons;
  - the prepayment vector (AM2a): on each payment but the last, outside lockout (a payment on or
    before lockout_end_date) and never under defeasance, the share 1 − (1 − CPR_y)^(step/12) of
    the par left after the scheduled principal, CPR_y the prepayment.cpr rule's value for the
    loan year (year 1 the 12 months from origination_date, the list's last value carrying
    forward); its penalty on the prepaid par: step_down at the mortgage_penalties rate in effect
    at the payment date, yield maintenance max(0, Q Σ (c − y)/12 β (1 + y)^−(u−t)/12) with y the
    scenario rate at the remaining term and β the scheduled balance; penalties received (× the
    haircut's survival) in net investment income, outside the book yield and the market spread;
  - the window schedules (AM2c, AM3b, AM3c): payment dates back from window_end_date, those on or
    after window_start_date (a window in progress keeps the dates left) and after a CLO's
    reinvestment_end_date, straight-line on the current par; an expected call date's payment
    repays the rest; a card ABS with no start is a bullet at the window end; wac as fixed;
  - the balloon extension (AM2b, AM3a), once, at the final principal month T: when the scenario
    rate at the refinance term (blank: the loan's original term in whole years; 10 years for a
    CMBS) plus the calibrated spread less the period coupon reaches the trigger, share × the
    balloon (the par left after T's scheduled level-payment principal; a window's whole par)
    extends to T + months: the level payment continued (the amortising payments left counting
    down) or straight-line on the payment dates after T, the prepayment continued at its loan
    years, the fixed book yield coupon / 12, valued on the new schedule;
  - the book yield of a fixed holding solved on its schedule by bisection (the prepayment
    included), the book value roll, the balance-weighted amortisation of a floating holding; the
    market spread solved on the schedule at the valuation date, and the market value every month;
    where opening accrued interest is supplied, spread the unpaid portion of the first contractual
    coupon over the remaining months, applying it to each month's outstanding par;
  - the call test in each coupon month on or after call_date's month (clean value at the curve
    plus the spread against call_price × par × (1 + calls.threshold)), the call cash and gain;
  - defaults by haircut and by par decrement; the pro rata sales (a sold share scales what is
    left of each schedule);

and compares every column of asset_cashflows.csv's totals (prepayment, the book and market value
by class), every row of asset_holdings_eoy.csv and asset_trades.csv, alm_metrics.csv at two year
ends (PV, durations, convexity, key rates, cash flow gaps of the remaining scheduled flows), and
the statements' net investment income (income_statement_monthly.csv, ALL's investment_income),
which must include the penalties. AM4a's columns (asset_cashflows.csv's scheduled_principal,
called_principal, prepayment_penalties, call_gains, extended_principal, extended_balance_eom;
asset_holdings_eoy.csv's shape, final_principal_date, wal_years, extended) are rebuilt too and
compared when the files have them; until AM4a writes them the run says they were not compared.

It also checks the shapes do what the specs say they do on these inputs: C1 is called in the
rate-down scenario only; the sink cap ends S2's schedule on the date the run log's note gives;
the make-whole bond loads with its note; M5 prepays from the payment after its lockout; M6's
yield maintenance is more in the rate-down scenario than in the rate-up one and floored at 0
there; M7 (defeasance) never prepays and loads with its note; M8 and W2 extend in the rate-up
scenario only; W3 pays no principal through its reinvestment period and is repaid at its expected
call; W5 (card) pays once; the WAC and card notes are in the run log; and W6 alone is on the
load report's yellow line.

Tolerance: relative 1e-8 on balances and flows, 1e-6 on market values and the analytics, on top
of half a unit in the sixth decimal the output files are written to (5e-7: a default loss of
3.265601 cannot be compared closer than its last digit).

Usage, from the repo root: python3 check/independent_scheduled_assets.py ."""
import copy, csv, math, os, shutil, subprocess, sys
from pathlib import Path
import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.assets import (Curve, add_months, alm_metrics, date, month_of, read_curves, rows,  # noqa: E402
                         solve_decreasing, tenor_months)

root, MODEL = model_paths()
DIR = f"{MODEL}/assets_scheduled"
SCENARIOS = (1, 2, 3)
TOL_FLOW, TOL_VALUE = 1e-8, 1e-6
PRINTED = 5e-7  # half a unit in the sixth decimal the files are written to
VALUE_KEYS = {"market_value_eom", "unrealised_gains", "market_value", "sales_proceeds", "realised_gains", "price", "proceeds",
              "realised_gain", "earned_rate", "call_gains"}
# AM4a's columns: rebuilt always, compared when the engine writes them.
AM4A_FLOWS = ("scheduled_principal", "called_principal", "prepayment_penalties", "call_gains", "extended_principal", "extended_balance_eom")
AM4A_HOLDINGS = ("shape", "final_principal_date", "wal_years", "extended")
EXTENSION_TOL = 1e-12  # assets/extension.go's extensionTol


# ---------------------------------------------------------------- inputs

def through_layout(csv_path, layout_path):
    """A holdings file's rows as {field: text}, each field (and attribute) read from the column its
    layout names."""
    lay = yaml.safe_load(open(layout_path))
    fields = dict(lay["fields"], **(lay.get("attributes") or {}))
    return [{f: r.get(spec["column"], "") or "" for f, spec in fields.items()} for r in rows(csv_path)]


def merged(path):
    """A YAML file with its extends chain merged under it (mappings key by key)."""
    doc = yaml.safe_load(open(path))
    base = doc.pop("extends", None)
    if base is None:
        return doc

    def merge(a, b):
        out = dict(a)
        for k, v in b.items():
            out[k] = merge(a[k], v) if isinstance(v, dict) and isinstance(a.get(k), dict) else v
        return out
    return merge(merged(os.path.join(os.path.dirname(path), base)), doc)


def merge_keys(a, b):
    """b's keys over a's, mappings key by key."""
    out = dict(a)
    for k, v in b.items():
        out[k] = merge_keys(a[k], v) if isinstance(v, dict) and isinstance(a.get(k), dict) else v
    return out


def class_file(portfolio):
    """The one assumptions file every class of the model's portfolio names."""
    p = next(p for p in yaml.safe_load(open(f"{DIR}/projection.yaml"))["asset_portfolios"] if p["name"] == portfolio)
    got = {c["assumptions"] for c in p["classes"]}
    if len(got) != 1:
        sys.exit(f"FAIL: portfolio {portfolio}'s classes name {sorted(got)}: this check reads one class file")
    return got.pop()


def rule(rules, rating):
    """A holding rule's value for a rating: one number, or the first rule matching."""
    if not isinstance(rules, list):
        return rules
    for r in rules:
        want = r.get("rating")
        if want is None or rating == want or isinstance(want, list) and rating in want:
            return r["value"]
    raise ValueError(f"no rule for rating {rating}")


def holding_rule(rules, a):
    """The value of the first holding rule matching asset a on every key it gives (kind, rating,
    sector, the check_group attribute), a bare value matching every holding; None when none does."""
    if rules is None:
        return None
    if not isinstance(rules, list):
        return rules
    have = dict(kind=a.kind, rating=a.rating, sector=a.cls, check_group=a.group)
    for r in rules:
        if all(have.get(k) == v or isinstance(v, list) and have.get(k) in v for k, v in r.items() if k != "value"):
            return r["value"]
    return None


# ---------------------------------------------------------------- holdings

class Asset:
    """One holding: its coupon (payment) months, period rates, expected principal schedule
    (shares of the par outstanding at the start of each month repaid at its end, months 1 … the
    maturity month) and prepayment vector, book yield, market spread, call prices, extension
    rule. A holding's extension replaces its Asset with an extended copy (extended_to)."""

    def __init__(self, r, val, kind):
        self.id, self.kind, self.rating = r["asset_id"], kind, r.get("rating", "")
        self.mortgage, self.structured = kind == "mortgages", kind == "structured"
        self.group = r.get("check_group", "")
        self.cls = "mortgage" if self.mortgage else r["structure"] if self.structured else (r.get("asset_class") or "other")
        self.floating = r["coupon_type"] == "float"
        self.par0, self.book0, self.mv0 = float(r["par"]), float(r["book_value"]), float(r["market_value"])
        self.coupon = float(r["coupon_rate"])
        self.freq = int(r["payment_frequency"] if self.mortgage else r["frequency"])
        self.step = 12 // self.freq
        self.maturity = date(r["window_end_date"] if self.structured else r["maturity_date"])
        self.val = val
        self.floor = self.cap = None
        if self.floating:
            self.index, self.margin = tenor_months(r["index"]), float(r["spread"])
            self.floor = float(r["floor"]) if r.get("floor") else None
            self.cap = float(r["cap"]) if r.get("cap") else None
        self.coupons, k = [], 0
        while add_months(self.maturity, -k * self.step) > val:
            self.coupons.insert(0, month_of(val, add_months(self.maturity, -k * self.step)))
            k += 1
        self.mat = self.coupons[-1]
        elapsed = min(max(self.step - self.coupons[0], 0), self.step - 1)  # whole months since the last coupon
        self.accrued0 = self.par0 * self.coupon / 12 * elapsed
        self.first_rate = None
        if r.get("accrued_interest"):
            self.accrued0 = float(r["accrued_interest"])
            remaining = self.par0 * self.coupon / self.freq - self.accrued0
            self.first_rate = 12 * remaining / (self.coupons[0] * self.par0)
        self.sinks, self.regular, self.calls, self.N = None, False, None, None
        self.steps, self.penalty, self.lockout, self.orig = [], "none", None, None
        if self.kind == "bonds" and r.get("sink_start_date"):
            amount = float(r["sink_amount"])
            if r.get("sink_basis") == "original_par_share":
                amount *= float(r["original_par"])
            start, every = date(r["sink_start_date"]), 12 // int(r["sink_frequency"])
            self.sinks, self.regular, k = [], True, 0
            while add_months(start, k * every) < self.maturity:
                self.sinks.append((add_months(start, k * every), amount))
                k += 1
        if self.kind == "bonds" and r.get("call_date"):
            self.calls = [(date(r["call_date"]), float(r["call_price"]))]
        if self.mortgage:
            self.orig = date(r["origination_date"])
            self.lockout = date(r["lockout_end_date"]) if r.get("lockout_end_date") else None
            self.penalty = r.get("penalty_type") or "none"
            self.plan(r)
        if self.structured:
            self.window(r)

    def bounded(self, rate):
        if self.floor is not None:
            rate = max(rate, self.floor)
        if self.cap is not None:
            rate = min(rate, self.cap)
        return rate

    def date_of(self, j):
        """Payment j's date: back from the maturity (or window end) at the payment step."""
        return add_months(self.maturity, -(len(self.coupons) - 1 - j) * self.step)

    # ---- the schedule

    def sink_schedule(self):
        """The sinks as shares by month: past dates skipped, the month's amounts added, each capped at
        the par left; all of par repaid ends the schedule there. Returns (shares or None, the end
        date when a regular sinking fund's sinks would repay more than par)."""
        out, s, capped = self.par0, [0.0] * self.mat, None
        future = [(d, a) for d, a in sorted(self.sinks) if d > self.val]
        if not future:
            return None, None
        i = 0
        while i < len(future):
            m = month_of(self.val, future[i][0])
            amt = 0.0
            while i < len(future) and month_of(self.val, future[i][0]) == m:
                amt += future[i][1]
                i += 1
            a = min(amt, out)
            if out - a <= 1e-12 * self.par0:
                s[m - 1] = 1.0
                if self.regular and (i < len(future) or amt > out):
                    capped = future[i - 1][0]
                return s, capped
            s[m - 1] = a / out
            out -= a
        s[-1] = 1.0
        return s, capped

    def plan(self, r):
        """A mortgage's amortising payments left at each future payment: 0 in the interest-only
        period (a payment on or before origination + io_months, or an interest-only loan), else the
        amortisation term's payments less those made since the end of the interest-only period."""
        total = int(r["amortization_months"]) // self.step
        io_end = add_months(self.orig, int(r["io_months"] or 0))
        dates = []  # the payment grid back from maturity, after the interest-only period
        k = 0
        while add_months(self.maturity, -k * self.step) > io_end:
            dates.append(add_months(self.maturity, -k * self.step))
            k += 1
        past = min(sum(1 for d in dates if d <= self.val), total)
        left, n = total - past, len(self.coupons)
        self.N = []
        for j in range(n):
            if total == 0 or self.date_of(j) <= io_end:
                self.N.append(0)
            else:
                self.N.append(max(left, 1))
                left -= 1

    def window(self, r):
        """A structured holding's window: the first payment in it (on or after window_start_date,
        a card's blank start the window end, and after a CLO's reinvestment_end_date) and the month
        of the first payment on or after expected_call_date (0: none)."""
        start = r.get("window_start_date") or (r["window_end_date"] if r.get("collateral") == "card" else "")
        start = date(start) if start else None
        reinv = date(r["reinvestment_end_date"]) if r.get("reinvestment_end_date") else None
        call = date(r["expected_call_date"]) if r.get("expected_call_date") else None
        n = len(self.coupons)
        self.first = n - 1
        for j in range(n - 2, -1, -1):
            d = self.date_of(j)
            if start is not None and d < start or reinv is not None and d <= reinv:
                break
            self.first = j
        self.wcall = 0
        if call is not None:
            for j in range(n - 1, -1, -1):
                if self.date_of(j) < call:
                    break
                self.wcall = self.coupons[j]

    def window_schedule(self):
        """Straight-line over the window's payment months, the j-th of n repaying 1 / (n − j + 1)
        of the par then; share 1 from the expected call's month on."""
        s = [0.0] * self.mat
        w = self.coupons[self.first:]
        for j, u in enumerate(w):
            s[u - 1] = 1 / (len(w) - j)
        if self.wcall:
            for k in range(self.wcall - 1, self.mat):
                s[k] = 1.0
        return s

    def level_principal(self, n, rate):
        """The share of the par outstanding an amortising payment with n payments left repays: the
        level payment P = B·i / (1 − (1 + i)^−n) less the interest, P / B − i; 0 interest only, 1
        with one left."""
        if n == 0:
            return 0.0
        if n == 1:
            return 1.0
        i = rate / self.freq
        return 1 / n if i == 0 else i / (1 - (1 + i) ** -n) - i

    def level_share(self, j, rate):
        """Payment j's principal share of the balance before it; 1 at maturity."""
        return 1.0 if j == len(self.coupons) - 1 else self.level_principal(self.N[j], rate)

    def level(self, after, rate_of, into=None):
        """The level-payment shares of the months after month `after` (into: the shares to rewrite
        from there, else new), payment j at rate_of(j)."""
        s = into if into is not None else [0.0] * self.mat
        for k in range(after, len(s)):
            s[k] = 0.0
        s[-1] = 1.0
        for j, u in enumerate(self.coupons):
            if u <= after:
                continue
            s[u - 1] = self.level_share(j, rate_of(j))
            if s[u - 1] == 1:
                break
        return s

    # ---- prepayment (AM2a)

    def loan_year(self, d):
        y = 1
        while add_months(self.orig, 12 * y) < d:
            y += 1
        return y

    def prepaid_share(self, d):
        """The share of the par left a payment on date d prepays: 0 on or before the lockout end,
        else 1 − (1 − CPR_y)^(step/12) in its loan year y."""
        if self.lockout is not None and d <= self.lockout:
            return 0.0
        cpr = self.cpr[min(self.loan_year(d), len(self.cpr)) - 1]
        return 0.0 if cpr == 0 else 1 - (1 - cpr) ** (self.step / 12)

    def step_rate(self, d):
        """The step-down penalty in effect at date d: the latest row on or before it, 0 before."""
        rate = 0.0
        for when, p in self.steps:
            if when > d:
                break
            rate = p
        return rate

    def plan_prepay(self, sched, run):
        """The prepay vector and step-down rates by month, each payment's but the last, up to the
        first share of 1; (None, None) for a loan that never prepays."""
        if not self.mortgage or self.cpr is None or self.penalty == "defeasance":
            return None, None
        shares = [self.prepaid_share(self.date_of(j)) for j in range(len(self.coupons) - 1)]
        if not any(shares):
            return None, None
        prepay, rates = [0.0] * self.mat, [0.0] * self.mat if self.penalty == "step_down" else None
        for j, u in enumerate(self.coupons[:-1]):
            k = u - 1
            if sched[k] == 1 or run is not None and run[k] == 1:
                break
            prepay[k] = shares[j]
            if rates is not None:
                rates[k] = self.step_rate(self.date_of(j))
        return prepay, rates

    def calibrate(self, cv, port):
        """The scenario's period rates, the schedule and prepayment, the book yield and the market
        spread at the valuation date; the call prices in effect at each coupon month; the extension
        rule."""
        self.period = [self.coupon if i == 0 or not self.floating else
                       self.bounded(cv.rate(m - self.step, self.index) + self.margin) for i, m in enumerate(self.coupons)]
        self.run = self.valued = self.prepay = self.pen_rate = None
        self.capped_on = None
        self.cpr = None
        if self.mortgage:
            c = holding_rule(port.get("prepayment", {}).get("cpr"), self)
            self.cpr = None if c is None else c if isinstance(c, list) else [c]
            now = self.period[0]
            self.valued = self.level(0, lambda j: now)
            self.run = self.level(0, lambda j: self.period[j]) if self.floating else self.valued
            self.prepay, self.pen_rate = self.plan_prepay(self.valued, self.run if self.floating else None)
        elif self.structured:
            self.run = self.valued = self.window_schedule()
        elif self.sinks is not None:
            self.run, self.capped_on = self.sink_schedule()
            self.valued = self.run
        self.final = self.mat if self.run is None else self.run.index(1.0) + 1
        if self.valued is not None:
            self.bal_sum = balance_sums(self.valued, self.prepay, 0)
        if not self.floating:
            n = self.mat
            if self.run is None:
                def price(j):
                    v = 1 / (1 + j)
                    ann = n if j == 0 else (1 - v ** n) / j
                    return self.par0 * (self.coupon / 12 * ann + v ** n)
            else:
                def price(j):  # monthly accrual on the expected par, principal at par when repaid
                    v, d, bal, pv = 1 / (1 + j), 1.0, 1.0, 0.0
                    for k in range(n):
                        d *= v
                        nxt = bal * keep(self.valued, self.prepay, k)
                        rate = self.accrual_rate(0, self.coupon) if k < self.coupons[0] else self.coupon
                        pv += d * (bal * rate / 12 + bal - nxt)
                        bal = nxt
                    return self.par0 * pv
            self.j = solve_decreasing(price, self.book0, -0.04, 0.1)
        self.spread = solve_decreasing(lambda s: self.dirty(0, s, self.par0, cv, self.valued, self.prepay),
                                       self.mv0 + self.accrued0, -0.5, 2)
        self.prices = None
        if self.calls is not None:
            self.threshold = port.get("calls", {}).get("threshold", 0.01)
            steps = sorted(self.calls)
            self.prices = [0.0] * len(self.coupons)
            for i, m in enumerate(self.coupons[:-1]):
                for d, p in steps:
                    if month_of(self.val, d) <= m:
                        self.prices[i] = p
        self.ext = None
        x = port.get("extension") or {}
        got = [holding_rule(x.get(key), self) for key in ("trigger", "share", "months")]
        if all(v is not None for v in got):
            refi = holding_rule(x.get("refinance_term_years"), self)
            if refi is not None:
                refi *= 12
            elif self.structured:
                refi = 120  # cmbsRefinanceYears
            else:
                refi = max(round((self.maturity - self.orig).days / 365.25), 1) * 12
            self.ext = dict(trigger=got[0], share=got[1], months=int(got[2]), refi=int(refi))

    def extended_to(self, frm, end, cv):
        """A copy extended from its maturity month frm to month end: payment months every step
        after frm, and end; the new periods' rates (the coupon, or the scenario's index rate at the
        period's start plus the margin, bounded); the amortising payments left counting down; the
        maturity date moved; a fixed holding's book yield coupon / 12."""
        nb = copy.copy(self)
        j = len(self.coupons) - 1
        nb.coupons = self.coupons + list(range(frm + self.step, end, self.step)) + [end]
        n = len(nb.coupons)
        nb.period = self.period + [self.coupon if not self.floating else
                                   self.bounded(cv.rate(nb.coupons[i - 1], self.index) + self.margin) for i in range(j + 1, n)]
        if self.N is not None:
            nb.N = self.N + [max(self.N[j] - (i - j), 1) if self.N[j] > 0 else 0 for i in range(j + 1, n)]
        nb.maturity = add_months(self.maturity, end - frm)
        nb.mat = nb.final = end
        if not self.floating:
            nb.j = self.coupon / 12
        return nb

    # ---- valuation

    def accrual_rate(self, i, regular):
        return self.first_rate if i == 0 and self.first_rate is not None else regular

    def valued_rate(self, i, t, cv):
        """The coupon rate valuing period i at the end of month t: a floating period that resets
        after t at the forward index rate + the margin (bounded); otherwise its own rate."""
        u = self.coupons[i] - self.step
        if self.floating and u > t:
            return self.bounded(cv.forward(t, u - t, self.index) + self.margin)
        return self.period[i]

    def flows(self, t, par, cv, s=None, p=None, prin=None, accrued=None):
        """The expected flows after month t on par, {month: amount}: along the shares s and the
        prepayment p (the period's accrual on the expected balance paid on coupon months, and with
        the last principal), else the bullet's coupons and par at maturity. prin, when given, gets
        the principal part by month."""
        out = {}
        i = next((k for k, u in enumerate(self.coupons) if u > t), None)
        if i is None:
            return out
        if s is None:
            for k in range(i, len(self.coupons)):
                u = self.coupons[k]
                last = k == len(self.coupons) - 1
                out[u] = par * self.valued_rate(k, t, cv) / self.freq + (par if last else 0)
                if last and prin is not None:
                    prin[u] = par
            return out
        rate = self.accrual_rate(i, self.valued_rate(i, t, cv))
        acc = self.accrued0 if accrued is None else accrued
        bal = par
        for u in range(t + 1, len(s) + 1):
            acc += bal * rate / 12
            repaid = bal * s[u - 1]
            bal -= repaid
            if p is not None:
                q = bal * p[u - 1]
                repaid += q
                bal -= q
            cf = repaid
            if prin is not None and repaid:
                prin[u] = repaid
            if u == self.coupons[i] or bal == 0:
                cf, acc = cf + acc, 0.0
                if u == self.coupons[i] and i + 1 < len(self.coupons):
                    i += 1
                    rate = self.valued_rate(i, t, cv)
            out[u] = cf
            if bal == 0:
                break
        return out

    def dirty(self, t, s, par, cv, sched, prepay=None, accrued=None):
        return sum(cf * (1 + cv.rate(t, u - t) + s) ** (-(u - t) / 12) for u, cf in self.flows(t, par, cv, sched, prepay, accrued=accrued).items())


def keep(s, p, k):
    """The share of the par at the start of month k+1 left at its end: (1 − s[k])(1 − p[k])."""
    return (1 - s[k]) * (1 - p[k] if p is not None else 1)


def balance_sums(s, p, k0, into=None):
    """balSum[k]: the expected balance from month k+1 to the end per 1 of par at its start."""
    b = into if into is not None else [0.0] * len(s)
    n = len(s)
    for k in range(n - 1, k0 - 1, -1):
        b[k] = 1 + (keep(s, p, k) * b[k + 1] if k < n - 1 else 0)
    return b


class Holding:
    def __init__(self, a, q):
        self.a, self.q = a, q
        self.par, self.book, self.ai, self.mv = a.par0, a.book0, a.accrued0, a.mv0
        self.next, self.done = 0, False
        self.run, self.prepay, self.pen_rate, self.final = a.run, a.prepay, a.pen_rate, a.final
        self.valued = list(a.valued) if a.valued is not None else None  # a floating loan's own, re-solved
        self.vprepay = a.prepay
        self.bal_sum = list(a.bal_sum) if a.valued is not None else None
        self.tested = self.extended = False
        self.called = None
        self.penalties, self.prepaid, self.paid = {}, {}, {}  # by month, for the shape checks

    def value(self, t, cv, par=None):
        return self.a.dirty(t, self.a.spread, self.par if par is None else par, cv, self.valued, self.vprepay, accrued=self.ai)

    def stream(self, t, cv):
        """The remaining flows after t as a function of the curve (a floater's rebuilt on each)."""
        def of(c):
            f = self.a.flows(t, self.par, c, self.valued, self.vprepay, accrued=self.ai)
            cf = [0.0] * (self.final - t)
            for u, x in f.items():
                cf[u - t - 1] += x
            return cf, self.a.spread
        if self.a.floating:
            return of
        fixed = of(cv)
        return lambda c: fixed

    def shape(self):
        a = self.a
        return "level_payment" if a.mortgage else "window" if a.structured else "schedule" if a.run is not None else "bullet"

    def final_date(self):
        """The final principal date of a mortgage or structured holding: its final month's payment
        date (None for a bond: a sinker's may be a sink date between coupons)."""
        a = self.a
        if a.kind == "bonds" or self.final not in a.coupons:
            return None
        return a.date_of(a.coupons.index(self.final)).isoformat()

    def wal(self, t, cv):
        """The weighted average life in years from the end of month t of the remaining expected
        principal on the current par."""
        prin = {}
        self.a.flows(t, self.par, cv, self.valued, self.vprepay, prin)
        total = sum(prin.values())
        return sum((u - t) / 12 * x for u, x in prin.items()) / total if total else 0.0


# ---------------------------------------------------------------- rebuild

F = ["par_eom", "book_value_eom", "accrued_eom", "market_value_eom", "cash_eom", "coupons", "principal", "prepayment", "default_losses",
     "interest_income", "amortization", "investment_expenses", "cash_interest", "borrowing_cost", "purchases_par", "sales_proceeds",
     "realised_gains", "transaction_costs", "net_investment_income", "liability_cash_flow", "earned_rate", "unrealised_gains", *AM4A_FLOWS]


def extend(h, t, cv, r):
    """The balloon extension at the holding's final principal month t (the file comment), once:
    the trigger, then the extended copy and its schedule from month t."""
    a, x = h.a, h.a.ext
    if x is None or h.tested or t != h.final:
        return
    h.tested = True
    j = len(a.coupons) - 1
    if a.coupons[j] != t:
        return
    coupon = a.period[j]
    reg = a.level_principal(a.N[j], coupon) if a.mortgage else 0.0  # the scheduled part, the balloon apart
    if reg >= 1 or cv.rate(t, x["refi"]) + a.spread - coupon < x["trigger"] - EXTENSION_TOL:
        return
    assert not (a.mortgage and a.floating), "a floating loan's extension is not rebuilt here"
    ext = x["share"] * (1 - reg)
    h.extended = True
    r["extended_principal"] += ext * h.par
    nb = a.extended_to(t, t + x["months"], cv)
    k = t - 1
    run = h.run[:k] + [1 - ext] + [0.0] * (nb.mat - t)
    prepay, rates = None, None
    if a.mortgage:
        # The level payment continued, ending at the last amortising payment if that is sooner.
        nb.level(t, lambda i: nb.period[i], into=run)
        end = run.index(1.0, k + 1) + 1
        if end < len(run):
            i = nb.coupons.index(end) + 1
            nb.coupons, nb.period, nb.N = nb.coupons[:i], nb.period[:i], nb.N[:i]
            nb.mat = nb.final = end
            run = run[:end]
        if h.prepay is not None:
            # Prepayment continued over the extended months at their loan years, dated from the
            # old maturity date.
            prepay = h.prepay[:k + 1] + [0.0] * (len(run) - k - 1)
            rates = h.pen_rate[:k + 1] + [0.0] * (len(run) - k - 1) if h.pen_rate is not None else None
            if a.cpr is not None and a.penalty != "defeasance":
                for u in nb.coupons:
                    if u <= t:
                        continue
                    i = u - 1
                    if i >= len(run) or run[i] == 1:
                        break
                    d = add_months(a.maturity, u - t)
                    prepay[i] = a.prepaid_share(d)
                    if rates is not None and prepay[i] > 0:
                        rates[i] = a.step_rate(d)
    else:
        # The window continued: straight-line on the payment months after t.
        after = [u for u in nb.coupons if u > t]
        for i, u in enumerate(after):
            run[u - 1] = 1 / (len(after) - i)
    h.a, h.run, h.valued, h.prepay, h.vprepay, h.final = nb, run, run, prepay, prepay, nb.mat
    if rates is not None:
        h.pen_rate = rates
    h.bal_sum = balance_sums(run, prepay, k)


def penalty_of(h, t, cv, q):
    """The prepayment penalty on prepaid par q at month t: step_down at its rate, yield
    maintenance the curve formula, else 0."""
    a = h.a
    if a.penalty == "step_down":
        return q * h.pen_rate[t - 1]
    if a.penalty != "yield_maintenance" or h.final <= t:
        return 0.0
    y = cv.rate(t, h.final - t)
    excess, total, beta = (a.coupon - y) / 12, 0.0, 1.0
    for u in range(t + 1, h.final + 1):
        total += excess * beta * (1 + y) ** (-(u - t) / 12)
        beta *= 1 - h.run[u - 1]
    return max(0.0, q * total)


def rebuild(run, out, sc, cv, tenors, assets, classes):
    """One scenario of one run, month by month: (asset_cashflows rows, holdings rows by (month,
    id), trades, alm rows at months 11 and 59, the holdings)."""
    # The portfolio's own keys (the default method) over its classes' (AC1: one class file, shared by
    # every class of the portfolio).
    port = merge_keys(merged(f"{DIR}/{class_file(run['portfolio'])}"), merged(f"{DIR}/{run['assumptions']}"))
    par_dec = port["defaults"]["method"] == "par_decrement"
    expense = port["investment_expense"]
    strat = yaml.safe_load(open(f"{DIR}/{run['strategy']}")) if run["strategy"] else None
    cost = strat.get("transaction_costs_bps", 0) / 10000 if strat else 0.0
    cash_cfg = strat.get("cash", {}) if strat else {}
    cash_rate = cash_cfg.get("rate")
    borrow_rate = cash_cfg.get("borrowing_rate", None if cash_rate is None else cash_rate + 0.02)
    hs = []
    for a in assets:
        a.calibrate(cv, port)
        ann = rule(port["defaults"]["rate"], a.rating)
        hs.append(Holding(a, 1 - (1 - ann) ** (1 / 12)))

    fin = yaml.safe_load(open(f"{MODEL}/financials_assets_scheduled.yaml"))
    liab = [float(r["net_cash_flow"]) for r in rows(f"{out}/aggregate_cashflows.csv") if r["group"] == "ALL"]
    opening = [float(r["opening_reserve"]) for r in rows(f"{out}/aggregate_summary.csv") if r["group"] == "ALL"][0]
    cash = opening + fin["initial_surplus"] - sum(h.book + h.ai for h in hs)
    earns = cash_rate is not None or borrow_rate is not None
    res, held, trades, snaps = [], {}, [], {}

    def keep_rows(t):
        for h in hs:
            if not h.done:
                held[(t, h.a.id)] = dict(par=h.par, book_value=h.book, accrued_interest=h.ai, market_value=h.mv, shape=h.shape(),
                                         final_principal_date=h.final_date(), wal_years=h.wal(t, cv), extended=int(h.extended))
    keep_rows(0)
    prev_base = sum(h.book + h.ai for h in hs) + (cash if earns else 0)
    for t in range(1, len(liab) + 1):
        r = dict.fromkeys(F, 0.0)
        penalties = 0.0
        if cash >= 0 and cash_rate is not None:
            r["cash_interest"] = cash * ((1 + cash_rate) ** (1 / 12) - 1); cash += r["cash_interest"]
        elif cash < 0 and borrow_rate is not None:
            r["borrowing_cost"] = -cash * ((1 + borrow_rate) ** (1 / 12) - 1); cash -= r["borrowing_cost"]
        for h in hs:
            if h.done:
                continue
            a = h.a
            surv = 1.0 if par_dec else (1 - h.q) ** t
            exp = expense / 12 * h.book
            loss = 0.0
            if par_dec:
                loss = h.q * (h.book + h.ai); h.par *= 1 - h.q; h.book *= 1 - h.q; h.ai *= 1 - h.q
            acc = h.par * a.accrual_rate(h.next, a.period[h.next]) / 12
            k = t - 1
            # 1. Amortisation.
            if t == h.final:
                amort = h.par - h.book
            elif a.floating:
                amort = (h.par - h.book) / (h.bal_sum[k] if h.bal_sum else a.mat - t + 1)
            else:
                amort = h.book * a.j - acc
            h.book += amort; h.ai += acc
            # 2. Coupon.
            cpn = prin = sched = called = pen = 0.0
            if h.next < len(a.coupons) and a.coupons[h.next] == t:
                cpn, h.ai = h.ai, 0.0
                h.next += 1
                if a.mortgage and a.floating and h.next < len(a.coupons):
                    # The reset: the payment re-solved at the new period's rate on what is left.
                    rate = a.period[h.next]
                    a.level(t, lambda j: rate, into=h.valued)
                    balance_sums(h.valued, None, t, into=h.bal_sum)
            # 3. Balloon extension.
            extend(h, t, cv, r)
            a = h.a
            # 4. Scheduled principal.
            share = h.run[k] if h.run is not None else (1.0 if t == a.mat else 0.0)
            if share > 0:
                repaid = share * h.par
                prin += repaid; sched += repaid; h.par -= repaid; h.book -= repaid
                if share == 1:
                    cpn += h.ai
                    h.par = h.book = h.ai = 0.0; h.done = True
            # 5. Prepayment and its penalty.
            if not h.done and h.prepay is not None and h.prepay[k] > 0:
                repaid = h.prepay[k] * h.par
                prin += repaid; h.par -= repaid; h.book -= repaid
                r["prepayment"] += repaid * surv
                h.prepaid[t] = repaid
                pen = penalty_of(h, t, cv, repaid) * surv
                h.penalties[t] = pen
                penalties += pen
            # 6. Call.
            if not h.done and a.prices is not None:
                i = h.next - 1
                p = a.prices[i] if 0 <= i < len(a.prices) and a.coupons[i] == t and t < h.final else 0.0
                if p and h.value(t, cv) - h.ai > p * h.par * (1 + a.threshold):
                    proceeds = h.par * p
                    r["realised_gains"] += proceeds - h.book
                    r["call_gains"] += proceeds - h.book
                    cpn += h.ai; prin += proceeds; called = proceeds
                    h.par = h.book = h.ai = 0.0; h.done = True
                    h.called = t
            if prin:
                h.paid[t] = prin
            got = (cpn + prin) * surv
            loss += cpn + prin - got
            r["coupons"] += cpn * surv; r["principal"] += prin * surv; r["interest_income"] += acc; r["amortization"] += amort
            r["investment_expenses"] += exp; r["default_losses"] += loss
            r["scheduled_principal"] += sched * surv; r["called_principal"] += called * surv
            cash += got + pen - exp
            h.mv = 0.0 if h.done else h.value(t, cv) - h.ai
        r["prepayment_penalties"] = penalties
        r["liability_cash_flow"] = liab[t - 1]
        cash += liab[t - 1]
        if strat:
            cash = sell_pro_rata(t, hs, cash, strat, cost, r, trades)
        r["net_investment_income"] = (r["interest_income"] + r["amortization"] + penalties - r["investment_expenses"] - r["default_losses"]
                                      + (r["cash_interest"] - r["borrowing_cost"] if earns else 0) - r["transaction_costs"])
        for c in classes:
            r[f"book_value_{c}"] = r[f"market_value_{c}"] = 0.0
        for h in hs:
            r["par_eom"] += h.par; r["book_value_eom"] += h.book; r["accrued_eom"] += h.ai; r["market_value_eom"] += h.mv
            r[f"book_value_{h.a.cls}"] += h.book; r[f"market_value_{h.a.cls}"] += h.mv
            if h.extended:
                r["extended_balance_eom"] += h.par
        r["cash_eom"] = cash
        r["earned_rate"] = (1 + r["net_investment_income"] / prev_base) ** 12 - 1 if prev_base > 0 else 0.0
        r["unrealised_gains"] = r["market_value_eom"] - r["book_value_eom"]
        prev_base = r["book_value_eom"] + r["accrued_eom"] + (cash if earns else 0)
        res.append(r)
        if t % 12 == 11 or t == len(liab):
            keep_rows(t)
        if t in (11, 59):
            live = [h for h in hs if not h.done and h.par != 0]
            snaps[t] = alm_metrics(t, cv, tenors, [h.stream(t, cv) for h in live], cash, liab)
    return res, held, trades, snaps, hs


def sell_pro_rata(t, hs, cash, strat, cost, r, trades):
    """invest_new_money's month-end trades with every weight on cash: below the floor
    (cash.minimum_pct × total assets), every holding sold by one fraction f = shortfall / Σ
    (market value + accrued − costs on par), leaving out the holdings whose slice is under
    min_trade (and selling the rest by more); whatever is still short, the rest whole, shortest
    final principal month first. A sale scales par, book, accrued and market value: the schedule
    is shares of par, so it scales what is left. No purchase (the one template weighs 0)."""
    cfg = strat.get("cash", {})
    total = cash + sum(h.book + h.ai for h in hs if not h.done)
    floor = max(cfg.get("minimum", 0), cfg.get("minimum_pct", 0) * total)
    short = floor - cash
    if short <= 0:
        return cash
    min_trade = strat.get("min_trade", 0)
    full = {i: h.mv + h.ai - cost * h.par for i, h in enumerate(hs) if not h.done}
    live = [i for i in full if full[i] > 0]
    out, sold = [], set()

    def sell(i, f):
        nonlocal short
        out.append((i, min(f, 1))); sold.add(i); short -= min(f, 1) * full[i]
    eligible = live
    while eligible:
        f = min(1, short / sum(full[i] for i in eligible))
        keep = [i for i in eligible if f * hs[i].par >= min_trade]
        if len(keep) == len(eligible):
            for i in eligible:
                sell(i, f)
            break
        eligible = keep
    for i in sorted(live, key=lambda i: hs[i].final):
        if short <= 1e-9 * max(1, full[i]):
            break
        if i not in sold:
            sell(i, short / full[i])
    for i, f in out:
        h = hs[i]
        par, book, ai, mv = f * h.par, f * h.book, f * h.ai, f * h.mv
        c = cost * par
        proceeds = mv + ai - c
        gain = proceeds + c - (book + ai)
        if f == 1:
            h.par = h.book = h.ai = h.mv = 0.0; h.done = True
        else:
            h.par -= par; h.book -= book; h.ai -= ai; h.mv -= mv
        cash += proceeds
        r["sales_proceeds"] += proceeds; r["realised_gains"] += gain; r["transaction_costs"] += c
        trades.append(dict(month=t, kind="sell", holding=h.a.id, template="", par=par, price=100 * mv / par if par > 0 else 0,
                           book_value=book, accrued_interest=ai, proceeds=proceeds, realised_gain=gain, costs=c, reason="shortfall"))
    return cash


# ---------------------------------------------------------------- run and compare

RUNS = {
    "hold": dict(portfolio="scheduled", assumptions="portfolio_assumptions.yaml", strategy=None),
    "supplied_accrual": dict(portfolio="scheduled", assumptions="portfolio_assumptions.yaml", strategy=None),
    "par": dict(portfolio="scheduled_par", assumptions="portfolio_assumptions_par.yaml", strategy=None),
    "fixed": dict(portfolio="scheduled_par", assumptions="portfolio_assumptions_par.yaml", strategy="strategy_fixed.yaml"),
}


def engine(run, input_dir):
    tmp = mkdtemp()
    args = ["go", "run", "./cmd/actuarigo", "-projection", f"{input_dir}/projection.yaml", "-reserves", f"{MODEL}/reserves/reserves.yaml",
            "-nonforfeiture", "none", "-financials", f"{MODEL}/financials_assets_scheduled.yaml", "-portfolios", run["portfolio"],
            "-strategy", "fixed" if run["strategy"] else "none", "-out", f"{tmp}/out"]
    p = subprocess.run(engine_cmd(MODEL, args), cwd=root, check=True, capture_output=True, text=True)
    return f"{tmp}/out", p.stdout + p.stderr


worst, checks, fails = {False: 0.0, True: 0.0}, 0, 0


def comp(want, got, what, value=False):
    global checks, fails
    tol = TOL_VALUE if value else TOL_FLOW
    d = max(abs(want - got) - PRINTED, 0) / max(1.0, abs(want))
    checks += 1
    worst[value] = max(worst[value], d)
    if not d < tol:
        fails += 1
        if fails <= 30:
            print(f"FAIL {what}: Go {got}, rebuilt {want}, relative difference {d:.2e} (tolerance {tol:g})")


def fail(msg):
    global fails
    fails += 1
    print(f"FAIL {msg}")


port = yaml.safe_load(open(f"{DIR}/projection.yaml"))["asset_portfolios"][0]
files = {os.path.basename(h["layout"]): (f"{DIR}/{h['file']}", f"{DIR}/{h['layout']}")
         for c in port["classes"] for h in [c] + c.get("companions", [])}
val = date(str(yaml.safe_load(open(f"{DIR}/projection.yaml"))["valuation_date"]))
tenors, by_sc = read_curves(f"{DIR}/interest_scenarios.yaml")
outcome = {}  # (run, scenario) -> {asset id: Holding}
unwritten = set()  # AM4a's columns the outputs do not have yet


def load_assets(input_dir):
    """The pool through its layouts: bonds with their principal and call schedule rows, mortgage
    loans with their penalty rows, structured tranches."""
    assets = [Asset(r, val, "bonds") for r in through_layout(f"{input_dir}/bonds.csv", f"{input_dir}/formats/bonds.yaml")]
    by_id = {a.id: a for a in assets}
    for r in through_layout(*files["principal_schedule.yaml"]):
        a = by_id[r["asset_id"]]
        a.sinks = (a.sinks or []) + [(date(r["date"]), float(r["amount"]))]
    for r in through_layout(*files["call_schedule.yaml"]):
        a = by_id[r["asset_id"]]
        a.calls = (a.calls or []) + [(date(r["call_date"]), float(r["call_price"]))]
    loans = [Asset(r, val, "mortgages") for r in through_layout(*files["mortgages.yaml"])]
    by_id.update({a.id: a for a in loans})
    for r in through_layout(*files["mortgage_penalties.yaml"]):
        by_id[r["asset_id"]].steps.append((date(r["start_date"]), float(r["penalty"])))
    for a in loans:
        a.steps.sort()
    tranches = [Asset(r, val, "structured") for r in through_layout(*files["structured.yaml"])]
    by_id.update({a.id: a for a in tranches})
    return assets + loans + tranches, by_id


def with_supplied_accrual():
    """Give two scheduled holdings explicit accrued interest without changing the shipped inputs."""
    directory = Path(mkdtemp()) / "assets_scheduled"
    shutil.copytree(DIR, directory)
    holdings = directory / "bonds.csv"
    source = rows(holdings)
    with holdings.open("w", newline="") as f:
        writer = csv.DictWriter(f, [*source[0], "accrued_interest"])
        writer.writeheader()
        for r in source:
            writer.writerow(dict(r, accrued_interest={"S1": 5, "C2": 12.5}.get(r["asset_id"], "")))
    layout = directory / "formats/bonds.yaml"
    doc = yaml.safe_load(layout.read_text())
    doc["fields"]["accrued_interest"] = {"column": "accrued_interest"}
    layout.write_text(yaml.safe_dump(doc))
    projection = directory / "projection.yaml"
    doc = yaml.safe_load(projection.read_text())
    doc["lines_of_business"][0]["inforce_layout"] = f"{MODEL}/inforce/actuarigo_standard.yaml"
    projection.write_text(yaml.safe_dump(doc))
    wl = directory / "wl.yaml"
    doc = yaml.safe_load(wl.read_text())
    doc["extends"] = f"{MODEL}/liability_assumptions_wl.yaml"
    wl.write_text(yaml.safe_dump(doc))
    return directory


for name, run in RUNS.items():
    input_dir = with_supplied_accrual() if name == "supplied_accrual" else DIR
    out, log = engine(run, input_dir)
    for sc in SCENARIOS:
        cv = Curve(tenors, *by_sc[sc])
        assets, by_id = load_assets(input_dir)
        o = f"{out}/scenario_{sc}"
        got = rows(f"{o}/asset_cashflows.csv")
        classes = [k[len("book_value_"):] for k in got[0] if k.startswith("book_value_") and k != "book_value_eom"]
        res, held, trades, snaps, hs = rebuild(run, o, sc, cv, tenors, assets, classes)
        outcome[(name, sc)] = {h.a.id: h for h in hs}
        what = f"{name} scenario {sc}"
        if len(got) != len(res) + 1:
            fail(f"{what}: {len(got) - 1} months in asset_cashflows.csv, {len(res)} rebuilt")
        for r, g in zip(res, got[1:]):
            for k, v in r.items():
                if k not in g:
                    if k not in AM4A_FLOWS:
                        fail(f"{what}: asset_cashflows.csv has no column {k}")
                        break
                    unwritten.add(f"asset_cashflows.csv {k}")
                    continue
                comp(v, float(g[k]), f"{what} month {g['month']} {k}", k in VALUE_KEYS or k.startswith("market_value_"))
        gh = {(int(r["month"]), r["asset_id"]): r for r in rows(f"{o}/asset_holdings_eoy.csv")}
        if set(gh) != set(held):
            fail(f"{what}: holdings rows only in Go {sorted(set(gh) - set(held))}, only rebuilt {sorted(set(held) - set(gh))}")
        for key in sorted(set(gh) & set(held)):
            g = gh[key]
            for k, v in held[key].items():
                if k not in g:
                    unwritten.add(f"asset_holdings_eoy.csv {k}")
                elif k in ("shape", "final_principal_date", "extended"):
                    if v is not None and str(v) != g[k]:
                        fail(f"{what} {key[1]} month {key[0]} {k}: Go {g[k]}, rebuilt {v}")
                else:
                    comp(v, float(g[k]), f"{what} {key[1]} month {key[0]} {k}", k in ("market_value", "wal_years"))
        gt = rows(f"{o}/asset_trades.csv")
        if len(gt) != len(trades):
            fail(f"{what}: {len(gt)} trades in Go, {len(trades)} rebuilt")
        for w, g in zip(trades, gt):
            for k in ("month", "kind", "holding", "reason"):
                if str(w[k]) != g[k]:
                    fail(f"{what}: trade {k} {g[k]} in Go, {w[k]} rebuilt")
            for k in ("par", "price", "book_value", "accrued_interest", "proceeds", "realised_gain", "costs"):
                comp(w[k], float(g[k]), f"{what} trade month {g['month']} {g['holding']} {k}", k in VALUE_KEYS)
        ga = {int(r["month"]): r for r in rows(f"{o}/alm_metrics.csv")}
        for t, want in snaps.items():
            for k, v in want.items():
                comp(v, float(ga[t][k]), f"{what} alm month {t} {k}", True)
        # The statements' net investment income is the portfolio's, penalties included.
        stmt = [r for r in rows(f"{o}/income_statement_monthly.csv") if r["group"] == "ALL"]
        if len(stmt) != len(res):
            fail(f"{what}: {len(stmt)} ALL months in income_statement_monthly.csv, {len(res)} rebuilt")
        for r, g in zip(res, stmt):
            comp(r["net_investment_income"], float(g["investment_income"]), f"{what} statement month {g['month']} investment_income")
        pens = sum(r["prepayment_penalties"] for r in res)
        if not pens > 0:
            fail(f"{what}: no prepayment penalties rebuilt, so the statements' line does not test them")
        # The yellow line: W6 alone, with its rating, and the portfolio's count.
        yl = [r for r in rows(f"{o}/asset_load_report.csv") if r["role"] == "yellow_line"]
        if sorted((r["asset_id"], r["file"]) for r in yl if r["asset_id"] in by_id) != [("W6", "BBB")] or \
                not any(r["file"] == "1 structured" for r in yl):
            fail(f"{what}: the load report's yellow_line rows are {[(r['file'], r['asset_id']) for r in yl]}, want W6 (BBB) and a count of 1")
        called = {i: h.called for i, h in outcome[(name, sc)].items() if h.called}
        ext = sorted(i for i, h in outcome[(name, sc)].items() if h.extended)
        print(f"{what}: {len(res)} months, {len(held)} holding rows, {len(trades)} sales, called {called or 'none'}, "
              f"extended {ext or 'none'}, penalties {pens:.2f}, end cash {res[-1]['cash_eom']:.0f}")
    # The load report's notes: the sink cap on the rebuilt end date, the make-whole bond, the
    # defeased loan, the WAC tranche and the card ABS.
    s2 = by_id["S2"]
    if s2.capped_on is None or f"asset S2: sinks repay par before the last sink date; the schedule ends on {s2.capped_on}" not in log:
        fail(f"{name}: the run log has no sink cap note for S2 ending on {s2.capped_on}")
    for note in ("1 bond gives make_whole_spread", "1 mortgage loan gives penalty_type defeasance",
                 "1 CMBS tranche gives coupon_type wac", "1 card ABS row leaves window_start_date blank"):
        if note not in log:
            fail(f"{name}: the run log has no note {note!r}")

# What the shapes must do on these inputs.
for name in RUNS:
    h = {sc: outcome[(name, sc)] for sc in SCENARIOS}
    # AM1b's benchmark on the fixture: C1 called in the rate-down scenario only.
    c1 = {sc: h[sc]["C1"].called for sc in SCENARIOS}
    if c1[2] is None or c1[1] is not None or c1[3] is not None:
        fail(f"{name}: C1 called in months {c1} by scenario; want the rate-down scenario (2) only")
    # Balloon extension (M8) and window extension (W2) in the rate-up scenario only.
    for i in ("M8", "W2"):
        got = {sc: h[sc][i].extended for sc in SCENARIOS}
        if got != {1: False, 2: False, 3: True}:
            fail(f"{name}: {i} extended {got} by scenario; want the rate-up scenario (3) only")
    for sc in SCENARIOS:
        m5, m6, m7, w3, w5 = (h[sc][i] for i in ("M5", "M6", "M7", "W3", "W5"))
        # M5 prepays from the first payment after its lockout end (2027-01-31, month 12).
        lock = month_of(val, m5.a.lockout)
        if not m5.prepaid or min(m5.prepaid) != lock + 1:
            fail(f"{name} scenario {sc}: M5 first prepays in month {min(m5.prepaid, default=None)}; want {lock + 1}, after its lockout")
        # M7 (defeasance) never prepays.
        if m7.prepaid:
            fail(f"{name} scenario {sc}: M7 (defeasance) prepays in months {sorted(m7.prepaid)}")
        # W3: no principal through the reinvestment period, the rest repaid at its expected call.
        if min(w3.paid) <= month_of(val, date("2028-01-31")) or max(w3.paid) != w3.a.wcall:
            fail(f"{name} scenario {sc}: W3 paid principal in months {sorted(w3.paid)}; want after month 24 to its call, month {w3.a.wcall}")
        # W5 (card, no window start) pays once, at its window end.
        if sorted(w5.paid) != [w5.a.mat]:
            fail(f"{name} scenario {sc}: W5 paid principal in months {sorted(w5.paid)}; want its window end, month {w5.a.mat}, only")
    # M6's yield maintenance rises as rates fall, and is floored at 0 in the rate-up scenario once
    # its curve is above the coupon (from month 24).
    ym = {sc: sum(h[sc]["M6"].penalties.values()) for sc in SCENARIOS}
    up_late = [v for t, v in h[3]["M6"].penalties.items() if t > 24]
    if not (ym[2] > ym[1] > ym[3] > 0) or not up_late or any(up_late):
        fail(f"{name}: M6's yield maintenance by scenario {ym}, rate-up after month 24 {up_late}; want down > base > up > 0, and 0 late in the rate-up one")
if unwritten:
    print(f"not compared (AM4a does not write them yet): {', '.join(sorted(unwritten))}")
print(f"{checks} values compared, worst relative difference beyond the printed digits {worst[False]:.2e} on balances and flows (tolerance {TOL_FLOW:g}), "
      f"{worst[True]:.2e} on market values and analytics (tolerance {TOL_VALUE:g})")
if fails:
    print(f"FAIL {fails} differences")
    sys.exit(1)
print("all agree")
