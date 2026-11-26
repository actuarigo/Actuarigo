package reserves

// USL01_3a: the deficiency reserve, the cash value floor and the 1985
// endowment test (us_stat_life_adjust.go) against Appendix A
// (the US statutory spec's appendix_a_worked_examples.md, "### L6 ",
// "### L11 ", "### L12 ", "### T3 "; the oracles are
// the US statutory spec's oracle appendix_a_trad_life.py and
// appendix_a_term.py). Annual premiums, curtate options, policy months 12t,
// per 1,000 of face; tolerance 1e-6 unless stated.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// adjCase is a policy valued on a one-band basis with its adjustments.
type adjCase struct {
	lv     *lifeValues
	v, def []float64 // reserve (deficiency included) and deficiency, per policy, at policy months 0..
}

// valueAdjusted values mp on a one-band basis (lifeBasisFile) with the
// line's cash values from issue cvs (nil: none), as an endowment line when
// end is set.
func valueAdjusted(t *testing.T, product, table, rate, method, opts string, mp projection.ModelPoint, end *assumptions.PolicyEndowment, cvs []float64) adjCase {
	t.Helper()
	b, err := loadUSStatBasis(lifeBasisFile(t, product, table, rate, method, opts))
	if err != nil {
		t.Fatal(err)
	}
	return valueOn(t, b, product, mp, end, cvs)
}

func valueOn(t *testing.T, b *usStatBasis, product string, mp projection.ModelPoint, end *assumptions.PolicyEndowment, cvs []float64) adjCase {
	t.Helper()
	if mp.IssueDate.IsZero() {
		mp.IssueDate = date(t, l1Issue)
	}
	if mp.ID == "" {
		mp.ID = "t"
	}
	if mp.Face == 0 {
		mp.Face = 1000
	}
	if mp.PremiumMode == "" {
		mp.PremiumMode = projection.Annual
	}
	mp.PolicyCount = 1
	pb, err := b.resolve(product, &mp)
	if err != nil {
		t.Fatal(err)
	}
	var cv issueCVs
	if cvs != nil {
		cv = func(int) ([]float64, error) { return cvs, nil }
	}
	lv, _, err := lifeValuationWith(&mp, pb, end, cv)
	if err != nil {
		t.Fatal(err)
	}
	v, def, err := usStatLife{}.adjustedValues(&mp, pb, 12*lv.n+12, end, cv)
	if err != nil {
		t.Fatal(err)
	}
	return adjCase{lv, v, def}
}

