"""Whole-life expectations from raw records, YAML rules and mortality tables only."""
import csv
from .tables import decrement_dicts
import datetime as dt
from pathlib import Path
import yaml
from .paid import duration_months, face_at_start
from . import costitems as cost

VAL = dt.date(2026, 1, 31)
STEP = dict(single=12, annual=12, semiannual=6, quarterly=3, monthly=1)

def load(path):
    return yaml.safe_load(Path(path).read_text())

def rule(value, mp):
    if not isinstance(value, list) or not value or not isinstance(value[0], dict):
        return value
    keys = dict(plan=mp['plan_code'], sex={'M':'male','F':'female'}[mp['sex']],
                uw_class=mp['uw_class'], smoker=mp['smoker'], cohort=mp['cohort'])
    for r in value:
        if all(keys.get(k) == v for k, v in r.items() if k != 'value'):
            return r['value']
    raise AssertionError(f'no raw rule for {mp["id"]}: {value}')

def repeat(xs, y):
    return xs[min(max(y-1, 0), len(xs)-1)] if xs else 0.

def cash_values(mp, basis, nf, nfpath):
    """Direct prospective SNFL sums; no reserve recurrence or engine benefits."""
    assert nf.get('death_benefit_timing','mid_month')=='mid_month'
    assert nf.get('premium_annuity','modal')=='modal'
    assert nf['fractional_ages']=='udd' and nf['include_face_growth'] is True
    assert nf['issue_age_adjustment']==0 and nf['cash_values_from_policy_month']==0
    x=int(mp['issue_age']); g=float(mp['face_growth']); d=duration_months(dt.date.fromisoformat(mp['issue_date']), VAL)
    face=lambda k: face_at_start(mp, VAL)*(1+g)**((k-d)/12)
    tab=basis.get('cash_values',{}).get('pct_of_face')
    if tab:
        assert tab.get('interpolate',False) is True, 'unsupported held cash-value table'
        def cv(k, after=False):
            y, rem=divmod(k,12); a=repeat(tab['by_policy_year'],y) if y else 0.
            return face(k)*(a+(repeat(tab['by_policy_year'],y+1)-a)*rem/12)
        return cv, 0.
    issue=dt.date.fromisoformat(mp['issue_date'])
    band=next(b for b in nf['nonforfeiture_bands'] if b['issued_from'] <= issue <= b['issued_to'])
    rows=decrement_dicts((nfpath.parent / band["mortality"]).resolve(), sex_columns=True)
    rates={int(r['age']):float(r['male' if mp['sex']=='M' else 'female']) for r in rows}
    K=(max(rates)+1-x)*12; v=(1+band['interest_rate'])**(-1/12)
    step=STEP[mp['premium_mode']]; pay=int(mp['pay_years']); single=mp['premium_mode']=='single' or pay<=1
    limit=rule(basis.get('limited_death_benefit','none'),mp)
    if isinstance(limit,dict):
        assert set(limit)=={'periods'} and all(set(p)<={'to_month','face_share'} for p in limit['periods']), 'unsupported limited benefit'
    def benefit(k):
        share=1.
        if isinstance(limit,dict):
            share=next((p.get('face_share',1.) for p in limit['periods'] if k<p['to_month']),1.)
        return face(k)*share
    q=[]; survival=[1.]
    for k in range(K):
        annual=rates[x+k//12]; den=1-k%12*annual/12
        qm=min(1.,annual/12/den) if den>0 else 1.
        q.append(qm); survival.append(survival[-1]*(1-qm))
    def pvb(k):
        return sum(survival[j]/survival[k]*q[j]*benefit(j)*v**(j-k+.5) for j in range(k,K))
    def ann(k):
        return sum(survival[j]/survival[k]*v**(j-k)/(12/step) for j in range(k,min(K,pay*12)) if j%step==0)
    A=pvb(0); a=1. if single else ann(0)
    avg=sum(face(12*y) for y in range(10) if 12*y<K)/10
    e=nf['expense_allowance']; ap=(A+e['pct_of_average_amount']*avg+e['pct_of_nonforfeiture_premium']*min(A/a,e['nonforfeiture_premium_cap_pct_of_amount']*avg))/a
    cache={}
    def cv(k,after=False):
        if k>=K: return face(k)
        if (k,after) not in cache:
            future=0 if single else ap*(ann(k)-(step/12 if after and k<pay*12 and k%step==0 else 0))
            cache[k,after]=max(0.,pvb(k)-future)
        return cache[k,after]
    return cv,ap

def project(mp,basis,basispath,nf,nfpath,months,tau,horizon=False):
    assert set(basis) <= {'format_version','basis_name','discount_rate','maturity_age','lapse','paid_up_lapse','expenses','commissions','mortality','limited_death_benefit','cash_values','lapse_at_horizon'}, 'unsupported whole-life feature'
    assert set(basis['mortality']) <= {'table','scalar','improvement'}, 'unsupported mortality feature'
    assert set(basis['mortality']['improvement']) <= {'rate','type','base_year'}, 'unsupported improvement scale'
    cv,ap=cash_values(mp,basis,nf,nfpath)
    d=duration_months(dt.date.fromisoformat(mp['issue_date']),VAL); x=int(mp['issue_age']); g=float(mp['face_growth'])
    mort=basis['mortality']; path=(basispath.parent/rule(mort['table'],mp)).resolve()
    table=[r for r in decrement_dicts(path) if r['sex']==mp['sex']]
    select={int(r['issue_age']):[float(r[f'dur{i}']) for i in range(1,11)] for r in table}
    ultimate={int(r['issue_age'])+10:float(r['ultimate']) for r in table}
    assert mort['improvement']['type']=='generational', 'unsupported raw improvement type'
    scalar=rule(mort['scalar'],mp); imp=mort['improvement']; infl=cost.expense_inflation(basis)
    limit=rule(basis.get('limited_death_benefit','none'),mp)
    n=float(mp['policy_count']); rows=[]; stop=(basis.get('maturity_age',0)-x)*12 if basis.get('maturity_age') else 0
    for t in range(months):
        k=d+t; py=k//12+1; age=x+py-1; year=VAL.year+(VAL.month+t)//12
        face=face_at_start(mp,VAL)*(1+g)**(t/12)
        q=select[x][py-1] if py<=10 else ultimate.get(age,1.)
        qa=1. if age>max(ultimate) else min(1.,q*scalar*(1-imp['rate'])**max(0,year-imp['base_year']))
        qm=1-(1-qa)**(1/12); wm=1-(1-repeat(rule(basis['lapse']['rates_by_policy_year'],mp),py))**(1/12)
        mat=bool(stop and k+1==stop)
        if mat: wm=0.
        due=k<int(mp['pay_years'])*12 and k%STEP[mp['premium_mode']]==0 and (mp['premium_mode']!='single' or k==0)
        before=basis['lapse'].get('on_due_date')=='before_premium' and due
        deaths=n*qm; lapses=(n-deaths)*wm; premium=(n-lapses if before else n)*float(mp['modal_premium']) if due else 0.
        share=next((p.get('face_share',1.) for p in limit['periods'] if k<p['to_month']),1.) if isinstance(limit,dict) else 1.
        death=deaths*face*share
        maintenance=n*rule(cost.expense(basis,'maintenance','per_policy'),mp)/12*(1+infl)**(t/12)
        pe=premium*rule(cost.expense(basis,'maintenance','premium'),mp)
        acq=premium*rule(cost.expense(basis,'acquisition','premium'),mp) if py==1 else 0.
        if k==0: acq+=n*(rule(cost.expense(basis,'acquisition','per_policy'),mp)+rule(cost.expense(basis,'acquisition','per_1000_face'),mp)*face/1000)
        commission=premium*(rule(cost.commission(basis,'premium','first'),mp) if py==1 else repeat(rule(cost.commission(basis,'premium','renewal',[]),mp),py-1))
        surrender=lapses*(cv(k) if before else (1-tau)*cv(k,due)+tau*cv(k+1))
        lives=n-deaths-lapses; maturity=lives*face if mat else 0.
        surrender+=maturity
        if mat: lives=0.
        hp=lives*cv(k+1) if horizon and t==months-1 else 0.
        if hp: surrender+=hp; lapses+=lives; lives=0.
        active=n>=1e-9
        row=dict(inforce_bom=n,deaths=deaths,lapses=lapses,premiums=premium,death_benefits=death,surrenders=surrender,maintenance_expenses=maintenance,premium_expenses=pe,acquisition_expenses=acq,commissions=commission,_commissions_year1=commission if py==1 else 0.,cash_value_per_policy_eom=(face if mat else cv(k+1)) if active else 0.,cash_value_inforce_eom=lives*cv(k+1),maturities=maturity,maturity_count=(n-deaths if mat else 0.))
        row['_net']=death+surrender+maintenance+pe+acq+commission-premium
        # _death_benefit_bom: the death benefit a death this month pays, per policy in force
        # at the start (IFRS 17 coverage units); no benefit moves within the month here
        row['_hp']=hp; row['_death_benefit_bom']=face*share if active else 0.; rows.append(row); n=lives
        if n<1e-9: n=0.
    v=(1+basis['discount_rate'])**(-1/12)
    reserves=[sum(r['_net']*v**(j+tau-k)+r['_hp']*(v**(j+1-k)-v**(j+tau-k)) for j,r in enumerate(rows) if j>=k) for k in range(months+1)]
    summary=dict(opening_reserve=reserves[0],opening_cash_value_total=float(mp['policy_count'])*cv(d),adjusted_premium=ap,end_inforce=n)
    for col,key in [('premiums','pv_premiums'),('death_benefits','pv_death_benefits'),('surrenders','pv_surrenders'),('commissions','pv_commissions')]:
        summary[key]=sum(r[col]*v**(j+tau)+(r['_hp']*(v**(j+1)-v**(j+tau)) if col=='surrenders' else 0) for j,r in enumerate(rows))
    summary['pv_expenses']=sum((r['maintenance_expenses']+r['premium_expenses']+r['acquisition_expenses'])*v**(j+tau) for j,r in enumerate(rows))
    for t,r in enumerate(rows): r['reserve_eom']=reserves[t+1]
    return rows,summary
