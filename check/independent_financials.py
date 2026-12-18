"""Independent check of financials/statements.go.

Runs the engine for three cases (every line of business in
the model folder's projection.yaml; the preneed line alone with lapses on; every line with
an initial surplus of 1,000), and the preneed line with its reserves anchored
to its ledger (testdata/projection_ledger.yaml, testdata/reserves/
pv_anchored.yaml: the company files, and the line's own by plan code), rebuilds the income statement and balance sheet from the
aggregate cash flows and opening reserves using the written method, and
compares every line of the company statement files (to rounding: inputs come
from CSVs written to 6 decimals). Also checks that the lines of business add
up to ALL.

On the NIER basis investment income is the reserves carried at the start of
the month × (1.05^(1/12) − 1) plus the month's net cash flow (premiums less
benefits, expenses and commissions, after reinsurance, cash dividends and loan
cash) × (1.05^(0.5/12) − 1): the flows are paid mid-month (cash_flow_timing
0.5). The lapse at the horizon and the modco adjustment, paid at the end of
the month, earn nothing (the horizon case reads what the lapse paid from the
run log).

Annuitization benefits (an FDA's or FIA's annuitizing contracts' account
value, aggregate_cashflows.csv's annuitization_av) are benefits: in net
benefits, taken off pre-tax income and paid from the assets; a coinsurance or
modco treaty recovers its share (ceded_annuitizations). A case runs every line
with the modco-reinsured FDA line (fda_re) annuitizing at 1% a year.

Reinsured lines (a reinsurance: file in projection.yaml) are on the net
basis: premiums less ceded and YRT premiums, benefits less recoveries,
allowances and the modco adjustment as income, and the reserves carried net
of the coinsurance reserve credit (from each line's reinsurance_cashflows.csv,
the coinsurance treaties' ceded reserves), which investment income is earned
on. On a line with no treaties every reinsurance term is 0.

Policy loan lines (testdata/wl_loans.yaml, ul_loans.yaml) run under both
treatments of financials policy_loans, liability_offset and asset (see
loans() below); the two must give the same surplus.

A last case runs every line (fda_re on its basis without its own interest rate
scenario keys, so on the trading curves) with statements on the trading asset portfolio
(testdata/financials_assets_trading.yaml, on the trading asset model
testdata/asset_models/trading.yaml with strategy assets_trading): for ALL, investment income is the
portfolio's net investment income (asset_cashflows.csv, including cash
interest and transaction costs), realized gains are an income line of their
own, and the balance sheet's assets roll forward by the net cash flow,
income and gains and equal bonds at book + accrued interest + cash, with the
asset lines (bonds_book, accrued_interest, cash, borrowings, market_value)
from the portfolio.
A case (horizon) runs every line over 10 years with lapse_at_horizon: true
added to each line's basis (its own basis, extended): every policy still in
force lapses at the end of the last month, paid its account or cash value in
surrenders. The statements are rebuilt as for every case, and every group's
reserves, liabilities and reserve credit are 0 at the horizon while its
surrenders in the last month exceed the month before's (the payment is there).
A last case (us_stat, USL01_5a) runs the us_stat fixture lines (us_stat/projection_us_stat.yaml in
the model folder: whole life coinsured 40%, preneed, endowment, term, SPIA and FDA on method
us_stat): the same rebuild, the reserves and their increase from the lines' reserve_eom, the
coinsurance reserve credit from the whole life line's ceded reserve; its count and largest
difference print on their own line and gate at the same tolerance.
Participating lines (the par whole life and par endowment fixtures, on PV
reserves and with none) are checked in par(): policyholder dividends, the
dividend accumulation liability and the restated premium and benefit lines.
Usage, from the repo root: python3 check/independent_financials.py ."""
import csv, os, sys, subprocess
from _lib.scratch import mkdtemp  # noqa: E402
from collections import defaultdict
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths, write_with_reserve_method  # noqa: E402
root, MODEL = model_paths()

def preneed_only(tmp, basis):
    """A projection YAML with one line, preneed, on the given liability basis and the present value
    reserve."""
    p = f"{tmp}/projection.yaml"
    open(p, "w").write("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"
                       f"  - {{name: preneed, product: preneed, inforce: {MODEL}/modelpoints.csv, "
                       f"inforce_layout: {MODEL}/inforce/actuarigo_standard.yaml, assumptions: {basis}, reserve_method: pv_cash_flows}}\n")
    return p

