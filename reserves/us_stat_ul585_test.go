package reserves

// USL02_1 Phase 4: the Model 585 arithmetic against Appendix A U0–U3
// (the US statutory spec's appendix_a_worked_examples.md, "### U0" to
// "### U3"; the oracle the US statutory spec's oracle appendix_a_ul.py
// prints every number). Annual; issue 45 male, face 100,000, maturity at
// 100 (55 policy years).

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// cso80Male are the 1980 CSO male ALB rates from age 45 to 99 by policy
// year (q(99) = 1), the table's own CSV.
func cso80Male(t *testing.T) ([]float64, *assumptions.SelectUltimateTable) {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := tbl.For("", assumptions.TableKey{Sex: assumptions.Male})
	if err != nil {
		t.Fatal(err)
	}
	q := make([]float64, 55)
	for y := range q {
		q[y] = blk.Qx(45, y+1)
	}
	return q, blk
}

// u1Issue is Appendix A U1's policy (guaranteed: 100% of the table, i,
// load; valuation: the table at 4%), with the life engine's allowance.
func u1Issue(t *testing.T, i, load float64) *ul585Issue {
	t.Helper()
	q, blk := cso80Male(t)
	g := &ul585Guaranteed{q: q, i: i, load: []float64{load}, f: 100000}
	cap19 := nineteenPayWL(46, blk, endOfYearStream(0.04))
	u, err := newUL585Issue(55, 100000, g.roll, q, 0.04, 0, lifeAllowance(55, 100000, q, 0.04, cap19, true, true, 1))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Appendix A U0: the research notes' toy example with their conventions
// (COI on the net amount at risk discounted a year over 1 − q v, the
// allowance the net level premium less the one-year term premium):
// Gompertz mortality, 4%, 5% load. The appendix keeps it out of the Go
// suite as it stands (a formula table, other conventions): the arithmetic
// is fed the notes' roll and allowance here.
func TestUSStatU0ToyExample(t *testing.T) {
	const x, w, face, i, load = 45, 100, 100000.0, 0.04, 0.05
	v := 1 / (1 + i)
	n := w - x
	q := make([]float64, n)
	for k := range q {
		q[k] = math.Min(1, 0.0006*math.Exp(0.085*float64(x+k-30)))
		if x+k == w-1 {
			q[k] = 1
		}
	}
	roll := func(av, prem float64, k int) float64 {
		a := av + prem*(1-load)
		if q[k] >= 1 {
			return a * (1 + i)
		}
		coi := q[k] * v * (face - a) / (1 - q[k]*v)
		return (a - coi) * (1 + i)
	}
	notes := func(pvfb0, ax, _ float64) (float64, float64) { // their allowance: NLP − one-year term
		return pvfb0/ax - face*q[0]*v, pvfb0 / ax
	}
	u, err := newUL585Issue(n, face, roll, q, i, 0, notes)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "U0 guaranteed maturity premium", u.gmp, 1412.736545, 1e-6)
	rel(t, "U0 allowance", u.ea, 1111.955350, 1e-6)
	rel(t, "U0 PVFB0", u.pvfb0, 25528.130975, 1e-6)
	rel(t, "U0 GMF5", u.gmf[5], 6231.013703, 1e-6)
	rel(t, "U0 reserve, 60%", u.reserve(5, 0.6*u.gmf[5]).reserve, 3032.631194, 1e-6)
	// The 130% case (the notes' 6,744.48) is not asserted: the notes' A
	// pays the face on death and the excess fund only at maturity, and
	// their cost of insurance turns negative once the projected fund passes
	// the face; this method's A pays max(face, fund) (U2's reading). The two
	// agree while the fund stays below the face, as at 60%.
}

