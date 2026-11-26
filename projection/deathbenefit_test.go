package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestFacePatternMultiple(t *testing.T) {
	cases := []struct {
		name  string
		p     *FacePattern
		g     float64
		month int
		want  float64
	}{
		{"default is monthly compound", nil, 0.05, 18, math.Pow(1.05, 1.5)},
		{"zero value is the default", &FacePattern{}, 0.05, 18, math.Pow(1.05, 1.5)},
		{"simple", &FacePattern{Simple: true}, 0.05, 18, 1.075},
		{"annual steps", &FacePattern{Annual: true}, 0.05, 35, 1.05 * 1.05},
		{"annual simple", &FacePattern{Annual: true, Simple: true}, 0.05, 36, 1.15},
		{"stops after a policy year", &FacePattern{ToPolicyYear: 2}, 0.05, 60, 1.05 * 1.05},
		{"capped", &FacePattern{MaxMultiple: 1.2}, 0.05, 120, 1.2},
		{"simple decrease floored at 0", &FacePattern{Simple: true}, -0.25, 60, 0},
		{"schedule", &FacePattern{ByPolicyYear: []float64{1, 0.8, 0.6}}, 0, 13, 0.8},
		{"schedule's last repeats", &FacePattern{ByPolicyYear: []float64{1, 0.8, 0.6}}, 0, 100, 0.6},
	}
	for _, c := range cases {
		if got := c.p.Multiple(c.g, c.month); !near(got, c.want, 1e-12) {
			t.Errorf("%s: multiple %v, want %v", c.name, got, c.want)
		}
	}
}

func TestFaceAt(t *testing.T) {
	// In force at policy month 30 with a face of 1,200: the face at issue and
	// later follow the pattern from there.
	mp := ModelPoint{Face: 1200, FaceGrowth: 0.10, DurationMonths: 30, Traditional: TraditionalTerms{FacePattern: &FacePattern{Annual: true, Simple: true}}}
	for m, want := range map[int]float64{0: 1000, 11: 1000, 12: 1100, 30: 1200, 35: 1200, 36: 1300, 120: 2000} {
		if got := mp.FaceAt(m); !near(got, want, 1e-9) {
			t.Errorf("face at month %d = %v, want %v", m, got, want)
		}
	}
	if !mp.FaceIncreases() || mp.FaceLevel() {
		t.Error("growing face reported level")
	}
	level := []ModelPoint{
		{Face: 1},
		{Face: 1, FaceGrowth: 0.03, Traditional: TraditionalTerms{FacePattern: &FacePattern{MaxMultiple: 1}}},
		{Face: 1, Traditional: TraditionalTerms{FacePattern: &FacePattern{ByPolicyYear: []float64{0.5, 0.5}}}},
	}
	for i, mp := range level {
		if !mp.FaceLevel() || mp.FaceIncreases() {
			t.Errorf("level face %d reported changing", i)
		}
	}
	decreasing := ModelPoint{Face: 1, Traditional: TraditionalTerms{FacePattern: &FacePattern{ByPolicyYear: []float64{1, 0.5}}}}
	if decreasing.FaceLevel() || decreasing.FaceIncreases() {
		t.Error("decreasing face reported level or increasing")
	}
}

// A decreasing term schedule from the liability basis sets the face each
// month, and so the death benefits; an in-force policy picks up the schedule
// from its duration. Its face is the one in force on the valuation date:
// at duration 12 (a month-end valuation), policy month 11's, the first
// year's, so the second year's 80% is projected from month 0.
func TestTraditionalFaceSchedule(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DeathBenefit = assumptions.Flat(&assumptions.DeathBenefitSpec{FaceByPolicyYear: []float64{1, 0.8, 0.6, 0.4}})
	e, err := NewEngine(b, Config{Product: ProductPreneed, HorizonMonths: 36})
	if err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "dt", IssueAge: 40, Face: 1000, PolicyCount: 10, DurationMonths: 12, PremiumMode: Annual, PayYears: 4, ModalPremium: 5, Traditional: TraditionalTerms{CoverageYears: 4}}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	for m := 0; m < 36; m++ {
		want := []float64{800, 600, 400}[m/12]
		if c.Face[m] != want || !near(c.DeathBenefits[m], c.Deaths[m]*want, 1e-12) {
			t.Fatalf("month %d: face %v, death benefits %v; want face %v", m, c.Face[m], c.DeathBenefits[m], want)
		}
	}
	if r.ModelPoint.Traditional.FacePattern == nil || r.ModelPoint.FaceAt(0) != 1000 {
		t.Fatalf("face pattern not on the projected model point: %+v", r.ModelPoint.Traditional.FacePattern)
	}

	mp.FaceGrowth = 0.02
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "replaces face growth") {
		t.Fatalf("err = %v, want a face growth error", err)
	}
	mp.FaceGrowth = 0
	mp.Traditional.FacePattern = &FacePattern{ByPolicyYear: []float64{0, 1}}
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "face of 0 at the valuation date") {
		t.Fatalf("err = %v, want a zero face error", err)
	}

	b.DeathBenefit = assumptions.Flat(&assumptions.DeathBenefitSpec{FaceByPolicyYear: []float64{1, -1}})
	if _, err := NewEngine(b, Config{Product: ProductPreneed, HorizonMonths: 1}); err == nil || !strings.Contains(err.Error(), "death_benefit rule 1") {
		t.Fatalf("err = %v, want a death_benefit rule error", err)
	}
}

