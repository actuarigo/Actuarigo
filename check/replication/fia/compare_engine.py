"""Run two exact-input CLI cases and compare them with the independent FIA CSVs."""
import argparse
import csv
from collections import defaultdict
from pathlib import Path
import subprocess
import yaml
from project_fia import load
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--engine', required=True, help='absolute path to built actuarigo CLI')
parser.add_argument('--scratch', required=True, type=Path, help='directory for one-record input and output')
parser.add_argument('--original', type=Path, help='optional directory with archived first CSVs')
args = parser.parse_args()
BASE = args.scratch.resolve()
FINAL = Path(__file__).resolve().parent
REPO = FINAL.parents[2]
IDS = ['X0000202', 'X0000150']
cfg = REPO / 'examples/starter/model/config'
for id in IDS:
    root = BASE / id
    root.mkdir(parents=True, exist_ok=True)
    settings = load(cfg / 'projections/all_blocks.projection.yaml')  # the dates are the projection's own (#517)
    for key in tuple(settings):
        if key in ('structure', 'valuations') or key.startswith('asset'):
            settings.pop(key)
    line = next((line for line in settings['lines_of_business'] if line['name'] == 'bm_fia'))
    settings['lines_of_business'] = [line]
    for key in ['assumptions', 'inforce_layout']:
        line[key] = str(cfg / line[key])
    settings['scenarios']['interest'] = str(cfg / settings['scenarios']['interest'])
    with (cfg / line['inforce']).open(newline='') as f:
        reader = csv.reader(f)
        header = next(reader)
        matching = [r for r in reader if r[header.index('id')] == id]
    assert len(matching) == 1
    one = root / line['inforce']
    one.parent.mkdir(parents=True, exist_ok=True)
    with one.open('w', newline='') as f:
        csv.writer(f).writerows([header, *matching])
    (root / 'projection.yaml').write_text(yaml.safe_dump(settings, sort_keys=False))
    subprocess.run([args.engine, '-projection', str(root / 'projection.yaml'), '-out', str(root / 'out'), '-detail', id, '-nonforfeiture', 'none', '-financials', 'none'], check=True)
EXACT = 'inforce_bom deaths lapses annuitizations maturity_count premiums death_benefits surrender_charges maturities annuitization_av partial_withdrawals policy_fees rider_fees premium_bonuses premium_tax acquisition_expenses maintenance_expenses premium_expenses expenses commissions option_budget hedge_cost hedge_payoff net_cash_flow pv_net_cash_flow account_value_bom account_value_eom cash_value_per_policy_at_timing cash_value_per_policy_eom index_credit_INDEX av_INDEX av_FIXED'.split()
EXTRAS = 'interest_credited av_released_deaths av_released_surrenders av_released_maturities'.split()
aliases = {'cash_value_eom': 'cash_value_inforce_eom', 'premium_loads': 'front_end_loads', 'inforce_eom': '@next_inforce', 'pv_option_budget': '@pv_option_budget', 'pv_hedge_cost': '@pv_hedge_cost', 'pv_hedge_payoff': '@pv_hedge_payoff', 'fixed_interest_FIXED': '@fixed_interest', 'surrenders': '@full_surrenders', 'cash_value_bom': '@cash_value_bom', 'cash_value_per_policy_bom': '@cash_value_per_policy_bom', 'account_value_per_policy_eom': '@account_value_per_policy_eom', 'account_value_at_timing': '@account_value_at_timing', 'death_benefit_per_policy': 'death_benefit_per_policy'}
DIAGS = {'qx_table': 'qx_table', 'improvement_factor': 'improvement_factor', 'qx_annual': 'qx_annual', 'qx_monthly': 'qx_monthly', 'wx_annual': 'wx_annual', 'wx_monthly': 'wx_monthly', 'credited_rate_INDEX': 'credited_rate_INDEX', 'declared_rate_FIXED': 'credited_rate_FIXED'}
ZEROS = 'expiries commissions_upfront commissions_trail shock_lapses annuity_payments certain_inforce_bom both_alive_bom primary_only_bom secondary_only_bom refund_inforce_bom primary_deaths secondary_deaths secondary_qx_annual secondary_qx_monthly survivor_payments refund_payments refund_lump_sums deferral_death_benefits payment_amount contracts_ended_on_death ci_claimants av_premiums av_deficit_repaid me_fees asset_fees living_benefit_fees arrears_fees av_released_lapses av_transfers mva coi_charges per_1000_charges mcv_top_up term_return_INDEX index_credit_FIXED option_budget_FIXED term_return_FIXED'.split()

def read(p):
    with p.open() as f:
        return list(csv.DictReader(f))

def f(r, k):
    return float(r[k])

