package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// pctOfFace is a premium block: the annual premium as a share of the face.
func pctOfFace(pcts ...float64) *assumptions.Premium {
	return &assumptions.Premium{Type: assumptions.FixedPct, PctOf: assumptions.PctOfFace, PctByPolicyYear: assumptions.Flat(pcts),
		FrontEndLoad: assumptions.Flat([]float64{}), Bonus: assumptions.Flat([]float64{})}
}

// A fixed % of face premium is pct(policy year) × face ÷ payments a year, on
// the face as it grows, and the return of premium accumulates it.
func TestPremiumPctOfFace(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.Premium = pctOfFace(0.04, 0.02)
	mp := ModelPoint{ID: "t", IssueAge: 40, Face: 100000, FaceGrowth: 0.03, PolicyCount: 2, PremiumMode: Quarterly, PayYears: 10, ModalPremium: 999, Traditional: TraditionalTerms{ROP: true, ROPYears: 5}}
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 36})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	rop := 0.0
	for m := 0; m < 36; m++ {
		want := 0.0
		if m%3 == 0 {
			want = assumptions.RepeatingVector{0.04, 0.02}.At(m/12+1) * f.Face[m] / 4
		}
		if !near(f.Premiums[m], 2*want, 1e-9) {
			t.Fatalf("month %d: premiums %v, want %v", m, f.Premiums[m], 2*want)
		}
		rop = rop*math.Pow(1+mp.Traditional.ROPInterest, 1.0/12) + want
		if !near(f.ROPAmount[m], rop, 1e-9) {
			t.Fatalf("month %d: ROP amount %v, want %v", m, f.ROPAmount[m], rop)
		}
	}
	if f.Premiums[0] != 2*1000 || f.Premiums[12] == 2*999 {
		t.Fatalf("premiums %v, %v: the module ignores modal_premium", f.Premiums[0], f.Premiums[12])
	}

	// In force at the valuation date, the return of premium is rebuilt from
	// the same premiums. The record's face is the one in force on the
	// valuation date, policy month 23's.
	mp.DurationMonths = 24
	mp.Face = r.Flows.Face[23]
	later, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	if !near(later.Flows.ROPAmount[0], f.ROPAmount[24], 1e-6) || !near(later.Flows.Premiums[0], f.Premiums[24], 1e-9) {
		t.Fatalf("rebuilt ROP %v, premium %v; want %v, %v", later.Flows.ROPAmount[0], later.Flows.Premiums[0], f.ROPAmount[24], f.Premiums[24])
	}
}

// Single premium and paid-up policies ignore the premium module: a single
// premium is the record's, at issue; a paid-up policy pays nothing.
func TestPremiumSingleAndPaidUpIgnoreModule(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.Premium = pctOfFace(0.05)
	for name, c := range map[string]struct {
		mp   ModelPoint
		want []float64 // premiums in months 0, 1, 12
	}{
		"single":          {ModelPoint{PremiumMode: Single, PayYears: 1, ModalPremium: 5000}, []float64{5000, 0, 0}},
		"no premium mode": {ModelPoint{}, []float64{0, 0, 0}},
		"paid up":         {ModelPoint{PremiumMode: Annual, PayYears: 5, ModalPremium: 5000, DurationMonths: 60}, []float64{0, 0, 0}},
		"premium paying":  {ModelPoint{PremiumMode: Annual, PayYears: 5, ModalPremium: 5000}, []float64{5000, 0, 5000}},
	} {
		mp := c.mp
		mp.ID, mp.IssueAge, mp.Face, mp.PolicyCount = name, 40, 100000, 1
		r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 13})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i, m := range []int{0, 1, 12} {
			if r.Flows.Premiums[m] != c.want[i] {
				t.Errorf("%s: month %d premiums %v, want %v", name, m, r.Flows.Premiums[m], c.want[i])
			}
		}
	}
	// One year of premiums on a mode is refused on a traditional policy.
	mp := ModelPoint{ID: "one annual", IssueAge: 40, Face: 100000, PolicyCount: 1, PremiumMode: Annual, PayYears: 1, ModalPremium: 5000}
	if _, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 13}); err == nil || !strings.Contains(err.Error(), "with pay_years 1") {
		t.Errorf("one annual: err = %v, want the one-pay-year refusal", err)
	}
}

