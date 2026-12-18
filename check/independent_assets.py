"""Independent check of the asset portfolio with trading (assets/).

Runs the engine for 20 years on a whole life line and an FDA line on the
asset trading curves (their in-force, layouts and assumptions from the model
folder, check/_lib/model.py; the FDA basis is
fda_trading_scenarios.yaml), in scenario 2, with statements on each trading
asset portfolio of the trading asset model (testdata/asset_models/trading.yaml),
read from testdata/ (testdata/financials_assets_trading.yaml with strategy
assets_trading: invest_new_money; testdata/financials_assets_mix.yaml with
assets_mix: target_mix), then
rebuilds
scenario_2/asset_cashflows.csv and asset_trades.csv month by month from the
holdings, templates, spread table, scenario curve and the liability cash
flows (the company's net_cash_flow in aggregate_cashflows.csv), using the
method as written in assets/*.go's comments, and compares every value. It
also recomputes alm_metrics.csv at two year-ends from the rebuilt holdings.

A third run, testdata/financials_assets_external.yaml (assets_external), is the fixed
allocation portfolio with two external assets (assets/external.go): RMBS1
with a cash flow path per scenario (scenario 2's here), PP1 with one path
and apply_defaults. It rebuilds their accruals, book yields, market spreads
(on scenario 1) and monthly book value, accrued interest, market value and
income from external_cashflows.csv, inside the same portfolio rebuild (they
are never sold), and compares their rows in asset_holdings_eoy.csv and the
external columns of alm_metrics.csv as well.

A fourth run (horizon) is the invest-new-money portfolio again with
lapse_at_horizon: true added to both lines' bases (extended): every policy
left lapses at the end of the last month. The portfolio is rebuilt the same
way from that run's liability cash flows, and its last month's liability cash
flow must be the trading run's less the payment at the horizon (the rise in
the last month's surrenders), every earlier month's the same.

Usage, from the repo root: python3 check/independent_assets.py ."""
import math, os, subprocess, sys
from _lib.scratch import mkdtemp  # noqa: E402
import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths, write_with_reserve_method  # noqa: E402
from _lib.assets import (Curve, add_months, alm_metrics, date, month_of, read_curves, rows,  # noqa: E402
                         solve_decreasing, spread_at)
root, MODEL = model_paths()
TD = MODEL
SCENARIO = 2
YEARS = 20


from _lib.asset_projection_raw import Bond, Ext, Holding, converted, load, rebuild, flows_of, stream_of, alm

# ---------------------------------------------------------------- run and compare

# Each run's portfolio and strategy in the trading asset model (testdata/asset_models/trading.yaml,
# converted from the old single asset files by actuarigo upgrade, TD1c).
ASSET_MODEL = f"{TD}/asset_models/trading.yaml"
PICK = {"trading": ("asset_inforce_rated", "assets_trading"), "mix": ("asset_inforce_rated", "assets_mix"),
        "external": ("asset_inforce_external", "assets_external"), "horizon": ("asset_inforce_rated", "assets_trading")}


def run(fin, pick, horizon=False):
    tmp = mkdtemp()
    proj = f"{tmp}/projection.yaml"
    cfg = MODEL
    wl, fda = f"{cfg}/liability_assumptions_wl.yaml", f"{cfg}/fda_trading_scenarios.yaml"
    # The whole life basis elects no reduced paid-up: the run has no nonforfeiture basis to buy it.
    open(f"{tmp}/wl_no_rpu.yaml", "w").write(f"format_version: 2\nextends: {wl}\nrpu_election: 0\n")
    wl = f"{tmp}/wl_no_rpu.yaml"
    if horizon:  # every policy left lapses at the end of the last month (the bases extended)
        for name in ("wl", "fda"):
            open(f"{tmp}/{name}.yaml", "w").write(f"format_version: 2\nextends: {wl if name == 'wl' else fda}\nlapse_at_horizon: true\n")
        wl, fda = f"{tmp}/wl.yaml", f"{tmp}/fda.yaml"
    open(proj, "w").write(
        f"valuation_date: 2026-01-31\nhorizon_years: {YEARS}\ntime_step: monthly\nextends: {ASSET_MODEL}\nlines_of_business:\n"
        f"  - {{name: whole_life, product: whole_life, inforce: {cfg}/modelpoints_wl.csv, inforce_layout: {cfg}/inforce/actuarigo_standard.yaml, "
        f"assumptions: {wl}}}\n"
        f"  - {{name: fda_3, product: fda, inforce: {cfg}/modelpoints_fda.csv, inforce_layout: {cfg}/inforce/actuarigo_fda.yaml, "
        f"assumptions: {fda}}}\n")
    subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", write_with_reserve_method(proj), "-nonforfeiture", "none",
                    "-financials", fin, "-portfolios", pick[0], "-strategy", pick[1], "-scenarios", str(SCENARIO), "-out", f"{tmp}/out"]),
                   cwd=root, check=True, capture_output=True)
    return f"{tmp}/out/scenario_{SCENARIO}"


worst, checks = 0.0, 0
TOL = 1e-6  # relative difference (to 1)


