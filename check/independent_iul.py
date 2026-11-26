"""Independent check of indexed universal life (IUL).

Runs the Go engine on the IUL test fixtures and recomputes every cell month
by month from the raw files (the COI, surrender charge, shadow COI and
mortality tables, the index levels and interest rate scenario CSVs, the
in-force CSV) and the engine's method, with no code shared with the engine: each strategy's
account and its credit by method (cap, participation, spread, trigger,
fixed by policy year and from the 5y rate), the term in progress,
current-rate overrides and the option budget; premiums times persistency
to pay_years and premium_stop_age, less the premium load, split by the
record's allocation, its strategy values' shares or the basis' default;
COI on the NAR of the total account value (options A and B, the GPT
corridor, the NAR discount), the policy fee, the charge per 1,000 and the
% of AV charge, partial withdrawals (reducing an option A face), taken pro
rata or, with charge_source fixed_first, from the fixed strategies first
(the month-end transfer, computed from its definition); exhaustion; the
shadow account secondary guarantee (rebuilt opening, COI on the shadow
value floored at 0, stopped from the guarantee's end and once the contract
has gone, sg_status lost, the lapse override while it holds, the guarantee
cost, the guarantee lapses: every zero-AV lapse while the guarantee has not
ended or failed for good but does not hold, those a loan balance turns into
surrenders included); maturity; the surrender
value (AV less the surrender charge per 1,000); expenses and commissions
split at the target premium (each payer's premium split, times the
persistency); the PVs; and opening and every-month prospective reserves
directly summed from the raw projected flows on all 12 shipped IUL records.
The IUL review keys (SPEC_4): a
strategy's credit multiplier (× the term's credit after the cap and floor,
by the policy year the term starts in), the account value bonus (credited
monthly on every strategy on top of its own rate; its part of the interest
in av_bonus), and participating policy loans at one charged rate (the
balance at the valuation date, no new loans (SPEC_V14), the
overloan lapse when the balance reaches the account value (before the
surrender charge), even while a guarantee would hold the policy, the netting of the
balance by the policies leaving, at most each one's benefit, and the rest
written off; the loaned value stays in the strategies, so nothing else
moves).

Seventeen runs:
  base         testdata/liability_assumptions_iul.yaml (pro_rata), scenario 1
  budget       the base on scenario 2 with SP500_CAP a specified strategy crediting its
               option budget (OB1): the 5y rate less 1% read at each term's start,
               grown over the term at the scenario's rate for the term's length read
               between the file's columns (OB2)
  hedge, hedge_held_not_included
               budget with the hedge's cash flows (OB2): each index strategy's cost (its
               option budget, at a term's start) and payoff ((credited rate - floor, not
               below 0) x its value at the term's start, the month the next term starts),
               in the reserves; the payoff of the options held at the valuation date
               included, then not
  fixed_first  testdata/iul_fixed_first.yaml, scenario 1
  down         the base on scenario 3 (falling rates, a falling index)
  review       testdata/iul_review.yaml: multipliers, a bonus and participating loans
  dynamic      the base with dynamic lapse on the 5y rate, on scenario 2 (rising
               rates): the declared rate compared is the cell's fixed
               strategies' rates weighted by their values at the start of the
               month (by the premium allocation while those are 0), whatever
               their order (SIX_F55_B_2Y holds FIXED_MKT and FIXED); the
               rate while a guarantee holds a policy at a zero account value
               takes no dynamic factor
  coi_floor    the base with a COI additive of -0.002 (annual, per 1 of NAR),
               below the young ages' rates: the total COI rate is floored at 0
  base_horizon, review_horizon
               the base and the review with lapse_at_horizon: true: every
               policy in force at the end of the last month (those the
               guarantee holds at a zero account value too) lapses then, in
               lapses, paid its account value at the month-end (gross of the
               surrender charge) in surrenders, discounted a full month
               (v^(N/12) in the PV), the loan balance netted from it, at most
               that (the rest written off); the account value and cash value
               in force at the end are 0, as are end_inforce and the balance
  guaranteed, guaranteed_fixed_first
               testdata/iul_guaranteed.yaml (SPEC_36), pro rata and fixed_first:
               the guaranteed maximums as pending note 36 describes them
               (each charge taken is the lesser of the current one and its
               maximum: the COI on the month's NAR, the guaranteed table with
               no scalar or additive, the others as rates; *_guaranteed what
               the maximum charges on the same base, before the exhaustion
               cut; charges_capped 1 when a current charge is strictly above
               its maximum), taken from the strategies as the charges are
  loans_fixed_first, loans_collateral_pro_rata, loans_collateral_fixed_first
               the review with standard loans (SPEC_40g): the loaned value moves
               to a collateral account credited at its own rate, with the sweep
               (the collateral at tau brought up to the balance then), from every
               strategy in proportion to its value at tau, or, with
               policy_loans.collateral_from fixed_first (by default the charge
               source), from the fixed strategies first, moved back at the
               month-end as fixed_first's deductions are: fixed_first charges
               with the collateral by default and pro rata, and pro rata charges
               with it fixed_first; the collateral is in the account value, the
               cash value and the benefits

The strategies, premium load, charges, lapse and allocation are read from
each run's YAML (extends and varies-by rules resolved per record); the rest
of the basis is as written below. Needs PyYAML.
Timing (USL02_1 Phase 2): the contract's steps are at the monthiversary,
the start of the month: the premium is credited, the deductions taken, the
shadow account charged and tested, and the loan step taken (no accrual to
it; the collateral swept at it) on the values then, and interest credited
on what is left for the whole month. The exits (deaths, surrenders,
maturities) are at tau, the run's cash_flow_timing, on each account's
value grown from the monthiversary to tau: the death benefit and
corridor, the cash value surrendered and the maturity value read it; the
loan is netted at its balance at the monthiversary; every flow is
discounted at tau.
Usage, from the repo root: python3 check/independent_iul.py ."""
import csv, sys, os, subprocess, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import by_issue_age_and_year, one_sex  # noqa: E402
from _lib.tables import decrement_rows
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
    """A liability assumptions file merged over the file it extends."""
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
    """x with every varies-by rule list replaced by the first rule matching the
    record (sex, plan and uw_class, as the fixture uses)."""
    if isinstance(x, dict):
        return {k: resolve(v, mp) for k, v in x.items()}
    if isinstance(x, list) and x and all(isinstance(r, dict) and "value" in r for r in x):
        for r in x:
            unknown = set(r) - {"value", "sex", "plan", "uw_class"}
            assert not unknown, f"rule keys {unknown} are not handled by this check"
            plans = r.get("plan", [])
            plans = [plans] if isinstance(plans, str) else plans
            if (("sex" not in r or SEXES[str(r["sex"]).lower()] == mp["sex"]) and (not plans or mp["plan_code"] in plans)
                    and ("uw_class" not in r or r["uw_class"] == mp["uw_class"])):
                return resolve(r["value"], mp)
        raise ValueError(f"{mp['id']}: no rule matches")
    if isinstance(x, list):
        return [resolve(v, mp) for v in x]
    return x

