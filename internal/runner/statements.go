package runner

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"time"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// buildStatements builds statements for every group; the initial surplus
// goes to the total group only, and tau is the run's cash_flow_timing. line
// is the line whose groups res holds, or "" for the company results, whose
// groups are the lines and the total: each line's group then earns its own
// rate (nier_by_line), and the total, when a line does, the sum of the
// lines' investment income (financials.BuildSummed). Only the company's
// total projects an asset portfolio: a line's total earns as the line's row
// in the company file (financials.Config.LineFolder).
func buildStatements(res projection.RunResult, periodStarts []time.Time, cfg *financials.Config, initialSurplus, tau float64, line string) ([]*financials.Statement, error) {
	if line != "" {
		cfg = cfg.ForLine(line).ForLineFolder()
	}
	keys := res.GroupKeys()
	summed := line == "" && cfg.OwnRate(keys)
	out := make([]*financials.Statement, len(keys))
	var lines []*financials.Statement
	total := -1
	for i, k := range keys {
		surplus, c := 0.0, cfg
		if k == projection.TotalGroup {
			surplus = initialSurplus
			if summed {
				total = i
				continue
			}
		}
		if line == "" {
			c = cfg.ForLine(k)
		}
		s, err := financials.Build(k, res.Groups[k], periodStarts, c, surplus, tau)
		if err != nil {
			return nil, err
		}
		out[i] = s
		if summed {
			lines = append(lines, s)
		}
	}
	if total >= 0 {
		s, err := financials.BuildSummed(projection.TotalGroup, res.Groups[projection.TotalGroup], periodStarts, cfg, initialSurplus, tau, lines)
		if err != nil {
			return nil, err
		}
		out[total] = s
	}
	return out, nil
}

// consoleRow is a line of the console income statement: an income line
// (added) or a benefit or expense (taken off), each printed as it is in its
// section.
type consoleRow struct {
	name    string
	expense bool
	get     func(financials.Year) float64
}

