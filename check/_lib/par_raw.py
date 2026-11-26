"""Independent participating whole-life dividend layer from raw tables.

configure(root, model) before base_basis/project. S7 supplies independently
projected base whole-life flows, including a raw premium_due indicator and
monthly discount factor. The legacy independent_par.py still supplies its
non-par engine twin as complementary dividend-layer evidence.
"""
import csv
import datetime as dt
from .tables import by_issue_age_and_year, one_sex
from .paid import effective_issue
VAL = dt.date(2026,1,31)
N = 600
STEP = {"annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1, "single": 0}
by_year = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0

def configure(repo_root, model):
    global SCALE, PUA_SCALE, PUA_SCALE_BY_AGE, PURCHASE, CASH_VALUE, RESERVE, NET_PREMIUM, MORT
    SCALE = by_issue_age(f"{model}/par/div_scale_wl.csv")
    PUA_SCALE = by_issue_age(f"{model}/par/div_scale_pua.csv")
    PUA_SCALE_BY_AGE = by_attained_age(f"{model}/par/div_scale_pua_attained.csv")
    PURCHASE = by_attained_age(f"{model}/par/pua_purchase_rate.csv")
    CASH_VALUE = by_attained_age(f"{model}/par/pua_cash_value_rate.csv")
    RESERVE = by_issue_age(f"{model}/par/div_reserve_wl.csv")
    NET_PREMIUM = by_attained_age(f"{model}/par/div_np_wl.csv")
    MORT = {"M": select_ultimate(one_sex(f"{repo_root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "male")),
            "F": select_ultimate(one_sex(f"{repo_root}/tables/USA_Mortality/2015_preneed_basic_alb.csv", "female"))}

# --- the raw tables ----------------------------------------------------------------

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

def by_issue_age(p):
    return by_issue_age_and_year(p)
def by_attained_age(p):
    return {int(r[0]): float(r[1]) for r in list(csv.reader(open(p)))[1:]}
SCALE = None
PUA_SCALE = None
PUA_SCALE_BY_AGE = None
PURCHASE = None
CASH_VALUE = None
RESERVE = None
NET_PREMIUM = None  # issue_age,rate: the same layout

def select_ultimate(p):
    rows = list(csv.reader(open(p)))[1:]
    return ({int(r[0]): [float(v) for v in r[1:11]] for r in rows}, {int(r[0]) + 10: float(r[11]) for r in rows})
MORT = None
MORT_SCALAR = {"M": 0.35, "F": 0.32}
LAPSE = [0.08, 0.06, 0.05, 0.04, 0.035, 0.03, 0.025, 0.02]

def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    return dt.date(d.year + y, m + 1, d.day)

# --- the basis, as the fixture writes it ------------------------------------------
def base_basis():
    return dict(tau=0.5, scalar=lambda plan: 0.0 if plan == "PAR0" else 1.0, first=2, on_paid_up=False,
                cv=lambda plan: CASH_VALUE, acc_rate=0.035,
                withdrawal=lambda plan: [0] * 9 + [0.05] if plan == "PARWD" else [],
                terminal=lambda plan: [0] * 9 + [5, 7.5, 10, 12.5, 15] if plan == "PARTD" else [], terminal_from=10,
                terminal_scalar=None, terminal_on_maturity=False,
                credit_on_exit="refund", without_premiums="hold", exits_get_dividend=False, post_mortem="none",
                pua_scale_by="issue_age_duration", purchase_age="next",
                paid_up_lapse=0.02, maturity_age=None, before=False)

def stress_basis():
    b = base_basis()
    b.update(tau=0.25, scalar=lambda plan: 0.0 if plan == "PAR0" else 0.9, first=1,
             cv=lambda plan: CASH_VALUE if plan == "PARWD" else PURCHASE, acc_rate=0.05,
             terminal_scalar=lambda plan: 0.6, terminal_on_maturity=True, credit_on_exit="next_anniversary",
             without_premiums="cash", exits_get_dividend=True, post_mortem="full")
    return b

def stress2_basis():
    b = base_basis()
    b.update(tau=0.75, terminal_scalar=lambda plan: 0.5 if plan == "PARTD" else 1.0,
             credit_on_exit="forfeit", without_premiums="pua", post_mortem="pro_rata",
             pua_scale_by="attained_age", purchase_age="last")
    return b

def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)

# --- one policy's dividend layer ------------------------------------------------------
def project(b, mp, np_rows, cv_open=0.0):
    """np_rows: the non-par run's detail for the cell, cv_open its cash value
    per policy at the start. Returns the par columns and the totals the
    engine should report, by month."""
    issue = effective_issue(dt.date.fromisoformat(mp["issue_date"]), VAL)
    D = months_between(issue, VAL + dt.timedelta(days=1))
    x, plan, face = int(mp["issue_age"]), mp["plan_code"], float(mp["face"])
    opt = mp["dividend_option"] or "pua"
    modal = float(mp["modal_premium"])
    num = lambda k: float(mp[k]) if mp[k] else 0.0
    L0 = float(mp["policy_count"])
    tau, scalar = b["tau"], b["scalar"](plan)
    tscalar = b["terminal_scalar"](plan) if b["terminal_scalar"] else scalar
    CV = b["cv"](plan)
    sel, ult = MORT[mp["sex"]]
    single, pay, step = mp["premium_mode"] == "single", int(mp["pay_years"]), STEP[mp["premium_mode"]]
    cover = (int(mp["coverage_to_age"]) - x) * 12 if mp["coverage_to_age"] else None
    assert not mp["coverage_years"], "the check reads coverage_to_age only"
    mat = (b["maturity_age"] - x) * 12 if b["maturity_age"] else None  # matures at the end of policy month mat - 1
    if mat is not None and cover is not None and mat > cover:
        mat = None  # cover ends first
    wpu = 1 - (1 - b["paid_up_lapse"]) ** (1 / 12)
    acc_rate = b["acc_rate"] if callable(b["acc_rate"]) else (lambda t, r=b["acc_rate"]: r)
    L = L0
    # Totals, original policies (o) and RPU policies (r); held: credit of
    # policies gone, to be paid at the next anniversary.
    pua_o, acc_o, cred_o = L0 * num("pua_face"), L0 * num("dividend_accumulations"), L0 * num("premium_credit")
    pua_r = acc_r = cred_r = held = 0.0
    ia = b.get("ia")
    PAID = months_between(issue, VAL) + 1 if issue <= VAL else 0  # policy months whose premium was paid before the start (SPEC_42: on VAL included)
    assert not ia or not (b["on_paid_up"] or b["exits_get_dividend"]), "the interest adjustment is checked on original policies"
    def cv_at(s):
        # the PUA cash value per 1 s months from issue: within the policy year, m months in,
        # (12 - m)/12 x the rate at the year's attained age + m/12 x the next age's
        a, m = x + s // 12, s % 12
        return CV[a] if m == 0 else (12 - m) / 12 * CV[a] + m / 12 * CV[a + 1]
    def due_at(m):  # a premium falls due at the start of policy month m
        return m == 0 if single else m < pay * 12 and m % step == 0
    def ia_terms(py, face_amt, pua_amt):
        # (i'' - scale rate) x the base, for the face and the PUAs; i'' and
        # the cash value at the start of the policy year (the valuation
        # date's for the year in progress then)
        start = max(12 * (py - 1) - D, 0)
        s = ia["rate"](start) - ia["scale_rate"]
        paying = any(due_at(m) for m in range(12 * (py - 1), 12 * py))
        if ia["kind"] == "reserve_table":  # the net premium only in a year with a premium due
            base = ((RESERVE[x][py - 2] if py > 1 else 0.0) + (NET_PREMIUM[x] if paying else 0.0)) * face_amt / 1000
        else:  # the year in progress at the valuation date: the premiums still to be paid (the cash value holds the rest)
            cv = cv_open if start == 0 else float(np_rows[start - 1]["cash_value_per_policy_eom"])
            base = cv + sum(modal for m in range(max(12 * (py - 1), PAID), 12 * py) if due_at(m))
        return s * base, (s * pua_amt * CV[x + py - 1] if ia["pua_base"] else 0.0)
    cal = b.get("calendar", lambda year: 1.0)  # the multiplier by calendar year
    def dividend(py, face_amt, pua_amt, adjust=True):
        adj_face, adj_pua = ia_terms(py, face_amt, pua_amt) if ia and adjust else (0.0, 0.0)
        d = max(0.0, SCALE[x][py - 1] * face_amt / 1000 * scalar + adj_face)
        if pua_amt:
            rate = PUA_SCALE_BY_AGE[x + py - 1] if b["pua_scale_by"] == "attained_age" else PUA_SCALE[x][py - 1]
            d += max(0.0, rate * pua_amt / 1000 * scalar + adj_pua)
        # declared at the anniversary ending policy year py
        return d * cal(add_months(VAL + dt.timedelta(days=1), 12 * py - D).year)
    out = []
    for t in range(N):
        r = np_rows[t]
        dur = D + t; py = dur // 12 + 1; age = x + py - 1; age_end = x + (dur + 1) // 12
        g = (1 + acc_rate(t)) ** (1 / 12)
        to_tau, from_tau = g ** tau, g ** (1 - tau)
        expires = cover is not None and dur + 1 == cover
        matures = mat is not None and dur + 1 == mat
        # the base decrements, from the raw table and the basis
        year = add_months(VAL + dt.timedelta(days=1), t).year
        q = 1.0 if age > max(ult) else (sel[x][py - 1] if py <= 10 else ult[age]) * MORT_SCALAR[mp["sex"]] * 0.99 ** (year - 2015)  # q is 1 past the table
        qm = 1 - (1 - min(1.0, q)) ** (1 / 12)
        wm = 1 - (1 - by_year(LAPSE, py)) ** (1 / 12)
        if cover is not None and dur >= cover or mat is not None and dur >= mat:
            qm = wm = 0.0
        if matures:
            wm = 0.0  # no lapses in the maturity month: those policies mature
        deaths = L * qm
        lapses = (L - deaths) * wm
        due = r["premium_due"] == "Y"
        before = b["before"] and due  # the month's lapses leave before its premium
        has_cv = float(r["cash_value_per_policy_eom"]) > 0
        if before:  # an election buys at the cash value at the month's start
            has_cv = (cv_open if t == 0 else float(np_rows[t - 1]["cash_value_per_policy_eom"])) > 0
        elect = 0.0  # reduced paid-up is not supported: every lapse takes the cash value
        for k, mine in (("inforce_bom", L), ("deaths", deaths), ("lapses", lapses)):
            assert abs(float(r[k]) - mine) <= 1e-9 * max(1, mine), (mp["id"], t, k, r[k], mine)
        units = 0.0
        share = lambda n: n / L if L else 0.0     # share of the original policies
        cvt = (1 - tau) * cv_at(dur) + tau * cv_at(dur + 1)
        pua_bom = pua_o + pua_r
        acc_start = acc_o + acc_r
        acc_o, acc_r = acc_o * to_tau, acc_r * to_tau
        cash = 0.0
        def exit_credit(c):
            nonlocal cash, held
            if b["credit_on_exit"] == "refund":
                cash += c
            elif b["credit_on_exit"] == "next_anniversary":
                held += c
        # premium credit against the premium due: every original policy's credit, released for
        # the payers (not the lapses leaving before the premium, which keep theirs)
        cred_before = cred_o
        reductions = 0.0
        if due and cred_o > 0:
            per = min(cred_o / L, modal)
            reductions = (L - lapses if before else L) * per
            cred_o -= L * per
        # leaving at tau
        cash_l = lapses - elect
        rd, rl = qm, (1 - qm) * (0.0 if matures else wpu)
        td = max(0.0, by_year(b["terminal"](plan), py) * face / 1000 * tscalar) if py >= b["terminal_from"] else 0.0
        if not b["terminal_scalar"]:  # dated at the month's end
            td *= cal(add_months(VAL + dt.timedelta(days=1), t + 1).year)
        td_r = td if b["on_paid_up"] else 0.0
        pua_db = pua_o * share(deaths) + pua_r * rd
        acc_db = acc_o * share(deaths) + acc_r * rd
        td_db = deaths * td + units * rd * td_r
        pua_sv = (pua_o * share(cash_l) + pua_r * rl) * cvt
        acc_sv = acc_o * share(cash_l) + acc_r * rl
        td_sv = cash_l * td + units * rl * td_r
        if before:
            exit_credit(cred_o * share(deaths) + cred_before * share(lapses) + cred_r * (rd + rl))
        else:
            exit_credit(cred_o * share(deaths + lapses) + cred_r * (rd + rl))
        post_mortem = 0.0
        if b["post_mortem"] != "none" and py >= b["first"]:
            part = 1.0 if b["post_mortem"] == "full" else (dur % 12 + tau) / 12
            post_mortem = deaths * dividend(py, face, pua_o / L if L else 0.0) * part
            if b["on_paid_up"] and (units or pua_r):
                post_mortem += dividend(py, units * face, pua_r) * rd * part
        moved_pua = pua_o * share(elect)
        stay = share(L - deaths - lapses)
        pua_r = pua_r * (1 - rd - rl) + moved_pua
        acc_r = acc_r * (1 - rd - rl) + acc_o * share(elect)
        cred_r = cred_r * (1 - rd - rl)
        pua_o, acc_o, cred_o = pua_o * stay, acc_o * stay, cred_o * stay
        survivors = L - deaths - lapses
        # RPU units after the month's decrements and elections
        if expires or matures or t + 1 == N:
            assert elect == 0 or t + 1 == N
            units_end = units * (1 - rd - rl)
        else:
            units_end = 0.0
        # withdrawals
        w = by_year(b["withdrawal"](plan), py) / 12
        withdrawn = (acc_o + acc_r) * w
        acc_o, acc_r = acc_o * (1 - w), acc_r * (1 - w)
        declared = to_pua = to_acc = bought = bought_r = ia_adj = acc_add_o = acc_add_r = 0.0
        if (dur + 1) % 12 == 0:
            cash += cred_o + cred_r + held
            cred_o = cred_r = held = 0.0
            if py >= b["first"]:
                d = dividend(py, face, pua_o / survivors if survivors else 0.0)  # per original policy
                if ia:  # the dividends declared less the scale's
                    ia_adj = survivors * (d - dividend(py, face, pua_o / survivors if survivors else 0.0, adjust=False))
                rpu_u, rpu_p, d_exits = units_end, pua_r, 0.0
                if b["exits_get_dividend"]:
                    rpu_u, rpu_p = units * (1 - rd - rl), pua_r - moved_pua
                    d_exits = elect * d
                    cash += cash_l * d
                d_r = (dividend(py, rpu_u * face, rpu_p) if b["on_paid_up"] and (rpu_u or rpu_p) else 0.0) + d_exits
                d_o = survivors * d
                declared = d_o + d_r + (cash_l * d if b["exits_get_dividend"] else 0.0)
                rate = PURCHASE[x + py if b["purchase_age"] == "next" else x + py - 1]
                def buy(o, rp):
                    nonlocal pua_o, pua_r, to_pua, bought, bought_r
                    if expires or matures:  # paid in cash at the exit (exit_settle): nothing bought
                        to_pua += o + rp
                        return
                    pua_o += o / rate; pua_r += rp / rate
                    to_pua += o + rp; bought += (o + rp) / rate; bought_r += rp / rate
                if opt == "cash":
                    cash += d_o + d_r
                elif opt == "pua":
                    buy(d_o, d_r)
                elif opt == "accumulate":
                    to_acc = d_o + d_r
                    acc_o += d_o; acc_r += d_r
                    acc_add_o, acc_add_r = d_o, d_r
                else:  # premium_reduction
                    prem_next = any(m < pay * 12 and step and m % step == 0 for m in range(dur + 1, dur + 13))
                    orig = 0.0 if prem_next else d_o
                    if prem_next:
                        cred_o = d_o
                    if b["without_premiums"] == "cash":
                        cash += orig + d_r
                    elif b["without_premiums"] == "pua":
                        buy(orig, d_r)
                    else:
                        cred_o += orig; cred_r += d_r
        def exit_settle():
            # An exit of the whole cover (expiry, maturity, the lapse at the horizon): the dividend
            # declared this month is paid in cash whatever the option (its additions unwound, its
            # accumulations taken back out at tau), and every premium credit, held ones too, in cash.
            nonlocal cash, pua_o, pua_r, to_pua, bought, bought_r, to_acc, acc_o, acc_r, acc_add_o, acc_add_r, cred_o, cred_r, held
            if to_pua:
                cash += to_pua
                pua_o -= bought - bought_r; pua_r -= bought_r
                to_pua = bought = bought_r = 0.0
            if to_acc:
                cash += to_acc
                acc_o -= acc_add_o; acc_r -= acc_add_r
                to_acc = acc_add_o = acc_add_r = 0.0
            cash += cred_o + cred_r + held
            cred_o = cred_r = held = 0.0
        expiry_pua = expiry_acc = expiry_td = 0.0
        if expires:
            exit_settle()
            expiry_pua = (pua_o + pua_r) * cvt
            expiry_acc = acc_o + acc_r
            if b["terminal_on_maturity"]:
                expiry_td = survivors * td + units_end * td_r
            pua_o = pua_r = acc_o = acc_r = 0.0
            survivors = 0.0
        mat_pua = mat_acc = mat_td = 0.0
        if matures:
            # Every survivor, original and RPU, takes its PUA face, accumulations (at tau) and
            # terminal dividend with the face; the dividend declared now and the credits are cash.
            exit_settle()
            mat_pua, mat_acc = pua_o + pua_r, acc_o + acc_r
            if b["terminal_on_maturity"]:
                mat_td = survivors * td + units_end * td_r
            pua_o = pua_r = acc_o = acc_r = 0.0
            survivors = 0.0
        L = survivors
        h_cash = 0.0
        if b.get("horizon") and t + 1 == N and not (expires or matures):
            # The lapse at the horizon settles the month's dividend and the credits in cash first (paid
            # at the month-end): out of the additions and accumulations the cash value in force holds.
            before_cash = cash
            exit_settle()
            h_cash, cash = cash - before_cash, before_cash
        acc_o, acc_r = acc_o * from_tau, acc_r * from_tau
        cv_end = cv_at(dur + 1) if (pua_o or pua_r) else 0.0
        acc_eom = acc_o + acc_r
        per_policy = (pua_o * cv_end + acc_o) / survivors if survivors else 0.0
        par = dict(dividends=declared, dividends_cash=cash + h_cash, dividends_to_pua=to_pua, dividends_to_accumulation=to_acc,
                   premium_reductions=reductions, pua_purchased=bought, pua_face_bom=pua_bom, pua_death_benefits=pua_db,
                   pua_cash_value_per_policy_eom=pua_o * cv_end / survivors if survivors else 0.0,
                   pua_surrenders=pua_sv + expiry_pua, accumulations_eom=acc_eom,
                   accumulation_interest=acc_start * (to_tau - 1) + acc_eom / from_tau * (from_tau - 1),
                   accumulation_payouts=acc_db + acc_sv + withdrawn + expiry_acc + mat_acc, terminal_dividends=td_db + td_sv + expiry_td + mat_td,
                   post_mortem_dividends=post_mortem, _acc_death=acc_db)
        if ia:
            par["dividend_interest_adjustment"] = ia_adj
        f = lambda k: float(r[k])
        dbs = f("death_benefits") + pua_db + acc_db + td_db + post_mortem
        surr = f("surrenders") + pua_sv + acc_sv + td_sv + withdrawn + expiry_pua + expiry_acc + expiry_td + mat_pua + mat_acc + mat_td
        prem = f("premiums") - reductions
        par.update(premiums=prem, death_benefits=dbs, surrenders=surr, partial_withdrawals=withdrawn,
                   cash_value_per_policy_eom=f("cash_value_per_policy_eom") + per_policy,
                   cash_value_inforce_eom=f("cash_value_inforce_eom") + pua_o * cv_end + acc_o + pua_r * cv_end + acc_r,
                   net_cash_flow=prem - dbs - surr - f("expenses") - f("commissions") - cash - h_cash,
                   commissions=f("commissions"), expenses=f("expenses"), _disc=f("discount_factor_mid"))
        if b.get("horizon"):
            par["lapses"] = f("lapses")
            if t + 1 == N:
                # The lapse at the horizon: every policy still in force at the month-end is paid
                # what a cash surrender pays then, at the month-end: the cash value in force (the
                # non-par run's, the PUA cash value and the accumulations) and the terminal
                # dividend on surrender.
                in_force = survivors
                td_end = survivors * td + units_end * td_r
                pay = par["cash_value_inforce_eom"] + (td_end if in_force else 0.0)
                par["lapses"] += in_force
                par["surrenders"] += pay
                par["net_cash_flow"] -= pay
                par["pua_surrenders"] += (pua_o + pua_r) * cv_end
                par["accumulation_payouts"] += acc_eom
                par["terminal_dividends"] += td_end if in_force else 0.0
                par["accumulations_eom"] = par["cash_value_inforce_eom"] = 0.0
                par["_hpay"], par["_hacc"] = pay, acc_eom + h_cash
        if not survivors:  # none left (the end of the mortality table): no per-policy value to check
            del par["pua_cash_value_per_policy_eom"], par["cash_value_per_policy_eom"]
        out.append(par)
    pv = lambda k: sum(r[k] * r["_disc"] for r in out)
    summary = dict(pv_premiums=pv("premiums"), pv_death_benefits=pv("death_benefits"), pv_surrenders=pv("surrenders"),
                   pv_dividends_paid=sum((r["dividends_cash"] + r["accumulation_payouts"] + r["premium_reductions"] + r["post_mortem_dividends"]) * r["_disc"] for r in out),
                   dividend_option=opt)
    if "_hpay" in out[-1]:  # paid at the month-end: discounted a full month, not to tau
        shift = (1.05 ** (-N / 12) - out[-1]["_disc"])  # the basis' discount_rate
        summary["pv_surrenders"] += out[-1]["_hpay"] * shift
        summary["pv_dividends_paid"] += out[-1]["_hacc"] * shift
    summary["pv_total_outgo"] = summary["pv_death_benefits"] + summary["pv_surrenders"] + pv("expenses") + pv("commissions") + pv("dividends_cash")
    return D, out, summary
