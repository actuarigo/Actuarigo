package aoc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// VB01_12c QA round 2: unit rules reading a run result inside periods with
// the analysis of change's ladder on.

// resultUnitsPlan: a sticky grouping step reading base's per-record result,
// a run and a PV per unit, on the term line, movements on. BASE is base's
// scope.
const resultUnitsPlan = `format_version: 1
regime: t
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: inforce, kind: snapshot, source: inforce, scope: {line: [term]}}
  - {id: base, kind: run, scope: BASE}
  - {id: groups, kind: derived, fn: group, of: [inforce], sticky: true, args: {rules: rules.yaml}, scope: {line: [term]}}
  - {id: unitrun, kind: run, per: "unit:rules", scope: {line: [term]}}
  - {id: unitpv, kind: derived, per: "unit:rules", fn: pv_at_curve, of: [unitrun], args: {curve: market.flat_test}, scope: {line: [term]}}
movements:
  - {name: Expected roll-forward, row: expected_movement}
`

const resultUnitsRules = `format_version: 1
units:
  name: t_group
  sticky: true
  key:
    - {line: name}
    - {result: pv_outgo_less_premiums, from: base, edges: [-20000, 0], labels: [no_significant_risk, other, onerous]}
`

func resultUnitsPlanOn(scope string) string {
	return strings.Replace(resultUnitsPlan, "BASE", scope, 1)
}

// resultChain is the chain fixture on resultUnitsPlan (base on the whole
// term line in the first, signed period), and the current period opened
// with the ladder hook.
func resultChain(t *testing.T) (*chain, *period.Folder, *period.Period) {
	t.Helper()
	c := newChainFiles(t, resultUnitsPlanOn("{line: [term]}"), "", map[string]string{"regimes/t/rules.yaml": resultUnitsRules})
	f := ladderFolder(t, c)
	p, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	return c, f, p
}

func groupRows(t *testing.T, rep *rungraph.Report, id string) map[string]projection.UnitRow {
	t.Helper()
	out, ok := rep.Output(id)
	r, _ := out.(*compile.Result)
	if !ok || r == nil || r.NotComputed != "" {
		t.Fatalf("%s: %#v", id, out)
	}
	rows := map[string]projection.UnitRow{}
	for _, g := range r.Groups {
		rows[g.Line+"/"+g.ID] = g
	}
	return rows
}

// (a) The same plan in both periods: every rung's grouping reads the
// period's carried groups, so each carried record has its first unit on
// every rung (groups fixed at initial recognition); the period has no
// requirement and signs.
func TestPeriodRungsKeepCarriedUnits(t *testing.T) {
	c, _, p := resultChain(t)
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	base := groupRows(t, res.Report, "t/groups")
	carried := map[string]string{}
	for k, r := range base {
		if r.Formed == c.prior.Date {
			carried[k] = r.Unit
		}
	}
	if len(carried) != 12 {
		t.Fatalf("%d carried rows, want the 12 term records of the first period: %v", len(carried), base)
	}
	rungs := 0
	for _, n := range res.Report.Nodes {
		if !strings.HasPrefix(n.ID, "aoc/t/") || !strings.HasSuffix(n.ID, "/t/groups") {
			continue
		}
		rungs++
		got := groupRows(t, res.Report, n.ID)
		for k, u := range carried {
			if got[k].Unit != u || got[k].Formed != c.prior.Date {
				t.Errorf("%s: carried %s is %+v, want its first unit %s", n.ID, k, got[k], u)
			}
		}
	}
	if rungs == 0 {
		t.Fatal("no rung grouping node")
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
}

// (b) base scoped to T10 after Refresh: the carried records read no result
// and the ten new issues are T10, so no record is left with no unit: no
// requirement, no rung defect, and the period signs.
func TestPeriodResultScopeRefresh(t *testing.T) {
	c, f, _ := resultChain(t)
	refreshPlan(t, c, resultUnitsPlanOn("{line: [term], plan_code: [T10]}"))
	p, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
}

// Fix 1 in a period: base scoped to T20, so the ten new T10 issues have no
// result. requirements.yaml holds exactly one entry for the cause (the
// period's own count, not a rung's), naming the grouping node, its hole and
// the hole's readers, and no "not computed" entry repeats it; sign-off waits.
func TestPeriodNoUnitOnce(t *testing.T) {
	c, f, _ := resultChain(t)
	refreshPlan(t, c, resultUnitsPlanOn("{line: [term], plan_code: [T20]}"))
	p, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(p.Dir, "requirements.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const cause = "10 records of term have no t_group unit (no run result, or a part with no value): not valued"
	n := 0
	for _, o := range res.Open {
		if strings.Contains(o, cause) {
			n++
			// The nodes, sorted: the holes of the rungs sharing the base's
			// grouping node (same inputs, one node) read the same cause.
			if !strings.HasPrefix(o, "t: "+cause+" (") || !strings.HasSuffix(o, "t/groups, t/groups/no_unit)") {
				t.Errorf("the entry %q does not name the grouping node and its hole", o)
			}
		}
		if strings.Contains(o, "no t_group unit") && !strings.HasPrefix(o, "t: "+cause) {
			t.Errorf("another entry for the cause: %q", o)
		}
	}
	if n != 1 {
		t.Fatalf("%d entries for the cause in %v\nrequirements.yaml:\n%s", n, res.Open, b)
	}
	var document struct {
		Open    []string                  `yaml:"open"`
		Entries []period.RequirementEntry `yaml:"entries"`
	}
	if err := yaml.Unmarshal(b, &document); err != nil {
		t.Fatal(err)
	}
	legacy, structured := 0, 0
	var legacyText string
	for _, text := range document.Open {
		if strings.Contains(text, cause) {
			legacy++
			legacyText = text
		}
	}
	for _, entry := range document.Entries {
		if entry.Category == "open" && strings.Contains(entry.Text, cause) {
			structured++
			if entry.Text != legacyText || !strings.Contains(entry.Consequence, cause) {
				t.Errorf("structured source changed the cause or affected-node text: %+v", entry)
			}
		}
	}
	if legacy != 1 || structured != 1 {
		t.Fatalf("legacy Open causes=%d structured open Entry causes=%d; requirements.yaml:\n%s", legacy, structured, b)
	}
	if err := p.Sign("A. Actuary"); err == nil {
		t.Fatal("signed with records not valued")
	}
}

// refreshPlan rewrites the basis's plan in the model folder and refreshes
// the current period's snapshot.
func refreshPlan(t *testing.T, c *chain, body string) {
	t.Helper()
	write(t, filepath.Join(filepath.Dir(c.model.Projection), "regimes", "t", "plan.yaml"), body)
	files, err := c.current.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.current.Refresh(files); err != nil {
		t.Fatal(err)
	}
}
