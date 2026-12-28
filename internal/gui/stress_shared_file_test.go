package gui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A stress file two projections' sensitivities share, each for a portfolio
// of its own on the same assumptions file, is checked over both: a scale
// the other projection's run stops on is refused here, the file left as it
// was, never reported saved. A portfolio no sensitivity changes with the
// file still refuses nothing (ACT-187).
func TestStressSharedByAnotherProjection(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "testdata", "examples_legacy", "assets_coverage")
	if err := os.CopyFS(dir, os.DirFS("../../testdata/examples_legacy/assets_coverage")); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// The first portfolio's mortgage loans give a refinance term; the
	// second's, on the same portfolio assumptions, none.
	loans := read("assets/mortgage_assumptions.yaml")
	write("assets/other_mortgages.yaml", loans)
	write("assets/mortgage_assumptions.yaml", strings.TrimRight(loans, "\n")+"\n  refinance_term_years: 10\n")
	write("projection.yaml", strings.Replace(strings.Replace(read("projection.yaml"),
		"coverage_cmbs.yaml\n        assumptions: assets/structured_assumptions.yaml", "coverage_cmbs.yaml\n        assumptions: assets/cmbs_assumptions.yaml", 1),
		"\nasset_strategies:\n", `
  - name: second
    assumptions: assets/portfolio_assumptions.yaml
    classes:
      - name: Other mortgage loans
        type: cml
        file: assets/mortgages.csv
        layout: formats/assets/coverage_mortgages.yaml
        assumptions: assets/other_mortgages.yaml
        companions:
          - {file: assets/mortgage_penalties.csv, layout: formats/assets/coverage_mortgage_penalties.yaml}

asset_strategies:
`, 1))
	write("assets/cmbs_assumptions.yaml", read("assets/structured_assumptions.yaml")+"\nextension: {trigger: 0.01, share: 0.5, months: 24, refinance_term_years: 10}\n")
	const plain = "extends: assets/portfolio_assumptions.yaml\nformat_version: 3\n"
	write("up.yaml", plain)
	write("sensitivities.yaml", "sensitivities:\n  - name: up\n    portfolios: {coverage: up.yaml}\n")
	write("other_sensitivities.yaml", "sensitivities:\n  - name: other\n    portfolios: {second: up.yaml}\n")
	run := read("run.yaml")
	write("run.yaml", run+"sensitivities: sensitivities.yaml\n")
	write("other_run.yaml", strings.Replace(strings.Replace(run, "portfolios: [] ", "portfolios: [second] ", 1), "strategy: coverage_fixed", "strategy: none", 1))

	path := filepath.Join(dir, "up.yaml")
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	save := func() map[string]any {
		t.Helper()
		req := reqFrom(apiGetDoc(t, s, docPortfolioStress, path, ""), "")
		req.Overrides = []string{"extension.refinance_term_years"}
		req.Operators = map[string]fieldOp{"extension.refinance_term_years": {Op: "times", Operand: 1.2}}
		return apiSaveDoc(t, s, req)
	}

	// No sensitivity changes the second portfolio with the file.
	if out := save(); out["saved"] != true {
		t.Fatalf("a portfolio no sensitivity changes refuses the save: %v", out["errors"])
	}
	scaled := read("up.yaml")
	if !strings.Contains(scaled, "refinance_term_years: {times: 1.2}") {
		t.Fatalf("saved:\n%s", scaled)
	}

	// The other projection's sensitivity does: its run stops on that file.
	write("other_run.yaml", read("other_run.yaml")+"sensitivities: other_sensitivities.yaml\n")
	other := filepath.Join(dir, "other_run.yaml")
	rf, err := runner.LoadRunFile(other)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(other)
	o.Out = filepath.Join(root, "out")
	if err := runner.Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "refinance_term_years") {
		t.Fatalf("the other projection's run: %v", err)
	}
	write("up.yaml", plain)
	refused := func(want string) {
		t.Helper()
		out := save()
		if out["saved"] == true {
			t.Fatalf("reported saved, though the other projection's run stops on it:\n%s", read("up.yaml"))
		}
		if got := read("up.yaml"); got != plain {
			t.Errorf("refused, but the file changed:\n%s", got)
		}
		if got := strings.Join(uiTextsOf(out), "\n"); got != want {
			t.Errorf("the refusal reads\n%s\nwant\n%s", got, want)
		}
	}
	const words = "Portfolio second in projection other_run: asset class Other mortgage loans: other_mortgages.yaml: refinance term has no value to scale"
	refused(words)

	// Only the sensitivities a projection runs count (sensitivities_run): one
	// it leaves out is no reason to refuse, one it picks is.
	const list = "sensitivities:\n  - name: other\n    portfolios: {second: up.yaml}\n  - name: fin\n    financials: financials.yaml\n"
	write("other_sensitivities.yaml", list)
	otherRun := read("other_run.yaml")
	write("other_run.yaml", otherRun+"sensitivities_run: [fin]\n")
	if out := save(); out["saved"] != true {
		t.Errorf("refused for a sensitivity the other projection does not run: %v", out["errors"])
	}
	write("up.yaml", plain)
	write("other_run.yaml", otherRun+"sensitivities_run: [other]\n")
	refused(words)
	write("other_run.yaml", otherRun+"sensitivities_run: [fin]\n")

	// In the open projection every sensitivity on the file counts, run or
	// not: each is a page over it. The Base shown is over them all, and a
	// refusal says when its sensitivity is not run.
	openRun := read("run.yaml")
	const plainWords = "asset class Other mortgage loans: other_mortgages.yaml: refinance term has no value to scale"
	write("sensitivities.yaml", "sensitivities:\n  - name: up\n    portfolios: {coverage: up.yaml}\n  - name: both\n    portfolios: {second: up.yaml}\n")
	refused("Portfolio second: " + plainWords)
	write("run.yaml", openRun+"sensitivities_run: [up]\n")
	refused("Portfolio second (sensitivity both, which is not in this projection's run list): " + plainWords)
	var classes []string
	d := apiGetDoc(t, s, docPortfolioStress, path, "")
	for _, c := range d.ByClass["extension.refinance_term_years"].ByClass {
		classes = append(classes, c.Class)
	}
	if want := []string{"Commercial mortgage loans", "CMBS tranches", "Other mortgage loans"}; !slices.Equal(classes, want) {
		t.Errorf("the Base is over %q, want %q", classes, want)
	}
	// Where another projection runs it over that portfolio, it is named.
	write("other_run.yaml", otherRun+"sensitivities_run: [other]\n")
	refused(words)
	write("other_run.yaml", otherRun+"sensitivities_run: [fin]\n")

	// A portfolio none of the open projection's changes refuses nothing,
	// though the one that names the file is not run.
	write("sensitivities.yaml", "sensitivities:\n  - name: up\n    portfolios: {coverage: up.yaml}\n  - name: fin\n    financials: financials.yaml\n")
	write("run.yaml", openRun+"sensitivities_run: [fin]\n")
	if out := save(); out["saved"] != true {
		t.Errorf("a portfolio the sensitivity does not change refuses the save: %v", out["errors"])
	}

	// Named only by a sensitivity another projection does not run: no run
	// reads the file, so it refuses nothing.
	write("up.yaml", plain)
	write("sensitivities.yaml", "sensitivities:\n  - name: fin\n    financials: financials.yaml\n")
	if out := save(); out["saved"] != true {
		t.Errorf("refused for another projection's sensitivity that is not run: %v", out["errors"])
	}
}
