package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// SPEC_F2g (assump-01): a whole life policy issued in projection month 24
// with a tenor loan rate (the 5y rate + 0.02, wl_loans_variable.yaml)
// charges projection month 24's rate from its first month. The scenario
// file's 5y rate is 5% in months 0-23 and 3% from month 24 (every scenario),
// so the charged rate is 0.07 before the step and 0.05 from it:
//
//	issued in month 24: 0.03 + 0.02 = 0.05 in its first month;
//	issued in month 23: 0.05 + 0.02 = 0.07 in its first month, 0.05 in its second.
func TestNewIssueLoanRateFromIssueMonth(t *testing.T) {
	const months, step = 120, 24
	b, mps := nbLoad(t, "wl_loans_variable.yaml", "actuarigo_loans.yaml", "modelpoints_wl_loans.csv", ProductWholeLife)
	f := shiftTemplate(t)
	k5 := -1
	for k, tn := range f.Tenors {
		if tn.Label == "5y" {
			k5 = k
		}
	}
	if k5 < 0 {
		t.Fatal("no 5y tenor in the scenario file")
	}
	f.Scenarios = append([]scenarios.Scenario(nil), f.Scenarios...)
	for i, s := range f.Scenarios {
		rows := make([][]float64, months)
		for m := range rows {
			rows[m] = append([]float64(nil), s.Rates[min(m, len(s.Rates)-1)]...)
			rows[m][k5] = 0.05
			if m >= step {
				rows[m][k5] = 0.03
			}
		}
		f.Scenarios[i].Rates = rows
	}
	pl := *b.PolicyLoans
	pl.InterestRates = f
	b.PolicyLoans = &pl

	e := nbEngine(t, b, ProductWholeLife, nbValuation, months)
	mp := mps[0]
	mp.DurationMonths = 0
	mp.Loans.Balance, mp.Loans.Rate = 0, nil
	charged := func(m int) []float64 {
		t.Helper()
		sub := e.from(m)
		pb, err := sub.basis.For(mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		r, err := sub.chargedRates(&mp, pb.PolicyLoans)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	const eps = 1e-12
	near := func(got, want float64) bool { return got-want < eps && want-got < eps }
	if r := charged(step); !near(r[0], 0.05) {
		t.Errorf("issued in month %d: first month charged rate %v, want 0.05 (month 0's would be 0.07)", step, r[0])
	}
	if r := charged(step - 1); !near(r[0], 0.07) || !near(r[1], 0.05) {
		t.Errorf("issued in month %d: charged rates %v, %v in its first two months, want 0.07, 0.05", step-1, r[0], r[1])
	}
}