// consoleRows are the console income statement's lines for s, in the
// layout of a statutory summary of operations: income, then benefits and
// expenses (the increase in reserves among them, positive when reserves
// rise). Every component of pre-tax income has its line, so the income
// lines less the benefits and expenses are the pre-tax income; a line a
// group cannot have is left out.
func consoleRows(s *financials.Statement) []consoleRow {
	in := func(name string, get func(financials.Year) float64) consoleRow {
		return consoleRow{name, false, get}
	}
	out := func(name string, get func(financials.Year) float64) consoleRow {
		return consoleRow{name, true, get}
	}
	rows := []consoleRow{in("Premiums", func(y financials.Year) float64 { return y.Premiums })}
	if s.Reinsured {
		rows = append(rows, in("Ceded and YRT premiums", func(y financials.Year) float64 { return -y.CededPremiums - y.YRTPremiums }))
	}
	rows = append(rows, in("Investment income", func(y financials.Year) float64 { return y.InvestmentIncome }))
	if s.Reinsured {
		rows = append(rows, in("Allowances", func(y financials.Year) float64 { return y.Allowances }),
			in("Modco adjustment", func(y financials.Year) float64 { return y.ModcoAdjustment }))
	}
	if s.Recaptures {
		rows = append(rows, in("Recapture payments", func(y financials.Year) float64 { return y.RecapturePayments }))
	}
	if s.Inception {
		rows = append(rows, in("Ceding commissions", func(y financials.Year) float64 { return y.CedingCommissions }))
	}
	if s.Chargebacks {
		rows = append(rows, in("Commission chargebacks", func(y financials.Year) float64 { return y.CommissionChargebacks }))
	}
	if s.Hedged {
		rows = append(rows, in("Hedge payoffs", func(y financials.Year) float64 { return y.HedgePayoffs }),
			out("Hedge options bought", func(y financials.Year) float64 { return y.HedgeCosts }))
	}
	if s.Loans {
		if s.LoanTreatment == financials.LoansAsset {
			rows = append(rows, in("Policy loan interest", func(y financials.Year) float64 { return y.PolicyLoanInterest }))
		} else {
			rows = append(rows, in("Policy loan cash flows", func(y financials.Year) float64 { return y.PolicyLoanCashFlows }))
		}
	}
	if s.Portfolio != nil && len(s.Portfolio.Trades) > 0 {
		rows = append(rows, in("Realised gains", func(y financials.Year) float64 { return y.RealisedGains }))
	}
	rows = append(rows, out("Death benefits", func(y financials.Year) float64 { return y.DeathBenefits }),
		out("Surrenders", func(y financials.Year) float64 { return y.Surrenders }),
		out("Annuity payments", func(y financials.Year) float64 { return y.AnnuityPayments }),
		out("Annuitization benefits", func(y financials.Year) float64 { return y.AnnuitizationBenefits }))
	if s.Riders {
		rows = append(rows, out("Rider claims", func(y financials.Year) float64 { return y.RiderClaims }))
	}
	if s.Par {
		rows = append(rows, out("Policyholder dividends", func(y financials.Year) float64 { return y.PolicyholderDividends }))
	}
	if s.Reinsured {
		rows = append(rows, out("Ceded benefits", func(y financials.Year) float64 {
			return -y.CededDeathBenefits - y.CededSurrenders - y.CededAnnuityPayments - y.CededAnnuitizationBenefits - y.CededRiderClaims
		}))
	}
	rows = append(rows, out("Expenses", func(y financials.Year) float64 { return y.Expenses }),
		out("Commissions", func(y financials.Year) float64 { return y.Commissions }))
	if s.Inception {
		rows = append(rows, out("Initial premiums", func(y financials.Year) float64 { return y.InitialPremiums }))
	}
	if s.Loans {
		if s.LoanTreatment == financials.LoansAsset {
			rows = append(rows, out("Loans to extended term", func(y financials.Year) float64 { return y.PolicyLoansToPaidUp }))
		}
		rows = append(rows, out("Loan write-offs", func(y financials.Year) float64 { return y.LoanWriteOffs }))
	}
	return append(rows, out("Increase in reserves", func(y financials.Year) float64 { return y.IncreaseInReserves }))
}

// consoleTaxRows are the lines after the pre-tax income with a tax rate:
// the income tax and the net income.
func consoleTaxRows(s *financials.Statement) []consoleRow {
	if !s.Taxed {
		return nil
	}
	return []consoleRow{{"Income tax", true, func(y financials.Year) float64 { return y.IncomeTax }},
		{"Net income", false, func(y financials.Year) float64 { return y.NetIncome }}}
}

// statementOther is what the rows leave unexplained in year y: pre-tax
// income less (the income lines less the benefits and expenses). Zero, but
// for rounding, while every component has its row.
func statementOther(rows []consoleRow, y financials.Year) float64 {
	net := 0.0
	for _, r := range rows {
		if r.expense {
			net -= r.get(y)
		} else {
			net += r.get(y)
		}
	}
	return y.PreTaxIncome - net
}

