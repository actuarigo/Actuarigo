import sys, pathlib, csv, yaml
p=pathlib.Path(sys.argv[1])
p.mkdir(exist_ok=True)
def write(n,t):
 f=p/n
 f.parent.mkdir(exist_ok=True,parents=True)
 f.write_text(t)
def save(n,d):
 write(n,yaml.safe_dump(d,sort_keys=False))
write('entities.yaml','format_version: 1\nentities: [{name: life_co, year_end: 12-31}]\n')
names=['level','increasing','guaranteed']
save('blocks.yaml',dict(format_version=1,blocks=[dict(name=n,entity='life_co',fungibility='pooled',lines=[n]) for n in names]))
save('projection.yaml',dict(valuation_date='2026-01-31',horizon_years=1,time_step='monthly',cash_flow_timing=.5,valuations=[dict(name='ifrs17',file='valuations/ifrs17.yaml')],structure=dict(entities='entities.yaml',blocks='blocks.yaml'),lines_of_business=[dict(name=n,product='ul',inforce=f'{n}.csv',inforce_layout=f'{n}_layout.yaml',assumptions=f'{n}.yaml') for n in names]))
fields='id plan_code sex issue_age issue_date face policy_count premium_mode pay_years modal_premium account_value credited_rate db_option loan_balance loan_rate premiums_paid'.split()
for n in names: save(f'{n}_layout.yaml',dict(name='UL audit',file=dict(type='delimited',delimiter=',',header=True),fields={k:dict(column=k,**({'date_format':'YYYY-MM-DD'} if k=='issue_date' else {})) for k in fields}))
dates=['2026-01-31','2026-04-30','2026-07-31']
for date,rate in zip(dates,[.03,.04,.05]):
 save(f'market/{date}.yaml',dict(format_version=1,valuation_date=date,curves=[dict(name='risk_free',values={'1m':rate,'1y':rate})]))
save('valuations/ifrs17.yaml',dict(format_version=1,basis='ifrs17',first_valuation_date=dates[0],horizon_years=1,closes='closes',settings=dict(current_curve='risk_free',ra_mortality_shock=.25),at_close={d:dict(market=f'../market/{d}.yaml') for d in dates}))
write('mort.csv','sex,issue_age,policy_year,rate\nM,40,1,0.12\nM,41,1,0.12\n')
write('coi.csv','issue_age,policy_year,rate\n40,1,0\n41,1,0\n')
write('surrender.csv','issue_age,policy_year,rate\n40,1,200\n41,1,200\n')
for n, av, option, loan, prem in zip(names,[6000,6000,0],['A','B','A'],[0,3000,0],[300,300,0]):
 write(f'{n}.csv',','.join(fields)+'\n'+','.join(map(str,[n,'AUD','M',40,"2026-01-01",10000,100,'monthly',2,prem,av,0,option,loan,0,6500 if av else 0]))+'\n')
 ul=dict(crediting=dict(guarantee_months=12,stub=dict(rate=0),issue=dict(rate=0),renewal=dict(rate=0)),coi=dict(table='coi.csv'),corridor='none',maturity_age=41,surrender_charge_per_1000=dict(table='surrender.csv'),charges=dict(premium_load_by_policy_year=[.25],policy_fee_monthly=10))
 if n=='guaranteed':
  ul['secondary_guarantees']=[dict(name='floor',kind='specified_premium',to_age=42,specified_premium_annual=0,catch_up='allowed')]
 save(f'{n}.yaml',dict(format_version=2,discount_rate=.03,mortality=dict(table='mort.csv'),lapse=dict(rates_by_policy_year=[.12]),expenses=dict(items=[dict(name='Maintenance',counts_as='maintenance',charged_on='per_policy',rate=12),dict(name='Acquisition',counts_as='acquisition',charged_on='per_policy',rate=25)]),policy_loans=dict(charged_rate=0,credited_rate_on_collateral=0),universal_life=ul))
