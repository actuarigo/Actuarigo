"""Independent check of reversionary bonuses (dividends.method reversionary_bonus).

Runs the Go engine on the with-profits test fixtures (testdata/bonus_endowment_uk.yaml,
bonus_money_back.yaml, bonus_wl.yaml, bonus_wl_cash.yaml) and on the same cells under the
non-par basis each extends (liability_assumptions_endowment.yaml, liability_assumptions_wl.yaml),
then recomputes every cell's bonus layer month by month from the YAML bases and the raw bonus
cash value tables, with no code shared with the engine: the bonus declared at each anniversary
(simple, compound, super_compound) on the base face (reduced by the survival benefits paid only
under face_after_survival_benefit: reduced), the attached bonus roll-forward, the interim bonus on death, the terminal bonus on the exits named,
the bonus cash value by years to maturity or attained age (linear within the policy year between
the rates at its start and end, and within the month, as the base cash value), the bonus in cash, and an endowment's maturity (SA + every bonus attached, the one
declared at maturity included, + the terminal bonus). It then checks the totals the bonuses
change: death benefits, surrenders and maturities, against the non-par run's plus the bonus
layer.

What is read from the non-par run: the decrements (policies in force, deaths, lapses), the face and policy year, and the base flows; check/independent.py,
check/independent_surrenders.py and check/independent_endowment.py recompute those. Bonuses
do not change them. Reduced paid-up is not supported (SPEC_V2): every lapse takes the cash value, so
the RPU totals below (AR, units) stay 0; bonuses_on_paid_up is false throughout (true is refused).

Four runs:
  base     the fixtures as shipped, cash_flow_timing 0.5
  stress   cash_flow_timing 0.25; the endowment with no interim bonus, its first bonus in policy
           year 2 and the terminal bonus on surrender too; the money-back compound, with its
           survival benefits reducing the bonus base (reduced); the whole life with no bonuses
           on reduced paid-up policies and its terminal bonus on every exit
  declared cash_flow_timing 0.75; bonus rates declared from a date (bonus.rate_by_declaration:
           an anniversary on or after an entry's date takes its rates, whatever the policy year;
           the interim bonus the rate of the anniversary ending the year of death) and terminal
           bonuses the same (terminal_bonus.pct_by_declaration, an exit dated at its month's end);
           the endowment's interim bonus in full (interim_bonus full) and its terminal bonus on the
           sum assured (base sa); the money-back's per 1,000 of sum assured
           (per_1000_of_sa_by_policy_year, with per_1000_by_declaration); the whole life's terminal
           bonus on the attached bonuses only (base attached)
  horizon  the fixtures with lapse_at_horizon: true (the non-par twins without): in the last month
           every policy in force at the month-end lapses, paid the non-par cash
           value in force, the attached bonuses' cash value and the terminal bonus on surrender

Usage, from the repo root: python3 check/independent_bonuses.py ."""
import csv, os, subprocess, sys, datetime as dt
from _lib.scratch import mkdtemp  # noqa: E402
import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
td = MODEL
VAL = dt.date(2026, 1, 31)
by_year = lambda v, y: v[min(y - 1, len(v) - 1)] if v else 0.0


def load(path):
    """A YAML file with its extends chain merged: maps key by key, anything else replaced."""
    doc = yaml.safe_load(open(path))
    base = doc.pop("extends", None)
    if base is None:
        return doc
    def merge(a, b):
        if isinstance(a, dict) and isinstance(b, dict):
            out = dict(a)
            for k, v in b.items():
                out[k] = merge(a.get(k), v) if k in a else v
            return out
        return b
    return merge(load(os.path.join(os.path.dirname(path), base)), doc)


def vary(v, plan):
    """A varying value for a plan: the value, or the first rule matching the plan."""
    if isinstance(v, list) and v and isinstance(v[0], dict) and "value" in v[0]:
        for r in v:
            p = r.get("plan")
            if p is None or p == plan or isinstance(p, list) and plan in p:
                return r["value"]
        raise ValueError(f"no rule for plan {plan}")
    return v