// printStatements shows the first calendar years of the total statements.
func printStatements(w io.Writer, s *financials.Statement, set projection.Settings) {
	years := s.Annual()
	if len(years) > 6 {
		years = years[:6]
	}
	fmt.Fprintf(w, "\nIncome statement and balance sheet, %s (all plans)\n", projection.GroupLabel(s.Group))
	fmt.Fprintf(w, "%-24s", "")
	for _, y := range years {
		fmt.Fprintf(w, " %12s", fmt.Sprintf("%d (%dm)", y.Year, y.Months))
	}
	fmt.Fprintln(w)
	row := func(name string, get func(financials.Year) float64) {
		fmt.Fprintf(w, "%-24s", name)
		for _, y := range years {
			fmt.Fprintf(w, " %12.2f", get(y)+0) // +0 turns -0 into 0
		}
		fmt.Fprintln(w)
	}
	rows := consoleRows(s)
	total := func(expense bool) func(financials.Year) float64 {
		return func(y financials.Year) float64 {
			sum := 0.0
			for _, r := range rows {
				if r.expense == expense {
					sum += r.get(y)
				}
			}
			return sum
		}
	}
	// A difference the rows leave (none while every component has its row)
	// is shown, so that the statement always adds up.
	other := false
	for _, y := range years {
		other = other || math.Abs(statementOther(rows, y)) > 0.005
	}
	for _, r := range rows {
		if !r.expense {
			row(r.name, r.get)
		}
	}
	if other {
		row("Other income", func(y financials.Year) float64 { return statementOther(rows, y) })
	}
	row("Total income", func(y financials.Year) float64 {
		if other {
			return total(false)(y) + statementOther(rows, y)
		}
		return total(false)(y)
	})
	for _, r := range rows {
		if r.expense {
			row(r.name, r.get)
		}
	}
	row("Total benefits, expenses", total(true))
	row("Pre-tax income", func(y financials.Year) float64 { return y.PreTaxIncome })
	for _, r := range consoleTaxRows(s) {
		row(r.name, r.get)
	}
	fmt.Fprintf(w, "%-24s %12s\n", "Balance sheet at", set.ValuationDate.Format(yamlx.DateLayout)+" and year-ends")
	opening := s.OpeningYear()
	for _, r := range consoleBalanceRows(s) {
		fmt.Fprintf(w, "%-24s %12.2f |", r.name, r.get(opening))
		for _, y := range years {
			fmt.Fprintf(w, " %12.2f", r.get(y))
		}
		fmt.Fprintln(w)
	}
}

// consoleBalanceRows are the console balance sheet's lines for s.
func consoleBalanceRows(s *financials.Statement) []consoleRow {
	rows := []consoleRow{{"Assets", false, func(y financials.Year) float64 { return y.Assets }},
		{"Reserves", false, func(y financials.Year) float64 { return y.Reserves }}}
	if s.Par {
		rows = append(rows, consoleRow{"Dividend accumulations", false, func(y financials.Year) float64 { return y.DividendAccumulations }})
	}
	return append(rows, consoleRow{"Capital and surplus", false, func(y financials.Year) float64 { return y.Surplus }})
}

