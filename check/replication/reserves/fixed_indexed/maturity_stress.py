"""Maturity stress: the typical record maturing at age 74, inside its surrender charge.

These calculations have not been vetted. Do not rely on them for valuation reporting.

Writes the typical fixture with `maturity_age: 74`, runs the engine with and
without the reserve method, and compares the engine's opening reserve with two
rebuilds that never read an engine reserve:

- aligned: `reconcile.py`'s grid (the conventions the cohort and typical cases
  tie on), with the ACT-13 rule that the surrender stream pays the maturity
  benefit with no surrender charge at mandatory maturity;
- control: the clean-room `rebuild.py`, with the same rule.

Usage: python3 -B maturity_stress.py ACTUARIGO OUT [--before-act13]
"""
import argparse
import csv
import subprocess
from pathlib import Path

import fixtures
import rebuild
import reconcile

MATURITY_AGE = 74


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("engine", type=lambda x: Path(x).resolve())
    p.add_argument("out", type=lambda x: Path(x).resolve())
    p.add_argument("--before-act13", action="store_true",
                   help="Diagnostic only: the rebuilds as they were before ACT-13 (charged surrender at "
                        "maturity; the clean room's separate Plan A maturity stream)")
    a = p.parse_args()
    reconcile.MATURITY_NO_CHARGE = rebuild.MATURITY_NO_CHARGE = not a.before_act13
    stress = dict(fixtures.TYPICAL, maturity_age=MATURITY_AGE)
    original = fixtures.models
    fixtures.models = reconcile.models = rebuild.models = (
        lambda: {"typical": (original()["typical"][0], stress)})
    inputs = a.out/"fixture"
    fixtures.make(inputs)
    assert f"maturity_age: {MATURITY_AGE}" in (inputs/"typical_assumptions.yaml").read_text()
    projection = (inputs/"typical_projection.yaml").read_text()
    (inputs/"typical_nr_projection.yaml").write_text("".join(
        line for line in projection.splitlines(True)
        if "reserve_method:" not in line and "statutory_basis:" not in line))
    # The second run has no reserve method: it gives the rebuilds their
    # projection states and is never read for a reserve.
    runs = {a.out/"engine/typical": "typical_projection.yaml",
            a.out/"engine-only/fixed_indexed-typical": "typical_nr_projection.yaml"}
    for folder, file in runs.items():
        subprocess.run([a.engine, "-projection", inputs/file, "-out", folder, "-detail", "all",
                        "-nonforfeiture", "none", "-financials", "none"],
                       check=True, cwd=inputs, stdout=subprocess.DEVNULL)
    reconcile.run(a.out/"engine", a.out/"tie", a.out/"engine-only")
    aligned = next(r for r in csv.DictReader((a.out/"tie/typical_tie.csv").open()) if r["month"] == "0")
    record = original()["typical"][0][0]
    state_row = next(r for r in csv.DictReader(
        (a.out/"engine-only/fixed_indexed-typical/typical/policy_summary.csv").open()))
    count = float(state_row["policy_count"])
    row = {"count": count, "cash_value": float(state_row["opening_cash_value_total"])/count}
    picked, _ = rebuild.evaluate(record, fixtures.COMMON | stress, 0, row, rebuild.mortality(), False)
    control = max(picked, key=lambda r: r["pv"])
    engine = float(aligned["engine"])
    result = {"policy": record["id"], "month": 0, "maturity_age": MATURITY_AGE,
              "rule": "surrender charge at maturity" if a.before_act13 else "no surrender charge at maturity",
              "engine": engine,
              "aligned_rebuild": float(aligned["rebuild"]), "aligned_difference": engine-float(aligned["rebuild"]),
              "aligned_binding": aligned["rebuild_binding"],
              "control_rebuild": control["pv"], "control_difference": engine-control["pv"],
              "control_binding": f"{control['candidate']}@{control['horizon_month']}"}
    with (a.out/"maturity_stress_comparison.csv").open("w", newline="") as f:
        writer = csv.DictWriter(f, result, lineterminator="\n")
        writer.writeheader()
        writer.writerow({k: format(v, ".13g") if isinstance(v, float) else v for k, v in result.items()})
    for k, v in result.items():
        print(f"{k}: {v:,.2f}" if isinstance(v, float) else f"{k}: {v}")


if __name__ == "__main__":
    main()
