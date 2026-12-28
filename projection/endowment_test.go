package projection

import (
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The endowment identities: how a non-specialist checks the maturity and
// survival benefit mechanics, on the frozen endowment fixtures
// (testdata/liability_assumptions_endowment.yaml and its variants).

var endowValDate = time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)

func endowBasis(t *testing.T, file string) *assumptions.Basis {
	t.Helper()
	b, err := loadFixture(t, "../testdata/"+file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func endowCells(t *testing.T, csv, layout string) []ModelPoint {
	t.Helper()
	l, err := LoadInforceLayout("../testdata/inforce/" + layout)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../testdata/" + csv)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, ProductEndowment)
	if err != nil {
		t.Fatal(err)
	}
	return mps
}

func engineFor(t *testing.T, b *assumptions.Basis, product string) *Engine {
	t.Helper()
	if err := CheckBasis(product, b); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, Config{Product: product, HorizonMonths: 600, ValuationDate: endowValDate})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// withEndowment returns a copy of b with its endowment block replaced (nil
// takes it out).
func withEndowment(b *assumptions.Basis, en *assumptions.Endowment) *assumptions.Basis {
	c := *b
	c.Endowment = en
	return &c
}

// endowmentBlock is an endowment block with one schedule for every policy.
func endowmentBlock(maturity float64, sb []assumptions.SurvivalBenefit, reduced, pure bool) *assumptions.Endowment {
	e := &assumptions.Endowment{MaturityPct: assumptions.Flat(maturity), SurvivalBenefits: assumptions.Flat(sb),
		FaceAfterSurvival: "unchanged", DeathBenefit: "face"}
	if reduced {
		e.FaceAfterSurvival = "reduced"
	}
	if pure {
		e.DeathBenefit = "none"
	}
	return e
}

// floatColumns lists every []float64 column of a CashFlows (its expense
// columns included) by field name.
func floatColumns(cf *CashFlows) map[string][]float64 {
	out := map[string][]float64{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		for i := 0; i < v.NumField(); i++ {
			f, ft := v.Field(i), v.Type().Field(i)
			switch {
			case ft.Anonymous && f.Kind() == reflect.Struct:
				walk(f)
			case ft.IsExported() && f.Type() == reflect.TypeOf([]float64(nil)):
				out[ft.Name] = f.Interface().([]float64)
			}
		}
	}
	walk(reflect.ValueOf(cf).Elem())
	return out
}

// newborn is an undated cell at duration 0 (a dated record issued on the
// valuation date is in force at duration 1).
func newborn(id string, years int, mode PremiumMode, pay int, premium float64) ModelPoint {
	sex, _ := assumptions.ParseSex("M")
	return ModelPoint{ID: id, PlanCode: "E", Sex: sex, IssueAge: 40, Face: 10000, PolicyCount: 100, // undated, at duration 0
		PremiumMode: mode, PayYears: pay, ModalPremium: premium, Traditional: TraditionalTerms{CoverageYears: years}}
}

// Identity 1: an endowment with no maturity benefit and no survival
// benefits is a term policy with the same cover, cell by cell, but for the
// last month: there the term policies lapsing are paid their surrender and
// those staying expire, while no endowment lapses in its maturity month, so
// all of them mature, with maturities of 0 (term: Expiries; endowment:
// Matured and MaturityCount).
func TestEndowmentWithoutBenefitsIsTerm(t *testing.T) {
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	endow := engineFor(t, withEndowment(b, endowmentBlock(0, nil, false, false)), ProductEndowment)
	term := engineFor(t, withEndowment(b, nil), ProductTerm)
	lastMonth := map[string]bool{"Lapses": true, "WxMonthly": true, "Surrenders": true}
	for _, mp := range endowCells(t, "modelpoints_endowment.csv", "actuarigo_standard.yaml") {
		er, tr := project(t, endow, mp), project(t, term, mp)
		T := er.ModelPoint.CoverageMonths() - er.ModelPoint.DurationMonths - 1
		ec, tc := floatColumns(&er.Flows), floatColumns(&tr.Flows)
		for name, col := range tc {
			if name == "Expiries" || name == "MaturityCount" {
				continue
			}
			for i := range col {
				if ec[name][i] != col[i] && !(i == T && lastMonth[name]) {
					t.Fatalf("%s: %s[%d] = %v, term %v", mp.ID, name, i, ec[name][i], col[i])
				}
			}
		}
		cf, f := er.Flows, er.Flows.Endowment
		if cf.Lapses[T] != 0 || cf.Surrenders[T] != 0 || !relNear(f.Matured[T], tr.Flows.Expiries[T]+tr.Flows.Lapses[T], 1e-12) || cf.MaturityCount[T] != f.Matured[T] {
			t.Fatalf("%s maturity month: lapses %v, surrenders %v, matured %v; term expiries %v + lapses %v", mp.ID,
				cf.Lapses[T], cf.Surrenders[T], f.Matured[T], tr.Flows.Expiries[T], tr.Flows.Lapses[T])
		}
		want := tr.PV
		want.Surrenders -= tr.Flows.Surrenders[T] * tr.Flows.Discount[T]
		if !relNear(er.PV.Surrenders, want.Surrenders, 1e-12) || er.PV.DeathBenefits != want.DeathBenefits || er.PV.Premiums != want.Premiums ||
			er.PV.Expenses != want.Expenses || er.EndInForce != tr.EndInForce {
			t.Fatalf("%s: PVs %+v, term less its last month's surrenders %+v", mp.ID, er.PV, want)
		}
		for i := range tr.Flows.Expiries {
			if i != T && f.Matured[i] != 0 || er.Flows.Expiries[i] != 0 || er.Flows.Maturities[i] != 0 || f.SurvivalBenefits[i] != 0 {
				t.Fatalf("%s month %d: matured %v, expiries %v, maturities %v", mp.ID, i+1, f.Matured[i], er.Flows.Expiries[i], er.Flows.Maturities[i])
			}
		}
		if tr.Flows.Endowment != nil {
			t.Fatalf("%s: a term policy has endowment columns", mp.ID)
		}
	}
}

// No endowment lapses in its maturity month: a policy in force at its start
// either dies or matures, and is paid the full maturity benefit, never a
// part of its cash value.
func TestEndowmentNoLapseAtMaturity(t *testing.T) {
	e := engineFor(t, endowBasis(t, "liability_assumptions_endowment.yaml"), ProductEndowment)
	for _, mp := range endowCells(t, "modelpoints_endowment.csv", "actuarigo_standard.yaml") {
		r := project(t, e, mp)
		cf := r.Flows
		T := r.ModelPoint.CoverageMonths() - r.ModelPoint.DurationMonths - 1
		pb, _ := e.basis.For(r.ModelPoint.Policy())
		if cf.Lapses[T] != 0 || cf.WxMonthly[T] != 0 || cf.Lapses[T-1] == 0 ||
			!relNear(cf.Endowment.Matured[T], cf.InForce[T]-cf.Deaths[T], 1e-12) ||
			!relNear(cf.Surrenders[T], cf.Endowment.Matured[T]*pb.Endowment.MaturityPct*cf.Face[T], 1e-12) {
			t.Fatalf("%s month %d: lapses %v (month before %v), matured %v of %v, surrenders %v", mp.ID, T+1, cf.Lapses[T], cf.Lapses[T-1],
				cf.Endowment.Matured[T], cf.InForce[T]-cf.Deaths[T], cf.Surrenders[T])
		}
	}
}

// Identity 2: a survival benefit of 100% of the face at the end of policy
// year 1 pays what a 1-year endowment's maturity benefit pays: the same
// flows for the first year, and the survival benefit equal to the maturity.
func TestEndowmentSurvivalBenefitIsMaturity(t *testing.T) {
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	b.LapseByPolicyYear = assumptions.Flat([]float64{}) // no lapses, so the cash values (which end with the term) do not enter
	sb := engineFor(t, withEndowment(b, endowmentBlock(0, []assumptions.SurvivalBenefit{{PolicyYear: 1, PctOfFace: 1}}, false, false)), ProductEndowment)
	mat := engineFor(t, withEndowment(b, endowmentBlock(1, nil, false, false)), ProductEndowment)
	two, one := newborn("SB", 2, Single, 1, 9000), newborn("MAT", 1, Single, 1, 9000)
	sr, mr := project(t, sb, two), project(t, mat, one)
	sc, mc := floatColumns(&sr.Flows), floatColumns(&mr.Flows)
	for name, col := range mc {
		if name == "CashValue" || name == "CashValueInForce" || name == "Reserves" || name == "MaturityCount" {
			continue // the 1-year term's cash value ends with it, and its policies mature
		}
		for i := 0; i < 12; i++ {
			if sc[name][i] != col[i] {
				t.Fatalf("%s[%d] = %v, 1-year endowment %v", name, i, sc[name][i], col[i])
			}
		}
	}
	got, want := sr.Flows.Endowment.SurvivalBenefits[11], mr.Flows.Maturities[11]
	if want == 0 || got != want || sr.Flows.Maturities[11] != want || mr.Flows.Endowment.SurvivalBenefits[11] != 0 {
		t.Fatalf("survival benefit %v, maturity %v", got, want)
	}
	if mr.Flows.Endowment.Matured[11] != sr.Flows.InForce[12] || mr.Flows.InForce[12] != 0 {
		t.Fatalf("matured %v, survivors %v", mr.Flows.Endowment.Matured[11], sr.Flows.InForce[12])
	}
}

// Identity 3: with reduced, survival benefits adding up to 100% leave no
// death benefit after the last; the death benefit falls the month after
// each, and survival benefits paid before the valuation date have reduced
// it already.
func TestEndowmentReducedFace(t *testing.T) {
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	e := engineFor(t, withEndowment(b, endowmentBlock(0, []assumptions.SurvivalBenefit{{PolicyYear: 5, PctOfFace: 0.4}, {PolicyYear: 10, PctOfFace: 0.6}}, true, false)), ProductEndowment)
	r := project(t, e, newborn("R", 15, Annual, 15, 700))
	cf := r.Flows
	for i := 0; i < 180; i++ {
		share := 1.0
		switch {
		case i >= 120:
			share = 0
		case i >= 60:
			share = 0.6
		}
		if !relNear(cf.DeathBenefit[i], share*cf.Face[i], 1e-12) {
			t.Fatalf("month %d: death benefit %v, want %v × face %v", i+1, cf.DeathBenefit[i], share, cf.Face[i])
		}
	}
	for i, want := range map[int]float64{59: 0.4, 119: 0.6} {
		if got := cf.Endowment.SurvivalBenefits[i]; !relNear(got, want*cf.Face[i]*cf.InForce[i+1], 1e-12) || got == 0 {
			t.Fatalf("month %d: survival benefit %v", i+1, got)
		}
	}
	// Seven years in, the first survival benefit is paid: 60% of the face.
	old := newborn("OLD", 15, Annual, 15, 700)
	old.IssueDate = endowValDate.AddDate(-7, 0, 1) // 2019-02-01: 84 months at the start
	cf = project(t, e, old).Flows
	if !relNear(cf.DeathBenefit[0], 0.6*cf.Face[0], 1e-12) || cf.Endowment.SurvivalBenefits[35] == 0 || !relNear(cf.DeathBenefit[36], 0, 0) {
		t.Fatalf("opening death benefit %v, face %v", cf.DeathBenefit[0], cf.Face[0])
	}
	// unchanged keeps the full face throughout.
	e = engineFor(t, withEndowment(b, endowmentBlock(0, []assumptions.SurvivalBenefit{{PolicyYear: 5, PctOfFace: 0.4}, {PolicyYear: 10, PctOfFace: 0.6}}, false, false)), ProductEndowment)
	cf = project(t, e, newborn("U", 15, Annual, 15, 700)).Flows
	for i := 0; i < 180; i++ {
		if cf.DeathBenefit[i] != cf.Face[i] {
			t.Fatalf("unchanged: month %d death benefit %v, face %v", i+1, cf.DeathBenefit[i], cf.Face[i])
		}
	}
}

// Identity 4: a pure endowment with no lapses is worth face × the
// probability of surviving the term, discounted from the maturity: the
// survival from the mortality schedule, the annual q made monthly at a
// constant force, and nothing paid on death.
func TestPureEndowmentClosedForm(t *testing.T) {
	b := endowBasis(t, "endowment_pure.yaml")
	b.LapseByPolicyYear = assumptions.Flat([]float64{})
	e := engineFor(t, withEndowment(b, endowmentBlock(1, nil, false, true)), ProductEndowment)
	mp := newborn("PURE", 20, Single, 1, 5000)
	r := project(t, e, mp)
	surv := 1.0
	for i := 0; i < 240; i++ {
		surv *= math.Pow(1-r.Flows.QxAnnual[i], 1.0/12)
	}
	v := math.Pow(1+b.DiscountRate, -(239+e.CashFlowTiming())/12)
	want := mp.PolicyCount * mp.Face * surv * v
	pvMat := 0.0
	for i, x := range r.Flows.Maturities {
		pvMat += x * r.Flows.Discount[i]
	}
	if !relNear(pvMat, want, 1e-10) || !relNear(r.PV.Surrenders, want, 1e-10) || r.PV.DeathBenefits != 0 {
		t.Fatalf("PV maturities %v (surrenders %v), want %v; PV death benefits %v", pvMat, r.PV.Surrenders, want, r.PV.DeathBenefits)
	}
	deaths := 0.0
	for _, d := range r.Flows.Deaths {
		deaths += d
	}
	if deaths == 0 || !relNear(r.Flows.Endowment.Matured[239], mp.PolicyCount*surv, 1e-10) {
		t.Fatalf("deaths %v, matured %v, want %v", deaths, r.Flows.Endowment.Matured[239], mp.PolicyCount*surv)
	}
}

// Identity 5: a participating endowment's maturity benefit is the base
// maturity benefit plus the paid-up additions face held at maturity and the
// accumulations; the dividend declared at maturity is paid in cash, and the
// accumulation balance rolls forward to 0.
func TestParEndowmentMaturity(t *testing.T) {
	b := endowBasis(t, "endowment_par.yaml")
	b.LapseByPolicyYear = assumptions.Flat([]float64{})
	e := engineFor(t, b, ProductEndowment)
	for _, mp := range endowCells(t, "modelpoints_endowment_par.csv", "actuarigo_par.yaml") {
		r := project(t, e, mp)
		cf, p, mp := r.Flows, r.Flows.Par, r.ModelPoint
		T := mp.CoverageMonths() - mp.DurationMonths - 1
		matured := cf.Endowment.Matured[T]
		pb, _ := b.For(mp.Policy())
		base := matured * pb.Endowment.MaturityPct * cf.Face[T]
		pua := p.PUAFace[T] - p.PUADeathBenefits[T] // no lapses: the survivors' additions
		pd := pb.Dividends
		td := 0.0 // terminal_dividend_on_maturity, from terminal_dividend_from_year
		if y := cf.PolicyYear[T]; pd.TerminalOnMaturity && y >= pd.TerminalFromYear {
			td = matured * math.Max(0, pd.TerminalDividend.At(y)*cf.Face[T]/1000*pd.TerminalScalar)
		}
		acc := cf.Maturities[T] - base - pua - td             // the accumulations at τ: the rest
		if matured == 0 || td == 0 && mp.PlanCode != "PAR0" { // PAR0: no dividends, terminal ones included
			t.Fatalf("%s: matured %v, terminal dividend %v", mp.ID, matured, td)
		}
		switch mp.Participating.DividendOption {
		case DividendPUA:
			if math.Abs(acc) > 1e-6 || p.PUAPurchased[T] != 0 || !relNear(p.DividendsCash[T], p.Dividends[T], 1e-12) {
				t.Fatalf("%s: accumulations %v, PUAs bought at maturity %v, cash %v of dividend %v", mp.ID, acc, p.PUAPurchased[T], p.DividendsCash[T], p.Dividends[T])
			}
			if mp.PlanCode == "PAR0" && !relNear(pua, matured*mp.Participating.PUAFace, 1e-12) {
				t.Fatalf("%s: PUA face paid %v, want %v (no dividends)", mp.ID, pua, matured*mp.Participating.PUAFace)
			}
		case DividendAccumulate:
			if acc <= 0 {
				t.Fatalf("%s: no accumulations paid at maturity", mp.ID)
			}
		}
		if p.Accumulations[T] != 0 || cf.InForce[T+1] != 0 || cf.CashValueInForce[T] != 0 {
			t.Fatalf("%s: left at maturity: accumulations %v, in force %v, cash value %v", mp.ID, p.Accumulations[T], cf.InForce[T+1], cf.CashValueInForce[T])
		}
		prev := 0.0
		if T > 0 {
			prev = p.Accumulations[T-1]
		} else {
			prev = mp.PolicyCount * mp.Participating.DividendAccumulations
		}
		if roll := prev + p.AccumulationInterest[T] + p.DividendsToAccumulation[T] - p.AccumulationPayouts[T]; math.Abs(roll) > 1e-6 {
			t.Fatalf("%s: the accumulation balance rolls forward to %v at maturity", mp.ID, roll)
		}
	}
}

// The fixtures project: the money-back cell past its last survival benefit
// pays only its maturity benefit; survival benefits are paid at the
// policy-year ends of the schedule.
func TestEndowmentFixtures(t *testing.T) {
	e := engineFor(t, endowBasis(t, "liability_assumptions_endowment.yaml"), ProductEndowment)
	for _, mp := range endowCells(t, "modelpoints_endowment.csv", "actuarigo_standard.yaml") {
		r := project(t, e, mp)
		cf, mp := r.Flows, r.ModelPoint
		var sbMonths []int
		for i, x := range cf.Endowment.SurvivalBenefits {
			if x != 0 {
				sbMonths = append(sbMonths, mp.DurationMonths+i+1)
			}
		}
		T := mp.CoverageMonths() - mp.DurationMonths - 1
		var want []int
		if strings.HasPrefix(mp.PlanCode, "MB20") {
			for _, y := range []int{5, 10, 15} {
				if 12*y > mp.DurationMonths {
					want = append(want, 12*y)
				}
			}
		}
		if !reflectEqualInts(sbMonths, want) {
			t.Errorf("%s: survival benefits at policy months %v, want %v", mp.ID, sbMonths, want)
		}
		if cf.Endowment.Matured[T] == 0 || cf.InForce[T+1] != 0 || r.EndInForce != 0 {
			t.Errorf("%s: matured %v at month %d, then %v in force", mp.ID, cf.Endowment.Matured[T], T+1, cf.InForce[T+1])
		}
		total := 0.0
		for i := range cf.Maturities {
			total += cf.Maturities[i]
			if cf.Expiries[i] != 0 || cf.Maturities[i] > cf.Surrenders[i]+1e-9 {
				t.Fatalf("%s month %d: expiries %v, maturities %v, surrenders %v", mp.ID, i+1, cf.Expiries[i], cf.Maturities[i], cf.Surrenders[i])
			}
		}
		if total == 0 {
			t.Errorf("%s: no maturities", mp.ID)
		}
	}
}

func reflectEqualInts(a, b []int) bool {
	return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b))
}

