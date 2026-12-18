"""Sensitivity summary arithmetic, plus raw-input stress recalculations.

Runs the Go engine with sensitivities and recomputes every value and delta
column of sensitivity_summary.csv from the per-folder output files, with no
code shared with the engine: each run's aggregate_summary.csv (the PVs,
records, policies and opening reserve of each line and ALL) and
balance_sheet_monthly.csv (the capital and surplus at the last month-end),
for the base (the output folder) and each sensitivity
(sensitivities/<name>/), and with scenarios each scenario_<n>/ in them.
It also checks the reprojected column against which line folders each
sensitivity wrote, and that a line it does not re-project has the base's
values.

Three runs:
  single     the shipped test lines (projection.yaml) with testdata/sensitivities.yaml
  scenarios  the three-scenario FDA line, whole life and the FIA line, scenarios
             1-3, with a lapse sensitivity on the FDA line, the whole life one
             and the FIA cap sensitivity (pv_option_budget moves with it)
  horizon    the three-scenario FDA line over 10 years with a sensitivity that
             turns lapse_at_horizon on through extends; its folder must equal,
             value for value, a plain run of the hand-edited basis (the fixture
             with lapse_at_horizon: true added), and nothing is in force at
             its end

pv_option_budget is an FIA's: 0 for a group, or a file, with no FIA.

The folder arithmetic below covers the legacy multi-line and scenario runs.
The additional raw check covers the 12 shipped term, 12 UL and 4 FDA records
for a scale, addition, replacement and mortality-table sensitivity. It
compares stressed PV, opening reserve and delta independently. It does not
independently rebuild the legacy statements, capital or other products.

Usage, from the repo root: python3 check/independent_sensitivities.py . [MODEL]"""
import csv, sys, os, subprocess, tempfile, math
from pathlib import Path
import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths, write_with_reserve_method  # noqa: E402
from _lib import term_raw, ul_raw, fda_raw  # noqa: E402
from _lib import costitems as cost  # noqa: E402
root, MODEL = model_paths()
td = MODEL
COLS = ["records", "policies", "pv_premiums", "pv_death_benefits", "pv_surrenders", "pv_expenses", "pv_commissions",
        "pv_option_budget", "pv_outgo_less_premiums", "opening_reserve", "pv_net_after_reinsurance", "opening_reserve_net_of_all_reinsurance",
        "end_capital_and_surplus", "pv_annuity_payments", "pv_annuitizations", "pv_total_outgo", "end_inforce", "opening_cash_value"]
DELTA = COLS[2:]


def run(out, *args):
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-workers", "1", "-out", out, "-policy-summary=false", *args]),
                       cwd=root, capture_output=True, text=True)
    if p.returncode != 0:
        sys.exit("FAIL engine run failed:\n" + p.stdout + p.stderr)


def rows(path):
    with open(path) as f:
        return list(csv.DictReader(f))


def strict_rows(path, expected_keys, key):
    with open(path, newline='') as f:
        reader=csv.DictReader(f)
        assert reader.fieldnames and len(reader.fieldnames)==len(set(reader.fieldnames)), f'{path}: duplicate CSV header'
        result=list(reader)
    found=[key(r) for r in result]
    assert len(found)==len(expected_keys) and len(set(found))==len(found) and set(found)==set(expected_keys), f'{path}: missing or duplicate row key ({len(found)} rows, {len(expected_keys)} expected, extra {set(found)-set(expected_keys)}, missing {set(expected_keys)-set(found)})'
    return result


def csv_mutation_probes(path, validate, amount_field, row_index):
    """Damage the actual output CSV and reread it through the live validator."""
    original=Path(path).read_bytes()
    count=0
    try:
        for kind in ('amount','NaN','missing','duplicate'):
            with open(path,newline='') as f:
                reader=csv.DictReader(f); fields=reader.fieldnames; records=list(reader)
            if kind=='amount': records[row_index][amount_field]=str(float(records[row_index][amount_field])+1000)
            elif kind=='NaN': records[row_index][amount_field]='NaN'
            elif kind=='missing': records.pop(row_index)
            else: records.append(dict(records[row_index]))
            with open(path,'w',newline='') as f:
                writer=csv.DictWriter(f,fieldnames=fields); writer.writeheader(); writer.writerows(records)
            try: validate()
            except (AssertionError,ValueError,KeyError): count+=1
            else: raise AssertionError(f'{path}: {kind} mutation accepted')
            Path(path).write_bytes(original)
    finally: Path(path).write_bytes(original)
    assert count==4
    return count


