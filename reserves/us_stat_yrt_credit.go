// =============================================================================
// PRODUCT:            Traditional life on a us_stat basis whose reserve
//
//	takes a credit for YRT reinsurance ceded: the VM-20 NPR's
//	Term and All Other categories (us_stat_vm20_npr.go,
//	us_stat_vm20_other.go), and the legacy formula reserves of
//	whole life, preneed, endowment and term (the net premium
//	methods, us_stat_life.go; OT2a).
//
// VALUATION BASIS:    the credit for YRT reinsurance ceded: a one year term
//
//	reserve on the ceded net amount at risk, on the reserve's
//	own mortality and interest, reported by the band's timing
//	convention (VM-20 8.B; for the legacy formula reserves,
//	SSAP 61R paragraph 37's one year term reserve on the
//	legacy band's own table and valuation rate).
//
// REGULATORY REGIME:  US statutory (NAIC); unvetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
//
// One calculation, shared by every us_stat method that takes the credit:
// yrtCreditPerUnit values one unit of ceded net amount at risk on a policy's
// annual valuation, and yrtCredit applies it to each YRT treaty's ceded net
// amount at risk (the overlay's ceded NAR of the month, per policy in force
// at its start).
//
// The legacy formula reserves take the credit at the valuation date only
// (legacyYRTCredit, CededFlows.OpeningYRTCredit), which the reporting
// layer's legacy chapter deducts; the run's own outputs and statements do
// not. Simplifications to review: no
// credit is built for a legacy universal life, annuity or payout reserve
// (their methods value no annual life stream), and under a terminal
// interpolated timing convention the one year term reserve is 0 (it has
// no unearned net premium).
// =============================================================================
package reserves

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// creditValued is a us_stat method whose annual valuation the YRT credit
// reads (yrtCreditPerUnit): the VM-20 NPR band methods and the legacy net
// premium methods (usStatLife).
type creditValued interface {
	creditValuation(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*lifeValues, *stream, error)
}

// yrtCredit is a policy's credit for YRT reinsurance ceded, treaty by
// treaty: the credit per unit of ceded net amount at risk at the end of
// policy months 0..last (yrtCreditPerUnit on the annual valuation value
// gives), worked out on the first YRT treaty and kept for the others.
type yrtCredit struct {
	mp    *projection.ModelPoint
	cf    *projection.CashFlows
	units func() ([]float64, error)
	unit  []float64 // nil until needed
}

// treaty adds YRT treaty c's credit at each projection month-end into
// monthly (for the policies in force at the month-end; nil or empty: none)
// and returns its credit at the valuation date: the ceded amount at risk
// then (month 0's, for the policies in force at the start) at the policy
// month the projection starts; ok is false when there is none to take (no
// policy in force at the start, or the start outside the valuation).
func (y *yrtCredit) treaty(c *projection.CededFlows, monthly []float64) (opening float64, ok bool, err error) {
	if y.unit == nil {
		unit, err := y.units()
		if err != nil {
			return 0, false, err
		}
		y.unit = unit
	}
	cf, unit, start := y.cf, y.unit, y.mp.DurationMonths
	for t := range monthly {
		if cf.InForce[t] <= 0 {
			continue
		}
		if m := start + t + 1; m >= 0 && m < len(unit) {
			monthly[t] += inForceAtEnd(cf, t) * c.NAR[t] / cf.InForce[t] * unit[m]
		}
	}
	if len(c.NAR) > 0 && len(cf.InForce) > 0 && cf.InForce[0] > 0 && start >= 0 && start < len(unit) {
		return c.NAR[0] * unit[start], true, nil
	}
	return 0, false, nil
}

func yrtAnnualUnit(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, value func() (*lifeValues, *stream, error)) ([]float64, error) {
	lv, st, err := value()
	if err != nil {
		return nil, err
	}
	return yrtCreditPerUnit(mp, pb, lv, st, last), nil
}