// Growth shaped by the basis: simple, stepped at anniversaries.
func TestTraditionalFaceGrowthShape(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DeathBenefit = assumptions.Flat(&assumptions.DeathBenefitSpec{Simple: true, Annual: true, ToPolicyYear: 2})
	r, err := Project(ModelPoint{ID: "g", IssueAge: 40, Face: 1000, FaceGrowth: 0.1, PolicyCount: 1}, b, Config{Product: ProductPreneed, HorizonMonths: 48})
	if err != nil {
		t.Fatal(err)
	}
	for m, want := range map[int]float64{0: 1000, 11: 1000, 12: 1100, 23: 1100, 24: 1200, 47: 1200} {
		if got := r.Flows.Face[m]; !near(got, want, 1e-9) {
			t.Errorf("month %d: face %v, want %v", m, got, want)
		}
	}
}

func TestPLTNeedsLevelFace(t *testing.T) {
	mp := ModelPoint{ID: "plt", IssueAge: 40, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 10, ModalPremium: 10, Traditional: TraditionalTerms{CoverageYears: 10, PLTToAge: 60, FacePattern: &FacePattern{ByPolicyYear: []float64{1, 0.9}}}}
	if err := mp.validateTraditional(); err == nil || !strings.Contains(err.Error(), "level face only") {
		t.Fatalf("err = %v, want a level face error", err)
	}
}

func TestGPTCorridor(t *testing.T) {
	b := DeathBenefitBasis{Corridor: GPTCorridor()}
	for age, want := range map[int]float64{0: 2.5, 40: 2.5, 41: 2.43, 45: 2.15, 47: 2.03, 55: 1.5, 58: 1.38, 65: 1.2, 72: 1.11, 75: 1.05, 90: 1.05, 93: 1.02, 95: 1, 110: 1} {
		if got := b.CorridorAt(age); !near(got, want, 1e-12) {
			t.Errorf("age %d: corridor %v, want %v", age, got, want)
		}
	}
	if got := (DeathBenefitBasis{}).CorridorAt(50); got != 1 {
		t.Errorf("no corridor: %v, want 1", got)
	}
}

// dbContract is a fixed account UL contract at age 55 with no charges.
func dbContract(face, av float64) (AccountValueContract, AccountValueBasis) {
	c := AccountValueContract{
		ModelPoint:    ModelPoint{ID: "db", IssueAge: 55, PolicyCount: 100, Face: face, PremiumMode: Monthly, PayYears: 10, ModalPremium: 500, DurationMonths: 30},
		AccountValues: map[string]float64{"fixed": av},
		DBOption:      DBLevel,
	}
	b := fixedOnly(0.03)
	b.COIPer1000 = coiScale()
	return c, b
}

func perDeath(f AccountValueFlows, t int) float64 { return f.DeathBenefits[t] / f.Deaths[t] }

func avTauOf(f AccountValueFlows, t int) float64 { return f.Total.DeathAV[t] / f.Deaths[t] }