def folder_values(d):
    """Each group's values, as the summary should give them, from a run folder."""
    out = {}
    for r in rows(f"{d}/aggregate_summary.csv"):
        out[r["group"]] = {
            "records": float(r["records"]), "policies": float(r["policies"]),
            "pv_premiums": float(r["pv_premiums"]), "pv_death_benefits": float(r["pv_death_benefits"]),
            "pv_surrenders": float(r["pv_surrenders"]), "pv_expenses": float(r["pv_expenses"]),
            "pv_commissions": float(r["pv_commissions"]), "pv_option_budget": float(r.get("pv_option_budget") or 0),
            "pv_outgo_less_premiums": float(r["pv_outgo_less_premiums"]),
            "opening_reserve": float(r["opening_reserve"]),
            "pv_net_after_reinsurance": float(r["pv_net_after_reinsurance"]),
            "opening_reserve_net_of_all_reinsurance": float(r["opening_reserve_net_of_all_reinsurance"]), "end_capital_and_surplus": None,
            "pv_annuity_payments": float(r["pv_annuity_payments"]), "pv_annuitizations": float(r["pv_annuitizations"]),
            "pv_total_outgo": float(r["pv_total_outgo"]), "end_inforce": float(r["end_inforce"]),
            "opening_cash_value": float(r["opening_cash_value"])}
    bs = f"{d}/balance_sheet_monthly.csv"
    if os.path.exists(bs):
        for r in rows(bs):
            out[r["group"]]["end_capital_and_surplus"] = float(r["capital_and_surplus"])  # the last month wins
    return out


def check(out, label):
    summary = rows(f"{out}/sensitivity_summary.csv")
    names = []
    for r in summary:
        if r["sensitivity"] not in names:
            names.append(r["sensitivity"])
    scenarios = sorted({r["scenario"] for r in summary}, key=lambda s: int(s) if s else 0)
    base_vals = {sc: folder_values(f"{out}/scenario_{sc}" if sc else out) for sc in scenarios}
    n, worst, bad = 0, 0.0, 0
    for r in summary:
        name, sc, line = r["sensitivity"], r["scenario"], r["line"]
        top = out if name == "base" else f"{out}/sensitivities/{name}"
        d = f"{top}/scenario_{sc}" if sc else top
        want = folder_values(d)[line]
        base = base_vals[sc][line]
        for c in COLS:
            got = r[c]
            w = want[c]
            if w is None:
                ok = got == ""
            else:
                diff = abs(float(got) - w)
                worst = max(worst, diff)
                ok = diff <= 5e-7 * max(1.0, abs(w))
            n += 1
            if not ok:
                bad += 1
                print(f"{label}: {name} {sc} {line} {c} = {got}, from the folders {w}")
        for c in DELTA:
            dg, pg = r[c + "_delta"], r[c + "_delta_pct"]
            if name == "base" or want[c] is None or base[c] is None:
                ok = dg == "" and pg == ""
            else:
                dw = want[c] - base[c]
                ok = abs(float(dg) - dw) <= 5e-7 * max(1.0, abs(dw))
                if base[c] == 0:
                    ok = ok and pg == ""
                else:
                    ok = ok and abs(float(pg) - dw / base[c]) <= 1e-7
            n += 2
            if not ok:
                bad += 1
                print(f"{label}: {name} {sc} {line} {c} delta {dg} ({pg}), from the folders {want[c]} - {base[c]}")
        # reprojected: the sensitivity wrote the line's own folder.
        if name != "base" and line != "ALL":
            wrote = os.path.isdir(f"{top}/{line}") or os.path.isdir(f"{d}/{line}")
            if (r["reprojected"] == "Y") != wrote:
                bad += 1
                print(f"{label}: {name} {sc} {line} reprojected {r['reprojected']}, line folder written: {wrote}")
            if r["reprojected"] == "N" and any(want[c] != base[c] for c in COLS if c != "end_capital_and_surplus"):
                bad += 1
                print(f"{label}: {name} {sc} {line} is not re-projected but differs from the base")
    expect = len(names) * len(scenarios) * len({r["line"] for r in summary})
    if len(summary) != expect:
        bad += 1
        print(f"{label}: {len(summary)} rows, want {expect}")
    print(f"{label}: {len(names) - 1} sensitivities, {len(scenarios)} scenario(s), {n} values compared, worst difference {worst:.2e}")
    return bad



