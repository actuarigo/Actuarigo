#!/usr/bin/env python3
"""Compare engine dividend interest adjustments to Hagstrom (March 2022), p12 Table1.

Usage: python3 check/independent_external.py ROOT [MODEL]
The source inputs are frozen in ROOT/testdata/audit_external/hagstrom.csv.
This checks the interest adjustment using the author's printed reserve/scale,
not the derivation of that reserve, mortality, or the entire participating policy.
Unprinted 5% dividends are independently derived, never labelled published.
"""
import csv
import json
import math
import pathlib
import subprocess
import sys

from _lib.model import engine, paths
from _lib.scratch import mkdtemp

root, model = paths()
root = pathlib.Path(root)
source = root / 'testdata/audit_external/hagstrom.csv'
with source.open() as f:
    raw = list(csv.DictReader(f))
if len(raw) != 5 or {r['policy_year'] for r in raw} != {'10', '20', '30', '40', '65'}:
    sys.exit('FAIL unexpected Hagstrom source rows')
try:
    refs = {int(r['policy_year']): {k: float(v) for k, v in r.items()} for r in raw}
    if not all(math.isfinite(v) for row in refs.values() for v in row.values()):
        raise ValueError('nonfinite source input')
except (ValueError, TypeError) as exc:
    sys.exit('FAIL Hagstrom source input: ' + str(exc))
scratch = pathlib.Path(mkdtemp(prefix='audit-external-'))
# Intermediate years are zero-filled solely to support the lookup. Only source
# rows are compared. Reserves/NP are declared inputs, not taken from engine output.
with (scratch / 'scale.csv').open('w') as f:
    f.write('issue_age,policy_year,rate\n')
    for year in range(1, 87):
        f.write(f"35,{year},{refs.get(year, {}).get('scale_dividend', 0)}\n")
with (scratch / 'reserve.csv').open('w') as f:
    f.write('issue_age,policy_year,rate\n')
    for year in range(1, 87):
        f.write(f"35,{year},{refs.get(year + 1, {}).get('reserve_boy', 0)}\n")
(scratch / 'np.csv').write_text('issue_age,rate\n35,10.8959\n')
(scratch / 'basis.yaml').write_text('''format_version: 2
basis_name: Hagstrom printed-input interest adjustment
maturity_age: 121
dividends:
  method: scale
  scale: {table: scale.csv}
  first_dividend_year: 1
  interest_adjustment:
    dividend_rate: 0.05
    scale_rate: 0.0525
    base:
      kind: reserve_table
      table: reserve.csv
      net_premium: {table: np.csv}
''')
(scratch / 'layout.yaml').write_text('''name: external printed-input benchmark
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date, date_format: YYYY-MM-DD}
  face: {column: face}
  policy_count: {column: policy_count}
  premium_mode: {column: premium_mode}
  pay_years: {column: pay_years}
  modal_premium: {column: modal_premium}
  dividend_option: {column: dividend_option}
''')
(scratch / 'inforce.csv').write_text('id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,dividend_option\nHAGSTROM,M,35,2026-01-31,1000,1,annual,86,1,cash\n')
(scratch / 'projection.yaml').write_text(f'''valuation_date: 2026-01-31
horizon_years: 65
time_step: monthly
lines_of_business:
  - name: hagstrom
    product: whole_life
    inforce: {scratch}/inforce.csv
    inforce_layout: {scratch}/layout.yaml
    assumptions: {scratch}/basis.yaml
''')
cmd = engine(model, ['go', 'run', './cmd/actuarigo', '-projection', str(scratch / 'projection.yaml'),
                    '-nonforfeiture', 'none', '-reserves', 'none', '-financials', 'none',
                    '-detail', 'all', '-out', str(scratch / 'out')])
p = subprocess.run(cmd, cwd=root, text=True, capture_output=True)
if p.returncode:
    sys.exit('FAIL external benchmark engine run: ' + p.stderr + p.stdout)
files = list((scratch / 'out').rglob('HAGSTROM_cashflows.csv'))
if len(files) != 1:
    sys.exit(f'FAIL expected one detail CSV, found {files}')
