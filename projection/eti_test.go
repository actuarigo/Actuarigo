package projection

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
)

// linearETI is a made-up ETI basis: term insurance for n months costs
// perMonth × n per unit, a pure endowment at end costs endow.
type linearETI struct {
	perMonth, endow float64
	end             int
}

func (l linearETI) End() int                 { return l.end }
func (l linearETI) TermNSP(k, n int) float64 { return l.perMonth * float64(min(n, l.end-k)) }
func (l linearETI) EndowmentNSP(int) float64 { return l.endow }

// etiNF gives cash values of cv × policy month, and linearETI's extended term values when asked.
type etiNF struct {
	cv  float64
	eti linearETI
}

func (etiNF) Label() ReserveLabel { return ReserveLabel{Product: "test"} }
func (f etiNF) PolicyValues(mp *ModelPoint, s *NonforfeitureSchedule) error {
	for i := range s.CashValue {
		s.CashValue[i] = f.cv * float64(mp.DurationMonths+i)
	}
	if s.WantETI {
		s.ETI = f.eti
	}
	return nil
}

// etiEngine is whole life on a flat q of 2%, 10% lapses, eti of them
// taking ETI.
func etiEngine(t *testing.T, eti, scalar float64, nf NonforfeitureBasis) *Engine {
	t.Helper()
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	b.PaidUpLapseByPolicyYear = assumptions.Flat([]float64{0.03})
	b.ETIElection = assumptions.Flat(eti)
	b.ETIMortalityScalar = assumptions.Flat(scalar)
	if err := CheckBasis(ProductWholeLife, b); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 400})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(nf)
	return e
}

var etiPolicyMP = ModelPoint{ID: "eti", IssueAge: 40, Face: 1000, PolicyCount: 10, PremiumMode: Annual, PayYears: 20, ModalPremium: 30}

func TestETIMechanics(t *testing.T) {
	// Binary fractions, so that the period has no rounding: a unit of term
	// costs 2⁻¹⁰ a month, and the cash value is 1,000 × 2⁻⁷ × policy month.
	nf := etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0009765625, endow: 0.5, end: 4000}}
	c := project(t, etiEngine(t, 0.5, 1.5, nf), etiPolicyMP).Flows
	if c.ETI == nil {
		t.Fatal("no ETI columns")
	}
	for m := 0; m < 400; m++ {
		// Half the lapses take ETI while premiums are paid: the cash value
		// at month-end, 7.8125 (m+1), buys 8 (m+1) months of cover from
		// policy month m+1, so each month's group expires at policy month
		// 9 (m+1).
		want := 0.0
		if m+1 < 240 {
			want = 0.5 * c.Lapses[m]
		}
		if !near(c.ETI.Elections[m], want, 1e-12) {
			t.Fatalf("month %d: elections %v, want %v", m, c.ETI.Elections[m], want)
		}
		if expiring := c.ETI.Expiries[m] > 0; expiring != ((m+1)%9 == 0 && (m+1)/9 < 240) {
			t.Fatalf("month %d: expiries %v", m, c.ETI.Expiries[m])
		}
		// Conservation: the ETI death benefits are amount × ETI deaths.
		base := c.Deaths[m] * c.DeathBenefit[m]
		if got := c.DeathBenefits[m] - base; !near(got, 1000*c.ETI.Deaths[m], 1e-7) {
			t.Fatalf("month %d: ETI death benefits %v, amount × deaths %v", m, got, 1000*c.ETI.Deaths[m])
		}
		if !near(c.ETI.AmountInForce[m], 1000*c.ETI.InForce[m], 1e-7) {
			t.Fatalf("month %d: amount in force %v, in force %v", m, c.ETI.AmountInForce[m], c.ETI.InForce[m])
		}
		// ETI deaths at 1.5 × the annual q, made monthly.
		if q := assumptions.Monthly(0.03); c.ETI.InForce[m] > 0 && !near(c.ETI.Deaths[m]/c.ETI.InForce[m], q, 1e-12) {
			t.Fatalf("month %d: ETI q %v, want %v", m, c.ETI.Deaths[m]/c.ETI.InForce[m], q)
		}
	}
	// The ETI electors take no cash: against no ETI, the surrenders paid in
	// month 0 fall by their cash value (no ETI policy surrenders yet).
	c0 := project(t, etiEngine(t, 0, 1.5, nf), etiPolicyMP).Flows
	cvTau := 0.5*0 + 0.5*7.8125
	if got, want := c0.Surrenders[0]-c.Surrenders[0], c.ETI.Elections[0]*cvTau; !near(got, want, 1e-9) {
		t.Fatalf("month 0: surrenders fall by %v, want %v", got, want)
	}
	if c0.ETI != nil {
		t.Fatal("ETI columns without ETI elections")
	}
}

