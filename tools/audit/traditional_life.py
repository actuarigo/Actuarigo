"""The traditional life workbooks (products preneed, whole_life, term: us_preneed, us_wl, us_term): their
inputs and their Projection columns, one module for the three, each product a set of options.

The month, after the engine's traditional projection (projection/traditional.go) and the independent
recomputations (check/_lib/preneed_raw.py, whole_life_raw.py, term_raw.py): the select and ultimate
mortality rate with improvement, the lapse rate by policy year, the face (growing for preneed), the
modal premium when due; deaths, then lapses among the survivors, then (term with a post-level period)
the shock lapse before the first post-level anniversary, then expiry at the end of cover. Surrenders take
the cash value at the cash flow timing, linear between the start of the month (after its premium) and its
end. Whole life's cash values are the nonforfeiture values, a calculation the workbook does not
reproduce: they come from the engine's output, as an input column.
"""
import datetime as dt
import os

from openpyxl.utils import get_column_letter as L

from workbook import (COUNT, DATE, INT, MONEY, RATE, RATE8, RATE9, YEARS, Projection, f_bold, f_in, f_link, f_norm, f_title,
                      header, load_assumptions, put)
from starter_tables import select_ultimate_table

PRODUCTS = ("preneed", "whole_life", "term")
TITLES = {"us_preneed": "Preneed whole life (US life company)", "us_wl": "Whole life (US life company)",
          "us_term": "Level term (US life company)"}
STEP = {"single": 12, "annual": 12, "semiannual": 6, "quarterly": 3, "monthly": 1}
SMOKER = {"nonsmoker": "NS", "smoker": "SM", "": ""}


def by_plan(spec, plan):
    """A value that is one value for every record, or rules by plan only."""
    if not isinstance(spec, list) or not spec or not isinstance(spec[0], dict):
        return spec
    for item in spec:
        assert set(item) <= {"plan", "value"}, f"a rule by more than the plan: {item}"
        if item.get("plan", plan) == plan:
            return item["value"]
    raise AssertionError(f"no rule for plan {plan}")


