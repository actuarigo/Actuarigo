package gui

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// UP2d §1.1, §1.6, §3.1: a US statutory valuation's three tables of the
// close are the standard table field on their declared shapes, drawn and
// edited within the page, read from the asset rules the close runs under
// (the fixture's one standing file); the spreads the default cost reads a
// pointer to Reinvestment; the company strategy each block's own, linking
// to Structure › Entities.
func TestUP2dCloseTablesRead(t *testing.T) {
	s, dir := usStatServer(t)
	page := usStatPage(t, s, "a_stat")
	for key, want := range map[string]struct{ file, shape, name string }{
		"close_table:replace.defaults.baseline_table":         {"naic/2026-01-31/table_a.csv", tableCostWAL, "#table_a"},
		"close_table:replace.defaults.current_spread_table":   {"naic/2026-01-31/tables_f_g.csv", tableSpreadWAL, "#tables_f_g"},
		"close_table:replace.defaults.long_term_spread_table": {"naic/2026-01-31/tables_h_i.csv", tableSpreadWAL, "#tables_h_i"},
	} {
		rows, headings := usStatRows(page, key)
		if len(rows) != 1 {
			t.Fatalf("%s: %d rows", key, len(rows))
		}
		r := rows[0]
		if r["value"] != filepath.Join(dir, want.file) || r["table_shape"] != want.shape || r["in_page"] != true || r["value_name"] != want.name || r["plain"] != nil || r["error"] != nil {
			t.Errorf("%s: %v", key, r)
		}
		if nt, _ := r["new_table"].(string); !strings.HasPrefix(nt, filepath.Join(dir, "a", "a_stat", "asset_rules", "2026-01-31")+string(filepath.Separator)) {
			t.Errorf("%s: a new table at %q", key, nt)
		}
		if !strings.HasSuffix(headings[0], " at 2026-01-31") {
			t.Errorf("%s: under %q", key, headings[0])
		}
	}
	see, _ := usStatRows(page, "see:close_table:replace.defaults.current_spread_table")
	if len(see) != 1 || see[0]["value"] != "#tables_f_g · #tables_h_i" || see[0]["href"] != "reinvestment" || see[0]["kind"] != "see" {
		t.Errorf("the spreads the default cost reads: %v", see)
	}
	co, _ := usStatRows(page, "text:company_strategy")
	if len(co) != 1 || co[0]["value"] != "Each block's own" || co[0]["href"] != "#/structure/entities" || co[0]["kind"] != "linked" {
		t.Errorf("the company strategy: %v", co)
	}
	// Copy from another valuation… is the SBA asset rules': not offered
	// here, though b_stat is on the basis.
	if from, _ := page["copy_from"].([]any); len(from) != 0 || page["copy_note"] != nil {
		t.Errorf("copy from: %v %v", page["copy_from"], page["copy_note"])
	}
	// A two-way choice the file holds as a yes or no is its option's value.
	var saved map[string]any
	doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"block:us_stat.vm20.elections.alt_strategy_demonstrated": "true"}}, &saved)
	if alt, _ := usStatRows(saved, "block:us_stat.vm20.elections.alt_strategy_demonstrated"); len(alt) != 1 || alt[0]["value"] != "true" {
		t.Errorf("the alternative strategy, demonstrated: %v", alt)
	}
	// EBS's pointer, read through the same place, is as it was.
	if rm, _ := usStatRows(page, "see:rm_curve"); len(rm) != 0 {
		t.Errorf("a US statutory valuation shows EBS's risk margin curve: %v", rm)
	}
}

