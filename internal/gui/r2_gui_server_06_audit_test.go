//go:build audit

package gui

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// Home's Scenarios card for a run file whose scenarios name numbers past
// the set's end: the run refuses (scenarios.ResolveList); Home counts the
// numbers that are in the set and, when that is every one, says
// "N scenarios", as for all.
func TestAuditHomeScenariosPastEnd(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "interest_scenarios_3.yaml")
	sc := homeScenariosOf(disk, projectionRow{InterestFile: p, Scenarios: "1-5"})
	_, err := scenarios.ResolveList("1-5", sc.Total, p)
	t.Logf("home: count %d of %d, error %q; run: %v", sc.Count, sc.Total, sc.Error, err)
	if err != nil && sc.Error == "" {
		t.Errorf("the run refuses scenarios 1-5 (%v); Home shows count %d of %d and no error", err, sc.Count, sc.Total)
	}
}