def table(path):
    rows = list(csv.reader(open(path)))
    return rows[0][0].strip(), {int(r[0]): float(r[1]) for r in rows[1:]}


def nearest(t, k):
    keys = sorted(t)
    return t[min(max(k, keys[0]), keys[-1])]


def rows(path):
    return list(csv.DictReader(open(path)))


LINES = [  # name, product, in-force, bonus basis, non-par basis
    ("endowment_uk", "endowment", "modelpoints_bonus_endowment.csv", "bonus_endowment_uk.yaml", "liability_assumptions_endowment.yaml"),
    ("money_back", "endowment", "modelpoints_bonus_money_back.csv", "bonus_money_back.yaml", "liability_assumptions_endowment.yaml"),
    ("wl_bonus", "whole_life", "modelpoints_bonus_wl.csv", "bonus_wl.yaml", "liability_assumptions_wl.yaml"),
    ("wl_bonus_cash", "whole_life", "modelpoints_bonus_wl_cash.csv", "bonus_wl_cash.yaml", "liability_assumptions_wl.yaml"),
]
STRESS = {
    "endowment_uk": "dividends:\n  bonus: {interim_bonus: none, first_bonus_year: 2}\n  terminal_bonus: {on: [death, maturity, surrender]}\n",
    "money_back": "dividends:\n  bonus: {kind: compound}\nendowment:\n  face_after_survival_benefit: reduced\n",
    "wl_bonus": "dividends:\n  bonus: {bonuses_on_paid_up: false}\n  terminal_bonus: {on: [death, surrender, maturity]}\n",
    "wl_bonus_cash": "dividends:\n  bonus: {bonuses_on_paid_up: false}\n",
}


DECLARED = {
    "endowment_uk": "dividends:\n  bonus:\n    rate_by_declaration: [{from: 2027-04-01, rate: 0.03}, {from: 2030-01-01, rate: 0.01}]\n"
                    "    interim_bonus: full\n"
                    "  terminal_bonus:\n    pct_by_declaration: [{from: 2028-01-01, pct: 0.15}]\n    base: sa\n",
    "money_back": "dividends:\n  bonus:\n    rate_by_declaration: [{from: 2020-01-01, rate: 0.05}]\n"
                  "  terminal_bonus:\n    pct_of_total_by_policy_year: []\n    per_1000_of_sa_by_policy_year: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 40, 80, 120]\n"
                  "    per_1000_by_declaration: [{from: 2033-01-01, per_1000: 150}]\n",
    "wl_bonus": "dividends:\n  bonus:\n    rate_by_declaration: [{from: 2026-06-15, rate: 0.02, rate_on_bonuses: 0.03}]\n"
                "  terminal_bonus:\n    pct_by_declaration: [{from: 2026-01-01, pct: 0.02}, {from: 2031-07-01, pct: 0.09}]\n    base: attached\n",
    "wl_bonus_cash": "dividends:\n  bonus:\n    rate_by_declaration: [{from: 2028-02-01, rate: 0.0, rate_on_bonuses: 0.05}]\n",
}
# horizon: the base fixtures with lapse_at_horizon (the non-par twins without it).
HORIZON = {name: "lapse_at_horizon: true\n" for name, *_ in LINES}
TAU = {"base": 0.5, "stress": 0.25, "declared": 0.75, "horizon": 0.5}


