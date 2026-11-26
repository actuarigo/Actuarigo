package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rateTableModel is a model with a term line on the attributes fixture
// (8 records; plan_code, and the attribute channel from column Channel)
// and, when noFile, a line with no in-force file; tables are written
// beside its assumptions file.
func rateTableModel(t *testing.T, tables map[string]string) *Server {
	t.Helper()
	dir := t.TempDir()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"a.yaml": "lapse:\n  rates_by_policy_year: [0.05]\n",
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
			"  - name: attributes\n    product: term\n    inforce: " + filepath.Join(td, "inforce_attributes.csv") +
			"\n    inforce_layout: " + filepath.Join(td, "inforce_attributes_layout.yaml") + "\n    assumptions: a.yaml\n" +
			"  - name: no_file\n    product: term\n    assumptions: a.yaml\n"}
	for name, body := range tables {
		files[name] = body
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
}

func postRateTableCheck(t *testing.T, s *Server, req rateTableCheckReq) rateTableCheck {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.rateTableCheck)(rec, httptest.NewRequest("POST", "/api/rate-table/check", bytes.NewReader(body)))
	var out rateTableCheck
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	return out
}

// hows are a check's columns as "header:how:field".
func hows(c rateTableCheck) string {
	var out []string
	for _, x := range c.Columns {
		out = append(out, x.Header+":"+x.How+":"+x.Field)
	}
	return strings.Join(out, " ")
}

// The check: columns matched by header, mapped under columns, or unknown;
// the records without a row by combination; the table's errors; no
// coverage without an in-force file, the key columns pending.
func TestRateTableCheck(t *testing.T) {
	full := "plan_code,Channel,policy_year,rate\nT20,bank,1,0.05\nT20,direct,1,0.04\nT30,bank,1,0.03\nT65,direct,1,0.02\nT2065,bank,1,0.02\n"
	short := "plan_code,Channel,policy_year,rate\nT20,bank,1,0.05\nT20,direct,1,0.04\nT30,bank,1,0.03\n"
	seg := strings.Replace(full, "Channel", "SEG", 1)
	gap := "plan_code,policy_year,rate\nT20,1,0.05\nT20,3,0.04\n"
	s := rateTableModel(t, map[string]string{"full.csv": full, "short.csv": short, "seg.csv": seg, "gap.csv": gap})

	c := postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_table", File: "full.csv"})
	if got := hows(c); got != "plan_code:matched:plan_code Channel:matched:channel policy_year:year: rate:rate:" {
		t.Errorf("full: %s", got)
	}
	if c.Columns[0].Source != "plan_code" || c.Columns[1].Source != "Channel" {
		t.Errorf("sources %+v", c.Columns)
	}
	if !c.Checked || c.Records != 8 || c.Missing != 0 || len(c.Errors) != 0 {
		t.Errorf("full: %+v", c)
	}
	if !strings.Contains(strings.Join(c.Options, ","), "plan_code") || !strings.Contains(strings.Join(c.Options, ","), "channel") {
		t.Errorf("options %v", c.Options)
	}

	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_table", File: "short.csv"})
	if !c.Checked || c.Records != 8 || c.Missing != 3 || len(c.Combos) != 2 {
		t.Fatalf("short: %+v", c)
	}
	if x := c.Combos[0]; x.Combo != "plan_code T65, channel direct" || x.Records != 2 || len(x.IDs) != 2 {
		t.Errorf("first combination %+v", x)
	}
	if c.Blank != "no lapses" { // what the records with no row run at (TB D10)
		t.Errorf("blank %q, want the lapse rates' blank meaning", c.Blank)
	}

	// An unknown header: a picker, no coverage, no error; mapped, read.
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_table", File: "seg.csv"})
	if got := hows(c); !strings.Contains(got, "SEG:unknown:") || c.Checked || len(c.Errors) != 0 {
		t.Errorf("seg: %s %+v", got, c)
	}
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_table", File: "seg.csv", Columns: map[string]string{"SEG": "channel"}})
	if got := hows(c); !strings.Contains(got, "SEG:mapped:channel") || !c.Checked || c.Missing != 0 {
		t.Errorf("seg mapped: %s %+v", got, c)
	}

	// The file's own errors, in the loader's words.
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "universal_life.partial_withdrawal_table", File: "gap.csv"})
	if len(c.Errors) != 1 || !strings.Contains(c.Errors[0], "policy_year 2 is missing") || c.Checked {
		t.Errorf("gap: %+v", c)
	}
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_table", File: "nothere.csv"})
	if len(c.Errors) != 1 || len(c.Columns) != 0 {
		t.Errorf("no such file: %+v", c)
	}

	// No in-force file: each key column pending, no coverage.
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "no_file", Key: "lapse.rates_table", File: "full.csv"})
	if got := hows(c); !c.NoFile || c.Checked || got != "plan_code:pending:plan_code Channel:pending:channel policy_year:year: rate:rate:" {
		t.Errorf("no file: %s %+v", got, c)
	}
}