def build(b):
    product = b.line["product"]
    N, TAU = b.N, b.TAU
    y = load_assumptions(b.apath)
    exp, acq, comm, mort = y["expenses"], y["expenses"]["acquisition"], y["commissions"], y["mortality"]
    imp = by_plan(mort.get("improvement") or {"rate": 0, "type": "generational", "base_year": b.VAL.year}, "")
    assert set(imp) <= {"rate", "type", "base_year"}, "a flat improvement rate only"
    assert set(mort) <= {"table", "scalar", "improvement"}, f"unsupported mortality keys {set(mort)}"
    assert not y.get("rpu_election"), "reduced paid-up elections are not in the workbook"
    assert not int(y.get("maturity_age") or 0), "a maturity age is not in the workbook"
    for k in ("riders", "policy_loans", "dividends", "endowment", "cash_values", "premium", "loans"):
        assert not y.get(k), f"{k} is not in the workbook"
    PLT = y.get("post_level_term")
    if PLT:
        assert PLT.get("method", "static") == "static" and set(PLT["art_premium_per_1000"]) == {"start_age", "rates"}
        assert not PLT.get("shock_lapse_basis") and not PLT.get("jump_ratio_lapse")
    has_cv = bool(b.line.get("nonforfeiture"))
    table = os.path.normpath(os.path.join(os.path.dirname(b.apath), by_plan(mort["table"], "")))

    def limit_rule(m):
        """The first death benefit limit rule that matches the record (the layout's attributes), or None."""
        spec = y.get("limited_death_benefit") or "none"
        if not isinstance(spec, list):
            return spec
        attrs = dict(plan=m["plan_code"], graded_schedule=m.get("graded_pcts", ""), rop_flag=m.get("rop", ""))
        for rule in spec:
            if all(attrs.get(k) in (v if isinstance(v, list) else [v]) for k, v in rule.items() if k != "value"):
                return rule["value"]
        return "none"

    def end_months(m):
        """Months from issue to the end of cover (the post-level period's end with one), or 0 for none."""
        x = int(m["issue_age"])
        if m.get("plt_to_age"):
            return (int(m["plt_to_age"]) - x) * 12
        cover = [int(m["coverage_years"]) * 12] if m.get("coverage_years") else []
        cover += [(int(m["coverage_to_age"]) - x) * 12] if m.get("coverage_to_age") else []
        return min(cover) if cover else 0

    def level_months(m):
        cover = [int(m["coverage_years"]) * 12] if m.get("coverage_years") else []
        cover += [(int(m["coverage_to_age"]) - int(m["issue_age"])) * 12] if m.get("coverage_to_age") else []
        return min(cover) if cover else 0

    # ---- the sample records
    def paying(m):
        return "single premium" if m["premium_mode"] == "single" else (
            "premium paying" if b.dur_of(m) < int(m["pay_years"]) * 12 else "paid up")

    def group(m):
        g = (m["plan_code"], paying(m))
        if product == "whole_life":
            g += ("first fifteen years" if b.dur_of(m) < 180 else "later",)
        if product == "term":
            g += ("first two years" if b.dur_of(m) < 24 else "later",)
        return g

    mps = b.pick(group, ages="turn")
    for m in mps:
        assert limit_rule(m) == "none", f"{m['id']}: a limited death benefit is not in the workbook"
        assert m.get("rop", "N") in ("N", "") or product == "preneed", f"{m['id']}: return of premium is not in the workbook"
        assert float(m.get("face_growth") or 0) == 0 or product != "term"
    plans = sorted({m["plan_code"] for m in mps})
    MODEL, rel = b.MODEL, b.rel
    smoker = sorted({SMOKER[m.get("smoker", "")] for m in mps})
    assert len(smoker) == 1, "one smoker class in the sample"
    sel = _read_select(table, smoker[0])
    SELN = len(next(iter(sel["M"].values())))
    ages = sorted(sel["M"])

    # ---------------------------------------------------------------- Read me
    feat = {"preneed": "a preneed whole life policy: single or limited pay by premium mode, a face that grows at the record's rate",
            "whole_life": "a whole life policy: life pay or limited pay, annual premiums",
            "term": "a level term policy: level premiums for the level period" + (", then (where the record has one) a post-level period on "
                    "yearly renewable premiums per 1,000 by attained age with a policy fee, the shock lapse before the first post-level "
                    "anniversary by the premium jump, and the persisting lives' mortality deteriorated by the static method" if PLT else "")}[product]
    covers = (feat + "; select and ultimate mortality with improvement; lapse rates by policy year; deaths, lapses"
              + (" and surrenders for the cash value" if has_cv else "") + (" and expiry at the end of cover" if product == "term" else "")
              + "; maintenance, premium and acquisition expenses; commissions; the net cash flow and its present value; "
              + ("the cash value in force; " if has_cv else "") + "the present-value reserve.")
    not_cov = ("Reinsurance" + (" (the line's yearly renewable term cession is not in the workbook: the figures are the direct "
                                "business only)" if b.line.get("reinsurance") else "")
               + ", the assets behind the block, and the statutory and EBS valuations. The reserve shown is the projection's present "
               "value of future cash flows at the assumption file's discount rate."
               + (" Taken from the engine, not calculated here: the cash value per policy at each month-end and at the valuation "
                  "date, and the adjusted premium, which are the nonforfeiture basis's values (" + rel(MODEL + "/" + b.line["nonforfeiture"])
                  + "); they are inputs in blue on the Policy and Projection sheets, labelled as taken from the engine. The workbook "
                  "uses them for the surrender payment and the cash value in force." if has_cv else "")
               + (" The death benefit limits of the assumption file (graded benefits, a return of premiums): no record of the line "
                  "takes one as shipped, the records' schedules matching none of the file's rules, so the death benefit is the face."
                  if product == "preneed" else "")
               + " Reduced paid-up and extended term options, policy loans and riders.")
    conv = ("The in-force record is the position at the last moment of the valuation date. Issue dates move to the first of their "
            "month. Policy months count from the issue date; a premium falls due at the start of a policy month that is a multiple "
            "of the months between premiums, within the premium paying period. A monthly rate of death or lapse is "
            "1 - (1 - annual rate)^(1/12). The face per policy in projection month t is the record's face grown at its face growth "
            "rate for t months. Every cash flow in a month is paid at the cash flow timing, a fraction of the month. Deaths come "
            "first, then lapses among the survivors"
            + (", then the shock lapse" if PLT else "") + (", then the policies still in force at the end of cover expire" if product == "term" else "")
            + ". The select and ultimate table: issue age by policy year; past its last policy year a rate continues along the "
            "attained age (the issue age that many years older at the last policy year); past the last issue age, the last issue "
            "age's row. Past the table's last attained age (the last issue age plus the select period less 1) the death rate is 1; "
            "the engine reports the table rate it held there, and so does the workbook.")
    b.read_me(TITLES.get(b.name_, b.name_),
              "each plan, both sexes, premium paying and paid-up policies" + (", level and growing faces" if product == "preneed" else "")
              + (", the post-level period" if PLT else "") + ", and short and long durations",
              covers, not_cov, conv,
              f"The starter model as shipped: {rel(MODEL + '/projection.yaml')} (line {b.name_}), {rel(b.apath)}"
              + (" (with the file it extends)" if "extends" in open(b.apath).read() else "")
              + f", {rel(b.inforce_path)}, and the mortality table {rel(table)}.",
              "The engine reports the mortality and lapse rates in every month, also after the last policy has gone or cover has "
              "ended; the workbook does the same." + (" The engine's lapses include the shock lapse." if PLT else ""),
              input_sheets="Assumptions and Mortality" + (" and From the engine" if has_cv else ""))

    # ---------------------------------------------------------------- Inforce (the sample)
    def inforce_row(m):
        d = b.dur_of(m)
        why = f"{m['plan_code']}, {paying(m)}, {d // 12} years in force" + (
            ", growing face" if float(m.get("face_growth") or 0) else "") + (
            ", post-level period to age " + m["plt_to_age"] if m.get("plt_to_age") else "")
        return [m["id"], m["plan_code"], m["sex"], int(m["issue_age"]), dt.date.fromisoformat(m["issue_date"]),
                float(m["policy_count"]), float(m["face"]), float(m.get("face_growth") or 0), m["premium_mode"],
                int(m["pay_years"]), float(m["modal_premium"]), level_months(m), end_months(m), why]
    b.inforce_sheet(mps, ["Policy ID", "Plan code", "Sex", "Issue age", "Issue date", "Policy count", "Face per policy",
                          "Face growth, annual", "Premium mode", "Premium paying years", "Modal premium per policy",
                          "Level period, months", "Months from issue to the end of cover (0: none)", "Sample covers"],
                    inforce_row, {5: DATE, 6: COUNT, 7: MONEY, 8: RATE, 10: INT, 11: MONEY, 12: INT, 13: INT},
                    "The level period and the end of cover come from the record's coverage years, coverage to age and post-level "
                    "age (0: whole life).")

    # ---------------------------------------------------------------- Scenario: not read by these lines
    # ---------------------------------------------------------------- Mortality
    heads = ["Issue age"] + [f"{s}, year {k}" for s in ("Male", "Female") for k in range(1, SELN + 1)]
    b.mortality_sheet(f"Mortality: {os.path.basename(table)}" + (f" ({smoker[0]} rows)" if smoker[0] else ""), heads,
                      [[a] + sel["M"][a] + sel["F"][a] for a in ages], {"MortSel": (2, 1 + 2 * SELN)},
                      [f"Annual rates by issue age (rows) and policy year (columns), {SELN} policy years, male then female.",
                       f"Source: {rel(table)}, as shipped.",
                       "Rate in a calendar year = table rate x scalar x (1 - improvement rate)^(year - base year), at most 1."],
                      key_name="MortAges")

    # ---------------------------------------------------------------- Assumptions
    wa = b.wb.create_sheet("Assumptions")
    wa.column_dimensions["A"].width = 58
    wa.column_dimensions["B"].width = 14
    wa.column_dimensions["C"].width = 64
    put(wa, "A1", "Assumptions", f_title)
    put(wa, "A2", f"Source: {rel(b.apath)} and {rel(MODEL + '/projection.yaml')}, as shipped.")
    header(wa, 4, ["Assumption", "Value", "Note"])
    shock_tab = PLT.get("shock_lapse_by_jump_ratio", []) if PLT else []
    scalars = [
        ("Discount rate, annual", "Disc", y["discount_rate"], RATE, "Discounts the net cash flow"),
        ("Cash flow timing, fraction of the month", "Timing", TAU, RATE, "0.5 is the middle of the month"),
        ("Expense inflation, annual", "Infl", exp["inflation"], RATE, "Applied to per-policy expenses from the projection start"),
        ("Premium expense, share of each premium", "PremPct", by_plan(exp["pct_of_premium"], ""), RATE, "Premium tax and the like"),
        ("Acquisition expense per policy", "AcqPP", by_plan(acq["per_policy"], ""), MONEY, "In the issue month"),
        ("Acquisition expense per 1,000 of face", "AcqPer1000", by_plan(acq["per_1000_face"], ""), MONEY, "In the issue month"),
        ("Acquisition expense, share of first-year premium", "AcqFY", by_plan(acq["pct_of_first_year_premium"], ""), RATE, "Policy year 1"),
        ("Mortality scalar", "MortScalar", by_plan(mort["scalar"], ""), RATE, "Multiplies the table rate"),
        ("Mortality improvement rate, annual", "ImpRate", float(imp.get("rate", 0)), RATE, "Rates fall by this share a year"),
        ("Mortality improvement base year", "ImpBase", int(imp["base_year"]), INT, "The year the table's rates apply to"),
        ("Improvement held at the valuation year", "ImpStatic", 1 if imp.get("type") == "static" else 0, INT,
         "1: static, the valuation year for every month. 0: generational, each month's calendar year"),
        ("Select period of the table, policy years", "SelN", SELN, INT, "The table's policy years; later years continue along the attained age"),
    ]
    if PLT:
        scalars += [
            ("Post-level premium: first age of the rates per 1,000", "ARTStart", int(PLT["art_premium_per_1000"]["start_age"]), INT, "Rates by attained age, below"),
            ("Post-level premium: policy fee per year", "ARTFee", float(PLT.get("art_policy_fee_annual", 0)), MONEY, ""),
            ("Mortality deterioration: effectiveness", "Eff", float(PLT.get("deterioration_effectiveness", 0)), RATE,
             "Share of the shock lapsers who were healthy lives"),
        ]
    for r, (label, nm, val, fmt, note) in enumerate(scalars, start=5):
        put(wa, f"A{r}", label); put(wa, f"B{r}", val, f_in, fmt); put(wa, f"C{r}", note)
        b.name(nm, f"Assumptions!$B${r}")

    # by plan
    p0 = 5 + len(scalars) + 3
    put(wa, f"A{p0 - 1}", "By plan", f_bold)
    header(wa, p0, ["Term"] + plans)
    plan_rows = [("Maintenance expense per policy per year", "Maint", lambda p: by_plan(exp["per_policy_annual"], p), MONEY),
                 ("Commission up front, share of premium", "UpPct", lambda p: by_plan(comm["upfront_pct_of_premium"], p), RATE)]
    plan_named = {}
    for k, (label, nm, fn, fmt) in enumerate(plan_rows):
        r = p0 + 1 + k
        put(wa, f"A{r}", label)
        for j, p in enumerate(plans):
            put(wa, f"{L(2 + j)}{r}", fn(p), f_in, fmt)
            wa.column_dimensions[L(2 + j)].width = max(14, wa.column_dimensions[L(2 + j)].width or 0)
        plan_named[nm] = r
    plast = L(1 + len(plans))
    b.name("PlanNames", f"Assumptions!$B${p0}:${plast}${p0}")

    # by policy year
    t0 = 5
    tab_cols = ["Policy year"] + [f"Lapse rate, {p}" for p in plans] + [f"Renewal commission, share of premium, {p}" for p in plans]
    C0 = 6 + len(plans)
    put(wa, f"{L(C0)}{t0 - 2}", "By policy year", f_bold)
    header(wa, t0, tab_cols, col=C0)
    wa.row_dimensions[t0].height = 45
    by = lambda v, py: v[min(py - 1, len(v) - 1)] if v else 0.0
    for py in range(1, YEARS + 1):
        vals = [py] + [by(by_plan(y["lapse"]["rates_by_policy_year"], p), py) for p in plans]
        vals += [by(by_plan(comm["trail_pct_of_premium_by_policy_year"], p), py) for p in plans]  # renewal year py: policy year py + 1
        for k, v in enumerate(vals):
            c = wa.cell(row=t0 + py, column=C0 + k, value=v)
            c.font, c.number_format = (f_norm if k == 0 else f_in), (INT if k == 0 else RATE)
    for k in range(len(tab_cols)):
        wa.column_dimensions[L(C0 + k)].width = 17
    first, last, np_ = t0 + 1, t0 + YEARS, len(plans)
    col = lambda k: L(C0 + k)
    b.name("LapseTable", f"Assumptions!${col(1)}${first}:${col(np_)}${last}")
    b.name("TrailTable", f"Assumptions!${col(1 + np_)}${first}:${col(2 * np_)}${last}")
    put(wa, f"{col(0)}{last + 2}", f"Policy years after {YEARS} take year {YEARS}'s value. Lapse and commission rates repeat their last "
        "entered value. The renewal commission in row n is for policy year n + 1 (the file's list starts at policy year 2).")
    nxt = last + 4
    if PLT:
        rates = PLT["art_premium_per_1000"]["rates"]
        put(wa, f"{col(0)}{nxt}", "Post-level premium per 1,000 of face, by attained age", f_bold)
        header(wa, nxt + 1, ["Attained age", "Premium per 1,000 per year"], col=C0)
        for k, v in enumerate(rates):
            wa.cell(row=nxt + 2 + k, column=C0, value=int(PLT["art_premium_per_1000"]["start_age"]) + k).font = f_norm
            c = wa.cell(row=nxt + 2 + k, column=C0 + 1, value=float(v))
            c.font, c.number_format = f_in, MONEY
        b.name("ARTRates", f"Assumptions!${col(1)}${nxt + 2}:${col(1)}${nxt + 1 + len(rates)}")
        s0 = nxt + 1
        S = C0 + 3
        put(wa, f"{L(S)}{nxt}", "Shock lapse by premium jump ratio", f_bold)
        header(wa, s0, ["Jump ratio", "Shock lapse rate"], col=S)
        for k, (jr, rate) in enumerate(shock_tab):
            for j, v in enumerate((jr, rate)):
                c = wa.cell(row=s0 + 1 + k, column=S + j, value=float(v))
                c.font, c.number_format = f_in, RATE
        b.name("JumpRatios", f"Assumptions!${L(S)}${s0 + 1}:${L(S)}${s0 + len(shock_tab)}")
        b.name("ShockRates", f"Assumptions!${L(S + 1)}${s0 + 1}:${L(S + 1)}${s0 + len(shock_tab)}")
        put(wa, f"{L(S)}{s0 + len(shock_tab) + 2}", "Linear between the points, the last point's rate past it, 0 at a ratio of 1 or below. "
            "The jump ratio is the first post-level annual premium over the level annual premium; only the first jump shocks.")
        put(wa, f"{L(S)}{s0 + len(shock_tab) + 3}", "Deteriorated rate = rate + shock x effectiveness x max(0, rate - select rate) / (1 - shock), "
            "at most 1; the select rate is a life newly selected at the age at the jump, the same policy years after it.")
    wa.freeze_panes = "A5"

    # ---------------------------------------------------------------- Policy
    wp = b.policy_sheet(mps)
    lookup = b.lookup
    plan_at = lambda nm: f"=INDEX(Assumptions!$B${plan_named[nm]}:${plast}${plan_named[nm]},PlanCol)"
    fields = [
        ("Plan code", "Plan", lookup("B"), "General", f_link, ""),
        ("Column of the plan on the Assumptions sheet", "PlanCol", "=MATCH(Plan,PlanNames,0)", INT, f_norm, ""),
        ("Sex", "Sex", lookup("C"), "General", f_link, ""),
        ("Issue age", "IssueAge", lookup("D"), INT, f_link, ""),
        ("Issue date", "IssueDate", lookup("E"), DATE, f_link, ""),
        ("Policy count", "PolicyCount", lookup("F"), COUNT, f_link, ""),
        ("Face per policy, from the record", "Face", lookup("G"), MONEY, f_link, "The face in force at the valuation date"),
        ("Face growth, annual", "FaceGrowth", lookup("H"), RATE, f_link, "Compounded monthly"),
        ("Premium mode", "Mode", lookup("I"), "General", f_link, ""),
        ("Premium paying years", "PayYears", lookup("J"), INT, f_link, ""),
        ("Modal premium per policy", "ModalPremium", lookup("K"), MONEY, f_link, ""),
        ("Level period, months", "Level", lookup("L"), INT, f_link, "0: none"),
        ("Months from issue to the end of cover", "EndMonths", lookup("M"), INT, f_link, "0: whole life"),
        ("Months between premiums", "Step", '=IF(OR(Mode="single",Mode="annual"),12,IF(Mode="semiannual",6,IF(Mode="quarterly",3,1)))',
         INT, f_norm, ""),
        ("Months in the premium paying period", "PayMonths", '=IF(Mode="single",1,IF(EndMonths>Level,EndMonths,PayYears*12))', INT, f_norm,
         "Single premium: the issue month. With a post-level period, premiums run to the end of cover"),
        ("Valuation date", "ValDate", b.VAL, DATE, f_in, "A month-end"),
        ("First projected month starts", "StartDate", "=ValDate+1", DATE, f_norm, "The day after the valuation date"),
        ("Issue date used", "EffIssue", "=IF(IssueDate>ValDate,IssueDate,DATE(YEAR(IssueDate),MONTH(IssueDate),1))", DATE, f_norm,
         "The first of the issue month"),
        ("Policy months completed at the valuation date", "Dur0",
         "=(YEAR(StartDate)-YEAR(EffIssue))*12+MONTH(StartDate)-MONTH(EffIssue)-IF(DAY(StartDate)<DAY(EffIssue),1,0)", INT, f_norm,
         "The record is the position at the last moment of the valuation date"),
        ("Policy months begun by the valuation date", "Paid0",
         "=IF(IssueDate>ValDate,0,(YEAR(ValDate)-YEAR(EffIssue))*12+MONTH(ValDate)-MONTH(EffIssue)-IF(DAY(ValDate)<DAY(EffIssue),1,0)+1)",
         INT, f_norm, "Whatever fell due in them is in the record"),
        ("Months the face has grown by the first projected month", "FaceMonths0", "=IF(Paid0>0,Dur0-(Paid0-1),0)", INT, f_norm,
         "From the month the record's face is in force in"),
        ("Plan's maintenance expense per policy per year", "Maint", plan_at("Maint"), MONEY, f_link, "The plan's"),
        ("Plan's commission up front, share of premium", "UpPct", plan_at("UpPct"), RATE, f_link, "The plan's"),
    ]
    if PLT:
        fields += [
            ("Attained age at the end of the level period", "AgeAtJump", "=IssueAge+INT(Level/12)", INT, f_norm, ""),
            ("Level annual premium", "LevelAnnual", "=ModalPremium*12/Step", MONEY, f_norm, ""),
            ("First post-level annual premium", "FirstART",
             "=IF(EndMonths>Level,INDEX(ARTRates,AgeAtJump-ARTStart+1)*Face/1000+ARTFee,0)", MONEY, f_norm, "At the age at the jump"),
            ("Jump ratio at the end of the level period", "Jump0", "=IF(EndMonths>Level,FirstART/LevelAnnual,0)", RATE8, f_norm, ""),
            ("Shock lapse rate at the jump", "Shock0",
             "=IF(Jump0<=1,0,IF(Jump0>=MAX(JumpRatios),INDEX(ShockRates,COUNT(JumpRatios)),"
             "INDEX(ShockRates,MATCH(Jump0,JumpRatios,1))+(Jump0-INDEX(JumpRatios,MATCH(Jump0,JumpRatios,1)))"
             "*(INDEX(ShockRates,MATCH(Jump0,JumpRatios,1)+1)-INDEX(ShockRates,MATCH(Jump0,JumpRatios,1)))"
             "/(INDEX(JumpRatios,MATCH(Jump0,JumpRatios,1)+1)-INDEX(JumpRatios,MATCH(Jump0,JumpRatios,1)))))", RATE8, f_norm,
             "From the table on the Assumptions sheet"),
        ]
    if has_cv:
        fields += [
            ("Cash value per policy at the valuation date, from the engine", "CV0", None, MONEY, f_in, "The nonforfeiture basis's; taken from the engine"),
            ("Adjusted premium per year, from the engine", "AdjPrem", None, MONEY, f_in,
             "The nonforfeiture basis's; a premium raises the cash value by it x months between premiums / 12, until the "
             "cash value has reached the face (the nonforfeiture table has ended)"),
        ]
    field_row, res0 = b.policy_fields(fields)

    # ---------------------------------------------------------------- Projection
    pj = Projection(b)
    colm = pj.col
    RN = pj.RN
    selq = ("INDEX(MortSel,MIN(MAX({x},MortMinAge),MortMaxAge)-MortMinAge+1,MIN({py},SelN)+IF(Sex=\"M\",0,SelN))")
    sel_at = lambda x, py: ("IF(" + py + "<=SelN," + selq.format(x=x, py=py) + ","
                            + selq.format(x=f"({x})+({py})-SelN", py="SelN") + ")")
    colm("month", "Projection month", "=1", "={month}{p}+1", INT)
    colm("date", "Month starts", "=StartDate", "=EDATE(StartDate,{month}{r}-1)", DATE)
    colm("dur", "Policy months completed at the start", "=Dur0+{month}{r}-1", fmt=INT)
    colm("py", "Policy year", "=INT({dur}{r}/12)+1", fmt=INT)
    colm("year", "Calendar year", "=YEAR({date}{r})", fmt=INT)
    colm("age", "Attained age", "=IssueAge+{py}{r}-1", fmt=INT)
    colm("qtab", "Table rate, annual", "=" + sel_at("IssueAge", "{py}{r}"), fmt=RATE8)
    colm("imp", "Improvement factor", "=(1-ImpRate)^(IF(ImpStatic=1,YEAR(ValDate),{year}{r})-ImpBase)", fmt=RATE8)
    colm("qb", "Death rate before deterioration, annual",
         "=IF({age}{r}>MortMaxAge+SelN-1,1,MIN(1,{qtab}{r}*MortScalar*{imp}{r}))", fmt=RATE8)
    if PLT:
        colm("post", "Post-level period (1: yes)", "=IF(AND(EndMonths>Level,{dur}{r}>=Level),1,0)", fmt=INT)
        colm("qsel", "Select rate of a life selected at the jump, annual",
             "=IF({post}{r}=1,MIN(1," + sel_at("AgeAtJump", "(INT(({dur}{r}-Level)/12)+1)") + "*MortScalar*{imp}{r}),0)", fmt=RATE8)
        colm("q", "Death rate, annual",
             "=IF(AND({post}{r}=1,{qb}{r}<1,Shock0>0),IF(Shock0>=1,1,MIN(1,{qb}{r}+Shock0*Eff*MAX(0,{qb}{r}-{qsel}{r})/(1-Shock0))),{qb}{r})", fmt=RATE8)
        colm("det", "Mortality deterioration factor", "=IF({qb}{r}>0,{q}{r}/{qb}{r},1)", fmt=RATE8)
    else:
        colm("q", "Death rate, annual", "={qb}{r}", fmt=RATE8)
    colm("w", "Lapse rate, annual", f"=MIN(1,MAX(0,INDEX(LapseTable,MIN({{py}}{{r}},{YEARS}),PlanCol)))", fmt=RATE8)
    colm("qm", "Death rate, monthly", "=1-(1-{q}{r})^(1/12)", fmt=RATE9)
    colm("wm", "Lapse rate, monthly", "=1-(1-{w}{r})^(1/12)", fmt=RATE9)
    colm("L", "Policies in force at the start", "=PolicyCount", "={stay}{p}", COUNT)
    colm("inforce", "Within cover (1: yes)", "=IF(OR(EndMonths=0,{dur}{r}<EndMonths),1,0)", fmt=INT)
    colm("face", "Face per policy", "=IF(AND({inforce}{r}=1,{L}{r}>0),Face*(1+FaceGrowth)^((FaceMonths0+{month}{r}-1)/12),0)")
    colm("due", "Premium due (1: yes)",
         '=IF(AND({dur}{r}<PayMonths,MOD({dur}{r},Step)=0,OR(Mode<>"single",{dur}{r}=0),{inforce}{r}=1),1,0)', fmt=INT)
    if PLT:
        colm("art", "Post-level premium per 1,000 per year", "=IF(AND({post}{r}=1,{inforce}{r}=1),INDEX(ARTRates,{age}{r}-ARTStart+1),0)", fmt=MONEY)
        colm("modal", "Modal premium per policy", "=IF({post}{r}=1,({art}{r}*{face}{r}/1000+ARTFee)*Step/12,ModalPremium)")
        colm("annual_next", "Annual premium per policy from the next policy month",
             "=IF({dur}{r}+1<Level,LevelAnnual,IF({dur}{r}+1<EndMonths,INDEX(ARTRates,IssueAge+INT(({dur}{r}+1)/12)-ARTStart+1)*Face/1000+ARTFee,0))")
        colm("jump", "Premium jump ratio at the next anniversary",
             "=IF(AND(MOD({dur}{r}+1,12)=0,{dur}{r}+1>=Level,{dur}{r}+1<EndMonths,EndMonths>Level),{annual_next}{r}/({modal}{r}*12/Step),0)", fmt=RATE8)
    else:
        colm("modal", "Modal premium per policy", "=ModalPremium")
    colm("deaths", "Deaths", "={L}{r}*{qm}{r}", fmt=COUNT)
    colm("lapses", "Lapses", "=({L}{r}-{deaths}{r})*{wm}{r}", fmt=COUNT)
    if PLT:
        colm("shock", "Shock lapses", "=IF({dur}{r}+1=Level,({L}{r}-{deaths}{r}-{lapses}{r})*Shock0,0)", fmt=COUNT)
    shock = "-{shock}{r}" if PLT else ""
    colm("expiry", "Expiries", "=IF(AND(EndMonths>0,{dur}{r}+1=EndMonths),{L}{r}-{deaths}{r}-{lapses}{r}" + shock + ",0)", fmt=COUNT)
    colm("stay", "Policies in force at month-end", "={L}{r}-{deaths}{r}-{lapses}{r}" + shock + "-{expiry}{r}", fmt=COUNT)
    if has_cv:
        colm("cve", "Cash value per policy at month-end, from the engine", "", fmt=MONEY)  # values filled in below, in blue
        colm("cvs", "Cash value per policy at the start, after a premium due",
             "=IF(CV0>={face}{r},CV0,CV0+{due}{r}*AdjPrem*Step/12)", "=IF({cve}{p}>={face}{r},{cve}{p},{cve}{p}+{due}{r}*AdjPrem*Step/12)")
        colm("cvt", "Surrender payment per policy at the cash flow timing", "=(1-Timing)*{cvs}{r}+Timing*{cve}{r}")
    colm("prems", "Premiums", "={L}{r}*{modal}{r}*{due}{r}")
    colm("db", "Death benefits", "={deaths}{r}*{face}{r}")
    if has_cv:
        colm("surr", "Surrender payments", "={lapses}{r}*{cvt}{r}")
    colm("infl", "Expense inflation factor", "=(1+Infl)^(({month}{r}-1)/12)", fmt=RATE8)
    colm("maint", "Maintenance expenses", "={L}{r}*Maint/12*{infl}{r}")
    colm("premexp", "Premium expenses", "={prems}{r}*PremPct")
    colm("acq", "Acquisition expenses", "=IF({py}{r}=1,{prems}{r}*AcqFY,0)+IF({dur}{r}=0,{L}{r}*(AcqPP*{infl}{r}+AcqPer1000*{face}{r}/1000),0)")
    colm("up", "Commissions up front", "=IF({py}{r}=1,{prems}{r}*UpPct,0)")
    colm("trail", "Renewal commissions", f"=IF({{py}}{{r}}>1,{{prems}}{{r}}*INDEX(TrailTable,MIN({{py}}{{r}}-1,{YEARS}),PlanCol),0)")
    colm("ncf", "Net cash flow", "={prems}{r}-{db}{r}" + ("-{surr}{r}" if has_cv else "") + "-{maint}{r}-{premexp}{r}-{acq}{r}-{up}{r}-{trail}{r}")
    colm("df", "Discount factor to the cash flow timing", "=(1+Disc)^(-({month}{r}-1+Timing)/12)", fmt=RATE8)
    colm("pv", "Present value of the net cash flow", "={ncf}{r}*{df}{r}")
    if has_cv:
        colm("cvif", "Cash value in force at month-end", "={stay}{r}*{cve}{r}")
    colm("respv", "Reserve at month-end: present value of later cash flows",
         "=IF({month}{r}=" + str(N) + ",0,-SUM({pv}{n}:{pv}$" + str(RN) + ")*(1+Disc)^({month}{r}/12))")

    letter = pj.write()
    rng = pj.rng
    results = [("Reserve: present value of future benefits, expenses and commissions less premiums", f"=-SUM({rng('pv')})")]
    if has_cv:
        results.insert(0, ("Cash value in force", "=PolicyCount*CV0"))
    results += [
        ("Present value of premiums", f"=SUMPRODUCT({rng('prems')},{rng('df')})"),
        ("Present value of death benefits", f"=SUMPRODUCT({rng('db')},{rng('df')})"),
    ] + ([("Present value of surrender payments", f"=SUMPRODUCT({rng('surr')},{rng('df')})")] if has_cv else []) + [
        ("Present value of expenses", f"=SUMPRODUCT({rng('maint')},{rng('df')})+SUMPRODUCT({rng('premexp')},{rng('df')})"
                                      f"+SUMPRODUCT({rng('acq')},{rng('df')})"),
        ("Present value of commissions", f"=SUMPRODUCT({rng('up')},{rng('df')})+SUMPRODUCT({rng('trail')},{rng('df')})"),
        (f"Policies in force after {N} months", f"=Projection!${letter['stay']}${RN}"),
    ]
    b.policy_results(res0, results)

    # ---------------------------------------------------------------- Reference and Check
    lapses = "Projection!{lapses}{r}+Projection!{shock}{r}" if PLT else "Projection!{lapses}{r}"
    compare = [
        ("inforce_bom", "Projection!{L}{r}", "Policies in force at the start", COUNT),
        ("qx_table", "Projection!{qtab}{r}", "Table death rate, annual", RATE8),
        ("improvement_factor", "Projection!{imp}{r}", "Improvement factor", RATE8),
        ("qx_annual", "Projection!{q}{r}", "Death rate, annual", RATE8),
    ] + ([("mortality_deterioration", "Projection!{det}{r}", "Mortality deterioration factor", RATE8)] if PLT else []) + [
        ("wx_annual", "Projection!{w}{r}", "Lapse rate, annual", RATE8),
        ("deaths", "Projection!{deaths}{r}", "Deaths", COUNT),
        ("lapses", lapses, "Lapses" + (", the shock lapse included" if PLT else ""), COUNT),
    ] + ([("shock_lapses", "Projection!{shock}{r}", "Shock lapses", COUNT),
          ("jump_ratio", "Projection!{jump}{r}", "Premium jump ratio", RATE8),
          ("art_rate_per_1000", "Projection!{art}{r}", "Post-level premium per 1,000", MONEY)] if PLT else []) + (
        [("expiries", "Projection!{expiry}{r}", "Expiries", COUNT)] if product == "term" else []) + [
        ("face", "Projection!{face}{r}", "Face per policy", MONEY),
        ("premiums", "Projection!{prems}{r}", "Premiums", MONEY),
        ("death_benefits", "Projection!{db}{r}", "Death benefits", MONEY),
    ] + ([("surrenders", "Projection!{surr}{r}", "Surrender payments", MONEY)] if has_cv else []) + [
        ("maintenance_expenses", "Projection!{maint}{r}", "Maintenance expenses", MONEY),
        ("premium_expenses", "Projection!{premexp}{r}", "Premium expenses", MONEY),
        ("acquisition_expenses", "Projection!{acq}{r}", "Acquisition expenses", MONEY),
        ("commissions_upfront", "Projection!{up}{r}", "Commissions up front", MONEY),
        ("commissions_trail", "Projection!{trail}{r}", "Renewal commissions", MONEY),
        ("net_cash_flow", "Projection!{ncf}{r}", "Net cash flow", MONEY),
        ("pv_net_cash_flow", "Projection!{pv}{r}", "Present value of the net cash flow", MONEY),
    ] + ([("cash_value_inforce_eom", "Projection!{cvif}{r}", "Cash value in force at month-end", MONEY)] if has_cv else []) + [
        ("reserve_eom", "Projection!{respv}{r}", "Reserve at month-end: present value of later cash flows", MONEY),
    ]
    detail, summary = b.reference_values(mps)
    if has_cv:
        # the engine's nonforfeiture values, as inputs: the cash value per policy at each month-end, at the valuation
        # date, and the adjusted premium, for the selected record (an INDEX into a block of numbers, one row a record)
        _engine_inputs(b, mps, detail, summary, pj, letter, field_row)
    opening_heads, opening_rows = ["Reserve at the valuation date: present value"], [
        ("Reserve: present value of future benefits, expenses and commissions less premiums", "B")]
    opening = {i: (s["opening_reserve"],) for i, s in summary.items()}
    if has_cv:
        opening_heads.insert(0, "Cash value in force at the valuation date")
        opening_rows = [("Cash value in force", "B"), (opening_rows[0][0], "C")]
        opening = {i: (s["opening_cash_value_total"], s["opening_reserve"]) for i, s in summary.items()}
    b.reference_sheet(mps, compare, detail, opening_heads, opening)
    b.check_sheet(mps, compare, letter, pj.R0, opening_rows)
    return mps, len(pj.cols)


