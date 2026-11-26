"""Raw shipped preneed oracle. No projection output is used to build expectations."""
import csv
from .tables import decrement_dicts
import datetime as dt
import math
from pathlib import Path
import subprocess
import yaml
from .paid import duration_months, face_at_start
from .model import engine
from .scratch import mkdtemp


def read_yaml(path):
    return yaml.safe_load(Path(path).read_text())


def choose(value, mp):
    if not isinstance(value, list) or not value or not isinstance(value[0], dict):
        return value
    attrs = dict(mp, plan=mp['plan_code'], sex={'M': 'male', 'F': 'female'}[mp['sex']],
                 rop_flag=mp['rop'], graded_schedule=mp['graded_pcts'])
    for rule in value:
        if all(attrs.get(k) in (v if isinstance(v, list) else [v]) for k, v in rule.items() if k != 'value'):
            return rule['value']
    raise AssertionError(f"no raw assumption rule for {mp['id']}")


def benefit(mp, basis, k, face):
    periods = choose(basis.get('limited_death_benefit', 'none'), mp)
    if periods == 'none':
        return face
    p = next((p for p in periods['periods'] if k < p['to_month']), None)
    if p is None:
        return face
    share = face * p.get('face_share', 0)
    multiple = p.get('premiums_multiple', 0)
    if not multiple:
        return share
    step = {'single': 12, 'annual': 12, 'semiannual': 6, 'quarterly': 3, 'monthly': 1}[mp['premium_mode']]
    paid = sum(float(mp['modal_premium']) for m in range(k + 1) if m < int(mp['pay_years']) * 12 and m % step == 0)
    return (min if p.get('pays') == 'lesser' else max)(share, paid * multiple)


