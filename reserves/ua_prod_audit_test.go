//go:build audit

package reserves

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditAF4CorridorBracket(t *testing.T) {
	g := &ul585Guaranteed{f: 1000, q: []float64{.60, .70, .05}, fee: []float64{200, 300, 300}, corridor: []float64{4, 3.5, 4}}
	u := &ul585Issue{n: 3, f: 1000, roll: g.roll}
	p := 895.1612903225806
	// Each year's implied end fund: charges on max(face, corridor × opening fund) less end fund.
	funds := []float64{0, 237.9032258064516, 443.5483870967742, 1000}
	for y := 0; y < 3; y++ {
		db := math.Max(1000, g.corridor[y]*funds[y])
		rel(t, "independent fund balance", funds[y]+p-g.fee[y]-g.q[y]*(db-funds[y+1]), funds[y+1], 1e-11)
	}
	rel(t, "engine terminal fund at known root", u.project(0, 0, p)[3], 1000, 1e-11)
	got, err := u.solveGMP()
	if err != nil {
		t.Fatalf("valid level premium %.10f matures the policy, but solve says: %v", p, err)
	}
	rel(t, "lowest valid maturity premium", got, p, 1e-10)
}

func TestAuditUF8NegativeOptionBFund(t *testing.T) {
	g := &ul585Guaranteed{f: 100000, q: []float64{.1}, increasing: true}
	// Death benefit is face when the fund is negative. Account 1000 = E + .1(100000-E).
	want := (1000 - .1*100000) / (1 - .1)
	rel(t, "negative year-end fund", g.roll(0, 1000, 0), want, 1e-12)
}

func TestAuditUF2UnseededUtilization(t *testing.T) {
	base := 200000.0
	g, q := richRider(), glwbQ(50, .005, 1.09)
	value := func(util float64) float64 {
		p := glwbPolicy(t, g, projection.GLWBTerms{BenefitBase: &base, Utilized: util}, 55, 120, 100000, 20, q)
		p.mp.PolicyCount = 10
		return glwbValue(t, p, 120, 100000).reserve * 10
	}
	rel(t, "prior utilization without a seed must not change current pool", value(.3), value(0), 1e-12)
}

func TestAuditUF10PriorCreditedRollup(t *testing.T) {
	ru := assumptions.GLWBRollUp{Type: assumptions.RollUpCreditedInterest, Multiplier: 1, Years: 1, From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}
	g := glwbRider([]assumptions.Step{{At: 0, Value: .15}}, ru, 0)
	p := glwbPolicy(t, g, projection.GLWBTerms{}, 60, 6, 100000, 20, glwbQ(50, .005, 1.09))
	p.floor = .05
	s := p.streamsHook().(*glwbStreams)
	s.init(p)
	s.guaranteedRate = .05
	rel(t, "annual roll-up under level 5% guaranteed credit", s.rollUpCredit(p, 6, 12, 100000), .05, 1e-12)
}

func TestAuditUF11MonthEndYRT(t *testing.T) {
	cf := &projection.CashFlows{InForce: []float64{1, 1}}
	c := &projection.CededFlows{NAR: []float64{100000, 40000}}
	y := yrtCredit{mp: &projection.ModelPoint{}, cf: cf, unit: []float64{.012 / 1.04, .012 / 1.04, .012 / 1.04}}
	monthly := make([]float64, 1)
	opening, ok, err := y.treaty(c, monthly)
	if err != nil || !ok {
		t.Fatalf("opening credit unavailable: %v", err)
	}
	rel(t, "opening half of pair uses opening exposure", opening, 100000*.012/1.04, 1e-12)
	rel(t, "month-end credit uses same-date exposure", monthly[0], 40000*.012/1.04, 1e-12)
}

