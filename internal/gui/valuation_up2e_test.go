package gui

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// usStatRow is the one row of input on a_stat's page.
func usStatRow(t *testing.T, page map[string]any, input string) map[string]any {
	t.Helper()
	rows, _ := usStatRows(page, input)
	if len(rows) != 1 {
		t.Fatalf("%s: %d rows", input, len(rows))
	}
	return rows[0]
}

// up2eSave posts values to a_stat and answers the page after it.
func up2eSave(t *testing.T, s *Server, values map[string]any) map[string]any {
	t.Helper()
	page := map[string]any{}
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": values}, &page); code != http.StatusOK {
		t.Fatalf("save %v: %d %v", values, code, page)
	}
	return page
}

const (
	inExclusion     = "market:shock_sets.vm20_exclusion"
	inDeterministic = "market:shock_sets.vm20_deterministic"
	inStochastic    = "market:shock_sets.vm20_stochastic"
	inSplitCurve    = "market:curves.asset_split"
)

// UP2e §1: the three scenario files of the close, read from the files by
// the server: each file's name, its start date and how many scenarios
// the row's set holds; rows 1 and 2 the same file; the deterministic row
// offering the exclusion test row's file first; a file
// for another date one quiet line; cleared, the row's blank, the rest of
// the market file as it was; a file that cannot be read refused alone.
func TestUSStatScenarioFiles(t *testing.T) {
	s, dir := usStatServer(t)
	page := usStatPage(t, s, "a_stat")
	for input, want := range map[string][2]string{
		inExclusion:     {"goes_exclusion_test_20260131.csv", "The 16 prescribed scenarios · 16 scenarios · starting 2026-01-31"},
		inDeterministic: {"goes_exclusion_test_20260131.csv", "Scenario 12. Usually in the exclusion test file. · Scenario 12 of the file's 16 · starting 2026-01-31"},
		inStochastic:    {"goes_stochastic_20260131.csv", "The prescribed stochastic set · 3 scenarios · starting 2026-01-31"},
	} {
		r := usStatRow(t, page, input)
		if r["value_name"] != want[0] || r["small"] != want[1] || r["note"] != nil || r["error"] != nil || r["kind"] != vkDatedScenarios || r["plain"] != nil {
			t.Errorf("%s: %v", input, r)
		}
	}
	if a, b := usStatRow(t, page, inExclusion)["value"], usStatRow(t, page, inDeterministic)["value"]; a != b || a == nil {
		t.Errorf("rows 1 and 2: %v and %v, want the same file", a, b)
	}
	labels := func(r map[string]any) (out []string) {
		for _, o := range r["options"].([]any) {
			out = append(out, o.(map[string]any)["label"].(string))
		}
		return out
	}
	if got := labels(usStatRow(t, page, inDeterministic)); !slices.Equal(got, []string{"Same file as the exclusion test scenarios", "Choose a file…", "No file"}) {
		t.Errorf("the deterministic row's choices: %v", got)
	}
	if got := labels(usStatRow(t, page, inStochastic)); !slices.Equal(got, []string{"Choose a file…", "No file"}) {
		t.Errorf("the stochastic row's choices: %v", got)
	}

	// The deterministic row on another file: it offers the exclusion test
	// file first; a file of another date says so in one line.
	later := filepath.Join(dir, "goes", "2027-01-31", "goes_exclusion_test_20270131.csv")
	page = up2eSave(t, s, map[string]any{inDeterministic: later})
	r := usStatRow(t, page, inDeterministic)
	if r["note"] != "The scenarios start on 2027-01-31; this close is at 2026-01-31." || r["value_name"] != "goes_exclusion_test_20270131.csv" {
		t.Errorf("a file of another date: %v", r)
	}
	if v := r["options"].([]any)[0].(map[string]any)["value"]; v != "same:"+inExclusion {
		t.Errorf("the same file's value %v", v)
	}
	market := filepath.Join(dir, "market", "2026-01-31.yaml")
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if set, _ := snap.ShockSet("vm20_deterministic"); set == nil || set.GOESFile != later || set.GOESSet != "scenario_12" {
		t.Fatalf("the deterministic set: %+v", set)
	}
	// The words of a file picked, not saved yet, are the row's.
	said := map[string]any{}
	if code := doJSON(t, s, http.MethodPost, "/api/valuation/scenario-file?name=a_stat", map[string]any{"path": later, "input": inStochastic}, &said); code != http.StatusOK || said["small"] != "16 scenarios · starting 2027-01-31" || said["line"] != "The scenarios start on 2027-01-31; this close is at 2026-01-31." {
		t.Errorf("a picked file's words: %v", said)
	}

	// Cleared: the row's blank; the other sets and the curve as they were.
	before, _ := os.ReadFile(market)
	page = up2eSave(t, s, map[string]any{inStochastic: nil})
	r = usStatRow(t, page, inStochastic)
	if r["value"] != nil || r["small"] != "The prescribed stochastic set · Blank: The stochastic reserve is not calculated" {
		t.Errorf("the stochastic row cleared: %v", r)
	}
	after, _ := os.ReadFile(market)
	if !bytes.Contains(after, []byte("vm20_stochastic: {}")) || !bytes.Contains(after, []byte("vm20_exclusion: {goes: {file: ../goes/2026-01-31/goes_exclusion_test_20260131.csv, set: exclusion_test}}")) || !bytes.Contains(after, []byte("name: rf")) {
		t.Errorf("the market file after the stochastic set is cleared:\n%s\nwas:\n%s", after, before)
	}

	// A file that cannot be read as published scenarios: refused alone,
	// by its name; nothing written.
	bad := filepath.Join(dir, "blocks.yaml")
	page = map[string]any{}
	before, _ = os.ReadFile(market)
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{inStochastic: bad}}, &page); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, page)
	}
	refused, _ := page["refused"].([]any)
	if len(refused) != 1 || !strings.Contains(refused[0].(map[string]any)["text"].(string), "blocks.yaml cannot be read as published scenarios") {
		t.Errorf("refused: %v", refused)
	}
	if after, _ := os.ReadFile(market); !bytes.Equal(before, after) {
		t.Error("a refused file wrote the market file")
	}
}

