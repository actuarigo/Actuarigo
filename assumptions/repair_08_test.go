package assumptions

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepair08EffectiveFixedCeiling(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		text := renewalFixture(t, "liability_assumptions_"+product+".yaml")
		td, _ := filepath.Abs("../testdata")
		for _, f := range []string{"ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv"} {
			text = strings.ReplaceAll(text, " "+f, " "+filepath.Join(td, f))
		}
		for _, c := range []struct {
			name    string
			floor   float64
			ceiling string
			fail    bool
		}{
			{"default conflict", 0.25, "", true}, {"default equal", 0.2, "", false}, {"default below", 0.1, "", false},
			{"explicit below", 0.25, "0.24", true}, {"explicit equal", 0.25, "0.25", false}, {"explicit above", 0.25, "0.30", false},
			{"negative", -0.02, "", false},
		} {
			t.Run(product+"/"+c.name, func(t *testing.T) {
				strategy := fmt.Sprintf("    - name: HIGH\n      method: fixed\n      declared_rate_by_policy_year: [0.30]\n      floor: %.17g\n", c.floor)
				if c.ceiling != "" {
					strategy += "      ceiling: " + c.ceiling + "\n"
				}
				_, err := loadWithStrategy(t, text, strategy)
				if c.fail {
					if err == nil || !strings.Contains(err.Error(), "ceiling") || !strings.Contains(err.Error(), "floor") {
						t.Fatalf("want effective floor/ceiling error, got %v", err)
					}
					if c.ceiling == "" && !strings.Contains(err.Error(), "default") {
						t.Fatalf("missing default-ceiling context: %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
