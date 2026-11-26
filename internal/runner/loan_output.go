package runner

// Policy loan output: the columns a line with policy loans adds to the
// output files, after every other column, through one function
// (loanColumns). A file gets them only when it holds a line with loans, so
// other lines' files are unchanged:
//
//	aggregate_cashflows.csv  new_loans, loan_interest_accrued, loan_balance_eom, loan_netting,
//	                         loan_write_off, overloan_lapses, loan_paid_up_conversion
//	aggregate_summary.csv    opening_loan_balance (pv_new_loans, pv_loan_netting and
//	                         pv_loan_write_off are in every file's PV columns)
//	<id>_cashflows.csv       loan_balance_bom, new_loans, loan_interest_accrued, loan_netting,
//	                         loan_write_off, overloan_lapses, collateral_value_eom,
//	                         collateral_interest, loan_balance_eom, loan_paid_up_conversion
//
// new_loans are paid and loan_netting recovered (the balance settled by the
// policies leaving, which are paid their benefits net of it) at the
// surrender timing; both are in net_cash_flow. loan_netting is at most the
// benefit each policy leaving is paid; loan_write_off is the balance beyond
// it, closed with no cash (a memo, not in net_cash_flow). The interest is
// capitalised, and loan_paid_up_conversion is the balance an extended term
// election closes against its cover, so neither is cash. The
// balance rolls forward as balance_bom + new_loans + interest − netting −
// write_off − paid_up_conversion. overloan_lapses are inside lapses (and their gross
// cash value inside surrenders). The PVs are at the surrender timing, to
// the projection start (projection/loans.go).

import (
	"github.com/actuarigo/actuarigo/projection"
)

// loanColumns are the loan columns of a file; nil when it holds no line
// with loans.
func loanColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.LoanAggregate { return a.Loans },
			[]string{"new_loans", "loan_interest_accrued", "loan_balance_eom", "loan_netting", "loan_write_off", "overloan_lapses", "loan_paid_up_conversion"},
			func(l *projection.LoanAggregate, t int) []string {
				return []string{ff6(l.NewLoans[t]), ff6(l.InterestAccrued[t]), ff6(l.BalanceEOM[t]), ff6(l.Netting[t]), ff6(l.WriteOff[t]), ff6(l.OverloanLapses[t]), ff6(l.PaidUpConversion[t])}
			})
	case outSummary:
		return aggSummary(o.res, func(a *projection.Aggregate) *projection.LoanAggregate { return a.Loans }, []string{"opening_loan_balance"},
			func(l *projection.LoanAggregate) []string { return []string{ff6(l.OpeningBalance)} })
	case outDetail:
		return detail(o.flows.Loans, []string{"loan_balance_bom", "new_loans", "loan_interest_accrued", "loan_netting", "loan_write_off", "overloan_lapses",
			"collateral_value_eom", "collateral_interest", "loan_balance_eom", "loan_paid_up_conversion"},
			func(l *projection.LoanFlows, t int) []string {
				return []string{ff10(l.BalanceBOM[t]), ff10(l.NewLoans[t]), ff10(l.InterestAccrued[t]), ff10(l.Netting[t]), ff10(l.WriteOff[t]), ff10(l.OverloanLapses[t]),
					ff10(l.CollateralValue[t]), ff10(l.CollateralInterest[t]), ff10(l.BalanceEOM[t]), ff10(l.PaidUpConversion[t])}
			})
	}
	return nil
}
