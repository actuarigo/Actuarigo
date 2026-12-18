"""Check reserve fields exposed by strict engine runs from engine_inputs.py."""

import argparse
import csv
from collections import defaultdict
from pathlib import Path

from fixtures import HERE


def read(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(f))


def number(row, key):
    return float(row.get(key) or 0.)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("run_root", type=Path)
    parser.add_argument("--rebuilt", type=Path, default=HERE)
    args = parser.parse_args()
    failures = 0
    for case in ("typical", "feature_rich", "feature_control", "valuation_sample"):
        groups = defaultdict(list)
        for row in read(args.rebuilt/f"{case}.csv"):
            groups[row["id"]].append(row)
        tied = compared = refused = held_tied = held_compared = 0
        rebuilt_open = engine_open = 0.
        for pid, rows in groups.items():
            folder = args.run_root/case/pid
            results = folder/"engine"/pid
            opening = results/"policy_summary.csv"
            if not opening.exists():
                log = folder/"engine.log"
                if log.exists() and "fixed-face term reserve stream" in log.read_text():
                    refused += 1
                    print(f"{case} {pid}: refused by fixed-face term calculation")
                else:
                    failures += 1
                    print(f"{case} {pid}: no engine output, see {log}")
                continue

            def compare(month, field, ours, engine):
                nonlocal failures, tied, compared, held_tied, held_compared
                compared += 1
                held = field == "held reserve"
                held_compared += held
                if abs(ours-engine) <= max(.01, abs(engine)*1e-6):
                    tied += 1
                    held_tied += held
                else:
                    failures += 1
                    print(f"{case} {pid} month {month} {field}: {ours} vs {engine}")

            count = number(rows[0], "inforce")
            ours = number(rows[0], "reserve_total")
            other = number(read(opening)[0], "opening_reserve")
            rebuilt_open += ours
            engine_open += other
            compare(0, "held reserve", ours/count, other/count)
            if case == "valuation_sample":
                continue

            detail = {int(r["month"]):r for r in read(results/f"{pid}_cashflows.csv")}
            for row in rows[1:]:
                m = int(row["month"])
                count = number(row, "inforce")
                obs = detail[m]
                calc = number(row, "reserve_per_policy")
                actual = number(obs, "reserve_eom")
                compare(m, "held reserve", calc, actual/count if count else actual)
                if case == "typical":
                    for name, out_col in (
                            ("a585_value", "ul_585_reserve_eom"),
                            ("sg_spec_basic", "sg_basic_reserve_eom"),
                            ("sg_spec_deficiency", "sg_deficiency_reserve_eom")):
                        actual = number(obs, out_col)
                        compare(m, name, number(row, name), actual/count if count else actual)
        total = f"{rebuilt_open:,.2f} / {engine_open:,.2f}" if compared else "not compared"
        print(f"{case}: {tied}/{compared} fields, {held_tied}/{held_compared} held reserves, "
              f"{refused}/{len(groups)} refused, comparable openings {total}")
    raise SystemExit(bool(failures))


if __name__ == "__main__":
    main()
