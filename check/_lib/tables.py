"""One sex of a shipped combined table, as the one-sex file it was built from.

tables/ ships each table with both sexes in one file (tools/combine_tables.py):
age,male,female, or a sex key column before issue_age. The check scripts read
one sex at a time; one_sex writes that sex's rows, in the one-sex layout, to a
temporary file and returns its path, so a script's own parser reads it as it
read the one-sex file. Rates are copied as written.
"""

import csv
import os

from .scratch import mkdtemp

_dir = mkdtemp(prefix="check_tables_")


def one_sex(path, sex, header=None):
    """The one-sex file of path for sex (M/F or male/female).

    header is the header written for an age,male,female file's half
    (default age,ultimate; a one-year improvement scale gives its year).
    """
    male = sex.strip().upper() in ("M", "MALE")
    rows = decrement_rows(path)
    head = [c.strip().lower() for c in rows[0]]
    if head[1:] in (["male", "female"], ["m", "f"]):
        out = [header or ["age", "ultimate"]] + [[r[0], r[1 if male else 2]] for r in rows[1:]]
    elif head[0] == "sex":
        want = "M" if male else "F"
        out = [rows[0][1:]] + [r[1:] for r in rows[1:] if r[0].strip().upper() in (want, "MALE" if male else "FEMALE")]
    else:
        raise SystemExit(f"{path}: not a combined table (age,male,female or sex,...)")
    p = os.path.join(_dir, f"{os.path.basename(path)}.{'male' if male else 'female'}.csv")
    with open(p, "w", newline="") as f:
        csv.writer(f, lineterminator="\n").writerows(out)
    return p


# The standard tables (TB5): every liability table but the select-and-ultimate
# ones is long, its index columns, any key columns, and one rate column
# (assumptions/standardtable.go). These read one into the shapes the checks
# use, rates copied as written; a gap between rows steps from the row before,
# as the engine reads it.

def _standard(path):
    with open(path, newline="", encoding="utf-8-sig") as source:
        rows = [r for r in csv.reader(line for line in source if not line.lstrip().startswith("#")) if r]
    head = [c.strip().lower() for c in rows[0]]
    return head, rows[1:]


def by_issue_age_and_year(path, keys=()):
    """issue_age,policy_year,rate (after the key columns keys, in order) as
    {issue age: [rate by policy year from 1]} ({(key values..., issue age):
    [...]} with keys), each issue age's years dense to its last row."""
    head, rows = _standard(path)
    ia, py, rate = head.index("issue_age"), head.index("policy_year") if "policy_year" in head else -1, head.index("rate")
    ks = [head.index(k) for k in keys]
    cells = {}
    for r in rows:
        k = tuple(r[i].strip() for i in ks) + (int(r[ia]),)
        cells.setdefault(k, {})[int(r[py]) if py >= 0 else 1] = float(r[rate])
    out = {}
    for k, ys in cells.items():
        last, row = max(ys), []
        for y in range(1, last + 1):
            row.append(ys[y] if y in ys else (row[-1] if row else ys[min(ys)]))
        out[k if keys else k[0]] = row
    return out


def by_age_per_sex(path):
    """sex,attained_age,rate (a one-year improvement scale per sex) as
    {age: (male, female)}."""
    head, rows = _standard(path)
    sex, age, rate = head.index("sex"), head.index("attained_age"), head.index("rate")
    out = {}
    for r in rows:
        m = r[sex].strip().upper() in ("M", "MALE")
        pair = out.setdefault(int(r[age]), [None, None])
        pair[0 if m else 1] = float(r[rate])
    return {a: tuple(p) for a, p in out.items()}


def decrement_rows(path, *, sex_columns=False):
    """Convert a generic decrement grid into rows for the independent
    oracles' select/ultimate and attained-age calculations. Keep rate text."""
    head, rows = _standard(path)
    if "rate" not in head:
        return [head, *rows]
    if "issue_age" in head and "policy_year" in head:
        y, q = head.index("policy_year"), head.index("rate")
        keep = [i for i in range(len(head)) if i not in (y, q)]
        grid = {}
        for row in rows:
            k = tuple(row[i] for i in keep)
            grid.setdefault(k, {})[int(row[y])] = row[q]
        n = max(map(max, grid.values()))
        return [
            [head[i] for i in keep] + [f"dur{y}" for y in range(1, n)] + ["ultimate"],
            *(list(k) + [ys[y] for y in range(1, n + 1)] for k, ys in grid.items()),
        ]
    if "attained_age" in head:
        if sex_columns and set(head) == {"sex", "attained_age", "rate"}:
            sex, age, q = (head.index(n) for n in ("sex", "attained_age", "rate"))
            by_age = {}
            for row in rows:
                by_age.setdefault(row[age], {})[row[sex].lower()[0]] = row[q]
            return [["age", "male", "female"], *([age, rates["m"], rates["f"]] for age, rates in by_age.items())]
        renamed = {"attained_age": "age", "rate": "ultimate"}
        return [[renamed.get(h, h) for h in head], *rows]
    return [head, *rows]


def decrement_dicts(path, *, sex_columns=False):
    fields, *rows = decrement_rows(path, sex_columns=sex_columns)
    return [dict(zip(fields, row)) for row in rows]
