package reserves

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func ulRegressionULRun(t *testing.T, b *assumptions.Basis, mp projection.ModelPoint, months int) projection.Result {
	t.Helper()
	rb, err := NewStatutory("../testdata/us_stat/fixture_basis.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductUL, HorizonMonths: months, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductUL))
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func ulRegressionBasis(t *testing.T) *assumptions.Basis {
	b, err := loadFixture(t, "../testdata/liability_assumptions_ul_guaranteed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorNone}
	b.UniversalLife.MaturityAge = assumptions.Flat(65.0)
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	return b
}
func ulRegressionPoint(t *testing.T) projection.ModelPoint {
	p := ulsgPoint(t)
	p.IssueAge = 45
	p.IssueDate = date(t, "2016-02-01")
	p.Face = 100000
	p.PolicyCount = 1
	p.PayYears = 20
	p.AccountValue.Value = 20000
	return p
}
func ulRegressionVal(t *testing.T, r projection.Result) (*ulValuation, *usStatPolicyBasis) {
	b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &r.Summary.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	v, err := newULValuation(&r.Summary, pb, 0)
	if err != nil {
		t.Fatal(err)
	}
	return v, pb
}
func TestULConstantForceAnnualization(t *testing.T) {
	b := ulRegressionBasis(t)
	var sb strings.Builder
	sb.WriteString("attained_age,rate\n")
	for a := 0; a <= 120; a++ {
		fmt.Fprintf(&sb, "%d,200\n", a)
	}
	tbl, err := assumptions.ReadCOITableCSV("constant200", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	b.UniversalLife.GuaranteedCOITable = assumptions.Flat(tbl)
	b.UniversalLife.GuaranteedCOIRateBasis = assumptions.COIAnnualConstantForce
	b.UniversalLife.COIRateBasis = assumptions.COIAnnualConstantForce
	r := ulRegressionULRun(t, b, ulRegressionPoint(t), 1)
	v, pb := ulRegressionVal(t, r)
	_, vt, vq, g, err := ulContract(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	actualQ := g.q[0]
	monthly := 1 - math.Pow(1-.2, 1.0/12)
	declaredAnnual := 1 - math.Pow(1-monthly, 12)
	for y := range g.q {
		g.q[y] = declaredAnnual
	}
	o := pb.band.life
	mp := &r.Summary.ModelPoint
	corrected, err := newUL585Issue(len(g.q), mp.Face, g.roll, vq, pb.valuationRate, 0, lifeAllowance(len(vq), mp.Face, vq, pb.valuationRate, nineteenPayWL(mp.IssueAge+1, vt, endOfYearStream(pb.valuationRate)), o.zeroNegative(mp.IssueDate), o.method == methodCRVM, 1))
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "annual q", actualQ, .2, 1e-12)
	rel(t, "GMP", v.u.gmp, 22291.269394997, 1e-10)
	rel(t, "reserve", r.Summary.OpeningReserve, 91652.085438432, 1e-10)
	got := r.Summary.OpeningReserve
	want := corrected.reserve(mp.DurationMonths/12, mp.AccountValue.Value).reserve
	t.Logf("accepted annual_constant_force rate=200/1000 projected_monthly=%.12f annual_compound=%.12f stat_annual=%.12f", monthly, declaredAnnual, actualQ)
	t.Logf("opening_reserve actual=%.9f corrected_same_annual_method=%.9f; GMP actual=%.9f corrected=%.9f", got, want, v.u.gmp, corrected.gmp)
	if math.Abs(actualQ-declaredAnnual) > 1e-12 || math.Abs(got-want) > 1e-7 {
		t.Errorf("stat guaranteed COI must annualize the contract's stated monthly convention consistently")
	}
}

func TestULCorridorValuation(t *testing.T) {
	p := ulRegressionPoint(t)
	p.AccountValue.Value = 150000
	none := ulRegressionBasis(t)
	none.UniversalLife.MaturityAge = assumptions.Flat(100.0)
	rNone := ulRegressionULRun(t, none, p, 1)
	gpt := ulRegressionBasis(t)
	gpt.UniversalLife.MaturityAge = assumptions.Flat(100.0)
	gpt.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorGPT}
	rGPT := ulRegressionULRun(t, gpt, p, 1)
	v, _ := ulRegressionVal(t, rGPT)
	rel(t, "no corridor opening reserve", rNone.Summary.OpeningReserve, 87769.386191110, 1e-12)
	rel(t, "corridor opening reserve", rGPT.Summary.OpeningReserve, 88893.892373395, 1e-12)
	t.Logf("same accepted level UL: corridor none DB=%.9f reserve=%.9f; GPT DB=%.9f reserve=%.9f; GMP=%.9f", rNone.Flows.DeathBenefit[0], rNone.Summary.OpeningReserve, rGPT.Flows.DeathBenefit[0], rGPT.Summary.OpeningReserve, v.u.gmp)
	if rGPT.Summary.OpeningReserve <= rNone.Summary.OpeningReserve {
		t.Error("accepted guaranteed corridor changes benefit but leaves Model585 valuation invariant")
	}
}

// Expected rates are calculated independently from the stated monthly convention.
func TestULAnnualCOIRateIdentity(t *testing.T) {
	for _, basis := range []assumptions.COIRateBasis{assumptions.COIRateBasis(""), assumptions.COIAnnualConstantForce, assumptions.COIMonthlyPer1000} {
		for _, rate := range []float64{1, 50, 200, 600} {
			var raw strings.Builder
			raw.WriteString("attained_age,rate\n")
			for age := 0; age <= 120; age++ {
				fmt.Fprintf(&raw, "%d,%g\n", age, rate)
			}
			table, err := assumptions.ReadCOITableCSV("identity", strings.NewReader(raw.String()))
			if err != nil {
				t.Fatal(err)
			}
			e, err := projection.NewEngine(ulRegressionBasis(t), projection.Config{Product: projection.ProductUL, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
			if err != nil {
				t.Fatal(err)
			}
			mp := ulRegressionPoint(t)
			mp.Face, mp.ModalPremium = 1e12, 0
			contract := projection.AccountValueContract{ModelPoint: mp, DBOption: projection.DBLevel, AccountValues: map[string]float64{"fixed": 1e12 - 1e6}}
			avb := projection.AccountValueBasis{Accounts: []projection.Account{{Name: "fixed", Kind: projection.FixedAccount, PremiumAllocation: 1, Crediting: projection.FixedRate{}}}, COITable: &projection.COITable{Table: table, Scalar: 1, RateBasis: basis, Rating: 1.1, FlatExtra: 2}}
			projected, err := e.ProjectAccountValue(contract, avb)
			if err != nil {
				t.Fatal(err)
			}
			sum, survival := 0.0, 1.0
			for m := 0; m < 12; m++ {
				monthly := projected.Flows.Total.COI[m] / (projected.Flows.InForce[m] * projected.Flows.NetAmountAtRisk[m])
				sum += monthly
				survival *= 1 - monthly
			}
			charged := projected.Flows.Total.COI[0] / projected.Flows.NetAmountAtRisk[0]
			r := rate*1.1 + 2
			if basis == assumptions.COIMonthlyPer1000 {
				r = rate*1.1 + 2.0/12
			}
			month := r / 1000 / 12
			if basis == assumptions.COIMonthlyPer1000 {
				month = r / 1000
			}
			if basis == assumptions.COIAnnualConstantForce {
				month = 1 - math.Pow(1-r/1000, 1.0/12)
			}
			if math.Abs(charged-month) > 1e-12 {
				t.Fatalf("projection monthly rate %g want %g", charged, month)
			}
			want := sum
			if basis == assumptions.COIAnnualConstantForce {
				month = 1 - math.Pow(1-r/1000, 1.0/12)
				want = 1 - survival
			}
			want = math.Min(want, 1)
			if got := annualCOIRate(r, basis); math.Abs(got-want) > 1e-12 {
				t.Fatalf("%s %g got %g want %g", basis, rate, got, want)
			}
		}
	}
}

func TestULCorridorToy(t *testing.T) {
	const face, interest, q = 1000.0, .04, .1
	for _, factor := range []float64{1, 1.5, 2.5} {
		g := &ul585Guaranteed{q: []float64{q, q, q}, i: interest, f: face, corridor: []float64{factor}}
		u, err := newUL585Issue(3, face, g.roll, []float64{.05, .05, .05}, .03, 0, func(p, a, d float64) (float64, float64) { return 0, p / a }, g)
		if err != nil {
			t.Fatal(err)
		}
		// Independently restated fund recurrence for the expected annual paths.
		roll := func(a, p float64) float64 {
			b := a + p
			db := math.Max(face, factor*a)
			if b*(1+interest) < db {
				b -= q * (db/(1+interest) - b) / (1 - q)
			}
			return b * (1 + interest)
		}
		// Closed-form GMP: years 1–2 are face-driven. Their ending fund is
		// A2*P+B2, where each face-driven roll is alpha*(fund+P)-beta.
		// The last year is face-driven for factors 1/1.5 and corridor-driven
		// for 2.5, giving a second affine equation for the maturity fund.
		alpha, beta := (1+interest)/(1-q), q*face/(1-q)
		a2, b2 := alpha*(alpha+1), -beta*(alpha+1)
		a3, b3 := alpha*(a2+1), alpha*b2-beta
		if factor == 2.5 {
			last := alpha - q*factor/(1-q)
			a3, b3 = last*a2+alpha, last*b2
		}
		premium := (face - b3) / a3
		rel(t, "toy GMP", u.gmp, premium, 1e-10)
		pv := func(start float64) float64 {
			a, p, d, sum := start, 1.0, 1.0, 0.0
			for k := 0; k < 3; k++ {
				end := roll(a, premium)
				db := math.Max(math.Max(face, end), factor*end)
				d /= 1.03
				sum += p * .05 * d * db
				p *= .95
				a = end
			}
			return sum + p*d*a
		}
		a := 0.0
		for k := 0; k < 3; k++ {
			a = roll(a, premium)
			rel(t, "toy fund", u.gmf[k+1], a, 1e-10)
		}
		fundedPath := u.project(800, 0, u.gmp)
		a = 800
		for k := 0; k < 3; k++ {
			a = roll(a, premium)
			rel(t, "toy funded path", fundedPath[k+1], a, 1e-10)
		}
		rel(t, "toy PV benefits", u.pvfb0, pv(0), 1e-10)
		ax := 1 + .95/1.03 + math.Pow(.95/1.03, 2)
		// Fund 800 is above face / 1.5, so the supplied corridor binds.
		want := math.Max(0, pv(800)-pv(0))
		if premium < pv(0)/ax {
			want = math.Max(want, pv(800)-premium*ax)
		}
		rel(t, "toy reserve", u.reserve(0, 800).reserve, want, 1e-10)
	}
}

func TestULCorridorSourcesAndControls(t *testing.T) {
	p := ulRegressionPoint(t)
	p.AccountValue.Value = 150000
	b := ulRegressionBasis(t)
	b.UniversalLife.MaturityAge = assumptions.Flat(100.0)
	b.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorGPT}
	gpt := ulRegressionULRun(t, b, p, 1)
	factors := projection.GPTCorridor()
	b.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorTable, StartAge: factors.StartAge, Factors: factors.Rates}
	table := ulRegressionULRun(t, b, p, 1)
	if table.Summary.OpeningReserve != gpt.Summary.OpeningReserve {
		t.Fatal("same table and GPT factors differ")
	}
	// A long-maturity policy whose early corridor cannot reach the face.
	p.AccountValue.Value = 100
	b.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorNone}
	noCorridor := ulRegressionULRun(t, b, p, 12)
	b.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorTable, StartAge: 45, Factors: []float64{2, 2, 2, 2, 2, 1}}
	neverBinds := ulRegressionULRun(t, b, p, 12)
	if noCorridor.Summary.OpeningReserve != neverBinds.Summary.OpeningReserve {
		t.Fatal("nonbinding long-maturity corridor changed opening reserve")
	}
	for m, want := range noCorridor.Flows.Reserves {
		if neverBinds.Flows.Reserves[m] != want {
			t.Fatalf("nonbinding long-maturity corridor changed month %d", m)
		}
	}
	g := &ul585Guaranteed{q: []float64{.1, .1, .1}, i: .04, f: 1000}
	plain, err := newUL585Issue(3, 1000, g.roll, []float64{.05, .05, .05}, .03, 0, func(p, a, d float64) (float64, float64) { return 0, p / a }, g)
	if err != nil {
		t.Fatal(err)
	}
	// This corridor never binds on the small guaranteed fund over three years.
	g.corridor = []float64{1.5, 1.5, 1}
	neutral, err := newUL585Issue(3, 1000, g.roll, []float64{.05, .05, .05}, .03, 0, func(p, a, d float64) (float64, float64) { return 0, p / a }, g)
	if err != nil {
		t.Fatal(err)
	}
	if plain.gmp != neutral.gmp || plain.pvfb0 != neutral.pvfb0 || plain.reserve(1, 200).reserve != neutral.reserve(1, 200).reserve {
		t.Fatal("nonbinding corridor changed valuation")
	}
}

// A corridor can bind on the solver's high trial funds while never binding
// on the resulting guaranteed fund. Those trials must not change the exact
// no-corridor GMP candidate selected by the existing numerical solve.
func TestULNonbindingCorridorPreservesGMPCandidate(t *testing.T) {
	const n = 40
	q, vq := make([]float64, n), make([]float64, n)
	for y := range n {
		q[y] = .04
		vq[y] = .02
	}
	plain := &ul585Guaranteed{q: q, i: .02, load: []float64{.1}, fee: []float64{12}, f: 1000}
	corridor := *plain
	corridor.corridor = []float64{2, 2, 2, 2, 2, 1}
	allow := func(p, a, d float64) (float64, float64) { return 0, p / a }
	before, err := newUL585Issue(n, 1000, plain.roll, vq, .03, 0, allow, plain)
	if err != nil {
		t.Fatal(err)
	}
	after, err := newUL585Issue(n, 1000, corridor.roll, vq, .03, 0, allow, &corridor)
	if err != nil {
		t.Fatal(err)
	}
	same := func(a, b []float64) bool {
		if len(a) != len(b) {
			return false
		}
		for j := range a {
			if a[j] != b[j] {
				return false
			}
		}
		return true
	}
	if same(before.project(0, 0, 1000), after.project(0, 0, 1000)) {
		t.Fatal("control must bind on high trial fund")
	}
	if !same(before.project(0, 0, before.gmp), after.project(0, 0, before.gmp)) {
		t.Fatal("control corridor binds on candidate fund")
	}
	t.Logf("nonbinding GMP old=%.17g corridor=%.17g", before.gmp, after.gmp)
	if before.gmp != after.gmp || !same(before.gmf, after.gmf) || before.pvfb0 != after.pvfb0 || before.reserve(5, 100).reserve != after.reserve(5, 100).reserve {
		t.Fatal("nonbinding corridor changed the exact GMP, fund, benefit PV or reserve")
	}
}

func TestULNeutralCorridorKeepsOriginalRisk(t *testing.T) {
	// The fund still covers the face after the fee. A factor of one is
	// not a corridor enhancement and must not create an insurance charge.
	g := &ul585Guaranteed{q: []float64{.1}, fee: []float64{500}, f: 1000}
	if got := g.roll(2000, 0, 0); got != 1500 {
		t.Fatalf("original fund %g, want 2000-500", got)
	}
	g.corridor = []float64{1}
	if got := g.roll(2000, 0, 0); got != 1500 {
		t.Fatalf("neutral corridor fund %g, want 2000-500", got)
	}
	// The enhancement still charges on the same annual risk convention.
	g.corridor = []float64{1.001}
	check(t, "corridor just above one", g.roll(2000, 0, 0), 1444.2222222222222, 1e-9)
}

// With 650 paid at issue, a charge of 50 leaves 600. COI of 100
// leaves 500, using the 1,000 face on the zero opening fund even though
// the corridor applied to 600 would raise the insured amount to 1,500.
// The death benefit is 2.5 × 500 = 1,250. In year 2 the fee is 100,
// COI is (1,500 - 400) / 4 = 275, and the end fund is 125. The death
// benefit is the 1,000 face, while survivors receive the 125 fund.
func TestULSinglePremiumCorridorTiming(t *testing.T) {
	g := &ul585Guaranteed{
		q: []float64{0.2, 0.2}, fee: []float64{50, 100},
		f: 1000, corridor: []float64{2.5, 3},
	}
	u := &ul585Issue{
		n: 2, f: 1000, claims: 1, vq: []float64{0.2, 0.5},
		roll: g.roll, deathBenefit: g.benefit, premiums: []float64{650},
	}
	fund := u.project(0, 0, 650)
	check(t, "first year fund", fund[1], 500, 1e-9)
	check(t, "second year fund", fund[2], 125, 1e-9)
	// 250 first-year claims, 400 second-year claims and 50 at maturity.
	check(t, "PV of claims and maturity", u.benefits(0, 0), 700, 1e-9)
}
