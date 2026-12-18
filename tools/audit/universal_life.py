"""Starter universal life with a specified-premium secondary guarantee (us_ulsg)."""
import csv
import datetime as dt
from pathlib import Path

from openpyxl.utils import get_column_letter as L

from workbook import (COUNT, DATE, INT, MONEY, RATE, RATE8, RATE9, Projection, choose,
                      f_in, f_link, f_norm, f_title, header, load_assumptions, put, select_mortality_formula)

from workbook import cost  # noqa: E402  (the expense and commission items)

PRODUCTS = ("ul",)

SAMPLE_REASONS = {
    "U0003147": "Near the block medians, with the death benefit corridor binding later",
    "U0001829": "Female COI, waived charges and forced lapse after the guarantee ends",
    "U0002472": "Lowest opening account value, with a short time to the first projected renewal",
    "U0004600": "Lowest modal premium, testing the specified minimum shortfall",
    "U0000057": "Oldest male issue age, testing late-age mortality and maturity",
    "U0000365": "Largest face, testing charges per thousand and early surrender charges",
    "U0001242": "Largest opening account value, testing asset charges and commissions",
    "U0004438": "Largest modal premium and excess over the commission target",
    "U0000085": "January anniversary with a premium in the first projected month",
    "U0002986": "Modal premium just above the commission target",
}

# Internal Revenue Code section 7702(d), GPT corridor percentages at ages 40 through 75.
GPT = (250, 243, 236, 229, 222, 215, 209, 203, 197, 191, 185, 178, 171, 164, 157, 150,
       146, 142, 138, 134, 130, 128, 126, 124, 122, 120, 119, 118, 117, 116, 115, 113,
       111, 109, 107, 105)


def charge_table(path):
    with path.open(newline="", encoding="utf-8-sig") as stream:
        rows = csv.DictReader(line for line in stream if line.strip() and not line.lstrip().startswith("#"))
        rates = {(int(r["issue_age"]), int(r["policy_year"])): float(r["rate"]) for r in rows}
    ages = range(min(a for a, _ in rates), max(a for a, _ in rates) + 1)
    years = max(y for _, y in rates)
    assert len(rates) == len(ages) * years, f"{path}: an incomplete charge table"
    return ages, years, rates


