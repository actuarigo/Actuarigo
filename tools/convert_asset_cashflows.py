#!/usr/bin/env python3
"""Converts externally projected asset cash flows into the long format the engine reads
(external_cashflows in assets.yaml; see assets/external.go and the old manual "External cash flows"):

    cashflow_id,month|date,principal,interest[,default_loss][,scenario]

Two input layouts, with configurable column names:

wide: one column per period. Each row is one asset (and scenario) and one measure; a measure
column says which (principal, interest or default loss), and every other column is a period,
headed by its projection month (1, 2, ...) or its date:

    CUSIP,Scen,Type,2026-02-28,2026-03-31,...
    ABC123,1,PRIN,1200.50,1180.10,...
    ABC123,1,INT,3375.00,3370.49,...

    tools/convert_asset_cashflows.py wide in.csv out.csv --id CUSIP --scenario Scen \\
        --measure Type --measures principal=PRIN,interest=INT,default_loss=LOSS

rows: one row per asset per period. Name the input column for each output column:

    Asset,PayDate,Prin,Int,Loss
    PP1,08/31/2026,0,15000,0

    tools/convert_asset_cashflows.py rows in.csv out.csv \\
        --columns cashflow_id=Asset,date=PayDate,principal=Prin,interest=Int,default_loss=Loss \\
        --date-format %m/%d/%Y

Dates are read with --date-format (default %Y-%m-%d) and written YYYY-MM-DD; the engine maps
each to the projection month holding it. Numbers may carry thousands separators and
accounting negatives, (12.50); blank cells are 0. Rows whose flows are all 0 are left out. The
converter does not change amounts: amounts are in the run's currency, as the vendor gave them.

python3 tools/convert_asset_cashflows.py --self-test checks both converters on small examples.
"""
import argparse, csv, datetime as dt, io, sys

FLOWS = ["principal", "interest", "default_loss"]


def number(s):
    s = (s or "").strip().replace(",", "").replace(" ", "")
    if s in ("", "-"):
        return 0.0
    if s.startswith("(") and s.endswith(")"):
        return -float(s[1:-1])
    return float(s)


def pairs(spec, what):
    out = {}
    for item in spec.split(","):
        k, sep, v = item.partition("=")
        if not sep or not k.strip() or not v.strip():
            sys.exit(f"{what}: {item!r} must be name=value")
        out[k.strip()] = v.strip()
    return out


def period_key(head, date_format):
    """A period column's projection month (int) or date (YYYY-MM-DD), or None for another column."""
    h = head.strip()
    if h.isdigit() and int(h) >= 1:
        return int(h)
    try:
        return dt.datetime.strptime(h, date_format).date().isoformat()
    except ValueError:
        return None


def write(out, rows, by_date, has_loss, has_scenario):
    head = ["cashflow_id", "date" if by_date else "month", "principal", "interest"]
    if has_loss:
        head.append("default_loss")
    if has_scenario:
        head.append("scenario")
    w = csv.writer(out, lineterminator="\n")
    w.writerow(head)
    n = 0
    for (cid, period, sc), f in rows.items():
        if not any(f.get(k, 0.0) for k in FLOWS):
            continue
        row = [cid, period, repr(f.get("principal", 0.0)), repr(f.get("interest", 0.0))]
        if has_loss:
            row.append(repr(f.get("default_loss", 0.0)))
        if has_scenario:
            row.append(sc)
        w.writerow(row)
        n += 1
    return n


def wide(inp, out, a):
    measures = pairs(a.measures, "--measures")
    for k in measures:
        if k not in FLOWS:
            sys.exit(f"--measures: {k} must be one of {', '.join(FLOWS)}")
    code = {v: k for k, v in measures.items()}
    r = csv.reader(inp)
    head = [h.strip().lstrip("\ufeff") for h in next(r)]
    col = {h: i for i, h in enumerate(head)}
    for name in [a.id, a.measure] + ([a.scenario] if a.scenario else []):
        if name not in col:
            sys.exit(f"no column {name!r} (columns: {', '.join(head)})")
    keys = {a.id, a.measure, a.scenario}
    periods, ignored = [], []
    for i, h in enumerate(head):
        if h in keys:
            continue
        p = period_key(h, a.date_format)
        if p is None:
            ignored.append(h)
        else:
            periods.append((i, p))
    if not periods:
        sys.exit("no period columns: head them with the projection month (1, 2, ...) or a date in --date-format")
    kinds = {type(p) for _, p in periods}
    if len(kinds) > 1:
        sys.exit("period columns mix months and dates")
    if ignored:
        print(f"ignored columns (neither a key nor a period): {', '.join(ignored)}", file=sys.stderr)
    rows = {}
    for line, rec in enumerate(r, 2):
        if not any(c.strip() for c in rec):
            continue
        m = rec[col[a.measure]].strip()
        if m not in code:
            sys.exit(f"line {line}: measure {m!r} is not in --measures")
        cid = rec[col[a.id]].strip()
        sc = rec[col[a.scenario]].strip() if a.scenario else ""
        for i, p in periods:
            f = rows.setdefault((cid, p, sc), {})
            f[code[m]] = f.get(code[m], 0.0) + number(rec[i] if i < len(rec) else "")
    return write(out, rows, kinds == {str}, "default_loss" in measures, bool(a.scenario))


