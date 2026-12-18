"""Tie the independent bond replication to one-holding engine projections."""
import argparse
import csv
import json
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory

from replicate import FIELDS, HERE, STARTER, month_of, starter_settings, to_date, yload

RATES = {"coupon_rate", "annual_default_rate", "monthly_default_rate", "annual_book_yield"}
KEYS = {"asset_id", "month", "month_end"}


def write_csv(path, fields, rows):
    with path.open("w", newline="") as f:
        writer = csv.DictWriter(f, fields, lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)


def cases(tmp, floater):
    proj = starter_settings(STARTER)
    pf = next(x for x in proj["asset_portfolios"] if x["name"] == "p_us_fda")
    cl = next(x for x in pf["classes"] if x["type"] == "bonds")
    v = to_date(proj["valuation_date"])
    with (STARTER / cl["file"]).open(newline="") as f:
        reader = csv.DictReader(f)
        header = reader.fieldnames
        bonds = {r["asset_id"]: r for r in reader}
    ids = ["b3_0000", "s3_0005"] + (["f3_0000"] if floater else [])
    for id_ in ids:
        bond = bonds[id_]
        holdings = tmp / (id_ + ".csv")
        write_csv(holdings, header, [bond])
        yield dict(ID=id_, Valuation=v, Scenario=proj["scenarios"]["run"],
                   ScenarioFile=STARTER / proj["scenarios"]["interest"],
                   Months=month_of(bond["maturity_date"], v),
                   Portfolio=dict(Name=pf["name"], Assumptions=STARTER / pf["assumptions"],
                                  Classes=[dict(Name=cl["name"], Type=cl["type"],
                                                Holdings=dict(File=holdings, Layout=STARTER / cl["layout"]),
                                                Assumptions=STARTER / cl["assumptions"])]))

    fixture = yload(HERE / "call_case.yaml")
    bond = dict(fixture["holding"])
    calls = bond.pop("call_prices")
    id_, v = bond["asset_id"], to_date(fixture["valuation_date"])
    holdings = tmp / (id_ + ".csv")
    write_csv(holdings, header, [bond])
    for name in ("portfolio", "class"):
        (tmp / (name + ".yaml")).write_text(json.dumps(fixture[name]))
    call_rows = tmp / "calls.csv"
    call_fields = ["asset_id", "call_date", "call_price"]
    write_csv(call_rows, call_fields, [dict(zip(call_fields, (id_, d, p))) for d, p in sorted(calls.items())])
    call_layout = tmp / "call_layout.yaml"
    call_layout.write_text(json.dumps(dict(
        name="Audit call schedule", record="bond_call_schedule",
        file=dict(type="delimited", delimiter=",", header=True),
        fields={field: dict(column=field) for field in call_fields})))
    scenario = tmp / "interest.yaml"
    tenors = fixture["curve"]["tenors"]
    scenario.write_text(json.dumps(dict(
        name="Audit written rates", file=dict(path="interest.csv"),
        scenario=dict(column="scenario"), time=dict(column="time"),
        tenors=[dict(tenor=t, column=t) for t in tenors])))
    fields = ["scenario", "time"] + tenors
    write_csv(tmp / "interest.csv", fields,
              [dict(zip(fields, [1, t] + rates)) for t, rates in sorted(fixture["curve"]["rows"].items())])
    yield dict(ID=id_, Valuation=v, Scenario=1, ScenarioFile=scenario,
               Months=month_of(bond["maturity_date"], v),
               Portfolio=dict(Name=id_, Assumptions=tmp / "portfolio.yaml",
                              Classes=[dict(Type="bonds",
                                            Holdings=dict(File=holdings, Layout=STARTER / cl["layout"]),
                                            Assumptions=tmp / "class.yaml",
                                            Companions=[dict(File=call_rows, Layout=call_layout)])]))


def read(path):
    with path.open(newline="") as f:
        return {(r["asset_id"], int(r["month"])): r for r in csv.DictReader(f)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--with-floater", action="store_true")
    parser.add_argument("--engine-output", type=Path, help="save the engine export")
    parser.add_argument("--legacy-time-interpolation", action="store_true")
    args = parser.parse_args()
    with TemporaryDirectory(prefix="audit-bonds-") as temp:
        tmp = Path(temp)
        go = tmp / "engine_export.go"
        shutil.copyfile(HERE / "engine_export.go.txt", go)
        engine, replica = tmp / "engine.csv", tmp / "replica.csv"
        inputs = list(cases(tmp, args.with_floater))
        with engine.open("w") as stdout:
            subprocess.run(["go", "run", str(go)], cwd=STARTER.parents[3], text=True,
                           input=json.dumps(inputs, default=str), stdout=stdout, check=True)
        if args.engine_output:
            shutil.copyfile(engine, args.engine_output)
        cmd = [sys.executable, "-B", str(HERE / "replicate.py"), "--output", str(replica)]
        if args.with_floater:
            cmd.append("--with-floater")
        if args.legacy_time_interpolation:
            cmd.append("--legacy-time-interpolation")
        subprocess.run(cmd, check=True)
        e, r = read(engine), read(replica)
        failures = 0
        for case in sorted(inputs, key=lambda c: c["ID"] == "f3_0000"):
            id_ = case["ID"]
            n, tail, worst, case_failures, dollar_failures = 0, 0, 0.0, 0, 0
            active = [k for k in r if k[0] == id_]
            for k in active:
                actual, expected = e[k], r[k]
                for field in FIELDS:
                    a, b = actual[field], expected[field]
                    if field in KEYS or not a or not b:
                        passed = a == b
                    else:
                        delta = abs(float(a) - float(b))
                        if field not in RATES:
                            worst = max(worst, delta)
                        passed = delta <= (1e-10 if field in RATES else .01)
                    n += 1
                    if not passed:
                        case_failures += 1
                        dollar_failures += field not in KEYS | RATES
                        print(f"FAIL {k} {field}: engine {a!r}, replication {b!r}")
            for m in range(len(active) + 1, case["Months"] + 1):
                row = e[id_, m]
                for field in FIELDS:
                    if field in KEYS:
                        continue
                    tail += 1
                    if row[field] not in {"", "0"}:
                        case_failures += 1
                        print(f"FAIL {(id_, m)} {field}: nonzero engine value {row[field]!r} after payoff")
            print(f"{id_}: {len(active)} months, {n} cells, {tail} tail checks, "
                  f"max dollar difference ${worst:.10f}, {case_failures} differences above tolerance "
                  f"({dollar_failures} monetary)")
            failures += case_failures
    return int(failures > 0)


if __name__ == "__main__":
    raise SystemExit(main())
