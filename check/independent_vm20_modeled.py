"""VM-20 modeled-reserve checks on a supplementary one-policy raw fixture.

The small fixture recomputes one-year WL projected cash flows and their
earned-rate present value, the SR's Treasury discount and CTE70, the 16-scenario SET ratio
and benefit denominator, and All Other DET net/gross premiums. It also checks
the complete policy inventory, exclusion threshold and active excluded-asset
amounts of the shipped 15-year close (VM-20 2026 sections 4, 5, 6, 7, 9).
The 11 original full-close reserve amounts remain unverified. A second small
case uses nonzero VM-20 Table A and F/G/H/I default/spread costs, plus a
$5,000 additional amount and $20 PIMR, to compare the adjusted minimum.
The small cases do not cover nonzero reinsurance differences, reinvestment,
a nonzero SET ratio or a binding lower collar boundary.
VM-20 6.B.5.d mortality is not built; a passing DET arithmetic comparison
does not confer a regulatory exclusion.
These calculations have not been vetted. Do not rely on them for valuation reporting.

Usage: python3 check/independent_vm20_modeled.py ROOT [MODEL]
For output mutation probes only, AUDIT2_S3_RESULT_DIR points at a copied
period result folder and skips the engine run.
"""

import csv
import datetime as dt
import math
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

import yaml

sys.path.insert(0, str(Path(__file__).resolve().parent))
from _lib.model import paths  # noqa: E402
from _lib.vm20_raw import (read_csv, load_yaml, mortality_table, q_at,
                          valuation_rate, traditional_counts)  # noqa: E402
from _lib.vm20_assumptions import finite, default_components  # noqa: E402
from _lib.whole_life_raw import project as whole_life_project  # noqa: E402
from _lib.netpremium import crvm_annual  # noqa: E402


def fail(message):
    raise ValueError(message)


def number(raw, label):
    try:
        return finite(raw)
    except (TypeError, ValueError) as exc:
        fail(f"{label}: {exc}")


def output_scalar(path, name):
    doc = yaml.safe_load(path.read_text())
    matches = [row for row in doc.get("scalars", []) if row["name"] == name]
    if len(matches) != 1:
        fail(f"{path}: expected one {name}, got {len(matches)}")
    return number(matches[0]["value"], f"{path}:{name}")


def result_folder(root, model):
    override = os.environ.get("AUDIT2_S3_RESULT_DIR")
    if override:
        return Path(override), None
    tmp = Path(tempfile.mkdtemp(prefix="audit2-s3-", dir=os.environ.get("TMPDIR")))
    fixture = copy_fixture(root, model, tmp)
    run_period(root, tmp, fixture, tmp / "testdata/reporting/market/goes_sets.yaml")
    return fixture / "closes" / "2026-01-31.tmp", tmp


def copy_fixture(root, model, tmp):
    (tmp / "testdata" / "reporting").mkdir(parents=True)
    for item in (model).iterdir():
        if item.name != "reporting":
            (tmp / "testdata" / item.name).symlink_to(item, target_is_directory=item.is_dir())
    for item in (model / "reporting").iterdir():
        if item.name != "vm20":
            (tmp / "testdata" / "reporting" / item.name).symlink_to(item, target_is_directory=item.is_dir())
    shutil.copytree(model / "reporting" / "vm20", tmp / "testdata" / "reporting" / "vm20")
    tables = model.parent / "tables"
    if not tables.is_dir():
        fail(f"MODEL has no companion tables folder: {tables}")
    (tmp / "tables").symlink_to(tables, target_is_directory=True)
    return tmp / "testdata" / "reporting" / "vm20"


def run_period(root, tmp, fixture, market):
    binary = os.environ.get("ACTUARIGO_BIN", "")
    cmd = [binary] if binary else ["go", "run", "./cmd/actuarigo"]
    for args in (
        ["period", "new", "-model", str(fixture / "projection.yaml"), "-date", "2026-01-31",
         "-input", f"market={market}"],
        ["period", "run", "-model", str(fixture / "projection.yaml"), "-date", "2026-01-31"],
    ):
        with (tmp / "engine.log").open("a") as log:
            proc = subprocess.run(cmd + args, cwd=root, stdout=log, stderr=subprocess.STDOUT,
                                  env={**os.environ, "TMPDIR": str(tmp)}, check=False)
        if proc.returncode:
            fail(f"period {' '.join(args[:2])} exited {proc.returncode}: {tmp / 'engine.log'}")