def published_examples():
    """Reference figures outside the engine's conventions (assets/published_test.go), on this
    script's own Bond and Curve: a 10y 6% semiannual bond at an 8% bond-equivalent yield is
    86.4097 per 100 (on a zero curve at 1.04^2 - 1); the ALM review's 5y quarterly floater at a
    1.00% spread has a margin of 0.9092% with its resets at forwards."""
    zero = Curve([("1y", 12, None)], [0], [[0.0]])
    b = Bond()
    b.floating, b.freq, b.step, b.coupons, b.period = False, 2, 6, list(range(6, 121, 6)), [0.06] * 20
    price = b.dirty(0, 1.04 ** 2 - 1, 100, zero)
    assert abs(price - 86.4097) < 5e-5, f"FAIL price at an 8% bond-equivalent yield: {price}, want 86.4097"
    tn = [("3m", 3, None), ("1y", 12, None), ("5y", 60, None), ("10y", 120, None), ("30y", 360, None)]
    cv = Curve(tn, [0], [[0.030, 0.033, 0.040, 0.045, 0.050]])
    d = [(1 + cv.rate(0, m) + 0.01) ** (-m / 12) for m in range(3, 61, 3)]
    fd = sum(cv.forward(0, m - 3, 3) * dk for m, dk in zip(range(3, 61, 3), d))
    margin = (4 * (1 - d[-1]) - fd) / sum(d)
    assert abs(margin - 0.009092) < 0.0002, f"FAIL floater margin at forwards: {margin}, want 0.9092%"
    print(f"published examples: price {price:.4f} per 100, floater margin {100 * margin:.4f}%")


published_examples()


def comp(want, got, what):
    global worst, checks
    d = abs(want - got) / max(1.0, abs(want))
    checks += 1
    if d > worst:
        worst = d
    if not d < TOL:
        print(f"FAIL {what}: Go {got}, rebuilt {want}, relative difference {d:.2e} (tolerance {TOL:g})")
        sys.exit(1)


outs = {}
for name in ("trading", "mix", "external", "horizon"):
    fin = f"{TD}/financials_assets_{'trading' if name == 'horizon' else name}.yaml"
    out = outs[name] = run(fin, PICK[name], horizon=name == "horizon")
    res, trades, snaps, ext_rows = rebuild(fin, out, asset=converted(ASSET_MODEL, *PICK[name]))
    got = rows(f"{out}/asset_cashflows.csv")
    assert len(got) == len(res) + 1
    for r, g in zip(res, got[1:]):
        for k, v in r.items():
            comp(v, float(g[k]), f"{name} month {g['month']} {k}")
    gt = rows(f"{out}/asset_trades.csv")
    assert len(gt) == len(trades), f"{name}: {len(gt)} trades in Go, {len(trades)} rebuilt"
    for w, g in zip(trades, gt):
        for k in ("month", "kind", "holding", "template", "reason"):
            assert str(w[k]) == g[k], f"{name}: trade {k} {g[k]} vs {w[k]}"
        for k in ("par", "price", "book_value", "accrued_interest", "proceeds", "realized_gain", "costs"):
            comp(w[k], float(g[k]), f"{name} trade {g['holding']} {k}")
    ga = {int(r["month"]): r for r in rows(f"{out}/alm_metrics.csv")}
    for t, want in snaps.items():
        for k, v in want.items():
            comp(v, float(ga[t][k]), f"{name} alm month {t} {k}")
    if name == "external":
        # December year-ends (the file also has the valuation date and the last month).
        held = {(int(r["month"]), r["asset_id"]): r for r in rows(f"{out}/asset_holdings_eoy.csv")
                if r["source"] == "external" and int(r["month"]) % 12 == 11}
        assert set(held) == set(ext_rows), f"external holdings: Go {sorted(held)}, rebuilt {sorted(ext_rows)}"
        for key, want in ext_rows.items():
            for k, v in want.items():
                comp(v, float(held[key][k]), f"{name} {key[1]} month {key[0]} {k}")
        assert not any(tr["holding"] in ("RMBS1", "PP1") for tr in trades), "an external asset was traded"
    kinds = {}
    for tr in trades:
        kinds[(tr["kind"], tr["reason"])] = kinds.get((tr["kind"], tr["reason"]), 0) + 1
    print(f"{name:8} scenario {SCENARIO}: {len(res)} months, trades {dict(sorted(kinds.items()))}, "
          f"end book {res[-1]['book_value_eom']:.0f}, end cash {res[-1]['cash_eom']:.0f}")
# The lapse at the horizon reaches the portfolio as liability cash flow in the last month only.
off, on = ([r for r in rows(f"{outs[k]}/aggregate_cashflows.csv") if r["group"] == "ALL"] for k in ("trading", "horizon"))
for t, (a, b) in enumerate(zip(off, on)):
    paid = float(b["surrenders"]) - float(a["surrenders"]) if t == len(on) - 1 else 0.0
    comp(float(a["net_cash_flow"]) - paid, float(b["net_cash_flow"]), f"horizon month {t + 1} liability cash flow")
    if t == len(on) - 1:
        if not paid > 0:
            print("FAIL horizon: no payment at the horizon in the last month's surrenders")
            sys.exit(1)
        lc = float(rows(f"{outs['horizon']}/asset_cashflows.csv")[-1]["liability_cash_flow"])
        comp(float(b["net_cash_flow"]), lc, "horizon last month: the portfolio's liability cash flow")
        print(f"horizon: {paid:.2f} paid at the horizon, in the portfolio's last liability cash flow ({lc:.2f})")
print(f"{checks} values compared, worst relative difference {worst:.2e}")
print("all agree")