def annuitizing(tmp):
    """the model folder's projection.yaml with its paths made absolute and the fda_re line's basis
    annuitizing at 1% a year (its own basis, extended)."""
    import yaml
    cfg = MODEL
    proj = yaml.safe_load(open(f"{cfg}/projection.yaml"))
    proj["scenarios"]["interest"] = os.path.join(cfg, proj["scenarios"]["interest"])  # the fda_re line's rates
    for l in proj["lines_of_business"]:
        for k in ("inforce", "inforce_layout", "assumptions", "statutory_basis", "reinsurance"):
            if k in l and not os.path.isabs(l[k]):
                l[k] = os.path.join(cfg, l[k])
        if l["name"] == "fda_re":
            open(f"{tmp}/fda_re.yaml", "w").write(f"format_version: 2\nextends: {l['assumptions']}\n"
                                                  "account_value:\n  contract:\n    annuitization_rate: 0.01\n")
            l["assumptions"] = f"{tmp}/fda_re.yaml"
    yaml.safe_dump(proj, open(f"{tmp}/projection.yaml", "w"), sort_keys=False)
    return f"{tmp}/projection.yaml"

def horizon(tmp):
    """the model folder's projection.yaml with its paths made absolute, a 10-year horizon,
    and every line's basis with lapse_at_horizon: true (its own basis, extended)."""
    import yaml
    cfg = MODEL
    proj = yaml.safe_load(open(f"{cfg}/projection.yaml"))
    proj["scenarios"]["interest"] = os.path.join(cfg, proj["scenarios"]["interest"])  # the fda_re line's rates
    proj["horizon_years"] = 10
    for l in proj["lines_of_business"]:
        for k in ("inforce", "inforce_layout", "assumptions", "statutory_basis", "reinsurance"):
            if k in l and not os.path.isabs(l[k]):
                l[k] = os.path.join(cfg, l[k])
        open(f"{tmp}/{l['name']}.yaml", "w").write(f"format_version: 2\nextends: {l['assumptions']}\nlapse_at_horizon: true\n")
        l["assumptions"] = f"{tmp}/{l['name']}.yaml"
    yaml.safe_dump(proj, open(f"{tmp}/projection.yaml", "w"), sort_keys=False)
    return f"{tmp}/projection.yaml"

def on_trading_assets(tmp):
    """the model folder's projection.yaml with its paths made absolute, extending the trading asset
    model (testdata/asset_models/trading.yaml: the asset trading curves as the projection's interest
    rate scenarios, the portfolios and strategies actuarigo upgrade wrote from the old single asset
    files, TD1c). The model folder's own scenarios: block (interest_scenarios_3) is left out, so
    every line, fda_re's included, reads the trading model's."""
    import yaml
    cfg = MODEL
    proj = yaml.safe_load(open(f"{cfg}/projection.yaml"))
    del proj["scenarios"]
    for l in proj["lines_of_business"]:
        for k in ("inforce", "inforce_layout", "assumptions", "statutory_basis", "reinsurance"):
            if k in l and not os.path.isabs(l[k]):
                l[k] = os.path.join(cfg, l[k])
    proj["extends"] = f"{cfg}/asset_models/trading.yaml"
    yaml.safe_dump(proj, open(f"{tmp}/projection.yaml", "w"), sort_keys=False)
    return f"{tmp}/projection.yaml"

def run(case):
    tmp = mkdtemp(); args = []
    if case == "annuitize":
        args += ["-projection", annuitizing(tmp)]
    if case == "horizon":
        args += ["-projection", horizon(tmp)]
    if case == "us_stat":
        args += ["-projection", f"{MODEL}/us_stat/projection_us_stat.yaml"]
    if case in ("anchored", "anch_ln"):
        args += ["-projection", f"{MODEL}/projection_ledger.yaml"]  # its line: reserve_anchor: ledger
        subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-out", f"{tmp}/out"]) + args, cwd=root, check=True, capture_output=True)
        return (f"{tmp}/out" if case == "anchored" else f"{tmp}/out/preneed"), 0.0, ""
    if case in ("lapse", "surplus"):
        if case == "lapse":
            src = open(f"{MODEL}/liability_assumptions.yaml").read()
            src = src.replace("lapse:\n  rates_by_policy_year: []", "lapse:\n  rates_by_policy_year: [0.08, 0.05, 0.03]", 1)
            src = src.replace("../tables/", f"{root}/tables/")  # every lapse takes the cash value
            open(f"{tmp}/basis.yaml", "w").write(src); args += ["-projection", preneed_only(tmp, f"{tmp}/basis.yaml")]
        else:
            src = open(f"{MODEL}/financials.yaml").read().replace("initial_surplus: 0", "initial_surplus: 1000", 1)
            open(f"{tmp}/fin.yaml", "w").write(src); args += ["-financials", f"{tmp}/fin.yaml"]
    log = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-out", f"{tmp}/out"]) + args, cwd=root, check=True, capture_output=True, text=True).stdout
    return f"{tmp}/out", (1000.0 if case == "surplus" else 0.0), log

