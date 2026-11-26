package reserves

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// With no loads and identical guaranteed and valuation bases, the option B
// retrospective fund and prospective net level reserve are equal. End-year
// option B insurance costs q × face, so the fund is an accumulated annuity
// with a constant deposit after interest and mortality.
func TestUL585IncreasingClosedForm(t *testing.T) {
	const n, face, q, i = 8, 100000.0, 0.045, 0.03
	g := &ul585Guaranteed{q: make([]float64, n), i: i, f: face, increasing: true}
	for y := range g.q {
		g.q[y] = q
	}
	u, err := newUL585Issue(n, face, g.roll, g.q, i, 0, lifeAllowance(n, face, g.q, i, 0, false, false, 1), g)
	if err != nil {
		t.Fatal(err)
	}
	accum := func(y int) float64 { return (math.Pow(1+i, float64(y)) - 1) / i }
	wantGMP := (face/accum(n) + q*face) / (1 + i)
	if math.Abs(u.gmp-wantGMP) > 1e-8 {
		t.Fatalf("guaranteed maturity premium %.12f, closed form %.12f", u.gmp, wantGMP)
	}
	for y := range n {
		want := face * accum(y) / accum(n)
		v := u.reserve(y, want)
		if math.Abs(u.gmf[y]-want) > 1e-7 || math.Abs(v.regular-want) > 1e-7 {
			t.Errorf("year %d: guaranteed fund %.12f, net level reserve %.12f, closed form %.12f", y, u.gmf[y], v.regular, want)
		}
	}
	t.Logf("guaranteed maturity premium %.9f, year 4 net level reserve and fund %.9f", wantGMP, face*accum(4)/accum(n))
}

// Recompute the two net level prospective reserves by annual cash flow
// recursion on a distinct valuation basis. The final two policy years also
// run with a binding corridor at the guaranteed start and end funds.
func TestUL585LevelAndIncreasingReserves(t *testing.T) {
	const n, face, i, vi = 6, 100000.0, .03, .04
	q, vq := []float64{.01, .02, .025, .03, .04, .05}, []float64{.012, .018, .03, .034, .047, .065}
	for _, tc := range []struct {
		name       string
		increasing bool
		corridor   []float64
	}{
		{"level", false, nil},
		{"increasing", true, nil},
		{"increasing with late corridor", true, []float64{1, 1, 1, 1, 3.2, 3.2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &ul585Guaranteed{q: q, i: i, f: face, increasing: tc.increasing, corridor: tc.corridor}
			u, err := newUL585Issue(n, face, g.roll, vq, vi, 0, lifeAllowance(n, face, vq, vi, 0, false, false, 1), g)
			if err != nil {
				t.Fatal(err)
			}
			factor := func(y int) float64 {
				if tc.corridor == nil {
					return 1
				}
				return tc.corridor[y]
			}
			death := func(fund float64, y int) float64 {
				base := face
				if tc.increasing {
					base += math.Max(0, fund)
				}
				return math.Max(base, factor(y)*fund)
			}
			roll := func(av, premium float64, y int) float64 {
				grown := (av + premium) * (1 + i)
				// Rearranging the year-end account balance on the
				// corridor/level branch gives (grown - q*DB)/(1-q).
				minimum := face
				if tc.increasing {
					minimum = 0
				}
				if factor(y) > 1 {
					minimum = math.Max(minimum, factor(y)*av)
				}
				level := grown
				if minimum > grown {
					level = (grown - q[y]*minimum) / (1 - q[y])
				}
				if tc.increasing {
					return math.Min(level, grown-q[y]*face)
				}
				return level
			}
			path := func(start int, av, premium float64) []float64 {
				amounts := []float64{av}
				for y := start; y < n; y++ {
					av = roll(av, premium, y)
					amounts = append(amounts, av)
				}
				return amounts
			}
			lo, hi := 0., float64(face)
			for range 100 {
				test := (lo + hi) / 2
				if path(0, 0, test)[n] < face {
					lo = test
				} else {
					hi = test
				}
			}
			gmp := (lo + hi) / 2
			funds := path(0, 0, gmp)
			pv := func(y int, starting float64) (float64, float64) {
				p := path(y, starting, gmp)
				a, b := 0., p[n-y]
				for k := n - 1; k >= y; k-- {
					a = 1 + (1-vq[k])*a/(1+vi)
					b = (vq[k]*death(p[k-y+1], k) + (1-vq[k])*b) / (1 + vi)
				}
				return b, a
			}
			issueBenefits, issueAnnuity := pv(0, 0)
			const year = 4
			benefits, annuity := pv(year, funds[year])
			want := benefits - (issueBenefits/issueAnnuity)*annuity
			if math.Abs(u.gmp-gmp) > 1e-8 || math.Abs(u.reserve(year, funds[year]).regular-want) > 1e-7 {
				t.Fatalf("GMP %.12f vs %.12f, year %d net level reserve %.12f vs %.12f", u.gmp, gmp, year, u.reserve(year, funds[year]).regular, want)
			}
			if tc.corridor != nil {
				end := (funds[year]+gmp)*(1+i) - q[year]*face
				if !(factor(year)*funds[year] > face+end && factor(year)*funds[year+1] > face+funds[year+1] && funds[year+1] < end) {
					t.Fatalf("late corridor failed to bind: end fund %.9f, without %.9f", funds[year+1], end)
				}
			}
			t.Logf("GMP %.9f, year %d reserve %.9f, next death benefit %.9f", gmp, year, want, death(funds[year+1], year))
		})
	}
}