def cash_values(mp, basis, nf, nfpath, val):
    assert nf['fractional_ages'] == 'udd' and nf['include_face_growth'] is True
    assert nf['cash_values_from_policy_month'] == 0 and nf['issue_age_adjustment'] == 0
    assert nf.get('death_benefit_timing', 'mid_month') == 'mid_month'
    assert nf.get('premium_annuity', 'modal') == 'modal'
    band = next(b for b in nf['nonforfeiture_bands'] if str(b['issued_from']) <= mp['issue_date'] <= str(b['issued_to']))
    table = decrement_dicts((nfpath.parent / band["mortality"]).resolve(), sex_columns=True)
    rates = {int(r['age']): float(r[{'M':'male','F':'female'}[mp['sex']]]) for r in table}
    x = int(mp['issue_age']); K = (max(rates) + 1 - x) * 12
    dur = duration_months(dt.date.fromisoformat(mp['issue_date']), val)
    g = float(mp['face_growth']); f0 = face_at_start(mp, val)
    face = lambda k: f0 * (1 + g) ** ((k - dur) / 12)
    step = {'single':12,'annual':12,'semiannual':6,'quarterly':3,'monthly':1}[mp['premium_mode']]
    pay = int(mp['pay_years']); single = mp['premium_mode'] == 'single' or pay <= 1
    v = (1 + band['interest_rate']) ** (-1/12)
    survival = [1.0]; deaths = []; ben = []
    for k in range(K):
        qa = rates[x + k // 12]; denominator = 1 - k % 12 * qa / 12
        q = min(1, qa / 12 / denominator) if denominator > 0 else 1
        deaths.append(survival[-1] * q); survival.append(survival[-1] * (1-q))
        ben.append(benefit(mp, basis, k, face(k)))
    def pv(k, amounts):
        return sum(deaths[j] / survival[k] * amounts[j] * v ** (j-k+0.5) for j in range(k,K))
    def ann(k):
        return sum(survival[j] / survival[k] * v ** (j-k) * step/12 for j in range(k,min(K,pay*12)) if j % step == 0)
    A = pv(0, ben); a = 1 if single else ann(0)
    average = sum(face(12*y) for y in range(10) if 12*y < K)/10
    e = nf['expense_allowance']
    ap = (A + e['pct_of_average_amount']*average + e['pct_of_nonforfeiture_premium']*min(A/a,e['nonforfeiture_premium_cap_pct_of_amount']*average))/a
    def cv(k, after=False):
        if k >= K: return face(k)
        future = 0 if single else ap*ann(k)
        if after and not single and k < pay*12 and k % step == 0: future -= ap*step/12
        return max(0, pv(k,ben)-future)
    return cv, ap


def project(mp, b, nf, nfpath, val, mortality, H=600, tau=.5, horizon=False):
    """Raw preneed monthly rows, direct prospective reserves and summary.

    No engine column is read. This is the same path used by run().
    """
    n = float(mp['policy_count']); dur = duration_months(dt.date.fromisoformat(mp['issue_date']),val)
    f0 = face_at_start(mp,val); g = float(mp['face_growth']); x = int(mp['issue_age'])
    step = {'single':12,'annual':12,'semiannual':6,'quarterly':3,'monthly':1}[mp['premium_mode']]
    cv, ap = cash_values(mp,b,nf,nfpath,val)
    l = n; flows=[]; monthly_rows=[]; pvs = dict(premiums=0.,death_benefits=0.,expenses=0.,surrenders=0.,commissions=0.)
    v = (1+b['discount_rate'])**(-1/12)
    for t in range(H):
        k = dur+t; py = k//12+1
        r = mortality.get((mp['sex'],x))
        attained = x+py-1
        if py <= 10: qa = float(r[f'dur{py}'])
        else:
            ur = mortality.get((mp['sex'],attained-10))
            qa = float(ur['ultimate']) if ur else 1.
        imp = choose(b['mortality']['improvement'],mp)
        year = val.year if imp.get('type') == 'static' else (val.year+(val.month+t)//12)
        qa = min(1,qa*choose(b['mortality']['scalar'],mp)*(1-imp['rate'])**(year-imp['base_year']))
        qm = 1-(1-qa)**(1/12)
        lapses = choose(b['lapse']['rates_by_policy_year'],mp)
        wa = lapses[min(py-1,len(lapses)-1)] if lapses else 0.
        d = l*qm; w = (l-d)*(1-(1-wa)**(1/12))
        face = f0*(1+g)**(t/12)
        premium = l*float(mp['modal_premium']) if k < int(mp['pay_years'])*12 and k%step == 0 else 0.
        db = d*benefit(mp,b,k,face)
        expenses = b['expenses']; acq = expenses['acquisition']
        maintenance = l*choose(expenses['per_policy_annual'],mp)/12*(1+expenses['inflation'])**(t/12)
        premium_exp = premium*choose(expenses['pct_of_premium'],mp)
        acquisition = (l*(choose(acq['per_policy'],mp)+face/1000*choose(acq['per_1000_face'],mp)) if k == 0 else 0.) + (premium*choose(acq['pct_of_first_year_premium'],mp) if py == 1 else 0.)
        commissions = b['commissions']; trails = choose(commissions['trail_pct_of_premium_by_policy_year'],mp)
        commission = premium*(choose(commissions['upfront_pct_of_premium'],mp) if py == 1 else trails[min(py-2,len(trails)-1)] if trails else 0.)
        ce = cv(k+1); cs = cv(k, k < int(mp['pay_years'])*12 and k%step == 0)
        surrender = w*((1-tau)*cs+tau*ce)
        end = l-d-w; payout = end*ce if horizon and t == H-1 else 0.
        if payout: w += end; end = 0.
        raw = dict(inforce_bom=l, deaths=d, lapses=w, premiums=premium, death_benefits=db,
            maintenance_expenses=maintenance, premium_expenses=premium_exp, acquisition_expenses=acquisition,
            commissions=commission, surrenders=surrender+payout, cash_value_inforce_eom=end*ce, cash_value_per_policy_eom=ce if l > 0 else 0., reserve_eom=0.)
        # Ordinary flows are at tau; the forced horizon cash value is at month end.
        net = db+maintenance+premium_exp+acquisition+commission+surrender-premium
        flows.append(net*v**tau+payout*v)
        monthly_rows.append(raw)
        pvs['premiums'] += premium*v**(t+tau)
        pvs['death_benefits'] += db*v**(t+tau)
        pvs['expenses'] += (maintenance+premium_exp+acquisition)*v**(t+tau)
        pvs['commissions'] += commission*v**(t+tau)
        pvs['surrenders'] += surrender*v**(t+tau)+payout*v**(t+1)
        l = end
    # Direct prospective sums: no engine output flows and no backward reserve recursion.
    reserves = [sum(flows[j]*v**(j-k) for j in range(k,H)) for k in range(H+1)]
    for t,row in enumerate(monthly_rows):
        row['reserve_eom'] = reserves[t+1]
        row['expenses'] = row['maintenance_expenses'] + row['premium_expenses'] + row['acquisition_expenses']
    meta = dict(policy_count=n, opening_reserve=reserves[0], opening_cash_value_total=n*cv(dur),
                adjusted_premium=ap, end_inforce=l, **{'pv_'+k:amount for k,amount in pvs.items()})
    return monthly_rows, reserves, meta

def run(root, model):
    """All shipped records, default SNFL, every monthly flow/reserve, timing/horizon variants."""
    model = Path(model); root = Path(root)
    assert read_yaml(model/'reserves/reserves.yaml')['method'] == 'pv_cash_flows', 'FAIL expected actual PV reserve method'
    basispath = model/'liability_assumptions.yaml'; basis = read_yaml(basispath)
    nfpath = model/'nonforfeiture/preneed_us_snfl.yaml'; nf = read_yaml(nfpath)
    projection = read_yaml(model/'projection.yaml'); val = dt.date.fromisoformat(str(projection['valuation_date']))
    assert not basis.get('cash_values') and not basis.get('premium'), 'FAIL unsupported raw premium/cash-value configuration'
    assert not basis.get('loans') and not basis.get('riders'), 'FAIL unsupported raw feature'
    assert basis['rpu_election'] == 0 and not basis['paid_up_lapse']['rates_by_policy_year']
    records = list(csv.DictReader(open(model/'modelpoints.csv')))
    assert records and len({m['id'] for m in records}) == len(records), 'empty/duplicate raw records'
    # Read the published select/ultimate table directly, preserving sex and age coordinates.
    tablepath = (basispath.parent / basis['mortality']['table']).resolve()
    rows = decrement_dicts(tablepath)
    mortality = {(r['sex'], int(r['issue_age'])): r for r in rows}
    cases = [('shipped', projection['horizon_years']*12, projection.get('cash_flow_timing', .5), False, None),
             ('timing_start', 12, 0, False, None), ('timing_end', 12, 1, False, None),
             ('snfl_horizon', 120, .25, True, None), ('snfl_lapses', 120, .75, False, [.08,.05,.03])]
    def validate_records(rows):
        assert rows and len(rows) == len(records) and {r['id'] for r in rows} == {m['id'] for m in records}, 'FAIL raw record completeness'
    def validate_detail(rows, H):
        assert len(rows) == H, 'FAIL empty/truncated detail'
        for t,row in enumerate(rows):
            assert int(row['month']) == t+1, 'FAIL missing/duplicate/out-of-order month'
            for key in ('reserve_eom', 'premiums', 'death_benefits', 'surrenders'):
                assert key in row and math.isfinite(float(row[key])), 'FAIL missing/nonfinite detail field '+key
    def rejects(action, label):
        try: action()
        except (AssertionError, KeyError, ValueError): return
        raise AssertionError('FAIL mutation accepted: '+label)
    directory = Path(mkdtemp()); checks = 0; negative = 0; probes = 0
    for name, H, tau, horizon, lapse in cases:
        b = dict(basis)
        if horizon: b['lapse_at_horizon'] = True
        if lapse is not None: b['lapse'] = {'rates_by_policy_year': lapse}
        # Resolve the actual mortality path before serialising the temporary basis.
        b['mortality'] = dict(b['mortality'], table=str(tablepath))
        bp = directory/f'{name}_basis.yaml'; bp.write_text(yaml.safe_dump(b))
        pp = directory/f'{name}.yaml'
        pp.write_text(yaml.safe_dump(dict(valuation_date=str(val), horizon_years=H//12,
            cash_flow_timing=tau, time_step='monthly', lines_of_business=[dict(name=name,
            product='preneed', inforce=str(model/'modelpoints.csv'),
            inforce_layout=str(model/'inforce/actuarigo_standard.yaml'), assumptions=str(bp))])))
        output = directory/name
        subprocess.run(engine(str(model), ['go','run','./cmd/actuarigo','-projection',str(pp),
            '-reserves',str(model/'reserves/reserves.yaml'), '-seriatim','-detail','all',
            '-financials','none','-out',str(output)]),cwd=root,check=True,capture_output=True)
        folder = output/name
        summary = list(csv.DictReader(open(folder/'policy_summary.csv')))
        validate_records(summary)
        summary = {r['id']:r for r in summary}
        worst = 0
        def compare(got, want, label):
            nonlocal checks, worst
            got = float(got)
            assert math.isfinite(got) and math.isfinite(want), f'FAIL nonfinite {label}'
            error = abs(got-want); worst = max(worst,error); checks += 1
            assert error <= 1e-5, f'FAIL {name} {label}: got {got}, raw {want}, difference {error}'
        for mp in records:
            monthly_rows, reserves, meta = project(mp,b,nf,nfpath,val,mortality,H,tau,horizon)
            opening = reserves[0]; negative += opening < 0
            det = list(csv.DictReader(open(folder/f"{mp['id']}_cashflows.csv")))
            validate_detail(det,H)
            sr = summary[mp['id']]
            for key,value in meta.items():
                compare(sr[key],value,mp['id']+' '+key)
            for t,(got,want) in enumerate(zip(det,monthly_rows)):
                assert int(got['month']) == t+1, 'FAIL missing/duplicate/out-of-order month'
                for key,value in want.items():
                    if key == 'expenses': continue  # not a detail column in the original raw comparison
                    compare(got[key],value,f"{mp['id']} month {t+1} {key}")
            reserve = lambda k: reserves[k]
        print(f'raw preneed {name}: {len(records)} records, {H} months, max absolute difference {worst:.3g}')
    assert negative, 'FAIL negative reserve boundary unexercised'
    # Mutate actual observed opening/monthly reserve cells against their raw expectations.
    for bad in (float(sr['opening_reserve'])+1, float('nan'), float('inf')):
        rejects(lambda: compare(bad,opening,'opening reserve mutation'), 'opening reserve'); probes += 1
    rejects(lambda: compare(float(det[0]['reserve_eom'])+1,reserve(1),'monthly reserve mutation'),'monthly reserve'); probes += 1
    rejects(lambda: validate_records([]),'empty summary'); probes += 1
    rejects(lambda: validate_records(list(summary.values())[:-1]),'missing record'); probes += 1
    rejects(lambda: validate_detail(det[:-1],H),'truncated detail'); probes += 1
    bad = [dict(r) for r in det]; bad[0]['month'] = '2'
    rejects(lambda: validate_detail(bad,H),'month sequence'); probes += 1
    bad = [dict(r) for r in det]; del bad[0]['reserve_eom']
    rejects(lambda: validate_detail(bad,H),'reserve schema'); probes += 1
    print(f'raw preneed: {len(cases)} cases, {checks} comparisons; {negative} negative openings; {probes} mutation probes rejected')
