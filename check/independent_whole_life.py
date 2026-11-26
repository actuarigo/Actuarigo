"""Compare every shipped whole-life record with raw-input prospective calculations.

Usage: python3 check/independent_whole_life.py ROOT [MODEL].
The default SNFL basis remains enabled. Supplemental cases change only the
named timing, horizon, maturity or explicit cash-value-table setting.
"""
import copy
import csv
import math
from pathlib import Path
import subprocess
from _lib.model import paths, engine
from _lib.scratch import mkdtemp
from _lib.whole_life_raw import VAL, load, project


def compare(actual,want,label):
    actual=float(actual)
    assert math.isfinite(actual) and math.isfinite(want),f'nonfinite {label}'
    assert abs(actual-want)<=2e-5+2e-10*abs(want),f'{label}: got {actual}, expected {want}'


def read(path):
    with open(path) as f: rows=list(csv.DictReader(f))
    assert rows,f'empty {path}'
    return rows


def validate(out,expected,months,cash=False):
    summaries=read(out/'policy_summary.csv')
    assert len(summaries)==len(expected) and {r['id'] for r in summaries}==set(expected),'summary record completeness'
    for s in summaries:
        ident=s['id']; rows,want=expected[ident]
        for k,v in want.items():
            if k=='adjusted_premium' and not v: continue
            compare(s[k],want['opening_cash_value_total'] if cash and k=='opening_reserve' else v,f'{ident} {k}')
        detail=read(out/f'{ident}_cashflows.csv')
        assert len(detail)==months and [int(r['month']) for r in detail]==list(range(1,months+1)),f'{ident} monthly completeness'
        for t,(actual,r) in enumerate(zip(detail,rows)):
            for k,v in r.items():
                if k.startswith('_'): continue
                compare(actual[k],r['cash_value_inforce_eom'] if cash and k=='reserve_eom' else v,f'{ident} month {t+1} {k}')


def main():
    root,model=map(Path,paths()); scratch=Path(mkdtemp(prefix='whole_life_raw_'))
    bp=model/'liability_assumptions_wl.yaml'; nfpath=model/'nonforfeiture/preneed_us_snfl.yaml'
    basis=load(bp); nf=load(nfpath); records=read(model/'modelpoints_wl.csv')
    assert len(records)==12 and len({r['id'] for r in records})==12,'expected all 12 shipped records'
    settings=load(model/'projection.yaml')
    assert settings['valuation_date']==VAL and settings['time_step']=='monthly', 'unsupported raw projection calendar'
    assert settings['horizon_years']==50 and settings.get('cash_flow_timing',.5)==.5, 'shipped projection changed: expand raw coverage'
    cases=[('base',{},settings.get('cash_flow_timing',.5),12*settings['horizon_years'],False),('before_premium',{'lapse':dict(basis['lapse'],on_due_date='before_premium')},.5,120,False),('timing_start',{},0.,120,False),('timing_end',{},1.,120,False),('horizon',{},.25,120,True),('maturity',{'maturity_age':100},.5,600,False),('table',{'cash_values':{'pct_of_face':{'by_policy_year':[.02,.05,.1,.2,.4,.6,.8,1.],'interpolate':True}}},.5,120,False)]
    import yaml
    for name,changes,tau,months,horizon in cases:
        b=copy.deepcopy(basis); b.update(changes)
        if horizon: b['lapse_at_horizon']=True
        expected={r['id']:project(r,b,bp,nf,nfpath,months,tau,horizon) for r in records}
        if name=='base':
            assert any(s['opening_reserve']<0 for _,s in expected.values()), 'negative opening reserve boundary missing'
        # Relocation preserves raw paths; expectations above read original YAML paths.
        b['mortality']['table']=str((bp.parent/b['mortality']['table']).resolve())
        p=scratch/f'{name}.yaml'; p.write_text(yaml.safe_dump(b))
        for method in ['pv_cash_flows','cash_value']:
            reserve=scratch/'reserve.yaml'; reserve.write_text(f'method: {method}\n')
            projection=scratch/'projection.yaml'
            projection.write_text(f'valuation_date: 2026-01-31\nhorizon_years: {months//12}\ntime_step: monthly\ncash_flow_timing: {tau}\nlines_of_business:\n  - name: whole_life\n    product: whole_life\n    inforce: {model}/modelpoints_wl.csv\n    inforce_layout: {model}/inforce/actuarigo_standard.yaml\n    assumptions: {p}\n')
            out=scratch/f'{name}_{method}'
            subprocess.run(engine(str(model),['go','run','./cmd/actuarigo','-projection',str(projection),'-reserves',str(reserve),'-out',str(out),'-detail','all']),cwd=root,check=True,stdout=subprocess.DEVNULL)
            validate(out/'whole_life',expected,months,method=='cash_value')
            if name=='base' and method=='pv_cash_flows':
                for filename,column in [('policy_summary.csv','opening_reserve'),(f'{records[0]["id"]}_cashflows.csv','reserve_eom')]:
                    fpath=out/'whole_life'/filename; original=fpath.read_text(); changed=read(fpath)
                    changed[0][column]=float(changed[0][column])+1
                    with open(fpath,'w') as f:
                        writer=csv.DictWriter(f,fieldnames=list(changed[0])); writer.writeheader(); writer.writerows(changed)
                    try: validate(out/'whole_life',expected,months)
                    except AssertionError: print(f'PASS rejected actual PV {column} mutation')
                    else: raise AssertionError(f'PV {column} mutation escaped')
                    finally: fpath.write_text(original)
            print(f'PASS whole life {name} {method}: all 12 raw records, {months} months')
    # Actual output mutations: fail finite, completeness and reserve comparisons.
    target=out/'whole_life'; file=target/'policy_summary.csv'; original=file.read_text()
    rows=read(file); fields=list(rows[0])
    for label,mutate in [('reserve',lambda rs:rs[0].update(opening_reserve=float(rs[0]['opening_reserve'])+1)),('finite',lambda rs:rs[0].update(opening_reserve='nan')),('missing',lambda rs:rs.pop()),('empty',lambda rs:rs.clear())]:
        changed=copy.deepcopy(rows); mutate(changed)
        with open(file,'w') as f:
            writer=csv.DictWriter(f,fieldnames=fields); writer.writeheader(); writer.writerows(changed)
        try: validate(target,expected,months,True)
        except (AssertionError,KeyError,ValueError): print(f'PASS rejected actual {label} output mutation')
        else: raise AssertionError(f'{label} mutation escaped')
        finally: file.write_text(original)
    detail=target/f'{records[0]["id"]}_cashflows.csv'; original=detail.read_text(); changed=read(detail)
    changed[0]['reserve_eom']=float(changed[0]['reserve_eom'])+1
    with open(detail,'w') as f:
        writer=csv.DictWriter(f,fieldnames=list(changed[0])); writer.writeheader(); writer.writerows(changed)
    try: validate(target,expected,months,True)
    except AssertionError: print('PASS rejected actual monthly reserve mutation')
    else: raise AssertionError('monthly reserve mutation escaped')
    finally: detail.write_text(original)

if __name__=='__main__': main()
