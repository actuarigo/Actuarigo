"""Generate the FIA audit model and normalized input contract metadata."""
import argparse
import csv
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
STARTER = ROOT / "examples/starter/model/config"
MORT = ROOT / "tables/USA_Mortality/2012_iam_period_anb.csv"
VAL_DATE = "2025-12-31"
CHARGES = [.09, .08, .07, .06, .05, .04, .03]
COMMON = {"free": .10, "charges": CHARGES, "purchase_rate": .015,
          "min_rate": .01, "risk_free": .04, "volatility": .20,
          "current_rates_if_better": True, "horizon": 3, "valuation_guarantee_years": 1}
TYPICAL = {"policy_fee": 0, "mva": False, "maturity_age": 95,
           "strategies": {"INDEX": {"months": 12, "cap": .06, "floor": 0.,
                                    "growth": .05, "dividend": 0.},
                          "FIXED": {"declared": .0325, "floor": .01}}}
FEATURED = {"policy_fee": 72, "mva": True, "maturity_age": 95,
            "strategies": {"INDEX": {"months": 12, "cap": .068, "floor": .005,
                                     "growth": .05, "dividend": 0.},
                           "LONG": {"months": 24, "cap": .135, "floor": .012,
                                    "growth": .075, "dividend": 0.},
                           "FIXED": {"declared": .036, "floor": .012}}}
BANDS = [(2019, 2021, "AG35-old", .0425, .05),
         (2022, 2023, "AG35-middle", .039, .052),
         (2024, 2025, "AG35-new", .047, .048)]


def write_rows(path, rows):
    with path.open("w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)


def models():
    with (STARTER / "inforce/bermuda_fia.csv").open(newline="") as f:
        records = list(csv.DictReader(f))
    opening = records[0].copy()
    opening.update(id="AUD_FIA_FEATURED", strategies="INDEX|LONG|FIXED",
                   strategy_values="69585.16|28000.00|55474.64",
                   strategy_current_rates="0.077|0.115|0.037",
                   strategy_term_returns_to_date="0.14|-0.08|",
                   term_months_elapsed="")
    # Stratify by issuer cohort and alternate sexes; spread selected ages within each stratum.
    candidates = []
    for year in range(2019, 2026):
        for j in range(4 if year < 2023 else 3):
            sex = ("M", "F")[j % 2]
            group = sorted((r for r in records[1:] if r["issue_date"].startswith(str(year))
                            and r["sex"] == sex), key=lambda r: int(r["issue_age"]))
            candidates.append(group[round((len(group)-1)*(j+.5)/4)])
    return {"typical": ([records[0]], TYPICAL), "featured": ([opening], FEATURED),
            "cohort": (candidates, TYPICAL)}


def yaml_assumptions(plan):
    lines = [
        "format_version: 2", "basis_name: fia_audit", f"maturity_age: {plan['maturity_age']}",
        f"mortality: {{table: {MORT}, scalar: 1.00}}",
        "lapse: {rates_by_policy_year: [0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.25, 0.08]}",
        "fixed_indexed_annuity:", "  premium_type: single", "  strategies:"]
    for name, s in plan["strategies"].items():
        lines += [f"    - name: {name}"]
        if "months" in s:
            lines += ["      method: cap", f"      term_months: {s['months']}",
                      f"      cap_by_policy_year: [{s['cap']}]",
                      f"      floor: {s['floor']}", f"      index: {name}"]
        else:
            lines += ["      method: fixed", f"      declared_rate_by_policy_year: [{s['declared']}]",
                      f"      floor: {s['floor']}"]
    lines += ["  contract:", f"    policy_fee: {plan['policy_fee']}",
              "    free_withdrawal: 0.10", f"    surrender_charge_by_policy_year: {CHARGES}",
              "    minimum_cash_value: {premium_pct: 0.875, rate: 0.01}",
              f"    annuitization_purchase: {{mortality: {MORT}, rate: 0.015, current_rates_if_better: true}}"]
    if plan["mva"]:
        lines += ["    partial_withdrawal_by_policy_year: [0.03]",
                  "    market_value_adjustment:",
                  "      market_rate: {tenor: 5y, spread: 0.015}",
                  "      reference_rate: 0.027",
                  "      period_months: 120",
                  "      floor: -0.10", "      cap: 0.10"]
    return "\n".join(lines)+"\n"


def make(directory):
    directory.mkdir(parents=True, exist_ok=True)
    bands = [
        'label: {valuation_basis: "US statutory, legacy formulaic", regulatory_regime: "US statutory (NAIC), unvetted"}',
        "products:", "  fia:", "    bands:"]
    for lo, hi, name, surrender, plan_a in BANDS:
        bands += [f"      - name: {name}", f"        issued_from: {lo}-01-01",
                  f"        issued_to: {hi}-12-31", f"        mortality: {MORT}",
                  f"        surrender_rate: {{fixed: {surrender}}}",
                  f"        plan_a_rate: {{fixed: {plan_a}}}",
                  "        annuity_rate_basis: issue_year", "        ag35_method: carvm_umv",
                  "        ag35_pricing: {risk_free: 0.04, volatility: 0.20, grid_points: 64, integration_points: 32}",
                  "        options: {stream_horizon_years: 3, guarantee_duration_years: 1}"]
    (directory / "legacy_basis.yaml").write_text("\n".join(bands)+"\n")
    (directory / "indices.yaml").write_text(
        """name: Audit deterministic index levels
file: {path: indices.csv}
scenario: {column: scenario}
time: {column: month}
indices:
  - {index: INDEX, column: INDEX}
  - {index: LONG, column: LONG}
""")
    write_rows(directory / "indices.csv", [
        {"scenario": 1, "month": m, "INDEX": 100*1.05**(m/12),
         "LONG": 100*1.075**(m/12)} for m in range(721)])
    for case, (records, plan) in models().items():
        write_rows(directory / f"{case}.csv", records)
        (directory / f"{case}.json").write_text(json.dumps(COMMON | plan, indent=2)+"\n")
        (directory / f"{case}_assumptions.yaml").write_text(yaml_assumptions(plan))
        (directory / f"{case}_projection.yaml").write_text(
            f"""format_version: 2
valuation_date: {VAL_DATE}
horizon_years: {1 if case == "cohort" else 60}
time_step: monthly
cash_flow_timing: 0.5
scenarios: {{interest: {STARTER / "scenarios/interest_scenarios.yaml"}, index: indices.yaml, run: 1}}
lines_of_business:
  - name: {case}
    product: fia
    inforce: {case}.csv
    inforce_layout: {STARTER / "inforce/indexed_annuity_layout.yaml"}
    assumptions: {case}_assumptions.yaml
    reserve_method: us_stat
    statutory_basis: legacy_basis.yaml
""")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("directory", type=Path)
    make(p.parse_args().directory)