with files[0].open() as f:
    rows = list(csv.DictReader(f))
if len(rows) != 780:
    sys.exit(f"FAIL external detail length {len(rows)}, expected 780")
failures = []
worst = 0
for year, ref in refs.items():
    row = rows[12 * year - 2]  # issue month is already elapsed at valuation
    if int(row["policy_year"]) != year or not math.isfinite(float(row["inforce_bom"])) or abs(float(row["inforce_bom"]) - 1) > 1e-10:
        sys.exit(f"FAIL unexpected timing/decrements in source year {year}")
    # Based only on the source's rounded table inputs. The published text gives
    # year10's change as 0.245; rounded printed inputs imply 0.24466475.
    adjustment = (0.05 - 0.0525) * (ref['reserve_boy'] + ref['net_premium'])
    dividend = max(0, ref['scale_dividend'] + adjustment)
    for column, expected in [('dividend_interest_adjustment', adjustment), ('dividends', dividend)]:
        actual = float(row[column])
        error = abs(actual - expected)
        worst = max(worst, error)
        if not math.isfinite(actual) or not math.isfinite(expected) or error > 1e-8:  # output CSV has ten decimals; fixed printed inputs
            failures.append(f'year {year} {column}: {actual} vs {expected}')
if failures:
    sys.exit('FAIL external Hagstrom: ' + '; '.join(failures))
print(f'PASS external Hagstrom: 10 engine values from original p12 Table1; worst {worst:.3g}; rounded-input interest adjustment only')

# Fassel's own printed surrender values buy extended term on Basis A.
# Do not substitute the internally generated year5 net level reserve.
basis = (root / 'testdata/nonforfeiture/preneed_us_snfl.yaml').read_text()
basis = basis.replace('../../tables/USA_Mortality/1980_cso_ultimate_alb.csv', str(root / 'testdata/snfl_examples/1941_cso_davis_anb.csv'))
basis = basis.replace('interest_rate: 0.045', 'interest_rate: 0.025')
basis = basis.replace('pct_of_average_amount: 0.01', 'pct_of_average_amount: 0')
basis = basis.replace('pct_of_nonforfeiture_premium: 1.25', 'pct_of_nonforfeiture_premium: 0')
basis += '\ndeath_benefit_timing: end_of_policy_year\npremium_annuity: annual\n'
(scratch / 'snfl.yaml').write_text(basis)
p = subprocess.run(['go', 'run', str(root / 'testdata/audit_external/snfl_probe.go'), str(scratch / 'snfl.yaml')], cwd=root, text=True, capture_output=True)
if p.returncode:
    sys.exit('FAIL external Fassel engine probe: ' + p.stderr)
factors = json.loads(p.stdout)
if set(factors) != {'5', '10', '15', '18', '19'}:
    sys.exit('FAIL external Fassel missing/unexpected factor years')
for year, values in factors.items():
    if not values or not all(isinstance(x, (float, int)) and math.isfinite(x) for x in values):
        sys.exit(f'FAIL external Fassel invalid factors at {year}')
with (root / 'testdata/audit_external/fassel.csv').open() as f:
    source_rows = list(csv.DictReader(f))
    if len(source_rows) != 5 or {r['policy_year'] for r in source_rows} != {'5', '10', '15', '18', '19'}:
        sys.exit('FAIL unexpected Fassel source rows')
    for row in source_rows:
        if not all(math.isfinite(float(value)) for value in row.values()):
            sys.exit('FAIL nonfinite Fassel source input')
        cv = float(row['cash_value']) / 1000
        prior = 0
        for years, factor in enumerate(factors[row['policy_year']]):
            if factor >= cv:
                days = math.ceil(365 * (cv - prior) / (factor - prior))
                if years != int(row['term_years']) or abs(days - int(row['term_days'])) > 1:
                    sys.exit(f'FAIL external Fassel year {row["policy_year"]}: {years}y {days}d')
                break
            prior = factor
        else:
            sys.exit('FAIL external Fassel: printed value exceeds available term')
print('PASS external Fassel: 5 printed surrender values buy published Basis A terms, including year5; tolerance 1 day')
