package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// XL2a item 2: a valuation whose US stat chapter gives the net premium
// reserve's interest rates and seed year reads the shipped 2017 CSO loaded
// ANB; one with none does not.
func TestReadsCSO2017LoadedANB(t *testing.T) {
	for _, c := range []struct {
		file, name string
		want       bool
	}{
		{"../../testdata/reporting/vm20/valuation.yaml", "v", true},
		{"../../testdata/reporting/us_stat_all_products/valuation.yaml", "v", true},
		{"../../testdata/reporting/us_stat/valuations/us_stat.yaml", "us_stat", false},
	} {
		s, err := reporting.LoadSetup(c.file, c.name)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if got := ReadsCSO2017LoadedANB(s); got != c.want {
			t.Errorf("%s: %v, want %v", c.file, got, c.want)
		}
	}
	if ReadsCSO2017LoadedANB(reporting.Setup{}) {
		t.Error("an empty setup reads the CSO")
	}
}