// UP2d §1.2 to §1.5 and §4.2: a table saved on the current close goes into
// the close's own asset rules, written by the program beside the
// valuation's file and named in the close's entry; the standing file is
// never written; the other two tables stay set; two tables in one save;
// every table blank gives the chapter's built-in rules.
func TestUP2dCloseTableSaves(t *testing.T) {
	s, dir := usStatServer(t)
	aFile := filepath.Join(dir, "a", "valuation.yaml")
	standing := filepath.Join(dir, "a", "asset_rules.yaml")
	standingBefore, _ := os.ReadFile(standing)
	own := filepath.Join(dir, "a", "a_stat", "asset_rules", "2026-01-31.yaml")
	save := func(values map[string]any) map[string]any {
		t.Helper()
		var page map[string]any
		if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": values}, &page); code != http.StatusOK {
			t.Fatalf("save %v: %d %v", values, code, page)
		}
		return page
	}
	values := func(page map[string]any) [3]any {
		var out [3]any
		for i, k := range []string{"baseline_table", "current_spread_table", "long_term_spread_table"} {
			rows, _ := usStatRows(page, "close_table:replace.defaults."+k)
			out[i] = rows[0]["value"]
		}
		return out
	}
	t26, t27 := filepath.Join(dir, "naic", "2026-01-31"), filepath.Join(dir, "naic", "2027-01-31")
	page := save(map[string]any{"close_table:replace.defaults.baseline_table": filepath.Join(t27, "table_a.csv")})
	if got := values(page); got != [3]any{filepath.Join(t27, "table_a.csv"), filepath.Join(t26, "tables_f_g.csv"), filepath.Join(t26, "tables_h_i.csv")} {
		t.Errorf("after saving Table A: %v", got)
	}
	raw, _ := os.ReadFile(aFile)
	if !bytes.Contains(raw, []byte("asset_rules: a_stat/asset_rules/2026-01-31.yaml")) || !bytes.Contains(raw, []byte("asset_rules: asset_rules.yaml")) {
		t.Errorf("the valuation's file:\n%s", raw)
	}
	rules, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yamlx.Decode(rules, &doc); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"replace.defaults.method": "vm20", "replace.defaults.baseline_table": "../../../naic/2027-01-31/table_a.csv",
		"replace.defaults.current_spread_table": "../../../naic/2026-01-31/tables_f_g.csv", "replace.defaults.long_term_spread_table": "../../../naic/2026-01-31/tables_h_i.csv",
		"replace.spreads.method": "vm20", "replace.spreads.table": "../../../naic/2026-01-31/tables_f_g.csv", "replace.spreads.long_term_table": "../../../naic/2026-01-31/tables_h_i.csv",
	} {
		if got := lookupPath(doc, k); got != want {
			t.Errorf("the close's rules: %s %v, want %s\n%s", k, got, want, rules)
		}
	}
	if after, _ := os.ReadFile(standing); !bytes.Equal(after, standingBefore) {
		t.Error("the standing asset rules file was written")
	}
	// Two tables in one save: the close's own file, rewritten in place.
	page = save(map[string]any{"close_table:replace.defaults.current_spread_table": filepath.Join(t27, "tables_f_g.csv"), "close_table:replace.defaults.long_term_spread_table": filepath.Join(t27, "tables_h_i.csv")})
	if got := values(page); got != [3]any{filepath.Join(t27, "table_a.csv"), filepath.Join(t27, "tables_f_g.csv"), filepath.Join(t27, "tables_h_i.csv")} {
		t.Errorf("after saving F to I: %v", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(own)); len(entries) != 1 {
		t.Errorf("the close's folder: %v", entries)
	}
	// A table of another shape is refused in words, the rest kept.
	var refused map[string]any
	doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"close_table:replace.defaults.baseline_table": filepath.Join(t26, "tables_f_g.csv")}}, &refused)
	if r, _ := refused["refused"].([]any); len(r) != 1 || !strings.Contains(r[0].(map[string]any)["text"].(string), "is not a table of default costs") {
		t.Errorf("a spread table as Table A: %v", refused["refused"])
	}
	// One blank: the others stay; the spreads with no current table are
	// each block's own.
	page = save(map[string]any{"close_table:replace.defaults.current_spread_table": nil})
	if got := values(page); got != [3]any{filepath.Join(t27, "table_a.csv"), nil, filepath.Join(t27, "tables_h_i.csv")} {
		t.Errorf("after blanking F and G: %v", got)
	}
	rules, _ = os.ReadFile(own)
	if bytes.Contains(rules, []byte("spreads:")) {
		t.Errorf("no current spreads, the rules:\n%s", rules)
	}
	// All three blank: the chapter's built-in rules, the close's entry
	// blank so the standing file's tables are not read.
	page = save(map[string]any{"close_table:replace.defaults.baseline_table": nil, "close_table:replace.defaults.long_term_spread_table": nil})
	if got := values(page); got != [3]any{nil, nil, nil} {
		t.Errorf("all blank: %v", got)
	}
	vc, err := s.valuationContext("a_stat")
	if err != nil {
		t.Fatal(err)
	}
	if p, from := s.closeRules(vc); p != "" || from != "2026-01-31" {
		t.Errorf("all blank, the close reads %q from %q", p, from)
	}
}

