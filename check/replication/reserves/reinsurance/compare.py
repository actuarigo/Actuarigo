#!/usr/bin/env python3
"""Reconcile legacy policy reserves and treaty credits without inheriting gross errors."""
import argparse
import csv
from collections import Counter
from pathlib import Path

from reserve_credit import CASES


def rows(path):
    with path.open(newline="") as f:
        yield from csv.DictReader(f)


def run(expected, engine, out):
    data = {(r["case"], r["variant"], r["id"], int(r["month"])): r
            for r in rows(engine)}
    counters, openings = Counter(), Counter()
    fields = ("case id month field expected actual delta limit tied "
              "independent_gross isolated_gross documented_yrt ssap_mean_yrt").split()
    with out.open("w", newline="") as file:
        w = csv.DictWriter(file, fields)
        w.writeheader()
        for case in CASES:
            for r in rows(expected / f"{case}.csv"):
                pid, month = r["policy_id"], int(r["month"])
                treaty = data[case, "matched", pid, month]
                gross = float(data[case, "gross", pid, month]["gross"])
                count = float(treaty["end_count"])
                share = float(r["coinsurance_share"])
                coins = gross * share
                doc_yrt = float(r["yrt_total"])
                ssap_yrt = (float(r["yrt_mean_credit"]) * count
                            if r["product"] in ("term", "whole_life") else 0.)
                fields_seen = {"gross": gross, "coins": coins, "yrt": ssap_yrt,
                               "net": gross - coins - ssap_yrt}
                if not month:
                    fields_seen["ceded"] = coins + ssap_yrt
                    assert abs(float(r["ceded_nar"]) * count - float(treaty["ceded_nar_BOM"])) < .01
                    openings[case, "independent_gross"] += float(r["gross_total"])
                    openings[case, "independent_net"] += float(r["gross_total"]) * (1 - share) - ssap_yrt
                    for field, want in fields_seen.items():
                        openings[case, f"expected_{field}"] += want
                        openings[case, f"actual_{field}"] += actual(treaty, field)
                if case != "typical":
                    coins_only = data[case, "coins", pid, month]
                    assert abs(float(coins_only["coins"]) - float(treaty["coins"])) < .01
                all_tie = True
                for field, want in fields_seen.items():
                    got = actual(treaty, field)
                    limit = max(.01 * count, .000001 * abs(want))
                    tied = abs(got - want) <= limit
                    all_tie &= tied
                    counters[case, field, "tied"] += tied
                    counters[case, field, "compared"] += 1
                    w.writerow(dict(case=case, id=pid, month=month, field=field, expected=want,
                                    actual=got, delta=got - want, limit=limit, tied=tied,
                                    independent_gross=r["gross_total"], isolated_gross=gross,
                                    documented_yrt=doc_yrt,
                                    ssap_mean_yrt=ssap_yrt))
                if not month:
                    counters[case, "record", "tied"] += all_tie
                    counters[case, "record", "compared"] += 1
    for case in CASES:
        print(case)
        for _, field, _ in (k for k in counters if k[0] == case and k[2] == "compared"):
            print(field, counters[case, field, "tied"], counters[case, field, "compared"])
        for (which, field), value in openings.items():
            if which == case:
                print(field, f"{value:.8f}")


def actual(row, field):
    if field == "ceded":
        return float(row["yrt"]) + float(row["coins"])
    return float(row[field])


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("expected", type=Path, help="Directory with rebuilt result CSVs")
    p.add_argument("engine", type=Path, help="Engine accounting extract from the same cases")
    p.add_argument("output", type=Path, help="Comparison ledger CSV")
    args = p.parse_args()
    run(args.expected, args.engine, args.output)


if __name__ == "__main__":
    main()
