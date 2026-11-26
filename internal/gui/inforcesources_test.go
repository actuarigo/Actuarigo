package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// fiaInputs are a single premium FIA's inputs with GLWB and the minimum
// cash value on, as its product page lists them: no premium mode or paying
// years.
var fiaInputs = []string{"id", "plan_code", "sex", "issue_age", "issue_date", "policy_count", "modal_premium", "account_value", "minimum_cash_value",
	"strategies", "strategy_values", "strategy_current_rates", "term_months_elapsed", "strategy_term_returns_to_date", "strategy_premium_allocation",
	"glwb_benefit_base", "glwb_withdrawals_started", "glwb_start_age"}

// attachModel is a model of one FIA line with the synthetic FIA + GLWB
// file (a column per strategy), no format yet.
func attachModel(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile("../../testdata/inforce/fia_glwb_columns.csv")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "inforce", "fia.csv"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	writeProj(t, dir, "")
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, dir
}

func writeProj(t *testing.T, dir, layout string) {
	t.Helper()
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: fia\n    product: fia\n    inforce: inforce/fia.csv\n" + layout + "    assumptions: x.yaml\n"
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
}

func postAttach(t *testing.T, s *Server, req attachReq) (attachResp, int, string) {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.attachInforce)(rec, httptest.NewRequest("POST", "/api/inforce/attach", bytes.NewReader(body)))
	var out attachResp
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out, rec.Code, rec.Body.String()
}

// Attaching the file matches every column to the FIA's inputs by header,
// the value per strategy columns as the strategy values, and leaves the
// premium mode and paying years (not asked: single premium) unused; the
// format loads and reads every row. The summary then gives the first
// rows, the named checks and the policies mid-term.
func TestAttachMatchesColumns(t *testing.T) {
	s, dir := attachModel(t)
	file := filepath.Join(dir, "inforce", "fia.csv")
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: file, Fields: fiaInputs, Strategies: []string{"FIXED", "SP500_CAP"}})
	if code != 200 {
		t.Fatalf("%d: %s", code, body)
	}
	if want := filepath.Join(dir, "inforce", "fia_format.yaml"); out.Layout != want {
		t.Errorf("written to %s, want %s", out.Layout, want)
	}
	if !slices.Equal(out.Unused, []string{"premium_mode", "pay_years"}) {
		t.Errorf("unused %v", out.Unused)
	}
	if got := out.Matched["strategy_values"]; !slices.Equal(got, []string{"fixed_value", "sp500_cap_value", "sp500_par_value"}) {
		t.Errorf("strategy values from %v", got)
	}
	raw, _ := os.ReadFile(out.Layout)
	if !strings.Contains(string(raw), "strategies:") || !strings.Contains(string(raw), "[FIXED, SP500_CAP, SP500_PAR]") {
		t.Errorf("the strategies are not the basis' names:\n%s", raw)
	}
	if _, err := projection.LoadInforceLayout(out.Layout); err != nil {
		t.Fatal(err)
	}
	writeProj(t, dir, "    inforce_layout: inforce/fia_format.yaml\n")
	sum, err := s.summaryFor("", "", "fia")
	if err != nil || sum.Error != "" {
		t.Fatalf("%v %s", err, sum.Error)
	}
	if sum.Records != 1000 || sum.Rejected != 0 {
		t.Errorf("%d records, %d rejected (%s)", sum.Records, sum.Rejected, sum.FirstReject)
	}
	if got := sum.First["account_value"]; !slices.Equal(got, []string{"60096.68", "47838.41", "26638.08"}) {
		t.Errorf("first account values %v", got)
	}
	if got := sum.Mapped["strategy_values"]; got == nil || len(got.Columns) != 3 {
		t.Errorf("strategy values mapped %+v", got)
	}
	checks := map[string]namedCheck{}
	for _, c := range sum.Checks {
		checks[c.ID] = c
	}
	if c := checks["av_strategies"]; !c.OK {
		t.Errorf("account value vs strategies: %+v", c)
	}
	if c := checks["glwb_start_age"]; !c.OK {
		t.Errorf("start age: %+v", c)
	}
	if c := checks["glwb_mcv"]; !c.OK {
		t.Errorf("minimum cash value: %+v", c)
	}
	if c := checks["glwb_base"]; !c.OK || !strings.HasPrefix(c.Text, "Above the account value on ") {
		t.Errorf("benefit base: %+v", c)
	}
	if sum.MidTerm == nil || *sum.MidTerm == 0 || *sum.MidTerm > 1000 {
		t.Errorf("mid-term %v", sum.MidTerm)
	}
	// Again: the line's own format is rewritten, not a second file.
	if again, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: file, Fields: fiaInputs}); code != 200 || again.Layout != out.Layout {
		t.Errorf("again: %d %s %s", code, again.Layout, body)
	}
}

