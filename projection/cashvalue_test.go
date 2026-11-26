package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// spda is a single premium deferred annuity 30 months in force, with a
// fixed account.
func spda() CashValueContract {
	return CashValueContract{
		AccountValueContract: AccountValueContract{
			ModelPoint:    ModelPoint{ID: "spda", IssueAge: 60, PolicyCount: 100, DurationMonths: 30},
			AccountValues: map[string]float64{"fixed": 100000},
			DBOption:      DBLevel,
		},
		InitialPremium: 95000,
	}
}

var sevenYearSC = assumptions.EndingVector{0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01}

func projectCV(t *testing.T, c CashValueContract, avb AccountValueBasis, paid CashValue) CashValueResult {
	t.Helper()
	r, err := avEngine(t, 0.005, 0.05).ProjectCashValue(c, avb, CashValueBasis{Paid: paid})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The surrender value is AV × (1 − SC%) at τ, with no charge after the
// schedule ends. Surrender charges are the account value released less what
// is paid.
func TestSurrenderValue(t *testing.T) {
	r := projectCV(t, spda(), fixedOnly(0.04), SurrenderValue{SurrenderCharge: sevenYearSC})
	f := r.AccountValue.Flows
	for m := range r.Paid {
		want := f.Total.AVAtTiming[m] * (1 - sevenYearSC.At(f.PolicyYear[m]))
		if !near(r.Paid[m], want, 1e-9) {
			t.Fatalf("month %d: paid %v, want %v", m, r.Paid[m], want)
		}
		if !near(f.Surrenders[m]*f.Total.AVAtTiming[m], f.Total.SurrenderAV[m], 1e-6) {
			t.Fatalf("month %d: surrenders × AV at τ %v, surrender AV %v", m, f.Surrenders[m]*f.Total.AVAtTiming[m], f.Total.SurrenderAV[m])
		}
		if !near(r.SurrenderPaid[m]+r.SurrenderCharges[m], f.Total.SurrenderAV[m], 1e-6) {
			t.Fatalf("month %d: paid + charges %v, surrender AV %v", m, r.SurrenderPaid[m]+r.SurrenderCharges[m], f.Total.SurrenderAV[m])
		}
	}
	// Month 0 is policy year 3 (5% charge); policy year 8 (month 54) has none.
	if f.PolicyYear[0] != 3 || !near(r.Paid[0], 0.95*f.Total.AVAtTiming[0], 1e-9) {
		t.Errorf("month 0 (policy year %d): paid %v, AV %v", f.PolicyYear[0], r.Paid[0], f.Total.AVAtTiming[0])
	}
	if f.PolicyYear[54] != 8 || r.Paid[54] != f.Total.AVAtTiming[54] || r.SurrenderCharges[54] > 1e-9 {
		t.Errorf("policy year %d: paid %v, AV %v, charges %v", f.PolicyYear[54], r.Paid[54], f.Total.AVAtTiming[54], r.SurrenderCharges[54])
	}
}

// A GMCV of 90% of the initial premium grows at 3% from issue.
func TestGuaranteedMinimum(t *testing.T) {
	c := spda()
	r := projectCV(t, c, fixedOnly(0.04), GuaranteedMinimum{PremiumPct: 0.9, Rate: 0.03})
	for _, m := range []int{0, 1, 17, 239} {
		want := 0.9 * 95000 * math.Pow(1.03, (30+float64(m)+DefaultAVTiming)/12)
		if !near(r.Paid[m], want, 1e-6) {
			t.Errorf("month %d: GMCV %v, want %v", m, r.Paid[m], want)
		}
	}

	// A start value replaces the one built from the initial premium.
	c.StartValues = map[string]float64{"gmcv": 50000}
	r = projectCV(t, c, fixedOnly(0.04), GuaranteedMinimum{PremiumPct: 0.9, Rate: 0.03})
	if want := 50000 * math.Pow(1.03, DefaultAVTiming/12); !near(r.Paid[0], want, 1e-6) {
		t.Errorf("from a start value: month 0 GMCV %v, want %v", r.Paid[0], want)
	}
}

// Withdrawals come off a GMCV dollar for dollar, in proportion to the
// account value, or not at all; the annual fee comes off monthly.
func TestGuaranteedMinimumWithdrawals(t *testing.T) {
	avb := fixedOnly(0.04)
	avb.PartialWithdrawal = []float64{0.06}
	base := 0.9 * 95000 * math.Pow(1.03, (30+DefaultAVTiming)/12)
	for _, tc := range []struct {
		red WithdrawalReduction
		fee float64
		cut func(w, av float64) float64
	}{
		{"", 0, func(w, _ float64) float64 { return w }},
		{DollarForDollar, 0, func(w, _ float64) float64 { return w }},
		{ProportionalReduction, 0, func(w, av float64) float64 { return base * w / (av + w) }},
		{NoReduction, 0, func(float64, float64) float64 { return 0 }},
		{NoReduction, 60, func(float64, float64) float64 { return 5 }},
	} {
		g := GuaranteedMinimum{PremiumPct: 0.9, Rate: 0.03, Withdrawals: tc.red}
		c := spda()
		if tc.fee > 0 {
			g.AnnualFee = tc.fee
			c.InitialPremium = 0
			c.StartValues = map[string]float64{"gmcv": base / math.Pow(1.03, DefaultAVTiming/12)}
		}
		r := projectCV(t, c, avb, g)
		f := r.AccountValue.Flows
		w := f.Total.PartialWithdrawals[0] / f.InForce[0]
		if want := base - tc.cut(w, f.Total.AVAtTiming[0]); !near(r.Paid[0], want, 1e-6) {
			t.Errorf("%q, fee %v: month 0 GMCV %v, want %v", tc.red, tc.fee, r.Paid[0], want)
		}
	}
}

// Paid is the greater of the surrender value and the GMCV. With crediting
// below the GMCV rate, the GMCV takes over and surrenders cost more than the
// account value they release.
func TestGreatestOfSurrenderValueAndGMCV(t *testing.T) {
	paid := GreatestOf{Of: []CashValue{SurrenderValue{SurrenderCharge: sevenYearSC}, GuaranteedMinimum{PremiumPct: 0.9, Rate: 0.03}}}
	r := projectCV(t, spda(), fixedOnly(0.01), paid)
	sv, gm := r.Values["surrender value"], r.Values["gmcv"]
	if len(r.Names) != 3 || r.Names[0] != "greatest of" {
		t.Fatalf("names %v", r.Names)
	}
	gmcvWins := false
	for m := range r.Paid {
		if r.Paid[m] != math.Max(sv[m], gm[m]) {
			t.Fatalf("month %d: paid %v, surrender value %v, GMCV %v", m, r.Paid[m], sv[m], gm[m])
		}
		if gm[m] > r.AccountValue.Flows.Total.AVAtTiming[m] && r.SurrenderCharges[m] < 0 {
			gmcvWins = true
		}
	}
	if !gmcvWins || sv[0] < gm[0] {
		t.Errorf("want the surrender value first and the GMCV, above the AV, later")
	}
	if !near(r.PVSurrenderPaid+r.PVSurrenderCharges, r.AccountValue.PV.SurrenderAV, 1e-6) {
		t.Errorf("PV paid + charges %v, PV surrender AV %v", r.PVSurrenderPaid+r.PVSurrenderCharges, r.AccountValue.PV.SurrenderAV)
	}

	least := projectCV(t, spda(), fixedOnly(0.01), LeastOf{Of: paid.Of})
	for m := range least.Paid {
		if least.Paid[m] != math.Min(sv[m], gm[m]) {
			t.Fatalf("least of, month %d: %v", m, least.Paid[m])
		}
	}
}

func fp(x float64) *float64 { return &x }

// declaredRate is a fixed account at a declared rate, reset every months
// from issue: stub for the period in progress at the start, renewal (and
// issue) after. A market value adjustment compares it (I) with J.
func declaredRate(months int, stub, renewal scenarios.RateSource) AccountValueBasis {
	return AccountValueBasis{Accounts: []Account{{Name: "fixed", Kind: FixedAccount, PremiumAllocation: 1,
		Crediting: CreditingRate{GuaranteeMonths: months, Stub: stub, Issue: renewal, Renewal: renewal}}}, Timing: DefaultAVTiming}
}

func rate(r float64) scenarios.RateSource { return scenarios.RateSource{Rate: r} }

// The MVA is ((1 + I) / (1 + J))^N − 1 over the years left in the MVA
// period, I the crediting rate declared for the guarantee period, applied
// before the surrender charge, and 0 after the period.
func TestMarketValueAdjusted(t *testing.T) {
	c := spda()
	mva := MarketValueAdjusted{SurrenderCharge: sevenYearSC, PeriodMonths: 84, Credited: "fixed", Market: rate(0.05)}
	avb := declaredRate(84, rate(0.04), rate(0.04))
	r := projectCV(t, c, avb, mva)
	f := r.AccountValue.Flows
	for _, m := range []int{0, 20, 53, 54, 100} {
		n := math.Max(84-30-float64(m)-DefaultAVTiming, 0) / 12
		want := f.Total.AVAtTiming[m] * math.Pow(1.04/1.05, n) * (1 - sevenYearSC.At(f.PolicyYear[m]))
		if !near(r.Paid[m], want, 1e-6) {
			t.Errorf("month %d: CV %v, want %v", m, r.Paid[m], want)
		}
	}

	// A market rate equal to the crediting rate is no MVA: the surrender value.
	mva.Market.Rate = 0.04
	r = projectCV(t, c, avb, mva)
	sv := projectCV(t, c, avb, SurrenderValue{SurrenderCharge: sevenYearSC})
	for m := range r.Paid {
		if !near(r.Paid[m], sv.Paid[m], 1e-9) {
			t.Fatalf("month %d: MVA CV %v, surrender value %v", m, r.Paid[m], sv.Paid[m])
		}
	}

	// A floor and cap hold the MVA.
	mva.Floor, mva.Cap = fp(-0.05), fp(0.02)
	mva.SurrenderCharge = nil
	r = projectCV(t, c, declaredRate(84, rate(0.10), rate(0.10)), mva)
	if want := r.AccountValue.Flows.Total.AVAtTiming[0] * 1.02; !near(r.Paid[0], want, 1e-6) {
		t.Errorf("capped: month 0 CV %v, want %v", r.Paid[0], want)
	}

	// The cash value is never below 0: a linear MVA of −200% with no floor.
	mva = MarketValueAdjusted{PeriodMonths: 84, Credited: "fixed", Market: rate(0.50), Formula: MVALinear}
	r = projectCV(t, c, avb, mva)
	if r.Paid[0] != 0 || r.PaidEnd[0] != 0 {
		t.Errorf("a large negative MVA: CV %v, at the month-end %v, want 0", r.Paid[0], r.PaidEnd[0])
	}
}

// A published MVA example (an MVA annuity's disclosure): the free 10% is paid as it is, and the 90%
// above it takes the MVA and the 7% charge together. AV 111,617, reference
// rate 0.17%, current rate 0.75%, 12 months left:
// MVA = (1.0017 / 1.0075)^1 − 1 = −0.5757%, and
// CV = 11,161.70 + 100,455.30 × (1 − 0.005757 − 0.07) = 104,007.
func TestMVAPublishedExample(t *testing.T) {
	mva := math.Pow(1.0017/1.0075, 1) - 1
	m := MarketValueAdjusted{FreeWithdrawal: 0.10, Composition: MVAOnChargeable}
	if got := m.compose(111617, 111617, mva, 0.07); math.Round(got) != 104007 {
		t.Errorf("CV %v, want 104,007", got)
	}
	// The value's own composition (the ISWL's) multiplies them instead.
	m.Composition = MVAOnValue
	if got, want := m.compose(111617, 111617, mva, 0.07), 111617*(1+mva)*(1-0.07*0.9); !near(got, want, 1e-9) {
		t.Errorf("on the value: CV %v, want %v", got, want)
	}
}

// A published linear MVA example (without the cap the product uses): AV 115,927, 10% free,
// 3% charge, I 3%, N 2 years. J 2%: MVA = (0.03 − 0.02) × 2 = +2%, and
// CV = 11,592.70 + 104,334.30 × (1 + 0.02 − 0.03) = 114,883.66. J 4%:
// MVA = −2%, CV = 11,592.70 + 104,334.30 × 0.95 = 110,710.29.
func TestMVALinear(t *testing.T) {
	m := MarketValueAdjusted{FreeWithdrawal: 0.10, Composition: MVAOnChargeable, Formula: MVALinear}
	for _, c := range []struct{ j, mva, cv float64 }{{0.02, 0.02, 114883.657}, {0.04, -0.02, 110710.285}} {
		mva := m.adjustment(0.03, c.j, 2, 0.03)
		if !near(mva, c.mva, 1e-12) {
			t.Errorf("J %v: MVA %v, want %v", c.j, mva, c.mva)
		}
		if got := m.compose(115927, 115927, mva, 0.03); !near(got, c.cv, 1e-6) {
			t.Errorf("J %v: CV %v, want %v", c.j, got, c.cv)
		}
	}
	// The standard formula compounds: ((1.03 / 1.02)^2 − 1 = +1.97%.
	m.Formula = MVAStandard
	if mva := m.adjustment(0.03, 0.02, 2, 0.03); !near(mva, math.Pow(1.03/1.02, 2)-1, 1e-12) {
		t.Errorf("standard: MVA %v", mva)
	}
}

// LimitToSurrenderCharge holds the MVA within ± the surrender charge,
// after the floor and cap: with a 2% charge a large rate rise gives −2%, a
// large fall +2%, and with no charge there is no MVA.
func TestMVALimitToSurrenderCharge(t *testing.T) {
	m := MarketValueAdjusted{LimitToSurrenderCharge: true, Floor: fp(-0.10), Cap: fp(0.10)}
	for _, c := range []struct{ ref, j, sc, want float64 }{
		{0.03, 0.08, 0.02, -0.02}, {0.08, 0.03, 0.02, 0.02}, {0.03, 0.08, 0, 0}, {0.08, 0.03, 0, 0},
		{0.03, 0.031, 0.02, math.Pow(1.03/1.031, 3) - 1}, // within the limit: as it is
	} {
		if got := m.adjustment(c.ref, c.j, 3, c.sc); !near(got, c.want, 1e-12) {
			t.Errorf("I %v, J %v, SC %v: MVA %v, want %v", c.ref, c.j, c.sc, got, c.want)
		}
	}
	m.LimitToSurrenderCharge = false
	if got := m.adjustment(0.03, 0.08, 3, 0.02); got != -0.10 {
		t.Errorf("no limit: MVA %v, want the floor -0.10", got)
	}
}

// A renewing MVA reads J from the scenario, and I is the rate the
// crediting declares at the start of each guarantee period: the spread is
// on the crediting rate, so a new period's MVA is not 0.
func TestMarketValueAdjustedRenews(t *testing.T) {
	avb := declaredRate(12, rate(0.03), scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: -0.01})
	avb.InterestRates, avb.Scenario = testRates(), 1
	mva := MarketValueAdjusted{PeriodMonths: 12, Renews: true, Credited: "fixed", Market: scenarios.RateSource{Tenor: "5y", Scalar: 1}}
	r := projectCV(t, spda(), avb, mva)
	f := r.AccountValue.Flows
	j := func(m int) float64 { return 0.02 + 0.001*float64(min(m, 47)) }
	// Month 0 is policy month 30, 6 months into a period with I = 3%; month 6
	// starts a period declared at J(6) − 1%.
	for _, tc := range []struct {
		m       int
		ref, nm float64
	}{{0, 0.03, 5.5}, {5, 0.03, 0.5}, {6, j(6) - 0.01, 11.5}, {10, j(6) - 0.01, 7.5}, {18, j(18) - 0.01, 11.5}} {
		want := f.Total.AVAtTiming[tc.m] * math.Pow((1+tc.ref)/(1+j(tc.m)), tc.nm/12)
		if !near(r.Paid[tc.m], want, 1e-6) {
			t.Errorf("month %d: CV %v, want %v", tc.m, r.Paid[tc.m], want)
		}
	}
}

