#!/usr/bin/env python3
"""Raw-input IFRS 17 payout risk adjustment, including the annual capital grid.

Run python3 check/replication/ifrs17/risk_adjustment.py ROOT [SCRATCH].
Build the engine separately and set ACTUARIGO_BIN for faster close runs.
No engine output is used to set an expectation. Inputs are synthetic.
"""
import csv
import math

from pathlib import Path
import shutil
import sys
import tempfile

import yaml

ROOT = Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()
sys.path.insert(0, str(ROOT / "check"))
from independent_ifrs17 import (  # noqa: E402
    assign_groups, flat, group_flows, groups_of, life_flows, payout_flows,
    pv, quoted, rows, run_close, scalar, spots,
)

NAMES = ("mortality_up", "longevity", "lapse_up", "lapse_down", "expense_up")
SETTINGS = tuple(f"ra_{name}_shock" for name in ("mortality", "longevity", "lapse_up", "lapse_down", "expense"))
SIZES = (0.15, 0.20, 0.40, 0.30, 0.10)
DATE = "2026-01-31"
RHO = 0.5
RATE = 0.06
CASES = (
    ("cost_of_capital", tuple(range(5)), "cost_of_capital", False),
    *((name, (i,), "stressed_pv", False) for i, name in enumerate(NAMES)),
    ("blank_combination", tuple(range(5)), "stressed_pv", False),
    ("correlated", (1, 4), "stressed_pv", True),
    ("supplied_share", (), "supplied", False),
    ("supplied_amount", (), "supplied", False),
)


def clone(scratch):
    testdata = scratch / "testdata"
    fixture = testdata / "reporting/ifrs17"
    shutil.copytree(ROOT / "testdata/reporting/ifrs17", fixture,
                    ignore=shutil.ignore_patterns("expected", "store", "closes"))
    for f in ("interest_scenarios.yaml", "interest_scenarios.csv"):
        shutil.copy2(ROOT / "testdata" / f, testdata / f)
    (scratch / "tables").symlink_to(ROOT / "tables", target_is_directory=True)
    return fixture


def configured(fixture, case, active, method, correlated):
    valuation = fixture / "payout/valuations/ifrs17.yaml"
    data = yaml.safe_load(valuation.read_text())
    settings = data["settings"]
    settings["ra_method"] = method
    for i in active:
        settings[SETTINGS[i]] = SIZES[i]
    if method == "cost_of_capital":
        settings["ra_coc_rate"] = RATE
    if method == "supplied":
        if case == "supplied_share":
            settings["ra_supplied"] = {"lines": {"spia": {"share": 0.04}}}
        else:
            settings["ra_supplied"] = {"lines": {"spia": {"amount": 1200}}}
    if correlated:
        settings["ra_correlation"] = "matrix.csv"
        # Reversed stress order, including the three blank shocks.
        with (valuation.parent / "matrix.csv").open("w") as out:
            order = tuple(reversed(NAMES))
            print("," + ",".join(order), file=out)
            for a in order:
                print(a + "," + ",".join(str(1 if a == b else RHO if {a, b} ==
                      {"longevity", "expense_up"} else 0) for b in order), file=out)
    # Preserve close dates as plain YAML date keys (not serialized datetime tags).
    valuation.write_text(yaml.safe_dump(data))


