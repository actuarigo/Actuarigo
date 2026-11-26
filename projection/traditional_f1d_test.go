package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// SPEC_F1d part 1 (audit nf-01): under lapse.on_due_date: before_premium,
// a premium month's lapses are paid the cash value at the start of the
// month. A pct_of_face share held for the policy year (no interpolate) is
// the year's share at the start of its first month too, so a lapse in the
// anniversary month is paid the new year's share: face 100,000 × 20% =
// 20,000 in policy month 13, × 30% = 30,000 in month 25.
func TestAuditBeforePremiumAnniversaryShare(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.LapseBeforePremium = true
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 48})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.10, 0.20, 0.30}}}); err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "s", IssueAge: 40, Face: 100000, PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 1500}
	c := project(t, e, mp).Flows
	for _, m := range []int{12, 24} {
		got := c.Surrenders[m] / c.Lapses[m]
		want := []float64{10000, 20000, 30000}[m/12]
		if !near(got, want, 1e-9) {
			t.Errorf("policy month %d (a premium month, before_premium): lapse paid %v per policy, want %v (the new year's share)", m+1, got, want)
		}
	}
}

// The audit's second repro of nf-01 (trad-03), the same policy.
func TestAuditBeforePremiumStepAtAnniversary(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.LapseBeforePremium = true
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 48})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.10, 0.20, 0.30}}}); err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "s", IssueAge: 40, Face: 100000, PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 1500}
	c := project(t, e, mp).Flows
	for _, m := range []int{12, 24} {
		got := c.Surrenders[m] / c.Lapses[m]
		want := []float64{10000, 20000, 30000}[m/12]
		if !near(got, want, 1e-9) {
			t.Errorf("policy month %d (premium due %v): lapse value %v, want the new year's %v", m+1, c.PremiumDue[m], got, want)
		}
	}
}

// Under before_premium, the net cash value that buys extended term in an
// anniversary premium month is the new year's too. Whole life, face 1,000,
// shares 10%/20%/30% by policy year, a unit of term costing 2⁻¹⁰ a month.
// The lapses of policy month 13 (premium due) buy from month k = 12 with
// 20% of the face: 0.2 ÷ 2⁻¹⁰ = 204.8, so 204 months, to policy month 216,
// expiring at projection month 215. With year 1's 10% they bought 102
// months, to month 114, and nothing expired at month 215 (month 14's
// lapses, at the month-end's 20%, buy to month 13 + 204 = 217).
func TestBeforePremiumETIAnniversaryShare(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.PaidUpLapseByPolicyYear = assumptions.Flat([]float64{0.0})
	b.ETIElection = assumptions.Flat(1.0)
	b.ETIMortalityScalar = assumptions.Flat(1.0)
	b.LapseBeforePremium = true
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 400})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(etiNF{eti: linearETI{perMonth: 0.0009765625, end: 4000}})
	if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.10, 0.20, 0.30}}}); err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "eti", IssueAge: 40, Face: 1000, PolicyCount: 10, PremiumMode: Annual, PayYears: 20, ModalPremium: 30}
	c := project(t, e, mp).Flows
	if c.ETI == nil || c.ETI.Elections[12] <= 0 {
		t.Fatal("no ETI elections in policy month 13")
	}
	for m, want := range map[int]bool{113: true, 114: false, 214: false, 215: true, 216: false, 217: true} {
		if got := c.ETI.Expiries[m] > 0; got != want {
			t.Errorf("month %d: ETI expiries %v, want some %v", m, c.ETI.Expiries[m], want)
		}
	}
}

// SPEC_F1d part 2 (audit trad-01): the death benefit at the start of the
// month, before its premium (DeathBenefitBOM), of a return of premium paid
// on death is the premiums accumulated to the start of the month. In a
// month with no premium due, the mid-month amount is that grown half a
// month: BOM = ROPAmount ÷ 1.12^(1/24). Month 5: 526.657490 ÷ 1.12^(1/24) =
// 524.176460 (the engine gave 519.249410, one month of interest short:
// 524.176460 ÷ 1.12^(1/12)); month 30: 1,794.016070 ÷ 1.12^(1/24) =
// 1,785.564645.
func TestAuditROPDeathBenefitBOM(t *testing.T) {
	mp := ModelPoint{ID: "rop", IssueAge: 40, Face: 1000, PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 500,
		Traditional: TraditionalTerms{ROP: true, ROPYears: 20, ROPInterest: 0.12, ROPPaidOn: ROPOnDeath}}
	r := projectROP(t, mp, ProductPreneed)
	c := r.Flows
	g := math.Pow(1.12, 1.0/12)
	for _, m := range []int{5, 30} {
		want := c.ROPAmount[m] / math.Sqrt(g)
		got := c.DeathBenefitBOM[m]
		if math.Abs(got-want) > 0.005 && math.Abs(got-want)/want > 1e-6 {
			t.Errorf("month %d: DeathBenefitBOM %.6f, want %.6f (rop to the start of the month)", m, got, want)
		}
	}
	for m, want := range map[int]float64{5: 524.176460, 30: 1785.564645} {
		if got := c.DeathBenefitBOM[m]; math.Abs(got-want) > 5e-6 {
			t.Errorf("month %d: DeathBenefitBOM %.6f, want %.6f", m, got, want)
		}
	}
}

// A YRT treaty's net amount at risk on a return of premium on death reads
// the corrected start-of-month death benefit: 75% of the death benefit
// (nar_basis: death_benefit). In month 5, no premium due and the ROP above
// the face of 1,000: 0.75 × 524.176460 = 393.132345 per policy in force.
func TestROPDeathBenefitBOMYRTNAR(t *testing.T) {
	e := treatyEngine(t, ropBasis(t), ProductPreneed, 300, quotaYRT(t, 0.75, reinsurance.NARDeathBenefit))
	mp := ModelPoint{ID: "rop", IssueAge: 40, Face: 1000, PolicyCount: 100, PremiumMode: Annual, PayYears: 20, ModalPremium: 500,
		Traditional: TraditionalTerms{ROP: true, ROPYears: 20, ROPInterest: 0.12, ROPPaidOn: ROPOnDeath}}
	r := project(t, e, mp)
	f, c := r.Flows, r.Flows.Ceded[0]
	if got, want := c.NAR[5]/f.InForce[5], 0.75*524.176460; math.Abs(got-want) > 5e-6 {
		t.Errorf("month 5: ceded NAR per policy %.6f, want %.6f", got, want)
	}
	for m := 0; m < 240; m++ {
		if want := f.InForce[m] * 0.75 * f.DeathBenefitBOM[m]; !relNear(c.NAR[m], want, 1e-12) {
			t.Fatalf("month %d: NAR %v, want %v", m, c.NAR[m], want)
		}
	}
}
