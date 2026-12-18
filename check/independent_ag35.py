"""Independent analytic AG35 CARVM-UMV / AG33 oracle for annual capped ratchets.

No engine imports. Standard-library Black-Scholes call spreads price the indexed
excess; each benefit is accumulated at its own valuation rate, then integrated
with mortality. The checked-in JSON is consumed by the Go reserve tests.
Run: python3 check/independent_ag35.py [--write]
UC3 §3.1 (its last gate): an indexed annuity with several strategies and a GLWB rider withdrawing,
its income stream recomputed from the raw inputs on testdata/us_stat/combinations/.
UF2b values five added designs on independently generated CLI fixtures.
"""
import json
import math
from pathlib import Path
import sys
from _lib.ag35 import single_term, one_reset_horizon, valuation_annuity
from _lib.tables import decrement_dicts


def call(spot, strike, years, rf, vol):
    discount = (1 + rf) ** -years
    forward = spot / discount
    if not vol:
        return discount * max(forward - strike, 0)
    sd = vol * math.sqrt(years)
    d1 = (math.log(forward / strike) + sd * sd / 2) / sd
    phi = lambda x: math.erfc(-x / math.sqrt(2)) / 2
    return discount * (forward * phi(d1) - strike * phi(d1 - sd))


def reserve(k, progress, rf, vol, ic, ia):
    charge = [.1, .07, .04]
    av, survival, deaths = 100., 1., 0.
    best = 100 * (1-charge[k//12])
    for j in range(1, 4):
        month = (k//12+j)*12
        t = (month-k)/12
        years = (12-k%12)/12 if j == 1 else 1
        spot = 1+progress if j == 1 else 1
        credit = (call(spot, 1, years, rf, vol)-call(spot, 1.08, years, rf, vol)) * (1+rf)**years
        av *= 1+credit
        option = (av-100)/(1+rf)**t
        q = .02
        if j == 1:
            q = 1-(1-q)**years
        death = 100/(1+ia)**t + option
        deaths += survival*q*death
        survival *= 1-q
        sc = charge[month//12] if month//12 < len(charge) else 0
        surrender = (100/(1+ic)**t+option)*(1-sc)
        best = max(best, deaths+survival*surrender)
    return best


cases = []
for k, progress, rf, vol, ic, ia in [
    (0, 0, .04, .2, .03, .05),
    (6, .08, .04, .2, .03, .05),
    (6, -.15, .04, .2, .03, .05),
    (0, 0, .04, 0, .04, .04),
    (12, 0, .02, .35, .045, .05),
]:
    cases.append(dict(k=k, progress=progress, rf=rf, vol=vol, ic=ic, ia=ia,
                      reserve=reserve(k, progress, rf, vol, ic, ia)))
path = Path(__file__).resolve().parents[1]/'testdata/us_stat/ag35_oracle.json'
if '--write' in sys.argv:
    path.write_text(json.dumps(cases, indent=2)+'\n')
else:
    expected = json.loads(path.read_text())
    assert len(cases) == len(expected), 'AG35 oracle case count differs'
    for actual, frozen in zip(cases, expected):
        assert all(actual[k] == frozen[k] for k in actual if k != 'reserve')
        assert math.isclose(actual['reserve'], frozen['reserve'], rel_tol=1e-12), (actual, frozen)
    print(f'AG35 independent oracle: {len(cases)} cases passed')

# Closed-form cases exercise minima, fees, annuitization and the AG33 floor.
base = dict(av=100000., mcv=98000., fee=60.01, k=0, progress=0.,
            rf=.04, vol=.2, cap=.08, minimum_rate=.06, qx=.02,
            charge_now=.1, charge_end=0., ic=.04, ia=.05)
benefit_cases = []
for name, changes in [
    ('minimum_and_fee', {}),
    ('stub_current_index', dict(k=5, progress=.03)),
    ('zero_volatility', dict(vol=0.)),
    ('depleted_account', dict(fee=200000.)),
    ('annuitization', dict(purchase_rate=.10)),
    ('purchase_floor', dict(mcv=70000., minimum_rate=.01, charge_now=.3,
                           rf=0., vol=.01, ic=.20, ia=.20, purchase_rate=0.,
                           current_rates_if_better=True)),
]:
    c = dict(base, **changes)
    benefit_cases.append(dict(name=name, inputs=c,
                              **single_term(c, {65:.02,66:.05,67:.1,68:1.})))
# A withdrawal blend at year two, derived directly from its two cash flows.
c = dict(base, mcv=0., fee=0., qx=0., minimum_rate=0., charge_now=.2,
         charge_end=.15, horizon=2, withdrawal_share=.1)
growth = 1+(call(1,1,1,c['rf'],c['vol'])-call(1,1.08,1,c['rf'],c['vol']))*(1+c['rf'])
v1 = c['av']*growth/(1+c['rf'])
v2 = c['av']*growth**2/(1+c['rf'])**2
benefit_cases.append(dict(name='withdrawal_blend',inputs=c,
                          reserve=.1*v1+.9*v2,binding='withdrawal'))
# Fees remain per contract: the withdrawal account is not a fixed multiple
# of the plain account after the next fee has been deducted.
c = dict(base,mcv=0.,fee=60.01,qx=0.,minimum_rate=0.,charge_now=.2,
         charge_end=.15,horizon=2,withdrawal_share=.1)
f = c['fee']/12
mean1 = (c['av']-11*f)*growth-f
mean2w = (.9*mean1-11*f)*growth-f
benefit_cases.append(dict(name='withdrawal_blend_with_fee',inputs=c,
                          reserve=.1*mean1/(1+c['rf'])+mean2w/(1+c['rf'])**2,
                          binding='withdrawal'))
# A zero-volatility annual election takes one tenth of the account.
# The contractual guarantee is reduced in that same proportion.
c = dict(base, av=100., mcv=90., fee=0., rf=.08, vol=0., ic=0., qx=0.,
         minimum_rate=.06, charge_now=.3, charge_end=.3, charge_year_two=.3,
         horizon=2, withdrawal_share=.1)
benefit_cases.append(dict(name='withdrawal_with_minimum', inputs=c, binding='withdrawal',
                          reserve=10+(.1*8)/1.08+.9*90*1.06**2))
# Both index resets have deterministic credit. The monthly rider fee
# reduces both the guaranteed fund and the compounded indexed payoff.
c = dict(base, av=100., mcv=0., fee=0., rf=.08, vol=0., ic=0., qx=0.,
         minimum_rate=0., charge_now=.2, charge_end=.2, horizon=2, indexed_fee=.024)
after_fees = 100*(1-.024/12)**24
excess = after_fees*(1.08**2-1)
benefit_cases.append(dict(name='account_value_fee_on_index_distribution', inputs=c,
                          binding='surrender', reserve=after_fees+excess/1.08**2))
# The ordinary option pricer's one-term values reduce to these deterministic
# arithmetic levels and capped monthly returns at zero volatility.
c = dict(base, av=100., mcv=0., fee=0., rf=.12, vol=0., ic=0., qx=0.,
         minimum_rate=0., charge_now=.3, charge_end=.3, horizon=2, cap=.2)
mv = c['rf']
for label, key, flag, credit in [
    ('average', 'measure', 'monthly_average', sum((1+mv)**(j/12) for j in range(1,13))/12-1),
    ('sum', 'monthly_cap', .02, 12*min(.02, (1+mv)**(1/12)-1)),
]:
    benefit_cases.append(dict(name='monthly_'+label, inputs=dict(c, **{key:flag}),
                              binding='surrender', reserve=100+100*((1+credit)**2-1)/(1+mv)**2))
# Half the fund from each deposit year, discounted on each year's own
# annuity-formula rate. The accumulated option discount cancels within
# each deposit part of the stream.
c = dict(base, av=100., mcv=0., fee=0., rf=.08, vol=0., ic=.0475, qx=0.,
         minimum_rate=0., charge_now=.1, charge_end=0., two_deposit_years=True)
dollars = [50/(1+r) + 50*.08/1.08 for r in (.0475, .0375)]
benefit_cases.append(dict(name='index_two_deposit_years', inputs=c,
                          binding='surrender', reserve=sum(dollars)))
# The no-adjustment reading uses the same surrender formula even when the
# contract has an adjustment.
c = dict(base, av=100., mcv=0., fee=0., rf=.08, vol=0., ic=.04, qx=0.,
         minimum_rate=0., charge_now=.1, charge_end=0., adjustment=True)
benefit_cases.append(dict(name='market_value_adjustment_none', inputs=c, binding='surrender',
                          reserve=100/1.04+8/1.08))
c = dict(base,k=5,progress=.03,minimum_rate=.02,qx=0.,ic=.015,ia=.025,
         charge_now=.1,charge_end=0.,term_months=24,horizon=3)
benefit_cases.append(dict(name='multi_year_reset_and_later_fees',inputs=c,
                          **one_reset_horizon(c)))
benefit_path = path.with_name('ag35_benefit_oracle.json')
if '--write' in sys.argv:
    benefit_path.write_text(json.dumps(benefit_cases, indent=2)+'\n')
else:
    frozen = json.loads(benefit_path.read_text())
    for actual, old in zip(benefit_cases, frozen):
        assert actual['inputs'] == old['inputs'] and actual['binding'] == old['binding']
        assert math.isclose(actual['reserve'],old['reserve'],rel_tol=1e-12), (actual,old)
    assert len(frozen)==len(benefit_cases)
    print(f'AG35 independent closed-form benefit oracle: {len(benefit_cases)} cases passed')

from _lib.ag35_convolution import ratchet_distributions, account_call, reserve as convolution_reserve
convolution_cases = []
for vol, cap in [(.2, .08), (.7, .20)]:
    for bins in [4096, 8192]:
        ds = ratchet_distributions(cap, .04, vol, 30, bins=bins)
        values = [dict(year=j, strike=k, call=account_call(ds[j-1], 100000, k))
                  for j in [2, 3, 10, 30]
                  for k in [100000, 105000, 125000, 175000]]
        if bins == 4096:
            coarse = values
        else:
            for a, b in zip(coarse, values):
                assert abs(a['call']-b['call']) < .002, (a, b)
            convolution_cases.append(dict(vol=vol, cap=cap, rf=.04, av=100000, values=values))

convolution_path = path.with_name('ag35_convolution_oracle.json')
if '--write' in sys.argv:
    convolution_path.write_text(json.dumps(convolution_cases,indent=2)+'\n')
else:
    frozen = json.loads(convolution_path.read_text())
    for actual, old in zip(convolution_cases, frozen):
        assert all(actual[k] == old[k] for k in ('vol', 'cap', 'rf', 'av'))
        assert len(actual['values']) == len(old['values'])
        for a, b in zip(actual['values'], old['values']):
            assert a['year']==b['year'] and a['strike']==b['strike']
            assert math.isclose(a['call'],b['call'],rel_tol=1e-10,abs_tol=1e-7),(a,b)
    assert len(frozen)==len(convolution_cases)
    print('AG35 independent multi-reset convolution: 32 nonlinear calls, 2/3/10/30 resets; 4096/8192-bin refinement passed')

def fixed_plus_reserve(c, distributions, mortality, fixed_share, fixed_rate, current_election=True):
    """UC2c case 1: a fixed account beside one capped strategy. The fixed
    account is known: it grows at its guaranteed rate, so each benefit is the
    fixed account plus the capped account's full distribution, and the
    capped account's call clears each strike less the fixed account."""
    from _lib.ag35 import annuity
    k, mcv = c['k'], c['mcv']
    fixed, av = c['av']*fixed_share, c['av']*(1-fixed_share)
    total = fixed+av
    best = max(total*(1-c['charge_now']), mcv)
    if current_election:
        best = max(best, valuation_annuity(c, mortality))
    if c.get('current_rates_if_better'):
        best = max(best, .93*total)
    alive, deaths = 1., 0.
    for j, distribution in enumerate(distributions, 1):
        t = j-k % 12/12
        age = c.get('issue_age', 65)+k//12+j
        minimum = mcv*(1+c['minimum_rate'])**t
        f = fixed*(1+fixed_rate)**t
        floor = f+av
        db_floor = max(floor, minimum)
        db_excess = account_call(distribution, av, max(floor, minimum)-f)
        dt = 1-k % 12/12 if j == 1 else 1.
        q = mortality.get(age-1, 1.)
        die = 1-(1-q)**dt
        deaths += alive*die*(db_floor/(1+c['ia'])**t+db_excess/(1+c['rf'])**t)
        alive *= 1-die
        factor = 1-c['charges'][j-1]
        cv_floor = max(factor*floor, minimum)
        cv_excess = factor*account_call(distribution, av, max(floor, minimum/factor)-f) if factor else 0.
        best = max(best, deaths+alive*(cv_floor/(1+c['ic'])**t+cv_excess/(1+c['rf'])**t))
        if c.get('purchase_rate') is not None and alive > 0 and age <= max(mortality):
            ratio = annuity(mortality, age, c['ia'])/annuity(mortality, age, c['purchase_rate'])
            ann = ratio*(floor/(1+c['ia'])**t+account_call(distribution, av, av)/(1+c['rf'])**t)
            best = max(best, deaths+alive*ann)
    return best


def uf2b_output_gate(root, model, engine_cmd, csv, subprocess, tempfile, yaml):
    """Write a scratch projection and compare each new design's opening reserve."""
    names = (
        'withdrawal_with_minimum', 'account_value_fee_on_index_distribution',
        'monthly_average', 'monthly_sum', 'index_two_deposit_years',
        'market_value_adjustment_none',
    )
    cases_by_name = {c['name']: c for c in benefit_cases}
    records = {name: cases_by_name[name] for name in names}
    records['market_value_adjustment_control'] = dict(records['market_value_adjustment_none'])
    # The streams take the adjustment as zero (none); the reserve is at least
    # the cash value payable at the valuation point with its own adjustment
    # (the deferred annuity's floor). At the valuation date, 12 months after
    # issue with 48 left of the 60-month period: the adjustment
    # (1.09 / 1.035)^4 - 1 = 23%, capped at 5%. With the 10% charge the cash
    # value is 95 and the streams' 103.56 holds; with no charge it is 105
    # and binds.
    records['market_value_adjustment_binds'] = dict(records['market_value_adjustment_none'],
        inputs=dict(records['market_value_adjustment_none']['inputs'], charge_now=0.))
    for name in ('market_value_adjustment_none', 'market_value_adjustment_binds'):
        c = records[name]['inputs']
        payable = c['av']*(1+min((1.09/1.035)**4-1, .05)-c['charge_now'])
        records[name] = dict(records[name], reserve=max(records[name]['reserve'], payable))
    with tempfile.TemporaryDirectory(prefix='ag35-uf2b-') as scratch:
        folder = Path(scratch)
        mortality = folder/'mortality.csv'
        mortality.write_text('sex,attained_age,rate\n' + ''.join(
            f'{sex},{age},{int(age == 110)}\n' for sex in ("male", "female") for age in range(111)))
        rate_table = folder/'surrender_rates.csv'
        rate_table.write_text('issue_year,duration_band,rate\n' + ''.join(
            f'{year},{duration},{rate}\n'
            for year, rate in [(2025, .0475), (2026, .0375)]
            for duration in ['le10', '10to20', 'gt20']))
        lines = []
        for name, case in records.items():
            c = case['inputs']
            band = dict(name='AG35', issued_from='2000-01-01', issued_to='2099-12-31',
                        mortality=str(mortality), surrender_rate={'fixed': c['ic']},
                        plan_a_rate={'fixed': .20}, annuity_rate_basis='issue_year',
                        ag35_method='carvm_umv', ag35_pricing={'risk_free': c['rf'], 'volatility': c['vol']},
                        options={'stream_horizon_years': c.get('horizon', 1)})
            basis = folder/f'{name}_basis.yaml'
            statutory = {
                'label': {'valuation_basis': 'US statutory CARVM-UMV', 'regulatory_regime': 'US statutory, not vetted'},
                'products': {'fia': {'bands': [band]}},
            }
            if c.get('two_deposit_years'):
                band['annuity_rate_basis'] = 'change_in_fund'
                band['surrender_rate'] = {'table': 'surrender'}
                statutory['rate_tables'] = {'surrender': str(rate_table)}
            basis.write_text(yaml.safe_dump(statutory))
            index = {'fixed_growth': 0.}
            if 'measure' in c:
                index['measure'] = c['measure']
            strategy = dict(name='INDEX', method='cap', term_months=12, index=index,
                            cap_by_policy_year=[c['cap']], option_budget_pct_by_policy_year=[.03])
            if 'monthly_cap' in c:
                strategy['method'] = 'monthly_sum'
                del strategy['cap_by_policy_year']
                strategy['monthly_cap_by_policy_year'] = [c['monthly_cap']]
            charges = [0., c['charge_now'], c['charge_end'], c.get('charge_year_two', 0.)]
            contract = dict(
                policy_fee=c['fee'], free_withdrawal=c.get('withdrawal_share', 0.),
                free_withdrawal_on_full_surrender=False,
                surrender_charge_by_policy_year=charges,
                annuitization_purchase={'mortality': str(mortality), 'rate': 0.},
            )
            if c['mcv']:
                contract['minimum_cash_value'] = {'premium_pct': .875, 'rate': c['minimum_rate']}
            if name in ('market_value_adjustment_none', 'market_value_adjustment_binds'):
                contract['market_value_adjustment'] = dict(
                    period_months=60, reference_rate=.09, market_rate={'rate': .035}, cap=.05)
            fia = dict(premium_type='single', strategies=[strategy], contract=contract)
            if c.get('indexed_fee'):
                fia['rider_fee_pct_of_av'] = c['indexed_fee']
            assumptions = folder/f'{name}.yaml'
            assumptions.write_text(yaml.safe_dump({
                'extends': str(Path(model)/'us_stat/d1_fda.yaml'),
                'basis_name': name, 'account_value': None, 'fixed_indexed_annuity': fia,
            }))
            inforce = folder/f'{name}.csv'
            row = dict(id='UF2B', plan_code='INDEX', sex='M', issue_age=65, issue_date='2025-02-01',
                       policy_count=1, premium_mode='single', pay_years=1, modal_premium=c['av'],
                       account_value=c['av'], minimum_cash_value=c['mcv'] or '',
                       strategies='INDEX', strategy_values=c['av'], term_months_elapsed=0,
                       cohort='uf2b', strategy_current_rates='', strategy_term_returns_to_date='')
            with inforce.open('w', newline='') as file:
                writer = csv.DictWriter(file, fieldnames=list(row))
                writer.writeheader()
                writer.writerow(row)
            line = dict(name=name, product='fia', inforce=str(inforce), assumptions=str(assumptions),
                        inforce_layout=str(Path(model)/'inforce/actuarigo_fia.yaml'), reserve_method='us_stat', statutory_basis=str(basis))
            if c.get('two_deposit_years'):
                deposits = folder/'deposits.csv'
                deposits.write_text('id,deposit_year,fund_share\nUF2B,2025,0.5\nUF2B,2026,0.5\n')
                line['fund_by_deposit_year'] = str(deposits)
            lines.append(line)
        projection = folder/'projection.yaml'
        projection.write_text(yaml.safe_dump(dict(
            valuation_date='2026-01-31', horizon_years=2, time_step='monthly',
            cash_flow_timing=.5, lines_of_business=lines)))
        output = folder/'output'
        command = engine_cmd(model, ['go', 'run', './cmd/actuarigo', '-projection', str(projection),
                                     '-out', str(output), '-seriatim', '-nonforfeiture', 'none',
                                     '-financials', 'none'])
        run = subprocess.run(command, cwd=root, capture_output=True, text=True)
        assert run.returncode == 0, run.stderr[-4000:]
        opening = {}
        for name, record in records.items():
            with (output/name/'policy_summary.csv').open() as data:
                summary, = csv.DictReader(data)
            actual, expected = float(summary['opening_reserve']), record['reserve']
            assert math.isclose(actual, expected, abs_tol=1e-6), (name, actual, expected)
            opening[name] = actual
            print(f'AG35 UF2b reserve {name}: {actual:.8f}, want {expected:.8f}')
        assert opening['market_value_adjustment_none'] == opening['market_value_adjustment_control'], opening
        assert opening['market_value_adjustment_binds'] > opening['market_value_adjustment_control'], opening


# Run-output gate: the three-reset FIA fixture has a crossing minimum.
# Independent full-distribution convolution prices its nonlinear benefits.
# UC2c: AG35_FIXED_CAP holds a fixed account beside the capped strategy
# (valued exactly, fixed_plus_reserve); AG35_TWO_INDEX two capped strategies
# on two indices (each valued on its own with its share of the account,
# minimum and cash values, and the two added).
if '--write' not in sys.argv:
    import csv
    import os
    import subprocess
    import tempfile
    import yaml
    from _lib.model import paths as model_paths, engine as engine_cmd
    root, model = model_paths()
    fixture = Path(model)/'us_stat/ag35_fia.yaml'
    if fixture.exists():
        uf2b_output_gate(root, model, engine_cmd, csv, subprocess, tempfile, yaml)
        terms = yaml.safe_load(fixture.read_text())['fixed_indexed_annuity']
        contract = terms['contract']
        strategy = terms['strategies'][0]
        by_name = {s['name']: s for s in terms['strategies']}
        basis = yaml.safe_load((fixture.parent/'fixture_basis.yaml').read_text())['products']['fia']['bands'][0]
        assert basis['ag35_method']=='carvm_umv' and basis['options']['stream_horizon_years']>=3
        purchase = contract['annuitization_purchase']
        table = (fixture.parent/purchase['mortality']).resolve()
        mortality = {int(r['age']):float(r['male']) for r in decrement_dicts(table, sex_columns=True)}
        with tempfile.TemporaryDirectory(prefix='ag35-output-gate-') as output:
            command = engine_cmd(model, ['go','run','./cmd/actuarigo',
                '-projection',str(fixture.parent/'projection_us_stat.yaml'),
                '-lines','us_fia','-out',output,'-detail','all',
                '-nonforfeiture','none','-financials','none'])
            run = subprocess.run(command,cwd=root,capture_output=True,text=True)
            assert run.returncode==0, run.stderr[-4000:]
            checked, worst, anchors_checked, monthly_gap = 0, 0., 0, 0.
            distributions = {}
            records = 0
            for rec in csv.DictReader(open(Path(output)/'us_fia/policy_summary.csv')):
                records += 1
                rows = list(csv.DictReader(open(Path(output)/'us_fia'/f"{rec['id']}_cashflows.csv")))
                start = int(rec['duration_months_at_start'])
                samples = {}
                names = rec['strategies'].split('|')
                held = [by_name[n] for n in names]
                capped = [s for s in held if s['method'] == 'cap']
                fixed_rate = [float(s['floor']) for s in held if s['method'] == 'fixed']
                assert len(capped)+len(fixed_rate) == len(held), 'gate values capped and fixed strategies only'
                assert len(fixed_rate) <= 1 and (not fixed_rate or len(capped) == 1), 'gate: one fixed account beside one capped strategy'
                growths = {float(s['index']['fixed_growth']) for s in capped}
                state = {}
                def dist(c, cap, progress):
                    horizon = basis['options']['stream_horizon_years']
                    key = (c['k'] % 12, cap, progress)
                    if key not in distributions:
                        distributions[key] = ratchet_distributions(cap, c['rf'], c['vol'], horizon,
                            first_year=(12-c['k'] % 12)/12, spot=1+progress)
                    return distributions[key]
                def expected(c):
                    horizon = basis['options']['stream_horizon_years']
                    c['charges'] = [charge(c['k']//12+j) for j in range(1,horizon+1)]
                    shares = state['shares']
                    progress = lambda s: (1+float(s['index']['fixed_growth']))**((c['k'] % 12)/12)-1
                    if len(held) == 1:
                        return convolution_reserve(c, dist(c, c['cap'], c['progress']), mortality, current_election=False)
                    if fixed_rate:
                        s = capped[0]
                        share = sum(w for n, w in zip(names, shares) if by_name[n]['method'] == 'fixed')
                        return fixed_plus_reserve(dict(c, progress=progress(s)), dist(c, float(s['cap_by_policy_year'][0]), progress(s)),
                                                  mortality, share, fixed_rate[0], current_election=False)
                    assert len(growths) == len(capped), 'gate: each capped strategy on its own index'
                    total = 0.
                    for s, w in zip(held, shares):
                        part = dict(c, av=c['av']*w, mcv=c['mcv']*w, progress=progress(s))
                        total += convolution_reserve(part, dist(c, float(s['cap_by_policy_year'][0]), progress(s)), mortality, current_election=False)
                    return total
                for i,row in enumerate(rows[:-1]):
                    live = float(rows[i+1]['inforce_bom'])
                    if live<=0:
                        continue
                    k = start+i+1
                    charges = contract['surrender_charge_by_policy_year']
                    charge = lambda y: float(charges[y]) if y<len(charges) else 0.
                    c = dict(av=float(row['account_value_eom'])/live,
                             mcv=float(rec['minimum_cash_value'])*(1+float(contract['minimum_cash_value']['rate']))**((i+1)/12),
                             fee=float(contract['policy_fee']),k=k,
                             progress=(1+float(strategy['index']['fixed_growth']))**((k%12)/12)-1,
                             rf=float(basis['ag35_pricing']['risk_free']),vol=float(basis['ag35_pricing']['volatility']),
                             cap=float(strategy['cap_by_policy_year'][0]),
                             minimum_rate=float(contract['minimum_cash_value']['rate']),
                             qx=mortality.get(int(rec['issue_age'])+k//12,1),
                             issue_age=int(rec['issue_age']),charge_now=charge(k//12),charge_end=charge(k//12+1),
                             ic=float(basis['surrender_rate']['fixed']),ia=float(basis['plan_a_rate']['fixed']),
                             purchase_rate=float(purchase['rate']),current_rates_if_better=purchase.get('current_rates_if_better',False))
                    assert c['fee']==0, 'multi-reset convolution fixture requires no account fee'
                    values = [float(row['av_'+n]) for n in names]
                    state['shares'] = [v/sum(values) for v in values]
                    want = expected(c)
                    if not samples:
                        opening = dict(c, av=float(rec['account_value_per_policy']),
                                       mcv=float(rec['minimum_cash_value']), k=start,
                                       progress=(1+float(strategy['index']['fixed_growth']))**((start%12)/12)-1,
                                       charge_now=charge(start//12))
                        state['shares'] = [float(v) for v in rec['strategy_shares'].split('|')]
                        opening_stream = expected(opening)
                        opening_want = max(opening_stream,valuation_annuity(opening,mortality))
                        opening_got = float(rec['opening_reserve'])/float(rec['policy_count'])
                        assert math.isclose(opening_got,opening_want,rel_tol=5e-5), (opening_got,opening_want)
                    got = float(row['reserve_eom'])/live
                    floor = max(c['av']*(1-c['charge_now']),c['mcv'])
                    if c['current_rates_if_better']:
                        floor = max(floor,.93*c['av'])
                    floor = max(floor,valuation_annuity(c,mortality))
                    samples[i+1] = (want,got,floor,live)
                assert samples, 'fixture has no live endpoints'
                anchors = sorted({0,max(samples)} | {t for t in samples if (start+t)%12==0})
                reference = {0:opening_stream, **{t:v[0] for t,v in samples.items()}}
                anchors_checked += len(anchors)
                for left,right in zip(anchors,anchors[1:]):
                    for t in range(left+1,right+1):
                        exact,got,floor,live = samples[t]
                        w = (t-left)/(right-left)
                        want = max(reference[left]*(1-w)+reference[right]*w,floor)
                        rounded = 5e-11*(1+abs(got)+abs(want))/live
                        error = max(abs(got-want)-rounded,0)/max(abs(want),1)
                        assert error<5e-5,(rec['id'],start+t,got,want,error)
                        exact = max(exact,floor)
                        monthly_gap = max(monthly_gap,abs(want-exact)/max(abs(exact),1))
                        worst = max(worst,error)
                        checked += 1
            assert checked>0,'FIA output oracle checked no live months'
            print(f'AG35 us_stat output gate: {records} records; {anchors_checked} independent annual/stub anchors; {checked} interpolated monthly reserves checked, max relative difference {worst:.2e}; interpolation versus monthly revaluation max relative difference {monthly_gap:.2e}')

# UC3 §3.1 (not vetted): an indexed annuity holding several strategies with a GLWB rider whose
# lifetime withdrawals have started, on testdata/us_stat/combinations/ (projection_combinations.yaml,
# line us_fia_glwb_income): a fixed account beside a capped strategy (valued together) and two
# capped strategies on two indices (each on its own with its share, added). Its reserve at the
# valuation date is the income stream "keep taking the guaranteed amount every year for life"
# (AG 33 §4): the payments while the guaranteed fund lasts are withdrawals at the surrender rate, the
# rest a life annuity at the Plan A rate, the fund growing with the guaranteed (floor) fund (the
# fixed account at its guaranteed rate, a capped strategy at its 0% floor), deaths paying the
# greater of the fund left and the minimum value (accruing at its rate, each payment taking it down
# dollar for dollar, none once the fund is exhausted), the payments past the last grid point a life
# annuity-immediate. Recomputed here from the
# raw inputs and compared at 1e-9; every other stream is shown to be below it by a bound (each
# benefit at most the account at the cap's credit, or the minimum value, discounted at the lowest
# rate the method uses), so the income stream is the greatest.
if '--write' not in sys.argv:
    import csv
    import datetime as dt
    import subprocess
    import tempfile
    import yaml
    from _lib.model import paths as model_paths, engine as engine_cmd
    from _lib.paid import duration_months
    root, model = model_paths()
    proj = Path(model)/'us_stat/combinations/projection_combinations.yaml'
    if not proj.exists():
        print('FAIL UC3 §3.1: no combinations fixture (testdata/us_stat/combinations/projection_combinations.yaml)')
        sys.exit(1)

    def merged(path):
        doc = yaml.safe_load(path.read_text()) or {}
        if 'extends' not in doc:
            return doc
        base = merged((path.parent/doc.pop('extends')).resolve())

        def merge(a, b):
            out = dict(a)
            for key, v in b.items():
                out[key] = merge(out[key], v) if isinstance(v, dict) and isinstance(out.get(key), dict) else v
            return out
        return merge(base, doc)

    doc = yaml.safe_load(proj.read_text())
    line = next(x for x in doc['lines_of_business'] if x['name'] == 'us_fia_glwb_income')
    terms = merged(proj.parent/line['assumptions'])['fixed_indexed_annuity']
    glwb, contract = terms['contract']['glwb'], terms['contract']
    by_name = {s['name']: s for s in terms['strategies']}
    basis_path = (proj.parent/line['statutory_basis']).resolve()
    band = yaml.safe_load(basis_path.read_text())['products']['fia']['bands'][0]
    assert not band.get('options', {}).get('mortality_improvement'), 'UC3 §3.1 gate: a static valuation table'
    assert float(glwb.get('fee_pct', 0) or 0) == 0 and float(contract.get('policy_fee', 0) or 0) == 0, 'UC3 §3.1 gate: no fees'
    table = (basis_path.parent/band['mortality']).resolve()
    rows = decrement_dicts(table, sex_columns=True)
    qx, qf = ({int(r['age']): float(r[sex]) for r in rows} for sex in ('male', 'female'))
    ic, ia = float(band['surrender_rate']['fixed']), float(band['plan_a_rate']['fixed'])
    horizon = int(band['options']['stream_horizon_years'])
    valuation = dt.date.fromisoformat(str(doc['valuation_date']))
    with tempfile.TemporaryDirectory(prefix='ag35-glwb-gate-') as output:
        run = subprocess.run(engine_cmd(model, ['go', 'run', './cmd/actuarigo', '-projection', str(proj), '-lines', line['name'],
                                                '-out', output, '-seriatim', '-nonforfeiture', 'none', '-financials', 'none']),
                             cwd=root, capture_output=True, text=True)
        assert run.returncode == 0, run.stderr[-4000:]
        summary = {r['id']: r for r in csv.DictReader(open(Path(output)/line['name']/'policy_summary.csv'))}
    failed, checked = [], 0
    for rec in csv.DictReader(open(proj.parent/line['inforce'])):
        q = qx if rec['sex'].strip().upper().startswith('M') else qf
        issue = dt.date.fromisoformat(rec['issue_date'])
        k, age = duration_months(issue, valuation), int(rec['issue_age'])
        assert rec['glwb_withdrawals_started'].strip().upper() == 'Y', 'UC3 §3.1 gate: a contract withdrawing'
        amount, av0 = float(rec['glwb_guaranteed_amount']), float(rec['account_value'])
        names = rec['strategies'].split('|')
        values = [float(v) for v in rec['strategy_values'].split('|')]
        # The guaranteed fund at each anniversary: each fixed account at its guaranteed rate a year,
        # compounded monthly; each indexed strategy at its floor (0 with none stated) on its term.
        ends = [k] + [(k//12+j)*12 for j in range(1, horizon+1)]
        yrs = [(e-k)/12 for e in ends]

        def fund(t):
            total = 0.
            for n, v in zip(names, values):
                s = by_name[n]
                rate = float(s['floor']) if s['method'] == 'fixed' else 0.
                assert s['method'] != 'fixed' or float(s['declared_rate_by_policy_year'][0]) == rate, 'gate: a fixed account at its guarantee'
                assert s['method'] == 'fixed' or float(s.get('floor', 0) or 0) == 0, 'gate: a 0% floor'
                total += v*(1+rate)**t
            return total
        av = [fund(t) for t in yrs]
        alive, qs = [1.], [None]
        for j in range(1, horizon+1):
            x = q.get(age+ends[j]//12-1, 1.)
            if j == 1 and k % 12:
                x = 1-(1-x)**((12-k % 12)/12)
            qs.append(x)
            alive.append(alive[-1]*(1-x))

        def adue(a, i):
            tot, p, t = 0., 1., 0
            while p > 0 and a+t <= max(q):
                tot += p/(1+i)**t
                p *= 1-q.get(a+t, 1.)
                t += 1
            return tot
        pv, f, m = 0., 0., 0.
        mrate = float(contract['minimum_cash_value']['rate'])
        for j in range(1, horizon+1):
            f = av[1] if j == 1 else (f*av[j]/av[j-1] if av[j-1] > 0 else 0.)
            m = float(rec['minimum_cash_value'])*(1+mrate)**yrs[1] if j == 1 else m*(1+mrate)**(yrs[j]-yrs[j-1])
            f = max(f, 0.)
            pay = amount*(yrs[j]-yrs[j-1])
            wd = min(pay, f)
            life = pay-wd
            pv += alive[j-1]*qs[j]*max(f, m)/(1+ia)**yrs[j]
            f -= wd
            m = max(m-wd, 0.) if f > 0 else 0.
            if j == horizon:
                life += amount*(adue(age+ends[j]//12, ia)-1)
            pv += alive[j]*(wd/(1+ic)**yrs[j]+life/(1+ia)**yrs[j])
        # Every other stream: at most the account at the strategies' caps (fixed accounts at their
        # rate) or the minimum value, discounted at the lowest of the method's rates.
        low = min(ic, ia, float(band['ag35_pricing']['risk_free']))
        top = max(max(sum(v*(1+(float(by_name[n]['cap_by_policy_year'][0]) if by_name[n]['method'] == 'cap' else float(by_name[n]['floor'])))**t
                          for n, v in zip(names, values)),
                      float(rec['minimum_cash_value'])*(1+float(contract['minimum_cash_value']['rate']))**t)/(1+low)**t for t in yrs)
        got = float(summary[rec['id']]['opening_reserve'])/float(rec['policy_count'])
        d = abs(got-pv)/max(abs(pv), 1)
        ok = d <= 1e-9 and pv > top
        print(f"{'ok  ' if ok else 'FAIL'} UC3 §3.1 {rec['id']} ({'|'.join(names)}, a GLWB withdrawing): {got:.6f}, income stream {pv:.6f} "
              f"(relative {d:.1e}, tolerance 1e-09); every other stream at most {top:.2f}")
        if not ok:
            failed.append(rec['id'])
        checked += 1
    if failed or checked != 2:
        print(f"FAIL UC3 §3.1: {len(failed)} of {checked} records do not reproduce (want 2 checked)")
        sys.exit(1)
