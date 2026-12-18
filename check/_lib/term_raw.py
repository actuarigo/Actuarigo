"""Shipped BASE term oracle: raw YAML/CSV inputs, direct prospective sums."""
import csv
from .tables import decrement_dicts
import datetime as dt
from pathlib import Path
import yaml
from . import costitems as cost

STEP = dict(annual=12, semiannual=6, quarterly=3, monthly=1, single=12)
START = dt.date(2026, 2, 1)


def load(path):
    return yaml.safe_load(Path(path).read_text())


def rows(path):
    with open(path, newline='') as f:
        r = csv.DictReader(f)
        assert r.fieldnames and len(r.fieldnames) == len(set(r.fieldnames)), path
        result = list(r)
    assert result, path
    return result


def select(value, mp):
    if not isinstance(value, list) or not value or not isinstance(value[0], dict):
        return value
    for rule in value:
        match = True
        for k, v in rule.items():
            if k == 'value': continue
            actual = mp['plan_code' if k == 'plan' else k]
            if k == 'issue_age': match &= v[0] <= int(actual) <= v[1]
            else: match &= str(actual).lower() == str(v).lower()
        if match: return rule['value']
    raise AssertionError(f'No matching rule: {mp["id"]} {value}')


def repeat(xs, y):
    return xs[min(max(y-1, 0), len(xs)-1)] if xs else 0.


