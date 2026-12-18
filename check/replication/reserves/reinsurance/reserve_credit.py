#!/usr/bin/env python3
"""Clean-room reserve credit calculations from independent gross reserves."""
import argparse
import csv
from collections import defaultdict
from datetime import date
from math import isfinite, log1p
from pathlib import Path

CASES = ("typical", "rich", "opening")
INPUT = (
    "case policy_id product plan_code sex smoker uw_class issue_age issue_date "
    "valuation_date month basis timing claim_timing mortality_table "
    "valuation_rate annual_qx gross_per_policy covered_count death_benefit "
    "end_account_value nar_basis coinsurance_share retention"
).split()
OUTPUT = INPUT + (
    "duration_months policy_year attained_age months_left_in_policy_year "
    "nar_before_coinsurance nar_after_coinsurance ceded_nar "
    "yrt_net_premium yrt_mean_credit yrt_pro_rata_credit yrt_credit "
    "yrt_credit_status coinsurance_credit total_credit "
    "net_per_policy gross_total yrt_total coinsurance_total credit_total net_total"
).split()


def finite(row, field):
    value = float(row[field])
    if not isfinite(value):
        raise ValueError(f"{field} must be finite")
    return value


def calculate(row):
    issue = date.fromisoformat(row["issue_date"])
    close = date.fromisoformat(row["valuation_date"])
    month = int(row["month"])
    # US statutory §1. The valuation date is a month end and issue is on the first.
    # January 1 to January 31 is one elapsed coverage month.
    duration = (close.year - issue.year) * 12 + close.month - issue.month + 1 + month
    if duration < 0 or month < 0:
        raise ValueError("negative projection or policy duration")
    elapsed_in_year = duration % 12
    remain = 12 - elapsed_in_year
    rate = finite(row, "valuation_rate")
    qx = finite(row, "annual_qx")
    reserve = finite(row, "gross_per_policy")
    share = finite(row, "coinsurance_share")
    retention = finite(row, "retention")
    count = finite(row, "covered_count")
    db = finite(row, "death_benefit")
    av = finite(row, "end_account_value")
    if (not (0 <= qx <= 1 and 0 <= share <= 1 and rate > -1)
            or min(reserve, retention, count, db, av) < 0):
        raise ValueError("invalid reserve credit input")
    basis = row["basis"]
    if basis not in ("legacy", "vm20"):
        raise ValueError(f"unrecognized basis {basis}")
    timing = row["timing"]
    if timing not in ("mean", "interpolated_with_upr", "terminal_only"):
        raise ValueError(f"unrecognized timing {timing}")
    ct = row["claim_timing"]
    if ct not in ("end_year", "immediate"):
        raise ValueError(f"unrecognized claim timing {ct}")

    # SSAP No. 61 ¶36, VM-20 8.B.1-2, US statutory §7 and limitations
    # § General. Transfer an explicit share under coinsurance and apply YRT
    # only to the remaining amount. The treaty specifies the NAR convention.
    offset = {"death_benefit": 0, "less_gross_reserve": reserve,
              "less_account_value": av}[row["nar_basis"]]
    nar = max(0, db - offset)
    retained_nar = (1 - share) * nar
    ceded = max(0, retained_nar - retention) if count else 0
    coins = share * reserve if count else 0

    # SSAP No. 61 ¶37 and VM-20 8.B.1. The single annual net premium
    # is the present value of the covered year's death claim. US statutory
    # §§1, 7 specify end-year by default, but immediate for VM-20 ULSG.
    v = 1 / (1 + rate)
    immediate_factor = rate / log1p(rate) if rate else 1.0
    net_premium = ceded * qx * v * (immediate_factor if ct == "immediate" else 1)
    # SSAP No. 61 ¶37. The mean of the beginning post-premium reserve
    # and zero terminal reserve is half the single premium. The alternate
    # reporting candidate is the unearned fraction of that annual premium.
    mean_credit = net_premium / 2
    pro_rata_credit = net_premium * remain / 12
    # Retain the SSAP alternatives as diagnostics. Legacy traditional
    # life takes the one-year mean regardless of the direct reserve timing.
    if not count:
        yrt, status = 0.0, "no_covered_policies"
    elif row["product"] in ("universal_life", "ulsg", "iswl", "iul") and (
        basis == "legacy" or row["product"] != "ulsg"
    ):
        yrt, status = 0.0, "not_implemented_for_product_basis"
    elif basis == "legacy":
        yrt, status = mean_credit, "annual_mean"
    else:
        yrt, status = pro_rata_credit, "annual_unearned"
    # SSAP No. 61 ¶37, VM-20 8.B.2–3, US statutory §1.
    credit = yrt + coins
    net = reserve - credit if count else 0
    return {**row, **dict(zip(OUTPUT[len(INPUT):], (
        duration, duration // 12 + 1, int(row["issue_age"]) + duration // 12,
        remain, nar, retained_nar, ceded, net_premium, mean_credit,
        pro_rata_credit, yrt, status, coins, credit, net, reserve * count,
        yrt * count, coins * count, credit * count, net * count,
    ), strict=True))}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("inputs", type=Path, help="CSV of normalized clean-room inputs")
    parser.add_argument("--output", type=Path, default=Path(__file__).parent)
    parser.add_argument("--partial", action="store_true", help="allow available subsets")
    args = parser.parse_args()
    seen = set()
    cases = defaultdict(list)
    with args.inputs.open(newline="") as handle:
        reader = csv.DictReader(handle)
        if missing := set(INPUT) - set(reader.fieldnames or []):
            parser.error(f"missing input fields: {', '.join(sorted(missing))}")
        for row in reader:
            try:
                case, policy_id, month = row["case"], row["policy_id"], int(row["month"])
                if case not in CASES:
                    raise ValueError(f"unrecognized case {case}")
                key = case, policy_id, month
                if key in seen or (case == "opening" and month != 0):
                    raise ValueError(f"duplicate or invalid opening key {key}")
                seen.add(key)
                cases[case].append(calculate({field: row[field] for field in INPUT}))
            except (ValueError, KeyError) as exc:
                parser.error(f"input row {reader.line_num}: {exc}")
    if not args.partial:
        if set(cases) != set(CASES) or len(cases["opening"]) != 25:
            parser.error("expected all three cases and exactly 25 opening records")
        for case in ("typical", "rich"):
            months_by_id = defaultdict(list)
            for row in cases[case]:
                months_by_id[row["policy_id"]].append(int(row["month"]))
            if any(sorted(months) != list(range(max(months) + 1)) or max(months) == 0
                   for months in months_by_id.values()):
                parser.error(f"{case}: monthly series must include month zero and have no gaps")
    args.output.mkdir(parents=True, exist_ok=True)
    for name, rows in cases.items():
        with (args.output / f"{name}.csv").open("w", newline="") as handle:
            writer = csv.DictWriter(handle, OUTPUT)
            writer.writeheader()
            writer.writerows(sorted(rows, key=lambda r: (r["policy_id"], int(r["month"]))))


if __name__ == "__main__":
    main()