def mini_folder(root, model, run_set, cost=False):
    """Construct the explicit one-policy fixture in an isolated model tree."""
    tmp = Path(tempfile.mkdtemp(prefix="audit2-s3-mini-", dir=os.environ.get("TMPDIR")))
    fixture = copy_fixture(root, model, tmp)
    raw = root / "testdata" / "audit2_s3"
    for name in ("mini_wl.csv", "mini_holding.csv", "flat_market.yaml",
                 "flat_exclusion_20261130.csv", "flat_stochastic_20261130.csv"):
        shutil.copy2(raw / name, fixture / name)
    if cost:
        for name in ("mini_asset_rules.yaml", "mini_table_a.csv", "mini_f_g.csv", "mini_h_i.csv"):
            shutil.copy2(raw / name, fixture / name)
    recipe = load_yaml(raw / "mini.yaml")
    project = load_yaml(fixture / "projection.yaml")
    project["horizon_years"] = recipe["horizon_years"]
    project["lines_of_business"] = [line for line in project["lines_of_business"] if line["name"] == recipe["line"]]
    project["lines_of_business"][0]["inforce"] = "mini_wl.csv"
    project["asset_portfolios"] = [p for p in project["asset_portfolios"] if p["name"] == recipe["portfolio"]]
    project["asset_portfolios"][0]["classes"][0]["file"] = "mini_holding.csv"
    project["asset_strategies"] = []
    project["structure"] = {"entities": "entities.yaml", "blocks": "mini_blocks.yaml", "segments": "mini_segments.yaml"}
    (fixture / "projection.yaml").write_text(yaml.safe_dump(project, sort_keys=False))
    (fixture / "mini_blocks.yaml").write_text(
        "format_version: 1\nblocks:\n  - {name: wb, entity: co, fungibility: standalone, segment: s_w, lines: [vm20_wl]}\n")
    (fixture / "mini_segments.yaml").write_text(
        f"format_version: 1\nsegments:\n  - {{name: s_w, entity: co, portfolios: [p_w], opening_cash: {recipe['opening_cash']}}}\n")
    val = load_yaml(fixture / "valuation.yaml")
    val["horizon_years"] = recipe["horizon_years"]
    val["us_stat"]["vm20"].pop("prudent_estimate")
    val["us_stat"]["vm20"].pop("asset_rules")
    if cost:
        val["us_stat"]["vm20"]["asset_rules"] = "mini_asset_rules.yaml"
        val["us_stat"]["vm20"]["amounts"] = [{"group": "wb/all_other",
                                                   "additional_amount": recipe["additional_amount"],
                                                   "pimr": recipe["pimr"]}]
    val["us_stat"]["vm20"]["elections"] = {"run_set": run_set}
    (fixture / "valuation.yaml").write_text(yaml.safe_dump(val, sort_keys=False))
    run_period(root, tmp, fixture, fixture / "flat_market.yaml")
    return fixture / "closes" / "2026-01-31.tmp", tmp


