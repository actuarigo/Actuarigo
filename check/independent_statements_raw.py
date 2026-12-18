"""Raw-input monthly statements and simplified current income tax.

Preserves nine synthetic nonparticipating whole-life NIER, coinsurance, cash
portfolio and tax cases. Extends raw expectations to every shipped preneed,
term, FDA, UL and participating whole-life record over 600 months. A 240-month
term line funds the shipped eight-holding rated bond portfolio, including
purchases, sales and the tax debit after monthly trades. All expected flows,
opening/monthly prospective reserves and asset trades derive from raw input
records and independent helpers; engine files are comparison data only.

Limits: this is simplified flat current tax, with immediate loss credits;
there is no deferred tax, DAC tax, carryforward, modco, loans or riders in
these statement cases. Annual statement rows are not compared here. Passing
this check is not a vetting of a valuation basis.
"""
import csv
import json
import math
import os
from pathlib import Path
import subprocess
import sys

from _lib.model import engine, paths
from _lib.scratch import mkdtemp
from _lib.tables import decrement_dicts
from _lib.traditional import fixture, project, write_fixture


def table(path, group="ALL"):
    with open(path) as f:
        rows = [r for r in csv.DictReader(f) if r.get("group", r.get("line")) == group]
    if not rows:
        raise AssertionError(f"no {group} rows: {path}")
    return rows


def validate_months(rows, start, label):
    assert [int(r["month"]) for r in rows] == list(range(start, 121)), f"{label}: duplicate/missing/reordered months"


def validate_summaries(rows):
    required = {"sensitivity", "line", "scenario", "end_capital_and_surplus", "end_capital_and_surplus_delta"}
    assert all(required <= r.keys() for r in rows), "missing sensitivity summary columns"
    keys = [(r["sensitivity"], r["line"], r["scenario"]) for r in rows]
    assert len(keys) == 2 and set(keys) == {("base", "ALL", ""), ("nier_down", "ALL", "")}, "duplicate/missing/unexpected sensitivity summary keys"


def reject_mutation(check, label):
    try:
        check()
    except (AssertionError, ValueError, KeyError):
        return
    raise AssertionError(f"{label} escaped output gate")


def compare(got, want, label):
    actual = float(got)
    assert math.isfinite(actual) and math.isfinite(want), f"nonfinite {label}"
    assert abs(actual-want) <= 2e-5+2e-10*abs(want), f"{label}: {actual} expected {want}"


def expected(raw, cfg, nier=.05):
    """Cash conservation plus independent reserve movement; all inputs are raw."""
    share = cfg.get("share", 0)
    # PV treaty reserve excludes the cedant's expenses and commissions.
    credits = [share*sum((r["death_benefits"]+r["surrenders"]-r["premiums"])
                        *1.04**(-(j+.5-k)/12)
                        for j, r in enumerate(raw["rows"]) if j >= k)
               for k in range(len(raw["rows"])+1)]
    reserve = raw["opening_reserve"]-credits[0]
    assets = reserve + 1000000
    result = [{"assets": assets, "net_reserves": reserve, "reserves": reserve,
               "gross_reserves": raw["opening_reserve"],
               "ceded_reserve_credit": credits[0],
               "total_liabilities": reserve, "capital_and_surplus": 1000000,
               **({"tax_reserves": reserve*cfg["factor"]} if cfg["rate"] else {})}]
    for month, (row, gross_res) in enumerate(zip(raw["rows"], raw["monthly_reserves"]), 1):
        p, d, s, e, c = (row[k] for k in ("premiums", "death_benefits", "surrenders", "expenses", "commissions"))
        netp, ben = p*(1-share), (d+s)*(1-share)
        flow = netp-ben-e-c
        end = gross_res-credits[month]
        movement = end-reserve
        inv = ((assets-1)*((1.03)**(1/12)-1) if cfg.get("portfolio") else
               reserve*((1+nier)**(1/12)-1)+flow*((1+nier)**(.5/12)-1))
        pre = flow+inv-movement
        taxable = pre+(1-cfg["factor"])*movement
        tax = cfg["rate"]*taxable
        assets += flow+inv-tax
        want = dict(premiums=p, death_benefits=d, surrenders=s, expenses=e, commissions=c,
                    ceded_premiums=p*share, ceded_death_benefits=d*share,
                    ceded_surrenders=s*share, net_premiums=netp, net_benefits=ben,
                    investment_income=inv, increase_in_reserves=movement, pretax_income=pre,
                    assets=assets, net_reserves=end, reserves=end, gross_reserves=gross_res,
                    ceded_reserve_credit=credits[month], total_liabilities=end,
                    capital_and_surplus=assets-end)
        if cfg["rate"]:
            want.update(taxable_income=taxable, income_tax=tax, net_income=pre-tax,
                        tax_reserves=end*cfg["factor"])
        if cfg.get("portfolio"):
            want["cash"] = assets-1
        result.append(want)
        reserve = end
    return result


