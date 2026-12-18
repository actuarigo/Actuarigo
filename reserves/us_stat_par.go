// =============================================================================
// PRODUCT:            Participating whole life and endowment
// VALUATION BASIS:    Paid-up additions on the base policy's valuation basis
// REGULATORY REGIME:  US statutory (NAIC); unvetted
// STATUS:             These calculations have not been vetted. Do not rely on them for valuation reporting.
// =============================================================================
//
// Guaranteed additions and attached reversionary bonuses are valued from the
// month they are in force, on the base band's mortality, rate and death timing.
// On a reversionary bonus line the attached bonus paid on death is graded as
// the base face is (graded_pcts, or a limited death benefit's face_share:
// ModelPoint.DeathGrade), as the projection pays it; scale additions pay
// their whole face.
// The existing life stream, annual PV of benefits and month-end convention value
// a unit of paid-up cover: no net premium, unearned premium or deferred asset.
// The projection alone supplies the additions bought and the policies leaving.
// References: SSAP 51 paragraphs 28, 30–33; VM-20 3.B.6 for All Other.
//
// Simplifications to review:
//   - Every addition uses the base policy's basis, regardless of purchase year
//     (decision D2); no separate cohorts are reconstructed.
//   - Future nonguaranteed dividends buy no cover at the valuation date.
//   - Dividends due or payable have no separate liability (audit finding
//     11-PARTICIPATING-S3 remains a limitation).
package reserves

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// parNetSinglePremium composes the existing paid-up valuation pieces. The
// original issue age and duration retain the base band's select mortality.
func parNetSinglePremium(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment) ([]float64, error) {
	if mp.Participating.DividendOption == "" && mp.Participating.PUAFace == 0 {
		return nil, nil
	}
	unit := *mp
	unit.Face, unit.FaceGrowth = 1, 0
	unit.ModalPremium, unit.Premium, unit.PremiumByPolicyYear = 0, nil, nil
	unit.PremiumMode, unit.PayYears = projection.Single, 1
	unit.Traditional = projection.TraditionalTerms{CoverageYears: mp.Traditional.CoverageYears, CoverageToAge: mp.Traditional.CoverageToAge, MaturityAge: mp.Traditional.MaturityAge, Endowment: end}
	st, _, err := lifeStream(&unit, pb, end)
	if err != nil {
		return nil, err
	}
	if attachedBonus(pb) {
		// The attached bonus paid on death is graded as the face is
		// (projection/dividends.go); scale paid-up additions are not.
		for k := range st.db {
			st.db[k] *= mp.DeathGrade(k)
		}
	}
	lv := annualValues(&unit, st)
	lv.V = lv.pvfb
	if st.tableEnd {
		lv.V[lv.n] = 1
	}
	tm := pb.band.life.tm
	tm.deferredAsset = false
	return tm.monthEnd(&unit, lv, st, last, pb.valuationRate).reserve, nil
}

// attachedBonus reports whether the line's participating basis is on
// reversionary bonuses, so that a record's paid-up face is its attached
// bonus; false on a dividend scale or when the basis is not available.
func attachedBonus(pb *usStatPolicyBasis) bool {
	return pb.pricing != nil && pb.pricing.Dividends != nil && pb.pricing.Dividends.Bonus != nil
}

// holdParReserves uses the projection's face without projecting dividends
// again. PUAFace is a beginning-of-month amount; purchases are for survivors
// at the end of the month, so the final month needs no look-ahead projection.
func holdParReserves(s *projection.Summary, cf *projection.CashFlows, nsp []float64) *projection.PUAReserveFlows {
	p := cf.Par
	if p == nil || nsp == nil {
		return nil
	}
	anyFace := s.ModelPoint.Participating.PUAFace != 0
	for t := range p.PUAFace {
		anyFace = anyFace || p.PUAFace[t] != 0 || p.PUAPurchased[t] != 0
	}
	if !anyFace {
		return nil
	}
	out := cf.PaidUpAdditionReserves()
	at := func(k int) float64 {
		if k < 0 || k >= len(nsp) {
			return 0
		}
		return nsp[k]
	}
	start := s.ModelPoint.DurationMonths
	if !s.ModelPoint.NewIssue {
		out.Opening = s.ModelPoint.PolicyCount * s.ModelPoint.Participating.PUAFace * at(start)
	}
	for t := range out.Reserve {
		survivors := inForceAtEnd(cf, t)
		face := 0.0
		if t+1 < len(p.PUAFace) {
			face = p.PUAFace[t+1]
		} else if cf.InForce[t] > 0 && survivors > 0 {
			face = p.PUAFace[t]/cf.InForce[t]*survivors + p.PUAPurchased[t]
		}
		out.Reserve[t] = face * at(start+t+1)
	}
	return out
}
