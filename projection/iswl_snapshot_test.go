package projection

import (
	"strings"
	"testing"
)

// A standard loan can be secured by the additions, but its collateral
// account still has to come entirely from the fund.
func TestISWLStandardLoanOpening(t *testing.T) {
	b := withLoans(iswlTestBasis(t, 0.002, 0.03, 0.02), []float64{0}, 0.9, 0.06, ptr(0.04))
	for _, c := range []struct {
		name       string
		debt       float64
		collateral *float64
		want       string
	}{
		{"explicit", 31000, ptr(30000), ""},
		{"default collateral above fund", 31000, nil, "loan_balance"},
		{"explicit collateral above fund", 31000, ptr(30001), "loan_collateral"},
		{"debt above both", 90000, ptr(30000), "paid-up additions"},
	} {
		t.Run(c.name, func(t *testing.T) {
			mp := iswlPoint(60, 30000)
			mp.ISWL.IncreasedFace = 50000
			mp.Loans.Balance, mp.Loans.Collateral = c.debt, c.collateral
			result, err := Project(mp, b, Config{Product: ProductISWL, HorizonMonths: 12})
			if c.want != "" {
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("got %v, want refusal mentioning %q", err, c.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := result.Flows.Loans.BalanceBOM[0]; got != mp.PolicyCount*c.debt {
				t.Fatalf("debt changed to %v", got)
			}
		})
	}
}