// Appendix A L11: whole life at 45 with gross premiums 19.50 and 19.00
// below β (CRVM) and, for 19.00, below the net level premium: the
// deficiency reserve is (π − G) × the annuity-due over the remaining
// deficient years, and reserve_eom = basic + deficiency.
func TestUSStatL11DeficiencyReserve(t *testing.T) {
	for _, c := range []struct {
		gross       float64
		method      string
		want        [3]float64 // t = 0, 5, 10
		basic5, at5 float64    // the basic reserve and reserve_eom at month 60
	}{
		{19.50, "crvm", [3]float64{10.232408, 10.027457, 9.042451}, 66.664980, 76.692436},
		{19.50, "net_level", [3]float64{0, 0, 0}, 81.049435, 81.049435},
		{19.00, "crvm", [3]float64{17.762347, 17.406573, 15.696711}, 66.664980, 66.664980 + 17.406573},
		{19.00, "net_level", [3]float64{3.288662, 3.022118, 2.725253}, 81.049435, 81.049435 + 3.022118},
	} {
		name := fmt.Sprintf("G %.2f %s", c.gross, c.method)
		mp := wl45(55, 0)
		mp.ModalPremium = c.gross
		a := valueAdjusted(t, projection.ProductWholeLife, cso80, "0.045", c.method, "deficiency: svl", mp, nil, nil)
		for i, yr := range []int{0, 5, 10} {
			check(t, fmt.Sprintf("%s deficiency t=%d", name, yr), a.lv.D[yr], c.want[i], tol6)
			check(t, fmt.Sprintf("%s deficiency_reserve_eom month %d", name, 12*yr), a.def[12*yr], c.want[i], tol6)
			if c.want[i] == 0 && a.def[12*yr] != 0 {
				t.Errorf("%s: deficiency at %d = %v, want exactly 0", name, yr, a.def[12*yr])
			}
		}
		check(t, name+" basic V5", a.lv.V[5], c.basic5, tol6)
		check(t, name+" reserve_eom month 60", a.v[60], c.at5, tol6)
		for m := range a.v {
			check(t, fmt.Sprintf("%s reserve = basic + deficiency, month %d", name, m), a.v[m],
				valueLife(t, projection.ProductWholeLife, cso80, "0.045", c.method, "", mp).v[m]+a.def[m], 1e-9)
			if m > 24 {
				break
			}
		}
	}
	// Without the option: no deficiency, the same reserve.
	mp := wl45(55, 0)
	mp.ModalPremium = 19.5
	a := valueAdjusted(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", mp, nil, nil)
	if a.def != nil || a.lv.D != nil {
		t.Error("deficiency written without deficiency: svl")
	}
}

// Appendix A T3: a YRT scale (2017 CSO M NS composite, 40, 4.25%) with the
// tabular cost as the valuation net premium: terminal reserves 0; gross
// 0.25, 0.30, 0.40, 0.55, 0.70 give the deficiency reserve d = 0..4.
func TestUSStatT3YRTDeficiency(t *testing.T) {
	mp := term40(5)
	mp.PremiumByPolicyYear = []float64{0.25, 0.30, 0.40, 0.55, 0.70}
	a := valueAdjusted(t, projection.ProductTerm, cso17, "0.0425", "crvm", "model_830: false, timing: terminal_interpolated, deficiency: svl, deficiency_net_premium: tabular_cost", mp, nil, nil)
	lv := a.lv
	for y, want := range []float64{0.191847, 0.345324, 0.489209, 0.575540, 0.671463} {
		check(t, fmt.Sprintf("tabular cost year %d", y+1), lv.net(y+1), want, tol6)
	}
	for d, want := range []float64{0.148022, 0.154344, 0.113695, 0.025540, 0} {
		check(t, fmt.Sprintf("deficiency d=%d", d), lv.D[d], want, tol6)
		check(t, fmt.Sprintf("deficiency_reserve_eom month %d", 12*d), a.def[12*d], want, tol6)
		check(t, fmt.Sprintf("basic terminal reserve %d", d), lv.V[d], 0, 1e-9)
		check(t, fmt.Sprintf("reserve_eom month %d", 12*d), a.v[12*d], want, tol6)
	}
	check(t, "basic terminal reserve 5", lv.V[5], 0, 1e-9)
}

// Appendix A L12: CRVM whole life (L2) floored at a contract cash value
// equal to the net level reserve at 5.75% (net premium 16.720534): the floor
// binds in years 1–6; the SNFL minimum (L13) never binds.
func TestUSStatL12CashValueFloor(t *testing.T) {
	crvm := valueLife(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "", wl45(55, 0))
	contract := valueLife(t, projection.ProductWholeLife, cso80, "0.0575", "net_level", "", wl45(55, 0))
	check(t, "contract net premium", contract.lv.P, 16.720534, tol6)
	held := func(m int) (float64, float64) { return floorAtCashValue(crvm.v[m], contract.v[m]) }
	for yr, want := range map[int]float64{1: 13.013519, 2: 26.459233, 5: 69.532087, 6: 84.805787, 7: 102.376914, 10: 158.347279, 20: 360.815548} {
		h, _ := held(12 * yr)
		check(t, fmt.Sprintf("held t=%d", yr), h, want, tol6)
	}
	if _, ex := held(12); math.Abs(ex-13.013519) > tol6 {
		t.Errorf("cash_value_floor_excess at month 12 = %.6f, want 13.013519", ex)
	}
	last := 0
	for yr := 1; yr <= 50; yr++ {
		if _, ex := held(12 * yr); ex > 0 {
			last = yr
		}
	}
	if last != 6 {
		t.Errorf("last duration the floor binds = %d, want 6", last)
	}
	// The SNFL minimum (L13, 5.75%) stays below CRVM at every anniversary.
	mp := l13Policy(55, projection.TraditionalTerms{})
	mp.ModalPremium = 20
	s := nfSchedule(t, l13Basis(t), mp, 660)
	for yr := 1; yr <= 54; yr++ {
		if _, ex := floorAtCashValue(crvm.v[12*yr], s.CashValue[12*yr]); ex > 1e-9 {
			t.Errorf("SNFL minimum binds at t=%d: cash value %.6f, CRVM %.6f", yr, s.CashValue[12*yr], crvm.v[12*yr])
		}
	}
}

// l6 is Appendix A L6's 20-year endowment at 45 with gross premiums g1 then
// 45.
func l6(g1 float64) projection.ModelPoint {
	mp := wl45(20, 0)
	mp.ModalPremium, mp.PremiumByPolicyYear = g1, []float64{g1, 45}
	mp.Traditional.CoverageYears = 20
	return mp
}

// Appendix A L6: the 1985 endowment / excess first-year premium test on a
// 20-year endowment. Case A (120 then 45, the SNFL minimum cash values with
// the uniform percentage): T = 3 and the normal reserve binds; case B (400
// then 45, contract cash values 300 and 390): T = 2 and the recalculated
// reserve binds, by the order of the cap and the 15% reduction.
func TestUSStatL6EndowmentTest1985(t *testing.T) {
	end := &assumptions.PolicyEndowment{MaturityPct: 1}
	opts := func(capFirst bool) string {
		return fmt.Sprintf("endowment_test_1985: {issued_from: 1985-01-01, cap_then_reduce: %v}", capFirst)
	}
	// Case A: the SNFL minimum (2b's uniform percentage, 5.75%) from issue.
	nfmp := endowment(20, 20)
	nfmp.ModalPremium, nfmp.PremiumByPolicyYear = 120, []float64{120, 45}
	cvA := nfSchedule(t, l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\npremium_pattern: uniform_percentage"), nfmp, 240).CashValue
	normalA := valueAdjusted(t, projection.ProductEndowment, cso80, "0.045", "crvm", "", l6(120), end, nil)
	for yr, want := range map[int]float64{1: 64.446588, 2: 96.903102, 3: 130.636435, 4: 165.714666, 5: 202.198301, 10: 408.176067} {
		check(t, fmt.Sprintf("A normal CRVM t=%d", yr), normalA.v[12*yr], want, tol6)
	}
	for _, c := range []struct {
		capFirst bool
		recalc   [2]float64
	}{{true, [2]float64{48.936549, 70.361873}}, {false, [2]float64{44.084284, 67.876130}}} {
		a := valueAdjusted(t, projection.ProductEndowment, cso80, "0.045", "crvm", opts(c.capFirst), l6(120), end, cvA)
		name := fmt.Sprintf("A cap_then_reduce %v", c.capFirst)
		if a.lv.ending != 3 {
			t.Errorf("%s: assumed ending date %d, want 3", name, a.lv.ending)
		}
		check(t, name+" recalculated t=1", a.lv.recalc[1], c.recalc[0], tol6)
		check(t, name+" recalculated t=2", a.lv.recalc[2], c.recalc[1], tol6)
		check(t, name+" recalculated t=3 (the cash value)", a.lv.recalc[3], 92.492568, tol6)
		for yr, want := range map[int]float64{1: 64.446588, 2: 96.903102, 3: 130.636435, 4: 165.714666, 5: 202.198301, 10: 408.176067} {
			check(t, fmt.Sprintf("%s held t=%d", name, yr), a.v[12*yr], want, tol6)
		}
	}
	// Case B: contract cash values 300 at t = 1 and 390 at t = 2.
	cvB := make([]float64, 241)
	cvB[12], cvB[24] = 300, 390
	normalB := valueAdjusted(t, projection.ProductEndowment, cso80, "0.045", "crvm", "", l6(400), end, nil)
	check(t, "B normal CRVM t=1", normalB.v[12], 186.144856, tol6)
	check(t, "B normal CRVM t=2", normalB.v[24], 214.379376, tol6)
	for _, c := range []struct {
		capFirst bool
		held1    float64
	}{{true, 339.327550}, {false, 337.161535}} {
		a := valueAdjusted(t, projection.ProductEndowment, cso80, "0.045", "crvm", opts(c.capFirst), l6(400), end, cvB)
		name := fmt.Sprintf("B cap_then_reduce %v", c.capFirst)
		if a.lv.ending != 2 {
			t.Errorf("%s: assumed ending date %d, want 2", name, a.lv.ending)
		}
		check(t, name+" held t=1", a.v[12], c.held1, tol6)
		check(t, name+" held t=2", a.v[24], 390, 1e-9)
		check(t, name+" held t=3 (after T: normal)", a.v[36], 243.724624, tol6)
		check(t, name+" held t=10 (normal)", a.v[120], normalB.v[120], 1e-12)
	}
	// Issued before issued_from: the test does not apply.
	early := l6(400)
	early.IssueDate = date(t, "1984-12-31")
	a := valueAdjusted(t, projection.ProductEndowment, cso80, "0.045", "crvm", opts(true), early, end, cvB)
	if a.lv.ending != 0 {
		t.Errorf("issued before issued_from: ending date %d", a.lv.ending)
	}
	// Without a source of cash values the test refuses the policy.
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductEndowment, cso80, "0.045", "crvm", opts(true)))
	if err != nil {
		t.Fatal(err)
	}
	mp := l6(400)
	mp.ID, mp.IssueDate, mp.Face, mp.PolicyCount, mp.PremiumMode = "b", date(t, l1Issue), 1000, 1, projection.Annual
	pb, err := b.resolve(projection.ProductEndowment, &mp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (usStatLife{}).policyValues(&mp, pb, 300, end); err == nil || !strings.Contains(err.Error(), "cash values from issue") {
		t.Errorf("no cash values: %v", err)
	}
}

// The adjustments' option errors: endowment_test_1985 without
// cap_then_reduce names it (no default: L6's two values stand), and the
// other misuses are refused.
func TestUSStatAdjustOptionErrors(t *testing.T) {
	for _, c := range []struct {
		product, method, opts, want string
	}{
		{projection.ProductEndowment, "crvm", "endowment_test_1985: {issued_from: 1985-01-01}", "cap_then_reduce"},
		{projection.ProductEndowment, "crvm", "endowment_test_1985: {}", "cap_then_reduce"},
		{projection.ProductEndowment, "crvm", "endowment_test_1985: {cap_then_reduce: true, order: x}", `unknown key "order"`},
		{projection.ProductEndowment, "crvm", "endowment_test_1985: {cap_then_reduce: true, issued_from: 1985-13-01}", "issued_from"},
		{projection.ProductEndowment, "net_level", "endowment_test_1985: {cap_then_reduce: true}", "net_level"},
		{projection.ProductWholeLife, "crvm", "deficiency: gross", "deficiency"},
		{projection.ProductWholeLife, "crvm", "deficiency_net_premium: method", "set deficiency: svl"},
		{projection.ProductWholeLife, "crvm", "deficiency: svl, deficiency_net_premium: tabular_cost", "attained-age term"},
		{projection.ProductTerm, "crvm", "deficiency: svl, deficiency_net_premium: gross", "deficiency_net_premium"},
		{projection.ProductWholeLife, "crvm", "cash_value_floor: yes", "cash_value_floor"},
	} {
		table := cso80
		if c.product == projection.ProductTerm {
			table = cso17
		}
		_, err := loadUSStatBasis(lifeBasisFile(t, c.product, table, "0.045", c.method, c.opts))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s {%s}: %v, want %q", c.product, c.method, c.opts, err, c.want)
		}
	}
	// The defaults: issued_from 1985-01-01; deficiency_net_premium method.
	for _, o := range []string{"endowment_test_1985: {cap_then_reduce: false}", "deficiency: svl, deficiency_net_premium: method, cash_value_floor: false"} {
		if _, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductEndowment, cso80, "0.045", "crvm", o)); err != nil {
			t.Errorf("{%s}: %v", o, err)
		}
	}
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductEndowment, cso80, "0.045", "crvm", "endowment_test_1985: {cap_then_reduce: false}"))
	if err != nil {
		t.Fatal(err)
	}
	if got := b.products[projection.ProductEndowment][0].life.adjust.test1985.issuedFrom; !got.Equal(test1985Date) {
		t.Errorf("issued_from default %v", got)
	}
}

