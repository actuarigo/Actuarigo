package projection

import (
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// scaledPremium is a fixed_amount premium block with a scale by policy year.
func scaledPremium(scale ...float64) *assumptions.Premium {
	return &assumptions.Premium{Type: assumptions.FixedAmount, PctByPolicyYear: assumptions.Flat([]float64{}),
		FrontEndLoad: assumptions.Flat([]float64{}), Bonus: assumptions.Flat([]float64{}), ScaleByPolicyYear: assumptions.Flat(scale)}
}

// modBasis is a whole life basis with lapses, commissions, acquisition
// expense on the first-year premium and premium tax, so every premium-driven
// flow moves with the premium.
func modBasis(t *testing.T, p *assumptions.Premium) *assumptions.Basis {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.04
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.10, 0.05})
	b.CommissionUpfront = assumptions.Flat(0.8)
	b.CommissionTrail = assumptions.Flat([]float64{0.05})
	b.AcqPctFirstYear = assumptions.Flat(0.3)
	b.PremiumTax = assumptions.Flat(0.02)
	b.Premium = p
	return b
}

func modPoint() ModelPoint {
	return ModelPoint{ID: "m", IssueAge: 50, Face: 50000, PolicyCount: 10, PremiumMode: Quarterly, PayYears: 20, ModalPremium: 300,
		Traditional: TraditionalTerms{ROP: true, ROPYears: 10}}
}

func projectMod(t *testing.T, mp ModelPoint, b *assumptions.Basis, months int) Result {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A scale of [1] (or all 1) is level: the projection is the one without it.
func TestModifiedPremiumLevelScaleUnchanged(t *testing.T) {
	want := projectMod(t, modPoint(), modBasis(t, nil), 120).Flows
	for _, scale := range [][]float64{{1}, {1, 1, 1}} {
		got := projectMod(t, modPoint(), modBasis(t, scaledPremium(scale...)), 120).Flows
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("scale %v: cash flows differ from no scale", scale)
		}
	}
}

// A scale of [1, 1, 1.5] leaves years 1-2 unchanged cell by cell, and makes
// every premium from year 3 1.5×, with the trail commission and premium tax
// on it. The first-year acquisition expense and commission do not move, and
// the ROP amount is the premiums actually paid.
func TestModifiedPremiumScale(t *testing.T) {
	base := projectMod(t, modPoint(), modBasis(t, nil), 60).Flows
	mod := projectMod(t, modPoint(), modBasis(t, scaledPremium(1, 1, 1.5)), 60).Flows
	for m := 0; m < 60; m++ {
		k := 1.0
		if m >= 24 {
			k = 1.5
		}
		for _, c := range []struct {
			name      string
			got, want float64
		}{
			{"premiums", mod.Premiums[m], k * base.Premiums[m]},
			{"commissions", mod.Commissions[m], k * base.Commissions[m]},
			{"premium tax", mod.PremiumTax[m], k * base.PremiumTax[m]},
			{"acquisition", mod.AcquisitionExpenses[m], base.AcquisitionExpenses[m]},
			{"in force", mod.InForce[m], base.InForce[m]},
		} {
			if !near(c.got, c.want, 1e-9) {
				t.Fatalf("month %d %s: %v, want %v", m, c.name, c.got, c.want)
			}
		}
		if m < 24 && (mod.Premiums[m] != base.Premiums[m] || mod.ROPAmount[m] != base.ROPAmount[m]) {
			t.Fatalf("month %d: years 1-2 moved", m)
		}
	}
	// ROP: 4 premiums of 300 in each of years 1-2 and of 450 in year 3, no
	// interest, so 3,750 at the end of year 3.
	if !near(mod.ROPAmount[35], 4*300+4*300+4*450, 1e-9) {
		t.Fatalf("ROP amount after year 3: %v", mod.ROPAmount[35])
	}
	// In force at the valuation date, the ROP amount is rebuilt from the
	// scaled premiums.
	mp := modPoint()
	mp.DurationMonths = 40
	later := projectMod(t, mp, modBasis(t, scaledPremium(1, 1, 1.5)), 12).Flows
	if !near(later.ROPAmount[0], mod.ROPAmount[40], 1e-9) || !near(later.Premiums[2]/later.InForce[2], 450, 1e-9) {
		t.Fatalf("rebuilt ROP %v, want %v; premium per policy %v", later.ROPAmount[0], mod.ROPAmount[40], later.Premiums[2]/later.InForce[2])
	}
}

