"""Independent NAIC Model 808 and 805 minima. No reserve fields are read."""
import argparse
from calendar import monthrange
import csv
from datetime import date
from decimal import Decimal, ROUND_HALF_UP
from functools import lru_cache
from pathlib import Path

from cases import CMT, FEATURED, HERE, HORIZON, ROOT, TYPICAL, VALUATION, cohort, starter

MORTALITY = ROOT / "tables/USA_Mortality"
VALUATION_DATE = date.fromisoformat(VALUATION)


def read(path, table=False):
    with Path(path).open(newline="") as f:
        yield from csv.DictReader(row for row in f if not table or not row.startswith("#"))


def write(path, rows):
    fields = list(dict.fromkeys(k for row in rows for k in row))
    with Path(path).open("w", newline="") as f:
        out = csv.DictWriter(f, fields, lineterminator="\n")
        out.writeheader()
        for row in rows:
            out.writerow({k: format(v, ".12g") if isinstance(v, float) else v for k, v in row.items()})


def months_at_valuation(record):
    issue = date.fromisoformat(record["issue_date"])
    # FDA, FIA and WL product §2.1 move issue to month start.
    return (VALUATION_DATE.year - issue.year) * 12 + VALUATION_DATE.month - issue.month + 1


def eom(projected_month):
    year, month0 = divmod(VALUATION_DATE.year * 12 + VALUATION_DATE.month - 1 + projected_month, 12)
    return date(year, month0 + 1, monthrange(year, month0 + 1)[1]).isoformat()


@lru_cache
def life_table(name):
    if name.startswith("1980"):
        return {(r["sex"], r["smoker"], int(r["attained_age"])): float(r["rate"])
                for r in read(MORTALITY / (name + ".csv"), table=True)}
    return {(r["sex"], r["smoker"], r["uw_class"], int(r["issue_age"]), int(r["policy_year"])): float(r["rate"])
            for r in read(MORTALITY / (name + ".csv"), table=True)}


def life_q(table_name, r, year0):
    # Model 808 §5c(H)(6): use the mortality basis specified for the policy.
    # Starter nonforfeiture bands provide specific tables; their headers specify
    # continuation by attained age for 2017. The terminal annual q equals one.
    issue = int(r["issue_age"])
    sex = r["sex"]
    smoker = {"nonsmoker": "NS", "smoker": "SM"}[r["smoker"]]
    table = life_table(table_name)
    if table_name.startswith("1980"):
        return table[sex, smoker, min(99, issue + year0)]
    if year0 <= 25:
        return table[sex, smoker, r["uw_class"], issue, year0 + 1]
    return table[sex, smoker, r["uw_class"], min(95, issue + year0 - 25), 26]


def udd(q, offset):
    # Model 808 §7 allowance for passage of time; starter fractional_ages=udd.
    return (q / 12) / (1 - offset * q / 12)


