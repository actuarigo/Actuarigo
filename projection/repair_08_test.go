package projection

import (
	"fmt"
	"math"
	"testing"
)

func TestRepair08FixedCeilingCredit(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, c := range []struct {
			floor, rate, want float64
			ceiling           string
		}{
			{0.25, 0.30, 0.30, "0.30"}, {0.25, 0.30, 0.25, "0.25"}, {0.20, 0.30, 0.20, ""}, {0.10, 0.30, 0.20, ""}, {-0.02, -0.015, -0.015, ""}, {-0.02, -0.03, -0.02, ""},
		} {
			t.Run(fmt.Sprintf("%s/%v/%v/%s", product, c.floor, c.rate, c.ceiling), func(t *testing.T) {
				strategy := fmt.Sprintf("    - name: RENEW\n      method: fixed\n      declared_rate_by_policy_year: [%.17g]\n      floor: %.17g\n", c.rate, c.floor)
				if c.ceiling != "" {
					strategy += "      ceiling: " + c.ceiling + "\n"
				}
				b := renewalBasis(t, product, 1, strategy)
				res, err := Project(renewalPoint(product, 12, nil), b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 18))
				if err != nil {
					t.Fatal(err)
				}
				for month, r := range res.Flows.FIA.Strategies[0].CreditedRate {
					if math.Abs(r-c.want) > 1e-14 || r < c.floor-1e-14 {
						t.Fatalf("month%d credited%v, floor%v want%v", month, r, c.floor, c.want)
					}
				}
			})
		}
	}
}
