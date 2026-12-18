package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A second IFRS 17 close run before the first is signed off (the mixed
// fixture, 2026-01-31 then 2026-03-31) measures nothing: its status is
// not run, never up to date, on Results and on Home, with why; Results'
// note is the one plain sentence saying the earlier close must be signed
// off, in place of the line choosing it; Run stays offered. Signed off,
// the sentence goes and the close is out of date, to run again.
func TestValuationCloseWaitsForSignOff(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	root := ifrs17Root(t, "waits-")
	s := closesServer(t, root, "testdata/reporting/ifrs17/projection.yaml")
	ifrs17CloseRun(t, s, "ifrs17", "2026-01-31", false)
	ifrs17CloseRun(t, s, "ifrs17", "2026-03-31", false)

	const want = "The 2026-01-31 close must be signed off before this close can be measured."
	page := reportingOK(t, s, "GET", "/api/valuation?name=ifrs17", nil)
	st, _ := page["status"].(map[string]any)
	if st["state"] != valNotRun || st["status"] != "Not run" || st["why"] != want {
		t.Fatalf("Results' status: %+v", st)
	}
	if sub := subtitle(page); strings.Contains(sub, "up to date") || !strings.HasSuffix(sub, " · not run") {
		t.Errorf("Results' line under its title: %q", sub)
	}
	c := closesOf(t, s, "ifrs17", "")
	if c.Unsigned == nil || *c.Unsigned != (closeNote{Text: want, Date: "2026-01-31", Plain: true}) {
		t.Fatalf("the note's line: %+v", c.Unsigned)
	}
	if !c.Foot.Run || c.Foot.Sentence != "" || c.Cells[1].Total != resultsDash {
		t.Fatalf("Run offered with no sentence of its own, the total a dash: %+v %+v", c.Foot, c.Cells[1])
	}
	home := homeOf(t, s)
	var row map[string]any
	for _, r := range homeRows(home) {
		if r["name"] == "ifrs17" {
			row = r
		}
	}
	if row == nil || row["state"] != valNotRun || row["status"] != "Not run" || row["why"] != want || row["headline"] != nil {
		t.Fatalf("Home's row: %+v", row)
	}
	if sum, _ := home["summary"].(string); strings.Contains(sum, "up to date") || !strings.Contains(sum, "1 valuation not run") {
		t.Errorf("Home's count line: %q", sum)
	}

	signVia(t, s, "ifrs17", "2026-01-31", "")
	page = reportingOK(t, s, "GET", "/api/valuation?name=ifrs17", nil)
	if st, _ := page["status"].(map[string]any); st["state"] != valOutOfDate {
		t.Fatalf("Results' status once the earlier close is signed: %+v", st)
	}
	if c := closesOf(t, s, "ifrs17", ""); c.Unsigned != nil {
		t.Fatalf("the note's line once the earlier close is signed: %+v", c.Unsigned)
	}
}

// A Bermuda EBS valuation of two entities (no single total, by design)
// whose later close runs before the first is signed off measured every
// block: its status is not "not run", the note's line is the one choosing
// the earlier close, and the foot's sentence stays.
func TestValuationCloseWaitsNotOnSeveralEntities(t *testing.T) {
	s, dir := valuationServer(t, true)
	model := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(model)
	both := strings.Replace(string(raw), "valuations: [{name: life, file: reporting/life.yaml}, {name: re, file: reporting/re.yaml}]", "valuations: [{name: both, file: reporting/both.yaml}]", 1)
	if err := os.WriteFile(model, []byte(both), 0o644); err != nil {
		t.Fatal(err)
	}
	ebsCloseMade(t, dir, "both")
	if end := runValuationOf(t, s, "both"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=both", map[string]any{"date": "2026-04-30"})
	if end := runValuationOf(t, s, "both"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	c := closesOf(t, s, "both", "")
	if len(c.Cells) != 2 || c.Cells[1].Total != resultsDash {
		t.Fatalf("two closes, the later with no single total: %+v", c.Cells)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=both", nil)
	if st, _ := page["status"].(map[string]any); st["state"] == valNotRun || strings.Contains(fmt.Sprint(st["why"]), "must be signed off") {
		t.Fatalf("the later close's status: %+v", st)
	}
	if c.Unsigned == nil || c.Unsigned.Plain || c.Unsigned.Text != "The 2026-01-31 close is not signed off, so the change since then is not shown." {
		t.Fatalf("the note's line: %+v", c.Unsigned)
	}
	if c.Foot.Sentence != "The 2026-01-31 close is not signed off yet. Sign it off first." {
		t.Fatalf("the foot: %+v", c.Foot)
	}
}
