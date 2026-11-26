package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// The figures of SPEC_30e, by hand: a YRT excess of retention given no
// retention_basis holds the retention constant on a death benefit that can
// differ from the face, so the ceded NAR per policy is the death benefit at
// the start of the month less the retention.

// cededNARPerPolicy is treaty k's ceded NAR per policy in month m.
func cededNARPerPolicy(r Result, k, m int) float64 {
	return r.Flows.Ceded[k].NAR[m] / r.Flows.InForce[m]
}

// ISWL_SINGLE_F60's record (face 5,000,000, increased SA 60,000, fund
// 4,600,000, fund factor 1, option A), YRT above 4,000,000 on the death
// benefit: constant by default, 5,060,000 − 4,000,000 = 1,060,000 ceded in
// month 1, and the death benefit less the retention every month; given
// proportional, the share is fixed on the face with the increased SA.
func TestYRTRetentionISWL(t *testing.T) {
	mp := iswlPoint(88, 4600000)
	mp.ID, mp.IssueAge, mp.Sex, mp.Face, mp.PolicyCount = "ISWL_SINGLE_F60", 60, assumptions.Female, 5000000, 20
	mp.PremiumMode, mp.PayYears, mp.ModalPremium = Single, 1, 4000000
	mp.ISWL = ISWLTerms{GuaranteedFund: ptr(4550000), IncreasedFace: 60000}
	b := iswlTestBasis(t, 0.005, 0.02, 0.04)
	const R = 4000000
	r := project(t, treatyEngine(t, b, ProductISWL, 240, yrt(t, "y", R, reinsurance.NARDeathBenefit, 0)), mp)
	f := r.Flows
	if got := cededNARPerPolicy(r, 0, 0); !near(got, 1060000, 1e-6) || !near(f.DeathBenefitBOM[0], 5060000, 1e-6) {
		t.Fatalf("month 1: ceded NAR per policy %v, death benefit at the start %v; want 1,060,000 on 5,060,000", got, f.DeathBenefitBOM[0])
	}
	grew := false
	for m := range f.InForce {
		if f.InForce[m] == 0 {
			continue
		}
		if want := math.Max(0, f.DeathBenefitBOM[m]-R); !near(cededNARPerPolicy(r, 0, m), want, 1e-6) {
			t.Fatalf("month %d: ceded NAR per policy %v, want %v", m+1, cededNARPerPolicy(r, 0, m), want)
		}
		grew = grew || f.DeathBenefitBOM[m] > 5060000+1
	}
	if !grew {
		t.Fatal("the increased SA never grew: the test shows nothing")
	}
	y := yrt(t, "y", R, reinsurance.NARDeathBenefit, 0)
	y.RetentionBasis, y.RetentionBasisSet = reinsurance.RetentionProportional, true
	p := project(t, treatyEngine(t, b, ProductISWL, 240, y), mp)
	for m := range p.Flows.InForce {
		if share := p.Flows.Ceded[0].Share[m]; share != 1060000.0/5060000 {
			t.Fatalf("proportional month %d: share %v, want 1,060,000 / 5,060,000", m+1, share)
		}
	}
}

// Graded term, face 600,000 with a third paid in year 1, YRT above
// 150,000: 200,000 − 150,000 = 50,000 ceded (a share fixed on the face
// would cede 0.75 × 200,000).
func TestYRTRetentionGraded(t *testing.T) {
	mp := ModelPoint{ID: "graded", IssueAge: 50, Face: 600000, PolicyCount: 10, PremiumMode: Annual, PayYears: 10, ModalPremium: 3000}
	mp.Traditional.CoverageYears, mp.Traditional.Graded, mp.Traditional.GradedPcts = 10, true, []float64{1.0 / 3, 2.0 / 3}
	r := project(t, treatyEngine(t, wlBasis(t), ProductTerm, 36, yrt(t, "y", 150000, reinsurance.NARDeathBenefit, 0)), mp)
	for m, want := range map[int]float64{0: 50000, 12: 250000, 24: 450000} {
		if got := cededNARPerPolicy(r, 0, m); !near(got, want, 1e-6) {
			t.Errorf("month %d: ceded NAR per policy %v, want %v", m+1, got, want)
		}
	}
}

// Return of premium on death, face 100,000, premiums accumulated to
// 174,000 at the start of the month, retention 150,000: 24,000 ceded (a
// share fixed on the face below the retention cedes nothing).
func TestYRTRetentionROPOnDeath(t *testing.T) {
	mp := ModelPoint{ID: "rop", IssueAge: 50, Face: 100000, PolicyCount: 10, PremiumMode: Annual, PayYears: 20, ModalPremium: 17400, DurationMonths: 120}
	mp.Traditional.ROP, mp.Traditional.ROPYears = true, 20
	r := project(t, treatyEngine(t, wlBasis(t), ProductPreneed, 24, yrt(t, "y", 150000, reinsurance.NARDeathBenefit, 0)), mp)
	if got := cededNARPerPolicy(r, 0, 0); !near(r.Flows.DeathBenefitBOM[0], 174000, 1e-6) || !near(got, 24000, 1e-6) {
		t.Fatalf("month 1: death benefit at the start %v, ceded NAR per policy %v; want 24,000 on 174,000", r.Flows.DeathBenefitBOM[0], got)
	}
}

