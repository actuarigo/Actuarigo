"""Monthly independent ISWL projection. See ASSUMED.md for unresolved mechanics."""
import csv
import math
from pathlib import Path

import yaml
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[2]))  # check/, for _lib
from _lib import costitems as cost  # noqa: E402

# All section references are to docs/actuarial/products/interest_sensitive_whole_life.md.


def read_csv(path):
    with path.open() as stream:
        return list(csv.DictReader(line for line in stream if not line.startswith("#")))


def read_yaml(path):
    return yaml.safe_load(path.read_text())


def month_index(date):
    return int(date[:4]) * 12 + int(date[5:7]) - 1


def by_year(values, year):
    return values[min(year - 1, len(values) - 1)] if values else 0.0


def bounds(value, floor, cap):
    return min(max(value, floor), cap)


def project(folder):
    config = read_yaml(folder / "projection.yaml")
    [line] = config["lines_of_business"]
    ass = read_yaml(folder / line["assumptions"])
    [p] = read_csv(folder / line["inforce"])
    av = ass["interest_sensitive_whole_life"]
    credit = av["accumulation_rate"]
    charges = av
    expenses = dict(per_policy=cost.expense(ass, "maintenance", "per_policy"), inflation=cost.expense_inflation(ass),
                    premium=cost.expense(ass, "maintenance", "premium"), av=cost.expense(ass, "maintenance", "account_value"),
                    premium_tax=cost.premium_tax(ass), acq_premium=cost.expense(ass, "acquisition", "premium"))
    comm = dict(first=cost.commission(ass, "premium", "first"), renewal=cost.commission(ass, "premium", "renewal", []),
                first_av=cost.commission(ass, "account_value", "first"), renewal_av=cost.commission(ass, "account_value", "renewal", []))
    rates = {}
    for filename in (ass["mortality"]["table"], av["coi"]["table"]):
        rates[filename] = {int(row["policy_year"]): float(row["rate"]) for row in read_csv(folder / filename)
                           if row["issue_age"] == p["issue_age"]}
    treaty = None
    if "reinsurance" in line:
        [treaty] = read_yaml(folder / line["reinsurance"])["treaties"]
        yrt_rates = {int(r["policy_year"]): float(r["rate"]) for r in read_csv(folder / treaty["rates"]["table"])}
    [rider] = [r for r in ass.get("riders", []) if r["name"] in p.get("riders", "").split("|")] or [None]
    # §2.1 "Blank: the fund"; "Blank: 0"; position "after that day's transactions."
    fund = float(p["account_value"])
    guaranteed = float(p.get("guaranteed_fund", fund))
    additions = float(p.get("increased_face", 0))
    count, face, modal = map(float, (p["policy_count"], p["face"], p["modal_premium"]))
    loan = float(p.get("loan_balance", 0))
    if loan:
        assert ass["policy_loans"]["loan_basis"] == "account_value"
    if rider:
        rider_amount = float(p["rider_amounts"])
        rider_claim_rate = float(read_csv(folder / rider["claim_rate"]["table"])[0]["rate"])
        rider_premium_rate = float(read_csv(folder / rider["premium_per_1000"]["table"])[0]["rate"])
    term_months = 12 * int(p["pay_years"])
    frequency = {"monthly": 1, "quarterly": 3}[p["premium_mode"]]
    months_completed = month_index(config["valuation_date"]) - month_index(p["issue_date"]) + 1
    timing = config["cash_flow_timing"]
    floor, cap = credit["floor"], credit["ceiling"]
    period = credit["guarantee_months"]
    factor = av.get("death_benefit_fund_factor", 1)
    mva = av.get("market_value_adjustment")
    loan_rate = float(p.get("loan_rate", 0))
    collateral_rate = ass.get("policy_loans", {}).get("credited_rate_on_collateral", 0)
    discount = ass["discount_rate"]
    rows = []

    def death_base(value):
        # §3.1 "The greater of the base sum assured and fund × fund factor" or
        # "base sum assured + fund, and at least fund × fund factor."
        return max(face + (value if p["db_option"] == "B" else 0), value * factor)

    def surrender(value, collateral, policy_month, frac, declared):
        # §3.3 "((1 + accumulation rate) / (1 + market rate))^(years left) − 1";
        # "After a period that does not renew, the adjustment is zero."
        adjustment = 0
        if mva and (mva.get("renews", True) or policy_month < period):
            years_left = (period - policy_month % period - frac) / 12
            adjustment = bounds(((1 + declared) / (1 + mva["market_rate"]["rate"])) ** years_left - 1,
                                mva["floor"], mva["cap"])
        # §3.2 "fund × (1 + market value adjustment) × (1 − surrender charge for the policy year)";
        # within the premium-paying period "multiplied by the factor while paying."
        sc = by_year(av["surrender_charge_by_policy_year"], policy_month // 12 + 1)
        cash_factor = av.get("surrender_value_factor_while_paying", 1) if policy_month < term_months else 1
        before = max(0, value * (1 - sc)) * cash_factor
        paid = max(0, (value + (value - collateral) * adjustment) * (1 - sc)) * cash_factor
        return paid, value - before, paid - before, adjustment

    for offset in range(config["horizon_years"] * 12):
        pm = months_completed + offset
        py, within_year = pm // 12 + 1, pm % 12
        # §3.1 (ordered step 1) "in-force credited rate, held between the guaranteed minimum
        # and the ceiling ... At the start of each later guarantee period the rate is reset."
        if offset == 0:
            rate = bounds(float(p["credited_rate"]) if p["credited_rate"] else
                          credit["stub" if pm % period else "renewal"]["rate"], floor, cap)
        elif pm % period == 0:
            rate = bounds(credit["renewal"]["rate"], floor, cap)

        # §3 step 2 "A premium due this month is added to the fund, less the premium load
        # for the policy year ... on each scheduled date within its paying years."
        base_premium = modal if pm < term_months and pm % frequency == 0 else 0.0
        load = base_premium * by_year(charges["premium_load_by_policy_year"], py)
        # §3 steps 3–5 "death benefit on the fund at the start ... less that fund, and at
        # least zero"; guaranteed fund COI "on its own net amount at risk".
        nar = max(0, death_base(fund) - fund)
        coi_table = av["coi"]["table"]
        coi_rate = max(0, rates[coi_table][py] * av["coi"]["scalar"])
        # §3 conversions "net amount at risk × annual rate per 1,000 / 1,000 / 12".
        regular_coi = nar * coi_rate / 12000
        g_coi = max(0, death_base(guaranteed) - guaranteed) * coi_rate / 12000
        fee = charges["policy_fee_monthly"]
        # §3 step 4 "one twelfth of the annual charge on the fund";
        # step 5 "same premium, load, fee and charge": the same annual rate on each own opening fund.
        av_fee = fund * charges["pct_of_fund_annual"] / 12
        available = fund + base_premium - load
        requested = regular_coi + fee + av_fee
        exhausted = available <= requested
        # §3 step 4 "they are cut back to what is there"; assumed proportional when binding.
        haircut = min(1, max(0, available) / requested) if requested else 1
        start_fund = max(0, available - requested)
        start_guaranteed = max(0, guaranteed + base_premium - load - g_coi - fee - guaranteed * charges["pct_of_fund_annual"] / 12)

        def credited(frac):
            # §3 "Monthly interest factor ... (1 + annual rate)^(1/12)".
            # §1 loan "accruing at a loan rate, with the collateral held in the fund."
            collateral = min(start_fund, loan)
            return ((start_fund - collateral) * (1 + rate) ** (frac / 12)
                    + collateral * (1 + collateral_rate) ** (frac / 12))

        timing_fund = credited(timing)
        collateral_timing = min(start_fund, loan) * (1 + collateral_rate) ** (timing / 12)
        collateral_end = min(start_fund, loan) * (1 + collateral_rate) ** (1 / 12)
        end_pre_conversion = credited(1)
        g_end = start_guaranteed * (1 + av["guaranteed_rate"]) ** (1 / 12)
        # The exit settles at cash flow timing; the collateral still starts at the monthiversary.
        loan_timing = loan * (1 + loan_rate) ** (timing / 12)
        loan_end = loan * (1 + loan_rate) ** (1 / 12)
        # §3 conversions "1 − (1 − annual rate)^(1/12)". Step 6 "Lapses ... times the
        # policies that did not die"; step 4 "Every policy ... then leaves".
        mort_table = ass["mortality"]["table"]
        qx = rates[mort_table][py] * ass["mortality"]["scalar"]
        lapse = by_year(ass["lapse"]["rates_by_policy_year"], py)
        deaths = count * (1 - (1 - qx) ** (1 / 12))
        lapses = (count - deaths) * (1 if exhausted else 1 - (1 - lapse) ** (1 / 12))
        survivors = count - deaths - lapses
        # §3.1 "The increased sum assured is added to either"; §3.2 "increased sum assured ×
        # cash value rate"; §2.2 "A blank purchase rate is 1 ... a blank cash value rate is
        # the purchase rate," so no age interpolation is needed with this constant.
        pure_db = death_base(timing_fund) + additions
        pure_csv, sc_dollars, mva_dollars, adjustment = surrender(timing_fund, collateral_timing, pm, timing, rate)
        timing_cv = pure_csv + additions
        # Cap each loan recovery at the exit benefit; the pending loan fix note specifies the timing.
        loan_death = min(loan_timing, pure_db) * deaths
        loan_lapse = min(loan_timing, timing_cv) * lapses
        # §3 step 10 "fund less the guaranteed fund ... zero unless that is above zero";
        # "it leaves the fund and buys excess interest / purchase rate."
        opening_excess = max(0, fund - guaranteed)
        preconversion_excess = max(0, end_pre_conversion - g_end)
        paid_to_pua = preconversion_excess if within_year == 11 else 0.0
        end_fund = end_pre_conversion - paid_to_pua
        end_additions = additions + paid_to_pua
        next_rate = (bounds(credit["renewal"]["rate"], floor, cap)
                     if (pm + 1) % period == 0 else rate)
        end_cv_gross = surrender(end_fund, collateral_end, pm + 1, 0, next_rate)[0] + end_additions

        # §1 "Accidental death ... riders"; §2.2 "Each rider's kind, rates, premium and term".
        # §7 "the rider's premiums, claims and policies in force; the line's premiums,
        # death benefits and commissions"; the overview does not give rider formulas.
        rider_prem = rider_amount / 1000 * rider_premium_rate * frequency / 12 * count if rider and base_premium else 0.0
        rider_claims = rider_amount * count * (1 - (1 - rider_claim_rate) ** (1 / 12)) if rider else 0.0
        premiums = base_premium * count + rider_prem
        db = pure_db * deaths + rider_claims
        surrenders = lapses * timing_cv
        # §3 step 11 "maintenance per policy: the annual amount times the inflation
        # index, divided by 12, times the policies in force"; "maintenance on the fund:
        # the annual share, divided by 12, times the fund."
        inflation = (1 + expenses["inflation"]) ** (offset / 12)
        maint = (expenses["per_policy"] * inflation + expenses["av"] * fund) * count / 12
        prem_exp = premium_tax = acquisition = 0.0
        prem_exp = premiums * expenses["premium"]
        premium_tax = premiums * expenses["premium_tax"]
        # §3 step 11 "in the issue month, and the share of premium on first-year premiums";
        # this in-force projection starts after issue for both cases.
        acquisition = premiums * expenses["acq_premium"] * (py == 1)
        # §3 step 11 "upfront share of premiums in policy year 1 ... first trail rate
        # applying in policy year 2"; on the fund "annual shares divided by 12."
        upfront = (comm["first"] * premiums + comm["first_av"] * fund * count / 12
                   if py == 1 else 0.0)
        trail = (by_year(comm["renewal"], py - 1) * premiums
                 + by_year(comm["renewal_av"], py - 1) * fund * count / 12
                 if py >= 2 else 0.0)
        total_expenses = maint + prem_exp + acquisition + premium_tax
        # §3 step 12 "premiums, less death benefits, lapse payments, expenses and
        # commissions ... discounted from the cash flow timing".
        net = premiums - db - surrenders - total_expenses - upfront - trail + loan_death + loan_lapse
        df = (1 + discount) ** (-(offset + timing) / 12)
        df_end = (1 + discount) ** (-(offset + 1) / 12)

        # §1 identifies YRT, but not its formulas. Both recoveries and premium use opening NAR.
        ceded_prem = ceded_db = ceded_bom = 0.0
        if treaty:
            ceded_bom = max(0, death_base(fund) + additions - treaty["excess_of_retention"])
            ceded_prem = ceded_bom * yrt_rates[py] * treaty["rates"]["scalar"] * count / 12000
            ceded_db = ceded_bom * deaths

        cal_month = month_index(config["valuation_date"]) + offset + 1
        # §3 end "account value ... fund plus the increased sum assured's cash value";
        # cash value takes the factors "of the policy month that follows."
        row = dict(
            policy_id=p["id"], scenario=1, month=offset + 1,
            calendar_month=f"{cal_month // 12:04}-{cal_month % 12 + 1:02}",
            policy_year=py, policy_month=pm + 1, inforce_bom=count, inforce_eom=survivors,
            deaths=deaths, lapses=lapses, qx_annual=qx, lapse_annual=lapse,
            base_sum_assured=face, net_amount_at_risk=nar, credited_rate=rate, coi_rate=coi_rate,
            fund_factor_controls=int(timing_fund * factor > face + (timing_fund if p["db_option"] == "B" else 0)),
            premiums=premiums, base_premiums=base_premium * count,
            front_end_loads=load * count, coi_charges=regular_coi * haircut * count,
            policy_fees=fee * haircut * count, fund_charges=av_fee * haircut * count,
            death_benefit_per_policy=pure_db, death_benefits=db, surrenders=surrenders,
            surrender_charges=lapses * sc_dollars,
            market_value_adjustment_rate=adjustment, market_value_adjustments=lapses * mva_dollars,
            cash_value_per_policy_at_timing=timing_cv, cash_value_per_policy_eom=end_cv_gross,
            cash_value_eom=survivors * end_cv_gross, cash_value_before_loan_eom=end_cv_gross,
            account_value_bom=count * (fund + additions), account_value_eom=survivors * (end_fund + end_additions),
            av_interest_credited=survivors * (end_pre_conversion - start_fund)
            + (deaths + lapses) * (timing_fund - start_fund),
            fund_eom=survivors * end_fund, guaranteed_fund_eom=survivors * g_end,
            excess_interest=survivors * (preconversion_excess - opening_excess),
            excess_interest_eom=survivors * preconversion_excess,
            dividends_to_pua=survivors * paid_to_pua,
            pua_purchased=survivors * paid_to_pua, pua_inforce_eom=survivors * end_additions,
            pua_death_benefits=deaths * additions, pua_surrenders=lapses * additions,
            pua_cash_value_per_policy_eom=end_additions,
            pua_cash_value_eom=survivors * end_additions,
            pua_cash_value_change=survivors * end_additions - count * additions,
            maintenance_expenses=maint, premium_expenses=prem_exp, acquisition_expenses=acquisition,
            premium_tax=premium_tax, expenses=total_expenses, commissions=upfront + trail,
            upfront_commissions=upfront, trail_commissions=trail, commission_chargebacks=0.0,
            rider_premiums=rider_prem, rider_claims=rider_claims, rider_inforce_bom=count if rider else 0,
            rider_inforce_eom=survivors if rider else 0,
            loan_balance_bom=loan * count, loan_balance_eom=loan_end * survivors,
            loan_interest=(loan_end - loan) * survivors + (loan_timing - loan) * (deaths + lapses),
            loan_death_offset=loan_death, loan_surrender_offset=loan_lapse,
            loan_netting=loan_death + loan_lapse,
            collateral_value_eom=survivors * collateral_end,
            collateral_interest=survivors * (collateral_end - loan)
            + (deaths + lapses) * (collateral_timing - loan),
            pua_face_bom=count * additions, death_benefit_per_policy_bom=death_base(fund) + additions,
            av_premiums=base_premium * count,
            av_released_deaths=timing_fund * deaths, av_released_surrenders=timing_fund * lapses,
            ceded_premiums=ceded_prem, ceded_death_benefits=ceded_db,
            net_retained_cash_flow=net + ceded_db - ceded_prem,
            discount_factor_bom=(1 + discount) ** (-offset / 12),
            discount_factor_mid=df, discount_factor_eom=df_end, net_cash_flow=net,
            cash_value_bom=count * (surrender(fund, loan, pm, 0, rate)[0] + additions),
            ceded_nar_bom=count * ceded_bom,
            net_premiums=premiums - ceded_prem, net_death_benefits=db - ceded_db, net_surrenders=surrenders,
            pv_premiums=premiums * df, pv_death_benefits=db * df, pv_surrenders=surrenders * df,
            pv_expenses=total_expenses * df, pv_commissions=(upfront + trail) * df,
            pv_net_cash_flow=net * df,
        )
        assert math.isclose(row["inforce_eom"] + row["deaths"] + row["lapses"], row["inforce_bom"])
        assert all(math.isfinite(x) for x in row.values() if isinstance(x, (int, float)))
        rows.append(row)
        fund, guaranteed, additions, count, loan = end_fund, g_end, end_additions, survivors, loan_end

    # §4 projection reserve: "present value of future death benefits, lapse payments,
    # expenses and commissions less premiums ... with no floor"; truncate at input horizon.
    future_at_valuation = 0.0
    for row in reversed(rows):
        row["projection_reserve_eom"] = future_at_valuation / row["discount_factor_eom"]
        future_at_valuation -= row["pv_net_cash_flow"]
        opening_df = (1 + discount) ** (-(row["month"] - 1) / 12)
        row["projection_reserve_bom"] = future_at_valuation / opening_df
    return rows


def main(case):
    import argparse

    parser = argparse.ArgumentParser(description=f"Project the ISWL {case} policy from materialized inputs")
    parser.add_argument("input_directory", type=Path, help="Parent directory created by inputs.py")
    parser.add_argument("--output", type=Path, default=Path(__file__).with_name(f"{case}.csv"))
    args = parser.parse_args()
    rows = project(args.input_directory / case)
    with args.output.open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=rows[0].keys(), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    print(f"{rows[0]['policy_id']}: {len(rows)} months, {len(rows[0])} columns -> {args.output}")
