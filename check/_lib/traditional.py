"""Raw-input traditional oracle. Synthetic illustrative assumptions, no engine imports.

Reserves use direct prospective sums (deliberately not backward recursion).
No RPU, riders, participation, loans, premium modifications or SNFL are modeled.
"""
import csv
import datetime as dt
import json
from pathlib import Path

VAL = dt.date(2026, 1, 31)
BASIS = dict(q=.024, lapse=[.08, .06, .04], cv=[.02, .06, .12, .2, .3],
             discount_rate=.04, annual_expense=36, inflation=.02, premium_expense=.025,
             premium_tax=.02, acquisition=50, acquisition_per_1000=.5,
             acquisition_premium=.1, upfront=.5, trail=[.04, .02])
STEP = dict(annual=12, semiannual=6, quarterly=3, monthly=1, single=12)


def fixture(root=None):
    root = Path(root) if root else Path(__file__).resolve().parents[2]
    return json.loads((root / 'testdata/audit_traditional/cases.json').read_text())


def repeat(xs, year):
    return xs[min(max(year-1, 0), len(xs)-1)]


def project(case, *, tau=.5, months=120, horizon=False, reserve_rate=.04, mortality_scalar=1.):
    """Return raw rows, aggregate opening/EOM reserves and PV summaries.

    In-force issue days snap to the first of their month. `reserve_rate`
    affects prospective reserves only; experience PVs use BASIS discount_rate.
    """
    c, b = case, BASIS
    issue = dt.date.fromisoformat(c['issue_date']).replace(day=1)
    start = VAL + dt.timedelta(days=1)
    duration = (start.year-issue.year)*12 + start.month-issue.month - (start.day < issue.day)
    # Explicit calendar premium dates, including issue day, avoid duration modulo assumptions.
    due = []
    for m in range(c['pay_years']*12):
        if m % STEP[c['premium_mode']] == 0 and (c['premium_mode'] != 'single' or m == 0):
            y, mm = divmod(issue.month-1+m, 12)
            due.append(dt.date(issue.year+y, mm+1, issue.day))
    cover = c.get('coverage_years', 0)*12
    mature = (c.get('maturity_age', 0)-c['issue_age'])*12 if c.get('maturity_age') else 0
    stop = mature or cover
    def cv(m):
        if cover and m >= cover:
            return 0.
        y, rem = divmod(m, 12)
        lo = repeat(b['cv'], y) if y else 0.
        return c['face']*(lo+(repeat(b['cv'], y+1)-lo)*rem/12)
    rows=[]; lives=c['policy_count']
    for t in range(months):
        dur=duration+t; py=dur//12+1
        y, mm=divmod(start.month-1+t,12)
        date=dt.date(start.year+y,mm+1,1)
        y2, mm2=divmod(start.month+t,12)
        end=dt.date(start.year+y2,mm2+1,1)
        n=lives
        if stop and dur >= stop: n=lives=0.
        deaths=n*(1-(1-min(1.,b['q']*mortality_scalar))**(1/12))
        wm=0. if mature and dur+1==mature else 1-(1-repeat(b['lapse'],py))**(1/12)
        lapses=(n-deaths)*wm
        premiums=n*c['modal_premium']*sum(date <= d < end for d in due)
        expenses=n*b['annual_expense']/12*(1+b['inflation'])**(t/12)+premiums*(b['premium_expense']+b['premium_tax']+(b['acquisition_premium'] if py==1 else 0))
        if dur==0: expenses+=n*(b['acquisition']*(1+b['inflation'])**(t/12)+b['acquisition_per_1000']*c['face']/1000)
        commissions=premiums*(b['upfront'] if py==1 else repeat(b['trail'],py-1))
        surrender=lapses*((1-tau)*cv(dur)+tau*cv(dur+1))
        lives=n-deaths-lapses
        maturities=lives*c['face'] if mature and dur+1==mature else 0.
        expiry=lives if cover and dur+1==cover else 0.
        matured=lives if mature and dur+1==mature else 0.
        lives-=expiry+matured
        surrender+=maturities
        hpay=0.
        if horizon and t==months-1:
            hpay=lives*cv(dur+1); surrender+=hpay; lapses+=lives; lives=0.
        row=dict(inforce_bom=n,deaths=deaths,lapses=lapses,premiums=premiums,
                 death_benefits=deaths*c['face'],surrenders=surrender,expenses=expenses,
                 commissions=commissions,net_commissions=commissions,
                 qx_annual=min(1.,b['q']*mortality_scalar),qx_monthly=1-(1-min(1.,b['q']*mortality_scalar))**(1/12),wx_monthly=wm if n else 0.,
                 cash_value_per_policy_eom=cv(dur+1) if n else 0.,cash_value_inforce_eom=lives*cv(dur+1),
                 expiries=expiry,maturity_count=matured,maturities=maturities,
                 _hpay=hpay,_inforce_eom=lives)
        row['net_cash_flow']=premiums-row['death_benefits']-surrender-expenses-commissions
        rows.append(row)
    def prospective(k):
        return sum(-r['net_cash_flow']*(1+reserve_rate)**(-(j+tau-k)/12)
                   +r['_hpay']*((1+reserve_rate)**(-(j+1-k)/12)-(1+reserve_rate)**(-(j+tau-k)/12))
                   for j,r in enumerate(rows) if j>=k)
    summary={f'pv_{key}':sum(r[key]*(1+b['discount_rate'])**(-(t+tau)/12) for t,r in enumerate(rows))
             for key in ('premiums','death_benefits','surrenders','expenses','commissions')}
    summary['pv_surrenders']+=sum(r['_hpay']*((1+b['discount_rate'])**(-(t+1)/12)-(1+b['discount_rate'])**(-(t+tau)/12)) for t,r in enumerate(rows))
    summary['end_inforce']=lives
    summary['pv_outgo_less_premiums']=sum(summary['pv_'+k] for k in ('death_benefits','surrenders','expenses','commissions'))-summary['pv_premiums']
    summary['opening_cash_value_total']=c['policy_count']*cv(duration)
    return dict(rows=rows,opening_reserve=prospective(0),monthly_reserves=[prospective(k) for k in range(1,months+1)],summary=summary)


