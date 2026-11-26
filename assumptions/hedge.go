package assumptions

// The hedge of an indexed product's index strategies (OB2): the
// `hedge:` block of fixed_indexed_annuity and of indexed_universal_life,
// read by one function for both (hedgeFile.build).
//
//	hedge:
//	  cash_flows: true               # blank: false, the hedge is not projected
//	  term_in_progress_payoff: true  # blank: false, the options held at the valuation date pay nothing
//
// With cash_flows each index strategy buys its term's options at the term's
// start (the hedge cost, its option budget on its account value then) and
// receives their payoff at the term's end (the credited rate less the floor
// on the same value): projection/hedge.go. term_in_progress_payoff adds the
// payoff of the term in progress at the projection start, whose options were
// bought before it; it is read only with cash_flows.

// Hedge is an indexed product's hedge; the zero value is none.
type Hedge struct {
	// CashFlows projects each index strategy's hedge cost and payoff into
	// the contract's cash flows.
	CashFlows bool
	// TermInProgressPayoff includes the payoff of the options held at the
	// valuation date (the term in progress at the projection start).
	TermInProgressPayoff bool
}

// hedgeFile is the hedge block as the file gives it: yes/no values, true
// or false, as text too (the page writes "true"; yesNo, dividends.go).
type hedgeFile struct {
	CashFlows            *yesNo `yaml:"cash_flows"`
	TermInProgressPayoff *yesNo `yaml:"term_in_progress_payoff"`
}

// build is the block's hedge, its errors in b (the product's block).
func (f *hedgeFile) build(b *block) Hedge {
	if f == nil {
		return Hedge{}
	}
	h := Hedge{CashFlows: f.CashFlows != nil && bool(*f.CashFlows), TermInProgressPayoff: f.TermInProgressPayoff != nil && bool(*f.TermInProgressPayoff)}
	if h.TermInProgressPayoff && !h.CashFlows {
		b.errorf("hedge.term_in_progress_payoff is not read: the hedge's cash flows are off (give hedge.cash_flows: true, or leave term_in_progress_payoff out)")
		h.TermInProgressPayoff = false
	}
	return h
}