def deltas(label, a, b, pairs, live=False):
    total = defaultdict(list)
    maxima = {}
    for k, v in pairs.items():
        ds = []
        for r, e in zip(a, b):
            if not live or f(e, 'inforce_bom') > 0:
                ds.append((int(r['month']), f(r, k), f(e, v), f(e, v) - f(r, k)))
        maxima[k] = max((abs(q[-1]) for q in ds))
        total[k] = [q for q in ds if abs(q[-1]) > 0.01]
    print(label, len(pairs), 'columns;', sum(map(len, total.values())), 'failing cells in', sum((bool(x) for x in total.values())), 'columns; max passing column error', max((x for k, x in maxima.items() if not total[k]), default=0))
    for k, bad in total.items():
        if bad:
            m, r, e, d = bad[0]
            print(f"{k:31} {len(bad):3} first {m:3} rep {r:15.8f} eng {e:15.8f} eng-rep {d:15.8f} pct {(100 * d / abs(r) if r else 'N/A')}")
    return total
failed = False
for id in IDS:
    a = read(args.original / f'{id}.csv') if args.original else None
    z = read(FINAL / f'{id}.csv')
    b = read(BASE / id / 'out' / 'bm_fia' / f'{id}_cashflows.csv')
    g = [e for e in read(BASE / id / 'out' / 'bm_fia' / 'aggregate_cashflows.csv') if e['group'] == 'ALL']
    s = read(BASE / id / 'out' / 'bm_fia' / 'policy_summary.csv')[0]
    assert len(b) == len(z) == len(g) == 720
    assert a is None or len(a) == 720
    for i, e in enumerate(b):
        prev = b[i - 1] if i else None
        r = z[i]
        n = float(e['inforce_bom'])
        nxt = float(b[i + 1]['inforce_bom']) if i + 1 < len(b) else 0
        assert e['month'] == r['month'] and e['period_start'][:7] == r['calendar_month']
        e.update({'@next_inforce': nxt, '@fixed_interest': f(e, 'interest_credited') - f(e, 'index_credit_INDEX'), '@full_surrenders': f(e, 'surrenders') - f(e, 'maturities') - f(e, 'partial_withdrawals'), '@cash_value_bom': f(prev, 'cash_value_inforce_eom') if i else f(s, 'opening_cash_value_total'), '@cash_value_per_policy_bom': (f(prev, 'cash_value_inforce_eom') if i else f(s, 'opening_cash_value_total')) / n if n else 0, '@account_value_per_policy_eom': f(e, 'account_value_eom') / nxt if nxt else 0, '@account_value_at_timing': f(e, 'death_benefit_per_policy') * n})
        for k in ('option_budget', 'hedge_cost', 'hedge_payoff'):
            e['@pv_' + k] = f(e, k) * f(e, 'discount_factor_mid')
    print('\n', id)
    pairs = {**{k: k for k in EXACT}, **aliases}
    if a:
        deltas('first (surrenders as full-surrender alias)', a, b, pairs)
    pairs.pop('cash_value_per_policy_eom')
    final = deltas('final', z, b, {**pairs, **{k: k for k in EXTRAS}, 'cash_value_per_policy_eom_detail': 'cash_value_per_policy_eom', 'surrenders_including_maturity': 'surrenders'})
    if a:
        deltas('active diagnostics first', a, b, DIAGS, True)
    failed |= any(final.values())
    failed |= any(deltas('active diagnostics final', z, b, DIAGS, True).values())
    failed |= any(deltas('common detail/aggregate fields', b, g, {k: k for k in sorted(set(b[0]) & set(g[0])) if k != 'period_start'}).values())
    structural_zero = all((f(e, k) == 0 for e in b for k in ZEROS))
    print('structural zero check', len(ZEROS), structural_zero)
    failed |= not structural_zero
    for k in ('pv_net_cash_flow', 'hedge_cost', 'hedge_payoff', 'pv_hedge_cost', 'pv_hedge_payoff', 'maturities'):
        print(k, *(round(sum((f(e, k) for e in d)), 6) for d in ([a, z] if a else [z])), round(sum((f(e, k if k in b[0] else '@' + k) for e in b)), 6))
    print('opening cash value', s['opening_cash_value_total'])
    m = next((i for i, e in enumerate(b) if f(e, 'maturity_count') > 0))
    print('maturity', m + 1, b[m]['maturity_count'], b[m]['surrenders'], b[m]['@full_surrenders'], b[m]['cash_value_per_policy_eom'])
    print('opening hedge', next(((e['month'], e['hedge_payoff']) for e in b if f(e, 'hedge_payoff') > 0)))
    print('last hedge (month, payoff)', next(((e['month'], e['hedge_payoff']) for e in reversed(b) if f(e, 'hedge_payoff') > 0)))
if failed:
    raise SystemExit(1)