// The corridor raises the death benefit to a multiple of the AV, and the NAR
// with it.
func TestAccountValueCorridor(t *testing.T) {
	e := avEngine(t, 0.01, 0)
	c, b := dbContract(10000, 50000)
	r, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	if f := r.Flows; f.NetAmountAtRisk[0] != 0 || !near(perDeath(f, 0), avTauOf(f, 0), 1e-9) {
		t.Fatalf("no corridor: NAR %v, death benefit %v, AV %v", f.NetAmountAtRisk[0], perDeath(f, 0), avTauOf(f, 0))
	}
	b.DeathBenefit.Corridor = GPTCorridor() // 1.42 at 57 (policy year 3), 1.38 at 58
	r, err = e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	if !near(f.NetAmountAtRisk[0], 0.42*50000, 1e-9) || !near(perDeath(f, 0), 1.42*avTauOf(f, 0), 1e-9) || f.DeathBenefit[0] != perDeath(f, 0) {
		t.Fatalf("corridor: NAR %v, death benefit %v, AV %v", f.NetAmountAtRisk[0], perDeath(f, 0), avTauOf(f, 0))
	}
	if m := 6; !near(perDeath(f, m), 1.38*avTauOf(f, m), 1e-9) {
		t.Fatalf("month %d (policy year %d): death benefit %v, AV %v", m, f.PolicyYear[m], perDeath(f, m), avTauOf(f, m))
	}
	if r.PV.COI <= 0 {
		t.Fatal("no COI on the corridor's amount at risk")
	}
}

// Return of premium (Type C) pays the face plus premiums paid less
// withdrawals; the premiums before the projection start are rebuilt unless
// given.
func TestAccountValueReturnOfPremiumOption(t *testing.T) {
	e := avEngine(t, 0.01, 0)
	c, b := dbContract(100000, 10000)
	c.DBOption = DBReturnOfPremium
	r, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	// 30 monthly premiums of 500 before the start, and one at month 0.
	if !near(perDeath(f, 0), 115500, 1e-9) || !near(f.NetAmountAtRisk[0], 115000-10000, 1e-9) {
		t.Fatalf("death benefit %v, NAR %v", perDeath(f, 0), f.NetAmountAtRisk[0])
	}
	if !near(perDeath(f, 5), 118000, 1e-9) {
		t.Fatalf("month 5: death benefit %v, want 118000", perDeath(f, 5))
	}
	paid := 2000.0
	c.PremiumsPaid = &paid
	b.PartialWithdrawal = []float64{0.12}
	if r, err = e.ProjectAccountValue(c, b); err != nil {
		t.Fatal(err)
	}
	f = r.Flows
	w := f.Total.PartialWithdrawals[0] / f.InForce[0]
	if !near(perDeath(f, 0), 100000+2500-w, 1e-9) {
		t.Fatalf("given premiums paid: death benefit %v, want %v", perDeath(f, 0), 100000+2500-w)
	}
}

// Under the level option, withdrawals can reduce the face; the NAR can be
// discounted.
func TestAccountValueFaceReductionAndNARDiscount(t *testing.T) {
	e := avEngine(t, 0.01, 0)
	c, b := dbContract(100000, 20000)
	b.PartialWithdrawal = []float64{0.12}
	b.DeathBenefit = DeathBenefitBasis{WithdrawalsReduceFace: true, NARDiscountRate: 0.03}
	r, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	w := f.Total.PartialWithdrawals[0] / f.InForce[0]
	if !near(f.Face[1], 100000-w, 1e-9) || !near(perDeath(f, 0), 100000-w, 1e-9) {
		t.Fatalf("face %v, death benefit %v, want %v", f.Face[1], perDeath(f, 0), 100000-w)
	}
	if want := 100000*math.Pow(1.03, -1.0/12) - 20000; !near(f.NetAmountAtRisk[0], want, 1e-9) {
		t.Fatalf("NAR %v, want %v", f.NetAmountAtRisk[0], want)
	}
	// Not under the increasing option.
	c.DBOption = DBIncreasing
	if r, err = e.ProjectAccountValue(c, b); err != nil {
		t.Fatal(err)
	}
	if r.Flows.Face[5] != 100000 {
		t.Fatalf("increasing: face %v, want 100000", r.Flows.Face[5])
	}
}

