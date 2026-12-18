"""Compare the frozen docs-only SBA rebuild with three scoped engine captures."""
import argparse
import csv
import json
import math
from collections import Counter, defaultdict
from datetime import date
from decimal import Decimal, ROUND_HALF_UP
from pathlib import Path

import yaml

import rebuild

HERE = Path(__file__).resolve().parent
REGIME = HERE.parents[3] / 'regimes/ebs/tables'
GRID = {3: '3m', 12: '1y', 60: '5y', 120: '10y', 360: '30y'}
NOTICE = 'These calculations have not been vetted. Do not rely on them for valuation reporting.'


def close(a, b, abs_tol=1e-5):
    return math.isclose(a, b, rel_tol=0, abs_tol=abs_tol)


def write_csv(path, rows):
    with path.open('w', newline='') as stream:
        w = csv.DictWriter(stream, fieldnames=list(rows[0]), lineterminator='\n')
        w.writeheader()
        w.writerows(rows)


def engine_curve(native):
    store = native / 'examples/starter/model/config/store/blobs'
    header = ','.join(('scenario', 'time', *GRID.values()))
    for path in store.glob('*/*'):
        if path.is_file() and 100_000 < path.stat().st_size < 1_000_000:
            with path.open(newline='') as stream:
                if stream.readline().rstrip() == header:
                    stream.seek(0)
                    rows = list(csv.DictReader(stream))
                    if len(rows) == 9 * 541:
                        yield path.name, rows


