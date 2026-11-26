"""Independent check of endowments (maturity and survival benefits).

Runs the Go engine on the endowment test fixtures (testdata/
modelpoints_endowment.csv) under three bases, then recomputes every cell
month by month from the raw mortality tables and the bases as this script
writes them, with no code shared with the engine: the decrements (2015
Preneed Basic select and ultimate, scalar 0.15 to issue age 39 and 0.20
after, 1% generational improvement from 2015, the lapse rates by plan with
the money-back plans' skewed shock years), premiums, the cash value (a
share of the face by policy year, interpolated between year-ends, 0 from
the end of the term), the death benefit, survival benefits at the ends of
policy years 5, 10 and 15 (money-back plans: 20% each, those before the
valuation date taken as paid), the maturity benefit (40% for money-back,
100% otherwise) to the policies in force at the end of the term (no lapses
in its last month), and the
PVs of death benefits and surrenders (maturities included) at 5%.

  base     liability_assumptions_endowment.yaml, cash_flow_timing 0.5
  timing_start/end  the same shipped records at cash_flow_timing 0 and 1
  reduced  endowment_reduced.yaml: the death benefit falls by the survival
           benefits paid, cash_flow_timing 0.25
  pure     endowment_pure.yaml: no death benefit, no cash values,
           cash_flow_timing 0.75
  horizon  the base basis with lapse_at_horizon: true, over 10 years: in
           the last month the policies in force at its end (after its
           survival benefits and maturities) lapse, paid the cash value at
           the month-end, discounted a full month; none is in force at the end
  loans    modelpoints_endowment_loans.csv, all eight records, with gross
           benefits and raw accrued loan balances, netting and write-off

Then the participating endowments (endowment_par.yaml): at maturity the
policies maturing are paid the base maturity benefit, their paid-up
additions face, their dividend accumulations at tau and the terminal
dividend (terminal_dividend_on_maturity), the dividend declared at
maturity is paid in cash whatever the option (none of it buys additions
or goes into the accumulations), and nothing is left. The dividend layer, including paid-up additions, accumulations, credits,
terminal dividends and prospective reserves, is independently projected
from shipped records, scale tables and YAML assumptions.

Last, the same with premium_credit_on_exit: next_anniversary (par_held): a
credit held to the next anniversary falls after cover ends for the policies
maturing, so it is paid at maturity (every credit is paid in cash at
maturity, whatever premium_credit_on_exit). The credits of exits are then paid at
the anniversary after them rather than at the exit, with no interest, so the
cash dividends paid to the end of each anniversary month, the maturity
month included, are the refund run's; and no flow follows maturity in
either run.

Every nonparticipating, loan and participating case compares opening and
every month-end reserve by direct future sums of raw cash flows. The scripts
reject nonfinite values and missing or duplicated actual rows. The basis
and its plan rules are read from shipped YAML; F-48 retains the as-built
survival-payment cash value pending a decision.

Usage, from the repo root: python3 check/independent_endowment.py ."""
import csv, sys, os, subprocess, datetime as dt, math
from _lib.scratch import mkdtemp  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.tables import one_sex  # noqa: E402
from _lib.paid import effective_issue  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
from _lib.payout_raw import prospective, compare, unique_rows, checked_ids, id_mutation_probes, complete_months, mutation_probes, fail_hook
sys.excepthook = fail_hook
from _lib.endowment_raw import outgo as endowment_outgo, load as load_basis, rule, par_rows
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
N = 600
I = 0.05
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1, "single": 0}
by_year = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0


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

def select_ultimate(p):
    rows = list(csv.reader(open(p)))[1:]
    return ({int(r[0]): [float(v) for v in r[1:11]] for r in rows}, {int(r[0]) + 10: float(r[11]) for r in rows})
MORTALITY_SOURCE = load_basis(f"{td}/liability_assumptions_endowment.yaml")["mortality"]["table"]
MORTALITY_PATH = os.path.abspath(os.path.join(td, MORTALITY_SOURCE))
MORT = {"M": select_ultimate(one_sex(MORTALITY_PATH, "male")),
        "F": select_ultimate(one_sex(MORTALITY_PATH, "female"))}

