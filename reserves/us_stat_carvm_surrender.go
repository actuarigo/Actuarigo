package reserves

// PRODUCT: FDA and FIA (the CARVM and AG35 methods, us_stat_carvm.go and
// us_stat_ag35.go).
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams:
// the surrender value hook.
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// The simplifications to review are listed in us_stat_carvm.go.
//
// The surrender value is what a full or partial surrender pays at a grid
// point from the guaranteed fund: the surrender charge by the band's charge
// reading, the free amount on a full surrender, and the minimum cash value
// as a floor; and the band rate surrenders are valued on (its plan type).
//
// A contract with a market value adjustment (UC2e; not vetted: the reading
// of what the adjustment is worth in a future guaranteed stream is
// an open question, to review):
//   - its plan type for the surrender rate is the band's
//     market_value_adjustment_plan_type, A (the adjustment at all times:
//     the band's plan_a_rate) or B (blank: an adjustment during the
//     guarantee and none at its end; the band's surrender_rate, on the
//     annuity formula with plan B) (SVL, A-820 ¶8c(v));
//   - the adjustment in a stream is the band's
//     market_value_adjustment_in_streams: none (blank: every surrender value
//     the fund less the surrender charge, the adjustment taken as zero);
//     held (the adjustment the projection computes at the valuation date,
//     as a share of the fund, applied at every grid point inside the
//     adjustment period in progress then); or bound (the contract's cap, or
//     with the limit to the surrender charge the charge, whichever is less:
//     the bound most favorable to the owner, at every grid point inside an
//     adjustment period; with no upper bound stated, as none, said in the
//     label). The adjustment is the projection's composition on the
//     chargeable amount: the fund × (1 − charge × (1 − free) + (1 − free) ×
//     adjustment), never below 0; the minimum cash value floor applies
//     after it. The held share is read from the projection's opening cash
//     value with the adjustment, less the same value with none, over the
//     fund, the charge read as the projection reads it there (the policy
//     year starting at the valuation date). The reading applies to the
//     future streams; the valuation point's own surrender stream (the
//     grid's first point) takes the same reading, and the reserve at the
//     valuation point is then floored at the cash value actually payable
//     there: the projection's cash value with that point's own adjustment
//     (at the valuation date and at each month-end), at least the minimum
//     cash value (carvmCashPayable, usStatCARVM.fillReserves). The floor
//     only raises a reserve: a negative adjustment today never lowers one.

