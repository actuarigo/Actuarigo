"""The deferred annuity workbook (product fda: us_fda, bm_myga): its inputs and its Projection columns.

A single premium contract: the credited rate by guarantee period with renewal from the scenario,
surrender charges, free and partial withdrawals, the minimum cash value, lapse rates that respond to the
rate gap, the market value adjustment, maturity, expenses and commissions.
"""
import datetime as dt

from openpyxl.utils import get_column_letter as L

from workbook import (ATTAINED_Q, COUNT, DATE, INT, MONEY, RATE, RATE8, YEARS, Projection, choose, f_bold, f_in, f_link, f_norm,
                      f_title, header, load_assumptions, put)

PRODUCTS = ("fda",)
TITLES = {"us_fda": "Deferred annuity (US life company)", "bm_myga": "Multi-year guaranteed annuity (Bermuda reinsurer)"}


def read_inputs(b):
    """The line's inputs, as the workbook and the independent leg (check_independent.py) read them."""
    tenors = b.tenors
    y = load_assumptions(b.apath)
    av, cr_spec, ct = y["account_value"], y["account_value"]["crediting"], y["account_value"]["contract"]
    exp, acq, comm = y["expenses"], y["expenses"]["acquisition"], y["commissions"]
    assert av["premium_type"] == "single", "single premium only"
    assert y["mortality"]["scalar"] == 1 and y["mortality"]["table"].endswith("2012_iam_period_anb.csv")
    IMPROVE = "improvement" in y["mortality"]
    assert not IMPROVE or (y["mortality"]["improvement"]["type"] == "generational" and y["mortality"]["improvement"]["base_year"] == 2012)
    assert not y.get("rpu_election") and not y["paid_up_lapse"]["rates_by_policy_year"]
    assert exp.get("pct_of_premium", 0) == 0 and exp.get("premium_tax", 0) == 0 and acq.get("per_1000_face", 0) == 0
    MATURITY = int(y.get("maturity_age") or 0)

    def src(x):
        """A rate source as (fixed, tenor, scalar, spread): value = fixed + scalar x rate(tenor) + spread."""
        if x is None:
            return None
        if "rate" in x:
            return (float(x["rate"]), tenors[0], 0.0, 0.0)
        assert "tenor" in x and x["tenor"] in tenors, f"unsupported rate source {x}"
        return (0.0, x["tenor"], float(x.get("scalar", 1)), float(x.get("spread", 0)))

    def plan_terms(plan):
        c = choose(cr_spec, plan)
        m = choose(ct.get("market_value_adjustment"), plan)
        t = dict(guarantee=int(c["guarantee_months"]), stub=src(c["stub"]), renewal=src(c["renewal"]),
                 issue=src(c.get("issue", c["renewal"])), floor=float(c.get("floor", 0)), ceiling=float(c.get("ceiling", 1)),
                 lapse=choose(y["lapse"]["rates_by_policy_year"], plan), sc=choose(ct["surrender_charge_by_policy_year"], plan), mva=None)
        if m:
            assert m.get("formula", "standard") == "standard" and not m.get("limit_to_surrender_charge")
            t["mva"] = dict(period=int(m.get("period_months") or t["guarantee"]), renews=bool(m.get("renews", False)),
                            market=src(m["market_rate"]), floor=float(m["floor"]), cap=float(m["cap"]))
        return t

    dyn_spec = y["lapse"].get("dynamic")
    DYN = dict(market=src(dyn_spec["market_rate"]), sens=float(dyn_spec["sensitivity"]), floor=float(dyn_spec["floor"]),
               cap=float(dyn_spec["cap"])) if dyn_spec else None
    mcv = ct.get("minimum_cash_value")
    MCV = (mcv["premium_pct"], mcv["rate"], mcv["annual_fee"]) if mcv else (0.0, 0.0, 0.0)
    PW = ct["partial_withdrawal_by_policy_year"]

    # ---- the sample records: spread over plan, sex, duration and the surrender charge period
    def group(m):
        t, d = plan_terms(m["plan_code"]), b.dur_of(m)
        return (m["plan_code"], "in charge period" if d < len(t["sc"]) * 12 else "past charge period",
                "first guarantee period" if d < t["guarantee"] else "renewed")

    return dict(y=y, av=av, ct=ct, exp=exp, acq=acq, comm=comm, IMPROVE=IMPROVE, MATURITY=MATURITY, src=src,
                plan_terms=plan_terms, DYN=DYN, MCV=MCV, PW=PW, group=group)


