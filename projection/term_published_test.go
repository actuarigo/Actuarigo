package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TestTermPublishedExamples holds the post-level term methods to figures
// published outside this project, each to half a unit in the last digit it
// is published with (τ = 0.5).
//
// Sources:
//   - Doll, D., post-level term mortality deterioration, Method 1 (as quoted
//     in the term illustration review, specs/term_review_fixes.md): base q
//     0.03, newly select q 0.01, effectiveness 0.8, a total lapse of 85% on a
//     base lapse of 10% (an excess shock of 5/6); persisters' q 0.1100,
//     366.67% of the base. The cohort multiples for post-level years 1-5
//     (3.6667, 3.9663, 4.3332, 4.7930, 5.3857) are the review's
//     recalculation by conservation of deaths year by year with no later
//     lapses, recomputed independently in check/independent_plt.py's method.
//   - a published 10-year level term illustration (as quoted in
//     the review): male 35, $100,000, 10-year level premium $140 a year with
//     a $65 policy fee; ART at 45 of 6.99 per 1,000: $764.00 in policy year
//     11; jump ratio 9.32 per 1,000 excluding the fee ((764 − 65) ÷ (140 −
//     65)) and 5.4571 on gross annual premiums (764 ÷ 140).
//   - SOA, 2014 Post Level Term Lapse & Mortality Report, T10 duration-10
//     shock lapse by premium jump ratio, at the band midpoints 1.5 and 2.5:
//     16.6% and 30.6% (the review's figures; not yet checked against the
//     report's PDF, which could not be reached when this test was written).
func TestTermPublishedExamples(t *testing.T) {
	published := func(what string, got, want float64, decimals int) {
		t.Helper()
		if tol := 0.5 * math.Pow(10, -float64(decimals)); !(math.Abs(got-want) <= tol) {
			t.Errorf("%s: %v, published %.*f (τ = %g)", what, got, decimals, want, tol)
		}
	}

	// Doll, today's inputs: the excess shock entered as shock_lapse_per_jump_ratio
	// and shock_lapse_max (a cap of 5/6 reached at any jump ratio).
	doll := dollBasis(t, assumptions.StaticDeterioration)
	doll.PostLevelTerm.ShockLapseByJumpRatio = assumptions.Varying[assumptions.JumpTable]{}
	doll.PostLevelTerm.ShockBasis = assumptions.ShockExcess
	doll.PostLevelTerm.ShockLapsePerJumpRatio = assumptions.Flat(10.0)
	doll.PostLevelTerm.ShockLapseMax = assumptions.Flat(5.0 / 6)
	r := projectTerm(t, dollPolicy, doll, 480)
	published("Doll q, today's inputs", r.Flows.QxAnnual[360], 0.1100, 4)
	published("Doll multiple (%), today's inputs", 100*r.Flows.Deterioration[360], 366.67, 2)

	// Doll under total_year: 85% total on a 10% base.
	r = projectTerm(t, dollPolicy, dollBasis(t, assumptions.StaticDeterioration), 480)
	published("Doll shock under total_year", r.Summary.PLTShockLapse, 0.8333, 4)
	published("Doll q under total_year", r.Flows.QxAnnual[360], 0.1100, 4)
	published("Doll multiple (%) under total_year", 100*r.Flows.Deterioration[360], 366.67, 2)

	// Doll, cohort multiples by post-level year.
	co := projectTerm(t, dollPolicy, dollBasis(t, assumptions.CohortDeterioration), 480)
	for y, want := range []float64{3.6667, 3.9663, 4.3332, 4.7930, 5.3857} {
		published("Doll cohort multiple, post-level year "+string(rune('1'+y)), multiples(co, 5)[y], want, 4)
	}

	// The published level term illustration.
	p := projectTerm(t, artPolicy, artBasis(t, 65, assumptions.PerThousandExFee, assumptions.ModalFactors{}), 180)
	published("level term illustration year-11 premium", premiumPerPolicy(&p.Flows, 120), 764.00, 2)
	published("level term illustration jump, per 1,000 excluding the fee", p.Summary.PLTJumpRatio, 9.32, 2)
	g := projectTerm(t, artPolicy, artBasis(t, 65, assumptions.GrossAnnual, assumptions.ModalFactors{}), 180)
	published("level term illustration jump, gross annual", g.Summary.PLTJumpRatio, 5.4571, 4)

	// The 2014 study's T10 duration-10 points, as a shock lapse table.
	tbl := assumptions.JumpTable{{Ratio: 1.5, Rate: 0.166}, {Ratio: 2.5, Rate: 0.306}}
	shock := &assumptions.ShockLapse{Table: tbl, Basis: assumptions.ShockTotalYear}
	published("2014 study, jump 1.5", shock.Rate(1.5), 0.166, 3)
	published("2014 study, jump 2.5", shock.Rate(2.5), 0.306, 3)
}
