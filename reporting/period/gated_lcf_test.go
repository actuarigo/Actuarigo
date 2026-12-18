package period

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// A gated step's line projections wait on its gate (PF1c). In the
// two-entity fixture (entity a, 3-year horizon) every exclusion test group
// passes the stochastic exclusion test, so the stochastic reserve's steps
// (after and before reinsurance, each strategy) are turned off. The
// universal life line reads the scenarios: its projections on the
// stochastic scenarios are read by those steps only, so they are not
// projected either, each not needed with the exclusion test's reason, and
// nothing the requirements list waits on them. (The term and whole life
// lines read no scenario: their one projection is every step's, and runs.)

// stochasticLCF are a close's line projections of line on the stochastic
// scenario set.
func stochasticLCF(rep *rungraph.Report, line string) []rungraph.NodeReport {
	var out []rungraph.NodeReport
	for _, n := range rep.Nodes {
		if strings.HasPrefix(n.ID, "lcf/"+line+"/") && strings.Contains(n.ID, "/set=market.vm20_stochastic/") {
			out = append(out, n)
		}
	}
	return out
}

// passingGroupReserves are the close's reserves before PF1c, which
// projected the passing group on the stochastic scenarios (the same
// fixture, the same close): the gate changes no number. a_term's and the
// entity's include VF1a's earned-rate discount. The entity also reflects
// the corrected legacy term YRT credit, which does not change the VM-20 blocks.
var passingGroupReserves = map[string]float64{
	"us_stat/reserve_entity/entity=a":   1.8703723654902182e+06,
	"us_stat/vm20_reserve/block=a_term": 21976.566631078036,
	"us_stat/vm20_reserve/block=a_ulsg": 1.4321436221416928e+06,
	"us_stat/vm20_reserve/block=a_wl":   292693.199271073,
}

func TestPassingGroupNotProjected(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	passingGroupClose(t)
}

// passingGroupClose is the fixture's first close, checked (the passing
// group's stochastic projections not run, saying why; the reserves as
// before; nothing open or failed); it returns the fixture's folder and the
// close.
func passingGroupClose(t *testing.T) (string, *Period) {
	t.Helper()
	m, dir := twoEntities(t)
	shortened(t, dir)
	_, p, res := firstClose(t, m, "a_stat")
	ul := stochasticLCF(res.Report, "a_ulsg")
	if len(ul) != 3 {
		t.Fatalf("%d projections of the universal life line on the stochastic scenarios, want the set's 3", len(ul))
	}
	for _, n := range ul {
		if n.State != rungraph.NotNeeded || n.Error != "gate: set_ok is true" || !n.Start.IsZero() {
			t.Errorf("%s: %s %q, want not needed for the stochastic exclusion test, never started", n.ID, n.State, n.Error)
		}
		// Its result says why and holds no values.
		if o := nodeOut(t, p.Dir, n.ID); len(o.Scalars) != 0 || !slices.Contains(o.Notes, "not needed: "+n.Error) {
			t.Errorf("%s's result %+v", n.ID, o)
		}
	}
	for node, want := range passingGroupReserves {
		if got := scalar(t, p.Dir, node); got != want {
			t.Errorf("%s = %v, before %v", node, got, want)
		}
	}
	// The requirements: nothing open or failed (a passed exclusion test
	// leaves the valuation complete), each skipped projection not needed.
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Errorf("open %v, failed %v", res.Open, res.Failed)
	}
	req := readText(t, filepath.Join(p.Dir, RequirementsFile))
	for _, n := range ul {
		if !strings.Contains(req, n.ID+": "+n.Error) {
			t.Errorf("requirements.yaml does not list %s as not needed", n.ID)
		}
	}
	return dir, p
}