def _read_select(path, smoker):
    with open(path) as f:
        head = next(l for l in f if not l.lstrip().startswith("#")).strip().lower().split(",")
    return select_ultimate_table(path, smoker if "smoker" in head else None)


def _engine_inputs(b, mps, detail, summary, pj, letter, field_row):
    """The sheet 'From the engine': for each sample record, the opening cash value per policy, the adjusted
    premium and the cash value per policy at each month-end, as numbers in blue; the Policy sheet's two cells
    and the Projection sheet's cash value column read the selected record's."""
    we = b.wb.create_sheet("From the engine")
    put(we, "A1", "Taken from the engine: the nonforfeiture basis's values", f_title)
    put(we, "A2", "Not calculated in this workbook: the engine's cash values per policy and adjusted premium for each sample "
        "record, from the same run as the Reference sheet. The workbook uses them as inputs.")
    header(we, 4, ["Policy ID", "Cash value per policy at the valuation date", "Adjusted premium per year"]
           + [f"Cash value per policy, end of month {t}" for t in (1, 2, 3)] + ["..."])
    we.column_dimensions["A"].width = 14
    for k, m in enumerate(mps):
        r = 5 + k
        s = summary[m["id"]]
        we.cell(row=r, column=1, value=m["id"]).font = f_norm
        for j, v in enumerate([s["opening_cash_value_total"] / s["policy_count"], s["adjusted_premium"]]
                              + [row["cash_value_per_policy_eom"] for row in detail[m["id"]]], start=2):
            c = we.cell(row=r, column=j, value=v)
            c.font, c.number_format = f_in, MONEY
    last = 4 + len(mps)
    for nm, colx in (("CV0", "B"), ("AdjPrem", "C")):
        c = b.wp[f"B{field_row[nm]}"]
        c.value = f"=INDEX('From the engine'!${colx}$5:${colx}${last},PolicyRow)"
        c.font = f_link
    cl = letter["cve"]
    for t in range(b.N):
        c = pj.ws[f"{cl}{pj.R0 + t}"]
        c.value = f"=INDEX('From the engine'!${L(4 + t)}$5:${L(4 + t)}${last},PolicyRow)"
        c.font = f_link
