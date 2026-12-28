"""Controlled raw-input whole life cases. Python standard library only.

Run: python3 whole_life_cash.py ABSOLUTE_ACTUARIGO_BINARY NEW_SCRATCH_DIRECTORY
The directory receives modeled inputs, signed closes and the independent oracle.
Set --unexpected for a separate control with no expected surrender in the first
quarter and actual surrender cash of 2,000 (all of it an investment component).
The difference between the investment component expected and the actual one
adjusts the margin before its release (IFRS 17 44(c), B96(c)). The control
rolls its own liability forward from the opening to the closing and stops where
the two do not meet: a repayment left out of the margin shows there.
Set --joiners line (or cohort) for the same case with 30 more policies issued
in April into the existing cohort, each with one premium paid: premiums of
420,000 and claims of 2,000, all of it an investment component, given for the
product as a whole (or for its cohort). Both must give the same figures: the
new policies take the same part of the claims as of the principal in them.
Of the product's rows that is their part of the premiums, shown with the
contracts recognized and not with the investment component experience.
"""
import argparse
import csv
import json
import re
import subprocess
from pathlib import Path

DATES = ["2026-01-31", "2026-04-30", "2026-07-31"]
LINES = ("plain", "par_cash", "par_pua")
FACE, PREMIUM, RATE, Q, W = 10000, 1400, .04, .12, .24
DIVIDEND, PUARATE, PUACV, TERMINAL = 300, .5, .4, 500
FIRST, REVISED, RA_SHARE = W, .36, .03
CURRENT = [RATE, RATE, .05]
REPAID = 2000
JOINERS, RECEIVED = 30, 420000  # issued 2026-04-01; the quarter's premiums, theirs among them


def write(parent, file, body):
    path = parent / file
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(body)


def records(unexpected):
    return [("plain", "new", "2026-01-01", 1, 100, 0)] if unexpected else [
        ("plain", "old", "2025-02-01", 12, 80, 0),
        ("plain", "new", "2026-01-01", 1, 100, 0),
        ("par_cash", "cash", "2025-02-01", 12, 100, 0),
        ("par_pua", "pua", "2025-02-01", 12, 100, 2000),
    ]


