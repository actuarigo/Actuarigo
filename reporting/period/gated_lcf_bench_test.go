//go:build bench

package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// The slow half of TestPassingGroupNotProjected (two closes, -tags bench):
// after the first close the group no longer passes, and the close run
// again projects it.

// failingGroupSR is the universal life group's stochastic reserve before
// PF1c, the close run again with the stochastic exclusion test not run.
const failingGroupSR = 349693.3057235123

func TestPassingGroupRunAgainWhenItFails(t *testing.T) {
	dir, p := passingGroupClose(t)
	// The group no longer passes (the stochastic exclusion test not run,
	// an election): the close run again projects the line on every
	// stochastic scenario, and its stochastic reserve is computed.
	path := filepath.Join(dir, "a/valuation.yaml")
	write(t, path, strings.Replace(readText(t, path), "    prudent_estimate:", "    elections: {run_set: false}\n    prudent_estimate:", 1))
	files, err := p.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(files); err != nil {
		t.Fatal(err)
	}
	again, err := p.Run(context.Background())
	if err != nil || len(again.Failed) > 0 {
		t.Fatalf("run again: %v %v", again.Failed, err)
	}
	ul := stochasticLCF(again.Report, "a_ulsg")
	if len(ul) != 3 {
		t.Fatalf("run again: %d projections of the universal life line on the stochastic scenarios", len(ul))
	}
	for _, n := range ul {
		if n.State != rungraph.Done || n.Start.IsZero() {
			t.Errorf("run again: %s: %s %q, want projected", n.ID, n.State, n.Error)
		}
	}
	if o := nodeOut(t, p.Dir, "us_stat/vm20.sr/unit=a_ulsg/ulsg/block=a_ulsg"); o.NotComputed != "" || len(o.Scalars) == 0 {
		t.Errorf("run again: the group's stochastic reserve %+v", o)
	} else if o.Scalars[0].Value != failingGroupSR {
		t.Errorf("run again: the group's stochastic reserve %v, before %v", o.Scalars[0].Value, failingGroupSR)
	}
}
