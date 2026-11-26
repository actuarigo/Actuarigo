"""Closed-form reference for a single annual capped-index term.

Written directly as benefit expectations under the risk-neutral lognormal law,
then AG35 Attachment 1 steps 2--4 and AG33 mortality integration. It never
imports engine code or its distribution discretization.
"""
import math


def call(spot, strike, years, rf, vol):
    df = (1+rf)**-years
    fwd = spot/df
    if strike <= 0:
        return df*(fwd-strike)
    if not vol:
        return df*max(fwd-strike, 0)
    sd = vol*math.sqrt(years)
    d1 = (math.log(fwd/strike)+sd*sd/2)/sd
    phi = lambda x: math.erfc(-x/math.sqrt(2))/2
    return df*(fwd*phi(d1)-strike*phi(d1-sd))


def annuity(q, age, rate):
    alive, result = 1., 0.
    for y in range(age, max(q)+1):
        result += alive/(1+rate)**(y-age)
        alive *= 1-q[y]
    return result


def valuation_annuity(c, mortality):
    """Immediate annual annuity-due election, only at issue/anniversaries."""
    k = c.get('k', 0)
    age = c.get('issue_age', 65)+k//12
    if c.get('purchase_rate') is None or k % 12 or age > max(mortality):
        return 0.
    return c['av']*annuity(mortality, age, c['ia'])/annuity(mortality, age, c['purchase_rate'])


def single_term(c, mortality=None):
    a, m, fee = c['av'], c['mcv'], c['fee']/12
    k = c.get('k', 0)
    months = 12-k % 12
    t = months/12
    rf, vol, cap = c['rf'], c['vol'], c['cap']
    df = (1+rf)**-t
    spot = 1+c.get('progress', 0)
    principal = max(a-(months-1)*fee, 0)
    floor = max(principal-fee, 0)
    minimum = m*(1+c['minimum_rate'])**t
    credit = (call(spot, 1, t, rf, vol)-call(spot, 1+cap, t, rf, vol))/df

    def asset_call(strike):
        if not principal:
            return 0.
        excess = (strike+fee)/principal-1
        if excess <= 0:
            return max(principal*(1+credit)-fee-strike, 0)
        if excess >= cap:
            return 0.
        return principal*(call(spot, 1+excess, t, rf, vol)-call(spot, 1+cap, t, rf, vol))/df

    # Integrate the actual contractual benefits, then subtract each benefit's
    # guaranteed floor to price its exactly hedging option.
    f = 1-c['charge_end']
    cv_floor = max(f*floor, minimum)
    cv_mean = f*asset_call(minimum/f)+minimum if f else minimum
    db_floor = max(floor, minimum)
    db_mean = asset_call(minimum)+minimum
    alive = (1-c['qx'])**t
    deaths = (1-alive)*(db_floor/(1+c['ia'])**t+(db_mean-db_floor)*df)
    values = {
        'cash_value': max(a*(1-c['charge_now']), m),
        'surrender': deaths+alive*(cv_floor/(1+c['ic'])**t+(cv_mean-cv_floor)*df),
    }
    if c.get('purchase_rate') is not None and alive>0 and c.get('issue_age',65)+k//12+1<=max(mortality):
        age = c.get('issue_age', 65)+k//12+1
        factor = annuity(mortality, age, c['ia'])/annuity(mortality, age, c['purchase_rate'])
        values['annuitization'] = deaths+alive*factor*(floor/(1+c['ia'])**t+(asset_call(0)-floor)*df)
    immediate = valuation_annuity(c, mortality)
    if immediate:
        values['annuitization'] = max(values.get('annuitization',0.), immediate)
    if c.get('current_rates_if_better'):
        values['expense_floor'] = a*.93
    binding = max(values, key=values.get)
    return dict(reserve=values[binding], binding=binding, benefits=values)


def one_reset_horizon(c):
    """One multi-year reset, with benefits before and after its maturity.

    No second reset falls in this horizon. Later fees shift the same option's
    strike; no account grid is used in this independent reference.
    """
    av, mcv, fee = c['av'], c['mcv'], c['fee']/12
    k, term = c['k'], c['term_months']
    expiry = (k//term+1)*term
    index_time = (expiry-k)/12
    index_df = (1+c['rf'])**-index_time
    spot = 1+c['progress']
    credit = (call(spot,1,index_time,c['rf'],c['vol'])-
              call(spot,1+c['cap'],index_time,c['rf'],c['vol']))/index_df
    principal = max(av-(expiry-k-1)*fee,0)
    best = max(av*(1-c['charge_now']),mcv)
    deaths, alive = 0., 1.
    for j in range(1,c['horizon']+1):
        month = (k//12+j)*12
        t = (month-k)/12
        floor = max(av-(month-k)*fee,0)
        minimum = mcv*(1+c['minimum_rate'])**t

        def asset_call(strike):
            if month<expiry:
                return max(floor-strike,0)
            cost = (month-expiry+1)*fee
            if not principal:
                return 0.
            excess = (strike+cost)/principal-1
            if excess<=0:
                return max(principal*(1+credit)-cost-strike,0)
            if excess>=c['cap']:
                return 0.
            return principal*(call(spot,1+excess,index_time,c['rf'],c['vol'])-
                              call(spot,1+c['cap'],index_time,c['rf'],c['vol']))/index_df

        db_floor = max(floor,minimum)
        db_mean = asset_call(minimum)+minimum
        dt = (12-k%12)/12 if j==1 else 1
        q = 1-(1-c['qx'])**dt
        deaths += alive*q*(db_floor/(1+c['ia'])**t+(db_mean-db_floor)/(1+c['rf'])**t)
        alive *= 1-q
        value = deaths+alive*(db_floor/(1+c['ic'])**t+(db_mean-db_floor)/(1+c['rf'])**t)
        best = max(best,value)
    return dict(reserve=best,binding='surrender')
