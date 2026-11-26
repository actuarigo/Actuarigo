package projection

import (
	"io"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A record withdrawing at a zero account value at the valuation date
// (ZERO_M80) is in the paying state from month 1: the company pays the
// guaranteed income, with no premium, surrender, annuitization or cash
// value, and deaths end the payments.
func TestGLWBExhaustedAtValuation(t *testing.T) {
	e, mps := glwbLine(t, ProductFDA, 120, func(*assumptions.GLWB) {})
	var mp ModelPoint
	for _, m := range mps {
		if m.ID == "ZERO_M80" {
			mp = m
		}
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	f, g := &r.Flows, r.Flows.GLWB
	openingIncome := 0.055 * 125000 * 0.9 / 12 // 5.5% at 75, 90% efficiency
	// Issue month June: anniversaries are projection months 5, 17, 29, 41, 53.
	// Contract: 5% compound for 5 anniversaries from valuation, continuing.
	if r.Summary.OpeningCashValue != 0 {
		t.Errorf("opening cash value %v, want 0", r.Summary.OpeningCashValue)
	}
	for m := range f.InForce {
		if f.Lapses[m] != 0 || f.Surrenders[m] != 0 || f.Annuitizations[m] != 0 || f.AnnuitizationAV[m] != 0 || f.Premiums[m] != 0 || f.PremiumDue[m] {
			t.Fatalf("month %d: lapses %v (paid %v), annuitizations %v (%v), premium %v (due %v), want none", m+1,
				f.Lapses[m], f.Surrenders[m], f.Annuitizations[m], f.AnnuitizationAV[m], f.Premiums[m], f.PremiumDue[m])
		}
		if f.CashValue[m] != 0 || f.CashValueInForce[m] != 0 {
			t.Fatalf("month %d: cash value %v (in force %v), want 0", m+1, f.CashValue[m], f.CashValueInForce[m])
		}
		income := openingIncome * math.Pow(1.05, float64(min((m+8)/12, 5)))
		if want := f.InForce[m] * income; math.Abs(g.Payments[m]-want) > 1e-9*want || f.AnnuityPayments[m] != g.Payments[m] {
			t.Fatalf("month %d: payments %v (annuity payments %v), want the guaranteed income %v", m+1, g.Payments[m], f.AnnuityPayments[m], want)
		}
		if g.Withdrawals[m] != 0 || g.Fees[m] != 0 || g.ZeroAV[m] != f.InForce[m]-f.Deaths[m] {
			t.Fatalf("month %d: withdrawals %v, fees %v, kept at a zero account value %v", m+1, g.Withdrawals[m], g.Fees[m], g.ZeroAV[m])
		}
	}
	if f.Deaths[0] <= 0 || f.InForce[1] != f.InForce[0]-f.Deaths[0] {
		t.Fatalf("deaths %v: in force %v then %v", f.Deaths[0], f.InForce[0], f.InForce[1])
	}
}

// flexibleStartedFIA is a flexible premium FIA cell withdrawing since its
// valuation date, whose account value runs out while premiums are still
// due, with a minimum cash value, commissions and dynamic lapse.
func flexibleStartedFIA(t *testing.T) Result {
	t.Helper()
	b := fiaTestBasis(t, 0.01, 0.05, fixedStrategy("FIX", 0.03))
	b.CommissionUpfront, b.CommissionTrail = assumptions.Flat(0.06), assumptions.Flat([]float64{0.03})
	b.FixedIndexedAnnuity.PremiumType = assumptions.FlexiblePremium
	b.FixedIndexedAnnuity.MinimumCashValue = *assumptions.MinimumTerms(assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01})
	b.FixedIndexedAnnuity.GLWB = &assumptions.GLWB{Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
		FeePct: 0.01, ByPolicyYear: true, UtilisationByPolicyYear: assumptions.Flat([]float64{0}),
		WithdrawalPct: assumptions.Flat([]assumptions.Step{{At: 0, Value: 0.06}}),
		LapseFactor:   []assumptions.Step{{At: 1, Value: 1}, {At: 2, Value: 0.4}}}
	mp := fiaPoint("FLEX", 60, []string{"FIX"}, []float64{20000})
	mp.PremiumMode, mp.PayYears, mp.ModalPremium = Annual, 20, 1000
	base, mcv := 200000.0, 15000.0
	mp.AccountValue.GLWB.BenefitBase, mp.AccountValue.GLWB.WithdrawalsStarted, mp.AccountValue.MinimumCashValue = &base, true, &mcv
	return projectFIAPoint(t, b, mp, 120)
}

// Design D's flexible started cell: after the exhaustion month the company
// pays the guaranteed amount every month, the premiums and commissions stop,
// nobody surrenders, and the cash value (its minimum's included) is 0.
func TestGLWBFlexiblePremiumsAfterExhaustion(t *testing.T) {
	r := flexibleStartedFIA(t)
	f, g := &r.Flows, r.Flows.GLWB
	x := g.ExhaustedMonth
	if x == 0 || x > 60 {
		t.Fatalf("exhausted in month %d", x)
	}
	if f.Premiums[0] <= 0 || f.Premiums[12] <= 0 || f.Commissions[0] <= 0 {
		t.Fatalf("premiums %v, %v and commissions %v before exhaustion, want some", f.Premiums[0], f.Premiums[12], f.Commissions[0])
	}
	if f.CashValueInForce[x-1] != 0 {
		t.Errorf("cash value in force at the end of the exhaustion month %v, want 0", f.CashValueInForce[x-1])
	}
	for m := x; m < len(f.InForce); m++ {
		if f.Premiums[m] != 0 || f.Commissions[m] != 0 || f.PremiumDue[m] || f.Lapses[m] != 0 || f.Surrenders[m] != 0 || f.Annuitizations[m] != 0 {
			t.Fatalf("month %d after exhaustion: premium %v, commission %v, surrenders %v, annuitizations %v", m+1,
				f.Premiums[m], f.Commissions[m], f.Surrenders[m], f.Annuitizations[m])
		}
		if f.CashValue[m] != 0 || f.CashValueInForce[m] != 0 {
			t.Fatalf("month %d after exhaustion: cash value %v (in force %v), want 0", m+1, f.CashValue[m], f.CashValueInForce[m])
		}
		if g.GuaranteedAmount[m] != g.GuaranteedAmount[x] {
			t.Fatalf("month %d: guaranteed amount %v, was %v", m+1, g.GuaranteedAmount[m], g.GuaranteedAmount[x])
		}
		if want := f.InForce[m] * g.GuaranteedAmount[m] / 12; math.Abs(g.Payments[m]-want) > 1e-9*want {
			t.Fatalf("month %d: GLWB payments %v, want the guaranteed amount %v", m+1, g.Payments[m], want)
		}
	}
}

// At a zero account value with a benefit base, the lapse factor is the
// table's most-in-the-money point's, and the moneyness column says which
// point; with no base either the factor is 1. In a new issue's issue month
// the moneyness is 1, whatever the base and premium.
func TestGLWBMoneynessAtZeroAV(t *testing.T) {
	mp := ModelPoint{ID: "X", IssueAge: 60, DurationMonths: 11, AccountValue: AccountValueTerms{Value: 100000}}
	g := &assumptions.PolicyGLWB{GLWB: &assumptions.GLWB{Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
		LapseFactor: []assumptions.Step{{At: 1, Value: 1}, {At: 1.5, Value: 0.5}, {At: 2, Value: 0.25}}},
		WithdrawalPct: []assumptions.Step{{At: 0, Value: 0.05}}, UtilisationByAge: []assumptions.Step{{At: 0, Value: 0}}}
	lb, err := newGLWB(&mp, g, &assumptions.ContractTerms{}, "account_value", &AccountValueBasis{}, 30)
	if err != nil {
		t.Fatal(err)
	}
	r := lb.(*GLWB)
	r.Observe(11, 0, 0, 0)
	if got := livingLapse(r, 11, 0.01, moneyness(r.BenefitBase(11), 0)); got != 0.01*0.25 {
		t.Errorf("surrender rate at a zero account value %v, want %v", got, 0.01*0.25)
	}
	if r.flows.Moneyness[0] != 2 {
		t.Errorf("moneyness %v, want the last point, 2", r.flows.Moneyness[0])
	}
	if got := r.LapseFactor(11, math.NaN()); got != 1 || r.flows.Moneyness[0] != 0 {
		t.Errorf("no base: factor %v (moneyness %v), want 1 (0)", got, r.flows.Moneyness[0])
	}

	// A new issue: a 50,000 premium, a 35% base bonus. After the premium the
	// base over the account value would be 1.35, factor 0.5; the issue month
	// reads moneyness 1 instead, factor 1: the surrender rate is the one
	// with no lapse table.
	b := fiaTestBasis(t, 0, 0.05, fixedStrategy("FIX", 0.03))
	b.FixedIndexedAnnuity.GLWB = &assumptions.GLWB{Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
		ByPolicyYear: true, UtilisationByPolicyYear: assumptions.Flat([]float64{0}), WithdrawalPct: assumptions.Flat([]assumptions.Step{{At: 0, Value: 0.05}}),
		BaseBonus: 0.35, BaseBonusMonths: 12, LapseFactor: []assumptions.Step{{At: 0, Value: 2}, {At: 1, Value: 1}, {At: 1.2, Value: 0.5}}}
	nb := fiaPoint("NEW", 0, []string{"FIX"}, []float64{0})
	nb.ModalPremium = 50000
	res := projectFIAPoint(t, b, nb, 2)
	if m := res.Flows.GLWB.Moneyness[0]; m != 1 {
		t.Errorf("issue month moneyness %v, want 1", m)
	}
	if w := res.Flows.WxMonthly[0]; w <= 0 || res.Flows.Lapses[0] != res.Flows.InForce[0]*w {
		t.Errorf("issue month surrender rate %v, lapses %v", w, res.Flows.Lapses[0])
	}
	b.FixedIndexedAnnuity.GLWB.LapseFactor = nil
	if w, want := res.Flows.WxMonthly[0], projectFIAPoint(t, b, nb, 2).Flows.WxMonthly[0]; w != want {
		t.Errorf("issue month surrender rate %v, want %v (factor 1)", w, want)
	}
}

// A record withdrawing (glwb_withdrawals_started Y) needs its minimum cash
// value when the basis has one: refused as it is read (rejected with
// reject_rows) and when projected; with one it runs.
func TestGLWBStartedNeedsMinimum(t *testing.T) {
	const want = "minimum_cash_value is required when glwb_withdrawals_started is Y: rebuilding it from premiums ignores past withdrawals"
	b, err := assumptions.LoadBasis("../testdata/fda_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_fda_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../testdata/modelpoints_fda_glwb.csv")
	if err != nil {
		t.Fatal(err)
	}
	// B (STARTED_F70) and E (ZERO_M80) without their minimum cash value.
	blank := strings.NewReplacer(",92600.00,70500.00,", ",92600.00,,", ",0,0.00,", ",0,,").Replace(string(data))
	ir, err := NewInforceReader(strings.NewReader(blank), l)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(ProductFDA); err != nil {
		t.Fatal(err)
	}
	ir.SetBasis(b)
	var rejected []string
	ir.Reject = func(r Rejection) {
		if !strings.Contains(r.Reason, want) {
			t.Errorf("line %d rejected: %s", r.Line, r.Reason)
		}
		rejected = append(rejected, strings.SplitN(r.Reason, ":", 2)[0])
	}
	var read []ModelPoint
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		read = append(read, mp)
	}
	if strings.Join(rejected, ",") != "STARTED_F70,ZERO_M80" || len(read) != 3 {
		t.Fatalf("rejected %v, read %d", rejected, len(read))
	}

	e, mps := glwbLine(t, ProductFDA, 24, func(*assumptions.GLWB) {})
	for _, mp := range mps {
		if !mp.AccountValue.GLWB.WithdrawalsStarted {
			continue
		}
		if _, err := e.Project(mp); err != nil {
			t.Errorf("%s with its minimum cash value: %v", mp.ID, err)
		}
		mp.AccountValue.MinimumCashValue = nil
		if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s without its minimum cash value: %v", mp.ID, err)
		}
	}
}

