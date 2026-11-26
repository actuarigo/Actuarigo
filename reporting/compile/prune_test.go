package compile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A node whose output a run's requirements read is never pruned (VB01_13a,
// QA round 1): a cached grouping node reads the base run, whose LCF node
// projects a record only the projection rejects (ENDED, outside the
// grouping's scope); run again with the cache on a fresh model (its LCF
// store empty), the LCF node still runs and the rejection is still a run
// requirement.
func TestCachedReaderKeepsRunRequirements(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimRight(string(src), "\n"), "\n")
	header := strings.Split(rows[0], ",")
	ended := strings.Split(rows[1], ",")
	for i, h := range header {
		switch h {
		case "id":
			ended[i] = "ENDED"
		case "issue_date":
			ended[i] = "2010-03-01"
		case "coverage_years", "pay_years":
			ended[i] = "5"
		}
	}
	inforce := write(t, t.TempDir(), "mp.csv", strings.Join(append(rows, strings.Join(ended, ",")), "\n")+"\n")
	dir := t.TempDir()
	write(t, dir, "rules.yaml", `format_version: 1
units:
  name: by_result
  key:
    - {line: name}
    - {result: pv_outgo_less_premiums, from: base, edges: [0], labels: [gain, loss]}
`)
	p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: r
steps:
  - {id: inforce, kind: snapshot, source: inforce, scope: {product: [term]}}
  - {id: base, kind: run, scope: {product: [term]}}
  - {id: groups, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}, scope: {product: [term], issue_date: {from: 2015-01-01}}}
`))
	cache := mapCache{}
	exec := func() *rungraph.Report {
		t.Helper()
		m := fixtureWith(t, inforce, true) // a fresh model: its own, empty LCF store
		g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Cache: cache})
		if err != nil {
			t.Fatal(err)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	rejected := func(rep *rungraph.Report) bool {
		for _, in := range RunRequirements(rep) {
			if strings.HasPrefix(in.What, "1 records of term are rejected (") && strings.Contains(in.What, "ENDED") {
				return true
			}
		}
		return false
	}
	first := exec()
	if !rejected(first) {
		t.Fatalf("the first run has no requirement for ENDED: %+v", RunRequirements(first))
	}
	cache.put(first)
	second := exec()
	if n, _ := second.Node("r/groups"); n.State != rungraph.Cached {
		t.Fatalf("groups on the second run: %s", n.State)
	}
	if n, _ := second.Node("lcf/term/scenario=0"); n.State != rungraph.Done {
		t.Errorf("the LCF node under the cached grouping: %s, want done", n.State)
	}
	if !rejected(second) {
		t.Errorf("the rejection is gone from the run requirements: %+v", RunRequirements(second))
	}
}
