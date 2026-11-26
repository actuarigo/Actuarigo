package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// pvLoanReserve is the pv_cash_flows reserve at rate (reserves/, which this
// package's tests cannot import), valuing the policy loans as it does.
type pvLoanReserve struct{ rate float64 }

func (pvLoanReserve) Name() string      { return "pv cash flows" }
func (pvLoanReserve) ValuesLoans() bool { return true }
func (p pvLoanReserve) PolicyReserves(_ *Summary, cf *CashFlows) (float64, error) {
	v := math.Pow(1+p.rate, -1.0/12)
	next := 0.0
	for t := cf.Len() - 1; t >= 0; t-- {
		cf.Reserves[t] = next
		next = cf.ValueNetOutgo(t, v) + v*next
	}
	return next, nil
}

// pvLoanEngine is a whole life engine at a 5% discount rate, with no
// expenses or reduced paid-up elections, offsetNF's cash values, loans
// charged at charged with utilisation u, the pv_cash_flows reserve and the
// treaties; lapse sets the lapse at the horizon.
func pvLoanEngine(t *testing.T, months int, u []float64, charged float64, lapse bool, ts ...*reinsurance.Treaty) *Engine {
	t.Helper()
	b := basisWith(flatTable(t, 0.02))
	b.LapseByPolicyYear, b.DiscountRate, b.LapseAtHorizon = assumptions.Flat([]float64{0.10}), 0.05, lapse
	if u != nil {
		b = withLoans(b, u, 0.9, charged, nil)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(offsetNF{})
	e.SetReserveBasis(pvLoanReserve{0.05})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// SPEC_40c: with the loan charged at the discount rate, no new loans and the
// balance netted in full (the lapse at the horizon), the PV of the gross
// flows a coinsurance treaty cedes is the share of the reserve with the
// loan balance added back, the rule before it: the identity that held.
// A charged rate above the discount rate, or new loans, part them.
func TestCededLoanReserveAtTheDiscountRate(t *testing.T) {
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance = 100, 12, 50
	differs := func(r Result) float64 {
		f, c := r.Flows, r.Flows.Ceded[0]
		worst := 0.0
		for m := range f.InForce {
			gross := f.Reserves[m] + f.Loans.BalanceEOM[m]
			grossBOM := r.Summary.OpeningReserve + f.Loans.BalanceBOM[0]
			if m > 0 {
				grossBOM = f.Reserves[m-1] + f.Loans.BalanceBOM[m]
			}
			worst = math.Max(worst, math.Max(math.Abs(c.ReserveEOM[m]-0.4*gross), math.Abs(c.ReserveBOM[m]-0.4*grossBOM))/math.Max(1, math.Abs(0.4*gross)))
		}
		return worst
	}
	r := project(t, pvLoanEngine(t, 120, []float64{0}, 0.05, true, coinsurance("c", 0.4)), mp)
	if !r.Flows.Loans.InReserve || r.Flows.Loans.OpeningBalance != 5000 {
		t.Fatal("no opening loan the reserve values")
	}
	if d := differs(r); d > 1e-9 {
		t.Fatalf("loan charged at the discount rate: the ceded reserve differs from 0.4 × (reserve + balance) by %v", d)
	}
	for _, x := range []struct {
		name    string
		u       []float64
		charged float64
	}{{"charged above the discount rate", []float64{0}, 0.06}, {"new loans", []float64{0, 0.1}, 0.05}} {
		if d := differs(project(t, pvLoanEngine(t, 120, x.u, x.charged, true, coinsurance("c", 0.4)), mp)); d < 1e-6 {
			t.Errorf("%s: the ceded reserve is still 0.4 × (reserve + balance) (%v)", x.name, d)
		}
	}
}

// SPEC_40c: on a line whose reserve values the policy loans, a YRT net
// amount at risk less the reserve deducts the reserve gross of the loan:
// in month 240 the ceded NAR per policy is the share of the face less the
// reserve and the loan balance at the start of the month, per policy. On
// the line without loans it is the face less the reserve, as before.
func TestYRTLessReserveGrossOfLoans(t *testing.T) {
	const m = 239 // month 240
	mp := multiPay()
	mp.Face, mp.PolicyCount, mp.DurationMonths = 100000, 100, 12
	for _, loans := range []bool{true, false} {
		var u []float64
		mp.Loans.Balance = 0
		if loans {
			u, mp.Loans.Balance = []float64{0, 0.1}, 50
		}
		y := quotaYRT(t, 0.5, reinsurance.NARLessReserve)
		r := project(t, pvLoanEngine(t, 300, u, 0.06, false, y), mp)
		f, c := r.Flows, r.Flows.Ceded[0]
		reserve := f.Reserves[m-1]
		if loans {
			if f.Loans.BalanceBOM[m] <= 0 {
				t.Fatal("no loan balance in month 240: the test tests nothing")
			}
			reserve += f.Loans.BalanceBOM[m]
		}
		want := 0.5 * (f.DeathBenefitBOM[m] - reserve/f.InForce[m])
		if got := c.NAR[m] / f.InForce[m]; math.Abs(got-want) > 1e-6 || want <= 0 {
			t.Fatalf("loans %v: month 240 ceded NAR per policy %v, want %v", loans, got, want)
		}
	}
}

// SPEC_40c: a traditional line's discount factors at the start and the end
// of the month are v^(t/12) and v^((t+1)/12) (the one at τ is
// Discount), and the modco adjustment is discounted at the month-end:
// its PV is Σ adjustment × 1.045^(−(t+1)/12).
func TestTraditionalSettlementDiscounting(t *testing.T) {
	b := wlBasis(t)
	b.DiscountRate = 0.045
	e := treatyEngine(t, b, ProductWholeLife, 36, modco("m", 0.5, scenarios.RateSource{Rate: 0.04}))
	r := project(t, e, wlPoint())
	f := r.Flows
	if want := math.Pow(1.045, -1.0/12); !relNear(f.DiscountEOM[0], want, 1e-15) || f.DiscountBOM[0] != 1 {
		t.Fatalf("month 1: discount factors %v at the start, %v at the end, want 1 and %v", f.DiscountBOM[0], f.DiscountEOM[0], want)
	}
	pv := 0.0
	for m := range f.InForce {
		if !relNear(f.DiscountBOM[m], math.Pow(1.045, -float64(m)/12), 1e-12) || !relNear(f.DiscountEOM[m], math.Pow(1.045, -float64(m+1)/12), 1e-12) ||
			!relNear(f.Discount[m], math.Pow(1.045, -(float64(m)+0.5)/12), 1e-12) {
			t.Fatalf("month %d: discount factors %v, %v, %v", m+1, f.DiscountBOM[m], f.Discount[m], f.DiscountEOM[m])
		}
		pv += f.Ceded[0].ModcoAdjustment[m] * math.Pow(1.045, -float64(m+1)/12)
	}
	if !relNear(r.Summary.PV.ModcoAdjustment, pv, 1e-12) || pv == 0 {
		t.Fatalf("PV modco adjustment %v, want %v", r.Summary.PV.ModcoAdjustment, pv)
	}
}

// SPEC_40c: a payout annuity's per-policy treaty amounts count the
// contracts in force, not the lives: a certain and temporary annuity whose
// annuitant has died, 10 contracts paid to the end of the certain period,
// 40% coinsured from the valuation date with a ceding commission of 100 per
// policy and a recapture fee of 50 per policy, gets 1,000 of commission and
// pays a fee of 500. Its discount factors are true month boundaries too.
func TestSPIATreatyCountsContracts(t *testing.T) {
	b := sexBasis(t, 0.05, 0.05)
	e, err := NewEngine(b, Config{Product: ProductSPIA, HorizonMonths: 120, ValuationDate: date(2026, 1, 31)})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	c := coinsurance("c", 0.4)
	c.Effective = &reinsurance.Effective{ValuationDate: true}
	c.InitialCedingCommission, c.RecaptureFee = 100, 50
	c.RecaptureDate = date(2027, 1, 15) // in projection month 11 (January 2027)
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{c}, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	mp := spia(AnnuityCertainTemporary, 10, 10)
	mp.DurationMonths, mp.Annuity.Status = 24, StatusDeceased
	r := project(t, e, mp)
	f, x := r.Flows, r.Flows.Ceded[0]
	if f.InForce[0] != 0 || f.CertainInForce[0] != 10 {
		t.Fatalf("lives %v, certain contracts %v in force: the test tests nothing", f.InForce[0], f.CertainInForce[0])
	}
	if x.CedingCommission[0] != 1000 {
		t.Fatalf("ceding commission %v, want 100 × 10 contracts", x.CedingCommission[0])
	}
	const L = 10 // the last ceded month
	if want := 0.4*f.Reserves[L] - 500; x.Share[L] == 0 || x.Share[L+1] != 0 || x.RecapturePayment[L] != want {
		t.Fatalf("recapture payment %v, want the ceded reserve less 50 × 10 contracts (%v)", x.RecapturePayment[L], want)
	}
	if f.DiscountBOM[1] != f.DiscountEOM[0] || f.DiscountEOM[0] >= f.Discount[0] || f.Discount[0] >= f.DiscountBOM[0] {
		t.Fatalf("month 1: discount factors %v, %v, %v", f.DiscountBOM[0], f.Discount[0], f.DiscountEOM[0])
	}
}