// A record's own schedule replaces modal_premium and the basis' scale; a 0
// is a premium holiday: the premium is due but nothing is paid, and lapses
// go on as the basis says.
func TestModifiedPremiumScheduleAndHoliday(t *testing.T) {
	b := modBasis(t, scaledPremium(1, 1, 1.5))
	mp := modPoint()
	mp.PremiumByPolicyYear = []float64{300, 0, 600}
	f := projectMod(t, mp, b, 48).Flows
	base := projectMod(t, modPoint(), modBasis(t, nil), 48).Flows
	for m := 0; m < 48; m += 3 {
		want := []float64{300, 0, 600, 600}[m/12] * base.InForce[m]
		if !near(f.Premiums[m], want, 1e-9) || !f.PremiumDue[m] {
			t.Fatalf("month %d: premiums %v (due %v), want %v", m, f.Premiums[m], f.PremiumDue[m], want)
		}
		if f.Lapses[m] != base.Lapses[m] {
			t.Fatalf("month %d: lapses %v, want %v", m, f.Lapses[m], base.Lapses[m])
		}
	}
	if !near(f.ROPAmount[35], 4*300+4*600, 1e-9) {
		t.Fatalf("ROP after year 3: %v", f.ROPAmount[35])
	}
	if mp.Premium = nil; mp.PremiumPatternName() != PatternScheduled {
		t.Fatalf("pattern %q", mp.PremiumPatternName())
	}
}

// A UL's planned premium is scaled, then multiplied by its persistency.
func TestModifiedPremiumUL(t *testing.T) {
	b := ulTestBasis(t, 0, 0)
	b.UniversalLife.PremiumPersistency = assumptions.Flat([]float64{0.9})
	b.Premium = scaledPremium(1, 1, 1.5)
	f := projectUL(t, ulPoint(0, 0), b, 36).Flows
	for _, c := range []struct {
		m    int
		want float64
	}{{0, 10 * 1200 * 0.9}, {12, 10 * 1200 * 0.9}, {24, 10 * 1800 * 0.9}} {
		if !near(f.Premiums[c.m], c.want, 1e-9) {
			t.Fatalf("month %d: premiums %v, want %v", c.m, f.Premiums[c.m], c.want)
		}
	}
	mp := ulPoint(0, 0)
	mp.PremiumByPolicyYear = []float64{1200, 600}
	f = projectUL(t, mp, b, 36).Flows
	if !near(f.Premiums[12], 10*600*0.9, 1e-9) || !near(f.Premiums[24], 10*600*0.9, 1e-9) {
		t.Fatalf("scheduled UL premiums %v, %v", f.Premiums[12], f.Premiums[24])
	}
}

