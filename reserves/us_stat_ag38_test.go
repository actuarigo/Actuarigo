package reserves

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// Hand-calculated on B2=100, D2=20, NSP=300, full funding balance=200.
// 8B+ divide the denominator by .93. No Go valuation code supplies the expectations.
func TestAG38Steps(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		section                      ag38Section
		funding, charge, ratio, b, d float64
	}{
		{"no prefunding", ag38E, 0, 0, 0.5, 100, 20},
		{"half funded A", ag38A, 100, 0, 0.5, 200, 10},
		{"half funded B", ag38B, 100, 0, 0.5, 193, 10.7},
		{"half funded C", ag38C, 100, 0, 0.5, 193, 10.7},
		{"half funded E", ag38E, 100, 0, 0.5, 193, 10.7},
		{"full funded E", ag38E, 200 / 0.93, 0, 0.5, 300, 0},
		{"ratio capped E", ag38E, 1000, 0, 0.5, 300, 0},
		{"A no ratio cap but NSP ceiling", ag38A, 1000, 0, 0.5, 300, 0},
		{"A full surrender charge", ag38A, 100, 40, 0.5, 160, 10},
		{"C scaled surrender charge", ag38C, 100, 40, 0.5, 173, 10.7},
		{"B fully funded no surrender charge", ag38B, 200 / 0.93, 40, 0.5, 300, 0},
		{"C fully funded surrender charge", ag38C, 200 / 0.93, 40, 0.5, 280, 0},
		{"E floor still applies Step 9", ag38E, 100, 1000, 0.5, 109.3, 10.7},
		{"C floor retains pair", ag38C, 100, 1000, .5, 100, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, d := ag38Steps(tc.section, 100, 20, 300, tc.funding, 200, tc.charge, tc.ratio)
			ag38Equal(t, "basic", b, tc.b, 1e-12)
			ag38Equal(t, "deficiency", d, tc.d, 1e-12)
		})
	}
	b, d := ag38Steps(ag38E, 300, 20, 100, 100, 200, 0, 1)
	if math.Abs(b-309.3) > 1e-10 || math.Abs(d-10.7) > 1e-10 {
		t.Fatalf("8E floor must retain total but apply Step 9: %v %v", b, d)
	}
	b, d = ag38Steps(ag38E, 100, 20, 300, 10, 0, 0, .5)
	ag38Equal(t, "zero denominator cannot promote funding", b, 100, 1e-12)
	ag38Equal(t, "zero denominator retains deficiency", d, 20, 1e-12)
	for _, s := range []ag38Section{ag38A, ag38B, ag38C, ag38E} {
		previous := 0.0
		for funding := 0.0; funding <= 300; funding += 1 {
			b, d := ag38Steps(s, 100, 20, 300, funding, 200, 0, 1)
			if b+d < previous-1e-10 || b < 0 || d < 0 {
				t.Fatalf("%s: funding %v: %v, %v", s, funding, b, d)
			}
			previous = b + d
		}
	}
}

func TestAG38CatchUp(t *testing.T) {
	b, d := ag38CatchUp(100, 20, 30)
	ag38Equal(t, "basic share", b, 75, 1e-12)
	ag38Equal(t, "deficiency share", d, 15, 1e-12)
	for _, amount := range []float64{120, 200} {
		b, d = ag38CatchUp(100, 20, amount)
		if b != 0 || d != 0 {
			t.Fatal(b, d)
		}
	}
	b, d = ag38CatchUp(0, 0, 10)
	if b != 0 || d != 0 {
		t.Fatal(b, d)
	}
}

