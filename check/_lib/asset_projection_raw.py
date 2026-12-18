"""Independent rated bond and trading projection from shipped raw inputs.

For statement checks pass liability_flows and opening_reserve explicitly. The
legacy asset check may pass out to preserve its prior complementary coverage.
"""
import math
import os
import yaml
from .assets import Curve, add_months, alm_metrics, date, month_of, read_curves, rows, solve_decreasing, spread_at

# ---------------------------------------------------------------- inputs

def converted(model, portfolio, strategy, valuation_date="2026-01-31"):
    """A model's converted asset files (testdata/asset_models/*.yaml, written by actuarigo upgrade
    from the old single asset files, TD1c) read back into the keys this script's rebuild reads,
    the old file's: the portfolio's one class's holdings and external cash flows, the projection's
    interest rate scenarios, the portfolio's rating scheme and default method, the class's
    investment expense and default rates (a rule by rating each, and the rule with no rating), and
    the strategy file's strategy, templates, spreads, cash and trading keys. Every path absolute."""
    m = yaml.safe_load(open(model))
    base = os.path.dirname(os.path.abspath(model))
    at = lambda d, p: p if os.path.isabs(p) else os.path.normpath(os.path.join(d, p))
    port = next(p for p in m["asset_portfolios"] if p["name"] == portfolio)
    (cls,) = port["classes"]
    pa = yaml.safe_load(open(at(base, port["assumptions"]))) or {}
    ca = yaml.safe_load(open(at(base, cls["assumptions"]))) or {}
    spath = at(base, next(s for s in m["asset_strategies"] if s["name"] == strategy)["file"])
    st = yaml.safe_load(open(spath)) or {}
    a = {"inforce": at(base, cls["file"]), "valuation_date": valuation_date,
         "interest_scenarios": at(base, m["scenarios"]["interest"]),
         "investment_expense": ca.get("investment_expense", 0)}
    if cls.get("cashflows"):
        (cf,) = cls["cashflows"]
        a["external_cashflows"] = {"file": at(base, cf["file"])}
    if "ratings" in pa:
        a["ratings"] = pa["ratings"]
    rate = (ca.get("defaults") or {}).get("rate", 0)
    dfl = {"method": pa["defaults"]["method"]}
    if isinstance(rate, list):
        dfl["by_rating"] = {r["rating"]: r["value"] for r in rate if "rating" in r}
        dfl["rate"] = next((r["value"] for r in rate if "rating" not in r), 0)
    else:
        dfl["rate"] = rate
    a["defaults"] = dfl
    sd = os.path.dirname(spath)
    strat = {k: v for k, v in st.items() if k not in ("format_version", "templates", "spreads", "cash", "transaction_costs_bps", "realized_gains", "bought_assets")}
    a["strategy"] = strat
    for k in ("templates", "cash", "transaction_costs_bps", "realized_gains"):
        if k in st:
            a[k] = st[k]
    if "spreads" in st:
        a["spreads"] = {k: (at(sd, v) if k.endswith("table") else v) for k, v in st["spreads"].items()}
    return a


def load(fin, scenario=2, asset=None):
    """The financials file fin and the asset portfolio's keys (converted: the statements no longer
    name an asset file)."""
    f = yaml.safe_load(open(fin))
    if asset is None:
        raise ValueError(f"{fin}: give the asset portfolio (asset=converted(model, portfolio, strategy))")
    a = asset
    rel = lambda p: p
    tenors, by_sc = read_curves(rel(a["interest_scenarios"]))
    times, rates = by_sc[scenario]
    # The spread table: a row per rating and years to maturity (rating, years_to_maturity, value).
    by_rating = {}
    for r in rows(rel(a["spreads"]["table"])):
        by_rating.setdefault(r["rating"], []).append((float(r["years_to_maturity"]), float(r["value"])))
    spreads = {k: ([y for y, _ in sorted(v)], [x for _, x in sorted(v)]) for k, v in by_rating.items()}
    return f, a, rel, tenors, times, rates, spreads, by_sc