// A nonforfeiture basis assumes a level premium: a modified premium whose
// cash value is the nonforfeiture minimum is refused; a cash value table
// works as before.
func TestModifiedPremiumNonforfeiture(t *testing.T) {
	const want = "the SNFL nonforfeiture basis does not take modified premiums"
	project := func(b *assumptions.Basis, mp ModelPoint) error {
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24})
		if err != nil {
			t.Fatal(err)
		}
		e.SetNonforfeitureBasis(fixedNF{cash: 100})
		_, err = e.Project(mp)
		return err
	}
	b := modBasis(t, scaledPremium(1, 1.6))
	if err := project(b, modPoint()); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("scaled, minimum: error %v", err)
	}
	if err := CheckModifiedPremiums(ProductWholeLife, b); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("line check: error %v", err)
	}
	mp := modPoint()
	mp.PremiumByPolicyYear = []float64{300, 500}
	if err := project(modBasis(t, nil), mp); err == nil || !strings.Contains(err.Error(), "premium scheduled: "+want) {
		t.Fatalf("scheduled, minimum: error %v", err)
	}
	min := &assumptions.CashValueSpec{Kind: assumptions.CVNonforfeitureMinimum}
	table := &assumptions.CashValueSpec{Kind: assumptions.CVPctOfFace, ByPolicyYear: []float64{0, 0.05}}
	b.CashValues = assumptions.Flat(&assumptions.CashValueSpec{Kind: assumptions.CVGreatestOf, Of: []*assumptions.CashValueSpec{table, min}})
	if err := project(b, modPoint()); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("scaled, greatest of table and minimum: error %v", err)
	}
	b.CashValues = assumptions.Flat(table)
	if err := project(b, modPoint()); err != nil {
		t.Fatalf("scaled, cash value table: %v", err)
	}
	if err := CheckModifiedPremiums(ProductWholeLife, b); err != nil {
		t.Fatalf("line check with a table: %v", err)
	}
	if err := project(b, mp); err != nil {
		t.Fatalf("scheduled, cash value table: %v", err)
	}
	if err := CheckModifiedPremiums(ProductUL, modBasis(t, scaledPremium(1, 1.6))); err != nil {
		t.Fatalf("UL takes no nonforfeiture basis: %v", err)
	}
}

// uniformNF is a nonforfeiture basis that takes modified premiums (the SNFL
// basis with premium_pattern: uniform_percentage).
type uniformNF struct{ fixedNF }

func (uniformNF) TakesModifiedPremiums() bool { return true }

