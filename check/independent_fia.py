"""Independent check of fixed indexed annuities (FIA).

Runs the Go engine on the FIA test fixtures and recomputes every cell month
by month from the raw files (the index levels and interest rate scenario
CSVs, the mortality tables, the in-force CSVs) and the engine's method, with no code shared with
the engine: each strategy's account, its index return and credit by method
(cap, participation, spread, trigger, fixed, specified, monthly sum), the
spread before or after participation, point-to-point and monthly average
measures, the term in progress with its index return to date,
current-rate overrides, the option budget, pro rata withdrawals
and fees, premiums split by the record's premium allocation (else the values'
shares, the basis' default allocation, or equally) with the premium bonus,
exhaustion, mortality (2012 IAM Period x Scale G2, generational), surrenders
with dynamic lapse on the fixed strategy's rate, annuitizations, the
surrender value (surrender charge and market value adjustment above the free
amount, minimum cash value floor), every exit (death, annuitization, surrender,
an exhausted account value) paying at least the minimum cash value with the
top-up in mcv_top_up (SPEC_41), partial withdrawals at most the cash value at
the start of the month, the opening cash value (that surrender value at the
valuation date), expenses and commissions, the net cash flow (annuitizations'
account value paid out as annuitization benefits), the PVs, and opening and
every-month prospective cash-flow reserves directly summed from raw flows.

Nine runs including load/multiplier/3m-tenor, short-index and high-discount
variants, and floor_times: five bases with a negative floor and a credit
multiplier on SP500_CAP, refused by the engine when floor x multiplier is
-1 or below in some policy year (the error naming the first such year, the
multiplier's last value repeating) and run otherwise (SPEC_40g).

The runs:
  fia       testdata/liability_assumptions_fia.yaml, single premium, scenario 1
  fia_flex  testdata/fia_flex.yaml, flexible premium with a bonus, a policy fee,
            a rider fee and dynamic lapse, scenario 1
  fia_down  the single premium basis on scenario 3 (falling rates, a falling
            index for five years)
  fia_hedge, fia_hedge_held_not_included  fia_budget with the hedge's cash flows (OB2):
            each index strategy's cost (its option budget, at a term's start) and payoff
            ((credited rate - floor, not below 0) x its value at the term's start, the
            month the next term starts), in the net cash flow, the PVs and the reserves;
            the payoff of the options held at the valuation date included, then not
  fia_budget  the single premium basis on scenario 2 (rising rates), SP500_CAP and
            SPEC_3Y made specified strategies crediting their option budget (OB1):
            the 5-year rate less 1% read at each term's start, and the budget by
            policy year, each grown over the term at the scenario's rate for the
            term's length, read between the file's columns (OB2)
  starter   a reference test case (testdata/starter_fia.yaml, a copy of
            testdata/examples_legacy/fia): fixed, cap and trigger buckets on its own
            index path, an in-force contract and a new sale whose premium is
            split by its strategy_premium_allocation
  fia_horizon  fia with lapse_at_horizon: true: every contract still in force
            at the end of the last month lapses then, paid its account value
            at the month-end gross (no surrender charge or minimum cash value
            floor), discounted a full month, with no account value or
            contract in force left (the strategies' own columns keep their
            month-end values)

The primary records are all 11 in modelpoints_fia.csv and all 4 in
modelpoints_fia_flex.csv. GLWB is not independently recomputed here:
modelpoints_fia_glwb.csv: ROLLUP_F58, STARTED_M68, RATCHET_F62,
EXHAUST_M75, MONEYNESS_M70, NEW_F60, YOUNG_F50; and
modelpoints_fia_glwb_income.csv: BONUS_F58, WAIT_M57, STARTED_F66,
YOUNG_M50. Those 11 records remain named blockers for a GLWB raw reserve
check; this script neither substitutes nor claims their reserves.

The bases (strategies, contract terms, lapse, expenses, commissions,
premium bonus, dynamic lapse) are read from each run's own YAML, with
extends and varies-by rules resolved per record, so the fixtures are the
only copy. It reads shipped 3m/5y/10y curves. Needs PyYAML.
Usage, from the repo root: python3 check/independent_fia.py ."""
import csv, sys, os, subprocess, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import one_sex  # noqa: E402
from _lib.paid import effective_issue, paid_months  # noqa: E402
import yaml
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.indexed_raw import prospective, read_unique, compare, mutation_probes
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
START = dt.date(2026, 2, 1)
N = 600

# --- the bases, read from the fixtures' YAML ------------------------------------------

# The engine reports no per-policy value once the policy has gone: from the
# first month no policy is in force at its start (below 1e-9, after some
# were), these are 0.
PER_POLICY = ("face", "rop_amount", "death_benefit_per_policy", "cash_value_per_policy_eom", "net_amount_at_risk", "corridor_binding",
              "wx_monthly", "commission_base_per_policy", "pua_cash_value_per_policy_eom")


def clear_gone(rows):
    seen = False
    for r in rows:
        n = r.get("inforce_bom", 0.0) + r.get("rpu_inforce_bom", 0.0) + r.get("certain_inforce_bom", 0.0)
        if n >= 1e-9:
            seen = True
        elif seen:
            for k in r:
                if k in PER_POLICY or (k.startswith("sg_") and k.endswith("_pass")) or k in ("av_exhausted", "holding_guarantee") or \
                        (k.startswith("shadow_") and k.endswith("_value_at_timing")):
                    r[k] = "" if k == "holding_guarantee" else 0.0
    return rows

def load_yaml(path):
    """A liability assumptions file, merged over the file it extends: a map
    merges key by key, a list or value replaces, and ~ removes a key."""
    doc = yaml.safe_load(open(path))
    base = doc.pop("extends", None)
    if base is None:
        return doc
    def merge(a, b):
        for k, v in b.items():
            if v is None:
                a.pop(k, None)
            elif isinstance(v, dict) and isinstance(a.get(k), dict):
                merge(a[k], v)
            else:
                a[k] = v
        return a
    return merge(load_yaml(os.path.join(os.path.dirname(path), base)), doc)

SEXES = {"m": "M", "male": "M", "f": "F", "female": "F"}

