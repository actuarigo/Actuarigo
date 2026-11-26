#!/usr/bin/env python3
"""Convert the tables that had fixed layouts of their own to the standard form.

Since TB5 (2026-11) every liability table but the select-and-ultimate ones
(mortality, COI, YRT rates, the riders' and valuation tables) is read by the
generic table reader in one standard form: long format, the input's index
columns, any key columns, and one value column named rate
(assumptions/standardtable.go). Files in the old layouts no longer load.
This script rewrites them, once, copying every value's text as written (no
rounding), so each file reads exactly as it did:

  issue_age,1,2,3          ->  issue_age,policy_year,rate
  35,12.5,11.0,9.5             35,1,12.5
                               35,2,11.0 ...
  (premium rates, dividend and PUA dividend scales, the interest
  adjustment's reserve table, surrender charges and minimum premiums per
  1,000: a column per policy year)

  age,factor / age,rate    ->  attained_age,rate
  (the corridor, PUA purchase and cash value rates, a PUA scale by
  attained age; the interest adjustment's net premium table, read by issue
  age, becomes issue_age,rate)

  age,0,1,2                ->  attained_age,years_waited,rate
  (a GLWB's withdrawal_pct_table: a column per years waited)

  age,2012,2013 / age,male,female / sex,age,2012,...
                           ->  [sex,]attained_age[,calendar_year],rate
  (a mortality improvement scale)

Leading key columns (sex, smoker, uw_class) are kept as they are.

  convert_tables.py [--dry-run] ROOT...
      Finds every YAML file under each ROOT (a folder or a file), the
      tables its moved keys name, and converts each one still in an old
      layout, in place. A file already in the standard form is left as
      it is. Prints each file converted and a count by folder.

  convert_tables.py --kind KIND [--dry-run] FILE...
      Converts the files named, read as KIND: by_year, by_age, by_issue_age,
      bonus_cv, glwb or improvement.

The byte-order mark and line endings of each file are kept.
"""

import collections
import csv
import io
import os
import sys

import yaml

KEY_COLUMNS = ("sex", "smoker", "uw_class")

# The moved keys, by the end of their dotted path (rule lists' value
# entries left out), and the kind of table each names.
MOVED = [
    ("interest_adjustment.base.net_premium.table", "by_issue_age"),
    ("interest_adjustment.base.table", "by_year"),
    ("premium.rate_table", "by_year"),
    ("dividends.scale.table", "by_year"),
    ("dividends.pua_scale.table", "pua_scale"),
    ("pua_purchase_rate.table", "by_age"),
    ("pua_cash_value_rate.table", "by_age"),
    ("bonus.cash_value_rate.table", "bonus_cv"),
    ("surrender_charge_per_1000.table", "by_year"),
    ("minimum_premium_annual.table", "by_year"),
    ("minimum_premium_annual", "by_year"),
    ("withdrawal_pct_table", "glwb"),
    ("improvement.scale", "improvement"),
    ("corridor", "by_age"),
]

KINDS = ("by_year", "by_age", "by_issue_age", "bonus_cv", "glwb", "improvement")


def cell(c):
    return c.strip().lstrip("﻿").lower()


def is_old_layout(header):
    """The engine's test (assumptions/standardtable.go isOldLayout): no rate
    column, or a column named by a number."""
    names = [cell(h) for h in header]
    if any(n.isdigit() or (n.startswith("-") and n[1:].isdigit()) for n in names):
        return True
    return "rate" not in names


def split_keys(header):
    keys = []
    for h in header:
        if cell(h) in KEY_COLUMNS and cell(h) not in keys:
            keys.append(cell(h))
        else:
            break
    return keys


def convert_rows(kind, rows):
    """The standard form's rows (header first) of an old-layout table."""
    header, body = rows[0], [r for r in rows[1:] if any(c.strip() for c in r)]
    keys = split_keys(header)
    nk = len(keys)
    key_header = [h.strip().lstrip("﻿") for h in header[:nk]]
    rest = [h.strip() for h in header[nk:]]
    out = []
    if kind == "improvement":
        cols = [cell(h) for h in rest]
        if nk == 0 and len(cols) == 3 and cols[1] in ("male", "m") and cols[2] in ("female", "f"):
            out.append(["sex", "attained_age", "rate"])
            for sex, j in (("male", 1), ("female", 2)):
                for r in body:
                    out.append([sex, r[0].strip(), r[j].strip()])
            return out
        lead = [] if nk == 0 else key_header
        if nk == 0 and cell(header[0]) == "sex":  # sex,age,<year>,...
            lead, nk, rest = [header[0].strip().lstrip("﻿")], 1, [h.strip() for h in header[1:]]
        years = rest[1:]
        out.append(lead + ["attained_age", "calendar_year", "rate"])
        for r in body:
            for j, y in enumerate(years):
                out.append([c.strip() for c in r[:nk]] + [r[nk].strip(), y, r[nk + 1 + j].strip()])
        return out
    if kind in ("by_age", "by_issue_age", "bonus_cv"):
        if len(rest) != 2:
            raise ValueError("want %s, an age column and one rate column" % (", ".join(keys) + "," if keys else ""))
        index = {"by_age": "attained_age", "by_issue_age": "issue_age"}.get(kind) or cell(rest[0])
        out.append(key_header + [index, "rate"])
        for r in body:
            out.append([c.strip() for c in r])
        return out
    if kind in ("by_year", "glwb"):
        index, col = ("issue_age", "policy_year") if kind == "by_year" else ("attained_age", "years_waited")
        out.append(key_header + [index, col, "rate"])
        for r in body:
            for j in range(1, len(rest)):
                at = str(j) if kind == "by_year" else rest[j]
                out.append([c.strip() for c in r[:nk]] + [r[nk].strip(), at, r[nk + j].strip()])
        return out
    raise ValueError("unknown kind %s" % kind)


