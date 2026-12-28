"""Prospective sums for the synthetic ACT-216 contracts."""

from datetime import date
from math import fsum


def month(date_):
    return 12 * date_.year + date_.month - 1


def calendar(index):
    return date(index // 12, index % 12 + 1, 1)


def monthly(annual):
    return 1 - (1 - annual) ** (1 / 12)


def discount(rate, months):
    return (1 + rate) ** (-months / 12)


def life_months(policy, first, months, assumptions, end):
    """Scheduled premium, beginning lives, deaths and ordinary surrenders."""
    q = monthly(assumptions["annual_mortality"])
    w = monthly(assumptions["annual_lapse"])
    survival = (1 - q) * (1 - w)
    issue = month(policy["issue_date"])
    seed = max(issue, assumptions["count_month"])
    for index in range(first, first + months):
        duration = index - issue
        live = policy["policy_count"] * survival ** (index - seed) if seed <= index < end else 0
        deaths = live * q
        lapses = (live - deaths) * w if index + 1 != end else 0
        pays = duration == 0 if policy.get("premium_mode") == "single" else duration < 12 * policy["pay_years"]
        premium = live * policy["modal_premium"] if pays else 0
        yield dict(month=index, duration=duration, lives=live, deaths=deaths, lapses=lapses,
                   survivors=live - deaths - lapses, premiums=premium)


def whole_life(policy, assumptions, first, months, on_maturity):
    face = policy["face"]
    end = month(policy["issue_date"]) + 12 * (assumptions["maturity_age"] - policy["issue_age"])
    terminal = assumptions["terminal_per_1000"] * face / 1000
    annual_dividend = assumptions["dividend_per_1000"] * face / 1000
    fractions = [0, *assumptions["cash_value_fractions"]]

    def cash_value(duration):
        year, elapsed = divmod(duration, 12)
        before, after = [fractions[min(y, len(fractions) - 1)] for y in (year, year + 1)]
        return face * (before + (after - before) * elapsed / 12)

    for t, row in enumerate(life_months(policy, first, months, assumptions, end)):
        duration = row["duration"]
        matures = row["month"] + 1 == end
        horizon_exit = (t == months - 1 and row["month"] + 1 < end
                        and assumptions.get("lapse_at_horizon", False))
        mid_cash = (cash_value(duration) + cash_value(duration + 1)) / 2
        contractual = row["lapses"] * mid_cash
        death = row["deaths"] * (face + terminal)
        maturity_terminal = row["survivors"] * terminal if matures and on_maturity else 0
        maturity = (row["survivors"] * face if matures else 0) + maturity_terminal
        dividend = row["survivors"] * annual_dividend if (duration + 1) % 12 == 0 else 0
        surrender_terminal = row["lapses"] * terminal
        horizon_terminal = row["survivors"] * terminal if horizon_exit else 0
        horizon_cash = row["survivors"] * cash_value(duration + 1) if horizon_exit else 0
        contingent = 0 if on_maturity else surrender_terminal
        horizon_contingent = 0 if on_maturity else horizon_terminal
        yield dict(**row, death=death, maturity=maturity, maturity_terminal=maturity_terminal,
                   contractual=contractual, surrender_terminal=surrender_terminal,
                   contingent=contingent, horizon_contingent=horizon_contingent,
                   horizon_cash=horizon_cash, horizon_terminal=horizon_terminal,
                   cash_dividend=dividend,
                   claims=death + dividend + contingent,
                   investment_component=contractual + surrender_terminal - contingent + maturity,
                   horizon_claims=horizon_contingent,
                   horizon_investment_component=horizon_cash + horizon_terminal - horizon_contingent)


def term(policy, assumptions, first, months):
    end = month(policy["issue_date"]) + policy["coverage_years"] * 12
    face = policy["face"]
    return [dict(row, claims=row["deaths"] * face, cu_future=row["lives"] * face)
            for row in life_months(policy, first, months, assumptions, end)]


def existing_business(policy, treaty, valuation):
    """Whether the policy is in force when the treaty takes effect: issued before
    the effective date or, for a treaty with no date, by the valuation date."""
    start = treaty.get("effective")
    return policy["issue_date"] < start if start else policy["issue_date"] <= valuation


def cession_share(policy, treaty, scope, valuation):
    """Share of the policy's death benefit the treaty cedes while it is in effect.

    Eligibility compares dates, with no backdating. A policy issued before the
    effective date is existing business, even in the same month, and one issued
    on or after it is new business. The answer is the same at every close. A
    treaty with no date divides them at the valuation date.
    """
    existing = existing_business(policy, treaty, valuation)
    eligible = {"all": True, "inforce_only": existing, "new_business_only": not existing}[scope]
    covered_face = max(0, policy["face"] - treaty["excess_of_retention"])
    return treaty["quota_share"] * covered_face / policy["face"] if eligible else 0


def coinsurance(policy, gross, valuation, treaty, rate, timing, scope="all"):
    """Treaty flows at the start, middle and end of each projection month.

    The transfer value is the prospective benefits less premiums net of
    allowance for the remaining gross term, times the contractual share.
    The allowance and settlement fee are flat on this fixture. Only business in
    force at the effective date has an inception settlement, even when it was
    issued in the same month. New business is ceded from issue without one.

    The initial premium is the share of the gross reserve at the start of the
    treaty's first month (projection/reinsurance.go, the settlement formulas).
    That is the reserve of the month-end before, held for the policies in force
    then, so it counts the lives carried into the month. A policy sold on the
    1st carries none in.
    start_month_value reports the value of such a policy's ceded flows instead.
    """
    first = month(valuation) + 1
    start, end = treaty.get("effective"), treaty.get("recapture_date")
    inception = max(first, month(start)) if start and start >= valuation else None
    covered_from = max(first, month(start)) if start else first
    covered_until = first if end and end <= valuation else month(end) if end else float("inf")
    share = cession_share(policy, treaty, scope, valuation)
    allowance = treaty["allowance_pct_of_premium_by_policy_year"][0]

    def reserve(at):
        return share * fsum((r["claims"] - (1 - allowance) * r["premiums"])
                            * discount(rate, r["month"] - at + timing)
                            for r in gross if r["month"] >= at)

    issued_before = month(policy["issue_date"]) < first
    carried_in = gross[0]["lives"] if issued_before else 0
    for row in gross:
        index = row["month"]
        active = share if max(covered_from, month(policy["issue_date"])) <= index < covered_until else 0
        initial = active and index == inception and existing_business(policy, treaty, valuation)
        final = active and index + 1 == covered_until
        yield dict(share=active, cu_future=active * row["cu_future"],
                   premiums=active * row["premiums"], claims=active * row["claims"],
                   allowance=active * row["premiums"] * allowance,
                   initial_premium=reserve(index) * carried_in / row["lives"] if initial else 0,
                   start_month_value=reserve(index) if initial and not carried_in else 0,
                   commission=treaty["initial_ceding_commission"] * row["lives"] if initial else 0,
                   recapture=reserve(index + 1) - treaty["recapture_fee"] * row["survivors"] if final else 0)
        carried_in = row["survivors"]


def total_paths(rows):
    return [{key: fsum(row[key] for row in records) for key in records[0]} for records in zip(*rows, strict=True)]
