package runner

// Payout annuity output columns (projection/annuity.go), appended to the
// aggregate cash flows, the policy summary and the monthly detail of every
// line: zero or blank for products other than spia.

import (
	"strconv"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// annuityCashFlowCols are aggregate_cashflows.csv's payout annuity
// columns: the joint states, deaths per life, survivor and refund payments
// (in annuity_payments), and the deferral return of premium and cash
// refunds (in death_benefits).
func annuityCashFlowCols(res projection.RunResult, months int) func(int) []string {
	return perMonth(res, months, projection.AnnuityAggregateColumns, func(g *projection.Aggregate, t int) []string {
		return formatAll(g.Annuity.Values(t), 6)
	})
}

// annuityPolicyCols are policy_summary.csv's: the second life, the status
// at the valuation date, the first payment date, timing and refund, and the
// PV of the annuity's death benefits (deferral return of premium and cash
// refunds).
func annuityPolicyCols(cur **projection.Summary) func(int) []string {
	return policyCols(true, cur, []string{"joint", "annuitant_status", "first_payment_date", "payment_timing", "refund_type", "pv_annuity_death_benefits"},
		func(s *projection.Summary) []string {
			mp := s.ModelPoint
			a := &mp.Annuity
			if a.Form == "" {
				return []string{"", "", "", "", "", ff6(0)}
			}
			first := ""
			if d := mp.FirstPaymentDate(); !d.IsZero() {
				first = d.Format(yamlx.DateLayout)
			}
			return []string{yn(a.Joint), a.StatusLabel(), first, a.TimingLabel(), a.RefundLabel(), ff6(s.PV.DeathBenefits)}
		})
}

// annuityDetailCols are a policy's monthly detail's: every AnnuityFlows
// column.
func annuityDetailCols(c *projection.CashFlows) func(int) []string {
	return detail(c, projection.AnnuityFlowColumns, func(c *projection.CashFlows, t int) []string {
		return formatAll(c.Annuity.Values(t), 10)
	})
}

// ratedAgeDetailCols adds the rating audit only to a rated payout record.
// attained_age remains the true whole age in the core detail columns.
func ratedAgeDetailCols(s *projection.Summary, c *projection.CashFlows) func(int) []string {
	mp := &s.ModelPoint
	if mp.Annuity.RatedYears == 0 {
		return func(int) []string { return nil }
	}
	return func(row int) []string {
		if row == 0 {
			return []string{"true_attained_age", "mortality_age", "remaining_age_rating"}
		}
		pm := mp.DurationMonths + row - 1
		age, remaining := assumptions.RatedAgeAt(mp.IssueAge, mp.Annuity.RatedYears, pm, c.Annuity.RatedAgeGradeOff)
		return []string{ff10(float64(mp.IssueAge) + float64(pm)/12), strconv.Itoa(age), ff10(remaining)}
	}
}
