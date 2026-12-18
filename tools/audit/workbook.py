"""What every audit workbook shares: the starter line it is for, the styles, the Read me, Policy, Inforce,
Scenario, Mortality, Reference and Check sheets, named cells, the Projection sheet's column table and the
sample picker.

A product's file (deferred_annuity.py, preneed.py, ...) holds its inputs (the Assumptions sheet and the
Policy sheet's fields) and its Projection columns, and calls these pieces in order. build_workbook.py is
the entry point.
"""
import csv
import datetime as dt
import os
import tempfile

import yaml
from openpyxl import Workbook
from openpyxl.styles import Alignment, Font, PatternFill
from openpyxl.utils import get_column_letter as L
from openpyxl.workbook.defined_name import DefinedName
from openpyxl.worksheet.datavalidation import DataValidation

import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "check"))
from _lib import costitems as cost  # noqa: E402,F401  (the expense and commission items, check/_lib/costitems.py)

import engine_ref  # noqa: E402
from starter_tables import attained_age_table, select_ultimate_table  # noqa: E402

# ---------------------------------------------------------------- styles
FONT = "Arial"
f_norm, f_bold, f_title = Font(name=FONT, size=10), Font(name=FONT, size=10, bold=True), Font(name=FONT, size=14, bold=True)
f_in, f_link = Font(name=FONT, size=10, color="0000FF"), Font(name=FONT, size=10, color="008000")
f_head = Font(name=FONT, size=10, bold=True, color="FFFFFF")
fill_head, fill_key = PatternFill("solid", fgColor="44546A"), PatternFill("solid", fgColor="FFFF00")
MONEY, COUNT, RATE, RATE8, INT, DATE = "#,##0.00;(#,##0.00);-", "0.000000", "0.0000", "0.00000000", "0", "yyyy-mm-dd"
RATE9 = "0.000000000"
DIFF = "0.000000;-0.000000;-"
TOLERANCE = 0.00001
YEARS = 60  # rows of a by-policy-year table; later years take the last row's value


def put(ws, cell, value, font=f_norm, fmt=None, fill=None, wrap=False):
    c = ws[cell]
    c.value, c.font = value, font
    if fmt:
        c.number_format = fmt
    if fill:
        c.fill = fill
    if wrap:
        c.alignment = Alignment(wrap_text=True, vertical="top")
    return c


def header(ws, row, labels, col=1):
    for k, text in enumerate(labels):
        c = ws.cell(row=row, column=col + k, value=text)
        c.font, c.fill = f_head, fill_head
        c.alignment = Alignment(wrap_text=True, vertical="center", horizontal="center")


def choose(spec, plan):
    """A value that is either one value for every record or a list of rules by plan."""
    if not isinstance(spec, list) or not spec or not isinstance(spec[0], dict):
        return spec
    for item in spec:
        if item.get("plan", plan) == plan:
            return item["value"]
    raise AssertionError(f"no rule for plan {plan}")


def select_mortality_formula(issue_age, policy_year):
    """Read the selected rate, continuing along attained ages past the select period."""
    rate = "INDEX(MortSel,MIN(MAX({x},MortMinAge),MortMaxAge)-MortMinAge+1,MIN({py},SelN)+IF(Sex=\"M\",0,SelN))"
    return ("IF(" + policy_year + "<=SelN," + rate.format(x=issue_age, py=policy_year) + ","
            + rate.format(x=f"({issue_age})+({policy_year})-SelN", py="SelN") + ")")


def load_assumptions(path):
    """An assumption file with its extends chain resolved: the file's own keys over its base's, map by map."""
    y = yaml.safe_load(open(path))
    base = y.pop("extends", None)
    if not base:
        return y
    b = load_assumptions(os.path.join(os.path.dirname(path), base))

    def merge(lo, hi):
        out = dict(lo)
        for k, v in hi.items():
            out[k] = merge(lo[k], v) if isinstance(v, dict) and isinstance(lo.get(k), dict) else v
        return out
    return merge(b, y)