def wl_series(r, n, detail=None):
    # Model 808 §5c(H)-(I). Shipped basis selects illustrative bands explicitly,
    # not a prescription of the statutory maxima for these issue cohorts.
    table_name, rate = ("1980_cso_anb", 0.0575) if int(r["issue_date"][:4]) <= 2008 else ("2017_cso_loaded_anb", 0.05)
    age = int(r["issue_age"])
    face = float(r["face"])
    pay = int(r["pay_years"]) * 12
    term = 12 * ((100 if table_name.startswith("1980") else 121) - age)
    v = (1 + rate) ** (-1/12)
    death_pv = [0.] * (term + 1)
    month_end_death_pv = death_pv.copy()
    annuity = [0.] * (term + 1)
    monthly_q = []
    for t in range(term):
        year, offset = divmod(t, 12)
        monthly_q.append(udd(life_q(table_name, r, year), offset))
    # Model 808 §5c(A)-(B), §§3(A), 7. Backward prospective death APV,
    # conditional on survival. Discount deaths to mid-month by default, and
    # keep month-end timing as an independent sensitivity. Premium units
    # come at policy anniversaries and are included at their due instant.
    for t in range(term - 1, -1, -1):
        q = monthly_q[t]
        death_pv[t] = v**.5 * q * face + v * (1 - q) * death_pv[t + 1]
        month_end_death_pv[t] = v * (q * face + (1 - q) * month_end_death_pv[t + 1])
        annuity[t] = int(t % 12 == 0 and t < pay) + v * (1 - q) * annuity[t + 1]
    # Model 808 §5c(A)-(B), starter allowance 1%, 125%, 4% cap.
    net_premium = death_pv[0] / annuity[0]
    cap = 0.04 * face
    expense_allowance = .01 * face + 1.25 * min(net_premium, cap)
    adjusted = (death_pv[0] + expense_allowance) / annuity[0]
    # Independent statutory comparison using the explicit §7 year-end death
    # convention, keeping annual premium timing. It is a sensitivity, not an
    # alternate minimum to maximize against.
    annual_death = [0.] * (term // 12 + 1)
    annual_ann = [0.] * len(annual_death)
    for year in range(term // 12 - 1, -1, -1):
        q = life_q(table_name, r, year)
        annual_death[year] = (q * face + (1 - q) * annual_death[year + 1]) / (1 + rate)
        annual_ann[year] = int(12 * year < pay) + (1 - q) * annual_ann[year + 1] / (1 + rate)
    ann_net = annual_death[0] / annual_ann[0]
    ann_adj = (annual_death[0] + .01 * face + 1.25 * min(ann_net, cap)) / annual_ann[0]
    earlier_benefit = month_end_death_pv[0]
    earlier_adjusted = (earlier_benefit + .01 * face + 1.25 * min(earlier_benefit / annuity[0], cap)) / annuity[0]
    opening = months_at_valuation(r)
    for m in range(n + 1):
        t = opening + m
        alive = t < term
        count = pif(detail, m, float(r["policy_count"])) if alive else 0.
        # Whole life §3.1: use the start after premium and the end of month,
        # then linearly interpolate to the surrender timing. A §3(A) anniversary
        # default uses the value before the premium. Neither is gross premium.
        due_this_month = 0 < m and t - 1 < pay and (t - 1) % 12 == 0
        raw = death_pv[t] - adjusted * annuity[t] if alive else 0.
        value = max(0., raw)
        after_premium = max(0., death_pv[t - 1] - adjusted * (annuity[t - 1] - due_this_month)) if m and t <= term else None
        annual = None
        if t <= term and t % 12 == 0:
            year = t // 12
            annual = max(0., annual_death[year] - ann_adj * annual_ann[year])
        yield dict(id=r["id"], product="whole_life", month=m, date=eom(m), policy_month=t, issue_date=r["issue_date"],
                   issue_age=age, sex=r["sex"], risk_class=r["uw_class"], smoker=r["smoker"],
                   plan=r["plan_code"], mortality_table=table_name, nonforfeiture_rate=rate, premium_end_month=pay,
                   cohort_qx=life_q(table_name, r, t // 12) if alive else None,
                   annual_gross_premium=float(r["modal_premium"]), issue_benefit_pv=death_pv[0],
                   issue_premium_annuity=annuity[0], annual_nf_net_level_premium=net_premium,
                   net_level_premium_cap=cap, expense_allowance=expense_allowance,
                   annual_adjusted_premium=adjusted, remaining_guaranteed_benefit_pv=death_pv[t] if alive else 0.,
                   remaining_unit_premium_pv=annuity[t] if alive else 0.,
                   remaining_adjusted_premium_pv=adjusted * annuity[t] if alive else 0.,
                   zero_candidate=0., raw_value_candidate=raw, minimum_per_policy=value,
                   start_after_premium=after_premium,
                   lapse_timing_minimum_per_policy=(after_premium + value) / 2 if after_premium is not None else None,
                   inforce=count, minimum_total=count * value,
                   year_end_death_minimum_per_policy=annual,
                   month_end_death_minimum_per_policy=max(0., month_end_death_pv[t] - earlier_adjusted * annuity[t]) if alive else None)


def pif(detail, m, default):
    return default if m == 0 or detail is None else float(detail[m]["inforce_eom"])


def cmt_rate(cmt, floor):
    # Model 805 §4(B)(1)-(4); FDA §2.2 CMT option.
    unit = Decimal("0.0005")
    rounded = float((Decimal(str(cmt)) / unit).quantize(Decimal("1"), rounding=ROUND_HALF_UP) * unit)
    return rounded, min(.03, max(floor, rounded - .0125))


def ann_rate(r, timing_month, enhanced):
    if not enhanced:
        return 0, None, None, .01
    start = timing_month // 24 * 24
    reset_year = int(r["issue_date"][:4]) + start // 12
    cmt = .0375 if not start else CMT[max(y for y in CMT if y <= reset_year)]
    rounded, rate = cmt_rate(cmt, .0015)
    return start, cmt, rounded, rate


def ann_move(opening, rate, considered, withdrawals, fee, timing=.5, fee_at_start=False):
    # Model 805 §§4(A), 10; FDA §3.3. Split accumulation at projection
    # cash-flow timing. Return the pre-floor and post-floor candidates.
    g0, g1 = (1 + rate) ** (timing / 12), (1 + rate) ** ((1 - timing) / 12)
    raw = ((opening - fee) * g0 if fee_at_start else opening * g0 - fee) + considered - withdrawals
    return raw * g1, max(0., raw) * g1, max(0., raw)


@lru_cache
def ann_mortality():
    return {(r["sex"], int(r["attained_age"])): float(r["rate"])
            for r in read(MORTALITY / "2012_iam_period_anb.csv", table=True)}


def annual_income_factor(age, sex, monthly=False):
    # Model 805 §5: convert minimum maturity fund to annualized paid-up
    # income on contractual purchase basis. Annual installments in advance
    # are the default. Twelve installments are retained as a sensitivity.
    table = ann_mortality()
    survive, pv = 1., 0.
    if not monthly:
        for x in range(age, 121):
            pv += survive * 1.015 ** (age - x)
            survive *= 1 - table[{"F": "female", "M": "male"}[sex], x]
        return pv
    for m in range((121 - age) * 12):
        yr, offset = divmod(m, 12)
        pv += survive * 1.015 ** (-m/12) / 12
        q = table[{"F": "female", "M": "male"}[sex], age + yr]
        survive *= 1 - udd(q, offset)
    return pv


def ann_series(product, r, n=0, detail=None, enhanced=False):
    opening = months_at_valuation(r)
    terminal = (95 - int(r["issue_age"])) * 12
    issue_premium = float(r["modal_premium"])
    premium_share = .875
    tax_pct = .02 if enhanced else 0.
    annual_fee = 50. if enhanced else 0.
    issue_considerations = (premium_share - tax_pct) * issue_premium
    # Model 805 §4(A), FDA/FIA §2.1: use supplied opening minimum, otherwise
    # roll issue premium forward with no historical withdrawals. Issue premium
    # and start-of-year fees are due on their anniversaries.
    balance = issue_considerations
    for t in range(opening):
        _, _, _, rate = ann_rate(r, t, enhanced)
        open_fee = annual_fee if t % 12 == 0 else 0.
        _, balance, _ = ann_move(balance, rate, 0., 0., open_fee)
    reconstructed = balance
    if r["minimum_cash_value"]:
        balance = float(r["minimum_cash_value"])
    initial = balance
    for m in range(n + 1):
        t = opening + m
        d = detail.get(m, {}) if detail else {}
        projected_rate_month = t - 1 if m else t
        start, cmt, rounded, rate = ann_rate(r, projected_rate_month, enhanced)
        count = pif(detail, m, float(r["policy_count"])) if t < terminal and (not detail or m == 0 or m in detail) else 0.
        opening_balance = balance
        fee, gross, withdrawal = 0., 0., 0.
        raw, timing_balance = balance, balance
        av = float(r["account_value"]) if not m else None
        if m and d and d["inforce_bom"] and float(d["inforce_bom"]):
            bom = float(d["inforce_bom"])
            fee = annual_fee if (t - 1) % 12 == 0 else 0.
            gross = float(d["premiums"]) / bom
            withdrawal = float(d["partial_withdrawals"]) / bom
            raw, balance, timing_balance = ann_move(balance, rate, gross * (premium_share - tax_pct), withdrawal, fee)
            if count > 0:
                av = float(d["account_value_eom"]) / count
        if t >= terminal or (detail and m and not d):
            balance = 0.
        # Model 805 §8: §6 deemed maturity. Assume issue age is exact, latest
        # election is the age-95 anniversary, and "next following" is strict.
        deemed = min(terminal, max(120, (71 - int(r["issue_age"])) * 12))
        candidate6 = floor6 = projected_maturity_fund = ann_factor = income = monthly_income = fixed_rate_monthly_income = None
        if enhanced and t <= deemed and av is not None:
            # Model 805 §6: sensitivity from independently supplied AV as
            # proxy for the paid-up maturity value of prior considerations.
            # Apply the 1% contractual guarantee and maximum +1% discount.
            # This is not a contract-compliance opinion; see ASSUMED.md.
            years = (deemed - t) / 12
            candidate6 = av * (1.01 / 1.02) ** years
            floor6 = max(candidate6, balance)
            # §§4(B), 5: apply the scheduled CMT resets, holding the last rate
            # when no observation is supplied. Keep fixed-rate sensitivity.
            projected_maturity_fund = balance
            fixed_fund = balance
            for u in range(t, deemed):
                _, _, _, future_rate = ann_rate(r, u, enhanced)
                future_fee = annual_fee if u % 12 == 0 else 0.
                _, projected_maturity_fund, _ = ann_move(projected_maturity_fund, future_rate, 0., 0., future_fee)
                _, fixed_fund, _ = ann_move(fixed_fund, rate, 0., 0., future_fee, 0.)
            ann_factor = annual_income_factor(int(r["issue_age"]) + deemed // 12, r["sex"])
            income = projected_maturity_fund / ann_factor
            monthly_factor = annual_income_factor(int(r["issue_age"]) + deemed // 12, r["sex"], monthly=True)
            monthly_income = projected_maturity_fund / monthly_factor
            fixed_rate_monthly_income = fixed_fund / monthly_factor
        yield dict(id=r["id"], product=product, month=m, date=eom(m), policy_month=t,
                   issue_date=r["issue_date"], issue_age=r["issue_age"], sex=r["sex"], plan=r["plan_code"],
                   nonforfeiture_rate=rate, rate_period_start_month=start, rate_period_end_month=start + 24 if enhanced else None,
                   observed_cmt=cmt, rounded_cmt=rounded, premium_share=premium_share, premium_tax_pct=tax_pct,
                   issue_gross_premium=issue_premium, issue_net_considerations=issue_considerations,
                   opening_source="supplied" if r["minimum_cash_value"] else "reconstructed",
                   valuation_opening_minimum=initial, reconstructed_opening_minimum=reconstructed, opening_minimum=opening_balance,
                   premium_this_month=gross, net_considerations_this_month=gross * (premium_share - tax_pct),
                   withdrawals_this_month=withdrawal, fee_this_month=fee, raw_value_candidate=raw, zero_candidate=0.,
                   timing_minimum_per_policy=timing_balance, minimum_per_policy=balance, inforce=count, minimum_total=count * balance,
                   guaranteed_accumulation_rate=.01 if enhanced else None, deemed_maturity_month=deemed if enhanced else None,
                   section_6_pv_sensitivity=candidate6, section_6_floor_sensitivity=floor6,
                   paid_up_maturity_fund=projected_maturity_fund, maturity_income_mortality="2012_iam_period_anb" if enhanced else None,
                   maturity_income_purchase_rate=.015 if enhanced else None,
                   maturity_income_factor=ann_factor, annual_paid_up_income=income,
                   monthly_installment_income_sensitivity=monthly_income,
                   fixed_rate_monthly_income_sensitivity=fixed_rate_monthly_income)


OBS = ("id", "month", "inforce_bom", "inforce_eom", "premiums", "partial_withdrawals", "account_value_eom")


def observations(path, expected_id):
    data = {}
    for row in read(path):
        m = int(row["month"])
        if row["id"] != expected_id or m in data:
            raise ValueError(f"wrong or duplicate observation in {path}, month {m}")
        data[m] = {k: row[k] for k in OBS}
    if not data or sorted(data) != list(range(1, max(data) + 1)):
        raise ValueError(f"nonconsecutive observations in {path}")
    return data


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--typical-input", type=Path, default=HERE / "typical_nonreserve.csv")
    p.add_argument("--featured-input", type=Path, default=HERE / "featured_nonreserve.csv")
    p.add_argument("--out", type=Path, default=HERE)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=True)
    typical = next(r for r in starter("whole_life") if r["id"] == TYPICAL)
    featured = next(r for r in starter("myga") if r["id"] == FEATURED)
    wl_data = observations(args.typical_input, TYPICAL)
    ann_data = observations(args.featured_input, FEATURED)
    write(args.out / "typical.csv", list(wl_series(typical, HORIZON, wl_data)))
    write(args.out / "featured.csv", list(ann_series("myga", featured, HORIZON, ann_data, enhanced=True)))
    write(args.out / "cohort.csv", [
        next(wl_series(r, 0)) if product == "whole_life" else next(ann_series(product, r))
        for product, r in cohort()
    ])


if __name__ == "__main__":
    main()
