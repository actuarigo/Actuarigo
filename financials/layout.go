// =============================================================================
// PRODUCT:            Every product (all lines in the run)
// VALUATION BASIS:    Presentation of the simplified statutory statements
//
//	(statements.go) as an insurer publishes them: the
//	statement of operations and the statement of
//	financial position with the changes in capital and
//	surplus, one row per line item
//
// REGULATORY REGIME:  United States statutory (NAIC), simplified
// STATUS:             Presentation only: the amounts are statements.go's.
// =============================================================================
//
// The rows are declared once, here; the statements workbook
// (internal/runner/statements_xlsx.go) reads them. Signs are as shown:
// within Revenues positive is income, within Benefits and expenses positive
// is cost, and contra lines are negative in their own section (ceded
// premiums, reinsurance recoveries, the reserve credit and the loan
// offset), so every subtotal is a plain sum of the rows it names.
//
// The order follows the NAIC life blank's summary of operations: with
// participating business, policyholder dividends sit below the net gain
// from operations before dividends, not among the benefits as in the CSVs
// and the console statement. Pre-tax income is the same. With a tax rate
// (tax.rate) the income taxes incurred and net income follow it, and the
// changes in capital and surplus take the tax off.
package financials

import "math"

// RowKind is how a statement row is presented.
type RowKind int

const (
	Heading  RowKind = iota // a section heading, flush left, no amounts
	Item                    // a line item
	Subtotal                // the sum of rows above it; a single rule above
	Total                   // a final total; a single rule above, a double rule below
	Memo                    // a memo line, outside the totals
	Spacer                  // an empty row
)

// Row is one row of a formal statement.
type Row struct {
	Key   string // stable id, e.g. "net_premiums"; used by tests and the cell dump
	Label string
	// LabelFor, when set, is the label for a statement in place of Label.
	LabelFor func(s *Statement) string
	Kind     RowKind
	Indent   int // 0 or 1
	// Value is an Item or Memo row's amount for a year, signed as shown
	// (contra lines negative). On the balance sheet it reads the year-end,
	// and the opening column reads Statement.OpeningYear.
	Value func(y Year) float64
	// Sum are the keys a Subtotal or Total adds, each +1, or −1 when
	// written "-key". A key that a shown subtotal in the same list already
	// adds (its parts) is left out: net premiums stand in place of their
	// parts when shown.
	Sum     []string
	Present func(s *Statement) bool // nil = always
	KeepNil bool                    // shown even when nil in every period
	// NoOpening leaves the row's opening (valuation date) column blank on
	// the balance sheet: the changes in capital and surplus are for years.
	NoOpening bool
}

// NilAmount is the size under which an amount is nil (shown as a dash, and
// a row nil in every period is left out unless KeepNil).
const NilAmount = 0.005

func reinsured(s *Statement) bool   { return s.Reinsured }
func par(s *Statement) bool         { return s.Par }
func portfolio(s *Statement) bool   { return s.Portfolio != nil }
func noPortfolio(s *Statement) bool { return s.Portfolio == nil }
func loans(s *Statement) bool       { return s.Loans }
func taxed(s *Statement) bool       { return s.Taxed }
func loansAsset(s *Statement) bool  { return s.Loans && s.LoanTreatment == LoansAsset }
func loansOffset(s *Statement) bool {
	return s.Loans && s.LoanTreatment != LoansAsset
}