// A cash value of more than the term to the end of the values buys cover to
// the end and a pure endowment with the excess, paid then as Maturities.
func TestETIPureEndowment(t *testing.T) {
	nf := etiNF{cv: 100, eti: linearETI{perMonth: 0.001, endow: 0.5, end: 60}}
	c := project(t, etiEngine(t, 0.8, 1, nf), etiPolicyMP).Flows
	// The month-0 group: value 0.1 per unit, term to month 60 costs 0.059,
	// so it buys a pure endowment of (0.1 − 0.059) / 0.5 × 1000 = 82 a policy.
	if c.Maturities[59] <= 0 || c.ETI.Expiries[59] <= 0 {
		t.Fatalf("at the end: maturities %v, expiries %v", c.Maturities[59], c.ETI.Expiries[59])
	}
	for m := range 400 {
		if m != 59 && c.Maturities[m] != 0 {
			t.Fatalf("maturities in month %d: %v", m, c.Maturities[m])
		}
		if m >= 60 && c.ETI.InForce[m] != 0 {
			t.Fatalf("ETI in force after the end, month %d", m)
		}
	}
}

// With no cash value, ETI buys nothing: the projection is the one without.
func TestETIZeroCashValue(t *testing.T) {
	nf := etiNF{cv: 0, eti: linearETI{perMonth: 0.001, end: 720}}
	c, c0 := project(t, etiEngine(t, 0.5, 1, nf), etiPolicyMP), project(t, etiEngine(t, 0, 1, nf), etiPolicyMP)
	sameFlows(t, "zero cash value", c.Flows, c0.Flows)
	if c.PV != c0.PV {
		t.Fatalf("PVs %+v vs %+v", c.PV, c0.PV)
	}
	for m := range 400 {
		if c.Flows.ETI.Elections[m] != 0 {
			t.Fatalf("month %d: elections %v", m, c.Flows.ETI.Elections[m])
		}
	}
}

func TestETIErrors(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.ETIElection = assumptions.Flat(1.0)
	if err := CheckBasis(ProductEndowment, b); err == nil || !strings.Contains(err.Error(), "eti_election") {
		t.Fatalf("endowment: err %v", err)
	}
	// No nonforfeiture basis: no extended term values.
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Project(etiPolicyMP); err == nil || !strings.Contains(err.Error(), "extended term") {
		t.Fatalf("no nonforfeiture basis: err %v", err)
	}
}

// On a decreasing face the ETI death benefit follows the face pattern from
// the lapse: with eti_amount face (and no loans), every ETI policy's amount
// is the face then, never the face at its lapse.
func TestETIFollowsTheFacePattern(t *testing.T) {
	nf := etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0009765625, endow: 0.5, end: 4000}}
	e := etiEngine(t, 0.5, 1, nf)
	mp := etiPolicyMP
	mp.Traditional.FacePattern = &FacePattern{ByPolicyYear: []float64{1, 0.9, 0.8, 0.7, 0.6, 0.5}}
	c := project(t, e, mp).Flows
	seen := false
	for m := range 400 {
		if !near(c.ETI.AmountInForce[m], c.ETI.InForce[m]*c.Face[m], 1e-9) {
			t.Fatalf("month %d: amount in force %v, want %v policies × the face %v", m, c.ETI.AmountInForce[m], c.ETI.InForce[m], c.Face[m])
		}
		base := c.Deaths[m] * c.DeathBenefit[m]
		if got := c.DeathBenefits[m] - base; !near(got, c.ETI.Deaths[m]*c.Face[m], 1e-9) {
			t.Fatalf("month %d: ETI death benefits %v, want deaths × the face %v", m, got, c.ETI.Deaths[m]*c.Face[m])
		}
		seen = seen || c.ETI.InForce[m] > 0 && c.Face[m] < 1000
	}
	if !seen {
		t.Fatal("no ETI policy in force on a decreased face")
	}
}

