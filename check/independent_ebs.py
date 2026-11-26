"""Gating, *limited* raw-input EBS fixture check.

Runs the shipped 22-record EBS close; independently projects the 20 term and
whole-life records in the standard block and compares its opening BEL and
16-point annual path. It also compares the raw not-eligible holdings' market
value. Checks all nine SBA output rows are finite and unique. Those scenario
values, lapse cost and risk margin are NOT independently recomputed;
this script does not close the EBS product-oracle gap. The coupled FDA earned
rate and SBA asset solve are the open calculations. The scalar/maximum check is
an internal output consistency guard only, never counted as an independent
calculation. Synthetic fixture; unvetted, not a BMA return. Raw numerical
expectations never read engine output.
"""
import csv
import os
import shutil
import subprocess
import sys
from pathlib import Path

import yaml
from _lib.ebs_raw import compare, csv_rows, excluded_market_value, finite, general_standard_bel, certain_spia_outgo
from _lib.model import paths, engine
from _lib.scratch import mkdtemp


def scalar(folder, node):
    path = folder / (node.replace('/', '__').replace('=', '-') + '.scalars.yaml')
    data = yaml.safe_load(path.read_text())
    if data.get('node') != node or len(data.get('scalars') or []) != 1:
        raise ValueError(f"{node}: missing or duplicate scalar")
    return finite(data['scalars'][0]['value'], node)


def scenarios(folder, node):
    path = folder / node.replace('/', '__').replace('=', '-') / 'scenarios.csv'
    if not path.exists():
        raise ValueError(f'{node}: scenario file missing; nearby: {[p.name for p in folder.glob("*bel_sba*")]}')
    with path.open(newline='') as stream:
        records = csv.reader(line for line in stream if not line.startswith('#'))
        head = next(records)
        rows = list(records)
    if not head or head[0] != 'scenario' or len(rows) != 9:
        raise ValueError(f"{node}: expected nine scenario rows")
    numbers = [int(row[0]) for row in rows]
    if len(set(numbers)) != 9 or numbers != list(range(1, 10)):
        raise ValueError(f"{node}: missing, repeated or out-of-order scenario")
    if any(len(row) != len(head) for row in rows):
        raise ValueError(f"{node}: missing scenario value")
    return head, rows


def sba_consistency(folder, node):
    """Internal output integrity only: scenario figures are not raw expectations."""
    head, rows = scenarios(folder, node)
    if head != ['scenario', 'name', 'required_starting_assets', 'binding']:
        raise ValueError(f'{node}: unexpected SBA scenario columns {head}')
    amounts = [finite(row[2], f'scenario {row[0]} required starting assets') for row in rows]
    flags = [finite(row[3], f'scenario {row[0]} binding') for row in rows]
    if sorted(flags) != [0.] * 8 + [1.]:
        raise ValueError(f'{node}: expected one binding scenario')
    maximum = max(0., max(amounts))
    if flags[amounts.index(max(amounts))] != 1:
        raise ValueError(f'{node}: binding flag does not mark maximum')
    compare(maximum, scalar(folder, node), 'SBA internal maximum', 1e-12)
    return amounts