def five_year(src, what):
    assert src.get("tenor") == "5y", f"{what}: this check reads the 5y tenor only"
    return (src.get("scalar", 1.0), src.get("spread", 0.0))

def strategy(s):
    vec = lambda by_year, scalar, default: s[by_year] if by_year in s else [s[scalar]] if scalar in s else default
    index = None
    assert s["method"] != "monthly_sum", f"{s['name']}: this check does not recompute monthly sum strategies"
    if "index" in s:
        x = {"name": s["index"]} if isinstance(s["index"], str) else s["index"]
        assert x.get("measure", "point_to_point") == "point_to_point", f"{s['name']}: this check measures index returns point to point only"
        index = ("specified", x["specified_by_policy_year"]) if "specified_by_policy_year" in x else ("scenario", x.get("name", x.get("scenario")), x.get("dividend_yield", 0.0))
    declared = s.get("declared_rate_by_policy_year")
    if isinstance(declared, dict):
        declared = ("tenor",) + five_year(declared, s["name"])
    elif declared is not None:
        declared = ("by_year", declared)
    # a specified strategy crediting its option budget (OB1): renewal with budget alone; a rate
    # source reads the 5y rate (scalar, spread)
    budget_credit = None
    if s["method"] == "specified" and "renewal" in s:
        bud = (s["renewal"] or {}).get("budget")
        if bud is None:
            budget_credit = ("rate", 0.0, 0.0)  # blank: a budget of 0
        elif bud == "specified":
            budget_credit = ("specified",)
        else:
            assert "rate" in bud, f"{s['name']}: this check reads a budget typed or on the 5y rate"
            budget_credit = ("rate",) + five_year(bud["rate"], s["name"])
    return dict(name=s["name"], method=s["method"], budget_credit=budget_credit, term=s.get("term_months", 0), index=index, cap=s.get("cap_by_policy_year"),
                spread_first=s.get("spread_applies") == "before_participation",
                par=vec("participation_by_policy_year", "participation", [1.0]), spread=vec("spread_by_policy_year", "spread", [0.0]),
                floor=s.get("floor", 0.0), trig=s.get("trigger_rate_by_policy_year"), level=s.get("trigger_level", 0.0),
                declared=declared, credit=s.get("credit_by_policy_year"), budget=s.get("option_budget_pct_by_policy_year", []),
                mult=s.get("credit_multiplier_by_policy_year") or [])

def basis(doc):
    """The basis for one record, from its resolved YAML."""
    u, ex, cm = doc["indexed_universal_life"], doc["expenses"], doc["commissions"]
    ch, co = u["charges"], u["commissions_on_premium"]
    lapse = doc.get("lapse") or {}
    assert not doc.get("premium"), "this check handles no premium block"
    dyn = lapse.get("dynamic")
    if dyn:
        m = dyn["market_rate"]
        dyn = dict(market=("rate", m["rate"]) if "rate" in m else ("tenor",) + five_year(m, "dynamic lapse"),
                   sens=dyn["sensitivity"], floor=dyn["floor"], cap=dyn["cap"])
    assert u["coi"].get("rate_basis", "annual_divided_by_12") == "annual_divided_by_12", "this check handles annual COI rates divided by 12"
    gm = ch.get("guaranteed") or {}  # the guaranteed maximums (SPEC_36)
    assert not set(gm) - {"premium_load_by_policy_year", "policy_fee_monthly", "per_1000_face_monthly_by_policy_year", "pct_of_av_annual"}, \
        "this check handles the maximum load, policy fee, per 1,000 charge and % of account value charge"
    gcoi = u["coi"].get("guaranteed_table")
    assert u.get("corridor") == "gpt" and len(u["secondary_guarantees"]) == 1, "this check handles the gpt corridor and one shadow account guarantee"
    g = u["secondary_guarantees"][0]
    assert g["kind"] == "shadow_account" and "to_age" in g and isinstance(g["credited_rate_by_policy_year"], list)
    loans = doc.get("policy_loans")
    if loans:
        assert g.get("loans") == "ignore", "this check handles a guarantee that ignores loans"
        kind = loans.get("type", "standard")
        assert loans.get("loan_basis", "cash_value") == "cash_value", "this check handles loans on the cash value"
        assert kind == "participating" or isinstance(loans.get("credited_rate_on_collateral"), float), \
            "this check handles standard loans with one collateral rate"
        # no new loans (SPEC_V14): the loader takes utilisation only as zeros, and one charged rate
        assert not any(loans.get("utilisation_by_policy_year") or []), "new loans are not modeled"
        charged = loans.get("charged_rate_by_policy_year") or [loans["charged_rate"]]
        assert isinstance(charged[0], float) and len(set(charged)) == 1, "this check handles one specified charged rate"
        loans = dict(util=[0.0], max=0.9, charged=charged, standard=kind == "standard",
                     credited=loans.get("credited_rate_on_collateral", 0.0),
                     # where a standard loan's collateral comes from: the charge source unless collateral_from says
                     fixed_first=loans.get("collateral_from", u.get("charge_source", "pro_rata")) == "fixed_first")
    hedge = u.get("hedge") or {}
    yes = lambda x: x is True or str(x).strip().lower() == "true"  # as a file writes it: true, or "true"
    return dict(
        hedge=(yes(hedge.get("cash_flows")), yes(hedge.get("term_in_progress_payoff"))),
        scenario=u.get("scenario", 1), disc=doc["discount_rate"], tau=0.5, infl=ex["inflation"],
        mort_scalar=doc["mortality"]["scalar"], lapse=lapse["rates_by_policy_year"],
        maint=ex["per_policy_annual"], maint_prem=ex["pct_of_premium"], maint_av=ex.get("pct_of_av", 0.0), tax=ex.get("premium_tax", 0.0),
        acq_pp=ex["acquisition"]["per_policy"], acq_1000=ex["acquisition"]["per_1000_face"], acq_fy=ex["acquisition"]["pct_of_first_year_premium"],
        trail_av=cm.get("trail_pct_of_av_by_policy_year", []),
        coi_scalar=u["coi"]["scalar"], coi_add=u["coi"].get("additive", 0.0), nar_disc=u["nar_discount_rate"], dyn=dyn,
        load=ch["premium_load_by_policy_year"], fee=ch["policy_fee_monthly"], per1000=ch["per_1000_face_monthly_by_policy_year"],
        me=ch["pct_of_av_annual"], pw=u["partial_withdrawal_by_policy_year"], persist=u["premium_persistency_by_policy_year"],
        stop_age=u.get("premium_stop_age", 0), maturity=u.get("maturity_age", 0), up_to=co["up_to_target_by_policy_year"],
        excess=co["excess_by_policy_year"],
        nlg=dict(name=g["name"], to_age=g["to_age"], rate=g["credited_rate_by_policy_year"], load=g.get("premium_load_by_policy_year", []),
                 per1000=g.get("per_1000_face_monthly_by_policy_year", []), fee=g.get("policy_fee_monthly", 0.0),
                 pct=g.get("pct_of_av_annual", 0.0), coi_scalar=g["coi"]["scalar"], coi_add=g["coi"].get("additive", 0.0),
                 catch_up=g.get("catch_up", "allowed") == "allowed"),
        zero_lapse=lapse.get("when_guaranteed_zero_av_by_policy_year"), held_scalar=lapse.get("scalar_while_guaranteed", 1.0),
        strategies=[strategy(s) for s in u["strategies"]], default=u.get("default_premium_allocation") or {},
        fixed_first=u.get("charge_source", "pro_rata") == "fixed_first",
        bonus=u.get("account_value_bonus_pct_by_policy_year") or [], loans=loans,
        gcoi=select_ultimate(os.path.join(td, gcoi)) if gcoi else None,  # relative to the fixtures, or absolute
        gcoi_basis=u["coi"].get("guaranteed_rate_basis", "annual_divided_by_12"),
        gload=gm.get("premium_load_by_policy_year"), gfee=gm.get("policy_fee_monthly"),
        gper1000=gm.get("per_1000_face_monthly_by_policy_year"), gme=gm.get("pct_of_av_annual"))

