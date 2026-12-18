package reserves

// USL02_1 Phase 3: Model 830 (XXX) for term against Appendix A's T4–T8b
// (the US statutory spec's appendix_a_worked_examples.md, "### T4 " to
// "### T8b "; the oracle is the US statutory spec's oracle
// appendix_a_term.py, ex_T4 to ex_T8b). Per 1,000 of face.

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

// cso17Rates is the 2017 CSO M NS composite block (Appendix A's T5–T8).
func cso17Rates(t *testing.T) *assumptions.SelectUltimateTable {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV(cso17)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := tbl.For("", assumptions.TableKey{Sex: assumptions.Male, Smoker: assumptions.Nonsmoker})
	if err != nil {
		t.Fatal(err)
	}
	return blk
}

// ultAt is the table's ultimate rate at an attained age.
func ultAt(tbl *assumptions.SelectUltimateTable, att int) float64 {
	return tbl.Qx(att-tbl.SelectPeriod, tbl.SelectPeriod+1)
}

// xxxProduct is Appendix A T5's product: a 20-year level term at level per
// 1,000 then a guaranteed ART scale to attained age 94, round(3 × 1,000 ×
// q_ult(39 + t) × 1.005^(t − 21), 2), issue age 40 (index y, 1..55).
func xxxProduct(t *testing.T, level float64) []float64 {
	tbl := cso17Rates(t)
	g := make([]float64, 56)
	for y := 1; y <= 55; y++ {
		if y <= 20 {
			g[y] = level
		} else {
			g[y] = math.Round(3*1000*ultAt(tbl, 39+y)*math.Pow(1.005, float64(y-21))*100) / 100
		}
	}
	return g
}

// xxxPoint is a term policy of 1,000 at issue age 40 with the guaranteed
// gross premiums g (index y) over its cover.
func xxxPoint(t *testing.T, g []float64) projection.ModelPoint {
	mp := term40(len(g) - 1)
	mp.PremiumByPolicyYear = append([]float64(nil), g[1:]...)
	mp.IssueDate, mp.ID, mp.PolicyCount, mp.Face, mp.PremiumMode = date(t, l1Issue), "xxx", 1, 1000, projection.Annual
	return mp
}

// xxxBasis resolves mp on a one-band term basis.
func xxxBasis(t *testing.T, rate, nf, opts string, mp *projection.ModelPoint) *usStatPolicyBasis {
	t.Helper()
	p := lifeBasisFile(t, projection.ProductTerm, cso17, rate, "crvm", opts)
	if nf != "" {
		body := strings.Replace(mustRead(t, p), "nonforfeiture_rate: {fixed: "+rate+"}", "nonforfeiture_rate: {fixed: "+nf+"}", 1)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := loadUSStatBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductTerm, mp)
	if err != nil {
		t.Fatal(err)
	}
	return pb
}

func segsString(s []segment) string {
	var parts []string
	for _, x := range s {
		parts = append(parts, fmt.Sprintf("(%d-%d)", x.from, x.to))
	}
	return strings.Join(parts, ",")
}

