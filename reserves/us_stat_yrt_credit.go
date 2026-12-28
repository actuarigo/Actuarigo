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
//	own mortality and interest. VM-20 8.B uses the band's
//	timing. Legacy SSAP No. 61 paragraph 37 uses a one-year
//	term mean, separately from the timing of the direct reserve.
//
// REGULATORY REGIME:  US statutory (NAIC); unvetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
//
// One calculation, shared by every us_stat method that takes the credit:
// yrtCreditPerUnit values one unit of ceded net amount at risk on a policy's
// annual valuation, and yrtCredit applies it to each YRT treaty's ceded net
// amount at risk (the overlay's ceded NAR of the month, per policy in force
// at its start). A treaty takes its credit from the first close at which it
// is in force (CededFlows.InForceAtEnd).
//
// The legacy reporting layer deducts the opening credit and the treaty
// output shows the monthly credits separately from the ceded coinsurance
// and modco reserves. Ordinary projection and statement balances are
// unchanged. Legacy universal life, annuity and payout methods do not
// value an annual life stream and calculate no YRT credit.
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
// monthly (for the policies in force at the month-end, on the ceded net
// amount at risk then: the next month's NAR, the last month's NAREnd; nil
// or empty: none)
// and returns its credit at the valuation date: the ceded amount at risk
// then (month 0's, for the policies in force at the start) at the policy
// month the projection starts; ok is false when there is none to take (no
// policy in force at the start, or the start outside the valuation). A
// month-end or valuation date before the treaty is in force takes none,
// though the next month's NAR is already ceded.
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
		if cf.InForce[t] <= 0 || !c.InForceAtEnd(t) {
			continue
		}
		if m := start + t + 1; m >= 0 && m < len(unit) {
			monthly[t] += monthEndNAR(cf, c, t) * unit[m]
		}
	}
	if c.InForceAtEnd(-1) && len(c.NAR) > 0 && len(cf.InForce) > 0 && cf.InForce[0] > 0 && start >= 0 && start < len(unit) {
		return c.NAR[0] * unit[start], true, nil
	}
	return 0, false, nil
}

// monthEndNAR is treaty c's ceded net amount at risk of the policies in
// force at the end of month t: month t+1's NAR (its policies are those in
// force at the end of month t), or for the last projected month the
// overlay's NAREnd per policy in force at the end.
func monthEndNAR(cf *projection.CashFlows, c *projection.CededFlows, t int) float64 {
	if t+1 < len(c.NAR) {
		return c.NAR[t+1]
	}
	return inForceAtEnd(cf, t) * c.NAREnd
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
// The net premium values the year's deaths as the ULSG NPR does: paid
// immediately, × i/δ at the rate (VM-20 3.C.4, 8.B.1).
func ulsgYRTTerm(mp *projection.ModelPoint, q []float64, rate float64) func(int) float64 {
	claims := usStatTiming{claims: claimsIOverDelta}.claimsFactor(rate)
	one := yrtTermValues(len(q), func(y int) float64 { return q[y-1] / (1 + rate) * claims })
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

// cedesYRT reports whether any treaty cedes risk in the projection, even
// if the cession does not start until after the valuation date.
func cedesYRT(cf *projection.CashFlows) bool {
	for k := range cf.Ceded {
		if hasYRTExposure(&cf.Ceded[k]) {
			return true
		}
	}
	return false
}

func hasYRTExposure(c *projection.CededFlows) bool {
	if c.IsYRT() {
		for _, nar := range c.NAR {
			if nar > 0 {
				return true
			}
		}
	}
	return false
}

// legacyYRTUnits is SSAP No. 61 paragraph 37's one-year term mean on
// one unit of ceded net amount at risk. At each anniversary a new year
// of coverage starts. The one-year beginning post-premium reserve is
// the tabular insurance cost and its terminal reserve is zero.
func legacyYRTUnits(lv *lifeValues, st *stream, last int) []float64 {
	cost := tabularCosts(lv)
	unit := make([]float64, min(max(last+1, 0), st.K))
	for m := range unit {
		y := m/12 + 1
		if db := lv.dbStart[y]; db > 0 {
			unit[m] = cost[y] / db / 2
		}
	}
	return unit
}

// legacyYRTCredit values each YRT treaty at the close and at each projected
// month-end, without reading the direct reserve's timing convention.
func legacyYRTCredit(mp *projection.ModelPoint, pb *usStatPolicyBasis, cf *projection.CashFlows, value func() (*lifeValues, *stream, error)) error {
	if pb.band.life == nil || len(cf.InForce) == 0 {
		return nil
	}
	last := mp.DurationMonths + len(cf.InForce)
	y := &yrtCredit{mp: mp, cf: cf, units: func() ([]float64, error) {
		lv, st, err := value()
		if err != nil {
			return nil, err
		}
		return legacyYRTUnits(lv, st, last), nil
	}}
	for k := range cf.Ceded {
		c := &cf.Ceded[k]
		if !hasYRTExposure(c) {
			continue
		}
		opening, _, err := y.treaty(c, c.YRTReserveCreditEOM)
		if err != nil {
			return err
		}
		c.OpeningYRTCredit = opening
		c.LegacyYRTValued = true
	}
	return nil
}
