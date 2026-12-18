#!/usr/bin/env python3
"""Independent, docs-only one-holding default-cost replication."""
import argparse
import calendar
import csv
from datetime import date
from decimal import Decimal, ROUND_HALF_UP
from math import isclose, log1p
from pathlib import Path

import yaml

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
STARTER = ROOT / "examples/starter/model/config"
CFG = yaml.safe_load((HERE / "inputs.yaml").read_text())
CLOSE = CFG["valuation_date"]


def table(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(row for row in f if not row.startswith("#")))


def input_table(name, field):
    rows = table(STARTER / "us/naic" / f"{name}.csv")
    return {(r["rating"], float(r["wal_at_valuation"])): float(r[field]) for r in rows}


K = {(r["scale"], r["rating"]): r["pbr_rating"]
     for r in table(ROOT / "tables/USA_Assets/vm20_table_k.csv")}
BASE = input_table("default_costs", "rate")
CURRENT = input_table("current_spreads", "spread")
LONG = input_table("long_term_spreads", "spread")


def month_end(index):
    # asset_classes.md §2.1: projection month 1 is the calendar month after close.
    year, mm = divmod(CLOSE.year * 12 + CLOSE.month - 1 + index, 12)
    return date(year, mm + 1, calendar.monthrange(year, mm + 1)[1])


def month_number(d):
    # asset_classes.md §2.1: a date stays in the month that holds it.
    return 12 * (d.year - CLOSE.year) + d.month - CLOSE.month


def year_number(month):
    # asset_classes.md §2.1 + ebs.md §3.4, clock convention in ASSUMED.md A2.
    return (month - 1) // 12 + 1


def month_rate(annual):
    # asset_classes.md §2.1 and ebs.md §3.4: annual survival to one twelfth.
    return 1 - (1 - annual) ** (1 / 12)


def sba(rating, year, phase, sba_rows=None):
    # Synthetic rows in inputs.yaml; see ASSUMED.md A3.
    rows = (sba_rows or CFG["sba"]["synthetic_tables"])[rating]

    def components(y):
        # ebs.md §3.4: scale downgrade only and round to whole bp; tie rule A3.
        el = rows["expected_loss"][y - 1]
        dg = rows["downgrade"][y - 1]
        applied = int((Decimal(dg) * Decimal(str(phase))).quantize(
            Decimal("1"), rounding=ROUND_HALF_UP))
        return el, dg, applied, (el + applied) / 10_000

    el, dg, applied, combined = components(year)
    # ebs.md §3.4: (1 - annualized cost for year y)^y.
    remaining = (1 - combined) ** year
    prior = 1.0 if year == 1 else (1 - components(year - 1)[3]) ** (year - 1)
    # ebs.md §3.4: conditional-year loss from successive shares, floored at zero.
    return dict(synthetic_expected_loss_bps=el, synthetic_downgrade_bps=dg,
                applied_downgrade_bps=applied, bma_annualized_combined=combined,
                bma_yearend_share=remaining, bma_prior_yearend_share=prior,
                annual_default=max(0, 1 - remaining / prior))


def vm20_reconciled_spread(key):
    # Post-source reconciliation only. The baseline and benchmark data remain synthetic.
    a = BASE[key]
    return min(2*a, max(-a, 0.25*(CURRENT[key] - LONG[key])))