def project(mp, basis, nf, root, model, months=600, tau=.5, horizon=False):
    x=int(mp['issue_age']); issue=dt.date.fromisoformat(mp['issue_date']).replace(day=1)
    dur=(START.year-issue.year)*12+START.month-issue.month
    step=STEP[mp['premium_mode']]; pay=int(mp['pay_years']); premium=float(mp['modal_premium'])
    cover=min([int(mp['coverage_years'])*12 if mp['coverage_years'] else 10**9,
               (int(mp['coverage_to_age'])-x)*12 if mp['coverage_to_age'] else 10**9])
    due=lambda k: k < pay*12 and k % step == 0 and (mp['premium_mode'] != 'single' or k == 0)
    face=lambda k: float(mp['face'])*(1+float(mp['face_growth']))**((k-dur+1)/12)
    def resolve(path, parent):
        p=(Path(parent)/path).resolve()
        if not p.exists() and 'tables/' in path: p=Path(root)/'tables'/path.split('tables/',1)[1]
        assert p.exists(), p
        return p
    mort=basis['mortality']; table=decrement_dicts(resolve(select(mort['table'],mp),model))
    sel={int(r['issue_age']):r for r in table if r['sex']==mp['sex']}
    ult={a+10:float(r['ultimate']) for a,r in sel.items()}
    band=next(b for b in nf['nonforfeiture_bands'] if str(b['issued_from']) <= mp['issue_date'] <= str(b['issued_to']))
    cso={int(r['age']):float(r['male' if mp['sex']=='M' else 'female']) for r in decrement_dicts(resolve(band['mortality'],Path(model)/'nonforfeiture'), sex_columns=True)}
    assert nf['fractional_ages']=='udd' and nf['include_face_growth'] is True
    assert not nf.get('premium_annuity') and not nf.get('death_benefit_timing')
    K=min(cover,(max(cso)+1-x)*12); v=(1+band['interest_rate'])**(-1/12)
    q=[]; survival=[1.]
    for k in range(K):
        qa=cso[x+k//12]; qm=(qa/12)/(1-(k%12)*qa/12)
        q.append(qm); survival.append(survival[-1]*(1-qm))
    def benefits(k):
        return sum(survival[j]/survival[k]*q[j]*face(j)*v**(j-k+.5) for j in range(k,K))
    def annuity(k):
        return sum(survival[j]/survival[k]*v**(j-k)/(12/step) for j in range(k,min(K,pay*12)) if due(j))
    A=benefits(0); an=annuity(0); avg=sum(face(12*y) for y in range(min(10,(K+11)//12)))/min(10,(K+11)//12)
    e=nf['expense_allowance']; ap=(A+e['pct_of_average_amount']*avg+e['pct_of_nonforfeiture_premium']*min(A/an,e['nonforfeiture_premium_cap_pct_of_amount']*avg))/an
    te=nf['term_without_cash_values']; exempt=(float(mp['face_growth'])<=0 and cover/12<=te['max_years'] and x+cover/12<te['expiring_before_age'] and due(cover-step) and mp['premium_mode']!='single')
    cache={}
    def cv(k,after=False):
        if exempt or k>=K or k<nf['cash_values_from_policy_month']: return 0.
        key=(k,after)
        if key not in cache: cache[key]=max(0.,benefits(k)-ap*annuity(k)+(ap/(12/step) if after and due(k) else 0.))
        return cache[key]
    n=float(mp['policy_count']); result=[]; infl=cost.expense_inflation(basis)
    for t in range(months):
        k=dur+t; py=k//12+1; age=x+k//12; year=START.year+(START.month-1+t)//12
        if k>=cover: n=0.
        qa=float(sel[x]['dur'+str(py)]) if py<=10 else ult.get(age,1.)
        imp=mort['improvement']; qa=min(1.,qa*select(mort['scalar'],mp)*(1-select(imp['rate'],mp))**(year-imp['base_year']))
        qm=1-(1-qa)**(1/12); wm=1-(1-repeat(select(basis['lapse']['rates_by_policy_year'],mp),py))**(1/12)
        d=n*qm; lp=(n-d)*wm; p=n*premium if due(k) else 0.
        maintenance=n*select(cost.expense(basis,'maintenance','per_policy'),mp)/12*(1+infl)**(t/12)
        pe=p*select(cost.expense(basis,'maintenance','premium'),mp); acquisition=p*select(cost.expense(basis,'acquisition','premium'),mp) if py==1 else 0.
        if k==0: acquisition+=n*(select(cost.expense(basis,'acquisition','per_policy'),mp)*(1+infl)**(t/12)+select(cost.expense(basis,'acquisition','per_1000_face'),mp)*face(k)/1000)
        c=p*(select(cost.commission(basis,'premium','first'),mp) if py==1 else repeat(select(cost.commission(basis,'premium','renewal',[]),mp),py-1))
        s=lp*((1-tau)*cv(k,due(k))+tau*cv(k+1)); left=n-d-lp; expiry=left if k+1==cover else 0.; left-=expiry
        hp=left*cv(k+1) if horizon and t==months-1 else 0.
        if horizon and t==months-1: lp+=left; left=0.
        r=dict(inforce_bom=n,deaths=d,lapses=lp,expiries=expiry,premiums=p,death_benefits=d*face(k),surrenders=s+hp,maintenance_expenses=maintenance,premium_expenses=pe,acquisition_expenses=acquisition,commissions=c,_commissions_year1=c if py==1 else 0.,cash_value_per_policy_eom=cv(k+1) if n else 0.,cash_value_inforce_eom=left*cv(k+1),_hp=hp,_death_benefit_bom=face(k) if n else 0.)
        # _death_benefit_bom: the death benefit a death this month pays, per policy in force
        # at the start (IFRS 17 coverage units); a level face, so the start-of-month face
        r['_outgo']=r['death_benefits']+r['surrenders']+maintenance+pe+acquisition+c-p
        result.append(r); n=left
    rate=basis['discount_rate']
    def reserve(k):
        return sum(r['_outgo']*(1+rate)**(-(j+tau-k)/12)+r['_hp']*((1+rate)**(-(j+1-k)/12)-(1+rate)**(-(j+tau-k)/12)) for j,r in enumerate(result) if j>=k)
    summary=dict(opening_reserve=reserve(0),opening_cash_value_total=float(mp['policy_count'])*cv(dur),adjusted_premium=ap,end_inforce=n)
    for key in ('premiums','death_benefits','surrenders','commissions'):
        summary['pv_'+key]=sum(r[key]*(1+rate)**(-(t+tau)/12) for t,r in enumerate(result))
    summary['pv_surrenders']+=sum(r['_hp']*((1+rate)**(-(t+1)/12)-(1+rate)**(-(t+tau)/12)) for t,r in enumerate(result))
    summary['pv_expenses']=sum((r['maintenance_expenses']+r['premium_expenses']+r['acquisition_expenses'])*(1+rate)**(-(t+tau)/12) for t,r in enumerate(result))
    return result,summary,[reserve(k) for k in range(1,months+1)]
