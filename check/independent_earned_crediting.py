"""Independent check of crediting on the asset pool's earned rate (SPEC_1).

Runs the engine on testdata/earned_portfolio (an FIA and an IUL line on
earned_rate: portfolio, the starter ALM pool) with an FDA line added on a
renewal on the earned rate (testdata/liability_assumptions_fda.yaml with its
crediting block replaced: renewal {earned_rate: portfolio, spread: -0.01},
a declared stub of 0.04), in two scenarios (scenario 2 falling), then, for
each scenario, rebuilds the earned rate path crediting reads from that
scenario's asset_cashflows.csv, with no code shared with the engine:

  path[0] = the pool's book yield at the valuation date (not in the output,
            and read by no policy here: a stub is declared, never the earned
            rate)
  path[t] = (1 + income_t / base_t)^12 - 1, t >= 1, where
            base_t   = book_value_eom + accrued_eom + max(cash_eom, 0) of month t-1
                       (row 0 is the valuation date), cash in the base whether or
                       not it earns, negative cash not in it;
            income_t = net_investment_income + realised_gains of month t (net,
                       the default), or interest_income + amortization +
                       cash_interest - borrowing_cost (gross).

asset_cashflows.csv's own earned_rate column keeps its older definition (net
investment income over book value and accrued interest, plus signed cash when
cash earns) and is not what crediting reads.

It then checks, at each reset (a policy anniversary: a time index t with
duration_0 + t a multiple of 12, where duration_0 is the policy months
completed at the projection start; the check also requires the output's
policy_year to change exactly there):

  the FDA (SP7_M60_A, renewal on the earned rate, spread -1%, floor 0,
  ceiling 20%): its credited rate = min(0.20, max(0, path[t] - 0.01)), and
  its declared stub, 0.04, before its first reset;
  the FIA's fixed strategy (JUST_ISSUED_M60, earned_rate: portfolio, target
  spread 1%, no floor, ceiling 20% by default) and the IUL's (JUST_ISSUED_F40,
  the same with floor 2%): its declared rate = min(0.20, max(floor,
  path[t] - 0.01)).

JUST_ISSUED_M60 and JUST_ISSUED_F40 are issued on the valuation date, a
month end, so they have completed one policy month at the projection start
(projection.ValuationDuration): their anniversaries fall at t = 11, 23, ...

With structure (VB01_4e) the same run is made again with the FIA in a
standalone trust block on its own high-yield portfolio (tr07) and the IUL and
FDA in the general block on the starter pool: each line's path is rebuilt from
its own segment's file, assets/<segment>/asset_cashflows.csv, and checked the
same way; the two segments' paths must be apart (the FIA does not read the
blend), and the company's asset_cashflows.csv must be the two segments' summed
(to the printed precision).

The engine settles the path to within 1bp (a month's rate may move up to
0.0001 between the last two passes, and the kept results read the pass
before's path), so the tolerance is 0.0001. Scalar is 1 (the default).

Usage, from the repo root: python3 check/independent_earned_crediting.py ."""
import csv, math, os, re, shutil, subprocess, sys, tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
td = MODEL
src = f"{td}/earned_portfolio"
TOL = 1e-4
FDA_ID, FDA_DUR = "SP7_M60_A", 35  # policy year 4 starts at time index 1
FIA_ID, FIA_DUR = "JUST_ISSUED_M60", 1  # issued on the valuation date: one month completed
IUL_ID, IUL_DUR, IUL_FLOOR = "JUST_ISSUED_F40", 1, 0.02
SPREAD, CEILING = -0.01, 0.20
FDA_STUB = 0.04
FDA_CREDITING = f"  crediting:\n    stub: {{rate: {FDA_STUB}}}\n    renewal: {{earned_rate: portfolio, spread: -0.01}}\n    guarantee_months: 12\n    floor: 0.0\n    ceiling: 0.20\n"
SCENARIO_2 = "2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0100,0.0120,0.0150,0.0180,0.0200\n"

failures = []


def fail(msg):
    failures.append(msg)
    print("FAIL", msg)


