package gui

import (
	"strings"
	"testing"
)

// Both IFRS 17 closes signed off, then both re-opened and the later one run
// again: it runs on the earlier close's groups as signed (kept while that
// close is open), so its status names no change; the earlier close's
// groups.csv gone from where it was signed is not "removed". The earlier
// close's Results offers Run.
func TestReopenedCloseCarriedGroupsNotRemoved(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	root := ifrs17Root(t, "reopen-groups-")
	s := closesServer(t, root, "testdata/reporting/ifrs17/projection.yaml")
	ifrs17CloseRun(t, s, "ifrs17", "2026-01-31", true)
	ifrs17CloseRun(t, s, "ifrs17", "2026-04-30", true)
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/reopen?valuation=ifrs17", map[string]string{"reason": "a later in-force file"})
	if c := closesOf(t, s, "ifrs17", "2026-01-31"); !c.Foot.Run {
		t.Fatalf("the re-opened earlier close's foot: %+v", c.Foot)
	}
	if row := valuationHomeRow(t, s, "ifrs17"); row["reopen"] != "#/valuation/ifrs17/results?close=2026-01-31" || row["reopen_label"] != "Run the 2026-01-31 close again." {
		t.Fatalf("Home after the re-open: %v", row)
	}
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-04-30/reopen?valuation=ifrs17", map[string]string{"reason": "and this one"})
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Fatalf("the later close's run: %+v", end)
	}
	row := valuationHomeRow(t, s, "ifrs17")
	if status, _ := row["status"].(string); strings.Contains(status, "removed") || strings.Contains(status, "groups.csv") || !strings.HasPrefix(status, "Up to date · ran ") {
		t.Fatalf("the later close, run on the earlier close as signed: %v", row)
	}
}
