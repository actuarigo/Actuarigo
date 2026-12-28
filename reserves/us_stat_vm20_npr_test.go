package reserves

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// VM-20 3.C.2: the weighting factor W of 3.C.2.a.iii (0.50, 0.45, 0.35 by
// guarantee duration) is the life formula's, so 3.C.2.a is
// LifeValuationRate; 3.C.2.b is a + 1.5% capped at 125% of a, nearest
// 0.25% with ties up, typed here a second time.
func TestVM20NPRRate(t *testing.T) {
	if lifeWeight != [3]int64{500, 450, 350} {
		t.Fatalf("life weights %v: VM-20 3.C.2.a.iii's are 0.50, 0.45, 0.35", lifeWeight)
	}
	// 3.C.2.a.i on R = 6%: 3% + W (6% − 3%), and R = 10%: W/2 above 9%.
	for i, w := range []float64{0.50, 0.45, 0.35} {
		for _, r := range []BP{600, 1000} {
			rf := float64(r) / 10000
			want := 0.03 + w*(math.Min(rf, 0.09)-0.03) + w/2*(math.Max(rf, 0.09)-0.09)
			if got := float64(LifeValuationRaw(r, r, DurationBand(i))) / 1e8; math.Abs(got-want) > 1e-12 {
				t.Errorf("3.C.2.a band %d R %v: %v, want %v", i, r, got, want)
			}
		}
	}
	for _, c := range []struct{ a, want BP }{
		{350, 450},   // 125% of 3.50% = 4.375%, a tie: up to 4.50%
		{325, 400},   // 4.0625% to 4.00%
		{375, 475},   // 4.6875% to 4.75%
		{400, 500},   // 125% = 5.00% < 5.50%
		{600, 750},   // both 7.50%
		{800, 950},   // 9.50% < 10.00%
		{450, 575},   // 5.625%, a tie: up to 5.75%
		{250, 325},   // 3.125%, a tie: up to 3.25%
		{1000, 1150}, // 11.50% < 12.50%
	} {
		if got := VM20NPRRate(c.a); got != c.want {
			t.Errorf("3.C.2.b on %v: %v, want %v", c.a, got, c.want)
		}
		hand := math.Min(float64(c.a)+150, 1.25*float64(c.a)) / 25 // in quarters of a percent
		want := BP(25 * math.Floor(hand+0.5))
		if want != c.want {
			t.Errorf("3.C.2.b on %v: the hand rule gives %v, the table %v", c.a, want, c.want)
		}
	}
}

// vm20Point is a term policy of face at issue age x (male nonsmoker) with
// the gross premiums g (index y, 1..n) over n years of cover, paid annually.
func vm20Point(t *testing.T, x int, face float64, g []float64) projection.ModelPoint {
	n := len(g) - 1
	mp := projection.ModelPoint{ID: "vm20", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: x, IssueDate: date(t, "2021-01-01"),
		Face: face, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: n, ModalPremium: g[1], PremiumByPolicyYear: append([]float64(nil), g[1:]...)}
	mp.Traditional.CoverageYears = n
	return mp
}

// vm20Basis resolves mp on a one-band vm20_npr term basis at rate.
func vm20Basis(t *testing.T, rate, opts string, mp *projection.ModelPoint) *usStatPolicyBasis {
	t.Helper()
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, rate, methodVM20NPR, opts))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductTerm, mp)
	if err != nil {
		t.Fatal(err)
	}
	return pb
}

// handNPR is VM-20 3.B.4 typed a second time, annually: q by policy year
// (the table's select and ultimate rates), the lapse rates given, deaths
// paid at the end of the year × i/δ (3.C.4 on UDD), the adjusted gross
// premiums of 3.B.4.b, the uniform percentage with $2.50 per $1,000, and
// the 135% limit after the shock year s (0: none).
type handNPR struct {
	agp, net, V []float64
	formula     []float64 // V before the floor at 0
	k, ratio    float64
	limited     bool
}

func handTermNPR(t *testing.T, x int, face, i float64, g, lapse []float64, s int) handNPR {
	t.Helper()
	tbl := cso17Rates(t)
	n := len(g) - 1
	v := 1 / (1 + i)
	f := i / math.Log(1+i)
	p := make([]float64, n+1)    // survival and persistency through year y
	cost := make([]float64, n+1) // the year's deaths at its start
	for y := 1; y <= n; y++ {
		q := tbl.Qx(x, y)
		p[y] = (1 - q) * (1 - lapse[y])
		cost[y] = q * face * v * f
	}
	h := handNPR{agp: make([]float64, n+1), net: make([]float64, n+1), V: make([]float64, n+1), formula: make([]float64, n+1)}
	for y := 2; y <= n; y++ {
		h.agp[y] = g[y]
		if y <= 5 {
			h.agp[y] = 0.9 * g[y]
		}
	}
	pv := func(x []float64, from int) float64 { // PV at the end of year `from` of x_y paid at the start of years after it
		total, disc := 0.0, 1.0
		for y := from + 1; y <= n; y++ {
			total += disc * x[y]
			disc *= p[y] * v
		}
		return total
	}
	upTo := func(s int) float64 {
		d := 1.0
		for y := 1; y <= s; y++ {
			d *= p[y] * v
		}
		return d
	}
	z1 := 2.5 * face / 1000
	h.k = (pv(cost, 0) + z1) / pv(h.agp, 0)
	for y := range h.net {
		h.net[y] = h.k * h.agp[y]
	}
	if s > 0 {
		bi := upTo(s) * pv(cost, s)
		wi := upTo(s) * pv(h.agp, s)
		h.ratio = h.k * wi / bi
		if h.ratio > 1.35 {
			h.limited = true
			post := 1.35 * bi / wi
			pre := (pv(cost, 0) + z1 - 1.35*bi) / (pv(h.agp, 0) - wi)
			for y := 1; y <= n; y++ {
				if y <= s {
					h.net[y] = pre * h.agp[y]
				} else {
					h.net[y] = post * h.agp[y]
				}
			}
		}
	}
	for t := 0; t < n; t++ {
		h.formula[t] = pv(cost, t) - pv(h.net, t)
		h.V[t] = math.Max(0, h.formula[t])
	}
	return h
}