def rows(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


def col(rs, name):
    return [float(r[name]) for r in rs]


def build(tmp):
    d = f"{tmp}/model"
    shutil.copytree(src, d)
    for dirpath, _, files in os.walk(d):
        for f in files:
            if f.endswith(".yaml"):
                p = os.path.join(dirpath, f)
                s = open(p).read().replace("../../tables/", f"{root}/tables/")
                open(p, "w").write(s)
    with open(f"{d}/assets/interest_scenarios.csv", "a") as f:
        f.write(SCENARIO_2)
    basis = open(f"{td}/liability_assumptions_fda.yaml").read()
    start, end = basis.index("  crediting:"), basis.index("  contract:")
    basis = basis[:start] + FDA_CREDITING + basis[end:]
    basis = re.sub(r"(?m)^  (interest_scenarios|scenario):.*\n", "", basis).replace("../tables/", f"{root}/tables/")
    open(f"{d}/fda.yaml", "w").write(basis)
    proj = open(f"{d}/projection.yaml").read().replace("\nasset_portfolios:",
        f"\n  - name: fda\n    product: fda\n    inforce: {td}/modelpoints_fda.csv\n    inforce_layout: {td}/inforce/actuarigo_fda.yaml\n"
        f"    assumptions: fda.yaml\n    reserves: reserves.yaml\n\nasset_portfolios:", 1)
    open(f"{d}/projection.yaml", "w").write(proj)
    return d


TR07 = """asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate
H1,fixed,120000,120000,121000,0.0900,2,2034-06-30,,,BB,
H2,fixed,60000,60000,60500,0.0950,2,2032-12-31,,,BB,
"""
BLOCKS = """format_version: 1
blocks:
  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [fia_none, iul, fda]}
  - {name: deal7, entity: company, fungibility: standalone, segment: tr07, lines: [fia]}
"""
SEGMENTS = """format_version: 1
segments:
  - {name: general, entity: company, portfolios: [starter]}
  - {name: tr07, entity: company, portfolios: [tr07], opening_cash: 10000}
"""


GENERAL_SCALE = 2.6419360798


def build_structured(d):
    """The model of build with structure: projection_structured.yaml."""
    open(f"{d}/assets/tr07.csv", "w").write(TR07)
    proj = open(f"{d}/projection.yaml").read().replace("\nasset_strategies:",
        "\n  - name: tr07\n    assumptions: assets/portfolio_assumptions.yaml\n    classes:\n"
        "      - {name: tr07, file: assets/tr07.csv, layout: formats/assets/starter_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}\n"
        "\nasset_strategies:", 1)
    proj += "\nstructure: {blocks: blocks.yaml, segments: segments.yaml}\n"
    # A standalone segment refuses opening_assets.scale_to (VB01_11f): the
    # structured run takes scale_to: none, with the starter holdings sized
    # as scale_to sized them for the general segment (x 2.6419360798, the
    # factor the run logged before VB01_11f).
    rows_in = open(f"{d}/assets/holdings.csv").read().strip().split("\n")
    sized = [rows_in[0]]
    for r in rows_in[1:]:
        cells = r.split(",")
        for k in (2, 3, 4):  # par, book_value, market_value
            cells[k] = f"{float(cells[k]) * GENERAL_SCALE:.2f}"
        sized.append(",".join(cells))
    open(f"{d}/assets/holdings_structured.csv", "w").write("\n".join(sized) + "\n")
    proj = proj.replace("{file: assets/holdings.csv,", "{file: assets/holdings_structured.csv,", 1)
    fin = open(f"{d}/financials.yaml").read()
    if "{scale_to: liabilities_plus_surplus}" not in fin:
        sys.exit("the fixture's financials.yaml no longer scales to liabilities_plus_surplus")
    open(f"{d}/financials_structured.yaml", "w").write(fin.replace("{scale_to: liabilities_plus_surplus}", "{scale_to: none}"))
    open(f"{d}/projection_structured.yaml", "w").write(proj)
    open(f"{d}/blocks.yaml", "w").write(BLOCKS.replace("fia_none, ", ""))
    open(f"{d}/segments.yaml", "w").write(SEGMENTS)
    return f"{d}/projection_structured.yaml"


def path_of(acf, gross=False):
    book, acc, cash = col(acf, "book_value_eom"), col(acf, "accrued_eom"), col(acf, "cash_eom")
    if gross:
        inc = [a + b + c - e for a, b, c, e in zip(col(acf, "interest_income"), col(acf, "amortization"), col(acf, "cash_interest"), col(acf, "borrowing_cost"))]
    else:
        inc = [a + b for a, b in zip(col(acf, "net_investment_income"), col(acf, "realised_gains"))]
    out = [None] * len(inc)
    for t in range(1, len(inc)):
        base = book[t - 1] + acc[t - 1] + max(cash[t - 1], 0.0)
        out[t] = (1 + inc[t] / base) ** 12 - 1 if base > 0 else None
    return out


def check_resets(what, credited, path, dur0, floor, years):
    n = 0
    for t in range(1, len(years)):
        if (years[t] != years[t - 1]) != ((dur0 + t) % 12 == 0):
            fail(f"{what}: time index {t}: policy year {years[t - 1]} to {years[t]}, but duration {dur0} puts "
                 f"{'no ' if (dur0 + t) % 12 else ''}anniversary there")
    for t in range(1, min(len(credited), len(path))):
        if (dur0 + t) % 12 or path[t] is None:
            continue
        want = min(CEILING, max(floor, path[t] + SPREAD))
        n += 1
        if abs(credited[t] - want) > TOL:
            fail(f"{what}: time index {t}: credited {credited[t]:.8f}, want {want:.8f} (path {path[t]:.8f})")
    if n == 0:
        fail(f"{what}: no reset checked")
    return n


def main():
    with tempfile.TemporaryDirectory() as tmp:
        d = build(tmp)
        out = f"{tmp}/out"
        p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", f"{d}/projection.yaml", "-financials", f"{d}/financials.yaml",
                            "-reserves", "none", "-nonforfeiture", "none", "-strategy", "starter_fixed", "-scenarios", "1,2",
                            "-detail", f"{FDA_ID},{FIA_ID},{IUL_ID}", "-out", out]), cwd=root, capture_output=True, text=True)
        if p.returncode:
            sys.exit(f"the engine failed:\n{p.stderr}")
        checked = 0
        for sc in (1, 2):
            sd = f"{out}/scenario_{sc}"
            if not os.path.isdir(sd):
                fail(f"scenario {sc}: no results folder")
                continue
            path = path_of(rows(f"{sd}/asset_cashflows.csv"))
            fdar = rows(f"{sd}/fda/{FDA_ID}_cashflows.csv")
            fiar = rows(f"{sd}/fia/{FIA_ID}_cashflows.csv")
            iulr = rows(f"{sd}/iul/{IUL_ID}_cashflows.csv")
            fda = col(fdar, "credited_rate")
            checked += check_resets(f"scenario {sc} FDA {FDA_ID}", fda, path, FDA_DUR, 0.0, col(fdar, "policy_year"))
            checked += check_resets(f"scenario {sc} FIA {FIA_ID} FIXED", col(fiar, "credited_rate_FIXED"), path, FIA_DUR, 0.0, col(fiar, "policy_year"))
            checked += check_resets(f"scenario {sc} IUL {IUL_ID} FIXED", col(iulr, "credited_rate_FIXED"), path, IUL_DUR, IUL_FLOOR, col(iulr, "policy_year"))
            # Month 1: the FDA is part-way through its period, on its declared stub.
            if abs(fda[0] - FDA_STUB) > 1e-12:
                fail(f"scenario {sc} FDA month 1: credited {fda[0]:.8f}, want the stub {FDA_STUB}")
        print(f"checked {checked} resets in 2 scenarios")

        # With structure: each line credits off its own segment.
        ps = build_structured(d)
        out2 = f"{tmp}/out_structured"
        p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", ps, "-financials", f"{d}/financials_structured.yaml",
                            "-reserves", "none", "-nonforfeiture", "none", "-strategy", "starter_fixed", "-scenarios", "1,2",
                            "-detail", f"{FDA_ID},{FIA_ID},{IUL_ID}", "-out", out2]), cwd=root, capture_output=True, text=True)
        if p.returncode:
            sys.exit(f"the engine failed on the structured model:\n{p.stderr}")
        checked = 0
        for sc in (1, 2):
            sd = f"{out2}/scenario_{sc}"
            general = rows(f"{sd}/assets/general/asset_cashflows.csv")
            trust = rows(f"{sd}/assets/tr07/asset_cashflows.csv")
            company = rows(f"{sd}/asset_cashflows.csv")
            for name in ("book_value_eom", "cash_eom", "net_investment_income", "realised_gains", "liability_cash_flow"):
                for t, (c, g, r) in enumerate(zip(col(company, name), col(general, name), col(trust, name))):
                    if abs(c - (g + r)) > 2e-6:
                        fail(f"structured scenario {sc} {name} month {t}: company {c}, segments' sum {g + r}")
                        break
            gp, tp = path_of(general), path_of(trust)
            fdar = rows(f"{sd}/fda/{FDA_ID}_cashflows.csv")
            fiar = rows(f"{sd}/fia/{FIA_ID}_cashflows.csv")
            iulr = rows(f"{sd}/iul/{IUL_ID}_cashflows.csv")
            checked += check_resets(f"structured scenario {sc} FDA {FDA_ID} (general)", col(fdar, "credited_rate"), gp, FDA_DUR, 0.0, col(fdar, "policy_year"))
            checked += check_resets(f"structured scenario {sc} FIA {FIA_ID} FIXED (tr07)", col(fiar, "credited_rate_FIXED"), tp, FIA_DUR, 0.0, col(fiar, "policy_year"))
            checked += check_resets(f"structured scenario {sc} IUL {IUL_ID} FIXED (general)", col(iulr, "credited_rate_FIXED"), gp, IUL_DUR, IUL_FLOOR, col(iulr, "policy_year"))
            apart = [t for t in range(12, 60) if gp[t] is not None and tp[t] is not None and tp[t] > gp[t] + 0.01]
            if not apart:
                fail(f"structured scenario {sc}: the trust's and the general segment's paths are not apart: the FIA would read the blend")
        print(f"checked {checked} resets in 2 scenarios with structure (two segments)")
    if failures:
        print(f"FAIL: {len(failures)} differences")
        sys.exit(1)
    print("PASS")


main()