def horizon_paid(log):
    """What each line's lapse at the horizon paid less the loan balance netted from it and the
    share the reinsurers recover with it, at the month-end, from the run log ("horizon
    NAME[, scenario K]: ... paid P, of which N netted from loans (...)[ and R recovered from the
    reinsurers]"), and in ALL."""
    import re
    paid = defaultdict(float)
    for name, p, n, r in re.findall(r"^horizon +([^:,]+)(?:, scenario [0-9]+)?: .* paid (-?[0-9.]+), of which (-?[0-9.]+) netted"
                                    r"[^\n]*?(?: and (-?[0-9.]+) recovered from the reinsurers)?$", log, re.M):
        x = float(p) - float(n) - float(r or 0)
        paid[name] += x; paid["ALL"] += x
    return paid

def rows(path):
    return list(csv.DictReader(open(path)))

def reserve_credit(out, lines):
    """The coinsurance reserve credit by (line, month), month 0 the valuation date, and for ALL."""
    credit = defaultdict(float)
    for line in lines:
        path = f"{out}/{line}/reinsurance_cashflows.csv"
        if not os.path.exists(path):
            continue
        for r in rows(path):
            if r["form"] != "coinsurance" or r["group"] != "ALL":
                continue
            m = int(r["month"])
            if m == 1:
                credit[(line, 0)] += float(r["ceded_reserve_bom"])
            credit[(line, m)] += float(r["ceded_reserve_eom"])
    for (line, m), v in list(credit.items()):
        credit[("ALL", m)] += v
    return credit

worst = 0.0; checks = 0
annuitized = 0.0
horizon_groups = 0
CASES = ("default", "lapse", "surplus", "anchored", "anch_ln", "annuitize", "horizon")
if os.path.exists(f"{MODEL}/us_stat/projection_us_stat.yaml"):
    CASES += ("us_stat",)
