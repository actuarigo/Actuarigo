#!/usr/bin/env python3
"""Run the horizon, cohort default, and commission wording reproductions."""
import argparse
import csv
import re
import shutil
import subprocess
import tempfile
from pathlib import Path

FIRST, SECOND = "2026-01-31", "2026-04-30"
COMMISSION_LIST = """commissions:
  items:
    - {name: Non-heaped first year, charged_on: premium, rate: 0.10, to_policy_year: 1, heaped: no, charged_back: no}
    - {name: Upfront first year, charged_on: premium, rate: 0.50, to_policy_year: 1, heaped: yes}
    - {name: Heaped second year, charged_on: premium, rate: 0.30, from_policy_year: 2, to_policy_year: 2, heaped: yes}
    - {name: Trail second year, charged_on: premium, rate: 0.20, from_policy_year: 2, to_policy_year: 2, heaped: no}
  chargebacks:
    base: upfront
    lapse_by_policy_year: [0.50, 0.25]
    death_by_policy_year: []
mortality:"""


def prepare(folder, repo, case):
    fixture = repo / "testdata/reporting/ifrs17"
    (folder / "inforce").mkdir(parents=True)
    shutil.copy(fixture / "entities.yaml", folder)
    shutil.copy(fixture / "inforce/life_layout.yaml", folder / "inforce")
    shutil.copy(repo / "tables/USA_Mortality/2015_preneed_basic_alb.csv", folder / "mort.csv")
    with (fixture / "inforce/wl.csv").open(newline="") as source:
        header, *rows = csv.reader(source)
    row = rows[4]
    row[0], row[6], row[8], row[10] = "W1", "0", "monthly", "100"
    with (folder / "inforce/wl.csv").open("w", newline="") as target:
        csv.writer(target).writerows([header, row])
    (folder / "blocks.yaml").write_text(
        "blocks: [{name: general, entity: ifrs_co, fungibility: pooled, lines: [wl]}]\n")
    (folder / "projection.yaml").write_text("""valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
valuations: [{name: ifrs17, file: ifrs17.yaml}]
structure: {entities: entities.yaml, blocks: blocks.yaml}
lines_of_business:
  - {name: wl, product: whole_life, inforce: inforce/wl.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions.yaml}
""")
    (folder / "market.yaml").write_text("""valuation_date: 2026-01-31
curves: [{name: ifrs_rf, source: test, values: {1m: 0, 1y: 0, 5y: 0}}]
""")
    assumption = (fixture / "assumptions/wl.yaml").read_text().replace(
        "../../../../tables/USA_Mortality/2015_preneed_basic_alb.csv", "mort.csv")
    if case == "commissions":
        assumption = re.sub(r"commissions:\n.*?mortality:", COMMISSION_LIST, assumption, flags=re.S)
        assumption = assumption.replace("scalar: 0.35", "scalar: 0.0").replace(
            "[0.08, 0.06, 0.05, 0.04, 0.03]", "[0.12, 0.24]")
    (folder / "assumptions.yaml").write_text(assumption)
    horizon = 1 if case == "horizon" else 2
    valuation = f"""basis: ifrs17
first_valuation_date: {FIRST}
horizon_years: {horizon}
closes: closes
settings:
  current_curve: ifrs_rf
"""
    if case == "commissions":
        valuation += "  maintenance_expense_share: 0\n  acquisition_expense_share: 0\n"
    valuation += f"at_close:\n  {FIRST}: {{market: market.yaml}}\n"
    election = "ifrs17:\n  blocks:\n    general: {cohorts_by: whole_block}\n"
    (folder / "ifrs17.yaml").write_text(valuation + (election if case == "cohorts" else ""))
    return valuation, row


def close(binary, folder, date, prior=None):
    for action, extra in [
        ("new", ["-prior", prior] if prior else []),
        ("run", []),
        ("sign", ["-by", "Audit"]),
    ]:
        command = [binary, "period", action, "-model", "projection.yaml", "-date", date, *extra]
        result = subprocess.run(command, cwd=folder, text=True, capture_output=True)
        if result.returncode:
            raise RuntimeError(f"{case_command(command)}\n{result.stdout}{result.stderr}")
    return folder / "closes" / date


def case_command(command):
    return " ".join(map(str, command))


def read_cohort(folder):
    with (folder / "ifrs17_cohorts.csv").open(newline="") as source:
        row, = csv.DictReader(line for line in source if not line.startswith("#"))
    return row


def note(folder, text):
    return any(text in (folder / file).read_text()
               for file in ("requirements.yaml", "run_log.txt"))


def reproduce(binary, repo, root, case):
    folder = root / case
    valuation, row = prepare(folder, repo, case)
    first = close(binary, folder, FIRST)
    if case == "horizon":
        print("One-year horizon. Expected a note on policies in force on January 31, 2027.")
        print(f"Horizon note present: {note(first, 'still in force at the horizon')}")
        print(f"Present value of future cash flows: {float(read_cohort(first)['fcf_current']):.2f}")
    elif case == "cohorts":
        (folder / "ifrs17.yaml").write_text(valuation)
        row[0], row[4] = "W-new", "2026-04-01"
        with (folder / "inforce/wl.csv").open("a", newline="") as target:
            csv.writer(target).writerow(row)
        second = close(binary, folder, SECOND, FIRST)
        print("Cleared the whole-block choice. Expected old membership retained, "
              "new membership by product type, and a note about the change.")
        print((second / "groups.csv").read_text(), end="")
        print(f"Cohort method change note present: {note(second, 'contracts already in a cohort keep it')}")
    elif case == "commissions":
        measured = read_cohort(first)
        print("Commissions with explicit heaped elections and chargebacks.")
        print(f"Acquisition cash flows not yet recovered: {float(measured['acquisition_unrecovered']):.2f}")
        print(f"Fulfillment cash flows: {float(measured['fcf_current']):.2f}")
        print("See setup_commissions.py for the policy-year and heaped-election calculations.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("actuarigo", type=Path, help="path to the pinned amd64 executable")
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parents[3],
                        help="repository containing the synthetic test fixture")
    parser.add_argument("--case", choices=("horizon", "cohorts", "commissions", "all"),
                        default="all")
    args = parser.parse_args()
    if args.case == "all":
        cases = ("horizon", "cohorts", "commissions")
    else:
        cases = (args.case,)
    with tempfile.TemporaryDirectory(prefix="ifrs17-setup-") as scratch:
        for case in cases:
            reproduce(args.actuarigo.resolve(), args.repo.resolve(), Path(scratch), case)


if __name__ == "__main__":
    main()