def main():
    root, model = paths()
    configs = json.loads(Path(model, "audit_statements/cases.json").read_text())
    cases = [c for c in fixture() if c["product"] == "whole_life"][:1]
    assert len(cases) == 1, "missing whole life case"
    raw = project(cases[0], months=120)
    assert len(raw["rows"]) == len(raw["monthly_reserves"]) == 120
    tmp = Path(mkdtemp(prefix="raw-statements-"))
    projection = Path(write_fixture(root, str(tmp), cases=cases, months=120))
    checks = 0
    losses = 0
    ends = {}
    actuals = {}

    def same(got, want, label):
        nonlocal checks
        compare(got, want, label)
        checks += 1

    def run(proj, fin, out, extra=()):
        cmd = engine(model, ["go", "run", "./cmd/actuarigo", "-projection", str(proj),
                            "-financials", str(fin), "-nonforfeiture", "none", "-out", str(out),
                            "-workers", "1", *extra])
        p = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
        assert p.returncode == 0, p.stdout+p.stderr

    for cfg in configs:
        name = cfg["name"]
        folder = tmp/name
        folder.mkdir()
        proj = projection
        if cfg.get("share"):
            import yaml
            data = yaml.safe_load(projection.read_text())
            treaty = folder/"reinsurance.yaml"
            treaty.write_text("format_version: 2\ntreaties:\n  - name: coins\n    form: coinsurance\n    quota_share: 0.4\n    allowance_pct_of_premium_by_policy_year: []\n")
            for line in data["lines_of_business"]:
                line["reinsurance"] = str(treaty)
            proj = folder/"projection.yaml"
            proj.write_text(yaml.safe_dump(data))
        fin = folder/"financials.yaml"
        body = "format_version: 2\nnier: 0.05\ninitial_surplus: 1000000\n"
        portfolio_args = ()
        if cfg.get("portfolio"):
            # One static bond and cash at 3%, held to maturity: a portfolio of one class (the
            # holdings in Actuarigo's own columns) and a strategy that holds, listed in a
            # projection over the run's (the model's asset portfolios, TD1c).
            holdings = folder/"holdings.csv"
            holdings.write_text("asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\nSTATIC,fixed,1,1,1,0,2,2050-01-31,,\n")
            (folder/"portfolio.yaml").write_text("format_version: 3\ndefaults: {method: haircut}\n")
            (folder/"class.yaml").write_text("format_version: 3\ninvestment_expense: 0\ndefaults: {rate: 0}\n")
            (folder/"strategy.yaml").write_text("format_version: 3\nkind: none\ncash: {rate: 0.03}\n")
            with_assets = folder/"projection_assets.yaml"
            # The leaf carries its own dates: a run reads none from a file it extends.
            base = yaml.safe_load(Path(proj).read_text())
            dates = "".join(f"{k}: {base[k]}\n" for k in ("valuation_date", "horizon_years", "time_step", "cash_flow_timing") if k in base)
            with_assets.write_text(f"extends: {proj}\n{dates}asset_portfolios:\n  - name: static\n    assumptions: {folder/'portfolio.yaml'}\n"
                                   f"    classes:\n      - {{name: static, file: {holdings}, layout: builtin:legacy_holdings, assumptions: {folder/'class.yaml'}}}\n"
                                   f"asset_strategies:\n  - {{name: cash, file: {folder/'strategy.yaml'}}}\n")
            proj = with_assets
            portfolio_args = ("-strategy", "cash")
            body = "format_version: 3\ninitial_surplus: 1000000\ninvestment_income: asset_portfolio\n"
        if cfg.get("blank"):
            body += "tax: {rate: , tax_reserve_factor: }\n"
        elif name != "untaxed" and name != "cash_untaxed":
            factor = "" if cfg.get("omit_factor") else f", tax_reserve_factor: {cfg['factor']}"
            body += f"tax: {{rate: {cfg['rate']}{factor}}}\n"
        fin.write_text(body)
        out = folder/"out"
        extra = ()
        if name == "tax_9281":
            stressfin = folder/"stress_fin.yaml"
            stressfin.write_text(body.replace("nier: 0.05", "nier: 0.03"))
            sensitivity = folder/"sens.yaml"
            sensitivity.write_text(f"format_version: 2\nsensitivities:\n  - name: nier_down\n    financials: {stressfin}\n")
            extra = ("-sensitivities", str(sensitivity))
        run(proj, fin, out, extra + portfolio_args)
        want = expected(raw, cfg)
        income = table(out/"income_statement_monthly.csv")
        balance = table(out/"balance_sheet_monthly.csv")
        assert len(income) == 120 and len(balance) == 121
        actuals[name] = (income, balance)
        income_keys = {"premiums", "death_benefits", "surrenders", "expenses", "commissions",
                       "ceded_premiums", "ceded_death_benefits", "ceded_surrenders", "net_premiums",
                       "net_benefits", "investment_income", "increase_in_reserves", "pretax_income"}
        balance_keys = {"assets", "net_reserves", "reserves", "gross_reserves", "ceded_reserve_credit",
                        "total_liabilities", "capital_and_surplus"}
        if cfg["rate"]:
            income_keys |= {"taxable_income", "income_tax", "net_income"}
            balance_keys.add("tax_reserves")
        if cfg.get("portfolio"):
            balance_keys.add("cash")
        for filename, rows, keys, start in (("income", income, income_keys, 1),
                                            ("balance", balance, balance_keys, 0)):
            validate_months(rows, start, name)
            assert keys <= rows[0].keys(), f"{name}/{filename}: missing {keys-rows[0].keys()}"
            for r in rows:
                month = int(r["month"])
                for key in keys:
                    if month == 0 and key == "cash":
                        value = want[month]["assets"]-1
                    else:
                        value = want[month][key]
                    same(r[key], value, f"{name}/{filename}/{month}/{key}")
                if not cfg["rate"]:
                    assert "income_tax" not in r and "tax_reserves" not in r
        losses += sum(w.get("income_tax", 0)<0 for w in want)
        ends[name] = want
        if extra:
            stress = expected(raw, cfg, nier=.03)
            stress_rows = table(out/"sensitivities/nier_down/balance_sheet_monthly.csv")
            validate_months(stress_rows, 0, "stress balance")
            assert "capital_and_surplus" in stress_rows[0], "missing stress surplus column"
            for r, w in zip(stress_rows, stress):
                same(r["capital_and_surplus"], w["capital_and_surplus"], "stress surplus")
            summaries = table(out/"sensitivity_summary.csv")
            validate_summaries(summaries)
            base_row = next(r for r in summaries if r["sensitivity"] == "base")
            reject_mutation(lambda: validate_summaries([dict(base_row), dict(base_row)]), "duplicate base/missing stress")
            reject_mutation(lambda: validate_summaries([dict(base_row)]), "missing stress")
            misaligned = [dict(r) for r in stress_rows]
            misaligned[1]["month"] = misaligned[0]["month"]
            reject_mutation(lambda: validate_months(misaligned, 0, "mutated stress"), "misaligned stress months")
            reordered = [dict(r) for r in stress_rows]
            reordered[1], reordered[2] = reordered[2], reordered[1]
            reject_mutation(lambda: validate_months(reordered, 0, "mutated stress"), "reordered stress months")
            for r in summaries:
                target = stress if r["sensitivity"] == "nier_down" else want
                same(r["end_capital_and_surplus"], target[-1]["capital_and_surplus"], "sensitivity value")
                if r["sensitivity"] == "nier_down":
                    same(r["end_capital_and_surplus_delta"], target[-1]["capital_and_surplus"]-want[-1]["capital_and_surplus"], "sensitivity delta")
                else:
                    assert r["end_capital_and_surplus_delta"] == "", "base delta should be blank"
        print(f"PASS raw statements {name}: 120 months", flush=True)
    assert actuals["untaxed"] == actuals["blank"] == actuals["explicit_zero"], "blank/zero tax changed actual outputs"
    assert losses > 0, "no tax loss credits exercised"
    assert ends["cash_taxed"][1]["investment_income"] == ends["cash_untaxed"][1]["investment_income"]
    assert ends["cash_taxed"][2]["investment_income"] != ends["cash_untaxed"][2]["investment_income"]
    for corrupted in (100.1, float("nan"), float("inf")):
        try:
            compare(corrupted, 100., "deliberate mutation")
        except AssertionError:
            pass
        else:
            raise AssertionError("corrupt output escaped comparison gate")
    empty = tmp/"empty.csv"
    empty.write_text("group,month,assets\n")
    try:
        table(empty)
    except AssertionError:
        pass
    else:
        raise AssertionError("empty output escaped row gate")
    assert checks > 1000 and len(configs) == 9
    print(f"PASS raw statements: {len(configs)} cases, {checks} comparisons, {losses} loss credits")