for case in CASES:
    if case == "us_stat":
        # The us_stat fixture lines (USL01_5a), the whole life line coinsured: its comparisons
        # are counted on its own line, so the summary below is the shipped lines'.
        kept = (worst, checks)
        worst, checks = 0.0, 0
    out, surplus0, log = run(case)
    m = (1.05) ** (1 / 12) - 1
    m1 = (1.05) ** (0.5 / 12) - 1  # on the month's net cash flow, paid mid-month (cash_flow_timing 0.5)
    # The lapse at the horizon is paid at the end of the last month: it earns nothing.
    terminal = horizon_paid(log) if case == "horizon" else defaultdict(float)
    cf = defaultdict(list)
    for r in rows(f"{out}/aggregate_cashflows.csv"): cf[r["group"]].append(r)
    opening = {r["group"]: float(r["opening_reserve"]) for r in rows(f"{out}/aggregate_summary.csv")}
    credit = reserve_credit(out, [g for g in cf if g != "ALL"])
    exp_is, exp_bs, exp_isa, exp_bsa = {}, {}, {}, {}
    NIS = 20  # income statement values per month
    for g, months in cf.items():
        s0 = surplus0 if g == "ALL" else 0.0
        gross0 = opening[g]; res0 = gross0 - credit[(g, 0)]
        assets = res0 + s0; bom = res0
        exp_bs[(g, 0)] = [assets, res0, res0, s0, gross0, credit[(g, 0)], res0]
        exp_bsa[(g, "open")] = exp_bs[(g, 0)]
        for i, r in enumerate(months):
            P, D, S, E, C = (float(r[k]) for k in ("premiums", "death_benefits", "surrenders", "expenses", "commissions"))
            A, Z = float(r["annuity_payments"]), float(r["annuitization_av"])
            Pc, Y, Al, Dc, Sc, Ac, Zc, Mo = (float(r[k]) for k in ("ceded_premiums", "yrt_premiums", "allowances", "ceded_death_benefits",
                                                                   "ceded_surrenders", "ceded_annuity_payments", "ceded_annuitizations", "modco_adjustment"))
            if g == "ALL" and case == "annuitize":
                annuitized += Z
            gross = float(r["reserve_eom"]); cr = credit[(g, i + 1)]
            eom = gross - cr
            effect = -Pc - Y + Dc + Sc + Ac + Zc + Al + Mo
            flow = P - D - S - E - C - A - Z + effect - Mo  # the modco adjustment is paid at the month-end
            if i == len(months) - 1:
                flow += terminal[g]
            nii = bom * m + flow * m1; inc = eom - bom
            pti = P + nii - D - S - E - C - inc - A - Z + effect
            assets = assets + P + nii - D - S - E - C - A - Z + effect
            line = [P, nii, D, S, E, C, inc, pti, A, Z, Pc, Y, P - Pc - Y, Dc, Sc, Ac, Zc, D + S + A + Z - Dc - Sc - Ac - Zc, Al, Mo]
            exp_is[(g, i + 1)] = line
            yr = int(r["period_start"][:4])
            acc = exp_isa.setdefault((g, yr), [0.0] * NIS)
            for j in range(NIS): acc[j] += line[j]
            bs = [assets, eom, eom, assets - eom, gross, cr, eom]
            exp_bs[(g, i + 1)] = bs; exp_bsa[(g, yr)] = bs
            bom = eom
    IS = ["premiums", "investment_income", "death_benefits", "surrenders", "expenses", "commissions", "increase_in_reserves", "pretax_income", "annuity_payments",
          "annuitization_benefits", "ceded_premiums", "yrt_premiums", "net_premiums", "ceded_death_benefits", "ceded_surrenders", "ceded_annuity_payments",
          "ceded_annuitization_benefits", "net_benefits", "allowances", "modco_adjustment"]
    BS = ["assets", "reserves", "total_liabilities", "capital_and_surplus", "gross_reserves", "ceded_reserve_credit", "net_reserves"]
    def comp(want, got):
        global worst, checks
        for w, gv in zip(want, got):
            d = abs(w - gv); worst = max(worst, d); checks += 1
    for r in rows(f"{out}/income_statement_monthly.csv"): comp(exp_is[(r["group"], int(r["month"]))], [float(r[k]) for k in IS])
    for r in rows(f"{out}/income_statement_annual.csv"): comp(exp_isa[(r["group"], int(r["year"]))], [float(r[k]) for k in IS])
    for r in rows(f"{out}/balance_sheet_monthly.csv"): comp(exp_bs[(r["group"], int(r["month"]))], [float(r[k]) for k in BS])
    bsa = rows(f"{out}/balance_sheet_annual.csv")
    for r in bsa:
        key = (r["group"], "open") if r["as_of"] == "2026-01-31" else (r["group"], int(r["as_of"][:4]))
        comp(exp_bsa[key], [float(r[k]) for k in BS])
    # Lines add up to ALL (income always; balance sheet after removing initial surplus).
    plans = [g for g in cf if g != "ALL"]
    for (g, i), line in exp_is.items():
        if g == "ALL":
            comp(line, [sum(exp_is[(p, i)][j] for p in plans) for j in range(NIS)])
    tot = exp_isa
    if case in ("anchored", "anch_ln"):
        # The statements stand on the anchored reserves: ALL opens at the
        # ledger's reserves of the projection's groups.
        ledger = {r["group"]: float(r["reserve"]) for r in rows(f"{MODEL}/ledger_preneed.csv")}
        line = out if case == "anch_ln" else f"{out}/preneed"
        groups = [r["group"] for r in rows(f"{line}/aggregate_summary.csv") if r["group"] != "ALL"]
        want = sum(ledger[g] for g in groups)
        comp([want], [exp_bs[("ALL", 0)][1]])
    if case == "horizon":
        # Nothing is held at the horizon, and the last month pays the policies left.
        bsm = {(r["group"], int(r["month"])): r for r in rows(f"{out}/balance_sheet_monthly.csv")}
        for g, months in cf.items():
            b = bsm[(g, len(months))]
            if any(abs(float(b[k])) > 1e-6 for k in ("reserves", "total_liabilities", "gross_reserves", "ceded_reserve_credit")):
                sys.exit(f"FAIL horizon: group {g} holds reserves or liabilities at the horizon: {b}")
            inforce = float(months[-1]["inforce_bom"])
            if inforce > 0 and not float(months[-1]["surrenders"]) > float(months[-2]["surrenders"]):
                sys.exit(f"FAIL horizon: group {g}: no payment at the horizon in its surrenders")
            horizon_groups += inforce > 0
    surr = [r for r in rows(f"{out}/aggregate_summary.csv") if r["group"] == "ALL"][0]["pv_surrenders"]
    alla = [y for (g, y) in exp_isa if g == "ALL"]
    print(f"{case:8} years {min(alla)}-{max(alla)}  first-year pre-tax income {exp_isa[('ALL', 2026)][7]:10.2f}  "
          f"opening surplus {exp_bs[('ALL', 0)][3]:8.2f}  PV surrenders {float(surr):9.2f}")
    if case == "us_stat":
        credit_open = sum(v for (g, m), v in credit.items() if g != "ALL" and m == 0)
        print(f"us_stat  {checks} statement values checked on the us_stat lines (opening reserves {opening['ALL']:.2f}, "
              f"coinsurance reserve credit {credit_open:.2f}); max absolute difference vs Go: ${worst:.6f}")
        if not worst < 1e-4 or checks == 0 or not credit_open > 0:
            sys.exit(f"FAIL us_stat: statements do not agree to rounding (${worst:.6f}), or no reserve credit")
        worst, checks = kept