# --- the endowment basis, as the fixture writes it ----------------------------------
def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    return dt.date(d.year + y, m + 1, d.day)

def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)

def monthly_lapses(w, s):
    """The rate in a policy year's first month and in the others: s × w,
    then the rest of the year's w spread evenly; no skew is constant force."""
    if s <= 0:
        r = 1 - (1 - w) ** (1 / 12)
        return r, r
    first = s * w
    return first, (1 - ((1 - w) / (1 - first)) ** (1 / 11) if first < 1 else 0.0)

# --- one cell ----------------------------------------------------------------------
def project(mp, basis, tau, reduced, pure, n=N, horizon=False):
    I = basis["discount_rate"]
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, VAL + dt.timedelta(days=1))
    x, plan, face, sex = int(mp["issue_age"]), mp["plan_code"], float(mp["face"]), mp["sex"]
    cover = int(mp["coverage_years"]) * 12 if mp["coverage_years"] else (int(mp["coverage_to_age"]) - x) * 12
    pay, step, modal = int(mp["pay_years"]), STEP[mp["premium_mode"]], float(mp["modal_premium"])
    sel, ult = MORT[sex]
    scalar = rule(basis["mortality"]["scalar"], mp)
    pcts = rule(basis.get("cash_values"), mp)["pct_of_face"]["by_policy_year"] if basis.get("cash_values") else []
    loan_terms = basis.get("policy_loans")
    loan = float(mp.get("loan_balance") or 0.0)
    loan_rate = float(mp.get("loan_rate") or loan_terms["charged_rate"]) if loan_terms else 0.0
    lapses_by_year = rule(basis["lapse"]["rates_by_policy_year"], mp)
    skew_by_year = rule(basis["lapse"]["skew_by_policy_year"], mp)
    maturity_share = rule(basis["endowment"]["maturity_pct_of_face"], mp)
    survival_schedule = [(v["policy_year"], v["pct_of_face"]) for v in rule(basis["endowment"]["survival_benefits"], mp)]
    exp, comm = basis["expenses"], basis["commissions"]
    def cv(m):  # per policy at policy month m (0 = issue), 0 from the end of the term
        # F-48 choice: as built, the anniversary month's closing value
        # remains the schedule value before its survival benefit is paid.
        if pure or m >= cover:
            return 0.0
        y = m // 12
        lo = by_year(pcts, y) if y else 0.0
        return face * (lo + (m / 12 - y) * (by_year(pcts, y + 1) - lo))
    share = 1.0  # of the face the death benefit is on
    for y, p in survival_schedule:
        if 12 * y <= D and reduced:
            share -= p
    L = float(mp["policy_count"])
    out = []
    for t in range(n):
        dur = D + t; py = dur // 12 + 1; age = x + py - 1
        year = add_months(VAL + dt.timedelta(days=1), t).year
        imp = basis["mortality"]["improvement"]
        q = 1.0 if age > max(ult) else (sel[x][py - 1] if py <= 10 else ult[age]) * scalar * (1 - imp["rate"]) ** (year - imp["base_year"])
        qm = 1 - (1 - min(1.0, q)) ** (1 / 12)
        first, rest = monthly_lapses(by_year(lapses_by_year, py), by_year(skew_by_year, py))
        wm = first if dur % 12 == 0 else rest
        if dur + 1 == cover:  # no lapses in the maturity month: they mature
            wm = 0.0
        loan_tau = loan * (1 + loan_rate) ** (tau / 12) if loan_terms else 0.0
        surrender_cv = (1 - tau) * cv(dur) + tau * cv(dur + 1)
        overloan = bool(loan_terms and loan_tau > 0 and loan_tau >= surrender_cv and dur + 1 != cover)
        if overloan:
            wm = 1.0
        deaths = L * qm
        lapses = (L - deaths) * wm
        due = step > 0 and dur < pay * 12 and dur % step == 0
        db = 0.0 if pure else face * max(0.0, share)
        premium = L * modal if due else 0.0
        maintenance = L * rule(exp["per_policy_annual"], mp) / 12 * (1 + exp["inflation"]) ** (t / 12)
        premium_expense = premium * rule(exp["pct_of_premium"], mp)
        acquisition = premium * rule(exp["acquisition"]["pct_of_first_year_premium"], mp) if py == 1 else 0.0
        if dur == 0:
            acquisition += L * (rule(exp["acquisition"]["per_policy"], mp) + rule(exp["acquisition"]["per_1000_face"], mp) * face / 1000)
        commission = premium * (rule(comm["upfront_pct_of_premium"], mp) if py == 1 else by_year(rule(comm["trail_pct_of_premium_by_policy_year"], mp), py - 1))
        row = dict(inforce_bom=L, deaths=deaths, lapses=lapses, premiums=premium,
                   death_benefit_per_policy=db, death_benefits=deaths * db, cash_value_per_policy_eom=cv(dur + 1))
        row.update(maintenance_expenses=maintenance, premium_expenses=premium_expense, acquisition_expenses=acquisition,
                   expenses=maintenance + premium_expense + acquisition, commissions=commission)
        L -= deaths + lapses
        sb = sum(L * p * face for y, p in survival_schedule if dur + 1 == 12 * y)
        if sb and reduced:
            share -= next(p for y, p in survival_schedule if dur + 1 == 12 * y)
        matured = L if dur + 1 == cover else 0.0
        maturity = matured * maturity_share * face
        L -= matured
        row.update(survival_benefits=sb, matured_policies=matured, maturities=sb + maturity, maturity_count=matured, expiries=0.0,
                   surrenders=lapses * surrender_cv + sb + maturity, cash_value_inforce_eom=L * cv(dur + 1))
        if loan_terms:
            stay = L
            loan_end = loan_tau * (1 + loan_rate) ** ((1 - tau) / 12)
            netting = deaths * min(loan_tau, db) + lapses * min(loan_tau, surrender_cv) + matured * min(loan_tau, maturity_share * face)
            writeoff = (deaths + lapses + matured) * loan_tau - netting
            interest = row["inforce_bom"] * (loan_tau - loan) + stay * (loan_end - loan_tau)
            repayment = min(loan_end, sb / stay) if sb and stay else 0.0
            netting += stay * repayment
            loan_end -= repayment
            row.update(loan_balance_bom=row["inforce_bom"] * loan, new_loans=0.0,
                       loan_interest_accrued=interest, loan_netting=netting, loan_write_off=writeoff,
                       overloan_lapses=lapses if overloan else 0.0, loan_balance_eom=stay * loan_end)
            loan = loan_end if stay else 0.0
        row["_disc"] = (1 + I) ** (-(t + tau) / 12)
        if horizon and t + 1 == n and L > 0:
            # The lapse at the horizon: the policies in force at the end of the last month lapse
            # then, paid the cash value at the month-end (after that month's survival benefits),
            # discounted a full month.
            pay = L * cv(dur + 1)
            row["lapses"] += L
            row["surrenders"] += pay
            row["cash_value_inforce_eom"] = 0.0
            row["_hpay"] = pay * ((1 + I) ** (-(t + 1) / 12) - row["_disc"])
            row["_horizon_payment"] = pay
            L = 0.0
        out.append(row)
    pv = lambda k: sum(r[k] * r["_disc"] for r in out)
    return D, out, dict(pv_death_benefits=pv("death_benefits"), pv_surrenders=pv("surrenders") + sum(r.get("_hpay", 0.0) for r in out),
                        pv_premiums=pv("premiums"), pv_expenses=pv("expenses"), pv_commissions=pv("commissions"), end_inforce=L)

