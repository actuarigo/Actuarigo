"""The payout annuity workbook (product spia: bm_spia): its inputs and its Projection columns.

A single life annuity in payment, paid monthly, with or without a certain period. Each month the payment
goes to the annuitants alive at the start of the month and, while the certain period runs, to the
contracts whose annuitant has died within it; the annuitants' deaths that month move into that certain
group, which ends after the last certain payment. Maintenance expenses are on every contract in force (the
living annuitants and the certain group). Mortality is the 2012 IAM period table with Scale G2, as for the
deferred annuity (the shared iam_g2_sheet).
"""
import datetime as dt

from workbook import (ATTAINED_Q, COUNT, DATE, INT, MONEY, RATE, RATE8, RATE9, Projection, f_in, f_link, f_norm, f_title,
                      header, load_assumptions, put)

PRODUCTS = ("spia",)
TITLES = {"bm_spia": "Payout annuity (Bermuda reinsurer)"}


def build(b):
    N, TAU = b.N, b.TAU
    y = load_assumptions(b.apath)
    exp, acq, comm, mort = y["expenses"], y["expenses"]["acquisition"], y["commissions"], y["mortality"]
    assert mort["table"].endswith("2012_iam_period_anb.csv") and float(mort.get("scalar", 1)) == 1 and not float(mort.get("additive", 0))
    imp = mort.get("improvement")
    IMPROVE = bool(imp)
    assert not imp or (imp["scale"].endswith("scale_g2_anb.csv") and imp["type"] == "generational" and imp["base_year"] == 2012)
    assert not any(float(v or 0) for v in (exp.get("pct_of_premium"), acq.get("per_policy"), acq.get("per_1000_face"),
                                           acq.get("pct_of_first_year_premium"), comm.get("upfront_pct_of_premium")))
    assert not comm.get("trail_pct_of_premium_by_policy_year")
    for m in b.inforce:
        assert m["annuity_form"] == "life" and m["annuity_frequency"] == "monthly", f"{m['id']}: a monthly single life annuity only"
        assert not any(m.get(k) for k in ("temporary_years", "joint_sex", "survivor_pct", "cola_rate", "refund_type",
                                          "deferral_death_benefit", "first_payment_date", "payment_timing", "annuitant_status",
                                          "payments_to_date", "payment_basis")), f"{m['id']}: a feature the workbook does not cover"

    def certain_months(m):
        return int(m["certain_years"] or 0) * 12

    def paid_so_far(m):
        return b.dur_of(m)  # the first payment a month after issue; one a month since

    def group(m):
        c = certain_months(m)
        return (m["plan_code"], "no certain period" if not c else "certain period running" if paid_so_far(m) < c else "certain period over")

    mps = b.pick(group, ages="turn")
    MODEL, rel = b.MODEL, b.rel

    # ---------------------------------------------------------------- Read me
    b.read_me(
        TITLES.get(b.name_, b.name_),
        "each plan (life only, and life with 5, 10 and 20 years certain), both sexes, certain periods still running and over, "
        "and young and old annuitants",
        "A single life annuity in payment, paid monthly at the start of each month, with or without a certain period; deaths; "
        "the certain group (contracts whose annuitant has died within the certain period, paid to its end); maintenance "
        "expenses with inflation; the net cash flow and its present value; the present-value reserve. Mortality: the 2012 IAM "
        "period table" + (" improved generationally with Scale G2." if IMPROVE else "."),
        "Joint lives, temporary annuities, increases in payment, refunds on death, deferred annuities, annuities paid other than "
        "monthly, reinsurance, the assets behind the block, and the statutory and EBS valuations. The reserve shown is the "
        "projection's present value of future cash flows at the assumption file's discount rate.",
        "The in-force record is the position at the last moment of the valuation date. Issue dates move to the first of their "
        "month. The first payment falls one month after issue and one falls at the start of each month after it; payment n of "
        "a contract with c years certain is within the certain period while n is at most 12 x c. A monthly death rate is "
        "1 - (1 - annual rate)^(1/12). Every cash flow in a month is paid at the cash flow timing, a fraction of the month. "
        "The month's payment goes to the annuitants alive at the start of the month, and to the certain group; deaths come "
        "after it.",
        f"The starter model as shipped: {rel(MODEL + '/projection.yaml')} (line {b.name_}), {rel(b.apath)}, "
        f"{rel(b.inforce_path)}, and the mortality tables under tables/.",
        "The engine reports the death rate in every month, also after the last annuitant has gone; the workbook does the same.",
        input_sheets="Assumptions and Mortality")

    # ---------------------------------------------------------------- Inforce (the sample)
    def inforce_row(m):
        c, n = certain_months(m), paid_so_far(m)
        why = f"{m['plan_code']}, " + ("life only" if not c else f"{c // 12} years certain, " + (
            f"{c - n} certain payments left" if n < c else "certain period over")) + f", {n} payments made"
        return [m["id"], m["plan_code"], m["sex"], int(m["issue_age"]), dt.date.fromisoformat(m["issue_date"]),
                float(m["policy_count"]), float(m["single_premium"]), float(m["annuity_payment"]), int(m["certain_years"] or 0), why]
    b.inforce_sheet(mps, ["Policy ID", "Plan code", "Sex", "Issue age", "Issue date", "Policy count", "Single premium per policy",
                          "Monthly payment per policy", "Years certain", "Sample covers"],
                    inforce_row, {5: DATE, 6: COUNT, 7: MONEY, 8: MONEY, 9: INT},
                    "Every record of the line is a single life annuity paid monthly.")

    # ---------------------------------------------------------------- Mortality
    b.iam_g2_sheet(IMPROVE)

    # ---------------------------------------------------------------- Assumptions
    wa = b.wb.create_sheet("Assumptions")
    wa.column_dimensions["A"].width = 58
    wa.column_dimensions["B"].width = 14
    wa.column_dimensions["C"].width = 64
    put(wa, "A1", "Assumptions", f_title)
    put(wa, "A2", f"Source: {rel(b.apath)} and {rel(MODEL + '/projection.yaml')}, as shipped.")
    header(wa, 4, ["Assumption", "Value", "Note"])
    scalars = [
        ("Discount rate, annual", "Disc", y["discount_rate"], RATE, "Discounts the net cash flow"),
        ("Cash flow timing, fraction of the month", "Timing", TAU, RATE, "0.5 is the middle of the month"),
        ("Expense inflation, annual", "Infl", exp["inflation"], RATE, "Applied to per-contract expenses from the projection start"),
        ("Maintenance expense per contract per year", "Maint", exp["per_policy_annual"], MONEY, "On the living annuitants and the certain group"),
        ("Mortality improvement applied", "ImproveOn", 1 if IMPROVE else 0, INT, "1: Scale G2 from the table's base year. 0: the table's rates as they are"),
        ("Mortality improvement: base year of the table", "MortBaseYear", int(imp["base_year"]) if imp else 0, INT,
         "The year the table's rates apply to, from the assumption file; 0: no improvement"),
    ]
    for r, (label, nm, val, fmt, note) in enumerate(scalars, start=5):
        put(wa, f"A{r}", label); put(wa, f"B{r}", val, f_in, fmt); put(wa, f"C{r}", note)
        b.name(nm, f"Assumptions!$B${r}")
    wa.freeze_panes = "A5"

    # ---------------------------------------------------------------- Policy
    b.policy_sheet(mps)
    lookup = b.lookup
    fields = [
        ("Plan code", "Plan", lookup("B"), "General", f_link, ""),
        ("Sex", "Sex", lookup("C"), "General", f_link, ""),
        ("Issue age", "IssueAge", lookup("D"), INT, f_link, ""),
        ("Issue date", "IssueDate", lookup("E"), DATE, f_link, ""),
        ("Policy count", "PolicyCount", lookup("F"), COUNT, f_link, ""),
        ("Monthly payment per policy", "Payment", lookup("H"), MONEY, f_link, ""),
        ("Years certain", "CertainYears", lookup("I"), INT, f_link, "0: life only"),
        ("Certain payments", "CertainN", "=CertainYears*12", INT, f_norm, ""),
        ("Valuation date", "ValDate", b.VAL, DATE, f_in, "A month-end"),
        ("First projected month starts", "StartDate", "=ValDate+1", DATE, f_norm, "The day after the valuation date"),
        ("Issue date used", "EffIssue", "=IF(IssueDate>ValDate,IssueDate,DATE(YEAR(IssueDate),MONTH(IssueDate),1))", DATE, f_norm,
         "The first of the issue month"),
        ("Policy months completed at the valuation date", "Dur0",
         "=(YEAR(StartDate)-YEAR(EffIssue))*12+MONTH(StartDate)-MONTH(EffIssue)-IF(DAY(StartDate)<DAY(EffIssue),1,0)", INT, f_norm,
         "The record is the position at the last moment of the valuation date"),
        ("First payment date", "FirstPay", "=EDATE(EffIssue,1)", DATE, f_norm, "One month after issue"),
    ]
    field_row, res0 = b.policy_fields(fields)

    # ---------------------------------------------------------------- Projection
    pj = Projection(b)
    colm = pj.col
    RN = pj.RN
    colm("month", "Projection month", "=1", "={month}{p}+1", INT)
    colm("date", "Month starts", "=StartDate", "=EDATE(StartDate,{month}{r}-1)", DATE)
    colm("dur", "Policy months completed at the start", "=Dur0+{month}{r}-1", fmt=INT)
    colm("py", "Policy year", "=INT({dur}{r}/12)+1", fmt=INT)
    colm("year", "Calendar year", "=YEAR({date}{r})", fmt=INT)
    colm("age", "Attained age", "=IssueAge+{py}{r}-1", fmt=INT)
    colm("q", "Death rate, annual", "=" + ATTAINED_Q, fmt=RATE8)
    colm("qm", "Death rate, monthly", "=1-(1-{q}{r})^(1/12)", fmt=RATE9)
    colm("payno", "Payment number this month", "=(YEAR({date}{r})-YEAR(FirstPay))*12+MONTH({date}{r})-MONTH(FirstPay)+1", fmt=INT)
    colm("A", "Annuitants alive at the start", "=PolicyCount", "={A}{p}-{deaths}{p}", COUNT)
    colm("C", "Certain group at the start", "=0", "=IF({payno}{p}<CertainN,{C}{p}+{deaths}{p},0)", COUNT)
    colm("deaths", "Deaths", "={A}{r}*{qm}{r}", fmt=COUNT)
    colm("expiry", "Certain group ending", "=IF({payno}{r}=CertainN,{C}{r},0)", fmt=COUNT)
    colm("ended", "Contracts ended on death", "=IF({payno}{r}>=CertainN,{deaths}{r},0)", fmt=COUNT)
    colm("pay", "Annuity payments", "=IF({payno}{r}>=1,({A}{r}+{C}{r})*Payment,0)")
    colm("infl", "Expense inflation factor", "=(1+Infl)^(({month}{r}-1)/12)", fmt=RATE8)
    colm("maint", "Maintenance expenses", "=({A}{r}+{C}{r})*Maint/12*{infl}{r}")
    colm("ncf", "Net cash flow", "=-{pay}{r}-{maint}{r}")
    colm("df", "Discount factor to the cash flow timing", "=(1+Disc)^(-({month}{r}-1+Timing)/12)", fmt=RATE8)
    colm("pv", "Present value of the net cash flow", "={ncf}{r}*{df}{r}")
    colm("respv", "Reserve at month-end: present value of later cash flows",
         "=IF({month}{r}=" + str(N) + ",0,-SUM({pv}{n}:{pv}$" + str(RN) + ")*(1+Disc)^({month}{r}/12))")

    letter = pj.write()
    rng = pj.rng
    b.policy_results(res0, [
        ("Reserve: present value of future payments and expenses", f"=-SUM({rng('pv')})"),
        ("Present value of annuity payments", f"=SUMPRODUCT({rng('pay')},{rng('df')})"),
        ("Present value of expenses", f"=SUMPRODUCT({rng('maint')},{rng('df')})"),
        (f"Policies in force after {N} months", f"=Projection!${letter['A']}${RN}-Projection!${letter['deaths']}${RN}"),
    ])

    # ---------------------------------------------------------------- Reference and Check
    compare = [
        ("inforce_bom", "Projection!{A}{r}", "Annuitants alive at the start", COUNT),
        ("certain_inforce_bom", "Projection!{C}{r}", "Certain group at the start", COUNT),
        ("qx_annual", "Projection!{q}{r}", "Death rate, annual", RATE8),
        ("deaths", "Projection!{deaths}{r}", "Deaths", COUNT),
        ("expiries", "Projection!{expiry}{r}", "Certain group ending", COUNT),
        ("contracts_ended_on_death", "Projection!{ended}{r}", "Contracts ended on death", COUNT),
        ("annuity_payments", "Projection!{pay}{r}", "Annuity payments", MONEY),
        ("maintenance_expenses", "Projection!{maint}{r}", "Maintenance expenses", MONEY),
        ("net_cash_flow", "Projection!{ncf}{r}", "Net cash flow", MONEY),
        ("pv_net_cash_flow", "Projection!{pv}{r}", "Present value of the net cash flow", MONEY),
        ("reserve_eom", "Projection!{respv}{r}", "Reserve at month-end: present value of later cash flows", MONEY),
    ]
    detail, summary = b.reference_values(mps)
    b.reference_sheet(mps, compare, detail, ["Reserve at the valuation date: present value"],
                      {i: (s["opening_reserve"],) for i, s in summary.items()})
    b.check_sheet(mps, compare, letter, pj.R0, [("Reserve: present value of future payments and expenses", "B")])
    return mps, len(pj.cols)