def assumption_sheet(b, y, u, g, path):
    wa = b.assumptions_sheet(f"Source: {b.rel(b.apath)} and its inherited files.",
                             title="Universal life assumptions", widths=(43, 20, 59))
    c, cap, credit = u["charges"], u["charges"]["guaranteed"], u["crediting"]
    exp = acq = cost.view(y)
    coif, coim = [next(rule["value"] for rule in u["coi"]["scalar"]
                       if rule.get("sex", sex) == sex and set(rule) <= {"sex", "value"})
                  for sex in ("female", "male")]
    # A blank underwriting class and nonsmoker status select the default mortality scalar.
    mort = next(rule["value"] for rule in y["mortality"]["scalar"] if set(rule) == {"value"})
    coi_path, cap_path = (path / u["coi"][key] for key in ("table", "guaranteed_table"))
    surrender_path = path / u["surrender_charge_per_1000"]["table"]
    coi_ages, coi_n, coi = charge_table(coi_path)
    cap_ages, cap_n, cap_coi = charge_table(cap_path)
    sc_ages, sc_n, sc = charge_table(surrender_path)
    assert coi_ages == cap_ages and coi_n == cap_n
    scalars = [
        ("Annual discount rate", "Disc", y["discount_rate"], RATE, ""),
        ("Cash flow timing", "Timing", b.TAU, RATE, "Fraction of a month from its start"),
        ("Annual expense inflation", "Infl", exp["inflation"], RATE, ""),
        ("Annual maintenance per policy", "Maint", exp["maint_per_policy"], MONEY, ""),
        ("Annual maintenance on account value", "MaintAV", exp["maint_av"], RATE, ""),
        ("Expense share of premium", "PremExp", exp["maint_premium"], RATE, ""),
        ("Premium tax rate", "PremTax", exp["premium_tax"], RATE, ""),
        ("Acquisition per policy", "AcqPolicy", acq["acq_per_policy"], MONEY, ""),
        ("Acquisition per 1,000 of face", "AcqFace", acq["acq_per_1000"], MONEY, ""),
        ("Acquisition on first-year premium", "AcqPrem", acq["acq_premium"], RATE, ""),
        ("Crediting guarantee months", "CreditMonths", credit["guarantee_months"], INT, ""),
        ("Stub credited rate", "StubRate", credit["stub"]["rate"], RATE, "Used when the opening rate is blank"),
        ("Issue credited rate", "IssueRate", credit["issue"]["rate"], RATE, ""),
        ("Renewal scenario tenor", "RenewTenor", credit["renewal"]["tenor"], "General", ""),
        ("Renewal multiplier", "RenewScalar", credit["renewal"]["scalar"], RATE, ""),
        ("Renewal spread", "RenewSpread", credit["renewal"]["spread"], RATE, ""),
        ("Crediting floor", "CreditFloor", credit["floor"], RATE, ""),
        ("Crediting ceiling", "CreditCeiling", credit["ceiling"], RATE, ""),
        ("Current COI multiplier, female", "CoiFemale", coif, RATE, "Only the current schedule is multiplied"),
        ("Current COI multiplier, male", "CoiMale", coim, RATE, ""),
        ("Annual discount for amount at risk", "NarDisc", u["nar_discount_rate"], RATE, ""),
        ("Current monthly policy fee", "PolicyFee", c["policy_fee_monthly"], MONEY, ""),
        ("Maximum monthly policy fee", "MaxPolicyFee", cap["policy_fee_monthly"], MONEY, ""),
        ("Current annual account value fee", "AvFee", c["pct_of_av_annual"], RATE, ""),
        ("Maximum annual account value fee", "MaxAvFee", cap["pct_of_av_annual"], RATE, ""),
        ("Premium stop age", "StopAge", u["premium_stop_age"], INT, ""),
        ("Maturity age", "MaturityAge", u.get("maturity_age", max(coi_ages) + coi_n), INT,
         "If not specified, one year above the oldest attained age in the COI table"),
        ("Annual specified premium", "SpecifiedPremium", g["specified_premium_annual"], MONEY, "One twelfth falls due each month"),
        ("Guarantee ends at age", "GuaranteeAge", g["to_age"], INT, "No catch-up after a failed test"),
        ("Mortality multiplier", "MortScalar", mort, RATE, "Default for these records"),
        ("Annual mortality improvement", "ImpRate", y["mortality"]["improvement"]["rate"], RATE, ""),
        ("Mortality base year", "ImpBase", y["mortality"]["improvement"]["base_year"], INT, ""),
    ]
    b.assumption_scalars(wa, scalars)

    series = [
        ("Annual lapse rate", "LapseRate", y["lapse"]["rates_by_policy_year"], RATE),
        ("Current premium load", "LoadRate", c["premium_load_by_policy_year"], RATE),
        ("Maximum premium load", "MaxLoadRate", cap["premium_load_by_policy_year"], RATE),
        ("Current monthly fee per 1,000", "FaceRate", c["per_1000_face_monthly_by_policy_year"], MONEY),
        ("Maximum monthly fee per 1,000", "MaxFaceRate", cap["per_1000_face_monthly_by_policy_year"], MONEY),
        ("Commission at target", "TargetRate", exp["comm_target"], RATE),
        ("Commission above target", "ExcessRate", exp["comm_excess"], RATE),
        ("Annual account value commission", "AvCommRate", [0] + exp["comm_renewal_av"], RATE),
        ("Annual withdrawal share", "WithdrawalRate", choose(u["partial_withdrawal_by_policy_year"], "UL1") or [0], RATE),
    ]
    put(wa, "E2", "Policy-year schedules (hold the last rate)", f_title)
    header(wa, 4, ["Policy year"] + [s[0] for s in series], col=5)
    n = max(len(s[2]) for s in series)
    for k in range(n):
        put(wa, f"E{5+k}", k + 1, f_norm, INT)
    for col, (_, name, rates, fmt) in enumerate(series, 6):
        letter = L(col)
        wa.column_dimensions[letter].width = 17
        for k in range(n):
            if k < len(rates):
                put(wa, f"{letter}{5+k}", rates[k], f_in, fmt)
            else:
                put(wa, f"{letter}{5+k}", f"={letter}{4+k}", f_norm, fmt)
        b.name(name, f"Assumptions!${letter}$5:${letter}${4+n}")

    def table(title, source, name, col, ages, years, rates):
        start = 42
        put(wa, f"{L(col)}{start-2}", title, f_title)
        put(wa, f"{L(col)}{start-1}", f"Source: {b.rel(source)}.")
        header(wa, start, ["Issue age"] + [f"Year {i}" for i in range(1, years + 1)], col=col)
        for row, age in enumerate(ages, start + 1):
            put(wa, f"{L(col)}{row}", age, f_norm, INT)
            for k in range(1, years + 1):
                put(wa, f"{L(col+k)}{row}", rates[age, k], f_in, RATE)
        b.name(name, f"Assumptions!${L(col+1)}${start+1}:${L(col+years)}${start+len(ages)}")

    table("Current annual COI per 1,000", coi_path, "CoiTable", 1, coi_ages, coi_n, coi)
    table("Maximum annual COI per 1,000", cap_path, "MaxCoiTable", 7, cap_ages, cap_n, cap_coi)
    table("Surrender charge per 1,000", surrender_path, "SurrenderTable", 13, sc_ages, sc_n, sc)
    put(wa, "X40", "GPT death benefit corridor", f_title)
    put(wa, "X41", "Source: Internal Revenue Code section 7702(d).")
    header(wa, 42, ["Attained age", "Factor"], col=24)
    for k, value in enumerate(GPT + (105,) * 15 + (104, 103, 102, 101, 100), 43):
        put(wa, f"X{k}", k - 3, f_norm, INT)
        put(wa, f"Y{k}", value / 100, f_in, RATE)
    b.name("CorridorTable", "Assumptions!$Y$43:$Y$98")
    wa.freeze_panes = "A5"
    return coi_ages, sc_ages


