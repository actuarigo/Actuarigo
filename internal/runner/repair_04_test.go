package runner

import (
	"fmt"
	"math"
	"testing"
)

func TestRepair04MonthlySumRestart(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, monthly := range []float64{-0.2, 0.005} {
			t.Run(fmt.Sprintf("%s/%v", product, monthly), func(t *testing.T) {
				annual := math.Pow(1+monthly, 12) - 1
				strategy := fmt.Sprintf("    - name: STRESS\n      method: monthly_sum\n      term_months: 12\n      index: {fixed_growth: %.17g}\n      monthly_cap_by_policy_year: [0.02]\n      option_budget_pct_by_policy_year: [0.01]\n", annual)
				pl, sh := repairIndexedFixture(t, product, strategy, nil)
				steps := repairRestart(t, pl, sh, 6, 18)
				for _, step := range steps[1:] {
					if len(step.Records) != 1 {
						t.Fatalf("lost/duplicated records: %d", len(step.Records))
					}
					mp := step.Records[0]
					want := 6 * monthly
					got := mp.FIA.ReturnsToDate[0]
					if got == nil {
						t.Fatal("missing monthly-sum history")
					}
					if math.Abs(*got-want) > 1e-12 {
						t.Fatalf("month%d history %v, want %v", step.Months, *got, want)
					}
					if monthly < 0 {
						for _, s := range step.Detail[0].Flows.FIA.Strategies {
							for _, r := range s.CreditedRate {
								if r != 0 {
									t.Fatalf("negative sum credited %v above zero floor", r)
								}
							}
						}
					}
				}
			})
		}
	}
}

func TestRepair04AverageRestart(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, growth := range []float64{-0.4, 0.08} {
			t.Run(fmt.Sprintf("%s/%v", product, growth), func(t *testing.T) {
				strategy := fmt.Sprintf("    - name: STRESS\n      method: cap\n      term_months: 12\n      index: {fixed_growth: %.17g, measure: monthly_average}\n      cap_by_policy_year: [0.5]\n      option_budget_pct_by_policy_year: [0.01]\n", growth)
				pl, sh := repairIndexedFixture(t, product, strategy, nil)
				steps := repairRestart(t, pl, sh, 6, 18)
				for _, step := range steps[1:] {
					if len(step.Records) != 1 {
						t.Fatalf("lost/duplicated records: %d", len(step.Records))
					}
					f := step.Records[0].FIA
					if len(f.AverageMonths) != 1 || f.AverageMonths[0] == nil || *f.AverageMonths[0] != 6 {
						t.Fatalf("month%d did not preserve six average observations: %+v", step.Months, f)
					}
				}
			})
		}
	}
}
