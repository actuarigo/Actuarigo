"""Independent annual-cap ratchet reference by convolution in log-account space.

Round each log increment to the nearest point on a uniform, fine lattice.
Integrate its probabilities directly from the normal CDF, including floor and
cap atoms, then convolve the entire distribution. There is no account-grid
compression or moment matching. FFT only accelerates ordinary convolution.
"""
import math
import numpy as np


def ratchet_distributions(cap, rf, vol, horizon, first_year=1., spot=1., bins=8192):
    spacing = math.log1p(cap)/bins

    def kernel(years, current):
        if not vol:
            credit = min(max(current*(1+rf)**years-1, 0), cap)
            out = np.zeros(bins+1)
            out[round(math.log1p(credit)/spacing)] = 1
            return out
        sd = vol*math.sqrt(years)
        drift = math.log(current)+(math.log1p(rf)-vol*vol/2)*years
        # Interior bin edges; the end bins include the two contractual atoms.
        cdf = np.fromiter((.5*math.erfc(-(spacing*(i+.5)-drift)/sd/math.sqrt(2))
                           for i in range(bins)), float, bins)
        return np.diff(np.concatenate(([0.], cdf, [1.])))

    annual = kernel(1., 1.)
    distribution = kernel(first_year, spot)
    result = []
    for year in range(1, horizon+1):
        if year > 1:
            length = len(distribution)+len(annual)-1
            size = 1 << (length-1).bit_length()
            distribution = np.fft.irfft(np.fft.rfft(distribution,size)*
                                         np.fft.rfft(annual,size),size)[:length]
            distribution = np.maximum(distribution, 0.)
            distribution /= distribution.sum()
        result.append((np.exp(spacing*np.arange(len(distribution))), distribution))
    return result


def account_call(distribution, av, strike):
    growth, probabilities = distribution
    return float(np.dot(np.maximum(av*growth-strike, 0.), probabilities))


def reserve(c, distributions, mortality, current_election=True):
    """Direct expected benefits, AG35 accumulation and AG33 election maximum.

    No fees/withdrawals. The account itself has no minimum; contractual minimum
    benefits supply nonlinear strikes and test the full account distribution.
    """
    from .ag35 import annuity, valuation_annuity
    k, av, mcv = c['k'], c['av'], c['mcv']
    best = max(av*(1-c['charge_now']),mcv)
    if c.get('current_rates_if_better'):
        best = max(best,.93*av)
    if current_election:
        best = max(best, valuation_annuity(c, mortality))
    alive, deaths = 1.,0.
    for j, distribution in enumerate(distributions,1):
        t = j-k%12/12
        age = c.get('issue_age',65)+k//12+j
        minimum = mcv*(1+c['minimum_rate'])**t
        db_floor = max(av,minimum)
        db_excess = account_call(distribution,av,max(av,minimum))
        dt = 1-k%12/12 if j==1 else 1.
        q = mortality.get(age-1,1.)
        die = 1-(1-q)**dt
        deaths += alive*die*(db_floor/(1+c['ia'])**t+db_excess/(1+c['rf'])**t)
        alive *= 1-die
        factor = 1-c['charges'][j-1]
        cv_floor = max(factor*av,minimum)
        cv_excess = factor*account_call(distribution,av,max(av,minimum/factor)) if factor else 0.
        best = max(best,deaths+alive*(cv_floor/(1+c['ic'])**t+cv_excess/(1+c['rf'])**t))
        if c.get('purchase_rate') is not None and alive>0 and age<=max(mortality):
            ratio = annuity(mortality,age,c['ia'])/annuity(mortality,age,c['purchase_rate'])
            ann = ratio*(av/(1+c['ia'])**t+account_call(distribution,av,av)/(1+c['rf'])**t)
            best = max(best,deaths+alive*ann)
    return best
