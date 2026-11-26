package assumptions

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRepair06LoadPricingDomain(t *testing.T) {
	for _, product := range []string{"liability_assumptions_fia.yaml", "liability_assumptions_iul.yaml"} {
		text := renewalFixture(t, product)
		// The IUL fixture also reads life-specific files.
		td, _ := filepath.Abs("../testdata")
		for _, f := range []string{"ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv"} {
			text = strings.ReplaceAll(text, " "+f, " "+filepath.Join(td, f))
		}
		for _, rate := range []string{"-1.1", "-1", ".nan", ".inf"} {
			strategy := strings.Replace(renewalCap, "risk_free: {tenor: 5y}", "risk_free: {rate: "+rate+"}", 1)
			_, err := loadWithStrategy(t, text, strategy)
			if err == nil || !strings.Contains(err.Error(), "risk_free") {
				t.Errorf("%s rate %s: want pricing-rate rejection, got %v", product, rate, err)
			}
		}
	}
}