OVERRIDE = {"cap": "cap", "participation": "par", "spread": "spread", "trigger": "trig", "specified": "credit", "fixed": "declared"}

# --- raw files ---------------------------------------------------------------------
def select_ultimate(p):
    rows = decrement_rows(p)
    sp = len(rows[0]) - 2
    first = int(rows[1][0])
    sel = [[float(x) for x in r[1:1 + sp]] for r in rows[1:]]
    ult = [float(r[1 + sp]) for r in rows[1:]]
    def rate(age, py):
        if py <= sp:
            return sel[min(max(age - first, 0), len(sel) - 1)][py - 1]
        return ult[min(max(age + py - 1 - first - sp, 0), len(ult) - 1)]
    rate.last_age = first + sp + len(ult) - 1
    return rate
MORT = {s: select_ultimate(one_sex(f"{root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", n)) for s, n in (("M", "male"), ("F", "female"))}
COI = select_ultimate(f"{td}/ul_coi_select_ultimate.csv")
SGCOI = select_ultimate(f"{td}/ulsg_coi.csv")
SC = by_issue_age_and_year(f"{td}/ul_sc_per_1000.csv")

def scenario_table(path, value_cols):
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
rate5y = lambda sc, t: RATES[sc][min(t, len(RATES[sc]) - 1)]["5y"]
TENOR_MONTHS = [("3m", 3), ("5y", 60), ("10y", 120)]  # the file's columns, in months

def growth(sc, t, months):
    """What a strategy crediting its option budget grows the budget by over a term of months
    starting at projection time t (OB2): (1 + g)^(months/12), g the scenario's rate at t for a
    tenor of the term's length, straight between the file's columns and flat outside them."""
    pts = [(m, RATES[sc][min(t, len(RATES[sc]) - 1)][k]) for k, m in TENOR_MONTHS]
    if months <= pts[0][0]:
        g = pts[0][1]
    elif months >= pts[-1][0]:
        g = pts[-1][1]
    else:
        (m0, r0), (m1, r1) = next((a, c) for a, c in zip(pts, pts[1:]) if a[0] <= months <= c[0])
        g = r0 + (months - m0) / (m1 - m0) * (r1 - r0)
    return (1 + g) ** (months / 12)

def budget_at(sc, s, t, py):
    """A strategy's option budget for a term starting at projection time t (0 for the term in
    progress at the start) in policy year py: the budget by policy year, or for a strategy crediting
    its budget its budget (typed, or the 5y rate scaled plus a spread, read at t), floored at 0."""
    bc = s["budget_credit"]
    if bc is None:
        return by_year(s["budget"], py)
    if bc[0] == "specified":
        return max(0.0, by_year(s["budget"], py))
    return max(0.0, bc[1] * rate5y(sc, t) + bc[2])

def gpt(age):
    """IRC 7702(d) corridor: 2.50 to 40, linear between the published points, 1.00 from 95."""
    pts = [(40, 2.50), (45, 2.15), (50, 1.85), (55, 1.50), (60, 1.30), (65, 1.20), (70, 1.15), (75, 1.05), (90, 1.05), (95, 1.00)]
    age = min(max(age, 0), 95)
    if age <= 40:
        return 2.50
    for (a0, f0), (a1, f1) in zip(pts, pts[1:]):
        if a0 < age <= a1:
            return f0 + (age - a0) / (a1 - a0) * (f1 - f0)

monthly = lambda a: 1 - (1 - a) ** (1 / 12)
by_year = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}

def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)

def floats(s):
    return [float(x) for x in s.split("|")] if s.strip() else None

# --- one strategy's credits ----------------------------------------------------------
def strategy_path(b, s, D, start, override):
    """Credited rate by projection month (the term rate at a term end, 0 between; a
    fixed strategy's annual rate every month), and the index return of each term."""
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
                    cur = d[1] * rate5y(sc, t) + d[2]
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
        r = 0.0
        if s["index"] and s["index"][0] == "scenario":
            # a total-return index (dividend_yield): the term's levels deflated by (1 - y)^(months/12)
            r = level(sc, s["index"][1], to) / level(sc, s["index"][1], frm) * (1 - s["index"][2]) ** ((to - frm) / 12) - 1
        elif s["index"]:
            r = by_year(s["index"][1], py)
        p = {k: (by_year(s[k], py) if s[k] is not None else None) for k in ("cap", "par", "spread", "trig", "credit")}
        if first and override is not None:
            p[OVERRIDE[s["method"]]] = override
        m = s["method"]
        if m in ("cap", "participation", "spread"):
            c = max(s["floor"], p["par"] * (r - p["spread"]) if s["spread_first"] else p["par"] * r - p["spread"])
            if p["cap"] is not None:
                c = min(p["cap"], c)
        elif m == "trigger":
            c = max(s["floor"], p["trig"]) if r >= s["level"] else s["floor"]
        else:  # specified: the credit by policy year, or the term's option budget (OB1) grown over the term (OB2)
            x = p["credit"]
            if s["budget_credit"] is not None and not (first and override is not None):
                x = budget_at(sc, s, frm, py) * growth(sc, frm, M)
            c = max(s["floor"], x)
        if s["mult"]:  # the credit multiplier, after the cap and the floor
            c *= by_year(s["mult"], py)
        rates[t] = c
        if m != "specified":
            returns[t] = r
        first = False
    return rates, returns

