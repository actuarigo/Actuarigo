"""Raw indexed-product prospective reserves and strict output comparisons.

The monthly streams passed here are independently projected from fixture inputs.
Engine columns are used only by compare_rows as observed values.
"""

import csv
import math
import os


def prospective(rows, annual_rate, kind, horizon=False):
    """Directly sum future outgo less premiums at each valuation month end."""
    v = (1 + annual_rate) ** (-1 / 12)
    flow = []
    for row in rows:
        if kind == "fia":
            outgo = (row["death_benefits"] + row["surrenders"] +
                     row["annuitization_av"] + row["expenses"] +
                     row["commissions"] - row["premiums"])
        else:
            outgo = (row["death_benefits"] + row["surrenders"] +
                     row["expenses"] + row["commissions"] -
                     row["premiums"] + row.get("new_loans", 0.0) -
                     row.get("loan_netting", 0.0))
        # an indexed contract's hedge (OB2): the options bought are outgo, their payoff income
        outgo += row.get("hedge_cost", 0.0) - row.get("hedge_payoff", 0.0)
        flow.append(outgo)
    # A horizon surrender is included in the last row, but paid at its end.
    # All other flows occur at the basis' uniform mid-month timing.
    end_paid = rows[-1]["surrenders"] - (rows[-1].get("_ordinary_surrenders", rows[-1]["surrenders"])) if horizon else 0.0
    end_net = rows[-1].get("_horizon_loan_netting", 0.0) if horizon else 0.0
    flow[-1] -= end_paid - end_net
    powers = [v ** t for t in range(len(rows) + 1)]
    def at(month):
        payment = (end_paid - end_net) * powers[len(rows) - month] if month < len(rows) else 0.0
        return math.fsum(x * powers[t - month] * v ** 0.5 for t, x in enumerate(flow[month:], month)) + payment
    return at(0), [at(t + 1) for t in range(len(rows))]


def read_unique(path, expected_ids, name=None):
    """The rows of an output CSV by ID; name is how a FAIL line names the file (default its path)."""
    with open(path) as f:
        records = list(csv.DictReader(f))
    ids = [r["id"] for r in records]
    if len(ids) != len(set(ids)) or set(ids) != set(expected_ids):
        print(f"FAIL: {name or path}: output IDs incomplete or duplicated")
        raise ValueError(f"{path}: missing, extra or duplicate IDs: expected {sorted(expected_ids)}, got {ids}")
    return {r["id"]: r for r in records}


def compare(want, cell, label, tol):
    if not math.isfinite(want):
        print(f"FAIL: {label}: nonfinite expectation")
        raise ValueError(f"{label}: nonfinite expectation {want!r}")
    try:
        have = float(cell)
    except (TypeError, ValueError) as exc:
        print(f"FAIL: {label}: invalid output")
        raise ValueError(f"{label}: invalid output {cell!r}") from exc
    if not math.isfinite(have):
        print(f"FAIL: {label}: nonfinite output")
        raise ValueError(f"{label}: nonfinite output {cell!r}")
    diff = abs(want - have) / max(1.0, abs(want))
    return diff, diff <= tol


def mutation_probes(summary_path, ids, chosen_id, expected, scratch):
    """Corrupt a real output CSV and route each mutation through the same guards."""
    with open(summary_path) as f:
        reader = csv.DictReader(f)
        fields, rows = reader.fieldnames, list(reader)
    assert set(ids) == {r["id"] for r in rows}
    target = next(r for r in rows if r["id"] == chosen_id)
    original = target["opening_reserve"]
    for label, changed in (("amount", [dict(r, opening_reserve=str(float(original) + max(100.0, abs(expected)))) if r["id"] == chosen_id else r for r in rows]),
                           ("NaN", [dict(r, opening_reserve="NaN") if r["id"] == chosen_id else r for r in rows]),
                           ("missing", [r for r in rows if r["id"] != chosen_id]),
                           ("duplicate", rows + [target])):
        path = os.path.join(scratch, f"probe_{label}.csv")
        with open(path, "w") as f:
            writer = csv.DictWriter(f, fieldnames=fields)
            writer.writeheader()
            writer.writerows(changed)
        try:
            # Named without the scratch folder's random parent, so the log reads the same every run.
            name = os.path.join(os.path.basename(os.path.normpath(scratch)), f"probe_{label}.csv")
            observed = read_unique(path, ids, name)
            if compare(expected, observed[chosen_id]["opening_reserve"], f"{label} probe", 1e-6)[1]:
                raise AssertionError(f"{label} output passed")
        except ValueError:
            if label not in ("NaN", "missing", "duplicate"):
                raise
    try:
        compare(float("nan"), original, "expectation probe", 1e-6)
    except ValueError:
        pass
    else:
        raise AssertionError("NaN expectation passed")
    print("probes: changed amount, NaN, missing ID, duplicate ID and nonfinite expectation all rejected")