// Appendix A U1: the issue-date quantities; the fund equals the
// endowment's net level reserve on the same basis (t = 10).
func TestUSStatU1IssueQuantities(t *testing.T) {
	u := u1Issue(t, 0.04, 0.05)
	rel(t, "U1 guaranteed maturity premium", u.gmp, 2142.215711, 1e-6)
	for _, c := range []struct {
		t    int
		want float64
	}{{1, 1651.319865}, {5, 8626.186708}, {10, 18083.997037}, {20, 38525.397797}, {55, 100000}} {
		rel(t, "U1 guaranteed maturity fund", u.gmf[c.t], c.want, 1e-6)
	}
	rel(t, "U1 PV of benefits at issue", u.pvfb0, 34603.220233, 1e-6)
	if math.Abs(u.ax-17.003163) > 1e-6 { // printed to 6 decimals
		t.Errorf("U1 annuity-due at 45: %.8f, want 17.003163", u.ax)
	}
	rel(t, "U1 net level premium", u.pvfb0/u.ax, 2035.104925, 1e-6)
	rel(t, "U1 expense allowance", u.ea, 1679.046290, 1e-6)
	rel(t, "U1 CRVM valuation net premium", u.vnp, 2133.853982, 1e-6)
	if u.gmp < u.vnp {
		t.Error("U1: the alternative minimum should not apply")
	}
	if r := u.reserve(10, u.gmf[10]); !math.IsNaN(r.alt) {
		t.Errorf("U1: alternative minimum %v, want none", r.alt)
	}
}

// Appendix A U2: the reserve with the funding ratio below, at and above 1
// (capped) at durations 1, 5 and 10.
func TestUSStatU2FundingRatio(t *testing.T) {
	u := u1Issue(t, 0.04, 0.05)
	if r := u.reserve(1, u.gmf[1]); math.Abs(r.reserve) > 1e-6 {
		t.Errorf("U2 t = 1, 100%%: %v, want 0", r.reserve)
	}
	for _, c := range []struct {
		t    int
		frac float64
		want float64
	}{{5, 0.6, 4255.186852}, {5, 1, 7091.978086}, {5, 1.3, 9679.834098}, {10, 0.6, 10025.153657}, {10, 1, 16708.589428}, {10, 1.3, 22133.788539}} {
		r := u.reserve(c.t, c.frac*u.gmf[c.t])
		rel(t, "U2 reserve", r.reserve, c.want, 1e-6)
		if wantR := math.Min(1, c.frac); math.Abs(r.r-wantR) > 1e-12 {
			t.Errorf("U2 t = %d, %v: r = %v, want %v", c.t, c.frac, r.r, wantR)
		}
	}
	a100, a130 := u.reserve(5, u.gmf[5]).a, u.reserve(5, 1.3*u.gmf[5]).a
	rel(t, "U2 A at t = 5, 100%", a100, 40244.468557, 1e-6)
	rel(t, "U2 A at t = 5, 130%", a130, 42832.324569, 1e-6)
	rel(t, "U2 A(130%) − A(100%) = the excess fund", a130-a100, 0.3*u.gmf[5], 1e-9)
}

// Appendix A U3: guaranteed interest 4.5% (valuation 4%), no load: the
// guaranteed maturity premium is below the valuation net premium and §5B's
// alternative minimum applies; minimum − regular = r × (vnp − gmp) × ä.
func TestUSStatU3AlternativeMinimum(t *testing.T) {
	u := u1Issue(t, 0.045, 0)
	rel(t, "U3 guaranteed maturity premium", u.gmp, 1920.477507, 1e-6)
	if !(u.gmp < u.vnp) {
		t.Fatalf("U3: gmp %v not below the valuation net premium %v", u.gmp, u.vnp)
	}
	for _, c := range []struct {
		t    int
		frac float64
		want float64
	}{{5, 1, 10407.088504}, {10, 1, 19680.563400}, {20, 1, 39723.555404}, {10, 0.6, 11808.338040}} {
		r := u.reserve(c.t, c.frac*u.gmf[c.t])
		rel(t, "U3 minimum reserve", r.reserve, c.want, 1e-6)
		rel(t, "U3 minimum − regular", r.reserve-r.regular, r.r*(u.vnp-u.gmp)*u.annuity(c.t), 1e-9)
	}
}
