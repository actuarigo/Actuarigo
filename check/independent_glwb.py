"""Independent check of the GLWB rider on an FIA and an FDA.

Runs the Go engine on the GLWB test fixtures (testdata/fia_glwb.yaml and
testdata/fda_glwb.yaml, with their model points) and recomputes every
policy's rider month by month from the engine's method (the two account value pools included),
with no code shared with the engine: utilization as two pools, the contracts not
withdrawing and those withdrawing (each month's starters, the utilization's
increase over what has started, of those not started, leaving the first and
joining the second with their account value, their bases after the month's
anniversary and premium and the percentage at their attained age; the
withdrawals, fee, excess, moneyness, surrender rate, ratchet and exhaustion
each pool's own; a fresh withdrawing pool once one runs out), the roll-up
(simple from issue with the rebuilt roll-up base, compound from the
valuation date, until the first withdrawal or not), the annual ratchet (and
after withdrawals, or not), premiums, the rider's withdrawal and fee, excess
withdrawals pro rata and dollar for dollar, moneyness and the lapse factor,
exhaustion (the share kept in force, and the part of that month's
guaranteed withdrawal the account value could not pay) and the company's
lifetime payments; and the benefit-base features of income FIAs
(testdata/fia_glwb_income.yaml): the premium bonus to the benefit base, the
roll-up on a multiple of the year's credited rate stacked on a fixed rate,
the income increase with the credited rate (and the ratchet never on top
of it), the income start conditions and the annual fee,
and their PVs and the line totals. The paying state: from the month after
the account value runs out (whatever premium was paid in it), and from
month 1 for a record withdrawing at a zero account value at the valuation
date, continuing contractual roll-ups apply at eligible anniversaries and
the company pays the full guaranteed amount every month, with no
premium, commission, surrender, annuitization or cash value (the minimum
cash value's included; none at the valuation date for a record paying from
the start). Moneyness is each pool's benefit base over its account value,
both at the start of the month, before the month's premium and an
anniversary's roll-up or ratchet (the starters joining the withdrawing pool
bring theirs at the start of the month); in the issue month it is 1. At a
zero account value it is the lapse table's last point (1 with no base).

The account value itself is the engine's: the crediting, index credits and
deductions are checked by check/independent_fia.py and
check/independent_fda.py, and the pools against the split cells they stand
for by TestGLWBPoolsSplitCells. From the engine's monthly detail this script
reads only what the rider does not decide: each pool's account value at the
month-end (glwb_av_not_withdrawing, glwb_av_withdrawing; the pools' policies
are its own), the premium, the monthly q and annual surrender rate before
the rider, and the annuitizations (one constant rate); and, for the credited rate, the account
value at the month-end (the month's credited rate is the interest per
contract staying, its account value at the month-end less what it held at
τ, over what it held at τ: the account value at the start of the month with
the premium, less the withdrawals and fees taken). It then checks against the engine the
benefit base, guaranteed amount, utilization, moneyness (the point the
factor is read at), the rider's
withdrawals and fee, the partial withdrawals (the basis' plus the rider's),
the monthly surrender rate, the in force, the lapses (nobody withdrawing lapses at a pool's exhaustion),
payments after it (mortality alone), the PVs and the aggregate columns; and
the annuitizations' account value, paid out as annuitization benefits (the
annuitizing contracts times the account value per contract at τ, none while
the rider pays; in months with a single pool in force), in the net cash flow
beside the rider's payments and in pv_annuitizations. The pools' policies
come from the detail's rounded rates, so values per policy agree to about
1e-6 at a few thousandths of a policy in force.

Two runs: the fixtures as shipped, and the same with lapse_at_horizon: true:
in the last month every contract still in force at the month-end, those the
rider pays at a zero account value too, lapses then (the month's lapses are
the month's surrenders, none in the paying state, plus those in force at the
month-end: after mortality alone in the paying state), the paying contracts
paid nothing more than the month's guaranteed payment, with no account
value, cash value or contract in force left after it.

Assumes the fixture basis as written below. Usage, from the repo root:
python3 check/independent_glwb.py ."""
import copy, csv, sys, os, subprocess, tempfile, datetime as dt
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.paid import effective_issue, paid_months  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths, write_with_reserve_method  # noqa: E402
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
START = dt.date(2026, 2, 1)
N = 600
TAU = 0.5