// A nonforfeiture basis that takes modified premiums values a modified
// premium whose cash value is its minimum, scaled or scheduled.
func TestModifiedPremiumUniformPercentage(t *testing.T) {
	for name, c := range map[string]struct {
		b  *assumptions.Basis
		mp func() ModelPoint
	}{
		"scaled":    {modBasis(t, scaledPremium(1, 1.6)), modPoint},
		"scheduled": {modBasis(t, nil), func() ModelPoint { mp := modPoint(); mp.PremiumByPolicyYear = []float64{300, 500}; return mp }},
	} {
		e, err := NewEngine(c.b, Config{Product: ProductWholeLife, HorizonMonths: 24})
		if err != nil {
			t.Fatal(err)
		}
		e.SetNonforfeitureBasis(uniformNF{fixedNF{cash: 100}})
		if _, err := e.Project(c.mp()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The checks on a record's schedule and on the pattern.
func TestModifiedPremiumValidation(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*ModelPoint)
		want string
	}{
		"negative": {func(mp *ModelPoint) { mp.PremiumByPolicyYear = []float64{300, -1} }, "modal_premium_by_policy_year[1] = -1 must not be negative"},
		"first":    {func(mp *ModelPoint) { mp.PremiumByPolicyYear = []float64{310, 400} }, "must equal it"},
		"single":   {func(mp *ModelPoint) { mp.PremiumMode, mp.PayYears, mp.PremiumByPolicyYear = Single, 1, []float64{300} }, "periodic premiums only"},
		"plt":      {func(mp *ModelPoint) { mp.Traditional.PLTToAge, mp.PremiumByPolicyYear = 90, []float64{300} }, "cannot go with plt_to_age"},
		"fixed_pct": {func(mp *ModelPoint) {
			mp.Premium, mp.PremiumByPolicyYear = &PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnFace, PctByPolicyYear: []float64{0.01}}, []float64{300}
		}, "replaces a fixed_amount premium"},
		"pct scaled": {func(mp *ModelPoint) {
			mp.Premium = &PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnFace, PctByPolicyYear: []float64{0.01}, ScaleByPolicyYear: []float64{1, 2}}
		}, "takes no premium scale"},
		"scale < 0": {func(mp *ModelPoint) { mp.Premium = &PremiumPattern{ScaleByPolicyYear: []float64{1, -0.5}} }, "premium scale by policy year[1] = -0.5 must not be negative"},
	} {
		mp := modPoint()
		mp.Traditional.ROP, mp.Traditional.ROPYears = false, 0
		c.edit(&mp)
		if _, err := Project(mp, modBasis(t, nil), Config{Product: ProductWholeLife, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	// Within 0.01 of modal_premium is equal.
	mp := modPoint()
	mp.PremiumByPolicyYear = []float64{300.004, 400}
	if err := mp.Validate(); err != nil {
		t.Fatal(err)
	}
	// A UL paying its guarantee's minimum premium takes no schedule.
	mp = ulPoint(0, 0)
	mp.UniversalLife.PremiumPattern, mp.PremiumByPolicyYear = PayMinimum, []float64{1200}
	if err := mp.Validate(); err == nil || !strings.Contains(err.Error(), "premium_pattern minimum") {
		t.Fatalf("minimum: error %v", err)
	}
}

// Records with different schedules are not merged; identical ones are, and
// the grouped run equals the seriatim one (grouped checks it). A flexible
// premium FDA record, with a schedule or without, is not averaged by account
// value (SPEC_40a).
func TestModifiedPremiumGrouping(t *testing.T) {
	e, err := NewEngine(modBasis(t, nil), Config{Product: ProductWholeLife, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(id string, sched ...float64) ModelPoint {
		mp := modPoint()
		mp.ID, mp.PremiumByPolicyYear = id, sched
		return mp
	}
	mps := []ModelPoint{mk("a", 300, 450), mk("b", 300, 450), mk("c", 300, 600), mk("d")}
	if n := grouped(t, e, mps); n != 3 { // a+b, c, d
		t.Fatalf("%d model points, want 3", n)
	}
	if k1, k2 := mustKey(t, e, mk("a", 300, 450)), mustKey(t, e, mk("c", 300, 600)); k1 == k2 {
		t.Fatal("schedules not in the grouping key")
	}

	fe, err := NewEngine(fdaFlexBasis(t, 0.03, scaledPremium(1), assumptions.AVMinimumCashValue{}), Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	av := fdaFlex(12, 1000)
	k, err := fe.keyOf(&av)
	if err != nil || k.averaged {
		t.Fatalf("a flexible premium FDA must not be averaged: %v %+v", err, k)
	}
	av.PremiumByPolicyYear = []float64{100, 50}
	if k, _ := fe.keyOf(&av); k.averaged {
		t.Fatal("an FDA record with a premium schedule must not be averaged")
	}
}

func mustKey(t *testing.T, e *Engine, mp ModelPoint) groupKey {
	t.Helper()
	k, err := e.keyOf(&mp)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// The in-force field reads a | list.
func TestModifiedPremiumInforceField(t *testing.T) {
	fields := strings.Replace(strings.Replace(minimalFields, "premium_mode:  {value: single}", "premium_mode:  {value: annual}", 1), "pay_years:     {value: 1}", "pay_years:     {value: 20}", 1) +
		"  modal_premium_by_policy_year: {position: 7}\n"
	l, err := LoadInforceLayout(writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+fields))
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("P1,1,55,20200315,1,900,900|900|1440\nP2,1,55,20200315,1,900,\n"), l, ProductWholeLife)
	if err != nil {
		t.Fatal(err)
	}
	if got := mps[0].PremiumByPolicyYear; !reflect.DeepEqual(got, assumptions.RepeatingVector{900, 900, 1440}) || mps[1].PremiumByPolicyYear != nil {
		t.Fatalf("schedules %v, %v", got, mps[1].PremiumByPolicyYear)
	}
	for data, want := range map[string]string{
		"P1,1,55,20200315,1,900,900|x\n":   "must be a list of numbers separated by |",
		"P1,1,55,20200315,1,900,1000|10\n": "must equal it",
	} {
		if _, err := ReadInforce(strings.NewReader(data), l, ProductWholeLife); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", data, err, want)
		}
	}
	if _, err := ReadInforce(strings.NewReader("P1,1,55,20200315,1,900,900|1000\n"), withConstants(t, l, "annuity_form", "life"), ProductSPIA); err == nil ||
		!strings.Contains(err.Error(), "modal_premium_by_policy_year") {
		t.Fatalf("spia: error %v", err)
	}
}
