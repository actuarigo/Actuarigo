package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// selectTable has 2-year select rates of 0.002 and 0.004 and an ultimate
// rate of 0.01 at every age, so newly select lives are clearly healthier.
func selectTable(t *testing.T) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	for a := 0; a <= 120; a++ {
		addSelectTestRates(&sb, a, "0.002", "0.004", "0.01")
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("select", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// artRate is the test ART scale: 5 per 1,000 at age 40, rising 1 a year.
func artRate(age int) float64 { return float64(5 + age - 40) }

func pltBasis(t *testing.T, effectiveness, shockMax float64) *assumptions.Basis {
	b := basisWith(selectTable(t))
	b.DiscountRate = 0.05
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
	rates := make([]float64, 40) // ages 40-79
	for i := range rates {
		rates[i] = artRate(40 + i)
	}
	b.PostLevelTerm = &assumptions.PostLevelTerm{
		ARTPer1000:                 assumptions.Flat(assumptions.ARTScale{StartAge: 40, Rates: rates}),
		ShockLapsePerJumpRatio:     assumptions.Flat(0.03),
		ShockLapseMax:              assumptions.Flat(shockMax),
		DeteriorationEffectiveness: assumptions.Flat(effectiveness),
	}
	return b
}

// 10-year level term issued at 40, renewing on ART to 60. The first ART
// premium is 15 per 1,000 × 100,000 = 1,500 against a level 200: a jump
// ratio of 7.5 and a shock lapse of 0.03 × (7.5 − 1) = 19.5%.
var pltPolicy10 = ModelPoint{ID: "plt", IssueAge: 40, Face: 100000, PolicyCount: 100, PremiumMode: Annual, PayYears: 10, ModalPremium: 200, Traditional: TraditionalTerms{CoverageYears: 10, PLTToAge: 60}}

func TestPostLevelTermProjection(t *testing.T) {
	b := pltBasis(t, 1, 0.9)
	r, err := Project(pltPolicy10, b, Config{Product: ProductTerm, HorizonMonths: 300})
	if err != nil {
		t.Fatal(err)
	}
	levelOnly := pltPolicy10
	levelOnly.Traditional.PLTToAge = 0
	rl, err := Project(levelOnly, b, Config{Product: ProductTerm, HorizonMonths: 300})
	if err != nil {
		t.Fatal(err)
	}
	const shock, jump = 0.195, 7.5
	if !near(r.Summary.PLTJumpRatio, jump, 1e-12) || !near(r.Summary.PLTShockLapse, shock, 1e-12) {
		t.Fatalf("jump ratio %v shock %v, want %v and %v", r.Summary.PLTJumpRatio, r.Summary.PLTShockLapse, jump, shock)
	}
	c, l := r.Flows, rl.Flows

	// The level term is unchanged, apart from the shock lapse in its last month.
	for m := 0; m < 120; m++ {
		if c.InForce[m] != l.InForce[m] || c.Deaths[m] != l.Deaths[m] || c.Premiums[m] != l.Premiums[m] ||
			c.QxAnnual[m] != l.QxAnnual[m] || c.Deterioration[m] != 1 || c.ARTRate[m] != 0 {
			t.Fatalf("month %d differs from the level term", m)
		}
		if m < 119 && (c.ShockLapses[m] != 0 || c.Lapses[m] != l.Lapses[m]) {
			t.Fatalf("month %d: shock lapse before the jump", m)
		}
	}
	survivors := c.InForce[119] - c.Deaths[119] - l.Lapses[119]
	if !near(c.ShockLapses[119], shock*survivors, 1e-9) || !near(c.Lapses[119], l.Lapses[119]+c.ShockLapses[119], 1e-9) ||
		c.Expiries[119] != 0 || l.Expiries[119] != survivors {
		t.Fatalf("month 119: shock %v lapses %v expiries %v; want shock %v of %v survivors",
			c.ShockLapses[119], c.Lapses[119], c.Expiries[119], shock*survivors, survivors)
	}
	if !near(c.InForce[120], (1-shock)*survivors, 1e-9) {
		t.Fatalf("in force after the jump %v, want %v", c.InForce[120], (1-shock)*survivors)
	}

	// ART premiums by attained age, due on the annual mode.
	for py := 11; py <= 20; py++ {
		m, age := (py-1)*12, 40+py-1
		want := c.InForce[m] * artRate(age) / 1000 * 100000
		if !c.PremiumDue[m] || !near(c.Premiums[m], want, 1e-6) || c.ARTRate[m] != artRate(age) {
			t.Fatalf("policy year %d: premium %v rate %v, want %v at %v", py, c.Premiums[m], c.ARTRate[m], want, artRate(age))
		}
		for k := m + 1; k < m+12; k++ {
			if c.Premiums[k] != 0 {
				t.Fatalf("month %d: premium off the annual due date", k)
			}
		}
	}

	// Deterioration by conservation of deaths: base q is ultimate (0.01);
	// lapsers are select at 50 (0.002 then 0.004), then ultimate, so the extra
	// mortality is gone from the third post-level year.
	k := shock / (1 - shock)
	for _, y := range []struct {
		pltYear int
		q       float64
	}{{1, 0.01 + k*(0.01-0.002)}, {2, 0.01 + k*(0.01-0.004)}, {3, 0.01}, {10, 0.01}} {
		m := (10 + y.pltYear - 1) * 12
		if !near(c.QxAnnual[m], y.q, 1e-15) || !near(c.Deterioration[m], y.q/0.01, 1e-12) || l.QxAnnual[m] != 0.01 {
			t.Fatalf("post-level year %d: q %v factor %v, want %v", y.pltYear, c.QxAnnual[m], c.Deterioration[m], y.q)
		}
	}

	// Cover ends at age 60: the survivors expire, with no shock lapse.
	if c.Expiries[239] <= 0 || c.ShockLapses[239] != 0 || r.EndInForce != 0 {
		t.Fatalf("expiries at 60: %v, end in force %v", c.Expiries[239], r.EndInForce)
	}
	for m := 240; m < c.Len(); m++ {
		if c.InForce[m] != 0 || c.Premiums[m] != 0 || c.DeathBenefits[m] != 0 {
			t.Fatalf("month %d: activity after the post-level term", m)
		}
	}
	if r.PV.Premiums <= rl.PV.Premiums || r.PV.DeathBenefits <= rl.PV.DeathBenefits {
		t.Fatal("post-level term should add premiums and death benefits")
	}
}

func TestPostLevelTermEffectivenessAndCap(t *testing.T) {
	// Effectiveness 0: shock lapses still happen but mortality is unchanged.
	r, err := Project(pltPolicy10, pltBasis(t, 0, 0.9), Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	for m, d := range r.Flows.Deterioration {
		if d != 1 {
			t.Fatalf("month %d: deterioration %v with effectiveness 0", m, d)
		}
	}
	if r.Flows.ShockLapses[119] <= 0 {
		t.Fatal("no shock lapse")
	}

	// A jump ratio of 7.5 asks for 22.5%; a 10% cap holds it there.
	r, err = Project(pltPolicy10, pltBasis(t, 1, 0.10), Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.PLTShockLapse != 0.10 {
		t.Fatalf("shock lapse %v, want the 0.10 cap", r.Summary.PLTShockLapse)
	}
}

// A policy already past its level term at the valuation date pays ART
// premiums and keeps its deteriorated mortality; the shock is history.
func TestPostLevelTermInForceAtStart(t *testing.T) {
	mp := pltPolicy10
	mp.PremiumMode, mp.ModalPremium = Monthly, 200.0/12
	mp.DurationMonths = 125 // policy year 11, month 6
	r, err := Project(mp, pltBasis(t, 1, 0.9), Config{Product: ProductTerm, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	k := 0.195 / (1 - 0.195)
	if !near(c.QxAnnual[0], 0.01+k*0.008, 1e-15) || !near(c.QxAnnual[7], 0.01+k*0.006, 1e-15) {
		t.Fatalf("q %v then %v", c.QxAnnual[0], c.QxAnnual[7])
	}
	for m := 0; m < 240-125; m++ {
		age := 40 + c.PolicyYear[m] - 1
		if want := c.InForce[m] * artRate(age) / 1000 * 100000 / 12; !near(c.Premiums[m], want, 1e-9) || c.ShockLapses[m] != 0 {
			t.Fatalf("month %d: premium %v want %v, shock %v", m, c.Premiums[m], want, c.ShockLapses[m])
		}
	}
	if c.Expiries[240-125-1] <= 0 {
		t.Fatal("no expiry at age 60")
	}
}

// A fixed_pct level premium feeds the jump ratio: the first ART premium
// jumps from the premium module's last level annual premium, not from
// modal_premium. After the level term the policy pays ART whatever the
// premium type.
func TestPostLevelTermFixedPctLevelPremium(t *testing.T) {
	mp := pltPolicy10
	mp.PremiumMode = Quarterly
	mp.Premium = &PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnFace, PctByPolicyYear: []float64{0.001, 0.002, 0.0025}}
	r, err := Project(mp, pltBasis(t, 1, 0.9), Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	// Last level premium 0.0025 × 100,000 ÷ 4 = 62.50, so 250 a year against
	// a first ART premium of 1,500: a jump ratio of 6 and a shock of 0.03 × 5 = 15%.
	const jump, shock = 6.0, 0.15
	if !near(r.Summary.PLTJumpRatio, jump, 1e-12) || !near(r.Summary.PLTShockLapse, shock, 1e-12) || !near(r.Flows.JumpRatio[119], jump, 1e-12) {
		t.Fatalf("jump ratio %v (month 119: %v) shock %v, want %v and %v", r.Summary.PLTJumpRatio, r.Flows.JumpRatio[119], r.Summary.PLTShockLapse, jump, shock)
	}
	c := r.Flows
	for _, p := range []struct {
		m    int
		want float64 // per policy
	}{{0, 25}, {12, 50}, {117, 62.5}, {120, 375}, {123, 375}, {132, 16.0 / 1000 * 100000 / 4}} {
		if !c.PremiumDue[p.m] || !near(c.Premiums[p.m], c.InForce[p.m]*p.want, 1e-9) {
			t.Fatalf("month %d: premium %v, want %v per policy", p.m, c.Premiums[p.m], p.want)
		}
	}
}

func TestPostLevelTermValidation(t *testing.T) {
	b := pltBasis(t, 1, 0.9)
	cfg := Config{Product: ProductTerm, HorizonMonths: 12}
	for _, c := range []struct {
		name string
		edit func(*ModelPoint, *assumptions.Basis)
		want string
	}{
		{"no basis", func(mp *ModelPoint, b *assumptions.Basis) { b.PostLevelTerm = nil }, "no post_level_term"},
		{"whole life", func(mp *ModelPoint, b *assumptions.Basis) { mp.Traditional.CoverageYears = 0 }, "needs a level term"},
		{"before level end", func(mp *ModelPoint, b *assumptions.Basis) { mp.Traditional.PLTToAge = 50 }, "must be after the level term"},
		{"short pay", func(mp *ModelPoint, b *assumptions.Basis) { mp.PayYears = 5 }, "level premiums for the whole level term"},
		{"no premium", func(mp *ModelPoint, b *assumptions.Basis) { mp.ModalPremium = 0 }, "positive level modal_premium"},
		{"growth", func(mp *ModelPoint, b *assumptions.Basis) { mp.FaceGrowth = 0.02 }, "level face only"},
		{"rates end", func(mp *ModelPoint, b *assumptions.Basis) { mp.Traditional.PLTToAge = 81 }, "ART rates cover ages 40-79"},
		{"negative", func(mp *ModelPoint, b *assumptions.Basis) { mp.Traditional.PLTToAge = -1 }, "must not be negative"},
	} {
		mp, bc := pltPolicy10, *b
		c.edit(&mp, &bc)
		if _, err := Project(mp, &bc, cfg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}

func TestPLTToAgeRead(t *testing.T) {
	fields := strings.NewReplacer("{value: single}", "{value: annual}", "pay_years:     {value: 1}", "pay_years:     {value: 10}").Replace(minimalFields) +
		"  coverage_years:  {position: 7}\n  plt_to_age: {position: 8}\n"
	layout := writeTemp(t, "l.yaml", "name: plt test\nfile: {type: delimited, delimiter: pipe, header: false}\n"+fields)
	l, err := LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("P1|1|40|20200315|1|1800|10|95\nP2|1|40|20200315|1|1800|10|\n"), l, ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	if mps[0].Traditional.PLTToAge != 95 || !mps[0].HasPLT() || mps[0].EndMonths() != 660 || mps[0].CoverageMonths() != 120 ||
		mps[1].HasPLT() || mps[1].EndMonths() != 120 {
		t.Fatalf("read %+v", mps)
	}
}

func TestJumpRatioLapseModes(t *testing.T) {
	survivors := func(c CashFlows, m int) float64 { return c.InForce[m] - c.Deaths[m] - (c.Lapses[m] - c.ShockLapses[m]) }

	// every_jump: each ART anniversary shock-lapses at 0.03 × (ART(x) / ART(x − 1) − 1).
	b := pltBasis(t, 1, 0.9)
	b.PostLevelTerm.JumpLapse = assumptions.EveryJump
	r, err := Project(pltPolicy10, b, Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	if !near(c.JumpRatio[119], 7.5, 1e-12) || !near(c.ShockLapses[119], 0.195*survivors(c, 119), 1e-9) {
		t.Fatalf("first jump: ratio %v shock %v", c.JumpRatio[119], c.ShockLapses[119])
	}
	for py := 11; py < 20; py++ {
		m, age := py*12-1, 40+py // jump into the ART rate at age at the end of policy year py
		ratio := artRate(age) / artRate(age-1)
		if !near(c.JumpRatio[m], ratio, 1e-12) || !near(c.ShockLapses[m], 0.03*(ratio-1)*survivors(c, m), 1e-9) {
			t.Fatalf("policy year %d: ratio %v shock %v, want %v and %v", py, c.JumpRatio[m], c.ShockLapses[m], ratio, 0.03*(ratio-1)*survivors(c, m))
		}
		if c.ShockLapses[m-1] != 0 || c.JumpRatio[m-1] != 0 {
			t.Fatalf("month %d: shock off the anniversary", m-1)
		}
	}
	if c.ShockLapses[239] != 0 || c.JumpRatio[239] != 0 {
		t.Fatalf("no jump at the end of cover: ratio %v shock %v", c.JumpRatio[239], c.ShockLapses[239])
	}
	// Deterioration still comes from the first jump only.
	first, err := Project(pltPolicy10, pltBasis(t, 1, 0.9), Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	if c.QxAnnual[120] != first.Flows.QxAnnual[120] {
		t.Fatalf("deterioration %v, want %v", c.QxAnnual[120], first.Flows.QxAnnual[120])
	}
	// first_jump (the default) shows later ratios but takes no shock there.
	if fc := first.Flows; !near(fc.JumpRatio[131], 16.0/15, 1e-12) || fc.ShockLapses[131] != 0 {
		t.Fatalf("first_jump: ratio %v shock %v at policy year 11", fc.JumpRatio[131], fc.ShockLapses[131])
	}

	// none: no shock lapses and no deterioration.
	b.PostLevelTerm.JumpLapse = assumptions.NoJumpLapse
	r, err = Project(pltPolicy10, b, Config{Product: ProductTerm, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < 240; m++ {
		if r.Flows.ShockLapses[m] != 0 || r.Flows.Deterioration[m] != 1 {
			t.Fatalf("none: month %d shock %v deterioration %v", m, r.Flows.ShockLapses[m], r.Flows.Deterioration[m])
		}
	}
	if r.Summary.PLTShockLapse != 0 || !near(r.Summary.PLTJumpRatio, 7.5, 1e-12) {
		t.Fatalf("none: summary shock %v ratio %v", r.Summary.PLTShockLapse, r.Summary.PLTJumpRatio)
	}
}

func TestLapseScalarAndAdditiveInProjection(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10, 0.05})
	b.LapseScalar, b.LapseAdditive = assumptions.Flat(2.0), assumptions.Flat(0.01)
	r, err := Project(ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, Traditional: TraditionalTerms{CoverageYears: 10}}, b, Config{Product: ProductTerm, HorizonMonths: 13})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	if c.WxBase[0] != 0.10 || !near(c.WxAnnual[0], 0.21, 1e-15) || !near(c.WxAnnual[12], 0.11, 1e-15) {
		t.Fatalf("wx base %v annual %v, %v", c.WxBase[0], c.WxAnnual[0], c.WxAnnual[12])
	}
	if !near(c.InForce[12], 0.79, 1e-12) || r.Summary.LapseScalar != 2 || r.Summary.PaidUpLapseScalar != 1 {
		t.Fatalf("in force after 1 year %v, want 0.79; summary %+v", c.InForce[12], r.Summary)
	}
}
