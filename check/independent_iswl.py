"""Independent check of interest-sensitive whole life (ISWL).

Runs the Go engine on the ISWL test fixtures and recomputes every policy
month by month from the raw tables and the engine's method, with no code shared with the engine:
mortality (2015 Preneed Basic, select and ultimate), lapses, the
accumulation rate (declared every guarantee period, from the scenario, held
at the floor), premiums and the premium load (single premiums included), the
fund's monthly charges (policy fee, % of fund, COI on base SA less the fund:
the increased SA is not charged), the guaranteed fund rolled at the
guaranteed rate with the same charges (COI on its own amount at risk, the
death benefit floored at the guaranteed fund × factor as the fund's is at
the fund), the excess interest converted into increased sum assured at the
purchase rate, at most the fund (or left in the fund), the death
benefit (level or fund plus base SA, floored at the fund × factor, plus the
increased SA), the surrender value (the fund less
a % or per 1,000 surrender charge, scaled while premiums are paid, plus the
increased SA's cash value; with a market value adjustment the fund is
adjusted before the % charge and the paying-period factor, the increased
SA's cash value not), expenses, commissions and the PVs.

Timing (USL02_1 Phase 2): the contract's steps are at the monthiversary,
the start of the month: the premium is credited and the charges taken on
the fund and the guaranteed fund then, and each credited for the whole
month on what is left. The exits (deaths, surrenders) are at tau, the
run's cash_flow_timing, on the fund grown from the monthiversary to tau:
the death benefit and its floor, and the fund's surrender value, read it;
every flow is discounted at tau.

Seven full raw runs:
  base      testdata/liability_assumptions_iswl.yaml as shipped (scenario 1)
  credited  testdata/iswl_credited_to_fund.yaml: excess left in the fund,
            measured monthly, death benefit floor at 105% of the fund
  down      testdata/iswl_per_1000.yaml (surrender charge per 1,000 of base
            SA) on the falling rate scenario (3 of interest_scenarios_3),
            so the accumulation rate falls to the floor and the excess to 0
  mva       testdata/iswl_mva.yaml (10-year guarantee, MVA over it on the
            10-year rate: the accumulation rate declared for the guarantee
            period against the market rate) on the rising rate scenario (2),
            testdata/modelpoints_iswl_mva.csv with in-force credited rates
  mva_credited  testdata/iswl_mva_credited.yaml (the same, excess credited
            to the fund) on the falling rate scenario (3)
  base_horizon  the base with lapse_at_horizon: true: every policy in force
            at the end of the last month lapses then, in lapses, paid its
            fund and its increased SA's cash value at the month-end (gross of
            the surrender charge and the low cash value factor) in
            surrenders (the increased SA's part in pua_surrenders),
            discounted a full month (v^(N/12) in the PV); the account value
            and cash value in force at the end are 0, as is end_inforce
  hold_stub  the same five shipped records, holding their current declared
             accumulation rate for the rest of the projection

Supplemental raw cases on ISWL_LEVEL_F35: a small policy loan checks
balances and netting; an accidental-death rider checks claims, premiums,
total flows and prospective reserves. The earned-rate case uses one
high-coupon raw bond and checks the first 24 declared rates, including two
renewals whose 20% ceiling is forced by a raw coupon-income lower bound.
The loan case does not independently check every account-value cash flow
or its prospective reserve. The earned case does not validate a general
asset portfolio earned-rate path.

Every full shipped-record run compares opening and month-end direct
prospective reserves from raw flows and YAML rules. Output IDs, months and
values must be complete and finite. F-44 retains the as-built treaty scope
pending a decision.

Assumes the fixture basis as written below. Usage, from the repo root:
python3 check/independent_iswl.py ."""
import csv, sys, os, subprocess, datetime as dt, math
import yaml
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import by_issue_age_and_year, one_sex  # noqa: E402
from _lib.tables import decrement_rows
from _lib.tables import decrement_dicts
from _lib.paid import effective_issue  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.payout_raw import prospective, compare, unique_rows, checked_ids, id_mutation_probes, complete_months, mutation_probes, fail_hook
sys.excepthook = fail_hook
from _lib.iswl_raw import outgo as iswl_outgo, basis as raw_basis
from _lib.endowment_raw import load as load_basis
root, MODEL = model_paths()
td = MODEL
SUPPLEMENT = yaml.safe_load(open(f"{root}/testdata/audit2_s6c/supplemental.yaml"))
VAL = dt.date(2026, 1, 31)
START = dt.date(2026, 2, 1)
N = 600