// Appendix A T5: the segment test with and without the 1% adjustment, the
// zero-then-positive rule, ROP's level premium, the short first segment.
func TestUSStatT5Segments(t *testing.T) {
	tbl := cso17Rates(t)
	g := xxxProduct(t, 1.50)
	q := make([]float64, 56)
	for y := 1; y <= 55; y++ {
		q[y] = tbl.Qx(40, y)
		if y > 20 {
			q[y] = ultAt(tbl, 39+y)
		}
	}
	check(t, "year-21 premium ratio", g[21]/g[20], 9.480000, tol6)
	check(t, "year-21 mortality ratio", q[21]/q[20], 1.104895, tol6)
	none := segmentsOf(g, q, 55, 0)
	if len(none) != 36 || none[0] != (segment{1, 20}) || none[1] != (segment{21, 21}) || none[2] != (segment{22, 22}) {
		t.Errorf("no adjustment: %d segments %s", len(none), segsString(none))
	}
	if s := segmentsOf(g, q, 55, 0.01); segsString(s) != "(1-20),(21-55)" {
		t.Errorf("1%% adjustment: %s", segsString(s))
	}
	qz := []float64{0, tbl.Qx(40, 1), tbl.Qx(40, 2), tbl.Qx(40, 3), tbl.Qx(40, 4), tbl.Qx(40, 5)}
	if s := segmentsOf([]float64{0, 0, 2, 2, 2, 2}, qz, 5, 0); segsString(s) != "(1-1),(2-5)" {
		t.Errorf("0,2,2,2,2: %s", segsString(s))
	}
	if s := segmentsOf([]float64{0, 0, 0, 2, 2}, qz, 4, 0); segsString(s) != "(1-2),(3-4)" {
		t.Errorf("0,0,2,2: %s", segsString(s))
	}
	rop := make([]float64, 21)
	qr := make([]float64, 21)
	for y := 1; y <= 20; y++ {
		rop[y], qr[y] = 6, tbl.Qx(40, y)
	}
	if s := segmentsOf(rop, qr, 20, 0); segsString(s) != "(1-20)" {
		t.Errorf("ROP level 20-year: %s", segsString(s))
	}
	// Short first segment: 5-year level 0.80, then ART from year 6.
	g5 := make([]float64, 56)
	q5 := make([]float64, 56)
	for y := 1; y <= 55; y++ {
		g5[y], q5[y] = 0.80, tbl.Qx(40, y)
		if y > 5 {
			g5[y] = math.Round(3*1000*ultAt(tbl, 39+y)*math.Pow(1.005, float64(y-6))*100) / 100
			q5[y] = ultAt(tbl, 39+y)
		}
	}
	if s := segmentsOf(g5, q5, 55, 0.01); segsString(s[:2]) != "(1-5),(6-55)" {
		t.Errorf("short first segment: %s", segsString(s))
	}
	// Property: premiums growing exactly like q are one segment.
	gq := make([]float64, 56)
	for y := 1; y <= 55; y++ {
		gq[y] = 1000 * q[y]
	}
	if s := segmentsOf(gq, q, 55, 0); len(s) != 1 {
		t.Errorf("premiums ∝ q: %s", segsString(s))
	}
}

