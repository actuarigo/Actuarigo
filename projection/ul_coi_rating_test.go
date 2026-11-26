package projection

import (
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// coi.rating: a rated policy's COI is rated on the current and the
// guaranteed table alike, so a guaranteed table equal to the current one
// never caps it (month 1: twice the unrated COI, on the same net amount at
// risk, the face). coi.scalar stays the current scale only: the same
// scalar of 2 is capped back to the unrated maximum.
func TestULCOIRatingReachesTheMaximum(t *testing.T) {
	mp := ulPoint(0, 0) // a new sale: the net amount at risk in month 1 is the face
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.GuaranteedCOITable = assumptions.Flat(coiTableTimes(t, 1, 1))
	base := projectUL(t, mp, b, 24)

	rated := *b
	ul := *b.UniversalLife
	ul.COIRating = assumptions.Flat(2.0)
	rated.UniversalLife = &ul
	r := projectUL(t, mp, &rated, 24)
	if want := 2 * base.Flows.COICharges[0]; !relNear(r.Flows.COICharges[0], want, 1e-12) {
		t.Fatalf("rated month 1 COI %v, want %v (twice %v)", r.Flows.COICharges[0], want, base.Flows.COICharges[0])
	}
	if !relNear(r.Flows.Caps.COI[0], r.Flows.COICharges[0], 1e-12) || r.Flows.Caps.CappedInForce[0] != 0 || r.Summary.Capped != nil {
		t.Fatalf("rated: guaranteed COI %v, capped %v, tally %+v; want the rated maximum, never capped", r.Flows.Caps.COI[0], r.Flows.Caps.CappedInForce[0], r.Summary.Capped)
	}

	scaled := *b
	ul = *b.UniversalLife
	ul.COIScalar = assumptions.Flat(2.0)
	scaled.UniversalLife = &ul
	s := projectUL(t, mp, &scaled, 24)
	if s.Flows.COICharges[0] != base.Flows.COICharges[0] || s.Flows.Caps.CappedInForce[0] != s.Flows.InForce[0] {
		t.Fatalf("scalar 2: COI %v, want the unrated maximum %v, capped", s.Flows.COICharges[0], base.Flows.COICharges[0])
	}
}

// coi.flat_extra: 5 per 1,000 of net amount at risk a year adds 5 / 1,000
// / 12 × the net amount at risk to the month's COI, on an annual table and
// on a monthly one (a twelfth of it) alike.
func TestULCOIFlatExtra(t *testing.T) {
	mp := ulPoint(0, 0)
	mp.PolicyCount = 1 // the net amount at risk is per policy
	for _, monthly := range []bool{false, true} {
		b := ulTestBasis(t, 0, 0)
		if monthly { // the same rates, stated monthly
			b.UniversalLife.COITable = assumptions.Flat(coiTableTimes(t, 1, 12))
			b.UniversalLife.COIRateBasis = assumptions.COIMonthlyPer1000
		}
		base := projectUL(t, mp, b, 12)
		b.UniversalLife.COIFlatExtra = assumptions.Flat(5.0)
		r := projectUL(t, mp, b, 12)
		nar := base.Flows.NetAmountAtRisk[0]
		if got, want := r.Flows.COICharges[0]-base.Flows.COICharges[0], nar*5/1000/12; !relNear(got, want, 1e-9) {
			t.Errorf("monthly table %v: the flat extra added %v, want %v", monthly, got, want)
		}
	}
}

// No rating and no flat extra (the keys left out, or at 1 and 0): every
// column is the same, bit for bit.
func TestULCOIRatingAbsentIsByteIdentical(t *testing.T) {
	b := capTestBasis(t, 0.002, 0.03, 0.9)
	keyed := *b
	ul := *b.UniversalLife
	ul.COIRating, ul.COIFlatExtra = assumptions.Flat(1.0), assumptions.Flat(0.0)
	keyed.UniversalLife = &ul
	for _, mp := range []ModelPoint{ulPoint(0, 0), ulPoint(30, 9000)} {
		a, k := projectUL(t, mp, b, 240), projectUL(t, mp, &keyed, 240)
		sameColumns(t, &a.Flows, &k.Flows)
		if !reflect.DeepEqual(a.Flows.Caps, k.Flows.Caps) || !reflect.DeepEqual(a.Summary.Capped, k.Summary.Capped) {
			t.Fatal("rating 1 and flat extra 0 moved a guaranteed maximum column or the tally")
		}
	}
}

// The shadow account COI takes the policy's rating and flat extra: by
// attained age as rate × rating + flat extra, and from a COI table as the
// policy's is (its own scalar and additive, then the rating and the flat
// extra). Month 1 of a new sale, before any exit, equals a basis whose
// shadow rates are rated by hand.
func TestULShadowCOIRated(t *testing.T) {
	const rating, flat = 2.0, 5.0
	coi := make([]float64, 121)
	byHand := make([]float64, len(coi))
	for i := range coi {
		coi[i] = 0.5 + float64(i)/200
		byHand[i] = coi[i]*rating + flat
	}
	mp := ulPoint(0, 0)
	mp.PolicyCount = 1
	shadowCOI := func(b *assumptions.Basis) float64 {
		r := projectUL(t, mp, b, 12)
		g := sgGuarantee(r.Flows.SG, "sg")
		if g == nil {
			t.Fatal("no shadow account columns")
		}
		return g.ShadowCOI[0]
	}

	rated := sgBasis(t, 0, 0, sgShadow("sg", 0.03, 5, coi))
	rated.UniversalLife.COIRating, rated.UniversalLife.COIFlatExtra = assumptions.Flat(rating), assumptions.Flat(flat)
	hand := sgBasis(t, 0, 0, sgShadow("sg", 0.03, 5, byHand))
	unrated := sgBasis(t, 0, 0, sgShadow("sg", 0.03, 5, coi))
	if got, want := shadowCOI(rated), shadowCOI(hand); got == 0 || !relNear(got, want, 1e-12) {
		t.Fatalf("by attained age: rated shadow COI %v, want %v", got, want)
	}
	if shadowCOI(unrated) >= shadowCOI(rated) {
		t.Fatal("the rating should raise the shadow COI")
	}

	table := func(g assumptions.SecondaryGuarantee, k, additive float64) assumptions.SecondaryGuarantee {
		g.HasCOITable, g.COITable = true, assumptions.Flat(coiTableTimes(t, k, 1))
		g.COIScalar, g.COIAdditive = assumptions.Flat(1.0), assumptions.Flat(additive)
		return g
	}
	rated = sgBasis(t, 0, 0, table(sgShadow("sg", 0.03, 5, nil), 1, 0))
	rated.UniversalLife.COIRating, rated.UniversalLife.COIFlatExtra = assumptions.Flat(rating), assumptions.Flat(flat)
	hand = sgBasis(t, 0, 0, table(sgShadow("sg", 0.03, 5, nil), rating, flat/1000)) // 2q + 5 per 1,000
	if got, want := shadowCOI(rated), shadowCOI(hand); got == 0 || !relNear(got, want, 1e-12) {
		t.Fatalf("from a table: rated shadow COI %v, want %v", got, want)
	}
}

// capTally is the charges r's run warning names (CapChargeName).
func capTally(r Result) []string {
	var out []string
	if r.Summary.Capped == nil {
		return nil
	}
	for k, c := range r.Summary.Capped.Charges {
		if c.Cells > 0 {
			out = append(out, CapChargeName(k))
		}
	}
	return out
}

// The charge-cut test, each part on its own (the review's cases): a load
// cut is flagged even with headroom on the charge per premium, and the
// charge per premium's cut with headroom on the load; a single maximum on a
// split load caps and tests each part; only the parts cut are named.
func TestULChargeCutPerPart(t *testing.T) {
	for _, c := range []struct {
		name    string
		premium float64
		set     func(ul *assumptions.UniversalLife)
		load    float64 // the load taken in month 1, per policy
		max     float64 // front_end_loads_guaranteed in month 1, per policy
		named   []string
	}{
		{"B2 load cut, headroom on the charge per premium", 2000, func(ul *assumptions.UniversalLife) {
			ul.PremiumLoad, ul.Guaranteed.PremiumLoad = assumptions.Flat([]float64{0.06}), assumptions.Flat([]float64{0.05})
			ul.PerPremiumCharge, ul.Guaranteed.PerPremiumCharge = assumptions.Flat(0.0), assumptions.Flat(100.0)
		}, 100, 200, []string{"premium load"}},
		{"charge per premium cut, headroom on the load", 2000, func(ul *assumptions.UniversalLife) {
			ul.PremiumLoad, ul.Guaranteed.PremiumLoad = assumptions.Flat([]float64{0.05}), assumptions.Flat([]float64{0.10})
			ul.PerPremiumCharge, ul.Guaranteed.PerPremiumCharge = assumptions.Flat(20.0), assumptions.Flat(10.0)
		}, 110, 210, []string{"per premium charge"}},
		{"B3 single maximum on a split load", 4000, func(ul *assumptions.UniversalLife) {
			ul.HasLoadSplit, ul.PremiumLoad = true, assumptions.Flat([]float64{})
			ul.PremiumLoadUpToTarget, ul.PremiumLoadExcess = assumptions.Flat([]float64{0.10}), assumptions.Flat([]float64{0.02})
			ul.Guaranteed.PremiumLoad = assumptions.Flat([]float64{0.08})
		}, 2000*0.08 + 2000*0.02, 2000*0.08 + 2000*0.08, []string{"premium load"}},
		{"B4 only the load cut", 2000, func(ul *assumptions.UniversalLife) {
			ul.PremiumLoad, ul.Guaranteed.PremiumLoad = assumptions.Flat([]float64{0.06}), assumptions.Flat([]float64{0.05})
			ul.PerPremiumCharge, ul.Guaranteed.PerPremiumCharge = assumptions.Flat(10.0), assumptions.Flat(50.0)
		}, 110, 150, []string{"premium load"}},
		{"nothing cut", 2000, func(ul *assumptions.UniversalLife) {
			ul.PremiumLoad, ul.Guaranteed.PremiumLoad = assumptions.Flat([]float64{0.05}), assumptions.Flat([]float64{0.06})
			ul.PerPremiumCharge, ul.Guaranteed.PerPremiumCharge = assumptions.Flat(10.0), assumptions.Flat(10.0)
		}, 110, 130, nil},
	} {
		b := ulTestBasis(t, 0, 0)
		c.set(b.UniversalLife)
		mp := ulPoint(0, 0)
		mp.PolicyCount, mp.ModalPremium = 1, c.premium
		mp.UniversalLife.TargetPremium = 2000
		r := projectUL(t, mp, b, 12)
		f := &r.Flows
		if !near(f.FrontEndLoads[0], c.load, 1e-9) || !near(f.Caps.FrontEndLoads[0], c.max, 1e-9) {
			t.Errorf("%s: load %v (want %v), guaranteed %v (want %v)", c.name, f.FrontEndLoads[0], c.load, f.Caps.FrontEndLoads[0], c.max)
		}
		if capped := f.Caps.CappedInForce[0] != 0; capped != (c.named != nil) {
			t.Errorf("%s: charges_capped %v, want %v", c.name, capped, c.named != nil)
		}
		if got := capTally(r); !reflect.DeepEqual(got, c.named) {
			t.Errorf("%s: the warning names %q, want %q", c.name, got, c.named)
		}
	}
}

// A record issued at or above the premium stop age is refused, naming
// both; one issued below it projects.
func TestULIssueAgeAtPremiumStopAge(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PremiumStopAge = assumptions.Flat(45.0)
	_, err := Project(ulPoint(0, 0), b, Config{Product: ProductUL, HorizonMonths: 12})
	if err == nil || !strings.Contains(err.Error(), "issue age 45 is at or above universal_life.premium_stop_age 45") {
		t.Fatalf("issue age 45 at a stop age of 45: %v", err)
	}
	b.UniversalLife.PremiumStopAge = assumptions.Flat(46.0)
	projectUL(t, ulPoint(0, 0), b, 12)
}
