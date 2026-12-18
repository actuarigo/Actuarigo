#!/usr/bin/env python3
"""Compare an actual shipped VM-20 period replay on the given DR, SR and SET.

Usage: python3 compare_reporting.py PATH_TO_COPY_OF_VM20_FIXTURE
Reads the 2026-01-31 temporary close made by the engine. The original fixture
uses a material ULSG guarantee. Replay variants set run_set false or elect
ub/ulsg non-material, on separate copies of the fixture.
"""
import csv
import datetime as dt
import sys
from decimal import Decimal, ROUND_HALF_DOWN, ROUND_HALF_UP
from pathlib import Path

import yaml

import rebuild as r

fixture = Path(sys.argv[1])
res = fixture / "closes/2026-01-31.tmp"


def scalars(stem):
    path = res / "results" / f"us_stat__vm20.{stem}.scalars.yaml"
    return {item["owner"]: item["value"] for item in yaml.safe_load(path.read_text())["scalars"]}


tb=r.Tables()
term=fixture/'../../us_stat'
raw=yaml.safe_load((term/'fixture_vm20_assumptions.yaml').read_text())['post_level_term']
tb.art_age=raw['guaranteed_art_premium_per_1000']['start_age']
tb.art=raw['guaranteed_art_premium_per_1000']['rates']
tb.art_fee=raw['guaranteed_art_policy_fee_annual']
yields={int(a['year']): min(Decimal(a['moodys_12m']),Decimal(a['moodys_36m'])) for a in r.rows(term/'moodys_june30.csv')}
for j,(weight,base) in enumerate(zip(map(Decimal,['.50','.45','.35']),map(Decimal,['.035','.035','.0325']))):
    for yr in range(2020, max(yields)+2):
        if yr>2020:
            y=yields[yr-1]
            rounded=tb.round(Decimal('.03')+weight*(min(y,Decimal('.09'))-Decimal('.03'))+weight/2*max(Decimal(0),y-Decimal('.09')), ROUND_HALF_DOWN)
            if abs(rounded-base)>=Decimal('.005'): base=rounded
        tb.rate[yr,j]=float(base),float(tb.round(min(base+Decimal('.015'),base*Decimal('1.25')),ROUND_HALF_UP))
term_dpa={}
for rec in r.rows(term/'fixture_vm20_term.csv'):
    obj=r.Term(rec,tb,False)
    k=r.elapsed(rec,dt.date(2026,1,31))
    op=obj.at(k,{})
    term_dpa[rec['id']]=op['due_deferred']*float(rec['policy_count'])
print('Independent term opening deferred premium asset by record:', term_dpa, file=sys.stderr)
actual=list(r.rows(res/'vm20_reserves.csv'))
out=[]
for group,key in [('tb/term','term'),('ub/ulsg','ulsg')]:
    id_=group.replace('/','__')
    block=group.split('/')[0]
    detp=res/'results'/f'us_stat__vm20.det_ok__unit-{id_}.scalars.yaml'
    det=yaml.safe_load(detp.read_text())
    set_found=yaml.safe_load((res/'results'/f'us_stat__vm20.set_ok__unit-{id_}.scalars.yaml').read_text())['scalars']
    set_pass=any(a['name']=='vm20.set_ok.pass' and a['value']==1 for a in set_found)
    # The branch and its actual required-solve gates come from the engine.
    det_actual=any(a['name']=='vm20.det_ok.pass' and a['value']==1 for a in det['scalars'])
    assert not det_actual
    if key=='term': obj=object.__new__(r.Term)
    else: obj=object.__new__(r.ULSG)
    if det['scalars'] and key=='ulsg':
        # The eligible variant isolates the disclosed CSO gross/net comparison.
        tb.coi={(int(a['issue_age']),int(a['policy_year'])):float(a['rate'])/1000
                for a in r.rows(term/'../ul_guaranteed_coi.csv')}
        tb.ul_per_1000=[.08]*5+[.05]
        ul=list(r.rows(term/'fixture_vm20_ulsg.csv'))
        close=dt.date(2026,1,31)
        det_expected=r.det_result([r.ULSG(a,tb,False) for a in ul],
                                  [r.elapsed(a,close) for a in ul],
                                  [float(a['policy_count']) for a in ul],
                                  {'material':'0','set_pass':'1'},{})
        de={a['name']:a['value'] for a in det['scalars']}
        out.append((group,'direct','DET gross',det_expected['det_gross'],de['vm20.det_ok.gross']))
        out.append((group,'direct','DET net CSO',det_expected['det_net'],de['vm20.det_ok']))
        out.append((group,'direct','DET disclosed CSO pass',int(det_expected['det_net']<=det_expected['det_gross']),de['vm20.det_ok.pass']))
    else:
        det_expected=r.det_result([obj],[],[],{'material':'1','set_pass':str(int(set_pass))},{})
        out.append((group,'direct','DET eligibility',int(det_expected['det_pass']),int(det_actual)))
    print(group, 'DET', det_expected, 'engine pass:', det_actual, 'given SET pass:', set_pass, file=sys.stderr)
    policies=[a for a in actual if a['group']==group]
    for side in ('direct','net'):
        gross=side=='direct'
        suff='_gross' if gross else ''
        dr=scalars(f'dr_max{suff}__unit-{id_}')[block]
        sr=scalars(f'sr_max{suff}__unit-{id_}').get(block)
        npr_col='npr_pre_reinsurance' if gross else 'minimum_npr'
        allocated_col='allocated_excess_pre_reinsurance' if gross else 'allocated_excess'
        reserve_col='reserve_pre_reinsurance' if gross else 'reserve'
        npr_total=sum(float(a[npr_col]) for a in policies)
        dpa=sum(term_dpa.values()) if key=='term' else 0.
        expected=r.minimum_result(key,{'dr':str(dr),'sr':str(sr) if sr is not None else '', 'set_pass':str(int(set_pass))},det_expected,npr_total,dpa)
        actual_min=scalars(f'minimum{suff}')[group]
        print(group, side, 'given DR/SR/NPR:', dr, sr, npr_total, 'DPA:', dpa, file=sys.stderr)
        out.append((group,side,'minimum',expected['minimum'],actual_min))
        out.append((group,side,'excess',expected['excess'],sum(float(a[allocated_col]) for a in policies)))
        for a in policies:
            px=float(a[npr_col]); exc=expected['excess']*px/npr_total
            out += [(group,side,a['policy']+' allocation',exc,float(a[allocated_col])),
                    (group,side,a['policy']+' combined',px+exc,float(a[reserve_col]))]
writer = csv.writer(sys.stdout, lineterminator="\n")
writer.writerow(("replay", "group", "basis", "field", "rebuilt", "engine", "ties"))
success = True
for group, side, name, want, got in out:
    ties = abs(want-got) <= max(.01, max(abs(want), abs(got))*1e-6)
    success &= ties
    writer.writerow((fixture.name, group, side, name, want, got, ties))
sys.exit(0 if success else 1)