// UP2e §1: New close… does not carry the published files: the new close
// gets a market file of its own, the last close's curves in it and its
// scenario sets naming no file; the three rows blank, the last one saying the date
// the last close's files were for; the next date's files picked and saved
// are the new close's alone.
func TestUSStatNewCloseScenarioFiles(t *testing.T) {
	s, dir := usStatServer(t)
	first := filepath.Join(dir, "market", "2026-01-31.yaml")
	firstBefore, _ := os.ReadFile(first)
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": "2027-01-31"})
	page := usStatPage(t, s, "a_stat")
	if page["date"] != "2027-01-31" {
		t.Fatalf("the close %v", page["date"])
	}
	for _, in := range []string{inExclusion, inDeterministic, inStochastic} {
		r := usStatRow(t, page, in)
		want := ""
		if in == inStochastic {
			want = "The last close's files were for 2026-01-31."
		}
		if r["value"] != nil || (r["note"] != nil) != (want != "") || want != "" && r["note"] != want {
			t.Errorf("%s at the new close: %v", in, r)
		}
	}
	market := filepath.Join(dir, "a", "a_stat", "curves", "2027-01-31.yaml")
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatalf("the new close's market file: %v", err)
	}
	if len(snap.ShockSets) != 3 || slices.ContainsFunc(snap.ShockSets, func(x scenarios.ShockSet) bool { return x.GOESFile != "" }) || len(snap.Curves) != 1 || snap.Curves[0].Name != "rf" {
		t.Errorf("the new close's market file: sets %v curves %v", snap.ShockSets, snap.Curves)
	}
	if after, _ := os.ReadFile(first); !bytes.Equal(firstBefore, after) {
		t.Error("the first close's market file changed")
	}
	// The next date's files.
	goes := filepath.Join(dir, "goes", "2027-01-31")
	page = up2eSave(t, s, map[string]any{
		inExclusion:     filepath.Join(goes, "goes_exclusion_test_20270131.csv"),
		inDeterministic: filepath.Join(goes, "goes_exclusion_test_20270131.csv"),
		inStochastic:    filepath.Join(goes, "goes_stochastic_20270131.csv"),
	})
	for _, in := range []string{inExclusion, inDeterministic, inStochastic} {
		if r := usStatRow(t, page, in); r["note"] != nil || !strings.Contains(r["small"].(string), "starting 2027-01-31") {
			t.Errorf("%s with the next date's file: %v", in, r)
		}
	}
	if snap, err = scenarios.LoadSnapshot(market); err != nil || len(snap.ShockSets) != 3 {
		t.Fatalf("the new close's sets: %v %v", snap, err)
	}
	if after, _ := os.ReadFile(first); !bytes.Equal(firstBefore, after) {
		t.Error("the first close's market file changed")
	}
}