def resolve(x, mp):
    """x with every varies-by rule list replaced by the value of the first
    rule matching the policy (sex, issue age and plan, as the fixtures use)."""
    if isinstance(x, dict):
        return {k: resolve(v, mp) for k, v in x.items()}
    if isinstance(x, list) and x and all(isinstance(r, dict) and "value" in r for r in x):
        for r in x:
            unknown = set(r) - {"value", "sex", "plan", "issue_age"}
            assert not unknown, f"rule keys {unknown} are not handled by this check"
            plans = r.get("plan", [])
            plans = [plans] if isinstance(plans, str) else plans
            age = r.get("issue_age")
            if (("sex" not in r or SEXES[str(r["sex"]).lower()] == mp["sex"]) and (not plans or mp["plan_code"] in plans)
                    and (age is None or age[0] <= int(mp["issue_age"]) <= age[1])):
                return resolve(r["value"], mp)
        raise ValueError(f"{mp['id']}: no rule matches")
    if isinstance(x, list):
        return [resolve(v, mp) for v in x]
    return x

def five_year(src, what):
    """A rate source reading a shipped curve tenor: (tenor, scalar, spread)."""
    assert src.get("tenor") in ("3m", "5y", "10y"), f"{what}: unknown tenor"
    return (src["tenor"], src.get("scalar", 1.0), src.get("spread", 0.0))

def strategy(s):
    """One strategy of the basis, its defaults filled in."""
    vec = lambda by_year, scalar, default: s[by_year] if by_year in s else [s[scalar]] if scalar in s else default
    index, measure, dy = None, "point_to_point", 0.0
    if "index" in s:
        x = s["index"]
        if isinstance(x, str):
            index = ("scenario", x)
        elif "specified_by_policy_year" in x:
            index = ("specified", x["specified_by_policy_year"])
        else:
            index = ("scenario", x.get("name", x.get("scenario")))
            measure = x.get("measure", "point_to_point")
            dy = x.get("dividend_yield", 0.0)  # a total-return index: levels k months in times (1 - dy)^(k/12)
    declared = s.get("declared_rate_by_policy_year")
    if isinstance(declared, dict):
        declared = ("tenor",) + five_year(declared, s["name"])
    elif declared is not None:
        declared = ("by_year", declared)
    # a specified strategy crediting its option budget (OB1): renewal with budget alone
    budget_credit = None
    if s["method"] == "specified" and "renewal" in s:
        bud = (s["renewal"] or {}).get("budget")
        if bud is None:
            budget_credit = ("rate", None, 0.0, 0.0)  # blank: a budget of 0
        elif bud == "specified":
            budget_credit = ("specified",)
        elif "rate" in bud:
            budget_credit = ("rate",) + five_year(bud["rate"], s["name"])
        else:  # an earned rate on a tenor less a target spread
            tenor, scalar, spread = five_year(bud["earned_rate"], s["name"])
            budget_credit = ("rate", tenor, scalar, spread - bud.get("target_spread", 0.0))
    return dict(name=s["name"], method=s["method"], budget_credit=budget_credit, term=s.get("term_months", 0), index=index, measure=measure, dy=dy, cap=s.get("cap_by_policy_year"),
                mcap=s.get("monthly_cap_by_policy_year"), mult=s.get("credit_multiplier_by_policy_year") or [],
                par=vec("participation_by_policy_year", "participation", [1.0]), spread=vec("spread_by_policy_year", "spread", [0.0]),
                spread_first=s.get("spread_applies") == "before_participation",
                floor=s.get("floor", 0.0), trig=s.get("trigger_rate_by_policy_year"), level=s.get("trigger_level", 0.0),
                declared=declared, credit=s.get("credit_by_policy_year"), budget=s.get("option_budget_pct_by_policy_year", []))

def basis(doc):
    """The basis for one policy, from its resolved YAML (resolve)."""
    f, ex, cm = doc["fixed_indexed_annuity"], doc["expenses"], doc["commissions"]
    prem = doc.get("premium") or {}
    c = f.get("contract") or {}  # format version 2: the contract terms' block
    mcv = c.get("minimum_cash_value") or {}
    mva = c.get("market_value_adjustment") or {}
    strategies = [strategy(s) for s in f["strategies"]]
    reference = mva.get("reference_rate", next((s["floor"] for s in strategies if s["method"] == "fixed"), None))
    if reference is None or not mva.get("market_rate"):
        mva = None
    else:
        mva = dict(mva, reference_rate=reference)
    lapse = doc.get("lapse") or {}
    dyn = lapse.get("dynamic")
    if dyn:
        dyn = dict(market=five_year(dyn["market_rate"], "dynamic_lapse"), sens=dyn["sensitivity"], floor=dyn["floor"], cap=dyn["cap"])
    return dict(
        scenario=f.get("scenario", 1), disc=doc["discount_rate"], tau=0.5, infl=ex["inflation"],
        lapse=lapse["rates_by_policy_year"], maint=ex["per_policy_annual"], maint_av=ex.get("pct_of_av", 0.0),
        acq_pp=ex["acquisition"]["per_policy"], acq_fy=ex["acquisition"]["pct_of_first_year_premium"],
        upfront=cm["upfront_pct_of_premium"], trail=cm["trail_pct_of_premium_by_policy_year"],
        upfront_av=cm.get("upfront_pct_of_av", 0.0), trail_av=cm.get("trail_pct_of_av_by_policy_year", []),
        sc=c["surrender_charge_by_policy_year"], free=c.get("free_withdrawal", 0.0), ann=c.get("annuitization_rate", 0.0),
        pw=c.get("partial_withdrawal_by_policy_year", []), policy_fee=c.get("policy_fee", 0.0), rider=f.get("rider_fee_pct_of_av", 0.0),
        mcv=(mcv.get("premium_pct", 0.0), mcv.get("rate", 0.0), mcv.get("annual_fee", 0.0)),
        flexible=f.get("premium_type", "single") == "flexible", bonus=prem.get("bonus_by_policy_year", []),
        load=prem.get("front_end_load_by_policy_year", []),
        dyn=dyn, strategies=strategies, mva=mva,
        free_on_surrender=c.get("free_withdrawal_on_full_surrender", True),
        default_alloc=f.get("default_premium_allocation") or {},
        hedge=(yes((f.get("hedge") or {}).get("cash_flows")), yes((f.get("hedge") or {}).get("term_in_progress_payoff"))))

