package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// IUL overview §3 places the loan step and exiting benefits at the cash flow
// timing, and §3.6 says a policy leaving repays its balance. The annual
// mortality 0.12 gives monthly deaths 1-0.88^(1/12) on one policy. A 4,200
// balance at 6.4% annual effective accrues to 4,200*1.064^(0.5/12) at
// mid-month. With no surrender and a fully covered death benefit, multiply
// that balance by monthly deaths to get the amount recovered on the exit.
func TestRecalculationIULLoanExitAccruesToCashFlowTiming(t *testing.T) {
	b := iulFromUL(withLoans(ulTestBasis(t, 0.12, 0), nil, 0, 0.064, nil), fixedStrategy("FIX", 0))
	b.PolicyLoans.Type = assumptions.LoanParticipating
	mp := ulPoint(30, 18000)
	mp.PolicyCount = 1
	mp.ModalPremium = 0
	mp.Loans = LoanTerms{Balance: 4200}
	mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{18000}}
	r := projectIUL(t, mp, b, 1)
	want := (1 - math.Pow(0.88, 1.0/12)) * 4200 * math.Pow(1.064, 0.5/12)
	if got := r.Flows.Loans.Netting[0]; math.Abs(got-want) > 0.01 {
		t.Fatalf("month 1 loan netting %.9f, want %.9f", got, want)
	}
}

// The monthiversary still determines loan eligibility and collateral. Only
// the leavers' interest, netting and any resulting write-off move with the
// exit time. Exercise two months so the same interest cannot be carried again.
func TestAVLoanSettlementTiming(t *testing.T) {
	for _, product := range []string{ProductUL, ProductIUL, ProductISWL} {
		t.Run(product, func(t *testing.T) {
			mp := ulPoint(60, 18000)
			b := withLoans(ulTestBasis(t, 0.12, 0.24), []float64{0.05}, 0.9, 0.064, ptr(0.04))
			switch product {
			case ProductIUL:
				b = iulFromUL(b, fixedStrategy("FIX", 0.04))
				mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{18000}}
			case ProductISWL:
				b = withLoans(iswlTestBasis(t, 0.12, 0.24, 0.04), []float64{0.05}, 0.9, 0.064, ptr(0.04))
				mp = iswlPoint(60, 18000)
			}
			mp.PolicyCount, mp.ModalPremium, mp.Loans.Balance = 1, 0, 4200
			var base *LoanFlows
			for _, tau := range []float64{0, 0.5, 1} {
				r, err := Project(mp, b, Config{Product: product, HorizonMonths: 2, CashFlowTiming: &tau})
				if err != nil {
					t.Fatal(err)
				}
				f, l := &r.Flows, r.Flows.Loans
				if base == nil {
					base = l
				}
				checkLoanRollForward(t, l)
				for m := range 2 {
					lives := f.InForce[m]
					leaving := f.Deaths[m] + f.Lapses[m]
					staying := lives - leaving
					start := (l.BalanceBOM[m] + l.NewLoans[m]) / lives
					exit := start * math.Pow(1.064, tau/12)
					end := start * math.Pow(1.064, 1.0/12)
					if !(f.Deaths[m] > 0 && f.Lapses[m] > 0 && l.NewLoans[m] > 0) || l.WriteOff[m] != 0 {
						t.Fatalf("timing %g month %d: expected covered deaths and surrenders, with a new loan", tau, m+1)
					}
					for _, c := range []struct {
						name      string
						got, want float64
					}{
						{"loan netting", l.Netting[m], leaving * exit},
						{"interest", l.InterestAccrued[m], leaving*(exit-start) + staying*(end-start)},
						{"survivor balance", l.BalanceEOM[m], staying * end},
						{"new loans", l.NewLoans[m], base.NewLoans[m]},
						{"collateral", l.CollateralValue[m], base.CollateralValue[m]},
						{"opening debt", l.BalanceBOM[m], base.BalanceBOM[m]},
					} {
						if !near(c.got, c.want, 1e-9) {
							t.Errorf("timing %g month %d %s: got %.12g, want %.12g", tau, m+1, c.name, c.got, c.want)
						}
					}
				}
			}
		})
	}
}

func TestAVLoanSettlementMaturityAndWriteOff(t *testing.T) {
	mp := ulPoint(11, 18000)
	mp.PolicyCount, mp.ModalPremium, mp.Loans.Balance = 1, 0, 17500
	b := participating(withLoans(ulTestBasis(t, 0.12, 0.24), nil, 0, 0.064, nil))
	b.UniversalLife.MaturityAge = assumptions.Flat(46.0)
	mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{18000}}
	f := projectIUL(t, mp, iulFromUL(b, fixedStrategy("FIX", 0.04)), 1).Flows
	l := f.Loans
	exit := 17500 * math.Pow(1.064, DefaultCashFlowTiming/12)
	d, s, m := f.Deaths[0], f.Lapses[0], f.MaturityCount[0]
	if !(d > 0 && s > 0 && m > 0 && f.DeathBenefit[0] > exit && f.Maturities[0]/m > exit && f.CashValue[0] < exit) {
		t.Fatalf("test needs covered death and maturity and a capped surrender: death (%g, %g), maturity (%g, %g), surrender (%g, %g), balance %g",
			d, f.DeathBenefit[0], m, f.Maturities[0], s, f.CashValue[0], exit)
	}
	if want := (d+m)*exit + s*f.CashValue[0]; !near(l.Netting[0], want, 1e-9) {
		t.Errorf("netting %.12g, want %.12g", l.Netting[0], want)
	}
	if want := s * (exit - f.CashValue[0]); !near(l.WriteOff[0], want, 1e-9) {
		t.Errorf("write-off %.12g, want %.12g", l.WriteOff[0], want)
	}
	if !near(l.InterestAccrued[0], exit-17500, 1e-9) || l.BalanceEOM[0] != 0 {
		t.Errorf("all policies left: interest %.12g, want %.12g, ending balance %.12g", l.InterestAccrued[0], exit-17500, l.BalanceEOM[0])
	}
	checkLoanRollForward(t, l)
}

func BenchmarkAVLoanExitSettlement(b *testing.B) {
	// A 4,200 loan grows by 1% per half-month: 4,242 at exit and
	// 4,284.42 at month-end. One of eight policies leaves, so per initial
	// policy the settlement is 4,242 / 8 = 530.25, and charged interest
	// is (42 + 7 × 84.42) / 8 = 79.1175.
	loan := NoRepaymentLoans{
		charged:   []float64{math.Pow(1.01, 24) - 1},
		available: func(_ int, av float64) float64 { return av },
	}
	var l loanStep
	f := AccountValueFlows{
		LoanBalanceBOM: make([]float64, 1), NewLoans: make([]float64, 1), LoanRepayments: make([]float64, 1),
		OverloanLapses: make([]float64, 1), LoanNetting: make([]float64, 1), LoanInterestCharged: make([]float64, 1),
		LoanInterestCredited: make([]float64, 1), LoanBalance: make([]float64, 1),
	}
	for b.Loop() {
		l.start(&loan, nil, -1, 0, 0.5, 4200)
		l.month(0, 18000, 18000, nil, nil)
		l.write(&f, 0, 0, 1, 0.875, 0)
	}
	if !near(f.LoanNetting[0], 530.25, 1e-9) || !near(f.LoanInterestCharged[0], 79.1175, 1e-9) {
		b.Fatalf("settlement %g, charged interest %g", f.LoanNetting[0], f.LoanInterestCharged[0])
	}
}
