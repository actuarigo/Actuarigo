"""Independent shipped BASE term projection, default SNFL and prospective reserves.

Usage: python3 check/independent_term.py ROOT [MODEL]
Expected values read raw inputs only. Engine output is comparison data only.
"""
import math
import subprocess
from pathlib import Path
from _lib.model import paths, engine
from _lib.scratch import mkdtemp
from _lib.term_raw import load, rows, project

TOL=1e-6


def compare(want, got, label):
    actual=float(got)
    assert math.isfinite(actual), f'{label}: nonfinite {got}'
    assert math.isfinite(want), f'{label}: nonfinite oracle'
    err=abs(want-actual)/max(1.,abs(want))
    assert err<=TOL, f'{label}: expected {want:.12g}, got {actual:.12g}, relative error {err:.3g}'


def main():
    root,model=paths(); model=Path(model); tmp=Path(mkdtemp(prefix='term_raw_'))
    basis=load(model/'liability_assumptions_term.yaml'); nf=load(model/'nonforfeiture/preneed_us_snfl.yaml')
    records=rows(model/'modelpoints_term.csv'); ids=[r['id'] for r in records]
    assert len(ids)==len(set(ids)), 'duplicate input IDs'
    negative=False; positive_cv=False; checks=0; mutation_proved=False
    for name,tau,months,horizon,method in [('base',.5,600,False,'pv_cash_flows'),('start',0.,24,False,'pv_cash_flows'),('end',1.,24,False,'pv_cash_flows'),('horizon',.25,24,True,'pv_cash_flows'),('cash_value',.75,600,False,'cash_value')]:
        d=tmp/name; d.mkdir()
        source=(model/'liability_assumptions_term.yaml').read_text().replace('../tables/',str(Path(root)/'tables')+'/')
        (d/'basis.yaml').write_text(source+ ('\nlapse_at_horizon: true\n' if horizon else ''))
        (d/'reserves.yaml').write_text(f'method: {method}\n')
        p=d/'projection.yaml'; p.write_text(f'''valuation_date: 2026-01-31
horizon_years: {months//12}
time_step: monthly
cash_flow_timing: {tau}
lines_of_business:
  - name: term
    product: term
    inforce: {model}/modelpoints_term.csv
    inforce_layout: {model}/inforce/actuarigo_standard.yaml
    assumptions: {d}/basis.yaml
''')
        cmd=engine(str(model),['go','run','./cmd/actuarigo','-projection',str(p),'-reserves',str(d/'reserves.yaml'),'-out',str(d/'out'),'-detail','all'])
        subprocess.run(cmd,cwd=root,check=True,capture_output=True)
        out=d/'out/term'; summaries=rows(out/'policy_summary.csv')
        assert len(summaries)==len(ids) and {r['id'] for r in summaries}==set(ids), 'summary record completeness'
        summaries={r['id']:r for r in summaries}
        for mp in records:
            raw,summary,reserves=project(mp,basis,nf,root,model,months,tau,horizon)
            detail=rows(out/f'{mp["id"]}_cashflows.csv'); assert len(detail)==months
            for t,(expected,actual) in enumerate(zip(raw,detail)):
                assert int(actual['month'])==t+1, f'{mp["id"]} month sequence'
                for k,want in expected.items():
                    if k.startswith('_'): continue
                    compare(want,actual[k],f'{name}/{mp["id"]}/{t+1}/{k}'); checks+=1
                want=reserves[t] if method=='pv_cash_flows' else expected['cash_value_inforce_eom']
                compare(want,actual['reserve_eom'],f'{name}/{mp["id"]}/{t+1}/reserve_eom'); checks+=1
            if not mutation_proved:
                # Mutate an actual engine detail reserve, then re-read and compare
                # against the raw prospective sum used by the live gate.
                import csv
                path=out/f'{mp["id"]}_cashflows.csv'
                saved=path.read_text(); fieldnames=list(detail[0])
                detail[0]['reserve_eom']=str(float(detail[0]['reserve_eom'])+max(100.,abs(reserves[0])*.01))
                with path.open('w',newline='') as f:
                    writer=csv.DictWriter(f,fieldnames=fieldnames); writer.writeheader(); writer.writerows(detail)
                try:
                    compare(reserves[0],rows(path)[0]['reserve_eom'],'actual reserve output mutation')
                except AssertionError: mutation_proved=True
                finally: path.write_text(saved)
                assert mutation_proved, 'actual reserve mutation accepted'
            if method=='cash_value': summary['opening_reserve']=summary['opening_cash_value_total']
            for k,want in summary.items():
                compare(want,summaries[mp['id']][k],f'{name}/{mp["id"]}/{k}'); checks+=1
            negative|=method=='pv_cash_flows' and summary['opening_reserve']<0
            positive_cv|=any(r['cash_value_per_policy_eom']>0 for r in raw)
        print(f'PASS term {name}: {len(records)} shipped records, {months} months, {method}')
    assert negative, 'negative reserve boundary not exercised'
    assert positive_cv, 'nonzero default SNFL coverage missing'
    # Comparison mutations exercise the same gate as actual reserve comparisons.
    for bad in (101.,float('nan')):
        try: compare(100.,bad,'reserve mutation')
        except AssertionError: pass
        else: raise AssertionError('reserve mutation accepted')
    print(f'PASS term: {checks} raw-input comparisons; reserve and NaN mutations rejected')


if __name__=='__main__':
    try: main()
    except (AssertionError,KeyError,ValueError) as exc:
        print(f'FAIL term: {exc}')
        raise SystemExit(1)
