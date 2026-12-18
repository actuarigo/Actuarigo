"""The starter fixed indexed annuity: fixed and budget-funded indexed accounts and their hedge."""
import datetime as dt

from openpyxl.utils import get_column_letter as L

from workbook import (ATTAINED_Q, COUNT, DATE, INT, MONEY, RATE, RATE8, RATE9, YEARS, Projection,
                      f_in, f_link, f_norm, header, load_assumptions, put)

from workbook import cost  # noqa: E402  (the expense and commission items)

PRODUCTS = ("fia",)

# The first two are the clean-room replication records. Pick distinct timing, exposure and strategy mixes.
SAMPLES = {
    "X0000202": "Typical issue age and strategy split. Opening indexed term credits in month 10.",
    "X0000150": "Month 1 ends both the opening indexed term and the charge period. Maturity coincides with a later credit.",
    "X0000008": "A new indexed term starts at valuation. Buy the first hedge without an opening payoff.",
    "X0000115": "Recent issue. The first policy anniversary arrives late in the first projection year.",
    "X0000016": "Young female issue. A long projection to maturity exercises repeated credits and hedges.",
    "X0000062": "High female issue age. Mortality is heavier and maturity arrives relatively early.",
    "X0000123": "Largest indexed share in the starter line. Indexed credits and hedging drive the account.",
    "X0000283": "Largest fixed share in the starter line. Fixed interest is relatively more important.",
    "X0000729": "Smallest opening account. Per-policy expenses are larger relative to the account.",
    "X0000586": "Largest opening account. Tests dollar scaling of strategy credits and their hedge.",
}


def read_inputs(b):
    y = load_assumptions(b.apath)
    fia = y["fixed_indexed_annuity"]
    indexed, fixed = fia["strategies"]
    ct = fia["contract"]
    budget = indexed["renewal"]["budget"]["rate"]
    assert fia["premium_type"] == "single"
    assert (indexed["name"], indexed["method"], fixed["name"], fixed["method"]) == ("INDEX", "specified", "FIXED", "fixed")
    assert set(indexed["renewal"]) == {"budget"} and set(indexed["renewal"]["budget"]) == {"rate"}
    assert budget["tenor"] in b.tenors and set(budget) <= {"tenor", "spread"}
    assert indexed["term_months"] == 12 and "1y" in b.tenors
    assert not y["lapse"].get("dynamic") and not y["paid_up_lapse"]["rates_by_policy_year"]
    assert not ct.get("partial_withdrawal_by_policy_year") and not ct.get("annuitization_rate")
    assert not ct.get("policy_fee") and not ct.get("market_value_adjustment")
    assert not ct["minimum_cash_value"].get("annual_fee")
    exp = cost.view(y)
    assert not (exp["maint_premium"] or exp["premium_tax"] or exp["acq_per_policy"] or exp["acq_per_1000"] or exp["acq_premium"]
                or cost.any_cost(cost.with_items(y, expenses=[])))
    mort = y["mortality"]
    assert mort["scalar"] == 1 and mort["table"].endswith("2012_iam_period_anb.csv")
    assert mort["improvement"]["type"] == "generational" and mort["improvement"]["scale"].endswith("scale_g2_anb.csv")
    return y, fia, indexed, fixed, ct, budget