# --- runs ------------------------------------------------------------------------
def run_engine(d, basis, inforce, layout, tau, n=N):
    os.makedirs(d)
    open(f"{d}/projection.yaml", "w").write(
        f"valuation_date: {VAL}\nhorizon_years: {n // 12}\ntime_step: monthly\ncash_flow_timing: {tau}\nlines_of_business:\n"
        f"  - {{name: e, product: endowment, inforce: {td}/{inforce}, inforce_layout: {td}/inforce/{layout}, assumptions: {os.path.join(td, basis)}}}\n")
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", "none", "-reserves", f"{td}/reserves/reserves.yaml",
                        "-nonforfeiture", "none", "-seriatim", "-detail", "all", "-out", f"{d}/out"]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{d}: the engine failed:\n{p.stderr}")
    return f"{d}/out/e"

def run(name, basis, tau, reduced, pure, tmp, months=N, horizon=False,
        inforce="modelpoints_endowment.csv", layout="actuarigo_standard.yaml"):
    raw_basis = load_basis(os.path.join(td, basis))
    if reduced != (raw_basis["endowment"]["face_after_survival_benefit"] == "reduced") or pure != (raw_basis["endowment"]["death_benefit"] == "none"):
        raise AssertionError(f"{name}: raw endowment choice disagrees with fixture YAML")
    out = run_engine(f"{tmp}/{name}", basis, inforce, layout, tau, months)
    points = list(csv.DictReader(open(f"{td}/{inforce}")))
    checked_ids(points, f"{name} raw endowment records")
    summary = unique_rows(f"{out}/policy_summary.csv", [mp["id"] for mp in points])
    id_mutation_probes(points, f"{out}/policy_summary.csv")
    worst, n = {}, 0
    reserve_checks = 0
    negative_reserves = 0
    for mp in points:
        got = list(csv.DictReader(open(f"{out}/{mp['id']}_cashflows.csv")))
        D, rows, s = project(mp, raw_basis, tau, reduced, pure, months, horizon)
        opening, reserves = prospective(rows, raw_basis["discount_rate"], tau, endowment_outgo,
                                         rows[-1].get("_horizon_payment", 0.0))
        negative_reserves += int(opening < -1) + sum(x < -1 for x in reserves)
        s["opening_reserve"] = opening
        for row, reserve in zip(rows, reserves):
            row["reserve_eom"] = reserve
        clear_gone(rows)
        complete_months(got, months)
        if int(summary[mp["id"]]["duration_months_at_start"]) != D:
            raise AssertionError(f"{name}/{mp['id']}: duration mismatch")
        if mp is points[0]:
            mutation_probes(got, reserves[0])
        # Direct sums and Go backward accumulation can differ by a few
        # billionths near zero; keep 1e-9 relative and add a 1e-8 absolute
        # floor only for the prospective reserve cell.
        checks = [(k, r[k], float(g[k]), 1e-9) for r, g in zip(rows, got) for k in r if not k.startswith("_")]
        checks += [(k, s[k], float(summary[mp["id"]][k]), 1e-6) for k in s]
        for k, want, have, tol in checks:
            if not math.isfinite(want) or not math.isfinite(have):
                raise AssertionError(f"{name}/{mp['id']}/{k}: nonfinite value")
            if k in ("opening_reserve", "reserve_eom"):
                compare(want, have, f"{name}/{mp['id']}/{k}", tol,
                        absolute_floor=1e-8 if k == "reserve_eom" else 0.0)
            diff = abs(want - have) / max(1.0, abs(want))
            if diff > worst.get(k, (0,))[0]:
                worst[k] = (diff, mp["id"], want, have, tol)
            n += 1
            reserve_checks += k in ("opening_reserve", "reserve_eom")
    # reserve_eom was already checked against the absolute floor above.
    bad = {k: w for k, w in worst.items() if k != "reserve_eom" and w[0] > w[4]}
    if name == "base" and negative_reserves == 0:
        raise AssertionError("shipped negative prospective endowment reserves disappeared")
    print(f"{name}: {len(points)} records, {n} values compared ({reserve_checks} reserves, {negative_reserves} negative), worst relative difference {max(w[0] for w in worst.values()):.2e}")
    for k, (diff, pid, want, have, _) in sorted(bad.items()):
        print(f"  DIFF {k}: {pid} want {want!r} got {have!r} ({diff:.2e})")
    return not bad

