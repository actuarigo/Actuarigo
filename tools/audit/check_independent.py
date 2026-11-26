"""The third leg of the audit checks: the engine's detail for each sample record against the repository's
independent recomputation, written apart from the engine, for the lines that have one reading the
starter's inputs.

Usage: python3 check_independent.py REPO_ROOT ENGINE [LINE ...]

Today that is the deferred annuity lines (us_fda, bm_myga), on check/_lib/fda_raw.py, the same sample
records as their workbooks. The recomputation has no maturity age, so a record is compared up to the month
before its maturity month; the workbook compares that month with the engine. Nothing is compared once every
policy has gone (the recomputation stops reporting rates then). The other lines' recomputations
(check/_lib/preneed_raw.py, whole_life_raw.py, term_raw.py, payout_raw.py) are built for their own test
models and do not read the starter's files; their lines are compared workbook against engine only.

Prints the largest difference by column; FAIL lines and exit 1 above the tolerance.
"""
import datetime as dt
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import deferred_annuity  # noqa: E402
from workbook import Book  # noqa: E402

LINES = ["us_fda", "bm_myga"]
TOL = 1e-6  # the engine's detail is written to 10 decimals
COLUMNS = ["inforce_bom", "deaths", "lapses", "annuitizations", "credited_rate", "wx_annual", "account_value_bom", "premiums",
           "partial_withdrawals", "death_benefits", "annuitization_av", "surrenders", "surrender_charges", "mva",
           "maintenance_expenses", "acquisition_expenses", "commissions_upfront", "commissions_trail", "net_cash_flow",
           "pv_net_cash_flow", "account_value_eom", "cash_value_per_policy_eom", "cash_value_inforce_eom"]


def raw_basis(raw, b, i, plan):
    """The line's inputs in the independent recomputation's form. It reads one rate path, so every tenor
    source of the line must name the same tenor."""
    y, exp, acq, comm, ct = i["y"], i["exp"], i["acq"], i["comm"], i["ct"]
    t, DYN = i["plan_terms"](plan), i["DYN"]
    used = {s[1] for s in (t["stub"], t["renewal"], t["issue"], DYN and DYN["market"], t["mva"] and t["mva"]["market"]) if s and s[2] != 0}
    assert len(used) <= 1, f"the recomputation reads one tenor; this line uses {used}"
    k = b.tenors.index(used.pop()) if used else 0
    rs = lambda s: ("rate", s[0]) if s[2] == 0 else ("tenor", s[2], s[3])
    r = raw.spda_basis()
    r.update(disc=y["discount_rate"], tau=b.TAU, infl=exp["inflation"], lapse=lambda p: t["lapse"], maint=exp["per_policy_annual"],
             maint_av=exp["pct_of_av"], acq_pp=acq["per_policy"], acq_fy=acq["pct_of_first_year_premium"],
             upfront=comm["upfront_pct_of_premium"], trail=comm["trail_pct_of_premium_by_policy_year"],
             upfront_av=comm["upfront_pct_of_av"], trail_av=comm["trail_pct_of_av_by_policy_year"],
             guarantee=t["guarantee"], stub=rs(t["stub"]), issue=rs(t["issue"]), renewal=rs(t["renewal"]), floor=t["floor"],
             ceiling=t["ceiling"], policy_fee=ct["policy_fee"], free=ct["free_withdrawal"], ann=ct.get("annuitization_rate", 0),
             sc=lambda p: t["sc"], pw=i["PW"], mcv=i["MCV"], flexible=False, mortality_static=not i["IMPROVE"],
             scen=[(time, vals[k]) for time, vals in b.srows],
             mva=dict(t["mva"], market=rs(t["mva"]["market"])) if t["mva"] else None,
             dyn=dict(DYN, market=rs(DYN["market"])) if DYN else None)
    return r


def check_line(root, engine, line):
    sys.path.insert(0, os.path.join(root, "check"))
    from _lib import fda_raw as raw
    b = Book(root, line, "fda", engine=engine)
    raw.configure(b.root)
    raw.VAL, raw.START, raw.N = b.VAL, b.start, b.N
    i = deferred_annuity.read_inputs(b)
    mps = b.pick(i["group"])
    detail, _ = b.reference_values(mps)
    worst, fails, compared = {}, [], 0
    for m in mps:
        D, rows, _ = raw.project(raw_basis(raw, b, i, m["plan_code"]), m)
        stop = b.N
        if i["MATURITY"]:
            stop = min(stop, (i["MATURITY"] - int(m["issue_age"])) * 12 - 1 - D)
        for t in range(stop):
            e, r = detail[m["id"]][t], rows[t]
            if e["inforce_bom"] < 1e-9:
                break
            compared += 1
            for c in COLUMNS:
                d = abs(e[c] - r[c])
                if d > worst.get(c, (-1,))[0]:
                    worst[c] = (d, m["id"], t + 1)
                if d > TOL and len(fails) < 20:
                    fails.append(f"{line} {m['id']} month {t + 1} {c}: engine {e[c]}, independent {r[c]}")
    print(f"{line}: {len(mps)} records, {compared} record-months, engine against the independent recomputation")
    for c in COLUMNS:
        v, who, t = worst.get(c, (0.0, "-", 0))
        print(f"  largest {c}: {v:.3g} ({who}, month {t})")
    return fails


def main():
    root, engine = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
    fails = []
    for line in sys.argv[3:] or LINES:
        fails += check_line(root, engine, line)
    for f in fails:
        print("FAIL", f)
    sys.exit(1 if fails else 0)


if __name__ == "__main__":
    main()
