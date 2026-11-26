package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// The engine's refusals of a sales plan, in the page's words: each rule
// matches the engine's message as written (a plan checked by
// runner.CheckPlanText), and no engine key is left.
func TestPlanWords(t *testing.T) {
	mix := "mix:\n  every_policy: {premium_mode: single, pay_years: 1, modal_premium: 50000}\n"
	one := "issues: [{from: 2026-02, to: 2026-12, policies_per_month: 10}]\n"
	cases := map[string]string{
		"The sex split adds up to 90%, not 100%.":                                      one + mix + "  splits:\n    sex: {M: 0.5, F: 0.4}\n    issue_age: {60: 1}\n",
		"The issue age bands 60-64 and 62-66 overlap.":                                 one + mix + "  splits:\n    sex: {M: 1}\n    issue_age: {60-64: 0.5, 62-66: 0.5}\n",
		"Sales periods 1 and 2 overlap: each month is in one period.":                  "issues: [{from: 2026-02, to: 2026-06, policies_per_month: 1}, {from: 2026-06, to: 2026-08, policies_per_month: 1}]\n" + mix,
		"Sales period 1 ends before it starts.":                                        "issues: [{from: 2026-05, to: 2026-04, policies_per_month: 1}]\n" + mix,
		"Sales period 1: its first month, 2026-02-01, is not a month such as 2027-01.": "issues: [{from: 2026-02-01, to: 2026-04, policies_per_month: 1}]\n" + mix,
		"The 12 months' shares add up to 120%, not 100%.":                              one + "seasonality: [0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1]\n" + mix,
		"Sales period 1: the amount is below 0.":                                       "issues: [{from: 2026-02, to: 2026-04, policies_per_year: -5}]\n" + mix,
	}
	for want, plan := range cases {
		_, err := runner.CheckPlanText("/tmp/m/sales_x.yaml", []byte(plan), nil, nil, projection.ProductFDA, nil, nil)
		if err == nil {
			t.Errorf("%q: the plan loads", want)
			continue
		}
		got := planWords(splitErr(err))
		if !strings.Contains(strings.Join(got, "\n"), want) {
			t.Errorf("want %q, got %q (engine: %v)", want, got, err)
		}
		for _, g := range got {
			for _, key := range []string{"mix.", "issues[", "seasonality", "shares add up to 0", ".yaml"} {
				if strings.Contains(g, key) {
					t.Errorf("%q names the engine's %q", g, key)
				}
			}
		}
	}
}
