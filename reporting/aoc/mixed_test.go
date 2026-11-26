package aoc

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
)

func mixedSum(t *testing.T, name string, children ...*component) *component {
	t.Helper()
	n := len(children[0].vals)
	c := comp(name, "b1", make([]float64, n))
	c.end, c.sum = true, true
	for _, i := range []int{0, n - 1} {
		var in []runner.Scalar
		for _, child := range children {
			s := child.scal
			s.Value = child.vals[i]
			in = append(in, s)
		}
		s, e := runner.Compose("sum", runner.ComposeArgs{Name: name, Level: c.scal.Level, Owner: c.scal.Owner}, in)
		if e != nil {
			t.Fatal(e)
		}
		c.vals[i] = s.Value
		c.prov[i] = s.Provenance
		c.scal.Provenance = s.Provenance
	}
	c.base = c.vals[n-1]
	for i := 1; i < n-1; i++ {
		c.has[i] = false
	}
	return c
}
func mixedFixture(t *testing.T) (*ladderValues, *component, *component, *component, *component) {
	bel := comp("bel", "b1", []float64{100, 120, 120, 120})
	rm := comp("rm", "b1", []float64{5, 7, 8, 8})
	lapc := comp("lapc", "b1", []float64{10, 0, 0, 20})
	lapc.end, lapc.drv = true, "bel"
	lapc.has[1], lapc.has[2] = false, false
	tp := mixedSum(t, "tp", bel, lapc, rm)
	lv := &ladderValues{basis: "x", rungs: []string{Opening, Expected, Economic, Closing}, comps: []*component{bel, rm, lapc, tp}}
	return lv, bel, rm, lapc, tp
}
func TestMixedEndpointSum(t *testing.T) {
	lv, _, _, _, tp := mixedFixture(t)
	m := lv.table()
	if len(m.Defects) > 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	if !tp.recomposed || !tp.carriedEndpoint || tp.end || !tp.has[1] || tp.vals[1] != 137 || tp.vals[2] != 138 {
		t.Fatalf("recomposed %+v", tp)
	}
	rows := rowsOf(m, "tp")
	for row, want := range map[string]float64{Opening: 115, Expected: 22, Economic: 1, RowUnwind: 2, RowOtherEndpoint: 8, Closing: 148} {
		if got, ok := rows[row]; !ok || got.Value != want {
			t.Errorf("%s %+v want %g", row, got, want)
		}
	}
	if !strings.Contains(rows[Expected].Note, "endpoint components carried") {
		t.Fatal("missing explicit accounting note")
	}
}
func TestMixedEndpointNestedSum(t *testing.T) {
	lv, _, _, _, tp := mixedFixture(t)
	other := comp("other", "b1", []float64{1, 2, 3, 3})
	total := mixedSum(t, "total", tp, other)
	lv.comps = append(lv.comps, other, total)
	m := lv.table()
	if len(m.Defects) > 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	if !total.recomposed || !total.carriedEndpoint || total.vals[2] != 141 {
		t.Fatalf("nested %+v", total)
	}
	if rows := rowsOf(m, "total"); rows[RowUnwind].Value != 2 || rows[RowOtherEndpoint].Value != 8 {
		t.Fatalf("nested rows %+v", rows)
	}
}
func TestMixedEndpointAllLiveAndAllEndpoint(t *testing.T) {
	t.Run("actual gated-absent leaf excluded from provenance", func(t *testing.T) {
		live := comp("bel", "b1", []float64{100, 120, 120})
		sum := mixedSum(t, "tp", live)
		lv := &ladderValues{basis: "x", rungs: []string{Opening, Expected, Closing}, comps: []*component{live, sum}}
		m := lv.table()
		if len(m.Defects) > 0 || sum.end || sum.carriedEndpoint || !sum.recomposed {
			t.Fatalf("all-live %+v defects %+v", sum, m.Defects)
		}
		if _, ok := rowsOf(m, "tp")[RowOtherEndpoint]; ok {
			t.Fatal("invented endpoint remainder")
		}
	})
	t.Run("all endpoint", func(t *testing.T) {
		lv, _, _, lapc, _ := mixedFixture(t)
		total := mixedSum(t, "lapc_entity", lapc)
		lv.comps = append(lv.comps, total)
		m := lv.table()
		if len(m.Defects) > 0 || !total.end || total.has[1] {
			t.Fatalf("all-endpoint %+v defects %+v", total, m.Defects)
		}
		if rowsOf(m, "lapc_entity")[RowUnwind].Value != 2 {
			t.Fatal("endpoint sum lost genuine unwind")
		}
	})
}
func TestMixedEndpointRejectsUnmatchedInputs(t *testing.T) {
	for _, tc := range []string{"missing source", "missing rung", "bad actual closing", "unmatched live closing"} {
		t.Run(tc, func(t *testing.T) {
			lv, bel, _, _, tp := mixedFixture(t)
			switch tc {
			case "missing source":
				tp.scal.Provenance = append(tp.scal.Provenance, "block:b1:unknown")
			case "missing rung":
				bel.has[1] = false
			case "bad actual closing":
				tp.vals[3]++
				tp.base++
			case "unmatched live closing":
				bel.vals[2]--
			}
			if m := lv.table(); len(m.Defects) == 0 {
				t.Fatal("missing/mismatched input became numeric zero or hidden endpoint remainder")
			}
		})
	}
}
func TestMixedEndpointRecompositionRounding(t *testing.T) {
	lv, bel, rm, lapc, _ := mixedFixture(t)
	bel.vals = []float64{1e16, 1e16, 1e16, 1e16}
	bel.base = 1e16
	rm.vals = []float64{-1e16, -1e16, -1e16, -1e16}
	rm.base = -1e16
	lapc.vals[0], lapc.vals[3], lapc.base = 1, 3, 3
	tp := mixedSum(t, "tp", bel, lapc, rm)
	lv.comps = []*component{bel, rm, lapc, tp}
	m := lv.table()
	if len(m.Defects) > 0 {
		t.Fatalf("rounding defects %+v", m.Defects)
	}
	// The original sum order loses the opening1 and rounds closing3 to4.
	if math.Float64bits(tp.vals[0]) != math.Float64bits(0) || tp.base != 4 {
		t.Fatalf("sum order changed: %+v", tp.vals)
	}
	if rowsOf(m, "tp")[RowOtherEndpoint].Value != 4 {
		t.Fatal("recomposition rounding not explicit")
	}
}