// UP2e: an EBS new close writes no market file: its curves and scenario
// file are carried as before (nothing in the folder or the valuation's
// file beyond what New close wrote before UP2e).
func TestEBSNewCloseCarriesScenarios(t *testing.T) {
	s, dir := valuationServer(t, false)
	setup := filepath.Join(dir, "reporting", "setup.yaml")
	raw, _ := os.ReadFile(setup)
	if err := os.WriteFile(setup, []byte(strings.Replace(string(raw), "    ecr: {entities: {reinsurer_a: 5000}}\n", "    ecr: {entities: {reinsurer_a: 5000}}\n    market: market.yaml\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(setup)
	vc, err := s.valuationContext("ebs")
	if err != nil {
		t.Fatal(err)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-03-31"})
	if after, _ := os.ReadFile(setup); !bytes.Equal(before, after) {
		t.Errorf("the valuation's file changed:\n%s", after)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(vc.setup.File), "ebs", "curves")); !os.IsNotExist(err) {
		t.Errorf("a curves folder was written: %v", err)
	}
	vc, _ = s.valuationContext("ebs")
	if path, from, _ := vc.closeMarket(); filepath.Base(path) != "market.yaml" || from != "2026-01-31" {
		t.Errorf("the new close reads %s from %s", path, from)
	}
}

// UP2e §2: the curve for the starting asset split, drawn while the split
// is by present value of liabilities: a table saved names the curve in
// the valuation's file (the page's own name) and the close's market file;
// cleared, the close reads no curve of the name.
func TestUSStatSplitCurve(t *testing.T) {
	s, dir := usStatServer(t)
	table := filepath.Join(dir, "split.csv")
	if err := os.WriteFile(table, []byte("tenor,rate\n1y,0.03\n10y,0.04\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page := usStatPage(t, s, "a_stat")
	r := usStatRow(t, page, inSplitCurve)
	if r["value"] != nil || r["show_when"] == nil || r["table_shape"] != tableCurve || r["plain"] != nil {
		t.Errorf("the curve row before: %v", r)
	}
	page = up2eSave(t, s, map[string]any{"block:us_stat.asset_split.driver": "pv_liability", inSplitCurve: table})
	r = usStatRow(t, page, inSplitCurve)
	if r["value"] != table || r["value_name"] != "#split" || r["small"] != "Spot rates · 2 tenors" {
		t.Errorf("the curve row after: %v", r)
	}
	file, _ := os.ReadFile(filepath.Join(dir, "a", "valuation.yaml"))
	if !bytes.Contains(file, []byte("curve: asset_split")) {
		t.Errorf("the valuation's file:\n%s", file)
	}
	market := filepath.Join(dir, "market", "2026-01-31.yaml")
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snap.Curve("asset_split"); err != nil {
		t.Errorf("the close's curve: %v", err)
	}
	page = up2eSave(t, s, map[string]any{inSplitCurve: nil})
	if r = usStatRow(t, page, inSplitCurve); r["value"] != nil {
		t.Errorf("the curve row cleared: %v", r)
	}
	if snap, _ = scenarios.LoadSnapshot(market); snap != nil {
		if _, err := snap.Curve("asset_split"); err == nil {
			t.Error("the cleared curve is still in the close's market file")
		}
	}
}

// UP2e §4.2: the stochastic file cleared and saved, the close runs to the
// end; the stochastic reserve is not calculated, and the close says so in
// its open requirements, by the set.
func TestUSStatStochasticClearedRun(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	s, dir := usStatServer(t)
	up2eSave(t, s, map[string]any{inStochastic: nil})
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(period.Model{Projection: proj}, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil || len(res.Failed) > 0 {
		t.Fatalf("the run: %v %v", err, res.Failed)
	}
	said := slices.ContainsFunc(res.Open, func(o string) bool {
		return strings.Contains(o, "scenario set market.vm20_stochastic is not built: the market snapshot names no GOES file for it")
	})
	if !said {
		t.Errorf("the close's requirements do not say the stochastic set is missing: %q", res.Open)
	}
}