def raw_stress_check(tmp):
    """Recalculate stressed values and deltas from every shipped raw record."""
    model = Path(MODEL); tmp = Path(tmp) / 'raw'; tmp.mkdir()
    term_file = model / 'liability_assumptions_term.yaml'
    ul_file = model / 'liability_assumptions_ul.yaml'
    fda_file = model / 'liability_assumptions_fda.yaml'
    sources = {'term': term_file, 'ul': ul_file, 'fda': fda_file}
    data = {p: term_raw.rows(model / f'modelpoints_{p}.csv') for p in sources}
    assert {p: len(v) for p, v in data.items()} == {'term': 12, 'ul': 12, 'fda': 4}
    nf = term_raw.load(model / 'nonforfeiture/preneed_us_snfl.yaml')
    ul_raw.configure(root, MODEL); fda_raw.configure(root)
    # Full copies are used solely to anchor the original relative paths while
    # exercising operator overlays; the oracle reads the original YAML files.
    for product, source in sources.items():
        content = source.read_text()
        content = content.replace('../tables/', str(Path(root) / 'tables') + '/')
        for rel in ('interest_scenarios.yaml', 'ul_coi_select_ultimate.csv', 'ul_sc_per_1000.csv'):
            content = content.replace(': ' + rel, ': ' + str(model / rel))
        (tmp / f'{product}_base.yaml').write_text(content)
    fixture = Path(root) / 'testdata/audit2_s8'
    # A copied mortality table with every finite rate multiplied by 1.05.
    table = fixture / 'mortality_105.csv'
    assert table.exists()
    cases = {
        'scale_term': ('term', cost.items_yaml('expenses', cost.scaled(yaml.safe_load(term_file.read_text()), 'expenses', 'maintenance', 'per_policy', 1.10))),
        'add_ul': ('ul', 'universal_life:\n  charges:\n    policy_fee_monthly: {plus: 2.00}\n'),
        'replace_fda': ('fda', 'account_value:\n  contract:\n    policy_fee: 24.00\n'),
        'table_term': ('term', f'mortality:\n  table: {table}\n'),
    }
    for name, (product, body) in cases.items():
        (tmp / f'{name}.yaml').write_text(f'format_version: 2\nextends: {product}_base.yaml\n' + body)
    scen = (str(model / 'interest_scenarios.yaml'), 1)  # the UL and FDA lines' rates: the projection's
    (tmp / 'projection.yaml').write_text('valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n'
                                         f'scenarios: {{interest: {scen[0]}, run: {scen[1]}}}\nlines_of_business:\n' + ''.join(
        f'  - {{name: {p}, product: {p}, inforce: {model}/modelpoints_{p}.csv, '
        f'inforce_layout: {model}/inforce/actuarigo_{"standard" if p == "term" else p}.yaml, '
        f'assumptions: {tmp}/{p}_base.yaml}}\n' for p in sources))
    (tmp / 'sensitivities.yaml').write_text('sensitivities:\n' + ''.join(
        f'  - name: {name}\n    lines: {{{product}: {name}.yaml}}\n' for name, (product, _) in cases.items()))
    run(str(tmp / 'out'), '-projection', write_with_reserve_method(str(tmp / 'projection.yaml')), '-nonforfeiture', str(model / 'nonforfeiture/preneed_us_snfl.yaml'), '-financials', str(model / 'financials.yaml'),
        '-sensitivities', str(tmp / 'sensitivities.yaml'))
    # Raw expected values: source assumptions plus one explicit stress per case.
    term_base = term_raw.load(term_file)
    ul_base = ul_raw.load_fixture_basis(ul_file, scen)
    fda_base = fda_raw.load_fixture_basis(fda_file, scen)
    expected = {}
    def compute(product, case):
        fields = ('pv_premiums', 'pv_death_benefits', 'pv_surrenders', 'pv_expenses', 'pv_commissions', 'opening_reserve', 'end_inforce')
        totals = {k: 0.0 for k in fields + (('opening_cash_value',) if product != 'ul' else ())}
        for mp in data[product]:
            if product == 'term':
                b = yaml.safe_load(yaml.safe_dump(term_base))
                if case == 'scale_term': b['expenses']['items'] = cost.scaled(b, 'expenses', 'maintenance', 'per_policy', 1.1)
                if case == 'table_term': b['mortality']['table'] = str(table)
                _, s, _ = term_raw.project(mp, b, nf, root, MODEL)
                s['opening_cash_value'] = s['opening_cash_value_total']
            elif product == 'ul':
                b = dict(ul_base)
                if case == 'add_ul': b['fee'] += 2
                _, rows_, s = ul_raw.project(b, mp)
                s['opening_reserve'] = ul_raw.prospective_reserves(b, rows_)[0]
            else:
                b = dict(fda_base)
                if case == 'replace_fda': b['policy_fee'] = 24.0
                _, rows_, s = fda_raw.project(b, mp)
                s['opening_reserve'] = fda_raw.reserve_values('pv_cash_flows', b, mp, rows_, s)[0]
                s['opening_cash_value'] = s['opening_cash_value_total']
            for k in totals:
                if k in s: totals[k] += s[k]
        return totals
    for p in sources: expected[('base', p)] = compute(p, 'base')
    for name, (p, _) in cases.items(): expected[(name, p)] = compute(p, name)
    summary = rows(str(tmp / 'out/sensitivity_summary.csv'))
    keys = [(r['sensitivity'], r['scenario'], r['line']) for r in summary]
    wanted = {(n, '', p) for n in ('base', *cases) for p in (*sources, 'ALL')}
    def validate(rs):
        got_keys = [(r['sensitivity'], r['scenario'], r['line']) for r in rs]
        assert len(got_keys) == len(wanted) and set(got_keys) == wanted, 'missing or duplicate sensitivity key'
        count, worst, changes = 0, 0., set()
        for r in rs:
            name, p = r['sensitivity'], r['line']
            if p == 'ALL': continue
            if name != 'base' and p != cases[name][0]: continue
            want = expected.get((name, p), expected[('base', p)])
            base = expected[('base', p)]
            for k, value in want.items():
                for field, target in ((k, value), (k+'_delta', value-base[k])) if name != 'base' else ((k, value),):
                    got = float(r[field]); assert math.isfinite(got) and math.isfinite(target), f'{name}/{p}/{field} nonfinite'
                    err = abs(got-target)/max(1.,abs(target)); worst=max(worst,err); count += 1
                    assert err <= 1e-6, f'{name}/{p}/{field}: raw {target:.12g}, engine {got:.12g}, error {err:.3g}'
                    if field.endswith('_delta') and abs(target)>1e-5: changes.add(name)
        assert changes == set(cases), f'nonzero stress missing: {set(cases)-changes}'
        return count, worst
    count, worst = validate(summary)
    # Four real output mutations, including the two key-path failures.
    import copy
    probes = []
    def from_mutated_csv(altered):
        path=tmp/'mutated_sensitivity_summary.csv'
        with path.open('w',newline='') as f:
            writer=csv.DictWriter(f,fieldnames=list(summary[0]))
            writer.writeheader(); writer.writerows(altered)
        return rows(str(path))
    for label, mutate in (
        ('changed amount', lambda x: x.__setitem__('pv_expenses', str(float(x['pv_expenses'])+1000))),
        ('NaN', lambda x: x.__setitem__('pv_expenses', 'NaN')),
        ('wrong delta', lambda x: x.__setitem__('pv_expenses_delta', str(float(x['pv_expenses_delta'])+1000))),
    ):
        altered = copy.deepcopy(summary); target = next(r for r in altered if r['sensitivity']=='scale_term' and r['line']=='term')
        mutate(target)
        try: validate(from_mutated_csv(altered))
        except (AssertionError, ValueError): probes.append(label)
        else: raise AssertionError(f'{label} probe accepted')
    for label, altered in (('missing key', summary[:-1]), ('duplicate key', summary+[summary[-1]])):
        try: validate(from_mutated_csv(altered))
        except AssertionError: probes.append(label)
        else: raise AssertionError(f'{label} probe accepted')
    print(f'raw stresses: 28 shipped records, 4 changes, {count} independent value/delta comparisons, worst relative error {worst:.2e}; probes rejected: {", ".join(probes)}')
    return 0