def steps(*pts):
    return list(pts)

def step_at(table, x):
    """The value at the last point at or below x; the first below the table."""
    v = table[0][1]
    for at, val in table:
        if at > x:
            break
        v = val
    return v

def by_year(vec, py):
    return vec[min(py - 1, len(vec) - 1)] if vec else 0.0

# --- the bases (fia_glwb.yaml on liability_assumptions_fia.yaml; fda_glwb.yaml on liability_assumptions_fda.yaml)
FIA = dict(
    disc=0.045, pw=[0.00, 0.01], rider_fee_av=0.0, policy_fee=0.0,
    roll=dict(rate=0.07, type="simple", years=10, until=True, frm="issue"),
    ratchet=True, after=True,
    pct=lambda sex: steps((55, 0.040), (60, 0.045), (65, 0.050), (70, 0.055), (75, 0.060)) if sex == "F"
    else steps((55, 0.045), (60, 0.050), (65, 0.055), (70, 0.060), (75, 0.065)),
    util=lambda age, py: step_at(steps((60, 0.10), (65, 0.50), (70, 0.80), (75, 0.95)), age),
    eff=1.0, excess="pro_rata", fee=0.0095,
    lapse=steps((1.0, 1.0), (1.5, 0.5), (2.0, 0.2)))
# fia_glwb_income.yaml: fia_glwb.yaml with the income FIA features
INCOME = dict(FIA, roll=dict(rate=0.02, type="credited", mult=1.5, years=10, until=True, frm="issue"),
              bonus=0.35, bonus_months=18, increase=True, after_years=5, min_age=60, annual_fee=True)
FDA = dict(
    disc=0.045, pw=[0.00, 0.02], rider_fee_av=0.0, policy_fee=0.0,
    roll=dict(rate=0.05, type="compound", years=5, until=False, frm="valuation"),
    ratchet=True, after=False,
    pct=lambda sex: steps((50, 0.035), (60, 0.045), (70, 0.055), (80, 0.065)),
    util=lambda age, py: by_year([0.0, 0.05, 0.10, 0.20, 0.30, 0.40, 0.50, 0.60, 0.70, 0.80], py),
    eff=0.9, excess="dollar_for_dollar", fee=0.0100,
    lapse=None)

def completed_months(issue, at):
    m = (at.year - issue.year) * 12 + at.month - issue.month
    if at.day < issue.day:
        m -= 1
    return m

def run_engine(d, horizon=False):
    lines = [("fia_glwb", "fia", "modelpoints_fia_glwb.csv", "actuarigo_fia_glwb.yaml", "fia_glwb.yaml"),
             ("fda_glwb", "fda", "modelpoints_fda_glwb.csv", "actuarigo_fda_glwb.yaml", "fda_glwb.yaml"),
             ("fia_glwb_income", "fia", "modelpoints_fia_glwb_income.csv", "actuarigo_fia_glwb.yaml", "fia_glwb_income.yaml")]
    with open(f"{d}/projection.yaml", "w") as f:
        # The FIA lines' scenario files; the FDA line's one-scenario level path is scenario 1 of the three.
        f.write(f"valuation_date: {VAL}\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: {TAU}\n"
                f"scenarios: {{interest: {td}/interest_scenarios_3.yaml, index: {td}/index_scenarios.yaml, run: 1}}\nlines_of_business:\n")
        for name, prod, mp, lay, a in lines:
            if horizon:
                open(f"{d}/{name}_basis.yaml", "w").write(f"extends: {td}/{a}\nlapse_at_horizon: true\n")
                a = f"{d}/{name}_basis.yaml"
            else:
                a = f"{td}/{a}"
            f.write(f"  - name: {name}\n    product: {prod}\n    inforce: {td}/{mp}\n    inforce_layout: {td}/inforce/{lay}\n    assumptions: {a}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", write_with_reserve_method(f"{d}/projection.yaml"), "-financials", "none", "-nonforfeiture", "none",
                        "-detail", "all", "-workers", "1", "-out", f"{d}/out"]),
                       cwd=root, capture_output=True, text=True)
    if p.returncode != 0:
        sys.exit("engine run failed:\n" + p.stdout + p.stderr)
    return f"{d}/out"