def calc(fixture):
    proj = fixture / "payout/projection.yaml"
    n = 45 * 12
    curve = spots(quoted(fixture / "market" / (DATE + ".yaml"), "ifrs_rf"), n + 12)
    disc = flat(curve)
    recs = rows(fixture / "payout/inforce/spia.csv")
    basis = fixture / "assumptions/spia.yaml"
    base = payout_flows(recs, basis, DATE, n, 1.0)
    more = payout_flows(recs, basis, DATE, n, 1.0 + SIZES[0])
    less = payout_flows(recs, basis, DATE, n, 1.0 - SIZES[1])
    groups = assign_groups(recs, base, disc, "2026-01-01", "payout/spia", "payout_co", 12)
    raw = {}
    for group in sorted(set(groups.values())):
        ids = [r for r, g in groups.items() if g == group]
        flows = group_flows(ids, base)
        v = pv(flows, disc)
        mortality = pv(group_flows(ids, more), disc)["fcf_pv"] - v["fcf_pv"]
        longevity = pv(group_flows(ids, less), disc)["fcf_pv"] - v["fcf_pv"]
        # At time k, divide the discounted tail of outflows by the
        # valuation-to-k discount factor to obtain the value at time k.
        annual = [pv(flows[m:], lambda j: disc(m + j) / disc(m))["outflows"]
                  for m in range(0, n, 12)]
        charge_factor = RATE * math.fsum(disc(12 * (k + 1)) * x / v["outflows"]
                                        for k, x in enumerate(annual))
        raw[group] = v, [mortality, longevity, 0, 0, SIZES[4] * v["expenses"]], charge_factor
    return proj, groups, raw


def near(want, got, label):
    if abs(want - got) > max(0.000001, 1e-9 * abs(want)):
        raise AssertionError(f"{label}: independent {want:.9f}, engine {got:.9f}")


def read_exhibit(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(row for row in f if not row.startswith("#")))


def check_scope(scratch):
    f = clone(scratch)
    proj, _, raw = calc(f)
    projection = yaml.safe_load(proj.read_text())
    other = dict(projection["lines_of_business"][0], name="other_spia", inforce="inforce/other_spia.csv")
    projection["lines_of_business"].append(other)
    header, *records = (proj.parent / "inforce/spia.csv").read_text().splitlines()
    (proj.parent / other["inforce"]).write_text(header + "\n" + "".join("copy_" + line + "\n" for line in records))
    proj.write_text(yaml.safe_dump(projection))
    blocks = proj.parent / "blocks.yaml"
    block_data = yaml.safe_load(blocks.read_text())
    block_data["blocks"][0]["lines"].append("other_spia")
    blocks.write_text(yaml.safe_dump(block_data))
    vp = proj.parent / "valuations/ifrs17.yaml"
    val = yaml.safe_load(vp.read_text())
    val["at_close"][next(iter(val["at_close"]))].pop("actuals")
    val["ifrs17"] = {"blocks": {"payout": {"cohorts_by": "whole_block"}}}
    val["settings"].update(
        ra_method={"entities": {"payout_co": "cost_of_capital"}, "lines": {"other_spia": "supplied"}},
        ra_supplied={"lines": {"other_spia": {"share": 0.04}}},
        ra_longevity_shock={"entities": {"payout_co": SIZES[1]}},
        ra_coc_rate=RATE,
    )
    vp.write_text(yaml.safe_dump(val))
    folder = run_close(ROOT, f.parents[1], proj, DATE, None)
    totals = {"spia": 0.0, "other_spia": 0.0}
    den = 0.0
    for group, (v, impacts, charge_factor) in raw.items():
        key = group.replace("/spia/", "/whole_block/")
        a, b = impacts[1] * charge_factor, 0.04 * v["outflows"]
        totals["spia"] += a
        totals["other_spia"] += b
        den += v["outflows"]
        got = scalar(folder, f"ifrs17/ra/unit={key}")
        near(a + b, got, key)
        print(f"mixed_scope          {key:40} {a+b:14.6f} {got:14.6f}", flush=True)
    data = yaml.safe_load((folder / "results/ifrs17__ra_ratio.scalars.yaml").read_text())
    for entry in data["scalars"]:
        line, got = entry["owner"], float(entry["value"])
        near(totals[line] / den, got, f"mixed_scope {line} ratio")
    total = sum(totals.values())
    got = scalar(folder, "ifrs17/ra_entity/entity=payout_co")
    near(total, got, "mixed scope entity")
    print(f"mixed_scope          {'entity':40} {total:14.6f} {got:14.6f}", flush=True)


