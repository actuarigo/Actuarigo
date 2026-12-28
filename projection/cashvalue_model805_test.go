package projection

import (
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Appendix A D8 (the US statutory spec's appendix_a_worked_examples.md,
// "### D8 "): Model 805 inputs through the existing GuaranteedMinimum, run
// through ProjectCashValue. These pin today's monthly arithmetic: the
// annual fee taken as AnnualFee / 12 each month at τ, the minimum grown
// monthly at (1 + rate)^(1/12).

// d8Contract is a new contract issued at the valuation date: one policy,
// a single premium of premium (mode single) or modal premiums of premium
// a year for payYears (mode annual).
func d8Contract(premium float64, mode PremiumMode, payYears int) CashValueContract {
	return CashValueContract{
		AccountValueContract: AccountValueContract{
			ModelPoint:    ModelPoint{ID: "d8", IssueAge: 62, PolicyCount: 1, PremiumMode: mode, PayYears: payYears, ModalPremium: premium},
			AccountValues: map[string]float64{"fixed": 0},
			DBOption:      DBLevel,
		},
		RebuildFromPremiums: mode != Single,
	}
}

func d8Project(t *testing.T, c CashValueContract, tau float64, g GuaranteedMinimum) CashValueResult {
	t.Helper()
	avb := fixedOnly(0.03)
	avb.Timing = tau
	return projectCV(t, c, avb, g)
}

func TestUSStatD8RepoMinimumCashValue(t *testing.T) {
	// Case A: the repo's documented check values (87.5% at 1%, no fee, τ 0.5), at τ.
	r := d8Project(t, d8Contract(100000, Single, 1), 0.5, GuaranteedMinimum{PremiumPct: 0.875, Rate: 0.01})
	for _, tc := range []struct {
		month int
		want  float64
	}{{1, 87500.00}, {2, 87572.58}, {13, 88375.00}} {
		if got := r.Paid[tc.month-1]; math.Abs(got-tc.want) > 0.005 {
			t.Errorf("case A month %d at τ: %.6f, want %.2f (±0.005)", tc.month, got, tc.want)
		}
	}

	b1 := GuaranteedMinimum{PremiumPct: 0.875, Rate: 0.0275, AnnualFee: 50}
	for _, tc := range []struct {
		name  string
		tau   float64
		c     CashValueContract
		month int
		want  float64
	}{
		{"B1", 0, d8Contract(100000, Single, 1), 12, 89855.508295},
		{"B1", 0, d8Contract(100000, Single, 1), 120, 114194.421544},
		{"B2", 0.5, d8Contract(100000, Single, 1), 12, 89753.996504},
		{"B2", 0.5, d8Contract(100000, Single, 1), 120, 114065.413534},
		{"B3", 0, d8Contract(5000, Annual, 10), 120, 50369.275554},
	} {
		r := d8Project(t, tc.c, tc.tau, b1)
		if got := r.PaidEnd[tc.month-1]; !rel805(got, tc.want, 1e-9) {
			t.Errorf("case %s month-end %d: %.6f, want %.6f (1e-9 relative)", tc.name, tc.month, got, tc.want)
		}
	}

	// The gap to the statutory annual reading (D7, the fee at the start of
	// the year) at month-end 12: 89,855.508295 − 89,854.875.
	r = d8Project(t, d8Contract(100000, Single, 1), 0, b1)
	if gap := r.PaidEnd[11] - 89854.875; math.Abs(gap-0.633295) > 1e-6 {
		t.Errorf("gap to the annual reading at month 12: %.6f, want 0.633295 (±1e-6)", gap)
	}
}

// rel805 reports whether got is within tol of want, relative.
func rel805(got, want, tol float64) bool { return math.Abs(got-want) <= tol*math.Abs(want) }

// d7Values runs g alone over 120 months for one policy issued 2026-03-01
// at the valuation date, τ = 0, with premiums and withdrawals per policy by
// projection month (0 = the issue month): its month-end values.
func d7Values(t *testing.T, g GuaranteedMinimum, premiums, withdrawals map[int]float64) []float64 {
	t.Helper()
	const n = 120
	f := &AccountValueFlows{InForce: make([]float64, n)}
	f.Total.Premiums, f.Total.PartialWithdrawals, f.Total.AVAtTiming = make([]float64, n), make([]float64, n), make([]float64, n)
	for m := range n {
		f.InForce[m] = 1
		f.Total.Premiums[m], f.Total.PartialWithdrawals[m] = premiums[m], withdrawals[m]
		f.Total.AVAtTiming[m] = 1e6
	}
	ctx := &CashValueContext{
		Contract:     CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: ModelPoint{ID: "d7", IssueAge: 62, PolicyCount: 1, IssueDate: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}}},
		PolicyMonths: make([]float64, n), PolicyYear: make([]int, n), Face: make([]float64, n),
		Flows: f, Timing: 0, MonthEnd: true,
	}
	v, err := g.Values(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// model805 is a resolved Model 805 rate: fixed at issue, and redetermined
// every 5 years to the rates by CMT year red (nil: none).
func model805(t *testing.T, issueRate float64, red map[int]float64) *assumptions.Model805Rate {
	t.Helper()
	cmt := 0.0
	m := &assumptions.Model805Rate{CMT: &cmt}
	m.SetIssueRates(issueRate, nil)
	if red != nil {
		m.Redetermination = &assumptions.Model805Redetermination{EveryYears: assumptions.Flat(5.0)}
		m.Redetermination.SetRates(red)
	}
	return m
}

// Appendix A D7 ("### D7 "): the Model 805 minimum nonforfeiture amount
// with the fee once a year, the CMT rate (resolved: reserves'
// TestUSStatD7Model805Rates checks the rates), redetermination, premium tax
// and a withdrawal. Month-end 12t is duration t.
func TestUSStatD7Model805Minimum(t *testing.T) {
	single := map[int]float64{0: 100000}
	flex := map[int]float64{}
	for y := range 10 {
		flex[12*y] = 5000
	}
	g := func(rate float64, timing assumptions.MinimumFeeTiming, tax float64, red map[int]float64) GuaranteedMinimum {
		return GuaranteedMinimum{PremiumPct: 0.875, AnnualFee: 50, FeeTiming: timing, PremiumTaxPct: tax, Model805: model805(t, rate, red), RedeterminedEvery: 5}
	}
	for _, tc := range []struct {
		name     string
		g        GuaranteedMinimum
		prem, wd map[int]float64
		months   []int
		want     []float64
	}{
		{"start of year", g(0.0275, assumptions.FeeStartOfYear, 0, nil), single, nil, []int{12, 120}, []float64{89854.875000, 114187.244559}},
		{"end of year", g(0.0275, assumptions.FeeEndOfYear, 0, nil), single, nil, []int{12, 120}, []float64{89856.250000, 114202.827110}},
		{"indexed (rate 1.75%)", g(0.0175, assumptions.FeeStartOfYear, 0, nil), single, nil, []int{120}, []float64{103525.650713}},
		{"floor 0.15%", g(0.0015, assumptions.FeeStartOfYear, 0, nil), single, nil, []int{120}, []float64{88317.251287}},
		{"floor 1%", g(0.01, assumptions.FeeStartOfYear, 0, nil), single, nil, []int{120}, []float64{96126.094240}},
		// Issued 2026-03-01 (CMT lag 0): redetermined 2031-03-01, CMT year 2031 → 0.75%.
		{"redetermined at 5", g(0.0275, assumptions.FeeStartOfYear, 0, map[int]float64{2031: 0.0075}), single, nil, []int{60, 120}, []float64{99940.020584, 103488.729256}},
		{"flexible", g(0.0275, assumptions.FeeStartOfYear, 0, nil), flex, nil, []int{120}, []float64{50362.098568}},
		{"flexible, premium tax", g(0.0275, assumptions.FeeStartOfYear, 0.01, nil), flex, nil, []int{120}, []float64{49779.877776}},
		{"flexible, tax, withdrawal at 6", g(0.0275, assumptions.FeeStartOfYear, 0.01, nil), flex, map[int]float64{72: 4000}, []int{120}, []float64{45321.392738}},
	} {
		v := d7Values(t, tc.g, tc.prem, tc.wd)
		for i, m := range tc.months {
			if !rel805(v[m-1], tc.want[i], 1e-9) {
				t.Errorf("%s: duration %d: %.6f, want %.6f (1e-9 relative)", tc.name, m/12, v[m-1], tc.want[i])
			}
		}
	}

	// Through ProjectCashValue (D8's test idea): the annual charge reproduces
	// D7's start-of-year figures exactly (the plain rate: the record has no
	// issue date to read a Model 805 rate at).
	r := d8Project(t, d8Contract(100000, Single, 1), 0, GuaranteedMinimum{PremiumPct: 0.875, Rate: 0.0275, AnnualFee: 50, FeeTiming: assumptions.FeeStartOfYear})
	for _, tc := range []struct {
		month int
		want  float64
	}{{12, 89854.875000}, {120, 114187.244559}} {
		if got := r.PaidEnd[tc.month-1]; !rel805(got, tc.want, 1e-9) {
			t.Errorf("through ProjectCashValue, month-end %d: %.6f, want %.6f", tc.month, got, tc.want)
		}
	}

	// A record with no issue date cannot read the Model 805 rate.
	nodate := d8Contract(100000, Single, 1)
	if _, err := avEngine(t, 0.005, 0.05).ProjectCashValue(nodate, fixedOnly(0.03), CashValueBasis{Paid: g(0.0275, assumptions.FeeStartOfYear, 0, nil)}); err == nil {
		t.Error("no issue date: want an error")
	}
}

// Appendix A D7 step 8: the Section 6 present value test. The contract
// accumulates 100% of the premium at a 3% guarantee to a maturity at the
// 10th anniversary; the minimum at 0 / 3 / 9 is the PV of the maturity
// value at 4%, and the 7-year charge schedule passes. A schedule with a
// larger charge fails, at the first anniversary below.
func TestUSStatD7Section6(t *testing.T) {
	mv := 100000 * math.Pow(1.03, 10)
	for _, tc := range []struct {
		t        int
		mna, min float64
	}{{0, 87500, 90790.175178}, {3, 94760.683062, 102126.599612}, {9, 111181.138257, 129222.728783}} {
		if got := Model805Section6Minimum(tc.mna, mv, 0.04, 10, tc.t); !rel805(got, tc.min, 1e-9) {
			t.Errorf("duration %d: minimum %.6f, want %.6f", tc.t, got, tc.min)
		}
	}
	g := GuaranteedMinimum{PremiumPct: 0.875, AnnualFee: 50, FeeTiming: assumptions.FeeStartOfYear, Model805: model805(t, 0.0275, nil)}
	mp := ModelPoint{ID: "d7", IssueAge: 62, IssueDate: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	test := &assumptions.Model805PVTest{MaturityYears: 10, MaxRateOverContract: 0.01}
	var s gmcvStep
	if err := g.initStep(&s, 0, &mp); err != nil {
		t.Fatal(err)
	}
	// The minimum nonforfeiture amount the test steps: 94,760.683062 at 3.
	if got := s.forward(87500, 0, 36, func(int) float64 { return 0 }); !rel805(got, 94760.683062, 1e-9) {
		t.Errorf("MNA at 3: %.6f, want 94,760.683062", got)
	}
	_ = g.initStep(&s, 0, &mp)
	if month, short := section6Shortfall(&s, 100000, 0.875, 0.03, test, sevenYearSC, 0); short {
		t.Errorf("the 7-year charge schedule fails at policy month %d, want it to pass", month)
	}
	_ = g.initStep(&s, 0, &mp)
	steep := assumptions.EndingVector{0.07, 0.06, 0.05, 0.08, 0.03}
	if month, short := section6Shortfall(&s, 100000, 0.875, 0.03, test, steep, 0); !short || month != 36 {
		t.Errorf("an 8%% charge in year 4: short %v at month %d, want month 36", short, month)
	}
}

// Appendix A D7 step 9: the minimum annual paid-up income at the deemed
// maturity, issue age 62: the later of the anniversary after age 70 (8)
// and the 10th, so age 72; ä(72) on static 2012 IAM male at 1.5% is
// 14.897906, and the income 114,187.244559 ÷ 14.897906 = 7,664.650620.
func TestUSStatD7MaturityIncome(t *testing.T) {
	if n := assumptions.DeemedMaturityYears(62); n != 10 {
		t.Fatalf("deemed maturity years at issue age 62: %d, want 10", n)
	}
	iam, err := assumptions.LoadSelectUltimateCSV("../tables/USA_Mortality/2012_iam_period_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	mi := &assumptions.Model805MaturityIncome{AnnuityPurchaseBasis: assumptions.AnnuityPurchaseBasis{Mortality: iam, Rate: 0.015}}
	a, err := mi.AnnuityDue(72, assumptions.Male)
	if err != nil {
		t.Fatal(err)
	}
	if !rel805(a, 14.897906, 1e-6) {
		t.Errorf("ä(72): %.6f, want 14.897906", a)
	}
	terms := &assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 0.875, AnnualFee: 50,
		FeeTiming: assumptions.FeeStartOfYear, Model805: model805(t, 0.0275, nil), MaturityIncome: mi}}
	c := d8Contract(100000, Single, 1)
	c.IssueDate, c.Sex = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), assumptions.Male
	var sum Summary
	if err := model805Results(&c, &assumptions.PolicyBasis{}, terms, 0, &sum); err != nil {
		t.Fatal(err)
	}
	if !sum.HasMaturityIncome || !rel805(sum.MaturityIncome, 7664.650620, 1e-6) {
		t.Errorf("paid-up income %v (%.6f), want 7,664.650620 (1e-6 relative)", sum.HasMaturityIncome, sum.MaturityIncome)
	}
}

// The Section 6 test with no maturity given is at the deemed maturity, by
// issue age: 15 years at 55, 10 at 62. Each runs as those years written
// out, and the two ages' first shortfalls differ from the other's years.
func TestSection6DeemedMaturity(t *testing.T) {
	run := func(age, years int) (float64, int) {
		t.Helper()
		pb := &assumptions.PolicyBasis{AccountValue: &assumptions.PolicyAccountValue{
			Crediting: assumptions.AVCrediting{Floor: 0.03}, SurrenderCharge: assumptions.EndingVector{0.07, 0.07, 0.07, 0.07, 0.07, 0.07, 0.07}}}
		terms := &assumptions.PolicyContractTerms{ContractTerms: &assumptions.ContractTerms{}, MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 0.875, AnnualFee: 50,
			FeeTiming: assumptions.FeeStartOfYear, Model805: model805(t, 0.0275, nil),
			PresentValueTest: &assumptions.Model805PVTest{MaturityYears: years, MaxRateOverContract: 0.008}}}
		c := d8Contract(100000, Single, 1)
		c.IssueDate, c.IssueAge = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), age
		var sum Summary
		if err := model805Results(&c, pb, terms, 0, &sum); err != nil {
			t.Fatal(err)
		}
		if got := terms.MinimumCashValue.PresentValueTest.MaturityYears; got != years {
			t.Errorf("the policy's terms changed: %d years, want %d", got, years)
		}
		return sum.Section6Shortfall, sum.Section6Month
	}
	for age, years := range map[int]int{55: 15, 62: 10} {
		n, month := run(age, 0)
		wantN, want := run(age, years)
		if n != wantN || month != want || wantN == 0 {
			t.Errorf("issue age %d: %v short at month %d, want %v at %d (%d years)", age, n, month, wantN, want, years)
		}
		if _, other := run(age, 25-years); other == want {
			t.Errorf("issue age %d: %d and %d years are both short at month %d: the case proves nothing", age, years, 25-years, want)
		}
	}
}