def yes(x):
    """A yes/no value as a file writes it: true, or the text "true"."""
    return x is True or str(x).strip().lower() == "true"

OVERRIDE = {"cap": "cap", "participation": "par", "spread": "spread", "trigger": "trig", "specified": "credit", "fixed": "declared",
            "monthly_sum": "mcap"}

# --- raw files -------------------------------------------------------------------
def column(p):
    rows = list(csv.reader(open(p)))[1:]
    return {int(r[0]): float(r[1]) for r in rows}
IAM = {s: column(one_sex(f"{root}/tables/USA_Mortality/2012_iam_period_anb.csv", n)) for s, n in (("M", "male"), ("F", "female"))}
G2 = {s: column(one_sex(f"{root}/tables/USA_Improvements/scale_g2_anb.csv", n, ["age", "2012"])) for s, n in (("M", "male"), ("F", "female"))}
near = lambda tbl, age: tbl[min(max(age, min(tbl)), max(tbl))]

def scenario_table(path, value_cols):
    """{scenario: [values by month]}, a skipped month repeating the one before."""
    out = {}
    for r in csv.DictReader(open(path)):
        s, t = int(r["scenario"]), int(r.get("month", r.get("time")))
        path_ = out.setdefault(s, [])
        while len(path_) < t:
            path_.append(path_[-1])
        path_.append({c: float(r[c]) for c in value_cols})
    return out
LEVELS = scenario_table(f"{td}/index_scenarios.csv", ["SP500", "NDX"])
RATES = scenario_table(f"{td}/interest_scenarios_3.csv", ["3m", "5y", "10y"])
level = lambda sc, idx, m: LEVELS[sc][min(m, len(LEVELS[sc]) - 1)][idx]
rate_tenor = lambda sc, t, tenor: RATES[sc][min(t, len(RATES[sc]) - 1)][tenor]
TENOR_MONTHS = [("3m", 3), ("5y", 60), ("10y", 120)]  # the file's columns, in months

def growth(sc, t, months):
    """What a strategy crediting its option budget grows the budget by over a term of months
    starting at projection time t (OB2): (1 + g)^(months/12), g the scenario's rate at t for a
    tenor of the term's length, straight between the file's columns and flat outside them."""
    pts = [(m, rate_tenor(sc, t, k)) for k, m in TENOR_MONTHS]
    if months <= pts[0][0]:
        g = pts[0][1]
    elif months >= pts[-1][0]:
        g = pts[-1][1]
    else:
        (m0, r0), (m1, r1) = next((a, c) for a, c in zip(pts, pts[1:]) if a[0] <= months <= c[0])
        g = r0 + (months - m0) / (m1 - m0) * (r1 - r0)
    return (1 + g) ** (months / 12)

def qx(sex, age, year):
    """2012 IAM Period with Scale G2 from 2012, generational."""
    if age > max(IAM[sex]) or near(IAM[sex], age) >= 1:
        return 1.0  # no life outlives the table: its end survives the improvement
    f = 1.0
    for _ in range(2013, year + 1):
        f *= 1 - near(G2[sex], age)
    return min(1.0, near(IAM[sex], age) * f)

monthly = lambda a: 1 - (1 - a) ** (1 / 12)
by_year = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}

def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)

# --- one strategy's credits ---------------------------------------------------------
def budget_at(sc, s, t, py):
    """A strategy's option budget for a term starting at projection time t (0 for the term in
    progress at the start) in policy year py: the budget by policy year, or the rate source
    read from the scenario at t; a strategy crediting its budget's, floored at 0."""
    bc = s["budget_credit"]
    if bc is None:
        return by_year(s["budget"], py)
    if bc[0] == "specified":
        return max(0.0, by_year(s["budget"], py))
    if bc[1] is None:
        return 0.0
    return max(0.0, bc[2] * rate_tenor(sc, t, bc[1]) + bc[3])