# Shipped-record extension. Raw product projections are read from existing oracles.
import csv
import math
from pathlib import Path
import subprocess
import sys
import yaml
from _lib import fda_raw, term_raw, ul_raw, preneed_raw, par_raw, whole_life_raw, statements_raw
from _lib.asset_projection_raw import converted, rebuild as rebuild_assets
from _lib.model import engine, paths


def shipped_read(path):
    with open(path, newline='') as f:
        reader=csv.DictReader(f)
        assert reader.fieldnames and len(reader.fieldnames)==len(set(reader.fieldnames))
        rows=list(reader)
    assert rows and len({r['id'] for r in rows})==len(rows)
    return rows


def shipped_check(rows, expected, keys, start):
    assert len(rows)==len(expected)-start
    assert [int(r['month']) for r in rows]==list(range(start,len(expected)))
    assert all(set(keys)<=set(r) for r in rows)
    n=0; worst=0.
    for got,want in zip(rows,expected[start:]):
        for k in keys:
            a=float(got[k]); b=want[k]
            assert math.isfinite(a) and math.isfinite(b), (k,a,b)
            err=abs(a-b)/max(1.,abs(b)); worst=max(worst,err)
            assert abs(a-b)<=2e-5+2e-10*abs(b), (k,got['month'],a,b,err)
            n+=1
    return n,worst