if not annuitized > 0:
    sys.exit("annuitize: no annuitization benefits in ALL, so the case tests nothing")
print(f"annuitize: annuitization benefits in ALL {annuitized:.2f}")
if not horizon_groups > 0:
    sys.exit("horizon: no group in force at the horizon, so the case tests nothing")
print(f"horizon: {horizon_groups} groups in force at the horizon, none holding reserves or liabilities after it")

def trading():
    """ALL's statements on the trading asset portfolio."""
    global worst, checks
    tmp = mkdtemp()
    subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-out", f"{tmp}/out", "-projection", on_trading_assets(tmp),
                                      "-financials", f"{MODEL}/financials_assets_trading.yaml", "-portfolios", "asset_inforce_rated", "-strategy", "assets_trading"]),
                   cwd=root, check=True, capture_output=True)
    out = f"{tmp}/out"
    surplus0 = 500000.0
    allcf = rows(f"{out}/aggregate_cashflows.csv")
    cf = [r for r in allcf if r["group"] == "ALL"]
    credit = reserve_credit(out, sorted({r["group"] for r in allcf} - {"ALL"}))
    ac = rows(f"{out}/asset_cashflows.csv")
    res0 = [float(r["opening_reserve"]) for r in rows(f"{out}/aggregate_summary.csv") if r["group"] == "ALL"][0] - credit[("ALL", 0)]
    isr = {int(r["month"]): r for r in rows(f"{out}/income_statement_monthly.csv") if r["group"] == "ALL"}
    bsr = {int(r["month"]): r for r in rows(f"{out}/balance_sheet_monthly.csv") if r["group"] == "ALL"}
    def comp(want, got):
        global worst, checks
        d = abs(want - got); worst = max(worst, d); checks += 1
    assets, bom, gains_total = res0 + surplus0, res0, 0.0
    a0 = ac[0]
    comp(assets, float(a0["book_value_eom"]) + float(a0["accrued_eom"]) + float(a0["cash_eom"]))
    for i, r in enumerate(cf):
        m = i + 1
        a = ac[m]
        P, D, S, E, C, A, Z = (float(r[k]) for k in ("premiums", "death_benefits", "surrenders", "expenses", "commissions", "annuity_payments",
                                                     "annuitization_av"))
        nii, g = float(a["net_investment_income"]), float(a["realized_gains"])
        effect = sum(float(r[k]) * sign for k, sign in (("ceded_premiums", -1), ("yrt_premiums", -1), ("ceded_death_benefits", 1),
                     ("ceded_surrenders", 1), ("ceded_annuity_payments", 1), ("ceded_annuitizations", 1), ("allowances", 1), ("modco_adjustment", 1)))
        eom = float(r["reserve_eom"]) - credit[("ALL", m)]
        pti = P + nii - D - S - E - C - (eom - bom) - A - Z + effect + g
        assets = assets + P + nii - D - S - E - C - A - Z + effect + g
        gains_total += abs(g)
        for want, k in ((nii, "investment_income"), (g, "realized_gains"), (pti, "pretax_income")):
            comp(want, float(isr[m][k]))
        cash = float(a["cash_eom"])
        bs = bsr[m]
        for want, k in ((assets, "assets"), (assets - eom, "capital_and_surplus"), (float(a["book_value_eom"]), "bonds_book"),
                        (float(a["accrued_eom"]), "accrued_interest"), (max(cash, 0), "cash"), (max(-cash, 0), "borrowings"),
                        (float(a["market_value_eom"]), "market_value")):
            comp(want, float(bs[k]))
        comp(assets, float(a["book_value_eom"]) + float(a["accrued_eom"]) + cash)
        bom = eom
    print(f"trading  {len(cf)} months, {len(rows(f'{out}/asset_trades.csv'))} trades, realized gains and losses {gains_total:.2f}, "
          f"end assets {assets:.2f}")

