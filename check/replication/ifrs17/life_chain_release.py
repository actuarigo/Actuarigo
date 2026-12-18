#!/usr/bin/env python3
"""Margin released at each later close of the IFRS 17 life chain, from raw inputs.

These calculations have not been vetted. Do not rely on them for valuation reporting.

Usage: python3 life_chain_release.py MODEL_DIRECTORY

MODEL_DIRECTORY is the life chain's retained fixture (TestAuditIFRS17LifeLaterChain
with IFRS17_S4_RUNS set: <runs>/life/testdata/reporting/ifrs17), with its store and
signed closes. For every term, whole life and coinsured term cohort (measured gross)
at every close after the first, it rebuilds from the raw inputs each signed close
snapshotted (the in-force file and assumption file of each line, read from the store
by their sha256 in inputs.csv; the mortality and improvement tables; the market files'
quoted curves):

- coverage units: policies in force at the start of each month times the death
  benefit a death that month pays (the rule #526 implemented; on these level-face
  contracts the face), projected per record by check/_lib/term_raw.py and
  whole_life_raw.py (no cash values: the closes run with no nonforfeiture basis);
- the units provided in the period: the prior close's projection of the cohort's
  records then in it, its first months up to this close, undiscounted;
- the present value of future units: this close's projection of the cohort's
  records, each month's units at the start of the month on the locked-in curve
  (IFRS 17 B119, D14): the quoted curve of the close that first recognized the
  cohort, rolled on its own forwards to this close (D11);
- the release: the margin before release times provided / (provided + future).

The margin before release is the signed close's own (its closing margin plus its
release): this check makes the release fraction independent, not the margin's
other movements (later_closes.py recomputes accretion independently). A cohort
first recognized at this close releases nothing (D15). The future units' present
value is also compared with the close's own locked-in coverage units.

No engine library is imported and no engine output feeds a calculation: the
close's files are read only for comparison. Exit 1 on any difference above
1e-9 relative (a cent floor).
"""
import datetime as dt
import shutil
import sys
from pathlib import Path

import yaml

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
sys.path.insert(0, str(REPO / "check"))
from independent_ifrs17 import (groups_of, life_flows, quoted, rolled, rows,  # noqa: E402
                                scalar, spots)

LINES = {"term": "term", "wl": "wl", "term_coins": "term"}
HORIZON = 15 * 12  # the fixture valuation's horizon_years
TOLERANCE = 1e-9


def months(a, b):
    a, b = dt.date.fromisoformat(a), dt.date.fromisoformat(b)
    return (b.year - a.year) * 12 + b.month - a.month


def snapshot(model, close):
    """A close's own inputs, by role and file: the store blob of each."""
    out = {}
    for r in rows(close / "inputs.csv"):
        blob = model / "store" / "blobs" / r["sha256"][:2] / r["sha256"]
        out[r["role"], Path(r["file"]).name] = blob
    return out


def projected(model, close):
    """Each life line's monthly flows per record at the close, from its snapshotted
    in-force and assumption files. A snapshot assumption file is placed beside the
    original so that its relative table paths read the same."""
    inputs = snapshot(model, close)
    projection = yaml.safe_load((model / "projection.yaml").read_text())
    out = {}
    for line in projection["lines_of_business"]:
        if line["name"] not in LINES:
            continue
        original = model / line["assumptions"]
        basis = original.parent / f".{close.name}.{original.name}"
        shutil.copyfile(inputs["assumptions", original.name], basis)
        try:
            recs = rows(inputs["inforce", Path(line["inforce"]).name])
            out[line["name"]] = life_flows(LINES[line["name"]], recs, REPO / "testdata", REPO, basis,
                                           HORIZON, 1.0, close.name)
        finally:
            basis.unlink()
    return out


def units(flows, ids):
    path = [0.0] * HORIZON
    for i in ids:
        for t, f in enumerate(flows[i][:HORIZON]):
            path[t] += f["units"]
    return path


def main():
    model = Path(sys.argv[1]).resolve()
    closes = sorted(p for p in (model / "valuations" / "closes").iterdir()
                    if (p / "SIGNED").exists())
    if len(closes) < 2:
        raise SystemExit("need at least two signed closes")
    flows = {c.name: projected(model, c) for c in closes}
    curve = {c.name: spots(quoted(snapshot(model, c)["input:market", f"{c.name}.yaml"], "ifrs_rf"), 16 * 12)
             for c in closes}
    formed = {}
    for c in closes:
        for r in rows(c / "groups.csv"):
            if r["line"] in LINES:
                formed[r["unit"]] = min(formed.get(r["unit"], r["formed"]), r["formed"])
    failures, compared = [], 0
    print("close\tcohort\tprovided\tfuture_pv\tfuture_pv_close\tmargin_before\trelease\trelease_close\tdifference")
    for prior, close in zip(closes, closes[1:]):
        n = months(prior.name, close.name)
        for line in LINES:
            before, now = groups_of(prior, {line}), groups_of(close, {line})
            for unit in sorted(set(now.values())):
                node = f"ifrs17/csm/unit={unit}"
                shown, closing = scalar(close, node + "/release"), scalar(close, node)
                opened = [i for i, u in before.items() if u == unit]
                if formed[unit] >= close.name or not opened:
                    want, provided, future = 0.0, 0.0, float("nan")  # D15: recognized in the period
                    future_close = float("nan")
                else:
                    provided = sum(units(flows[prior.name][line], opened)[:n])
                    lock = rolled(curve[formed[unit]], months(formed[unit], close.name))
                    path = units(flows[close.name][line], [i for i, u in now.items() if u == unit])
                    future = sum(x * lock(t) for t, x in enumerate(path))
                    future_close = scalar(close, f"ifrs17/fcf_locked/unit={unit}/cu_future")
                    share = provided / (provided + future) if provided + future else 1.0
                    want = (closing + shown) * share
                    compared += 1
                    if abs(future - future_close) > TOLERANCE * max(1.0, abs(future)):
                        failures.append((close.name, unit, "future coverage units", future, future_close))
                if abs(want - shown) > TOLERANCE * max(1.0, abs(want)) + 0.005 * (want == 0):
                    failures.append((close.name, unit, "margin release", want, shown))
                print(close.name, unit, f"{provided:.2f}", f"{future:.2f}", f"{future_close:.2f}",
                      f"{closing + shown:.2f}", f"{want:.6f}", f"{shown:.6f}", f"{shown - want:.6f}", sep="\t")
    for f in failures:
        print("FAIL", *f, sep="\t")
    print(f"{compared} releases rebuilt from coverage units across {len(closes) - 1} later closes, "
          f"{len(failures)} failures")
    return 1 if failures else 0


if __name__ == "__main__":
    raise SystemExit(main())