def credit_source_check():
    # Engineering-assisted, not a docs-only input. Month 1 has no prior loss
    # or post-opening trades, so each write-down uses opening book plus accrual.
    def rows(file):
        with (REGIME / file).open(newline='') as f:
            return list(csv.DictReader(line for line in f if not line.startswith('#')))
    mapping = {r['rating']: r['column'] for r in rows('dd_rating_columns.csv')}
    def year_one(part):
        return {r['rating']: Decimal(r['rate']) for r in rows(f'dd_sr_unsecured_{part}.csv')
                if r['projection_year'] == '1'}
    default, downgrade = year_one('expected_loss'), year_one('downgrade')
    month_one = {}
    for k in default:
        annual = default[k] + downgrade[k].quantize(Decimal('0.0001'), rounding=ROUND_HALF_UP)
        month_one[k] = 1.0 - (1.0 - float(annual)) ** (1.0 / 12)
    blocks = rebuild.config(rebuild.CONFIG / 'blocks.yaml')['blocks']
    block = next(b for b in blocks if b['name'] == 'bm_myga')
    segment = next(s for s in rebuild.config(rebuild.CONFIG / 'segments.yaml')['segments']
                   if s['name'] == block['segment'])
    portfolios = {p['name']: p for p in rebuild.config(rebuild.CONFIG / 'projection.yaml')['asset_portfolios']}
    held, rates = Counter(), defaultdict(float)
    as_of = date(2025, 12, 31)
    for portfolio in segment['portfolios']:
        for klass in portfolios[portfolio]['classes']:
            for b in rebuild.csv_rows(rebuild.CONFIG / klass['file']):
                if b['sba_category'] == 'not_eligible':
                    continue
                coupon_period = 12 // int(b.get('payment_frequency') or b['frequency'])
                date_anchor = date.fromisoformat(b.get('maturity_date') or b['window_end_date'])
                elapsed = -rebuild.month_offset(as_of, date_anchor) % coupon_period
                ai = float(b.get('accrued_interest') or float(b['par']) * float(b['coupon_rate']) * elapsed / 12)
                held[b['rating']] += 1
                rates[b['rating']] += (float(b['book_value']) + ai) * month_one[mapping[b['rating']]]
    return held, rates


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('native', type=Path)
    p.add_argument('zero', type=Path)
    p.add_argument('dense', type=Path)
    p.add_argument('--out', type=Path, default=HERE)
    args = p.parse_args()
    args.out.mkdir(exist_ok=True, parents=True)
    print(NOTICE)
    sources = {k: json.loads((getattr(args, k) / 'bm_myga_engine.json').read_text())
               for k in ('native', 'zero', 'dense')}
    baseline = {(int(r['scenario']), int(r['month'])): r for r in rebuild.csv_rows(HERE / 'replication.csv')}
    full_liability = {(int(r['scenario']), int(r['month'])): float(r['liability_net_outflow'])
                      for r in rebuild.csv_rows(HERE / 'liabilities.csv')}
    [(curve_hash, curves)] = list(engine_curve(args.native))
    count, largest, first = Counter(), {}, None
    by_scenario = defaultdict(lambda: [0, 0, 0.0])
    for raw in curves:
        s, month = int(raw['scenario']), int(raw['time'])
        ref = baseline[s, month]
        for term, label in {1: '3m', **GRID}.items():
            actual, expected = float(raw[label]), float(ref[f'prescribed_spot_{term}m'])
            gap = actual - expected
            if close(actual, expected, 5.01e-11):
                count['grid_match' if term != 1 else '1m_match'] += 1
                if term == 1:
                    by_scenario[s][0] += 1
            else:
                assert term == 1
                row = (s, month, term, actual, expected, gap * 10000)
                first = first or row
                count['1m_miss'] += 1
                by_scenario[s][1] += 1
                by_scenario[s][2] = max(by_scenario[s][2], abs(row[-1]))
                if not largest or abs(row[-1]) > abs(largest['row'][-1]):
                    largest = {'row': row}
    print('Native market.shocks data blob:', curve_hash)
    print('Curve cases:', dict(count), 'first (s,m,t,engine,direct,bp):', first, 'max:', largest)
    print('1m matches/misses/max absolute bp per scenario:', dict(by_scenario))
    unscaled = float(baseline[0, 0]['unscaled_opening_position'])
    eligible, month1_loss = credit_source_check()
    print('Eligible by rating:', dict(sorted(eligible.items())))
    print('Month-one default loss at scale 1:', math.fsum(month1_loss.values()),
          'of which CM1/CM2:', month1_loss['CM1'] + month1_loss['CM2'])
    assert sum(eligible.values()) == int(baseline[0, 0]['eligible_holding_count'])
    result_dir = args.native / "examples/starter/model/config/bermuda/closes/2025-12-31.tmp/results"
    exclusion = yaml.safe_load((result_dir / "ebs__bel_sba__block-bm_myga__excluded_assets.scalars.yaml").read_text())
    assert int(baseline[0, 0]['excluded_holding_count']) == exclusion['scalars'][0]['value'] == 0
    assert all(close(source['Held']['bm_myga'], unscaled) for source in sources.values())
    print('Held unscaled dirty position including cash (engine):', sources['native']['Held']['bm_myga'])
    results = []
    for variant, source in sources.items():
        solve = source['Solve']
        assert solve['Settled'] and solve['Tolerance'] == 1000
        assert solve['StartMarketValue'] == max(solve['PerScenario']) == source['Scalars'][0]['Value']
        assert solve['Scenarios'] == list(range(1, 10))
        csv_match, first_month_cost_match, max_cash_err = 0, 0, 0.0
        for i, (sc, required, proj) in enumerate(zip(solve['Scenarios'], solve['PerScenario'], solve['Results'])):
            name = source['ScenarioNames'][i]
            scale = required / unscaled
            for engine_field, ref_field in [('OpeningMarketValue', 'eligible_clean_market_value'),
                                            ('OpeningAccruedInterest', 'eligible_opening_accrued'),
                                            ('OpeningCash', 'opening_cash')]:
                assert close(proj[engine_field] / scale, float(baseline[0, 0][ref_field]))
            last = max(m for m in range(1, 541) if proj['LiabilityCashFlow'][m-1] != 0)
            least, min_m = min((proj['Cash'][t] + (proj['MarketValue'][t] + proj['AccruedInterest'][t]
                                                  if proj['Cash'][t] >= -.01 else 0), t+1) for t in range(last))
            assert min(proj['Cash'][:last]) >= -.01
            terminal = proj['Cash'][last - 1] + proj['MarketValue'][last - 1] + proj['AccruedInterest'][last - 1]
            assert abs(terminal) <= solve['Tolerance']  # this starter case exhausts its assets
            cash = proj['OpeningCash']
            trades = defaultdict(list)
            for trade in proj['Trades']:
                trades[trade['Month']].append(trade['Proceeds'])
            q = 0 if variant == 'zero' else scale * math.fsum(month1_loss.values())
            assert close(q, proj['DefaultLosses'][0])
            first_month_cost_match += 1
            for m in range(1, 541):
                t = m-1
                assert -proj['LiabilityCashFlow'][t] == full_liability[sc, m] == float(baseline[sc, m]['liability_net_outflow'])
                csv_match += 1
                # Opening cash earns stated 2%; policy flows paid at month end.
                interest = max(cash, 0) * ((1 + .02)**(1 / 12) - 1)
                assert close(interest, proj['CashInterest'][t])
                # Native fallback is 2% cash plus 2 percentage points,
                # but a residual after the last liability month is not debt.
                borrowing = max(-cash, 0) * ((1 + .04)**(1 / 12) - 1) if m <= last else 0
                assert close(borrowing, proj['BorrowingCost'][t])
                if m > last:
                    assert proj['BorrowingCost'][t] == 0
                penalty = proj['PrepaymentPenalties'][t] if proj['PrepaymentPenalties'] else 0
                cash = math.fsum([cash, interest, proj['Coupons'][t], proj['Principal'][t], penalty, -borrowing,
                                  -proj['InvestmentExpenses'][t], -full_liability[sc,m], *trades[m]])
                max_cash_err = max(max_cash_err, abs(cash - proj['Cash'][t]))
            assert max_cash_err < 1e-5
            native = sources['native']['Solve']['PerScenario'][i]
            results.append(dict(variant=variant, scenario=sc, bma_letter='abcdefghi'[i],
                                name=name, required_starting_assets=required, delta_vs_native=required-native,
                                change_vs_native_pct=100*(required-native)/native, scale=scale,
                                tolerance=solve['Tolerance'], first_nonzero_credit_loss=proj['DefaultLosses'][0],
                                last_liability_month=last, least_value=least, least_month=min_m,
                                tail_borrowing_months=0, tail_borrowing_cost=0,
                                first_tail_borrowing_cost=0, max_tail_borrowing_cost=0,
                                binding=int(i == solve['Binding']['Scenario']), vetting_note=NOTICE))
        binding = solve['Results'][solve['Binding']['Scenario']]
        dirty = [sum(month) for month in zip(binding['Cash'], binding['MarketValue'], binding['AccruedInterest'])]
        n = max(m for m, x in enumerate(binding['LiabilityCashFlow'], 1) if x)
        future, replay = math.inf, []
        for v in reversed(dirty[:n]):
            future = min(future, v)
            replay.append(v - max(future, 0))
        values = [solve['StartMarketValue'], *reversed(replay)]
        assert len(values) == len(source['MonthlyPath'])
        assert all(close(x, y) for x, y in zip(values, source['MonthlyPath']))
        print(variant, 'binding reported monthly path cells matched:', len(values))
        print(variant, 'liability rows matched:', csv_match, 'month-one default cases matched:', first_month_cost_match,
              'monthly cash roll rows matched:', csv_match, 'max cash replay residual:', max_cash_err)
    write_csv(args.out / 'engine_scenarios.csv', results)
    write_csv(args.out / 'curve_checks.csv', [dict(scenario=s, terms_supplied_match=541*len(GRID),
                                                  off_grid_1m_match=v[0], off_grid_1m_differ=v[1],
                                                  off_grid_1m_max_abs_bp=v[2], vetting_note=NOTICE)
                                              for s, v in sorted(by_scenario.items())])
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