# --- the basis -----------------------------------------------------------------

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

# --- tables ----------------------------------------------------------------------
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

def by_age(p):
    rows = list(csv.reader(open(p)))[1:]
    first = int(rows[0][0])
    rates = [float(r[1]) for r in rows]
    return lambda age: rates[age - first]  # an age outside the table is an error, as in the engine

ISWL_SOURCE = load_basis(f"{td}/liability_assumptions_iswl.yaml")
ISWL_BLOCK = ISWL_SOURCE["interest_sensitive_whole_life"]
MORT = {s: select_ultimate(one_sex(os.path.abspath(os.path.join(td, ISWL_SOURCE["mortality"]["table"])), n)) for s, n in (("M", "male"), ("F", "female"))}
COI = select_ultimate(os.path.join(td, ISWL_BLOCK["coi"]["table"]))
PER_1000_SOURCE = load_basis(f"{td}/iswl_per_1000.yaml")["interest_sensitive_whole_life"]["surrender_charge_per_1000"]["table"]
SC = by_issue_age_and_year(os.path.join(td, PER_1000_SOURCE))
PURCHASE = by_age(os.path.join(td, ISWL_BLOCK["pua_purchase_rate"]["table"]))
CV = by_age(os.path.join(td, ISWL_BLOCK["pua_cash_value_rate"]["table"]))

monthly = lambda a: 1 - (1 - a) ** (1 / 12)
by_year = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1, "single": 12}

def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)

def mva_at(m, dur, tau, J, I):
    """The market value adjustment at τ of policy month dur, as
    check/independent_fda.py: ((1 + I) / (1 + J))^N − 1 within the floor and
    cap, I the accumulation rate declared for the guarantee period in
    progress (the MVA's period), J the market rate, N the years left."""
    per = m["period"]; k = dur // per
    if not (m["renews"] or k == 0):
        return 0.0
    n_left = ((k + 1) * per - dur - tau) / 12  # years left in the period at tau
    return min(m["cap"], max(m["floor"], ((1 + I) / (1 + J)) ** n_left - 1))

def scen_rate(b, t):
    r = b["scen"][0][1]
    for time, x in b["scen"]:
        if time <= t:
            r = x
    return r

