#!/usr/bin/env python3
"""Unit reserves by annuitant state and projected seriatim reserves for payout annuities."""
import argparse
import csv
import math
from dataclasses import dataclass
from pathlib import Path

from fixtures import HERE, G2, HORIZON, LEGACY, MORTALITY, RATE_FILE, VALUATION_DATE, load_cases

SEX = {"M": "male", "F": "female"}
STATES = ("both_alive", "primary_only", "secondary_only", "certain_inforce")
COMPONENTS = ("certain", "life", "cash_refund", "deferral_death")
ZERO = (0.0,) * len(COMPONENTS)
VALUATION_COLUMNS = (
    "id", "month", "valuation_month", "next_policy_month", "issue_year", "issue_age", "sex",
    "plan_code", "uw_class", "classification", "rate_key", "reference_period_years", "bucket",
    "valuation_rate", "mortality_table", "mortality_improvement", "next_annual_q_primary",
    "next_monthly_q_primary", "next_annual_q_secondary", "next_monthly_q_secondary",
    "first_payment_policy_month", "last_certain_payment_policy_month", "next_payment",
    "state_source", "inforce", *STATES,
    *(f"reserve_per_{state}" for state in STATES), *("pv_" + c for c in COMPONENTS),
    "reserve", "reserve_per_inforce", "net_premium"
)


def csv_rows(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(row for row in f if not row.startswith("#")))


RATES = {r["quarter"]: r for r in csv_rows(RATE_FILE)}
TABLES = {
    path.name: {(r["sex"], int(r["attained_age"])): float(r["rate"]) for r in csv_rows(path)}
    for path in (G2, MORTALITY / "annuity_2000.csv", MORTALITY / "2012_iam_period_anb.csv")
}
LIMIT = {table: max(age for _, age in rows) for table, rows in TABLES.items()}


def months(date):
    return int(date[:4]) * 12 + int(date[5:7]) - 1


def month_label(index):
    y, m = divmod(index, 12)
    return f"{y:04d}-{m+1:02d}"


def int_or(row, key, default=0):
    return int(row.get(key) or default)


def num(row, key, default=0.0):
    return float(row.get(key) or default)


