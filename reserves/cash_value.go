// =============================================================================
// PRODUCT:            Every line with cash values (traditional life with
//
//	a nonforfeiture basis or cash_values block; FDA, FIA, UL, IUL,
//	ISWL). Other lines cannot use it (Basis.CheckLine).
//
// VALUATION BASIS:    Cash surrender value
// REGULATORY REGIME:  None. A calculation method, not a regulatory basis.
// CONFIG:             config/reserves/reserves.yaml, method: cash_value
// =============================================================================
//
// The reserve at the end of month t is the cash value of the policies in
// force then (CashFlows.CashValueInForce): for traditional life, the
// policies × the cash value per policy (with extended term's and a
// participating policy's values); for an account value contract (FDA, FIA, UL, IUL, ISWL),
// contracts in force × max(0, the account value at the month-end − the
// next policy month's surrender charge), at least the minimum cash value
// accumulated to the month-end (CashValueResult.PaidEnd), so it holds no
// flow of the following month. The opening reserve is the opening cash
// value (Summary.OpeningCashValue), before month 1's premium, for every
// contract. A policy whose basis gives it no cash value
// (such as short term under the nonforfeiture law) holds 0; a line with no
// cash values at all cannot use the method (Basis.CheckLine).
package reserves

import "github.com/actuarigo/actuarigo/projection"

// CashValue holds the cash surrender value as the reserve. notStatutory
// marks a UL or IUL line's (ForProduct), whose Name says it is not a
// statutory reserve.
type CashValue struct{ notStatutory bool }

func newCashValue(f *file) (projection.ReserveBasis, []error) {
	return CashValue{}, noKeys("cash_value", map[string]bool{"discount_rate": f.DiscountRate != nil, "anchor": f.Anchor != nil, "anchor_missing_groups": f.AnchorMissingGroups != nil, "valuation_basis": f.ValuationBasis != nil})
}

// Name describes the method.
func (c CashValue) Name() string {
	if c.notStatutory {
		return "cash value (not a statutory reserve)"
	}
	return "cash value"
}

// PolicyReserves copies the month-end cash value in force; the opening
// reserve is the opening cash value.
func (CashValue) PolicyReserves(s *projection.Summary, cf *projection.CashFlows) (float64, error) {
	s.ReserveIncludesAccumulations = true
	copy(cf.Reserves, cf.CashValueInForce)
	return s.OpeningCashValue, nil
}
