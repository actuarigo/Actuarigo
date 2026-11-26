#!/usr/bin/env python3
"""Combine one-cell table files into one keyed file, or split one back.

The engine reads a table with a column per sex (age,male,female) or with
key columns (sex, smoker, uw_class) before its age column, one block of
rows per combination (assumptions/mortality.go, ReadSelectUltimateCSV;
improvement scales in assumptions/improvement.go). This script builds
those files from one file per cell, copying every rate as written, and
checks that splitting the result back gives the original rates exactly.

  combine_tables.py columns MALE.csv FEMALE.csv OUT.csv
      age,male,female from two two-column files on the same ages
      (an ultimate-only table, or a one-year improvement scale).

  combine_tables.py keyed KEYS OUT.csv CELL=FILE [CELL=FILE ...]
      KEYS names the key columns ("sex" or "sex,smoker,uw_class"); each
      CELL gives the cell's key values in that order, ":"-separated
      ("M", "M:NS:preferred"; an empty value is the composite). Every
      FILE has the same header (issue_age,dur1,...,ultimate or
      age,ultimate, or age,<year>,... for a scale).

      A FILE ending in .xml is an SOA table database file (XTbML, as
      downloaded from mort.soa.org): a select and ultimate table becomes
      issue_age,dur1,...,durN,ultimate, one row per select issue age with
      the ultimate rate at issue age + N; an ultimate-only table becomes
      age,ultimate. The select grid must be full (every issue age has
      every duration) and the ultimate must cover every row's issue age
      + N; the rates are copied as written and checked back against the
      XTbML. Ultimate rates below the first issue age + N are not carried:
      no life on the table reaches them.

      FILE.xml@LO-HI carries only the select issue ages LO to HI, for a
      table whose select grid is ragged outside them (the 2001 CSO: smoker
      distinct rows below issue age 16 start at the duration that reaches
      age 16, and rows above issue age 95 stop at age 120, so they have no
      ultimate rate at issue age + 25). Inside LO to HI the grid must be
      full; the script prints how many published select rows it left out.

      FILE.xml@LO-HI^COMPOSITE.xml also writes rows for the issue ages
      below LO, from COMPOSITE.xml's first issue age (the same sex's
      composite table), so that a smoker distinct or preferred block
      covers juveniles (OT1d). A cell at an attained age below LO is the
      composite table's select rate at that issue age and duration; from
      age LO it is FILE.xml's own select rate where the SOA publishes one
      for that issue age (the 2001 CSO, LO = 16), and otherwise FILE.xml's
      ultimate rate at the attained age (the 2017 CSO and 2015 VBT, LO =
      18, whose ultimate tables start at 18). The ultimate column is
      FILE.xml's ultimate rate at issue age + N. Every rate is copied as
      written; no rate is computed.

  combine_tables.py split IN.csv OUTDIR [HEADER]
      the reverse: one file per sex column or per block, named by its
      key values. HEADER is the header written for an age,male,female
      file's halves (default age,ultimate).

Only the standard library; run with python3 -I.
"""

import csv
import os
import re
import sys
import xml.etree.ElementTree as ET

KEYS = ("sex", "smoker", "uw_class")


def read(path):
    with open(path, newline="", encoding="utf-8-sig") as f:
        rows = [r for r in csv.reader(f) if r]
    if len(rows) < 2:
        sys.exit(f"{path}: need a header and at least one row")
    return [c.strip() for c in rows[0]], [[c.strip() for c in r] for r in rows[1:]]


def xtbml_tables(path):
    """An XTbML file's select grid ({issue age: {duration: rate}}, or None)
    and ultimate rates ({age: rate}), every rate as written."""
    root = ET.parse(path).getroot()
    sel, ult = None, None
    for t in root.findall("Table"):
        axes = t.findall("MetaData/AxisDef")
        vals = t.find("Values")
        if len(axes) == 2:
            sel = {int(a.get("t")): {int(y.get("t")): y.text.strip() for y in a.find("Axis").findall("Y")
                                     if y.text and y.text.strip()}
                   for a in vals.findall("Axis")}
        elif len(axes) == 1:
            ult = {int(y.get("t")): y.text.strip() for y in vals.find("Axis").findall("Y") if y.text and y.text.strip()}
        else:
            sys.exit(f"{path}: a table with {len(axes)} axes; want one (ultimate) or two (select)")
    if ult is None:
        sys.exit(f"{path}: no ultimate table")
    return sel, ult