// Appendix A T6: segmented (first segment CRVM FPT, then net level) vs
// unitary (CRVM over the whole policy), the greater, and the tabular cost
// minimum on the mean reserve, at 3.50% with the 1% adjustment, through the
// engine (the band's options and the policy's premium schedule).
func TestUSStatT6SegmentedVsUnitary(t *testing.T) {
	mp := xxxPoint(t, xxxProduct(t, 1.50))
	pb := xxxBasis(t, "0.035", "", "timing: mean, segment_mortality_adjustment: 0.01", &mp)
	v, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if segsString(v.segs) != "(1-20),(21-55)" || v.exempt || !v.segmented() {
		t.Fatalf("segments %s, exempt %v", segsString(v.segs), v.exempt)
	}
	seg, unit := v.cands[0], v.cands[1]
	check(t, "segment-1 uniform percentage", seg.net(2)/1.50, 0.99021277, 1e-8)
	check(t, "year-1 net premium", seg.net(1), 0.193237, tol6)
	check(t, "segment-2 uniform percentage", seg.net(21)/xxxProduct(t, 1.50)[21], 0.29096319, 1e-8)
	check(t, "unitary uniform percentage", unit.net(2)/1.50, 0.31096532, 1e-8)
	check(t, "unitary year-1 net premium", unit.net(1), 0.193237, tol6)
	for d, w := range map[int][2]float64{2: {1.177729, 0.122818}, 5: {4.219871, -0.231667}, 10: {7.826352, -3.162124}, 13: {8.443932, -7.085778},
		20: {0, -28.494138}, 21: {-0.459871, -29.795972}, 30: {-6.901288, -44.428229}, 50: {-34.956146, -78.566590}} {
		check(t, fmt.Sprintf("segmented V%d", d), seg.V[d], w[0], tol6)
		check(t, fmt.Sprintf("unitary V%d", d), unit.V[d], w[1], tol6)
	}
	pb.xxx = &xxxTally{}
	me, err := usStatLife{}.monthEndValues(&mp, pb, 12*55, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := xxxMonthEnd(&mp, pb, 12*55, nil, nil); err != nil {
		t.Fatal(err)
	}
	if l := pb.xxx.lines(); len(l) != 1 || !strings.Contains(l[0], "Model 830 (XXX): 1 model points (1.00 policies) segmented: the segmented reserve binds throughout for 1.00") {
		t.Errorf("run-log lines %q", l)
	}
	// The independently calculated annual cost in year 25 is
	// 2 × $3.463768. At month 289 eleven months remain, so the
	// floor is $3.463768 × 11/6; at month 300 it has run off.
	check(t, "year 25, eleven months of tabular cost", me.reserve[289], 3.463768*11/6, 2e-6)
	check(t, "year 25 at anniversary, unfloored mean", me.reserve[300], 0.752444, tol6)
	for m := 0; m <= 12*55; m++ {
		y := max(1, (m+11)/12)
		mean := func(c *lifeValues) float64 {
			return (c.V[y-1] + c.net(y) + c.V[y]) / 2
		}
		want := math.Max(0, math.Max(mean(seg), mean(unit)))
		want = math.Max(want, v.cost[y]*float64(12*y-m)/12)
		check(t, fmt.Sprintf("held mean month %d", m), me.reserve[m], want, tol6)
	}
}

// Appendix A T7: the deficiency reserve on the segments, level premium
// 1.30, X-factors 100%, 90% and 70% on the first segment's mortality.
func TestUSStatT7DeficiencyXFactors(t *testing.T) {
	g := xxxProduct(t, 1.30)
	mp := xxxPoint(t, g)
	base := "timing: terminal_interpolated, segment_mortality_adjustment: 0.01, deficiency: svl"
	xs := func(x float64) string {
		f := make([]string, 20)
		for i := range f {
			f[i] = fmt.Sprint(x)
		}
		return ", x_factors: [" + strings.Join(f, ", ") + "]"
	}
	for _, c := range []struct {
		opts string
		want map[int]float64
	}{
		{base, map[int]float64{0: 2.519267, 1: 2.607963, 2: 2.508339, 5: 2.189525, 10: 1.581818, 15: 0.861231, 19: 0.185319, 20: 0}},
		{base + xs(0.9), map[int]float64{0: 0.510584, 1: 0.528550, 2: 0.391328, 5: 0.024418, 10: 0, 19: 0, 20: 0}},
		{base + xs(0.7), map[int]float64{0: 0, 2: 0, 5: 0, 10: 0, 19: 0}},
	} {
		pb := xxxBasis(t, "0.035", "", c.opts, &mp)
		v, err := xxxValuation(&mp, pb, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if segsString(v.segs) != "(1-20),(21-55)" {
			t.Fatalf("segments %s", segsString(v.segs))
		}
		check(t, "basic V10 (as T6)", math.Max(v.cands[0].V[10], v.cands[1].V[10]), 7.826352, tol6)
		for d, w := range c.want {
			check(t, fmt.Sprintf("%s: deficiency d=%d", c.opts[len(base):], d), v.D[d], w, tol6)
		}
		for d := 21; d <= 55; d++ {
			if v.D[d] != 0 {
				t.Errorf("segment 2 deficiency at %d: %v", d, v.D[d])
			}
		}
		me, err := usStatLife{}.monthEndValues(&mp, pb, 12*55, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		check(t, "deficiency_reserve_eom month 120", me.deficiency[120], c.want[10], tol6)
	}
	// The renewal net premium on 90% mortality.
	pb := xxxBasis(t, "0.035", "", base, &mp)
	v, _ := xxxValuation(&mp, pb, nil, nil)
	check(t, "renewal net premium", v.cands[0].net(2), 1.485319, tol6)
}

// ropCV is T8's (scale "a") or T8b's ("b") cash value per 1,000 at each
// anniversary, as the line's cash values from issue (month 12t).
func ropCV(scale string) issueCVs {
	f := []float64{0, 0, 0, 0, .10, .15, .20, .25, .30, .35, .40, .45, .50, .55, .75, .80, .85, .90, .95, 1.00}
	return func(months int) ([]float64, error) {
		out := make([]float64, months+1)
		for k := 12; k <= months; k += 12 {
			t := k / 12
			switch scale {
			case "a":
				out[k] = f[t-1] * float64(t) * 6
			default:
				if t >= 10 {
					out[k] = float64(t) * 6
				}
			}
		}
		return out, nil
	}
}

// Appendix A T8 and T8b: a 20-year ROP term (level 6.00, the return of
// premium of 120 at year 20 a pure endowment) at 3.75%, the unusual cash
// value test at the nonforfeiture rate 4.75%, and the §6D floor.
func TestUSStatT8UnusualCashValue(t *testing.T) {
	g := make([]float64, 21)
	for y := 1; y <= 20; y++ {
		g[y] = 6
	}
	mp := xxxPoint(t, g)
	end := &assumptions.PolicyEndowment{MaturityPct: 0.12}
	pb := xxxBasis(t, "0.0375", "0.0475", "timing: terminal_interpolated", &mp)
	v, err := xxxValuation(&mp, pb, end, ropCV("a"))
	if err != nil {
		t.Fatal(err)
	}
	if !v.unusual || len(v.cands) != 3 || segsString(v.segs) != "(1-20)" {
		t.Fatalf("unusual %v, %d candidates, segments %s", v.unusual, len(v.cands), segsString(v.segs))
	}
	basic := v.cands[0]
	check(t, "renewal net premium", basic.net(2), 5.646571, tol6)
	check(t, "basic V10", basic.V[10], 53.4147, 1e-4)
	check(t, "basic V15", basic.V[15], 86.7324, 1e-4)
	floor := v.cands[2]
	check(t, "§6D floor V10 (before the unusual year 15)", floor.V[10], 42.2859, 1e-4)
	check(t, "§6D floor V15 (the unusual cash value)", floor.V[15], 67.5, 1e-9)
	check(t, "§6D(2) net premium after year 15", floor.net(16), 9.804227, tol6)
	me, err := usStatLife{}.monthEndValues(&mp, pb, 240, end, ropCV("a"))
	if err != nil {
		t.Fatal(err)
	}
	for d, w := range map[int]float64{5: 22.5456, 10: 53.4147, 15: 86.7324, 19: 113.6548, 20: 120} {
		check(t, fmt.Sprintf("held (A) at %d", d), me.reserve[12*d], w, 1e-4)
	}
	// At the valuation rate years 18–20 would be unusual too; at the
	// nonforfeiture rate only 15.
	pbV := xxxBasis(t, "0.0375", "0.0375", "timing: terminal_interpolated", &mp)
	vV, _ := xxxValuation(&mp, pbV, end, ropCV("a"))
	if f := vV.cands[2]; math.Abs(f.V[18]-97.2) > 1e-9 || math.Abs(f.V[19]-108.3) > 1e-9 {
		t.Errorf("at the valuation rate: floor at 18, 19 = %v, %v (the cash values: unusual)", f.V[18], f.V[19])
	}

	// T8b: the cash value 0 to year 9, then all the premiums paid: year 10
	// unusual, the §6D floor binds.
	vb, err := xxxValuation(&mp, pb, end, ropCV("b"))
	if err != nil {
		t.Fatal(err)
	}
	fb := vb.cands[2]
	check(t, "T8b §6D(1) renewal net premium", fb.net(2), 6.249502, tol6)
	check(t, "T8b §6D(2) net premium", fb.net(11), 4.867226, tol6)
	meb, err := usStatLife{}.monthEndValues(&mp, pb, 240, end, ropCV("b"))
	if err != nil {
		t.Fatal(err)
	}
	for d, w := range map[int]float64{2: 6.1261, 5: 25.1961, 9: 52.7687, 10: 60, 11: 65.9360, 13: 78.0342, 15: 90.3375, 19: 114.4342, 20: 120} {
		check(t, fmt.Sprintf("T8b held at %d (before the cash value floor)", d), meb.reserve[12*d], w, 1e-4)
	}
}

// Appendix A T4: Rudolph (2013) Table 4's CRVM column on the backed-out
// 2001 CSO M NS ALB rates, 3.50%, deaths mid-year: a 20-year level term is
// one segment, its first-segment CRVM the pre-XXX reserve.
func TestUSStatT4RudolphSegmented(t *testing.T) {
	q := []float64{0.00152, 0.00166, 0.00181, 0.00200, 0.00221, 0.00244, 0.00267, 0.00287, 0.00300, 0.00320, 0.00346, 0.00378, 0.00416,
		0.00462, 0.00518, 0.00583, 0.00648, 0.00712, 0.00776, 0.00851}
	var b strings.Builder
	b.WriteString("sex,smoker,attained_age,rate\n")
	for a := 0; a <= 100; a++ {
		r := 1.0
		switch {
		case a < 40:
			r = 0.001
		case a < 60:
			r = q[a-40]
		}
		fmt.Fprintf(&b, "M,,%d,%v\n", a, r)
	}
	tbl := filepath.Join(t.TempDir(), "rudolph.csv")
	if err := os.WriteFile(tbl, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	mp := term40(20)
	mp.Smoker = ""
	mp.IssueDate, mp.ID, mp.PolicyCount, mp.Face, mp.PremiumMode = date(t, l1Issue), "t4", 1, 1000, projection.Annual
	p := lifeBasisFile(t, projection.ProductTerm, tbl, "0.035", "crvm", "death_benefit_timing: mid_month, timing: terminal_interpolated")
	bs, err := loadUSStatBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := bs.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatal(err)
	}
	v, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.segmented() {
		t.Fatalf("segments %s", segsString(v.segs))
	}
	// The terminal reserves (the month-end at issue takes §6C's minimum).
	// Deaths at mid-month (death_benefit_timing: mid_month) stand for the
	// appendix's mid-year: 7e-4 apart at year 10 (the appendix's 1e-4 is
	// on the mid-year factor, which the engine has no timing for).
	V := v.cands[0].V
	check(t, "CRVM reserve year 10", V[10], 14.5984, 1e-3)
	published := []float64{0, 0, 2.13, 4.17, 6.11, 7.90, 9.52, 10.98, 12.30, 13.52, 14.59, 15.44, 16.01, 16.22, 15.98, 15.15, 13.65, 11.41, 8.44, 4.68, 0}
	for d, w := range published {
		check(t, fmt.Sprintf("vs published, year %d", d), V[d], w, 0.015)
	}
	me, err := usStatLife{}.monthEndValues(&mp, pb, 240, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for d := 1; d <= 20; d++ {
		check(t, fmt.Sprintf("month-end at year %d", d), me.reserve[12*d], math.Max(0, V[d]), 1e-9)
	}
}

// A post-level term record on a guaranteed ART scale of 110% of the
// valuation rate per 1,000 plus a fee of 65 (the review's T10P_F45 is on
// its own synthetic table, not in the repository, so this checks its
// properties instead): the guaranteed premium jump breaks the policy into
// a level-term segment and a post-level one (with the 1% adjustment), the
// reserve after the level term is positive (it was 0 before USL02_1:
// us_stat valued the level period only), and a record without the
// guaranteed scale is refused naming the key.
func TestUSStatPLTGuaranteedScale(t *testing.T) {
	tbl := cso17Rates(t)
	rates, current := make([]float64, 0, 60), make([]float64, 0, 60)
	for a := 55; a < 95; a++ {
		rates = append(rates, 1.1*1000*ultAt(tbl, a))
		current = append(current, 1000*ultAt(tbl, a))
	}
	yamlList := func(xs []float64) string {
		s := make([]string, len(xs))
		for i, x := range xs {
			s[i] = fmt.Sprint(x)
		}
		return "[" + strings.Join(s, ", ") + "]"
	}
	run := func(guaranteed bool) (projection.Result, error) {
		plt := "post_level_term:\n  art_premium_per_1000: {start_age: 55, rates: " + yamlList(current) + "}\n  shock_lapse_per_jump_ratio: 0.0\n  shock_lapse_max: 0.0\n  deterioration_effectiveness: 0.0\n"
		if guaranteed {
			plt += "  guaranteed_art_premium_per_1000: {start_age: 55, rates: " + yamlList(rates) + "}\n  guaranteed_art_policy_fee_annual: 65\n"
		}
		body := "format_version: 2\nbasis_name: plt\ndiscount_rate: 0.04\nmortality:\n  table: " + mustAbs(t, cso17) + "\n  scalar: 1.0\nlapse:\n  rates_by_policy_year: [0.0]\n" +
			"expenses:\n  items: []\n  premium_tax: 0\n" +
			"commissions:\n  items: []\n" + plt
		p := filepath.Join(t.TempDir(), "basis.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasis(p)
		if err != nil {
			t.Fatalf("%v\n%s", err, body)
		}
		basis := lifeBasisFile(t, projection.ProductTerm, cso17, "0.035", "crvm", "timing: terminal_interpolated, segment_mortality_adjustment: 0.01")
		rb, err := NewStatutory(basis, false)
		if err != nil {
			t.Fatal(err)
		}
		e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductTerm, HorizonMonths: 12 * 50, ValuationDate: date(t, "2021-01-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(rb.ForProduct(projection.ProductTerm).ReserveBasis)
		mp := projection.ModelPoint{ID: "t10p", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 45, IssueDate: date(t, "2021-01-01"),
			Face: 100000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 10, ModalPremium: 200}
		mp.Traditional.CoverageYears, mp.Traditional.PLTToAge = 10, 95
		return e.Project(mp)
	}
	if _, err := run(false); err == nil || !strings.Contains(err.Error(), "guaranteed_art_premium_per_1000") {
		t.Fatalf("no guaranteed scale: %v", err)
	}
	r, err := run(true)
	if err != nil {
		t.Fatal(err)
	}
	mp := r.Summary.ModelPoint
	pb := xxxBasis(t, "0.035", "", "timing: terminal_interpolated, segment_mortality_adjustment: 0.01", &mp)
	v, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if segsString(v.segs) != "(1-10),(11-50)" || !v.plt || v.belowCurrent {
		t.Errorf("segments %s, plt %v, below current %v", segsString(v.segs), v.plt, v.belowCurrent)
	}
	f := r.Flows
	positive := 0
	for m := 120; m < 12*49; m++ {
		if f.Reserves[m] < 0 {
			t.Fatalf("month %d: reserve %v", m, f.Reserves[m])
		}
		if f.Reserves[m] > 0 {
			positive++
		}
	}
	if positive < 12*30 {
		t.Errorf("only %d month-ends after the level term hold a reserve", positive)
	}
}

// segmentedTerm is a 20-year term of 1,000 at issue age x, premium mode
// mode, level gross premium 1.50 to year brk and 6.00 after: a segment
// break at brk.
func segmentedTerm(t *testing.T, x, brk int, mode projection.PremiumMode) projection.ModelPoint {
	g := make([]float64, 21)
	for y := 1; y <= 20; y++ {
		g[y] = 1.50
		if y > brk {
			g[y] = 6.00
		}
	}
	mp := xxxPoint(t, g)
	mp.IssueAge, mp.PremiumMode = x, mode
	return mp
}

// VF1d: a segmented Model 830 term policy under timing: mean with the
// deferred premium asset reports the asset of the candidate that sets the
// basic reserve at each month-end: the unpaid share of that candidate's
// net premium for the year (here quarterly, 3 of 4 installments of year 5
// unpaid at month-end 51). The reserve does not move.
func TestUSStatXXXSegmentedDeferredPremiumAsset(t *testing.T) {
	mp := segmentedTerm(t, 40, 10, projection.Quarterly)
	pb := xxxBasis(t, "0.035", "", "timing: mean, deferred_premium_asset: true", &mp)
	v, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if segsString(v.segs) != "(1-10),(11-20)" {
		t.Fatalf("segments %s", segsString(v.segs))
	}
	pb.xxx = &xxxTally{}
	last := 12 * 20
	me, err := xxxMonthEnd(&mp, pb, last, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if me.asset == nil {
		t.Fatal("no deferred premium asset on a segmented policy")
	}
	// The governing candidate of each policy year: the greatest mean
	// reserve ½ (V_{y−1} + P_y + V_y), the first on a tie.
	gov := func(y int) *lifeValues {
		var best *lifeValues
		var bestR float64
		for i, c := range v.cands {
			r := (c.V[y-1] + c.net(y) + c.V[y]) / 2
			if i == 0 || r > bestR {
				best, bestR = c, r
			}
		}
		return best
	}
	check(t, "asset, month 51", me.asset[51], 0.75*gov(5).net(5), 1e-12)
	if me.asset[51] <= 0 {
		t.Errorf("asset at month 51 is %v", me.asset[51])
	}
	for y := 1; y <= 20; y++ {
		for q := 0; q < 4; q++ {
			m := 12*(y-1) + 3*q + 1
			unpaid := float64(3-q) / 4
			check(t, fmt.Sprintf("asset, month %d", m), me.asset[m], unpaid*gov(y).net(y), 1e-12)
		}
	}
	check(t, "asset, month 0", me.asset[0], gov(1).net(1), 1e-12)
}

// xxxRun values mp on its own basis resolution under opts, counting into
// tally, and returns its valuation and month-end values.
func xxxRun(t *testing.T, mp *projection.ModelPoint, opts string, tally *xxxTally) (*xxxValues, lifeMonthEnd) {
	t.Helper()
	pb := xxxBasis(t, "0.035", "", opts, mp)
	v, err := xxxValuation(mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pb.xxx = tally
	me, err := xxxMonthEnd(mp, pb, 12*20, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return v, me
}

const vf1dMean = "timing: mean, deferred_premium_asset: true"

// VF1d: one segment stays the pre-XXX path (floorPreXXX), its reserve and
// deferred premium asset as before, and no note.
func TestUSStatXXXOneSegmentUnchanged(t *testing.T) {
	mp := segmentedTerm(t, 40, 20, projection.Quarterly)
	tally := &xxxTally{}
	v, me := xxxRun(t, &mp, vf1dMean, tally)
	if v.segmented() {
		t.Fatalf("segments %s", segsString(v.segs))
	}
	pb := xxxBasis(t, "0.035", "", vf1dMean, &mp)
	want, err := floorPreXXX(&mp, pb, 12*20, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for m := range want.reserve {
		if me.reserve[m] != want.reserve[m] || me.asset[m] != want.asset[m] {
			t.Fatalf("month %d: reserve %v asset %v, pre-XXX %v %v", m, me.reserve[m], me.asset[m], want.reserve[m], want.asset[m])
		}
	}
	if l := tally.lines(); len(l) != 0 {
		t.Errorf("notes %q", l)
	}
}

// VF1d: a juvenile issue (age 5) with a segment break at year 8 reads, for
// the attained ages 13 to 24 of its second segment, the table's first
// ultimate rate (age 25), as before; the band's notes say so once, for two
// such policies.
func TestUSStatXXXJuvenileLaterSegmentNote(t *testing.T) {
	tbl := cso17Rates(t)
	first := tbl.MinIssueAge + tbl.SelectPeriod
	if first != 25 {
		t.Fatalf("first ultimate age %d", first)
	}
	tally := &xxxTally{}
	var v *xxxValues
	for range 2 {
		mp := segmentedTerm(t, 5, 8, projection.Annual)
		// Make the intended jump clear both mortality tests. At year
		// 9 the first ultimate q (.00085) / year-8 select q (.00012)
		// is 7.0833; a $15 / $1.50 premium jump exceeds it.
		for y := 8; y < len(mp.PremiumByPolicyYear); y++ {
			mp.PremiumByPolicyYear[y] = 15
		}
		v, _ = xxxRun(t, &mp, vf1dMean, tally)
	}
	if segsString(v.segs) != "(1-8),(9-20)" {
		t.Fatalf("segments %s", segsString(v.segs))
	}
	q25 := ultAt(tbl, 25)
	for y := 9; y <= 20; y++ { // attained ages 13..24
		if got := v.st.q[12*(y-1)]; got != uddQ(q25, 0) {
			t.Errorf("year %d: monthly rate %v, want the age-25 ultimate's %v", y, got, uddQ(q25, 0))
		}
	}
	var notes []string
	for _, l := range tally.lines() {
		if strings.Contains(l, "after the first segment") {
			notes = append(notes, l)
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "band A") || !strings.Contains(notes[0], "under 25 uses the valuation table's ultimate rate at age 25") {
		t.Errorf("notes %q", tally.lines())
	}
}

// VF1d: issue age 35, segmented: no note, and the reserve is the greatest
// candidate's mean ½ (V_{y−1} + P_y + V_y), not below half the year's
// tabular cost (typed again here).
func TestUSStatXXXAdultSegmentedNoNote(t *testing.T) {
	mp := segmentedTerm(t, 35, 10, projection.Annual)
	tally := &xxxTally{}
	v, me := xxxRun(t, &mp, vf1dMean, tally)
	if segsString(v.segs) != "(1-10),(11-20)" || v.youngAge != 0 {
		t.Fatalf("segments %s, young age %d", segsString(v.segs), v.youngAge)
	}
	for _, l := range tally.lines() {
		if strings.Contains(l, "after the first segment") {
			t.Errorf("note %q", l)
		}
	}
	for y := 1; y <= 20; y++ {
		var r float64
		for i, c := range v.cands {
			if x := (c.V[y-1] + c.net(y) + c.V[y]) / 2; i == 0 || x > r {
				r = x
			}
		}
		r = math.Max(0, r) // at the anniversary there is no remaining cost-of-insurance minimum
		check(t, fmt.Sprintf("mean reserve, year %d", y), me.reserve[12*y], r, 1e-9)
	}
}