def check_mini(root, model, results, run_set, cost=False):
    """Direct prospective cash-flow PV and 7.D/5.D collar arithmetic."""
    raw = root / "testdata" / "audit2_s3"
    row = read_csv(raw / "mini_wl.csv")[0]
    bond = read_csv(raw / "mini_holding.csv")[0]
    recipe = load_yaml(raw / "mini.yaml")
    basis_path = model / "liability_assumptions_wl.yaml"
    basis = load_yaml(basis_path)
    original_project = load_yaml(model / "reporting/vm20/projection.yaml")
    timing = number(original_project["cash_flow_timing"], "cash-flow timing")
    if timing != .5 or recipe["horizon_years"] != 1:
        fail("mini timing/horizon changed beyond the direct-sum case")
    # The close names no nonforfeiture basis. Its cash surrender amount is
    # consequently zero; supply that explicit absence to the raw WL helper.
    basis["cash_values"] = {"pct_of_face": {"interpolate": True, "by_policy_year": [0, 0]}}
    nf = {"fractional_ages": "udd", "include_face_growth": True,
          "issue_age_adjustment": 0, "cash_values_from_policy_month": 0}
    flows, _ = whole_life_project(row, basis, basis_path, nf, basis_path, 12, timing, False)
    net = math.fsum(flow["_net"] for flow in flows)
    deaths = math.fsum(flow["death_benefits"] for flow in flows)
    A = number(recipe["opening_cash"], "opening cash") + number(bond["book_value"], "bond book")
    if bond["coupon_type"] != "fixed" or number(bond["coupon_rate"], "bond coupon") != 0:
        fail("mini fixture bond no longer has zero coupon")
    if not (number(bond["par"], "bond par") == number(bond["book_value"], "bond book") == number(bond["market_value"], "bond market")):
        fail("mini bond is no longer at par, book and market")
    if bond["maturity_date"] != "2027-01-31" or bond["spread"] or bond["default_rate"]:
        fail("mini fixture bond maturity/spread/default changed")
    asset_class = load_yaml(model / "reporting/ebs/assets/class_assumptions.yaml")
    if number(asset_class["investment_expense"], "investment expense") != 0 or number(asset_class["defaults"]["rate"], "asset default") != 0:
        fail("mini asset class has nonzero expense or default")
    if max(math.fsum(flow["_net"] for flow in flows[:m]) for m in range(1, 13)) >= number(recipe["opening_cash"], "cash"):
        fail("mini fixture would sell a bond before its scheduled maturity")
    annual_cost = 0.0
    if cost:
        if bond["rating"] != "AA":
            fail("nonzero-cost mini case needs the raw AA/PBR3 bond")
        def table_value(name, column):
            matches = [r for r in read_csv(raw / name)
                       if r["rating"] == "PBR3" and number(r["wal_at_valuation"], "WAL") == 1]
            if len(matches) != 1:
                fail(f"{name}: expected one PBR3 WAL 1 row")
            return number(matches[0][column], f"{name}:{column}")
        a = table_value("mini_table_a.csv", "rate")
        f = table_value("mini_f_g.csv", "spread")
        h = table_value("mini_h_i.csv", "spread")
        baseline, spread_cost, maximum = default_components(a, f, h, 0, year=1, starting_asset=True)
        annual_cost = baseline + spread_cost + maximum
        if not annual_cost > 0:
            fail("nonzero-cost mini tables produced no cost")
        overlay = load_yaml(raw / "mini_asset_rules.yaml")
        if overlay["replace"]["defaults"]["method"] != "vm20" or overlay["replace"]["spreads"]["method"] != "vm20":
            fail("mini asset rules no longer select VM-20 costs and spreads")
    # All assets are accepted at the stated fixture scale. The bond is
    # carried at par, receives no coupons, and pays its remaining principal
    # at the end. Each month's par decrement is its sole investment loss,
    # so the bond's book value falls by the same factor each month. Cash
    # earns zero. VM-20 7.H.2's net asset earned rate is the month's net
    # investment earnings over the invested assets, cash included: the
    # bond's loss over bond plus cash at the start of the month. The DR is
    # the liability cash flows' PV on that path (7.H.3).
    earned_growth = (1 - annual_cost) ** (1 / 12)
    cash = number(recipe["opening_cash"], "opening cash")
    book = number(bond["book_value"], "bond book")
    d = 1.0
    net_pv = []
    for flow in flows:
        d /= 1 + book * (earned_growth - 1) / (book + cash)
        net_pv.append(flow["_net"] * d)
        book *= earned_growth
        cash -= flow["_net"]
    dr_want = math.fsum(net_pv)
    comparisons = 0
    worst = 0.0
    def compare(path, name, want, tolerance=1e-7):
        nonlocal comparisons, worst
        got = output_scalar(path, name)
        delta = abs(got - number(want, name + " expectation"))
        worst = max(worst, delta)
        comparisons += 1
        if delta > tolerance:
            fail(f"mini {name}: engine {got}, raw {want}, difference {delta}")
    group = "__unit-wb__all_other.scalars.yaml"
    if run_set:
        exclusion = read_csv(raw / "flat_exclusion_20261130.csv")
        if len(exclusion) != 16 * 13 or {int(r["Scen"]) for r in exclusion} != set(range(1, 17)):
            fail("mini SET does not have the 16 raw GOES scenarios")
        if any({int(r["TIME"]) for r in exclusion if int(r["Scen"]) == i} != set(range(13)) for i in range(1, 17)):
            fail("mini SET GOES has missing or duplicate months")
        if any(number(r["US Treasury 1 Year Yield - Spot"], "SET Treasury") != 0 for r in exclusion):
            fail("mini SET raw GOES rates are not flat zero")
        p = results / "results" / ("us_stat__vm20.set_ok" + group)
        for field, want in (("", 0), ("a", dr_want), ("b", dr_want), ("c", deaths),
                            ("threshold", .06), ("pass", 1), ("b_scenario", 1)):
            compare(p, "vm20.set_ok" + ("." + field if field else ""), want)
    else:
        # SR uses the Treasury path and the terminal book value in this
        # fixture, where the terminal shortfall is the greatest.
        end_value = A - net - number(bond["book_value"], "bond book") * annual_cost
        compare(results / "results" / ("us_stat__vm20.dr" + group), "vm20.dr", dr_want)
        raw_scenarios = read_csv(raw / "flat_stochastic_20261130.csv")
        rates_by_scenario = {}
        for item in raw_scenarios:
            i = int(item["Scen"])
            rates_by_scenario.setdefault(i, set()).add(number(item["US Treasury 1 Year Yield - Spot"], "SR Treasury"))
        if len(raw_scenarios) != 3 * 13 or set(rates_by_scenario) != {1, 2, 3} or any(len(v) != 1 for v in rates_by_scenario.values()):
            fail("mini stochastic GOES scenario/rate path is incomplete")
        if any({int(r["TIME"]) for r in raw_scenarios if int(r["Scen"]) == i} != set(range(13)) for i in (1, 2, 3)):
            fail("mini stochastic GOES has missing or duplicate months")
        rates = [next(iter(rates_by_scenario[i])) for i in (1, 2, 3)]
        scenario_values = [A - end_value / (1 + 1.05 * rate) for rate in rates]
        # Three equally likely scenarios: the worst 30% CTE tail comprises
        # the single largest value. All 12 monthly deficiencies are checked
        # by the raw prospective flows: each monthly outgo is positive and
        # no coupon or principal is received before the last month.
        compare(results / "results" / ("us_stat__vm20.sr" + group), "vm20.sr", max(scenario_values))
        scenario_csv = results / "results" / "us_stat__vm20.sr__unit-wb__all_other__block-wb" / "scenarios.csv"
        actual = read_csv(scenario_csv)
        if len(actual) != 3 or {int(r["scenario"]) for r in actual} != {1, 2, 3}:
            fail("mini stochastic scenarios missing or duplicated")
        for item in actual:
            i = int(item["scenario"])
            got = number(item["scenario_reserve"], f"scenario {i} reserve")
            delta = abs(got - scenario_values[i - 1])
            comparisons += 1
            worst = max(worst, delta)
            if delta > 1e-7:
                fail(f"mini stochastic scenario {i}: engine {got}, raw {scenario_values[i-1]}")
        # VM-20 All Other (3.B.6): the future CRVM renewal net premium
        # from the raw 2017 CSO block and Moody's rate. The one-year
        # horizon contains exactly one future annual premium, at month 3;
        # the DET (6.B.2.a) sums the premiums of every future policy year,
        # those past the horizon included.
        block = mortality_table(model.parent / "tables/USA_Mortality/2017_cso_loaded_anb.csv")[(row["sex"], "NS", row["uw_class"])]
        age = int(row["issue_age"])
        years = max(block[1]) + 1 - age
        original_val = load_yaml(model / "reporting/vm20/valuation.yaml")
        seed = original_val["us_stat"]["vm20"]["npr_rates"]["seed"]
        interest = valuation_rate({"formula": "life_svl", "series": "moodys", "seed": seed},
                                  {"moodys": str(model / "us_stat/moodys_june30.csv")},
                                  model / "reporting/vm20/valuation.yaml",
                                  int(row["issue_date"][:4]), years)
        q = [q_at(block, age, y) for y in range(1, years + 1)]
        cap_q = [q_at(block, age + 1, y) for y in range(1, max(block[1]) - age + 1)]
        terminal, net_premiums = crvm_annual(q, [number(row["face"], "face")] * years,
                                      [number(row["modal_premium"], "gross premium")] * years,
                                      interest, cap_q,
                                      death_factor=interest / math.log1p(interest))
        assumption_path = model / "liability_assumptions_wl.yaml"
        duration, counts = traditional_counts(row, load_yaml(assumption_path),
                                               model.parent / "tables/USA_Mortality/2015_preneed_basic_alb.csv",
                                               12, dt.date(2026, 1, 31), 12 * years)
        if len(counts) != 12 or duration != 58 or number(row["policy_count"], "count") != 1:
            fail("mini policy duration/count changed")
        current_year = duration // 12
        npr = (terminal[current_year] + net_premiums[current_year]
               + terminal[current_year + 1]) / 2
        compare(results / "results" / ("us_stat__vm20.npr" + group), "vm20.npr", npr)
        due_years = [y for y in range(years) if 0 <= 12 * y - duration < 12]
        if len(due_years) != 1:
            fail(f"mini future premium years: {due_years}")
        future_years = [y for y in range(years) if 12 * y - duration >= 0]
        if future_years[0] != due_years[0]:
            fail(f"mini first future premium year {future_years[0]}, due {due_years[0]}")
        det_net = sum(net_premiums[y] for y in future_years)
        det_gross = number(row["modal_premium"], "gross premium") * len(future_years)
        p = results / "results" / ("us_stat__vm20.det_ok" + group)
        for field, want in (("", det_net), ("gross", det_gross),
                            ("pass", float(det_net <= det_gross))):
            compare(p, "vm20.det_ok" + ("." + field if field else ""), want)
        if cost:
            additional = number(recipe["additional_amount"], "additional amount")
            pimr = number(recipe["pimr"], "PIMR")
            # The annual premium fell due ten months before valuation;
            # there is no deferred premium asset on this annual mode.
            if duration % 12 != 10:
                fail("mini DPA would need a separate modal calculation")
            minimum = npr + max(0, max(dr_want - pimr,
                                        max(scenario_values) + additional - pimr) - npr)
            compare(results / "results" / "us_stat__vm20.minimum.scalars.yaml",
                    "vm20.minimum", minimum)
            # The raw line has no reinsurance treaty, so the separate
            # pre-reinsurance solves and minimum must equal the net basis.
            compare(results / "results" / ("us_stat__vm20.dr_gross" + group),
                    "vm20.dr_gross", dr_want)
            compare(results / "results" / ("us_stat__vm20.sr_gross" + group),
                    "vm20.sr_gross", max(scenario_values))
            compare(results / "results" / "us_stat__vm20.minimum_gross.scalars.yaml",
                    "vm20.minimum_gross", minimum)
    print(f"PASS mini VM-20 run_set={run_set} nonzero_cost={cost}: {comparisons} financial/test comparisons, "
          f"worst absolute error {worst:.3g}, raw 12-month net outgo {net:.12f}")


