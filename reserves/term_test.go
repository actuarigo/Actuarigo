package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// termValues independently computes, for a level face of 1000 on the 1980
// CSO male table (UDD) at the given rate, the PV at each policy month k of
// death benefits to the end of cover and of 1 a year of annual premium over
// the pay period. Index K (end of cover) is 0.
func termValues(t *testing.T, age, coverYears, payYears int, rate float64) (pvb, ann []float64) {
	t.Helper()
	tbl, err := loadValuationTable("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	K := coverYears * 12
	v := math.Pow(1+rate, -1.0/12)
	pvb, ann = make([]float64, K+1), make([]float64, K+1)
	for k := 0; k < K; k++ {
		surv := 1.0
		for m := k; m < K; m++ {
			qa := maleBlock(t, tbl).Qx(age+m/12, 1)
			qm := math.Min(1, (qa/12)/(1-float64(m%12)*qa/12))
			if m%12 == 0 && m < payYears*12 {
				ann[k] += surv * math.Pow(v, float64(m-k))
			}
			pvb[k] += surv * qm * 1000 * math.Pow(v, float64(m-k)+0.5)
			surv *= 1 - qm
		}
	}
	return pvb, ann
}

func issued(mp projection.ModelPoint) projection.ModelPoint {
	mp.IssueDate, _ = yamlx.ParseDate("2026-01-01")
	if mp.ID == "" {
		mp.ID = "t"
	}
	if mp.Sex == 0 && mp.IssueAge == 0 {
		mp.IssueAge = 50
	}
	if mp.Face == 0 {
		mp.Face = 1000
	}
	mp.PolicyCount = 1
	return mp
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func termPolicy(age, coverYears, payYears int) projection.ModelPoint {
	return issued(projection.ModelPoint{IssueAge: age, PremiumMode: projection.Annual, PayYears: payYears, ModalPremium: 5, Traditional: projection.TraditionalTerms{CoverageYears: coverYears}})
}

func TestShortTermHasNoCashValues(t *testing.T) {
	r := loadNF(t)
	s := nfSchedule(t, r, termPolicy(50, 10, 10), 120)
	for k, cv := range s.CashValue {
		if cv != 0 {
			t.Fatalf("month %d: cash value %v on exempt 10-year term", k, cv)
		}
	}
}

func TestTermExemptionLimits(t *testing.T) {
	r := loadNF(t)
	cases := []struct {
		name   string
		mp     projection.ModelPoint
		exempt bool
	}{
		{"10-year term to 60", termPolicy(50, 10, 10), true},
		{"20-year term to 70", termPolicy(50, 20, 20), true},
		{"30-year term", termPolicy(40, 30, 30), false},
		{"20-year term to 75", termPolicy(55, 20, 20), false},
		{"whole life", termPolicy(50, 0, 20), false},
	}
	growing := termPolicy(50, 10, 10)
	growing.FaceGrowth = 0.02
	single := termPolicy(50, 10, 1)
	single.PremiumMode = projection.Single
	cases = append(cases, struct {
		name   string
		mp     projection.ModelPoint
		exempt bool
	}{"growing 10-year term", growing, false}, struct {
		name   string
		mp     projection.ModelPoint
		exempt bool
	}{"10-pay 20-year term at 45", termPolicy(45, 20, 10), false}, struct {
		name   string
		mp     projection.ModelPoint
		exempt bool
	}{"single-premium 10-year term at 50", single, false})
	decreasing := termPolicy(50, 10, 10)
	decreasing.Traditional.FacePattern = &projection.FacePattern{ByPolicyYear: []float64{1, 0.9, 0.8}}
	stepUp := termPolicy(50, 10, 10)
	stepUp.Traditional.FacePattern = &projection.FacePattern{ByPolicyYear: []float64{1, 1.2}}
	cases = append(cases, struct {
		name   string
		mp     projection.ModelPoint
		exempt bool
	}{"decreasing 10-year term", decreasing, true}, struct {
		name   string
		mp     projection.ModelPoint
		exempt bool
	}{"stepped-up 10-year term", stepUp, false})
	for _, c := range cases {
		if got := r.termExempt(&c.mp); got != c.exempt {
			t.Errorf("%s: exempt %v, want %v", c.name, got, c.exempt)
		}
	}
}

// Long term gets SNFL minimum cash values on the term's own benefits.
func TestLongTermCashValues(t *testing.T) {
	r := loadNF(t)
	mp := termPolicy(40, 30, 30)
	s := nfSchedule(t, r, mp, 400)
	pvb, ann := termValues(t, 40, 30, 30, 0.045)
	nlp := pvb[0] / ann[0]
	E := 0.01*1000 + 1.25*math.Min(nlp, 0.04*1000)
	ap := (pvb[0] + E) / ann[0]
	if !near(s.AdjustedPremium, ap, 1e-9) {
		t.Fatalf("adjusted premium %v, want %v", s.AdjustedPremium, ap)
	}
	for _, k := range []int{0, 60, 180, 300, 359} {
		if want := math.Max(0, pvb[k]-ap*ann[k]); !near(s.CashValue[k], want, 1e-9) {
			t.Errorf("month %d: cash value %v, want %v", k, s.CashValue[k], want)
		}
	}
	if s.CashValue[180] <= 0 {
		t.Error("30-year term should have a cash value mid-term")
	}
	for k := 360; k <= 400; k++ {
		if s.CashValue[k] != 0 {
			t.Fatalf("month %d: values after cover ended", k)
		}
	}
}

// For term shorter than 10 years the average amount is over the term only.
func TestShortTermAverageAmount(t *testing.T) {
	r := loadNF(t)
	// Growing face, so not exempt; 5 years of cover.
	mp := termPolicy(50, 5, 5)
	mp.FaceGrowth = 0.10
	s := nfSchedule(t, r, mp, 60)
	if math.IsNaN(s.AdjustedPremium) || s.AdjustedPremium <= 0 {
		t.Fatalf("adjusted premium %v", s.AdjustedPremium)
	}
	// Rebuild: the average face over 5 years of a face growing 10% a year.
	avg := 0.0
	for y := 0; y < 5; y++ {
		avg += 1000 * math.Pow(1.1, float64(y))
	}
	avg /= 5
	st, err := buildStream(&mp, &r.bands[0], 0, true, deathMidMonth)
	if err != nil {
		t.Fatal(err)
	}
	A, an := st.pvBenefits(st.K), st.premiumAnnuity(&mp, 5, false)
	want := (A + 0.01*avg + 1.25*math.Min(A/an, 0.04*avg)) / an
	if !near(s.AdjustedPremium, want, 1e-9) {
		t.Fatalf("adjusted premium %v, want %v", s.AdjustedPremium, want)
	}
}

// The valuation stream takes the face from the face pattern, back to issue
// for a policy in force, unless face growth is left out.
func TestStreamFollowsFacePattern(t *testing.T) {
	r := loadNF(t)
	mp := termPolicy(50, 5, 5)
	mp.Face, mp.DurationMonths = 900, 14 // policy year 2
	mp.Traditional.FacePattern = &projection.FacePattern{ByPolicyYear: []float64{1, 0.9, 0.8}}
	st, err := buildStream(&mp, &r.bands[0], 0, true, deathMidMonth)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[int]float64{0: 1000, 11: 1000, 12: 900, 30: 800, 59: 800} {
		if st.face[k] != want || st.db[k] != want {
			t.Errorf("month %d: face %v, death benefit %v, want %v", k, st.face[k], st.db[k], want)
		}
	}
	// The schedule is contractual: in the stream without face growth too.
	st, err = buildStream(&mp, &r.bands[0], 0, false, deathMidMonth)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[int]float64{0: 1000, 11: 1000, 12: 900, 30: 800, 59: 800} {
		if st.face[k] != want || st.db[k] != want {
			t.Errorf("without face growth, month %d: face %v, death benefit %v, want %v", k, st.face[k], st.db[k], want)
		}
	}

	// Non-guaranteed growth left out: the issue face throughout, whatever
	// the valuation date.
	g := termPolicy(50, 5, 5)
	g.FaceGrowth, g.DurationMonths = 0.03, 14
	g.Face = 1000 * math.Pow(1.03, 14.0/12)
	st, err = buildStream(&g, &r.bands[0], 0, false, deathMidMonth)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []int{0, 14, 59} {
		if !near(st.face[k], 1000, 1e-9) {
			t.Errorf("growth left out, month %d: face %v, want the issue face 1000", k, st.face[k])
		}
	}
}

// A return of premium paid at expiry is a pure endowment at the end of
// cover: the face on death, the premiums paid back at K, in A and the cash
// values; the cash value at K is that return.
func TestROPAtExpiryStream(t *testing.T) {
	r := loadNF(t)
	mp := termPolicy(40, 20, 20)
	mp.Traditional.ROP, mp.Traditional.ROPYears, mp.Traditional.ROPPaidOn, mp.Traditional.ROPPct = true, 20, projection.ROPAtExpiry, 0.5
	st, err := buildStream(&mp, &r.bands[0], 0, true, deathMidMonth)
	if err != nil {
		t.Fatal(err)
	}
	if st.K != 240 || !near(st.ropEndow, 0.5*20*5, 1e-12) || st.db[0] != 1000 || st.db[239] != 1000 {
		t.Fatalf("K %d, return %v, death benefits %v %v", st.K, st.ropEndow, st.db[0], st.db[239])
	}
	plain := termPolicy(40, 20, 20)
	ps, err := buildStream(&plain, &r.bands[0], 0, true, deathMidMonth)
	if err != nil {
		t.Fatal(err)
	}
	surv, disc := 1.0, 1.0
	for k := 0; k < st.K; k++ {
		surv *= 1 - st.q[k]
		disc *= st.v
	}
	if !near(st.pvBenefits(st.K), ps.pvBenefits(ps.K)+surv*disc*st.ropEndow, 1e-12) {
		t.Fatalf("A %v, want the term's %v + the endowment's PV", st.pvBenefits(st.K), ps.pvBenefits(ps.K))
	}
	s := nfSchedule(t, r, mp, 240)
	if !near(s.CashValue[240], st.ropEndow, 1e-12) || s.CashValue[120] <= 0 {
		t.Fatalf("cash value at expiry %v, mid-term cash value %v", s.CashValue[240], s.CashValue[120])
	}
}

// maleBlock is a keyed table's male block.
func maleBlock(t *testing.T, tbl *assumptions.SelectUltimateTable) *assumptions.SelectUltimateTable {
	t.Helper()
	b, err := tbl.For("", assumptions.TableKey{Sex: assumptions.Male})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Past the valuation table's end (1980 CSO's last age 99) a whole life
// policy still in force on its experience table holds the face: the cash
// value is the face.
func TestTableEndHoldsFace(t *testing.T) {
	r := loadNF(t)
	mp := termPolicy(80, 0, 10)
	mp.Face = 10000
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 252)}
	if err := r.PolicyValues(&mp, &s); err != nil {
		t.Fatal(err)
	}
	if !near(s.CashValue[239], 9981.68, 0.01) {
		t.Errorf("month 239: cash value %.2f, want 9981.68", s.CashValue[239])
	}
	for k := 240; k <= 251; k++ {
		if s.CashValue[k] != 10000 {
			t.Errorf("month %d: cash value %v, want 10000", k, s.CashValue[k])
		}
	}
}