// checkHand compares a policy's valuation with the hand-built values: the
// lapse rates, the adjusted gross premiums, the net premiums and the
// terminal reserves by year, and the reported reserve at each anniversary
// after issue (terminal_interpolated).
func checkHand(t *testing.T, name string, mp projection.ModelPoint, pb *usStatPolicyBasis, lapse []float64, h handNPR) *vm20Term {
	t.Helper()
	v, err := vm20TermValuation(&mp, pb, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := v.lv.n
	if n != len(h.V)-1 {
		t.Fatalf("%s: %d years valued, want %d", name, n, len(h.V)-1)
	}
	for y := 1; y <= n; y++ {
		check(t, fmt.Sprintf("%s lapse year %d", name, y), v.lapse[y], lapse[y], 1e-15)
		check(t, fmt.Sprintf("%s adjusted gross premium year %d", name, y), v.lv.w[y], h.agp[y], 1e-9)
		check(t, fmt.Sprintf("%s net premium year %d", name, y), v.lv.netYear[y], h.net[y], 1e-9*math.Max(1, h.net[y]))
	}
	me, err := usStatVM20NPR{}.monthEndValues(&mp, pb, 12*n, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < n; y++ {
		check(t, fmt.Sprintf("%s V(%d) before the floor at 0", name, y), v.lv.formulaV[y], h.formula[y], 1e-7)
		check(t, fmt.Sprintf("%s V(%d)", name, y), v.lv.V[y], h.V[y], 1e-7)
		if y > 0 { // at issue the cost of insurance to the first anniversary binds (3.D.1.a; TestVM20NPRFloors)
			check(t, fmt.Sprintf("%s reported V(%d)", name, y), me.reserve[12*y], h.V[y], 1e-7)
		}
	}
	return v
}

// 4.1: a 10-year level term with a shock lapse, a 20-year level term and a
// term rider (yearly renewable for 5 years), against 3.B.4 typed a second
// time.
func TestVM20NPRTermHandBuilt(t *testing.T) {
	const i = 0.045
	tbl := cso17Rates(t)
	opts := "timing: terminal_interpolated, deferred_premium_asset: false"

	// A 10-year level term at 4.00 per 1,000 (issue age 55), then yearly increasing
	// premiums (2 × the table's rate) to the end of year 20: the shock
	// lapse at the end of year 10 (3.C.3.b.vi: 5 < PP ≤ 10 before, 1
	// after), 6% before (ii), 10% after (iv does not apply: i, one-year
	// periods), 0% in year 20 (v).
	face := 1_000_000.0
	g := make([]float64, 21)
	for y := 1; y <= 20; y++ {
		g[y] = 4.00 * face / 1000
		if y > 10 {
			g[y] = 2 * tbl.Qx(55, y) * face
		}
	}
	inc := g[11]/g[10] - 1
	shock := 0.70
	if inc >= 4 {
		shock = 0.80
	}
	lapse := make([]float64, 21)
	for y := 1; y <= 19; y++ {
		switch {
		case y < 10:
			lapse[y] = 0.06
		case y == 10:
			lapse[y] = shock
		default:
			lapse[y] = 0.10
		}
	}
	mp := vm20Point(t, 55, face, g)
	pb := vm20Basis(t, fmt.Sprint(i), opts, &mp)
	h := handTermNPR(t, 55, face, i, g, lapse, 10)
	v := checkHand(t, "T10 shock", mp, pb, lapse, h)
	if !h.limited || v.limited != 10 {
		t.Errorf("T10 shock: ratio ii/i %v (hand %v), limited at year %d: the test should exercise the 135%% limit", v.ratio, h.ratio, v.limited)
	}
	check(t, "T10 shock ratio ii/i", v.ratio, h.ratio, 1e-9)
	if len(v.shocks) != 1 || v.shocks[0] != 10 {
		t.Errorf("T10 shock: shock years %v, want [10]", v.shocks)
	}

	// A 20-year level term: 6% to year 19, 0% in year 20; one percentage.
	g20 := make([]float64, 21)
	for y := 1; y <= 20; y++ {
		g20[y] = 1.40 * 500
	}
	l20 := make([]float64, 21)
	for y := 1; y <= 19; y++ {
		l20[y] = 0.06
	}
	mp20 := vm20Point(t, 35, 500_000, g20)
	v20 := checkHand(t, "T20", mp20, vm20Basis(t, fmt.Sprint(i), opts, &mp20), l20, handTermNPR(t, 35, 500_000, i, g20, l20, 0))
	if len(v20.shocks) != 0 {
		t.Errorf("T20: shock years %v, want none", v20.shocks)
	}

	// A term rider (3.A.2: valued as term): yearly renewable for 5 years,
	// premiums 1.5 × the table's rate; every level period is one year, the
	// initial one under five years: 10% (i, iv), 0% in year 5 (v); no shock
	// (the table has no row for a one-year period before an increase).
	gr := make([]float64, 6)
	for y := 1; y <= 5; y++ {
		gr[y] = 1.5 * tbl.Qx(30, y) * 100_000
	}
	lr := []float64{0, 0.10, 0.10, 0.10, 0.10, 0}
	mpr := vm20Point(t, 30, 100_000, gr)
	vr := checkHand(t, "rider", mpr, vm20Basis(t, fmt.Sprint(i), opts, &mpr), lr, handTermNPR(t, 30, 100_000, i, gr, lr, 0))
	if len(vr.shocks) != 0 {
		t.Errorf("rider: shock years %v, want none", vr.shocks)
	}
}

// 4.2: the floors bind. At issue and in policy year 1 of a 20-year level
// term (whose net premium in year 1 is 0 and whose terminal reserves at 0
// and 1 are 0) the cost of insurance to the next paid-to date binds
// (3.D.1.a: the whole year's at issue, then monthly runoff to the
// annual paid-to date, or just to the next installment for a quarterly
// payer); a cash value above the NPR binds (3.D.1.b).
func TestVM20NPRFloors(t *testing.T) {
	const i = 0.045
	tbl := cso17Rates(t)
	g := make([]float64, 21)
	for y := 1; y <= 20; y++ {
		g[y] = 700
	}
	mp := vm20Point(t, 35, 500_000, g)
	pb := vm20Basis(t, fmt.Sprint(i), "", &mp) // timing: mean (the vm20_npr default)
	cost1 := tbl.Qx(35, 1) * 500_000 / (1 + i) * i / math.Log(1+i)
	me, err := usStatVM20NPR{}.monthEndValues(&mp, pb, 240, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m <= 12; m++ {
		check(t, fmt.Sprintf("mean, month %d: remaining cost of insurance", m), me.reserve[m], cost1*float64(12-m)/12, 1e-9)
	}
	if me.asset == nil || me.asset[6] != 0 {
		t.Errorf("deferred premium asset in year 1: %v, want 0", me.asset)
	}
	pbT := vm20Basis(t, fmt.Sprint(i), "timing: terminal_interpolated_plus_unearned", &mp)
	meT, err := usStatVM20NPR{}.monthEndValues(&mp, pbT, 240, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "at issue: the year's cost of insurance", meT.reserve[0], cost1, 1e-9)
	check(t, "annual payer, month 3: 9/12 of it", meT.reserve[3], cost1*9/12, 1e-9)
	quarterly := mp
	quarterly.PremiumMode, quarterly.ModalPremium, quarterly.PremiumByPolicyYear = projection.Quarterly, 180, nil
	pbQ := vm20Basis(t, fmt.Sprint(i), "timing: terminal_interpolated_plus_unearned", &quarterly)
	meQ, err := usStatVM20NPR{}.monthEndValues(&quarterly, pbQ, 240, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "quarterly payer, month 1: two months of it", meQ.reserve[1], cost1*2/12, 1e-9)

	// The cash value floor, through the method: a cash value of 900 per
	// policy at every month-end binds where the NPR is below it.
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, fmt.Sprint(i), methodVM20NPR, ""))
	if err != nil {
		t.Fatal(err)
	}
	u := &USStat{basis: b, product: projection.ProductTerm}
	n := 120
	ones := func(k int) []float64 {
		x := make([]float64, k)
		for j := range x {
			x[j] = 1
		}
		return x
	}
	cv := make([]float64, n)
	for j := range cv {
		cv[j] = 900
	}
	cf := &projection.CashFlows{Reserves: make([]float64, n), InForce: ones(n), Deaths: make([]float64, n), Lapses: make([]float64, n),
		Expiries: make([]float64, n), MaturityCount: make([]float64, n), CIClaimants: make([]float64, n), CashValueEOM: cv,
		DeficiencyReserves: make([]float64, n), CashValueFloorExcess: make([]float64, n)}
	s := &projection.Summary{ModelPoint: mp}
	if _, err := u.PolicyReservesWith(s, cf, projection.IssueCashValues{}); err != nil {
		t.Fatal(err)
	}
	binds, free := 0, 0
	for j := range n {
		npr := me.reserve[j+1]
		check(t, fmt.Sprintf("month %d: reserve", j), cf.Reserves[j], math.Max(npr, 900), 1e-9)
		check(t, fmt.Sprintf("month %d: the floor's excess", j), cf.CashValueFloorExcess[j], math.Max(0, 900-npr), 1e-9)
		if npr < 900 {
			binds++
		} else {
			free++
		}
	}
	if binds == 0 || free == 0 {
		t.Errorf("the cash value floor binds in %d months and not in %d: the test should see both", binds, free)
	}
}

// vm20Engine projects mp on a term line valued on a vm20_npr band at
// rate, with the treaties in treaty (YAML; "" none), and returns the
// result and the policy's resolved basis.
func vm20Engine(t *testing.T, rate, treaty string, mp projection.ModelPoint) projection.Result {
	t.Helper()
	return statEngine(t, projection.ProductTerm, rate, methodVM20NPR, "", treaty, mp)
}

// statEngine projects mp on a line of product valued on a one-band us_stat
// basis (lifeBasisFile: the loaded 2017 CSO at rate, the band's method and
// further options opts), with the treaties in treaty (YAML; "" none).
func statEngine(t *testing.T, product, rate, method, opts, treaty string, mp projection.ModelPoint) projection.Result {
	t.Helper()
	return statEngineHorizon(t, product, rate, method, opts, treaty, 25, mp)
}

// statEngineHorizon is statEngine over a projection of years years.
func statEngineHorizon(t *testing.T, product, rate, method, opts, treaty string, years int, mp projection.ModelPoint) projection.Result {
	t.Helper()
	return statEngineHorizonAt(t, product, rate, method, opts, treaty, years, date(t, "2021-01-31"), mp)
}

func statEngineHorizonAt(t *testing.T, product, rate, method, opts, treaty string, years int, close time.Time, mp projection.ModelPoint) projection.Result {
	t.Helper()
	var ts *reinsurance.Treaties
	if treaty != "" {
		tp := filepath.Join(t.TempDir(), "treaties.yaml")
		if err := os.WriteFile(tp, []byte(treaty), 0o644); err != nil {
			t.Fatal(err)
		}
		var err error
		if ts, err = reinsurance.Load(tp); err != nil {
			t.Fatal(err)
		}
	}
	return statEngineTreaties(t, product, rate, method, opts, ts, years, close, mp)
}

// statEngineTreaties is statEngineHorizonAt with the treaties loaded (nil: none).
func statEngineTreaties(t *testing.T, product, rate, method, opts string, ts *reinsurance.Treaties, years int, close time.Time, mp projection.ModelPoint) projection.Result {
	t.Helper()
	body := "format_version: 2\nbasis_name: vm20\ndiscount_rate: 0.04\nmortality:\n  table: " + mustAbs(t, cso17) + "\n  scalar: 0.8\nlapse:\n  rates_by_policy_year: [0.05]\n" +
		"expenses:\n  items: []\n  premium_tax: 0\n" +
		"commissions:\n  items: []\n"
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ab, err := loadFixture(t, p)
	if err != nil {
		t.Fatal(err)
	}
	cfg := lifeBasisFile(t, product, cso17, rate, method, opts)
	rb, err := NewStatutory(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(ab, projection.Config{Product: product, HorizonMonths: 12 * years, ValuationDate: close})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(product)) // the runner's: the *Basis, which forwards ReserveCredit
	if ts != nil {
		if err := e.SetTreaties(ts); err != nil {
			t.Fatal(err)
		}
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// 4.3: a YRT-ceded term policy's minimum NPR is its NPR less the credit,
// computed by hand: under the mean reserve, half the year's cost of
// insurance at the NPR's basis on the ceded net amount at risk per policy
// (VM-20 8.B's guidance; 3.B.8's measure), for the policies in force at
// each month-end. A coinsured policy's credit is its ceded share of the
// NPR; a policy with no treaty has a credit of 0.
func TestVM20NPRReinsuranceCredit(t *testing.T) {
	const i = 0.045
	tbl := cso17Rates(t)
	mp := projection.ModelPoint{ID: "yrt", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 35, IssueDate: date(t, "2021-01-01"),
		Face: 500_000, PolicyCount: 10, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 700}
	mp.Traditional.CoverageYears = 20
	yrt := "format_version: 2\ntreaties:\n  - name: yrt\n    form: yrt\n    excess_of_retention: 200000\n    nar_basis: death_benefit\n    rates: {table: " + mustAbs(t, "../testdata/yrt_rates_made_up.csv") + ", scalar: 1.0}\n"
	r := vm20Engine(t, fmt.Sprint(i), yrt, mp)
	cf := &r.Flows
	if cf.NPR == nil {
		t.Fatal("no NPR credit columns")
	}
	f := i / math.Log(1+i) / (1 + i)
	start := r.Summary.ModelPoint.DurationMonths
	positive := 0
	for m := 0; m < 12*20-start; m++ {
		y := (start+m)/12 + 1 // the policy year whose mean month-end m is
		nar := cf.Ceded[0].NAR[m] / cf.InForce[m]
		want := inForceAtEnd(cf, m) * nar * 0.5 * tbl.Qx(35, y) * f
		check(t, fmt.Sprintf("month %d: credit", m), cf.NPR.ReinsuranceCredit[m], want, 1e-9*math.Max(1, want))
		check(t, fmt.Sprintf("month %d: minimum NPR", m), cf.NPR.MinimumNPR[m], cf.Reserves[m]-cf.NPR.ReinsuranceCredit[m], 1e-9)
		if want > 0 {
			positive++
		}
	}
	if positive == 0 || math.Abs(cf.Ceded[0].NAR[0]/cf.InForce[0]-300_000) > 1e-6 {
		t.Errorf("ceded NAR %v per policy, %d months with a credit: the test should cede 300,000", cf.Ceded[0].NAR[0]/cf.InForce[0], positive)
	}

	coins := "format_version: 2\ntreaties:\n  - name: coins\n    form: coinsurance\n    quota_share: 0.40\n    allowance_pct_of_premium_by_policy_year: [0.10]\n"
	rc := vm20Engine(t, fmt.Sprint(i), coins, mp)
	for m := range rc.Flows.Reserves {
		check(t, fmt.Sprintf("coinsurance month %d: credit", m), rc.Flows.NPR.ReinsuranceCredit[m], 0.40*rc.Flows.Reserves[m], 1e-9)
	}
	rn := vm20Engine(t, fmt.Sprint(i), "", mp)
	for m := range rn.Flows.Reserves {
		if rn.Flows.NPR.ReinsuranceCredit[m] != 0 || rn.Flows.NPR.MinimumNPR[m] != rn.Flows.Reserves[m] {
			t.Fatalf("no treaty, month %d: credit %v, minimum %v, reserve %v", m, rn.Flows.NPR.ReinsuranceCredit[m], rn.Flows.NPR.MinimumNPR[m], rn.Flows.Reserves[m])
		}
	}
}

// 4.4: the due and deferred premium asset (2.A.1.c) of a monthly payer is
// 0 in policy year 1 (its net premium is 0) and, in year 3, the year's
// valuation net premium × the installments not yet due / 12, the net
// premium hand-built (3.B.4).
func TestVM20NPRDeferredPremiumAsset(t *testing.T) {
	const i = 0.045
	mp := projection.ModelPoint{ID: "dpa", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 35, IssueDate: date(t, "2021-01-01"),
		Face: 500_000, PolicyCount: 10, PremiumMode: projection.Monthly, PayYears: 10, ModalPremium: 60}
	mp.Traditional.CoverageYears = 10
	r := vm20Engine(t, fmt.Sprint(i), "", mp)
	cf := &r.Flows
	if cf.DeferredPremium == nil {
		t.Fatal("no deferred premium asset")
	}
	g := make([]float64, 11)
	lapse := make([]float64, 11)
	for y := 1; y <= 10; y++ {
		g[y] = 12 * 60
		if y < 10 {
			lapse[y] = 0.06
		}
	}
	h := handTermNPR(t, 35, 500_000, i, g, lapse, 0)
	start := r.Summary.ModelPoint.DurationMonths
	for m := 0; start+m+1 < 12; m++ {
		if a := cf.DeferredPremium.Asset[m]; a != 0 {
			t.Errorf("year 1, month-end %d: asset %v, want 0", start+m+1, a)
		}
	}
	checked := 0
	for m := range cf.DeferredPremium.Asset {
		pm := start + m + 1 // the policy month-end
		if pm <= 24 || pm >= 36 {
			continue
		}
		want := inForceAtEnd(cf, m) * float64(36-pm) / 12 * h.net[3]
		check(t, fmt.Sprintf("year 3, month-end %d: asset", pm), cf.DeferredPremium.Asset[m], want, 1e-9*math.Max(1, want))
		checked++
	}
	if checked != 11 || h.net[3] <= 0 {
		t.Errorf("checked %d month-ends of year 3 (net premium %v)", checked, h.net[3])
	}
}

// US4: the values at the valuation date the VM-20 chapter reads (3.E, 2.A's
// B): a YRT treaty's credit is half the year's cost of insurance on the
// ceded amount at risk at the start (the month-end values' rule at the
// policy month the projection starts), a coinsurance treaty's its ceded
// share of the opening NPR, no treaty none; the deferred premium asset of a
// monthly payer the policy year's valuation net premium × the installments
// not yet due / 12, each hand-built.
func TestVM20NPROpeningValues(t *testing.T) {
	const i = 0.045
	tbl := cso17Rates(t)
	mp := projection.ModelPoint{ID: "yrt", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 35, IssueDate: date(t, "2018-06-01"),
		Face: 500_000, PolicyCount: 10, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 700}
	mp.Traditional.CoverageYears = 20
	yrt := "format_version: 2\ntreaties:\n  - name: yrt\n    form: yrt\n    excess_of_retention: 200000\n    nar_basis: death_benefit\n    rates: {table: " + mustAbs(t, "../testdata/yrt_rates_made_up.csv") + ", scalar: 1.0}\n"
	r := vm20Engine(t, fmt.Sprint(i), yrt, mp)
	start := r.Summary.ModelPoint.DurationMonths
	if start <= 12 || start%12 == 0 {
		t.Fatalf("the test wants a valuation date inside a policy year after the first: start %d", start)
	}
	f := i / math.Log(1+i) / (1 + i)
	y := (start-1)/12 + 1
	want := 10 * 300_000 * 0.5 * tbl.Qx(35, y) * f
	check(t, "YRT opening credit", r.Flows.NPR.OpeningCredit, want, 1e-9*want)

	coins := "format_version: 2\ntreaties:\n  - name: coins\n    form: coinsurance\n    quota_share: 0.40\n    allowance_pct_of_premium_by_policy_year: [0.10]\n"
	rc := vm20Engine(t, fmt.Sprint(i), coins, mp)
	check(t, "coinsurance opening credit", rc.Flows.NPR.OpeningCredit, 0.40*rc.Summary.OpeningReserve, 1e-9*rc.Summary.OpeningReserve)
	if rn := vm20Engine(t, fmt.Sprint(i), "", mp); rn.Flows.NPR.OpeningCredit != 0 {
		t.Errorf("no treaty: opening credit %v", rn.Flows.NPR.OpeningCredit)
	}

	m := mp
	m.ID, m.PremiumMode, m.PayYears, m.ModalPremium = "dpa", projection.Monthly, 10, 60
	m.Traditional.CoverageYears = 10
	rd := vm20Engine(t, fmt.Sprint(i), "", m)
	g := make([]float64, 11)
	lapse := make([]float64, 11)
	for y := 1; y <= 10; y++ {
		g[y] = 12 * 60
		if y < 10 {
			lapse[y] = 0.06
		}
	}
	h := handTermNPR(t, 35, 500_000, i, g, lapse, 0)
	dpa := rd.Flows.InForce[0] * float64(12*y-start) / 12 * h.net[y]
	check(t, "opening deferred premium asset", rd.Flows.DeferredPremium.Opening, dpa, 1e-9*dpa)
}

// The shock lapse table in Go is the shipped one
// (tables/USA_Lapse/vm20_npr_shock_lapse.csv), and the lookup reads it as
// VM-20 3.C.3.b.vi's ranges say.
func TestVM20ShockLapseTableShipped(t *testing.T) {
	f, err := os.Open("../tables/USA_Lapse/vm20_npr_shock_lapse.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := yamlx.NewCSVReader(f)
	r.Comment = '#'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(vm20ShockLapse3C3bvi)+1 {
		t.Fatalf("%d rows in the shipped table, %d in Go", len(rows)-1, len(vm20ShockLapse3C3bvi))
	}
	num := func(s string) float64 {
		if s == "" {
			return 0
		}
		x, err := yamlx.ParseFinite(s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for k, row := range rows[1:] {
		got := vm20ShockLapse3C3bvi[k]
		want := shockLapseRow{int(num(row[0])), int(num(row[1])), int(num(row[2])), int(num(row[3])), num(row[4]), num(row[5]), num(row[6])}
		if got != want {
			t.Errorf("row %d: Go %+v, shipped %+v", k+1, got, want)
		}
	}
	for _, c := range []struct {
		before, after int
		inc, want     float64
		ok            bool
	}{
		{5, 1, 1, 0.50, true}, {3, 2, 1, 0.25, true}, {10, 1, 3.99, 0.70, true}, {10, 1, 4.00, 0.80, true},
		{6, 5, 1, 0.50, true}, {10, 6, 1, 0.25, true}, {20, 1, 2, 0.70, true}, {11, 1, 5, 0.80, true},
		{15, 5, 1, 0.70, true}, {20, 10, 1, 0.50, true}, {1, 1, 9, 0, false},
	} {
		got, ok := vm20ShockLapse(c.before, c.after, c.inc)
		if got != c.want || ok != c.ok {
			t.Errorf("before %d, after %d, increase %v: %v %v, want %v %v", c.before, c.after, c.inc, got, ok, c.want, c.ok)
		}
	}
}

// A vm20_npr band refuses the keys VM-20 prescribes and other products;
// its blanks are the prescribed values (timing mean, the deferred premium
// asset, immediate claims i/δ, the cash value floor) and its run-log note
// says it is unvetted.
func TestVM20NPRBandOptions(t *testing.T) {
	for _, opt := range []string{"immediate_claims: none", "cash_value_floor: false", "deficiency: svl", "model_830: true", "death_benefit_timing: mid_month"} {
		_, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", methodVM20NPR, opt))
		if err == nil || !strings.Contains(err.Error(), "VM-20 prescribes it") {
			t.Errorf("%s: %v", opt, err)
		}
	}
	if _, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductPreneed, cso17, "0.045", methodVM20NPR, "")); err == nil || !strings.Contains(err.Error(), "universal life (3.B.5) bands; product preneed") {
		t.Errorf("preneed: %v", err) // whole life, endowment and ul take it since US1c
	}
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", methodVM20NPR, ""))
	if err != nil {
		t.Fatal(err)
	}
	o := b.products[projection.ProductTerm][0].life
	if o.tm.convention != timingMean || !o.tm.deferredAsset || o.tm.claims != claimsIOverDelta || !o.adjust.floor || o.xxx.on {
		t.Errorf("blanks: %+v", o)
	}
	notes := strings.Join(b.Notes(projection.ProductTerm), "\n")
	if !strings.Contains(notes, yamlx.UnvettedNote) {
		t.Errorf("notes: %s", notes)
	}
	if l := (usStatVM20NPR{}).label(&usStatPolicyBasis{band: &b.products[projection.ProductTerm][0]}); !strings.Contains(l, "unvetted") {
		t.Errorf("label %q", l)
	}
}

// The vm20_npr valuation rate formula: 3.C.2.b on the life_svl series, its
// guarantee duration (3.C.2.a.iii's weight) to the end of a guaranteed
// post-level term; a tie key is refused.
func TestVM20NPRRateFormula(t *testing.T) {
	body := func(rate string) string {
		p := lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", methodVM20NPR, "")
		s := strings.Replace(mustRead(t, p), "valuation_rate: {fixed: 0.045}", "valuation_rate: "+rate, 1)
		s = strings.Replace(s, "products:", "rate_tables:\n  moodys: "+mustAbs(t, "../testdata/us_stat/moodys_june30.csv")+"\nproducts:", 1)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	seed := "seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}"
	b, err := loadUSStatBasis(body("{formula: vm20_npr, series: moodys, " + seed + "}"))
	if err != nil {
		t.Fatal(err)
	}
	svl, err := loadUSStatBasis(body("{formula: life_svl, series: moodys, " + seed + "}"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		years, plt int
		issue      string
	}{{10, 0, "2023-06-01"}, {20, 0, "2024-02-01"}, {10, 95, "2025-03-01"}} {
		mp := projection.ModelPoint{ID: "r", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 40, IssueDate: date(t, c.issue), Face: 1000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: c.years, ModalPremium: 1}
		mp.Traditional.CoverageYears, mp.Traditional.PLTToAge = c.years, c.plt
		pb, err := b.resolve(projection.ProductTerm, &mp)
		if err != nil {
			t.Fatal(err)
		}
		ps, err := svl.resolve(projection.ProductTerm, &mp)
		if err != nil {
			t.Fatal(err)
		}
		wantYears := c.years
		if c.plt > 0 {
			wantYears = c.plt - 40
		}
		if pb.guaranteeYears != wantYears {
			t.Errorf("%+v: guarantee %d years, want %d", c, pb.guaranteeYears, wantYears)
		}
		a, err := decimalBP(ps.valuationRate)
		if err != nil {
			t.Fatal(err)
		}
		if c.plt == 0 {
			if got := pb.valuationRate; math.Abs(got-bpRate(VM20NPRRate(a))) > 1e-15 {
				t.Errorf("%+v: rate %v, want 3.C.2.b on %v", c, got, a)
			}
		}
	}
	if _, err := loadUSStatBasis(body("{formula: vm20_npr, series: moodys, tie: half_up, " + seed + "}")); err == nil || !strings.Contains(err.Error(), "prescribed") {
		t.Errorf("tie: %v", err)
	}
}

// A vm20_npr band with no nonforfeiture rate loads and runs (the NPR reads
// none; spec §3's declared blank); a crvm term band without one is still
// refused; a valuation formula given as the nonforfeiture rate is named.
func TestVM20NPRNoNonforfeitureRate(t *testing.T) {
	strip := func(p string) string {
		s := strings.Replace(mustRead(t, p), ", nonforfeiture_rate: {fixed: 0.045}", "", 1)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := strip(lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", methodVM20NPR, ""))
	if strings.Contains(mustRead(t, p), "nonforfeiture_rate") {
		t.Fatal("the basis still gives a nonforfeiture rate")
	}
	b, err := loadUSStatBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	mp := projection.ModelPoint{ID: "nonf", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 35, IssueDate: date(t, "2021-01-01"),
		Face: 500_000, PolicyCount: 10, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 700}
	mp.Traditional.CoverageYears = 20
	pb, err := b.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatal(err)
	}
	if pb.hasNonforfeiture {
		t.Error("a nonforfeiture rate resolved from a band that gives none")
	}
	cfg := p
	rb, err := NewStatutory(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	cf := &projection.CashFlows{Reserves: make([]float64, 24), InForce: make([]float64, 24), Deaths: make([]float64, 24), Lapses: make([]float64, 24),
		Expiries: make([]float64, 24), MaturityCount: make([]float64, 24), CIClaimants: make([]float64, 24), CashValueEOM: make([]float64, 24),
		DeficiencyReserves: make([]float64, 24), CashValueFloorExcess: make([]float64, 24)}
	for i := range cf.InForce {
		cf.InForce[i] = 10
	}
	u := rb.ForProduct(projection.ProductTerm).ReserveBasis.(*USStat)
	if _, err := u.PolicyReservesWith(&projection.Summary{ModelPoint: mp}, cf, projection.IssueCashValues{}); err != nil {
		t.Fatal(err)
	}
	if cf.Reserves[12] <= 0 {
		t.Errorf("reserve at month 12: %v", cf.Reserves[12])
	}
	if _, err := loadUSStatBasis(strip(lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", "crvm", ""))); err == nil || !strings.Contains(err.Error(), "nonforfeiture_rate") {
		t.Errorf("crvm without a nonforfeiture rate: %v", err)
	}
	q := lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", methodVM20NPR, "")
	s := strings.Replace(mustRead(t, q), "nonforfeiture_rate: {fixed: 0.045}", "nonforfeiture_rate: {formula: vm20_npr, series: "+mustAbs(t, "../testdata/us_stat/moodys_june30.csv")+", seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}", 1)
	if err := os.WriteFile(q, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadUSStatBasis(q); err == nil || !strings.Contains(err.Error(), "vm20_npr is a valuation rate formula") {
		t.Errorf("vm20_npr as the nonforfeiture rate: %v", err)
	}
}

// VM-20 6.B.2.a: the deterministic exclusion test sums the valuation net
// premiums and the guaranteed gross premiums of all future years, not only
// of the years the projection covers. A whole life policy issued at age 20
// with premiums to age 100 (80 premium years), projected 50 years: every
// premium year still to start at the valuation date is in the sums, the
// 29 past the projection in its last month. Typed a
// second time: the gross premium is the contract's 1,200 a year; the CRVM
// net premium is level from the second year to the last premium year
// (VM-20 6.B.5.a), so the net sum is the first future year's net plus
// that level premium for each later premium year; nothing after age 100.
func TestVM20DETPremiumsAllFutureYears(t *testing.T) {
	const pay, horizon, premium = 80, 50, 1200.0
	mp := projection.ModelPoint{ID: "wl20", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 20, IssueDate: date(t, "2021-01-01"),
		Face: 100000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: pay, ModalPremium: premium}
	r := statEngineHorizon(t, projection.ProductWholeLife, "0.04", methodVM20NPR, "", "", horizon, mp)
	f := r.Flows.NPR
	if f == nil || len(f.DETNetPremiums) != 12*horizon {
		t.Fatal("no DET columns over the projection")
	}
	count := r.Flows.InForce[0]
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso17, "0.04", methodVM20NPR, ""))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductWholeLife, &r.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	net, _, err := usStatVM20Other{}.detPremiums(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	for y := 3; y <= pay; y++ {
		if math.Abs(net[y]-net[2]) > 1e-9 {
			t.Fatalf("year %d: net premium %v, not the level %v", y, net[y], net[2])
		}
	}
	// The future years: those starting at or after the valuation date.
	first := r.ModelPoint.DurationMonths/12 + 1
	if r.ModelPoint.DurationMonths%12 != 0 {
		first++
	}
	years := pay - first + 1
	wantNet, wantGross := count*(net[first]+float64(years-1)*net[2]), count*float64(years)*premium
	gotNet, gotGross := 0.0, 0.0
	for m := range f.DETNetPremiums {
		gotNet += f.DETNetPremiums[m]
		gotGross += f.DETGrossPremiums[m]
	}
	if years <= horizon {
		t.Fatalf("%d future premium years: the case needs more than the projection's %d", years, horizon)
	}
	if math.Abs(gotNet-wantNet) > 1e-6*wantNet || math.Abs(gotGross-wantGross) > 1e-6*wantGross {
		t.Errorf("DET sums net %.4f gross %.4f, want all %d future years' %.4f %.4f", gotNet, gotGross, years, wantNet, wantGross)
	}
}

// A whole life policy whose premiums end inside the projection (20-pay,
// projected 50 years): the DET columns are as before, each future premium
// year's premiums in the month the year starts and nothing in any other
// month, the last month included.
func TestVM20DETPremiumsInsideProjection(t *testing.T) {
	const pay, horizon, premium = 20, 50, 2500.0
	mp := projection.ModelPoint{ID: "wl20pay", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 40, IssueDate: date(t, "2021-01-01"),
		Face: 100000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: pay, ModalPremium: premium}
	r := statEngineHorizon(t, projection.ProductWholeLife, "0.04", methodVM20NPR, "", "", horizon, mp)
	f := r.Flows.NPR
	if f == nil || len(f.DETNetPremiums) != 12*horizon {
		t.Fatal("no DET columns over the projection")
	}
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductWholeLife, cso17, "0.04", methodVM20NPR, ""))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductWholeLife, &r.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	net, _, err := usStatVM20Other{}.detPremiums(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	count, start := r.Flows.InForce[0], r.ModelPoint.DurationMonths
	years := 0
	for m := range f.DETNetPremiums {
		wantNet, wantGross := 0.0, 0.0
		if k := start + m; k%12 == 0 && k/12+1 <= pay {
			wantNet, wantGross = count*net[k/12+1], count*premium
			years++
		}
		if f.DETNetPremiums[m] != wantNet || f.DETGrossPremiums[m] != wantGross {
			t.Errorf("month %d: DET premiums net %v gross %v, want %v %v", m, f.DETNetPremiums[m], f.DETGrossPremiums[m], wantNet, wantGross)
		}
	}
	if years != pay-1 {
		t.Errorf("%d future premium years, want %d", years, pay-1)
	}
}