def asset_stress_check(tmp):
    """Rebuild a stressed trading portfolio using raw term liability cash flows."""
    from _lib.asset_projection_raw import converted, rebuild
    model = Path(MODEL); d = Path(tmp) / 'asset'; d.mkdir()
    # The trading asset model (actuarigo upgrade's conversion of the old single asset file
    # assets/assets_trading.yaml, TD1c) on scenario 2; the stress adds 5 bps to the investment
    # expense of the holdings (all_portfolios) and of what the strategy buys (a strategy file).
    asset_model = model / 'asset_models/trading.yaml'
    portfolio, strategy = 'asset_inforce_rated', 'assets_trading'
    asset = converted(str(asset_model), portfolio, strategy)
    stressed = {**asset, 'investment_expense': asset['investment_expense'] + 0.0005}
    (d/'all_portfolios.yaml').write_text(f"format_version: 3\ninvestment_expense: {stressed['investment_expense']}\n")
    spath = model / 'strategies' / f'{strategy}.yaml'
    st = yaml.safe_load(spath.read_text())
    st['spreads']['table'] = str((spath.parent / st['spreads']['table']).resolve())
    st['bought_assets']['investment_expense'] += 0.0005
    (d/'strategy_stressed.yaml').write_text(yaml.safe_dump(st, sort_keys=False))
    base_fin = model / 'financials_assets_trading.yaml'
    basis = model / 'liability_assumptions_term.yaml'
    (d/'projection.yaml').write_text(f'''valuation_date: 2026-01-31
horizon_years: 20
time_step: monthly
extends: {asset_model}
scenarios: {{run: 2}}
lines_of_business:
  - {{name: term, product: term, inforce: {model}/modelpoints_term.csv, inforce_layout: {model}/inforce/actuarigo_standard.yaml, assumptions: {basis}}}
''')
    (d/'sens.yaml').write_text('sensitivities:\n  - name: asset_cost_up\n    all_portfolios: all_portfolios.yaml\n    strategy: strategy_stressed.yaml\n')
    run(str(d/'out'), '-projection', write_with_reserve_method(str(d/'projection.yaml')), '-nonforfeiture', str(model/'nonforfeiture/preneed_us_snfl.yaml'), '-financials', str(base_fin),
        '-portfolios', portfolio, '-strategy', strategy, '-sensitivities', str(d/'sens.yaml'))
    raw = []
    nf = term_raw.load(model/'nonforfeiture/preneed_us_snfl.yaml'); b = term_raw.load(basis)
    for mp in term_raw.rows(model/'modelpoints_term.csv'):
        months, summary, _ = term_raw.project(mp,b,nf,root,MODEL,months=240)
        raw.append((months,summary))
    liab = [-sum(item[0][t]['_outgo'] for item in raw) for t in range(240)]
    reserve = sum(item[1]['opening_reserve'] for item in raw)
    base, _, _, _ = rebuild(str(base_fin), asset=asset, liability_flows=liab, opening_reserve=reserve, scenario=2)
    stress, _, _, _ = rebuild(str(base_fin), asset=stressed, liability_flows=liab, opening_reserve=reserve, scenario=2)
    assert len(base) == len(stress) == 240
    summary_path=d/'out/sensitivity_summary.csv'
    asset_paths={name:d/'out'/('.' if name=='base' else 'sensitivities/asset_cost_up')/'asset_cashflows.csv' for name in ('base','asset_cost_up')}
    summary_keys={(n,'',p) for n in ('base','asset_cost_up') for p in ('term','ALL')}
    def net_assets(last):
        return last['book_value_eom']+last['accrued_eom']+last['cash_eom']
    def validate_assets():
        summary=strict_rows(summary_path,summary_keys,lambda r:(r['sensitivity'],r['scenario'],r['line']))
        by_name={r['sensitivity']:r for r in summary if r['line']=='ALL'}
        count=0; worst=0.; nonzero=False
        for name,expected in (('base',base),('asset_cost_up',stress)):
            actual=strict_rows(asset_paths[name],set(range(241)),lambda r:int(r['month']))
            actual.sort(key=lambda r:int(r['month']))
            for t,(want,got) in enumerate(zip(expected,actual[1:]),1):
                assert int(got['month'])==t
                for k in ('net_investment_income','investment_expenses','book_value_eom','cash_eom','realized_gains'):
                    value=float(got[k]); target=want[k]
                    assert math.isfinite(value) and math.isfinite(target),f'{name}/{t}/{k}: nonfinite'
                    err=abs(value-target)/max(1.,abs(target)); worst=max(worst,err); count+=1
                    assert err<=1e-6,f'{name}/{t}/{k}: raw {target:.12g}, engine {value:.12g}'
                    if name!='base' and k=='net_investment_income' and abs(target-base[t-1][k])>1e-5: nonzero=True
        assert nonzero,'asset stress has no effect'
        for name,target in (('base',net_assets(base[-1])),('asset_cost_up',net_assets(stress[-1]))):
            value=float(by_name[name]['end_capital_and_surplus'])
            assert math.isfinite(value) and math.isfinite(target) and abs(value-target)/max(1.,abs(target))<=1e-6,f'{name} asset capital: raw {target}, engine {value}'
            count+=1
        delta=net_assets(stress[-1])-net_assets(base[-1])
        value=float(by_name['asset_cost_up']['end_capital_and_surplus_delta'])
        assert math.isfinite(value) and math.isfinite(delta) and abs(value-delta)/max(1.,abs(delta))<=1e-6,f'asset capital delta: raw {delta}, engine {value}'
        return count+1,worst,delta
    n,worst,delta=validate_assets()
    probes=csv_mutation_probes(summary_path,validate_assets,'end_capital_and_surplus',3)
    for path in asset_paths.values():
        probes+=csv_mutation_probes(path,validate_assets,'net_investment_income',1)
    print(f'raw asset stress: 12 term records, 240 months, {n} asset comparisons, worst relative error {worst:.2e}; terminal capital delta {delta:.6f}; {probes} physical CSV probes rejected')
    return 0