// writeStatements writes the income statements and balance sheets, monthly
// and annual, of every group: each row through statementCols, on a period
// as a Year (a month is a one-month Year).
func writeStatements(dir string, sts []*financials.Statement, set projection.Settings) error {
	date := func(t time.Time) string { return t.Format(yamlx.DateLayout) }
	c := newStatementCols(sts)
	type file struct {
		name string
		head []string
		rows func(s *financials.Statement, w *csv.Writer)
	}
	files := []file{
		{"income_statement_monthly.csv", append([]string{"group", "month", "period_start"}, c.incomeHead()...), func(s *financials.Statement, w *csv.Writer) {
			for t := 0; t < s.Len(); t++ {
				w.Write(c.incomeRow([]string{projection.GroupLabel(s.Group), strconv.Itoa(t + 1), date(s.PeriodStart[t])}, s.Month(t)))
			}
		}},
		{"income_statement_annual.csv", append([]string{"group", "year", "months"}, c.incomeHead()...), func(s *financials.Statement, w *csv.Writer) {
			for _, y := range s.Annual() {
				w.Write(c.incomeRow([]string{projection.GroupLabel(s.Group), strconv.Itoa(y.Year), strconv.Itoa(y.Months)}, y))
			}
		}},
		{"balance_sheet_monthly.csv", append([]string{"group", "month", "as_of"}, c.balanceHead()...), func(s *financials.Statement, w *csv.Writer) {
			w.Write(c.balanceRow([]string{projection.GroupLabel(s.Group), "0", date(set.ValuationDate)}, s.Portfolio != nil, s.OpeningYear()))
			for t := 0; t < s.Len(); t++ {
				m := s.Month(t)
				w.Write(c.balanceRow([]string{projection.GroupLabel(s.Group), strconv.Itoa(t + 1), date(m.AsOf)}, s.Portfolio != nil, m))
			}
		}},
		{"balance_sheet_annual.csv", append([]string{"group", "as_of"}, c.balanceHead()...), func(s *financials.Statement, w *csv.Writer) {
			w.Write(c.balanceRow([]string{projection.GroupLabel(s.Group), date(set.ValuationDate)}, s.Portfolio != nil, s.OpeningYear()))
			for _, y := range s.Annual() {
				w.Write(c.balanceRow([]string{projection.GroupLabel(s.Group), date(y.AsOf)}, s.Portfolio != nil, y))
			}
		}},
	}
	for _, fl := range files {
		err := writeCSV(filepath.Join(dir, fl.name), fl.head, func(w *csv.Writer) error {
			for _, s := range sts {
				fl.rows(s, w)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// statementCols are the statement CSVs' columns: the optional ones are in
// every group's rows when some group of the run has them.
type statementCols struct {
	// par: policyholder dividends, terminal dividends (a memo) and the
	// dividend accumulation liability. portfolio (an asset portfolio):
	// realised gains, and the balance sheet's asset lines (the company
	// total's; blank for the other groups). riders: the living rider claims
	// and the part ceded (in net_benefits and pretax_income). loans: their
	// income lines and balances, after the rest (financials/statements.go);
	// reserves is then before the loan offset, and net_reserves the
	// reserves carried. chargebacks: their income line (in pretax_income).
	// recaptures and inception, the treaty settlements
	// (projection/reinsurance.go), last: the recapture payments received,
	// then the initial premiums paid and the ceding commissions received
	// (in pretax_income). hedge (an indexed contract's hedge,
	// projection/hedge.go): the payoffs received and the options bought,
	// after the chargebacks (in pretax_income).
	// tax (a tax rate), after everything else: taxable income, the income
	// tax and net income, and the tax reserve (a memo) on the balance sheet.
	par, portfolio, riders, loans, chargebacks, recaptures, inception, tax, hedge bool
}

func newStatementCols(sts []*financials.Statement) statementCols {
	var c statementCols
	for _, s := range sts {
		c.par = c.par || s.Par
		c.portfolio = c.portfolio || s.Portfolio != nil
		c.riders = c.riders || s.Riders
		c.loans = c.loans || s.Loans
		c.chargebacks = c.chargebacks || s.Chargebacks
		c.hedge = c.hedge || s.Hedged
		c.recaptures, c.inception = c.recaptures || s.Recaptures, c.inception || s.Inception
		c.tax = c.tax || s.Taxed
	}
	return c
}

// incomeHead is the income statements' columns after the group and period.
func (c statementCols) incomeHead() []string {
	h := []string{"premiums", "investment_income", "death_benefits", "surrenders", "expenses", "commissions", "increase_in_reserves", "pretax_income", "annuity_payments",
		"annuitization_benefits", "ceded_premiums", "yrt_premiums", "net_premiums", "ceded_death_benefits", "ceded_surrenders", "ceded_annuity_payments",
		"ceded_annuitization_benefits", "net_benefits", "allowances", "modco_adjustment"}
	if c.par {
		h = append(h, "policyholder_dividends", "terminal_dividends")
	}
	if c.portfolio {
		h = append(h, "realised_gains")
	}
	if c.riders {
		h = append(h, "rider_claims", "ceded_rider_claims")
	}
	if c.loans {
		h = append(h, "policy_loan_interest", "policy_loan_cash_flows", "policy_loans_to_paid_up", "loan_write_offs")
	}
	if c.chargebacks {
		h = append(h, "commission_chargebacks")
	}
	if c.hedge {
		h = append(h, "hedge_payoffs", "hedge_costs")
	}
	if c.recaptures {
		h = append(h, "recapture_payments")
	}
	if c.inception {
		h = append(h, "initial_premiums", "ceding_commissions")
	}
	if c.tax {
		h = append(h, "taxable_income", "income_tax", "net_income")
	}
	return h
}

// incomeRow appends period y's income statement to row.
func (c statementCols) incomeRow(row []string, y financials.Year) []string {
	ff := ff6
	row = append(row, ff(y.Premiums), ff(y.InvestmentIncome),
		ff(y.DeathBenefits), ff(y.Surrenders), ff(y.Expenses), ff(y.Commissions), ff(y.IncreaseInReserves), ff(y.PreTaxIncome),
		ff(y.AnnuityPayments), ff(y.AnnuitizationBenefits), ff(y.CededPremiums), ff(y.YRTPremiums), ff(y.NetPremiums), ff(y.CededDeathBenefits),
		ff(y.CededSurrenders), ff(y.CededAnnuityPayments), ff(y.CededAnnuitizationBenefits), ff(y.NetBenefits), ff(y.Allowances), ff(y.ModcoAdjustment))
	if c.par {
		row = append(row, ff(y.PolicyholderDividends), ff(y.TerminalDividends))
	}
	if c.portfolio {
		row = append(row, ff(y.RealisedGains))
	}
	if c.riders {
		row = append(row, ff(y.RiderClaims), ff(y.CededRiderClaims))
	}
	if c.loans {
		row = append(row, ff(y.PolicyLoanInterest), ff(y.PolicyLoanCashFlows), ff(y.PolicyLoansToPaidUp), ff(y.LoanWriteOffs))
	}
	if c.chargebacks {
		row = append(row, ff(y.CommissionChargebacks))
	}
	if c.hedge {
		row = append(row, ff(y.HedgePayoffs), ff(y.HedgeCosts))
	}
	if c.recaptures {
		row = append(row, ff(y.RecapturePayments))
	}
	if c.inception {
		row = append(row, ff(y.InitialPremiums), ff(y.CedingCommissions))
	}
	if c.tax {
		row = append(row, ff(y.TaxableIncome), ff(y.IncomeTax), ff(y.NetIncome))
	}
	return row
}

// balanceHead is the balance sheets' columns after the group and date.
func (c statementCols) balanceHead() []string {
	h := []string{"assets", "reserves", "total_liabilities", "capital_and_surplus", "gross_reserves", "ceded_reserve_credit", "net_reserves"}
	if c.par {
		h = append(h, "dividend_accumulations")
	}
	if c.portfolio {
		h = append(h, "bonds_book", "accrued_interest", "cash", "borrowings", "market_value")
	}
	if c.loans {
		h = append(h, "policy_loans", "loan_offset")
	}
	if c.tax {
		h = append(h, "tax_reserves")
	}
	return h
}

// balanceRow appends the balance sheet at the end of period y to row (at
// the valuation date for Statement.OpeningYear); assets is whether the
// group has the asset lines.
func (c statementCols) balanceRow(row []string, assets bool, y financials.Year) []string {
	ff := ff6
	row = append(row, ff(y.Assets), ff(y.Reserves+y.LoanOffset),
		ff(y.Liabilities), ff(y.Surplus), ff(y.GrossReserves), ff(y.ReserveCredit), ff(y.Reserves))
	if c.par {
		row = append(row, ff(y.DividendAccumulations))
	}
	if c.portfolio {
		if assets {
			row = append(row, ff(y.BondsBook), ff(y.AccruedInterest), ff(y.Cash), ff(y.Borrowings), ff(y.MarketValue))
		} else {
			row = append(row, "", "", "", "", "")
		}
	}
	if c.loans {
		row = append(row, ff(y.PolicyLoans), ff(y.LoanOffset))
	}
	if c.tax {
		row = append(row, ff(y.TaxReserves))
	}
	return row
}
