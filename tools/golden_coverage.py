#!/usr/bin/env python3
"""Checks what a change to the golden inputs (testdata/golden/inputs) loses or moves.

Run it on a copy of testdata/golden/expected from before the change (OLD) and the regenerated one
(NEW, before dropping any file from the set, so that every file the runs write is there):

  tools/golden_coverage.py coverage OLD NEW
      For each output file and column: a column non-zero somewhere in OLD and zero (or blank)
      everywhere in NEW. Each one needs a record that shows it, or a reason it is fine to drop.
      Files in OLD and not in NEW are listed too.

  tools/golden_coverage.py prefix OLD NEW main=180 par=180 alm=120 [--skip COL ...]
      For every monthly file (a file with a month column) of each run: the rows of months
      1..N of NEW against OLD's rows for the same months, byte for byte, cell by cell (run under
      amd64: arm64 fuses multiply-adds). Columns that differ are reported with the first month
      they do; --skip leaves out columns known to depend on the horizon. Exits 1 on a difference.

Lines with records moved older differ by design: compare before moving them, or read the report
by line (the group column) and expect those lines, and the totals holding them, to differ.
"""

import csv
import os
import sys


def csv_files(root):
    out = []
    for d, _, fs in os.walk(root):
        for f in fs:
            if f.endswith(".csv"):
                out.append(os.path.relpath(os.path.join(d, f), root))
    return sorted(out)


def read(path):
    with open(path, newline="") as f:
        return list(csv.reader(f))


def zero(cell):
    if cell.strip() == "":
        return True
    try:
        return float(cell) == 0
    except ValueError:
        return False


def coverage(old, new):
    lost = 0
    new_files = set(csv_files(new))
    for f in csv_files(old):
        if f not in new_files:
            print(f"{f}: not written by the new runs")
            lost += 1
            continue
        a, b = read(os.path.join(old, f)), read(os.path.join(new, f))
        if not a or not b:
            continue
        bh = b[0]
        for j, col in enumerate(a[0]):
            if not any(j < len(r) and not zero(r[j]) for r in a[1:]):
                continue  # zero in OLD too
            if col not in bh:
                print(f"{f}: column {col}: not written by the new runs")
                lost += 1
                continue
            k = bh.index(col)
            if all(k >= len(r) or zero(r[k]) for r in b[1:]):
                print(f"{f}: column {col}: non-zero in OLD, zero everywhere in NEW")
                lost += 1
    print(f"{lost} column(s) or file(s) lost")
    return 0


def prefix(old, new, months, skip):
    differs = {}  # (file, column) -> (month, key, old, new)
    checked = 0
    for f in csv_files(new):
        run = f.split(os.sep)[0]
        if run not in months:
            continue
        a, b = read(os.path.join(old, f)), read(os.path.join(new, f))
        if not b or "month" not in b[0]:
            continue
        if a[0] != b[0]:
            print(f"{f}: header differs")
            differs[(f, "(header)")] = (0, "", "", "")
            continue
        h = b[0]
        mc = h.index("month")
        by_key = {tuple(r[: mc + 1]): r for r in a[1:]}
        checked += 1
        for r in b[1:]:
            m = int(r[mc])
            if m > months[run]:
                continue
            key = tuple(r[: mc + 1])
            l = by_key.get(key)
            if l is None:
                differs.setdefault((f, "(row)"), (m, ",".join(key), "", "missing"))
                continue
            for j in range(mc + 1, len(h)):
                if h[j] in skip or l[j] == r[j]:
                    continue
                d = differs.get((f, h[j]))
                if d is None or m < d[0]:
                    differs[(f, h[j])] = (m, ",".join(key), l[j], r[j])
    for (f, col), (m, key, x, y) in sorted(differs.items()):
        print(f"{f}, column {col}: first differs in month {m} ({key}): old {x}, new {y}")
    print(f"{checked} monthly file(s) compared; {len(differs)} column(s) differ; skipped: {', '.join(sorted(skip)) or 'none'}")
    return 1 if differs else 0


def main(argv):
    if len(argv) >= 3 and argv[0] == "coverage":
        return coverage(argv[1], argv[2])
    if len(argv) >= 4 and argv[0] == "prefix":
        months, skip, rest = {}, set(), argv[3:]
        i = 0
        while i < len(rest):
            if rest[i] == "--skip":
                skip.add(rest[i + 1])
                i += 2
                continue
            run, n = rest[i].split("=")
            months[run] = int(n)
            i += 1
        return prefix(argv[1], argv[2], months, skip)
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