// Coinsurance 40% on whole life with an accelerated CI rider cedes 40% of
// the living rider claims, in the flows, the PVs and the net effect; YRT
// (on the NAR the coinsurance leaves) cedes none.
func TestCoinsuranceCedesRiderClaims(t *testing.T) {
	b := basisWithRiders(endowBasis(t, "liability_assumptions_wl.yaml"), ciRider(t, "0.01", true, false))
	mp := riderCells(t, ProductWholeLife, "modelpoints_riders_wl.csv")[0]
	mp = attach(mp, "CI", ptr(0.5), nil)
	q := retainedYRT(yrt(t, "y", 0, reinsurance.NARDeathBenefit, 0))
	q.ExcessOfRetention, q.QuotaShare = nil, assumptions.Flat(0.5)
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 240, ValuationDate: endowValDate})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("c", 0.4), q}, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	r := project(t, e, mp)
	f, c, y := r.Flows, r.Flows.Ceded[0], r.Flows.Ceded[1]
	claims := 0.0
	for m := range f.InForce {
		claims += f.Riders.Claims[m]
		if c.RiderClaims[m] != 0.4*f.Riders.Claims[m] || y.RiderClaims[m] != 0 {
			t.Fatalf("month %d: ceded rider claims %v (coinsurance), %v (YRT), gross %v", m+1, c.RiderClaims[m], y.RiderClaims[m], f.Riders.Claims[m])
		}
		effect := -c.Premiums[m] + c.Allowances[m] + c.DeathBenefits[m] + c.Surrenders[m] + c.AnnuityPayments[m] + c.Annuitizations[m] + c.RiderClaims[m] -
			c.YRTPremiums[m] + c.ModcoAdjustment[m] + c.Settlement(m)
		if !near(c.NetEffect(m), effect, 1e-9) {
			t.Fatalf("month %d: net effect %v, want %v", m+1, c.NetEffect(m), effect)
		}
	}
	pv := r.PV
	if claims == 0 || pv.RiderClaims == 0 {
		t.Fatal("no rider claims: the test shows nothing")
	}
	if !near(pv.Ceded.RiderClaims, 0.4*pv.RiderClaims, 1e-9) || !near(pv.Net().RiderClaims, 0.6*pv.RiderClaims, 1e-9) {
		t.Errorf("PV rider claims %v, ceded %v, net %v", pv.RiderClaims, pv.Ceded.RiderClaims, pv.Net().RiderClaims)
	}
}

// avReserves is a reserve basis holding the account value (the
// account_value method's, which projection tests cannot import).
type avReserves struct{}

func (avReserves) Name() string { return "av" }
func (avReserves) PolicyReserves(s *Summary, cf *CashFlows) (float64, error) {
	copy(cf.Reserves, cf.AccountValue)
	return s.ModelPoint.PolicyCount * s.ModelPoint.AccountValue.Value, nil
}

// UL option B, face 250,000, no charges or surrender charges, the account
// value reserve, YRT on all of it: on each basis that deducts a value at
// the start of the month the ceded NAR per policy is the face, 250,000,
// every month, premium months included (the death benefit is the start of
// the month's too).
func TestYRTNAROptionBAtStart(t *testing.T) {
	b := ulTestBasis(t, 0.005, 0.03)
	u := b.UniversalLife
	u.COIScalar, u.PremiumLoad, u.PolicyFeeMonthly = assumptions.Flat(0.0), assumptions.Flat([]float64{}), assumptions.Flat(0.0)
	u.Per1000FaceMonthly, u.SurrenderCharge = assumptions.Flat([]float64{}), assumptions.Flat(zeroSCTable(t))
	u.Corridor = assumptions.Corridor{Kind: assumptions.CorridorNone}
	mp := ulPoint(24, 8000)
	mp.Face, mp.UniversalLife.DBOption = 250000, DBIncreasing
	for _, nar := range []reinsurance.NARBasis{reinsurance.NARLessCashValue, reinsurance.NARLessAccountValue, reinsurance.NARLessReserve} {
		y := yrt(t, "y", 0, nar, 0)
		y.ExcessOfRetention, y.QuotaShare = nil, assumptions.Flat(1.0)
		e := treatyEngine(t, b, ProductUL, 120, y)
		e.SetReserveBasis(avReserves{})
		r := project(t, e, mp)
		premiums := 0
		for m := range r.Flows.InForce {
			if got := cededNARPerPolicy(r, 0, m); !near(got, 250000, 1e-6) {
				t.Fatalf("%s month %d: ceded NAR per policy %v, want 250,000", nar, m+1, got)
			}
			if r.Flows.Premiums[m] > 0 {
				premiums++
			}
		}
		if premiums == 0 {
			t.Fatalf("%s: no premium month", nar)
		}
	}
}
