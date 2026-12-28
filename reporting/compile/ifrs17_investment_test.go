package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestIFRS17ContingentSurrenderDividend(t *testing.T) {
	// Of 800 in terminal dividends, 300 is already in death benefits.
	// Of the remaining 500, 200 is paid at the horizon.
	a := projection.NewAggregate(1)
	a.Surrenders[0], a.DeathBenefits[0] = 2500, 1300
	a.Horizon.Paid, a.Horizon.ContingentDividend = 1200, 200
	a.Par = &projection.ParAggregate{
		DividendsCash:                []float64{0},
		TerminalDividends:            []float64{800},
		ContingentSurrenderDividends: []float64{500},
	}
	discount := func(_ int, tau float64) float64 {
		if tau == 1 {
			return .5
		}
		return 1
	}
	v, err := ifrs17FCFFor(a, discount, IFRS17Basis{InvestmentComponent: "cash_value"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if v.Claims != 1700 || v.InvestmentComponent != 1500 || v.Outflows() != 3200 {
		t.Fatalf("claims %v, investment %v, outflows %v", v.Claims, v.InvestmentComponent, v.Outflows())
	}
	if v.Paths[IFRS17Claims][0] != 1800 || v.Paths[IFRS17InvestmentComponent][0] != 2000 {
		t.Fatalf("undiscounted paths %v", v.Paths)
	}
}
