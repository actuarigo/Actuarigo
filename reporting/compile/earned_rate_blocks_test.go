package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A line crediting the asset portfolio's earned rate that reads no scenario
// is one node for every scenario of a run per unit (ACT-353): in a unit's
// expansion, on a solve that is not computed (so with no key), it is added
// once and the expansion does not fail.
func TestScenarioFreeCoupledLinePerUnit(t *testing.T) {
	o, _ := coupledFixture(t, t.TempDir())
	// The fixture's FDA with no dynamic lapse, the one rate it reads from
	// the scenarios.
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	fda := filepath.Join(td, "earned_strong_feedback", "fda.yaml")
	raw, err := os.ReadFile(fda)
	if err != nil {
		t.Fatal(err)
	}
	head, rest, _ := strings.Cut(string(raw), "  dynamic:\n")
	_, tail, ok := strings.Cut(rest, "    cap: 5\n")
	if !ok {
		t.Fatal("the FDA fixture has no dynamic lapse")
	}
	plain := write(t, t.TempDir(), "fda.yaml", strings.ReplaceAll(head+tail, "../../tables", filepath.Join(td, "..", "tables")))
	proj, err := os.ReadFile(o.Projection)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Dir(o.Projection), "projection.yaml", strings.Replace(string(proj), fda, plain, 1))
	o.Scenarios = "1-3"
	m := coupledModel(t, o)
	if reads, err := m.ReadsScenarios("fda"); err != nil || reads {
		t.Fatalf("the FDA reads scenarios: %v %v", reads, err)
	}
	rules := write(t, t.TempDir(), "rules.yaml", "units:\n  name: one\n  key:\n    - map: {of: [{line: product}], values: {fda: all, whole_life: all}}\n")
	g, _, rep := runPlan(t, m, `format_version: 1
regime: s
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: `+rules+`}}
  - {id: base, kind: run, per: "unit:rules"}
`, Inputs{})
	coupled := 0
	for _, n := range g.Nodes() {
		if strings.HasPrefix(n.ID, "lcf/fda/scenario=0/unit=all/solved=") {
			coupled++
		}
	}
	if coupled != 1 {
		t.Errorf("%d nodes of the FDA in unit all, want 1", coupled)
	}
	for _, n := range rep.Nodes {
		if n.Error != "" {
			t.Errorf("%s: %s", n.ID, n.Error)
		}
	}
}

func TestEarnedRateText(t *testing.T) {
	for _, tc := range []struct {
		lines []string
		want  string
	}{
		{[]string{"fda"}, "Block b is not valued: its line fda credits the asset portfolio's earned rate, and a US statutory close does not value such a line"},
		{[]string{"fda", "iul", "ul"}, "Block b is not valued: its lines fda, iul and ul credit the asset portfolio's earned rate, and a US statutory close does not value such lines"},
	} {
		if got := earnedRateText("b", tc.lines); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}
