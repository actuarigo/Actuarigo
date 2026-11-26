"""VM-20 2026 9.C.6/9.C.7 source-cell check and raw assumption arithmetic.

Every shipped mortality grading and margin cell is compared with a frozen
numeric transcription from a read-only VM-20 library. Every Table K cell is compared with
a separate transcription of the source NAIC workbook (VM-20 App2.H). The nine
shipped asset holdings and the three 12-row quarterly synthetic tables are
checked for complete, finite raw arithmetic. Engine observation comparison
is reported separately below; these arithmetic checks alone do not vet the
VM-20 basis. These calculations have not been vetted. Do not rely on them for valuation reporting.
"""

import csv
from _lib.tables import decrement_dicts
from collections import Counter
import math
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import yaml

from _lib.vm20_assumptions import (rows, finite, grading_weight, band, blend,
                                    annual_improvement, nearest_wal, default_components, maximum_net_spread)
from _lib.model import engine as engine_cmd

ROOT = Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()
MODEL = Path(sys.argv[2] if len(sys.argv) > 2 else ROOT / "testdata").resolve()
TOL = 1e-12

# A read-only observation adapter: the expected par below is calculated in
# Python from the shipped holdings and tables. This adapter only asks the
# exported Go asset API for the projected holdings snapshots.
ASSET_OBSERVER = r'''package main
import (
 "fmt"
 "os"
 "path/filepath"
 "time"
 "github.com/actuarigo/actuarigo/assets"
)
func main(){
 model:=os.Args[1]; root:=os.Args[2]; d:=filepath.Join(model,"reporting/vm20"); cls:=filepath.Join(model,"reporting/ebs/assets"); sd:=filepath.Join(root,"testdata/audit2_s4"); val,_:=time.Parse("2006-01-02","2026-01-31")
 for _,name:=range []string{"t","u","w","oas"}{
  file:=filepath.Join(d,"holdings_"+name+".csv"); layout:=filepath.Join(cls,"layout.yaml")
  if name=="oas" {file=filepath.Join(sd,"holdings_oas.csv");layout=filepath.Join(sd,"layout_oas.yaml")}
  spec:=assets.PoolSpec{Source:"s4",ValuationDate:val,Portfolios:[]assets.PortfolioSpec{{Name:"p_"+name,Assumptions:filepath.Join(cls,"assumptions.yaml"),Classes:[]assets.ClassSpec{{Name:"p_"+name,Holdings:assets.FileRef{File:file,Layout:layout},Assumptions:filepath.Join(cls,"class_assumptions.yaml")}}}}}
  c,err:=assets.LoadPool(spec,assets.LoadOptions{});if err!=nil{panic(err)}
  o,err:=assets.LoadOverlay(filepath.Join(d,"vm20_rules.yaml"));if err!=nil{panic(err)}
  cp,err:=o.Apply(c);if err!=nil{panic(err)}
  if name=="oas" {fmt.Printf("M,%.12f\n",cp.DefaultCosts.MaxNetSpreadAdjustment());for _,month:=range []int{1,13,25,37}{v,ok:=cp.Spreads.AtMonth("BBB",7,month);if !ok{panic("missing spread")};fmt.Printf("S,%d,%.12f\n",month,v)}}
  r,err:=assets.Project(cp,assets.Options{ValuationDate:val,Months:36,SnapshotMonths:[]int{12,24,36},Unscaled:true});if err!=nil{panic(err)}
  for _,sn:=range r.Snapshots {for _,h:=range sn.Holdings{fmt.Printf("%s,%d,%s,%.10f\n",name,sn.Month,h.ID,h.Par)}}
 }
}
'''


def shipped_margins(name):
    entries = rows(ROOT / "tables/USA_Mortality/vm20_margins" / name)
    cells = {(int(r["attained_age"]), int(r["credibility"])): finite(r["margin"])
             for r in entries}
    if len(entries) != len(cells):
        raise AssertionError(f"{name}: duplicate shipped row")
    return cells


def compare_cells(name, got, want):
    if got.keys() != want.keys():
        raise AssertionError(f"{name}: keys differ: missing {want.keys() - got.keys()}, extra {got.keys() - want.keys()}")
    for key, value in want.items():
        if (got[key] != value if isinstance(value, tuple) else abs(got[key] - value) > TOL):
            raise AssertionError(f"{name} {key}: shipped {got[key]}, library {value}")
    return len(want)