class Rider:
    """One pool's rider, per policy of the pool: the not-withdrawing pool's (u = 0: base B and
    roll-up base R) or a withdrawing pool's (u = 1: base S, guaranteed annual amount A, roll-up
    base SR)."""

    def __init__(self, B, R):
        self.B, self.R, self.u, self.S, self.A, self.SR = B, R, 0.0, 0.0, 0.0, 0.0
        self.paying = False      # its account value ran out: the company pays it
        self.anniversaries = 0
        self.year_growth = 1.0   # 1 + the rate credited since the last anniversary

    def base(self):
        return (1 - self.u) * self.B + self.S

    def anniversary(self, b, dur, av):
        """The roll-up, income increase and ratchet at an anniversary, on av, the pool's own
        account value per policy before the month's starters join it."""
        ro = b["roll"]
        mult = ro.get("mult", 1.0) if ro["type"] == "credited" else 1.0
        self.anniversaries += 1
        years = self.anniversaries if ro["frm"] == "valuation" else dur // 12
        credited = 0.0 if self.paying else max(0.0, self.year_growth - 1)
        self.year_growth = 1.0
        inc = 1.0
        if not self.paying and b.get("increase") and self.u > 0:
            inc = 1 + mult * credited
            self.A *= inc
        if years <= ro["years"]:
            if ro["type"] == "credited":
                k = ks = 1 + ro["rate"] + ro["mult"] * credited
            elif ro["type"] == "compound":
                k = ks = 1 + ro["rate"]
            else:
                k = 1 + ro["rate"] * self.R / self.B if self.B > 0 else 1
                ks = 1 + ro["rate"] * self.SR / self.S if self.S > 0 else 1
            self.B *= k
            if not ro["until"]:
                self.S, self.A = self.S * ks, self.A * ks
        if not self.paying and b["ratchet"]:
            if av > self.B:
                self.B, self.R = av, av
            if b["after"] and self.u > 0 and self.S > 0 and av > self.S / self.u:
                k = av * self.u / self.S  # the income takes the larger of the ratchet and the increase
                self.S, self.A, self.SR = self.S * k, self.A * max(1.0, k / inc), self.S * k

    def premium(self, b, dur, prem):
        if prem <= 0:
            return
        p = prem * (1 + b["bonus"]) if b.get("bonus") and dur < b["bonus_months"] else prem
        if self.S > 0:
            self.A *= (self.S + self.u * p) / self.S
        self.B, self.R, self.S, self.SR = self.B + p, self.R + p, self.S + self.u * p, self.SR + self.u * p

    def fee(self, b, dur, av, prem):
        if av + prem <= 0:
            return 0.0
        if not b.get("annual_fee"):
            return b["fee"] * self.base() / 12
        return b["fee"] * self.base() if (dur + 1) % 12 == 0 else 0.0  # the year's fee, in its last month

    def excess(self, b, pw, base_av):
        if pw <= 0 or base_av <= 0:
            return
        u = self.u
        e, g = 0.0, 0.0
        if u > 0:
            g = self.A / u / 12
            e = max(0.0, pw - g * (1 - b["eff"]))
        if b["excess"] == "dollar_for_dollar":
            if self.B > 0:
                nb = max(0.0, self.B - pw)
                self.R *= nb / self.B
                self.B = nb
            if u > 0 and self.S > 0 and e > 0:
                per = self.S / u
                k = max(0.0, per - e) / per
                self.S, self.A, self.SR = self.S * k, self.A * k, self.SR * k
        else:
            k = min(1.0, pw / base_av)
            self.B, self.R = self.B * (1 - k), self.R * (1 - k)
            left = base_av - g * b["eff"]
            if u > 0 and e > 0 and left > 0:
                k = 1 - min(1.0, e / left)
                self.S, self.A, self.SR = self.S * k, self.A * k, self.SR * k