def check(root, model, results):
    fixture = model / "reporting" / "vm20"
    project = load_yaml(fixture / "projection.yaml")
    expected = set()
    for line in project["lines_of_business"]:
        raw = (fixture / line["inforce"]).resolve()
        records = read_csv(raw)
        for row in records:
            key = (line["name"], row["id"])
            if key in expected:
                fail(f"duplicate raw policy {key}")
            expected.add(key)
    if len(expected) != 11:
        fail(f"shipped VM-20 fixture now has {len(expected)} policies; expected 11")

    output = results / "vm20_reserves.csv"
    actual = set()
    with output.open(newline="") as handle:
        reader = csv.DictReader(row for row in handle if not row.startswith("#"))
        for row in reader:
            key = (row["line"], row["policy"])
            if key in actual:
                fail(f"duplicate output policy {key}")
            actual.add(key)
            for col in ("minimum_npr", "allocated_excess", "reserve"):
                number(row[col], f"{key}:{col}")
    if actual != expected:
        fail(f"policy inventory: missing {sorted(expected-actual)}, unexpected {sorted(actual-expected)}")

    # All nine shipped holdings are ordinary bonds, with no asset exclusion
    # designation in the layout. Their raw opening par, book, and market
    # amounts are all 250,000 in each of the three segments. The exclusion
    # amount is therefore zero for every block; this does not validate the
    # bond projection or the collar itself.
    blocks = {"tb": "t", "ub": "u", "wb": "w"}
    excluded_compares = 0
    for block, suffix in blocks.items():
        holdings = read_csv(fixture / f"holdings_{suffix}.csv")
        if len(holdings) != 3:
            fail(f"{block}: expected three raw holdings, got {len(holdings)}")
        for row in holdings:
            for col in ("par", "book_value", "market_value", "coupon_rate"):
                number(row[col], f"{block}:{row['asset_id']}:{col}")
            if row["coupon_type"] != "fixed" or row["sba_category"]:
                fail(f"{block}:{row['asset_id']}: unhandled asset classification")
        # The shipped blank elections result in DR only for term and ULSG.
        # The other six DR/SR group paths have no solve scalar, so claiming
        # to compare their zero excluded assets would be false.
        for kind, group in (("dr", "term"),) if block == "tb" else (
                           (("dr", "ulsg"),) if block == "ub" else ()):
                p = results / "results" / (f"us_stat__vm20.{kind}__unit-{block}__{group}__block-{block}__excluded_assets.scalars.yaml")
                value = output_scalar(p, f"vm20.{kind}.excluded_assets")
                if abs(value) > 1e-9:
                    fail(f"{block}/{group} {kind}: excluded assets {value}, raw expectation 0")
                excluded_compares += 1

    # The SET threshold is a declared 6% in VM-20 6.A.2.a and blank in
    # the plan. Compare it in each group's actual result; the reserve a/b/c
    # amounts and their ratio remain unverified here.
    plan = load_yaml(root / "regimes" / "us_stat" / "vm20" / "plan.yaml")
    step = next(s for s in plan["steps"] if s["id"] == "set_ok")
    threshold = number(step.get("args", {}).get("threshold", .06), "SET threshold")
    for block, groups in (("tb", ["term"]), ("ub", ["ulsg", "all_other"]),
                          ("wb", ["all_other"])):
        for group in groups:
            p = results / "results" / f"us_stat__vm20.set_ok__unit-{block}__{group}.scalars.yaml"
            got = output_scalar(p, "vm20.set_ok.threshold")
            if abs(got - threshold) > 1e-12:
                fail(f"{block}/{group}: SET threshold {got}, raw expectation {threshold}")
    print(f"PASS shipped VM-20 modeled inputs: {len(expected)} policies, 9 holdings, "
          f"{excluded_compares} excluded-asset amounts, 4 SET thresholds; "
          "shipped DR/SR/SET ratio/DET amounts unverified")


def main():
    root, model = (Path(p) for p in paths())
    temps = []
    try:
        mini_override = os.environ.get("AUDIT2_S3_MINI_RESULT_DIR")
        if mini_override:
            check_mini(root, model, Path(mini_override), False)
        else:
            results, tmp = result_folder(root, model)
            if tmp:
                temps.append(tmp)
            check(root, model, results)
            if not os.environ.get("AUDIT2_S3_RESULT_DIR"):
                for run_set, cost in ((False, False), (True, False), (False, True)):
                    mini_results, mini_tmp = mini_folder(root, model, run_set, cost)
                    temps.append(mini_tmp)
                    check_mini(root, model, mini_results, run_set, cost)
    except (OSError, KeyError, ValueError, yaml.YAMLError) as exc:
        print(f"FAIL VM-20 modeled inputs: {exc}")
        return 1
    finally:
        for tmp in temps:
            shutil.rmtree(tmp, ignore_errors=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