// fdaFlexBasis is a flexible premium FDA basis with no decrements, credited
// at rate.
func fdaFlexBasis(t *testing.T, rate float64, p *assumptions.Premium, minCV assumptions.AVMinimumCashValue) *assumptions.Basis {
	b := fdaTestBasis(t, 0, 0, rate, nil, minCV)
	b.AccountValue.PremiumType = assumptions.FlexiblePremium
	b.Premium = p
	return b
}

func fdaFlex(dur int, av float64) ModelPoint {
	mp := fdaPoint(dur, av)
	mp.PremiumMode, mp.PayYears, mp.ModalPremium = Monthly, 5, 100
	return mp
}

// The front-end load comes off each premium and the bonus goes on top: the
// account receives P × (1 − load + bonus), while the company's premium income
// (and commissions on it) is the gross P.
func TestPremiumFrontEndLoadAndBonus(t *testing.T) {
	p := &assumptions.Premium{Type: assumptions.FixedAmount, PctByPolicyYear: assumptions.Flat([]float64{}),
		FrontEndLoad: assumptions.Flat([]float64{0.02}), Bonus: assumptions.Flat([]float64{0.05, 0})}
	b := fdaFlexBasis(t, 0, p, assumptions.AVMinimumCashValue{})
	setCost(b, commFirstYear, 0.1)
	r, err := Project(fdaFlex(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	av := 0.0
	for m := 0; m < 24; m++ {
		bonus := 0.05
		if m >= 12 {
			bonus = 0
		}
		av += 10 * 100 * (1 - 0.02 + bonus)
		if f.Premiums[m] != 1000 || !near(f.FrontEndLoads[m], 20, 1e-9) || !near(f.PremiumBonuses[m], 1000*bonus, 1e-9) || !near(f.AccountValue[m], av, 1e-6) {
			t.Fatalf("month %d: premiums %v, loads %v, bonuses %v, AV %v (want %v)", m, f.Premiums[m], f.FrontEndLoads[m], f.PremiumBonuses[m], f.AccountValue[m], av)
		}
	}
	if !near(f.Commissions[0], 100, 1e-9) {
		t.Fatalf("commission %v, want 10%% of the gross premium", f.Commissions[0])
	}

	// The account value module rolls forward with them, account by account.
	c := avContract()
	c.Premium = &PremiumPattern{FrontEndLoad: []float64{0.03}, Bonus: []float64{0.01}}
	res, err := avEngine(t, 0.01, 0.05).ProjectAccountValue(c, avBasis())
	if err != nil {
		t.Fatal(err)
	}
	for i := range res.Flows.Accounts {
		rollsForward(t, &res.Flows.Accounts[i])
	}
	rollsForward(t, &res.Flows.Total)
	if tot := res.Flows.Total; !near(tot.FrontEndLoads[0], 0.03*tot.Premiums[0], 1e-9) || !near(tot.Bonuses[0], 0.01*tot.Premiums[0], 1e-9) || tot.Premiums[0] == 0 {
		t.Fatalf("total premiums %v, loads %v, bonuses %v", tot.Premiums[0], tot.FrontEndLoads[0], tot.Bonuses[0])
	}
	if nlg, _ := res.Flows.Account("nlg"); nlg.FrontEndLoads[0] != 0 || nlg.Bonuses[0] != 0 {
		t.Fatal("a shadow account takes its own premium load, not the front-end load or bonus")
	}
}

// A fixed % of account value premium is pct × the account value per policy
// at the start of the month ÷ payments a year.
func TestPremiumPctOfAV(t *testing.T) {
	p := &assumptions.Premium{Type: assumptions.FixedPct, PctOf: assumptions.PctOfAccountValue, PctByPolicyYear: assumptions.Flat([]float64{0.12}),
		FrontEndLoad: assumptions.Flat([]float64{}), Bonus: assumptions.Flat([]float64{})}
	r, err := Project(fdaFlex(12, 10000), fdaFlexBasis(t, 0, p, assumptions.AVMinimumCashValue{}), Config{Product: ProductFDA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	av := 10000.0
	for m := 0; m < 12; m++ {
		prem := 0.12 * av / 12
		av += prem
		if !near(f.Premiums[m], 10*prem, 1e-9) || !near(f.AccountValue[m], 10*av, 1e-6) {
			t.Fatalf("month %d: premiums %v, AV %v; want %v, %v", m, f.Premiums[m], f.AccountValue[m], 10*prem, 10*av)
		}
	}

	// The minimum cash value cannot be rebuilt from premiums that were a %
	// of an account value nobody knows; given, it runs.
	b := fdaFlexBasis(t, 0, p, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01})
	if _, err := Project(fdaFlex(12, 10000), b, Config{Product: ProductFDA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "cannot be rebuilt") {
		t.Fatalf("rebuild: error %v", err)
	}
	mp := fdaFlex(12, 10000)
	minCV := 9000.0
	mp.AccountValue.MinimumCashValue = &minCV
	if _, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 12}); err != nil {
		t.Fatal(err)
	}
	// A new contract has no account value, so it pays nothing.
	if r, err := Project(fdaFlex(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 12}); err != nil || r.PV.Premiums != 0 {
		t.Fatalf("new contract: %v, PV premiums %v", err, r.PV.Premiums)
	}
}

// Traditional life has no account value, so no % of account value premium,
// front-end load or bonus.
func TestPremiumValidation(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	mp := ModelPoint{ID: "v", IssueAge: 40, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 5, ModalPremium: 50}
	for name, c := range map[string]struct {
		p    PremiumPattern
		want string
	}{
		"AV base":  {PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnAccountValue, PctByPolicyYear: []float64{0.1}}, "needs an account value contract"},
		"load":     {PremiumPattern{FrontEndLoad: []float64{0.02}}, "front-end load or premium bonus needs an account value contract"},
		"bonus":    {PremiumPattern{Bonus: []float64{0.02}}, "front-end load or premium bonus needs an account value contract"},
		"no pct":   {PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnFace}, "needs its % by policy year"},
		"no base":  {PremiumPattern{Type: FixedPctPremium, PctByPolicyYear: []float64{0.1}}, "share of face or account_value"},
		"bad type": {PremiumPattern{Type: "level"}, `premium type "level"`},
	} {
		m := mp
		m.Premium = &c.p
		if _, err := Project(m, b, Config{Product: ProductWholeLife, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}

	c := avContract()
	c.Premium = &PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnAccountValue, PctByPolicyYear: []float64{0.1}}
	c.DBOption = DBReturnOfPremium
	if _, err := avEngine(t, 0, 0).ProjectAccountValue(c, avBasis()); err == nil || !strings.Contains(err.Error(), "give PremiumsPaid") {
		t.Fatalf("return of premium on %% of AV premiums: error %v", err)
	}
}

func TestPremiumValidationOrder(t *testing.T) {
	p := PremiumPattern{
		Type: RatePer1000Premium, RatePer1000: []float64{0, -1, -2}, PolicyFee: -3,
		FrontEndLoad: []float64{1, math.NaN()}, Bonus: []float64{2}, StopAge: -4,
	}
	want := "premium rate per 1,000[1] = -1 must not be negative\n" +
		"premium policy fee = -3 must not be negative\n" +
		"front-end load[1] = NaN is outside [0, 1]\n" +
		"premium bonus[0] = 2 is outside [0, 1]\n" +
		"premium stop age = -4 must not be negative"
	if err := p.Validate(); err == nil || err.Error() != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}