func TestEndowmentRejected(t *testing.T) {
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	e := engineFor(t, b, ProductEndowment)
	wl := newborn("WL", 0, Annual, 20, 500)
	if _, err := e.Project(wl); err == nil || !strings.Contains(err.Error(), "needs coverage_years or coverage_to_age") {
		t.Errorf("no term: %v", err)
	}
	late := engineFor(t, withEndowment(b, endowmentBlock(1, []assumptions.SurvivalBenefit{{PolicyYear: 10, PctOfFace: 0.5}}, false, false)), ProductEndowment)
	if _, err := late.Project(newborn("SB10", 10, Annual, 10, 900)); err == nil || !strings.Contains(err.Error(), "policy year 10 is not before the end of the term (10 years)") {
		t.Errorf("survival benefit at the term: %v", err)
	}
	pure := engineFor(t, withEndowment(b, endowmentBlock(1, nil, false, true)), ProductEndowment)
	rop := newborn("ROP", 20, Annual, 20, 500)
	rop.Traditional.ROP, rop.Traditional.ROPYears = true, 5
	if _, err := pure.Project(rop); err == nil || !strings.Contains(err.Error(), "pure endowment (endowment.death_benefit: none) takes no rop or graded") {
		t.Errorf("pure endowment with ROP: %v", err)
	}
	nf := engineFor(t, withEndowment(b, endowmentBlock(1, []assumptions.SurvivalBenefit{{PolicyYear: 5, PctOfFace: 0.2}}, false, false)), ProductEndowment)
	nf.SetNonforfeitureBasis(risingNF{})
	if _, err := nf.Project(newborn("NF", 20, Annual, 20, 500)); err == nil || !strings.Contains(err.Error(), "does not value survival benefits") {
		t.Errorf("survival benefits on a nonforfeiture basis: %v", err)
	}
	plain := engineFor(t, withEndowment(b, endowmentBlock(1, nil, false, false)), ProductEndowment)
	plain.SetNonforfeitureBasis(risingNF{})
	if _, err := plain.Project(newborn("NF", 20, Annual, 20, 500)); err != nil {
		t.Errorf("an endowment on a nonforfeiture basis: %v", err)
	}
}