// The closed form (SPEC_V2): one whole life policy, every policy of which
// lapses at the start of policy year 3, with eti_election 1. The cash
// value at the end of the lapse month, 7.8125 × 25 = 195.3125, buys
// 195.3125 ÷ (1,000 × 2⁻¹⁰) = 200 months of extended term for the face, to
// policy month 225: no cash is paid, the policies die at the base's rate
// on extended term and leave at the end of policy month 224.
func TestETIClosedFormLapseInYear3(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0, 0, 1, 0})
	b.ETIElection = assumptions.Flat(1.0)
	if err := CheckBasis(ProductWholeLife, b); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 300})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(etiNF{cv: 7.8125, eti: linearETI{perMonth: 0.0009765625, endow: 0.5, end: 4000}})
	mp := ModelPoint{ID: "eti3", IssueAge: 40, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 30}
	c := project(t, e, mp).Flows
	const lapse, expiry = 24, 224 // projection months: policy month 24 is the first of year 3
	qm := c.QxMonthly[0]
	alive := math.Pow(1-qm, lapse) // in force at the start of month 24
	if !near(c.Lapses[lapse], alive*(1-qm), 1e-12) || c.InForce[lapse+1] != 0 {
		t.Fatalf("month %d: lapses %v, want %v; in force after %v", lapse, c.Lapses[lapse], alive*(1-qm), c.InForce[lapse+1])
	}
	if c.ETI.Elections[lapse] != c.Lapses[lapse] || c.Surrenders[lapse] != 0 {
		t.Fatalf("month %d: elections %v of %v lapses, surrenders %v (want none)", lapse, c.ETI.Elections[lapse], c.Lapses[lapse], c.Surrenders[lapse])
	}
	onETI := c.Lapses[lapse]
	for m := lapse + 1; m <= expiry; m++ {
		if !near(c.ETI.InForce[m], onETI, 1e-12) || !near(c.ETI.AmountInForce[m], 1000*onETI, 1e-9) || c.Surrenders[m] != 0 {
			t.Fatalf("month %d: on extended term %v (amount %v), want %v; surrenders %v", m, c.ETI.InForce[m], c.ETI.AmountInForce[m], onETI, c.Surrenders[m])
		}
		if !near(c.DeathBenefits[m], 1000*onETI*qm, 1e-9) {
			t.Fatalf("month %d: death benefits %v, want %v", m, c.DeathBenefits[m], 1000*onETI*qm)
		}
		onETI *= 1 - qm
	}
	if !near(c.ETI.Expiries[expiry], onETI, 1e-12) || c.ETI.InForce[expiry+1] != 0 {
		t.Fatalf("month %d: expiries %v, want %v; in force after %v", expiry, c.ETI.Expiries[expiry], onETI, c.ETI.InForce[expiry+1])
	}
}

// Extended term policies surrender at the paid-up lapse rates
// (paid_up_lapse), for their cash value at τ: amount × the NSP of the term
// left, linear between the start and the end of the month (SPEC_V2 keeps
// them when reduced paid-up goes).
func TestETISurrendersAtPaidUpLapse(t *testing.T) {
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0, 0, 1, 0})
	b.PaidUpLapseByPolicyYear = assumptions.Flat([]float64{0.12})
	b.ETIElection = assumptions.Flat(1.0)
	if err := CheckBasis(ProductWholeLife, b); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 300})
	if err != nil {
		t.Fatal(err)
	}
	const perMonth = 0.0009765625
	e.SetNonforfeitureBasis(etiNF{cv: 7.8125, eti: linearETI{perMonth: perMonth, endow: 0.5, end: 4000}})
	mp := ModelPoint{ID: "eti3", IssueAge: 40, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 30}
	c := project(t, e, mp).Flows
	const lapse, expiry, m = 24, 225, 25 // the group's cover ends at the start of policy month 225
	qm, wpu := c.QxMonthly[0], 1-math.Pow(1-0.12, 1.0/12)
	onETI := c.ETI.Elections[lapse]
	if onETI <= 0 || c.Surrenders[lapse] != 0 {
		t.Fatalf("month %d: elections %v, surrenders %v", lapse, onETI, c.Surrenders[lapse])
	}
	value := func(k int) float64 { return 1000 * perMonth * float64(expiry-k) } // per policy
	want := onETI * (1 - qm) * wpu * ((1-e.tau)*value(m) + e.tau*value(m+1))
	if !near(c.Surrenders[m], want, 1e-9) || want <= 0 {
		t.Fatalf("month %d: surrenders %v, want %v", m, c.Surrenders[m], want)
	}
	if stay := onETI * (1 - qm) * (1 - wpu); !near(c.ETI.InForce[m+1], stay, 1e-12) {
		t.Fatalf("month %d: on extended term %v, want %v", m+1, c.ETI.InForce[m+1], stay)
	}
}