class Bond:
    """A bullet bond: its coupon schedule (projection months), period rates,
    book yield and market spread."""

    def valued(self, i, t, cv):
        """The coupon rate valuing period i at the end of month t: a floater period that resets
        after t at the forward index rate over the period + the margin."""
        u = self.coupons[i] - self.step
        if self.floating and u > t:
            return cv.forward(t, u - t, self.index) + self.margin
        return self.period[i]

    def dirty(self, t, s, par, cv):
        pv = 0.0
        for i, u in enumerate(self.coupons):
            if u <= t:
                continue
            rate = self.valued(i, t, cv)
            cf = par * rate / self.freq + (par if i == len(self.coupons) - 1 else 0)
            pv += cf * (1 + cv.rate(t, u - t) + s) ** (-(u - t) / 12)
        return pv

    def spread_at(self, t):
        """The spread the market value discounts at, at the end of month t: a holding's calibrated
        spread; a purchased bond's from its template, its own spread or the table's at the remaining term."""
        if self.tmpl is None:
            return self.spread
        tp = self.tmpl
        return tp["spread"] if "spread" in tp else spread_at(self.table, tp["rating"], (self.coupons[-1] - t) / 12)

    def calibrate(self, month, cv, book, mv, accrued, solve_spread=True):
        self.period = [self.coupon if (i == 0 or not self.floating) else cv.rate(m - self.step, self.index) + self.margin
                       for i, m in enumerate(self.coupons)]
        if not self.floating:
            n, c = self.coupons[-1] - month, self.coupon / 12

            def price(j):
                v = 1 / (1 + j)
                ann = n if j == 0 else (1 - v ** n) / j
                return self.par * (c * ann + v ** n)
            self.j = solve_decreasing(price, book, -0.04, 0.1)
        if not solve_spread:
            return
        self.spread = solve_decreasing(lambda s: self.dirty(month, s, self.par, cv), mv + accrued, -0.5, 2)


class Holding:
    ext = None  # an external asset's Ext


class Ext:
    """An external asset (assets/external.go) on one cash flow path: flows[t-1] = [principal,
    interest, default loss] of month t, accruals, book yield j (None: straight-line) and the
    market spread solved on scenario 1's curve and path."""

    def __init__(self, flows, accrued):
        self.last = max(t for t, f in flows.items() if any(f))
        self.flows = [flows.get(t, [0.0, 0.0, 0.0]) for t in range(1, self.last + 1)]
        self.acc, prev, carried = [0.0] * self.last, 0, accrued
        for t in range(1, self.last + 1):
            i = self.flows[t - 1][1]
            if i == 0:
                continue
            for k in range(prev, t):
                self.acc[k] = (i - carried) / (t - prev)
            prev, carried = t, 0.0

    def solve_j(self, book):
        terms = [self.acc[k] + f[0] + f[2] for k, f in enumerate(self.flows)]
        if min(terms) < 0:
            return None

        def price(j):
            return sum(x * (1 + j) ** -(k + 1) for k, x in enumerate(terms))
        if not (price(-0.04) >= book >= price(0.1)):
            return None
        return solve_decreasing(price, book, -0.04, 0.1)

    def dirty(self, t, s, cv):
        return sum((f[0] + f[1]) * (1 + cv.rate(t, u - t) + s) ** (-(u - t) / 12)
                   for u, f in enumerate(self.flows, 1) if u > t and f[0] + f[1] != 0)


def read_external(path):
    """The cash flow file (month form) as {id: {scenario (0 for one path): {month: [P, I, L]}}}."""
    out = {}
    for r in rows(path):
        sc = int(r["scenario"]) if r.get("scenario") else 0
        m = int(r["month"])
        f = out.setdefault(r["cashflow_id"], {}).setdefault(sc, {}).setdefault(m, [0.0, 0.0, 0.0])
        for k, key in enumerate(("principal", "interest", "default_loss")):
            f[k] += float(r.get(key) or 0)
    return out


# ---------------------------------------------------------------- rebuild

