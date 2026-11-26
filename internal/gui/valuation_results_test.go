package gui

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// resultsOf is GET /api/valuation's results for name, decoded.
func resultsOf(t *testing.T, s *Server, name string) valuationResults {
	t.Helper()
	page := reportingOK(t, s, "GET", "/api/valuation?name="+name, nil)
	raw, _ := json.Marshal(page["results"])
	var r valuationResults
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// resultsLineOf is the table's line of kind for name.
func resultsLineOf(t *testing.T, r valuationResults, kind, name string) resultsLine {
	t.Helper()
	for _, l := range r.Lines {
		if l.Kind == kind && l.Name == name {
			return l
		}
	}
	t.Fatalf("no %s line for %s: %+v", kind, name, r.Lines)
	return resultsLine{}
}

// closeBalancesOf are a run close's balances (balances.run.csv) by
// "<block>/<name>"; an open close's folder is "<date>.tmp".
func closeBalancesOf(t *testing.T, closes, date string) map[string]float64 {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(closes, date+"*", "balances.run.csv"))
	if len(found) != 1 {
		t.Fatalf("the close's balances: %v", found)
	}
	f, err := os.Open(found[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, r := range rows[1:] {
		v, err := strconv.ParseFloat(r[6], 64)
		if err != nil {
			t.Fatal(err)
		}
		out[r[2]+"/"+r[4]] = v
	}
	return out
}

// cellIs reports whether a cell holds want exactly (as the engine wrote
// it), written as Results writes it.
func cellIs(c resultsCell, want float64) bool {
	return c.Value != nil && *c.Value == want && c.Text == resultsAmount(&want).Text
}

// Results on the EBS fixture's close: never run, one sentence and
// nothing else; run, each block's best estimate liability, lapse cost,
// risk margin and technical provisions and the entity's total are the
// close's own balances, the standard block's lapse cost a dash (no value,
// never zero); the scenario-based block's nine scenarios are the fixture's
// expected values with scenario 4 binding, its best estimate liability the
// binding one's; what the solve left out the expected 25,000,000; the
// subtitle says when it ran; the run's lines are under This run without
// the basis's note.
func TestValuationResultsEBS(t *testing.T) {
	s, dir := valuationServer(t, false)
	if r := resultsOf(t, s, "ebs"); r.Empty != resultsNeverRun || len(r.Lines) > 0 || len(r.Scenarios) > 0 {
		t.Fatalf("never run: %+v", r)
	}
	ebsCloseMade(t, dir, "ebs")
	if r := resultsOf(t, s, "ebs"); r.Empty != resultsNeverRun {
		t.Fatalf("a close made, not run: %+v", r)
	}
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	r := resultsOf(t, s, "ebs")
	if r.Empty != "" || len(r.Missing) != 0 {
		t.Fatalf("after the run: %+v", r)
	}
	want := []string{"Block", "Method", "Best estimate liability", "Lapse cost", "Risk margin", "Technical provisions"}
	if !reflect.DeepEqual(r.Columns, want) {
		t.Fatalf("columns %q", r.Columns)
	}
	bal := closeBalancesOf(t, filepath.Join(dir, "reporting/periods"), "2026-01-31")
	deal := resultsLineOf(t, r, "block", "deal_7")
	for i, n := range []string{"bel", "lapc", "rm", "tp"} {
		if !cellIs(deal.Cells[i], bal["deal_7/"+n]) {
			t.Errorf("deal_7 %s: %+v, the close's %v", n, deal.Cells[i], bal["deal_7/"+n])
		}
	}
	gen := resultsLineOf(t, r, "block", "general")
	if deal.Method != "Scenario-based" || gen.Method != "Standard" {
		t.Errorf("methods %q %q", deal.Method, gen.Method)
	}
	if gen.Cells[1].Value != nil || gen.Cells[1].Text != resultsDash || !cellIs(gen.Cells[0], bal["general/bel"]) || !cellIs(gen.Cells[3], bal["general/tp"]) {
		t.Errorf("the standard block: %+v", gen.Cells)
	}
	if tot := resultsLineOf(t, r, "total", "reinsurer_a"); tot.Label != "reinsurer_a" || tot.Cells[3].Value == nil || *tot.Cells[3].Value != bal["deal_7/tp"]+bal["general/tp"] {
		t.Errorf("the entity's total: %+v", tot)
	}
	// The fixture's frozen values (testdata/reporting/ebs/expected.yaml).
	exp := map[string]float64{}
	raw, err := os.ReadFile(filepath.Join(dir, "expected.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(line, ": ")
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); ok && err == nil {
			exp[k] = f
		}
	}
	if !cellIs(deal.Cells[0], exp["bel_deal_7"]) || !cellIs(deal.Cells[1], exp["lapc_deal_7"]) {
		t.Errorf("deal_7 against expected.yaml: %+v %+v", deal.Cells[0], deal.Cells[1])
	}
	if len(r.Scenarios) != 1 {
		t.Fatalf("scenario-based blocks: %+v", r.Scenarios)
	}
	sc := r.Scenarios[0]
	if sc.Heading != "Scenario-based approach · deal_7" {
		t.Errorf("the scenarios' heading as served: %q", sc.Heading)
	}
	if sc.Block != "deal_7" || len(sc.Rows) != int(exp["scenario_count"]) || sc.Line != "The best estimate liability is the greatest of the nine." {
		t.Fatalf("the scenarios: %+v", sc)
	}
	for _, row := range sc.Rows {
		if row.Binding != (row.Number == int(exp["binding"])) {
			t.Errorf("scenario %d binding %v", row.Number, row.Binding)
		}
		if row.Binding && (row.Value == nil || *row.Value != exp["bel_deal_7"]) {
			t.Errorf("the binding scenario's value: %+v", row)
		}
	}
	if sc.Rows[0].Name != "(a) base" || sc.Holdings != "1 holding and 25,000,000.00 of market value left out as not eligible" || exp["excluded_assets"] != 25_000_000 {
		t.Errorf("names and holdings: %q %q", sc.Rows[0].Name, sc.Holdings)
	}
	if len(r.ThisRun) == 0 || !strings.Contains(strings.Join(r.ThisRun, "\n"), "still in force at the horizon") || strings.Contains(strings.Join(r.ThisRun, "\n"), yamlx.UnvettedNote) {
		t.Errorf("This run: %q", r.ThisRun)
	}
	// What was left out is said once, beside the block's scenarios (QA 1).
	if strings.Contains(strings.Join(r.ThisRun, "\n"), "not eligible") {
		t.Errorf("This run repeats the holdings left out: %q", r.ThisRun)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if sub := page["sections"].([]any)[0].(map[string]any)["subtitle"].(string); !strings.HasPrefix(sub, "Valuation date 2026-01-31 · ran 20") || !strings.HasSuffix(sub, " · up to date") {
		t.Errorf("the subtitle: %q", sub)
	}
}

// A valuation of two entities groups each entity's blocks and total under
// its name; of two valuations, running one leaves the other's Results as
// they were.
func TestValuationResultsTwoEntities(t *testing.T) {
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
	r := resultsOf(t, s, "both")
	var shape []string
	for _, l := range r.Lines {
		shape = append(shape, l.Kind+":"+l.Label)
	}
	if strings.Join(shape, " ") != "entity:reinsurer_a block:deal_7 total:Total entity:company_b block:general total:Total" {
		t.Fatalf("grouped by entity: %v", shape)
	}
	bal := closeBalancesOf(t, filepath.Join(dir, "reporting/both_closes"), "2026-01-31")
	if l := resultsLineOf(t, r, "block", "general"); !cellIs(l.Cells[3], bal["general/tp"]) {
		t.Errorf("general: %+v", l.Cells)
	}

	// Two valuations, life and re: re run again leaves life's Results.
	if err := os.WriteFile(model, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"life", "re"} {
		ebsCloseMade(t, dir, name)
		if end := runValuationOf(t, s, name); end.Error != "" {
			t.Fatalf("%s: %+v", name, end)
		}
	}
	life := resultsOf(t, s, "life")
	if len(life.Lines) != 2 || life.Lines[0].Name != "general" {
		t.Fatalf("life: %+v", life.Lines)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=re", map[string]any{"values": map[string]any{"setting:coc_rate": 0.05}})
	if end := runValuationOf(t, s, "re"); end.Error != "" {
		t.Fatalf("re again: %+v", end)
	}
	if again := resultsOf(t, s, "life"); !reflect.DeepEqual(again, life) {
		t.Errorf("life's Results moved with re's run:\n%+v\n%+v", again, life)
	}
}

// A run from a scenario file: the scenarios by the file's names, the
// count line the file's count.
func TestValuationResultsScenarioFile(t *testing.T) {
	s, dir := valuationServer(t, false)
	write := func(rel, text string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("reporting/scenarios/three.csv", "scenario,time,1y,10y,30y\n1,0,0.03,0.04,0.045\n2,0,0.02,0.03,0.035\n3,0,0.04,0.05,0.055\n")
	write("reporting/scenarios/three.yaml", "name: three\nfile: {path: three.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n  - {tenor: 10y, column: 10y}\n  - {tenor: 30y, column: 30y}\n")
	market, _ := os.ReadFile(filepath.Join(dir, "reporting/market.yaml"))
	write("reporting/market.yaml", string(market)+"shock_sets:\n  bma_sba: {file: scenarios/three.yaml}\n")
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	r := resultsOf(t, s, "ebs")
	if len(r.Scenarios) != 1 || len(r.Scenarios[0].Rows) != 3 || r.Scenarios[0].Line != "The best estimate liability is the greatest of the three." {
		t.Fatalf("the scenarios: %+v", r.Scenarios)
	}
	for _, row := range r.Scenarios[0].Rows {
		if !strings.HasSuffix(row.Name, " of three.csv") {
			t.Errorf("scenario %d's name is not the file's: %q", row.Number, row.Name)
		}
	}
}

// A blank risk-free curve, a blank modified ECR and a cost of capital
// rate the file gives none for: the values they leave not calculated are
// dashes (never zero), and the note names each, linking to the section
// where it is entered.
func TestValuationResultsBlankInputs(t *testing.T) {
	s, dir := valuationServer(t, false)
	setup := filepath.Join(dir, "reporting/setup.yaml")
	raw, _ := os.ReadFile(setup)
	text := string(raw)
	for _, cut := range []string{"  sba_curve: rf\n", "  coc_rate: 0.06\n", "    ecr: {entities: {reinsurer_a: 5000}}\n"} {
		if !strings.Contains(text, cut) {
			t.Fatalf("the fixture's %q moved", cut)
		}
		text = strings.Replace(text, cut, "", 1)
	}
	if err := os.WriteFile(setup, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	r := resultsOf(t, s, "ebs")
	links := map[string]string{}
	for _, m := range r.Missing {
		links[m.Text] = m.Href
	}
	var curve, capital bool
	for text, href := range links {
		curve = curve || strings.HasPrefix(text, "Risk-free curve") && href == "#/valuation/ebs/scenarios"
		capital = capital || (strings.HasPrefix(text, "Modified ECR") || strings.HasPrefix(text, "Cost of capital rate")) && href == "#/valuation/ebs/capital"
	}
	if !curve || !capital {
		t.Fatalf("the note's lines: %+v", r.Missing)
	}
	// Each sentence as it is shown, with its link's words, from the
	// server (QA 1).
	for _, m := range r.Missing {
		want := map[string]string{"#/valuation/ebs/scenarios": "Scenarios and rates ›", "#/valuation/ebs/capital": "Capital ›"}[m.Href]
		if !strings.HasSuffix(m.Text, ".") || m.Link != want {
			t.Errorf("a note's line as served: %+v", m)
		}
	}
	for _, l := range r.Lines {
		for i, c := range l.Cells {
			if c.Value == nil && c.Text != resultsDash {
				t.Errorf("%s cell %d: %+v", l.Name, i, c)
			}
		}
	}
	deal := resultsLineOf(t, r, "block", "deal_7")
	if deal.Cells[0].Value != nil || deal.Cells[2].Value != nil || deal.Cells[3].Value != nil {
		t.Errorf("deal_7 with no risk-free curve and no risk margin: %+v", deal.Cells)
	}
}

// A later close run while the earlier one is not signed off (sign-off is
// not on the pages, P1): the run's log says the opening is not
// calculated, as VP3a has it, but Results says nothing of it: the opening
// is no figure it shows and no valuation page has an input for it (QA 1).
// Its figures and the carried values' lines are shown.
func TestValuationResultsLaterClose(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the first run: %+v", end)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})
	end := runValuationOf(t, s, "ebs")
	if end.Error != "" || !strings.Contains(end.Log, "The 2026-01-31 close before it has not been signed off") {
		t.Fatalf("the later close's run and its log: %+v", end)
	}
	r := resultsOf(t, s, "ebs")
	if len(r.Missing) != 0 {
		t.Errorf("the note on a later close: %+v", r.Missing)
	}
	this := strings.Join(r.ThisRun, "\n")
	if strings.Contains(this, "signed") || !strings.Contains(this, "Modified ECR carried from 2026-01-31.") {
		t.Errorf("This run on a later close: %q", r.ThisRun)
	}
	if len(r.Lines) != 3 || resultsLineOf(t, r, "block", "deal_7").Cells[3].Value == nil {
		t.Errorf("the later close's figures: %+v", r.Lines)
	}
}

// A run stopped after the close took its inputs: the close's results are
// not its last run's whole result, so none is shown, only the sentence
// saying the last run was stopped; a run to its end shows them again.
func TestValuationResultsStopped(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the first run: %+v", end)
	}
	prev := valuationRunTaken
	valuationRunTaken = func(context.Context) { go func() { time.Sleep(300 * time.Millisecond); s.run.stop() }() }
	end := runValuationOf(t, s, "ebs")
	valuationRunTaken = prev
	if end.Stopped == "" {
		t.Fatalf("the run was not stopped: %+v", end)
	}
	r := resultsOf(t, s, "ebs")
	if r.Empty != "Its last run was stopped, so no results are shown. Run it again to see them." || len(r.Lines) > 0 || len(r.Scenarios) > 0 || len(r.Missing) > 0 {
		t.Fatalf("after the stop: %+v", r)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if sub := page["sections"].([]any)[0].(map[string]any)["subtitle"]; sub != "Valuation date 2026-01-31 · out of date · its last run was stopped" {
		t.Errorf("the subtitle after the stop: %q", sub)
	}
	if end = runValuationOf(t, s, "ebs"); end.Error != "" || end.Stopped != "" {
		t.Fatalf("the run after: %+v", end)
	}
	if r = resultsOf(t, s, "ebs"); r.Empty != "" || len(r.Lines) != 3 {
		t.Fatalf("after a complete run: %+v", r)
	}
}
