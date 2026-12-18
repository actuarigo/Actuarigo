//go:build audit

package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditIFRS17MYGAPositiveMVAInvestmentComponent(t *testing.T) {
	a := projection.NewAggregate(1)
	a.InForce[0], a.Lapses[0] = 1, 1
	a.Surrenders[0] = 98
	a.AV = &projection.AVAggregate{
		AccountValueBOM:  []float64{100},
		DeathAV:          []float64{0},
		MaturityAV:       []float64{0},
		SurrenderAV:      []float64{100},
		SurrenderCharges: []float64{10},
	}
	fcf, err := IFRS17FCF(a, func(int, float64) float64 { return 1 }, IFRS17Basis{
		InvestmentComponent: "account_value",
		CoverageUnits:       "account_value",
		MaintenanceShare:    1,
		AcquisitionShare:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	// With 100 of account value, a 10 surrender charge and an 8 positive
	// market value adjustment, the payment is 98. The documented account
	// value default is the account value less surrender charges, capped at
	// what is paid: min(100 - 10, 98) = 90, leaving 8 of claims. Total
	// future cash flows are still 98. This checks the documented default,
	// not the Standard's choice of investment component for this contract.
	if fcf.InvestmentComponent != 90 || fcf.Claims != 8 || fcf.FCF() != 98 {
		t.Fatalf("investment component %.2f, claims %.2f, total %.2f; want 90.00, 8.00, 98.00", fcf.InvestmentComponent, fcf.Claims, fcf.FCF())
	}
}