def rebuild(fin, out=None, *, asset=None, liability_flows=None, opening_reserve=None, scenario=2, month_end_cash_flow=None, snapshot_months=(11, 59), _opening_capture=None):
    """Rebuild monthly assets; supply raw liability flows and opening reserve for independent use.
    asset is the portfolio's keys (converted)."""
    f, a, rel, tenors, times, rates, spreads, by_sc = load(fin, scenario, asset)
    cv = Curve(tenors, times, rates)
    cv1 = Curve(tenors, *by_sc[1])
    ext_flows = read_external(rel(a["external_cashflows"]["file"])) if "external_cashflows" in a else {}
    val = date(a["valuation_date"])
    cash_cfg = a.get("cash", {})
    cost = a.get("transaction_costs_bps", 0) / 10000
    dfl = a["defaults"]
    by_rating = dfl.get("by_rating", {})
    strat = a["strategy"]
    cmin, cmax = 0.0, math.inf  # this month's floor and cap (set before each month's trades)
    min_trade = strat.get("min_trade", 0)
    templates = a["templates"]
    tidx = {tp["name"]: i for i, tp in enumerate(templates)}

    def rate_path(spec):
        if spec is None:
            return None
        if isinstance(spec, (int, float)):
            return lambda t: spec
        k = [lab for lab, _, _ in tenors].index(spec["tenor"])
        return lambda t: spec.get("scalar", 1) * cv.tenor_rate(t, k) + spec.get("spread", 0)
    cash_rate = rate_path(cash_cfg.get("rate"))
    bspec = cash_cfg.get("borrowing_rate")
    if bspec is None and isinstance(cash_cfg.get("rate"), dict):
        bspec = dict(cash_cfg["rate"]); bspec["spread"] = bspec.get("spread", 0) + 0.02
    elif bspec is None and cash_cfg.get("rate") is not None:
        bspec = cash_cfg["rate"] + 0.02
    borrow_rate = rate_path(bspec)

    def q_of(rating, own):
        ann = own if own is not None else by_rating.get(rating, dfl["rate"]) if rating else dfl["rate"]
        return 1 - (1 - ann) ** (1 / 12)

    hs = []
    for r in rows(rel(a["inforce"])):
        if r.get("source") == "external":
            paths = ext_flows[r.get("cashflow_id") or r["asset_id"]]
            accrued = float(r.get("accrued_interest") or 0)
            e = Ext(paths.get(scenario, paths.get(0)), accrued)
            e.j = e.solve_j(float(r["book_value"]))
            base = Ext(paths.get(1, paths.get(0)), accrued)  # the spread is solved on scenario 1
            e.spread = solve_decreasing(lambda s: base.dirty(0, s, cv1), float(r["market_value"]) + accrued, -0.5, 2)
            e.haircut = r.get("apply_defaults") == "true"
            b = Bond()
            b.id, b.template, b.rating, b.coupons, b.tmpl = r["asset_id"], "", r.get("rating", ""), [e.last], None
            h = Holding()
            h.b, h.ext, h.book, h.ai, h.mv, h.done = b, e, float(r["book_value"]), accrued, float(r["market_value"]), False
            h.par = sum(x[0] + x[2] for x in e.flows)
            own = r.get("default_rate", "")
            h.q = q_of(b.rating, float(own) if own else None)
            hs.append(h)
            continue
        b = Bond()
        b.tmpl = None
        b.id, b.template, b.rating = r["asset_id"], "", r.get("rating", "")
        b.floating = r["coupon_type"] == "float"
        b.par, b.coupon, b.freq = float(r["par"]), float(r["coupon_rate"]), int(r["frequency"])
        b.step = 12 // b.freq
        b.maturity = date(r["maturity_date"])
        if b.floating:
            tn = r["index"]
            b.index, b.margin = int(tn[:-1]) * (12 if tn[-1] == "y" else 1), float(r["spread"])
        b.coupons, k = [], 0
        while add_months(b.maturity, -k * b.step) > val:
            b.coupons.insert(0, month_of(val, add_months(b.maturity, -k * b.step))); k += 1
        elapsed = min(max(b.step - b.coupons[0], 0), b.step - 1)
        accrued = b.par * b.coupon / 12 * elapsed
        b.purchased = 0
        b.calibrate(0, cv, float(r["book_value"]), float(r["market_value"]), accrued)
        h = Holding()
        h.b, h.par, h.book, h.ai, h.mv, h.done, h.next = b, b.par, float(r["book_value"]), accrued, float(r["market_value"]), False, 0
        own = r.get("default_rate", "")
        h.q = q_of(b.rating, float(own) if own else None)
        hs.append(h)

    if _opening_capture is not None:
        _opening_capture(hs)

    if liability_flows is None or opening_reserve is None:
        assert out is not None and liability_flows is None and opening_reserve is None
        agg = [r for r in rows(f"{out}/aggregate_cashflows.csv") if r["group"] == "ALL"]
        liab = [float(r["net_cash_flow"]) for r in agg]
        opening_res = [float(r["opening_reserve"]) for r in rows(f"{out}/aggregate_summary.csv") if r["group"] == "ALL"][0]
    else:
        assert out is None, 'engine output and raw liability inputs cannot be mixed'
        liab, opening_res = liability_flows, opening_reserve
        assert liab and all(math.isfinite(x) for x in liab) and math.isfinite(opening_res)
    n = len(liab)
    cash = opening_res + f["initial_surplus"] - sum(h.book + h.ai for h in hs)

    def buy(t, name, par, reason, trades, ids):
        nonlocal cash
        tp = templates[tidx[name]]
        b = Bond()
        b.template, b.rating, b.freq = name, tp["rating"], tp["frequency"]
        b.step = 12 // b.freq
        term = round(tp["term_years"] * 12)
        sp = tp["spread"] if "spread" in tp else spread_at(spreads, tp["rating"], tp["term_years"])
        b.tmpl, b.table = tp, spreads
        b.coupons = list(range(t + b.step, t + term + 1, b.step))
        # Bought at par on its purchase spread: a fixed coupon is the par yield at curve + spread;
        # a floater's margin prices it at par with its resets at the forward index rates.
        d = [(1 + cv.rate(t, m - t) + sp) ** (-(m - t) / 12) for m in b.coupons]
        b.coupon = b.freq * (1 - d[-1]) / sum(d)
        b.floating = "floating" in tp
        if b.floating:
            ix = tp["floating"]["index"]
            b.index = int(ix[:-1]) * (12 if ix[-1] == "y" else 1)
            fd = sum(cv.forward(t, m - b.step - t, b.index) * dk for m, dk in zip(b.coupons, d))
            b.margin = (b.freq * (1 - d[-1]) - fd) / sum(d)
            b.coupon = cv.rate(t, b.index) + b.margin
        b.maturity = add_months(val, t + term)
        b.par, b.purchased = par, t
        b.calibrate(t, cv, par, par, 0.0, solve_spread=False)
        b.spread = sp
        base = f"{name}@{t}"
        ids[base] = ids.get(base, 0) + 1
        b.id = base if ids[base] == 1 else f"{base}#{ids[base]}"
        need = par * (1 + cost)
        assert cash - need >= -1e-9 * max(1, need), f"month {t}: buying more than cash"
        cash -= need
        h = Holding()
        h.b, h.par, h.book, h.ai, h.mv, h.done, h.next, h.q = b, par, par, 0.0, par, False, 0, q_of(b.rating, None)
        hs.append(h)
        trades.append(dict(month=t, kind="buy", holding=b.id, template=name, par=par, price=100, book_value=par, accrued_interest=0,
                           proceeds=-need, realized_gain=0, costs=par * cost, reason=reason))
        return par * cost

    def sell(t, i, frac, reason, trades):
        nonlocal cash
        h = hs[i]
        par, book, ai, mv = frac * h.par, frac * h.book, frac * h.ai, frac * h.mv
        c = cost * par
        proceeds = mv + ai - c
        gain = proceeds + c - (book + ai)
        if frac == 1:
            h.par = h.book = h.ai = h.mv = 0.0; h.done = True
        else:
            h.par -= par; h.book -= book; h.ai -= ai; h.mv -= mv
        cash += proceeds
        trades.append(dict(month=t, kind="sell", holding=h.b.id, template=h.b.template, par=par, price=100 * mv / par if par > 0 else 0,
                           book_value=book, accrued_interest=ai, proceeds=proceeds, realized_gain=gain, costs=c, reason=reason))
        return proceeds, gain, c

    def full(h):
        return h.mv + h.ai - cost * h.par

    def cover(t, short, left):
        """Sales (index, fraction of what is left) raising short by the shortfall rule; min_trade
        never leaves a shortfall: what it would is covered by selling the rest whole."""
        rule = strat["shortfall"]
        if rule == "borrow":
            return []
        rest = lambda i: left.get(i, 1)
        fl = {i: rest(i) * full(h) for i, h in enumerate(hs) if not h.done and h.ext is None and rest(i) > 0}
        live = [i for i in fl if fl[i] > 0]
        by_term = sorted(live, key=lambda i: hs[i].b.coupons[-1], reverse=(rule == "sell_longest"))
        big = lambda i, fr: rest(i) * fr * hs[i].par >= min_trade
        out, sold = [], set()

        def sell_(i, fr):
            nonlocal short
            out.append((i, min(fr, 1))); sold.add(i); short -= min(fr, 1) * fl[i]
        if rule == "sell_pro_rata":
            eligible = live
            while eligible:
                fr = min(1, short / sum(fl[i] for i in eligible))
                keep = [i for i in eligible if big(i, fr)]
                if len(keep) == len(eligible):
                    for i in eligible:
                        sell_(i, fr)
                    break
                eligible = keep
        else:
            for i in by_term:
                if short <= 0:
                    break
                fr = min(1, short / fl[i])
                if big(i, fr):
                    sell_(i, fr)
        for i in by_term:
            if short <= 1e-9 * max(1, fl[i]):
                break
            if i not in sold:
                sell_(i, short / fl[i])
        return out

    buckets = strat.get("buckets", [])

    def bucket_of(h, t):
        term = (h.b.coupons[-1] - t) / 12
        for k, bk in enumerate(buckets):
            if bk.get("ratings") and h.b.rating not in bk["ratings"]:
                continue
            lo, hi = bk.get("term_band", [0, math.inf])
            if lo < term <= hi:
                return k
        return -1

    def values(t):
        v, of, total = [0.0] * len(buckets), {}, cash - cmin
        for i, h in enumerate(hs):
            if h.done:
                continue
            x = (h.book if strat.get("measure", "market") == "book" else h.mv) + h.ai
            total += x
            if h.ext is not None:
                continue  # in T, in no bucket
            of[i] = bucket_of(h, t)
            if of[i] >= 0:
                v[of[i]] += x
        return v, of, total

    def invest(t, trades, ids):
        """Invest cash above the floor by the weights; above the cap, the excess over it at the
        least, by the template weights rescaled to 1."""
        amount = cash - cmin
        c = 0.0
        if amount <= 0:
            return c
        ws = strat["weights"]
        cw = ws.get("cash", 0.0)
        tw = sum(v for k, v in ws.items() if k != "cash")
        over = cash - cmax
        for name in sorted((k for k in ws if k != "cash"), key=lambda k: tidx[k]):
            if over > (1 - cw) * amount and tw > 0:
                par = ws[name] / tw * over / (1 + cost)
            else:
                par = ws[name] * amount / (1 + cost)
            if par > 0 and par >= min_trade:
                c += buy(t, name, par, "reinvest", trades, ids)
        return c

    F = ["par_eom", "book_value_eom", "accrued_eom", "market_value_eom", "cash_eom", "coupons", "principal", "default_losses", "interest_income",
         "amortization", "investment_expenses", "cash_interest", "borrowing_cost", "purchases_par", "sales_proceeds", "realized_gains",
         "transaction_costs", "net_investment_income", "liability_cash_flow", "earned_rate", "unrealized_gains"]
    res, trades, ids, snaps, ext_rows = [], [], {}, {}, {}
    par_dec = dfl["method"] == "par_decrement"
    prev_base = sum(h.book + h.ai for h in hs) + (cash if cash_rate or borrow_rate else 0)
    for t in range(1, n + 1):
        r = dict.fromkeys(F, 0.0)
        if cash >= 0 and cash_rate:
            r["cash_interest"] = cash * ((1 + cash_rate(t - 1)) ** (1 / 12) - 1); cash += r["cash_interest"]
        elif cash < 0 and borrow_rate:
            r["borrowing_cost"] = -cash * ((1 + borrow_rate(t - 1)) ** (1 / 12) - 1); cash -= r["borrowing_cost"]
        for h in hs:
            if h.done:
                continue
            if h.ext is not None:
                e = h.ext
                p, i, loss = e.flows[t - 1]
                acc = e.acc[t - 1]
                exp = a["investment_expense"] / 12 * h.book
                if t == e.last:
                    amort = h.par - h.book
                elif e.j is None:
                    amort = (h.par - h.book) / (e.last - t + 1)
                else:
                    amort = h.book * e.j - acc
                h.book += amort - p - loss
                h.par -= p + loss
                h.ai = 0.0 if i != 0 else h.ai + acc
                if t == e.last:
                    h.par = h.book = h.ai = 0.0; h.done = True
                surv = (1 - h.q) ** t if e.haircut else 1.0
                got = (p + i) * surv
                r["coupons"] += i * surv; r["principal"] += p * surv; r["interest_income"] += acc; r["amortization"] += amort
                r["investment_expenses"] += exp; r["default_losses"] += loss + p + i - got
                cash += got - exp
                h.mv = 0.0 if h.done else e.dirty(t, e.spread, cv) - h.ai
                continue
            b = h.b
            surv = 1.0 if par_dec else (1 - h.q) ** (t - b.purchased)
            exp = a["investment_expense"] / 12 * h.book
            loss = 0.0
            if par_dec:
                loss = h.q * (h.book + h.ai); h.par *= 1 - h.q; h.book *= 1 - h.q; h.ai *= 1 - h.q
            mat = b.coupons[-1]
            acc = h.par * b.period[h.next] / 12
            amort = (h.par - h.book) / (mat - t + 1) if b.floating else h.book * b.j - acc
            if t == mat:
                amort = h.par - h.book
            h.book += amort; h.ai += acc
            cpn = prin = 0.0
            if b.coupons[h.next] == t:
                cpn, h.ai = h.ai, 0.0; h.next += 1
            if t == mat:
                prin, h.par, h.book, h.done = h.par, 0.0, 0.0, True
            got = (cpn + prin) * surv
            loss += cpn + prin - got
            r["coupons"] += cpn * surv; r["principal"] += prin * surv; r["interest_income"] += acc; r["amortization"] += amort
            r["investment_expenses"] += exp; r["default_losses"] += loss
            cash += got - exp
            h.mv = 0.0 if h.done else b.dirty(t, b.spread_at(t), h.par, cv) - h.ai
        r["liability_cash_flow"] = liab[t - 1]
        cash += liab[t - 1]

        # Trades: Sales, Purchases, Reinvest, with the cash floor and cap from total assets now.
        total_assets = cash + sum(h.book + h.ai for h in hs if not h.done)
        cmin = max(cash_cfg.get("minimum", 0), cash_cfg.get("minimum_pct", 0) * total_assets)
        cmax = max(cmin, cash_cfg["maximum_pct"] * total_assets) if "maximum_pct" in cash_cfg else math.inf
        sales = []
        est, left = cash, {}
        if strat["kind"] == "target_mix" and t % strat.get("rebalance_months", 12) == 0:
            v, of, total = values(t)
            if total > 0:
                left = {i: 1.0 for i in range(len(hs))}
                for k, bk in enumerate(buckets):
                    if v[k] <= 0 or v[k] / total <= strat["targets"][bk["name"]] + strat["tolerance"]:
                        continue
                    fr = (v[k] - strat["targets"][bk["name"]] * total) / v[k]
                    for i in range(len(hs)):
                        if of.get(i, -1) != k or fr * hs[i].par < min_trade:
                            continue
                        sales.append((i, fr, "rebalance")); est += fr * (hs[i].mv + hs[i].ai - cost * hs[i].par); left[i] = 1 - fr
        if cmin - est > 0:
            sales += [(i, fr, "shortfall") for i, fr in cover(t, cmin - est, left)]
        for i, fr, why in sales:
            p, g, c = sell(t, i, fr, why, trades)
            r["sales_proceeds"] += p; r["realized_gains"] += g; r["transaction_costs"] += c
        if strat["kind"] == "target_mix" and t % strat.get("rebalance_months", 12) == 0:
            v, of, total = values(t)
            investable = cash - cmin
            if total > 0 and investable > 0:
                need = [max(0.0, strat["targets"][bk["name"]] * total - v[k]) if v[k] / total < strat["targets"][bk["name"]] - strat["tolerance"] else 0.0
                        for k, bk in enumerate(buckets)]
                spend = sum(x * (1 + cost) for x in need)
                scale = investable / spend if spend > investable else 1.0
                for k, bk in enumerate(buckets):
                    if need[k] <= 0:
                        continue
                    par = scale * need[k] / len(bk["templates"])
                    if par < min_trade:
                        continue
                    for name in bk["templates"]:
                        r["transaction_costs"] += buy(t, name, par, "rebalance", trades, ids); r["purchases_par"] += par
        before = len(trades)
        r["transaction_costs"] += invest(t, trades, ids)
        r["purchases_par"] += sum(x["par"] for x in trades[before:])

        r["net_investment_income"] = (r["interest_income"] + r["amortization"] - r["investment_expenses"] - r["default_losses"]
                                      + r["cash_interest"] - r["borrowing_cost"] - r["transaction_costs"])
        if month_end_cash_flow is not None:
            extra = month_end_cash_flow(t - 1, r)
            assert math.isfinite(extra), 'nonfinite raw month-end cash flow'
            r["liability_cash_flow"] += extra
            cash += extra
        for h in hs:
            r["par_eom"] += h.par; r["book_value_eom"] += h.book; r["accrued_eom"] += h.ai; r["market_value_eom"] += h.mv
        r["cash_eom"] = cash
        r["earned_rate"] = (1 + r["net_investment_income"] / prev_base) ** 12 - 1 if prev_base > 0 else 0.0
        r["unrealized_gains"] = r["market_value_eom"] - r["book_value_eom"]
        prev_base = r["book_value_eom"] + r["accrued_eom"] + (cash if cash_rate or borrow_rate else 0)
        res.append(r)
        if t in snapshot_months:
            snaps[t] = alm(t, hs, cash, liab, cv, tenors)
        if t % 12 == 11:
            for h in hs:
                if h.ext is not None and not h.done:
                    ext_rows[(t, h.b.id)] = dict(par=h.par, book_value=h.book, accrued_interest=h.ai, market_value=h.mv)
    return res, trades, snaps, ext_rows


