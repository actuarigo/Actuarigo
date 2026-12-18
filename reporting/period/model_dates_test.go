package period

import (
	"context"
	"regexp"
	"testing"
)

// modelDateLine is a line of a projection file setting one of a
// projection's dates (projection.DateKeys).
var modelDateLine = regexp.MustCompile(`(?m)^(valuation_date|horizon_years|time_step|cash_flow_timing):.*\n`)

// A valuation of a model whose file holds no dates (PJ1a: a model has
// none) takes its close's own date, here with assets on blocks: the
// close's snapshot loads the holdings at the close's date, not at the zero
// date of a dateless model file (where every bond would mature over the
// limit), and the close runs.
func TestCloseOfDatelessModelWithAssets(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup := deficitModel(t)
	model.Files = nil
	raw := readText(t, model.Projection)
	if !modelDateLine.MatchString(raw) {
		t.Fatal("the fixture's model file sets no date: the test checks nothing")
	}
	write(t, model.Projection, modelDateLine.ReplaceAllString(raw, ""))
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "")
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
	for _, n := range []string{"deficit/bel/block=term_blk", "deficit/bel/block=wl_blk"} {
		if v := scalar(t, p.Dir, n); v <= 0 {
			t.Errorf("%s = %v", n, v)
		}
	}
}