def run_par(tmp):
    """Run the shipped participating records; all expectations are rebuilt below."""
    out = run_engine(f"{tmp}/par", "endowment_par.yaml", "modelpoints_endowment_par.csv", "actuarigo_par.yaml", 0.5)
    run_par.out = out
    return True

def run_par_raw(out, basis_path=None, name="par"):
    basis = load_basis(basis_path or f"{td}/endowment_par.yaml")
    points = list(csv.DictReader(open(f"{td}/modelpoints_endowment_par.csv")))
    checked_ids(points, f"{name} raw participating records")
    summaries = unique_rows(f"{out}/policy_summary.csv", [mp["id"] for mp in points])
    id_mutation_probes(points, f"{out}/policy_summary.csv")
    worst = 0.0
    total = 0
    for mp in points:
        duration, nonpar, _ = project(mp, basis, 0.5, False, False)
        raw = par_rows(mp, basis, nonpar, td, duration, 0.5)
        opening, reserves = prospective(raw, basis["discount_rate"], 0.5, endowment_outgo)
        actual = list(csv.DictReader(open(f"{out}/{mp['id']}_cashflows.csv")))
        complete_months(actual, N)
        if mp is points[0]:
            mutation_probes(actual, reserves[0])
        for t, (want, got) in enumerate(zip(raw, actual)):
            for key in ("premiums", "death_benefits", "surrenders", "expenses", "commissions", "dividends",
                        "dividends_cash", "dividends_to_pua", "dividends_to_accumulation", "premium_reductions",
                        "pua_face_bom", "pua_purchased", "pua_death_benefits", "pua_surrenders",
                        "accumulations_eom", "accumulation_payouts", "terminal_dividends",
                        "cash_value_inforce_eom", "maturities", "reserve_eom"):
                value = reserves[t] if key == "reserve_eom" else want[key]
                diff = compare(value, got[key], f"{name}/{mp['id']}/{t + 1}/{key}", 1e-9,
                               absolute_floor=1e-8 if key == "reserve_eom" else 0.0)
                worst = max(worst, diff)
                total += 1
        compare(opening, summaries[mp["id"]]["opening_reserve"], f"{name}/{mp['id']}/opening_reserve", 1e-6)
        total += 1
    print(f"{name} raw: {len(points)} records, {total} values, worst relative difference {worst:.2e}")
    return True