def check_library():
    counts = {}
    source_rows = rows(ROOT / "testdata/audit2_s4/mortality_source_2026.csv")
    source = {}
    for r in source_rows:
        kind = r["table"]
        key = (int(r["attained_age_or_credibility"]), int(r["credibility"])) if r["credibility"] else int(r["attained_age_or_credibility"])
        bucket = source.setdefault(kind, {})
        if key in bucket:
            raise AssertionError(f"duplicate source {kind} {key}")
        value = tuple(map(int, r["value"].split("|"))) if kind == "grading" else finite(r["value"])
        bucket[key] = value
    if len(source_rows) != 1263:
        raise AssertionError(f"source mortality rows {len(source_rows)}, want 1263")
    counts["Buhlmann"] = compare_cells("Buhlmann", shipped_margins("company_buhlmann.csv"),
        source["buhlmann"])
    counts["limited fluctuation"] = compare_cells("limited fluctuation", shipped_margins("company_limited_fluctuation.csv"),
        source["limited"])
    industry_rows = rows(ROOT / "tables/USA_Mortality/vm20_margins/industry.csv")
    shipped = {int(r["attained_age"]): finite(r["margin"]) for r in industry_rows}
    if len(shipped) != len(industry_rows):
        raise AssertionError("duplicate shipped industry age")
    counts["industry"] = compare_cells("industry", shipped, source["industry"])
    grading_rows = rows(ROOT / "tables/USA_Mortality/vm20_grading.csv")
    shipped_g = {int(r["credibility"]): (int(r["a"]), int(r["b"]), int(r["c"]))
                 for r in grading_rows}
    if len(shipped_g) != len(grading_rows):
        raise AssertionError("duplicate shipped grading credibility")
    counts["grading"] = compare_cells("grading", shipped_g, source["grading"])
    source_k = Counter(tuple(r.values()) for r in rows(ROOT / "testdata/audit2_s4/table_k_source_2026.csv"))
    shipped_k = Counter(tuple(r.values()) for r in rows(ROOT / "tables/USA_Assets/vm20_table_k.csv"))
    if source_k != shipped_k:
        raise AssertionError(f"Table K cells differ: missing {source_k - shipped_k}, extra {shipped_k - source_k}")
    counts["Table K"] = sum(source_k.values())
    return counts


def check_raw():
    table = {}
    for file, value in (("table_a.csv", "rate"), ("tables_f_g.csv", "spread"),
                        ("tables_h_i.csv", "spread")):
        rs = rows(MODEL / "reporting/vm20" / file)
        if len(rs) != 12:
            raise AssertionError(f"{file}: {len(rs)} rows, want 12")
        table[file] = {}
        for r in rs:
            key = (r["rating"], finite(r["wal_at_valuation"]))
            if key in table[file]:
                raise AssertionError(f"{file}: duplicate {key}")
            table[file][key] = finite(r[value])
    assets = []
    for name in ("t", "u", "w"):
        rs = rows(MODEL / f"reporting/vm20/holdings_{name}.csv")
        if len(rs) != 3:
            raise AssertionError(f"holdings_{name}: {len(rs)} rows, want 3")
        assets.extend(rs)
    tk = {(r["scale"], r["rating"]): int(r["pbr_rating"])
          for r in rows(ROOT / "tables/USA_Assets/vm20_table_k.csv")}
    computed = 0
    for r in assets:
        rating = r["rating"]
        pbr = tk.get(("sp", rating))
        if pbr is None:
            raise AssertionError(f"asset {r['asset_id']}: no Table K rating {rating}")
        key = f"PBR{pbr}"
        wal = (int(r["maturity_date"][:4]) - 2026) + (int(r["maturity_date"][5:7]) - 1) / 12
        value = lambda file: nearest_wal({term: x for (rating_, term), x in table[file].items() if rating_ == key}, wal)
        a, f, h = (value(file) for file in ("table_a.csv", "tables_f_g.csv", "tables_h_i.csv"))
        for year in (1, 2, 3, 4):
            components = default_components(a, f, h, year=year)
            finite(sum(components))
            computed += 1
    return len(assets), computed, table, tk, assets