// The face of an account value contract can grow.
func TestAccountValueFaceGrowth(t *testing.T) {
	c, b := dbContract(100000, 20000)
	c.FaceGrowth, c.Traditional.FacePattern = 0.03, &FacePattern{Annual: true}
	r, err := avEngine(t, 0.01, 0).ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows // policy month 30 at the start: the face steps at month 6
	if !near(f.Face[5], 100000, 1e-9) || !near(f.Face[6], 103000, 1e-9) || !near(f.Face[18], 106090, 1e-9) {
		t.Fatalf("faces %v %v %v", f.Face[5], f.Face[6], f.Face[18])
	}
	if !near(perDeath(f, 6), 103000, 1e-9) {
		t.Fatalf("death benefit %v, want 103000", perDeath(f, 6))
	}
}

// gmdbAnnuity is a single premium deferred annuity with no face, issued at
// the projection start, on a fixed account credited at rate.
func gmdbAnnuity(rate float64, g *GuaranteedMinimumDB) (AccountValueContract, AccountValueBasis) {
	c := AccountValueContract{
		ModelPoint: ModelPoint{ID: "va", IssueAge: 55, PolicyCount: 100, PremiumMode: Single, PayYears: 1, ModalPremium: 20000},
		DBOption:   DBLevel,
	}
	b := fixedOnly(rate)
	b.DeathBenefit.GMDB = g
	return c, b
}

func TestAccountValueGMDB(t *testing.T) {
	e := avEngine(t, 0.01, 0)
	// Return of premium: the AV falls, the GMDB pays the premium.
	c, b := gmdbAnnuity(-0.10, &GuaranteedMinimumDB{})
	r, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	for _, m := range []int{0, 12, 100} {
		av := avTauOf(f, m)
		if !near(perDeath(f, m), 20000, 1e-9) || !near(f.GMDBClaims[m], f.Deaths[m]*(20000-av), 1e-9) || f.GMDBBase[m] != 20000 {
			t.Fatalf("month %d: death benefit %v, GMDB claims %v, base %v, AV %v", m, perDeath(f, m), f.GMDBClaims[m], f.GMDBBase[m], av)
		}
	}
	if r.PV.COI != 0 || r.PV.GMDBClaims <= 0 {
		t.Fatalf("PV COI %v, PV GMDB claims %v", r.PV.COI, r.PV.GMDBClaims)
	}

	// A 5% roll-up to age 56.
	c, b = gmdbAnnuity(-0.10, &GuaranteedMinimumDB{RollUp: 0.05, RollUpToAge: 56})
	if r, err = e.ProjectAccountValue(c, b); err != nil {
		t.Fatal(err)
	}
	f = r.Flows
	if want := 20000 * math.Pow(1.05, 6.0/12); !near(f.GMDBBase[6], want, 1e-9) {
		t.Fatalf("month 6: base %v, want %v", f.GMDBBase[6], want)
	}
	if want := 20000 * math.Pow(1.05, 11.5/12); !near(f.GMDBBase[12], want, 1e-9) || f.GMDBBase[40] != f.GMDBBase[12] {
		t.Fatalf("after age 56: base %v, %v, want %v", f.GMDBBase[12], f.GMDBBase[40], want)
	}

	// A ratchet to the AV at each anniversary, with a rising AV.
	c, b = gmdbAnnuity(0.10, &GuaranteedMinimumDB{Ratchet: true})
	if r, err = e.ProjectAccountValue(c, b); err != nil {
		t.Fatal(err)
	}
	f = r.Flows
	if f.GMDBBase[11] != 20000 || !near(f.GMDBBase[12], f.Total.AVEnd[11]/f.InForce[12], 1e-9) || f.GMDBBase[23] != f.GMDBBase[12] {
		t.Fatalf("ratchet: bases %v %v %v, AV at the anniversary %v", f.GMDBBase[11], f.GMDBBase[12], f.GMDBBase[23], f.Total.AVEnd[11]/f.InForce[12])
	}
	if r.PV.GMDBClaims != 0 {
		t.Fatalf("a ratchet below the AV paid GMDB claims %v", r.PV.GMDBClaims)
	}

	// Withdrawals take the base down, dollar for dollar or in proportion.
	for _, red := range []WithdrawalReduction{DollarForDollar, ProportionalReduction, NoReduction} {
		c, b = gmdbAnnuity(-0.10, &GuaranteedMinimumDB{Withdrawals: red})
		b.PartialWithdrawal = []float64{0.12}
		if r, err = e.ProjectAccountValue(c, b); err != nil {
			t.Fatal(err)
		}
		f = r.Flows
		w := f.Total.PartialWithdrawals[1] / f.InForce[1]
		want := map[WithdrawalReduction]float64{DollarForDollar: 20000 - w, ProportionalReduction: 20000 * (1 - w/(avTauOf(f, 1)+w)), NoReduction: 20000}[red]
		if !near(f.GMDBBase[1], want, 1e-9) {
			t.Fatalf("%s: base %v, want %v", red, f.GMDBBase[1], want)
		}
	}

	// In force: a given base, or one rebuilt from the premium.
	c, b = gmdbAnnuity(-0.10, &GuaranteedMinimumDB{RollUp: 0.05})
	c.DurationMonths, c.AccountValues = 24, map[string]float64{"fixed": 15000}
	if r, err = e.ProjectAccountValue(c, b); err != nil {
		t.Fatal(err)
	}
	if want := 20000 * math.Pow(1.05, 24.0/12); !near(r.Flows.GMDBBase[0], want, 1e-9) {
		t.Fatalf("rebuilt base %v, want %v", r.Flows.GMDBBase[0], want)
	}
	base := 30000.0
	c.GMDBBase = &base
	if r, err = e.ProjectAccountValue(c, b); err != nil {
		t.Fatal(err)
	}
	if want := 30000 * math.Pow(1.05, 0.5/12); !near(r.Flows.GMDBBase[0], want, 1e-9) {
		t.Fatalf("given base %v, want %v", r.Flows.GMDBBase[0], want)
	}
}