def check_lapses(scratch):
    for name, setting, factor in (("lapse_up", "ra_lapse_up_shock", 1.4),
                                  ("lapse_down", "ra_lapse_down_shock", 0.7)):
        f = clone(scratch / name)
        source = ROOT / "testdata"
        val = f / "valuations/ifrs17.yaml"
        config = yaml.safe_load(val.read_text())
        config["settings"][setting] = SIZES[2] if name == "lapse_up" else SIZES[3]
        val.write_text(yaml.safe_dump(config))
        folder = run_close(ROOT, source, f / "projection.yaml", DATE, None)
        disc = flat(spots(quoted(f / "market" / f"{DATE}.yaml", "ifrs_rf"), 15 * 12))
        for line, kind, prefix in (("term", "term", "general/term"),
                                   ("wl", "wl", "general/whole_life")):
            basis = f / "assumptions" / f"{kind}.yaml"
            recs = rows(f / "inforce" / f"{line}.csv")
            rates = yaml.safe_load(basis.read_text())["lapse"]["rates_by_policy_year"]
            base = life_flows(kind, recs, source, ROOT, basis, 180, 1)
            stressed = life_flows(kind, recs, source, ROOT, basis, 180, 1,
                                  lapse=[min(1, factor * x) for x in rates])
            groups = assign_groups(recs, base, disc, "2026-01-01", prefix, "ifrs_co", 12)
            for group in sorted(set(groups.values())):
                ids = [r for r, g in groups.items() if g == group]
                v, w = (pv(group_flows(ids, flows), disc) for flows in (base, stressed))
                gross = w["outflows"] - v["outflows"]
                prem = w["premiums"] - v["premiums"]
                want = max(0, gross - prem)
                actual = scalar(folder, f"ifrs17/ra/unit={group}")
                near(want, actual, f"{name} {group}")
                print(f"{name:20} {group:40} {want:14.6f} {actual:14.6f} "
                      f"change in gross outflows {gross:.6f} change in premiums {prem:.6f}", flush=True)


def check_runoff(scratch):
    f = clone(scratch)
    payout = f / "payout"
    proj = payout / "projection.yaml"
    val_path = payout / "valuations/ifrs17.yaml"
    data = yaml.safe_load(val_path.read_text())
    data["settings"]["ra_expense_shock"] = 0.1
    dates = (DATE, "2026-04-30", "2026-07-31", "2026-10-31", "2027-01-31")
    data["at_close"] = {}
    for date in dates:
        data["at_close"][date] = {"market": f"../../market/{date}.yaml"}
        (f / "market" / f"{date}.yaml").write_text(
            "format_version: 1\n" + f"valuation_date: {date}\n" +
            "curves:\n  - {name: ifrs_rf, values: {1m: 0, 1y: 0, 30y: 0}}\n"
        )
    val_path.write_text(yaml.safe_dump(data))
    layout = f / "inforce/spia_layout.yaml"
    layout.write_text(layout.read_text() + '  certain_years: {value: 1}\n')
    inforce = payout / "inforce/spia.csv"
    header = inforce.read_text().splitlines()[0]
    inforce.write_text(header + "\nT01,SPIA_C,F,65,2026-01-02,1,5000,certain,300,monthly,payout\n")
    # Synthetic deterministic payment schedule to isolate expense risk.
    # At 60 annual maintenance expense, each remaining month contributes
    # 0.50 to the 10% stressed-PV risk adjustment on a zero curve.
    prior, opening, sum_release = None, None, 0.0
    for quarter, date in enumerate(dates):
        expected = 0.5 * (12 - 3 * quarter)
        if date == dates[-1]:
            inforce.write_text(header + "\n")
        folder = run_close(ROOT, f.parents[1], proj, date, prior)
        rs = [r for r in read_exhibit(folder / "ifrs17_reconciliation.csv")
              if r["level"] == "entity" and r["table"] == "measurement components"]
        if not rs:
            raise AssertionError(f"{date}: missing entity reconciliation of components")
        by_row = {r["row"]: float(r["risk_adjustment"]) for r in rs}
        closing = next(x for r, x in by_row.items() if r.startswith("Closing"))
        near(expected, closing, f"{date} runoff closing")
        release = -by_row.get("Risk adjustment: release for the risk expired, net of interest accreted", 0)
        if opening is not None:
            near(opening, next(x for r, x in by_row.items() if r.startswith("Opening")), f"{date} opening")
            near(opening - expected, release, f"{date} runoff release")
            sum_release += release
        else:
            start = closing
        print(f"runoff               {date:40} {expected:14.6f} {closing:14.6f} released {release:.6f}", flush=True)
        prior, opening = date, closing
    near(start, sum_release, "risk adjustment over the lifetime")