# ---------------------------------------------------------------- analytics

def flows_of(h, t, cv):
    if h.ext is not None:
        e = h.ext
        return [f[0] + f[1] for f in e.flows[t:]], e.spread
    b = h.b
    cf = [0.0] * (b.coupons[-1] - t)
    for i, u in enumerate(b.coupons):
        if u <= t:
            continue
        rate = b.valued(i, t, cv)
        cf[u - t - 1] += h.par * rate / b.freq + (h.par if i == len(b.coupons) - 1 else 0)
    return cf, b.spread_at(t)


def stream_of(h, t, cv):
    """A holding's flows as a function of the curve: a floater's rebuilt on each (bumped) curve."""
    if h.ext is None and h.b.floating:
        return lambda c: flows_of(h, t, c)
    f = flows_of(h, t, cv)
    return lambda c: f


def alm(t, hs, cash, liab, cv, tenors):
    live = [h for h in hs if not h.done and (h.par != 0 or h.ext is not None)]
    ext = [stream_of(h, t, cv) for h in hs if not h.done and h.ext is not None]
    return alm_metrics(t, cv, tenors, [stream_of(h, t, cv) for h in live], cash, liab, ext)



def opening_book_yield(fin, *, asset=None, scenario=2):
    """Annual opening book yield from calibrated raw holdings, before defaults.

    Cash is excluded. Income is the first month's accrual plus amortization
    before expenses/defaults, weighted by opening book value. The one-month
    rebuild reuses the exact raw holding calibration in rebuild; it does not
    read engine output or change rebuild's four-result return value.
    """
    opening = []
    def capture(holdings):
        income = book = 0.0
        for h in holdings:
            if h.book <= 0:
                continue
            b = h.b
            if h.ext is not None:
                e = h.ext
                accrual = e.acc[0] if e.acc else 0.0
                if e.last <= 1:
                    first = accrual + h.par - h.book
                elif e.j is None:
                    first = accrual + (h.par - h.book) / e.last
                else:
                    first = h.book * e.j
            elif not b.floating and b.coupons[-1] > 1:
                first = h.book * b.j
            else:
                accrual = h.par * b.period[0] / 12
                if b.coupons[-1] <= 1:
                    first = accrual + h.par - h.book
                else:
                    first = accrual + (h.par - h.book) / b.coupons[-1]
            income += first
            book += h.book
        assert math.isfinite(book) and math.isfinite(income)
        opening.append((1 + income / book) ** 12 - 1 if book > 0 else 0.0)
    rebuild(fin, asset=asset, liability_flows=[0.0], opening_reserve=0.0, scenario=scenario,
            snapshot_months=(), _opening_capture=capture)
    assert len(opening) == 1 and math.isfinite(opening[0])
    return opening[0]
