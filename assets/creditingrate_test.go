package assets

import "testing"

// result is a two-month Result: one bond (book value 1000, no accrued
// interest) and cash at the start of each month, and the month's flows.
func creditingResult(cash0, cash1 float64) *Result {
	return &Result{
		OpeningBookValue: 1000, OpeningCash: cash0,
		BookValue: []float64{1000, 1000}, AccruedInterest: []float64{0, 0}, Cash: []float64{cash1, cash1},
		InterestIncome: []float64{5, 5}, Amortization: []float64{0, 0}, InvestmentExpenses: []float64{0.1, 0.1},
		DefaultLosses: []float64{0.2, 0.2}, CashInterest: []float64{0, 0}, BorrowingCost: []float64{0, 0},
		TransactionCosts: []float64{0, 0}, RecognisedGains: []float64{0, 0}, NetInvestmentIncome: []float64{4.7, 4.7},
	}
}

// A one-bond pool with no trading: net = (coupon − expenses − defaults) /
// base, gross = coupon / base. A forced sale at a loss: net falls by loss /
// base in that month, gross does not move. Idle cash that earns nothing
// dilutes both; negative cash is not in the base.
func TestCreditingRateDefinition(t *testing.T) {
	r := creditingResult(0, 0)
	if net, ok := r.CreditingRate(0, false); !ok || !near(net, (5-0.1-0.2)/1000, 1e-15) {
		t.Errorf("net %v, want %v", net, (5-0.1-0.2)/1000)
	}
	if gross, _ := r.CreditingRate(0, true); !near(gross, 5.0/1000, 1e-15) {
		t.Errorf("gross %v, want %v", gross, 5.0/1000)
	}

	sold := creditingResult(0, 0)
	sold.RecognisedGains[1] = -3 // a sale at a loss of 3 in month 2
	sold.TransactionCosts[1] = 0
	n0, _ := r.CreditingRate(1, false)
	n1, _ := sold.CreditingRate(1, false)
	if !near(n0-n1, 3.0/1000, 1e-15) {
		t.Errorf("the loss moves the net rate by %v, want %v", n0-n1, 3.0/1000)
	}
	g0, _ := r.CreditingRate(1, true)
	g1, _ := sold.CreditingRate(1, true)
	if g0 != g1 {
		t.Errorf("the loss moves the gross rate: %v to %v", g0, g1)
	}

	idle := creditingResult(250, 250) // cash earning nothing (CashEarns false)
	if net, _ := idle.CreditingRate(0, false); !near(net, 4.7/1250, 1e-15) {
		t.Errorf("idle cash: net %v, want %v", net, 4.7/1250)
	}
	if gross, _ := idle.CreditingRate(1, true); !near(gross, 5.0/1250, 1e-15) {
		t.Errorf("idle cash: gross %v, want %v", gross, 5.0/1250)
	}

	owing := creditingResult(-400, -400)
	owing.BorrowingCost = []float64{2, 2}
	owing.CashInterest = []float64{0, 0}
	if b := owing.CreditingBase(0); b != 1000 {
		t.Errorf("negative cash: base %v, want the bonds' 1000", b)
	}
	if gross, _ := owing.CreditingRate(0, true); !near(gross, 3.0/1000, 1e-15) {
		t.Errorf("negative cash: gross %v, want (5 − 2 borrowing) / 1000", gross)
	}

	empty := &Result{OpeningCash: -5, Cash: []float64{0}, BookValue: []float64{0}, AccruedInterest: []float64{0},
		NetInvestmentIncome: []float64{0}, RecognisedGains: []float64{0}}
	if _, ok := empty.CreditingRate(0, false); ok {
		t.Error("a base ≤ 0 reports a rate")
	}
}
