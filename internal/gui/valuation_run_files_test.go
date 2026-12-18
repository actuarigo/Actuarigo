package gui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reporting/period"
)

// startValuationRun posts a Run and waits for its end, whether it started
// or stopped at once.
func startValuationRun(t *testing.T, s *Server, name string) valuationRunEnd {
	t.Helper()
	reportingOK(t, s, "POST", "/api/valuation/run?name="+name, map[string]any{})
	var st valuationRunEnd
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		json.Unmarshal(s.call("GET", "/api/run/status", nil).Body.Bytes(), &st)
		if st.Started && !st.Running {
			return st
		}
	}
	t.Fatal("the run did not end")
	return st
}

// The status's reasons: a table outside the model's folder by its name;
// the valuation's asset rules removed by what they are; after a stopped
// run, a later edit named beside it.
func TestValuationStatusReasons(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the first run: %+v", end)
	}
	status := func() string { return homeRows(homeOf(t, s))[0]["status"].(string) }
	table := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(dir))), "tables/USA_Mortality/2015_preneed_basic_alb.csv")
	raw, err := os.ReadFile(table)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(table)
	if got := status(); got != "Out of date · 2015_preneed_basic_alb.csv removed" {
		t.Errorf("a table outside the model's folder removed: %q", got)
	}
	os.WriteFile(table, raw, 0o644)
	rules := filepath.Join(dir, "reporting/sba_asset_rules.yaml")
	rulesRaw, _ := os.ReadFile(rules)
	os.Remove(rules)
	if got := status(); got != "Out of date · the asset rules saved on Assets and Reinvestment removed" {
		t.Errorf("the asset rules removed: %q", got)
	}
	os.WriteFile(rules, rulesRaw, 0o644)
	prev := valuationRunTaken
	valuationRunTaken = func(context.Context) { s.run.stop() }
	end := runValuationOf(t, s, "ebs")
	valuationRunTaken = prev
	if end.Stopped == "" {
		t.Fatalf("the stopped run: %+v", end)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:coc_rate": 0.07}})
	if got := status(); got != "Out of date · its last run was stopped; cost of capital rate changed" {
		t.Errorf("an edit after a stopped run: %q", got)
	}
	// A file removed beside a change: each said as it is (QA 3, 8a).
	os.Remove(filepath.Join(dir, "inforce/term.csv"))
	if got := status(); got != "Out of date · its last run was stopped; cost of capital rate changed; inforce/term.csv removed" {
		t.Errorf("a file removed beside a change: %q", got)
	}
}

// The curves the pages write on Scenarios and rates (VP2d) by what they
// are: a curve's table by its curve's label in the status, the user's
// curves file it is saved into said once with it; a later close's own
// curves file the pages wrote never named by its path; a missing table or
// curves file the run's one stop, before the run, by what it is.
func TestValuationRunPageCurves(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the first run: %+v", end)
	}
	status := func() string { return homeRows(homeOf(t, s))[0]["status"].(string) }
	rf := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	writeCurve(t, rf, "3m,0.025", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": rf}})
	if got := status(); got != "Out of date · risk-free curve changed" {
		t.Errorf("a curve saved from its table: %q", got)
	}
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run after: %+v", end)
	}
	writeCurve(t, rf, "3m,0.026", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	if got := status(); got != "Out of date · risk-free curve changed" {
		t.Errorf("the curve's table edited: %q", got)
	}
	os.Remove(rf)
	end := startValuationRun(t, s, "ebs")
	if end.Error != "The risk-free curve table saved on Scenarios and rates cannot be found" || !end.FileError || strings.Contains(end.Log, "Not calculated") {
		t.Errorf("the curve's table missing: %+v", end)
	}
	writeCurve(t, rf, "3m,0.025", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run with the table back: %+v", end)
	}

	// A later close: its curves carried until a curve is saved there,
	// which writes its own curves file beside the valuation's.
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-02-28"})
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the later close: %+v", end)
	}
	rf2 := filepath.Join(dir, "reporting", "ebs", "curves", "2026-02-28", "risk_free.csv")
	writeCurve(t, rf2, "3m,0.027", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": rf2}})
	got := status()
	t.Logf("a curve saved at the later close: %q", got)
	if strings.Contains(got, ".yaml") || strings.Contains(got, ".csv") || strings.Contains(got, "reporting") || !strings.HasPrefix(got, "Out of date · ") {
		t.Errorf("a curve saved at the later close: %q", got)
	}
	curves := filepath.Join(dir, "reporting", "ebs", "curves", "2026-02-28.yaml")
	if _, err := os.Stat(curves); err != nil {
		t.Fatalf("the later close's own curves file: %v", err)
	}
	os.Remove(curves)
	if got := status(); strings.Contains(got, ".yaml") || !strings.Contains(got, "curves") {
		t.Errorf("the later close's curves file removed: %q", got)
	}
	end = startValuationRun(t, s, "ebs")
	if end.Error != "The curves saved on Scenarios and rates for the 2026-02-28 close cannot be found" || !end.FileError {
		t.Errorf("the later close's curves file missing: %+v", end)
	}
}