// A single premium FIA takes the premium block's load and bonus on a new
// issue's premium, and a flexible premium cell with pay_years 1 paying the
// same premium once gives the same account value; an in-force single
// premium contract pays none.
func TestSinglePremiumBonusAndLoad(t *testing.T) {
	const premium = 100000.0
	first := func(flexible bool) float64 {
		t.Helper()
		b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0.03))
		b.Premium = &assumptions.Premium{FrontEndLoad: assumptions.Flat([]float64{0.02}), Bonus: assumptions.Flat([]float64{0.08, 0})}
		mp := fiaPoint("NEW", 0, []string{"FIX"}, []float64{0})
		mp.ModalPremium = premium
		if flexible {
			b.FixedIndexedAnnuity.PremiumType = assumptions.FlexiblePremium
			mp.PremiumMode = Annual
		}
		tau := 0.0
		r, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: 24, CashFlowTiming: &tau})
		if err != nil {
			t.Fatal(err)
		}
		f := &r.Flows
		if f.Premiums[0] != 10*premium || f.FrontEndLoads[0] != 10*premium*0.02 || f.PremiumBonuses[0] != 10*premium*0.08 {
			t.Fatalf("flexible %v: premiums %v, loads %v, bonuses %v", flexible, f.Premiums[0], f.FrontEndLoads[0], f.PremiumBonuses[0])
		}
		if f.Premiums[12] != 0 {
			t.Fatalf("flexible %v: a premium in year 2, %v", flexible, f.Premiums[12])
		}
		return f.AccountValue[0] / 10 / math.Pow(1.03, 1.0/12)
	}
	want := premium * (1 - 0.02 + 0.08)
	for _, flexible := range []bool{false, true} {
		if got := first(flexible); math.Abs(got-want) > 1e-9*want {
			t.Errorf("flexible %v: account value after the first premium %v, want %v", flexible, got, want)
		}
	}
	// The flexible cell with pay_years 1 takes the premium scale too.
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0.03))
	b.FixedIndexedAnnuity.PremiumType = assumptions.FlexiblePremium
	b.Premium = &assumptions.Premium{ScaleByPolicyYear: assumptions.Flat([]float64{0.5})}
	mp := fiaPoint("NEW", 0, []string{"FIX"}, []float64{0})
	mp.ModalPremium, mp.PremiumMode = premium, Quarterly
	r := projectFIAPoint(t, b, mp, 12)
	if r.Flows.Premiums[0] != 10*premium*0.5 || r.Flows.Premiums[3] != 10*premium*0.5 {
		t.Errorf("scaled premiums %v, %v, want %v", r.Flows.Premiums[0], r.Flows.Premiums[3], 10*premium*0.5)
	}
	// In force: the account value already holds the load and bonus.
	b = fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0.03))
	b.Premium = &assumptions.Premium{FrontEndLoad: assumptions.Flat([]float64{0.02}), Bonus: assumptions.Flat([]float64{0.08})}
	r = projectFIAPoint(t, b, fiaPoint("OLD", 5, []string{"FIX"}, []float64{106000}), 12)
	for m, p := range r.Flows.Premiums {
		if p != 0 || r.Flows.PremiumBonuses[m] != 0 {
			t.Fatalf("in force: month %d premium %v, bonus %v", m+1, p, r.Flows.PremiumBonuses[m])
		}
	}
}
