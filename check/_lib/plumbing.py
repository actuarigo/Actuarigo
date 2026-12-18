"""Plumbing the independent checks share: no formula lives here.

clear_gone zeroes the engine's per-policy columns from the month no policy is
in force. months_between is whole months from one date to another, a month
short while the day of the month has not been reached. projection_scenarios is a
projection's interest rate scenario file and run, as its scenarios: block gives them
(a product file names none).
"""

# The engine reports no per-policy value once the policy has gone: from the
# first month no policy is in force at its start (below 1e-9, after some
# were), these are 0.
PER_POLICY = ("face", "rop_amount", "death_benefit_per_policy", "cash_value_per_policy_eom", "net_amount_at_risk", "corridor_binding",
              "wx_monthly", "commission_base_per_policy", "pua_cash_value_per_policy_eom")


def clear_gone(rows):
    seen = False
    for r in rows:
        n = r.get("inforce_bom", 0.0) + r.get("rpu_inforce_bom", 0.0) + r.get("certain_inforce_bom", 0.0)
        if n >= 1e-9:
            seen = True
        elif seen:
            for k in r:
                if k in PER_POLICY or (k.startswith("sg_") and k.endswith("_pass")) or k in ("av_exhausted", "holding_guarantee") or \
                        (k.startswith("shadow_") and k.endswith("_value_at_timing")):
                    r[k] = "" if k == "holding_guarantee" else 0.0
    return rows


def months_between(a, b):
    return (b.year - a.year) * 12 + b.month - a.month - (1 if b.day < a.day else 0)


def projection_scenarios(path):
    """The interest rate scenario layout (absolute) and the scenario number a projection file runs
    (its scenarios: block's interest and run, the first of a list), or None when it names none."""
    import os
    import yaml
    doc = yaml.safe_load(open(path)) or {}
    s = doc.get("scenarios") or {}
    if not s.get("interest"):
        return None
    run = str(s.get("run", 1)).split(",")[0].split("-")[0].strip()
    interest = s["interest"] if os.path.isabs(s["interest"]) else os.path.join(os.path.dirname(path), s["interest"])
    return interest, int(run)
