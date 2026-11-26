package reserves

// Compatibility calculation for AG38-excluded VM-20 business. These are
// the pre-AG38 Model 830 §7 premiums, deliberately unchanged. This is not
// a VM-20 reserve; every UL run reports the exclusion prominently.
import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/projection"
)

// legacyMinimumPremiums are the gross premiums that keep the guarantee g in force
// for years policy years (index y, 1-based): the specified premium, or the
// level annual premium that keeps the shadow account at or above 0.
func legacyMinimumPremiums(g assumptions.PolicySecondaryGuarantee, ul *assumptions.PolicyUniversalLife, mp *projection.ModelPoint, years int, face float64) ([]float64, error) {
	switch {
	case g.CatchUp:
		return nil, fmt.Errorf("secondary guarantee %s has a catch-up provision: %s", g.Name, errAG38)
	case g.Kind == assumptions.SGSpecifiedPremium:
		p := g.SpecifiedPremium
		if mp.UniversalLife.SGSpecifiedPremium != nil {
			p = *mp.UniversalLife.SGSpecifiedPremium
		} else if !g.HasSpecifiedPremium {
			return nil, fmt.Errorf("secondary guarantee %s: the record gives no sg_specified_premium", g.Name)
		}
		return legacyLevelPremiums(p, years), nil
	case g.Kind == assumptions.SGShadowAccount:
		return legacyShadowMinimum(g, ul, mp, years, face)
	}
	return nil, fmt.Errorf("secondary guarantee %s (kind %s): %s", g.Name, g.Kind, errAG38)
}

// legacyLevelPremiums is p in each of years policy years (index 1..years).
func legacyLevelPremiums(p float64, years int) []float64 {
	out := make([]float64, years+1)
	for y := 1; y <= years; y++ {
		out[y] = p
	}
	return out
}

// legacyShadowTolerance is the shadow minimum premium solve's: the bracket
// narrowed to 1e-9 of a currency unit.
var legacyShadowTolerance = numeric.Tolerance{AbsX: 1e-9, MaxIter: 300}

// legacyShadowMinimum solves the level annual premium for which the shadow
// account, from 0 at issue, stays at or above 0 at each anniversary to the
// guarantee's end.
func legacyShadowMinimum(g assumptions.PolicySecondaryGuarantee, ul *assumptions.PolicyUniversalLife, mp *projection.ModelPoint, years int, face float64) ([]float64, error) {
	switch {
	case g.HasLoadSplit:
		return nil, fmt.Errorf("secondary guarantee %s: a shadow account load split at target is %s", g.Name, errAG38)
	case g.CreditedRate.Source != nil:
		return nil, fmt.Errorf("secondary guarantee %s: a shadow account credited on a rate source is %s", g.Name, errAG38)
	}
	basis := g.COIRateBasis
	if basis == "" {
		basis = ul.COIRateBasis
	}
	x := mp.IssueAge
	sh := &ul585Guaranteed{q: make([]float64, years), load: make([]float64, years), fee: make([]float64, years), pctAV: g.PctOfAVAnnual, f: face}
	rates := make([]float64, years)
	for y := range years {
		var r float64
		if g.HasCOITable {
			r = annualCOIRate(g.COITable.Qx(x, y+1)*g.COIScalar+g.COIAdditive*1000, basis)
		} else {
			a, err := g.COIByAge.Rate(x + y)
			if err != nil {
				return nil, fmt.Errorf("secondary guarantee %s: coi_by_attained_age: %w", g.Name, err)
			}
			r = annualCOIRate(a, assumptions.COIAnnualDividedBy12)
		}
		sh.q[y], sh.load[y], rates[y] = r, g.PremiumLoad.At(y+1), g.CreditedRate.ByPolicyYear.At(y+1)
		sh.fee[y] = 12 * (g.PolicyFeeMonthly + g.Per1000FaceMonthly.At(y+1)*face/1000)
	}
	lowest := func(p float64) (float64, error) {
		s, m := 0.0, math.Inf(1)
		for y := range years {
			sh.i = rates[y]
			s = sh.roll(s, p, y)
			m = math.Min(m, s)
		}
		return m, nil
	}
	b, err := numeric.ExpandBracket(lowest, numeric.Bracket{Lo: 0, Hi: face}, 2, 40)
	if err != nil {
		return nil, fmt.Errorf("secondary guarantee %s: no level premium keeps the shadow account at or above 0", g.Name)
	}
	r, err := numeric.FindRoot(lowest, b, legacyShadowTolerance)
	if err != nil || !r.Settled {
		return nil, fmt.Errorf("secondary guarantee %s: the shadow account's minimum premium did not settle", g.Name)
	}
	return legacyLevelPremiums(r.X, years), nil
}