// The read-back of a block reading a table: the table's words, the scale
// and addition on top, and the coverage while every record finds its row.
func TestRateTableWords(t *testing.T) {
	full := "plan_code,Channel,policy_year,rate\nT20,bank,1,0.05\nT20,direct,1,0.04\nT30,bank,1,0.03\nT65,direct,1,0.02\nT2065,bank,1,0.02\n"
	s := rateTableModel(t, map[string]string{"full.csv": full, "short.csv": "plan_code,policy_year,rate\nT20,1,0.05\n"})
	doc := filepath.Join(filepath.Dir(s.prefs.RunFile), "a.yaml")
	ask := func(req describeRequest) string {
		body, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		handle(s.describe)(rec, httptest.NewRequest("POST", "/api/describe", bytes.NewReader(body)))
		var out described
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("%d: %s", rec.Code, rec.Body)
		}
		return out.Text
	}
	got := ask(describeRequest{Product: "term", Key: lapseRatesKey, Path: doc, Line: "attributes",
		Value: map[string]any{lapseRatesKey: nil, lapseTableKey: "full.csv", lapseScalarKey: []any{map[string]any{"when": map[string]any{}, "value": 1.0}}}})
	want := "Lapse rates come from full.csv by plan code and channel, by policy year; after its last year a policy keeps its last year's rate. Then × 1, + 0%. No shock lapse at an anniversary. All 8 records find their rows."
	if got != want {
		t.Errorf("lapse:\n got %s\nwant %s", got, want)
	}
	if got := ask(describeRequest{Product: "term", Key: lapseRatesKey, Path: doc, Line: "attributes",
		Value: map[string]any{lapseTableKey: "short.csv"}}); strings.Contains(got, "records") || strings.Contains(got, "No policy lapses") {
		t.Errorf("lapse, records missing: %s", got)
	}
	key := ulPrefix + "partial_withdrawal_by_policy_year"
	got = ask(describeRequest{Product: "ul", Key: key, Path: doc, Value: map[string]any{key: nil, ulPrefix + "partial_withdrawal_table": map[string]any{"file": "full.csv"}}})
	if got != "Withdrawals come from full.csv by plan code and channel, by policy year; after its last year, its last year's share." {
		t.Errorf("withdrawals: %s", got)
	}
	got = ask(describeRequest{Product: "ul", Key: key, Value: map[string]any{key: []any{map[string]any{"when": map[string]any{}, "value": []any{0.02, 0.01}}}}})
	if got != "Withdrawals take a share of the account value: 2% per year in year 1, then 1% per year." {
		t.Errorf("withdrawals typed: %s", got)
	}
}

func TestTG1aRateTableCheckReportsFirstValue(t *testing.T) {
	s := rateTableModel(t, map[string]string{"index.csv": "policy_year,issue_age,value\n3,45,0.4\n2,45,0.3\n3,40,0.2\n2,40,0.1\n"})
	req := rateTableCheckReq{Line: "no_file", Key: "mortality.scalar", File: "index.csv"}
	got := postRateTableCheck(t, s, req)
	first := got.FirstValueOnly
	if len(got.Errors) != 0 || !got.NoFile || len(first) != 2 ||
		first[0].Index != "policy year" || first[0].Value != 2 ||
		first[1].Index != "issue age" || first[1].Value != 40 {
		t.Fatalf("check = %+v", got)
	}
}

func TestTG2NativeMortalityTableDoesNotReportFirstValue(t *testing.T) {
	s := rateTableModel(t, map[string]string{"rates.csv": "issue_age,policy_year,rate\n40,1,0.1\n40,2,0.2\n41,1,0.3\n41,2,0.4\n"})
	out := postRateTableCheck(t, s, rateTableCheckReq{Line: "no_file", Key: "mortality.table", File: "rates.csv"})
	if len(out.Errors) > 0 || len(out.FirstValueOnly) > 0 {
		t.Fatalf("the mortality table's native axes were reported as a first-cell pick: %+v", out)
	}
}