def strategy_path(b, s, sex, D, start, override, to_date=0.0):
    """Credited rate by projection month (the term rate at a term end, 0 between;
    a fixed strategy's annual rate every month), and the index return of each term
    (with the return to date of the term in progress, compounded point to point or
    added to a monthly sum)."""
    sc = b["scenario"]
    rates, returns = [0.0] * N, [0.0] * N
    if s["method"] == "fixed":
        cur = 0.0
        for t in range(N):
            dur = D + t
            if t == 0 or dur % 12 == 0:
                d = s["declared"]
                if t == 0 and override is not None:
                    cur = override
                elif d[0] == "by_year":
                    cur = by_year(d[1], dur // 12 + 1)
                else:
                    cur = d[2] * rate_tenor(sc, t, d[1]) + d[3]
                cur = max(s["floor"], cur)
            rates[t] = cur
        return rates, returns
    M, first = s["term"], True
    for t in range(N):
        dur = D + t
        if (dur + 1 - start) % M:
            continue
        py = max(dur + 1 - M, 0) // 12 + 1  # the policy year the term started in
        frm, to = max(t + 1 - M, 0), t + 1
        p = {k: (by_year(s[k], py) if s[k] is not None else None) for k in ("cap", "par", "spread", "trig", "credit", "mcap")}
        if first and override is not None:
            p[OVERRIDE[s["method"]]] = override
        m = s["method"]
        r = 0.0
        if s["index"] and s["index"][0] == "scenario":
            idx, g = s["index"][1], 1 - s["dy"]
            if m == "monthly_sum":  # the capped monthly moves, negative months uncapped
                r = (to_date if first else 0.0) + sum(min(p["mcap"], level(sc, idx, j) / level(sc, idx, j - 1) * g ** (1 / 12) - 1) for j in range(frm + 1, to + 1))
            elif s["measure"] == "monthly_average":  # the start level excluded
                r = sum(level(sc, idx, j) * g ** ((j - frm) / 12) for j in range(frm + 1, to + 1)) / (to - frm) / level(sc, idx, frm) - 1
            else:
                r = level(sc, idx, to) / level(sc, idx, frm) * g ** ((to - frm) / 12) - 1
                if first and to_date:
                    r = (1 + to_date) * (1 + r) - 1
        elif s["index"]:
            r = by_year(s["index"][1], py)
        if m == "monthly_sum":
            c = max(s["floor"], r)
        elif m in ("cap", "participation", "spread"):
            c = max(s["floor"], p["par"] * (r - p["spread"]) if s["spread_first"] else p["par"] * r - p["spread"])
            if p["cap"] is not None:
                c = min(p["cap"], c)
        elif m == "trigger":
            c = max(s["floor"], p["trig"]) if r >= s["level"] else s["floor"]
        else:  # specified: the credit by policy year, or the term's option budget (OB1) grown over the term (OB2)
            x = p["credit"]
            if s["budget_credit"] is not None and not (first and override is not None):
                x = budget_at(sc, s, max(t + 1 - M, 0), py) * growth(sc, max(t + 1 - M, 0), M)
            c = max(s["floor"], x)
        rates[t] = c * by_year(s["mult"], py) if s["mult"] else c
        if m != "specified":
            returns[t] = r
        first = False
    return rates, returns

def market_adjustment(b, dur, t, charge):
    """The contract's adjustment at a point from issue, using that month's market rate."""
    mva = b["mva"]
    if not mva:
        return 0.0
    period = mva.get("period_months", 12)
    left = period - (dur % period if mva.get("renews") else dur)
    if left <= 0:
        return 0.0
    market = mva["market_rate"]
    j = rate_tenor(b["scenario"], t, market["tenor"]) if "tenor" in market else market.get("rate", 0.0)
    j = j * market.get("scalar", 1.0) + market.get("spread", 0.0)
    i, n = mva["reference_rate"], left / 12
    adj = (i - j) * n if mva.get("formula") == "linear" else ((1 + i) / (1 + j)) ** n - 1
    adj = min(mva.get("cap", float("inf")), max(mva.get("floor", -float("inf")), adj))
    return min(charge, max(-charge, adj)) if mva.get("limit_to_surrender_charge") else adj


# --- one cell -----------------------------------------------------------------------
def project(doc, mp):
    b = basis(resolve(doc, mp))
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, START)
    PAID = paid_months(issue, VAL)  # the policy months whose premiums were paid before the start
    sex, x = mp["sex"], int(mp["issue_age"])
    L, P = float(mp["policy_count"]), float(mp["modal_premium"])
    names = mp["strategies"].split("|")
    vals = [float(v) for v in mp["strategy_values"].split("|")]
    total = sum(vals)
    # each premium's split: the record's strategy_premium_allocation; else the values' shares when
    # any is non-zero; else the basis' default_premium_allocation (by name); else equal shares
    if mp.get("strategy_premium_allocation"):
        shares = [float(v) for v in mp["strategy_premium_allocation"].split("|")]
    elif total > 0:
        shares = [v / total for v in vals]
    elif b["default_alloc"]:
        shares = [b["default_alloc"][n] for n in names]
    else:
        shares = [1 / len(vals)] * len(vals)
    overrides = [None] * len(names)
    if mp.get("strategy_current_rates"):
        overrides = [float(v) if v.strip() else None for v in mp["strategy_current_rates"].split("|")]
    to_date = [0.0] * len(names)
    if mp.get("strategy_term_returns_to_date"):
        to_date = [float(v) if v.strip() else 0.0 for v in mp["strategy_term_returns_to_date"].split("|")]
    elapsed = int(mp["term_months_elapsed"]) if mp.get("term_months_elapsed") else D
    strat = [next(s for s in b["strategies"] if s["name"] == n) for n in names]
    starts = [(D - elapsed) % s["term"] if s["term"] else 0 for s in strat]
    paths = [strategy_path(b, s, sex, D, st, o, td_) for s, st, o, td_ in zip(strat, starts, overrides, to_date)]
    av = vals[:]  # per policy, by strategy
    tau = b["tau"]
    flexible = b["flexible"]
    step = STEP.get(mp["premium_mode"], 0); pay = int(mp["pay_years"])
    premium_at = lambda dur: P if (dur == 0 if not flexible else dur % step == 0 and dur < pay * 12) else 0.0
    pct, mrate, mfee = b["mcv"]
    gto, gafter = (1 + mrate) ** (tau / 12), (1 + mrate) ** ((1 - tau) / 12)
    if mp.get("minimum_cash_value"):
        g = float(mp["minimum_cash_value"])
    else:  # rebuilt from the premiums before the projection start, no withdrawals
        g = pct * P if not flexible and PAID > 0 else 0.0
        for m in range(D):
            g = max(g * gto + (pct * premium_at(m) if flexible else 0.0) - mfee / 12, 0) * gafter
        for m in range(D, PAID if flexible else D):  # the month in progress, paid before the start
            g += pct * premium_at(m)
    # the cash value at the valuation date (the start of month 1, before its premium, withdrawals,
    # fees, interest and credits): the surrender value of the opening strategy values, floored at the
    # minimum cash value then
    py0 = D // 12 + 1
    charge0 = by_year(b["sc"], py0) if py0 <= len(b["sc"]) else 0.0
    free = b["free"] if b["free_on_surrender"] else 0.0
    adjustment0 = market_adjustment(b, D, 0, charge0)
    opening = L * max(free * total + (1 - free) * total * (1 - charge0 + adjustment0), g)
    fixed_k = next((k for k, s in enumerate(strat) if s["method"] == "fixed"), None)
    v = (1 + b["disc"]) ** (-1 / 12)
    rows = []
    sc = b["scenario"]
    # the hedge (OB2): each index strategy buys its term's options at the term's start (its option
    # budget) and receives at the term's end, when the next starts, (credited rate - floor, not below 0)
    # x its value at the term's start; a term ending after the last month has neither; the term in
    # progress pays on its value at the valuation date, only when the payoff of the options held then
    # is included. payoffs[k][m] is strategy k's payoff in month m, written when its term starts.
    hedge_on, hedge_held = b["hedge"]
    payoffs = [[0.0] * (N + 1) for _ in strat]
    cv_bom = opening / L if L > 0 else 0.0  # the cash value per policy at the start of the month
    for t in range(N):
        dur = D + t; py = dur // 12 + 1; year = (START.month - 1 + t) // 12 + START.year
        att = x + py - 1
        q = qx(sex, att, year)
        w_base = min(1.0, max(0.0, by_year(b["lapse"], py)))
        w = w_base
        if b["dyn"]:
            d = b["dyn"]
            market = d["market"][1] * rate_tenor(sc, t, d["market"][0]) + d["market"][2]
            factor = min(d["cap"], max(d["floor"], 1 + d["sens"] * (market - paths[fixed_k][0][t])))
            w = min(1.0, max(0.0, w_base * factor))
        qm, wm, am = monthly(q), monthly(w), monthly(b["ann"])
        # monthly growth: a fixed strategy at its declared rate, an index strategy none
        i = [(1 + p[0][t]) ** (1 / 12) - 1 if s["method"] == "fixed" else 0.0 for s, p in zip(strat, paths)]
        prem = premium_at(dur) if dur >= PAID else 0.0  # none projected for a month paid before the start
        load = prem * by_year(b["load"], py)
        net = prem - load + prem * by_year(b["bonus"], py)
        avs = sum(av)
        pre = [a * (1 + ik) ** tau + net * sh for a, ik, sh in zip(av, i, shares)]
        sum_pre = sum(pre)
        withdrawal = min(avs * by_year(b["pw"], py) / 12, cv_bom)  # at most the cash value at the start of the month
        fees = avs * b["rider"] / 12 + b["policy_fee"] / 12
        deduct = withdrawal + fees
        exhausted = deduct >= sum_pre
        if exhausted and deduct > 0:
            cut = max(sum_pre, 0) / deduct
            withdrawal, fees, deduct = withdrawal * cut, fees * cut, deduct * cut
        avt_k = [0.0 if exhausted else p_ - deduct * p_ / sum_pre for p_ in pre]
        avt = sum(avt_k)
        deaths = L * qm; surr = (L - deaths) * wm; anns = (L - deaths - surr) * am
        stay = L - deaths - surr - anns
        zero = stay if exhausted else 0.0
        stay -= zero
        end_k, credit_k = [], []
        for k, s in enumerate(strat):
            e = avt_k[k] * (1 + i[k]) ** (1 - tau)
            c = e * paths[k][0][t] if s["method"] != "fixed" else 0.0
            end_k.append(e + c); credit_k.append(c)
        # surrender value at tau: the free amount as it is, the rest less the charge
        charge = by_year(b["sc"], py) if py <= len(b["sc"]) else 0.0
        g_at = max(g * gto + pct * prem - withdrawal - mfee / 12, 0)
        adj = market_adjustment(b, dur + tau, t, charge)
        before = max(free * avt + (1 - free) * avt * (1 - charge), g_at)
        paid = max(free * avt + (1 - free) * avt * (1 - charge + adj), g_at)
        free_for_month = avs * b["free"] / 12
        withdrawal_mva = max(-withdrawal, max(0.0, withdrawal - free_for_month) * adj)
        withdrawal_paid = withdrawal + withdrawal_mva
        g = g_at * gafter
        # every exit pays at least the minimum cash value at tau (SPEC_41): death, annuitization and an
        # exhausted account value (0 at tau) max(avt, the minimum); a surrender its cash value, as above.
        # The minimum over the account value is a top-up, so the surrender charge is never negative for it
        floor = max(avt, g_at)
        top = (deaths + anns + zero) * (floor - avt) + surr * max(paid - avt, 0.0)
        # the cash value at the month-end, of the contracts staying: their strategies' value then (after
        # the credits), less the surrender charge of the policy month starting then, floored at the
        # minimum cash value grown to the month-end
        av_e = sum(end_k) if stay > 0 else 0.0
        dur_e = dur + 1; py_e = dur_e // 12 + 1
        charge_e = by_year(b["sc"], py_e) if py_e <= len(b["sc"]) else 0.0
        adj_e = market_adjustment(b, dur_e, t + 1, charge_e)
        paid_e = max(free * av_e + (1 - free) * av_e * (1 - charge_e + adj_e), g)
        # option budget: at the start of each index strategy's term
        budget = []
        for k, s in enumerate(strat):
            ob = 0.0
            if s["term"] and (s["budget"] or s["budget_credit"]) and (dur - starts[k]) % s["term"] == 0:
                ob = budget_at(b["scenario"], s, t, py) * L * (av[k] + net * shares[k])
            budget.append(ob)
        hedge_cost = [0.0] * len(strat)
        for k, s in enumerate(strat):
            M = s["term"]
            if not hedge_on or s["method"] == "fixed" or not M:
                continue
            if (dur - starts[k]) % M == 0 and t + M < N:
                hedge_cost[k] = budget[k]
                payoffs[k][t + M] = max(0.0, paths[k][0][t + M - 1] - s["floor"]) * L * (av[k] + net * shares[k])
            if t == 0 and hedge_held and (dur - starts[k]) % M != 0:
                end = next(j for j in range(M) if (D + j + 1 - starts[k]) % M == 0)
                if end + 1 < N:
                    payoffs[k][end + 1] = max(0.0, paths[k][0][end] - s["floor"]) * L * av[k]
        hedge_cash = sum(payoffs[k][t] for k in range(len(strat))) - sum(hedge_cost)
        infl = (1 + b["infl"]) ** (t / 12)
        prems = L * prem
        maint = L * b["maint"] / 12 * infl + L * avs * b["maint_av"] / 12
        acq = (prems * b["acq_fy"] if py == 1 else 0.0) + (L * b["acq_pp"] * infl if dur == 0 and PAID == 0 else 0.0)
        up = prems * b["upfront"] + L * avs * b["upfront_av"] / 12 if py == 1 else 0.0
        tr = prems * by_year(b["trail"], py - 1) + L * avs * by_year(b["trail_av"], py - 1) / 12 if py > 1 else 0.0
        stay_av = [stay * e for e in end_k]
        r = dict(
            inforce_bom=L, deaths=deaths, lapses=surr + zero, annuitizations=anns, wx_annual=w,
            credited_rate=paths[0][0][t] if strat[0]["method"] == "fixed" or (dur + 1 - starts[0]) % strat[0]["term"] == 0 else 0.0,
            account_value_bom=L * avs, premiums=prems, front_end_loads=L * load, partial_withdrawals=L * withdrawal_paid,
            death_benefits=deaths * floor, annuitization_av=anns * floor, cash_value_per_policy_eom=paid_e,
            surrenders=surr * paid + L * withdrawal_paid + zero * floor, surrender_charges=surr * max(avt - before, 0.0),
            mva=surr * (paid - before) + L * withdrawal_mva, account_value_eom=sum(stay_av),
            interest_credited=sum(stay_av) - L * avs - L * net + L * withdrawal + L * fees + (deaths + surr + anns) * avt,
            expenses=maint + acq, commissions=up + tr, premium_bonuses=L * prem * by_year(b["bonus"], py),
            index_credits=sum(stay * c for c in credit_k), option_budget=sum(budget),
            # the annuitizing contracts' account value is paid out: an annuitization benefit
            net_cash_flow=prems - (deaths + anns + zero) * floor - (maint + acq) - (up + tr) - surr * paid - L * withdrawal_paid + hedge_cash,
            pv_net_cash_flow=(prems - (deaths + anns + zero) * floor - (maint + acq) - (up + tr) - surr * paid - L * withdrawal_paid + hedge_cash) * v ** (t + tau),
            discount_factor_mid=v ** (t + tau), _stay=stay)
        if pct > 0:  # a line with a minimum cash value: the top-up column
            r["mcv_top_up"] = top
        if hedge_on:
            r["hedge_cost"], r["hedge_payoff"] = sum(hedge_cost), sum(payoffs[k][t] for k in range(len(strat)))
        for k, s in enumerate(strat):
            n = s["name"]
            r[f"av_{n}"] = stay_av[k]
            r[f"index_credit_{n}"] = stay * credit_k[k]
            r[f"option_budget_{n}"] = budget[k]
            r[f"term_return_{n}"] = paths[k][1][t]
            r[f"credited_rate_{n}"] = paths[k][0][t]
            if hedge_on and s["method"] != "fixed":
                r[f"hedge_cost_{n}"], r[f"hedge_payoff_{n}"] = hedge_cost[k], payoffs[k][t]
        rows.append(r)
        av = end_k if stay > 0 else [0.0] * len(av)
        L, cv_bom = stay, paid_e
    end_inforce, paid = rows[-1]["_stay"], 0.0
    if doc.get("lapse_at_horizon"):  # the lapse at the horizon: the contracts left take their account value at the month-end
        r = rows[-1]
        r["_ordinary_surrenders"] = r["surrenders"]
        paid = r["account_value_eom"]
        r["lapses"] += r["_stay"]
        r["surrenders"] += paid
        r["net_cash_flow"] -= paid
        r["pv_net_cash_flow"] -= paid * v ** N
        r["account_value_eom"] = 0.0
        end_inforce = 0.0
    d = [r["discount_factor_mid"] for r in rows]
    pv = lambda k: sum(r[k] * f for r, f in zip(rows, d))
    pv_surr = pv("surrenders") + paid * (v ** N - d[-1])  # the horizon's payment at the month-end
    outgo = pv("death_benefits") + pv("expenses") + pv("commissions") + pv_surr + pv("annuitization_av")
    if b["hedge"][0]:  # the hedge's cost less its payoff (OB2)
        outgo += pv("hedge_cost") - pv("hedge_payoff")
    summary = dict(pv_premiums=pv("premiums"), pv_death_benefits=pv("death_benefits"), pv_surrenders=pv_surr,
                   pv_expenses=pv("expenses"), pv_commissions=pv("commissions"), pv_option_budget=pv("option_budget"),
                   end_inforce=end_inforce, opening_cash_value_total=opening, pv_annuitizations=pv("annuitization_av"),
                   pv_total_outgo=outgo, pv_outgo_less_premiums=outgo - pv("premiums"))
    return D, rows, summary