@dataclass(frozen=True)
class Terms:
    row: dict

    @property
    def issue(self):
        return months(self.row["issue_date"])

    @property
    def year(self):
        return self.issue // 12

    @property
    def interval(self):
        return {"monthly": 1, "quarterly": 3, "semiannual": 6, "annual": 12}[
            self.row["annuity_frequency"] or "annual"
        ]

    @property
    def first(self):
        # A-820 ¶15 values amounts guaranteed by the contract. Payout overview §3.1:
        # the first payment is specified explicitly or by due/immediate timing.
        if self.row["first_payment_date"]:
            return months(self.row["first_payment_date"]) - self.issue
        return 0 if self.row["payment_timing"] == "due" else self.interval

    @property
    def last_certain(self):
        n = 12 * int_or(self.row, "certain_years")
        return self.first + n - self.interval if n else None

    @property
    def last(self):
        # A-820 ¶15; payout overview §3.1 form and payment period.
        form = self.row["annuity_form"]
        certain = int_or(self.row, "certain_years")
        temporary = int_or(self.row, "temporary_years")
        if form == "certain":
            return self.last_certain
        if form in {"temporary", "certain_temporary"}:
            return self.first + (certain + temporary) * 12 - self.interval
        last_live = max((LIMIT[self.table] - int(self.row["issue_age"])) * 12,
                        ((LIMIT[self.table] - int_or(self.row, "joint_issue_age")) * 12
                         if self.row["joint_issue_age"] else 0))
        # qx at the limiting age is 1; UDD can distribute the deaths across that whole year.
        return max(last_live + 11, self.last_certain or 0)

    @property
    def table(self):
        # A-821 ¶¶10–11; the US statutory overview §1 describes issue-date mortality bands.
        return "annuity_2000.csv" if self.year < 2015 else "2012_iam_period_anb.csv"

    def payment(self, p):
        # A-820 ¶15; payout overview §3.1 schedule and cost-of-living anniversary.
        if p < self.first or p > self.last or (p-self.first) % self.interval:
            return 0.0
        anniversary = (p - self.first) // 12
        c = num(self.row, "cola_rate")
        factor = 1 + c * anniversary if self.row["cola_type"] == "simple" else (1 + c)**anniversary
        return num(self.row, "annuity_payment") * factor

    def basis(self):
        # AG IX ¶¶1–3: first payment, regular intervals, 115% contract-year test.
        # For level sample records, ordinary first-year payment proration is treated as immediate.
        label = "immediate" if self.first <= 13 else "deferred income"
        if self.year < 2018:
            # SVL Model 820 § I-4 and AP&P A-820 ¶¶7(a)(i)(b), 8(b), 9(b);
            # US statutory §4 payout paragraph locks the issue-year payout rate.
            # Published statutory values round .03 + .80 * (12-month Moody's June avg - .03)
            # to 0.0025. Fixtures use published Category C cells, not reconstructed Moody's.
            if label != "immediate":
                raise ValueError("Pre-2018 deferred rates are outside these fixtures")
            return label, str(self.year), None, "", LEGACY[self.year]
        # VM-V §1.B.1 and §1.C.1–3; US statutory §4 payout paragraph.
        # With no prior certain leg, use the first life-contingent payment as the RP end.
        p = self.last_certain if self.last_certain is not None else self.first
        rp = (p + 6) // 12
        bucket = next(b for upper, b in [(5, "A"), (10, "B"), (15, "C"), (math.inf, "D")]
                      if rp <= upper)
        if self.row["annuity_form"] != "certain":
            age = int(self.row["issue_age"])
            if self.row["joint_issue_age"]:
                # VM-V §1.B.5 and the joint survivor form: the younger initial age controls.
                age = min(age, int(self.row["joint_issue_age"]))
            floor = "D" if age < 70 else "C" if age < 80 else "B" if age < 90 else "A"
            bucket = max(bucket, floor)
        key = f"{self.year}Q{self.issue % 12 // 3 + 1}"
        return label, key, rp, bucket, float(RATES[key]["bucket_" + bucket.lower()])

    def q(self, p, secondary=False, *, projected=False, statutory_rounding=True, cashflow_year=False):
        if ((secondary and not self.row["joint_issue_age"]) or
                self.row["annuity_form"] == "certain" or p > self.last):
            return 0.0, 0.0
        # A-821 ¶¶13–14, which round once after applying G2. US statutory §1 allows
        # either UDD or constant force. Payout overview §3 supplies the conversions.
        age = int_or(self.row, "joint_issue_age" if secondary else "issue_age") + p // 12
        sex = SEX[self.row["joint_sex" if secondary else "sex"]]
        table = "2012_iam_period_anb.csv" if projected else self.table
        q = TABLES[table][sex, min(age, LIMIT[table])]
        if table != "annuity_2000.csv":
            g = TABLES[G2.name].get((sex, age), 0.0)
            # VM-M §1.J.2 gives annual rates, with no mid-policy-year convention.
            # For the statutory comparison hold the anniversary calendar year's q
            # for the whole policy year. Retain the cash-flow-year alternative.
            year = ((self.issue + p) // 12 if projected or cashflow_year
                    else self.year + p // 12)
            q *= (1 - g) ** max(0, year - 2012)
            if not projected and statutory_rounding:
                q = math.floor(q * 1_000_000 + 0.5) / 1_000_000
        qm = (1 - (1 - q)**(1/12) if projected else q / (12 - (p % 12) * q))
        return q, qm


def transitions(q, s):
    # A-820 ¶15 and A-821 ¶¶10–14; payout overview §3 item 4 assumes independent deaths.
    # Each row gives probabilities for both, primary, secondary, and no annuitant alive.
    return (( (1-q)*(1-s), (1-q)*s, q*(1-s), q*s),
            (0., 1-q, 0., q),
            (0., 0., 1-s, s),
            (0., 0., 0., 1.))


def reserve_states(terms, start, rounded, cashflow_year):
    """Value the remaining stream per contract in each possible beginning-month state."""
    rate = terms.basis()[-1]
    v = (1 + rate) ** (-1/12)
    next_values = [ZERO] * len(STATES)
    results = {}
    paid_before = {}
    paid = 0.0
    # A-820 ¶15; payout overview §3.2 cash refund equals premium less payouts.
    for p in range(terms.first, terms.last + 1):
        paid += terms.payment(p)
        paid_before[p] = paid
    for p in reversed(range(start, terms.last + 1)):
        _, q = terms.q(p, statutory_rounding=rounded, cashflow_year=cashflow_year)
        _, s = terms.q(p, True, statutory_rounding=rounded, cashflow_year=cashflow_year)
        matrix = transitions(q, s)
        certain = terms.last_certain is not None and p <= terms.last_certain
        pay = terms.payment(p)
        premium = num(terms.row, "single_premium")
        # A-820 ¶15; US statutory §8 payout limitation pays refunds at policy-year-end.
        lag = 12 - p % 12
        cash_refund = (max(0.0, premium - paid_before[p]) * v**lag
                       if p >= terms.first and terms.row["refund_type"] else 0.)
        # A-820 ¶15; payout overview §3 item 5 specifies ROP accrual.
        # Accrual to assumed death time is distinct from the year-end claim discount.
        rop = (premium * (1 + num(terms.row, "rop_interest")) ** ((p + .5)/12) * v**lag
               if p < terms.first and terms.row["deferral_death_benefit"] else 0.)
        result = []
        for i, targets in enumerate(matrix):
            transition = list(targets)
            if not certain:
                transition[3] = 0.0
            # A-820 ¶15; US statutory §4: each state by monthly backward recursion.
            # The first-day payment is valued immediately from preceding month-end.
            values = [v * sum(weight * next_components[j]
                              for weight, next_components in zip(transition, next_values))
                      for j in range(len(COMPONENTS))]
            if certain:
                values[0] += pay
            elif i < 3:
                survivor = num(terms.row, "survivor_pct", 1.0)
                if i == 0 or not terms.row["joint_issue_age"] or (
                        i == 1 and terms.row["reduce_on"] == "primary"):
                    survivor = 1.0
                values[1] += pay * survivor
            if i < 3:
                values[2] += targets[3] * cash_refund
                values[3] += targets[3] * rop
            result.append(tuple(values))
        results[p] = next_values = result
    return results


def opening(t):
    status = t.row["annuitant_status"]
    state = (1 if not t.row["joint_issue_age"] else 0)
    if status:
        state = {"both": 0, "primary": 1, "secondary": 2, "none": 3}[status]
    return tuple(num(t.row, "policy_count", 1) if i == state else 0. for i in range(4))


def evolve(terms, p, weights):
    # Product overview §3 items 4–8, used only to roll projected state weights when
    # non-reserve projection detail is unavailable. Statutory unit reserves use A-821 instead.
    matrix = transitions(terms.q(p, projected=True)[1], terms.q(p, True, projected=True)[1])
    if p >= terms.last:
        return (0.,) * len(STATES)
    new = tuple(sum(w * probabilities[j] for w, probabilities in zip(weights, matrix))
                for j in range(len(STATES)))
    return new if terms.last_certain is not None and p < terms.last_certain else (*new[:3], 0.)


def read_weights(detail, id):
    path = detail / f"{id}_cashflows.csv" if detail else HERE / "projected_weights.csv"
    if not path.is_file():
        return {}
    rows = [r for r in csv_rows(path) if r["id"] == id]
    cols = [s + "_bom" for s in STATES]
    return {int(r["month"]) - 1: tuple(float(r[c]) for c in cols) for r in rows}


def project(terms, horizon, detail, rounded=True, cashflow_year=False):
    close = months(VALUATION_DATE)
    start = close - terms.issue + 1
    state_values = reserve_states(terms, start, rounded, cashflow_year)
    weights = opening(terms)
    label, rate_key, rp, bucket, rate = terms.basis()
    supplied = read_weights(detail, terms.row["id"]) if horizon else {}
    rows = []
    for month in range(horizon + 1):
        p = start + month
        state_source = "record" if month == 0 else "independent projection"
        if month in supplied:
            weights = supplied[month]
            state_source = "sanitized non-reserve detail"
        sv = state_values.get(p, [ZERO] * len(STATES))
        parts = [sum(w * v[j] for w, v in zip(weights, sv)) for j in range(len(COMPONENTS))]
        count = sum(weights)
        reserve = sum(parts)
        rows.append(dict(
            id=terms.row["id"], month=month, valuation_month=month_label(close + month),
            next_policy_month=p, issue_year=terms.year, issue_age=terms.row["issue_age"],
            sex=terms.row["sex"], plan_code=terms.row["plan_code"],
            uw_class=terms.row.get("uw_class", ""), classification=label, rate_key=rate_key,
            reference_period_years=rp, bucket=bucket, valuation_rate=rate,
            mortality_table=terms.table,
            mortality_improvement="Scale G2, generational" if terms.table.startswith("2012") else "",
            next_annual_q_primary=terms.q(p, statutory_rounding=rounded, cashflow_year=cashflow_year)[0],
            next_monthly_q_primary=terms.q(p, statutory_rounding=rounded, cashflow_year=cashflow_year)[1],
            next_annual_q_secondary=terms.q(p, True, statutory_rounding=rounded, cashflow_year=cashflow_year)[0],
            next_monthly_q_secondary=terms.q(p, True, statutory_rounding=rounded, cashflow_year=cashflow_year)[1],
            first_payment_policy_month=terms.first, last_certain_payment_policy_month=terms.last_certain,
            next_payment=terms.payment(p), state_source=state_source, inforce=count,
            **dict(zip(STATES, weights)),
            **{f"reserve_per_{s}": sum(v) for s, v in zip(STATES, sv)},
            **{"pv_" + c: v for c, v in zip(COMPONENTS, parts)},
            reserve=reserve, reserve_per_inforce=reserve/count if count else 0.,
            # A-820 ¶15; this in-force single premium was received before the close.
            net_premium=0.,
        ))
        weights = evolve(terms, p, weights)
    return rows


def self_check():
    _, cases = load_cases()
    # 3-year certain annuity-due, issue December 2025. As of December month-end
    # the December installment has been paid, so exactly 35 installments remain.
    t = Terms(dict(cases["typical"][0], issue_date="2025-12-01", annuity_form="certain",
                   payment_timing="due", certain_years="3", annuity_payment="100"))
    r = project(t, 0, None)[0]
    expected = 100 * sum((1 + .04)**(-m/12) for m in range(35))
    assert math.isclose(r["reserve"], expected, abs_tol=1e-9), (r, expected)
    # Using a direct survival-weighted forward sum as a second formula for the ordinary annuity.
    t = Terms(cases["typical"][0])
    r = project(t, 0, None)[0]
    remaining, survival = 0., 1.
    for p in range(r["next_policy_month"], t.last + 1):
        remaining += t.payment(p) * survival * (1 + r["valuation_rate"])**(
            (r["next_policy_month"] - p)/12)
        survival *= 1 - t.q(p)[1]
    assert math.isclose(r["reserve"], remaining, abs_tol=1e-9)
    assert r["bucket"] == "D" and r["rate_key"] == "2021Q2"
    assert Terms(cases["featured"][0]).basis()[3] == "D"


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output", type=Path, default=HERE)
    p.add_argument("--detail", type=Path, help="directory containing sanitized ID_cashflows.csv")
    p.add_argument("--unrounded-q", action="store_true", help="diagnostic only, skips A-821 ¶14")
    p.add_argument("--cashflow-calendar-q", action="store_true",
                   help="original diagnostic: refresh G2 each January within the policy year")
    args = p.parse_args()
    self_check()
    _, cases = load_cases()
    args.output.mkdir(parents=True, exist_ok=True)
    for case, records in cases.items():
        with (args.output / f"{case}.csv").open("w", newline="") as f:
            w = csv.DictWriter(f, VALUATION_COLUMNS, lineterminator="\n")
            w.writeheader()
            for record in records:
                w.writerows(project(Terms(record), 0 if case == "cohort" else HORIZON,
                                    args.detail, not args.unrounded_q, args.cashflow_calendar_q))


if __name__ == "__main__":
    main()