// A new valuation's three curves saved on Scenarios and rates: counted as
// three, the curves file they are written into and the cost of capital
// rate's blank written as 0 (the same value) not counted (QA 3, 8c).
func TestValuationThreeCurvesCounted(t *testing.T) {
	s, dir := valuationServer(t, false)
	os.WriteFile(s.prefs.RunFile, []byte("projection: testdata/reporting/ebs/projection.yaml\nnonforfeiture: none\nfinancials: testdata/reporting/ebs/financials.yaml\nout: out\n"), 0o644)
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "ebs"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "fresh", "date": "2026-01-31"})
	if end := runValuationOf(t, s, "fresh"); end.Error != "" {
		t.Fatalf("the first run: %+v", end)
	}
	c := filepath.Join(dir, "valuations/fresh/curves/2026-01-31")
	for _, n := range []string{"risk_free", "sa_discount", "risk_margin"} {
		writeCurve(t, filepath.Join(c, n+".csv"), "3m,0.025", "1y,0.03", "5y,0.035", "10y,0.04", "30y,0.045")
	}
	reportingOK(t, s, "POST", "/api/valuation?name=fresh", map[string]any{"values": map[string]any{
		"setting:sba_curve": filepath.Join(c, "risk_free.csv"), "setting:sa_curve": filepath.Join(c, "sa_discount.csv"), "setting:rm_curve": filepath.Join(c, "risk_margin.csv")}})
	if got := homeRows(homeOf(t, s))[0]["status"]; got != "Out of date · risk-free curve and 2 other inputs changed" {
		t.Fatalf("three curves saved: %q", got)
	}
}

// A requirement the rule cannot read is never passed through in the
// engine's text: one plain line for them all, with no D28 word, engine
// key or path.
func TestCloseReportUnknownShapes(t *testing.T) {
	s, _ := valuationServer(t, false)
	vc, err := s.valuationContext("ebs")
	if err != nil {
		t.Fatal(err)
	}
	entries := []period.RequirementEntry{
		{Category: "open", Text: "ebs: market snapshot 2026-04-30.yaml does not load: /tmp/x/work/y/curves.yaml: curves[0] rf: file: open /tmp/x/rf.csv: no such file"},
		{Category: "open", Text: "capability vm20_reserve is not in this build"},
		{Category: "failed", Text: "ebs/bel/block=deal_7: boom at lcf/fda/scenario=0"},
		{Category: "open", Text: "ebs · something odd: setting.sba_curve of ebs"},
	}
	info, notCalc := vc.words.closeReport(entries)
	if len(info) != 0 || len(notCalc) != 1 || notCalc[0] != unreadRequirementWords {
		t.Fatalf("unknown shapes: %q %q", info, notCalc)
	}
	checkRunLog(t, "unknown shapes", strings.Join(notCalc, "\n"))
	if strings.Contains(notCalc[0], "/") {
		t.Fatalf("a path: %q", notCalc[0])
	}
}

// The files the program writes for a valuation that cannot be found are
// the run's one stop, named by what they are (never a program-written
// file's name or an absolute path, never a refusal of the request); a
// setting written with no value by hand is said as the valuation's file,
// in the setting's label.
func TestValuationRunProgramFiles(t *testing.T) {
	for _, c := range []struct{ name, rm, edit, want string }{
		{"the valuation's own file", "reporting/setup.yaml", "", "The file for valuation Bermuda EBS cannot be found"},
		{"its asset rules", "reporting/sba_asset_rules.yaml", "", "The asset rules saved on Assets and Reinvestment cannot be found"},
	} {
		s, dir := valuationServer(t, false)
		ebsCloseMade(t, dir, "ebs")
		if c.rm != "" {
			os.Remove(filepath.Join(dir, c.rm))
		}
		if c.edit != "" {
			f := filepath.Join(dir, "reporting/setup.yaml")
			raw, _ := os.ReadFile(f)
			os.WriteFile(f, []byte(strings.Replace(string(raw), c.edit, "coc_rate:", 1)), 0o644)
		}
		end := startValuationRun(t, s, "ebs")
		if end.Error != c.want || !end.FileError || strings.Contains(end.Log, dir) || strings.Contains(end.Log, "setting") {
			t.Errorf("%s: %+v", c.name, end)
		}
	}
}

// A value written empty by hand (the top value, an entity's or a block's,
// empty or ""), which the engine refuses: a plain stop, not red, said as
// the valuation's file by the setting's label and member, with the way to
// the section that holds it.
func TestValuationRunSettingNoValue(t *testing.T) {
	for _, c := range []struct{ from, to, want, link string }{
		{"coc_rate: 0.06", "coc_rate:", "The file for valuation Bermuda EBS gives no value for the cost of capital rate; leave it out or enter a rate.", "#/valuation/ebs/capital"},
		{"coc_rate: 0.06", `coc_rate: ""`, "The file for valuation Bermuda EBS gives no value for the cost of capital rate; leave it out or enter a rate.", "#/valuation/ebs/capital"},
		{"ecr: {entities: {reinsurer_a: 5000}}", "ecr: {entities: {reinsurer_a: }}", "The file for valuation Bermuda EBS gives no value for the modified ECR of reinsurer_a; leave it out or enter a value.", "#/valuation/ebs/capital"},
		{"lapse_sigma: {blocks: {deal_7: 0.10}}", "lapse_sigma: {blocks: {deal_7: }}", "The file for valuation Bermuda EBS gives no value for the lapse sigma of deal_7; leave it out or enter a value.", "#/valuation/ebs/liabilities"},
	} {
		s, dir := valuationServer(t, false)
		ebsCloseMade(t, dir, "ebs")
		f := filepath.Join(dir, "reporting/setup.yaml")
		raw, _ := os.ReadFile(f)
		os.WriteFile(f, []byte(strings.Replace(string(raw), c.from, c.to, 1)), 0o644)
		end := startValuationRun(t, s, "ebs")
		if end.Error != "" || end.FileError || end.QuietNote != c.want || end.QuietHref != c.link || strings.Contains(end.Log, "setting") {
			t.Errorf("%s: %+v", c.to, end)
		}
		// Home's row never says a count of blocks it cannot read.
		if sub, _ := homeRows(homeOf(t, s))[0]["sub"].(string); strings.Contains(sub, "0 blocks") {
			t.Errorf("%s: Home's row: %q", c.to, sub)
		}
	}
}