// On a reversionary bonus line the attached bonus paid on death is graded
// as the face is (projection/dividends.go); scale paid-up additions are not.
// Which a record's paid-up face is comes from the line's participating
// basis.
func TestAuditAF1AttachedBonusGrade(t *testing.T) {
	rb := parStat(t, projection.ProductWholeLife, methodCRVM, "timing: terminal_interpolated")
	mp := parRecord(t)
	mp.Participating.DividendOption = ""
	mp.Participating.PUAFace = 10000
	pb, err := rb.basis.resolve(rb.product, &mp)
	if err != nil {
		t.Fatal(err)
	}
	bonus := &assumptions.Basis{Dividends: &assumptions.Dividends{Method: assumptions.DividendMethodBonus, Bonus: &assumptions.Bonus{}}}
	scale := &assumptions.Basis{Dividends: &assumptions.Dividends{Method: assumptions.DividendMethodScale}}
	nsp := func(pricing *assumptions.Basis, graded bool) []float64 {
		t.Helper()
		p := mp
		if graded {
			p.Traditional.Graded = true
			p.Traditional.GradedPcts = []float64{.25, .25}
		}
		pb.pricing = pricing
		v, err := parNetSinglePremium(&p, pb, 36, nil)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	full := nsp(bonus, false)
	raw, err := pb.band.table.For(pb.band.tableKey, mp.TableKey())
	if err != nil {
		t.Fatal(err)
	}
	// At the end of year one, death in year two gets 25% of the attached bonus.
	const dur = 12
	q := raw.Qx(mp.IssueAge, 2)
	want := 10000 * (full[dur] - .75*q/(1+pb.valuationRate))
	graded := nsp(bonus, true)
	rel(t, "graded attached bonus liability", 10000*graded[dur], want, 1e-12)
	// Grading ends with the second policy year: from then the whole bonus.
	rel(t, "attached bonus liability after grading", graded[24], full[24], 1e-12)
	// Scale paid-up additions pay their whole face in a graded year.
	rel(t, "scale paid-up additions in a graded year", nsp(scale, true)[dur], nsp(scale, false)[dur], 1e-12)
}

func TestAuditAF5StrategyImmediateElections(t *testing.T) {
	_, _, _, p := immediateAnnuitizationPolicy(t, "0.10")
	a, b := fixedStrategy(0), fixedStrategy(.10)
	a.FIAStrategy.Name, b.FIAStrategy.Name = "LOW", "HIGH"
	strats := []*assumptions.PolicyFIAStrategy{a, b}
	sum, cf := strategiesContract(strats, []float64{50000, 50000})
	pricing := &ag35Pricing{}
	f := newStrategiesFund(strats, sum, cf, pricing)
	if f.exact {
		t.Fatal("fixture must use each-strategy fallback")
	}
	want := 0.0
	for _, s := range strats {
		v, err := p.indexedValue(0, 50000, 0, 50000, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		want += v.reserve
	}
	result, err := f.value(p, 0, 100000, 0, 100000)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.valuationAnnuitization(0, 100000, result)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "strategy sum after each independent immediate choice", got.reserve, want, 1e-12)
}

func TestAuditUF3DepositYearLifetimeTail(t *testing.T) {
	m12 := map[int]BP{2015: 600, 2020: 450}
	amount := 5000.0
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue}, 0)
	q := glwbQ(35, .005, 1.12)
	value := func(h int, shares []projection.DepositShare) float64 {
		p := cifPolicy(t, shares, m12)
		p.band.horizonYears = h
		p.mp.IssueAge = 60
		p.mp.AccountValue.GLWB = projection.GLWBTerms{WithdrawalsStarted: true, GuaranteedAmount: &amount}
		p.q = q
		pg, err := g.For(p.mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		p.streams, err = newCARVMStreams(&assumptions.PolicyAccountValue{AccountValue: &assumptions.AccountValue{}, GLWB: pg}, nil)
		if err != nil {
			t.Fatal(err)
		}
		v, err := p.value(0, 0, 0, .05)
		if err != nil {
			t.Fatal(err)
		}
		if v.binding != projection.CARVMIncome {
			t.Fatalf("income must bind, %v", v.binding)
		}
		return v.reserve
	}
	for _, h := range []int{1, 3} {
		want := (value(h, []projection.DepositShare{{Year: 2015, Share: 1}}) + value(h, []projection.DepositShare{{Year: 2020, Share: 1}})) / 2
		got := value(h, []projection.DepositShare{{Year: 2015, Share: .5}, {Year: 2020, Share: .5}})
		rel(t, "identical elected lifetime stream weighted by deposit year", got, want, 1e-12)
	}
}

