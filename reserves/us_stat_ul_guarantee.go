package reserves

import (
	"slices"

	"github.com/actuarigo/actuarigo/projection"
)

const greatestULGuaranteeNote = "each secondary guarantee is valued on its own and the greatest reserve is held"

// openingSGFunding reads the projection's per-policy prefunding in basis order.
func openingSGFunding(s *projection.Summary, index int) (float64, bool) {
	g := s.SG
	if g == nil {
		return 0, false
	}
	if len(g.OpeningFundingByGuarantee) == 0 && index == 0 {
		return g.OpeningFunding, g.HasOpeningFunding
	}
	if index < len(g.OpeningFundingByGuarantee) {
		funding := g.OpeningFundingByGuarantee[index]
		return funding.Value, funding.Valid
	}
	return 0, false
}

// guaranteeState tracks opening eligibility and the first failed month of one guarantee.
type guaranteeState struct {
	eligible bool
	lost     int
}

func newGuaranteeState(s *projection.Summary, cf *projection.CashFlows, index int) guaranteeState {
	ul := &s.ModelPoint.UniversalLife
	name := s.UniversalLife.SecondaryGuarantees[index].Name
	state := guaranteeState{eligible: ul.SGStatus != projection.SGLost && !slices.Contains(ul.SGLostGuarantees, name)}
	if cf.SG != nil && index < len(cf.SG.Guarantees) {
		state.lost = len(cf.Reserves)
		for t, pass := range cf.SG.Guarantees[index].Pass {
			if pass != 1 {
				state.lost = t
				break
			}
		}
	}
	return state
}

func (g guaranteeState) inEffect(t int, funding float64, catchUp bool) bool {
	if t < 0 {
		return g.eligible && (funding >= 0 || catchUp)
	}
	return t < g.lost || catchUp && g.eligible
}
