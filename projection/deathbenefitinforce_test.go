package projection

import (
	"context"
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TestDBInForceParts: the death benefit in force is every death benefit a
// record's contracts pay on death, at the start of each month, by hand on
// a record's columns. Two months, the base's death benefit on death in the
// month 1,000 a policy (990 at the start, before the month's premium: not
// the one counted):
//
//	base:      10 × 1,000 = 10,000            8 × 1,000 = 8,000
//	ETI:       50,000 (amount in force)       49,000
//	CI residual (25% accelerated): 0          2 × (1 − 0.25) × 1,000 = 1,500
//	term rider 25,000: 10 × 25,000 = 250,000  8 × 25,000 = 200,000
//	ADB 10,000:        10 × 10,000 = 100,000  8 × 10,000 = 80,000
//	claim cost rider (a living claim): nothing
//	total:     410,000                        338,500
//
// Under a limited death benefit paying half the face to policy month 24, an
// ETI group's amount counts at its share in the period, as its death
// benefits are paid: the record at policy month 23 at the start, its ETI
// amount 50,000 counts 25,000 in month 0 (policy month 24) and 49,000 in
// full in month 1 (policy month 25): 10,000 + 25,000 = 35,000 and 8,000 +
// 49,000 = 57,000.
func TestDBInForceParts(t *testing.T) {
	rider := func(kind assumptions.RiderKind, amount float64) attachedRider {
		return attachedRider{PolicyRider: &assumptions.PolicyRider{Rider: &assumptions.Rider{Kind: kind}}, amount: amount}
	}
	cols := func(kind assumptions.RiderKind) RiderColumns {
		return RiderColumns{Kind: kind, InForce: []float64{10, 8}}
	}
	cf := &CashFlows{InForce: []float64{10, 8}, DeathBenefit: []float64{1000, 1000}, DeathBenefitBOM: []float64{990, 990},
		ETI: &ETIFlows{AmountInForce: []float64{50000, 49000}},
		Riders: &RiderFlows{ResidualInForce: []float64{0, 2},
			policy: &riderPolicy{ci: &attachedRider{amount: 0.25},
				riders: []attachedRider{rider(assumptions.RiderTerm, 25000), rider(assumptions.RiderAccidentalDeath, 10000), rider(assumptions.RiderClaimCost, 5)}},
			ByRider: []RiderColumns{cols(assumptions.RiderTerm), cols(assumptions.RiderAccidentalDeath), cols(assumptions.RiderClaimCost)}}}
	e := &Engine{}
	a := NewAggregate(2)
	if err := e.addDBInForce(a, cf, &ModelPoint{}); err != nil {
		t.Fatal(err)
	}
	for m, want := range []float64{410000, 338500} {
		if got, _ := a.DeathBenefitInForceAt(m); math.Abs(got-want) > 1e-9 {
			t.Errorf("month %d: death benefit in force %v, want %v", m, got, want)
		}
	}

	limited := &CashFlows{InForce: []float64{10, 8}, DeathBenefit: []float64{1000, 1000},
		ETI:   &ETIFlows{AmountInForce: []float64{50000, 49000}},
		steps: &tradSteps{limit: &limitStep{l: &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 24, FaceShare: 0.5}}}}}}
	b := NewAggregate(2)
	if err := e.addDBInForce(b, limited, &ModelPoint{DurationMonths: 23}); err != nil {
		t.Fatal(err)
	}
	for m, want := range []float64{35000, 57000} {
		if got, _ := b.DeathBenefitInForceAt(m); math.Abs(got-want) > 1e-9 {
			t.Errorf("limited, month %d: death benefit in force %v, want %v", m, got, want)
		}
	}
}

// TestDBInForceRecordOnETI: a record already on extended term at the
// valuation date has cover with no base policy in force: 10 policies of
// 50,000 each, 10 × 50,000 = 500,000 at the start of month 0, and each
// month after its groups' amount in force.
func TestDBInForceRecordOnETI(t *testing.T) {
	nf := etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0009765625, endow: 0.5, end: 4000}}
	e := etiEngine(t, 0.5, 1, nf)
	e.SetDeathBenefitInForce(true)
	mp := etiPolicyMP
	mp.DurationMonths = 60
	mp.Traditional.ETI = &ETIStatus{Amount: 50000, ExpiryMonth: mp.DurationMonths + 120}
	res, err := e.Run(context.Background(), NewSliceSource([]ModelPoint{mp}), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	a := res.Groups[TotalGroup]
	if got, _ := a.DeathBenefitInForceAt(0); math.Abs(got-500000) > 1e-6 {
		t.Errorf("month 0: death benefit in force %v, want 500,000", got)
	}
	for m := range 120 {
		got, _ := a.DeathBenefitInForceAt(m)
		want := r.Flows.InForce[m]*r.Flows.DeathBenefit[m] + r.Flows.ETI.AmountInForce[m]
		if math.Abs(got-want) > 1e-6*math.Max(1, want) || want <= 0 {
			t.Fatalf("month %d: death benefit in force %v, want %v", m, got, want)
		}
	}
}

// TestDBInForceRiders: with no deaths and no accidents expected, a whole
// life record of 2 policies of 1,000 with a 25,000 term rider and a 10,000
// ADB still has cover: 2 × (1,000 + 25,000 + 10,000) = 72,000 at the
// start of month 0.
func TestDBInForceRiders(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	term := &assumptions.Rider{Name: "T", Kind: assumptions.RiderTerm, Life: assumptions.LifeInsured}
	adb := &assumptions.Rider{Name: "ADB", Kind: assumptions.RiderAccidentalDeath, ClaimRate: assumptions.Flat(flatRate(t, "0", false))}
	e := engineFor(t, basisWithRiders(b, term, adb), ProductWholeLife)
	e.SetDeathBenefitInForce(true)
	mp := ModelPoint{ID: "riders", IssueAge: 40, Face: 1000, PolicyCount: 2, PremiumMode: Annual, PayYears: 20, ModalPremium: 30}
	mp.Riders = RiderTerms{Attached: []RiderAttachment{{Name: "T", Amount: ptr(25000.0)}, {Name: "ADB", Amount: ptr(10000.0)}}}
	res, err := e.Run(context.Background(), NewSliceSource([]ModelPoint{mp}), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a := res.Groups[TotalGroup]
	if got, _ := a.DeathBenefitInForceAt(0); math.Abs(got-72000) > 1e-6 {
		t.Errorf("month 0: death benefit in force %v, want 72,000", got)
	}
	if a.Deaths[0] != 0 || a.DeathBenefits[0] != 0 {
		t.Fatalf("the record expects deaths (%v) or death benefits (%v)", a.Deaths[0], a.DeathBenefits[0])
	}
}