def juvenile_rows(path, sel, ult, lo, n, composite):
    """The rows for the issue ages below lo, the dedicated table's first
    carried issue age, from the composite table's first issue age (see the
    usage): each cell with the rate's source checked as it is taken."""
    csel, _ = xtbml_tables(composite)
    if csel is None:
        sys.exit(f"{composite}: the composite table must be a select table")
    below = sorted(a for a in csel if a < lo)
    if not below or below != list(range(below[0], lo)):
        sys.exit(f"{composite}: its select issue ages do not run up to {lo - 1}")
    rows, own, from_ult = [], 0, 0
    for x in below:
        row = [str(x)]
        for d in range(1, n + 1):
            a = x + d - 1
            q = sel.get(x, {}).get(d)
            if a < lo:
                if q is not None:
                    sys.exit(f"{path}: has its own rate at issue age {x}, duration {d} (age {a}, below {lo}); "
                             "the composite rate would replace a published rate")
                if d not in csel[x]:
                    sys.exit(f"{composite}: no rate at issue age {x}, duration {d}")
                q = csel[x][d]
            elif q is not None:
                own += 1
            else:
                if a not in ult:
                    sys.exit(f"{path}: no rate for issue age {x} at age {a}: no select rate of its own and no ultimate rate")
                q = ult[a]
                from_ult += 1
            row.append(q)
        if x + n not in ult:
            sys.exit(f"{path}: no ultimate rate at age {x + n} (issue age {x} + {n})")
        rows.append(row + [ult[x + n]])
    print(f"{path}: issue ages {below[0]}-{lo - 1} added: composite rates ({composite}) below age {lo}, then "
          f"{own} of the table's own select rates and {from_ult} of its ultimate rates by attained age",
          file=sys.stderr)
    return rows


def read_xtbml(path, issue_ages=None, composite=None):
    """An XTbML table as a one-cell file's header and rows (see the usage);
    issue_ages (lo, hi) keeps only those select issue ages; composite, with
    issue_ages, adds the rows below lo (juvenile_rows)."""
    sel, ult = xtbml_tables(path)
    if sel is None:
        if issue_ages is not None:
            sys.exit(f"{path}: @LO-HI is for a select table")
        ages = sorted(ult)
        if ages != list(range(ages[0], ages[-1] + 1)):
            sys.exit(f"{path}: ultimate ages are not consecutive")
        return ["age", "ultimate"], [[str(a), ult[a]] for a in ages]
    n = max(max(d) for d in sel.values())
    young = []
    if composite is not None:
        if issue_ages is None:
            sys.exit(f"{path}: ^COMPOSITE needs @LO-HI")
        young = juvenile_rows(path, sel, ult, issue_ages[0], n, composite)
    if issue_ages is not None:
        lo, hi = issue_ages
        left = sorted(a for a in sel if not lo <= a <= hi)
        sel = {a: d for a, d in sel.items() if lo <= a <= hi}
        if not sel:
            sys.exit(f"{path}: no select issue ages in {lo}-{hi}")
        print(f"{path}: select issue ages {lo}-{hi} carried; {len(left)} published select rows left out "
              f"({left[0]}-{left[-1]})" if left else f"{path}: select issue ages {lo}-{hi} carried; none left out",
              file=sys.stderr)
    ages = sorted(sel)
    if ages != list(range(ages[0], ages[-1] + 1)):
        sys.exit(f"{path}: select issue ages are not consecutive")
    rows = []
    for a in ages:
        if sorted(sel[a]) != list(range(1, n + 1)):
            sys.exit(f"{path}: issue age {a} has select durations {sorted(sel[a])}, not 1 to {n}; "
                     "a ragged select table can't be written as issue_age,dur1,...,ultimate")
        if a + n not in ult:
            sys.exit(f"{path}: no ultimate rate at age {a + n} (issue age {a} + {n})")
        rows.append([str(a)] + [sel[a][d] for d in range(1, n + 1)] + [ult[a + n]])
    # Checked back: every select rate, and every ultimate rate a life on the table reaches.
    back_sel = {int(r[0]): {d: r[d] for d in range(1, n + 1)} for r in rows}
    back_ult = {int(r[0]) + n: r[-1] for r in rows}
    if back_sel != sel or back_ult != {a: q for a, q in ult.items() if a >= ages[0] + n}:
        sys.exit(f"{path}: the rows do not give back the XTbML rates")
    return ["issue_age"] + [f"dur{d}" for d in range(1, n + 1)] + ["ultimate"], young + rows


