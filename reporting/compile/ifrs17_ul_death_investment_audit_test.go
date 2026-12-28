package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditIFRS17UniversalLifeDeathInvestmentComponent(t *testing.T) {
	a := projection.NewAggregate(1)
	a.InForce[0], a.Deaths[0], a.Lapses[0] = 100, 1, 1
	a.DeathBenefits[0], a.Surrenders[0] = 10000, 4000
	a.AV = &projection.AVAggregate{
		AccountValueBOM: []float64{600000},
		DeathAV:         []float64{6000}, SurrenderAV: []float64{6000},
		SurrenderCharges: []float64{2000}, MaturityAV: []float64{0},
	}
	// The run's cash value at death: the one death would have been paid
	// 6,000 − 2,000 = 4,000 on surrender, below its 10,000 death benefit.
	a.DeathCash = &projection.DeathCashAggregate{DeathCashValue: []float64{4000}, SurrenderMVAGains: []float64{0}}
	got, err := IFRS17FCF(a, func(_ int, _ float64) float64 { return 1 }, IFRS17Basis{
		MaintenanceShare: 1, AcquisitionShare: 1, InvestmentComponent: "account_value",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Both policies are identical. Leaving voluntarily pays 6,000 less
	// a surrender charge of 2,000; death pays a level benefit of 10,000.
	// The common repayment under IFRS 17 Appendix A is 4,000 on either
	// exit (8,000 in total), leaving 6,000 of insurance claims.
	if got.InvestmentComponent != 8000 || got.Claims != 6000 || got.FCF() != 14000 {
		t.Errorf("investment component %.2f, insurance claims %.2f, total %.2f; want 8,000.00, 6,000.00 and 14,000.00",
			got.InvestmentComponent, got.Claims, got.FCF())
	}
}