func TestAG38RoutingAndOptions(t *testing.T) {
	for _, tc := range []struct {
		date    string
		section ag38Section
	}{
		{"2000-01-01", ag38Step2}, {"2002-12-31", ag38Step2}, {"2020-01-01", ag38Legacy}, {"2003-01-01", ag38A}, {"2005-06-30", ag38A}, {"2005-07-01", ag38B},
		{"2006-12-31", ag38B}, {"2007-01-01", ag38C}, {"2012-12-31", ag38C},
		{"2013-01-01", ag38E}, {"2019-12-31", ag38E},
	} {
		got, err := (ag38Options{method: "method_i_design_2"}).section(date(t, tc.date))
		if err != nil || got != tc.section {
			t.Fatalf("%s: %s %v", tc.date, got, err)
		}
	}
	for _, tc := range []struct {
		opts       ag38Options
		date, want string
	}{
		{ag38Options{}, "2013-01-01", "ag38_method"},
		{ag38Options{method: "method_ii"}, "2013-01-01", "not implemented"},
	} {
		_, err := tc.opts.section(date(t, tc.date))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	for _, tc := range []struct {
		product, key string
		value        any
	}{
		{projection.ProductUL, "ag38_method", 42},
		{projection.ProductUL, "ag38_method", "method_ii"},
		{projection.ProductUL, "ag38_method", "method_i_design_3"},
		{projection.ProductUL, "ag38_method", "mistyped"},
		{projection.ProductUL, "vm20_elected", "true"},
		{projection.ProductUL, "ag38_adoption_date", "bad"},
		{projection.ProductTerm, "ag38_method", "method_i_design_1"},
	} {
		var o usStatLifeOptions
		if errs := o.parseAG38("options", tc.product, map[string]any{tc.key: tc.value}, false); len(errs) == 0 {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

func TestAG38ShadowZeroToZeroAndFunding(t *testing.T) {
	// No mortality, 120 annual fee, 10% load and 5% interest: annual minimum
	// is 120/.9 and two-year fully funding shadow balance is 120+120/1.05.
	g := assumptions.PolicySecondaryGuarantee{
		SecondaryGuarantee: &assumptions.SecondaryGuarantee{Name: "shadow", Kind: assumptions.SGShadowAccount, CatchUp: true, COIRateBasis: assumptions.COIAnnualDividedBy12},
		PolicyFeeMonthly:   10, PremiumLoad: assumptions.RepeatingVector{.1},
		CreditedRate: assumptions.SGRate{ByPolicyYear: assumptions.RepeatingVector{.05}},
		COIByAge:     assumptions.AgeRates{Rates: make([]float64, 121)},
	}
	mp := ulsgPoint(t)
	ul := &assumptions.PolicyUniversalLife{UniversalLife: &assumptions.UniversalLife{}}
	gross, err := ag38Premiums(g, ul, &mp, 2)
	if err != nil {
		t.Fatal(err)
	}
	for y := 1; y <= 2; y++ {
		ag38Equal(t, "minimum premium", gross[y], 10*(1-math.Pow(1.05, -1))/(1-math.Pow(1.05, -1.0/12))/.9, 1e-12)
	}
	roll, err := projection.ShadowGuaranteeReserveRoll(g, ul, &mp)
	if err != nil {
		t.Fatal(err)
	}
	full := 0.0
	for m := 23; m >= 0; m-- {
		full, err = ag38Solve(func(av float64) (float64, error) { return roll(av, 0, m) }, full, mp.Face)
		if err != nil {
			t.Fatal(err)
		}
	}
	expected := 10 * (1 - math.Pow(1.05, -2)) / (1 - math.Pow(1.05, -1.0/12))
	ag38Equal(t, "monthly fully funding balance", full, expected, 1e-12)
	av := full
	for m := range 24 {
		av, err = roll(av, 0, m)
		if err != nil {
			t.Fatal(err)
		}
		if av < -1e-9 {
			t.Fatal(av)
		}
	}
	ag38Equal(t, "full funding terminal", av, 0, 1e-10)
	for y := range 2 {
		av = 0
		for m := range 12 {
			p := 0.0
			if m == 0 {
				p = gross[y+1]
			}
			av, err = roll(av, p, 12*y+m)
			if err != nil {
				t.Fatal(err)
			}
		}
		ag38Equal(t, "monthly zero-to-zero", av, 0, 1e-10)
	}
}

// Existing engine fixture: changing only the opening cumulative premiums
// increases the SG reserve toward the NSP, leaving the Model 585 component alone.
func TestAG38PrefundingThroughEngine(t *testing.T) {
	mp := ulsgPoint(t)
	due, paid := 24000.0, 26400.0
	mp.UniversalLife.SGMinimumDue = []*float64{&due}
	mp.UniversalLife.SGPremiumsPaid = []*float64{&paid}
	base, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 24)
	if err != nil {
		t.Fatal(err)
	}
	paid = 240000
	funded, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 24)
	if err != nil {
		t.Fatal(err)
	}
	if funded.Summary.OpeningReserve <= base.Summary.OpeningReserve {
		t.Fatalf("opening reserve %v <= %v", funded.Summary.OpeningReserve, base.Summary.OpeningReserve)
	}
	moved := false
	for m := range funded.Flows.Reserves {
		a, b := base.Flows.ULStat, funded.Flows.ULStat
		ag38Equal(t, "585 unchanged", a.UL585[m], b.UL585[m], 1e-12)
		if b.SGBasic[m]+b.SGDeficiency[m] < a.SGBasic[m]+a.SGDeficiency[m]-1e-8 {
			t.Fatalf("month %d: funded reserve decreased", m)
		}
		moved = moved || b.SGBasic[m] > a.SGBasic[m]+1e-6
	}
	if !moved {
		t.Fatal("prefunding did not move the SG reserve")
	}
	ag38Equal(t, "opening funding", funded.Summary.SG.OpeningFunding, paid-due, 1e-12)
}

func TestAG38OpeningDoesNotUseFirstProjectedTest(t *testing.T) {
	// Failure during the first projected month must not remove an unexpired
	// guarantee at the opening valuation date.
	mp := ulsgPoint(t)
	due, paid := 24000.0, 24000.0
	mp.UniversalLife.SGMinimumDue = []*float64{&due}
	mp.UniversalLife.SGPremiumsPaid = []*float64{&paid}
	mp.ModalPremium = 0
	r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 12)
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.SG.Guarantees[0].Pass[0] != 0 {
		t.Fatal("setup: first projected test did not fail")
	}
	if r.Summary.OpeningReserve <= 0 {
		t.Fatal("opening guarantee lost due to future failed test")
	}
}

func TestAG38CandidatePairAndExpiry(t *testing.T) {
	me := lifeMonthEnd{reserve: []float64{120, 120, 120, 120, 120, 120, 120, 120, 120, 120, 120, 120, 120}, deficiency: []float64{20, 20, 20, 20, 20, 20, 20, 20, 20, 20, 20, 20, 20}}
	a := ag38Valuation{section: ag38E, candidates: []ag38Candidate{
		{end: 1, step2: me, terminal: me, nsp: []float64{300, 0}, full: append([]float64{200}, make([]float64, 12)...), nlpRatio: 1},
		{end: 1, step2: me, terminal: me, nsp: []float64{200, 0}, full: append([]float64{10}, make([]float64, 12)...), nlpRatio: 1},
	}}
	b, d := a.at(0, 100, 0)
	// First total=203.7, second total=200. Select the first pair as a whole.
	ag38Equal(t, "winner basic", b, 193, 1e-12)
	ag38Equal(t, "winner deficiency", d, 10.7, 1e-12)
	b, d = a.at(12, 100, 0)
	if b != 0 || d != 0 {
		t.Fatal("expired", b, d)
	}
	a.catchUp = true
	b, d = a.at(0, -30, 0)
	ag38Equal(t, "catch-up total", b+d, 90, 1e-12)
	if math.IsNaN(b + d) {
		t.Fatal("nonfinite")
	}
}

func ag38Equal(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > tol*math.Max(1, math.Abs(want)) {
		t.Errorf("%s: got %.15g, want %.15g", name, got, want)
	}
}

func TestAG38ShadowAndCumulativeThroughEngine(t *testing.T) {
	for _, tc := range []struct {
		file, method string
		shadow       bool
	}{
		{"ag38_shadow.yaml", "method_i_design_1", true},
		{"ag38_cumulative.yaml", "method_i_design_2", false},
	} {
		t.Run(tc.file, func(t *testing.T) {
			exp, err := assumptions.LoadBasis("../testdata/us_stat/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
			if err != nil {
				t.Fatal(err)
			}
			b.products[projection.ProductUL][0].life.ag38.method = tc.method
			rb := &USStat{basis: b, product: projection.ProductUL}
			run := func(funding float64) projection.Result {
				t.Helper()
				mp := ulsgPoint(t)
				mp.AccountValue.Value = 20000
				if tc.shadow {
					mp.UniversalLife.ShadowAccountValues = []*float64{&funding}
				} else {
					paid, due := funding+20000, 20000.0
					mp.UniversalLife.SGPremiumsPaid = []*float64{&paid}
					mp.UniversalLife.SGMinimumDue = []*float64{&due}
				}
				e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductUL, HorizonMonths: 24, ValuationDate: date(t, "2026-01-31")})
				if err != nil {
					t.Fatal(err)
				}
				e.SetReserveBasis(rb)
				r, err := e.Project(mp)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			r := run(30000)
			ag38Equal(t, "opening funding", r.Summary.SG.OpeningFunding, 30000, 1e-12)
			pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
			if err != nil {
				t.Fatal(err)
			}
			v, err := newULValuation(&r.Summary, pb, r.Summary.ModelPoint.DurationMonths+24)
			if err != nil {
				t.Fatal(err)
			}
			for m := range r.Flows.Reserves {
				count := inForceAtEnd(&r.Flows, m)
				if count <= 0 {
					continue
				}
				f, err := ag38Funding(&r.Summary, &r.Flows, 0, m, count)
				if err != nil {
					t.Fatal(err)
				}
				if !tc.shadow {
					g := r.Flows.SG.Guarantees[0]
					ag38Equal(t, "month-end funding interest", f, (g.PremiumsPaid[m]-g.MinimumDue[m])*math.Pow(1.03, 1.0/12), 1e-12)
				}
				av := r.Flows.AccountValue[m] / count
				basic, def := v.guarantees[0].ag38.at(r.Summary.ModelPoint.DurationMonths+m+1, f, av)
				ag38Equal(t, "basic output per survivor", r.Flows.ULStat.SGBasic[m]/count, basic, 1e-12)
				ag38Equal(t, "deficiency output per survivor", r.Flows.ULStat.SGDeficiency[m]/count, def, 1e-12)
			}
			caught := run(-500)
			if caught.Summary.OpeningReserve <= 0 {
				t.Fatal("catch-up guarantee not valued at opening")
			}
		})
	}
}

// An annual minimum premium covers the monthly requirements in the current
// policy year. It is not additional prefunding at any month-end or opening.
func TestAG38MinimumPremiumNoPrefundingBetweenAnniversaries(t *testing.T) {
	for _, issue := range []string{"2001-06-01", "2003-06-01", "2006-06-01", "2008-06-01", "2016-06-01"} {
		t.Run(issue, func(t *testing.T) {
			mp := ulsgPoint(t)
			mp.IssueDate = date(t, issue)
			r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 24)
			if err != nil {
				t.Fatal(err)
			}
			b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
			if err != nil {
				t.Fatal(err)
			}
			pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
			if err != nil {
				t.Fatal(err)
			}
			start := r.Summary.ModelPoint.DurationMonths
			v, err := newULValuation(&r.Summary, pb, start+24)
			if err != nil {
				t.Fatal(err)
			}
			expected := func(k int) float64 {
				if k%12 == 0 {
					return 0
				}
				return 2400 * float64(12-k%12) / 12
			}
			ag38Equal(t, "opening contract balance", r.Summary.SG.OpeningFunding, expected(start), 1e-10)
			for y, value := range v.guarantees[0].ag38.funding {
				if !math.IsNaN(value) {
					ag38Equal(t, fmt.Sprintf("minimum anniversary %d", y), value, 0, 1e-8)
				}
			}
			for m := range r.Flows.Reserves {
				count := inForceAtEnd(&r.Flows, m)
				if count <= 0 {
					continue
				}
				k := start + m + 1
				funding, err := ag38Funding(&r.Summary, &r.Flows, 0, m, count)
				if err != nil {
					t.Fatal(err)
				}
				ag38Equal(t, "monthly contract balance", funding, expected(k), 1e-10)
				pair := r.Flows.ULStat.SGBasic[m] + r.Flows.ULStat.SGDeficiency[m]
				ag38Equal(t, "no prefunding retains Step 2", pair/count, v.guarantees[0].ag38.candidates[0].step2.reserve[k], 1e-10)
			}
		})
	}
}

