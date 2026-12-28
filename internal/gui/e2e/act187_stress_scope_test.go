//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A sensitivity on one portfolio is checked over that portfolio alone, as
// a run merges it (ACT-187, K21): a second portfolio on the same
// assumptions file, whose mortgage loans give no refinance term, neither
// refuses Scale and Add nor shows in the Base words. The saved scale runs
// as the value it works out to. Where a class of the portfolio itself
// gives no term, neither is offered.
func TestStressCheckedOnItsPortfolio(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage", `{name: "up", portfolios: ["coverage"]}`)
	file := filepath.Join(model, "sens", "coverage_up.yaml")
	mortgages, cmbs := filepath.Join("assets", "mortgage_assumptions.yaml"), filepath.Join("assets", "cmbs_assumptions.yaml")
	raw, _ := os.ReadFile(filepath.Join(model, mortgages))
	os.WriteFile(filepath.Join(model, "assets", "other_mortgages.yaml"), raw, 0o644) // no term
	e.edit(mortgages, "  months: 24\n", "  months: 24\n  refinance_term_years: 10\n")
	plain, _ := os.ReadFile(filepath.Join(model, "assets", "structured_assumptions.yaml"))
	e.edit("projection.yaml", "coverage_cmbs.yaml\n        assumptions: assets/structured_assumptions.yaml", "coverage_cmbs.yaml\n        assumptions: "+cmbs)
	os.WriteFile(filepath.Join(model, cmbs), append(slices.Clone(plain), []byte("\nextension: {trigger: 0.01, share: 0.5, months: 24, refinance_term_years: 10}\n")...), 0o644)
	csv, _ := os.ReadFile(filepath.Join(model, "assets", "mortgages.csv"))
	os.WriteFile(filepath.Join(model, "assets", "other_mortgages.csv"), []byte(strings.ReplaceAll(string(csv), "LOAN_", "OTHER_")), 0o644)
	e.edit("projection.yaml", "\nasset_strategies:\n", `
  - name: second
    assumptions: assets/portfolio_assumptions.yaml
    classes:
      - name: Other mortgage loans
        type: cml
        file: assets/other_mortgages.csv
        layout: formats/assets/coverage_mortgages.yaml
        assumptions: assets/other_mortgages.yaml
        companions:
          - {file: assets/other_penalties.csv, layout: formats/assets/coverage_mortgage_penalties.yaml}

asset_strategies:
`)
	pen, _ := os.ReadFile(filepath.Join(model, "assets", "mortgage_penalties.csv"))
	os.WriteFile(filepath.Join(model, "assets", "other_penalties.csv"), []byte(strings.ReplaceAll(string(pen), "LOAN_", "OTHER_")), 0o644)

	const term = "[id='field-extension.refinance_term_years']"
	open := func() {
		t.Helper()
		e.open("/sensitivities/all")
		e.openStress("up", "coverage", "class/cml/principal")
		e.wait(`!!document.querySelector("` + term + ` .num .src")`)
	}
	open()
	var title string
	e.js(`(document.querySelector("`+term+` .num [title]") || {}).title || ""`, &title)
	if strings.Contains(title, "Other mortgage loans") {
		t.Errorf("the Base words name a portfolio the sensitivity does not change: %q", title)
	}
	for _, c := range []struct{ op, x, want string }{{"add", "2", "refinance_term_years: {plus: 2}"}, {"scale", "1.2", "refinance_term_years: {times: 1.2}"}} {
		if got := e.menuOf(term); !slices.Contains(got, c.op) {
			t.Fatalf("the menu does not offer %s: %v", c.op, got)
		}
		e.sensPick(term, c.op)
		e.wait(`!!document.querySelector("` + term + ` input[data-operand=` + c.op + `]") || !!document.querySelector("dialog .dfoot .primary")`)
		e.js(`(() => { const b = document.querySelector("dialog .dfoot .primary"); if (b) b.click(); return true; })()`, nil)
		e.wait(`!!document.querySelector("` + term + ` input[data-operand=` + c.op + `]")`)
		e.typeIn(term+" input[data-operand]", c.x)
		var saved bool
		e.js(saveClick, &saved)
		if !saved {
			t.Fatalf("%s %s is not saved", c.op, c.x)
		}
		if got := sensKeys(t, file); !strings.Contains(got, "extension:|"+c.want) {
			t.Errorf("the file: %s", got)
		}
		open()
		var back string
		e.js(`(document.querySelector("`+term+` input[data-operand=`+c.op+`]") || {}).value || ""`, &back)
		if back != c.x {
			t.Errorf("%s reopens at %q", c.want, back)
		}
	}
	e.noErrors("a stress over one of two portfolios")

	// 10 × 1.2 runs as 12 typed, and not as the base.
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	runTo := func(name string) string {
		t.Helper()
		o := rf.Options(run)
		o.Out = filepath.Join(out, name)
		if err := runner.Run(context.Background(), o); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return filepath.Join(o.Out, "sensitivities", "up")
	}
	scaled := runTo("scaled")
	text, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(text), "{times: 1.2}", "12", 1)), 0o644)
	typed := runTo("typed")
	if d := act112SameOutputs(t, scaled, typed); d != "" {
		t.Errorf("10 × 1.2 does not run as 12:\n%s", d)
	}

	// The CMBS class of the portfolio gives no term: nothing to scale there.
	os.WriteFile(filepath.Join(model, cmbs), plain, 0o644)
	os.WriteFile(file, []byte("extends: ../assets/portfolio_assumptions.yaml\nformat_version: 3\n"), 0o644)
	open()
	if got := e.menuOf(term); slices.Contains(got, "scale") || slices.Contains(got, "add") || !slices.Contains(got, "value") {
		t.Errorf("a class with no term: the menu offers %v", got)
	}
}
