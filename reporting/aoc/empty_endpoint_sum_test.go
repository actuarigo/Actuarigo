package aoc

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// A real all-false fan-out produces an observed zero aggregate, with the
// compiler's persisted proof. It is distinct from an unexplained scalar or
// a missing result. The endpoint amount remains omitted between endpoints.
func TestAllFalseEndpointSum(t *testing.T) {
	const p = `format_version: 1
regime: t
settings:
  - {name: mode, kind: choice, values: [enabled, disabled]}
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run}
  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: market.flat_test}}
  - {id: stresses, kind: run, per: stress, stresses: [up], when: 'setting.mode == enabled'}
  - {id: spv, kind: derived, per: block, fn: pv_at_curve, of: [stresses], args: {curve: market.flat_test}, when: 'setting.mode == enabled'}
  - {id: empty, kind: compose, per: entity, fn: sum, level: entity, of: [spv]}
  - {id: total, kind: compose, per: entity, fn: sum, level: entity, of: [pv, empty]}
movements:
  - {name: Expected run-off, row: expected}
`
	c := newChainFiles(t, p, "settings:\n  mode: disabled\n", stressFiles)
	folder := ladderFolder(t, c)
	current, e := folder.Get(c.current.Date)
	if e != nil {
		t.Fatal(e)
	}
	result, e := current.Run(context.Background())
	if e != nil || len(result.Open) != 0 || len(result.Failed) != 0 {
		t.Fatalf("actual all-false ladder %+v %v", result, e)
	}
	id := "t/empty/entity=re_bm"
	out, ok := result.Report.Output(id)
	if !ok {
		t.Fatal("computed aggregate missing")
	}
	empty := out.(*compile.Result)
	if empty.NotComputed != "" || len(empty.Scalars) != 1 || empty.Scalars[0].Value != 0 || len(empty.Scalars[0].Provenance) != 0 || len(empty.Notes) != 1 || empty.Notes[0] != compile.EmptySumNotePrefix+"spv" {
		t.Fatalf("not the engine's actual empty-gate aggregate: %+v", empty)
	}
	prior, e := rungraph.ReadScalars(filepath.Join(c.prior.Dir, period.ResultsFolder), id)
	if e != nil {
		t.Fatal(e)
	}
	if len(prior.Scalars) != 1 || prior.Scalars[0].Value != 0 || !strings.Contains(strings.Join(prior.Notes, "\n"), compile.EmptySumNotePrefix+"spv") {
		t.Fatalf("opening proof not persisted: %+v", prior)
	}
	for _, node := range result.Report.Nodes {
		for _, alias := range append([]string{node.ID}, node.Aliases...) {
			if strings.HasPrefix(alias, "aoc/t/") && strings.HasSuffix(alias, "/"+id) {
				t.Fatalf("omitted intermediate aggregate was invented: %s", alias)
			}
		}
	}
	if e := current.Sign("actual empty-gate proof"); e != nil {
		t.Fatal(e)
	}
	if verified, e := folder.Verify(context.Background(), c.current.Date); e != nil || len(verified.Differ) != 0 {
		t.Fatalf("all-false period does not reproduce: %+v %v", verified, e)
	}
}

func TestEmptyEndpointSumRequiresObservedProof(t *testing.T) {
	makeEmpty := func() *component {
		c := comp("empty", "b1", []float64{0, 0, 0})
		c.sum, c.end = true, true
		c.has[1] = false
		c.emptySumProof = []bool{true, false, true}
		return c
	}
	t.Run("observed endpoints only", func(t *testing.T) {
		c := makeEmpty()
		lv := &ladderValues{basis: "x", rungs: []string{Opening, Expected, Closing}, comps: []*component{c}}
		m := lv.table()
		if len(m.Defects) != 0 || !c.end || c.has[1] || c.recomposed || c.carriedEndpoint {
			t.Fatalf("observed empty sum changed: %+v defects %+v", c, m.Defects)
		}
	})
	for _, kind := range []string{"no proof", "missing opening", "nonzero opening", "nonzero closing", "nonzero base", "unknown source"} {
		t.Run(kind, func(t *testing.T) {
			c := makeEmpty()
			switch kind {
			case "no proof":
				c.emptySumProof = nil
			case "missing opening":
				c.has[0] = false
			case "nonzero opening":
				c.vals[0] = 1
			case "nonzero closing":
				c.vals[2] = 1
			case "nonzero base":
				c.base = 1
			case "unknown source":
				c.scal.Provenance = []string{"block:b1:unknown"}
			}
			lv := &ladderValues{basis: "x", rungs: []string{Opening, Expected, Closing}, comps: []*component{c}}
			if m := lv.table(); len(m.Defects) == 0 {
				t.Fatalf("%s became a numeric fallback", kind)
			}
		})
	}
}
