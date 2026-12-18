"""Compare a strategy replication CSV with the engine's full-precision output."""
from collections import Counter
import argparse
import csv
from dataclasses import asdict
import json
import math
import os
from pathlib import Path
import subprocess
import tempfile

from replicate import CONFIG, HERE, load, opening_bonds


TOP_KEYS = {"strategy", "month", "year_month"}
RATES = {"scenario_spot", "coupon", "spread"}
EXACT = TOP_KEYS | {"id", "frequency", "maturity", "rating"}
HOLDING_SUMS = {
    "coupon_received", "principal_received", "sale_par", "sale_proceeds",
    "realized_gain", "purchase_par", "purchase_cash_spent", "ending_par",
    "ending_book_value", "ending_accrued", "ending_market_value",
}


def project_engine():
    fixture = load(HERE / "scenario.yaml")
    fixture["holdings"] = [asdict(b) for b in opening_bonds(fixture)]
    fixture["strategies"] = sorted({b["strategy"] for b in load(CONFIG / "blocks.yaml")["blocks"]})
    assumptions = load(CONFIG / "assets/bond_assumptions.yaml")
    fixture.update(expense=assumptions["investment_expense"], default=assumptions["defaults"]["rate"])
    root = HERE.parents[3]
    with tempfile.TemporaryDirectory(prefix="strategy-audit-") as work, tempfile.NamedTemporaryFile(
        prefix="starter_strategy_audit_", suffix="_test.go", dir=root / "assets",
    ) as test:
        work = Path(work)
        source, output = work / "input.json", work / "engine.json"
        source.write_text(json.dumps(fixture))
        test.write((HERE / "engine_export.go.txt").read_bytes())
        test.flush()
        subprocess.run(
            ["go", "test", "-tags", "audit", "./assets", "-run",
             "^(TestExportStarterStrategyAudit|TestStarterStrategyAuditMinimumSale)$", "-count=1", "-v"],
            cwd=root,
            env=dict(os.environ, STRATEGY_AUDIT_INPUT=str(source), STRATEGY_AUDIT_OUTPUT=str(output)),
            check=True,
        )
        return json.loads(output.read_text())


def compare(reference, engine):
    counts, maxima, issues = {}, {}, []

    def check(name, left, right, path, active):
        field = path[-1]
        location = " ".join(map(str, path))
        stat = counts.setdefault(name, Counter())
        peak = maxima.setdefault(name, Counter())
        if isinstance(left, dict):
            stat["object shapes"] += 1
            if not isinstance(right, dict) or left.keys() != right.keys():
                issues.append((name, location, f"keys differ ({left.keys()} vs {right})"))
                return
            for k, v in sorted(left.items()):
                check(name, v, right[k], (*path, k), active)
            return

        if len(path) == 2:
            stat["top keys" if field in TOP_KEYS else "scalar lines"] += 1
        else:
            stat[path[1]] += 1
        if field in EXACT:
            if isinstance(right, int) and isinstance(left, str):
                left = int(left)
            if left != right:
                issues.append((name, location, f"{left!r} != {right!r}"))
            return

        left, right = float(left), float(right)
        diff = abs(left - right)
        if field in RATES:
            precision, unit = 1e-10, "rate"
        elif field == "net_liability_cash_flow":
            precision, unit = 1e-10, "dollar"
        elif field in HOLDING_SUMS or field == "pretrade_total_assets":
            precision, unit = 0.01 * max(5, active), "dollar"
        else:
            # Floor, cash, interest and borrowing are single portfolio
            # values, and nested amounts refer to one holding or order.
            precision, unit = 0.01, "dollar"
        peak[unit] = max(peak[unit], diff)
        if not math.isclose(left, right, rel_tol=0, abs_tol=precision):
            issues.append((name, location, f"{left:.15g} vs {right:.15g}, diff={diff:.6g} (tol={precision})"))

    def index(rows):
        result = {(row["strategy"], int(row["month"])): row for row in rows}
        if len(result) != len(rows):
            raise ValueError("duplicate strategy-month")
        return result

    reference, engine = index(reference), index(engine)
    if reference.keys() != engine.keys():
        raise ValueError(f"strategy-month keys differ: {(reference.keys() ^ engine.keys())}")
    for (name, m), rep in sorted(reference.items()):
        row = engine[name, m]
        if row.keys() != rep.keys():
            raise ValueError(f"{name} month {m} fields differ: {(row.keys() ^ rep.keys())}")
        for k in row:
            val = json.loads(rep[k]) if k.endswith("_json") else rep[k]
            # Counts holdings that can contribute to a monthly sum,
            # including those that matured or sold and those just bought.
            prior = engine.get((name, m - 1), {}).get("positions_json", {})
            active = len(prior.keys() | row["positions_json"].keys())
            check(name, val, row[k], (m, k), active)
    for name in sorted(counts):
        stat, peak = counts[name], maxima[name]
        print(f"{name}: {dict(stat)}")
        print(f"  Max absolute difference: dollar {peak['dollar']:.6g}, rate {peak['rate']:.6g}")
    for item in issues:
        print(*item)
    if issues:
        raise SystemExit(f"FAIL: {len(issues)} mismatches")
    print("Tied every scalar line, trade and open position within tolerance.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("csv", type=Path)
    args = parser.parse_args()
    with args.csv.open() as f:
        compare(list(csv.DictReader(f)), project_engine())


if __name__ == "__main__":
    main()
