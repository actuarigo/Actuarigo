//go:build audit

package financials

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditOpenFinding42LoanPresentationTaxNeutral(t *testing.T) {
	a := projection.NewAggregate(1)
	a.OpeningReserve, a.Reserves[0] = 1000, 1000
	z := func() []float64 { return []float64{0} }
	a.Loans = &projection.LoanAggregate{
		OpeningBalance: 100, BalanceBOM: []float64{100}, BalanceEOM: []float64{101},
		InterestAccrued: []float64{1}, NewLoans: z(), Netting: z(), WriteOff: z(),
		OverloanLapses: z(), CollateralValue: z(), CollateralInterest: z(),
		PaidUpConversion: z(), BalanceInReserve: z(), WriteOffInReserve: z(),
	}
	starts := []time.Time{time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}
	for _, tc := range []struct {
		name         string
		rate, factor float64
		want         float64
	}{
		{"untaxed", 0, .9281, 0},
		{"unit tax reserve factor", .21, 1, .21},
		{"nonunit tax reserve factor", .21, .9281, .21},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, presentation := range []string{LoansAsset, LoansLiabilityOffset} {
				c := &Config{InvestmentIncome: IncomeNIER, PolicyLoans: presentation, TaxRate: tc.rate, TaxReserveFactor: tc.factor}
				s, err := Build(projection.TotalGroup, a, starts, c, 0, .5)
				if err != nil {
					t.Fatal(err)
				}
				cb, err := c.taxFlow(a, starts, 1)
				if err != nil {
					t.Fatal(err)
				}
				stmt, portfolio := 0., 0.
				if tc.rate == 0 {
					if len(s.IncomeTax) != 0 || cb != nil {
						t.Fatal("untaxed control produced a cash tax")
					}
				} else {
					if len(s.IncomeTax) != 1 || cb == nil {
						t.Fatal("taxed case omitted statement tax or portfolio callback")
					}
					stmt = s.IncomeTax[0]
					portfolio = -cb(0, &assets.Result{NetInvestmentIncome: z(), RecognizedGains: z()})
				}
				t.Logf("%s: cash tax on statement %.9f and in portfolio callback %.9f, want %.9f for identical economics", presentation, stmt, portfolio, tc.want)
				if !near(stmt, tc.want, 1e-12) || !near(portfolio, tc.want, 1e-12) {
					t.Error("policy loan presentation changed cash tax")
				}
			}
		})
	}
}