def write_fixture(root, directory, cases=None, *, tau=.5, months=120, horizon=False, method='pv_cash_flows', mortality_scalar=1.):
    d=Path(directory).resolve(); d.mkdir(parents=True,exist_ok=True)
    cases=fixture(root) if cases is None else cases
    (d/'mortality.csv').write_text('attained_age,rate\n'+''.join(f'{a},0.024\n' for a in range(121)))
    fields=['id','sex','issue_age','issue_date','face','policy_count','premium_mode','pay_years','modal_premium','coverage_years']
    (d/'layout.yaml').write_text('name: audit_traditional\nfile: {type: delimited, delimiter: ",", header: true}\nfields:\n'+''.join(f'  {k}: {{column: {k}}}\n' for k in fields))
    lines=[]
    for c in cases:
        name=c['id']
        with (d/f'{name}.csv').open('w') as f:
            w=csv.DictWriter(f,fieldnames=fields); w.writeheader(); w.writerow({k:c.get(k,'M' if k=='sex' else 0) for k in fields})
        (d/f'{name}.yaml').write_text(f'''format_version: 2
basis_name: audit_synthetic
discount_rate: .04
maturity_age: {c.get('maturity_age',0)}
lapse_at_horizon: {str(horizon).lower()}
mortality: {{table: mortality.csv, scalar: {mortality_scalar}}}
lapse: {{rates_by_policy_year: [.08,.06,.04]}}
cash_values:
  pct_of_face: {{by_policy_year: [.02,.06,.12,.2,.3], interpolate: true}}
expenses:
  items:
    - {{name: Acquisition per policy, counts_as: acquisition, charged_on: per_policy, rate: 50, inflation: .02}}
    - {{name: "Acquisition per 1,000 of face", counts_as: acquisition, charged_on: per_1000_face, rate: .5}}
    - {{name: Acquisition share of first-year premium, counts_as: acquisition, charged_on: premium, rate: .1}}
    - {{name: Maintenance per policy, counts_as: maintenance, charged_on: per_policy, rate: 36, inflation: .02}}
    - {{name: Maintenance share of premium, counts_as: maintenance, charged_on: premium, rate: .025}}
  premium_tax: .02
commissions:
  items:
    - {{name: First-year commission, charged_on: premium, rate: .5, to_policy_year: 1}}
    - {{name: Renewal commission, charged_on: premium, rate_by_policy_year: [.04,.02], from_policy_year: 2}}
''')
        lines.append(f'  - {{name: {name}, product: {c["product"]}, inforce: {d}/{name}.csv, inforce_layout: {d}/layout.yaml, assumptions: {d}/{name}.yaml, reserve_method: {method}}}\n')
    p=d/'projection.yaml'
    p.write_text(f'valuation_date: {VAL}\nhorizon_years: {months//12}\ntime_step: monthly\ncash_flow_timing: {tau}\nlines_of_business:\n'+''.join(lines))
    return str(p)
