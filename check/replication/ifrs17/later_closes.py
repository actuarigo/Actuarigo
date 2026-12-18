#!/usr/bin/env python3
"""Check signed later-close CSVs and independently recalculate locked-in accretion.

Usage: python3 later_closes.py MODEL_DIRECTORY
MODEL_DIRECTORY contains projection.yaml, store, and valuations/closes.
The opening projected monthly cash flows are used to measure actuals against
expectation (this is not an independent projection of mortality). No engine
library is imported. Output is tab-separated for use as an audit extract.
"""
from collections import defaultdict
from csv import DictReader
from decimal import Decimal, getcontext
from pathlib import Path
import re
import sys

getcontext().prec = 34
D = Decimal
ZERO = D(0)
CENT = D("0.01")
TABLES = {
    "remaining coverage and incurred claims": (
        "lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims"),
    "measurement components": ("pv_future_cash_flows", "risk_adjustment", "csm"),
}
COHORT = ("entity", "block", "product", "issue_year", "profitability")
CASH_ROWS = {
    "premiums": ("Premiums received",),
    "claims": ("Claims paid, other than investment components", "Investment components paid"),
    "expenses": ("Other insurance service expenses paid",),
    "acquisition": ("Insurance acquisition cash flows paid",),
}
K = ("entity", "block")


def rows(path):
    with path.open() as handle:
        return list(DictReader(line for line in handle if not line.startswith("#") and line.strip()))


def key(row, fields):
    return tuple(row[k] for k in fields)


def amount(row, key):
    return D(row.get(key) or "0")


def cents(amount):
    return f"{amount:.2f}"


def months_between(a, b):
    return 12 * (int(b[:4]) - int(a[:4])) + int(b[5:7]) - int(a[5:7])


def path_total(close, cohort, component, count):
    name = ("ifrs17/fcf_locked/unit=" + cohort + "/" + component).replace("/", "__").replace("=", "-")
    output = close / "results" / f"{name}.scalars.yaml"
    if not output.is_file():
        return ZERO
    match = re.search(r"^monthly_path:\n((?:[ \t]*- [^\n]+\n)+)", output.read_text(), re.M)
    if not match:
        raise ValueError(f"Missing monthly path in {output}")
    path = [D(line.split("- ", 1)[1]) for line in match[1].splitlines()]
    return sum(path[1:count + 1], ZERO)


def accretion(model, opening, months):
    ref = opening["locked_in_curve"]
    if not ref or not months:
        return ZERO
    curve = (model / "store" / "blobs" / ref[:2] / ref).read_text()
    spot = D(re.search(rf"(?<=[{{, ]){months}m: ([^,}}]+)", curve)[1])
    return amount(opening, "csm") * ((1 + spot) ** (D(months) / 12) - 1)


def inforce_premiums(model, close, line, cutoff):
    for item in rows(close / "inputs.csv"):
        if item["role"] != "inforce" or Path(item["file"]).stem != line:
            continue
        ref = item["sha256"]
        records = rows(model / "store" / "blobs" / ref[:2] / ref)
        paid = ZERO
        for record in records:
            if record["issue_date"] > cutoff:
                field = "premiums_paid" if "premiums_paid" in record else "modal_premium"
                if field == "modal_premium" and record["premium_mode"] != "annual":
                    raise ValueError("Not the audit fixture's annual premium")
                paid += amount(record, field) * amount(record, "policy_count")
        return paid
    raise ValueError(f"No signed in-force file for {line} at {close.name}")


def check_premium_experience(model, close, previous, cohorts, lines, line, actual, months, errors):
    new_premiums = inforce_premiums(model, close, line, previous.name)
    unit_curve = {r["unit"]: r["ref"] for r in rows(close / "balances.csv")
                  if r["name"] == "locked_in_curve"}
    projected = {u: path_total(previous, u, "premiums", months) for u in lines[line]}
    gross_expected = sum(projected.values(), ZERO)
    old_actual = max(ZERO, actual - new_premiums)
    by_curve = {row["locked_in_curve"]: row for row in cohorts.values()}
    for cohort, expected in sorted(projected.items()):
        row = by_curve.get(unit_curve.get(cohort))
        if not row:
            continue
        calculated = ZERO if gross_expected == 0 else old_actual * expected / gross_expected - expected
        shown = amount(row, "premium_experience")
        print("PREMIUM_CSM", cohort, cents(expected), cents(old_actual), cents(calculated),
              cents(shown), sep="\t")
        if abs(calculated - shown) > CENT:
            errors.append(("premium CSM", close.name, cohort, calculated, shown))


AMOUNTS = sorted({col for cols in TABLES.values() for col in cols})


