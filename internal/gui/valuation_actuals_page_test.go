package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// IP2c §2.3, §2.4: "What the file gives" for the payout fixture's first
// close: a line per product in scope under its block, a cell the file's
// amount or a dash; rows the close leaves out counted beneath; with no
// file, the one line in the table's place.
func TestValuationActualsGiven(t *testing.T) {
	s, dir := ifrs17FixtureServer(t, "payout")
	in := vinComputed + ":" + actualsGivenKey
	page := ifrs17Page(t, s)
	r := valuationRowOf(page, in)
	if r == nil || r["kind"] != vkAmounts || r["small"] != "Read from the file. Nothing is entered here." || r["note"] != "A dash is an amount the file does not give: it is taken as expected." {
		t.Fatalf("the row: %v", r)
	}
	if got := groupOf(page, in); got != "What the file gives" {
		t.Errorf("its group: %q", got)
	}
	tbl := r["value"].(map[string]any)
	lines := tbl["lines"].([]any)
	// A block of one product: its one line, no heading above it.
	if len(lines) != 1 || lines[0].(map[string]any)["label"] != "spia" || lines[0].(map[string]any)["kind"] != "block" {
		t.Fatalf("its lines: %v", lines)
	}
	if cols := tbl["columns"].([]any); len(cols) != 7 || cols[1] != "Premiums" {
		t.Errorf("no cohort given, no cohort column: %v", cols)
	}
	cells := lines[0].(map[string]any)["cells"].([]any)
	want := []any{3107520.0, nil, nil, nil, 76550.4, nil}
	for i, c := range cells {
		if c.(map[string]any)["value"] != want[i] {
			t.Errorf("cell %s: %v", compile.ActualsItems[i], c)
		}
	}
	if tbl["foot"] != nil || tbl["empty"] != nil {
		t.Errorf("its lines beneath: %v", tbl)
	}
	// A row with an amount and no product: counted as the close says it.
	odd := filepath.Join(dir, "actuals", "odd.csv")
	if err := os.WriteFile(odd, []byte("line,cohort,item,amount\nspia,2024 · Other,claims,5\nspia,2025 · Other,claims,6\n,,premiums,7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{vinClose + ":" + reporting.ActualsKey: odd}})
	tbl = valuationRowOf(page, in)["value"].(map[string]any)
	// The file gives cohorts: the Cohort column, a line per cohort as the
	// file writes it, under the block's heading (it holds two lines).
	if cols := tbl["columns"].([]any); len(cols) != 8 || cols[0] != "Product" || cols[1] != "Cohort" {
		t.Errorf("the cohort column: %v", cols)
	}
	if got := actualsLinesSaid(tbl); got != "payout;spia|2024 · Other|5.00;spia|2025 · Other|6.00" {
		t.Errorf("a line per cohort: %q", got)
	}
	if tbl["foot"] != "Actuals: the row on line 4 of the actuals file has an amount but no product or no item, so it is left out." {
		t.Errorf("the rows left out: %v", tbl["foot"])
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{vinClose + ":" + reporting.ActualsKey: nil}})
	tbl = valuationRowOf(page, in)["value"].(map[string]any)
	if tbl["lines"] != nil || tbl["empty"] != actualsNone {
		t.Errorf("no file: %v", tbl)
	}
}

// IP2c §2.2: "Save a template…" writes the template's comment lines and a
// row for each product in scope and each item, amounts blank, never over a
// file.
func TestValuationActualsTemplate(t *testing.T) {
	s, _ := ifrs17FixtureServer(t, "")
	in := vinText + ":" + actualsTemplateKey
	r := valuationRowOf(ifrs17Page(t, s), in)
	where, _ := r["value"].(map[string]any)
	if r["kind"] != vkSaveFile || r["action_label"] != "Save a template…" || where["name"] != "actuals_2026-01-31.csv" || where["dir"] == "" {
		t.Fatalf("the row: %v", r)
	}
	out := t.TempDir()
	said := reportingOK(t, s, "POST", "/api/valuation/save-file?name=ifrs17", map[string]any{"input": in, "dir": out, "name": "q1"})
	if said["file"] != filepath.Join(out, "q1.csv") || said["words"] != "Saved q1.csv in "+out+"." {
		t.Errorf("saved: %v", said)
	}
	text, err := os.ReadFile(filepath.Join(out, "q1.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(text), string(reporting.ActualsTemplate)) {
		t.Errorf("the comment lines and header:\n%s", text)
	}
	var rows []string
	for _, l := range []string{"term", "wl", "spia", "term_coins"} {
		for _, item := range compile.ActualsItems {
			rows = append(rows, l+",,"+item+",")
		}
	}
	if got := strings.TrimPrefix(string(text), string(reporting.ActualsTemplate)); got != strings.Join(rows, "\n")+"\n" {
		t.Errorf("the rows:\n%s", got)
	}
	// The file reads as an actuals file with no amounts.
	if _, err := compile.ReadActuals(strings.NewReader(string(text)), "q1.csv", []string{"term", "wl", "spia", "term_coins"}); err != nil {
		t.Errorf("read back: %v", err)
	}
	said = reportingOK(t, s, "POST", "/api/valuation/save-file?name=ifrs17", map[string]any{"input": in, "dir": out, "name": "q1.csv"})
	if said["file"] != filepath.Join(out, "q1 (2).csv") {
		t.Errorf("a name taken: %v", said)
	}
}

// IP2c §3: the opening group only while the valuation has no close or its
// one close is not signed off; Imported balances with a file sets the
// close's own opening balances input, Start fresh takes it off; a file the
// close does not take refused; past the first close, nothing of the group.
func TestValuationOpening(t *testing.T) {
	s, _ := ifrs17FixtureServer(t, "payout")
	choice, file := vinBlock+":"+openingKey, vinCloseInput+":"+period.RoleOpening
	page := ifrs17Page(t, s)
	r := valuationRowOf(page, choice)
	if r == nil || r["kind"] != vkChoice || r["blank_value"] != reporting.IFRS17OpeningBlank || r["notes"].(map[string]any)[""] != textStartFresh {
		t.Fatalf("the choice: %v", r)
	}
	f := valuationRowOf(page, file)
	if f == nil || f["kind"] != vkFile || f["show_when"].(map[string]any)["values"].([]any)[0] != "given" {
		t.Fatalf("the file: %v", f)
	}
	if got := groupOf(page, choice); got != "Opening at the first close" {
		t.Errorf("its group: %q", got)
	}
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Fatalf("the run: %v", end.Error)
	}
	// An opening balances file the close takes: the balances' columns.
	given := filepath.Join(t.TempDir(), "opening.csv")
	if err := os.WriteFile(given, []byte(strings.Join(period.BalancesHeader, ",")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "bad.csv")
	if err := os.WriteFile(bad, []byte("a,b\n1,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{choice: "given", file: bad}})
	if refused := asList(page["refused"]); len(refused) != 1 || !strings.HasPrefix(refused[0].(map[string]any)["text"].(string), "bad.csv") {
		t.Errorf("a file refused: %v", page["refused"])
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{file: given}})
	if f := valuationRowOf(page, file); f["value_name"] != "opening.csv" || f["error"] != nil {
		t.Errorf("after the save: %v", f)
	}
	_, cur := s.currentClose(mustValuationCtx(t, s, "ifrs17"))
	if closeInputOf(cur, period.RoleOpening) != given {
		t.Errorf("the close's opening: %v", cur)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{choice: nil}})
	_, cur = s.currentClose(mustValuationCtx(t, s, "ifrs17"))
	if closeInputOf(cur, period.RoleOpening) != "" || valuationRowOf(page, file)["value"] != nil {
		t.Errorf("Start fresh kept the file")
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ifrs17", map[string]any{"date": "2026-04-30"})
	page = ifrs17Page(t, s)
	if valuationRowOf(page, choice) != nil || valuationRowOf(page, file) != nil {
		t.Errorf("the group past the first close")
	}
}

// mustValuationCtx is the valuation name's context.
func mustValuationCtx(t *testing.T, s *Server, name string) *valuationCtx {
	t.Helper()
	vc, err := s.valuationContext(name)
	if err != nil {
		t.Fatal(err)
	}
	return vc
}

// IP2c §3.2 before any close: an opening balances file saved makes the
// first close, as New close… would, with the file as its opening.
func TestValuationOpeningBeforeAClose(t *testing.T) {
	s, _ := ifrs17FixtureServer(t, "payout")
	given := filepath.Join(t.TempDir(), "opening.csv")
	if err := os.WriteFile(given, []byte(strings.Join(period.BalancesHeader, ",")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{vinBlock + ":" + openingKey: "given", vinCloseInput + ":" + period.RoleOpening: given}})
	if refused := asList(page["refused"]); len(refused) != 0 {
		t.Fatalf("refused: %v", refused)
	}
	vc := mustValuationCtx(t, s, "ifrs17")
	if _, cur := s.currentClose(vc); closeInputOf(cur, period.RoleOpening) != given || !cur.Open() {
		t.Errorf("the first close: %v", cur)
	}
	if f := valuationRowOf(page, vinCloseInput+":"+period.RoleOpening); f["value_name"] != "opening.csv" {
		t.Errorf("the row: %v", f)
	}
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Errorf("the run on it: %v", end.Error)
	}
	if _, cur := s.currentClose(mustValuationCtx(t, s, "ifrs17")); closeInputOf(cur, period.RoleOpening) != given {
		t.Errorf("the run dropped the opening")
	}
}

// IP2c §2.5: New close… does not carry the actuals file forward: the new
// close's row is blank, the first close's entry keeps its file.
func TestValuationActualsNotCarried(t *testing.T) {
	s, dir := ifrs17FixtureServer(t, "")
	in := vinClose + ":" + reporting.ActualsKey
	file := filepath.Join(dir, "q1.csv")
	if err := os.WriteFile(file, []byte("line,item,amount\nterm,premiums,1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{in: file}})
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Fatalf("the run: %v", end.Error)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ifrs17", map[string]any{"date": "2026-04-30"})
	if r := valuationRowOf(ifrs17Page(t, s), in); r["value"] != nil {
		t.Errorf("the new close's actuals: %v", r)
	}
	text, _ := os.ReadFile(filepath.Join(dir, "valuations", "ifrs17.yaml"))
	if !strings.Contains(string(text), "actuals: ../q1.csv") || !strings.Contains(string(text), "2026-04-30: {market: ../market/2026-04-30.yaml}") {
		t.Errorf("the first close's entry:\n%s", text)
	}
}

// IP2c §2.2, §2.3 on the two-entity model: each valuation's template and
// "What the file gives" list only the products of the legal entities it
// covers, in scope, under its own blocks.
func TestValuationActualsCoveredOnly(t *testing.T) {
	s, dir := ifrsTwoServer(t)
	for name, want := range map[string][]string{"dec_ifrs17": {"term", "wl", "term_coins"}, "mar_ifrs17": {"term_m", "spia_m"}} {
		vc := mustValuationCtx(t, s, name)
		text := string(actualsTemplate(s, vc).Data)
		var got []string
		for _, l := range strings.Split(strings.TrimPrefix(text, string(reporting.ActualsTemplate)), "\n") {
			if p, _, ok := strings.Cut(l, ",,"); ok && !slices.Contains(got, p) {
				got = append(got, p)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s's template: %v, want %v", name, got, want)
		}
		// What the file gives, with a file naming every product of the model.
		every := filepath.Join(dir, name+"_actuals.csv")
		if err := os.WriteFile(every, []byte("line,item,amount\nterm,premiums,1\nwl,premiums,1\nterm_coins,premiums,1\nterm_m,premiums,1\nspia_m,premiums,1\nwl_out,premiums,1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		page := reportingOK(t, s, "POST", "/api/valuation?name="+name, map[string]any{"values": map[string]any{vinClose + ":" + reporting.ActualsKey: every}})
		var lines []string
		for _, l := range valuationRowOf(page, vinComputed+":"+actualsGivenKey)["value"].(map[string]any)["lines"].([]any) {
			lines = append(lines, l.(map[string]any)["label"].(string))
		}
		// A block of one product (term_coins's) has no heading; its line
		// comes first.
		wantLines := map[string]string{"dec_ifrs17": "term_coins,dec_life,term,wl", "mar_ifrs17": "mar_life,term_m,spia_m"}[name]
		if strings.Join(lines, ",") != wantLines {
			t.Errorf("%s's table: %v, want %s", name, lines, wantLines)
		}
	}
}