func TestAG38Pre2003AndAdoptionUseOnlyStep2(t *testing.T) {
	for _, tc := range []struct{ issue, adoption string }{{"2001-06-01", "2000-01-01"}, {"2003-06-01", "2004-01-01"}} {
		o := ag38Options{adoption: date(t, tc.adoption)}
		section, err := o.section(date(t, tc.issue))
		if err != nil || section != ag38Step2 {
			t.Fatal(section, err)
		}
		me := lifeMonthEnd{reserve: make([]float64, 13), deficiency: make([]float64, 13)}
		for i := range me.reserve {
			me.reserve[i] = 120
			me.deficiency[i] = 20
		}
		a := ag38Valuation{section: section, catchUp: true, candidates: []ag38Candidate{{end: 1, step2: me}}}
		b, d := a.at(1, 1000000, 0)
		ag38Equal(t, "only Step 2 basic", b, 100, 1e-12)
		ag38Equal(t, "only Step 2 deficiency", d, 20, 1e-12)
		b, d = a.at(1, -30, 0)
		ag38Equal(t, "section 7 basic", b, 75, 1e-12)
		ag38Equal(t, "section 7 deficiency", d, 15, 1e-12)
	}
}

func TestAG38MethodIIRefusalFollowsRecordRoute(t *testing.T) {
	bands, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, band := range bands.products[projection.ProductUL] {
		band.life.ag38.method = "method_ii"
	}
	rb := &Basis{ReserveBasis: &USStat{basis: bands, product: projection.ProductUL}}
	contract, err := assumptions.LoadBasis("../testdata/us_stat/fixture_ulsg.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		issue   string
		sg      bool
		refused bool
	}{
		{"2016-06-01", true, true},
		{"2016-06-01", false, false},
		{"2021-06-01", true, false},
		{"2002-06-01", true, false},
	} {
		mp := ulsgPoint(t)
		mp.IssueDate = date(t, tc.issue)
		terms, err := contract.For(mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		if !tc.sg {
			terms.UniversalLife.SecondaryGuarantees = nil
		}
		r := rb.RecordRefusal(&mp, func() (*assumptions.PolicyBasis, bool) { return &terms, true })
		if (r != nil) != tc.refused || r != nil && r.Feature != "Method II" {
			t.Errorf("issue %s, guarantee %v: refusal %v, want Method II refusal %v", tc.issue, tc.sg, r, tc.refused)
		}
	}
}

func TestAG38TimingCompatibilityAndPerPlanClassification(t *testing.T) {
	r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", ulsgPoint(t), 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, timing := range []string{timingInterpolated, timingInterpolatedUnearned, timingMean, timingMidTerminal} {
		b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		o := b.products[projection.ProductUL][0].life
		o.tm.convention = timing
		o.ag38.method = ""
		o.ag38.byPlan = map[string]string{r.Summary.ModelPoint.PlanCode: "method_i_design_2"}
		pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
		if err != nil {
			t.Fatal(err)
		}
		v, err := newULValuation(&r.Summary, pb, 144)
		if err != nil {
			t.Fatalf("%s: %v", timing, err)
		}
		k := r.Summary.ModelPoint.DurationMonths + 1
		basic, def := v.guarantees[0].ag38.at(k, 0, 0)
		ag38Equal(t, timing+" preserves Step 2", basic+def, v.guarantees[0].ag38.candidates[0].step2.reserve[k], 1e-10)
	}
	for _, claims := range []string{claimsAG32Third, claimsAG32Half, claimsHalfYear, claimsIOverDelta} {
		b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		b.products[projection.ProductUL][0].life.tm.claims = claims
		pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := newULValuation(&r.Summary, pb, 144); err != nil {
			t.Fatalf("%s: %v", claims, err)
		}
	}
	for _, death := range []deathTiming{deathMidMonth, deathEndOfMonth} {
		b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		b.products[projection.ProductUL][0].life.timing = death
		pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := newULValuation(&r.Summary, pb, 144); err != nil {
			t.Fatalf("%s: %v", death, err)
		}
	}
}