def reconciliation(close, prior, errors):
    grouped = defaultdict(dict)
    notes = set()
    for row in rows(close / "ifrs17_reconciliation.csv"):
        if not row["table"]:
            # A note row, as the file writes it: its text in the row column,
            # no table and no amounts (the held treaties' sign note).
            if any(row.get(col) for col in AMOUNTS):
                errors.append(("note row with an amount", close.name, key(row, COHORT), row["row"]))
            if row["row"] not in notes:
                notes.add(row["row"])
                print("NOTE", row["coverage"], row["row"], sep="\t")
            continue
        grouped[key(row, ("level", "coverage", "table") + COHORT)][row["row"]] = row
    closing = {}
    for who, entries in sorted(grouped.items()):
        for col in TABLES[who[2]]:
            opening = amount(entries.get("Opening", {}), col)
            seen_close = amount(entries.get("Closing", {}), col)
            moves = sum(amount(row, col) for label, row in entries.items()
                        if label not in ("Opening", "Closing"))
            if abs(opening + moves - seen_close) > CENT:
                errors.append(("foot", close.name, who, col, opening + moves - seen_close))
            last = prior.get((who, col))
            if last is not None and abs(last - opening) > CENT:
                errors.append(("continuity", close.name, who, col, opening - last))
            closing[who, col] = seen_close
    return closing


def audit(model):
    closes = sorted(p for p in (model / "valuations" / "closes").iterdir()
                    if p.is_dir() and re.fullmatch(r"\d{4}-\d{2}-\d{2}", p.name)
                    and (p / "SIGNED").exists())
    if len(closes) < 4:
        raise ValueError("Need at least four signed closes")
    previous = None
    prior = {}
    errors = []
    for close in closes:
        print(f"CLOSE\t{close.name}")
        recon = reconciliation(close, prior.get("recon", {}), errors)
        cohorts = {key(r, COHORT): r for r in rows(close / "ifrs17_cohorts.csv") if r["held"] != "yes"}
        totals = defaultdict(lambda: [ZERO, ZERO])
        for who, c in cohorts.items():
            pv, ra, csm, lc, shown = (amount(c, k) for k in ("fcf_current", "ra", "csm", "loss_component", "lrc"))
            calculated = pv + ra + csm
            totals[who[:2]][0] += calculated
            if abs(calculated - shown) > CENT or (csm > CENT and lc > CENT):
                errors.append(("LRC or CSM/LC", close.name, who, calculated, shown))
            old = prior.get("cohorts", {}).get(who)
            if old:
                n = months_between(previous.name, close.name)
                calculated_acc = accretion(model, old, n)
                shown_acc = amount(c, "accretion")
                if abs(calculated_acc - shown_acc) > CENT:
                    errors.append(("accretion", close.name, who, calculated_acc, shown_acc))
                if old["csm"] != "0" or c["loss_component"] != "0":
                    print("ROLL", c["cohort"], cents(amount(old, "csm")), cents(calculated_acc),
                          cents(shown_acc), cents(lc), cents(csm), sep="\t")
        for s in rows(close / "ifrs17_statement.csv"):
            if s["coverage"] == "issued" and s["row"] == "block":
                who = key(s, K)
                shown = amount(s, "liability_for_remaining_coverage")
                calculated = totals[who][0]
                print("LRC", "/".join(who), cents(calculated), cents(shown), sep="\t")
                if abs(calculated - shown) > CENT:
                    errors.append(("block LRC", close.name, who, calculated, shown))
        af = close / "actuals.csv"
        if previous and af.is_file():
            n = months_between(previous.name, close.name)
            lines = defaultdict(set)
            for r in rows(previous / "groups.csv"):
                if r["rules"] == "ifrs17_groups":
                    lines[r["line"]].add(r["unit"])
            for r in rows(af):
                item, line = r["item"], r["line"]
                if r["cohort"] or item not in CASH_ROWS:
                    continue
                component = item
                expected = sum(path_total(previous, group, component, n) for group in lines[line])
                actual = amount(r, "amount")
                # Do not confuse this gross ledger difference with old-contract
                # premium experience when contracts joined in the period.
                print("LEDGER", line, item, cents(expected), cents(actual), cents(actual - expected), sep="\t")
                if item == "premiums":
                    check_premium_experience(model, close, previous, cohorts, lines, line,
                                             actual, n, errors)
        previous = close
        prior = {"recon": recon, "cohorts": cohorts}
    for error in errors:
        print("FAIL", *error, sep="\t")
    print(f"{len(closes)} signed closes, {len(errors)} failures")
    return bool(errors)


if __name__ == "__main__":
    raise SystemExit(audit(Path(sys.argv[1])))
