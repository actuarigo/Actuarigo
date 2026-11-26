package reserves

// PRODUCT: FDA (the CARVM method, us_stat_carvm.go), a contract with a
// market value adjustment.
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams:
// the surrender value hook's market value adjustment (UC2e).
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// What a market value adjustment is worth in a future guaranteed
// stream is an open question (none, held or bound, each a band
// choice); the plan type is a band input; the simplifications of
// us_stat_carvm.go and us_stat_carvm_surrender.go hold.
//
// The readings are described in us_stat_carvm_surrender.go's header.

import (
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// mvaSurrender is the surrender value of a contract with a market value
// adjustment, on the band's reading of the adjustment in a stream.
type mvaSurrender struct {
	terms  *assumptions.PolicyAccountValue
	planA  bool
	choice string // mvaNone, mvaHeld or mvaBound
	period int    // the adjustment period, policy months from issue
	renews bool
	// held: the adjustment as a share of the fund at the valuation date,
	// and the policy month the period in progress then ends.
	share   float64
	heldEnd int
	// bound: the upper bound, the cap (hasCap) and the limit to the
	// surrender charge (limit); none stated falls back to none.
	cap           float64
	hasCap, limit bool
}

// newMVASurrender is the hook of a contract with an adjustment (terms.MVA
// set) on band c.
func newMVASurrender(terms *assumptions.PolicyAccountValue, c *carvmBand) *mvaSurrender {
	m := terms.MVA
	s := &mvaSurrender{terms: terms, choice: mvaNone, period: m.PeriodMonths, renews: m.Renews, limit: m.LimitToSurrenderCharge}
	if c != nil {
		s.planA, s.choice = c.surrenderBand.mvaPlanA, c.surrenderBand.mvaStreams
	}
	if s.period == 0 { // blank: the guarantee period (the loader's reading)
		s.period = terms.Crediting.GuaranteeMonths
	}
	if m.Cap != nil {
		s.cap, s.hasCap = *m.Cap, true
	}
	return s
}

// fallsBack says the bound choice has no upper bound to take: as none.
func (s *mvaSurrender) fallsBack() bool {
	return s.choice == mvaBound && !s.hasCap && !s.limit
}

// inPeriod says an adjustment period is in progress at policy month m (the
// projection's reading: none at a period's end that does not renew).
func (s *mvaSurrender) inPeriod(m int) bool {
	return s.period > 0 && (s.renews || m < s.period)
}

// adjustment is the share of the fund the adjustment adds to a full
// surrender m policy months after issue (negative lowers it).
func (s *mvaSurrender) adjustment(p *carvmPolicy, m int) float64 {
	switch {
	case s.choice == mvaHeld && m < s.heldEnd:
		return s.share
	case s.choice == mvaBound && !s.fallsBack() && s.inPeriod(m):
		b := math.Inf(1)
		if s.hasCap {
			b = s.cap
		}
		if s.limit {
			b = min(b, p.chargeAt(m))
		}
		return (1 - p.free) * b
	}
	return 0
}

func (s *mvaSurrender) factor(p *carvmPolicy, m int) float64 {
	return max(chargedSurrender{}.factor(p, m)+s.adjustment(p, m), 0)
}

func (s *mvaSurrender) cashValue(p *carvmPolicy, av, mcv float64, m int) float64 {
	return max(av*s.factor(p, m), mcv, 0)
}

// surrenderRate: Plan Type A the band's plan_a_rate; Plan Type B the band's
// surrender_rate, on the annuity formula with plan B.
func (s *mvaSurrender) surrenderRate(p *carvmPolicy) usStatRate {
	if s.planA {
		return p.band.planA
	}
	r := p.band.surrender
	if r.kind == rateAnnuity {
		r.plan = PlanB
	}
	return r
}

// observe: held reads the adjustment the projection computed at the
// valuation date. The words name the choice for the method's label.
func (s *mvaSurrender) observe(p *carvmPolicy, cf *projection.CashFlows) (carvmSurrender, string) {
	if s.choice == mvaHeld {
		d := p.mp.DurationMonths
		s.share, s.heldEnd = 0, 0
		if v, av, ok := cf.DeferredMVAOpening(); ok && av > 0 {
			s.share = (v - av*(1-s.terms.SurrenderCharge.At(d/12+1)*(1-p.free))) / av
		}
		if s.period > 0 {
			s.heldEnd = s.period
			if s.renews {
				s.heldEnd = (d/s.period + 1) * s.period
			}
		}
	}
	return s, s.words()
}

// words name the adjustment's reading and plan type for the method's label.
func (s *mvaSurrender) words() string {
	w := "market value adjustment taken as zero"
	switch {
	case s.fallsBack():
		w = "market value adjustment taken as zero, the contract stating no bound"
	case s.choice == mvaHeld:
		w = "market value adjustment held at its share of the fund at the valuation date"
	case s.choice == mvaBound:
		w = "market value adjustment at its bound most favourable to the owner"
	}
	plan := "B"
	if s.planA {
		plan = "A"
	}
	return "; " + w + ", Plan Type " + plan + "; not vetted"
}
