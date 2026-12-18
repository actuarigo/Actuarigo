package assets

import (
	"strings"
	"testing"
)

// A mortgage whose amortization ended on or before the valuation date while
// par is still outstanding is refused for its schedule, naming the dates and
// term, not blamed on its market_value; a loan that amortizes fully before
// its maturity, but after the valuation date, still loads.
func TestMortgageExhaustedSchedule(t *testing.T) {
	row := func(originated, amortization, matures int) func(string) string {
		return mortgageRow(map[string]string{
			"origination_date":    addMonths(poolVal, originated).Format("2006-01-02"),
			"amortization_months": itoa(amortization),
			"maturity_date":       addMonths(poolVal, matures).Format("2006-01-02"),
			"market_value":        "1300000",
		})
	}
	for _, tc := range []struct {
		name                       string
		originated, amort, matures int
		refused                    bool
	}{
		{"amortization ended before the valuation date", -72, 60, 48, true},
		{"amortization ends on the valuation date", -60, 60, 60, true},
		{"amortization ends after the valuation date", -24, 60, 96, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := parseMortgage(row(tc.originated, tc.amort, tc.matures), func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			b.HasDefault = true
			err = b.calibrate(poolVal, flatCurve{r: 0.06})
			if !tc.refused {
				if err != nil && strings.Contains(err.Error(), "amortization_months") {
					t.Fatalf("a schedule that amortizes after the valuation date was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("a schedule already fully amortized with par outstanding loaded")
			}
			for _, w := range []string{"amortization_months", "origination_date", "maturity_date"} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not name %s", err, w)
				}
			}
			if strings.Contains(err.Error(), "reproduces market_value") {
				t.Errorf("error %q blames the market value", err)
			}
		})
	}
}
