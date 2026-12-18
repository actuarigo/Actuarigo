"""Run the FDA comparison and pass reserve-free state to the rebuild."""
import argparse
import csv
import subprocess
from collections import Counter
from pathlib import Path

from fixtures import HERE, read_rows, write_rows


OPENING = "id policy_count account_value_per_policy opening_cash_value_total minimum_cash_value".split()
MONTHLY = ("month credited_rate account_value_eom death_benefit_per_policy_bom cash_value_inforce_eom "
           "cash_value_per_policy_eom glwb_benefit_base").split()
NAMES = {
    "cash_value_floor": "cash_value", "surrender": "surrender", "annuitization": "annuitization",
    "free_then_surrender": "withdrawal", "free_then_annuitization": "withdrawal_annuitization",
    "lifetime_income": "income", "no_inforce": "",
}
RUNS = ("typical", "featured", "cohort_starter", "cohort_synthetic")


def normalize(path, destination):
    destination.mkdir(exist_ok=True)
    opening = read_rows(path/"policy_summary.csv")
    write_rows(destination/"opening_nonreserve.csv", [{k: r[k] for k in OPENING} for r in opening])
    for p in opening:
        name = p["id"]+"_cashflows.csv"
        detail = read_rows(path/name)
        write_rows(destination/name, [
            {**{k: r[k] for k in MONTHLY if k in r}, "inforce_eom": (detail[j+1]["inforce_bom"]
                    if j+1 < len(detail) else p["end_inforce"])} for j,r in enumerate(detail)])


def near(a, b, count=1.0):
    return abs(a-b) <= max(.01*count, abs(b)*1e-6)


def compare(case, out):
    totals = Counter()
    tied = Counter()
    rebuilt = engine = 0.0
    for r in read_rows(out/"rebuilt"/(case+".csv")):
        rid, month = r["id"], int(r["month"])
        run = case if case != "cohort" else ("cohort_starter" if r["plan_code"]=="SPDA7" else "cohort_synthetic")
        path = out/("engine_"+run)/run
        if month == 0:
            summary = next(s for s in read_rows(path/"policy_summary.csv") if s["id"] == rid)
            if case != "cohort":
                detail = read_rows(path/(rid+"_cashflows.csv"))
            n = float(summary["policy_count"])
            a, b = float(r["reserve_total"]), float(summary["opening_reserve"])
            rebuilt += a
            engine += b
            checks = {"reserve": near(a,b,n),
                      "band": ("band "+r["band"]) in summary["reserve_method"],
                      "payable_cash": near(float(r["cash_value_floor"]),
                                           float(summary["opening_cash_value_total"])/n)}
        else:
            row = detail[month-1]
            n = float(r["inforce"])
            a,b = float(r["reserve_total"]), float(row["reserve_eom"])
            result = row["carvm_binding_duration"].split("@")
            checks = {"reserve": near(a,b,n), "binding": NAMES[r["winning_stream"]]==result[0]}
            if result[0] and r["months_to_winning_election"]:
                expected = float(r["months_to_winning_election"])+int(summary["duration_months_at_start"])+month
                checks["duration"] = expected == round(float(result[1])*12)
            if n:
                checks["payable_cash"] = near(float(r["cash_value_floor"]),
                                             float(row["cash_value_per_policy_eom"]))
        totals.update(checks.keys())
        tied.update(k for k, ok in checks.items() if ok)
    print(case, f"{sum(tied.values())}/{sum(totals.values())}",
          f"opening {rebuilt:.6f}/{engine:.6f}",
          ", ".join(f"{k} {tied[k]}/{n}" for k,n in totals.items()))
    return tied == totals


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("engine", type=lambda p: Path(p).resolve())
    p.add_argument("out", type=lambda p: Path(p).resolve())
    args = p.parse_args()
    out = args.out
    fixtures = out/"fixtures"
    subprocess.run(["python3","-B",HERE/"fixtures.py",fixtures],check=True)
    for run in RUNS:
        engine_out = out/("engine_"+run)
        subprocess.run([args.engine,"-projection",fixtures/(run+"_projection.yaml"),
                        "-financials","none","-nonforfeiture","none",
                        "-detail","all","-seriatim","-out",engine_out],check=True)
        normalize(engine_out/run,out/("clean_"+run))
    subprocess.run(["python3","-B",HERE/"rebuild.py","--out",out/"rebuilt",
                    "--typical-detail",out/"clean_typical",
                    "--featured-detail",out/"clean_featured",
                    "--starter-cohort-detail",out/"clean_cohort_starter",
                    "--synthetic-cohort-detail",out/"clean_cohort_synthetic"],check=True)
    return 0 if all([compare(case,out) for case in ("typical","featured","cohort")]) else 1


if __name__ == "__main__":
    raise SystemExit(main())