func TestAG38ShadowCatchUpIsGrossPremium(t *testing.T) {
	me := lifeMonthEnd{reserve: make([]float64, 13), deficiency: make([]float64, 13)}
	for i := range me.reserve {
		me.reserve[i] = 120
		me.deficiency[i] = 20
	}
	a := ag38Valuation{section: ag38Step2, catchUp: true, shadow: true, load: assumptions.RepeatingVector{.25}, candidates: []ag38Candidate{{end: 1, step2: me}}}
	b, d := a.at(1, -30, 0)
	ag38Equal(t, "gross catch-up basic", b, 100*(1-40.0/120), 1e-12)
	ag38Equal(t, "gross catch-up deficiency", d, 20*(1-40.0/120), 1e-12)
}

func TestAG38MixedFormsAndVM20Compatibility(t *testing.T) {
	b, err := loadUSStatBasis("../testdata/us_stat/ag38_mixed_basis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ file, plan string }{{"fixture_ulsg.yaml", "UL1"}, {"ag38_shadow.yaml", "SHADOW"}} {
		exp, err := assumptions.LoadBasis("../testdata/us_stat/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		mp := ulsgPoint(t)
		mp.PlanCode = tc.plan
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductUL, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(&USStat{basis: b, product: projection.ProductUL})
		if _, err := e.Project(mp); err != nil {
			t.Fatalf("filed form %s: %v", tc.plan, err)
		}
	}
	for _, issue := range []string{"2021-06-01", "2018-06-01"} {
		mp := ulsgPoint(t)
		mp.IssueDate = date(t, issue)
		r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 12)
		if err != nil {
			t.Fatal(err)
		}
		legacy, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		legacy.products[projection.ProductUL][0].life.ag38.vm20 = true
		pb, err := legacy.resolve(projection.ProductUL, &r.Summary.ModelPoint)
		if err != nil {
			t.Fatal(err)
		}
		v, err := newULValuation(&r.Summary, pb, r.Summary.ModelPoint.DurationMonths+12)
		if err != nil {
			t.Fatal(err)
		}
		if pb.ag38Section != ag38Legacy || !strings.Contains((usStatUL{}).label(pb), "VM-20 NOT CALCULATED") {
			t.Fatal("missing excluded-business label")
		}
		k := r.Summary.ModelPoint.DurationMonths + 1
		basic, def := v.guarantees[0].ag38.at(k, 1000000, 0)
		ag38Equal(t, "excluded business retains legacy pair", basic+def, v.guarantees[0].ag38.candidates[0].step2.reserve[k], 1e-12)
	}
}