def write(path, header, rows):
    with open(path, "w", newline="", encoding="utf-8") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(header)
        w.writerows(rows)


def columns(male, female, out):
    hm, rm = read(male)
    hf, rf = read(female)
    if len(hm) != 2 or len(hf) != 2:
        sys.exit("columns: each file must have two columns (age, then the rate)")
    if [r[0] for r in rm] != [r[0] for r in rf]:
        sys.exit("columns: the two files are not on the same ages; use keyed sex instead")
    write(out, ["age", "male", "female"], [[m[0], m[1], f[1]] for m, f in zip(rm, rf)])
    _, back = read(out)
    if [[r[0], r[1]] for r in back] != rm or [[r[0], r[2]] for r in back] != rf:
        sys.exit(f"{out}: split back does not give the original rates")
    print(f"{out}: {len(back)} ages, split back exactly")


def keyed(keys, out, cells):
    keys = keys.split(",")
    if not keys or any(k not in KEYS for k in keys) or len(set(keys)) != len(keys):
        sys.exit(f"keyed: key columns are some of {', '.join(KEYS)}, each once")
    header, rows, parts = None, [], []
    for cell in cells:
        vals, sep, path = cell.partition("=")
        if not sep:
            sys.exit(f"keyed: {cell!r} is not CELL=FILE")
        vals = vals.split(":")
        if len(vals) != len(keys):
            sys.exit(f"keyed: {cell!r} gives {len(vals)} key values for {len(keys)} key columns")
        ages, composite = None, None
        if "^" in path and path.lower().split("@")[0].endswith(".xml"):
            path, _, composite = path.partition("^")
        if "@" in path and path.lower().split("@")[0].endswith(".xml"):
            path, _, rng = path.rpartition("@")
            m = re.fullmatch(r"(\d+)-(\d+)", rng)
            if not m or int(m.group(1)) > int(m.group(2)):
                sys.exit(f"keyed: {cell!r}: @LO-HI must be two ages, LO <= HI")
            ages = (int(m.group(1)), int(m.group(2)))
        h, r = read_xtbml(path, ages, composite) if path.lower().endswith(".xml") else read(path)
        if header is None:
            header = h
        elif h != header:
            sys.exit(f"keyed: {path} has header {','.join(h)}, not {','.join(header)}")
        rows += [vals + row for row in r]
        parts.append((vals, r))
    write(out, keys + header, rows)
    _, back = read(out)
    n = len(keys)
    for vals, r in parts:
        if [row[n:] for row in back if row[:n] == vals] != r:
            sys.exit(f"{out}: block {':'.join(vals)} does not split back to its file")
    print(f"{out}: {len(parts)} blocks, {len(back)} rows, split back exactly")


def split(path, outdir, half_header="age,ultimate"):
    header, rows = read(path)
    os.makedirs(outdir, exist_ok=True)
    base = os.path.splitext(os.path.basename(path))[0]
    low = [h.lower() for h in header]
    if len(low) == 3 and low[1] in ("male", "m") and low[2] in ("female", "f"):
        for i, sex in ((1, "male"), (2, "female")):
            out = os.path.join(outdir, f"{base}_{sex}.csv")
            write(out, half_header.split(","), [[r[0], r[i]] for r in rows])
            print(out)
        return
    n = 0
    while n < len(low) and low[n] in KEYS:
        n += 1
    if n == 0:
        sys.exit(f"{path}: no key columns and not age,male,female: nothing to split")
    blocks = {}
    for r in rows:
        blocks.setdefault(tuple(r[:n]), []).append(r[n:])
    for vals, r in blocks.items():
        name = "_".join(v if v else "composite" for v in vals)
        out = os.path.join(outdir, f"{base}_{name}.csv")
        write(out, header[n:], r)
        print(out)


def main(argv):
    if len(argv) >= 4 and argv[0] == "columns" and len(argv) == 4:
        columns(*argv[1:])
    elif len(argv) >= 4 and argv[0] == "keyed":
        keyed(argv[1], argv[2], argv[3:])
    elif argv[:1] == ["split"] and len(argv) in (3, 4):
        split(*argv[1:])
    else:
        sys.exit(__doc__)


if __name__ == "__main__":
    main(sys.argv[1:])
