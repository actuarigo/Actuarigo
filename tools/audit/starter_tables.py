"""The shipped tables under tables/, read as the workbooks lay them out. Rates are copied as written.

A shipped table is long: comment lines starting with #, a header, then one row a rate (tables/README).
"""
import csv


def _rows(path):
    with open(path, newline="", encoding="utf-8-sig") as f:
        rows = [r for r in csv.reader(line for line in f if not line.lstrip().startswith("#")) if r]
    return [c.strip().lower() for c in rows[0]], rows[1:]


def _sex(v):
    return "M" if v.strip().upper() in ("M", "MALE") else "F"


def attained_age_table(path):
    """sex,attained_age,rate as {"M": {age: rate}, "F": {age: rate}}."""
    head, rows = _rows(path)
    s, a, q = head.index("sex"), head.index("attained_age"), head.index("rate")
    out = {"M": {}, "F": {}}
    for r in rows:
        out[_sex(r[s])][int(r[a])] = float(r[q])
    return out


def select_ultimate_table(path, smoker=None):
    """sex[,smoker],issue_age,policy_year,rate as {"M": {issue age: [rate by policy year from 1]}, "F": ...};
    with a smoker column, only the rows whose smoker key is smoker ("" for the composite rows)."""
    head, rows = _rows(path)
    s, ia, py, q = head.index("sex"), head.index("issue_age"), head.index("policy_year"), head.index("rate")
    sm = head.index("smoker") if "smoker" in head else None
    cells = {"M": {}, "F": {}}
    for r in rows:
        if sm is not None and r[sm].strip() != (smoker or ""):
            continue
        cells[_sex(r[s])].setdefault(int(r[ia]), {})[int(r[py])] = float(r[q])
    out = {"M": {}, "F": {}}
    for sex, ages in cells.items():
        for age, ys in ages.items():
            assert sorted(ys) == list(range(1, max(ys) + 1)), f"{path}: issue age {age} has a gap in its policy years"
            out[sex][age] = [ys[y] for y in range(1, max(ys) + 1)]
    return out