def check_asset_engine(table, tk, assets):
    with tempfile.TemporaryDirectory(prefix="audit2_s4_bridge_") as out:
        bridge = Path(out) / "observe.go"
        bridge.write_text(ASSET_OBSERVER)
        env = dict(os.environ, GOARCH="amd64", GOMAXPROCS="2")
        result = subprocess.run(["go", "run", str(bridge), str(MODEL), str(ROOT)], cwd=ROOT,
                                env=env, capture_output=True, text=True)
        if result.returncode:
            raise AssertionError(f"asset observer failed: {result.stderr[-1000:]}")
    observed = {}
    observed_m = None
    observed_spreads = {}
    lines = result.stdout.splitlines()
    probe = os.environ.get("AUDIT2_S4_PROBE", "")
    if probe in ("amount", "nan"):
        cells = lines[0].split(",")
        cells[3] = str(float(cells[3]) + 1) if probe == "amount" else "nan"
        lines[0] = ",".join(cells)
    elif probe == "missing":
        lines.pop(0)
    elif probe == "duplicate":
        lines.append(lines[0])
    elif probe:
        raise ValueError(f"unknown probe {probe}")
    for line in lines:
        if line.startswith("M,"):
            if observed_m is not None:
                raise AssertionError("duplicate maximum net spread observation")
            observed_m = finite(line.split(",")[1])
            continue
        if line.startswith("S,"):
            _, month, value = line.split(",")
            month = int(month)
            if month in observed_spreads:
                raise AssertionError(f"duplicate spread month {month}")
            observed_spreads[month] = finite(value)
            continue
        portfolio, month, ident, amount = line.split(",")
        key = (portfolio, int(month), ident)
        if key in observed:
            raise AssertionError(f"asset observer duplicate {key}")
        observed[key] = finite(amount)
    expected = {}
    oas_rows = rows(ROOT / "testdata/audit2_s4/holdings_oas.csv")
    if len(oas_rows) != 3:
        raise AssertionError("synthetic OAS holdings must have 3 rows")
    def wal_of(r):
        maturity = r["maturity_date"]
        return (int(maturity[:4]) - 2026) + (int(maturity[5:7]) - 1) / 12
    def components_of(r):
        pbr = f"PBR{tk[('sp', r['rating'])]}"
        def lookup(file):
            return nearest_wal({term: value for (rating, term), value in table[file].items()
                                if rating == pbr}, wal_of(r))
        return tuple(lookup(file) for file in ("table_a.csv", "tables_f_g.csv", "tables_h_i.csv"))
    oas_inputs = []
    class_rules = yaml.safe_load((MODEL / "reporting/ebs/assets/class_assumptions.yaml").read_text())
    investment_expense = finite(class_rules["investment_expense"])
    for r in oas_rows:
        if r["oas"]:
            a, f, h = components_of(r)
            s = default_components(a, f, h)[1]
            oas_inputs.append((finite(r["book_value"]), wal_of(r), finite(r["oas"]), a, s, investment_expense))
    avg_wal = sum(x[1] for x in oas_inputs) / len(oas_inputs)
    threshold_row = {file: nearest_wal({term: value for (rating, term), value in table[file].items()
                                       if rating == "PBR9"}, avg_wal)
                     for file in ("table_a.csv", "tables_f_g.csv", "tables_h_i.csv")}
    a9, f9, h9 = (threshold_row[file] for file in ("table_a.csv", "tables_f_g.csv", "tables_h_i.csv"))
    m = maximum_net_spread(oas_inputs, (f9, a9, default_components(a9, f9, h9)[1]))
    if observed_m is None or abs(observed_m - m) > 1e-10:
        raise AssertionError(f"maximum net spread {observed_m}, raw {m}")
    cur = nearest_wal({term: value for (rating, term), value in table["tables_f_g.csv"].items()
                       if rating == "PBR9"}, 7)
    long = nearest_wal({term: value for (rating, term), value in table["tables_h_i.csv"].items()
                        if rating == "PBR9"}, 7)
    spread_worst = 0.0
    if observed_spreads.keys() != {1, 13, 25, 37}:
        raise AssertionError(f"spread observation months {observed_spreads.keys()}")
    for month, got in observed_spreads.items():
        want = cur + (long-cur) * min((month-1)//12 / 3, 1)
        spread_worst = max(spread_worst, abs(got - want))
        if abs(got - want) > 1e-10:
            raise AssertionError(f"spread month {month}: {got}, raw {want}")
    for r in assets + oas_rows:
        ident = r["asset_id"]
        portfolio = "oas" if r in oas_rows else ident[0]
        a, f, h = components_of(r)
        par = finite(r["par"])
        for year in (1, 2, 3):
            if portfolio == "oas" and year >= wal_of(r):
                continue  # the holding has paid principal at its maturity
            par *= 1 - sum(default_components(a, f, h, m if portfolio == "oas" else 0, year=year))
            expected[(portfolio, 12 * year, ident)] = par
    if observed.keys() != expected.keys():
        raise AssertionError(f"asset snapshots missing {expected.keys() - observed.keys()}, extra {observed.keys() - expected.keys()}")
    worst = 0.0
    for key, want in expected.items():
        error = abs(observed[key] - want)
        worst = max(worst, error)
        if error > 1e-6:
            raise AssertionError(f"asset {key}: par {observed[key]}, raw {want}")
    return len(expected), worst, m, spread_worst


def check_mortality_engine(case):
    """Compare monthly annual mortality from raw dates, tables and assumption files."""
    assumptions = ROOT / f"testdata/audit2_s4/mortality{case}.yaml"
    def merge(a, b):
        result = dict(a)
        for k, v in b.items():
            result[k] = merge(result[k], v) if isinstance(v, dict) and isinstance(result.get(k), dict) else v
        return result
    def load_assumptions(path):
        doc = yaml.safe_load(path.read_text())
        parent = doc.pop("extends", None)
        return merge(load_assumptions((path.parent / parent).resolve()), doc) if parent else doc
    mortality = load_assumptions(assumptions)["mortality"]
    toward = mortality["toward"]
    cred = finite(toward["credibility"])
    def table_rows(path):
        source = (ROOT / "testdata/audit2_s4" / path).resolve()
        entries = decrement_dicts(source)
        if not entries:
            raise AssertionError(f"empty mortality table {source}")
        period = sum(k.startswith("dur") for k in entries[0])
        return entries, period
    company_entries, company_period = table_rows(mortality["table"])
    industry_entries, industry_period = table_rows(toward["table"])
    company_table = {(r["sex"], int(r["issue_age"])): r for r in company_entries}
    industry_table = {(r["sex"], r["smoker"], int(r["issue_age"])): r for r in industry_entries}
    def source_q(table, key, policy_year, period):
        if policy_year <= period:
            return finite(table[key][f"dur{policy_year}"])
        ultimate_age = key[-1] + policy_year - 1 - period
        ultimate_age = min(max(ultimate_age, min(k[-1] for k in table)), max(k[-1] for k in table))
        return finite(table[(*key[:-1], ultimate_age)]["ultimate"])
    method = toward.get("credibility_method", "buhlmann")
    cm = rows(ROOT / "tables/USA_Mortality/vm20_margins" /
              ("company_limited_fluctuation.csv" if method == "limited_fluctuation" else "company_buhlmann.csv"))
    im = rows(ROOT / "tables/USA_Mortality/vm20_margins/industry.csv")
    grading = rows(ROOT / "tables/USA_Mortality/vm20_grading.csv")
    pct_cred = math.floor(cred * 100 + .5)
    abc = tuple(int(max((g for g in grading if int(g["credibility"]) <= pct_cred),
                        key=lambda g: int(g["credibility"]))[k]) for k in ("a", "b", "c")) if pct_cred >= 20 else (0, 0, 0)
    weights = None
    if toward["weights"] != "vm20":
        weights = rows(assumptions.parent / toward["weights"])
        if [int(r["policy_year"]) for r in weights] != list(range(1, len(weights) + 1)):
            raise AssertionError("weights CSV missing or duplicate policy year")
        weights = [finite(r["rate"]) for r in weights]
    improvement = mortality["improvement"]
    if improvement["type"] != "generational":
        raise AssertionError("this fixture needs generational improvement")
    rate = finite(improvement["rate"])
    scalar = finite(mortality.get("scalar", 1))
    company_year = int(str(toward["experience_date"])[:4])
    industry_year = int(str(toward["table_date"])[:4])
    inforce = MODEL / "us_stat/fixture_vm20_term.csv"
    layout = MODEL / "inforce/actuarigo_term_plt.yaml"
    with tempfile.TemporaryDirectory(prefix="audit2_s4_") as out:
        projection = Path(out) / "projection.yaml"
        projection.write_text("valuation_date: 2026-01-31\nhorizon_years: 4\ntime_step: monthly\n"
                              "cash_flow_timing: 0.5\nlines_of_business:\n"
                              "  - name: s4_mortality\n    product: term\n"
                              f"    inforce: {inforce}\n    inforce_layout: {layout}\n"
                              f"    assumptions: {assumptions}\n    reserves: none\n")
        cmd = engine_cmd(str(MODEL), ["go", "run", "./cmd/actuarigo", "-projection", str(projection),
                                      "-reserves", "none", "-nonforfeiture", "none", "-financials", "none",
                                      "-detail", "all", "-out", out])
        done = subprocess.run(cmd, cwd=ROOT, capture_output=True, text=True)
        if done.returncode:
            raise AssertionError(f"engine run failed: {done.stderr[-1200:]}")
        records = rows(inforce)
        if len(records) != 3:
            raise AssertionError(f"term records: {len(records)}, want 3")
        worst = 0.0
        for r in records:
            detail = rows(Path(out) / "s4_mortality" / f"{r['id']}_cashflows.csv")
            if len(detail) != 48:
                raise AssertionError(f"{r['id']}: {len(detail)} detail rows, want 48")
            issued = r["issue_date"]
            issued_y, issued_m = int(issued[:4]), int(issued[5:7])
            smoker = "NS" if r["smoker"] == "nonsmoker" else "SM"
            issue_age = int(r["issue_age"])
            for month, observed in enumerate(detail, 1):
                absolute = 2026 * 12 + month  # month 1 starts February 2026
                calendar_year, month_zero = divmod(absolute, 12)
                calendar_month = month_zero + 1
                elapsed = (calendar_year - issued_y) * 12 + calendar_month - issued_m
                policy_year = elapsed // 12 + 1
                age = issue_age + policy_year - 1
                cq = source_q(company_table, (r["sex"], issue_age), policy_year, company_period)
                iq = source_q(industry_table, (r["sex"], smoker, issue_age), policy_year, industry_period)
                if cred < .20:
                    weight = 0.0
                elif weights is not None:
                    weight = weights[min(policy_year - 1, len(weights) - 1)]
                else:
                    weight = grading_weight(policy_year, cred, abc, int(toward["claims_duration"]),
                                            issue_age, int(toward["company_to"]), int(toward["grade_to"]))
                margins = toward.get("margins", "vm20") == "vm20"
                want = scalar * blend(cq, iq, weight, band(cm, age, pct_cred) if margins else 0,
                             band(im, age) if margins else 0,
                             annual_improvement(rate, company_year, calendar_year),
                             annual_improvement(rate, industry_year, calendar_year))
                got = finite(observed["qx_annual"])
                worst = max(worst, abs(got - want))
                if abs(got - want) > 1e-10:
                    raise AssertionError(f"{case} {r['id']} month {month}: qx annual {got}, raw {want}")
        return len(records) * 48, worst


def main():
    c = check_library()
    assets, calculations, table, tk, holdings = check_raw()
    mortality = [check_mortality_engine(case) for case in ("", "_low", "_weights", "_limited")]
    terms, worst = sum(c for c, _ in mortality), max(e for _, e in mortality)
    asset_compares, asset_worst, m, spread_worst = check_asset_engine(table, tk, holdings)
    print(f"PASS library cells {c}; raw assets {assets}, annual component cases {calculations}; "
          f"engine mortality records {terms}, worst {worst:.3g}; asset par comparisons {asset_compares}, "
          f"worst {asset_worst:.3g}; M {m:.8g}, spread worst {spread_worst:.3g}; "
          f"tolerances cells {TOL}, mortality 1e-10, asset 1e-6")


if __name__ == "__main__":
    try:
        main()
    except Exception as e:
        print(f"FAIL VM-20 assumptions: {e}")
        sys.exit(1)
