package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// IP2c §1: under each legal entity covered, "<Entity> · cohorts": a line
// per block in Structure's order, its product types in scope, its
// "Cohorts by" (the blank Product type) and a dash before the close has
// run; saving Whole block writes the block's key, the blank takes it out;
// a name that is no block of the valuation is refused.
func TestValuationCohortsBy(t *testing.T) {
	s, dir := ifrs17FixtureServer(t, "")
	in := vinBlock + ":ifrs17.blocks"
	page := ifrs17Page(t, s)
	r := valuationRowOf(page, in)
	if r == nil {
		t.Fatal("no Cohorts by row")
	}
	if got := groupOf(page, in); got != "ifrs_co · cohorts" {
		t.Errorf("its group: %q", got)
	}
	if r["kind"] != vkChoiceTable || r["blank_value"] != reporting.IFRS17CohortsByBlank || r["member"] != "ifrs_co" ||
		!strings.HasPrefix(r["small"].(string), "A cohort carries one contractual service margin.") || !strings.Contains(r["note"].(string), "A cohort never holds contracts of two blocks.") {
		t.Errorf("the row: %v", r)
	}
	tbl := r["value"].(map[string]any)
	if cols := tbl["columns"].([]any); len(cols) != 4 || cols[0] != cohortsBlock || cols[2] != cohortsBy || tbl["choice"] != float64(2) {
		t.Errorf("its columns: %v", tbl)
	}
	lines := tbl["lines"].([]any)
	var names, cells []string
	for _, l := range lines {
		m := l.(map[string]any)
		names = append(names, m["name"].(string))
		c := m["cells"].([]any)
		cells = append(cells, c[1].(map[string]any)["text"].(string)+"|"+c[3].(map[string]any)["text"].(string))
	}
	if strings.Join(names, ",") != "general,deal_t" {
		t.Errorf("its lines: %v", names)
	}
	if cells[0] != "Term life, Whole life, Payout annuity (SPIA / DIA)|"+cohortsNotMeasured || cells[1] != "Term life|"+cohortsNotMeasured {
		t.Errorf("its cells: %v", cells)
	}
	if tbl["foot"] != nil {
		t.Errorf("a foot with no close: %v", tbl["foot"])
	}
	file := filepath.Join(dir, "valuations", "ifrs17.yaml")
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"members": map[string]any{in: map[string]any{"general": reporting.IFRS17WholeBlock}}})
	if refused := asList(page["refused"]); len(refused) != 0 {
		t.Fatalf("refused: %v", refused)
	}
	text, _ := os.ReadFile(file)
	if !strings.Contains(string(text), "cohorts_by: whole_block") {
		t.Errorf("the valuation file:\n%s", text)
	}
	r = valuationRowOf(page, in)
	if v := r["value"].(map[string]any)["lines"].([]any)[0].(map[string]any)["value"]; v != reporting.IFRS17WholeBlock {
		t.Errorf("general after the save: %v", v)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"members": map[string]any{in: map[string]any{"general": nil}}})
	text, _ = os.ReadFile(file)
	if strings.Contains(string(text), "cohorts_by") {
		t.Errorf("the key is still there:\n%s", text)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"members": map[string]any{in: map[string]any{"nope": reporting.IFRS17WholeBlock}}})
	if refused := asList(page["refused"]); len(refused) != 1 {
		t.Errorf("no block refused: %v", page["refused"])
	}
}

// IP2c §1.1, §1.4: after a run, each block's count of the close's cohorts,
// opening Cohorts on the block; a block changed to Whole block keeps its
// count until the next run, with the one quiet line beneath the table.
func TestValuationCohortsByAfterRun(t *testing.T) {
	s, _ := ifrs17FixtureServer(t, "")
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Fatalf("the run: %v", end.Error)
	}
	in := vinBlock + ":ifrs17.blocks"
	tbl := valuationRowOf(ifrs17Page(t, s), in)["value"].(map[string]any)
	general := tbl["lines"].([]any)[0].(map[string]any)["cells"].([]any)[3].(map[string]any)
	if !strings.HasSuffix(general["text"].(string), " cohorts") || general["href"] != "#/valuation/ifrs17/cohorts?block=general&entity=ifrs_co" || tbl["foot"] != nil {
		t.Errorf("after the run: %v", tbl)
	}
	page := reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"members": map[string]any{in: map[string]any{"general": reporting.IFRS17WholeBlock}}})
	tbl = valuationRowOf(page, in)["value"].(map[string]any)
	if tbl["foot"] != cohortsChanged || tbl["lines"].([]any)[0].(map[string]any)["cells"].([]any)[3].(map[string]any)["text"] != general["text"] {
		t.Errorf("after the change: %v", tbl)
	}
}

// IP2c §1.4 after New close…: the new close has not run, so its counts are
// dashes; a block changed from how the cohorts were formed (the prior
// close's) has the quiet line all the same.
func TestValuationCohortsByAfterNewClose(t *testing.T) {
	s, _ := ifrs17FixtureServer(t, "")
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Fatalf("the run: %v", end.Error)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ifrs17", map[string]any{"date": "2026-04-30"})
	in := vinBlock + ":ifrs17.blocks"
	tbl := valuationRowOf(ifrs17Page(t, s), in)["value"].(map[string]any)
	if tbl["foot"] != nil || tbl["lines"].([]any)[0].(map[string]any)["cells"].([]any)[3].(map[string]any)["text"] != cohortsNotMeasured {
		t.Errorf("the new close, unchanged: %v", tbl)
	}
	page := reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"members": map[string]any{in: map[string]any{"general": reporting.IFRS17WholeBlock}}})
	if tbl = valuationRowOf(page, in)["value"].(map[string]any); tbl["foot"] != cohortsChanged {
		t.Errorf("changed after New close…: %v", tbl)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"members": map[string]any{in: map[string]any{"general": nil}}})
	if tbl = valuationRowOf(page, in)["value"].(map[string]any); tbl["foot"] != nil {
		t.Errorf("changed back: %v", tbl)
	}
}
