"""Gated raw traditional projections and direct prospective reserves.

Usage: python3 check/independent_traditional.py ROOT [MODEL]. Dedicated synthetic
inputs are copied/generated for each fresh CLI run; MODEL outputs never feed the oracle.
"""
import csv
import math
import os
from pathlib import Path
import subprocess
import sys
from _lib.model import paths, engine
from _lib.scratch import mkdtemp
from _lib.traditional import fixture, project, write_fixture


def compare(want, have, label):
    if not math.isfinite(want) or not math.isfinite(have) or abs(want-have)>1e-6+1e-8*abs(want):
        raise AssertionError(f'{label}: want {want:.12g}, got {have:.12g}')


def main():
    root, model=paths(); cases=fixture(root); count=0
    tmp=Path(mkdtemp())
    for tau,months,horizon,method in [(.0,120,False,'pv_cash_flows'),(.5,120,False,'pv_cash_flows'),(1.,120,False,'pv_cash_flows'),(.25,24,True,'pv_cash_flows'),(.75,120,False,'cash_value')]:
        d=tmp/f'{tau}_{months}_{method}'
        p=write_fixture(root,d,cases,tau=tau,months=months,horizon=horizon,method=method)
        cmd=engine(model,['go','run','./cmd/actuarigo','-projection',p,'-reserves',str(d/'reserves.yaml'),'-nonforfeiture','none','-financials','none','-seriatim','-detail','all','-workers','1','-out',str(d/'out')])
        run=subprocess.run(cmd,cwd=root,capture_output=True,text=True)
        if run.returncode: raise RuntimeError(run.stdout+run.stderr)
        for c in cases:
            out=d/'out'/c['id']
            got=list(csv.DictReader((out/f'{c["id"]}_cashflows.csv').open()))
            summary=next(csv.DictReader((out/'policy_summary.csv').open()))
            raw=project(c,tau=tau,months=months,horizon=horizon)
            assert len(got)==months
            for t,(r,g) in enumerate(zip(raw['rows'],got)):
                for k,w in r.items():
                    if k.startswith('_') or k == 'net_commissions': continue
                    compare(w,float(g[k]),f'{c["id"]} t={t} {k}'); count+=1
                w=raw['monthly_reserves'][t] if method=='pv_cash_flows' else r['cash_value_inforce_eom']
                compare(w,float(g['reserve_eom']),f'{c["id"]} t={t} reserve'); count+=1
            for k,w in raw['summary'].items():
                compare(w,float(summary[k]),f'{c["id"]} {k}'); count+=1
            opening=raw['opening_reserve'] if method=='pv_cash_flows' else raw['summary']['opening_cash_value_total']
            if opening is not None:
                compare(opening,float(summary['opening_reserve']),f'{c["id"]} opening reserve'); count+=1
        print(f'PASS traditional tau={tau} months={months} horizon={horizon} {method}')
    # Failure path checks exercise the same numerical gate used above.
    for bad in (100.01,float('nan'),float('inf')):
        try: compare(100.,bad,'deliberate output mutation')
        except AssertionError: pass
        else: raise AssertionError('mutation escaped gate')
    for bad in (float('nan'),float('inf'),float('-inf')):
        try: compare(bad,100.,'deliberate expected-value mutation')
        except AssertionError: pass
        else: raise AssertionError('nonfinite expected value escaped gate')
    assert project(next(c for c in cases if c['id']=='wl_monthly'))['opening_reserve']<0
    # Economically meaningful mutations: changing cash timing or truncating the
    # remaining term must fail the reserve gate, not merely a forged scalar.
    c=next(c for c in cases if c['id']=='wl_annual')
    correct=project(c)['opening_reserve']
    negative=project(next(c for c in cases if c['id']=='wl_monthly'))['opening_reserve']
    for expected,mutated in ((correct,project(c,tau=1.)['opening_reserve']),
                             (correct,project(c,months=24)['opening_reserve']),
                             (negative,max(0.,negative))):
        try: compare(expected,mutated,'timing/horizon/zero-floor mutation')
        except AssertionError: pass
        else: raise AssertionError('economic mutation escaped gate')
    print(f'PASS traditional {count} numerical comparisons; amount/NaN/Inf mutations rejected')


if __name__=='__main__':
    try: main()
    except (AssertionError,RuntimeError,KeyError) as e:
        print(f'FAIL traditional: {e}'); sys.exit(1)
