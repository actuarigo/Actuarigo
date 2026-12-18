// =============================================================================
// PRODUCT:            Account value contracts (FDA, FIA, UL, ISWL, IUL) only (Basis.CheckLine).
// VALUATION BASIS:    Account value
// REGULATORY REGIME:  None. A calculation method, not a regulatory basis.
// CONFIG:             the product's reserve_method: account_value (the model's file)
// =============================================================================
//
// The reserve at the end of month t is the projected account value of the
// contracts in force then (CashFlows.AccountValue); the opening reserve is
// the account value at the valuation date from the in-force file. A line of
// any other product cannot use it (Basis.CheckLine).
package reserves

import "github.com/actuarigo/actuarigo/projection"

// AccountValue holds the account value as the reserve. notStatutory marks
// a UL or IUL line's (ForProduct), whose Name says it is not a statutory
// reserve.
type AccountValue struct{ notStatutory bool }

func newAccountValue(f *settings) (projection.ReserveBasis, []error) {
	return AccountValue{}, noKeys("account_value", map[string]bool{keyAnchor: f.Anchor != nil, keyAnchorMissingGroups: f.AnchorMissingGroups != nil})
}

// Name describes the method.
func (a AccountValue) Name() string {
	if a.notStatutory {
		return "account value (not a statutory reserve)"
	}
	return "account value"
}

// PolicyReserves copies the month-end account value.
func (AccountValue) PolicyReserves(s *projection.Summary, cf *projection.CashFlows) (float64, error) {
	s.ReserveIncludesAccumulations = false
	copy(cf.Reserves, cf.AccountValue)
	return s.ModelPoint.PolicyCount * s.ModelPoint.AccountValue.Value, nil
}
