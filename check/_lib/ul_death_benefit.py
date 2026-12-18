"""Independent annual option B death benefit and guaranteed COI for Model 585."""


def increasing_benefit(face, fund, corridor_factor):
    return max(face + max(fund, 0), corridor_factor * fund)


def increasing_fund(available, opening_fund, q, interest, face, corridor_factor):
    grown = available * (1 + interest)
    # At q = 1 the charge is the whole face: the formula's limit.
    fund = grown - q * face
    corridor_death = corridor_factor * opening_fund
    if corridor_factor > 1 and corridor_death > increasing_benefit(face, fund, 1):
        # Balance the cost of insurance against the net amount at risk on
        # the corridor benefit using the fund after charges and interest
        # (at q = 1 that charge is not taken: the fund after interest).
        if q >= 1:
            return min(fund, grown)
        return min(fund, (grown - q * corridor_death) / (1 - q))
    return fund