func TestMixedEndpointShortLadder(t *testing.T) {
	for _, n := range []int{0, 1} {
		lv := &ladderValues{rungs: make([]string, n), comps: []*component{{sum: true, end: true}}}
		if got := lv.table(); len(got.Rows) != 0 || len(got.Defects) != 0 {
			t.Fatalf("short ladder %+v", got)
		}
	}
}
func TestMixedEndpointFailurePropagates(t *testing.T) {
	for _, kind := range []string{"live closing", "missing source"} {
		t.Run(kind, func(t *testing.T) {
			lv, bel, _, _, tp := mixedFixture(t)
			other := comp("other", "b1", []float64{1, 2, 3, 3})
			parent := mixedSum(t, "total", tp, other)
			lv.comps = append(lv.comps, other, parent)
			if kind == "live closing" {
				bel.vals[2]--
			} else {
				tp.scal.Provenance = append(tp.scal.Provenance, "block:b1:missing")
			}
			m := lv.table()
			if len(m.Defects) == 0 || parent.recomposed || parent.has[1] {
				t.Fatalf("failed child treated as valid parent: %+v defects %+v", parent, m.Defects)
			}
		})
	}
}

// Proofs are built from real graph identities and actual InputSet differences,
// rather than granting permission by merely populating an unassigned role.
func closingGraphProofs(t *testing.T, lv *ladderValues, changedKeys, changedPaths bool, sameOwnKey bool) {
	t.Helper()
	g := &rungraph.Graph{}
	path, roles := "segments.yaml", []string{"structure"}
	if sameOwnKey {
		path, roles = "display-note.txt", []string{"description"}
	}
	before := RungGraph{Prefix: "aoc/x/economic/", Inputs: InputSet{files: map[string]entry{path: {hash: "old", roles: roles}}}}
	after := RungGraph{Inputs: before.Inputs.clone()}
	if changedPaths {
		after.Inputs.files[path] = entry{hash: "new", roles: roles}
	}
	run := func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return nil, nil }
	add := func(n rungraph.Node) {
		n.Run = run
		if _, e := g.Add(n); e != nil {
			t.Fatal(e)
		}
	}
	for _, c := range lv.comps {
		// Derived additive parents may be omitted from the intermediate graph;
		// their evidence must flow recursively from actual live dependencies.
		if c.sum || c.end {
			continue
		}
		old := store.Hash(c.node + "-old")
		now := old
		if changedKeys {
			now = store.Hash(c.node + "-new")
		}
		if sameOwnKey {
			add(rungraph.Node{ID: before.ID(c.node) + "/input", Key: old})
			add(rungraph.Node{ID: after.ID(c.node) + "/input", Key: now})
			add(rungraph.Node{ID: before.ID(c.node), Key: store.Hash(c.node + "-same"), Deps: []string{before.ID(c.node) + "/input"}})
			add(rungraph.Node{ID: after.ID(c.node), Key: store.Hash(c.node + "-same"), Deps: []string{after.ID(c.node) + "/input"}})
		} else {
			add(rungraph.Node{ID: before.ID(c.node) + "/input", Key: old})
			add(rungraph.Node{ID: after.ID(c.node) + "/input", Key: now})
			add(rungraph.Node{ID: before.ID(c.node), Deps: []string{before.ID(c.node) + "/input"}})
			add(rungraph.Node{ID: after.ID(c.node), Deps: []string{after.ID(c.node) + "/input"}})
		}
	}
	for _, c := range lv.comps {
		c.closingProof = closingProof(g, before, after, c.node)
	}
}
func changedClosingFixture(t *testing.T) (*ladderValues, *component) {
	t.Helper()
	lv, bel, rm, lapc, _ := mixedFixture(t)
	bel.vals[3], bel.base = 130, 130
	rm.vals[3], rm.base = 9, 9
	tp := mixedSum(t, "tp", bel, lapc, rm)
	lv.comps = []*component{bel, rm, lapc, tp}
	lv.unassigned = []InputRole{"structure"}
	return lv, tp
}
func TestMixedDeferredClosingChange(t *testing.T) {
	lv, tp := changedClosingFixture(t)
	closingGraphProofs(t, lv, true, true, false)
	m := lv.table()
	if len(m.Defects) > 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	rows := rowsOf(m, "tp")
	for row, want := range map[string]float64{Opening: 115, Expected: 22, Economic: 1, RowUnwind: 2, RowOtherEndpoint: 19, Closing: 159} {
		if rows[row].Value != want {
			t.Errorf("%s %+v want%g", row, rows[row], want)
		}
	}
	if tp.closingCarried == nil || *tp.closingCarried != 149 || tp.closingLiveChange == nil || *tp.closingLiveChange != 11 {
		t.Fatalf("unproved live/endpoint split %+v", tp)
	}
	if !strings.Contains(rows[RowOtherEndpoint].Note, "live closing change 11") || !strings.Contains(rows[RowOtherEndpoint].Note, "segments.yaml") {
		t.Fatal("closing live change concealed as endpoint remainder")
	}
}
func TestMixedDeferredClosingNestedCarry(t *testing.T) {
	lv, tp := changedClosingFixture(t)
	other := comp("other", "b1", []float64{1, 2, 3, 4})
	total := mixedSum(t, "total", tp, other)
	lv.comps = append(lv.comps, other, total)
	closingGraphProofs(t, lv, true, true, false)
	m := lv.table()
	if len(m.Defects) > 0 {
		t.Fatalf("nested defects %+v", m.Defects)
	}
	// Carrying the nested parent's ACTUAL159 would incorrectly include the
	// changed LapC20. Its recursively carried value is149, then +other4=153.
	if total.closingCarried == nil || *total.closingCarried != 153 || total.closingLiveChange == nil || *total.closingLiveChange != 12 {
		t.Fatalf("nested closing carry %+v", total)
	}
	if rows := rowsOf(m, "total"); rows[RowOtherEndpoint].Value != 20 || rows[Closing].Value != 163 {
		t.Fatalf("nested arithmetic %+v", rows)
	}
}
func TestMixedDeferredClosingRequiresChangedInputAndKey(t *testing.T) {
	for _, tc := range []struct {
		name              string
		keys, paths, same bool
	}{{"same dependency keys", false, true, false}, {"same own key with cosmetic path", true, true, true}, {"keys changed without input changes", true, false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			lv, _ := changedClosingFixture(t)
			if tc.same {
				lv.unassigned = []InputRole{"description"}
			}
			closingGraphProofs(t, lv, tc.keys, tc.paths, tc.same)
			if m := lv.table(); len(m.Defects) == 0 {
				t.Fatal("unproved closing value change accepted")
			}
		})
	}
}
func TestMixedDeferredClosingLargeCancellation(t *testing.T) {
	lv, bel, rm, lapc, _ := mixedFixture(t)
	bel.vals = []float64{1e16, 1e16, 1e16, 1e16 + 2}
	bel.base = bel.vals[3]
	rm.vals = []float64{-1e16, -1e16, -1e16, -1e16 - 2}
	rm.base = rm.vals[3]
	lapc.vals[0], lapc.vals[3], lapc.base = 1, 3, 3
	tp := mixedSum(t, "tp", bel, lapc, rm)
	lv.comps = []*component{bel, rm, lapc, tp}
	lv.unassigned = []InputRole{"structure"}
	closingGraphProofs(t, lv, true, true, false)
	m := lv.table()
	if len(m.Defects) > 0 {
		t.Fatalf("cancellation defects %+v", m.Defects)
	}
	if math.Float64bits(tp.vals[0]) != math.Float64bits(0) || tp.base != 2 {
		t.Fatalf("actual endpoint sum order changed %+v", tp.vals)
	}
	if tp.closingCarried == nil || *tp.closingCarried != 2 || tp.closingLiveChange == nil || *tp.closingLiveChange != 2 {
		t.Fatalf("rounding/cancellation invented live amount %+v", tp)
	}
	if rowsOf(m, "tp")[RowOtherEndpoint].Value != 2 {
		t.Fatalf("closing rounding not reconciled %+v", rowsOf(m, "tp"))
	}
}