def run(case):
    tmp = mkdtemp()
    tau = TAU[case]
    over = {"stress": STRESS, "declared": DECLARED, "horizon": HORIZON}.get(case)
    lines, twins = [], []
    for name, product, inforce, basis, nonpar in LINES:
        b = f"{td}/{basis}"
        if over:
            b = f"{tmp}/{name}.yaml"
            open(b, "w").write(f"extends: {td}/{basis}\nbasis_name: {name}_{case}\n" + over[name])
        # The non-par twin: the same records with no par fields.
        recs = list(csv.reader(open(f"{td}/{inforce}")))
        cut = recs[0].index("dividend_option")
        with open(f"{tmp}/{name}_np.csv", "w", newline="") as f:
            w = csv.writer(f)
            w.writerow(recs[0][:cut])
            for r in recs[1:]:
                w.writerow(r[:cut])
        lay = f"{td}/inforce/actuarigo_par.yaml"
        lines.append(f"  - {{name: {name}, product: {product}, inforce: {td}/{inforce}, inforce_layout: {lay}, assumptions: {b}}}\n")
        np_basis = f"{td}/{nonpar}"
        if over and "endowment:" in over[name]:  # the twin takes the same endowment terms
            np_basis = f"{tmp}/{name}_np.yaml"
            open(np_basis, "w").write(f"extends: {td}/{nonpar}\n" + over[name][over[name].index("endowment:"):])
        twins.append(f"  - {{name: {name}_np, product: {product}, inforce: {tmp}/{name}_np.csv, "
                     f"inforce_layout: {td}/inforce/actuarigo_standard.yaml, assumptions: {np_basis}}}\n")
    # With the lapse at the horizon the twins run a year longer, so their month after the last
    # gives the RPU policies and units in force at its end.
    years = {"horizon": 51}.get(case, 50)
    for proj, horizon, group, out in ((f"{tmp}/projection.yaml", 50, lines + (twins if years == 50 else []), f"{tmp}/out"),
                                      (f"{tmp}/projection_np.yaml", years, twins if years != 50 else [], f"{tmp}/out_np")):
        if not group:
            continue
        open(proj, "w").write(f"valuation_date: 2026-01-31\nhorizon_years: {horizon}\ntime_step: monthly\ncash_flow_timing: {tau}\n"
                              "lines_of_business:\n" + "".join(group))
        subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-financials", "none",
                        "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml", "-detail", "all", "-out", out]),
                       cwd=root, check=True, capture_output=True)
    bases = {name: (load(f"{td}/{basis}") if case == "base" else load(f"{tmp}/{name}.yaml")) for name, _, _, basis, _ in LINES}
    return f"{tmp}/out", f"{tmp}/out_np" if years != 50 else f"{tmp}/out", tau, bases


def months_between(issue, val):
    m = (val.year - issue.year) * 12 + val.month - issue.month
    return m if val.day >= issue.day or val.day == 31 else m - 1


worst, values, cells, matured = 0.0, 0, 0, 0
shown = set()
# The decrements are read from the detail files, written to 10 decimals: a month's deaths of
# 0.0005 policies carry a rounding of 1e-10, a relative 2e-7 of what is paid on them.
TOL = 1e-6
START = VAL + dt.timedelta(days=1)  # the projection's first day


def add_months(d, n):
    y, m = divmod(d.month - 1 + n, 12)
    return dt.date(d.year + y, m + 1, d.day)


def in_force(entries, date):
    """The declaration in force on date: the last whose from is on or before it (None before the first)."""
    out = None
    for e in entries:
        if e["from"] <= date:
            out = e
    return out