// AG I ¶3: the deficiency reserve is recalculated on the maximum valuation
// rate in effect at issue: a {formula: life_svl} band values a policy at
// its issue year's rate (the same as a {fixed} band at that rate), not at
// a later year's.
func TestUSStatDeficiencyAGIBasis(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "moodys.csv"), []byte(mustRead(t, "../testdata/us_stat/moodys_june30.csv")), 0o644); err != nil {
		t.Fatal(err)
	}
	band := func(rate string) string {
		return fmt.Sprintf(`label: {valuation_basis: x, regulatory_regime: y}
rate_tables:
  moodys: moodys.csv
products:
  term:
    bands:
      - {name: C, issued_from: 1990-01-01, issued_to: 2099-12-31, mortality: %s,
         valuation_rate: %s, nonforfeiture_rate: {fixed: 0.05},
         options: {method: crvm, deficiency: svl, table_age_basis: anb, policy_age_basis: anb}}
`, mustAbs(t, cso17), rate)
	}
	load := func(rate string) *usStatBasis {
		p := filepath.Join(dir, "basis.yaml")
		if err := os.WriteFile(p, []byte(band(rate)), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := loadUSStatBasis(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	formula := load("{formula: life_svl, series: moodys, seed: {year: 1981, le10: 0.045, 10to20: 0.045, gt20: 0.045}}")
	policy := func(issue string) projection.ModelPoint {
		mp := term40(20)
		mp.ModalPremium, mp.IssueDate = 1.0, date(t, issue) // below the net premiums: deficient
		return mp
	}
	rateOf := func(issue string) float64 {
		mp := policy(issue)
		mp.ID = "x"
		pb, err := formula.resolve(projection.ProductTerm, &mp)
		if err != nil {
			t.Fatal(err)
		}
		return pb.valuationRate
	}
	issue, valuation := "2003-06-30", "2026-03-15"
	ri, rv := rateOf(issue), rateOf(valuation)
	if ri == rv {
		t.Fatalf("the issue year's rate %v equals the valuation year's: pick another year", ri)
	}
	got := valueOn(t, formula, projection.ProductTerm, policy(issue), nil, nil)
	atIssue := valueOn(t, load(fmt.Sprintf("{fixed: %v}", ri)), projection.ProductTerm, policy(issue), nil, nil)
	atValuation := valueOn(t, load(fmt.Sprintf("{fixed: %v}", rv)), projection.ProductTerm, policy(issue), nil, nil)
	if got.lv.D[0] <= 0 {
		t.Fatal("no deficiency: the test needs a deficient policy")
	}
	for _, yr := range []int{0, 1, 5, 10, 19} {
		check(t, fmt.Sprintf("deficiency t=%d at the issue year's rate %v", yr, ri), got.lv.D[yr], atIssue.lv.D[yr], 1e-12)
	}
	if math.Abs(got.lv.D[1]-atValuation.lv.D[1]) < 1e-6 {
		t.Errorf("deficiency at t=1 %.6f equals the valuation year's rate's (%v) %.6f", got.lv.D[1], rv, atValuation.lv.D[1])
	}
}

// Through the engine: a whole life record (30 then 10, valued three years
// and four months after issue, at 8%) on a line whose nonforfeiture basis is the
// SNFL minimum with the uniform percentage, on a band with all three
// options. The 1985 test reads the line's cash values from issue
// (projection.IssueCashValues), the deficiency and the floor's excess are
// written for the policies in force at each month-end, and reserve_eom is
// max(basic + deficiency, cash value) per policy; a band without the
// options writes no adjustment column.
func TestUSStatAdjustThroughEngine(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	b := &assumptions.Basis{
		MortalityTable:    assumptions.Flat(tbl),
		MortalityScalar:   assumptions.Flat(1.0),
		LapseByPolicyYear: assumptions.Flat([]float64{0.05}),
		DiscountRate:      0.05,
	}
	nf := l13Basis(t, "premium_annuity: annual", "premium_annuity: annual\npremium_pattern: uniform_percentage")
	issue := "2022-10-01"
	rec := projection.ModelPoint{ID: "wl45", IssueAge: 45, IssueDate: date(t, issue), Face: 1000, PolicyCount: 10,
		PremiumMode: projection.Annual, PayYears: 55, ModalPremium: 30, PremiumByPolicyYear: []float64{30, 10}}
	project := func(opts string) (projection.Result, *projection.Aggregate) {
		e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 120, ValuationDate: date(t, "2026-01-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetNonforfeitureBasis(nf)
		cfg := filepath.Join(t.TempDir(), "reserves.yaml")
		os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: "+lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.08", "crvm", opts)+"\n"), 0o644)
		rb, err := Load(cfg)
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(rb.ForProduct(projection.ProductWholeLife).ReserveBasis)
		r, err := e.Project(rec)
		if err != nil {
			t.Fatal(err)
		}
		a := projection.NewAggregate(120)
		a.AddPolicy(&r.Flows, r.Summary)
		return r, a
	}
	opts := "deficiency: svl, cash_value_floor: true, endowment_test_1985: {cap_then_reduce: true}"
	r, agg := project(opts)
	cf := &r.Flows
	if !cf.HasStatAdjustments() || agg.USStat == nil {
		t.Fatal("the adjustment columns are not written")
	}
	// The reference: the same policy valued from issue, on the SNFL
	// minimum from issue.
	ref := rec
	ref.PolicyCount = 1
	cvs := nfSchedule(t, nf, ref, 55*12).CashValue
	want := valueAdjusted(t, projection.ProductWholeLife, cso80, "0.08", "crvm", opts, ref, nil, cvs)
	if want.lv.ending == 0 {
		t.Fatal("the reference has no assumed ending date: the 1985 test is not exercised")
	}
	start := r.Summary.ModelPoint.DurationMonths
	binds := 0
	for m := range 119 {
		inForce := cf.InForce[m+1]
		held, excess := floorAtCashValue(want.v[start+m+1], cf.CashValueEOM[m])
		if excess > 0 {
			binds++
		}
		check(t, fmt.Sprintf("reserve_eom month %d", m), cf.Reserves[m], inForce*held, 1e-9)
		check(t, fmt.Sprintf("deficiency_reserve_eom month %d", m), cf.DeficiencyReserves[m], inForce*want.def[start+m+1], 1e-9)
		check(t, fmt.Sprintf("cash_value_floor_excess_eom month %d", m), cf.CashValueFloorExcess[m], inForce*excess, 1e-9)
		check(t, fmt.Sprintf("aggregate deficiency month %d", m), agg.USStat.DeficiencyReserves[m], cf.DeficiencyReserves[m], 0)
		check(t, fmt.Sprintf("cash value month %d (from issue)", m), cf.CashValueEOM[m], cvs[start+m+1], 1e-9)
	}
	if want.def[start+1] <= 0 {
		t.Error("no deficiency in the projection: the test does not exercise it")
	}
	if binds == 0 {
		t.Error("the floor never binds: the test does not exercise it")
	}
	t.Logf("assumed ending date %d; floor binds in %d of 119 months", want.lv.ending, binds)

	// Without the options: no adjustment column, the basic reserve.
	r, agg = project("")
	if r.Flows.HasStatAdjustments() || agg.USStat != nil {
		t.Error("adjustment columns written without the options")
	}
}