def record_comparison(worst, failures, name, pid, column, want, have, tol):
    """Gate this row before retaining a per-column worst for the report.

    Interest credited has a tolerance that depends on the raw account value
    in that month. A larger passing error cannot hide a smaller failing one.
    """
    diff, passed = compare(want, have, f"{name}/{pid}/{column}", tol)
    key = column.split("_")[0] + "_" + column.split("_")[1] if column.startswith(("av_", "index_credit_", "option_budget_", "term_return_", "credited_rate_")) else column
    if diff > worst.get(key, (-1,))[0]:
        worst[key] = (diff, pid, column, want, have, tol)
    if not passed:
        failures.append((diff, pid, column, want, have, tol))


def tolerance_mask_probe(raw_rows, output_rows):
    """Mutate two real interest-credit rows through the production comparison."""
    def tolerance(row):
        return 1e-9 * max(1.0, row["account_value_bom"] / max(1.0, abs(row["interest_credited"])))
    wide = max(range(len(raw_rows)), key=lambda i: tolerance(raw_rows[i]))
    tight = min(range(len(raw_rows)), key=lambda i: tolerance(raw_rows[i]))
    assert tolerance(raw_rows[wide]) > 5 * tolerance(raw_rows[tight])
    worst, failures = {}, []
    for label, i, factor in (("wide", wide, 0.5), ("tight", tight, 2.0)):
        want, tol = raw_rows[i]["interest_credited"], tolerance(raw_rows[i])
        changed = dict(output_rows[i], interest_credited=str(want + factor * tol * max(1.0, abs(want))))
        record_comparison(worst, failures, "mask_probe", label, "interest_credited", want,
                          changed["interest_credited"], tol)
    assert worst["interest_credited"][1] == "wide" and len(failures) == 1 and failures[0][1] == "tight", "FAIL: row-specific tolerance mask probe"
    print(f"probe: actual interest rows {wide + 1}/{tight + 1}, smaller error above its own tolerance rejected despite larger passing error")