def build(b):
    y, fia, indexed, fixed, ct, budget = read_inputs(b)
    records = {m["id"]: m for m in b.inforce}
    mps = [records[k] for k in list(SAMPLES)[:b.samples]]
    N, rel = b.N, b.rel
    b.read_me(
        "Fixed indexed annuity (Bermuda reinsurer)",
        "a typical policy, a policy with several interacting features, an indexed term starting in month 1, "
        "both sexes and a range of issue ages, durations, account values and strategy mixes",
        "Two strategies on a single-premium contract already in force. The fixed strategy earns interest each month. "
        "The indexed strategy earns its funded option budget at term-end. The workbook shows hedge purchases and "
        "settlements, mortality with improvement, surrenders, maturity, minimum cash value, expenses, account and "
        "cash values, and the net cash flow and its present value.",
        "The workbook does not reconstruct reserves, including scenario-based reserves. "
        "It does not cover other strategy methods, new premium, index scenarios, reinsurance or assets.",
        "Deaths precede surrenders, then the remaining contracts either stay or mature. The fixed account earns "
        "interest up to the cash flow timing on all policies and after that point only on survivors. "
        "Maturing contracts receive their term-end indexed credit but not the rest of that month's fixed interest.",
        f"The starter model as shipped: {rel(b.dates_path)} (dates), {rel(b.MODEL + '/projection.yaml')} (line {b.name_}), {rel(b.apath)} "
        f"and its parent assumption file, {rel(b.inforce_path)}, interest scenario {b.scen_no} of "
        f"{rel(b.scen_path)}, and the mortality tables under tables/.",
        "The opening indexed term uses the valuation-date curve as a proxy for its original curve. Its hedge "
        "is already held, with no new cost. A hedge settles the month after its term credits, even after maturity. "
        "Engine surrender payments include maturity, which the workbook also shows separately. In the maturity month, "
        "the engine reports the minimum cash value as its per-policy cash value, but the in-force cash value is zero.",
        reference_reserves=False)

    # Inforce
    def row(m):
        assert m["strategies"] == "INDEX|FIXED" and m["premium_mode"] == "single" and b.dur_of(m) > 0
        assert not m["strategy_current_rates"] and not m["strategy_term_returns_to_date"]
        ix, fx = map(float, m["strategy_values"].split("|"))
        assert abs(ix + fx - float(m["account_value"])) < 0.00001
        return [m["id"], m["plan_code"], m["sex"], int(m["issue_age"]), dt.date.fromisoformat(m["issue_date"]),
                float(m["policy_count"]), float(m["modal_premium"]), ix, fx, float(m["minimum_cash_value"]),
                int(m["term_months_elapsed"]), SAMPLES[m["id"]]]

    b.inforce_sheet(mps, ["Policy ID", "Plan code", "Sex", "Issue age", "Issue date", "Policy count",
                          "Single premium per policy", "Indexed account per policy", "Fixed account per policy",
                          "Minimum cash value per policy", "Indexed term elapsed, months", "Sample covers"],
                    row, {5: DATE, 6: COUNT, 7: MONEY, 8: MONEY, 9: MONEY, 10: MONEY, 11: INT},
                    "Account balances and elapsed months are the values at the valuation date.")
    b.scenario_sheet()
    b.iam_g2_sheet(True)

    # Assumptions
    wa = b.assumptions_sheet(f"Source: {rel(b.apath)}, its parent, {rel(b.dates_path)} (dates) and {rel(b.MODEL + '/projection.yaml')} (lines, scenarios).",
                             widths=(58, 15, 62))
    exp = cost.view(y)
    b.assumption_scalars(wa, [
        ("Cash flow timing, fraction of a month", "Timing", b.TAU, RATE, "0.5 is the middle of the month"),
        ("Discount rate, annual", "Disc", y["discount_rate"], RATE, "Discounts net cash flow and hedge amounts"),
        ("Maturity age", "MaturityAge", y["maturity_age"], INT, "Matures in the last month before the anniversary at this age"),
        ("Mortality improvement applied", "ImproveOn", 1, INT, "1 applies Scale G2. 0 uses the base rates"),
        ("Mortality improvement base year", "MortBaseYear", y["mortality"]["improvement"]["base_year"], INT, ""),
        ("Minimum cash value interest, annual", "MinRate", ct["minimum_cash_value"]["rate"], RATE, ""),
        ("Free withdrawal, share of account value", "FreeShare", ct["free_withdrawal"], RATE, "Not subject to surrender charge"),
        ("Fixed strategy interest floor", "FixedFloor", fixed.get("floor", 0), RATE, ""),
        ("Fixed strategy interest ceiling", "FixedCeiling", fixed.get("ceiling", 0.20), RATE, ""),
        ("Indexed term length, months", "TermLength", indexed["term_months"], INT, ""),
        ("Option budget interest tenor", "OptionTenor", budget["tenor"], "General", "Column on the Scenario sheet"),
        ("Option budget spread", "OptionSpread", budget.get("spread", 0), RATE, "Added to the scenario rate, then floored at zero"),
        ("Indexed credit floor", "IndexFloor", indexed.get("floor", 0), RATE, "Hedge pays credit above this floor"),
        ("Project hedge purchases and settlements", "HedgeOn", int(fia["hedge"]["cash_flows"]), INT, "1 turns them on"),
        ("Include settlement on the opening hedge", "OpeningHedgeOn", int(fia["hedge"]["term_in_progress_payoff"]), INT, "1 turns it on"),
        ("Maintenance expense per policy per year", "Maint", exp["maint_per_policy"], MONEY, ""),
        ("Maintenance expense, share of account value per year", "MaintAV", exp["maint_av"], RATE, ""),
        ("Expense inflation, annual", "Infl", exp["inflation"], RATE, ""),
    ])
    header(wa, 4, ["Policy year", "Annual lapse rate", "Surrender charge", "Declared fixed rate"], col=5)
    schedules = [
        ("LapseByYear", y["lapse"]["rates_by_policy_year"], True),
        ("ChargeByYear", ct["surrender_charge_by_policy_year"], False),
        ("FixedByYear", fixed["declared_rate_by_policy_year"], True),
    ]
    for j, (name, series, repeats) in enumerate(schedules, start=6):
        letter = L(j)
        b.name(name, f"Assumptions!${letter}$5:${letter}${4 + YEARS}")
        for py in range(1, YEARS + 1):
            v = series[min(py, len(series)) - 1] if py <= len(series) or (repeats and series) else 0
            put(wa, f"{letter}{4 + py}", v, f_in, RATE)
    for py in range(1, YEARS + 1):
        put(wa, f"E{4 + py}", py, f_norm, INT)
    put(wa, "E3", "Lapse and fixed rates repeat their last value. The surrender charge ends after its last year.")
    for letter, width in zip("DEFGH", (4, 14, 16, 16, 16)):
        wa.column_dimensions[letter].width = width
    wa.row_dimensions[4].height = 28
    wa.freeze_panes = "A5"

    # Policy
    b.policy_sheet(mps)
    lookup = b.lookup
    _, res0 = b.policy_fields([
        ("Plan code", "Plan", lookup("B"), "General", f_link, ""),
        ("Sex", "Sex", lookup("C"), "General", f_link, ""),
        ("Issue age", "IssueAge", lookup("D"), INT, f_link, ""),
        ("Issue date", "IssueDate", lookup("E"), DATE, f_link, ""),
        ("Policies in force at the valuation date", "PolicyCount", lookup("F"), COUNT, f_link, ""),
        ("Single premium per policy", "Premium", lookup("G"), MONEY, f_link, "Already paid before the valuation date"),
        ("Indexed account per policy at the valuation date", "IndexAV0", lookup("H"), MONEY, f_link, ""),
        ("Fixed account per policy at the valuation date", "FixedAV0", lookup("I"), MONEY, f_link, ""),
        ("Minimum cash value per policy at the valuation date", "MinAV0", lookup("J"), MONEY, f_link, "Supplied in the record"),
        ("Indexed term elapsed at the valuation date, months", "TermElapsed", lookup("K"), INT, f_link, "0 starts a new term"),
        ("Valuation date", "ValDate", b.VAL, DATE, f_in, ""),
        ("First projected month starts", "StartDate", "=ValDate+1", DATE, f_norm, ""),
        ("Policy months completed at the valuation date", "Dur0",
         "=(YEAR(StartDate)-YEAR(IssueDate))*12+MONTH(StartDate)-MONTH(IssueDate)", INT, f_norm,
         "Counts from the first day of the issue month"),
        ("Scenario column of the option budget rate", "OptionCol", "=MATCH(OptionTenor,ScenTenors,0)", INT, f_norm, ""),
        ("Scenario column of the 12-month growth rate", "GrowthCol", '=MATCH("1y",ScenTenors,0)', INT, f_norm, ""),
    ])

    # Projection
    pj = Projection(b)
    col = pj.col
    pj.calendar()
    col("pos", "Months elapsed in the indexed term", "=MOD(TermElapsed+{month}{r}-1,TermLength)", fmt=INT)
    col("spot", "Option budget scenario rate at term start", "=INDEX(ScenTable,{month}{r},OptionCol)",
        "=IF({pos}{r}=0,INDEX(ScenTable,{month}{r},OptionCol),{spot}{p})", RATE8)
    col("budget_rate", "Option budget rate before growth", "=MAX(0,{spot}{r}+OptionSpread)", fmt=RATE8)
    col("growth", "Scenario growth rate at term start", "=INDEX(ScenTable,{month}{r},GrowthCol)",
        "=IF({pos}{r}=0,INDEX(ScenTable,{month}{r},GrowthCol),{growth}{p})", RATE8)
    col("credit_term", "Indexed credit rate for the term",
        "=MAX(IndexFloor,{budget_rate}{r}*(1+{growth}{r})^(TermLength/12))", fmt=RATE8)
    col("fixed_rate", "Fixed strategy interest rate, annual",
        f"=MAX(FixedFloor,MIN(FixedCeiling,INDEX(FixedByYear,MIN({{py}}{{r}},{YEARS}))))", fmt=RATE8)
    col("q", "Death rate, annual", "=" + ATTAINED_Q, fmt=RATE8)
    col("w", "Lapse rate, annual", f"=MIN(1,MAX(0,INDEX(LapseByYear,MIN({{py}}{{r}},{YEARS}))))", fmt=RATE8)
    col("qm", "Death rate, monthly", "=1-(1-{q}{r})^(1/12)", fmt=RATE9)
    col("wm", "Lapse rate, monthly", "=IF({live}{r}>0,1-(1-{w}{r})^(1/12),0)", fmt=RATE9)
    col("live", "Policies in force at the start", "=PolicyCount", "={stay}{p}", COUNT)
    col("ix0", "Indexed account per policy at the start", "=IndexAV0", "={ixe}{p}")
    col("fx0", "Fixed account per policy at the start", "=FixedAV0", "={fxe}{p}")
    col("av0", "Account value in force at the start", "=({ix0}{r}+{fx0}{r})*{live}{r}")
    col("min0", "Minimum cash value per policy at the start", "=MinAV0", "=IF({live}{r}>0,{mine}{p},0)")
    col("sc", "Surrender charge", f"=INDEX(ChargeByYear,MIN({{py}}{{r}},{YEARS}))", fmt=RATE)
    col("cv0", "Cash value per policy at the start", "=MAX(0,{min0}{r},({ix0}{r}+{fx0}{r})*(1-(1-FreeShare)*{sc}{r}))")
    col("fxm", "Fixed account per policy at cash flow timing", "={fx0}{r}*(1+{fixed_rate}{r})^(Timing/12)")
    col("avm", "Account value per policy at cash flow timing", "={ix0}{r}+{fxm}{r}")
    col("minm", "Minimum cash value per policy at cash flow timing", "={min0}{r}*(1+MinRate)^(Timing/12)")
    col("scpp", "Surrender charge per policy", "={avm}{r}*(1-FreeShare)*{sc}{r}")
    col("sv", "Surrender payment per policy", "=MAX(0,{minm}{r},{avm}{r}-{scpp}{r})")
    col("dbpp", "Death payment per policy", "=MAX({avm}{r},{minm}{r})")
    col("deaths", "Deaths", "={live}{r}*{qm}{r}", fmt=COUNT)
    col("lapses", "Surrenders", "=({live}{r}-{deaths}{r})*{wm}{r}", fmt=COUNT)
    col("mats", "Maturities", "=IF({dur}{r}+1=(MaturityAge-IssueAge)*12,{live}{r}-{deaths}{r}-{lapses}{r},0)", fmt=COUNT)
    col("stay", "Policies in force at month-end", "={live}{r}-{deaths}{r}-{lapses}{r}-{mats}{r}", fmt=COUNT)
    col("ix_rate", "Indexed rate credited this month", "=IF({pos}{r}=TermLength-1,{credit_term}{r},0)", fmt=RATE8)
    col("ixpp", "Indexed credit per policy", "={ix0}{r}*{ix_rate}{r}")
    col("fxe", "Fixed account per surviving policy at month-end", "=IF({stay}{r}>0,{fxm}{r}*(1+{fixed_rate}{r})^((1-Timing)/12),0)")
    col("ixe", "Indexed account per surviving policy at month-end", "=IF({stay}{r}>0,{ix0}{r}+{ixpp}{r},0)")
    col("fx_total", "Fixed account in force at month-end", "={fxe}{r}*{stay}{r}")
    col("ix_total", "Indexed account in force at month-end", "={ixe}{r}*{stay}{r}")
    col("ave", "Account value in force at month-end", "={fx_total}{r}+{ix_total}{r}")
    col("mine", "Minimum cash value per policy at month-end", "={minm}{r}*(1+MinRate)^((1-Timing)/12)")
    col("sc_next", "Surrender charge next month", f"=INDEX(ChargeByYear,MIN(INT(({{dur}}{{r}}+1)/12)+1,{YEARS}))", fmt=RATE)
    col("cve", "Cash value per policy at month-end", "=MAX(0,{mine}{r},({ixe}{r}+{fxe}{r})*(1-(1-FreeShare)*{sc_next}{r}))")
    col("cv_total", "Cash value in force at month-end", "={cve}{r}*{stay}{r}")
    col("ix_credit", "Indexed credit for survivors and maturities", "={ixpp}{r}*({stay}{r}+{mats}{r})")
    col("fx_int", "Fixed interest credited", "=({fxm}{r}-{fx0}{r})*{live}{r}+({fxe}{r}-{fxm}{r})*{stay}{r}")
    col("interest", "Total interest credited", "={ix_credit}{r}+{fx_int}{r}")
    col("rel_db", "Account value released on death", "={avm}{r}*{deaths}{r}")
    col("rel_sv", "Account value released on surrender", "={avm}{r}*{lapses}{r}")
    col("rel_mat", "Account value released on maturity", "=({avm}{r}+{ixpp}{r})*{mats}{r}")
    col("db", "Death benefits", "={deaths}{r}*{dbpp}{r}")
    col("surr", "Full surrender payments", "={lapses}{r}*{sv}{r}")
    col("maturity", "Maturity payments", "={mats}{r}*({dbpp}{r}+{ixpp}{r})")
    col("combined", "Surrender payments including maturity", "={surr}{r}+{maturity}{r}")
    col("charges", "Surrender charges", "={lapses}{r}*{scpp}{r}")
    col("infl", "Expense inflation factor", "=(1+Infl)^(({month}{r}-1)/12)", fmt=RATE8)
    col("maint", "Maintenance expenses", "=({live}{r}*Maint*{infl}{r}+{av0}{r}*MaintAV)/12")
    col("buy_av", "Indexed balance for hedge purchase", "=IF({pos}{r}=0,{ix0}{r}*{live}{r},0)")
    col("option", "Option budget", "={buy_av}{r}*{budget_rate}{r}")
    within_horizon = "{month}{r}+TermLength<=" + str(N)
    col("cost", "Hedge cost", "=IF(AND(HedgeOn=1," + within_horizon + "),{option}{r},0)")
    buy = f"IF(AND(HedgeOn=1,{within_horizon}),{{buy_av}}{{r}},0)"
    col("notional", "Indexed balance covered by hedge",
        "=IF(AND(HedgeOn=1,OpeningHedgeOn=1,{pos}{r}>0),{ix0}{r}*{live}{r}," + buy + ")",
        "=IF({pos}{r}=0," + buy + ",{notional}{p})")
    col("payoff", "Hedge payoff", "=0", "=IF({pos}{r}=0,MAX(0,{ix_rate}{p}-IndexFloor)*{notional}{p},0)")
    col("ncf", "Net cash flow", "={payoff}{r}-{db}{r}-{combined}{r}-{maint}{r}-{cost}{r}")
    col("df", "Discount factor at cash flow timing", "=(1+Disc)^(-({month}{r}-1+Timing)/12)", fmt=RATE8)
    col("pv", "Present value of the net cash flow", "={ncf}{r}*{df}{r}")
    col("pv_ob", "Present value of the option budget", "={option}{r}*{df}{r}")
    col("pv_cost", "Present value of hedge cost", "={cost}{r}*{df}{r}")
    col("pv_payoff", "Present value of hedge payoff", "={payoff}{r}*{df}{r}")
    col("inactive", "Cash flows not present on this line", "=0")
    letter = pj.write()

    # Results, then Reference and Check. Only the Reference data uses the engine's figures.
    av_label = "Account value in force"
    cv_label = "Cash value in force"
    b.policy_results(res0, [
        (av_label, "=PolicyCount*(IndexAV0+FixedAV0)"),
        (cv_label, f"=PolicyCount*Projection!{letter['cv0']}{pj.R0}"),
        ("Present value of the net cash flow", f"=SUM({pj.rng('pv')})"),
        ("Present value of the option budget", f"=SUM({pj.rng('pv_ob')})"),
        ("Present value of hedge cost", f"=SUM({pj.rng('pv_cost')})"),
        ("Present value of hedge payoff", f"=SUM({pj.rng('pv_payoff')})"),
        (f"Policies in force after {N} months", f"=Projection!{letter['stay']}{pj.RN}"),
    ])
    compare = [
        (key, "Projection!{" + col_key + "}{r}", label, fmt)
        for key, col_key, label, fmt in [
            ("inforce_bom", "live", "Policies in force at the start", COUNT),
            ("inforce_eom", "stay", "Policies in force at month-end", COUNT),
            ("deaths", "deaths", "Deaths", COUNT),
            ("lapses", "lapses", "Surrenders", COUNT),
            ("maturity_count", "mats", "Maturities", COUNT),
            ("account_value_bom", "av0", "Account value in force at the start", MONEY),
            ("account_value_eom", "ave", "Account value in force at month-end", MONEY),
            ("av_INDEX", "ix_total", "Indexed account in force at month-end", MONEY),
            ("av_FIXED", "fx_total", "Fixed account in force at month-end", MONEY),
            ("cash_value_per_policy_at_timing", "sv", "Surrender payment per policy", MONEY),
            ("cash_value_per_policy_eom", "cve", "Cash value per policy at month-end", MONEY),
            ("cash_value_inforce_eom", "cv_total", "Cash value in force at month-end", MONEY),
            ("index_credit_INDEX", "ix_credit", "Indexed credit for survivors and maturities", MONEY),
            ("interest_FIXED", "fx_int", "Fixed interest credited", MONEY),
            ("interest_credited", "interest", "Total interest credited", MONEY),
            ("av_released_deaths", "rel_db", "Account value released on death", MONEY),
            ("av_released_surrenders", "rel_sv", "Account value released on surrender", MONEY),
            ("av_released_maturities", "rel_mat", "Account value released on maturity", MONEY),
            ("death_benefit_per_policy", "dbpp", "Death payment per policy", MONEY),
            ("death_benefits", "db", "Death benefits", MONEY),
            ("full_surrenders", "surr", "Full surrender payments", MONEY),
            ("surrenders", "combined", "Surrender payments including maturity", MONEY),
            ("maturities", "maturity", "Maturity payments", MONEY),
            ("surrender_charges", "charges", "Surrender charges", MONEY),
            ("maintenance_expenses", "maint", "Maintenance expenses", MONEY),
            ("expenses", "maint", "Total expenses", MONEY),
            ("option_budget", "option", "Option budget", MONEY),
            ("hedge_cost", "cost", "Hedge cost", MONEY),
            ("hedge_payoff", "payoff", "Hedge payoff", MONEY),
            ("net_cash_flow", "ncf", "Net cash flow", MONEY),
            ("pv_net_cash_flow", "pv", "Present value of the net cash flow", MONEY),
            ("pv_option_budget", "pv_ob", "Present value of the option budget", MONEY),
            ("pv_hedge_cost", "pv_cost", "Present value of hedge cost", MONEY),
            ("pv_hedge_payoff", "pv_payoff", "Present value of hedge payoff", MONEY),
            ("discount_factor_mid", "df", "Discount factor at cash flow timing", RATE8),
            ("credited_rate_INDEX", "ix_rate", "Indexed rate credited this month", RATE8),
            ("credited_rate_FIXED", "fixed_rate", "Fixed strategy interest rate, annual", RATE8),
            ("qx_annual", "q", "Death rate, annual", RATE8),
            ("wx_annual", "w", "Lapse rate, annual", RATE8),
            ("qx_monthly", "qm", "Death rate, monthly", RATE9),
            ("wx_monthly", "wm", "Lapse rate, monthly", RATE9),
        ]
    ]
    compare += [
        (key, "Projection!{inactive}{r}", label, fmt) for key, label, fmt in [
            ("annuitizations", "Annuitizations", COUNT),
            ("premiums", "Premiums", MONEY),
            ("annuitization_av", "Annuitization payments", MONEY),
            ("partial_withdrawals", "Partial withdrawals", MONEY),
            ("policy_fees", "Policy fees", MONEY),
            ("rider_fees", "Rider fees", MONEY),
            ("front_end_loads", "Premium loads", MONEY),
            ("premium_bonuses", "Premium bonuses", MONEY),
            ("premium_tax", "Premium tax", MONEY),
            ("acquisition_expenses", "Acquisition expenses", MONEY),
            ("premium_expenses", "Premium expenses", MONEY),
            ("commissions_upfront", "Commissions up front", MONEY),
            ("commissions_trail", "Renewal commissions", MONEY),
            ("commissions", "Total commissions", MONEY),
            ("mva", "Market value adjustments", MONEY),
        ]
    ]
    detail, summary = b.reference_values(mps)
    for id_, rows in detail.items():
        for t, rr in enumerate(rows):
            rr["inforce_eom"] = rows[t + 1]["inforce_bom"] if t + 1 < N else summary[id_]["end_inforce"]
            rr["interest_FIXED"] = rr["interest_credited"] - rr["index_credit_INDEX"]
            rr["full_surrenders"] = rr["surrenders"] - rr["maturities"] - rr["partial_withdrawals"]
            for flow in ("option_budget", "hedge_cost", "hedge_payoff"):
                rr["pv_" + flow] = rr[flow] * rr["discount_factor_mid"]
    opening = {id_: (s["policy_count"] * s["account_value_per_policy"], s["opening_cash_value_total"])
               for id_, s in summary.items()}
    b.reference_sheet(mps, compare, detail, [av_label, cv_label], opening)
    b.check_sheet(mps, compare, letter, pj.R0, [(av_label, "B"), (cv_label, "C")], compact_reference=True)
    return mps, len(pj.cols)