def relative_table_check(tmp):
    """Inherited from_table stays relative to its original file in a stress."""
    model=Path(MODEL); d=Path(tmp)/'table_origin'; d.mkdir()
    base=model/'tableindex/term_lapse_age_policy_year.yaml'
    table=model/'tableindex/lapse_age_policy_year.csv'
    stress=cost.items_yaml('expenses',cost.scaled(yaml.safe_load((model/'liability_assumptions_term.yaml').read_text()),'expenses','maintenance','per_policy',1.1))
    (d/'relative.yaml').write_text(f'extends: {base}\n'+stress)
    (d/'equivalent.yaml').write_text(f'extends: {base}\nlapse:\n  rates_by_policy_year: {{from_table: {table}}}\n'+stress)
    (d/'projection.yaml').write_text(f'''valuation_date: 2026-01-31
horizon_years: 1
time_step: monthly
lines_of_business:
  - {{name: term, product: term, inforce: {model}/modelpoints_term.csv, inforce_layout: {model}/inforce/actuarigo_standard.yaml, assumptions: {base}}}
''')
    (d/'sens.yaml').write_text('sensitivities:\n  - name: inherited\n    lines: {term: relative.yaml}\n  - name: explicit\n    lines: {term: equivalent.yaml}\n')
    run(str(d/'out'), '-projection',write_with_reserve_method(str(d/'projection.yaml')),'-nonforfeiture',str(model/'nonforfeiture/preneed_us_snfl.yaml'),'-financials',str(model/'financials.yaml'),
        '-sensitivities',str(d/'sens.yaml'))
    summary_path=d/'out/sensitivity_summary.csv'
    base_path=d/'out/aggregate_cashflows.csv'
    stress_path=d/'out/sensitivities/inherited/aggregate_cashflows.csv'
    records=term_raw.rows(model/'modelpoints_term.csv')
    groups={'term','ALL'}
    flow_keys={(group,str(month)) for group in groups for month in range(1,13)}
    summary_keys={(name,'',line) for name in ('base','inherited','explicit') for line in ('term','ALL')}
    raw_delta=sum(float(r['policy_count'])*(60.0*1.1-60.0)/12 for r in records)
    def validate_table():
        summ=strict_rows(summary_path,summary_keys,lambda r:(r['sensitivity'],r['scenario'],r['line']))
        by_key={(r['sensitivity'],r['line']):r for r in summ}
        a,b=by_key['inherited','term'],by_key['explicit','term']
        for k in ('pv_premiums','pv_death_benefits','pv_surrenders','pv_expenses','pv_commissions','opening_reserve'):
            x,y=float(a[k]),float(b[k])
            assert math.isfinite(x) and math.isfinite(y) and math.isclose(x,y,rel_tol=1e-10,abs_tol=1e-6),f'from_table origin {k}: {a[k]} vs {b[k]}'
        base_rows=strict_rows(base_path,flow_keys,lambda r:(r['group'],r['month']))
        stress_rows=strict_rows(stress_path,flow_keys,lambda r:(r['group'],r['month']))
        base1=next(r for r in base_rows if r['group']=='ALL' and r['month']=='1')
        stress1=next(r for r in stress_rows if r['group']=='ALL' and r['month']=='1')
        x,y=float(base1['expenses']),float(stress1['expenses'])
        assert math.isfinite(x) and math.isfinite(y)
        actual=y-x
        assert math.isclose(actual,raw_delta,rel_tol=1e-8,abs_tol=1e-5),f'first-month raw maintenance delta {raw_delta}, engine {actual}'
    validate_table()
    probes=csv_mutation_probes(summary_path,validate_table,'pv_expenses',2)
    for path in (base_path,stress_path):
        content=rows(str(path))
        index=next(i for i,r in enumerate(content) if r['group']=='ALL' and r['month']=='1')
        probes+=csv_mutation_probes(path,validate_table,'expenses',index)
    print(f'from_table: 12 term records, inherited and explicit paths agree on six stressed values; raw month-1 expense delta {raw_delta:.6f}; {probes} physical CSV probes rejected')
    return 0