# --- runs -------------------------------------------------------------------------
def run(name, basis_src, mps, tmp, layout=f"{td}/inforce/actuarigo_fia.yaml", index=None, short_index=False):
    """One run; index, when given, is an index scenario layout the projection names (its
    scenarios: block) and the levels the check reads."""
    global LEVELS
    d = f"{tmp}/{name}"; os.makedirs(d)
    src = basis_src.replace("../tables/", f"{root}/tables/").replace("extends: liability_assumptions_fia.yaml", f"extends: {td}/liability_assumptions_fia.yaml")
    for f in ("interest_scenarios_3.yaml", "index_scenarios.yaml"):
        src = src.replace(f": {f}", f": {td}/{f}")
    if index:
        src = src.replace(f"  index_scenarios: {td}/index_scenarios.yaml", "")
    open(f"{d}/basis.yaml", "w").write(src)
    doc = load_yaml(f"{d}/basis.yaml")  # the bases this check recomputes on: the run's own file
    scen = ""
    if index:
        interest = f"  interest: {td}/interest_scenarios_3.yaml\n" if short_index else ""
        scen = f"scenarios:\n{interest}  index: {index}\n  run: 1\n"
        index_csv = os.path.join(os.path.dirname(index), yaml.safe_load(open(index))["file"]["path"])
        with open(index_csv) as source:
            columns = [c for c in csv.DictReader(source).fieldnames if c not in ("scenario", "month", "time")]
        LEVELS = scenario_table(index_csv, columns)
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\n{scen}lines_of_business:\n"
        f"  - {{name: fia, product: fia, inforce: {mps}, inforce_layout: {layout}, assumptions: {d}/basis.yaml}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                        "-reserves", f"{td}/reserves/reserves.yaml", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{name}: the engine failed:\n{p.stderr}")
    if short_index:
        warning = "later months repeat the last level, so no index return is credited after month 60"
        assert warning in p.stdout + p.stderr, f"FAIL: {name}: short index warning absent"
        assert level(1, "SP500", 72) == level(1, "SP500", 60), "FAIL: scenario extension did not repeat last level"
    worst, failures, n, paid, negative = {}, [], 0, 0.0, 0
    model_points = list(csv.DictReader(open(mps)))
    ids = [mp["id"] for mp in model_points]
    assert len(ids) == len(set(ids)), "duplicate input IDs"
    summary = read_unique(f"{d}/out/fia/policy_summary.csv", ids)
    methods = set()
    for mp in model_points:
        D, rows, s = project(doc, mp)
        opening, monthly_reserves = prospective(rows, basis(resolve(doc, mp))["disc"], "fia", bool(doc.get("lapse_at_horizon")))
        s["opening_reserve"] = opening
        negative += int(opening < 0) + sum(v < 0 for v in monthly_reserves)
        for row, reserve in zip(rows, monthly_reserves):
            row["reserve_eom"] = reserve
        clear_gone(rows)
        paid += rows[-1]["surrenders"]
        methods |= {x["method"] for x in doc["fixed_indexed_annuity"]["strategies"] if x["name"] in mp["strategies"].split("|")}
        got = list(csv.DictReader(open(f"{d}/out/fia/{mp['id']}_cashflows.csv")))
        assert [int(g["month"]) for g in got] == list(range(1, N + 1)), f"FAIL: {name}/{mp['id']}: missing or duplicate detail month"
        if name == "fia" and mp == model_points[0]:
            tolerance_mask_probe(rows, got)
        assert int(summary[mp["id"]]["duration_months_at_start"]) == D
        # detail files have 10 decimals, the summary 6
        # interest credited is rebuilt from the rollforward identity, so it
        # carries the rounding of the account value: compare it on that scale
        checks = [(k, r[k], g[k], 1e-9 * max(1.0, r["account_value_bom"] / max(1.0, abs(r[k])) if k == "interest_credited" else 1.0))
                  for r, g in zip(rows, got) for k in r if not k.startswith("_")]
        checks += [(k, s[k], summary[mp["id"]][k], 1e-6) for k in s]
        for k, want, have, tol in checks:
            record_comparison(worst, failures, name, mp["id"], k, want, have, tol)
            n += 1
    bad = failures
    if name == "fia":
        first_mp = model_points[0]
        first_rows = project(doc, first_mp)[1]
        opening = prospective(first_rows, basis(resolve(doc, first_mp))["disc"], "fia")[0]
        mutation_probes(f"{d}/out/fia/policy_summary.csv", ids, first_mp["id"], opening, d)
    print(f"{name}: {n} values compared, worst relative difference {max(w[0] for w in worst.values()):.2e}, {negative} negative reserves, methods {', '.join(sorted(methods))}"
          + (f"; last month's surrenders {paid:.2f}" if doc.get("lapse_at_horizon") else ""))
    for diff, pid, col, want, have, _ in sorted(bad, reverse=True)[:20]:
        print(f"  DIFF {col}: {pid} want {want!r} got {have!r} ({diff:.2e})")
    return not bad

