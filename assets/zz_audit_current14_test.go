//go:build audit

package assets

import "testing"

func TestAuditCurrent14MortgageNetDefaultAccounting(t *testing.T) {
	results := make([]*Result, 0, 2)
	for _, metrics := range []map[string]string{{"ltv": "0.50", "dscr": "2.00"}, {"ltv": "1.50", "dscr": "0.25"}} {
		b := prepaying(t, ioRow(metrics), nil, zeroCurve{})
		b.DefaultRate = 0.12
		c := &Config{ValuationDate: poolVal, Bonds: []Bond{*b}, Scenario: 1, ScaleTo: ScaleNone, DefaultMethod: DefaultParDecrement}
		r, err := Project(c, Options{ValuationDate: poolVal, Months: 12, Strategy: NoTrades{}, Unscaled: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("LTV=%g DSCR=%g month-1 default loss %.6f, continuing interest %.6f, book %.6f", b.Mortgage.LTV, b.Mortgage.DSCR, r.DefaultLosses[0], r.InterestIncome[0], r.BookValue[0])
		if r.DefaultLosses[0] <= 0 || r.InterestIncome[0] <= 0 {
			t.Fatal("expected net loss and continuing accrual")
		}
		results = append(results, r)
	}
	for i := range results[0].BookValue {
		if results[0].BookValue[i] != results[1].BookValue[i] || results[0].InterestIncome[i] != results[1].InterestIncome[i] || results[0].DefaultLosses[i] != results[1].DefaultLosses[i] {
			t.Fatal("risk labels unexpectedly affected projected default or accrual")
		}
	}
}