def run_par_held(tmp):
    """The shipped par records with credits held to the next anniversary."""
    os.makedirs(f"{tmp}/held_basis")
    src = open(f"{td}/endowment_par.yaml").read().replace("extends: liability_assumptions_endowment.yaml",
                                                          f"extends: {td}/liability_assumptions_endowment.yaml")
    src = src.replace("table: par/", f"table: {td}/par/") + "  premium_credit_on_exit: next_anniversary\n"
    path = f"{tmp}/held_basis/basis.yaml"
    open(path, "w").write(src)
    out = run_engine(f"{tmp}/par_held", path, "modelpoints_endowment_par.csv", "actuarigo_par.yaml", 0.5)
    return run_par_raw(out, path, "par_held")

tmp = mkdtemp()
ok = run("base", "liability_assumptions_endowment.yaml", 0.5, False, False, tmp)
ok &= run("timing_start", "liability_assumptions_endowment.yaml", 0.0, False, False, tmp)
ok &= run("timing_end", "liability_assumptions_endowment.yaml", 1.0, False, False, tmp)
ok &= run("reduced", "endowment_reduced.yaml", 0.25, True, False, tmp)
ok &= run("pure", "endowment_pure.yaml", 0.75, False, True, tmp)
# horizon: the base basis with lapse_at_horizon over 10 years, so that the policies are in force then.
os.makedirs(f"{tmp}/horizon_basis")
open(f"{tmp}/horizon_basis/basis.yaml", "w").write(f"extends: {td}/liability_assumptions_endowment.yaml\nlapse_at_horizon: true\n")
ok &= run("horizon", f"{tmp}/horizon_basis/basis.yaml", 0.5, False, False, tmp, months=120, horizon=True)
ok &= run("loans", "endowment_loans.yaml", 0.5, False, False, tmp,
          inforce="modelpoints_endowment_loans.csv", layout="actuarigo_endowment_loans.yaml")
ok &= run_par(tmp)
ok &= run_par_raw(run_par.out)
ok &= run_par_held(tmp)
print("all agree" if ok else "FAIL differences found")
sys.exit(0 if ok else 1)
