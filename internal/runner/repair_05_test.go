package runner

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repairRenewalStrategy(method, solve string, budget float64) string {
	parts := ""
	switch method {
	case "cap":
		parts = "      cap_by_policy_year: [0.05]\n"
	case "participation":
		parts = "      participation: 0.5\n      cap_by_policy_year: [0.12]\n"
	case "spread":
		parts = "      spread: 0.02\n"
	}
	s := "    - name: STRESS\n      method: " + method + "\n      term_months: 12\n      index: {fixed_growth: 0.12}\n" + parts + fmt.Sprintf("      option_budget_pct_by_policy_year: [%.17g]\n", budget)
	if solve != "" {
		guarantee := "0"
		if solve == "spread" {
			guarantee = "0.5"
		}
		s += "      renewal:\n        solve: " + solve + "\n        guaranteed: " + guarantee + "\n        budget: specified\n        pricing: {volatility: 0.17, risk_free: {rate: 0.0375}}\n"
	}
	return s
}

func TestRepair05SolvedRenewalRestart(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, method := range []string{"cap", "participation", "spread"} {
			for _, explicit := range []bool{false, true} {
				for _, rolls := range [][]int{{6, 18, 30}, {12, 18, 24}} {
					t.Run(fmt.Sprintf("%s/%s/current%v/roll%v", product, method, explicit, rolls), func(t *testing.T) {
						current := ""
						if explicit {
							current = map[string]string{"cap": "0.09", "participation": "0.7", "spread": "0.04"}[method]
						}
						pl, sh := repairIndexedFixture(t, product, repairRenewalStrategy(method, method, 0.035), map[string]string{"strategy_current_rates": current})
						steps := repairRestart(t, pl, sh, rolls...)
						first := steps[0].Detail[0].Flows.FIA.Strategies[0]
						if method == "cap" && !explicit {
							if math.Abs(first.CreditedRate[11]-0.07840268835425379) > 1e-9 {
								t.Fatalf("reproduction credit%v, want0.07840268835425379", first.CreditedRate[11])
							}
						}
						for _, step := range steps[1:] {
							if len(step.Records) != 1 {
								t.Fatalf("lost/duplicated records%d", len(step.Records))
							}
							var cur *float64
							if rates := step.Records[0].FIA.CurrentRates; len(rates) > 0 {
								cur = rates[0]
							}
							if step.Months%12 == 0 {
								if cur != nil {
									t.Fatalf("renewal boundary carried prior/current term rate%v", *cur)
								}
								continue
							}
							want := first.Renewal.SolvedRate[step.Months/12*12]
							if explicit && step.Months < 12 {
								switch method {
								case "cap":
									want = 0.09
								case "participation":
									want = 0.7
								case "spread":
									want = 0.04
								}
							}
							if cur == nil || math.Abs(*cur-want) > 1e-12 {
								t.Fatalf("month%d lost effective solved%s: got%v want%.12g", step.Months, method, cur, want)
							}
						}
					})
				}
			}
		}
	}
}

func TestRepair05ZeroCapAndNoRenewalControls(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, solve := range []string{"cap", ""} {
			t.Run(product+"/"+solve, func(t *testing.T) {
				pl, sh := repairIndexedFixture(t, product, repairRenewalStrategy("cap", solve, 0), nil)
				steps := repairRestart(t, pl, sh, 6, 18)
				for _, step := range steps[1:] {
					var cur *float64
					if rates := step.Records[0].FIA.CurrentRates; len(rates) > 0 {
						cur = rates[0]
					}
					if solve == "cap" && (cur == nil || *cur != 0) {
						t.Fatalf("representable zero solvedcap missing:%v", cur)
					}
				}
			})
		}
		t.Run(product+"/monthly-cap", func(t *testing.T) {
			strategy := "    - name: STRESS\n      method: monthly_sum\n      term_months: 12\n      index: {fixed_growth: 0.8}\n      monthly_cap_by_policy_year: [0.02]\n      option_budget_pct_by_policy_year: [0.01]\n"
			pl, sh := repairIndexedFixture(t, product, strategy, map[string]string{"strategy_current_rates": "0.015"})
			steps := repairRestart(t, pl, sh, 6, 18)
			if math.Abs(steps[0].Detail[0].Flows.FIA.Strategies[0].CreditedRate[11]-0.18) > 1e-12 {
				t.Fatal("monthly-cap control does not bind at0.015 per month")
			}
		})
	}
}

func TestRepair05PriorTermAndAverageRestart(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, method := range []string{"cap", "participation", "spread"} {
			t.Run(product+"/average/"+method, func(t *testing.T) {
				strategy := strings.Replace(repairRenewalStrategy(method, method, 0.01), "fixed_growth: 0.12", "fixed_growth: 0.12, measure: monthly_average", 1)
				pl, sh := repairIndexedFixture(t, product, strategy, nil)
				repairRestart(t, pl, sh, 6, 18, 30)
			})
		}
		for _, explicit := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/prior/current%v", product, explicit), func(t *testing.T) {
				overrides := map[string]string{"issue_date": "2024-07-01", "strategy_term_returns_to_date": "0.02"}
				if explicit {
					overrides["strategy_current_rates"] = "0.09"
				}
				pl, sh := repairIndexedFixture(t, product, repairRenewalStrategy("cap", "cap", 0.035), overrides)
				steps := repairRestart(t, pl, sh, 3, 9, 15)
				var cur *float64
				if rates := steps[1].Records[0].FIA.CurrentRates; len(rates) > 0 {
					cur = rates[0]
				}
				if explicit && (cur == nil || *cur != 0.09) || !explicit && cur != nil {
					t.Fatalf("prior-term input override changed: %v", cur)
				}
			})
		}
	}
}

func TestRepair05UnsupportedSolvedSnapshot(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, c := range []struct{ name, strategy, solve string }{
			{"uncapped", repairRenewalStrategy("cap", "cap", 0.2), "cap"},
			{"cap on participation", strings.Replace(repairRenewalStrategy("participation", "participation", 0.035), "solve: participation", "solve: cap", 1), "cap"},
			{"participation on cap", strings.Replace(strings.Replace(repairRenewalStrategy("cap", "cap", 0.035), "solve: cap", "solve: participation", 1), "cap_by_policy_year: [0.05]", "cap_by_policy_year: [0.12]", 1), "participation"},
		} {
			for _, month := range []int{6, 18} {
				t.Run(fmt.Sprintf("%s/%s/%d", product, c.name, month), func(t *testing.T) {
					pl, sh := repairIndexedFixture(t, product, c.strategy, nil)
					dir := t.TempDir()
					err := writeRolledInforce(pl, sh, month, dir)
					if err == nil || !strings.Contains(err.Error(), "STRESS") || !strings.Contains(err.Error(), c.solve) || !strings.Contains(err.Error(), "strategy_current_rates") {
						t.Fatalf("want targeted solve/encoding refusal, got%v", err)
					}
					if _, err := os.Stat(filepath.Join(dir, pl.line.Name)); !os.IsNotExist(err) {
						t.Fatal("unsupported snapshot wrote misleading output")
					}
				})
			}
		}
	}
}