def shipped_main():
    root,model=paths(); root=Path(root); model=Path(model)
    tmp=Path(mkdtemp(prefix='raw-shipped-statements-'))
    months=600; fda_raw.configure(str(root)); ul_raw.configure(str(root),str(model))
    fda_raw.N=months; ul_raw.N=months; par_raw.N=months
    par_raw.configure(str(root),str(model))
    cases=[('wl_par','modelpoints_wl_par.csv','inforce/actuarigo_par.yaml','liability_assumptions_wl_par.yaml'),
           ('preneed','modelpoints.csv','inforce/actuarigo_standard.yaml','liability_assumptions.yaml'),
           ('term','modelpoints_term.csv','inforce/actuarigo_standard.yaml','liability_assumptions_term.yaml'),
           ('fda','modelpoints_fda.csv','inforce/actuarigo_fda.yaml','liability_assumptions_fda.yaml'),
           ('ul','modelpoints_ul.csv','inforce/actuarigo_ul.yaml','liability_assumptions_ul.yaml')]
    SCEN=(str(model/'interest_scenarios.yaml'),1)
    total=0; worst=0.; records=0
    for name,filename,layout,basisname in cases:
        pts=shipped_read(model/filename); records+=len(pts)
        if name=='wl_par':
            nonpar_path=model/'liability_assumptions_wl.yaml'
            wb=whole_life_raw.load(nonpar_path); nfpath=model/'nonforfeiture/preneed_us_snfl.yaml'
            nf=whole_life_raw.load(nfpath)
            par_rows=[]; opening_accum=0.
            for mp in pts:
                base,summ=whole_life_raw.project(mp,wb,nonpar_path,nf,nfpath,months,.5)
                issue=par_raw.effective_issue(par_raw.dt.date.fromisoformat(mp['issue_date']),par_raw.VAL)
                dur=par_raw.months_between(issue,par_raw.VAL+par_raw.dt.timedelta(days=1))
                for t,row in enumerate(base):
                    k=dur+t; step=par_raw.STEP[mp['premium_mode']]
                    due=(k==0 if step==0 else k<int(mp['pay_years'])*12 and k%step==0)
                    row['premium_due']='Y' if due else 'N'
                    row['expenses']=row['maintenance_expenses']+row['premium_expenses']+row['acquisition_expenses']
                    row['discount_factor_mid']=1.05**(-(t+.5)/12)
                _, pr, _=par_raw.project(par_raw.base_basis(),mp,base,summ['opening_cash_value_total']/float(mp['policy_count']))
                par_rows.append(pr)
                opening_accum+=float(mp['policy_count'])*float(mp['dividend_accumulations'] or 0)
            combined=[]
            for t in range(months):
                combined.append({k:sum(r[t][k] for r in par_rows) for k in ('premiums','death_benefits','surrenders','expenses','commissions','net_cash_flow','premium_reductions','dividends_cash','dividends_to_accumulation','accumulation_interest','post_mortem_dividends','accumulation_payouts','accumulations_eom','terminal_dividends','_acc_death')})
            reserves=[sum(-sum(r[j]['net_cash_flow']*1.05**(-(j+.5-t)/12) for j in range(t,months)) for r in par_rows) for t in range(months+1)]
            expected=statements_raw.participating(combined,reserves,opening_accum)
        elif name=='preneed':
            basis=preneed_raw.read_yaml(model/basisname)
            nfpath=model/'nonforfeiture/preneed_us_snfl.yaml'; nf=preneed_raw.read_yaml(nfpath)
            mortality_path=(model/basis['mortality']['table']).resolve()
            mortality={(r['sex'],int(r['issue_age'])):r for r in decrement_dicts(mortality_path)}
            projected=[preneed_raw.project(mp,basis,nf,nfpath,preneed_raw.dt.date(2026,1,31),mortality,months,.5,False) for mp in pts]
            raws=[x[0] for x in projected]
            reserves=[sum(x[1][t] for x in projected) for t in range(months+1)]
        elif name=='term':
            basis=term_raw.load(model/basisname); nf=term_raw.load(model/'nonforfeiture/preneed_us_snfl.yaml')
            projected=[term_raw.project(mp,basis,nf,str(root),str(model),months=months) for mp in pts]
            raws=[x[0] for x in projected]; reserves=[sum(x[1]['opening_reserve'] if t==0 else x[2][t-1] for x in projected) for t in range(months+1)]
            for r in raws:
                for x in r: x['expenses']=x['maintenance_expenses']+x['premium_expenses']+x['acquisition_expenses']
        elif name=='fda':
            basis=fda_raw.load_fixture_basis(model/basisname,SCEN); projected=[fda_raw.project(basis,mp) for mp in pts]
            raws=[x[1] for x in projected]
            cells=[fda_raw.reserve_values('pv_cash_flows',basis,mp,rows,summary) for mp,(_,rows,summary) in zip(pts,projected)]
            reserves=[sum(opening if t==0 else monthly[t-1] for opening,monthly in cells) for t in range(months+1)]
        else:
            basis=ul_raw.load_fixture_basis(model/basisname,SCEN); projected=[ul_raw.project(basis,mp) for mp in pts]
            raws=[x[1] for x in projected]
            cells=[ul_raw.prospective_reserves(basis,rows) for rows in raws]
            reserves=[sum(v[t] for v in cells) for t in range(months+1)]
        if name!='wl_par':
            combined=[]
            keys=('premiums','death_benefits','surrenders','expenses','commissions')
            for t in range(months):
                combined.append({k:sum(r[t][k] for r in raws) for k in keys} |
                            {'annuitization_av':sum(r[t].get('annuitization_av',0) for r in raws)})
            expected=statements_raw.statements(combined,reserves)
        pp=tmp/f'{name}.yaml'
        # the FDA and UL lines' rates: the projection's (a product file names none)
        scen={'scenarios':{'interest':SCEN[0],'run':SCEN[1]}} if name in ('fda','ul') else {}
        pp.write_text(yaml.safe_dump({'valuation_date':'2026-01-31','horizon_years':months//12,
            'time_step':'monthly','cash_flow_timing':.5,**scen,
            'lines_of_business':[{'name':name,'product':'whole_life' if name=='wl_par' else name,'inforce':str(model/filename),
                'inforce_layout':str(model/layout),'assumptions':str(model/basisname),
                'reserve_method':'pv_cash_flows'}]}))
        fin=tmp/f'{name}_financials.yaml'; fin.write_text('format_version: 2\nnier: 0.05\ninitial_surplus: 1000000\ntax: {rate: 0.21, tax_reserve_factor: 0.9281}\n')
        out=tmp/f'{name}_out'
        cmd=engine(str(model),['go','run','./cmd/actuarigo','-projection',str(pp),'-financials',str(fin),
                    '-nonforfeiture',str(model/'nonforfeiture/preneed_us_snfl.yaml'),'-out',str(out),'-workers','1'])
        p=subprocess.run(cmd,cwd=root,capture_output=True,text=True)
        assert p.returncode==0, p.stdout+p.stderr
        for f,keys,start in [('income_statement_monthly.csv',('premiums','death_benefits','surrenders','expenses','commissions','investment_income','increase_in_reserves','pretax_income','taxable_income','income_tax','net_income','annuitization_benefits'),1),
                             ('balance_sheet_monthly.csv',('assets','net_reserves','reserves','gross_reserves','total_liabilities','capital_and_surplus','tax_reserves'),0)]:
            if name=='wl_par':
                keys=tuple(k for k in keys if k!='annuitization_benefits') + (('policyholder_dividends','terminal_dividends') if start else ('dividend_accumulations',))
            with open(out/f) as stream: got=[r for r in csv.DictReader(stream) if r['group']=='ALL']
            n,err=shipped_check(got,expected,keys,start); total+=n; worst=max(worst,err)
            if name=='term' and f=='income_statement_monthly.csv':
                def rejects(mutated,label):
                    try: shipped_check(mutated,expected,keys,start)
                    except (AssertionError,ValueError): return
                    raise AssertionError('mutation survived '+label)
                changed=[dict(r) for r in got]; changed[0]['premiums']=str(float(changed[0]['premiums'])+100)
                rejects(changed,'changed amount')
                nonfinite=[dict(r) for r in got]; nonfinite[0]['premiums']='NaN'
                rejects(nonfinite,'NaN')
                rejects(got[1:],'missing row')
                rejects([got[0]]+got,'duplicate row')
                print('PASS shipped statement probes: amount, NaN, missing, duplicate')
        print(f'PASS {name}: {len(pts)} actual records, {months} statement months')
    print(f'PASS shipped statements: {records} records, {total} comparisons, worst {worst:.2e}')