func TestUL585GuaranteedFundAtCappedCOI(t *testing.T) {
	g := &ul585Guaranteed{f: 100000}
	const available, rate = 20000, 0.04
	for _, corridor := range []float64{0, 160000} {
		if got, want := g.increasingChargeBenefit(available, corridor, 1, rate), available*(1+rate); got != want {
			t.Errorf("corridor %g: fund %g at capped COI, want %g", corridor, got, want)
		}
	}
}

func TestUL585IncreasingLegacyGuaranteeRefusal(t *testing.T) {
	const assumptionsPath = "../testdata/us_stat/fixture_ulsg.yaml"
	exp, err := assumptions.LoadBasis(assumptionsPath)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := Load("../testdata/us_stat/fixture_reserves.yaml")
	if err != nil {
		t.Fatal(err)
	}
	basis := rb.ForProduct(projection.ProductUL)
	for _, tc := range []struct {
		issue, step string
	}{
		{"2015-06-01", "AG 38 Step 2"},
		{"2021-06-01", "Model 830 §7"},
	} {
		mp := ulsgPoint(t)
		mp.IssueDate = date(t, tc.issue)
		mp.UniversalLife.DBOption = projection.DBIncreasing
		mp.AccountValue.Value = 12000
		terms, err := exp.For(mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		refusal := basis.RecordRefusal(&mp, func() (*assumptions.PolicyBasis, bool) { return &terms, true })
		if refusal == nil || refusal.Method != tc.step {
			t.Fatalf("issue %s: refusal %v, want %s", tc.issue, refusal, tc.step)
		}
		if _, err := ulRun(t, assumptionsPath, mp, 12); err == nil || !strings.Contains(err.Error(), refusal.Error()) {
			t.Errorf("issue %s: projection refusal %v, preflight %v", tc.issue, err, refusal)
		}
		nosg, err := ulRun(t, "../testdata/liability_assumptions_ul_guaranteed.yaml", mp, 12)
		if err != nil || nosg.Summary.OpeningReserve <= 0 {
			t.Errorf("issue %s: Model 585 opening reserve %.8f, error %v", tc.issue, nosg.Summary.OpeningReserve, err)
		}
		t.Logf("issue %s: %s left out, Model 585 standalone opening reserve %.8f", tc.issue, tc.step, nosg.Summary.OpeningReserve)
	}
}