def applicable_cost(basis, name, instrument, new, month, age, phase, alignment, sba_rows):
    projection_year = year_number(month)
    grade = ("documented_formula_written_inputs")
    row = dict(downgrade_phase=phase, rating=instrument["rating"],
               applied_downgrade_bps=0, evidence=grade)
    if basis in {"projection_par", "projection_payments"}:
        # asset_classes.md §2.3: holding's own rate, else class rate, times multiplier.
        default = instrument["own_default"]
        if default is None:
            default = CFG["projection_defaults"]["class_rates"][name]
        row["annual_default"] = default * CFG["projection_defaults"]["multipliers"][
            projection_year - 1]
    elif basis in {"ebs_sba_tables", "ebs_sba_prescribed"}:
        # ebs.md §3.4: held at close uses projection year; purchased reads from purchase.
        lookup_year = year_number(age) if new else projection_year
        row.update(evidence="shipped_BMA_rows" if sba_rows else "synthetic_BMA_rows",
                   bma_lookup_year=lookup_year,
                   **sba(instrument["rating"], lookup_year, phase, sba_rows))
    elif basis == "ebs_sba_rating":
        # ebs.md §3.4: own default if present, otherwise rating/fallback; no downgrade.
        default = instrument["own_default"]
        rates = CFG["sba"]["alternative_rates"]
        row["annual_default"] = (default if default is not None else
                                 rates.get(instrument["rating"], CFG["sba"]["other_rating_rate"]))
    elif basis.startswith("us_vm20"):
        # asset_classes.md §7: Table K rating; principal weighted remaining life.
        # ASSUMED.md A4: both fixtures are full principal balloons at exactly 5 years.
        rating = f'PBR{K[instrument["scale"], instrument["rating"]]}'
        wal = instrument["term_months"] / 12
        key = rating, wal
        # asset_classes.md §7: spread and maximum net spread grade by projection year,
        # and only starting holdings carry maximum net spread.
        weight = max(0, 4 - projection_year) / 3
        base = BASE[key] if basis != "us_vm20_no_tables" else 0
        spread, max_spread = 0, 0
        if basis == "us_vm20_illustrative":
            # ASSUMED.md A5: illustrative spread proxy and direct scenario adjustment.
            spread = max(0, CURRENT[key] - LONG[key])
            max_spread = 0 if new else CFG["vm20"]["synthetic_maximum_net_spread"][name]
            if alignment != "original":
                spread = vm20_reconciled_spread(key)
                bbb = "PBR9", wal  # one holding, hence threshold WAL equals this holding's WAL
                threshold = CURRENT[bbb] - BASE[bbb] - vm20_reconciled_spread(bbb) - 0.001
                net = instrument["oas"] - base - spread  # zero investment expense
                max_spread = 0 if new else max(0, net - threshold)
            row.update(vm20_current_spread_input=CURRENT[key], vm20_long_term_spread_input=LONG[key],
                       opening_oas_input=instrument["oas"] if not new else None,
                       threshold_wal_input=None if new else wal,
                       evidence=("illustrative_unverified_spread_and_cap" if alignment == "original"
                                 else "reconciled_VM20_on_made_up_NAIC_tables"))
        else:
            # ASSUMED.md A5: no OAS cohort and no threshold adjustment for these two cases.
            row["evidence"] = ("starter_Table_A_no_spread_inputs_no_OAS"
                               if basis == "us_vm20_baseline" else "no_tables_no_OAS")
        row.update(pbr_rating=rating, wal_years=wal, vm20_grade=weight,
                   vm20_baseline=base, vm20_spread_ungraded=spread,
                   vm20_max_net_spread_ungraded=max_spread,
                   annual_default=base + weight * (spread + max_spread))
        if alignment == "engine" and instrument["own_default"] is not None:
            # Diagnostic product convention, not a claim about the prescribed basis.
            row.update(annual_default=instrument["own_default"],
                       vm20_max_net_spread_ungraded=0,
                       evidence="reconciled_VM20_holding_override")
    return row