def project(count, duration, pua, line, lapse):
    """Monthly premiums, claims excluding investment, investment and units."""
    flows = []
    q, w = 1 - (1 - Q)**(1/12), 1 - (1 - lapse)**(1/12)
    for k in range(duration, 24):
        deaths = count * q
        lapses = (count - deaths) * w if k != 23 else 0
        live = count - deaths - lapses
        maturity = live * (FACE + pua) if k == 23 else 0
        cash_ratio = lambda m: ((0, .2, 1)[m // 12] if m % 12 == 0 else
                                (.2 if m < 12 else .8) * (m % 12) / 12 + (0 if m < 12 else .2))
        surrender = lapses * (FACE * (cash_ratio(k) + cash_ratio(k+1))/2 + PUACV * pua)
        terminal_death = TERMINAL * deaths if line.startswith("par") else 0
        terminal_surrender = TERMINAL * lapses if line.startswith("par") else 0
        # Blank PUA dividend scale uses the base rate per unit of face.
        dividend = DIVIDEND * (1 + pua / FACE)
        cash_div = dividend * live if k == 23 and line.startswith("par") else 0
        face_in_force = FACE + pua
        if k == 11 and line.startswith("par"):
            if line == "par_pua":
                pua += dividend / PUARATE
            else:
                cash_div = dividend * live
        flows.append(dict(premiums=PREMIUM * count, claims=deaths * face_in_force + terminal_death +
                          terminal_surrender + cash_div, investment_component=surrender + maturity,
                          terminal_surrender=terminal_surrender, cash_dividend=cash_div,
                          cu_future=count * face_in_force,
                          cu_proxy=count * (face_in_force + (TERMINAL if line.startswith("par") else 0)),
                          count=count, pua=pua))
        count = live
    return flows


def pv(flows, rate=RATE):
    result = {}
    for part in ("premiums", "claims", "investment_component", "terminal_surrender",
                 "cash_dividend", "cu_future", "cu_proxy"):
        result[part] = sum(f[part] * (1 + rate)**(-(j + (0 if part.startswith("cu_") else .5))/12)
                           for j, f in enumerate(flows))
    result["fcf"] = result["claims"] + result["investment_component"] - result["premiums"]
    result["ra"] = RA_SHARE * (result["claims"] + result["investment_component"])
    return result


def basis(root, lapse, unexpected):
    for line in (("plain",) if unexpected else LINES):
        dividend = "" if line == "plain" else f"""
dividends:
  method: scale
  scale: {{table: scale.csv}}
  pua_purchase_rate: {{table: pua.csv}}
  pua_cash_value_rate: {{table: pua_cash.csv}}
  first_dividend_year: 1
  terminal_dividend_per_1000_by_policy_year: [{TERMINAL * 1000 / FACE}]
  terminal_dividend_from_year: 1
"""
        write(root, line + ".yaml", f"""format_version: 2
discount_rate: {RATE}
maturity_age: 42
mortality: {{table: mortality.csv}}
lapse: {{rates_by_policy_year: [{lapse}]}}
cash_values:
  pct_of_face: {{by_policy_year: [0.2, 1], interpolate: true}}
{dividend}""")


def inforce(root, current, unexpected):
    for line in (("plain",) if unexpected else LINES):
        with (root / (line + ".csv")).open("w") as f:
            writer = csv.writer(f)
            writer.writerow(["id", "sex", "issue_age", "issue_date", "face", "policy_count",
                             "premium_mode", "pay_years", "modal_premium", "dividend_option", "pua_face"])
            for name, id_, issue, dur, count, pua in current:
                if name == line:
                    writer.writerow([id_, "M", 40, issue, FACE, count, "monthly", 2, PREMIUM,
                                     {"par_cash": "cash", "par_pua": "pua"}.get(line, ""), pua])


def setup(root, unexpected):
    root.mkdir()
    lines = ("plain",) if unexpected else LINES
    write(root, "mortality.csv", "sex,issue_age,policy_year,rate\n" +
          "".join(f"M,{age},{year},{Q}\n" for age in range(18, 101) for year in range(1, 11)))
    write(root, "scale.csv", f"issue_age,policy_year,rate\n40,1,{DIVIDEND * 1000 / FACE}\n40,2,{DIVIDEND * 1000 / FACE}\n")
    write(root, "pua.csv", f"attained_age,rate\n40,{PUARATE}\n41,{PUARATE}\n42,{PUARATE}\n")
    write(root, "pua_cash.csv", f"attained_age,rate\n40,{PUACV}\n41,{PUACV}\n42,{PUACV}\n")
    fields = ["id", "sex", "issue_age", "issue_date", "face", "policy_count",
              "premium_mode", "pay_years", "modal_premium", "dividend_option", "pua_face"]
    write(root, "layout.yaml", 'name: Audit whole life\nfile: {type: delimited, delimiter: ",", header: true}\nfields:\n' +
          "".join(f"  {field}: {{column: {field}}}\n" for field in fields))
    write(root, "entities.yaml", "entities: [{name: co, year_end: 12-31}]\n")
    write(root, "blocks.yaml", "blocks:\n" + "".join(f"  - {{name: {line}, entity: co, fungibility: pooled, lines: [{line}]}}\n" for line in lines))
    write(root, "valuations/ifrs17.yaml", """basis: ifrs17
first_valuation_date: 2026-01-31
horizon_years: 2
closes: closes
settings: {current_curve: rf, ra_method: supplied, ra_supplied: {share: 0.03}}
at_close:
""" + "".join(f"  {date}: {{market: ../market-{date}.yaml}}\n" for date in DATES))
    for date, rate in zip(DATES, CURRENT):
        write(root, f"market-{date}.yaml", f"""valuation_date: {date}
curves:
  - {{name: rf, source: synthetic audit, values: {{1m: {rate}, 2y: {rate}}}}}
""")
    proj = """horizon_years: 2
time_step: monthly
cash_flow_timing: 0.5
valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]
structure: {entities: entities.yaml, blocks: blocks.yaml}
lines_of_business:
""" + "".join(f"  - {{name: {line}, product: whole_life, inforce: {line}.csv, assumptions: {line}.yaml, inforce_layout: layout.yaml}}\n"
              for line in lines)
    return proj


def together(a, b):
    """Two blocks' monthly flows added up from the same date."""
    out = []
    for k in range(max(len(a), len(b))):
        months = [f[k] for f in (a, b) if k < len(f)]
        out.append({key: sum(m[key] for m in months) for key in months[0]})
    return out


def roll_forward(record, before, market, csm, revenue, accretion, onerous, allocation, repaid, received, future_service):
    """The liability for remaining coverage from the opening to the closing.

    The premiums received, the principal repaid, revenue, the loss component's
    movements and the finance expense must meet the closing measurement. The
    finance expense comes from the cash flows alone, never from the margin, so
    a movement missing from the margin is a gap here.
    """
    period = before["flows"][:3]
    premiums = sum(f["premiums"] for f in period)
    outflows = sum(f["claims"] + f["investment_component"] for f in period)
    finance = (market["fcf"] - before["market"]["fcf"] - future_service + outflows - premiums) + accretion
    rolled = before["lrc"] + received - repaid - revenue + onerous - allocation + finance
    closing = market["fcf"] + market["ra"] + csm
    if abs(rolled - closing) > .005:
        raise SystemExit(f"{record}: the control's own liability roll-forward gives {rolled:.2f}, "
                         f"its closing measurement {closing:.2f}: a gap of {closing - rolled:.2f}")


def oracle(current, i, lapse, prior_lapse, prev, unexpected, joiners=None):
    out = {}
    for line, id_, issue, duration, count, pua in current:
        flows = project(count, duration, pua, line, lapse)
        locked = pv(flows)
        market = pv(flows, CURRENT[i])
        joining = project(JOINERS, 1, 0, line, lapse) if joiners and i else []
        if joining:  # the closing measurement is the whole cohort's
            locked, market = pv(together(flows, joining)), pv(together(flows, joining), CURRENT[i])
        if i == 0:
            paid = PREMIUM * count if issue.startswith("2026") else 0
            fcf = locked["fcf"] + market["ra"]
            csm = max(0, paid - fcf)
            lc = max(0, fcf - paid) if paid else 0
            profitability = "onerous" if paid and locked["fcf"] > paid else "other"
            changes = dict(experience=0, non_economic=0, release=0, revenue=0,
                           accretion=0, lc_allocation=0, investment_experience=0)
        else:
            before = prev[id_]
            opening = before["market"]
            profitability = before["profitability"]
            csm, lc = before["csm"], before["lc"]
            exp_flows = before["flows"][3:]
            act_flows = project(count, duration, pua, line, prior_lapse)
            rate = CURRENT[i-1]
            expected, actual, assumption = (pv(ff) for ff in (exp_flows, act_flows, flows))
            re, rx, rn = (pv(ff, rate)["ra"] for ff in (exp_flows, act_flows, flows))
            experience = (expected["fcf"] + re) - (actual["fcf"] + rx)
            non_economic = (actual["fcf"] + rx) - (assumption["fcf"] + rn)
            accretion = csm * ((1 + RATE)**(3/12) - 1)
            csm += accretion
            # Investment component expected in the period less the actual one
            # (B96(c)); without actuals the expected one is taken as paid.
            period = before["flows"][:3]
            expected_investment = sum(f["investment_component"] for f in period)
            actual_investment = REPAID if unexpected else expected_investment
            investment_experience = expected_investment - actual_investment
            # Contracts joining the cohort (44(a)): what they paid less their
            # measurement; the premiums the others paid less those expected
            # (B96(a)).
            new = premium_experience = 0
            joining_pv, joining_ra = 0, 0
            received = expected_premiums = sum(f["premiums"] for f in period)
            if joining:
                paid = PREMIUM * JOINERS
                joining_pv, joining_ra = pv(joining)["fcf"], pv(joining, rate)["ra"]
                theirs = REPAID * paid / RECEIVED if joiners == "line" else 0
                new = paid - theirs - joining_pv - joining_ra
                investment_experience += theirs
                premium_experience = RECEIVED - paid - expected_premiums
                received, rn = RECEIVED, rn + joining_ra
            moved = csm - lc + experience + non_economic + investment_experience + new + premium_experience
            csm, lc = max(0, moved), max(0, -moved)
            onerous = lc - before["lc"]
            expected_claims = sum(f["claims"] for f in before["flows"][:3])
            if lc and before["lc"]:
                allocation = min(lc, before["lc"] * (expected_claims + opening["ra"] - re)
                                 / (before["locked"]["claims"] + opening["ra"]))
            else:
                allocation = 0
            lc -= allocation
            # Compare the documented in-force quantity and the implemented
            # per-death proxy separately. The latter includes terminal
            # dividends when a contract dies.
            provided = sum(f["cu_proxy"] for f in before["flows"][:3])
            release = csm * provided / (provided + locked["cu_proxy"])
            csm -= release
            revenue = expected_claims + opening["ra"] - re - (market["ra"] - rn) - allocation + release
            roll_forward(id_, before, market, csm, revenue=revenue, accretion=accretion,
                         onerous=onerous, allocation=allocation, repaid=actual_investment, received=received,
                         future_service=(assumption["fcf"] - expected["fcf"]) + joining_pv)
            changes = dict(experience=experience, non_economic=non_economic, release=release,
                           investment_experience=investment_experience,
                           new=new, premium_experience=premium_experience,
                           revenue=revenue, accretion=accretion, lc_allocation=allocation,
                           claims_paid=expected_claims, terminal_surrender_paid=sum(
                               f["terminal_surrender"] for f in before["flows"][:3]))
            if unexpected:
                changes["investment_component_paid"] = REPAID
            if joining:
                changes["claims_paid"] = 0  # the quarter's claims are all principal
        out[id_] = dict(locked=locked, market=market, csm=csm, lc=lc,
                        lrc=market["fcf"]+market["ra"]+csm, changes=changes,
                        unit=f"{line}/whole_life/{issue[:4]}/{profitability}/co",
                        profitability=profitability, flows=flows)
    return out


def csv_rows(path):
    with path.open() as f:
        return list(csv.DictReader(line for line in f if not line.startswith("#")))


def scalar(folder, node):
    file = node.replace("/", "__").replace("=", "-") + ".scalars.yaml"
    text = (folder / "results" / file).read_text()
    matches = re.findall(r"^\s*value:\s*([^\s]+)", text, flags=re.MULTILINE)
    if len(matches) != 1:
        raise ValueError(f"{node}: expected a single number")
    return float(matches[0])


def compare(root, raw, joiners=False):
    results = []
    def add(date, record, check, expected, observed):
        difference = observed - expected
        results.append((date, record, check, f"{expected:.9f}", f"{observed:.9f}",
                        f"{difference:.9f}", "TIE" if abs(difference) < .005 else "DIFF"))

    prev_closing = {}
    for date, cohort in raw.items():
        folder = root / "valuations" / "closes" / date
        actual_groups = {row["id"]: row["unit"] for row in csv_rows(folder / "groups.csv")}
        joined = actual_groups.pop("joiner", None)
        assert joined == (cohort["new"]["unit"] if joiners and date == DATES[1] else None), joined
        assert actual_groups == {id_: val["unit"] for id_, val in cohort.items()}, actual_groups
        shown = csv_rows(folder / "ifrs17_cohorts.csv")
        for id_, val in cohort.items():
            u = val["unit"]
            block, _, year, prof, _ = u.split("/")
            row = next(row for row in shown if row["block"] == block and row["issue_year"] == year
                       and row["profitability"].lower() == prof)
            for basis, step in (("market", "fcf_current"), ("locked", "fcf_locked")):
                hand = val[basis]
                for part in ("premiums", "claims", "investment_component", "cu_future"):
                    value = scalar(folder, f"ifrs17/{step}/unit={u}/{part}")
                    add(date, id_, f"{step} {part}", hand[part], value)
                    if part == "cu_future":
                        add(date, id_, f"{step} per-death coverage proxy", hand["cu_proxy"], value)
                add(date, id_, step, hand["fcf"], float(row[step]))
            for part, expected in (("ra", val["market"]["ra"]), ("csm", val["csm"]),
                                   ("loss_component", val["lc"]), ("lrc", val["lrc"])):
                add(date, id_, part, expected, float(row[part]))
            add(date, id_, "lrc identity from cohort row", sum(float(row[part]) for part in
                ("fcf_current", "ra", "csm")), float(row["lrc"]))
            assert not (float(row["csm"]) > .005 and float(row["loss_component"]) > .005), row
            for part in ("experience", "non_economic", "release", "accretion", "lc_allocation"):
                add(date, id_, part, val["changes"][part], float(row[part]))
            if joiners and date == DATES[1]:
                for part, column in (("new", "new"), ("premium_experience", "premium_experience"),
                                     ("investment_experience", "investment_component_experience")):
                    add(date, id_, part, val["changes"][part], float(row[column]))
            add(date, id_, "revenue", val["changes"]["revenue"], float(row["insurance_revenue"]))
            if "claims_paid" in val["changes"]:
                add(date, id_, "service expenses (claims only)", val["changes"]["claims_paid"],
                    float(row["insurance_service_expenses"]))
        statement = csv_rows(folder / "ifrs17_statement.csv")
        for part in ("insurance_revenue", "insurance_service_expenses", "liability_for_remaining_coverage"):
            block_rows = [r for r in statement if r["row"] == "block"]
            entity_row = next(r for r in statement if r["row"] in ("entity", "total"))
            if part == "liability_for_remaining_coverage":
                column = "lrc"
            else:
                column = part
            for block in block_rows:
                add(date, block["block"], f"cohorts sum to block {part}",
                    sum(float(r[column]) for r in shown if r["block"] == block["block"]), float(block[part]))
        for part in ("insurance_contract_assets", "insurance_contract_liabilities"):
            add(date, "co", f"blocks sum to entity {part}", sum(float(r[part] or 0) for r in block_rows),
                float(entity_row[part] or 0))
        groups = {}
        for r in csv_rows(folder / "ifrs17_reconciliation.csv"):
            key = tuple(r[k] for k in ("level", "entity", "block", "product", "issue_year", "profitability", "table"))
            groups.setdefault(key, []).append(r)
        for key, rows in groups.items():
            rowset = {row["row"]: row for row in rows}
            record = "/".join(k for k in key[:-1] if k)
            for col in ("lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims",
                        "pv_future_cash_flows", "risk_adjustment", "csm"):
                if not rowset["Closing"][col]:
                    continue
                closing = float(rowset["Closing"][col])
                opening = float(rowset["Opening"][col] or 0)
                add(date, record, f"foot {col}", sum(float(row[col] or 0) for row in rows
                    if row["row"] != "Closing"), closing)
                if (key, col) in prev_closing:
                    add(date, record, f"continuity {col}", prev_closing[key, col], opening)
                prev_closing[key, col] = closing

    with (root / "comparison.tsv").open("w") as f:
        writer = csv.writer(f, delimiter="\t")
        writer.writerow(("date", "record", "check", "hand", "engine", "engine minus hand", "status"))
        writer.writerows(results)
    print(f"{len(results)} comparisons, {sum(row[-1] == 'TIE' for row in results)} ties: {root / 'comparison.tsv'}")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary", type=Path)
    p.add_argument("scratch", type=Path)
    p.add_argument("--unexpected", action="store_true")
    p.add_argument("--joiners", choices=("line", "cohort"))
    args = p.parse_args()
    args.unexpected = args.unexpected or bool(args.joiners)
    root = args.scratch.resolve()
    proj = setup(root, args.unexpected)
    current = records(args.unexpected)
    raw = {}
    for i, date in enumerate(DATES[:2] if args.unexpected else DATES):
        lapse = 0 if args.unexpected else (REVISED if i == 2 else FIRST)
        basis(root, lapse, args.unexpected)
        snap = root / "input-snapshot" / date
        snap.mkdir(parents=True)
        joining = [("plain", "joiner", "2026-04-01", 1, JOINERS, 0)] if args.joiners and i else []
        inforce(root, current + joining, args.unexpected)
        write(root, "projection.yaml", f"valuation_date: {date}\n" + proj)
        model = root / "projection.yaml"
        for source in root.iterdir():
            if source.suffix in (".csv", ".yaml") and source.name != "actuals.csv":
                write(snap, source.name, source.read_text())
        write(snap / "valuations", "ifrs17.yaml", (root / "valuations/ifrs17.yaml").read_text())
        common = ["-model", str(model), "-date", date]
        extras = ["-nonforfeiture", "none", "-financials", "none"]
        if i:
            extras += ["-prior", DATES[i-1]]
        if args.unexpected and i == 1:
            old = project(100, 1, 0, "plain", 0)[:3]
            claims = sum(row["claims"] for row in old)
            rows = [("claims", claims + REPAID), ("investment_components", REPAID)]
            if args.joiners:
                rows = [("premiums", RECEIVED), ("claims", REPAID), ("investment_components", REPAID)]
            cohort = raw[DATES[0]]["new"]["unit"] if args.joiners == "cohort" else ""
            write(root, "actuals.csv", "line,cohort,item,amount\n" +
                  "".join(f"plain,{cohort},{item},{amount}\n" for item, amount in rows))
            write(snap, "actuals.csv", (root / "actuals.csv").read_text())
            extras += ["-input", f"actuals={root / 'actuals.csv'}"]
        commands = (("new", extras), ("run", []), ("sign", ["-by", "Whole life audit"]))
        for verb, flags in commands:
            r = subprocess.run([str(args.binary.resolve()), "period", verb, *common, *flags], text=True, capture_output=True)
            write(root, f"log/{date}_{verb}.txt", r.stdout + r.stderr)
            if r.returncode:
                raise SystemExit(r.stdout + r.stderr)
        raw[date] = oracle(current, i, lapse,
                           0 if args.unexpected else FIRST,
                           raw.get(DATES[i-1], {}), args.unexpected, args.joiners)
        next_current = []
        for line, id_, issue, duration, count, pua in current:
            expected = project(count, duration, pua, line, lapse)[3]["count"]
            count = expected * (.95 if i == 1 and not args.unexpected else 1)
            next_current.append((line, id_, issue, duration+3, count, pua))
        current = next_current
    write(root, "raw.json", json.dumps(raw, indent=2) + "\n")
    compare(root, raw, bool(args.joiners))


if __name__ == "__main__":
    main()