def build(b):
    N, TAU, tenors = b.N, b.TAU, b.tenors
    i = read_inputs(b)
    y, av, ct, exp, acq, comm = i["y"], i["av"], i["ct"], i["exp"], i["acq"], i["comm"]
    IMPROVE, MATURITY, plan_terms, DYN, MCV, PW, group = (i[k] for k in ("IMPROVE", "MATURITY", "plan_terms", "DYN", "MCV", "PW", "group"))
    mps = b.pick(group)
    plans = sorted({m["plan_code"] for m in mps})
    terms = {p: plan_terms(p) for p in plans}
    MODEL, rel = b.MODEL, b.rel

    # ---------------------------------------------------------------- Read me
    covers = ("A single premium contract: the credited rate held for each guarantee period and reset from the scenario at "
              "renewal, with its floor and ceiling; surrender charge by policy year; free withdrawal; partial withdrawals; "
              "policy fee; minimum cash value; deaths, surrenders and annuitizations; "
              + ("lapse rates that respond to the gap between a market rate and the credited rate; " if DYN else "")
              + ("the market value adjustment on surrender, with its floor and cap; " if any(t["mva"] for t in terms.values()) else "")
              + (f"maturity at age {MATURITY}; " if MATURITY else "")
              + "maintenance and acquisition expenses; commissions; the net cash flow and its present value; the account "
              "value, cash value and present-value reserves.")
    b.read_me(
        TITLES.get(b.name_, b.name_),
        "each plan, both sexes, short and long durations, and contracts inside and past their surrender charge period",
        covers,
        "Flexible premiums, premium loads and bonuses, an account value that runs out, lifetime income riders, reinsurance, "
        "the assets behind the block, and the statutory and EBS valuations. The reserves shown are the projection's own "
        "three: account value, cash value, and the present value of future cash flows at the assumption file's discount rate.",
        "The in-force record is the position at the last moment of the valuation date. Issue dates move to the first of their "
        "month. Policy months count from the issue date. A monthly rate of death, lapse or annuitization is "
        "1 - (1 - annual rate)^(1/12). A monthly interest factor is (1 + annual rate)^(1/12). Every cash flow in a month is "
        "paid at the cash flow timing, a fraction of the month. Deaths come first, then surrenders among the survivors, then "
        "annuitizations among the rest" + (", then maturities." if MATURITY else ".") + " A scenario rate is read at the start "
        "of the month; a month the scenario file skips repeats the month before.",
        f"The starter model as shipped: {rel(MODEL + '/projection.yaml')} (line {b.name_}), {rel(b.apath)}, "
        f"{rel(b.inforce_path)}, scenario {b.scen_no} of {rel(b.scen_path)}, and the "
        "mortality tables under tables/.",
        "The engine reports the credited rate and the lapse rate in every month, also after the last policy has gone; the "
        "workbook does the same."
        + (" In the maturity month the contracts still in force mature after that month's deaths, surrenders and "
           "annuitizations and are paid their account value at the cash flow timing. In that month the engine reports the cash "
           "value per policy at month-end as the minimum cash value per policy, the account value having been paid out, and "
           "the cash value in force as 0; the workbook does the same. The engine's surrender payments in that month include "
           "the maturity payments, so the Check sheet compares surrender payments, partial withdrawals and maturity payments "
           "together." if MATURITY else ""))

    # ---------------------------------------------------------------- Inforce (the sample)
    def inforce_row(m):
        t, d = terms[m["plan_code"]], b.dur_of(m)
        why = ("inside" if d < len(t["sc"]) * 12 else "past") + " the surrender charge period; " + \
              ("first guarantee period" if d < t["guarantee"] else "a renewal period")
        return [m["id"], m["plan_code"], m["sex"], int(m["issue_age"]), dt.date.fromisoformat(m["issue_date"]),
                float(m["policy_count"]), float(m["modal_premium"]), float(m["account_value"]),
                float(m["minimum_cash_value"]) if m.get("minimum_cash_value") else None,
                float(m["credited_rate"]) if m.get("credited_rate") else None, why]
    b.inforce_sheet(mps, ["Policy ID", "Plan code", "Sex", "Issue age", "Issue date", "Policy count", "Premium per policy",
                          "Account value per policy", "Minimum cash value per policy", "Credited rate", "Sample covers"],
                    inforce_row, {5: DATE, 6: COUNT, 7: MONEY, 8: MONEY, 9: MONEY, 10: RATE},
                    "A blank minimum cash value is rebuilt from the premium. A blank credited rate is set from the crediting assumptions.")

    # ---------------------------------------------------------------- Scenario
    b.scenario_sheet()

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
    dm = DYN["market"] if DYN else (0.0, tenors[0], 0.0, 0.0)
    scalars = [
        ("Discount rate, annual", "Disc", y["discount_rate"], RATE, "Discounts the net cash flow"),
        ("Cash flow timing, fraction of the month", "Timing", TAU, RATE, "0.5 is the middle of the month"),
        ("Expense inflation, annual", "Infl", exp["inflation"], RATE, "Applied to per-policy expenses from the projection start"),
        ("Maintenance expense per policy per year", "Maint", exp["per_policy_annual"], MONEY, ""),
        ("Maintenance expense, share of account value per year", "MaintAV", exp["pct_of_av"], RATE, ""),
        ("Acquisition expense per policy", "AcqPP", acq["per_policy"], MONEY, "In the issue month"),
        ("Acquisition expense, share of first-year premium", "AcqFY", acq["pct_of_first_year_premium"], RATE, ""),
        ("Commission up front, share of premium", "UpPrem", comm["upfront_pct_of_premium"], RATE, "Policy year 1"),
        ("Commission up front, share of account value per year", "UpAV", comm["upfront_pct_of_av"], RATE, "Policy year 1"),
        ("Policy fee per policy per year", "PolicyFee", ct["policy_fee"], MONEY, "Taken monthly from the account value"),
        ("Free withdrawal, share of account value", "FreeShare", ct["free_withdrawal"], RATE, "No surrender charge or adjustment on this share"),
        ("Annuitization rate, annual", "AnnRate", ct.get("annuitization_rate", 0), RATE, "The account value is paid out"),
        ("Maturity age", "MaturityAge", MATURITY, INT, "0: none. The contracts in force mature in the last month before that anniversary"),
        ("Minimum cash value: share of premium", "McvPct", MCV[0], RATE, ""),
        ("Minimum cash value: rate, annual", "McvRate", MCV[1], RATE, ""),
        ("Minimum cash value: fee per year", "McvFee", MCV[2], MONEY, ""),
        ("Mortality improvement applied", "ImproveOn", 1 if IMPROVE else 0, INT, "1: Scale G2 from the table's base year. 0: the table's rates as they are"),
        ("Mortality improvement: base year of the table", "MortBaseYear", int((y["mortality"].get("improvement") or {}).get("base_year", 0)), INT,
         "The year the table's rates apply to, from the assumption file; 0: no improvement"),
        ("Lapse responds to the rate gap", "DynOn", 1 if DYN else 0, INT, "1: yes. 0: no"),
        ("Lapse market rate: scenario tenor", "DynTenor", dm[1], "General", "The competitor's rate is read from this column"),
        ("Lapse market rate: multiplier on the scenario rate", "DynScalar", dm[2], RATE, ""),
        ("Lapse market rate: spread added", "DynSpread", dm[3], RATE, ""),
        ("Lapse sensitivity", "DynSens", DYN["sens"] if DYN else 0, RATE, "Change in the lapse factor per unit of rate gap: 20 is +20% of the rate per 1% of gap"),
        ("Lapse factor, lowest", "DynFloor", DYN["floor"] if DYN else 1, RATE, ""),
        ("Lapse factor, highest", "DynCap", DYN["cap"] if DYN else 1, RATE, ""),
    ]
    for r, (label, nm, val, fmt, note) in enumerate(scalars, start=5):
        put(wa, f"A{r}", label); put(wa, f"B{r}", val, f_in, fmt); put(wa, f"C{r}", note)
        b.name(nm, f"Assumptions!$B${r}")
    b.name("DynCol", f"Assumptions!$B${5 + len(scalars)}")
    put(wa, f"A{5 + len(scalars)}", "Lapse market rate: column on the Scenario sheet")
    put(wa, f"B{5 + len(scalars)}", "=MATCH(DynTenor,ScenTenors,0)", f_norm, INT)

    # by plan: one column a plan
    p0 = 5 + len(scalars) + 3
    put(wa, f"A{p0 - 1}", "By plan", f_bold)
    header(wa, p0, ["Term"] + plans)
    SRC_ROWS = [("fixed rate", 0, RATE), ("scenario tenor", 1, "General"), ("multiplier on the scenario rate", 2, RATE), ("spread added", 3, RATE)]
    plan_rows = [("Guarantee period, months", "GMonths", lambda t: t["guarantee"], INT)]
    for lab, key, nm in (("Rate part-way through a period at the valuation date", "stub", "Stub"), ("Rate at issue", "issue", "Issue"),
                         ("Rate at renewal", "renewal", "Ren")):
        for part, k, fmt in SRC_ROWS:
            plan_rows.append((f"{lab}: {part}", nm + ["Fixed", "Tenor", "Scalar", "Spread"][k], (lambda t, key=key, k=k: t[key][k]), fmt))
    plan_rows += [("Credited rate floor", "RateFloor", lambda t: t["floor"], RATE), ("Credited rate ceiling", "RateCeiling", lambda t: t["ceiling"], RATE),
                  ("Market value adjustment on surrender", "MvaOn", lambda t: 1 if t["mva"] else 0, INT),
                  ("Adjustment period, months", "MvaPeriod", lambda t: t["mva"]["period"] if t["mva"] else t["guarantee"], INT),
                  ("Adjustment applies in later periods", "MvaRenews", lambda t: 1 if t["mva"] and t["mva"]["renews"] else 0, INT)]
    for part, k, fmt in SRC_ROWS:
        plan_rows.append((f"Adjustment market rate: {part}", "Mva" + ["Fixed", "Tenor", "Scalar", "Spread"][k],
                          (lambda t, k=k: t["mva"]["market"][k] if t["mva"] else (0.0, tenors[0], 0.0, 0.0)[k]), fmt))
    plan_rows += [("Adjustment, lowest", "MvaFloor", lambda t: t["mva"]["floor"] if t["mva"] else 0, RATE),
                  ("Adjustment, highest", "MvaCap", lambda t: t["mva"]["cap"] if t["mva"] else 0, RATE)]
    plan_named = {}
    for k, (label, nm, fn, fmt) in enumerate(plan_rows):
        r = p0 + 1 + k
        put(wa, f"A{r}", label)
        for j, p in enumerate(plans):
            put(wa, f"{L(2 + j)}{r}", fn(terms[p]), f_in, fmt)
            wa.column_dimensions[L(2 + j)].width = max(14, wa.column_dimensions[L(2 + j)].width or 0)
        plan_named[nm] = r
    plast = L(1 + len(plans))
    b.name("PlanNames", f"Assumptions!$B${p0}:${plast}${p0}")
    notes_r = p0 + len(plan_rows) + 2
    put(wa, f"A{notes_r}", "A rate is its fixed rate + multiplier x the scenario rate at its tenor + spread. A fixed rate has a multiplier "
        "of 0; a scenario rate has a fixed rate of 0.")
    put(wa, f"A{notes_r + 1}", "Market value adjustment = ((1 + credited rate) / (1 + market rate))^(years left in the adjustment period) - 1, "
        "kept between its lowest and highest values. It applies to the share of the account value above the free withdrawal.")
    put(wa, f"A{notes_r + 2}", "Lapse factor = 1 + sensitivity x (market rate - credited rate), kept between its lowest and highest values. "
        "The lapse rate is the rate by policy year x the factor, kept between 0 and 1.")

    # by policy year
    t0 = 5
    tab_cols = ["Policy year", "Partial withdrawal, share of account value", "Renewal commission, share of premium",
                "Renewal commission, share of account value"] + [f"Lapse rate, {p}" for p in plans] + [f"Surrender charge, {p}" for p in plans]
    C0 = 6 + len(plans)  # the first column of the by-year table, clear of the by-plan columns
    put(wa, f"{L(C0)}{t0 - 2}", "By policy year", f_bold)
    header(wa, t0, tab_cols, col=C0)
    wa.row_dimensions[t0].height = 45
    by = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0
    for py in range(1, YEARS + 1):
        vals = [py, by(PW, py), by(comm["trail_pct_of_premium_by_policy_year"], py), by(comm["trail_pct_of_av_by_policy_year"], py)]
        vals += [by(terms[p]["lapse"], py) for p in plans]
        vals += [(terms[p]["sc"][py - 1] if py <= len(terms[p]["sc"]) else 0.0) for p in plans]
        for k, v in enumerate(vals):
            c = wa.cell(row=t0 + py, column=C0 + k, value=v)
            c.font, c.number_format = (f_norm if k == 0 else f_in), (INT if k == 0 else RATE)
    for k in range(len(tab_cols)):
        wa.column_dimensions[L(C0 + k)].width = 17
    first, last, np_ = t0 + 1, t0 + YEARS, len(plans)
    col = lambda k: L(C0 + k)
    b.name("PWByYear", f"Assumptions!${col(1)}${first}:${col(1)}${last}")
    b.name("TrailPremByYear", f"Assumptions!${col(2)}${first}:${col(2)}${last}")
    b.name("TrailAVByYear", f"Assumptions!${col(3)}${first}:${col(3)}${last}")
    b.name("LapseTable", f"Assumptions!${col(4)}${first}:${col(3 + np_)}${last}")
    b.name("ChargeTable", f"Assumptions!${col(4 + np_)}${first}:${col(3 + 2 * np_)}${last}")
    put(wa, f"{col(0)}{last + 2}", f"Policy years after {YEARS} take year {YEARS}'s value. As shipped, lapse, withdrawal and commission rates "
        "repeat their last entered value and the surrender charge is zero after its last entered year; the rows above show every year filled in.")
    wa.freeze_panes = "A5"

    # ---------------------------------------------------------------- Policy
    wp = b.policy_sheet(mps)
    lookup, blank = b.lookup, b.blank
    plan_at = lambda nm: f"=INDEX(Assumptions!$B${plan_named[nm]}:${plast}${plan_named[nm]},PlanCol)"
    scen = lambda tenor_col, month: f"INDEX(ScenTable,{month},{tenor_col})"
    MVA = "MIN(MvaCap,MAX(MvaFloor,((1+{I})/(1+{J}))^(((INT(({d})/MvaPeriod)+1)*MvaPeriod-({n}))/12)-1))"
    mva_if = lambda d, n, I, J: "IF(AND(MvaOn=1,OR(MvaRenews=1,INT((" + d + ")/MvaPeriod)=0))," + MVA.format(I=I, J=J, d=d, n=n) + ",0)"
    fields = [
        ("Plan code", "Plan", lookup("B"), "General", f_link, ""),
        ("Column of the plan on the Assumptions sheet", "PlanCol", "=MATCH(Plan,PlanNames,0)", INT, f_norm, ""),
        ("Sex", "Sex", lookup("C"), "General", f_link, ""),
        ("Issue age", "IssueAge", lookup("D"), INT, f_link, ""),
        ("Issue date", "IssueDate", lookup("E"), DATE, f_link, ""),
        ("Policy count", "PolicyCount", lookup("F"), COUNT, f_link, ""),
        ("Premium per policy", "Premium", lookup("G"), MONEY, f_link, "Single premium: the premium paid"),
        ("Account value per policy at the valuation date", "AV0", lookup("H"), MONEY, f_link, ""),
        ("Minimum cash value per policy, from the record", "McvRecord", blank("I"), MONEY, f_link, "Blank: rebuilt below"),
        ("Credited rate, from the record", "CreditedRecord", blank("J"), RATE, f_link, "Blank: set from the crediting assumptions"),
        ("Valuation date", "ValDate", b.VAL, DATE, f_in, "A month-end"),
        ("First projected month starts", "StartDate", "=ValDate+1", DATE, f_norm, "The day after the valuation date"),
        ("Issue date used", "EffIssue", "=IF(IssueDate>ValDate,IssueDate,DATE(YEAR(IssueDate),MONTH(IssueDate),1))", DATE, f_norm,
         "The first of the issue month"),
        ("Policy months completed at the valuation date", "Dur0",
         "=(YEAR(StartDate)-YEAR(EffIssue))*12+MONTH(StartDate)-MONTH(EffIssue)-IF(DAY(StartDate)<DAY(EffIssue),1,0)", INT, f_norm,
         "The record is the position at the last moment of the valuation date"),
        ("Policy year at the start of the projection", "PY0", "=INT(Dur0/12)+1", INT, f_norm, ""),
        ("Policy month in which the contract matures", "MatureDur", "=IF(MaturityAge>0,(MaturityAge-IssueAge)*12-1,-1)", INT, f_norm,
         "The last month before the anniversary at the maturity age; -1: none"),
    ]
    for label, nm in (("Guarantee period, months", "GMonths"), ("Credited rate floor", "RateFloor"), ("Credited rate ceiling", "RateCeiling"),
                      ("Market value adjustment on surrender", "MvaOn"), ("Adjustment period, months", "MvaPeriod"),
                      ("Adjustment applies in later periods", "MvaRenews"), ("Adjustment, lowest", "MvaFloor"), ("Adjustment, highest", "MvaCap")):
        fields.append((label, nm, plan_at(nm), INT if nm in ("GMonths", "MvaOn", "MvaPeriod", "MvaRenews") else RATE, f_link, "The plan's"))
    for pre, label in (("Stub", "Rate part-way through a period"), ("Issue", "Rate at issue"), ("Ren", "Rate at renewal"), ("Mva", "Adjustment market rate")):
        fields += [(f"{label}: fixed rate", pre + "Fixed", plan_at(pre + "Fixed"), RATE, f_link, "The plan's"),
                   (f"{label}: multiplier", pre + "Scalar", plan_at(pre + "Scalar"), RATE, f_link, "The plan's"),
                   (f"{label}: spread", pre + "Spread", plan_at(pre + "Spread"), RATE, f_link, "The plan's"),
                   (f"{label}: column on the Scenario sheet", pre + "Col",
                    f"=MATCH(INDEX(Assumptions!$B${plan_named[pre + 'Tenor']}:${plast}${plan_named[pre + 'Tenor']},PlanCol),ScenTenors,0)", INT, f_norm, "")]
    fields += [
        ("Surrender charge at the valuation date", "Charge0", f"=INDEX(ChargeTable,MIN(PY0,{YEARS}),PlanCol)", RATE, f_norm,
         "The policy year starting at the projection start"),
        ("Market value adjustment at the valuation date", "Mva0",
         "=" + mva_if("Dur0", "Dur0", "Projection!$RATE$FIRST", "(MvaFixed+MvaScalar*" + scen("MvaCol", 1) + "+MvaSpread)"), RATE8, f_norm,
         "On the first month's credited rate and the market rate at the projection start"),
        ("Monthly growth factor of the minimum cash value", "McvFactor", "=(1+McvRate)^(1/12)", RATE8, f_norm, ""),
        ("Minimum cash value per policy at the valuation date", "Mcv0",
         '=IF(McvRecord<>"",McvRecord,IF(Dur0>0,McvPct*Premium*McvFactor^Dur0-IF(McvFee=0,0,McvFee/12*(1+McvRate)^((1-Timing)/12)'
         "*IF(McvRate=0,Dur0,(McvFactor^Dur0-1)/(McvFactor-1))),0))", MONEY, f_norm, "Rebuilt from the single premium, with no withdrawals before the valuation date"),
        ("Cash value per policy at the valuation date", "CV0",
         "=MAX(MAX(0,FreeShare*AV0+(1-FreeShare)*AV0*(1+Mva0-Charge0)),Mcv0)", MONEY, f_norm,
         "free share x account value + the rest x (1 + adjustment - surrender charge), at least 0 and at least the minimum cash value"),
    ]
    field_row, res0 = b.policy_fields(fields)

    # ---------------------------------------------------------------- Projection
    pj = Projection(b)
    colm = pj.col
    RN = pj.RN
    clamp = "MIN(RateCeiling,MAX(RateFloor,{x}))"
    SRC = "({p}Fixed+{p}Scalar*INDEX(ScenTable,{m},{p}Col)+{p}Spread)"
    ren, ren_next = SRC.format(p="Ren", m="{month}{r}"), SRC.format(p="Ren", m="{month}{r}+1")
    stub, issue = SRC.format(p="Stub", m="{month}{r}"), SRC.format(p="Issue", m="{month}{r}")
    colm("month", "Projection month", "=1", "={month}{p}+1", INT)
    colm("date", "Month starts", "=StartDate", "=EDATE(StartDate,{month}{r}-1)", DATE)
    colm("dur", "Policy months completed at the start", "=Dur0+{month}{r}-1", fmt=INT)
    colm("py", "Policy year", "=INT({dur}{r}/12)+1", fmt=INT)
    colm("year", "Calendar year", "=YEAR({date}{r})", fmt=INT)
    colm("age", "Attained age", "=IssueAge+{py}{r}-1", fmt=INT)
    colm("rate", "Credited rate, annual",
         '=IF(CreditedRecord<>"",' + clamp.format(x="CreditedRecord") + "," +
         clamp.format(x="IF({dur}{r}=0," + issue + ",IF(MOD({dur}{r},GMonths)<>0," + stub + "," + ren + "))") + ")",
         "=IF(MOD({dur}{r},GMonths)=0," + clamp.format(x="IF({dur}{r}=0," + issue + "," + ren + ")") + ",{rate}{p})", RATE)
    colm("i", "Monthly interest factor less 1", "=(1+{rate}{r})^(1/12)-1", fmt=RATE8)
    colm("q", "Death rate, annual", "=" + ATTAINED_Q, fmt=RATE8)
    colm("wb", "Lapse rate by policy year", f"=MIN(1,MAX(0,INDEX(LapseTable,MIN({{py}}{{r}},{YEARS}),PlanCol)))", fmt=RATE)
    colm("mkt", "Lapse market rate", "=IF(DynOn=1,DynScalar*INDEX(ScenTable,{month}{r},DynCol)+DynSpread,0)", fmt=RATE)
    colm("fac", "Lapse factor", "=IF(DynOn=1,MIN(DynCap,MAX(DynFloor,1+DynSens*({mkt}{r}-{rate}{r}))),1)", fmt=RATE)
    colm("w", "Lapse rate, annual", "=MIN(1,MAX(0,{wb}{r}*{fac}{r}))", fmt=RATE8)
    colm("qm", "Death rate, monthly", "=1-(1-{q}{r})^(1/12)", fmt="0.000000000")
    colm("wm", "Lapse rate, monthly", "=1-(1-{w}{r})^(1/12)", fmt="0.000000000")
    colm("am", "Annuitization rate, monthly", "=1-(1-AnnRate)^(1/12)", fmt="0.000000000")
    colm("L", "Policies in force at the start", "=PolicyCount", "={stay}{p}", COUNT)
    colm("av", "Account value per policy at the start", "=AV0", "=IF({stay}{p}>0,{avend}{p},0)")
    colm("cvb", "Cash value per policy at the start", "=CV0", "={cve}{p}")
    colm("prem", "Premium per policy", "=IF({dur}{r}=0,Premium,0)")
    colm("pw", "Partial withdrawal per policy", f"=MIN({{av}}{{r}}*INDEX(PWByYear,MIN({{py}}{{r}},{YEARS}))/12,{{cvb}}{{r}})")
    colm("fee", "Policy fee per policy", "=PolicyFee/12")
    colm("avt", "Account value per policy at the cash flow timing", "={av}{r}*(1+{i}{r})^Timing+{prem}{r}-{pw}{r}-{fee}{r}")
    colm("avend", "Account value per policy at month-end", "={avt}{r}*(1+{i}{r})^(1-Timing)")
    colm("sc", "Surrender charge", f"=INDEX(ChargeTable,MIN({{py}}{{r}},{YEARS}),PlanCol)", fmt=RATE)
    colm("mrate", "Adjustment market rate", "=IF(MvaOn=1," + SRC.format(p="Mva", m="{month}{r}") + ",0)", fmt=RATE)
    colm("mva", "Market value adjustment at the cash flow timing",
         "=" + mva_if("{dur}{r}", "{dur}{r}+Timing", "{rate}{r}", "{mrate}{r}"), fmt=RATE8)
    colm("mcvt", "Minimum cash value per policy at the cash flow timing",
         "=MAX(Mcv0*(1+McvRate)^(Timing/12)+McvPct*{prem}{r}-{pw}{r}-McvFee/12,0)",
         "=MAX({mcve}{p}*(1+McvRate)^(Timing/12)+McvPct*{prem}{r}-{pw}{r}-McvFee/12,0)")
    colm("mcve", "Minimum cash value per policy at month-end", "={mcvt}{r}*(1+McvRate)^((1-Timing)/12)")
    colm("sv", "Surrender payment per policy",
         "=MAX(MAX(0,FreeShare*{avt}{r}+(1-FreeShare)*{avt}{r}*(1+{mva}{r}-{sc}{r})),{mcvt}{r})")
    colm("sv0", "Surrender payment per policy with no adjustment",
         "=MAX(FreeShare*{avt}{r}+(1-FreeShare)*{avt}{r}*(1-{sc}{r}),{mcvt}{r})")
    colm("dbpp", "Death or annuitization payment per policy", "=MAX({avt}{r},{mcvt}{r})")
    colm("deaths", "Deaths", "={L}{r}*{qm}{r}", fmt=COUNT)
    colm("surr", "Surrenders", "=({L}{r}-{deaths}{r})*{wm}{r}", fmt=COUNT)
    colm("anns", "Annuitizations", "=({L}{r}-{deaths}{r}-{surr}{r})*{am}{r}", fmt=COUNT)
    colm("mat", "Maturities", "=IF({dur}{r}=MatureDur,{L}{r}-{deaths}{r}-{surr}{r}-{anns}{r},0)", fmt=COUNT)
    colm("stay", "Policies in force at month-end", "={L}{r}-{deaths}{r}-{surr}{r}-{anns}{r}-{mat}{r}", fmt=COUNT)
    colm("prems", "Premiums", "={L}{r}*{prem}{r}")
    colm("db", "Death benefits", "={deaths}{r}*{dbpp}{r}")
    colm("surrpaid", "Surrender payments", "={surr}{r}*{sv}{r}")
    colm("pwpaid", "Partial withdrawals", "={L}{r}*{pw}{r}")
    colm("annpaid", "Annuitization payments", "={anns}{r}*{dbpp}{r}")
    colm("matpaid", "Maturity payments", "={mat}{r}*{avt}{r}")
    colm("scamt", "Surrender charges kept", "={surr}{r}*MAX({avt}{r}-{sv0}{r},0)")
    colm("mvaamt", "Market value adjustments paid", "={surr}{r}*({sv}{r}-{sv0}{r})")
    colm("infl", "Expense inflation factor", "=(1+Infl)^(({month}{r}-1)/12)", fmt=RATE8)
    colm("maint", "Maintenance expenses", "={L}{r}*Maint/12*{infl}{r}+{L}{r}*{av}{r}*MaintAV/12")
    colm("acq", "Acquisition expenses", "=IF({py}{r}=1,{prems}{r}*AcqFY,0)+IF({dur}{r}=0,{L}{r}*AcqPP*{infl}{r},0)")
    colm("up", "Commissions up front", "=IF({py}{r}=1,{prems}{r}*UpPrem+{L}{r}*{av}{r}*UpAV/12,0)")
    colm("trail", "Renewal commissions",
         f"=IF({{py}}{{r}}>1,{{prems}}{{r}}*INDEX(TrailPremByYear,MIN({{py}}{{r}}-1,{YEARS}))"
         f"+{{L}}{{r}}*{{av}}{{r}}*INDEX(TrailAVByYear,MIN({{py}}{{r}}-1,{YEARS}))/12,0)")
    colm("ncf", "Net cash flow",
         "={prems}{r}-{db}{r}-{surrpaid}{r}-{pwpaid}{r}-{annpaid}{r}-{matpaid}{r}-{maint}{r}-{acq}{r}-{up}{r}-{trail}{r}")
    colm("df", "Discount factor to the cash flow timing", "=(1+Disc)^(-({month}{r}-1+Timing)/12)", fmt=RATE8)
    colm("pv", "Present value of the net cash flow", "={ncf}{r}*{df}{r}")
    colm("avif", "Account value in force at month-end", "={stay}{r}*{avend}{r}")
    colm("scn", "Surrender charge next month", f"=INDEX(ChargeTable,MIN(INT(({{dur}}{{r}}+1)/12)+1,{YEARS}),PlanCol)", fmt=RATE)
    colm("raten", "Credited rate next month", "=IF(MOD({dur}{r}+1,GMonths)=0," + clamp.format(x=ren_next) + ",{rate}{r})", fmt=RATE)
    colm("mvae", "Market value adjustment at month-end",
         "=" + mva_if("{dur}{r}+1", "{dur}{r}+1", "{raten}{r}", SRC.format(p="Mva", m="{month}{r}+1")), fmt=RATE8)
    colm("cve", "Cash value per policy at month-end",
         "=IF({L}{r}<0.000000001,0,MAX(MAX(0,FreeShare*IF({stay}{r}>0,{avend}{r},0)+(1-FreeShare)*IF({stay}{r}>0,{avend}{r},0)"
         "*(1+{mvae}{r}-{scn}{r})),{mcve}{r}))")
    colm("cvif", "Cash value in force at month-end", "={stay}{r}*{cve}{r}")
    colm("respv", "Reserve at month-end: present value of later cash flows",
         "=IF({month}{r}=" + str(N) + ",0,-SUM({pv}{n}:{pv}$" + str(RN) + ")*(1+Disc)^({month}{r}/12))")

    letter = pj.write()
    c = wp[f"B{field_row['Mva0']}"]
    c.value = c.value.replace("$RATE$FIRST", f"${letter['rate']}${pj.R0}")

    rng = pj.rng
    results = [
        ("Account value in force", "=PolicyCount*AV0"),
        ("Cash value in force", "=PolicyCount*CV0"),
        ("Reserve: present value of future benefits, expenses and commissions less premiums", f"=-SUM({rng('pv')})"),
        ("Present value of premiums", f"=SUMPRODUCT({rng('prems')},{rng('df')})"),
        ("Present value of death benefits", f"=SUMPRODUCT({rng('db')},{rng('df')})"),
        ("Present value of surrender payments and partial withdrawals",
         f"=SUMPRODUCT({rng('surrpaid')},{rng('df')})+SUMPRODUCT({rng('pwpaid')},{rng('df')})"),
        ("Present value of annuitization payments", f"=SUMPRODUCT({rng('annpaid')},{rng('df')})"),
        ("Present value of maturity payments", f"=SUMPRODUCT({rng('matpaid')},{rng('df')})"),
        ("Present value of expenses", f"=SUMPRODUCT({rng('maint')},{rng('df')})+SUMPRODUCT({rng('acq')},{rng('df')})"),
        ("Present value of commissions", f"=SUMPRODUCT({rng('up')},{rng('df')})+SUMPRODUCT({rng('trail')},{rng('df')})"),
        (f"Policies in force after {N} months", f"=Projection!${letter['stay']}${RN}"),
    ]
    b.policy_results(res0, results)

    # ---------------------------------------------------------------- Reference and Check
    compare = [
        # (the engine's detail column, workbook expression, label, format)
        ("inforce_bom", "Projection!{L}{r}", "Policies in force at the start", COUNT),
        ("deaths", "Projection!{deaths}{r}", "Deaths", COUNT),
        ("lapses", "Projection!{surr}{r}", "Surrenders", COUNT),
        ("annuitizations", "Projection!{anns}{r}", "Annuitizations", COUNT),
        ("maturity_count", "Projection!{mat}{r}", "Maturities", COUNT),
        ("credited_rate", "Projection!{rate}{r}", "Credited rate", RATE8),
        ("wx_annual", "Projection!{w}{r}", "Lapse rate, annual", RATE8),
        ("account_value_bom", "Projection!{L}{r}*Projection!{av}{r}", "Account value in force at the start", MONEY),
        ("premiums", "Projection!{prems}{r}", "Premiums", MONEY),
        ("partial_withdrawals", "Projection!{pwpaid}{r}", "Partial withdrawals", MONEY),
        ("death_benefits", "Projection!{db}{r}", "Death benefits", MONEY),
        ("annuitization_av", "Projection!{annpaid}{r}", "Annuitization payments", MONEY),
        ("maturities", "Projection!{matpaid}{r}", "Maturity payments", MONEY),
        ("surrenders", "Projection!{surrpaid}{r}+Projection!{pwpaid}{r}+Projection!{matpaid}{r}",
         "Surrender payments, partial withdrawals and maturity payments", MONEY),
        ("surrender_charges", "Projection!{scamt}{r}", "Surrender charges kept", MONEY),
        ("mva", "Projection!{mvaamt}{r}", "Market value adjustments paid", MONEY),
        ("maintenance_expenses", "Projection!{maint}{r}", "Maintenance expenses", MONEY),
        ("acquisition_expenses", "Projection!{acq}{r}", "Acquisition expenses", MONEY),
        ("commissions_upfront", "Projection!{up}{r}", "Commissions up front", MONEY),
        ("commissions_trail", "Projection!{trail}{r}", "Renewal commissions", MONEY),
        ("net_cash_flow", "Projection!{ncf}{r}", "Net cash flow", MONEY),
        ("pv_net_cash_flow", "Projection!{pv}{r}", "Present value of the net cash flow", MONEY),
        ("account_value_eom", "Projection!{avif}{r}", "Account value in force at month-end", MONEY),
        ("cash_value_per_policy_eom", "Projection!{cve}{r}", "Cash value per policy at month-end", MONEY),
        ("cash_value_inforce_eom", "Projection!{cvif}{r}", "Cash value in force at month-end", MONEY),
        ("reserve_eom", "Projection!{respv}{r}", "Reserve at month-end: present value of later cash flows", MONEY),
    ]
    detail, summary = b.reference_values(mps)
    opening = {i: (s["policy_count"] * s["account_value_per_policy"], s["opening_cash_value_total"], s["opening_reserve"])
               for i, s in summary.items()}
    b.reference_sheet(mps, compare, detail, ["Account value in force at the valuation date", "Cash value in force at the valuation date",
                                             "Reserve at the valuation date: present value"], opening)
    b.check_sheet(mps, compare, letter, pj.R0, [("Account value in force", "B"), ("Cash value in force", "C"),
                                                ("Reserve: present value of future benefits, expenses and commissions less premiums", "D")])
    return mps, len(pj.cols)