def run_case(case, name, basis, new=False, phase=None, alignment="original", sba_rows=None):
    inst = CFG["holdings"][name].copy()
    buy_date = CFG["new_money"]["cash_date"] if new else inst["historical_purchase"]
    start = month_number(buy_date) if new else 0
    # asset_classes.md §6 strategy paragraph: buys at par with specified trading cost.
    # ASSUMED.md A1: one specified net inflow and otherwise zero spare cash.
    if new:
        strategy = CFG["new_money"]
        assert month_end(start) == buy_date and start > 0 and name == "bond"
        assert strategy["strategy"] == "invest_new_money" and strategy["cash_floor"] == 0
        par = strategy["spare_cash"] * strategy["bond_weight"] / (
            1 + strategy["trading_cost_bps"] / 10_000)
        # ASSUMED.md A1: semiannual par coupon at a flat annual effective spot plus spread.
        pricing = strategy["pricing"]
        inst["coupon"] = inst["frequency"] * (
            (1 + pricing["flat_annual_effective_spot"] + pricing["spread"])
            ** (1 / inst["frequency"]) - 1)
        inst["own_default"] = None
    else:
        par = inst["par"]
    book, accrued, survival = par, 0.0, 1.0
    # asset_classes.md §§2.1–2.2: opening defaults first; trading at month end.
    # ASSUMED.md A2: exposure month 1 for a purchase is the next calendar month.
    months = range(start if new else 1, CFG["months"] + 1)
    for month in months:
        common = dict(case=case, instrument=name, basis=basis, close_date=CLOSE,
                      activity_date=month_end(month), purchase_date=buy_date,
                      projection_month=month, projection_year=year_number(month),
                      exposure_month=month - start, downgrade_phase=phase)
        if basis in {"ebs_standard", "us_legacy_formula"}:
            # ebs.md §4 and us_statutory.md legacy reserve sections: liability formulas
            # without a holding default write-down. Blank amounts are not modeled zeroes.
            yield dict(**common, rating=inst["rating"], evidence="not_applicable_liability_basis")
            continue
        age = month - start
        if age == 0:
            # asset_classes.md §2.1: purchase follows opening default timing.
            yield dict(**common, evidence="purchase_at_month_end", rating=inst["rating"],
                       end_par=par, end_book=book, end_accrued=accrued, purchase_par=par)
            continue
        common.update(applicable_cost(basis, name, inst, new, month, age, phase, alignment, sba_rows))
        monthly = month_rate(common["annual_default"])
        opening_par, opening_book, opening_accrued = par, book, accrued
        # asset_classes.md §§2.1–2.2: opening par, book and accrued share a decrement.
        if basis != "projection_payments":
            loss = monthly * (book + accrued)
            par, book, accrued = (value * (1 - monthly) for value in (par, book, accrued))
        else:
            # asset_classes.md §2.2 step 10: contractual balances and payment survival.
            survival *= 1 - monthly
        # asset_classes.md §§2.1–2.2: interest accrues on par. ASSUMED.md A4: par
        # book means no amortization, interest-only loan has no scheduled principal here.
        interest = par * inst["coupon"] / 12
        accrued += interest
        due, coupon = 0, 0
        if age % (12 // inst["frequency"]) == 0:
            due = accrued
            coupon, accrued = due, 0
        if basis == "projection_payments":
            coupon = coupon * survival
            loss = due - coupon
        yield dict(**common, monthly_default=monthly, opening_par=opening_par,
                   opening_book=opening_book, opening_accrued=opening_accrued,
                   end_par=par, end_book=book, end_accrued=accrued, monthly_loss=loss,
                   coupon_before_payment_haircut=due, coupon_paid=coupon,
                   payment_survival=survival if basis == "projection_payments" else None)


def scenarios(alignment="original"):
    for name in CFG["holdings"]:
        for basis in ("projection_par", "projection_payments", "ebs_sba_rating",
                      "us_vm20_no_tables", "us_vm20_baseline", "us_vm20_illustrative",
                      "ebs_standard", "us_legacy_formula"):
            yield from run_case("starting", name, basis, alignment=alignment)
        for phase in CFG["sba"]["phase_ins"]:
            yield from run_case("starting", name, "ebs_sba_tables", phase=phase)
    for phase in CFG["sba"]["phase_ins"]:
        yield from run_case("new_money", "bond", "ebs_sba_tables", new=True, phase=phase)
    for basis in ("us_vm20_illustrative", "ebs_sba_rating"):
        yield from run_case("new_money", "bond", basis, new=True, alignment=alignment)



def prescribed_sba_cases():
    # Supplementary post-source tie-out only: these are NOT builder-eligible inputs.
    path = ROOT / "regimes/ebs/tables"
    mapping = {r["rating"]: r["column"] for r in table(path / "dd_rating_columns.csv")}
    rows = {"BBB": {}, "CM2": {}}
    for component in ("expected_loss", "downgrade"):
        data = table(path / f"dd_sr_unsecured_{component}.csv")
        for rating in rows:
            by_year = sorted((int(r["projection_year"]), int(Decimal(r["rate"])*10_000))
                             for r in data if r["rating"] == mapping[rating])
            assert [y for y, _ in by_year] == list(range(1, 21))
            rows[rating][component] = [v for _, v in by_year]
    for case, instrument in (("starting", "bond"), ("starting", "loan"), ("new_money", "bond")):
        for phase in CFG["sba"]["phase_ins"]:
            yield from run_case(case, instrument, "ebs_sba_prescribed", new=case == "new_money",
                                phase=phase, sba_rows=rows)


def verify(rows, alignment="original"):
    index = {(r["case"], r["instrument"], r["basis"], r["downgrade_phase"],
              r["projection_month"]): r for r in rows}
    assert len(index) == len(rows) == 1231

    def get(month, basis, name="bond", phase=None, case="starting"):
        return index[case, name, basis, phase, month]

    def near(a, b):
        assert isclose(a, b, abs_tol=1e-10, rel_tol=1e-10), (a, b)

    # Independent anchor points from the written tables and inputs.
    assert "monthly_loss" not in get(14, "ebs_sba_tables", phase=0.375, case="new_money")
    assert get(14, "ebs_sba_tables", phase=0.375, case="new_money")["purchase_par"] == 1e6
    assert get(13, "ebs_sba_tables", phase=0.375)["bma_lookup_year"] == 2
    for month, lookup in ((15, 1), (26, 1), (27, 2), (39, 3)):
        r = get(month, "ebs_sba_tables", phase=0.375, case="new_money")
        assert r["bma_lookup_year"] == lookup
    near(get(15, "ebs_sba_tables", phase=0.375, case="new_money")["annual_default"], .0021)
    # 20 * .375 = 7.5 bp -> 8; 24 * .375 = 9 bp.
    near(get(13, "ebs_sba_tables", phase=0.375)["annual_default"],
         1 - (1 - .0026) ** 2 / (1 - .0021))
    near(get(1, "ebs_sba_tables", "loan", 0)["annual_default"], .0021)
    near(get(1, "ebs_sba_tables", "loan", 1)["annual_default"], .0033)
    near(get(1, "ebs_sba_rating")["annual_default"], .012)
    near(get(1, "ebs_sba_rating", "loan")["annual_default"], .008)
    near(get(15, "ebs_sba_rating", case="new_money")["annual_default"], .005)
    near(get(1, "projection_par", "loan")["annual_default"], .018)
    cut = get(6, "projection_payments")
    near(cut["monthly_loss"], 24_000 * (1 - .988 ** .5))
    near(cut["end_par"], 1e6)
    assert get(1, "us_vm20_baseline")["pbr_rating"] == "PBR9"
    assert get(1, "us_vm20_baseline", "loan")["pbr_rating"] == "PBR10"
    near(get(1, "us_vm20_baseline", "loan")["annual_default"], .0018)
    if alignment == "original":
        for month, expected in ((1, .0045), (13, .0035), (25, .0025), (37, .0015)):
            near(get(month, "us_vm20_illustrative")["annual_default"], expected)
            near(get(month, "us_vm20_no_tables")["monthly_loss"], 0)
        near(get(15, "us_vm20_illustrative", case="new_money")["annual_default"], .0015 + .001 * 2/3)
    else:
        near(get(1, "us_vm20_illustrative", "loan")["vm20_max_net_spread_ungraded"], .0137)
        for month, grade in ((1, 1), (13, 2/3), (25, 1/3), (37, 0)):
            near(get(month, "us_vm20_illustrative", "loan")["annual_default"], .0018 + .01395 * grade)
            near(get(month, "us_vm20_illustrative")["annual_default"],
                 .012 if alignment == "engine" else .0015 + .01225 * grade)
        near(get(15, "us_vm20_illustrative", case="new_money")["annual_default"], .0015 + .00025 * 2/3)
    for r in rows:
        if "monthly_loss" not in r or r["basis"] == "projection_payments":
            continue
        # With no principal or book amortization, ending book is opening book less write-down.
        near(r["end_book"], r["opening_book"] * (1 - r["monthly_default"]))
        near(12 * log1p(-r["monthly_default"]), log1p(-r["annual_default"]))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--alignment", choices=("original", "silent", "engine"), default="original")
    parser.add_argument("--output", type=Path)
    parser.add_argument("--include-prescribed", action="store_true")
    args = parser.parse_args()
    path = args.output or HERE / ("default_basis.csv" if args.alignment == "original"
                                  else f"default_basis_{args.alignment}.csv")
    rows = list(scenarios(args.alignment))
    verify(rows, args.alignment)
    if args.include_prescribed:
        if not args.output:
            parser.error("--include-prescribed requires a separate --output")
        supplemental = list(prescribed_sba_cases())
        assert len(supplemental) == 393
        rows.extend(supplemental)
    fields = list(dict.fromkeys(field for row in rows for field in row))
    with path.open("w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=fields)
        writer.writeheader()
        writer.writerows(rows)
    print(f"Verified {len(rows)} rows and wrote {path}")


if __name__ == "__main__":
    main()