def main():
    root, model = paths()
    source = Path(model) / 'reporting/ebs'
    if not (source / 'projection.yaml').exists():
        raise ValueError(f"shipped EBS fixture unavailable: {source}")
    lines = {name: csv_rows(source / 'inforce' / f'{name}.csv', 'id')
             for name in ('spia', 'fda', 'term', 'wl')}
    if {name: len(rows) for name, rows in lines.items()} != {'spia': 1, 'fda': 1, 'term': 11, 'wl': 9}:
        raise ValueError('EBS fixture record inventory changed; review this check')
    if len(set(row['id'] for records in lines.values() for row in records)) != 22:
        raise ValueError('duplicate policy IDs across EBS lines')
    holdings = csv_rows(source / 'assets/holdings.csv', 'asset_id')
    if len(holdings) != 4:
        raise ValueError('EBS holdings inventory changed; review this check')
    expected_excluded = excluded_market_value(holdings)
    standard_by_policy, standard_path = general_standard_bel(root, source)
    standard = sum(standard_by_policy.values())
    spia_outgo = certain_spia_outgo(lines['spia'][0], '2026-01-31', 180)

    temp = Path(mkdtemp(prefix='audit2_ebs_'))
    # The source keeps its own relative references. Copy its tree and the
    # mortality table at the same relative depth; neither is an expectation.
    fixture = temp / 'testdata/reporting/ebs'
    fixture.parent.mkdir(parents=True)
    shutil.copytree(source, fixture)
    tables = temp / 'tables/USA_Mortality'
    tables.mkdir(parents=True)
    shutil.copy2(Path(root) / 'tables/USA_Mortality/2015_preneed_basic_alb.csv', tables)
    projection = fixture / 'projection.yaml'
    common = ['go', 'run', './cmd/actuarigo']
    for verb in ('new', 'run'):
        args = ['period', verb, '-model', str(projection)]
        if verb == 'new':
            args += ['-reserves', 'none', '-nonforfeiture', 'none', '-financials', str(fixture/'financials.yaml'), '-input', 'market='+str(fixture/'reporting/market.yaml')]
        args += ['-date', '2026-01-31']
        command = engine(model, common + args)
        result = subprocess.run(command, cwd=root, capture_output=True, text=True)
        if result.returncode:
            raise ValueError(f"EBS period {verb} failed ({result.returncode}): {result.stderr[-1200:]} {result.stdout[-1200:]}")
    folder = fixture / 'reporting/periods/2026-01-31.tmp/results'
    if not folder.exists():
        raise ValueError('EBS period results missing')
    node = 'ebs/bel_sba/block=deal_7'
    worst = compare(expected_excluded, scalar(folder, node+'/excluded_assets'), 'not-eligible market value')
    worst = max(worst, compare(standard, scalar(folder, 'ebs/bel/block=general'), 'general standard BEL', 1e-6))
    path_file = folder/'ebs__bel_sa__block-general/path.csv'
    with path_file.open(newline='') as stream:
        path_rows = list(csv.reader(line for line in stream if not line.startswith('#')))
    if path_rows[0] != ['month', 'value'] or len(path_rows) != 17:
        raise ValueError('general BEL annual path: missing or duplicate rows')
    for year, (record, want) in enumerate(zip(path_rows[1:], standard_path)):
        if len(record) != 2 or int(record[0]) != 12*year:
            raise ValueError(f'general BEL year {year}: missing, duplicate or wrong month')
        worst = max(worst, compare(want, record[1], f'general BEL year {year}', 1e-6))
    required = sba_consistency(folder, node)
    bel = scalar(folder, node)
    head, rows = scenarios(folder, node)
    # Mutate actual close files, then use the same readers and comparison as
    # the live gate. Restore them in the scratch copy after each probe.
    standard_node = 'ebs/bel/block=general'
    scalar_file = folder/(standard_node.replace('/', '__').replace('=', '-')+'.scalars.yaml')
    saved_scalar = scalar_file.read_text()
    for bad in (standard+max(100., abs(standard)*.01), float('nan')):
        try:
            data = yaml.safe_load(saved_scalar)
            data['scalars'][0]['value'] = bad
            scalar_file.write_text(yaml.safe_dump(data))
            try:
                compare(standard, scalar(folder, standard_node), 'general standard BEL', 1e-6)
            except ValueError:
                pass
            else:
                raise ValueError('amount or NaN mutation accepted')
        finally:
            scalar_file.write_text(saved_scalar)
    try:
        compare(float('nan'), standard, 'nonfinite expectation probe')
    except ValueError:
        pass
    else:
        raise ValueError('nonfinite expectation accepted')
    for bad_rows in (rows[:-1], rows+[rows[0]]):
        probe = folder/'ebs__bel_sba__block-deal_7/scenarios.csv'
        saved = probe.read_text()
        try:
            with probe.open('w', newline='') as stream:
                writer = csv.writer(stream)
                writer.writerow(head)
                writer.writerows(bad_rows)
            try:
                scenarios(folder, node)
            except ValueError:
                pass
            else:
                raise ValueError('missing/duplicate scenario mutation accepted')
        finally:
            probe.write_text(saved)
    sba_scalar = folder/'ebs__bel_sba__block-deal_7.scalars.yaml'
    saved = sba_scalar.read_text()
    try:
        data = yaml.safe_load(saved)
        data['scalars'][0]['value'] = bel + 1
        sba_scalar.write_text(yaml.safe_dump(data))
        try:
            sba_consistency(folder, node)
        except ValueError:
            pass
        else:
            raise ValueError('SBA scalar amount mutation accepted')
    finally:
        sba_scalar.write_text(saved)
    scenario_file = folder/'ebs__bel_sba__block-deal_7/scenarios.csv'
    saved = scenario_file.read_text()
    try:
        changed = [list(row) for row in rows]
        changed[3][2] = str(float(changed[3][2]) + 1)
        with scenario_file.open('w', newline='') as stream:
            writer = csv.writer(stream)
            writer.writerow(head)
            writer.writerows(changed)
        try:
            sba_consistency(folder, node)
        except ValueError:
            pass
        else:
            raise ValueError('SBA scenario amount mutation accepted')
    finally:
        scenario_file.write_text(saved)
    requirements = (folder.parent/'requirements.yaml').read_text()
    if 'These calculations have not been vetted. Do not rely on them for valuation reporting.' not in requirements:
        raise ValueError('EBS unvetted notice missing from close')
    print(f'PASS EBS limited gate: 22 records inventoried, 20 general policies raw projected, gross certain SPIA outgo {sum(spia_outgo):.12g}, 4 holdings, 9 scenarios, 18 raw numerical comparisons; standard BEL {standard:.12g}; observed SBA required values {required}; observed SBA BEL {bel:.12g}; worst relative error {worst:.3g}; tolerance 1e-6 BEL path/1e-9 holding; amount, NaN, missing, duplicate probes rejected. SBA values, lapse cost, risk margin remain unverified.')


if __name__ == '__main__':
    try:
        main()
    except (OSError, ValueError, KeyError, IndexError, AssertionError) as error:
        print(f'FAIL EBS: {error}')
        sys.exit(1)