// A format another line reads is never written over: the attach writes a
// file of the line's own.
func TestAttachKeepsSharedFormat(t *testing.T) {
	s, dir := attachModel(t)
	shared := filepath.Join(dir, "inforce", "fia_format.yaml")
	os.WriteFile(shared, []byte("name: shared\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n"), 0o644)
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: fia\n    product: fia\n    inforce: inforce/fia.csv\n    inforce_layout: inforce/fia_format.yaml\n    assumptions: x.yaml\n" +
		"  - name: fia_b\n    product: fia\n    inforce: inforce/fia.csv\n    inforce_layout: inforce/fia_format.yaml\n    assumptions: x.yaml\n"
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	before, _ := os.ReadFile(shared)
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: filepath.Join(dir, "inforce", "fia.csv"), Fields: fiaInputs})
	if code != 200 || out.Layout != filepath.Join(dir, "inforce", "fia_format_2.yaml") {
		t.Fatalf("%d %s %s", code, out.Layout, body)
	}
	if after, _ := os.ReadFile(shared); !bytes.Equal(before, after) {
		t.Error("the shared format was written over")
	}
}

// A file with no header row cannot be matched: the page sets up its
// format in the wizard.
func TestAttachNeedsHeader(t *testing.T) {
	s, dir := attachModel(t)
	p := filepath.Join(dir, "inforce", "noheader.csv")
	os.WriteFile(p, []byte("1,2,3\n4,5,6\n"), 0o644)
	if _, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: p, Fields: fiaInputs}); code == 200 || !strings.Contains(body, "set up its format") {
		t.Errorf("%d %s", code, body)
	}
}

// The named checks find what they test: a strategy value off, a start age
// where withdrawals have not started, a withdrawing policy with no
// minimum cash value.
func TestNamedChecksCount(t *testing.T) {
	l, err := projection.ParseInforceLayout([]byte("name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+
		"  sex: {column: s}\n  issue_age: {column: a}\n  issue_date: {column: d}\n  account_value: {column: av}\n  strategy_values: {column: sv}\n"+
		"  minimum_cash_value: {column: mcv}\n  glwb_withdrawals_started: {column: st}\n  glwb_start_age: {column: age}\n  glwb_benefit_base: {column: bb}\n"), "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c := newFileChecks(l)
	rows := []map[string]string{
		{"account_value": "100", "strategy_values": "40|60", "glwb_withdrawals_started": "Y", "glwb_start_age": "70", "minimum_cash_value": "90", "glwb_benefit_base": "120"},
		{"account_value": "100", "strategy_values": "40|50", "glwb_withdrawals_started": "N", "glwb_start_age": "70", "minimum_cash_value": "90", "glwb_benefit_base": "80"},
		{"account_value": "100", "strategy_values": "100", "glwb_withdrawals_started": "Y", "glwb_start_age": "", "minimum_cash_value": "", "glwb_benefit_base": "100"},
	}
	for _, r := range rows {
		c.observe(func(f string) string { return r[f] })
	}
	got := map[string]namedCheck{}
	for _, k := range c.result() {
		got[k.ID] = k
	}
	if k := got["av_strategies"]; k.OK || k.Count != 1 || k.Text != "Differs from the strategy values on 1 row" {
		t.Errorf("%+v", k)
	}
	if k := got["glwb_base"]; k.Count != 1 {
		t.Errorf("%+v", k)
	}
	if k := got["glwb_start_age"]; k.OK || k.Count != 2 || k.Text != "Blank on 1 row where withdrawals have started; given on 1 row where they have not" {
		t.Errorf("%+v", k)
	}
	if k := got["glwb_mcv"]; k.OK || k.Text != "Missing on 1 withdrawing policy" {
		t.Errorf("%+v", k)
	}
}
