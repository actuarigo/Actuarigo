package runner

// Account value roll-forward output: the columns an account value line
// (FDA, FIA, UL, IUL, ISWL) adds to the output files, after the columns
// every line has and before every product's own (an FIA's first), through
// one function (avColumns). A file gets them only when it
// holds such a line, so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  account_value_bom, av_premiums, front_end_loads, premium_bonuses,
//	                         av_deficit_repaid, interest_credited, coi_charges, policy_fees,
//	                         per_1000_charges, me_fees, rider_fees, asset_fees, living_benefit_fees,
//	                         arrears_fees, av_partial_withdrawals, av_released_deaths,
//	                         av_released_surrenders, av_released_maturities, av_released_lapses,
//	                         av_transfers, surrender_charges, mva
//	<id>_cashflows.csv       av_premiums, av_deficit_repaid, me_fees, rider_fees, asset_fees, living_benefit_fees,
//	                         arrears_fees, av_released_deaths, av_released_surrenders,
//	                         av_released_maturities, av_released_lapses, av_transfers, mva,
//	                         cash_value_per_policy_at_timing, and (but for UL, IUL and ISWL,
//	                         whose columns have them) coi_charges, policy_fees, per_1000_charges
//
// All are for all policies but cash_value_per_policy_at_timing: the cash
// value per policy at τ, what a surrender in the month is paid
// (CashFlows.CashValue), beside cash_value_per_policy_eom, the value at the
// month-end. av_premiums are the premiums the accounts
// receive (premiums also hold rider premiums, and the aggregate's other
// products'). With account_value_bom, av_premiums, front_end_loads,
// premium_bonuses, interest_credited (index credits and any bonus included),
// partial_withdrawals (the aggregate's av_partial_withdrawals) and
// annuitization_av they roll the account value forward:
//
//	account_value_eom = account_value_bom + av_premiums − front_end_loads + premium_bonuses
//	    − av_deficit_repaid + interest_credited − coi_charges − policy_fees − per_1000_charges
//	    − me_fees − rider_fees − asset_fees − living_benefit_fees − arrears_fees
//	    − partial_withdrawals − av_released_deaths − av_released_surrenders
//	    − av_released_maturities − annuitization_av − av_released_lapses + av_transfers
//	    (+ an ISWL's increased_face_cv_change, iswl_output.go)
//	    (+ an FDA's or FIA's mcv_top_up, mcv_output.go)
//
// The fees are as deducted, after any cut when the account value runs out:
// the M&E and rider fees (shares of the account value), the accounts' own
// asset fees, the GLWB's fee (living_benefit_fees) and a grace period's fee
// arrears (the COI arrears are in coi_charges). av_released_* is the account
// value the policies dying, surrendering, maturing and lapsing (at a zero
// account value or in default) release; av_transfers what leaves the
// accounts otherwise (an ISWL's conversion, negative; policy loan collateral
// stays inside the account value). On surrender, av_released_surrenders = the
// cash value paid on full surrender + surrender_charges − mva: mva is the
// market value adjustment in the cash value paid (FDA, FIA, ISWL; 0 without
// one), surrender_charges what the company keeps before it.

import (
	"github.com/actuarigo/actuarigo/projection"
)

// avAggregateHeader and avDetailHeader are the files' column names.
var (
	avAggregateHeader = []string{"account_value_bom", "av_premiums", "front_end_loads", "premium_bonuses", "av_deficit_repaid", "interest_credited",
		"coi_charges", "policy_fees", "per_1000_charges", "me_fees", "rider_fees", "asset_fees", "living_benefit_fees", "arrears_fees",
		"av_partial_withdrawals", "av_released_deaths", "av_released_surrenders", "av_released_maturities", "av_released_lapses", "av_transfers",
		"surrender_charges", "mva"}
	avDetailHeader = []string{"av_premiums", "av_deficit_repaid", "me_fees", "rider_fees", "asset_fees", "living_benefit_fees", "arrears_fees",
		"av_released_deaths", "av_released_surrenders", "av_released_maturities", "av_released_lapses", "av_transfers", "mva",
		"cash_value_per_policy_at_timing"}
	avDetailCharges = []string{"coi_charges", "policy_fees", "per_1000_charges"}
)

// avColumns are the account value roll-forward columns of a file (the
// aggregate cash flows or the detail); nil when it holds no account value
// line.
func avColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.AVAggregate { return a.AV }, avAggregateHeader,
			func(g *projection.AVAggregate, t int) []string {
				return []string{ff6(g.AccountValueBOM[t]), ff6(g.AVPremiums[t]), ff6(g.FrontEndLoads[t]), ff6(g.PremiumBonuses[t]), ff6(g.AVDeficitRepaid[t]),
					ff6(g.InterestCredited[t]), ff6(g.COICharges[t]), ff6(g.PolicyFees[t]), ff6(g.Per1000Charges[t]), ff6(g.MEFees[t]), ff6(g.RiderFees[t]),
					ff6(g.AssetFees[t]), ff6(g.LivingBenefitFees[t]), ff6(g.ArrearsFees[t]), ff6(g.AVPartialWithdrawals[t]), ff6(g.DeathAV[t]),
					ff6(g.SurrenderAV[t]), ff6(g.MaturityAV[t]), ff6(g.LapseAV[t]), ff6(g.AVTransfers[t]), ff6(g.SurrenderCharges[t]), ff6(g.MVA[t])}
			})
	case outDetail:
		c := o.flows
		if !c.AccountValueContract() {
			return nil
		}
		charges := !c.UniversalLifeContract() // UL, IUL and ISWL write these with their own columns
		names := avDetailHeader
		if charges {
			names = append(append([]string(nil), avDetailHeader...), avDetailCharges...)
		}
		return detail(c, names, func(c *projection.CashFlows, t int) []string {
			row := []string{ff10(c.AVPremiums[t]), ff10(c.AVDeficitRepaid[t]), ff10(c.MEFees[t]), ff10(c.RiderFees[t]), ff10(c.AssetFees[t]), ff10(c.LivingBenefitFees[t]),
				ff10(c.ArrearsFees[t]), ff10(c.DeathAV[t]), ff10(c.SurrenderAV[t]), ff10(c.MaturityAV[t]), ff10(c.LapseAV[t]), ff10(c.AVTransfers[t]), ff10(c.MVA[t]),
				ff10(c.CashValue[t])}
			if charges {
				row = append(row, ff10(c.COICharges[t]), ff10(c.PolicyFees[t]), ff10(c.Per1000Charges[t]))
			}
			return row
		})
	}
	return nil
}