def convert_file(path, kind, dry_run):
    """Converts path in place when it is in an old layout; True if it was."""
    raw = open(path, "rb").read()
    bom = raw.startswith(b"\xef\xbb\xbf")
    text = raw.decode("utf-8-sig")
    eol = "\r\n" if "\r\n" in text else "\n"
    rows = list(csv.reader(io.StringIO(text)))
    if not rows:
        return False
    # The net premium table was laid out as attained_age,rate and read by
    # issue age: its standard form names the index it is read by.
    renamed = kind == "by_issue_age" and "attained_age" in [cell(h) for h in rows[0]] and "rate" in [cell(h) for h in rows[0]]
    if not is_old_layout(rows[0]) and not renamed:
        return False
    if kind == "pua_scale":  # by policy year, or a two-column table by attained age
        kind = "by_age" if len(rows[0]) - len(split_keys(rows[0])) == 2 else "by_year"
    out = convert_rows(kind, rows)
    buf = io.StringIO()
    w = csv.writer(buf, lineterminator=eol)
    w.writerows(out)
    data = buf.getvalue()
    if not text.endswith(("\n", "\r")):
        data = data[: -len(eol)]
    if not dry_run:
        with open(path, "wb") as f:
            if bom:
                f.write(b"\xef\xbb\xbf")
            f.write(data.encode("utf-8"))
    return True


def moved_tables(yfile):
    """(table path, kind) for each moved key the YAML file names."""
    try:
        docs = list(yaml.safe_load_all(open(yfile, encoding="utf-8-sig")))
    except Exception:
        return []
    found = []

    def walk(node, path, ctx):
        if isinstance(node, dict):
            ctx = dict(ctx)
            if node.get("pua_scale_by") == "attained_age":
                ctx["pua_by_age"] = True
            for k, v in node.items():
                walk(v, path + [str(k)], ctx)
        elif isinstance(node, list):
            for v in node:
                walk(v, path, ctx)
        elif isinstance(node, str):
            s = node.strip()
            if not s.lower().endswith(".csv"):
                return
            dotted = ".".join(p for p in path if p != "value")
            for suffix, kind in MOVED:
                if dotted == suffix or dotted.endswith("." + suffix):
                    if kind == "pua_scale" and ctx.get("pua_by_age"):
                        kind = "by_age"
                    found.append((os.path.normpath(os.path.join(os.path.dirname(yfile), s)), kind))
                    break

    for d in docs:
        walk(d, [], {})
    return found


def yaml_files(root):
    if os.path.isfile(root):
        yield root
        return
    for d, _, fs in os.walk(root):
        for f in sorted(fs):
            if f.endswith((".yaml", ".yml")):
                yield os.path.join(d, f)


def main(argv):
    dry = "--dry-run" in argv
    argv = [a for a in argv if a != "--dry-run"]
    tables = {}
    if argv and argv[0] == "--kind":
        kind = argv[1]
        if kind not in KINDS:
            sys.exit("--kind is one of " + ", ".join(KINDS))
        for f in argv[2:]:
            tables[os.path.normpath(f)] = kind
    else:
        if not argv:
            sys.exit(__doc__)
        for root in argv:
            for y in yaml_files(root):
                for path, kind in moved_tables(y):
                    if path in tables and tables[path] != kind:
                        sys.exit("%s is named as two kinds of table (%s, %s)" % (path, tables[path], kind))
                    tables[path] = kind
    by_folder = collections.Counter()
    failed = 0
    for path in sorted(tables):
        if not os.path.exists(path):
            continue
        try:
            if convert_file(path, tables[path], dry):
                print(("would convert " if dry else "converted ") + path + " (" + tables[path] + ")")
                by_folder[path.split(os.sep)[0]] += 1
        except Exception as e:  # noqa: BLE001 - report every file
            print("FAIL %s: %s" % (path, e), file=sys.stderr)
            failed += 1
    for folder, n in sorted(by_folder.items()):
        print("%s: %d file%s" % (folder, n, "" if n == 1 else "s"))
    if failed:
        sys.exit(1)


if __name__ == "__main__":
    main(sys.argv[1:])