# --- one cell ------------------------------------------------------------------------
def project(doc, mp):
    b = basis(resolve(doc, mp))
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, START)
    PAID = paid_months(issue, VAL)  # the policy months whose premiums were paid before the start
    sex, x, plan = mp["sex"], int(mp["issue_age"]), mp["plan_code"]
    L, P = float(mp["policy_count"]), float(mp["modal_premium"])
    face = float(mp["face"]); face0 = face; opt = mp["db_option"]; target = float(mp["target_premium"] or 0)
    sc_face = float(mp["surrender_charge_face"]) if mp["surrender_charge_face"] else face
    tau = b["tau"]; step = STEP[mp["premium_mode"]]; pay = int(mp["pay_years"])
    vnar = (1 + b["nar_disc"]) ** (-1 / 12)
    spec = lambda f, a: f + a if opt == "B" else f
    lost = mp["sg_status"].strip().lower() == "lost"
    mature_at = (b["maturity"] - x) * 12

    # the strategies: the record's, or the basis' default allocation
    if mp["strategies"].strip():
        names = [n.strip() for n in mp["strategies"].split("|")]
        vals = floats(mp["strategy_values"])
        total = sum(vals)
        # the record's allocation; else its values' shares; with every value 0, the basis' default (as an FIA's), else equal
        alloc = floats(mp["strategy_premium_allocation"]) or ([v / total for v in vals] if total > 0 else
                                                              [b["default"][n] for n in names] if b["default"] else [1 / len(vals)] * len(vals))
    else:
        names = [s["name"] for s in b["strategies"] if s["name"] in b["default"]]
        vals, alloc = [0.0] * len(names), [b["default"][n] for n in names]
    overrides = [None] * len(names)
    assert not mp.get("strategy_term_returns_to_date", "").strip("| "), f"{mp['id']}: this check does not take returns to date"
    if mp["strategy_current_rates"].strip():
        overrides = [float(v) if v.strip() else None for v in mp["strategy_current_rates"].split("|")]
    elapsed = int(mp["term_months_elapsed"]) if mp["term_months_elapsed"] else D
    strat = [next(s for s in b["strategies"] if s["name"] == n) for n in names]
    fixed = [s["method"] == "fixed" for s in strat]
    starts = [(D - elapsed) % s["term"] if s["term"] else 0 for s in strat]
    paths = [strategy_path(b, s, D, st, o) for s, st, o in zip(strat, starts, overrides)]
    av = vals[:]  # per policy, by strategy

    payable = lambda dur: dur < pay * 12 and (b["stop_age"] <= 0 or x + dur // 12 < b["stop_age"])
    planned_at = lambda dur: P if payable(dur) and dur % step == 0 else 0.0  # the premium each payer pays
    share = lambda dur: by_year(b["persist"], dur // 12 + 1)  # the share of policies paying it: the persistency
    premium_at = lambda dur: planned_at(dur) * share(dur)  # per policy: an expected value
    nlg = b["nlg"]
    def nlg_step(S, prem, wd, f, dur):
        py = dur // 12 + 1
        i = (1 + by_year(nlg["rate"], py)) ** (1 / 12) - 1
        on = max(S, 0)  # a negative shadow pays COI on the death benefit only
        nar = max(spec(f, on) * vnar - on, 0.0)
        coi = nar * max(SGCOI(x, py) * nlg["coi_scalar"] + nlg["coi_add"] * 1000, 0.0) / 1000 / 12
        fees = prem * by_year(nlg["load"], py) + max(S, 0) * nlg["pct"] / 12 + nlg["fee"] + f * by_year(nlg["per1000"], py) / 1000
        at = S + prem - fees - coi - wd  # at the monthiversary
        return at, at * (1 + i), coi, fees
    nlg_end, nlg_dead = 12 * (nlg["to_age"] - x), False
    given = floats(mp["shadow_account_value"]) if mp["shadow_account_value"].strip() else None
    if given:
        S = given[0]
    else:  # rebuilt from issue with planned premiums, nothing withdrawn, on the face now; 0 once the guarantee has ended
        S = 0.0
        for m in range(D if D < nlg_end else 0):
            _, S, _, _ = nlg_step(S, premium_at(m), 0.0, face0, m)
        for m in range(D, PAID if D < nlg_end else D):  # the month in progress, paid before the start: its net premium
            S += premium_at(m) * (1 - by_year(nlg["load"], m // 12 + 1))
    opening_shadow = S

    # commissions, split at target on each payer's premium: the payers' premiums already paid in the policy year
    year, paid_ytd = D // 12 + 1, sum(planned_at(m) for m in range(D // 12 * 12, PAID))
    bal = 0.0  # the loan balance per policy (the fixture's records have none at the start)
    C = 0.0    # a standard loan's collateral per policy, credited monthly at its own rate
    ic = (1 + b["loans"]["credited"]) ** (1 / 12) - 1 if b["loans"] and b["loans"]["standard"] else 0.0
    v = (1 + b["disc"]) ** (-1 / 12)
    rows = []
    # the hedge (OB2): payoffs[k][m] is strategy k's payoff in month m, written when its term starts
    hedge_on, hedge_held = b["hedge"]
    payoffs = [[0.0] * (N + 1) for _ in strat]
    sc0 = SC.get(x)  # the cash value at the start of the month: the valuation date's, then each month-end's
    cv_bom = max(sum(av) + C - (sc0[D // 12] if D // 12 < len(sc0) else 0.0) * sc_face / 1000, 0.0)
    for t in range(N):
        dur = D + t; py = dur // 12 + 1; att = x + py - 1
        q = 1.0 if x + py - 1 > MORT[sex].last_age else min(1.0, max(0.0, MORT[sex](x, py) * b["mort_scalar"]))  # q is 1 past the table
        w_base = min(1.0, max(0.0, by_year(b["lapse"], py)))
        qm = monthly(q)
        own = [(1 + p[0][t]) ** (1 / 12) - 1 if f else 0.0 for p, f in zip(paths, fixed)]
        bonus = by_year(b["bonus"], py)  # on top of each strategy's own rate, monthly
        i = [(1 + o) * (1 + bonus) ** (1 / 12) - 1 for o in own] if bonus else own
        corr = gpt(att)
        avs = sum(av) + C  # the account value, a standard loan's collateral in it
        prem = premium_at(dur) if dur >= PAID else 0.0  # none projected for a month paid before the start
        # each charge capped at its maximum (SPEC_36): g is what each maximum charges on the same base,
        # caps whether each current charge is cut to it (strictly above it)
        g, caps = {}, []
        load_r = by_year(b["load"], py)
        if b["gload"] is not None:
            g["front_end_loads_guaranteed"] = prem * by_year(b["gload"], py)
            caps.append(prem > 0 and load_r > by_year(b["gload"], py))
            load_r = min(load_r, by_year(b["gload"], py))
        load = prem * load_r
        net = prem - load
        pre = [a + net * sh for a, ik, sh in zip(av, i, alloc)]  # at the monthiversary
        sum_pre = sum(pre)
        nar = max(max(spec(face, avs), corr * avs) * vnar - avs, 0.0)
        coi = nar * max(COI(x, py) * b["coi_scalar"] + b["coi_add"] * 1000, 0.0) / 1000 / 12  # the total rate, never below 0
        if b["gcoi"] is not None:  # the guaranteed table's COI on the same NAR, at its own rate basis, no scalar or additive
            gr = b["gcoi"](x, py)
            g["coi_charges_guaranteed"] = nar * (gr if b["gcoi_basis"] == "monthly_per_1000" else gr / 12) / 1000
            caps.append(coi > g["coi_charges_guaranteed"])
            coi = min(coi, g["coi_charges_guaranteed"])
        # at most the cash value at the start of the month less the loan balance then (SPEC_41)
        withdrawal = min(avs * by_year(b["pw"], py) / 12, max(cv_bom - bal, 0.0))
        fee, p1000_r, me_r = b["fee"], by_year(b["per1000"], py), b["me"]
        if b["gfee"] is not None:
            g["policy_fees_guaranteed"] = b["gfee"]
            caps.append(fee > b["gfee"])
            fee = min(fee, b["gfee"])
        if b["gper1000"] is not None:
            g["per_1000_charges_guaranteed"] = face * by_year(b["gper1000"], py) / 1000
            caps.append(face * p1000_r / 1000 > g["per_1000_charges_guaranteed"])
            p1000_r = min(p1000_r, by_year(b["gper1000"], py))
        if b["gme"] is not None:
            g["me_fees_guaranteed"] = avs * b["gme"] / 12
            caps.append(avs * me_r / 12 > g["me_fees_guaranteed"])
            me_r = min(me_r, b["gme"])
        per1000, me = face * p1000_r / 1000, avs * me_r / 12
        deduct = withdrawal + me + fee + per1000 + coi
        uncut_fees, uncut_coi = me + fee + per1000, coi
        exhausted = deduct >= sum_pre
        if exhausted and deduct > 0:  # cut so every strategy is exactly 0
            cut = max(sum_pre, 0) / deduct
            withdrawal, me, fee, per1000, coi, deduct = withdrawal * cut, me * cut, fee * cut, per1000 * cut, coi * cut, deduct * cut
        avt_k = [0.0 if exhausted else p_ - deduct * p_ / sum_pre for p_ in pre]
        c_tau = C  # standard loans: the collateral at the monthiversary
        avt = sum(avt_k) + c_tau  # the account value at the monthiversary, the collateral in it
        # the shadow account guarantee, on the face at the start of the month
        # (stopped once the contract has gone, and from the guarantee's end)
        tested = L > 0  # no test once the contract has gone
        s_tau, s_end, s_coi, s_fees = nlg_step(S, prem, withdrawal, face, dur) if tested and dur < nlg_end else (0.0, 0.0, 0.0, 0.0)
        alive = not lost and not nlg_dead and dur < nlg_end  # the guarantee could hold the policy, before the month's test
        active = tested and alive
        ok = s_tau >= 0
        if active and not ok and not nlg["catch_up"]:
            nlg_dead = True
        passes = active and ok
        w, wb = w_base, w_base
        if passes and exhausted and b["zero_lapse"]:
            wb = w = by_year(b["zero_lapse"], py)
        elif passes and not exhausted:
            w = min(1.0, max(0.0, w_base * b["held_scalar"]))
        dyn = b["dyn"]
        if dyn and not (passes and exhausted and b["zero_lapse"]):
            # dynamic lapse (not on the rate while a guarantee holds the policy at a zero account value): the fixed
            # strategies' declared rate, weighted by value (by allocation while those are 0)
            fk = [k for k in range(len(strat)) if fixed[k]]
            wts = [max(av[k], 0.0) for k in fk]
            if sum(wts) <= 0:
                wts = [alloc[k] for k in fk]
            if sum(wts) <= 0:
                wts = [1.0] * len(fk)
            declared = sum(wt * paths[k][0][t] for wt, k in zip(wts, fk)) / sum(wts)
            market = dyn["market"][1] if dyn["market"][0] == "rate" else dyn["market"][1] * rate5y(b["scenario"], t) + dyn["market"][2]
            factor = min(dyn["cap"], max(dyn["floor"], 1 + dyn["sens"] * (market - declared)))
            w = min(1.0, max(0.0, w * factor))
        wm = monthly(w)
        # loans: accrued to tau, the overloan test on the account value at tau (before the surrender charge;
        # whether or not the guarantee passes) and the new loan on the cash value at tau, at most what the
        # strategies hold. A participating loan's value stays in the strategies; a standard loan's moves
        # to the collateral, with the sweep (the collateral at tau brought up to the balance then, as far as
        # the strategies hold it), from every strategy in proportion to its value at tau
        lo = b["loans"]
        new = at = end_bal = moved = 0.0
        over = False
        if lo:
            ch = by_year(lo["charged"], py)
            accrued = bal  # the loan step at the monthiversary: nothing accrued yet
            sc_r = SC.get(x)
            avail = max(avt - (sc_r[py - 1] if py <= len(sc_r) else 0.0) * sc_face / 1000, 0.0)
            over = accrued > 0 and accrued >= avt
            if not over:
                free = sum(max(a, 0.0) for a in avt_k)
                new = min(max(min(by_year(lo["util"], py) / 12 * avail, lo["max"] * avail - accrued), 0.0), free)
                if lo["standard"]:
                    moved = new + min(max(accrued - c_tau, 0.0), free - new)
                    if moved > 0:
                        avt_k = [a - moved * max(a, 0.0) / free for a in avt_k]
                        c_tau += moved
            # an overloaned policy leaves whatever its guarantee (SPEC_41, UL E7)
            at = accrued + new
            end_bal = at * (1 + ch) ** (1 / 12)
            if over:  # every policy that does not die surrenders
                wm = 1.0
        deaths = L * qm; surr = (L - deaths) * wm
        held = exhausted and passes and not over
        zero = L - deaths - surr if exhausted and not held else 0.0
        mat = L - deaths - surr - zero if dur == mature_at - 1 else 0.0
        stay = L - deaths - surr - zero - mat
        # month-end: interest, the term credits, then fixed_first's transfer
        end_k, credit_k = [], []
        for k, s in enumerate(strat):
            e = avt_k[k] * (1 + i[k])  # a whole month from the monthiversary
            c = e * paths[k][0][t] if not fixed[k] else 0.0
            end_k.append(e + c); credit_k.append(c)
        loans_first = lo and lo["standard"] and lo["fixed_first"]
        if (b["fixed_first"] or loans_first) and stay > 0:
            # what comes from the fixed strategies first (the deductions under charge_source fixed_first, a
            # standard loan's collateral under collateral_from fixed_first) the fixed strategies give as far
            # as they hold it at the monthiversary, and the index ones the rest in proportion to their values then; the
            # rest pro rata. Independently derive the desired fixed balances by applying those priorities
            # at the monthiversary, then grow each donor at its own rate to month-end. The indexed accounts
            # receive the resulting actual debit, in their pre-deduction shares. Their own bonus and term
            # credits remain those earned on the original pro rata post-deduction balances.
            F = sum(p_ for p_, f in zip(pre, fixed) if f)
            I = sum(p_ for p_, f in zip(pre, fixed) if not f)
            endF = sum(e for e, f in zip(end_k, fixed) if f)
            if F > 0 and I > 0 and endF > 0:
                def first(values, amount):
                    """values less amount, the fixed strategies' first, the rest in proportion to the index ones'"""
                    fx = sum(v_ for v_, f in zip(values, fixed) if f)
                    ix = sum(v_ for v_, f in zip(values, fixed) if not f)
                    rest = amount - min(amount, fx)
                    return [v_ - ((min(amount, fx) * v_ / fx if fx > 0 else 0.0) if f else (rest * v_ / ix if ix > 0 else 0.0)) for v_, f in zip(values, fixed)]
                def pro_rata(values, amount):
                    total = sum(values)
                    return [v_ - amount * v_ / total for v_ in values]
                after = (first if b["fixed_first"] else pro_rata)(pre, deduct)  # the deductions
                owed = (first if loans_first else pro_rata)(after, moved) if moved > 0 else after  # then the loan
                total_before = sum(end_k)
                wanted_fixed = [max(owed[k], 0.0) * (1 + i[k]) if fixed[k] else 0.0 for k in range(len(strat))]
                transfer = endF - sum(wanted_fixed)
                tolerance = 1e-9 * max(1.0, abs(total_before))
                assert transfer >= -tolerance, f"{mp['id']} month {dur}: fixed-first requires a negative donor debit {transfer}"
                end_k = [wanted_fixed[k] if fixed[k] else e + transfer * pre[k] / I for k, e in enumerate(end_k)]
                assert all(e >= -tolerance for e in end_k), f"{mp['id']} month {dur}: negative fixed-first balance {end_k}"
                assert abs(sum(end_k) - total_before) <= tolerance, f"{mp['id']} month {dur}: fixed-first changed total value"
        c_end = c_tau * (1 + ic)  # the collateral at the month-end, per policy
        # the account value at tau, what the exits are paid on: each account grown from the monthiversary
        avx = sum(a * (1 + ik) ** tau for a, ik in zip(avt_k, i)) + c_tau * (1 + ic) ** tau
        face_start = face
        if opt == "A":
            face = max(face - withdrawal, 0.0)
        db = max(spec(face, avx), corr * avx)
        binds = 1.0 if corr * avx > spec(face, avx) else 0.0
        rates = SC.get(x)
        sc_rate = rates[py - 1] if py <= len(rates) else 0.0
        cv = max(avx - sc_rate * sc_face / 1000, 0.0)
        # at the month-end: the strategies' value of the policies staying less the next policy month's charge
        py_e = (dur + 1) // 12 + 1
        cv_e = max((sum(end_k) + c_end if stay > 0 else 0.0) - (rates[py_e - 1] if py_e <= len(rates) else 0.0) * sc_face / 1000, 0.0)
        cv_bom = cv_e
        loan_cols = {}
        if lo:  # policies whose strategies are exhausted with a balance outstanding surrender: counted overloaned
            overloaned = (surr if over else 0.0) + (zero if at > 0 else 0.0)
            # each policy leaving settles the balance at most against what it is paid; the rest is written off
            netting = deaths * min(at, db) + (surr + zero) * min(at, cv) + mat * min(at, avx)
            # the collateral's interest: on its value at the start for the month, and on what moved in at tau
            # less what the policies leaving took, from tau to the month-end
            c_int = L * C * ic + (L * moved - (L - stay) * c_tau) * ic + (L - stay) * c_tau * ((1 + ic) ** tau - 1)
            loan_cols = dict(loan_balance_bom=L * bal, new_loans=L * new, loan_interest_accrued=L * (at - bal - new) + stay * (end_bal - at),
                             loan_netting=netting, loan_write_off=(L - stay) * at - netting, overloan_lapses=overloaned,
                             collateral_value_eom=stay * c_end if stay > 0 else 0.0, collateral_interest=c_int,
                             loan_balance_eom=stay * end_bal if stay > 0 else 0.0)
            bal = end_bal if stay > 0 else 0.0
        # option budget: at the start of each index strategy's term
        budget = []
        for k, s in enumerate(strat):
            ob = 0.0
            if s["term"] and (s["budget"] or s["budget_credit"]) and (dur - starts[k]) % s["term"] == 0:
                ob = budget_at(b["scenario"], s, t, py) * L * (av[k] + net * alloc[k])
            budget.append(ob)
        # the hedge (OB2): as independent_fia.py's, on the strategy's value at the term's start
        hedge_cost = [0.0] * len(strat)
        for k, s in enumerate(strat):
            M = s["term"]
            if not hedge_on or s["method"] == "fixed" or not M:
                continue
            if (dur - starts[k]) % M == 0 and t + M < N:
                hedge_cost[k] = budget[k]
                payoffs[k][t + M] = max(0.0, paths[k][0][t + M - 1] - s["floor"]) * L * (av[k] + net * alloc[k])
            if t == 0 and hedge_held and (dur - starts[k]) % M != 0:
                end = next(j for j in range(M) if (D + j + 1 - starts[k]) % M == 0)
                if end + 1 < N:
                    payoffs[k][end + 1] = max(0.0, paths[k][0][end] - s["floor"]) * L * av[k]
        # expenses and commissions
        infl = (1 + b["infl"]) ** (t / 12)
        prems = L * prem
        maint = L * b["maint"] / 12 * infl + L * avs * b["maint_av"] / 12
        acq = (prems * b["acq_fy"] if py == 1 else 0.0) + (L * (b["acq_pp"] * infl + b["acq_1000"] * face_start / 1000) if dur == 0 and PAID == 0 else 0.0)
        on_prem = 0.0
        if L > 0:
            if py != year:
                year, paid_ytd = py, 0.0
            planned = planned_at(dur) if dur >= PAID else 0.0
            upto = min(planned, max(target - paid_ytd, 0.0))
            paid_ytd += planned
            on_prem = L * share(dur) * (upto * by_year(b["up_to"], py) + (planned - upto) * by_year(b["excess"], py))
        up = on_prem if py == 1 else 0.0
        tr = on_prem + L * avs * by_year(b["trail_av"], py - 1) / 12 if py > 1 else 0.0
        cost_coi = L * (uncut_coi - coi) if held else 0.0
        cost = L * (uncut_fees - (me + fee + per1000)) + cost_coi if held else 0.0
        stay_av = [stay * e for e in end_k]
        av_bonus = 0.0
        if bonus:  # the bonus's part of the interest: less the interest at each strategy's own rate on the same values
            leaving = L - stay
            av_bonus = sum(L * a * (ik - o) + (L * (at_ - a) - leaving * at_) * (ik - o)
                           + leaving * at_ * ((1 + ik) ** tau - (1 + o) ** tau)  # the leavers' growth to tau
                           for a, ik, o, at_ in zip(av, i, own, avt_k))
        k0 = strat[0]
        row = dict(
            qx_annual=q, wx_base=wb, wx_annual=w, inforce_bom=L, deaths=deaths, lapses=surr + zero, expiries=0.0, maturity_count=mat,
            face=face_start, account_value_bom=L * avs, premiums=prems, front_end_loads=L * load,
            partial_withdrawals=L * withdrawal, coi_charges=L * coi, policy_fees=L * fee, per_1000_charges=L * per1000,
            net_amount_at_risk=nar, corridor_binding=binds, death_benefit_per_policy=db, death_benefits=deaths * db,
            cash_value_per_policy_eom=cv_e, cash_value_inforce_eom=stay * cv_e,
            surrenders=surr * cv + L * withdrawal + mat * avx, surrender_charges=surr * (avx - cv),
            maturities=mat * avx, account_value_eom=sum(stay_av) + stay * c_end,
            credited_rate=paths[0][0][t] if fixed[0] or (dur + 1 - starts[0]) % k0["term"] == 0 else 0.0,
            maintenance_expenses=maint, premium_expenses=prems * b["maint_prem"], premium_tax=prems * b["tax"],
            acquisition_expenses=acq, expenses=maint + prems * (b["maint_prem"] + b["tax"]) + acq,
            commissions_upfront=up, commissions_trail=tr, commissions=up + tr,
            index_credits=sum(stay * c for c in credit_k), option_budget=sum(budget),
            discount_factor_mid=v ** (t + tau),
            guaranteed_zero_av_inforce=stay if held else 0.0, guarantee_cost=cost, guarantee_cost_coi=cost_coi,
            guarantee_cost_fees=cost - cost_coi, av_exhausted=1.0 if exhausted and tested else 0.0,
            guarantee_lapses=zero if active and not passes else 0.0,  # with those a balance turns into surrenders
            _stay=stay, **loan_cols)
        if b["bonus"]:
            row["av_bonus"] = av_bonus
        if hedge_on:
            row["hedge_cost"], row["hedge_payoff"] = sum(hedge_cost), sum(payoffs[k][t] for k in range(len(strat)))
        if g:  # the maximums' amounts, all policies, and the month's flag
            row.update({k: L * x_ for k, x_ in g.items()}, charges_capped=1.0 if any(caps) and L > 0 else 0.0)
        row[f"sg_{nlg['name']}_pass"] = 1.0 if passes else 0.0
        row[f"shadow_{nlg['name']}_value_at_timing"] = s_tau
        row[f"shadow_{nlg['name']}_value_eom"] = stay * s_end
        row[f"shadow_{nlg['name']}_coi"] = L * s_coi
        row[f"shadow_{nlg['name']}_fees"] = L * s_fees
        for k, s in enumerate(strat):
            n = s["name"]
            row[f"av_{n}"] = stay_av[k]
            row[f"index_credit_{n}"] = stay * credit_k[k]
            row[f"option_budget_{n}"] = budget[k]
            row[f"term_return_{n}"] = paths[k][1][t]
            row[f"credited_rate_{n}"] = paths[k][0][t]
            if hedge_on and s["method"] != "fixed":
                row[f"hedge_cost_{n}"], row[f"hedge_payoff_{n}"] = hedge_cost[k], payoffs[k][t]
        rows.append(row)
        av = end_k if stay > 0 else [0.0] * len(av)  # a contract that has gone has no account value
        C = c_end if stay > 0 else 0.0
        S = s_end if stay > 0 else 0.0                # and no shadow account
        L = stay
    d = [r["discount_factor_mid"] for r in rows]
    paid = 0.0
    if doc.get("lapse_at_horizon"):  # the lapse at the horizon: the policies left take their account value at the month-end
        last = rows[-1]
        last["_ordinary_surrenders"] = last["surrenders"]
        paid = last["account_value_eom"]
        last["lapses"] += last["_stay"]
        last["surrenders"] += paid
        last["account_value_eom"] = last["cash_value_inforce_eom"] = last["_stay"] = 0.0
        if "loan_balance_eom" in last:  # the balance netted from what they are paid, the rest written off
            netted = min(last["loan_balance_eom"], paid)
            last["_horizon_loan_netting"] = netted
            last["loan_netting"] += netted
            last["loan_write_off"] += last["loan_balance_eom"] - netted
            last["loan_balance_eom"] = 0.0
    pv = lambda k: sum(r[k] * f for r, f in zip(rows, d))
    first = next((t + 1 for t, r in enumerate(rows) if r["av_exhausted"]), 0)
    # the payment at the horizon is at the end of the last month: discounted a full month, not to tau
    summary = dict(pv_premiums=pv("premiums"), pv_death_benefits=pv("death_benefits"), pv_surrenders=pv("surrenders") + paid * (v ** N - d[-1]),
                   pv_expenses=pv("expenses"), pv_commissions=pv("commissions"), pv_option_budget=pv("option_budget"),
                   end_inforce=rows[-1]["_stay"], pv_guarantee_cost=pv("guarantee_cost"), first_zero_av_month=float(first),
                   opening_shadow_values=opening_shadow)
    return D, rows, summary, names

# --- runs ------------------------------------------------------------------------------
def run(name, basis_file, tmp, scenario=None, extra="", edit=None):
    """extra, when given, is YAML over basis_file (a file extending it); edit, a function of the
    file's text, a change to it."""
    d = f"{tmp}/{name}"; os.makedirs(d)
    src = f"extends: {basis_file}\n{extra}" if extra else open(f"{td}/{basis_file}").read()
    if edit:
        src = edit(src)
    for f in ("liability_assumptions_iul.yaml", "iul_review.yaml", "interest_scenarios_3.yaml", "index_scenarios.yaml", "ul_coi_select_ultimate.csv",
              "ul_sc_per_1000.csv", "ulsg_coi.csv", "ul_guaranteed_coi.csv", "iul_guaranteed.yaml"):
        src = src.replace(f" {f}", f" {td}/{f}")
    src = src.replace("../tables/", f"{root}/tables/")
    if scenario:
        assert src.count("  scenario: 1\n") == 1
        src = src.replace("  scenario: 1\n", f"  scenario: {scenario}\n")
    open(f"{d}/basis.yaml", "w").write(src)
    doc = load_yaml(f"{d}/basis.yaml")
    mps = f"{td}/modelpoints_iul.csv"
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\nlines_of_business:\n"
        f"  - {{name: iul, product: iul, inforce: {mps}, inforce_layout: {td}/inforce/actuarigo_iul.yaml, assumptions: {d}/basis.yaml}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                        "-reserves", f"{td}/reserves/reserves.yaml", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{name}: the engine failed:\n{p.stderr}")
    worst, n = {}, 0
    model_points = list(csv.DictReader(open(mps)))
    ids = [mp["id"] for mp in model_points]
    assert len(ids) == len(set(ids)), "duplicate input IDs"
    summary = read_unique(f"{d}/out/iul/policy_summary.csv", ids)
    held, matured, binding, cells6, overloaned, loaned, negative = 0, 0, 0, 0, 0, 0, 0
    for mp in model_points:
        D, rows, s, names = project(doc, mp)
        opening, monthly_reserves = prospective(rows, basis(resolve(doc, mp))["disc"], "iul", bool(doc.get("lapse_at_horizon")))
        s["opening_reserve"] = opening
        negative += int(opening < 0) + sum(v < 0 for v in monthly_reserves)
        for row, reserve in zip(rows, monthly_reserves):
            row["reserve_eom"] = reserve
        clear_gone(rows)
        got = list(csv.DictReader(open(f"{d}/out/iul/{mp['id']}_cashflows.csv")))
        sm = summary[mp["id"]]
        assert [int(g["month"]) for g in got] == list(range(1, N + 1)), f"FAIL: {name}/{mp['id']}: missing or duplicate detail month"
        assert int(sm["duration_months_at_start"]) == D
        assert sm["strategies"] == "|".join(names), f"{mp['id']}: strategies {sm['strategies']}, want {names}"
        held += sum(r["guaranteed_zero_av_inforce"] > 0 for r in rows)
        matured += any(r["maturity_count"] > 0 for r in rows)
        binding += any(r["corridor_binding"] for r in rows)
        cells6 += len(names) == 6
        overloaned += any(r.get("overloan_lapses", 0) > 0 for r in rows)
        loaned += any(r.get("new_loans", 0) > 0 for r in rows)
        sm = dict(sm, first_zero_av_month=sm["first_zero_av_month"] or "0")
        # detail files have 10 decimals, the summary 6
        # a strategy's value to 1e-9 of the cell's account value: a fixed strategy that standard loans taken
        # from the fixed strategies first all but empty ends at the rounding of a subtraction of values
        # the size of the account value, floored at 0
        checks = [(k, r[k], g[k], 1e-9, r["account_value_eom"] if k.startswith("av_") and k != "av_bonus" else 0.0)
                  for r, g in zip(rows, got) for k in r if not k.startswith("_")]
        checks += [(k, s[k], sm[k], 1e-6, 0.0) for k in s]
        for k, want, have, tol, scale in checks:
            diff, _ = compare(want, have, f"{name}/{mp['id']}/{k}", tol)
            diff = abs(want - float(have)) / max(1.0, abs(want), scale)
            key = k.split("_")[0] + "_" + k.split("_")[1] if k.startswith(("av_", "index_credit_", "option_budget_", "term_return_", "credited_rate_")) else k
            if diff > worst.get(key, (-1,))[0]:
                worst[key] = (diff, mp["id"], k, want, have, tol)
            n += 1
    bad = {k: w for k, w in worst.items() if w[0] > w[5]}
    if name == "base":
        first_mp = model_points[0]
        first_rows = project(doc, first_mp)[1]
        opening = prospective(first_rows, basis(resolve(doc, first_mp))["disc"], "iul")[0]
        mutation_probes(f"{d}/out/iul/policy_summary.csv", ids, first_mp["id"], opening, d)
    print(f"{name}: {n} values compared, worst relative difference {max(w[0] for w in worst.values()):.2e}; {negative} negative reserves, "
          f"{cells6} six-strategy cells, {held} policy-months held at a zero account value, {binding} cells with the corridor binding, {matured} maturing"
          + (f", {loaned} cells with loans, {overloaned} overloaned" if loaned else ""))
    for k, (diff, pid, col, want, have, _) in sorted(bad.items()):
        print(f"  DIFF {col}: {pid} want {want!r} got {have!r} ({diff:.2e})")
    return not bad

tmp = mkdtemp()
ok = run("base", "liability_assumptions_iul.yaml", tmp)
ok &= run("fixed_first", "iul_fixed_first.yaml", tmp)
ok &= run("down", "liability_assumptions_iul.yaml", tmp, scenario=3)
ok &= run("review", "iul_review.yaml", tmp)
ok &= run("dynamic", "liability_assumptions_iul.yaml", tmp,
          extra="indexed_universal_life:\n  scenario: 2\nlapse:\n  dynamic:\n    market_rate: {tenor: 5y}\n    sensitivity: 5\n    floor: 0.5\n    cap: 2.5\n")
ok &= run("coi_floor", "liability_assumptions_iul.yaml", tmp, extra="indexed_universal_life:\n  coi:\n    additive: -0.002\n")
ok &= run("high_discount", "liability_assumptions_iul.yaml", tmp, extra="discount_rate: 1.00\n")
ok &= run("base_horizon", "liability_assumptions_iul.yaml", tmp, extra="lapse_at_horizon: true\n")
ok &= run("review_horizon", "iul_review.yaml", tmp, extra="lapse_at_horizon: true\n")
# The guaranteed maximums (SPEC_36), pro rata and fixed_first.
ok &= run("guaranteed", "iul_guaranteed.yaml", tmp)
ok &= run("guaranteed_fixed_first", "iul_guaranteed.yaml", tmp, extra="indexed_universal_life:\n  charge_source: fixed_first\n")
# Standard loans (the review's, with a collateral account credited at 3.5%) under fixed_first charges, their
# collateral from the fixed strategies first (the default, as the charges) and pro rata (SPEC_40g); and pro rata
# charges with the collateral from the fixed strategies first.
standard = "policy_loans:\n  type: standard\n  credited_rate_on_collateral: 0.035\n"
ok &= run("loans_fixed_first", "iul_review.yaml", tmp, extra="indexed_universal_life:\n  charge_source: fixed_first\n" + standard)
ok &= run("loans_collateral_pro_rata", "iul_review.yaml", tmp,
          extra="indexed_universal_life:\n  charge_source: fixed_first\n" + standard + "  collateral_from: pro_rata\n")
ok &= run("loans_collateral_fixed_first", "iul_review.yaml", tmp, extra=standard + "  collateral_from: fixed_first\n")
# OB1 on indexed universal life: SP500_CAP made a specified strategy crediting its option budget (the
# 5-year rate less 1% read at each term's start), grown over the term at the 1-year rate read between
# the file's 3m and 5y columns (OB2), on scenario 2 (rates rising from month 12). Then (OB2) the
# hedge's cash flows on every index strategy: each term's cost (its option budget) and payoff, the
# payoff of the options held at the valuation date included, then not, in the reserves.
cap = ("      method: cap\n      term_months: 12\n      index: {scenario: SP500}\n      cap_by_policy_year: [0.095, 0.09]\n"
       "      option_budget_pct_by_policy_year: [0.045]\n")
def budget(src):
    assert src.count(cap) == 1 and src.count("  scenario: 1\n") == 1
    return src.replace(cap, "      method: specified\n      term_months: 12\n      renewal:\n        budget: {rate: {tenor: 5y, spread: -0.01}}\n").replace(
        "  scenario: 1\n", "  scenario: 2\n")
ok &= run("budget", "liability_assumptions_iul.yaml", tmp, edit=budget)
for held in ("true", "false"):
    def hedged(src, held=held):
        assert src.count("indexed_universal_life:\n") == 1
        return budget(src).replace("indexed_universal_life:\n", f"indexed_universal_life:\n  hedge: {{cash_flows: true, term_in_progress_payoff: {held}}}\n")
    ok &= run("hedge" + ("" if held == "true" else "_held_not_included"), "liability_assumptions_iul.yaml", tmp, edit=hedged)
print("all agree" if ok else "DIFFERENCES FOUND")
sys.exit(0 if ok else 1)