// IncomeStatementRows are the statement of operations' rows, in order.
func IncomeStatementRows() []Row {
	item := func(key, label string, v func(Year) float64, present func(*Statement) bool) Row {
		return Row{Key: key, Label: label, Kind: Item, Indent: 1, Value: v, Present: present}
	}
	return []Row{
		{Key: "h_rev", Label: "Revenues", Kind: Heading},
		{Key: "gross_premiums", Label: "Premiums and annuity considerations, gross", Kind: Item, Indent: 1, KeepNil: true,
			Value: func(y Year) float64 { return y.Premiums },
			LabelFor: func(s *Statement) string {
				if s.Reinsured {
					return "Premiums and annuity considerations, gross"
				}
				return "Premiums and annuity considerations"
			}},
		item("ceded_premiums", "Reinsurance premiums ceded, coinsurance and modco", func(y Year) float64 { return -y.CededPremiums }, reinsured),
		item("yrt_premiums", "Reinsurance premiums ceded, YRT", func(y Year) float64 { return -y.YRTPremiums }, reinsured),
		{Key: "net_premiums", Label: "Net premiums", Kind: Subtotal, Indent: 1, Sum: []string{"gross_premiums", "ceded_premiums", "yrt_premiums"}, Present: reinsured},
		{Key: "nii", Label: "Net investment income", Kind: Item, Indent: 1, KeepNil: true,
			Value: func(y Year) float64 { return y.InvestmentIncome }},
		item("realised_gains", "Realised capital gains (losses)", func(y Year) float64 { return y.RealisedGains },
			func(s *Statement) bool { return s.Portfolio != nil && len(s.Portfolio.Trades) > 0 }),
		item("hedge_payoffs", "Hedge payoffs on index options", func(y Year) float64 { return y.HedgePayoffs }, func(s *Statement) bool { return s.Hedged }),
		item("hedge_costs", "Index options bought for the hedge", func(y Year) float64 { return -y.HedgeCosts }, func(s *Statement) bool { return s.Hedged }),
		item("allowances", "Commissions and expense allowances on reinsurance ceded", func(y Year) float64 { return y.Allowances }, reinsured),
		item("modco", "Modified coinsurance adjustment", func(y Year) float64 { return y.ModcoAdjustment }, reinsured),
		item("ceding_comm", "Ceding commissions received", func(y Year) float64 { return y.CedingCommissions },
			func(s *Statement) bool { return s.Inception }),
		item("recapture", "Recapture payments received", func(y Year) float64 { return y.RecapturePayments },
			func(s *Statement) bool { return s.Recaptures }),
		item("chargebacks", "Commission chargebacks", func(y Year) float64 { return y.CommissionChargebacks },
			func(s *Statement) bool { return s.Chargebacks }),
		item("loan_interest", "Policy loan interest", func(y Year) float64 { return y.PolicyLoanInterest }, loansAsset),
		{Key: "total_rev", Label: "Total revenues", Kind: Subtotal, Sum: []string{"net_premiums", "gross_premiums", "ceded_premiums", "yrt_premiums",
			"nii", "realised_gains", "hedge_payoffs", "hedge_costs", "allowances", "modco", "ceding_comm", "recapture", "chargebacks", "loan_interest"}},
		{Key: "h_ben", Label: "Benefits and expenses", Kind: Heading},
		item("death", "Death benefits", func(y Year) float64 { return y.DeathBenefits }, nil),
		item("surr", "Surrender and maturity benefits", func(y Year) float64 { return y.Surrenders }, nil),
		item("annuity", "Annuity benefits", func(y Year) float64 { return y.AnnuityPayments }, nil),
		item("annuitization", "Annuitization benefits", func(y Year) float64 { return y.AnnuitizationBenefits }, nil),
		item("rider", "Rider claims", func(y Year) float64 { return y.RiderClaims }, func(s *Statement) bool { return s.Riders }),
		item("recoveries", "Reinsurance recoveries", func(y Year) float64 {
			return -(y.CededDeathBenefits + y.CededSurrenders + y.CededAnnuityPayments + y.CededAnnuitizationBenefits + y.CededRiderClaims)
		}, reinsured),
		{Key: "net_benefits", Label: "Net policyholder benefits", Kind: Subtotal, Indent: 1,
			Sum: []string{"death", "surr", "annuity", "annuitization", "rider", "recoveries"}, Present: reinsured},
		{Key: "incr_res", Label: "Increase in policy reserves", Kind: Item, Indent: 1, KeepNil: true,
			Value: func(y Year) float64 { return y.IncreaseInReserves }},
		item("comm", "Commissions", func(y Year) float64 { return y.Commissions }, nil),
		item("exp", "General expenses and premium taxes", func(y Year) float64 { return y.Expenses }, nil),
		item("initial_prem", "Initial reinsurance premiums paid", func(y Year) float64 { return y.InitialPremiums },
			func(s *Statement) bool { return s.Inception }),
		item("loan_cf", "Policy loans advanced, net of benefit offsets", func(y Year) float64 { return -y.PolicyLoanCashFlows }, loansOffset),
		item("loans_rpu", "Policy loans closed to extended term", func(y Year) float64 { return y.PolicyLoansToPaidUp }, loansAsset),
		item("write_offs", "Policy loan write-offs", func(y Year) float64 { return y.LoanWriteOffs }, loans),
		{Key: "total_ben", Label: "Total benefits and expenses", Kind: Subtotal, Sum: []string{"net_benefits", "death", "surr", "annuity", "annuitization",
			"rider", "recoveries", "incr_res", "comm", "exp", "initial_prem", "loan_cf", "loans_rpu", "write_offs"}},
		{Key: "gain_pre_div", Label: "Net gain from operations before dividends to policyholders", Kind: Subtotal,
			Sum: []string{"total_rev", "-total_ben"}, Present: par},
		{Key: "dividends", Label: "Dividends to policyholders", Kind: Item, Indent: 1,
			Value: func(y Year) float64 { return y.PolicyholderDividends }, Present: par},
		{Key: "pretax", Label: "Net gain (loss) from operations before income taxes", Kind: Total,
			Sum: []string{"gain_pre_div", "-dividends", "total_rev", "-total_ben"}},
		{Key: "income_tax", Label: "Income taxes incurred", Kind: Item, Indent: 1, KeepNil: true,
			Value: func(y Year) float64 { return y.IncomeTax }, Present: taxed},
		{Key: "net_income", Label: "Net income", Kind: Total, Sum: []string{"pretax", "-income_tax"}, Present: taxed},
		{Key: "memo_taxable", Label: "Memo: taxable income", Kind: Memo, Value: func(y Year) float64 { return y.TaxableIncome }, Present: taxed},
		{Key: "memo_terminal", Label: "Memo: terminal dividends, included in benefits above", Kind: Memo,
			Value: func(y Year) float64 { return y.TerminalDividends }, Present: par},
	}
}

