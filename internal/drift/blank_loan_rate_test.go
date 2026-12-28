package drift

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A blank loan charged rate is 0% in every form, and never stops the run:
// the key left out, a rule with no value, and a table with no row for the
// policy, the key's or a rule's own. Every output file is the one of a rate
// typed as 0; a typed 20% moves one.
func TestBlankLoanRateRunsAsZero(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	r := goldenRuns[slices.IndexFunc(goldenRuns, func(r goldenRun) bool { return r.name == "main" })]
	lines := goldenLines(t, v.dir, r)
	line := lines[slices.IndexFunc(lines, func(l projection.Line) bool { return l.Name == "ulsg" })]
	src, _ := filepath.Rel(v.dir, line.Assumptions)
	raw := v.read(t, r.projection)
	if err := os.WriteFile(v.path("misses.csv"), []byte("plan_code,value\nNONE,0.06\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(name, value string) string {
		t.Helper()
		body := "format_version: 2\nextends: " + src + "\npolicy_loans: {charged_rate: " + value + "}\n"
		if err := os.WriteFile(v.path(name+".yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		dir, err := runLineOn(t, v, r, raw, "ulsg", name+".yaml")
		if err != nil {
			t.Fatalf("charged_rate %s: %v", value, err)
		}
		return dir
	}
	cmp := comparison{tol: relTol, ignore: provenance, paths: true}
	zero := run("zero", "0")
	if d, err := treeDiff(zero, run("typed", "0.2"), cmp); err != nil || d == "" {
		t.Fatalf("a typed rate moves no output: nothing is shown (%v)", err)
	}
	for name, value := range map[string]string{"left_out": "~", "blank": "[{plan: NONE, value: 0.06}, {value: ~}]", "table": "{from_table: misses.csv}", "rule_table": "[{from_table: misses.csv}]"} {
		if d, err := treeDiff(zero, run(name, value), cmp); err != nil || d != "" {
			t.Errorf("charged_rate %s is not 0%%: %s %v", value, d, err)
		}
	}
}
