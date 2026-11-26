package compile

import (
	"context"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// OT1a, P1 (VM-20 7.D.3): the collar's upper_at_least reaches the collar
// (assets.Collar.UpperAtLeast): a step's scalars summed per block (500), a
// setting's number (7), and nil when it is not given.
func TestCollarUpperAtLeastReachesTheCollar(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: k
settings:
  - {name: f, kind: number, default: 7}
steps:
  - {id: held, kind: derived, per: block, fn: scale, args: {by: 500}}
  - {id: a, kind: run, per: block, solve: {target: collar, starting_assets: {collar: {low: 0.98, high: 1.02, upper_at_least: held}}}}
  - {id: b, kind: run, per: block, solve: {target: collar, starting_assets: {collar: {low: 0.98, high: 1.03, upper_at_least: setting.f}}}}
  - {id: c, kind: run, per: block, solve: {target: collar, starting_assets: {collar: {low: 0.98, high: 1.04}}}}
`))
	got := map[float64][]*assets.Collar{}
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		c := bs.Target.(*assets.Collar)
		got[c.High] = append(got[c.High], c)
		return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true}, Reserve: 1}, Scenarios: bs.Scenarios}, nil
	}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	if _, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil); err != nil {
		t.Fatal(err)
	}
	for high, want := range map[float64]*float64{1.02: ptr(500), 1.03: ptr(7), 1.04: nil} {
		if len(got[high]) != 2 {
			t.Fatalf("high %v: %d collars, want one per block", high, len(got[high]))
		}
		for _, c := range got[high] {
			switch {
			case c.Low != 0.98 || c.Amount != nil || c.Floor != nil:
				t.Errorf("high %v: collar %+v", high, c)
			case want == nil && c.UpperAtLeast != nil:
				t.Errorf("high %v: upper end at least %v, want none", high, *c.UpperAtLeast)
			case want != nil && (c.UpperAtLeast == nil || *c.UpperAtLeast != *want):
				t.Errorf("high %v: upper end at least %v, want %v", high, c.UpperAtLeast, *want)
			}
		}
	}
	// Anything else in the collar's map is a requirement naming the form.
	for _, ends := range []string{"{low: 0.98, high: 1.02, upper: 3}", "{low: 0.98, high: 1.02, upper_at_least: [1]}"} {
		q := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: b, kind: run, per: block, solve: {target: collar, starting_assets: {collar: "+ends+"}}}\n"))
		_, req, err = Compile(reporting.Setup{}, []*plan.Plan{q}, m, Inputs{})
		if err != nil {
			t.Fatal(err)
		}
		if len(req.Missing) != 1 || !strings.Contains(req.Missing[0].Name, "upper") {
			t.Errorf("%s: requirements %+v", ends, req.Missing)
		}
	}
}

func ptr(x float64) *float64 { return &x }

// A net premium reserve step's nodes are read as the reserve net of the
// deferred premium asset (nprParts), net of the credit for reinsurance or,
// for a gross run, before it; a node read twice (one node for each block of
// a group) counts once; other nodes give their scalars. Hand values: the
// records 100 (gross 120, DPA 10) and 50 (gross 50, DPA 5):
//
//	net:   (100 − 10) + (50 − 5) = 135
//	gross: (120 − 10) + (50 − 5) = 155
func TestCollarUpperValue(t *testing.T) {
	in := rungraph.Inputs{
		"npr": &Result{
			Records: []RecordValue{{Line: "a", ID: "1", Value: 100, Gross: 120, DPA: 10}, {Line: "b", ID: "2", Value: 50, Gross: 50, DPA: 5}},
			Scalars: []runner.Scalar{{Name: "npr", Value: 170}}, // not read: the node holds reserve values
		},
		"s":   &Result{Scalars: []runner.Scalar{{Name: "s", Value: 3}, {Name: "s", Value: 4}}},
		"bad": &Result{NotComputed: "not computed: why"},
	}
	ch := choice{given: true, ref: "npr"}
	for _, tc := range []struct {
		ids   []string
		gross bool
		want  float64
	}{
		{[]string{"npr"}, false, 135}, {[]string{"npr"}, true, 155}, {[]string{"npr", "npr"}, false, 135}, {[]string{"s"}, false, 7}, {[]string{"npr", "s"}, false, 142},
	} {
		v, why := ch.upperValue(in, tc.ids, tc.gross)
		if why != "" || v == nil || *v != tc.want {
			t.Errorf("%v gross %v: %v %q, want %v", tc.ids, tc.gross, v, why, tc.want)
		}
	}
	if v, why := ch.upperValue(in, []string{"bad"}, false); v != nil || why != "not computed: why" {
		t.Errorf("a node not computed: %v %q", v, why)
	}
	if v, why := ch.upperValue(in, nil, false); v != nil || why == "" {
		t.Errorf("no node: %v %q", v, why)
	}
	if v, why := (choice{}).upperValue(in, []string{"npr"}, false); v != nil || why != "" {
		t.Errorf("not given: %v %q", v, why)
	}
	if v, why := (choice{given: true, number: 9}).upperValue(in, nil, false); why != "" || v == nil || *v != 9 {
		t.Errorf("a number: %v %q", v, why)
	}
}