import (
	"github.com/actuarigo/actuarigo/internal/yamlx"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// carvmSurrender is the surrender value hook of a policy's CARVM set-up.
type carvmSurrender interface {
	// factor is the share of the guaranteed fund a full surrender m policy
	// months after issue pays, before the minimum cash value.
	factor(p *carvmPolicy, m int) float64
	// cashValue is what a full surrender m policy months after issue pays
	// on account value av and minimum cash value mcv per policy.
	cashValue(p *carvmPolicy, av, mcv float64, m int) float64
	// surrenderRate is the band rate a surrender or withdrawal is valued
	// on, by the plan type the contract's surrender terms give it; the
	// valuation rates hook resolves it (carvmRates.benefitRates).
	surrenderRate(p *carvmPolicy) usStatRate
}

// carvmSurrenderBand is a band's surrender value options: for a contract
// with a market value adjustment, its plan type and the adjustment's
// reading in a stream.
type carvmSurrenderBand struct {
	// mvaPlanA: market_value_adjustment_plan_type A. Blank: B, an
	// adjustment during the guarantee and none at its end.
	mvaPlanA bool
	// mvaStreams: market_value_adjustment_in_streams, mvaNone, mvaHeld or
	// mvaBound. Blank: mvaNone, the adjustment taken as zero.
	mvaStreams string
}

// The band options for a contract with a market value adjustment, and
// their choices.
const (
	mvaPlanTypeKey = "market_value_adjustment_plan_type"
	mvaStreamsKey  = "market_value_adjustment_in_streams"
	mvaNone        = "none"
	mvaHeld        = "held"
	mvaBound       = "bound"
)

// carvmSurrenderOptionKeys are the band options the surrender value hook
// reads; they are accepted among the fda band's options.
var carvmSurrenderOptionKeys = []string{mvaPlanTypeKey, mvaStreamsKey}

// parseCARVMSurrenderBand reads the surrender value options of a band's
// options at key. Each is optional; its blank is declared on its field.
func parseCARVMSurrenderBand(key string, opts map[string]any) (carvmSurrenderBand, []error) {
	var errs []error
	out := carvmSurrenderBand{mvaStreams: mvaNone}
	if v, ok := opts[mvaPlanTypeKey]; ok {
		str, _ := v.(string)
		p, err := yamlx.ChoiceUpper(key+"."+mvaPlanTypeKey, str, "A", "B")
		if err != nil {
			errs = append(errs, err)
		}
		out.mvaPlanA = p == "A"
	}
	if v, ok := opts[mvaStreamsKey]; ok {
		str, _ := v.(string)
		c, err := yamlx.Choice(key+"."+mvaStreamsKey, str, mvaNone, mvaHeld, mvaBound)
		if err != nil {
			errs = append(errs, err)
		} else {
			out.mvaStreams = c
		}
	}
	return out, errs
}

// newCARVMSurrender is a contract's surrender value hook, or the refusal of
// a contract it cannot value (none today).
func newCARVMSurrender(terms *assumptions.PolicyAccountValue, c *carvmBand) (carvmSurrender, error) {
	if terms.MVA == nil {
		return chargedSurrender{}, nil
	}
	return newMVASurrender(terms, c), nil
}

// chargedSurrender is today's surrender value: the fund less the surrender
// charge (none on the free amount of a full surrender), at least the
// minimum cash value and 0.
type chargedSurrender struct{}

func (chargedSurrender) factor(p *carvmPolicy, m int) float64 {
	return 1 - p.chargeAt(m)*(1-p.free)
}

func (chargedSurrender) cashValue(p *carvmPolicy, av, mcv float64, m int) float64 {
	return max(av*(1-p.chargeAt(m)*(1-p.free)), mcv, 0)
}

// surrenderRate: the band's surrender_rate, on its own plan type.
func (chargedSurrender) surrenderRate(p *carvmPolicy) usStatRate {
	return p.band.surrender
}

// carvmSurrenderObserver is a surrender value hook that reads the policy's
// projection before its valuation (today's reads none).
type carvmSurrenderObserver interface {
	// observe is the hook on the policy's projection cf, read right after
	// it, and its words for the method's label ("" for none, else with
	// their separator).
	observe(p *carvmPolicy, cf *projection.CashFlows) (carvmSurrender, string)
}

// carvmCashPayable is a surrender value hook that knows, from the
// policy's projection, the cash value a full surrender pays at each
// valuation point with that point's own market value adjustment (the
// reserve's floor, usStatCARVM.fillReserves).
type carvmCashPayable interface {
	// payable is the cash value per policy a full surrender pays at
	// valuation point t (−1 the valuation date, else the end of projection
	// month t), before the minimum cash value, and whether it is known.
	payable(t int) (float64, bool)
}

// observeProjection hands the policy's projection to its surrender value
// hook, when the hook reads it, and puts the hook's words for the method's
// label on the policy basis (usStatCARVM.fillReserves).
func (p *carvmPolicy) observeProjection(pb *usStatPolicyBasis, cf *projection.CashFlows) {
	if o, ok := p.surrenderHook().(carvmSurrenderObserver); ok {
		p.surrender, pb.mva = o.observe(p, cf)
	}
}

// surrenderHook is the policy's surrender value hook (today's when unset).
func (p *carvmPolicy) surrenderHook() carvmSurrender {
	if p.surrender == nil {
		return chargedSurrender{}
	}
	return p.surrender
}

// chargeAt is the surrender charge on a full surrender m policy months
// after issue, by the band's reading.
func (p *carvmPolicy) chargeAt(m int) float64 {
	i := m / 12 // next_policy_year: the policy year that starts at m
	if p.band.chargeEnding && m > 0 {
		i = (m+11)/12 - 1 // the policy year that ends at m (in progress, between anniversaries)
	}
	if i < len(p.charges) {
		return p.charges[i]
	}
	return 0
}

// cashValue is the guaranteed cash value at m months from issue on account
// value av and minimum mcv.
func (p *carvmPolicy) cashValue(av, mcv float64, m int) float64 {
	return p.surrenderHook().cashValue(p, av, mcv, m)
}

// surrenderFactor is the share of the fund a full surrender at m pays.
func (p *carvmPolicy) surrenderFactor(m int) float64 {
	return p.surrenderHook().factor(p, m)
}
