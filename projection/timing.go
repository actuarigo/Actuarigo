package projection

import (
	"fmt"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Timing is when in the month each cash flow column is paid: τ, the share of
// the month gone, in [0, 1]. A flow paid at τ in month t is discounted to the
// projection start at v^((t+τ)/12). Each product's projection sets it; every
// PV, PVNet and ValueNetOutgo reads it.
//
// Discount holds the discount factors at the timing of death benefits,
// DiscountBOM and DiscountEOM those at the start and the end of the month,
// so every column's τ must be the death benefits', 0 or 1
// (Timing.Validate).
type Timing struct {
	Premiums float64
	// Commissions, premium expense, premium tax and acquisition expense.
	Commissions, PremiumExpenses, PremiumTax, Acquisition float64
	Maintenance                                           float64
	DeathBenefits                                         float64
	Surrenders                                            float64 // full surrenders, partial withdrawals and maturities
	AnnuityPayments                                       float64
	Annuitizations                                        float64 // annuitization benefits (AnnuitizationAV): with surrenders
}

// uniformTiming pays every column at τ: every product's timing, at the
// run's cash_flow_timing.
func uniformTiming(tau float64) Timing {
	return Timing{Premiums: tau, Commissions: tau, PremiumExpenses: tau, PremiumTax: tau, Acquisition: tau,
		Maintenance: tau, DeathBenefits: tau, Surrenders: tau, AnnuityPayments: tau, Annuitizations: tau}
}

// columns lists every column's τ.
func (tm Timing) columns() []float64 {
	return []float64{tm.Premiums, tm.Commissions, tm.PremiumExpenses, tm.PremiumTax, tm.Acquisition,
		tm.Maintenance, tm.DeathBenefits, tm.Surrenders, tm.AnnuityPayments, tm.Annuitizations}
}

// uniform reports whether every column is paid at the same τ, and that τ.
func (tm Timing) uniform() (float64, bool) {
	for _, tau := range tm.columns() {
		if tau != tm.Premiums {
			return 0, false
		}
	}
	return tm.Premiums, true
}

// Validate checks every τ is in [0, 1] and at the timing of death benefits,
// the start of the month or its end, the three points the discount columns
// hold.
func (tm Timing) Validate() error {
	for _, tau := range tm.columns() {
		if err := yamlx.Unit("timing", tau); err != nil {
			return err
		}
		switch {
		case tau != tm.DeathBenefits && tau != 0 && tau != 1:
			return fmt.Errorf("timing %v is not that of death benefits, the start of the month or its end", tau)
		}
	}
	return nil
}

// discountAt is the discount factor column for flows paid at tau, one of the
// timings Validate allows.
func (c *CashFlows) discountAt(tau float64) []float64 {
	switch tau {
	case c.Timing.DeathBenefits:
		return c.Discount
	case 0:
		return c.DiscountBOM
	}
	return c.DiscountEOM
}

// timedFlow is one month's flow and the τ it is paid at.
type timedFlow struct{ amount, tau float64 }

// atTiming adds up the flows paid at each τ, in order, and values each total
// at its τ, in the order each τ first appears: Σ (total at τ) × value(τ).
// There are at most 32 flows.
func atTiming(flows []timedFlow, value func(tau float64) float64) float64 {
	total := 0.0
	var done uint32
	for i := range flows {
		if done&(1<<i) != 0 {
			continue
		}
		run := 0.0
		for j := i; j < len(flows); j++ {
			if done&(1<<j) == 0 && flows[j].tau == flows[i].tau {
				run += flows[j].amount
				done |= 1 << j
			}
		}
		total += run * value(flows[i].tau)
	}
	return total
}