// An MVA on some accounts leaves the others unadjusted.
func TestMarketValueAdjustedAccounts(t *testing.T) {
	c := CashValueContract{AccountValueContract: avContract()}
	avb := avBasis()
	avb.Accounts[0].Crediting = CreditingRate{GuaranteeMonths: 120, Stub: rate(0.03), Issue: rate(0.03), Renewal: rate(0.03)}
	mva := MarketValueAdjusted{Accounts: []string{"fixed"}, PeriodMonths: 120, Credited: "fixed", Market: rate(0.05)}
	r, err := avEngine(t, 0.005, 0.05).ProjectCashValue(c, avb, CashValueBasis{Paid: mva})
	if err != nil {
		t.Fatal(err)
	}
	f := r.AccountValue.Flows
	fixed, _ := f.Account("fixed")
	adj := math.Pow(1.03/1.05, (120-30-DefaultAVTiming)/12) - 1
	if want := f.Total.AVAtTiming[0] + fixed.AVAtTiming[0]*adj; !near(r.Paid[0], want, 1e-6) {
		t.Errorf("month 0: CV %v, want %v", r.Paid[0], want)
	}
}

// A share of face holds for the policy year, or with Interpolate runs
// linearly between year-end shares.
func TestPctOfFace(t *testing.T) {
	c := spda()
	c.ModelPoint.Face = 10000
	sched := []float64{0, 0.02, 0.05, 0.09}
	r := projectCV(t, c, fixedOnly(0.04), PctOfFace{ByPolicyYear: sched})
	if r.Paid[0] != 500 || r.Paid[6] != 900 || r.Paid[200] != 900 {
		t.Errorf("step: months 0, 6, 200 = %v, %v, %v", r.Paid[0], r.Paid[6], r.Paid[200])
	}
	r = projectCV(t, c, fixedOnly(0.04), PctOfFace{ByPolicyYear: sched, Interpolate: true})
	// Month 0 is 30.5 months from issue: 6.5/12 of the way from 2% to 5%.
	if want := 10000 * (0.02 + 6.5/12*0.03); !near(r.Paid[0], want, 1e-9) {
		t.Errorf("interpolated: month 0 = %v, want %v", r.Paid[0], want)
	}
	c.DurationMonths = 0
	r = projectCV(t, c, fixedOnly(0.04), PctOfFace{ByPolicyYear: []float64{0.12}, Interpolate: true})
	if want := 10000 * 0.12 * 0.5 / 12; !near(r.Paid[0], want, 1e-9) {
		t.Errorf("interpolated from issue: month 0 = %v, want %v", r.Paid[0], want)
	}
}

