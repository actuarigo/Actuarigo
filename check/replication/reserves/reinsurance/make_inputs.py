#!/usr/bin/env python3
"""Generate stream 9 treaty fixtures and join only independent/nonreserve inputs."""
import argparse
import csv
from datetime import date
from pathlib import Path

from reserve_credit import INPUT

ROOT = Path(__file__).resolve().parents[4]
STARTER = ROOT / "examples/starter/model/config"
PRODUCT = {"legacy_life": "whole_life", "term_830": "term", "legacy_ul": "ulsg"}
FILES = {"legacy_life": "us_wl.csv", "legacy_ul": "us_ulsg.csv"}
TERM_OPENING = {f"T830-{i:02}" for i in (1, 2, 3, 5, 7, 10, 12, 13, 16, 20, 24)}
RETENTION = 25_000
SHARE = 0.25
CLOSE = "2025-12-31"


def rows(path):
    with path.open(newline="") as handle:
        yield from csv.DictReader(line for line in handle if not line.startswith("#"))


def build_treaties(out):
    starter = (STARTER / "reinsurance/term_yrt.yaml").read_text()
    fragment = starter[starter.index("  - name:"):]
    fragment = fragment.replace("yrt_above_200k", "yrt_above_25k").replace("200000", "25000")
    header = "format_version: 2\n\ntreaties:\n"
    coins = "  - name: coins_25pct\n    form: coinsurance\n    quota_share: 0.25\n    allowance_pct_of_premium_by_policy_year: []\n"
    (out / "typical_yrt.yaml").write_text(header + fragment)
    retained = fragment.replace("    nar_basis:", "    applies_to_retained: true\n    nar_basis:")
    (out / "rich_combined.yaml").write_text(header + coins + retained)
    (out / "coinsurance_only.yaml").write_text(header + coins)
    (out / "yrt_rates.csv").write_bytes((STARTER / "reinsurance/yrt_rates.csv").read_bytes())


def table_rows(name):
    file = ROOT / "tables/USA_Mortality" / f"{name.removesuffix('.csv')}.csv"
    raw = list(rows(file))
    if "attained_age" in raw[0]:
        return {(r["sex"][0].upper(), r.get("smoker", ""), int(r["attained_age"])):
                float(r["rate"]) for r in raw}
    return {
        (r["sex"][0].upper(), r.get("smoker", ""), r.get("uw_class", ""),
         int(r["issue_age"]), int(r["policy_year"])): float(r["rate"])
        for r in raw
    }