for case in ("base", "stress", "declared", "horizon"):
    out, np_out, tau, bases = run(case)
    for name, product, inforce, _, _ in LINES:
        d = bases[name]["dividends"]
        bonus, term = d["bonus"], d.get("terminal_bonus")
        kind = bonus.get("kind", "compound")
        first = bonus.get("first_bonus_year", 1)
        interim_kind = bonus.get("interim_bonus", "pro_rata")
        interim_on = interim_kind != "none"
        on_pu = False  # bonuses_on_paid_up: true is refused (reduced paid-up is not supported)
        cash = d.get("cash_bonus", False)
        # PyYAML reads the key on as a boolean (YAML 1.1); the engine reads it as a string.
        exits = set(term.get("on", term.get(True, ["death", "maturity"]))) if term else set()
        t_from = term.get("from_year", 1) if term else 1
        per1000 = bool(term and term.get("per_1000_of_sa_by_policy_year"))
        t_base = "sa" if per1000 else (term.get("base", "sa_plus_attached") if term else "sa_plus_attached")
        endow = bases[name].get("endowment", {})
        reduced = endow.get("face_after_survival_benefit", "unchanged") == "reduced"
        wpu = 1 - (1 - by_year((bases[name].get("paid_up_lapse") or {}).get("rates_by_policy_year") or [], 1)) ** (1 / 12)
        summary = {r["id"]: r for r in rows(f"{out}/{name}/policy_summary.csv")}
        for rec in rows(f"{td}/{inforce}"):
            pid, plan = rec["id"], rec["plan_code"]
            cv_path = (vary((bonus.get("cash_value_rate") or {}).get("table"), plan) or "").strip()
            cv_by, cv = table(os.path.join(td, cv_path)) if cv_path else (None, {})
            rate = vary(bonus["rate_by_policy_year"], plan)
            rob = vary(bonus.get("rate_on_bonuses_by_policy_year", []), plan)
            tpct = vary(term["per_1000_of_sa_by_policy_year" if per1000 else "pct_of_total_by_policy_year"], plan) if term else []
            decl = vary(bonus.get("rate_by_declaration", []), plan)
            tdecl = vary(term.get("per_1000_by_declaration" if per1000 else "pct_by_declaration", []), plan) if term else []
            sbs = vary(endow.get("survival_benefits", []), plan) if reduced else []
            x0 = int(rec["issue_age"])
            dur0 = int(summary[pid]["duration_months_at_start"])
            mat_age = x0 + int(rec["coverage_years"]) if rec["coverage_years"] else None
            end = 12 * int(rec["coverage_years"]) if rec["coverage_years"] else None
            P = rows(f"{out}/{name}/{pid}_cashflows.csv")
            NP = rows(f"{np_out}/{name}_np/{pid}_cashflows.csv")
            A = float(rec["pua_face"] or 0)  # attached bonus per original policy
            AR = 0.0                          # attached bonus of the RPU policies, in total

            def declared(y, base, att):
                # the rates by policy year, or the declaration in force at the anniversary ending y
                r, ro = by_year(rate, y), by_year(rob, y)
                e = in_force(decl, add_months(START, 12 * y - dur0))
                if e:
                    r, ro = e["rate"], e.get("rate_on_bonuses", 0.0)
                if kind == "simple":
                    return r * base
                if kind == "super_compound":
                    return r * base + ro * att
                return r * (base + att)

            def terminal(t, y):  # per 1 of SA + attached, an exit in month t of policy year y
                if y < t_from:
                    return 0.0
                e = in_force(tdecl, add_months(START, t + 1))
                return e["per_1000" if per1000 else "pct"] if e else by_year(tpct, y)

            def terminal_on(x, sa, att):  # the terminal bonus at rate x on sum assured sa and attached att
                if per1000:
                    return x * sa / 1000
                return x * {"sa": sa, "attached": att}.get(t_base, sa + att)

            def cvr(age):
                return nearest(cv, mat_age - age if cv_by == "years_to_maturity" else age) if cv else 0.0

            def cv_at(s):  # the rate s months from issue: linear within the policy year
                a, m = x0 + s // 12, s % 12
                return cvr(a) if m == 0 else (12 - m) / 12 * cvr(a) + m / 12 * cvr(a + 1)

            def comp(t, col, mine):
                global worst, values
                got = float(P[t][col])
                rel = abs(got - mine) / max(1.0, abs(mine))
                if rel > TOL and (case, name, col) not in shown:
                    shown.add((case, name, col))
                    print(f"  {case} {name} {pid} month {t + 1} {col}: engine {got}, here {mine}")
                worst = max(worst, rel); values += 1

            cells += 1
            for t in range(len(P)):
                np_ = NP[t]
                L = float(np_["inforce_bom"])
                if L == 0 and 0.0 == 0:
                    break
                dur = dur0 + t
                y, face = dur // 12 + 1, float(np_["face"])
                D, W, E = float(np_["deaths"]), float(np_["lapses"]), 0.0
                qm, units = float(np_["qx_monthly"]), 0.0
                rl = (1 - qm) * wpu
                share_sb = 1 - sum(s["pct_of_face"] for s in sbs if 12 * s["policy_year"] <= dur)
                base = max(0.0, share_sb) * face
                comp(t, "attached_bonus_bom", L * A + AR)
                share = (dur % 12 + tau) / 12 if interim_kind == "pro_rata" else 1.0
                interim = 0.0
                if interim_on and y >= first:
                    interim = D * declared(y, base, A) * share
                    if on_pu and (units or AR):
                        interim += declared(y, units * base, AR) * qm * share
                pct = terminal(t, y)
                t_orig, t_rpu = terminal_on(pct, base, A), (terminal_on(pct, units * base, AR) if on_pu else 0.0)
                td_death = D * t_orig + qm * t_rpu if "death" in exits else 0.0
                td_surr = (W - E) * t_orig + rl * t_rpu if "surrender" in exits else 0.0
                cv_tau = (1 - tau) * cv_at(dur) + tau * cv_at(dur + 1) if (A or AR) else 0.0
                att_deaths = D * A + AR * qm
                att_surr = ((W - E) * A + AR * rl) * cv_tau
                # RPU policies: the RPU deaths and lapses leave, the electors bring their bonuses.
                AR = AR * (1 - qm - rl) + E * A
                S = L - D - W
                dec, in_cash = 0.0, 0.0
                if (dur + 1) % 12 == 0 and y >= first:
                    dper = declared(y, base, A) if L > 0 else 0.0
                    units_end = 0.0 if t + 1 < len(NP) else 0.0
                    drpu = declared(y, units_end * base, AR) if on_pu and (units_end or AR) else 0.0
                    dec = S * dper + drpu
                    if cash:
                        in_cash = dec
                    else:
                        A += dper
                        AR += drpu
                maturity = end is not None and dur + 1 == end
                mat_extra = 0.0
                if maturity:
                    mat_extra = S * A + (S * terminal_on(terminal(t, y), base, A) if "maturity" in exits else 0.0)
                # The lapse at the horizon: every policy in force at the end of the last month,
                # original and RPU, is paid what a cash surrender pays then: the non-par cash value
                # in force, the attached bonuses' cash value at the month-end and the terminal bonus
                # on surrender (on the RPU units' sum assured with bonuses_on_paid_up).
                h_pay = h_att = h_td = h_n = 0.0
                if case == "horizon" and t + 1 == len(P) and not maturity:
                    nxt = NP[t + 1]  # the twin's month after: the RPU policies and units at the end
                    h_n = S + 0.0
                    h_att = (S * A + AR) * cv_at(dur + 1) if (A or AR) else 0.0
                    if "surrender" in exits and h_n:
                        h_td = S * terminal_on(terminal(t, y), base, A) + (terminal_on(terminal(t, y), 0.0 * base, AR) if on_pu else 0.0)
                    h_pay = float(np_["cash_value_inforce_eom"]) + h_att + h_td
                    comp(t, "lapses", W + h_n)
                comp(t, "bonus_declared", dec)
                comp(t, "bonus_paid_in_cash", in_cash)
                comp(t, "attached_bonus_added", 0.0 if cash else dec)
                comp(t, "interim_bonuses", interim)
                comp(t, "attached_bonus_death_benefits", att_deaths)
                comp(t, "attached_bonus_surrenders", att_surr + h_att)
                comp(t, "terminal_bonuses", td_death + td_surr + (mat_extra - S * A if maturity else 0.0) + h_td)
                comp(t, "attached_bonus_cash_value_per_policy_eom", 0.0 if maturity else A * cv_at(dur + 1))
                # The totals: the non-par flows + the bonus layer.
                comp(t, "death_benefits", float(np_["death_benefits"]) + att_deaths + td_death + interim)
                comp(t, "surrenders", float(np_["surrenders"]) + att_surr + td_surr + mat_extra + h_pay)
                if product == "endowment":
                    comp(t, "maturities", float(np_["maturities"]) + mat_extra)
                if maturity:
                    matured += 1
                    A, AR = 0.0, 0.0
                    break
    print(f"{case:7} {cells} cells checked so far, {values} values compared, {matured} maturities")

print(f"worst relative difference {worst:.2e} (rounding of the decrements read from the detail files)")
if not worst < TOL:
    print(f"FAIL bonuses do not agree: worst relative difference {worst:.2e} (tolerance {TOL:g})")
    sys.exit(1)
print("all agree")
