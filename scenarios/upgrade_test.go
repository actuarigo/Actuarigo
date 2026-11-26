package scenarios

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeShapes(t *testing.T) {
	dir := t.TempDir()
	td, _ := filepath.Abs("../testdata")
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	proj := write("projection.yaml", "valuation_date: 2026-01-31  # kept\nhorizon_years: 5\ntime_step: monthly\n")
	basis := write("basis.yaml", `# a comment that stays
fixed_indexed_annuity:
  interest_scenarios: `+td+`/interest_scenarios_3.yaml   # gone
  index_scenarios: `+td+`/index_scenarios.yaml
  scenario: 2
  strategies:
    - name: A
      index:
        scenario: SP500
    - {name: B, index: {scenario: "NDX"}}
    - name: C
      index: {specified_by_policy_year: [0.05]}
`)
	changed, err := UpgradeProjectionTree(proj, []string{basis}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `# a comment that stays
fixed_indexed_annuity:
  strategies:
    - name: A
      index: SP500
    - {name: B, index: NDX}
    - name: C
      index: {specified_by_policy_year: [0.05]}
`
	if got := string(changed[basis]); got != want {
		t.Errorf("basis:\n%s\nwant:\n%s", got, want)
	}
	p := string(changed[proj])
	for _, s := range []string{"valuation_date: 2026-01-31  # kept\n", "scenarios:", "  interest: ", "interest_scenarios_3.yaml\n", "  index: ", "  run: 2 "} {
		if !strings.Contains(p, s) {
			t.Errorf("projection lacks %q:\n%s", s, p)
		}
	}

	flow := write("flow.yaml", "account_value: {interest_scenarios: "+td+"/interest_scenarios_3.yaml, scenario: 1, crediting: x}\n")
	if _, err := UpgradeProjectionTree(proj, []string{flow}, nil); err == nil || !strings.Contains(err.Error(), "move it by hand") {
		t.Errorf("flow block: %v", err)
	}
}