def qx(table, row, duration):
    sex = row["sex"][0].upper()
    issue_age = int(row["issue_age"])
    year = duration // 12 + 1
    s = row["smoker"].lower()
    smoker = {"nonsmoker": "NS", "smoker": "SM", "ns": "NS", "sm": "SM"}.get(s, "")
    if len(next(iter(table))) == 3:
        attained = issue_age + year - 1
        def read(age):
            age = min(99, max(0, age))
            for smoke in (smoker, ""):
                if (sex, smoke, age) in table:
                    return table[sex, smoke, age]
            raise ValueError(f"no ultimate mortality for {sex} {age}")
        # US statutory §4 uses the band mortality. Starter legacy basis band A
        # says its 1980 CSO ultimate ALB basis is converted to ANB for WL.
        if "ultimate_alb" in row["mortality_table"] and row["product"] == "whole_life":
            return (read(attained - 1) + read(attained)) / 2
        return read(attained)
    risk = row["uw_class"].lower().replace(" ", "_")
    keys = [(smoker, risk), (smoker, ""), ("", "")]
    for smoke, klass in dict.fromkeys(keys):
        key = sex, smoke, klass, issue_age, year
        if key in table:
            return table[key]
        if row["mortality_table"].removesuffix(".csv") == "2017_cso_loaded_anb" and year > 26:
            # The table declares "continue by attained age". Column 26 is
            # ultimate, and its last issue age is held past that row.
            key = sex, smoke, klass, min(issue_age + year - 26, 95), 26
            if key in table:
                return table[key]
    # Published select arrays terminate at the table's limiting age.
    same = [(a, y, q) for (sx, sm, cl, a, y), q in table.items()
            if sx == sex and (sm, cl) in keys and a + y - 1 == issue_age + year - 1]
    if same:
        return max(same, key=lambda v: v[1])[2]
    max_age = max(a + y - 1 for sx, _, _, a, y in table if sx == sex)
    if issue_age + year - 1 >= max_age:
        return 1.0
    raise ValueError(f"no mortality for {row['policy_id']}: {sex} {smoker} {risk} {issue_age} {year}")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--gross", type=Path, required=True,
                   help="Independent gross CSV with stream,case,id,month,gross_reserve_per_policy,valuation_rate,mortality_table")
    p.add_argument("--term", type=Path, action="append", default=[],
                   help="Builder-supplied term in-force fixture CSV (repeatable)")
    p.add_argument("--state", type=Path, help="Nonreserve CSV with id,month,covered_count,death_benefit,end_account_value")
    p.add_argument("--detail", type=Path, action="append", default=[],
                   help="Sanitized, reserve-free monthly detail CSV (repeatable)")
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--partial", action="store_true", help="skip rows missing term metadata or future state")
    a = p.parse_args()
    a.output.mkdir(parents=True, exist_ok=True)
    build_treaties(a.output)
    metadata = {stream: {r["id"]: r for r in rows(STARTER / "inforce" / file)}
                for stream, file in FILES.items()}
    metadata["term_830"] = {r["id"]: r for f in a.term for r in rows(f)}
    if "T830-TYP" not in metadata["term_830"]:
        starter_term = next(r for r in rows(STARTER / "inforce/us_term.csv")
                            if r["id"] == "T0000000")
        metadata["term_830"]["T830-TYP"] = dict(starter_term, id="T830-TYP",
                                                issue_date="2019-02-01", cohort="2019")
    state = {(r["id"], int(r["month"])): r for r in rows(a.state)} if a.state else {}
    for f in a.detail:
        for r in rows(f):
            key = r["id"], int(r["month"])
            if key in state:
                p.error(f"duplicate supplied projection state {key}")
            state[key] = dict(covered_count=r["inforce_eom"],
                              death_benefit=r["death_benefit_per_policy"],
                              end_account_value=r["account_value_eom"])
    tables = {}
    with (a.output / "inputs.csv").open("w", newline="") as handle:
        writer = csv.DictWriter(handle, INPUT)
        writer.writeheader()
        for g in rows(a.gross):
            stream, case, pid, m = g["stream"], g["case"], g["id"], int(g["month"])
            if stream not in PRODUCT or case not in ("typical", "cohort"):
                continue
            if case == "cohort" and stream == "term_830" and pid not in TERM_OPENING:
                continue
            r = metadata[stream].get(pid)
            if not r:
                if a.partial:
                    continue
                p.error(f"missing in-force metadata for {pid}")
            st = state.get((pid, m))
            if m and not st:
                if a.partial:
                    continue
                p.error(f"missing nonreserve state for {pid} month {m}")
            # Closing month zero is the in-force record. For UL with option A,
            # the contractual corridor could increase this face input. Prefer a
            # supplied option-adjusted death benefit when available.
            if not st:
                st = {"covered_count": r.get("policy_count") or 1,
                      "death_benefit": r["face"], "end_account_value": r.get("account_value") or 0}
            row = {k: r.get(k, "") for k in ("plan_code", "sex", "smoker", "uw_class",
                                            "issue_age", "issue_date")}
            row.update({k: st.get(k, "") for k in ("covered_count", "death_benefit",
                                                  "end_account_value")})
            if not row["end_account_value"]:
                row["end_account_value"] = 0
            close, issue = date.fromisoformat(CLOSE), date.fromisoformat(row["issue_date"])
            duration = (close.year - issue.year) * 12 + close.month - issue.month + 1 + m
            table = g["mortality_table"]
            if table not in tables:
                tables[table] = table_rows(table)
            row.update(policy_id=pid, product=PRODUCT[stream], valuation_date=CLOSE,
                       month=m, basis="legacy", claim_timing="end_year",
                       timing="mean" if stream == "legacy_life" else "interpolated_with_upr",
                       valuation_rate=g["valuation_rate"], mortality_table=table,
                       gross_per_policy=g["gross_reserve_per_policy"], retention=RETENTION)
            # The one-year YRT term uses the ensuing coverage year's
            # mortality at an exact anniversary, independent of the
            # direct reserve's reporting convention.
            row["annual_qx"] = qx(tables[table], row, duration)
            for variant in (("typical", "rich") if case == "typical" else ("opening",)):
                writer.writerow(dict(row, case=variant,
                                     nar_basis="death_benefit",
                                     coinsurance_share=0 if variant == "typical" else SHARE))


if __name__ == "__main__":
    main()
