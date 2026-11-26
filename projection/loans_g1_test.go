package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TestAuditNLoansNegativeWriteOff is the audit's repro for n-loans-01
// (SPEC_G1): an opening loan balance only (no new loans, as the loader
// allows), accelerated CI with and without a residual death benefit. No
// month's traditional loan write-off may go below 0; on arm64 the residual
// group's write-off came out as the rounding error of a fused product.
func TestAuditNLoansNegativeWriteOff(t *testing.T) {
	neg, cells := 0, 0
	negRes, negNo := 0, 0
	worst := 0.0
	for _, residual := range []bool{true, false} {
		for _, acc := range []float64{0.001, 0.01, 0.05, 0.2} {
			for _, bal := range []float64{1, 37.5, 120, 333.33, 499} {
				b := basisWithRiders(basisWith(flatTable(t, 0.02)), ciRider(t, "0.02", residual, false))
				b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
				b.DiscountRate = 0.05
				b = withLoans(b, []float64{0}, 0.9, 0.06, nil)
				e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 240})
				if err != nil {
					t.Fatal(err)
				}
				e.SetNonforfeitureBasis(offsetNF{})
				mp := multiPay()
				mp.PolicyCount, mp.DurationMonths = 100, 12
				mp.Loans.Balance = bal
				r := projectTrad(t, e, attach(mp, "CI", ptr(acc), nil))
				cells++
				for m, w := range r.Flows.Loans.WriteOff {
					if w < 0 {
						neg++
						if residual {
							negRes++
						} else {
							negNo++
						}
						if w < worst {
							worst = w
						}
						if neg <= 5 {
							t.Logf("residual=%v acc=%v bal=%v month %d write-off %v", residual, acc, bal, m+1, w)
						}
					}
				}
			}
		}
	}
	t.Logf("cells %d, negative write-off months %d (residual %d, no residual %d), worst %v\n", cells, neg, negRes, negNo, worst)
	if neg > 0 {
		t.Errorf("%d months with a negative write-off", neg)
	}
}
