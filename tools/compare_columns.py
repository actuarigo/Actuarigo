#!/usr/bin/env python3
"""Compares two output trees written by tools/run_outputs.sh column by column.

    python3 tools/compare_columns.py BASE NEW

Every CSV file is compared column by column, by header name: a column in both
trees must hold the same text in every row, and both must have the same rows.
A column present only in NEW is a difference unless it is one of:
  - every value 0 (or blank, or "none"): a ceded column on a line with no
    reinsurance, or the reinsurance file of such a line;
  - a net column equal to the gross column(s) it nets (NET_OF below): on a
    line with no reinsurance, net is gross.
A column present only in BASE is always a difference. Any other file is
compared byte for byte. Exits 1 if anything differs.

tools/compare_outputs.sh lists the files that differ at all; this script says
whether the only differences are the new columns allowed above."""
import csv
import os
import sys

# A new net column and the gross column(s) whose sum it must equal when the
# line has no reinsurance.
NET_OF = {
    # aggregate_cashflows.csv
    "net_premiums": ["premiums"],
    "net_death_benefits": ["death_benefits"],
    "net_surrenders": ["surrenders"],
    "net_reserves": ["reserve_eom", "reserves"],
    "reserve_net_of_all_reinsurance": ["reserve_eom"],
    "reserve_net_of_coinsurance": ["reserve_eom"],
    "net_cash_flow_after_reinsurance": ["net_cash_flow"],
    # aggregate_summary.csv, scenario_summary.csv, sensitivity_summary.csv, policy_summary.csv
    "pv_net_premiums": ["pv_premiums"],
    "pv_net_death_benefits": ["pv_death_benefits"],
    "pv_net_surrenders": ["pv_surrenders"],
    "pv_net_annuity_payments": ["pv_annuity_payments"],
    "pv_net_expenses": ["pv_expenses"],
    "pv_net_after_reinsurance": ["pv_outgo_less_premiums", "pv_net"],
    "opening_reserve_net_of_all_reinsurance": ["opening_reserve"],
    "opening_reserve_net_of_coinsurance": ["opening_reserve"],
    # income statements and balance sheets
    "net_benefits": ["death_benefits+surrenders+annuity_payments"],
    "gross_reserves": ["reserves"],
}
TOL = 2e-6  # for a net column that is a sum of gross columns, each written to 6 decimals


def read(path):
    with open(path, newline="") as f:
        rows = list(csv.reader(f))
    return (rows[0], rows[1:]) if rows else ([], [])


def zero(v):
    if v.strip() in ("", "none"):
        return True
    try:
        return float(v) == 0
    except ValueError:
        return False


def num(v):
    try:
        return float(v)
    except ValueError:
        return None


def matches_gross(name, col, head, rows):
    """Whether new column col (index) equals one of the gross columns it nets."""
    for spec in NET_OF.get(name, []):
        parts = spec.split("+")
        if not all(p in head for p in parts):
            continue
        idx = [head.index(p) for p in parts]
        ok = True
        for r in rows:
            got = num(r[col])
            vals = [num(r[i]) for i in idx]
            if got is None or None in vals:
                ok = r[col] == (r[idx[0]] if len(idx) == 1 else None)
            elif len(idx) == 1:
                ok = got == vals[0]
            else:
                ok = abs(got - sum(vals)) <= TOL * max(1.0, abs(got))
            if not ok:
                break
        if ok:
            return spec
    return None


def compare_csv(rel, base, new, out):
    bh, br = read(base)
    nh, nr = read(new)
    if len(br) != len(nr):
        out.append(f"rows differ:   {rel} ({len(br)} vs {len(nr)})")
        return
    for c in bh:
        if c not in nh:
            out.append(f"column gone:   {rel}: {c}")
            continue
        i, j = bh.index(c), nh.index(c)
        for k, (a, b) in enumerate(zip(br, nr)):
            if a[i] != b[j]:
                out.append(f"differs:       {rel}: {c}, row {k + 2}: {a[i]} vs {b[j]}")
                break
    allowed = []
    for j, c in enumerate(nh):
        if c in bh:
            continue
        if all(zero(r[j]) for r in nr):
            allowed.append(c + " (0)")
            continue
        spec = matches_gross(c, j, nh, nr)
        if spec:
            allowed.append(f"{c} (= {spec})")
            continue
        out.append(f"new column:    {rel}: {c} is not 0 and not its gross column")
    return allowed


def files(root):
    out = set()
    for d, _, fs in os.walk(root):
        for f in fs:
            out.add(os.path.relpath(os.path.join(d, f), root))
    return out


def main():
    if len(sys.argv) != 3:
        sys.exit("usage: tools/compare_columns.py BASE NEW")
    base, new = sys.argv[1], sys.argv[2]
    diffs, gained = [], {}
    bf, nf = files(base), files(new)
    for rel in sorted(bf | nf):
        if rel not in nf:
            diffs.append(f"only in base:  {rel}")
        elif rel not in bf:
            diffs.append(f"only in new:   {rel}")
        elif rel.endswith(".csv"):
            allowed = compare_csv(rel, os.path.join(base, rel), os.path.join(new, rel), diffs)
            if allowed:
                gained[rel] = allowed
        else:
            with open(os.path.join(base, rel), "rb") as a, open(os.path.join(new, rel), "rb") as b:
                if a.read() != b.read():
                    diffs.append(f"differs:       {rel}")
    cols = sorted({c for v in gained.values() for c in v})
    print(f"{len(gained)} files gained only allowed columns: {', '.join(cols) if cols else 'none'}")
    for d in diffs:
        print(d)
    print("no other differences" if not diffs else f"{len(diffs)} differences")
    sys.exit(1 if diffs else 0)


main()