func TestAG38CatchUpAllocatedAfterMonthEndTiming(t *testing.T) {
	me := lifeMonthEnd{reserve: make([]float64, 13), deficiency: make([]float64, 13)}
	for k := range me.reserve {
		me.reserve[k] = 120 + float64(k)*3
		me.deficiency[k] = 20 + float64(k)
	}
	for _, section := range []ag38Section{ag38Step2, ag38A, ag38B, ag38C, ag38E} {
		a := ag38Valuation{section: section, catchUp: true, shadow: true, load: assumptions.RepeatingVector{.25}, candidates: []ag38Candidate{{end: 1, step2: me}}}
		for k := range 12 {
			b, d := a.at(k, -30, 0) // 40 gross premium at this valuation date
			share := 1 - 40/me.reserve[k]
			ag38Equal(t, string(section)+" monthly basic split", b, (me.reserve[k]-me.deficiency[k])*share, 1e-12)
			ag38Equal(t, string(section)+" monthly deficiency split", d, me.deficiency[k]*share, 1e-12)
		}
	}
}

func TestAG38FinalYearSmallOverpaymentsAreContinuous(t *testing.T) {
	for _, tc := range []struct {
		name, file     string
		age            int
		earlierSegment bool
	}{
		{"final guarantee year", "fixture_ulsg.yaml", 82, false},
		{"final year of earlier segment", "ag38_segment_end.yaml", 55, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opening := func(extra float64) float64 {
				t.Helper()
				mp := ulsgPoint(t)
				mp.IssueAge = tc.age
				mp.IssueDate = date(t, "2018-06-01")
				mp.ModalPremium = 2400 + extra
				r, err := ulRun(t, "../testdata/us_stat/"+tc.file, mp, 12)
				if err != nil {
					t.Fatal(err)
				}
				b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
				if err != nil {
					t.Fatal(err)
				}
				pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
				if err != nil {
					t.Fatal(err)
				}
				start := r.Summary.ModelPoint.DurationMonths
				v, err := newULValuation(&r.Summary, pb, start+12)
				if err != nil {
					t.Fatal(err)
				}
				if err := v.guarantees[0].ag38.bindFunding(&r.Summary, &r.Flows); err != nil {
					t.Fatal(err)
				}
				if tc.earlierSegment {
					if len(v.guarantees[0].ag38.candidates) < 2 || v.guarantees[0].ag38.candidates[0].end != 8 {
						t.Fatal("setup: no eight-year segment")
					}
					// Check this candidate itself, so a larger reserve on another
					// segment cannot conceal a discontinuity.
					v.guarantees[0].ag38.candidates = v.guarantees[0].ag38.candidates[:1]
				}
				before, after := v.guarantees[0].ag38.funding[start/12], v.guarantees[0].ag38.funding[start/12+1]
				ag38Equal(t, "prior anniversary extra premiums", before, 7*extra, 1e-7)
				ag38Equal(t, "next anniversary extra premiums", after, 8*extra, 1e-7)
				basic, def := v.guarantees[0].ag38.at(start, r.Summary.SG.OpeningFunding, 0)
				return basic + def
			}
			zero := opening(0)
			dollar := opening(1) - zero
			if !tc.earlierSegment {
				ag38Equal(t, "last-year hand calculation", dollar, .93*7*(1-8.0/12), 1e-7)
			}
			if dollar < -1e-7 || dollar > 20 {
				t.Fatalf("one extra dollar a year changes final-year reserve by %.8f", dollar)
			}
			for _, extra := range []float64{1e-6, .001, .01} {
				change := opening(extra) - zero
				ag38Equal(t, "small-overpayment linearity", change, dollar*extra, 1e-7)
			}
		})
	}
}

