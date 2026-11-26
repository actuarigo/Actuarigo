package compile

import (
	"context"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestMemberOverlayKeyAcrossWorkRoots(t *testing.T) {
	m, reg := fixture(t), registry(t)
	compile := func(overlay string) store.Hash {
		dir := t.TempDir()
		write(t, dir, "overlays/sba.yaml", overlay)
		p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: filekeys
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
steps:
  - {id: bel, kind: run, per: block, asset_overlay: overlays/sba.yaml, solve: {target: run_off}, when: 'setting.method == sba'}
`))
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"filekeys": {"method": "sba"}}}, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		n, ok := nodeByID(g, "filekeys/bel/block=trad")
		if !ok || n.Key == "" {
			t.Fatalf("missing keyed solve: %+v", n)
		}
		return n.Key
	}
	// Synthetic overlays exercise only file identity, with no supplied
	// regulatory assumptions and no numerical engine changes.
	overlay := "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing]\n"
	a, b := compile(overlay), compile(overlay)
	if a != b {
		t.Fatalf("same overlay in different frozen work folders changed key: %s != %s", a, b)
	}
	if changed := compile("format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing, external_sales]\n"); changed == a {
		t.Fatal("changed overlay contents kept the solve key")
	}
}

func TestMemberUnkeyedFileSourceAcrossWorkRoots(t *testing.T) {
	m, reg := fixture(t), registry(t)
	compile := func(matrix string) (store.Hash, float64) {
		dir := t.TempDir()
		write(t, dir, "matrix.csv", matrix)
		p := load(t, reg, write(t, dir, "plan.yaml", `format_version: 1
regime: filekeys
settings:
  - {name: factor, kind: number, per: block}
steps:
  - {id: amount, kind: derived, fn: scale, args: {by: 10}}
  - {id: other, kind: derived, fn: scale, args: {by: 20}}
  - {id: source, kind: compose, per: entity, level: entity, fn: correlation, matrix: matrix.csv, of: [amount, other]}
  - {id: value, kind: derived, per: block, fn: scale, of: [source], args: {by: setting.factor}}
`))
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"filekeys": {"factor": 2}}}, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		source, ok := nodeByID(g, "filekeys/source/entity=re_bm")
		if !ok || source.Key != "" {
			t.Fatal("regression must exercise a legacy unkeyed source")
		}
		n, ok := nodeByID(g, "filekeys/value/block=trad")
		if !ok || n.Key == "" {
			t.Fatalf("missing keyed reader: %+v", n)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := rep.Output(n.ID)
		r, ok := out.(*Result)
		if !ok || r.NotComputed != "" || len(r.Scalars) != 1 {
			t.Fatalf("reader: %+v; nodes: %+v", out, rep.Nodes)
		}
		return n.Key, r.Scalars[0].Value
	}
	a, av := compile("1,0\n0,1\n")
	b, bv := compile("1,0\n0,1\n")
	if a != b || av != bv {
		t.Fatalf("equivalent source across roots changed key/value: %s/%g != %s/%g", a, av, b, bv)
	}
	c, cv := compile("1,0.25\n0.25,1\n")
	if c == a || cv == av {
		t.Fatalf("changed matrix did not change dependent key/value: %s/%g -> %s/%g", a, av, c, cv)
	}
}
