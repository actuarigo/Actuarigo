package compile

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestIFRS17DeathInvestmentComponentNetOfCharge works the investment
// component at death by hand over two months, undiscounted, from the run's
// cash value at death (each contract's own: projection's
// TestDeathCashValueByHand works that total).
//
// Month 1, a mixed group. Type A, past its charge period: 1 death paying
// 50,000 on an account value of 20,000 (a surrender would pay 20,000), and
// 1 surrender paid 20,000. Type B, at a 25% charge: 3 surrenders of 10,000
// each, charged 2,500 each and paid 7,500 each (22,500). Surrenders paid
// 20,000 + 22,500 = 42,500, all investment component. The death's
// investment component is A's own min(50,000, 20,000) = 20,000, not the
// group's charge share 7,500 / 50,000 = 0.15 applied to it (17,000).
// Month 2, no surrenders: 1 death paying 10,000 on an account value of
// 6,000 under a surrender charge of 2,000, so a surrender would pay 4,000:
// 4,000 is investment component, 6,000 a claim.
//
// Investment component 42,500 + 20,000 + 4,000 = 66,500; claims
// (50,000 + 42,500 + 10,000) − 66,500 = 36,000; total 102,500.
func TestIFRS17DeathInvestmentComponentNetOfCharge(t *testing.T) {
	a := projection.NewAggregate(2)
	a.InForce[0], a.InForce[1] = 100, 90
	a.Deaths[0], a.Deaths[1] = 1, 1
	a.Lapses[0] = 4
	a.DeathBenefits[0], a.DeathBenefits[1] = 50000, 10000
	a.Surrenders[0] = 42500
	a.AV = &projection.AVAggregate{
		AccountValueBOM: []float64{500000, 450000},
		DeathAV:         []float64{20000, 6000}, SurrenderAV: []float64{50000, 0},
		SurrenderCharges: []float64{7500, 0}, MaturityAV: []float64{0, 0},
	}
	a.DeathCash = &projection.DeathCashAggregate{DeathCashValue: []float64{20000, 4000}, SurrenderMVAGains: []float64{0, 0}}
	got, err := IFRS17FCF(a, func(_ int, _ float64) float64 { return 1 }, IFRS17Basis{
		MaintenanceShare: 1, AcquisitionShare: 1, InvestmentComponent: "account_value",
	})
	if err != nil {
		t.Fatal(err)
	}
	near := func(x, want float64) bool { return math.Abs(x-want) < 1e-9 }
	if !near(got.InvestmentComponent, 66500) || !near(got.Claims, 36000) || !near(got.FCF(), 102500) {
		t.Errorf("investment component %.2f, claims %.2f, total %.2f; want 66,500.00, 36,000.00 and 102,500.00",
			got.InvestmentComponent, got.Claims, got.FCF())
	}
	// An account value aggregate whose run did not total the cash value at
	// death is refused, not split as if none of the death were repayable.
	a.DeathCash = nil
	if _, err := IFRS17FCF(a, func(_ int, _ float64) float64 { return 1 }, IFRS17Basis{InvestmentComponent: "account_value"}); err == nil {
		t.Error("an account value aggregate without the cash value at death was split")
	}
}