def trading_main():
    """Real eight-holding trading portfolio funded by the raw shipped term line."""
    root,model=paths(); root=Path(root); model=Path(model)
    tmp=Path(mkdtemp(prefix='raw-trading-statements-'))
    months=240; rate=.21; factor=.9281; surplus=500000.
    pts=shipped_read(model/'modelpoints_term.csv')
    basis=term_raw.load(model/'liability_assumptions_term.yaml')
    nf=term_raw.load(model/'nonforfeiture/preneed_us_snfl.yaml')
    projected=[term_raw.project(mp,basis,nf,str(root),str(model),months=months) for mp in pts]
    reserves=[sum(x[1]['opening_reserve'] if t==0 else x[2][t-1] for x in projected) for t in range(months+1)]
    rows=[{k:sum((r[t]['maintenance_expenses']+r[t]['premium_expenses']+r[t]['acquisition_expenses']) if k=='expenses' else r[t][k] for r,_,_ in projected)
           for k in ('premiums','death_benefits','surrenders','expenses','commissions')} for t in range(months)]
    liab=[r['premiums']-r['death_benefits']-r['surrenders']-r['expenses']-r['commissions'] for r in rows]
    movements=[reserves[t+1]-reserves[t] for t in range(months)]
    # The trading asset model: actuarigo upgrade's conversion of the old single asset file
    # assets/assets_trading.yaml (TD1c), its portfolio and strategy.
    asset_model=model/'asset_models/trading.yaml'; portfolio,strategy='asset_inforce_rated','assets_trading'
    asset=converted(str(asset_model),portfolio,strategy)
    fin=tmp/'financials.yaml'
    fin.write_text(f'format_version: 3\ninvestment_income: asset_portfolio\ninitial_surplus: 500000\ntax: {{rate: {rate}, tax_reserve_factor: {factor}}}\n')
    def tax_cash(t,r):
        return -rate*(liab[t]-factor*movements[t]+r['net_investment_income']+r['realized_gains'])
    asset_rows,trades,_,_=rebuild_assets(str(fin),asset=asset,liability_flows=liab,opening_reserve=reserves[0],scenario=2,month_end_cash_flow=tax_cash)
    assert len(asset_rows)==months and any(t['kind']=='buy' for t in trades) and any(t['kind']=='sell' for t in trades)
    expected=[dict(assets=reserves[0]+surplus,reserves=reserves[0],net_reserves=reserves[0],
                   gross_reserves=reserves[0],total_liabilities=reserves[0],capital_and_surplus=surplus,
                   tax_reserves=factor*reserves[0])]
    for t,(r,a) in enumerate(zip(rows,asset_rows)):
        movement=movements[t]; inv=a['net_investment_income']; gain=a['realized_gains']
        pretax=liab[t]+inv+gain-movement
        taxable=pretax+(1-factor)*movement; tax=rate*taxable
        assets=a['book_value_eom']+a['accrued_eom']+a['cash_eom']
        expected.append(dict(**r,investment_income=inv,realized_gains=gain,
            increase_in_reserves=movement,pretax_income=pretax,taxable_income=taxable,
            income_tax=tax,net_income=pretax-tax,assets=assets,reserves=reserves[t+1],
            net_reserves=reserves[t+1],gross_reserves=reserves[t+1],total_liabilities=reserves[t+1],
            capital_and_surplus=assets-reserves[t+1],tax_reserves=factor*reserves[t+1],
            bonds_book=a['book_value_eom'],accrued_interest=a['accrued_eom'],
            cash=max(a['cash_eom'],0),borrowings=max(-a['cash_eom'],0)))
    pp=tmp/'projection.yaml'
    pp.write_text(yaml.safe_dump({'valuation_date':'2026-01-31','horizon_years':months//12,
        'time_step':'monthly','cash_flow_timing':.5,
        'extends':str(asset_model),'scenarios':{'run':2},
        'lines_of_business':[{'name':'term','product':'term','inforce':str(model/'modelpoints_term.csv'),
            'inforce_layout':str(model/'inforce/actuarigo_standard.yaml'),
            'assumptions':str(model/'liability_assumptions_term.yaml'),'reserve_method':'pv_cash_flows'}]}))
    out=tmp/'out'; cmd=engine(str(model),['go','run','./cmd/actuarigo','-projection',str(pp),
        '-financials',str(fin),'-portfolios',portfolio,'-strategy',strategy,'-nonforfeiture',str(model/'nonforfeiture/preneed_us_snfl.yaml'),
        '-out',str(out),'-workers','1'])
    run=subprocess.run(cmd,cwd=root,capture_output=True,text=True)
    assert run.returncode==0,run.stdout+run.stderr
    folder=out/'scenario_2' if (out/'scenario_2').exists() else out
    n=0; worst=0.
    for f,keys,start in [('income_statement_monthly.csv',('premiums','death_benefits','surrenders','expenses','commissions','investment_income','realized_gains','increase_in_reserves','pretax_income','taxable_income','income_tax','net_income'),1),
                         ('balance_sheet_monthly.csv',('assets','net_reserves','reserves','gross_reserves','total_liabilities','capital_and_surplus','tax_reserves'),0)]:
        with open(folder/f) as stream: got=[r for r in csv.DictReader(stream) if r['group']=='ALL']
        count,err=shipped_check(got,expected,keys,start); n+=count; worst=max(worst,err)
        if f=='balance_sheet_monthly.csv':
            count,err=shipped_check(got[1:],expected,('bonds_book','accrued_interest','cash','borrowings'),1); n+=count; worst=max(worst,err)
    with open(folder/'asset_trades.csv') as stream: actual=list(csv.DictReader(stream))
    assert len(actual)==len(trades), ('trade count',len(actual),len(trades))
    for got,want in zip(actual,trades):
        for key in ('month','kind','holding','template','reason'):
            assert str(got[key])==str(want[key]), (key,got[key],want[key])
        for key in ('par','price','book_value','accrued_interest','proceeds','realized_gain','costs'):
            a=float(got[key]); b=want[key]
            assert math.isfinite(a) and math.isfinite(b)
            assert abs(a-b)<=2e-5+2e-10*abs(b),(key,a,b)
            worst=max(worst,abs(a-b)/max(1.,abs(b)));n+=1
    counts={k:sum(t['kind']==k for t in trades) for k in ('buy','sell')}
    print(f'PASS raw trading statements: 8 initial bonds, {counts}, {n} comparisons, worst {worst:.2e}')

if __name__ == "__main__":
    try:
        main()
        shipped_main()
        trading_main()
    except (AssertionError, ValueError, KeyError, OSError) as exc:
        sys.exit(f"FAIL raw statements: {exc}")