def check(scratch):
    baseline = None
    for case, active, method, correlated in CASES:
        f = clone(scratch / case)
        configured(f, case, active, method, correlated)
        if baseline is None:
            _, groups, raw = calc(f)
            baseline = groups, raw
        groups, raw = baseline
        proj = f / "payout/projection.yaml"
        folder = run_close(ROOT, f.parents[1], proj, DATE, None)
        if groups_of(folder, {"spia"}) != groups:
            raise AssertionError(f"{case}: group mapping differs")
        total = 0.0
        for group, (v, impacts, charge_factor) in raw.items():
            loss = [max(0, x) if i in active else 0 for i, x in enumerate(impacts)]
            capital = max(loss[:2]) + max(loss[2:4]) + loss[4]
            if correlated:
                capital = math.sqrt(loss[1] ** 2 + loss[4] ** 2 + 2 * RHO * loss[1] * loss[4])
            if case == "supplied_share":
                want = 0.04 * v["outflows"]
            elif case == "supplied_amount":
                want = 1200 * v["outflows"] / sum(o["outflows"] for o, _, _ in raw.values())
            elif method == "cost_of_capital":
                want = capital * charge_factor
            else:
                want = capital
            node = f"ifrs17/ra/unit={group}"
            for name, expected in zip(NAMES, loss):
                near(expected, scalar(folder, f"{node}/loss_{name}"), f"{case} {group} {name}")
            near(capital, scalar(folder, f"{node}/combined"), f"{case} {group} capital")
            near(v["outflows"], scalar(folder, f"{node}/outflows"), f"{case} {group} outflows")
            got = scalar(folder, node)
            near(want, got, f"{case} {group} risk adjustment")
            csm = scalar(folder, f"ifrs17/csm/unit={group}")
            lc = scalar(folder, f"ifrs17/csm/unit={group}/loss_component")
            lrc = scalar(folder, f"ifrs17/lrc/unit={group}")
            near(v["fcf_pv"] + want + csm, lrc, f"{case} {group} LRC identity")
            if csm > 0 and lc > 0:
                raise AssertionError(f"{case} {group} both CSM and loss component")
            print(f"{case:20} {group:40} {want:14.6f} {got:14.6f} "
                  f"outflows {v['outflows']:.6f} capital {capital:.6f}", flush=True)
            if case == "mortality_up":
                print(f"  Unfloored impact {impacts[0]:.6f}, floored to {loss[0]:.6f}", flush=True)
            total += want
        got = scalar(folder, "ifrs17/ra_entity/entity=payout_co")
        near(total, got, f"{case} entity")
        outflows = sum(v["outflows"] for v, _, _ in raw.values())
        near(total / outflows, scalar(folder, "ifrs17/ra_ratio"), f"{case} product ratio")
        for exhibit in ("ifrs17_cohorts.csv", "ifrs17_statement.csv",
                        "ifrs17_reconciliation.csv", "ifrs17_disclosures.csv"):
            if not (folder / exhibit).exists():
                raise AssertionError(f"{case}: missing {exhibit}")
        print(f"{case:20} {'entity':40} {total:14.6f} {got:14.6f}", flush=True)


if __name__ == "__main__":
    if len(sys.argv) > 2:
        target = Path(sys.argv[2]).resolve()
        target.mkdir(parents=True, exist_ok=True)
        check(target)
        check_scope(target / "mixed_scope")
        check_lapses(target / "life_lapses")
        check_runoff(target / "runoff")
    else:
        with tempfile.TemporaryDirectory(prefix="ifrs17_ra_") as target:
            root = Path(target)
            check(root)
            check_scope(root / "mixed_scope")
            check_lapses(root / "life_lapses")
            check_runoff(root / "runoff")