func TestAG38ObservedAnniversariesAndHorizon(t *testing.T) {
	mp := ulsgPoint(t)
	mp.ModalPremium = 2401
	short, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 1)
	if err != nil {
		t.Fatal(err)
	}
	long, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 24)
	if err != nil {
		t.Fatal(err)
	}
	ag38Equal(t, "lookahead independent of visible horizon", short.Summary.OpeningReserve, long.Summary.OpeningReserve, 1e-10)
	b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &long.Summary.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	start := long.Summary.ModelPoint.DurationMonths
	v, err := newULValuation(&long.Summary, pb, start+24)
	if err != nil {
		t.Fatal(err)
	}
	next := (start/12 + 1) * 12
	tNext := next - start - 1
	// The observed anniversary has priority over a planned-payment rebuild.
	g := &long.Flows.SG.Guarantees[0]
	g.PremiumsPaid[tNext] = g.MinimumDue[tNext] + 12345
	if err := v.guarantees[0].ag38.bindFunding(&long.Summary, &long.Flows); err != nil {
		t.Fatal(err)
	}
	ag38Equal(t, "observed anniversary funding", v.guarantees[0].ag38.funding[next/12], 12345, 1e-12)
}

func TestUSStatSpecifiedPremiumRecordWinsOnEveryRoute(t *testing.T) {
	r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", ulsgPoint(t), 12)
	if err != nil {
		t.Fatal(err)
	}
	mp := r.Summary.ModelPoint
	recordPremium := 2800.0
	mp.UniversalLife.SGSpecifiedPremium = &recordPremium
	ul := r.Summary.UniversalLife
	g := ul.SecondaryGuarantees[0]
	for _, premiums := range []func(assumptions.PolicySecondaryGuarantee, *assumptions.PolicyUniversalLife, *projection.ModelPoint, int, float64) ([]float64, error){
		legacyMinimumPremiums,
		func(g assumptions.PolicySecondaryGuarantee, ul *assumptions.PolicyUniversalLife, mp *projection.ModelPoint, n int, _ float64) ([]float64, error) {
			return ag38Premiums(g, ul, mp, n)
		},
	} {
		gross, err := premiums(g, ul, &mp, 8, mp.Face)
		if err != nil {
			t.Fatal(err)
		}
		for y := 1; y < len(gross); y++ {
			ag38Equal(t, "record specified premium", gross[y], recordPremium, 1e-12)
		}
	}
}