# --- one policy ------------------------------------------------------------------
def project(b, mp):
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, START)
    sex, x, plan = mp["sex"], int(mp["issue_age"]), mp["plan_code"]
    L = float(mp["policy_count"]); P = float(mp["modal_premium"]); av = float(mp["account_value"])
    g = float(mp["guaranteed_fund"]) if mp["guaranteed_fund"] else av
    inc = float(mp["increased_face"] or 0)
    face = float(mp["face"]); opt = mp["db_option"] or "A"
    tau = b["tau"]; mode = mp["premium_mode"]; step = STEP[mode]; pay = int(mp["pay_years"])
    pay_months = pay * 12 if mode != "single" else 0
    cscalar = b["coi_scalar"](mp)
    guarantee, stub, spread, floor = b["acc"](plan)
    spec = lambda f, a: f + a if opt == "B" else f
    ig = (1 + b["guaranteed"]) ** (1 / 12) - 1
    g_month = 1 + ig  # the guaranteed fund: a whole month from the monthiversary
    convert = b["increase"] == "paid_up_additions"
    opening_value = av + inc * CV(x + D // 12)

    def premium_at(dur):
        if dur >= pay * 12 or dur % step:
            return 0.0
        return P
    credited = float(mp["credited_rate"]) if mp["credited_rate"] else None

    def declared(t, dur, prev):
        """The accumulation rate in month t: set at the projection start (the record's, held between the
        floor and ceiling, or the stub or a declared rate) and at each guarantee period's start."""
        if t == 0 and credited is not None:
            return min(b["ceiling"](plan), max(floor, credited))
        if t > 0 and b["hold"](plan):
            return prev
        if t == 0 or dur % guarantee == 0:
            r = stub if dur % guarantee and dur != 0 else scen_rate(b, t) + spread
            return min(b["ceiling"](plan), max(floor, r))
        return prev
    v = (1 + b["disc"]) ** (-1 / 12)
    rows, rate = [], 0.0
    # the excess left after the month before (the excess at the valuation date is not month 1's)
    carry = av - g if av - g > 1e-12 * av else 0.0
    for t in range(N):
        dur = D + t; py = dur // 12 + 1; att = x + py - 1
        rate = declared(t, dur, rate)
        i = (1 + rate) ** (1 / 12) - 1
        grow_tau, grow_month = (1 + i) ** tau, 1 + i  # monthiversary to tau (the exits), and a whole month
        q = 1.0 if x + py - 1 > MORT[sex].last_age else min(1.0, max(0.0, MORT[sex](x, py)))  # q is 1 past the table
        w = min(1.0, max(0.0, by_year(b["lapse"], py)))
        qm, wm = monthly(q), monthly(w)
        coi_rate = COI(x, py) * cscalar / 1000 / 12
        prem = premium_at(dur)
        load = prem * by_year(b["load"], py)  # a single premium's too
        # the fund, per policy: COI on the base SA's amount at risk only
        nar = max(max(spec(face, av), b["factor"] * av) - av, 0.0)
        coi = nar * coi_rate
        fee, pct = b["fee"], av * b["pct"] / 12
        pre = av + prem - load  # at the monthiversary
        deduct = pct + fee + coi
        exhausted = deduct >= pre
        if exhausted and deduct > 0:
            cut = max(pre, 0) / deduct
            pct, fee, coi = pct * cut, fee * cut, coi * cut
        avt = 0.0 if exhausted else pre - deduct  # at the monthiversary
        avx = avt * grow_tau  # at tau: what the exits read
        # the guaranteed fund: the same charges, on its own NAR and value, by the fund's formula
        gnar = max(max(spec(face, g), b["factor"] * g) - g, 0.0)
        gt = g + prem - load - max(g, 0) * b["pct"] / 12 - b["fee"] - gnar * coi_rate
        deaths = L * qm; surr = (L - deaths) * wm
        zero = L - deaths - surr if exhausted else 0.0
        stay = L - deaths - surr - zero
        db = max(spec(face, avx), b["factor"] * avx) + inc  # the increased SA pays its face on top
        # F-44 choice: a YRT treaty now cedes this whole sum assured;
        # the base-only treaty reading would remove inc from ceded NAR.
        binds = 1.0 if b["factor"] * avx > spec(face, avx) else 0.0
        end_pre, g_end = avt * grow_month, gt * g_month
        # the excess at each month-end (converted at a conversion point), per
        # policy staying, and the month's part of it
        excess = flow = bought = taken = 0.0
        if stay > 0:
            excess = end_pre - g_end
            if excess <= 1e-12 * end_pre:  # none, or within rounding
                excess = 0.0
            flow, carry = excess - carry, excess
            if convert and excess > 0 and (b["conversion"] == "monthly" or (dur + 1) % 12 == 0):
                taken = min(excess, max(end_pre, 0.0))  # at most the fund (no loans in these fixtures)
                bought = taken / PURCHASE(x + (dur + 1) // 12)
                carry = excess - taken
        end = end_pre - taken
        inc_next = inc + bought
        # the surrender value: the fund's, scaled while paying, plus the increased SA's cash value
        if b["sc_1000"]:
            rates = SC[x]
            base_cv = max(avx - (rates[py - 1] if py <= len(rates) else 0.0) * face / 1000, 0.0)
        else:
            mva = mva_at(b["mva"](plan), dur, tau, scen_rate(b, t), rate) if b["mva"] else 0.0
            base_cv = max(0.0, avx * (1 + mva) * (1 - (b["sc_pct"][py - 1] if py <= len(b["sc_pct"]) else 0.0)))
        before_mva = base_cv if b["sc_1000"] else avx * (1 - (b["sc_pct"][py - 1] if py <= len(b["sc_pct"]) else 0.0))
        if dur < pay_months:
            base_cv *= b["low"](plan)
            before_mva *= b["low"](plan)
        cv_tau = inc * ((1 - tau) * CV(x + dur // 12) + tau * CV(x + (dur + 1) // 12)) if inc else 0.0
        cv_end = inc_next * CV(x + (dur + 1) // 12) if inc_next else 0.0
        # the fund's surrender value at the month-end, of the policies staying: the policy month starting
        # then (its charge, its MVA at the month-end's rates, its low-surrender-value factor)
        fund_e, dur_e = (end if stay > 0 else 0.0), dur + 1
        py_e = dur_e // 12 + 1
        if b["sc_1000"]:
            rates = SC[x]
            base_e = max(fund_e - (rates[py_e - 1] if py_e <= len(rates) else 0.0) * face / 1000, 0.0)
        else:
            mva_e = mva_at(b["mva"](plan), dur_e, 0.0, scen_rate(b, t + 1), declared(t + 1, dur_e, rate)) if b["mva"] else 0.0
            base_e = max(0.0, fund_e * (1 + mva_e) * (1 - (b["sc_pct"][py_e - 1] if py_e <= len(b["sc_pct"]) else 0.0)))
        if dur_e < pay_months:
            base_e *= b["low"](plan)
        cv_start = inc * CV(x + dur // 12) if inc else 0.0
        # expenses and commissions
        infl = (1 + b["infl"]) ** (t / 12)
        prems = L * prem
        maint = L * b["maint"] / 12 * infl + L * av * b["maint_av"] / 12
        acq = (prems * b["acq_fy"] if py == 1 else 0.0) + (L * (b["acq_pp"] * infl + b["acq_1000"] * face / 1000) if dur == 0 else 0.0)
        up = prems * b["upfront"] if py == 1 else 0.0
        tr = prems * by_year(b["trail"], py - 1) + L * av * by_year(b["trail_av"], py - 1) / 12 if py > 1 else 0.0
        rows.append(dict(
            qx_annual=q, wx_annual=w, inforce_bom=L, deaths=deaths, lapses=surr + zero,
            face=face, credited_rate=rate, account_value_bom=L * (av + cv_start), premiums=prems, front_end_loads=L * load,
            coi_charges=L * coi, policy_fees=L * fee, net_amount_at_risk=nar, corridor_binding=binds,
            death_benefit_per_policy=db, death_benefits=deaths * db,
            cash_value_per_policy_eom=base_e + cv_end, cash_value_inforce_eom=stay * (base_e + cv_end),
            surrenders=surr * base_cv + (surr + zero) * cv_tau,
            surrender_charges=surr * (avx - before_mva), mva=surr * (base_cv - before_mva), account_value_eom=stay * (end + cv_end),
            interest_credited=stay * end_pre - L * av - prems + L * load + L * (pct + fee + coi) + (deaths + surr + zero) * avx,
            maintenance_expenses=maint, premium_expenses=prems * b["maint_prem"],
            acquisition_expenses=acq, expenses=maint + prems * b["maint_prem"] + acq,
            commissions_upfront=up, commissions_trail=tr, commissions=up + tr,
            pua_face_bom=L * inc, pua_purchased=stay * bought, dividends_to_pua=stay * taken, pua_death_benefits=deaths * inc,
            pua_cash_value_per_policy_eom=cv_end, pua_surrenders=(surr + zero) * cv_tau,
            fund_eom=stay * end, guaranteed_fund_eom=stay * g_end, excess_interest=stay * flow, excess_interest_cumulative=stay * excess,
            increased_face_cv_change=stay * cv_end - L * cv_start, increased_face_bom=L * inc,
            discount_factor_mid=v ** (t + tau), _stay=stay))
        inc = inc_next  # per policy, kept (as the face) once none is left
        av, g = (end, g_end) if stay > 0 else (0.0, 0.0)  # a contract that has gone has no fund
        L = stay
    d = [r["discount_factor_mid"] for r in rows]
    paid = 0.0
    if b["horizon"]:  # the lapse at the horizon: the policies left take the fund and the increased SA's cash value at the month-end
        last = rows[-1]
        paid = last["account_value_eom"]
        last["lapses"] += last["_stay"]
        last["surrenders"] += paid
        last["pua_surrenders"] += last["_stay"] * last["pua_cash_value_per_policy_eom"]
        last["account_value_eom"] = last["cash_value_inforce_eom"] = last["_stay"] = 0.0
        last["_horizon_payment"] = paid
    pv = lambda k: sum(r[k] * f for r, f in zip(rows, d))
    # the payment at the horizon is at the end of the last month: discounted a full month, not to tau
    summary = dict(pv_premiums=pv("premiums"), pv_death_benefits=pv("death_benefits"), pv_surrenders=pv("surrenders") + paid * (v ** N - d[-1]),
                   pv_expenses=pv("expenses"), pv_commissions=pv("commissions"), end_inforce=rows[-1]["_stay"],
                   account_value_per_policy=opening_value)
    return D, rows, summary

# --- runs ------------------------------------------------------------------------
def run(name, basis, tmp, mps=f"{td}/modelpoints_iswl.csv", layout=f"{td}/inforce/actuarigo_iswl.yaml"):
    b = raw_basis(basis, td)
    d = f"{tmp}/{name}"; os.makedirs(d)
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\nlines_of_business:\n"
        f"  - {{name: iswl, product: iswl, inforce: {mps}, inforce_layout: {layout}, assumptions: {basis}}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                        "-reserves", f"{td}/reserves/reserves.yaml", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{name}: the engine failed:\n{p.stderr}")
    worst, n = {}, 0
    points = list(csv.DictReader(open(mps)))
    checked_ids(points, f"{name} raw records")
    summary = unique_rows(f"{d}/out/iswl/policy_summary.csv", [mp["id"] for mp in points])
    id_mutation_probes(points, f"{d}/out/iswl/policy_summary.csv")
    reserve_checks = 0
    negative_reserves = 0
    for mp in points:
        D, rows, s = project(b, mp)
        # The horizon payment was added to the final raw surrender flow and is
        # re-timed separately to month-end. It is zero on ordinary runs.
        opening, reserves = prospective(rows, b["disc"], b["tau"], iswl_outgo,
                                         rows[-1].get("_horizon_payment", 0.0))
        negative_reserves += int(opening < -1) + sum(x < -1 for x in reserves)
        s["opening_reserve"] = opening
        for row, reserve in zip(rows, reserves):
            row["reserve_eom"] = reserve
        clear_gone(rows)
        got = list(csv.DictReader(open(f"{d}/out/iswl/{mp['id']}_cashflows.csv")))
        complete_months(got, N)
        if int(summary[mp["id"]]["duration_months_at_start"]) != D:
            raise AssertionError(f"{name}/{mp['id']}: duration mismatch")
        if mp is points[0]:
            mutation_probes(got, reserves[0])
        # detail files have 10 decimals, the summary 6
        checks = [(k, r[k], float(g[k]), 1e-9) for r, g in zip(rows, got) for k in r if not k.startswith("_")]
        checks += [(k, s[k], float(summary[mp["id"]][k]), 1e-6) for k in s]
        for k, want, have, tol in checks:
            if not math.isfinite(want) or not math.isfinite(have):
                raise AssertionError(f"{name}/{mp['id']}/{k}: nonfinite value")
            if k in ("opening_reserve", "reserve_eom"):
                compare(want, have, f"{name}/{mp['id']}/{k}", tol)
            diff = abs(want - have) / max(1.0, abs(want))
            if diff > worst.get(k, (0,))[0]:
                worst[k] = (diff, mp["id"], want, have, tol)
            n += 1
            reserve_checks += k in ("opening_reserve", "reserve_eom")
    bad = {k: w for k, w in worst.items() if w[0] > w[4]}
    print(f"{name}: {len(points)} records, {n} values compared ({reserve_checks} reserves, {negative_reserves} negative), worst relative difference {max(w[0] for w in worst.values()):.2e}")
    for k, (diff, pid, want, have, _) in sorted(bad.items()):
        print(f"  DIFF {k}: {pid} want {want!r} got {have!r} ({diff:.2e})")
    return not bad

tmp = mkdtemp()
ok = run("base", f"{td}/liability_assumptions_iswl.yaml", tmp)
ok &= run("credited", f"{td}/iswl_credited_to_fund.yaml", tmp)
down = f"{tmp}/down.yaml"
open(down, "w").write(f"extends: {td}/iswl_per_1000.yaml\ninterest_sensitive_whole_life:\n  scenario: 3\n")
ok &= run("down", down, tmp)
mva_mps = dict(mps=f"{td}/modelpoints_iswl_mva.csv", layout=f"{td}/inforce/actuarigo_iswl_mva.yaml")
for name, f, scenario in (("mva", "iswl_mva.yaml", 2), ("mva_credited", "iswl_mva_credited.yaml", 3)):
    path = f"{tmp}/{name}.yaml"
    open(path, "w").write(f"extends: {td}/{f}\ninterest_sensitive_whole_life:\n  scenario: {scenario}\n")
    ok &= run(name, path, tmp, **mva_mps)
horizon = f"{tmp}/horizon.yaml"
open(horizon, "w").write(f"extends: {td}/liability_assumptions_iswl.yaml\nlapse_at_horizon: true\n")
ok &= run("base_horizon", horizon, tmp)
held_source = load_basis(f"{td}/liability_assumptions_iswl.yaml")["interest_sensitive_whole_life"]["accumulation_rate"]
for setting in held_source:
    setting["value"]["hold_stub"] = True
hold_path = f"{tmp}/hold_stub.yaml"
open(hold_path, "w").write(yaml.safe_dump({"extends": f"{td}/liability_assumptions_iswl.yaml",
                                            "interest_sensitive_whole_life": {"accumulation_rate": held_source}}))
ok &= run("hold_stub", hold_path, tmp)

def run_loan_probe():
    """One shipped ISWL record with a small explicit loan, no new borrowing."""
    d = f"{tmp}/loan"; os.makedirs(d)
    mp = next(p for p in csv.DictReader(open(f"{td}/modelpoints_iswl.csv")) if p["id"] == SUPPLEMENT["record_id"])
    loan = float(SUPPLEMENT["loan_balance"])
    rate = float(SUPPLEMENT["loan_rate"])
    fields = list(mp) + ["loan_balance", "loan_rate"]
    mp.update(loan_balance=str(loan), loan_rate=str(rate))
    with open(f"{d}/points.csv", "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=fields); w.writeheader(); w.writerow(mp)
    layout = open(f"{td}/inforce/actuarigo_iswl.yaml").read() + "  loan_balance: {column: loan_balance}\n  loan_rate: {column: loan_rate}\n"
    open(f"{d}/layout.yaml", "w").write(layout)
    open(f"{d}/basis.yaml", "w").write(f"extends: {td}/liability_assumptions_iswl.yaml\npolicy_loans:\n  charged_rate: {rate}\n  credited_rate_on_collateral: {SUPPLEMENT['loan_collateral_rate']}\n")
    open(f"{d}/projection.yaml", "w").write(f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\nlines_of_business:\n  - {{name: iswl, product: iswl, inforce: {d}/points.csv, inforce_layout: {d}/layout.yaml, assumptions: {d}/basis.yaml}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                       "-reserves", f"{td}/reserves/reserves.yaml", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise AssertionError(f"ISWL loan probe engine failed: {p.stderr}")
    actual = list(csv.DictReader(open(f"{d}/out/iswl/{mp['id']}_cashflows.csv")))
    complete_months(actual, N)
    _, raw, _ = project(raw_basis(f"{td}/liability_assumptions_iswl.yaml", td), mp)
    n = 0; worst = 0.0
    for t, (r, g) in enumerate(zip(raw, actual)):
        lives, deaths, lapses = r["inforce_bom"], r["deaths"], r["lapses"]
        # ISWL's contract step is the monthiversary; the loan is settled
        # there, while benefits are reported at the run's cash-flow time.
        at_tau = loan
        end = loan * (1 + rate) ** (1 / 12)
        stay = lives - deaths - lapses
        values = dict(inforce_bom=lives, deaths=deaths, lapses=lapses, loan_balance_bom=lives * loan,
                      new_loans=0.0, loan_netting=(deaths + lapses) * at_tau,
                      loan_balance_eom=stay * end)
        for key, want in values.items():
            worst = max(worst, compare(want, g[key], f"ISWL loan/{t + 1}/{key}", 1e-8))
            n += 1
        loan = end if stay > 0 else 0.0
    print(f"loan probe: 1 shipped record, {n} raw loan/decrement comparisons, worst relative difference {worst:.2e}")
    return True

ok &= run_loan_probe()

def run_rider_probe():
    """ADB attachment on a shipped in-force ISWL record, raw rider rates."""
    d = f"{tmp}/rider"; os.makedirs(d)
    mp = next(p for p in csv.DictReader(open(f"{td}/modelpoints_iswl.csv")) if p["id"] == SUPPLEMENT["record_id"])
    amount = float(SUPPLEMENT["adb_amount"])
    fields = list(mp) + ["riders"]
    mp["riders"] = f"ADB={amount:g}"
    with open(f"{d}/points.csv", "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=fields); w.writeheader(); w.writerow(mp)
    open(f"{d}/layout.yaml", "w").write(open(f"{td}/inforce/actuarigo_iswl.yaml").read() + "  riders: {column: riders, separator: \"|\"}\n")
    open(f"{d}/basis.yaml", "w").write(yaml.safe_dump({"extends": f"{td}/liability_assumptions_iswl.yaml",
        "riders": [{"name": "ADB", "kind": "accidental_death", "claim_rate": {"table": f"{td}/riders/adb_q.csv"},
                    "premium_per_1000": {"table": f"{td}/riders/adb_prem_per_1000.csv"},
                    "commission_pct_of_premium": 0.05, "to_age": 70}]}))
    open(f"{d}/projection.yaml", "w").write(f"valuation_date: {VAL}\nhorizon_years: {N // 12}\ntime_step: monthly\nlines_of_business:\n  - {{name: iswl, product: iswl, inforce: {d}/points.csv, inforce_layout: {d}/layout.yaml, assumptions: {d}/basis.yaml}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-nonforfeiture", "none",
                       "-reserves", f"{td}/reserves/reserves.yaml", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise AssertionError(f"ISWL rider probe engine failed: {p.stderr}")
    actual = list(csv.DictReader(open(f"{d}/out/iswl/{mp['id']}_cashflows.csv")))
    complete_months(actual, N)
    _, raw, _ = project(raw_basis(f"{td}/liability_assumptions_iswl.yaml", td), mp)
    tables = {}
    for label in ("adb_q.csv", "adb_prem_per_1000.csv"):
        tables[label] = {int(r["age"]): float(r["ultimate"]) for r in decrement_dicts(f"{td}/riders/{label}")}
    n = 0; worst = 0.0
    for t, (r, g) in enumerate(zip(raw, actual)):
        age = int(mp["issue_age"]) + (months_between(effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL), START) + t) // 12
        active = age < 70
        lives = r["inforce_bom"] if active else 0.0
        due = r["premiums"] > 0
        q = tables["adb_q.csv"][min(max(age, min(tables["adb_q.csv"])), max(tables["adb_q.csv"]))]
        rate_p = tables["adb_prem_per_1000.csv"][min(max(age, min(tables["adb_prem_per_1000.csv"])), max(tables["adb_prem_per_1000.csv"]))]
        prem = lives * rate_p / 1000 * amount / 12 if due else 0.0
        claim = lives * monthly(q) * amount
        r["premiums"] += prem; r["death_benefits"] += claim
        r["commissions"] += prem * 0.05; r["expenses"] += prem * 0.02
        for key, want in {"ADB_premiums": prem, "ADB_claims": claim, "ADB_inforce_bom": lives,
                          "premiums": r["premiums"], "death_benefits": r["death_benefits"],
                          "commissions": r["commissions"]}.items():
            worst = max(worst, compare(want, g[key], f"ISWL ADB/{t + 1}/{key}", 1e-8)); n += 1
    opening, reserves = prospective(raw, raw_basis(f"{td}/liability_assumptions_iswl.yaml", td)["disc"], 0.5, iswl_outgo)
    summary = unique_rows(f"{d}/out/iswl/policy_summary.csv", [mp["id"]])[mp["id"]]
    worst = max(worst, compare(opening, summary["opening_reserve"], "ISWL ADB/opening reserve", 1e-6)); n += 1
    for t, (reserve, g) in enumerate(zip(reserves, actual)):
        worst = max(worst, compare(reserve, g["reserve_eom"], f"ISWL ADB/{t + 1}/reserve", 1e-8)); n += 1
    print(f"rider probe: 1 shipped record, {n} raw ADB/flow/reserve comparisons, worst relative difference {worst:.2e}")
    return True

ok &= run_rider_probe()

def run_earned_probe():
    """Earned renewal against one raw high-coupon bond, away from the floor."""
    d = f"{tmp}/earned"; os.makedirs(d)
    mp = next(p for p in csv.DictReader(open(f"{td}/modelpoints_iswl.csv")) if p["id"] == SUPPLEMENT["record_id"])
    with open(f"{d}/points.csv", "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(mp)); w.writeheader(); w.writerow(mp)
    open(f"{d}/basis.yaml", "w").write(yaml.safe_dump({"extends": f"{td}/liability_assumptions_iswl.yaml",
        "interest_sensitive_whole_life": {"interest_scenarios": None, "scenario": None,
          "accumulation_rate": {"guarantee_months": 12,
          "stub": {"rate": 0.025}, "issue": {"tenor": "10y", "scalar": 1.0, "spread": -0.02},
          "renewal": {"earned_rate": "portfolio", "spread": -0.01}, "floor": 0.015, "ceiling": SUPPLEMENT["earned_ceiling"]}}}))
    # A monthly coupon of 2.5% of book keeps the pool's annual earned rate
    # above 21% at both renewal months (5 and 17), even allowing 17 months
    # of coupons to accumulate as uninvested cash; the 20% ceiling binds.
    par = int(SUPPLEMENT["earned_bond_par"])
    coupon_rate = float(SUPPLEMENT["earned_bond_coupon"])
    with open(f"{d}/holdings.csv", "w") as f:
        f.write("asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n")
        f.write(f"B1,fixed,{par},{par},{par},{coupon_rate},12,2040-01-31,,,AA,0\n")
    open(f"{d}/bonds.yaml", "w").write("format_version: 3\ninvestment_expense: 0\ndefaults: {rate: 0}\n")
    open(f"{d}/hold.yaml", "w").write("format_version: 3\nkind: none\ncash: {rate: 0.03, borrowing_rate: 0.04}\n")
    open(f"{d}/financials.yaml", "w").write("format_version: 3\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: none}\ninitial_surplus: 25000\n")
    earned_fixture = f"{td}/earned_portfolio"
    projection = {"format_version": 2, "valuation_date": str(VAL), "horizon_years": 2, "time_step": "monthly",
        "cash_flow_timing": 0.5,
        "scenarios": {"interest": f"{earned_fixture}/assets/interest_scenarios.yaml", "run": 1},
        "lines_of_business": [{"name": "iswl", "product": "iswl", "inforce": f"{d}/points.csv",
                               "inforce_layout": f"{td}/inforce/actuarigo_iswl.yaml", "assumptions": f"{d}/basis.yaml"}],
        "asset_portfolios": [{"name": "starter", "assumptions": f"{earned_fixture}/assets/portfolio_assumptions.yaml",
                              "classes": [{"name": "starter", "file": f"{d}/holdings.csv",
                                           "layout": f"{earned_fixture}/formats/assets/starter_bonds.yaml",
                                           "assumptions": f"{d}/bonds.yaml"}]}],
        "asset_strategies": [{"name": "hold", "file": f"{d}/hold.yaml"}]}
    open(f"{d}/projection.yaml", "w").write(yaml.safe_dump(projection, sort_keys=False))
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml",
        "-financials", f"{d}/financials.yaml", "-reserves", "none", "-nonforfeiture", "none", "-strategy", "hold",
        "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        raise AssertionError(f"ISWL earned probe engine failed: {p.stderr}")
    actual = list(csv.DictReader(open(f"{d}/out/iswl/{mp['id']}_cashflows.csv")))
    complete_months(actual, 24)
    coupon = par * coupon_rate / 12
    worst = 0.0
    for t, row in enumerate(actual):
        if t in (5, 17):
            monthly_lower = coupon / (par + (t + 1) * coupon + 25_000)
            annual_lower = (1 + monthly_lower) ** 12 - 1
            if annual_lower - 0.01 <= 0.20:
                raise AssertionError("raw earned coupon bound no longer reaches the ceiling")
        want = float(mp["credited_rate"]) if t < 5 else SUPPLEMENT["earned_ceiling"]
        worst = max(worst, compare(want, row["credited_rate"], f"ISWL earned/{t + 1}/credited_rate", 1e-8))
    print(f"earned probe: 1 shipped record, 24 raw bounded-rate comparisons, worst relative difference {worst:.2e}")
    return True

ok &= run_earned_probe()
print("all agree" if ok else "FAIL differences found")
sys.exit(0 if ok else 1)