func TestDeathBenefitValidation(t *testing.T) {
	e := avEngine(t, 0, 0)
	neg := -1.0
	cases := []struct {
		edit func(*AccountValueContract, *AccountValueBasis)
		want string
	}{
		{func(c *AccountValueContract, b *AccountValueBasis) { c.DBOption = "B" }, "level, increasing or return_of_premium"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			b.DeathBenefit.Corridor = RatesByAge{StartAge: 40, Rates: []float64{2, 0.9}}
		}, "corridor factor at age 41 = 0.9"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.DeathBenefit.NARDiscountRate = -1 }, "NAR discount"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			b.DeathBenefit.GMDB = &GuaranteedMinimumDB{Withdrawals: "half"}
		}, "GMDB withdrawal reduction"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			b.DeathBenefit.GMDB = &GuaranteedMinimumDB{RollUp: -2}
		}, "roll-up rate"},
		{func(c *AccountValueContract, b *AccountValueBasis) { c.GMDBBase = new(float64) }, "needs a GMDB"},
		{func(c *AccountValueContract, b *AccountValueBasis) { c.PremiumsPaid = &neg }, "premiums paid"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			c.Traditional.FacePattern = &FacePattern{ByPolicyYear: []float64{1}, Simple: true}
		}, "takes no growth settings"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			c.Traditional.FacePattern = &FacePattern{MaxMultiple: 0.5}
		}, "at least 1"},
	}
	for _, tc := range cases {
		c, b := dbContract(100000, 20000)
		tc.edit(&c, &b)
		if _, err := e.ProjectAccountValue(c, b); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("got %v, want an error containing %q", err, tc.want)
		}
	}
}

// Faces gives the same faces as FaceAt, for every kind of pattern and from
// before and after the projection start.
func TestFacesMatchesFaceAt(t *testing.T) {
	patterns := []*FacePattern{nil, {}, {ToPolicyYear: 3}, {MaxMultiple: 1.3}, {ToPolicyYear: 5, MaxMultiple: 1.2},
		{Simple: true, MaxMultiple: 1.4}, {Annual: true, ToPolicyYear: 2}, {ByPolicyYear: []float64{1, 0.7, 0.4}}}
	for i, p := range patterns {
		for _, g := range []float64{0.06, -0.04} {
			if p != nil && len(p.ByPolicyYear) > 0 {
				g = 0
			}
			for _, dur := range []int{0, 20, 50} {
				mp := ModelPoint{Face: 1000, FaceGrowth: g, DurationMonths: dur, Traditional: TraditionalTerms{FacePattern: p}}
				for _, from := range []int{0, dur} {
					got := make([]float64, 120)
					mp.Faces(from, got)
					for k, f := range got {
						if want := mp.FaceAt(from + k); !near(f, want, 1e-9) {
							t.Fatalf("pattern %d, g %v, duration %d, from %d: month %d face %v, want %v", i, g, dur, from, from+k, f, want)
						}
					}
				}
			}
		}
	}
}
