"""Raw-input net premium arithmetic shared by VM-20 and legacy reserve checks.

Amounts are per policy. Inputs must be computed from source mortality, premium and
benefit files; engine output columns are never inputs to this module.
"""
import math


def present_value(cashflows, survival, interest, start=0, due=True):
    """Direct prospective sum from policy year ``start`` (zero based).

    ``survival[j]`` is the conditional probability of reaching year j from
    issue; ``cashflows[j]`` is a year j amount. Due amounts occur at the start
    of the year, other amounts at its end.
    """
    if not math.isfinite(interest) or interest <= -1:
        raise ValueError("invalid valuation interest")
    if len(survival) < len(cashflows) + 1 or not 0 <= start < len(survival):
        raise ValueError("invalid survival series or valuation year")
    if survival[start] <= 0:
        raise ValueError("zero survival at valuation")
    shift = 0 if due else 1
    total = math.fsum(
        cashflows[j] * survival[j] / survival[start]
        / (1 + interest) ** (j - start + shift)
        for j in range(start, len(cashflows))
    )
    if not math.isfinite(total):
        raise ValueError("nonfinite prospective value")
    return total


def level_net_premium(benefit_costs, premium_units, survival, interest,
                      allowance=0.0):
    """Issue net premium solving PV(premium) = PV(benefits) + allowance."""
    annuity = present_value(premium_units, survival, interest)
    if annuity <= 0:
        raise ValueError("nonpositive premium annuity")
    result = (present_value(benefit_costs, survival, interest, due=False)
              + allowance) / annuity
    if not math.isfinite(result):
        raise ValueError("nonfinite net premium")
    return result


def prospective_reserve(benefit_costs, premium_units, survival, interest,
                        net_premium, year):
    """Direct future benefit less future net premium sum at a year opening."""
    return (present_value(benefit_costs, survival, interest, year, due=False)
            - net_premium * present_value(premium_units, survival, interest,
                                          year, due=True))


def crvm_annual(q, benefit, gross, interest, cap_q,
                maturity_benefit=0.0, death_factor=1.0):
    """Direct CRVM prospective values for a level face and annual premiums.

    ``q`` and ``benefit`` are policy-year arrays, ``gross`` is the sum of
    contract premiums within each year, and ``cap_q`` is the valuation table
    reissued at age one year older. Benefit excludes pure endowment.
    Returns terminal reserves and annual net premiums, indexed from year 0.
    """
    n = len(q)
    if not n or len(benefit) != n or len(gross) != n:
        raise ValueError("inconsistent CRVM inputs")
    v = 1 / (1 + interest)
    surv = [1.0]
    for rate in q:
        if not math.isfinite(rate) or not 0 <= rate <= 1:
            raise ValueError("invalid valuation mortality")
        surv.append(surv[-1] * (1 - rate))
    def pvb(t):
        if surv[t] == 0:
            return 0.0
        return (math.fsum(surv[j] / surv[t] * q[j] * benefit[j]
                          * death_factor * v ** (j - t + 1)
                          for j in range(t, n))
                + surv[n] / surv[t] * maturity_benefit * v ** (n - t))
    weights = [float(x > 0) for x in gross]
    if sum(weights[1:]) == 0:
        return [max(0., pvb(t)) for t in range(n + 1)], [0.] * n
    ann = math.fsum(surv[j] * weights[j] * v ** j for j in range(n))
    b0 = pvb(0)
    first_death = q[0] * benefit[0] * death_factor * v
    a = (b0 - first_death) / (ann - weights[0])
    renewal = benefit[1:min(n, 10)]
    mean_renewal = math.fsum(renewal) / len(renewal)
    cap_surv, cap_benefits, cap_ann = 1., 0., 0.
    for j, rate in enumerate(cap_q):
        if j < 19:
            cap_ann += cap_surv * v ** j
        cap_benefits += cap_surv * rate * death_factor * v ** (j + 1)
        cap_surv *= 1 - rate
    cap = mean_renewal * cap_benefits / cap_ann
    allowance = max(0., min(a, cap) - first_death)
    beta = (b0 + allowance) / ann
    net = [beta * w - (allowance if j == 0 else 0.) for j, w in enumerate(weights)]
    reserves = []
    for t in range(n + 1):
        prem = math.fsum(surv[j] / surv[t] * net[j] * v ** (j - t)
                         for j in range(t, n)) if surv[t] else 0.
        reserves.append(max(0., pvb(t) - prem))
    return reserves, net