func TestAuditUF5MixedFiledGuarantees(t *testing.T) {
	shadow := readText(t, "../testdata/us_stat/ag38_shadow.yaml")
	shadow = shadow[strings.Index(shadow, "    - name: shadow"):]
	shadow = strings.Replace(shadow, "../ulsg_coi.csv", mustAbs(t, "../testdata/ulsg_coi.csv"), 1)
	premium := "    - {name: premium, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n"
	run := func(legs, method string) (projection.Result, error) {
		path := filepath.Join(t.TempDir(), "mixed.yaml")
		raw := "format_version: 2\nextends: " + mustAbs(t, "../testdata/us_stat/fixture_ulsg.yaml") + "\nuniversal_life:\n  secondary_guarantees:\n" + legs
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		exp, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		b.products[projection.ProductUL][0].life.ag38.method = method
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductUL, HorizonMonths: 24, ValuationDate: date(t, "2026-01-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(&USStat{basis: b, product: projection.ProductUL})
		return e.Project(ulsgPoint(t))
	}
	a, err := run(shadow, "method_i_design_1")
	if err != nil {
		t.Fatalf("supported shadow only: %v", err)
	}
	b, err := run(premium, "method_i_design_2")
	if err != nil {
		t.Fatalf("supported premium only: %v", err)
	}
	for _, method := range []string{"method_i_design_1", "method_i_design_2"} {
		both, err := run(shadow+premium, method)
		if err != nil {
			t.Errorf("%s: cannot reach opening max of %.8f and %.8f: %v", method, a.Summary.OpeningReserve, b.Summary.OpeningReserve, err)
			continue
		}
		rel(t, "maximum of independently supported guarantee legs", both.Summary.OpeningReserve, math.Max(a.Summary.OpeningReserve, b.Summary.OpeningReserve), 1e-12)
	}
}

func TestAuditUF7LaterVM20IndexState(t *testing.T) {
	a, b := iulFiles(t, iulStrategiesBlock("0.10", "0.6", "0.6"), iulPricing("0.18"))
	mp := iulPoint(t, "2016-02-01", []string{"PAR2Y"}, []float64{200000})
	r, pb, _ := iulRun(t, a, b, mp)
	i := .04
	claims := usStatTiming{claims: claimsIOverDelta}.claimsFactor(i)
	v, err := newIULValuation(&r.Summary, pb, i, claims, true)
	if err != nil {
		t.Fatal(err)
	}
	fixed, err := (usStatIUL{}).vm20Fund(&r.Summary, pb, i, claims)
	if err != nil {
		t.Fatal(err)
	}
	st := iulState{s: &r.Summary, cf: &r.Flows, v: v}
	// At a later exact anniversary isolate conditional term state from AV and claims.
	later := r.Summary.ModelPoint.DurationMonths + 12
	state, err := st.terms(12)
	if err != nil {
		t.Fatal(err)
	}
	if state(0) == nil {
		t.Fatal("later term state unavailable")
	}
	got := fixed.reserve(later/12, 200000)
	want := v.anniversary(later/12, 200000, st.allocation(12), state)
	rel(t, "projected month-end NPR before cash and mortality floor", got, want, 1e-12)
}

func TestAuditUF12HeldMVAFundedPool(t *testing.T) {
	basis := fiaStatBasis(t, "risk_free: 0.04, volatility: 0.20, grid_points: 64, integration_points: 32")
	raw := strings.Replace(readText(t, basis), "options: {", "options: {market_value_adjustment_in_streams: held, ", 1)
	if !strings.Contains(raw, "market_value_adjustment_in_streams: held") {
		t.Fatal("fixture basis has no options")
	}
	if err := os.WriteFile(basis, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fia.yaml")
	extra := "    market_value_adjustment: {period_months: 24, reference_rate: 0.09, market_rate: {rate: 0.035}, cap: 0.05}\n    glwb: {ratchet: none, withdrawal_pct_by_age: [{age: 0, value: 0.04}], utilization_by_age: [{age: 0, value: 0.3}]}\n"
	if err := os.WriteFile(path, []byte(ag35ProjectionContract(t)+extra), 0600); err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := NewStatutory(basis, false)
	if err != nil {
		t.Fatal(err)
	}
	run := func(mixed bool) projection.Result {
		mp := d1MP()
		base, amount := 100000.0, 4000.0
		mp.FIA = projection.FIATerms{Strategies: []string{"CAP"}, Values: []float64{100000}}
		mp.PolicyCount = 3
		if mixed {
			mp.PolicyCount = 7
			mp.FIA.Values = []float64{0}
			mp.AccountValue.Value = 0
			mp.AccountValue.GLWB = projection.GLWBTerms{Utilized: .3, Withdrawing: &projection.GLWBPoolTerms{Policies: 3, Values: []float64{100000}, Base: base, Amount: amount}}
		} else {
			mp.AccountValue.GLWB = projection.GLWBTerms{WithdrawalsStarted: true, BenefitBase: &base, GuaranteedAmount: &amount}
		}
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductFIA, HorizonMonths: 25, ValuationDate: mp.IssueDate})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(rb.ForProduct(projection.ProductFIA))
		out, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	solo, both := run(false), run(true)
	rel(t, "opening surrender value control", both.Summary.OpeningCashValue, solo.Summary.OpeningCashValue, 1e-12)
	// Positive capped adjustment 5%, surrender charge 9%, all value with the funded pool.
	rel(t, "opening held-MVA surrender payable", both.Summary.OpeningCashValue, 3*100000*(1+.05-.09), 1e-12)
	t.Logf("mixed opening reserve %f; funded-only %f; payable %f", both.Summary.OpeningReserve, solo.Summary.OpeningReserve, both.Summary.OpeningCashValue)
	if both.Summary.OpeningReserve < both.Summary.OpeningCashValue-1e-8 {
		t.Errorf("combined reserve %.8f below payable cash %.8f", both.Summary.OpeningReserve, both.Summary.OpeningCashValue)
	}
	if both.Summary.OpeningReserve < solo.Summary.OpeningReserve-1e-8 {
		t.Errorf("mixed reserve %.8f lost funded-only reserve %.8f", both.Summary.OpeningReserve, solo.Summary.OpeningReserve)
	}
}