def long_rows(inp, out, a):
    cols = pairs(a.columns, "--columns")
    known = ["cashflow_id", "date", "month", "scenario"] + FLOWS
    for k in cols:
        if k not in known:
            sys.exit(f"--columns: {k} must be one of {', '.join(known)}")
    for k in ("cashflow_id", "principal", "interest"):
        if k not in cols:
            sys.exit(f"--columns: name the input column for {k}")
    if ("date" in cols) == ("month" in cols):
        sys.exit("--columns: give one of date and month")
    r = csv.DictReader(inp)
    r.fieldnames = [h.strip().lstrip("\ufeff") for h in r.fieldnames]
    for k, v in cols.items():
        if v not in r.fieldnames:
            sys.exit(f"no column {v!r} for {k} (columns: {', '.join(r.fieldnames)})")
    by_date = "date" in cols
    rows = {}
    for line, rec in enumerate(r, 2):
        if not any((v or "").strip() for v in rec.values()):
            continue
        if by_date:
            try:
                period = dt.datetime.strptime(rec[cols["date"]].strip(), a.date_format).date().isoformat()
            except ValueError:
                sys.exit(f"line {line}: date {rec[cols['date']]!r} does not match --date-format {a.date_format}")
        else:
            period = int(rec[cols["month"]].strip())
        sc = rec[cols["scenario"]].strip() if "scenario" in cols else ""
        f = rows.setdefault((rec[cols["cashflow_id"]].strip(), period, sc), {})
        for k in FLOWS:
            if k in cols:
                f[k] = f.get(k, 0.0) + number(rec[cols[k]])
    return write(out, rows, by_date, "default_loss" in cols, "scenario" in cols)


def self_test():
    ns = argparse.Namespace
    src = "CUSIP,Scen,Type,1,2,3,note\nA,1,P,100,\"1,000.5\",0\nA,1,I,5,4,(1)\nA,2,P,50,50,50\nB,1,P,0,0,0\n"
    out = io.StringIO()
    wide(io.StringIO(src), out, ns(id="CUSIP", scenario="Scen", measure="Type", measures="principal=P,interest=I", date_format="%Y-%m-%d"))
    assert out.getvalue() == ("cashflow_id,month,principal,interest,scenario\nA,1,100.0,5.0,1\nA,2,1000.5,4.0,1\nA,3,0.0,-1.0,1\n"
                              "A,1,50.0,0.0,2\nA,2,50.0,0.0,2\nA,3,50.0,0.0,2\n"), out.getvalue()
    src = "Asset,PayDate,Prin,Int,Loss\nPP1,08/31/2026,0,15000,\nPP1,02/28/2027,50000,15000,10\n"
    out = io.StringIO()
    long_rows(io.StringIO(src), out, ns(columns="cashflow_id=Asset,date=PayDate,principal=Prin,interest=Int,default_loss=Loss", date_format="%m/%d/%Y"))
    assert out.getvalue() == ("cashflow_id,date,principal,interest,default_loss\nPP1,2026-08-31,0.0,15000.0,0.0\n"
                              "PP1,2027-02-28,50000.0,15000.0,10.0\n"), out.getvalue()
    print("self-test passed")


def main():
    if sys.argv[1:] == ["--self-test"]:
        return self_test()
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0], formatter_class=argparse.RawDescriptionHelpFormatter, epilog=__doc__)
    sub = p.add_subparsers(dest="layout", required=True)
    w = sub.add_parser("wide", help="one column per period")
    w.add_argument("input"), w.add_argument("output")
    w.add_argument("--id", required=True, help="the asset id column (written as cashflow_id)")
    w.add_argument("--measure", required=True, help="the column naming each row's measure")
    w.add_argument("--measures", required=True, help="principal=CODE,interest=CODE[,default_loss=CODE]")
    w.add_argument("--scenario", help="the scenario column, if the vendor ran scenarios")
    w.add_argument("--date-format", default="%Y-%m-%d", help="of date-headed period columns (default %%Y-%%m-%%d)")
    r = sub.add_parser("rows", help="one row per asset per period")
    r.add_argument("input"), r.add_argument("output")
    r.add_argument("--columns", required=True, help="cashflow_id=COL,date=COL|month=COL,principal=COL,interest=COL[,default_loss=COL][,scenario=COL]")
    r.add_argument("--date-format", default="%Y-%m-%d", help="of the date column (default %%Y-%%m-%%d)")
    a = p.parse_args()
    with open(a.input, newline="") as inp, open(a.output, "w", newline="") as out:
        n = (wide if a.layout == "wide" else long_rows)(inp, out, a)
    print(f"wrote {n} rows to {a.output}")


if __name__ == "__main__":
    main()