def par():
    """Participating lines (the par whole life and par endowment fixtures), on
    PV reserves and with no reserves: premiums gross of premium reductions;
    policyholder dividends = cash + premium reductions + credited to
    accumulations + accumulation interest + post-mortem; death benefits and
    surrenders less the accumulation payouts and post-mortem dividends; the
    accumulations a liability of their own, out of the reserves that hold
    them; investment income on reserves plus accumulations. The accumulation
    interest is not an aggregate column: it is rebuilt from the balance's
    roll-forward (closing = opening + credited + interest - payouts)."""
    global worst, checks
    def comp(want, got):
        global worst, checks
        for w, gv in zip(want, got):
            d = abs(w - gv); worst = max(worst, d); checks += 1
    cfg = MODEL
    for reserves in ("pv", "none"):
        tmp = mkdtemp()
        p = f"{tmp}/projection.yaml"
        open(f"{tmp}/wl_par.yaml", "w").write(f"format_version: 2\nextends: {cfg}/liability_assumptions_wl_par.yaml\n")
        open(p, "w").write("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"
                           f"  - {{name: wl_par, product: whole_life, inforce: {cfg}/modelpoints_wl_par.csv, "
                           f"inforce_layout: {cfg}/inforce/actuarigo_par.yaml, assumptions: {tmp}/wl_par.yaml}}\n"
                           f"  - {{name: endowment_par, product: endowment, inforce: {cfg}/modelpoints_endowment_par.csv, "
                           f"inforce_layout: {cfg}/inforce/actuarigo_par.yaml, assumptions: {cfg}/endowment_par.yaml}}\n")
        if reserves == "pv":
            write_with_reserve_method(p)
        subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-out", f"{tmp}/out", "-projection", p,
                        "-nonforfeiture", "none", "-financials", f"{cfg}/financials.yaml"]), cwd=root, check=True, capture_output=True)
        m, m1 = (1.05) ** (1 / 12) - 1, (1.05) ** (0.5 / 12) - 1
        # Opening accumulations by line and by plan code (policy_summary.csv, per policy).
        acc0 = defaultdict(float)
        for line in ("wl_par", "endowment_par"):
            for r in rows(f"{tmp}/out/{line}/policy_summary.csv"):
                a = float(r["opening_accumulations"]) * float(r["policy_count"])
                acc0[(f"{tmp}/out", line)] += a; acc0[(f"{tmp}/out", "ALL")] += a
                acc0[(f"{tmp}/out/{line}", r["plan_code"])] += a; acc0[(f"{tmp}/out/{line}", "ALL")] += a
        for out in (f"{tmp}/out", f"{tmp}/out/wl_par", f"{tmp}/out/endowment_par"):
            cf = defaultdict(list)
            for r in rows(f"{out}/aggregate_cashflows.csv"): cf[r["group"]].append(r)
            opening = {r["group"]: float(r["opening_reserve"]) for r in rows(f"{out}/aggregate_summary.csv")}
            isr = defaultdict(dict); bsr = defaultdict(dict)
            for r in rows(f"{out}/income_statement_monthly.csv"): isr[r["group"]][int(r["month"])] = r
            for r in rows(f"{out}/balance_sheet_monthly.csv"): bsr[r["group"]][int(r["month"])] = r
            for g, months in cf.items():
                A0 = acc0[(out, g)]
                held0 = A0 if reserves == "pv" else 0.0  # the accumulations the reserves hold
                res0 = opening[g] - held0
                assets, bom, abom = res0 + A0, res0, A0
                b0 = bsr[g][0]
                comp([assets, res0, res0 + A0, 0.0, A0], [float(b0[k]) for k in ("assets", "reserves", "total_liabilities", "capital_and_surplus", "dividend_accumulations")])
                for i, r in enumerate(months):
                    f = lambda k: float(r[k])
                    P, D, S, E, C, Ann = f("premiums"), f("death_benefits"), f("surrenders"), f("expenses"), f("commissions"), f("annuity_payments")
                    cash, red, toacc, pay, pm, aeom = (f(k) for k in ("dividends_cash", "premium_reductions", "dividends_to_accumulation",
                                                                       "accumulation_payouts", "post_mortem_dividends", "accumulations_eom"))
                    interest = aeom - abom - toacc + pay
                    held = aeom if reserves == "pv" else 0.0
                    eom = f("reserve_eom") - held
                    nii = (bom + abom) * m + (P - D - S - E - C - Ann - cash) * m1
                    div = cash + red + toacc + interest + pm
                    inc = eom - bom
                    pti = P + red + nii - div - (D + S - pay - pm) - E - C - inc - Ann
                    assets = assets + P + nii - D - S - E - C - Ann - cash
                    got = isr[g][i + 1]
                    comp([P + red, nii, div, D + S - pay - pm, inc, pti, f("terminal_dividends")],
                         [float(got[k]) for k in ("premiums", "investment_income", "policyholder_dividends")] +
                         [float(got["death_benefits"]) + float(got["surrenders"])] +
                         [float(got[k]) for k in ("increase_in_reserves", "pretax_income", "terminal_dividends")])
                    b = bsr[g][i + 1]
                    comp([assets, eom, aeom, eom + aeom, assets - eom - aeom],
                         [float(b[k]) for k in ("assets", "reserves", "dividend_accumulations", "total_liabilities", "capital_and_surplus")])
                    bom, abom = eom, aeom
            if out == f"{tmp}/out":
                n = len(cf["ALL"]); end = float(bsr["ALL"][n]["capital_and_surplus"])
        print(f"par/{reserves:4} {n} months, opening accumulations {acc0[(f'{tmp}/out', 'ALL')]:.2f}, end surplus {end:.2f}")