with tempfile.TemporaryDirectory() as tmp:
    bad = 0
    try: raw_stress_check(tmp); asset_stress_check(tmp); relative_table_check(tmp)
    except (AssertionError, ValueError, KeyError) as exc:
        bad += 1; print(f"FAIL raw sensitivities: {exc}")
    run(f"{tmp}/single", "-projection", f"{td}/projection.yaml", "-nonforfeiture", f"{td}/nonforfeiture/preneed_us_snfl.yaml", "-financials", f"{td}/financials.yaml",
        "-sensitivities", f"{td}/sensitivities.yaml")
    bad += check(f"{tmp}/single", "single")

    proj = f"{tmp}/projection.yaml"
    # The whole life bases elect no reduced paid-up: the run has no nonforfeiture basis to buy it.
    for name, b in (("wl.yaml", f"{td}/liability_assumptions_wl.yaml"), ("wl_lapse_down_20.yaml", f"{td}/sens/whole_life_lapse_down_20.yaml")):
        with open(f"{tmp}/{name}", "w") as f:
            f.write(f"format_version: 2\nextends: {b}\nrpu_election: 0\n")
    with open(proj, "w") as f:
        f.write(f"""valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {{interest: {td}/interest_scenarios_3.yaml, index: {td}/index_scenarios.yaml, run: 1}}
lines_of_business:
  - {{name: whole_life, product: whole_life, inforce: {td}/modelpoints_wl.csv, inforce_layout: {td}/inforce/actuarigo_standard.yaml, assumptions: {tmp}/wl.yaml}}
  - {{name: fda, product: fda, inforce: {td}/modelpoints_fda.csv, inforce_layout: {td}/inforce/actuarigo_fda.yaml, assumptions: {td}/fda_three_scenarios.yaml}}
  - {{name: fia, product: fia, inforce: {td}/modelpoints_fia.csv, inforce_layout: {td}/inforce/actuarigo_fia.yaml, assumptions: {td}/liability_assumptions_fia.yaml}}
""")
    with open(f"{tmp}/fda_lapse.yaml", "w") as f:
        f.write(f"extends: {td}/fda_three_scenarios.yaml\nbasis_name: fda lapse_down_20\nformat_version: 2\nlapse:\n  scalar: 0.8\n")
    with open(f"{tmp}/sens.yaml", "w") as f:
        f.write(f"""sensitivities:
  - name: fda_lapse_down_20
    lines: {{fda: fda_lapse.yaml}}
  - name: wl_lapse_down_20
    lines: {{whole_life: {tmp}/wl_lapse_down_20.yaml}}
  - name: nier_down_100bp
    financials: {td}/sens/financials_nier_down_100bp.yaml
  - name: fia_cap_down_1pct
    lines: {{fia: {td}/sens/fia_cap_down_1pct.yaml}}
""")
    run(f"{tmp}/scen", "-projection", proj, "-nonforfeiture", "none", "-financials", f"{td}/financials.yaml",
        "-scenarios", "1-3", "-sensitivities", f"{tmp}/sens.yaml")
    bad += check(f"{tmp}/scen", "scenarios")

    # horizon: a sensitivity flipping lapse_at_horizon through extends is the
    # hand-edited basis.
    src = open(f"{td}/fda_three_scenarios.yaml").read()
    src = src.replace("../tables/", f"{root}/tables/")
    with open(f"{tmp}/fda_horizon_edited.yaml", "w") as f:
        f.write(src + "\nlapse_at_horizon: true\n")
    with open(f"{tmp}/fda_horizon.yaml", "w") as f:
        f.write(f"extends: {td}/fda_three_scenarios.yaml\nformat_version: 2\nlapse_at_horizon: true\n")
    with open(f"{tmp}/sens_horizon.yaml", "w") as f:
        f.write("sensitivities:\n  - name: fda_lapse_at_horizon\n    lines: {fda: fda_horizon.yaml}\n")
    line = "  - {{name: fda, product: fda, inforce: {td}/modelpoints_fda.csv, inforce_layout: {td}/inforce/actuarigo_fda.yaml, assumptions: {b}}}\n"
    head = f"valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nscenarios: {{interest: {td}/interest_scenarios_3.yaml, run: 1}}\nlines_of_business:\n"
    for name, b in (("projection_horizon_base.yaml", f"{td}/fda_three_scenarios.yaml"), ("projection_horizon_edited.yaml", f"{tmp}/fda_horizon_edited.yaml")):
        with open(f"{tmp}/{name}", "w") as f:
            f.write(head + line.format(td=td, b=b))
    common = ("-nonforfeiture", "none", "-financials", f"{td}/financials.yaml")
    run(f"{tmp}/hz", "-projection", write_with_reserve_method(f"{tmp}/projection_horizon_base.yaml"), *common, "-sensitivities", f"{tmp}/sens_horizon.yaml")
    run(f"{tmp}/hz_edited", "-projection", write_with_reserve_method(f"{tmp}/projection_horizon_edited.yaml"), *common)
    bad += check(f"{tmp}/hz", "horizon")
    flipped, edited = f"{tmp}/hz/sensitivities/fda_lapse_at_horizon/fda", f"{tmp}/hz_edited/fda"
    # The basis' own identity (its name is the same; its hash and files differ) aside, every value agrees.
    own = {"basis_sha256", "basis_sources", "projection_sha256", "basis_format_version"}
    for fname in ("aggregate_summary.csv", "aggregate_cashflows.csv", "balance_sheet_monthly.csv", "income_statement_monthly.csv"):
        a, b = rows(f"{flipped}/{fname}"), rows(f"{edited}/{fname}")
        if len(a) != len(b):
            bad += 1
            print(f"horizon: {fname}: {len(a)} rows through extends, {len(b)} hand-edited")
            continue
        for ra, rb in zip(a, b):
            for k in ra:
                if k not in own and ra[k] != rb[k]:
                    bad += 1
                    print(f"horizon: {fname} {ra.get('group')} {ra.get('month', '')} {k}: {ra[k]} through extends, {rb[k]} hand-edited")
    end = [r for r in rows(f"{edited}/aggregate_summary.csv") if r["group"] == "ALL"][0]
    if float(end["end_inforce"]) != 0 or not float(end["horizon_inforce"]) > 0:
        bad += 1
        print(f"horizon: end_inforce {end['end_inforce']}, horizon_inforce {end['horizon_inforce']}: want 0 and policies lapsed at the horizon")
    print(f"horizon: the sensitivity through extends equals the hand-edited basis; {float(end['horizon_inforce']):.4f} policies lapsed at the horizon")

print("all agree" if bad == 0 else f"{bad} differences")
sys.exit(1 if bad else 0)