class Pool:
    """One account value pool of the cell: its rider, its policies at the start of the month
    and staying at its end, and its account value per policy at the start of the month."""

    def __init__(self, rider, withdrawing):
        self.rider, self.withdrawing = rider, withdrawing
        self.bom, self.stay, self.av = 0.0, 0.0, 0.0
        self.start_base = 0.0  # its benefit base per policy at the start of the month


def check_policy(b, mp, rows, report, horizon=False):
    """Recomputes one record's rider, as the cell's two account value pools (the product
    documents' GLWB rider section, Two pools): the contracts not withdrawing, and those withdrawing, which
    the month's starters join (the utilization's increase over what has started, of those not
    started) with their account value, their bases after the month's anniversary and premium
    and the guaranteed amount at their attained age; a fresh withdrawing pool once one runs
    out. Each pool's account value is the engine's (glwb_av_not_withdrawing and
    glwb_av_withdrawing, at the month-end); everything else of the pools is recomputed here,
    and the cell's columns checked: the pools' sums, and their values per policy weighted by
    the policies they are per. Returns the record's payments and annuitization benefits by
    month."""
    id_ = mp["id"]
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    start = completed_months(issue, START)
    # the policy months that began on or before the valuation date: their anniversaries are in the record
    paid = paid_months(dt.date.fromisoformat(mp["issue_date"]), VAL)
    issue_age = int(mp["issue_age"])
    av0 = float(mp["account_value"]) if mp["account_value"] else (sum(float(x) for x in mp["strategy_values"].split("|")) if mp.get("strategy_values") else 0.0)
    base0 = float(mp["glwb_benefit_base"]) if mp["glwb_benefit_base"] else av0
    started = mp["glwb_withdrawals_started"].strip().upper() == "Y"
    start_age = int(mp["glwb_start_age"]) if mp["glwb_start_age"] else issue_age + start // 12
    ro = b["roll"]
    pct = b["pct"](mp["sex"])
    R0 = base0
    if ro["type"] == "simple" and ro["frm"] == "issue":
        R0 = base0 / (1 + ro["rate"] * min(ro["years"], max(paid - 1, 0) // 12))
    lives0 = float(rows[0]["inforce_bom"])
    notw = Pool(Rider(base0, R0), False)
    active = None    # the withdrawing pool starters join
    paying = []      # withdrawing pools whose account value ran out
    if started:
        active = Pool(Rider(base0, R0), True)
        r = active.rider
        r.u, r.S, r.SR, r.A = 1.0, base0, R0, step_at(pct, start_age) * base0
        active.stay = lives0
        if start > 0 and av0 <= 0:  # withdrawing at a zero account value at the valuation date: paying from month 1
            r.paying, active = True, None
            paying.append(Pool(r, True))
            paying[-1].stay = lives0
    else:
        notw.stay = lives0
    u_moved = 0.0   # the utilization the starters have reached
    available = lambda dur: dur >= b.get("after_years", 0) * 12 and issue_age + dur // 12 >= b.get("min_age", 0)
    pays, annz = [0.0] * N, [0.0] * N
    worst = 0.0
    def near(what, t, got, want, tol=1e-6):
        nonlocal worst
        rel = abs(got - want) / max(1.0, abs(want))
        worst = max(worst, rel)
        if rel > tol:
            report.append(f"{id_} month {t + 1}: {what} {got} != {want}")
    av_notw_end, av_w_end = av0, 0.0  # the pools' account values (all policies) at the month-end before
    am_seen = [0.0, 0.0]              # the most annuitizations in a month so far, and the monthly rate they give
    for t in range(N):
        r = rows[t]
        dur = start + t
        py, age = dur // 12 + 1, issue_age + dur // 12
        lives = float(r["inforce_bom"])
        if lives <= 0:
            break
        # each pool's account value per policy at the start of the month, from the month before's end
        if t == 0:
            notw.av = av0
            if active:
                active.av = av0
        else:
            notw.av = av_notw_end / notw.stay if notw.stay > 0 else 0.0
            if active:
                active.av = av_w_end / active.stay if active.stay > 0 else 0.0
        for p in paying:
            p.av = 0.0
        # the starters: their share of the not-withdrawing pool's policies
        moved = 0.0
        if not started and notw.stay > 0 and available(dur):
            nu = b["util"](age, py)
            if nu > u_moved:
                f = 1.0 if nu >= 1 else (nu - u_moved) / (1 - u_moved)
                u_moved = nu
                moved = notw.stay if f == 1.0 else notw.stay * f
        notw.bom = notw.stay - moved
        if active:
            active.bom = active.stay
        for p in paying:
            p.bom = p.stay
        pooled = notw.bom + moved + (active.bom if active else 0.0) + sum(p.bom for p in paying)
        near("in force (the pools')", t, lives / max(lives, 1e-300), pooled / max(lives, 1e-300), 1e-6)
        if pooled > 0:  # the pools' shares as recomputed, on the engine's in force (the detail's rounding builds up)
            k = lives / pooled
            moved *= k
            for x in [notw, active] + paying:
                if x:
                    x.bom *= k
        n_payers = notw.bom + moved + (active.bom if active else 0.0)
        prem = float(r["premiums"]) / n_payers if n_payers > 0 else 0.0  # per policy of the pools not paid by the company
        # each pool's benefit base at the start of the month, before the anniversary and the
        # premium: the moneyness's
        notw.start_base = notw.rider.base()
        if active and active.bom > 0:
            active.start_base = active.rider.base()
        # Empty accounts still receive contractual continuing roll-ups. They
        # receive no credited interest, income increase or account-value ratchet.
        if dur % 12 == 0 and dur > 0 and dur >= paid:
            for pool in paying:
                pool.rider.anniversary(b, dur, 0.0)
        # the not-withdrawing pool's rider (nobody in it withdraws): the anniversary, the premium
        if dur % 12 == 0 and dur > 0 and dur >= paid:
            notw.rider.anniversary(b, dur, notw.av)
        notw.rider.premium(b, dur, prem)
        # the withdrawing pool: its own anniversary and premium, then the starters join it
        if active and active.bom > 0:
            if dur % 12 == 0 and dur > 0 and dur >= paid:
                active.rider.anniversary(b, dur, active.av)
            active.rider.premium(b, dur, prem)
        if moved > 0:
            nr = notw.rider
            a = step_at(pct, age) * nr.B
            if not active or active.bom <= 0:
                if not active:
                    active = Pool(copy.copy(nr), True)  # the pool's contracts were the not-withdrawing pool's
                w = 1.0
            else:
                w = moved / (active.bom + moved)
            ar = active.rider
            if w == 1.0:
                ar.S, ar.SR, ar.A = nr.B, nr.R, a
                active.av = notw.av
                active.start_base = notw.start_base
            else:
                ar.S, ar.SR, ar.A = (1 - w) * ar.S + w * nr.B, (1 - w) * ar.SR + w * nr.R, (1 - w) * ar.A + w * a
                active.av = (1 - w) * active.av + w * notw.av
                active.start_base = (1 - w) * active.start_base + w * notw.start_base
            ar.u = 1.0
            active.bom += moved
        # the riders' withdrawals and fees, the basis' withdrawals and the excess over the guarantee
        pool_list = [x for x in [notw, active] if x]
        flows = {}
        for x in pool_list:
            pw = x.av * by_year(b["pw"], py) / 12
            rider_w = x.rider.A * b["eff"] / 12 if x.withdrawing else 0.0
            fee = x.rider.fee(b, dur, x.av, prem)
            x.rider.excess(b, pw, x.av + prem)
            flows[id(x)] = (pw, rider_w, fee)
        # the pools' payments while the company pays them
        for x in paying:
            pays[t] += x.bom * x.rider.A * b["eff"] / 12
        # moneyness and the surrender rate, each pool on its own (none while paying)
        w_base = 1 - (1 - float(r["wx_annual"])) ** (1 / 12)
        rates = {}
        for x in pool_list:
            base, mav = x.start_base, x.av
            mny, factor = 0.0, 1.0
            if dur == 0:  # the issue month: moneyness 1, whatever the values
                mny = 1.0
                if b["lapse"]:
                    factor = step_at(b["lapse"], mny)
            elif mav > 0:
                mny = base / mav
                if b["lapse"]:
                    factor = step_at(b["lapse"], mny)
            elif base > 0 and b["lapse"]:
                mny, factor = b["lapse"][-1]
            rates[id(x)] = (mny, min(1.0, w_base * factor))
        qm = float(r["qx_monthly"])
        exposed = sum((x.bom - x.bom * qm) * (1 - rates[id(x)][1]) for x in pool_list)
        # the annuitization rate, one constant rate: read from the month with the most
        # annuitizations so far (the detail's rounding of a few is too coarse)
        if exposed > 0 and float(r["annuitizations"]) > am_seen[0]:
            am_seen[:] = [float(r["annuitizations"]), float(r["annuitizations"]) / exposed]
        am = am_seen[1]
        # the cell's columns: the pools' sums, values per policy weighted
        near("wx_monthly", t, float(r["wx_monthly"]), sum(x.bom * rates[id(x)][1] for x in pool_list) / lives, 1e-8)
        near("glwb_moneyness", t, float(r["glwb_moneyness"]), sum(x.bom * rates[id(x)][0] for x in pool_list) / lives)
        everyone = pool_list + paying
        exhausts = {}
        for x, end in ((notw, float(r["glwb_av_not_withdrawing"])), (active, float(r["glwb_av_withdrawing"]))):
            exhausts[id(x)] = x is not None and x.bom > 0 and end == 0 and t < N - 1
        if not any(exhausts.values()):
            w_in = sum(x.bom for x in everyone if x.withdrawing)
            near("glwb_benefit_base", t, float(r["glwb_benefit_base"]), sum(x.bom * x.rider.base() for x in everyone) / lives)
            near("glwb_guaranteed_amount", t, float(r["glwb_guaranteed_amount"]),
                 sum(x.bom * x.rider.A for x in everyone if x.withdrawing) / w_in if w_in > 0 else 0.0)
            near("glwb_utilization", t, float(r["glwb_utilization"]), w_in / lives, 1e-7)
            near("glwb_withdrawals", t, float(r["glwb_withdrawals"]), sum(x.bom * flows[id(x)][1] for x in pool_list))
            near("glwb_fee", t, float(r["glwb_fee"]), sum(x.bom * flows[id(x)][2] for x in pool_list))
            near("partial_withdrawals", t, float(r["partial_withdrawals"]), sum(x.bom * (flows[id(x)][0] + flows[id(x)][1]) for x in pool_list))
        if active and exhausts[id(active)]:
            # the account pays what it can of the month's withdrawals, the rider's part in
            # proportion; the company pays the rest of it
            pw, rider_w, _ = flows[id(active)]
            taken = float(r["partial_withdrawals"]) - notw.bom * flows[id(notw)][0]
            if rider_w > 0:
                pays[t] += max(0.0, active.bom * rider_w - taken * rider_w / (rider_w + pw))
        # the decrements, each pool's
        surrenders = 0.0
        for x in pool_list:
            d = x.bom * qm
            s = (x.bom - d) * rates[id(x)][1]
            surrenders += s
            x.stay = x.bom - d - s - (x.bom - d - s) * am
        for x in paying:
            x.stay = x.bom * (1 - qm)  # mortality alone
        zero_lapses = 0.0
        if exhausts[id(notw)]:  # nobody withdrawing: they lapse with nothing
            zero_lapses, notw.stay = notw.stay, 0.0
        if not (horizon and t == N - 1):
            near("lapses", t, float(r["lapses"]), surrenders + zero_lapses, 1e-9)
        # the month's credited rate, each pool's on its own account value
        for x, end in ((notw, float(r["glwb_av_not_withdrawing"])), (active, float(r["glwb_av_withdrawing"]))):
            if x is None or exhausts[id(x)] or x.stay <= 0:
                continue
            pw, rider_w, fee = flows[id(x)]
            at_tau = x.av + prem - (pw + rider_w + fee)
            if at_tau > 0:
                x.rider.year_growth *= 1 + (end / x.stay - at_tau) / at_tau
        av_notw_end, av_w_end = float(r["glwb_av_not_withdrawing"]), float(r["glwb_av_withdrawing"])
        all_paying = not pool_list or all(x.bom <= 0 for x in pool_list)
        if all_paying:
            near("premiums while paying", t, prem, 0.0, 1e-12)
            near("commissions while paying", t, float(r["commissions"]), 0.0, 1e-12)
            near("cash_value_per_policy_eom while paying", t, float(r["cash_value_per_policy_eom"]), 0.0, 1e-12)
            near("cash_value_inforce_eom while paying", t, float(r["cash_value_inforce_eom"]), 0.0, 1e-12)
        near("glwb_payments", t, float(r["glwb_payments"]), pays[t])
        near("annuity_payments", t, float(r["annuity_payments"]), pays[t])
        # annuitization benefits: the annuitizing contracts' account value at τ (the death benefit
        # per contract), paid out; the net cash flow pays them beside the rider's payments. With
        # both pools in force each annuitizes at its own value, which the detail does not show:
        # the engine's (TestGLWBPoolsSplitCells checks the pools against the cells they stand for).
        if sum(1 for x in pool_list + paying if x.bom > 0) > 1:
            annz[t] = float(r["annuitization_av"])
        else:
            annz[t] = float(r["annuitizations"]) * float(r["death_benefit_per_policy"])
            near("annuitization_av", t, float(r["annuitization_av"]), annz[t])
        net = sum(float(r[k]) * sign for k, sign in (("premiums", 1), ("death_benefits", -1), ("expenses", -1), ("commissions", -1),
                                                      ("surrenders", -1))) - pays[t] - annz[t]
        near("net_cash_flow", t, float(r["net_cash_flow"]), net)
        if active and exhausts[id(active)]:
            # the withdrawing pool stays in force at a zero account value; the rest keep theirs
            left = sum(x.stay for x in pool_list + paying)
            kept = active.stay / left if left > 0 else 0.0
            report.append(f"  {id_}: withdrawing pool exhausted in month {t + 1}, share kept {kept:.4f}, paid {pays[t]:.2f} that month")
            if not notw.stay > 0:
                near("cash_value_inforce_eom in the exhaustion month", t, float(r["cash_value_inforce_eom"]), 0.0, 1e-12)
            active.rider.paying = True
            paying.append(active)
            active = None
        if horizon and t == N - 1:
            # the lapse at the horizon: every contract left at the month-end lapses then;
            # one the rider pays at a zero account value is paid nothing for it
            stay = sum(x.stay for x in pool_list + paying)
            near("lapses at the horizon", t, float(r["lapses"]), surrenders + zero_lapses + stay, 1e-9)
            if all_paying:
                near("surrenders at the horizon (paying)", t, float(r["surrenders"]), 0.0, 1e-12)
            near("account_value_eom at the horizon", t, float(r["account_value_eom"]), 0.0, 1e-12)
            near("cash_value_inforce_eom at the horizon", t, float(r["cash_value_inforce_eom"]), 0.0, 1e-12)
            report.append(f"  {id_}: {stay:.6f} in force at the horizon lapse{' (paying, paid nothing)' if all_paying else ''}")
        elif all_paying and t + 1 < N:
            near("annuitizations at a zero account value", t, float(r["annuitizations"]), 0.0, 1e-12)
    if started and start > 0 and av0 <= 0:
        report.append(f"  {id_}: withdrawing at a zero account value at the valuation date, paid {pays[0]:.2f} in month 1")
    return pays, annz, worst

def main(horizon):
    report, totals = [], {}
    with tempfile.TemporaryDirectory() as d:
        out = run_engine(d, horizon)
        for line, b, mpfile in (("fia_glwb", FIA, "modelpoints_fia_glwb.csv"), ("fda_glwb", FDA, "modelpoints_fda_glwb.csv"),
                                ("fia_glwb_income", INCOME, "modelpoints_fia_glwb_income.csv")):
            worst, pv_all, pv_annz, pays_all = 0.0, 0.0, 0.0, [0.0] * N
            summary = {x["id"]: x for x in csv.DictReader(open(f"{out}/{line}/policy_summary.csv"))}
            for mp in csv.DictReader(open(f"{td}/{mpfile}")):
                rows = list(csv.DictReader(open(f"{out}/{line}/{mp['id']}_cashflows.csv")))
                pays, annz, w = check_policy(b, mp, rows, report, horizon)
                if horizon and float(summary[mp["id"]]["end_inforce"]) != 0:
                    report.append(f"{mp['id']}: end_inforce {summary[mp['id']]['end_inforce']}, want 0 (lapse_at_horizon)")
                av0 = float(mp["account_value"] or 0) if not mp.get("strategy_values") else sum(float(x) for x in mp["strategy_values"].split("|"))
                if mp["glwb_withdrawals_started"].strip().upper() == "Y" and av0 <= 0 and float(summary[mp["id"]]["opening_cash_value_total"]) != 0:
                    report.append(f"{mp['id']}: opening_cash_value_total {summary[mp["id"]]["opening_cash_value_total"]}, want 0 (paying from the start)")
                worst = max(worst, w)
                for t, p in enumerate(pays):
                    pays_all[t] += p
                    pv_all += p * (1 + b["disc"]) ** (-(t + TAU) / 12)
                    pv_annz += annz[t] * (1 + b["disc"]) ** (-(t + TAU) / 12)
            agg = [x for x in csv.DictReader(open(f"{out}/{line}/aggregate_summary.csv")) if x["group"] == "ALL"][0]
            if abs(float(agg["pv_glwb_payments"]) - pv_all) > 1e-6 * max(1, pv_all):
                report.append(f"{line}: pv_glwb_payments {agg['pv_glwb_payments']} != {pv_all}")
            if abs(float(agg["pv_annuity_payments"]) - pv_all) > 1e-6 * max(1, pv_all):
                report.append(f"{line}: pv_annuity_payments {agg['pv_annuity_payments']} != {pv_all}")
            if abs(float(agg["pv_annuitizations"]) - pv_annz) > 1e-6 * max(1, pv_annz):
                report.append(f"{line}: pv_annuitizations {agg['pv_annuitizations']} != {pv_annz}")
            cf = [x for x in csv.DictReader(open(f"{out}/{line}/aggregate_cashflows.csv")) if x["group"] == "ALL"]
            for t, x in enumerate(cf):
                if abs(float(x["glwb_payments"]) - pays_all[t]) > 1e-4 or abs(float(x["annuity_payments"]) - pays_all[t]) > 1e-4:
                    report.append(f"{line} month {t + 1}: aggregate payments {x['glwb_payments']} != {pays_all[t]}")
                    break
            totals[line] = (pv_all, pv_annz, worst)
    fails = [x for x in report if not x.startswith("  ")]
    for x in report:
        print(x)
    for line, (pv, pva, w) in totals.items():
        if horizon:
            line += "_horizon"
        print(f"{line}: PV of GLWB payments {pv:.2f}, of annuitization benefits {pva:.2f}, worst relative difference {w:.2e}")
    return fails

fails = main(False) + main(True)
print("all agree" if not fails else f"{len(fails)} differences")
sys.exit(1 if fails else 0)
