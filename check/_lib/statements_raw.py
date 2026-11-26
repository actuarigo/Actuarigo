"""Independent monthly NIER statements and simplified current tax from raw liability paths.

This is the illustrative flat tax in financials/statements.go, not a statutory
reserve tax method or deferred tax. The caller supplies raw projected flows and
prospective reserves; engine statement columns are comparison data only.
"""
import math


def prospective(rows, annual_rate, tau):
    """Direct future outgo less premium at each boundary, without recursion."""
    assert math.isfinite(annual_rate) and annual_rate > -1
    amounts = []
    for row in rows:
        v = row['death_benefits'] + row['surrenders'] + row.get('annuitization_av', 0) + row.get('annuity_payments', 0) + row['expenses'] + row['commissions'] - row['premiums']
        assert math.isfinite(v)
        amounts.append(v)
    return [sum(value * (1 + annual_rate) ** (-(j + tau - k) / 12)
                for j, value in enumerate(amounts) if j >= k)
            for k in range(len(rows) + 1)]


def statements(rows, reserves, *, nier=.05, rate=.21, factor=.9281, surplus=1000000):
    """One unreinsured, nonparticipating line, NIER and simplified current tax."""
    assert len(reserves) == len(rows) + 1 and all(math.isfinite(x) for x in reserves)
    assert all(math.isfinite(x) for x in (nier, rate, factor, surplus))
    assets = reserves[0] + surplus
    result = [dict(assets=assets, net_reserves=reserves[0], reserves=reserves[0],
                   gross_reserves=reserves[0], total_liabilities=reserves[0],
                   capital_and_surplus=surplus, tax_reserves=factor * reserves[0])]
    i = (1 + nier) ** (1 / 12) - 1
    mid = (1 + nier) ** (.5 / 12) - 1
    for t, row in enumerate(rows):
        p, d, s, e, c = (row[k] for k in ('premiums','death_benefits','surrenders','expenses','commissions'))
        a = row.get('annuitization_av', 0) + row.get('annuity_payments', 0)
        flow = p - d - s - a - e - c
        movement = reserves[t+1] - reserves[t]
        inv = reserves[t] * i + flow * mid
        pretax = flow + inv - movement
        taxable = pretax + (1 - factor) * movement
        tax = rate * taxable
        assets += flow + inv - tax
        want = dict(premiums=p, death_benefits=d, surrenders=s, expenses=e,
                    commissions=c, annuitization_benefits=a,
                    investment_income=inv, increase_in_reserves=movement,
                    pretax_income=pretax, taxable_income=taxable, income_tax=tax,
                    net_income=pretax-tax, assets=assets, net_reserves=reserves[t+1],
                    reserves=reserves[t+1], gross_reserves=reserves[t+1],
                    total_liabilities=reserves[t+1], tax_reserves=factor*reserves[t+1],
                    capital_and_surplus=assets-reserves[t+1])
        assert all(math.isfinite(v) for v in want.values())
        result.append(want)
    return result

def participating(rows, reserves, opening_accum, *, nier=.05, rate=.21, factor=.9281, surplus=1000000):
    """Raw participating statements; reserves include accumulation payouts."""
    assert len(reserves)==len(rows)+1
    assert all(math.isfinite(x) for x in reserves) and math.isfinite(opening_accum)
    assets=reserves[0]+surplus
    carried=reserves[0]-opening_accum
    result=[dict(assets=assets,reserves=carried,net_reserves=carried,gross_reserves=carried,
                 dividend_accumulations=opening_accum,total_liabilities=reserves[0],
                 tax_reserves=factor*carried,capital_and_surplus=surplus)]
    monthly=(1+nier)**(1/12)-1; mid=(1+nier)**(.5/12)-1
    for t,row in enumerate(rows):
        acc=row['accumulations_eom']; next_carried=reserves[t+1]-acc
        p=row['premiums']+row['premium_reductions']
        d=row['death_benefits']-row['_acc_death']-row['post_mortem_dividends']
        s=row['surrenders']-row['accumulation_payouts']+row['_acc_death']
        div=(row['dividends_cash']+row['premium_reductions']+row['dividends_to_accumulation']+
             row['accumulation_interest']+row['post_mortem_dividends'])
        flow=row['net_cash_flow']
        inv=reserves[t]*monthly+flow*mid
        movement=next_carried-carried
        pretax=p+inv-div-d-s-row['expenses']-row['commissions']-movement
        taxable=pretax+(1-factor)*movement; tax=rate*taxable
        assets+=flow+inv-tax
        want=dict(premiums=p,death_benefits=d,surrenders=s,expenses=row['expenses'],
                  commissions=row['commissions'],policyholder_dividends=div,
                  terminal_dividends=row['terminal_dividends'],investment_income=inv,
                  increase_in_reserves=movement,pretax_income=pretax,taxable_income=taxable,
                  income_tax=tax,net_income=pretax-tax,assets=assets,reserves=next_carried,
                  net_reserves=next_carried,gross_reserves=next_carried,
                  dividend_accumulations=acc,total_liabilities=reserves[t+1],
                  tax_reserves=factor*next_carried,capital_and_surplus=assets-reserves[t+1])
        assert all(math.isfinite(v) for v in want.values())
        result.append(want); carried=next_carried
    return result