// BalanceSheetRows are the statement of financial position's rows, with
// the changes in capital and surplus, in order.
func BalanceSheetRows() []Row {
	item := func(key, label string, v func(Year) float64, present func(*Statement) bool) Row {
		return Row{Key: key, Label: label, Kind: Item, Indent: 1, Value: v, Present: present}
	}
	return []Row{
		{Key: "h_assets", Label: "Assets", Kind: Heading},
		item("bonds", "Bonds, at amortised cost", func(y Year) float64 { return y.BondsBook }, portfolio),
		item("accrued", "Investment income due and accrued", func(y Year) float64 { return y.AccruedInterest }, portfolio),
		item("cash", "Cash and short-term investments", func(y Year) float64 { return y.Cash }, portfolio),
		{Key: "invested", Label: "Cash and invested assets", Kind: Item, Indent: 1, KeepNil: true,
			Value: func(y Year) float64 { return y.Assets - y.PolicyLoans }, Present: noPortfolio},
		item("policy_loans", "Policy loans", func(y Year) float64 { return y.PolicyLoans }, loansAsset),
		{Key: "total_assets", Label: "Total assets", Kind: Total, Sum: []string{"bonds", "accrued", "cash", "invested", "policy_loans"}},
		{Key: "h_liab", Label: "Liabilities", Kind: Heading},
		// The gross reserve is the reserves carried with the reserve credit
		// and the loan offset added back: GrossReserves but under
		// policy_loans: asset on a reserve that values the loan flows, where
		// the reserves carried add back the loan balance GrossReserves
		// leaves out (statements.go, Policy loans).
		{Key: "gross_res", Label: "Aggregate reserves for life and annuity contracts, gross", Kind: Item, Indent: 1, KeepNil: true,
			Value: func(y Year) float64 { return y.Reserves + y.ReserveCredit + y.LoanOffset }},
		item("res_credit", "Less reserve credit for reinsurance ceded", func(y Year) float64 { return -y.ReserveCredit }, reinsured),
		item("loan_offset", "Less policy loans offset against reserves", func(y Year) float64 { return -y.LoanOffset }, loansOffset),
		{Key: "net_res", Label: "Policy reserves, net", Kind: Subtotal, Indent: 1, Sum: []string{"gross_res", "res_credit", "loan_offset"},
			Present: func(s *Statement) bool { return s.Reinsured || loansOffset(s) }},
		item("div_acc", "Dividend accumulations", func(y Year) float64 { return y.DividendAccumulations }, par),
		item("borrowed", "Borrowed money", func(y Year) float64 { return y.Borrowings }, portfolio),
		{Key: "total_liab", Label: "Total liabilities", Kind: Subtotal, Sum: []string{"net_res", "gross_res", "res_credit", "loan_offset", "div_acc", "borrowed"}},
		{Key: "h_cs", Label: "Capital and surplus", Kind: Heading},
		{Key: "surplus", Label: "Surplus (deficit)", Kind: Item, Indent: 1, KeepNil: true, Value: func(y Year) float64 { return y.Surplus }},
		{Key: "total_cs", Label: "Total capital and surplus", Kind: Subtotal, Sum: []string{"surplus"}},
		{Key: "total_lcs", Label: "Total liabilities, capital and surplus", Kind: Total, Sum: []string{"total_liab", "total_cs"}},
		{Key: "spacer", Kind: Spacer},
		{Key: "h_roll", Label: "Changes in capital and surplus", Kind: Heading},
		{Key: "cs_begin", Label: "Capital and surplus, beginning of year", Kind: Item, Indent: 1, KeepNil: true, NoOpening: true,
			Value: func(y Year) float64 { return y.OpeningSurplus }},
		{Key: "cs_gain", Label: "Net gain (loss) from operations before income taxes", Kind: Item, Indent: 1, KeepNil: true, NoOpening: true,
			Value: func(y Year) float64 { return y.PreTaxIncome }},
		{Key: "cs_tax", Label: "Income taxes incurred", Kind: Item, Indent: 1, KeepNil: true, NoOpening: true,
			Value: func(y Year) float64 { return -y.IncomeTax }, Present: taxed},
		{Key: "cs_end", Label: "Capital and surplus, end of year", Kind: Total, NoOpening: true, Sum: []string{"cs_begin", "cs_gain", "cs_tax"}},
		{Key: "memo_tax_res", Label: "Memo: tax reserves", Kind: Memo, Value: func(y Year) float64 { return y.TaxReserves }, Present: taxed},
		{Key: "memo_mv", Label: "Memo: bonds at market value", Kind: Memo, Value: func(y Year) float64 { return y.MarketValue }, Present: portfolio},
	}
}

