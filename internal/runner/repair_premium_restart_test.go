package runner

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestRepairTraditionalPremiumHistoryReadRestart(t *testing.T) {
	for _, tc := range []struct {
		name, product, mode      string
		premium, prior, interest float64
		before                   bool
		rolls                    [2]int
	}{
		{"term-rider", "term", "annual", 500, 500, 0, false, [2]int{12, 24}},
		{"term-combined", "term", "annual", 500, 500, 0, true, [2]int{12, 24}},
		{"term-interest", "term", "annual", 500, 500, .12, true, [2]int{12, 24}},
		{"wl-before", "whole_life", "annual", 100, 100, 0, true, [2]int{1, 13}},
		{"wl-monthly", "whole_life", "monthly", 100, 1200, 0, true, [2]int{1, 13}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			td, err := filepath.Abs("../../testdata")
			if err != nil {
				t.Fatal(err)
			}
			write := func(name, text string) string {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				return path
			}
			timing := "after_premium"
			if tc.before {
				timing = "before_premium"
			}
			limit := ""
			if tc.product == "whole_life" {
				limit = "limited_death_benefit: {periods: [{to_month: 240, face_share: 0, premiums_multiple: 1}]}\n"
			}
			basis := write("basis.yaml", fmt.Sprintf(`format_version: 2
extends: %q
lapse:
  rates_by_policy_year: [0.12]
  on_due_date: %s
riders:
  - {name: RIDER, kind: term, term_years: 20, premium_pct_of_base_premium: 0.2}
%s`, filepath.Join(td, "liability_assumptions_term.yaml"), timing, limit))
			cover := ""
			if tc.product == "term" {
				cover = "  coverage_years: {value: 20}\n"
			}
			rop := ""
			if tc.product == "term" {
				rop = fmt.Sprintf("  rop: {value: Y}\n  rop_years: {value: 20}\n  rop_interest: {value: %g}\n", tc.interest)
			}
			layout := write("layout.yaml", fmt.Sprintf(`name: premium-history
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {value: M}
  issue_age: {value: 40}
  issue_date: {value: "2005-01-01"}
  face: {value: 1000}
  policy_count: {value: 100}
  premium_mode: {value: %s}
  pay_years: {value: 20}
  modal_premium: {value: %g}
  premiums_paid: {column: premiums_paid}
  riders: {value: "RIDER=1000"}
%s%s`, tc.mode, tc.premium, rop, cover))
			inforce := write("inforce.csv", fmt.Sprintf("id,premiums_paid\nHISTORY,%g\n", tc.prior))
			proj := write("projection.yaml", fmt.Sprintf(`valuation_date: 2005-12-31
horizon_years: 20
time_step: monthly
lines_of_business:
  - name: history
    product: %s
    inforce: %s
    inforce_layout: %s
    assumptions: %s
`, tc.product, inforce, layout, basis))
			sh, lines, err := load(Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}, newRunInputs())
			if err != nil {
				t.Fatal(err)
			}
			pl, err := prepareLine(lines[0], sh)
			if err != nil {
				t.Fatal(err)
			}
			steps := repairRestart(t, pl, sh, tc.rolls[0], tc.rolls[1])
			for _, step := range steps[1:] {
				if len(step.Records) != 1 {
					t.Fatalf("records after roll: %d", len(step.Records))
				}
				n := (step.Months + 11) / 12
				if tc.mode == "monthly" {
					n = step.Months
				}
				want := tc.prior + tc.premium*float64(n)
				paid := step.Records[0].PremiumsPaid
				if paid == nil || math.Abs(*paid-want) > 1e-8 {
					t.Fatalf("roll%d history %v want %g", step.Months, paid, want)
				}
			}
		})
	}
}
