#!/usr/bin/env python3
"""Write single-holding inputs for the tagged Go valuation probe."""
import csv
import json
import sys
from pathlib import Path

import yaml
from valuate import CONFIG, HERE, add_csv_case, generate, starter_settings


def table(path, columns, rows):
    with path.open('w', newline='') as f:
        w = csv.DictWriter(f, fieldnames=columns)
        w.writeheader()
        w.writerows(rows)


def layout(path, record, columns, constants=None):
    fields = {column: {'column': column} for column in columns}
    fields.update({k: {'value': v} for k, v in (constants or {}).items()})
    path.write_text(yaml.safe_dump({
        'name': record, 'record': record, 'fields': fields,
        'file': {'type': 'delimited', 'delimiter': ',', 'header': True},
    }))


def main(dest):
    dest.mkdir(parents=True, exist_ok=True)
    starter = [
        ('bond', 'bonds', 'holdings', 'bond', 'b5_0000'),
        ('mortgage', 'cml', 'mortgages', 'mortgage', 'm5_0000'),
        ('clo', 'clo', 'clo', 'clo', 'c5_0000'),
        ('abs', 'abs', 'abs', 'abs', 'a5_0000'),
    ]
    bindings = []
    (dest / "portfolio.yaml").write_text("defaults: {method: haircut}\nratings: {scheme: letters}\n")
    for name, typ, file, fmt, asset_id in starter:
        rows = []
        add_csv_case(rows, name, f'{file}_us_term.csv', asset_id)
        holding = rows[0][2]
        holdings = dest / f'{name}.csv'
        table(holdings, tuple(holding), [holding])
        bindings.append(dict(Name=name, Type=typ, ID=asset_id, Holdings=str(holdings),
                             Layout=str(CONFIG / 'formats' / 'assets' / f'{fmt}_holdings.yaml')))
    for name, h in yaml.safe_load((HERE / 'fixtures.yaml').read_text()).items():
        h = dict(h)
        flows = h.pop('flows', None)
        h['book_value'] = h['par']
        h['rating'] = 'AAA'
        if name == "cmbs":
            h["coupon_type"] = "wac"  # §3.3 holds WAC fixed, as in the independent fixture.
        holdings = dest / f'{name}.csv'
        fmt = dest / f'{name}.yaml'
        typ, record, const = {
            'cmbs': ('cmbs', 'structured_holdings', {'structure': 'cmbs'}),
            'schedule_ba': ('schedule_ba', 'bond_holdings', {'statement_schedule': 'BA'}),
            'external': ('external', 'external_holdings', {}),
        }[name]
        table(holdings, tuple(h), [h])
        layout(fmt, record, tuple(h), const)
        binding = dict(Name=name, Type=typ, ID=h['asset_id'], Holdings=str(holdings), Layout=str(fmt))
        if flows:
            file, form = dest / 'flows.csv', dest / 'flows.yaml'
            cols = ('asset_id', 'month', 'interest', 'principal', 'recovery', 'default_loss')
            table(file, cols, [dict(zip(cols, (h['asset_id'], *row))) for row in flows])
            layout(form, 'external_cashflows', cols)
            binding.update(Cashflows=str(file), CashflowLayout=str(form))
        bindings.append(binding)
    # Cross-repricing only: these diagnostic spreads are independent outputs,
    # never inputs to production calibration or the opening-spread projection.
    for mode, carry in (('Baseline', False), ('Aligned', True)):
        for row in generate(carry):
            m = row['projection_month']
            if m and 'solved_spread' in row:
                binding = next(b for b in bindings if b['Name'] == row['asset_class'])
                binding.setdefault(mode + 'Spreads', []).append(row['solved_spread'])
    proj = starter_settings(CONFIG)
    segments = yaml.safe_load((CONFIG / 'segments.yaml').read_text())['segments']
    cash = next(s['opening_cash'] for s in segments if s['name'] == 's_bm_myga')
    (dest / 'inputs.json').write_text(json.dumps(dict(
        Cases=bindings, ValuationDate=str(proj['valuation_date']), OpeningCash=cash,
        Scenarios=str(CONFIG / 'scenarios' / 'interest_scenarios.yaml'))))


if __name__ == '__main__':
    main(Path(sys.argv[1]).resolve())