class Book:
    """One audit workbook of one starter line."""

    def __init__(self, root, line, product, samples=10, engine=None):
        self.root = os.path.abspath(root)
        self.MODEL = self.root + "/examples/starter/model/config"
        self.proj = yaml.safe_load(open(self.MODEL + "/projection.yaml"))
        self.name_ = line
        self.line = next(x for x in self.proj["lines_of_business"] if x["name"] == line)
        assert self.line["product"] in (product if isinstance(product, tuple) else (product,)), \
            f"line {line} is a {self.line['product']} line"
        dates = engine_ref.own_dates(self.MODEL)  # the projection's own dates, never the model's
        self.dates_path = engine_ref.own_projection(self.MODEL)  # the file those dates are read from
        v = dates["valuation_date"]
        self.VAL = v if isinstance(v, dt.date) else dt.date.fromisoformat(v)
        self.N = int(dates["horizon_years"]) * 12
        self.TAU = float(dates["cash_flow_timing"])
        self.start = self.VAL + dt.timedelta(days=1)
        self.samples, self.engine = samples, engine
        self.apath = self.MODEL + "/" + self.line["assumptions"]
        self.inforce_path = self.MODEL + "/" + self.line["inforce"]
        self.inforce = list(csv.DictReader(open(self.inforce_path)))
        # the scenario: every tenor, month by month (a month the file skips repeats the month before)
        sy = yaml.safe_load(open(self.MODEL + "/" + self.proj["scenarios"]["interest"]))
        self.scen_path = self.MODEL + "/" + self.proj["scenarios"]["interest"]
        self.scen_no = int(self.proj["scenarios"].get("run", 1))
        self.tenors = [t["tenor"] for t in sy["tenors"]]
        self.srows = sorted(((int(r[sy["time"]["column"]]), [float(r[t["column"]]) for t in sy["tenors"]])
                             for r in csv.DictReader(open(os.path.dirname(self.scen_path) + "/" + sy["file"]["path"]))
                             if int(r[sy["scenario"]["column"]]) == self.scen_no))
        assert self.srows and self.srows[0][0] == 0
        self.wb = Workbook()

    # ------------------------------------------------------------ helpers
    def rel(self, p):
        return os.path.relpath(p, self.root)

    def curve(self, t):
        out = self.srows[0][1]
        for time, vals in self.srows:
            if time <= t:
                out = vals
        return out

    def name(self, n, ref):
        self.wb.defined_names[n] = DefinedName(n, attr_text=ref)

    def dur_of(self, m):
        """Policy months completed at the projection start, the issue date moved to the first of its month."""
        d = dt.date.fromisoformat(m["issue_date"]).replace(day=1)
        return (self.start.year - d.year) * 12 + self.start.month - d.month

    def pick(self, key, n=None, ages="pass"):
        """About n records spread over the groups key(record) makes: in turn from each group, the sexes
        alternating, the youngest or the oldest issue age left in it: the youngest in the first pass over the
        groups and the oldest in the next (ages="pass"), or two youngest then two oldest (ages="turn")."""
        n = n or self.samples
        groups = {}
        for m in self.inforce:
            groups.setdefault(key(m), []).append(m)
        out, keys = [], sorted(groups)
        for g in groups.values():
            g.sort(key=lambda m: (int(m["issue_age"]), m["sex"], m["id"]))
        k = 0
        while len(out) < n and any(groups.values()):
            g = groups[keys[k % len(keys)]]
            if g:
                turn = k // len(keys)  # the pass over the groups
                want = "M" if (len(out) % 2 if ages == "pass" else (len(out) // 2 + turn) % 2) else "F"
                cand = [m for m in g if m["sex"] == want] or g
                young = turn % 2 == 0 if ages == "pass" else (k + turn) % 2 == 0
                m = cand[0] if young else cand[-1]
                g.remove(m); out.append(m)
            k += 1
        return sorted(out, key=lambda m: m["id"])

    # ------------------------------------------------------------ Read me
    def read_me(self, title, how_inforce, covers, not_covered, conventions, inputs, notes,
                input_sheets="Assumptions, Scenario and Mortality", reference_reserves=True):
        """how_inforce: what the sample covers; covers, not_covered, conventions: the product's text;
        inputs: the starter files read; notes: what the engine reports that a reader might not expect."""
        reserve_note = ("The month-end reserve is the engine's present value of later cash flows at the assumption "
                        "file's discount rate. " if reference_reserves else "")
        ws = self.wb.active
        ws.title = "Read me"
        ws.column_dimensions["A"].width = 112
        lines = [
            (title + ": audit workbook", f_title), ("", f_norm),
            ("What this is", f_bold),
            ("One record of the starter model's in-force file, projected month by month with live formulas. Every figure on the "
             f"Projection sheet traces back to the Policy, {input_sheets} sheets. The Check sheet compares each "
             "month with the engine's own figures on the Reference sheet.", f_norm), ("", f_norm),
            ("How to use it", f_bold),
            ("Policy sheet: the yellow cell selects the record. The Inforce sheet holds a sample of the line's records, chosen to "
             "cover " + how_inforce + ".", f_norm),
            (f"{input_sheets} sheets: blue figures are inputs. Changing one recalculates the projection. The "
             "Check sheet then shows a difference, since the engine's figures are for the inputs as shipped.", f_norm),
            (f"Projection sheet: one row a month for {self.N} months. The first row of the table is the first projected month.", f_norm),
            ("", f_norm),
            ("Colors", f_bold),
            ("Blue: an input. Black: a formula. Green: a value read from another sheet. Yellow: the cell to change.", f_norm), ("", f_norm),
            ("What it covers", f_bold), (covers, f_norm), ("", f_norm),
            ("What it does not cover", f_bold), (not_covered, f_norm), ("", f_norm),
            ("Conventions", f_bold), (conventions, f_norm), ("", f_norm),
            ("Source of the inputs", f_bold), (inputs, f_norm), ("", f_norm),
            ("Source of the reference values", f_bold),
            ("The engine's own monthly detail for each sample record (its per-policy detail file), from a run of the engine on the "
             "starter line with every record projected on its own. " + reserve_note +
             "The Check sheet is therefore the comparison of this workbook "
             "with the engine. The workbook was built from this build of the engine; rebuild it after changing the engine or "
             "the starter's files.", f_norm),
            (notes, f_norm),
        ]
        for r, (text, font) in enumerate(lines, start=1):
            put(ws, f"A{r}", text, font, wrap=True)

    # ------------------------------------------------------------ Inforce (the sample)
    def inforce_sheet(self, mps, heads, values, formats, note):
        """heads: the column labels, the last one what each record was chosen to cover; values(m): a row;
        formats: {column number: number format}. Returns the last row of the table."""
        wi = self.wb.create_sheet("Inforce")
        header(wi, 1, heads)
        last = len(heads)
        for r, m in enumerate(mps, start=2):
            for k, v in enumerate(values(m), start=1):
                c = wi.cell(row=r, column=k, value=v)
                c.font = f_in if k < last else f_norm
                c.number_format = formats.get(k, "General")
        for k in range(1, last):
            wi.column_dimensions[L(k)].width = 18
        wi.column_dimensions[L(last)].width = 58
        wi.freeze_panes = "A2"
        self.if_last = len(mps) + 1
        put(wi, f"A{self.if_last + 2}", f"{len(mps)} of the {len(self.inforce):,} records in {self.rel(self.inforce_path)}. " + note)
        return self.if_last

    # ------------------------------------------------------------ Scenario
    def scenario_sheet(self):
        wsc = self.wb.create_sheet("Scenario")
        put(wsc, "A1", f"Interest rate scenario {self.scen_no}", f_title)
        header(wsc, 3, ["Projection month"] + [f"{t} rate" for t in self.tenors])
        wsc.column_dimensions["A"].width = 18
        for t in range(self.N + 1):
            wsc.cell(row=4 + t, column=1, value=t + 1).font = f_norm
            for k, v in enumerate(self.curve(t), start=2):
                c = wsc.cell(row=4 + t, column=k, value=v)
                c.font, c.number_format = f_in, RATE
        self.name("ScenTable", f"Scenario!$B$4:${L(1 + len(self.tenors))}${4 + self.N}")
        self.name("ScenTenors", f"Scenario!$B$2:${L(1 + len(self.tenors))}$2")
        for k, t in enumerate(self.tenors, start=2):
            put(wsc, f"{L(k)}2", t, f_bold)
            wsc.column_dimensions[L(k)].width = 12
        put(wsc, f"{L(3 + len(self.tenors))}3", "Annual effective rates, read at the start of each month. A row is the curve in force in that "
            "projection month; the scenario file gives it at some months and it holds until the next.")
        wsc.freeze_panes = "B4"

    # ------------------------------------------------------------ Mortality
    def mortality_sheet(self, title, heads, rows, names, notes, formats=None, key_name="MortAges"):
        """A table with a key in column A (the attained or issue age) and value columns. names: {name: (first
        column, last column)}, 1-based, for named ranges over the table's rows; notes: lines beside it.
        Names MortMinAge and MortMaxAge hold the smallest and largest key."""
        wm = self.wb.create_sheet("Mortality")
        put(wm, "A1", title, f_title)
        header(wm, 3, heads)
        for k, row in enumerate(rows):
            for col, v in enumerate(row, start=1):
                c = wm.cell(row=4 + k, column=col, value=v)
                c.font = f_norm if col == 1 else f_in
                c.number_format = INT if col == 1 else (formats or {}).get(col, "0.000000")
        m_first, m_last = 4, 3 + len(rows)
        self.name(key_name, f"Mortality!$A${m_first}:$A${m_last}")
        for nm, (c0, c1) in names.items():
            self.name(nm, f"Mortality!${L(c0)}${m_first}:${L(c1)}${m_last}")
        lab, val = L(len(heads) + 2), L(len(heads) + 3)
        self.name("MortMinAge", f"Mortality!${val}$4"); self.name("MortMaxAge", f"Mortality!${val}$5")
        put(wm, f"{lab}4", "Youngest age"); put(wm, f"{val}4", f"=MIN({key_name})", f_norm, INT)
        put(wm, f"{lab}5", "Oldest age"); put(wm, f"{val}5", f"=MAX({key_name})", f_norm, INT)
        for k, text in enumerate(notes):
            put(wm, f"{lab}{7 + k}", text)
        for col in range(1, len(heads) + 1):
            wm.column_dimensions[L(col)].width = 18 if len(heads) <= 8 else 10
        wm.column_dimensions[lab].width = 16
        wm.freeze_panes = "A4" if len(heads) <= 8 else "B4"
        return wm

    def select_mortality_sheet(self, table, smoker=None):
        """Write the select and ultimate table and return the length of its select period."""
        sel = select_ultimate_table(table, smoker)
        sel_n = len(next(iter(sel["M"].values())))
        ages = sorted(sel["M"])
        heads = ["Issue age"] + [f"{s}, year {k}" for s in ("Male", "Female") for k in range(1, sel_n + 1)]
        self.mortality_sheet(f"Mortality: {os.path.basename(table)}" + (f" ({smoker} rows)" if smoker else ""), heads,
                             [[a] + sel["M"][a] + sel["F"][a] for a in ages], {"MortSel": (2, 1 + 2 * sel_n)},
                             [f"Annual rates by issue age (rows) and policy year (columns), {sel_n} policy years, male then female.",
                              f"Source: {self.rel(table)}, as shipped.",
                              "Rate in a calendar year = table rate x scalar x (1 - improvement rate)^(year - base year), at most 1."],
                             key_name="MortAges")
        return sel_n

    def iam_g2_sheet(self, improve):
        """The Mortality sheet of the annuity lines: the 2012 IAM period table by attained age and sex, with Scale G2
        (applied when improve). ATTAINED_Q reads it."""
        iam = attained_age_table(self.root + "/" + IAM)
        g2 = attained_age_table(self.root + "/" + G2)
        ages = sorted(iam["M"])
        gmin, gmax = min(g2["M"]), max(g2["M"])
        self.mortality_sheet(
            "Mortality: 2012 IAM period table" + (" and Scale G2" if improve else " (Scale G2 is shown and not applied)"),
            ["Attained age", "Annual rate, male", "Annual rate, female", "Improvement, male", "Improvement, female"],
            [[a, iam["M"][a], iam["F"][a]] + [g2[s][min(max(a, gmin), gmax)] for s in "MF"] for a in ages],
            {"MortRates": (2, 3), "MortImprovement": (4, 5)},
            [("Rate in a calendar year = table rate x (1 - improvement)^(calendar year - base year), at most 1. " if improve else
              "The table's rates are used as they are, with no improvement. ") + "Past the oldest age, or where the table rate is 1, the rate is 1.",
             f"Source: {IAM} and {G2}, as shipped."])

    # ------------------------------------------------------------ Assumptions
    def assumptions_sheet(self, source, title="Assumptions", widths=(58, 14, 64)):
        """Start an Assumptions sheet with its source and the named-input table header."""
        ws = self.wb.create_sheet("Assumptions")
        for col, width in zip("ABC", widths):
            ws.column_dimensions[col].width = width
        put(ws, "A1", title, f_title)
        put(ws, "A2", source)
        header(ws, 4, ["Assumption", "Value", "Note"])
        return ws

    def assumption_scalars(self, ws, rows):
        """Write (label, name, value, format, note) inputs in blue with their defined names."""
        for r, (label, name, value, fmt, note) in enumerate(rows, start=5):
            put(ws, f"A{r}", label)
            put(ws, f"B{r}", value, f_in, fmt)
            put(ws, f"C{r}", note)
            self.name(name, f"Assumptions!$B${r}")

    # ------------------------------------------------------------ Policy
    def policy_sheet(self, mps):
        """The Policy sheet with its selector; fields are added with policy_fields."""
        wp = self.wb.create_sheet("Policy", 1)
        wp.column_dimensions["A"].width = 56
        wp.column_dimensions["B"].width = 20
        wp.column_dimensions["C"].width = 80
        put(wp, "A1", "Policy", f_title)
        put(wp, "A3", "Policy ID", f_bold)
        put(wp, "B3", mps[0]["id"], f_in, fill=fill_key)
        put(wp, "C3", "Select a record. The list is the Inforce sheet.")
        dv = DataValidation(type="list", formula1=f"=Inforce!$A$2:$A${self.if_last}", allow_blank=False)
        wp.add_data_validation(dv); dv.add("B3")
        self.name("PolicyID", "Policy!$B$3"); self.name("PolicyRow", "Policy!$B$4")
        put(wp, "A4", "Row of the record on the Inforce sheet")
        put(wp, "B4", f"=MATCH(PolicyID,Inforce!$A$2:$A${self.if_last},0)", f_norm, INT)
        self.wp = wp
        return wp

    def lookup(self, c):
        """A field of the selected record, from column c of the Inforce sheet."""
        return f"=INDEX(Inforce!${c}$2:${c}${self.if_last},PolicyRow)"

    def blank(self, c):
        """The same, blank when the record's field is blank."""
        return f'=IF(INDEX(Inforce!${c}$2:${c}${self.if_last},PolicyRow)="","",INDEX(Inforce!${c}$2:${c}${self.if_last},PolicyRow))'

    def policy_fields(self, fields):
        """fields: (label, name, value or formula, format, font, note), one row each from row 5, each a named
        cell. Returns {name: row} and the first row after them."""
        field_row = {}
        for r, (label, nm, val, fmt, font, note) in enumerate(fields, start=5):
            field_row[nm] = r
            put(self.wp, f"A{r}", label); put(self.wp, f"B{r}", val, font, fmt); put(self.wp, f"C{r}", note)
            self.name(nm, f"Policy!$B${r}")
        self.field_row = field_row
        return field_row, 5 + len(fields) + 1

    def policy_results(self, res0, results):
        """results: (label, formula), below the heading at res0. Returns {label: row}."""
        put(self.wp, f"A{res0}", "Results at the valuation date, all policies in the record", f_bold)
        res_rows = {}
        for k, (label, f) in enumerate(results):
            r = res0 + 1 + k
            put(self.wp, f"A{r}", label); put(self.wp, f"B{r}", f, f_link, COUNT if "Policies" in label else MONEY)
            res_rows[label] = r
        self.res_rows = res_rows
        return res_rows

    # ------------------------------------------------------------ the engine's figures
    def reference_values(self, mps):
        """The engine's monthly detail of each sample record, and its policy summary row."""
        ids = [m["id"] for m in mps]
        if self.engine:
            detail, summary = engine_ref.engine_detail(self.root, self.engine, self.name_, ids)
        else:
            with tempfile.TemporaryDirectory() as d:
                detail, summary = engine_ref.engine_detail(self.root, engine_ref.build_engine(self.root, d), self.name_, ids)
        for i in ids:
            assert len(detail[i]) == self.N, f"the engine's detail for {i} has {len(detail[i])} months, not {self.N}"
        return detail, summary

    # ------------------------------------------------------------ Reference
    def reference_sheet(self, mps, compare, detail, opening_heads, opening):
        """compare: (engine detail column, workbook expression, label, format); opening: {id: values}."""
        wr = self.wb.create_sheet("Reference")
        header(wr, 1, ["Policy ID", "Projection month"] + [c[2] for c in compare])
        wr.row_dimensions[1].height = 62
        row = 2
        for m in mps:
            for t, rr in enumerate(detail[m["id"]]):
                wr.cell(row=row, column=1, value=m["id"]).font = f_norm
                wr.cell(row=row, column=2, value=t + 1).font = f_norm
                for k, (key, _, _, fmt) in enumerate(compare, start=3):
                    c = wr.cell(row=row, column=k, value=rr[key])
                    c.font, c.number_format = f_norm, fmt
                row += 1
        for k in range(1, len(compare) + 3):
            wr.column_dimensions[L(k)].width = 16
        wr.freeze_panes = "C2"
        o0 = row + 2
        header(wr, o0, ["Policy ID"] + opening_heads)
        for k, m in enumerate(mps):
            wr.cell(row=o0 + 1 + k, column=1, value=m["id"]).font = f_norm
            for j, v in enumerate(opening[m["id"]], start=2):
                c = wr.cell(row=o0 + 1 + k, column=j, value=v)
                c.font, c.number_format = f_norm, MONEY
        put(wr, f"A{o0 + len(mps) + 2}", "The engine's own figures, as numbers, not formulas. Their source is on the Read me sheet.")
        self.ref_open = o0
        return o0

    # ------------------------------------------------------------ Check
    def check_sheet(self, mps, compare, letter, R0, opening_rows, compact_reference=False):
        """opening_rows: (label of a Policy result, Reference column letter) compared at the valuation date.

        For wide tables, use a one-cell reference that moves to the selected record, not a repeated range
        over every cell in the same column. The latter is costly for Calc to track across all months.
        """
        N = self.N
        wc = self.wb.create_sheet("Check", 3)
        put(wc, "A1", "Check against the engine", f_title)
        put(wc, "A2", "Policy ID"); put(wc, "B2", "=PolicyID", f_link)
        put(wc, "A3", "Tolerance"); put(wc, "B3", TOLERANCE, f_in, "0.00000")
        self.name("Tolerance", "Check!$B$3")
        put(wc, "A4", "Result", f_bold)
        CH, CR0 = 9, 10
        CRN = CR0 + N - 1
        header(wc, CH, ["Projection month"] + [c[2] for c in compare])
        wc.row_dimensions[CH].height = 62
        put(wc, "A6", "Largest difference, workbook less reference", f_bold)
        put(wc, "A7", "Within tolerance", f_bold)
        wc.column_dimensions["A"].width = 40
        for k, (key, expr, label, fmt) in enumerate(compare, start=2):
            cl = L(k)
            wc.column_dimensions[cl].width = 16
            for t in range(N):
                mine = expr.format(r=R0 + t, **letter)
                rc = L(k + 1)
                if compact_reference:
                    ref = f"OFFSET(Reference!${rc}${2 + t},(PolicyRow-1)*{N},0)"
                else:
                    ref = f"INDEX(Reference!${rc}$2:${rc}${1 + N * len(mps)},(PolicyRow-1)*{N}+{t + 1})"
                c = wc.cell(row=CR0 + t, column=k, value=f"={mine}-{ref}")
                c.font, c.number_format = f_norm, DIFF
            put(wc, f"{cl}6", f"=MAX(MAX({cl}{CR0}:{cl}{CRN}),-MIN({cl}{CR0}:{cl}{CRN}))", f_norm, "0.000000")
            put(wc, f"{cl}7", f'=IF({cl}6<=Tolerance,"Yes","No")', f_norm)
        for t in range(N):
            wc.cell(row=CR0 + t, column=1, value=t + 1).font = f_norm
        lastc, ob = L(len(compare) + 1), len(compare) + 4
        put(wc, f"{L(ob)}{CH}", "At the valuation date", f_bold)
        wc.column_dimensions[L(ob)].width = 60
        wc.column_dimensions[L(ob + 1)].width = 18
        orow = []
        o0 = self.ref_open
        for k, (label, rc) in enumerate(opening_rows):
            r = CR0 + k
            put(wc, f"{L(ob)}{r}", label)
            put(wc, f"{L(ob + 1)}{r}", f"=Policy!$B${self.res_rows[label]}-INDEX(Reference!${rc}${o0 + 1}:${rc}${o0 + len(mps)},PolicyRow)",
                f_norm, DIFF)
            orow.append(f"ABS({L(ob + 1)}{r})")
        put(wc, "B4", f'=IF(AND(MAX(B6:{lastc}6)<=Tolerance,MAX({",".join(orow)})<=Tolerance),"Matches the engine",'
            f'"Differs from the engine")', f_bold, fill=fill_key)
        wc.column_dimensions["B"].width = 30
        wc.freeze_panes = wc.cell(row=CR0, column=2)

    def save(self, out):
        self.wb.move_sheet("Inforce", offset=-(self.wb.index(self.wb["Inforce"]) - 4))
        self.wb.calculation.fullCalcOnLoad = True  # a spreadsheet program calculates every formula when it opens the file
        self.wb.save(out)


# The 2012 IAM period table and Scale G2, and the death rate in a Projection row read from them (iam_g2_sheet):
# 1 past the oldest age or where the table rate is 1, else the rate improved from the base year (ImproveOn,
# MortBaseYear: named cells of the product's Assumptions sheet), at most 1.
IAM, G2 = "tables/USA_Mortality/2012_iam_period_anb.csv", "tables/USA_Improvements/scale_g2_anb.csv"
_MORT = "INDEX({tab},MAX(MortMinAge,MIN({{age}}{{r}},MortMaxAge))-MortMinAge+1,IF(Sex=\"M\",1,2))"
ATTAINED_Q = ("IF(OR({age}{r}>MortMaxAge," + _MORT.format(tab="MortRates") + ">=1),1,MIN(1,"
              + _MORT.format(tab="MortRates") + "*(1-" + _MORT.format(tab="MortImprovement")
              + ")^(ImproveOn*({year}{r}-MortBaseYear))))")


class Projection:
    """The Projection sheet: one row a month, every step a column. A column is (key, heading, first row's
    formula, later rows' formula, format); a formula names other columns by {key} and the row by {r}
    (this row), {p} (the row before) and {n} (the row after)."""
    H, R0 = 6, 7

    def __init__(self, book):
        self.book = book
        self.RN = self.R0 + book.N - 1
        self.cols = []

    def col(self, key, head, first, rest=None, fmt=MONEY):
        self.cols.append((key, head, first, rest if rest is not None else first, fmt))

    def calendar(self):
        """The shared calendar and duration columns, from StartDate, Dur0 and IssueAge."""
        self.col("month", "Projection month", "=1", "={month}{p}+1", INT)
        self.col("date", "Month starts", "=StartDate", "=EDATE(StartDate,{month}{r}-1)", DATE)
        self.col("dur", "Policy months completed at the start", "=Dur0+{month}{r}-1", fmt=INT)
        self.col("py", "Policy year", "=INT({dur}{r}/12)+1", fmt=INT)
        self.col("year", "Calendar year", "=YEAR({date}{r})", fmt=INT)
        self.col("age", "Attained age", "=IssueAge+{py}{r}-1", fmt=INT)

    def write(self, index=2):
        wj = self.book.wb.create_sheet("Projection", index)
        H, R0, RN = self.H, self.R0, self.RN
        self.letter = {c[0]: L(k) for k, c in enumerate(self.cols, start=1)}
        put(wj, "A1", "Projection", f_title)
        put(wj, "A2", "Policy ID"); put(wj, "B2", "=PolicyID", f_link)
        put(wj, "A3", "Amounts are for all policies in the record unless a column says per policy. One row a month.")
        header(wj, H, [c[1] for c in self.cols])
        wj.row_dimensions[H].height = 62
        for k, (key, head, first_f, rest, fmt) in enumerate(self.cols, start=1):
            wj.column_dimensions[L(k)].width = 15
            for r in range(R0, RN + 1):
                c = wj.cell(row=r, column=k, value=(first_f if r == R0 else rest).format(r=r, p=r - 1, n=r + 1, **self.letter))
                c.font, c.number_format = f_norm, fmt
        wj.freeze_panes = wj.cell(row=R0, column=2)
        self.ws = wj
        return self.letter

    def rng(self, key):
        return f"Projection!${self.letter[key]}${self.R0}:${self.letter[key]}${self.RN}"