func TestCashValueValidation(t *testing.T) {
	e := avEngine(t, 0.005, 0.05)
	gm := GuaranteedMinimum{PremiumPct: 0.9, Rate: 0.03}
	for _, tc := range []struct {
		name string
		c    func(*CashValueContract)
		paid CashValue
		want string
	}{
		{"no paid", nil, nil, "give the cash value paid"},
		{"duplicate", nil, GreatestOf{Of: []CashValue{gm, gm}}, "duplicate name"},
		{"empty group", nil, LeastOf{}, "at least one"},
		{"charge", nil, SurrenderValue{SurrenderCharge: []float64{1.2}}, "outside [0, 1]"},
		{"gmcv share", nil, GuaranteedMinimum{PremiumPct: 1.5}, "premium share"},
		{"reduction", nil, GuaranteedMinimum{Withdrawals: "half"}, "withdrawal reduction"},
		{"mva period", nil, MarketValueAdjusted{}, "MVA period"},
		{"mva bounds", nil, MarketValueAdjusted{PeriodMonths: 12, Floor: fp(0.1), Cap: fp(0)}, "above the cap"},
		{"face", nil, PctOfFace{}, "share of face"},
		{"start value", func(c *CashValueContract) { c.StartValues = map[string]float64{"other": 1} }, gm, "not a guaranteed minimum"},
		{"account", nil, SurrenderValue{Accounts: []string{"none"}}, `no account "none"`},
		{"no scenario", nil, MarketValueAdjusted{PeriodMonths: 12, Credited: "fixed", Market: scenarios.RateSource{Tenor: "5y", Scalar: 1}},
			"has none"},
		{"no credited account", nil, MarketValueAdjusted{PeriodMonths: 12, Market: rate(0.04)}, "name the account whose declared rate"},
		{"no declared rate", nil, MarketValueAdjusted{PeriodMonths: 12, Credited: "fixed", Market: rate(0.04)}, `account "fixed" has no declared crediting rate`},
	} {
		c := spda()
		if tc.c != nil {
			tc.c(&c)
		}
		_, err := e.ProjectCashValue(c, fixedOnly(0.04), CashValueBasis{Paid: tc.paid})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", tc.name, err, tc.want)
		}
	}

	c := CashValueContract{AccountValueContract: avContract()}
	_, err := e.ProjectCashValue(c, avBasis(), CashValueBasis{Paid: SurrenderValue{Accounts: []string{"nlg"}}})
	if err == nil || !strings.Contains(err.Error(), "shadow") {
		t.Errorf("shadow account: error %v", err)
	}
}
