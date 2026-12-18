"""No universal life record holds more than its premiums could have paid:

    python3 tools/starter/check_ul_funding.py INFORCE MODEL [VALUATION_DATE]

INFORCE is a universal life in-force file (the starter's config/inforce/us_ulsg.csv), MODEL the
model folder it belongs to (it holds config/), VALUATION_DATE the valuation date (default
2025-12-31). For each record, its account value per policy must not exceed its premiums paid since
issue accumulated at its credited rate to the valuation date, before any load or charge: the
annual modal_premium paid at the start of each policy year started (issued on the 1st of a month,
policy months counted to the month after the valuation date), each accumulated monthly at the
record's credited_rate to the valuation date. A record with no credited_rate is accumulated at the
basis' highest rate at the valuation date (config/assumptions/universal_life_base.yaml's issue and
stub rates and its renewal tenor read at month 0 of the interest rate scenarios the projection,
config/projection.yaml, names), an upper bound for any rate the record was credited. Annual premiums only: another mode is a FAIL.

Prints a FAIL line for the worst records and a count, and exits 1 if any record fails; prints
nothing and exits 0 otherwise. Used by tools/starter/check_starter.sh. Needs PyYAML.
"""
import csv
import datetime as dt
import os
import sys

import yaml

inforce, model = sys.argv[1:3]
val = dt.date.fromisoformat(sys.argv[3]) if len(sys.argv) > 3 else dt.date(2025, 12, 31)
asm = os.path.join(model, "config", "assumptions")


def basis_rate():
    """The basis' highest crediting rate at the valuation date (issue, stub, renewal at month 0)."""
    ul = yaml.safe_load(open(os.path.join(asm, "universal_life_base.yaml")))["universal_life"]
    cr = ul["crediting"]
    rates = [cr[k]["rate"] for k in ("issue", "stub") if k in cr and "rate" in cr[k]]
    ren = cr.get("renewal", {})
    if "rate" in ren:
        rates.append(ren["rate"])
    elif "tenor" in ren:
        # The projection's scenario file (its scenarios: block; a product file names none).
        cfg = os.path.join(model, "config")
        layout = os.path.join(cfg, yaml.safe_load(open(os.path.join(cfg, "projection.yaml")))["scenarios"]["interest"])
        sc = yaml.safe_load(open(layout))
        col = next(t["column"] for t in sc["tenors"] if t["tenor"] == ren["tenor"])
        with open(os.path.join(os.path.dirname(layout), sc["file"]["path"])) as f:
            row = next(r for r in csv.DictReader(f) if int(r[sc["time"]["column"]]) == 0)
        rates.append(ren.get("scalar", 1.0) * float(row[col]) + ren.get("spread", 0.0))
    return min(cr.get("ceiling", 1.0), max(cr.get("floor", 0.0), max(rates)))


fallback = None
bad = []
n = 0
with open(inforce) as f:
    for r in csv.DictReader(f):
        n += 1
        if r["premium_mode"] != "annual":
            bad.append((float("inf"), f"{r['id']}: premium mode {r['premium_mode']}, the check takes annual premiums only"))
            continue
        issue = dt.date.fromisoformat(r["issue_date"])
        months = (val.year - issue.year) * 12 + val.month - issue.month + 1  # policy months to the valuation date
        if r["credited_rate"].strip():
            rate = float(r["credited_rate"])
        else:
            fallback = basis_rate() if fallback is None else fallback
            rate = fallback
        prem = float(r["modal_premium"])
        acc = sum(prem * (1 + rate) ** ((months - m) / 12) for m in range(0, months, 12))
        av = float(r["account_value"])
        if av > acc + 0.005:
            bad.append((av / acc if acc else float("inf"), f"{r['id']}: account value {av:,.2f} is above its premiums paid "
                        f"accumulated at {rate:.2%}, {acc:,.2f} ({(months + 11) // 12} premiums of {prem:,.2f}, issued {issue})"))
for _, msg in sorted(bad, reverse=True)[:10]:
    print("FAIL " + msg)
if bad:
    print(f"FAIL {len(bad)} of {n} universal life records in {inforce} hold more than their premiums paid accumulated at the credited rate")
    sys.exit(1)
