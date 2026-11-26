"""The in-force date rule, from the dates alone (pending notes 39 and 42).

An in-force issue date is effective on the 1st of its issue month; the valuation date is its last
moment, so a record issued on it is in force and snapped too (SPEC_42). A record issued after it is a
new issue and keeps its date. Durations count from the effective issue date. The
in-force record is as at the valuation date: whatever fell due in a policy month that began on or
before the valuation date is in it, and whatever falls due later, the projection start included,
is projected. The engine's rule (SPEC_28, SPEC_39), recomputed here, not read.
"""

import datetime as dt


def effective_issue(issue, valuation):
    """The date a record's policy months count from: the 1st of its issue month, but a new issue's own."""
    if issue > valuation:
        return issue
    return issue.replace(day=1)


def completed_months(a, b):
    """Whole months from a to b."""
    return (b.year - a.year) * 12 + b.month - a.month - (b.day < a.day)


def duration_months(issue, valuation):
    """The policy months completed at the projection start, the day after the valuation date."""
    return completed_months(effective_issue(issue, valuation), valuation + dt.timedelta(days=1))


def paid_months(issue, valuation):
    """The policy months (from 0, the issue month) that began on or before the valuation date:
    their premiums, payments and anniversaries are in the record. 0 for a new issue (after the
    valuation date); at least 1 for a record issued on or before it."""
    if issue > valuation:
        return 0
    return completed_months(effective_issue(issue, valuation), valuation) + 1


def face_months(issue, valuation):
    """The policy months from the one the record's face is in force in (the valuation date's, policy
    month paid_months - 1; a new issue's, its issue month) to projection month 1's: 1 at a month-end
    valuation, 0 at a mid-month one and for a new issue."""
    paid = paid_months(issue, valuation)
    return duration_months(issue, valuation) - (paid - 1) if paid > 0 else 0


def face_at_start(mp, valuation):
    """A record's face in projection month 1 (per policy), its face growing monthly at face_growth
    (compound) from the month it is in force in."""
    g = float(mp["face_growth"] or 0)
    return float(mp["face"]) * (1 + g) ** (face_months(dt.date.fromisoformat(mp["issue_date"]), valuation) / 12)
