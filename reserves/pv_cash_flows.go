// =============================================================================
// PRODUCT:            Every product (traditional life, SPIA, FDA)
// VALUATION BASIS:    PV of future net cash flows at the line's discount rate
// REGULATORY REGIME:  None. A calculation method, not a regulatory basis.
// CONFIG:             config/reserves/reserves.yaml, method: pv_cash_flows
// =============================================================================
//
// The reserve at the end of month t is the PV at that date of the policy's
// projected net outgo in months t+1 onwards: death benefits, surrenders
// (including partial withdrawals), annuity payments, expenses and
// commissions, less premiums. The opening reserve is the same PV at the
// valuation date. Every flow is the projection's own (experience
// assumptions, in force from the projection) at its own point in the month,
// the run's cash_flow_timing τ (CashFlows.ValueNetOutgo: v^τ from the start
// of the month), discounted at the line's discount_rate (its liability
// assumptions, a flat annual effective rate): the reserve file takes no
// rate of its own, so the opening reserve is the basis' own
// pv_outgo_less_premiums. The runner binds each line's rate (Basis.ForLine).
//
// Notes:
//   - The reserve is not floored: when future premiums exceed future outgo
//     it is negative.
//   - Flows after the projection horizon are not counted, so a horizon
//     shorter than the business understates the reserve.
//   - anchor: ledger scales the line's aggregate reserve path, per group,
//     so the opening reserve equals the line's ledger (the runner does it,
//     internal/runner/anchor.go); the per-policy reserves this method
//     writes are not scaled. anchor_missing_groups: unscaled leaves a group
//     the ledger lacks unscaled, instead of an error.
//   - Policy loans (projection/loans.go): the future new loans (outgo) and
//     the balance netted from the benefits (income) are among the flows, so
//     the reserve is already net of the loan (ValuesLoans); the statements
//     do not take the loan off it again.
package reserves

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// PVCashFlows is the PV of future net cash flows at Rate, the line's
// discount_rate.
type PVCashFlows struct {
	Rate float64 // annual effective discount rate
	// unbound is a basis as loaded, before a line's rate is bound to it
	// (Basis.ForLine): it reserves nothing.
	unbound bool
}

// ValuesLoans reports that the reserve values the policy loan flows.
func (PVCashFlows) ValuesLoans() bool { return true }

func newPVCashFlows(f *file) (projection.ReserveBasis, []error) {
	var errs []error
	if f.DiscountRate != nil {
		errs = append(errs, errors.New("discount_rate is no longer a reserve setting: pv_cash_flows uses each line's discount_rate (the product's assumptions). Remove it from this file"))
	}
	if f.Anchor != nil {
		if _, err := yamlx.Choice("anchor", *f.Anchor, "ledger"); err != nil {
			errs = append(errs, yamlx.Hint(err, "or leave it out"))
		}
	}
	if m := f.AnchorMissingGroups; m != nil {
		v, err := yamlx.Choice("anchor_missing_groups", *m, "error", "unscaled")
		switch {
		case f.Anchor == nil:
			errs = append(errs, fmt.Errorf("%q is for anchor: ledger", "anchor_missing_groups"))
		case err != nil:
			errs = append(errs, err)
		default:
			*m = v // canonical, as Load reads it
		}
	}
	errs = append(errs, noKeys("pv_cash_flows", map[string]bool{"valuation_basis": f.ValuationBasis != nil})...)
	if len(errs) > 0 {
		return nil, errs
	}
	return PVCashFlows{unbound: true}, nil
}

// Name describes the method.
func (p PVCashFlows) Name() string {
	if p.unbound {
		return "PV of future net cash flows at the line's discount rate"
	}
	return fmt.Sprintf("PV of future net cash flows at %.6g%%", p.Rate*100)
}

// PolicyReserves fills cf.Reserves by backward recursion from the horizon.
func (p PVCashFlows) PolicyReserves(s *projection.Summary, cf *projection.CashFlows) (float64, error) {
	s.ReserveIncludesAccumulations = true
	if p.unbound {
		return 0, errors.New("reserve method pv_cash_flows has no discount rate: bind the line's (reserves.Basis.ForLine)")
	}
	v := math.Pow(1+p.Rate, -1.0/12)
	next := 0.0 // value at the start of month t+1 of the net outgo from then on
	for t := cf.Len() - 1; t >= 0; t-- {
		cf.Reserves[t] = next
		next = cf.ValueNetOutgo(t, v) + v*next
	}
	return next, nil
}