// cappedETI is linearETI on a basis that caps the pure endowment at the face.
type cappedETI struct{ linearETI }

func (cappedETI) CapsPureEndowment() bool { return true }

// Appendix A L14's cap case: a 20-year endowment's cash value 600 at t = 10
// (term to 65 costs 111.877805, the pure endowment factor 0.482974) buys an
// uncapped pure endowment of 1,010.658857; capped at the face 1,000, it
// leaves 5.147953 unused, reported and not paid.
func TestETIPureEndowmentCap(t *testing.T) {
	vals := linearETI{perMonth: 0.111877805441223 / 120, endow: 0.482974241119748, end: 240} // the basis' values (reserves, TestUSStatL14...)
	for _, c := range []struct {
		name           string
		v              ETIValues
		endow, unused  float64
		aboveFaceElect float64
	}{{"uncapped", vals, 1010.658857, 0, 1}, {"capped", cappedETI{vals}, 1000, 5.147953, 0}} {
		p := &etiPolicy{vals: c.v, face0: 1000}
		if pc, ok := c.v.(PureEndowmentCap); ok {
			p.capped = pc.CapsPureEndowment()
		}
		if got := p.buy(119, 120, 1, 600, 1000, 0); got != 1 || len(p.groups) != 1 {
			t.Fatalf("%s: took %v, groups %v", c.name, got, p.groups)
		}
		if g := p.groups[0]; math.Abs(g.endow-c.endow) > 1e-6 || g.expiry != 240 {
			t.Errorf("%s: pure endowment %.6f to month %d, want %.6f to 240", c.name, g.endow, g.expiry, c.endow)
		}
		if el, un := p.endowmentCapped(); math.Abs(un-c.unused) > 1e-6 || p.endowmentAboveFace() != c.aboveFaceElect || (c.unused > 0) != (el == 1) {
			t.Errorf("%s: capped elections %v, unused %.6f (want %.6f), above the face %v", c.name, el, un, c.unused, p.endowmentAboveFace())
		}
	}
}

// TestETIRecordRefusesOtherValues: a record on extended term (eti_amount)
// that also gives a loan, riders, PUAs, dividend accumulations or a premium
// credit is refused at load, naming the field: the ETI group projects none
// of them, so the record would be projected without it. The rolled
// snapshot's ETI records are written with them cleared (rolledETI).
func TestETIRecordRefusesOtherValues(t *testing.T) {
	base := cell(t, "PAR_CASH_M40_A")
	base.Traditional.ETI = &ETIStatus{Amount: 50000, ExpiryMonth: base.DurationMonths + 60}
	if err := base.Validate(); err != nil {
		t.Fatalf("a record on extended term alone: %v", err)
	}
	amount := 10000.0
	for field, set := range map[string]func(mp *ModelPoint){
		"loan_balance":           func(mp *ModelPoint) { mp.Loans.Balance = 1000 },
		"riders":                 func(mp *ModelPoint) { mp.Riders.Attached = []RiderAttachment{{Name: "ADB", Amount: &amount}} },
		"pua_face":               func(mp *ModelPoint) { mp.Participating.PUAFace = 2000 },
		"dividend_accumulations": func(mp *ModelPoint) { mp.Participating.DividendAccumulations = 300 },
		"premium_credit":         func(mp *ModelPoint) { mp.Participating.PremiumCredit = 40 },
		"premium_credit_held":    func(mp *ModelPoint) { mp.Participating.PremiumCreditHeld = 40 },
	} {
		mp := base
		set(&mp)
		err := mp.Validate()
		if err == nil || !strings.Contains(err.Error(), field+": a record on extended term (eti_amount) holds no "+field) {
			t.Errorf("%s: got %v", field, err)
			continue
		}
		if f := layout.ErrFields(err); !slices.Contains(f, field) || !slices.Contains(f, "eti_amount") {
			t.Errorf("%s: the error names fields %v", field, f)
		}
		mp.Traditional.ETI = nil
		if err := mp.Validate(); err != nil && strings.Contains(err.Error(), "extended term") {
			t.Errorf("%s without eti_amount: %v", field, err)
		}
	}
}