if __name__ == "__main__":
    tmp = mkdtemp()
    fia_src = open(f"{td}/liability_assumptions_fia.yaml").read()
    ok = run("fia", fia_src, f"{td}/modelpoints_fia.csv", tmp)
    # One indexed contract with a fixed account and a reference rate. Exercise
    # both surrender and above-free partial withdrawals on the same record.
    mva = fia_src.replace("  contract:\n", "  contract:\n"
        "    market_value_adjustment: {period_months: 84, reference_rate: 0.03, market_rate: {rate: 0.04}, floor: -0.10, cap: 0.10}\n",
        1).replace("partial_withdrawal_by_policy_year: [0.00, 0.01]", "partial_withdrawal_by_policy_year: [0.12]")
    with open(f"{td}/modelpoints_fia.csv") as src, open(f"{tmp}/mva.csv", "w") as dst:
        reader = csv.DictReader(src)
        writer = csv.DictWriter(dst, reader.fieldnames)
        writer.writeheader()
        writer.writerow(next(r for r in reader if r["id"] == "THREE_F55"))
    ok &= run("fia_mva", mva, f"{tmp}/mva.csv", tmp)
    ok &= run("fia_horizon", fia_src + "\nlapse_at_horizon: true\n", f"{td}/modelpoints_fia.csv", tmp)
    ok &= run("fia_flex", open(f"{td}/fia_flex.yaml").read(), f"{td}/modelpoints_fia_flex.csv", tmp)
    ok &= run("fia_flex_high_discount", open(f"{td}/fia_flex.yaml").read() + "\ndiscount_rate: 0.30\n",
              f"{td}/modelpoints_fia_flex.csv", tmp)
    assert fia_src.count("  scenario: 1\n") == 1
    ok &= run("fia_down", fia_src.replace("  scenario: 1\n", "  scenario: 3\n"), f"{td}/modelpoints_fia.csv", tmp)
    # OB1: specified strategies crediting their option budget, on scenario 2 (rates rising from
    # 5% to 7% at month 12): SP500_CAP the 5-year rate less 1% read at each term's start, SPEC_3Y
    # its option budget by policy year (5%); the records' current rates hold their first terms.
    cap = ("      method: cap\n      term_months: 12\n      index: {scenario: SP500}\n      cap_by_policy_year: [0.08, 0.07, 0.06]\n"
           "      participation: 1.0\n      option_budget_pct_by_policy_year: [0.035]\n")
    spec = "      credit_by_policy_year: [0.12, 0.10]\n      option_budget_pct_by_policy_year: [0.050]\n"
    assert fia_src.count(cap) == 1 and fia_src.count(spec) == 1
    budget = fia_src.replace("  scenario: 1\n", "  scenario: 2\n").replace(cap,
        "      method: specified\n      term_months: 12\n      renewal:\n        budget: {rate: {tenor: 5y, spread: -0.01}}\n").replace(spec,
        "      option_budget_pct_by_policy_year: [0.050]\n      renewal: {budget: specified}\n")
    # TO_DATE_M63 gives SP500_CAP an index return to date, which a strategy reading no index refuses.
    with open(f"{td}/modelpoints_fia.csv") as src, open(f"{tmp}/budget.csv", "w") as dst:
        reader = csv.DictReader(src)
        writer = csv.DictWriter(dst, reader.fieldnames)
        writer.writeheader()
        writer.writerows(r for r in reader if r["id"] != "TO_DATE_M63")
    ok &= run("fia_budget", budget, f"{tmp}/budget.csv", tmp)
    # OB2: the same strategies crediting their budget grown over the term, and every other index
    # strategy, with the hedge on: each term's options bought at its option budget and their payoff
    # at its end, recomputed here; the payoff of the options held at the valuation date included,
    # then not (the records part-way through a term have one, those at a term start none).
    assert budget.count("fixed_indexed_annuity:\n") == 1
    for held in ("true", "false"):
        hedged = budget.replace("fixed_indexed_annuity:\n", f"fixed_indexed_annuity:\n  hedge: {{cash_flows: true, term_in_progress_payoff: {held}}}\n")
        ok &= run("fia_hedge" + ("" if held == "true" else "_held_not_included"), hedged, f"{tmp}/budget.csv", tmp)
    variant = fia_src.replace("format_version: 2", "format_version: 2\npremium:\n  front_end_load_by_policy_year: [0.02, 0.01]")
    variant = variant.replace("      participation: 1.0\n", "      participation: 1.0\n      credit_multiplier_by_policy_year: [1.2, 0.8]\n", 1)
    variant = variant.replace("declared_rate_by_policy_year: {tenor: 5y,", "declared_rate_by_policy_year: {tenor: 3m,", 1)
    ok &= run("fia_load_multiplier_tenor", variant, f"{td}/modelpoints_fia.csv", tmp)
    short_dir = f"{tmp}/short_index"; os.makedirs(short_dir)
    with open(f"{td}/index_scenarios.csv") as source, open(f"{short_dir}/levels.csv", "w") as target:
        reader = csv.DictReader(source)
        writer = csv.DictWriter(target, reader.fieldnames)
        writer.writeheader()
        writer.writerows(r for r in reader if int(r["month"]) <= 60)
    open(f"{short_dir}/layout.yaml", "w").write(open(f"{td}/index_scenarios.yaml").read().replace("path: index_scenarios.csv", "path: levels.csv"))
    ok &= run("fia_short_index", fia_src, f"{td}/modelpoints_fia.csv", tmp, index=f"{short_dir}/layout.yaml", short_index=True)
    # A reference test case (testdata/examples_legacy/fia, frozen in testdata/starter_fia.yaml): three buckets
    # on its own index path, an in-force contract and a new sale split by its premium allocation.
    ok &= run("starter", open(f"{td}/starter_fia.yaml").read(), f"{td}/modelpoints_starter_fia.csv", tmp,
              layout=f"{td}/inforce/starter_fia.yaml", index=f"{td}/index_scenarios_starter.yaml")

    # --- the floor times the credit multiplier (SPEC_40g) ------------------------------------
    def floor_times(tmp):
        """A term floored at a loss, multiplied, must lose less than the account value: the engine
        refuses a basis where floor x multiplier <= -1 for some policy year, naming the first such
        year (the multiplier's entry, the last repeating), and runs one where it stays above -1."""
        sp = "    - name: SP500_CAP                  # annual point-to-point with a cap\n      method: cap\n"
        assert fia_src.count(sp) == 1
        good = True
        for k, (floor, mult) in enumerate([(-0.3, [1, 1, 5]), (-0.3, [1, 1, 3]), (-0.25, [4]), (-0.2, [2, 4.9]), (-0.5, [1, 1.5, 2.5])]):
            bad_year = next((i + 1 for i, m in enumerate(mult) if floor * m <= -1), None)  # the first year that loses it all
            d = f"{tmp}/floor_times_{k}"; os.makedirs(d)
            src = fia_src.replace(sp, sp + f"      floor: {floor}\n      credit_multiplier_by_policy_year: {mult}\n")
            src = src.replace("../tables/", f"{root}/tables/")
            for f in ("interest_scenarios_3.yaml", "index_scenarios.yaml"):
                src = src.replace(f": {f}", f": {td}/{f}")
            open(f"{d}/basis.yaml", "w").write(src)
            open(f"{d}/projection.yaml", "w").write(
                f"valuation_date: {VAL}\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"
                f"  - {{name: fia, product: fia, inforce: {td}/modelpoints_fia.csv, inforce_layout: {td}/inforce/actuarigo_fia.yaml, assumptions: {d}/basis.yaml}}\n")
            p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                                "-reserves", "none", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
            want = f"for a term starting in policy year {bad_year}" if bad_year else None
            if bad_year and (p.returncode == 0 or want not in p.stderr):
                print(f"  DIFF floor {floor} x multiplier {mult}: want a load error naming policy year {bad_year}, got exit {p.returncode}: {p.stderr.strip()[-300:]}")
                good = False
            elif not bad_year and p.returncode:
                print(f"  DIFF floor {floor} x multiplier {mult} stays above -1, yet the engine failed: {p.stderr.strip()[-300:]}")
                good = False
        print(f"floor_times: 5 bases, the floor x multiplier bound {'as the engine applies it' if good else 'DIFFERS'}")
        return good

    ok &= floor_times(tmp)
    print("all agree" if ok else "DIFFERENCES FOUND")
    sys.exit(0 if ok else 1)