def build(b):
    y = load_assumptions(b.apath)
    u = y["universal_life"]
    g, = u["secondary_guarantees"]
    assert (g["name"], g["kind"], g["catch_up"], u["nar_on"], u["corridor"]) == (
        "spec", "specified_premium", "not_allowed", "start_of_month", "gpt")
    assert choose(u["premium_persistency_by_policy_year"], "UL1") == [1]
    assert y["mortality"]["improvement"]["type"] == "generational"
    assert not any(y.get(k) for k in ("rpu_election", "policy_loans", "riders"))
    by_id = {m["id"]: m for m in b.inforce}
    mps = [by_id[i] for i in list(SAMPLE_REASONS)[:b.samples]]
    assert all((m["plan_code"], m["smoker"], m["uw_class"], m["db_option"], m["premium_mode"]) ==
               ("UL1", "nonsmoker", "", "A", "annual") for m in mps)
    b.read_me(
        "Universal life with a secondary guarantee",
        "typical balances, the benefit corridor, waived charges, default, and a range of ages, faces and premiums",
        "Annual premiums, current and maximum deductions, interest, the GPT death benefit corridor, the specified-premium "
        "guarantee, deaths, surrenders, maturity, expenses, commissions, account and cash values, and present-value reserves.",
        "This workbook does not calculate statutory reserves, including the VM-20 net premium reserve, or scenario-based reserves. "
        "It does not model loans, riders, reinsurance, increasing death benefits or shadow accounts.",
        "Premiums and deductions are included before crediting interest. Deaths and surrenders are paid at the cash flow timing. "
        "A guarantee may waive charges the account value cannot cover. Without it, the lives remaining after deaths and voluntary "
        "surrenders lapse without payment. The engine combines surrenders, withdrawals and maturity payments in one total. "
        "The in-force crediting rate overrides the initial calculated rate when supplied. Renewal crediting uses the last available scenario rate at the start of the reset month.",
        f"Starter projection and line {b.name_}, {b.rel(b.inforce_path)}, {b.rel(b.apath)} and inherited assumptions, "
        f"{b.rel(b.scen_path)}, shipped mortality and the Internal Revenue Code section 7702(d) corridor.",
        "The reserve shown is the present value of future net outgo, with no floor. Per-policy amounts and rates may remain "
        "visible as diagnostics after the policy ends, but the cash flows and balances in force are zero.",
        input_sheets="Assumptions, Scenario and Mortality")

    def row(m):
        return [m["id"], m["sex"], int(m["issue_age"]), dt.date.fromisoformat(m["issue_date"]), float(m["policy_count"]),
                float(m["face"]), float(m["modal_premium"]), int(m["pay_years"]), float(m["account_value"]),
                float(m["credited_rate"]) if m["credited_rate"] else None, float(m["target_premium"] or 0),
                float(m["surrender_charge_face"]) if m["surrender_charge_face"] else None, SAMPLE_REASONS[m["id"]]]
    b.inforce_sheet(mps, ["Policy ID", "Sex", "Issue age", "Issue date", "Policy count", "Face per policy",
                         "Annual premium per policy", "Pay years", "Opening AV per policy", "Opening credited rate",
                         "Target premium per policy", "Surrender charge face", "Sample covers"], row,
                    {4: DATE, 5: COUNT, 6: MONEY, 7: MONEY, 8: INT, 9: MONEY, 10: RATE, 11: MONEY, 12: MONEY},
                    "All records are annual-pay, nonsmoking, level-benefit UL1.")
    b.scenario_sheet()
    path = Path(b.apath).parent
    sel_n = b.select_mortality_sheet(str((path / y["mortality"]["table"]).resolve()), "NS")
    coi_ages, sc_ages = assumption_sheet(b, y, u, g, path)
    b.policy_sheet(mps)
    fields = [
        ("Sex", "Sex", b.lookup("B"), "General", f_link, ""),
        ("Issue age", "IssueAge", b.lookup("C"), INT, f_link, ""),
        ("Issue date", "IssueDate", b.lookup("D"), DATE, f_link, ""),
        ("Policy count", "PolicyCount", b.lookup("E"), COUNT, f_link, ""),
        ("Face per policy", "Face", b.lookup("F"), MONEY, f_link, ""),
        ("Annual premium per policy", "ModalPremium", b.lookup("G"), MONEY, f_link, ""),
        ("Pay years", "PayYears", b.lookup("H"), INT, f_link, ""),
        ("Opening account value per policy", "OpenAV", b.lookup("I"), MONEY, f_link, ""),
        ("Opening credited rate if supplied", "GivenRate", b.blank("J"), RATE, f_link, ""),
        ("Target premium per policy", "TargetPremium", b.lookup("K"), MONEY, f_link, ""),
        ("Face for surrender charges", "SurrenderFace", '=IF(' + b.blank("L")[1:] + '="",Face,' + b.lookup("L")[1:] + ')',
         MONEY, f_link, "Defaults to the policy face"),
        ("Valuation date", "ValDate", b.VAL, DATE, f_in, ""),
        ("First projected month starts", "StartDate", "=ValDate+1", DATE, f_norm, ""),
        ("Policy months completed", "Dur0", "=(YEAR(StartDate)-YEAR(IssueDate))*12+MONTH(StartDate)-MONTH(IssueDate)",
         INT, f_norm, ""),
        ("Premium-paying years before stop age", "PremYears", "=MAX(0,MIN(PayYears,StopAge-IssueAge))", INT, f_norm, ""),
        ("Secondary guarantee length in months", "GuaranteeMonths", "=MAX(0,12*(GuaranteeAge-IssueAge))", INT, f_norm, ""),
        ("Guaranteed minimum due at opening", "OpenDue", "=MIN(Dur0,GuaranteeMonths)*SpecifiedPremium/12", MONEY, f_norm, ""),
        ("Cumulative premiums at opening", "OpenPaid", "=MIN(ROUNDUP(Dur0/12,0),PremYears)*ModalPremium", MONEY, f_norm, ""),
        ("Premium already paid in the current policy year", "TargetUsed", "=IF(AND(MOD(Dur0,12)>0,INT(Dur0/12)<PremYears),ModalPremium,0)",
         MONEY, f_norm, ""),
        ("Renewal tenor column in Scenario", "RenewCol", "=MATCH(RenewTenor,ScenTenors,0)", INT, f_norm, ""),
        ("Mortality table policy years", "SelN", sel_n, INT, f_norm, ""),
    ]
    _, res0 = b.policy_fields(fields)
    pj = Projection(b)
    col = pj.col
    compare = []

    def tied(key, label, formula, rest=None, fmt=MONEY, ref=None):
        col(key, label, formula, rest, fmt)
        compare.append((ref or key, "Projection!{" + key + "}{r}", label, fmt))

    def annual(name, year="{py}{r}"):
        return "INDEX(" + name + ",MIN(" + year + ",ROWS(" + name + ")))"

    def surrender(year):
        tab = "SurrenderTable"
        return (f"IF({year}>COLUMNS({tab}),0,INDEX({tab},"
                f"MIN(MAX(IssueAge,{min(sc_ages)}),{max(sc_ages)})-{min(sc_ages)}+1,{year})*SurrenderFace/1000)")

    def coi_rate(tab):
        n = f"COLUMNS({tab})"
        return (f"INDEX({tab},MIN(MAX({{age}}{{r}}-MIN({{py}}{{r}},{n})+1,{min(coi_ages)}),"
                f"{max(coi_ages)})-{min(coi_ages)}+1,MIN({{py}}{{r}},{n}))")

    pj.calendar()
    for key in ("py", "age"):
        _, label, _, _, fmt = next(c for c in pj.cols if c[0] == key)
        compare.append(({"py": "policy_year", "age": "attained_age"}[key], "Projection!{" + key + "}{r}", label, fmt))
    col("anniv", "Months since anniversary", "=MOD({dur}{r},12)", fmt=INT)
    tied("inforce_bom", "Policies in force at the start", "=PolicyCount", "={inforce_eom}{p}", COUNT)
    col("live", "Per-policy values reported", "=--({inforce_bom}{r}>=1E-9)", fmt=INT)
    col("av_bom", "Opening AV per policy", "=OpenAV", "={av_end}{p}")
    tied("account_value_bom", "Opening account value", "={inforce_bom}{r}*{av_bom}{r}")
    col("sc_now", "Surrender charge per policy", "=" + surrender("{py}{r}"))
    col("cv_bom", "Opening cash value per policy", "=MAX(0,{av_bom}{r}-{sc_now}{r})")
    tied("cash_value_bom", "Opening cash value", "={inforce_bom}{r}*{cv_bom}{r}")
    col("prem_due", "Premium due", "=--AND({anniv}{r}=0,{py}{r}<=PremYears)", fmt=INT)
    col("pay", "Premium per policy", "={prem_due}{r}*ModalPremium")
    tied("premiums", "Gross premiums", "={inforce_bom}{r}*{pay}{r}")
    col("reset", "Credited rate resets", "=--(MOD({dur}{r},CreditMonths)=0)", fmt=INT)
    col("market", "Scenario renewal rate", "=INDEX(ScenTable,{month}{r},RenewCol)", fmt=RATE)
    col("renew", "Renewal rate after limits", "=MAX(CreditFloor,MIN(CreditCeiling,{market}{r}*RenewScalar+RenewSpread))", fmt=RATE)
    tied("credited_rate", "Annual credited rate",
        '=MAX(CreditFloor,MIN(CreditCeiling,IF(GivenRate<>"",GivenRate,IF({dur}{r}=0,IssueRate,IF({reset}{r},{renew}{r},StubRate)))))',
        "=IF({reset}{r},{renew}{r},{credited_rate}{p})", RATE)
    col("monthly_credit", "Monthly growth factor", "=(1+{credited_rate}{r})^(1/12)", fmt=RATE8)
    col("load_curr", "Current premium load rate", "=" + annual("LoadRate"), fmt=RATE)
    col("load_max", "Maximum premium load rate", "=" + annual("MaxLoadRate"), fmt=RATE)
    col("load", "Premium load per policy", "={pay}{r}*MIN({load_curr}{r},{load_max}{r})")
    tied("front_end_loads", "Premium loads", "={inforce_bom}{r}*{load}{r}")
    col("av_funded", "AV after premium and load", "={av_bom}{r}+{pay}{r}-{load}{r}")
    col("pw", "Requested withdrawal per policy", "=MIN({cv_bom}{r},{av_bom}{r}*" + annual("WithdrawalRate") + "/12)")
    col("face", "Face per policy", "=Face", "={face}{p}-{pw_taken}{p}")
    col("corr", "GPT corridor factor", "=INDEX(CorridorTable,MIN(95,MAX(40,{age}{r}))-39)", fmt=RATE)
    col("db_bom", "Opening death benefit per policy", "=MAX({face}{r},{av_bom}{r}*{corr}{r})")
    tied("death_benefit_per_policy_bom", "Opening death benefit", "=IF({live}{r},{db_bom}{r},0)")
    col("nar", "Net amount at risk per policy", "=MAX(0,{db_bom}{r}/(1+NarDisc)^(1/12)-{av_bom}{r})")
    tied("net_amount_at_risk", "Net amount at risk", "=IF({live}{r},{nar}{r},0)")
    col("coi_curr", "Current COI rate per 1,000", '=IF(Sex="F",CoiFemale,CoiMale)*' + coi_rate("CoiTable"), fmt=RATE)
    col("coi_max", "Maximum COI rate per 1,000", "=" + coi_rate("MaxCoiTable"), fmt=RATE)
    col("coi_bill", "COI due per policy", "={nar}{r}*MIN({coi_curr}{r},{coi_max}{r})/12000")
    col("fee_bill", "Policy fee due per policy", "=MIN(PolicyFee,MaxPolicyFee)")
    col("face_curr", "Current fee per 1,000", "=" + annual("FaceRate"), fmt=RATE)
    col("face_max", "Maximum fee per 1,000", "=" + annual("MaxFaceRate"), fmt=RATE)
    col("face_bill", "Face fee due per policy", "={face}{r}*MIN({face_curr}{r},{face_max}{r})/1000")
    col("av_bill", "AV fee due per policy", "={av_bom}{r}*MIN(AvFee,MaxAvFee)/12")
    col("deduct", "Total deductions due per policy", "={coi_bill}{r}+{fee_bill}{r}+{face_bill}{r}+{av_bill}{r}+{pw}{r}")
    col("default", "Account exhausted", "=--({deduct}{r}>={av_funded}{r})", fmt=INT)
    col("collect", "Share of deductions collected", "=IF({deduct}{r}=0,1,MIN(1,{av_funded}{r}/{deduct}{r}))", fmt=RATE8)
    col("pw_taken", "Withdrawal per policy", "={pw}{r}*{collect}{r}")
    tied("partial_withdrawals", "Partial withdrawals", "={inforce_bom}{r}*{pw_taken}{r}")
    tied("coi_charges", "COI charges", "={inforce_bom}{r}*{coi_bill}{r}*{collect}{r}")
    tied("policy_fees", "Policy fees", "={inforce_bom}{r}*{fee_bill}{r}*{collect}{r}")
    tied("per_1000_charges", "Face fees", "={inforce_bom}{r}*{face_bill}{r}*{collect}{r}")
    tied("me_fees", "Account value fees", "={inforce_bom}{r}*{av_bill}{r}*{collect}{r}")
    tied("coi_charges_guaranteed", "Maximum COI charges", "={inforce_bom}{r}*{nar}{r}*{coi_max}{r}/12000")
    tied("policy_fees_guaranteed", "Maximum policy fees", "={inforce_bom}{r}*MaxPolicyFee")
    tied("per_1000_charges_guaranteed", "Maximum face fees", "={inforce_bom}{r}*{face}{r}*{face_max}{r}/1000")
    tied("me_fees_guaranteed", "Maximum account value fees", "={account_value_bom}{r}*MaxAvFee/12")
    tied("front_end_loads_guaranteed", "Maximum premium loads", "={premiums}{r}*{load_max}{r}")
    tied("charges_capped", "Policies with a capped charge",
         "={inforce_bom}{r}*OR(AND({pay}{r}>0,{load_curr}{r}>{load_max}{r}),PolicyFee>MaxPolicyFee,"
         "AND({face}{r}>0,{face_curr}{r}>{face_max}{r}),AND({av_bom}{r}>0,AvFee>MaxAvFee),{coi_curr}{r}>{coi_max}{r})", fmt=COUNT)
    col("avail", "Guarantee can still apply", "=--AND({dur}{r}<GuaranteeMonths,{inforce_bom}{r}>0)",
        "=--AND({dur}{r}<GuaranteeMonths,{inforce_bom}{r}>0,{sg_spec_pass}{p}=1)", INT)
    col("min_due", "Specified premium due this month", "=IF({dur}{r}<GuaranteeMonths,SpecifiedPremium/12,0)")
    tied("sg_spec_minimum_due", "Cumulative specified premium",
         "=IF({live}{r},OpenDue+{min_due}{r},0)",
         "=IF({live}{r},{sg_spec_minimum_due}{p}+{min_due}{r},0)")
    tied("sg_spec_premiums_paid", "Cumulative premiums paid",
         "=IF({live}{r},OpenPaid+{pay}{r}-{pw_taken}{r},0)",
         "=IF({live}{r},{sg_spec_premiums_paid}{p}+{pay}{r}-{pw_taken}{r},0)")
    tied("sg_spec_pass", "Specified-premium test passes",
         "=--AND({avail}{r},{sg_spec_premiums_paid}{r}>={sg_spec_minimum_due}{r}-1E-9*MAX(1,{sg_spec_minimum_due}{r}))", fmt=INT)
    tied("sg_spec_passing", "Policies passing guarantee test", "={inforce_bom}{r}*{sg_spec_pass}{r}", fmt=COUNT)
    tied("av_exhausted", "Account value exhausted flag", "=IF({live}{r},{default}{r},0)", fmt=INT)
    col("held", "Guarantee prevents default", "={default}{r}*{sg_spec_pass}{r}", fmt=INT)
    tied("guarantee_cost_coi", "Waived COI", "={held}{r}*({inforce_bom}{r}*{coi_bill}{r}-{coi_charges}{r})")
    tied("guarantee_cost_fees", "Waived policy, face and AV fees",
         "={held}{r}*{inforce_bom}{r}*({fee_bill}{r}+{face_bill}{r}+{av_bill}{r})*(1-{collect}{r})")
    tied("guarantee_cost", "Total waived deductions", "={guarantee_cost_coi}{r}+{guarantee_cost_fees}{r}")
    col("av_net", "AV after deductions per policy", "=MAX(0,{av_funded}{r}-{deduct}{r})")
    col("av_mid", "AV at cash flow timing per policy", "={av_net}{r}*{monthly_credit}{r}^Timing")
    col("av_full", "AV after a month of interest", "={av_net}{r}*{monthly_credit}{r}")
    tied("cash_value_per_policy_at_timing", "Cash value at payment per policy", "=IF({live}{r},MAX(0,{av_mid}{r}-{sc_now}{r}),0)")
    col("db_mid", "Death benefit at payment per policy", "=MAX({face}{r}-{pw_taken}{r},{av_mid}{r}*{corr}{r})")
    tied("death_benefit_per_policy", "Death benefit at payment", "=IF({live}{r},{db_mid}{r},0)")
    tied("corridor_binding", "Corridor sets death benefit",
         "=--AND({live}{r},{av_mid}{r}*{corr}{r}>{face}{r}-{pw_taken}{r})", fmt=INT)
    tied("qx_table", "Annual mortality table rate", "=" + select_mortality_formula("IssueAge", "{py}{r}"), fmt=RATE8)
    tied("improvement_factor", "Mortality improvement factor", "=(1-ImpRate)^({year}{r}-ImpBase)", fmt=RATE8)
    tied("qx_annual", "Annual death rate",
         "=IF({age}{r}>MortMaxAge+SelN-1,1,MIN(1,{qx_table}{r}*MortScalar*{improvement_factor}{r}))", fmt=RATE8)
    tied("qx_monthly", "Monthly death rate", "=1-(1-{qx_annual}{r})^(1/12)", fmt=RATE9)
    tied("wx_annual", "Annual lapse rate", "=" + annual("LapseRate"), fmt=RATE)
    col("vol_rate", "Monthly voluntary lapse assumption", "=1-(1-{wx_annual}{r})^(1/12)", fmt=RATE9)
    tied("wx_monthly", "Monthly lapse rate", "=IF({live}{r},{vol_rate}{r},0)", fmt=RATE9)
    tied("deaths", "Deaths", "={inforce_bom}{r}*{qx_monthly}{r}", fmt=COUNT)
    col("voluntary", "Voluntary surrenders", "=({inforce_bom}{r}-{deaths}{r})*{vol_rate}{r}", fmt=COUNT)
    tied("forced", "Forced lapses", "=IF(AND({default}{r},NOT({sg_spec_pass}{r})),{inforce_bom}{r}-{deaths}{r}-{voluntary}{r},0)",
         fmt=COUNT, ref="forced_lapses")
    tied("guarantee_lapses", "Forced lapses on guarantee failure", "={avail}{r}*{forced}{r}", fmt=COUNT)
    tied("lapses", "Total surrenders and lapses", "={voluntary}{r}+{forced}{r}", fmt=COUNT)
    col("survive", "Policies after deaths and lapses", "=MAX(0,{inforce_bom}{r}-{deaths}{r}-{lapses}{r})", fmt=COUNT)
    tied("maturity_count", "Policies maturing", "=IF(AND({anniv}{r}=11,{age}{r}+1>=MaturityAge),{survive}{r},0)", fmt=COUNT)
    tied("inforce_eom", "Closing policy count",
         "=IF(AND({default}{r},NOT({sg_spec_pass}{r})),0,{survive}{r}-{maturity_count}{r})", fmt=COUNT)
    tied("guaranteed_zero_av_inforce", "Policies held at zero account value", "={held}{r}*{inforce_eom}{r}", fmt=COUNT)
    tied("death_benefits", "Death benefits", "={deaths}{r}*{db_mid}{r}")
    tied("surrender_pay", "Surrender payments", "={voluntary}{r}*{cash_value_per_policy_at_timing}{r}", ref="full_surrenders")
    tied("surrender_charges", "Surrender charges retained", "={voluntary}{r}*MIN({sc_now}{r},{av_mid}{r})")
    tied("maturities", "Maturity payments", "={maturity_count}{r}*{av_mid}{r}")
    tied("surrenders", "Surrender, withdrawal and maturity payments", "={surrender_pay}{r}+{partial_withdrawals}{r}+{maturities}{r}")
    tied("av_released_deaths", "Account value released on death", "={deaths}{r}*{av_mid}{r}")
    tied("av_released_surrenders", "Account value released on surrender", "={voluntary}{r}*{av_mid}{r}")
    tied("av_released_lapses", "Account value released on default", "={forced}{r}*{av_mid}{r}")
    tied("av_released_maturities", "Account value released on maturity", "={maturities}{r}")
    tied("interest_credited", "Interest credited",
         "={inforce_eom}{r}*({av_full}{r}-{av_net}{r})+({inforce_bom}{r}-{inforce_eom}{r})*({av_mid}{r}-{av_net}{r})")
    col("av_end", "Closing AV per policy", "=IF({inforce_eom}{r}>0,{av_full}{r},0)")
    tied("account_value_eom", "Closing account value", "={inforce_eom}{r}*{av_end}{r}")
    col("sc_next", "Next month's surrender charge", "=" + surrender("({py}{r}+({anniv}{r}=11))"))
    tied("cash_value_per_policy_eom", "Closing cash value per policy", "=IF({live}{r},MAX(0,{av_end}{r}-{sc_next}{r}),0)")
    tied("cash_value_eom", "Closing cash value", "={inforce_eom}{r}*{cash_value_per_policy_eom}{r}", ref="cash_value_inforce_eom")
    col("infl", "Expense inflation factor", "=(1+Infl)^(({month}{r}-1)/12)", fmt=RATE8)
    tied("maintenance_expenses", "Maintenance expenses",
         "=({inforce_bom}{r}*Maint*{infl}{r}+{account_value_bom}{r}*MaintAV)/12")
    tied("premium_expenses", "Premium expenses", "={premiums}{r}*PremExp")
    tied("premium_tax", "Premium tax", "={premiums}{r}*PremTax")
    tied("acquisition_expenses", "Acquisition expenses", "=IF({dur}{r}=0,{inforce_bom}{r}*(AcqPolicy+Face*AcqFace/1000),0)"
         "+IF({py}{r}=1,{premiums}{r}*AcqPrem,0)")
    tied("expenses", "Total expenses", "={maintenance_expenses}{r}+{premium_expenses}{r}+{premium_tax}{r}+{acquisition_expenses}{r}")
    col("target_beg", "Premium already paid this policy year", "=TargetUsed", "=IF({anniv}{r}=0,0,{target_beg}{p}+{pay}{p})")
    col("target_pay", "Premium at target per policy", "=MIN({pay}{r},MAX(0,TargetPremium-{target_beg}{r}))")
    col("excess_pay", "Premium above target per policy", "={pay}{r}-{target_pay}{r}")
    col("target_comm", "Commission on target premium", "={inforce_bom}{r}*{target_pay}{r}*" + annual("TargetRate"))
    col("excess_comm", "Commission on excess premium", "={inforce_bom}{r}*{excess_pay}{r}*" + annual("ExcessRate"))
    col("av_comm", "Commission on account value", "={account_value_bom}{r}*" + annual("AvCommRate") + "/12")
    tied("commissions_upfront", "First-year commissions", "=IF({py}{r}=1,{target_comm}{r}+{excess_comm}{r},0)")
    tied("commissions_trail", "Renewal commissions", "=IF({py}{r}>1,{target_comm}{r}+{excess_comm}{r}+{av_comm}{r},0)")
    tied("commissions", "Total commissions", "={commissions_upfront}{r}+{commissions_trail}{r}")
    tied("net_cash_flow", "Net cash flow", "={premiums}{r}-{death_benefits}{r}-{surrenders}{r}"
         "-{expenses}{r}-{commissions}{r}")
    tied("discount_factor_bom", "Discount to month start", "=(1+Disc)^(-({month}{r}-1)/12)", fmt=RATE8)
    tied("discount_factor_mid", "Discount to payment timing", "=(1+Disc)^(-({month}{r}-1+Timing)/12)", fmt=RATE8)
    tied("discount_factor_eom", "Discount to month-end", "=(1+Disc)^(-{month}{r}/12)", fmt=RATE8)
    tied("pv_net_cash_flow", "Present value of the net cash flow", "={net_cash_flow}{r}*{discount_factor_mid}{r}")
    tied("reserve_eom", "Reserve at month-end: present value of later cash flows",
         "=IF({month}{r}=" + str(b.N) + ",0,-SUM({pv_net_cash_flow}{n}:{pv_net_cash_flow}$" + str(pj.RN)
         + ")/{discount_factor_eom}{r})")

    letter = pj.write()
    opening_specs = [
        ("Opening account value per policy", "OpenAV", "account_value_per_policy"),
        ("Opening cash value", "Projection!" + letter["cash_value_bom"] + str(pj.R0), "opening_cash_value_total"),
        ("Opening reserve at present value", f"-SUM({pj.rng('pv_net_cash_flow')})", "opening_reserve"),
    ]
    b.policy_results(res0, [(label, "=" + expr) for label, expr, _ in opening_specs])
    detail, summary = b.reference_values(mps)
    for policy, rows in detail.items():
        for i, rr in enumerate(rows):
            rr["cash_value_bom"] = rows[i - 1]["cash_value_inforce_eom"] if i else summary[policy]["opening_cash_value_total"]
            rr["inforce_eom"] = (rows[i + 1]["inforce_bom"] if i + 1 < len(rows)
                                 else rr["inforce_bom"] - rr["deaths"] - rr["lapses"] - rr["maturity_count"])
            rr["full_surrenders"] = rr["surrenders"] - rr["maturities"] - rr["partial_withdrawals"]
            rr["forced_lapses"] = rr["lapses"] - (rr["inforce_bom"] - rr["deaths"]) * rr["wx_monthly"]
    b.reference_sheet(mps, compare, detail, [label for label, _, _ in opening_specs],
                      {i: tuple(s[key] for _, _, key in opening_specs) for i, s in summary.items()})
    b.check_sheet(mps, compare, letter, pj.R0, [(label, L(k)) for k, (label, _, _) in enumerate(opening_specs, 2)],
                  compact_reference=True)
    return mps, len(pj.cols)