func TestCloseTableASavePreservesOwnReinvestmentSpreads(t *testing.T) {
	s, dir := usStatServer(t)
	a := filepath.Join(dir, "a")
	valuation := filepath.Join(a, "valuation.yaml")
	raw, err := os.ReadFile(valuation)
	if err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(a, "asset_rules.yaml")
	body, err := os.ReadFile(rules)
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(a, "own_rules.yaml")
	body = bytes.Replace(body, []byte(", current_spread_table: ../naic/2026-01-31/tables_f_g.csv, long_term_spread_table: ../naic/2026-01-31/tables_h_i.csv"), nil, 1)
	if err := os.WriteFile(own, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(valuation, append(raw, []byte("    us_stat:\n      vm20:\n        asset_rules: own_rules.yaml\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"close_table:" + closeCostTable: filepath.Join(dir, "naic", "2027-01-31", "table_a.csv")}
	var page map[string]any
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": values}, &page); code != http.StatusOK {
		t.Fatalf("Table A save: %d %v", code, page)
	}
	var saved map[string]any
	if _, err := yamlx.Load(own, &saved); err != nil {
		t.Fatal(err)
	}
	if got := lookupPath(saved, closeCostTable); got != "../naic/2027-01-31/table_a.csv" {
		t.Errorf("saved Table A = %v", got)
	}
	if got := lookupPath(saved, "replace.spreads.table"); got != "../naic/2026-01-31/tables_f_g.csv" {
		t.Errorf("saved reinvestment spreads = %v", got)
	}
}

// UP2d §1.3 and §4.4 to §4.5 on the API: New close… carries the tables
// forward (the same files); a table saved on the new close leaves the
// first close's alone. The asset split is drawn on entity a's valuation
// (a block with both reserve methods) and not on entity b's; typed shares,
// the alternative strategy demonstrated and every table blank, run: the
// split is the typed one, the alternative is not run, and the close's
// information says the tables are blank in words.
func TestUP2dNewCloseAndRun(t *testing.T) {
	s, dir := usStatServer(t)
	aFile := filepath.Join(dir, "a", "valuation.yaml")
	raw, _ := os.ReadFile(aFile)
	// A short horizon, as the fixture's tests of several closes run.
	if err := os.WriteFile(aFile, bytes.Replace(raw, []byte("horizon_years: 60"), []byte("horizon_years: 3"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if b := usStatPage(t, s, "b_stat"); hasInput(b, "block:us_stat.asset_split.driver") || hasInput(b, "see:market:curves.asset_split") {
		t.Error("entity b's valuation draws the starting asset split")
	}
	if a := usStatPage(t, s, "a_stat"); !hasInput(a, "block:us_stat.asset_split.driver") || !hasInput(a, "block:us_stat.asset_split.shares.vm20") {
		t.Error("entity a's valuation has no starting asset split")
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": "2026-01-31"})
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": "2027-01-31"})
	page := usStatPage(t, s, "a_stat")
	t26, t27 := filepath.Join(dir, "naic", "2026-01-31"), filepath.Join(dir, "naic", "2027-01-31")
	rows, headings := usStatRows(page, "close_table:replace.defaults.baseline_table")
	if page["date"] != "2027-01-31" || rows[0]["value"] != filepath.Join(t26, "table_a.csv") || headings[0] != "Default costs at 2027-01-31" {
		t.Fatalf("the new close's Table A: %v under %v", rows, headings)
	}
	var saved map[string]any
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{"close_table:replace.defaults.baseline_table": filepath.Join(t27, "table_a.csv")}}, &saved); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, saved)
	}
	raw, _ = os.ReadFile(aFile)
	setup, err := period.LoadValuation(mustSettings(t, s), "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	if p, _, _ := setup.CloseAssetRules("2027-01-31", "vm20"); p != filepath.Join(dir, "a", "a_stat", "asset_rules", "2027-01-31.yaml") {
		t.Errorf("the new close's rules %q:\n%s", p, raw)
	}
	if _, _, given := setup.CloseAssetRules("2026-01-31", "vm20"); given {
		t.Errorf("the first close's entry names rules:\n%s", raw)
	}

	// The new close's own scenario files (a new close carries no dated
	// set, UP2e), saved on their own (Scenarios and rates).
	goes := filepath.Join(dir, "goes", "2027-01-31")
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{
		"market:shock_sets.vm20_exclusion":     filepath.Join(goes, "goes_exclusion_test_20270131.csv"),
		"market:shock_sets.vm20_deterministic": filepath.Join(goes, "goes_exclusion_test_20270131.csv"),
		"market:shock_sets.vm20_stochastic":    filepath.Join(goes, "goes_stochastic_20270131.csv")}}, &saved); code != http.StatusOK {
		t.Fatalf("the scenario files: %d %v", code, saved)
	}
	// Typed shares, the alternative demonstrated, every table blank: run.
	values := map[string]any{"block:us_stat.asset_split.driver": "specified", "block:us_stat.asset_split.shares.legacy": "1", "block:us_stat.asset_split.shares.vm20": "3",
		"block:us_stat.vm20.elections.alt_strategy_demonstrated": "true",
		"close_table:replace.defaults.baseline_table":            nil, "close_table:replace.defaults.current_spread_table": nil, "close_table:replace.defaults.long_term_spread_table": nil}
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": values}, &saved); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, saved)
	}
	end := runValuationOf(t, s, "a_stat")
	if end.Error != "" || end.Stopped != "" {
		t.Fatalf("the run: %+v", end)
	}
	closeDir := ""
	if idx, err := period.Scan(filepath.Join(dir, "a", "closes")); err == nil {
		for _, e := range idx.Periods {
			if e.Date == "2027-01-31" {
				closeDir = e.Dir
			}
		}
	}
	split, err := rungraph.ReadScalars(filepath.Join(closeDir, period.ResultsFolder), "us_stat/asset_split/block=a_term")
	if err != nil {
		t.Fatal(err)
	}
	shares := map[string]float64{}
	for _, sc := range split.Scalars {
		shares[sc.Name] = sc.Value
	}
	if len(shares) != 2 || !nearly(shares["asset_split.legacy"], 0.25) || !nearly(shares["asset_split.vm20"], 0.75) {
		t.Errorf("the split %+v", split.Scalars)
	}
	if o, err := rungraph.ReadScalars(filepath.Join(closeDir, period.ResultsFolder), "us_stat/vm20.dr_alt/unit=a_term/term"); err == nil && o.NotComputed == "" && len(o.Scalars) > 0 {
		t.Errorf("demonstrated, the alternative ran: %+v", o)
	}
	if o, err := rungraph.ReadScalars(filepath.Join(closeDir, period.ResultsFolder), "us_stat/vm20.dr/unit=a_term/term"); err != nil || len(o.Scalars) == 0 {
		t.Errorf("the company strategy's deterministic reserve: %+v %v", o, err)
	}
	req, err := os.ReadFile(filepath.Join(closeDir, period.RequirementsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"no file is given for NAIC Table A, the baseline annual default costs", "no file is given for NAIC Tables F and G", "no file is given for NAIC Tables H and I"} {
		if !bytes.Contains(req, []byte(want)) {
			t.Errorf("the close's information has no %q:\n%s", want, req)
		}
	}
}

// hasInput reports whether the page has a row of input.
func hasInput(page map[string]any, input string) bool {
	rows, _ := usStatRows(page, input)
	return len(rows) > 0
}

func nearly(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

// mustSettings are the server's model's settings.
func mustSettings(t *testing.T, s *Server) projection.Settings {
	t.Helper()
	vc, err := s.valuationContext("a_stat")
	if err != nil {
		t.Fatal(err)
	}
	return vc.set
}