// Column is one period of a statement: a calendar year, or on the balance
// sheet the valuation date (Opening).
type Column struct {
	Year    Year
	Opening bool
}

// Line is a row as shown: its amounts by column (NaN where blank), and
// for a Subtotal or Total the shown rows it adds, each with its sign.
type Line struct {
	Row
	Amounts []float64
	Terms   []Term
}

// Term is a row a total adds, by its index in the shown lines.
type Term struct {
	Line int
	Sign float64
}

// Present evaluates rows for statement s over cols: the rows whose
// condition holds and that are not nil in every column (unless KeepNil),
// with their amounts and, for subtotals and totals, the shown rows they
// add. A subtotal whose rows all drop drops too; a heading followed by
// nothing it heads is kept (the sections always have a KeepNil row).
func Present(rows []Row, s *Statement, cols []Column) []Line {
	var lines []Line
	index := map[string]int{} // key → index in lines
	sums := map[string][]string{}
	for _, r := range rows {
		sums[r.Key] = r.Sum
	}
	for _, r := range rows {
		if r.Present != nil && !r.Present(s) {
			continue
		}
		l := Line{Row: r, Amounts: make([]float64, len(cols))}
		if r.LabelFor != nil {
			l.Label = r.LabelFor(s)
		}
		switch r.Kind {
		case Heading, Spacer:
			lines = append(lines, l)
			index[r.Key] = len(lines) - 1
			continue
		case Item, Memo:
			shown := r.KeepNil
			for c, col := range cols {
				if col.Opening && r.NoOpening {
					l.Amounts[c] = math.NaN()
					continue
				}
				l.Amounts[c] = r.Value(col.Year)
				shown = shown || math.Abs(l.Amounts[c]) >= NilAmount
			}
			if !shown {
				continue
			}
		case Subtotal, Total:
			l.Terms = terms(r.Sum, index, sums)
			if len(l.Terms) == 0 && r.Kind == Subtotal {
				continue
			}
			for c, col := range cols {
				if col.Opening && r.NoOpening {
					l.Amounts[c] = math.NaN()
					continue
				}
				for _, t := range l.Terms {
					l.Amounts[c] += t.Sign * lines[t.Line].Amounts[c]
				}
			}
		}
		lines = append(lines, l)
		index[r.Key] = len(lines) - 1
	}
	return lines
}

// terms resolves a Sum list to the shown lines it adds: the keys that are
// shown, less those a shown key of the list already adds (its parts, at
// any depth).
func terms(sum []string, index map[string]int, sums map[string][]string) []Term {
	key := func(k string) (string, float64) {
		if len(k) > 0 && k[0] == '-' {
			return k[1:], -1
		}
		return k, 1
	}
	covered := map[string]bool{}
	var cover func(k string)
	cover = func(k string) {
		for _, p := range sums[k] {
			p, _ = key(p)
			covered[p] = true
			cover(p)
		}
	}
	for _, k := range sum {
		k, _ = key(k)
		if _, ok := index[k]; ok {
			cover(k)
		}
	}
	var out []Term
	for _, k := range sum {
		k, sign := key(k)
		if i, ok := index[k]; ok && !covered[k] {
			out = append(out, Term{Line: i, Sign: sign})
		}
	}
	return out
}