// A survival benefit of 0% of the face, how a page saves Survival benefits
// On with nothing typed (ACT-346), is none: it runs where a benefit paid
// cannot (a term ending with its year, a nonforfeiture basis), to the same
// numbers as no survival benefits, the death benefit reduced or not.
func TestZeroSurvivalBenefitIsNone(t *testing.T) {
	b := endowBasis(t, "liability_assumptions_endowment.yaml")
	zero := []assumptions.SurvivalBenefit{{PolicyYear: 1, PctOfFace: 0}}
	for _, reduced := range []bool{false, true} {
		for _, nonforf := range []bool{false, true} {
			for years, mode := range map[int]PremiumMode{1: Single, 20: Annual} {
				run := func(sb []assumptions.SurvivalBenefit) map[string][]float64 {
					e := engineFor(t, withEndowment(b, endowmentBlock(1, sb, reduced, false)), ProductEndowment)
					if nonforf {
						e.SetNonforfeitureBasis(risingNF{})
					}
					cf, err := e.Project(newborn("Z", years, mode, years, 500))
					if err != nil {
						t.Fatalf("reduced %v, nonforfeiture %v, %d years, %v: %v", reduced, nonforf, years, sb, err)
					}
					return floatColumns(&cf.Flows)
				}
				if got, want := run(zero), run(nil); !reflect.DeepEqual(got, want) {
					t.Errorf("reduced %v, nonforfeiture %v, %d years: a benefit of 0%% moves the projection", reduced, nonforf, years)
				}
			}
		}
	}
}
