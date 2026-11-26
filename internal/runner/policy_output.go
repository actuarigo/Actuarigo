package runner

import (
	"slices"
	"strconv"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// blankZero writes 0 (no limit) as a blank.
func blankZero(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// newPolicySummaryWriter writes policy_summary.csv; fia adds the fixed
// indexed annuity columns (fia_output.go), sg the secondary guarantee
// columns (ulsg_output.go), prem the premium_pattern column (level,
// scaled or scheduled: projection.ModelPoint.PremiumPatternName), and bonus
// names the participating columns for reversionary bonuses (par_output.go),
// nb adds the new business columns (newbusiness_output.go), and cb the
// commission chargeback columns (chargeback_output.go).
func newPolicySummaryWriter(path string, fia, sg, prem, bonus, nb, cb, mi bool, attrs []string) (func(projection.Summary) error, closer, error) {
	f, err := createOutput(path)
	if err != nil {
		return nil, closer{}, err
	}
	var cur *projection.Summary
	o := &outCtx{policy: policyLine{fia: fia, sg: sg, prem: prem, nb: nb, cb: cb, mi: mi}, cur: &cur}
	// After the columns below: the payout annuity's (annuity_output.go) and the participating
	// columns (par_output.go), the features' (featureOutputs), then the in-force attributes.
	w := newFIACSV(f, joinCols(annuityPolicyCols(&cur), parPolicyCols(bonus, &cur), featureCols(outPolicy, o), attributePolicyCols(attrs, &cur)))
	w.Write([]string{"id", "plan_code", "sex", "issue_age", "issue_date", "effective_issue_date", "face", "face_growth", "policy_count",
		"premium_mode", "pay_years", "modal_premium", "rop", "rop_years", "rop_interest", "graded", "graded_pcts",
		"duration_months_at_start", "pv_premiums", "pv_death_benefits", "pv_expenses", "pv_total_outgo",
		"pv_outgo_less_premiums", "end_inforce", "reserve_method", "opening_reserve",
		"pv_surrenders", "opening_cash_value_total", "adjusted_premium", "coverage_years", "coverage_to_age", "pv_commissions",
		"uw_class", "smoker", "cohort", "mortality_table", "mortality_scalar", "mortality_additive",
		"lapse_scalar", "lapse_additive", "paid_up_lapse_scalar", "paid_up_lapse_additive", "plt_to_age", "plt_jump_ratio", "plt_shock_lapse",
		"annuity_form", "annuity_payment", "annuity_frequency", "certain_years", "temporary_years", "pv_annuity_payments", "pv_annuitizations",
		"account_value_per_policy", "minimum_cash_value", "grouped_records",
		"treaties", "ceded_share_coins", "ceded_share_yrt", "pv_ceded_outgo_less_premiums", "pv_reinsurance_premiums", "pv_net_after_reinsurance",
		"pv_new_loans", "pv_loan_netting", "pv_loan_write_off"})
	ff := ff6
	write := func(s projection.Summary) error {
		cur = &s
		mp := s.ModelPoint
		return w.Write([]string{mp.ID, mp.PlanCode, mp.Sex.String(), strconv.Itoa(mp.IssueAge), mp.IssueDate.Format(yamlx.DateLayout), mp.EffectiveIssueDate().Format(yamlx.DateLayout),
			ff(mp.Face), g(mp.FaceGrowth), ff(mp.PolicyCount),
			string(mp.PremiumMode), strconv.Itoa(mp.PayYears), ff(mp.ModalPremium),
			yn(mp.Traditional.ROP), strconv.Itoa(mp.Traditional.ROPYears), g(mp.Traditional.ROPInterest), yn(mp.Traditional.Graded), pcts(mp.Traditional.GradedPcts),
			strconv.Itoa(mp.DurationMonths), ff(s.PV.Premiums), ff(s.PV.DeathBenefits), ff(s.PV.Expenses), ff(s.PV.Total()),
			ff(s.PV.OutgoLessPremiums()), ff(s.EndInForce), s.ReserveMethod, ff(s.OpeningReserve),
			ff(s.PV.Surrenders), ff(s.OpeningCashValue), ff(s.AdjustedPremium),
			blankZero(mp.Traditional.CoverageYears), blankZero(mp.Traditional.CoverageToAge), ff(s.PV.Commissions),
			string(mp.UWClass), string(mp.Smoker), mp.Cohort, s.MortalityTable, g(s.MortalityScalar), g(s.MortalityAdditive),
			g(s.LapseScalar), g(s.LapseAdditive), g(s.PaidUpLapseScalar), g(s.PaidUpLapseAdditive),
			blankZero(mp.Traditional.PLTToAge), ff(s.PLTJumpRatio), ff(s.PLTShockLapse),
			string(mp.Annuity.Form), ff(mp.Annuity.Payment), string(mp.Annuity.Frequency), blankZero(mp.Annuity.CertainYears), blankZero(mp.Annuity.TemporaryYears),
			ff(s.PV.AnnuityPayments), ff(s.PV.Annuitizations), ff(mp.AccountValue.Value), optNum(mp.AccountValue.MinimumCashValue), strconv.Itoa(max(mp.Records, 1)),
			s.Treaties, ff(s.CededShareCoins), ff(s.CededShareYRT), ff(s.PV.Ceded.OutgoLessPremiums()), ff(s.PV.ReinsurancePremiums()),
			ff(s.PV.NetOutgoLessPremiums()), ff(s.PV.NewLoans), ff(s.PV.LoanNetting), ff(s.PV.LoanWriteOff)})
	}
	return write, closer{func() error { return flushClose(w.Writer, f) }, f.Abort}, nil
}

// closer finishes an output file (close) or drops it (abort; nothing once
// closed).
type closer struct {
	close func() error
	abort func()
}

func writeCashFlows(path string, r projection.Result) error {
	s := r.Summary
	f, err := createOutput(path)
	if err != nil {
		return err
	}
	// After the columns below: the in-force exits (inforce_output.go), the account value
	// roll-forward (av_output.go), then the features' (featureOutputs).
	o := &outCtx{flows: &r.Flows}
	w := newFIACSV(f, joinCols(inforceColumns(outDetail, o), avColumns(outDetail, o), featureCols(outDetail, o)))
	c := r.Flows
	header := []string{"month", "period_start", "policy_year", "attained_age", "qx_table", "mortality_scalar", "improvement_factor", "mortality_additive", "qx_annual", "qx_monthly",
		"wx_base", "lapse_scalar", "lapse_additive", "wx_annual", "wx_monthly",
		"inforce_bom", "deaths", "lapses", "face", "grade_factor", "rop_amount", "death_benefit_per_policy", "death_benefit_per_policy_bom",
		"premium_due", "premiums", "death_benefits", "expenses", "net_cash_flow",
		"discount_factor_bom", "discount_factor_mid", "pv_net_cash_flow",
		"reserve_eom", "cash_value_inforce_eom",
		"cash_value_per_policy_eom", "surrenders",
		"discount_factor_eom", "expiries", "maintenance_expenses", "premium_expenses", "acquisition_expenses",
		"commissions_upfront", "commissions_trail", "commissions", "art_rate_per_1000", "mortality_deterioration", "jump_ratio", "shock_lapses",
		"annuity_payment_due", "annuity_payments", "certain_inforce_bom", "premium_tax",
		"credited_rate", "account_value_bom", "interest_credited", "partial_withdrawals", "surrender_charges", "account_value_eom", "annuitizations", "annuitization_av",
		"front_end_loads", "premium_bonuses"}
	// A universal life contract adds its own columns (premium loads are
	// front_end_loads, and its surrender charges surrender_charges).
	ul := c.UniversalLifeContract()
	if ul {
		header = append(header, "coi_charges", "policy_fees", "per_1000_charges", "net_amount_at_risk", "corridor_binding")
	}
	// The payout annuity's columns (annuity_output.go), then a participating policy's (par_output.go).
	annPar := joinCols(annuityDetailCols(&c), ratedAgeDetailCols(&s, &c), parDetailCols(&c))
	header = append(header, annPar(0)...)
	// Every treaty on the line adds its ceded columns, prefixed with its name;
	// with riders, ceded_rider_claims after ceded_annuitizations.
	cededCols := cededDetailColumns
	if c.Riders != nil {
		i := slices.Index(cededCols, "ceded_annuitizations") + 1
		cededCols = slices.Insert(slices.Clone(cededCols), i, "ceded_rider_claims")
	}
	for _, cd := range c.Ceded {
		for _, col := range cededCols {
			header = append(header, cd.Name+"_"+col)
		}
		if cd.SettlesRecapture {
			header = append(header, cd.Name+"_recapture_payment")
		}
		if cd.Inception {
			header = append(header, cd.Name+"_initial_premium", cd.Name+"_ceding_commission")
		}
	}
	w.Write(header)
	ff := ff10
	for t := 0; t < c.Len(); t++ {
		row := []string{
			strconv.Itoa(t + 1), c.PeriodStart[t].Format(yamlx.DateLayout), strconv.Itoa(c.PolicyYear[t]), strconv.Itoa(c.AttainedAge[t]),
			ff(c.QxTable[t]), ff(s.MortalityScalar), ff(c.ImproveFactor[t]), ff(s.MortalityAdditive), ff(c.QxAnnual[t]), ff(c.QxMonthly[t]),
			ff(c.WxBase[t]), ff(s.LapseScalar), ff(s.LapseAdditive), ff(c.WxAnnual[t]), ff(c.WxMonthly[t]), ff(c.InForce[t]), ff(c.Deaths[t]), ff(c.Lapses[t]),
			ff(c.Face[t]), ff(c.GradeFactor[t]), ff(c.ROPAmount[t]), ff(c.DeathBenefit[t]), ff(c.DeathBenefitBOM[t]),
			yn(c.PremiumDue[t]), ff(c.Premiums[t]), ff(c.DeathBenefits[t]), ff(c.Expenses[t]), ff(c.Net(t)),
			ff(c.DiscountBOM[t]), ff(c.Discount[t]), ff(c.PVNet(t)),
			ff(c.Reserves[t]), ff(c.CashValueInForce[t]),
			ff(c.CashValueEOM[t]), ff(c.Surrenders[t]),
			ff(c.DiscountEOM[t]), ff(c.Expiries[t]), ff(c.MaintenanceExpenses[t]), ff(c.PremiumExpenses[t]), ff(c.AcquisitionExpenses[t]),
			ff(c.CommissionsUpfront[t]), ff(c.CommissionsTrail[t]), ff(c.Commissions[t]),
			ff(c.ARTRate[t]), ff(c.Deterioration[t]), ff(c.JumpRatio[t]), ff(c.ShockLapses[t]),
			yn(c.AnnuityDue[t]), ff(c.AnnuityPayments[t]), ff(c.CertainInForce[t]), ff(c.PremiumTax[t]),
			ff(c.CreditedRate[t]), ff(c.AccountValueBOM[t]), ff(c.InterestCredited[t]), ff(c.PartialWithdrawals[t]),
			ff(c.SurrenderCharges[t]), ff(c.AccountValue[t]), ff(c.Annuitizations[t]), ff(c.AnnuitizationAV[t]),
			ff(c.FrontEndLoads[t]), ff(c.PremiumBonuses[t]),
		}
		if ul {
			row = append(row, ff(c.COICharges[t]), ff(c.PolicyFees[t]), ff(c.Per1000Charges[t]), ff(c.NetAmountAtRisk[t]),
				ff(c.CorridorBinding[t]))
		}
		row = append(row, annPar(t+1)...)
		for k := range c.Ceded {
			cd := &c.Ceded[k]
			row = append(row, ff(cd.Share[t]), ff(cd.Premiums[t]), ff(cd.Allowances[t]), ff(cd.DeathBenefits[t]), ff(cd.Surrenders[t]),
				ff(cd.PartialWithdrawals[t]), ff(cd.Maturities[t]), ff(cd.AnnuityPayments[t]), ff(cd.Annuitizations[t]))
			if c.Riders != nil {
				row = append(row, ff(cd.RiderClaims[t]))
			}
			row = append(row, ff(cd.NAR[t]), ff(cd.YRTPremiums[t]), ff(cd.ReserveBOM[t]), ff(cd.ReserveEOM[t]), ff(cd.ModcoAdjustment[t]))
			if cd.SettlesRecapture {
				row = append(row, ff(cd.RecapturePayment[t]))
			}
			if cd.Inception {
				row = append(row, ff(cd.InitialPremium[t]), ff(cd.CedingCommission[t]))
			}
		}
		w.Write(row)
	}
	return flushClose(w.Writer, f)
}

// cededDetailColumns are a treaty's columns in a policy's monthly detail,
// after the treaty's name (with ceded_rider_claims after
// ceded_annuitizations for a policy with riders); a treaty with settlements adds recapture_payment
// (SettlesRecapture), then initial_premium and ceding_commission
// (Inception).
var cededDetailColumns = []string{"share", "ceded_premiums", "allowances", "ceded_death_benefits", "ceded_surrenders",
	"ceded_partial_withdrawals", "ceded_maturities", "ceded_annuity_payments", "ceded_annuitizations", "ceded_nar_bom", "yrt_premiums",
	"ceded_reserve_bom", "ceded_reserve_eom", "modco_adjustment"}