// yrtCreditPerUnit is the YRT credit per unit of ceded net amount at risk
// at the end of policy months 0..last: a one year term valuation on the
// valuation's mortality, lapse and interest (terminal reserves 0, the
// year's cost of insurance per unit of the death benefit at its start as
// its net premium), reported by the band's timing convention (half the
// year's cost under the mean reserve; VM-20 3.B.8's measure for YRT
// assumed), on the policy's annual valuation lv, st.
func yrtCreditPerUnit(mp *projection.ModelPoint, pb *usStatPolicyBasis, lv *lifeValues, st *stream, last int) []float64 {
	n := lv.n
	cost := tabularCosts(lv)
	one := yrtTermValues(n, func(y int) float64 {
		if db := lv.dbStart[y]; db > 0 {
			return cost[y] / db
		}
		return 0
	})
	one.yearFactor, one.pvfb = lv.yearFactor, lv.pvfb
	tm := pb.band.life.tm
	tm.deferredAsset = false
	u := tm.monthEnd(mp, one, st, last, pb.valuationRate).reserve
	for m := range u {
		if m > st.K {
			u[m] = 0
		}
	}
	return u
}

// yrtTermValues is one-year term on one unit of net amount at risk.
// The terminal reserve is zero and the net premium is the tabular cost.
func yrtTermValues(n int, cost func(year int) float64) *lifeValues {
	one := &lifeValues{n: n, V: make([]float64, n+1), netYear: make([]float64, n+1)}
	for y := 1; y <= n; y++ {
		one.netYear[y] = cost(y)
	}
	return one
}

// ulsgYRTTerm uses one annual premium for the one-year treaty reserve.
// At an anniversary the new year's entire net premium is unearned. In
// between, use the unearned portion of the current year's net premium.
func ulsgYRTTerm(mp *projection.ModelPoint, q []float64, rate float64) func(int) float64 {
	one := yrtTermValues(len(q), func(y int) float64 { return q[y-1] / (1 + rate) })
	annual := *mp
	annual.PremiumMode, annual.PayYears = projection.Annual, len(q)
	annual.Premium, annual.PremiumByPolicyYear = nil, nil
	tm := usStatTiming{convention: timingInterpolatedUnearned}
	full := func(int) float64 { return 1 }
	end := 12 * len(q)
	return func(m int) float64 {
		if m >= end {
			return 0
		}
		if m%12 == 0 {
			return one.netYear[m/12+1]
		}
		return tm.at(&annual, one, one.V, full, m, end)
	}
}

// cedesOnYRT reports whether ceded, a policy's flows by treaty, holds a
// yearly renewable term treaty: the credit (vm20ReserveCredit) values each
// one, ceding or not.
func cedesOnYRT(ceded []projection.CededFlows) bool {
	for k := range ceded {
		if ceded[k].IsYRT() {
			return true
		}
	}
	return false
}

// cedesYRT reports whether a policy cedes some net amount at risk to a YRT
// treaty at the valuation date.
func cedesYRT(cf *projection.CashFlows) bool {
	for k := range cf.Ceded {
		if c := &cf.Ceded[k]; c.IsYRT() && len(c.NAR) > 0 && c.NAR[0] != 0 {
			return true
		}
	}
	return false
}

// legacyYRTCredit writes each YRT treaty's credit against a legacy formula
// reserve at the valuation date (CededFlows.OpeningYRTCredit; SSAP 61R
// paragraph 37, D5 of the OT series): the one year term reserve on the
// ceded net amount at risk, on the band's own table, valuation rate and
// timing convention (yrtCreditPerUnit on value's annual valuation; under
// the mean reserve half the year's cost of insurance). A coinsurance
// treaty's credit is its ceded reserve (Aggregate.OpeningReserveCredit), a
// modco treaty's none.
func legacyYRTCredit(mp *projection.ModelPoint, pb *usStatPolicyBasis, cf *projection.CashFlows, value func() (*lifeValues, *stream, error)) error {
	if pb.band.life == nil || len(cf.InForce) == 0 || !(cf.InForce[0] > 0) {
		return nil
	}
	y := &yrtCredit{mp: mp, cf: cf, units: func() ([]float64, error) { return yrtAnnualUnit(mp, pb, max(mp.DurationMonths, 0), value) }}
	for k := range cf.Ceded {
		c := &cf.Ceded[k]
		if !c.IsYRT() || len(c.NAR) == 0 || c.NAR[0] == 0 {
			continue
		}
		opening, _, err := y.treaty(c, nil)
		if err != nil {
			return err
		}
		c.OpeningYRTCredit = opening
	}
	return nil
}