trading()

def loans():
    """Policy loan lines under both treatments (financials policy_loans):
    whole life on the pv_cash_flows reserve (which values the loans) and on
    the cash value reserve, and universal life on the account value reserve,
    every group. liability_offset carries the reserves less the balance of the
    lines whose reserve does not value the loans, with new loans less the
    netting as income; asset carries the reserves plus the balance of the
    line that does, and the balance as an asset earning the interest accrued,
    less the balance converted on extended term elections. NIER is earned
    on the reserves carried less the loan asset. Both give the same surplus."""
    global worst, checks
    td = MODEL
    tmp = mkdtemp()
    lines = [("wl_loans", "whole_life", "modelpoints_wl_loans.csv", "actuarigo_loans.yaml", "wl_loans.yaml", "pv_cash_flows"),
             ("wl_loans_cv", "whole_life", "modelpoints_wl_loans.csv", "actuarigo_loans.yaml", "wl_loans.yaml", "cash_value"),
             ("ul_loans", "ul", "modelpoints_ul_loans.csv", "actuarigo_ul_loans.yaml", "ul_loans.yaml", "account_value")]
    with open(f"{tmp}/projection.yaml", "w") as f:
        f.write("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n"
                f"scenarios: {{interest: {td}/interest_scenarios.yaml, run: 1}}\nlines_of_business:\n")  # the UL line's rates
        for name, prod, inf, lay, basis, res in lines:
            f.write(f"  - {{name: {name}, product: {prod}, inforce: {td}/{inf}, inforce_layout: {td}/inforce/{lay}, assumptions: {td}/{basis}, reserve_method: {res}}}\n")
    surplus = {}
    for treatment, fin in (("liability_offset", "financials.yaml"), ("asset", "financials_loans_asset.yaml")):
        out = f"{tmp}/{treatment}"
        subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{tmp}/projection.yaml", "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml",
                        "-financials", f"{td}/{fin}", "-out", out]), cwd=root, check=True, capture_output=True)
        cf = defaultdict(list)
        for r in rows(f"{out}/aggregate_cashflows.csv"): cf[r["group"]].append(r)
        summ = {r["group"]: r for r in rows(f"{out}/aggregate_summary.csv")}
        # The balance of the line whose reserve values the loans (pv_cash_flows): in its own
        # group (the company files group by line) and in ALL.
        # So is its write-off: the reserve released it already, so liability_offset shows only the rest
        # as loan_write_offs (0 for wl_loans, all of it for wl_loans_cv).
        inres, inres0, woin = defaultdict(lambda: defaultdict(float)), defaultdict(float), defaultdict(lambda: defaultdict(float))
        for r in rows(f"{out}/wl_loans/aggregate_cashflows.csv"):
            if r["group"] == "ALL":
                for g in ("wl_loans", "ALL"):
                    inres[g][int(r["month"])] += float(r["loan_balance_eom"])
                    woin[g][int(r["month"])] += float(r["loan_write_off"])
        for r in rows(f"{out}/wl_loans/aggregate_summary.csv"):
            if r["group"] == "ALL":
                inres0["wl_loans"] += float(r["opening_loan_balance"]); inres0["ALL"] += float(r["opening_loan_balance"])
        isr = {(r["group"], int(r["month"])): r for r in rows(f"{out}/income_statement_monthly.csv")}
        bsr = {(r["group"], int(r["month"])): r for r in rows(f"{out}/balance_sheet_monthly.csv")}
        m, m1 = 1.05 ** (1 / 12) - 1, 1.05 ** (0.5 / 12) - 1
        def comp(want, got):
            global worst, checks
            d = abs(want - got); worst = max(worst, d); checks += 1
        for g, months in cf.items():
            R0, B0 = float(summ[g]["opening_reserve"]), float(summ[g]["opening_loan_balance"])
            asset = treatment == "asset"
            bom = R0 + inres0[g] if asset else R0 - (B0 - inres0[g])
            pl_bom = B0 if asset else 0.0
            other = bom - pl_bom  # assets other than the loan (initial surplus 0)
            comp(bom, float(bsr[(g, 0)]["net_reserves"]))
            for i, r in enumerate(months):
                t = i + 1
                P, D, S, E, C, A = (float(r[k]) for k in ("premiums", "death_benefits", "surrenders", "expenses", "commissions", "annuity_payments"))
                new, net, bal = float(r["new_loans"]), float(r["loan_netting"]), float(r["loan_balance_eom"])
                interest, conv, wo = float(r["loan_interest_accrued"]), float(r["loan_paid_up_conversion"]), float(r["loan_write_off"])
                R, Bin = float(r["reserve_eom"]), inres[g][t]
                wo_off = wo if asset else wo - woin[g][t]  # the write-off loan_write_offs shows
                eom = R + Bin if asset else R - (bal - Bin)
                pl = bal if asset else 0.0
                lc = net - new
                nii = (bom - pl_bom) * m + (P - D - S - E - C - A + lc) * m1
                # a write-off is a loss under either treatment: under asset the fall in the loan asset; under
                # liability_offset the fall in the offset, inside the change in the reserves carried
                pti = P + nii - D - S - E - C - (eom - bom) - A + ((interest - conv - wo) if asset else lc)
                other += P + nii - D - S - E - C - A + lc
                st, bs = isr[(g, t)], bsr[(g, t)]
                for want, k in ((nii, "investment_income"), (pti, "pretax_income"), (interest if asset else 0.0, "policy_loan_interest"),
                                (0.0 if asset else lc, "policy_loan_cash_flows"), (conv if asset else 0.0, "policy_loans_to_paid_up"),
                                (wo_off, "loan_write_offs"), ((eom - bom) - (0.0 if asset else wo_off), "increase_in_reserves")):
                    comp(want, float(st[k]))
                for want, k in ((other + pl, "assets"), (eom, "net_reserves"), (eom, "total_liabilities"), (other + pl - eom, "capital_and_surplus"),
                                (pl, "policy_loans"), (0.0 if asset else bal - Bin, "loan_offset"), (eom + (0.0 if asset else bal - Bin), "reserves")):
                    comp(want, float(bs[k]))
                surplus.setdefault((g, t), []).append(other + pl - eom)
                bom, pl_bom = eom, pl
    for v in surplus.values():
        comp(v[0], v[1])  # the same surplus under both treatments
    allr = [r for r in rows(f"{tmp}/asset/balance_sheet_monthly.csv") if r["group"] == "ALL"]
    print(f"loans    both treatments, {len(surplus)} group-months, opening loan asset {float(allr[0]['policy_loans']):.2f}, "
          f"surplus after 10 years {surplus[('ALL', 120)][0]:.2f}")

par()
loans()
# Inputs are read from CSVs rounded to 6 decimals and assets accumulate over
# 600 months, so agreement is to rounding (about 1e-4 dollars), not 1e-12.
print(f"{checks} statement values checked; max absolute difference vs Go: ${worst:.6f}")
TOL = 1e-4  # dollars, absolute
if not worst < TOL:
    print(f"FAIL statements do not agree to rounding: max absolute difference ${worst:.6f} (tolerance ${TOL:g})")
    sys.exit(1)