func TestAG38UnsegmentedStep2WithMultipleShadowSegments(t *testing.T) {
	for _, issue := range []string{"2001-06-01", "2003-06-01"} {
		mp := ulsgPoint(t)
		mp.IssueDate = date(t, issue)
		r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 12)
		if err != nil {
			t.Fatal(err)
		}
		ul := *r.Summary.UniversalLife
		original := ul.SecondaryGuarantees[0]
		terms := *original.SecondaryGuarantee
		terms.Kind = assumptions.SGShadowAccount
		terms.HasCOITable = false
		shadow := assumptions.PolicySecondaryGuarantee{SecondaryGuarantee: &terms,
			COIByAge:     assumptions.AgeRates{StartAge: 55, Rates: make([]float64, 35)},
			CreditedRate: assumptions.SGRate{ByPolicyYear: assumptions.RepeatingVector{.04}}}
		for y := range shadow.COIByAge.Rates {
			shadow.COIByAge.Rates[y] = 4
			if y >= 5 {
				shadow.COIByAge.Rates[y] = 20
			}
		}
		ul.SecondaryGuarantees = []assumptions.PolicySecondaryGuarantee{shadow}
		r.Summary.UniversalLife = &ul
		b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
		if err != nil {
			t.Fatal(err)
		}
		v, err := newULValuation(&r.Summary, pb, 420)
		if err != nil {
			t.Fatal(err)
		}
		gross, err := ag38Premiums(shadow, &ul, &r.Summary.ModelPoint, 35)
		if err != nil {
			t.Fatal(err)
		}
		term := sgTerm(&r.Summary.ModelPoint, gross)
		segmented, err := xxxValuation(term, pb, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(segmented.segs) < 2 {
			t.Fatal("setup: rising shadow premiums created no segments")
		}
		want, err := floorPreXXX(term, pb, 420, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		previous, err := xxxMonthEnd(term, pb, 420, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(v.guarantees[0].ag38.candidates) != 1 {
			t.Fatal("8A/pre-2003 Step 2 must be unsegmented")
		}
		different := false
		for k := range want.reserve {
			ag38Equal(t, "confirmed unsegmented Step 2", v.guarantees[0].ag38.candidates[0].step2.reserve[k], want.reserve[k], 1e-12)
			d1, d2 := 0.0, 0.0
			if want.deficiency != nil {
				d1 = want.deficiency[k]
			}
			if previous.deficiency != nil {
				d2 = previous.deficiency[k]
			}
			different = different || math.Abs(want.reserve[k]-previous.reserve[k]) > 1e-6 || math.Abs(d1-d2) > 1e-6
		}
		if !different {
			t.Fatal("setup did not distinguish segmented and unsegmented Step 2")
		}
	}
}

// M45's March anniversaries have different charges. The January opening
// weights the next anniversary by 11/12, so it must use that date's charge.
func TestAG38M45SurrenderChargeAtEachAnniversary(t *testing.T) {
	mp := ulsgPoint(t)
	mp.IssueAge = 45
	mp.IssueDate = date(t, "2018-03-01")
	mp.PolicyCount = 20
	mp.ModalPremium = 3000
	mp.PayYears = 55
	mp.AccountValue.Value = 12000
	r, err := ulRun(t, "../testdata/us_stat/fixture_ulsg.yaml", mp, 36)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	v, err := newULValuation(&r.Summary, pb, 132)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.guarantees[0].ag38.bindFunding(&r.Summary, &r.Flows); err != nil {
		t.Fatal(err)
	}
	a := v.guarantees[0].ag38
	c := a.candidates[0]
	charges := map[int]float64{7: 2475, 8: 1650, 9: 825, 10: 0}
	for y, want := range charges {
		ag38Equal(t, fmt.Sprintf("anniversary %d charge", y), a.surrenderAt(y, 12000), want, 1e-12)
	}
	ag38Equal(t, "charge capped at policy value", a.surrenderAt(7, 1000), 1000, 1e-12)
	ag38Equal(t, "later charge below policy value", (&ag38Valuation{surrender: a.surrender}).surrenderAt(9, 1000), 825, 1e-12)
	ag38Equal(t, "zero-value policy has no applicable charge", a.surrenderAt(7, 0), 0, 1e-12)
	// Recalculate each endpoint directly from Steps 6–9, with literal
	// anniversary charges from the fixture, independently of a.at.
	endpoint := func(y int) (float64, float64) {
		k := 12 * y
		d2 := c.terminal.deficiency[k]
		b2 := c.terminal.reserve[k] - d2
		ratio := math.Min(1, .93*math.Max(0, a.funding[y])/c.full[k])
		d7 := math.Max(0, d2*(1-ratio))
		total := math.Max(b2+d2, math.Min(c.nsp[y], b2+d2+ratio*(c.nsp[y]-b2-d2))-charges[y]*c.nlpRatio)
		return total - d7, d7
	}
	for _, k := range []int{84, 95, 96, 97, 107, 108, 109, 119, 120} {
		y := k / 12
		f := float64(k%12) / 12
		b0, d0 := endpoint(y)
		b1, d1 := b0, d0
		if f > 0 {
			b1, d1 = endpoint(y + 1)
		}
		d2 := c.step2.deficiency[k]
		b2 := c.step2.reserve[k] - d2
		wantB := b2 + (1-f)*(b0-(c.terminal.reserve[12*y]-c.terminal.deficiency[12*y]))
		wantD := d2 + (1-f)*(d0-c.terminal.deficiency[12*y])
		if f > 0 {
			wantB += f * (b1 - (c.terminal.reserve[12*(y+1)] - c.terminal.deficiency[12*(y+1)]))
			wantD += f * (d1 - c.terminal.deficiency[12*(y+1)])
		}
		gotB, gotD := a.at(k, 0, 12000)
		ag38Equal(t, fmt.Sprintf("month %d basic", k), gotB, wantB, 1e-11)
		ag38Equal(t, fmt.Sprintf("month %d deficiency", k), gotD, wantD, 1e-11)
		if k == 95 {
			ag38Equal(t, "opening reserve", r.Summary.OpeningReserve/20, math.Max(v.at585(k, 12000), gotB+gotD), 1e-11)
		}
	}
	// An observed anniversary with insufficient account value has a smaller
	// applicable charge, even if the current month has plenty of value.
	next := 96 - r.Summary.ModelPoint.DurationMonths - 1
	count := inForceAtEnd(&r.Flows, next)
	r.Flows.AccountValue[next] = count * 1000
	r.Flows.CashValueEOM[next] = 0
	if err := a.bindFunding(&r.Summary, &r.Flows); err != nil {
		t.Fatal(err)
	}
	ag38Equal(t, "observed anniversary value cap", a.surrenderAt(8, 12000), 1000, 1e-12)
	override := 100000.0
	r.Summary.ModelPoint.UniversalLife.SurrenderChargeFace = &override
	scaled, err := newULValuation(&r.Summary, pb, 132)
	if err != nil {
		t.Fatal(err)
	}
	ag38Equal(t, "record surrender-charge face", scaled.guarantees[0].ag38.surrenderAt(8, 12000), 660, 1e-12)
}
